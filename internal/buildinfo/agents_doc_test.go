package buildinfo

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestAgentsDocSizeAndAnchors: постоянный CI-тест гигиены AGENTS.md — LF-размер
// меньше 32 KiB и на месте 10 контрольных фраз. Путь берётся от файла теста,
// поэтому тест не зависит от текущего каталога запуска.
func TestAgentsDocSizeAndAnchors(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller не вернул путь к тесту")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "AGENTS.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение AGENTS.md: %v", err)
	}
	lf := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if strings.Contains(lf, "\r") {
		t.Errorf("AGENTS.md содержит одиночные CR")
	}
	const maxBytes = 32768
	if len(lf) >= maxBytes {
		t.Errorf("AGENTS.md = %d байт (LF), нужно < %d (запас %d)", len(lf), maxBytes, maxBytes-len(lf))
	}
	phrases := []string{
		"explicit reviewer acceptance",
		"invalid/foreign/subagent ignored",
		"deferred by open dialog",
		"never nested",
		"14 built-in",
		"Path guards can't be disabled",
		"Only third-party Go module",
		"No `-race` on Windows",
		"never listed in a role",
		"stays offline",
	}
	for _, phrase := range phrases {
		if !strings.Contains(lf, phrase) {
			t.Errorf("AGENTS.md: потеряна контрольная фраза %q", phrase)
		}
	}
}
