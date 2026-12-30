package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/storage"
)

func TestCLIProjectsAddWithWorkspaces(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	t.Setenv("ARES_DATA_DIR", dataDir)
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_ROLES_FILE", "")
	t.Setenv("ARES_WORKSPACE", "")
	t.Setenv("AI_API_KEY", "")
	isolateSettings(t)
	t.Chdir(root)

	dir1, dir2, dir3 := t.TempDir(), t.TempDir(), t.TempDir()
	store := storage.New(dataDir)
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws1", Path: dir1}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace(storage.Workspace{Name: "ws2", Path: dir2}); err != nil {
		t.Fatal(err)
	}

	addOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "add", "WS Project", "--workspace", "ws1", "--workspace", "WS2"}); code != 0 {
			t.Fatalf("projects add workspace-only exit = %d", code)
		}
	})
	if !strings.Contains(addOut, "WS Project") || !strings.Contains(addOut, "ws1, ws2") {
		t.Errorf("add output = %q", addOut)
	}
	proj, err := store.GetProject("ws project")
	if err != nil || proj == nil {
		t.Fatalf("GetProject: %+v, %v", proj, err)
	}
	if len(proj.Paths) != 0 {
		t.Errorf("paths = %v, want empty", proj.Paths)
	}
	if len(proj.Workspaces) != 2 || proj.Workspaces[0] != "ws1" || proj.Workspaces[1] != "ws2" {
		t.Errorf("workspaces = %v, want [ws1 ws2]", proj.Workspaces)
	}

	listOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "list"}); code != 0 {
			t.Fatalf("projects list exit = %d", code)
		}
	})
	if !strings.Contains(listOut, "WS Project") || !strings.Contains(listOut, "workspaces: ws1, ws2") {
		t.Errorf("list output = %q", listOut)
	}
	showOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "show", "ws project"}); code != 0 {
			t.Fatalf("projects show exit = %d", code)
		}
	})
	if !strings.Contains(showOut, "workspaces:") || !strings.Contains(showOut, "  - ws1") {
		t.Errorf("show output = %q", showOut)
	}
	jsonOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "list", "--json"}); code != 0 {
			t.Fatalf("projects list --json exit = %d", code)
		}
	})
	if !strings.Contains(jsonOut, `"workspaces"`) || !strings.Contains(jsonOut, `"ws1"`) {
		t.Errorf("list --json output = %q", jsonOut)
	}

	if code := Run([]string{"projects", "add", "Both", "--path", dir3, "--workspace", "ws1", "--description", "D", "--workspace=ws2"}); code != 0 {
		t.Fatalf("projects add both exit = %d", code)
	}
	both, err := store.GetProject("both")
	if err != nil || both == nil || len(both.Paths) != 1 || len(both.Workspaces) != 2 || both.Description != "D" {
		t.Fatalf("both project = %+v, %v", both, err)
	}

	if errOut := captureStderrOnly(t, func() {
		if code := Run([]string{"projects", "add", "NoSrc"}); code == 0 {
			t.Error("projects add without sources must fail")
		}
	}); !strings.Contains(errOut, "at least one") {
		t.Errorf("NoSrc stderr = %q", errOut)
	}
	if errOut := captureStderrOnly(t, func() {
		if code := Run([]string{"projects", "add", "BadWs", "--workspace", "missing"}); code == 0 {
			t.Error("projects add with unknown workspace must fail")
		}
	}); !strings.Contains(errOut, "not found") {
		t.Errorf("BadWs stderr = %q", errOut)
	}
	if code := Run([]string{"projects", "add", "FlagErr", "--workspace"}); code == 0 {
		t.Error("projects add with --workspace without value must fail")
	}
	helpOut := captureStdout(t, func() {
		if code := Run([]string{"projects", "--help"}); code != 0 {
			t.Fatalf("projects --help exit = %d", code)
		}
	})
	if !strings.Contains(helpOut, "--workspace") {
		t.Errorf("usage without --workspace: %q", helpOut)
	}
}

// captureStderrOnly — вызов fn с перехватом stderr (stdout игнорируется).
func captureStderrOnly(t *testing.T, fn func()) string {
	t.Helper()
	return captureStderr(t, fn)
}
