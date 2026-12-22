// Package tui — интерактивный line-based TUI-чат ARES (ANSI-цвета, без внешних библиотек).
package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"ares/internal/agent"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/storage"
	"ares/internal/term"
)

const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiDim    = "\x1b[2m"
	ansiCyan   = "\x1b[36m"
	ansiYellow = "\x1b[33m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
)

// Command — разобранная команда TUI (строка, начинающаяся с "/").
type Command struct {
	Name string
	Arg  string
}

// ParseCommand разбирает строку как команду TUI. ok=false — это обычное сообщение.
func ParseCommand(line string) (Command, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "/") {
		return Command{}, false
	}
	rest := strings.TrimPrefix(trimmed, "/")
	name, arg, _ := strings.Cut(rest, " ")
	name = strings.ToLower(strings.TrimSpace(name))
	return Command{Name: name, Arg: strings.TrimSpace(arg)}, true
}

// IsTerminal сообщает, что writer — реальный терминал (Windows: GetConsoleMode).
func IsTerminal(w io.Writer) bool {
	return term.IsWriterTerminal(w)
}

func isTerminalReader(r io.Reader) bool {
	return term.IsReaderTerminal(r)
}

// ColorEnabled: цвет только для TTY и если NO_COLOR не задан (непустой).
func ColorEnabled(isTTY bool, env map[string]string) bool {
	if !isTTY {
		return false
	}
	if env != nil && strings.TrimSpace(env["NO_COLOR"]) != "" {
		return false
	}
	return true
}

func paint(text, code string, color bool) string {
	if !color {
		return text
	}
	return code + text + ansiReset
}

func roleTag(role agent.RoleName, color bool) string {
	return paint("["+string(role)+"]", ansiCyan+ansiBold, color)
}

// FormatEvent форматирует событие цикла агента для TUI (чистая функция).
// Все текстовые шаблоны (включая session/done/error/step limit) берутся из i18n по lang.
func FormatEvent(event agent.AgentEvent, lang string, color bool) string {
	tag := roleTag(event.Role, color)
	tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }
	switch event.Type {
	case agent.EventAssistantText:
		return fmt.Sprintf("\n%s %s\n", tag, event.Text)
	case agent.EventToolStart:
		argsJSON, err := json.Marshal(event.Arguments)
		if err != nil {
			argsJSON = []byte(fmt.Sprint(event.Arguments))
		}
		args := strings.ReplaceAll(fsutil.TruncateLang(string(argsJSON), 200, lang), "\n", " ")
		return tr("tui.toolStart", tag, paint(event.Name, ansiYellow, color), args) + "\n"
	case agent.EventToolResult:
		result := strings.ReplaceAll(fsutil.TruncateLang(event.Result, 400, lang), "\n", "\n    ")
		return tr("tui.toolResult", tag, paint(result, ansiDim, color)) + "\n"
	case agent.EventSubagentStart:
		return tr("tui.subagentStart", tag, paint(string(event.Agent), ansiGreen, color), event.Description, event.SessionID) + "\n"
	case agent.EventSubagentEnd:
		if event.OK {
			if event.StopReason == agent.StopMaxSteps {
				return tr("tui.subagentEndLimit", tag, event.Agent, event.SessionID) + "\n"
			}
			return tr("tui.subagentEndDone", tag, event.Agent, event.SessionID) + "\n"
		}
		msg := event.Error
		if msg == "" {
			msg = tr("tui.unknownError")
		}
		return tr("tui.subagentEndError", tag, event.Agent, paint(msg, ansiRed, color), event.SessionID) + "\n"
	case agent.EventDone:
		if event.StopReason == agent.StopMaxSteps {
			return tr("tui.doneLimit", tag, event.Steps) + "\n"
		}
		return tr("tui.doneFinal", tag, event.Steps) + "\n"
	case agent.EventError:
		return tr("tui.eventError", tag, paint(event.Message, ansiRed, color)) + "\n"
	default:
		return ""
	}
}

// FormatUsageSummary — краткая сводка usage для TUI.
func FormatUsageSummary(stats *storage.UsageStats, lang string) string {
	if stats == nil {
		return ""
	}
	models := "—"
	if len(stats.Models) > 0 {
		models = strings.Join(stats.Models, ", ")
	}
	seconds := float64(stats.Totals.DurationMs) / 1000.0
	return i18n.T(lang, "tui.usageSummary",
		stats.Totals.Calls, stats.Totals.PromptTokens, stats.Totals.CompletionTokens,
		stats.Totals.ReasoningTokens, stats.Totals.TotalTokens, seconds, models)
}

// FormatSessions — список сессий для /sessions (текущая помечена "*").
func FormatSessions(sessions []storage.Session, currentID, lang string) string {
	if len(sessions) == 0 {
		return i18n.T(lang, "tui.sessionsEmpty")
	}
	var b strings.Builder
	b.WriteString(i18n.T(lang, "tui.sessionsHeader", len(sessions)))
	for _, s := range sessions {
		mark := " "
		if s.ID == currentID {
			mark = "*"
		}
		fmt.Fprintf(&b, "\n%s %s — %s [%s] (%s)", mark, s.ID, s.Title, s.Role, s.UpdatedAt)
	}
	return b.String()
}

// FormatProjects — список проектов для /projects.
func FormatProjects(projects []storage.Project, lang string) string {
	if len(projects) == 0 {
		return i18n.T(lang, "tui.projectsEmpty")
	}
	lines := []string{i18n.T(lang, "tui.projectsHeader", len(projects))}
	for _, p := range projects {
		desc := strings.TrimSpace(p.Description)
		if desc != "" {
			desc = " — " + desc
		}
		lines = append(lines, fmt.Sprintf("- %s: %s (vcs: %s)%s", p.Name, strings.Join(p.Paths, "; "), p.VCS, desc))
	}
	return strings.Join(lines, "\n")
}

// FormatKnowledgeList — список заметок знаний.
func FormatKnowledgeList(notes []knowledge.Meta, lang string) string {
	if len(notes) == 0 {
		return i18n.T(lang, "tui.knowledgeEmpty")
	}
	lines := []string{i18n.T(lang, "tui.knowledgeHeader", len(notes))}
	for _, n := range notes {
		lines = append(lines, fmt.Sprintf("- %s: %s [%s] (%s)", n.ID, n.Title, strings.Join(n.Tags, ", "), n.Updated))
	}
	return strings.Join(lines, "\n")
}

// FormatKnowledgeSearch — результаты /knowledge <query>.
func FormatKnowledgeSearch(notes []knowledge.Note, lang string) string {
	if len(notes) == 0 {
		return i18n.T(lang, "tui.knowledgeNothing")
	}
	parts := make([]string, 0, len(notes))
	for _, n := range notes {
		parts = append(parts, fmt.Sprintf("- %s: %s [%s]\n%s", n.ID, n.Title, strings.Join(n.Tags, ", "), fsutil.CutRunes(n.Content, 300)))
	}
	return strings.Join(parts, "\n\n")
}
