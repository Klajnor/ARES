package trial

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/selfupdate"
)

// Точки инъекции для тестов smoke-гейта (без t.Parallel(): подмена пакетных переменных).
var (
	runSmokeProcess     = selfupdate.RunProcessEnv
	smokeVersionTimeout = versionTimeout
	smokeCommandTimeout = doctorTimeout
)

// smokeTestCandidate прогоняет бинарник-кандидат через изолированный smoke-гейт перед
// заменой рабочего bin/ares(.exe): (1) --version, (2) roles --json, (3) doctor --json.
// Каждый шаг обязателен и проверяется ДО следующего (fail-fast). Дочерний процесс
// получает временный ARES_HOME (ARES_HOME/ARES_SRC_DIR/ARES_AGENTS_FILE/ARES_DATA_DIR
// внутри os.MkdirTemp("ares-smoke-*"), удаляется при выходе), cwd внутри этого каталога
// с маркером-модулем ares, чтобы config.ResolveRootDir ребёнка остался внутри smokeHome
// и не видел ни реальный репозиторий, ни настройки/данные пользователя. Сеть исключена
// (HTTP(S)_PROXY → 127.0.0.1:1, ARES_UPDATE_CHECK=0, ARES_MODEL_CONTEXT_DETECT=0).
// Ошибки локализованы (trial.error.build), очищены от секретов и усечены.
func smokeTestCandidate(ctx context.Context, binPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(errText(err)), maxErrorDetail))
	}
	smokeHome, err := os.MkdirTemp("", "ares-smoke-*")
	if err != nil {
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(err.Error()), maxErrorDetail))
	}
	defer os.RemoveAll(smokeHome)
	smokeCwd := filepath.Join(smokeHome, "cwd")
	smokeSrc := filepath.Join(smokeHome, "src")
	for _, dir := range []string{smokeCwd, smokeSrc} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(err.Error()), maxErrorDetail))
		}
	}
	// go.mod с module ares — маркер для config.ResolveRootDir: FindRootUp(cwd) находит
	// rootDir внутри smokeHome раньше проверки os.Executable() (bin кандидата лежит в
	// настоящем репозитории/каталоге установки) и ARES_SRC_DIR.
	if err := fsutil.WriteFileAtomic(filepath.Join(smokeCwd, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o600); err != nil {
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(err.Error()), maxErrorDetail))
	}
	agentsPath := filepath.Join(smokeHome, "agents.json")
	if err := fsutil.WriteFileAtomic(agentsPath, []byte(`{"agents":{}}`), 0o600); err != nil {
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(err.Error()), maxErrorDetail))
	}
	extraEnv := []string{
		"ARES_HOME=" + smokeHome,
		"ARES_SRC_DIR=" + smokeSrc,
		"ARES_AGENTS_FILE=" + agentsPath,
		"ARES_ROLES_FILE=",
		"ARES_DATA_DIR=" + filepath.Join(smokeHome, "data"),
		"ARES_KNOWLEDGE_DIR=" + filepath.Join(smokeHome, "knowledge"),
		"ARES_UPDATE_CHECK=0",
		"ARES_MODEL_CONTEXT_DETECT=0",
		"HTTP_PROXY=http://127.0.0.1:1",
		"HTTPS_PROXY=http://127.0.0.1:1",
	}

	// Шаг 1: --version (прежний контракт health-check).
	vres, verr := runSmokeProcess(ctx, binPath, []string{"--version"}, smokeCwd, smokeVersionTimeout, extraEnv)
	vout := combinedOutput(vres)
	if verr != nil || vres.TimedOut || vres.ExitCode != 0 || !strings.Contains(vout, "Version:") {
		detail := vout
		if strings.TrimSpace(detail) == "" {
			detail = sanitizeDetail(errText(verr))
		}
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
	}

	// Шаг 2: roles --json — exit 0 и валидный JSON-объект или массив (null, скаляры
	// вроде 123/"x"/true и пустая строка отклоняются).
	rres, rerr := runSmokeProcess(ctx, binPath, []string{"roles", "--json"}, smokeCwd, smokeCommandTimeout, extraEnv)
	if rerr != nil || rres.TimedOut || rres.ExitCode != 0 {
		detail := combinedOutput(rres)
		if strings.TrimSpace(detail) == "" {
			detail = sanitizeDetail(errText(rerr))
		}
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
	}
	var parsed any
	jerr := json.Unmarshal([]byte(strings.TrimSpace(rres.Stdout)), &parsed)
	validJSON := false
	if jerr == nil {
		switch parsed.(type) {
		case map[string]any, []any:
			validJSON = true
		}
	}
	if !validJSON {
		detail := strings.TrimSpace(combinedOutput(rres))
		if detail == "" {
			detail = sanitizeDetail(errText(jerr))
		}
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
	}

	// Шаг 3: doctor --json — та же проверка, что у health-check сборки trial
	// (exit 0/1 допустим, stdout — JSON с непустым version).
	dres, derr := runSmokeProcess(ctx, binPath, []string{"doctor", "--json"}, smokeCwd, smokeCommandTimeout, extraEnv)
	if ok, detail := verifyDoctorJSON(dres, derr); !ok {
		return trialErr("trial.error.build", fsutil.Truncate(sanitizeDetail(detail), maxErrorDetail))
	}
	return nil
}
