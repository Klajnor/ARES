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
	case agent.EventRetry:
		return tr("tui.eventRetry", tag, event.Attempt, st.muted(cleanSingleLine(event.Message))) + "\n"
	case agent.EventError:
		return tr("tui.eventError", tag, st.errText(event.Message)) + "\n"
	default:
		return ""
	}
}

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
		t.CacheReadTokens, t.TotalTokens, float64(t.DurationMs)/1000.0)}
	if t.CacheCreationTokens > 0 {
		parts = append(parts, fmt.Sprintf("cache_write=%d", t.CacheCreationTokens))
	}
	if stats.ToolCalls > 0 {
		parts = append(parts, i18n.T(lang, "tui.usageSummary.tools", stats.ToolCalls, float64(stats.ToolDurationMs)/1000.0))
	}
	if t.CostUSD > 0 {
		parts = append(parts, i18n.T(lang, "tui.usageSummary.cost", t.CostUSD))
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
	secs := func(ms int64) float64 { return float64(ms) / 1000.0 }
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
		llmAvg = secs(t.DurationMs) / float64(t.Calls)
	}
	lines = append(lines, i18n.T(lang, "tui.detail.timeLlm", secs(t.DurationMs), llmAvg))
	if stats.ToolCalls > 0 {
		lines = append(lines, i18n.T(lang, "tui.detail.timeTools", stats.ToolCalls, secs(stats.ToolDurationMs), secs(stats.ToolDurationMs)/float64(stats.ToolCalls)))
		for _, tool := range stats.Tools {
			avg := 0.0
			if tool.Calls > 0 {
				avg = secs(tool.DurationMs) / float64(tool.Calls)
			}
			lines = append(lines, i18n.T(lang, "tui.detail.toolLine", tool.Name, tool.Calls, secs(tool.DurationMs), avg))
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
			agg.CacheReadTokens, agg.CacheCreationTokens, agg.TotalTokens, secs(agg.DurationMs))
		if agg.CostUSD > 0 {
			line += i18n.T(lang, "tui.detail.modelCost", agg.CostUSD)
		}
		lines = append(lines, line)
	}
	if t.CostUSD > 0 {
		lines = append(lines, "", i18n.T(lang, "tui.detail.section.cost"), i18n.T(lang, "tui.detail.costTotal", t.CostUSD))
		for _, name := range modelNames {
			agg := stats.ByModel[name]
			if agg == nil || agg.CostUSD <= 0 {
				continue
			}
			label := name
			if strings.TrimSpace(label) == "" {
				label = "—"
			}
			lines = append(lines, i18n.T(lang, "tui.detail.costLine", label, agg.CostUSD))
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

// treeRow — запись дерева сессии в порядке DFS с глубиной отступа.
type treeRow struct {
	entry storage.Entry
	depth int
}

// flattenTreeEntries строит обход дерева записей (DFS, порядок файла среди соседей):
// корни — записи с пустым или неизвестным родителем; записи из циклов не теряются.
func flattenTreeEntries(entries []storage.Entry) []treeRow {
	known := make(map[string]bool, len(entries))
	for _, e := range entries {
		known[e.ID] = true
	}
	children := make(map[string][]int)
	roots := make([]int, 0)
	for i, e := range entries {
		if e.ParentID != "" && e.ParentID != e.ID && known[e.ParentID] {
			children[e.ParentID] = append(children[e.ParentID], i)
		} else {
			roots = append(roots, i)
		}
	}
	rows := make([]treeRow, 0, len(entries))
	visited := make([]bool, len(entries))
	var walk func(i, depth int)
	walk = func(i, depth int) {
		if i < 0 || i >= len(entries) || visited[i] {
			return
		}
		visited[i] = true
		rows = append(rows, treeRow{entry: entries[i], depth: depth})
		for _, c := range children[entries[i].ID] {
			walk(c, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	for i := range entries {
		if !visited[i] {
			walk(i, 0)
		}
	}
	return rows
}

// singleLinePreview — однострочное превью текста без управляющих символов.
func singleLinePreview(text string, max int) string {
	text = sanitizeInput(text)
	return fsutil.CutRunes(strings.Join(strings.Fields(text), " "), max)
}

// treeEntryPreview — локализованный вид/роль записи дерева и краткое превью.
func treeEntryPreview(e storage.Entry, lang string) string {
	kind := "entry"
	text := ""
	switch e.Kind {
	case "compaction":
		kind = "compaction"
		text = singleLinePreview(e.Summary, 80)
	case "branch_summary":
		kind = "branchSummary"
		text = singleLinePreview(e.Summary, 80)
	case "model_change":
		kind = "modelChange"
		text = singleLinePreview(strings.TrimSpace(e.Provider)+"/"+strings.TrimSpace(e.Model), 80)
	case "thinking_level_change":
		kind = "thinkingLevel"
		if lvl := strings.ToLower(strings.TrimSpace(e.Level)); lvl != "" {
			text = singleLinePreview(lvl, 80)
		} else {
			text = i18n.T(lang, "tui.thinking.unset")
		}
	case "session_info":
		kind = "sessionInfo"
		text = singleLinePreview(e.Name, 80)
	case "message":
		role := e.Message.Role
		switch role {
		case "user", "assistant", "tool":
			kind = role
		}
		text = singleLinePreview(e.Message.Content, 80)
		switch role {
		case "tool":
			if name := singleLinePreview(e.Message.Name, 40); name != "" {
				if text != "" {
					text = name + ": " + text
				} else {
					text = name
				}
			}
		case "assistant":
			if text == "" && len(e.Message.ToolCalls) > 0 {
				names := make([]string, 0, len(e.Message.ToolCalls))
				for _, tc := range e.Message.ToolCalls {
					if n := strings.TrimSpace(tc.Function.Name); n != "" {
						names = append(names, n)
					}
				}
				text = singleLinePreview(strings.Join(names, ", "), 80)
			}
		}
	default:
		text = singleLinePreview(e.Summary, 80)
	}
	prefix := "[" + i18n.T(lang, "tui.tree.kind."+kind) + "]"
	if text == "" {
		return prefix
	}
	return prefix + " " + text
}

// treeEntryLabel — строка записи в диалоге дерева: отступ, маркер активной ветки и превью.
func treeEntryLabel(e storage.Entry, depth int, active bool, lang string) string {
	marker := "  "
	if active {
		marker = "● "
	}
	return strings.Repeat("  ", depth) + marker + treeEntryPreview(e, lang)
}

// shortTimestamp — короткая метка времени записи (YYYY-MM-DDTHH:MM:SS):
// очищена от управляющих последовательностей, валидный UTF-8, обрезка по рунам.
func shortTimestamp(ts string) string {
	ts = strings.ToValidUTF8(sanitizeInput(ts), "\uFFFD")
	ts = strings.Join(strings.Fields(ts), " ")
	return fsutil.CutRunes(ts, 19)
}

// treeEntryDesc — вторая колонка записи дерева: время и метка [label].
func treeEntryDesc(e storage.Entry, labels map[string]string) string {
	desc := shortTimestamp(e.Timestamp)
	if label := singleLinePreview(labels[e.ID], 80); label != "" {
		if desc != "" {
			desc += " · "
		}
		desc += "[" + label + "]"
	}
	return desc
}

// FormatSessionTree — текстовое дерево сессии для line-режима /tree: отступы по
// глубине, «●» на активной ветке, вид/роль с превью, время и метка [label],
// в конце — подсказка о полноэкранном TUI.
func FormatSessionTree(entries []storage.Entry, active map[string]bool, labels map[string]string, lang string) string {
	rows := flattenTreeEntries(entries)
	lines := []string{i18n.T(lang, "tui.tree.line.header")}
	if len(rows) == 0 {
		lines = append(lines, "  "+i18n.T(lang, "tui.tree.line.empty"))
	}
	for _, row := range rows {
		marker := "  "
		if active[row.entry.ID] {
			marker = "● "
		}
		line := strings.Repeat("  ", row.depth) + marker + treeEntryPreview(row.entry, lang)
		if desc := treeEntryDesc(row.entry, labels); desc != "" {
			line += "  (" + desc + ")"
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

// projectDescText — краткое описание проекта: VCS · пути.
func projectDescText(p storage.Project) string {
	return strings.TrimSpace(p.VCS + " · " + strings.Join(p.Paths, "; "))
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
		linkedSet[name] = true
	}
	lines := []string{i18n.T(lang, "tui.projectsHeader", len(projects))}
	for _, p := range projects {
		mark := "[ ]"
		if linkedSet[p.Name] {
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
			linkedSet[name] = true
		}
		lines = append(lines, i18n.T(lang, "tui.projectsHeader", len(projects)))
		for _, p := range projects {
			mark := "[ ]"
			if linkedSet[p.Name] {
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
		byName[p.Name] = p
	}
	out := make([]storage.Project, 0, len(all))
	for _, p := range all {
		if !p.Archived {
			out = append(out, p)
		}
	}
	for _, name := range sessionLinkedProjects(s) {
		if p, ok := byName[name]; ok && p.Archived {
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
		byName[ws.Name] = ws
	}
	linked := make(map[string]bool, len(s.WorkspaceNames))
	for _, name := range s.WorkspaceNames {
		linked[name] = true
	}
	out := make([]storage.Workspace, 0, len(all))
	for _, ws := range all {
		if !ws.Archived {
			out = append(out, ws)
		}
	}
	for _, name := range s.WorkspaceNames {
		if ws, ok := byName[name]; ok && ws.Archived {
			out = append(out, ws)
		} else if !ok && linked[name] {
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
				byName[ws.Name] = ws
			}
		}
	}
	out := make([]storage.Workspace, 0, len(names))
	for _, name := range names {
		if ws, ok := byName[name]; ok {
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
// проект, задача, workspaces, число сообщений и сводка usage.
func FormatSessionDetails(store *storage.Store, s storage.Session, lang string) string {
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
				modelText := ss.Provider + "/" + ss.Model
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
			seconds := float64(stats.Totals.DurationMs) / 1000.0
			lines = append(lines,
				i18n.T(lang, "tui.session.usage.calls", stats.Totals.Calls),
				i18n.T(lang, "tui.session.usage.tokens", stats.Totals.PromptTokens, stats.Totals.CompletionTokens, stats.Totals.TotalTokens),
				i18n.T(lang, "tui.session.usage.cache", stats.Totals.CacheReadTokens, stats.Totals.CacheCreationTokens),
				i18n.T(lang, "tui.session.usage.duration", seconds))
			if stats.ToolCalls > 0 {
				lines = append(lines, i18n.T(lang, "tui.session.usage.tools", stats.ToolCalls, float64(stats.ToolDurationMs)/1000.0))
			}
			if stats.Totals.CostUSD > 0 {
				lines = append(lines, i18n.T(lang, "tui.session.usage.cost", stats.Totals.CostUSD))
			}
		}
	}
	return strings.Join(lines, "\n")
}
