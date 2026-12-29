package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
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

// killProcessTreeFn — точка инъекции для тестов (в продакшене — killProcessTree).
var killProcessTreeFn = killProcessTree

// killWaitTimeout — сколько ждём завершения cmd.Wait после убийства дерева процессов.
// Если процесс не умирает после kill, RunProcessEnv не висит бесконечно: по истечении
// этого времени возвращается ошибка контекста с деталью (pid и длительность ожидания).
var killWaitTimeout = 5 * time.Second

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
//
// Отмена ctx или таймаут убивают дерево процессов; возвращаемая ошибка оборачивает ошибку
// контекста: отмена — context.Canceled, таймаут — ErrTimeout и context.DeadlineExceeded
// (res.TimedOut = true). Ожидание cmd.Wait после kill ограничено killWaitTimeout (5 с):
// по его истечении возвращается ошибка контекста с деталью (pid/длительность) вместо
// бесконечного ожидания. Обычное завершение процесса: ненулевой код — *ExitError.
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
	timedOut, canceled := false, false
	var killErr error
	waitExpired := false
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			timedOut = true
		} else {
			canceled = true
		}
		// kill вызывается всегда при отмене/таймауте (даже если процесс мог уже завершиться).
		killErr = killProcessTreeFn(cmd.Process)
		timer := time.NewTimer(killWaitTimeout)
		select {
		case waitErr = <-done:
			timer.Stop()
		case <-timer.C:
			waitExpired = true
		}
	}

	res := CmdResult{Stdout: stdout.String(), Stderr: stderr.String(), TimedOut: timedOut}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		}
	}
	if timedOut || canceled {
		// Причина — отмена/таймаут, а не код возврата убитого процесса: *ExitError здесь
		// не возвращаем, чтобы вызывающие могли распознать context.Canceled/ErrTimeout.
		// Если waitExpired, горутина cmd.Wait продолжает ждать в фоне и завершится, когда
		// процесс выйдет (done буферизован на 1 — горутина не блокируется и не паникует).
		var base error
		if timedOut {
			base = fmt.Errorf("%w: %w", ErrTimeout, runCtx.Err())
		} else {
			base = runCtx.Err()
		}
		var details []string
		if killErr != nil {
			details = append(details, fmt.Sprintf("ошибка остановки процесса: %v", killErr))
		}
		if waitExpired {
			pid := 0
			if cmd.Process != nil {
				pid = cmd.Process.Pid
			}
			details = append(details, fmt.Sprintf("процесс (pid %d) не завершился за %s после kill", pid, killWaitTimeout))
		}
		if len(details) > 0 {
			return res, fmt.Errorf("%w: %s", base, strings.Join(details, "; "))
		}
		return res, base
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			return res, &ExitError{Code: res.ExitCode, Stderr: res.Stderr}
		}
		return res, waitErr
	}
	if err := runCtx.Err(); err != nil {
		return res, err
	}
	return res, nil
}
