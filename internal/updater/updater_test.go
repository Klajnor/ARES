package updater

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/buildinfo"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want []int
		ok   bool
	}{
		{"v0.0.0.21", []int{0, 0, 0, 21}, true},
		{"V1.2.3.4", []int{1, 2, 3, 4}, true},
		{"1.2.3", []int{1, 2, 3, 0}, true},
		{"1.2", []int{1, 2, 0, 0}, true},
		{"v0.0.0.9", []int{0, 0, 0, 9}, true},
		{"", nil, false},
		{"dev", nil, false},
		{"v", nil, false},
		{"1", nil, false},
		{"1.2.3.4.5", nil, false},
		{"1.a.3", nil, false},
		{"1..3", nil, false},
		{"-1.2", nil, false},
		{"v1.2-beta", nil, false},
	}
	for _, tc := range cases {
		got, ok := ParseVersion(tc.in)
		if ok != tc.ok {
			t.Errorf("ParseVersion(%q) ok = %v, want %v", tc.in, ok, tc.ok)
			continue
		}
		if !tc.ok {
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("ParseVersion(%q) len = %d, want %d", tc.in, len(got), len(tc.want))
			continue
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("ParseVersion(%q) = %v, want %v", tc.in, got, tc.want)
				break
			}
		}
	}
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v0.0.0.10", "v0.0.0.9", true},
		{"v0.0.0.9", "v0.0.0.10", false},
		{"v0.0.0.10", "v0.0.0.10", false},
		{"1.2.3.4", "1.2.3", true},
		{"1.2.3", "1.2.3.0", false},
		{"v2.0.0.0", "v1.9.9.9", true},
		{"v0.0.1.0", "v0.0.0.99", true},
		{"v0.0.0.22", "dev", false},
		{"v0.0.0.22", "", false},
		{"dev", "v0.0.0.21", false},
		{"garbage", "v0.0.0.21", false},
		{"v0.0.0.22", "garbage", false},
		{"", "v0.0.0.21", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.latest, tc.current); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestAssetName(t *testing.T) {
	cases := []struct{ tag, goos, goarch, want string }{
		{"v0.0.0.21", "windows", "amd64", "ares-v0.0.0.21-windows-amd64.exe"},
		{"v0.0.0.21", "linux", "amd64", "ares-v0.0.0.21-linux-amd64"},
		{"v0.0.0.21", "darwin", "arm64", "ares-v0.0.0.21-darwin-arm64"},
	}
	for _, tc := range cases {
		if got := AssetName(tc.tag, tc.goos, tc.goarch); got != tc.want {
			t.Errorf("AssetName(%q, %q, %q) = %q, want %q", tc.tag, tc.goos, tc.goarch, got, tc.want)
		}
	}
}

func TestCheckEnabled(t *testing.T) {
	env := func(v string) func(string) string {
		return func(key string) string {
			if key == "ARES_UPDATE_CHECK" {
				return v
			}
			return ""
		}
	}
	enabled := []string{"", "1", "true", "yes", "on", "anything"}
	for _, v := range enabled {
		if !CheckEnabled(env(v)) {
			t.Errorf("CheckEnabled(%q) = false, want true", v)
		}
	}
	disabled := []string{"0", "false", "FALSE", " off ", "No", "no"}
	for _, v := range disabled {
		if CheckEnabled(env(v)) {
			t.Errorf("CheckEnabled(%q) = true, want false", v)
		}
	}
	if !CheckEnabled(nil) {
		t.Error("CheckEnabled(nil) = false, want true")
	}
}

func TestValidUpdateURL(t *testing.T) {
	valid := []string{
		"https://api.github.com",
		"https://example.com/path?x=1",
		"http://localhost:8080/x",
		"http://127.0.0.1:1234",
		"http://127.1.2.3/x",
		"http://[::1]:8080/x",
	}
	for _, raw := range valid {
		if err := validUpdateURL(raw); err != nil {
			t.Errorf("validUpdateURL(%q) = %v, want nil", raw, err)
		}
	}
	invalid := []string{
		"",
		"://bad",
		"https://",
		"http://example.com",
		"http://example.com/path?token=secret",
		"http://192.168.1.10/x",
		"ftp://example.com",
		"file:///etc/passwd",
	}
	for _, raw := range invalid {
		err := validUpdateURL(raw)
		if err == nil {
			t.Errorf("validUpdateURL(%q) = nil, want error", raw)
			continue
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "token") {
			t.Errorf("validUpdateURL(%q) error leaks query: %v", raw, err)
		}
	}
	err := validUpdateURL("http://example.com/path?token=secret")
	if err == nil || !strings.Contains(err.Error(), "https required") || !strings.Contains(err.Error(), "example.com") {
		t.Errorf("insecure error = %v", err)
	}
}

func TestCurrentRepoAndVersion(t *testing.T) {
	oldRepo, oldVersion := buildinfo.Repository, buildinfo.Version
	t.Cleanup(func() {
		buildinfo.Repository = oldRepo
		buildinfo.Version = oldVersion
	})

	buildinfo.Version = "v0.0.0.21"
	buildinfo.Repository = "o/r"
	repo, version := CurrentRepoAndVersion(context.Background(), t.TempDir())
	if repo != "o/r" || version != "v0.0.0.21" {
		t.Fatalf("CurrentRepoAndVersion = (%q, %q), want (o/r, v0.0.0.21)", repo, version)
	}

	buildinfo.Repository = ""
	t.Setenv("ARES_GITHUB_REPO", "env/repo")
	repo, version = CurrentRepoAndVersion(context.Background(), t.TempDir())
	if repo != "env/repo" || version != "v0.0.0.21" {
		t.Fatalf("CurrentRepoAndVersion fallback = (%q, %q), want (env/repo, v0.0.0.21)", repo, version)
	}
}

func TestLatestRelease(t *testing.T) {
	ctx := context.Background()

	t.Run("parses release", func(t *testing.T) {
		var gotUA, gotAccept, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotUA = r.Header.Get("User-Agent")
			gotAccept = r.Header.Get("Accept")
			gotPath = r.URL.Path
			_, _ = io.WriteString(w, `{"tag_name":"v0.0.0.21","assets":[{"name":"ares-v0.0.0.21-windows-amd64.exe","browser_download_url":"https://example.test/ares.exe","size":12345},{"name":"checksums.txt","browser_download_url":"https://example.test/checksums.txt","size":99}]}`)
		}))
		defer srv.Close()

		rel, err := LatestRelease(ctx, srv.Client(), srv.URL, "o/r")
		if err != nil {
			t.Fatalf("LatestRelease: %v", err)
		}
		if rel.Tag != "v0.0.0.21" {
			t.Errorf("tag = %q, want v0.0.0.21", rel.Tag)
		}
		if len(rel.Assets) != 2 {
			t.Fatalf("assets len = %d, want 2", len(rel.Assets))
		}
		if a := rel.Assets[0]; a.Name != "ares-v0.0.0.21-windows-amd64.exe" || a.URL != "https://example.test/ares.exe" || a.Size != 12345 {
			t.Errorf("asset[0] = %+v", a)
		}
		if a := rel.Assets[1]; a.Name != "checksums.txt" || a.URL != "https://example.test/checksums.txt" || a.Size != 99 {
			t.Errorf("asset[1] = %+v", a)
		}
		if gotPath != "/repos/o/r/releases/latest" {
			t.Errorf("path = %q", gotPath)
		}
		if gotUA != "ares" {
			t.Errorf("User-Agent = %q, want ares", gotUA)
		}
		if gotAccept != "application/vnd.github+json" {
			t.Errorf("Accept = %q", gotAccept)
		}
	})

	t.Run("non-200 error without body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "topsecret-token")
		}))
		defer srv.Close()
		rel, err := LatestRelease(ctx, srv.Client(), srv.URL, "o/r")
		if err == nil || rel != nil {
			t.Fatalf("got (%v, %v), want nil, error", rel, err)
		}
		if !strings.Contains(err.Error(), "404") {
			t.Errorf("error %q does not mention status", err)
		}
		if strings.Contains(err.Error(), "topsecret-token") {
			t.Errorf("error leaks response body: %q", err)
		}
	})

	t.Run("bad JSON error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "{not-json")
		}))
		defer srv.Close()
		if _, err := LatestRelease(ctx, srv.Client(), srv.URL, "o/r"); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
	})

	t.Run("empty repo error", func(t *testing.T) {
		if _, err := LatestRelease(ctx, nil, DefaultAPIBase, ""); err == nil {
			t.Fatal("expected error for empty repo")
		}
	})
}

type releaseFixture struct {
	tag    string // "" → сервер отвечает 500
	assets []string
}

func newReleaseServer(t *testing.T, f *releaseFixture) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	hits := &atomic.Int64{}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if f.tag == "" {
			http.Error(w, "server failure", http.StatusInternalServerError)
			return
		}
		type asset struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
		}
		assets := make([]asset, 0, len(f.assets))
		for _, name := range f.assets {
			assets = append(assets, asset{Name: name, BrowserDownloadURL: srv.URL + "/assets/" + name, Size: 123})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": f.tag, "assets": assets})
	})
	mux.HandleFunc("/assets/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not implemented", http.StatusNotFound)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, hits
}

func TestCheckNow(t *testing.T) {
	ctx := context.Background()
	const latestTag = "v0.0.0.22"
	winAsset := AssetName(latestTag, "windows", "amd64")
	linuxAsset := AssetName(latestTag, "linux", "amd64")
	baseOpts := func(dir string) Options {
		return Options{SettingsDir: dir, CurrentVersion: "v0.0.0.21", Repo: "o/r", GOOS: "windows", GOARCH: "amd64"}
	}

	t.Run("newer release returns update and saves cache", func(t *testing.T) {
		srv, hits := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{winAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u, err := CheckNow(ctx, baseOpts(dir))
		if err != nil {
			t.Fatalf("CheckNow: %v", err)
		}
		if u == nil {
			t.Fatal("CheckNow returned nil update")
		}
		if u.Current != "v0.0.0.21" || u.Latest != latestTag || u.Repo != "o/r" {
			t.Errorf("update header = %+v", u)
		}
		if u.AssetName != winAsset || u.AssetURL != srv.URL+"/assets/"+winAsset {
			t.Errorf("asset = %q %q", u.AssetName, u.AssetURL)
		}
		if u.ChecksumsURL != srv.URL+"/assets/checksums.txt" {
			t.Errorf("ChecksumsURL = %q", u.ChecksumsURL)
		}
		if u.Size != 123 {
			t.Errorf("Size = %d, want 123", u.Size)
		}
		if hits.Load() != 1 {
			t.Errorf("hits = %d, want 1", hits.Load())
		}
		raw, err := os.ReadFile(filepath.Join(dir, "update-check.json"))
		if err != nil {
			t.Fatalf("read cache: %v", err)
		}
		var file map[string]any
		if err := json.Unmarshal(raw, &file); err != nil {
			t.Fatalf("cache JSON: %v", err)
		}
		for _, key := range []string{"checked_at", "repo", "latest_tag", "asset_name", "asset_url", "checksums_url", "size"} {
			if _, ok := file[key]; !ok {
				t.Errorf("cache JSON missing key %q", key)
			}
		}
		if file["repo"] != "o/r" || file["latest_tag"] != latestTag || file["asset_name"] != winAsset {
			t.Errorf("cache values = %v", file)
		}
		ts, _ := file["checked_at"].(string)
		if !strings.HasSuffix(ts, "Z") {
			t.Errorf("checked_at = %q, want UTC RFC3339", ts)
		}
		if _, err := time.Parse(time.RFC3339Nano, ts); err != nil {
			t.Errorf("checked_at %q: %v", ts, err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(filepath.Join(dir, "update-check.json"))
			if err != nil {
				t.Fatalf("stat cache: %v", err)
			}
			if info.Mode().Perm() != 0600 {
				t.Errorf("cache mode = %o, want 600", info.Mode().Perm())
			}
		}
		c := loadCache(dir)
		if c == nil || c.AssetURL != u.AssetURL || c.ChecksumsURL != u.ChecksumsURL || c.Size != u.Size || c.SkippedTag != "" {
			t.Errorf("loaded cache = %+v", c)
		}
	})

	t.Run("older tag returns nil", func(t *testing.T) {
		srv, hits := newReleaseServer(t, &releaseFixture{tag: "v0.0.0.20", assets: []string{winAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u, err := CheckNow(ctx, baseOpts(dir))
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
		if hits.Load() != 1 {
			t.Errorf("hits = %d, want 1", hits.Load())
		}
	})

	t.Run("equal tag returns nil", func(t *testing.T) {
		srv, _ := newReleaseServer(t, &releaseFixture{tag: "v0.0.0.21", assets: []string{winAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		u, err := CheckNow(ctx, baseOpts(t.TempDir()))
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
	})

	t.Run("matching asset missing returns nil and caches tag", func(t *testing.T) {
		srv, hits := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{linuxAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u, err := CheckNow(ctx, baseOpts(dir))
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1", hits.Load())
		}
		c := loadCache(dir)
		if c == nil || c.LatestTag != latestTag || c.Repo != "o/r" || c.AssetURL != "" {
			t.Fatalf("cache = %+v", c)
		}
		u2, err := CheckStartup(ctx, baseOpts(dir))
		if err != nil || u2 != nil {
			t.Fatalf("CheckStartup = (%v, %v), want nil, nil", u2, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits after CheckStartup = %d, want 1 (fresh cache)", hits.Load())
		}
	})

	t.Run("checksums asset missing returns nil and caches tag", func(t *testing.T) {
		srv, _ := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{winAsset}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u, err := CheckNow(ctx, baseOpts(dir))
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
		if c := loadCache(dir); c == nil || c.LatestTag != latestTag {
			t.Fatalf("cache = %+v", c)
		}
	})

	t.Run("insecure API base errors without request", func(t *testing.T) {
		opts := baseOpts(t.TempDir())
		opts.APIBase = "http://example.com"
		u, err := CheckNow(ctx, opts)
		if err == nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, error", u, err)
		}
		if !strings.Contains(err.Error(), "https required") {
			t.Errorf("error = %v, want https required", err)
		}
	})

	t.Run("insecure asset URL errors", func(t *testing.T) {
		body := `{"tag_name":"` + latestTag + `","assets":[` +
			`{"name":"` + winAsset + `","browser_download_url":"http://example.com/ares.exe?token=secret","size":10},` +
			`{"name":"checksums.txt","browser_download_url":"https://example.com/checksums.txt","size":10}]}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, body)
		}))
		defer srv.Close()
		opts := baseOpts(t.TempDir())
		opts.APIBase = srv.URL
		u, err := CheckNow(ctx, opts)
		if err == nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, error", u, err)
		}
		if !strings.Contains(err.Error(), "https required") {
			t.Errorf("error = %v, want https required", err)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Errorf("error leaks query: %v", err)
		}
		if c := loadCache(opts.SettingsDir); c != nil {
			t.Errorf("cache written on insecure URL: %+v", c)
		}
	})

	t.Run("dev or empty current makes no request", func(t *testing.T) {
		for _, current := range []string{"dev", ""} {
			srv, hits := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{winAsset, "checksums.txt"}})
			t.Setenv("ARES_UPDATE_API_URL", srv.URL)
			opts := baseOpts(t.TempDir())
			opts.CurrentVersion = current
			u, err := CheckNow(ctx, opts)
			if err != nil || u != nil {
				t.Fatalf("current %q: got (%v, %v), want nil, nil", current, u, err)
			}
			if hits.Load() != 0 {
				t.Errorf("current %q: hits = %d, want 0", current, hits.Load())
			}
		}
	})

	t.Run("empty repo makes no request", func(t *testing.T) {
		srv, hits := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{winAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		opts := baseOpts(t.TempDir())
		opts.Repo = ""
		u, err := CheckNow(ctx, opts)
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
		if hits.Load() != 0 {
			t.Errorf("hits = %d, want 0", hits.Load())
		}
	})

	t.Run("explicit APIBase wins over env", func(t *testing.T) {
		srv, hits := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{winAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", "http://127.0.0.1:1")
		opts := baseOpts(t.TempDir())
		opts.APIBase = srv.URL
		u, err := CheckNow(ctx, opts)
		if err != nil {
			t.Fatalf("CheckNow: %v", err)
		}
		if u == nil || hits.Load() != 1 {
			t.Fatalf("u=%v hits=%d", u, hits.Load())
		}
	})

	t.Run("linux platform asset selected", func(t *testing.T) {
		srv, _ := newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{linuxAsset, "checksums.txt"}})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		opts := baseOpts(t.TempDir())
		opts.GOOS, opts.GOARCH = "linux", "amd64"
		u, err := CheckNow(ctx, opts)
		if err != nil || u == nil {
			t.Fatalf("got (%v, %v), want update", u, err)
		}
		if u.AssetName != linuxAsset {
			t.Errorf("AssetName = %q, want %q", u.AssetName, linuxAsset)
		}
	})

	t.Run("API error propagates and leaves cache untouched", func(t *testing.T) {
		srv, _ := newReleaseServer(t, &releaseFixture{tag: ""})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		old := &cache{CheckedAt: time.Now().UTC().Add(-48 * time.Hour), Repo: "o/r", LatestTag: "v0.0.0.1"}
		if err := saveCache(dir, old); err != nil {
			t.Fatalf("save cache: %v", err)
		}
		u, err := CheckNow(ctx, baseOpts(dir))
		if err == nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, error", u, err)
		}
		c := loadCache(dir)
		if c == nil || c.LatestTag != "v0.0.0.1" {
			t.Errorf("cache changed after error: %+v", c)
		}
	})
}

type assetServerConfig struct {
	checksumsStatus int
	checksumsBody   string
	assetStatus     int
	assetBody       []byte
}

func newAssetServer(t *testing.T, cfg assetServerConfig) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			if cfg.checksumsStatus != 0 {
				w.WriteHeader(cfg.checksumsStatus)
				return
			}
			_, _ = io.WriteString(w, cfg.checksumsBody)
		case "/asset":
			if cfg.assetStatus != 0 {
				w.WriteHeader(cfg.assetStatus)
				return
			}
			_, _ = w.Write(cfg.assetBody)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func updateForServer(srv *httptest.Server, assetName string) *Update {
	return &Update{
		Current:      "v0.0.0.21",
		Latest:       "v0.0.0.22",
		Repo:         "o/r",
		AssetName:    assetName,
		AssetURL:     srv.URL + "/asset",
		ChecksumsURL: srv.URL + "/checksums.txt",
	}
}

func TestDownloadAndVerify(t *testing.T) {
	ctx := context.Background()
	const assetName = "ares-v0.0.0.22-windows-amd64.exe"
	payload := make([]byte, 1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand: %v", err)
	}
	sum := sha256.Sum256(payload)
	goodHex := hex.EncodeToString(sum[:])

	t.Run("valid checksums and binary", func(t *testing.T) {
		checksums := fmt.Sprintf("%s  other.bin\n%s  %s\n", strings.Repeat("0", 64), goodHex, assetName)
		srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetBody: payload})
		got, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client())
		if err != nil {
			t.Fatalf("DownloadAndVerify: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatal("downloaded bytes differ from payload")
		}
	})

	t.Run("binary marker and extra spaces", func(t *testing.T) {
		checksums := fmt.Sprintf("%s   *%s\r\n", goodHex, assetName)
		srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetBody: payload})
		got, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client())
		if err != nil {
			t.Fatalf("DownloadAndVerify: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatal("downloaded bytes differ from payload")
		}
	})

	t.Run("wrong hash errors without leaking content", func(t *testing.T) {
		secret := []byte("SUPER-SECRET-BINARY")
		checksums := fmt.Sprintf("%s  %s\n", strings.Repeat("0", 64), assetName)
		srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetBody: secret})
		got, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client())
		if err == nil || got != nil {
			t.Fatalf("got (%v, %v), want nil, error", got, err)
		}
		if !strings.Contains(err.Error(), assetName) {
			t.Errorf("error %q does not mention asset name", err)
		}
		if strings.Contains(err.Error(), "SUPER-SECRET-BINARY") {
			t.Errorf("error leaks content: %q", err)
		}
	})

	t.Run("missing entry errors", func(t *testing.T) {
		checksums := fmt.Sprintf("%s  other.bin\n", goodHex)
		srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetBody: payload})
		if _, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client()); err == nil {
			t.Fatal("expected error for missing checksum entry")
		}
	})

	t.Run("checksums 404 errors", func(t *testing.T) {
		srv := newAssetServer(t, assetServerConfig{checksumsStatus: http.StatusNotFound, assetBody: payload})
		if _, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client()); err == nil {
			t.Fatal("expected error for checksums 404")
		}
	})

	t.Run("binary 500 errors", func(t *testing.T) {
		checksums := fmt.Sprintf("%s  %s\n", goodHex, assetName)
		srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetStatus: http.StatusInternalServerError})
		if _, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client()); err == nil {
			t.Fatal("expected error for binary 500")
		}
	})

	t.Run("checksums over cap errors", func(t *testing.T) {
		checksums := strings.Repeat("x", int(maxChecksumsSize)+16)
		srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetBody: payload})
		if _, err := DownloadAndVerify(ctx, updateForServer(srv, assetName), srv.Client()); err == nil {
			t.Fatal("expected error for oversized checksums")
		}
	})

	t.Run("insecure URLs error without request", func(t *testing.T) {
		var hits atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = w.Write([]byte("data"))
		}))
		defer srv.Close()
		u := updateForServer(srv, assetName)
		u.AssetURL = "http://example.com/asset?token=secret"
		if _, err := DownloadAndVerify(ctx, u, srv.Client()); err == nil || !strings.Contains(err.Error(), "https required") {
			t.Fatalf("insecure asset URL error = %v", err)
		}
		u = updateForServer(srv, assetName)
		u.ChecksumsURL = "http://example.com/checksums.txt"
		if _, err := DownloadAndVerify(ctx, u, srv.Client()); err == nil || !strings.Contains(err.Error(), "https required") {
			t.Fatalf("insecure checksums URL error = %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("hits = %d, want 0 (validation must precede requests)", hits.Load())
		}
	})

	t.Run("nil update errors", func(t *testing.T) {
		if _, err := DownloadAndVerify(ctx, nil, nil); err == nil {
			t.Fatal("expected error for nil update")
		}
	})
}

func TestCleanupDir(t *testing.T) {
	dir := t.TempDir()
	keep := []string{"ares.exe", "ares.exe.old-200", "other.exe.old-5", "unrelated.txt"}
	remove := []string{"ares.exe.old-100", "ares.exe.old-1", ".ares-update-abc", ".ares-update-123"}
	for _, name := range append(append([]string(nil), keep...), remove...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	cleanupDir(dir, "ares.exe", 200)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	sort.Strings(got)
	sort.Strings(keep)
	if len(got) != len(keep) {
		t.Fatalf("remaining = %v, want %v", got, keep)
	}
	for i := range keep {
		if got[i] != keep[i] {
			t.Fatalf("remaining = %v, want %v", got, keep)
		}
	}
}

func TestReplaceFile(t *testing.T) {
	t.Run("replaces content and leaves no leftovers", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "ares.exe")
		if err := os.WriteFile(target, []byte("old-content"), 0644); err != nil {
			t.Fatalf("write target: %v", err)
		}
		if err := ReplaceFile(target, []byte("new-content")); err != nil {
			t.Fatalf("ReplaceFile: %v", err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if string(got) != "new-content" {
			t.Fatalf("target content = %q, want new-content", got)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(target)
			if err != nil {
				t.Fatalf("stat target: %v", err)
			}
			if info.Mode().Perm() != 0755 {
				t.Errorf("mode = %o, want 755", info.Mode().Perm())
			}
		}
		assertDirEntries(t, dir, "ares.exe")

		if err := ReplaceFile(target, []byte("second-content")); err != nil {
			t.Fatalf("second ReplaceFile: %v", err)
		}
		got, err = os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if string(got) != "second-content" {
			t.Fatalf("target content = %q, want second-content", got)
		}
		assertDirEntries(t, dir, "ares.exe")
	})

	t.Run("creates target that does not exist", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "ares.exe")
		if err := ReplaceFile(target, []byte("fresh")); err != nil {
			t.Fatalf("ReplaceFile: %v", err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if string(got) != "fresh" {
			t.Fatalf("target content = %q, want fresh", got)
		}
		assertDirEntries(t, dir, "ares.exe")
	})

	t.Run("missing directory errors", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "missing", "ares.exe")
		if err := ReplaceFile(target, []byte("x")); err == nil {
			t.Fatal("expected error for missing target directory")
		}
	})
}

func assertDirEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if len(got) != len(want) {
		t.Fatalf("dir entries = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dir entries = %v, want %v", got, want)
		}
	}
}

func TestInstall(t *testing.T) {
	ctx := context.Background()
	const assetName = "ares-v0.0.0.22-linux-amd64"
	payload := []byte("verified-binary-bytes")
	sum := sha256.Sum256(payload)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)
	srv := newAssetServer(t, assetServerConfig{checksumsBody: checksums, assetBody: payload})
	u := updateForServer(srv, assetName)

	var got []byte
	err := Install(ctx, u, srv.Client(), func(newBytes []byte) error {
		got = append([]byte(nil), newBytes...)
		return nil
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("replace hook got %q, want %q", got, payload)
	}

	hookErr := errors.New("replace failed")
	err = Install(ctx, u, srv.Client(), func([]byte) error { return hookErr })
	if !errors.Is(err, hookErr) {
		t.Fatalf("Install error = %v, want hook error", err)
	}

	bad := *u
	bad.AssetName = "missing-asset"
	called := false
	err = Install(ctx, &bad, srv.Client(), func([]byte) error {
		called = true
		return nil
	})
	if err == nil {
		t.Fatal("expected error for missing checksum entry")
	}
	if called {
		t.Fatal("replace hook called despite download/verify failure")
	}
}

func TestCheckStartupCache(t *testing.T) {
	ctx := context.Background()
	const latestTag = "v0.0.0.22"
	const repo = "o/r"
	winAsset := AssetName(latestTag, "windows", "amd64")
	optsFor := func(dir string) Options {
		return Options{SettingsDir: dir, CurrentVersion: "v0.0.0.21", Repo: repo, GOOS: "windows", GOARCH: "amd64"}
	}
	newFixture := func() (*httptest.Server, *atomic.Int64) {
		return newReleaseServer(t, &releaseFixture{tag: latestTag, assets: []string{winAsset, "checksums.txt"}})
	}

	t.Run("fresh cache avoids network and returns same update", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u1, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u1 == nil {
			t.Fatalf("first CheckStartup = (%v, %v), want update", u1, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits after first = %d, want 1", hits.Load())
		}
		u2, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u2 == nil {
			t.Fatalf("second CheckStartup = (%v, %v), want update", u2, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits after second = %d, want 1 (cache must be used)", hits.Load())
		}
		if *u1 != *u2 {
			t.Fatalf("cached update %+v differs from original %+v", *u2, *u1)
		}
	})

	t.Run("MarkSkipped suppresses cached update without network", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u == nil {
			t.Fatalf("first CheckStartup = (%v, %v), want update", u, err)
		}
		if err := MarkSkipped(dir, repo, latestTag); err != nil {
			t.Fatalf("MarkSkipped: %v", err)
		}
		c := loadCache(dir)
		if c == nil || c.SkippedTag != latestTag || c.LatestTag != latestTag || c.AssetURL != u.AssetURL {
			t.Fatalf("cache after MarkSkipped = %+v", c)
		}
		u2, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u2 != nil {
			t.Fatalf("after skip: got (%v, %v), want nil, nil", u2, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1 (skipped cache must not hit network)", hits.Load())
		}
	})

	t.Run("MarkSkipped creates cache when absent", func(t *testing.T) {
		dir := t.TempDir()
		if err := MarkSkipped(dir, repo, latestTag); err != nil {
			t.Fatalf("MarkSkipped: %v", err)
		}
		c := loadCache(dir)
		if c == nil || c.Repo != repo || c.SkippedTag != latestTag || !c.CheckedAt.IsZero() || c.LatestTag != "" {
			t.Fatalf("cache = %+v", c)
		}
	})

	t.Run("stale cache rechecks", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		if _, err := CheckStartup(ctx, optsFor(dir)); err != nil {
			t.Fatalf("first CheckStartup: %v", err)
		}
		c := loadCache(dir)
		if c == nil {
			t.Fatal("cache not written")
		}
		c.CheckedAt = time.Now().UTC().Add(-13 * time.Hour)
		if err := saveCache(dir, c); err != nil {
			t.Fatalf("save cache: %v", err)
		}
		u, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u == nil {
			t.Fatalf("stale CheckStartup = (%v, %v), want update", u, err)
		}
		if hits.Load() != 2 {
			t.Fatalf("hits = %d, want 2", hits.Load())
		}
		if refreshed := loadCache(dir); refreshed == nil || refreshed.CheckedAt.Before(time.Now().Add(-time.Minute)) {
			t.Fatalf("cache not refreshed: %+v", refreshed)
		}
	})

	t.Run("custom ttl", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		opts := optsFor(dir)
		opts.CacheTTL = time.Hour
		if _, err := CheckStartup(ctx, opts); err != nil {
			t.Fatalf("first CheckStartup: %v", err)
		}
		c := loadCache(dir)
		if c == nil {
			t.Fatal("cache not written")
		}
		c.CheckedAt = time.Now().UTC().Add(-2 * time.Hour)
		if err := saveCache(dir, c); err != nil {
			t.Fatalf("save cache: %v", err)
		}
		u, err := CheckStartup(ctx, opts)
		if err != nil || u == nil || hits.Load() != 2 {
			t.Fatalf("2h old cache with 1h TTL: u=%v err=%v hits=%d", u, err, hits.Load())
		}
		c = loadCache(dir)
		c.CheckedAt = time.Now().UTC().Add(-30 * time.Minute)
		if err := saveCache(dir, c); err != nil {
			t.Fatalf("save cache: %v", err)
		}
		u, err = CheckStartup(ctx, opts)
		if err != nil || u == nil || hits.Load() != 2 {
			t.Fatalf("30m old cache with 1h TTL: u=%v err=%v hits=%d", u, err, hits.Load())
		}
	})

	t.Run("cache for different repo ignored", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		seed := &cache{
			CheckedAt:    time.Now().UTC(),
			Repo:         "other/repo",
			LatestTag:    "v9.9.9.9",
			AssetName:    "other-asset",
			AssetURL:     "http://other.invalid/asset",
			ChecksumsURL: "http://other.invalid/checksums.txt",
		}
		if err := saveCache(dir, seed); err != nil {
			t.Fatalf("save cache: %v", err)
		}
		u, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u == nil {
			t.Fatalf("CheckStartup = (%v, %v), want update", u, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1", hits.Load())
		}
		if u.Latest != latestTag || u.Repo != repo {
			t.Fatalf("update = %+v, want repo %q tag %q", u, repo, latestTag)
		}
	})

	t.Run("corrupt cache treated as absent", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		if err := os.WriteFile(cachePath(dir), []byte("{not-json"), 0600); err != nil {
			t.Fatalf("write corrupt cache: %v", err)
		}
		u, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u == nil {
			t.Fatalf("CheckStartup = (%v, %v), want update", u, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1", hits.Load())
		}
		if c := loadCache(dir); c == nil || c.LatestTag != latestTag {
			t.Fatalf("cache not overwritten: %+v", c)
		}
	})

	t.Run("fresh cache with non-newer tag returns nil", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		seed := &cache{CheckedAt: time.Now().UTC(), Repo: repo, LatestTag: "v0.0.0.20"}
		if err := saveCache(dir, seed); err != nil {
			t.Fatalf("save cache: %v", err)
		}
		u, err := CheckStartup(ctx, optsFor(dir))
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
		if hits.Load() != 0 {
			t.Fatalf("hits = %d, want 0", hits.Load())
		}
	})

	t.Run("network error propagates", func(t *testing.T) {
		srv, hits := newReleaseServer(t, &releaseFixture{tag: ""})
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		dir := t.TempDir()
		u, err := CheckStartup(ctx, optsFor(dir))
		if err == nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, error", u, err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1", hits.Load())
		}
	})

	t.Run("dev current makes no request", func(t *testing.T) {
		srv, hits := newFixture()
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		opts := optsFor(t.TempDir())
		opts.CurrentVersion = "dev"
		u, err := CheckStartup(ctx, opts)
		if err != nil || u != nil {
			t.Fatalf("got (%v, %v), want nil, nil", u, err)
		}
		if hits.Load() != 0 {
			t.Fatalf("hits = %d, want 0", hits.Load())
		}
	})
}

// TestFetchLimitedRedirectValidation: fetchLimited валидирует каждый редирект
// (https или loopback http), ограничивает их число и сохраняет CheckRedirect клиента;
// URL в *url.Error маскируется (query-секреты не утекают).
func TestFetchLimitedRedirectValidation(t *testing.T) {
	t.Run("insecure redirect rejected", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.com/steal?token=redirectsecret777", http.StatusFound)
		}))
		defer srv.Close()
		_, err := fetchLimited(context.Background(), srv.Client(), srv.URL+"/bad", 1024)
		if err == nil {
			t.Fatal("редирект на внешний http должен отклоняться")
		}
		msg := err.Error()
		if !strings.Contains(msg, "https required") {
			t.Errorf("нет 'https required': %q", msg)
		}
		if strings.Contains(msg, "redirectsecret777") {
			t.Errorf("query-секрет в ошибке не замаскирован: %q", msg)
		}
	})

	t.Run("loopback redirect ok", func(t *testing.T) {
		srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "payload-ok")
		}))
		defer srvB.Close()
		srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, srvB.URL+"/final", http.StatusFound)
		}))
		defer srvA.Close()
		body, err := fetchLimited(context.Background(), srvA.Client(), srvA.URL+"/go", 1024)
		if err != nil {
			t.Fatalf("fetchLimited loopback redirect: %v", err)
		}
		if string(body) != "payload-ok" {
			t.Errorf("body = %q, want payload-ok", body)
		}
	})

	t.Run("too many redirects", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/loop", http.StatusFound)
		}))
		defer srv.Close()
		_, err := fetchLimited(context.Background(), srv.Client(), srv.URL+"/loop", 1024)
		if err == nil {
			t.Fatal("бесконечный редирект должен отклоняться")
		}
		if !strings.Contains(err.Error(), "too many redirects") {
			t.Errorf("нет 'too many redirects': %q", err.Error())
		}
	})

	t.Run("caller CheckRedirect respected", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/final" {
				_, _ = io.WriteString(w, "final")
				return
			}
			http.Redirect(w, r, srvURL(r)+"/final", http.StatusFound)
		}))
		defer srv.Close()
		client := srv.Client()
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return errors.New("caller stop")
		}
		_, err := fetchLimited(context.Background(), client, srv.URL+"/ok", 1024)
		if err == nil || !strings.Contains(err.Error(), "caller stop") {
			t.Errorf("CheckRedirect клиента не соблюдён: %v", err)
		}
	})
}

// srvURL восстанавливает http://host[:port] текущего запроса для редиректа в тесте.
func srvURL(r *http.Request) string {
	return "http://" + r.Host
}

// TestUpdateHTTPClient: копия клиента с таймаутом по умолчанию, без мутации исходного.
func TestUpdateHTTPClient(t *testing.T) {
	orig := &http.Client{}
	c := updateHTTPClient(orig, 2*time.Second)
	if c == orig {
		t.Error("клиент должен быть копией, а не тем же указателем")
	}
	if c.Timeout != 2*time.Second {
		t.Errorf("c.Timeout = %v, want 2s", c.Timeout)
	}
	if orig.Timeout != 0 {
		t.Errorf("orig.Timeout изменён на %v", orig.Timeout)
	}
	c2 := updateHTTPClient(&http.Client{Timeout: 7 * time.Second}, 2*time.Second)
	if c2.Timeout != 7*time.Second {
		t.Errorf("c2.Timeout = %v, want 7s", c2.Timeout)
	}
	c3 := updateHTTPClient(nil, 3*time.Second)
	if c3 == nil {
		t.Fatal("updateHTTPClient(nil) вернул nil")
	}
	if c3.Timeout != 3*time.Second {
		t.Errorf("c3.Timeout = %v, want 3s", c3.Timeout)
	}
	if http.DefaultClient.Timeout != 0 {
		t.Errorf("http.DefaultClient.Timeout изменён на %v", http.DefaultClient.Timeout)
	}
}

// TestLatestReleaseRedirectValidation: LatestRelease отклоняет редирект на
// небезопасный URL и маскирует query-секрет в тексте ошибки.
func TestLatestReleaseRedirectValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/x?token=apisecret123", http.StatusFound)
	}))
	defer srv.Close()
	_, err := LatestRelease(context.Background(), srv.Client(), srv.URL, "o/r")
	if err == nil {
		t.Fatal("редирект на внешний http должен отклоняться")
	}
	msg := err.Error()
	if !strings.Contains(msg, "https required") {
		t.Errorf("нет 'https required': %q", msg)
	}
	if strings.Contains(msg, "apisecret123") {
		t.Errorf("query-секрет в ошибке не замаскирован: %q", msg)
	}
}
