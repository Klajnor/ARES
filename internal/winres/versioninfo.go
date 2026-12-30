package winres

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// VS_FIXEDFILEINFO: сигнатура, версия структуры и константы.
const (
	fixedFileInfoSize = 52
	fixedSignature    = 0xFEEF04BD
	fixedStrucVersion = 0x00010000
	fixedFileFlags    = 0x0000003F // dwFileFlagsMask (versioned/prerelease/patched/private/debug/special)
	fixedFileOS       = 0x00040004 // VOS_NT_WINDOWS32
	fixedFileType     = 0x00000001 // VFT_APP
)

// Language/code page of the single StringTable: en-US (0x0409), Unicode (1200 = 0x04B0).
const (
	langEnglishUS = 0x0409
	codePageUni   = 0x04B0
)

// block — узел дерева VS_VERSION_INFO. value уже в нужной кодировке (для строк —
// UTF-16LE с завершающим NUL), valueLen — wValueLength (для корня и Var —
// байты, для строковых блоков — число WCHAR значения включая NUL).
type block struct {
	key      string
	value    []byte
	valueLen uint16
	typ      uint16
	children []*block
}

// bytes сериализует блок: wLength(2) wValueLength(2) wType(2), szKey (UTF-16LE+NUL),
// паддинг до 4, value, паддинг до 4, дети; wLength — фактическая длина блока.
func (b *block) bytes() []byte {
	var buf bytes.Buffer
	buf.Write(make([]byte, 6))
	buf.Write(utf16z(b.key))
	pad4(&buf)
	if len(b.value) > 0 {
		buf.Write(b.value)
		pad4(&buf)
	}
	for _, c := range b.children {
		buf.Write(c.bytes())
	}
	out := buf.Bytes()
	binary.LittleEndian.PutUint16(out[0:2], uint16(len(out)))
	binary.LittleEndian.PutUint16(out[2:4], b.valueLen)
	binary.LittleEndian.PutUint16(out[4:6], b.typ)
	return out
}

// pad4 дополняет буфер нулями до границы 4 байт.
func pad4(buf *bytes.Buffer) {
	if rem := buf.Len() % 4; rem != 0 {
		buf.Write(make([]byte, 4-rem))
	}
}

// utf16z кодирует s в UTF-16LE с завершающим NUL.
func utf16z(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, (len(u)+1)*2)
	for _, c := range u {
		out = append(out, byte(c), byte(c>>8))
	}
	return append(out, 0, 0)
}

// fixedFileInfo формирует 52-байтный VS_FIXEDFILEINFO (13 LE uint32).
func fixedFileInfo(n VersionNumbers) []byte {
	out := make([]byte, fixedFileInfoSize)
	put := func(i int, v uint32) { binary.LittleEndian.PutUint32(out[i*4:], v) }
	ms := uint32(n[0])<<16 | uint32(n[1])
	ls := uint32(n[2])<<16 | uint32(n[3])
	put(0, fixedSignature)
	put(1, fixedStrucVersion)
	put(2, ms) // dwFileVersionMS
	put(3, ls) // dwFileVersionLS
	put(4, ms) // dwProductVersionMS
	put(5, ls) // dwProductVersionLS
	put(6, fixedFileFlags)
	put(7, 0) // dwFileFlags
	put(8, fixedFileOS)
	put(9, fixedFileType)
	put(10, 0) // dwFileSubtype
	put(11, 0) // dwFileDateMS
	put(12, 0) // dwFileDateLS
	return out
}

// stringBlock — строковый блок String (wType=1, wValueLength = число WCHAR значения
// включая завершающий NUL).
func stringBlock(name, value string) *block {
	v := utf16z(value)
	return &block{
		key:      name,
		value:    v,
		valueLen: uint16(len(v) / 2),
		typ:      1,
	}
}

// buildVersionInfo собирает VS_VERSION_INFO (в фиксированном порядке, детерминизм).
func buildVersionInfo(opts Options) []byte {
	m := resolveMeta(opts)
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "dev"
	}
	commit := strings.TrimSpace(opts.Commit)
	nums := ParseVersion(version)
	fileVersion := fmt.Sprintf("%d.%d.%d.%d", nums[0], nums[1], nums[2], nums[3])

	stringsBlocks := []*block{
		stringBlock("FileDescription", m.fileDescription),
		stringBlock("FileVersion", fileVersion),
		stringBlock("ProductVersion", version),
		stringBlock("ProductName", m.productName),
		stringBlock("CompanyName", m.companyName),
		stringBlock("LegalCopyright", m.legalCopyright),
		stringBlock("InternalName", m.internalName),
		stringBlock("OriginalFilename", m.originalFilename),
	}
	if commit != "" {
		stringsBlocks = append(stringsBlocks, stringBlock("Comments", "commit "+commit))
	}

	table := &block{
		key:      fmt.Sprintf("%04x%04x", langEnglishUS, 1200),
		typ:      1,
		children: stringsBlocks,
	}
	stringFileInfo := &block{
		key:      "StringFileInfo",
		typ:      1,
		children: []*block{table},
	}
	translation := make([]byte, 4)
	binary.LittleEndian.PutUint16(translation[0:], langEnglishUS)
	binary.LittleEndian.PutUint16(translation[2:], codePageUni)
	varFile := &block{
		key:      "Translation",
		value:    translation,
		valueLen: uint16(len(translation)),
		typ:      0,
	}
	varFileInfo := &block{
		key:      "VarFileInfo",
		typ:      1,
		children: []*block{varFile},
	}
	root := &block{
		key:      "VS_VERSION_INFO",
		value:    fixedFileInfo(nums),
		valueLen: fixedFileInfoSize,
		typ:      0,
		children: []*block{stringFileInfo, varFileInfo},
	}
	return root.bytes()
}
