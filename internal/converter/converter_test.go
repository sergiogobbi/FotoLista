package converter

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestScanPathsAndDestinationPath(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "Vacaciones", "Dia1")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	files := []string{
		filepath.Join(root, "foto1.heic"),
		filepath.Join(sub, "playa.HEIF"),
		filepath.Join(sub, "nota.txt"),
		filepath.Join(sub, "ya_convertida.jpg"),
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	items, err := ScanPaths([]string{root, filepath.Join(root, "foto1.heic")})
	if err != nil {
		t.Fatalf("ScanPaths falló: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("se esperaban 2 fotos HEIC/HEIF sin duplicados, got %d: %+v", len(items), items)
	}

	destRoot := filepath.Join(t.TempDir(), "Salida")
	gotDest := make(map[string]bool)
	for _, it := range items {
		d := DestinationPath(destRoot, it)
		rel, err := filepath.Rel(destRoot, d)
		if err != nil {
			t.Fatal(err)
		}
		gotDest[filepath.ToSlash(rel)] = true
	}

	if !gotDest["foto1.jpg"] {
		t.Errorf("falta destino foto1.jpg en %+v", gotDest)
	}
	if !gotDest["Vacaciones/Dia1/playa.jpg"] {
		t.Errorf("falta destino con subcarpetas Vacaciones/Dia1/playa.jpg en %+v", gotDest)
	}
}

func TestNormalizeOrientationAndInjectEXIF(t *testing.T) {
	// Construye un bloque TIFF little-endian mínimo con Orientation=6 y Make="FotoLista".
	tiff := buildMinimalTIFF(6, "FotoLista")
	norm := NormalizeEXIFOrientation(tiff)

	if got := readTIFFOrientationLE(norm); got != 1 {
		t.Fatalf("Orientation normalizada = %d, se esperaba 1", got)
	}
	if !bytes.Contains(norm, []byte("FotoLista")) {
		t.Fatalf("la normalización perdió la etiqueta Make")
	}

	// Genera un JPEG mínimo e inyecta el EXIF normalizado.
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	var jbuf bytes.Buffer
	if err := jpeg.Encode(&jbuf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}

	withExif, err := InjectEXIFIntoJPEG(jbuf.Bytes(), norm)
	if err != nil {
		t.Fatalf("InjectEXIFIntoJPEG falló: %v", err)
	}
	if !bytes.Contains(withExif, []byte("Exif\x00\x00")) {
		t.Fatalf("el JPEG resultante no contiene el segmento APP1 Exif")
	}
	if !bytes.Contains(withExif, []byte("FotoLista")) {
		t.Fatalf("el JPEG resultante no conserva el dato Make del EXIF")
	}

	decoded, err := jpeg.Decode(bytes.NewReader(withExif))
	if err != nil {
		t.Fatalf("el JPEG con EXIF inyectado no es válido: %v", err)
	}
	if decoded.Bounds().Dx() != 16 || decoded.Bounds().Dy() != 16 {
		t.Fatalf("dimensiones inesperadas tras decodificar JPEG: %v", decoded.Bounds())
	}
}

func TestConvertBatchRealHEIC(t *testing.T) {
	samplePath := findSampleHEIC(t, "exif.heic")
	sampleBytes, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}

	// Verificar extracción EXIF sobre un HEIC real.
	rawTIFF, hasExif := ExtractRawEXIF(sampleBytes)
	if !hasExif || len(rawTIFF) < 8 {
		t.Fatalf("no se extrajo EXIF de %s", samplePath)
	}

	srcRoot := t.TempDir()
	subDir := filepath.Join(srcRoot, "Viaje", "Dia1")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	orig1 := filepath.Join(srcRoot, "portada.heic")
	orig2 := filepath.Join(subDir, "paisaje.HEIC")
	if err := os.WriteFile(orig1, sampleBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orig2, sampleBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	items, err := ScanPaths([]string{srcRoot})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("se esperaban 2 archivos, got %d", len(items))
	}

	// 1. Conversión conservando EXIF y alta calidad (95).
	destHigh := t.TempDir()
	summary := ConvertBatch(context.Background(), items, Options{
		DestDir:   destHigh,
		Quality:   95,
		StripEXIF: false,
		Workers:   2,
	}, nil)

	if summary.Converted != 2 || summary.Skipped != 0 || summary.Errors != 0 {
		t.Fatalf("resumen inesperado en primera pasada: %+v", summary)
	}

	out1 := filepath.Join(destHigh, "portada.jpg")
	out2 := filepath.Join(destHigh, "Viaje", "Dia1", "paisaje.jpg")
	out1Bytes, err := os.ReadFile(out1)
	if err != nil {
		t.Fatalf("no se generó %s: %v", out1, err)
	}
	if _, err := os.Stat(out2); err != nil {
		t.Fatalf("no se replicó subcarpeta en %s: %v", out2, err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out1Bytes)); err != nil {
		t.Fatalf("JPG generado inválido: %v", err)
	}
	if !bytes.Contains(out1Bytes, []byte("Exif\x00\x00")) {
		t.Errorf("se esperaba conservar EXIF cuando StripEXIF=false")
	}

	// 2. Comprobar que los originales siguen intactos byte a byte.
	afterOrig1, err := os.ReadFile(orig1)
	if err != nil || !bytes.Equal(afterOrig1, sampleBytes) {
		t.Fatalf("el archivo original %s fue modificado o eliminado", orig1)
	}

	// 3. Segunda pasada sobre el mismo destino: debe omitir ambos JPG existentes sin sobrescribir.
	sentinel := []byte("NO-SOBRESCRIBIR")
	if err := os.WriteFile(out1, sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	summary2 := ConvertBatch(context.Background(), items, Options{
		DestDir: destHigh,
		Quality: 95,
	}, nil)
	if summary2.Converted != 0 || summary2.Skipped != 2 || summary2.Errors != 0 {
		t.Fatalf("se esperaba omitir 2 existentes, got %+v", summary2)
	}
	gotSentinel, _ := os.ReadFile(out1)
	if !bytes.Equal(gotSentinel, sentinel) {
		t.Fatalf("se sobrescribió un JPG que ya existía")
	}

	// 4. Conversión con StripEXIF=true y baja calidad (30): sin EXIF y menor tamaño.
	destLow := t.TempDir()
	summaryLow := ConvertBatch(context.Background(), items[:1], Options{
		DestDir:   destLow,
		Quality:   30,
		StripEXIF: true,
	}, nil)
	if summaryLow.Converted != 1 || summaryLow.Errors != 0 {
		t.Fatalf("error en conversión sin EXIF: %+v", summaryLow)
	}
	lowBytes, err := os.ReadFile(filepath.Join(destLow, "portada.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(lowBytes, []byte("Exif\x00\x00")) {
		t.Errorf("no debía contener EXIF cuando StripEXIF=true")
	}
	if len(lowBytes) >= len(out1Bytes) {
		t.Errorf("calidad 30 (%d bytes) debería ser más ligera que calidad 95 (%d bytes)", len(lowBytes), len(out1Bytes))
	}
}

func findSampleHEIC(t *testing.T, name string) string {
	t.Helper()
	goBin := "go"
	if _, err := exec.LookPath(goBin); err != nil {
		goBin = filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	}
	cmd := exec.Command(goBin, "list", "-m", "-f", "{{.Dir}}", "github.com/gen2brain/heic")
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("no se pudo localizar testdata de gen2brain/heic: %v", err)
	}
	dir := strings.TrimSpace(string(out))
	p := filepath.Join(dir, "testdata", name)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("no se encontró %s: %v", p, err)
	}
	return p
}

func buildMinimalTIFF(orientation uint16, makeStr string) []byte {
	var b bytes.Buffer
	// Cabecera TIFF little-endian: "II", 42, IFD0 en offset 8
	b.Write([]byte{'I', 'I', 0x2A, 0x00})
	binary.Write(&b, binary.LittleEndian, uint32(8))
	// IFD0: 2 entradas (Orientation + Make)
	binary.Write(&b, binary.LittleEndian, uint16(2))
	// Entrada 1: Orientation (0x0112), SHORT (3), count 1, value = orientation
	binary.Write(&b, binary.LittleEndian, uint16(tagOrientation))
	binary.Write(&b, binary.LittleEndian, uint16(tiffTypeShort))
	binary.Write(&b, binary.LittleEndian, uint32(1))
	binary.Write(&b, binary.LittleEndian, orientation)
	binary.Write(&b, binary.LittleEndian, uint16(0))
	// Entrada 2: Make (0x010F), ASCII (2), count = len+1, offset = 8 + 2 + 2*12 + 4 = 38
	makeBytes := append([]byte(makeStr), 0)
	binary.Write(&b, binary.LittleEndian, uint16(0x010F))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint32(len(makeBytes)))
	binary.Write(&b, binary.LittleEndian, uint32(38))
	// Siguiente IFD = 0
	binary.Write(&b, binary.LittleEndian, uint32(0))
	// Valor ASCII de Make en offset 38
	b.Write(makeBytes)
	return b.Bytes()
}

func readTIFFOrientationLE(tiff []byte) uint16 {
	ifdOff := int(binary.LittleEndian.Uint32(tiff[4:8]))
	n := int(binary.LittleEndian.Uint16(tiff[ifdOff : ifdOff+2]))
	for i := 0; i < n; i++ {
		e := ifdOff + 2 + i*12
		if binary.LittleEndian.Uint16(tiff[e:e+2]) == tagOrientation {
			return binary.LittleEndian.Uint16(tiff[e+8 : e+10])
		}
	}
	return 0
}
