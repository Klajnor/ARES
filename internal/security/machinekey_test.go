package security

import (
	"encoding/base64"
	"runtime"
	"strings"
	"testing"
)

func TestProtectUnprotectRoundTrip(t *testing.T) {
	secret := "sk-test-secret-1234"
	enc, err := ProtectSecret(secret)
	if err != nil {
		t.Fatalf("ProtectSecret: %v", err)
	}
	wantPrefix := secretPrefixV1
	if runtime.GOOS == "windows" {
		wantPrefix = secretPrefixDPAPI
	}
	if !strings.HasPrefix(enc, wantPrefix) {
		t.Errorf("prefix = %q, want %q", enc, wantPrefix)
	}
	if strings.Contains(enc, secret) {
		t.Fatal("ciphertext contains plaintext secret")
	}
	plain, err := UnprotectSecret(enc)
	if err != nil {
		t.Fatalf("UnprotectSecret: %v", err)
	}
	if plain != secret {
		t.Errorf("plain = %q, want %q", plain, secret)
	}
}

func TestProtectSecretRejectsEmpty(t *testing.T) {
	if _, err := ProtectSecret(""); err == nil {
		t.Fatal("ProtectSecret(\"\") should fail")
	}
}

func tamperEncoded(t *testing.T, enc, prefix string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, prefix))
	if err != nil || len(raw) == 0 {
		t.Fatalf("decode encrypted secret: %v", err)
	}
	raw[len(raw)-1] ^= 0xff
	return prefix + base64.StdEncoding.EncodeToString(raw)
}

func TestTamperDetection(t *testing.T) {
	secret := "sk-tamper-secret-5678"
	enc, err := ProtectSecret(secret)
	if err != nil {
		t.Fatalf("ProtectSecret: %v", err)
	}
	prefix := secretPrefixV1
	if runtime.GOOS == "windows" {
		prefix = secretPrefixDPAPI
	}
	tampered := tamperEncoded(t, enc, prefix)
	plain, err := UnprotectSecret(tampered)
	if err == nil {
		t.Fatalf("UnprotectSecret(tampered) = %q, want error", plain)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), strings.TrimPrefix(enc, prefix)) {
		t.Errorf("error leaks secret/ciphertext: %v", err)
	}
}

func TestUnprotectUnknownFormat(t *testing.T) {
	for _, enc := range []string{"", "garbage", "other:abc"} {
		if _, err := UnprotectSecret(enc); err == nil {
			t.Errorf("UnprotectSecret(%q) should fail", enc)
		}
	}
}

func TestV1ForeignMachineSimulation(t *testing.T) {
	secret := "sk-foreign-secret-9012"
	enc, err := encryptWithMachineID("machine-A", secret)
	if err != nil {
		t.Fatalf("encryptWithMachineID: %v", err)
	}
	if !strings.HasPrefix(enc, secretPrefixV1) {
		t.Fatalf("prefix = %q, want %q", enc, secretPrefixV1)
	}
	if got, err := decryptWithMachineID("machine-A", enc); err != nil || got != secret {
		t.Fatalf("decryptWithMachineID(same) = %q, %v; want %q", got, err, secret)
	}
	if _, err := decryptWithMachineID("machine-B", enc); err == nil {
		t.Fatal("decryptWithMachineID(other machine) should fail")
	} else if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), strings.TrimPrefix(enc, secretPrefixV1)) {
		t.Errorf("error leaks secret/ciphertext: %v", err)
	}
	tampered := tamperEncoded(t, enc, secretPrefixV1)
	if _, err := decryptWithMachineID("machine-A", tampered); err == nil {
		t.Fatal("decryptWithMachineID(tampered) should fail")
	}
}
