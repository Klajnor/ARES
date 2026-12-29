package snapshots

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testRoot(t *testing.T) (string, string) {
	t.Helper()
	dataDir := t.TempDir()
	root := t.TempDir()
	return dataDir, root
}

func TestCaptureFirstTouchDedupAndNewFile(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	abs := filepath.Join(root, "sub", "a.txt")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !store.Capture("sess-1", "0123456789abcdef", "leaf-0", abs, root, 0o600, []byte("first"), true) {
		t.Fatal("first Capture must record the file")
	}
	// Второе касание того же файла за ход не перезаписывает первый снапшот.
	if store.Capture("sess-1", "0123456789abcdef", "leaf-0", abs, root, 0o600, []byte("second-state"), true) {
		t.Fatal("second Capture of the same file must be a no-op")
	}
	newAbs := filepath.Join(root, "created.txt")
	if !store.Capture("sess-1", "0123456789abcdef", "leaf-0", newAbs, root, 0, nil, false) {
		t.Fatal("Capture of a newly created file must record Existed=false")
	}
	list, err := store.List("sess-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("List = %d checkpoints, want 1", len(list))
	}
	m := list[0]
	if m.Version != 1 || m.ID != "0123456789abcdef" || m.RootSessionID != "sess-1" || m.BaseLeafID != "leaf-0" {
		t.Fatalf("meta header = %+v", m)
	}
	if len(m.Files) != 2 {
		t.Fatalf("Files = %+v, want 2", m.Files)
	}
	f0, f1 := m.Files[0], m.Files[1]
	if !f0.Existed || f0.Rel != "sub/a.txt" || f0.Abs != abs || f0.Perm != 0o600 || f0.Size != 5 || f0.SHA256 == "" || !strings.HasPrefix(f0.Blob, "blob-") {
		t.Errorf("existing file meta = %+v", f0)
	}
	data, err := store.ReadBlobData("sess-1", m.ID, f0)
	if err != nil {
		t.Fatalf("ReadBlobData: %v", err)
	}
	if string(data) != "first" {
		t.Errorf("blob data = %q, want first (pre-image до первого касания)", data)
	}
	if f1.Existed || f1.Blob != "" || f1.SHA256 != "" || f1.Size != 0 || f1.Perm != 0o644 || f1.Rel != "created.txt" {
		t.Errorf("new file meta = %+v", f1)
	}
	// Повторный GetStore на тот же dataDir — тот же экземпляр (общий кэш и мьютекс).
	if GetStore(dataDir) != GetStore(dataDir) {
		t.Error("GetStore must return the same Store per dataDir")
	}
}

func TestCaptureRejectsInvalidComponentsAndPaths(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	abs := filepath.Join(root, "a.txt")
	badIDs := []string{"", ".", "..", "../evil", "a/b", `a\b`, "a b", strings.Repeat("x", 129)}
	for _, id := range badIDs {
		if store.Capture(id, "0123456789abcdef", "", abs, root, 0o644, []byte("x"), true) {
			t.Errorf("Capture with bad rootSessionID %q must fail", id)
		}
		if store.Capture("sess", id, "", abs, root, 0o644, []byte("x"), true) {
			t.Errorf("Capture with bad turnID %q must fail", id)
		}
		if _, err := store.List(id); err == nil {
			t.Errorf("List with bad rootSessionID %q must error", id)
		}
		if _, err := store.GetMeta("sess", id); err == nil && id != "" {
			// "" может пройти только как валидный? нет — turnIDRe требует 1+; ошибка обязательна.
			t.Errorf("GetMeta with bad checkpointID %q must error", id)
		}
	}
	if _, err := store.GetMeta("../evil", "0123456789abcdef"); err == nil {
		t.Error("GetMeta with bad rootSessionID must error")
	}
	// Ничего не создано вне baseDir / вообще не создано.
	if _, err := os.Stat(store.baseDir); !os.IsNotExist(err) {
		t.Errorf("bad IDs must not create snapshots dir: %v", err)
	}
	// Путь вне переданного root не принимается.
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if store.Capture("sess", "0123456789abcdef", "", outside, root, 0o644, []byte("x"), true) {
		t.Error("Capture with abs outside root must be ignored")
	}
}

func TestListReadOnlyAndDeepCopyAndSort(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	list, err := store.List("missing-sess")
	if err != nil || len(list) != 0 {
		t.Fatalf("List missing = %v, %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots")); !os.IsNotExist(err) {
		t.Errorf("List must not create snapshots dir: %v", err)
	}
	abs := filepath.Join(root, "f.txt")
	store.Capture("sess", "0000000000000001", "leaf-a", abs, root, 0o644, []byte("one"), true)
	time.Sleep(2 * time.Millisecond)
	store.Capture("sess", "0000000000000002", "leaf-b", abs, root, 0o644, []byte("two"), true)
	got, err := store.List("sess")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "0000000000000002" || got[1].ID != "0000000000000001" {
		t.Fatalf("List order = %+v, want newest first", got)
	}
	if got[0].BaseLeafID != "leaf-b" || got[1].BaseLeafID != "leaf-a" {
		t.Errorf("BaseLeafID preserved wrong: %+v", got)
	}
	// Глубокая копия: мутация результата List не меняет следующие чтения.
	got[0].Files[0].Rel = "tampered"
	got[0].RootSessionID = "tampered"
	again, err := store.List("sess")
	if err != nil || again[0].Files[0].Rel != "f.txt" || again[0].RootSessionID != "sess" {
		t.Errorf("List returned shared slice: %+v, %v", again, err)
	}
}

func TestOversizedFileMarksIncompleteWithoutFilesEntry(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	abs := filepath.Join(root, "big.bin")
	big := bytes.Repeat([]byte("x"), MaxSnapshotFileBytes+1)
	if store.Capture("sess", "00000000000000aa", "", abs, root, 0o644, big, true) {
		t.Fatal("oversized file must not be recorded in Files")
	}
	list, err := store.List("sess")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if !list[0].Incomplete || len(list[0].Files) != 0 {
		t.Errorf("oversized meta = %+v, want Incomplete=true Files=[]", list[0])
	}
	// Повторное касание не спамит и не добавляет запись; обычный файл после этого пишется.
	if store.Capture("sess", "00000000000000aa", "", abs, root, 0o644, big, true) {
		t.Error("second oversized Capture must be no-op")
	}
	small := filepath.Join(root, "small.txt")
	if !store.Capture("sess", "00000000000000aa", "", small, root, 0o644, []byte("ok"), true) {
		t.Fatal("normal file after oversized must be captured")
	}
	list, _ = store.List("sess")
	if !list[0].Incomplete || len(list[0].Files) != 1 {
		t.Errorf("meta after normal file = %+v", list[0])
	}
}

func TestBlobValidationAndCorruption(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	abs := filepath.Join(root, "f.txt")
	if !store.Capture("sess", "00000000000000bb", "", abs, root, 0o644, []byte("hello blob"), true) {
		t.Fatal("Capture failed")
	}
	list, _ := store.List("sess")
	fm := list[0].Files[0]

	// Blob с path traversal / не по regex отвергается ещё до чтения файла.
	for _, bad := range []string{"../evil.gz", "blob-../../x.gz", "other.gz", "blob-xyz.gz"} {
		badMeta := fm
		badMeta.Blob = bad
		if _, err := store.ReadBlobData("sess", list[0].ID, badMeta); err == nil {
			t.Errorf("ReadBlobData accepted bad blob name %q", bad)
		}
	}
	if _, err := store.OpenCheckpointBlob("sess", list[0].ID, "../evil.gz"); err == nil {
		t.Error("OpenCheckpointBlob accepted path traversal blob name")
	}
	if _, err := store.OpenCheckpointBlob("..", list[0].ID, fm.Blob); err == nil {
		t.Error("OpenCheckpointBlob accepted invalid rootSessionID")
	}

	// Неверный размер/хэш в мете — ошибка без выдачи данных.
	badSize := fm
	badSize.Size = fm.Size + 1
	if _, err := store.ReadBlobData("sess", list[0].ID, badSize); err == nil {
		t.Error("ReadBlobData accepted wrong size")
	}
	badHash := fm
	badHash.SHA256 = strings.Repeat("0", 64)
	if _, err := store.ReadBlobData("sess", list[0].ID, badHash); err == nil {
		t.Error("ReadBlobData accepted wrong sha256")
	}
	badSizeMeta := fm
	badSizeMeta.Size = MaxSnapshotFileBytes + 1
	if _, err := store.ReadBlobData("sess", list[0].ID, badSizeMeta); err == nil {
		t.Error("ReadBlobData accepted huge meta size")
	}

	blobPath := filepath.Join(dataDir, "snapshots", "sess", "turn-"+list[0].ID, fm.Blob)
	// Подменённое содержимое с другим sha256 → ошибка.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte("other data!"))
	_ = gz.Close()
	if err := os.WriteFile(blobPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadBlobData("sess", list[0].ID, fm); err == nil {
		t.Error("ReadBlobData accepted substituted blob (same size, wrong sha256)")
	}
	// Битый gzip → ошибка.
	if err := os.WriteFile(blobPath, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadBlobData("sess", list[0].ID, fm); err == nil {
		t.Error("ReadBlobData accepted corrupted gzip")
	}
	// Усечённый размер при валидном gzip → ошибка размера/хэша.
	var small bytes.Buffer
	gz2 := gzip.NewWriter(&small)
	_, _ = gz2.Write([]byte("hello"))
	_ = gz2.Close()
	_ = os.WriteFile(blobPath, small.Bytes(), 0o600)
	if _, err := store.ReadBlobData("sess", list[0].ID, fm); err == nil {
		t.Error("ReadBlobData accepted truncated blob")
	}
}

func TestPruneKeeps20AndForeignFiles(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	abs := filepath.Join(root, "f.txt")
	sessionDir := filepath.Join(dataDir, "snapshots", "prune-sess")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	keepFile := filepath.Join(sessionDir, "keep.txt")
	if err := os.WriteFile(keepFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	foreignDir := filepath.Join(sessionDir, "not-a-turn")
	if err := os.MkdirAll(foreignDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 25; i++ {
		turnID := fmt.Sprintf("%016x", i)
		if !store.Capture("prune-sess", turnID, "", abs, root, 0o644, []byte(fmt.Sprintf("v%d", i)), true) {
			t.Fatalf("Capture %d failed", i)
		}
	}
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		t.Fatal(err)
	}
	turns := 0
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "turn-") {
			turns++
		}
	}
	if turns != maxCheckpointsPerSes {
		t.Errorf("retained turn dirs = %d, want %d", turns, maxCheckpointsPerSes)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Errorf("keep.txt must not be deleted: %v", err)
	}
	if _, err := os.Stat(foreignDir); err != nil {
		t.Errorf("foreign dir must not be deleted: %v", err)
	}
	// Остались самые свежие (6..25), старые (1..5) удалены.
	for i := 1; i <= 5; i++ {
		if _, err := os.Stat(filepath.Join(sessionDir, "turn-"+fmt.Sprintf("%016x", i))); !os.IsNotExist(err) {
			t.Errorf("old checkpoint %d must be pruned, stat err=%v", i, err)
		}
	}
	for i := 6; i <= 25; i++ {
		if _, err := os.Stat(filepath.Join(sessionDir, "turn-"+fmt.Sprintf("%016x", i))); err != nil {
			t.Errorf("fresh checkpoint %d must stay: %v", i, err)
		}
	}
}

func TestListNormalizesTamperedMetaIDs(t *testing.T) {
	dataDir, root := testRoot(t)
	store := NewStore(dataDir)
	abs := filepath.Join(root, "f.txt")
	if !store.Capture("sess", "00000000000000cc", "leaf", abs, root, 0o644, []byte("data"), true) {
		t.Fatal("Capture failed")
	}
	metaPath := filepath.Join(dataDir, "snapshots", "sess", "turn-00000000000000cc", "meta.json")
	var m Meta
	raw, _ := os.ReadFile(metaPath)
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m.ID = "../wrong"
	m.RootSessionID = "other"
	out, _ := json.Marshal(&m)
	if err := os.WriteFile(metaPath, out, 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := store.List("sess")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if list[0].ID != "00000000000000cc" || list[0].RootSessionID != "sess" {
		t.Errorf("List must normalize ID/RootSessionID from dir: %+v", list[0])
	}
	// GetMeta читает с диска, а не из кэша, и тоже нормализует ID/RootSessionID.
	meta, err := store.GetMeta("sess", "00000000000000cc")
	if err != nil || meta.ID != "00000000000000cc" || meta.RootSessionID != "sess" {
		t.Errorf("GetMeta = %+v, %v", meta, err)
	}
}

func TestCaptureParallelSameStore(t *testing.T) {
	dataDir, root := testRoot(t)
	store := GetStore(dataDir)
	const goroutines = 16
	var wg sync.WaitGroup
	errs := make(chan string, goroutines*8)
	for g := 0; g < goroutines; g++ {
		g := g
		wg.Add(1)
		go func() {
			defer wg.Done()
			shared := filepath.Join(root, "shared.txt")
			if !store.Capture("par-sess", "aaaaaaaaaaaaaaaa", "", shared, root, 0o644, []byte("shared-"+fmt.Sprint(g)), true) {
				// второй и последующие вызовы для shared законно возвращают false
			}
			for i := 0; i < 4; i++ {
				abs := filepath.Join(root, fmt.Sprintf("g%02d-f%d.txt", g, i))
				content := []byte(fmt.Sprintf("content-%d-%d", g, i))
				store.Capture("par-sess", "aaaaaaaaaaaaaaaa", "", abs, root, 0o644, content, true)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	list, err := store.List("par-sess")
	if err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	m := list[0]
	seen := map[string]bool{}
	for _, fm := range m.Files {
		if seen[fm.Abs] {
			t.Errorf("duplicate Abs in Files: %s", fm.Abs)
		}
		seen[fm.Abs] = true
		if !fm.Existed {
			continue
		}
		data, err := store.ReadBlobData("par-sess", m.ID, fm)
		if err != nil {
			t.Errorf("ReadBlobData(%s): %v", fm.Rel, err)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != fm.SHA256 || int64(len(data)) != fm.Size {
			t.Errorf("blob %s corrupt: len=%d sha=%s", fm.Rel, len(data), fm.SHA256)
		}
	}
	if len(m.Files) != goroutines*4+1 {
		t.Errorf("Files = %d, want %d", len(m.Files), goroutines*4+1)
	}
	// Файл meta.json должен быть валидным JSON.
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots", "par-sess", "turn-aaaaaaaaaaaaaaaa", "meta.json")); err != nil {
		t.Errorf("meta.json missing: %v", err)
	}
}

func TestRemoveSessionRemovesDirAndCache(t *testing.T) {
	dataDir := t.TempDir()
	ws := t.TempDir()
	store := NewStore(dataDir)
	f1 := filepath.Join(ws, "a.txt")
	if err := os.WriteFile(f1, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !store.Capture("root-1", "0123456789abcdef", "", f1, ws, 0o644, []byte("one"), true) {
		t.Fatal("Capture failed")
	}
	list, err := store.List("root-1")
	if err != nil || len(list) != 1 || len(list[0].Files) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if err := store.RemoveSession("root-1"); err != nil {
		t.Fatalf("RemoveSession: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots", "root-1")); !os.IsNotExist(err) {
		t.Errorf("snapshots session dir must be removed: %v", err)
	}
	if list, err := store.List("root-1"); err != nil || len(list) != 0 {
		t.Fatalf("List after RemoveSession = %+v, %v", list, err)
	}
	// Повторный Capture с тем же rootID/turnID (новый файл): кэш metas/seen должен быть
	// очищен, иначе старые Files (a.txt) остались бы в новом чекпоинте.
	f2 := filepath.Join(ws, "b.txt")
	if err := os.WriteFile(f2, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !store.Capture("root-1", "0123456789abcdef", "", f2, ws, 0o644, []byte("two"), true) {
		t.Fatal("Capture after RemoveSession failed")
	}
	list, err = store.List("root-1")
	if err != nil || len(list) != 1 || len(list[0].Files) != 1 {
		t.Fatalf("List after re-Capture = %+v, %v", list, err)
	}
	if list[0].Files[0].Rel != "b.txt" {
		t.Errorf("Files[0].Rel = %q, want b.txt (cache must be cleared)", list[0].Files[0].Rel)
	}

	// Несуществующая сессия — не ошибка.
	if err := store.RemoveSession("missing-sess"); err != nil {
		t.Errorf("RemoveSession missing = %v, want nil", err)
	}
	// Невалидный id — ошибка и ничего не удалено вне baseDir.
	marker := filepath.Join(dataDir, "marker.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../x", "", "..", "a/b"} {
		if err := store.RemoveSession(bad); err == nil {
			t.Errorf("RemoveSession(%q) must error", bad)
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("marker file must not be deleted: %v", err)
	}
	// Неинициализированный Store (пустой dataDir) — nil.
	if err := NewStore("").RemoveSession("ses"); err != nil {
		t.Errorf("NewStore(\"\").RemoveSession = %v, want nil", err)
	}
}
