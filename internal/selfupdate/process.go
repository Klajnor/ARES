package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"ares/internal/gobin"
)

// CmdResult — результат запуска процесса.
type CmdResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
}

// ExitError — процесс завершился с ненулевым кодом.
type ExitError struct {
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	detail := e.Stderr
	if len(detail) > 500 {
		detail = detail[:500]
	}
	if detail != "" {
		return fmt.Sprintf("команда завершилась с кодом %d: %s", e.Code, detail)
	}
	return fmt.Sprintf("команда завершилась с кодом %d", e.Code)
}

// ErrTimeout — процесс не уложился в таймаут и был убит.
var ErrTimeout = errors.New("таймаут выполнения команды")

// FindGoBinary ищет бинарник go (PATH → GOROOT/bin → стандартные каталоги установки SDK).
// Тонкая обёртка над gobin.Find: единственная реализация поиска — в пакете internal/gobin.
// Пустая строка означает, что Go не найден.
func FindGoBinary() string {
	return gobin.Find()
}

// RunProcess запускает процесс без shell в каталоге cwd с таймаутом на всё выполнение.
// По таймауту процесс (и его дерево) убивается; stdout/stderr остаются доступны в CmdResult.
func RunProcess(ctx context.Context, name string, args []string, cwd string, timeout time.Duration) (CmdResult, error) {
	return RunProcessEnv(ctx, name, args, cwd, timeout, nil)
}

// RunProcessEnv — то же с дополнительными переменными окружения (extraEnv вида "KEY=VALUE").
func RunProcessEnv(ctx context.Context, name string, args []string, cwd string, timeout time.Duration, extraEnv []string) (CmdResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Отменённый контекст не запускает процесс вовсе (как exec.CommandContext):
	// никаких побочных эффектов и гонок с killProcessTree.
	if err := ctx.Err(); err != nil {
		return CmdResult{}, err
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.Command(name, args...)
	cmd.Dir = cwd
	setProcessGroupAttr(cmd)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var stdout, stderr boundedStreamBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// Если после убийства остались внуки, держащие пайпы, не ждём их бесконечно.
	cmd.WaitDelay = 5 * time.Second

	if err := cmd.Start(); err != nil {
		return CmdResult{}, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var waitErr error
	timedOut := false
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			timedOut = true
		}
		_ = killProcessTree(cmd.Process)
		waitErr = <-done
	}

	res := CmdResult{Stdout: stdout.String(), Stderr: stderr.String(), TimedOut: timedOut}
	if timedOut {
		return res, ErrTimeout
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
			return res, &ExitError{Code: res.ExitCode, Stderr: res.Stderr}
		}
		return res, waitErr
	}
	if err := runCtx.Err(); err != nil {
		return res, err
	}
	return res, nil
}
