// Package winres генерирует Windows VERSIONINFO-ресурс (VS_VERSION_INFO) в виде
// COFF-объекта .syso на чистом Go (только stdlib): Go-линкер встраивает секцию
// .rsrc в exe, и Проводник (Свойства → Подробно) показывает FileVersion /
// ProductVersion и прочие строки версии.
//
// Объект детерминирован: одинаковые Options → байт-в-байт одинаковый вывод
// (нет time.Now, случайностей и обхода map).
package winres

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Значения метаданных по умолчанию (пустое поле Options → значение по умолчанию).
const (
	DefaultFileDescription  = "ARES"
	DefaultProductName      = "ARES"
	DefaultOriginalFilename = "ares.exe"
	DefaultInternalName     = "ares"
	DefaultLegalCopyright   = "MIT License"
	DefaultCompanyName      = "ARES"
)

// Options — параметры ресурса версии. Пустые поля метаданных → значения по
// умолчанию; Arch пусто → runtime.GOARCH; Version пусто → "dev".
type Options struct {
	Arch             string // "amd64" | "arm64" | "386"
	Version          string // строка версии сборки (git describe, напр. "v0.0.0.84" или "v0.0.0.84-5-gabcdef1" или "dev")
	Commit           string // короткий хеш коммита (необязательно; попадает в Comments="commit <sha>")
	FileDescription  string
	ProductName      string
	OriginalFilename string
	InternalName     string
	LegalCopyright   string
	CompanyName      string
}

// VersionNumbers — 4 числовых компонента VS_FIXEDFILEINFO (FileVersion/ProductVersion).
type VersionNumbers [4]uint16

// ParseVersion разбирает строку версии сборки в 4 числовых компонента.
//
// Правила: trim; срезать ведущий 'v'/'V'; отрезать суффикс с первого '-' или
// '+' (git describe "v0.0.0.84-5-gabcdef1" → "0.0.0.84"); разделить по '.';
// берутся первые 4 компоненты (отсутствующие → 0); каждый компонент — только
// цифры и ≤ 65535. Нечисловая строка ("dev", "6b9c148", пустая) → {0,0,0,0}.
func ParseVersion(version string) VersionNumbers {
	var zero VersionNumbers
	s := strings.TrimSpace(version)
	if s == "" {
		return zero
	}
	if s[0] == 'v' || s[0] == 'V' {
		s = s[1:]
	}
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return zero
	}
	parts := strings.Split(s, ".")
	if len(parts) > 4 {
		parts = parts[:4]
	}
	var v VersionNumbers
	for i, p := range parts {
		if p == "" {
			return zero
		}
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return zero
		}
		v[i] = uint16(n)
	}
	return v
}

// SupportedArch сообщает, поддерживается ли архитектура генератором
// (amd64, arm64, 386). Пустая строка не поддерживается (Generate подставляет
// runtime.GOARCH).
func SupportedArch(arch string) bool {
	switch arch {
	case "amd64", "arm64", "386":
		return true
	}
	return false
}

// Generate возвращает готовые байты COFF-объекта .syso с секцией .rsrc
// (RT_VERSION / VS_VERSION_INFO). Arch пусто → runtime.GOARCH; Version пусто →
// "dev"; пустые метаданные → константы Default*.
func Generate(opts Options) ([]byte, error) {
	arch := strings.TrimSpace(opts.Arch)
	if arch == "" {
		arch = runtime.GOARCH
	}
	machine, relocType, ok := machineForArch(arch)
	if !ok {
		return nil, fmt.Errorf("winres: unsupported GOARCH %q (supported: amd64, arm64, 386)", arch)
	}
	blob := buildVersionInfo(opts)
	rsrc, relocField := buildResourceSection(blob)
	return buildCOFF(machine, relocType, rsrc, relocField), nil
}

// WriteFile генерирует объект и пишет его в path (создаёт родительские каталоги).
func WriteFile(path string, opts Options) error {
	data, err := Generate(opts)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

// DefaultOutputPath — путь .syso по умолчанию: cmd/ares/rsrc_windows_<arch>.syso
// (Go подхватывает его как файл под GOOS=windows/GOARCH=<arch>).
func DefaultOutputPath(rootDir, arch string) string {
	return filepath.Join(rootDir, "cmd", "ares", "rsrc_windows_"+arch+".syso")
}

// meta — метаданные после подстановки значений по умолчанию.
type meta struct {
	fileDescription  string
	productName      string
	originalFilename string
	internalName     string
	legalCopyright   string
	companyName      string
}

func resolveMeta(opts Options) meta {
	pick := func(v, def string) string {
		if strings.TrimSpace(v) == "" {
			return def
		}
		return v
	}
	return meta{
		fileDescription:  pick(opts.FileDescription, DefaultFileDescription),
		productName:      pick(opts.ProductName, DefaultProductName),
		originalFilename: pick(opts.OriginalFilename, DefaultOriginalFilename),
		internalName:     pick(opts.InternalName, DefaultInternalName),
		legalCopyright:   pick(opts.LegalCopyright, DefaultLegalCopyright),
		companyName:      pick(opts.CompanyName, DefaultCompanyName),
	}
}
