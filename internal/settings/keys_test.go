package settings

import (
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openKeysDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "ares.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestDeleteProviderKeysIsolationAndIdempotency(t *testing.T) {
	d := openKeysDB(t)
	if _, err := d.AddProviderKey("prov-a", "k1", "sk-aaaa-1111"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddProviderKey("prov-a", "k2", "sk-aaaa-2222"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddProviderKey("prov-b", "main", "sk-bbbb-3333"); err != nil {
		t.Fatal(err)
	}
	removed, err := d.DeleteProviderKeys(" prov-a ")
	if err != nil || removed != 2 {
		t.Fatalf("DeleteProviderKeys(prov-a) = %d, %v; want 2, nil", removed, err)
	}
	if has, err := d.HasProviderKeys("prov-a"); err != nil || has {
		t.Errorf("HasProviderKeys(prov-a) = %v, %v; want false", has, err)
	}
	if keys, err := d.ListProviderKeys("prov-a"); err != nil || len(keys) != 0 {
		t.Errorf("ListProviderKeys(prov-a) = %v, %v; want empty", keys, err)
	}
	if has, err := d.HasProviderKeys("prov-b"); err != nil || !has {
		t.Errorf("prov-b must stay untouched: has=%v err=%v", has, err)
	}
	if secret, _, ok, err := d.ActiveProviderKey("prov-b"); err != nil || !ok || secret != "sk-bbbb-3333" {
		t.Errorf("prov-b active key = %q/%v/%v", secret, ok, err)
	}
	// Повторное удаление идемпотентно.
	if removed, err := d.DeleteProviderKeys("prov-a"); err != nil || removed != 0 {
		t.Errorf("repeat DeleteProviderKeys(prov-a) = %d, %v; want 0, nil", removed, err)
	}
	// Пустой провайдер — ошибка, ничего не удалено.
	if _, err := d.DeleteProviderKeys("   "); err == nil {
		t.Error("empty provider must fail")
	}
	if has, err := d.HasProviderKeys("prov-b"); err != nil || !has {
		t.Errorf("prov-b must stay after empty-provider error: has=%v err=%v", has, err)
	}
}

func TestProviderKeysCRUDAndActive(t *testing.T) {
	d := openKeysDB(t)
	if has, err := d.HasProviderKeys("deepseek"); err != nil || has {
		t.Fatalf("HasProviderKeys(empty) = %v, %v", has, err)
	}
	if _, name, ok, err := d.ActiveProviderKey("deepseek"); err != nil || ok || name != "" {
		t.Fatalf("ActiveProviderKey(empty) = ok=%v name=%q err=%v", ok, name, err)
	}

	first, err := d.AddProviderKey("deepseek", "main", "sk-main-secret-abcd")
	if err != nil {
		t.Fatalf("AddProviderKey main: %v", err)
	}
	if !first.Active || first.Hint != "…abcd" || first.Provider != "deepseek" || first.Name != "main" {
		t.Errorf("first = %+v", first)
	}
	if first.CreatedAt == "" || first.UpdatedAt == "" {
		t.Error("timestamps must be set")
	}
	if _, err := time.Parse(time.RFC3339, first.CreatedAt); err != nil {
		t.Errorf("created_at not RFC3339: %v", err)
	}
	if _, err := d.AddProviderKey("deepseek", "main", "sk-dup"); err == nil {
		t.Error("duplicate (provider, name) must fail")
	}
	second, err := d.AddProviderKey("deepseek", "backup", "sk-backup-secret-wxyz")
	if err != nil {
		t.Fatalf("AddProviderKey backup: %v", err)
	}
	if second.Active {
		t.Error("second key must not be active")
	}
	if second.Hint != "…wxyz" {
		t.Errorf("second.Hint = %q", second.Hint)
	}

	list, err := d.ListProviderKeys("deepseek")
	if err != nil || len(list) != 2 {
		t.Fatalf("ListProviderKeys = %v, %v", list, err)
	}
	if list[0].Name != "backup" || list[1].Name != "main" {
		t.Errorf("list order = %s, %s", list[0].Name, list[1].Name)
	}
	if has, err := d.HasProviderKeys("deepseek"); err != nil || !has {
		t.Errorf("HasProviderKeys = %v, %v", has, err)
	}

	// Switch active.
	if err := d.SetActiveProviderKey("deepseek", "backup"); err != nil {
		t.Fatalf("SetActiveProviderKey: %v", err)
	}
	secret, name, ok, err := d.ActiveProviderKey("deepseek")
	if err != nil || !ok || name != "backup" || secret != "sk-backup-secret-wxyz" {
		t.Fatalf("ActiveProviderKey = %q, %q, %v, %v", secret, name, ok, err)
	}
	list, _ = d.ListProviderKeys("deepseek")
	if !list[0].Active || list[1].Active {
		t.Errorf("active flags after switch: %+v", list)
	}
	if err := d.SetActiveProviderKey("deepseek", "missing"); err == nil {
		t.Error("SetActiveProviderKey(missing) must fail")
	}

	// Update secret.
	upd, err := d.UpdateProviderKey("deepseek", "backup", "sk-new-backup-9999")
	if err != nil {
		t.Fatalf("UpdateProviderKey: %v", err)
	}
	if upd.Hint != "…9999" || !upd.Active || upd.Name != "backup" {
		t.Errorf("updated = %+v", upd)
	}
	secret, _, _, err = d.ActiveProviderKey("deepseek")
	if err != nil || secret != "sk-new-backup-9999" {
		t.Errorf("ActiveProviderKey after update = %q, %v", secret, err)
	}
	if _, err := d.UpdateProviderKey("deepseek", "missing", "sk-x"); err == nil {
		t.Error("UpdateProviderKey(missing) must fail")
	}

	// Rename; conflict with existing name fails.
	if _, err := d.AddProviderKey("deepseek", "third", "sk-third"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.RenameProviderKey("deepseek", "third", "main"); err == nil {
		t.Error("Rename to existing name must fail")
	}
	renamed, err := d.RenameProviderKey("deepseek", "third", "renamed")
	if err != nil {
		t.Fatalf("RenameProviderKey: %v", err)
	}
	if renamed.Name != "renamed" || renamed.Active {
		t.Errorf("renamed = %+v", renamed)
	}
	if secret, _, _, _ = d.ActiveProviderKey("deepseek"); secret != "sk-new-backup-9999" {
		t.Errorf("rename changed active key: %q", secret)
	}
	if _, err := d.RenameProviderKey("deepseek", "missing", "x"); err == nil {
		t.Error("Rename missing must fail")
	}

	// Delete inactive key: active stays.
	deleted, err := d.DeleteProviderKey("deepseek", "renamed")
	if err != nil || !deleted {
		t.Fatalf("DeleteProviderKey(renamed) = %v, %v", deleted, err)
	}
	if secret, name, _, _ := d.ActiveProviderKey("deepseek"); name != "backup" || secret != "sk-new-backup-9999" {
		t.Errorf("active changed after deleting inactive: %q/%q", name, secret)
	}
	// Delete active key: promote first by name (main).
	deleted, err = d.DeleteProviderKey("deepseek", "backup")
	if err != nil || !deleted {
		t.Fatalf("DeleteProviderKey(backup) = %v, %v", deleted, err)
	}
	if secret, name, ok, err := d.ActiveProviderKey("deepseek"); err != nil || !ok || name != "main" || secret != "sk-main-secret-abcd" {
		t.Errorf("ActiveProviderKey after deleting active = %q, %q, %v, %v", secret, name, ok, err)
	}
	deleted, err = d.DeleteProviderKey("deepseek", "main")
	if err != nil || !deleted {
		t.Fatalf("DeleteProviderKey(main) = %v, %v", deleted, err)
	}
	if deleted, err := d.DeleteProviderKey("deepseek", "main"); err != nil || deleted {
		t.Errorf("DeleteProviderKey(missing) = %v, %v; want false, nil", deleted, err)
	}
	if _, _, ok, err := d.ActiveProviderKey("deepseek"); err != nil || ok {
		t.Errorf("ActiveProviderKey after deleting all: ok=%v err=%v", ok, err)
	}
	if has, err := d.HasProviderKeys("deepseek"); err != nil || has {
		t.Errorf("HasProviderKeys after deleting all = %v, %v", has, err)
	}
}

func TestProviderKeysValidationAndHint(t *testing.T) {
	d := openKeysDB(t)
	if _, err := d.AddProviderKey("", "n", "secret"); err == nil {
		t.Error("empty provider must fail")
	}
	if _, err := d.AddProviderKey("openai", "", "secret"); err == nil {
		t.Error("empty name must fail")
	}
	if _, err := d.AddProviderKey("openai", "n", ""); err == nil {
		t.Error("empty secret must fail")
	}
	short, err := d.AddProviderKey("openai", "short", "abcd")
	if err != nil {
		t.Fatalf("AddProviderKey short: %v", err)
	}
	if short.Hint != "…" {
		t.Errorf("short hint = %q, want …", short.Hint)
	}
	trimmed, err := d.AddProviderKey(" openai ", " padded ", "  sk-padded-1234  ")
	if err != nil {
		t.Fatalf("AddProviderKey trimmed: %v", err)
	}
	if trimmed.Provider != "openai" || trimmed.Name != "padded" || trimmed.Hint != "…1234" {
		t.Errorf("trimmed = %+v", trimmed)
	}
}

func TestProviderKeysIsolationAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ares.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddProviderKey("deepseek", "main", "sk-deepseek-1111"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddProviderKey("anthropic", "main", "sk-anthropic-2222"); err != nil {
		t.Fatal(err)
	}
	// First key of each provider is independent and auto-active.
	if s, n, ok, err := d.ActiveProviderKey("deepseek"); err != nil || !ok || s != "sk-deepseek-1111" || n != "main" {
		t.Fatalf("deepseek active = %q/%q/%v/%v", s, n, ok, err)
	}
	if s, n, ok, err := d.ActiveProviderKey("anthropic"); err != nil || !ok || s != "sk-anthropic-2222" || n != "main" {
		t.Fatalf("anthropic active = %q/%q/%v/%v", s, n, ok, err)
	}
	if _, _, ok, err := d.ActiveProviderKey("openai"); err != nil || ok {
		t.Errorf("openai active = ok=%v err=%v, want none", ok, err)
	}
	all, err := d.ListProviderKeys("")
	if err != nil || len(all) != 2 || all[0].Provider != "anthropic" || all[1].Provider != "deepseek" {
		t.Fatalf("ListProviderKeys(all) = %+v, %v", all, err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	d2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	if s, _, ok, err := d2.ActiveProviderKey("deepseek"); err != nil || !ok || s != "sk-deepseek-1111" {
		t.Errorf("after reopen: %q, %v, %v", s, ok, err)
	}
	if list, err := d2.ListProviderKeys("deepseek"); err != nil || len(list) != 1 || list[0].Hint != "…1111" {
		t.Errorf("after reopen list = %+v, %v", list, err)
	}
}

func TestProviderKeysTamperedSecret(t *testing.T) {
	d := openKeysDB(t)
	if _, err := d.AddProviderKey("deepseek", "main", "sk-secret-value-9876"); err != nil {
		t.Fatal(err)
	}
	var enc string
	if err := d.db.QueryRow(`SELECT key_enc FROM provider_keys WHERE provider = 'deepseek' AND name = 'main'`).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	// List must never decrypt, even with corrupt key_enc.
	prefix, body, ok := strings.Cut(enc, ":")
	if !ok {
		t.Fatalf("unexpected key_enc format: %q", enc)
	}
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil || len(raw) == 0 {
		t.Fatalf("decode key_enc: %v", err)
	}
	raw[len(raw)-1] ^= 0xff
	tampered := prefix + ":" + base64.StdEncoding.EncodeToString(raw)
	if _, err := d.db.Exec(`UPDATE provider_keys SET key_enc = ? WHERE provider = 'deepseek' AND name = 'main'`, tampered); err != nil {
		t.Fatal(err)
	}
	if list, err := d.ListProviderKeys("deepseek"); err != nil || len(list) != 1 {
		t.Errorf("ListProviderKeys with corrupt secret = %+v, %v", list, err)
	}
	secret, name, ok, err := d.ActiveProviderKey("deepseek")
	if err == nil {
		t.Fatalf("ActiveProviderKey(tampered) = %q/%q/%v, want error", secret, name, ok)
	}
	if !strings.Contains(err.Error(), "deepseek") || !strings.Contains(err.Error(), "main") {
		t.Errorf("error must mention provider and key name: %v", err)
	}
	if strings.Contains(err.Error(), tampered) || strings.Contains(err.Error(), body) {
		t.Errorf("error leaks ciphertext: %v", err)
	}
}

func TestProviderKeySecretAndLocalizedDecryptError(t *testing.T) {
	d := openKeysDB(t)
	if _, err := d.AddProviderKey("deepseek", "main", "sk-secret-lang-1234"); err != nil {
		t.Fatal(err)
	}
	secret, ok, err := d.ProviderKeySecret("deepseek", "main")
	if err != nil || !ok || secret != "sk-secret-lang-1234" {
		t.Errorf("ProviderKeySecret = %q, %v, %v", secret, ok, err)
	}
	if _, ok, err := d.ProviderKeySecret("deepseek", "missing"); err != nil || ok {
		t.Errorf("ProviderKeySecret(missing) = %v, %v; want false, nil", ok, err)
	}
	if _, err := d.db.Exec(`UPDATE provider_keys SET key_enc = 'v1:AAAA' WHERE provider='deepseek' AND name='main'`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := d.ActiveProviderKeyLang("deepseek", "en"); err == nil || !strings.Contains(err.Error(), "cannot decrypt") {
		t.Errorf("ActiveProviderKeyLang(en) = %v, want cannot decrypt", err)
	}
	if _, _, _, err := d.ActiveProviderKeyLang("deepseek", "ru"); err == nil || !strings.Contains(err.Error(), "не удалось расшифровать") {
		t.Errorf("ActiveProviderKeyLang(ru) = %v, want Russian decrypt message", err)
	}
	if _, _, err := d.ProviderKeySecret("deepseek", "main"); err == nil {
		t.Error("ProviderKeySecret(tampered) should fail")
	}
}
