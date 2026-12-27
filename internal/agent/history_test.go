package agent

import (
	"context"
	"reflect"
	"testing"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

func TestSanitizeHistorySynthesizesMissingToolResults(t *testing.T) {
	t.Parallel()
	in := []llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "call_a", Type: "function", Function: llm.FunctionCall{Name: "a", Arguments: "{}"}},
			{ID: "call_b", Type: "function", Function: llm.FunctionCall{Name: "b", Arguments: "{}"}},
			{ID: "call_c", Type: "function", Function: llm.FunctionCall{Name: "c", Arguments: "{}"}},
		}},
		{Role: "tool", ToolCallID: "call_a", Content: "ok a"},
		{Role: "user", Content: "next"},
		{Role: "assistant", Content: "done"},
	}
	got := sanitizeHistory(in)
	want := []llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: in[1].ToolCalls},
		{Role: "tool", ToolCallID: "call_a", Content: "ok a"},
		{Role: "tool", ToolCallID: "call_b", Content: interruptedToolResult},
		{Role: "tool", ToolCallID: "call_c", Content: interruptedToolResult},
		{Role: "user", Content: "next"},
		{Role: "assistant", Content: "done"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sanitizeHistory =\n%#v\nwant\n%#v", got, want)
	}
	// Вход не мутирован.
	if len(in) != 5 || in[2].Role != "tool" || in[2].ToolCallID != "call_a" || in[3].Role != "user" {
		t.Errorf("входная история изменена: %#v", in)
	}
}

func TestSanitizeHistoryDropsOrphansAndDuplicates(t *testing.T) {
	t.Parallel()
	in := []llm.Message{
		{Role: "tool", ToolCallID: "orphan_head", Content: "x"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "call_a", Type: "function", Function: llm.FunctionCall{Name: "a", Arguments: "{}"}},
		}},
		{Role: "tool", ToolCallID: "call_a", Content: "first"},
		{Role: "tool", ToolCallID: "call_a", Content: "duplicate"},
		{Role: "tool", ToolCallID: "call_other", Content: "orphan"},
		{Role: "user", Content: "next"},
		// assistant без tool_calls, за которым идёт tool — тоже сирота.
		{Role: "tool", ToolCallID: "call_x", Content: "orphan2"},
		{Role: "assistant", Content: "ok"},
	}
	got := sanitizeHistory(in)
	want := []llm.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: in[2].ToolCalls},
		{Role: "tool", ToolCallID: "call_a", Content: "first"},
		{Role: "user", Content: "next"},
		{Role: "assistant", Content: "ok"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sanitizeHistory =\n%#v\nwant\n%#v", got, want)
	}
}

func TestSanitizeHistoryEmptyAndAssistantOnly(t *testing.T) {
	t.Parallel()
	if got := sanitizeHistory(nil); len(got) != 0 {
		t.Errorf("sanitizeHistory(nil) = %#v", got)
	}
	in := []llm.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}}
	got := sanitizeHistory(in)
	if !reflect.DeepEqual(got, in) {
		t.Errorf("sanitizeHistory = %#v, want %#v", got, in)
	}
}

// verifyToolPairs проверяет, что после каждого assistant с tool_calls идут tool-сообщения
// на каждый tool_call_id и сразу за ними — не-tool сообщение (или конец истории).
func verifyToolPairs(t *testing.T, messages []llm.Message) {
	t.Helper()
	for i := 0; i < len(messages); i++ {
		if messages[i].Role == "tool" {
			t.Fatalf("осиротевшее tool-сообщение на позиции %d: %+v", i, messages)
		}
		if messages[i].Role != "assistant" || len(messages[i].ToolCalls) == 0 {
			continue
		}
		answered := map[string]bool{}
		j := i + 1
		for ; j < len(messages) && messages[j].Role == "tool"; j++ {
			answered[messages[j].ToolCallID] = true
		}
		for _, call := range messages[i].ToolCalls {
			if !answered[call.ID] {
				t.Fatalf("нет tool-ответа на %q в истории: %+v", call.ID, messages)
			}
		}
		i = j - 1
	}
}

func TestAgentSystemRunSanitizesInterruptedHistoryWithoutRewritingStore(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	envMap := map[string]string{
		"AI_API_KEY":    "sk-test",
		"ARES_DATA_DIR": "./data",
		"ARES_LANG":     "en",
	}
	cfg := config.LoadConfig(envMap, root)
	store := storage.New(cfg.DataDir)
	session, err := store.CreateSession("interrupted", string(RoleWorker), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	// Имитация падения процесса: assistant с tool_calls записан, tool-ответа нет.
	brokenAssistant := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{
		{ID: "call_x", Type: "function", Function: llm.FunctionCall{Name: "self_list", Arguments: "{}"}},
	}}
	if err := store.AddMessage(session.ID, brokenAssistant); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	if err := store.AddMessage(session.ID, llm.Message{Role: "user", Content: "продолжай"}); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	before, err := store.GetMessages(session.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}

	var seen []llm.Message
	fake := llmStubFunc(func(_ context.Context, messages []llm.Message) (*llm.ChatResponse, error) {
		seen = append([]llm.Message(nil), messages...)
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "готово"}}, nil
	})
	ctx := tools.ToolContext{RootDir: root, WorkspaceDir: root, DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config:     &cfg,
		Ctx:        ctx,
		Storage:    store,
		Tools:      allTools(),
		Env:        envMap,
		LLMFactory: func(RoleName, string) LlmLike { return fake },
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	out, err := system.Run(context.Background(), RoleWorker, "продолжай", RunOptions{SessionID: session.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Text != "готово" || out.StopReason != StopFinal {
		t.Fatalf("outcome = %+v", out)
	}
	verifyToolPairs(t, seen)
	// Синтетический tool-ответ ушёл в LLM сразу после assistant.
	found := false
	for i := 0; i+1 < len(seen); i++ {
		if seen[i].Role == "assistant" && len(seen[i].ToolCalls) == 1 && seen[i].ToolCalls[0].ID == "call_x" {
			if seen[i+1].Role != "tool" || seen[i+1].ToolCallID != "call_x" {
				t.Fatalf("после assistant нет tool call_x: %+v", seen)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("assistant с call_x не найден в запросе к LLM: %+v", seen)
	}

	after, err := store.GetMessages(session.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if !reflect.DeepEqual(after[:len(before)], before) {
		t.Errorf("прежняя история в сторе переписана:\nbefore=%#v\nafter=%#v", before, after[:len(before)])
	}
	if len(after) != len(before)+2 {
		t.Errorf("в стор добавлено %d сообщений, want 2 (user + assistant): %#v", len(after)-len(before), after)
	}
	for _, msg := range after {
		if msg.Role == "tool" || msg.Content == interruptedToolResult {
			t.Errorf("синтетический tool-ответ попал в стор: %+v", msg)
		}
	}
}
