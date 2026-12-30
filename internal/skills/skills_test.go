package skills

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeSkillFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverAllRootsNestedAndSorting(t *testing.T) {
	settings := t.TempDir()
	workspace := t.TempDir()

	// user
	writeSkillFile(t, filepath.Join(settings, "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: \"Выкладка на прод\"\n---\n# Deploy\nbody\n")
	// project .ares/skills (прямой потомок)
	writeSkillFile(t, filepath.Join(workspace, ".ares", "skills", "alpha", "SKILL.md"),
		"---\nname: Alpha\ndescription: 'Первый навык'\n---\nbody\n")
	// project .agents/skills (вложенный каталог)
	writeSkillFile(t, filepath.Join(workspace, ".agents", "skills", "team", "nested", "zeta", "SKILL.md"),
		"---\nname: zeta\ndescription: Zeta skill\nextra: ignored\n---\nbody\n")

	got := Discover(settings, workspace)
	if len(got) != 3 {
		t.Fatalf("ожидалось 3 навыка, получено %d: %+v", len(got), got)
	}
	// сортировка по имени без учёта регистра: Alpha, deploy, zeta
	if got[0].Name != "Alpha" || got[1].Name != "deploy" || got[2].Name != "zeta" {
		t.Fatalf("порядок = %q, %q, %q", got[0].Name, got[1].Name, got[2].Name)
	}
	if got[0].Source != SourceProject || got[0].Description != "Первый навык" {
		t.Errorf("alpha = %+v", got[0])
	}
	if got[0].Dir != filepath.Join(workspace, ".ares", "skills", "alpha") || got[0].Path != filepath.Join(got[0].Dir, "SKILL.md") {
		t.Errorf("alpha paths = %q / %q", got[0].Dir, got[0].Path)
	}
	if got[1].Source != SourceUser || got[1].Description != "Выкладка на прод" {
		t.Errorf("deploy = %+v", got[1])
	}
	if got[2].Source != SourceProject || got[2].Dir != filepath.Join(workspace, ".agents", "skills", "team", "nested", "zeta") {
		t.Errorf("zeta = %+v", got[2])
	}
}

func TestParseFallbacks(t *testing.T) {
	settings := t.TempDir()
	// без frontmatter: имя = каталог, описание = первая непустая не-заголовочная строка тела
	writeSkillFile(t, filepath.Join(settings, "skills", "no-front", "SKILL.md"),
		"# Заголовок\n\n  Первая строка описания  \nвторая\n")
	// frontmatter без name: имя = каталог
	writeSkillFile(t, filepath.Join(settings, "skills", "only-desc", "SKILL.md"),
		"---\ndescription: \"Из frontmatter\"\n---\n# H\ntext\n")
	// незакрытый frontmatter трактуется как тело
	writeSkillFile(t, filepath.Join(settings, "skills", "broken", "SKILL.md"),
		"---\nbody line\n")
	writeSkillFile(t, filepath.Join(settings, "skills", "crlf", "SKILL.md"),
		"---\r\nname: crlf\r\ndescription: \"CRLF описание\"\r\n---\r\nbody\r\n")

	got := Discover(settings, "")
	byName := map[string]Skill{}
	for _, skill := range got {
		byName[skill.Name] = skill
	}
	if s := byName["no-front"]; s.Description != "Первая строка описания" {
		t.Errorf("no-front = %+v", s)
	}
	if s := byName["only-desc"]; s.Description != "Из frontmatter" {
		t.Errorf("only-desc = %+v", s)
	}
	if s, ok := byName["broken"]; !ok || s.Description != "body line" {
		t.Errorf("broken = %+v, ok=%v", s, ok)
	}
	if s, ok := byName["broken"]; ok && s.Name != "broken" {
		t.Errorf("имя для незакрытого frontmatter = %q", s.Name)
	}
	if s := byName["crlf"]; s.Description != "CRLF описание" {
		t.Errorf("crlf = %+v", s)
	}
}

func TestProjectOverridesUserAndMissingDirs(t *testing.T) {
	settings := t.TempDir()
	workspace := t.TempDir()
	writeSkillFile(t, filepath.Join(settings, "skills", "shared", "SKILL.md"),
		"---\nname: shared\ndescription: user version\n---\n")
	writeSkillFile(t, filepath.Join(workspace, ".ares", "skills", "shared", "SKILL.md"),
		"---\nname: shared\ndescription: project version\n---\n")

	got := Discover(settings, workspace)
	if len(got) != 1 || got[0].Source != SourceProject || got[0].Description != "project version" {
		t.Fatalf("проектный навык должен перекрывать пользовательский: %+v", got)
	}
	// .agents/skills перекрывает .ares/skills (позже в порядке)
	writeSkillFile(t, filepath.Join(workspace, ".agents", "skills", "shared", "SKILL.md"),
		"---\nname: shared\ndescription: agents version\n---\n")
	got = Discover(settings, workspace)
	if len(got) != 1 || got[0].Description != "agents version" {
		t.Fatalf("поздний корень должен перекрывать: %+v", got)
	}

	if empty := Discover(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "missing")); len(empty) != 0 {
		t.Errorf("отсутствующие каталоги должны давать пустой список: %+v", empty)
	}
	if empty := Discover("", ""); len(empty) != 0 {
		t.Errorf("пустые пути должны давать пустой список: %+v", empty)
	}
}

func TestInvalidEntriesSkippedAndSkippedDirs(t *testing.T) {
	settings := t.TempDir()
	// SKILL.md — каталог, а не файл: пропускаем
	if err := os.MkdirAll(filepath.Join(settings, "skills", "bad", "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkillFile(t, filepath.Join(settings, "skills", ".git", "hidden", "SKILL.md"), "---\nname: hidden\n---\n")
	writeSkillFile(t, filepath.Join(settings, "skills", "node_modules", "pkg", "SKILL.md"), "---\nname: pkg\n---\n")
	writeSkillFile(t, filepath.Join(settings, "skills", "good", "SKILL.md"), "---\nname: good\ndescription: ok\n---\n")

	got := Discover(settings, "")
	if len(got) != 1 || got[0].Name != "good" {
		t.Fatalf("ожидался только good: %+v", got)
	}
}

// symlinkOrSkip создаёт symlink; если ОС не разрешает (Windows без привилегий) — пропускает тест.
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink недоступен: %v", err)
	}
}

func TestSymlinkDirNotFollowed(t *testing.T) {
	settings := t.TempDir()
	outside := t.TempDir()
	writeSkillFile(t, filepath.Join(outside, "linked", "SKILL.md"), "---\nname: linked\n---\n")
	symlinkOrSkip(t, outside, filepath.Join(settings, "skills", "sym"))
	if got := Discover(settings, ""); len(got) != 0 {
		t.Errorf("symlink-каталог не должен обходиться: %+v", got)
	}
}

func TestSymlinkDiscoveryRootNotFollowed(t *testing.T) {
	// пользовательский корень <settingsDir>/skills — symlink на каталог с навыком
	settings := t.TempDir()
	outside := t.TempDir()
	writeSkillFile(t, filepath.Join(outside, "skills", "secret", "SKILL.md"), "---\nname: secret\n---\n")
	symlinkOrSkip(t, filepath.Join(outside, "skills"), filepath.Join(settings, "skills"))
	if got := Discover(settings, ""); len(got) != 0 {
		t.Errorf("symlink-корень skills не должен обходиться: %+v", got)
	}

	// проектный корень <workspace>/.ares/skills — symlink на каталог с навыком
	workspace := t.TempDir()
	symlinkOrSkip(t, filepath.Join(outside, "skills"), filepath.Join(workspace, ".ares", "skills"))
	if got := Discover(t.TempDir(), workspace); len(got) != 0 {
		t.Errorf("symlink workspace/.ares/skills не должен обходиться: %+v", got)
	}

	// промежуточный <workspace>/.agents — symlink на внешний каталог
	workspace2 := t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(workspace2, ".agents"))
	if got := Discover(t.TempDir(), workspace2); len(got) != 0 {
		t.Errorf("symlink workspace/.agents не должен обходиться: %+v", got)
	}
}

func TestSymlinkSkillFileSkipped(t *testing.T) {
	settings := t.TempDir()
	outside := t.TempDir()
	external := filepath.Join(outside, "SKILL.md")
	writeSkillFile(t, external, "---\nname: secret\n---\n")
	symlinkOrSkip(t, external, filepath.Join(settings, "skills", "linked", "SKILL.md"))
	if got := Discover(settings, ""); len(got) != 0 {
		t.Errorf("symlink SKILL.md не должен считаться навыком: %+v", got)
	}

	// symlink-файл внутри каталога навыка не попадает в BundledFiles
	dir := filepath.Join(settings, "skills", "real")
	writeSkillFile(t, filepath.Join(dir, "SKILL.md"), "---\nname: real\n---\n")
	writeSkillFile(t, filepath.Join(dir, "own.md"), "own")
	symlinkOrSkip(t, external, filepath.Join(dir, "leak.md"))
	skill, ok := Find(Discover(settings, ""), "real")
	if !ok {
		t.Fatal("навык real не найден")
	}
	got := BundledFiles(skill, 100)
	if !reflect.DeepEqual(got, []string{"own.md"}) {
		t.Errorf("BundledFiles = %v, want [own.md]", got)
	}
}

// TestPluginSkillsDiscovery: скиллы плагинов лежат в <settingsDir>/plugins/<id>/skills/<name>/SKILL.md
// (SourcePlugin); плагин перекрывает user, проект перекрывает plugin.
func TestPluginSkillsDiscovery(t *testing.T) {
	settings := t.TempDir()
	workspace := t.TempDir()
	writeSkillFile(t, filepath.Join(settings, "plugins", "ponytail", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: plugin deploy\n---\n")
	got := Discover(settings, workspace)
	if len(got) != 1 || got[0].Source != SourcePlugin || got[0].Description != "plugin deploy" {
		t.Fatalf("plugin skill = %+v", got)
	}

	// плагин перекрывает пользовательский навык с тем же именем
	writeSkillFile(t, filepath.Join(settings, "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: user deploy\n---\n")
	got = Discover(settings, workspace)
	if len(got) != 1 || got[0].Source != SourcePlugin || got[0].Description != "plugin deploy" {
		t.Fatalf("plugin must override user: %+v", got)
	}

	// проектный навык перекрывает плагинный
	writeSkillFile(t, filepath.Join(workspace, ".ares", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: project deploy\n---\n")
	got = Discover(settings, workspace)
	if len(got) != 1 || got[0].Source != SourceProject || got[0].Description != "project deploy" {
		t.Fatalf("project must override plugin: %+v", got)
	}
}

// TestPluginSkillsSymlinkDirIgnored: symlink-каталог плагина и symlink skills не обходятся.
func TestPluginSkillsSymlinkDirIgnored(t *testing.T) {
	settings := t.TempDir()
	outside := t.TempDir()
	writeSkillFile(t, filepath.Join(outside, "skills", "x", "SKILL.md"), "---\nname: x\n---\n")
	symlinkOrSkip(t, outside, filepath.Join(settings, "plugins", "evil"))
	if got := Discover(settings, ""); len(got) != 0 {
		t.Errorf("symlink plugin dir must be ignored: %+v", got)
	}

	writeSkillFile(t, filepath.Join(outside, "skills2", "y", "SKILL.md"), "---\nname: y\n---\n")
	if err := os.MkdirAll(filepath.Join(settings, "plugins", "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(outside, "skills2"), filepath.Join(settings, "plugins", "p", "skills"))
	if got := Discover(settings, ""); len(got) != 0 {
		t.Errorf("symlink plugin skills dir must be ignored: %+v", got)
	}
}

func TestFindCaseInsensitive(t *testing.T) {
	list := []Skill{{Name: "Deploy"}, {Name: "review"}}
	if s, ok := Find(list, "  dEpLoY "); !ok || s.Name != "Deploy" {
		t.Errorf("Find case-insensitive: %+v, %v", s, ok)
	}
	if _, ok := Find(list, "missing"); ok {
		t.Error("отсутствующий навык не должен находиться")
	}
	if _, ok := Find(list, ""); ok {
		t.Error("пустое имя не должно находиться")
	}
}

func TestBundledFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skill")
	writeSkillFile(t, filepath.Join(dir, "SKILL.md"), "---\nname: s\n---\n")
	writeSkillFile(t, filepath.Join(dir, "b.md"), "b")
	writeSkillFile(t, filepath.Join(dir, "a.txt"), "a")
	writeSkillFile(t, filepath.Join(dir, "refs", "guide.md"), "g")
	writeSkillFile(t, filepath.Join(dir, "refs", "deep", "x.md"), "x")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkillFile(t, filepath.Join(dir, ".git", "config"), "ignored")

	skill := Skill{Name: "s", Dir: dir, Path: filepath.Join(dir, "SKILL.md")}
	got := BundledFiles(skill, 100)
	want := []string{"a.txt", "b.md", "refs/deep/x.md", "refs/guide.md"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BundledFiles = %v, want %v", got, want)
	}
	limited := BundledFiles(skill, 2)
	if len(limited) != 2 || !reflect.DeepEqual(limited, want[:2]) {
		t.Errorf("limit 2 = %v", limited)
	}
	if all := BundledFiles(skill, 0); len(all) != 4 {
		t.Errorf("limit 0 должен брать дефолт 100: %v", all)
	}
}
