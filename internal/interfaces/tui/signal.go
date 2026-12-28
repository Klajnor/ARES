package tui

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// runWithSignalCancel выполняет один ход с контекстом, отменяемым первым сигналом
// из sigCh. Гор routine завершается по close(done) после возврата run; cancel идемпотентен.
func runWithSignalCancel(parent context.Context, sigCh <-chan os.Signal, run func(context.Context) error) error {
	if parent == nil {
		parent = context.Background()
	}
	turnCtx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-sigCh:
			cancel()
		case <-done:
		}
	}()
	return run(turnCtx)
}

// runTurnWithSignals — обёртка одного хода построчного TUI: Ctrl+C/SIGTERM отменяют
// только текущий ход (подписка на сигналы снимается после каждого хода, поэтому вне хода
// Ctrl+C снова завершает процесс штатно, а следующий ход получает свежий контекст).
func runTurnWithSignals(parent context.Context, run func(context.Context) error) error {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	return runWithSignalCancel(parent, sigCh, run)
}
