package tui

import (
	"os"
	"strings"
	"sync"

	"ares/internal/app"
	"ares/internal/restart"
	"ares/internal/storage"
)

// OpenSessionEnv — переменная окружения с id сессии, которую нужно открыть при
// старте TUI (плавный перезапуск после принятия/доработки пробной сборки).
const OpenSessionEnv = restart.OpenSessionEnv

var (
	restartMu      sync.Mutex
	pendingRestart *restart.Request
)

// RequestRestart запоминает запрос на плавный перезапуск; CLI выполнит его после
// выхода TUI (когда терминал восстановлен).
func RequestRestart(req restart.Request) {
	restartMu.Lock()
	defer restartMu.Unlock()
	pendingRestart = &req
}

// ConsumeRestart возвращает и сбрасывает отложенный запрос на перезапуск.
func ConsumeRestart() *restart.Request {
	restartMu.Lock()
	defer restartMu.Unlock()
	req := pendingRestart
	pendingRestart = nil
	return req
}

// buildRestartRequest собирает запрос на перезапуск: exe (пусто — текущий
// исполняемый файл), те же os.Args[1:], текущий каталог и os.Environ() с
// ARES_OPEN_SESSION=<sessionID> (пустой sessionID убирает переменную).
func buildRestartRequest(exe, sessionID string) restart.Request {
	if strings.TrimSpace(exe) == "" {
		if found, err := os.Executable(); err == nil {
			exe = found
		}
	}
	dir, _ := os.Getwd()
	env := os.Environ()
	if sid := strings.TrimSpace(sessionID); sid != "" {
		env = setEnvValue(env, OpenSessionEnv, sid)
	} else {
		env = unsetEnvValue(env, OpenSessionEnv)
	}
	return restart.Request{
		Executable: exe,
		Args:       append([]string{}, os.Args[1:]...),
		Env:        env,
		Dir:        dir,
	}
}

// BuildRestartRequest — экспортируемая обёртка buildRestartRequest для TUI
// (обработчики принятия/доработки пробной сборки).
func BuildRestartRequest(exe, sessionID string) restart.Request {
	return buildRestartRequest(exe, sessionID)
}

func setEnvValue(env []string, key, value string) []string {
	return append(unsetEnvValue(env, key), key+"="+value)
}

func unsetEnvValue(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// lookupPrimarySession возвращает сессию по id, если она существует и её роль
// primary-способна (nil — нет такой или открывать нельзя).
func lookupPrimarySession(rt *app.Runtime, id string) *storage.Session {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	found, err := rt.Storage.GetSession(id)
	if err != nil || found == nil || !rt.Roles.IsPrimaryRole(found.Role) {
		return nil
	}
	return found
}
