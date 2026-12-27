//go:build ignore

// Genera el archivo COFF .syso (windows/amd64) que embebe FotoLista.exe.manifest
// como recurso RT_MANIFEST (ID 1) para activar estilos visuales ComCtl32 v6 y DPI PerMonitorV2.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "uso: go run tools/genmanifest/main.go <manifest.xml> <out.syso>\n")
		os.Exit(1)
	}
	manifest, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "error leyendo manifest: %v\n", err)
		os.Exit(1)
	}

	var rsrc bytes.Buffer
	writeDir := func(id uint32, offsetToData uint32) {
		// IMAGE_RESOURCE_DIRECTORY (16 bytes)
		binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // Characteristics
		binary.Write(&rsrc, binary.LittleEndian, uint32(0)) // TimeDateStamp
		binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MajorVersion
		binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // MinorVersion
		binary.Write(&rsrc, binary.LittleEndian, uint16(0)) // NumberOfNamedEntries
		binary.Write(&rsrc, binary.LittleEndian, uint16(1)) // NumberOfIdEntries
		// IMAGE_RESOURCE_DIRECTORY_ENTRY (8 bytes)
		binary.Write(&rsrc, binary.LittleEndian, id)
		binary.Write(&rsrc, binary.LittleEndian, offsetToData)
	}

	// Nivel 1: Tipo RT_MANIFEST (24) -> subdirectorio en offset 24
	writeDir(24, 0x80000000|24)
	// Nivel 2: ID 1 (CREATEPROCESS_MANIFEST_RESOURCE_ID) -> subdirectorio en offset 48
	writeDir(1, 0x80000000|48)
	// Nivel 3: Idioma 1033 (0x0409) -> entrada de datos en offset 72
	writeDir(1033, 72)

	// IMAGE_RESOURCE_DATA_ENTRY en offset 72 (16 bytes)
	dataOffset := uint32(88)
	binary.Write(&rsrc, binary.LittleEndian, dataOffset)           // OffsetToData (relocado con ADDR32NB)
	binary.Write(&rsrc, binary.LittleEndian, uint32(len(manifest))) // Size
	binary.Write(&rsrc, binary.LittleEndian, uint32(65001))        // CodePage (UTF-8)
	binary.Write(&rsrc, binary.LittleEndian, uint32(0))            // Reserved

	// Payload del manifest en offset 88, alineado a 4 bytes
	rsrc.Write(manifest)
	for rsrc.Len()%4 != 0 {
		rsrc.WriteByte(0)
	}

	rsrcBytes := rsrc.Bytes()
	const (
		fileHdrSize    = 20
		secHdrSize     = 40
		relocEntrySize = 10
	)
	rawDataPtr := uint32(fileHdrSize + secHdrSize)
	relocPtr := rawDataPtr + uint32(len(rsrcBytes))
	symTabPtr := relocPtr + relocEntrySize

	var coff bytes.Buffer

	// COFF File Header (20 bytes)
	binary.Write(&coff, binary.LittleEndian, uint16(0x8664)) // Machine: AMD64
	binary.Write(&coff, binary.LittleEndian, uint16(1))      // NumberOfSections
	binary.Write(&coff, binary.LittleEndian, uint32(0))      // TimeDateStamp
	binary.Write(&coff, binary.LittleEndian, symTabPtr)      // PointerToSymbolTable
	binary.Write(&coff, binary.LittleEndian, uint32(1))      // NumberOfSymbols
	binary.Write(&coff, binary.LittleEndian, uint16(0))      // SizeOfOptionalHeader
	binary.Write(&coff, binary.LittleEndian, uint16(0))      // Characteristics

	// Section Header ".rsrc" (40 bytes)
	coff.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	binary.Write(&coff, binary.LittleEndian, uint32(0))               // VirtualSize
	binary.Write(&coff, binary.LittleEndian, uint32(0))               // VirtualAddress
	binary.Write(&coff, binary.LittleEndian, uint32(len(rsrcBytes)))  // SizeOfRawData
	binary.Write(&coff, binary.LittleEndian, rawDataPtr)              // PointerToRawData
	binary.Write(&coff, binary.LittleEndian, relocPtr)                // PointerToRelocations
	binary.Write(&coff, binary.LittleEndian, uint32(0))               // PointerToLinenumbers
	binary.Write(&coff, binary.LittleEndian, uint16(1))               // NumberOfRelocations
	binary.Write(&coff, binary.LittleEndian, uint16(0))               // NumberOfLinenumbers
	binary.Write(&coff, binary.LittleEndian, uint32(0x40000040))      // INITIALIZED_DATA | MEM_READ

	// Section data
	coff.Write(rsrcBytes)

	// Relocation (10 bytes): IMAGE_REL_AMD64_ADDR32NB (0x0003) at offset 72
	binary.Write(&coff, binary.LittleEndian, uint32(72))     // VirtualAddress
	binary.Write(&coff, binary.LittleEndian, uint32(0))      // SymbolTableIndex (.rsrc)
	binary.Write(&coff, binary.LittleEndian, uint16(0x0003)) // Type: IMAGE_REL_AMD64_ADDR32NB

	// Symbol table (18 bytes): static symbol ".rsrc"
	coff.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	binary.Write(&coff, binary.LittleEndian, uint32(0)) // Value
	binary.Write(&coff, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	binary.Write(&coff, binary.LittleEndian, uint16(0)) // Type
	coff.WriteByte(3)                                   // StorageClass: IMAGE_SYM_CLASS_STATIC
	coff.WriteByte(0)                                   // NumberOfAuxSymbols

	// String table (4 bytes: solo tamaño)
	binary.Write(&coff, binary.LittleEndian, uint32(4))

	if err := os.WriteFile(os.Args[2], coff.Bytes(), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error escribiendo .syso: %v\n", err)
		os.Exit(1)
	}
}
