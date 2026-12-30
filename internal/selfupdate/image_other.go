//go:build !windows

package selfupdate

import (
	"fmt"
	"os"
	"strings"
)

// ProcessImagePath возвращает путь исполняемого файла процесса по PID через
// /proc/<pid>/exe (суффикс " (deleted)" снимается). На системах без /proc
// (macOS/BSD) вернёт ошибку — вызывающий код трактует её fail-safe (не убивать).
func ProcessImagePath(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("ProcessImagePath: invalid pid %d", pid)
	}
	link := fmt.Sprintf("/proc/%d/exe", pid)
	p, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	p = strings.TrimSuffix(p, " (deleted)")
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("ProcessImagePath: empty image path for pid %d", pid)
	}
	return p, nil
}
