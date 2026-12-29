// Package web — локальный веб-интерфейс ARES: SPA (embed) + JSON API + SSE-чат.
package web

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/settings"
	"ares/internal/storage"
)

//go:embed static/*
var staticFS embed.FS

// maxTitleLen — максимальная длина заголовка сессии (в рунах).
const maxTitleLen = 200

// maxImagesBodyBytes — лимит тела /api/sessions/{id}/messages (4 изображения по 5 MiB в base64 + JSON).
const maxImagesBodyBytes = 32 << 20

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
	// settingsMu сериализует запись настроек web-сервером (POST /api/settings: PersistSettings +
	// записи в сессию) и учитывает активные ходы (activeTurns): при activeTurns > 0 POST
	// /api/settings отвечает 409 busy (исключение — self_config apply ВНУТРИ самого хода: он
	// вызывает Runtime.PersistSettings напрямую, не через web.settingsMu). Поэтому
	// консистентность полей Runtime (Env/Config/Roles/Primary) обеспечивает собственный
	// Runtime.settingsMu и снимок rt.SnapshotSettings(); web.settingsSnapshot()/snapshotLocked()
	// вызывают его под web.settingsMu. Порядок захвата: web.settingsMu → r.settingsMu (внутри
	// SnapshotSettings, лок r отпускается до возврата); Runtime никогда не берёт web.settingsMu
	// → цикла блокировок нет. GET /api/settings берёт только краткий снимок (разрешён во время
	// хода, ложного 409 нет); self лок не держится во время storage/FS-работы.
	settingsMu  sync.Mutex
	activeTurns int
	// bindLoopback — сервер слушает петлю: Host обязан быть loopback-именем (защита от DNS rebinding).
	// token — Bearer-токен для /api/* (пусто = без токена; на не-loopback бинде задаёт Serve).
	bindLoopback bool
	token        string
}

// beginTurn/endTurn учитывают активные ходы (вызываются из handleMessages).
func (s *Server) beginTurn() {
	s.settingsMu.Lock()
	s.activeTurns++
	s.settingsMu.Unlock()
}

func (s *Server) endTurn() {
	s.settingsMu.Lock()
	if s.activeTurns > 0 {
		s.activeTurns--
	}
	s.settingsMu.Unlock()
}

// NewServer создаёт сервер для готового рантайма.
func NewServer(rt *app.Runtime) *Server {
	lang := i18n.Normalize(rt.Config.Lang)
	return &Server{rt: rt, lang: lang, turnLocks: map[string]*sessionTurn{}, bindLoopback: true}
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

// tryAcquireTurn неблокирующе пытается взять лок хода сессии (для удаления сессии):
// если ход уже идёт (turn.mu занят), возвращает nil, false без ожидания. При неудаче
// ссылка refs откатывается и запись turnLocks удаляется, если других ссылок нет
// (под тем же s.mu, что и releaseTurn/acquireTurn).
func (s *Server) tryAcquireTurn(sessionID string) (*sessionTurn, bool) {
	s.mu.Lock()
	turn := s.turnLocks[sessionID]
	if turn == nil {
		turn = &sessionTurn{}
		s.turnLocks[sessionID] = turn
	}
	turn.refs++
	s.mu.Unlock()
	if !turn.mu.TryLock() {
		s.mu.Lock()
		turn.refs--
		if turn.refs == 0 && s.turnLocks[sessionID] == turn {
			delete(s.turnLocks, sessionID)
		}
		s.mu.Unlock()
		return nil, false
	}
	return turn, true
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
	if !s.checkRequestSecurity(w, r) {
		return
	}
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
	return decodeBodyLimit(w, r, dst, 1<<20)
}

func decodeBodyLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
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
		notes, err := knowledge.New(s.settingsSnapshot().cfg.KnowledgeDir).List()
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
		note, err := knowledge.New(s.settingsSnapshot().cfg.KnowledgeDir).Read(id)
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
	case path == "/api/settings":
		switch method {
		case http.MethodGet:
			s.getSettings(w)
		case http.MethodPost:
			s.updateSettings(w, r)
		default:
			s.methodNotAllowed(w, "GET, POST")
		}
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
	fields = append(fields, session.Projects...)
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
	snap := s.settingsSnapshot()
	session, err := s.rt.Storage.CreateSession(title, snap.primary, "")
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if ws := strings.TrimSpace(snap.workspace); ws != "" {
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
	messages = messagesForAPI(messages)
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

// messagesForAPI копирует сообщения для API без base64-данных изображений
// (остаются media_type, чтобы SPA мог показать маркер [image]); хранилище не меняется.
func messagesForAPI(messages []llm.Message) []llm.Message {
	out := make([]llm.Message, len(messages))
	copy(out, messages)
	for i := range out {
		if len(out[i].Images) == 0 {
			continue
		}
		imgs := make([]llm.Image, len(out[i].Images))
		copy(imgs, out[i].Images)
		for j := range imgs {
			imgs[j].Data = ""
		}
		out[i].Images = imgs
	}
	return out
}

func (s *Server) deleteSession(w http.ResponseWriter, id string) {
	// Удаление согласовано с активным ходом сессии: веб-лок хода (tryAcquireTurn) и
	// межпроцессный turn-lock хранилища удерживаются до конца удаления, поэтому новый ход
	// не начнётся между проверкой и DeleteSession. Порядок захвата: web turn → storage OS
	// turn-lock → (внутри DeleteSession) s.mu → storage.lock — тот же, что у handleMessages
	// (web turn → … → storage), дедлока нет.
	turn, ok := s.tryAcquireTurn(id)
	if !ok {
		s.writeError(w, http.StatusConflict, s.tr("web.error.turnActive"))
		return
	}
	defer s.releaseTurn(id, turn)

	session, err := s.rt.Storage.GetSession(id)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		return
	}
	if session == nil {
		s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
		return
	}
	releaseLock, err := s.rt.Storage.AcquireSessionTurnLock(id)
	if err != nil {
		if errors.Is(err, storage.ErrSessionBusy) {
			s.writeError(w, http.StatusConflict, s.tr("web.error.turnActive"))
		} else {
			s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
		}
		return
	}
	defer releaseLock()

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

// runtimeSnapshot — согласованный снимок изменяемых PersistSettings полей рантайма
// (берётся под web.settingsMu; поля Runtime копируются коротким снимком
// rt.SnapshotSettings() под собственным Runtime.settingsMu; сам лок не удерживается
// во время storage/FS-работы).
// roleProvider/roleBaseURL/roleModel — резолв primary-роли (дефолт провайдера/roles.json/роль-env),
// как в RPC set_model; fallback на глобальный Config.
type runtimeSnapshot struct {
	cfg          config.Config
	primary      string
	workspace    string
	roleProvider string
	roleBaseURL  string
	roleModel    string
	// env — новая map-копия rt.Env из Runtime.SnapshotSettings (Runtime.settingsMu):
	// PersistSettings/self_config apply мутируют r.Env под тем же Runtime.settingsMu,
	// поэтому снимок читается уже без гонок.
	env map[string]string
	// roles — указатель на сменяемый rt.Roles из Runtime.SnapshotSettings (PersistSettings/
	// RefreshProviderKeys заменяют указатель целиком, старый объект не мутируется).
	roles *roles.Config
}

func (s *Server) settingsSnapshot() runtimeSnapshot {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	return s.snapshotLocked()
}

// snapshotLocked — то же, но под уже взятым web.settingsMu.
// Внутри вызывается rt.SnapshotSettings() (берёт Runtime.settingsMu и сразу отпускает);
// порядок захвата всегда web.settingsMu → Runtime.settingsMu, обратного пути нет.
func (s *Server) snapshotLocked() runtimeSnapshot {
	rs := s.rt.SnapshotSettings()
	snap := runtimeSnapshot{
		cfg:          rs.Config,
		primary:      rs.Primary,
		workspace:    rs.Workspace,
		roleProvider: rs.Config.Provider,
		roleBaseURL:  rs.Config.BaseURL,
		roleModel:    rs.Config.Model,
		env:          rs.Env,
		roles:        rs.Roles,
	}
	if rs.Roles != nil {
		if pc := rs.Roles.PrimaryRole(); pc != nil {
			snap.roleProvider = pc.Provider
			snap.roleBaseURL = pc.BaseURL
			snap.roleModel = pc.Model
		}
	}
	return snap
}

func (s *Server) getSettings(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, s.settingsResponse(s.settingsSnapshot()))
}

// settingsResponse собирает ответ GET/POST /api/settings по снимку рантайма.
// Список провайдеров — как в TUI-пикере: без custom и без пустого BaseURL;
// APIKey никогда не отдаётся (только has_key), URL маскируются.
// preset_id — совпадение текущего эндпоинта с пресетом (MatchIn по резолвнутому primary-роли
// провайдеру/base URL; "" если не совпало).
func (s *Server) settingsResponse(snap runtimeSnapshot) map[string]any {
	cfg := snap.cfg
	list, err := providers.Load(s.rt.SettingsDir)
	modelsError := ""
	if err != nil {
		list = providers.Presets()
		modelsError = s.tr("web.error.modelsLoad", errorText(err))
	}
	presetID := ""
	if p, ok := providers.MatchIn(list, snap.roleProvider, snap.roleBaseURL); ok {
		presetID = p.ID
	}
	// Read-only: открываем базу только если файл уже существует (иначе не создаём ares.db).
	var keyDB *settings.DB
	if strings.TrimSpace(s.rt.SettingsDir) != "" {
		dbPath := config.SettingsDBPath(s.rt.SettingsDir)
		if _, statErr := os.Stat(dbPath); statErr == nil {
			if db, err := settings.Open(dbPath); err == nil {
				keyDB = db
				defer func() { _ = keyDB.Close() }()
			}
		}
	}
	outProviders := make([]map[string]any, 0, len(list))
	for _, p := range list {
		if p.ID == "custom" || strings.TrimSpace(p.BaseURL) == "" {
			continue
		}
		filtered := providers.FilterModels(cfg.ScopedModels, p.ID, p.Models)
		models := make([]map[string]string, 0, len(filtered))
		for _, m := range filtered {
			models = append(models, map[string]string{"id": m.ID, "desc": m.Desc})
		}
		hasKey := p.APIKey != ""
		if !hasKey {
			for _, name := range p.KeyEnvList() {
				v := snap.env[name]
				if strings.TrimSpace(v) == "" {
					v = os.Getenv(name)
				}
				if strings.TrimSpace(v) != "" {
					hasKey = true
					break
				}
			}
		}
		if !hasKey && keyDB != nil {
			if has, err := keyDB.HasProviderKeys(p.ID); err == nil && has {
				hasKey = true
			}
		}
		outProviders = append(outProviders, map[string]any{
			"id":            p.ID,
			"name":          p.Name,
			"api":           p.API,
			"base_url":      security.MaskURL(p.BaseURL),
			"default_model": p.DefaultModel,
			"needs_key":     p.NeedsKey,
			"has_key":       hasKey,
			"models":        models,
		})
	}
	resp := map[string]any{
		"provider":         cfg.Provider,
		"model":            cfg.Model,
		"base_url":         security.MaskURL(cfg.BaseURL),
		"reasoning_effort": cfg.ReasoningEffort,
		"primary":          snap.primary,
		"preset_id":        presetID,
		"providers":        outProviders,
	}
	if modelsError != "" {
		resp["models_error"] = modelsError
	}
	return resp
}

// findSettingsPreset ищет пресет в списке из models.json (при ошибке Load — встроенные) по
// правилам TUI-пикера: custom и провайдеры с пустым BaseURL пропускаются.
func (s *Server) findSettingsPreset(id string) (providers.Provider, bool) {
	list, err := providers.Load(s.rt.SettingsDir)
	if err != nil {
		list = providers.Presets()
	}
	for _, p := range list {
		if p.ID == "custom" || strings.TrimSpace(p.BaseURL) == "" {
			continue
		}
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	return providers.Provider{}, false
}

// validSettingsBaseURL проверяет http(s)-URL с хостом и убирает завершающие слэши.
func validSettingsBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// updateSettings — POST /api/settings: глобальные настройки (preset/provider/model/base_url/
// reasoning_effort/api_key) через Runtime.PersistSettings; при session_id дописывает
// model_change/thinking_level_change в активную ветку сессии (семантика как у RPC
// set_model/set_thinking_level). Отсутствующие поля не меняются (в т.ч. model: без него
// ARES_MODEL не пишется и модель сессии не фиксируется).
// preset задаёт дефолты provider/base_url (его API и BaseURL) — явные provider/base_url
// побеждают. api_key (непустой) сохраняется в provider_keys как "default" активный
// ключ текущего пресета (или "custom" для несовпавшего endpoint), "-" или пусто —
// очищает ключи провайдера; AI_API_KEY в settings не пишется.
// Порядок: decode → валидация всех полей (до блокировки) → проверка сессии → settingsMu
// (если activeTurns > 0 → 409 busy) → PersistSettings → записи в сессию → unlock → ответ.
// Ошибка записи в сессию после PersistSettings: 500, глобальные настройки уже сохранены (без отката).
func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Preset          *string `json:"preset"`
		Provider        *string `json:"provider"`
		Model           *string `json:"model"`
		BaseURL         *string `json:"base_url"`
		ReasoningEffort *string `json:"reasoning_effort"`
		APIKey          *string `json:"api_key"`
		SessionID       string  `json:"session_id"`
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
	if body.Preset == nil && body.Provider == nil && body.Model == nil && body.BaseURL == nil && body.ReasoningEffort == nil && body.APIKey == nil {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.noFields"))
		return
	}
	apiKeyProvided := body.APIKey != nil
	apiKey := ""
	if apiKeyProvided {
		apiKey = strings.TrimSpace(*body.APIKey)
	}
	model := ""
	if body.Model != nil {
		model = strings.TrimSpace(*body.Model)
		if model == "" {
			s.writeError(w, http.StatusBadRequest, s.tr("web.error.modelRequired"))
			return
		}
	}
	presetFound := false
	presetAPI, presetBaseURL := "", ""
	if body.Preset != nil {
		p, ok := s.findSettingsPreset(strings.TrimSpace(*body.Preset))
		if !ok {
			s.writeError(w, http.StatusBadRequest, s.tr("web.error.preset", *body.Preset))
			return
		}
		presetFound = true
		presetAPI = strings.ToLower(strings.TrimSpace(p.API))
		presetBaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	}
	provider := ""
	if body.Provider != nil {
		provider = strings.ToLower(strings.TrimSpace(*body.Provider))
		if !config.ValidProvider(provider) {
			s.writeError(w, http.StatusBadRequest, s.tr("web.error.provider", *body.Provider))
			return
		}
	}
	baseURL := ""
	deleteBaseURL := false
	if body.BaseURL != nil {
		raw := strings.TrimSpace(*body.BaseURL)
		if raw == "" {
			deleteBaseURL = true
		} else {
			if !validSettingsBaseURL(raw) {
				s.writeError(w, http.StatusBadRequest, s.tr("web.error.baseURL"))
				return
			}
			baseURL = strings.TrimRight(raw, "/")
		}
	}
	level := ""
	levelSet := false
	if body.ReasoningEffort != nil {
		levelSet = true
		raw := strings.ToLower(strings.TrimSpace(*body.ReasoningEffort))
		switch raw {
		case "off", "none", "unset", "":
			level = ""
		default:
			if !config.ValidReasoningEffort(raw) {
				s.writeError(w, http.StatusBadRequest, s.tr("web.error.level", *body.ReasoningEffort))
				return
			}
			level = raw
		}
	}
	sessionID := strings.TrimSpace(body.SessionID)
	if sessionID != "" {
		session, err := s.rt.Storage.GetSession(sessionID)
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, s.tr("web.error.internal", errorText(err)))
			return
		}
		if session == nil {
			s.writeError(w, http.StatusNotFound, s.tr("web.error.sessionNotFound"))
			return
		}
	}
	// Критическая секция: запись настроек и активные ходы взаимоисключающие.
	// Если идёт ход (activeTurns > 0) — 409 busy; валидация была выше.
	status, errMsg := func() (int, string) {
		s.settingsMu.Lock()
		defer s.settingsMu.Unlock()
		if s.activeTurns > 0 {
			return http.StatusConflict, s.tr("web.error.busy")
		}
		updates := map[string]string{}
		var deletes []string
		modelChanged := body.Preset != nil || body.Provider != nil || body.Model != nil || body.BaseURL != nil
		if modelChanged {
			// ARES_MODEL пишем только при явном model — иначе модель не меняется.
			if body.Model != nil {
				updates["ARES_MODEL"] = model
			}
			if body.Provider != nil {
				updates["ARES_PROVIDER"] = provider
			} else if presetFound {
				updates["ARES_PROVIDER"] = presetAPI
			}
			if body.BaseURL != nil {
				if deleteBaseURL {
					deletes = append(deletes, "ARES_BASE_URL")
				} else {
					updates["ARES_BASE_URL"] = baseURL
				}
			} else if presetFound {
				updates["ARES_BASE_URL"] = presetBaseURL
			}
		}
		if levelSet {
			if level == "" {
				deletes = append(deletes, "ARES_REASONING_EFFORT")
			} else {
				updates["ARES_REASONING_EFFORT"] = level
			}
		}
		if apiKeyProvided {
			// Эффективный endpoint после этого запроса → корзина provider_keys.
			// Текущие настройки — согласованным снимком Runtime (Runtime.settingsMu).
			rs := s.rt.SnapshotSettings()
			effProvider := rs.Config.Provider
			effBaseURL := rs.Config.BaseURL
			if v, ok := updates["ARES_PROVIDER"]; ok {
				effProvider = v
			}
			if v, ok := updates["ARES_BASE_URL"]; ok {
				effBaseURL = v
			} else {
				for _, k := range deletes {
					if k == "ARES_BASE_URL" {
						effBaseURL = "https://api.deepseek.com" // дефолт config.LoadConfig
						break
					}
				}
			}
			providerID := s.providerPresetIDForEndpoint(effProvider, effBaseURL)
			snap := snapshotWebProviderKeys(s.rt.SettingsDir, providerID)
			if err := s.applyProviderAPIKey(providerID, apiKey); err != nil {
				snap.restore(s.rt.SettingsDir)
				return http.StatusInternalServerError, s.tr("web.error.internal", errorText(err))
			}
			if err := s.rt.PersistSettings(updates, deletes); err != nil {
				snap.restore(s.rt.SettingsDir)
				return http.StatusInternalServerError, s.tr("web.error.internal", errorText(err))
			}
		} else if err := s.rt.PersistSettings(updates, deletes); err != nil {
			return http.StatusInternalServerError, s.tr("web.error.internal", errorText(err))
		}
		if sessionID != "" {
			if modelChanged {
				snap := s.snapshotLocked()
				entryModel := model
				if body.Model == nil {
					// Без явной модели запись берёт резолвнутую модель primary-роли,
					// чтобы смена base_url/preset не фиксировала role-level модель в сессии.
					entryModel = snap.roleModel
				}
				if _, err := s.rt.Storage.AddModelChange(sessionID, snap.roleProvider, entryModel, snap.roleBaseURL); err != nil {
					// Глобальные настройки уже сохранены — не откатываем.
					return http.StatusInternalServerError, s.tr("web.error.internal", errorText(err))
				}
			}
			if levelSet {
				if _, err := s.rt.Storage.AddThinkingLevelChange(sessionID, level); err != nil {
					// Глобальные настройки уже сохранены — не откатываем.
					return http.StatusInternalServerError, s.tr("web.error.internal", errorText(err))
				}
			}
		}
		return 0, ""
	}()
	if status != 0 {
		s.writeError(w, status, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponse(s.settingsSnapshot()))
}

// providerPresetIDForEndpoint — ID пресета по provider/baseURL (иначе "custom").
func (s *Server) providerPresetIDForEndpoint(provider, baseURL string) string {
	list, err := providers.Load(s.rt.SettingsDir)
	if err != nil {
		list = providers.Presets()
	}
	if p, ok := providers.MatchIn(list, provider, baseURL); ok {
		return p.ID
	}
	return "custom"
}

// webProviderKeysRestore — снимок ключей провайдера (секреты + активное имя) для best-effort отката.
type webProviderKeysRestore struct {
	provider string
	keys     []settings.ProviderKey
	secrets  map[string]string
	active   string
}

func snapshotWebProviderKeys(settingsDir, providerID string) webProviderKeysRestore {
	snap := webProviderKeysRestore{provider: providerID, secrets: map[string]string{}}
	if strings.TrimSpace(settingsDir) == "" {
		return snap
	}
	dbPath := config.SettingsDBPath(settingsDir)
	if _, err := os.Stat(dbPath); err != nil {
		return snap
	}
	db, err := settings.Open(dbPath)
	if err != nil {
		return snap
	}
	defer func() { _ = db.Close() }()
	keys, err := db.ListProviderKeys(providerID)
	if err != nil {
		return snap
	}
	snap.keys = keys
	for _, k := range keys {
		if secret, exists, err := db.ProviderKeySecret(providerID, k.Name); err == nil && exists {
			snap.secrets[k.Name] = secret
		}
		if k.Active && snap.active == "" {
			snap.active = k.Name
		}
	}
	return snap
}

func (snap webProviderKeysRestore) restore(settingsDir string) {
	if strings.TrimSpace(settingsDir) == "" || strings.TrimSpace(snap.provider) == "" {
		return
	}
	db, err := settings.Open(config.SettingsDBPath(settingsDir))
	if err != nil {
		return
	}
	defer func() { _ = db.Close() }()
	want := make(map[string]bool, len(snap.keys))
	for _, k := range snap.keys {
		want[k.Name] = true
	}
	if current, err := db.ListProviderKeys(snap.provider); err == nil {
		for _, k := range current {
			if !want[k.Name] {
				_, _ = db.DeleteProviderKey(snap.provider, k.Name)
			}
		}
	}
	for _, k := range snap.keys {
		secret, ok := snap.secrets[k.Name]
		if !ok {
			continue
		}
		exists := false
		if _, found, err := db.ProviderKeySecret(snap.provider, k.Name); err == nil && found {
			exists = true
		}
		if exists {
			_, _ = db.UpdateProviderKey(snap.provider, k.Name, secret)
		} else {
			_, _ = db.AddProviderKey(snap.provider, k.Name, secret)
		}
	}
	if snap.active != "" {
		_ = db.SetActiveProviderKey(snap.provider, snap.active)
	}
}

// applyProviderAPIKey сохраняет непустой секрет в provider_keys как "default"
// активный ключ провайдера (пустой или "-" — удаляет все ключи провайдера) и
// чистит legacy-строки AI_API_KEY/ARES_API_KEY в БД. Рантайм обновляется
// последующим PersistSettings (который заново разрешает ключи из БД).
func (s *Server) applyProviderAPIKey(providerID, secret string) error {
	db, err := settings.Open(config.SettingsDBPath(s.rt.SettingsDir))
	if err != nil {
		return err
	}
	keys, err := db.ListProviderKeys(providerID)
	if err != nil {
		_ = db.Close()
		return err
	}
	if secret != "" && secret != "-" {
		hasDefault := false
		for _, k := range keys {
			if k.Name == "default" {
				hasDefault = true
				break
			}
		}
		if hasDefault {
			if _, err := db.UpdateProviderKey(providerID, "default", secret); err != nil {
				_ = db.Close()
				return err
			}
		} else {
			if _, err := db.AddProviderKey(providerID, "default", secret); err != nil {
				_ = db.Close()
				return err
			}
		}
		if err := db.SetActiveProviderKey(providerID, "default"); err != nil {
			_ = db.Close()
			return err
		}
	} else {
		for _, k := range keys {
			if _, err := db.DeleteProviderKey(providerID, k.Name); err != nil {
				_ = db.Close()
				return err
			}
		}
	}
	if err := db.Apply(nil, []string{"AI_API_KEY", "ARES_API_KEY"}); err != nil {
		_ = db.Close()
		return err
	}
	return db.Close()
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
	snap := s.settingsSnapshot()
	primaryRole := snap.primary
	// snap.roles снят через Runtime.SnapshotSettings под Runtime.settingsMu: PersistSettings
	// заменяет rt.Roles указателем, поэтому проверка не гоняется с POST /api/settings и
	// self_config apply из параллельного хода.
	if snap.roles == nil || !snap.roles.IsPrimaryRole(session.Role) {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.sessionRole", session.Role, primaryRole))
		return
	}
	var body struct {
		Text   string      `json:"text"`
		Images []llm.Image `json:"images"`
	}
	if err := decodeBodyLimit(w, r, &body, maxImagesBodyBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeError(w, http.StatusRequestEntityTooLarge, s.tr("web.error.tooLarge"))
			return
		}
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.badJSON", errorText(err)))
		return
	}
	if len(body.Images) > llm.MaxImagesPerMessage {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.imageTooMany", llm.MaxImagesPerMessage))
		return
	}
	if err := llm.ValidateImages(body.Images); err != nil {
		s.writeError(w, http.StatusBadRequest, s.tr("web.error.imageInvalid", errorText(err)))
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

	// Учитываем активный ход: с этого момента и до конца обработчика запись настроек
	// (PersistSettings под settingsMu с проверкой activeTurns) невозможна — rt.Config/Roles/Primary
	// не перезаписываются во время PrepareRun/NewAgentSystem/Run; чтения rt.* ниже защищены этим.
	s.beginTurn()
	defer s.endTurn()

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

	// Контекст хода: отменяется при обрыве клиента (r.Context) или при разрыве SSE-потока
	// (breakStream — переполнение буфера/ошибка записи/дедлайн). Stream создаётся после
	// defer releaseTurn/endTurn, поэтому его defer CloseAndWait выполнится РАНЬШЕ них, а
	// cancelRun — уже после CloseAndWait (очередь дописывается до освобождения лока хода).
	runCtx, cancelRun := context.WithCancel(r.Context())
	defer cancelRun()
	stream := newSSEStream(r.Context(), w, flusher, cancelRun)
	defer stream.CloseAndWait(0)

	sawDone, sawError := false, false
	primary := agent.RoleName(session.Role)
	if primary == "" {
		primary = agent.RoleName(snap.primary)
	}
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
		// Неблокирующая постановка в очередь: колбэк вызывается под eventMu AgentSystem,
		// медленный клиент не должен блокировать агент/события субагентов.
		stream.Enqueue(data)
	}

	system, err := s.rt.NewAgentSystem(emit)
	if err != nil {
		emit(agent.AgentEvent{Type: agent.EventError, Role: primary, Message: errorText(err)})
		return
	}
	// runCtx отменяется при обрыве клиента или разрыве потока — LLM-запрос и тулы отменяются,
	// сервер продолжает работу.
	_, runErr := system.Run(runCtx, primary, prep.Input, agent.RunOptions{SessionID: sessionID, Images: body.Images})
	if runErr != nil && !sawError && r.Context().Err() == nil {
		emit(agent.AgentEvent{Type: agent.EventError, Role: primary, Message: errorText(runErr)})
	}
	if !sawDone && !sawError && r.Context().Err() == nil {
		emit(agent.AgentEvent{Type: agent.EventError, Role: primary, Message: "turn finished without done/error"})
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
	isLoopback := isLoopbackBindHost(host)
	tok, err := resolveWebToken(isLoopback, os.Getenv("ARES_WEB_TOKEN"), rand.Reader)
	if err != nil {
		return errors.New(i18n.T(lang, "web.error.tokenGen", errorText(err)))
	}
	addr := net.JoinHostPort(host, strconv.Itoa(opts.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return errors.New(i18n.T(lang, "web.error.listen", addr, errorText(err)))
	}
	baseURL := "http://" + ln.Addr().String()
	srv := NewServer(rt)
	srv.bindLoopback = isLoopback
	srv.token = tok
	server := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if opts.OnListen != nil {
		opts.OnListen(baseURL)
	}
	if opts.Out != nil {
		if !isLoopback {
			fmt.Fprintln(opts.Out, i18n.T(lang, "web.warn.nonLoopback"))
		}
		fmt.Fprintln(opts.Out, i18n.T(lang, "cli.web.url", baseURL))
		if !isLoopback {
			fmt.Fprintln(opts.Out, i18n.T(lang, "cli.web.urlToken", tokenURL(baseURL, host, tok)))
		}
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
