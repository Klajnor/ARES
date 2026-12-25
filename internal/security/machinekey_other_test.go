//go:build !windows

package security

import (
	"strings"
	"testing"
)

func TestEmptyMachineIDFailsClosed(t *testing.T) {
	orig := machineIDFunc
	defer func() { machineIDFunc = orig }()
	machineIDFunc = func() string { return "   " }
	if _, err := ProtectSecret("sk-any-secret"); err == nil {
		t.Fatal("ProtectSecret with empty machine id must fail")
	}
	enc, err := encryptWithMachineID("real-machine", "sk-any-secret")
	if err != nil {
		t.Fatalf("encryptWithMachineID: %v", err)
	}
	if _, err := UnprotectSecret(enc); err == nil {
		t.Fatal("UnprotectSecret with empty machine id must fail")
	} else if !strings.Contains(err.Error(), "machine id") {
		t.Errorf("error = %v, want machine id message", err)
	}
	machineIDFunc = orig
	if _, err := ProtectSecret("sk-any-secret"); err != nil {
		t.Fatalf("ProtectSecret after restore: %v", err)
	}
}

func TestV1CurrentMachineMatchesProtect(t *testing.T) {
	secret := "sk-current-machine-3456"
	enc, err := encryptWithMachineID(machineID(), secret)
	if err != nil {
		t.Fatalf("encryptWithMachineID: %v", err)
	}
	if got, err := UnprotectSecret(enc); err != nil || got != secret {
		t.Fatalf("UnprotectSecret = %q, %v; want %q", got, err, secret)
	}
	other, err := ProtectSecret(secret)
	if err != nil {
		t.Fatalf("ProtectSecret: %v", err)
	}
	if got, err := decryptWithMachineID(machineID(), other); err != nil || got != secret {
		t.Fatalf("decryptWithMachineID(ProtectSecret) = %q, %v; want %q", got, err, secret)
	}
}
