package sdk

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func withinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// safeArchivePath превращает имя записи архива в безопасный путь внутри destDir.
// Отклоняет абсолютные пути, "..", диски и любые выходы за пределы destDir (zip-slip).
func safeArchivePath(destDir, name string) (string, error) {
	cleanDest := filepath.Clean(destDir)
	normalized := strings.ReplaceAll(name, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "./")
	if normalized == "" {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	if strings.HasPrefix(normalized, "/") || filepath.IsAbs(normalized) {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	dest := filepath.Join(cleanDest, filepath.FromSlash(cleaned))
	if !withinDir(cleanDest, dest) {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	return dest, nil
}

// extractArchive распаковывает zip или tar.gz в destDir (ожидается верхний каталог go/).
// Защита: zip-slip/path traversal, лимит суммарного размера, только обычные файлы и каталоги.
func extractArchive(archivePath, destDir, filename string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	goRoot := filepath.Join(destDir, "go")
	if err := os.RemoveAll(goRoot); err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(archivePath, destDir, filename)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return extractTarGz(archivePath, destDir, filename)
	default:
		return sdkErr("sdk.error.extract", filename, "unsupported archive format")
	}
}

func extractZip(archivePath, destDir, filename string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	defer zr.Close()
	var total int64
	for _, f := range zr.File {
		dest, err := safeArchivePath(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return sdkErr("sdk.error.extract", filename, err)
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue // симлинки из архива не создаём
		}
		total += int64(f.UncompressedSize64)
		if total > maxExtractSize {
			return sdkErr("sdk.error.tooBig")
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return sdkErr("sdk.error.extract", filename, err)
		}
		rc, err := f.Open()
		if err != nil {
			return sdkErr("sdk.error.extract", filename, err)
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o600)
		if err != nil {
			rc.Close()
			return sdkErr("sdk.error.extract", filename, err)
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, maxExtractSize-total+int64(f.UncompressedSize64)+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return sdkErr("sdk.error.extract", filename, copyErr)
		}
		if closeErr != nil {
			return sdkErr("sdk.error.extract", filename, closeErr)
		}
	}
	return nil
}

func extractTarGz(archivePath, destDir, filename string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return sdkErr("sdk.error.extract", filename, err)
		}
		dest, err := safeArchivePath(destDir, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return sdkErr("sdk.error.extract", filename, err)
			}
		case tar.TypeReg:
			if header.Size < 0 {
				return sdkErr("sdk.error.extract", filename, "negative file size")
			}
			total += header.Size
			if total > maxExtractSize {
				return sdkErr("sdk.error.tooBig")
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return sdkErr("sdk.error.extract", filename, err)
			}
			perm := os.FileMode(header.Mode).Perm()
			if perm == 0 {
				perm = 0o644
			}
			out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o600)
			if err != nil {
				return sdkErr("sdk.error.extract", filename, err)
			}
			_, copyErr := io.Copy(out, io.LimitReader(tr, header.Size))
			closeErr := out.Close()
			if copyErr != nil {
				return sdkErr("sdk.error.extract", filename, copyErr)
			}
			if closeErr != nil {
				return sdkErr("sdk.error.extract", filename, closeErr)
			}
		default:
			// симлинки/хардлинки и прочее не распаковываем
			continue
		}
	}
	return nil
}
