package converter

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SourceItem representa una foto HEIC/HEIF seleccionada para convertir.
type SourceItem struct {
	// SourcePath es la ruta absoluta del archivo original (solo lectura).
	SourcePath string
	// RelPath es la ruta relativa usada para construir el destino (conservando subcarpetas).
	RelPath string
}

// IsHEIC indica si la ruta tiene extensión .heic o .heif (insensible a mayúsculas).
func IsHEIC(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".heic" || ext == ".heif"
}

// ScanPaths inspecciona archivos sueltos y carpetas (de forma recursiva) devolviendo
// todas las fotos HEIC/HEIF encontradas sin duplicados.
func ScanPaths(inputs []string) ([]SourceItem, error) {
	seen := make(map[string]struct{})
	var items []SourceItem

	for _, rawPath := range inputs {
		if strings.TrimSpace(rawPath) == "" {
			continue
		}
		absPath, err := filepath.Abs(rawPath)
		if err != nil {
			return nil, fmt.Errorf("ruta inválida %q: %w", rawPath, err)
		}

		info, err := os.Stat(absPath)
		if err != nil {
			return nil, fmt.Errorf("no se pudo acceder a %q: %w", absPath, err)
		}

		if !info.IsDir() {
			if !IsHEIC(absPath) {
				continue
			}
			key := normalizePathKey(absPath)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			items = append(items, SourceItem{
				SourcePath: absPath,
				RelPath:    filepath.Base(absPath),
			})
			continue
		}

		err = filepath.WalkDir(absPath, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				// Ignoramos errores puntuales de acceso en subcarpetas protegidas.
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if !IsHEIC(p) {
				return nil
			}
			key := normalizePathKey(p)
			if _, ok := seen[key]; ok {
				return nil
			}
			seen[key] = struct{}{}

			rel, relErr := filepath.Rel(absPath, p)
			if relErr != nil {
				rel = filepath.Base(p)
			}
			items = append(items, SourceItem{
				SourcePath: p,
				RelPath:    rel,
			})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("error recorriendo carpeta %q: %w", absPath, err)
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		return strings.ToLower(items[i].RelPath) < strings.ToLower(items[j].RelPath)
	})

	return items, nil
}

// MergeItems combina dos listas de SourceItem evitando duplicados por ruta original.
func MergeItems(existing, added []SourceItem) []SourceItem {
	seen := make(map[string]struct{}, len(existing)+len(added))
	out := make([]SourceItem, 0, len(existing)+len(added))

	for _, it := range existing {
		k := normalizePathKey(it.SourcePath)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, it)
	}
	for _, it := range added {
		k := normalizePathKey(it.SourcePath)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, it)
	}
	return out
}

// DestinationPath calcula la ruta .jpg de salida manteniendo las subcarpetas de item.RelPath.
func DestinationPath(destDir string, item SourceItem) string {
	ext := filepath.Ext(item.RelPath)
	base := strings.TrimSuffix(item.RelPath, ext)
	return filepath.Join(destDir, base+".jpg")
}

func normalizePathKey(p string) string {
	return strings.ToLower(filepath.Clean(p))
}
