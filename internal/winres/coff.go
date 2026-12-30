package winres

import "encoding/binary"

// COFF-объект: один файл, одна секция .rsrc, один символ (section symbol .rsrc)
// и одна релокация — ADDR32NB на поле IMAGE_RESOURCE_DATA_ENTRY.OffsetToData.
//
// Релокация обязательна: смещение blob-а в .rsrc задаётся относительно начала
// секции, а Windows ждёт в OffsetToData RVA образа, поэтому линкер (Go
// cmd/link addpersrc) патчит это поле значением "RVA секции .rsrc + addend".
// Без релокации ресурс в собранном exe не находится (GetFileVersionInfoSize →
// ERROR_RESOURCE_TYPE_NOT_FOUND).
const (
	coffHeaderSize        = 20 // IMAGE_FILE_HEADER
	coffSectionHeaderSize = 40 // IMAGE_SECTION_HEADER
	coffRawDataOffset     = coffHeaderSize + coffSectionHeaderSize
	coffRelocSize         = 10 // IMAGE_RELOCATION
	coffSymbolSize        = 18 // IMAGE_SYMBOL
	rsrcSectionName       = ".rsrc\x00\x00\x00"
	// IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ — ровно тот набор, который
	// Go-линкер (cmd/link/internal/loadpe) отображает на SRODATA и кладёт в Resources.
	rsrcSectionCharacteristics = 0x40000040
	// IMAGE_SYM_CLASS_STATIC: section symbol (issect в loadpe: STATIC + Type 0 + имя с '.').
	symClassStatic = 3
	// Номера секций/символов: одна секция, один символ.
	rsrcSectionNumber = 1
	rsrcSymbolIndex   = 0
)

// machineForArch возвращает IMAGE_FILE_HEADER.Machine и тип релокации ADDR32NB
// (objabi.R_PEIMAGEOFF) для GOARCH.
func machineForArch(arch string) (machine uint16, relocType uint16, ok bool) {
	switch arch {
	case "amd64":
		return 0x8664, 0x0003, true // IMAGE_REL_AMD64_ADDR32NB
	case "arm64":
		return 0xaa64, 0x0002, true // IMAGE_REL_ARM64_ADDR32NB
	case "386":
		return 0x014c, 0x0007, true // IMAGE_REL_I386_DIR32NB
	}
	return 0, 0, false
}

// buildCOFF собирает COFF-объект:
//
//	IMAGE_FILE_HEADER + IMAGE_SECTION_HEADER (".rsrc")
//	+ данные секции (выровнены на 4)
//	+ IMAGE_RELOCATION (ADDR32NB по offset поля OffsetToData data entry)
//	+ символ секции ".rsrc" (STATIC, section 1, value 0)
//	+ строковая таблица COFF (только длина 4)
//
// TimeDateStamp = 0 (детерминизм). relocField — смещение поля OffsetToData
// внутри секции; его текущее значение (смещение blob-а) служит addend-ом.
func buildCOFF(machine, relocType uint16, rsrc []byte, relocField uint32) []byte {
	if rem := len(rsrc) % 4; rem != 0 {
		rsrc = append(rsrc, make([]byte, 4-rem)...)
	}
	relocOff := coffRawDataOffset + len(rsrc)
	symOff := relocOff + coffRelocSize
	if pad := symOff % 4; pad != 0 {
		symOff += 4 - pad
	}
	strOff := symOff + coffSymbolSize
	total := strOff + 4 // строковая таблица: 4 байта длины (пустая)

	out := make([]byte, total)
	// IMAGE_FILE_HEADER
	binary.LittleEndian.PutUint16(out[0:], machine)
	binary.LittleEndian.PutUint16(out[2:], 1)              // NumberOfSections
	binary.LittleEndian.PutUint32(out[8:], uint32(symOff)) // PointerToSymbolTable
	binary.LittleEndian.PutUint32(out[12:], 1)             // NumberOfSymbols
	// TimeDateStamp(4..8), SizeOfOptionalHeader(16..18), Characteristics(18..20) = 0
	// IMAGE_SECTION_HEADER
	sec := out[coffHeaderSize:coffRawDataOffset]
	copy(sec[0:8], rsrcSectionName)
	// VirtualSize(8..12), VirtualAddress(12..16) = 0
	binary.LittleEndian.PutUint32(sec[16:], uint32(len(rsrc))) // SizeOfRawData
	binary.LittleEndian.PutUint32(sec[20:], coffRawDataOffset) // PointerToRawData
	binary.LittleEndian.PutUint32(sec[24:], uint32(relocOff))  // PointerToRelocations
	binary.LittleEndian.PutUint16(sec[32:], 1)                 // NumberOfRelocations
	binary.LittleEndian.PutUint32(sec[36:], rsrcSectionCharacteristics)

	copy(out[coffRawDataOffset:], rsrc)

	// IMAGE_RELOCATION: VirtualAddress(4) SymbolTableIndex(4) Type(2)
	rel := out[relocOff : relocOff+coffRelocSize]
	binary.LittleEndian.PutUint32(rel[0:], relocField)
	binary.LittleEndian.PutUint32(rel[4:], rsrcSymbolIndex)
	binary.LittleEndian.PutUint16(rel[8:], relocType)

	// IMAGE_SYMBOL: Name(8) Value(4) SectionNumber(2) Type(2) StorageClass(1) NumberOfAuxSymbols(1)
	sym := out[symOff : symOff+coffSymbolSize]
	copy(sym[0:8], rsrcSectionName)
	binary.LittleEndian.PutUint16(sym[12:], rsrcSectionNumber)
	binary.LittleEndian.PutUint16(sym[14:], 0) // Type
	sym[16] = symClassStatic                   // StorageClass
	sym[17] = 0                                // NumberOfAuxSymbols
	// Строковая таблица COFF: 4 байта длины (сама длина, строк нет).
	binary.LittleEndian.PutUint32(out[strOff:], 4)
	return out
}
