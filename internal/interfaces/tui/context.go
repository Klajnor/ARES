package tui

import (
	"strconv"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
)

// Строка статистики занятого контекста активной сессии (под редактором):
// последняя usage-запись сессии из персистентного usage-файла (переживает
// перезапуск TUI), окно контекста — из Runtime.ContextWindowFor (без сети):
// кэш окна модели провайдера → явный ARES_CONTEXT_WINDOW → справочник моделей
// (встроенные пресеты + models.json) → Config.ContextWindow.

// statusContextVisible сообщает, показывать ли строку контекста при высоте h.
// На низком терминале (h < 7) строка не помещается вместе с рамками и футером.
func (a *fsApp) statusContextVisible(h int) bool {
	return a.rt != nil && a.rt.SnapshotSettings().Config.StatusContext && h >= 7
}

// refreshContextStats перечитывает последнюю usage-запись активной сессии и
// пересчитывает окно контекста модели. Вызывается только по событиям/сменам
// (не на кадр): обращается к Storage и кэшу окна модели.
// Окно берётся из Runtime.ContextWindowFor — он сам учитывает
// ARES_MODEL_CONTEXT_DETECT (при выключенном детекте провайдерский кэш не
// читается, но справочник моделей продолжает работать): провайдерский кэш →
// явный ARES_CONTEXT_WINDOW → справочник моделей → Config.ContextWindow.
// Контекст = PromptTokens последней записи (кэш уже внутри prompt tokens).
func (a *fsApp) refreshContextStats() {
	sid := a.sessionID()
	a.ctxSID = sid
	a.ctxUsed, a.ctxCache = 0, 0
	a.ctxWindow = 0
	// Заодно инвалидируется кэш идентификатора провайдера для шапки: models.json
	// мог измениться, пока TUI работал.
	a.provRefKey = ""
	if a.rt != nil && a.current != nil {
		if w, ok := a.rt.ContextWindowFor(currentSessionRole(a.rt, a.current), a.current.ID); ok && w > 0 {
			a.ctxWindow = w
		}
	}
	if sid == "" || a.rt == nil || a.rt.Storage == nil {
		return
	}
	records, err := a.rt.Storage.GetUsage(sid)
	if err != nil || len(records) == 0 {
		return
	}
	// Записи Kind="tool" (вызовы инструментов) не несут токенов — ищем последний LLM-вызов.
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Kind != "" {
			continue
		}
		a.ctxUsed = records[i].PromptTokens
		a.ctxCache = records[i].CacheReadInputTokens
		return
	}
}

// contextWindow — окно контекста активной сессии только из кэша (O(1), без Storage):
// a.ctxWindow (окно из ContextWindowFor, посчитанное в refreshContextStats),
// иначе Config.ContextWindow, иначе Config/default.
// Сброс кэша — refreshContextStats при смене модели/агента/настроек.
func (a *fsApp) contextWindow() int {
	if a.rt == nil {
		return config.DefaultContextWindow
	}
	if a.ctxWindow > 0 {
		return a.ctxWindow
	}
	if w := a.rt.SnapshotSettings().Config.ContextWindow; w > 0 {
		return w
	}
	return config.DefaultContextWindow
}

// contextStats возвращает (занято, кэш, окно) для активной сессии; при смене
// сессии перечитывает usage-файл, на остальных кадрах берёт кэш.
func (a *fsApp) contextStats() (used, cache, window int) {
	if a.rt == nil {
		return 0, 0, config.DefaultContextWindow
	}
	if a.ctxSID != a.sessionID() {
		a.refreshContextStats()
	}
	return a.ctxUsed, a.ctxCache, a.contextWindow()
}

// contextLine — строка статистики контекста для футера (тусклый стиль как
// подсказка клавиш); пустая строка, если показ отключён настройкой.
func (a *fsApp) contextLine(w int) string {
	if a.rt == nil || !a.rt.SnapshotSettings().Config.StatusContext {
		return ""
	}
	used, cache, window := a.contextStats()
	return a.th.Style(Truncate(formatContextLine(a.lang, used, window, cache), w), RoleFooterHint)
}

// formatContextLine собирает строку вида
// «Context: 71 912 / 128 000 (56%) · cache 71 552 · free 56 088».
// Процент может быть >100 (показывается как есть), free не меньше 0.
func formatContextLine(lang string, used, window, cache int) string {
	if window <= 0 {
		window = config.DefaultContextWindow
	}
	pct := used * 100 / window
	line := i18n.T(lang, "tui.fs.contextLine", formatTokenCount(used), formatTokenCount(window), pct)
	if cache > 0 {
		line += " · " + i18n.T(lang, "tui.fs.contextCache", formatTokenCount(cache))
	}
	free := window - used
	if free < 0 {
		free = 0
	}
	return line + " · " + i18n.T(lang, "tui.fs.contextFree", formatTokenCount(free))
}

// formatTokenCount — целое с разделителями разрядов пробелом: 71912 → "71 912".
func formatTokenCount(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
