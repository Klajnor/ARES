package trial

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/selfupdate"
)

// ---------------------------------------------------------------- git-помощники

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	buildinfo.ResetCache()
	return strings.TrimSpace(string(out))
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// initRepoWithEvolution создаёт репозиторий: main с базовым коммитом и ветка
// evolution/x с изменением file.txt (bin/ в .gitignore). Возвращает root.
func initRepoWithEvolution(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitTest(t, root, "init", "-b", "main")
	gitTest(t, root, "config", "user.name", "ARES Test")
	gitTest(t, root, "config", "user.email", "ares-test@localhost")
	gitTest(t, root, "config", "core.autocrlf", "false")
	writeTestFile(t, filepath.Join(root, ".gitignore"), "bin/\n")
	writeTestFile(t, filepath.Join(root, "file.txt"), "base\n")
	gitTest(t, root, "add", "-A")
	gitTest(t, root, "commit", "-m", "init")
	gitTest(t, root, "checkout", "-b", "evolution/x")
	writeTestFile(t, filepath.Join(root, "file.txt"), "changed\n")
	gitTest(t, root, "add", "-A")
	gitTest(t, root, "commit", "-m", "evolution change")
	return root
}

func initBareRemote(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitTest(t, dir, "init", "--bare")
	return dir
}

func seedTrial(t *testing.T, root, branch, phase string, pid int) {
	t.Helper()
	seedTrialWithCommit(t, root, branch, phase, pid, "")
}

// seedTrialWithCommit сеет состояние пробного запуска; пустой commit — взять
// реальный HEAD ветки из git (если ветка есть), иначе "abc123".
func seedTrialWithCommit(t *testing.T, root, branch, phase string, pid int, commit string) {
	t.Helper()
	// По умолчанию проверки Accept не гоняют реальный go build/vet/test в git-фикстурах;
	// тесты проверок переопределяют стаб ПОСЛЕ seedTrial (Cleanup LIFO).
	stubAcceptChecks(t, func(context.Context, string) error { return nil })
	if commit == "" {
		commit = "abc123"
		if branch != "" {
			cmd := exec.Command("git", "-C", root, "rev-parse", branch)
			if out, err := cmd.Output(); err == nil {
				if got := strings.TrimSpace(string(out)); got != "" {
					commit = got
				}
			}
		}
	}
	trial := trialPath(root)
	writeTestFile(t, trial, "trial binary")
	writeTestFile(t, productionPath(root), "PRODUCTION OLD")
	if err := saveState(root, State{
		Phase: phase, TrialPath: trial, ProductionPath: productionPath(root),
		Version: "test", Commit: commit, Branch: branch, SessionID: "ses_1",
		PID: pid, Args: []string{"tui"},
	}); err != nil {
		t.Fatalf("saveState: %v", err)
	}
}

func stubBuildProduction(t *testing.T, fn func(ctx context.Context, rootDir string) error) {
	t.Helper()
	orig := buildProduction
	buildProduction = fn
	t.Cleanup(func() { buildProduction = orig })
}

func stubAcceptChecks(t *testing.T, fn func(ctx context.Context, rootDir string) error) {
	t.Helper()
	orig := acceptChecks
	acceptChecks = fn
	t.Cleanup(func() { acceptChecks = orig })
}

func hasNote(rep Report, key string) bool {
	for _, n := range rep.Notes {
		if n == key {
			return true
		}
	}
	return false
}

func gitStatusClean(t *testing.T, root string) bool {
	t.Helper()
	return strings.TrimSpace(gitTest(t, root, "status", "--porcelain")) == ""
}

func commitCount(t *testing.T, root, ref string) string {
	t.Helper()
	return gitTest(t, root, "rev-list", "--count", ref)
}

// ---------------------------------------------------------------- SessionID

func TestBuildWithOptionsRecordsSessionID(t *testing.T) {
	root := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{})
	stubProcessAlive(t, func(int) bool { return false })

	rep, err := BuildWithOptions(context.Background(), root, BuildOptions{SessionID: "ses_build"})
	if err != nil {
		t.Fatalf("BuildWithOptions: %v", err)
	}
	if rep.State.SessionID != "ses_build" {
		t.Errorf("SessionID = %q, ожидалось ses_build", rep.State.SessionID)
	}
	if loaded := LoadState(root); loaded.SessionID != "ses_build" {
		t.Errorf("сохранённый SessionID = %q", loaded.SessionID)
	}
	// Пустой SessionID в следующей сборке не затирает сохранённый.
	if _, err := Build(context.Background(), root); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if loaded := LoadState(root); loaded.SessionID != "ses_build" {
		t.Errorf("SessionID затёрт: %q", loaded.SessionID)
	}

	// Start передаёт SessionID в состояние.
	stubSleep(t)
	stubSpawnDetached(t, func(string, []string, string) (int, error) { return 777, nil })
	stubProcessAlive(t, func(pid int) bool { return pid == 777 })
	stubKillPID(t, func(int) error { t.Error("killPID не должен вызываться"); return nil })
	srep, serr := Start(context.Background(), root, StartOptions{SessionID: "ses_start"})
	if serr != nil {
		t.Fatalf("Start: %v", serr)
	}
	if srep.State.SessionID != "ses_start" {
		t.Errorf("Start SessionID = %q, ожидалось ses_start", srep.State.SessionID)
	}
}

// ---------------------------------------------------------------- Accept

func TestAcceptMergesPushesAndRebuilds(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseRunning, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	stubProcessAlive(t, func(int) bool { return false })
	stubNow(t, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	buildCalls := 0
	var builtInfo buildinfo.Info
	stubBuildProduction(t, func(ctx context.Context, rootDir string) error {
		buildCalls++
		// Сборка идёт после merge: Resolve обязан видеть уже main и новый коммит.
		builtInfo = buildinfo.Resolve(ctx, rootDir)
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})
	// Прогреваем кэш git-данных до Accept (ветка evolution/x, старый коммит).
	before := buildinfo.Resolve(context.Background(), root)
	if before.Branch != "evolution/x" || before.Commit == "" {
		t.Fatalf("Resolve до Accept = %+v, want branch evolution/x", before)
	}

	rep, err := Accept(context.Background(), root)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if !rep.OK || rep.Action != "accept" || rep.Phase != phaseAccepted {
		t.Errorf("report: ok=%v action=%q phase=%q", rep.OK, rep.Action, rep.Phase)
	}
	if buildCalls != 1 {
		t.Errorf("buildCalls = %d, ожидался 1", buildCalls)
	}
	if rep.State.AcceptedAt == "" || rep.State.PID != 0 || rep.State.SessionID != "ses_1" {
		t.Errorf("state: %+v", rep.State)
	}
	for _, want := range []string{"trial.note.merged", "trial.note.pushed", "trial.note.accepted"} {
		if !hasNote(rep, want) {
			t.Errorf("нет заметки %q: %v", want, rep.Notes)
		}
	}
	if hasNote(rep, "trial.note.local_merge_kept") {
		t.Errorf("неожиданная заметка local_merge_kept: %v", rep.Notes)
	}
	// main содержит изменение ветки и merge-коммит, рабочее дерево чистое.
	if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Errorf("HEAD = %q, ожидалась main", got)
	}
	if got, rerr := os.ReadFile(filepath.Join(root, "file.txt")); rerr != nil || strings.TrimSpace(string(got)) != "changed" {
		t.Errorf("file.txt = %q, err=%v", got, rerr)
	}
	if !gitStatusClean(t, root) {
		t.Error("рабочее дерево грязное после Accept")
	}
	localHead := gitTest(t, root, "rev-parse", "HEAD")
	remoteMain := gitTest(t, remote, "rev-parse", "refs/heads/main")
	if localHead != remoteMain {
		t.Errorf("remote main = %s, локальный = %s", remoteMain, localHead)
	}
	remoteBranch := gitTest(t, remote, "rev-parse", "refs/heads/evolution/x")
	if remoteBranch == "" {
		t.Error("ветка эволюции не запушена в origin")
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION V2" {
		t.Errorf("рабочий бинарник = %q, ожидался PRODUCTION V2", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseAccepted || loaded.AcceptedAt == "" {
		t.Errorf("состояние: %+v", loaded)
	}
	// Прод-инвалидация кэша buildinfo: и сборка внутри Accept, и Resolve после
	// него видят main и новый merge-коммит, хотя кэш был прогрет до Accept.
	afterAccept := buildinfo.Resolve(context.Background(), root)
	expectedHead := gitTest(t, root, "rev-parse", "--short", "HEAD")
	if afterAccept.Branch != "main" || afterAccept.Commit != expectedHead || afterAccept.Commit == before.Commit {
		t.Errorf("Resolve после Accept = %+v (ветка %q, коммит %q), want branch main, commit %s (до Accept %s)",
			afterAccept, afterAccept.Branch, afterAccept.Commit, expectedHead, before.Commit)
	}
	if builtInfo.Branch != "main" || builtInfo.Commit != expectedHead {
		t.Errorf("buildProductionBinary увидел устаревший buildinfo: %+v, want branch main, commit %s", builtInfo, expectedHead)
	}

	// Идемпотентность: повторный Accept не пересобирает и не мерджит.
	rep2, err2 := Accept(context.Background(), root)
	if err2 != nil || !rep2.OK || rep2.Phase != phaseAccepted {
		t.Fatalf("повторный Accept: ok=%v phase=%q err=%v", rep2.OK, rep2.Phase, err2)
	}
	if buildCalls != 1 {
		t.Errorf("повторный Accept вызвал сборку: buildCalls=%d", buildCalls)
	}
}

func TestAcceptNoRemoteSkipsPush(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	built := false
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		built = true
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})
	stubNow(t, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))

	rep, err := Accept(context.Background(), root)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if !rep.OK || rep.Phase != phaseAccepted {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	if !built {
		t.Error("buildProduction не вызван")
	}
	if !hasNote(rep, "trial.note.merged") || !hasNote(rep, "trial.note.no_remote") {
		t.Errorf("заметки: %v", rep.Notes)
	}
	if hasNote(rep, "trial.note.pushed") {
		t.Errorf("без remote не должно быть заметки pushed: %v", rep.Notes)
	}
	if strings.TrimSpace(gitTest(t, root, "merge-base", "--is-ancestor", "evolution/x", "main")) != "" {
		t.Error("неожиданный вывод merge-base")
	}
}

func TestAcceptAlreadyMergedNoDuplicateMerge(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	gitTest(t, root, "checkout", "main")
	gitTest(t, root, "merge", "--no-ff", "-m", "merge: evolution branch evolution/x", "evolution/x")
	before := commitCount(t, root, "HEAD")
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	built := false
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		built = true
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if !rep.OK || rep.Phase != phaseAccepted || !built {
		t.Errorf("report: ok=%v phase=%q built=%v", rep.OK, rep.Phase, built)
	}
	if !hasNote(rep, "trial.note.already_merged") || !hasNote(rep, "trial.note.no_remote") {
		t.Errorf("заметки: %v", rep.Notes)
	}
	if hasNote(rep, "trial.note.merged") {
		t.Errorf("повторный merge не должен выполняться: %v", rep.Notes)
	}
	if after := commitCount(t, root, "HEAD"); after != before {
		t.Errorf("число коммитов main изменилось: %s → %s", before, after)
	}
}

func TestAcceptDirtyTreeAborts(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	gitTest(t, root, "checkout", "main")
	before := gitTest(t, root, "rev-parse", "HEAD")
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	writeTestFile(t, filepath.Join(root, "dirty.txt"), "uncommitted\n")
	stubBuildProduction(t, func(context.Context, string) error {
		t.Error("buildProduction не должен вызываться при грязном дереве")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при грязном дереве")
	}
	if rep.OK || rep.Phase != phaseBuilt {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
	if got := gitTest(t, root, "rev-parse", "HEAD"); got != before {
		t.Errorf("HEAD изменился: %s → %s", before, got)
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
		t.Errorf("рабочий бинарник изменён: %q", got)
	}
}

func TestAcceptMergeConflictAbortsMerge(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	gitTest(t, root, "checkout", "main")
	writeTestFile(t, filepath.Join(root, "file.txt"), "main-edit\n")
	gitTest(t, root, "add", "-A")
	gitTest(t, root, "commit", "-m", "main edit")
	before := gitTest(t, root, "rev-parse", "HEAD")
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubBuildProduction(t, func(context.Context, string) error {
		t.Error("buildProduction не должен вызываться при конфликте merge")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при конфликте merge")
	}
	if rep.OK || rep.Phase != phaseBuilt || rep.ErrorDetail == "" {
		t.Errorf("report: ok=%v phase=%q err=%q", rep.OK, rep.Phase, rep.ErrorDetail)
	}
	if got := gitTest(t, root, "rev-parse", "HEAD"); got != before {
		t.Errorf("HEAD изменился после неудачного merge: %s → %s", before, got)
	}
	if !gitStatusClean(t, root) {
		t.Errorf("merge не отменён (грязное дерево):\n%s", gitTest(t, root, "status", "--porcelain"))
	}
	if got, _ := os.ReadFile(filepath.Join(root, "file.txt")); strings.TrimSpace(string(got)) != "main-edit" {
		t.Errorf("file.txt = %q, ожидалось main-edit", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

// Новый порядок: push ветки идёт ПОСЛЕ локального merge, проверок и сборки.
// При ошибке push ветки локальный merge сохранён (повторный Accept увидит
// already_merged и повторит push ветки и main), но в origin не ушло ничего.
func TestAcceptPushBranchFailureKeepsLocalMergeAndPushesNothing(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	// pre-receive отклоняет любой push, чтобы проверить, что в origin ничего не попало.
	hook := filepath.Join(remote, "hooks", "pre-receive")
	writeTestFile(t, hook, "#!/bin/sh\necho rejected-by-test >&2\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	built := false
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		built = true
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при ошибке push ветки")
	}
	if rep.OK || rep.Phase != phaseBuilt || !built {
		t.Errorf("report: ok=%v phase=%q built=%v", rep.OK, rep.Phase, built)
	}
	if !hasNote(rep, "trial.note.merged") || hasNote(rep, "trial.note.pushed") || hasNote(rep, "trial.note.local_merge_kept") {
		t.Errorf("заметки: %v", rep.Notes)
	}
	// Локальный merge сохранён.
	if cerr := exec.Command("git", "-C", root, "merge-base", "--is-ancestor", "evolution/x", "main").Run(); cerr != nil {
		t.Error("локальный merge не сохранился")
	}
	// В origin нет ни ветки, ни main.
	for _, ref := range []string{"refs/heads/main", "refs/heads/evolution/x"} {
		if out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", ref).Output(); rerr == nil && strings.TrimSpace(string(out)) != "" {
			t.Errorf("в origin появился %s = %s, хотя push отклонён", ref, strings.TrimSpace(string(out)))
		}
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

func TestAcceptPushMainFailureKeepsLocalMergeAndRetrySucceeds(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseRunning, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	stubNow(t, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	built := false
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		built = true
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})

	origGit := runGit
	runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
		if len(args) == 3 && args[0] == "push" && args[1] == "origin" && args[2] == "main" {
			return selfupdate.CmdResult{Stderr: "rejected", ExitCode: 1},
				&selfupdate.ExitError{Code: 1, Stderr: "rejected"}
		}
		return origGit(ctx, rootDir, args...)
	}
	t.Cleanup(func() { runGit = origGit })

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при ошибке push main")
	}
	// Новый порядок: сборка prod идёт ДО push, поэтому бинарник уже пересобран,
	// а в origin main не ушёл (ветка ушла: push ветки перед push main).
	if rep.OK || rep.Phase != phaseRunning || !built {
		t.Errorf("report: ok=%v phase=%q built=%v", rep.OK, rep.Phase, built)
	}
	if !hasNote(rep, "trial.note.merged") || !hasNote(rep, "trial.note.local_merge_kept") {
		t.Errorf("заметки: %v", rep.Notes)
	}
	if hasNote(rep, "trial.note.pushed") {
		t.Errorf("не должно быть заметки pushed: %v", rep.Notes)
	}
	// Локальный merge остался, состояние не изменилось, prod пересобран.
	if cerr := exec.Command("git", "-C", root, "merge-base", "--is-ancestor", "evolution/x", "main").Run(); cerr != nil {
		t.Error("локальный merge не сохранился")
	}
	if loaded := LoadState(root); loaded.Phase != phaseRunning || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION V2" {
		t.Errorf("рабочий бинарник = %q, ожидался PRODUCTION V2", got)
	}
	if _, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", "refs/heads/main").Output(); rerr == nil {
		t.Error("main ушёл в origin, хотя push main упал")
	}
	if out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", "refs/heads/evolution/x").Output(); rerr != nil || strings.TrimSpace(string(out)) == "" {
		t.Errorf("ветка evolution/x должна быть в origin до push main: out=%q err=%v", out, rerr)
	}

	// Повтор после восстановления push: ветка уже влита, main досылается, сборка идёт.
	runGit = origGit
	rep2, err2 := Accept(context.Background(), root)
	if err2 != nil {
		t.Fatalf("повторный Accept: %v", err2)
	}
	if !rep2.OK || rep2.Phase != phaseAccepted || !built {
		t.Errorf("повторный Accept: ok=%v phase=%q built=%v", rep2.OK, rep2.Phase, built)
	}
	if !hasNote(rep2, "trial.note.already_merged") || !hasNote(rep2, "trial.note.pushed") {
		t.Errorf("заметки повтора: %v", rep2.Notes)
	}
	localHead := gitTest(t, root, "rev-parse", "HEAD")
	if remoteMain := gitTest(t, remote, "rev-parse", "refs/heads/main"); remoteMain != localHead {
		t.Errorf("remote main = %s, локальный = %s", remoteMain, localHead)
	}
}

func TestAcceptNoBranchSkipsGit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	for _, branch := range []string{"", "main", "master"} {
		t.Run("branch="+branch, func(t *testing.T) {
			root := t.TempDir() // не git-репозиторий
			seedTrial(t, root, branch, phaseBuilt, 0)
			built := false
			stubBuildProduction(t, func(_ context.Context, rootDir string) error {
				built = true
				writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
				return nil
			})
			stubNow(t, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))

			rep, err := Accept(context.Background(), root)
			if err != nil {
				t.Fatalf("Accept: %v", err)
			}
			if !rep.OK || rep.Phase != phaseAccepted || !built {
				t.Errorf("report: ok=%v phase=%q built=%v", rep.OK, rep.Phase, built)
			}
			if !hasNote(rep, "trial.note.no_branch") || !hasNote(rep, "trial.note.accepted") {
				t.Errorf("заметки: %v", rep.Notes)
			}
			if loaded := LoadState(root); loaded.Phase != phaseAccepted {
				t.Errorf("состояние: %+v", loaded)
			}
		})
	}
}

func TestAcceptRequiresTrial(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	for _, phase := range []string{"", phaseNone, phaseFailed, phaseRolledBack, phaseReworked} {
		t.Run("phase="+phase, func(t *testing.T) {
			root := t.TempDir()
			if phase != "" && phase != phaseNone {
				seedTrial(t, root, "evolution/x", phase, 0)
			}
			rep, err := Accept(context.Background(), root)
			if err == nil {
				t.Fatal("Accept вернул nil-ошибку без пробного запуска")
			}
			if rep.OK {
				t.Error("OK = true без пробного запуска")
			}
		})
	}
	// Не git-репозиторий с веткой эволюции — ошибка.
	root := t.TempDir()
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	if _, err := Accept(context.Background(), root); err == nil {
		t.Error("Accept вне git-репозитория должен вернуть ошибку")
	}
}

func TestAcceptDefaultBuildProduction(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	f := setupBuildEnv(t, fakeGoOpts{})
	stubNow(t, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))

	rep, err := Accept(context.Background(), root)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if !rep.OK || rep.Phase != phaseAccepted {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "fake trial binary" {
		t.Errorf("рабочий бинарник = %q", got)
	}
	if fileExists(filepath.Join(root, "bin", expectedExeName("ares.new"))) {
		t.Error("временный bin/ares.new не удалён")
	}
	args := f.buildArgs(t)
	if !strings.Contains(strings.Join(args, " "), buildinfoPkgPath+".Version=") {
		t.Errorf("в ldflags сборки рабочего бинарника нет Version: %v", args)
	}
}

func TestAcceptBuildFailureKeepsOldProduction(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	setupBuildEnv(t, fakeGoOpts{versionFail: true})

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при провале --version")
	}
	if rep.OK || rep.Phase != phaseBuilt {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
		t.Errorf("старый рабочий бинарник изменён: %q", got)
	}
	if fileExists(filepath.Join(root, "bin", expectedExeName("ares.new"))) {
		t.Error("временный bin/ares.new не удалён после провала проверки")
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

// ---------------------------------------------------------------- Rework

func TestReworkFromTrialProcessKeepsBinary(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := t.TempDir()
	seedTrial(t, root, "evolution/x", phaseRunning, 4242)
	stubExecutable(t, func() (string, error) { return trialPath(root), nil })
	stubProcessAlive(t, func(pid int) bool { return pid == 4242 })
	stubNow(t, time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC))

	rep, err := Rework(context.Background(), root)
	if err != nil {
		t.Fatalf("Rework: %v", err)
	}
	if !rep.OK || rep.Action != "rework" || rep.Phase != phaseReworked {
		t.Errorf("report: ok=%v action=%q phase=%q", rep.OK, rep.Action, rep.Phase)
	}
	if rep.State.ReworkedAt == "" || rep.State.PID != 0 {
		t.Errorf("state: %+v", rep.State)
	}
	if rep.State.SessionID != "ses_1" || rep.State.Branch != "evolution/x" {
		t.Errorf("SessionID/Branch должны сохраниться: %+v", rep.State)
	}
	if !hasNote(rep, "trial.note.trial_kept") {
		t.Errorf("заметки: %v", rep.Notes)
	}
	if !fileExists(trialPath(root)) {
		t.Error("тестовый бинарник удалён, хотя процесс запущен из него")
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
		t.Errorf("рабочий бинарник изменён: %q", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseReworked || loaded.ReworkedAt == "" || loaded.PID != 0 {
		t.Errorf("состояние: %+v", loaded)
	}

	// Идемпотентность.
	rep2, err2 := Rework(context.Background(), root)
	if err2 != nil || !rep2.OK || rep2.Phase != phaseReworked {
		t.Fatalf("повторный Rework: ok=%v phase=%q err=%v", rep2.OK, rep2.Phase, err2)
	}
}

func TestReworkFromOtherProcessRemovesBinary(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := t.TempDir()
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubExecutable(t, func() (string, error) { return filepath.Join(root, "other", expectedExeName("ares")), nil })
	stubProcessAlive(t, func(int) bool { return false })
	stubNow(t, time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC))

	rep, err := Rework(context.Background(), root)
	if err != nil {
		t.Fatalf("Rework: %v", err)
	}
	if !rep.OK || !hasNote(rep, "trial.note.trial_removed") {
		t.Errorf("report: ok=%v notes=%v", rep.OK, rep.Notes)
	}
	if fileExists(trialPath(root)) {
		t.Error("тестовый бинарник не удалён")
	}
	if rep.State.SessionID != "ses_1" {
		t.Errorf("SessionID не сохранён: %+v", rep.State)
	}

	// Бинарника нет — заметка trial_absent, без ошибки.
	root2 := t.TempDir()
	seedTrial(t, root2, "evolution/x", phaseBuilt, 0)
	if err := os.Remove(trialPath(root2)); err != nil {
		t.Fatal(err)
	}
	rep2, err2 := Rework(context.Background(), root2)
	if err2 != nil || !hasNote(rep2, "trial.note.trial_absent") {
		t.Errorf("Rework без бинарника: ok=%v notes=%v err=%v", rep2.OK, rep2.Notes, err2)
	}
}

func TestReworkRequiresTrial(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := t.TempDir()
	if _, err := Rework(context.Background(), root); err == nil {
		t.Fatal("Rework без пробного запуска должен вернуть ошибку")
	}
	seedTrial(t, root, "evolution/x", phaseAccepted, 0)
	if _, err := Rework(context.Background(), root); err == nil {
		t.Fatal("Rework принятого запуска должен вернуть ошибку")
	}
}

// ---------------------------------------------------------------- Cleanup

func TestCleanupRemovesStaleTrialOnlyForProduction(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	for _, phase := range []string{phaseAccepted, phaseReworked, phaseRolledBack, phaseFailed} {
		t.Run("removes/"+phase, func(t *testing.T) {
			root := t.TempDir()
			seedTrial(t, root, "evolution/x", phase, 0)
			stubExecutable(t, func() (string, error) { return productionPath(root), nil })
			stubProcessAlive(t, func(int) bool { return false })

			if !Cleanup(root) {
				t.Errorf("Cleanup(%s) = false, ожидалось true", phase)
			}
			if fileExists(trialPath(root)) {
				t.Error("тестовый бинарник не удалён")
			}
			if fileExists(statePath(root)) {
				t.Error("файл состояния не удалён")
			}
			if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
				t.Errorf("рабочий бинарник изменён: %q", got)
			}
			if Cleanup(root) {
				t.Error("повторный Cleanup должен вернуть false")
			}
		})
	}

	for _, phase := range []string{phaseBuilt, phaseRunning, phaseNone, ""} {
		t.Run("keeps/"+phase, func(t *testing.T) {
			root := t.TempDir()
			if phase == phaseBuilt || phase == phaseRunning {
				seedTrial(t, root, "evolution/x", phase, 0)
			} else if err := saveState(root, State{Phase: phase}); err != nil {
				t.Fatal(err)
			}
			stubExecutable(t, func() (string, error) { return productionPath(root), nil })
			stubProcessAlive(t, func(int) bool { return false })

			if Cleanup(root) {
				t.Errorf("Cleanup(%s) = true, ожидалось false", phase)
			}
			if phase == phaseBuilt || phase == phaseRunning {
				if !fileExists(trialPath(root)) || !fileExists(statePath(root)) {
					t.Errorf("Cleanup(%s) тронул активный пробный запуск", phase)
				}
			}
		})
	}

	// Запуск из тестового бинарника — no-op даже при завершённой фазе.
	t.Run("trial_exe_noop", func(t *testing.T) {
		root := t.TempDir()
		seedTrial(t, root, "evolution/x", phaseAccepted, 0)
		stubExecutable(t, func() (string, error) { return trialPath(root), nil })
		stubProcessAlive(t, func(int) bool { return false })

		if Cleanup(root) {
			t.Error("Cleanup из тестового бинарника не должен ничего удалять")
		}
		if !fileExists(trialPath(root)) || !fileExists(statePath(root)) {
			t.Error("Cleanup из тестового бинарника удалил файлы")
		}
	})

	// Живой PID в состоянии — не трогаем.
	t.Run("alive_pid_kept", func(t *testing.T) {
		root := t.TempDir()
		seedTrial(t, root, "evolution/x", phaseAccepted, 555)
		stubExecutable(t, func() (string, error) { return productionPath(root), nil })
		stubProcessAlive(t, func(pid int) bool { return pid == 555 })

		if Cleanup(root) {
			t.Error("Cleanup не должен удалять при живом PID")
		}
		if !fileExists(trialPath(root)) || !fileExists(statePath(root)) {
			t.Error("Cleanup удалил файлы при живом PID")
		}
	})
}

// ---------------------------------------------------------------- Format

func TestFormatAcceptedAndReworked(t *testing.T) {
	root := t.TempDir()
	trial := trialPath(root)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	rep := Report{
		Action: "accept", OK: true, Phase: phaseAccepted,
		State: State{
			Phase: phaseAccepted, TrialPath: trial, ProductionPath: productionPath(root),
			SessionID: "ses_abc", Branch: "evolution/x",
			AcceptedAt: "2026-06-01T12:00:00Z",
		},
		Notes: []string{"trial.note.merged", "trial.note.accepted"},
	}
	for _, lang := range []string{"en", "ru"} {
		out := Format(rep, lang)
		for _, want := range []string{"ses_abc", "evolution/x", "2026-06-01T12:00:00Z"} {
			if !strings.Contains(out, want) {
				t.Errorf("Format(%s) не содержит %q:\n%s", lang, want, out)
			}
		}
		for _, raw := range []string{"trial.title.", "trial.phase.", "trial.field.", "trial.note."} {
			if strings.Contains(out, raw) {
				t.Errorf("Format(%s) вывел сырой ключ %q:\n%s", lang, raw, out)
			}
		}
	}
	rrep := Report{
		Action: "rework", OK: true, Phase: phaseReworked,
		State: State{
			Phase: phaseReworked, TrialPath: trial, ProductionPath: productionPath(root),
			ReworkedAt: "2026-07-08T09:10:11Z", SessionID: "ses_abc",
		},
	}
	for _, lang := range []string{"en", "ru"} {
		out := Format(rrep, lang)
		if !strings.Contains(out, "2026-07-08T09:10:11Z") {
			t.Errorf("Format(%s) rework не содержит ReworkedAt:\n%s", lang, out)
		}
		for _, raw := range []string{"trial.title.", "trial.phase.", "trial.field.", "trial.note."} {
			if strings.Contains(out, raw) {
				t.Errorf("Format(%s) rework вывел сырой ключ %q:\n%s", lang, raw, out)
			}
		}
	}
}

// ---------------------------------------------------------------- пост-ревью фиксы

func TestAcceptRejectsMovedBranch(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	// Ветка ушла вперёд после сборки пробной версии.
	gitTest(t, root, "checkout", "evolution/x")
	writeTestFile(t, filepath.Join(root, "file.txt"), "changed again\n")
	gitTest(t, root, "add", "-A")
	gitTest(t, root, "commit", "-m", "advance branch")
	moved := gitTest(t, root, "rev-parse", "HEAD")
	// Accept вызывается с HEAD на evolution/x: проверка branchMoved идёт до checkout main,
	// поэтому HEAD обязан остаться на исходной ветке.
	beforeMain := gitTest(t, root, "rev-parse", "main")
	stubBuildProduction(t, func(context.Context, string) error {
		t.Error("buildProduction не должен вызываться для изменившейся ветки")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при изменившейся ветке")
	}
	if rep.OK || rep.Phase != phaseBuilt {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	msg := err.Error()
	if !strings.Contains(msg, "moved") || !strings.Contains(msg, "evolution/x") || !strings.Contains(msg, moved) {
		t.Errorf("ошибка не содержит деталей branchMoved: %q", msg)
	}
	if rep.ErrorDetail != msg {
		t.Errorf("ErrorDetail = %q, err = %q", rep.ErrorDetail, msg)
	}
	if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "evolution/x" {
		t.Errorf("HEAD = %q, want evolution/x (исходная ветка)", got)
	}
	if got := gitTest(t, root, "rev-parse", "main"); got != beforeMain {
		t.Errorf("main изменился: %s → %s", beforeMain, got)
	}
	if !gitStatusClean(t, root) {
		t.Errorf("рабочее дерево грязное:\n%s", gitTest(t, root, "status", "--porcelain"))
	}
	// Ветка не влита в main.
	if cerr := exec.Command("git", "-C", root, "merge-base", "--is-ancestor", "evolution/x", "main").Run(); cerr == nil {
		t.Error("ветка влита, хотя должна быть отклонена")
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

// Ошибка после успешного checkout main (already_merged-проверки, сборка, push)
// возвращает HEAD на исходную ветку без сброса main; ошибка возврата ветки не
// маскирует исходную ошибку.
func TestAcceptRestoresBranchOnErrorAfterCheckout(t *testing.T) {
	t.Setenv("ARES_LANG", "en")

	// alreadyMergedRepo: main уже содержит merge-коммит ветки evolution/x, HEAD снова на evolution/x.
	alreadyMergedRepo := func(t *testing.T) (root, mainSHA string) {
		t.Helper()
		root = initRepoWithEvolution(t)
		gitTest(t, root, "checkout", "main")
		gitTest(t, root, "merge", "--no-ff", "-m", "merge: evolution branch evolution/x", "evolution/x")
		gitTest(t, root, "checkout", "evolution/x")
		seedTrial(t, root, "evolution/x", phaseBuilt, 0)
		return root, gitTest(t, root, "rev-parse", "main")
	}
	assertRestored := func(t *testing.T, root, mainSHA string) {
		t.Helper()
		if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "evolution/x" {
			t.Errorf("HEAD = %q, want evolution/x (исходная ветка)", got)
		}
		if got := gitTest(t, root, "rev-parse", "main"); got != mainSHA {
			t.Errorf("main изменился: %s → %s", mainSHA, got)
		}
		if !gitStatusClean(t, root) {
			t.Errorf("рабочее дерево грязное:\n%s", gitTest(t, root, "status", "--porcelain"))
		}
		if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
			t.Errorf("состояние изменилось: %+v", loaded)
		}
	}

	t.Run("checks error", func(t *testing.T) {
		root, mainSHA := alreadyMergedRepo(t)
		stubAcceptChecks(t, func(context.Context, string) error {
			return errors.New("accept checks failed: checks-boom")
		})
		stubBuildProduction(t, func(context.Context, string) error {
			t.Error("buildProduction не должен вызываться при красных проверках")
			return nil
		})
		rep, err := Accept(context.Background(), root)
		if err == nil || rep.OK {
			t.Fatalf("Accept при красных проверках: ok=%v err=%v", rep.OK, err)
		}
		if !strings.Contains(err.Error(), "checks-boom") {
			t.Errorf("ошибка не содержит деталей проверок: %q", err.Error())
		}
		assertRestored(t, root, mainSHA)
	})

	t.Run("build error", func(t *testing.T) {
		root, mainSHA := alreadyMergedRepo(t)
		stubAcceptChecks(t, func(context.Context, string) error { return nil })
		stubBuildProduction(t, func(context.Context, string) error {
			return errors.New("build boom")
		})
		rep, err := Accept(context.Background(), root)
		if err == nil || rep.OK {
			t.Fatalf("Accept при ошибке сборки: ok=%v err=%v", rep.OK, err)
		}
		if !strings.Contains(err.Error(), "build boom") {
			t.Errorf("ошибка не содержит деталей сборки: %q", err.Error())
		}
		assertRestored(t, root, mainSHA)
	})

	t.Run("restore failure does not mask original error", func(t *testing.T) {
		root, mainSHA := alreadyMergedRepo(t)
		stubAcceptChecks(t, func(context.Context, string) error {
			return errors.New("accept checks failed: checks-boom")
		})
		stubBuildProduction(t, func(context.Context, string) error {
			t.Error("buildProduction не должен вызываться при красных проверках")
			return nil
		})
		origGit := runGit
		runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
			if len(args) == 2 && args[0] == "checkout" && args[1] == "evolution/x" {
				return selfupdate.CmdResult{Stderr: "fatal: restore-detail", ExitCode: 1},
					&selfupdate.ExitError{Code: 1, Stderr: "fatal: restore-detail"}
			}
			return origGit(ctx, rootDir, args...)
		}
		t.Cleanup(func() { runGit = origGit })

		rep, err := Accept(context.Background(), root)
		if err == nil || rep.OK {
			t.Fatalf("Accept: ok=%v err=%v", rep.OK, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "checks-boom") {
			t.Errorf("ошибка потеряла исходную причину (проверки): %q", msg)
		}
		if !strings.Contains(msg, "failed to restore branch") || !strings.Contains(msg, "restore-detail") {
			t.Errorf("ошибка не содержит деталей восстановления ветки: %q", msg)
		}
		// Ветку вернуть не удалось — HEAD остался на main, main не сброшен.
		if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
			t.Errorf("HEAD = %q, want main (восстановление ветки провалилось)", got)
		}
		if got := gitTest(t, root, "rev-parse", "main"); got != mainSHA {
			t.Errorf("main изменился: %s → %s", mainSHA, got)
		}
		if !gitStatusClean(t, root) {
			t.Errorf("рабочее дерево грязное:\n%s", gitTest(t, root, "status", "--porcelain"))
		}
	})
}

func TestAcceptAlreadyMergedIgnoresStaleCommit(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	gitTest(t, root, "checkout", "main")
	gitTest(t, root, "merge", "--no-ff", "-m", "merge: evolution branch evolution/x", "evolution/x")
	seedTrialWithCommit(t, root, "evolution/x", phaseBuilt, 0, "deadbeefdeadbeef")
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	built := false
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		built = true
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err != nil {
		t.Fatalf("Accept уже влитой ветки: %v", err)
	}
	if !rep.OK || !built || !hasNote(rep, "trial.note.already_merged") {
		t.Errorf("report: ok=%v built=%v notes=%v", rep.OK, built, rep.Notes)
	}
}

func TestAcceptGitErrorMasksURLUserinfo(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	gitTest(t, root, "remote", "add", "origin", initBareRemote(t))
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	origGit := runGit
	runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
		if len(args) == 3 && args[0] == "push" && args[1] == "origin" && args[2] == "evolution/x" {
			const line = "fatal: unable to access 'https://alice:s3cret@example.com/ares.git/': Could not resolve host"
			return selfupdate.CmdResult{Stderr: line, ExitCode: 128}, errors.New("exit status 128")
		}
		return origGit(ctx, rootDir, args...)
	}
	t.Cleanup(func() { runGit = origGit })
	// Сборка prod идёт до push; здесь проверяется только маскировка секретов в ошибке push.
	stubBuildProduction(t, func(context.Context, string) error { return nil })

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при ошибке push")
	}
	for _, text := range []string{err.Error(), rep.ErrorDetail} {
		if strings.Contains(text, "s3cret") || strings.Contains(text, "alice:") {
			t.Errorf("секрет не замаскирован: %q", text)
		}
		if !strings.Contains(text, "***@") {
			t.Errorf("нет маскированного URL: %q", text)
		}
	}
}

func TestAcceptIsAncestorErrorIncludesStderr(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	origGit := runGit
	runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
		if len(args) > 0 && args[0] == "merge-base" {
			return selfupdate.CmdResult{Stderr: "fatal: detail-from-stderr", ExitCode: 128}, errors.New("exit status 128")
		}
		return origGit(ctx, rootDir, args...)
	}
	t.Cleanup(func() { runGit = origGit })

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при ошибке merge-base")
	}
	if !strings.Contains(err.Error(), "git merge-base --is-ancestor failed") || !strings.Contains(err.Error(), "fatal: detail-from-stderr") {
		t.Errorf("ошибка не содержит stderr merge-base: %q", err.Error())
	}
	if rep.OK {
		t.Error("OK = true при ошибке merge-base")
	}
}

func TestAcceptGitHelperErrorsPropagate(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Run("current branch", func(t *testing.T) {
		root := initRepoWithEvolution(t)
		seedTrial(t, root, "evolution/x", phaseBuilt, 0)
		origGit := runGit
		runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
			if len(args) == 3 && args[0] == "rev-parse" && args[1] == "--abbrev-ref" && args[2] == "HEAD" {
				return selfupdate.CmdResult{Stderr: "fatal: head-detail", ExitCode: 128},
					&selfupdate.ExitError{Code: 128, Stderr: "fatal: head-detail"}
			}
			return origGit(ctx, rootDir, args...)
		}
		t.Cleanup(func() { runGit = origGit })
		stubBuildProduction(t, func(context.Context, string) error {
			t.Error("buildProduction не должен вызываться")
			return nil
		})

		rep, err := Accept(context.Background(), root)
		if err == nil {
			t.Fatal("Accept вернул nil-ошибку при ошибке rev-parse HEAD")
		}
		if !strings.Contains(err.Error(), "rev-parse --abbrev-ref HEAD failed") || !strings.Contains(err.Error(), "fatal: head-detail") {
			t.Errorf("ошибка не содержит деталей: %q", err.Error())
		}
		if rep.OK {
			t.Error("OK = true")
		}
	})
	t.Run("remote list", func(t *testing.T) {
		root := initRepoWithEvolution(t)
		seedTrial(t, root, "evolution/x", phaseBuilt, 0)
		origGit := runGit
		runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
			if len(args) == 1 && args[0] == "remote" {
				return selfupdate.CmdResult{Stderr: "fatal: remote-detail", ExitCode: 128},
					&selfupdate.ExitError{Code: 128, Stderr: "fatal: remote-detail"}
			}
			return origGit(ctx, rootDir, args...)
		}
		t.Cleanup(func() { runGit = origGit })
		stubBuildProduction(t, func(context.Context, string) error {
			t.Error("buildProduction не должен вызываться")
			return nil
		})

		rep, err := Accept(context.Background(), root)
		if err == nil {
			t.Fatal("Accept вернул nil-ошибку при ошибке git remote")
		}
		if !strings.Contains(err.Error(), "git remote failed") || !strings.Contains(err.Error(), "fatal: remote-detail") {
			t.Errorf("ошибка не содержит деталей: %q", err.Error())
		}
		if rep.OK || hasNote(rep, "trial.note.no_remote") {
			t.Errorf("ошибка remote не должна трактоваться как отсутствие remote: ok=%v notes=%v", rep.OK, rep.Notes)
		}
	})
}

// Красные acceptChecks откатывают незакоммиченный merge, не коммитят, не пушат
// и не собирают prod; HEAD возвращается на исходную ветку.
func TestAcceptRedChecksAbortMergeAndPushNothing(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	beforeMain := gitTest(t, root, "rev-parse", "main")
	buildCalls := 0
	stubBuildProduction(t, func(context.Context, string) error {
		buildCalls++
		return nil
	})
	checksCalls := 0
	stubAcceptChecks(t, func(_ context.Context, rootDir string) error {
		checksCalls++
		// Проверки идут на смерженном, но ещё не закоммиченном дереве.
		if out, _ := exec.Command("git", "-C", rootDir, "rev-parse", "-q", "--verify", "MERGE_HEAD").Output(); strings.TrimSpace(string(out)) == "" {
			t.Error("acceptChecks вызваны без MERGE_HEAD (должны идти до merge-коммита)")
		}
		if data, err := os.ReadFile(filepath.Join(rootDir, "file.txt")); err != nil || strings.TrimSpace(string(data)) != "changed" {
			t.Errorf("acceptChecks вызваны не на смерженном дереве: file.txt=%q err=%v", data, err)
		}
		// Портим tracked-файл: откат обязан вернуть рабочее дерево в чистое состояние.
		writeTestFile(t, filepath.Join(rootDir, "file.txt"), "dirty during checks\n")
		return errors.New("accept checks failed: boom")
	})

	rep, err := Accept(context.Background(), root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при красных проверках")
	}
	if rep.OK || rep.Phase != phaseBuilt {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	if checksCalls != 1 || buildCalls != 0 {
		t.Errorf("checksCalls=%d buildCalls=%d, want 1/0", checksCalls, buildCalls)
	}
	if got := gitTest(t, root, "rev-parse", "main"); got != beforeMain {
		t.Errorf("main изменился: %s → %s", beforeMain, got)
	}
	if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "evolution/x" {
		t.Errorf("HEAD после отката = %q, want evolution/x (исходная ветка)", got)
	}
	if !gitStatusClean(t, root) {
		t.Errorf("рабочее дерево грязное после отката:\n%s", gitTest(t, root, "status", "--porcelain"))
	}
	if out, merr := exec.Command("git", "-C", root, "rev-parse", "-q", "--verify", "MERGE_HEAD").Output(); merr == nil && strings.TrimSpace(string(out)) != "" {
		t.Errorf("MERGE_HEAD остался после отката: %q", out)
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/evolution/x"} {
		if out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", ref).Output(); rerr == nil && strings.TrimSpace(string(out)) != "" {
			t.Errorf("в origin появился %s = %s при красных проверках", ref, strings.TrimSpace(string(out)))
		}
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
		t.Errorf("рабочий бинарник изменён: %q", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

// Отказ после merge (красные acceptChecks): merge откатывается (reset --hard main),
// а ошибка возврата исходной ветки не маскирует исходную — добавляется к ней.
func TestAcceptAfterMergeRestoreFailureDoesNotMaskOriginalError(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	beforeMain := gitTest(t, root, "rev-parse", "main")
	buildCalls := 0
	stubBuildProduction(t, func(context.Context, string) error {
		buildCalls++
		return nil
	})
	stubAcceptChecks(t, func(context.Context, string) error {
		return errors.New("accept checks failed: checks-boom")
	})
	origGit := runGit
	runGit = func(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
		if len(args) == 2 && args[0] == "checkout" && args[1] == "evolution/x" {
			return selfupdate.CmdResult{Stderr: "fatal: restore-detail", ExitCode: 1},
				&selfupdate.ExitError{Code: 1, Stderr: "fatal: restore-detail"}
		}
		return origGit(ctx, rootDir, args...)
	}
	t.Cleanup(func() { runGit = origGit })

	rep, err := Accept(context.Background(), root)
	if err == nil || rep.OK {
		t.Fatalf("Accept: ok=%v err=%v", rep.OK, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "checks-boom") {
		t.Errorf("ошибка потеряла исходную причину (проверки): %q", msg)
	}
	if !strings.Contains(msg, "failed to restore branch") || !strings.Contains(msg, "restore-detail") {
		t.Errorf("ошибка не содержит деталей восстановления ветки: %q", msg)
	}
	if buildCalls != 0 {
		t.Errorf("buildCalls=%d, want 0", buildCalls)
	}
	// reset прошёл, но вернуть ветку не удалось: main сброшен, HEAD остался на main.
	if got := gitTest(t, root, "rev-parse", "main"); got != beforeMain {
		t.Errorf("main не сброшен к исходному: %s → %s", beforeMain, got)
	}
	if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Errorf("HEAD = %q, want main (восстановление ветки провалилось)", got)
	}
	if !gitStatusClean(t, root) {
		t.Errorf("рабочее дерево грязное:\n%s", gitTest(t, root, "status", "--porcelain"))
	}
}

// Проверки и сборка prod выполняются ДО push: на момент обоих вызовов remote main
// ещё старый; при ошибке сборки в origin не уходит ни main, ни ветка.
func TestAcceptChecksAndBuildRunBeforePush(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	beforeMain := gitTest(t, root, "rev-parse", "main")
	remoteMainIsOld := func(stage string) {
		out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", "refs/heads/main").Output()
		got := strings.TrimSpace(string(out))
		if rerr == nil && got != "" && got != beforeMain {
			t.Errorf("%s: remote main уже обновлён (%s), а push должен идти после", stage, got)
		}
	}
	checksCalls, buildCalls := 0, 0
	stubAcceptChecks(t, func(context.Context, string) error {
		checksCalls++
		remoteMainIsOld("acceptChecks")
		return nil
	})
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		buildCalls++
		remoteMainIsOld("buildProduction")
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if !rep.OK || rep.Phase != phaseAccepted || checksCalls != 1 || buildCalls != 1 {
		t.Errorf("report: ok=%v phase=%q checks=%d build=%d", rep.OK, rep.Phase, checksCalls, buildCalls)
	}
	for _, want := range []string{"trial.note.merged", "trial.note.pushed", "trial.note.accepted"} {
		if !hasNote(rep, want) {
			t.Errorf("нет заметки %q: %v", want, rep.Notes)
		}
	}
	localHead := gitTest(t, root, "rev-parse", "HEAD")
	if got := gitTest(t, remote, "rev-parse", "refs/heads/main"); got != localHead {
		t.Errorf("remote main = %s, локальный = %s", got, localHead)
	}
	if got := gitTest(t, remote, "rev-parse", "refs/heads/evolution/x"); got == "" {
		t.Error("ветка evolution/x не запушена")
	}

	t.Run("build failure leaves origin untouched", func(t *testing.T) {
		root2 := initRepoWithEvolution(t)
		remote2 := initBareRemote(t)
		gitTest(t, root2, "remote", "add", "origin", remote2)
		seedTrial(t, root2, "evolution/x", phaseBuilt, 0)
		beforeMain2 := gitTest(t, root2, "rev-parse", "main")
		stubBuildProduction(t, func(context.Context, string) error { return errors.New("build boom") })

		rep2, err2 := Accept(context.Background(), root2)
		if err2 == nil || rep2.OK {
			t.Fatalf("Accept при ошибке сборки: ok=%v err=%v", rep2.OK, err2)
		}
		if hasNote(rep2, "trial.note.pushed") {
			t.Errorf("не должно быть заметки pushed: %v", rep2.Notes)
		}
		if got := gitTest(t, root2, "rev-parse", "main"); got == beforeMain2 {
			t.Error("main должен содержать локальный merge-коммит")
		}
		for _, ref := range []string{"refs/heads/main", "refs/heads/evolution/x"} {
			if out, rerr := exec.Command("git", "--git-dir", remote2, "rev-parse", "--verify", "--quiet", ref).Output(); rerr == nil && strings.TrimSpace(string(out)) != "" {
				t.Errorf("в origin ушёл %s до успешной сборки: %s", ref, strings.TrimSpace(string(out)))
			}
		}
		if got, _ := os.ReadFile(productionPath(root2)); string(got) != "PRODUCTION OLD" {
			t.Errorf("рабочий бинарник изменён: %q", got)
		}
		if loaded := LoadState(root2); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
			t.Errorf("состояние изменилось: %+v", loaded)
		}
	})
}

// no_branch (ветка пуста/main/master): грязное дерево отклоняется до проверок и сборки;
// при чистом дереве и красных проверках сборка prod не запускается.
func TestAcceptNoBranchRequiresCleanTreeAndChecks(t *testing.T) {
	t.Setenv("ARES_LANG", "en")

	root := initRepoWithEvolution(t)
	gitTest(t, root, "checkout", "main")
	seedTrial(t, root, "main", phaseBuilt, 0)
	writeTestFile(t, filepath.Join(root, "dirty.txt"), "uncommitted\n")
	checksCalls, buildCalls := 0, 0
	stubAcceptChecks(t, func(context.Context, string) error { checksCalls++; return nil })
	stubBuildProduction(t, func(context.Context, string) error { buildCalls++; return nil })

	rep, err := Accept(context.Background(), root)
	if err == nil || rep.OK {
		t.Fatalf("грязное дерево no_branch: ok=%v err=%v", rep.OK, err)
	}
	if !strings.Contains(err.Error(), "dirty") {
		t.Errorf("ожидалась ошибка dirty: %q", err.Error())
	}
	if checksCalls != 0 || buildCalls != 0 {
		t.Errorf("при грязном дереве checks=%d build=%d, want 0/0", checksCalls, buildCalls)
	}

	root2 := initRepoWithEvolution(t)
	gitTest(t, root2, "checkout", "main")
	seedTrial(t, root2, "main", phaseBuilt, 0)
	checksCalls, buildCalls = 0, 0
	stubAcceptChecks(t, func(context.Context, string) error {
		checksCalls++
		return errors.New("accept checks failed: boom")
	})
	stubBuildProduction(t, func(context.Context, string) error {
		buildCalls++
		return nil
	})

	rep2, err2 := Accept(context.Background(), root2)
	if err2 == nil || rep2.OK || rep2.Phase != phaseBuilt {
		t.Fatalf("красные проверки no_branch: ok=%v phase=%q err=%v", rep2.OK, rep2.Phase, err2)
	}
	if checksCalls != 1 || buildCalls != 0 {
		t.Errorf("checks=%d build=%d, want 1/0", checksCalls, buildCalls)
	}
	if got, _ := os.ReadFile(productionPath(root2)); string(got) != "PRODUCTION OLD" {
		t.Errorf("рабочий бинарник изменён: %q", got)
	}

	// Чистое дерево и зелёные проверки: no_branch принимается без git merge/push.
	root3 := initRepoWithEvolution(t)
	gitTest(t, root3, "checkout", "main")
	seedTrial(t, root3, "main", phaseBuilt, 0)
	checksCalls, buildCalls = 0, 0
	stubAcceptChecks(t, func(context.Context, string) error { checksCalls++; return nil })
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		buildCalls++
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})
	rep3, err3 := Accept(context.Background(), root3)
	if err3 != nil || !rep3.OK || rep3.Phase != phaseAccepted || checksCalls != 1 || buildCalls != 1 {
		t.Errorf("чистый no_branch: ok=%v phase=%q checks=%d build=%d err=%v", rep3.OK, rep3.Phase, checksCalls, buildCalls, err3)
	}
	if !hasNote(rep3, "trial.note.no_branch") || !hasNote(rep3, "trial.note.accepted") {
		t.Errorf("заметки: %v", rep3.Notes)
	}
}

// Отмена внешнего ctx во время acceptChecks (стаб отменяет ctx и пачкает tracked-файл):
// откат обязан пройти с НЕзависимым от отмены контекстом и вернуть main/ветку/чистое дерево.
func TestAcceptRollbackWorksWithCanceledContext(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	beforeMain := gitTest(t, root, "rev-parse", "main")
	// Отменённый контекст не должен выполнять git-операции (как exec.CommandContext:
	// Start сразу возвращает context.Canceled) — иначе на быстром git гонка с taskkill
	// маскирует отсутствие fresh-контекста у отката.
	origGit := runGit
	runGit = func(gctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
		if gerr := gctx.Err(); gerr != nil {
			return selfupdate.CmdResult{}, gerr
		}
		return origGit(gctx, rootDir, args...)
	}
	t.Cleanup(func() { runGit = origGit })
	buildCalls := 0
	stubBuildProduction(t, func(context.Context, string) error {
		buildCalls++
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checksCalls := 0
	stubAcceptChecks(t, func(_ context.Context, rootDir string) error {
		checksCalls++
		cancel()
		writeTestFile(t, filepath.Join(rootDir, "file.txt"), "dirty during canceled checks\n")
		return nil
	})

	rep, err := Accept(ctx, root)
	if err == nil {
		t.Fatal("Accept вернул nil-ошибку при отменённом ctx после проверок")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("ошибка = %v, want context.Canceled", err)
	}
	if rep.OK || rep.Phase != phaseBuilt {
		t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
	}
	if checksCalls != 1 || buildCalls != 0 {
		t.Errorf("checksCalls=%d buildCalls=%d, want 1/0", checksCalls, buildCalls)
	}
	if got := gitTest(t, root, "rev-parse", "main"); got != beforeMain {
		t.Errorf("main изменился: %s → %s", beforeMain, got)
	}
	if got := gitTest(t, root, "rev-parse", "--abbrev-ref", "HEAD"); got != "evolution/x" {
		t.Errorf("HEAD после отката = %q, want evolution/x (исходная ветка)", got)
	}
	if !gitStatusClean(t, root) {
		t.Errorf("рабочее дерево грязное после отката:\n%s", gitTest(t, root, "status", "--porcelain"))
	}
	if out, merr := exec.Command("git", "-C", root, "rev-parse", "-q", "--verify", "MERGE_HEAD").Output(); merr == nil && strings.TrimSpace(string(out)) != "" {
		t.Errorf("MERGE_HEAD остался после отката: %q", out)
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/evolution/x"} {
		if out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", ref).Output(); rerr == nil && strings.TrimSpace(string(out)) != "" {
			t.Errorf("в origin появился %s = %s при отмене", ref, strings.TrimSpace(string(out)))
		}
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
		t.Errorf("рабочий бинарник изменён: %q", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

// already_merged: красные проверки не пускают локальный main в origin и не собирают prod.
func TestAcceptAlreadyMergedRedChecksDoNotPush(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	// Локально ветка уже влита в main, но в origin не запушено ничего.
	gitTest(t, root, "checkout", "main")
	gitTest(t, root, "merge", "--no-ff", "-m", "merge: evolution branch evolution/x", "evolution/x")
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	localMain := gitTest(t, root, "rev-parse", "main")
	buildCalls, checksCalls := 0, 0
	stubBuildProduction(t, func(context.Context, string) error { buildCalls++; return nil })
	stubAcceptChecks(t, func(context.Context, string) error {
		checksCalls++
		return errors.New("accept checks failed: boom")
	})

	rep, err := Accept(context.Background(), root)
	if err == nil || rep.OK {
		t.Fatalf("Accept при красных проверках already_merged: ok=%v err=%v", rep.OK, err)
	}
	if checksCalls != 1 || buildCalls != 0 {
		t.Errorf("checksCalls=%d buildCalls=%d, want 1/0", checksCalls, buildCalls)
	}
	if !hasNote(rep, "trial.note.already_merged") || hasNote(rep, "trial.note.pushed") {
		t.Errorf("заметки: %v", rep.Notes)
	}
	if got := gitTest(t, root, "rev-parse", "main"); got != localMain {
		t.Errorf("локальный main изменён: %s → %s", localMain, got)
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/evolution/x"} {
		if out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", ref).Output(); rerr == nil && strings.TrimSpace(string(out)) != "" {
			t.Errorf("в origin ушёл %s = %s при красных проверках", ref, strings.TrimSpace(string(out)))
		}
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
		t.Errorf("рабочий бинарник изменён: %q", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
		t.Errorf("состояние изменилось: %+v", loaded)
	}
}

// Повтор после ошибки buildProduction: already_merged заново прогоняет проверки,
// пересобирает prod и пушит ветку и main.
func TestAcceptRetryAfterBuildFailureRunsChecksAndPushes(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	remote := initBareRemote(t)
	gitTest(t, root, "remote", "add", "origin", remote)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	beforeMain := gitTest(t, root, "rev-parse", "main")
	checksCalls, buildCalls := 0, 0
	stubAcceptChecks(t, func(context.Context, string) error {
		checksCalls++
		return nil
	})
	stubBuildProduction(t, func(_ context.Context, rootDir string) error {
		buildCalls++
		if buildCalls == 1 {
			return errors.New("build boom")
		}
		writeTestFile(t, productionPath(rootDir), "PRODUCTION V2")
		return nil
	})

	rep, err := Accept(context.Background(), root)
	if err == nil || rep.OK {
		t.Fatalf("первый Accept при ошибке сборки: ok=%v err=%v", rep.OK, err)
	}
	if checksCalls != 1 || buildCalls != 1 {
		t.Errorf("после ошибки сборки: checks=%d build=%d, want 1/1", checksCalls, buildCalls)
	}
	if got := gitTest(t, root, "rev-parse", "main"); got == beforeMain {
		t.Error("main должен содержать локальный merge-коммит")
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/evolution/x"} {
		if out, rerr := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", ref).Output(); rerr == nil && strings.TrimSpace(string(out)) != "" {
			t.Errorf("в origin ушёл %s до успешной сборки: %s", ref, strings.TrimSpace(string(out)))
		}
	}

	rep2, err2 := Accept(context.Background(), root)
	if err2 != nil {
		t.Fatalf("повторный Accept: %v", err2)
	}
	if !rep2.OK || rep2.Phase != phaseAccepted {
		t.Errorf("повторный Accept: ok=%v phase=%q", rep2.OK, rep2.Phase)
	}
	if checksCalls != 2 || buildCalls != 2 {
		t.Errorf("после повтора: checks=%d build=%d, want 2/2", checksCalls, buildCalls)
	}
	if !hasNote(rep2, "trial.note.already_merged") || !hasNote(rep2, "trial.note.pushed") {
		t.Errorf("заметки повтора: %v", rep2.Notes)
	}
	localMain := gitTest(t, root, "rev-parse", "main")
	localBranch := gitTest(t, root, "rev-parse", "refs/heads/evolution/x")
	if got := gitTest(t, remote, "rev-parse", "refs/heads/main"); got != localMain {
		t.Errorf("remote main = %s, локальный = %s", got, localMain)
	}
	if got := gitTest(t, remote, "rev-parse", "refs/heads/evolution/x"); got != localBranch {
		t.Errorf("remote evolution/x = %s, локальный = %s", got, localBranch)
	}
	if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION V2" {
		t.Errorf("рабочий бинарник = %q, want PRODUCTION V2", got)
	}
	if loaded := LoadState(root); loaded.Phase != phaseAccepted || loaded.AcceptedAt == "" {
		t.Errorf("состояние: %+v", loaded)
	}
}

func TestRunAcceptChecksRunsBuildVetTest(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := t.TempDir()
	stubGoBinary(t, func() string { return "go" })
	var got []string
	stubRunProcess(t, func(_ context.Context, name string, args []string, cwd string, _ time.Duration) (selfupdate.CmdResult, error) {
		if name != "go" || cwd != root {
			t.Errorf("name=%q cwd=%q", name, cwd)
		}
		got = append(got, strings.Join(args, " "))
		return selfupdate.CmdResult{}, nil
	})
	if err := runAcceptChecks(context.Background(), root); err != nil {
		t.Fatalf("runAcceptChecks: %v", err)
	}
	if strings.Join(got, "|") != "build ./...|vet ./...|test ./..." {
		t.Errorf("порядок проверок = %v", got)
	}

	// Fail-fast на vet: test не запускается, вывод маскируется, ошибка локализована.
	got = nil
	stubRunProcess(t, func(_ context.Context, _ string, args []string, _ string, _ time.Duration) (selfupdate.CmdResult, error) {
		got = append(got, strings.Join(args, " "))
		if len(args) > 0 && args[0] == "vet" {
			return selfupdate.CmdResult{Stderr: "vet failed: https://alice:s3cret@example.com/x", ExitCode: 1}, errors.New("exit status 1")
		}
		return selfupdate.CmdResult{}, nil
	})
	err := runAcceptChecks(context.Background(), root)
	if err == nil || !strings.Contains(err.Error(), "accept checks failed") || !strings.Contains(err.Error(), "vet") {
		t.Fatalf("ошибка проверок = %v", err)
	}
	if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "alice:") {
		t.Errorf("секрет в ошибке проверок не замаскирован: %q", err.Error())
	}
	if strings.Join(got, "|") != "build ./...|vet ./..." {
		t.Errorf("после падения vet проверки продолжились: %v", got)
	}

	stubGoBinary(t, func() string { return "" })
	if err := runAcceptChecks(context.Background(), root); err == nil || !strings.Contains(err.Error(), "accept checks failed") {
		t.Errorf("без go должна быть ошибка проверок: %v", err)
	}
}

func TestBuildResetsStaleCompletionTimestamps(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	stale := State{
		Phase: phaseAccepted, AcceptedAt: "2026-01-01T00:00:00Z",
		ReworkedAt: "2026-01-02T00:00:00Z", RolledBackAt: "2026-01-03T00:00:00Z",
	}

	root := t.TempDir()
	if err := saveState(root, stale); err != nil {
		t.Fatal(err)
	}
	setupBuildEnv(t, fakeGoOpts{})
	stubProcessAlive(t, func(int) bool { return false })
	rep, err := Build(context.Background(), root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if rep.Phase != phaseBuilt {
		t.Fatalf("Phase = %q", rep.Phase)
	}
	loaded := LoadState(root)
	if loaded.AcceptedAt != "" || loaded.ReworkedAt != "" || loaded.RolledBackAt != "" {
		t.Errorf("старые метки не сброшены при phase=built: %+v", loaded)
	}

	root2 := t.TempDir()
	if err := saveState(root2, stale); err != nil {
		t.Fatal(err)
	}
	setupBuildEnv(t, fakeGoOpts{buildRes: selfupdate.CmdResult{Stderr: "boom", ExitCode: 1}, buildErr: errors.New("exit status 1")})
	if rep2, err2 := Build(context.Background(), root2); err2 == nil || rep2.Phase != phaseFailed {
		t.Fatalf("ожидался провал Build: phase=%q err=%v", rep2.Phase, err2)
	}
	loaded2 := LoadState(root2)
	if loaded2.Phase != phaseFailed {
		t.Errorf("Phase = %q", loaded2.Phase)
	}
	if loaded2.AcceptedAt != "" || loaded2.ReworkedAt != "" || loaded2.RolledBackAt != "" {
		t.Errorf("старые метки не сброшены при phase=failed: %+v", loaded2)
	}
}
