package tui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"ares/internal/app"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/storage"
)

// imageExtensions — расширения, которые @-ссылка трактует как изображение.
var imageExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

// workspaceRoots возвращает корни для @-путей в порядке приоритета:
// явный workspace (--workspace/ARES_WORKSPACE) → effective workspaces сессии
// → runtime workspace → RootDir.
func workspaceRoots(rt *app.Runtime, current *storage.Session) []string {
	if rt == nil {
		return nil
	}
	var dirs []string
	add := func(d string) {
		d = filepath.Clean(strings.TrimSpace(d))
		if d == "" || d == "." {
			return
		}
		for _, x := range dirs {
			if x == d || (runtime.GOOS == "windows" && strings.EqualFold(x, d)) {
				return
			}
		}
		dirs = append(dirs, d)
	}
	if rt.Tctx.WorkspaceExplicit {
		add(rt.Workspace)
	}
	if current != nil && rt.Storage != nil {
		if eff, err := rt.Storage.EffectiveWorkspaces(current.ID); err == nil {
			for _, d := range eff {
				add(d)
			}
		}
	}
	if len(dirs) == 0 {
		add(rt.Workspace)
	}
	if len(dirs) == 0 {
		add(rt.RootDir)
	}
	return dirs
}

// imageRefName возвращает имя (без @) для токена @<path> с расширением
// изображения; пустые и не-изображения игнорируются.
func imageRefName(token string) (string, bool) {
	if !strings.HasPrefix(token, "@") {
		return "", false
	}
	ref := strings.TrimPrefix(token, "@")
	if ref == "" {
		return "", false
	}
	ext := strings.ToLower(filepath.Ext(filepath.FromSlash(ref)))
	if !imageExtensions[ext] {
		return "", false
	}
	return ref, true
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// resolveImageFile ищет файл по @-ссылке: абсолютный путь как есть, иначе
// первый существующий файл в корнях workspaceRoots.
func resolveImageFile(ref string, roots []string) (string, bool) {
	native := filepath.FromSlash(ref)
	if filepath.IsAbs(native) {
		if isRegularFile(native) {
			return native, true
		}
		return "", false
	}
	for _, root := range roots {
		cand := filepath.Join(root, native)
		if isRegularFile(cand) {
			return cand, true
		}
	}
	return "", false
}

// scanImages собирает изображения из @<path>-токенов сообщения (png/jpg/jpeg/
// gif/webp). Текст не меняется; не-изображения и отсутствующие не-изображения
// игнорируются. Ошибки локализованы (tui.image.loadFailed/tooMany).
func scanImages(rt *app.Runtime, current *storage.Session, text, lang string) ([]llm.Image, []string, error) {
	var refs []string
	for _, token := range strings.Fields(text) {
		if name, ok := imageRefName(token); ok {
			refs = append(refs, name)
		}
	}
	if len(refs) == 0 {
		return nil, nil, nil
	}
	if len(refs) > llm.MaxImagesPerMessage {
		return nil, nil, errors.New(i18n.T(lang, "tui.image.tooMany", llm.MaxImagesPerMessage))
	}
	roots := workspaceRoots(rt, current)
	images := make([]llm.Image, 0, len(refs))
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		var (
			img llm.Image
			err error
		)
		if path, ok := resolveImageFile(ref, roots); !ok {
			err = os.ErrNotExist
		} else {
			img, err = llm.ImageFromFile(path)
		}
		if err != nil {
			return nil, nil, errors.New(i18n.T(lang, "tui.image.loadFailed", ref, err.Error()))
		}
		images = append(images, img)
		names = append(names, ref)
	}
	return images, names, nil
}
