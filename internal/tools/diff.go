package tools

// FileDiffReport — краткий отчёт об изменении файла инструментом (edit/self_write/
// workspace_write) для UI-события file_diff. Не попадает в сообщения модели.
type FileDiffReport struct {
	Tool string
	Path string // безопасный относительный путь (slash)
	Diff string // построчный diff (-/+/@ @ ... @@), уже ограниченный лимитами
}
