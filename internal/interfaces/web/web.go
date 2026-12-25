// Package web — локальный веб-интерфейс ARES: SPA (embed) + JSON API + SSE-чат.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/storage"
)

//go:embed static/*
var staticFS embed.FS

// maxTitleLen — максимальная длина заголовка сессии (в рунах).
const maxTitleLen = 200

// sessionTurn — мьютекс хода сессии со счётчиком ссылок (для безопасной очистки turnLocks).
type sessionTurn struct {
	mu   sync.Mutex
	refs int
}

// Server — HTTP-обработчик API и статики (статика только из embed, не с диска).
type Server struct {
	rt        *app.Runtime
	lang      string
	mu        sync.Mutex
	turnLocks map[string]*sessionTurn
}

// NewServer создаёт сервер для готового рантайма.
func NewServer(rt *app.Runtime) *Server {
	lang := i18n.Normalize(rt.Config.Lang)
	return &Server{rt: rt, lang: lang, turnLocks: map[string]*sessionTurn{}}
}

func (s *Server) tr(key string, args ...any) string {
	return i18n.T(s.lang, key, args...)
}

// acquireTurn сериализует ходы одной сессии; ссылка удерживается до releaseTurn,
// поэтому запись из turnLocks удаляется только когда ожидающих/активных ходов нет.
func (s *Server) acquireTurn(sessionID string) *sessionTurn {
	s.mu.Lock()
	turn := s.turnLocks[sessionID]
	if turn == nil {
		turn = &sessionTurn{}
		s.turnLocks[sessionID] = turn
	}
	turn.refs++
	s.mu.Unlock()
	turn.mu.Lock()
	return turn
}

func (s *Server) releaseTurn(sessionID string, turn *sessionTurn) {
	turn.mu.Unlock()
	s.mu.Lock()
	turn.refs--
	if turn.refs == 0 && s.turnLocks[sessionID] == turn {
		delete(s.turnLocks, sessionID)
	}
	s.mu.Unlock()
}

func (s *Server) methodNotAllowed(w http.ResponseWriter, allow string) {
	if allow != "" {
		w.Header().Set("Allow", allow)
	}
	s.writeError(w, http.StatusMethodNotAllowed, s.tr("web.error.methodNotAllowed"))
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": security.Redact(security.MaskURLs(message))})
}

func errorText(err error) string {
	return security.Redact(security.MaskURLs(err.Error()))
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request, name, contentType string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		s.methodNotAllowed(w, "GET, HEAD")
		return
	}
	data, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.notFound"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// Handler возвращает http.Handler для сервера (удобно для httptest).
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.serveHTTP)
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	// Security-заголовки для всех ответов (статика и API); SPA использует только внешние app.js/style.css.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	// Статика отдаётся только по точным путям из embed; никаких файлов с диска и path traversal.
	switch r.URL.Path {
	case "/":
		s.handleStatic(w, r, "index.html", "text/html; charset=utf-8")
		return
	case "/style.css":
		s.handleStatic(w, r, "style.css", "text/css; charset=utf-8")
		return
	case "/app.js":
		s.handleStatic(w, r, "app.js", "text/javascript; charset=utf-8")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		s.serveAPI(w, r)
		return
	}
	s.writeError(w, http.StatusNotFound, s.tr("web.error.notFound"))
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	return json.Unmarshal(data, dst)
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	method := r.Method
	switch {
	case path == "/api/health":
		if method != http.MethodGet {
			s.methodNotAllowed(w, "GET")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lang": s.lang})
	case path == "/api/sessions":
		switch method {
		case http.MethodGet:
			s.listSessions(w, r)
		case http.MethodPost:
			s.createSession(w, r)
		default:
			s.methodNotAllowed(w, "GET, POST")
		}
	case strings.HasPrefix(path, "/api/sessions/"):
		rest := strings.TrimPrefix(path, "/api/sessions/")
		parts := strings.Split(rest, "/")
		id := parts[0]
		if id == "" {
			s.writeError(w, http.StatusNotFound, s.tr("web.error.notFound"))
			return
		}
		if len(parts) == 1 {
			switch method {
			case http.MethodGet:
				s.getSession(w, id)
			case http.MethodPatch:
				s.renameSession(w, r, id)
			case http.MethodDelete:
				s.deleteSession(w, id)
			default:
				s.methodNotAllowed(w, "GET, PATCH, DELETE")
			}
			return
		}
		if len(parts) == 2 && parts[1] == "messages" {
			if method != http.MethodPost {
				s.methodNotAllowed(w, "POST")
				return
			}
			s.handleMessages(w, r, id)
			return
		}
		s.writeError(w, http.StatusNotFound, s.tr("web.error.notFound"))
	case path == "/api/knowledge":
		if method != http.MethodGet {
			s.methodNotAllowed(w, "GET")
			return
		}
		notes, err := knowledge.New(s.rt.Config.KnowledgeDir).List()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
			return
		}
		if notes == nil {
			notes = []knowledge.Meta{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"notes": notes})
	case strings.HasPrefix(path, "/api/knowledge/"):
		if method != http.MethodGet {
			s.methodNotAllowed(w, "GET")
			return
		}
		id := strings.TrimPrefix(path, "/api/knowledge/")
		if id == "" || strings.Contains(id, "/") {
			s.writeError(w, http.StatusNotFound, s.tr("web.error.noteNotFound"))
			return
		}
		note, err := knowledge.New(s.rt.Config.KnowledgeDir).Read(id)
		if err != nil || note == nil {
			s.writeError(w, http.StatusNotFound, s.tr("web.error.noteNotFound"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": note.ID, "title": note.Title, "tags": note.Tags,
			"created": note.Created, "updated": note.Updated, "content": note.Content,
		})
	case path == "/api/projects":
		if method != http.MethodGet {
			s.methodNotAllowed(w, "GET")
			return
		}
		projects, err := s.rt.Storage.ListProjects()
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": projects})
	case path == "/api/task":
		if method != http.MethodGet {
			s.methodNotAllowed(w, "GET")
			return
		}
		sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
		if sessionID == "" {
			s.writeError(w, http.StatusBadRequest, s.tr("web.error.sessionIDRequired"))
			return
		}
		session, err := s.rt.Storage.GetSession(sessionID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
			return
		}
		if session == nil {
			s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
			return
		}
		task, _, err := s.rt.Storage.TaskForSession(sessionID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
			return
		}
		projects := []storage.Project{}
		if task != nil {
			for _, name := range task.Projects {
				if p, err := s.rt.Storage.GetProject(name); err == nil && p != nil {
					projects = append(projects, *p)
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"task": task, "projects": projects})
	default:
		s.writeError(w, http.StatusNotFound, s.tr("web.error.notFound"))
	}
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := storage.SessionFilter{
		Workspace: strings.TrimSpace(q.Get("workspace")),
		Project:   strings.TrimSpace(q.Get("project")),
		Task:      strings.TrimSpace(q.Get("task")),
	}
	var sessions []storage.Session
	var err error
	if filter.Workspace != "" || filter.Project != "" || filter.Task != "" {
		sessions, err = s.rt.Storage.SearchSessions(filter)
	} else {
		sessions, err = s.rt.Storage.ListSessions()
	}
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	role := strings.TrimSpace(q.Get("role"))
	searchQ := strings.ToLower(strings.TrimSpace(q.Get("q")))
	filtered := make([]storage.Session, 0, len(sessions))
	for _, session := range sessions {
		if role != "" && session.Role != role {
			continue
		}
		if searchQ != "" && !s.sessionMatchesQuery(session, searchQ) {
			continue
		}
		filtered = append(filtered, session)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": filtered})
}

func (s *Server) sessionMatchesQuery(session storage.Session, lowerQuery string) bool {
	fields := []string{session.Title, session.ID, session.Project, session.TaskID}
	if task, _, err := s.rt.Storage.TaskForSession(session.ID); err == nil && task != nil {
		fields = append(fields, task.Title, task.SourceRef, task.Source)
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), lowerQuery) {
			return true
		}
	}
	return false
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeError(w, http.StatusRequestEntityTooLarge, s.tr("web.error.tooLarge"))
			return
		}
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.badJSON", errorText(err)))
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		if s.lang == i18n.LangRU {
			title = "Новая сессия"
		} else {
			title = "New session"
		}
	}
	title = security.Redact(title)
	if runes := []rune(title); len(runes) > maxTitleLen {
		title = strings.TrimSpace(string(runes[:maxTitleLen]))
	}
	session, err := s.rt.Storage.CreateSession(title, s.rt.Primary, "")
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if ws := strings.TrimSpace(s.rt.Workspace); ws != "" {
		if updated, wsErr := s.rt.Storage.SetSessionWorkspaces(session.ID, []string{ws}); wsErr == nil && updated != nil {
			session = *updated
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"session": session})
}

func (s *Server) renameSession(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Title string `json:"title"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeError(w, http.StatusRequestEntityTooLarge, s.tr("web.error.tooLarge"))
			return
		}
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.badJSON", errorText(err)))
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.titleRequired"))
		return
	}
	session, err := s.rt.Storage.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if session == nil {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
		return
	}
	title = security.Redact(title)
	if runes := []rune(title); len(runes) > maxTitleLen {
		title = strings.TrimSpace(string(runes[:maxTitleLen]))
	}
	if err := s.rt.Storage.RenameSession(id, title); err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	updated, err := s.rt.Storage.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if updated == nil {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": updated})
}

func (s *Server) getSession(w http.ResponseWriter, id string) {
	session, err := s.rt.Storage.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if session == nil {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
		return
	}
	messages, err := s.rt.Storage.GetMessages(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if messages == nil {
		messages = []llm.Message{}
	}
	task, _, _ := s.rt.Storage.TaskForSession(id)
	usage, _ := s.rt.Storage.UsageStats(id)
	effectiveProjects, _ := s.rt.Storage.EffectiveProjects(id)
	if effectiveProjects == nil {
		effectiveProjects = []string{}
	}
	effectiveWorkspaces, _ := s.rt.Storage.EffectiveWorkspaces(id)
	if effectiveWorkspaces == nil {
		effectiveWorkspaces = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session":              session,
		"messages":             messages,
		"task":                 task,
		"usage":                usage,
		"effective_projects":   effectiveProjects,
		"effective_workspaces": effectiveWorkspaces,
	})
}

func (s *Server) deleteSession(w http.ResponseWriter, id string) {
	deleted, err := s.rt.Storage.DeleteSession(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if !deleted {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": true})
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request, sessionID string) {
	store := s.rt.Storage
	session, err := store.GetSession(sessionID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if session == nil {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
		return
	}
	if session.Role != s.rt.Primary {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.sessionRole", session.Role, s.rt.Primary))
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeError(w, http.StatusRequestEntityTooLarge, s.tr("web.error.tooLarge"))
			return
		}
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.badJSON", errorText(err)))
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.textRequired"))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", "streaming is not supported"))
		return
	}

	// Обрыв клиента до получения блокировки не должен создавать сообщений/задач.
	if r.Context().Err() != nil {
		return
	}
	// Ход одной сессии сериализуется (история и задача не перемешиваются).
	turn := s.acquireTurn(sessionID)
	defer s.releaseTurn(sessionID, turn)

	// Пока ждали блокировку, клиент мог отключиться.
	if r.Context().Err() != nil {
		return
	}
	prep, err := s.rt.PrepareRun(sessionID, text, "manual", "", "", nil)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, errorText(err))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	sawDone, sawError := false, false
	primary := agent.RoleName(s.rt.Primary)
	emit := func(event agent.AgentEvent) {
		// Терминальные события учитываем только для собственного (primary) прогона,
		// а не для субагентов (иначе fallback ошибочно решит, что ход завершён).
		if event.Role == primary {
			if event.Type == agent.EventDone {
				sawDone = true
			}
			if event.Type == agent.EventError {
				sawError = true
			}
		}
		data, err := json.Marshal(event)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return
		}
		flusher.Flush()
	}

	system, err := s.rt.NewAgentSystem(emit)
	if err != nil {
		emit(agent.AgentEvent{Type: agent.EventError, Role: agent.RoleName(s.rt.Primary), Message: errorText(err)})
		return
	}
	// r.Context() отменяется при обрыве клиента — LLM-запрос и тулы отменяются, сервер продолжает работу.
	_, runErr := system.Run(r.Context(), agent.RoleName(s.rt.Primary), prep.Input, agent.RunOptions{SessionID: sessionID})
	if runErr != nil && !sawError && r.Context().Err() == nil {
		emit(agent.AgentEvent{Type: agent.EventError, Role: agent.RoleName(s.rt.Primary), Message: errorText(runErr)})
	}
	if !sawDone && !sawError && r.Context().Err() == nil {
		emit(agent.AgentEvent{Type: agent.EventError, Role: agent.RoleName(s.rt.Primary), Message: "turn finished without done/error"})
	}
}

// ListenOptions — параметры запуска веб-сервера.
type ListenOptions struct {
	Host     string
	Port     int // 0 = эфемерный порт; значение по умолчанию задаёт вызывающий (config.Port)
	Out      io.Writer
	OnListen func(baseURL string)
}

// Serve запускает HTTP-сервер и блокируется до отмены ctx (graceful shutdown) или ошибки сервера.
func Serve(ctx context.Context, rt *app.Runtime, opts ListenOptions) error {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		host = strings.TrimSpace(rt.Config.Host)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	lang := i18n.Normalize(rt.Config.Lang)
	addr := net.JoinHostPort(host, strconv.Itoa(opts.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return errors.New(i18n.T(lang, "web.error.listen", addr, errorText(err)))
	}
	baseURL := "http://" + ln.Addr().String()
	server := &http.Server{
		Handler:           NewServer(rt).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if opts.OnListen != nil {
		opts.OnListen(baseURL)
	}
	if opts.Out != nil {
		fmt.Fprintln(opts.Out, i18n.T(lang, "cli.web.url", baseURL))
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.Serve(ln) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		if opts.Out != nil {
			fmt.Fprintln(opts.Out, i18n.T(lang, "cli.web.stopped"))
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
