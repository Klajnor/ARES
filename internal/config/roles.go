package config

import "strings"

// RoleName — роль агента ARES.
type RoleName string

const (
	RoleOrchestratorSmart RoleName = "orchestrator_smart"
	RoleOrchestrator      RoleName = "orchestrator"
	RoleBuild             RoleName = "build"
	RolePlan              RoleName = "plan"
	RoleWorker            RoleName = "worker"
	RoleReviewer          RoleName = "reviewer"
	RoleWorkerVerySmart   RoleName = "worker-very-smart"
	RoleExplore           RoleName = "explore"
)

// RoleNames — все встроенные роли в порядке объявления.
var RoleNames = []RoleName{RoleOrchestratorSmart, RoleOrchestrator, RoleBuild, RolePlan, RoleWorker, RoleReviewer, RoleWorkerVerySmart, RoleExplore}

// IsSubagentRole сообщает, что роль — встроенный субагент (worker/reviewer/worker-very-smart/explore).
func IsSubagentRole(role RoleName) bool {
	switch role {
	case RoleWorker, RoleReviewer, RoleWorkerVerySmart, RoleExplore:
		return true
	}
	return false
}

// RoleEnvPrefix — префикс env-переменных роли: ARES_<PREFIX>_MODEL / _BASE_URL / _API_KEY.
// Для встроенного worker-very-smart исторически используется VERY_SMART.
// Для orchestrator_smart — ORCHESTRATOR_SMART (generic-производная).
func RoleEnvPrefix(role RoleName) string {
	if role == RoleWorkerVerySmart {
		return "VERY_SMART"
	}
	return GenericEnvPrefix(string(role))
}

// GenericEnvPrefix — UPPER-имя роли, где всё кроме A-Z0-9 заменено на "_" (для кастомных ролей).
func GenericEnvPrefix(role string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(role) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
