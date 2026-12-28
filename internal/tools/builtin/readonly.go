package builtin

// isReadOnlyRole — роли только для чтения (reviewer, plan, explore): изменяющие действия тулов им запрещены.
func isReadOnlyRole(role string) bool {
	return role == "reviewer" || role == "plan" || role == "explore"
}
