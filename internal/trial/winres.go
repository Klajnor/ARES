package trial

import (
	"os"
	"path/filepath"
	"runtime"

	"ares/internal/winres"
)

// writeWindowsVersionResources пишет Windows VERSIONINFO-ресурс (.syso) перед сборкой
// бинарника, чтобы версия в свойствах exe (FileVersion/ProductVersion) совпадала с версией
// сборки. Только Windows-хост и только когда в rootDir есть пакет cmd/ares (в тестовых
// фикстурах без него — no-op); неподдерживаемая архитектура — no-op.
func writeWindowsVersionResources(rootDir, version, commit string) error {
	if runtime.GOOS != "windows" || !winres.SupportedArch(runtime.GOARCH) {
		return nil
	}
	pkgDir := filepath.Join(rootDir, "cmd", "ares")
	if info, err := os.Stat(pkgDir); err != nil || !info.IsDir() {
		return nil
	}
	path := winres.DefaultOutputPath(rootDir, runtime.GOARCH)
	return winres.WriteFile(path, winres.Options{Arch: runtime.GOARCH, Version: version, Commit: commit})
}
