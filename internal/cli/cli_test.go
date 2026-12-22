package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/buildinfo"
	"ares/internal/config"
	"ares/internal/roles"
)

func TestVersionText(t *testing.T) {
	oldRepo, oldUp, oldVersion, oldCommit := buildinfo.Repository, buildinfo.Upstream, buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() {
		buildinfo.Repository, buildinfo.Upstream, buildinfo.Version, buildinfo.Commit = oldRepo, oldUp, oldVersion, oldCommit
	})
	buildinfo.Repository = "fork/ares"
	buildinfo.Upstream = "acme/ares"
	buildinfo.Version = "9.9.9"
	buildinfo.Commit = "abc1234"
	t.Setenv("ARES_GITHUB_REPO", "")
	t.Setenv("ARES_UPSTREAM_REPO", "")

	got := versionText()
	for _, want := range []string{"Version: 9.9.9", "Commit: abc1234", "Repository: fork/ares", "Upstream: acme/ares"} {
		if !strings.Contains(got, want) {
			t.Errorf("versionText не содержит %q:\n%s", want, got)
		}
	}
}

func TestRolesTextAndJSON(t *testing.T) {
	dir := t.TempDir()
	rolesFile := filepath.Join(dir, "roles.json")
	content := `{
		"primary": "researcher",
		"max_delegation_depth": 2,
		"roles": {
			"researcher": {
				"description": "Исследователь",
				"model": "res-model",
				"api_key_env": "RESEARCHER_KEY",
				"system_prompt": "Ты — researcher.",
				"tools": ["self_read", "knowledge_search"],
				"can_delegate": true,
				"delegate_to": ["worker"]
			}
		}
	}`
	if err := os.WriteFile(rolesFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"DEEPSEEK_API_KEY": "sk-secret-cli-777",
		"ARES_DATA_DIR":    "./data",
		"ARES_ROLES_FILE":  rolesFile,
		"RESEARCHER_KEY":   "sk-researcher-secret-888",
	}
	cfg := config.LoadConfig(env, dir)
	all := buildTools()
	rc, err := roles.Load(&cfg, dir, env, roles.ToolNames(all))
	if err != nil {
		t.Fatalf("roles.Load: %v", err)
	}

	text := rolesText(rc, all)
	for _, want := range []string{
		"Источник: " + rolesFile,
		"Primary: researcher",
		"Max delegation depth: 2",
		"researcher [primary]",
		"модель: res-model",
		"can_delegate: да → worker",
		"self_read, knowledge_search",
		"can_delegate: нет",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rolesText не содержит %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "sk-secret-cli-777") || strings.Contains(text, "sk-researcher-secret-888") {
		t.Errorf("ключи не должны выводиться:\n%s", text)
	}

	doc := rolesJSON(rc)
	if strings.Contains(doc, "sk-secret-cli-777") || strings.Contains(doc, "sk-researcher-secret-888") {
		t.Errorf("ключи не должны выводиться в JSON:\n%s", doc)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("rolesJSON невалиден: %v\n%s", err, doc)
	}
	if parsed["primary"] != "researcher" || parsed["max_delegation_depth"].(float64) != 2 || parsed["source"] != rolesFile {
		t.Errorf("rolesJSON = %#v", parsed)
	}
	rolesMap := parsed["roles"].(map[string]any)
	researcher := rolesMap["researcher"].(map[string]any)
	if researcher["model"] != "res-model" || researcher["can_delegate"] != true || researcher["custom_system_prompt"] != true {
		t.Errorf("researcher в JSON = %#v", researcher)
	}
	if _, hasKey := researcher["api_key"]; hasKey {
		t.Error("api_key не должен попадать в вывод")
	}
}

func TestRunRolesErrors(t *testing.T) {
	t.Setenv("ARES_ROLES_FILE", filepath.Join(t.TempDir(), "missing.json"))
	if code := Run([]string{"roles"}); code == 0 {
		t.Fatal("отсутствующий ARES_ROLES_FILE должен давать ненулевой exit")
	}
	if code := Run([]string{"roles", "--bad-flag"}); code == 0 {
		t.Fatal("неизвестный флаг должен давать ненулевой exit")
	}
}
