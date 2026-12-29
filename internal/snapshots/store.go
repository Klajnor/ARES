// Package snapshots — дисковый движок снапшотов файлов первого касания за ход
// агента (gzip-блобы blob-<sha256>.gz + meta.json в
// <dataDir>/snapshots/<rootSessionID>/turn-<turnID>/).
//
// Пакет не импортирует builtin и app: пути/корни проверяет вызывающий (инструменты
// до записи, Runtime.RevertSessionCheckpoint — по актуальным доверенным корням
// сессии). Компоненты пути (rootSessionID/turnID) и имя блоба из meta.json всегда
// валидируются строгими regex до filepath.Join.
package snapshots

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"ares/internal/fsutil"
)

const (
	// MaxSnapshotFileBytes — предел размера файла (pre-image) для снапшота: 8 MiB.
	// Файлы больше лимита не попадают в Files, а чекпоинт помечается Incomplete.
	MaxSnapshotFileBytes = 8 << 20
	maxMetaBytes         = 4 << 20
	maxCheckpointsPerSes = 20
	metaVersion          = 1
)

var (
	// rootSessionID: тот же алфавит, что storage.validID (^[A-Za-z0-9_-]{1,128}$),
	// чтобы любые реальные ID сессий Store проходили валидацию.
	rootIDRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	turnIDRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
	blobNameRe  = regexp.MustCompile(`^blob-[0-9a-f]{64}\.gz$`)
	turnDirRe   = regexp.MustCompile(`^turn-([0-9a-f]{16})$`)
	sha256HexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// FileMeta — снапшот первого касания одного файла за ход (до любой записи этого хода).
type FileMeta struct {
	Root    string `json:"root"`    // проверенный вызывающим разрешённый корень (справочно — при откате перепроверяется)
	Rel     string `json:"rel"`     // путь относительно Root в формате slash
	Abs     string `json:"abs"`     // очищенный абсолютный путь файла
	Existed bool   `json:"existed"` // существовал ли файл до первого касания в этом ходе
	Perm    uint32 `json:"perm"`    // исходные права (mode.Perm())
	Size    int64  `json:"size"`    // исходный размер (0 если !Existed)
	SHA256  string `json:"sha256"`  // sha256 hex исходного содержимого ("" если !Existed)
	Blob    string `json:"blob"`    // имя gzip-блоба в каталоге чекпоинта ("" если !Existed)
}

// Meta — метаданные чекпоинта (один корневой ход сессии).
type Meta struct {
	Version       int        `json:"version"` // = 1
	ID            string     `json:"id"`      // = turnID
	RootSessionID string     `json:"root_session_id"`
	BaseLeafID    string     `json:"base_leaf_id"` // LeafID корневой сессии ДО user-сообщения хода (может быть "")
	CreatedAt     string     `json:"created_at"`   // UTC RFC3339Nano
	UpdatedAt     string     `json:"updated_at"`
	Incomplete    bool       `json:"incomplete"` // есть крупные/неснятые файлы — UI предупреждает
	Files         []FileMeta `json:"files"`
}

// Store — потокобезопасный кэш чекпоинтов одного dataDir. Один экземпляр на
// процесс через GetStore(dataDir); общий mu сериализует чтение/запись meta.json.
type Store struct {
	baseDir string
	dataDir string
	mu      sync.Mutex
	metas   map[string]*Meta
	seen    map[string]map[string]bool
}

var stores sync.Map // key: очищенный dataDir (lower на Windows) → *Store

func cleanDataDir(dataDir string) string {
	d := strings.TrimSpace(dataDir)
	if d == "" {
		return ""
	}
	d = filepath.Clean(d)
	if d == "." {
		return ""
	}
	return d
}

func dataDirKey(d string) string {
	d = filepath.Clean(d)
	if runtime.GOOS == "windows" {
		d = strings.ToLower(d)
	}
	return d
}

// NewStore создаёт отдельный Store для dataDir (без общего кэша).
func NewStore(dataDir string) *Store {
	d := cleanDataDir(dataDir)
	s := &Store{
		dataDir: d,
		metas:   map[string]*Meta{},
		seen:    map[string]map[string]bool{},
	}
	if d != "" {
		s.baseDir = filepath.Join(d, "snapshots")
	}
	return s
}

// GetStore возвращает общий на процесс Store для dataDir (кэш metas/seen и
// единый мьютекс — параллельные инструменты не гоняются на meta.json).
func GetStore(dataDir string) *Store {
	d := cleanDataDir(dataDir)
	if d == "" {
		return NewStore("")
	}
	key := dataDirKey(d)
	if v, ok := stores.Load(key); ok {
		return v.(*Store)
	}
	s := NewStore(d)
	actual, _ := stores.LoadOrStore(key, s)
	return actual.(*Store)
}

// absKey — ключ дедупликации первого касания по абсолютному пути (lower на Windows).
func absKey(abs string) string {
	k := filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		k = strings.ToLower(k)
	}
	return k
}

func cloneMeta(m *Meta) *Meta {
	if m == nil {
		return nil
	}
	c := *m
	c.Files = append([]FileMeta(nil), m.Files...)
	return &c
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func readMetaFile(path string) (*Meta, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxMetaBytes {
		return nil, fmt.Errorf("snapshots: meta.json слишком большой (%d байт)", info.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Version != metaVersion {
		return nil, fmt.Errorf("snapshots: неподдерживаемая версия meta.json: %d", m.Version)
	}
	return &m, nil
}

func writeMetaAtomic(dir string, m *Meta) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(dir, "meta.json"), append(data, '\n'), 0o600)
}

func checkpointDir(baseDir, rootSessionID, turnID string) string {
	return filepath.Join(baseDir, rootSessionID, "turn-"+turnID)
}

// loadMetaLocked возвращает кэш меты чекпоинта или читает/создаёт её с диска.
// created=true — каталог/мета создаются впервые (нужен pruning после записи).
func (s *Store) loadMetaLocked(dir, rootSessionID, turnID, baseLeafID, now string) (*Meta, map[string]bool, bool, error) {
	if m, ok := s.metas[dir]; ok {
		seen := s.seen[dir]
		if seen == nil {
			seen = map[string]bool{}
			for _, f := range m.Files {
				seen[absKey(f.Abs)] = true
			}
			s.seen[dir] = seen
		}
		return cloneMeta(m), seen, false, nil
	}
	disk, err := readMetaFile(filepath.Join(dir, "meta.json"))
	if err == nil {
		m := cloneMeta(disk)
		m.ID = turnID
		m.RootSessionID = rootSessionID
		seen := map[string]bool{}
		for _, f := range m.Files {
			seen[absKey(f.Abs)] = true
		}
		s.metas[dir] = m
		s.seen[dir] = seen
		return cloneMeta(m), seen, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, err
	}
	m := &Meta{
		Version:       metaVersion,
		ID:            turnID,
		RootSessionID: rootSessionID,
		BaseLeafID:    baseLeafID,
		CreatedAt:     now,
		UpdatedAt:     now,
		Files:         []FileMeta{},
	}
	return m, map[string]bool{}, true, nil
}

func validRootID(id string) bool { return rootIDRe.MatchString(id) }
func validTurnID(id string) bool { return turnIDRe.MatchString(id) }

// Capture сохраняет первое касание файла в чекпоинт хода. Вызывается ТОЛЬКО
// после проверки guards инструментом; preBytes — уже прочитанный pre-image
// (повторно диск не читается). Возвращает true, если FileMeta записан в этом
// вызове. Невалидные компоненты/пути/пустой dataDir — false без записи.
func (s *Store) Capture(rootSessionID, turnID, baseLeafID, absPath, root string, perm os.FileMode, preBytes []byte, existed bool) (recorded bool) {
	if s == nil || s.dataDir == "" || s.baseDir == "" {
		return false
	}
	if !validRootID(rootSessionID) || !validTurnID(turnID) {
		return false
	}
	rootAbs, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil || strings.TrimSpace(root) == "" {
		return false
	}
	rootAbs = filepath.Clean(rootAbs)
	if !filepath.IsAbs(absPath) {
		return false
	}
	abs := filepath.Clean(absPath)
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	keyAbs := absKey(abs)
	now := nowUTC()
	dir := checkpointDir(s.baseDir, rootSessionID, turnID)

	s.mu.Lock()
	defer s.mu.Unlock()

	meta, seen, created, err := s.loadMetaLocked(dir, rootSessionID, turnID, baseLeafID, now)
	if err != nil {
		return false
	}
	if seen[keyAbs] {
		return false
	}

	// Слишком большой существующий файл: не пишем FileMeta (откат его не тронет),
	// помечаем чекпоинт Incomplete и запоминаем путь, чтобы не спамить.
	if existed && len(preBytes) > MaxSnapshotFileBytes {
		next := cloneMeta(meta)
		next.UpdatedAt = now
		next.Incomplete = true
		if err := writeMetaAtomic(dir, next); err == nil {
			s.metas[dir] = next
			seen[keyAbs] = true
			s.seen[dir] = seen
			if created {
				s.pruneLocked(rootSessionID, dir)
			}
		} else {
			// Не смогли записать мету: кэш не меняем; путь всё равно помечаем в
			// памяти, чтобы не повторять бесполезную попытку на каждой записи.
			seen[keyAbs] = true
			s.seen[dir] = seen
		}
		return false
	}

	p := perm.Perm()
	if p == 0 {
		p = 0o644
	}
	fm := FileMeta{
		Root:    rootAbs,
		Rel:     relSlash,
		Abs:     abs,
		Existed: existed,
		Perm:    uint32(p),
	}
	var blobName string
	var gzBytes []byte
	if existed {
		sum := sha256.Sum256(preBytes)
		hexSum := hex.EncodeToString(sum[:])
		blobName = "blob-" + hexSum + ".gz"
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if _, err := gz.Write(preBytes); err != nil {
			return s.markIncompleteLocked(dir, rootSessionID, now, created, seen, keyAbs, meta)
		}
		if err := gz.Close(); err != nil {
			return s.markIncompleteLocked(dir, rootSessionID, now, created, seen, keyAbs, meta)
		}
		gzBytes = buf.Bytes()
		fm.Size = int64(len(preBytes))
		fm.SHA256 = hexSum
		fm.Blob = blobName
	}

	next := cloneMeta(meta)
	next.UpdatedAt = now
	if existed {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return s.markIncompleteLocked(dir, rootSessionID, now, created, seen, keyAbs, meta)
		}
		if err := fsutil.WriteFileAtomic(filepath.Join(dir, blobName), gzBytes, 0o600); err != nil {
			return s.markIncompleteLocked(dir, rootSessionID, now, created, seen, keyAbs, meta)
		}
	}
	next.Files = append(next.Files, fm)
	if err := writeMetaAtomic(dir, next); err != nil {
		// Порядок «nextMeta → blob → meta.json → cache»: при ошибке meta.json
		// кэш и seen не меняются — следующее касание повторит согласованную запись.
		return false
	}
	s.metas[dir] = next
	seen[keyAbs] = true
	s.seen[dir] = seen
	if created {
		s.pruneLocked(rootSessionID, dir)
	}
	return true
}

// markIncompleteLocked пытается сохранить Incomplete=true best-effort (без FileMeta).
// Вызывается под s.mu.
func (s *Store) markIncompleteLocked(dir, rootSessionID, now string, created bool, seen map[string]bool, keyAbs string, meta *Meta) bool {
	next := cloneMeta(meta)
	next.UpdatedAt = now
	next.Incomplete = true
	if err := writeMetaAtomic(dir, next); err != nil {
		// Кэш/seen не меняем (кроме памяти seen, чтобы не долбить один и тот же файл).
		seen[keyAbs] = true
		s.seen[dir] = seen
		return false
	}
	s.metas[dir] = next
	seen[keyAbs] = true
	s.seen[dir] = seen
	if created {
		s.pruneLocked(rootSessionID, dir)
	}
	return false
}

// MarkIncomplete помечает чекпоинт неполным (например, не удалось прочитать
// pre-image файла >8 MiB в инструменте). Возвращает true при успешной записи меты.
func (s *Store) MarkIncomplete(rootSessionID, turnID, baseLeafID string) bool {
	if s == nil || s.dataDir == "" || !validRootID(rootSessionID) || !validTurnID(turnID) {
		return false
	}
	now := nowUTC()
	dir := checkpointDir(s.baseDir, rootSessionID, turnID)
	s.mu.Lock()
	defer s.mu.Unlock()
	meta, _, created, err := s.loadMetaLocked(dir, rootSessionID, turnID, baseLeafID, now)
	if err != nil {
		return false
	}
	if meta.Incomplete {
		return true
	}
	next := cloneMeta(meta)
	next.UpdatedAt = now
	next.Incomplete = true
	if err := writeMetaAtomic(dir, next); err != nil {
		return false
	}
	s.metas[dir] = next
	if created {
		s.pruneLocked(rootSessionID, dir)
	}
	return true
}

// pruneLocked оставляет не более maxCheckpointsPerSes свежих чекпоинтов
// rootSessionID, никогда не удаляя keepCurrentDir и ничего вне <baseDir>/<rootSessionID>/turn-<16hex>.
func (s *Store) pruneLocked(rootSessionID, keepCurrentDir string) {
	sessionDir := filepath.Clean(filepath.Join(s.baseDir, rootSessionID))
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		return
	}
	type cpInfo struct {
		dir  string
		name string
		ts   time.Time
	}
	cps := make([]cpInfo, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !turnDirRe.MatchString(entry.Name()) {
			continue
		}
		full := filepath.Clean(filepath.Join(sessionDir, entry.Name()))
		if filepath.Dir(full) != sessionDir {
			continue
		}
		ts := time.Time{}
		if m, err := readMetaFile(filepath.Join(full, "meta.json")); err == nil {
			if pt, err := time.Parse(time.RFC3339Nano, m.CreatedAt); err == nil {
				ts = pt
			}
		}
		if ts.IsZero() {
			if info, err := entry.Info(); err == nil {
				ts = info.ModTime()
			}
		}
		cps = append(cps, cpInfo{dir: full, name: entry.Name(), ts: ts})
	}
	if len(cps) <= maxCheckpointsPerSes {
		return
	}
	sort.Slice(cps, func(i, j int) bool {
		if !cps[i].ts.Equal(cps[j].ts) {
			return cps[i].ts.After(cps[j].ts)
		}
		return cps[i].name > cps[j].name
	})
	keepDir := filepath.Clean(keepCurrentDir)
	keep := map[string]bool{keepDir: true}
	kept := 1 // текущий чекпоинт уже занимает место
	for _, cp := range cps {
		if cp.dir == keepDir {
			continue
		}
		if kept >= maxCheckpointsPerSes {
			break
		}
		keep[cp.dir] = true
		kept++
	}
	for _, cp := range cps {
		if keep[cp.dir] {
			continue
		}
		if filepath.Dir(cp.dir) != sessionDir || !turnDirRe.MatchString(cp.name) {
			continue
		}
		_ = os.RemoveAll(cp.dir)
	}
}

// List читает все чекпоинты rootSessionID с диска (не из кэша), новые первыми.
// Отсутствие каталога — пустой слайс без ошибки и без создания каталогов.
func (s *Store) List(rootSessionID string) ([]Meta, error) {
	if !validRootID(rootSessionID) {
		return nil, errors.New("snapshots: invalid root session id")
	}
	if s == nil || s.dataDir == "" {
		return nil, errors.New("snapshots: data dir is not configured")
	}
	sessionDir := filepath.Join(s.baseDir, rootSessionID)
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Meta{}, nil
		}
		return nil, err
	}
	type listed struct {
		meta Meta
		ts   time.Time
	}
	items := make([]listed, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		m := turnDirRe.FindStringSubmatch(entry.Name())
		if m == nil {
			continue
		}
		turnID := m[1]
		dir := filepath.Join(sessionDir, entry.Name())
		disk, err := readMetaFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			continue
		}
		disk.ID = turnID
		disk.RootSessionID = rootSessionID
		disk.Files = append([]FileMeta(nil), disk.Files...)
		ts := time.Time{}
		if pt, err := time.Parse(time.RFC3339Nano, disk.CreatedAt); err == nil {
			ts = pt
		}
		items = append(items, listed{meta: *disk, ts: ts})
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].ts.Equal(items[j].ts) {
			return items[i].ts.After(items[j].ts)
		}
		return items[i].meta.ID > items[j].meta.ID
	})
	out := make([]Meta, 0, len(items))
	for _, it := range items {
		out = append(out, it.meta)
	}
	return out, nil
}

// RemoveSession удаляет каталог снапшотов сессии <baseDir>/<rootSessionID> и
// очищает кэш-записи (metas/seen) этого каталога и вложенных; чужие каталоги не
// трогает. Отсутствие каталога — не ошибка; пустой dataDir/неинициализированный
// Store — nil; невалидный rootSessionID — ошибка (как у List).
func (s *Store) RemoveSession(rootSessionID string) error {
	if s == nil || s.dataDir == "" || s.baseDir == "" {
		return nil
	}
	if !validRootID(rootSessionID) {
		return errors.New("snapshots: invalid root session id")
	}
	sessionDir := filepath.Clean(filepath.Join(s.baseDir, rootSessionID))
	if filepath.Dir(sessionDir) != filepath.Clean(s.baseDir) {
		return errors.New("snapshots: invalid root session id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := sessionDir + string(filepath.Separator)
	for dir := range s.metas {
		if dir == sessionDir || strings.HasPrefix(dir, prefix) {
			delete(s.metas, dir)
		}
	}
	for dir := range s.seen {
		if dir == sessionDir || strings.HasPrefix(dir, prefix) {
			delete(s.seen, dir)
		}
	}
	if err := os.RemoveAll(sessionDir); err != nil {
		return fmt.Errorf("snapshots: remove session snapshots %s: %w", rootSessionID, err)
	}
	return nil
}

// GetMeta читает meta.json чекпоинта с диска (не из кэша) и нормализует
// ID/RootSessionID по проверенному пути.
func (s *Store) GetMeta(rootSessionID, checkpointID string) (Meta, error) {
	if !validRootID(rootSessionID) || !validTurnID(checkpointID) {
		return Meta{}, errors.New("snapshots: invalid checkpoint id")
	}
	if s == nil || s.dataDir == "" {
		return Meta{}, errors.New("snapshots: data dir is not configured")
	}
	dir := checkpointDir(s.baseDir, rootSessionID, checkpointID)
	m, err := readMetaFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return Meta{}, err
	}
	m.ID = checkpointID
	m.RootSessionID = rootSessionID
	m.Files = append([]FileMeta(nil), m.Files...)
	return *m, nil
}

func (s *Store) checkpointBlobPath(rootSessionID, checkpointID, blobName string) (string, error) {
	if !validRootID(rootSessionID) || !validTurnID(checkpointID) {
		return "", errors.New("snapshots: invalid checkpoint id")
	}
	if !blobNameRe.MatchString(blobName) {
		return "", fmt.Errorf("snapshots: invalid blob name %q", blobName)
	}
	sessionDir := filepath.Clean(filepath.Join(s.baseDir, rootSessionID))
	dir := filepath.Clean(filepath.Join(sessionDir, "turn-"+checkpointID))
	full := filepath.Clean(filepath.Join(dir, blobName))
	if filepath.Dir(full) != dir {
		return "", fmt.Errorf("snapshots: blob path escapes checkpoint: %q", blobName)
	}
	rel, err := filepath.Rel(sessionDir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("snapshots: blob path escapes session dir: %q", blobName)
	}
	return full, nil
}

// OpenCheckpointBlob читает и распаковывает gzip-блоб чекпоинта (не более
// MaxSnapshotFileBytes+1 распакованных байт; контроль размера/хэша — в ReadBlobData).
func (s *Store) OpenCheckpointBlob(rootSessionID, checkpointID, blobName string) ([]byte, error) {
	if s == nil || s.dataDir == "" {
		return nil, errors.New("snapshots: data dir is not configured")
	}
	full, err := s.checkpointBlobPath(rootSessionID, checkpointID, blobName)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(gz, MaxSnapshotFileBytes+1))
	closeErr := gz.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(data) > MaxSnapshotFileBytes {
		return nil, errors.New("snapshots: blob exceeds snapshot limit")
	}
	return data, nil
}

// ReadBlobData читает блоб для FileMeta с проверкой имени блоба (regex),
// размера (f.Size в пределах 0..MaxSnapshotFileBytes и точное совпадение) и
// SHA256 (f.SHA256). Любое расхождение → ошибка без выдачи данных.
func (s *Store) ReadBlobData(rootSessionID, checkpointID string, f FileMeta) ([]byte, error) {
	if s == nil || s.dataDir == "" {
		return nil, errors.New("snapshots: data dir is not configured")
	}
	if f.Size < 0 || f.Size > MaxSnapshotFileBytes {
		return nil, fmt.Errorf("snapshots: invalid blob size %d", f.Size)
	}
	if !blobNameRe.MatchString(f.Blob) {
		return nil, fmt.Errorf("snapshots: invalid blob name %q", f.Blob)
	}
	if !sha256HexRe.MatchString(f.SHA256) {
		return nil, fmt.Errorf("snapshots: invalid sha256 for %s", f.Rel)
	}
	full, err := s.checkpointBlobPath(rootSessionID, checkpointID, f.Blob)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(gz, f.Size+1))
	closeErr := gz.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) != f.Size {
		return nil, fmt.Errorf("snapshots: blob size mismatch for %s: got %d, want %d", f.Rel, len(data), f.Size)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != f.SHA256 {
		return nil, fmt.Errorf("snapshots: blob sha256 mismatch for %s", f.Rel)
	}
	return data, nil
}
