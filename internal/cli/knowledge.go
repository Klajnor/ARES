package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"ares/internal/config"
	"ares/internal/i18n"
	"ares/internal/knowledge"
	"ares/internal/security"
)

// runKnowledge — `ares knowledge status|pull|push|sync`: git-синхронизация каталога
// знаний (vault) с удалённым репозиторием (ARES_KNOWLEDGE_SYNC_REMOTE или git remote origin).
func runKnowledge(args []string, rootDir, settingsDir string) int {
	rootDir, settingsDir = ensureSettings(rootDir, settingsDir)
	if err := config.LoadSettings(settingsDir, rootDir); err != nil {
		fmt.Fprintf(os.Stderr, t("cli.warn.prefix")+"\n", security.Redact(err.Error()))
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Println(t("knowledge.usage"))
		if len(args) == 0 {
			return 1
		}
		return 0
	}
	cfg := config.LoadConfig(config.OSEnv(), settingsDir)
	syncer := knowledge.NewSyncer(cfg.KnowledgeDir, knowledge.SyncOptionsFromEnv())
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, t("cli.error.prefix")+"\n", security.MaskURLSecrets(security.Redact(err.Error())))
		return 1
	}
	unknown := func(arg string) int {
		return fail(fmt.Errorf("%s", t("cli.error.unknownArg", arg, t("knowledge.usage"))))
	}
	switch sub {
	case "status":
		asJSON := false
		for _, arg := range rest {
			if arg == "--json" {
				asJSON = true
				continue
			}
			return unknown(arg)
		}
		state, err := syncer.Status(context.Background())
		if err != nil {
			return fail(err)
		}
		if asJSON {
			if err := printJSONCLI(state); err != nil {
				return fail(err)
			}
			return 0
		}
		fmt.Println(knowledge.FormatSyncState(state, i18n.Lang()))
		return 0
	case "pull", "push", "sync":
		if len(rest) > 0 {
			return unknown(rest[0])
		}
		ctx := context.Background()
		var (
			res knowledge.SyncResult
			err error
		)
		switch sub {
		case "pull":
			res, err = syncer.Pull(ctx)
		case "push":
			res, err = syncer.Push(ctx)
		case "sync":
			res, err = syncer.Sync(ctx)
		}
		if err != nil {
			return fail(err)
		}
		fmt.Println(knowledge.FormatSyncResult(sub, res, i18n.Lang()))
		return 0
	default:
		return unknown(args[0])
	}
}
