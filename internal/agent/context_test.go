package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// volatileSectionIndex возвращает индекс начала волатильной секции хода («Контекст текущего
// хода…» после ExtraPrompts/AGENTS.md) или len(prompt), если её нет.
func volatileSectionIndex(prompt string) int {
	for _, title := range []string{
		"\n\nCurrent turn context (may change between turns):\n",
		"\n\nКонтекст текущего хода (может меняться между ходами):\n",
	} {
		if i := strings.Index(prompt, title); i >= 0 {
			return i
		}
	}
	return len(prompt)
}

func contextPrompt(t *testing.T, lang string, workspaces []string, extra []string) string {
	t.Helper()
	scripts := map[RoleName][]fakeStep{
		RoleOrchestrator: {{Text: "ok"}},
	}
	system, store, _, _, _, log := newMultiWorkspaceSystem(t, lang, scripts)
	system.extraPrompts = extra
	session, err := store.CreateSession("ctx", "orchestrator", "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if len(workspaces) > 0 {
		if _, err := store.SetSessionWorkspaces(session.ID, workspaces); err != nil {
			t.Fatalf("SetSessionWorkspaces: %v", err)
		}
	}
	if _, err := system.Run(context.Background(), RoleOrchestrator, "go", RunOptions{SessionID: session.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(*log) == 0 {
		t.Fatal("LLM не вызван")
	}
	return (*log)[0].System
}

func writeAgents(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, contextFileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestContextFilesSingleWorkspace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeAgents(t, dir, "Правило проекта: не менять API.")
	prompt := contextPrompt(t, "ru", []string{dir}, []string{"Интеграция X: делай Y"})
	header := "# Инструкции из workspace: " + path
	for _, want := range []string{header, "Правило проекта: не менять API.", "Интеграция X: делай Y"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("RU промпт не содержит %q\n%s", want, prompt)
		}
	}
	if strings.Index(prompt, "Интеграция X: делай Y") > strings.Index(prompt, header) {
		t.Error("интеграционные промпты должны идти перед инструкциями workspace")
	}
	if strings.Contains(prompt, "# Workspace instructions:") {
		t.Error("RU промпт не должен содержать английский заголовок")
	}

	dirEN := t.TempDir()
	pathEN := writeAgents(t, dirEN, "Project rule EN")
	promptEN := contextPrompt(t, "en", []string{dirEN}, nil)
	headerEN := "# Workspace instructions: " + pathEN
	for _, want := range []string{headerEN, "Project rule EN"} {
		if !strings.Contains(promptEN, want) {
			t.Errorf("EN промпт не содержит %q\n%s", want, promptEN)
		}
	}
	if strings.Contains(promptEN, "Инструкции из workspace") {
		t.Error("EN промпт не должен содержать русский заголовок")
	}

	// без AGENTS.md ExtraPrompts не меняются
	plain := t.TempDir()
	plainPrompt := contextPrompt(t, "ru", []string{plain}, []string{"Интеграция X: делай Y"})
	if !strings.Contains(plainPrompt, "Интеграция X: делай Y") {
		t.Error("интеграционный промпт потерян без AGENTS.md")
	}
	for _, bad := range []string{"# Инструкции из workspace:", "# Workspace instructions:"} {
		if strings.Contains(plainPrompt, bad) {
			t.Errorf("без AGENTS.md промпт содержит %q", bad)
		}
	}
}

func TestContextFilesMultipleWorkspacesOrder(t *testing.T) {
	t.Parallel()
	dirA := t.TempDir()
	dirB := t.TempDir()
	pathA := writeAgents(t, dirA, "Правила A")
	pathB := writeAgents(t, dirB, "Правила B")
	prompt := contextPrompt(t, "ru", []string{dirA, dirB}, nil)
	headerA := "# Инструкции из workspace: " + pathA
	headerB := "# Инструкции из workspace: " + pathB
	for _, want := range []string{headerA, "Правила A", headerB, "Правила B"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("промпт не содержит %q\n%s", want, prompt)
		}
	}
	if strings.Index(prompt, headerA) > strings.Index(prompt, headerB) {
		t.Error("контекстные файлы должны идти в порядке workspaces")
	}
}

func TestContextFilesSkipsInvalid(t *testing.T) {
	t.Parallel()
	t.Run("missing", func(t *testing.T) {
		dir := t.TempDir()
		prompt := contextPrompt(t, "ru", []string{dir}, nil)
		if strings.Contains(prompt, "# Инструкции из workspace:") {
			t.Error("отсутствующий AGENTS.md не должен попадать в промпт")
		}
	})
	t.Run("empty", func(t *testing.T) {
		dir := t.TempDir()
		writeAgents(t, dir, "  \n\t\n")
		prompt := contextPrompt(t, "ru", []string{dir}, nil)
		if strings.Contains(prompt, "# Инструкции из workspace:") {
			t.Error("пустой AGENTS.md не должен попадать в промпт")
		}
	})
	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, contextFileName), 0o755); err != nil {
			t.Fatal(err)
		}
		prompt := contextPrompt(t, "ru", []string{dir}, nil)
		if strings.Contains(prompt, "# Инструкции из workspace:") {
			t.Error("каталог AGENTS.md не должен попадать в промпт")
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		target := writeAgents(t, outside, "Секрет ссылки")
		if err := os.Symlink(target, filepath.Join(dir, contextFileName)); err != nil {
			t.Skipf("symlink недоступен: %v", err)
		}
		prompt := contextPrompt(t, "ru", []string{dir}, nil)
		if strings.Contains(prompt, "Секрет ссылки") || strings.Contains(prompt, "# Инструкции из workspace:") {
			t.Error("symlink AGENTS.md не должен попадать в промпт")
		}
	})
}

func TestContextFilesTruncationAndTotalCap(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("я", 20000) // 40000 байт > 32 KB
	dir := t.TempDir()
	path := writeAgents(t, dir, big)
	prompt := contextPrompt(t, "en", []string{dir}, nil)
	if !utf8.ValidString(prompt) {
		t.Error("промпт содержит разорванную UTF-8 руну")
	}
	header := "# Workspace instructions: " + path
	idx := strings.Index(prompt, header)
	if idx < 0 {
		t.Fatalf("нет заголовка %q", header)
	}
	// Контекстный блок AGENTS.md заканчивается перед волатильной секцией хода.
	section := prompt[idx+len(header)+1 : volatileSectionIndex(prompt)]
	if !strings.HasSuffix(section, contextTruncatedMarker) {
		t.Errorf("усечённый файл должен заканчиваться маркером, section len=%d", len(section))
	}
	content := strings.TrimSuffix(section, contextTruncatedMarker)
	if len(content) > contextFileMaxBytes {
		t.Errorf("контент файла %d байт > %d", len(content), contextFileMaxBytes)
	}
	if len(content) == 0 || strings.Contains(content, "\uFFFD") {
		t.Errorf("битый контент после усечения (len=%d)", len(content))
	}

	dirs := make([]string, 4)
	paths := make([]string, 4)
	for i := range dirs {
		dirs[i] = t.TempDir()
		paths[i] = writeAgents(t, dirs[i], fmt.Sprintf("FILE%d:", i)+strings.Repeat("x", 40000))
	}
	total := contextPrompt(t, "en", dirs, nil)
	last := -1
	for i := 0; i < 3; i++ {
		header := "# Workspace instructions: " + paths[i]
		pos := strings.Index(total, header)
		if pos < 0 {
			t.Errorf("файл %d должен присутствовать", i)
			continue
		}
		if pos < last {
			t.Errorf("файл %d нарушает порядок", i)
		}
		last = pos
	}
	if strings.Contains(total, "# Workspace instructions: "+paths[3]) {
		t.Error("4-й файл должен быть пропущен по общему лимиту")
	}
	if got := strings.Count(total, contextTruncatedMarker); got != 3 {
		t.Errorf("маркеров усечения = %d, ожидалось 3", got)
	}
	// суммарный объём добавленных блоков (заголовки + контент + маркеры) не превышает общий лимит
	found, payload, ok := sumContextBlocks(total, "# Workspace instructions: ", paths)
	if !ok {
		t.Error("нарушен порядок контекстных блоков")
	}
	if found != 3 {
		t.Errorf("включено блоков = %d, ожидалось 3", found)
	}
	if payload > contextTotalMaxBytes {
		t.Errorf("суммарный объём блоков %d байт > %d", payload, contextTotalMaxBytes)
	}
}

// sumContextBlocks возвращает число найденных блоков, их суммарный размер (заголовок + контент)
// и сохранение порядка путей в промпте.
func sumContextBlocks(prompt, headerPrefix string, paths []string) (found, total int, orderOK bool) {
	orderOK = true
	limit := volatileSectionIndex(prompt)
	last := -1
	for _, p := range paths {
		start := strings.Index(prompt, headerPrefix+p)
		if start < 0 {
			continue
		}
		end := limit
		if next := strings.Index(prompt[start+1:], "\n\n"+headerPrefix); next >= 0 && start+1+next < limit {
			end = start + 1 + next
		}
		found++
		total += end - start
		if start < last {
			orderOK = false
		}
		last = start
	}
	return found, total, orderOK
}

func TestContextFilesTotalCapCountsHeaders(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dirs := make([]string, 20)
	paths := make([]string, 20)
	for i := range dirs {
		dirs[i] = filepath.Join(base, fmt.Sprintf("many-%02d", i))
		if err := os.MkdirAll(dirs[i], 0o755); err != nil {
			t.Fatal(err)
		}
		paths[i] = writeAgents(t, dirs[i], fmt.Sprintf("FILE%02d:", i)+strings.Repeat("z", 6000))
	}
	prompt := contextPrompt(t, "en", dirs, nil)
	found, totalBytes, ok := sumContextBlocks(prompt, "# Workspace instructions: ", paths)
	if !ok {
		t.Error("нарушен порядок контекстных блоков")
	}
	if found == 0 || found >= len(dirs) {
		t.Errorf("включено блоков = %d, ожидалось 0 < found < %d", found, len(dirs))
	}
	if totalBytes > contextTotalMaxBytes {
		t.Errorf("суммарный объём блоков с заголовками %d > %d", totalBytes, contextTotalMaxBytes)
	}
	if totalBytes == 0 {
		t.Fatal("нет контекстных блоков")
	}
	const sectionMarker = "Additional instructions (integrations):\n"
	idx := strings.Index(prompt, sectionMarker)
	if idx < 0 {
		t.Fatal("нет секции дополнительных инструкций")
	}
	first := prompt[idx+len(sectionMarker):]
	// детерминизм: повторный запуск с теми же workspace даёт те же блоки
	prompt2 := contextPrompt(t, "en", dirs, nil)
	idx2 := strings.Index(prompt2, sectionMarker)
	if idx2 < 0 {
		t.Fatal("нет секции дополнительных инструкций во втором прогоне")
	}
	if second := prompt2[idx2+len(sectionMarker):]; first != second {
		t.Error("контекстные блоки недетерминированы")
	}
}

func TestContextFilesSmallLaterFileAfterUnfitLarge(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dirs := make([]string, 5)
	paths := make([]string, 5)
	for i := range dirs {
		dirs[i] = filepath.Join(base, fmt.Sprintf("w%d", i+1))
		if err := os.MkdirAll(dirs[i], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	headerLen := len("# Workspace instructions: ") + len(filepath.Join(dirs[0], contextFileName))
	for _, dir := range dirs[1:] {
		if len(filepath.Join(dir, contextFileName)) != len(filepath.Join(dirs[0], contextFileName)) {
			t.Fatal("пути workspace разной длины")
		}
	}
	truncBlock := headerLen + 1 + contextFileMaxBytes + len(contextTruncatedMarker)
	remainingAfterTwo := contextTotalMaxBytes - 2*truncBlock
	residual := headerLen + 1 + len(contextTruncatedMarker) // ровно хватает на маркер 4-го файла, но не на контент
	thirdLen := remainingAfterTwo - headerLen - 1 - residual
	if thirdLen <= 0 || thirdLen > contextFileMaxBytes || residual <= 0 {
		t.Fatalf("не удалось подобрать размеры: third=%d residual=%d", thirdLen, residual)
	}
	paths[0] = writeAgents(t, dirs[0], strings.Repeat("a", 40000))
	paths[1] = writeAgents(t, dirs[1], strings.Repeat("b", 40000))
	paths[2] = writeAgents(t, dirs[2], strings.Repeat("c", thirdLen))
	paths[3] = writeAgents(t, dirs[3], strings.Repeat("d", 40000))
	paths[4] = writeAgents(t, dirs[4], "tiny")

	prompt := contextPrompt(t, "en", dirs, nil)
	for _, i := range []int{0, 1, 2, 4} {
		if !strings.Contains(prompt, "# Workspace instructions: "+paths[i]) {
			t.Errorf("файл %d должен быть включён", i)
		}
	}
	if strings.Contains(prompt, "# Workspace instructions: "+paths[3]) {
		t.Error("4-й файл не влезает даже с маркером и должен быть пропущен")
	}
	found, totalBytes, ok := sumContextBlocks(prompt, "# Workspace instructions: ", paths)
	if !ok || found != 4 {
		t.Errorf("found=%d ok=%v, ожидалось 4 включённых блока", found, ok)
	}
	if totalBytes > contextTotalMaxBytes {
		t.Errorf("суммарный объём блоков с заголовками %d > %d", totalBytes, contextTotalMaxBytes)
	}
	if got := strings.Count(prompt, contextTruncatedMarker); got != 2 {
		t.Errorf("маркеров усечения = %d, ожидалось 2 (у файлов 0 и 1)", got)
	}
}
