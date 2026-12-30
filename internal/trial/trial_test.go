package trial

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/fsutil"
	"ares/internal/selfupdate"
)

// ---------------------------------------------------------------- подмены

// stubRunProcess подменяет запуск процессов и восстанавливает исходное значение после теста.
func stubRunProcess(t *testing.T, fn func(ctx context.Context, name string, args []string, cwd string, timeout time.Duration) (selfupdate.CmdResult, error)) {
	t.Helper()
	orig := runProcess
	runProcess = fn
	t.Cleanup(func() { runProcess = orig })
}

func stubGoBinary(t *testing.T, fn func() string) {
	t.Helper()
	orig := goBinary
	goBinary = fn
	t.Cleanup(func() { goBinary = orig })
}

func stubProcessAlive(t *testing.T, fn func(int) bool) {
	t.Helper()
	orig := processAlive
	processAlive = fn
	t.Cleanup(func() { processAlive = orig })
}

func stubKillPID(t *testing.T, fn func(int) error) {
	t.Helper()
	orig := killPID
	killPID = fn
	t.Cleanup(func() { killPID = orig })
}

func stubProcessImagePath(t *testing.T, fn func(int) (string, error)) {
	t.Helper()
	orig := processImagePath
	processImagePath = fn
	t.Cleanup(func() { processImagePath = orig })
}

func stubSpawnDetached(t *testing.T, fn func(path string, args []string, dir string) (int, error)) {
	t.Helper()
	orig := spawnDetached
	spawnDetached = fn
	t.Cleanup(func() { spawnDetached = orig })
}

func stubExecutable(t *testing.T, fn func() (string, error)) {
	t.Helper()
	orig := executableFn
	executableFn = fn
	t.Cleanup(func() { executableFn = orig })
}

// stubSleep отключает реальную паузу запуска (launchGracePeriod) и возвращает
// список запрошенных задержек.
func stubSleep(t *testing.T) *[]time.Duration {
	t.Helper()
	orig := sleepFn
	slept := make([]time.Duration, 0, 1)
	sleepFn = func(d time.Duration) { slept = append(slept, d) }
	t.Cleanup(func() { sleepFn = orig })
	return &slept
}

// stubNow фиксирует время для детерминированных BuiltAt/StartedAt/RolledBackAt.
func stubNow(t *testing.T, tm time.Time) {
	t.Helper()
	orig := nowFn
	nowFn = func() time.Time { return tm }
	t.Cleanup(func() { nowFn = orig })
}

// ---------------------------------------------------------------- фейковый go/ARES

// fakeCall — зафиксированный вызов runProcess.
type fakeCall struct {
	name string
	args []string
	cwd  string
}

// fakeGoOpts управляет поведением фейкового runProcess.
type fakeGoOpts struct {
	buildRes    selfupdate.CmdResult
	buildErr    error
	versionFail bool
	doctorOut   string
	doctorErr   error
	doctorExit  int
	rolesFail   bool
	rolesOut    string
	rolesErr    error
}

// fakeSmokeCall — вызов smoke-гейта (runSmokeProcess) с extraEnv.
type fakeSmokeCall struct {
	name     string
	args     []string
	cwd      string
	extraEnv []string
}

type fakeGo struct {
	calls          []fakeCall
	smokeCalls     []fakeSmokeCall
	smokeExtraEnvs [][]string
}

// installFakeGo подменяет runProcess и runSmokeProcess: `go build` создаёт файл по
// значению после -o, `--version` отвечает строкой с "Version:", `roles --json` и
// `doctor --json` отдают JSON. Реальные go/ARES-процессы не запускаются.
func installFakeGo(t *testing.T, opt fakeGoOpts) *fakeGo {
	t.Helper()
	f := &fakeGo{}
	// handle — чистая функция по opt (не трогает f: иначе двойной append/лок).
	handle := func(args []string) (selfupdate.CmdResult, error) {
		if len(args) == 0 {
			return selfupdate.CmdResult{}, errors.New("fake runProcess: пустые аргументы")
		}
		switch args[0] {
		case "build":
			if opt.buildErr != nil || opt.buildRes.ExitCode != 0 {
				return opt.buildRes, opt.buildErr
			}
			out := ""
			for i := 0; i+2 <= len(args); i++ {
				if args[i] == "-o" && i+1 < len(args) {
					out = args[i+1]
					break
				}
			}
			if out == "" {
				return selfupdate.CmdResult{Stderr: "no -o"}, errors.New("fake runProcess: в аргументах сборки нет -o")
			}
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return selfupdate.CmdResult{}, err
			}
			if err := os.WriteFile(out, []byte("fake trial binary"), 0o755); err != nil {
				return selfupdate.CmdResult{}, err
			}
			return selfupdate.CmdResult{}, nil
		case "--version":
			if opt.versionFail {
				return selfupdate.CmdResult{Stdout: "unexpected failure", ExitCode: 1},
					&selfupdate.ExitError{Code: 1, Stderr: "version probe failed"}
			}
			return selfupdate.CmdResult{Stdout: "ARES\nVersion: test\nCommit: deadbee\n"}, nil
		case "roles":
			if opt.rolesErr != nil {
				return selfupdate.CmdResult{}, opt.rolesErr
			}
			if opt.rolesFail {
				return selfupdate.CmdResult{Stdout: "roles failed", ExitCode: 1},
					&selfupdate.ExitError{Code: 1, Stderr: "roles failed"}
			}
			out := opt.rolesOut
			if out == "" {
				out = `[{"name":"worker","mode":"subagent"}]`
			}
			return selfupdate.CmdResult{Stdout: out}, nil
		case "doctor":
			if opt.doctorErr != nil {
				return selfupdate.CmdResult{}, opt.doctorErr
			}
			out := opt.doctorOut
			if out == "" {
				out = `{"version":"test","checks":[]}`
			}
			if opt.doctorExit != 0 {
				return selfupdate.CmdResult{Stdout: out, Stderr: "doctor problems", ExitCode: opt.doctorExit},
					&selfupdate.ExitError{Code: opt.doctorExit, Stderr: "doctor problems"}
			}
			return selfupdate.CmdResult{Stdout: out}, nil
		}
		return selfupdate.CmdResult{}, fmt.Errorf("fake runProcess: неожиданная команда %v", args)
	}
	stubRunProcess(t, func(_ context.Context, name string, args []string, cwd string, _ time.Duration) (selfupdate.CmdResult, error) {
		f.calls = append(f.calls, fakeCall{name: name, args: append([]string{}, args...), cwd: cwd})
		return handle(args)
	})
	prevSmoke := runSmokeProcess
	t.Cleanup(func() { runSmokeProcess = prevSmoke })
	runSmokeProcess = func(_ context.Context, name string, args []string, cwd string, _ time.Duration, extraEnv []string) (selfupdate.CmdResult, error) {
		f.calls = append(f.calls, fakeCall{name: name, args: append([]string{}, args...), cwd: cwd})
		envCopy := append([]string{}, extraEnv...)
		f.smokeCalls = append(f.smokeCalls, fakeSmokeCall{name: name, args: append([]string{}, args...), cwd: cwd, extraEnv: envCopy})
		f.smokeExtraEnvs = append(f.smokeExtraEnvs, envCopy)
		return handle(args)
	}
	return f
}

// buildArgs возвращает аргументы первого вызова `go build`.
func (f *fakeGo) buildArgs(t *testing.T) []string {
	t.Helper()
	for _, c := range f.calls {
		if len(c.args) > 0 && c.args[0] == "build" {
			return c.args
		}
	}
	t.Fatal("go build не вызывался")
	return nil
}

// setupBuildEnv — типовое окружение для Build/Start: фейковый go и фиксированное время.
func setupBuildEnv(t *testing.T, opt fakeGoOpts) *fakeGo {
	t.Helper()
	stubGoBinary(t, func() string { return "go" })
	stubNow(t, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	return installFakeGo(t, opt)
}

func expectedExeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func checkNames(checks []Check) []string {
	out := make([]string, 0, len(checks))
	for _, c := range checks {
		out = append(out, c.Name)
	}
	return out
}

func findCheck(checks []Check, name string) (Check, bool) {
	for _, c := range checks {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

// ---------------------------------------------------------------- 1. пути

func TestPathsInReport(t *testing.T) {
	root := t.TempDir()
	stubExecutable(t, func() (string, error) { return filepath.Join(root, "elsewhere", "other"), nil })

	rep := Status(root)

	wantTrial := filepath.Join(root, "bin", expectedExeName("ares-trial"))
	wantProd := filepath.Join(root, "bin", expectedExeName("ares"))
	if rep.State.TrialPath != wantTrial {
		t.Errorf("TrialPath = %q, ожидалось %q", rep.State.TrialPath, wantTrial)
	}
	if rep.State.ProductionPath != wantProd {
		t.Errorf("ProductionPath = %q, ожидалось %q", rep.State.ProductionPath, wantProd)
	}
	if filepath.Dir(rep.State.TrialPath) != filepath.Join(root, "bin") {
		t.Errorf("тестовый бинарник не в bin/: %q", rep.State.TrialPath)
	}
	if !strings.HasSuffix(rep.State.TrialPath, expectedExeName("ares-trial")) {
		t.Errorf("имя тестового бинарника = %q", filepath.Base(rep.State.TrialPath))
	}
	if !strings.HasSuffix(rep.State.ProductionPath, expectedExeName("ares")) {
		t.Errorf("имя рабочего бинарника = %q", filepath.Base(rep.State.ProductionPath))
	}
	if runtime.GOOS == "windows" {
		if !strings.HasSuffix(rep.State.TrialPath, "ares-trial.exe") {
			t.Errorf("на Windows ожидался суффикс ares-trial.exe, получено %q", rep.State.TrialPath)
		}
		if !strings.HasSuffix(rep.State.ProductionPath, "ares.exe") {
			t.Errorf("на Windows ожидался суффикс ares.exe, получено %q", rep.State.ProductionPath)
		}
	}
}

// ---------------------------------------------------------------- 2. состояние

func TestLoadStateMissingFileAndRoundTrip(t *testing.T) {
	root := t.TempDir()

	if st := LoadState(root); !reflect.DeepEqual(st, State{}) {
		t.Fatalf("LoadState без файла = %+v, ожидалось пустое состояние", st)
	}

	f := setupBuildEnv(t, fakeGoOpts{})
	rep, err := Build(context.Background(), root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if rep.Phase != phaseBuilt {
		t.Fatalf("Phase = %q, ожидалось %q", rep.Phase, phaseBuilt)
	}
	if _, statErr := os.Stat(statePath(root)); statErr != nil {
		t.Fatalf("файл состояния не записан: %v", statErr)
	}

	loaded := LoadState(root)
	if !reflect.DeepEqual(loaded, rep.State) {
		t.Errorf("round-trip состояния не совпал:\n loaded = %+v\n report = %+v", loaded, rep.State)
	}
	if loaded.Version == "" {
		t.Error("round-trip: Version пуст")
	}
	// Провенанс версии должен попасть в ldflags сборки (или быть "dev"-fallback).
	if args := f.buildArgs(t); !strings.Contains(strings.Join(args, " "), buildinfoPkgPath+".Version=") {
		t.Errorf("в аргументах сборки нет %s.Version=: %v", buildinfoPkgPath, args)
	}
}

// ---------------------------------------------------------------- 3. Build успех

func TestBuildSuccess(t *testing.T) {
	root := t.TempDir()
	f := setupBuildEnv(t, fakeGoOpts{})
	stubProcessAlive(t, func(int) bool { return false })

	rep, err := Build(context.Background(), root)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if rep.Phase != phaseBuilt {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseBuilt)
	}
	if !rep.TrialExists {
		t.Error("TrialExists = false, тестовый бинарник должен существовать")
	}
	trial := trialPath(root)
	if !fileExists(trial) {
		t.Errorf("тестовый бинарник отсутствует: %s", trial)
	}

	// Проверки: build, version, doctor — все успешные.
	names := checkNames(rep.State.Checks)
	wantNames := []string{"build", "version", "doctor"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Errorf("Checks = %v, ожидалось %v", names, wantNames)
	}
	for _, c := range rep.State.Checks {
		if !c.OK {
			t.Errorf("проверка %q не прошла: %s", c.Name, c.Detail)
		}
	}

	// Файл состояния записан и читается.
	data, rerr := os.ReadFile(filepath.Join(root, "bin", "ares-trial.json"))
	if rerr != nil {
		t.Fatalf("bin/ares-trial.json не записан: %v", rerr)
	}
	if !strings.Contains(string(data), `"phase": "built"`) {
		t.Errorf("в файле состояния нет phase=built: %s", data)
	}
	if loaded := LoadState(root); loaded.Phase != phaseBuilt {
		t.Errorf("LoadState вернул Phase = %q", loaded.Phase)
	}

	// Аргументы сборки: -X без пустых значений, версия задана.
	args := f.buildArgs(t)
	if args[0] != "build" {
		t.Fatalf("первый аргумент = %q, ожидалось build", args[0])
	}
	ldIdx := -1
	for i, a := range args {
		if a == "-ldflags" {
			ldIdx = i
			break
		}
	}
	if ldIdx < 0 || ldIdx+1 >= len(args) {
		t.Fatalf("в аргументах сборки нет -ldflags: %v", args)
	}
	// Собираем все -X из аргументов и проверяем, что ни одно значение не пустое.
	var xs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "-X" {
			if i+1 >= len(args) {
				t.Fatalf("-X без значения в аргументах: %v", args)
			}
			xs = append(xs, args[i+1])
		}
	}
	if len(xs) == 0 {
		// -X может быть внутри строки ldflags: разбираем её по пробелам.
		fields := strings.Fields(args[ldIdx+1])
		for i := 0; i < len(fields); i++ {
			if fields[i] == "-X" {
				if i+1 >= len(fields) {
					t.Fatalf("-X без значения в ldflags: %q", args[ldIdx+1])
				}
				xs = append(xs, fields[i+1])
			}
		}
	}
	if len(xs) == 0 {
		t.Fatalf("в аргументах сборки нет ни одного -X: %v", args)
	}
	foundVersion := false
	for _, x := range xs {
		eq := strings.Index(x, "=")
		if eq < 0 || eq == len(x)-1 {
			t.Errorf("пустое или некорректное значение -X: %q", x)
			continue
		}
		if strings.TrimSpace(x[eq+1:]) == "" {
			t.Errorf("пустое значение -X: %q", x)
		}
		if strings.HasPrefix(x, buildinfoPkgPath+".Version=") &&
			strings.TrimSpace(x[len(buildinfoPkgPath+".Version="):]) != "" {
			foundVersion = true
		}
	}
	if !foundVersion {
		t.Errorf("в ldflags нет %s.Version=<непустое>: %v", buildinfoPkgPath, xs)
	}

	// Файл состояния должен содержать те же метки времени (фиксированное nowFn).
	if rep.State.BuiltAt == "" || rep.State.VerifiedAt == "" {
		t.Errorf("BuiltAt/VerifiedAt пусты: %+v", rep.State)
	}
}

// ---------------------------------------------------------------- 4. Build: провал go build

func TestBuildGoBuildFailure(t *testing.T) {
	cases := []struct {
		name string
		res  selfupdate.CmdResult
		err  error
	}{
		{name: "exit_error", res: selfupdate.CmdResult{Stderr: "cmd/ares: syntax error", ExitCode: 2},
			err: &selfupdate.ExitError{Code: 2, Stderr: "cmd/ares: syntax error"}},
		{name: "plain_error", res: selfupdate.CmdResult{}, err: errors.New("exec: go: not found")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			// Устаревший тестовый бинарник от предыдущей успешной сборки.
			stale := trialPath(root)
			if merr := os.MkdirAll(filepath.Dir(stale), 0o755); merr != nil {
				t.Fatalf("mkdir: %v", merr)
			}
			if werr := os.WriteFile(stale, []byte("stale trial binary"), 0o755); werr != nil {
				t.Fatalf("write stale: %v", werr)
			}
			setupBuildEnv(t, fakeGoOpts{buildRes: tc.res, buildErr: tc.err})

			rep, err := Build(context.Background(), root)
			if err == nil {
				t.Fatal("Build вернул nil-ошибку, ожидался провал сборки")
			}
			if rep.OK {
				t.Error("OK = true при провале сборки")
			}
			if rep.Phase != phaseFailed {
				t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseFailed)
			}
			if rep.ErrorDetail == "" {
				t.Error("ErrorDetail пуст")
			}
			if fileExists(trialPath(root)) {
				t.Errorf("тестовый бинарник не должен существовать: %s", trialPath(root))
			}
			if _, ok := findCheck(rep.State.Checks, "build"); !ok {
				t.Errorf("в Checks нет провальной проверки build: %v", rep.State.Checks)
			}
			if c, _ := findCheck(rep.State.Checks, "build"); c.OK {
				t.Error("проверка build помечена успешной")
			}
			if loaded := LoadState(root); loaded.Phase != phaseFailed {
				t.Errorf("сохранённый Phase = %q, ожидалось failed", loaded.Phase)
			}
		})
	}
}

// ---------------------------------------------------------------- 5. Build: провал --version

func TestBuildVersionFailureRollsBackBinary(t *testing.T) {
	root := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{versionFail: true})

	rep, err := Build(context.Background(), root)
	if err == nil {
		t.Fatal("Build вернул nil-ошибку при провале --version")
	}
	if rep.Phase != phaseFailed {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseFailed)
	}
	if rep.OK {
		t.Error("OK = true при провале health-check")
	}
	if fileExists(trialPath(root)) {
		t.Errorf("авто-откат не удалил тестовый бинарник: %s", trialPath(root))
	}
	// Обе проверки выполняются всегда: в отчёте build, version (провал) и doctor.
	names := checkNames(rep.State.Checks)
	if !reflect.DeepEqual(names, []string{"build", "version", "doctor"}) {
		t.Errorf("Checks = %v, ожидалось [build version doctor]", names)
	}
	c, ok := findCheck(rep.State.Checks, "version")
	if !ok || c.OK {
		t.Errorf("проверка version должна быть провальной: %+v", rep.State.Checks)
	}
	dc, dok := findCheck(rep.State.Checks, "doctor")
	if !dok {
		t.Fatalf("проверка doctor не выполнена при провале version: %v", rep.State.Checks)
	}
	if !dc.OK {
		t.Errorf("проверка doctor должна быть успешной в этом сценарии: %+v", dc)
	}
	foundAutoRollback := false
	for _, n := range rep.Notes {
		if n == "trial.note.auto_rollback" {
			foundAutoRollback = true
		}
	}
	if !foundAutoRollback {
		t.Errorf("нет заметки об авто-откате: %v", rep.Notes)
	}
}

// ---------------------------------------------------------------- 6. Build: мусор в doctor --json

func TestBuildDoctorGarbageFails(t *testing.T) {
	root := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{doctorOut: "<<<это не JSON>>>"})

	rep, err := Build(context.Background(), root)
	if err == nil {
		t.Fatal("Build вернул nil-ошибку при мусоре в doctor --json")
	}
	if rep.Phase != phaseFailed {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseFailed)
	}
	c, ok := findCheck(rep.State.Checks, "doctor")
	if !ok {
		t.Fatalf("в Checks нет проверки doctor: %v", rep.State.Checks)
	}
	if c.OK {
		t.Error("проверка doctor помечена успешной при мусоре вместо JSON")
	}
	if fileExists(trialPath(root)) {
		t.Errorf("авто-откат не удалил тестовый бинарник: %s", trialPath(root))
	}
	// Пустой version в JSON — тоже провал.
	root2 := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{doctorOut: `{"version":""}`})
	if rep2, err2 := Build(context.Background(), root2); err2 == nil || rep2.Phase != phaseFailed {
		t.Errorf("doctor с пустым version должен проваливаться: phase=%q err=%v", rep2.Phase, err2)
	}
}

// ---------------------------------------------------------------- 7. нет go

func TestBuildGoMissing(t *testing.T) {
	root := t.TempDir()
	stubGoBinary(t, func() string { return "" })
	called := false
	stubRunProcess(t, func(context.Context, string, []string, string, time.Duration) (selfupdate.CmdResult, error) {
		called = true
		return selfupdate.CmdResult{}, errors.New("runProcess не должен вызываться без go")
	})

	rep, err := Build(context.Background(), root)
	if err == nil {
		t.Fatal("Build вернул nil-ошибку без go")
	}
	if !strings.Contains(err.Error(), "setup-go") {
		t.Errorf("в ошибке нет подсказки setup-go: %v", err)
	}
	if rep.Phase != phaseFailed {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseFailed)
	}
	if rep.State.TrialPath != trialPath(root) || rep.State.ProductionPath != productionPath(root) {
		t.Errorf("пути в State не заполнены: trial=%q prod=%q", rep.State.TrialPath, rep.State.ProductionPath)
	}
	if rep.State.Phase != phaseFailed || rep.State.Error == "" || rep.State.PID != 0 {
		t.Errorf("State не отражает провал: %+v", rep.State)
	}
	if called {
		t.Error("runProcess вызван, хотя go не найден")
	}
	if _, statErr := os.Stat(statePath(root)); statErr == nil {
		t.Error("файл состояния не должен создаваться при отсутствии go")
	}
}

// ---------------------------------------------------------------- 8. Start: успешный запуск

func TestStartRunning(t *testing.T) {
	cases := []struct {
		name     string
		given    []string
		wantArgs []string
	}{
		{name: "default_args", given: nil, wantArgs: []string{"tui"}},
		{name: "blank_args_fall_back_to_tui", given: []string{"", "   "}, wantArgs: []string{"tui"}},
		{name: "explicit_args", given: []string{"", " doctor ", "   ", "--json"}, wantArgs: []string{" doctor ", "--json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			setupBuildEnv(t, fakeGoOpts{})
			slept := stubSleep(t)
			stubProcessAlive(t, func(pid int) bool { return pid == 4242 })
			stubKillPID(t, func(int) error {
				t.Error("killPID не должен вызываться при успешном запуске")
				return nil
			})
			var spawnPath, spawnDir string
			var spawnArgs []string
			spawnCalls := 0
			stubSpawnDetached(t, func(path string, args []string, dir string) (int, error) {
				spawnCalls++
				spawnPath, spawnArgs, spawnDir = path, append([]string{}, args...), dir
				return 4242, nil
			})

			rep, err := Start(context.Background(), root, StartOptions{Args: tc.given})
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if !rep.OK {
				t.Errorf("OK = false: %+v", rep)
			}
			if rep.Action != "start" {
				t.Errorf("Action = %q, ожидалось start", rep.Action)
			}
			if rep.Phase != phaseRunning {
				t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseRunning)
			}
			if rep.State.PID != 4242 {
				t.Errorf("State.PID = %d, ожидалось 4242", rep.State.PID)
			}
			if !reflect.DeepEqual(rep.State.Args, tc.wantArgs) {
				t.Errorf("State.Args = %v, ожидалось %v", rep.State.Args, tc.wantArgs)
			}
			if spawnCalls != 1 {
				t.Errorf("spawnDetached вызван %d раз, ожидался 1", spawnCalls)
			}
			if spawnPath != trialPath(root) {
				t.Errorf("spawnDetached path = %q, ожидалось %q", spawnPath, trialPath(root))
			}
			if spawnDir != root {
				t.Errorf("spawnDetached dir = %q, ожидалось %q", spawnDir, root)
			}
			if !reflect.DeepEqual(spawnArgs, tc.wantArgs) {
				t.Errorf("spawnDetached args = %v, ожидалось %v", spawnArgs, tc.wantArgs)
			}
			if len(*slept) != 1 || (*slept)[0] != launchGracePeriod {
				t.Errorf("sleepFn = %v, ожидалась одна пауза %v", *slept, launchGracePeriod)
			}
			if loaded := LoadState(root); loaded.Phase != phaseRunning || loaded.PID != 4242 {
				t.Errorf("состояние не сохранено: %+v", loaded)
			}
			if c, ok := findCheck(rep.State.Checks, "launch"); !ok || !c.OK {
				t.Errorf("нет успешной проверки launch: %+v", rep.State.Checks)
			}
			if rep.State.StartedAt == "" {
				t.Error("StartedAt пуст")
			}
		})
	}
}

// ---------------------------------------------------------------- 9. Start: процесс умер

func TestStartProcessDiedRollsBack(t *testing.T) {
	root := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{})
	stubSleep(t)
	stubSpawnDetached(t, func(string, []string, string) (int, error) { return 5555, nil })
	stubProcessAlive(t, func(int) bool { return false })
	stubKillPID(t, func(int) error { return nil })

	rep, err := Start(context.Background(), root, StartOptions{})
	if err == nil {
		t.Fatal("Start вернул nil-ошибку, хотя процесс умер")
	}
	if rep.OK {
		t.Error("OK = true при мёртвом процессе")
	}
	if rep.Phase != phaseFailed {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseFailed)
	}
	if fileExists(trialPath(root)) {
		t.Errorf("авто-откат не удалил тестовый бинарник: %s", trialPath(root))
	}
	if rep.State.PID != 0 {
		t.Errorf("State.PID = %d, ожидалось 0 у упавшего запуска", rep.State.PID)
	}
	if rep.ErrorDetail == "" {
		t.Error("ErrorDetail пуст")
	}
	names := checkNames(rep.State.Checks)
	want := []string{"build", "version", "doctor", "launch"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("Checks = %v, ожидалось %v", names, want)
	}
	if c, _ := findCheck(rep.State.Checks, "launch"); c.OK {
		t.Error("проверка launch помечена успешной при мёртвом процессе")
	}
	if loaded := LoadState(root); loaded.Phase != phaseFailed {
		t.Errorf("сохранённый Phase = %q, ожидалось failed", loaded.Phase)
	}

	// Провал spawnDetached — тоже failed + откат.
	root2 := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{})
	stubSleep(t)
	stubSpawnDetached(t, func(string, []string, string) (int, error) { return 0, errors.New("spawn failed") })
	rep2, err2 := Start(context.Background(), root2, StartOptions{})
	if err2 == nil || rep2.Phase != phaseFailed {
		t.Errorf("провал spawnDetached: phase=%q err=%v", rep2.Phase, err2)
	}
	if fileExists(trialPath(root2)) {
		t.Errorf("тестовый бинарник не удалён после провала spawn: %s", trialPath(root2))
	}
}

// ---------------------------------------------------------------- 10. Rollback

func TestRollbackStopsProcessRemovesTrialKeepsProduction(t *testing.T) {
	root := t.TempDir()
	trial := trialPath(root)
	prod := productionPath(root)
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(trial, []byte("trial binary"), 0o755); err != nil {
		t.Fatalf("write trial: %v", err)
	}
	const prodContent = "PRODUCTION BINARY — MUST NOT CHANGE"
	if err := os.WriteFile(prod, []byte(prodContent), 0o755); err != nil {
		t.Fatalf("write production: %v", err)
	}
	stubNow(t, time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	if err := saveState(root, State{
		Phase: phaseRunning, TrialPath: trial, ProductionPath: prod, PID: 9876,
		Args: []string{"tui"}, Version: "test",
	}); err != nil {
		t.Fatalf("saveState: %v", err)
	}

	var killed []int
	stubProcessAlive(t, func(pid int) bool { return pid == 9876 })
	stubProcessImagePath(t, func(int) (string, error) { return trial, nil })
	stubKillPID(t, func(pid int) error { killed = append(killed, pid); return nil })

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if rep.Action != "rollback" {
		t.Errorf("Action = %q, ожидалось rollback", rep.Action)
	}
	if len(killed) != 1 || killed[0] != 9876 {
		t.Errorf("killPID вызван с %v, ожидалось [9876]", killed)
	}
	if fileExists(trial) {
		t.Errorf("тестовый бинарник не удалён: %s", trial)
	}
	if rep.TrialExists {
		t.Error("TrialExists = true после отката")
	}
	if rep.Phase != phaseRolledBack {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseRolledBack)
	}
	if rep.State.PID != 0 || len(rep.State.Args) != 0 {
		t.Errorf("после отката PID/Args должны быть сброшены: %+v", rep.State)
	}
	if rep.State.RolledBackAt == "" {
		t.Error("RolledBackAt пуст")
	}
	// Рабочий бинарник не тронут.
	got, rerr := os.ReadFile(prod)
	if rerr != nil {
		t.Fatalf("рабочий бинарник исчез: %v", rerr)
	}
	if string(got) != prodContent {
		t.Errorf("содержимое рабочего бинарника изменилось: %q", string(got))
	}
	if !rep.ProductionExists {
		t.Error("ProductionExists = false, рабочий бинарник должен остаться")
	}

	// Идемпотентность: повторный откат без бинарника и PID — без ошибки и без kill.
	before := len(killed)
	rep2, err2 := Rollback(context.Background(), root)
	if err2 != nil {
		t.Fatalf("повторный Rollback: %v", err2)
	}
	if len(killed) != before {
		t.Errorf("повторный откат снова вызвал killPID: %v", killed)
	}
	if rep2.Phase != phaseRolledBack {
		t.Errorf("Phase = %q, ожидалось %q", rep2.Phase, phaseRolledBack)
	}
	noteRemoved := false
	for _, n := range rep2.Notes {
		if n == "trial.note.trial_absent" {
			noteRemoved = true
		}
	}
	if !noteRemoved {
		t.Errorf("нет заметки trial.note.trial_absent: %v", rep2.Notes)
	}
	if got, rerr := os.ReadFile(prod); rerr != nil || string(got) != prodContent {
		t.Errorf("рабочий бинарник изменён повторным откатом: err=%v", rerr)
	}
}

func TestRollbackWithoutStateOrFiles(t *testing.T) {
	root := t.TempDir()
	killed := 0
	stubKillPID(t, func(int) error {
		killed++
		return errors.New("process not found")
	})

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback на пустом root: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if rep.Phase != phaseRolledBack {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseRolledBack)
	}
	if killed != 0 {
		t.Errorf("killPID вызван %d раз без PID в состоянии", killed)
	}
	if !fileExists(statePath(root)) {
		t.Error("откат должен записывать состояние (файл состояния отсутствует)")
	}
}

func TestRollbackKillErrorIsNotFatal(t *testing.T) {
	root := t.TempDir()
	if err := saveState(root, State{
		Phase: phaseRunning, TrialPath: trialPath(root), ProductionPath: productionPath(root), PID: 31337,
	}); err != nil {
		t.Fatalf("saveState: %v", err)
	}
	stubProcessAlive(t, func(pid int) bool { return pid == 31337 })
	stubProcessImagePath(t, func(int) (string, error) { return trialPath(root), nil })
	stubKillPID(t, func(int) error { return errors.New("no such process") })

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	found := false
	for _, n := range rep.Notes {
		if n == "trial.note.kill_ignored" {
			found = true
		}
	}
	if !found {
		t.Errorf("нет заметки trial.note.kill_ignored: %v", rep.Notes)
	}
}

// seedRollbackRoot создаёт root с тестовым бинарником и состоянием running/PID.
func seedRollbackRoot(t *testing.T, pid int) (root, trial, prod string) {
	t.Helper()
	root = t.TempDir()
	trial = trialPath(root)
	prod = productionPath(root)
	if err := os.MkdirAll(filepath.Dir(trial), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(trial, []byte("trial binary"), 0o755); err != nil {
		t.Fatalf("write trial: %v", err)
	}
	if err := saveState(root, State{
		Phase: phaseRunning, TrialPath: trial, ProductionPath: prod, PID: pid,
	}); err != nil {
		t.Fatalf("saveState: %v", err)
	}
	return root, trial, prod
}

// TestRollbackDoesNotKillForeignPID: записанный PID принадлежит другому
// процессу — killPID не вызывается, откат завершается штатно (fail-safe).
func TestRollbackDoesNotKillForeignPID(t *testing.T) {
	root, trial, _ := seedRollbackRoot(t, 4321)
	stubProcessAlive(t, func(pid int) bool { return pid == 4321 })
	stubProcessImagePath(t, func(int) (string, error) { return filepath.Join(root, "other.exe"), nil })
	stubKillPID(t, func(int) error {
		t.Error("killPID не должен вызываться для чужого PID")
		return nil
	})

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if !hasNote(rep, "trial.note.foreign_pid") {
		t.Errorf("нет заметки trial.note.foreign_pid: %v", rep.Notes)
	}
	if hasNote(rep, "trial.note.stopped_running") {
		t.Errorf("не должно быть заметки trial.note.stopped_running: %v", rep.Notes)
	}
	if fileExists(trial) {
		t.Errorf("тестовый бинарник не удалён: %s", trial)
	}
	if rep.Phase != phaseRolledBack {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseRolledBack)
	}
	if LoadState(root).PID != 0 {
		t.Errorf("PID не сброшен в состоянии: %+v", LoadState(root))
	}
}

// TestRollbackDoesNotKillWhenImagePathUnavailable: путь образа проверить не
// удалось — fail-safe, killPID не вызывается.
func TestRollbackDoesNotKillWhenImagePathUnavailable(t *testing.T) {
	root, trial, _ := seedRollbackRoot(t, 4322)
	stubProcessAlive(t, func(pid int) bool { return pid == 4322 })
	stubProcessImagePath(t, func(int) (string, error) { return "", errors.New("access denied") })
	stubKillPID(t, func(int) error {
		t.Error("killPID не должен вызываться, если образ процесса не проверить")
		return nil
	})

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if !hasNote(rep, "trial.note.foreign_pid") {
		t.Errorf("нет заметки trial.note.foreign_pid: %v", rep.Notes)
	}
	if fileExists(trial) {
		t.Errorf("тестовый бинарник не удалён: %s", trial)
	}
}

// TestRollbackKillsOnlyTrialBinaryImage: образ процесса — канонический путь
// тестового бинарника (сравнение через samePath, а не строковое равенство) →
// killPID вызывается.
func TestRollbackKillsOnlyTrialBinaryImage(t *testing.T) {
	root, trial, _ := seedRollbackRoot(t, 4323)
	stubProcessAlive(t, func(pid int) bool { return pid == 4323 })
	stubProcessImagePath(t, func(int) (string, error) { return fsutil.CanonicalPath(trial), nil })
	var killed []int
	stubKillPID(t, func(pid int) error { killed = append(killed, pid); return nil })

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if len(killed) != 1 || killed[0] != 4323 {
		t.Errorf("killPID вызван с %v, ожидалось [4323]", killed)
	}
	if !hasNote(rep, "trial.note.stopped_running") {
		t.Errorf("нет заметки trial.note.stopped_running: %v", rep.Notes)
	}
}

// TestStopTrialProcess: таблица решений helper'а (живость/образ/kill).
func TestStopTrialProcess(t *testing.T) {
	root := t.TempDir()
	trial := trialPath(root)
	other := filepath.Join(root, "bin", exeName("other"))
	cases := []struct {
		name       string
		pid        int
		alive      bool
		img        string
		imgErr     error
		killErr    error
		wantKilled bool
		wantNote   string
		wantKills  int
	}{
		{name: "zero_pid", pid: 0, wantNote: "", wantKills: 0},
		{name: "negative_pid", pid: -5, wantNote: "", wantKills: 0},
		{name: "dead", pid: 100, alive: false, wantNote: "trial.note.kill_ignored", wantKills: 0},
		{name: "foreign_image", pid: 100, alive: true, img: other, wantNote: "trial.note.foreign_pid", wantKills: 0},
		{name: "empty_image", pid: 100, alive: true, img: "   ", wantNote: "trial.note.foreign_pid", wantKills: 0},
		{name: "image_error", pid: 100, alive: true, imgErr: errors.New("access denied"), wantNote: "trial.note.foreign_pid", wantKills: 0},
		{name: "matching_image", pid: 100, alive: true, img: trial, wantKilled: true, wantNote: "trial.note.stopped_running", wantKills: 1},
		{name: "kill_error", pid: 100, alive: true, img: trial, killErr: errors.New("boom"), wantNote: "trial.note.kill_ignored", wantKills: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubProcessAlive(t, func(int) bool { return tc.alive })
			stubProcessImagePath(t, func(int) (string, error) { return tc.img, tc.imgErr })
			kills := 0
			stubKillPID(t, func(int) error {
				kills++
				return tc.killErr
			})
			killed, note := stopTrialProcess(tc.pid, trial)
			if killed != tc.wantKilled || note != tc.wantNote || kills != tc.wantKills {
				t.Errorf("stopTrialProcess(%d) = (%v, %q), kills=%d; ожидалось (%v, %q), kills=%d",
					tc.pid, killed, note, kills, tc.wantKilled, tc.wantNote, tc.wantKills)
			}
		})
	}
}

// TestBuildStopsRunningTrialOnlyIfImageMatches: Build при running/PID убивает
// только процесс с образом тестового бинарника; чужой PID не трогает.
func TestBuildStopsRunningTrialOnlyIfImageMatches(t *testing.T) {
	cases := []struct {
		name     string
		img      func(root string) (string, error)
		wantKill bool
		wantNote string
	}{
		{
			name:     "trial_image",
			img:      func(root string) (string, error) { return trialPath(root), nil },
			wantKill: true,
			wantNote: "trial.note.stopped_running",
		},
		{
			name:     "foreign_image",
			img:      func(root string) (string, error) { return filepath.Join(root, "other.exe"), nil },
			wantKill: false,
			wantNote: "trial.note.foreign_pid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			setupBuildEnv(t, fakeGoOpts{})
			stubProcessAlive(t, func(pid int) bool { return pid == 777 })
			stubProcessImagePath(t, func(int) (string, error) { return tc.img(root) })
			killed := 0
			stubKillPID(t, func(int) error {
				killed++
				return nil
			})
			if err := saveState(root, State{
				Phase: phaseRunning, PID: 777, TrialPath: trialPath(root), ProductionPath: productionPath(root),
			}); err != nil {
				t.Fatalf("saveState: %v", err)
			}

			rep, err := Build(context.Background(), root)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if !rep.OK {
				t.Errorf("OK = false: %+v", rep)
			}
			if (killed == 1) != tc.wantKill {
				t.Errorf("killPID вызван %d раз, ожидалось %v", killed, tc.wantKill)
			}
			if !hasNote(rep, tc.wantNote) {
				t.Errorf("нет заметки %s: %v", tc.wantNote, rep.Notes)
			}
			if rep.State.PID != 0 {
				t.Errorf("State.PID = %d, ожидалось 0", rep.State.PID)
			}
		})
	}
}

// TestTrialSleepHelperProcess — helper-процесс для интеграционного теста
// ниже: спит ~10 с и выходит.
func TestTrialSleepHelperProcess(t *testing.T) {
	if os.Getenv("ARES_TRIAL_SLEEP_HELPER") != "1" {
		return
	}
	time.Sleep(10 * time.Second)
}

// TestRollbackDoesNotKillForeignRealProcess: настоящая цепочка ProcessImagePath
// (без подмен processAlive/processImagePath/killPID). Записанный PID — реальный
// посторонний процесс (тестовый бинарник), а не bin/ares-trial(.exe) → Rollback
// его не убивает, процесс остаётся жив.
func TestRollbackDoesNotKillForeignRealProcess(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("ProcessImagePath поддерживается только на Windows и Linux")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTrialSleepHelperProcess$")
	cmd.Env = append(os.Environ(), "ARES_TRIAL_SLEEP_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() {
		_ = selfupdate.KillPID(pid)
		_ = cmd.Wait()
	})

	root, trial, _ := seedRollbackRoot(t, pid)

	rep, err := Rollback(context.Background(), root)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rep.OK {
		t.Errorf("OK = false: %+v", rep)
	}
	if !hasNote(rep, "trial.note.foreign_pid") {
		t.Errorf("нет заметки trial.note.foreign_pid: %v", rep.Notes)
	}
	if !selfupdate.ProcessAlive(pid) {
		t.Error("посторонний процесс (helper) был убит откатом")
	}
	if cmd.ProcessState != nil {
		t.Errorf("helper-процесс завершился: %+v", cmd.ProcessState)
	}
	if fileExists(trial) {
		t.Errorf("тестовый бинарник не удалён: %s", trial)
	}
}

// ---------------------------------------------------------------- 11. Status

func TestStatusRunningFrom(t *testing.T) {
	root := t.TempDir()
	trial := trialPath(root)
	prod := productionPath(root)

	cases := []struct {
		name string
		exe  string
		err  error
		want string
	}{
		{name: "trial", exe: trial, want: "trial"},
		{name: "production", exe: prod, want: "production"},
		{name: "other", exe: filepath.Join(root, "somewhere", expectedExeName("other")), want: "other"},
		{name: "exec_error", err: errors.New("cannot resolve executable"), want: "other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubExecutable(t, func() (string, error) { return tc.exe, tc.err })
			stubProcessAlive(t, func(int) bool { return false })

			rep := Status(root)
			if rep.RunningFrom != tc.want {
				t.Errorf("RunningFrom = %q, ожидалось %q", rep.RunningFrom, tc.want)
			}
			if !rep.OK {
				t.Errorf("OK = false: %+v", rep)
			}
		})
	}
}

func TestStatusDoesNotCreateFiles(t *testing.T) {
	root := t.TempDir()
	stubExecutable(t, func() (string, error) { return trialPath(root), nil })
	stubProcessAlive(t, func(int) bool { return false })

	rep := Status(root)
	if rep.Phase != phaseNone {
		t.Errorf("Phase = %q, ожидалось %q", rep.Phase, phaseNone)
	}
	if rep.TrialExists || rep.ProductionExists {
		t.Errorf("TrialExists/ProductionExists = true на пустом root: %+v", rep)
	}
	if _, err := os.Stat(statePath(root)); !os.IsNotExist(err) {
		t.Errorf("Status создал файл состояния: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "bin")); !os.IsNotExist(err) {
		t.Errorf("Status создал каталог bin/: %v", err)
	}
	// Status не должен убивать процесс и не считает его живым (PID в состоянии отсутствует).
	entries, derr := os.ReadDir(root)
	if derr != nil {
		t.Fatalf("ReadDir: %v", derr)
	}
	if len(entries) != 0 {
		t.Errorf("Status создал файлы в root: %v", entries)
	}
}

// ---------------------------------------------------------------- 12. Format

func TestFormatENandRU(t *testing.T) {
	root := t.TempDir()
	stubExecutable(t, func() (string, error) { return trialPath(root), nil })
	rep := Status(root)

	trial := trialPath(root)
	for _, lang := range []string{"en", "ru"} {
		out := Format(rep, lang)
		if strings.TrimSpace(out) == "" {
			t.Fatalf("Format(%q) вернул пустой вывод", lang)
		}
		if !strings.Contains(out, trial) {
			t.Errorf("Format(%q) не содержит путь к тестовому бинарнику %q:\n%s", lang, trial, out)
		}
		if !strings.Contains(out, productionPath(root)) {
			t.Errorf("Format(%q) не содержит путь к рабочему бинарнику:\n%s", lang, out)
		}
		if strings.Contains(out, "trial.field.") || strings.Contains(out, "trial.title.") ||
			strings.Contains(out, "trial.phase.") {
			t.Errorf("Format(%q) вывел неразвёрнутый ключ i18n:\n%s", lang, out)
		}
	}

	// Отчёт с ошибкой и заметками тоже форматируется без паники и без «сырых» ключей.
	failRoot := t.TempDir()
	setupBuildEnv(t, fakeGoOpts{doctorOut: "not json"})
	failRep, ferr := Build(context.Background(), failRoot)
	if ferr == nil {
		t.Fatal("ожидался провал Build")
	}
	for _, lang := range []string{"en", "ru"} {
		out := Format(failRep, lang)
		if strings.TrimSpace(out) == "" {
			t.Fatalf("Format(%q) пустого отчёта о провале пуст", lang)
		}
		for _, raw := range []string{"trial.note.", "trial.check.", "trial.checks.header", "trial.result.", "trial.field."} {
			if strings.Contains(out, raw) {
				t.Errorf("Format(%q) вывел неразвёрнутый ключ %q:\n%s", lang, raw, out)
			}
		}
		if !strings.Contains(out, trialPath(failRoot)) {
			t.Errorf("Format(%q) не содержит путь к тестовому бинарнику:\n%s", lang, out)
		}
	}
}
