package sdk

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildZip(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		w, err := zw.Create(entry[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildTarGz(t *testing.T, entries [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		hdr := &tar.Header{Name: entry[0], Mode: 0o755, Size: int64(len(entry[1])), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(entry[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type fakeIndex struct {
	server   *httptest.Server
	filename string
}

func newFakeGoServer(t *testing.T, version string, archive []byte, arch string) *fakeIndex {
	t.Helper()
	osName := runtime.GOOS
	ext := ".tar.gz"
	if osName == "windows" {
		ext = ".zip"
	}
	filename := version + "." + osName + "-" + arch + ext
	sha := sha256Hex(archive)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/"+filename) {
			_, _ = w.Write(archive)
			return
		}
		if r.URL.Query().Get("mode") == "json" || r.URL.Path == "/" {
			payload := []map[string]any{{
				"version": version,
				"stable":  true,
				"files": []map[string]any{{
					"filename": filename, "os": osName, "arch": arch,
					"version": version, "sha256": sha, "kind": "archive",
				}},
			}}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(payload)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return &fakeIndex{server: srv, filename: filename}
}

func fakeArchive(t *testing.T, version string) []byte {
	t.Helper()
	entries := [][2]string{
		{"go/bin/" + goExeName(), "fake-go-binary-" + version},
		{"go/VERSION", version + "\n"},
		{"go/src/README", "readme"},
	}
	if runtime.GOOS == "windows" {
		return buildZip(t, entries)
	}
	return buildTarGz(t, entries)
}

func TestDetectFindsGo(t *testing.T) {
	det := Detect()
	if !det.Found {
		t.Skip("Go SDK не найден в этом окружении — тест Detect пропущен")
	}
	if det.Path == "" || det.Version == "" || det.Source == "" {
		t.Errorf("неполное обнаружение: %+v", det)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if v, err := BinaryVersion(ctx, det.Path); err != nil || !strings.HasPrefix(v, "go") {
		t.Errorf("BinaryVersion = %q, %v", v, err)
	}
}

func TestDefaultInstallDirEnvOverride(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-sdk")
	t.Setenv("ARES_GO_SDK_DIR", dir)
	if got := DefaultInstallDir(); got != dir {
		t.Errorf("DefaultInstallDir = %q, want %q", got, dir)
	}
}

func TestInstallFromFakeIndex(t *testing.T) {
	archive := fakeArchive(t, "go1.99.0")
	fake := newFakeGoServer(t, "go1.99.0", archive, runtime.GOARCH)
	dir := filepath.Join(t.TempDir(), "sdk")
	res, err := Install(context.Background(), InstallOptions{
		BaseURL: fake.server.URL,
		Dir:     dir,
		AddPath: false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Version != "go1.99.0" || res.Dir != dir || res.GoPath != BinaryPath(dir) || res.AddedPath {
		t.Errorf("result = %+v", res)
	}
	data, err := os.ReadFile(res.GoPath)
	if err != nil || string(data) != "fake-go-binary-go1.99.0" {
		t.Errorf("go binary = %q, %v", data, err)
	}
	if v, err := os.ReadFile(filepath.Join(dir, "go", "VERSION")); err != nil || strings.TrimSpace(string(v)) != "go1.99.0" {
		t.Errorf("VERSION = %q, %v", v, err)
	}
	if res.PathInstruction != filepath.Dir(res.GoPath) {
		t.Errorf("PathInstruction = %q", res.PathInstruction)
	}
}

func TestInstallExplicitVersion(t *testing.T) {
	archive := fakeArchive(t, "go1.27.5")
	fake := newFakeGoServer(t, "go1.27.5", archive, runtime.GOARCH)
	dir := filepath.Join(t.TempDir(), "sdk")
	res, err := Install(context.Background(), InstallOptions{
		BaseURL: fake.server.URL, Dir: dir, Version: "1.27.5", AddPath: false,
	})
	if err != nil || res.Version != "go1.27.5" {
		t.Fatalf("Install с версией: %+v, %v", res, err)
	}
	if _, err := Install(context.Background(), InstallOptions{BaseURL: fake.server.URL, Dir: dir, Version: "1.0.0"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("несуществующая версия: %v", err)
	}
}

func TestInstallWrongSHA256(t *testing.T) {
	archive := fakeArchive(t, "go1.99.0")
	fake := newFakeGoServer(t, "go1.99.0", archive, runtime.GOARCH)
	// подменяем sha в индексе на неверный
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/"+fake.filename) {
			_, _ = w.Write(archive)
			return
		}
		payload := []map[string]any{{
			"version": "go1.99.0", "stable": true,
			"files": []map[string]any{{
				"filename": fake.filename, "os": runtime.GOOS, "arch": runtime.GOARCH,
				"version": "go1.99.0", "sha256": strings.Repeat("deadbeef", 8), "kind": "archive",
			}},
		}}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer bad.Close()
	dir := filepath.Join(t.TempDir(), "sdk")
	_, err := Install(context.Background(), InstallOptions{BaseURL: bad.URL, Dir: dir, AddPath: false})
	if err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("ожидалась ошибка SHA256: %v", err)
	}
	if _, statErr := os.Stat(BinaryPath(dir)); statErr == nil {
		t.Error("бинарник не должен появиться при неверной SHA256")
	}
}

func TestInstallBadIndex(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"http-500": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"bad-json": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("{not json")) },
		"no-file": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"version":"go1.99.0","stable":true,"files":[]}]`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			if _, err := Install(context.Background(), InstallOptions{BaseURL: srv.URL, Dir: t.TempDir(), AddPath: false}); err == nil {
				t.Fatalf("%s: ожидалась ошибка", name)
			}
		})
	}
}

func TestExtractZipSlipAndTarSlip(t *testing.T) {
	// zip-slip
	zipData := buildZip(t, [][2]string{
		{"go/bin/" + goExeName(), "ok"},
		{"../../evil.txt", "bad"},
	})
	zipPath := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(zipPath, zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	dest := filepath.Join(parent, "inner", "sdk")
	if err := extractArchive(zipPath, dest, "bad.zip"); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("zip-slip должен быть отклонён: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "inner", "evil.txt")); err == nil {
		t.Error("zip-slip создал файл вне каталога установки")
	}

	// tar.gz-slip
	tarData := buildTarGz(t, [][2]string{
		{"go/bin/go", "ok"},
		{"go/../../evil2.txt", "bad"},
	})
	tarPath := filepath.Join(t.TempDir(), "bad.tar.gz")
	if err := os.WriteFile(tarPath, tarData, 0o644); err != nil {
		t.Fatal(err)
	}
	parent2 := t.TempDir()
	dest2 := filepath.Join(parent2, "inner", "sdk")
	if err := extractArchive(tarPath, dest2, "bad.tar.gz"); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("tar-slip должен быть отклонён: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent2, "inner", "evil2.txt")); err == nil {
		t.Error("tar-slip создал файл вне каталога установки")
	}
}

func TestExtractSafeTarGz(t *testing.T) {
	tarData := buildTarGz(t, [][2]string{
		{"go/bin/go", "binary"},
		{"go/doc/readme.txt", "hello"},
	})
	tarPath := filepath.Join(t.TempDir(), "go1.99.0.linux-amd64.tar.gz")
	if err := os.WriteFile(tarPath, tarData, 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "sdk")
	if err := extractArchive(tarPath, dest, "go1.99.0.linux-amd64.tar.gz"); err != nil {
		t.Fatalf("extractArchive: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "go", "bin", "go")); err != nil || string(data) != "binary" {
		t.Errorf("извлечённый файл = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "go", "doc", "readme.txt")); err != nil {
		t.Errorf("doc не извлечён: %v", err)
	}
}

func TestEnsureAlreadyInstalled(t *testing.T) {
	if !Detect().Found {
		t.Skip("Go SDK не найден")
	}
	// BaseURL заведомо недоступен: Ensure не должен обращаться к сети, если Go уже есть.
	res, det, err := Ensure(context.Background(), InstallOptions{BaseURL: "http://127.0.0.1:1", AddPath: false}, false)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !res.AlreadyInstalled || !det.Found || res.GoPath != det.Path {
		t.Errorf("Ensure = %+v / %+v", res, det)
	}
}
