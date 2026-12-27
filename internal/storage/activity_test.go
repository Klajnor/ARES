package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setProcessAlive(t *testing.T, fn func(int) bool) {
	t.Helper()
	orig := processAlive
	processAlive = fn
	t.Cleanup(func() { processAlive = orig })
}

func TestSessionActivitySetGetClear(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, err := store.CreateSession("Чат", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := store.SessionActivity(s.ID); ok {
		t.Fatal("метка не должна существовать до Set")
	}
	if err := store.SetSessionActivity(s.ID, ActivityRunning); err != nil {
		t.Fatal(err)
	}
	kind, pid, ok := store.SessionActivity(s.ID)
	if !ok || kind != ActivityRunning || pid != os.Getpid() {
		t.Fatalf("SessionActivity = %q, %d, %v; want running, %d, true", kind, pid, ok, os.Getpid())
	}
	data, err := os.ReadFile(store.activityFile(s.ID))
	if err != nil {
		t.Fatalf("sidecar не создан: %v", err)
	}
	var raw sessionActivityFile
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("sidecar не JSON: %v (%s)", err, data)
	}
	if raw.PID != os.Getpid() || raw.Kind != ActivityRunning {
		t.Fatalf("sidecar = %+v", raw)
	}
	if _, err := time.Parse(time.RFC3339, raw.UpdatedAt); err != nil {
		t.Fatalf("updated_at не RFC3339: %q", raw.UpdatedAt)
	}
	if err := store.SetSessionActivity(s.ID, ActivityWaiting); err != nil {
		t.Fatal(err)
	}
	if kind, pid, ok := store.SessionActivity(s.ID); !ok || kind != ActivityWaiting || pid != os.Getpid() {
		t.Fatalf("SessionActivity после waiting = %q, %d, %v", kind, pid, ok)
	}
	if err := store.ClearSessionActivity(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := store.SessionActivity(s.ID); ok {
		t.Fatal("метка должна быть удалена")
	}
	if _, err := os.Stat(store.activityFile(s.ID)); !os.IsNotExist(err) {
		t.Fatalf("sidecar остался: %v", err)
	}
	if err := store.ClearSessionActivity(s.ID); err != nil {
		t.Fatalf("повторный Clear без файла: %v", err)
	}
	if err := store.SetSessionActivity(s.ID, "bogus"); err == nil {
		t.Fatal("неизвестный kind должен отклоняться")
	}
	if err := store.SetSessionActivity("../x", ActivityRunning); err == nil {
		t.Fatal("некорректный id должен отклоняться")
	}
}

func TestSessionActivityStaleRemoved(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, _ := store.CreateSession("Чат", "orchestrator", "")
	raw, _ := json.Marshal(sessionActivityFile{
		PID:       os.Getpid(),
		Kind:      ActivityRunning,
		UpdatedAt: time.Now().Add(-2 * SessionActivityTTL).UTC().Format(time.RFC3339Nano),
	})
	if err := os.WriteFile(store.activityFile(s.ID), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := store.SessionActivity(s.ID); ok {
		t.Fatal("протухшая метка не должна считаться живой")
	}
	if _, err := os.Stat(store.activityFile(s.ID)); !os.IsNotExist(err) {
		t.Fatalf("протухшая метка должна удаляться: %v", err)
	}
}

func TestSessionActivityPIDLiveness(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, _ := store.CreateSession("Чат", "orchestrator", "")
	const foreignPID = 424242
	write := func(pid int) {
		t.Helper()
		raw, _ := json.Marshal(sessionActivityFile{
			PID:       pid,
			Kind:      ActivityRunning,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		})
		if err := os.WriteFile(store.activityFile(s.ID), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Чужой мёртвый pid → ok=false + файл удалён.
	setProcessAlive(t, func(int) bool { return false })
	write(foreignPID)
	if _, _, ok := store.SessionActivity(s.ID); ok {
		t.Fatal("мёртвый pid не должен считаться живым")
	}
	if _, err := os.Stat(store.activityFile(s.ID)); !os.IsNotExist(err) {
		t.Fatalf("метка мёртвого pid должна удаляться: %v", err)
	}
	// Чужой живой pid → ok=true.
	setProcessAlive(t, func(pid int) bool { return pid == foreignPID })
	write(foreignPID)
	kind, pid, ok := store.SessionActivity(s.ID)
	if !ok || kind != ActivityRunning || pid != foreignPID {
		t.Fatalf("чужой живой pid = %q, %d, %v", kind, pid, ok)
	}
	// Собственный pid — доверяем файлу даже при processAlive=false.
	setProcessAlive(t, func(int) bool { return false })
	write(os.Getpid())
	if kind, pid, ok := store.SessionActivity(s.ID); !ok || kind != ActivityRunning || pid != os.Getpid() {
		t.Fatalf("свой pid = %q, %d, %v; want ok", kind, pid, ok)
	}
}

func TestSessionActivityBrokenFiles(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, _ := store.CreateSession("Чат", "orchestrator", "")
	for name, content := range map[string]string{
		"битый JSON":  `{"pid":`,
		"пустой файл": "",
		"не тот kind": `{"pid":1,"kind":"sleeping","updated_at":"2099-01-01T00:00:00Z"}`,
		"кривая дата": `{"pid":1,"kind":"running","updated_at":"вчера"}`,
		"нулевой pid": `{"pid":0,"kind":"running","updated_at":"2099-01-01T00:00:00Z"}`,
	} {
		if err := os.WriteFile(store.activityFile(s.ID), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := store.SessionActivity(s.ID); ok {
			t.Errorf("%s: ожидалось ok=false", name)
		}
	}
	if _, _, ok := store.SessionActivity("../secret"); ok {
		t.Error("path traversal id не должен читаться")
	}
	if _, _, ok := store.SessionActivity("missing"); ok {
		t.Error("отсутствующая метка не должна читаться")
	}
}

func TestSessionActivityHeartbeatPreservesKind(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	s, _ := store.CreateSession("Чат", "orchestrator", "")
	if err := store.SetSessionActivity(s.ID, ActivityWaiting); err != nil {
		t.Fatal(err)
	}
	// Искусственно состарим updated_at в пределах TTL, чтобы увидеть обновление.
	old := time.Now().Add(-5 * time.Second).UTC().Format(time.RFC3339Nano)
	raw, _ := json.Marshal(sessionActivityFile{PID: os.Getpid(), Kind: ActivityWaiting, UpdatedAt: old})
	if err := os.WriteFile(store.activityFile(s.ID), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.HeartbeatSessionActivity(s.ID); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(store.activityFile(s.ID))
	var got sessionActivityFile
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != ActivityWaiting || got.PID != os.Getpid() || got.UpdatedAt == old {
		t.Fatalf("heartbeat = %+v; want waiting, свой pid, новый updated_at", got)
	}
	// Чужую метку heartbeat не трогает.
	const foreignPID = 515151
	foreign, _ := json.Marshal(sessionActivityFile{PID: foreignPID, Kind: ActivityRunning, UpdatedAt: old})
	if err := os.WriteFile(store.activityFile(s.ID), foreign, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.HeartbeatSessionActivity(s.ID); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(store.activityFile(s.ID))
	if string(data) != string(foreign) {
		t.Fatalf("чужая метка изменена: %s", data)
	}
	if err := store.ClearOwnSessionActivity(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.activityFile(s.ID)); err != nil {
		t.Fatalf("чужая метка не должна удаляться ClearOwnSessionActivity: %v", err)
	}
	// Отсутствующий файл heartbeat не создаёт.
	_ = os.Remove(store.activityFile(s.ID))
	if err := store.HeartbeatSessionActivity(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.activityFile(s.ID)); !os.IsNotExist(err) {
		t.Fatalf("heartbeat создал отсутствующую метку: %v", err)
	}
}

func TestSessionActivitySharedBetweenStores(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	sessionsDir := filepath.Join(dir, "sessions")
	a := NewWithSessionsDir(dir, sessionsDir)
	b := NewWithSessionsDir(dir, sessionsDir)
	s, err := a.CreateSession("Чат", "orchestrator", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetSessionActivity(s.ID, ActivityRunning); err != nil {
		t.Fatal(err)
	}
	if kind, pid, ok := b.SessionActivity(s.ID); !ok || kind != ActivityRunning || pid != os.Getpid() {
		t.Fatalf("другой Store не видит метку: %q, %d, %v", kind, pid, ok)
	}
	if err := b.SetSessionActivity(s.ID, ActivityWaiting); err != nil {
		t.Fatal(err)
	}
	if kind, _, ok := a.SessionActivity(s.ID); !ok || kind != ActivityWaiting {
		t.Fatalf("Store A не видит waiting от Store B: %q, %v", kind, ok)
	}
	if err := b.ClearSessionActivity(s.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := a.SessionActivity(s.ID); ok {
		t.Fatal("Store A всё ещё видит удалённую метку")
	}
}

func TestDeleteSessionRemovesActivity(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	root, _ := store.CreateSession("root", "orchestrator", "")
	child, _ := store.CreateSession("child", "orchestrator", root.ID)
	if err := store.SetSessionActivity(root.ID, ActivityRunning); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSessionActivity(child.ID, ActivityWaiting); err != nil {
		t.Fatal(err)
	}
	ok, err := store.DeleteSession(root.ID)
	if err != nil || !ok {
		t.Fatalf("DeleteSession = %v, %v", ok, err)
	}
	for _, id := range []string{root.ID, child.ID} {
		if _, err := os.Stat(store.activityFile(id)); !os.IsNotExist(err) {
			t.Errorf("sidecar %s не удалён: %v", id, err)
		}
	}
	// Sidecar не ломает ListSessions (не считается сессией).
	other, _ := store.CreateSession("other", "orchestrator", "")
	if err := store.SetSessionActivity(other.ID, ActivityRunning); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListSessions()
	if err != nil || len(list) != 1 || list[0].ID != other.ID {
		t.Fatalf("ListSessions = %+v, %v", list, err)
	}
}

func TestListSessionActivity(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	a, _ := store.CreateSession("A", "orchestrator", "")
	b, _ := store.CreateSession("B", "orchestrator", "")
	c, _ := store.CreateSession("C", "orchestrator", "")
	_ = store.SetSessionActivity(a.ID, ActivityRunning)
	_ = store.SetSessionActivity(b.ID, ActivityWaiting)
	// C: чужой живой pid.
	setProcessAlive(t, func(pid int) bool { return pid == 777777 })
	raw, _ := json.Marshal(sessionActivityFile{PID: 777777, Kind: ActivityRunning, UpdatedAt: activityStamp()})
	if err := os.WriteFile(store.activityFile(c.ID), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	// Протухшая метка без сессии удаляется.
	stale, _ := json.Marshal(sessionActivityFile{PID: 777777, Kind: ActivityRunning, UpdatedAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)})
	if err := os.WriteFile(store.activityFile("ghost"), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	// Живая метка без файла сессии (удалённая/несуществующая) в список не входит и удаляется.
	fresh, _ := json.Marshal(sessionActivityFile{PID: 777777, Kind: ActivityRunning, UpdatedAt: activityStamp()})
	if err := os.WriteFile(store.activityFile("ghost-live"), fresh, 0o644); err != nil {
		t.Fatal(err)
	}
	got := store.ListSessionActivity()
	if len(got) != 3 || got[a.ID].Kind != ActivityRunning || got[b.ID].Kind != ActivityWaiting || got[c.ID].PID != 777777 {
		t.Fatalf("ListSessionActivity = %+v", got)
	}
	if _, ok := got["ghost-live"]; ok {
		t.Fatal("метка несуществующей сессии попала в список")
	}
	for _, id := range []string{"ghost", "ghost-live"} {
		if _, err := os.Stat(store.activityFile(id)); !os.IsNotExist(err) {
			t.Fatalf("сиротская метка %s не удалена: %v", id, err)
		}
	}
}
