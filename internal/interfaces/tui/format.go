// Package tui — интерактивный TUI-чат ARES: line-режим и полноэкранный режим в стиле pi
// (ANSI-цвета, без внешних библиотек).
package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"ares/internal/agent"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/providers"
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
			switch event.StopReason {
			case agent.StopMaxSteps:
				return tr("tui.subagentEndLimit", tag, event.Agent, event.SessionID) + "\n"
			case agent.StopBudget:
				return tr("tui.subagentEndBudget", tag, event.Agent, event.SessionID) + "\n"
			}
			return tr("tui.subagentEndDone", tag, event.Agent, event.SessionID) + "\n"
		}
		msg := event.Error
		if msg == "" {
			msg = tr("tui.unknownError")
		}
		return tr("tui.subagentEndError", tag, event.Agent, st.errText(msg), event.SessionID) + "\n"
	case agent.EventDone:
		switch event.StopReason {
		case agent.StopMaxSteps:
			return tr("tui.doneLimit", tag, event.Steps) + "\n"
		case agent.StopBudget:
			return tr("tui.doneBudget", tag, event.Steps) + "\n"
		}
		return tr("tui.doneFinal", tag, event.Steps) + "\n"
	case agent.EventRetry:
		return tr("tui.eventRetry", tag, event.Attempt, st.muted(cleanSingleLine(event.Message))) + "\n"
	case agent.EventFallback:
		return tr("tui.eventFallback", tag, st.muted(cleanSingleLine(event.Message))) + "\n"
	case agent.EventFileDiff:
		// Diff-блок показывается только в полноэкранном TUI (blockDiff); line TUI
		// сохраняет прежний краткий вывод результата инструмента.
		return ""
	case agent.EventError:
		return tr("tui.eventError", tag, st.errText(event.Message)) + "\n"
	default:
		return ""
	}
}

// msToSeconds переводит миллисекунды в секунды для строк usage.
func msToSeconds(ms int64) float64 { return float64(ms) / 1000.0 }

// FormatUsageSummary — краткая сводка usage для TUI (строка-итог после хода).
func FormatUsageSummary(stats *storage.UsageStats, lang string) string {
	if stats == nil {
		return ""
	}
	models := "—"
	if len(stats.Models) > 0 {
		models = strings.Join(stats.Models, ", ")
	}
	t := stats.Totals
	parts := []string{i18n.T(lang, "tui.usageSummary",
		t.Calls, t.PromptTokens, t.CompletionTokens, t.ReasoningTokens,
		t.CacheReadTokens, t.TotalTokens, msToSeconds(t.DurationMs))}
	if t.CacheCreationTokens > 0 {
		parts = append(parts, i18n.T(lang, "tui.usageSummary.cacheWrite", t.CacheCreationTokens))
	}
	if stats.ToolCalls > 0 {
		parts = append(parts, i18n.T(lang, "tui.usageSummary.tools", stats.ToolCalls, msToSeconds(stats.ToolDurationMs)))
	}
	if t.CostUSD > 0 {
		parts = append(parts, i18n.T(lang, "tui.usageSummary.cost", fsutil.FormatCostUSD(t.CostUSD)))
	}
	parts = append(parts, i18n.T(lang, "tui.usageSummary.models", models))
	return strings.Join(parts, " · ")
}

// FormatUsageDetails — полная статистика сессии для /detail и Alt+D (плоский текст).
// role — роль сессии (пусто → «—»); субагенты входят в итоги (UsageStats рекурсивен).
func FormatUsageDetails(stats *storage.UsageStats, role, lang string) string {
	if stats == nil {
		return i18n.T(lang, "tui.detail.noData")
	}
	role = strings.TrimSpace(role)
	if role == "" {
		role = "—"
	}
	models := "—"
	if len(stats.Models) > 0 {
		models = strings.Join(stats.Models, ", ")
	}
	t := stats.Totals
	if t.Calls == 0 && stats.ToolCalls == 0 {
		return i18n.T(lang, "tui.detail.noData")
	}
	lines := []string{
		i18n.T(lang, "tui.detail.session", stats.SessionID, role, stats.Sessions),
		i18n.T(lang, "tui.detail.modelsLine", models),
		"",
		i18n.T(lang, "tui.detail.section.tokens"),
		i18n.T(lang, "tui.detail.calls", t.Calls),
		i18n.T(lang, "tui.detail.prompt", t.PromptTokens, t.CacheReadTokens, t.CacheCreationTokens),
		i18n.T(lang, "tui.detail.completion", t.CompletionTokens),
		i18n.T(lang, "tui.detail.reasoning", t.ReasoningTokens),
		i18n.T(lang, "tui.detail.total", t.TotalTokens),
		"",
		i18n.T(lang, "tui.detail.section.time"),
	}
	llmAvg := 0.0
	if t.Calls > 0 {
		llmAvg = msToSeconds(t.DurationMs) / float64(t.Calls)
	}
	lines = append(lines, i18n.T(lang, "tui.detail.timeLlm", msToSeconds(t.DurationMs), llmAvg))
	if stats.ToolCalls > 0 {
		lines = append(lines, i18n.T(lang, "tui.detail.timeTools", stats.ToolCalls, msToSeconds(stats.ToolDurationMs), msToSeconds(stats.ToolDurationMs)/float64(stats.ToolCalls)))
		for _, tool := range stats.Tools {
			avg := 0.0
			if tool.Calls > 0 {
				avg = msToSeconds(tool.DurationMs) / float64(tool.Calls)
			}
			lines = append(lines, i18n.T(lang, "tui.detail.toolLine", tool.Name, tool.Calls, msToSeconds(tool.DurationMs), avg))
		}
	} else {
		lines = append(lines, i18n.T(lang, "tui.detail.timeToolsNone"))
	}
	modelNames := make([]string, 0, len(stats.ByModel))
	for name := range stats.ByModel {
		modelNames = append(modelNames, name)
	}
	sort.Strings(modelNames)
	lines = append(lines, "", i18n.T(lang, "tui.detail.section.models"))
	for _, name := range modelNames {
		agg := stats.ByModel[name]
		if agg == nil {
			continue
		}
		label := name
		if strings.TrimSpace(label) == "" {
			label = "—"
		}
		line := i18n.T(lang, "tui.detail.modelLine", label, agg.Calls, agg.PromptTokens, agg.CompletionTokens,
			agg.CacheReadTokens, agg.CacheCreationTokens, agg.TotalTokens, msToSeconds(agg.DurationMs))
		if agg.CostUSD > 0 {
			line += i18n.T(lang, "tui.detail.modelCost", fsutil.FormatCostUSD(agg.CostUSD))
		}
		lines = append(lines, line)
	}
	if t.CostUSD > 0 {
		lines = append(lines, "", i18n.T(lang, "tui.detail.section.cost"), i18n.T(lang, "tui.detail.costTotal", fsutil.FormatCostUSD(t.CostUSD)))
		for _, name := range modelNames {
			agg := stats.ByModel[name]
			if agg == nil || agg.CostUSD <= 0 {
				continue
			}
			label := name
			if strings.TrimSpace(label) == "" {
				label = "—"
			}
			lines = append(lines, i18n.T(lang, "tui.detail.costLine", label, fsutil.FormatCostUSD(agg.CostUSD)))
		}
	}
	return strings.Join(lines, "\n")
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
		fmt.Fprintf(&b, "\n%s %s — %s [%s] (%s)", mark, cleanSingleLine(s.ID), cleanSingleLine(s.Title), cleanSingleLine(s.Role), cleanSingleLine(s.UpdatedAt))
		if links := sessionLinksText(store, s); links != "" {
			b.WriteString(" · " + cleanSingleLine(links))
		}
	}
	return b.String()
}

// singleLinePreview — однострочное превью текста без управляющих символов.
func singleLinePreview(text string, max int) string {
	text = sanitizeInput(text)
	return fsutil.CutRunes(strings.Join(strings.Fields(text), " "), max)
}

// treeRolePrefix — локализованная роль записи дерева: "user", "assistant",
// "tool <имя>", "compaction", "branch summary", "model", "thinking", "session".
func treeRolePrefix(e storage.Entry, lang string) string {
	kind := "entry"
	switch e.Kind {
	case "compaction":
		kind = "compaction"
	case "branch_summary":
		kind = "branchSummary"
	case "model_change":
		kind = "model"
	case "thinking_level_change":
		kind = "thinking"
	case "session_info":
		kind = "session"
	case "message":
		switch e.Message.Role {
		case "user", "assistant":
			kind = e.Message.Role
		case "tool":
			if name := singleLinePreview(e.Message.Name, 40); name != "" {
				return i18n.T(lang, "tui.tree.role.tool") + " " + name
			}
			kind = "tool"
		}
	}
	return i18n.T(lang, "tui.tree.role."+kind)
}

// treeEntryFullText — краткое превью содержимого записи дерева (без роли).
func treeEntryFullText(e storage.Entry, lang string) string {
	switch e.Kind {
	case "compaction":
		return singleLinePreview(e.Summary, 400)
	case "branch_summary":
		return singleLinePreview(e.Summary, 400)
	case "model_change":
		if e.Reset || (strings.TrimSpace(e.Provider) == "" && strings.TrimSpace(e.Model) == "") {
			return i18n.T(lang, "tui.tree.modelReset")
		}
		return singleLinePreview(strings.TrimSpace(e.Provider)+"/"+strings.TrimSpace(e.Model), 400)
	case "thinking_level_change":
		if lvl := strings.ToLower(strings.TrimSpace(e.Level)); lvl != "" {
			return singleLinePreview(lvl, 400)
		}
		return i18n.T(lang, "tui.thinking.unset")
	case "session_info":
		return singleLinePreview(e.Name, 400)
	case "message":
		text := singleLinePreview(e.Message.Content, 400)
		if e.Message.Role == "assistant" && text == "" && len(e.Message.ToolCalls) > 0 {
			names := make([]string, 0, len(e.Message.ToolCalls))
			for _, tc := range e.Message.ToolCalls {
				if n := strings.TrimSpace(tc.Function.Name); n != "" {
					names = append(names, n)
				}
			}
			return singleLinePreview(strings.Join(names, ", "), 400)
		}
		return text
	default:
		return singleLinePreview(e.Summary, 400)
	}
}

// treeEntryPreview — "роль: превью" записи дерева (заголовки действий, line-режим).
func treeEntryPreview(e storage.Entry, lang string) string {
	role := treeRolePrefix(e, lang) + ":"
	text := treeEntryFullText(e, lang)
	if text == "" {
		return role
	}
	return role + " " + text
}

// shortTimestamp — короткая метка времени записи (YYYY-MM-DDTHH:MM:SS):
// очищена от управляющих последовательностей, валидный UTF-8, обрезка по рунам.
func shortTimestamp(ts string) string {
	ts = strings.ToValidUTF8(sanitizeInput(ts), "\uFFFD")
	ts = strings.Join(strings.Fields(ts), " ")
	return fsutil.CutRunes(ts, 19)
}

// treeTime — время записи для правой колонки: HH:MM:SS для ISO-метки,
// иначе очищенный timestamp как есть.
func treeTime(ts string) string {
	clean := shortTimestamp(ts)
	if len(clean) >= 19 {
		ok := true
		for i := 0; i < 19; i++ {
			c := clean[i]
			switch i {
			case 4, 7:
				ok = c == '-'
			case 10:
				ok = c == 'T' || c == ' '
			case 13, 16:
				ok = c == ':'
			default:
				ok = c >= '0' && c <= '9'
			}
			if !ok {
				break
			}
		}
		if ok {
			return clean[11:19]
		}
	}
	return clean
}

// treeEntryRight — правая колонка записи дерева: время и метка [label].
func treeEntryRight(e storage.Entry, labels map[string]string) string {
	right := treeTime(e.Timestamp)
	if label := singleLinePreview(labels[e.ID], 80); label != "" {
		if right != "" {
			right += " · "
		}
		right += "[" + label + "]"
	}
	return right
}

// FormatSessionTree — текстовое дерево сессии для line-режима /tree: ветвление
// ├─/└─, роли, маркеры активной ветки (●), текущего листа (◉) и прочих записей
// (○), время и метка [label], в конце — подсказка о полноэкранном TUI.
func FormatSessionTree(entries []storage.Entry, active map[string]bool, labels map[string]string, leafID, lang string) string {
	lines := []string{i18n.T(lang, "tui.tree.line.header")}
	if len(entries) == 0 {
		lines = append(lines, "  "+i18n.T(lang, "tui.tree.line.empty"))
	}
	for _, row := range flattenTreeVisible(buildTreeForest(entries), nil, nil) {
		e := row.node.entry
		line := treeConnector(row) + treeMarker(e, active, leafID) + " " + treeEntryPreview(e, lang)
		if right := treeEntryRight(e, labels); right != "" {
			line += "  " + right
		}
		lines = append(lines, line)
	}
	lines = append(lines, "", i18n.T(lang, "tui.tree.line.hint"))
	return strings.Join(lines, "\n")
}

// sessionLinkedProjects возвращает список проектов сессии (legacy Project как fallback).
func sessionLinkedProjects(s storage.Session) []string {
	if len(s.Projects) > 0 {
		return append([]string(nil), s.Projects...)
	}
	if strings.TrimSpace(s.Project) != "" {
		return []string{s.Project}
	}
	return nil
}

// sessionLinksText собирает подписи связей сессии для списков и диалогов:
// проекты (joined), задача (источник/ссылка/заголовок), workspaces (эффективные,
// если есть store) и имена привязанных workspace.
func sessionLinksText(store *storage.Store, s storage.Session) string {
	parts := make([]string, 0, 4)
	if projects := sessionLinkedProjects(s); len(projects) > 0 {
		parts = append(parts, "project: "+strings.Join(projects, ", "))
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
	if len(s.WorkspaceNames) > 0 {
		parts = append(parts, "ws-names: "+strings.Join(s.WorkspaceNames, ", "))
	}
	return cleanSingleLine(strings.Join(parts, " · "))
}

// projectDescText — краткое описание проекта: VCS · явные пути · привязанные workspace.
func projectDescText(p storage.Project) string {
	parts := make([]string, 0, 3)
	if vcs := strings.TrimSpace(p.VCS); vcs != "" {
		parts = append(parts, vcs)
	}
	if len(p.Paths) > 0 {
		parts = append(parts, strings.Join(p.Paths, "; "))
	}
	if len(p.Workspaces) > 0 {
		parts = append(parts, "ws: "+strings.Join(p.Workspaces, ", "))
	}
	return strings.Join(parts, " · ")
}

// projectDescWithArchived добавляет локализованную пометку архивного проекта.
func projectDescWithArchived(p storage.Project, lang string) string {
	desc := projectDescText(p)
	if p.Archived {
		desc += i18n.T(lang, "tui.manage.archivedSuffix")
	}
	return desc
}

// FormatProjectToggles — список активных проектов и привязанных архивных с
// маркерами [x]/[ ] для line-режима /project.
func FormatProjectToggles(projects []storage.Project, linked []string, lang string) string {
	if len(projects) == 0 {
		return i18n.T(lang, "tui.projectsEmpty")
	}
	linkedSet := make(map[string]bool, len(linked))
	for _, name := range linked {
		linkedSet[strings.ToLower(name)] = true
	}
	lines := []string{i18n.T(lang, "tui.projectsHeader", len(projects))}
	for _, p := range projects {
		mark := "[ ]"
		if linkedSet[strings.ToLower(p.Name)] {
			mark = "[x]"
		}
		lines = append(lines, fmt.Sprintf("  %s %s — %s", mark, p.Name, projectDescWithArchived(p, lang)))
	}
	return strings.Join(lines, "\n")
}

// FormatProjectLinks — сведения /project list: список с маркерами и эффективные
// проекты сессии (включая проекты задачи).
func FormatProjectLinks(store *storage.Store, s storage.Session, lang string) string {
	projects := sessionProjectChoices(store, s)
	linked := sessionLinkedProjects(s)
	var lines []string
	if len(projects) == 0 {
		lines = append(lines, i18n.T(lang, "tui.projectsEmpty"))
	} else {
		linkedSet := make(map[string]bool, len(linked))
		for _, name := range linked {
			linkedSet[strings.ToLower(name)] = true
		}
		lines = append(lines, i18n.T(lang, "tui.projectsHeader", len(projects)))
		for _, p := range projects {
			mark := "[ ]"
			if linkedSet[strings.ToLower(p.Name)] {
				mark = "[x]"
			}
			lines = append(lines, fmt.Sprintf("  %s %s — %s", mark, p.Name, projectDescWithArchived(p, lang)))
		}
	}
	effective := []string{}
	if store != nil {
		if eff, err := store.EffectiveProjects(s.ID); err == nil {
			effective = eff
		}
	}
	lines = append(lines, i18n.T(lang, "tui.project.effectiveHeader", len(effective)))
	if len(effective) == 0 {
		lines = append(lines, "  "+i18n.T(lang, "tui.field.none"))
	} else {
		names := make([]string, 0, len(effective))
		for _, name := range effective {
			label := name
			if store != nil {
				if p, err := store.GetProject(name); err == nil && p != nil && p.Archived {
					label += i18n.T(lang, "tui.manage.archivedSuffix")
				}
			}
			names = append(names, label)
		}
		lines = append(lines, "  "+strings.Join(names, ", "))
	}
	return strings.Join(lines, "\n")
}

// sessionProjectChoices возвращает активные проекты и привязанные архивные.
func sessionProjectChoices(store *storage.Store, s storage.Session) []storage.Project {
	if store == nil {
		return nil
	}
	all, err := store.ListProjects()
	if err != nil {
		return nil
	}
	byName := make(map[string]storage.Project, len(all))
	for _, p := range all {
		byName[strings.ToLower(p.Name)] = p
	}
	out := make([]storage.Project, 0, len(all))
	for _, p := range all {
		if !p.Archived {
			out = append(out, p)
		}
	}
	for _, name := range sessionLinkedProjects(s) {
		if p, ok := byName[strings.ToLower(name)]; ok && p.Archived {
			out = append(out, p)
		}
	}
	return out
}

// sessionWorkspaceChoices возвращает активные workspace и привязанные архивные.
func sessionWorkspaceChoices(store *storage.Store, s storage.Session) []storage.Workspace {
	if store == nil {
		return nil
	}
	all, err := store.ListWorkspaces()
	if err != nil {
		return nil
	}
	byName := make(map[string]storage.Workspace, len(all))
	for _, ws := range all {
		byName[strings.ToLower(ws.Name)] = ws
	}
	linked := make(map[string]bool, len(s.WorkspaceNames))
	for _, name := range s.WorkspaceNames {
		linked[strings.ToLower(name)] = true
	}
	out := make([]storage.Workspace, 0, len(all))
	for _, ws := range all {
		if !ws.Archived {
			out = append(out, ws)
		}
	}
	for _, name := range s.WorkspaceNames {
		if ws, ok := byName[strings.ToLower(name)]; ok && ws.Archived {
			out = append(out, ws)
		} else if !ok && linked[strings.ToLower(name)] {
			out = append(out, storage.Workspace{Name: name, Archived: true})
		}
	}
	return out
}

// linkedWorkspaceEntries подбирает записи registry для имён сессии (с пометкой
// архивных; отсутствующие показываются только именем).
func linkedWorkspaceEntries(store *storage.Store, names []string) []storage.Workspace {
	if len(names) == 0 {
		return nil
	}
	byName := map[string]storage.Workspace{}
	if store != nil {
		if all, err := store.ListWorkspaces(); err == nil {
			for _, ws := range all {
				byName[strings.ToLower(ws.Name)] = ws
			}
		}
	}
	out := make([]storage.Workspace, 0, len(names))
	for _, name := range names {
		if ws, ok := byName[strings.ToLower(name)]; ok {
			out = append(out, ws)
		} else {
			out = append(out, storage.Workspace{Name: name})
		}
	}
	return out
}

// FormatWorkspaces — явные каталоги, привязанные именованные workspaces и
// эффективные workspaces сессии для /workspace.
func FormatWorkspaces(explicit []string, named []storage.Workspace, effective []string, lang string) string {
	lines := []string{i18n.T(lang, "tui.workspace.explicitHeader", len(explicit))}
	lines = appendWorkspaceLines(lines, explicit, lang)
	lines = append(lines, i18n.T(lang, "tui.workspace.namedHeader", len(named)))
	if len(named) == 0 {
		lines = append(lines, "  "+i18n.T(lang, "tui.field.none"))
	} else {
		for _, ws := range named {
			line := "  " + cleanSingleLine(ws.Name)
			if strings.TrimSpace(ws.Path) != "" {
				line += " — " + cleanSingleLine(ws.Path)
			}
			if ws.Archived {
				line += i18n.T(lang, "tui.manage.archivedSuffix")
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, i18n.T(lang, "tui.workspace.effectiveHeader", len(effective)))
	lines = appendWorkspaceLines(lines, effective, lang)
	return strings.Join(lines, "\n")
}

func appendWorkspaceLines(lines []string, paths []string, lang string) []string {
	if len(paths) == 0 {
		return append(lines, "  "+i18n.T(lang, "tui.field.none"))
	}
	for _, p := range paths {
		lines = append(lines, "  "+cleanSingleLine(p))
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
// проект, задача, workspaces, число сообщений и сводка usage. В строке модели сессии
// показывается провайдер (id пресета по api/baseURL), а не API-тип: список провайдеров
// можно передать (provs), иначе берутся встроенные пресеты.
func FormatSessionDetails(store *storage.Store, s storage.Session, lang string, provs ...[]providers.Provider) string {
	list := providers.Presets()
	if len(provs) > 0 && len(provs[0]) > 0 {
		list = provs[0]
	}
	none := i18n.T(lang, "tui.field.none")
	project := cleanSingleLine(strings.Join(sessionLinkedProjects(s), ", "))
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
	taskText = cleanSingleLine(taskText)
	lines := []string{
		i18n.T(lang, "tui.session.field.id", cleanSingleLine(s.ID)),
		i18n.T(lang, "tui.session.field.title", cleanSingleLine(s.Title)),
		i18n.T(lang, "tui.session.field.role", cleanSingleLine(s.Role)),
		i18n.T(lang, "tui.session.field.project", project),
		i18n.T(lang, "tui.session.field.task", taskText),
		i18n.T(lang, "tui.session.field.explicitWs", len(s.Workspaces)),
	}
	lines = appendWorkspaceLines(lines, s.Workspaces, lang)
	named := linkedWorkspaceEntries(store, s.WorkspaceNames)
	lines = append(lines, i18n.T(lang, "tui.session.field.workspaceNames", len(named)))
	if len(named) == 0 {
		lines = append(lines, "  "+none)
	} else {
		for _, ws := range named {
			line := "  " + cleanSingleLine(ws.Name)
			if strings.TrimSpace(ws.Path) != "" {
				line += " — " + cleanSingleLine(ws.Path)
			}
			if ws.Archived {
				line += i18n.T(lang, "tui.manage.archivedSuffix")
			}
			lines = append(lines, line)
		}
	}
	var effective []string
	if store != nil {
		if ws, err := store.EffectiveWorkspaces(s.ID); err == nil {
			effective = ws
		}
	}
	lines = append(lines, i18n.T(lang, "tui.session.field.effectiveWs", len(effective)))
	lines = appendWorkspaceLines(lines, effective, lang)
	if store != nil {
		if ss, err := store.ActiveSessionSettings(s.ID); err == nil {
			if ss.HasModel {
				modelText := providerRef(list, ss.Provider, ss.BaseURL) + "/" + ss.Model
				if base := displayURL(ss.BaseURL); base != "" {
					modelText += " · " + base
				}
				lines = append(lines, i18n.T(lang, "tui.session.field.sessionModel", cleanSingleLine(modelText)))
			}
			if ss.HasThinking {
				lines = append(lines, i18n.T(lang, "tui.session.field.sessionThinking", thinkingLabel(ss.ReasoningEffort, lang)))
			}
		}
		if msgs, err := store.GetMessages(s.ID); err == nil {
			lines = append(lines, i18n.T(lang, "tui.session.field.messages", len(msgs)))
		}
		if stats, err := store.UsageStats(s.ID); err == nil && stats != nil {
			seconds := msToSeconds(stats.Totals.DurationMs)
			lines = append(lines,
				i18n.T(lang, "tui.session.usage.calls", stats.Totals.Calls),
				i18n.T(lang, "tui.session.usage.tokens", stats.Totals.PromptTokens, stats.Totals.CompletionTokens, stats.Totals.TotalTokens),
				i18n.T(lang, "tui.session.usage.cache", stats.Totals.CacheReadTokens, stats.Totals.CacheCreationTokens),
				i18n.T(lang, "tui.session.usage.duration", seconds))
			if stats.ToolCalls > 0 {
				lines = append(lines, i18n.T(lang, "tui.session.usage.tools", stats.ToolCalls, msToSeconds(stats.ToolDurationMs)))
			}
			if stats.Totals.CostUSD > 0 {
				lines = append(lines, i18n.T(lang, "tui.session.usage.cost", fsutil.FormatCostUSD(stats.Totals.CostUSD)))
			}
		}
	}
	return strings.Join(lines, "\n")
}
