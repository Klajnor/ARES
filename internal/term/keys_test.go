package term

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// oneByteReader отдаёт данные строго по одному байту за Read.
type oneByteReader struct {
	data []byte
	i    int
}

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.i >= len(r.data) {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = r.data[r.i]
	r.i++
	return 1, nil
}

// keyCases — таблица «ввод → ожидаемые клавиши».
var keyCases = []struct {
	name string
	in   string
	want []Key
}{
	{"руна", "a", []Key{{Kind: KeyRune, Rune: 'a'}}},
	{"пробел", " ", []Key{{Kind: KeyRune, Rune: ' '}}},
	{"utf8 я", "я", []Key{{Kind: KeyRune, Rune: 'я'}}},
	{"utf8 3 байта", "★", []Key{{Kind: KeyRune, Rune: '★'}}},
	{"ввод CR", "\r", []Key{{Kind: KeyEnter}}},
	{"ввод LF (Ctrl+J)", "\n", []Key{{Kind: KeyEnter, Ctrl: true, Rune: 'j'}}},
	{"таб", "\t", []Key{{Kind: KeyTab}}},
	{"backspace 0x7f", "\x7f", []Key{{Kind: KeyBackspace}}},
	{"backspace 0x08", "\x08", []Key{{Kind: KeyBackspace}}},

	// Ctrl-байты.
	{"ctrl-a", "\x01", []Key{{Kind: KeyCtrlA, Rune: 'a', Ctrl: true}}},
	{"ctrl-c", "\x03", []Key{{Kind: KeyCtrlC, Rune: 'c', Ctrl: true}}},
	{"ctrl-d", "\x04", []Key{{Kind: KeyCtrlD, Rune: 'd', Ctrl: true}}},
	{"ctrl-e", "\x05", []Key{{Kind: KeyCtrlE, Rune: 'e', Ctrl: true}}},
	{"ctrl-g", "\x07", []Key{{Kind: KeyCtrlG, Rune: 'g', Ctrl: true}}},
	{"ctrl-k", "\x0b", []Key{{Kind: KeyCtrlK, Rune: 'k', Ctrl: true}}},
	{"ctrl-l", "\x0c", []Key{{Kind: KeyCtrlL, Rune: 'l', Ctrl: true}}},
	{"ctrl-o", "\x0f", []Key{{Kind: KeyCtrlO, Rune: 'o', Ctrl: true}}},
	{"ctrl-t", "\x14", []Key{{Kind: KeyCtrlT, Rune: 't', Ctrl: true}}},
	{"ctrl-u", "\x15", []Key{{Kind: KeyCtrlU, Rune: 'u', Ctrl: true}}},
	{"ctrl-w", "\x17", []Key{{Kind: KeyCtrlW, Rune: 'w', Ctrl: true}}},
	{"неизвестный ctrl", "\x02", []Key{{Kind: KeyOther, Rune: 'b', Ctrl: true}}},
	{"ctrl-@", "\x00", []Key{{Kind: KeyOther, Ctrl: true}}},

	// Стрелки: CSI и SS3.
	{"up CSI", "\x1b[A", []Key{{Kind: KeyUp}}},
	{"down CSI", "\x1b[B", []Key{{Kind: KeyDown}}},
	{"right CSI", "\x1b[C", []Key{{Kind: KeyRight}}},
	{"left CSI", "\x1b[D", []Key{{Kind: KeyLeft}}},
	{"up SS3", "\x1bOA", []Key{{Kind: KeyUp}}},
	{"down SS3", "\x1bOB", []Key{{Kind: KeyDown}}},
	{"right SS3", "\x1bOC", []Key{{Kind: KeyRight}}},
	{"left SS3", "\x1bOD", []Key{{Kind: KeyLeft}}},

	// Home/End/PgUp/PgDn/Delete.
	{"home CSI H", "\x1b[H", []Key{{Kind: KeyHome}}},
	{"end CSI F", "\x1b[F", []Key{{Kind: KeyEnd}}},
	{"home CSI 1~", "\x1b[1~", []Key{{Kind: KeyHome}}},
	{"end CSI 4~", "\x1b[4~", []Key{{Kind: KeyEnd}}},
	{"home CSI 7~", "\x1b[7~", []Key{{Kind: KeyHome}}},
	{"end CSI 8~", "\x1b[8~", []Key{{Kind: KeyEnd}}},
	{"home SS3 H", "\x1bOH", []Key{{Kind: KeyHome}}},
	{"end SS3 F", "\x1bOF", []Key{{Kind: KeyEnd}}},
	{"pgup", "\x1b[5~", []Key{{Kind: KeyPgUp}}},
	{"pgdn", "\x1b[6~", []Key{{Kind: KeyPgDn}}},
	{"delete", "\x1b[3~", []Key{{Kind: KeyDelete}}},

	// Модификаторы.
	{"shift+enter CSI u", "\x1b[13;2u", []Key{{Kind: KeyEnter, Shift: true}}},
	{"ctrl+enter CSI u", "\x1b[13;5u", []Key{{Kind: KeyEnter, Ctrl: true}}},
	{"alt+enter CSI u", "\x1b[13;3u", []Key{{Kind: KeyEnter, Alt: true}}},
	{"enter CSI u", "\x1b[13u", []Key{{Kind: KeyEnter}}},
	{"ctrl+j CSI u", "\x1b[106;5u", []Key{{Kind: KeyRune, Rune: 'j', Ctrl: true}}},
	{"alt+enter ESC CR", "\x1b\r", []Key{{Kind: KeyEnter, Alt: true}}},
	// Ctrl-буквы из расширенных протоколов равны legacy управляющим байтам.
	{"ctrl+a CSI u", "\x1b[97;5u", []Key{{Kind: KeyCtrlA, Rune: 'a', Ctrl: true}}},
	{"ctrl+a modifyOtherKeys", "\x1b[27;5;97~", []Key{{Kind: KeyCtrlA, Rune: 'a', Ctrl: true}}},
	{"ctrl+c CSI u", "\x1b[99;5u", []Key{{Kind: KeyCtrlC, Rune: 'c', Ctrl: true}}},
	{"ctrl+c modifyOtherKeys", "\x1b[27;5;99~", []Key{{Kind: KeyCtrlC, Rune: 'c', Ctrl: true}}},
	{"ctrl+d CSI u", "\x1b[100;5u", []Key{{Kind: KeyCtrlD, Rune: 'd', Ctrl: true}}},
	{"ctrl+d modifyOtherKeys", "\x1b[27;5;100~", []Key{{Kind: KeyCtrlD, Rune: 'd', Ctrl: true}}},
	{"ctrl+e CSI u", "\x1b[101;5u", []Key{{Kind: KeyCtrlE, Rune: 'e', Ctrl: true}}},
	{"ctrl+e modifyOtherKeys", "\x1b[27;5;101~", []Key{{Kind: KeyCtrlE, Rune: 'e', Ctrl: true}}},
	{"ctrl+g CSI u", "\x1b[103;5u", []Key{{Kind: KeyCtrlG, Rune: 'g', Ctrl: true}}},
	{"ctrl+g modifyOtherKeys", "\x1b[27;5;103~", []Key{{Kind: KeyCtrlG, Rune: 'g', Ctrl: true}}},
	{"ctrl+k CSI u", "\x1b[107;5u", []Key{{Kind: KeyCtrlK, Rune: 'k', Ctrl: true}}},
	{"ctrl+k modifyOtherKeys", "\x1b[27;5;107~", []Key{{Kind: KeyCtrlK, Rune: 'k', Ctrl: true}}},
	{"ctrl+l CSI u", "\x1b[108;5u", []Key{{Kind: KeyCtrlL, Rune: 'l', Ctrl: true}}},
	{"ctrl+l modifyOtherKeys", "\x1b[27;5;108~", []Key{{Kind: KeyCtrlL, Rune: 'l', Ctrl: true}}},
	{"ctrl+o CSI u", "\x1b[111;5u", []Key{{Kind: KeyCtrlO, Rune: 'o', Ctrl: true}}},
	{"ctrl+o modifyOtherKeys", "\x1b[27;5;111~", []Key{{Kind: KeyCtrlO, Rune: 'o', Ctrl: true}}},
	{"ctrl+t CSI u", "\x1b[116;5u", []Key{{Kind: KeyCtrlT, Rune: 't', Ctrl: true}}},
	{"ctrl+t modifyOtherKeys", "\x1b[27;5;116~", []Key{{Kind: KeyCtrlT, Rune: 't', Ctrl: true}}},
	{"ctrl+u CSI u", "\x1b[117;5u", []Key{{Kind: KeyCtrlU, Rune: 'u', Ctrl: true}}},
	{"ctrl+u modifyOtherKeys", "\x1b[27;5;117~", []Key{{Kind: KeyCtrlU, Rune: 'u', Ctrl: true}}},
	{"ctrl+w CSI u", "\x1b[119;5u", []Key{{Kind: KeyCtrlW, Rune: 'w', Ctrl: true}}},
	{"ctrl+w modifyOtherKeys", "\x1b[27;5;119~", []Key{{Kind: KeyCtrlW, Rune: 'w', Ctrl: true}}},
	{"ctrl+backspace CSI u", "\x1b[127;5u", []Key{{Kind: KeyBackspace}}},
	{"ctrl+backspace modifyOtherKeys", "\x1b[27;5;127~", []Key{{Kind: KeyBackspace}}},
	{"ctrl+backspace 8 CSI u", "\x1b[8;5u", []Key{{Kind: KeyBackspace}}},
	{"shift+enter modifyOtherKeys", "\x1b[27;2;13~", []Key{{Kind: KeyEnter, Shift: true}}},
	{"ctrl+enter modifyOtherKeys", "\x1b[27;5;13~", []Key{{Kind: KeyEnter, Ctrl: true}}},
	{"enter modifyOtherKeys", "\x1b[27;1;13~", []Key{{Kind: KeyEnter}}},
	// Numpad (kitty keyboard protocol, коды 57399..57427).
	{"numpad enter CSI u", "\x1b[57414u", []Key{{Kind: KeyEnter}}},
	{"numpad ctrl+enter CSI u", "\x1b[57414;5u", []Key{{Kind: KeyEnter, Ctrl: true}}},
	{"numpad shift+enter CSI u", "\x1b[57414;2u", []Key{{Kind: KeyEnter, Shift: true}}},
	{"numpad enter modifyOtherKeys", "\x1b[27;1;57414~", []Key{{Kind: KeyEnter}}},
	{"numpad 1", "\x1b[57400u", []Key{{Kind: KeyRune, Rune: '1'}}},
	{"numpad add", "\x1b[57413u", []Key{{Kind: KeyRune, Rune: '+'}}},
	{"numpad left", "\x1b[57417u", []Key{{Kind: KeyLeft}}},
	{"numpad down", "\x1b[57420u", []Key{{Kind: KeyDown}}},
	{"numpad end", "\x1b[57424u", []Key{{Kind: KeyEnd}}},
	{"numpad delete", "\x1b[57426u", []Key{{Kind: KeyDelete}}},
	{"numpad insert", "\x1b[57425u", []Key{{Kind: KeyOther}}},
	{"caps lock kitty", "\x1b[57358u", []Key{{Kind: KeyOther}}},
	{"unknown PUA kitty", "\x1b[57499u", []Key{{Kind: KeyOther}}},
	{"shift+tab CSI Z", "\x1b[Z", []Key{{Kind: KeyTab, Shift: true}}},
	{"shift+tab CSI u", "\x1b[9;2u", []Key{{Kind: KeyTab, Shift: true}}},
	{"shift+tab modifyOtherKeys", "\x1b[27;2;9~", []Key{{Kind: KeyTab, Shift: true}}},
	{"esc modifyOtherKeys", "\x1b[27;1;27~", []Key{{Kind: KeyEsc}}},
	{"backspace modifyOtherKeys", "\x1b[27;1;127~", []Key{{Kind: KeyBackspace}}},
	{"некорректный modifyOtherKeys", "\x1b[27;1;1~", []Key{{Kind: KeyOther}}},
	{"alt+up", "\x1b[1;3A", []Key{{Kind: KeyUp, Alt: true}}},
	{"ctrl+delete", "\x1b[3;5~", []Key{{Kind: KeyDelete, Ctrl: true}}},
	{"alt+x", "\x1bx", []Key{{Kind: KeyRune, Rune: 'x', Alt: true}}},
	// F1: SS3, CSI 11~, kitty CSI u и xterm modifyOtherKeys; Alt+7 — руна с Alt.
	{"F1 SS3", "\x1bOP", []Key{{Kind: KeyF1}}},
	{"F1 CSI 11~", "\x1b[11~", []Key{{Kind: KeyF1}}},
	{"F1 CSI 11;2~", "\x1b[11;2~", []Key{{Kind: KeyF1, Shift: true}}},
	{"F1 CSI P shift", "\x1b[1;2P", []Key{{Kind: KeyF1, Shift: true}}},
	{"F1 kitty CSI u", "\x1b[57364u", []Key{{Kind: KeyF1}}},
	{"F1 modifyOtherKeys", "\x1b[27;1;57364~", []Key{{Kind: KeyF1}}},
	{"alt+7", "\x1b7", []Key{{Kind: KeyRune, Rune: '7', Alt: true}}},

	// Bracketed paste с переводом строки внутри.
	{"paste", "\x1b[200~привет\nмир\x1b[201~",
		[]Key{{Kind: KeyPaste, Paste: "привет\nмир"}}},
	{"paste с ESC внутри", "\x1b[200~a\x1b[Zb\x1b[201~",
		[]Key{{Kind: KeyPaste, Paste: "a\x1b[Zb"}}},

	// Одиночный Esc и неизвестные последовательности.
	{"одиночный esc", "\x1b", []Key{{Kind: KeyEsc}}},
	{"esc esc", "\x1b\x1b", []Key{{Kind: KeyEsc}, {Kind: KeyEsc}}},
	{"неизвестная CSI", "\x1b[99~", []Key{{Kind: KeyOther}}},
	{"CSI ?25l", "\x1b[?25l", []Key{{Kind: KeyOther}}},

	// SGR-мышь (normal tracking + 1006): press M / release m.
	{"мышь левая press", "\x1b[<0;10;5M",
		[]Key{{Kind: KeyMouse, MouseButton: MouseLeft, MouseCol: 10, MouseRow: 5}}},
	{"мышь левая release", "\x1b[<0;10;5m",
		[]Key{{Kind: KeyMouse, MouseButton: MouseLeft, MouseCol: 10, MouseRow: 5, MouseRelease: true}}},
	{"мышь средняя press", "\x1b[<1;3;4M",
		[]Key{{Kind: KeyMouse, MouseButton: MouseMiddle, MouseCol: 3, MouseRow: 4}}},
	{"мышь правая press", "\x1b[<2;80;24M",
		[]Key{{Kind: KeyMouse, MouseButton: MouseRight, MouseCol: 80, MouseRow: 24}}},
	{"мышь правая release", "\x1b[<2;80;24m",
		[]Key{{Kind: KeyMouse, MouseButton: MouseRight, MouseCol: 80, MouseRow: 24, MouseRelease: true}}},
	{"колесо вверх", "\x1b[<64;1;1M",
		[]Key{{Kind: KeyMouse, MouseButton: MouseWheelUp, MouseCol: 1, MouseRow: 1}}},
	{"колесо вниз", "\x1b[<65;7;9M",
		[]Key{{Kind: KeyMouse, MouseButton: MouseWheelDown, MouseCol: 7, MouseRow: 9}}},
	{"мышь shift", "\x1b[<4;2;2M",
		[]Key{{Kind: KeyMouse, Shift: true, MouseButton: MouseLeft, MouseCol: 2, MouseRow: 2}}},
	{"мышь alt", "\x1b[<8;2;2M",
		[]Key{{Kind: KeyMouse, Alt: true, MouseButton: MouseLeft, MouseCol: 2, MouseRow: 2}}},
	{"мышь ctrl", "\x1b[<16;2;2M",
		[]Key{{Kind: KeyMouse, Ctrl: true, MouseButton: MouseLeft, MouseCol: 2, MouseRow: 2}}},
	{"мышь shift+alt+ctrl", "\x1b[<28;2;2M",
		[]Key{{Kind: KeyMouse, Shift: true, Alt: true, Ctrl: true, MouseButton: MouseLeft, MouseCol: 2, MouseRow: 2}}},
	{"мышь ctrl+колесо вниз", "\x1b[<81;3;3M",
		[]Key{{Kind: KeyMouse, Ctrl: true, MouseButton: MouseWheelDown, MouseCol: 3, MouseRow: 3}}},
	// Motion (бит 32) игнорируется; битые и обрезанные последовательности → KeyOther.
	{"мышь motion", "\x1b[<32;5;5M", []Key{{Kind: KeyOther}}},
	{"мышь motion с кнопкой", "\x1b[<35;5;5M", []Key{{Kind: KeyOther}}},
	// Расширенные кнопки (бит 128, коды 128–131) не маппятся в левую/среднюю/правую.
	{"мышь расширенная кнопка 128", "\x1b[<128;5;5M", []Key{{Kind: KeyOther}}},
	{"мышь расширенная кнопка 131", "\x1b[<131;5;5M", []Key{{Kind: KeyOther}}},
	{"мышь не хватает параметра", "\x1b[<0;10M", []Key{{Kind: KeyOther}}},
	{"мышь колонка 0", "\x1b[<0;0;5M", []Key{{Kind: KeyOther}}},
	{"мышь строка 0", "\x1b[<0;5;0M", []Key{{Kind: KeyOther}}},
	{"мышь пустая кнопка", "\x1b[<;5;5M", []Key{{Kind: KeyOther}}},
	{"мышь обрезана", "\x1b[<0;10;5", []Key{{Kind: KeyOther}}},
	{"мышь обрезана после <", "\x1b[<", []Key{{Kind: KeyOther}}},
	// Обычные M/m и CSI без «<» мышью не считаются.
	{"CSI M без параметров", "\x1b[M", []Key{{Kind: KeyOther}}},
	{"CSI с M не мышь", "\x1b[1;2M", []Key{{Kind: KeyOther}}},
	{"руна M", "M", []Key{{Kind: KeyRune, Rune: 'M'}}},
	{"руна m", "m", []Key{{Kind: KeyRune, Rune: 'm'}}},
	{"мышь и соседние клавиши", "a\x1b[<0;3;4Mb\x1b[Am\x1b[<2;5;6m",
		[]Key{
			{Kind: KeyRune, Rune: 'a'},
			{Kind: KeyMouse, MouseButton: MouseLeft, MouseCol: 3, MouseRow: 4},
			{Kind: KeyRune, Rune: 'b'},
			{Kind: KeyUp},
			{Kind: KeyRune, Rune: 'm'},
			{Kind: KeyMouse, MouseButton: MouseRight, MouseCol: 5, MouseRow: 6, MouseRelease: true},
		}},
	{"paste после мыши", "\x1b[<0;1;1M\x1b[200~hi\x1b[201~",
		[]Key{
			{Kind: KeyMouse, MouseButton: MouseLeft, MouseCol: 1, MouseRow: 1},
			{Kind: KeyPaste, Paste: "hi"},
		}},

	// Несколько клавиш в одном потоке.
	{"поток клавиш", "a\x1b[Ab\x1b[13;2u\x03",
		[]Key{
			{Kind: KeyRune, Rune: 'a'},
			{Kind: KeyUp},
			{Kind: KeyRune, Rune: 'b'},
			{Kind: KeyEnter, Shift: true},
			{Kind: KeyCtrlC, Rune: 'c', Ctrl: true},
		}},
}

// TestDecoderKeys проверяет разбор последовательностей целиком и по одному байту.
func TestDecoderKeys(t *testing.T) {
	modes := []struct {
		name string
		mk   func(string) io.Reader
	}{
		{"целиком", func(s string) io.Reader { return strings.NewReader(s) }},
		{"по байту", func(s string) io.Reader { return &oneByteReader{data: []byte(s)} }},
	}
	for _, tc := range keyCases {
		for _, mode := range modes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				d := NewDecoder(mode.mk(tc.in))
				for i, want := range tc.want {
					got, err := d.Next()
					if err != nil {
						t.Fatalf("клавиша %d: ошибка %v", i, err)
					}
					if got != want {
						t.Fatalf("клавиша %d: получили %+v, ожидали %+v", i, got, want)
					}
				}
				if _, err := d.Next(); err != io.EOF {
					t.Fatalf("после ввода ожидался io.EOF, получили %v", err)
				}
			})
		}
	}
}

// TestKittyFunctionalKeyCodes проверяет полную таблицу функциональных кодов
// kitty keyboard protocol (CSI u).
func TestKittyFunctionalKeyCodes(t *testing.T) {
	type kc struct {
		code int
		want Key
	}
	var cases []kc
	// KP_0..KP_9.
	for i := 0; i < 10; i++ {
		cases = append(cases, kc{57399 + i, Key{Kind: KeyRune, Rune: rune('0' + i)}})
	}
	// KP_DECIMAL..KP_SEPARATOR (без KP_ENTER 57414 — он уже покрыт keyCases).
	cases = append(cases,
		kc{57409, Key{Kind: KeyRune, Rune: '.'}},
		kc{57410, Key{Kind: KeyRune, Rune: '/'}},
		kc{57411, Key{Kind: KeyRune, Rune: '*'}},
		kc{57412, Key{Kind: KeyRune, Rune: '-'}},
		kc{57413, Key{Kind: KeyRune, Rune: '+'}},
		kc{57414, Key{Kind: KeyEnter}},
		kc{57415, Key{Kind: KeyRune, Rune: '='}},
		kc{57416, Key{Kind: KeyRune, Rune: ','}},
		// KP_LEFT..KP_END.
		kc{57417, Key{Kind: KeyLeft}},
		kc{57418, Key{Kind: KeyRight}},
		kc{57419, Key{Kind: KeyUp}},
		kc{57420, Key{Kind: KeyDown}},
		kc{57421, Key{Kind: KeyPgUp}},
		kc{57422, Key{Kind: KeyPgDn}},
		kc{57423, Key{Kind: KeyHome}},
		kc{57424, Key{Kind: KeyEnd}},
		kc{57425, Key{Kind: KeyOther}}, // KP_INSERT
		kc{57426, Key{Kind: KeyDelete}},
		kc{57427, Key{Kind: KeyOther}}, // KP_BEGIN
		kc{57499, Key{Kind: KeyOther}}, // неизвестный код PUA
		// Обычные Unicode-руны вне PUA остаются KeyRune.
		kc{1103, Key{Kind: KeyRune, Rune: 'я'}},
		kc{19968, Key{Kind: KeyRune, Rune: '一'}},
	)
	// F1 (57364) декодируется в KeyF1; остальные lock/function keys
	// (CAPS_LOCK..F35) и media/modifier keys без руны — KeyOther.
	cases = append(cases, kc{57364, Key{Kind: KeyF1}})
	for code := 57358; code <= 57398; code++ {
		if code == 57364 {
			continue
		}
		cases = append(cases, kc{code, Key{Kind: KeyOther}})
	}
	for code := 57428; code <= 57454; code++ {
		cases = append(cases, kc{code, Key{Kind: KeyOther}})
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("code_%d", c.code), func(t *testing.T) {
			d := NewDecoder(strings.NewReader(fmt.Sprintf("\x1b[%du", c.code)))
			got, err := d.Next()
			if err != nil {
				t.Fatalf("ошибка %v", err)
			}
			if got != c.want {
				t.Fatalf("код %d: получили %+v, ожидали %+v", c.code, got, c.want)
			}
			if _, err := d.Next(); err != io.EOF {
				t.Fatalf("после ввода ожидался io.EOF, получили %v", err)
			}
		})
	}
}

// TestDecoderEOF проверяет пустой ввод.
func TestDecoderEOF(t *testing.T) {
	d := NewDecoder(strings.NewReader(""))
	if _, err := d.Next(); err != io.EOF {
		t.Fatalf("ожидался io.EOF, получили %v", err)
	}
}

// TestDecoderPending проверяет признак наличия буферизованных байт.
func TestDecoderPending(t *testing.T) {
	d := NewDecoder(strings.NewReader("a"))
	if !d.Pending() {
		t.Fatal("Pending: ожидалось true, байт уже в буфере")
	}
	k, err := d.Next()
	if err != nil || k != (Key{Kind: KeyRune, Rune: 'a'}) {
		t.Fatalf("Next: %+v, %v", k, err)
	}
	if d.Pending() {
		t.Fatal("Pending: ожидалось false после исчерпания ввода")
	}
}

// TestDecoderSplitEscape проверяет, что Esc и продолжение CSI, пришедшие
// с паузой, склеиваются в одну клавишу.
func TestDecoderSplitEscape(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	d := NewDecoder(pr)
	go func() {
		pw.Write([]byte("\x1b"))
		time.Sleep(5 * time.Millisecond)
		pw.Write([]byte("[A"))
	}()
	k, err := d.Next()
	if err != nil {
		t.Fatalf("ошибка %v", err)
	}
	if k != (Key{Kind: KeyUp}) {
		t.Fatalf("получили %+v, ожидали KeyUp", k)
	}
}

// TestDecoderLoneEscThenInput проверяет, что одиночный Esc и последующий
// ввод разбираются раздельно.
func TestDecoderLoneEscThenInput(t *testing.T) {
	r := newBlockingReader()
	defer r.close()
	d := NewDecoder(r)
	r.push(0x1b)
	k, err := d.Next()
	if err != nil {
		t.Fatalf("ошибка %v", err)
	}
	if k != (Key{Kind: KeyEsc}) {
		t.Fatalf("получили %+v, ожидали KeyEsc", k)
	}
	r.push('x')
	if !d.Pending() {
		t.Fatal("Pending: ожидалось true после появления новых байт")
	}
	k, err = d.Next()
	if err != nil {
		t.Fatalf("ошибка %v", err)
	}
	if k != (Key{Kind: KeyRune, Rune: 'x'}) {
		t.Fatalf("получили %+v, ожидали руну x", k)
	}
}
