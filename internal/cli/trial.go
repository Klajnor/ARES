package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/trial"
)

// Точки инъекции для тестов CLI: корень ARES (обычно cwd) и писатель вывода отчёта.
var (
	trialRootDir           = func() string { return config.ResolveRootDir(config.OSEnv()) }
	trialOut     io.Writer = os.Stdout
)

// trialActions — допустимые подкоманды `ares trial`.
var trialActions = map[string]bool{"status": true, "build": true, "start": true, "rollback": true}

// parseTrialArgs разбирает аргументы `ares trial`: подкоманду, флаг --json и аргументы
// запуска (всё после `--`). ok=false — аргументы некорректны (нужно показать использование).
// action "help" соответствует --help/-h/help; для start пустой список аргументов запуска
// заменяется на ["tui"] (значение по умолчанию).
func parseTrialArgs(args []string) (action string, jsonOut bool, launchArgs []string, ok bool) {
	var positional []string
	afterDash := false
	for _, arg := range args {
		if afterDash {
			launchArgs = append(launchArgs, arg)
			continue
		}
		switch {
		case arg == "--":
			afterDash = true
		case arg == "--json":
			jsonOut = true
		case arg == "--help" || arg == "-h" || arg == "help":
			return "help", jsonOut, nil, true
		case strings.HasPrefix(arg, "-"):
			return "", false, nil, false
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) != 1 || !trialActions[positional[0]] {
		return "", false, nil, false
	}
	action = positional[0]
	if action != "start" {
		// Аргументы после `--` допустимы только у start.
		if len(launchArgs) > 0 {
			return "", false, nil, false
		}
		return action, jsonOut, nil, true
	}
	if len(launchArgs) == 0 {
		launchArgs = []string{"tui"}
	}
	return action, jsonOut, launchArgs, true
}

// runTrial выполняет `ares trial ...` с реальным корнем ARES и stdout.
func runTrial(args []string) int {
	return runTrialIn(trialRootDir(), args, trialOut)
}

// runTrialIn выполняет `ares trial ...` для заданного корня и писателя вывода.
// Отчёт печатается как JSON (--json) или как локализованный текст.
// Код возврата: 0 — отчёт успешен (OK и ошибки нет), иначе 1.
func runTrialIn(rootDir string, args []string, out io.Writer) int {
	if out == nil {
		out = os.Stdout
	}
	if strings.TrimSpace(rootDir) == "" {
		rootDir = trialRootDir()
	}
	fail := func(err error) int { printErr(err); return 1 }
	action, jsonOut, launchArgs, ok := parseTrialArgs(args)
	if !ok {
		if len(args) == 0 {
			fmt.Fprintln(out, t("trial.usage"))
			return 1
		}
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", t("cli.error.unknownArg", strings.Join(args, " "), "ares trial status|build|start|rollback"))
		fmt.Fprintln(os.Stderr, t("trial.usage"))
		return 1
	}
	if action == "help" {
		fmt.Fprintln(out, helpText())
		return 0
	}
	var (
		rep trial.Report
		err error
	)
	switch action {
	case "status":
		rep = trial.Status(rootDir)
	case "build":
		rep, err = trial.Build(context.Background(), rootDir)
	case "start":
		// Тестовый ARES запускается в той же рабочей папке, где находится пользователь.
		dir, werr := os.Getwd()
		if werr != nil || strings.TrimSpace(dir) == "" {
			dir = rootDir
		}
		rep, err = trial.Start(context.Background(), rootDir, trial.StartOptions{Args: launchArgs, Dir: dir})
	case "rollback":
		rep, err = trial.Rollback(context.Background(), rootDir)
	}
	if jsonOut {
		data, merr := json.MarshalIndent(rep, "", "  ")
		if merr != nil {
			return fail(merr)
		}
		fmt.Fprintln(out, string(data))
	} else {
		fmt.Fprintln(out, trial.Format(rep, i18n.Lang()))
	}
	if err != nil {
		return fail(err)
	}
	if !rep.OK {
		return 1
	}
	return 0
}
