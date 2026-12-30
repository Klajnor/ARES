package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/settings"
	"ares/internal/storage"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// lineChanReader отдаёт строки по мере отправки; закрытие канала моделирует EOF.
type lineChanReader struct {
	ch  chan string
	buf []byte
}

func newLineChanReader() *lineChanReader {
	return &lineChanReader{ch: make(chan string, 16)}
}

func (r *lineChanReader) send(line string) { r.ch <- line }
func (r *lineChanReader) close()           { close(r.ch) }

func (r *lineChanReader) Read(p []byte) (int, error) {
	if len(r.buf) == 0 {
		line, ok := <-r.ch
		if !ok {
			return 0, io.EOF
		}
		r.buf = []byte(line + "\n")
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

type rpcHarness struct {
	t      *testing.T
	in     *lineChanReader
	out    *syncBuffer
	errOut *syncBuffer
	done   chan int
}

func startRPCHarness(t *testing.T, settingsDir string, args []string) *rpcHarness {
	h := &rpcHarness{
		t:      t,
		in:     newLineChanReader(),
		out:    &syncBuffer{},
		errOut: &syncBuffer{},
		done:   make(chan int, 1),
	}
	go func() {
		h.done <- runRPCWith(args, "", settingsDir, h.in, h.out, h.errOut)
	}()
	return h
}

func (h *rpcHarness) records() []map[string]any {
	var recs []map[string]any
	for _, line := range strings.Split(strings.TrimRight(h.out.String(), "\n"), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			h.t.Fatalf("невалидная JSON-строка RPC-вывода: %q: %v", line, err)
		}
		recs = append(recs, rec)
	}
	return recs
}

func (h *rpcHarness) waitFor(desc string, pred func([]map[string]any) bool) []map[string]any {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		recs := h.records()
		if pred(recs) {
			return recs
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("таймаут ожидания %s\nstdout:\n%s\nstderr:\n%s", desc, h.out.String(), h.errOut.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *rpcHarness) waitResponse(command string, count int) []map[string]any {
	h.t.Helper()
	return h.waitFor(fmt.Sprintf("response %s #%d", command, count), func(recs []map[string]any) bool {
		n := 0
		for _, rec := range recs {
			if rec["type"] == "response" && rec["command"] == command {
				n++
			}
		}
		return n >= count
	})
}

func (h *rpcHarness) waitID(id string) []map[string]any {
	h.t.Helper()
	return h.waitFor("response id "+id, func(recs []map[string]any) bool {
		for _, rec := range recs {
			if rec["type"] == "response" && rec["id"] == id {
				return true
			}
		}
		return false
	})
}

func (h *rpcHarness) waitExit() int {
	h.t.Helper()
	select {
	case code := <-h.done:
		return code
	case <-time.After(5 * time.Second):
		h.t.Fatalf("runRPCWith не завершился\nstdout:\n%s\nstderr:\n%s", h.out.String(), h.errOut.String())
		return -1
	}
}

func findResponse(recs []map[string]any, id string) map[string]any {
	for _, rec := range recs {
		if rec["type"] == "response" && rec["id"] == id {
			return rec
		}
	}
	return nil
}

func rpcLine(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func responseIndex(recs []map[string]any, id string) int {
	for i, rec := range recs {
		if rec["type"] == "response" && rec["id"] == id {
			return i
		}
	}
	return -1
}

func TestRPCNewSessionTitleSanitization(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	t.Setenv("ARES_REVIEWER_API_KEY", "sk-rpc-secret-777")
	const secret = "sk-rpc-secret-777"

	h := startRPCHarness(t, settingsDir, nil)
	// EN default
	h.in.send(rpcLine(t, map[string]any{"id": "n1", "type": "new_session"}))
	recs := h.waitID("n1")
	resp := findResponse(recs, "n1")
	if resp["success"] != true || resp["data"].(map[string]any)["title"] != "New session" {
		t.Fatalf("new_session EN default = %#v", resp)
	}
	// secret redacted before persisting/echoing
	h.in.send(rpcLine(t, map[string]any{"id": "n2", "type": "new_session", "title": "token " + secret + " here"}))
	recs = h.waitID("n2")
	resp = findResponse(recs, "n2")
	data := resp["data"].(map[string]any)
	title, _ := data["title"].(string)
	if title == "" || strings.Contains(title, secret) {
		t.Errorf("секрет не отредактирован: %#v", data)
	}
	stored, err := storage.New(dataDir).GetSession(data["session_id"].(string))
	if err != nil || stored == nil || strings.Contains(stored.Title, secret) || stored.Title != title {
		t.Errorf("сохранённый title = %+v, %v; ожидалось %q", stored, err, title)
	}
	if strings.Contains(h.out.String(), secret) {
		t.Errorf("секрет попал в stdout RPC:\n%s", h.out.String())
	}
	// длинный title обрезается до 200 рун (как в web UI)
	long := strings.Repeat("я", maxSessionTitleLen+50)
	h.in.send(rpcLine(t, map[string]any{"id": "n3", "type": "new_session", "title": long}))
	recs = h.waitID("n3")
	data = findResponse(recs, "n3")["data"].(map[string]any)
	if got := []rune(data["title"].(string)); len(got) != maxSessionTitleLen {
		t.Errorf("длина title = %d, ожидалось %d", len(got), maxSessionTitleLen)
	}
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}

	// RU default
	t.Setenv("ARES_LANG", "ru")
	h2 := startRPCHarness(t, settingsDir, nil)
	h2.in.send(rpcLine(t, map[string]any{"id": "r1", "type": "new_session"}))
	recs = h2.waitID("r1")
	if title := findResponse(recs, "r1")["data"].(map[string]any)["title"]; title != "Новая сессия" {
		t.Errorf("new_session RU default = %v", title)
	}
	h2.in.send(`{"id":"s2","type":"shutdown"}`)
	h2.waitID("s2")
	if code := h2.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCStateNewSessionAndShutdown(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	t.Setenv("ARES_MODEL", "test-model")
	ws := t.TempDir()
	h := startRPCHarness(t, settingsDir, []string{"--workspace", ws})

	h.in.send(`{"id":"g1","type":"get_state"}`)
	recs := h.waitID("g1")
	resp := findResponse(recs, "g1")
	if resp["success"] != true {
		t.Fatalf("get_state failed: %#v", resp)
	}
	data := resp["data"].(map[string]any)
	if data["session_id"] != "" || data["title"] != "" || data["model"] != "test-model" || data["provider"] != "openai" || data["workspace"] != ws || data["is_streaming"] != false {
		t.Errorf("get_state data = %#v", data)
	}

	h.in.send(`{"id":"n1","type":"new_session","title":"My session"}`)
	recs = h.waitID("n1")
	resp = findResponse(recs, "n1")
	if resp["success"] != true {
		t.Fatalf("new_session failed: %#v", resp)
	}
	data = resp["data"].(map[string]any)
	sessionID, _ := data["session_id"].(string)
	if sessionID == "" || data["title"] != "My session" {
		t.Fatalf("new_session data = %#v", data)
	}
	stored, err := storage.New(dataDir).GetSession(sessionID)
	if err != nil || stored == nil || stored.Role != "orchestrator_smart" || stored.Title != "My session" {
		t.Errorf("сессия не сохранена: %+v, %v", stored, err)
	}
	if stored != nil && (len(stored.Workspaces) != 1 || stored.Workspaces[0] != ws) {
		t.Errorf("new_session workspaces = %v, want [%s]", stored.Workspaces, ws)
	}
	if wss, ok := data["workspaces"].([]any); !ok || len(wss) != 1 || wss[0] != ws {
		t.Errorf("new_session response workspaces = %#v, want [%s]", data["workspaces"], ws)
	}

	h.in.send(`{"id":"g2","type":"get_state"}`)
	recs = h.waitID("g2")
	data = findResponse(recs, "g2")["data"].(map[string]any)
	if data["session_id"] != sessionID || data["title"] != "My session" {
		t.Errorf("get_state после new_session = %#v", data)
	}

	h.in.send(`{"id":"n2","type":"new_session"}`)
	recs = h.waitID("n2")
	data = findResponse(recs, "n2")["data"].(map[string]any)
	if data["session_id"] == "" || data["session_id"] == sessionID || data["title"] != "New session" {
		t.Errorf("new_session по умолчанию = %#v", data)
	}

	h.in.send(`{"id":"a1","type":"abort"}`)
	recs = h.waitID("a1")
	if resp := findResponse(recs, "a1"); resp["success"] != true {
		t.Errorf("abort без хода должен быть успешен: %#v", resp)
	}

	h.in.send(`{"id":"s1","type":"shutdown"}`)
	recs = h.waitID("s1")
	if resp := findResponse(recs, "s1"); resp["success"] != true || resp["command"] != "shutdown" {
		t.Errorf("shutdown response = %#v", resp)
	}
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCLineTooLargeDoesNotOOMAndContinues(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	_, settingsDir, _ := setupAutomationTest(t)
	huge := `{"id":"big","type":"prompt","message":"` + strings.Repeat("x", maxRPCLineBytes+100) + `"}`

	t.Run("too-long-line-then-shutdown", func(t *testing.T) {
		input := huge + "\n" + `{"id":"s1","type":"shutdown"}` + "\n"
		out := &syncBuffer{}
		errOut := &syncBuffer{}
		code := runRPCWith(nil, "", settingsDir, strings.NewReader(input), out, errOut)
		if code != 0 {
			t.Fatalf("exit = %d, stderr: %s", code, errOut.String())
		}
		recs := parseJSONLines(t, out.String())
		if len(recs) < 2 {
			t.Fatalf("записей = %d: %s", len(recs), out.String())
		}
		if recs[0]["type"] != "response" || recs[0]["success"] != false {
			t.Errorf("too-large response = %#v", recs[0])
		}
		msg, _ := recs[0]["error"].(string)
		if !strings.Contains(msg, "too large") || !strings.Contains(msg, "MiB") || !strings.Contains(msg, "16") {
			t.Errorf("error = %q", msg)
		}
		last := recs[len(recs)-1]
		if last["id"] != "s1" || last["success"] != true {
			t.Errorf("shutdown response = %#v", last)
		}
	})

	t.Run("too-long-last-line-without-newline", func(t *testing.T) {
		out := &syncBuffer{}
		errOut := &syncBuffer{}
		code := runRPCWith(nil, "", settingsDir, strings.NewReader(huge), out, errOut)
		if code != 0 {
			t.Fatalf("exit = %d, stderr: %s", code, errOut.String())
		}
		recs := parseJSONLines(t, out.String())
		if len(recs) != 1 {
			t.Fatalf("записей = %d: %s", len(recs), out.String())
		}
		if recs[0]["type"] != "response" || recs[0]["success"] != false {
			t.Errorf("too-large response = %#v", recs[0])
		}
		msg, _ := recs[0]["error"].(string)
		if !strings.Contains(msg, "too large") || !strings.Contains(msg, "16") {
			t.Errorf("error = %q", msg)
		}
	})
}

func TestRPCMalformedAndUnknownCommand(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	input := strings.Join([]string{
		`not json at all`,
		`{"id":"u1","type":"bogus"}`,
		`{"id":"s1","type":"shutdown"}`,
	}, "\n") + "\n"
	out := &syncBuffer{}
	errOut := &syncBuffer{}
	code := runRPCWith(nil, "", settingsDir, strings.NewReader(input), out, errOut)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, errOut.String())
	}
	recs := parseJSONLines(t, out.String())
	if len(recs) != 3 {
		t.Fatalf("записей = %d: %s", len(recs), out.String())
	}
	if recs[0]["type"] != "response" || recs[0]["success"] != false || recs[0]["error"] == "" {
		t.Errorf("malformed JSON response = %#v", recs[0])
	}
	if recs[1]["id"] != "u1" || recs[1]["command"] != "bogus" || recs[1]["success"] != false || recs[1]["error"] == "" {
		t.Errorf("unknown command response = %#v", recs[1])
	}
	if recs[2]["id"] != "s1" || recs[2]["success"] != true {
		t.Errorf("shutdown response = %#v", recs[2])
	}
}

func TestRPCPromptTurnAndEOF(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	var mu sync.Mutex
	calls := 0
	messageCounts := []int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls++
		n := calls
		messageCounts = append(messageCounts, len(body.Messages))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"role": "assistant", "content": fmt.Sprintf("answer %d", n)},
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

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(`{"id":"p1","type":"prompt","message":"first rpc task"}`)
	recs := h.waitID("p1")
	resp := findResponse(recs, "p1")
	if resp["success"] != true {
		t.Fatalf("prompt failed: %#v\nstdout:\n%s", resp, h.out.String())
	}
	data := resp["data"].(map[string]any)
	sessionID, _ := data["session_id"].(string)
	if sessionID == "" || data["stop_reason"] != "final" {
		t.Errorf("prompt data = %#v", data)
	}
	// События приходят до ответа и не содержат id.
	idxDone, idxResp := -1, -1
	sawText := false
	for i, rec := range recs {
		if rec["type"] != "response" {
			if _, hasID := rec["id"]; hasID {
				t.Errorf("событие с неожиданным id в #%d: %#v", i, rec)
			}
		}
		if rec["type"] == "assistant_text" && rec["text"] == "answer 1" && rec["role"] == "orchestrator_smart" {
			sawText = true
		}
		if rec["type"] == "done" && rec["stop_reason"] == "final" {
			idxDone = i
		}
		if rec["type"] == "response" {
			idxResp = i
		}
	}
	if !sawText || idxDone < 0 || idxResp < idxDone {
		t.Errorf("события/порядок ответа p1: sawText=%v done=%d resp=%d\n%s", sawText, idxDone, idxResp, h.out.String())
	}
	store := storage.New(dataDir)
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 1 || !strings.Contains(tasks[0].Description, "first rpc task") {
		t.Fatalf("задача после первого prompt: %+v, %v", tasks, err)
	}
	if len(tasks[0].SessionIDs) != 1 || tasks[0].SessionIDs[0] != sessionID {
		t.Errorf("задача не связана с сессией: %+v", tasks[0])
	}
	stored, err := store.GetSession(sessionID)
	if err != nil || stored == nil || stored.TaskID != tasks[0].ID {
		t.Fatalf("сессия = %+v, %v", stored, err)
	}

	h.in.send(`{"id":"g1","type":"get_state"}`)
	recs = h.waitID("g1")
	state := findResponse(recs, "g1")["data"].(map[string]any)
	if state["session_id"] != sessionID || state["title"] != stored.Title || state["is_streaming"] != false {
		t.Errorf("get_state после prompt = %#v", state)
	}

	h.in.send(`{"id":"p2","type":"prompt","message":"follow-up question"}`)
	recs = h.waitID("p2")
	resp = findResponse(recs, "p2")
	if resp["success"] != true {
		t.Fatalf("второй prompt failed: %#v", resp)
	}
	if data := resp["data"].(map[string]any); data["session_id"] != sessionID {
		t.Errorf("второй prompt должен продолжать сессию: %#v", data)
	}
	tasks, _ = store.ListTasks()
	if len(tasks) != 1 {
		t.Errorf("второй prompt не должен создавать новую задачу: %d", len(tasks))
	}
	mu.Lock()
	gotCalls := calls
	gotCounts := append([]int(nil), messageCounts...)
	mu.Unlock()
	if gotCalls != 2 {
		t.Errorf("LLM вызовов = %d, ожидалось 2", gotCalls)
	}
	if len(gotCounts) == 2 && gotCounts[1] <= gotCounts[0] {
		t.Errorf("история сессии не передана во второй вызов: %v", gotCounts)
	}

	// stdin EOF в простое → выход 0
	h.in.close()
	if code := h.waitExit(); code != 0 {
		t.Errorf("EOF exit = %d", code)
	}
}

func TestRPCBusyAbortAndShutdown(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		// Клиент отменяет запрос по ctx (abort/shutdown) и получает ошибку сам;
		// серверный обработчик отпускается при завершении теста.
		<-release
	}))
	defer srv.Close()
	defer close(release)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(`{"id":"p1","type":"prompt","message":"slow task"}`)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("LLM не получил запрос\nstdout:\n%s\nstderr:\n%s", h.out.String(), h.errOut.String())
	}

	h.in.send(`{"id":"p2","type":"prompt","message":"while busy"}`)
	recs := h.waitID("p2")
	if resp := findResponse(recs, "p2"); resp["success"] != false || resp["error"] != "busy" {
		t.Fatalf("второй prompt при активном ходе = %#v", resp)
	}

	h.in.send(`{"id":"g1","type":"get_state"}`)
	recs = h.waitID("g1")
	if data := findResponse(recs, "g1")["data"].(map[string]any); data["is_streaming"] != true {
		t.Errorf("get_state во время хода: %#v", data)
	}

	h.in.send(`{"id":"a1","type":"abort"}`)
	recs = h.waitID("a1")
	if resp := findResponse(recs, "a1"); resp["success"] != true {
		t.Errorf("abort response = %#v", resp)
	}
	recs = h.waitID("p1")
	if resp := findResponse(recs, "p1"); resp["success"] != false || resp["error"] == "" {
		t.Errorf("прерванный prompt response = %#v", resp)
	}

	h.in.send(`{"id":"g2","type":"get_state"}`)
	recs = h.waitID("g2")
	if data := findResponse(recs, "g2")["data"].(map[string]any); data["is_streaming"] != false {
		t.Errorf("get_state после abort: %#v", data)
	}

	h.in.send(`{"id":"p3","type":"prompt","message":"slow again"}`)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("второй медленный запрос не начался")
	}
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	recs = h.waitID("s1")
	if resp := findResponse(recs, "s1"); resp["success"] != true {
		t.Errorf("shutdown response = %#v", resp)
	}
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
	// Активный ход отменяется при shutdown и получает ответ раньше shutdown response.
	if recs := h.records(); findResponse(recs, "p3") == nil {
		t.Errorf("нет ответа на отменённый p3:\n%s", h.out.String())
	}
}

func TestRPCAbortUnblocksPipelinedPrompt(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	var slow atomic.Bool
	slow.Store(true)
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		if slow.Load() {
			<-release
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"fast answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()
	defer close(release)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(`{"id":"p1","type":"prompt","message":"slow task"}`)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("LLM не получил запрос\nstdout:\n%s\nstderr:\n%s", h.out.String(), h.errOut.String())
	}
	slow.Store(false)
	// abort и следующий prompt отправляются подряд (pipelined): следующий prompt
	// должен быть принят (не busy), а abort-ответ — после ответа p1.
	h.in.send(`{"id":"a1","type":"abort"}`)
	h.in.send(`{"id":"p2","type":"prompt","message":"next task"}`)

	recs := h.waitID("p2")
	respP2 := findResponse(recs, "p2")
	if respP2["success"] != true {
		t.Fatalf("prompt после abort отклонён: %#v\n%s", respP2, h.out.String())
	}
	respA1 := findResponse(recs, "a1")
	if respA1 == nil || respA1["success"] != true {
		t.Fatalf("abort response = %#v", respA1)
	}
	respP1 := findResponse(recs, "p1")
	if respP1 == nil || respP1["success"] != false || respP1["error"] == "" {
		t.Fatalf("прерванный p1 response = %#v", respP1)
	}
	for _, rec := range recs {
		if rec["type"] == "response" && rec["command"] == "prompt" && rec["success"] == false && rec["error"] == "busy" {
			t.Errorf("получен busy после abort: %#v", rec)
		}
	}
	iP1, iA1, iP2 := responseIndex(recs, "p1"), responseIndex(recs, "a1"), responseIndex(recs, "p2")
	if !(iP1 >= 0 && iP1 < iA1 && iA1 < iP2) {
		t.Errorf("порядок ответов p1=%d a1=%d p2=%d (ожидалось p1 < abort < p2)\n%s", iP1, iA1, iP2, h.out.String())
	}
	if data := respP2["data"].(map[string]any); data["session_id"] == "" {
		t.Errorf("p2 data без session_id: %#v", data)
	}

	h.in.send(`{"id":"g1","type":"get_state"}`)
	recs = h.waitID("g1")
	state := findResponse(recs, "g1")["data"].(map[string]any)
	if state["is_streaming"] != false {
		t.Errorf("get_state после abort: %#v", state)
	}
	if state["session_id"] != respP2["data"].(map[string]any)["session_id"] {
		t.Errorf("get_state session_id = %v, p2 = %#v", state["session_id"], respP2["data"])
	}

	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCSessionReuseOverridesAndRoleRejection(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	startFakeLLM(t, "continued answer")
	store := storage.New(dataDir)
	sess, err := store.CreateSession("Existing", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}

	// --model/--provider применяются к primary-роли и видны в get_state.
	h1 := startRPCHarness(t, settingsDir, []string{"--session", sess.ID, "--model", "custom-model", "--provider", "anthropic"})
	h1.in.send(`{"id":"g1","type":"get_state"}`)
	recs := h1.waitID("g1")
	data := findResponse(recs, "g1")["data"].(map[string]any)
	if data["session_id"] != sess.ID || data["title"] != "Existing" || data["model"] != "custom-model" || data["provider"] != "anthropic" || data["is_streaming"] != false {
		t.Errorf("get_state с --session/--model/--provider = %#v", data)
	}
	h1.in.send(`{"id":"s1","type":"shutdown"}`)
	h1.waitID("s1")
	if code := h1.waitExit(); code != 0 {
		t.Errorf("harness1 exit = %d", code)
	}

	// prompt продолжает переданную --session сессию и связывает её с задачей.
	h2 := startRPCHarness(t, settingsDir, []string{"--session", sess.ID, "--model", "custom-model"})
	h2.in.send(rpcLine(t, map[string]any{"id": "p1", "type": "prompt", "message": "continue existing"}))
	recs = h2.waitID("p1")
	resp := findResponse(recs, "p1")
	if resp["success"] != true {
		t.Fatalf("prompt с --session failed: %#v\n%s", resp, h2.out.String())
	}
	if sid := resp["data"].(map[string]any)["session_id"]; sid != sess.ID {
		t.Errorf("prompt session_id = %v, ожидалось %s", sid, sess.ID)
	}
	tasks, err := store.ListTasks()
	if err != nil || len(tasks) != 1 || len(tasks[0].SessionIDs) != 1 || tasks[0].SessionIDs[0] != sess.ID {
		t.Errorf("задача после prompt с --session = %+v, %v", tasks, err)
	}
	if reloaded, _ := store.GetSession(sess.ID); reloaded == nil || reloaded.TaskID == "" {
		t.Errorf("session.TaskID не обновлён: %+v", reloaded)
	}
	h2.in.send(`{"id":"g2","type":"get_state"}`)
	recs = h2.waitID("g2")
	if data := findResponse(recs, "g2")["data"].(map[string]any); data["session_id"] != sess.ID || data["model"] != "custom-model" || data["is_streaming"] != false {
		t.Errorf("get_state после prompt = %#v", data)
	}
	h2.in.send(`{"id":"s2","type":"shutdown"}`)
	h2.waitID("s2")
	if code := h2.waitExit(); code != 0 {
		t.Errorf("harness2 exit = %d", code)
	}

	// Сессия чужой роли отклоняется на старте.
	workerSess, err := store.CreateSession("Worker session", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	errOut := &syncBuffer{}
	code := runRPCWith([]string{"--session", workerSess.ID}, "", settingsDir, strings.NewReader(""), out, errOut)
	if code != 1 {
		t.Errorf("--session чужой роли: exit = %d, ожидалось 1", code)
	}
	if out.String() != "" {
		t.Errorf("при ошибке старта stdout должен быть пуст: %q", out.String())
	}
	if !strings.Contains(errOut.String(), "belongs to role") {
		t.Errorf("stderr без ошибки роли: %q", errOut.String())
	}
	// Несуществующая --session — тоже ошибка старта.
	code = runRPCWith([]string{"--session", "no-such-session"}, "", settingsDir, strings.NewReader(""), out, errOut)
	if code != 1 {
		t.Errorf("--session missing: exit = %d, ожидалось 1", code)
	}
}

// rpcDBValue читает значение ключа из SQLite-базы настроек.
func rpcDBValue(t *testing.T, settingsDir, key string) (string, bool) {
	t.Helper()
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		t.Fatalf("settings.Open: %v", err)
	}
	defer db.Close()
	value, ok, err := db.Get(key)
	if err != nil {
		t.Fatalf("settings.Get(%s): %v", key, err)
	}
	return value, ok
}

func TestRPCSetModelAndThinkingLevel(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	srv := startFakeLLM(t, "answer")
	t.Setenv("ARES_MODEL", "test-model")
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_PROVIDER", "openai")
	t.Setenv("ARES_REASONING_EFFORT", "")
	store := storage.New(dataDir)

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(`{"id":"n1","type":"new_session","title":"Settings"}`)
	recs := h.waitID("n1")
	sessionID, _ := findResponse(recs, "n1")["data"].(map[string]any)["session_id"].(string)
	if sessionID == "" {
		t.Fatalf("new_session failed: %#v", recs)
	}

	// set_model: только модель; глобальные настройки + model_change в активной сессии.
	h.in.send(`{"id":"m1","type":"set_model","model":"  new-model  "}`)
	recs = h.waitID("m1")
	resp := findResponse(recs, "m1")
	if resp["success"] != true {
		t.Fatalf("set_model m1 failed: %#v", resp)
	}
	data := resp["data"].(map[string]any)
	if data["provider"] != "openai" || data["model"] != "new-model" || data["base_url"] != srv.URL || data["session_entry"] != true {
		t.Errorf("set_model m1 data = %#v", data)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_MODEL"); !ok || v != "new-model" {
		t.Errorf("DB ARES_MODEL = %q (%v), want new-model", v, ok)
	}
	entries, err := store.GetEntries(sessionID)
	if err != nil || len(entries) == 0 {
		t.Fatalf("entries after model_change: %+v, %v", entries, err)
	}
	last := entries[len(entries)-1]
	if last.Kind != "model_change" || last.Provider != "openai" || last.Model != "new-model" || last.BaseURL != srv.URL {
		t.Errorf("model_change entry = %+v", last)
	}

	// set_model: provider + base_url с userinfo (маскируется в ответе), хвостовой слэш убирается.
	h.in.send(`{"id":"m2","type":"set_model","model":"m2-model","provider":" Anthropic ","base_url":"https://user:topsecret@example.com/v1/"}`)
	recs = h.waitID("m2")
	resp = findResponse(recs, "m2")
	if resp["success"] != true {
		t.Fatalf("set_model m2 failed: %#v", resp)
	}
	data = resp["data"].(map[string]any)
	if data["provider"] != "anthropic" || data["model"] != "m2-model" || data["base_url"] != "https://***@example.com/v1" || data["session_entry"] != true {
		t.Errorf("set_model m2 data = %#v", data)
	}
	if strings.Contains(h.out.String(), "topsecret") {
		t.Errorf("секрет base_url попал в stdout RPC:\n%s", h.out.String())
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_PROVIDER"); !ok || v != "anthropic" {
		t.Errorf("DB ARES_PROVIDER = %q (%v)", v, ok)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_BASE_URL"); !ok || v != "https://user:topsecret@example.com/v1" {
		t.Errorf("DB ARES_BASE_URL = %q (%v)", v, ok)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_MODEL"); !ok || v != "m2-model" {
		t.Errorf("DB ARES_MODEL = %q (%v)", v, ok)
	}

	// set_model: пустой base_url удаляет ключ; дефолт провайдера anthropic — api.anthropic.com
	// (а не Config.BaseURL с deepseek).
	h.in.send(`{"id":"m3","type":"set_model","model":"m3-model","base_url":""}`)
	recs = h.waitID("m3")
	resp = findResponse(recs, "m3")
	if resp["success"] != true {
		t.Fatalf("set_model m3 failed: %#v", resp)
	}
	data = resp["data"].(map[string]any)
	if data["provider"] != "anthropic" || data["model"] != "m3-model" || data["base_url"] != "https://api.anthropic.com" {
		t.Errorf("set_model m3 data = %#v", data)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_BASE_URL"); ok {
		t.Errorf("DB ARES_BASE_URL not deleted: %q", v)
	}
	entries, _ = store.GetEntries(sessionID)
	if last := entries[len(entries)-1]; last.Kind != "model_change" || last.Provider != "anthropic" || last.Model != "m3-model" || last.BaseURL != "https://api.anthropic.com" {
		t.Errorf("model_change entry after base_url reset = %+v", last)
	}

	// невалидные значения set_model
	invalidModels := []struct{ id, line string }{
		{"bad1", `{"id":"bad1","type":"set_model","model":"   "}`},
		{"bad2", `{"id":"bad2","type":"set_model","model":"ok","provider":"bogus"}`},
		{"bad3", `{"id":"bad3","type":"set_model","model":"ok","provider":""}`},
		{"bad4", `{"id":"bad4","type":"set_model","model":"ok","base_url":"ftp://example.com"}`},
		{"bad5", `{"id":"bad5","type":"set_model","model":"ok","base_url":"https://"}`},
	}
	for _, tc := range invalidModels {
		h.in.send(tc.line)
		resp := findResponse(h.waitID(tc.id), tc.id)
		if resp["success"] != false || resp["error"] == "" {
			t.Errorf("%s: expected error, got %#v", tc.id, resp)
		}
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_MODEL"); !ok || v != "m3-model" {
		t.Errorf("невалидные set_model изменили ARES_MODEL: %q (%v)", v, ok)
	}

	// get_state: существующие поля + reasoning_effort.
	h.in.send(`{"id":"g1","type":"get_state"}`)
	state := findResponse(h.waitID("g1"), "g1")["data"].(map[string]any)
	if state["session_id"] != sessionID || state["title"] != "Settings" || state["model"] != "m3-model" || state["provider"] != "anthropic" || state["is_streaming"] != false || state["reasoning_effort"] != "" {
		t.Errorf("get_state = %#v", state)
	}

	// set_thinking_level: high задаёт ключ и пишет thinking_level_change.
	h.in.send(`{"id":"t1","type":"set_thinking_level","level":" HIGH "}`)
	recs = h.waitID("t1")
	resp = findResponse(recs, "t1")
	if resp["success"] != true {
		t.Fatalf("set_thinking_level t1 failed: %#v", resp)
	}
	data = resp["data"].(map[string]any)
	if data["level"] != "high" || data["session_entry"] != true {
		t.Errorf("set_thinking_level t1 data = %#v", data)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_REASONING_EFFORT"); !ok || v != "high" {
		t.Errorf("DB ARES_REASONING_EFFORT = %q (%v)", v, ok)
	}
	entries, _ = store.GetEntries(sessionID)
	if last := entries[len(entries)-1]; last.Kind != "thinking_level_change" || last.Level != "high" {
		t.Errorf("thinking_level_change entry = %+v", last)
	}
	h.in.send(`{"id":"g2","type":"get_state"}`)
	if state := findResponse(h.waitID("g2"), "g2")["data"].(map[string]any); state["reasoning_effort"] != "high" {
		t.Errorf("get_state reasoning_effort = %v, want high", state["reasoning_effort"])
	}

	// xhigh: новый уровень принимается, пишет ключ и запись.
	h.in.send(`{"id":"tx","type":"set_thinking_level","level":" XHIGH "}`)
	resp = findResponse(h.waitID("tx"), "tx")
	if resp["success"] != true {
		t.Fatalf("set_thinking_level tx failed: %#v", resp)
	}
	if data = resp["data"].(map[string]any); data["level"] != "xhigh" || data["session_entry"] != true {
		t.Errorf("set_thinking_level tx data = %#v", data)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_REASONING_EFFORT"); !ok || v != "xhigh" {
		t.Errorf("DB ARES_REASONING_EFFORT = %q (%v), want xhigh", v, ok)
	}
	entries, _ = store.GetEntries(sessionID)
	if last := entries[len(entries)-1]; last.Kind != "thinking_level_change" || last.Level != "xhigh" {
		t.Errorf("thinking_level_change entry = %+v", last)
	}

	// off/none/unset/пусто удаляют ключ, уровень сессии "".
	for i, level := range []string{"off", "none", "unset", ""} {
		id := fmt.Sprintf("t-off-%d", i)
		h.in.send(rpcLine(t, map[string]any{"id": id, "type": "set_thinking_level", "level": level}))
		resp := findResponse(h.waitID(id), id)
		if resp["success"] != true {
			t.Fatalf("set_thinking_level %q failed: %#v", level, resp)
		}
		data = resp["data"].(map[string]any)
		if data["level"] != "" || data["session_entry"] != true {
			t.Errorf("set_thinking_level %q data = %#v", level, data)
		}
		if v, ok := rpcDBValue(t, settingsDir, "ARES_REASONING_EFFORT"); ok {
			t.Errorf("level %q: DB ARES_REASONING_EFFORT not deleted: %q", level, v)
		}
		entries, _ = store.GetEntries(sessionID)
		if last := entries[len(entries)-1]; last.Kind != "thinking_level_change" || last.Level != "" {
			t.Errorf("level %q: entry = %+v", level, last)
		}
	}

	// невалидный уровень
	h.in.send(`{"id":"tbad","type":"set_thinking_level","level":"extreme"}`)
	if resp := findResponse(h.waitID("tbad"), "tbad"); resp["success"] != false || resp["error"] == "" {
		t.Errorf("invalid level response = %#v", resp)
	}

	// Ошибка записи model_change (сессии больше нет) → success:false, но глобальная настройка сохранена.
	for _, name := range []string{sessionID + ".json", sessionID + ".jsonl", sessionID + ".usage.jsonl"} {
		_ = os.Remove(filepath.Join(dataDir, "sessions", name))
	}
	h.in.send(`{"id":"mfail","type":"set_model","model":"persisted-model"}`)
	if resp := findResponse(h.waitID("mfail"), "mfail"); resp["success"] != false || resp["error"] == "" {
		t.Errorf("set_model with missing session = %#v", resp)
	}
	if v, ok := rpcDBValue(t, settingsDir, "ARES_MODEL"); !ok || v != "persisted-model" {
		t.Errorf("DB ARES_MODEL after failed session entry = %q (%v)", v, ok)
	}

	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}

	// Без активной сессии: настройки применяются глобально, session_entry=false.
	h2 := startRPCHarness(t, settingsDir, nil)
	h2.in.send(`{"id":"m4","type":"set_model","model":"global-model"}`)
	resp = findResponse(h2.waitID("m4"), "m4")
	if resp["success"] != true {
		t.Fatalf("set_model without session failed: %#v", resp)
	}
	data = resp["data"].(map[string]any)
	if data["session_entry"] != false || data["model"] != "global-model" {
		t.Errorf("set_model without session data = %#v", data)
	}
	h2.in.send(`{"id":"t5","type":"set_thinking_level","level":"low"}`)
	resp = findResponse(h2.waitID("t5"), "t5")
	if resp["success"] != true || resp["data"].(map[string]any)["session_entry"] != false || resp["data"].(map[string]any)["level"] != "low" {
		t.Errorf("set_thinking_level without session = %#v", resp)
	}
	h2.in.send(`{"id":"s2","type":"shutdown"}`)
	h2.waitID("s2")
	if code := h2.waitExit(); code != 0 {
		t.Errorf("harness2 exit = %d", code)
	}
}

func TestRPCSetModelProviderDefaultBaseURL(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	t.Setenv("ARES_PROVIDER", "anthropic")
	t.Setenv("ARES_BASE_URL", "")
	t.Setenv("ARES_MODEL", "")
	store := storage.New(dataDir)

	h := startRPCHarness(t, settingsDir, nil)
	h.in.send(`{"id":"n1","type":"new_session"}`)
	sessionID, _ := findResponse(h.waitID("n1"), "n1")["data"].(map[string]any)["session_id"].(string)
	if sessionID == "" {
		t.Fatal("new_session failed")
	}

	// Без ARES_BASE_URL действует дефолт провайдера anthropic, а не deepseek.
	h.in.send(`{"id":"m1","type":"set_model","model":"claude-sonnet-4-5"}`)
	resp := findResponse(h.waitID("m1"), "m1")
	if resp["success"] != true {
		t.Fatalf("set_model failed: %#v", resp)
	}
	data := resp["data"].(map[string]any)
	if data["provider"] != "anthropic" || data["model"] != "claude-sonnet-4-5" || data["base_url"] != "https://api.anthropic.com" || data["session_entry"] != true {
		t.Errorf("set_model anthropic default data = %#v", data)
	}
	entries, err := store.GetEntries(sessionID)
	if err != nil || len(entries) == 0 {
		t.Fatalf("entries: %+v, %v", entries, err)
	}
	last := entries[len(entries)-1]
	if last.Kind != "model_change" || last.Provider != "anthropic" || last.Model != "claude-sonnet-4-5" || last.BaseURL != "https://api.anthropic.com" {
		t.Errorf("model_change entry = %+v", last)
	}

	// Очистка base_url сохраняет дефолт anthropic.
	h.in.send(`{"id":"m2","type":"set_model","model":"claude-sonnet-4-5","base_url":""}`)
	resp = findResponse(h.waitID("m2"), "m2")
	if resp["success"] != true {
		t.Fatalf("set_model clear base_url failed: %#v", resp)
	}
	data = resp["data"].(map[string]any)
	if data["provider"] != "anthropic" || data["base_url"] != "https://api.anthropic.com" {
		t.Errorf("set_model clear base_url data = %#v", data)
	}
	entries, _ = store.GetEntries(sessionID)
	if last := entries[len(entries)-1]; last.Kind != "model_change" || last.Provider != "anthropic" || last.BaseURL != "https://api.anthropic.com" {
		t.Errorf("model_change entry after clear = %+v", last)
	}

	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCSetModelRoleBaseURL(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	t.Setenv("ARES_PROVIDER", "anthropic")
	t.Setenv("ARES_BASE_URL", "")
	t.Setenv("ARES_ORCHESTRATOR_SMART_BASE_URL", "https://role.example.com/v1/")
	t.Setenv("ARES_MODEL", "")
	store := storage.New(dataDir)

	h := startRPCHarness(t, settingsDir, nil)
	h.in.send(`{"id":"n1","type":"new_session"}`)
	sessionID, _ := findResponse(h.waitID("n1"), "n1")["data"].(map[string]any)["session_id"].(string)
	if sessionID == "" {
		t.Fatal("new_session failed")
	}
	h.in.send(`{"id":"m1","type":"set_model","model":"role-model"}`)
	resp := findResponse(h.waitID("m1"), "m1")
	if resp["success"] != true {
		t.Fatalf("set_model failed: %#v", resp)
	}
	data := resp["data"].(map[string]any)
	if data["provider"] != "anthropic" || data["base_url"] != "https://role.example.com/v1" || data["session_entry"] != true {
		t.Errorf("set_model role base_url data = %#v", data)
	}
	entries, err := store.GetEntries(sessionID)
	if err != nil || len(entries) == 0 {
		t.Fatalf("entries: %+v, %v", entries, err)
	}
	if last := entries[len(entries)-1]; last.Kind != "model_change" || last.Provider != "anthropic" || last.Model != "role-model" || last.BaseURL != "https://role.example.com/v1" {
		t.Errorf("model_change entry = %+v", last)
	}
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCSetModelAppliesToNextPrompt(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	t.Setenv("ARES_MODEL_CONTEXT_DETECT", "0") // изоляция от GET <base>/models
	startFakeLLM(t, "old answer")
	var mu sync.Mutex
	var gotModels []string
	newSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		gotModels = append(gotModels, body.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"new answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(newSrv.Close)

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(rpcLine(t, map[string]any{"id": "m1", "type": "set_model", "model": "next-model", "provider": "openai", "base_url": newSrv.URL}))
	if resp := findResponse(h.waitID("m1"), "m1"); resp["success"] != true {
		t.Fatalf("set_model failed: %#v", resp)
	}
	h.in.send(`{"id":"p1","type":"prompt","message":"use new model"}`)
	recs := h.waitID("p1")
	if resp := findResponse(recs, "p1"); resp["success"] != true {
		t.Fatalf("prompt after set_model failed: %#v\n%s", resp, h.out.String())
	}
	sawText := false
	for _, rec := range recs {
		if rec["type"] == "assistant_text" && rec["text"] == "new answer" {
			sawText = true
		}
	}
	if !sawText {
		t.Errorf("ответ нового base_url не получен:\n%s", h.out.String())
	}
	mu.Lock()
	models := append([]string(nil), gotModels...)
	mu.Unlock()
	if len(models) != 1 || models[0] != "next-model" {
		t.Errorf("new base_url models = %v, want [next-model]", models)
	}
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCNewCommandsBusyWhileStreaming(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
	}))
	defer srv.Close()
	defer close(release)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(`{"id":"p1","type":"prompt","message":"slow task"}`)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("LLM не получил запрос\nstdout:\n%s\nstderr:\n%s", h.out.String(), h.errOut.String())
	}
	busyLines := []struct{ id, line string }{
		{"b1", `{"id":"b1","type":"set_model","model":"x"}`},
		{"b2", `{"id":"b2","type":"set_thinking_level","level":"low"}`},
		{"b3", `{"id":"b3","type":"compact"}`},
		{"b4", `{"id":"b4","type":"clone"}`},
		{"b5", `{"id":"b5","type":"fork","entry_id":"e1"}`},
	}
	for _, tc := range busyLines {
		h.in.send(tc.line)
	}
	for _, tc := range busyLines {
		resp := findResponse(h.waitID(tc.id), tc.id)
		if resp["success"] != false || resp["error"] != "busy" {
			t.Errorf("%s while streaming = %#v, want busy", tc.id, resp)
		}
	}
	// get_state и get_messages во время хода разрешены.
	h.in.send(`{"id":"g1","type":"get_state"}`)
	if state := findResponse(h.waitID("g1"), "g1")["data"].(map[string]any); state["is_streaming"] != true {
		t.Errorf("get_state while streaming = %#v", state)
	}
	h.in.send(`{"id":"gm","type":"get_messages"}`)
	resp := findResponse(h.waitID("gm"), "gm")
	if resp["success"] != true {
		t.Errorf("get_messages while streaming = %#v", resp)
	}
	if _, ok := resp["data"].(map[string]any)["messages"].([]any); !ok {
		t.Errorf("get_messages messages not an array: %#v", resp["data"])
	}

	h.in.send(`{"id":"a1","type":"abort"}`)
	h.waitID("a1")
	h.waitID("p1")
	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}
}

func TestRPCCompactMessagesCloneFork(t *testing.T) {
	_, settingsDir, dataDir := setupAutomationTest(t)
	t.Setenv("ARES_COMPACT_KEEP_TOKENS", "1")
	startFakeLLM(t, "fake answer")
	store := storage.New(dataDir)

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	// Без активной сессии новые команды возвращают ошибку.
	for _, tc := range []struct{ id, line string }{
		{"e1", `{"id":"e1","type":"compact"}`},
		{"e2", `{"id":"e2","type":"clone"}`},
		{"e3", `{"id":"e3","type":"fork","entry_id":"x"}`},
		{"e4", `{"id":"e4","type":"get_messages"}`},
	} {
		h.in.send(tc.line)
		resp := findResponse(h.waitID(tc.id), tc.id)
		if resp["success"] != false || resp["error"] == "" {
			t.Errorf("%s without session = %#v", tc.id, resp)
		}
	}

	// Два хода prompt → 4 сообщения в сессии.
	h.in.send(`{"id":"p1","type":"prompt","message":"first question"}`)
	resp := findResponse(h.waitID("p1"), "p1")
	if resp["success"] != true {
		t.Fatalf("prompt p1 failed: %#v\n%s", resp, h.out.String())
	}
	sessionID, _ := resp["data"].(map[string]any)["session_id"].(string)
	h.in.send(`{"id":"p2","type":"prompt","message":"second question"}`)
	if resp := findResponse(h.waitID("p2"), "p2"); resp["success"] != true {
		t.Fatalf("prompt p2 failed: %#v", resp)
	}

	// get_messages: текущая сессия.
	h.in.send(`{"id":"g1","type":"get_messages"}`)
	data := findResponse(h.waitID("g1"), "g1")["data"].(map[string]any)
	if data["session_id"] != sessionID {
		t.Errorf("get_messages session_id = %v, want %s", data["session_id"], sessionID)
	}
	msgs, ok := data["messages"].([]any)
	if !ok || len(msgs) != 4 {
		t.Errorf("get_messages messages = %#v, want 4", data["messages"])
	}

	// get_messages: явная другая сессия.
	other, err := store.CreateSession("Other", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(other.ID, llm.Message{Role: "user", Content: "other message"}); err != nil {
		t.Fatal(err)
	}
	h.in.send(rpcLine(t, map[string]any{"id": "g2", "type": "get_messages", "session_id": other.ID}))
	data = findResponse(h.waitID("g2"), "g2")["data"].(map[string]any)
	if data["session_id"] != other.ID {
		t.Errorf("get_messages explicit session_id = %v", data["session_id"])
	}
	msgs, ok = data["messages"].([]any)
	if !ok || len(msgs) != 1 {
		t.Fatalf("explicit messages = %#v", data["messages"])
	}
	if first, _ := msgs[0].(map[string]any); first["role"] != "user" || first["content"] != "other message" {
		t.Errorf("explicit message = %#v", msgs[0])
	}
	// get_messages: неизвестная сессия.
	h.in.send(`{"id":"g3","type":"get_messages","session_id":"missing-session"}`)
	if resp := findResponse(h.waitID("g3"), "g3"); resp["success"] != false || resp["error"] == "" {
		t.Errorf("get_messages missing = %#v", resp)
	}

	// compact: синхронное сжатие с фейковым LLM-резюме.
	h.in.send(`{"id":"c1","type":"compact","instructions":"keep key facts"}`)
	resp = findResponse(h.waitID("c1"), "c1")
	if resp["success"] != true {
		t.Fatalf("compact failed: %#v\n%s", resp, h.out.String())
	}
	cdata := resp["data"].(map[string]any)
	if cdata["summary"] != "fake answer" {
		t.Errorf("compact summary = %v, want fake answer", cdata["summary"])
	}
	firstKept, _ := cdata["first_kept_id"].(string)
	removed, _ := cdata["removed_messages"].(float64)
	kept, _ := cdata["kept_messages"].(float64)
	before, _ := cdata["tokens_before"].(float64)
	after, _ := cdata["tokens_after"].(float64)
	if firstKept == "" || removed < 1 || kept < 1 || before <= after {
		t.Errorf("compact data = %#v", cdata)
	}
	entries, err := store.GetEntries(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	compactions := 0
	for _, e := range entries {
		if e.Kind == "compaction" {
			compactions++
		}
	}
	if compactions != 1 {
		t.Errorf("compaction entries = %d, want 1", compactions)
	}

	// clone: новый текущий id, заголовок с " (clone)", без задачи/родителя.
	h.in.send(`{"id":"cl1","type":"clone"}`)
	resp = findResponse(h.waitID("cl1"), "cl1")
	if resp["success"] != true {
		t.Fatalf("clone failed: %#v", resp)
	}
	cldata := resp["data"].(map[string]any)
	cloneID, _ := cldata["session_id"].(string)
	if cloneID == "" || cloneID == sessionID {
		t.Fatalf("clone session_id = %q (source %s)", cloneID, sessionID)
	}
	orig, _ := store.GetSession(sessionID)
	if orig == nil || cldata["title"] != orig.Title+" (clone)" {
		t.Errorf("clone title = %v, want %q", cldata["title"], orig.Title+" (clone)")
	}
	cloned, err := store.GetSession(cloneID)
	if err != nil || cloned == nil || cloned.TaskID != "" || cloned.ParentSessionID != "" {
		t.Errorf("cloned session = %+v, %v", cloned, err)
	}
	h.in.send(`{"id":"g4","type":"get_state"}`)
	state := findResponse(h.waitID("g4"), "g4")["data"].(map[string]any)
	if state["session_id"] != cloneID {
		t.Errorf("get_state after clone = %#v", state)
	}
	if _, ok := state["reasoning_effort"]; !ok {
		t.Errorf("get_state missing reasoning_effort: %#v", state)
	}
	origMsgs, _ := store.GetMessages(sessionID)
	cloneMsgs, _ := store.GetMessages(cloneID)
	if len(cloneMsgs) != len(origMsgs) || len(cloneMsgs) == 0 {
		t.Errorf("clone messages = %d, orig = %d", len(cloneMsgs), len(origMsgs))
	}

	// fork: ветка до первой записи клона.
	entries, err = store.GetEntries(cloneID)
	if err != nil {
		t.Fatal(err)
	}
	firstEntryID := ""
	for _, e := range entries {
		if e.Kind == "message" {
			firstEntryID = e.ID
			break
		}
	}
	if firstEntryID == "" {
		t.Fatalf("no message entry in clone: %+v", entries)
	}
	h.in.send(rpcLine(t, map[string]any{"id": "f1", "type": "fork", "entry_id": firstEntryID}))
	resp = findResponse(h.waitID("f1"), "f1")
	if resp["success"] != true {
		t.Fatalf("fork failed: %#v", resp)
	}
	fdata := resp["data"].(map[string]any)
	forkID, _ := fdata["session_id"].(string)
	if forkID == "" || forkID == cloneID || forkID == sessionID {
		t.Fatalf("fork session_id = %q", forkID)
	}
	if fdata["title"] != cloned.Title+" (fork)" {
		t.Errorf("fork title = %v, want %q", fdata["title"], cloned.Title+" (fork)")
	}
	forkEntries, err := store.GetEntries(forkID)
	if err != nil || len(forkEntries) == 0 || forkEntries[len(forkEntries)-1].ID != firstEntryID {
		t.Errorf("fork entries = %+v, %v; want last=%s", forkEntries, err, firstEntryID)
	}
	h.in.send(`{"id":"g5","type":"get_state"}`)
	if state := findResponse(h.waitID("g5"), "g5")["data"].(map[string]any); state["session_id"] != forkID {
		t.Errorf("get_state after fork = %#v", state)
	}

	// fork: пустой entry_id и неизвестная запись — ошибки.
	h.in.send(`{"id":"f2","type":"fork"}`)
	if resp := findResponse(h.waitID("f2"), "f2"); resp["success"] != false || resp["error"] == "" {
		t.Errorf("fork without entry_id = %#v", resp)
	}
	h.in.send(`{"id":"f3","type":"fork","entry_id":"no-such-entry"}`)
	if resp := findResponse(h.waitID("f3"), "f3"); resp["success"] != false || resp["error"] != tr("rpc.error.entryNotFound", "no-such-entry") {
		t.Errorf("fork unknown entry = %#v, want %q", resp, tr("rpc.error.entryNotFound", "no-such-entry"))
	}

	h.in.send(`{"id":"s1","type":"shutdown"}`)
	h.waitID("s1")
	if code := h.waitExit(); code != 0 {
		t.Errorf("shutdown exit = %d", code)
	}

	// Клон/форк пустой сессии: локализованная EN-ошибка (без русского текста хранилища).
	emptySess, err := store.CreateSession("Empty", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	hEmpty := startRPCHarness(t, settingsDir, []string{"--session", emptySess.ID})
	hEmpty.in.send(`{"id":"ce","type":"clone"}`)
	if resp := findResponse(hEmpty.waitID("ce"), "ce"); resp["success"] != false || resp["error"] != tr("rpc.error.emptySession") {
		t.Errorf("clone empty session = %#v, want %q", resp, tr("rpc.error.emptySession"))
	}
	hEmpty.in.send(`{"id":"fe","type":"fork","entry_id":"x"}`)
	if resp := findResponse(hEmpty.waitID("fe"), "fe"); resp["success"] != false || resp["error"] != tr("rpc.error.emptySession") {
		t.Errorf("fork empty session = %#v, want %q", resp, tr("rpc.error.emptySession"))
	}
	hEmpty.in.send(`{"id":"se","type":"shutdown"}`)
	hEmpty.waitID("se")
	if code := hEmpty.waitExit(); code != 0 {
		t.Errorf("empty harness exit = %d", code)
	}
}

func TestRPCEOFWaitsForRunningTurn(t *testing.T) {
	_, settingsDir, _ := setupAutomationTest(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"late answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ARES_BASE_URL", srv.URL)
	t.Setenv("ARES_MODEL", "test-model")

	h := startRPCHarness(t, settingsDir, []string{"--workspace", t.TempDir()})
	h.in.send(`{"id":"p1","type":"prompt","message":"task before eof"}`)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("LLM не получил запрос")
	}
	h.in.close()
	select {
	case code := <-h.done:
		t.Fatalf("RPC завершился по EOF до окончания хода (exit %d)", code)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if code := h.waitExit(); code != 0 {
		t.Errorf("exit = %d", code)
	}
	recs := h.records()
	resp := findResponse(recs, "p1")
	if resp == nil || resp["success"] != true {
		t.Fatalf("нет успешного ответа p1 после EOF:\n%s", h.out.String())
	}
	sawText := false
	for _, rec := range recs {
		if rec["type"] == "assistant_text" && rec["text"] == "late answer" {
			sawText = true
		}
	}
	if !sawText {
		t.Errorf("событие assistant_text не получено:\n%s", h.out.String())
	}
}
