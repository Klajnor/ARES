package tools

import "context"

// PermissionDecision — решение пользователя по запросу разрешения вызова инструмента.
type PermissionDecision string

const (
	PermissionOnce    PermissionDecision = "once"    // разрешить один раз
	PermissionSession PermissionDecision = "session" // разрешить этот вызов/команду на текущую сессию
	PermissionDeny    PermissionDecision = "deny"    // запретить
)

// PermissionRequest — сводка вызова инструмента для интерактивного подтверждения
// (Summary уже без секретов и с ограничением длины).
type PermissionRequest struct {
	Tool    string
	Role    string
	Summary string
}

// AskPermissionFunc — колбэк интерактивного подтверждения инструмента (политика ask);
// nil означает неинтерактивный запуск/субагента (ask → deny).
type AskPermissionFunc func(ctx context.Context, req PermissionRequest) (PermissionDecision, error)
