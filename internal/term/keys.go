package term

import (
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// KeyKind — вид нажатия клавиши или события ввода.
type KeyKind int

// Виды клавиш.
const (
	KeyRune KeyKind = iota
	KeyEnter
	KeyTab
	KeyBackspace
	KeyDelete
	KeyEsc
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyCtrlC
	KeyCtrlD
	KeyCtrlG
	KeyCtrlL
	KeyCtrlO
	KeyCtrlT
	KeyCtrlU
	KeyCtrlK
	KeyCtrlW
	KeyCtrlA
	KeyCtrlE
	KeyPaste
	KeyMouse
	KeyOther
	KeyF1
)

// Кнопки SGR-мыши для Key.MouseButton (как в xterm: код кнопки SGR).
const (
	MouseLeft      = 0
	MouseMiddle    = 1
	MouseRight     = 2
	MouseWheelUp   = 64
	MouseWheelDown = 65
)

// Key — разобранное нажатие. Для Ctrl-клавиш Kind = KeyCtrlX, Ctrl = true
// и Rune = строчная буква; для вставки текст лежит в Paste. Для мыши
// (Kind = KeyMouse) заполнены MouseButton, MouseCol, MouseRow и MouseRelease.
type Key struct {
	Kind  KeyKind
	Rune  rune
	Alt   bool
	Ctrl  bool
	Shift bool
	Paste string

	// Мышь (SGR 1006): кнопка (MouseLeft/MouseRight/MouseWheelUp/…),
	// координаты 1-based как прислал терминал, MouseRelease — событие отпускания.
	MouseButton  int
	MouseCol     int
	MouseRow     int
	MouseRelease bool
}

const (
	// pendingTimeout — сколько ждать продолжение после ESC, чтобы отличить
	// одиночный Esc от начала escape-последовательности.
	pendingTimeout = 40 * time.Millisecond
	// pasteTimeout — сколько ждать очередной байт внутри bracketed paste.
	pasteTimeout = 200 * time.Millisecond
)

// Decoder разбирает поток байт терминала в клавиши.
// Чтение из r запускается по требованию — только когда потребителю нужен
// очередной байт, и за один раз выполняется один Read. Поэтому после выдачи
// готовой клавиши в простое на входе терминала нет висящего Read (внешний
// процесс, например редактор, получает stdin целиком). Таймауты и Pending
// работают для любого io.Reader, в том числе без дедлайнов и отдающего по байту.
type Decoder struct {
	r io.Reader

	mu      sync.Mutex
	buf     []byte        // непотреблённые байты завершённых чтений
	reading bool          // в полёте ровно один Read
	ready   chan struct{} // закрывается по завершении текущего Read
	err     error         // сохранённая ошибка/EOF (действует после опустошения buf)

	push    byte // подсмотренный, но ещё не потреблённый байт
	hasPush bool
}

// NewDecoder создаёт декодер, читающий ввод из r.
func NewDecoder(r io.Reader) *Decoder {
	if r == nil {
		r = strings.NewReader("")
	}
	return &Decoder{r: r}
}

// Next читает и разбирает очередное нажатие; по концу потока возвращает io.EOF.
func (d *Decoder) Next() (Key, error) {
	b, err := d.readByte()
	if err != nil {
		return Key{}, err
	}
	return d.decodeByte(b), nil
}

// Pending сообщает, что в буфере уже есть непрочитанные байты — например,
// продолжение escape-последовательности после одиночного Esc.
func (d *Decoder) Pending() bool {
	d.mu.Lock()
	ready := d.hasPush || len(d.buf) > 0
	d.mu.Unlock()
	if ready {
		return true
	}
	_, ok := d.peekByte(pendingTimeout)
	return ok
}

// readByte читает байт, ожидая сколько угодно.
func (d *Decoder) readByte() (byte, error) {
	d.mu.Lock()
	if d.hasPush {
		d.hasPush = false
		b := d.push
		d.mu.Unlock()
		return b, nil
	}
	d.mu.Unlock()
	b, ok, err := d.nextByte(0)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, io.EOF
	}
	return b, nil
}

// peekByte ждёт байт не дольше timeout и запоминает его, не потребляя.
// При таймауте начатый Read остаётся в полёте — его байты относятся к
// следующей клавише и будут забраны из буфера позже.
func (d *Decoder) peekByte(timeout time.Duration) (byte, bool) {
	d.mu.Lock()
	if d.hasPush {
		b := d.push
		d.mu.Unlock()
		return b, true
	}
	d.mu.Unlock()
	b, ok, err := d.nextByte(timeout)
	if err != nil || !ok {
		return 0, false
	}
	d.mu.Lock()
	d.push, d.hasPush = b, true
	d.mu.Unlock()
	return b, true
}

// popByte снимает ранее подсмотренный байт.
func (d *Decoder) popByte() {
	d.mu.Lock()
	d.hasPush = false
	d.mu.Unlock()
}

// nextByte ждёт байт не дольше timeout (timeout <= 0 — до конца потока).
// ok = false означает «за отведённое время байта нет» или конец потока.
func (d *Decoder) nextByte(timeout time.Duration) (byte, bool, error) {
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	for {
		d.mu.Lock()
		if len(d.buf) > 0 {
			b := d.buf[0]
			d.buf = d.buf[1:]
			d.mu.Unlock()
			return b, true, nil
		}
		if d.err != nil {
			err := d.err
			d.mu.Unlock()
			return 0, false, err
		}
		if !d.reading {
			d.startReadLocked()
		}
		ready := d.ready
		d.mu.Unlock()

		if timeout <= 0 {
			<-ready
			continue
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, false, nil
		}
		t := time.NewTimer(remaining)
		select {
		case <-ready:
			t.Stop()
		case <-t.C:
			return 0, false, nil
		}
	}
}

// startReadLocked запускает одно фоновое чтение; вызывать под d.mu.
func (d *Decoder) startReadLocked() {
	ready := make(chan struct{})
	d.reading = true
	d.ready = ready
	go d.readOnce(ready)
}

// readOnce выполняет один Read из r и складывает байты в буфер.
func (d *Decoder) readOnce(ready chan struct{}) {
	chunk := make([]byte, 256)
	n, err := d.r.Read(chunk)
	d.mu.Lock()
	if n > 0 {
		d.buf = append(d.buf, chunk[:n]...)
	}
	if err != nil && d.err == nil {
		d.err = err
	}
	d.reading = false
	d.ready = nil
	close(ready)
	d.mu.Unlock()
}

// decodeByte разбирает одиночный байт (без escape-префикса).
func (d *Decoder) decodeByte(b byte) Key {
	switch {
	case b == 0x1b:
		return d.decodeEsc()
	case b == '\r':
		return Key{Kind: KeyEnter}
	case b == '\n':
		// В raw-режиме Enter приходит как CR; LF — это Ctrl+J (перенос строки).
		return Key{Kind: KeyEnter, Ctrl: true, Rune: 'j'}
	case b == '\t':
		return Key{Kind: KeyTab}
	case b == 0x7f || b == 0x08:
		return Key{Kind: KeyBackspace}
	case b < 0x20:
		return ctrlKey(b)
	case b < 0x80:
		return Key{Kind: KeyRune, Rune: rune(b)}
	default:
		return d.decodeUTF8(b)
	}
}

// decodeUTF8 дочитывает многобайтовую UTF-8 руну.
func (d *Decoder) decodeUTF8(b byte) Key {
	n := utf8Len(b)
	if n < 2 {
		return Key{Kind: KeyOther}
	}
	var buf [4]byte
	buf[0] = b
	for i := 1; i < n; i++ {
		nb, err := d.readByte()
		if err != nil {
			return Key{Kind: KeyOther}
		}
		buf[i] = nb
	}
	r, size := utf8.DecodeRune(buf[:n])
	if r == utf8.RuneError && size <= 1 {
		return Key{Kind: KeyOther}
	}
	return Key{Kind: KeyRune, Rune: r}
}

// utf8Len — длина UTF-8 последовательности по ведущему байту (0 — не ведущий).
func utf8Len(b byte) int {
	switch {
	case b&0xe0 == 0xc0:
		return 2
	case b&0xf0 == 0xe0:
		return 3
	case b&0xf8 == 0xf0:
		return 4
	}
	return 0
}

// ctrlKey разбирает управляющий байт 0x00..0x1f.
func ctrlKey(b byte) Key {
	k := Key{Kind: ctrlKind(b), Ctrl: true}
	if b >= 0x01 && b <= 0x1a {
		k.Rune = rune('a' + b - 0x01)
	}
	return k
}

// ctrlKind сопоставляет Ctrl-байт (0x01..0x1a) виду клавиши.
func ctrlKind(b byte) KeyKind {
	switch b {
	case 0x01:
		return KeyCtrlA
	case 0x03:
		return KeyCtrlC
	case 0x04:
		return KeyCtrlD
	case 0x05:
		return KeyCtrlE
	case 0x07:
		return KeyCtrlG
	case 0x0b:
		return KeyCtrlK
	case 0x0c:
		return KeyCtrlL
	case 0x0f:
		return KeyCtrlO
	case 0x14:
		return KeyCtrlT
	case 0x15:
		return KeyCtrlU
	case 0x17:
		return KeyCtrlW
	}
	return KeyOther
}

// decodeEsc разбирает то, что начинается с ESC: одиночный Esc, Alt+клавишу
// или CSI/SS3-последовательность.
func (d *Decoder) decodeEsc() Key {
	b, ok := d.peekByte(pendingTimeout)
	if !ok {
		return Key{Kind: KeyEsc}
	}
	switch b {
	case '[', 'O':
		d.popByte()
		return d.decodeSeq()
	case 0x1b:
		// Второй ESC не потребляем: одиночный Esc разберётся следующим вызовом.
		return Key{Kind: KeyEsc}
	}
	d.popByte()
	k := d.decodeByte(b)
	k.Alt = true
	return k
}

// decodeSeq собирает параметры CSI/SS3 до финального байта 0x40..0x7E.
func (d *Decoder) decodeSeq() Key {
	var params []byte
	for i := 0; i < 64; i++ {
		b, ok := d.peekByte(pendingTimeout)
		if !ok {
			return Key{Kind: KeyOther}
		}
		d.popByte()
		if b >= 0x40 && b <= 0x7e {
			return d.dispatchSeq(b, string(params))
		}
		if b < 0x20 || b > 0x3f {
			// Посторонний байт — последовательность не распознана.
			return Key{Kind: KeyOther}
		}
		params = append(params, b)
	}
	return Key{Kind: KeyOther}
}

// dispatchSeq разбирает финальный байт последовательности и её параметры.
func (d *Decoder) dispatchSeq(final byte, params string) Key {
	if (final == 'M' || final == 'm') && strings.HasPrefix(params, "<") {
		return parseSGRMouse(final, params[1:])
	}
	ps := parseParams(params)
	switch final {
	case 'A', 'B', 'C', 'D', 'H', 'F':
		// Например ESC [ A или ESC [ 1 ; 3 A (Alt+Up).
		return withMods(Key{Kind: seqCursorKind(final)}, paramAt(ps, 1))
	case 'P':
		// SS3 F1 (ESC O P) и CSI F1 с модификаторами (ESC [ 1 ; 2 P).
		return withMods(Key{Kind: KeyF1}, paramAt(ps, 1))
	case '~':
		switch paramAt(ps, 0) {
		case 27:
			// xterm modifyOtherKeys: CSI 27 ; modifier ; code ~.
			k := keyFromCode(paramAt(ps, 2))
			if k.Kind == KeyOther {
				return k
			}
			return normalizeModKeys(withMods(k, paramAt(ps, 1)))
		case 200:
			return Key{Kind: KeyPaste, Paste: d.readPaste()}
		case 11:
			return withMods(Key{Kind: KeyF1}, paramAt(ps, 1))
		case 1, 7:
			return withMods(Key{Kind: KeyHome}, paramAt(ps, 1))
		case 4, 8:
			return withMods(Key{Kind: KeyEnd}, paramAt(ps, 1))
		case 3:
			return withMods(Key{Kind: KeyDelete}, paramAt(ps, 1))
		case 5:
			return withMods(Key{Kind: KeyPgUp}, paramAt(ps, 1))
		case 6:
			return withMods(Key{Kind: KeyPgDn}, paramAt(ps, 1))
		}
		return Key{Kind: KeyOther}
	case 'Z':
		// CSI Z (backtab) = Shift+Tab; параметры могут нести модификаторы.
		k := withMods(Key{Kind: KeyTab}, paramAt(ps, 1))
		k.Shift = true
		return k
	case 'u':
		return csiKeyCode(ps)
	}
	return Key{Kind: KeyOther}
}

// parseSGRMouse разбирает SGR-мышь (ESC [ < b ; x ; y M/m): кнопка и
// модификаторы в b (4 Shift, 8 Alt, 16 Ctrl, 32 motion, 64 wheel), x/y —
// 1-based колонка/строка. Motion-события и некорректные параметры → KeyOther.
func parseSGRMouse(final byte, params string) Key {
	parts := strings.Split(params, ";")
	if len(parts) < 3 {
		return Key{Kind: KeyOther}
	}
	var vals [3]int
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return Key{Kind: KeyOther}
		}
		vals[i] = n
	}
	b, x, y := vals[0], vals[1], vals[2]
	if b < 0 || x < 1 || y < 1 || b&32 != 0 || b&128 != 0 {
		return Key{Kind: KeyOther}
	}
	button := b & 3
	if b&64 != 0 {
		button += 64
	}
	return Key{
		Kind:         KeyMouse,
		Alt:          b&8 != 0,
		Ctrl:         b&16 != 0,
		Shift:        b&4 != 0,
		MouseButton:  button,
		MouseCol:     x,
		MouseRow:     y,
		MouseRelease: final == 'm',
	}
}

// seqCursorKind — стрелки и Home/End по финальному байту.
func seqCursorKind(final byte) KeyKind {
	switch final {
	case 'A':
		return KeyUp
	case 'B':
		return KeyDown
	case 'C':
		return KeyRight
	case 'D':
		return KeyLeft
	case 'H':
		return KeyHome
	case 'F':
		return KeyEnd
	}
	return KeyOther
}

// csiKeyCode разбирает CSI u (kitty keyboard protocol): код клавиши и модификатор.
func csiKeyCode(ps []int) Key {
	k := keyFromCode(paramAt(ps, 0))
	if k.Kind == KeyOther {
		return k
	}
	return normalizeModKeys(withMods(k, paramAt(ps, 1)))
}

// normalizeModKeys приводит Ctrl-буквы и Ctrl+Backspace из расширенных
// протоколов (kitty CSI u, xterm modifyOtherKeys) к тем же Key, что дают
// legacy управляющие байты: Ctrl+C → KeyCtrlC (а не KeyRune с Ctrl).
func normalizeModKeys(k Key) Key {
	if !k.Ctrl {
		return k
	}
	switch k.Kind {
	case KeyRune:
		if k.Rune >= 'a' && k.Rune <= 'z' {
			if kind := ctrlKind(byte(k.Rune-'a') + 1); kind != KeyOther {
				k.Kind = kind
			}
		}
	case KeyBackspace:
		k.Ctrl = false
	}
	return k
}

// keyFromCode сопоставляет код клавиши (kitty CSI u, xterm modifyOtherKeys) виду клавиши.
func keyFromCode(code int) Key {
	if code <= 0 {
		return Key{Kind: KeyOther}
	}
	switch code {
	case 13, 57414: // Enter, KP_ENTER
		return Key{Kind: KeyEnter}
	case 9:
		return Key{Kind: KeyTab}
	case 27:
		return Key{Kind: KeyEsc}
	case 8, 127:
		return Key{Kind: KeyBackspace}
	}
	// Цифры и операторы цифровой клавиатуры (kitty keyboard protocol).
	if code >= 57399 && code <= 57408 { // KP_0..KP_9
		return Key{Kind: KeyRune, Rune: rune('0' + code - 57399)}
	}
	switch code {
	case 57409:
		return Key{Kind: KeyRune, Rune: '.'}
	case 57410:
		return Key{Kind: KeyRune, Rune: '/'}
	case 57411:
		return Key{Kind: KeyRune, Rune: '*'}
	case 57412:
		return Key{Kind: KeyRune, Rune: '-'}
	case 57413:
		return Key{Kind: KeyRune, Rune: '+'}
	case 57415:
		return Key{Kind: KeyRune, Rune: '='}
	case 57416:
		return Key{Kind: KeyRune, Rune: ','}
	case 57417:
		return Key{Kind: KeyLeft}
	case 57418:
		return Key{Kind: KeyRight}
	case 57419:
		return Key{Kind: KeyUp}
	case 57420:
		return Key{Kind: KeyDown}
	case 57421:
		return Key{Kind: KeyPgUp}
	case 57422:
		return Key{Kind: KeyPgDn}
	case 57423:
		return Key{Kind: KeyHome}
	case 57424:
		return Key{Kind: KeyEnd}
	case 57426:
		return Key{Kind: KeyDelete}
	case 57364:
		return Key{Kind: KeyF1}
	}
	// Служебные клавиши kitty (lock/function/media/modifier, KP_INSERT/KP_BEGIN
	// и прочие коды Private Use Area 0xE000..0xF8FF) — без руны-«тофу».
	if code >= 0xE000 && code <= 0xF8FF {
		return Key{Kind: KeyOther}
	}
	if code < 32 || !utf8.ValidRune(rune(code)) {
		return Key{Kind: KeyOther}
	}
	return Key{Kind: KeyRune, Rune: rune(code)}
}

// readPaste читает текст до закрывающей последовательности ESC [ 201 ~.
// Если поток оборвался, возвращает то, что успел получить.
func (d *Decoder) readPaste() string {
	const end = "\x1b[201~"
	var buf []byte
	matched := 0
	for {
		b, ok := d.peekByte(pasteTimeout)
		if !ok {
			break
		}
		d.popByte()
		if b == end[matched] {
			matched++
			if matched == len(end) {
				// Уже записанные байты терминатора в текст не входят.
				buf = buf[:len(buf)-(len(end)-1)]
				break
			}
		} else {
			matched = 0
			if b == end[0] {
				matched = 1
			}
		}
		buf = append(buf, b)
	}
	return string(buf)
}

// withMods выставляет модификаторы по коду xterm.
func withMods(k Key, mod int) Key {
	k.Alt, k.Ctrl, k.Shift = modifiers(mod)
	return k
}

// modifiers разбирает код модификатора xterm (1 + маска Shift/Alt/Ctrl).
func modifiers(v int) (alt, ctrl, shift bool) {
	if v <= 1 {
		return false, false, false
	}
	m := v - 1
	return m&2 != 0, m&4 != 0, m&1 != 0
}

// parseParams разбирает параметры последовательности ("1;3" → [1, 3]).
func parseParams(s string) []int {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ";")
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			n = 0
		}
		out[i] = n
	}
	return out
}

// paramAt возвращает i-й параметр последовательности или 0.
func paramAt(ps []int, i int) int {
	if i < len(ps) {
		return ps[i]
	}
	return 0
}
