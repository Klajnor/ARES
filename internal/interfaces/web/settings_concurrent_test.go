package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/tools"
)

// TestSettingsEnvConcurrentReadsWrites — стресс на гонку чтения карты rt.Env в
// settingsResponse (GET /api/settings) с записью в неё из PersistSettings (POST /api/settings):
// несколько горутин с реальными параллельными HTTP-соединениями одновременно читают
// /api/settings, /api/knowledge, /api/sessions и пишут настройки (model/reasoning_effort)
// и новые сессии. Не t.Parallel(): POST меняет process env (ARES_MODEL и др.).
// TestSettingsGetConcurrentWithSelfConfigApply — регрессия на гонку web-снимка с
// self_config apply ВНУТРИ хода (не берущим web.settingsMu): инструмент self_config из
// Runtime применяет настройки (PersistSettings), пока параллельные HTTP-клиенты читают
// GET /api/settings и /api/knowledge. Офлайн-проба модели идёт на локальный httptest.
// Не t.Parallel(): self_config/PersistSettings меняют process env.
func TestSettingsGetConcurrentWithSelfConfigApply(t *testing.T) {
	for _, k := range []string{
		"ARES_BASE_URL", "ARES_PROVIDER", "ARES_MODEL", "ARES_REASONING_EFFORT",
		"AI_API_KEY", "ARES_API_KEY", "ARES_AGENTS_FILE", "ARES_ROLES_FILE",
	} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("Unsetenv(%s): %v", k, err)
		}
	}
	var probeCalls atomic.Int32
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer probe.Close()

	env := newTestEnvWithVars(t, "en", defaultScripts(), map[string]string{
		"ARES_BASE_URL": probe.URL,
		"ARES_MODEL":    "m-default",
		"AI_API_KEY":    "sk-web-selfconfig",
	})
	rt := env.rt
	var selfCfg tools.Tool
	for _, tl := range rt.Tools {
		if tl.Name == "self_config" {
			selfCfg = tl
			break
		}
	}
	if selfCfg.Name == "" {
		t.Fatal("self_config tool not found in Runtime.Tools")
	}
	srv := httptest.NewServer(NewServer(rt).Handler())
	defer srv.Close()
	client := &http.Client{Timeout: 15 * time.Second}

	const (
		readers    = 5
		readerIter = 20
		writers    = 2
		writerIter = 4
	)
	var okCount atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, readers*readerIter+writers*writerIter)

	get := func(path string) (int, []byte, error) {
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		return resp.StatusCode, raw, err
	}

	var ready sync.WaitGroup
	ready.Add(1)
	for r := 0; r < readers; r++ {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			ready.Wait()
			for it := 0; it < readerIter; it++ {
				code, raw, err := get("/api/settings")
				if err != nil {
					errs <- fmt.Errorf("reader %d GET settings: %v", r, err)
					continue
				}
				if code != http.StatusOK {
					errs <- fmt.Errorf("reader %d GET settings = %d: %s", r, code, raw)
					continue
				}
				var body map[string]any
				if err := json.Unmarshal(raw, &body); err != nil {
					errs <- fmt.Errorf("reader %d GET settings: невалидный JSON: %v", r, err)
					continue
				}
				if _, ok := body["providers"]; !ok {
					errs <- fmt.Errorf("reader %d GET settings: нет providers", r)
				}
				if it%3 == 0 {
					code, raw, err = get("/api/knowledge")
					if err != nil || code != http.StatusOK {
						errs <- fmt.Errorf("reader %d GET knowledge = %d err=%v %s", r, code, err, raw)
					}
				}
			}
		}(r)
	}
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			ready.Wait()
			for it := 0; it < writerIter; it++ {
				val := "high"
				if (w+it)%2 == 1 {
					val = "low"
				}
				out, err := selfCfg.Execute(context.Background(), map[string]any{
					"action":   "apply",
					"settings": map[string]any{"ARES_REASONING_EFFORT": val},
				}, tools.ToolContext{Role: "orchestrator_smart"})
				if err != nil {
					errs <- fmt.Errorf("self_config apply (writer %d it %d): %w", w, it, err)
					continue
				}
				var res map[string]any
				if err := json.Unmarshal([]byte(out), &res); err != nil {
					errs <- fmt.Errorf("self_config apply: невалидный JSON: %v", err)
					continue
				}
				if ok, _ := res["ok"].(bool); !ok {
					errs <- fmt.Errorf("self_config apply ok=false: %s", out)
					continue
				}
				okCount.Add(1)
			}
		}(w)
	}
	ready.Done()
	wg.Wait()
	close(errs)
	shown := 0
	for err := range errs {
		if shown < 10 {
			t.Error(err)
		}
		shown++
	}
	if shown > 10 {
		t.Errorf("... и ещё %d ошибок", shown-10)
	}
	if okCount.Load() == 0 {
		t.Fatal("self_config apply ни разу не прошёл ok:true — мутация Runtime не проверена")
	}
	if probeCalls.Load() == 0 {
		t.Fatal("self_config apply не сделал офлайн-пробу модели (probeCalls == 0)")
	}
	final := rt.SnapshotSettings()
	if final.Config.ReasoningEffort != "high" && final.Config.ReasoningEffort != "low" {
		t.Errorf("итоговый ReasoningEffort = %q, want high/low", final.Config.ReasoningEffort)
	}
}

func TestSettingsEnvConcurrentReadsWrites(t *testing.T) {
	_, srv := newSettingsServer(t)
	client := &http.Client{Timeout: 15 * time.Second}

	const workers = 8
	const iters = 25
	req := func(method, path, body string) (int, []byte, error) {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		r, err := http.NewRequest(method, srv.URL+path, reader)
		if err != nil {
			return 0, nil, err
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(r)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return resp.StatusCode, nil, err
		}
		return resp.StatusCode, raw, nil
	}

	postBodies := []string{
		`{"reasoning_effort":"high"}`,
		`{"reasoning_effort":"low"}`,
		`{"model":"concurrent-model-1"}`,
		`{"model":"concurrent-model-2"}`,
	}

	var wg sync.WaitGroup
	errs := make(chan error, workers*iters*2)
	report := func(format string, args ...any) {
		errs <- fmt.Errorf(format, args...)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for it := 0; it < iters; it++ {
				switch w {
				case 0, 1, 2, 3:
					// Читатели настроек: settingsResponse читает снимок Env, пока POST пишет r.Env.
					code, raw, err := req(http.MethodGet, "/api/settings", "")
					if err != nil {
						report("worker %d GET settings: %v", w, err)
						continue
					}
					if code != http.StatusOK {
						report("worker %d GET settings = %d, want 200: %s", w, code, raw)
						continue
					}
					var body map[string]any
					if err := json.Unmarshal(raw, &body); err != nil {
						report("worker %d GET settings: невалидный JSON: %v", w, err)
						continue
					}
					if _, ok := body["providers"]; !ok {
						report("worker %d GET settings: нет поля providers", w)
					}
					if it%2 == 0 {
						code, raw, err = req(http.MethodGet, "/api/knowledge", "")
						if err != nil {
							report("worker %d GET knowledge: %v", w, err)
							continue
						}
						if code != http.StatusOK {
							report("worker %d GET knowledge = %d: %s", w, code, raw)
						}
					}
				case 4:
					// Сессии: list читает Storage, create использует snap.primary из снимка.
					code, raw, err := req(http.MethodGet, "/api/sessions", "")
					if err != nil {
						report("worker %d GET sessions: %v", w, err)
						continue
					}
					if code != http.StatusOK {
						report("worker %d GET sessions = %d: %s", w, code, raw)
						continue
					}
					code, raw, err = req(http.MethodPost, "/api/sessions", `{"title":"concurrent"}`)
					if err != nil {
						report("worker %d POST sessions: %v", w, err)
						continue
					}
					if code != http.StatusCreated {
						report("worker %d POST sessions = %d, want 201: %s", w, code, raw)
					}
				case 5:
					code, raw, err := req(http.MethodGet, "/api/settings", "")
					if err != nil || code != http.StatusOK {
						report("worker %d GET settings: code=%d err=%v raw=%s", w, code, err, raw)
						continue
					}
					var body map[string]any
					if err := json.Unmarshal(raw, &body); err != nil {
						report("worker %d GET settings: невалидный JSON: %v", w, err)
					}
				default:
					// Писатели настроек: PersistSettings мутирует r.Env/Config/Roles/Primary.
					body := postBodies[(w+it)%len(postBodies)]
					code, raw, err := req(http.MethodPost, "/api/settings", body)
					if err != nil {
						report("worker %d POST settings: %v", w, err)
						continue
					}
					if code != http.StatusOK {
						report("worker %d POST settings %s = %d, want 200: %s", w, body, code, raw)
						continue
					}
					var parsed map[string]any
					if err := json.Unmarshal(raw, &parsed); err != nil {
						report("worker %d POST settings: невалидный JSON ответа: %v", w, err)
					}
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	shown := 0
	for err := range errs {
		if shown < 10 {
			t.Error(err)
		}
		shown++
	}
	if shown > 10 {
		t.Errorf("... и ещё %d ошибок", shown-10)
	}
}
