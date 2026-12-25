package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"ares/internal/buildinfo"
	"ares/internal/updater"
)

type updateHits struct {
	api, checksums, asset atomic.Int32
}

// startUpdateServer поднимает httptest-сервер GitHub API и ассетов релиза.
func startUpdateServer(t *testing.T, tag string, binary []byte, badChecksum bool) (*httptest.Server, *updateHits) {
	t.Helper()
	asset := updater.AssetName(tag, runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(binary)
	hexSum := hex.EncodeToString(sum[:])
	if badChecksum {
		hexSum = strings.Repeat("0", 64)
	}
	hits := &updateHits{}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		hits.api.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": tag,
			"assets": []map[string]any{
				{"name": asset, "browser_download_url": srv.URL + "/assets/" + asset, "size": len(binary)},
				{"name": "checksums.txt", "browser_download_url": srv.URL + "/assets/checksums.txt", "size": 100},
			},
		})
	})
	mux.HandleFunc("/assets/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		hits.checksums.Add(1)
		_, _ = w.Write([]byte(hexSum + "  " + asset + "\n"))
	})
	mux.HandleFunc("/assets/"+asset, func(w http.ResponseWriter, r *http.Request) {
		hits.asset.Add(1)
		_, _ = w.Write(binary)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, hits
}

// setUpdateBuild задаёт buildinfo.Version/Repository для runUpdate (с восстановлением).
func setUpdateBuild(t *testing.T, version, repo string) {
	t.Helper()
	oldVersion, oldRepo := buildinfo.Version, buildinfo.Repository
	t.Cleanup(func() { buildinfo.Version, buildinfo.Repository = oldVersion, oldRepo })
	buildinfo.Version = version
	buildinfo.Repository = repo
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_LANG", "en")
}

func TestUpdateCheckNewer(t *testing.T) {
	setUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, hits := startUpdateServer(t, "v0.0.0.99", []byte("binary-v99"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)
	var code int
	out := captureStdout(t, func() {
		code = runUpdate([]string{"--check"}, t.TempDir(), t.TempDir())
	})
	if code != 0 {
		t.Fatalf("--check exit = %d, out=%q", code, out)
	}
	for _, want := range []string{"v0.0.0.99", "v0.0.0.1"} {
		if !strings.Contains(out, want) {
			t.Errorf("вывод --check не содержит %q: %q", want, out)
		}
	}
	if hits.api.Load() != 1 || hits.checksums.Load() != 0 || hits.asset.Load() != 0 {
		t.Errorf("запросы: api=%d checksums=%d asset=%d, want 1/0/0", hits.api.Load(), hits.checksums.Load(), hits.asset.Load())
	}
}

func TestUpdateCheckUpToDate(t *testing.T) {
	setUpdateBuild(t, "v0.0.0.21", "o/r")
	srv, _ := startUpdateServer(t, "v0.0.0.21", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)
	var code int
	out := captureStdout(t, func() {
		code = runUpdate([]string{"--check"}, t.TempDir(), t.TempDir())
	})
	if code != 0 {
		t.Fatalf("--check exit = %d, out=%q", code, out)
	}
	if !strings.Contains(out, "up to date") || !strings.Contains(out, "v0.0.0.21") {
		t.Errorf("вывод up-to-date = %q", out)
	}
}

func TestUpdateYesInstallsVerified(t *testing.T) {
	setUpdateBuild(t, "v0.0.0.1", "o/r")
	binary := []byte("new-binary-bytes")
	srv, hits := startUpdateServer(t, "v0.0.0.99", binary, false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)
	oldInstall := updateInstall
	t.Cleanup(func() { updateInstall = oldInstall })
	var got []byte
	updateInstall = func(ctx context.Context, u *updater.Update) error {
		return updater.Install(ctx, u, nil, func(b []byte) error {
			got = append([]byte(nil), b...)
			return nil
		})
	}
	var code int
	out := captureStdout(t, func() {
		code = runUpdate([]string{"--yes"}, t.TempDir(), t.TempDir())
	})
	if code != 0 {
		t.Fatalf("--yes exit = %d, out=%q", code, out)
	}
	if string(got) != string(binary) {
		t.Errorf("replace получил %q, want %q", got, binary)
	}
	if !strings.Contains(out, "updated to v0.0.0.99") {
		t.Errorf("вывод --yes = %q", out)
	}
	if hits.checksums.Load() != 1 || hits.asset.Load() != 1 {
		t.Errorf("запросы: checksums=%d asset=%d, want 1/1", hits.checksums.Load(), hits.asset.Load())
	}
}

func TestUpdateNonTerminalNeedsYes(t *testing.T) {
	setUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, hits := startUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = pr
	t.Cleanup(func() {
		os.Stdin = oldStdin
		_ = pw.Close()
		_ = pr.Close()
	})
	var code int
	var out string
	stderr := captureStderr(t, func() {
		out = captureStdout(t, func() {
			code = runUpdate(nil, t.TempDir(), t.TempDir())
		})
	})
	if code != 1 {
		t.Fatalf("без --yes в не-терминале exit = %d, want 1 (out=%q)", code, out)
	}
	if !strings.Contains(stderr, "run in a terminal or pass --yes") {
		t.Errorf("stderr = %q", stderr)
	}
	if hits.checksums.Load() != 0 || hits.asset.Load() != 0 {
		t.Errorf("загрузка без подтверждения: checksums=%d asset=%d", hits.checksums.Load(), hits.asset.Load())
	}
}

func TestUpdateBadChecksumFails(t *testing.T) {
	setUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, _ := startUpdateServer(t, "v0.0.0.99", []byte("binary"), true)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)
	oldInstall := updateInstall
	t.Cleanup(func() { updateInstall = oldInstall })
	replaced := false
	updateInstall = func(ctx context.Context, u *updater.Update) error {
		return updater.Install(ctx, u, nil, func(b []byte) error {
			replaced = true
			return nil
		})
	}
	var code int
	var out string
	stderr := captureStderr(t, func() {
		out = captureStdout(t, func() {
			code = runUpdate([]string{"--yes"}, t.TempDir(), t.TempDir())
		})
	})
	if code != 1 {
		t.Fatalf("битая контрольная сумма: exit = %d, want 1 (out=%q)", code, out)
	}
	if !strings.Contains(stderr, "update failed") || !strings.Contains(stderr, "checksum mismatch") {
		t.Errorf("stderr = %q", stderr)
	}
	if replaced {
		t.Error("replace не должен вызываться при битой контрольной сумме")
	}
}

func TestUpdateDevVersion(t *testing.T) {
	setUpdateBuild(t, "dev", "o/r")
	t.Setenv("ARES_UPDATE_API_URL", "http://127.0.0.1:1")
	var code int
	out := captureStdout(t, func() {
		code = runUpdate(nil, t.TempDir(), t.TempDir())
	})
	if code != 0 {
		t.Fatalf("dev-версия: exit = %d, want 0 (out=%q)", code, out)
	}
	if !strings.Contains(out, "cannot be checked") {
		t.Errorf("вывод dev-версии = %q", out)
	}
}

func TestUpdateUnknownFlag(t *testing.T) {
	setUpdateBuild(t, "v0.0.0.1", "o/r")
	var code int
	stderr := captureStderr(t, func() {
		_ = captureStdout(t, func() {
			code = runUpdate([]string{"--bogus"}, t.TempDir(), t.TempDir())
		})
	})
	if code != 1 {
		t.Fatalf("неизвестный флаг exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "Unknown argument") || !strings.Contains(stderr, "ares update [--check] [--yes]") {
		t.Errorf("stderr = %q", stderr)
	}
}
