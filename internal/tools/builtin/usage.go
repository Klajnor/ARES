package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ares/internal/storage"
	"ares/internal/tools"
)

// UsageStatsTool возвращает read-only тул usage_stats: агрегат usage по текущей сессии и всем дочерним.
func UsageStatsTool() tools.Tool {
	return tools.Tool{
		Name:        "usage_stats",
		Description: `Сводка вызовов LLM по текущей сессии и всем дочерним (рекурсивно): calls, prompt/completion/reasoning/total токены, кэш (cache_creation_tokens/cache_read_tokens), цена cost_usd (если провайдер вернул), duration_ms — по ролям, моделям, провайдерам и reasoning_effort; отдельно время вызовов инструментов (tool_calls/tool_duration_ms/tools). Общий итог и время начала/конца. Возвращает компактный JSON.`,
		Parameters:  []byte(`{"type":"object","properties":{}}`),
		Execute: func(_ context.Context, _ map[string]any, tctx tools.ToolContext) (string, error) {
			if strings.TrimSpace(tctx.SessionID) == "" {
				return "", errors.New("usage_stats: не задана текущая сессия")
			}
			store := storage.New(tctx.DataDir)
			if strings.TrimSpace(tctx.SessionsDir) != "" {
				store = storage.NewWithSessionsDir(tctx.DataDir, tctx.SessionsDir)
			}
			stats, err := store.UsageStats(tctx.SessionID)
			if err != nil {
				return "", err
			}
			if stats == nil {
				return "", fmt.Errorf("сессия %q не найдена", tctx.SessionID)
			}
			data, err := json.Marshal(stats)
			if err != nil {
				return "", err
			}
			return string(data), nil
		},
	}
}
