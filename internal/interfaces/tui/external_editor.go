package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"ares/internal/security"
)

const (
	// externalEditorTempPattern — шаблон временного файла с редактируемым сообщением.
	externalEditorTempPattern = "ares-msg-*.md"
)

// errNoExternalEditor — не задан ни $VISUAL, ни $EDITOR.
var errNoExternalEditor = errors.New("no external editor configured")

// editorCommandFromEnv выбирает внешний редактор: $VISUAL, иначе $EDITOR.
// Значение разбивается по пробелам (strings.Fields), без разбора кавычек —
// пути с пробелами не поддерживаются.
func editorCommandFromEnv(lookup func(string) string) (string, []string, error) {
	if lookup == nil {
		lookup = os.Getenv
	}
	value := ""
	for _, key := range []string{"VISUAL", "EDITOR"} {
		if v := strings.TrimSpace(lookup(key)); v != "" {
			value = v
			break
		}
	}
	if value == "" {
		return "", nil, errNoExternalEditor
	}
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return "", nil, errNoExternalEditor
	}
	return fields[0], fields[1:], nil
}

// runExternalEditor открывает внешний редактор на временном файле с текстом
// initial и возвращает изменённое содержимое. Терминал не трогает (это делает
// обёртка в fsApp); ошибка содержит имя редактора и текст ошибки, но не текст
// сообщения.
func runExternalEditor(initial string, lookup func(string) string) (string, error) {
	name, args, err := editorCommandFromEnv(lookup)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", externalEditorTempPattern)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.WriteString(initial); err != nil {
		tmp.Close()
		return "", fmt.Errorf("%s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	cmd := exec.Command(name, append(args, path)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return string(data), nil
}

// envLookup ищет переменную в env без учёта регистра (как в Windows) и
// падает обратно на os.Getenv, если в карте значения нет.
func envLookup(env map[string]string) func(string) string {
	if env == nil {
		return os.Getenv
	}
	return func(k string) string {
		if v := env[k]; v != "" {
			return v
		}
		for ek, ev := range env {
			if ev != "" && strings.EqualFold(ek, k) {
				return ev
			}
		}
		return os.Getenv(k)
	}
}

// externalEditorFor возвращает инъектированный хук редактора или стандартный:
// выйти из полноэкранного терминала, запустить редактор и вернуться с полной
// перерисовкой. Цикл runFullscreen однопоточный (клавиши, события и draw идут
// в одной горутине), декодер читает терминал по требованию, а следующая
// клавиша запрашивается (requestKey) только после возврата из обработчика
// текущей. Поэтому на время работы редактора на входе терминала нет висящего
// Read и редактор получает stdin целиком; после возврата requestKey возобновляет
// декодирование. Read, оставшийся от таймаута Esc-подглядывания, относится к
// следующей клавише и завершится до её выдачи.
func (a *fsApp) externalEditorFor() func(string) (string, error) {
	if a.externalEditor != nil {
		return a.externalEditor
	}
	return func(initial string) (string, error) {
		var env map[string]string
		if a.rt != nil {
			env = a.rt.Env
		}
		lookup := envLookup(env)
		// Без редактора не выходим из alt-screen (не мигаем терминалом).
		if _, _, err := editorCommandFromEnv(lookup); err != nil {
			return "", err
		}
		a.term.Leave()
		text, err := runExternalEditor(initial, lookup)
		if enterErr := a.term.Enter(); enterErr != nil && err == nil {
			err = enterErr
		}
		// Leave сбросил заголовок/прогресс терминала — следующий draw отправит их заново.
		a.titleShown, a.progressShown = "", false
		a.scr.Invalidate()
		return text, err
	}
}

// openExternalEditor открывает текущий текст редактора во внешнем редакторе
// ($VISUAL/$EDITOR) и заменяет текст результатом. Во время хода агента не
// запускается (как и !команды); диалоги перехватывают Ctrl+G раньше.
func (a *fsApp) openExternalEditor() {
	if a.running {
		a.status = a.tr("tui.fs.busy")
		return
	}
	text, err := a.externalEditorFor()(a.ed.Text())
	if err != nil {
		if errors.Is(err, errNoExternalEditor) {
			a.addBlock(block{kind: blockError, text: a.tr("tui.editor.notConfigured")})
		} else {
			a.addBlock(block{kind: blockError, text: a.tr("tui.editor.failed", security.MaskURLs(security.Redact(err.Error())))})
		}
		return
	}
	a.ed.SetText(sanitizeInput(text))
	a.updateSuggest()
	a.scr.Invalidate()
	a.status = a.tr("tui.editor.done")
}
