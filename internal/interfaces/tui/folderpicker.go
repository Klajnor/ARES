package tui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Хуки для тестов (в _test.go переопределяются с восстановлением через t.Cleanup).
var (
	folderPickerReadDir = os.ReadDir     // чтение каталога (тест может вернуть ошибку доступа)
	folderPickerDrives  = listDriveRoots // корни дисков (Windows; на других ОС nil)
)

// workspacePickerStart возвращает стартовый каталог для файлового браузера —
// существующую рабочую папку runtime (абсолютный очищенный путь; пусто, если
// runtime недоступен или каталог не существует — тогда fallback в folderPickerStartDir).
func (a *fsApp) workspacePickerStart() string {
	if a != nil && a.rt != nil {
		return pickerExistingDir(a.rt.Workspace)
	}
	return ""
}

// pickerExistingDir возвращает абсолютный очищенный путь, если raw — существующий
// каталог; иначе "".
func pickerExistingDir(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		abs = raw
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil || info == nil || !info.IsDir() {
		return ""
	}
	return abs
}

// openFolderPicker открывает файловый браузер для выбора существующего каталога:
// список подкаталогов, «..», домашний каталог, корень (Unix) / диски (Windows),
// «Выбрать эту папку», «Ввести путь вручную…». Esc — отмена (onCancel).
// onPick получает абсолютный очищенный путь существующего каталога.
func (a *fsApp) openFolderPicker(title, startDir string, onPick func(path string), onCancel func()) {
	if strings.TrimSpace(title) == "" {
		title = a.tr("tui.folder.title")
	}
	a.openFolderPickerAt(title, a.folderPickerStartDir(startDir), onPick, onCancel, "")
}

// folderPickerStartDir: startDir (если существующий каталог) → a.rt.Workspace
// (если существующий каталог) → домашний каталог (os.UserHomeDir) →
// os.Getwd() (абсолютный путь) → ".".
func (a *fsApp) folderPickerStartDir(startDir string) string {
	if d := pickerExistingDir(startDir); d != "" {
		return d
	}
	if a != nil && a.rt != nil && strings.TrimSpace(a.rt.Workspace) != "" {
		if d := pickerExistingDir(a.rt.Workspace); d != "" {
			return d
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if d := pickerExistingDir(home); d != "" {
			return d
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if d := pickerExistingDir(wd); d != "" {
			return d
		}
		if abs, err := filepath.Abs(wd); err == nil {
			return filepath.Clean(abs)
		}
	}
	return "."
}

// openFolderPickerAt открывает файловый браузер на каталоге dir (переоткрывается
// на каждом шаге навигации; прокрутка/фильтр/мышь/Esc — из selectDialog).
func (a *fsApp) openFolderPickerAt(title, dir string, onPick func(string), onCancel func(), notice string) {
	dir = filepath.Clean(dir)
	items := make([]selectItem, 0, 16)
	if parent := filepath.Dir(dir); parent != dir {
		items = append(items, selectItem{Label: "..", Desc: a.tr("tui.folder.upDesc"), Value: "nav:up"})
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		home = filepath.Clean(home)
	}
	if home != "" && home != dir {
		items = append(items, selectItem{Label: a.tr("tui.folder.home"), Desc: a.tr("tui.folder.homeDesc"), Value: "nav:home"})
	}
	if runtime.GOOS != "windows" && dir != "/" {
		items = append(items, selectItem{Label: a.tr("tui.folder.root"), Desc: a.tr("tui.folder.rootDesc"), Value: "nav:root"})
	}
	if runtime.GOOS == "windows" {
		items = append(items, selectItem{Label: a.tr("tui.folder.drives"), Desc: a.tr("tui.folder.drivesDesc"), Value: "nav:drives"})
	}
	entries, err := folderPickerReadDir(dir)
	if err != nil {
		readErrText := a.tr("tui.folder.readError", cleanSingleLine(err.Error()))
		if notice != "" {
			notice = notice + "\n" + readErrText
		} else {
			notice = readErrText
		}
	} else {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if runtime.GOOS == "windows" && strings.HasPrefix(name, "$") {
				continue
			}
			names = append(names, name)
		}
		sort.SliceStable(names, func(i, j int) bool {
			li, lj := strings.ToLower(names[i]), strings.ToLower(names[j])
			if li == lj {
				return names[i] < names[j]
			}
			return li < lj
		})
		for _, name := range names {
			full := filepath.Join(dir, name)
			items = append(items, selectItem{Label: name, Desc: full, Value: "dir:" + full})
		}
	}
	items = append(items,
		selectItem{Label: a.tr("tui.folder.select"), Desc: a.tr("tui.folder.selectDesc"), Value: "pick"},
		selectItem{Label: a.tr("tui.folder.manual"), Desc: a.tr("tui.folder.manualDesc"), Value: "manual"},
	)
	a.openSelect(title, items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" {
			if onCancel != nil {
				onCancel()
			}
			return
		}
		if next, ok := strings.CutPrefix(res.Value, "dir:"); ok {
			a.openFolderPickerAt(title, next, onPick, onCancel, "")
			return
		}
		switch res.Value {
		case "nav:up":
			a.openFolderPickerAt(title, filepath.Dir(dir), onPick, onCancel, "")
		case "nav:home":
			if home != "" {
				a.openFolderPickerAt(title, home, onPick, onCancel, "")
			} else {
				a.openFolderPickerAt(title, dir, onPick, onCancel, "")
			}
		case "nav:root":
			a.openFolderPickerAt(title, "/", onPick, onCancel, "")
		case "nav:drives":
			a.openFolderDrives(title, dir, onPick, onCancel)
		case "pick":
			if onPick != nil {
				onPick(dir)
			}
		case "manual":
			a.openFolderPickerManual(title, dir, onPick, onCancel)
		default:
			a.openFolderPickerAt(title, dir, onPick, onCancel, "")
		}
	})
	if d, ok := a.dlg.(*selectDialog); ok {
		lines := []string{cleanSingleLine(dir)}
		if notice != "" {
			lines = append(lines, WordWrap(notice, 68)...)
		}
		d.bodyLines = lines
	}
}

// openFolderPickerManual — ручной ввод пути (текстовый input-диалог): при ошибке
// (не каталог) показывает ошибку и переоткрывает ввод с тем же значением;
// Esc возвращает в файловый браузер (не отменяет выбор целиком).
func (a *fsApp) openFolderPickerManual(title, dir string, onPick func(string), onCancel func()) {
	a.openFolderPickerManualInitial(title, dir, dir, onPick, onCancel)
}

func (a *fsApp) openFolderPickerManualInitial(title, dir, initial string, onPick func(string), onCancel func()) {
	a.openDialog(newInputDialog(a.tr("tui.folder.manualTitle"), a.tr("tui.manage.pathPrompt"), initial, false, a.th, a.lang),
		func(res DialogResult) {
			if !res.Accepted {
				a.openFolderPickerAt(title, dir, onPick, onCancel, "")
				return
			}
			v := strings.TrimSpace(res.Value)
			if v == "" {
				a.openFolderPickerAt(title, dir, onPick, onCancel, "")
				return
			}
			abs, err := filepath.Abs(v)
			if err == nil {
				var info os.FileInfo
				info, err = os.Stat(abs)
				if err == nil && (info == nil || !info.IsDir()) {
					err = errors.New("not a directory")
				}
			}
			if err != nil {
				a.addError(errors.New(a.tr("tui.folder.notDir", cleanSingleLine(v))))
				a.openFolderPickerManualInitial(title, dir, v, onPick, onCancel)
				return
			}
			if onPick != nil {
				onPick(filepath.Clean(abs))
			}
		})
}

// openFolderDrives — список корней дисков (Windows): выбор корня открывает
// файловый браузер на нём; Back возвращает в браузер на dir.
func (a *fsApp) openFolderDrives(title, dir string, onPick func(string), onCancel func()) {
	roots := folderPickerDrives()
	if len(roots) == 0 {
		a.openFolderPickerAt(title, dir, onPick, onCancel, a.tr("tui.folder.noDrives"))
		return
	}
	items := make([]selectItem, 0, len(roots)+1)
	for _, root := range roots {
		items = append(items, selectItem{Label: root, Desc: a.tr("tui.folder.driveDesc"), Value: "drive:" + root})
	}
	items = append(items, a.backItem())
	a.openSelect(a.tr("tui.folder.drivesTitle"), items, func(res DialogResult) {
		if !res.Accepted || res.Value == "" || res.Value == "back" {
			a.openFolderPickerAt(title, dir, onPick, onCancel, "")
			return
		}
		if root, ok := strings.CutPrefix(res.Value, "drive:"); ok {
			a.openFolderPickerAt(title, root, onPick, onCancel, "")
			return
		}
		a.openFolderPickerAt(title, dir, onPick, onCancel, "")
	})
}
