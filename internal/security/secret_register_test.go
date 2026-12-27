package security

import (
	"strings"
	"testing"
)

func TestRegisterSecretMasksInRedact(t *testing.T) {
	secret := "sk-registered-provider-secret-7788"
	RegisterSecret(secret)
	RegisterSecret(secret) // dedupe
	RegisterSecret("   ")  // ignored
	RegisterSecret("abc")  // короче minSecretLength — ignored
	found := false
	for _, v := range SecretValues() {
		if v == secret {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("SecretValues() missing registered secret")
	}
	got := Redact("token=" + secret)
	if strings.Contains(got, secret) || got != "token=***" {
		t.Errorf("Redact = %q, want token=***", got)
	}
	redacted := RedactAny(map[string]any{"k": secret})
	if redacted.(map[string]any)["k"] != "***" {
		t.Errorf("RedactAny = %v", redacted)
	}
}
