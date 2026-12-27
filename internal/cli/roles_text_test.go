package cli

import (
	"strings"
	"testing"

	"ares/internal/roles"
)

// TestRolesTextUnlimitedMaxSteps: max_steps == 0 печатается как «0 (unlimited)» /
// «0 (без ограничения)», ненулевое — числом, а JSON всегда хранит число 0.
func TestRolesTextUnlimitedMaxSteps(t *testing.T) {
	rc := &roles.Config{
		Primary: "a",
		Order:   []string{"a"},
		Roles: map[string]*roles.RoleConfig{
			"a": {Model: "m", MaxSteps: 0, LLMTimeout: 30},
		},
	}
	for _, tc := range []struct{ lang, want string }{
		{"en", "max_steps: 0 (unlimited)"},
		{"ru", "max_steps: 0 (без ограничения)"},
	} {
		t.Setenv("ARES_LANG", tc.lang)
		if got := rolesText(rc, nil); !strings.Contains(got, tc.want) {
			t.Errorf("%s: rolesText без %q:\n%s", tc.lang, tc.want, got)
		}
	}
	t.Setenv("ARES_LANG", "en")
	if got := rolesJSON(rc); !strings.Contains(got, `"max_steps": 0`) {
		t.Errorf("JSON max_steps должен остаться числом 0:\n%s", got)
	}
	rc.Roles["a"].MaxSteps = 5
	if got := rolesText(rc, nil); !strings.Contains(got, "max_steps: 5") || strings.Contains(got, "(unlimited)") {
		t.Errorf("rolesText для max_steps=5:\n%s", got)
	}
	if got := rolesJSON(rc); !strings.Contains(got, `"max_steps": 5`) {
		t.Errorf("JSON max_steps=5:\n%s", got)
	}
}
