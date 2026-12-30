package winres

import "encoding/binary"

// Размеры структур дерева ресурсов (Win32 IMAGE_RESOURCE_*).
const (
	rsrcDirSize       = 16 // IMAGE_RESOURCE_DIRECTORY
	rsrcEntrySize     = 8  // IMAGE_RESOURCE_DIRECTORY_ENTRY
	rsrcDataEntrySize = 16 // IMAGE_RESOURCE_DATA_ENTRY
	rsrcSubdirFlag    = 0x80000000
	rsrcTypeVersion   = 16 // RT_VERSION
	rsrcIDVersion     = 1
)

// buildResourceSection собирает секцию .rsrc: дерево ресурсов
// RT_VERSION(16) → id 1 → lang 0x0409 → data entry (codepage 1200) → blob
// VS_VERSION_INFO. Смещения считаются от начала секции; данные выровнены на 4 байта.
//
// Второе значение — смещение поля IMAGE_RESOURCE_DATA_ENTRY.OffsetToData внутри
// секции (поле содержит смещение blob-а от начала секции и патчится линкером по
// релокации ADDR32NB в RVA образа).
func buildResourceSection(blob []byte) ([]byte, uint32) {
	const dirWithEntry = rsrcDirSize + rsrcEntrySize
	rootDirOff := 0
	typeDirOff := rootDirOff + dirWithEntry
	nameDirOff := typeDirOff + dirWithEntry
	dataEntryOff := nameDirOff + dirWithEntry
	blobOff := dataEntryOff + rsrcDataEntrySize

	total := blobOff + len(blob)
	if rem := total % 4; rem != 0 {
		total += 4 - rem
	}
	out := make([]byte, total)

	// writeDir пишет IMAGE_RESOURCE_DIRECTORY (1 id entry) и её единственную запись.
	writeDir := func(off int, id, target uint32, targetIsDir bool) {
		h := out[off : off+rsrcDirSize]
		binary.LittleEndian.PutUint16(h[12:], 0) // NumberOfNamedEntries
		binary.LittleEndian.PutUint16(h[14:], 1) // NumberOfIdEntries
		e := out[off+rsrcDirSize : off+rsrcDirSize+rsrcEntrySize]
		binary.LittleEndian.PutUint32(e[0:], id)
		t := target
		if targetIsDir {
			t |= rsrcSubdirFlag
		}
		binary.LittleEndian.PutUint32(e[4:], t)
	}
	writeDir(rootDirOff, rsrcTypeVersion, uint32(typeDirOff), true)
	writeDir(typeDirOff, rsrcIDVersion, uint32(nameDirOff), true)
	writeDir(nameDirOff, langEnglishUS, uint32(dataEntryOff), false)

	de := out[dataEntryOff : dataEntryOff+rsrcDataEntrySize]
	binary.LittleEndian.PutUint32(de[0:], uint32(blobOff)) // OffsetToData
	binary.LittleEndian.PutUint32(de[4:], uint32(len(blob)))
	binary.LittleEndian.PutUint32(de[8:], 1200) // CodePage (Unicode)
	binary.LittleEndian.PutUint32(de[12:], 0)   // Reserved
	copy(out[blobOff:], blob)
	return out, uint32(dataEntryOff)
}
