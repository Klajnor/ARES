package tui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ares/internal/term"
)

func hasSelectValue(a *fsApp, value string) bool {
	d, ok := a.dlg.(*selectDialog)
	if !ok || d == nil {
		return false
	}
	for _, it := range d.items {
		if it.Value == value {
			return true
		}
	}
	return false
}

func pickerBody(a *fsApp) string {
	d, ok := a.dlg.(*selectDialog)
	if !ok || d == nil {
		return ""
	}
	return strings.Join(d.bodyLines, "\n")
}

func cleanAbsPath(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatalf("filepath.Abs(%q): %v", p, err)
	}
	return filepath.Clean(abs)
}

// pickFolderManual — в открытом файловом браузере выбрать папку через «Ввести путь вручную…».
func pickFolderManual(t *testing.T, a *fsApp, dir string) {
	t.Helper()
	pickValue(t, a, "manual")
	replaceManageInput(t, a, dir)
}

func TestFolderPickerNavigatePickCancel(t *testing.T) {
	a, _ := newMenuApp(t)
	root := cleanAbsPath(t, t.TempDir())
	for _, sub := range []string{"a", "b", filepath.Join("a", "sub"), ".hiddendir"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"file.txt", ".hidden", ".hiddenfile"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Симлинк на каталог: если ОС позволяет создать — не должен попадать в список.
	symlinkOK := os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "linkdir")) == nil

	var picked string
	canceled := 0
	onPick := func(p string) { picked = p }
	onCancel := func() { canceled++ }

	a.openFolderPicker("Pick dir", root, onPick, onCancel)
	d := openSelectDialog(t, a)
	if d.Title() != "Pick dir" {
		t.Fatalf("title = %q", d.Title())
	}
	if !strings.Contains(pickerBody(a), root) {
		t.Errorf("bodyLines должны содержать %q: %q", root, pickerBody(a))
	}
	for _, want := range []string{
		"dir:" + filepath.Join(root, "a"),
		"dir:" + filepath.Join(root, "b"),
		"nav:up", "pick", "manual",
	} {
		if !hasSelectValue(a, want) {
			t.Errorf("нет пункта %q (есть %v)", want, dialogValues(t, a))
		}
	}
	for _, unwanted := range []string{
		"dir:" + filepath.Join(root, "file.txt"),
		"dir:" + filepath.Join(root, ".hidden"),
		"dir:" + filepath.Join(root, ".hiddendir"),
		"dir:" + filepath.Join(root, ".hiddenfile"),
	} {
		if hasSelectValue(a, unwanted) {
			t.Errorf("неожиданный пункт %q (есть %v)", unwanted, dialogValues(t, a))
		}
	}
	if symlinkOK && hasSelectValue(a, "dir:"+filepath.Join(root, "linkdir")) {
		t.Errorf("симлинк-каталог попал в список: %v", dialogValues(t, a))
	}
	if runtime.GOOS == "windows" {
		if !hasSelectValue(a, "nav:drives") {
			t.Errorf("на Windows должен быть пункт nav:drives: %v", dialogValues(t, a))
		}
		if hasSelectValue(a, "nav:root") {
			t.Errorf("на Windows не должно быть nav:root: %v", dialogValues(t, a))
		}
	} else {
		if !hasSelectValue(a, "nav:root") {
			t.Errorf("на Unix должен быть пункт nav:root: %v", dialogValues(t, a))
		}
		if hasSelectValue(a, "nav:drives") {
			t.Errorf("на Unix не должно быть nav:drives: %v", dialogValues(t, a))
		}
	}

	// Переход в подкаталог a.
	pickValue(t, a, "dir:"+filepath.Join(root, "a"))
	if got := pickerBody(a); !strings.Contains(got, filepath.Join(root, "a")) {
		t.Errorf("bodyLines после перехода = %q", got)
	}
	if !hasSelectValue(a, "dir:"+filepath.Join(root, "a", "sub")) {
		t.Errorf("нет подкаталога sub: %v", dialogValues(t, a))
	}
	// Наверх.
	pickValue(t, a, "nav:up")
	if got := pickerBody(a); !strings.Contains(got, root) {
		t.Errorf("bodyLines после nav:up = %q", got)
	}
	if !hasSelectValue(a, "dir:"+filepath.Join(root, "a")) {
		t.Errorf("после nav:up нет dir:a: %v", dialogValues(t, a))
	}
	// Выбор текущей папки.
	pickValue(t, a, "pick")
	if picked != root {
		t.Errorf("picked = %q, want %q", picked, root)
	}
	if canceled != 0 {
		t.Errorf("onCancel вызван %d раз", canceled)
	}

	// Отмена по Esc.
	picked = ""
	a.openFolderPicker("Pick dir", root, onPick, onCancel)
	openSelectDialog(t, a)
	a.handleKey(kKind(term.KeyEsc))
	if canceled != 1 {
		t.Errorf("onCancel после Esc = %d, want 1", canceled)
	}
	if picked != "" {
		t.Errorf("onPick вызван при отмене: %q", picked)
	}
	if a.dlg != nil {
		t.Errorf("диалог не закрыт: %T", a.dlg)
	}
}

func TestFolderPickerStartDirFallback(t *testing.T) {
	a, _ := newMenuApp(t)
	root := cleanAbsPath(t, t.TempDir())
	ws := cleanAbsPath(t, a.rt.Workspace)

	var picked string
	a.openFolderPicker("P", filepath.Join(root, "nope-does-not-exist"), func(p string) { picked = p }, nil)
	if got := pickerBody(a); !strings.Contains(got, ws) {
		t.Errorf("fallback на workspace: bodyLines = %q, want %q", got, ws)
	}
	a.handleKey(kKind(term.KeyEsc))

	a.openFolderPicker("P", "", func(p string) { picked = p }, nil)
	if got := pickerBody(a); !strings.Contains(got, ws) {
		t.Errorf("пустой startDir: bodyLines = %q, want %q", got, ws)
	}
	a.handleKey(kKind(term.KeyEsc))
	if picked != "" {
		t.Errorf("onPick вызван при отмене: %q", picked)
	}
}

func TestFolderPickerManualInput(t *testing.T) {
	a, _ := newMenuApp(t)
	root := cleanAbsPath(t, t.TempDir())
	sub := filepath.Join(root, "a")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var picked string
	canceled := 0
	onPick := func(p string) { picked = p }
	onCancel := func() { canceled++ }

	a.openFolderPicker("Pick dir", root, onPick, onCancel)
	pickValue(t, a, "manual")
	in := openInputDialog(t, a)
	if in.Title() != "Folder path" {
		t.Errorf("manual title = %q", in.Title())
	}
	if got := filepath.Clean(in.Value()); got != root {
		t.Errorf("manual initial = %q, want %q", got, root)
	}
	replaceManageInput(t, a, sub)
	if picked != sub {
		t.Errorf("picked = %q, want %q", picked, sub)
	}
	if canceled != 0 {
		t.Errorf("onCancel вызван %d раз", canceled)
	}

	// Несуществующий путь: ошибка, повторный ввод с тем же значением.
	picked = ""
	a.openFolderPicker("Pick dir", root, onPick, onCancel)
	pickValue(t, a, "manual")
	openInputDialog(t, a)
	missing := filepath.Join(root, "missing")
	replaceManageInput(t, a, missing)
	kind, text := lastBlockText(a)
	if kind != blockError || !strings.Contains(text, "not a directory") {
		t.Errorf("блок ошибки = %v %q", kind, text)
	}
	in = openInputDialog(t, a)
	if got := filepath.Clean(in.Value()); got != missing {
		t.Errorf("повторный ввод = %q, want %q", got, missing)
	}
	// Esc в ручном вводе → возврат в браузер (не отмена).
	a.handleKey(kKind(term.KeyEsc))
	if canceled != 0 {
		t.Errorf("Esc в ручном вводе отменил выбор: canceled=%d", canceled)
	}
	d := openSelectDialog(t, a)
	if d.Title() != "Pick dir" {
		t.Errorf("после Esc ожидался браузер, получено %q", d.Title())
	}
	// Esc в браузере → отмена.
	a.handleKey(kKind(term.KeyEsc))
	if canceled != 1 {
		t.Errorf("onCancel после Esc в браузере = %d, want 1", canceled)
	}
}

func TestFolderPickerUnreadableDirectory(t *testing.T) {
	a, _ := newMenuApp(t)
	root := cleanAbsPath(t, t.TempDir())
	bad := filepath.Join(root, "bad")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	orig := folderPickerReadDir
	t.Cleanup(func() { folderPickerReadDir = orig })
	folderPickerReadDir = func(path string) ([]os.DirEntry, error) {
		if path == bad {
			return nil, errors.New("access denied")
		}
		return os.ReadDir(path)
	}
	var picked string
	canceled := 0
	a.openFolderPicker("Pick dir", root, func(p string) { picked = p }, func() { canceled++ })
	pickValue(t, a, "dir:"+bad)
	body := pickerBody(a)
	if !strings.Contains(body, "Cannot read directory") || !strings.Contains(body, "access denied") {
		t.Errorf("bodyLines недоступного каталога = %q", body)
	}
	for _, want := range []string{"nav:up", "pick", "manual"} {
		if !hasSelectValue(a, want) {
			t.Errorf("нет пункта %q: %v", want, dialogValues(t, a))
		}
	}
	pickValue(t, a, "nav:up")
	if !hasSelectValue(a, "dir:"+bad) {
		t.Errorf("после nav:up нет dir:bad: %v", dialogValues(t, a))
	}
	pickValue(t, a, "dir:"+bad)
	pickValue(t, a, "pick")
	if picked != bad {
		t.Errorf("picked = %q, want %q", picked, bad)
	}
	if canceled != 0 {
		t.Errorf("onCancel вызван %d раз", canceled)
	}
}

func TestFolderPickerHomeAndRootItems(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix-only: корень файловой системы")
	}
	a, _ := newMenuApp(t)
	root := cleanAbsPath(t, t.TempDir())
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skipf("UserHomeDir недоступен: %v", err)
	}
	home = filepath.Clean(home)
	a.openFolderPicker("P", root, nil, nil)
	openSelectDialog(t, a)
	if home != root && !hasSelectValue(a, "nav:home") {
		t.Errorf("нет пункта nav:home: %v", dialogValues(t, a))
	}
	if !hasSelectValue(a, "nav:root") {
		t.Errorf("нет пункта nav:root: %v", dialogValues(t, a))
	}
	pickValue(t, a, "nav:root")
	d := openSelectDialog(t, a)
	if len(d.bodyLines) == 0 || d.bodyLines[0] != "/" {
		t.Errorf("bodyLines в корне = %v", d.bodyLines)
	}
	if hasSelectValue(a, "nav:up") {
		t.Errorf("в корне не должно быть nav:up: %v", dialogValues(t, a))
	}
	pickValue(t, a, "nav:home")
	d = openSelectDialog(t, a)
	if len(d.bodyLines) == 0 || d.bodyLines[0] != home {
		t.Errorf("bodyLines в home = %v, want %q", d.bodyLines, home)
	}
	a.handleKey(kKind(term.KeyEsc))
}
