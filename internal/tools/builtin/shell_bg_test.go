package builtin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"ares/internal/selfupdate"
	"ares/internal/tools"
)

func bgCmd(windowsCmd, unixCmd string) string {
	if runtime.GOOS == "windows" {
		return windowsCmd
	}
	return unixCmd
}

func bgLongCmd() string {
	return bgCmd("Start-Sleep -Seconds 30", "sleep 30")
}

func bgQuickCmd(text string) string {
	return bgCmd("Write-Output '"+text+"'", "echo "+text)
}

var bgIDRe = regexp.MustCompile(`id: ([0-9a-f]+)`)

func newBgTestToolCtx(t *testing.T) (tools.ToolContext, *selfupdate.BgManager) {
	t.Helper()
	root := t.TempDir()
	bgMgr := selfupdate.NewBgManager(16)
	// Регистрируем ПОСЛЕ t.TempDir(): LIFO → CloseAll выполнится ДО удаления temp-папки.
	t.Cleanup(bgMgr.CloseAll)
	tctx := defaultCtx(root)
	tctx.WorkspaceDir = root
	tctx.WorkspaceDirs = []string{root}
	tctx.BgShells = bgMgr
	return tctx, bgMgr
}

func startBgProcess(t *testing.T, tctx tools.ToolContext, command string) string {
	t.Helper()
	shell := ShellTool()
	start := time.Now()
	out, err := shell.Execute(context.Background(), map[string]any{"command": command, "background": true}, tctx)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("shell_exec background: %v", err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("фоновый старт заблокировал выполнение на %s (want < 3s)", elapsed)
	}
	m := bgIDRe.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("в ответе нет id процесса: %q", out)
	}
	return m[1]
}

func waitBgOutput(t *testing.T, tctx tools.ToolContext, id string, timeout time.Duration, pred func(string) bool) string {
	t.Helper()
	proc := ShellProcessTool()
	deadline := time.Now().Add(timeout)
	var last string
	for {
		out, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "output"}, tctx)
		if err != nil {
			t.Fatalf("shell_process output(%s): %v", id, err)
		}
		last = out
		if pred(out) {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("не дождались нужного статуса/вывода за %s; последний вывод: %q", timeout, last)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestShellToolSchemasValid(t *testing.T) {
	for _, tl := range []tools.Tool{ShellTool(), ShellProcessTool()} {
		if !json.Valid(tl.Parameters) {
			t.Errorf("%s: Parameters — невалидный JSON", tl.Name)
		}
		var schema map[string]any
		if err := json.Unmarshal(tl.Parameters, &schema); err != nil {
			t.Fatalf("%s: %v", tl.Name, err)
		}
		props, _ := schema["properties"].(map[string]any)
		if tl.Name == "shell_exec" {
			if _, ok := props["background"]; !ok {
				t.Errorf("shell_exec: в схеме нет background")
			}
			if req, _ := schema["required"].([]any); len(req) != 1 || req[0] != "command" {
				t.Errorf("shell_exec: required = %v, want [command]", schema["required"])
			}
		} else {
			if _, ok := props["id"]; !ok {
				t.Errorf("shell_process: в схеме нет id")
			}
			if req, _ := schema["required"].([]any); len(req) != 1 || req[0] != "id" {
				t.Errorf("shell_process: required = %v, want [id]", schema["required"])
			}
		}
	}
	if ShellProcessTool().Name != "shell_process" {
		t.Errorf("имя тула = %q", ShellProcessTool().Name)
	}
	if ShellProcessTool().ExecutionMode != "" {
		t.Errorf("shell_process ExecutionMode = %q, want пусто (parallel)", ShellProcessTool().ExecutionMode)
	}
}

// TestShellBackgroundStartStopLifecycle: неблокирующий старт 30-секундной команды,
// статус running сразу после Start (без ожидания вывода PowerShell) и быстрая
// остановка дерева/группы процессов.
func TestShellBackgroundStartStopLifecycle(t *testing.T) {
	tctx, _ := newBgTestToolCtx(t)
	proc := ShellProcessTool()

	id := startBgProcess(t, tctx, bgLongCmd())
	// Процесс жив сразу после возврата shell_exec(background:true): 30-секундный сон
	// ещё идёт, exited выставляется только после реального завершения процесса.
	out, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "output"}, tctx)
	if err != nil {
		t.Fatalf("shell_process output: %v", err)
	}
	if !strings.HasPrefix(out, "status: running") {
		t.Fatalf("сразу после старта ожидался status: running, получено %q", out)
	}

	// Stop убивает дерево/группу и укладывается в < 8 с (команда спит 30 с;
	// запас на медленный taskkill под нагрузкой Windows CI).
	stopStart := time.Now()
	stopOut, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "stop"}, tctx)
	if err != nil {
		t.Fatalf("shell_process stop: %v", err)
	}
	if d := time.Since(stopStart); d > 8*time.Second {
		t.Errorf("stop занял %s, want < 8s", d)
	}
	if !strings.Contains(stopOut, "status: exited") {
		t.Errorf("stop output = %q, want status: exited", stopOut)
	}
	// Повторный stop идемпотентен.
	again, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "stop"}, tctx)
	if err != nil || !strings.Contains(again, "status: exited") {
		t.Errorf("повторный stop = %q, %v", again, err)
	}
	// Output после остановки — успешный вызов со статусом exited.
	after, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "output"}, tctx)
	if err != nil || !strings.Contains(after, "status: exited") {
		t.Errorf("output после остановки = %q, %v", after, err)
	}
}

// TestShellBackgroundOutputLogAfterExit: лог и exit code читаются после того, как
// быстро завершающаяся команда дошла до status: exited (cmd.Wait уже дописал вывод в ring).
func TestShellBackgroundOutputLogAfterExit(t *testing.T) {
	tctx, _ := newBgTestToolCtx(t)
	id := startBgProcess(t, tctx, bgQuickCmd("bg-start-marker"))
	out := waitBgOutput(t, tctx, id, 30*time.Second, func(s string) bool {
		return strings.Contains(s, "status: exited")
	})
	if !strings.HasPrefix(out, "status: exited (exit code: 0)") {
		t.Errorf("быстрый процесс: %q", out)
	}
	if !strings.Contains(out, "bg-start-marker") {
		t.Errorf("в логе завершённого процесса нет маркера: %q", out)
	}
}

func TestShellBackgroundSurvivesTurnContextCancel(t *testing.T) {
	tctx, _ := newBgTestToolCtx(t)
	shell := ShellTool()
	proc := ShellProcessTool()
	ctxTurn, cancelTurn := context.WithCancel(context.Background())
	out, err := shell.Execute(ctxTurn, map[string]any{"command": bgLongCmd(), "background": true}, tctx)
	if err != nil {
		cancelTurn()
		t.Fatalf("shell_exec background: %v", err)
	}
	m := bgIDRe.FindStringSubmatch(out)
	if m == nil {
		cancelTurn()
		t.Fatalf("нет id: %q", out)
	}
	id := m[1]
	// Процесс жив сразу после старта (без ожидания какого-либо вывода).
	before, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "output"}, tctx)
	if err != nil {
		cancelTurn()
		t.Fatalf("shell_process output: %v", err)
	}
	if !strings.Contains(before, "status: running") {
		cancelTurn()
		t.Fatalf("сразу после старта процесс не running: %q", before)
	}
	// Отменяем контекст хода: процесс не должен умереть (exec.Command, не CommandContext).
	cancelTurn()
	time.Sleep(200 * time.Millisecond)
	o, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "output"}, tctx)
	if err != nil {
		t.Fatalf("shell_process output: %v", err)
	}
	if !strings.Contains(o, "status: running") {
		t.Fatalf("после отмены ctx хода процесс не жив: %q", o)
	}
	// Убираем процесс явно (Cleanup тоже страхует).
	stopOut, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "stop"}, tctx)
	if err != nil || !strings.Contains(stopOut, "status: exited") {
		t.Fatalf("stop после отмены ctx = %q, %v", stopOut, err)
	}
}

func TestShellBackgroundGuardsErrorsAndExitCodes(t *testing.T) {
	tctx, _ := newBgTestToolCtx(t)
	shell := ShellTool()
	proc := ShellProcessTool()

	// cwd вне разрешённых корней: ошибка, процесс не запускается (маркер не создан).
	outside := t.TempDir()
	marker := bgCmd("should_not_exist.txt", "should_not_exist.txt")
	writeMarker := bgCmd("Set-Content -Path should_not_exist.txt -Value x", "echo x > should_not_exist.txt")
	if _, err := shell.Execute(context.Background(), map[string]any{"command": writeMarker, "cwd": outside, "background": true}, tctx); err == nil {
		t.Error("background: cwd вне корней должен возвращать ошибку")
	}
	if _, statErr := os.Stat(filepath.Join(outside, marker)); !os.IsNotExist(statErr) {
		t.Errorf("процесс запустился несмотря на запрещённый cwd (маркер есть): %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(tctx.RootDir, marker)); !os.IsNotExist(statErr) {
		t.Errorf("процесс запустился в корне несмотря на запрещённый cwd: %v", statErr)
	}

	// Пустая команда.
	if _, err := shell.Execute(context.Background(), map[string]any{"command": "   ", "background": true}, tctx); err == nil {
		t.Error("пустой command при background: true должен быть ошибкой")
	}

	// Отменённый контекст на входе — ошибка и процесс не создаётся.
	ctxCanceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := shell.Execute(ctxCanceled, map[string]any{"command": writeMarker, "background": true}, tctx); err == nil {
		t.Error("уже отменённый ctx при background: true должен возвращать ошибку")
	}
	if _, statErr := os.Stat(filepath.Join(tctx.RootDir, marker)); !os.IsNotExist(statErr) {
		t.Errorf("процесс запустился при отменённом ctx: %v", statErr)
	}

	// BgShells == nil: обе тулзы возвращают ошибку, не паникуют.
	noMgr := tctx
	noMgr.BgShells = nil
	if _, err := shell.Execute(context.Background(), map[string]any{"command": "echo hi", "background": true}, noMgr); err == nil {
		t.Error("background при BgShells == nil должен вернуть ошибку")
	}
	if _, err := proc.Execute(context.Background(), map[string]any{"id": "deadbeefdeadbeef"}, noMgr); err == nil {
		t.Error("shell_process при BgShells == nil должен вернуть ошибку")
	}

	// Ошибки shell_process: пустой id, неизвестный id, неизвестный action.
	if _, err := proc.Execute(context.Background(), map[string]any{"id": "  "}, tctx); err == nil {
		t.Error("пустой id должен быть ошибкой")
	}
	if _, err := proc.Execute(context.Background(), map[string]any{"id": "deadbeefdeadbeef"}, tctx); err == nil {
		t.Error("неизвестный id должен быть ошибкой")
	}

	// Быстрый процесс: exit code 0, чтение завершённого — успех.
	id := startBgProcess(t, tctx, bgQuickCmd("bg-quick-ok"))
	done := waitBgOutput(t, tctx, id, 30*time.Second, func(s string) bool {
		return strings.Contains(s, "status: exited")
	})
	if !strings.HasPrefix(done, "status: exited (exit code: 0)") {
		t.Errorf("быстрый процесс: %q", done)
	}
	if !strings.Contains(done, "bg-quick-ok") {
		t.Errorf("в выводе быстрого процесса нет маркера: %q", done)
	}
	// action по умолчанию = output.
	defOut, err := proc.Execute(context.Background(), map[string]any{"id": id}, tctx)
	if err != nil || !strings.Contains(defOut, "status: exited") {
		t.Errorf("shell_process без action = %q, %v", defOut, err)
	}
	// Неизвестный action с валидным id — ошибка.
	if _, err := proc.Execute(context.Background(), map[string]any{"id": id, "action": "bogus"}, tctx); err == nil {
		t.Error("неизвестный action должен возвращать ошибку")
	}

	// Ненулевой exit code завершённого фонового процесса: чтение output — успех со статусом.
	idFail := startBgProcess(t, tctx, bgCmd("Write-Output 'bg-fail-out'; exit 3", "echo bg-fail-out; exit 3"))
	failed := waitBgOutput(t, tctx, idFail, 30*time.Second, func(s string) bool {
		return strings.Contains(s, "status: exited")
	})
	if !strings.Contains(failed, "status: exited (exit code: 3)") {
		t.Errorf("упавший фоновый процесс: %q", failed)
	}
	if !strings.Contains(failed, "bg-fail-out") {
		t.Errorf("лог упавшего фонового процесса потерян: %q", failed)
	}
}

func TestShellProcessMasksSecretAndCapsOutput(t *testing.T) {
	tctx, _ := newBgTestToolCtx(t)
	t.Setenv("BG_TOOL_SECRET_API_KEY", "tool-secret-value-987654")
	id := startBgProcess(t, tctx, bgCmd(
		"Write-Output $env:BG_TOOL_SECRET_API_KEY",
		`printf '%s\n' "$BG_TOOL_SECRET_API_KEY"`,
	))
	out := waitBgOutput(t, tctx, id, 30*time.Second, func(s string) bool {
		return strings.Contains(s, "status: exited")
	})
	if strings.Contains(out, "tool-secret-value-987654") {
		t.Errorf("секрет не замаскирован: %q", out)
	}
	if !strings.Contains(out, "***") {
		t.Errorf("нет маскировки секрета: %q", out)
	}

	// Секрет в query-параметре URL (не env-секрет) маскируется MaskURLSecrets.
	idQuery := startBgProcess(t, tctx, bgCmd(
		"Write-Output 'https://api.example.com/v1?token=bgquerysecret555'",
		`echo 'https://api.example.com/v1?token=bgquerysecret555'`,
	))
	qout := waitBgOutput(t, tctx, idQuery, 30*time.Second, func(s string) bool {
		return strings.Contains(s, "status: exited")
	})
	if strings.Contains(qout, "bgquerysecret555") {
		t.Errorf("query-секрет фонового процесса не замаскирован: %q", qout)
	}
	if !strings.Contains(qout, "token=***") {
		t.Errorf("ожидался token=*** в выводе фонового процесса: %q", qout)
	}
}
