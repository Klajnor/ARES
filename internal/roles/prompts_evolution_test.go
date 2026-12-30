package roles

import (
	"strings"
	"testing"
)

// TestBuiltinPromptBaseAndEvolutionGating: все встроенные роли получают pi-style базу помощника;
// без Evolution в промпте нет инструкций по эволюции/самообновлению, с Evolution — блок есть.
func TestBuiltinPromptBaseAndEvolutionGating(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	roleList := []string{"orchestrator_smart", "orchestrator", "build", "plan", "worker", "reviewer", "worker-very-smart", "explore"}
	forbidden := []string{"self_branch", "self_merge", "self_push", "self_trial", "evolution_setup", "Пересборка", "Эволюция АРЭС", "ARES evolution", "ARES rebuild (evolution)"}
	for _, lang := range []string{"ru", "en"} {
		baseOpts := PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: lang}
		evoOpts := baseOpts
		evoOpts.Evolution = true
		for _, role := range roleList {
			p := BuildSystemPrompt(rc, role, baseOpts)
			if lang == "ru" {
				if !strings.Contains(p, "Ты — умный помощник-программист внутри ARES (АРЭС), coding agent harness.") || !strings.Contains(p, "Отвечай кратко") || !strings.Contains(p, "если эти тулы доступны роли") || !strings.Contains(p, "если доступен") {
					t.Errorf("%s RU: нет pi-style базы/условных тулов:\n%s", role, p)
				}
			} else if !strings.Contains(p, "You are a coding assistant running inside ARES, a coding agent harness.") || !strings.Contains(p, "Be concise in your responses. Show file paths clearly when working with files. Reply in the user's language (default: English).") || !strings.Contains(p, "when these tools are available to the role") || !strings.Contains(p, "when available") {
				t.Errorf("%s EN: нет pi-style базы/условных тулов:\n%s", role, p)
			}
			for _, bad := range []string{"доступны всем ролям", "available to all roles"} {
				if strings.Contains(strings.ToLower(p), strings.ToLower(bad)) {
					t.Errorf("%s/%s: база не должна утверждать %q", lang, role, bad)
				}
			}
			low := strings.ToLower(p)
			for _, bad := range forbidden {
				if strings.Contains(low, strings.ToLower(bad)) {
					t.Errorf("%s/%s: без Evolution не должно быть %q:\n%s", lang, role, bad, p)
				}
			}
			ev := BuildSystemPrompt(rc, role, evoOpts)
			for _, want := range []string{"self_branch", "self_merge", "self_push"} {
				if !strings.Contains(ev, want) {
					t.Errorf("%s/%s: с Evolution нет %q:\n%s", lang, role, want, ev)
				}
			}
			if !strings.Contains(ev, "evolution_setup") || !strings.Contains(ev, "self_trial") {
				t.Errorf("%s/%s: с Evolution нет evolution_setup/self_trial:\n%s", lang, role, ev)
			}
			if role == "orchestrator" && strings.Contains(ev, "worker-very-smart") {
				t.Errorf("%s: простой orchestrator с Evolution не должен упоминать worker-very-smart:\n%s", lang, ev)
			}
		}
	}
}

// TestPromptEfficiencyRules: правила эффективности по ревью сессий на месте у своих ролей.
func TestPromptEfficiencyRules(t *testing.T) {
	rc := load(t, t.TempDir(), map[string]string{})
	for _, lang := range []string{"ru", "en"} {
		opts := PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: lang}
		orch := BuildSystemPrompt(rc, "orchestrator_smart", opts)
		worker := BuildSystemPrompt(rc, "worker", opts)
		verySmart := BuildSystemPrompt(rc, "worker-very-smart", opts)
		reviewer := BuildSystemPrompt(rc, "reviewer", opts)
		ru := lang == "ru"
		checks := []struct {
			name  string
			text  string
			wants []string
		}{
			{"orchestrator", orch, []string{"git status/log/diff", "usage_stats", "self_checks сам", "knowledge-заметки", "одним куском", "только правки docs/changelog", "по мелочам"}},
			{"worker", worker, []string{"один раз в конце", "точечные go test", "docs/changelog.md/readme.md", "self_commit один раз", "только в ветке эволюции, никогда в main/master", "Не повторяй идентичные вызовы"}},
			{"very-smart", verySmart, []string{"один раз в конце", "точечные go test", "docs/changelog.md/readme.md", "только в ветке эволюции, никогда в main/master"}},
			{"build", BuildSystemPrompt(rc, "build", opts), []string{"только в ветке эволюции, никогда в main/master"}},
			{"reviewer", reviewer, []string{"синхронно через shell_exec", "420000–600000", "background + Start-Sleep", "точечные тесты затронутых пакетов", "полный go test ./... — максимум один раз", "Чисто docs/changelog правки не требуют нового полного ревью-раунда", "Не выдумывай проблемы"}},
		}
		if !ru {
			checks = []struct {
				name  string
				text  string
				wants []string
			}{
				{"orchestrator", orch, []string{"git status/log/diff", "usage_stats", "self_checks yourself", "knowledge notes", "in one piece", "only docs/changelog edits remain", "about trifles"}},
				{"worker", worker, []string{"once at the end", "targeted go test", "docs/changelog.md/readme.md", "commit once via self_commit", "on the evolution branch only, never in main/master", "Do not repeat identical calls"}},
				{"very-smart", verySmart, []string{"once at the end", "targeted go test", "docs/changelog.md/readme.md", "on the evolution branch only, never in main/master"}},
				{"build", BuildSystemPrompt(rc, "build", opts), []string{"on the evolution branch only, never in main/master"}},
				{"reviewer", reviewer, []string{"synchronously via shell_exec", "420000–600000", "background + Start-Sleep", "targeted tests of the affected packages", "full go test ./... at most once", "Pure docs/changelog edits do not need a new full review round", "Do not invent problems"}},
			}
		}
		for _, c := range checks {
			for _, want := range c.wants {
				if !strings.Contains(strings.ToLower(c.text), strings.ToLower(want)) {
					t.Errorf("%s/%s: нет %q:\n%s", lang, c.name, want, c.text)
				}
			}
		}
	}
}

// TestCustomPromptEvolutionGating: пользовательский промпт получает runtime-блок и блок эволюции
// только при Evolution=true.
func TestCustomPromptEvolutionGating(t *testing.T) {
	dir := t.TempDir()
	writeRoles(t, dir, `{"roles": {"worker": {"system_prompt": "Ты — свой worker."}}}`)
	rc := load(t, dir, map[string]string{})
	p := BuildSystemPrompt(rc, "worker", PromptOptions{RootDir: "/root", KnowledgeDir: "/kb", Lang: "ru"})
	if !strings.HasPrefix(p, "Ты — свой worker.") || !strings.Contains(p, "Контекст АРЭС:") {
		t.Errorf("custom prompt потерял текст/контекст:\n%s", p)
	}
	for _, bad := range []string{"self_branch", "self_push", "self_merge", "evolution_setup", "Пересборка", "Эволюция АРЭС"} {
		if strings.Contains(strings.ToLower(p), strings.ToLower(bad)) {
			t.Errorf("custom prompt без Evolution не должен содержать %q:\n%s", bad, p)
		}
	}
	evo := BuildSystemPrompt(rc, "worker", PromptOptions{RootDir: "/root", KnowledgeDir: "/kb", Lang: "ru", Evolution: true})
	for _, want := range []string{"self_branch", "self_push", "self_merge", "evolution_setup", "self_trial"} {
		if !strings.Contains(evo, want) {
			t.Errorf("custom prompt с Evolution не содержит %q:\n%s", want, evo)
		}
	}
}
