package tui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/buildinfo"
	"ares/internal/storage"
	"ares/internal/updater"
)

type tuiUpdateHits struct {
	api, checksums, asset atomic.Int32
}

func newTUIUpdateServer(t *testing.T, tag string, binary []byte, badChecksum bool) (*httptest.Server, *tuiUpdateHits) {
	t.Helper()
	asset := updater.AssetName(tag, runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(binary)
	hexSum := hex.EncodeToString(sum[:])
	if badChecksum {
		hexSum = strings.Repeat("0", 64)
	}
	hits := &tuiUpdateHits{}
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

func setTUIUpdateBuild(t *testing.T, version, repo string) {
	t.Helper()
	oldVersion, oldRepo := buildinfo.Version, buildinfo.Repository
	t.Cleanup(func() { buildinfo.Version, buildinfo.Repository = oldVersion, oldRepo })
	buildinfo.Version = version
	buildinfo.Repository = repo
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_UPDATE_CHECK", "")
}

func startFullscreenUpdate(t *testing.T, root, ws string, env map[string]string, replace func([]byte) error) (*memTerminal, *io.PipeWriter, chan int, *bytes.Buffer) {
	t.Helper()
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full",
			UpdateReplace: replace,
		})
	}()
	return tr, pw, codeCh, errOut
}

func TestFullscreenUpdateDeclineAndCache(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = ""
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, hits := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary-v99"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	replaceCalled := false
	replace := func([]byte) error {
		replaceCalled = true
		return nil
	}
	tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, replace)
	waitOutput(t, tr, "Update available", 3*time.Second)
	waitOutput(t, tr, "v0.0.0.99", 3*time.Second)
	waitOutput(t, tr, "v0.0.0.1", 3*time.Second)
	feed(t, pw, "n")
	waitOutput(t, tr, "update skipped", 3*time.Second)
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
	if replaceCalled {
		t.Error("replace не должен вызываться при отказе")
	}
	if hits.api.Load() != 1 || hits.checksums.Load() != 0 || hits.asset.Load() != 0 {
		t.Errorf("запросы: api=%d checksums=%d asset=%d", hits.api.Load(), hits.checksums.Load(), hits.asset.Load())
	}
	raw, err := os.ReadFile(filepath.Join(env["ARES_HOME"], "update-check.json"))
	if err != nil {
		t.Fatalf("кэш обновлений не записан: %v", err)
	}
	var cacheFile map[string]any
	if err := json.Unmarshal(raw, &cacheFile); err != nil {
		t.Fatalf("кэш JSON: %v", err)
	}
	if cacheFile["skipped_tag"] != "v0.0.0.99" {
		t.Errorf("skipped_tag = %v, want v0.0.0.99", cacheFile["skipped_tag"])
	}

	// Второй старт с тем же settings dir: диалога нет и новых сетевых запросов нет.
	tr2, pw2, codeCh2, errOut2 := startFullscreenUpdate(t, root, ws, env, replace)
	waitOutput(t, tr2, "ARES v0.0.0.1", 3*time.Second)
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(tr2.out.String(), "Update available") {
		t.Error("повторный старт не должен показывать диалог обновления")
	}
	if hits.api.Load() != 1 {
		t.Errorf("повторный старт сделал запрос: api=%d", hits.api.Load())
	}
	_ = pw2.Close()
	waitExit(t, codeCh2, errOut2)
}

func TestFullscreenUpdateAcceptInstalls(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = ""
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	binary := []byte("new-binary-bytes")
	srv, hits := newTUIUpdateServer(t, "v0.0.0.99", binary, false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	var got []byte
	replace := func(b []byte) error {
		got = append([]byte(nil), b...)
		return nil
	}
	tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, replace)
	waitOutput(t, tr, "Update available", 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "ARES updated to v0.0.0.99", 5*time.Second)
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
	if string(got) != string(binary) {
		t.Errorf("replace получил %q, want %q", got, binary)
	}
	if hits.checksums.Load() != 1 || hits.asset.Load() != 1 {
		t.Errorf("запросы: checksums=%d asset=%d, want 1/1", hits.checksums.Load(), hits.asset.Load())
	}
}

func TestFullscreenUpdateBadChecksum(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = ""
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, _ := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), true)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	replaceCalled := false
	replace := func([]byte) error {
		replaceCalled = true
		return nil
	}
	tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, replace)
	waitOutput(t, tr, "Update available", 3*time.Second)
	feed(t, pw, "y")
	waitOutput(t, tr, "update failed", 5*time.Second)
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
	if replaceCalled {
		t.Error("replace не должен вызываться при битой контрольной сумме")
	}
}

func TestFullscreenUpdateDisabledNoRequests(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = "off"
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, hits := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, nil)
	waitOutput(t, tr, "ARES v0.0.0.1", 3*time.Second)
	time.Sleep(150 * time.Millisecond)
	if strings.Contains(tr.out.String(), "Update available") {
		t.Error("при ARES_UPDATE_CHECK=off диалог не должен появляться")
	}
	if hits.api.Load() != 0 {
		t.Errorf("при ARES_UPDATE_CHECK=off запросы к API: %d", hits.api.Load())
	}
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
}

func TestFullscreenUpdateDevVersionNoRequests(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = ""
	setTUIUpdateBuild(t, "dev", "o/r")
	srv, hits := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, nil)
	waitOutput(t, tr, "ARES dev", 3*time.Second)
	time.Sleep(150 * time.Millisecond)
	if strings.Contains(tr.out.String(), "Update available") {
		t.Error("dev-версия не должна показывать диалог обновления")
	}
	if hits.api.Load() != 0 {
		t.Errorf("dev-версия сделала запросы к API: %d", hits.api.Load())
	}
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
}

func TestFullscreenUpdateStartAndFinishTurn(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	binary := []byte("unit-binary")
	srv, _ := newTUIUpdateServer(t, "v0.0.0.99", binary, false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)
	var got []byte
	a.updateReplace = func(b []byte) error {
		got = append([]byte(nil), b...)
		return nil
	}
	asset := updater.AssetName("v0.0.0.99", runtime.GOOS, runtime.GOARCH)
	u := &updater.Update{
		Current: "v0.0.0.1", Latest: "v0.0.0.99", Repo: "o/r",
		AssetName: asset, AssetURL: srv.URL + "/assets/" + asset,
		ChecksumsURL: srv.URL + "/assets/checksums.txt",
	}
	a.startUpdate(u)
	if !a.running {
		t.Fatal("running должен быть true во время обновления")
	}
	if a.status != a.tr("tui.update.downloading") {
		t.Errorf("status = %q", a.status)
	}
	res := awaitTurnDone(t, a)
	if res.update == nil {
		t.Fatal("turnResult без update")
	}
	a.finishTurn(res)
	if a.running {
		t.Error("running должен сброситься после finishTurn")
	}
	if string(got) != string(binary) {
		t.Errorf("replace получил %q, want %q", got, binary)
	}
	wantDone := "ARES updated to v0.0.0.99. Restart ARES."
	if a.status != wantDone {
		t.Errorf("status = %q, want %q", a.status, wantDone)
	}
	found := false
	for _, b := range a.blocks {
		if b.text == wantDone {
			found = true
		}
	}
	if !found {
		t.Errorf("в транскрипте нет блока %q: %+v", wantDone, a.blocks)
	}
}

func TestLineUpdateNoticeDoesNotConsumeInput(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = ""
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, hits := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	llmFake := &fakeLLM{reply: "pong from assistant"}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hello world\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"v0.0.0.99", "v0.0.0.1", "ares update"} {
		if !strings.Contains(text, want) {
			t.Errorf("вывод line-TUI не содержит %q:\n%s", want, text)
		}
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1 (первая введённая строка не должна быть съедена)", llmFake.calls)
	}
	if hits.api.Load() != 1 {
		t.Errorf("api запросов = %d, want 1", hits.api.Load())
	}
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	if len(msgs) != 2 || msgs[0].Content != "hello world" {
		t.Errorf("messages = %+v", msgs)
	}
}

func TestLineUpdateDisabledNoNotice(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = "off"
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, hits := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	llmFake := &fakeLLM{reply: "pong"}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hi\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "ares update") || strings.Contains(out.String(), "v0.0.0.99") {
		t.Errorf("при ARES_UPDATE_CHECK=off уведомления быть не должно:\n%s", out.String())
	}
	if hits.api.Load() != 0 {
		t.Errorf("при ARES_UPDATE_CHECK=off запросы к API: %d", hits.api.Load())
	}
}

func startFullscreenUpdateResume(t *testing.T, root, ws string, env map[string]string, replace func([]byte) error) (*memTerminal, *io.PipeWriter, chan int, *bytes.Buffer) {
	t.Helper()
	pr, pw := io.Pipe()
	tr := &memTerminal{in: pr, w: 100, h: 30}
	codeCh := make(chan int, 1)
	errOut := &bytes.Buffer{}
	go func() {
		codeCh <- Run(Options{
			RootDir: root, Workspace: ws, Out: io.Discard, Err: errOut, Env: env,
			LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return &fakeLLM{reply: "x"} },
			Terminal:   tr, Theme: "mono", TUI: "full", Resume: true,
			UpdateReplace: replace,
		})
	}()
	return tr, pw, codeCh, errOut
}

func TestFullscreenUpdateAfterResumeDialog(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	store := storage.New(dataDir)
	if _, err := store.CreateSession("picked-later", "orchestrator_smart", ""); err != nil {
		t.Fatal(err)
	}
	env["ARES_UPDATE_CHECK"] = ""
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, _ := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	tr, pw, codeCh, errOut := startFullscreenUpdateResume(t, root, ws, env, nil)
	waitOutput(t, tr, "╭─ Sessions", 3*time.Second)
	if strings.Contains(tr.out.String(), "Update available") {
		t.Fatal("сначала должен открываться пикер --resume, а не диалог обновления")
	}
	feedEsc(t, pw)
	waitOutput(t, tr, "Update available", 3*time.Second)
	waitOutput(t, tr, "v0.0.0.99", 3*time.Second)
	feed(t, pw, "n")
	waitOutput(t, tr, "update skipped", 3*time.Second)
	_ = pw.Close()
	waitExit(t, codeCh, errOut)
	raw, err := os.ReadFile(filepath.Join(env["ARES_HOME"], "update-check.json"))
	if err != nil {
		t.Fatalf("кэш обновлений не записан: %v", err)
	}
	var cacheFile map[string]any
	if err := json.Unmarshal(raw, &cacheFile); err != nil {
		t.Fatalf("кэш JSON: %v", err)
	}
	if cacheFile["skipped_tag"] != "v0.0.0.99" {
		t.Errorf("skipped_tag = %v, want v0.0.0.99", cacheFile["skipped_tag"])
	}
}

func TestFullscreenUpdateCancelShowsCanceled(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	asset := updater.AssetName("v0.0.0.99", runtime.GOOS, runtime.GOARCH)
	assetStarted := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/assets/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  " + asset + "\n"))
	})
	mux.HandleFunc("/assets/"+asset, func(w http.ResponseWriter, r *http.Request) {
		select {
		case assetStarted <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u := &updater.Update{
		Current: "v0.0.0.1", Latest: "v0.0.0.99", Repo: "o/r",
		AssetName: asset, AssetURL: srv.URL + "/assets/" + asset,
		ChecksumsURL: srv.URL + "/assets/checksums.txt",
	}
	a.startUpdate(u)
	select {
	case <-assetStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("загрузка ассета не началась")
	}
	a.cancelTurn()
	res := awaitTurnDone(t, a)
	if res.update == nil {
		t.Fatal("turnResult без update")
	}
	a.finishTurn(res)
	wantCanceled := a.tr("tui.status.turnCancelled")
	found := false
	for _, b := range a.blocks {
		if b.kind == blockError {
			t.Errorf("при отмене не должно быть error-блока: %+v", b)
		}
		if b.kind == blockPlain && b.text == wantCanceled {
			found = true
		}
	}
	if !found {
		t.Errorf("нет plain-блока отмены %q: %+v", wantCanceled, a.blocks)
	}
}

func TestLineUpdateNoticeBeforeResumeList(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	env["ARES_UPDATE_CHECK"] = ""
	store := storage.New(dataDir)
	if _, err := store.CreateSession("resume-order-session", "orchestrator_smart", ""); err != nil {
		t.Fatal(err)
	}
	setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
	srv, _ := newTUIUpdateServer(t, "v0.0.0.99", []byte("binary"), false)
	t.Setenv("ARES_UPDATE_API_URL", srv.URL)

	llmFake := &fakeLLM{reply: "pong"}
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader("hello world\n/quit\n"), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
		Resume:     true,
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	noticeIdx := strings.Index(text, "v0.0.0.99")
	if noticeIdx < 0 || !strings.Contains(text, "ares update") {
		t.Fatalf("нет уведомления об обновлении:\n%s", text)
	}
	listIdx := strings.Index(text, "resume-order-session")
	if listIdx < 0 {
		t.Fatalf("нет списка --resume:\n%s", text)
	}
	if noticeIdx > listIdx {
		t.Errorf("уведомление об обновлении должно быть до списка --resume:\n%s", text)
	}
	if llmFake.calls != 1 {
		t.Errorf("LLM вызовов = %d, want 1 (ввод не должен теряться)", llmFake.calls)
	}
}

// startBlockedUpdateServer — сервер обновлений, который отвечает на запрос
// релиза только после close(release): проверка идёт в фоне и не блокирует TUI.
func startBlockedUpdateServer(t *testing.T, tag string, binary []byte) (*httptest.Server, chan struct{}, *tuiUpdateHits) {
	t.Helper()
	asset := updater.AssetName(tag, runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(binary)
	hexSum := hex.EncodeToString(sum[:])
	hits := &tuiUpdateHits{}
	release := make(chan struct{})
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		hits.api.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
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
	return srv, release, hits
}

// TestStartupUpdateCheckAsyncShowsPrompt: стартовая проверка обновлений идёт в
// фоне — TUI рисуется и принимает ввод до ответа API; после ответа сам
// появляется диалог «Update available», отказ/согласие работают как раньше.
func TestStartupUpdateCheckAsyncShowsPrompt(t *testing.T) {
	t.Setenv("ARES_LANG", "en")

	t.Run("decline", func(t *testing.T) {
		root, _, ws, env := setupTUIEnv(t, "en")
		env["ARES_UPDATE_CHECK"] = ""
		setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
		srv, release, hits := startBlockedUpdateServer(t, "v0.0.0.99", []byte("binary-v99"))
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		replaceCalled := false
		tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, func([]byte) error {
			replaceCalled = true
			return nil
		})
		// API ещё не ответил, а первый кадр и ввод уже работают.
		waitOutput(t, tr, "ARES v0.0.0.1", 5*time.Second)
		waitOutput(t, tr, "Press F1 or Alt+7", 5*time.Second)
		feed(t, pw, "/hel")
		waitOutput(t, tr, "show this help", 5*time.Second)
		if strings.Contains(tr.out.String(), "Update available") {
			t.Fatal("диалог обновления появился до ответа API")
		}
		waitUntil(t, "фоновая проверка дошла до API", 5*time.Second, func() bool { return hits.api.Load() == 1 })
		close(release)
		waitOutput(t, tr, "Update available", 5*time.Second)
		waitOutput(t, tr, "v0.0.0.99", 3*time.Second)
		feed(t, pw, "n")
		waitOutput(t, tr, "update skipped", 3*time.Second)
		_ = pw.Close()
		waitExit(t, codeCh, errOut)
		if replaceCalled {
			t.Error("replace не должен вызываться при отказе")
		}
	})

	t.Run("accept", func(t *testing.T) {
		root, _, ws, env := setupTUIEnv(t, "en")
		env["ARES_UPDATE_CHECK"] = ""
		setTUIUpdateBuild(t, "v0.0.0.1", "o/r")
		binary := []byte("async-new-binary")
		srv, release, _ := startBlockedUpdateServer(t, "v0.0.0.99", binary)
		t.Setenv("ARES_UPDATE_API_URL", srv.URL)
		var got []byte
		tr, pw, codeCh, errOut := startFullscreenUpdate(t, root, ws, env, func(b []byte) error {
			got = append([]byte(nil), b...)
			return nil
		})
		waitOutput(t, tr, "ARES v0.0.0.1", 5*time.Second)
		close(release)
		waitOutput(t, tr, "Update available", 5*time.Second)
		feed(t, pw, "y")
		waitOutput(t, tr, "ARES updated to v0.0.0.99", 5*time.Second)
		_ = pw.Close()
		waitExit(t, codeCh, errOut)
		if string(got) != string(binary) {
			t.Errorf("replace получил %q, want %q", got, binary)
		}
	})
}

func TestUpdateAcceptedAnswers(t *testing.T) {
	for _, yes := range []string{"y", "Y", "yes\n", " YES ", "д", "Да\n"} {
		if !updateAccepted(yes) {
			t.Errorf("updateAccepted(%q) = false, want true", yes)
		}
	}
	for _, no := range []string{"", "\n", "n", "no", "нет", "maybe"} {
		if updateAccepted(no) {
			t.Errorf("updateAccepted(%q) = true, want false", no)
		}
	}
}
