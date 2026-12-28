package tui

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"ares/internal/agent"
	"ares/internal/buildinfo"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/tools"
)

// blockKind — вид блока транскрипта.
type blockKind int

// Виды блоков транскрипта.
const (
	blockUser blockKind = iota
	blockAssistant
	blockToolStart
	blockToolResult
	blockEvent
	blockPlain
	blockError
	blockUsage
	blockQuestion
	blockDiff
	blockLogo
)

// block — элемент транскрипта. Хранит исходные данные, а в строки кадра
// разворачивается при отрисовке: смена размера окна не ломает переносы.
type block struct {
	kind    blockKind
	role    agent.RoleName
	name    string
	args    string
	text    string
	options []tools.AskUserOption // варианты ответа блока вопроса ask_user
	ev      agent.AgentEvent
}

// spinnerFrames — кадры спиннера работающего агента.
var spinnerFrames = []string{"|", "/", "-", `\`}

// renderer — рендер содержимого кадра (шапка, транскрипт) в стиле pi.
type renderer struct {
	th    *Theme
	lang  string
	width int
	// verboseTools — подробный вывод тулов (Ctrl+O): полные аргументы и результаты
	// (до verboseToolBlockLimit рун на блок) вместо свёрнутых 200/400 рун.
	verboseTools bool
}

// newRenderer создаёт рендерер для заданной ширины кадра.
func newRenderer(th *Theme, lang string, width int) *renderer {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	if width < 10 {
		width = 10
	}
	return &renderer{th: th, lang: lang, width: width}
}

func (r *renderer) tr(key string, args ...any) string { return i18n.T(r.lang, key, args...) }

// themeStyler — оформление фрагментов событий цветами темы.
type themeStyler struct{ th *Theme }

func (s themeStyler) tag(role agent.RoleName) string {
	return s.th.Style("["+string(role)+"]", RoleAccent)
}
func (s themeStyler) tool(name string) string  { return s.th.Style(name, RoleToolTitle) }
func (s themeStyler) muted(text string) string { return s.th.Style(text, RoleToolOutput) }
func (s themeStyler) agent(role agent.RoleName) string {
	return s.th.Style(string(role), RoleSuccess)
}
func (s themeStyler) errText(text string) string { return s.th.Style(text, RoleError) }

// headerLine — шапка кадра:
// «АРЭС <version> · <provider>/<model> · workspace: <путь> · сессия: <id|новая>»
// (версия приходит уже в виде «vX.Y.Z»/«dev» из displayVersion).
func (r *renderer) headerLine(version, provider, model, workspace, session string) string {
	text := sanitizeText(r.tr("tui.fs.header", version, provider+"/"+model, workspace, session))
	line := PadRight(Truncate(text, r.width), r.width)
	return r.th.OpenBg(RoleSelectedBg) + r.th.Open(RoleHeaderTitle) + line + r.th.Close()
}

// spinnerLine — строка-спиннер во время работы агента.
func (r *renderer) spinnerLine(frame int) string {
	f := spinnerFrames[frame%len(spinnerFrames)]
	text := f + " " + r.tr("tui.thinking")
	return r.th.Style(Truncate(text, r.width), RoleThinking)
}

// sanitizeEvent вычищает текстовые поля события: они приходят из недоверенных
// источников (ответ модели, результаты инструментов, ошибки) и попадают в кадр.
func sanitizeEvent(ev agent.AgentEvent) agent.AgentEvent {
	ev.Text = sanitizeText(ev.Text)
	ev.Name = sanitizeText(ev.Name)
	ev.Result = sanitizeText(ev.Result)
	ev.Description = sanitizeText(ev.Description)
	ev.Message = sanitizeText(ev.Message)
	ev.Error = sanitizeText(ev.Error)
	return ev
}

// BlockLines разворачивает блок транскрипта в строки кадра. Текст блока
// очищается от управляющих последовательностей (кроме SGR): чужой вывод не
// должен очищать экран или двигать курсор в полноэкранном режиме.
func (r *renderer) BlockLines(b block) []string {
	b.text = sanitizeText(b.text)
	b.name = sanitizeText(b.name)
	b.args = sanitizeText(b.args)
	if len(b.options) > 0 {
		opts := make([]tools.AskUserOption, len(b.options))
		for i, o := range b.options {
			opts[i] = tools.AskUserOption{Label: sanitizeText(o.Label), Description: sanitizeText(o.Description)}
		}
		b.options = opts
	}
	b.ev = sanitizeEvent(b.ev)
	switch b.kind {
	case blockUser:
		return r.userLines(b.text)
	case blockAssistant:
		return r.assistantLines(b.role, b.text)
	case blockToolStart:
		return r.toolStartLines(b.role, b.name, b.args)
	case blockToolResult:
		return r.toolResultLines(b.role, b.text)
	case blockEvent:
		return r.eventLines(b.ev)
	case blockError:
		return r.errorLines(b.text)
	case blockUsage:
		return r.plainLines(b.text, RoleDim)
	case blockQuestion:
		return r.questionLines(b.text, b.options)
	case blockDiff:
		return r.diffBlockLines(b.role, b.name, b.text, r.verboseTools)
	case blockLogo:
		return r.logoLines()
	default:
		return r.plainLines(b.text, RoleText)
	}
}

// verboseCollapsedDiffLines — сколько строк diff показывается без Ctrl+O.
const verboseCollapsedDiffLines = 40

// diffBlockLines рисует блок изменений файла: заголовок «[role] ● diff <путь>»
// и тело diff с подсветкой + (RoleSuccess), - (RoleError), @@ (RoleMuted).
// В обычном режиме показываются первые 40 строк diff + пометка, в verboseTools
// (Ctrl+O) — все строки (они уже ограничены лимитами buildLineDiff).
func (r *renderer) diffBlockLines(role agent.RoleName, name, text string, verbose bool) []string {
	tag := r.toolRoleTag(role)
	title := tag + r.th.Style("●", RoleToolTitle) + " " + r.th.Style("diff "+name, RoleToolTitle)
	out := WordWrap(title, r.width)
	body := strings.TrimSuffix(text, "\n")
	if body == "" {
		return out
	}
	lines := strings.Split(body, "\n")
	omitted := 0
	if !verbose && len(lines) > verboseCollapsedDiffLines {
		omitted = len(lines) - verboseCollapsedDiffLines
		lines = lines[:verboseCollapsedDiffLines]
	}
	indent := "  "
	wrapW := maxInt(4, r.width-len(indent))
	for _, ln := range lines {
		style := RoleToolOutput
		switch {
		case strings.HasPrefix(ln, "+"):
			style = RoleSuccess
		case strings.HasPrefix(ln, "-"):
			style = RoleError
		case strings.HasPrefix(ln, "@@"):
			style = RoleMuted
		}
		for _, w := range WordWrap(ln, wrapW) {
			out = append(out, indent+r.th.Style(w, style))
		}
	}
	if omitted > 0 {
		more := r.tr("tui.diff.more", omitted)
		for _, w := range WordWrap(more, wrapW) {
			out = append(out, indent+r.th.Style(w, RoleMuted))
		}
	}
	return out
}

// questionLines — вопрос ask_user: локализованный префикс «? Agent asks: …»,
// затем (если есть) пронумерованные варианты «1) label — description».
func (r *renderer) questionLines(text string, options []tools.AskUserOption) []string {
	full := r.tr("tui.question.block", text)
	w := maxInt(4, r.width-2)
	out := make([]string, 0, 2+len(options))
	for _, ln := range WordWrap(full, w) {
		out = append(out, " "+r.th.Style(ln, RoleAccent))
	}
	for i, opt := range options {
		line := strconv.Itoa(i+1) + ") " + opt.Label
		if strings.TrimSpace(opt.Description) != "" {
			line += " — " + opt.Description
		}
		for _, ln := range WordWrap(line, w-2) {
			out = append(out, "   "+r.th.Style(ln, RoleDim))
		}
	}
	return append(out, "")
}

// userLines — сообщение пользователя: полоса «▌ » цветом accent и фон userBg.
func (r *renderer) userLines(text string) []string {
	bar := r.th.Style("▌", RoleAccent)
	body := WordWrap(text, r.width-2)
	out := make([]string, 0, len(body)+1)
	for _, ln := range body {
		padded := PadRight(Truncate(ln, r.width-2), r.width-2)
		out = append(out, bar+" "+r.th.OpenBg(RoleUserBg)+r.th.Open(RoleUserText)+padded+r.th.Close())
	}
	return append(out, "")
}

// assistantLines — ответ ассистента: метка роли и markdown-минимум. Первая
// строка блока несёт метку роли, поэтому её текст переносится на ширину метки
// уже остальных: иначе строка выходит за окно и хвост абзаца теряется при
// сборке кадра. Если метка не оставляет места тексту, она выносится отдельной
// строкой.
func (r *renderer) assistantLines(role agent.RoleName, text string) []string {
	label := r.th.Style("["+string(role)+"]", RoleAccent)
	labelW := StringWidth(label) + 1 // метка и пробел после неё
	standalone := r.width-labelW < 4
	var md []string
	if standalone {
		md = r.mdLines(text, func(int) int { return r.width - 2 })
	} else {
		md = r.mdLines(text, func(row int) int {
			if row == 0 {
				return r.width - labelW
			}
			return r.width - 2
		})
	}
	out := make([]string, 0, len(md)+2)
	if standalone {
		out = append(out, Truncate(label, r.width))
	}
	for i, ln := range md {
		if i == 0 && !standalone {
			out = append(out, label+" "+ln)
		} else {
			out = append(out, "  "+ln)
		}
	}
	return append(out, "")
}

// mdLines — минимальный markdown: заголовки, блоки кода, списки, инлайн-код и **жирный**.
// widthAt(row) возвращает ширину текста очередной строки блока (0 — первая).
func (r *renderer) mdLines(text string, widthAt func(row int) int) []string {
	var out []string
	var code []string
	inCode := false
	flushCode := func() {
		out = append(out, r.codeLines(code, len(out), widthAt)...)
		code = nil
	}
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "```") {
			if inCode {
				flushCode()
				inCode = false
			} else {
				inCode = true
				code = nil
			}
			continue
		}
		if inCode {
			code = append(code, ln)
			continue
		}
		out = append(out, r.mdLine(ln, len(out), widthAt)...)
	}
	if inCode {
		flushCode()
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

// mdLine разворачивает одну строку markdown; base — номер строки блока, с
// которой начинается вывод этой логической строки.
func (r *renderer) mdLine(ln string, base int, widthAt func(row int) int) []string {
	trimmed := strings.TrimLeft(ln, " ")
	indent := ln[:len(ln)-len(trimmed)]
	indentW := StringWidth(indent)
	if heading, ok := headingText(trimmed); ok {
		var out []string
		for _, w := range wrapAt(heading, base, indentW, 0, widthAt) {
			out = append(out, indent+r.th.Bold(r.th.Style(w, RoleAccent)))
		}
		return out
	}
	if item, ok := bulletText(trimmed); ok {
		var out []string
		marker := r.th.Style("• ", RoleAccent)
		for _, w := range wrapAt(r.inline(item), base, indentW, 2, widthAt) {
			out = append(out, indent+marker+w)
		}
		return out
	}
	return wrapAt(r.inline(ln), base, 0, 0, widthAt)
}

// wrapAt переносит текст блока по словам: к ширине очередной строки блока
// добавляются отступ indent и резерв reserve (рамка блока кода, метка списка).
func wrapAt(text string, base, indent, reserve int, widthAt func(row int) int) []string {
	return WordWrapFunc(text, func(row int) int {
		return maxInt(4, widthAt(base+row)-indent-reserve)
	})
}

// codeLines — блок кода: рамка borderMuted, текст toolOutput.
func (r *renderer) codeLines(lines []string, base int, widthAt func(row int) int) []string {
	bar := r.th.Style("│", RoleBorderMuted)
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		for _, w := range wrapAt(ln, base+len(out), 0, 2, widthAt) {
			out = append(out, bar+" "+r.th.Style(w, RoleToolOutput))
		}
	}
	if len(out) == 0 {
		out = append(out, bar)
	}
	return out
}

// inline применяет инлайн-разметку: `код` → accent, **жирный** → жирный.
func (r *renderer) inline(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "**"):
			if end := strings.Index(s[i+2:], "**"); end > 0 {
				b.WriteString(r.th.Bold(s[i+2 : i+2+end]))
				i += 2 + end + 2
				continue
			}
		case s[i] == '`':
			if end := strings.Index(s[i+1:], "`"); end > 0 {
				b.WriteString(r.th.Style(s[i+1:i+1+end], RoleAccent))
				i += 1 + end + 1
				continue
			}
		}
		// Обычный символ (в UTF-8 — целиком).
		j := i + 1
		for j < len(s) && s[j]&0xc0 == 0x80 {
			j++
		}
		b.WriteString(s[i:j])
		i = j
	}
	return b.String()
}

// headingText выделяет текст заголовка «# ...».
func headingText(s string) (string, bool) {
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	rest := strings.TrimLeft(s, "#")
	if rest == "" || !strings.HasPrefix(rest, " ") {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// bulletText выделяет текст пункта списка «- ...» / «* ...».
func bulletText(s string) (string, bool) {
	for _, mark := range []string{"- ", "* "} {
		if strings.HasPrefix(s, mark) {
			return strings.TrimSpace(s[len(mark):]), true
		}
	}
	return "", false
}

// verboseToolBlockLimit — предел текста одного тул-блока в подробном режиме (Ctrl+O).
const verboseToolBlockLimit = 20000

// toolRoleTag — подпись роли «[worker] » для тул-блоков (пусто, если роль не задана).
func (r *renderer) toolRoleTag(role agent.RoleName) string {
	if role == "" {
		return ""
	}
	return r.th.Style("["+string(role)+"]", RoleAccent) + " "
}

// prettyToolArgs пытается отформатировать JSON аргументов; при ошибке возвращает текст как есть.
func prettyToolArgs(args string) string {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return args
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(args), "", "  "); err != nil {
		return args
	}
	return buf.String()
}

// toolStartLines — вызов инструмента: «[role] ● <name> <args>» (свёрнуто: аргументы до
// 200 рун в строке) или «[role] ● <name>» + полные аргументы ниже (verboseTools).
func (r *renderer) toolStartLines(role agent.RoleName, name, args string) []string {
	tag := r.toolRoleTag(role)
	if !r.verboseTools {
		body := tag + r.th.Style("●", RoleToolTitle) + " " + r.th.Style(name, RoleToolTitle)
		if strings.TrimSpace(args) != "" {
			shown := strings.ReplaceAll(fsutil.TruncateLang(args, 200, r.lang), "\n", " ")
			body += " " + r.th.Style(shown, RoleMuted)
		}
		return WordWrap(body, r.width)
	}
	out := WordWrap(tag+r.th.Style("●", RoleToolTitle)+" "+r.th.Style(name, RoleToolTitle), r.width)
	if strings.TrimSpace(args) == "" {
		return out
	}
	prefix := strings.Repeat(" ", StringWidth(tag)+2)
	avail := r.width - StringWidth(prefix)
	if avail < 4 {
		prefix = " "
		avail = maxInt(1, r.width-1)
	}
	for _, ln := range strings.Split(prettyToolArgs(fsutil.Truncate(args, verboseToolBlockLimit)), "\n") {
		if strings.TrimSpace(ln) == "" {
			out = append(out, "")
			continue
		}
		for _, w := range WordWrap(ln, avail) {
			out = append(out, prefix+r.th.Style(w, RoleMuted))
		}
	}
	return out
}

// toolResultLines — результат инструмента: «  [role] ↳ <result>» цветом toolOutput.
// Свёрнуто (по умолчанию) текст обрезается до 400 рун; в verboseTools — до 20000 рун.
func (r *renderer) toolResultLines(role agent.RoleName, text string) []string {
	tag := r.toolRoleTag(role)
	shown := fsutil.TruncateLang(text, 400, r.lang)
	if r.verboseTools {
		shown = fsutil.Truncate(text, verboseToolBlockLimit)
	}
	arrow := r.th.Style("↳", RoleToolOutput)
	firstPrefix := "  " + tag + arrow + " "
	if StringWidth(firstPrefix) > r.width-4 {
		firstPrefix = "  " + arrow + " "
	}
	firstWrap := maxInt(4, r.width-6-StringWidth(tag))
	var out []string
	lines := strings.Split(shown, "\n")
	for i, ln := range lines {
		prefix := "    "
		wrap := maxInt(4, r.width-6)
		if i == 0 {
			prefix = firstPrefix
			wrap = firstWrap
		}
		for _, w := range WordWrap(ln, wrap) {
			out = append(out, prefix+r.th.Style(w, RoleToolOutput))
		}
	}
	if len(out) == 0 {
		out = append(out, strings.TrimSuffix(firstPrefix, " "))
	}
	return out
}

// eventLines — событие цикла агента (subagent/done/error) с цветами темы.
// Собранный текст (в него подмешиваются аргументы события) чистится ещё раз:
// SGR темы сохраняются, чужие escape-последовательности отбрасываются.
func (r *renderer) eventLines(ev agent.AgentEvent) []string {
	text := eventText(ev, r.lang, themeStyler{th: r.th})
	text = strings.Trim(sanitizeText(text), "\n")
	if text == "" {
		return nil
	}
	return append(WordWrap(text, r.width), "")
}

// errorLines — блок ошибки (красная полоса + текст).
func (r *renderer) errorLines(text string) []string {
	bar := r.th.Style("▌", RoleError)
	body := WordWrap(text, maxInt(4, r.width-2))
	out := make([]string, 0, len(body)+1)
	for _, ln := range body {
		out = append(out, bar+" "+r.th.Style(ln, RoleError))
	}
	return append(out, "")
}

// asciiLogoWidth — ширина арта asciiLogo (колонок); на более узком терминале
// показывается компактный вариант.
const asciiLogoWidth = 32

// asciiLogo — стартовый логотип ARES (32×6, блочные символы).
var asciiLogo = []string{
	" █████╗ ██████╗ ███████╗███████╗",
	"██╔══██╗██╔══██╗██╔════╝██╔════╝",
	"███████║██████╔╝█████╗  ███████╗",
	"██╔══██║██╔══██╗██╔══╝  ╚════██║",
	"██║  ██║██║  ██║███████╗███████║",
	"╚═╝  ╚═╝╚═╝  ╚═╝╚══════╝╚══════╝",
}

// logoLines — стартовый баннер: ASCII-лого (или компактное «ARES» на узком
// терминале), tagline с версией и пустая строка-отбивка.
func (r *renderer) logoLines() []string {
	art := asciiLogo
	if r.width < asciiLogoWidth {
		art = []string{"ARES"}
	}
	out := make([]string, 0, len(art)+2)
	for _, ln := range art {
		out = append(out, r.th.Style(ln, RoleAccent))
	}
	tag := r.tr("tui.logo.tagline") + " · " + displayVersion(buildinfo.Version)
	out = append(out, r.th.Style(Truncate(tag, r.width), RoleDim), "")
	return out
}

// plainLines — произвольный текст (вывод команд, сводка usage).
func (r *renderer) plainLines(text string, role Role) []string {
	out := make([]string, 0, 4)
	for _, ln := range WordWrap(text, r.width) {
		out = append(out, r.th.Style(ln, role))
	}
	return out
}

// toolArgsText готовит аргументы вызова инструмента для показа (как в FormatEvent).
func toolArgsText(args any, lang string) string {
	jsonText := jsonArgs(args)
	return strings.ReplaceAll(fsutil.TruncateLang(jsonText, 200, lang), "\n", " ")
}

// toolResultText усекает результат инструмента (как в FormatEvent).
func toolResultText(result, lang string) string {
	return fsutil.TruncateLang(result, 400, lang)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
