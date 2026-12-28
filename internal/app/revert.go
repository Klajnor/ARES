package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/security"
	"ares/internal/snapshots"
	"ares/internal/tools/builtin"
)

// RevertResult — итог отката файлов и активной ветки сессии к чекпоинту хода.
type RevertResult struct {
	CheckpointID  string
	BaseLeafID    string
	FilesRestored int      // восстановлено существовавших файлов
	FilesRemoved  int      // удалено созданных ходом файлов
	Skipped       []string // безопасные относительные пути + локализованная причина пропуска
	Incomplete    bool     // чекпоинт был помечен неполным
}

const (
	revertKindRestore = iota
	revertKindRemove
)

type revertFileOp struct {
	Kind     int
	Resolved builtin.ResolvedPath
	Data     []byte
	Perm     os.FileMode
	Display  string
}

func (r *Runtime) revertLang() string {
	if r != nil {
		if lang := i18n.Normalize(r.Config.Lang); lang != "" {
			return lang
		}
	}
	return i18n.Lang()
}

func (r *Runtime) revertDataDir() string {
	if r == nil {
		return ""
	}
	if d := strings.TrimSpace(r.Tctx.DataDir); d != "" {
		return d
	}
	return strings.TrimSpace(r.Config.DataDir)
}

// ListSessionCheckpoints возвращает чекпоинты корневой сессии (новые первыми).
// Чтение ничего не создаёт; при пустом sessionID — пустой слайс.
func (r *Runtime) ListSessionCheckpoints(sessionID string) ([]snapshots.Meta, error) {
	lang := r.revertLang()
	if r == nil || r.Storage == nil {
		return nil, errors.New(i18n.T(lang, "app.revert.unavailable"))
	}
	dataDir := r.revertDataDir()
	if dataDir == "" {
		return nil, errors.New(i18n.T(lang, "app.revert.unavailable"))
	}
	if strings.TrimSpace(sessionID) == "" {
		return []snapshots.Meta{}, nil
	}
	list, err := snapshots.GetStore(dataDir).List(sessionID)
	if err != nil {
		return nil, errors.New(i18n.T(lang, "app.revert.listFailed", security.Redact(sessionID), err.Error()))
	}
	return list, nil
}

// LatestCheckpointByBaseLeaf находит самый свежий чекпоинт сессии с данным
// BaseLeafID (для /tree: user-запись с ParentID == BaseLeafID). Не найден — (nil, nil).
func (r *Runtime) LatestCheckpointByBaseLeaf(sessionID, baseLeafID string) (*snapshots.Meta, error) {
	list, err := r.ListSessionCheckpoints(sessionID)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].BaseLeafID == baseLeafID {
			cp := list[i]
			cp.Files = append([]snapshots.FileMeta(nil), list[i].Files...)
			return &cp, nil
		}
	}
	return nil, nil
}

// revertTrustedRoots — единственный список корней, которым доверяет откат:
// эффективные workspace'ы сессии (та же логика, что AgentSystem.effectiveWorkspaces:
// Storage.EffectiveWorkspaces + явный WorkspaceDir) и RootDir АРЭС. Поля
// fm.Root/fm.Abs из meta.json сами по себе НЕ являются доверенным корнем.
func (r *Runtime) revertTrustedRoots(sessionID string) []string {
	raw := make([]string, 0, 6)
	if r.Storage != nil && strings.TrimSpace(sessionID) != "" {
		if eff, err := r.Storage.EffectiveWorkspaces(sessionID); err == nil {
			raw = append(raw, eff...)
		}
	}
	raw = append(raw, r.Tctx.WorkspaceDirs...)
	raw = append(raw, r.Tctx.WorkspaceDir, r.Workspace, r.RootDir, r.Tctx.RootDir)
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		abs, err := filepath.Abs(item)
		if err != nil {
			continue
		}
		abs = filepath.Clean(abs)
		key := abs
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, abs)
	}
	return out
}

// RevertSessionCheckpoint откатывает файлы чекпоинта и активную ветку сессии к
// BaseLeafID. Порядок: проверка сессии/меты → неблокирующий turn lock → актуальные
// trusted roots → ПОЛНАЯ проверка путей и чтение/проверка ВСЕХ блобов в память (до
// первой записи) → восстановление/удаление файлов → SetSessionLeaf (только после
// успешной работы с файлами). История в JSONL не удаляется.
func (r *Runtime) RevertSessionCheckpoint(sessionID, checkpointID string) (*RevertResult, error) {
	lang := r.revertLang()
	if r == nil || r.Storage == nil {
		return nil, errors.New(i18n.T(lang, "app.revert.unavailable"))
	}
	dataDir := r.revertDataDir()
	if dataDir == "" {
		return nil, errors.New(i18n.T(lang, "app.revert.unavailable"))
	}
	sessionID = strings.TrimSpace(sessionID)
	checkpointID = strings.TrimSpace(checkpointID)
	if sessionID == "" {
		return nil, errors.New(i18n.T(lang, "app.revert.sessionNotFound", security.Redact(sessionID)))
	}
	sess, err := r.Storage.GetSession(sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, errors.New(i18n.T(lang, "app.revert.sessionNotFound", security.Redact(sessionID)))
	}
	store := snapshots.GetStore(dataDir)
	meta, err := store.GetMeta(sessionID, checkpointID)
	if err != nil {
		return nil, errors.New(i18n.T(lang, "app.revert.checkpointFailed", security.Redact(checkpointID), err.Error()))
	}
	if len(meta.Files) == 0 {
		return nil, errors.New(i18n.T(lang, "app.revert.noFiles"))
	}

	// Неблокирующий лок хода сессии берётся ДО любых работ с файлами и Storage;
	// порядок локов: turn lock (OS) → Storage (s.mu → storage.lock), как в Run.
	releaseTurn, err := r.Storage.AcquireSessionTurnLock(sessionID)
	if err != nil {
		return nil, err
	}
	defer releaseTurn()

	// Актуальная мета сессии под локом.
	if fresh, gerr := r.Storage.GetSession(sessionID); gerr != nil {
		return nil, gerr
	} else if fresh == nil {
		return nil, errors.New(i18n.T(lang, "app.revert.sessionNotFound", security.Redact(sessionID)))
	}

	// BaseLeafID проверяется до любых изменений файлов на диске: иначе SetSessionLeaf
	// упал бы уже после восстановления файлов.
	if meta.BaseLeafID != "" {
		entries, eerr := r.Storage.GetEntries(sessionID)
		if eerr != nil {
			return nil, errors.New(i18n.T(lang, "app.revert.checkpointFailed", security.Redact(checkpointID), eerr.Error()))
		}
		found := false
		for i := range entries {
			if entries[i].ID == meta.BaseLeafID {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New(i18n.T(lang, "app.revert.badBaseLeaf", security.Redact(checkpointID)))
		}
	}

	trustedRoots := r.revertTrustedRoots(sessionID)
	if len(trustedRoots) == 0 {
		return nil, errors.New(i18n.T(lang, "app.revert.unavailable"))
	}
	knowledgeDir := strings.TrimSpace(r.Config.KnowledgeDir)

	// Предварительная валидация ВСЕХ путей и чтение ВСЕХ блобов в память до первой записи.
	seenAbs := map[string]bool{}
	ops := make([]revertFileOp, 0, len(meta.Files))
	skipped := make([]string, 0)
	for _, fm := range meta.Files {
		rawAbs := strings.TrimSpace(fm.Abs)
		displayRel := security.Redact(strings.TrimSpace(filepath.ToSlash(fm.Rel)))
		if rawAbs == "" || !filepath.IsAbs(rawAbs) {
			return nil, errors.New(i18n.T(lang, "app.revert.badPath", displayRel))
		}
		abs := filepath.Clean(rawAbs)
		var resolved builtin.ResolvedPath
		found := false
		for _, root := range trustedRoots {
			cand, rerr := builtin.ResolveInsideRoot(root, abs)
			if rerr == nil {
				resolved = cand
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New(i18n.T(lang, "app.revert.unsafePath", displayRel))
		}
		// Запрещён только путь, запрещённый ОБОИМИ инструментами записи сессии
		// (self_*/edit: IsWriteForbidden; workspace_write: isWorkspaceWriteForbidden):
		// ровно такие пути могли быть записаны и попасть в снапшот. .git/.env* запрещены
		// обоими, dataDir/knowledgeDir по-прежнему отсекаются ниже по реальному пути.
		if resolved.Rel == "" ||
			(builtin.IsWriteForbidden(resolved.Rel) && builtin.IsWorkspaceWriteForbidden(resolved.Rel)) ||
			(builtin.IsWriteForbidden(resolved.RealRel) && builtin.IsWorkspaceWriteForbidden(resolved.RealRel)) {
			return nil, errors.New(i18n.T(lang, "app.revert.forbiddenPath", security.Redact(resolved.Rel)))
		}
		if builtin.IsInsideDir(resolved.Real, dataDir) ||
			(knowledgeDir != "" && builtin.IsInsideDir(resolved.Real, knowledgeDir)) {
			return nil, errors.New(i18n.T(lang, "app.revert.dataPath", security.Redact(resolved.Rel)))
		}
		dedupKey := resolved.Abs
		if runtime.GOOS == "windows" {
			dedupKey = strings.ToLower(dedupKey)
		}
		if seenAbs[dedupKey] {
			continue
		}
		seenAbs[dedupKey] = true
		display := security.Redact(resolved.Rel)
		if fm.Existed {
			data, berr := store.ReadBlobData(sessionID, meta.ID, fm)
			if berr != nil {
				return nil, errors.New(i18n.T(lang, "app.revert.blobError", display, berr.Error()))
			}
			perm := os.FileMode(fm.Perm) & os.ModePerm
			if perm == 0 {
				perm = 0o644
			}
			info, statErr := os.Lstat(resolved.Abs)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					ops = append(ops, revertFileOp{Kind: revertKindRestore, Resolved: resolved, Data: data, Perm: perm, Display: display})
					continue
				}
				return nil, errors.New(i18n.T(lang, "app.revert.statFailed", display, statErr.Error()))
			}
			if info.Mode()&os.ModeSymlink != 0 {
				skipped = append(skipped, i18n.T(lang, "app.revert.skipSymlink", display))
				continue
			}
			if info.IsDir() {
				skipped = append(skipped, i18n.T(lang, "app.revert.skipDir", display))
				continue
			}
			if !info.Mode().IsRegular() {
				skipped = append(skipped, i18n.T(lang, "app.revert.skipNonRegular", display))
				continue
			}
			ops = append(ops, revertFileOp{Kind: revertKindRestore, Resolved: resolved, Data: data, Perm: perm, Display: display})
			continue
		}
		// Файл создан этим ходом: удаляем только обычный не-symlink файл.
		info, statErr := os.Lstat(resolved.Abs)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return nil, errors.New(i18n.T(lang, "app.revert.statFailed", display, statErr.Error()))
		}
		if info.Mode()&os.ModeSymlink != 0 {
			skipped = append(skipped, i18n.T(lang, "app.revert.skipSymlink", display))
			continue
		}
		if info.IsDir() {
			skipped = append(skipped, i18n.T(lang, "app.revert.skipDir", display))
			continue
		}
		if !info.Mode().IsRegular() {
			skipped = append(skipped, i18n.T(lang, "app.revert.skipNonRegular", display))
			continue
		}
		ops = append(ops, revertFileOp{Kind: revertKindRemove, Resolved: resolved, Display: display})
	}

	restored, removed := 0, 0
	for _, op := range ops {
		switch op.Kind {
		case revertKindRestore:
			if err := os.MkdirAll(filepath.Dir(op.Resolved.Abs), 0o755); err != nil {
				return nil, errors.New(i18n.T(lang, "app.revert.writeFailed", op.Display, err.Error()))
			}
			if err := fsutil.WriteFileAtomic(op.Resolved.Abs, op.Data, op.Perm); err != nil {
				return nil, errors.New(i18n.T(lang, "app.revert.writeFailed", op.Display, err.Error()))
			}
			restored++
		case revertKindRemove:
			if err := os.Remove(op.Resolved.Abs); err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return nil, errors.New(i18n.T(lang, "app.revert.removeFailed", op.Display, err.Error()))
			}
			removed++
		}
	}

	if _, err := r.Storage.SetSessionLeaf(sessionID, meta.BaseLeafID); err != nil {
		return nil, errors.New(i18n.T(lang, "app.revert.leafFailed", err.Error()))
	}
	return &RevertResult{
		CheckpointID:  meta.ID,
		BaseLeafID:    meta.BaseLeafID,
		FilesRestored: restored,
		FilesRemoved:  removed,
		Skipped:       skipped,
		Incomplete:    meta.Incomplete,
	}, nil
}
