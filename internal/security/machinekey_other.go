//go:build !windows

package security

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

// machineIDFunc возвращает идентификатор машины; тесты могут его подменять.
var machineIDFunc = detectMachineID

func machineID() string { return machineIDFunc() }

// detectMachineID возвращает идентификатор машины: Linux — /etc/machine-id (затем dbus),
// macOS — IOPlatformUUID, иначе os.Hostname().
func detectMachineID() string {
	switch runtime.GOOS {
	case "linux":
		for _, path := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
			if data, err := os.ReadFile(path); err == nil {
				if id := strings.TrimSpace(string(data)); id != "" {
					return id
				}
			}
		}
	case "darwin":
		if id := darwinPlatformUUID(); id != "" {
			return id
		}
	}
	host, _ := os.Hostname()
	return strings.TrimSpace(host)
}

var platformUUIDRe = regexp.MustCompile(`"IOPlatformUUID"\s*=\s*"([^"]+)"`)

func darwinPlatformUUID() string {
	out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return ""
	}
	if m := platformUUIDRe.FindSubmatch(out); len(m) == 2 {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

// ProtectSecret шифрует секрет ключом, выведенным из идентификатора машины (AES-256-GCM).
// Результат: "v1:" + base64(nonce||ciphertext).
func ProtectSecret(plain string) (string, error) {
	if plain == "" {
		return "", errors.New("security: empty secret")
	}
	id := strings.TrimSpace(machineID())
	if id == "" {
		return "", errors.New("security: cannot determine machine id for secret encryption")
	}
	return encryptWithMachineID(id, plain)
}

// UnprotectSecret расшифровывает секрет по префиксу формата.
func UnprotectSecret(enc string) (string, error) {
	switch {
	case strings.HasPrefix(enc, secretPrefixV1):
		id := strings.TrimSpace(machineID())
		if id == "" {
			return "", errors.New("security: cannot determine machine id for secret decryption")
		}
		return decryptWithMachineID(id, enc)
	case strings.HasPrefix(enc, secretPrefixDPAPI):
		return "", errors.New("security: cannot decrypt a Windows DPAPI secret on this machine")
	default:
		return "", errors.New("security: unknown secret format")
	}
}
