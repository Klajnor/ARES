package roles

import (
	"strings"
	"testing"
)

func commonPrefixLen(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// TestBuildSystemPromptStablePrefixUnderVolatileChanges: волатильные строки хода (RepoInfo,
// TaskInfo, VolatileLines) идут в самом конце после ExtraPrompts/AGENTS.md, поэтому общий
// стабильный префикс между ходами сохраняется под prompt cache.
func TestBuildSystemPromptStablePrefixUnderVolatileChanges(t *testing.T) {
	stableDoc := "STABLE_AGENTS_DOC_MARKER: " + strings.Repeat("stable rule text. ", 300)
	for _, lang := range []string{"ru", "en"} {
		vTitle := "Current turn context (may change between turns):"
		if lang == "ru" {
			vTitle = "Контекст текущего хода (может меняться между ходами):"
		}
		for _, role := range []string{"orchestrator_smart", "worker", "reviewer", "plan"} {
			dir := t.TempDir()
			rc := load(t, dir, map[string]string{})
			base := PromptOptions{
				RootDir:      "/root",
				KnowledgeDir: "/kb",
				WorkspaceDir: "/ws",
				ExtraLines:   []string{"- stable workspace/skills line"},
				ExtraPrompts: []string{stableDoc},
				Lang:         lang,
			}
			p1opts := base
			p1opts.RepoInfo = "repo-commit-AAAA-1111"
			p1opts.TaskInfo = "task-A\nline2"
			p1opts.VolatileLines = []string{"evolve-status-A"}
			p2opts := base
			p2opts.RepoInfo = "repo-commit-BBBB-2222"
			p2opts.TaskInfo = "task-B"
			p2opts.VolatileLines = []string{"evolve-status-B"}
			p1 := BuildSystemPrompt(rc, role, p1opts)
			p2 := BuildSystemPrompt(rc, role, p2opts)
			if p1 == p2 {
				t.Fatalf("%s/%s: промпты с разными волатильными данными совпали", lang, role)
			}
			cut := strings.Index(p1, vTitle)
			if cut <= 0 {
				t.Fatalf("%s/%s: нет заголовка волатильной секции %q", lang, role, vTitle)
			}
			stablePart := p1[:cut]
			// strings.TrimSpace отрезает пробел в конце последнего повтора.
			if !strings.Contains(stablePart, "STABLE_AGENTS_DOC_MARKER") || !strings.Contains(stablePart, strings.Repeat("stable rule text. ", 299)) {
				t.Errorf("%s/%s: длинный ExtraPrompts/AGENTS.md не в стабильном префиксе до волатильной секции", lang, role)
			}
			if strings.Contains(stablePart, "repo-commit-AAAA-1111") || strings.Contains(stablePart, "task-A") || strings.Contains(stablePart, "evolve-status-A") {
				t.Errorf("%s/%s: волатильные строки попали в стабильный префикс", lang, role)
			}
			if !strings.HasPrefix(p2, stablePart) {
				t.Errorf("%s/%s: второй промпт не начинается тем же стабильным префиксом", lang, role)
			}
			idxDoc := strings.Index(p1, "STABLE_AGENTS_DOC_MARKER")
			idxVol := strings.Index(p1, "repo-commit-AAAA-1111")
			if idxDoc < 0 || idxVol < 0 || idxVol < idxDoc {
				t.Errorf("%s/%s: стабильный документ должен идти раньше волатильного хвоста (doc=%d vol=%d)", lang, role, idxDoc, idxVol)
			}
			for _, want := range []string{"repo-commit-AAAA-1111", "task-A", "line2", "evolve-status-A"} {
				if !strings.Contains(p1, want) {
					t.Errorf("%s/%s: p1 потерял %q", lang, role, want)
				}
			}
			for _, want := range []string{"repo-commit-BBBB-2222", "task-B", "evolve-status-B"} {
				if !strings.Contains(p2, want) {
					t.Errorf("%s/%s: p2 потерял %q", lang, role, want)
				}
			}
			cp := commonPrefixLen(p1, p2)
			if cp < len(stablePart) {
				t.Errorf("%s/%s: общий префикс %d < стабильного блока %d", lang, role, cp, len(stablePart))
			}
			if cp >= len(p1) {
				t.Errorf("%s/%s: промпты должны различаться только в волатильном хвосте", lang, role)
			}
		}
	}
}

func TestBuildSystemPromptNoVolatileNoExtraTail(t *testing.T) {
	dir := t.TempDir()
	rc := load(t, dir, map[string]string{})
	p := BuildSystemPrompt(rc, "worker", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en"})
	if strings.Contains(p, "Current turn context (may change between turns):") {
		t.Errorf("без волатильных строк секция не должна добавляться")
	}
	pWithExtra := BuildSystemPrompt(rc, "worker", PromptOptions{RootDir: "/r", KnowledgeDir: "/k", Lang: "en", ExtraPrompts: []string{"EXTRA_MARKER"}})
	if !strings.HasSuffix(pWithExtra, "Additional instructions (integrations):\nEXTRA_MARKER") {
		t.Errorf("без волатильных строк промпт должен заканчиваться ExtraPrompts")
	}
	if !strings.Contains(pWithExtra, "Контекст") && !strings.Contains(pWithExtra, "ARES context:") {
		t.Errorf("промпт потерял контекстный блок")
	}
}
