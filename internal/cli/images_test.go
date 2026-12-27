package cli

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/i18n"
)

const cliTestPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func writeCLITestPNG(t *testing.T, path string) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(cliTestPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

type capturedCLILLM struct {
	mu     sync.Mutex
	bodies []string
	answer string
}

func (c *capturedCLILLM) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

func (c *capturedCLILLM) body(i int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i < 0 || i >= len(c.bodies) {
		return ""
	}
	return c.bodies[i]
}

func startCapturedCLILLM(t *testing.T, answer string) *capturedCLILLM {
	t.Helper()
	c := &capturedCLILLM{answer: answer}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.bodies = append(c.bodies, string(raw))
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"role": "assistant", "content": answer},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
		})
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0") // изоляция от GET <base>/models
	return c
}

// TestRunImageFlagSendsImageURL: --image <path> и --image=<path> (и с --no-session)
// отправляют user content с image_url data URL; PNG читается с диска.
func TestRunImageFlagSendsImageURL(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	for _, form := range []string{"space", "equals", "no-session"} {
		t.Run(form, func(t *testing.T) {
			setupAutomationTest(t)
			cap := startCapturedCLILLM(t, "saw image")
			imgPath := filepath.Join(t.TempDir(), "tiny.png")
			writeCLITestPNG(t, imgPath)

			var args []string
			switch form {
			case "space":
				args = []string{"run", "--image", imgPath, "look at this"}
			case "equals":
				args = []string{"run", "--image=" + imgPath, "look at this"}
			case "no-session":
				args = []string{"run", "--no-session", "--image", imgPath, "look at this"}
			}
			var code int
			out := captureStdout(t, func() { code = Run(args) })
			if code != 0 {
				t.Fatalf("run %s exit = %d\n%s", form, code, out)
			}
			if cap.count() != 1 {
				t.Fatalf("LLM requests = %d, want 1", cap.count())
			}
			body := cap.body(0)
			for _, want := range []string{
				`"type":"image_url"`,
				`"url":"data:image/png;base64,` + cliTestPNGBase64 + `"`,
				`"text":"look at this"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("request body missing %q: %s", want, body)
				}
			}
			if !strings.Contains(out, "saw image") {
				t.Errorf("stdout missing answer: %q", out)
			}
		})
	}
}

// TestRunImageFlagErrors: отсутствующий/неподдерживаемый файл, 5 изображений
// и пустое значение --image дают локализованную ошибку; ход не запускается.
func TestRunImageFlagErrors(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	setupAutomationTest(t)
	cap := startCapturedCLILLM(t, "never")
	imgPath := filepath.Join(t.TempDir(), "tiny.png")
	writeCLITestPNG(t, imgPath)
	txtPath := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(txtPath, []byte("just text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing.png")

	runWithErr := func(args []string) (int, string) {
		t.Helper()
		code := 0
		stderr := captureStderr(t, func() {
			_ = captureStdout(t, func() { code = Run(args) })
		})
		return code, stderr
	}

	code, stderr := runWithErr([]string{"run", "--image", missing, "task"})
	if code == 0 {
		t.Fatal("missing image: expected non-zero exit")
	}
	if !strings.Contains(stderr, "Error:") {
		t.Errorf("stderr missing error prefix: %q", stderr)
	}
	if !strings.Contains(stderr, "cannot attach image") || !strings.Contains(stderr, missing) {
		t.Errorf("missing image stderr = %q", stderr)
	}

	code, stderr = runWithErr([]string{"run", "--image", txtPath, "task"})
	if code == 0 {
		t.Fatal("non-image file: expected non-zero exit")
	}
	if !strings.Contains(stderr, "cannot attach image") || !strings.Contains(stderr, txtPath) {
		t.Errorf("non-image stderr = %q", stderr)
	}

	five := []string{"run", "task"}
	for i := 0; i < 5; i++ {
		five = append(five, "--image", imgPath)
	}
	code, stderr = runWithErr(five)
	if code == 0 {
		t.Fatal("5 images: expected non-zero exit")
	}
	if want := i18n.T("en", "cli.error.imageTooMany", 4); !strings.Contains(stderr, want) {
		t.Errorf("5 images stderr = %q, want %q", stderr, want)
	}

	for _, args := range [][]string{{"run", "--image", "", "task"}, {"run", "--image=", "task"}} {
		code, stderr = runWithErr(args)
		if code == 0 {
			t.Errorf("%v: expected non-zero exit", args)
		}
		if !strings.Contains(stderr, "--image") {
			t.Errorf("%v: stderr = %q, want --image", args, stderr)
		}
	}
	if cap.count() != 0 {
		t.Errorf("RUN started for failed image loads: %d LLM requests", cap.count())
	}

	// RU-локализация ошибки загрузки.
	t.Setenv("ARES_LANG", "ru")
	code, stderr = runWithErr([]string{"run", "--image", missing, "задача"})
	if code == 0 {
		t.Fatal("RU missing image: expected non-zero exit")
	}
	if want := "не удалось прикрепить изображение"; !strings.Contains(stderr, want) {
		t.Errorf("RU stderr = %q, want %q", stderr, want)
	}
}
