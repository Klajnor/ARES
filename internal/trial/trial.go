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
	"ares/internal/security"
	"ares/internal/selfupdate"
	"ares/internal/updater"
)

// Фазы состояния (State.Phase). Пустая строка в файле состояния = PhaseNone в отчёте.
const (
	phaseNone       = "none"
	phaseBuilt      = "built"
	phaseRunning    = "running"
	phaseFailed     = "failed"
	phaseRolledBack = "rolled_back"
	phaseAccepted   = "accepted"
	phaseReworked   = "reworked"
)

const (
	binDirName       = "bin"
	productionBinary = "ares"
	trialBinary      = "ares-trial"
	stateFileName    = "ares-trial.json"

	buildTimeout      = 5 * time.Minute
	vetCheckTimeout   = 5 * time.Minute
	testCheckTimeout  = 20 * time.Minute
	versionTimeout    = 30 * time.Second
	doctorTimeout     = 60 * time.Second
	launchGracePeriod = 1500 * time.Millisecond
	gitTimeout        = 120 * time.Second
	// rollbackTimeout — таймаут откатных git-операций (независимый от отмены ctx контекст).
	rollbackTimeout = 30 * time.Second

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
	Phase          string   `json:"phase"` // "" (нет файла) | "built" | "running" | "failed" | "rolled_back" | "accepted" | "reworked"
	TrialPath      string   `json:"trial_path"`
	ProductionPath string   `json:"production_path"`
	Version        string   `json:"version,omitempty"`
	Commit         string   `json:"commit,omitempty"`
	Branch         string   `json:"branch,omitempty"`
	SessionID      string   `json:"session_id,omitempty"`
	PID            int      `json:"pid,omitempty"`
	Args           []string `json:"args,omitempty"`
	BuiltAt        string   `json:"built_at,omitempty"`
	StartedAt      string   `json:"started_at,omitempty"`
	VerifiedAt     string   `json:"verified_at,omitempty"`
	RolledBackAt   string   `json:"rolled_back_at,omitempty"`
	AcceptedAt     string   `json:"accepted_at,omitempty"`
	ReworkedAt     string   `json:"reworked_at,omitempty"`
	Checks         []Check  `json:"checks,omitempty"`
	Error          string   `json:"error,omitempty"`
}

// Report — результат вызова Status/Build/Start/Rollback/Accept/Rework.
// Notes — список ключей i18n (например "trial.note.production_untouched");
// строки, не начинающиеся с "trial.", выводятся как есть. Format разворачивает ключи.
type Report struct {
	Action           string   `json:"action"` // "status" | "build" | "start" | "rollback" | "accept" | "rework"
	OK               bool     `json:"ok"`
	Phase            string   `json:"phase"` // "none" | "built" | "running" | "failed" | "rolled_back" | "accepted" | "reworked"
	State            State    `json:"state"`
	RunningFrom      string   `json:"running_from,omitempty"` // "trial" | "production" | "other" (только status)
	PIDAlive         bool     `json:"pid_alive,omitempty"`
	TrialExists      bool     `json:"trial_exists,omitempty"`
	ProductionExists bool     `json:"production_exists,omitempty"`
	Notes            []string `json:"notes,omitempty"`
	ErrorDetail      string   `json:"error,omitempty"`
}

// BuildOptions — параметры BuildWithOptions.
type BuildOptions struct {
	SessionID string // сессия ARES, из которой собрана тестовая версия
}

// StartOptions — параметры Start.
type StartOptions struct {
	Args      []string // аргументы тестового ARES; пусто → ["tui"]
	Dir       string   // рабочий каталог запускаемого процесса; пусто → rootDir
	SessionID string   // сессия ARES, из которой собрана тестовая версия
}

// Точки инъекции для тестов (подменяются в trial_test.go).
var (
	runProcess       = selfupdate.RunProcess
	runGit           = runGitDefault
	goBinary         = selfupdate.FindGoBinary
	processAlive     = selfupdate.ProcessAlive
	killPID          = selfupdate.KillPID
	processImagePath = selfupdate.ProcessImagePath
	spawnDetached    = spawnDetachedProcess
	nowFn            = time.Now
	executableFn     = os.Executable
	sleepFn          = time.Sleep
	buildProduction  = buildProductionBinary
	acceptChecks     = runAcceptChecks
)

// runAcceptChecks запускает проверки перед принятием (go build/vet/test ./...) в rootDir; fail-fast.
func runAcceptChecks(ctx context.Context, rootDir string) error {
	goBin := goBinary()
	if goBin == "" {
		return trialErr("trial.error.checks", goNotFoundMessage)
	}
	steps := []struct {
		name    string
		args    []string
		timeout time.Duration
	}{
		{"build", []string{"build", "./..."}, buildTimeout},
		{"vet", []string{"vet", "./..."}, vetCheckTimeout},
		{"test", []string{"test", "./..."}, testCheckTimeout},
	}
	for _, step := range steps {
		res, berr := runProcess(ctx, goBin, step.args, rootDir, step.timeout)
		if berr != nil || res.ExitCode != 0 || res.TimedOut {
			detail := combinedOutput(res)
			if strings.TrimSpace(detail) == "" {
				detail = sanitizeDetail(errText(berr))
			}
			return trialErr("trial.error.checks", step.name+": "+fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
		}
	}
	return nil
}

// runGitDefault запускает git без интерактивного ввода пароля/логина.
func runGitDefault(ctx context.Context, rootDir string, args ...string) (selfupdate.CmdResult, error) {
	return selfupdate.RunProcessEnv(ctx, "git", args, rootDir, gitTimeout, []string{"GIT_TERMINAL_PROMPT=0"})
}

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

// TrialBinaryPath возвращает путь тестового бинарника (bin/ares-trial(.exe)).
func TrialBinaryPath(rootDir string) string { return trialPath(rootDir) }

// ProductionBinaryPath возвращает путь рабочего бинарника (bin/ares(.exe)).
func ProductionBinaryPath(rootDir string) string { return productionPath(rootDir) }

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

// samePath сравнивает пути по каноническим реальным путям (раскрывая symlink
// и 8.3 short names на Windows), на Windows без учёта регистра.
func samePath(a, b string) bool {
	return fsutil.SamePath(a, b)
}

// stopTrialProcess останавливает записанный тестовый процесс, только если он
// действительно является тестовой сборкой (образ процесса совпадает с
// trialPath). Fail-safe: если PID принадлежит другому процессу или путь образа
// проверить не удалось, процесс не убивается.
// Заметки: "" (pid <= 0), trial.note.kill_ignored (не запущен / kill не удался),
// trial.note.foreign_pid (чужой PID или образ не проверить),
// trial.note.stopped_running (остановлен).
func stopTrialProcess(pid int, trialPath string) (killed bool, note string) {
	if pid <= 0 {
		return false, ""
	}
	if !processAlive(pid) {
		return false, "trial.note.kill_ignored"
	}
	return stopTrialProcessAlive(pid, trialPath)
}

// stopTrialProcessAlive — stopTrialProcess без проверки живости PID (для мест,
// где живость уже проверена вызывающим кодом).
func stopTrialProcessAlive(pid int, trialPath string) (killed bool, note string) {
	img, err := processImagePath(pid)
	if err != nil || strings.TrimSpace(img) == "" || !samePath(img, trialPath) {
		return false, "trial.note.foreign_pid"
	}
	if kerr := killPID(pid); kerr != nil {
		return false, "trial.note.kill_ignored"
	}
	return true, "trial.note.stopped_running"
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
	return BuildWithOptions(ctx, rootDir, BuildOptions{})
}

// BuildWithOptions — Build с параметрами (SessionID записывается в состояние).
func BuildWithOptions(ctx context.Context, rootDir string, opts BuildOptions) (Report, error) {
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
		clearFinalTimestamps(&st)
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
	if sid := strings.TrimSpace(opts.SessionID); sid != "" {
		st.SessionID = sid
	}

	// Работающий тестовый процесс (на Windows) держит .exe — останавливаем до сборки.
	if st.Phase == phaseRunning && st.PID > 0 && processAlive(st.PID) {
		killed, note := stopTrialProcessAlive(st.PID, trial)
		if killed {
			rep.Notes = append(rep.Notes, "trial.note.stopped_running")
		} else if note == "trial.note.kill_ignored" {
			// процесс был жив, но kill не удался — предупреждение, как раньше
			rep.Notes = append(rep.Notes, "trial.note.stop_failed")
		} else {
			// trial.note.foreign_pid — записанный PID принадлежит другому процессу, не убиваем
			rep.Notes = append(rep.Notes, note)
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
	// Windows VERSIONINFO-ресурс (.syso) до сборки: FileVersion/ProductVersion в
	// свойствах exe совпадают с версией сборки (не-Windows и фикстуры без cmd/ares — no-op).
	var res selfupdate.CmdResult
	berr := writeWindowsVersionResources(rootDir, version, commit)
	if berr == nil {
		res, berr = runProcess(ctx, goBin, args, rootDir, buildTimeout)
	}
	if berr != nil {
		detail := fsutil.Truncate(combinedOutput(res), maxErrorDetail)
		if d := strings.TrimSpace(detail); d != "" {
			detail = d
		} else {
			detail = fsutil.Truncate(sanitizeDetail(berr.Error()), maxErrorDetail)
		}
		checks = append(checks, Check{Name: "build", OK: false, Detail: detail})
		st.Checks = checks
		// Устаревший тестовый бинарник от предыдущей успешной сборки удаляем,
		// чтобы он не выглядел результатом этой (неуспешной) сборки.
		removeTrialBinary(trial)
		st.Phase = phaseFailed
		st.PID = 0
		clearFinalTimestamps(&st)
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
			detail = fsutil.Truncate(sanitizeDetail(errText(verr)), maxErrorDetail)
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
		clearFinalTimestamps(&st)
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
	clearFinalTimestamps(&st)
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
			detail = fsutil.Truncate(sanitizeDetail(errText(err)), maxErrorDetail)
		}
		return false, detail
	}
	if err != nil && res.ExitCode != 1 {
		// Код 1 допустим (есть критичные проблемы окружения), остальные ошибки — нет.
		if _, isExit := err.(*selfupdate.ExitError); !isExit {
			return false, fsutil.Truncate(sanitizeDetail(err.Error()), maxErrorDetail)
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
		return false, fsutil.Truncate(sanitizeDetail(fmt.Sprintf("doctor --json output is not JSON: %v: %s", jerr, stdout)), maxErrorDetail)
	}
	if strings.TrimSpace(payload.Version) == "" {
		return false, "doctor --json output has empty version"
	}
	return true, ""
}

// combinedOutput склеивает stdout и stderr результата запуска и маскирует секреты.
func combinedOutput(res selfupdate.CmdResult) string {
	parts := make([]string, 0, 2)
	if s := strings.TrimSpace(res.Stdout); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(res.Stderr); s != "" {
		parts = append(parts, s)
	}
	return sanitizeDetail(strings.Join(parts, "\n"))
}

// sanitizeDetail маскирует секреты (userinfo URL, известные токены) в выводе команд
// перед записью в ошибки, состояние и отчёт.
func sanitizeDetail(s string) string {
	return security.Redact(security.MaskURLs(s))
}

// clearFinalTimestamps сбрасывает метки завершения прошлого цикла при новой сборке.
func clearFinalTimestamps(st *State) {
	st.AcceptedAt = ""
	st.ReworkedAt = ""
	st.RolledBackAt = ""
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

	buildRep, berr := BuildWithOptions(ctx, rootDir, BuildOptions{SessionID: opts.SessionID})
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
		if _, note := stopTrialProcess(st.PID, trial); note != "" {
			// Процесс уже не запущен / чужой PID / остановлен — для отката это не ошибка.
			notes = append(notes, note)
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

// ---------------------------------------------------------------- Accept

// Accept принимает изменения пробной сборки: вливает ветку эволюции в главную
// ветку (main/master), пересобирает рабочий бинарник bin/ares(.exe) из главной
// ветки и проверяет его (--version), затем пушит ветки в origin (если remote настроен).
//
// Порядок: проверка чистого дерева → проверки refs (rev-parse main, remote,
// merge-base, branchMoved) → checkout главной ветки → merge --no-ff --no-commit →
// проверки go build/vet/test на смерженном дереве → merge-коммит → сборка и проверка
// prod-бинаря → push ветки и главной ветки в origin. При красных проверках, отмене ctx
// или ошибке merge/commit незакоммиченный merge откатывается с НЕзависимым от отмены
// контекстом (reset --hard <main до merge>, возврат на исходную ветку), push и сборка
// не выполняются. При любой другой ошибке после checkout main (already_merged-проверки,
// сборка, push, saveState) main не сбрасывается, но HEAD возвращается на исходную ветку
// (ошибка возврата не маскирует исходную). Путь already_merged (повтор/восстановление)
// тоже прогоняет acceptChecks перед сборкой и push; при красных проверках локальный
// main остаётся, но в origin ничего не пушится. При ошибке push локальный merge
// сохраняется (идемпотентный повтор: ветка уже влита, проверки, сборка и push
// повторяются). Для no_branch (ветка пуста/main/master) git-merge не выполняется, но
// чистота дерева и acceptChecks требуются. Фаза accepted — идемпотентный успех.
func Accept(ctx context.Context, rootDir string) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trial := trialPath(rootDir)
	prod := productionPath(rootDir)
	st := LoadState(rootDir)
	if st.TrialPath == "" {
		st.TrialPath = trial
	}
	if st.ProductionPath == "" {
		st.ProductionPath = prod
	}
	if st.Phase == phaseAccepted {
		return Report{
			Action: "accept", OK: true, Phase: st.Phase, State: st,
			TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
		}, nil
	}
	fail := func(err error, notes []string) (Report, error) {
		return Report{
			Action: "accept", OK: false, Phase: phaseOfState(st), State: st,
			TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
			Notes: notes, ErrorDetail: err.Error(),
		}, err
	}
	if st.Phase != phaseBuilt && st.Phase != phaseRunning {
		return fail(trialErr("trial.error.not_trial", phaseOfState(st)), nil)
	}
	notes := make([]string, 0, 6)
	// Accept меняет ветку/HEAD/remote в rootDir: кэш git-данных buildinfo должен
	// быть сброшен и до сборки (buildProductionBinary зовёт Resolve), и на любом
	// выходе (включая частичные checkout/merge перед ошибкой).
	defer buildinfo.ResetCache()

	branch := strings.TrimSpace(st.Branch)
	noBranch := branch == "" || branch == "main" || branch == "master"
	hasRemote := false
	mainBranch := ""
	cur := ""
	// restoreBranch возвращает исходную ветку после переключения на main
	// (независимый от отмены ctx контекст). Пустой cur или сама main-ветка — no-op.
	restoreBranch := func() error {
		if cur == "" || cur == mainBranch {
			return nil
		}
		rctx, cancel := context.WithTimeout(context.Background(), rollbackTimeout)
		defer cancel()
		res, err := runGit(rctx, rootDir, "checkout", cur)
		if err != nil {
			return gitError("checkout "+cur, res, err)
		}
		return nil
	}
	// failRestore: при ошибке после успешного checkout main возвращает исходную
	// ветку без сброса main (сброс — только у rollbackMerge для стадий после
	// merge). Ошибка возврата не маскирует исходную: она добавляется к ней.
	failRestore := func(err error) (Report, error) {
		if rerr := restoreBranch(); rerr != nil {
			err = fmt.Errorf("%w; %s", err, trialErr("trial.error.restoreBranch", cur, rerr))
		}
		return fail(err, notes)
	}
	// runChecks гарантирует ровно один вызов acceptChecks за Accept и учитывает отмену ctx
	// (даже если стаб проверок вернул nil при уже отменённом ctx).
	checksDone := false
	runChecks := func() error {
		if checksDone {
			return nil
		}
		checksDone = true
		if err := acceptChecks(ctx, rootDir); err != nil {
			return err
		}
		return ctx.Err()
	}
	if noBranch {
		notes = append(notes, "trial.note.no_branch")
		if selfupdate.New(rootDir).IsRepo(ctx) {
			res, err := runGit(ctx, rootDir, "status", "--porcelain")
			if err != nil {
				return fail(gitError("status", res, err), notes)
			}
			if strings.TrimSpace(res.Stdout) != "" {
				return fail(trialErr("trial.error.dirty"), notes)
			}
		}
		if err := runChecks(); err != nil {
			return fail(err, notes)
		}
	} else {
		if !selfupdate.New(rootDir).IsRepo(ctx) {
			return fail(trialErr("trial.error.not_git", rootDir), notes)
		}
		mainBranch = mainBranchName(ctx, rootDir)
		if mainBranch == "" {
			return fail(trialErr("trial.error.no_main"), notes)
		}
		res, err := runGit(ctx, rootDir, "status", "--porcelain")
		if err != nil {
			return fail(gitError("status", res, err), notes)
		}
		if strings.TrimSpace(res.Stdout) != "" {
			return fail(trialErr("trial.error.dirty"), notes)
		}
		var cerr error
		cur, cerr = currentBranchName(ctx, rootDir)
		if cerr != nil {
			return fail(gitError("rev-parse --abbrev-ref HEAD", selfupdate.CmdResult{}, cerr), notes)
		}
		// Проверки только читают refs — до checkout main: при ошибке HEAD остаётся
		// на исходной ветке, возвращать её не нужно.
		oldRes, oldErr := runGit(ctx, rootDir, "rev-parse", mainBranch)
		oldMainSHA := strings.TrimSpace(oldRes.Stdout)
		if oldErr != nil || oldMainSHA == "" {
			if oldErr == nil {
				oldErr = errors.New("empty main commit sha")
			}
			return fail(gitError("rev-parse "+mainBranch, oldRes, oldErr), notes)
		}
		var herr error
		hasRemote, herr = hasOriginRemote(ctx, rootDir)
		if herr != nil {
			return fail(gitError("remote", selfupdate.CmdResult{}, herr), notes)
		}
		merged, ares, merr := isAncestor(ctx, rootDir, branch, mainBranch)
		if merr != nil {
			return fail(gitError("merge-base --is-ancestor", ares, merr), notes)
		}
		// Принимаем только проверенный коммит: если ветка ушла вперёд после
		// сборки пробной версии, её нужно пересобрать и проверить заново.
		if !merged {
			if want := strings.TrimSpace(st.Commit); want != "" {
				res, verr := runGit(ctx, rootDir, "rev-parse", branch)
				if verr != nil {
					return fail(gitError("rev-parse "+branch, res, verr), notes)
				}
				if got := strings.TrimSpace(res.Stdout); !commitMatches(got, want) {
					return fail(trialErr("trial.error.branchMoved", branch, want, got), notes)
				}
			}
		}
		if cur != mainBranch {
			if res, err := runGit(ctx, rootDir, "checkout", mainBranch); err != nil {
				return fail(gitError("checkout "+mainBranch, res, err), notes)
			}
		}
		// rollbackMerge откатывает незакоммиченный merge к oldMainSHA и возвращает исходную
		// ветку. Контекст — независимый от отмены внешнего ctx (30 с), иначе откат при
		// отменённом ctx не выполнится (RunProcessEnv убивает git по Done()).
		rollbackMerge := func() error {
			rctx, cancel := context.WithTimeout(context.Background(), rollbackTimeout)
			defer cancel()
			_, _ = runGit(rctx, rootDir, "reset", "--hard", oldMainSHA)
			return restoreBranch()
		}
		// failAfterRollback: при отменённом ctx возвращаем ctx.Err(), иначе ошибку git.
		// Ошибка возврата ветки не маскирует исходную: она добавляется к ней.
		failAfterRollback := func(gitErr error) (Report, error) {
			rerr := rollbackMerge()
			var detail error
			if rerr != nil {
				detail = trialErr("trial.error.restoreBranch", cur, rerr)
			}
			if cErr := ctx.Err(); cErr != nil {
				if detail != nil {
					cErr = fmt.Errorf("%w; %s", cErr, detail)
				}
				return fail(cErr, notes)
			}
			if detail != nil {
				gitErr = fmt.Errorf("%w; %s", gitErr, detail)
			}
			return fail(gitErr, notes)
		}
		if merged {
			notes = append(notes, "trial.note.already_merged")
		} else {
			if res, err := runGit(ctx, rootDir, "merge", "--no-ff", "--no-commit", "-m", "merge: evolution branch "+branch, branch); err != nil {
				return failAfterRollback(gitError("merge "+branch, res, err))
			}
			if _, merr := runGit(ctx, rootDir, "rev-parse", "--verify", "-q", "MERGE_HEAD"); merr == nil {
				// Проверки — до коммита и до любого push: красные проверки/отмена откатывают merge.
				if cerr := runChecks(); cerr != nil {
					return failAfterRollback(cerr)
				}
				if res, err := runGit(ctx, rootDir, "commit", "-m", "merge: evolution branch "+branch); err != nil {
					return failAfterRollback(gitError("commit -m merge", res, err))
				}
				notes = append(notes, "trial.note.merged")
			} else {
				// Ветка оказалась уже влитой в гонке: пустой merge-коммит не создаём.
				notes = append(notes, "trial.note.already_merged")
			}
		}
		if !checksDone {
			// already_merged (повтор/восстановление): проверки тоже обязательны перед
			// сборкой и push. При провале локальный main не сбрасываем (он уже
			// закоммичен) — просто не пускаем его в origin; исходную ветку возвращаем.
			if cerr := runChecks(); cerr != nil {
				return failRestore(cerr)
			}
		}
	}

	// После merge/checkout/merge — свежие Version/Commit/Branch для пересборки.
	// Сборка prod идёт ДО push: при ошибке в origin ничего не уходит.
	buildinfo.ResetCache()
	if err := buildProduction(ctx, rootDir); err != nil {
		return failRestore(err)
	}
	if !noBranch {
		if hasRemote {
			// Ветка и main пушатся одним общим шагом (в т.ч. идемпотентный повтор
			// already_merged после сбоя push): сначала ветка, потом main.
			if res, err := runGit(ctx, rootDir, "push", "origin", branch); err != nil {
				return failRestore(gitError("push origin "+branch, res, err))
			}
			if res, err := runGit(ctx, rootDir, "push", "origin", mainBranch); err != nil {
				notes = append(notes, "trial.note.local_merge_kept")
				return failRestore(gitError("push origin "+mainBranch, res, err))
			}
			notes = append(notes, "trial.note.pushed")
		} else {
			notes = append(notes, "trial.note.no_remote")
		}
	}
	notes = append(notes, "trial.note.accepted")

	st.Phase = phaseAccepted
	st.PID = 0
	st.Args = nil
	st.AcceptedAt = nowStamp()
	st.Error = ""
	if serr := saveState(rootDir, st); serr != nil {
		return failRestore(serr)
	}
	return Report{
		Action: "accept", OK: true, Phase: st.Phase, State: st,
		TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
		Notes: notes,
	}, nil
}

// buildProductionBinary собирает рабочий бинарник из текущего дерева (после merge
// это главная ветка): go build во временный bin/ares.new(.exe), smoke-гейт кандидата
// (--version + roles --json + doctor --json в изолированном временном ARES_HOME),
// затем замена bin/ares(.exe). Старый рабочий бинарник не трогается до успешного
// прохождения всех проверок smoke-гейта.
func buildProductionBinary(ctx context.Context, rootDir string) error {
	goBin := goBinary()
	if goBin == "" {
		return errors.New(goNotFoundMessage)
	}
	info := buildinfo.Resolve(ctx, rootDir)
	version := strings.TrimSpace(info.Version)
	if version == "" {
		version = "dev"
	}
	commit := strings.TrimSpace(info.Commit)
	if werr := writeWindowsVersionResources(rootDir, version, commit); werr != nil {
		return trialErr("trial.error.build", sanitizeDetail(werr.Error()))
	}
	newPath := filepath.Join(rootDir, binDirName, exeName(productionBinary+".new"))
	ldflags := buildLDFlags(info.Repository, info.Upstream, version, commit)
	args := []string{"build", "-ldflags", strings.Join(ldflags, " "), "-o", newPath, "./cmd/ares"}
	cleanup := func() { _ = os.Remove(newPath) }
	res, berr := runProcess(ctx, goBin, args, rootDir, buildTimeout)
	if berr != nil || res.ExitCode != 0 || res.TimedOut {
		detail := combinedOutput(res)
		if strings.TrimSpace(detail) == "" {
			detail = sanitizeDetail(errText(berr))
		}
		cleanup()
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
	}
	if serr := smokeTestCandidate(ctx, newPath); serr != nil {
		cleanup()
		return serr
	}
	data, rerr := os.ReadFile(newPath)
	cleanup()
	if rerr != nil {
		return trialErr("trial.error.build", sanitizeDetail(rerr.Error()))
	}
	prod := productionPath(rootDir)
	if werr := updater.ReplaceFile(prod, data); werr != nil {
		return trialErr("trial.error.replace", prod, werr)
	}
	return nil
}

// mainBranchName возвращает главную ветку: main, если есть, иначе master ("" — нет).
func mainBranchName(ctx context.Context, rootDir string) string {
	for _, name := range []string{"main", "master"} {
		if _, err := runGit(ctx, rootDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			return name
		}
	}
	return ""
}

// commitMatches сравнивает полный хеш коммита с сохранённым в состоянии (обычно
// коротким хешем из buildinfo/git describe).
func commitMatches(full, built string) bool {
	full = strings.ToLower(strings.TrimSpace(full))
	built = strings.ToLower(strings.TrimSpace(built))
	if built == "" || full == "" {
		return true
	}
	return strings.HasPrefix(full, built) || strings.HasPrefix(built, full)
}

// currentBranchName возвращает текущую ветку ("" — detached HEAD).
func currentBranchName(ctx context.Context, rootDir string) (string, error) {
	res, err := runGit(ctx, rootDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(res.Stdout)
	if out == "HEAD" {
		return "", nil
	}
	return out, nil
}

// hasOriginRemote сообщает, есть ли в репозитории remote с именем origin.
func hasOriginRemote(ctx context.Context, rootDir string) (bool, error) {
	res, err := runGit(ctx, rootDir, "remote")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		if strings.TrimSpace(line) == "origin" {
			return true, nil
		}
	}
	return false, nil
}

// isAncestor проверяет, влита ли ветка branch в mainBranch (git merge-base --is-ancestor).
// CmdResult возвращается, чтобы ошибка git включала stderr команды.
func isAncestor(ctx context.Context, rootDir, branch, mainBranch string) (bool, selfupdate.CmdResult, error) {
	res, err := runGit(ctx, rootDir, "merge-base", "--is-ancestor", branch, mainBranch)
	if err == nil {
		return true, res, nil
	}
	var exitErr *selfupdate.ExitError
	if errors.As(err, &exitErr) && exitErr.Code == 1 {
		return false, res, nil
	}
	return false, res, err
}

func gitError(action string, res selfupdate.CmdResult, err error) error {
	detail := combinedOutput(res)
	if strings.TrimSpace(detail) == "" {
		detail = sanitizeDetail(errText(err))
	}
	return trialErr("trial.error.git", action, fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
}

func trialErr(key string, args ...any) error {
	return errors.New(i18n.T(i18n.Lang(), key, args...))
}

// ---------------------------------------------------------------- Rework

// Rework отправляет пробную сборку на доработку: НЕ убивает текущий процесс
// (Rework может быть вызван из самого тестового ARES), фиксирует фазу reworked
// (SessionID/Branch сохраняются — по ним открывается сессия эволюции) и пытается
// удалить тестовый бинарник, только если процесс запущен не из него. Запущенный
// бинарник (Windows) удалит Cleanup при старте рабочего ARES.
func Rework(ctx context.Context, rootDir string) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	trial := trialPath(rootDir)
	prod := productionPath(rootDir)
	st := LoadState(rootDir)
	if st.TrialPath == "" {
		st.TrialPath = trial
	}
	if st.ProductionPath == "" {
		st.ProductionPath = prod
	}
	if st.Phase == phaseReworked {
		return Report{
			Action: "rework", OK: true, Phase: st.Phase, State: st,
			TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
		}, nil
	}
	fail := func(err error, notes []string) (Report, error) {
		return Report{
			Action: "rework", OK: false, Phase: phaseOfState(st), State: st,
			TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
			Notes: notes, ErrorDetail: err.Error(),
		}, err
	}
	if st.Phase != phaseBuilt && st.Phase != phaseRunning {
		return fail(trialErr("trial.error.not_trial", phaseOfState(st)), nil)
	}
	notes := make([]string, 0, 3)
	exe, _ := executableFn()
	switch {
	case !fileExists(trial):
		notes = append(notes, "trial.note.trial_absent")
	case samePath(exe, trial), st.PID > 0 && processAlive(st.PID):
		notes = append(notes, "trial.note.trial_kept")
	default:
		if os.Remove(trial) == nil {
			notes = append(notes, "trial.note.trial_removed")
		} else {
			notes = append(notes, "trial.note.trial_kept")
		}
	}

	st.Phase = phaseReworked
	st.PID = 0
	st.Args = nil
	st.ReworkedAt = nowStamp()
	st.Error = ""
	if serr := saveState(rootDir, st); serr != nil {
		return fail(serr, notes)
	}
	return Report{
		Action: "rework", OK: true, Phase: st.Phase, State: st,
		TrialExists: fileExists(trial), ProductionExists: fileExists(prod),
		Notes: notes,
	}, nil
}

// ---------------------------------------------------------------- Cleanup

// Cleanup вызывается на старте рабочего ARES: если текущий процесс запущен НЕ из
// тестового бинарника и пробный запуск завершён (accepted, reworked, rolled_back,
// failed), удаляет устаревший тестовый бинарник и файл состояния. Фазы built и
// running не трогает. Если бинарник ещё занят (окно тестовой версии не закрыто),
// состояние сохраняется до следующего старта. Возвращает true, если бинарник удалён.
func Cleanup(rootDir string) bool {
	trial := trialPath(rootDir)
	exe, _ := executableFn()
	if samePath(exe, trial) {
		return false
	}
	st := LoadState(rootDir)
	switch st.Phase {
	case phaseAccepted, phaseReworked, phaseRolledBack, phaseFailed:
	default:
		return false
	}
	if st.PID > 0 && processAlive(st.PID) {
		return false
	}
	removed := false
	if fileExists(trial) {
		if os.Remove(trial) != nil {
			return false
		}
		removed = true
	}
	_ = os.Remove(statePath(rootDir))
	return removed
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
	if st.SessionID != "" {
		line(i18n.T(lang, "trial.field.session_id", st.SessionID))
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
	if st.AcceptedAt != "" {
		line(i18n.T(lang, "trial.field.accepted_at", st.AcceptedAt))
	}
	if st.ReworkedAt != "" {
		line(i18n.T(lang, "trial.field.reworked_at", st.ReworkedAt))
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
	case "accept":
		return "trial.title.accept"
	case "rework":
		return "trial.title.rework"
	default:
		return "trial.title.status"
	}
}

func phaseLabel(lang, phase string) string {
	switch phase {
	case "", phaseNone:
		return i18n.T(lang, "trial.phase.none")
	case phaseBuilt, phaseRunning, phaseFailed, phaseRolledBack, phaseAccepted, phaseReworked:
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
