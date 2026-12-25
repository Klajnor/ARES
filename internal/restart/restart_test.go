package restart

import (
	"path/filepath"
	"testing"
)

func TestLaunchMissingExecutableFails(t *testing.T) {
	err := Launch(Request{Executable: filepath.Join(t.TempDir(), "no-such-ares")})
	if err == nil {
		t.Fatal("Launch несуществующего файла вернул nil-ошибку")
	}
}

func TestOpenSessionEnvValue(t *testing.T) {
	if OpenSessionEnv != "ARES_OPEN_SESSION" {
		t.Errorf("OpenSessionEnv = %q", OpenSessionEnv)
	}
}
