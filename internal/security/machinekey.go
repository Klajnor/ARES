package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// Fixed domain separation string for provider key encryption (v1 format and DPAPI entropy).
const providerKeyEntropy = "ares-provider-key-v1"

const (
	secretPrefixDPAPI = "dpapi:"
	secretPrefixV1    = "v1:"
)

// deriveV1Key выводит 32-байтный ключ AES-256 из идентификатора машины.
func deriveV1Key(machineID string) []byte {
	sum := sha256.Sum256([]byte(providerKeyEntropy + "|" + machineID))
	return sum[:]
}

// encryptWithMachineID шифрует секрет в формате v1: base64(nonce||ciphertext) для заданной машины.
// Используется ProtectSecret на не-Windows системах и тестами для имитации чужой машины.
func encryptWithMachineID(machineID, plain string) (string, error) {
	if plain == "" {
		return "", errors.New("security: empty secret")
	}
	block, err := aes.NewCipher(deriveV1Key(machineID))
	if err != nil {
		return "", errors.New("security: failed to derive encryption key")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", errors.New("security: failed to initialize cipher")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", errors.New("security: failed to generate nonce")
	}
	sealed := gcm.Seal(nil, nonce, []byte(plain), []byte(providerKeyEntropy))
	out := append(nonce, sealed...)
	return secretPrefixV1 + base64.StdEncoding.EncodeToString(out), nil
}

// decryptWithMachineID расшифровывает v1-секрет для заданной машины.
// Ошибки не содержат шифртекст или секрет.
func decryptWithMachineID(machineID, enc string) (string, error) {
	if !strings.HasPrefix(enc, secretPrefixV1) {
		return "", errors.New("security: unsupported secret format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, secretPrefixV1))
	if err != nil {
		return "", errors.New("security: invalid secret encoding")
	}
	block, err := aes.NewCipher(deriveV1Key(machineID))
	if err != nil {
		return "", errors.New("security: failed to derive encryption key")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", errors.New("security: failed to initialize cipher")
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return "", errors.New("security: secret is truncated or tampered")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(providerKeyEntropy))
	if err != nil {
		return "", errors.New("security: cannot decrypt secret on this machine (wrong machine or tampered data)")
	}
	return string(plain), nil
}
