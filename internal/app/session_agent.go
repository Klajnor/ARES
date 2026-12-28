package app

import (
	"errors"

	"ares/internal/i18n"
	"ares/internal/storage"
)

// SwitchSessionAgent переключает агента сессии (Session.Role) единым путём для TUI/тестов.
// При смене роли пишет в активную ветку reset-маркер model_change (reset: true), чтобы
// прежние session-level model_change/thinking_level_change не перекрывали модель нового
// агента; история сообщений сохраняется, reset-маркер становится листом сессии.
func (r *Runtime) SwitchSessionAgent(sessionID, agentName string) (*storage.Session, error) {
	if r == nil || r.Storage == nil {
		return nil, errors.New("app: нет хранилища")
	}
	snap := r.SnapshotSettings()
	lang := i18n.Normalize(snap.Config.Lang)
	if lang == "" {
		lang = i18n.Lang()
	}
	sess, err := r.Storage.GetSession(sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, errors.New(i18n.T(lang, "cli.error.sessionNotFound", sessionID))
	}
	if snap.Roles == nil || !snap.Roles.IsPrimaryRole(agentName) {
		return nil, errors.New(i18n.T(lang, "cli.error.sessionRole", sessionID, agentName, snap.Primary))
	}
	if sess.Role == agentName {
		return sess, nil
	}
	if err := r.Storage.SwitchSessionRole(sessionID, agentName); err != nil {
		return nil, err
	}
	if updated, err := r.Storage.GetSession(sessionID); err == nil && updated != nil {
		return updated, nil
	}
	return sess, nil
}
