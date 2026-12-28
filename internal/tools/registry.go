// Package tools — реестр инструментов агента и контекст их выполнения.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"ares/internal/llm"
)

// ToolContext — окружение тула.
type ToolContext struct {
	// RootDir — корень ARES (рабочий каталог агента).
	RootDir string
	// DataDir — фактический каталог данных ($ARES_DATA_DIR): запись туда запрещена.
	DataDir string
	// SessionsDir — фактический каталог сессий и usage (обычно <DataDir>/sessions; --session-dir).
	SessionsDir string
	// KnowledgeDir — каталог хранилища знаний.
	KnowledgeDir string
	// Role — роль, от имени которой вызван тул (заполняет AgentSystem; пусто при прямом вызове).
	Role string
	// WorkspaceDir — рабочая папка задания по умолчанию (--workspace / ARES_WORKSPACE / cwd); пусто = RootDir.
	WorkspaceDir string
	// WorkspaceDirs — все разрешённые рабочие корни сессии; пусто = []string{WorkspaceDir} (или RootDir).
	WorkspaceDirs []string
	// WorkspaceExplicit — WorkspaceDir задан явно (--workspace / ARES_WORKSPACE) и становится первым корнем хода.
	WorkspaceExplicit bool
	// SessionID — текущая сессия (для usage_stats и подобных тулов).
	SessionID string
	// SettingsDir — каталог настроек пользователя (обычно ~/.ares; тут лежат пользовательские навыки).
	SettingsDir string
	// AskUser — колбэк вопроса интерактивному пользователю (ask_user); nil в неинтерактивных запусках.
	AskUser func(ctx context.Context, req AskUserRequest) (string, error)
	// AskPermission — колбэк интерактивного подтверждения инструмента (политика ask);
	// nil — неинтерактивный запуск/субагент (ask → deny).
	AskPermission func(ctx context.Context, req PermissionRequest) (PermissionDecision, error)
	// RootSessionID/TurnID/TurnBaseLeafID — группа снапшотов файлов корневого хода
	// сессии (заполняет AgentSystem.Run; пусто — снапшоты выключены, например ephemeral
	// --no-session или прямой вызов инструмента в тестах). TurnBaseLeafID — лист
	// корневой сессии до user-сообщения хода.
	RootSessionID  string
	TurnID         string
	TurnBaseLeafID string
	// ReportDiff — колбэк для UI-события file_diff после успешной записи файла;
	// nil — diff не отправляется. Модель получает только прежний краткий результат тула.
	ReportDiff func(FileDiffReport)
	// BgShells — общий менеджер фоновых процессов Runtime (nil — фоновый режим недоступен:
	// инструменты возвращают ошибку, не паникуют).
	BgShells BgShellRunner
}

// AskUserOption — предложенный вариант ответа на вопрос ask_user.
type AskUserOption struct {
	Label       string
	Description string
}

// AskUserRequest — вопрос ask_user: текст и необязательные варианты ответа.
type AskUserRequest struct {
	Question string
	Options  []AskUserOption
}

// Tool — инструмент, доступный LLM.
type Tool struct {
	Name        string
	Description string
	// Parameters — JSON Schema аргументов (объект).
	Parameters json.RawMessage
	// Execute возвращает текст результата для LLM; ошибка превращается в "Error: ...".
	Execute func(ctx context.Context, args map[string]any, tctx ToolContext) (string, error)
	// ExecutionMode — режим параллельного выполнения батча вызовов: "parallel" (по умолчанию) или
	// "sequential" — выполнять весь батч последовательно, если в нём есть этот тул.
	ExecutionMode string
}

// ErrPanic — ошибка, которой стало исключение (panic) внутри тула.
var ErrPanic = errors.New("panic в туле")

// Registry — набор инструментов; ошибки тулов не роняют цикл.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
	order []string
}

// NewRegistry создаёт пустой реестр.
func NewRegistry() *Registry {
	return &Registry{tools: map[string]Tool{}}
}

// Register добавляет инструмент. Дубликат имени — ошибка.
func (r *Registry) Register(t Tool) error {
	if strings.TrimSpace(t.Name) == "" {
		return errors.New("инструмент должен иметь непустое имя")
	}
	if t.Execute == nil {
		return fmt.Errorf("инструмент %q: Execute не задан", t.Name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[t.Name]; exists {
		return fmt.Errorf("инструмент %q уже зарегистрирован", t.Name)
	}
	r.tools[t.Name] = t
	r.order = append(r.order, t.Name)
	return nil
}

// Get возвращает инструмент по имени.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// List возвращает инструменты в порядке регистрации.
func (r *Registry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Tool, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.tools[name])
	}
	return out
}

// Definitions возвращает описания инструментов для LLM.
func (r *Registry) Definitions() []llm.ToolDefinition {
	list := r.List()
	defs := make([]llm.ToolDefinition, 0, len(list))
	for _, t := range list {
		params := t.Parameters
		if len(params) == 0 {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		defs = append(defs, llm.ToolDefinition{
			Type: "function",
			Function: llm.ToolFunctionDef{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			},
		})
	}
	return defs
}

// Execute вызывает инструмент и возвращает строку для LLM: ошибки и panic превращаются в "Error: ...".
func (r *Registry) Execute(ctx context.Context, name string, args map[string]any, tctx ToolContext) (result string) {
	t, ok := r.Get(name)
	if !ok {
		return fmt.Sprintf("Error: неизвестный инструмент %q", name)
	}
	if args == nil {
		args = map[string]any{}
	}
	defer func() {
		if p := recover(); p != nil {
			result = fmt.Sprintf("Error: %s %s: %v", ErrPanic, name, p)
		}
	}()
	out, err := t.Execute(ctx, args, tctx)
	if err != nil {
		return "Error: " + err.Error()
	}
	return out
}

// StringArg достаёт строковый аргумент.
func StringArg(args map[string]any, key string) (string, bool) {
	v, ok := args[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// IntArg достаёт целочисленный аргумент (JSON-число приходит как float64).
func IntArg(args map[string]any, key string) (int, bool) {
	v, ok := args[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	}
	return 0, false
}

// StringSliceArg достаёт массив строк.
func StringSliceArg(args map[string]any, key string) []string {
	v, ok := args[key]
	if !ok {
		return nil
	}
	switch list := v.(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
