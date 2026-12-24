package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"ares/internal/agent"
	"ares/internal/app"
	"ares/internal/i18n"
	"ares/internal/security"
)

// rpcRequest — входная запись RPC-протокола (`ares rpc`): один JSON-объект на строку.
type rpcRequest struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Message string `json:"message,omitempty"`
	Title   string `json:"title,omitempty"`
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
	SessionID   string `json:"session_id"`
	Title       string `json:"title"`
	Model       string `json:"model"`
	Provider    string `json:"provider"`
	Workspace   string `json:"workspace"`
	IsStreaming bool   `json:"is_streaming"`
}

type rpcServer struct {
	rt       *app.Runtime
	system   *agent.AgentSystem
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
	primaryRole := s.rt.Roles.Role(s.rt.Primary)
	title := ""
	if sessionID != "" {
		if sess, err := s.rt.Storage.GetSession(sessionID); err == nil && sess != nil {
			title = sess.Title
		}
	}
	return rpcState{
		SessionID:   sessionID,
		Title:       title,
		Model:       primaryRole.Model,
		Provider:    primaryRole.Provider,
		Workspace:   s.rt.Workspace,
		IsStreaming: streaming,
	}
}

// sessionTitle нормализует заголовок как web UI: trim, локальный дефолт, редакция секретов, лимит.
func (s *rpcServer) sessionTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if title == "" {
		if i18n.Normalize(s.rt.Config.Lang) == i18n.LangRU {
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
	sess, err := s.rt.Storage.CreateSession(s.sessionTitle(req.Title), s.rt.Primary, "")
	if err != nil {
		s.respond(req, false, nil, security.Redact(err.Error()))
		return
	}
	if ws := strings.TrimSpace(s.rt.Workspace); ws != "" {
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
		prep, err := s.rt.PrepareRun(sessionID, req.Message, "manual", "", title, projectOverride)
		if err != nil {
			resp.Error = security.Redact(err.Error())
		} else {
			s.mu.Lock()
			if s.sessionID == sessionID {
				s.sessionID = prep.Session.ID
			}
			s.mu.Unlock()
			outcome, runErr := s.system.Run(ctx, agent.RoleName(s.rt.Primary), prep.Input, agent.RunOptions{SessionID: prep.Session.ID})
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
	var sessionID, modelFlag, providerFlag, workspaceFlag string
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
		default:
			return fail(t("cli.error.unknownArg", arg, "ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>] [--provider openai|anthropic]"))
		}
	}

	rt, _, err := buildRuntime(rootDir, settingsDir, runtimeParams{
		Workspace: workspaceFlag, Projects: projectFlags, Model: modelFlag, Provider: providerFlag,
		Stdin: stdin, Stdout: stderr, Stderr: stderr, Interactive: false,
	})
	if err != nil {
		return fail(security.Redact(err.Error()))
	}
	if sessionID != "" {
		sess, err := rt.Storage.GetSession(sessionID)
		if err != nil {
			return fail(security.Redact(err.Error()))
		}
		if sess == nil {
			return fail(t("cli.error.sessionNotFound", sessionID))
		}
		if sess.Role != rt.Primary {
			return fail(t("cli.error.sessionRole", sess.ID, sess.Role, rt.Primary))
		}
	}

	server := &rpcServer{rt: rt, projects: projectFlags, out: stdout, sessionID: sessionID}
	agentSystem, err := rt.NewAgentSystem(server.emit)
	if err != nil {
		return fail(security.Redact(err.Error()))
	}
	server.system = agentSystem

	reader := bufio.NewReader(stdin)
	for {
		line, readErr := reader.ReadString('\n')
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
