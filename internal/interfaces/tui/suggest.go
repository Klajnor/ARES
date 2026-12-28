package tui

import (
	"sort"
	"strings"
	"unicode"

	"ares/internal/i18n"
)

// CommandSpec — описание слеш-команды TUI. Единый реестр используется для
// попапа подсказок, справки /help и подсказки аргумента.
type CommandSpec struct {
	Name    string
	Usage   string
	DescKey string
	Desc    string // готовое описание (если DescKey пуст)
	// Immediate — выбор команды в попапе по Enter сразу выполняет её без
	// аргументов, если её вызов открывает диалог/меню/info. Команды с побочным
	// эффектом или выходом (clone/compact/export/copy/quit), команды с
	// обязательным аргументом и шаблоны — false: Enter лишь подставляет текст.
	Immediate bool
}

// commandSpecs — реестр слеш-команд в порядке показа (14 видимых команд;
// остальные функции перенесены в /sessions, /session, /project, /workspace и
// /settings, их старые имена дают подсказку movedCommandUsage).
var commandSpecs = []CommandSpec{
	{Name: "help", Usage: "/help", DescKey: "tui.cmd.help.desc", Immediate: true},
	{Name: "sessions", Usage: "/sessions [--workspace <dir>] [--project <name>] [--task <query>] | <id> | new | import <path>", DescKey: "tui.cmd.sessions.desc", Immediate: true},
	{Name: "session", Usage: "/session [details|name|project|workspace|task|clone|fork|compact|export|copy]", DescKey: "tui.cmd.session.desc", Immediate: true},
	{Name: "detail", Usage: "/detail", DescKey: "tui.cmd.detail.desc", Immediate: true},
	{Name: "tree", Usage: "/tree", DescKey: "tui.cmd.tree.desc", Immediate: true},
	{Name: "project", Usage: "/project [list|<name>|rm <name>|none]", DescKey: "tui.cmd.project.desc", Immediate: true},
	{Name: "workspace", Usage: "/workspace [list|add <name|dir>|rm <name|dir>] | favorite add|rm|list", DescKey: "tui.cmd.workspace.desc", Immediate: true},
	{Name: "knowledge", Usage: "/knowledge [query]", DescKey: "tui.cmd.knowledge.desc", Immediate: true},
	{Name: "model", Usage: "/model [provider/model]", DescKey: "tui.cmd.model.desc", Immediate: true},
	{Name: "thinking", Usage: "/thinking [minimal|low|medium|high|xhigh|max|off]", DescKey: "tui.cmd.thinking.desc", Immediate: true},
	{Name: "agent", Usage: "/agent [list | <name>]", DescKey: "tui.cmd.agent.desc", Immediate: true},
	{Name: "evolution", Usage: "/evolution", DescKey: "tui.cmd.evolution.desc", Immediate: true},
	{Name: "settings", Usage: "/settings", DescKey: "tui.cmd.settings.desc", Immediate: true},
	{Name: "quit", Usage: "/quit", DescKey: "tui.cmd.quit.desc"},
}

// movedCommands — команды, перенесённые в новые (имя → новое использование).
// Старое имя не в реестре: шаблоны с таким именем зарезервированы, а ввод даёт
// локализованную подсказку об использовании.
var movedCommands = map[string]string{
	"new":      "/sessions new",
	"import":   "/sessions import <path>",
	"use":      "/sessions <id>",
	"resume":   "/sessions",
	"name":     "/session name <title>",
	"task":     "/session task <source> <ref> [title...]",
	"clone":    "/session clone",
	"fork":     "/session fork",
	"compact":  "/session compact [instructions]",
	"export":   "/session export [path]",
	"copy":     "/session copy",
	"projects": "/project",
	"favorite": "/workspace favorite",
	"login":    "/settings (Providers -> Connect)",
	"logout":   "/settings (Providers -> List)",
	"hotkeys":  "/help",
}

// movedCommandUsage возвращает новое использование для перенесённой команды.
func movedCommandUsage(name string) (string, bool) {
	usage, ok := movedCommands[strings.ToLower(strings.TrimSpace(name))]
	return usage, ok
}

// CommandSpecs возвращает копию реестра слеш-команд.
func CommandSpecs() []CommandSpec {
	out := make([]CommandSpec, len(commandSpecs))
	copy(out, commandSpecs)
	return out
}

// FindCommand ищет встроенную команду по имени (без учёта регистра).
func FindCommand(name string) (CommandSpec, bool) {
	return findSpec(commandSpecs, name)
}

// findSpec ищет команду по имени (без учёта регистра) в списке specs.
func findSpec(specs []CommandSpec, name string) (CommandSpec, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, c := range specs {
		if c.Name == name {
			return c, true
		}
	}
	return CommandSpec{}, false
}

// CommandDescription — локализованное описание команды.
func CommandDescription(spec CommandSpec, lang string) string {
	if spec.DescKey == "" {
		return spec.Desc
	}
	return i18n.T(lang, spec.DescKey)
}

// CommandHelpLines — строки справки по командам из реестра (для /help).
func CommandHelpLines(lang string) []string {
	return helpLines(commandSpecs, lang)
}

// helpLines строит строки справки по заданному списку команд.
func helpLines(specs []CommandSpec, lang string) []string {
	width := 0
	for _, c := range specs {
		if w := StringWidth(c.Usage); w > width {
			width = w
		}
	}
	lines := make([]string, 0, len(specs))
	for _, c := range specs {
		pad := strings.Repeat(" ", width-StringWidth(c.Usage)+3)
		lines = append(lines, "  "+c.Usage+pad+CommandDescription(c, lang))
	}
	return lines
}

// fuzzyMatch оценивает совпадение текста с запросом: 2 — префикс, 1 —
// подпоследовательность (fuzzy), 0 — не подходит. Общая логика для подсказок
// команд (suggest.go) и фильтра списков в диалогах (dialog.go); обе строки
// должны быть в нижнем регистре.
func fuzzyMatch(text, query string) int {
	if query == "" {
		return 2
	}
	if strings.HasPrefix(text, query) {
		return 2
	}
	if isSubsequence(text, query) {
		return 1
	}
	return 0
}

// matchCommand оценивает совпадение имени команды с запросом (см. fuzzyMatch).
func matchCommand(name, query string) int { return fuzzyMatch(name, query) }

// isSubsequence проверяет, что символы query встречаются в name по порядку.
func isSubsequence(name, query string) bool {
	nr := []rune(name)
	i := 0
	for _, q := range []rune(query) {
		found := false
		for i < len(nr) {
			if nr[i] == q {
				i++
				found = true
				break
			}
			i++
		}
		if !found {
			return false
		}
	}
	return true
}

// FilterCommands фильтрует реестр по набранному префиксу: совпадения по
// префиксу выше подпоследовательности, внутри группы — более короткие имена.
func FilterCommands(query string) []CommandSpec {
	return filterCommands(query, commandSpecs)
}

// filterCommands фильтрует заданный список команд по префиксу.
func filterCommands(query string, specs []CommandSpec) []CommandSpec {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		// Пустой запрос — весь список в порядке объявления.
		out := make([]CommandSpec, len(specs))
		copy(out, specs)
		return out
	}
	type scored struct {
		spec  CommandSpec
		score int
		order int
	}
	matches := make([]scored, 0, len(specs))
	for i, c := range specs {
		if sc := matchCommand(c.Name, q); sc > 0 {
			matches = append(matches, scored{spec: c, score: sc, order: i})
		}
	}
	sort.SliceStable(matches, func(a, b int) bool {
		if matches[a].score != matches[b].score {
			return matches[a].score > matches[b].score
		}
		if len(matches[a].spec.Name) != len(matches[b].spec.Name) {
			return len(matches[a].spec.Name) < len(matches[b].spec.Name)
		}
		return matches[a].order < matches[b].order
	})
	out := make([]CommandSpec, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.spec)
	}
	return out
}

// Режимы попапа подсказок.
const (
	suggestNone = iota
	suggestCommands
	suggestArgs
	suggestFiles
)

// suggestFilesLimit — максимум показываемых файлов-кандидатов @-ссылок.
const suggestFilesLimit = 100

// suggestRows — максимум видимых строк попапа.
const suggestRows = 8

// SuggestItem — строка попапа подсказок.
type SuggestItem struct {
	Apply     string // текст, подставляемый в редактор при принятии
	Label     string // левая колонка
	DescKey   string // i18n-ключ описания (для команд)
	Desc      string // готовая строка описания (для аргументов)
	Usage     string // usage команды
	Immediate bool   // Enter сразу выполняет команду (не только вставляет текст)
}

// ArgItem — кандидат аргумента команды: Value подставляется в редактор после
// «/команда », Label — левая колонка попапа, Desc — описание.
type ArgItem struct {
	Value string
	Label string
	Desc  string
}

// Suggest — состояние попапа подсказок слеш-команд и их аргументов.
type Suggest struct {
	mode   int
	items  []SuggestItem
	sel    int
	offset int
	rows   int
	usage  string        // строка usage набранной команды (подсказка в футере)
	extra  []CommandSpec // дополнительные команды (шаблоны промптов)
}

// SetExtraCommands задаёт дополнительные команды (шаблоны промптов):
// показываются в попапе и подсказке вместе со встроенными.
func (s *Suggest) SetExtraCommands(cmds []CommandSpec) {
	s.extra = append([]CommandSpec(nil), cmds...)
}

// specs возвращает встроенные команды вместе с дополнительными.
func (s *Suggest) specs() []CommandSpec {
	out := make([]CommandSpec, 0, len(commandSpecs)+len(s.extra))
	out = append(out, commandSpecs...)
	out = append(out, s.extra...)
	return out
}

// NewSuggest создаёт попап подсказок.
func NewSuggest() *Suggest {
	return &Suggest{rows: suggestRows}
}

// Reset закрывает попап.
func (s *Suggest) Reset() {
	s.mode = suggestNone
	s.items = nil
	s.sel, s.offset = 0, 0
	s.usage = ""
}

// Visible сообщает, что попап нужно показать.
func (s *Suggest) Visible() bool {
	return s.mode != suggestNone && len(s.items) > 0
}

// Mode сообщает текущий режим попапа (для тестов и футера).
func (s *Suggest) Mode() int { return s.mode }

// Items — пункты попапа.
func (s *Suggest) Items() []SuggestItem { return s.items }

// SelectedIndex — индекс выбранного пункта.
func (s *Suggest) SelectedIndex() int { return s.sel }

// Selected возвращает выбранный пункт.
func (s *Suggest) Selected() (SuggestItem, bool) {
	if !s.Visible() || s.sel < 0 || s.sel >= len(s.items) {
		return SuggestItem{}, false
	}
	return s.items[s.sel], true
}

// Move сдвигает выбор по кругу.
func (s *Suggest) Move(delta int) {
	if len(s.items) == 0 {
		return
	}
	s.sel = (s.sel + delta) % len(s.items)
	if s.sel < 0 {
		s.sel += len(s.items)
	}
	s.clampOffset()
}

// clampOffset держит выбранный пункт в видимом окне.
func (s *Suggest) clampOffset() {
	rows := s.rows
	if rows < 1 {
		rows = 1
	}
	if s.sel < s.offset {
		s.offset = s.sel
	}
	if s.sel >= s.offset+rows {
		s.offset = s.sel - rows + 1
	}
	if s.offset < 0 {
		s.offset = 0
	}
}

// SetRows задаёт максимум видимых строк попапа.
func (s *Suggest) SetRows(n int) {
	if n < 1 {
		n = 1
	}
	s.rows = n
	s.clampOffset()
}

// Accept возвращает текст выбранного пункта для подстановки в редактор.
func (s *Suggest) Accept() (string, bool) {
	item, ok := s.Selected()
	if !ok {
		return "", false
	}
	return item.Apply, true
}

// UsageHint — строка usage набранной команды (подсказка аргумента в футере).
func (s *Suggest) UsageHint() string { return s.usage }

// FooterHint — подсказка для футера: описание выбранного пункта попапа,
// иначе usage набранной команды.
func (s *Suggest) FooterHint(lang string) string {
	if item, ok := s.Selected(); ok {
		if item.DescKey != "" {
			return i18n.T(lang, item.DescKey)
		}
		if item.Desc != "" {
			return item.Desc
		}
	}
	return s.usage
}

// Update пересчитывает попап по текущему тексту редактора (курсор в конце).
// argFn возвращает кандидатов аргумента для команды (nil — нет провайдера).
func (s *Suggest) Update(text string, argFn func(cmd string) []string) {
	s.UpdateAt(text, len([]rune(text)), argFn, nil)
}

// UpdateAt пересчитывает попап с учётом позиции курсора (смещение в рунах).
// files — провайдер файлов-кандидатов для @-ссылок (вызывается только когда
// курсор стоит в токене, начинающемся с «@»).
func (s *Suggest) UpdateAt(text string, cursor int, argFn func(cmd string) []string, files func() []string) {
	var itemsFn func(cmd, arg string) []ArgItem
	if argFn != nil {
		itemsFn = func(cmd, _ string) []ArgItem {
			values := argFn(cmd)
			out := make([]ArgItem, 0, len(values))
			for _, v := range values {
				out = append(out, ArgItem{Value: v, Label: v})
			}
			return out
		}
	}
	s.UpdateArgs(text, cursor, itemsFn, files)
}

// UpdateArgs — как UpdateAt, но кандидаты аргументов несут метку и описание;
// провайдер получает также набранный аргумент (может не показывать подсказки
// при пустом аргументе).
func (s *Suggest) UpdateArgs(text string, cursor int, argFn func(cmd, arg string) []ArgItem, files func() []string) {
	s.mode = suggestNone
	s.items = nil
	s.sel, s.offset = 0, 0
	s.usage = ""
	if text == "" {
		return
	}
	if strings.HasPrefix(text, "/") && !strings.Contains(text, "\n") {
		s.updateCommand(text, argFn)
		return
	}
	if files != nil {
		s.updateFiles(text, cursor, files)
	}
}

// hasSpaceOrControlRune сообщает, что в пути есть пробельный или управляющий
// символ: такие пути не годятся для @-токена и не должны попасть в редактор.
func hasSpaceOrControlRune(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || isControlRune(r)
	}) >= 0
}

// updateFiles открывает попап файлов для токена «@…» под курсором.
func (s *Suggest) updateFiles(text string, cursor int, files func() []string) {
	runes := []rune(text)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}
	tokenStart := cursor
	for tokenStart > 0 && !unicode.IsSpace(runes[tokenStart-1]) {
		tokenStart--
	}
	if tokenStart >= cursor || runes[tokenStart] != '@' {
		return
	}
	// Токен целиком (включая часть после курсора) заменяется на «@путь ».
	tokenEnd := cursor
	for tokenEnd < len(runes) && !unicode.IsSpace(runes[tokenEnd]) {
		tokenEnd++
	}
	query := strings.ToLower(string(runes[tokenStart+1 : cursor]))
	prefix := string(runes[:tokenStart])
	suffix := string(runes[tokenEnd:])
	type scored struct {
		path  string
		score int
		order int
	}
	matches := make([]scored, 0, 16)
	for i, c := range files() {
		if c == "" || hasSpaceOrControlRune(c) {
			continue
		}
		sc := fuzzyMatch(strings.ToLower(c), query)
		if sc == 0 {
			continue
		}
		matches = append(matches, scored{path: c, score: sc, order: i})
		if query == "" && len(matches) >= suggestFilesLimit {
			break
		}
	}
	if len(matches) == 0 {
		return
	}
	if query != "" {
		sort.SliceStable(matches, func(a, b int) bool {
			if matches[a].score != matches[b].score {
				return matches[a].score > matches[b].score
			}
			if len(matches[a].path) != len(matches[b].path) {
				return len(matches[a].path) < len(matches[b].path)
			}
			la, lb := strings.ToLower(matches[a].path), strings.ToLower(matches[b].path)
			if la != lb {
				return la < lb
			}
			return matches[a].path < matches[b].path
		})
	}
	if len(matches) > suggestFilesLimit {
		matches = matches[:suggestFilesLimit]
	}
	s.mode = suggestFiles
	for _, m := range matches {
		s.items = append(s.items, SuggestItem{
			Apply: prefix + "@" + m.path + " " + suffix,
			Label: m.path,
		})
	}
}

// updateCommand открывает попап команд или их аргументов для текста «/…».
func (s *Suggest) updateCommand(text string, argFn func(cmd, arg string) []ArgItem) {
	name, arg, hasArg := strings.Cut(text[1:], " ")
	name = strings.ToLower(strings.TrimSpace(name))

	specs := s.specs()
	spec, known := findSpec(specs, name)
	if known {
		s.usage = spec.Usage
	}
	if !hasArg {
		if name == "" {
			// Только «/» — показываем все команды.
			s.buildCommandItems(specs)
			return
		}
		if !known {
			s.buildCommandItems(filterCommands(name, specs))
			return
		}
		if name == spec.Name {
			// Команда набрана полностью — попап не нужен, подсказка аргумента идёт в футер.
			return
		}
		s.buildCommandItems(filterCommands(name, specs))
		return
	}
	if !known || argFn == nil {
		return
	}
	prefix := strings.ToLower(strings.TrimSpace(arg))
	cands := argFn(spec.Name, arg)
	items := make([]SuggestItem, 0, len(cands))
	for _, c := range cands {
		value := strings.TrimSpace(c.Value)
		if value == "" {
			continue
		}
		// Точное совпадение аргумента с кандидатом — попап скрыт: Enter выполняет команду.
		if prefix != "" && strings.ToLower(value) == prefix {
			return
		}
		label := c.Label
		if label == "" {
			label = value
		}
		if prefix != "" && fuzzyMatch(strings.ToLower(label), prefix) == 0 &&
			fuzzyMatch(strings.ToLower(value), prefix) == 0 {
			continue
		}
		items = append(items, SuggestItem{
			Apply: "/" + spec.Name + " " + value + " ",
			Label: label,
			Desc:  c.Desc,
			Usage: spec.Usage,
		})
	}
	if len(items) == 0 {
		return
	}
	s.mode = suggestArgs
	s.items = items
}

// buildCommandItems заполняет попап списком команд.
func (s *Suggest) buildCommandItems(cmds []CommandSpec) {
	if len(cmds) == 0 {
		return
	}
	s.mode = suggestCommands
	for _, c := range cmds {
		s.items = append(s.items, SuggestItem{
			Apply:     "/" + c.Name + " ",
			Label:     "/" + c.Name,
			DescKey:   c.DescKey,
			Desc:      c.Desc,
			Usage:     c.Usage,
			Immediate: c.Immediate,
		})
	}
}

// Lines рисует попап подсказок (не более rows строк) шириной width.
func (s *Suggest) Lines(width int, th *Theme, lang string) []string {
	if !s.Visible() {
		return nil
	}
	rows := s.rows
	if rows < 1 {
		rows = 1
	}
	s.clampOffset()
	end := s.offset + rows
	if end > len(s.items) {
		end = len(s.items)
	}
	labelW := 0
	for i := s.offset; i < end; i++ {
		if w := StringWidth(s.items[i].Label); w > labelW {
			labelW = w
		}
	}
	if labelW > width/2 {
		labelW = width / 2
	}
	lines := make([]string, 0, end-s.offset)
	for i := s.offset; i < end; i++ {
		item := s.items[i]
		desc := item.Desc
		if item.DescKey != "" {
			desc = i18n.T(lang, item.DescKey)
		}
		// Текст попапа — из реестра команд и хранилища (id сессий/заметок):
		// в кадр он попадает только очищенным от управляющих последовательностей.
		line := " " + PadRight(sanitizeText(item.Label), labelW)
		if desc = sanitizeText(desc); desc != "" {
			line += "  " + desc
		}
		if i == s.sel {
			lines = append(lines, th.OpenBg(RoleSelectedBg)+th.Open(RoleText)+
				PadRight(Truncate(line, width), width)+th.Close())
		} else {
			lines = append(lines, th.Style(PadRight(Truncate(line, width), width), RoleMuted))
		}
	}
	// Индикаторы прокрутки, если пункты не поместились.
	if len(lines) > 0 {
		if s.offset > 0 {
			lines[0] = overlayMarker(lines[0], "↑", 0)
		}
		if end < len(s.items) {
			lines[len(lines)-1] = overlayMarker(lines[len(lines)-1], "↓", width-1)
		}
	}
	return lines
}

// overlayMarker накладывает однократный маркер в указанную колонку строки,
// сохраняя её ширину (используется для ↑/↓ прокрутки попапа). Маркер занимает
// одну колонку, поэтому заменяемый атом компенсируется им целиком: широкий
// символ (две колонки) становится «маркер + пробел», а если колонка маркера
// приходится на его середину — «пробел + маркер».
func overlayMarker(line, marker string, col int) string {
	if col < 0 {
		col = 0
	}
	mw := StringWidth(marker)
	atoms := splitAtoms(line)
	var b strings.Builder
	b.Grow(len(line) + len(marker))
	w := 0    // колонка, с которой начинается очередной атом
	skip := 0 // сколько колонок ещё нужно погасить (маркер шире атома)
	placed := false
	for _, a := range atoms {
		if a.kind == atomEsc {
			b.WriteString(a.text)
			continue
		}
		switch {
		case skip > 0:
			// Маркер шире заменяемого атома — недостающие колонки гасим
			// следующими атомами, остаток добираем пробелами.
			if a.width > skip {
				b.WriteString(strings.Repeat(" ", a.width-skip))
				skip = 0
			} else {
				skip -= a.width
			}
			w += a.width
		case !placed && w == col:
			// Атом начинается ровно в колонке маркера — заменяем его целиком.
			placed = true
			b.WriteString(marker)
			if a.width >= mw {
				b.WriteString(strings.Repeat(" ", a.width-mw))
			} else {
				skip = mw - a.width
			}
			w += a.width
		case !placed && w < col && w+a.width > col:
			// Колонка маркера приходится на середину широкого атома: маркер
			// сдвигается внутрь его колонок, вторая половина — пробел.
			placed = true
			lead := col - w
			b.WriteString(strings.Repeat(" ", lead))
			b.WriteString(marker)
			if rest := a.width - lead - mw; rest > 0 {
				b.WriteString(strings.Repeat(" ", rest))
			} else if rest < 0 {
				skip = -rest
			}
			w += a.width
		default:
			b.WriteString(a.text)
			w += a.width
		}
	}
	if !placed {
		b.WriteString(marker)
	}
	return b.String()
}
