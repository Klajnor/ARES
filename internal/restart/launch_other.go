//go:build !windows

package restart

import (
	"os"
	"syscall"
)

// Launch заменяет текущий процесс новым (syscall.Exec). При успехе не
// возвращается; ошибку возвращает, только если exec не удался.
func Launch(req Request) error {
	env := req.Env
	if env == nil {
		env = os.Environ()
	}
	if req.Dir != "" {
		if err := os.Chdir(req.Dir); err != nil {
			return err
		}
	}
	argv := append([]string{req.Executable}, req.Args...)
	return syscall.Exec(req.Executable, argv, env)
}
