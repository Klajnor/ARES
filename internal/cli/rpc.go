package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/roles"
	"ares/internal/security"
)

// rpcRequest — входная запись RPC-протокола (`ares rpc`): один JSON-объект на строку.
type rpcRequest struct {
	ID           string  `json:"id,omitempty"`
	Type         string  `json:"type"`
	Message      string  `json:"message,omitempty"`
	Title        string  `json:"title,omitempty"`
	Model        string  `json:"model,omitempty"`
	Provider     *string `json:"provider,omitempty"`
	BaseURL      *string `json:"base_url,omitempty"`
	Level        string  `json:"level,omitempty"`
	Instructions string  `json:"instructions,omitempty"`
	SessionID    string  `json:"session_id,omitempty"`
	EntryID      string  `json:"entry_id,omitempty"`
}

// rpcResponse — ответ RPC-протокола. События агента идут отдельными строками (AgentEvent, без id).
type rpcResponse struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Command string `json:"command"`
	Success bool   `json:"success"`
	Data    any    `json:"data,omitempty"`
	Error   string `json:"error,omitempty"`
}

type rpcState struct {
	SessionID       string `json:"session_id"`
	Title           string `json:"title"`
	Model           string `json:"model"`
	Provider        string `json:"provider"`
	ReasoningEffort string `json:"reasoning_effort"`
	Workspace       string `json:"workspace"`
	IsStreaming     bool   `json:"is_streaming"`
}

type rpcServer struct {
	rt       *app.Runtime
	projects []string
	out      io.Writer
	writeMu  sync.Mutex

	mu        sync.Mutex
	sessionID string
	streaming bool
	cancel    context.CancelFunc
	turnDone  chan struct{}
}

func (s *rpcServer) write(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, _ = s.out.Write(append(data, '\n'))
}

func (s *rpcServer) respond(req rpcRequest, success bool, data any, errMsg string) {
	s.write(rpcResponse{ID: req.ID, Type: "response", Command: req.Type, Success: success, Data: data, Error: errMsg})
}

func (s *rpcServer) emit(event agent.AgentEvent) {
	s.write(event)
}

func (s *rpcServer) state() rpcState {
	s.mu.Lock()
	sessionID := s.sessionID
	streaming := s.streaming
	s.mu.Unlock()
	// Один согласованный снимок настроек Runtime на весь ответ state (Roles/Config/Workspace/Primary):
	// не пересекается с параллельным self_config apply/PersistSettings (Runtime.settingsMu).
	rs := s.rt.SnapshotSettings()
	primaryRole := rs.Roles.PrimaryRole()
	title := ""
	if sessionID != "" {
		if sess, err := s.rt.Storage.GetSession(sessionID); err == nil && sess != nil {
			title = sess.Title
			if rc := rs.Roles.Role(sess.Role); rc != nil && rs.Roles.IsPrimaryRole(sess.Role) {
				primaryRole = rc
			}
		}
	}
	if primaryRole == nil {
		primaryRole = &roles.RoleConfig{}
	}
	return rpcState{
		SessionID:       sessionID,
		Title:           title,
		Model:           primaryRole.Model,
		Provider:        primaryRole.Provider,
		ReasoningEffort: primaryRole.ReasoningEffort,
		Workspace:       rs.Workspace,
		IsStreaming:     streaming,
	}
}

// currentSessionID возвращает id текущей сессии RPC (под mu).
func (s *rpcServer) currentSessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID
}

// setSessionID переключает текущую сессию RPC (под mu).
func (s *rpcServer) setSessionID(id string) {
	s.mu.Lock()
	s.sessionID = id
	s.mu.Unlock()
}

// busy сообщает, идёт ли сейчас потоковый ход prompt.
func (s *rpcServer) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.streaming
}

// validBaseURL проверяет http(s)-URL с хостом и убирает завершающие слэши.
func validBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New(t("rpc.error.baseURL"))
	}
	return strings.TrimRight(raw, "/"), nil
}

// handleSetModel — set_model {provider?, model, base_url?}: глобальные настройки через
// PersistSettings; при активной сессии дописывает model_change в её активную ветку.
// Если запись в сессию не удалась, глобальные настройки уже сохранены — ответ success:false
// с текстом ошибки записи (клиент может повторить/продолжить работу).
func (s *rpcServer) handleSetModel(req rpcRequest) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		s.respond(req, false, nil, t("rpc.error.modelRequired"))
		return
	}
	updates := map[string]string{"ARES_MODEL": model}
	var deletes []string
	if req.Provider != nil {
		provider := strings.ToLower(strings.TrimSpace(*req.Provider))
		if !config.ValidProvider(provider) {
			s.respond(req, false, nil, t("rpc.error.provider", *req.Provider))
			return
		}
		updates["ARES_PROVIDER"] = provider
	}
	if req.BaseURL != nil {
		raw := strings.TrimSpace(*req.BaseURL)
		if raw == "" {
			deletes = append(deletes, "ARES_BASE_URL")
		} else {
			normalized, err := validBaseURL(raw)
			if err != nil {
				s.respond(req, false, nil, err.Error())
				return
			}
			updates["ARES_BASE_URL"] = normalized
		}
	}
	if s.busy() {
		s.respond(req, false, nil, "busy")
		return
	}
	if err := s.rt.PersistSettings(updates, deletes); err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	// Эффективная конфигурация primary-роли: Config.BaseURL всегда дефолтится в deepseek,
	// а роль резолвит дефолт провайдера (anthropic) или role-level base URL из env/roles.json.
	rs := s.rt.SnapshotSettings()
	provider, baseURL := rs.Config.Provider, rs.Config.BaseURL
	if pc := rs.Roles.PrimaryRole(); pc != nil {
		provider, baseURL = pc.Provider, pc.BaseURL
	}
	sessionEntry := false
	if sid := s.currentSessionID(); sid != "" {
		if _, err := s.rt.Storage.AddModelChange(sid, provider, model, baseURL); err != nil {
			s.respond(req, false, nil, security.Redact(err.Error()))
			return
		}
		sessionEntry = true
	}
	s.respond(req, true, map[string]any{
		"provider":      provider,
		"model":         model,
		"base_url":      security.MaskURL(baseURL),
		"session_entry": sessionEntry,
	}, "")
}

// handleSetThinkingLevel — set_thinking_level {level}: минимальный..max задают
// ARES_REASONING_EFFORT, off/none/unset/пусто удаляют ключ (уровень сессии "").
func (s *rpcServer) handleSetThinkingLevel(req rpcRequest) {
	raw := strings.ToLower(strings.TrimSpace(req.Level))
	updates := map[string]string{}
	var deletes []string
	normalized := ""
	switch raw {
	case "off", "none", "unset", "":
		deletes = append(deletes, "ARES_REASONING_EFFORT")
	default:
		if !config.ValidReasoningEffort(raw) {
			s.respond(req, false, nil, t("rpc.error.level", req.Level))
			return
		}
		updates["ARES_REASONING_EFFORT"] = raw
		normalized = raw
	}
	if s.busy() {
		s.respond(req, false, nil, "busy")
		return
	}
	if err := s.rt.PersistSettings(updates, deletes); err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	sessionEntry := false
	if sid := s.currentSessionID(); sid != "" {
		if _, err := s.rt.Storage.AddThinkingLevelChange(sid, normalized); err != nil {
			s.respond(req, false, nil, security.Redact(err.Error()))
			return
		}
		sessionEntry = true
	}
	s.respond(req, true, map[string]any{"level": normalized, "session_entry": sessionEntry}, "")
}

// handleCompact — compact {instructions?}: сжатие истории текущей сессии (синхронно).
func (s *rpcServer) handleCompact(req rpcRequest) {
	sid := s.currentSessionID()
	if sid == "" {
		s.respond(req, false, nil, t("rpc.error.noSession"))
		return
	}
	if s.busy() {
		s.respond(req, false, nil, "busy")
		return
	}
	system, err := s.rt.NewAgentSystem(nil)
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	result, err := system.CompactSession(context.Background(), sid, strings.TrimSpace(req.Instructions))
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	s.respond(req, true, map[string]any{
		"summary":          result.Summary,
		"tokens_before":    result.TokensBefore,
		"tokens_after":     result.TokensAfter,
		"removed_messages": result.RemovedMessages,
		"kept_messages":    result.KeptMessages,
		"first_kept_id":    result.FirstKeptID,
	}, "")
}

// handleGetMessages — get_messages {session_id?}: сообщения текущей или указанной сессии.
func (s *rpcServer) handleGetMessages(req rpcRequest) {
	target := strings.TrimSpace(req.SessionID)
	if target == "" {
		target = s.currentSessionID()
	}
	if target == "" {
		s.respond(req, false, nil, t("rpc.error.noSession"))
		return
	}
	sess, err := s.rt.Storage.GetSession(target)
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	if sess == nil {
		s.respond(req, false, nil, t("cli.error.sessionNotFound", target))
		return
	}
	messages, err := s.rt.Storage.GetMessages(target)
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	if messages == nil {
		messages = []llm.Message{}
	}
	s.respond(req, true, map[string]any{"session_id": target, "messages": messages}, "")
}

// handleClone — clone {}: копия текущей сессии становится текущей.
func (s *rpcServer) handleClone(req rpcRequest) {
	sid := s.currentSessionID()
	if sid == "" {
		s.respond(req, false, nil, t("rpc.error.noSession"))
		return
	}
	if s.busy() {
		s.respond(req, false, nil, "busy")
		return
	}
	// Предпроверка ветки: локальные ошибки хранилища вместо нелокализованного текста.
	branch, err := s.rt.Storage.GetBranchEntries(sid)
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	if len(branch) == 0 {
		s.respond(req, false, nil, t("rpc.error.emptySession"))
		return
	}
	cloned, err := s.rt.Storage.CloneSession(sid, "")
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	s.setSessionID(cloned.ID)
	s.respond(req, true, map[string]any{"session_id": cloned.ID, "title": cloned.Title}, "")
}

// handleFork — fork {entry_id}: ветка текущей сессии до entry_id становится новой текущей.
func (s *rpcServer) handleFork(req rpcRequest) {
	sid := s.currentSessionID()
	if sid == "" {
		s.respond(req, false, nil, t("rpc.error.noSession"))
		return
	}
	entryID := strings.TrimSpace(req.EntryID)
	if entryID == "" {
		s.respond(req, false, nil, t("rpc.error.entryRequired"))
		return
	}
	if s.busy() {
		s.respond(req, false, nil, "busy")
		return
	}
	branch, err := s.rt.Storage.GetBranchEntries(sid)
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	if len(branch) == 0 {
		s.respond(req, false, nil, t("rpc.error.emptySession"))
		return
	}
	found := false
	for _, e := range branch {
		if e.ID == entryID {
			found = true
			break
		}
	}
	if !found {
		s.respond(req, false, nil, t("rpc.error.entryNotFound", entryID))
		return
	}
	forked, err := s.rt.Storage.ForkSession(sid, entryID, "")
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	s.setSessionID(forked.ID)
	s.respond(req, true, map[string]any{"session_id": forked.ID, "title": forked.Title}, "")
}

// sessionTitle нормализует заголовок как web UI: trim, локальный дефолт, редакция секретов, лимит.
func (s *rpcServer) sessionTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if title == "" {
		if i18n.Normalize(s.rt.SnapshotSettings().Config.Lang) == i18n.LangRU {
			title = "Новая сессия"
		} else {
			title = "New session"
		}
	}
	title = security.Redact(title)
	if runes := []rune(title); len(runes) > maxSessionTitleLen {
		title = strings.TrimSpace(string(runes[:maxSessionTitleLen]))
	}
	return title
}

// maxSessionTitleLen — максимальная длина заголовка сессии (в рунах), как maxTitleLen в web UI.
const maxSessionTitleLen = 200

func (s *rpcServer) handleNewSession(req rpcRequest) {
	rs := s.rt.SnapshotSettings()
	sess, err := s.rt.Storage.CreateSession(s.sessionTitle(req.Title), rs.Primary, "")
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	if ws := strings.TrimSpace(rs.Workspace); ws != "" {
		if updated, wsErr := s.rt.Storage.SetSessionWorkspaces(sess.ID, []string{ws}); wsErr == nil && updated != nil {
			sess = *updated
		}
	}
	s.mu.Lock()
	s.sessionID = sess.ID
	s.mu.Unlock()
	workspaces := sess.Workspaces
	if workspaces == nil {
		workspaces = []string{}
	}
	s.respond(req, true, map[string]any{"session_id": sess.ID, "title": sess.Title, "workspaces": workspaces}, "")
}

// stopTurn отменяет текущий ход (если есть) и ждёт его завершения.
func (s *rpcServer) stopTurn() {
	s.mu.Lock()
	cancel := s.cancel
	done := s.turnDone
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// waitTurn ждёт завершения текущего хода, не отменяя его.
func (s *rpcServer) waitTurn() {
	s.mu.Lock()
	done := s.turnDone
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *rpcServer) handlePrompt(req rpcRequest) {
	if strings.TrimSpace(req.Message) == "" {
		s.respond(req, false, nil, "message is required")
		return
	}
	s.mu.Lock()
	if s.streaming {
		s.mu.Unlock()
		s.respond(req, false, nil, "busy")
		return
	}
	s.streaming = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel = cancel
	s.turnDone = done
	sessionID := s.sessionID
	s.mu.Unlock()

	go func() {
		resp := rpcResponse{ID: req.ID, Type: "response", Command: req.Type, Success: false}
		title := agent.MakeSessionTitle(security.Redact(req.Message), 60)
		var projectOverride []string
		if len(s.projects) > 0 {
			projectOverride = s.projects
		}
		// Новый AgentSystem на каждый ход: set_model/set_thinking_level применяются со следующего prompt
		// (PersistSettings пересобирает Roles/Config; старый system держал бы прежние роли и LLM-клиенты).
		system, sysErr := s.rt.NewAgentSystem(s.emit)
		if sysErr != nil {
			resp.Error = security.Redact(sysErr.Error())
		} else if prep, err := s.rt.PrepareRun(sessionID, req.Message, "manual", "", title, projectOverride); err != nil {
			resp.Error = security.Redact(err.Error())
		} else {
			s.mu.Lock()
			if s.sessionID == sessionID {
				s.sessionID = prep.Session.ID
			}
			s.mu.Unlock()
			runRole := agent.RoleName(prep.Session.Role)
			if runRole == "" {
				runRole = agent.RoleName(s.rt.SnapshotSettings().Primary)
			}
			outcome, runErr := system.Run(ctx, runRole, prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
			if runErr != nil {
				resp.Error = security.Redact(runErr.Error())
			} else {
				resp.Success = true
				resp.Data = map[string]any{"session_id": prep.Session.ID, "stop_reason": string(outcome.StopReason)}
			}
		}
		cancel()
		// Сброс streaming и запись ответа — под writeMu, чтобы следующий prompt не увидел busy
		// и не начал писать события раньше ответа предыдущего хода.
		s.writeMu.Lock()
		s.mu.Lock()
		s.streaming = false
		s.cancel = nil
		s.turnDone = nil
		s.mu.Unlock()
		if data, marshalErr := json.Marshal(resp); marshalErr == nil {
			_, _ = s.out.Write(append(data, '\n'))
		}
		s.writeMu.Unlock()
		close(done)
	}()
}

// handleLine обрабатывает одну входную строку; false — завершить работу (shutdown).
func (s *rpcServer) handleLine(line string) bool {
	var req rpcRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		s.write(rpcResponse{Type: "response", Success: false, Error: security.Redact(err.Error())})
		return true
	}
	switch req.Type {
	case "prompt":
		s.handlePrompt(req)
	case "abort":
		// abort отвечает только после фактической остановки хода: streaming=false,
		// события и ответ прерванного prompt уже записаны.
		s.stopTurn()
		s.respond(req, true, map[string]any{}, "")
	case "get_state":
		s.respond(req, true, s.state(), "")
	case "new_session":
		s.handleNewSession(req)
	case "set_model":
		s.handleSetModel(req)
	case "set_thinking_level":
		s.handleSetThinkingLevel(req)
	case "compact":
		s.handleCompact(req)
	case "get_messages":
		s.handleGetMessages(req)
	case "clone":
		s.handleClone(req)
	case "fork":
		s.handleFork(req)
	case "shutdown":
		s.stopTurn()
		s.respond(req, true, map[string]any{}, "")
		return false
	default:
		s.respond(req, false, nil, fmt.Sprintf("unknown command %q", req.Type))
	}
	return true
}

func runRPC(args []string, rootDir, settingsDir string) int {
	return runRPCWith(args, rootDir, settingsDir, os.Stdin, os.Stdout, os.Stderr)
}

// runRPCWith — `ares rpc` с инъекцией потоков (тесты). Возвращает код выхода.
func runRPCWith(args []string, rootDir, settingsDir string, stdin io.Reader, stdout, stderr io.Writer) int {
	var sessionID, modelFlag, providerFlag, workspaceFlag, sessionDirFlag string
	var toolsFlag, modelsFlag []string
	projectFlags := []string{}
	fail := func(msg string) int {
		fmt.Fprintf(stderr, t("cli.error.prefix")+"\n", msg)
		return 1
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		needValue := func(name string) (string, bool) {
			if i+1 >= len(args) || args[i+1] == "" {
				fmt.Fprintf(stderr, t("cli.error.prefix")+"\n", t("cli.error.flagValue", name))
				return "", false
			}
			i++
			return args[i], true
		}
		switch {
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, helpText())
			return 0
		case arg == "--session":
			v, ok := needValue("--session")
			if !ok {
				return 1
			}
			sessionID = v
		case strings.HasPrefix(arg, "--session="):
			sessionID = strings.TrimPrefix(arg, "--session=")
			if sessionID == "" {
				return fail(t("cli.error.sessionMissing"))
			}
		case arg == "--model":
			v, ok := needValue("--model")
			if !ok {
				return 1
			}
			modelFlag = v
		case strings.HasPrefix(arg, "--model="):
			modelFlag = strings.TrimPrefix(arg, "--model=")
			if strings.TrimSpace(modelFlag) == "" {
				return fail(t("cli.error.emptyModel"))
			}
		case arg == "--provider":
			v, ok := needValue("--provider")
			if !ok {
				return 1
			}
			providerFlag = v
		case strings.HasPrefix(arg, "--provider="):
			providerFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--provider="))
			if providerFlag == "" {
				return fail(t("cli.error.flagValue", "--provider"))
			}
		case arg == "--workspace":
			v, ok := needValue("--workspace")
			if !ok {
				return 1
			}
			workspaceFlag = v
		case strings.HasPrefix(arg, "--workspace="):
			workspaceFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--workspace="))
			if workspaceFlag == "" {
				return fail(t("cli.error.flagValue", "--workspace"))
			}
		case arg == "--project":
			v, ok := needValue("--project")
			if !ok {
				return 1
			}
			projectFlags = append(projectFlags, v)
		case strings.HasPrefix(arg, "--project="):
			v := strings.TrimPrefix(arg, "--project=")
			if strings.TrimSpace(v) == "" {
				return fail(t("cli.error.flagValue", "--project"))
			}
			projectFlags = append(projectFlags, v)
		case arg == "--tools":
			v, ok := needValue("--tools")
			if !ok {
				return 1
			}
			list, err := parseToolsList(v)
			if err != nil {
				return fail(err.Error())
			}
			toolsFlag = list
		case strings.HasPrefix(arg, "--tools="):
			list, err := parseToolsList(strings.TrimPrefix(arg, "--tools="))
			if err != nil {
				return fail(err.Error())
			}
			toolsFlag = list
		case arg == "--models":
			v, ok := needValue("--models")
			if !ok {
				return 1
			}
			list, err := parseModelsList(v)
			if err != nil {
				return fail(err.Error())
			}
			modelsFlag = list
		case strings.HasPrefix(arg, "--models="):
			list, err := parseModelsList(strings.TrimPrefix(arg, "--models="))
			if err != nil {
				return fail(err.Error())
			}
			modelsFlag = list
		case arg == "--session-dir":
			v, ok := needValue("--session-dir")
			if !ok {
				return 1
			}
			sessionDirFlag = strings.TrimSpace(v)
			if sessionDirFlag == "" {
				return fail(t("cli.error.flagValue", "--session-dir"))
			}
		case strings.HasPrefix(arg, "--session-dir="):
			sessionDirFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--session-dir="))
			if sessionDirFlag == "" {
				return fail(t("cli.error.flagValue", "--session-dir"))
			}
		default:
			return fail(t("cli.error.unknownArg", arg, "ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>] [--provider openai|anthropic] [--session-dir <dir>] [--tools <list>] [--models <list>]"))
		}
	}

	rt, _, err := buildRuntime(rootDir, settingsDir, runtimeParams{
		Workspace: workspaceFlag, Projects: projectFlags, Model: modelFlag, Provider: providerFlag,
		Tools: toolsFlag, ScopedModels: modelsFlag, SessionsDir: sessionDirFlag,
		Stdin: stdin, Stdout: stderr, Stderr: stderr, Interactive: false,
	})
	if err != nil {
		return fail(security.Redact(err.Error()))
	}
	defer rt.Close()
	if sessionID != "" {
		sess, err := rt.Storage.GetSession(sessionID)
		if err != nil {
			return fail(security.Redact(err.Error()))
		}
		if sess == nil {
			return fail(t("cli.error.sessionNotFound", sessionID))
		}
		rs := rt.SnapshotSettings()
		if rs.Roles == nil || !rs.Roles.IsPrimaryRole(sess.Role) {
			return fail(t("cli.error.sessionRole", sess.ID, sess.Role, rs.Primary))
		}
		// --model/--provider и --tools должны действовать на роль сессии, а не только rt.Primary.
		if modelFlag != "" || providerFlag != "" {
			if err := applyPrimaryOverrides(rt, sess.Role, rs.Roles.Role(sess.Role), modelFlag, providerFlag); err != nil {
				return fail(security.Redact(err.Error()))
			}
		}
		if err := rt.RestrictRoleTools(sess.Role); err != nil {
			return fail(security.Redact(err.Error()))
		}
	}

	server := &rpcServer{rt: rt, projects: projectFlags, out: stdout, sessionID: sessionID}
	if _, err := rt.NewAgentSystem(server.emit); err != nil {
		return fail(security.Redact(err.Error()))
	}

	reader := bufio.NewReader(stdin)
	for {
		line, tooLong, readErr := readRPCLine(reader, maxRPCLineBytes)
		if tooLong {
			server.write(rpcResponse{Type: "response", Success: false, Error: t("cli.error.rpcLineTooLarge", maxRPCLineBytes>>20)})
			if readErr != nil {
				break
			}
			continue
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) != "" {
			if !server.handleLine(line) {
				return 0
			}
		}
		if readErr != nil {
			break
		}
	}
	server.waitTurn()
	return 0
}

// maxRPCLineBytes — предел длины одной входной строки RPC (`ares rpc`): защита от OOM
// при гигантской строке (без '\n' или огромном JSON) — как maxStdinTaskBytes в cli.go.
const maxRPCLineBytes = 16 << 20

// readRPCLine читает одну строку из r с ограничением длины max: слишком длинная строка
// не буферизуется целиком — остаток строки сбрасывается вхолостую (до '\n' или EOF),
// возвращается tooLong=true и ошибка завершения дренажа (nil — нашли '\n', io.EOF —
// поток кончился, либо иная ошибка чтения).
func readRPCLine(r *bufio.Reader, max int) (line string, tooLong bool, err error) {
	var buf []byte
	for {
		frag, rerr := r.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			derr := rerr
			for derr == bufio.ErrBufferFull {
				_, derr = r.ReadSlice('\n')
			}
			return "", true, derr
		}
		buf = append(buf, frag...)
		if rerr == bufio.ErrBufferFull {
			continue
		}
		if rerr == nil {
			return string(buf), false, nil
		}
		if rerr == io.EOF && len(buf) > 0 {
			return string(buf), false, io.EOF
		}
		return "", false, rerr
	}
}
