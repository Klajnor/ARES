package builtin

// isReadOnlyRole — роли только для чтения (reviewer, plan): изменяющие действия тулов им запрещены.
func isReadOnlyRole(role string) bool {
	return role == "reviewer" || role == "plan"
}
