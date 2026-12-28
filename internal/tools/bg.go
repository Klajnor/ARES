package tools

import "context"

// BgShellRunner управляет фоновыми shell-процессами общего Runtime
// (реализуется *selfupdate.BgManager — структурно, без импорта selfupdate в tools).
type BgShellRunner interface {
	// Start запускает name с args в cwd в фоне (без ожидания завершения) и возвращает id процесса.
	// ctx — контекст хода: проверяется на входе; сам процесс от него не зависит и переживает отмену хода.
	Start(ctx context.Context, name string, args []string, cwd string) (string, error)
	// Output возвращает строку статуса (status: running / status: exited (exit code: N)) и хвост
	// лога процесса по id (секреты замаскированы). Чтение лога работающего или завершённого
	// процесса — успешный вызов (err == nil, статус в тексте).
	Output(id string) (string, error)
	// Stop останавливает процесс и его дерево/группу по id (идемпотентно для уже завершённого)
	// и возвращает его итоговый статус.
	Stop(id string) (string, error)
}
