package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"ares/internal/security"
	"ares/internal/updater"
)

// updateInstall — точка инъекции установки обновления (тесты подменяют замену бинарника).
var updateInstall = func(ctx context.Context, u *updater.Update) error {
	return updater.Install(ctx, u, nil, nil)
}

// runUpdate выполняет `ares update [--check] [--yes]`.
func runUpdate(args []string, rootDir, settingsDir string) int {
	checkOnly, yes := false, false
	for _, arg := range args {
		switch arg {
		case "--check":
			checkOnly = true
		case "--yes":
			yes = true
		case "--help", "-h":
			fmt.Println(helpText())
			return 0
		default:
			printErr(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("cli.update.usage"))))
			return 1
		}
	}
	updater.CleanupOldBackups()
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 15*time.Second)
	repo, version := updater.CurrentRepoAndVersion(checkCtx, rootDir)
	if strings.TrimSpace(version) == "" || strings.EqualFold(strings.TrimSpace(version), "dev") {
		checkCancel()
		fmt.Println(t("update.devVersion", version))
		return 0
	}
	if _, ok := updater.ParseVersion(version); !ok {
		checkCancel()
		fmt.Println(t("update.devVersion", version))
		return 0
	}
	if strings.TrimSpace(repo) == "" {
		checkCancel()
		printErr(fmt.Errorf("%s", t("update.noRepo")))
		return 1
	}
	u, err := updater.CheckNow(checkCtx, updater.Options{
		SettingsDir:    settingsDir,
		CurrentVersion: version,
		Repo:           repo,
	})
	checkCancel()
	if err != nil {
		printErr(fmt.Errorf("%s", t("update.failed", security.MaskURLs(security.Redact(err.Error())))))
		return 1
	}
	if u == nil {
		fmt.Println(t("update.upToDate", version))
		return 0
	}
	if checkOnly {
		fmt.Println(t("update.availableLine", u.Latest, u.Current))
		return 0
	}
	if !yes {
		if !isTerminal(os.Stdin) {
			printErr(fmt.Errorf("%s", t("update.confirmNeeded")))
			return 1
		}
		fmt.Print(t("update.confirmPrompt", u.Latest, u.Current))
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes", "д", "да":
		default:
			_ = updater.MarkSkipped(settingsDir, repo, u.Latest)
			fmt.Println(t("update.canceled"))
			return 0
		}
	}
	installCtx, installCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	err = updateInstall(installCtx, u)
	installCancel()
	if err != nil {
		printErr(fmt.Errorf("%s", t("update.failed", security.MaskURLs(security.Redact(err.Error())))))
		return 1
	}
	fmt.Println(t("update.done", u.Latest))
	return 0
}
