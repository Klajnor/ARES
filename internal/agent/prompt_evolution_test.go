package agent

import (
	"context"
	"strings"
	"testing"
)

// TestRunSystemPromptSelfUpdateGatedByRepoRoot: блок эволюции и строка пересборки попадают в
// системный промпт только когда RootDir — репозиторий ARES (go.mod module ares).
func TestRunSystemPromptSelfUpdateGatedByRepoRoot(t *testing.T) {
	for _, tc := range []struct {
		name string
		repo bool
	}{
		{"non-repo", false},
		{"ares-repo", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.repo {
				root = makeRepoDir(t)
			}
			stubResolveRootDir(t, "")
			capture := &captureSystemLLM{}
			factory := func(RoleName, string) LlmLike { return capture }
			system, _ := newLookupTestSystem(t, root, map[string]string{"ARES_LANG": "en"}, nil, factory, nil)
			if _, err := system.Run(context.Background(), RoleWorker, "hello", RunOptions{}); err != nil {
				t.Fatalf("Run: %v", err)
			}
			prompts := capture.snapshot()
			if len(prompts) == 0 {
				t.Fatal("системный промпт не захвачен")
			}
			p := prompts[0]
			if !strings.Contains(p, "Your role is worker,") {
				t.Errorf("нет pi-style базы/роли:\n%s", p)
			}
			if tc.repo {
				for _, want := range []string{"ARES evolution (an extra mode)", "evolution branch", "self_branch", "self_push", "self_merge", "self_trial", "evolution_setup", "ARES rebuild (evolution)"} {
					if !strings.Contains(p, want) {
						t.Errorf("repo prompt не содержит %q:\n%s", want, p)
					}
				}
			} else {
				for _, bad := range []string{"self_branch", "self_push", "self_merge", "self_trial", "evolution_setup", "ARES evolution", "ARES rebuild (evolution)", "Rebuild (evolution)"} {
					if strings.Contains(strings.ToLower(p), strings.ToLower(bad)) {
						t.Errorf("non-repo prompt не должен содержать %q:\n%s", bad, p)
					}
				}
			}
		})
	}
}

// TestEvolutionPromptLineEmptyOutsideRepo: вне репозитория ARES строка пересборки не считается и пуста.
func TestEvolutionPromptLineEmptyOutsideRepo(t *testing.T) {
	root := t.TempDir()
	stubResolveRootDir(t, "")
	system, _ := newLookupTestSystem(t, root, map[string]string{"ARES_LANG": "en"}, nil, nil, nil)
	if line := system.evolutionPromptLine(context.Background()); line != "" {
		t.Errorf("evolutionPromptLine(non-repo) = %q, want \"\"", line)
	}
}
