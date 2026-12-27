package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ares/internal/llm"
)

const agentTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestRunAgentImagesPropagated(t *testing.T) {
	t.Parallel()
	log := &[]recordedCall{}
	fake := &fakeLLM{role: RoleWorker, scripts: []fakeStep{{Text: "вижу"}}, index: new(int), log: log}
	img := llm.Image{MediaType: "image/png", Data: agentTestPNG}
	var onMessage []llm.Message
	res, err := RunAgent(context.Background(), RunAgentOptions{
		Role:         RoleWorker,
		LLM:          fake,
		SystemPrompt: "sys",
		MaxSteps:     3,
		Images:       []llm.Image{img},
		OnMessage:    func(m llm.Message) error { onMessage = append(onMessage, m); return nil },
	}, "что на картинке?")
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len(*log) == 0 || len((*log)[0].Messages) < 2 {
		t.Fatalf("no llm call recorded: %+v", *log)
	}
	userMsg := (*log)[0].Messages[1]
	if userMsg.Role != "user" || userMsg.Content != "что на картинке?" {
		t.Fatalf("user message = %+v", userMsg)
	}
	if len(userMsg.Images) != 1 || userMsg.Images[0] != img {
		t.Fatalf("llm user message images = %+v", userMsg.Images)
	}
	if len(onMessage) == 0 || onMessage[0].Role != "user" || len(onMessage[0].Images) != 1 || onMessage[0].Images[0] != img {
		t.Fatalf("OnMessage = %+v", onMessage)
	}
	if len(res.Messages) == 0 || len(res.Messages[0].Images) != 1 || res.Messages[0].Images[0] != img {
		t.Fatalf("result messages = %+v", res.Messages)
	}
	// assistant-сообщение картинок не несёт
	if len(onMessage) < 2 || len(onMessage[1].Images) != 0 {
		t.Fatalf("assistant message must not carry images: %+v", onMessage)
	}
}

func TestRunAgentNoImagesKeepsMessageEmpty(t *testing.T) {
	t.Parallel()
	log := &[]recordedCall{}
	fake := &fakeLLM{role: RoleWorker, scripts: []fakeStep{{Text: "ok"}}, index: new(int), log: log}
	if _, err := RunAgent(context.Background(), RunAgentOptions{
		Role: RoleWorker, LLM: fake, SystemPrompt: "sys", MaxSteps: 3,
	}, "hi"); err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if len((*log)[0].Messages[1].Images) != 0 {
		t.Fatalf("images must stay empty: %+v", (*log)[0].Messages[1].Images)
	}
}

// captureUserContent запускает OpenAI-совместимый сервер и возвращает content первого user-сообщения запроса.
func captureUserContent(t *testing.T) (*httptest.Server, *string) {
	t.Helper()
	got := new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "user" {
				*got = string(m.Content)
				break
			}
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func TestRunImagesPropagatedAndPersisted(t *testing.T) {
	t.Parallel()
	srv, gotContent := captureUserContent(t)
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	img := llm.Image{MediaType: "image/png", Data: agentTestPNG}
	out, err := sys.Run(context.Background(), RoleOrchestrator, "опиши", RunOptions{Images: []llm.Image{img}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, want := range []string{`"type":"text"`, `"text":"опиши"`, `"type":"image_url"`, `"url":"data:image/png;base64,` + agentTestPNG + `"`} {
		if !strings.Contains(*gotContent, want) {
			t.Errorf("request user content missing %q: %s", want, *gotContent)
		}
	}
	msgs, err := store.GetMessages(out.SessionID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs) < 2 || msgs[0].Role != "user" || msgs[0].Content != "опиши" {
		t.Fatalf("messages = %+v", msgs)
	}
	if len(msgs[0].Images) != 1 || msgs[0].Images[0] != img {
		t.Fatalf("persisted images = %+v", msgs[0].Images)
	}
}

func TestRunEphemeralImagesPropagated(t *testing.T) {
	t.Parallel()
	srv, gotContent := captureUserContent(t)
	sys, store := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	img := llm.Image{MediaType: "image/png", Data: agentTestPNG}
	out, err := sys.Run(context.Background(), RoleOrchestrator, "эфемерно", RunOptions{Ephemeral: true, Images: []llm.Image{img}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(*gotContent, `"url":"data:image/png;base64,`+agentTestPNG+`"`) {
		t.Errorf("ephemeral request missing image: %s", *gotContent)
	}
	if out.SessionID != "" {
		t.Errorf("ephemeral session id = %q", out.SessionID)
	}
	sessions, err := store.ListSessions()
	if err != nil || len(sessions) != 0 {
		t.Errorf("ephemeral wrote sessions: %+v, %v", sessions, err)
	}
}

func TestRunNoImagesOpenAIPayloadContentString(t *testing.T) {
	t.Parallel()
	srv, gotContent := captureUserContent(t)
	sys, _ := newHTTPAgentSystem(t, t.TempDir(), map[string]string{
		"ARES_PROVIDER": "openai",
		"ARES_MODEL":    "test-model",
		"ARES_BASE_URL": srv.URL,
	})
	if _, err := sys.Run(context.Background(), RoleOrchestrator, "просто текст", RunOptions{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if *gotContent != `"просто текст"` {
		t.Errorf("no-image user content = %s, want plain string", *gotContent)
	}
}
