package tui

import (
	"fmt"
	"strings"

	"ares/internal/i18n"
	"ares/internal/storage"
	"ares/internal/term"
)

const (
	// treeMaxDepth — максимум уровней-колонок коннекторов; глубже показывается «…».
	treeMaxDepth = 10
	// treeFilterCount — число режимов фильтра Ctrl+O.
	treeFilterCount = 4
)

// treeFilterMode — режим фильтра записей дерева (цикл Ctrl+O).
type treeFilterMode int

const (
	treeFilterAll treeFilterMode = iota
	treeFilterNoTools
	treeFilterUserOnly
	treeFilterLabeled
)

// treeNode — узел дерева записей сессии.
type treeNode struct {
	entry    storage.Entry
	children []*treeNode
}

// treeVisibleRow — видимая строка дерева после фильтра и свёрток.
type treeVisibleRow struct {
	node        *treeNode
	depth       int
	ancestors   []bool // для каждого уровня предка: есть ли следующие сиблинги
	isRoot      bool
	last        bool
	hasChildren bool
	folded      bool
	hiddenCount int // число скрытых потомков (для свёрнутого узла)
}

// buildTreeForest строит лес записей (DFS, порядок файла среди соседей):
// корни — записи с пустым или неизвестным родителем; записи из циклов не теряются.
func buildTreeForest(entries []storage.Entry) []*treeNode {
	byID := make(map[string]*treeNode, len(entries))
	known := make(map[string]bool, len(entries))
	for _, e := range entries {
		known[e.ID] = true
	}
	nodes := make([]*treeNode, len(entries))
	for i, e := range entries {
		n := &treeNode{entry: e}
		nodes[i] = n
		if _, exists := byID[e.ID]; !exists {
			byID[e.ID] = n
		}
	}
	children := make(map[*treeNode][]*treeNode, len(entries))
	roots := make([]*treeNode, 0)
	for i, e := range entries {
		n := nodes[i]
		if e.ParentID != "" && e.ParentID != e.ID && known[e.ParentID] {
			children[byID[e.ParentID]] = append(children[byID[e.ParentID]], n)
		} else {
			roots = append(roots, n)
		}
	}
	visited := make(map[*treeNode]bool, len(entries))
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		if visited[n] {
			return
		}
		visited[n] = true
		for _, c := range children[n] {
			if visited[c] {
				continue
			}
			n.children = append(n.children, c)
			walk(c)
		}
	}
	forest := make([]*treeNode, 0, len(roots))
	for _, r := range roots {
		if visited[r] {
			continue
		}
		forest = append(forest, r)
		walk(r)
	}
	for _, n := range nodes {
		if visited[n] {
			continue
		}
		forest = append(forest, n)
		walk(n)
	}
	return forest
}

// flattenTreeVisible обходит лес DFS, оставляя записи keep (nil — все), скрытые
// записи опускаются, их дети поднимаются к ближайшему видимому предку. Свёрнутые
// узлы (folded по ID) скрывают всё поддерево и получают число скрытых потомков.
func flattenTreeVisible(forest []*treeNode, keep func(*treeNode) bool, folded map[string]bool) []treeVisibleRow {
	type vnode struct {
		node     *treeNode
		children []*vnode
	}
	filtered := make([]*vnode, 0, len(forest))
	var walk func(n *treeNode, parent *vnode)
	walk = func(n *treeNode, parent *vnode) {
		if keep == nil || keep(n) {
			v := &vnode{node: n}
			if parent != nil {
				parent.children = append(parent.children, v)
			} else {
				filtered = append(filtered, v)
			}
			parent = v
		}
		for _, c := range n.children {
			walk(c, parent)
		}
	}
	for _, r := range forest {
		walk(r, nil)
	}
	var countDesc func(v *vnode) int
	countDesc = func(v *vnode) int {
		n := 0
		for _, c := range v.children {
			n += 1 + countDesc(c)
		}
		return n
	}
	rows := make([]treeVisibleRow, 0, len(filtered))
	var emit func(v *vnode, ancestors []bool, depth int, isRoot, last bool)
	emit = func(v *vnode, ancestors []bool, depth int, isRoot, last bool) {
		row := treeVisibleRow{
			node:        v.node,
			depth:       depth,
			ancestors:   append([]bool(nil), ancestors...),
			isRoot:      isRoot,
			last:        last,
			hasChildren: len(v.children) > 0,
		}
		if row.hasChildren && folded != nil && folded[v.node.entry.ID] {
			row.folded = true
			row.hiddenCount = countDesc(v)
		}
		rows = append(rows, row)
		if row.folded {
			return
		}
		for i, c := range v.children {
			childAnc := ancestors
			if !isRoot {
				// Колонка коннектора есть только у не-корневых предков.
				childAnc = append(ancestors, !last)
			}
			emit(c, childAnc, depth+1, false, i == len(v.children)-1)
		}
	}
	for i, r := range filtered {
		emit(r, nil, 0, true, i == len(filtered)-1)
	}
	return rows
}

// treeConnector — префикс ветвления: колонки предков «│  »/«   » и «├─ »/«└─ »
// у не-корня; глубже treeMaxDepth уровней — «… » вместо лишних колонок.
func treeConnector(row treeVisibleRow) string {
	if row.isRoot {
		return ""
	}
	var b strings.Builder
	limit := len(row.ancestors)
	truncated := false
	if limit > treeMaxDepth {
		limit = treeMaxDepth
		truncated = true
	}
	for i := 0; i < limit; i++ {
		if row.ancestors[i] {
			b.WriteString("│  ")
		} else {
			b.WriteString("   ")
		}
	}
	if truncated {
		b.WriteString("… ")
	}
	if row.last {
		b.WriteString("└─ ")
	} else {
		b.WriteString("├─ ")
	}
	return b.String()
}

// treeMarker — маркер записи: лист (◉), активная ветка (●), иначе ○.
func treeMarker(e storage.Entry, active map[string]bool, leafID string) string {
	if leafID != "" && e.ID == leafID {
		return "◉"
	}
	if active[e.ID] {
		return "●"
	}
	return "○"
}

// treeDialog — полноэкранный диалог дерева сессии (/tree): ветвление ├─/└─,
// роли, маркеры активной ветки/листа, время и метки, поиск вводом, фильтры
// Ctrl+O, сворачивание веток ←/→ и действия по Enter.
type treeDialog struct {
	title      string
	lang       string
	th         *Theme
	forest     []*treeNode
	active     map[string]bool
	labels     map[string]string
	leafID     string
	mode       treeFilterMode
	query      []rune
	folded     map[string]bool
	rows       []treeVisibleRow
	sel        int
	offset     int
	maxRows    int
	emptyText  string
	hint       string
	searchFmt  string
	filterName [treeFilterCount]string
	mouseRes   *DialogResult // результат, выставленный мышью (повторный клик)
}

// takeMouseResult отдаёт результат, выставленный мышью (см. mouseResultDialog).
func (d *treeDialog) takeMouseResult() *DialogResult {
	res := d.mouseRes
	d.mouseRes = nil
	return res
}

// HandleMouse: колесо — выбор вверх/вниз по 1 строке; левый клик по строке
// дерева — выделить её, повторный клик по уже выделенной — активировать (как
// Enter: Value = ID записи, дальше openTreeEntryAction). Клик по рамке — игнор.
func (d *treeDialog) HandleMouse(k term.Key, relCol, relRow, w, h int) bool {
	switch k.MouseButton {
	case term.MouseWheelUp:
		d.move(-1)
		return true
	case term.MouseWheelDown:
		d.move(1)
		return true
	case term.MouseLeft:
		if len(d.rows) == 0 || relRow < 1 {
			return false
		}
		idx := relRow - 1
		if idx >= d.listRows() || d.offset+idx >= len(d.rows) {
			return false
		}
		i := d.offset + idx
		if i == d.sel {
			d.mouseRes = &DialogResult{Closed: true, Accepted: true, Value: d.rows[d.sel].node.entry.ID}
			return true
		}
		d.sel = i
		d.clamp()
		return true
	}
	return false
}

// newTreeDialog создаёт диалог дерева сессии; th == nil — без цветов.
func newTreeDialog(entries []storage.Entry, active map[string]bool, labels map[string]string, leafID, title string, th *Theme, lang string) *treeDialog {
	if th == nil {
		th = NewTheme("mono", nil)
	}
	d := &treeDialog{
		title:     sanitizeText(title),
		lang:      lang,
		th:        th,
		forest:    buildTreeForest(entries),
		active:    active,
		labels:    labels,
		leafID:    leafID,
		folded:    make(map[string]bool),
		emptyText: i18n.T(lang, "tui.dlg.empty"),
		hint:      i18n.T(lang, "tui.dlg.hint.tree"),
		searchFmt: i18n.T(lang, "tui.tree.search"),
	}
	d.filterName = [treeFilterCount]string{
		i18n.T(lang, "tui.tree.filter.all"),
		i18n.T(lang, "tui.tree.filter.noTools"),
		i18n.T(lang, "tui.tree.filter.userOnly"),
		i18n.T(lang, "tui.tree.filter.labeled"),
	}
	d.rebuild("")
	return d
}

// Title — заголовок диалога (без режима/счётчика; они в верхней рамке Render).
func (d *treeDialog) Title() string { return d.title }

// SetMaxRows ограничивает высоту диалога (см. overlayMaxRows).
func (d *treeDialog) SetMaxRows(n int) {
	d.maxRows = n
	d.clamp()
}

// FilterMode — текущий режим фильтра (для тестов).
func (d *treeDialog) FilterMode() treeFilterMode { return d.mode }

// Query — текущая строка поиска (для тестов).
func (d *treeDialog) Query() string { return string(d.query) }

// SelectedID — ID выбранной записи (пусто, если видимых строк нет).
func (d *treeDialog) SelectedID() string {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return ""
	}
	return d.rows[d.sel].node.entry.ID
}

// selectEntryID переносит выбор на запись с заданным ID (для тестов/перестройки).
func (d *treeDialog) selectEntryID(id string) bool {
	for i, r := range d.rows {
		if r.node.entry.ID == id {
			d.sel = i
			d.clamp()
			return true
		}
	}
	return false
}

// keep — проходит ли запись текущий фильтр (режим Ctrl+O и поиск).
func (d *treeDialog) keep(n *treeNode) bool {
	e := n.entry
	switch d.mode {
	case treeFilterNoTools:
		if e.Kind == "message" && e.Message.Role == "tool" {
			return false
		}
	case treeFilterUserOnly:
		if e.Kind != "message" || e.Message.Role != "user" {
			return false
		}
	case treeFilterLabeled:
		if strings.TrimSpace(d.labels[e.ID]) == "" {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(string(d.query))); q != "" {
		hay := strings.ToLower(treeRolePrefix(e, d.lang) + " " + treeEntryFullText(e, d.lang) + " " +
			singleLinePreview(d.labels[e.ID], 80))
		if !strings.Contains(hay, q) {
			return false
		}
	}
	return true
}

// rebuild пересчитывает видимые строки по фильтру и свёрткам; selectID
// сохраняет выбор на записи, если она осталась видимой.
func (d *treeDialog) rebuild(selectID string) {
	d.rows = flattenTreeVisible(d.forest, d.keep, d.folded)
	d.sel, d.offset = 0, 0
	if selectID != "" {
		for i, r := range d.rows {
			if r.node.entry.ID == selectID {
				d.sel = i
				break
			}
		}
	}
	d.clamp()
}

// listRows — число видимых строк списка: рамка сверху и снизу.
func (d *treeDialog) listRows() int {
	avail := dialogDefaultRows
	if d.maxRows > 0 {
		avail = d.maxRows - 2
	}
	if avail < 1 {
		avail = 1
	}
	rows := len(d.rows)
	if rows < 1 {
		rows = 1
	}
	if rows > avail {
		rows = avail
	}
	return rows
}

// clamp держит выбранную строку в видимом окне.
func (d *treeDialog) clamp() {
	if d.sel >= len(d.rows) {
		d.sel = len(d.rows) - 1
	}
	if d.sel < 0 {
		d.sel = 0
	}
	rows := d.listRows()
	if d.sel < d.offset {
		d.offset = d.sel
	}
	if d.sel >= d.offset+rows {
		d.offset = d.sel - rows + 1
	}
	if d.offset > len(d.rows)-1 {
		d.offset = len(d.rows) - 1
	}
	if d.offset < 0 {
		d.offset = 0
	}
}

// move сдвигает выбор на delta видимых строк (без перехода по кругу).
func (d *treeDialog) move(delta int) {
	if len(d.rows) == 0 {
		return
	}
	d.sel += delta
	d.clamp()
}

// setSel переносит выбор на индекс (Home/End).
func (d *treeDialog) setSel(i int) {
	if len(d.rows) == 0 {
		return
	}
	d.sel = i
	d.clamp()
}

// parentIndex — индекс ближайшего видимого предка выбранной строки.
func (d *treeDialog) parentIndex() int {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return -1
	}
	depth := d.rows[d.sel].depth
	if depth == 0 {
		return -1
	}
	for i := d.sel - 1; i >= 0; i-- {
		if d.rows[i].depth == depth-1 {
			return i
		}
		if d.rows[i].depth < depth-1 {
			break
		}
	}
	return -1
}

// childIndex — индекс первого видимого ребёнка выбранной строки.
func (d *treeDialog) childIndex() int {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return -1
	}
	if i := d.sel + 1; i < len(d.rows) && d.rows[i].depth == d.rows[d.sel].depth+1 {
		return i
	}
	return -1
}

// left: свернуть развёрнутый узел с детьми, иначе перейти к видимому родителю.
func (d *treeDialog) left() {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return
	}
	row := d.rows[d.sel]
	if row.hasChildren && !row.folded {
		d.folded[row.node.entry.ID] = true
		d.rebuild(row.node.entry.ID)
		return
	}
	if i := d.parentIndex(); i >= 0 {
		d.sel = i
		d.clamp()
	}
}

// right: развернуть свёрнутый узел, иначе перейти к первому видимому ребёнку.
func (d *treeDialog) right() {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return
	}
	row := d.rows[d.sel]
	if row.folded {
		delete(d.folded, row.node.entry.ID)
		d.rebuild(row.node.entry.ID)
		return
	}
	if i := d.childIndex(); i >= 0 {
		d.sel = i
		d.clamp()
	}
}

// cycleFilter переключает режим фильтра Ctrl+O по кругу.
func (d *treeDialog) cycleFilter() {
	sel := d.SelectedID()
	d.mode = treeFilterMode((int(d.mode) + 1) % treeFilterCount)
	d.rebuild(sel)
}

// HandleKey: ↑/↓/PgUp/PgDn/Home/End — навигация; ввод — поиск (Backspace
// стирает символ); Ctrl+O — цикл фильтров; ←/→ и Alt+←/Alt+→ — свернуть/
// развернуть или к родителю/ребёнку; Enter — выбрать запись; Esc — очистить
// поиск, иначе закрыть диалог.
func (d *treeDialog) HandleKey(k term.Key) DialogResult {
	if (k.Kind == term.KeyCtrlO || (k.Ctrl && !k.Alt && (k.Rune == 'o' || k.Rune == 'O'))) && !k.Alt {
		d.cycleFilter()
		return DialogResult{}
	}
	switch k.Kind {
	case term.KeyEsc:
		if len(d.query) > 0 {
			sel := d.SelectedID()
			d.query = nil
			d.rebuild(sel)
			return DialogResult{}
		}
		return DialogResult{Closed: true}
	case term.KeyEnter:
		if len(d.rows) == 0 {
			return DialogResult{}
		}
		return DialogResult{Closed: true, Accepted: true, Value: d.rows[d.sel].node.entry.ID}
	case term.KeyUp:
		d.move(-1)
	case term.KeyDown:
		d.move(1)
	case term.KeyPgUp:
		d.move(-d.listRows())
	case term.KeyPgDn:
		d.move(d.listRows())
	case term.KeyHome:
		d.setSel(0)
	case term.KeyEnd:
		d.setSel(len(d.rows) - 1)
	case term.KeyLeft:
		d.left()
	case term.KeyRight:
		d.right()
	case term.KeyBackspace:
		if len(d.query) > 0 {
			sel := d.SelectedID()
			d.query = d.query[:len(d.query)-1]
			d.rebuild(sel)
		}
	case term.KeyPaste:
		sel := d.SelectedID()
		added := false
		for _, r := range k.Paste {
			if !printableRune(r) {
				continue
			}
			d.query = append(d.query, r)
			added = true
		}
		if added {
			d.rebuild(sel)
		}
	case term.KeyRune:
		if k.Ctrl || k.Alt || !printableRune(k.Rune) {
			return DialogResult{}
		}
		sel := d.SelectedID()
		d.query = append(d.query, k.Rune)
		d.rebuild(sel)
	}
	return DialogResult{}
}

// counter — счётчик «N/M»: позиция выбранной строки / число видимых строк.
func (d *treeDialog) counter() string {
	if len(d.rows) == 0 {
		return "0/0"
	}
	return fmt.Sprintf("%d/%d", d.sel+1, len(d.rows))
}

// headerText — текст верхней рамки: заголовок, режим фильтра, счётчик и поиск.
func (d *treeDialog) headerText() string {
	head := d.title + " · " + d.filterName[d.mode] + " · " + d.counter()
	if len(d.query) > 0 {
		head += " · " + fmt.Sprintf(d.searchFmt, string(d.query))
	}
	return head
}

// treeRowPieces — разобранные на части строка дерева и её ширина.
type treeRowPieces struct {
	connector string
	fold      string
	marker    string
	role      string
	preview   string
	right     string
	gap       int
	plain     string
	truncated bool
}

// layoutRow раскладывает строку по ширине cw: ветвление/свёртка/маркер/роль,
// превью (режется по остатку с «…») и правая колонка время+метка.
func (d *treeDialog) layoutRow(row treeVisibleRow, cw int) treeRowPieces {
	e := row.node.entry
	p := treeRowPieces{
		connector: treeConnector(row),
		fold:      "  ",
		marker:    treeMarker(e, d.active, d.leafID),
		role:      treeRolePrefix(e, d.lang) + ":",
		preview:   treeEntryFullText(e, d.lang),
		right:     treeEntryRight(e, d.labels),
	}
	if row.folded {
		p.fold = fmt.Sprintf("▸ +%d ", row.hiddenCount)
	} else if row.hasChildren {
		p.fold = "▾ "
	}
	head := p.connector + p.fold + p.marker + " " + p.role
	headW := StringWidth(head)
	rightW := StringWidth(p.right)
	if p.right != "" && headW+1+rightW > cw {
		// Сначала урезаем правую колонку (метку), затем превью уходит в ноль.
		maxRight := cw - headW - 1
		if maxRight <= 0 {
			p.right = ""
		} else {
			p.right = Truncate(p.right, maxRight)
		}
		rightW = StringWidth(p.right)
	}
	availPreview := cw - headW
	if p.right != "" {
		// 1 — пробел перед превью, 1 — зазор перед правой колонкой.
		availPreview = cw - headW - rightW - 2
	}
	if availPreview < 0 {
		availPreview = 0
	}
	if p.preview != "" && StringWidth(p.preview) > availPreview {
		if availPreview <= 0 {
			p.preview = ""
		} else {
			p.preview = Truncate(p.preview, availPreview)
		}
	}
	left := head
	if p.preview != "" {
		left += " " + p.preview
	}
	leftW := StringWidth(left)
	if leftW > cw {
		// PadRight: Truncate мог не добрать колонку на широкой руне — рамка не съезжает.
		p.plain = PadRight(Truncate(left, cw), cw)
		p.truncated = true
		return p
	}
	p.gap = cw - leftW - rightW
	if p.gap < 0 {
		p.gap = 0
	}
	p.plain = left + strings.Repeat(" ", p.gap) + p.right
	return p
}

// renderRow — строка записи ровно cw колонок; выбранная подсвечена фоном.
func (d *treeDialog) renderRow(row treeVisibleRow, cw int, selected bool) string {
	// В mono фона выделения нет: помечаем выбранную строку маркером «> ».
	selMark := ""
	if selected && (d.th == nil || d.th.Mono) {
		selMark = "> "
	}
	p := d.layoutRow(row, cw-len(selMark))
	if selMark != "" {
		return selMark + PadRight(p.plain, cw-len(selMark))
	}
	if selected {
		return d.th.OpenBg(RoleSelectedBg) + d.th.Open(RoleText) + PadRight(p.plain, cw) + d.th.Close()
	}
	if p.truncated {
		return d.th.Style(p.plain, RoleText)
	}
	marker := d.th.Style("○", RoleDim)
	switch {
	case d.leafID != "" && row.node.entry.ID == d.leafID:
		marker = d.th.Bold(d.th.Style("◉", RoleAccent))
	case d.active[row.node.entry.ID]:
		marker = d.th.Style("●", RoleAccent)
	}
	var b strings.Builder
	b.WriteString(d.th.Style(p.connector, RoleDim))
	b.WriteString(d.th.Style(p.fold, RoleDim))
	b.WriteString(marker)
	b.WriteString(" ")
	b.WriteString(d.th.Style(p.role, RoleAccent))
	if p.preview != "" {
		b.WriteString(" ")
		b.WriteString(d.th.Style(p.preview, RoleText))
	}
	if p.gap > 0 {
		b.WriteString(strings.Repeat(" ", p.gap))
	}
	if p.right != "" {
		b.WriteString(d.th.Style(p.right, RoleDim))
	}
	return b.String()
}

// Render рисует дерево: рамка с заголовком/фильтром/поиском/счётчиком, видимое
// окно строк и подсказка клавиш в нижней рамке; все строки ровно width колонок.
func (d *treeDialog) Render(width int) []string {
	if width < 8 {
		width = 8
	}
	cw := width - 4
	d.clamp()
	n := d.listRows()
	out := make([]string, 0, n+2)
	out = append(out, dialogBorder("╭", "╮", d.headerText(), width, d.th))
	if len(d.rows) == 0 {
		out = append(out, dialogRow(d.th.Style(fitCell(d.emptyText, cw), RoleDim), d.th))
	} else {
		end := d.offset + n
		if end > len(d.rows) {
			end = len(d.rows)
		}
		for i := d.offset; i < end; i++ {
			cell := d.renderRow(d.rows[i], cw, i == d.sel)
			out = append(out, dialogRow(cell, d.th))
		}
	}
	out = append(out, dialogBorder("╰", "╯", d.hint, width, d.th))
	return fitDialogLines(out, width)
}
