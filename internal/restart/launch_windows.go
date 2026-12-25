//go:build windows

package restart

import (
	"os"
	"os/exec"
)

// Launch запускает новый процесс в той же консоли с наследованием stdio и
// возвращает управление (вызывающий процесс должен завершиться).
func Launch(req Request) error {
	cmd := exec.Command(req.Executable, req.Args...)
	cmd.Dir = req.Dir
	env := req.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	// Ждём в фоне, чтобы не держать handle/не оставлять зомби.
	go func() { _ = cmd.Wait() }()
	return nil
}
