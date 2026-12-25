package agent

import (
	"context"

	"ares/internal/fsutil"
	"ares/internal/llm"
)

// sessionHeaderID — стабильный x-opencode-session разговора: "ses_<id сессии>";
// для эфемерной сессии (id "") — случайный "ses_<hex>" (генерируется один раз на запуск).
func sessionHeaderID(sessionID string) string {
	if sessionID == "" {
		return "ses_" + fsutil.RandomHex(16)
	}
	return "ses_" + sessionID
}

// withLLMSession привязывает к ctx заголовок сессии для LLM-запроса.
func withLLMSession(ctx context.Context, sessionID string) context.Context {
	return llm.WithSessionID(ctx, sessionHeaderID(sessionID))
}
