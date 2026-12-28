// Package agent — низкоуровневый цикл агента и оркестрация с делегированием.
// Конфигурация агентов/ролей (тулы, промпты, модели, делегирование) живёт в internal/roles.
package agent

import "ares/internal/config"

// RoleName — имя роли агента (псевдоним config.RoleName; роли могут быть кастомными из agents.json/roles.json).
type RoleName = config.RoleName

// Встроенные имена ролей/агентов (дефолтная конфигурация; могут быть переопределены в agents.json/roles.json).
const (
	RoleOrchestratorSmart = config.RoleOrchestratorSmart
	RoleOrchestrator      = config.RoleOrchestrator
	RoleBuild             = config.RoleBuild
	RolePlan              = config.RolePlan
	RoleWorker            = config.RoleWorker
	RoleReviewer          = config.RoleReviewer
	RoleWorkerVerySmart   = config.RoleWorkerVerySmart
	RoleExplore           = config.RoleExplore
)
