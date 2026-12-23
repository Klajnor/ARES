// Package trial реализует пробный запуск тестовой сборки ARES: сборку
// отдельного бинарника bin/ares-trial(.exe), его health-check (--version и
// doctor --json), запуск отдельным detached-процессом и откат.
//
// Рабочая сборка bin/ares(.exe) этим пакетом НИКОГДА не изменяется и не удаляется.
package trial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ares/internal/buildinfo"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/selfupdate"
)

// Фазы состояния (State.Phase). Пустая строка в файле состояния = PhaseNone в отчёте.
const (
	phaseNone       = "none"
	phaseBuilt      = "built"
	phaseRunning    = "running"
	phaseFailed     = "failed"
	phaseRolledBack = "rolled_back"
)

const (
	binDirName       = "bin"
	productionBinary = "ares"
	trialBinary      = "ares-trial"
	stateFileName    = "ares-trial.json"

	buildTimeout      = 5 * time.Minute
	versionTimeout    = 30 * time.Second
	doctorTimeout     = 60 * time.Second
	launchGracePeriod = 1500 * time.Millisecond

	// maxErrorDetail — сколько символов вывода/ошибки хранить в состоянии и отчёте.
	maxErrorDetail = 2000

	// buildinfoPkgPath — путь пакета buildinfo для -X (модуль называется "ares").
	buildinfoPkgPath = "ares/internal/buildinfo"

	// goNotFoundMessage — тот же текст, что использует runProjectChecks
	// (internal/tools/builtin/self.go), чтобы подсказка была единой.
	goNotFoundMessage = "Go not found (go build/vet/test are impossible). Install Go (on this machine: C:\\Program Files\\Go\\bin) or run `ares setup-go` (or the go_sdk tool, action \"install\")"
)

// Check — результат одной проверки тестовой сборки.
type Check struct {
	Name   string `json:"name"` // "build" | "version" | "doctor" | "launch"
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// State — состояние пробного запуска (файл bin/ares-trial.json).
type State struct {
	Phase          string   `json:"phase"` // "" (нет файла) | "built" | "running" | "failed" | "rolled_back"
	TrialPath      string   `json:"trial_path"`
	ProductionPath string   `json:"production_path"`
	Version        string   `json:"version,omitempty"`
	Commit         string   `json:"commit,omitempty"`
	Branch         string   `json:"branch,omitempty"`
	PID            int      `json:"pid,omitempty"`
	Args           []string `json:"args,omitempty"`
	BuiltAt        string   `json:"built_at,omitempty"`
	StartedAt      string   `json:"started_at,omitempty"`
	VerifiedAt     string   `json:"verified_at,omitempty"`
	RolledBackAt   string   `json:"rolled_back_at,omitempty"`
	Checks         []Check  `json:"checks,omitempty"`
	Error          string   `json:"error,omitempty"`
}

// Report — результат вызова Status/Build/Start/Rollback.
// Notes — список ключей i18n (например "trial.note.production_untouched");
// строки, не начинающиеся с "trial.", выводятся как есть. Format разворачивает ключи.
type Report struct {
	Action           string   `json:"action"` // "status" | "build" | "start" | "rollback"
	OK               bool     `json:"ok"`
	Phase            string   `json:"phase"` // "none" | "built" | "running" | "failed" | "rolled_back"
	State            State    `json:"state"`
	RunningFrom      string   `json:"running_from,omitempty"` // "trial" | "production" | "other" (только status)
	PIDAlive         bool     `json:"pid_alive,omitempty"`
	TrialExists      bool     `json:"trial_exists,omitempty"`
	ProductionExists bool     `json:"production_exists,omitempty"`
	Notes            []string `json:"notes,omitempty"`
	ErrorDetail      string   `json:"error,omitempty"`
}

// StartOptions — параметры Start.
type StartOptions struct {
	Args []string // аргументы тестового ARES; пусто → ["tui"]
	Dir  string   // рабочий каталог запускаемого процесса; пусто → rootDir
}

// Точки инъекции для тестов (подменяются в trial_test.go).
var (
	runProcess    = selfupdate.RunProcess
	goBinary      = selfupdate.FindGoBinary
	processAlive  = selfupdate.ProcessAlive
	killPID       = selfupdate.KillPID
	spawnDetached = spawnDetachedProcess
	nowFn         = time.Now
	executableFn  = os.Executable
	sleepFn       = time.Sleep
)

// ---------------------------------------------------------------- пути

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// TrialPath возвращает путь тестового бинарника (bin/ares-trial(.exe)).
func trialPath(rootDir string) string {
	return filepath.Join(rootDir, binDirName, exeName(trialBinary))
}

// productionPath возвращает путь рабочего бинарника (bin/ares(.exe)).
func productionPath(rootDir string) string {
	return filepath.Join(rootDir, binDirName, exeName(productionBinary))
}

// statePath возвращает путь файла состояния (bin/ares-trial.json).
func statePath(rootDir string) string {
	return filepath.Join(rootDir, binDirName, stateFileName)
}

// ---------------------------------------------------------------- состояние

// LoadState читает состояние пробного запуска. Нет файла или он битый → пустое состояние.
func LoadState(rootDir string) State {
	data, err := os.ReadFile(statePath(rootDir))
	if err != nil {
		return State{}
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}
	}
	return st
}

// saveState атомарно пишет состояние (создавая bin/ при необходимости).
func saveState(rootDir string, st State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Join(rootDir, binDirName), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(statePath(rootDir), data, 0o644)
}

// nowStamp — текущее время в RFC3339 (UTC-независимо, с зоной).
func nowStamp() string {
	return nowFn().Format(time.RFC3339)
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return true
}

// samePath сравнивает пути; на Windows без учёта регистра.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// ---------------------------------------------------------------- Status

// Status возвращает состояние пробного запуска. Ничего не запускает, не убивает
// и не создаёт файлы.
func Status(rootDir string) Report {
	trial := trialPath(rootDir)
	prod := productionPath(rootDir)

	st := LoadState(rootDir)
	phase := st.Phase
	if phase == "" {
		phase = phaseNone
	}
	if st.TrialPath == "" {
		st.TrialPath = trial
	}
	if st.ProductionPath == "" {
		st.ProductionPath = prod
	}
	pidAlive := false
	if st.PID > 0 {
		pidAlive = processAlive(st.PID)
	}
	runningFrom := "other"
	if exe, err := executableFn(); err == nil && exe != "" {
		switch {
		case samePath(exe, trial):
			runningFrom = "trial"
		case samePath(exe, prod):
			runningFrom = "production"
		}
	}
	return Report{
		Action:           "status",
		OK:               true,
		Phase:            phase,
		State:            st,
		RunningFrom:      runningFrom,
		PIDAlive:         pidAlive,
		TrialExists:      fileExists(trial),
		ProductionExists: fileExists(prod),
	}
}

// ---------------------------------------------------------------- Build

// Build собирает тестовый бинарник bin/ares-trial(.exe) из текущего дерева и
// проверяет его (--version и doctor --json). Провал health-check запускает
// авто-откат: тестовый бинарник удаляется, Phase="failed".
func Build(ctx context.Context, rootDir string) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rep := Report{Action: "build"}
	trial := trialPath(rootDir)
	prod := productionPath(rootDir)

	goBin := goBinary()
	if goBin == "" {
		err := errors.New(goNotFoundMessage)
		// Отчёт должен быть информативным и без go: фаза failed, пути и наличие
		// бинарников. Файл состояния при этом не сохраняется.
		st := LoadState(rootDir)
		st.TrialPath = trial
		st.ProductionPath = prod
		st.Phase = phaseFailed
		st.PID = 0
		st.Error = goNotFoundMessage
		rep.Phase = st.Phase
		rep.State = st
		rep.TrialExists = fileExists(trial)
		rep.ProductionExists = fileExists(prod)
		rep.ErrorDetail = err.Error()
		return rep, err
	}

	st := LoadState(rootDir)
	st.TrialPath = trial
	st.ProductionPath = prod

	// Работающий тестовый процесс (на Windows) держит .exe — останавливаем до сборки.
	if st.Phase == phaseRunning && st.PID > 0 && processAlive(st.PID) {
		if kerr := killPID(st.PID); kerr != nil {
			rep.Notes = append(rep.Notes, "trial.note.stop_failed")
		} else {
			rep.Notes = append(rep.Notes, "trial.note.stopped_running")
		}
		st.PID = 0
	}

	// Провенанс: версия/коммит/репозиторий + ветка.
	info := buildinfo.Resolve(ctx, rootDir)
	version := strings.TrimSpace(info.Version)
	if version == "" {
		version = "trial"
	}
	commit := strings.TrimSpace(info.Commit)
	branch := ""
	if br, berr := selfupdate.New(rootDir).CurrentBranch(ctx); berr == nil {
		branch = strings.TrimSpace(br)
	}

	st.Version = version
	st.Commit = commit
	st.Branch = branch

	ldflags := buildLDFlags(info.Repository, info.Upstream, version, commit)
	args := []string{"build", "-ldflags", strings.Join(ldflags, " "), "-o", trial, "./cmd/ares"}

	checks := make([]Check, 0, 3)
	res, berr := runProcess(ctx, goBin, args, rootDir, buildTimeout)
	if berr != nil {
		detail := fsutil.Truncate(combinedOutput(res), maxErrorDetail)
		if d := strings.TrimSpace(detail); d != "" {
			detail = d
		} else {
			detail = fsutil.Truncate(berr.Error(), maxErrorDetail)
		}
		checks = append(checks, Check{Name: "build", OK: false, Detail: detail})
		st.Checks = checks
		// Устаревший тестовый бинарник от предыдущей успешной сборки удаляем,
		// чтобы он не выглядел результатом этой (неуспешной) сборки.
		removeTrialBinary(trial)
		st.Phase = phaseFailed
		st.PID = 0
		st.Error = detail
		if serr := saveState(rootDir, st); serr != nil {
			rep.ErrorDetail = serr.Error()
			return rep, serr
		}
		err := fmt.Errorf("trial build failed: %s", detail)
		rep.Phase = st.Phase
		rep.State = st
		rep.ErrorDetail = err.Error()
		return rep, err
	}
	checks = append(checks, Check{Name: "build", OK: true})

	// Health-check 1: --version.
	vres, verr := runProcess(ctx, trial, []string{"--version"}, rootDir, versionTimeout)
	vout := combinedOutput(vres)
	vOK := verr == nil && !vres.TimedOut && vres.ExitCode == 0 && strings.Contains(vout, "Version:")
	if vOK {
		checks = append(checks, Check{Name: "version", OK: true})
	} else {
		detail := fsutil.Truncate(vout, maxErrorDetail)
		if strings.TrimSpace(detail) == "" {
			detail = fsutil.Truncate(errText(verr), maxErrorDetail)
		}
		checks = append(checks, Check{Name: "version", OK: false, Detail: detail})
	}

	// Health-check 2: doctor --json (код 0 или 1 допустим; stdout — JSON с непустым version).
	// Выполняется всегда: отчёт содержит обе проверки даже при провале --version.
	dres, derr := runProcess(ctx, trial, []string{"doctor", "--json"}, rootDir, doctorTimeout)
	dOK, dDetail := verifyDoctorJSON(dres, derr)
	if dOK {
		checks = append(checks, Check{Name: "doctor", OK: true})
	} else {
		checks = append(checks, Check{Name: "doctor", OK: false, Detail: dDetail})
	}

	st.Checks = checks
	failed := ""
	for _, c := range checks {
		if !c.OK {
			failed = c.Name
			if strings.TrimSpace(c.Detail) != "" {
				failed = c.Name + ": " + c.Detail
			}
			break
		}
	}
	if failed != "" {
		// Авто-откат: тестовый бинарник удаляем, состояние помечаем failed.
		removeTrialBinary(trial)
		st.Phase = phaseFailed
		st.PID = 0
		st.Error = failed
		if serr := saveState(rootDir, st); serr != nil {
			rep.ErrorDetail = serr.Error()
			return rep, serr
		}
		rep.Notes = append(rep.Notes, "trial.note.auto_rollback")
		err := fmt.Errorf("trial health-check failed: %s", failed)
		rep.Phase = st.Phase
		rep.State = st
		rep.ErrorDetail = err.Error()
		return rep, err
	}

	st.Phase = phaseBuilt
	st.BuiltAt = nowStamp()
	st.VerifiedAt = nowStamp()
	st.Error = ""
	st.PID = 0
	if serr := saveState(rootDir, st); serr != nil {
		rep.ErrorDetail = serr.Error()
		return rep, serr
	}
	rep.OK = true
	rep.Phase = st.Phase
	rep.State = st
	rep.TrialExists = fileExists(trial)
	rep.ProductionExists = fileExists(prod)
	return rep, nil
}

// buildLDFlags собирает -ldflags как scripts/build.ps1: -s -w + -X для провенанса.
func buildLDFlags(repository, upstream, version, commit string) []string {
	ldflags := []string{"-s", "-w"}
	if v := ldValue(repository); v != "" {
		ldflags = append(ldflags, "-X", buildinfoPkgPath+".Repository="+v)
	}
	if v := ldValue(upstream); v != "" {
		ldflags = append(ldflags, "-X", buildinfoPkgPath+".Upstream="+v)
	}
	if v := ldValue(version); v != "" {
		ldflags = append(ldflags, "-X", buildinfoPkgPath+".Version="+v)
	}
	if v := ldValue(commit); v != "" {
		ldflags = append(ldflags, "-X", buildinfoPkgPath+".Commit="+v)
	}
	return ldflags
}

// ldValue нормализует значение для -X: пробелы (и переводы строк) → "_",
// т.к. строка ldflags режется по пробелам.
func ldValue(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), "_")
}

// verifyDoctorJSON проверяет ответ `doctor --json`: код 0 или 1 допустим,
// stdout обязан быть JSON-объектом с непустым строковым полем "version".
func verifyDoctorJSON(res selfupdate.CmdResult, err error) (bool, string) {
	if res.TimedOut {
		return false, "doctor --json timed out"
	}
	if res.ExitCode != 0 && res.ExitCode != 1 {
		detail := fsutil.Truncate(combinedOutput(res), maxErrorDetail)
		if strings.TrimSpace(detail) == "" {
			detail = fsutil.Truncate(errText(err), maxErrorDetail)
		}
		return false, detail
	}
	if err != nil && res.ExitCode != 1 {
		// Код 1 допустим (есть критичные проблемы окружения), остальные ошибки — нет.
		if _, isExit := err.(*selfupdate.ExitError); !isExit {
			return false, fsutil.Truncate(err.Error(), maxErrorDetail)
		}
	}
	var payload struct {
		Version string `json:"version"`
	}
	stdout := strings.TrimSpace(res.Stdout)
	if stdout == "" {
		return false, "doctor --json printed nothing to stdout"
	}
	if jerr := json.Unmarshal([]byte(stdout), &payload); jerr != nil {
		return false, fsutil.Truncate(fmt.Sprintf("doctor --json output is not JSON: %v: %s", jerr, stdout), maxErrorDetail)
	}
	if strings.TrimSpace(payload.Version) == "" {
		return false, "doctor --json output has empty version"
	}
	return true, ""
}

// combinedOutput склеивает stdout и stderr результата запуска.
func combinedOutput(res selfupdate.CmdResult) string {
	parts := make([]string, 0, 2)
	if s := strings.TrimSpace(res.Stdout); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(res.Stderr); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n")
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// removeTrialBinary удаляет тестовый бинарник (best-effort) и сообщает, удалён ли он.
func removeTrialBinary(path string) bool {
	if !fileExists(path) {
		return false
	}
	return os.Remove(path) == nil
}

// ---------------------------------------------------------------- Start

// Start собирает и проверяет тестовую сборку (Build), затем запускает её
// отдельным detached-процессом. Если процесс не выжил после старта — авто-откат.
func Start(ctx context.Context, rootDir string, opts StartOptions) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	buildRep, berr := Build(ctx, rootDir)
	buildRep.Action = "start"
	if berr != nil {
		buildRep.ErrorDetail = errText(berr)
		return buildRep, berr
	}

	trial := trialPath(rootDir)
	prod := productionPath(rootDir)
	st := buildRep.State
	st.TrialPath = trial
	st.ProductionPath = prod

	args := make([]string, 0, len(opts.Args))
	for _, a := range opts.Args {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}
	if len(args) == 0 {
		args = []string{"tui"}
	}
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = rootDir
	}

	notes := append([]string{}, buildRep.Notes...)

	pid, serr := spawnDetached(trial, args, dir)
	if serr != nil {
		return startFailed(ctx, rootDir, st, notes, args, trial, prod,
			fmt.Sprintf("cannot start trial binary %s: %v", trial, serr))
	}

	sleepFn(launchGracePeriod)
	if !processAlive(pid) {
		return startFailed(ctx, rootDir, st, notes, args, trial, prod,
			fmt.Sprintf("trial ARES exited right after start; run `%s` in a terminal to see the error",
				strings.TrimSpace(trial+" "+strings.Join(args, " "))))
	}

	st.Phase = phaseRunning
	st.PID = pid
	st.Args = args
	st.StartedAt = nowStamp()
	st.Error = ""
	st.Checks = append(st.Checks, Check{Name: "launch", OK: true})
	if serr := saveState(rootDir, st); serr != nil {
		rep := Report{
			Action: "start", OK: false, Phase: st.Phase, State: st,
			TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
			ErrorDetail: serr.Error(),
		}
		return rep, serr
	}

	notes = append(notes, "trial.note.start_verify", "trial.note.start_rollback")
	return Report{
		Action:           "start",
		OK:               true,
		Phase:            st.Phase,
		State:            st,
		PIDAlive:         true,
		TrialExists:      fileExists(trial),
		ProductionExists: fileExists(prod),
		Notes:            notes,
	}, nil
}

// startFailed фиксирует неудачный запуск: Check{launch,false}, авто-откат
// (удаление тестового бинарника), Phase="failed", состояние сохраняется.
func startFailed(_ context.Context, rootDir string, st State, notes []string, args []string,
	trial, prod, reason string) (Report, error) {
	st.Checks = append(st.Checks, Check{Name: "launch", OK: false, Detail: fsutil.Truncate(reason, maxErrorDetail)})
	st.Phase = phaseFailed
	st.PID = 0
	st.Args = args
	st.Error = fsutil.Truncate(reason, maxErrorDetail)
	notes = append(notes, "trial.note.auto_rollback")
	err := errors.New(st.Error)
	// Сначала удаляем тестовый бинарник, затем сохраняем состояние.
	removeTrialBinary(trial)
	if serr := saveState(rootDir, st); serr != nil {
		return Report{
			Action: "start", OK: false, Phase: st.Phase, State: st,
			Notes: notes, ErrorDetail: serr.Error(),
		}, serr
	}
	return Report{
		Action:           "start",
		OK:               false,
		Phase:            st.Phase,
		State:            st,
		TrialExists:      fileExists(trial),
		ProductionExists: fileExists(prod),
		Notes:            notes,
		ErrorDetail:      err.Error(),
	}, err
}

// ---------------------------------------------------------------- Rollback

// Rollback останавливает тестовый процесс и удаляет тестовый бинарник.
// Идемпотентен и работает даже без файла состояния. Рабочий бинарник не трогается.
func Rollback(ctx context.Context, rootDir string) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	_ = ctx // контекст оставлен для симметрии API и будущих операций

	trial := trialPath(rootDir)
	prod := productionPath(rootDir)
	rep := Report{Action: "rollback"}

	st := LoadState(rootDir)
	if st.TrialPath == "" {
		st.TrialPath = trial
	}
	if st.ProductionPath == "" {
		st.ProductionPath = prod
	}

	notes := make([]string, 0, 4)
	if st.PID > 0 {
		if kerr := killPID(st.PID); kerr != nil {
			// Процесс уже не запущен — для отката это не ошибка.
			notes = append(notes, "trial.note.kill_ignored")
		} else {
			notes = append(notes, "trial.note.stopped_running")
		}
	}

	if fileExists(trial) {
		if rerr := os.Remove(trial); rerr != nil {
			err := fmt.Errorf("cannot remove trial binary %s: %v (close the trial ARES window and run `ares trial rollback` again)", trial, rerr)
			rep.Phase = phaseOfState(st)
			rep.State = st
			rep.TrialExists = true
			rep.ProductionExists = fileExists(prod)
			rep.Notes = append(notes, "trial.note.production_untouched")
			rep.ErrorDetail = err.Error()
			return rep, err
		}
		notes = append(notes, "trial.note.trial_removed")
	} else {
		notes = append(notes, "trial.note.trial_absent")
	}

	st.PID = 0
	st.Phase = phaseRolledBack
	st.RolledBackAt = nowStamp()
	st.Error = ""
	st.Args = nil
	if serr := saveState(rootDir, st); serr != nil {
		rep.Phase = phaseRolledBack
		rep.State = st
		rep.Notes = notes
		rep.ErrorDetail = serr.Error()
		return rep, serr
	}
	notes = append(notes, "trial.note.production_untouched")

	return Report{
		Action:           "rollback",
		OK:               true,
		Phase:            st.Phase,
		State:            st,
		TrialExists:      fileExists(trial),
		ProductionExists: fileExists(prod),
		Notes:            notes,
	}, nil
}

// phaseOfState возвращает фазу состояния для отчёта (пустая → "none").
func phaseOfState(st State) string {
	if st.Phase == "" {
		return phaseNone
	}
	return st.Phase
}

// ---------------------------------------------------------------- Format

// Format возвращает локализованный человекочитаемый текст отчёта.
// Ключи i18n: trial.title.*, trial.result.*, trial.phase.*, trial.field.*,
// trial.check.*, trial.checks.header, trial.notes.header, trial.note.*.
func Format(rep Report, lang string) string {
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	var b strings.Builder
	line := func(s string) {
		b.WriteString(s)
		b.WriteString("\n")
	}

	line(i18n.T(lang, reportTitleKey(rep.Action)))
	if rep.OK {
		line(i18n.T(lang, "trial.result.ok"))
	} else {
		line(i18n.T(lang, "trial.result.fail"))
	}
	line(i18n.T(lang, "trial.field.phase", phaseLabel(lang, rep.Phase)))

	st := rep.State
	if st.TrialPath != "" {
		line(i18n.T(lang, "trial.field.trial_path", st.TrialPath))
	}
	if st.ProductionPath != "" {
		line(i18n.T(lang, "trial.field.production_path", st.ProductionPath))
	}
	if rep.Action == "status" {
		line(i18n.T(lang, "trial.field.trial_exists", yesNo(lang, rep.TrialExists)))
		line(i18n.T(lang, "trial.field.production_exists", yesNo(lang, rep.ProductionExists)))
		line(i18n.T(lang, "trial.field.running_from", runningFromLabel(lang, rep.RunningFrom)))
	}
	if st.Version != "" {
		line(i18n.T(lang, "trial.field.version", st.Version))
	}
	if st.Commit != "" {
		line(i18n.T(lang, "trial.field.commit", st.Commit))
	}
	if st.Branch != "" {
		line(i18n.T(lang, "trial.field.branch", st.Branch))
	}
	if len(st.Args) > 0 {
		line(i18n.T(lang, "trial.field.args", strings.Join(st.Args, " ")))
	}
	if st.PID > 0 {
		aliveKey := "trial.pid.dead"
		if rep.PIDAlive {
			aliveKey = "trial.pid.alive"
		}
		line(i18n.T(lang, "trial.field.pid", st.PID, i18n.T(lang, aliveKey)))
	}
	if st.BuiltAt != "" {
		line(i18n.T(lang, "trial.field.built_at", st.BuiltAt))
	}
	if st.StartedAt != "" {
		line(i18n.T(lang, "trial.field.started_at", st.StartedAt))
	}
	if st.VerifiedAt != "" {
		line(i18n.T(lang, "trial.field.verified_at", st.VerifiedAt))
	}
	if st.RolledBackAt != "" {
		line(i18n.T(lang, "trial.field.rolled_back_at", st.RolledBackAt))
	}

	if len(st.Checks) > 0 {
		line(i18n.T(lang, "trial.checks.header"))
		for _, c := range st.Checks {
			key := "trial.check.fail"
			if c.OK {
				key = "trial.check.ok"
			}
			text := i18n.T(lang, key, checkLabel(lang, c.Name))
			if d := strings.TrimSpace(c.Detail); d != "" {
				text += " — " + strings.Join(strings.Fields(d), " ")
			}
			line("  " + text)
		}
	}

	if notes := noteTexts(rep.Notes, lang); len(notes) > 0 {
		line(i18n.T(lang, "trial.notes.header"))
		for _, n := range notes {
			line("  - " + n)
		}
	}

	if e := strings.TrimSpace(rep.ErrorDetail); e != "" {
		line(i18n.T(lang, "trial.field.error", e))
	}
	return b.String()
}

// noteTexts разворачивает ключи i18n в тексте заметок; прочие строки остаются как есть.
func noteTexts(notes []string, lang string) []string {
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if strings.HasPrefix(n, "trial.") {
			out = append(out, i18n.T(lang, n))
			continue
		}
		out = append(out, n)
	}
	return out
}

func reportTitleKey(action string) string {
	switch action {
	case "build":
		return "trial.title.build"
	case "start":
		return "trial.title.start"
	case "rollback":
		return "trial.title.rollback"
	default:
		return "trial.title.status"
	}
}

func phaseLabel(lang, phase string) string {
	switch phase {
	case "", phaseNone:
		return i18n.T(lang, "trial.phase.none")
	case phaseBuilt, phaseRunning, phaseFailed, phaseRolledBack:
		return i18n.T(lang, "trial.phase."+phase)
	default:
		return phase
	}
}

func runningFromLabel(lang, from string) string {
	switch from {
	case "trial", "production":
		return i18n.T(lang, "trial.running_from."+from)
	default:
		return i18n.T(lang, "trial.running_from.other")
	}
}

func checkLabel(lang, name string) string {
	switch name {
	case "build", "version", "doctor", "launch":
		return i18n.T(lang, "trial.check."+name)
	default:
		return name
	}
}

func yesNo(lang string, v bool) string {
	if v {
		return i18n.T(lang, "trial.bool.yes")
	}
	return i18n.T(lang, "trial.bool.no")
}
