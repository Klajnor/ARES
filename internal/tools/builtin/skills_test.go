package builtin

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/tools"
)

func TestSkillReadReturnsContentAndBundledFiles(t *testing.T) {
	t.Parallel()
	settings := t.TempDir()
	workspace := t.TempDir()
	writeTestFile(t, filepath.Join(settings, "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Деплой\n---\n# Deploy\nStep 1\n")
	writeTestFile(t, filepath.Join(settings, "skills", "deploy", "refs", "guide.md"), "guide")

	tool := findTool(t, SkillsTools(), "skill_read")
	tctx := tools.ToolContext{RootDir: t.TempDir(), WorkspaceDir: workspace, SettingsDir: settings}
	out, err := tool.Execute(context.Background(), map[string]any{"name": "Deploy"}, tctx)
	if err != nil {
		t.Fatalf("skill_read: %v", err)
	}
	for _, want := range []string{"skill: deploy", "# Deploy", "Step 1", "Bundled files:", "- refs/guide.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("вывод не содержит %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "- SKILL.md") {
		t.Errorf("SKILL.md не должен попадать в Bundled files:\n%s", out)
	}
}

func TestSkillReadWorkspaceOverridesUser(t *testing.T) {
	t.Parallel()
	settings := t.TempDir()
	workspace := t.TempDir()
	writeTestFile(t, filepath.Join(settings, "skills", "s", "SKILL.md"), "USER CONTENT")
	writeTestFile(t, filepath.Join(workspace, ".agents", "skills", "s", "SKILL.md"), "PROJECT CONTENT")

	tool := findTool(t, SkillsTools(), "skill_read")
	tctx := tools.ToolContext{RootDir: workspace, WorkspaceDir: workspace, SettingsDir: settings}
	out, err := tool.Execute(context.Background(), map[string]any{"name": "S"}, tctx)
	if err != nil {
		t.Fatalf("skill_read: %v", err)
	}
	if !strings.Contains(out, "PROJECT CONTENT") || strings.Contains(out, "USER CONTENT") {
		t.Errorf("ожидалось содержимое проектного навыка:\n%s", out)
	}
	if !strings.Contains(out, "Bundled files: (none)") {
		t.Errorf("ожидался пустой список вложенных файлов:\n%s", out)
	}
}

func TestSkillReadNotFoundAndEmpty(t *testing.T) {
	t.Parallel()
	settings := t.TempDir()
	workspace := t.TempDir()
	tool := findTool(t, SkillsTools(), "skill_read")
	tctx := tools.ToolContext{RootDir: workspace, WorkspaceDir: workspace, SettingsDir: settings}

	_, err := tool.Execute(context.Background(), map[string]any{"name": "ghost"}, tctx)
	if err == nil || !strings.Contains(err.Error(), "не найден") || !strings.Contains(err.Error(), "навыки не найдены") {
		t.Errorf("пустой каталог: %v", err)
	}

	writeTestFile(t, filepath.Join(workspace, ".ares", "skills", "alpha", "SKILL.md"), "A")
	writeTestFile(t, filepath.Join(workspace, ".ares", "skills", "beta", "SKILL.md"), "B")
	_, err = tool.Execute(context.Background(), map[string]any{"name": "ghost"}, tctx)
	if err == nil || !strings.Contains(err.Error(), "не найден") || !strings.Contains(err.Error(), "alpha, beta") {
		t.Errorf("ненайденный навык должен перечислять доступные: %v", err)
	}
}

func TestSkillReadTruncation(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	big := strings.Repeat("a", maxSkillContentRunes+5000) + "TAIL-MARKER"
	writeTestFile(t, filepath.Join(workspace, ".ares", "skills", "big", "SKILL.md"), big)

	tool := findTool(t, SkillsTools(), "skill_read")
	tctx := tools.ToolContext{RootDir: workspace, WorkspaceDir: workspace, SettingsDir: t.TempDir()}
	out, err := tool.Execute(context.Background(), map[string]any{"name": "big"}, tctx)
	if err != nil {
		t.Fatalf("skill_read: %v", err)
	}
	if strings.Contains(out, "TAIL-MARKER") {
		t.Error("содержимое должно быть усечено до ~64 КБ")
	}
	if !strings.Contains(out, "…") {
		t.Error("ожидалась отметка усечения")
	}
	if len(out) > maxSkillContentRunes+1024 {
		t.Errorf("вывод слишком большой: %d байт", len(out))
	}
}

func TestSkillReadFallsBackToRootDir(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "skills", "rooty", "SKILL.md"), "ROOT CONTENT")
	tool := findTool(t, SkillsTools(), "skill_read")
	out, err := tool.Execute(context.Background(), map[string]any{"name": "rooty"}, tools.ToolContext{RootDir: root})
	if err != nil || !strings.Contains(out, "ROOT CONTENT") {
		t.Errorf("фолбэк на RootDir: out=%q err=%v", out, err)
	}
}
