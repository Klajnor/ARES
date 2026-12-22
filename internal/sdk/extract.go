package sdk

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/i18n"
)

// Инъекции для тестов: удаление старых копий и предупреждения.
var (
	removeAll   = os.RemoveAll
	extractWarn = func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }
)

func withinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// isSymlinkOrJunction проверяет, является ли существующий путь симлинком/junction (Windows).
func isSymlinkOrJunction(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	// junction на Windows: Lstat может не выставлять ModeSymlink, но Readlink его читает.
	if _, err := os.Readlink(path); err == nil {
		return true
	}
	return false
}

// safeArchivePath превращает имя записи архива в безопасный путь внутри destDir.
// Требования: только относительный путь внутри go/ (go, go/...), без компонентов ".."
// (проверяются до path.Clean), без абсолютных путей/дисков; ни один существующий компонент
// пути назначения не должен быть симлинком/junction.
func safeArchivePath(destDir, name string) (string, error) {
	cleanDest := filepath.Clean(destDir)
	normalized := strings.ReplaceAll(name, "\\", "/")
	for strings.HasPrefix(normalized, "./") {
		normalized = normalized[2:]
	}
	if normalized == "" {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	if strings.HasPrefix(normalized, "/") || filepath.IsAbs(normalized) {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	// Любой компонент ".." отклоняем до Clean: "go/../evil" не должен проходить.
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", sdkErr("sdk.error.unsafePath", name)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned != "go" && !strings.HasPrefix(cleaned, "go/") {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	dest := filepath.Join(cleanDest, filepath.FromSlash(cleaned))
	if !withinDir(cleanDest, dest) {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	// Проверяем, что ни один существующий компонент пути не является симлинком/junction.
	rel, err := filepath.Rel(cleanDest, dest)
	if err != nil {
		return "", sdkErr("sdk.error.unsafePath", name)
	}
	current := cleanDest
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		if _, statErr := os.Lstat(current); statErr == nil {
			if isSymlinkOrJunction(current) {
				return "", sdkErr("sdk.error.unsafePath", name)
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return "", sdkErr("sdk.error.extract", name, statErr)
		}
	}
	return dest, nil
}

// copyLimited копирует не больше remaining+1 байт и возвращает фактически записанное;
// tooBig=true, если источник превысил remaining (заявленный размер в архиве может лгать).
func copyLimited(dst io.Writer, src io.Reader, remaining int64) (written int64, tooBig bool, err error) {
	if remaining <= 0 {
		return 0, true, nil
	}
	written, err = io.Copy(dst, io.LimitReader(src, remaining+1))
	if err != nil {
		return written, false, err
	}
	if written > remaining {
		return written, true, nil
	}
	return written, false, nil
}

// extractArchive безопасно распаковывает zip/tar.gz в <destDir>/go:
// распаковка идёт во временный каталог под destDir, старый <destDir>/go заменяется только после
// полного успеха (при ошибке прежняя установка сохраняется); защита от zip-slip/tar-slip,
// симлинков/junction и переполнения размера.
func extractArchive(archivePath, destDir, filename string) error {
	lower := strings.ToLower(filename)
	format := ""
	switch {
	case strings.HasSuffix(lower, ".zip"):
		format = "zip"
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		format = "tar.gz"
	default:
		return sdkErr("sdk.error.extract", filename, "unsupported archive format")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	cleanupStaleBackups(destDir)
	tmpDir, err := os.MkdirTemp(destDir, ".ares-go-tmp-")
	if err != nil {
		return sdkErr("sdk.error.extract", filename, err)
	}
	defer os.RemoveAll(tmpDir)

	if format == "zip" {
		if err := extractZip(archivePath, tmpDir, filename); err != nil {
			return err
		}
	} else {
		if err := extractTarGz(archivePath, tmpDir, filename); err != nil {
			return err
		}
	}
	tmpGo := filepath.Join(tmpDir, "go")
	info, statErr := os.Lstat(tmpGo)
	if statErr != nil || !info.IsDir() || isSymlinkOrJunction(tmpGo) {
		return sdkErr("sdk.error.extract", filename, "go directory not found after extraction")
	}
	// До замены рабочей установки убеждаемся, что в новом архиве есть обычный файл go/bin/go(.exe).
	binInfo, binErr := os.Lstat(BinaryPath(tmpDir))
	if binErr != nil || !binInfo.Mode().IsRegular() || isSymlinkOrJunction(BinaryPath(tmpDir)) {
		return sdkErr("sdk.error.extract", filename, "go binary not found after extraction")
	}

	// Атомарная замена: старая установка остаётся до успешного переименования новой.
	finalGo := filepath.Join(destDir, "go")
	backup := ""
	if _, lerr := os.Lstat(finalGo); lerr == nil {
		backup = filepath.Join(destDir, ".ares-go-old-"+fsutil.RandomHex(4))
		if err := os.Rename(finalGo, backup); err != nil {
			return sdkErr("sdk.error.extract", filename, err)
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return sdkErr("sdk.error.extract", filename, lerr)
	}
	if err := os.Rename(tmpGo, finalGo); err != nil {
		if backup != "" {
			_ = os.Rename(backup, finalGo)
		}
		return sdkErr("sdk.error.extract", filename, err)
	}
	if backup != "" {
		if err := removeAll(backup); err != nil {
			// Новая установка уже применена: предупреждаем, старая копия будет удалена при следующей установке.
			extractWarn("%s", i18n.T(i18n.Lang(), "sdk.warn.backupCleanup", backup, err))
		}
	}
	return nil
}

// cleanupStaleBackups удаляет оставшиеся от прошлых установок каталоги .ares-go-old-* в destDir.
func cleanupStaleBackups(destDir string) {
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".ares-go-old-") {
			continue
		}
		full := filepath.Join(destDir, entry.Name())
		if err := removeAll(full); err != nil {
			extractWarn("%s", i18n.T(i18n.Lang(), "sdk.warn.backupCleanup", full, err))
		}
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
		remaining := maxExtractSize - total
		if remaining <= 0 {
			return sdkErr("sdk.error.tooBig")
		}
		// Заявленный размер проверяем до приведения к int64 (без переполнения).
		if f.UncompressedSize64 > uint64(remaining) {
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
		written, tooBig, copyErr := copyLimited(out, rc, remaining)
		closeErr := out.Close()
		rc.Close()
		if tooBig {
			return sdkErr("sdk.error.tooBig")
		}
		if copyErr != nil {
			return sdkErr("sdk.error.extract", filename, copyErr)
		}
		if closeErr != nil {
			return sdkErr("sdk.error.extract", filename, closeErr)
		}
		total += written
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
		// Служебные PAX-заголовки (глобальные/расширенные) не являются файлами архива.
		if header.Typeflag == tar.TypeXGlobalHeader || header.Typeflag == tar.TypeXHeader {
			continue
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
		case tar.TypeReg, tar.TypeRegA:
			remaining := maxExtractSize - total
			if remaining <= 0 {
				return sdkErr("sdk.error.tooBig")
			}
			if header.Size < 0 {
				return sdkErr("sdk.error.extract", filename, "negative file size")
			}
			if header.Size > remaining {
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
			written, tooBig, copyErr := copyLimited(out, tr, remaining)
			closeErr := out.Close()
			if tooBig {
				return sdkErr("sdk.error.tooBig")
			}
			if copyErr != nil {
				return sdkErr("sdk.error.extract", filename, copyErr)
			}
			if closeErr != nil {
				return sdkErr("sdk.error.extract", filename, closeErr)
			}
			total += written
		default:
			// симлинки/хардлинки и прочее не распаковываем
			continue
		}
	}
	return nil
}
