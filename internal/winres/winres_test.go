package winres

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// ---------------------------------------------------------------- helpers

func align4(n int) int { return (n + 3) &^ 3 }

// tblock — разобранный блок VS_VERSION_INFO (wLength/wValueLength/wType/key/value/дети).
type tblock struct {
	off      int // смещение wLength в исходных данных
	length   int
	valueLen int
	typ      int
	key      string
	value    []byte
	children []tblock
}

// readBlock разбирает один блок, начиная с off, и проверяет, что дети идут
// подряд без дыр и ровно до конца блока (wLength).
func readBlock(data []byte, off int) (tblock, error) {
	if off+6 > len(data) {
		return tblock{}, fmt.Errorf("заголовок блока вне данных: off=%d len=%d", off, len(data))
	}
	length := int(binary.LittleEndian.Uint16(data[off:]))
	valueLen := int(binary.LittleEndian.Uint16(data[off+2:]))
	typ := int(binary.LittleEndian.Uint16(data[off+4:]))
	if length < 6 || length%4 != 0 {
		return tblock{}, fmt.Errorf("неверный wLength=%d (off=%d)", length, off)
	}
	if off+length > len(data) {
		return tblock{}, fmt.Errorf("блок выходит за границы данных: off=%d wLength=%d data=%d", off, length, len(data))
	}
	// szKey: UTF-16LE до NUL.
	p := off + 6
	var keyUnits []uint16
	for {
		if p+2 > off+length {
			return tblock{}, fmt.Errorf("szKey не завершён NUL (off=%d)", off)
		}
		c := binary.LittleEndian.Uint16(data[p:])
		p += 2
		if c == 0 {
			break
		}
		keyUnits = append(keyUnits, c)
	}
	key := string(utf16.Decode(keyUnits))
	p = align4(p)
	valueBytes := valueLen
	if typ == 1 {
		valueBytes = valueLen * 2 // wValueLength строкового блока — число WCHAR
	}
	if p+valueBytes > off+length {
		return tblock{}, fmt.Errorf("value блока %q выходит за границы блока", key)
	}
	valueStart := p
	p += valueBytes
	if valueBytes > 0 {
		p = align4(p)
	}
	blk := tblock{off: off, length: length, valueLen: valueLen, typ: typ, key: key, value: data[valueStart : valueStart+valueBytes]}
	for p < off+length {
		ch, err := readBlock(data, p)
		if err != nil {
			return tblock{}, err
		}
		blk.children = append(blk.children, ch)
		p += ch.length
	}
	if p != off+length {
		return tblock{}, fmt.Errorf("дети блока %q не заполняют wLength (%d != %d)", key, p-off, length)
	}
	return blk, nil
}

// valueString декодирует строковое значение блока (UTF-16LE с завершающим NUL).
func (b tblock) valueString(t *testing.T) string {
	t.Helper()
	if len(b.value) < 2 || len(b.value)%2 != 0 {
		t.Fatalf("блок %q: значение не UTF-16LE (len=%d)", b.key, len(b.value))
	}
	if b.value[len(b.value)-2] != 0 || b.value[len(b.value)-1] != 0 {
		t.Fatalf("блок %q: значение без завершающего NUL", b.key)
	}
	units := make([]uint16, 0, len(b.value)/2-1)
	for i := 0; i+2 <= len(b.value)-2; i += 2 {
		units = append(units, binary.LittleEndian.Uint16(b.value[i:]))
	}
	return string(utf16.Decode(units))
}

// child возвращает ребёнка с данным ключом.
func child(t *testing.T, b tblock, key string) tblock {
	t.Helper()
	for _, c := range b.children {
		if c.key == key {
			return c
		}
	}
	t.Fatalf("у блока %q нет ребёнка %q (есть: %v)", b.key, key, childKeys(b))
	return tblock{}
}

func childKeys(b tblock) []string {
	out := make([]string, 0, len(b.children))
	for _, c := range b.children {
		out = append(out, c.key)
	}
	return out
}

// extractBlob вынимает blob VS_VERSION_INFO из .rsrc секции COFF-объекта:
// проходит дерево rootDir → typeDir → nameDir → data entry.
func extractBlob(t *testing.T, syso []byte, wantMachine, wantRelocType uint16) []byte {
	t.Helper()
	if len(syso) < 60 {
		t.Fatalf("объект слишком короткий: %d", len(syso))
	}
	if got := binary.LittleEndian.Uint16(syso[0:]); got != wantMachine {
		t.Fatalf("Machine = %#04x, ожидалось %#04x", got, wantMachine)
	}
	if got := binary.LittleEndian.Uint16(syso[2:]); got != 1 {
		t.Fatalf("NumberOfSections = %d, ожидалось 1", got)
	}
	if got := binary.LittleEndian.Uint32(syso[4:]); got != 0 {
		t.Fatalf("TimeDateStamp = %d, ожидалось 0 (детерминизм)", got)
	}
	symOff := int(binary.LittleEndian.Uint32(syso[8:]))
	if got := binary.LittleEndian.Uint32(syso[12:]); got != 1 {
		t.Fatalf("NumberOfSymbols = %d, ожидалось 1 (section symbol .rsrc)", got)
	}
	if symOff <= 60 || symOff+18+4 > len(syso) {
		t.Fatalf("PointerToSymbolTable = %d вне объекта (len=%d)", symOff, len(syso))
	}
	sec := syso[20:60]
	if got := string(sec[0:8]); got != ".rsrc\x00\x00\x00" {
		t.Fatalf("имя секции = %q", got)
	}
	if got := binary.LittleEndian.Uint32(sec[36:]); got != 0x40000040 {
		t.Fatalf("Characteristics = %#x, ожидалось 0x40000040", got)
	}
	if got := binary.LittleEndian.Uint32(sec[20:]); got != 60 {
		t.Fatalf("PointerToRawData = %d, ожидалось 60", got)
	}
	size := int(binary.LittleEndian.Uint32(sec[16:]))
	if size%4 != 0 {
		t.Fatalf("SizeOfRawData = %d, не кратен 4", size)
	}
	if 60+size > len(syso) {
		t.Fatalf("SizeOfRawData = %d выходит за объект (len=%d)", size, len(syso))
	}
	// Релокация: одна, ADDR32NB по полю OffsetToData data entry (смещение 72).
	relocOff := int(binary.LittleEndian.Uint32(sec[24:]))
	if got := binary.LittleEndian.Uint16(sec[32:]); got != 1 {
		t.Fatalf("NumberOfRelocations = %d, ожидалось 1", got)
	}
	if got := binary.LittleEndian.Uint16(sec[34:]); got != 0 {
		t.Fatalf("NumberOfLineNumbers = %d, ожидалось 0", got)
	}
	if relocOff != 60+size {
		t.Fatalf("PointerToRelocations = %d, ожидалось %d (сразу после данных)", relocOff, 60+size)
	}
	rel := syso[relocOff : relocOff+10]
	if got := binary.LittleEndian.Uint32(rel[0:]); got != 72 {
		t.Fatalf("reloc VirtualAddress = %d, ожидалось 72 (поле OffsetToData data entry)", got)
	}
	if got := binary.LittleEndian.Uint32(rel[4:]); got != 0 {
		t.Fatalf("reloc SymbolTableIndex = %d, ожидалось 0", got)
	}
	if got := binary.LittleEndian.Uint16(rel[8:]); got != wantRelocType {
		t.Fatalf("reloc Type = %#04x, ожидалось %#04x", got, wantRelocType)
	}
	// Section symbol ".rsrc": Value 0, SectionNumber 1, Type 0, StorageClass STATIC (3).
	sym := syso[symOff : symOff+18]
	if got := string(sym[0:8]); got != ".rsrc\x00\x00\x00" {
		t.Fatalf("имя символа = %q", got)
	}
	if got := binary.LittleEndian.Uint32(sym[8:]); got != 0 {
		t.Fatalf("symbol Value = %d, ожидалось 0", got)
	}
	if got := binary.LittleEndian.Uint16(sym[12:]); got != 1 {
		t.Fatalf("symbol SectionNumber = %d, ожидалось 1", got)
	}
	if got := binary.LittleEndian.Uint16(sym[14:]); got != 0 {
		t.Fatalf("symbol Type = %d, ожидалось 0", got)
	}
	if got := sym[16]; got != 3 {
		t.Fatalf("symbol StorageClass = %d, ожидалось 3 (STATIC)", got)
	}
	if got := sym[17]; got != 0 {
		t.Fatalf("symbol NumberOfAuxSymbols = %d, ожидалось 0", got)
	}
	// Строковая таблица COFF сразу после символов: длина 4 (пустая).
	if got := binary.LittleEndian.Uint32(syso[symOff+18:]); got != 4 {
		t.Fatalf("длина строковой таблицы = %d, ожидалось 4", got)
	}
	if len(syso) != symOff+18+4 {
		t.Fatalf("лишние байты в конце объекта: len=%d, ожидалось %d", len(syso), symOff+18+4)
	}
	rsrc := syso[60 : 60+size]

	type entry struct {
		id    uint32
		off   uint32
		isDir bool
	}
	readEntry := func(dirOff int) entry {
		t.Helper()
		if got := binary.LittleEndian.Uint16(rsrc[dirOff+12:]); got != 0 {
			t.Fatalf("NumberOfNamedEntries(dir@%d) = %d, ожидалось 0", dirOff, got)
		}
		if got := binary.LittleEndian.Uint16(rsrc[dirOff+14:]); got != 1 {
			t.Fatalf("NumberOfIdEntries(dir@%d) = %d, ожидалось 1", dirOff, got)
		}
		e := rsrc[dirOff+16 : dirOff+24]
		raw := binary.LittleEndian.Uint32(e[4:])
		return entry{id: binary.LittleEndian.Uint32(e[0:]), off: raw &^ 0x80000000, isDir: raw&0x80000000 != 0}
	}

	// Уровень 1: тип ресурса RT_VERSION (16).
	e1 := readEntry(0)
	if e1.id != 16 || !e1.isDir {
		t.Fatalf("type entry: id=%d isDir=%v, ожидалось 16/true", e1.id, e1.isDir)
	}
	// Уровень 2: id ресурса 1.
	e2 := readEntry(int(e1.off))
	if e2.id != 1 || !e2.isDir {
		t.Fatalf("name entry: id=%d isDir=%v, ожидалось 1/true", e2.id, e2.isDir)
	}
	// Уровень 3: язык 0x0409 → data entry (без флага каталога).
	e3 := readEntry(int(e2.off))
	if e3.id != 0x0409 || e3.isDir {
		t.Fatalf("lang entry: id=%#x isDir=%v, ожидалось 0x0409/false", e3.id, e3.isDir)
	}
	de := rsrc[e3.off : e3.off+16]
	dataOff := int(binary.LittleEndian.Uint32(de[0:]))
	dataSize := int(binary.LittleEndian.Uint32(de[4:]))
	// В объекте поле OffsetToData содержит addend релокации — смещение blob-а от
	// начала секции (сразу за data entry); линкер патчит его в RVA образа.
	if dataOff != int(e3.off)+16 {
		t.Fatalf("data entry OffsetToData = %d, ожидалось %d (blob сразу за data entry)", dataOff, int(e3.off)+16)
	}
	if got := binary.LittleEndian.Uint32(de[8:]); got != 1200 {
		t.Fatalf("CodePage = %d, ожидалось 1200", got)
	}
	if got := binary.LittleEndian.Uint32(de[12:]); got != 0 {
		t.Fatalf("Reserved = %d, ожидалось 0", got)
	}
	if dataOff+dataSize > len(rsrc) {
		t.Fatalf("blob вне секции: off=%d size=%d len=%d", dataOff, dataSize, len(rsrc))
	}
	return rsrc[dataOff : dataOff+dataSize]
}

// parseVersionBlob достаёт корневой блок VS_VERSION_INFO и проверяет fixed-часть.
func parseVersionBlob(t *testing.T, blob []byte) (tblock, []uint32) {
	t.Helper()
	root, err := readBlock(blob, 0)
	if err != nil {
		t.Fatalf("разбор VS_VERSION_INFO: %v", err)
	}
	if root.off != 0 || root.length != len(blob) {
		t.Fatalf("корневой блок: off=%d wLength=%d, blob=%d", root.off, root.length, len(blob))
	}
	if root.length%4 != 0 {
		t.Fatalf("wLength корня = %d, не кратен 4", root.length)
	}
	if root.key != "VS_VERSION_INFO" {
		t.Fatalf("ключ корня = %q", root.key)
	}
	if root.valueLen != 52 || root.typ != 0 {
		t.Fatalf("корень: wValueLength=%d wType=%d, ожидалось 52/0", root.valueLen, root.typ)
	}
	if len(root.value) != 52 {
		t.Fatalf("VS_FIXEDFILEINFO = %d байт, ожидалось 52", len(root.value))
	}
	fields := make([]uint32, 13)
	for i := range fields {
		fields[i] = binary.LittleEndian.Uint32(root.value[i*4:])
	}
	return root, fields
}

// wantStrings — ожидаемые строки StringFileInfo (в порядке следования блоков).
func wantStrings(version, fileVersion, commit string) []string {
	pairs := []string{
		"FileDescription", DefaultFileDescription,
		"FileVersion", fileVersion,
		"ProductVersion", version,
		"ProductName", DefaultProductName,
		"CompanyName", DefaultCompanyName,
		"LegalCopyright", DefaultLegalCopyright,
		"InternalName", DefaultInternalName,
		"OriginalFilename", DefaultOriginalFilename,
	}
	if commit != "" {
		pairs = append(pairs, "Comments", "commit "+commit)
	}
	return pairs
}

// checkStrings проверяет StringFileInfo → StringTable 040904b0 → строковые блоки.
func checkStrings(t *testing.T, root tblock, want []string) {
	t.Helper()
	sfi := child(t, root, "StringFileInfo")
	if sfi.valueLen != 0 || sfi.typ != 1 {
		t.Fatalf("StringFileInfo: wValueLength=%d wType=%d, ожидалось 0/1", sfi.valueLen, sfi.typ)
	}
	if len(sfi.children) != 1 {
		t.Fatalf("StringFileInfo: детей %d, ожидалось 1", len(sfi.children))
	}
	table := sfi.children[0]
	if table.key != "040904b0" || table.typ != 1 || table.valueLen != 0 {
		t.Fatalf("StringTable: key=%q wType=%d wValueLength=%d", table.key, table.typ, table.valueLen)
	}
	if len(table.children) != len(want)/2 {
		t.Fatalf("строковых блоков %d, ожидалось %d (ключи: %v)", len(table.children), len(want)/2, childKeys(table))
	}
	for i, c := range table.children {
		wantKey, wantValue := want[i*2], want[i*2+1]
		if c.key != wantKey {
			t.Fatalf("строковый блок #%d: ключ = %q, ожидалось %q", i, c.key, wantKey)
		}
		if c.typ != 1 {
			t.Fatalf("блок %q: wType = %d, ожидалось 1", c.key, c.typ)
		}
		if got, wantLen := c.valueLen, len(utf16.Encode([]rune(wantValue)))+1; got != wantLen {
			t.Fatalf("блок %q: wValueLength = %d, ожидалось %d (WCHAR включая NUL)", c.key, got, wantLen)
		}
		if got := c.valueString(t); got != wantValue {
			t.Fatalf("блок %q = %q, ожидалось %q", c.key, got, wantValue)
		}
	}
}

// ---------------------------------------------------------------- 1. ParseVersion

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want VersionNumbers
	}{
		{"v0.0.0.84", VersionNumbers{0, 0, 0, 84}},
		{"0.0.0.84", VersionNumbers{0, 0, 0, 84}},
		{"v0.0.0.84-5-gabcdef1", VersionNumbers{0, 0, 0, 84}},
		{"v1.2.3", VersionNumbers{1, 2, 3, 0}},
		{"v1.2", VersionNumbers{1, 2, 0, 0}},
		{"V0.0.0.7", VersionNumbers{0, 0, 0, 7}},
		{"v0.0.0.84+meta", VersionNumbers{0, 0, 0, 84}},
		{"v65536.0.0.1", VersionNumbers{0, 0, 0, 0}},
		{"v1.2.3.4.5", VersionNumbers{1, 2, 3, 4}},
		{"  v0.0.0.9  ", VersionNumbers{0, 0, 0, 9}},
		{"v65535.1.2.3", VersionNumbers{65535, 1, 2, 3}},
		{"v1.x.3.4", VersionNumbers{0, 0, 0, 0}},
		{"dev", VersionNumbers{0, 0, 0, 0}},
		{"6b9c148", VersionNumbers{0, 0, 0, 0}},
		{"", VersionNumbers{0, 0, 0, 0}},
		{"v", VersionNumbers{0, 0, 0, 0}},
		{"v-5", VersionNumbers{0, 0, 0, 0}},
	}
	for _, tc := range cases {
		if got := ParseVersion(tc.in); got != tc.want {
			t.Errorf("ParseVersion(%q) = %v, ожидалось %v", tc.in, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------- 2. структура блоба

func TestGenerateVersionBlobStructure(t *testing.T) {
	syso, err := Generate(Options{Arch: "amd64", Version: "v0.0.0.84", Commit: "6b9c148"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	blob := extractBlob(t, syso, 0x8664, 0x0003)
	root, fixed := parseVersionBlob(t, blob)

	wantFixed := []uint32{
		0xFEEF04BD, // dwSignature
		0x00010000, // dwStrucVersion
		0x00000000, // dwFileVersionMS (0.0)
		0x00000054, // dwFileVersionLS (0.84)
		0x00000000, // dwProductVersionMS
		0x00000054, // dwProductVersionLS
		0x0000003F, // dwFileFlagsMask
		0x00000000, // dwFileFlags
		0x00040004, // dwFileOS = VOS_NT_WINDOWS32
		0x00000001, // dwFileType = VFT_APP
		0x00000000, // dwFileSubtype
		0x00000000, // dwFileDateMS
		0x00000000, // dwFileDateLS
	}
	for i, w := range wantFixed {
		if fixed[i] != w {
			t.Errorf("VS_FIXEDFILEINFO[%d] = %#08x, ожидалось %#08x", i, fixed[i], w)
		}
	}

	if len(root.children) != 2 {
		t.Fatalf("детей корня %d, ожидалось 2: %v", len(root.children), childKeys(root))
	}
	if root.children[0].key != "StringFileInfo" || root.children[1].key != "VarFileInfo" {
		t.Fatalf("порядок детей корня: %v", childKeys(root))
	}
	checkStrings(t, root, wantStrings("v0.0.0.84", "0.0.0.84", "6b9c148"))

	vfi := child(t, root, "VarFileInfo")
	if vfi.valueLen != 0 || vfi.typ != 1 {
		t.Fatalf("VarFileInfo: wValueLength=%d wType=%d, ожидалось 0/1", vfi.valueLen, vfi.typ)
	}
	if len(vfi.children) != 1 {
		t.Fatalf("VarFileInfo: детей %d, ожидалось 1", len(vfi.children))
	}
	tr := vfi.children[0]
	if tr.key != "Translation" || tr.valueLen != 4 || tr.typ != 0 {
		t.Fatalf("Var: key=%q wValueLength=%d wType=%d, ожидалось Translation/4/0", tr.key, tr.valueLen, tr.typ)
	}
	if len(tr.value) != 4 {
		t.Fatalf("Var value = %d байт, ожидалось 4", len(tr.value))
	}
	if got := binary.LittleEndian.Uint16(tr.value[0:]); got != 0x0409 {
		t.Errorf("Translation язык = %#04x, ожидалось 0x0409", got)
	}
	if got := binary.LittleEndian.Uint16(tr.value[2:]); got != 0x04B0 {
		t.Errorf("Translation code page = %#04x, ожидалось 0x04B0", got)
	}
}

// ---------------------------------------------------------------- 3. детерминизм

func TestGenerateDeterministic(t *testing.T) {
	opts := Options{Arch: "amd64", Version: "v0.0.0.84", Commit: "6b9c148"}
	a, err := Generate(opts)
	if err != nil {
		t.Fatalf("Generate #1: %v", err)
	}
	b, err := Generate(opts)
	if err != nil {
		t.Fatalf("Generate #2: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("два вызова Generate с одинаковыми Options дали разные байты")
	}

	other := opts
	other.Version = "v0.0.0.85"
	c, err := Generate(other)
	if err != nil {
		t.Fatalf("Generate (другая версия): %v", err)
	}
	if bytes.Equal(a, c) {
		t.Fatal("смена Version не изменила вывод")
	}

	arm := opts
	arm.Arch = "arm64"
	d, err := Generate(arm)
	if err != nil {
		t.Fatalf("Generate (arm64): %v", err)
	}
	if m := binary.LittleEndian.Uint16(d[0:]); m != 0xaa64 {
		t.Fatalf("Machine(arm64) = %#04x, ожидалось 0xaa64", m)
	}
	if bytes.Equal(a, d) {
		t.Fatal("смена Arch не изменила вывод")
	}
}

// ---------------------------------------------------------------- 4. debug/pe

func TestGeneratedSysoParsesWithDebugPE(t *testing.T) {
	// Machine и тип релокации ADDR32NB для всех поддерживаемых архитектур.
	cases := []struct {
		arch      string
		machine   uint16
		relocType uint16
	}{
		{"amd64", 0x8664, 0x0003},
		{"arm64", 0xaa64, 0x0002},
		{"386", 0x014c, 0x0007},
	}
	for _, tc := range cases {
		t.Run(tc.arch, func(t *testing.T) {
			syso, err := Generate(Options{Arch: tc.arch, Version: "v0.0.0.84"})
			if err != nil {
				t.Fatalf("Generate(%s): %v", tc.arch, err)
			}
			f, err := pe.NewFile(bytes.NewReader(syso))
			if err != nil {
				t.Fatalf("debug/pe.NewFile: %v", err)
			}
			defer f.Close()
			if f.Machine != tc.machine {
				t.Errorf("Machine = %#04x, ожидалось %#04x", f.Machine, tc.machine)
			}
			if len(f.Sections) != 1 {
				t.Fatalf("секций %d, ожидалось 1", len(f.Sections))
			}
			sec := f.Sections[0]
			if sec.Name != ".rsrc" {
				t.Errorf("имя секции = %q, ожидалось .rsrc", sec.Name)
			}
			data, derr := sec.Data()
			if derr != nil {
				t.Fatalf("sec.Data(): %v", derr)
			}
			if len(data) != int(sec.Size) {
				t.Errorf("len(data) = %d, Size = %d", len(data), sec.Size)
			}
			// Один section symbol ".rsrc" и одна релокация ADDR32NB.
			if len(f.COFFSymbols) != 1 {
				t.Errorf("COFFSymbols = %d, ожидалось 1", len(f.COFFSymbols))
			}
			if len(sec.Relocs) != 1 {
				t.Errorf("Relocs = %d, ожидалось 1", len(sec.Relocs))
			} else {
				if sec.Relocs[0].VirtualAddress != 72 {
					t.Errorf("reloc VirtualAddress = %d, ожидалось 72", sec.Relocs[0].VirtualAddress)
				}
				if sec.Relocs[0].Type != tc.relocType {
					t.Errorf("reloc Type = %#04x, ожидалось %#04x", sec.Relocs[0].Type, tc.relocType)
				}
			}
			// Внутри данных — UTF-16LE "VS_VERSION_INFO".
			if !bytes.Contains(data, utf16z("VS_VERSION_INFO")) {
				t.Error("в данных секции нет UTF-16 VS_VERSION_INFO")
			}
			// Дерево ресурсов секции .rsrc согласовано с данными секции.
			blob := extractBlob(t, syso, tc.machine, tc.relocType)
			if !bytes.Contains(data, blob) {
				t.Error("blob из дерева ресурсов не найден в данных секции")
			}
		})
	}
}

// ---------------------------------------------------------------- 5. неподдерживаемая arch

func TestGenerateUnsupportedArch(t *testing.T) {
	_, err := Generate(Options{Arch: "riscv64", Version: "v0.0.0.84"})
	if err == nil {
		t.Fatal("Generate(riscv64) не вернул ошибку")
	}
	msg := err.Error()
	if !strings.Contains(msg, "riscv64") || !strings.Contains(msg, "unsupported") {
		t.Errorf("текст ошибки = %q, ожидались riscv64 и unsupported", msg)
	}
}

// ---------------------------------------------------------------- 6. dev / describe

func TestVersionStringsForDevAndDescribe(t *testing.T) {
	t.Run("describe", func(t *testing.T) {
		syso, err := Generate(Options{Arch: "amd64", Version: "v0.0.0.84-5-gabcdef1"})
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		blob := extractBlob(t, syso, 0x8664, 0x0003)
		if !bytes.Contains(blob, utf16z("0.0.0.84")) {
			t.Error("в blob нет FileVersion строки 0.0.0.84")
		}
		if !bytes.Contains(blob, utf16z("v0.0.0.84-5-gabcdef1")) {
			t.Error("в blob нет ProductVersion строки v0.0.0.84-5-gabcdef1")
		}
		root, fixed := parseVersionBlob(t, blob)
		if fixed[2] != 0 || fixed[3] != 84 || fixed[4] != 0 || fixed[5] != 84 {
			t.Errorf("fixed versions = [%#x %#x %#x %#x], ожидалось [0 84 0 84]", fixed[2], fixed[3], fixed[4], fixed[5])
		}
		checkStrings(t, root, wantStrings("v0.0.0.84-5-gabcdef1", "0.0.0.84", ""))
	})

	t.Run("dev", func(t *testing.T) {
		syso, err := Generate(Options{Arch: "amd64", Version: "dev"})
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		blob := extractBlob(t, syso, 0x8664, 0x0003)
		if !bytes.Contains(blob, utf16z("0.0.0.0")) {
			t.Error("в blob нет FileVersion строки 0.0.0.0")
		}
		if !bytes.Contains(blob, utf16z("dev")) {
			t.Error("в blob нет ProductVersion строки dev")
		}
		root, fixed := parseVersionBlob(t, blob)
		for i := 2; i <= 5; i++ {
			if fixed[i] != 0 {
				t.Errorf("fixed[%d] = %#x, ожидалось 0", i, fixed[i])
			}
		}
		checkStrings(t, root, wantStrings("dev", "0.0.0.0", ""))
	})

	t.Run("empty version defaults to dev", func(t *testing.T) {
		syso, err := Generate(Options{Arch: "amd64"})
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		blob := extractBlob(t, syso, 0x8664, 0x0003)
		root, _ := parseVersionBlob(t, blob)
		checkStrings(t, root, wantStrings("dev", "0.0.0.0", ""))
	})
}

// ---------------------------------------------------------------- 7. путь и запись

func TestDefaultOutputPath(t *testing.T) {
	root := filepath.Join("some", "root")
	got := DefaultOutputPath(root, "amd64")
	want := filepath.Join(root, "cmd", "ares", "rsrc_windows_amd64.syso")
	if got != want {
		t.Fatalf("DefaultOutputPath = %q, ожидалось %q", got, want)
	}
	got = DefaultOutputPath(".", "arm64")
	want = filepath.Join(".", "cmd", "ares", "rsrc_windows_arm64.syso")
	if got != want {
		t.Fatalf("DefaultOutputPath(.) = %q, ожидалось %q", got, want)
	}
}

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "deeper", "rsrc_windows_amd64.syso")
	if err := WriteFile(path, Options{Arch: "amd64", Version: "v0.0.0.84", Commit: "6b9c148"}); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("файл не создан: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("пустой .syso")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.Contains(data, []byte(".rsrc")) {
		t.Error("в файле нет ASCII .rsrc")
	}
	want, err := Generate(Options{Arch: "amd64", Version: "v0.0.0.84", Commit: "6b9c148"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !bytes.Equal(data, want) {
		t.Error("записанный файл отличается от Generate")
	}
	// Перезапись с другой версией меняет размер/байты.
	if err := WriteFile(path, Options{Arch: "amd64", Version: "v0.0.0.85", Commit: "6b9c148"}); err != nil {
		t.Fatalf("WriteFile #2: %v", err)
	}
	data2, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile #2: %v", err)
	}
	if bytes.Equal(data, data2) {
		t.Error("перезапись с другой версией не изменила файл")
	}
}

// ---------------------------------------------------------------- 8. SupportedArch

func TestSupportedArch(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386"} {
		if !SupportedArch(arch) {
			t.Errorf("SupportedArch(%q) = false, ожидалось true", arch)
		}
	}
	for _, arch := range []string{"", "riscv64", "wasm", "AMD64", "arm"} {
		if SupportedArch(arch) {
			t.Errorf("SupportedArch(%q) = true, ожидалось false", arch)
		}
	}
}
