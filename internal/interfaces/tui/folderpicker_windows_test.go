//go:build windows

package tui

import (
	"strings"
	"testing"

	"ares/internal/term"
)

func TestFolderPickerDrivesWindows(t *testing.T) {
	if len(folderPickerDrives()) == 0 {
		t.Errorf("folderPickerDrives() не вернул ни одного корня диска")
	}
	a, _ := newMenuApp(t)
	root := cleanAbsPath(t, t.TempDir())
	orig := folderPickerDrives
	t.Cleanup(func() { folderPickerDrives = orig })
	folderPickerDrives = func() []string { return []string{root} }

	var picked string
	canceled := 0
	a.openFolderPicker("Drives", a.rt.Workspace, func(p string) { picked = p }, func() { canceled++ })
	if !hasSelectValue(a, "nav:drives") {
		t.Fatalf("нет пункта nav:drives: %v", dialogValues(t, a))
	}
	pickValue(t, a, "nav:drives")
	d := openSelectDialog(t, a)
	if d.Title() != "Drives" {
		t.Fatalf("drives title = %q", d.Title())
	}
	if !hasSelectValue(a, "drive:"+root) || !hasSelectValue(a, "back") {
		t.Errorf("drives items = %v", dialogValues(t, a))
	}
	pickValue(t, a, "back")
	if d := openSelectDialog(t, a); d.Title() != "Drives" && d.Title() != "Select folder" {
		t.Errorf("после back title = %q", d.Title())
	}
	if !hasSelectValue(a, "nav:drives") {
		t.Fatalf("после back нет nav:drives: %v", dialogValues(t, a))
	}
	pickValue(t, a, "nav:drives")
	pickValue(t, a, "drive:"+root)
	if got := pickerBody(a); !strings.Contains(got, root) {
		t.Errorf("bodyLines после выбора диска = %q, want %q", got, root)
	}
	pickValue(t, a, "pick")
	if picked != root {
		t.Errorf("picked = %q, want %q", picked, root)
	}
	if canceled != 0 {
		t.Errorf("onCancel вызван %d раз", canceled)
	}
	a.handleKey(kKind(term.KeyEsc))
}
