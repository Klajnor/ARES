# Интеграции ARES

Каталог `integrations/` — место для подключаемых модулей (трекеры задач, почта, хранилища кода и т.п.).
Пакет `integrations` компилируется в бинарь ARES (`cmd/ares/main.go` импортирует его), поэтому
новая интеграция — это просто новый `.go` файл в этом каталоге. Никакой регистрации в ядре не нужно.

## Контракт

Файл интеграции — часть пакета `integrations` (не `main`!). В `init()` вызовите хелперы:

- `RegisterTool(tool tools.Tool)` — зарегистрировать инструмент агента;
- `RegisterPrompt(text string)` — добавить текст в системный промпт всех ролей.

Инструмент — значение `tools.Tool`:

```go
tools.Tool{
	Name:        "redmine_issues", // уникальное имя, например "redmine_issues"
	Description: "Что делает и когда вызывать", // видит LLM
	Parameters:  []byte(`{"type":"object","properties":{...},"required":[...]}`), // JSON Schema аргументов
	Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
		return "результат", nil // строка уходит в LLM как tool-результат
	},
}
```

- `args` — аргументы, разобранные из JSON (числа приходят как `float64`; есть хелперы
  `tools.StringArg`, `tools.IntArg`, `tools.StringSliceArg`).
- `tctx` — `{RootDir, DataDir, KnowledgeDir}`.
- Возвращённая ошибка не роняет цикл: агент получит `Error: <текст>`. `panic` в `Execute` тоже
  перехватывается и превращается в ошибку.
- Ошибка/`panic` в `init()` (например, пустое имя тула или дубликат в `RegisterTool`) уронит запуск —
  проверяйте сборку через `self_checks` (`go build ./...`, `go vet ./...`, `go test ./...`).
- Имя `delegate` зарезервировано. Дубликаты имён с встроенными тулами игнорируются.
- Интеграционные тулы доступны **всем** ролям (orchestrator, worker, reviewer, worker-very-smart).

Ограничения: только стандартная библиотека Go, без внешних зависимостей и cgo. Сетевые запросы —
`net/http`; ключи интеграций читайте из окружения (не коммитьте секреты; `security.Redact` маскирует
`*_API_KEY` в результатах тулов).

## Минимальный пример

Файл `integrations/example.go` (не подключайте без нужды — это лишь образец):

```go
package integrations

import (
	"context"
	"fmt"

	"ares/internal/tools"
)

func init() {
	RegisterPrompt("Интеграция example: тул example_ping возвращает pong.")

	RegisterTool(tools.Tool{
		Name:        "example_ping",
		Description: "Проверка связи с примером интеграции.",
		Parameters:  []byte(`{"type":"object","properties":{"text":{"type":"string","description":"Что вернуть"}},"required":[]}`),
		Execute: func(_ context.Context, args map[string]any, _ tools.ToolContext) (string, error) {
			text, _ := tools.StringArg(args, "text")
			if text == "" {
				text = "ok"
			}
			return fmt.Sprintf("pong: %s", text), nil
		},
	})
}
```

После добавления файла запустите `self_checks` (сборка + vet + тесты), затем `self_commit`.
Тул `integrations_list` показывает зарегистрированные интеграционные тулы и число промптов.
