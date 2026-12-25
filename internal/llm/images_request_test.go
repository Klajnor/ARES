package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func imageRequestMessages() []Message {
	return []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "что на картинке?", Images: []Image{{MediaType: "image/png", Data: testPNGBase64}}},
		{Role: "user", Content: "без картинок"},
	}
}

type oaiBody struct {
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
}

func TestOpenAIRequestWithImages(t *testing.T) {
	for _, stream := range []bool{false, true} {
		var body oaiBody
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
		}))
		client := NewClient("", srv.URL, "m")
		client.HTTPClient = srv.Client()

		var err error
		if stream {
			_, err = client.ChatStream(context.Background(), imageRequestMessages(), ChatOptions{}, nil)
		} else {
			_, err = client.Chat(context.Background(), imageRequestMessages(), ChatOptions{})
		}
		srv.Close()
		if err != nil {
			t.Fatalf("stream=%v: %v", stream, err)
		}
		if len(body.Messages) != 3 {
			t.Fatalf("stream=%v: messages = %d", stream, len(body.Messages))
		}
		// system и user без картинок — обычная строка.
		for _, idx := range []int{0, 2} {
			var s string
			if err := json.Unmarshal(body.Messages[idx].Content, &s); err != nil {
				t.Errorf("stream=%v msg[%d] content must be a string: %s", stream, idx, body.Messages[idx].Content)
			}
		}
		// user с картинкой — массив частей: text, затем image_url.
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if err := json.Unmarshal(body.Messages[1].Content, &parts); err != nil {
			t.Fatalf("stream=%v: content not array: %s", stream, body.Messages[1].Content)
		}
		if len(parts) != 2 {
			t.Fatalf("stream=%v: parts = %+v", stream, parts)
		}
		if parts[0].Type != "text" || parts[0].Text != "что на картинке?" {
			t.Errorf("stream=%v: part[0] = %+v", stream, parts[0])
		}
		if parts[1].Type != "image_url" || parts[1].ImageURL.URL != "data:image/png;base64,"+testPNGBase64 {
			t.Errorf("stream=%v: part[1] = %+v", stream, parts[1])
		}
	}
}

func TestOpenAIRequestImagesWithoutText(t *testing.T) {
	var body oaiBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	client := NewClient("", srv.URL, "m")
	client.HTTPClient = srv.Client()
	msgs := []Message{{Role: "user", Images: []Image{{MediaType: "image/png", Data: testPNGBase64}}}}
	if _, err := client.Chat(context.Background(), msgs, ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	var parts []map[string]any
	if err := json.Unmarshal(body.Messages[0].Content, &parts); err != nil {
		t.Fatalf("content not array: %s", body.Messages[0].Content)
	}
	if len(parts) != 1 || parts[0]["type"] != "image_url" {
		t.Errorf("parts = %+v", parts)
	}
}

type anthropicBody struct {
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
}

func TestAnthropicRequestWithImages(t *testing.T) {
	for _, stream := range []bool{false, true} {
		var body anthropicBody
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
		}))
		client := newAnthropicClient(srv.URL)
		client.HTTPClient = srv.Client()

		var err error
		if stream {
			_, err = client.ChatStream(context.Background(), imageRequestMessages(), ChatOptions{}, nil)
		} else {
			_, err = client.Chat(context.Background(), imageRequestMessages(), ChatOptions{})
		}
		srv.Close()
		if err != nil {
			t.Fatalf("stream=%v: %v", stream, err)
		}
		if len(body.Messages) != 2 {
			t.Fatalf("stream=%v: messages = %d", stream, len(body.Messages))
		}
		// system вынесен; messages[0] — user с картинкой, messages[1] — user без картинки (строка).
		var plain string
		if err := json.Unmarshal(body.Messages[1].Content, &plain); err != nil || plain != "без картинок" {
			t.Errorf("stream=%v: no-image content = %s, err=%v", stream, body.Messages[1].Content, err)
		}
		var blocks []struct {
			Type   string `json:"type"`
			Text   string `json:"text"`
			Source struct {
				Type      string `json:"type"`
				MediaType string `json:"media_type"`
				Data      string `json:"data"`
			} `json:"source"`
		}
		if err := json.Unmarshal(body.Messages[0].Content, &blocks); err != nil {
			t.Fatalf("stream=%v: content not blocks: %s", stream, body.Messages[0].Content)
		}
		if len(blocks) != 2 {
			t.Fatalf("stream=%v: blocks = %+v", stream, blocks)
		}
		if blocks[0].Type != "image" || blocks[0].Source.Type != "base64" || blocks[0].Source.MediaType != "image/png" || blocks[0].Source.Data != testPNGBase64 {
			t.Errorf("stream=%v: block[0] = %+v", stream, blocks[0])
		}
		if blocks[1].Type != "text" || blocks[1].Text != "что на картинке?" {
			t.Errorf("stream=%v: block[1] = %+v", stream, blocks[1])
		}
	}
}

func TestAnthropicRequestImagesWithoutText(t *testing.T) {
	var body anthropicBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()
	client := newAnthropicClient(srv.URL)
	client.HTTPClient = srv.Client()
	msgs := []Message{{Role: "user", Images: []Image{{MediaType: "image/png", Data: testPNGBase64}}}}
	if _, err := client.Chat(context.Background(), msgs, ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	var blocks []map[string]any
	if err := json.Unmarshal(body.Messages[0].Content, &blocks); err != nil {
		t.Fatalf("content not blocks: %s", body.Messages[0].Content)
	}
	if len(blocks) != 1 || blocks[0]["type"] != "image" {
		t.Errorf("blocks = %+v", blocks)
	}
}
