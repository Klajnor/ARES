// Package integrations — точка подключения интеграций ARES.
// Компилируется в бинарь: новая интеграция — новый .go файл в этом каталоге
// с func init() { integrations.RegisterTool(...) } и/или RegisterPrompt(...).
package integrations

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"ares/internal/tools"
)

var (
	mu      sync.Mutex
	toolSet []tools.Tool
	prompts []string
)

// RegisterTool регистрирует инструмент интеграции. Вызывайте из init() файла интеграции.
// Имя должно быть непустым, Execute — задан; дубликат имени игнорируется (остаётся первый).
func RegisterTool(tool tools.Tool) {
	if strings.TrimSpace(tool.Name) == "" || tool.Execute == nil {
		panic("integrations: инструмент должен иметь непустое имя и Execute")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, existing := range toolSet {
		if existing.Name == tool.Name {
			return
		}
	}
	toolSet = append(toolSet, tool)
}

// RegisterPrompt добавляет текст в системный промпт всех ролей. Пустые строки игнорируются.
func RegisterPrompt(text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	prompts = append(prompts, trimmed)
}

// Tools возвращает копию зарегистрированных интеграционных инструментов.
func Tools() []tools.Tool {
	mu.Lock()
	defer mu.Unlock()
	out := make([]tools.Tool, len(toolSet))
	copy(out, toolSet)
	return out
}

// Prompts возвращает копию зарегистрированных системных промптов интеграций.
func Prompts() []string {
	mu.Lock()
	defer mu.Unlock()
	out := make([]string, len(prompts))
	copy(out, prompts)
	return out
}

// Reset очищает реестр (для тестов).
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	toolSet = nil
	prompts = nil
}

// ListTool возвращает встроенный тул integrations_list.
func ListTool() tools.Tool {
	return tools.Tool{
		Name:        "integrations_list",
		Description: "Показать зарегистрированные интеграции из integrations/ (тулы и системные промпты).",
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, _ tools.ToolContext) (string, error) {
			toolList := Tools()
			promptList := Prompts()
			var b strings.Builder
			if len(toolList) == 0 {
				b.WriteString("Интеграционные тулы не зарегистрированы (в integrations/ только registry.go).")
			} else {
				b.WriteString(fmt.Sprintf("Интеграционные тулы (%d):", len(toolList)))
				for _, tool := range toolList {
					b.WriteString(fmt.Sprintf("\n- %s: %s", tool.Name, tool.Description))
				}
			}
			b.WriteString(fmt.Sprintf("\nСистемных промптов интеграций: %d", len(promptList)))
			return b.String(), nil
		},
	}
}
