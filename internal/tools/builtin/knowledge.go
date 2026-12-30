package builtin

import (
	"context"
	"fmt"
	"strings"

	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/security"
	"ares/internal/tools"
)

func formatNote(note knowledge.Note) string {
	tags := "—"
	if len(note.Tags) > 0 {
		tags = strings.Join(note.Tags, ", ")
	}
	return strings.Join([]string{
		fmt.Sprintf("# %s (id: %s)", note.Title, note.ID),
		"tags: " + tags,
		"created: " + note.Created,
		"updated: " + note.Updated,
		"",
		note.Content,
	}, "\n")
}

// KnowledgeTools возвращает knowledge_write/knowledge_read/knowledge_search/knowledge_list.
func KnowledgeTools() []tools.Tool {
	return []tools.Tool{
		{
			Name:          "knowledge_write",
			Description:   `Создать или обновить долговременную заметку в общем хранилище знаний (переносится между машинами). Без id id генерируется из title. Размер заметки ограничен 1 MiB (файл больше лимита отклоняется с ошибкой).`,
			ExecutionMode: "sequential",
			Parameters:    []byte(`{"type":"object","properties":{"id":{"type":"string","description":"Идентификатор заметки (a-z, 0-9, -, _). Если существует — обновляется."},"title":{"type":"string","description":"Заголовок заметки"},"content":{"type":"string","description":"Текст заметки (markdown)"},"tags":{"type":"array","items":{"type":"string"},"description":"Теги"}},"required":["title","content"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				title, _ := tools.StringArg(args, "title")
				content, _ := tools.StringArg(args, "content")
				id, _ := tools.StringArg(args, "id")
				note, err := knowledge.New(tctx.KnowledgeDir).Write(knowledge.WriteInput{
					ID:      id,
					Title:   title,
					Content: content,
					Tags:    tools.StringSliceArg(args, "tags"),
				})
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Заметка сохранена: %s (%s)", note.ID, note.Title), nil
			},
		},
		{
			Name:        "knowledge_read",
			Description: `Прочитать заметку из хранилища знаний по id.`,
			Parameters:  []byte(`{"type":"object","properties":{"id":{"type":"string","description":"Идентификатор заметки"}},"required":["id"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				id, _ := tools.StringArg(args, "id")
				note, err := knowledge.New(tctx.KnowledgeDir).Read(id)
				if err != nil {
					return "", err
				}
				if note == nil {
					return "", fmt.Errorf("заметка %q не найдена", id)
				}
				return formatNote(*note), nil
			},
		},
		{
			Name:        "knowledge_search",
			Description: `Регистронезависимый поиск по хранилищу знаний (заголовок, теги, текст).`,
			Parameters:  []byte(`{"type":"object","properties":{"query":{"type":"string","description":"Слова для поиска"},"limit":{"type":"integer","description":"Максимум результатов (по умолчанию 10)"}},"required":["query"]}`),
			Execute: func(_ context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				query, _ := tools.StringArg(args, "query")
				limit := 10
				if v, ok := tools.IntArg(args, "limit"); ok {
					limit = v
				}
				found, err := knowledge.New(tctx.KnowledgeDir).Search(query, limit)
				if err != nil {
					return "", err
				}
				if len(found) == 0 {
					return "Ничего не найдено", nil
				}
				parts := make([]string, 0, len(found))
				for _, note := range found {
					tags := strings.Join(note.Tags, ", ")
					parts = append(parts, fmt.Sprintf("- %s: %s [%s]\n%s", note.ID, note.Title, tags, fsutil.CutRunes(note.Content, 300)))
				}
				return strings.Join(parts, "\n\n"), nil
			},
		},
		{
			Name:        "knowledge_list",
			Description: `Список всех заметок хранилища знаний.`,
			Parameters:  []byte(`{"type":"object","properties":{}}`),
			Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
				notes, err := knowledge.New(tctx.KnowledgeDir).List()
				if err != nil {
					return "", err
				}
				if len(notes) == 0 {
					return "Хранилище знаний пусто", nil
				}
				lines := make([]string, 0, len(notes))
				for _, note := range notes {
					lines = append(lines, fmt.Sprintf("- %s: %s [%s] (обновлено %s)", note.ID, note.Title, strings.Join(note.Tags, ", "), note.Updated))
				}
				return strings.Join(lines, "\n"), nil
			},
		},
		{
			Name:          "knowledge_sync",
			Description:   `Синхронизация хранилища знаний (vault = каталог знаний ARES) с удалённым git-репозиторием (обычно приватный GitHub по HTTPS-токену). Действия: status — состояние без сети; pull — получить изменения (fetch + rebase, локальные правки прячутся в stash); push — закоммитить локальные изменения и отправить; sync — commit + pull --rebase + push. Требуется remote: ARES_KNOWLEDGE_SYNC_REMOTE (owner/repo или git URL) либо git remote origin. Read-only ролям доступен только status.`,
			ExecutionMode: "sequential",
			Parameters:    []byte(`{"type":"object","properties":{"action":{"type":"string","enum":["status","pull","push","sync"],"description":"Действие: status (офлайн-состояние), pull (fetch + rebase), push (commit + push), sync (commit + pull --rebase + push)"}},"required":["action"]}`),
			Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
				action, _ := tools.StringArg(args, "action")
				action = strings.ToLower(strings.TrimSpace(action))
				switch action {
				case "status", "pull", "push", "sync":
				case "":
					return "", fmt.Errorf("knowledge_sync: action is required (available: status, pull, push, sync)")
				default:
					return "", fmt.Errorf("knowledge_sync: unknown action %q (available: status, pull, push, sync)", action)
				}
				if action != "status" && isReadOnlyRole(tctx.Role) {
					return "", fmt.Errorf("knowledge_sync: role %q is read-only; %s is not allowed", tctx.Role, action)
				}
				syncer := knowledge.NewSyncer(tctx.KnowledgeDir, knowledge.SyncOptionsFromEnv())
				if action == "status" {
					st, err := syncer.Status(ctx)
					if err != nil {
						return "", fmt.Errorf("%s", security.MaskURLSecrets(err.Error()))
					}
					return knowledge.FormatSyncState(st, i18n.Lang()), nil
				}
				var (
					res knowledge.SyncResult
					err error
				)
				switch action {
				case "pull":
					res, err = syncer.Pull(ctx)
				case "push":
					res, err = syncer.Push(ctx)
				case "sync":
					res, err = syncer.Sync(ctx)
				}
				if err != nil {
					return "", fmt.Errorf("%s", security.MaskURLSecrets(err.Error()))
				}
				return knowledge.FormatSyncResult(action, res, i18n.Lang()), nil
			},
		},
	}
}
