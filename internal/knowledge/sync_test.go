package knowledge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/security"
	"ares/internal/selfupdate"
)

// requireGit пропускает тест, если git недоступен в PATH.
func requireGit(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not found in PATH")
	}
	return git
}

// setupSyncEnv изолирует тест от пользовательской git-конфигурации (глобальная
// идентичность не должна влиять) и проверяет наличие git.
func setupSyncEnv(t *testing.T) {
	t.Helper()
	requireGit(t)
	t.Setenv("ARES_LANG", "en")
	empty := filepath.Join(t.TempDir(), "gitconfig-empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// gitRun выполняет git в dir (dir=="" — текущий каталог) и валит тест при ошибке.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (dir=%s): %v: %s", args, dir, err, out)
	}
	return string(out)
}

// gitTry выполняет git и возвращает вывод и ошибку (для ожидаемо неуспешных команд).
func gitTry(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func initBare(t *testing.T) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "vault.git")
	gitRun(t, t.TempDir(), "init", "--bare", "--quiet", bare)
	return bare
}

func writeTestNote(t *testing.T, dir, id, title, content string) {
	t.Helper()
	if _, err := New(dir).Write(WriteInput{ID: id, Title: title, Content: content}); err != nil {
		t.Fatalf("write note %s in %s: %v", id, dir, err)
	}
}

func readTestNote(t *testing.T, dir, id string) *Note {
	t.Helper()
	note, err := New(dir).Read(id)
	if err != nil {
		t.Fatalf("read note %s in %s: %v", id, dir, err)
	}
	return note
}

func bareHead(t *testing.T, bare string) string {
	t.Helper()
	out := strings.TrimSpace(gitRun(t, t.TempDir(), "--git-dir", bare, "rev-parse", "--verify", "refs/heads/main"))
	return out
}

// TestSyncTwoVaults: полный цикл «двух компьютеров» через bare-репозиторий:
// A пишет заметку и пушит → B синхронизируется и видит заметку → B пишет свою и
// пушит → A получает её.
func TestSyncTwoVaults(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)

	dirA := filepath.Join(t.TempDir(), "vaultA")
	writeTestNote(t, dirA, "note-a", "Note A", "content A")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	resA, err := syncerA.Sync(context.Background())
	if err != nil {
		t.Fatalf("A Sync: %v", err)
	}
	if !resA.Committed || !resA.Pushed {
		t.Errorf("A Sync result = %+v, want committed+pushed", resA)
	}
	if resA.Branch != "main" {
		t.Errorf("A branch = %q, want main", resA.Branch)
	}
	if head := bareHead(t, bare); head == "" {
		t.Fatal("bare repo has no HEAD after A Sync")
	}

	// Компьютер B: каталога ещё нет — Sync создаёт репозиторий и получает заметку A.
	dirB := filepath.Join(t.TempDir(), "vaultB")
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	resB, err := syncerB.Sync(context.Background())
	if err != nil {
		t.Fatalf("B Sync: %v", err)
	}
	if resB.Pulled < 1 {
		t.Errorf("B Pulled = %d, want >= 1", resB.Pulled)
	}
	noteA := readTestNote(t, dirB, "note-a")
	if noteA == nil || noteA.Content != "content A" {
		t.Fatalf("B note-a = %+v, want content A", noteA)
	}

	// B пишет свою заметку и пушит.
	writeTestNote(t, dirB, "note-b", "Note B", "content B")
	resB2, err := syncerB.Sync(context.Background())
	if err != nil {
		t.Fatalf("B Sync 2: %v", err)
	}
	if !resB2.Committed || !resB2.Pushed {
		t.Errorf("B Sync 2 result = %+v, want committed+pushed", resB2)
	}

	// A получает заметку B.
	resA2, err := syncerA.Sync(context.Background())
	if err != nil {
		t.Fatalf("A Sync 2: %v", err)
	}
	if resA2.Pulled < 1 {
		t.Errorf("A Pulled = %d, want >= 1", resA2.Pulled)
	}
	noteB := readTestNote(t, dirA, "note-b")
	if noteB == nil || noteB.Content != "content B" {
		t.Fatalf("A note-b = %+v, want content B", noteB)
	}
}

// TestStatusOfflineAndMasking: Status не ходит в сеть, маскирует remote и корректно
// считает изменения/ahead/behind.
func TestStatusOfflineAndMasking(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dir := filepath.Join(t.TempDir(), "vault")

	// До инициализации: Repo=false, Branch=main, remote маскирован, ошибки нет.
	st, err := NewSyncer(dir, SyncOptions{Remote: "https://user:secretpass@github.com/o/r.git"}).Status(context.Background())
	if err != nil {
		t.Fatalf("Status (not repo): %v", err)
	}
	if st.Repo || st.Branch != "main" || st.RemoteFrom != "env" || st.Tracking {
		t.Errorf("initial state = %+v", st)
	}
	if strings.Contains(st.Remote, "secretpass") || !strings.Contains(st.Remote, "***") {
		t.Errorf("remote not masked: %q", st.Remote)
	}
	if formatted := FormatSyncState(st, "en"); strings.Contains(formatted, "secretpass") {
		t.Errorf("FormatSyncState leaked password: %q", formatted)
	}

	writeTestNote(t, dir, "note-1", "Note 1", "body 1")
	syncer := NewSyncer(dir, SyncOptions{Remote: bare})
	if _, err := syncer.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	st, err = syncer.Status(context.Background())
	if err != nil {
		t.Fatalf("Status (synced): %v", err)
	}
	if !st.Repo || st.Branch != "main" || st.Changes != 0 || !st.Tracking || st.Ahead != 0 || st.Behind != 0 {
		t.Errorf("state after sync = %+v", st)
	}
	text := FormatSyncState(st, "en")
	for _, want := range []string{"Git repository: yes", "Branch: main", "Uncommitted changes: 0", "ahead 0, behind 0"} {
		if !strings.Contains(text, want) {
			t.Errorf("FormatSyncState missing %q:\n%s", want, text)
		}
	}

	// Новая незакоммиченная заметка → Changes=1.
	writeTestNote(t, dir, "note-2", "Note 2", "body 2")
	st, err = syncer.Status(context.Background())
	if err != nil {
		t.Fatalf("Status (dirty): %v", err)
	}
	if st.Changes != 1 {
		t.Errorf("Changes = %d, want 1", st.Changes)
	}

	// Локальный коммит без push → Ahead=1.
	gitRun(t, dir, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "add", "-A")
	gitRun(t, dir, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "commit", "-m", "local commit")
	st, err = syncer.Status(context.Background())
	if err != nil {
		t.Fatalf("Status (ahead): %v", err)
	}
	if !st.Tracking || st.Ahead != 1 || st.Behind != 0 {
		t.Errorf("ahead state = %+v, want Tracking ahead=1 behind=0", st)
	}
	if _, err := syncer.Sync(context.Background()); err != nil {
		t.Fatalf("Sync local commit: %v", err)
	}

	// Коммит из другого vault: до Pull Behind=0 (офлайн), после Pull → 0/0.
	other := filepath.Join(t.TempDir(), "other")
	otherSyncer := NewSyncer(other, SyncOptions{Remote: bare})
	if _, err := otherSyncer.Sync(context.Background()); err != nil {
		t.Fatalf("other Sync: %v", err)
	}
	writeTestNote(t, other, "note-3", "Note 3", "body 3")
	if _, err := otherSyncer.Sync(context.Background()); err != nil {
		t.Fatalf("other Sync 2: %v", err)
	}
	st, err = syncer.Status(context.Background())
	if err != nil {
		t.Fatalf("Status (before pull): %v", err)
	}
	if st.Behind != 0 {
		t.Errorf("Behind before pull = %d, want 0 (Status is offline)", st.Behind)
	}
	if _, err := syncer.Pull(context.Background()); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	st, err = syncer.Status(context.Background())
	if err != nil {
		t.Fatalf("Status (after pull): %v", err)
	}
	if !st.Tracking || st.Ahead != 0 || st.Behind != 0 {
		t.Errorf("state after pull = %+v, want ahead=0 behind=0", st)
	}

	// Status не делает сетевых вызовов: недоступный remote-URL не мешает.
	offline := NewSyncer(dir, SyncOptions{Remote: "https://127.0.0.1:1/nonexistent.git"})
	if _, err := offline.Status(context.Background()); err != nil {
		t.Errorf("Status with unreachable remote must not fail: %v", err)
	}
}

// TestConflictPreservesLocalCommitAndCleanTree: конфликт rebase (Sync и Pull) отменяет
// операцию: дерево чистое, локальный коммит и файл сохранены, remote не перезаписан.
func TestConflictPreservesLocalCommitAndCleanTree(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirA, "shared", "Shared", "base")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync base: %v", err)
	}
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	if _, err := syncerB.Sync(context.Background()); err != nil {
		t.Fatalf("B Sync base: %v", err)
	}
	dirC := filepath.Join(t.TempDir(), "vaultC")
	syncerC := NewSyncer(dirC, SyncOptions{Remote: bare})
	if _, err := syncerC.Sync(context.Background()); err != nil {
		t.Fatalf("C Sync base: %v", err)
	}

	// A меняет shared и пушит.
	writeTestNote(t, dirA, "shared", "Shared", "from A")
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync change: %v", err)
	}
	bareBefore := bareHead(t, bare)

	// B меняет ту же заметку и вызывает Sync → конфликт.
	writeTestNote(t, dirB, "shared", "Shared", "from B")
	_, err := syncerB.Sync(context.Background())
	if err == nil {
		t.Fatal("B Sync must fail on conflict")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "conflict") {
		t.Errorf("error must mention conflict: %v", err)
	}
	if out, _ := gitTry(dirB, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("B working tree must be clean after conflict abort, got:\n%s", out)
	}
	if out, _ := gitTry(dirB, "rev-parse", "--verify", "--quiet", "REBASE_HEAD"); strings.TrimSpace(out) != "" {
		t.Errorf("rebase still in progress in B: %s", out)
	}
	if logOut := gitRun(t, dirB, "log", "--oneline", "-3"); !strings.Contains(logOut, "knowledge: sync") {
		t.Errorf("B local commit lost: %s", logOut)
	}
	if note := readTestNote(t, dirB, "shared"); note == nil || note.Content != "from B" {
		t.Errorf("B file must keep local content, got %+v", note)
	}
	if got := bareHead(t, bare); got != bareBefore {
		t.Errorf("bare HEAD changed: %s != %s", got, bareBefore)
	}
	if st, stErr := syncerB.Status(context.Background()); stErr != nil {
		t.Errorf("Status after conflict: %v", stErr)
	} else if !st.Repo {
		t.Errorf("Status after conflict: Repo=false (%+v)", st)
	}

	// Вариант Pull при локальном коммите C (без Sync): та же ошибка, дерево чистое, коммит на месте.
	writeTestNote(t, dirC, "shared", "Shared", "from C")
	gitRun(t, dirC, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "add", "-A")
	gitRun(t, dirC, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "commit", "-m", "C local")
	_, err = syncerC.Pull(context.Background())
	if err == nil {
		t.Fatal("C Pull must fail on conflict")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "conflict") {
		t.Errorf("C Pull error must mention conflict: %v", err)
	}
	if out, _ := gitTry(dirC, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("C working tree must be clean, got:\n%s", out)
	}
	if note := readTestNote(t, dirC, "shared"); note == nil || note.Content != "from C" {
		t.Errorf("C file must keep local content, got %+v", note)
	}
	if logOut := gitRun(t, dirC, "log", "--oneline", "-2"); !strings.Contains(logOut, "C local") {
		t.Errorf("C local commit lost: %s", logOut)
	}
	if got := bareHead(t, bare); got != bareBefore {
		t.Errorf("bare HEAD changed by C pull: %s != %s", got, bareBefore)
	}
}

// TestPullAutostashKeepsLocalChanges: Pull с грязным деревом (untracked + правая чужая
// заметка) получает изменения remote и сохраняет локальные правки.
func TestPullAutostashKeepsLocalChanges(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirA, "x", "X", "base")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync base: %v", err)
	}
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	if _, err := syncerB.Sync(context.Background()); err != nil {
		t.Fatalf("B Sync base: %v", err)
	}

	// A пушит новую заметку Y.
	writeTestNote(t, dirA, "y", "Y", "from A")
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync y: %v", err)
	}

	// B: незакоммиченная правка x + новая untracked заметка z.
	writeTestNote(t, dirB, "x", "X", "local edit")
	writeTestNote(t, dirB, "z", "Z", "local untracked")

	res, err := syncerB.Pull(context.Background())
	if err != nil {
		t.Fatalf("B Pull with dirty tree: %v", err)
	}
	if res.Pulled < 1 {
		t.Errorf("B Pulled = %d, want >= 1", res.Pulled)
	}
	if note := readTestNote(t, dirB, "y"); note == nil || note.Content != "from A" {
		t.Errorf("B note y = %+v, want from A", note)
	}
	if note := readTestNote(t, dirB, "x"); note == nil || note.Content != "local edit" {
		t.Errorf("B note x = %+v, want local edit", note)
	}
	if note := readTestNote(t, dirB, "z"); note == nil || note.Content != "local untracked" {
		t.Errorf("B note z = %+v, want local untracked", note)
	}
	porcelain := gitRun(t, dirB, "status", "--porcelain")
	for _, line := range strings.Split(porcelain, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if path != "x.md" && path != "z.md" {
			t.Errorf("unexpected status line after autostash pull: %q", line)
		}
	}
}

// TestPullStashConflictKeepsStash: локальная незакоммиченная правка той же заметки,
// что изменил remote, конфликтует при восстановлении stash: ошибка stashConflict,
// stash сохранён в git stash, rebase не в процессе.
func TestPullStashConflictKeepsStash(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirA, "x", "X", "base")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync base: %v", err)
	}
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	if _, err := syncerB.Sync(context.Background()); err != nil {
		t.Fatalf("B Sync base: %v", err)
	}
	writeTestNote(t, dirA, "x", "X", "from A")
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync change: %v", err)
	}
	writeTestNote(t, dirB, "x", "X", "local edit")

	_, err := syncerB.Pull(context.Background())
	if err == nil {
		t.Fatal("B Pull must fail with stash conflict")
	}
	lower := strings.ToLower(err.Error())
	if !strings.Contains(lower, "conflict") && !strings.Contains(lower, "stash") {
		t.Errorf("error must describe stash conflict: %v", err)
	}
	stashList := gitRun(t, dirB, "stash", "list")
	if !strings.Contains(stashList, "ares-knowledge-autostash") {
		t.Errorf("stash entry must be preserved, stash list: %q", stashList)
	}
	if _, abErr := gitTry(dirB, "rev-parse", "--verify", "--quiet", "REBASE_HEAD"); abErr == nil {
		t.Error("rebase must not be in progress")
	}

	// Незавершённый конфликт (unmerged index + маркеры): Sync и Push обязаны
	// отказаться с ошибкой unmerged и не коммитить/не пушить маркеры конфликта.
	bareBefore := bareHead(t, bare)
	for _, action := range []string{"sync", "push"} {
		var aerr error
		if action == "sync" {
			_, aerr = syncerB.Sync(context.Background())
		} else {
			_, aerr = syncerB.Push(context.Background())
		}
		if aerr == nil {
			t.Fatalf("%s must fail while unresolved conflict markers remain", action)
		}
		if !strings.Contains(aerr.Error(), "unresolved conflicts") {
			t.Errorf("%s error must describe unresolved conflicts: %v", action, aerr)
		}
	}
	if got := bareHead(t, bare); got != bareBefore {
		t.Errorf("bare HEAD changed after unmerged sync/push: %s != %s", got, bareBefore)
	}
	remoteFile := gitRun(t, t.TempDir(), "--git-dir", bare, "show", "refs/heads/main:x.md")
	if strings.Contains(remoteFile, "<<<<<<<") {
		t.Errorf("remote file contains conflict markers:\n%s", remoteFile)
	}
	if stashList = gitRun(t, dirB, "stash", "list"); stashList == "" {
		t.Error("local changes stash must still be present")
	}
}

// TestPullCancelAfterStashRestoresLocalChanges: отмена Pull сразу после stash push
// (Esc/Отмена в TUI) всё равно возвращает локальные правки из stash (отдельный
// контекст восстановления) и не оставляет репозиторий в незавершённом состоянии.
func TestPullCancelAfterStashRestoresLocalChanges(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirA, "x", "X", "base")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync base: %v", err)
	}
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	if _, err := syncerB.Sync(context.Background()); err != nil {
		t.Fatalf("B Sync base: %v", err)
	}
	// A пушит новую заметку, B правит x незакоммиченно.
	writeTestNote(t, dirA, "y", "Y", "from A")
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync y: %v", err)
	}
	writeTestNote(t, dirB, "x", "X", "local edit")

	ctx, cancel := context.WithCancel(context.Background())
	syncAfterStashHook = func() { cancel() }
	t.Cleanup(func() { syncAfterStashHook = nil })

	_, err := syncerB.Pull(ctx)
	if err == nil {
		t.Fatal("Pull with ctx canceled right after stash must fail")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Pull error = %v, want context.Canceled", err)
	}
	// Локальная правка снова в рабочем дереве, а не только в stash.
	if note := readTestNote(t, dirB, "x"); note == nil || note.Content != "local edit" {
		t.Errorf("local edit lost after cancel: %+v", note)
	}
	if stashList := strings.TrimSpace(gitRun(t, dirB, "stash", "list")); stashList != "" {
		t.Errorf("stash must be empty after restore, got: %q", stashList)
	}
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, statErr := os.Stat(filepath.Join(dirB, ".git", name)); statErr == nil {
			t.Errorf("unexpected .git/%s after canceled pull", name)
		}
	}
	if out, _ := gitTry(dirB, "ls-files", "-u"); strings.TrimSpace(out) != "" {
		t.Errorf("unmerged index entries remain:\n%s", out)
	}
	if _, stErr := syncerB.Status(context.Background()); stErr != nil {
		t.Errorf("Status after canceled pull: %v", stErr)
	}
	// Следующий Pull с живым контекстом не падает на inProgress и доводит синхронизацию.
	res, err := syncerB.Pull(context.Background())
	if err != nil {
		t.Fatalf("subsequent Pull: %v", err)
	}
	if res.Pulled < 1 {
		t.Errorf("subsequent Pulled = %d, want >= 1", res.Pulled)
	}
	if note := readTestNote(t, dirB, "y"); note == nil || note.Content != "from A" {
		t.Errorf("B note y = %+v, want from A", note)
	}
	if note := readTestNote(t, dirB, "x"); note == nil || note.Content != "local edit" {
		t.Errorf("B local edit lost after subsequent pull: %+v", note)
	}
}

// TestCancelBeforeRebaseAbortsCleanly: отмена ctx перед rebase не оставляет
// .git/rebase-merge/unmerged index; возвращается ошибка контекста (не «conflict»),
// локальный коммит и файлы сохранены, следующий Pull снова доходит до конфликта.
func TestCancelBeforeRebaseAbortsCleanly(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirA, "shared", "Shared", "base")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync base: %v", err)
	}
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	if _, err := syncerB.Sync(context.Background()); err != nil {
		t.Fatalf("B Sync base: %v", err)
	}
	// B: локальный коммит с изменением shared.
	writeTestNote(t, dirB, "shared", "Shared", "from B")
	gitRun(t, dirB, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "add", "-A")
	gitRun(t, dirB, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "commit", "-m", "B local")
	localHead := strings.TrimSpace(gitRun(t, dirB, "rev-parse", "HEAD"))
	// A: конфликтующий коммит в remote.
	writeTestNote(t, dirA, "shared", "Shared", "from A")
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync change: %v", err)
	}
	bareBefore := bareHead(t, bare)

	ctx, cancel := context.WithCancel(context.Background())
	syncBeforeRebaseHook = func() { cancel() }
	t.Cleanup(func() { syncBeforeRebaseHook = nil })

	_, err := syncerB.Pull(ctx)
	if err == nil {
		t.Fatal("Pull with ctx canceled before rebase must fail")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Pull error = %v, want context.Canceled", err)
	}
	if strings.Contains(strings.ToLower(err.Error()), "conflict") {
		t.Errorf("error must report context cancellation, not conflict: %v", err)
	}
	if out, _ := gitTry(dirB, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("working tree must be clean after abort, got:\n%s", out)
	}
	if got := strings.TrimSpace(gitRun(t, dirB, "rev-parse", "HEAD")); got != localHead {
		t.Errorf("local commit moved: %s != %s", got, localHead)
	}
	for _, name := range []string{"rebase-merge", "rebase-apply", "REBASE_HEAD"} {
		if _, statErr := os.Stat(filepath.Join(dirB, ".git", name)); statErr == nil {
			t.Errorf("unexpected .git/%s after canceled pull", name)
		}
	}
	if out, _ := gitTry(dirB, "ls-files", "-u"); strings.TrimSpace(out) != "" {
		t.Errorf("unmerged index entries remain:\n%s", out)
	}
	if got := bareHead(t, bare); got != bareBefore {
		t.Errorf("bare HEAD changed: %s != %s", got, bareBefore)
	}
	if note := readTestNote(t, dirB, "shared"); note == nil || note.Content != "from B" {
		t.Errorf("B file must keep local content, got %+v", note)
	}
	// Следующий Pull с живым ctx снова доходит до rebase и упирается в конфликт.
	syncBeforeRebaseHook = nil
	_, err = syncerB.Pull(context.Background())
	if err == nil {
		t.Fatal("follow-up Pull must reach the rebase conflict")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "conflict") {
		t.Errorf("follow-up Pull error = %v, want conflict", err)
	}
}

// TestSyncFreshVaultOntoExistingRemote: свежий vault B синхронизируется с уже
// наполненным remote: сначала получает удалённую ветку (включая её .gitignore с
// пользовательскими строками), затем коммитит только свои заметки — без
// add/add-конфликта и без ложного коммита дефолтного .gitignore.
func TestSyncFreshVaultOntoExistingRemote(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	const marker = "custom-entry"
	if err := os.WriteFile(filepath.Join(dirA, ".gitignore"), []byte(marker+"\nlocks/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestNote(t, dirA, "note-a", "Note A", "content A")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync: %v", err)
	}

	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirB, "note-b", "Note B", "content B")
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	res, err := syncerB.Sync(context.Background())
	if err != nil {
		t.Fatalf("B Sync onto existing remote: %v", err)
	}
	if !res.Committed || res.Commit == "" {
		t.Errorf("B Sync result = %+v, want committed with non-empty Commit", res)
	}
	if note := readTestNote(t, dirB, "note-a"); note == nil || note.Content != "content A" {
		t.Fatalf("B note-a = %+v, want content A", note)
	}
	gotIgnore, err := os.ReadFile(filepath.Join(dirB, ".gitignore"))
	if err != nil {
		t.Fatalf("read B .gitignore: %v", err)
	}
	if !strings.Contains(string(gotIgnore), marker) {
		t.Errorf("B .gitignore lost remote marker %q:\n%s", marker, gotIgnore)
	}
	names := gitRun(t, dirB, "diff", "--name-only", "HEAD~1")
	if strings.Contains(names, ".gitignore") {
		t.Errorf("B commit must not include .gitignore:\n%s", names)
	}
	if !strings.Contains(names, "note-b.md") {
		t.Errorf("B commit must include note-b.md:\n%s", names)
	}

	if _, err := syncerA.Pull(context.Background()); err != nil {
		t.Fatalf("A Pull: %v", err)
	}
	if note := readTestNote(t, dirA, "note-b"); note == nil || note.Content != "content B" {
		t.Fatalf("A note-b = %+v, want content B", note)
	}
}

// TestSyncCreatesRepoAndGitignore: Sync инициализирует репозиторий, создаёт .gitignore
// (не перезаписывая существующий), не коммитит locks/ и пушит заметку.
func TestSyncCreatesRepoAndGitignore(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)

	dir := filepath.Join(t.TempDir(), "fresh")
	writeTestNote(t, dir, "note-1", "Note 1", "body")
	if err := os.MkdirAll(filepath.Join(dir, "locks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "locks", "knowledge.lock"), []byte("lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	syncer := NewSyncer(dir, SyncOptions{Remote: bare})
	res, err := syncer.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !res.Pushed || !res.Committed {
		t.Errorf("Sync result = %+v, want committed+pushed", res)
	}
	gitignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	for _, want := range []string{".obsidian/workspace*.json", ".trash/", ".DS_Store", "locks/"} {
		if !strings.Contains(string(gitignore), want) {
			t.Errorf(".gitignore missing %q:\n%s", want, gitignore)
		}
	}
	lsFiles := gitRun(t, dir, "ls-files")
	if strings.Contains(lsFiles, "locks") {
		t.Errorf("locks must not be committed, ls-files:\n%s", lsFiles)
	}
	if !strings.Contains(lsFiles, "note-1.md") {
		t.Errorf("note-1.md not committed, ls-files:\n%s", lsFiles)
	}
	if branch := strings.TrimSpace(gitRun(t, dir, "symbolic-ref", "--short", "HEAD")); branch != "main" {
		t.Errorf("branch = %q, want main", branch)
	}
	if out := gitRun(t, t.TempDir(), "--git-dir", bare, "ls-tree", "-r", "--name-only", "refs/heads/main"); !strings.Contains(out, "note-1.md") {
		t.Errorf("bare repo missing note-1.md:\n%s", out)
	}

	// Существующий .gitignore НЕ перезаписывается.
	dir2 := filepath.Join(t.TempDir(), "existing-ignore")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	const marker = "# my marker\n"
	if err := os.WriteFile(filepath.Join(dir2, ".gitignore"), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestNote(t, dir2, "note-2", "Note 2", "body")
	bare2 := initBare(t)
	if _, err := NewSyncer(dir2, SyncOptions{Remote: bare2}).Sync(context.Background()); err != nil {
		t.Fatalf("Sync dir2: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir2, ".gitignore"))
	if err != nil {
		t.Fatalf("read dir2 .gitignore: %v", err)
	}
	if string(got) != marker {
		t.Errorf("existing .gitignore overwritten: %q", got)
	}
	if ls := gitRun(t, dir2, "ls-files"); strings.Contains(ls, "locks") {
		t.Errorf("dir2 locks committed:\n%s", ls)
	}
}

// TestErrorsBeforeMutation: отсутствие remote, Pull на не-репозитории и невалидная
// ветка дают локализованные ошибки до любых изменений на диске.
func TestErrorsBeforeMutation(t *testing.T) {
	setupSyncEnv(t)
	ctx := context.Background()

	dir := filepath.Join(t.TempDir(), "vault")
	writeTestNote(t, dir, "note-1", "Note 1", "body")

	// Без remote: Sync/Push на не-репо — ошибка с подсказкой, .git не создан.
	for _, action := range []string{"sync", "push"} {
		syncer := NewSyncer(dir, SyncOptions{})
		var err error
		if action == "sync" {
			_, err = syncer.Sync(ctx)
		} else {
			_, err = syncer.Push(ctx)
		}
		if err == nil {
			t.Fatalf("%s without remote must fail", action)
		}
		if !strings.Contains(err.Error(), EnvSyncRemote) {
			t.Errorf("%s error must hint %s: %v", action, EnvSyncRemote, err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, ".git")); statErr == nil {
			t.Fatalf("%s without remote must not initialize a git repo", action)
		}
	}

	// Pull на не-репозитории (с remote) — ошибка notRepo.
	if _, err := NewSyncer(dir, SyncOptions{Remote: "https://example.invalid/vault.git"}).Pull(ctx); err == nil {
		t.Error("Pull on non-repo must fail")
	} else if !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("Pull on non-repo error = %v", err)
	}

	// Невалидная ветка — ошибка до любых изменений.
	for _, bad := range []string{"-bad", "a b"} {
		for _, action := range []string{"sync", "pull"} {
			syncer := NewSyncer(dir, SyncOptions{Remote: "https://example.invalid/vault.git", Branch: bad})
			var err error
			if action == "sync" {
				_, err = syncer.Sync(ctx)
			} else {
				_, err = syncer.Pull(ctx)
			}
			if err == nil {
				t.Fatalf("%s with invalid branch %q must fail", action, bad)
			}
			if !strings.Contains(err.Error(), "invalid branch name") {
				t.Errorf("%s branch error = %v", action, err)
			}
		}
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git")); statErr == nil {
		t.Fatal("invalid branch must not initialize a git repo")
	}
}

// TestSecretsNotLeaked: токен регистрируется в security, remote в состоянии/результате
// маскируется, а токен-URL подставляется только для https://github.com.
func TestSecretsNotLeaked(t *testing.T) {
	setupSyncEnv(t)
	const token = "ghp_SuperSecretToken123456"
	const pass = "secretpass"

	NewSyncer(t.TempDir(), SyncOptions{Token: token})
	if redacted := security.Redact("x" + token + "y"); strings.Contains(redacted, token) {
		t.Errorf("token not redacted: %q", redacted)
	}

	syncer := NewSyncer(t.TempDir(), SyncOptions{Remote: "https://user:" + pass + "@github.com/o/r.git", Token: "tok_secret_12345678"})
	st, err := syncer.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if strings.Contains(st.Remote, pass) || strings.Contains(st.Remote, "tok_secret_12345678") {
		t.Errorf("Status.Remote leaked credentials: %q", st.Remote)
	}
	if out := FormatSyncState(st, "en"); strings.Contains(out, pass) || strings.Contains(out, "tok_secret_12345678") {
		t.Errorf("FormatSyncState leaked credentials:\n%s", out)
	}
	res := SyncResult{Branch: "main", Remote: syncer.maskRemote("https://user:" + pass + "@github.com/o/r.git")}
	if out := FormatSyncResult("sync", res, "en"); strings.Contains(out, pass) {
		t.Errorf("FormatSyncResult leaked password:\n%s", out)
	}

	// Нормализация и авторизация: owner/repo → https://github.com/...; токен только github https.
	cases := []struct {
		remote, token, want string
		wantToken           bool
	}{
		{"owner/repo", token, "https://github.com/owner/repo.git", true},
		{"https://github.com/o/r.git", token, "https://github.com/o/r.git", true},
		{"https://example.com/o/r.git", token, "https://example.com/o/r.git", false},
		{"git@github.com:o/r.git", token, "git@github.com:o/r.git", false},
		{"/tmp/local/vault", token, "/tmp/local/vault", false},
		{"ssh://git@github.com/o/r.git", token, "ssh://git@github.com/o/r.git", false},
		{"owner/repo", "", "https://github.com/owner/repo.git", false},
	}
	for _, tc := range cases {
		s := NewSyncer(t.TempDir(), SyncOptions{Remote: tc.remote, Token: tc.token})
		norm := normalizeRemote(tc.remote)
		if norm != tc.want {
			t.Errorf("normalizeRemote(%q) = %q, want %q", tc.remote, norm, tc.want)
			continue
		}
		auth := s.authURL(norm)
		hasToken := strings.Contains(auth, tc.token) && tc.token != ""
		if hasToken != tc.wantToken {
			t.Errorf("authURL(%q, token=%v) = %q, hasToken=%v, want %v", norm, tc.token != "", auth, hasToken, tc.wantToken)
		}
		if tc.wantToken {
			want := "https://x-access-token:" + tc.token + "@github.com/owner/repo.git"
			if tc.remote == "https://github.com/o/r.git" {
				want = "https://x-access-token:" + tc.token + "@github.com/o/r.git"
			}
			if auth != want {
				t.Errorf("authURL(%q) = %q, want %q", norm, auth, want)
			}
		}
	}
}

// TestPushNeverForcesAndPreservesLocalCommit (адаптация п.8): A пушит коммит, B делает
// локальный коммит в ту же заметку и вызывает Push — rebase-конфликт, ошибка, локальный
// коммит B на месте, remote не перезаписан (в bare HEAD = коммит A).
func TestPushNeverForcesAndPreservesLocalCommit(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dirA := filepath.Join(t.TempDir(), "vaultA")
	dirB := filepath.Join(t.TempDir(), "vaultB")
	writeTestNote(t, dirA, "same", "Same", "base")
	syncerA := NewSyncer(dirA, SyncOptions{Remote: bare})
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync base: %v", err)
	}
	syncerB := NewSyncer(dirB, SyncOptions{Remote: bare})
	if _, err := syncerB.Sync(context.Background()); err != nil {
		t.Fatalf("B Sync base: %v", err)
	}

	writeTestNote(t, dirA, "same", "Same", "from A")
	if _, err := syncerA.Sync(context.Background()); err != nil {
		t.Fatalf("A Sync: %v", err)
	}
	bareBefore := bareHead(t, bare)

	// B: локальный коммит поверх старой базы (без push/pull).
	writeTestNote(t, dirB, "same", "Same", "from B")
	gitRun(t, dirB, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "add", "-A")
	gitRun(t, dirB, "-c", "user.name=Tester", "-c", "user.email=tester@example.com", "commit", "-m", "B local")
	localHead := strings.TrimSpace(gitRun(t, dirB, "rev-parse", "HEAD"))

	_, err := syncerB.Push(context.Background())
	if err == nil {
		t.Fatal("B Push must fail when local commit conflicts with remote")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "conflict") {
		t.Errorf("B Push error = %v, want conflict", err)
	}
	if got := bareHead(t, bare); got != bareBefore {
		t.Errorf("bare HEAD changed (push must not force): %s != %s", got, bareBefore)
	}
	if got := strings.TrimSpace(gitRun(t, dirB, "rev-parse", "HEAD")); got != localHead {
		t.Errorf("B local commit moved: %s != %s", got, localHead)
	}
	if note := readTestNote(t, dirB, "same"); note == nil || note.Content != "from B" {
		t.Errorf("B file must keep local content, got %+v", note)
	}
	if out, _ := gitTry(dirB, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("B working tree must be clean, got:\n%s", out)
	}
}

// TestCanceledContext: отменённый контекст возвращает ошибку и ничего не меняет.
func TestCanceledContext(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dir := filepath.Join(t.TempDir(), "vault")
	writeTestNote(t, dir, "note-1", "Note 1", "body")
	syncer := NewSyncer(dir, SyncOptions{Remote: bare})
	if _, err := syncer.Sync(context.Background()); err != nil {
		t.Fatalf("initial Sync: %v", err)
	}
	before := bareHead(t, bare)

	for _, action := range []string{"pull", "push", "sync"} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var err error
		switch action {
		case "pull":
			_, err = syncer.Pull(ctx)
		case "push":
			_, err = syncer.Push(ctx)
		default:
			_, err = syncer.Sync(ctx)
		}
		if err == nil {
			t.Errorf("%s with canceled ctx must fail", action)
		}
	}
	if got := bareHead(t, bare); got != before {
		t.Errorf("bare HEAD changed with canceled ctx: %s != %s", got, before)
	}
	if out, _ := gitTry(dir, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("working tree changed with canceled ctx:\n%s", out)
	}
}

// TestCommitMessageAndIdentityFallback: сообщение коммита берёт время из Now, а при
// пустой git-идентичности используется фолбэк ARES <ares@localhost>.
func TestCommitMessageAndIdentityFallback(t *testing.T) {
	setupSyncEnv(t)
	bare := initBare(t)
	dir := filepath.Join(t.TempDir(), "vault")
	writeTestNote(t, dir, "note-1", "Note 1", "body")
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	syncer := NewSyncer(dir, SyncOptions{Remote: bare})
	syncer.Now = func() time.Time { return fixed }
	if _, err := syncer.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	subject := strings.TrimSpace(gitRun(t, dir, "log", "-1", "--format=%s"))
	if subject != "knowledge: sync 2026-01-02T03:04:05Z" {
		t.Errorf("commit subject = %q", subject)
	}
	author := strings.TrimSpace(gitRun(t, dir, "log", "-1", "--format=%an <%ae>"))
	if author != "ARES <ares@localhost>" {
		t.Errorf("commit author = %q, want fallback ARES <ares@localhost>", author)
	}

	// Если идентичность задана локально — используется она.
	dir2 := filepath.Join(t.TempDir(), "vault2")
	writeTestNote(t, dir2, "note-2", "Note 2", "body")
	syncer2 := NewSyncer(dir2, SyncOptions{Remote: bare})
	if _, err := syncer2.Sync(context.Background()); err != nil {
		t.Fatalf("Sync 2: %v", err)
	}
	gitRun(t, dir2, "config", "user.name", "Custom User")
	gitRun(t, dir2, "config", "user.email", "custom@example.com")
	writeTestNote(t, dir2, "note-3", "Note 3", "body")
	if _, err := syncer2.Sync(context.Background()); err != nil {
		t.Fatalf("Sync 3: %v", err)
	}
	author2 := strings.TrimSpace(gitRun(t, dir2, "log", "-1", "--format=%an <%ae>"))
	if author2 != "Custom User <custom@example.com>" {
		t.Errorf("commit author with configured identity = %q", author2)
	}
}

// TestSyncStateErrorsNotCanceled: ошибки синкера не содержат токен при точном совпадении
// с сообщением об ошибке git (проверка санитизации stderr через gitError).
func TestSanitizeGitErrorText(t *testing.T) {
	setupSyncEnv(t)
	const token = "ghp_TokenLeakCheck987654"
	syncer := NewSyncer(t.TempDir(), SyncOptions{Token: token})
	raw := "fatal: unable to access 'https://x-access-token:" + token + "@github.com/o/r.git/': 403"
	err := syncer.gitError("ls-remote", selfupdate.CmdResult{Stderr: raw, ExitCode: 128}, errors.New("exit status 128"))
	if err == nil {
		t.Fatal("gitError must return an error")
	}
	if strings.Contains(err.Error(), token) {
		t.Errorf("gitError leaked token: %v", err)
	}
	if !strings.Contains(err.Error(), "git ls-remote:") {
		t.Errorf("gitError must include git subcommand: %v", err)
	}
}
