package storage

import (
	"encoding/base64"
	"path/filepath"
	"reflect"
	"testing"

	"ares/internal/llm"
)

const storageTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestMessagesWithImagesRoundTrip(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	session, err := store.CreateSession("img", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	imgMsg := llm.Message{
		Role:    "user",
		Content: "что на картинке?",
		Images:  []llm.Image{{MediaType: "image/png", Data: storageTestPNG}},
	}
	assistant := llm.Message{Role: "assistant", Content: "кот"}
	for _, m := range []llm.Message{imgMsg, assistant} {
		if err := store.AddMessage(session.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.GetMessages(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Role != "user" || got[0].Content != imgMsg.Content || !reflect.DeepEqual(got[0].Images, imgMsg.Images) || got[0].CreatedAt == "" {
		t.Fatalf("messages = %#v", got)
	}
	if got[1].Role != "assistant" || got[1].Content != assistant.Content || len(got[1].Images) != 0 {
		t.Fatalf("assistant = %#v", got[1])
	}
	entries, err := store.GetEntries(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || !reflect.DeepEqual(entries[0].Message.Images, imgMsg.Images) {
		t.Fatalf("entries = %+v", entries)
	}

	// compaction сохраняет сообщение с картинкой в проекции активной ветки
	if _, err := store.AddCompaction(session.ID, "сводка", entries[0].ID, 100); err != nil {
		t.Fatal(err)
	}
	projected, err := store.GetMessages(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected) != 3 || projected[1].Role != "user" || !reflect.DeepEqual(projected[1].Images, imgMsg.Images) {
		t.Fatalf("projected = %#v", projected)
	}
	if projected[2].Role != "assistant" || projected[2].Content != assistant.Content || len(projected[2].Images) != 0 {
		t.Fatalf("assistant after compaction = %#v", projected[2])
	}
}

// largePNGBase64 возвращает base64 изображения максимального размера
// (валидная PNG-сигнатура + нулевая добивка до llm.MaxImageBytes).
func largePNGBase64(t *testing.T) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(storageTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	padded := make([]byte, llm.MaxImageBytes)
	copy(padded, raw)
	return base64.StdEncoding.EncodeToString(padded)
}

// TestMessagesWithFourLargeImagesRoundTrip: строка JSONL с 4 изображениями по
// 5 MiB (base64 ~28 МБ) читается/пишется без превышения maxLineSize; картинки
// сохраняются в GetMessages, entries, проекции compaction и импорте JSONL.
func TestMessagesWithFourLargeImagesRoundTrip(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	session, err := store.CreateSession("bigimg", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	data := largePNGBase64(t)
	imgs := []llm.Image{
		{MediaType: "image/png", Data: data},
		{MediaType: "image/png", Data: data},
		{MediaType: "image/png", Data: data},
		{MediaType: "image/png", Data: data},
	}
	if err := llm.ValidateImages(imgs); err != nil {
		t.Fatalf("fixture images invalid: %v", err)
	}
	bigMsg := llm.Message{Role: "user", Content: "4 больших изображения", Images: imgs}
	assistant := llm.Message{Role: "assistant", Content: "ok"}
	for _, m := range []llm.Message{bigMsg, assistant} {
		if err := store.AddMessage(session.ID, m); err != nil {
			t.Fatalf("AddMessage: %v", err)
		}
	}
	got, err := store.GetMessages(session.ID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(got) != 2 || len(got[0].Images) != 4 {
		t.Fatalf("messages = %d, images[0] = %d", len(got), len(got[0].Images))
	}
	for i, im := range got[0].Images {
		if im.MediaType != "image/png" || im.Data != data {
			t.Fatalf("image %d mismatch (media=%q len=%d)", i, im.MediaType, len(im.Data))
		}
	}

	entries, err := store.GetEntries(session.ID)
	if err != nil {
		t.Fatalf("GetEntries: %v", err)
	}
	if len(entries) != 2 || len(entries[0].Message.Images) != 4 || entries[0].Message.Images[0].Data != data {
		t.Fatalf("entries len=%d, images=%d", len(entries), len(entries[0].Message.Images))
	}

	// Проекция compaction (projectBranch) сохраняет изображения.
	if _, err := store.AddCompaction(session.ID, "сводка", entries[0].ID, 100); err != nil {
		t.Fatalf("AddCompaction: %v", err)
	}
	projected, err := store.GetMessages(session.ID)
	if err != nil {
		t.Fatalf("GetMessages after compaction: %v", err)
	}
	found := false
	for _, m := range projected {
		if len(m.Images) == 4 {
			found = true
			if m.Images[0].Data != data || m.Images[3].Data != data {
				t.Fatalf("projected image data mismatch")
			}
		}
	}
	if !found {
		t.Fatalf("compaction projection lost images (%d messages)", len(projected))
	}

	// Импорт JSONL с большой строкой.
	lines := []string{exportHeaderLine(t, exportHeader{Type: "session", Title: "bigimg", Role: "worker"})}
	lines = append(lines, messageLine(t, bigMsg), messageLine(t, assistant))
	imported, err := store.ImportSessionFromJSONL(writeImportFile(t, lines...))
	if err != nil {
		t.Fatalf("ImportSessionFromJSONL: %v", err)
	}
	importedMsgs, err := store.GetMessages(imported.ID)
	if err != nil {
		t.Fatalf("imported GetMessages: %v", err)
	}
	if len(importedMsgs) != 2 || len(importedMsgs[0].Images) != 4 || importedMsgs[0].Images[0].Data != data || importedMsgs[0].Content != bigMsg.Content {
		t.Fatalf("imported messages = %d, images=%d", len(importedMsgs), len(importedMsgs[0].Images))
	}
}

func TestImportExportPreservesImages(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "data"))
	msgs := []llm.Message{
		{Role: "user", Content: "img", Images: []llm.Image{{MediaType: "image/png", Data: storageTestPNG}}},
		{Role: "assistant", Content: "ok"},
	}
	lines := []string{exportHeaderLine(t, exportHeader{Type: "session", Title: "img", Role: "worker"})}
	for _, m := range msgs {
		lines = append(lines, messageLine(t, m))
	}
	s, err := store.ImportSessionFromJSONL(writeImportFile(t, lines...))
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(msgs) || !reflect.DeepEqual(got[0].Images, msgs[0].Images) || got[0].Content != msgs[0].Content || got[1].Content != msgs[1].Content {
		t.Fatalf("imported messages = %#v", got)
	}
}
