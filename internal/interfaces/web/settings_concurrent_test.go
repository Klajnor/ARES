package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestSettingsEnvConcurrentReadsWrites — стресс на гонку чтения карты rt.Env в
// settingsResponse (GET /api/settings) с записью в неё из PersistSettings (POST /api/settings):
// несколько горутин с реальными параллельными HTTP-соединениями одновременно читают
// /api/settings, /api/knowledge, /api/sessions и пишут настройки (model/reasoning_effort)
// и новые сессии. Не t.Parallel(): POST меняет process env (ARES_MODEL и др.).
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
