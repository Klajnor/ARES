// Package agent — низкоуровневый цикл агента и оркестрация с делегированием.
// Конфигурация ролей (тулы, промпты, модели, делегирование) живёт в internal/roles.
package agent

import "ares/internal/config"

// RoleName — имя роли агента (псевдоним config.RoleName; роли могут быть кастомными из roles.json).
type RoleName = config.RoleName

// Встроенные имена ролей (дефолтная конфигурация; могут быть переопределены в roles.json).
const (
	RoleOrchestrator    = config.RoleOrchestrator
	RoleWorker          = config.RoleWorker
	RoleReviewer        = config.RoleReviewer
	RoleWorkerVerySmart = config.RoleWorkerVerySmart
)
