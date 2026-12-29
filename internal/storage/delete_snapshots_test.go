package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/snapshots"
)

func TestDeleteSessionRemovesSnapshots(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	ws := t.TempDir()
	root, err := store.CreateSession("root", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child", "worker", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateSession("other", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	rootFile := filepath.Join(ws, "root.txt")
	if err := os.WriteFile(rootFile, []byte("pre"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherFile := filepath.Join(ws, "other.txt")
	if err := os.WriteFile(otherFile, []byte("pre"), 0o644); err != nil {
		t.Fatal(err)
	}
	snaps := snapshots.GetStore(dataDir)
	if !snaps.Capture(root.ID, "0123456789abcdef", "", rootFile, ws, 0o644, []byte("pre"), true) {
		t.Fatal("Capture root snapshot failed")
	}
	if !snaps.Capture(other.ID, "fedcba9876543210", "", otherFile, ws, 0o644, []byte("pre"), true) {
		t.Fatal("Capture other snapshot failed")
	}
	if list, err := snaps.List(root.ID); err != nil || len(list) == 0 {
		t.Fatalf("List(root) before delete = %+v, %v", list, err)
	}
	// Turn-lock root: файл остаётся после release и не должен удаляться DeleteSession.
	release, err := store.AcquireSessionTurnLock(root.ID)
	if err != nil {
		t.Fatalf("AcquireSessionTurnLock: %v", err)
	}
	release()

	ok, err := store.DeleteSession(root.ID)
	if err != nil || !ok {
		t.Fatalf("DeleteSession = %v, %v", ok, err)
	}
	for _, id := range []string{root.ID, child.ID} {
		if _, err := os.Stat(filepath.Join(dataDir, "snapshots", id)); !os.IsNotExist(err) {
			t.Errorf("snapshots dir of %s must be removed: %v", id, err)
		}
		if _, err := os.Stat(store.messagesFile(id)); !os.IsNotExist(err) {
			t.Errorf("messages file of %s must be removed: %v", id, err)
		}
		if _, err := os.Stat(store.sessionFile(id)); !os.IsNotExist(err) {
			t.Errorf("session file of %s must be removed: %v", id, err)
		}
	}
	if list, err := snaps.List(root.ID); err != nil || len(list) != 0 {
		t.Errorf("List(root) after delete = %+v, %v", list, err)
	}
	// Lock-файл не удаляется (инвариант «lock files are never deleted»).
	if _, err := os.Stat(filepath.Join(dataDir, "locks", "turns", root.ID+".lock")); err != nil {
		t.Errorf("turn lock file of %s must stay: %v", root.ID, err)
	}
	// Чужая сессия не задетa.
	if s, err := store.GetSession(other.ID); err != nil || s == nil {
		t.Fatalf("other session must stay: %+v, %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots", other.ID)); err != nil {
		t.Errorf("snapshots dir of other must stay: %v", err)
	}
	if list, err := snaps.List(other.ID); err != nil || len(list) == 0 {
		t.Errorf("List(other) after delete = %+v, %v", list, err)
	}
}

func TestImportDoesNotReuseIDWithSnapshots(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	ws := t.TempDir()
	absFile := filepath.Join(ws, "f.txt")
	if err := os.WriteFile(absFile, []byte("pre"), 0o644); err != nil {
		t.Fatal(err)
	}
	snaps := snapshots.GetStore(dataDir)
	if !snaps.Capture("withsnap", "0123456789abcdef", "", absFile, ws, 0o644, []byte("pre"), true) {
		t.Fatal("Capture failed")
	}

	path := writeImportFile(t,
		exportHeaderLine(t, exportHeader{Type: "session", ID: "withsnap", Title: "snap import"}),
		messageLine(t, llm.Message{Role: "user", Content: "hi"}),
	)
	s, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID == "withsnap" || len(s.ID) != 32 {
		t.Fatalf("imported id = %q, want fresh 32-hex (snapshots dir must count as taken)", s.ID)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "snapshots", "withsnap")); err != nil {
		t.Errorf("foreign snapshots dir must stay untouched: %v", err)
	}
	if list, err := snaps.List(s.ID); err != nil || len(list) != 0 {
		t.Errorf("imported session must not inherit foreign checkpoints: %+v, %v", list, err)
	}

	// Чистый id без снапшотов/локов сохраняется.
	cleanPath := writeImportFile(t,
		exportHeaderLine(t, exportHeader{Type: "session", ID: "cleanid", Title: "clean import"}),
		messageLine(t, llm.Message{Role: "user", Content: "hi"}),
	)
	s2, err := store.ImportSessionFromJSONL(cleanPath)
	if err != nil {
		t.Fatal(err)
	}
	if s2.ID != "cleanid" {
		t.Fatalf("clean import id = %q, want cleanid", s2.ID)
	}
	if list, err := snaps.List("cleanid"); err != nil || len(list) != 0 {
		t.Errorf("List(cleanid) = %+v, %v", list, err)
	}
}

func TestImportTurnLockHeldBlocksIDReuse(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	release, err := store.AcquireSessionTurnLock("busyid")
	if err != nil {
		t.Fatalf("AcquireSessionTurnLock: %v", err)
	}
	path := writeImportFile(t,
		exportHeaderLine(t, exportHeader{Type: "session", ID: "busyid", Title: "busy import"}),
		messageLine(t, llm.Message{Role: "user", Content: "hi"}),
	)
	s, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID == "busyid" || len(s.ID) != 32 {
		t.Fatalf("imported id = %q, want fresh 32-hex while turn lock is held", s.ID)
	}
	release()
	// Устаревший неудерживаемый lock-файл не мешает переиспользованию id.
	s2, err := store.ImportSessionFromJSONL(path)
	if err != nil {
		t.Fatal(err)
	}
	if s2.ID != "busyid" {
		t.Fatalf("imported id after release = %q, want busyid (stale lock file must not block)", s2.ID)
	}
	// Для свободного id lock-файл при проверке не создаётся.
	freshPath := writeImportFile(t,
		exportHeaderLine(t, exportHeader{Type: "session", ID: "freshid", Title: "fresh import"}),
		messageLine(t, llm.Message{Role: "user", Content: "hi"}),
	)
	s3, err := store.ImportSessionFromJSONL(freshPath)
	if err != nil {
		t.Fatal(err)
	}
	if s3.ID != "freshid" {
		t.Fatalf("fresh import id = %q, want freshid", s3.ID)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "locks", "turns", "freshid.lock")); !os.IsNotExist(err) {
		t.Errorf("lock file for freshid must not be created: %v", err)
	}
}

func TestDeleteSessionSnapshotErrorAggregated(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	store := New(dataDir)
	ws := t.TempDir()
	root, err := store.CreateSession("root", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	child, err := store.CreateSession("child", "worker", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	absFile := filepath.Join(ws, "a.txt")
	if err := os.WriteFile(absFile, []byte("pre"), 0o644); err != nil {
		t.Fatal(err)
	}
	snaps := snapshots.GetStore(dataDir)
	if !snaps.Capture(root.ID, "0123456789abcdef", "", absFile, ws, 0o644, []byte("pre"), true) {
		t.Fatal("Capture root snapshot failed")
	}
	if !snaps.Capture(child.ID, "fedcba9876543210", "", absFile, ws, 0o644, []byte("pre"), true) {
		t.Fatal("Capture child snapshot failed")
	}

	sentinel := errors.New("snap boom")
	orig := removeSessionSnapshots
	t.Cleanup(func() { removeSessionSnapshots = orig })
	removeSessionSnapshots = func(dataDir, sessionID string) error {
		if sessionID == root.ID {
			return sentinel
		}
		return snapshots.GetStore(dataDir).RemoveSession(sessionID)
	}

	ok, err := store.DeleteSession(root.ID)
	if !ok {
		t.Fatal("DeleteSession must return ok=true for an existing session")
	}
	if err == nil {
		t.Fatal("DeleteSession must aggregate snapshot removal errors")
	}
	if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "snap boom") {
		t.Errorf("error = %v, want wrapped snap boom cause", err)
	}
	localized := i18n.T(i18n.Lang(), "storage.session.snapshotsRemove", root.ID)
	if !strings.Contains(err.Error(), localized) {
		t.Errorf("error = %v, want localized message %q", err, localized)
	}
	// Удаление сессий каскада не прервано: файлы root и child удалены.
	for _, id := range []string{root.ID, child.ID} {
		if _, statErr := os.Stat(store.sessionFile(id)); !os.IsNotExist(statErr) {
			t.Errorf("session file of %s must be removed: %v", id, statErr)
		}
		if _, statErr := os.Stat(store.messagesFile(id)); !os.IsNotExist(statErr) {
			t.Errorf("messages file of %s must be removed: %v", id, statErr)
		}
	}
	// Для child настоящий removeSessionSnapshots отработал, несмотря на ошибку root.
	if _, statErr := os.Stat(filepath.Join(dataDir, "snapshots", child.ID)); !os.IsNotExist(statErr) {
		t.Errorf("snapshots dir of child must be removed: %v", statErr)
	}
}
