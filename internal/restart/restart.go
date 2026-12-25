// Package restart реализует плавный перезапуск ARES: новый процесс запускается
// с тем же окружением/каталогом/аргументами (Windows — дочерний процесс в той же
// консоли, Unix — in-place замена через syscall.Exec).
package restart

// OpenSessionEnv — переменная окружения с id сессии, которую TUI открывает при
// старте (плавный перезапуск после принятия/доработки пробной сборки).
const OpenSessionEnv = "ARES_OPEN_SESSION"

// Request — параметры перезапуска: исполняемый файл, аргументы (без имени
// программы), окружение и рабочий каталог.
type Request struct {
	Executable string
	Args       []string
	Env        []string
	Dir        string
}
