// Package tui — интерактивный TUI-чат ARES: line-режим и полноэкранный режим в стиле pi
// (ANSI-цвета, без внешних библиотек).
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

// eventStyler — оформление фрагментов события. Line-режим использует ANSI-коды
// (ansiStyler), полноэкранный — палитру темы (themeStyler), поэтому тексты
// событий (i18n-шаблоны, усечение) у обоих режимов общие.
type eventStyler interface {
	tag(role agent.RoleName) string
	tool(name string) string
	muted(text string) string
	agent(role agent.RoleName) string
	errText(text string) string
}

// ansiStyler — оформление событий ANSI-кодами (line-режим).
type ansiStyler struct{ color bool }

func (s ansiStyler) tag(role agent.RoleName) string   { return roleTag(role, s.color) }
func (s ansiStyler) tool(name string) string          { return paint(name, ansiYellow, s.color) }
func (s ansiStyler) muted(text string) string         { return paint(text, ansiDim, s.color) }
func (s ansiStyler) agent(role agent.RoleName) string { return paint(string(role), ansiGreen, s.color) }
func (s ansiStyler) errText(text string) string       { return paint(text, ansiRed, s.color) }

// jsonArgs сериализует аргументы вызова инструмента для показа.
func jsonArgs(args any) string {
	data, err := json.Marshal(args)
	if err != nil {
		return fmt.Sprint(args)
	}
	return string(data)
}

// FormatEvent форматирует событие цикла агента для line-режима TUI (чистая функция).
// Все текстовые шаблоны (включая session/done/error/step limit) берутся из i18n по lang.
func FormatEvent(event agent.AgentEvent, lang string, color bool) string {
	return eventText(event, lang, ansiStyler{color: color})
}

// eventText формирует текст события через i18n-шаблоны и переданное оформление.
// Возвращает строку с завершающим переводом строки ("" — событие не отображается).
func eventText(event agent.AgentEvent, lang string, st eventStyler) string {
	tag := st.tag(event.Role)
	tr := func(key string, args ...any) string { return i18n.T(lang, key, args...) }
	switch event.Type {
	case agent.EventAssistantDelta:
		// Потоковые дельты не печатаем: в line-режиме итог выводит assistant_text.
		return ""
	case agent.EventAssistantText:
		return fmt.Sprintf("\n%s %s\n", tag, event.Text)
	case agent.EventToolStart:
		args := strings.ReplaceAll(fsutil.TruncateLang(jsonArgs(event.Arguments), 200, lang), "\n", " ")
		return tr("tui.toolStart", tag, st.tool(event.Name), args) + "\n"
	case agent.EventToolResult:
		result := strings.ReplaceAll(fsutil.TruncateLang(event.Result, 400, lang), "\n", "\n    ")
		return tr("tui.toolResult", tag, st.muted(result)) + "\n"
	case agent.EventSubagentStart:
		return tr("tui.subagentStart", tag, st.agent(event.Agent), event.Description, event.SessionID) + "\n"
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
		return tr("tui.subagentEndError", tag, event.Agent, st.errText(msg), event.SessionID) + "\n"
	case agent.EventDone:
		if event.StopReason == agent.StopMaxSteps {
			return tr("tui.doneLimit", tag, event.Steps) + "\n"
		}
		return tr("tui.doneFinal", tag, event.Steps) + "\n"
	case agent.EventError:
		return tr("tui.eventError", tag, st.errText(event.Message)) + "\n"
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
// Если передан store, показываются заголовок задачи и эффективные workspaces.
func FormatSessions(sessions []storage.Session, currentID, lang string, stores ...*storage.Store) string {
	if len(sessions) == 0 {
		return i18n.T(lang, "tui.sessionsEmpty")
	}
	var store *storage.Store
	if len(stores) > 0 {
		store = stores[0]
	}
	var b strings.Builder
	b.WriteString(i18n.T(lang, "tui.sessionsHeader", len(sessions)))
	for _, s := range sessions {
		mark := " "
		if s.ID == currentID {
			mark = "*"
		}
		fmt.Fprintf(&b, "\n%s %s — %s [%s] (%s)", mark, s.ID, s.Title, s.Role, s.UpdatedAt)
		if links := sessionLinksText(store, s); links != "" {
			b.WriteString(" · " + links)
		}
	}
	return b.String()
}

// sessionLinksText собирает подписи связей сессии для списков и диалогов:
// проект, задача (источник/ссылка/заголовок) и workspaces (эффективные, если есть store).
func sessionLinksText(store *storage.Store, s storage.Session) string {
	parts := make([]string, 0, 3)
	if s.Project != "" {
		parts = append(parts, "project: "+s.Project)
	}
	var linkedTask *storage.Task
	if store != nil {
		if task, _, err := store.TaskForSession(s.ID); err == nil {
			linkedTask = task
		}
	}
	if s.TaskID != "" || linkedTask != nil {
		label := s.TaskID
		if linkedTask != nil {
			if linkedTask.Title != "" {
				label = linkedTask.Title
			} else {
				label = linkedTask.ID
			}
			if linkedTask.Source != "" {
				ref := linkedTask.Source
				if linkedTask.SourceRef != "" {
					ref += ":" + linkedTask.SourceRef
				}
				label = ref + " " + label
			}
		}
		parts = append(parts, "task: "+label)
	}
	ws := s.Workspaces
	if store != nil {
		if effective, err := store.EffectiveWorkspaces(s.ID); err == nil && len(effective) > 0 {
			ws = effective
		}
	}
	if len(ws) > 0 {
		parts = append(parts, "ws: "+strings.Join(ws, "; "))
	}
	return strings.Join(parts, " · ")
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

// FormatProjectDetails — детали проекта для info-диалога /projects
// (имя, пути, vcs, описание).
func FormatProjectDetails(p storage.Project) string {
	lines := []string{p.Name}
	for _, path := range p.Paths {
		lines = append(lines, "  "+path)
	}
	lines = append(lines, "vcs: "+p.VCS)
	if desc := strings.TrimSpace(p.Description); desc != "" {
		lines = append(lines, "", desc)
	}
	return strings.Join(lines, "\n")
}

// FormatWorkspaces — явные и эффективные workspaces сессии для /workspace.
func FormatWorkspaces(explicit, effective []string, lang string) string {
	lines := []string{i18n.T(lang, "tui.workspace.explicitHeader", len(explicit))}
	lines = appendWorkspaceLines(lines, explicit, lang)
	lines = append(lines, i18n.T(lang, "tui.workspace.effectiveHeader", len(effective)))
	lines = appendWorkspaceLines(lines, effective, lang)
	return strings.Join(lines, "\n")
}

func appendWorkspaceLines(lines []string, paths []string, lang string) []string {
	if len(paths) == 0 {
		return append(lines, "  "+i18n.T(lang, "tui.field.none"))
	}
	for _, p := range paths {
		lines = append(lines, "  "+p)
	}
	return lines
}

// FormatFavorites — список избранных каталогов для /favorite.
func FormatFavorites(favorites []string, lang string) string {
	if len(favorites) == 0 {
		return i18n.T(lang, "tui.favorite.empty")
	}
	lines := []string{i18n.T(lang, "tui.favorite.header", len(favorites))}
	for _, f := range favorites {
		lines = append(lines, "  "+f)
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

// FormatNoteDetails — содержимое заметки для info-диалога /knowledge
// (id, заголовок, теги, текст).
func FormatNoteDetails(note knowledge.Note) string {
	lines := []string{note.ID + " — " + note.Title}
	if len(note.Tags) > 0 {
		lines = append(lines, "["+strings.Join(note.Tags, ", ")+"]")
	}
	lines = append(lines, "", note.Content)
	return strings.Join(lines, "\n")
}

// FormatSessionDetails — сведения о сессии для /session: id, заголовок, роль,
// проект, задача, workspaces, число сообщений и сводка usage.
func FormatSessionDetails(store *storage.Store, s storage.Session, lang string) string {
	none := i18n.T(lang, "tui.field.none")
	project := s.Project
	if project == "" {
		project = none
	}
	taskText := none
	if store != nil {
		if task, _, err := store.TaskForSession(s.ID); err == nil && task != nil {
			ref := task.Source
			if task.SourceRef != "" {
				ref += ":" + task.SourceRef
			}
			title := task.Title
			if title == "" {
				title = task.ID
			}
			taskText = strings.TrimSpace(ref + " — " + title)
		}
	}
	lines := []string{
		i18n.T(lang, "tui.session.field.id", s.ID),
		i18n.T(lang, "tui.session.field.title", s.Title),
		i18n.T(lang, "tui.session.field.role", s.Role),
		i18n.T(lang, "tui.session.field.project", project),
		i18n.T(lang, "tui.session.field.task", taskText),
		i18n.T(lang, "tui.session.field.explicitWs", len(s.Workspaces)),
	}
	lines = appendWorkspaceLines(lines, s.Workspaces, lang)
	var effective []string
	if store != nil {
		if ws, err := store.EffectiveWorkspaces(s.ID); err == nil {
			effective = ws
		}
	}
	lines = append(lines, i18n.T(lang, "tui.session.field.effectiveWs", len(effective)))
	lines = appendWorkspaceLines(lines, effective, lang)
	if store != nil {
		if msgs, err := store.GetMessages(s.ID); err == nil {
			lines = append(lines, i18n.T(lang, "tui.session.field.messages", len(msgs)))
		}
		if stats, err := store.UsageStats(s.ID); err == nil && stats != nil {
			seconds := float64(stats.Totals.DurationMs) / 1000.0
			lines = append(lines,
				i18n.T(lang, "tui.session.usage.calls", stats.Totals.Calls),
				i18n.T(lang, "tui.session.usage.tokens", stats.Totals.PromptTokens, stats.Totals.CompletionTokens, stats.Totals.TotalTokens),
				i18n.T(lang, "tui.session.usage.duration", seconds))
		}
	}
	return strings.Join(lines, "\n")
}
