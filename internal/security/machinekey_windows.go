//go:build windows

package security

import (
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

var (
	crypt32DLL             = syscall.NewLazyDLL("crypt32.dll")
	kernel32DLL            = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData   = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32DLL.NewProc("CryptUnprotectData")
	procLocalFree          = kernel32DLL.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

// cryptProtectLocalMachine — CRYPTPROTECT_LOCAL_MACHINE: секрет привязан к машине, не к пользователю.
const cryptProtectLocalMachine = 0x4

func makeBlob(b []byte) dataBlob {
	if len(b) == 0 {
		return dataBlob{}
	}
	return dataBlob{cbData: uint32(len(b)), pbData: &b[0]}
}

func takeBlob(b dataBlob) []byte {
	if b.pbData == nil || b.cbData == 0 {
		return nil
	}
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

func freeBlob(b dataBlob) {
	if b.pbData != nil {
		_, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(b.pbData)))
	}
}

// ProtectSecret шифрует секрет через Windows DPAPI (machine scope) с фиксированной энтропией.
// Результат: "dpapi:" + base64(blob).
func ProtectSecret(plain string) (string, error) {
	if plain == "" {
		return "", errors.New("security: empty secret")
	}
	in := []byte(plain)
	entropyBytes := []byte(providerKeyEntropy)
	inBlob := makeBlob(in)
	entropyBlob := makeBlob(entropyBytes)
	var outBlob dataBlob
	r1, _, callErr := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		uintptr(unsafe.Pointer(&entropyBlob)),
		0,
		0,
		cryptProtectLocalMachine,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	runtime.KeepAlive(in)
	runtime.KeepAlive(entropyBytes)
	if r1 == 0 {
		return "", fmt.Errorf("security: CryptProtectData failed: %w", callErr)
	}
	defer freeBlob(outBlob)
	blob := takeBlob(outBlob)
	return secretPrefixDPAPI + base64.StdEncoding.EncodeToString(blob), nil
}

// UnprotectSecret расшифровывает секрет по префиксу формата.
func UnprotectSecret(enc string) (string, error) {
	switch {
	case strings.HasPrefix(enc, secretPrefixDPAPI):
		return dpapiUnprotect(strings.TrimPrefix(enc, secretPrefixDPAPI))
	case strings.HasPrefix(enc, secretPrefixV1):
		return "", errors.New("security: cannot decrypt a machine-key secret on this machine")
	default:
		return "", errors.New("security: unknown secret format")
	}
}

func dpapiUnprotect(encoded string) (string, error) {
	blob, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(blob) == 0 {
		return "", errors.New("security: invalid secret encoding")
	}
	entropyBytes := []byte(providerKeyEntropy)
	inBlob := makeBlob(blob)
	entropyBlob := makeBlob(entropyBytes)
	var outBlob dataBlob
	r1, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0,
		uintptr(unsafe.Pointer(&entropyBlob)),
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	runtime.KeepAlive(blob)
	runtime.KeepAlive(entropyBytes)
	if r1 == 0 {
		return "", fmt.Errorf("security: cannot decrypt secret on this machine (wrong machine or tampered data): %w", callErr)
	}
	defer freeBlob(outBlob)
	plain := takeBlob(outBlob)
	if len(plain) == 0 {
		return "", errors.New("security: cannot decrypt secret on this machine (empty result)")
	}
	if !utf8.Valid(plain) {
		return "", errors.New("security: decrypted secret is not valid UTF-8")
	}
	return string(plain), nil
}
