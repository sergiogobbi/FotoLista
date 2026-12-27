package converter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/gen2brain/heic"
)

// Options configura una ejecución de conversión por lotes.
type Options struct {
	DestDir   string
	Quality   int  // 1..100 (por defecto 90)
	StripEXIF bool // true elimina metadatos EXIF/GPS por privacidad
	Workers   int  // <=0 usa un valor automático según CPU
}

// FileStatus indica el resultado de procesar un archivo individual.
type FileStatus string

const (
	StatusConverted FileStatus = "converted"
	StatusSkipped   FileStatus = "skipped"
	StatusError     FileStatus = "error"
	StatusCanceled  FileStatus = "canceled"
)

// ProgressEvent informa el avance tras procesar cada archivo.
type ProgressEvent struct {
	Total       int
	Completed   int
	Converted   int
	Skipped     int
	Errors      int
	CurrentFile string
	DestPath    string
	Status      FileStatus
	Err         error
}

// FileFailure guarda el detalle de un archivo que falló al convertirse.
type FileFailure struct {
	SourcePath string
	Err        error
}

// Summary resume el resultado final de un lote.
type Summary struct {
	Total     int
	Converted int
	Skipped   int
	Errors    int
	Canceled  bool
	Failures  []FileFailure
}

// ConvertBatch convierte todas las fotos de items a JPG dentro de opts.DestDir.
// Conserva intactos los originales, replica la estructura de subcarpetas y omite
// cualquier archivo .jpg que ya exista en destino.
func ConvertBatch(ctx context.Context, items []SourceItem, opts Options, onProgress func(ProgressEvent)) Summary {
	summary := Summary{Total: len(items)}
	if len(items) == 0 {
		return summary
	}

	quality := opts.Quality
	if quality < 1 {
		quality = 90
	} else if quality > 100 {
		quality = 100
	}

	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers > 4 {
			workers = 4
		}
		if workers < 1 {
			workers = 1
		}
	}
	if workers > len(items) {
		workers = len(items)
	}

	if err := os.MkdirAll(opts.DestDir, 0o755); err != nil {
		summary.Errors = len(items)
		for _, it := range items {
			summary.Failures = append(summary.Failures, FileFailure{
				SourcePath: it.SourcePath,
				Err:        fmt.Errorf("no se pudo crear carpeta de destino: %w", err),
			})
		}
		return summary
	}

	// Evita carreras si dos rutas de origen distintas apuntan al mismo destino dentro del mismo lote.
	var claimMu sync.Mutex
	claimedDest := make(map[string]struct{}, len(items))
	claimDest := func(destPath string) bool {
		key := normalizePathKey(destPath)
		claimMu.Lock()
		defer claimMu.Unlock()
		if _, exists := claimedDest[key]; exists {
			return false
		}
		claimedDest[key] = struct{}{}
		return true
	}

	jobs := make(chan SourceItem)
	var mu sync.Mutex
	completed := 0

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for item := range jobs {
				if ctx.Err() != nil {
					mu.Lock()
					summary.Canceled = true
					mu.Unlock()
					continue
				}

				destPath := DestinationPath(opts.DestDir, item)
				status, err := convertOne(ctx, item, destPath, quality, opts.StripEXIF, claimDest)

				mu.Lock()
				completed++
				switch status {
				case StatusConverted:
					summary.Converted++
				case StatusSkipped:
					summary.Skipped++
				case StatusCanceled:
					summary.Canceled = true
				default:
					summary.Errors++
					summary.Failures = append(summary.Failures, FileFailure{
						SourcePath: item.SourcePath,
						Err:        err,
					})
				}
				ev := ProgressEvent{
					Total:       summary.Total,
					Completed:   completed,
					Converted:   summary.Converted,
					Skipped:     summary.Skipped,
					Errors:      summary.Errors,
					CurrentFile: item.RelPath,
					DestPath:    destPath,
					Status:      status,
					Err:         err,
				}
				cb := onProgress
				mu.Unlock()

				if cb != nil {
					cb(ev)
				}
			}
		}()
	}

sendLoop:
	for _, it := range items {
		select {
		case <-ctx.Done():
			mu.Lock()
			summary.Canceled = true
			mu.Unlock()
			break sendLoop
		case jobs <- it:
		}
	}
	close(jobs)
	wg.Wait()

	if ctx.Err() != nil {
		summary.Canceled = true
	}
	return summary
}

func convertOne(
	ctx context.Context,
	item SourceItem,
	destPath string,
	quality int,
	stripEXIF bool,
	claimDest func(string) bool,
) (FileStatus, error) {
	if ctx.Err() != nil {
		return StatusCanceled, ctx.Err()
	}

	// Si ya existe el JPG en destino, lo omitimos sin sobrescribir.
	if _, err := os.Stat(destPath); err == nil {
		return StatusSkipped, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return StatusError, fmt.Errorf("no se pudo comprobar el archivo destino: %w", err)
	}

	if !claimDest(destPath) {
		return StatusSkipped, nil
	}

	raw, err := os.ReadFile(item.SourcePath)
	if err != nil {
		return StatusError, fmt.Errorf("error leyendo original: %w", err)
	}

	if ctx.Err() != nil {
		return StatusCanceled, ctx.Err()
	}

	img, err := heic.Decode(bytes.NewReader(raw))
	if err != nil {
		return StatusError, fmt.Errorf("error decodificando HEIC: %w", err)
	}

	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: quality}); err != nil {
		return StatusError, fmt.Errorf("error codificando JPG: %w", err)
	}

	finalBytes := jpegBuf.Bytes()
	if !stripEXIF {
		if tiff, ok := ExtractRawEXIF(raw); ok {
			normalized := NormalizeEXIFOrientation(tiff)
			if withExif, injErr := InjectEXIFIntoJPEG(finalBytes, normalized); injErr == nil {
				finalBytes = withExif
			}
		}
	}

	if ctx.Err() != nil {
		return StatusCanceled, ctx.Err()
	}

	destDir := filepath.Dir(destPath)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return StatusError, fmt.Errorf("error creando subcarpeta destino: %w", err)
	}

	// Escritura atómica mediante archivo temporal para evitar JPGs incompletos.
	tmpFile, err := os.CreateTemp(destDir, ".fotolista-*.tmp")
	if err != nil {
		return StatusError, fmt.Errorf("error creando archivo temporal: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(finalBytes); err != nil {
		_ = tmpFile.Close()
		return StatusError, fmt.Errorf("error escribiendo JPG: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return StatusError, fmt.Errorf("error cerrando archivo temporal: %w", err)
	}

	if ctx.Err() != nil {
		return StatusCanceled, ctx.Err()
	}

	// Última comprobación antes de renombrar para no sobrescribir nunca un JPG existente.
	if _, err := os.Stat(destPath); err == nil {
		return StatusSkipped, nil
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		return StatusError, fmt.Errorf("error guardando JPG final: %w", err)
	}
	cleanupTmp = false

	// Si conservamos metadatos, también preservamos la fecha de modificación del archivo.
	if !stripEXIF {
		if srcInfo, statErr := os.Stat(item.SourcePath); statErr == nil {
			_ = os.Chtimes(destPath, srcInfo.ModTime(), srcInfo.ModTime())
		}
	}

	return StatusConverted, nil
}
