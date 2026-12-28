package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"ares/internal/llm"
	"ares/internal/storage"
	"ares/internal/tools"
)

// assertNoOrphanToolResults: каждое role:"tool" сообщение имеет ToolCallID, объявленный
// ранее в ToolCalls какого-то role:"assistant" в этом же срезе.
func assertNoOrphanToolResults(t *testing.T, label string, msgs []llm.Message) {
	t.Helper()
	known := map[string]bool{}
	for i, m := range msgs {
		if m.Role == "assistant" {
			for _, call := range m.ToolCalls {
				known[call.ID] = true
			}
		}
		if m.Role == "tool" {
			if m.ToolCallID == "" || !known[m.ToolCallID] {
				t.Errorf("%s: msgs[%d] — осиротевший role:tool с ToolCallID=%q (известные: %v)", label, i, m.ToolCallID, known)
			}
		}
	}
}

func TestEstimateMessageTokensRawContentAndToolDefs(t *testing.T) {
	base := llm.Message{Role: "assistant", Content: "hi"}
	raw := []byte(`[{"type":"thinking","thinking":"` + strings.Repeat("t", 4000) + `"}]`)
	withRaw := base
	withRaw.RawContent = raw
	diff := estimateMessageTokens(withRaw) - estimateMessageTokens(base)
	if want := estimateTextTokens(string(raw)); diff != want || diff <= 0 {
		t.Errorf("RawContent учтён на %d токенов, want %d", diff, want)
	}

	if got := estimateToolDefsTokens(nil); got != 0 {
		t.Errorf("estimateToolDefsTokens(nil) = %d, want 0", got)
	}
	small := []llm.ToolDefinition{{Type: "function", Function: llm.ToolFunctionDef{Name: "a", Description: "short", Parameters: []byte("{\"type\":\"object\"}")}}}
	bigParams := []byte("{\"type\":\"object\",\"properties\":{\"x\":{\"type\":\"string\",\"description\":\"" + strings.Repeat("d", 4000) + "\"}}}")
	big := []llm.ToolDefinition{{Type: "function", Function: llm.ToolFunctionDef{Name: "a", Description: "short", Parameters: bigParams}}}
	ts, tb := estimateToolDefsTokens(small), estimateToolDefsTokens(big)
	if ts <= 8 || tb <= ts {
		t.Errorf("estimateToolDefsTokens: small=%d big=%d (ожидалось >8 и big>small)", ts, tb)
	}
}

// TestMaybeAutoCompactExtraTokens: схемы инструментов (extraTokens) учитываются в пороге
// автокомпакции: без них история ниже порога не сжимается, с ними — сжимается.
func TestMaybeAutoCompactExtraTokens(t *testing.T) {
	h := newHarness(t, map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "EXTRA-SUMMARY"}},
	}, 5, map[string]string{
		"ARES_COMPACT_KEEP_TOKENS": "1",
	})
	sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	for i := 0; i < 2; i++ {
		content := fmt.Sprintf("msg%d %s", i, strings.Repeat("a", 1000)) // ~250 токенов
		if err := h.store.AddMessage(sess.ID, llm.Message{Role: "user", Content: content}); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	history, err := h.store.GetMessages(sess.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	window := 1000 // threshold = 900 (reserve по умолчанию 16384? задаём явно Config ниже)
	h.system.Config.CompactReserve = 100
	window = 1000
	threshold := autoCompactThreshold(window, h.system.Config.CompactReserve) // 900
	baseUsed := estimateTextTokens("sys") + estimateHistoryTokens(history)
	if threshold <= baseUsed {
		t.Fatalf("тестовая история уже выше порога: base=%d threshold=%d", baseUsed, threshold)
	}
	extra := threshold - baseUsed + 1 // ровно переводит сумму за порог

	noExtra, err := h.system.maybeAutoCompact(context.Background(), sess.ID, "sys", history, window)
	if err != nil {
		t.Fatalf("maybeAutoCompact без extraTokens: %v", err)
	}
	if len(noExtra) != len(history) {
		t.Errorf("без extraTokens история изменилась: %d -> %d", len(history), len(noExtra))
	}
	entries, _ := h.store.GetEntries(sess.ID)
	if got := countCompactions(entries); got != 0 {
		t.Fatalf("без extraTokens compaction entries = %d, want 0 (порог не превышен)", got)
	}
	if len(*h.log) != 0 {
		t.Fatalf("без extraTokens LLM вызывался %d раз, want 0", len(*h.log))
	}

	withExtra, err := h.system.maybeAutoCompact(context.Background(), sess.ID, "sys", history, window, extra)
	if err != nil {
		t.Fatalf("maybeAutoCompact с extraTokens: %v", err)
	}
	entries, _ = h.store.GetEntries(sess.ID)
	if got := countCompactions(entries); got != 1 {
		t.Fatalf("с extraTokens compaction entries = %d, want 1 (схемы тулов перевели контекст за порог)", got)
	}
	if len(withExtra) == 0 || !isCompactionSummaryMessage(withExtra[0]) {
		t.Errorf("с extraTokens ожидалась сжатая история со сводкой, got %+v", withExtra)
	}
}

// simulateLegacyCut повторяет прежний выбор cutIdx в CompactSession (до выравнивания).
func simulateLegacyCut(branch []storage.Entry, walkStart, keepTokens int) int {
	cutIdx, acc, keptCount := -1, 0, 0
	for i := len(branch) - 1; i >= walkStart; i-- {
		if branch[i].Kind != "message" {
			continue
		}
		if keptCount > 0 && acc >= keepTokens {
			break
		}
		acc += estimateMessageTokens(branch[i].Message)
		keptCount++
		cutIdx = i
	}
	return cutIdx
}

// TestCompactSessionFirstKeptAlignsToolBatch: если прежний cutIdx попадал на role:"tool",
// граница first_kept_id сдвигается к началу tool-батча (assistant с tool_calls), чтобы
// сохранённая история не начиналась с осиротевшего role:"tool".
func TestCompactSessionFirstKeptAlignsToolBatch(t *testing.T) {
	callA1 := llm.ToolCall{ID: "A1", Type: "function", Function: llm.FunctionCall{Name: "t", Arguments: "{}"}}
	callA2 := llm.ToolCall{ID: "A2", Type: "function", Function: llm.FunctionCall{Name: "t", Arguments: "{}"}}
	callB1 := llm.ToolCall{ID: "B1", Type: "function", Function: llm.FunctionCall{Name: "t", Arguments: "{}"}}
	msgs := []llm.Message{
		{Role: "user", Content: "start task"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{callA1, callA2}},
		{Role: "tool", ToolCallID: "A1", Content: "result A1 " + strings.Repeat("a", 300)},
		{Role: "tool", ToolCallID: "A2", Content: "result A2 " + strings.Repeat("b", 300)},
		{Role: "assistant", ToolCalls: []llm.ToolCall{callB1}},
		{Role: "tool", ToolCallID: "B1", Content: "result B1 " + strings.Repeat("c", 300)},
		{Role: "assistant", Content: "final answer " + strings.Repeat("d", 200)},
	}
	tf := estimateMessageTokens(msgs[6])
	tB1 := estimateMessageTokens(msgs[5])
	tAB := estimateMessageTokens(msgs[4])
	tA2 := estimateMessageTokens(msgs[3])
	cases := []struct {
		name      string
		keep      int
		wantRole  string
		wantCall  string
		oldCutIdx int
	}{
		{"cut on tool(B1) moves back to assistant(B1)", tf + 1, "assistant", "B1", 5},
		{"cut on tool(A2) moves back to assistant(A1,A2)", tf + tB1 + tAB + tA2, "assistant", "A1", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, map[RoleName][]fakeStep{
				RoleOrchestrator: {{Text: "ALIGN-SUMMARY"}},
			}, 5, map[string]string{
				"ARES_COMPACT_KEEP_TOKENS": fmt.Sprintf("%d", tc.keep),
			})
			sess, err := h.store.CreateSession("s", string(RoleOrchestrator), "")
			if err != nil {
				t.Fatalf("CreateSession: %v", err)
			}
			for _, m := range msgs {
				if err := h.store.AddMessage(sess.ID, m); err != nil {
					t.Fatalf("AddMessage: %v", err)
				}
			}
			branch, err := h.store.GetBranchEntries(sess.ID)
			if err != nil {
				t.Fatalf("GetBranchEntries: %v", err)
			}
			legacyCut := simulateLegacyCut(branch, 0, tc.keep)
			if legacyCut != tc.oldCutIdx {
				t.Fatalf("legacy cutIdx = %d, want %d (тест должен ловить именно попадание в tool)", legacyCut, tc.oldCutIdx)
			}
			if branch[legacyCut].Kind != "message" || branch[legacyCut].Message.Role != "tool" {
				t.Fatalf("legacy cutIdx %d не на role:tool: %+v", legacyCut, branch[legacyCut])
			}

			res, err := h.system.CompactSession(context.Background(), sess.ID, "")
			if err != nil {
				t.Fatalf("CompactSession: %v", err)
			}
			wantKept := -1
			for i, e := range branch {
				if e.Kind != "message" || e.Message.Role != "assistant" || len(e.Message.ToolCalls) == 0 {
					continue
				}
				if e.Message.ToolCalls[0].ID == tc.wantCall {
					wantKept = i
					break
				}
			}
			if wantKept < 0 {
				t.Fatalf("не нашли assistant с tool_call %s", tc.wantCall)
			}
			if res.FirstKeptID != branch[wantKept].ID {
				t.Errorf("FirstKeptID = %q, want %q (assistant с %s)", res.FirstKeptID, branch[wantKept].ID, tc.wantCall)
			}
			after, err := h.store.GetMessages(sess.ID)
			if err != nil {
				t.Fatalf("GetMessages: %v", err)
			}
			if len(after) == 0 || !isCompactionSummaryMessage(after[0]) {
				t.Fatalf("история после сжатия не начинается со сводки: %+v", after)
			}
			if after[1].Role == "tool" {
				t.Errorf("сохранённая история (после сводки) начинается с осиротевшего role:tool: %+v", after[1])
			}
			assertNoOrphanToolResults(t, "после CompactSession", after[1:])
			// Первый сохранённый assistant обязан идти со своими tool-результатами целиком.
			if after[1].Role != "assistant" || len(after[1].ToolCalls) == 0 {
				t.Errorf("первое сохранённое сообщение = %+v, want assistant с tool_calls", after[1])
			}
		})
	}
}

type midTurnFakeLLM struct {
	mu           sync.Mutex
	mainCalls    int
	summaryCalls int
	requests     [][]llm.Message
	alwaysTool   bool
	toolsTokens  int
	summaryErr   error
}

func (f *midTurnFakeLLM) Chat(_ context.Context, messages []llm.Message, opts llm.ChatOptions) (*llm.ChatResponse, error) {
	f.mu.Lock()
	if len(opts.Tools) == 0 {
		// Вызов сводки компакции (без схем инструментов).
		f.summaryCalls++
		summaryErr := f.summaryErr
		f.mu.Unlock()
		if summaryErr != nil {
			return nil, summaryErr
		}
		return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "SUMMARY-OLD-CONTEXT"}, FinishReason: "stop"}, nil
	}
	f.mainCalls++
	n := f.mainCalls
	f.requests = append(f.requests, append([]llm.Message(nil), messages...))
	if f.toolsTokens == 0 {
		f.toolsTokens = estimateToolDefsTokens(opts.Tools)
	}
	always := f.alwaysTool
	f.mu.Unlock()
	if always || n == 1 {
		return &llm.ChatResponse{
			Message: llm.Message{
				Role: "assistant",
				ToolCalls: []llm.ToolCall{{
					ID:       fmt.Sprintf("call_%d", n),
					Type:     "function",
					Function: llm.FunctionCall{Name: "test_big_tool", Arguments: "{}"},
				}},
			},
			FinishReason: "stop",
		}, nil
	}
	return &llm.ChatResponse{Message: llm.Message{Role: "assistant", Content: "DONE"}, FinishReason: "stop"}, nil
}

func newMidTurnSystem(t *testing.T, maxSteps int, fake *midTurnFakeLLM) (*AgentSystem, *storage.Store, string) {
	t.Helper()
	dir := t.TempDir()
	system, store := newLookupTestSystem(t, dir, map[string]string{
		"ARES_MAX_STEPS": fmt.Sprintf("%d", maxSteps),
	}, nil, func(RoleName, string) LlmLike { return fake }, nil)
	bigResult := "BIGSTART " + strings.Repeat("data ", 100000) + " BIGEND"
	system.Tools = append(system.Tools, tools.Tool{
		Name:        "test_big_tool",
		Description: "returns big text",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(context.Context, map[string]any, tools.ToolContext) (string, error) {
			return bigResult, nil
		},
	})
	return system, store, bigResult
}

// TestMidTurnAutoCompaction: после тяжёлого tool-результата история превышает порог посреди
// хода и сжимается перед следующим LLM-запросом (PrepareRequest); следующий запрос видит
// сводку, system-промпт сохранён, tool_calls/role:tool парность не нарушена.
func TestMidTurnAutoCompaction(t *testing.T) {
	fake := &midTurnFakeLLM{}
	system, store, _ := newMidTurnSystem(t, 10, fake)
	system.Config.ContextWindow = 50000
	system.Config.ContextWindowExplicit = true
	system.Config.CompactReserve = 1000
	system.Config.CompactKeepTokens = 1500
	system.Config.ModelContextDetect = false

	outcome, err := system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopFinal || outcome.Text != "DONE" {
		t.Fatalf("outcome = %+v, want StopFinal/DONE", outcome)
	}
	fake.mu.Lock()
	reqs := append([][]llm.Message(nil), fake.requests...)
	summaryCalls := fake.summaryCalls
	mainCalls := fake.mainCalls
	fake.mu.Unlock()
	if mainCalls < 2 {
		t.Fatalf("main LLM calls = %d, want >= 2", mainCalls)
	}
	if summaryCalls < 1 {
		t.Fatalf("межшаговая сводка не вызывалась (summaryCalls=0) — компакция между шагами не сработала")
	}
	if summaryCalls > 4 {
		t.Errorf("summaryCalls = %d, want <= 4 (1 стартовая + <=3 межшаговых)", summaryCalls)
	}
	sawSummaryAfterFirst := false
	for i, msgs := range reqs {
		if len(msgs) == 0 || msgs[0].Role != "system" || strings.TrimSpace(msgs[0].Content) == "" {
			t.Errorf("request[%d]: первое сообщение не system-промпт: %+v", i, msgs)
		}
		hasSummary := false
		for _, m := range msgs {
			if isCompactionSummaryMessage(m) && strings.Contains(m.Content, "SUMMARY-OLD-CONTEXT") {
				hasSummary = true
			}
		}
		if i == 0 && hasSummary {
			t.Errorf("request[0] не должен содержать сводку до тяжёлого tool-результата")
		}
		if i > 0 && hasSummary {
			sawSummaryAfterFirst = true
		}
		assertNoOrphanToolResults(t, fmt.Sprintf("request[%d]", i), msgs)
	}
	if !sawSummaryAfterFirst {
		t.Errorf("ни один последующий LLM-запрос не получил сводку межшаговой компакции")
	}
	entries, err := store.GetEntries(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if got := countCompactions(entries); got < 1 {
		t.Errorf("compaction entries = %d, want >= 1 (сжатие должно быть записано в сессию)", got)
	}
}

// TestMidTurnAutoCompactionBounded: при микроскопическом окне и постоянных tool_calls
// каждый шаг добавляет новый тяжёлый tool-результат (used > lastCompactTokens), поэтому
// межшаговые сжатия достигают жёсткого лимита ровно в 3 (запросы 2, 3, 4), дальше лимит
// держит ход, и он завершается по MaxSteps без зависания.
func TestMidTurnAutoCompactionBounded(t *testing.T) {
	fake := &midTurnFakeLLM{alwaysTool: true}
	const maxSteps = 12
	system, store, _ := newMidTurnSystem(t, maxSteps, fake)
	system.Config.ContextWindow = 100
	system.Config.ContextWindowExplicit = true
	system.Config.CompactReserve = 90
	system.Config.CompactKeepTokens = 1500
	system.Config.ModelContextDetect = false

	outcome, err := system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopMaxSteps {
		t.Errorf("StopReason = %q, want StopMaxSteps", outcome.StopReason)
	}
	fake.mu.Lock()
	summaryCalls := fake.summaryCalls
	mainCalls := fake.mainCalls
	fake.mu.Unlock()
	if mainCalls != maxSteps {
		t.Errorf("main LLM calls = %d, want %d", mainCalls, maxSteps)
	}
	// Стартовая компакция на пустой истории не срабатывает (nonSummary < 2), поэтому все
	// summary-запросы здесь — межшаговые; при росте каждый шаг лимит достигается ровно в 3.
	if summaryCalls != 3 {
		t.Errorf("summaryCalls = %d, want 3 (midTurnCompacts < 3: сжатия на запросах 2, 3, 4)", summaryCalls)
	}
	entries, _ := store.GetEntries(outcome.SessionID)
	if got := countCompactions(entries); got != 3 {
		t.Errorf("compaction entries = %d, want 3 (midTurnCompacts < 3)", got)
	}
}

// TestMidTurnAutoCompactionFailureAttemptsCapped: сбойная сводка (LLM отвечает ошибкой на
// каждом summary-запросе) не валит ход, но тоже тратит лимит: не больше 3 попыток
// межшагового сжатия за ход, а не падающий summary-вызов на каждом шаге.
func TestMidTurnAutoCompactionFailureAttemptsCapped(t *testing.T) {
	fake := &midTurnFakeLLM{alwaysTool: true, summaryErr: errors.New("summary provider unavailable")}
	const maxSteps = 12
	system, store, _ := newMidTurnSystem(t, maxSteps, fake)
	system.Config.ContextWindow = 100
	system.Config.ContextWindowExplicit = true
	system.Config.CompactReserve = 90
	system.Config.CompactKeepTokens = 1500
	system.Config.ModelContextDetect = false

	outcome, err := system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopMaxSteps {
		t.Errorf("StopReason = %q, want StopMaxSteps", outcome.StopReason)
	}
	fake.mu.Lock()
	summaryCalls := fake.summaryCalls
	mainCalls := fake.mainCalls
	fake.mu.Unlock()
	if mainCalls != maxSteps {
		t.Errorf("main LLM calls = %d, want %d", mainCalls, maxSteps)
	}
	// Стартовая компакция на пустой истории не срабатывает (nonSummary < 2), поэтому все
	// summary-запросы межшаговые: 3 неудачные попытки (запросы 2, 3, 4), затем лимит.
	if summaryCalls != 3 {
		t.Errorf("summaryCalls = %d, want 3 (лимит попыток включает неудачные сводки)", summaryCalls)
	}
	entries, err := store.GetEntries(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if got := countCompactions(entries); got != 0 {
		t.Errorf("compaction entries = %d, want 0 (все сводки упали)", got)
	}
	msgs, err := store.GetMessages(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	// Полная несжатая история хода: user "hi" + 12 пар assistant(tool_call)/tool.
	wantMsgs := 1 + 2*maxSteps
	if len(msgs) != wantMsgs {
		t.Fatalf("messages = %d, want %d (история не должна теряться при сбое сводки)", len(msgs), wantMsgs)
	}
	if msgs[0].Role != "user" || msgs[0].Content != "hi" {
		t.Errorf("msgs[0] = %+v, want user hi", msgs[0])
	}
	assertNoOrphanToolResults(t, "GetMessages", msgs)
	calls, results := 0, 0
	for _, m := range msgs {
		if m.Role == "assistant" && len(m.ToolCalls) == 1 {
			calls++
		}
		if m.Role == "tool" {
			results++
		}
	}
	if calls != maxSteps || results != maxSteps {
		t.Errorf("tool_calls = %d, tool results = %d, want %d/%d", calls, results, maxSteps, maxSteps)
	}
}

// probeMidTurnRequestMeasure измеряет первый запрос хода тем же способом, что и Run
// (measure = estimateHistoryTokens(messages) + toolsTokens), на отдельной сессии с
// огромным окном (без компакции).
func probeMidTurnRequestMeasure(t *testing.T) int {
	t.Helper()
	probeFake := &midTurnFakeLLM{}
	probe, _, _ := newMidTurnSystem(t, 1, probeFake)
	probe.Config.ContextWindow = 1_000_000
	probe.Config.ContextWindowExplicit = true
	probe.Config.CompactReserve = 1000
	probe.Config.CompactKeepTokens = 1
	probe.Config.ModelContextDetect = false
	if _, err := probe.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{}); err != nil {
		t.Fatalf("probe Run: %v", err)
	}
	probeFake.mu.Lock()
	defer probeFake.mu.Unlock()
	if len(probeFake.requests) == 0 {
		t.Fatal("probe: LLM не получил ни одного запроса")
	}
	return estimateHistoryTokens(probeFake.requests[0]) + probeFake.toolsTokens
}

// TestMidTurnAutoCompactionRepeatsOnGrowth: при повторном росте контекста за один ход
// срабатывает несколько межшаговых компакций (не одна), вплоть до лимита 3.
// Размеры выводятся из тех же estimate-функций, что и в коде, поэтому число компакций
// детерминировано и не зависит от таймингов:
//   - O = оценка первого запроса (system + "hi" + схемы тулов);
//   - g = прирост шага: assistant(tool_call) + role:tool с bigResult;
//   - threshold T = O + 2*g + 200 (window=2T, reserve=T → autoCompactThreshold = T);
//   - CompactKeepTokens = g/2 < g → после сжатия остаётся только последняя пара
//     assistant+tool: оценка L ≈ O + g + summary < T.
//
// После сжатия один шаг даёт L + g < T, второй — L + 2g > T, значит сжатия идут ровно
// на запросах 4, 6, 8 (первый запрос хода пропускается, стартовая компакция на пустой
// истории не срабатывает): summaryCalls == 3, затем лимит.
func TestMidTurnAutoCompactionRepeatsOnGrowth(t *testing.T) {
	fake := &midTurnFakeLLM{alwaysTool: true}
	const maxSteps = 12
	system, store, bigResult := newMidTurnSystem(t, maxSteps, fake)
	sampleAssistant := llm.Message{
		Role: "assistant",
		ToolCalls: []llm.ToolCall{{
			ID:       "call_1",
			Type:     "function",
			Function: llm.FunctionCall{Name: "test_big_tool", Arguments: "{}"},
		}},
	}
	sampleTool := llm.Message{Role: "tool", ToolCallID: "call_1", Content: bigResult}
	growth := estimateMessageTokens(sampleAssistant) + estimateMessageTokens(sampleTool)
	if growth <= 200 {
		t.Fatalf("рост шага слишком мал для фикстуры: g=%d", growth)
	}
	overhead := probeMidTurnRequestMeasure(t)
	const margin = 200 // запас на summary-сообщение и различия оценки system/user
	threshold := overhead + 2*growth + margin
	system.Config.ContextWindow = 2 * threshold
	system.Config.ContextWindowExplicit = true
	system.Config.CompactReserve = threshold
	system.Config.CompactKeepTokens = growth / 2
	system.Config.ModelContextDetect = false

	outcome, err := system.Run(context.Background(), RoleOrchestrator, "hi", RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if outcome.StopReason != StopMaxSteps {
		t.Errorf("StopReason = %q, want StopMaxSteps", outcome.StopReason)
	}
	fake.mu.Lock()
	reqs := append([][]llm.Message(nil), fake.requests...)
	summaryCalls := fake.summaryCalls
	mainCalls := fake.mainCalls
	fake.mu.Unlock()
	if mainCalls != maxSteps {
		t.Fatalf("main LLM calls = %d, want %d", mainCalls, maxSteps)
	}
	if summaryCalls < 2 {
		t.Fatalf("межшаговых сжатий = %d, want >= 2 (повторные сжатия при новом росте контекста не срабатывают)", summaryCalls)
	}
	if summaryCalls != 3 {
		t.Errorf("межшаговых сжатий = %d, want 3 (сжатия на запросах 4, 6, 8; затем лимит midTurnCompacts < 3)", summaryCalls)
	}
	for i, msgs := range reqs {
		if len(msgs) == 0 || msgs[0].Role != "system" || strings.TrimSpace(msgs[0].Content) == "" {
			t.Errorf("request[%d]: первое сообщение не system-промпт: %+v", i, msgs)
		}
		assertNoOrphanToolResults(t, fmt.Sprintf("request[%d]", i), msgs)
	}
	entries, err := store.GetEntries(outcome.SessionID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if got := countCompactions(entries); got != 3 {
		t.Errorf("compaction entries = %d, want 3", got)
	}
}
