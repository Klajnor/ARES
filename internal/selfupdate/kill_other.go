//go:build !windows

package selfupdate

import "os"

func killProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Kill()
}
