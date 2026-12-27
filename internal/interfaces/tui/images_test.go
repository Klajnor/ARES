package tui

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/agent"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/prompttpl"
	"ares/internal/storage"
)

const tuiTestPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func writeTUITestPNG(t *testing.T, path string) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(tuiTestPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// lastUserMessage возвращает последнее user-сообщение из снимка запроса.
func lastUserMessage(msgs []llm.Message) (llm.Message, bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i], true
		}
	}
	return llm.Message{}, false
}

// TestFullscreenImageAttachment: @img.png в полноэкранном режиме прикрепляет
// изображение (data URL в запросе), показывает маркер [image: ...] только в
// транскрипте, @note.txt остаётся текстом, @missing.png и 5 ссылок — ошибки
// без запуска хода; шаблон с @img.png тоже прикрепляет изображение.
func TestFullscreenImageAttachment(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	writeTUITestPNG(t, filepath.Join(ws, "img.png"))
	if err := os.WriteFile(filepath.Join(ws, "note.txt"), []byte("note text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	promptsDir := filepath.Join(env["ARES_HOME"], "prompts")
	if err := os.MkdirAll(promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "look.md"), []byte("see @img.png\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	llmFake := &scriptLLM{}
	tr, pw, codeCh, errOut := startFullscreen(t, root, ws, env, 120, 30, llmFake)

	// 1. Изображение прикреплено, маркер в транскрипте, текст не изменён.
	// Пробел перед Enter закрывает @-попап подсказок файлов, не меняя текст.
	mark := outputMark(tr)
	feed(t, pw, "look @img.png \r")
	waitOutputAfter(t, tr, mark, "reply-1", 5*time.Second)
	waitOutputAfter(t, tr, mark, "[image: img.png]", 3*time.Second)
	waitTurnDoneAfter(t, tr, mark, 1)
	msgs := llmFake.messagesAt(0)
	user, ok := lastUserMessage(msgs)
	if !ok {
		t.Fatalf("no user message in LLM request: %+v", msgs)
	}
	if user.Content != "look @img.png" {
		t.Errorf("user content = %q, want text unchanged", user.Content)
	}
	if len(user.Images) != 1 || user.Images[0] != (llm.Image{MediaType: "image/png", Data: tuiTestPNGBase64}) {
		t.Errorf("user images = %+v", user.Images)
	}

	// 2. Не-изображение @note.txt: без картинок, обычный текст.
	mark = outputMark(tr)
	feed(t, pw, "read @note.txt \r")
	waitOutputAfter(t, tr, mark, "reply-2", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 2)
	user, ok = lastUserMessage(llmFake.messagesAt(1))
	if !ok || user.Content != "read @note.txt" {
		t.Fatalf("note.txt user = %+v, %v", user, ok)
	}
	if len(user.Images) != 0 {
		t.Errorf("note.txt attached images: %+v", user.Images)
	}
	if strings.Contains(tr.out.String(), "[image: note.txt]") {
		t.Error("note.txt должен оставаться обычным текстом без маркера")
	}

	// 3. Отсутствующее изображение — ошибка, ход не запущен.
	calls := llmFake.callCount()
	feed(t, pw, "see @missing.png \r")
	waitOutput(t, tr, "failed to attach image missing.png", 3*time.Second)
	waitUntil(t, "ошибка missing.png", 3*time.Second, func() bool {
		return llmFake.callCount() == calls
	})
	if strings.Contains(tr.out.String(), "reply-3") {
		t.Error("ход запущен для отсутствующего изображения")
	}
	// При ошибке ввод сохраняется в редакторе — очищаем перед следующим сообщением.
	feed(t, pw, "\x15")

	// 4. Пять ссылок на изображения — tui.image.tooMany, ход не запущен.
	feed(t, pw, "many @img.png @img.png @img.png @img.png @img.png \r")
	waitOutput(t, tr, i18n.T("en", "tui.image.tooMany", llm.MaxImagesPerMessage), 3*time.Second)
	if llmFake.callCount() != calls {
		t.Errorf("ход запущен для 5 изображений: calls = %d", llmFake.callCount())
	}
	feed(t, pw, "\x15")

	// 5. Шаблон с @img.png — тоже прикрепляет изображение и маркер.
	mark = outputMark(tr)
	feed(t, pw, "/look\r")
	waitOutputAfter(t, tr, mark, "reply-3", 5*time.Second)
	waitTurnDoneAfter(t, tr, mark, 3)
	user, ok = lastUserMessage(llmFake.messagesAt(2))
	if !ok || strings.TrimSpace(user.Content) != "see @img.png" {
		t.Fatalf("template user = %+v, %v", user, ok)
	}
	if len(user.Images) != 1 || user.Images[0].MediaType != "image/png" {
		t.Errorf("template images = %+v", user.Images)
	}

	feed(t, pw, "/quit\r")
	waitExit(t, codeCh, errOut)
}

// TestLineModeImageAttachment: line-режим прикрепляет @img.png, печатает
// маркер, @note.txt остаётся текстом, @missing.png — строка ошибки без хода.
func TestLineModeImageAttachment(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, dataDir, ws, env := setupTUIEnv(t, "en")
	writeTUITestPNG(t, filepath.Join(ws, "img.png"))
	if err := os.WriteFile(filepath.Join(ws, "note.txt"), []byte("note text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	llmFake := &scriptLLM{}
	input := "look @img.png\nread @note.txt\nsee @missing.png\n/quit\n"
	var out, errOut bytes.Buffer
	code := Run(Options{
		RootDir: root, Workspace: ws, In: strings.NewReader(input), Out: &out, Err: &errOut, Env: env,
		LLMFactory: func(role agent.RoleName, model string) agent.LlmLike { return llmFake },
	})
	if code != 0 {
		t.Fatalf("Run exit = %d, err=%s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{
		"[image: img.png]",
		"reply-1",
		"reply-2",
		"Error: failed to attach image missing.png:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("line output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "[image: note.txt]") || strings.Contains(text, "reply-3") {
		t.Errorf("line output unexpected marker or turn:\n%s", text)
	}
	if llmFake.callCount() != 2 {
		t.Fatalf("LLM calls = %d, want 2", llmFake.callCount())
	}
	user, ok := lastUserMessage(llmFake.messagesAt(0))
	if !ok || user.Content != "look @img.png" || len(user.Images) != 1 || user.Images[0].MediaType != "image/png" {
		t.Errorf("line image user = %+v, %v", user, ok)
	}
	user, ok = lastUserMessage(llmFake.messagesAt(1))
	if !ok || user.Content != "read @note.txt" || len(user.Images) != 0 {
		t.Errorf("line note user = %+v, %v", user, ok)
	}
	// Маркер не попал в сохранённое сообщение.
	store := storage.New(dataDir)
	sessions, _ := store.ListSessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	msgs, _ := store.GetMessages(sessions[0].ID)
	found := false
	for _, m := range msgs {
		if m.Role == "user" && m.Content == "look @img.png" {
			found = len(m.Images) == 1
		}
	}
	if !found {
		t.Errorf("persisted user message missing image or changed text: %+v", msgs)
	}
}

// TestSubmitPreservesInputOnImageError: при ошибке загрузки изображения
// (обычное сообщение и шаблон) текст остаётся в редакторе, история не растёт.
func TestSubmitPreservesInputOnImageError(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})

	a.ed.SetText("look @missing.png")
	a.submit()
	if got := a.ed.Text(); got != "look @missing.png" {
		t.Errorf("editor text = %q, want input preserved", got)
	}
	if a.ed.HistoryLen() != 0 {
		t.Errorf("history = %d, want 0", a.ed.HistoryLen())
	}
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "failed to attach image missing.png") {
		t.Errorf("plain error block = %v %q", kind, text)
	}

	a.templates = []prompttpl.Template{{Name: "look", Body: "see @missing.png\n"}}
	a.ed.SetText("/look")
	a.submit()
	if got := a.ed.Text(); got != "/look" {
		t.Errorf("template editor text = %q, want input preserved", got)
	}
	if a.ed.HistoryLen() != 0 {
		t.Errorf("template history = %d, want 0", a.ed.HistoryLen())
	}
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "failed to attach image missing.png") {
		t.Errorf("template error block = %v %q", kind, text)
	}
}

// TestScanImagesResolution: относительные @-ссылки ищутся в корнях workspace
// (явный/workspace + effective workspaces сессии), абсолютные пути принимаются,
// расширения регистронезависимы, не-изображения игнорируются.
func TestScanImagesResolution(t *testing.T) {
	root, _, ws, env := setupTUIEnv(t, "en")
	a := newTestFSApp(t, root, ws, env, &fakeLLM{reply: "x"})
	extra := t.TempDir()
	writeTUITestPNG(t, filepath.Join(extra, "pic.PNG"))
	s, err := a.rt.Storage.CreateSession("img", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.Storage.SetSessionWorkspaces(s.ID, []string{extra}); err != nil {
		t.Fatal(err)
	}
	a.current = &s

	// pic.PNG лежит только в workspace сессии.
	images, names, err := scanImages(a.rt, a.current, "look @pic.PNG @note.txt @nope.txt @", "en")
	if err != nil {
		t.Fatalf("scanImages: %v", err)
	}
	if len(images) != 1 || len(names) != 1 || names[0] != "pic.PNG" || images[0].MediaType != "image/png" {
		t.Errorf("scanImages = %d images, names=%v", len(images), names)
	}

	// Абсолютный путь вне корней.
	absDir := t.TempDir()
	absPath := filepath.Join(absDir, "abs.png")
	writeTUITestPNG(t, absPath)
	images, names, err = scanImages(a.rt, a.current, "abs @"+filepath.ToSlash(absPath), "en")
	if err != nil {
		t.Fatalf("scanImages abs: %v", err)
	}
	if len(images) != 1 || len(names) != 1 {
		t.Errorf("abs scanImages = %d images, names=%v", len(images), names)
	}
}
