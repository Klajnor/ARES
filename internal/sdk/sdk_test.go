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
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/selfupdate"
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

func TestDefaultInstallDirEnvOverrideAndBinaryPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom-sdk")
	t.Setenv("ARES_GO_SDK_DIR", dir)
	if got := DefaultInstallDir(); got != dir {
		t.Errorf("DefaultInstallDir = %q, want %q", got, dir)
	}
	bin := BinaryPath(DefaultInstallDir())
	want := filepath.Join(dir, "go", "bin", goExeName())
	if bin != want {
		t.Errorf("BinaryPath(DefaultInstallDir()) = %q, want %q", bin, want)
	}
	found := false
	for _, candidate := range standardCandidates() {
		if normalizePathEntry(candidate) == normalizePathEntry(bin) {
			found = true
		}
	}
	if !found {
		t.Errorf("standardCandidates не содержит %q: %v", bin, standardCandidates())
	}
}

func TestDefaultInstallDirLayout(t *testing.T) {
	// Изоляция от реального домашнего каталога: по умолчанию Go SDK ставится в ~/.ares/go
	// (GOROOT=~/.ares/go, бинарник ~/.ares/go/bin/go(.exe)) на всех ОС.
	home := t.TempDir()
	t.Setenv("ARES_GO_SDK_DIR", "")
	t.Setenv("ARES_HOME", "")
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if resolved, err := os.UserHomeDir(); err != nil || resolved == "" {
		t.Skip("нет домашнего каталога")
	}
	dir := DefaultInstallDir()
	bin := BinaryPath(dir)
	wantDir := filepath.Join(home, ".ares")
	wantBin := filepath.Join(wantDir, "go", "bin", goExeName())
	if dir != wantDir || bin != wantBin {
		t.Errorf("DefaultInstallDir/BinaryPath = %q / %q, want %q / %q", dir, bin, wantDir, wantBin)
	}
	if got := DefaultSDKDir(); got != filepath.Join(wantDir, "go") {
		t.Errorf("DefaultSDKDir = %q, want %q", got, filepath.Join(wantDir, "go"))
	}
	found := false
	for _, candidate := range standardCandidates() {
		if normalizePathEntry(candidate) == normalizePathEntry(bin) {
			found = true
		}
	}
	if !found {
		t.Errorf("standardCandidates не содержит %q: %v", bin, standardCandidates())
	}
}

func TestDetectUsesARESGoSDKDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sdk-home")
	bin := BinaryPath(dir)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("fake-go"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARES_GO_SDK_DIR", dir)
	t.Setenv("PATH", t.TempDir()) // убираем настоящий Go из PATH
	det := Detect()
	if !det.Found || normalizePathEntry(det.Path) != normalizePathEntry(bin) || det.Source != "standard" {
		t.Fatalf("Detect с ARES_GO_SDK_DIR = %+v, want path %q (source standard)", det, bin)
	}
}

func TestSafeArchivePath(t *testing.T) {
	dest := t.TempDir()
	allowed := []string{"go", "go/", "go/bin/go", "go/bin/go.exe", "go/src/runtime/a.go", "./go/bin/go"}
	for _, name := range allowed {
		if _, err := safeArchivePath(dest, name); err != nil {
			t.Errorf("safeArchivePath(%q) не должен падать: %v", name, err)
		}
	}
	rejected := []string{
		"", "../evil", "go/../evil", "go/../../evil", "go/bin/../../../evil", "/abs/go/bin/go",
		"C:/evil", "other/file", "go2/file", "go", // проверяем отдельно ниже
	}
	for _, name := range rejected {
		if name == "go" {
			continue
		}
		if _, err := safeArchivePath(dest, name); err == nil {
			t.Errorf("safeArchivePath(%q) должен быть отклонён", name)
		}
	}
}

func TestExtractRejectsGoParentTraversal(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
	// go/../evil и tar-вариант — вне go/ писать нельзя
	zipData := buildZip(t, [][2]string{
		{"go/bin/" + goExeName(), "ok"},
		{"go/../evil.txt", "bad"},
	})
	zipPath := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(zipPath, zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	dest := filepath.Join(parent, "sdk")
	if err := extractArchive(zipPath, dest, "bad.zip"); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("go/../evil должен быть отклонён: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "evil.txt")); err == nil {
		t.Error("zip: файл записан вне go/")
	}

	tarData := buildTarGz(t, [][2]string{
		{"go/bin/go", "ok"},
		{"go/../evil2.txt", "bad"},
	})
	tarPath := filepath.Join(t.TempDir(), "bad.tar.gz")
	if err := os.WriteFile(tarPath, tarData, 0o644); err != nil {
		t.Fatal(err)
	}
	dest2 := filepath.Join(t.TempDir(), "sdk")
	if err := extractArchive(tarPath, dest2, "bad.tar.gz"); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("tar go/../evil2 должен быть отклонён: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest2, "evil2.txt")); err == nil {
		t.Error("tar: файл записан вне go/")
	}
}

func makeJunction(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Skipf("mklink /J: %v (%s)", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
}

func TestExtractReplacesPreExistingJunctionSafely(t *testing.T) {
	archive := fakeArchive(t, "go1.99.0")
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	arcPath := filepath.Join(t.TempDir(), "go1.99.0"+ext)
	if err := os.WriteFile(arcPath, archive, 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "sdk")
	outside := t.TempDir()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	// предсуществующий dest/go — junction наружу: запись туда недопустима
	makeJunction(t, outside, filepath.Join(dest, "go"))
	if err := extractArchive(arcPath, dest, filepath.Base(arcPath)); err != nil {
		t.Fatalf("extractArchive: %v", err)
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Errorf("через предсуществующий junction записаны файлы наружу: %v", entries)
	}
	info, err := os.Lstat(filepath.Join(dest, "go"))
	if err != nil || !info.IsDir() || isSymlinkOrJunction(filepath.Join(dest, "go")) {
		t.Errorf("dest/go должен стать обычным каталогом: %+v, %v", info, err)
	}
	if _, err := os.Stat(BinaryPath(dest)); err != nil {
		t.Errorf("бинарник не установлен: %v", err)
	}
}

func TestExtractKeepsOldInstallationOnFailure(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "sdk")
	oldBin := BinaryPath(dest)
	if err := os.MkdirAll(filepath.Dir(oldBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldBin, []byte("old-working-go"), 0o755); err != nil {
		t.Fatal(err)
	}
	checkOld := func(label string) {
		t.Helper()
		data, err := os.ReadFile(oldBin)
		if err != nil || string(data) != "old-working-go" {
			t.Fatalf("%s: старая установка потеряна: %q, %v", label, data, err)
		}
	}

	// неподдерживаемый формат
	unsupported := filepath.Join(t.TempDir(), "go.rar")
	if err := os.WriteFile(unsupported, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(unsupported, dest, "go.rar"); err == nil {
		t.Error("неподдерживаемый формат должен быть ошибкой")
	}
	checkOld("unsupported")

	// ошибка распаковки (zip-slip)
	slip := filepath.Join(t.TempDir(), "slip.zip")
	if err := os.WriteFile(slip, buildZip(t, [][2]string{{"go/../evil.txt", "bad"}}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(slip, dest, "slip.zip"); err == nil {
		t.Error("zip-slip должен быть ошибкой")
	}
	checkOld("zip-slip")

	// битый архив
	broken := filepath.Join(t.TempDir(), "broken.zip")
	if err := os.WriteFile(broken, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(broken, dest, "broken.zip"); err == nil {
		t.Error("битый zip должен быть ошибкой")
	}
	checkOld("broken")

	// временные каталоги вычищены
	entries, _ := os.ReadDir(dest)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".ares-go-tmp-") || strings.HasPrefix(e.Name(), ".ares-go-old-") {
			t.Errorf("остался временный каталог %s", e.Name())
		}
	}

	// успешная распаковка заменяет старую установку
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	good := filepath.Join(t.TempDir(), "go1.99.0"+ext)
	if err := os.WriteFile(good, fakeArchive(t, "go1.99.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(good, dest, filepath.Base(good)); err != nil {
		t.Fatalf("успешная распаковка: %v", err)
	}
	if data, _ := os.ReadFile(oldBin); string(data) != "fake-go-binary-go1.99.0" {
		t.Errorf("новая установка не применена: %q", data)
	}
}

func TestExtractSizeLimitZipAndTar(t *testing.T) {
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
	oldLimit := maxExtractSize
	maxExtractSize = 100
	defer func() { maxExtractSize = oldLimit }()

	// zip: один файл больше лимита
	zipPath := filepath.Join(t.TempDir(), "big.zip")
	if err := os.WriteFile(zipPath, buildZip(t, [][2]string{{"go/bin/go", strings.Repeat("a", 200)}}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(zipPath, filepath.Join(t.TempDir(), "sdk1"), "big.zip"); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Errorf("zip > лимита: %v", err)
	}
	// zip: суммарно больше лимита
	zipSum := filepath.Join(t.TempDir(), "sum.zip")
	if err := os.WriteFile(zipSum, buildZip(t, [][2]string{{"go/a", strings.Repeat("a", 60)}, {"go/b", strings.Repeat("b", 60)}}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(zipSum, filepath.Join(t.TempDir(), "sdk2"), "sum.zip"); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Errorf("zip сумма > лимита: %v", err)
	}

	// tar.gz: один файл больше лимита
	tarPath := filepath.Join(t.TempDir(), "big.tar.gz")
	if err := os.WriteFile(tarPath, buildTarGz(t, [][2]string{{"go/bin/go", strings.Repeat("a", 200)}}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(tarPath, filepath.Join(t.TempDir(), "sdk3"), "big.tar.gz"); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Errorf("tar > лимита: %v", err)
	}
	// tar.gz: суммарно больше лимита
	tarSum := filepath.Join(t.TempDir(), "sum.tar.gz")
	if err := os.WriteFile(tarSum, buildTarGz(t, [][2]string{{"go/a", strings.Repeat("a", 60)}, {"go/b", strings.Repeat("b", 60)}}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(tarSum, filepath.Join(t.TempDir(), "sdk4"), "sum.tar.gz"); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Errorf("tar сумма > лимита: %v", err)
	}
}

func TestMergePathEntries(t *testing.T) {
	existing := []string{`C:\Foo\`, " ", `C:\Bar`, `C:\Foo`}
	entries, added := MergePathEntries(existing, `C:\Foo`)
	if added {
		t.Errorf("дубликат (слэш/повтор) не должен добавляться: %v", entries)
	}
	if strings.Join(entries, "|") != `C:\Foo\|C:\Bar|C:\Foo` {
		t.Errorf("чужие записи потеряны/изменены: %v", entries)
	}
	entries, added = MergePathEntries([]string{`C:\Foo`, `C:\Bar`}, `C:\New\`)
	if !added || strings.Join(entries, "|") != `C:\Foo|C:\Bar|C:\New\` {
		t.Errorf("добавление новой записи: %v, added=%v", entries, added)
	}
	if runtime.GOOS == "windows" {
		if _, added := MergePathEntries([]string{`c:\foo`}, `C:\FOO\`); added {
			t.Error("на Windows сравнение должно быть регистронезависимым")
		}
	}
}

func TestAddUserPathDedupAndPreserve(t *testing.T) {
	orig := runProcessEnv
	defer func() { runProcessEnv = orig }()
	var calls [][]string
	var envs [][]string
	runProcessEnv = func(_ context.Context, name string, args []string, cwd string, timeout time.Duration, extraEnv []string) (selfupdate.CmdResult, error) {
		calls = append(calls, args)
		envs = append(envs, extraEnv)
		if len(calls) == 1 {
			return selfupdate.CmdResult{Stdout: `C:\Foo\;;C:\Tools;C:\Кириллица`}, nil
		}
		return selfupdate.CmdResult{}, nil
	}
	// уже есть (с завершающим слэшем) → только чтение, без записи
	if err := addUserPath(context.Background(), `C:\Foo`); err != nil {
		t.Fatalf("addUserPath: %v", err)
	}
	if len(calls) != 1 {
		t.Errorf("при дубликате не должно быть записи PATH: вызовов %d", len(calls))
	}
	if script := strings.Join(calls[0], " "); !strings.Contains(script, "OutputEncoding") || !strings.Contains(script, "UTF8") {
		t.Errorf("скрипт чтения PATH должен включать UTF-8 OutputEncoding: %s", script)
	}
	// новая запись → чтение + запись, чужие записи (включая не-ASCII) сохранены
	calls, envs = nil, nil
	if err := addUserPath(context.Background(), `C:\New`); err != nil {
		t.Fatalf("addUserPath new: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("ожидались чтение и запись PATH, вызовов %d", len(calls))
	}
	joined := strings.Join(envs[1], "\n")
	if !strings.Contains(joined, `ARES_SDK_NEW_PATH=C:\Foo\;C:\Tools;C:\Кириллица;C:\New`) {
		t.Errorf("новый PATH не сохранил чужие записи/не добавил новую: %v", envs[1])
	}
}

func TestInstallPathFailureReportsInstalled(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("addUserPath вызывается только на Windows")
	}
	orig := runProcessEnv
	defer func() { runProcessEnv = orig }()
	runProcessEnv = func(_ context.Context, _ string, _ []string, _ string, _ time.Duration, _ []string) (selfupdate.CmdResult, error) {
		return selfupdate.CmdResult{Stderr: "access denied"}, errors.New("exit status 1")
	}
	archive := fakeArchive(t, "go1.99.1")
	fake := newFakeGoServer(t, "go1.99.1", archive, runtime.GOARCH)
	dir := filepath.Join(t.TempDir(), "sdk")
	_, err := Install(context.Background(), InstallOptions{BaseURL: fake.server.URL, Dir: dir, AddPath: true})
	if err == nil || !strings.Contains(err.Error(), BinaryPath(dir)) || !strings.Contains(err.Error(), "PATH") {
		t.Fatalf("ожидалась ошибка с указанием установленного SDK и PATH: %v", err)
	}
	if _, statErr := os.Stat(BinaryPath(dir)); statErr != nil {
		t.Errorf("SDK должен остаться установленным после ошибки PATH: %v", statErr)
	}
}

func TestExtractRejectsMissingOrInvalidBinary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries [][2]string
	}{
		{"no-binary", [][2]string{{"go/VERSION", "go1.99.0\n"}, {"go/src/README", "x"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "sdk")
			oldBin := BinaryPath(dest)
			if err := os.MkdirAll(filepath.Dir(oldBin), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(oldBin, []byte("old-working-go"), 0o755); err != nil {
				t.Fatal(err)
			}
			ext := ".tar.gz"
			if runtime.GOOS == "windows" {
				ext = ".zip"
			}
			var data []byte
			if runtime.GOOS == "windows" {
				data = buildZip(t, tc.entries)
			} else {
				data = buildTarGz(t, tc.entries)
			}
			arc := filepath.Join(t.TempDir(), "bad"+ext)
			if err := os.WriteFile(arc, data, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := extractArchive(arc, dest, filepath.Base(arc)); err == nil || !strings.Contains(err.Error(), "go binary not found") {
				t.Fatalf("архив без go/bin/go должен быть отклонён: %v", err)
			}
			if got, err := os.ReadFile(oldBin); err != nil || string(got) != "old-working-go" {
				t.Errorf("старая установка потеряна: %q, %v", got, err)
			}
			entries, _ := os.ReadDir(dest)
			for _, e := range entries {
				if e.Name() != "go" {
					t.Errorf("остался временный каталог %s", e.Name())
				}
			}
		})
	}

	// go/bin/go как каталог — тоже ошибка, старая установка цела
	t.Run("binary-is-dir", func(t *testing.T) {
		dest := filepath.Join(t.TempDir(), "sdk")
		oldBin := BinaryPath(dest)
		if err := os.MkdirAll(filepath.Dir(oldBin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(oldBin, []byte("old-working-go"), 0o755); err != nil {
			t.Fatal(err)
		}
		// архив, где go/bin/go — каталог
		var data []byte
		if runtime.GOOS == "windows" {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			if _, err := zw.Create("go/bin/" + goExeName() + "/"); err != nil {
				t.Fatal(err)
			}
			if _, err := zw.Create("go/VERSION"); err != nil {
				t.Fatal(err)
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			data = buf.Bytes()
		} else {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			tw := tar.NewWriter(gz)
			if err := tw.WriteHeader(&tar.Header{Name: "go/bin/go/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
				t.Fatal(err)
			}
			if err := tw.WriteHeader(&tar.Header{Name: "go/VERSION", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			_, _ = tw.Write([]byte("x\n"))
			_ = tw.Close()
			_ = gz.Close()
			data = buf.Bytes()
		}
		ext := ".tar.gz"
		if runtime.GOOS == "windows" {
			ext = ".zip"
		}
		arc := filepath.Join(t.TempDir(), "dird"+ext)
		if err := os.WriteFile(arc, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := extractArchive(arc, dest, filepath.Base(arc)); err == nil || !strings.Contains(err.Error(), "go binary not found") {
			t.Fatalf("go/bin/go как каталог должен быть отклонён: %v", err)
		}
		if got, err := os.ReadFile(oldBin); err != nil || string(got) != "old-working-go" {
			t.Errorf("старая установка потеряна: %q, %v", got, err)
		}
		entries, _ := os.ReadDir(dest)
		for _, e := range entries {
			if e.Name() != "go" {
				t.Errorf("остался временный каталог %s", e.Name())
			}
		}
	})
}

func TestExtractTarGzSkipsPAXHeaders(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	global := &tar.Header{
		Typeflag: tar.TypeXGlobalHeader,
		Name:     "pax_global_header",
	}
	if err := tw.WriteHeader(global); err != nil {
		t.Skipf("tar.Writer не поддерживает TypeXGlobalHeader: %v", err)
	}
	content := "fake-go-pax"
	if err := tw.WriteHeader(&tar.Header{Name: "go/bin/" + goExeName(), Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	arc := filepath.Join(t.TempDir(), "go1.99.0.tar.gz")
	if err := os.WriteFile(arc, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "sdk")
	if err := extractArchive(arc, dest, filepath.Base(arc)); err != nil {
		t.Fatalf("PAX global header не должен ломать распаковку: %v", err)
	}
	if data, err := os.ReadFile(BinaryPath(dest)); err != nil || string(data) != content {
		t.Errorf("бинарник = %q, %v", data, err)
	}
}

func TestExtractCleansStaleBackupsAndWarnsOnFailure(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "sdk")
	if err := os.MkdirAll(filepath.Join(dest, ".ares-go-old-stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, ".ares-go-old-stale", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// старая рабочая установка
	oldBin := BinaryPath(dest)
	if err := os.MkdirAll(filepath.Dir(oldBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldBin, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	arc := filepath.Join(t.TempDir(), "go1.99.0"+ext)
	if err := os.WriteFile(arc, fakeArchive(t, "go1.99.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	origRemove, origWarn := removeAll, extractWarn
	defer func() { removeAll, extractWarn = origRemove, origWarn }()
	var warnings []string
	extractWarn = func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }
	var failedBackup string
	removeAll = func(path string) error {
		if strings.Contains(filepath.Base(path), ".ares-go-old-") {
			failedBackup = path
			return os.ErrPermission
		}
		return origRemove(path)
	}
	if err := extractArchive(arc, dest, filepath.Base(arc)); err != nil {
		t.Fatalf("extractArchive: %v", err)
	}
	if len(warnings) == 0 || failedBackup == "" || !strings.Contains(strings.Join(warnings, " "), failedBackup) {
		t.Errorf("ошибка удаления backup должна давать предупреждение: warnings=%v backup=%q", warnings, failedBackup)
	}
	if data, err := os.ReadFile(BinaryPath(dest)); err != nil || string(data) != "fake-go-binary-go1.99.0" {
		t.Errorf("новая установка не применена: %q %v", data, err)
	}
	// при следующей установке (removeAll снова рабочий) старые копии вычищаются
	removeAll = origRemove
	if err := extractArchive(arc, dest, filepath.Base(arc)); err != nil {
		t.Fatalf("повторный extractArchive: %v", err)
	}
	entries, _ := os.ReadDir(dest)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".ares-go-old-") || strings.HasPrefix(e.Name(), ".ares-go-tmp-") {
			t.Errorf("остался временный/старый каталог %s", e.Name())
		}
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
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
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
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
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
	t.Setenv("ARES_LANG", "en") // тексты ошибок локализованы по окружению процесса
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
		{"go/bin/" + goExeName(), "binary"},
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
	if data, err := os.ReadFile(BinaryPath(dest)); err != nil || string(data) != "binary" {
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

// TestInstallErrorsMaskBaseURLSecrets: ошибки sdk.error.* (текст i18n + URL из baseURL
// + %v *url.Error) проходят security.MaskURLSecrets, поэтому userinfo и query-секреты
// из ARES_GO_DL_URL не утекают в тексты ошибок.
func TestInstallErrorsMaskBaseURLSecrets(t *testing.T) {
	t.Run("connection refused masks userinfo and query token", func(t *testing.T) {
		_, err := Install(context.Background(), InstallOptions{
			BaseURL: "http://user:s3cr3tpass@127.0.0.1:1/dl?token=qtoksecret777",
			Dir:     t.TempDir(),
			AddPath: false,
			Timeout: 5 * time.Second,
		})
		if err == nil {
			t.Fatal("Install к недоступному BaseURL должен вернуть ошибку")
		}
		msg := err.Error()
		for _, leak := range []string{"s3cr3tpass", "user:", "qtoksecret777"} {
			if strings.Contains(msg, leak) {
				t.Errorf("утечка %q в ошибке: %q", leak, msg)
			}
		}
		if !strings.Contains(msg, "***") {
			t.Errorf("ожидалась маскировка *** в ошибке: %q", msg)
		}
	})

	t.Run("HTTP 500 masks userinfo and query api_key", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		defer srv.Close()
		host := strings.TrimPrefix(srv.URL, "http://")
		_, err := Install(context.Background(), InstallOptions{
			BaseURL: "http://user:pass@" + host + "/dl?api_key=apikeysecret888",
			Dir:     t.TempDir(),
			AddPath: false,
			Timeout: 5 * time.Second,
		})
		if err == nil {
			t.Fatal("Install при HTTP 500 должен вернуть ошибку")
		}
		msg := err.Error()
		for _, leak := range []string{"pass@", "apikeysecret888"} {
			if strings.Contains(msg, leak) {
				t.Errorf("утечка %q в ошибке: %q", leak, msg)
			}
		}
		if !strings.Contains(msg, "HTTP 500") || !strings.Contains(msg, "***") {
			t.Errorf("ожидались HTTP 500 и ***: %q", msg)
		}
	})

	t.Run("downloadAndVerify masks secrets", func(t *testing.T) {
		_, err := downloadAndVerify(context.Background(), InstallOptions{
			BaseURL: "http://user:dlpass@127.0.0.1:1/dl?token=dlsecret999",
			Timeout: 5 * time.Second,
		}, &downloadFile{Filename: "go1.27.5.linux-amd64.tar.gz"})
		if err == nil {
			t.Fatal("downloadAndVerify к недоступному BaseURL должен вернуть ошибку")
		}
		msg := err.Error()
		for _, leak := range []string{"dlpass", "dlsecret999"} {
			if strings.Contains(msg, leak) {
				t.Errorf("утечка %q в ошибке: %q", leak, msg)
			}
		}
		if !strings.Contains(msg, "***") {
			t.Errorf("ожидалась маскировка *** в ошибке: %q", msg)
		}
	})
}
