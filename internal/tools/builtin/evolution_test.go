package builtin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/buildinfo"
)

func TestSelfBranchTool(t *testing.T) {
	t.Parallel()
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	tctx.Role = "worker"
	branchTool := findTool(t, SelfTools(), "self_branch")
	ctx := context.Background()

	out, err := branchTool.Execute(ctx, map[string]any{"action": "current"}, tctx)
	if err != nil || !strings.Contains(out, "main") {
		t.Fatalf("current = %q, %v", out, err)
	}
	out, err = branchTool.Execute(ctx, map[string]any{"action": "list"}, tctx)
	if err != nil || !strings.Contains(out, "main") {
		t.Fatalf("list = %q, %v", out, err)
	}

	// create с явным именем
	if out, err = branchTool.Execute(ctx, map[string]any{"action": "create", "name": "evolution/test-1"}, tctx); err != nil {
		t.Fatalf("create: %v", err)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/test-1" {
		t.Errorf("после create ветка = %q", cur)
	}
	// create без name — ошибка, ветка не меняется
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "create"}, tctx); err == nil || !strings.Contains(err.Error(), "name") {
		t.Errorf("create без name должен быть ошибкой: %v", err)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/test-1" {
		t.Errorf("ветка изменилась после ошибки create: %q", cur)
	}
	// create без префикса evolution/ — префикс добавляется автоматически
	out, err = branchTool.Execute(ctx, map[string]any{"action": "create", "name": "short-feature"}, tctx)
	if err != nil {
		t.Fatalf("create short-feature: %v", err)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/short-feature" {
		t.Errorf("ветка после create short-feature = %q (%s)", cur, out)
	}
	// имя со слэшем, но без evolution/ — тоже получает префикс
	out, err = branchTool.Execute(ctx, map[string]any{"action": "create", "name": "foo/bar"}, tctx)
	if err != nil {
		t.Fatalf("create foo/bar: %v", err)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/foo/bar" {
		t.Errorf("ветка после create foo/bar = %q (%s)", cur, out)
	}
	// switch обратно
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "switch", "name": "main"}, tctx); err != nil {
		t.Fatalf("switch: %v", err)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "main" {
		t.Errorf("после switch ветка = %q", cur)
	}
	// ошибки
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "switch", "name": "nope"}, tctx); err == nil {
		t.Error("switch в несуществующую должен быть ошибкой")
	}
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "switch"}, tctx); err == nil {
		t.Error("switch без name должен быть ошибкой")
	}
	for _, bad := range []string{"bad name", "a..b", ".hidden", "a/b c", "../x"} {
		if _, err = branchTool.Execute(ctx, map[string]any{"action": "create", "name": bad}, tctx); err == nil {
			t.Errorf("create с именем %q должен быть ошибкой", bad)
		}
	}
	// имя без / маппится на evolution/test-1, которая уже существует
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "create", "name": "test-1"}, tctx); err == nil {
		t.Error("create существующей ветки должен быть ошибкой")
	}
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "explode"}, tctx); err == nil {
		t.Error("неизвестное действие должно быть ошибкой")
	}
	// грязное дерево: switch запрещён
	writeTestFile(t, filepath.Join(dir, "dirty.txt"), "x")
	if _, err = branchTool.Execute(ctx, map[string]any{"action": "switch", "name": "evolution/test-1"}, tctx); err == nil || !strings.Contains(err.Error(), "грязн") {
		t.Errorf("switch с грязным деревом: %v", err)
	}

	// ограничения ролей: orchestrator_smart/orchestrator/reviewer/plan — только current/list
	for _, role := range []string{"orchestrator_smart", "orchestrator", "reviewer", "plan", "explore"} {
		ro := tctx
		ro.Role = role
		if _, err := branchTool.Execute(ctx, map[string]any{"action": "current"}, ro); err != nil {
			t.Errorf("%s current: %v", role, err)
		}
		if _, err := branchTool.Execute(ctx, map[string]any{"action": "list"}, ro); err != nil {
			t.Errorf("%s list: %v", role, err)
		}
		if _, err := branchTool.Execute(ctx, map[string]any{"action": "create", "name": "evolution/denied"}, ro); err == nil || !strings.Contains(err.Error(), "недоступно") {
			t.Errorf("%s create должен быть запрещён: %v", role, err)
		}
		if _, err := branchTool.Execute(ctx, map[string]any{"action": "switch", "name": "main"}, ro); err == nil || !strings.Contains(err.Error(), "недоступно") {
			t.Errorf("%s switch должен быть запрещён: %v", role, err)
		}
	}
}

func TestSelfPushTool(t *testing.T) {
	t.Parallel()
	dir := newGoRepo(t, "main")
	bare := newBareRepo(t)
	tctx := defaultCtx(dir)
	tctx.Role = "worker"
	ctx := context.Background()
	pushTool := findTool(t, SelfTools(), "self_push")

	runGitCmd(t, dir, "checkout", "-b", "evolution/push-1")
	writeTestFile(t, filepath.Join(dir, "new.txt"), "new\n")
	commitAll(t, dir, "feature commit")
	featureHead := runGitCmd(t, dir, "rev-parse", "HEAD")

	out, err := pushTool.Execute(ctx, map[string]any{"target": bare, "branch": "evolution/push-1"}, tctx)
	if err != nil {
		t.Fatalf("self_push: %v", err)
	}
	if !strings.Contains(out, "Запушено: evolution/push-1") {
		t.Errorf("вывод = %q", out)
	}
	cmdOut := runGitCmd(t, dir, "--git-dir", bare, "rev-parse", "refs/heads/evolution/push-1")
	if cmdOut != featureHead {
		t.Errorf("ветка в bare = %s, want %s", cmdOut, featureHead)
	}

	// грязное дерево — отказ
	writeTestFile(t, filepath.Join(dir, "dirty.txt"), "x")
	if _, err := pushTool.Execute(ctx, map[string]any{"target": bare}, tctx); err == nil || !strings.Contains(err.Error(), "грязн") {
		t.Errorf("push с грязным деревом: %v", err)
	}
	// неизвестный target
	if _, err := pushTool.Execute(ctx, map[string]any{"target": "unknown-target"}, tctx); err == nil {
		t.Error("неизвестный target должен быть ошибкой")
	}
}

// self_push не пушит main/master напрямую (ни явно, ни как текущую ветку):
// для main/master есть только self_merge.
func TestSelfPushRejectsMainDirectly(t *testing.T) {
	dir := newGoRepo(t, "main")
	bare := newBareRepo(t)
	tctx := defaultCtx(dir)
	tctx.Role = "worker"
	ctx := context.Background()
	pushTool := findTool(t, SelfTools(), "self_push")

	if _, err := pushTool.Execute(ctx, map[string]any{"target": bare, "branch": "main"}, tctx); err == nil || !strings.Contains(err.Error(), "self_merge") {
		t.Errorf("явный push main должен быть запрещён: %v", err)
	}
	if _, err := pushTool.Execute(ctx, map[string]any{"target": bare}, tctx); err == nil || !strings.Contains(err.Error(), "self_merge") {
		t.Errorf("push текущей main (пустой branch) должен быть запрещён: %v", err)
	}
	if _, err := pushTool.Execute(ctx, map[string]any{"target": bare, "branch": "master"}, tctx); err == nil || !strings.Contains(err.Error(), "self_merge") {
		t.Errorf("явный push master должен быть запрещён: %v", err)
	}
	if out := runGitCmd(t, dir, "--git-dir", bare, "for-each-ref", "--format=%(refname)"); out != "" {
		t.Errorf("в bare появились ссылки после запрещённого push: %q", out)
	}

	// Обычная ветка (пустой branch = текущая) пушится как раньше.
	runGitCmd(t, dir, "checkout", "-b", "evolution/test-push")
	writeTestFile(t, filepath.Join(dir, "new.txt"), "new\n")
	commitAll(t, dir, "feature commit")
	head := runGitCmd(t, dir, "rev-parse", "HEAD")
	out, err := pushTool.Execute(ctx, map[string]any{"target": bare}, tctx)
	if err != nil || !strings.Contains(out, "Запушено: evolution/test-push") {
		t.Fatalf("push обычной текущей ветки: out=%q err=%v", out, err)
	}
	if got := runGitCmd(t, dir, "--git-dir", bare, "rev-parse", "refs/heads/evolution/test-push"); got != head {
		t.Errorf("ветка в bare = %s, want %s", got, head)
	}
	if out, merr := exec.Command("git", "--git-dir", bare, "rev-parse", "--verify", "--quiet", "refs/heads/main").Output(); merr == nil && strings.TrimSpace(string(out)) != "" {
		t.Errorf("main не должен был попасть в bare: %q", out)
	}
}

// Отмена ctx хода во время projectChecks (даже если стаб вернул ok=true):
// self_merge не коммитит merge и откатывает его с независимым от отмены контекстом.
func TestSelfMergeCancelRollsBackWithFreshContext(t *testing.T) {
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	tctx.Role = "worker"
	mergeTool := findTool(t, SelfTools(), "self_merge")
	runGitCmd(t, dir, "checkout", "-b", "evolution/cancel")
	writeTestFile(t, filepath.Join(dir, "feature.go"), "package main\n\nfunc Feature() int { return 7 }\n")
	commitAll(t, dir, "feature")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checksCalled := false
	stubProjectChecks(t, func(_ context.Context, _ string) (bool, string, error) {
		checksCalled = true
		cancel()
		return true, "checks ok", nil
	})
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/cancel"}, tctx); err == nil {
		t.Fatal("self_merge должен вернуть ошибку при отмене ctx после projectChecks")
	}
	if !checksCalled {
		t.Fatal("projectChecks не вызывался")
	}
	if got := runGitCmd(t, dir, "rev-parse", "main"); got != mainBefore {
		t.Errorf("main изменился: %s → %s", mainBefore, got)
	}
	if out, merr := exec.Command("git", "-C", dir, "rev-parse", "-q", "--verify", "MERGE_HEAD").Output(); merr == nil && strings.TrimSpace(string(out)) != "" {
		t.Errorf("MERGE_HEAD остался после отката: %q", out)
	}
	if out := runGitCmd(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("рабочее дерево грязное после отката:\n%s", out)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/cancel" {
		t.Errorf("исходная ветка не восстановлена: HEAD = %q", cur)
	}
}

func TestSelfMergeGreenNoPush(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	tctx.Role = "orchestrator"
	ctx := context.Background()
	mergeTool := findTool(t, SelfTools(), "self_merge")

	runGitCmd(t, dir, "checkout", "-b", "evolution/green")
	writeTestFile(t, filepath.Join(dir, "feature.go"), "package main\n\nfunc Feature() int { return 42 }\n")
	commitAll(t, dir, "add feature")
	featureHead := runGitCmd(t, dir, "rev-parse", "HEAD")

	out, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/green"}, tctx)
	if err != nil {
		t.Fatalf("self_merge: %v", err)
	}
	if !strings.Contains(out, "Смерджено: evolution/green → main") || !strings.Contains(out, "Push не выполнялся") {
		t.Errorf("вывод = %q", out)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "main" {
		t.Errorf("текущая ветка после мерджа = %q", cur)
	}
	// --no-ff: merge-коммит с двумя родителями
	parents := strings.Fields(runGitCmd(t, dir, "rev-list", "--parents", "-n", "1", "HEAD"))
	if len(parents) != 3 {
		t.Errorf("ожидался merge-коммит с двумя родителями: %v", parents)
	}
	if msg := runGitCmd(t, dir, "log", "-1", "--pretty=%s"); msg != "merge: evolution branch evolution/green" {
		t.Errorf("сообщение merge-коммита = %q", msg)
	}
	// изменения из ветки попали в main, родитель — вершина ветки
	if _, err := os.Stat(filepath.Join(dir, "feature.go")); err != nil {
		t.Errorf("файл из ветки не попал в main: %v", err)
	}
	base := runGitCmd(t, dir, "rev-parse", "HEAD^2")
	if base != featureHead {
		t.Errorf("второй родитель = %s, want %s", base, featureHead)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево не чистое после мерджа: %q", status)
	}
	_ = mergeTool
}

func TestSelfMergeAutoDetectMaster(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "master")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	runGitCmd(t, dir, "checkout", "-b", "evolution/master-merge")
	writeTestFile(t, filepath.Join(dir, "m.txt"), "m\n")
	commitAll(t, dir, "m")
	out, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/master-merge"}, tctx)
	if err != nil {
		t.Fatalf("self_merge master: %v", err)
	}
	if !strings.Contains(out, "→ master") {
		t.Errorf("вывод = %q", out)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "master" {
		t.Errorf("ветка = %q", cur)
	}
}

func TestSelfMergeDirtyTreeRefused(t *testing.T) {
	t.Parallel()
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	runGitCmd(t, dir, "checkout", "-b", "evolution/dirty")
	writeTestFile(t, filepath.Join(dir, "x.txt"), "x\n")
	commitAll(t, dir, "x")
	runGitCmd(t, dir, "checkout", "main")
	mainBefore := runGitCmd(t, dir, "rev-parse", "HEAD")
	writeTestFile(t, filepath.Join(dir, "dirty.txt"), "dirty\n")

	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/dirty"}, tctx); err == nil || !strings.Contains(err.Error(), "грязн") {
		t.Fatalf("мердж с грязным деревом должен быть отклонён: %v", err)
	}
	if head := runGitCmd(t, dir, "rev-parse", "HEAD"); head != mainBefore {
		t.Errorf("main изменился: %s -> %s", mainBefore, head)
	}
}

func TestSelfMergeRedChecksRefuseAndKeepMain(t *testing.T) {
	stubProjectChecks(t, func(context.Context, string) (bool, string, error) {
		return false, "РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ\n\n[build: OK]\n\n[vet: OK]\n\n[test: FAIL (код 1)]\nboom-red", nil
	})
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	tctx.Role = "worker"
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	mainBefore := runGitCmd(t, dir, "rev-parse", "HEAD")

	runGitCmd(t, dir, "checkout", "-b", "evolution/broken")
	writeTestFile(t, filepath.Join(dir, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) { t.Fatal(\"boom-red\") }\n")
	commitAll(t, dir, "broken test")
	// стартуем с main: при красных проверках self_merge должен вернуть на исходную ветку
	runGitCmd(t, dir, "checkout", "main")

	_, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/broken"}, tctx)
	if err == nil {
		t.Fatal("мердж с красными тестами должен быть отклонён")
	}
	if !strings.Contains(err.Error(), "не пройдены") || !strings.Contains(err.Error(), "ПРОВЕРКИ НЕ ПРОЙДЕНЫ") || !strings.Contains(err.Error(), "boom-red") {
		t.Errorf("ошибка без вывода проверок: %v", err)
	}
	if head := runGitCmd(t, dir, "rev-parse", "main"); head != mainBefore {
		t.Errorf("main изменился при красных проверках: %s -> %s", mainBefore, head)
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "main" {
		t.Errorf("после красных проверок должны вернуться на исходную ветку main, а не %q", cur)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево осталось грязным после отката: %q", status)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "MERGE_HEAD")); statErr == nil {
		t.Error("остался MERGE_HEAD после отката проверок")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "main_test.go")); strings.Contains(string(data), "boom-red") {
		t.Error("изменение из невлитой ветки попало в main")
	}
}

// Семантический конфликт: каждая ветка по отдельности зелёная, но смерженное дерево — красное.
func TestSelfMergeChecksOnMergedTreeRejectSemanticConflict(t *testing.T) {
	stubProjectChecks(t, func(_ context.Context, rootDir string) (bool, string, error) {
		_, errA := os.Stat(filepath.Join(rootDir, "feature-a.txt"))
		_, errB := os.Stat(filepath.Join(rootDir, "feature-b.txt"))
		if errA == nil && errB == nil {
			return false, "РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ\n\n[merge: FAIL]\nоба файла одновременно", nil
		}
		return true, "РЕЗУЛЬТАТ: ВСЁ ЗЕЛЁНОЕ", nil
	})
	dir := newGoRepo(t, "main")
	bare := newBareRepo(t)
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()

	runGitCmd(t, dir, "checkout", "-b", "evolution/semantic")
	writeTestFile(t, filepath.Join(dir, "feature-a.txt"), "a\n")
	commitAll(t, dir, "add feature a")
	runGitCmd(t, dir, "checkout", "main")
	writeTestFile(t, filepath.Join(dir, "feature-b.txt"), "b\n")
	commitAll(t, dir, "add feature b")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	_, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/semantic", "push_target": bare}, tctx)
	if err == nil {
		t.Fatal("мердж с красным смерженным деревом должен быть отклонён")
	}
	if !strings.Contains(err.Error(), "не пройдены") || !strings.Contains(err.Error(), "оба файла одновременно") {
		t.Errorf("ошибка без отчёта проверок: %v", err)
	}
	if head := runGitCmd(t, dir, "rev-parse", "main"); head != mainBefore {
		t.Errorf("main получил merge-коммит: %s -> %s", mainBefore, head)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево не чистое после отката: %q", status)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "MERGE_HEAD")); statErr == nil {
		t.Error("остался MERGE_HEAD после отката")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "feature-a.txt")); statErr == nil {
		t.Error("feature-a.txt попал в main")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "feature-b.txt")); statErr != nil {
		t.Error("feature-b.txt пропал из main")
	}
	// push не выполнялся: в bare нет main
	cmd := exec.Command("git", "--git-dir", bare, "rev-parse", "--verify", "--quiet", "refs/heads/main")
	if out, cmdErr := cmd.CombinedOutput(); cmdErr == nil {
		t.Errorf("push выполнился несмотря на красные проверки: refs/heads/main = %q", strings.TrimSpace(string(out)))
	}
}

// Если проверки поменяли tracked-файл, merge --abort не сработает — откат через reset --hard HEAD.
func TestSelfMergeChecksModifyTrackedFileRollsBack(t *testing.T) {
	stubProjectChecks(t, func(_ context.Context, rootDir string) (bool, string, error) {
		if err := os.WriteFile(filepath.Join(rootDir, "main.go"), []byte("package main\n\n// изменено проверкой\n"), 0o644); err != nil {
			return false, err.Error(), err
		}
		return false, "РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ\n\n[check: FAIL]", nil
	})
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()

	runGitCmd(t, dir, "checkout", "-b", "evolution/check-mutates")
	writeTestFile(t, filepath.Join(dir, "f.txt"), "f\n")
	commitAll(t, dir, "add f")
	runGitCmd(t, dir, "checkout", "main")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/check-mutates"}, tctx); err == nil {
		t.Fatal("мердж должен быть отклонён")
	}
	if head := runGitCmd(t, dir, "rev-parse", "main"); head != mainBefore {
		t.Errorf("main изменился: %s -> %s", mainBefore, head)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево не чистое после отката: %q", status)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "main.go")); strings.Contains(string(data), "изменено проверкой") {
		t.Errorf("изменение tracked-файла не откатано: %q", data)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "MERGE_HEAD")); statErr == nil {
		t.Error("остался MERGE_HEAD после отката")
	}
}

// При красных проверках self_merge возвращает исходную ветку, даже если это не main.
func TestSelfMergeRestoresOriginalBranchOnRedChecks(t *testing.T) {
	stubProjectChecks(t, func(context.Context, string) (bool, string, error) {
		return false, "РЕЗУЛЬТАТ: ПРОВЕРКИ НЕ ПРОЙДЕНЫ\n\n[test: FAIL]", nil
	})
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()

	runGitCmd(t, dir, "checkout", "-b", "evolution/feature")
	writeTestFile(t, filepath.Join(dir, "feature.txt"), "f\n")
	commitAll(t, dir, "feature")
	runGitCmd(t, dir, "checkout", "main")
	runGitCmd(t, dir, "checkout", "-b", "evolution/other")
	writeTestFile(t, filepath.Join(dir, "other.txt"), "o\n")
	commitAll(t, dir, "other")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/other" {
		t.Fatalf("подготовка: текущая ветка = %q, want evolution/other", cur)
	}
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/feature", "into": "main"}, tctx); err == nil {
		t.Fatal("мердж с красными проверками должен быть отклонён")
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "evolution/other" {
		t.Errorf("после отката текущая ветка = %q, want evolution/other", cur)
	}
	if head := runGitCmd(t, dir, "rev-parse", "main"); head != mainBefore {
		t.Errorf("main изменился: %s -> %s", mainBefore, head)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево не чистое после отката: %q", status)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "MERGE_HEAD")); statErr == nil {
		t.Error("остался MERGE_HEAD после отката")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "feature.txt")); statErr == nil {
		t.Error("feature.txt из невлитой ветки попал в рабочее дерево")
	}
}

// Ошибка git commit (падающий pre-commit хук) откатывает merge и не пушит.
func TestSelfMergeCommitFailureAborts(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()

	runGitCmd(t, dir, "checkout", "-b", "evolution/commitfail")
	writeTestFile(t, filepath.Join(dir, "cf.txt"), "cf\n")
	commitAll(t, dir, "add cf")
	runGitCmd(t, dir, "checkout", "main")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	hooksDir := filepath.Join(t.TempDir(), "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(hooksDir, "pre-commit")
	// LF-окончания и shebang: git для Windows запускает хук через bundled sh.
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, dir, "config", "core.hooksPath", hooksDir)

	_, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/commitfail"}, tctx)
	if err == nil {
		t.Fatal("падение git commit должно вернуть ошибку self_merge")
	}
	if !strings.Contains(err.Error(), "merge-коммит") {
		t.Errorf("ошибка без упоминания merge-коммита: %v", err)
	}
	if head := runGitCmd(t, dir, "rev-parse", "main"); head != mainBefore {
		t.Errorf("main получил merge-коммит несмотря на падение commit: %s -> %s", mainBefore, head)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево не чистое после отката: %q", status)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "MERGE_HEAD")); statErr == nil {
		t.Error("остался MERGE_HEAD после отката")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "cf.txt")); statErr == nil {
		t.Error("cf.txt из невлитой ветки попал в рабочее дерево")
	}
}

// Ветка уже влита: пустой merge-коммит не создаётся, проверки повторно не запускаются.
func TestSelfMergeAlreadyMergedNoEmptyCommit(t *testing.T) {
	checkCalls := 0
	stubProjectChecks(t, func(context.Context, string) (bool, string, error) {
		checkCalls++
		return true, "РЕЗУЛЬТАТ: ВСЁ ЗЕЛЁНОЕ", nil
	})
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	runGitCmd(t, dir, "branch", "evolution/already")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	out, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/already"}, tctx)
	if err != nil {
		t.Fatalf("self_merge already merged: %v", err)
	}
	if !strings.Contains(out, "Уже влито") {
		t.Errorf("вывод = %q", out)
	}
	if head := runGitCmd(t, dir, "rev-parse", "main"); head != mainBefore {
		t.Errorf("main изменился: %s -> %s", mainBefore, head)
	}
	if checkCalls != 0 {
		t.Errorf("проверки запускались %d раз, want 0", checkCalls)
	}

	// Ошибка push для уже влитой ветки не содержит пустого хеша коммита.
	notRepo := t.TempDir()
	_, err = mergeTool.Execute(context.Background(), map[string]any{"branch": "evolution/already", "push_target": notRepo}, tctx)
	if err == nil {
		t.Fatal("ожидалась ошибка push")
	}
	if !strings.Contains(err.Error(), "уже влита") || strings.Contains(err.Error(), "коммит )") {
		t.Errorf("сообщение об ошибке push для уже влитой ветки = %v", err)
	}
	if checkCalls != 0 {
		t.Errorf("проверки запускались %d раз после already merged, want 0", checkCalls)
	}
}

func TestSelfMergeConflictAborts(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	writeTestFile(t, filepath.Join(dir, "conflict.txt"), "base\n")
	commitAll(t, dir, "base conflict file")

	runGitCmd(t, dir, "checkout", "-b", "evolution/conflict")
	writeTestFile(t, filepath.Join(dir, "conflict.txt"), "feature\n")
	commitAll(t, dir, "feature side")

	runGitCmd(t, dir, "checkout", "main")
	writeTestFile(t, filepath.Join(dir, "conflict.txt"), "main\n")
	commitAll(t, dir, "main side")
	mainBefore := runGitCmd(t, dir, "rev-parse", "HEAD")

	_, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/conflict"}, tctx)
	if err == nil {
		t.Fatal("конфликтный мердж должен вернуть ошибку")
	}
	if !strings.Contains(err.Error(), "отменён") {
		t.Errorf("ошибка без факта отмены: %v", err)
	}
	if head := runGitCmd(t, dir, "rev-parse", "HEAD"); head != mainBefore {
		t.Errorf("main изменился после конфликта: %s -> %s", mainBefore, head)
	}
	if status := runGitCmd(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("дерево осталось грязным после abort: %q", status)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".git", "MERGE_HEAD")); statErr == nil {
		t.Error("остался MERGE_HEAD после abort")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "conflict.txt")); strings.TrimSpace(string(data)) != "main" {
		t.Errorf("содержимое main не восстановлено: %q", data)
	}
}

func TestSelfMergeWithPushTarget(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "main")
	bare := newBareRepo(t)
	tctx := defaultCtx(dir)
	tctx.Role = "orchestrator"
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()

	runGitCmd(t, dir, "checkout", "-b", "evolution/pushed")
	writeTestFile(t, filepath.Join(dir, "p.txt"), "p\n")
	commitAll(t, dir, "p")

	out, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/pushed", "push_target": bare}, tctx)
	if err != nil {
		t.Fatalf("self_merge с push_target: %v", err)
	}
	if !strings.Contains(out, "Смерджено: evolution/pushed → main") || !strings.Contains(out, "Запушено: main") {
		t.Errorf("вывод = %q", out)
	}
	localMain := runGitCmd(t, dir, "rev-parse", "main")
	if got := runGitCmd(t, dir, "--git-dir", bare, "rev-parse", "refs/heads/main"); got != localMain {
		t.Errorf("main в bare = %s, want %s", got, localMain)
	}
}

func TestSelfMergePushFailureReportsLocalMerge(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	runGitCmd(t, dir, "checkout", "-b", "evolution/nopush")
	writeTestFile(t, filepath.Join(dir, "n.txt"), "n\n")
	commitAll(t, dir, "n")
	mainBefore := runGitCmd(t, dir, "rev-parse", "main")

	notRepo := t.TempDir()
	_, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/nopush", "push_target": notRepo}, tctx)
	if err == nil {
		t.Fatal("ожидалась ошибка push")
	}
	if !strings.Contains(err.Error(), "выполнен локально") || !strings.Contains(err.Error(), "push") {
		t.Errorf("ошибка должна сообщать о локальном мердже и неудачном push: %v", err)
	}
	mainAfter := runGitCmd(t, dir, "rev-parse", "main")
	if mainAfter == mainBefore {
		t.Error("мердж должен был остаться локально в main")
	}
	if cur := runGitCmd(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); cur != "main" {
		t.Errorf("текущая ветка = %q", cur)
	}
}

// TestSelfMergeInvalidatesBuildinfoCache: self_merge/self_commit меняют HEAD и
// ветку в том же rootDir, поэтому прод-код обязан сбросить кэш git-данных
// buildinfo.Resolve — иначе следующие ходы получат старые Commit/Branch.
func TestSelfMergeInvalidatesBuildinfoCache(t *testing.T) {
	stubProjectChecks(t, nil)
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	ctx := context.Background()
	before := buildinfo.Resolve(ctx, dir)
	if before.Branch != "main" || before.Commit == "" {
		t.Fatalf("Resolve до merge = %+v, want branch main", before)
	}

	runGitCmd(t, dir, "checkout", "-b", "evolution/cache")
	writeTestFile(t, filepath.Join(dir, "cache.txt"), "cache\n")
	commitAll(t, dir, "cache feature")
	mergeTool := findTool(t, SelfTools(), "self_merge")
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "evolution/cache"}, tctx); err != nil {
		t.Fatalf("self_merge: %v", err)
	}
	afterMerge := buildinfo.Resolve(ctx, dir)
	wantHead := runGitCmd(t, dir, "rev-parse", "--short", "HEAD")
	if afterMerge.Branch != "main" || afterMerge.Commit != wantHead || afterMerge.Commit == before.Commit {
		t.Fatalf("Resolve после self_merge = %+v, want branch main, commit %s (до merge %s)", afterMerge, wantHead, before.Commit)
	}

	// self_commit тоже двигает HEAD — кэш должен сброситься и здесь.
	// Коммит в main запрещён, поэтому уходим на ветку эволюции.
	runGitCmd(t, dir, "checkout", "-b", "evolution/cache-commit")
	writeTestFile(t, filepath.Join(dir, "committed.txt"), "c\n")
	commitTool := findTool(t, SelfTools(), "self_commit")
	if _, err := commitTool.Execute(ctx, map[string]any{"message": "cache commit"}, tctx); err != nil {
		t.Fatalf("self_commit: %v", err)
	}
	afterCommit := buildinfo.Resolve(ctx, dir)
	wantCommit := runGitCmd(t, dir, "rev-parse", "--short", "HEAD")
	if afterCommit.Commit != wantCommit || afterCommit.Commit == afterMerge.Commit {
		t.Fatalf("Resolve после self_commit = %+v, want commit %s (было %s)", afterCommit, wantCommit, afterMerge.Commit)
	}
}

func TestSelfMergeValidation(t *testing.T) {
	t.Parallel()
	dir := newGoRepo(t, "main")
	tctx := defaultCtx(dir)
	mergeTool := findTool(t, SelfTools(), "self_merge")
	ctx := context.Background()
	if _, err := mergeTool.Execute(ctx, map[string]any{}, tctx); err == nil {
		t.Error("без branch — ошибка")
	}
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "main"}, tctx); err == nil {
		t.Error("branch == into — ошибка")
	}
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "missing"}, tctx); err == nil {
		t.Error("несуществующая ветка — ошибка")
	}
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "../bad"}, tctx); err == nil {
		t.Error("опасное имя ветки — ошибка")
	}
	if _, err := mergeTool.Execute(ctx, map[string]any{"branch": "main", "into": "missing"}, tctx); err == nil {
		t.Error("несуществующая целевая ветка — ошибка")
	}
}
