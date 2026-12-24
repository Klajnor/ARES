package i18n

// catalogs — сообщения en (основной) и ru (перевод).
var catalogs = map[string]map[string]string{
	LangEN: {
		// Rebuild (evolution): ARES sources, Go SDK, setup-src, evolution_setup
		"evolution_setup.error.action":   `evolution_setup: action must be "status" or "install"`,
		"evolution_setup.error.reviewer": `evolution_setup: reviewer role can only use action "status"`,
		"evolve.error.component":         "unknown component %q: expected sources, sdk or all",
		"evolve.note.restart":            "Sources were cloned into %s. The current process keeps using the previous root (%s); the new root is picked up on the next launch or a new session.",
		"srcfetch.error.url":             "cannot determine the ARES sources repository URL: set ARES_GITHUB_REPO or ARES_SRC_URL (or a git origin remote)",
		"srcfetch.error.dir":             "sources directory is not defined",
		"srcfetch.error.notDir":          "sources path %s exists and is not a directory",
		"srcfetch.error.dirRead":         "cannot read sources directory %s: %v",
		"srcfetch.error.dirNotEmpty":     "directory %s is not empty and is not an ARES repository (module ares not found)",
		"srcfetch.error.gitMissing":      "git not found in PATH (required to clone the ARES sources)",
		"srcfetch.error.mkdir":           "cannot create directory %s: %v",
		"srcfetch.error.clone":           "git clone %s failed: %s",
		"srcfetch.error.notRepo":         "the cloned sources in %s are not an ARES repository (no go.mod with module ares)",
		"srcfetch.error.move":            "cannot move the cloned sources into %s: %s",
		"setupsrc.usage":                 "usage: ares setup-src [--dir <dir>]",
		"setupsrc.installed":             "ARES sources cloned: %s (%s)",
		"setupsrc.alreadyPresent":        "ARES sources already present: %s",
		"setupsrc.noteRestart":           "Restart ARES (or start a new session) to work with the new sources root: %s",

		// CLI
		"cli.help": `ARES — self-evolving agent assistant

Usage:
  ares [tui] [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]
                                         interactive TUI chat (default when no command is given);
                                         --line forces the line-based mode, --theme sets the fullscreen theme
  ares run "<task>" [--session <id>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic]
             [--task-file <path>] [--project <name>]... [--mode text|json]
                                         headless run (role orchestration); --task-file reads the task text,
                                         --project attaches registered projects (repeatable);
                                         --mode json writes a JSONL event stream to stdout
  ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>]
           [--provider openai|anthropic]
                                         long-lived JSONL protocol on stdin/stdout (commands:
                                         prompt, abort, get_state, new_session, shutdown)
  ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]...
                                         local web interface (default http://127.0.0.1:5887)
  ares doctor [--json]                   diagnostics: Go SDK, git, config, roles, workspace, data dirs
  ares trial status|build|start|rollback  trial build, launch and rollback of a new ARES build
                                          (the production binary is never modified)
  ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]
                                         download and configure the Go SDK for self-evolution
                                         (installed into ~/.ares/go; the required version comes
                                         from go.mod; --dir overrides the install dir)
  ares setup-src [--dir <dir>]           clone the ARES sources for self-evolution into ~/.ares/src
  ares projects add <name> --path <dir> [--path <dir>...] [--description <text>]
  ares projects list [--json] | show <name> | remove <name>
                                         project registry (source folders for tasks; $ARES_DATA_DIR/projects.json)
  ares sessions list [--workspace <dir>] [--project <name>] [--task <query>] [--json]
  ares sessions show <id> [--json] | attach <id> ... | detach <id> ...
                                         session links and search: workspaces, project, tracker task
  ares favorites add <dir> | remove <dir> | list [--json]
                                         favorite directories for quick workspace attachment
  ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K]
             [--reasoning-effort low|medium|high] [--lang en|ru] [--yes]
                                         connection wizard: writes settings to the SQLite DB
                                         (~/.ares/ares.db; ARES_HOME overrides)
  ares roles [--json]                    show roles: primary, models, tools, delegation, source
  ares version                           version, commit, Repository, Upstream
  ares --help                            this help
  ares --version                         same as version

Agent tools include go_sdk (status/install Go SDK; reviewer can only check status) and
evolution_setup (status/install ARES sources in ~/.ares/src and the Go SDK in ~/.ares/go;
always ask the user for permission before installing anything).

--model/--provider of run override the primary role's model/provider for one run.
--workspace <dir> (or ARES_WORKSPACE, default cwd) — task workspace for workspace_* tools
and shell_exec; the directory must exist. An explicit --workspace/ARES_WORKSPACE is the default
workspace of the run and the session's stored workspaces are added after it; without an explicit
override the session's stored workspaces (explicit + linked project/task paths) win and the runtime
workspace is only a fallback. If --workspace is not set but --project is given, the workspace
defaults to the first path of the first project; if neither is given, a registered project whose path
equals cwd is attached automatically. Tasks are stored in $ARES_DATA_DIR/tasks/<id>.json and linked
to the session (session.task_id); the agent sees the task and its projects in its prompt.

Development (from the repository root):
  go run ./cmd/ares run "<task>"         headless run without building
  go build ./...                         build all packages
  go vet ./...                           static analysis
  go test ./...                          tests
  go build -o bin/ares.exe ./cmd/ares    build the binary

Environment (see .env.example): AI_API_KEY (or ARES_API_KEY; optional — requests go without
auth when empty), ARES_PROVIDER (openai | anthropic), ARES_MODEL (deepseek-flash),
ARES_BASE_URL, ARES_MAX_TOKENS (8192), ARES_REASONING_EFFORT (low|medium|high),
ARES_LANG (en|ru, default en), ARES_WORKER_MODEL, ARES_REVIEWER_MODEL, ARES_VERY_SMART_MODEL,
ARES_<ROLE>_PROVIDER / ARES_<ROLE>_MODEL / ARES_<ROLE>_BASE_URL / ARES_<ROLE>_API_KEY /
ARES_<ROLE>_REASONING_EFFORT, ARES_DATA_DIR, ARES_KNOWLEDGE_DIR, ARES_WORKSPACE,
ARES_MAX_STEPS, ARES_PORT, ARES_HOST, ARES_HOME, ARES_ROLES_FILE, ARES_GITHUB_REPO,
ARES_UPSTREAM_REPO. Settings are stored in the SQLite DB <settingsDir>/ares.db (~/.ares/ares.db;
ARES_HOME overrides); process environment variables override stored settings, and stored settings
override a legacy .env imported once into an empty DB (legacy .env files are then ignored).

If the settings DB is empty (and there is no non-empty legacy .env), the connection wizard starts
in a terminal; in non-interactive mode it fails with a hint to run "ares setup".

Roles are configured by roles.json (ARES_ROLES_FILE → <settingsDir>/roles.json →
<dataDir>/roles.json; example — roles.example.json); without the file built-in roles are used.
Legacy settings (.env, roles.json, data) found in the ARES repository root are copied into the
settings dir on first run (only items missing there); a legacy .env is imported into the DB once
when the DB has no rows (settings dir values win over the repository root).`,
		"util.truncated":                     "… (truncated %d chars) …",
		"cli.error.prefix":                   "Error: %s",
		"cli.warn.prefix":                    "Warning: %s",
		"cli.notice.settingsAdopted":         "Settings copied to %s from %s: %s",
		"cli.warn.settingsAdopt":             "Warning: could not copy legacy settings to %s: %s",
		"cli.error.unknownCommand":           "Unknown command: %s",
		"cli.error.unknownArg":               "Unknown argument %q (usage: %s)",
		"cli.error.taskRequired":             `no task given. Example: ares run "Check project status"`,
		"cli.error.sessionMissing":           "the session id is required after --session",
		"cli.error.flagValue":                "a value is required after %s",
		"cli.error.theme":                    "unknown theme %q (dark|light|mono)",
		"cli.tui.usage":                      "ares [tui] [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]",
		"cli.error.emptyModel":               "empty value for --model",
		"cli.error.mode":                     "unknown mode %q (text|json)",
		"cli.error.sessionNotFound":          "session %q not found",
		"cli.error.sessionRole":              "session %q belongs to role %q; run can only continue sessions of role %q",
		"cli.banner":                         "ARES · session %s · «%s» · role %s (%s/%s) · workspace: %s · models: %s",
		"cli.summary":                        "Usage summary: session %s · calls: %d · models: %s · providers: %s · reasoning_effort: %s · tokens: prompt=%d completion=%d reasoning=%d total=%d · time: %.1f s (%s — %s) · sessions: %d",
		"cli.summary.none":                   "Usage summary: no usage data",
		"cli.setup.saved":                    "Saved: %s",
		"cli.setup.savedLine":                "  provider: %s · base_url: %s · model: %s · API key: %s · reasoning_effort: %s",
		"cli.setup.keySet":                   "set",
		"cli.setup.keyUnset":                 "not set",
		"cli.setup.effortUnset":              "not set",
		"projects.added":                     "Project added: %s",
		"projects.removed":                   "Project removed: %s",
		"projects.notFound":                  "project %q not found",
		"projects.empty":                     "No projects registered.",
		"projects.usage":                     "usage: ares projects add <name> --path <dir> [--path <dir>...] [--description <text>] | list [--json] | show <name> | remove <name>",
		"sessions.usage":                     "usage: ares sessions list [--workspace <dir>] [--project <name>] [--task <query>] [--json] | show <id> [--json] | attach <id> [--workspace <dir>]... [--favorite <dir>]... [--project <name>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]] | detach <id> [--workspace <dir>]... [--project] [--task]",
		"sessions.empty":                     "No sessions found.",
		"sessions.none":                      "—",
		"sessions.line":                      "- %s — %s [%s] · project: %s · task: %s · workspaces: %d",
		"sessions.details.title":             "Session %s — %s",
		"sessions.field.role":                "role: %s",
		"sessions.field.project":             "project: %s",
		"sessions.field.task":                "task: %s",
		"sessions.field.workspaces":          "workspaces (%d):",
		"sessions.field.effectiveProjects":   "effective projects: %s",
		"sessions.field.effectiveWorkspaces": "effective workspaces (%d):",
		"sessions.error.noFlags":             "at least one change flag is required (see: %s)",
		"sessions.error.taskPair":            "--task-source and --task-ref must be given together",
		"sessions.error.notFavorite":         "directory %q is not in favorites",
		"sessions.detached":                  "Session %s updated (links detached).",
		"favorites.usage":                    "usage: ares favorites add <dir> | remove <dir> | list [--json]",
		"favorites.added":                    "Favorite added: %s",
		"favorites.removed":                  "Favorite removed: %s",
		"favorites.notFound":                 "directory %q is not in favorites",
		"favorites.empty":                    "No favorite directories.",

		// Events (headless)
		"event.subagentStart":    "\n[%s] ⇢ delegate → %s: %s (session %s)",
		"event.subagentEndDone":  "[%s] ⇠ %s: done (session %s)",
		"event.subagentEndLimit": "[%s] ⇠ %s: stopped by step limit (session %s)",
		"event.subagentEndError": "[%s] ⇠ %s: error: %s (session %s)",
		"event.doneFinal":        "\n[%s] [done: final answer, steps: %d]",
		"event.doneLimit":        "\n[%s] [done: step limit reached, steps: %d]",
		"event.error":            "\n[%s] Error: %s",

		// Roles command
		"roles.source.label":   "Source: %s",
		"roles.source.builtin": "built-in defaults (roles.json not found)",
		"roles.primary.label":  "Primary: %s",
		"roles.depth.label":    "Max delegation depth: %d",
		"roles.list.header":    "Roles (%d):",
		"roles.primary.mark":   " [primary]",
		"roles.description":    "  description: %s",
		"roles.modelLine":      "  model: %s | base_url: %s | max_steps: %d | llm_timeout: %ds",
		"roles.providerLine":   "  provider: %s | reasoning_effort: %s",
		"roles.tools":          "  tools: %s",
		"roles.delegateYes":    "  can_delegate: yes → %s",
		"roles.delegateNo":     "  can_delegate: no",
		"roles.integrations":   " (+ integrations: %s)",
		"roles.none":           "—",

		// Setup wizard
		"setup.error.root":               "setup: ARES root is not set",
		"setup.error.lang":               "invalid language %q (available: en, ru)",
		"workspace.error.cwd":            "cannot determine current directory: %v",
		"workspace.error.abs":            "workspace %q: %v",
		"workspace.error.notFound":       "workspace %q not found: %v",
		"workspace.error.notDir":         "workspace %q is not a directory",
		"taskfile.error.notFound":        "task file %q not found",
		"taskfile.error.dir":             "task file %q is a directory",
		"storage.project.badName":        "invalid project name %q (allowed: a-z, 0-9, -, _; must start with a letter or digit)",
		"storage.project.pathEmpty":      "empty project path",
		"storage.project.pathAbs":        "invalid path %q: %v",
		"storage.project.pathMissing":    "path %q does not exist: %v",
		"storage.project.pathNotDir":     "path %q is not a directory",
		"storage.project.pathsRequired":  "at least one --path is required",
		"storage.project.exists":         "project %q already exists",
		"storage.project.corrupted":      "corrupted projects file: %v",
		"storage.task.badStatus":         "invalid task status %q",
		"storage.task.titleRequired":     "task title is required",
		"storage.task.unknownProjects":   "unknown project(s): %s",
		"storage.task.notFound":          "task %q not found",
		"storage.task.badID":             "invalid task id %q",
		"storage.task.corrupted":         "corrupted task %s: %v",
		"storage.session.notFound":       "session %q not found",
		"storage.session.sourceRequired": "tracker source is required",
		"storage.session.refRequired":    "tracker task ref is required",
		"storage.favorites.corrupted":    "corrupted favorites file: %v",
		"setup.error.provider":           "invalid provider %q (available: openai, anthropic)",
		"setup.error.effort":             "invalid reasoning effort %q (available: low, medium, high or empty)",
		"setup.error.dir":                "%s is a directory",
		"setup.error.dotEnvEmpty":        "Settings are not configured (empty settings DB and no legacy .env). Run ARES in a terminal or run: ares setup",
		"setup.ask.language":             "Language / Язык [en/ru] (%s): ",
		"setup.ask.languageInvalid":      "Invalid language %q: enter en or ru.\n",
		"setup.ask.provider":             "LLM provider [1 — OpenAI-compatible (DeepSeek/OpenAI/Ollama/other URL), 2 — Anthropic] (%s): ",
		"setup.ask.providerInvalid":      "Invalid choice %q: enter 1 or 2.\n",
		"setup.ask.baseURL":              "Base URL (%s): ",
		"setup.ask.model":                "Model (%s): ",
		"setup.ask.apiKeyNone":           "API key (Enter — no key): ",
		"setup.ask.apiKeyKeep":           "API key (Enter — keep current, '-' — clear): ",
		"setup.ask.effort":               "Reasoning effort — low|medium|high (Enter — not set): ",
		"setup.ask.effortInvalid":        "Invalid reasoning effort %q — leaving it unset.\n",
		"setup.confirm.saved":            "saved",

		// Roles validation errors
		"roles.error.noConfig":          "roles: config is not provided",
		"roles.error.fileMissing":       "roles: ARES_ROLES_FILE=%q: file not found or unreadable (%s)",
		"roles.error.read":              "roles: cannot read %s: %v",
		"roles.error.json":              "roles: invalid JSON in %s: %v",
		"roles.error.maxDepth":          "roles: max_delegation_depth cannot be negative",
		"roles.error.replacePrimary":    "roles: replace_defaults: true requires primary",
		"roles.error.roleName":          "roles: invalid role name %q",
		"roles.error.newSystemPrompt":   "roles: new role %q: system_prompt is required",
		"roles.error.newTools":          `roles: new role %q: tools is required (list of tool names or ["*"])`,
		"roles.error.delegateInTools":   "roles: role %q: %q must not be listed in tools (controlled by can_delegate)",
		"roles.error.emptyTool":         "roles: role %q: empty tool name in tools",
		"roles.error.unknownDelegateTo": "roles: role %q: delegate_to references unknown role %q",
		"roles.error.primaryNotFound":   "roles: primary role %q not found (available: %s)",
		"roles.error.unknownTool":       "roles: role %q: unknown tool %q (available: %s)",
		"roles.error.provider":          "roles: role %q: invalid provider %q (available: openai, anthropic)",
		"roles.error.effort":            "roles: role %q: invalid reasoning_effort %q (available: low, medium, high or empty)",
		"roles.error.maxSteps":          "roles: role %q: max_steps must be > 0",
		"roles.error.llmTimeout":        "roles: role %q: llm_timeout must be a positive integer (seconds)",
		"roles.error.llmTimeoutEnv":     "roles: role %q: invalid ARES_<ROLE>_LLM_TIMEOUT %q (expected positive integer seconds)",
		"roles.error.llmTimeoutGlobal":  "roles: invalid ARES_LLM_TIMEOUT %q (expected positive integer seconds)",

		// SDK / setup-go / doctor
		"sdk.error.index":            "cannot fetch Go download index %s: %v",
		"sdk.error.indexParse":       "invalid Go download index: %v",
		"sdk.error.versionNotFound":  "Go version %q not found in the download index",
		"sdk.error.fileNotFound":     "no Go archive for %s/%s in version %s",
		"sdk.error.download":         "cannot download %s: %v",
		"sdk.error.sha":              "SHA256 mismatch for %s: expected %s, got %s",
		"sdk.error.extract":          "cannot extract %s: %v",
		"sdk.error.unsafePath":       "unsafe path in archive: %q",
		"sdk.error.tooBig":           "archive exceeds the size limit",
		"sdk.error.path":             "cannot update user PATH: %s",
		"sdk.error.pathAfterInstall": "Go SDK is installed at %s, but updating the user PATH failed (add %s manually): %v",
		"sdk.warn.backupCleanup":     "warning: cannot remove old Go SDK backup %s: %v",
		"web.error.tooLarge":         "request body is too large",
		"setupgo.found":              "Go SDK already installed: %s (%s, source: %s). Use --force to reinstall.",
		"setupgo.confirm":            "Install Go SDK %s into %s? [y/N]: ",
		"setupgo.cancelled":          "Cancelled.",
		"setupgo.needYes":            "confirmation required: run in a terminal or pass --yes",
		"setupgo.installed":          "Go SDK installed: %s (%s)",
		"setupgo.verifying":          "Installed binary version: %s",
		"setupgo.verifyFailed":       "installed binary did not report a version: %s",
		"setupgo.pathAdded":          "Added to user PATH: %s (restart the terminal to apply)",
		"setupgo.pathInstruction":    "Add to PATH: %s",
		"setupgo.pathSkipped":        "PATH was not modified (--no-path).",
		"setupgo.usage":              "usage: ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]",
		"setupgo.unsuitable":         "Go SDK %s is older than the required Go >= %s; installing the required version into %s",
		"doctor.title":               "ARES diagnostics",
		"doctor.ok":                  "OK",
		"doctor.problem":             "PROBLEM",
		"doctor.goSdk":               "Go SDK",
		"doctor.goFound":             "found: %s (%s, source: %s)",
		"doctor.goMissing":           "not found (Go >= %s is required for self-evolution) — run: ares setup-go",
		"doctor.goUnsuitable":        "found %s, but Go >= %s is required (the SDK is installed into ~/.ares/go) — run: ares setup-go",
		"doctor.goRequired":          "Go >= %s required; the SDK is installed into %s",
		"doctor.goMissingNoReq":      "not found (the Go SDK is required for self-evolution) — run: ares setup-go",
		"doctor.goUnsuitableNoReq":   "found %s, but a suitable Go SDK is required (the SDK is installed into ~/.ares/go) — run: ares setup-go",
		"doctor.goRequiredNoReq":     "the Go SDK is installed into %s",
		"doctor.sources":             "Sources: %s — %s",
		"doctor.sourcesFound":        "found (ready for evolution)",
		"doctor.sourcesMissing":      "not found — run: ares setup-src",
		"doctor.gitFound":            "git found: %s (%s)",
		"doctor.gitMissing":          "git not found in PATH (required for self-update/self-commit)",
		"doctor.config":              "Config: provider=%s model=%s base_url=%s api_key=%s reasoning_effort=%s lang=%s",
		"doctor.keySet":              "set",
		"doctor.keyUnset":            "not set",
		"doctor.effortUnset":         "not set",
		"doctor.roles":               "Roles: primary=%s, count=%d, source=%s",
		"doctor.rolesError":          "Roles config error: %s",
		"doctor.workspace":           "Workspace: %s",
		"doctor.dataDir":             "Data dir: %s (%s)",
		"doctor.settingsDir":         "Settings dir: %s",
		"doctor.settingsDB":          "Settings DB: %s",
		"doctor.knowledgeDir":        "Knowledge dir: %s (%s)",
		"doctor.exists":              "exists",
		"doctor.missing":             "missing",
		"doctor.integrations":        "Integration tools: %d",
		"doctor.version":             "Version: %s (commit %s, repository %s, upstream %s)",
		"doctor.issues":              "Issues:",
		"doctor.hints":               "Hints:",
		"doctor.hint.setupGo":        "Run `ares setup-go` to download the required Go SDK into ~/.ares/go.",
		"doctor.hint.setupSrc":       "Run `ares setup-src` to clone the ARES sources into ~/.ares/src.",
		"doctor.error.json":          "doctor: %s",

		// go_sdk tool
		"go_sdk.error.action":   `go_sdk: action must be "status" or "install"`,
		"go_sdk.error.reviewer": `go_sdk: reviewer role can only use action "status"`,
		"go_sdk.already":        "Go SDK already available: %s (%s)",
		"go_sdk.installed":      "Go SDK installed: %s (%s)",

		// TUI
		"tui.welcome":                   "ARES TUI · role: %s · workspace: %s · session: %s",
		"tui.noSession":                 "(new session — created on the first message; /help for commands)",
		"tui.prompt":                    "you> ",
		"tui.thinking":                  "… working, please wait",
		"tui.goodbye":                   "Bye.",
		"tui.help":                      "Commands:\n  /help                 this help\n  /new                  start a new session\n  /sessions [--workspace <dir>] [--project <name>] [--task <query>]\n                        list or search sessions\n  /use <id>             switch to a session\n  /fork                 branch session from a user message (fullscreen TUI)\n  /clone                clone the current session\n  /compact [text]       compress old context into a summary\n  /knowledge [query]    list or search knowledge\n  /projects             list projects\n  /project [name|none]  link or detach the session project\n  /workspace [add|rm <dir>]  view or change session workspaces\n  /favorite [add|rm <dir>]   list or edit favorite directories\n  /task <source> <ref> [title...]  link a tracker task (/task none detaches)\n  /quit                 exit (also Ctrl+C / Ctrl+D)",
		"tui.unknownCommand":            "Unknown command: /%s (try /help)",
		"tui.template.empty":            "/%s: template expanded to an empty message",
		"tui.sessionCreated":            "Session %s — %s (task %s)",
		"tui.sessionLoaded":             "Using session %s — %s",
		"tui.sessionForked":             "Forked session %s — %s",
		"tui.sessionCloned":             "Cloned session %s — %s",
		"tui.sessionNotFound":           "Session %q not found or not a %s session",
		"tui.sessionUsage":              "usage: /use <session-id>",
		"tui.sessionsHeader":            "Sessions (%d):",
		"tui.sessionsEmpty":             "No sessions yet.",
		"tui.knowledgeEmpty":            "Knowledge store is empty.",
		"tui.knowledgeNothing":          "Nothing found.",
		"tui.knowledgeHeader":           "Knowledge (%d):",
		"tui.projectsEmpty":             "No projects registered.",
		"tui.projectsHeader":            "Projects (%d):",
		"tui.sessionsNotFound":          "No sessions match the filter.",
		"tui.sessions.usage":            "usage: /sessions [--workspace <dir>] [--project <name>] [--task <query>]",
		"tui.sessions.error.flag":       "unknown argument %q (%s)",
		"tui.sessions.error.value":      "missing value for %q (%s)",
		"tui.field.none":                "—",
		"tui.project.noSession":         "No active session",
		"tui.project.usage":             "usage: /project [name|none]",
		"tui.project.selected":          "Session project: %s",
		"tui.project.detached":          "Session project detached",
		"tui.project.none":              "(none)",
		"tui.project.detachDesc":        "detach the project",
		"tui.workspace.noSession":       "No active session",
		"tui.workspace.usage":           "usage: /workspace [add <dir> | rm <dir>]",
		"tui.workspace.explicitHeader":  "Session workspaces (%d):",
		"tui.workspace.effectiveHeader": "Effective workspaces (%d):",
		"tui.workspace.added":           "Workspace added: %s",
		"tui.workspace.removed":         "Workspace removed: %s",
		"tui.workspace.notAttached":     "Workspace not attached: %s",
		"tui.favorite.usage":            "usage: /favorite [add <dir> | rm <dir>]",
		"tui.favorite.empty":            "No favorite directories.",
		"tui.favorite.header":           "Favorites (%d):",
		"tui.favorite.added":            "Favorite added: %s",
		"tui.favorite.removed":          "Favorite removed: %s",
		"tui.favorite.notFound":         "directory %q is not in favorites",
		"tui.task.noSession":            "No active session",
		"tui.task.usage":                "usage: /task <source> <ref> [title...] | /task none",
		"tui.task.linked":               "Tracker task linked: %s:%s — %s",
		"tui.task.detached":             "Tracker task detached",
		"tui.usageSummary":              "Usage: calls=%d prompt=%d completion=%d reasoning=%d total=%d time=%.1fs · models: %s",
		"tui.error":                     "Error: %s",
		"tui.toolStart":                 "%s → %s %s",
		"tui.toolResult":                "  %s ↳ %s",
		"tui.subagentStart":             "%s ⇢ delegate → %s: %s (session %s)",
		"tui.subagentEndDone":           "%s ⇠ %s: done (session %s)",
		"tui.subagentEndLimit":          "%s ⇠ %s: stopped by step limit (session %s)",
		"tui.subagentEndError":          "%s ⇠ %s: error: %s (session %s)",
		"tui.doneFinal":                 "%s [done: final answer, steps: %d]",
		"tui.doneLimit":                 "%s [done: step limit reached, steps: %d]",
		"tui.eventError":                "%s Error: %s",
		"tui.unknownError":              "unknown",
		// Полноэкранный TUI (этап 2a)
		"tui.fs.header":             "ARES v%s · %s · workspace: %s · session: %s",
		"tui.fs.noSession":          "new",
		"tui.fs.hint":               "Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode · Tab complete · PgUp/PgDn scroll · Ctrl+C cancel/clear/exit · Ctrl+D exit",
		"tui.fs.hintRunning":        "working… · Enter queue/steer addition · Ctrl+Enter mode · Esc/Ctrl+C cancel · PgUp/PgDn scroll",
		"tui.fs.busy":               "a turn is running — Esc/Ctrl+C to cancel",
		"tui.help.title":            "Commands:",
		"tui.help.keys":             "Keys: Enter send · Shift+Enter/Ctrl+J newline · Ctrl+Enter toggle queue/steer mode · Tab complete · Esc close/cancel · PgUp/PgDn scroll · Ctrl+A/E text start/end · Ctrl+U/K/W clear/delete · Ctrl+L redraw · Ctrl+C cancel/clear/exit · Ctrl+D exit",
		"tui.queue.modeQueue":       "mode: queue",
		"tui.queue.modeSteer":       "mode: steer",
		"tui.queue.queued":          "queued: %d",
		"tui.queue.sentSteer":       "sent to agent",
		"tui.cmd.help.desc":         "show this help",
		"tui.cmd.new.desc":          "start a new session",
		"tui.cmd.sessions.desc":     "list or search sessions",
		"tui.cmd.use.desc":          "switch to a session",
		"tui.cmd.fork.desc":         "branch the session from a user message",
		"tui.cmd.clone.desc":        "clone the current session",
		"tui.cmd.compact.desc":      "compress old context into a summary",
		"tui.cmd.knowledge.desc":    "list or search knowledge",
		"tui.cmd.projects.desc":     "list projects",
		"tui.cmd.project.desc":      "link or detach the session project",
		"tui.cmd.workspace.desc":    "show or change session workspaces",
		"tui.cmd.favorite.desc":     "list or edit favorite directories",
		"tui.cmd.task.desc":         "link a tracker task to the session",
		"tui.cmd.quit.desc":         "exit",
		"tui.status.sessionCreated": "session created",
		"tui.status.sessionLoaded":  "session loaded",
		"tui.status.sessionForked":  "session forked",
		"tui.status.sessionCloned":  "session cloned",
		"tui.status.newSession":     "new session",
		"tui.status.turnCancelled":  "turn cancelled",
		"tui.fork.noSession":        "No active session to fork",
		"tui.fork.noMessages":       "No user messages to fork from",
		"tui.fork.fullscreenOnly":   "/fork is available only in the fullscreen TUI",
		"tui.clone.noSession":       "No active session to clone",
		"tui.compact.noSession":     "No active session to compact",
		"tui.compact.done":          "Context compacted: tokens %d → %d · kept %d · removed %d",
		// Модальные диалоги полноэкранного TUI (этап 2b)
		"tui.dlg.help.title":           "Help",
		"tui.dlg.sessions.title":       "Sessions",
		"tui.dlg.use.title":            "Switch session",
		"tui.dlg.fork.title":           "Fork from message",
		"tui.dlg.knowledge.title":      "Knowledge",
		"tui.dlg.note.title":           "Note",
		"tui.dlg.projects.title":       "Projects",
		"tui.dlg.project.title":        "Project",
		"tui.dlg.project.select.title": "Choose project",
		"tui.dlg.workspace.title":      "Workspaces",
		"tui.dlg.favorite.title":       "Favorites",
		"tui.dlg.confirm.title":        "Confirm",
		"tui.dlg.confirm.quit.title":   "Exit",
		"tui.dlg.filter":               "Filter: ",
		"tui.dlg.empty":                "nothing found",
		"tui.dlg.yes":                  "Yes",
		"tui.dlg.no":                   "No",
		"tui.dlg.hint.select":          "↑↓ select · Enter confirm · Esc cancel",
		"tui.dlg.hint.confirm":         "←/→ or Tab · Enter confirm · y/n · Esc cancel",
		"tui.dlg.hint.info":            "↑↓ PgUp/PgDn scroll · Enter/Esc close",
		"tui.dlg.question.newSession":  "Start a new session?",
		"tui.dlg.question.quit":        "Exit ARES?",

		// Web
		"cli.web.url":                 "ARES web interface: %s (Ctrl+C to stop)",
		"cli.web.stopped":             "Web server stopped.",
		"cli.error.port":              "invalid port %q",
		"web.error.notFound":          "not found",
		"web.error.methodNotAllowed":  "method not allowed",
		"web.error.badJSON":           "invalid JSON body: %s",
		"web.error.textRequired":      "text is required",
		"web.error.sessionNotFound":   "session not found",
		"web.error.sessionRole":       "session role %q is not the primary role %q",
		"web.error.sessionIDRequired": "session_id is required",
		"web.error.noteNotFound":      "note not found",
		"web.error.internal":          "internal error: %s",
		"web.error.listen":            "cannot listen on %s: %s",
		"web.ui.title":                "ARES — web chat",
		"trial.usage": `usage: ares trial <command> [--json]

Commands:
  status [--json]                        trial run state (phase, PID, checks)
  build [--json]                         build bin/ares-trial and verify it (--version, doctor --json)
  start [-- <args...>] [--json]          launch bin/ares-trial as a separate process (default args: tui)
  rollback [--json]                      stop the trial process and remove the trial binary

Flags:
  --json                                 machine-readable output (JSON)
  --help, -h                             this help

The production binary is never modified; only the trial build bin/ares-trial is created and removed.

Examples:
  ares trial status
  ares trial build --json
  ares trial start -- tui
  ares trial rollback`,
		"trial.title.status":              "Trial run of ARES: status",
		"trial.title.build":               "Trial run of ARES: build",
		"trial.title.start":               "Trial run of ARES: start",
		"trial.title.rollback":            "Trial run of ARES: rollback",
		"trial.result.ok":                 "Result: OK",
		"trial.result.fail":               "Result: FAILED",
		"trial.phase.none":                "none",
		"trial.phase.built":               "built",
		"trial.phase.running":             "running",
		"trial.phase.failed":              "failed",
		"trial.phase.rolled_back":         "rolled back",
		"trial.field.phase":               "Phase: %s",
		"trial.field.trial_path":          "Trial binary: %s",
		"trial.field.production_path":     "Production binary: %s",
		"trial.field.trial_exists":        "Trial binary on disk: %s",
		"trial.field.production_exists":   "Production binary on disk: %s",
		"trial.field.running_from":        "Current process runs from: %s",
		"trial.field.version":             "Version: %s",
		"trial.field.commit":              "Commit: %s",
		"trial.field.branch":              "Branch: %s",
		"trial.field.args":                "Arguments: %s",
		"trial.field.pid":                 "PID: %d (%s)",
		"trial.field.built_at":            "Built at: %s",
		"trial.field.started_at":          "Started at: %s",
		"trial.field.verified_at":         "Verified at: %s",
		"trial.field.rolled_back_at":      "Rolled back at: %s",
		"trial.field.error":               "Error: %s",
		"trial.pid.alive":                 "alive",
		"trial.pid.dead":                  "not running",
		"trial.running_from.trial":        "trial binary",
		"trial.running_from.production":   "production binary",
		"trial.running_from.other":        "other binary",
		"trial.bool.yes":                  "yes",
		"trial.bool.no":                   "no",
		"trial.checks.header":             "Checks:",
		"trial.check.ok":                  "[OK] %s",
		"trial.check.fail":                "[FAIL] %s",
		"trial.check.build":               "build",
		"trial.check.version":             "version check (--version)",
		"trial.check.doctor":              "doctor check (doctor --json)",
		"trial.check.launch":              "launch",
		"trial.notes.header":              "Notes:",
		"trial.note.stopped_running":      "The running trial process was stopped before rebuilding.",
		"trial.note.stop_failed":          "Could not stop the running trial process; rebuilding may fail because the binary is in use.",
		"trial.note.kill_ignored":         "The trial process was already not running.",
		"trial.note.trial_removed":        "Trial binary removed.",
		"trial.note.trial_absent":         "No trial binary to remove.",
		"trial.note.auto_rollback":        "Auto-rollback: the trial binary was removed.",
		"trial.note.production_untouched": "The production binary was not touched.",
		"trial.note.start_verify":         "Check the new console window: the trial ARES is running there.",
		"trial.note.start_rollback":       "To stop it and remove the trial build, run: ares trial rollback",
	},
	LangRU: {
		// Пересборка (эволюция): исходники АРЭС, Go SDK, setup-src, evolution_setup
		"evolution_setup.error.action":   `evolution_setup: action должен быть "status" или "install"`,
		"evolution_setup.error.reviewer": `evolution_setup: роль reviewer может использовать только действие "status"`,
		"evolve.error.component":         "неизвестный компонент %q: ожидается sources, sdk или all",
		"evolve.note.restart":            "Исходники скачаны в %s. Текущий процесс продолжает работать с прежним корнем (%s); новый корень подхватится при следующем запуске или новой сессии.",
		"srcfetch.error.url":             "не удалось определить URL репозитория исходников АРЭС: задайте ARES_GITHUB_REPO или ARES_SRC_URL (либо remote origin)",
		"srcfetch.error.dir":             "каталог исходников не задан",
		"srcfetch.error.notDir":          "путь исходников %s существует и не является каталогом",
		"srcfetch.error.dirRead":         "не удалось прочитать каталог исходников %s: %v",
		"srcfetch.error.dirNotEmpty":     "каталог %s не пуст и не является репозиторием АРЭС (module ares не найден)",
		"srcfetch.error.gitMissing":      "git не найден в PATH (нужен для клонирования исходников АРЭС)",
		"srcfetch.error.mkdir":           "не удалось создать каталог %s: %v",
		"srcfetch.error.clone":           "git clone %s завершился ошибкой: %s",
		"srcfetch.error.notRepo":         "скачанные исходники в %s не являются репозиторием АРЭС (нет go.mod с module ares)",
		"srcfetch.error.move":            "не удалось переместить скачанные исходники в %s: %s",
		"setupsrc.usage":                 "использование: ares setup-src [--dir <dir>]",
		"setupsrc.installed":             "Исходники АРЭС скопированы: %s (%s)",
		"setupsrc.alreadyPresent":        "Исходники АРЭС уже на месте: %s",
		"setupsrc.noteRestart":           "Перезапустите АРЭС (или начните новую сессию), чтобы работать с новым корнем исходников: %s",

		// CLI
		"cli.help": `АРЭС — саморазвивающийся агентский помощник

Использование:
  ares [tui] [--workspace <dir>] [--project <имя>]... [--line] [--theme dark|light|mono]
                                         интерактивный TUI-чат (по умолчанию без команды);
                                         --line — построчный режим, --theme — тема полноэкранного TUI
  ares run "<задача>" [--session <id>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic]
             [--task-file <path>] [--project <name>]... [--mode text|json]
                                         автономный headless-прогон (оркестрация по ролям); --task-file читает
                                         текст задачи из файла, --project привязывает проекты (можно повторять);
                                         --mode json пишет поток событий JSONL в stdout
  ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>]
           [--provider openai|anthropic]
                                         долгоживущий JSONL-протокол на stdin/stdout (команды:
                                         prompt, abort, get_state, new_session, shutdown)
  ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <имя>]...
                                         локальный веб-интерфейс (по умолчанию http://127.0.0.1:5887)
  ares doctor [--json]                   диагностика: Go SDK, git, конфиг, роли, workspace, каталоги данных
  ares trial status|build|start|rollback  пробная сборка, запуск и откат новой сборки ARES
                                          (рабочий бинарник при этом не меняется)
  ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]
                                         скачать и настроить Go SDK для самоэволюции
                                         (ставится в ~/.ares/go; нужная версия берётся из go.mod;
                                         --dir переопределяет каталог установки)
  ares setup-src [--dir <dir>]           скачать исходники АРЭС для самоэволюции в ~/.ares/src
  ares projects add <имя> --path <dir> [--path <dir>...] [--description <текст>]
  ares projects list [--json] | show <имя> | remove <имя>
                                         реестр проектов (папки с исходниками для задач; $ARES_DATA_DIR/projects.json)
  ares sessions list [--workspace <dir>] [--project <имя>] [--task <запрос>] [--json]
  ares sessions show <id> [--json] | attach <id> ... | detach <id> ...
                                         ссылки и поиск сессий: workspaces, проект, задача-трекер
  ares favorites add <dir> | remove <dir> | list [--json]
                                         избранные каталоги для быстрой привязки workspace
  ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K]
             [--reasoning-effort low|medium|high] [--lang en|ru] [--yes]
                                         мастер подключения: пишет настройки в SQLite-базу
                                         (~/.ares/ares.db; переопределяется ARES_HOME)
  ares roles [--json]                    показать роли: primary, модели, тулы, делегирование, источник
  ares version                           версия, коммит, Repository, Upstream
  ares --help                            эта справка
  ares --version                         то же, что version

Тулы агента включают go_sdk (status/install Go SDK; reviewer может только проверять статус) и
evolution_setup (status/install исходников АРЭС в ~/.ares/src и Go SDK в ~/.ares/go;
скачивание — только после явного согласия пользователя).

--model/--provider у run переопределяют модель/провайдера primary-роли на один запуск.
--workspace <dir> (или ARES_WORKSPACE, по умолчанию cwd) — рабочая папка задания для
workspace_*-тулов и shell_exec; каталог должен существовать. Явный --workspace/ARES_WORKSPACE —
основной workspace запуска, а сохранённые workspaces сессии добавляются после него; без явного
переопределения побеждают сохранённые workspaces сессии (явные + пути привязанных проекта/задач),
а runtime workspace — только запасной вариант. Если --workspace не задан, но указан
--project, workspace = первая папка первого проекта; если не задано ни то, ни другое, проект,
чей путь совпадает с cwd, привязывается автоматически. Задачи хранятся в $ARES_DATA_DIR/tasks/<id>.json
и связываются с сессией (session.task_id); агент видит задачу и её проекты в промпте.

Разработка (из корня репозитория):
  go run ./cmd/ares run "<задача>"       headless-прогон без сборки
  go build ./...                         сборка всех пакетов
  go vet ./...                           статический анализ
  go test ./...                          тесты
  go build -o bin/ares.exe ./cmd/ares    собрать бинарь

Окружение (см. .env.example): AI_API_KEY (или ARES_API_KEY; необязателен — без ключа запросы
идут без авторизации), ARES_PROVIDER (openai | anthropic), ARES_MODEL (deepseek-flash),
ARES_BASE_URL, ARES_MAX_TOKENS (8192), ARES_REASONING_EFFORT (low|medium|high),
ARES_LANG (en|ru, по умолчанию en), ARES_WORKER_MODEL, ARES_REVIEWER_MODEL, ARES_VERY_SMART_MODEL,
ARES_<ROLE>_PROVIDER / ARES_<ROLE>_MODEL / ARES_<ROLE>_BASE_URL / ARES_<ROLE>_API_KEY /
ARES_<ROLE>_REASONING_EFFORT, ARES_DATA_DIR, ARES_KNOWLEDGE_DIR, ARES_WORKSPACE,
ARES_MAX_STEPS, ARES_PORT, ARES_HOST, ARES_HOME, ARES_ROLES_FILE, ARES_GITHUB_REPO,
ARES_UPSTREAM_REPO. Настройки хранятся в SQLite-базе <settingsDir>/ares.db (~/.ares/ares.db;
переопределяется ARES_HOME); переменные окружения процесса важнее сохранённых настроек, а
сохранённые настройки важнее legacy .env, импортируемого один раз в пустую базу (далее .env
игнорируется).

Если база настроек пуста (и нет непустого legacy .env), в терминале запускается мастер
подключения; в неинтерактивном режиме — ошибка с подсказкой выполнить «ares setup».

Роли настраиваются файлом roles.json (ARES_ROLES_FILE → <settingsDir>/roles.json →
<dataDir>/roles.json; пример — roles.example.json); без файла — встроенные роли. Старые настройки
(.env, roles.json, data), найденные в корне репозитория АРЭС, копируются в каталог настроек при
первом запуске (только отсутствующие там элементы); legacy .env один раз импортируется в базу
настроек, пока в ней нет строк (значения из каталога настроек важнее корня репозитория).`,
		"util.truncated":                     "… (усечено %d симв.) …",
		"cli.error.prefix":                   "Ошибка: %s",
		"cli.warn.prefix":                    "Предупреждение: %s",
		"cli.notice.settingsAdopted":         "Настройки скопированы в %s из %s: %s",
		"cli.warn.settingsAdopt":             "Предупреждение: не удалось скопировать старые настройки в %s: %s",
		"cli.error.unknownCommand":           "Неизвестная команда: %s",
		"cli.error.unknownArg":               "Неизвестный аргумент %q (использование: %s)",
		"cli.error.taskRequired":             `не указана задача. Пример: ares run "Проверь статус проекта"`,
		"cli.error.sessionMissing":           "после --session нужен id сессии",
		"cli.error.flagValue":                "после %s нужно значение",
		"cli.error.theme":                    "неизвестная тема %q (dark|light|mono)",
		"cli.tui.usage":                      "ares [tui] [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]",
		"cli.error.emptyModel":               "пустое значение --model",
		"cli.error.mode":                     "неизвестный режим %q (text|json)",
		"cli.error.sessionNotFound":          "сессия %q не найдена",
		"cli.error.sessionRole":              "сессия %q принадлежит роли %q; продолжать через run можно только сессии роли %q",
		"cli.banner":                         "АРЭС · сессия %s · «%s» · роль %s (%s/%s) · workspace: %s · модели: %s",
		"cli.summary":                        "Итог: сессия %s · вызовов: %d · модели: %s · провайдеры: %s · reasoning_effort: %s · токены: prompt=%d completion=%d reasoning=%d total=%d · время: %.1f с (%s — %s) · сессий: %d",
		"cli.summary.none":                   "Итог: нет данных usage",
		"cli.setup.saved":                    "Настройки сохранены: %s",
		"cli.setup.savedLine":                "  провайдер: %s · base_url: %s · модель: %s · API-ключ: %s · reasoning_effort: %s",
		"cli.setup.keySet":                   "задан",
		"cli.setup.keyUnset":                 "не задан",
		"cli.setup.effortUnset":              "не задан",
		"projects.added":                     "Проект добавлен: %s",
		"projects.removed":                   "Проект удалён: %s",
		"projects.notFound":                  "проект %q не найден",
		"projects.empty":                     "Проекты не зарегистрированы.",
		"projects.usage":                     "использование: ares projects add <имя> --path <dir> [--path <dir>...] [--description <текст>] | list [--json] | show <имя> | remove <имя>",
		"sessions.usage":                     "использование: ares sessions list [--workspace <dir>] [--project <имя>] [--task <запрос>] [--json] | show <id> [--json] | attach <id> [--workspace <dir>]... [--favorite <dir>]... [--project <имя>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]] | detach <id> [--workspace <dir>]... [--project] [--task]",
		"sessions.empty":                     "Сессии не найдены.",
		"sessions.none":                      "—",
		"sessions.line":                      "- %s — %s [%s] · проект: %s · задача: %s · workspaces: %d",
		"sessions.details.title":             "Сессия %s — %s",
		"sessions.field.role":                "роль: %s",
		"sessions.field.project":             "проект: %s",
		"sessions.field.task":                "задача: %s",
		"sessions.field.workspaces":          "workspaces (%d):",
		"sessions.field.effectiveProjects":   "эффективные проекты: %s",
		"sessions.field.effectiveWorkspaces": "эффективные workspaces (%d):",
		"sessions.error.noFlags":             "нужен хотя бы один флаг изменения (см.: %s)",
		"sessions.error.taskPair":            "--task-source и --task-ref нужно указывать вместе",
		"sessions.error.notFavorite":         "каталог %q не в избранном",
		"sessions.detached":                  "Сессия %s обновлена (ссылки отвязаны).",
		"favorites.usage":                    "использование: ares favorites add <dir> | remove <dir> | list [--json]",
		"favorites.added":                    "Избранное добавлено: %s",
		"favorites.removed":                  "Избранное удалено: %s",
		"favorites.notFound":                 "каталог %q не в избранном",
		"favorites.empty":                    "Каталогов в избранном нет.",

		// Events (headless)
		"event.subagentStart":    "\n[%s] ⇢ delegate → %s: %s (сессия %s)",
		"event.subagentEndDone":  "[%s] ⇠ %s: готово (сессия %s)",
		"event.subagentEndLimit": "[%s] ⇠ %s: остановлен по лимиту шагов (сессия %s)",
		"event.subagentEndError": "[%s] ⇠ %s: ошибка: %s (сессия %s)",
		"event.doneFinal":        "\n[%s] [готово: финальный ответ, шагов: %d]",
		"event.doneLimit":        "\n[%s] [готово: достигнут лимит шагов, шагов: %d]",
		"event.error":            "\n[%s] Ошибка: %s",

		// Roles command
		"roles.source.label":   "Источник: %s",
		"roles.source.builtin": "встроенные роли по умолчанию (roles.json не найден)",
		"roles.primary.label":  "Основная роль: %s",
		"roles.depth.label":    "Максимальная глубина делегирования: %d",
		"roles.list.header":    "Роли (%d):",
		"roles.primary.mark":   " [primary]",
		"roles.description":    "  описание: %s",
		"roles.modelLine":      "  модель: %s | base_url: %s | max_steps: %d | llm_timeout: %dс",
		"roles.providerLine":   "  провайдер: %s | reasoning_effort: %s",
		"roles.tools":          "  тулы: %s",
		"roles.delegateYes":    "  делегирование: да → %s",
		"roles.delegateNo":     "  делегирование: нет",
		"roles.integrations":   " (+ интеграционные: %s)",
		"roles.none":           "—",

		// Setup wizard
		"setup.error.root":               "setup: не задан корень АРЭС",
		"setup.error.lang":               "некорректный язык %q (доступны: en, ru)",
		"workspace.error.cwd":            "не удалось определить текущий каталог: %v",
		"workspace.error.abs":            "workspace %q: %v",
		"workspace.error.notFound":       "workspace %q не найден: %v",
		"workspace.error.notDir":         "workspace %q не является каталогом",
		"taskfile.error.notFound":        "файл задачи %q не найден",
		"taskfile.error.dir":             "файл задачи %q — каталог",
		"storage.project.badName":        "некорректное имя проекта %q (допустимы a-z, 0-9, -, _; начинается с буквы или цифры)",
		"storage.project.pathEmpty":      "пустой путь проекта",
		"storage.project.pathAbs":        "некорректный путь %q: %v",
		"storage.project.pathMissing":    "путь %q не существует: %v",
		"storage.project.pathNotDir":     "путь %q не является каталогом",
		"storage.project.pathsRequired":  "требуется хотя бы один --path",
		"storage.project.exists":         "проект %q уже существует",
		"storage.project.corrupted":      "повреждённый файл проектов: %v",
		"storage.task.badStatus":         "некорректный статус задачи %q",
		"storage.task.titleRequired":     "требуется заголовок задачи",
		"storage.task.unknownProjects":   "неизвестные проекты: %s",
		"storage.task.notFound":          "задача %q не найдена",
		"storage.task.badID":             "некорректный id задачи %q",
		"storage.task.corrupted":         "повреждённая задача %s: %v",
		"storage.session.notFound":       "сессия %q не найдена",
		"storage.session.sourceRequired": "требуется источник задачи-трекера",
		"storage.session.refRequired":    "требуется ссылка задачи-трекера",
		"storage.favorites.corrupted":    "повреждённый файл избранного: %v",
		"setup.error.provider":           "некорректный провайдер %q (доступны: openai, anthropic)",
		"setup.error.effort":             "некорректный reasoning effort %q (доступны: low, medium, high или пусто)",
		"setup.error.dir":                "%s — это каталог",
		"setup.error.dotEnvEmpty":        "Настройки не заданы (пустая база настроек и нет legacy .env). Запустите АРЭС в терминале или выполните: ares setup",
		"setup.ask.language":             "Language / Язык [en/ru] (%s): ",
		"setup.ask.languageInvalid":      "Некорректный язык %q: введите en или ru.\n",
		"setup.ask.provider":             "Провайдер LLM [1 — OpenAI-совместимый (DeepSeek/OpenAI/Ollama/другой URL), 2 — Anthropic] (%s): ",
		"setup.ask.providerInvalid":      "Некорректный выбор %q: введите 1 или 2.\n",
		"setup.ask.baseURL":              "Base URL (%s): ",
		"setup.ask.model":                "Модель (%s): ",
		"setup.ask.apiKeyNone":           "API-ключ (Enter — без ключа): ",
		"setup.ask.apiKeyKeep":           "API-ключ (Enter — оставить текущий, '-' — очистить): ",
		"setup.ask.effort":               "Reasoning effort — low|medium|high (Enter — не задан): ",
		"setup.ask.effortInvalid":        "Некорректный reasoning effort %q — оставляю не заданным.\n",
		"setup.confirm.saved":            "сохранено",

		// Roles validation errors
		"roles.error.noConfig":          "roles: не передан конфиг",
		"roles.error.fileMissing":       "roles: ARES_ROLES_FILE=%q: файл не найден или недоступен (%s)",
		"roles.error.read":              "roles: не удалось прочитать %s: %v",
		"roles.error.json":              "roles: некорректный JSON в %s: %v",
		"roles.error.maxDepth":          "roles: max_delegation_depth не может быть отрицательным",
		"roles.error.replacePrimary":    "roles: при replace_defaults: true необходимо указать primary",
		"roles.error.roleName":          "roles: некорректное имя роли %q",
		"roles.error.newSystemPrompt":   "roles: новая роль %q: требуется system_prompt",
		"roles.error.newTools":          `roles: новая роль %q: требуется tools (список имён тулов или ["*"])`,
		"roles.error.delegateInTools":   "roles: роль %q: %q не указывается в tools (управляется полем can_delegate)",
		"roles.error.emptyTool":         "roles: роль %q: пустое имя тула в tools",
		"roles.error.unknownDelegateTo": "roles: роль %q: delegate_to указывает на несуществующую роль %q",
		"roles.error.primaryNotFound":   "roles: primary роль %q не найдена (доступны: %s)",
		"roles.error.unknownTool":       "roles: роль %q: неизвестный тул %q (доступны: %s)",
		"roles.error.provider":          "roles: роль %q: некорректный провайдер %q (доступны: openai, anthropic)",
		"roles.error.effort":            "roles: роль %q: некорректный reasoning_effort %q (доступны: low, medium, high или пусто)",
		"roles.error.maxSteps":          "roles: роль %q: max_steps должен быть > 0",
		"roles.error.llmTimeout":        "roles: роль %q: llm_timeout должен быть положительным целым числом (секунды)",
		"roles.error.llmTimeoutEnv":     "roles: роль %q: некорректный ARES_<ROLE>_LLM_TIMEOUT %q (ожидается положительное целое число секунд)",
		"roles.error.llmTimeoutGlobal":  "roles: некорректный ARES_LLM_TIMEOUT %q (ожидается положительное целое число секунд)",

		// SDK / setup-go / doctor
		"sdk.error.index":            "не удалось получить индекс загрузок Go %s: %v",
		"sdk.error.indexParse":       "некорректный индекс загрузок Go: %v",
		"sdk.error.versionNotFound":  "версия Go %q не найдена в индексе загрузок",
		"sdk.error.fileNotFound":     "нет архива Go для %s/%s в версии %s",
		"sdk.error.download":         "не удалось скачать %s: %v",
		"sdk.error.sha":              "несовпадение SHA256 для %s: ожидалось %s, получено %s",
		"sdk.error.extract":          "не удалось распаковать %s: %v",
		"sdk.error.unsafePath":       "небезопасный путь в архиве: %q",
		"sdk.error.tooBig":           "архив превышает лимит размера",
		"sdk.error.path":             "не удалось обновить пользовательский PATH: %s",
		"sdk.error.pathAfterInstall": "Go SDK установлен в %s, но обновить пользовательский PATH не удалось (добавьте %s вручную): %v",
		"sdk.warn.backupCleanup":     "предупреждение: не удалось удалить старую копию Go SDK %s: %v",
		"web.error.tooLarge":         "тело запроса слишком велико",
		"setupgo.found":              "Go SDK уже установлен: %s (%s, источник: %s). Используйте --force для переустановки.",
		"setupgo.confirm":            "Установить Go SDK %s в %s? [y/N]: ",
		"setupgo.cancelled":          "Отменено.",
		"setupgo.needYes":            "нужно подтверждение: запустите в терминале или укажите --yes",
		"setupgo.installed":          "Go SDK установлен: %s (%s)",
		"setupgo.verifying":          "Версия установленного бинарника: %s",
		"setupgo.verifyFailed":       "установленный бинарник не сообщил версию: %s",
		"setupgo.pathAdded":          "Добавлено в пользовательский PATH: %s (перезапустите терминал)",
		"setupgo.pathInstruction":    "Добавьте в PATH: %s",
		"setupgo.pathSkipped":        "PATH не изменялся (--no-path).",
		"setupgo.usage":              "использование: ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]",
		"setupgo.unsuitable":         "Go SDK %s старше требуемого Go >= %s; устанавливается нужная версия в %s",
		"doctor.title":               "Диагностика АРЭС",
		"doctor.ok":                  "OK",
		"doctor.problem":             "ПРОБЛЕМА",
		"doctor.goSdk":               "Go SDK",
		"doctor.goFound":             "найден: %s (%s, источник: %s)",
		"doctor.goMissing":           "не найден (для самоэволюции нужен Go >= %s) — выполните: ares setup-go",
		"doctor.goUnsuitable":        "найден %s, но требуется Go >= %s (SDK ставится в ~/.ares/go) — выполните: ares setup-go",
		"doctor.goRequired":          "требуется Go >= %s; SDK ставится в %s",
		"doctor.goMissingNoReq":      "не найден (для самоэволюции нужен Go SDK) — выполните: ares setup-go",
		"doctor.goUnsuitableNoReq":   "найден %s, но требуется подходящий Go SDK (SDK ставится в ~/.ares/go) — выполните: ares setup-go",
		"doctor.goRequiredNoReq":     "SDK ставится в %s",
		"doctor.sources":             "Исходники: %s — %s",
		"doctor.sourcesFound":        "найдены (готовы к эволюции)",
		"doctor.sourcesMissing":      "не найдены — выполните: ares setup-src",
		"doctor.gitFound":            "git найден: %s (%s)",
		"doctor.gitMissing":          "git не найден в PATH (нужен для самообновления/self_commit)",
		"doctor.config":              "Конфиг: провайдер=%s модель=%s base_url=%s API-ключ=%s reasoning_effort=%s язык=%s",
		"doctor.keySet":              "задан",
		"doctor.keyUnset":            "не задан",
		"doctor.effortUnset":         "не задан",
		"doctor.roles":               "Роли: основная=%s, всего=%d, источник=%s",
		"doctor.rolesError":          "Ошибка конфигурации ролей: %s",
		"doctor.workspace":           "Workspace: %s",
		"doctor.dataDir":             "Каталог данных: %s (%s)",
		"doctor.settingsDir":         "Каталог настроек: %s",
		"doctor.settingsDB":          "База настроек: %s",
		"doctor.knowledgeDir":        "Хранилище знаний: %s (%s)",
		"doctor.exists":              "есть",
		"doctor.missing":             "нет",
		"doctor.integrations":        "Интеграционных тулов: %d",
		"doctor.version":             "Версия: %s (коммит %s, репозиторий %s, upstream %s)",
		"doctor.issues":              "Проблемы:",
		"doctor.hints":               "Подсказки:",
		"doctor.hint.setupGo":        "Выполните `ares setup-go`, чтобы скачать нужный Go SDK в ~/.ares/go.",
		"doctor.hint.setupSrc":       "Выполните `ares setup-src`, чтобы скачать исходники АРЭС в ~/.ares/src.",
		"doctor.error.json":          "doctor: %s",

		// go_sdk tool
		"go_sdk.error.action":   `go_sdk: action должен быть "status" или "install"`,
		"go_sdk.error.reviewer": `go_sdk: роль reviewer может использовать только действие "status"`,
		"go_sdk.already":        "Go SDK уже доступен: %s (%s)",
		"go_sdk.installed":      "Go SDK установлен: %s (%s)",

		// TUI
		"tui.welcome":                   "АРЭС TUI · роль: %s · workspace: %s · сессия: %s",
		"tui.noSession":                 "(новая сессия — создастся при первом сообщении; /help — команды)",
		"tui.prompt":                    "вы> ",
		"tui.thinking":                  "… выполняется, подождите",
		"tui.goodbye":                   "До встречи.",
		"tui.help":                      "Команды:\n  /help                 эта справка\n  /new                  новая сессия\n  /sessions [--workspace <dir>] [--project <имя>] [--task <запрос>]\n                        список или поиск сессий\n  /use <id>             переключиться на сессию\n  /fork                 ответвить сессию от сообщения пользователя (полноэкранный TUI)\n  /clone                клонировать текущую сессию\n  /compact [текст]      сжать старый контекст в сводку\n  /knowledge [запрос]   список или поиск по знаниям\n  /projects             список проектов\n  /project [имя|none]   привязать или отвязать проект сессии\n  /workspace [add|rm <dir>]  показать или изменить workspaces сессии\n  /favorite [add|rm <dir>]   список или правка избранных каталогов\n  /task <source> <ref> [заголовок...]  привязать задачу-трекер (/task none — отвязать)\n  /quit                 выход (также Ctrl+C / Ctrl+D)",
		"tui.unknownCommand":            "Неизвестная команда: /%s (см. /help)",
		"tui.template.empty":            "/%s: шаблон раскрылся в пустое сообщение",
		"tui.sessionCreated":            "Сессия %s — %s (задача %s)",
		"tui.sessionLoaded":             "Выбрана сессия %s — %s",
		"tui.sessionForked":             "Сессия ответвлена: %s — %s",
		"tui.sessionCloned":             "Сессия клонирована: %s — %s",
		"tui.sessionNotFound":           "Сессия %q не найдена или не является сессией роли %s",
		"tui.sessionUsage":              "использование: /use <id-сессии>",
		"tui.sessionsHeader":            "Сессии (%d):",
		"tui.sessionsEmpty":             "Сессий пока нет.",
		"tui.knowledgeEmpty":            "Хранилище знаний пусто.",
		"tui.knowledgeNothing":          "Ничего не найдено.",
		"tui.knowledgeHeader":           "Знания (%d):",
		"tui.projectsEmpty":             "Проекты не зарегистрированы.",
		"tui.projectsHeader":            "Проекты (%d):",
		"tui.sessionsNotFound":          "Нет сессий по фильтру.",
		"tui.sessions.usage":            "использование: /sessions [--workspace <dir>] [--project <имя>] [--task <запрос>]",
		"tui.sessions.error.flag":       "неизвестный аргумент %q (%s)",
		"tui.sessions.error.value":      "нужно значение для %q (%s)",
		"tui.field.none":                "—",
		"tui.project.noSession":         "Нет активной сессии",
		"tui.project.usage":             "использование: /project [имя|none]",
		"tui.project.selected":          "Проект сессии: %s",
		"tui.project.detached":          "Проект сессии отвязан",
		"tui.project.none":              "(нет)",
		"tui.project.detachDesc":        "отвязать проект",
		"tui.workspace.noSession":       "Нет активной сессии",
		"tui.workspace.usage":           "использование: /workspace [add <dir> | rm <dir>]",
		"tui.workspace.explicitHeader":  "Workspaces сессии (%d):",
		"tui.workspace.effectiveHeader": "Эффективные workspaces (%d):",
		"tui.workspace.added":           "Workspace добавлен: %s",
		"tui.workspace.removed":         "Workspace удалён: %s",
		"tui.workspace.notAttached":     "Workspace не был привязан: %s",
		"tui.favorite.usage":            "использование: /favorite [add <dir> | rm <dir>]",
		"tui.favorite.empty":            "Каталогов в избранном нет.",
		"tui.favorite.header":           "Избранное (%d):",
		"tui.favorite.added":            "Избранное добавлено: %s",
		"tui.favorite.removed":          "Избранное удалено: %s",
		"tui.favorite.notFound":         "каталог %q не в избранном",
		"tui.task.noSession":            "Нет активной сессии",
		"tui.task.usage":                "использование: /task <source> <ref> [заголовок...] | /task none",
		"tui.task.linked":               "Задача-трекер привязана: %s:%s — %s",
		"tui.task.detached":             "Задача-трекер отвязана",
		"tui.usageSummary":              "Итог: вызовов=%d prompt=%d completion=%d reasoning=%d total=%d время=%.1fс · модели: %s",
		"tui.error":                     "Ошибка: %s",
		"tui.toolStart":                 "%s → %s %s",
		"tui.toolResult":                "  %s ↳ %s",
		"tui.subagentStart":             "%s ⇢ delegate → %s: %s (сессия %s)",
		"tui.subagentEndDone":           "%s ⇠ %s: готово (сессия %s)",
		"tui.subagentEndLimit":          "%s ⇠ %s: остановлен по лимиту шагов (сессия %s)",
		"tui.subagentEndError":          "%s ⇠ %s: ошибка: %s (сессия %s)",
		"tui.doneFinal":                 "%s [готово: финальный ответ, шагов: %d]",
		"tui.doneLimit":                 "%s [готово: достигнут лимит шагов, шагов: %d]",
		"tui.eventError":                "%s Ошибка: %s",
		"tui.unknownError":              "неизвестно",
		// Полноэкранный TUI (этап 2a)
		"tui.fs.header":             "АРЭС v%s · %s · workspace: %s · сессия: %s",
		"tui.fs.noSession":          "новая",
		"tui.fs.hint":               "Enter — отправить · Shift+Enter — перенос · Ctrl+Enter — режим очередь/дополнение · Tab — дополнить · PgUp/PgDn — скролл · Ctrl+C — отмена/очистка/выход · Ctrl+D — выход",
		"tui.fs.hintRunning":        "… выполняется · Enter — в очередь/дополнение · Ctrl+Enter — режим · Esc/Ctrl+C — отменить · PgUp/PgDn — скролл",
		"tui.fs.busy":               "идёт ход — Esc/Ctrl+C для отмены",
		"tui.help.title":            "Команды:",
		"tui.help.keys":             "Клавиши: Enter — отправить · Shift+Enter/Ctrl+J — перенос · Ctrl+Enter — переключить режим очередь/дополнение · Tab — дополнить · Esc — закрыть/отменить · PgUp/PgDn — скролл · Ctrl+A/E — начало/конец текста · Ctrl+U/K/W — очистить/удалить · Ctrl+L — перерисовать · Ctrl+C — отмена/очистка/выход · Ctrl+D — выход",
		"tui.queue.modeQueue":       "режим: в очередь",
		"tui.queue.modeSteer":       "режим: дополнение агенту",
		"tui.queue.queued":          "в очереди: %d",
		"tui.queue.sentSteer":       "дополнение отправлено агенту",
		"tui.cmd.help.desc":         "эта справка",
		"tui.cmd.new.desc":          "новая сессия",
		"tui.cmd.sessions.desc":     "список или поиск сессий",
		"tui.cmd.use.desc":          "переключиться на сессию",
		"tui.cmd.fork.desc":         "ответвить сессию от сообщения пользователя",
		"tui.cmd.clone.desc":        "клонировать текущую сессию",
		"tui.cmd.compact.desc":      "сжать старый контекст в сводку",
		"tui.cmd.knowledge.desc":    "список или поиск по знаниям",
		"tui.cmd.projects.desc":     "список проектов",
		"tui.cmd.project.desc":      "привязать или отвязать проект сессии",
		"tui.cmd.workspace.desc":    "показать или изменить workspaces сессии",
		"tui.cmd.favorite.desc":     "список или правка избранных каталогов",
		"tui.cmd.task.desc":         "привязать задачу-трекер к сессии",
		"tui.cmd.quit.desc":         "выход",
		"tui.status.sessionCreated": "сессия создана",
		"tui.status.sessionLoaded":  "сессия загружена",
		"tui.status.sessionForked":  "сессия ответвлена",
		"tui.status.sessionCloned":  "сессия клонирована",
		"tui.status.newSession":     "новая сессия",
		"tui.status.turnCancelled":  "ход отменён",
		"tui.fork.noSession":        "Нет активной сессии для ответвления",
		"tui.fork.noMessages":       "Нет сообщений пользователя для ответвления",
		"tui.fork.fullscreenOnly":   "/fork доступна только в полноэкранном TUI",
		"tui.clone.noSession":       "Нет активной сессии для клонирования",
		"tui.compact.noSession":     "Нет активной сессии для сжатия",
		"tui.compact.done":          "Контекст сжат: токенов %d → %d · сохранено %d · удалено %d",
		// Модальные диалоги полноэкранного TUI (этап 2b)
		"tui.dlg.help.title":           "Справка",
		"tui.dlg.sessions.title":       "Сессии",
		"tui.dlg.use.title":            "Выбор сессии",
		"tui.dlg.fork.title":           "Ответвить от сообщения",
		"tui.dlg.knowledge.title":      "Знания",
		"tui.dlg.note.title":           "Заметка",
		"tui.dlg.projects.title":       "Проекты",
		"tui.dlg.project.title":        "Проект",
		"tui.dlg.project.select.title": "Выбор проекта",
		"tui.dlg.workspace.title":      "Workspaces",
		"tui.dlg.favorite.title":       "Избранное",
		"tui.dlg.confirm.title":        "Подтверждение",
		"tui.dlg.confirm.quit.title":   "Выход",
		"tui.dlg.filter":               "Фильтр: ",
		"tui.dlg.empty":                "ничего не найдено",
		"tui.dlg.yes":                  "Да",
		"tui.dlg.no":                   "Нет",
		"tui.dlg.hint.select":          "↑↓ выбрать · Enter подтвердить · Esc отмена",
		"tui.dlg.hint.confirm":         "←/→ или Tab · Enter подтвердить · y/n · Esc отмена",
		"tui.dlg.hint.info":            "↑↓ PgUp/PgDn прокрутка · Enter/Esc закрыть",
		"tui.dlg.question.newSession":  "Начать новую сессию?",
		"tui.dlg.question.quit":        "Выйти из АРЭС?",

		// Web
		"cli.web.url":                 "Веб-интерфейс АРЭС: %s (Ctrl+C — остановить)",
		"cli.web.stopped":             "Веб-сервер остановлен.",
		"cli.error.port":              "некорректный порт %q",
		"web.error.notFound":          "не найдено",
		"web.error.methodNotAllowed":  "метод не поддерживается",
		"web.error.badJSON":           "некорректный JSON: %s",
		"web.error.textRequired":      "требуется text",
		"web.error.sessionNotFound":   "сессия не найдена",
		"web.error.sessionRole":       "роль сессии %q не совпадает с основной ролью %q",
		"web.error.sessionIDRequired": "требуется session_id",
		"web.error.noteNotFound":      "заметка не найдена",
		"web.error.internal":          "внутренняя ошибка: %s",
		"web.error.listen":            "не удалось занять %s: %s",
		"web.ui.title":                "АРЭС — веб-чат",
		"trial.usage": `использование: ares trial <команда> [--json]

Команды:
  status [--json]                        состояние пробного запуска (фаза, PID, проверки)
  build [--json]                         собрать bin/ares-trial и проверить его (--version, doctor --json)
  start [-- <аргументы...>] [--json]     запустить bin/ares-trial отдельным процессом (по умолчанию tui)
  rollback [--json]                      остановить тестовый процесс и удалить тестовый бинарник

Флаги:
  --json                                 машиночитаемый вывод (JSON)
  --help, -h                             эта справка

Рабочий бинарник не изменяется; создаётся и удаляется только тестовая сборка bin/ares-trial.

Примеры:
  ares trial status
  ares trial build --json
  ares trial start -- tui
  ares trial rollback`,
		"trial.title.status":              "Пробный запуск ARES: состояние",
		"trial.title.build":               "Пробный запуск ARES: сборка",
		"trial.title.start":               "Пробный запуск ARES: запуск",
		"trial.title.rollback":            "Пробный запуск ARES: откат",
		"trial.result.ok":                 "Результат: OK",
		"trial.result.fail":               "Результат: ОШИБКА",
		"trial.phase.none":                "нет",
		"trial.phase.built":               "собрана",
		"trial.phase.running":             "запущена",
		"trial.phase.failed":              "ошибка",
		"trial.phase.rolled_back":         "откачена",
		"trial.field.phase":               "Фаза: %s",
		"trial.field.trial_path":          "Тестовый бинарник: %s",
		"trial.field.production_path":     "Рабочий бинарник: %s",
		"trial.field.trial_exists":        "Тестовый бинарник на диске: %s",
		"trial.field.production_exists":   "Рабочий бинарник на диске: %s",
		"trial.field.running_from":        "Текущий процесс запущен из: %s",
		"trial.field.version":             "Версия: %s",
		"trial.field.commit":              "Коммит: %s",
		"trial.field.branch":              "Ветка: %s",
		"trial.field.args":                "Аргументы: %s",
		"trial.field.pid":                 "PID: %d (%s)",
		"trial.field.built_at":            "Собрано: %s",
		"trial.field.started_at":          "Запущено: %s",
		"trial.field.verified_at":         "Проверено: %s",
		"trial.field.rolled_back_at":      "Откат выполнен: %s",
		"trial.field.error":               "Ошибка: %s",
		"trial.pid.alive":                 "жив",
		"trial.pid.dead":                  "не запущен",
		"trial.running_from.trial":        "тестовый бинарник",
		"trial.running_from.production":   "рабочий бинарник",
		"trial.running_from.other":        "другой бинарник",
		"trial.bool.yes":                  "да",
		"trial.bool.no":                   "нет",
		"trial.checks.header":             "Проверки:",
		"trial.check.ok":                  "[OK] %s",
		"trial.check.fail":                "[FAIL] %s",
		"trial.check.build":               "сборка",
		"trial.check.version":             "проверка версии (--version)",
		"trial.check.doctor":              "проверка doctor --json",
		"trial.check.launch":              "запуск процесса",
		"trial.notes.header":              "Заметки:",
		"trial.note.stopped_running":      "Запущенный тестовый процесс остановлен перед пересборкой.",
		"trial.note.stop_failed":          "Не удалось остановить запущенный тестовый процесс; пересборка может не удаться, так как бинарник занят.",
		"trial.note.kill_ignored":         "Тестовый процесс уже не был запущен.",
		"trial.note.trial_removed":        "Тестовый бинарник удалён.",
		"trial.note.trial_absent":         "Тестового бинарника для удаления нет.",
		"trial.note.auto_rollback":        "Автооткат: тестовый бинарник удалён.",
		"trial.note.production_untouched": "Рабочий бинарник не затронут.",
		"trial.note.start_verify":         "Проверьте новое окно консоли: там работает тестовая версия ARES.",
		"trial.note.start_rollback":       "Чтобы остановить её и удалить тестовую сборку, выполните: ares trial rollback",
	},
}
