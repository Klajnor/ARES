package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	if err != nil || stored == nil || stored.Role != "orchestrator" || stored.Title != "My session" {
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
		if rec["type"] == "assistant_text" && rec["text"] == "answer 1" && rec["role"] == "orchestrator" {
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
	sess, err := store.CreateSession("Existing", "orchestrator", "")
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
