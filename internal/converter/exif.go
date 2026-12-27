package converter

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	// Máximo tamaño de datos TIFF dentro de un segmento JPEG APP1:
	// 65535 (máx uint16) - 2 (campo longitud) - 6 ("Exif\x00\x00") = 65527 bytes.
	maxJPEGExifPayload = 65527
	tagOrientation     = 0x0112
	tiffTypeShort      = 3
)

// ExtractRawEXIF extrae el bloque TIFF/EXIF crudo de un archivo HEIC/ISOBMFF.
// Devuelve (nil, false) si la imagen no contiene metadatos EXIF válidos.
func ExtractRawEXIF(heicData []byte) ([]byte, bool) {
	var metaPayload []byte

	eachBox(heicData, func(typ string, payload []byte) bool {
		if typ == "meta" && len(payload) >= 4 {
			// La caja 'meta' es una FullBox (4 bytes de versión y flags).
			metaPayload = payload[4:]
			return false
		}
		return true
	})

	if len(metaPayload) == 0 {
		return nil, false
	}

	itemID := findExifItemID(metaPayload)
	if itemID < 0 {
		return nil, false
	}

	raw, ok := readExifItemBytes(heicData, metaPayload, itemID)
	if !ok || len(raw) < 4 {
		return nil, false
	}

	// Según ISO/IEC 23008-12, el bloque Exif empieza con un entero big-endian de 4 bytes
	// que indica el desplazamiento hasta la cabecera TIFF ("II*\0" o "MM\0*").
	tiffOffset := int(binary.BigEndian.Uint32(raw[0:4]))
	start := 4 + tiffOffset
	if start < 4 || start+8 > len(raw) {
		return nil, false
	}

	tiff := raw[start:]
	if !isValidTIFFHeader(tiff) {
		return nil, false
	}

	out := make([]byte, len(tiff))
	copy(out, tiff)
	return out, true
}

// NormalizeEXIFOrientation devuelve una copia del bloque TIFF con la etiqueta
// Orientation (0x0112) de IFD0 ajustada a 1 (normal), evitando doble rotación
// cuando el decodificador HEIC ya ha rotado los píxeles.
func NormalizeEXIFOrientation(tiff []byte) []byte {
	if !isValidTIFFHeader(tiff) {
		return tiff
	}
	out := make([]byte, len(tiff))
	copy(out, tiff)

	var bo binary.ByteOrder
	if out[0] == 'I' && out[1] == 'I' {
		bo = binary.LittleEndian
	} else {
		bo = binary.BigEndian
	}

	ifdOffset := int(bo.Uint32(out[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(out) {
		return out
	}

	numEntries := int(bo.Uint16(out[ifdOffset : ifdOffset+2]))
	entriesStart := ifdOffset + 2

	for i := 0; i < numEntries; i++ {
		entry := entriesStart + i*12
		if entry+12 > len(out) {
			break
		}
		tag := bo.Uint16(out[entry : entry+2])
		dataType := bo.Uint16(out[entry+2 : entry+4])
		count := bo.Uint32(out[entry+4 : entry+8])

		if tag == tagOrientation && dataType == tiffTypeShort && count == 1 {
			bo.PutUint16(out[entry+8:entry+10], 1)
			out[entry+10] = 0
			out[entry+11] = 0
			break
		}
	}

	return out
}

// InjectEXIFIntoJPEG inserta un segmento APP1 EXIF justo tras el marcador SOI (FF D8).
// Si no hay EXIF o supera el límite de 64 KB del segmento APP1, devuelve el JPEG intacto.
func InjectEXIFIntoJPEG(jpegData, tiff []byte) ([]byte, error) {
	if len(jpegData) < 2 || jpegData[0] != 0xFF || jpegData[1] != 0xD8 {
		return nil, errors.New("datos JPEG inválidos: falta marcador SOI")
	}
	if len(tiff) == 0 || len(tiff) > maxJPEGExifPayload || !isValidTIFFHeader(tiff) {
		return jpegData, nil
	}

	segLen := uint16(2 + 6 + len(tiff))
	var out bytes.Buffer
	out.Grow(len(jpegData) + 4 + 6 + len(tiff))

	// SOI
	out.Write(jpegData[:2])
	// APP1 marker + length + "Exif\x00\x00" + TIFF
	out.WriteByte(0xFF)
	out.WriteByte(0xE1)
	out.WriteByte(byte(segLen >> 8))
	out.WriteByte(byte(segLen))
	out.WriteString("Exif\x00\x00")
	out.Write(tiff)
	// Resto del flujo JPEG
	out.Write(jpegData[2:])

	return out.Bytes(), nil
}

func isValidTIFFHeader(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	if b[0] == 'I' && b[1] == 'I' && b[2] == 0x2A && b[3] == 0x00 {
		return true
	}
	if b[0] == 'M' && b[1] == 'M' && b[2] == 0x00 && b[3] == 0x2A {
		return true
	}
	return false
}

func eachBox(b []byte, fn func(typ string, payload []byte) bool) {
	off := 0
	for off+8 <= len(b) {
		size := uint64(binary.BigEndian.Uint32(b[off : off+4]))
		typ := string(b[off+4 : off+8])
		hdr := 8

		if size == 1 {
			if off+16 > len(b) {
				return
			}
			size = binary.BigEndian.Uint64(b[off+8 : off+16])
			hdr = 16
		} else if size == 0 {
			size = uint64(len(b) - off)
		}

		if size < uint64(hdr) || uint64(off)+size > uint64(len(b)) {
			return
		}

		if !fn(typ, b[off+hdr:off+int(size)]) {
			return
		}
		off += int(size)
	}
}

func findExifItemID(meta []byte) int {
	id := -1

	eachBox(meta, func(typ string, payload []byte) bool {
		if typ != "iinf" || len(payload) < 6 {
			return true
		}

		start := 6
		if payload[0] != 0 {
			start = 8
		}
		if start > len(payload) {
			return false
		}

		eachBox(payload[start:], func(t string, p []byte) bool {
			if t != "infe" || len(p) < 12 {
				return true
			}
			var itemID int
			var itemType string
			if p[0] == 2 && len(p) >= 12 {
				itemID = int(binary.BigEndian.Uint16(p[4:6]))
				itemType = string(p[8:12])
			} else if p[0] >= 3 && len(p) >= 14 {
				itemID = int(binary.BigEndian.Uint32(p[4:8]))
				itemType = string(p[10:14])
			} else {
				return true
			}

			if itemType == "Exif" {
				id = itemID
				return false
			}
			return true
		})

		return false
	})

	return id
}

type ilocSpan struct {
	offset uint64
	length uint64
}

func readExifItemBytes(fileData, meta []byte, targetID int) ([]byte, bool) {
	var spans []ilocSpan
	var method int
	var found bool

	eachBox(meta, func(typ string, p []byte) bool {
		if typ != "iloc" || len(p) < 8 {
			return true
		}

		version := p[0]
		offsetSize := int(p[4] >> 4)
		lengthSize := int(p[4] & 0x0F)
		baseOffsetSize := int(p[5] >> 4)
		indexSize := int(p[5] & 0x0F)

		off := 8
		var itemCount int
		if version < 2 {
			itemCount = int(binary.BigEndian.Uint16(p[6:8]))
		} else {
			if len(p) < 10 {
				return false
			}
			itemCount = int(binary.BigEndian.Uint32(p[6:10]))
			off = 10
		}

		for i := 0; i < itemCount; i++ {
			var id int
			if version < 2 {
				if off+2 > len(p) {
					return false
				}
				id = int(binary.BigEndian.Uint16(p[off : off+2]))
				off += 2
			} else {
				if off+4 > len(p) {
					return false
				}
				id = int(binary.BigEndian.Uint32(p[off : off+4]))
				off += 4
			}

			m := 0
			if version == 1 || version == 2 {
				if off+2 > len(p) {
					return false
				}
				m = int(binary.BigEndian.Uint16(p[off:off+2]) & 0x0F)
				off += 2
			}

			if off+2 > len(p) {
				return false
			}
			off += 2 // data_reference_index

			base, ok := readBigUint(p, &off, baseOffsetSize)
			if !ok {
				return false
			}

			if off+2 > len(p) {
				return false
			}
			extents := int(binary.BigEndian.Uint16(p[off : off+2]))
			off += 2

			var itemSpans []ilocSpan
			for e := 0; e < extents; e++ {
				if (version == 1 || version == 2) && indexSize > 0 {
					if _, ok := readBigUint(p, &off, indexSize); !ok {
						return false
					}
				}
				eo, ok1 := readBigUint(p, &off, offsetSize)
				el, ok2 := readBigUint(p, &off, lengthSize)
				if !ok1 || !ok2 {
					return false
				}
				if id == targetID {
					itemSpans = append(itemSpans, ilocSpan{
						offset: base + eo,
						length: el,
					})
				}
			}

			if id == targetID {
				spans = itemSpans
				method = m
				found = true
				return false
			}
		}

		return false
	})

	if !found || len(spans) == 0 {
		return nil, false
	}

	var source []byte
	switch method {
	case 0:
		source = fileData
	case 1:
		source = findIDATPayload(meta)
	default:
		return nil, false
	}
	if len(source) == 0 {
		return nil, false
	}

	var buf bytes.Buffer
	for _, s := range spans {
		if s.offset > uint64(len(source)) || s.length > uint64(len(source))-s.offset {
			return nil, false
		}
		buf.Write(source[s.offset : s.offset+s.length])
	}
	return buf.Bytes(), true
}

func findIDATPayload(meta []byte) []byte {
	var out []byte
	eachBox(meta, func(typ string, p []byte) bool {
		if typ == "idat" {
			out = p
			return false
		}
		return true
	})
	return out
}

func readBigUint(b []byte, off *int, size int) (uint64, bool) {
	if size == 0 {
		return 0, true
	}
	if *off+size > len(b) {
		return 0, false
	}
	var v uint64
	for i := 0; i < size; i++ {
		v = (v << 8) | uint64(b[*off+i])
	}
	*off += size
	return v, true
}
