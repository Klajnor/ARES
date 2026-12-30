# Architecture reference (developer)

Navigation: [Documentation index](../README.md) · [Agent core](agent.md) · [Testing](testing.md) · User guide: [English](../en/tui.md) / [Русский](../ru/tui.md)

Detailed stack, commands, file-by-file layout and runtime infrastructure. Key rules and decisions live in the root `AGENTS.md`; the full test inventory is in [testing.md](testing.md).

## Stack and commands
- Go 1.27, `go.mod`: `module ares`. Invariant: a portable single Go binary — no cgo, no runtime dependencies
  on the user machine (standard library plus the pure-Go SQLite driver; no external DLLs/services). The only
  third-party Go module is `modernc.org/sqlite` (pure Go, no cgo) plus its indirect deps in
  `go.mod`/`go.sum`; Go modules are downloaded into the module cache at build time (a first build needs the
  network or a populated cache), never at runtime.
- On this machine Go lives in `C:\Program Files\Go\bin` (not always in PATH):
  `$env:Path = "C:\Program Files\Go\bin;$env:Path"`.
- `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt -w .`.
  `.gitattributes` pins `*.go text eol=lf`. CI (`.github/workflows/ci.yml`): `test-ubuntu` runs Build, Vet,
  `Gofmt` (`gofmt -l .` recursively checks every `.go` file in the checkout working tree — `gofmt` does not
  skip dot-directories, but `.git` is not checked out there, so all tracked `.go` files are checked; empty
  output means formatting is clean) and Test; `test-windows` runs Build, Vet, Test
  (both with `CGO_ENABLED=0`); `test-race` on `ubuntu-latest` builds with `CGO_ENABLED=0` and runs
  `go test -race -count=1 ./...` with `CGO_ENABLED=1` (`-race` needs cgo; not run locally on Windows).
  Single test: `go test ./internal/... -run TestName`.
  Interactive TUI: `ares` or `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]`
  (fullscreen on a real terminal, line-based otherwise; `--line` / `ARES_TUI=line` force the line mode).
  Web UI: `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]...` (default `http://127.0.0.1:5887`).
  Diagnostics: `ares doctor [--json]`; rebuild prep: `ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]`
  (Go SDK into `~/.ares/go`, version from `go.mod`) and `ares setup-src [--dir <dir>]` (ARES sources into `~/.ares/src`).
  Run: `go run ./cmd/ares run "<task>" [--session <id> | --continue | --fork <session-id> | --no-session] [--name <title>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic] [--task-file <path>] [--project <name>]... [--image <path>]... [--mode text|json]` (value flags accept `--flag value` and `--flag=value`; exactly one positional `-` and no `--task-file` → `ares run -` reads the task from stdin via `readTaskFromStdin`, trimmed, max 16 MiB (`cli.error.stdinTooLarge` / `cli.error.stdinRead`), empty stdin → `cli.error.taskRequired`; `--continue` continues the most recently updated primary-capable session (`IsPrimaryRole`) and errors when none exists; `--fork <session-id>` clones a primary-capable session via `CloneSession` (the clone keeps the source's role) and runs in the clone with a new task, unknown/subagent-only role → error; `--name <title>` sets the title of a new session/clone and its task (trim, `security.Redact`, 200 runes); `--no-session` runs ephemerally via `RunOptions.Ephemeral` (no session/task/messages/usage written; text banner shows `-` for id/title and no usage summary; JSON emits a `session` header with empty id/title/timestamp); conflicts: `--continue`/`--fork`/`--name` vs `--session`, `--fork` and `--name` vs `--continue`, `--no-session` vs `--session`/`--continue`/`--fork`/`--name`, `--name` + `--fork` allowed; `--mode json` writes a JSONL event stream to stdout: a `session` header line, agent events, and an `error` line on failure; the setup wizard goes to stderr).
  RPC: `ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>] [--provider openai|anthropic]` — long-lived JSONL on stdin/stdout: requests `{id?, type, message?, title?, model?, provider?, base_url?, level?, instructions?, session_id?, entry_id?}` with `type` = `prompt` | `abort` | `get_state` | `new_session` | `set_model` | `set_thinking_level` | `compact` | `get_messages` | `clone` | `fork` | `shutdown`; replies `{id?, type:"response", command, success, data?, error?}` plus agent events as separate JSON lines; a new `AgentSystem` is built for every `prompt` (so `set_model`/`set_thinking_level` apply from the next turn); `get_state` data includes `reasoning_effort`; while a prompt turn streams, `prompt`/`set_model`/`set_thinking_level`/`compact`/`clone`/`fork` reply `busy` and `get_state`/`get_messages` are allowed; `shutdown` ends the process. One input line is capped at 16 MiB (`maxRPCLineBytes`): `readRPCLine` drains an over-long line without buffering it in full, writes an error response (`cli.error.rpcLineTooLarge`) and keeps reading from the next line.
  Projects: `ares projects add <name> [--path <dir>]... [--workspace <name>]... [--description <text>]`, `ares projects list [--json]`, `ares projects show <name>`, `ares projects rename <old> <new>`, `ares projects remove <name>` (names are human-readable and matched case-insensitively; `--workspace` attaches named workspaces whose paths become project paths, workspaces only is allowed; `list`/`show` display workspaces; `list`/`show` mark archived projects `(archived)` via `projects.archivedTag`; `remove` refuses a project used by any session or task with `storage.project.inUse`; project JSON keeps `archived`).
  Sessions CLI (`internal/cli/sessions.go`): `ares sessions attach <id>` takes repeatable `--project <name>`... (additive: existing session project links are kept, new names appended, duplicates ignored; all names validated atomically before any change — unknown → `projects.notFound`, archived unless already linked → `storage.project.archived`) and repeatable `--workspace-name <name>`... (additive; unknown → `storage.workspace.notFound`, archived unless already linked → `storage.workspace.archived`), alongside `--workspace`/`--favorite` (attaches a favorite directory as a raw session workspace, detached with `detach --workspace`)/`--task-source`/`--task-ref`/`--task-title`/`--task-desc`; `detach` accepts only `--workspace`/`--project`/`--task` (without names it detaches all project links / the task link); `list --json`/`show --json` session views carry `projects` and `workspace_names` next to the legacy `project` mirror, `workspaces`, `effective_projects`/`effective_workspaces`; text output prints joined projects and a `workspace names:` line in `show`.
  Connection wizard: `go run ./cmd/ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K] [--reasoning-effort minimal|low|medium|high|xhigh|max] [--lang en|ru] [--yes]` (writes settings to the SQLite DB `~/.ares/ares.db`, prints its path; `.env` is no longer created/updated).
  Roles: `ares roles [--json]`. Version: `ares version` / `--version`. Help: `--help`.
  Agent tools (for self-setup): `evolution_setup({action:"status"|"install", component?})` (ARES sources + Go SDK),
  `go_sdk({action:"status"|"install", version?})` (Go SDK only), plus `doctor`/`setup-go`/`setup-src` for humans.
  Build with provenance: `powershell -File scripts/build.ps1` → `bin/ares.exe` (Version from
  `git describe --tags --always`, so the released tags `v0.0.0.N` supply the version). Before `go build`
  the script runs `go run ./scripts/winres` (writes the gitignored `cmd/ares/rsrc_windows_<arch>.syso`),
  so the version also lands in the exe's Windows VERSIONINFO resource and is visible in the file
  properties (Explorer → Details → `FileVersion`/`ProductVersion`); after the build it prints
  `(Get-Item bin\ares.exe).VersionInfo.FileVersion` (plus `ProductVersion`/`FileDescription`).
- Plain `go build ./...` works without ldflags: buildinfo derives Repository/Upstream/Version/Commit
  from git (remotes `origin`/`upstream`, `git describe --tags --always`, `git rev-parse --short HEAD`) and env.

## Layout
- `cmd/ares/main.go` — entry point; imports `_ "ares/integrations"` (all integration files compile into the binary).
- `internal/cli/` — CLI: no-arg TUI, `tui`, `run` (incl. `--mode text|json`; `json` writes a JSONL event stream via `modes.go`; new flags `--continue`, `--name <title>`, `--fork <session-id>`, `--no-session`: value flags parse both `--flag value` and `--flag=value`; conflict checks (in order `cli.error.conflict` — `--continue`+`--session`, `--fork`+`--session`/`--continue`, `--name`+`--session`/`--continue`, `--no-session`+`--session`/`--continue`/`--fork`/`--name`; `--name`+`--fork` allowed) run before `--name` value validation (e.g. `--name "" --session x` reports the conflict); `--name` requires a non-empty trimmed value and sets `fsutil.CutRunes(security.Redact(name), 200)` as the title of a new session/clone and its task; `--continue` picks the first session where `rt.Roles.IsPrimaryRole(sess.Role)` in `ListSessions()` (error `cli.error.continueNone` when none; no new task; the session runs under its own saved role); `--fork` reads/validates the task text and `--task-file` before cloning (a missing/unreadable task file fails before cloning; an empty resulting task text, e.g. an empty task file without a positional clarification, → `cli.error.taskRequired`; no clone session created either way), validates the source (`GetSession`: missing → `cli.error.sessionNotFound`, not primary-capable per `IsPrimaryRole` → `cli.error.sessionRole`), rejects an empty primary-capable session (`GetBranchEntries` len 0 → `cli.error.emptySession`), then runs in `CloneSession(forkID, nameTitle)` with a new task (`--project` is attached to the clone's task); `--no-session` rejects empty/whitespace task text (including an empty `--task-file`) with `cli.error.taskRequired`, skips `PrepareRun` (in-memory `&storage.Session{Role: rt.Primary}`, input = task text), passes `RunOptions{Ephemeral: noSessionFlag}`, the text banner prints `-` for the session id and title and the usage summary is skipped (`!noSessionFlag`), and the JSON `session` header has empty id/title/timestamp/role = primary); `--image <path>` (repeatable, `--image=<path>` too): each file is loaded via `llm.ImageFromFile` (error → `cli.error.imageLoad` with the path and the redacted error; empty value → `cli.error.flagValue` naming `--image`), more than `llm.MaxImagesPerMessage` (4) → `cli.error.imageTooMany`, and the images are passed as `RunOptions{Images: images}` together with `Ephemeral` (works with `--no-session`); `rpc` (`--session` must be primary-capable per `IsPrimaryRole` — such a session runs under its own saved role; JSONL commands `prompt`/`abort`/`get_state`/`new_session`/`set_model`/`set_thinking_level`/`compact`/`get_messages`/`clone`/`fork`/`shutdown` via `rpc.go`; request fields `id?`, `type`, `message?`, `title?`, `model?`, `provider?` (`*string`), `base_url?` (`*string`), `level?`, `instructions?`, `session_id?`, `entry_id?`; `rpcServer` keeps `sessionID`/`streaming`/`cancel`/`turnDone` under `mu`; `handlePrompt` builds `rt.NewAgentSystem` per prompt so `set_model`/`set_thinking_level` apply from the next turn; `handleSetModel`: required trimmed `model`, optional `provider` must be `openai`|`anthropic` (trimmed/lowercased; empty present value invalid), optional `base_url` (`*string`) — empty string deletes `ARES_BASE_URL`, otherwise `validBaseURL` (http/https + non-empty host, trimmed, trailing `/` stripped); validates → `busy` check → `PersistSettings(updates, deletes)` → resolves `provider`/`baseURL` from `s.rt.Roles.PrimaryRole()` (fallback `cfg.Provider`/`cfg.BaseURL` when nil; provider default base URL and role-level env/`agents.json`/`roles.json` base URL respected) with `model` = requested trimmed model → optional `AddModelChange(sid, provider, model, baseURL)` on the current session → response `{provider, model, base_url (security.MaskURL), session_entry}`; if `AddModelChange` fails after `PersistSettings`, responds `success:false` with redacted error and the global settings stay saved (no rollback); `handleSetThinkingLevel`: level trimmed/lowercased `minimal|low|medium|high|xhigh|max` sets `ARES_REASONING_EFFORT`, `off|none|unset|""` (or omitted) deletes it, else `rpc.error.level`; same busy/persist/`AddThinkingLevelChange` flow (entry write failure same as `set_model`); response `{level (normalized, "" when unset), session_entry}`; `handleCompact`: requires current session (`rpc.error.noSession`), busy check, fresh AgentSystem, synchronous `CompactSession(ctx, sid, trimmed instructions)`, response `{summary, tokens_before, tokens_after, removed_messages, kept_messages, first_kept_id}`; `handleGetMessages`: current or explicit `session_id` (unknown → `cli.error.sessionNotFound`, nil → `[]`), response `{session_id, messages}` (`Storage.GetMessages`), no busy check; `handleClone`: requires session, busy check, prechecks `GetBranchEntries` (empty branch → `rpc.error.emptySession`), `CloneSession(sid, "")`, sets new current session, response `{session_id, title}`; `handleFork`: requires session, non-empty trimmed `entry_id` (`rpc.error.entryRequired`), busy check, prechecks `GetBranchEntries` (empty branch → `rpc.error.emptySession`; `entry_id` not on the active branch → `rpc.error.entryNotFound`, localized, no raw storage error), `ForkSession(sid, entryID, "")`, sets new current session, response `{session_id, title}`; `state()` includes model/provider/reasoning_effort from the current session's role when it is primary-capable (else the primary role); busy: `prompt`/`set_model`/`set_thinking_level`/`compact`/`clone`/`fork` reply `busy` while `streaming`, `get_state`/`get_messages` are allowed; error texts localized `rpc.error.*`/`cli.error.conflict`/`cli.error.continueNone`/`cli.error.emptySession`, redacted), `web`, `doctor`, `setup-go`, `setup-src`, `setup`, `roles`, `projects`, `sessions` (`list [--workspace <dir>] [--project <name>] [--task <query>] [--json]`, `show <id> [--json]`, `attach <id> [--workspace <dir>]... [--favorite <dir>]... [--project <name>]... [--workspace-name <name>]... [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]]` (`--project`/`--workspace-name` repeatable and additive; `--favorite` attaches a favorite dir as a raw session workspace), `detach <id> [--workspace <dir>]... [--project] [--task]`), `favorites` (`add|remove|list [--json]`), `eval` (`eval.go`/`eval_scenarios.go`: built-in code/review scenarios, isolated temp `storage.New`/workspaces inside `ares-eval-*`, `RunOptions.RootDir` override, `app.Options.DisableMCP`, tool filter (`self_config`/`shell_exec`/`go_sdk`/`evolution_setup`/`self_trial`/`web_fetch`/`mcp_*`), delegation off in the roles copy, real `go test` verifier written after the model turn, JSON report/`--out`/`--max-cost-usd`; details in `cli-rpc.md`), `version`, `--help`.
- `internal/cli/` runtime lifecycle: `buildRuntime` (`modes.go`) prints `rt.Warnings` to `p.Stderr` and
  closes `rt` if applying `--model`/`--provider` overrides fails; `run` and `rpc` call `defer rt.Close()`;
  `web` (`stage2.go`) prints `rt.Warnings` to stderr and calls `defer rt.Close()`; TUI
  (`internal/interfaces/tui/tui.go`) prints `rt.Warnings` to `errOut` and calls `defer rt.Close()`.
  TUI startup/restart in `stage2.go`: `runTUI` calls `startupCleanup(rootDir)` (best-effort
  `trial.Cleanup`, removing stale trial binary/state of finished phases) before `tui.Run(opts)` and wraps its
  result with `finishTUI(code)`: `finishTUI` consumes a pending `tui.ConsumeRestart()` request (after the TUI
  returned and the terminal is restored), launches it through injectable `restartLaunch` (default
  `restart.Launch`) and returns 0; no request → original exit code; launch failure → localized
  `cli.error.restart` (redacted error) and exit 1. Tests: `internal/cli/restart_test.go`
  (`TestFinishTUILaunchesRestart` — no request keeps code, pending request launches and returns 0, launch
  error prints error and returns 1; `TestStartupCleanupRemovesAcceptedAndKeepsRunning` — `accepted` trial
  binary + state removed, `running` kept).
- CLI extra flags: `--tools <list>`, `--session-dir <dir>` and `--models <list>` are parsed for
  `run`/`rpc`/`tui`/`web` (`parseToolsList` in `modes.go`: split by `,`, trim, drop duplicates, empty
  value/item → `cli.error.flagValue`; `--models` uses `parseModelsList`: split by `,`, trim, empty
  value/item → `cli.error.flagValue` naming `--models`, then `config.ParseScopedModels` — case-insensitive
  dedupe keeping the first spelling; `--flag value` and `--flag=value` both accepted; empty `--session-dir` →
  `cli.error.flagValue`), plus `--resume` for `tui`; values go to
  `app.Options.Tools`/`SessionsDir`/`ScopedModels` (TUI `Options.Resume/Tools/SessionsDir/ScopedModels`);
  usage and `cli.help` list the new flags. `ares sessions`/`projects`/`favorites` take no `--session-dir` and
  keep the default `<dataDir>/sessions`. Tests: `internal/storage/sessionsdir_test.go`
  (`TestNewWithSessionsDir`), `internal/app/toolfilter_test.go` (`TestRuntimeToolFilter` — exact listed set
  and listed order with a fake `mcp_a_b` tool, non-builtin only when listed, worker still sees `mcp_a_b`,
  `TestRuntimeToolFilterPersistsAfterPersistSettings`, `TestRuntimeSessionsDir`,
  `TestUsageStatsToolUsesSessionsDir`), `internal/cli/extraflags_test.go`
  (`TestRunExtraFlagsToolsAndSessionDir`, `TestRunExtraFlagsToolsErrors`, `TestParseWebArgsExtraFlags`,
  `TestRPCExtraFlagsToolsAndSessionDir`, `TestTUIExtraFlagsErrors`), scoped models
  (`internal/providers/scope_test.go` `TestInScope`/`TestFilterModels`/`TestSortModelsByID`, `internal/config/config_test.go`
  `TestParseScopedModels`/`TestLoadConfigScopedModels`, `internal/app/scoped_models_test.go`
  `TestRuntimeScopedModelsOverrideAndEnv`/`TestRuntimeScopedModelsPersistSettings`,
  `internal/cli/scoped_test.go` `TestParseModelsList`/`TestRunScopedModelsFlag`/
  `TestRunScopedModelsFlagErrors`/`TestParseWebArgsScopedModels`/`TestRPCExtraFlagsScopedModels`/
  `TestTUIExtraFlagsScopedModelsErrors`, `internal/interfaces/tui/scoped_models_test.go`
  `TestScopedModelPicker`/`TestScopedLoginModelList`/`TestScopedExplicitModelArgStillAllowed`, web
  `TestSettingsScopedModels`),
  `internal/interfaces/tui/resume_flag_test.go` (fullscreen picker opens/esc/no sessions, line list/no sessions).
- CLI `ares update [--check] [--yes]`: `internal/cli/update.go` (`runUpdate`; `-h`/`--help` prints the main
  help, unknown arg → error with `cli.update.usage`; calls `updater.CleanupOldBackups()` first; resolves
  repo/version with a 15 s context; dev/unparseable version → `update.devVersion` exit 0; empty repo →
  `update.noRepo` exit 1; `updater.CheckNow` with 15 s timeout — error → `update.failed` exit 1; nil → 
  `update.upToDate` exit 0; `--check` → `update.availableLine` exit 0; without `--yes` non-terminal stdin →
  `update.confirmNeeded` exit 1, terminal `[y/N]` prompt (`y`/`yes`/`д`/`да`) else `MarkSkipped` +
  `update.canceled` exit 0; install with a 5 min timeout through the injectable var `updateInstall`
  (`updater.Install(ctx, u, nil, nil)`) → `update.done` exit 0 or `update.failed` (redacted/masked) exit 1),
  dispatched in `cli.go` (`case "update"`). Tests: `internal/cli/update_test.go`
  (`TestUpdateCheckNewer`, `TestUpdateCheckUpToDate`, `TestUpdateYesInstallsVerified`,
  `TestUpdateNonTerminalNeedsYes`, `TestUpdateBadChecksumFails`, `TestUpdateDevVersion`,
  `TestUpdateUnknownFlag`).
- `internal/app/` — shared runtime assembly for CLI/TUI/web: config/roles/tools/store, workspace/projects
  resolution, `Options.Tools`/`Options.SessionsDir`: `normalizeToolFilter` (trim, drop empties/duplicates) and
  `applyToolFilter` after `roles.Load` (and re-applied in `PersistSettings` via `Runtime.ToolFilter`):
  primary role only, listed names in order with `ToolsWildcard=false`; `delegate` in the list keeps
  `CanDelegate=true` and is not added to `Tools`, otherwise `CanDelegate=false`; names are checked against
  registered tools + `delegate`, `mcp_*` names are tolerated, an unknown name returns localized
  `app.tools.unknown`; `applyToolFilter` sets `primary.ToolsRestricted = true`; other roles are untouched;
  `SessionsDir` → `filepath.Abs` → `storage.NewWithSessionsDir(cfg.DataDir, abs)`, and
  `ToolContext.SessionsDir` is always set to the absolute `--session-dir` or `<dataDir>/sessions`;
  `Options.ScopedModels` → `config.ParseScopedModels(strings.Join(..., ","))` → overrides
  `cfg.ScopedModels` (env `ARES_SCOPED_MODELS`) when non-empty, stored in `Runtime.ScopedModelsOverride` and
  re-applied in `PersistSettings` after config reload (so the CLI `--models` override survives settings
  changes); provider key resolver: `providerKeyResolver` (`providerKeyStore` over `provider_keys` in
  `ares.db`; `newProviderKeyResolver(settingsDir)` loads `providers.Load(settingsDir)` with a `Presets()`
  fallback): `providerKeyID(list, api, baseURL)` maps an endpoint to its `provider_keys` bucket — the
  `providers.MatchIn` preset id or `"custom"` for custom/unmatched endpoints. `applyConfigKey` — if
  `Config.APIKey` is non-empty (explicit `AI_API_KEY`/`ARES_API_KEY` env read by `LoadConfig`), keep it and
  remember `cfgExplicitKey`;
  otherwise take the active stored named key of the bucket (`ActiveProviderKeyLang(bucket, i18n.FromEnv(env))`
  — decrypts it; error `settings.keys.decryptFailed` localized with the resolver's `ARES_LANG` on a foreign
  machine/tampered secret), else the first non-empty env var from the matched preset's `KeyEnvList()`
  (`KeyEnv`, then `KeyEnvs`; `providers.MatchIn`; the `custom` bucket has none). `applyRoleKeys` — for each role without an explicit key env
  (`roleHasExplicitKeyEnv`: `api_key_env` or `ARES_<ROLE>_API_KEY`), skip roles whose provider/base URL
  equals the global config (`sameProviderEndpoint` — they inherit the resolved global key); when
  `cfgExplicitKey` is set the role inherits the explicit global key even with its own endpoint; otherwise
  resolve the role's own bucket: active stored key (`providerKeyID` — matched preset or `custom`) → its
  preset's `KeyEnvList()` → otherwise the inherited global key. Decrypted stored keys, keys resolved from
  `KeyEnv`/`api_key_env` and secret `env` values from `mcp.json` are registered with
  `security.RegisterSecret`, so `security.Redact`/`RedactAny` mask them like env keys.
  `HasProviderAPIKey(cfg, env, settingsDir)` (used by `ares doctor`) reports a usable key without
  decrypting: explicit `cfg.APIKey`, or `HasProviderKeys(bucket)` for the `custom`/matched bucket (DB opened
  only if the file exists), or a non-empty `KeyEnv`/`KeyEnvs` env of the matched preset; a corrupt stored key still
  reports true until runtime resolution fails. `New` (`NewProviderKeyResolver` opened at
  `app.New` after `LoadConfig`, error surfaced), `PersistSettings` and `RefreshProviderKeys()` re-resolve
  keys; `RefreshProviderKeys` re-reads `Config`/`Roles` from env + DB via `config.LoadConfig`/`roles.Load`
  (on the runtime env, preserving `ScopedModelsOverride`) without writing settings or env, re-applies the
  key resolver and the tool filter and reassigns `Config`/`Roles`/`Primary` (used by the TUI/web after key
  mutations). Stored keys are used for requests only — never written into env or `settings`
  rows. Tests: `internal/app/providerkeys_test.go` (`TestStoredProviderKeyResolvedForMatchedPreset`,
  `TestExplicitEnvKeyWinsOverStoredProviderKey`,
  `TestProviderKeyEnvFallbackOnlyWithoutStoredKey`, `TestRoleProviderOverrideUsesItsStoredKey`,
  `TestMigrationCustomEndpointResolvesInNew`, `TestRoleOverrideCustomEndpointUsesCustomStoredKey`,
  `TestStoredProviderKeyRegisteredForRedaction`, `TestHasProviderAPIKey`,
  `TestMigrationEndToEndLoadSettingsThenNew`,
  `TestPersistSettingsAndRefreshReresolveProviderKeys`,
  `TestStoredProviderKeyDecryptFailureSurfacesError`); MCP wiring in `New` (`mcp.ConnectAll(context.Background(), settingsDir, buildinfo.Version)` after
  `BuildTools` and before `roles.Load`; a config error adds localized `mcp.warn.config` (redacted +
  `security.MaskURLs`) to `Runtime.Warnings` and continues without MCP; per-server failures become
  `mcp.warn.server` (`MCP: …`) warnings while other servers keep loading; MCP tools are appended to the tool
  list; a later `New` error closes the manager; `Options.DisableMCP` (default `false` = previous behaviour;
  set by isolated `ares eval` runs) skips `mcp.ConnectAll` entirely — no MCP processes are started,
  `Runtime.MCP == nil`, no `mcp_*` tools are added and `Runtime.Warnings` gets no MCP entries; covered by
  `TestNewDisableMCP`), plugins wiring in `New` (`plugins.ConnectAll(context.Background(), settingsDir,
  buildinfo.Version)` right after the MCP block and before `roles.Load`; per-plugin failures become
  `plugin.warn.plugin` (`Plugin: …`) warnings while other plugins load; plugin tools are appended to the tool
  list, plugin prompts go to `extraPrompts` after integration prompts; `Options.DisablePlugins` skips plugin
  discovery/startup entirely — `Runtime.Plugins == nil`, no `plugin_*` tools, no plugin warnings; a later
  `New` error closes the plugin manager; covered by `internal/app/plugins_test.go`), `Runtime.MCP`/
  `Runtime.Plugins`/`Runtime.Warnings` and idempotent `Runtime.Close()` (closes MCP and plugins, nil-safe),
  `PrepareRun` (task/session linking logic shared by `run`, TUI and web; a `--session` must be
  primary-capable per `Roles.IsPrimaryRole` — role exists with mode `primary`|`all`; such a session runs
  under its own saved role and config; a new session persists its initial workspace into
  `session.workspaces` via `SetSessionWorkspaces`, existing sessions keep links;
  web `POST /api/sessions` and RPC `new_session` likewise persist the initial runtime workspace; app test
  `TestPrepareRunAcceptsLegacyOrchestratorSession`),
  `Runtime.PersistSettings(updates, deletes)` — used by the TUI menu: rejects an empty `SettingsDir`; builds
  the merged env (`config.OSEnv()` plus `r.Env` gaps, process env wins), applies deletes then updates in it
  and validates `config.LoadConfig` + `roles.Load` on it BEFORE any change; then mutates the real process env
  (and `r.Env`) key by key with rollback of the affected keys on any error; then writes the SQLite settings
  DB in one transaction (`settings.DB.Apply`; rolls the env back and returns the error if open/Apply fails);
  only after that reassigns `Config`/`Roles`/`Primary` so the new settings apply live (header and next
  turns; roles without per-role overrides).
  Settings synchronization (`settings_snapshot.go`, `Runtime.settingsMu sync.Mutex`): `Runtime.settingsMu`
  guards the settings fields mutated by `PersistSettings`/`RefreshProviderKeys`/`self_config` rollback
  (`Env`, `Config`, `Roles`, `Primary`). It is held only for short in-memory copies/assignments and never
  while calling other `Runtime` methods that could take it again: `runtimeEnv()` copies `r.Env` under the
  lock (`envCopy`) and does process-env/SQLite reads outside it; `PersistSettings` validates
  `config.LoadConfig`/`roles.Load` outside the lock and wraps only its commit block (env snapshot, `os.Setenv`/
  `Unsetenv`, `settings.Open`/`db.Apply`/`db.Close`, `r.Env`/`Config`/`Roles`/`Primary` writes and the local
  `restore` closure) in `r.settingsMu`; `RefreshProviderKeys` takes it only for the final
  `Config`/`Roles`/`Primary` assignments; `RestrictRoleTools` holds it around reading/mutating role tools;
  `self_config` rollback mutates `r.Env` under it. `SnapshotSettings()` returns a coherent
  `RuntimeSettingsSnapshot{Config (by value), Roles (*roles.Config pointer, replaced wholesale and never
  mutated after build), Primary, Workspace, Env (fresh map copy)}` under `r.settingsMu` (nil-safe).
  `NewAgentSystem` uses that snapshot: it passes its own `&cfgCopy` (never `&r.Config`) and the copied
  `Env` map to `agent.NewAgentSystem` (which also defensively copies `Env`), so `PersistSettings`/
  `RefreshProviderKeys`/`self_config apply` from a parallel turn never mutate the config/env of a running
  turn; new settings apply to the next `NewAgentSystem` (next turn). `PrepareRun`/`ContextWindowFor`/
  `contextWindowFallback`/`SwitchSessionAgent`/`selfConfigGet`/`selfConfigApply` read `Runtime` settings via
  `SnapshotSettings()`. Tests: `internal/app/settings_snapshot_test.go`
  (`TestSnapshotSettingsIsolatedFromPersist`, `TestNewAgentSystemIsolatedFromPersist`,
  `TestParallelSelfConfigApplyAndSnapshots` — real `self_config apply` on a local `httptest` probe parallel
  with `SnapshotSettings`/`NewAgentSystem`/`runtimeEnv`).
  Tool permission policy (`internal/app/permissions.go`): `permissionsSettingKey = "permissions_policy"` in the
  `settings` DB table; `Runtime.LoadPermissionsPolicy()` reads it from an existing `ares.db` via
  `openSettingsDBRead` (never creates the file; absent key/file → empty allow-all `permissions.Policy`) and
  returns JSON/validation errors; `Runtime.SavePermissionsPolicy(p)` normalizes + validates (`p.Validate`)
  BEFORE writing, stores canonical JSON via `settings.Open` + `db.Set`, and only then applies the policy to
  `r.permissionManager().SetPolicy` (live for already running turns); `Runtime.permissionManager()` lazily
  creates one shared `*permissions.Manager` under `r.permMu` (corrupt stored JSON → empty allow-all, no panic),
  and `Runtime.NewAgentSystem` passes it as `AgentSystemOptions.Permissions` (and `New` loads it eagerly);
  `Runtime.PermissionManager()` exposes it for the TUI menu (clear session grants). Tests
  `internal/app/permissions_runtime_test.go`: `TestPermissionsPolicyRuntimePersistenceAndValidation` (default
  allow-all, invalid save rejected without write/change, normalization, live ask + SafePreset, corrupt JSON
  error + degraded allow-all, `ares.db` created only by save),
  `TestPermissionsRuntimeLiveAndSharedAcrossAgentSystems` (session grant survives a new `AgentSystem`, live
  `SavePermissionsPolicy` deny overrides a grant on the same system, other session still asks, clear grants),
  `TestPermissionsRuntimeEmptyPolicyNoCallback` (empty policy allows all without asking).
  `internal/permissions/policy.go` exports rule-matching helpers reused by the TUI agent permissions view:
  `Rule.AppliesToRole` (empty or `*` role matches any role, else case-insensitive wildcard),
  `Rule.AppliesToTool` (non-empty wildcard on the tool name), `Rule.Conditional(shellTool)` (non-`*` `Match`
  or `SimpleOnly` for shell_exec — rules that may depend on call arguments), `IsReadOnlyRole`
  (reviewer/plan/explore) and `Policy.EffectiveDecision(toolName, role)` (base decision =
  `Evaluate(tool, role, nil)` + 1-based numbers of applicable conditional rules); `Evaluate` itself now uses
  `AppliesToTool`/`AppliesToRole` (single matching implementation, same semantics). Tests
  `internal/permissions/policy_test.go`: `TestPolicyAgentViewHelpers`.
  `selfconfig.go` (`self_config` tool, `ExecutionMode: "sequential"`; placeholder appended in `BuildTools`,
  replaced in `New` by the runtime-bound closure `selfConfigTool(func() *Runtime { return rt })`; runtime
  test hook `selfConfigHook func(stage string) error` for stages `write`/`settings`/`reload`): actions
  `get` (JSON `agents_file{path, exists, content, content_masked}` via `roles.AgentsFilePath`, effective
  `default_agent`, effective agents from `r.Roles.Order` with `base_url` masked by `security.MaskURL` and
  disabled omitted, effective settings map and `warnings`; never returns API keys/secrets; userinfo in URLs
  inside the returned `content` is masked recursively by `maskSelfConfigContent` — only actual URL strings
  containing `://` that parse with `url.Parse` and have `u.User != nil` are masked via `security.MaskURL`,
  other strings (system prompts/descriptions with `x:y@`) stay unchanged; valid JSON, `content_masked: true`
  and a warning only when a real URL userinfo was masked), `validate` (requires `config` and/or
  `settings`;
  `config` is a full `agents.json` document validated through `roles.ValidateAgentsContent` on a candidate
  config built with the merged env + `config.LoadConfig` + provider key resolver (`applyConfigKey` /
  `applyRoleKeys`) + `applyToolFilter`; `settings` allows 13 keys — `ARES_PROVIDER`, `ARES_MODEL`,
  `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`,
  `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`,
  `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION` — values normalized/validated with the config rules; schema
  or settings errors and a missing/invalid `ARES_AGENTS_FILE` path (propagated by `AgentsFilePath` /
  `ValidateAgentsContent` / `findAgentsFile` before probes, both `config` and settings-only) return
  `{ok:false, errors, warnings, probed:[], default_agent, agents_count}` with no network calls; all error
  text/URLs go through `sanitizeSelfConfigText` = `security.Redact(security.MaskURLs(s))` (also applied to
  settings validation errors, probe errors and at the tool closure boundary); on a valid candidate
  `collectSelfConfigProbes` dedupes effective `(provider, base_url, model, resolved API key)` targets — the
  same endpoint/model with different keys is probed separately — all effective agents when `config` is
  given, else the global model plus the default agent's model — and `probeSelfConfigModel` sends a minimal
  live chat request (`llm.Client.Chat`, message "Reply with OK", `MaxTokens: 8`, timeout `min(LLMTimeout,
  60 s)`, key resolved with runtime precedence, `security.RegisterSecret` + sanitized errors; works for
  OpenAI-compatible and Anthropic — `x-api-key`, `/v1/messages`; the result's `provider`, `base_url` and
  `model` fields are sanitized with `sanitizeSelfConfigText`), returning `{ok, errors, warnings,
  probed[{provider, base_url, model, ok, error?}], default_agent, agents_count}`), and `apply` (runs the
  same validation + probe; if not ok returns that JSON without any mutation; on success snapshots the
  `agents.json` bytes and existing DB/process/runtime env settings — `snapshotSelfConfigSettings` stats
  `<settingsDir>/ares.db` first and returns empty snapshots without opening/creating it, so a failed apply
  before the first mutation creates neither `agents.json` nor `ares.db` — writes canonical `agents.json` via
  `roles.WriteAgentsContent` when `config` is given, applies `settings` via `PersistSettings(updates, nil)`,
  validates reloaded roles and returns `{ok, applied:{agents_file?, settings, probed}, default_agent, note:
  "changes take effect from the next turn"}`; any failure after the first mutation runs best-effort
  rollback (`mutatedFile`/`mutatedSettings`/`runtimeTouched`) — restore old file bytes or remove the newly
  created file, restore DB settings via `PersistSettings` plus env snapshots, call `PersistSettings(nil,
  nil)` only when the runtime was touched — and returns the sanitized error). Read-only
  roles (`isReadOnlyRole` = `plan`/`reviewer`/`explore`) may call `get`/`validate`; `apply` returns
  `self_config: role %q is read-only; apply is not allowed`. Tests: `internal/app/selfconfig_test.go`
  (`TestSelfConfigToolRegistrationAndRoleMatrix` — built-in agents with `readTools` get it (not `explore`), sequential,
  registration; `TestSelfConfigGetNoSecrets`; `TestSelfConfigValidateSchemaErrorsNoNetwork`;
  `TestSelfConfigValidateProbeSuccess` — httptest probe, distinct models, no secret leaks;
  `TestSelfConfigProbeFailureBlocksApply`; `TestSelfConfigApplyConfigWritesCanonicalAndReloads`;
  `TestSelfConfigApplySettingsOnly`; `TestSelfConfigApplyBothConfigAndSettings`;
  `TestSelfConfigSettingsValidationErrorsNoWrite`; `TestSelfConfigRequiresConfigOrSettings`;
  `TestSelfConfigApplyRollbackRemovesCreatedFile`;
  `TestSelfConfigApplyRollbackRestoresExistingFileAndSettings`;
  `TestSelfConfigInvalidBaseURLMasksUserinfo` — invalid URL settings errors/probe errors and tool errors do
  not leak passwords; `TestSelfConfigValidateMissingAgentsFileNoProbe` — missing `ARES_AGENTS_FILE` →
  `ok:false` with error naming it, zero probes; `TestSelfConfigFailedApplyBeforePersistCreatesNoDB` — hook
  failure at write removes created `agents.json` and leaves no `ares.db`;
  `TestSelfConfigProbeDedupeIncludesAPIKey` — same endpoint/model with good/bad keys produces 2 probes
  (one ok, one failed) and both credentials are sent; `TestSelfConfigGetMasksUserinfoInFileContent` —
  `agents_file.content` valid JSON with masked base_url, `content_masked: true`, warning, no password;
  `TestSelfConfigGetDoesNotMaskNonURLStrings` — system prompt with `x:y@` and a normal URL without userinfo
  stay unchanged, `content_masked: false`, empty warnings;
  `TestSelfConfigAnthropicProbe` — Anthropic agent probed twice (validate + apply) via `x-api-key` on
  `/v1/messages`; `TestSelfConfigReadOnlyRoleDeniesApply` — `plan`/`reviewer` get/validate allowed, apply
  denied, nothing written).
- Provider probe/import (`internal/app/provider_probe.go`, `opencode_import.go`,
  `internal/providers/models_file_write.go`): `Runtime.ProbeProvider(ctx, providerID, model)` loads
  `providers.Load`, resolves the probed provider's own key via `ResolveRoleAPIKey` (`"probe"` role config),
  passes the model's `providers.ResolveModelRuntimeSettings` (`Runtime` field of `selfConfigProbeTarget`:
  `headers`/`bearerAuth`/`maxTokensField`/`disableReasoningEffort`/`ThinkingLevelMap`/`PromptCaching`, probe
  limit stays 8) to `probeSelfConfigModel` (timeout ≤60 s; it always sets `llm.WithSessionID` — target
  `SessionID` or a fresh `"ses_probe_"+fsutil.RandomHex(8)` — so probes carry `x-opencode-session` unless
  `models.json` sets the header explicitly) and returns
  `ProviderProbeResult{ProviderID, Provider, Model, BaseURL, OK, LatencyMs, Error, KeySource, KeyName,
  KeyHint}` with `MaskURLSecrets`/`Redact` on URL/error and only `db` key name/hint, env var name, `local`
  or `none` (never the secret). `ProbeProviderWithKey(ctx, providerID, model, apiKey)` shares
  `probeProviderInternal(..., candidateKey)`: a non-empty trimmed candidate is used instead of
  `ResolveRoleAPIKey`, registered via `security.RegisterSecret` before any request/error text, reported as
  `KeySource: "candidate"` (no name/hint) and never saved; empty candidate delegates to `ProbeProvider`.
  `ProbeProviderWithKeyAt(ctx, providerID, model, baseURL, apiKey)` adds an explicit Base URL override (used
  by the TUI Connect flow to probe exactly the entered endpoint before saving). For OpenCode Go
  (`p.ID == "opencode-go"` or `opencode.ai` + `/inference/go` path) the shared helper first calls the free
  `GET <prefix>/inference/go/v1/usage` (`openCodeGoUsageURL`, timeout `min(LLMTimeout, 15 s)`, Bearer key,
  `User-Agent`, `x-opencode-session`): `401` → immediate `OK=false` with localized `app.probe.go401`, `403` →
  `OK=false` with `app.probe.go403` + masked server message excerpt (`CutRunes(300)`), both without a chat
  request; other statuses/network errors fall back to the chat probe (`checkOpenCodeGoUsage`).
  `PreviewOpenCodeImport(path)` parses JSONC (`stripJSONC`: comments and
  trailing commas outside strings, 8 MiB limit, regular file) into an `OpenCodeImportPlan` (provider previews,
  warnings, source sha256, private patches/keys) without writing; `ApplyOpenCodeImport(plan)` rejects a
  changed source, merges via `providers.BuildMergedModelsJSON` (field-by-field over raw `models.json`
  objects, unknown fields/top-level keys preserved, validation through `applyModelsData` — the same path as
  `Load`), writes `models.json` atomically 0600 with rollback on failure, stores literal `apiKey` values
  via `SaveProviderKey` (never in `models.json`) and calls `RefreshProviderKeys`. `{env:VAR}` keys merge into
  `keyEnvs`; headers `{env:VAR}` become `${VAR}`; literal secret headers (`isSecretHeaderName`: name contains
  `authorization`/`api-key`/`api_key`/`apikey`/`token`/`secret`/`cookie`/`password`/`private-key`/
  `privatekey`) and `{file:...}` refs are skipped with warnings naming only the header; templated
  `${VAR}`/`{apiKey}` values are kept; `OpenCodeImportPlan.String()`/`GoString()` never print `dbKeys`;
  `cost` is copied as USD per 1M tokens. TUI menu: probe runs in a goroutine over a buffered channel
  (`providerProbeCh`) with `providerProbeSeq` invalidation and `pollProviderProbe` in the main loop
  (`defer cancelProviderProbe`); the idle ticker path does NOT `continue` while `providerProbeCh != nil`, so
  the result is polled and redrawn each tick without extra key presses; Esc/cancel cancels the HTTP request
  and returns to provider actions; the import path prefills an existing `<workspace|root>/opencode.json` or
  `~/.config/opencode/opencode.json`, shows a secret-free preview (`openSelect`, full line in `Label` with
  the provider/header name first) and applies synchronously, reopening the providers list.
- Provider models refresh (`internal/app/provider_models_refresh.go`): `Runtime.FetchProviderModels(ctx,
  providerID, baseURL)` loads `providers.Load`, finds the provider by ID (`EqualFold`), resolves its own key
  via `ResolveRoleAPIKey` (`"probe"` role config) + `RegisterSecret`, calls `llm.FetchProviderModels`
  (timeout `min(LLMTimeout, 30 s)`, `httpClient`) and keeps chat models only (`Type` not
  `embedding`/`decision`, empty `Type` kept, empty IDs/duplicates removed, API order preserved; an empty
  result is the localized `tui.providers.modelsRefreshEmpty` error; errors pass `Redact`+`MaskURLSecrets`).
  `RefreshProviderModels` is a dry-run summary `ProviderModelsRefresh{ProviderID, Fetched, Added, Updated,
  Missing}`: Added = API ids absent from `p.Models`, Updated = existing ids with a positive API
  `ContextWindow`/`MaxOutput` differing from `Context`/`MaxTokens`, Missing = current ids absent from the API
  (reported only, never deleted). `ApplyProviderModelsRefresh(providerID, fetched)` merges into
  `models.json` via `providers.ExistingProviderFields` + `providers.BuildMergedModelsJSON`: existing models
  keep raw fields (`desc`, `cost`, `thinkingLevelMap`, `noReasoningEffort`, `hidden`, unknown keys; preset
  models are materialized with all their fields when no patch exists yet), only `context` (alternative
  context keys removed) / `maxTokens` are updated, new models are appended with `id`, optional `desc`
  (Name/Description/Family), `context`, `maxTokens`; other providers and missing models are untouched;
  patch for a built-in preset contains only `models`, a non-preset fallback adds api/baseUrl/name/
  defaultModel/needsKey; the write is atomic (`fsutil.WriteFileAtomic` 0600) with rollback on load error;
  returns `(added, updated)`; a second identical Apply is a no-op. TUI: the first row "Refresh provider
  models" in `openProviderModelsVisibility` starts `startProviderModelsRefresh` (goroutine with local copies
  and a buffered `providerModelsRefreshCh`, `pollProviderModelsRefresh` in the main loop, deferred
  `cancelProviderModelsRefresh`), then a confirm dialog with the summary; Yes applies in the main goroutine,
  calls `refreshContextStats` (also invalidates `provRefKey`) and reopens the visibility screen with the
  updated models; No/Esc/errors write nothing (errors are redacted) and reopen the screen. Tests:
  `internal/app/provider_models_refresh_test.go`, `internal/interfaces/tui/providers_models_refresh_test.go`.
- `internal/interfaces/tui/` — TUI with two modes sharing one runtime:
  - `parallel.go` — parallel sessions (background turns) in the fullscreen TUI: `sessionEvent{sid, ev}` and
    `sessionDone{sid, res}` route agent events and turn results by session id through the main-loop
    channels `a.events`/`a.done` (every async operation — agent turn, shell, update, compact, branch switch
    — sends `sessionDone` with its `sid`); `sessionRuntime{blocks, streamIdx, running, cancel, cancelled,
    queue, pending, autoTitle, qAwaiting, qText, answerCh}` is the live state of a background (non-active)
    session; `runState` holds pointers to the active `fsApp` fields or a runtime
    (`activeRunState()`/`rt.state()`), including the question mirror (`qAwaiting`/`qText`/`answerCh`);
    `ensureRuns`/`runtimeFor(sid)`/`isRunningSession(id)` (active `a.running` or `rt.running`)/
    `runningSessionCount()`/`anyRunning()`; `isWaitingSession(id)` (active `qAwaiting` or `rt.qAwaiting`)/
    `waitingSessionCount()`/`questionText(id)`; `detachActiveRun()` saves the active live state into
    `a.runs[sid]` when a turn runs or queues exist, otherwise drops the idle runtime, and clears the active
    turn/question fields; `attachSessionState(sid)` re-attaches a saved runtime (live blocks/stream/turn/
    queue/question state; sets the answer-hint status when `qAwaiting`) or clears the active fields and
    calls `loadSessionTranscript(sid)`; `switchToSession(found, autoTitle)` =
    detach + set `current`/`autoTitle` + attach (used by `useSession` for `/sessions <id>` and picker Use,
    `openSessionByID`, `/session fork`/`clone`, `/sessions import`, `/evolution`; `resetSession` starts
    with `detachActiveRun`); `handleSessionEvent(sev)` applies events to the active blocks (with
    `invalidateFrom`) or silently to the background runtime (`applyAgentEvent`: streaming deltas/text,
    tool start/result, errors; a cancelled turn's cancel error is suppressed; tool blocks keep full data —
    `args: jsonArgs(ev.Arguments)`, `text: ev.Result`, `role: ev.Role` — truncation happens at render time;
    `loadSessionTranscript` stores full `m.Content` for `role:"tool"` with the session role;
    `fsApp.verboseTools` (Ctrl+O) toggles verbose tool rendering and resets the transcript line cache
    (`lines`/`linesOff`/`linesN`/`linesInit`) so existing blocks re-render; `newFrameRenderer(width)`
    applies the flag; in dialogs Ctrl+O is consumed by the dialog — `treedlg.go` keeps its filter-cycle
    meaning); `launchAgentTurn(sid, prep,
    role, images, st)` builds the agent system/context/`MessageQueue`/`answerCh` (buffered 1), sets
    `st.running`, resets the question state, passes `AskUser: a.makeAskUser(sid, answerCh)` and
    `AskPermission: a.makeAskPermission(sid)` in `agent.RunOptions`, emits `sessionEvent`s and sends
    `sessionDone{sid, turnResult}` on `a.done`;
    `startBackgroundTurn(sid, text,
    showUser, images, imageNames)` runs the next/queued turn of a background session (user block,
    `PrepareRun`, background auto-title via `RenameSession`, `launchAgentTurn`) without making it active;
    `finishSessionTurn(sd)` resolves `active := sid == sessionID()`, stops the turn/cancel, clears the
    session's question state (`qAwaiting`/`qText`/`answerCh`), dispatches
    shell/update/branch-switch/compact results into that session's blocks
    (`finishShellFor`/`finishUpdateFor`/`finishBranchSwitchFor` with `active`/`st` — background results
    never touch the active status/transcript; `finishShellFor` appends the persisted `$ <cmd>` user message
    and only calls `reloadCurrent` for the active session), adds the cancel notice on cancelled turns or an
    error block on errors, appends the usage summary block, drains the session queue (leftover messages
    become further turns of that session — active via `startTurnWith`, background via
    `startBackgroundTurn`), and calls `maybeOfferTrialRestart()` only for the active session;
    `cancelAllTurns()` cancels the active turn and all running background runtimes (called after the loop
    exits on `/quit`, Ctrl+D, EOF, Ctrl+C confirm); `purgeDeletedRuns()` cancels and removes background
    runtimes whose session ids are no longer in storage (cascade-deleted sessions) and
    `dropActiveRunForDeleted()` cancels the active turn and resets the active turn fields so a deleted
    active/cascade-deleted runtime is not saved into `runs`; `cancelTurn()` on Esc/Ctrl+C cancels the
    active turn only, calls `clearActiveQuestion()` and `rejectSessionPermissions(sid)` (closes that session's
    open permission dialog and denies its queued requests); `finishSessionTurn` also calls
    `rejectSessionPermissions(sid)`. `app.go` main loop/`drain()`/`flushEvents()` select on
    `a.questions chan questionEvent` (with `drainAgentEvents()` then `handleQuestion(qe)`); the main `select`
    also accepts `a.permRequests chan permissionEvent` (`drainAgentEvents()` then `handlePermissionEvent(pe)`;
    never in `drain`/`flushEvents`), and each main-loop iteration calls `pumpPermissionDialog()` next to
    `maybeOpenQuestionDialog()`;
    ticker uses `anyRunning()` for the spinner; `footerLine` joins with ` · ` the badges
    `tui.sessions.runningBadge` (`● N running`/`● N в работе`, spinner frame when the active turn is idle)
    and `tui.sessions.waitingBadge` (`? M waiting`/`? M в ожидании`), the selected agent
    `tui.fs.agent` (`agent: %s`/`агент: %s`, `footerAgentName()` = `currentSessionRole(rt, current)` —
    follows `/agent` and session switches), the last status and the short key hint `tui.fs.hint`
    (`Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode`; a popup command description
    replaces it); `queueModeLabel` (`tui.queue.modeQueue`/`tui.queue.modeSteer`) is used only by the
    `/settings` "Queue mode" item and as the status shown by `toggleQueueMode` after Ctrl+Enter; `/sessions` picker rows use
    `sessionPickItem(s)` — `tui.sessions.waitingLabel` `? %s` prefix + `tui.sessions.waitingDesc`
    `waiting for answer`/`ждёт ответа` when `isWaitingSession(s.ID)` (takes precedence), else
    `tui.sessions.runningLabel` `● %s` prefix + `tui.sessions.runningDesc` `running`/`выполняется`;
    `submit()` allows only the `/sessions` built-in while `a.running` is true in any state — agent turn,
    `!` shell command, async update, branch switch, `/session compact` — and the active work keeps running
    in background after the switch (other built-ins show `tui.fs.busy`; an idle active session with a
    background turn starts immediately); when the active session waits for an `ask_user` answer
    (`qAwaiting && answerCh != nil`), `submit()` executes only the `/sessions` builtin (picker or switch,
    keeping the question in the waiting session's runtime), shows `tui.fs.busy` and keeps the input for
    every other builtin (`/help`, `/agent`, `/evolution`, `/session` incl. compact, `/tree`, `/model`,
    `/thinking`, `/settings`, `/quit`, etc.) leaving the question active, and sends any other non-empty
    input (including `!` shell commands, prompt templates and non-builtin `/...` literally) to
    `answerActiveQuestion(text, false)` before the shell/queue branches (no new turn; queue/steer modes and
    `pendingQueue` are bypassed; `keepDraft=false` clears the editor);
    `deleteSession` cancels/removes the deleted session's background runtime, then
    calls `purgeDeletedRuns()` for cascade-deleted sessions and `dropActiveRunForDeleted()` before
    `resetSession` when the active session itself or its parent was deleted (the old runtime is not kept
    in `runs`; deleting the active running session cancels its turn and resets to an idle new session);
    `trial_ui.go` `cmdEvolution` switches via `switchToSession`; `tui.go` line mode is unchanged
    (sequential). i18n keys `tui.sessions.runningBadge`/`runningLabel`/`runningDesc`. Tests
    `internal/interfaces/tui/parallel_sessions_test.go`: `TestParallelTwoSessionsConcurrent` (A+B gated
    concurrent turns, switch to B, B starts while A runs in background, background finish does not touch
    the active screen/status, usage/storage, finished runtime kept in `runs`),
    `TestParallelStreamingDeltasBackground` (background deltas stay in A's runtime, switching back
    attaches the live stream and continues it, back-and-forth preserves), `TestParallelBadgeAndSessionsPickerMarkers`
    (footer `● 1 running`, picker `● ` label + `running` desc, badge disappears at 0, RU `● 1 в работе` /
    `выполняется`), `TestParallelCancelActiveKeepsBackground` (Ctrl+C/Esc subtests: only active B is
    cancelled with the cancel notice, A keeps running and finishes), `TestParallelCancelAllTurnsBackgroundMessage`
    (cancels background A, sets its cancel block, leaves active B untouched), `TestParallelQueueDrainsInBackground`
    (queued message starts a second background turn for A), `TestParallelQuitCancelsAllFullscreen`
    (`/quit` idle active cancels background LLM and exits; Ctrl+D cancels active and background LLM calls
    and exits), `TestParallelSessionsPickerUseAndNewWhileRunning` (picker Use and `/sessions new` keep A
    running in background), `TestParallelBackgroundErrorMessages` (error event and finish error stay in
    background runtime), `TestParallelDeletedSessionWhileRunning` (queued turn of a deleted background
    session fails `PrepareRun` into its runtime), `TestParallelDeleteActiveSessionWhileRunning` (deleting
    the running active session cancels it and resets to an idle new session), `TestParallelBackgroundAutoTitle`,
    `TestParallelBackgroundFinishNoTrialOffer`, `TestParallelSwitchOperationsKeepBackgroundRun`
    (subtests `new`/`clone`/`fork`/`import`/`evolution` keep background A running and preserve its
    result), `TestParallelSessionsWhileShellRunning` (`/sessions` picker and `/sessions <id>` work during
    a `!` shell command (`runQueue == nil`), the shell keeps running in background A and its result goes
    to A's runtime/storage, active B untouched; `/help` stays busy), `TestParallelCascadeDeleteStopsRuns`
    (deleting a parent cascades to active and background child sessions: both runtimes are removed, turns
    are cancelled and drained with no leftover events/done, current resets); adapted helpers
    `fullscreen_test.go` (`newTestFSApp` creates `runs`,
    `events chan sessionEvent`, `done chan sessionDone`; `awaitTurnDone` unwraps `sd.res`) and
    `session_cmds_test.go` (`newSessionFSApp` likewise); `internal/interfaces/tui/footer_test.go`:
    `TestFooterMinimalHintAndAgent` (minimal EN/RU hint, `agent: <role>` label follows session role,
    `switchSessionAgent` and session switch, no old shortcuts/mode label/`working…` in the footer),
    `TestFooterSubagentStatusLine` (`subagent_start`/`subagent_end` tracking, frame row above the footer,
    `bodyH` +1 when hidden, 4 entries + `+2 more`, 40-rune description cut, clear on cancel/turn end,
    kept per session across switches, dialog overlay, background session keeps its own list).
  - `question.go` — `ask_user` question flow in the fullscreen TUI: `questionEvent{sid, question,
    options []tools.AskUserOption, answer chan string}` (`answer` buffered 1, never closed);
    `makeAskUser(sid, answerCh)` returns the `ToolContext`/`RunOptions` callback
    `func(context.Context, tools.AskUserRequest) (string, error)` — sends `questionEvent` on
    `a.questions` and waits for the answer, `ctx.Done()` (`ctx.Err()`) or `a.quitCh`
    (`context.Canceled`); `handleQuestion(qe)` finds the active
    or background `runState`, ignores stale/finished turns (`!*st.running || *st.answerCh != qe.answer`),
    sets `qAwaiting`/`qText`/`qOptions`/`qDlgDismissed=false`/`answerCh`, appends `blockQuestion`
    (with `options`) to that session's blocks, sets the active
    status hint `tui.question.answerHint`, opens the options select dialog for the active session
    (`maybeOpenQuestionDialog`) and calls `notifyQuestion()` (best-effort `\a` on the terminal
    out); `answerActiveQuestion(text, keepDraft)` clears `qAwaiting`/`qText`/`qOptions`/`qDlgDismissed`/status
    but keeps `answerCh` for the
    rest of the turn (a second `ask_user` in the same turn reuses it — multiple questions per turn are
    supported; the channel is cleared only on turn finish/cancel/quit), non-blocking sends to `answerCh`
    (buffer 1), pushes input history, clears editor/suggest only when `keepDraft` is false (free typing
    from `submit()`; answers picked in the options dialog or Ctrl+E preserve the user's editor draft) and
    appends a `blockUser` with the answer (no
    `PrepareRun`/new turn; the answer reaches storage only as the `ask_user` tool result);
    `finishSessionTurn` also clears `qOptions`/`qDlgDismissed`;
    `clearActiveQuestion()` clears `qAwaiting`/`qText`/`qOptions`/`qDlgDismissed`/`answerCh`
    (cancel/delete paths); `statusAfterSwitch(defaultKey)` keeps `tui.question.answerHint` when
    `qAwaiting` (used by `useSession`/`openSessionByID`/`cmdEvolution`); `render.go` `blockQuestion` →
    `questionLines` (localized `tui.question.block`, accent style, wrapped; numbered options
    `1) label — description` in dim style). Options dialog: `maybeOpenQuestionDialog` opens a
    `selectDialog` (title = question text, items = options as `Value` index + last `✎ Custom answer…`
    `questionCustomValue`, hint `tui.dlg.hint.question`, `onCtrlE`) only when `qAwaiting && len(qOptions)>0
    && !qDlgDismissed && a.dlg == nil`; Enter on an option → `answerActiveQuestion(label, true)`,
    `✎ Custom answer…`/Esc → `qDlgDismissed=true` and free typing in the editor; `onQuestionCtrlE` opens an
    `inputDialog` prefilled with the label; Enter sends the trimmed text via `answerActiveQuestion(text, true)`, Esc
    or empty input reopens the same select dialog; `selectDialog` gained `onCtrlE` and `Selected()`.
    `qOptions`/`qDlgDismissed` live in `runState`/`sessionRuntime` and are copied on detach/attach;
    `attachSessionState` calls `maybeOpenQuestionDialog` (background question with options opens its
    dialog on switch) and `runFullscreen` calls it after `drain()`. `submit()` `/sessions`-only exception and
    `cancelTurn()`/exit cancellation as in `parallel.go`; Esc/Ctrl+C cancel the active turn only;
    while awaiting an answer `/quit` is busy (`tui.fs.busy`) like the other built-ins except `/sessions`
    (use Ctrl+D/EOF, or `/quit` once the active session is idle); Ctrl+D and EOF set `quit` and
    `cancelAllTurns()`/`close(quitCh)` unblock waiting callbacks (no answer => no continuation call);
    line mode, `ares run`, RPC, web and
    subagents pass no `AskUser` (tool returns the localized no-interactive-user error). i18n keys
    `tui.question.block`, `tui.question.answerHint`, `tui.question.customOption`
    (`✎ Custom answer…`/`✎ Свой ответ…`), `tui.question.editTitle`, `tui.question.editPrompt`,
    `tui.dlg.hint.question`, `tui.sessions.waitingBadge`
    (`? M waiting`/`? M в ожидании`), `waitingLabel`/`waitingDesc` (`waiting for answer`/`ждёт
    ответа`). Tests `internal/interfaces/tui/ask_user_tui_test.go` (scripted `askLLM` fake calling
    `ask_user`; `maxAsks` for repeated questions): `TestAskUserActiveFlow` (question block `? Agent
    asks: Q: go`, status hint, footer `● 1 running` + `? 1 waiting`; `/help`, `/session compact`,
    `/tree`, `/quit` while waiting show `tui.fs.busy`, keep the input and leave the question active;
    `/sessions` opens the picker and keeps the question; answer clears `qAwaiting`/`qText`/status/editor
    but keeps the same `answerCh` for the turn, adds a user block, reaches `ask_user` as `"yes please"`,
    final assistant text contains the answer, storage has one user message + tool result, one task, no
    extra turn; question state and badges clear at finish), `TestAskUserSecondQuestionSameTurn` (two
    `ask_user` calls in one turn reuse the same `answerCh`; the second question shows a second question
    block and answer hint again; both answers `[first second]` in the last LLM request and in storage
    tool results, one user message; `answerCh` cleared at turn end), `TestAskUserLiteralAnswers` (subtests
    `shell literal`, `unknown slash literal`, `template literal`: `!echo hi`, `/unknown`, `/note hi` are
    not executed/expanded and become the literal tool result/answer; no extra user message), `TestAskUserAnswerBypassesSteerQueue`
    (`queueMode=steer`: the answer clears `qAwaiting`, does not go to `runQueue` (`Pending()` 0/0) or
    `pendingQueue`, and reaches `ask_user` as `"steer-answer"`), `TestAskUserBackgroundFlow` (`/sessions
    <id>` while waiting moves A's question to its runtime, active B status/blocks untouched, footer
    badges `● 1 running` + `? 1 waiting`, picker `? ` marker + `waiting for answer` on A only; switching
    back restores question block/hint; answering finishes A and clears markers),
    `TestAskUserTwoWaitingSessions` (`? 2 waiting` with two waiting turns; answering B drops to `? 1
    waiting` and clears B's marker; returning to A shows the hint, answering clears the badge),
    `TestAskUserCancelActiveKeepsBackground` (subtests `ctrl+c`/`esc`: only active B is cancelled and its
    question state cleared with the cancel block and empty status; background A keeps waiting (`? 1
    waiting`), is answered after switching back), `TestAskUserQuitWhileWaitingFullscreen` (`/quit` while
    waiting shows the busy status "a turn is running" and keeps the question; Ctrl+D exits within
    timeout, one LLM call — no answer => no continuation), `TestAskUserRussian` (RU
    block `? Агент спрашивает: …`, hint, badges `● 1 в работе` + `? 1 в ожидании`, picker `ждёт
    ответа`, answer `да`), `TestAskUserLineModeNoInteractive` (line-mode run: tool error `no interactive
    user` reaches the LLM/final reply, run exits 0, >= 2 LLM calls). Options dialog tests live in
    `ask_user_options_tui_test.go`: `TestAskUserOptionsPick` (dialog with options + custom item, hint,
    transcript `1) label — desc`, typing filters, Enter answers the label), `TestAskUserOptionsCustom`
    (`✎ Custom answer…` → free typing, no reopen), `TestAskUserOptionsEsc` (Esc → free typing; switching
    away/back keeps options and does not reopen), `TestAskUserOptionsCtrlE` (prefilled input with cursor
    at end, appended text sent; Esc in input returns to select with the same selection; Ctrl+E on custom
    is a no-op), `TestAskUserOptionsBackground` (background question stores options, no dialog; switch
    opens the dialog; pick answers the channel), `TestAskUserOptionsRussian` (RU i18n), and
    `TestAskUserNoOptionsNoDialog` (no options → no dialog, old flow).
  - `permission_ui.go` / `permissions_menu.go` — tool permission confirmations and `/settings` →
    "Permissions": `permissionEvent{sid, req tools.PermissionRequest, answer chan tools.PermissionDecision}`
    (answer buffered 1, fresh per call); `makeAskPermission(sid)` snapshots `a.permRequests`/`a.quitCh`
    (nil channel → immediate deny for test literals) and only sends/selects on channels from the request
    goroutine (no mutable `fsApp` fields → race-free); `handlePermissionEvent` drops stale requests (session not
    running/unknown) with an immediate non-blocking `deny`, else queues `permQueue` and calls
    `pumpPermissionDialog` (also called every main-loop iteration); one modal `selectDialog` opens at a time
    with three items (`once` default, `session`, `deny`) and sanitized `WordWrap` summary in `selectDialog.
    bodyLines` (new optional field; `nil` = pixel-identical old render, list rows/mouse offset subtract body
    lines); Esc/Ctrl+C/unknown value = deny; `onPermissionPicked` replies non-blocking, updates `a.status` and
    pumps the next queued request; `rejectSessionPermissions(sid)` (from `cancelTurn`/`finishSessionTurn`)
    denies queued events of that session and closes its open dialog without callback;
    `permissions_menu.go` edits `Runtime.LoadPermissionsPolicy`/`SavePermissionsPolicy` (safe preset, reset,
    `read_only_shell`, quick tool basic rules, clear remembered grants) and reopens the menu. Tests
    `permission_ui_test.go`: `TestPermissionDialogEscIsDeny`, `TestPermissionDialogCtrlCIsDeny`,
    `TestPermissionDialogEnterOnceAndDownEnterSession`, `TestPermissionDialogSummarySanitizedAndVisible`,
    `TestPermissionQueueTwoSessionsNoCrossTalk`, `TestPermissionStaleRequestDeniedWithoutDialog`,
    `TestPermissionCancelTurnClosesDialogAndRejectsQueue`, `TestPermissionSettingsMenuSafePresetAndReadOnlyShell`,
    `TestPermissionClearGrantsMenuItem`.
  - `switcher.go` — fullscreen TUI session switcher (`Alt+S`) and shared switcher ordering/scope:
    `sessionSwitcherScope{all, kind "project"|"folder", projects, roots}`; `switcherNormPath` (Clean,
    lower-case on Windows), `switcherPathWithin` (equal or `filepath.Rel` inside, no `..` prefix),
    `switcherPathsIntersect` (either direction); `defaultSwitcherScope()` — active session's
    `EffectiveProjects` → project scope (lower-case names), else `EffectiveWorkspaces` roots with
    `rt.Workspace` fallback (kind stays `folder` when no roots); `switcherScopeAllows(sc, s)` — `all`
    allows everything (the current session is always present there), project scope intersects names,
    folder scope intersects workspaces (no roots → all); the current session is NOT force-included in
    project/folder scope — it appears only when it matches; `sessionSwitcherTitle(sc)` — `tui.switcher.title.{project,folder,all}`
    (`Sessions — current project`/`current folder`/`all`, RU `Сессии — текущий проект`/`текущая
    папка`/`все`); `orderSessionsForPicker(sessions)` — stable sort: waiting (`isWaitingSession`) →
    running (`isRunningSession`) → others, within a group `UpdatedAt` desc then `ID`;
    `switcherItem(s)` = `sessionPickItem(s)` (the same 3-line session card) + `tui.sessions.currentDesc`
    (`current`/«текущая») appended to the last card line via `appendItemLine` for the active session;
    `switcherData(sc)` filters primary-capable sessions by scope,
    orders and builds items; `openSessionSwitcher()` — builds a `selectDialog`, sets hint
    `tui.switcher.hint` (`Enter — switch · Ctrl+F — scope · type — search · Esc — close`; RU `Enter —
    выбрать · Ctrl+F — область · ввод — поиск · Esc — закрыть` — shortened to fit the dialog bottom
    border), sets `onCtrlF` to toggle `sc.all`, rebuild `switcherData` (live statuses/sort), set
    title/items (`setItems`), clear the text filter (`filter = nil`), `refilter`, `selectValue(current)`
    (falls back to the first item when the current session is not in the new scope); Enter result →
    `useSession(value)` (normal switch: live runtime or transcript, background turns/question state
    preserved). `switcherPathWithin` compares whole path components (`filepath.Rel`), so a false name
    prefix (`root` vs `rootbar`) does not match; Windows paths compare case-insensitively. Tests
    `internal/interfaces/tui/session_switcher_test.go`:
    `TestSessionSwitcherAltSOpens` (subtests `idle and esc`, `while turn running`, `while awaiting
    question`, `raw fullscreen input` `\x1bs`), `TestSessionSwitcherOrderingAndMarkers` (waiting →
    running → rest, UpdatedAt desc, `? `/`● `, `current` desc),
    `TestSessionSwitcherScopeProjectFolderFallback` (subtests `project` incl. case-insensitive project
    name, `folder nested and containing` incl. false-prefix sibling `root`/`rootbar`, `windows paths
    case-insensitive` (skipped off Windows), `rt workspace fallback`, `no roots falls back to all`),
    `TestSessionSwitcherCtrlFScopeToggle` (Ctrl+F current ↔ all, filter cleared, title/hint, live
    markers, current selected, Enter switches and background keeps running),
    `TestSessionSwitcherCtrlFFallbackFirstItem` (current session absent in the new scope → first item
    selected, back to all → current selected), `TestSessionSwitcherTypingFilter`,
    `TestSessionSwitcherSelectWaitingAndRunning` (subtests `waiting` restores question/hint, `running
    live runtime` attaches live stream), `TestSelectDialogCtrlFSearchMode`,
    `TestCtrlFInAppSelectDialogs` (`/agent` dialog), `TestSessionsPickerOrderingAndSuggestions`
    (`/sessions` picker and arg suggestions share order and markers), `TestSwitcherHelpAndRussian`
    (EN/RU `tui.help.keys` mention Alt+S; the minimal `tui.fs.hint` is exactly
    `Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode` / RU and does not mention Alt+S; help keys dialog line
    includes `Ctrl+F — search/filter in dialogs`/«Ctrl+F — поиск/фильтр в диалогах»; RU switcher hint
    width ≤ 67 and EN/RU switcher bottom border at width 72 keeps `Ctrl+F`/`Esc` visible; RU
    title/hint/`текущая`, Ctrl+F → «Сессии — все»).
  - `restart.go` — smooth-restart plumbing and `ARES_OPEN_SESSION`: `OpenSessionEnv = restart.OpenSessionEnv`;
    package mutex + `pendingRestart`; `RequestRestart(req)`/`ConsumeRestart()` (get-and-clear);
    `buildRestartRequest(exe, sessionID)`/`BuildRestartRequest` (default exe = `os.Executable`, args =
    `os.Args[1:]`, cwd, `os.Environ()` with `ARES_OPEN_SESSION=<sessionID>` set, or removed for an empty id);
    `lookupPrimarySession(rt, id)` (session exists and `rt.Roles.IsPrimaryRole(role)`). Fullscreen
    (`app.go` `openSessionByID` at startup: sets `current`, `autoTitle=false`, loads transcript, status/block
    `tui.sessionLoaded`) and line (`tui.go`: opens the session before `printWelcome`/`printResume` so the
    greeting and `--resume` list show it as current, prints `tui.sessionLoaded`, no `createActiveSession`)
    honor `ARES_OPEN_SESSION`; an unknown/foreign/subagent id falls back to normal startup
    (`ensureSession`/`createActiveSession` or `--resume` picker). Tests:
    `internal/interfaces/tui/restart_test.go` (`TestBuildRestartRequest`, `TestRequestRestartConsume`,
    `TestLineOpenSessionFromEnv` — valid session opens/no extra session and greeting shows it as current,
    subtests "invalid session falls back" and "subagent session falls back" (worker id ignored, new primary
    session created), `TestFullscreenOpenSessionFromEnv` — transcript loaded, only the existing session
    remains, `TestFullscreenOpenSessionSubagentFallsBack` — worker id ignored, new primary session).
  - `trial_ui.go` — TUI trial UI and `/evolution` (injections `trialStatusFn = trial.Status`,
    `trialAcceptFn = trial.Accept`, `trialReworkFn = trial.Rework`, `trialNowFn = time.Now`,
    `trialLineInteractiveFn = isTerminalReader`):
    `trialPending(rep)` = running from the trial binary (`RunningFrom == "trial"`) in phase
    `built`/`running`; dialogue title/offer details (`tui.dlg.trial.*` including `titlePlain` "Trial
    build"/«Пробная сборка» when neither version nor branch is known, `tui.trial.details.*`,
    `tui.restart.offer.*`); fullscreen `promptTrialStartupIfNeeded` (once per run via `trialPrompted`,
    deferred only by an already open dialog (`running`/`dlg != nil`), priority over the update prompt at
    startup; called at startup and each event-loop iteration once the dialog layer is free) →
    `maybePromptTrialStartup` select dialog "Trial build (vX, branch Y)" with safe item order Test
    (first/default: Enter/Esc = Test, fuzzy `t`+Enter picks Test), Accept changes, Send for rework (test →
    `trialTestHint` status+block; accept → `trialApplying` block + background goroutine running
    `trialAcceptFn` (`trialBusy=true`, cancelable `ctx` stored in `trialCancel`, result channel
    `trialAcceptCh` buffered 1; `pollTrialAccept` in the main loop after `select` picks it up non-blockingly
    and calls `trialCancel`; repeated accept and `submit`/`submitShell` / `cmdEvolution` are blocked while
    `trialBusy`, only `/sessions`/`/detail` pass; ticker does not `continue` while busy;
    `defer a.shutdownTrialAccept()` right after `defer t.Leave()` cancels the ctx on exit and waits for the
    rollback, up to 15 s); rework → `trialApplying` + `trialReworkFn`); success → `restartInto(exe, sessionID)`
    (`RequestRestart(BuildRestartRequest(exe, sessionID))`, `quit = true`): accept success restarts into
    `ProductionBinaryPath` with the current session; rework success restarts into production with the
    evolution session from the rework report state (`SessionID`, falling back to the current session),
    while Rework called from the trial binary sets phase `reworked` and keeps the trial binary (note
    `trial_kept`; Cleanup removes binary/state at the next production TUI start); errors become an error
    block, the dialog is closed and retry is only by restarting ARES (same limitation as line mode).
    `maybeOfferTrialRestart` (called from `finishSessionTurn` only when the completed turn belongs to the
    active session; skipped when running/dialog/quit) uses
    `takeNewTrialBuild` (not running from trial, phase `built`, non-empty `BuiltAt` after `startedAt`,
    different from `lastOfferedBuiltAt`; remembers the offered `BuiltAt`) → confirm dialog "Trial build
    ready"; Yes restarts into `TrialBinaryPath` with the current session; No/Esc is remembered (same
    `BuiltAt` not re-offered, a newer `BuiltAt` is offered again). App fields
    `startedAt`/`lastOfferedBuiltAt`/`trialPrompted`; `runCommand` case `evolution` → `cmdEvolution`
    (release: `CreateSession("ARES evolution", rt.Primary)`, `switchToSession` clears the transcript and
    switches with autoTitle=false, status+block — the previous session keeps running in background; trial:
    `lookupPrimarySession` of state `SessionID`, `switchToSession` attaches live state or loads the
    transcript, else error block `tui.evolution.noSession`). Line mode: `lineTrialStartupChoice(...,
    interactive bool)` (called with
    `trialLineInteractiveFn(reader)`; non-interactive/piped stdin → prints `tui.trial.testHint` and returns
    false without consuming input); after welcome/session open/restart env: title + `[1] Accept changes
    [2] Test [3] Send for rework`, `Choice [2]: `, empty/other → test hint; 1/a/accept → `trialAcceptFn` +
    restart into production with current session + exit loop; 3/r/rework → `trialReworkFn` + restart into
    production with evolution session (fallback current) + exit; errors → stderr and return false, prompt
    not re-opened; post-turn `takeNewTrialBuild` → `trialLineNotice` once; `tui.go` line
    `case "evolution"`. i18n keys: `tui.cmd.evolution.desc`, `tui.evolution.*`, `tui.dlg.trial.*`,
    `tui.trial.*`, `tui.restart.*`; tests `internal/interfaces/tui/trial_ui_test.go`:
    `TestTrialStartupDialogAndTestChoice` (Test first/default, Enter/Esc = Test), `TestTrialStartupDeferredWhileDialogOpen`
    (another dialog stays open; `trialPrompted` stays false; shown once after it closes),
    `TestFullscreenTrialStartupDeferredAfterResumePicker` (resume picker first; trial dialog after Esc),
    `TestTrialTitlesPartialAndPlain` (title/question/notice plain/version/branch/both),
    `TestTrialStartupNotShownInProductionOrNone`,
    `TestTrialStartupAcceptSuccess`, `TestTrialStartupAcceptFailure`, `TestTrialStartupReworkSuccess`,
    `TestTrialStartupReworkFallbackSessionAndFailure`, `TestFullscreenTrialStartupEndToEnd`,
    `TestTrialStartupDialogRussian`, `TestPostTurnOfferYesRestartsIntoTrial`,
    `TestPostTurnOfferNoNoRepeat` (same `BuiltAt` not repeated, new `BuiltAt` offered again),
    `TestPostTurnOfferOldBuildAndTrialNoOffer`, `TestEvolutionReleaseCreatesSession`,
    `TestEvolutionTrialOpensRecordedSession`, `TestEvolutionLineMode`, `TestLineTrialStartupChoice`
    (includes line rework error), `TestLineTrialStartupNonInteractiveDoesNotConsumeInput`,
    `TestLinePostTurnTrialNotice`, `TestLinePostTurnOfferNewBuiltAtAgain`; updated suggest/instant/help tests and
    `TestAllBuiltinCommandsImplemented` (13 commands, 12 immediate incl. `/evolution`).
  - `tui.go` — `Run` chooses the mode (`fullscreenEnabled`): explicit `Options.Terminal` (tests) or a real
    terminal on both stdin and stdout without `--line`/`ARES_TUI=line`; never fullscreen on a non-TTY.
    `runLine` is the original line-based chat (bufio, ANSI colors only on a real TTY without non-empty
    `NO_COLOR`; terminal detection via `term.IsTerminal` in `internal/term`). Line-mode `!<command>` shell
    mode: a trimmed line starting with `\!` drops the backslash and continues as a normal message; a line
    starting with `!` runs the command synchronously (`Options.ShellRunner` override or `runShellCommand`)
    in `shellWorkingDir(rt.Workspace, rt.RootDir)`, prints `sanitizeText("$ "+command)` and
    `sanitizeText(formatShellResult(...))`,
    appends `"$ "+command+"\n\n"+text` as a user message to the current session only when one exists (never
    creates a session), prints add errors; an empty command prints the `tui.shell.usage` error. Line-mode
    equivalents of the menu commands: `/model <arg>` and `/thinking <arg>` apply settings the same way (without an argument they
    print the current model/level; `/model` loads the provider list via `loadProviderList(rt)` — built-in
    presets + `<settingsDir>/models.json` — prints the localized `tui.providers.loadError` text on a load error
    and falls back to built-in presets, resolves the arg via `resolveModelArg` on that list, persists
    `Provider.APIKey` when the matched provider has one via `persistModelArg`, and prints the provider name
    via `providerDisplayName(list, …)`) and, when a session is active, record `model_change`/`thinking_level_change`
    in its active branch via `appendModelChangeEntry`/`appendThinkingChangeEntry` (a recording error is
    printed, the global setting is kept; for `/model` the `model_change` values are the resolved primary-role
    provider/model/base URL from `rt.Roles.PrimaryRole()`, fallback `rt.Config`, so a provider default base URL
    or role-level base URL from env/`agents.json`/`roles.json` is recorded), `/session` subcommands, `/help` print text (the
    `/help` output includes the keys block `tui.help.keys`); `/agent [list | <name>]` prints
    `agentListTextFor` (current `*` marker, model/effort summary, description) + `tui.agent.usage` without
    an argument, prints only the list for `list`, or switches the active session's role
    (`resolveAgentRole` case-insensitive, `IsPrimaryRole`, `UpdateSession` with bumped `updated_at`,
    `tui.agent.switched`; unknown → `tui.agent.notFound`, non-primary → `tui.agent.notPrimary`, no active
    session → `tui.session.noSession`); no interactive model/effort editor in line mode;
    `/sessions` prints `FormatSessions` (list with current marker, filters `--workspace`/`--project`/`--task`
    applied via `parseSessionFilter`/`SearchSessions`) plus `tui.resume.lineHint`; `/sessions <id>` (a bare
    non-`--` argument) switches to that primary-capable session (`IsPrimaryRole`, `tui.sessionNotFound`
    otherwise, `autoTitle = false`, `tui.sessionLoaded`) and it runs under its own saved role;
    `/sessions new` (the old `/new`) creates a fresh active session via `createActiveSession`
    (`autoTitle = true`, prints `tui.session.newInfo`); `/sessions import <path>` (the
    old `/import`) calls `importSessionFile` (the same path resolution and import as fullscreen, masks
    URLs in errors, switches `current` only when the imported role is primary-capable (`IsPrimaryRole`);
    bare `import` → `tui.import.usage` `usage: /sessions import <path>`) and prints the
    status text; `/session` (no arg) prints `FormatSessionDetails` + `tui.session.usage`, and all its
    subcommands work in line mode (`details`, `name [title]`, `project [list | <name> | rm <name> | none]`,
    `workspace add|rm <name|dir>`,
    `task <source> <ref> [title...]|none` → `tui.task.usage` on a missing/too-short argument,
    `clone`, `fork` → `tui.fork.fullscreenOnly` hint, `compact [instructions]`, `export [path]`, `copy`);
    `/session name [title]` records `session_info` via `Storage.AddSessionInfo`; `/session copy` resolves
    the current session (`tui.copy.noSession`), takes
    `lastAssistantMessage` (`tui.copy.empty` when none) and calls `clipboardWrite`; errors go through
    `clipboardError` (missing utility `errNoClipboardUtility` → `tui.copy.noUtility`, other failures →
    `tui.copy.failed` with `security.Redact(err.Error())`), never including the message text;
    `/workspace` (no arg or `list`) prints `FormatWorkspaces` (explicit dirs, linked named workspaces,
    effective) plus `FormatFavorites`; `add <name|dir>`/`rm <name|dir>` link a registry workspace by name or
    attach/remove a raw directory (archived workspaces rejected for new links — `storage.workspace.archived`);
    `favorite`/`favorites add|rm|list` manage favorites without a session (the old `/favorite`; usage error
    `tui.favorite.usage`); `/project` with no argument prints `FormatProjectToggles` (active projects plus
    linked archived ones, `[x]`/`[ ]`) + `tui.project.usage`, `list` prints `FormatProjectLinks`, `<name>`
    adds a link (additive), `rm <name>` removes one, `none`/`-` detaches all;
    the 16 moved commands (see `movedCommands` in `suggest.go`) print the localized `tui.cmdMoved` hint
    `/%s was moved: use %s` in both modes (line mode `default:` of the command switch calls
    `movedCommandUsage` before `tui.unknownCommand`, fullscreen `runCommand` default does the same);
    line-mode output sanitization: session titles and link text (`FormatSessions` cells and
    `sessionLinksText`, `FormatSessionDetails` fields, the `/sessions import` status text in
    `importSessionFile`,
    `/sessions`/`/start` lines) pass through `cleanSingleLine` (single line, escape/control sequences stripped),
    so imported JSONL cannot inject terminal sequences into line-mode output;
    `/tree` prints the session tree via `FormatSessionTree` (DFS order, active `●` marker, kind/role preview
    incl. `model_change`/`thinking_level_change`/`session_info`, timestamp, `[label]`, and a hint about the
    fullscreen TUI);
    `/settings` (like `/session fork`) only prints the `tui.fullscreenOnly` hint.
  - fullscreen (pi-style): `terminal.go` (`Terminal` interface: `realTerminal` — raw mode, alt-screen, hidden
    cursor, bracketed paste, enhanced key reporting (kitty keyboard protocol disambiguate + xterm
    modifyOtherKeys) enabled on Enter and disabled on Leave; `memTerminal` for tests), `console_windows.go` (UTF-8 console code page on
    Windows) / `console_other.go` (no-op elsewhere), `theme.go`
    (role palette, `dark`/`light`/`mono`, `ARES_THEME`, `NO_COLOR`, truecolor via `COLORTERM`), `width.go`
    (rune widths, SGR-aware `WordWrap`/`Truncate`/`PadRight`/`PadLeft`, `cutCells(text, off, width)` —
    visible column slice `[off, off+width)` with SGR/wide-rune support, `…` at hidden edges and `off == 0`
    identical to `Truncate`; `wrapKeepWords(text, width)` — `WordWrap` that never splits a token wider than
    the line, moving the whole token to its own line), `screen.go` (frame buffer +
    differential render, DEC 2026 sync output, full redraw on resize/Ctrl+L), `editor.go` (multiline editor,
    cursor, history, wrapped frame; `CursorOffset()` = rune offset from the text start including `\n` rows),
    `suggest.go` (slash-command registry + popup + `/sessions`/`/knowledge` argument hints — 13 visible
    commands in `commandSpecs`: help, sessions, session, tree, project, workspace, knowledge, model,
    thinking, agent, evolution, settings, quit (`exit` stays an alias handled in `runCommand`/the line
    switch but is not registered; `/agent [list | <name>]` and `/evolution` have `Immediate: true` and desc
    keys `tui.cmd.agent.desc`/`tui.cmd.evolution.desc`);
    `CommandSpec.Immediate` / `SuggestItem.Immediate` mark commands whose call without arguments opens a
    dialog/menu/info that Enter executes right away; `Immediate: true` on help, sessions, session, tree,
    project, workspace, knowledge, model, thinking, agent, evolution, settings; `quit` is non-immediate (side-effect/exit) so
    an accidental short prefix (`/q`) only inserts `/quit ` and a second Enter exits;
    `buildCommandItems` copies the flag into `SuggestItem`; `templateSpecs` leaves `Immediate=false` (templates
    may need arguments), argument and `@file` items are never immediate;
    `movedCommands` (name → new usage; 16 entries): new→`/sessions new`, import→`/sessions import <path>`,
    use→`/sessions <id>`, resume→`/sessions`, name→`/session name <title>`, task→`/session task <source>
    <ref> [title...]`, clone→`/session clone`, fork→`/session fork`, compact→`/session compact
    [instructions]`, export→`/session export [path]`, copy→`/session copy`, projects→`/project`,
    favorite→`/workspace favorite`, login→`/settings (Providers -> Connect)`, logout→`/settings (Providers
    -> List)`, hotkeys→`/help`;
    `movedCommandUsage(name)` (trimmed, lowercased) returns the new form; `reservedTemplateName` in `app.go`
    returns true for `isBuiltinCommandName(name)` (registry names + `exit`) or `movedCommandUsage(name)`, so
    `loadTemplates` skips prompt templates with any built-in or moved name (templates can never shadow a
    command or the moved hint); `tui.cmdMoved` = `/%s was moved: use %s` / `/%s перенесена: используйте %s`;
    `tui.help` lists the 13 commands in both languages and `tui.cmd.*.desc` / usage strings are updated
    (`tui.sessions.usage`, `tui.session.usage`, `tui.project.usage`, `tui.workspace.usage`,
    `tui.favorite.usage`); `applySuggestEnter` in `app.go`: popup Enter → selected item with `Immediate` →
    `ed.SetText(sanitizeInput(strings.TrimSpace(item.Apply)))`, `updateSuggest()`, `submit()` (command runs
    via the normal path: history without the trailing space, busy handling while a turn runs, editor/popup
    cleared, `runCommand`/dialog; non-immediate item → `applySuggest()` text insertion only; Tab still calls
    `applySuggest()` only). Tests: `internal/interfaces/tui/menu_minimize_test.go`
    (`TestFullscreenSessionsNewRowAndNewCommand` — the unfiltered picker's first row `＋ New session…` and
    `/sessions new` both run the old `/new` (confirm → clear transcript → fresh active session; the next
    message goes to it); `TestLineSessionsNewAndImportUsage` — line `/sessions new` creates an active
    session and bare `/sessions import` prints `usage: /sessions import <path>`;
    `TestFullscreenSessionSubcommands` — `/session details`/`name`/`task`/`clone`/`fork`/`compact`/`export`/
    `copy`, the menu items Link tracker task…, Clone, Fork…, Export, Copy last answer, Compact, and
    no-session errors; `TestLineModeSessionSubcommands` — line `/session` subcommands incl. the `fork`
    hint; `TestLineModeProjectListAndWorkspaceFavorites` — line `/project` prints the list + usage,
    `/workspace favorite add|rm|list` and `/workspace` includes favorites;
    `TestFullscreenWorkspaceFavorites` — `favorite add` without a session, `favorite` list info dialog,
    `/workspace` info with favorites, the `favorites rm` alias, repeat `rm` → not in favorites, missing
    path → usage, `bogus` → usage; `TestSettingsMenuHasNoLogoutItem` — `/settings` has no "logout" item;
    disconnect lives in `/settings` → Providers → List → actions → "Disconnect provider" (confirm → keys
    deleted, `Provider disconnected: X`);
    `TestFullscreenMovedHintRussian` — a moved command (`clone`) prints the localized RU hint in the
    fullscreen TUI); `internal/interfaces/tui/instant_commands_test.go` (`TestImmediateCommandFlags` —
    flags table: immediate dialog/menu/info commands vs non-immediate `quit`, propagation through
    `buildCommandItems`, argument and template items not immediate; `TestFullscreenInstantCommandsEnter` —
    `/` + Enter runs `/help`, full `/settings` + Enter opens the settings menu, `/sett` + Enter opens the
    settings menu, `/sess` + Enter opens the session management menu;
    `TestFullscreenMovedOldCommandsHint` — `/task`, `/import`, `/name` print the `tui.cmdMoved` hint with
    their new form (not "Unknown command"); `TestFullscreenInstantCommandTab` — Tab inserts `/settings `
    text only (the `› /settings ` frame text is awaited, no sleep), Enter then runs the dialog;
    `TestFullscreenInstantCommandBusyWhileRunning` — during a running turn an immediate command shows the
    busy status and keeps the input; `TestFullscreenQuitSuggestionInsertsOnly` — `/qu` + Enter only inserts
    `/quit `, the app stays alive, the second Enter exits), reworked
    `TestFullscreenEnterAppliesSuggestion` (around `/qu`: Enter on the `/quit` popup suggestion only
    inserts `/quit ` and does not send or exit); `internal/interfaces/tui/session_management_test.go`
    (`TestRemovedCommandsReservedTemplateNames` — templates named after all 16 moved names are not loaded
    and every moved command prints the hint in line mode, a normal template survives;
    `TestRemovedCommandsMovedHints` — the moved hints in both modes; `TestSessionsArgCandidates` —
    `/sessions` argument candidates are suppressed for empty input, flags and the `new`/`import`
    subcommands); argument suggestions appear only after a
    non-empty prefix is typed; an empty argument shows no popup, so
    `/sessions ` + Enter opens the picker; `suggestFiles` mode: `Update` delegates
    to `UpdateAt(text, cursor, argFn, files)` with a lazily called `files` provider — only when the cursor is
    inside a token starting with `@` at a whitespace boundary (the token start scans back to whitespace; the
    first rune must be `@`; `user@host` therefore never matches), query = `token[1:cursor]` lowercased,
    `tokenEnd` extends over non-space after the cursor, empty query keeps provider order and stops at 100,
    non-empty query ranks via `fuzzyMatch` (prefix 2 → subsequence 1) then shorter path, lowercased lexical,
    original path, `suggestFilesLimit = 100`, candidates with whitespace or control runes skipped via
    `hasSpaceOrControlRune` (`unicode.IsSpace || isControlRune`); `Apply` = `text[:tokenStart] +
    "@" + path + " " + text[tokenEnd:]`; slash priority only when the whole text starts with `/` and has no
    `\n` (multiline text falls through to files, e.g. `/help\n@ma`),
    `external_editor.go` (`Ctrl+G` external editor: `externalEditorTempPattern = "ares-msg-*.md"`,
    `errNoExternalEditor`, `editorCommandFromEnv(lookup)` — `$VISUAL` (trimmed non-empty) else `$EDITOR`,
    split by `strings.Fields` without quote handling (spaces in paths unsupported), missing → error;
    `envLookup(env)` — nil env → `os.Getenv`; otherwise exact non-empty key → case-insensitive `EqualFold`
    over non-empty env map values (Windows-style) → `os.Getenv` fallback;
    `runExternalEditor(initial, lookup)` — `os.CreateTemp("", pattern)` (0600) written with the editor text,
    deferred `os.Remove`, `exec.Command(name, args..., path)` with inherited stdin/stdout/stderr, returns the
    file content; errors are `fmt.Errorf("%s: %w", name, err)` (editor name + cause, never the message text);
    `fsApp.externalEditorFor()` — test hook `externalEditor` or default: resolves
    `editorCommandFromEnv(envLookup(rt.Env))` BEFORE `term.Leave()` (a missing editor returns
    `errNoExternalEditor` without touching the terminal / alt-screen), then `term.Leave()` →
    `runExternalEditor(initial, lookup)` → `term.Enter()` (its error kept if no earlier error) →
    `scr.Invalidate()`; `openExternalEditor()` — `a.running` → status `tui.fs.busy`;
    errors → error blocks `tui.editor.notConfigured` (missing env) or `tui.editor.failed` with
    `security.MaskURLs(security.Redact(err.Error()))`; success → `ed.SetText(sanitizeInput(text))` (multiline
    preserved, cursor at end), `updateSuggest()`, `scr.Invalidate()`, status `tui.editor.done`
    ("message updated from external editor" / «сообщение обновлено во внешнем редакторе»); dialogs
    capture Ctrl+G before this path),
    `shell.go` (`!command` shell mode: `shellBangTimeout = 60s`, `shellBangMaxOutput = 8000`, i18n
    `tui.shell.empty`/`usage`/`exitCode`/`noExitCode`/`canceled`, `tui.editor.notConfigured`/`failed`/`done`,
    `tui.help.keys` lists `!<cmd>`/`\!`, `Esc Esc — open the session tree dialog` / «Esc Esc — открыть дерево
    сессии (диалог)» and `Ctrl+G — edit the message in $VISUAL/$EDITOR` / «Ctrl+G — редактировать сообщение во
    внешнем редакторе ($VISUAL/$EDITOR)»;
    `runShellCommand(ctx, command, cwd)` — PowerShell `-NoProfile -NonInteractive -Command` with
    `[Console]::OutputEncoding = UTF8; $ProgressPreference='SilentlyContinue';` prefix on Windows, `sh -c` elsewhere, via `selfupdate.RunProcess`,
    output = trimmed `Stdout+Stderr`; `formatShellResult(output, err, lang)` — success: trimmed output or
    `tui.shell.empty`, redacted + `fsutil.TruncateLang(..., shellBangMaxOutput, lang)`; failure:
    `tui.shell.exitCode` with `ExitError.Code` or `tui.shell.noExitCode`; an `*selfupdate.ExitError` with an
    empty output returns only the localized exit-code line (never the Russian `err.Error()`); a
    `context.Canceled` with an empty output uses the localized `tui.shell.canceled`; any other error keeps
    `err.Error()` as the body; otherwise exit-code line + newline + output, redacted + `TruncateLang`;
    `shellWorkingDir(workspace, rootDir)` = runtime workspace else RootDir; `fsApp.shellCwd()` /
    `shellRunnerFor()` with test override `Options.ShellRunner`/`fsApp.shellRunner`),
    `render.go` (header, user/assistant/tool/event blocks, markdown minimum, spinner; `renderer.verboseTools`
    makes `toolStartLines`/`toolResultLines` (now taking `role`) show full args (JSON `json.Indent` when valid)
    and results capped at `verboseToolBlockLimit = 20000` runes; collapsed keeps 200/400 rune `TruncateLang`;
    `[role]` tags prefix tool blocks when `role != ""` (subagents, reloaded history); `Ctrl+O` toggles
    `verboseTools` with status `tui.fs.verboseOn`/`verboseOff`), `dialog.go` (modal
    dialogs: the `Dialog` interface — `Title()`, `Render(width)`, `HandleKey(k) DialogResult` — plus
    `selectDialog` (fuzzy filter over `Label`/`Desc` and card `Sub` lines — `Sub` lines are matched
    word-aware via `subLineMatches` so long id/path/role lines do not give false subsequence hits; N/M
    counter, scroll window, `selectedBg` highlight, `searchHint`/
    `onCtrlF`, `setItems`/`selectValue`/`enterSearchMode`: Ctrl+F (`k.Ctrl && !k.Alt`, rune `f`/`F`)
    calls `onCtrlF` when set else clears the filter and switches the hint to `tui.dlg.hint.search`
    (`Type to filter · Enter — select · Esc — close`, RU «Ввод — фильтр · Enter — выбрать · Esc —
    закрыть») — no separate mode flag; Ctrl+U clears the filter, Enter selects, Esc closes; the hint is
    the bottom border and is clipped to the dialog width; test `TestSelectDialogCtrlFSearchMode` asserts
    the hint and behavior; `selectItem.Sub []string` gives multi-line cards — `itemHeight(i)`,
    `listAvailRows()`, `visibleEnd()`, `visibleCount()`, `listRows()`, `clamp()` by summed heights,
    PgUp/PgDn by `visibleCount()`, mouse hit-testing and highlight cover all rows of a card; horizontal
    scroll `hoff`/`HOff()`/`scrollH()` with `KeyLeft`/`KeyRight` step `dialogHScrollStep = 8`, clamped in
    `Render` to the widest matched line, `cutCells` per line with `…` at hidden edges, `scrollHint`
    (`tui.dlg.hint.scrollX`) appended to the bottom-border hint when the content overflows, `hoff` reset
    on move/setSel/refilter/selectValue/setItems/enterSearchMode/mouse selection), `confirmDialog`
    (safe `No` button first), `infoDialog` (scrollable text; `wrapKeepWords` does not split long
    unbreakable tokens — the whole token goes on its own line and is scrolled by `KeyLeft`/`KeyRight` with
    `hoff`/`HOff()`/`scrollH()` and the same `cutCells`/`scrollHint` clamp) and `inputDialog` (`input.go`: single-line
    input with cursor, editing keys, paste cleaned via `cleanSingleLine`, masked mode showing `*` per rune),
    overlay composition over the frame),
    `folderpicker.go` (reusable folder browser on top of the select dialog: `openFolderPicker(title, startDir,
    onPick, onCancel)` / `openFolderPickerAt(title, dir, onPick, onCancel, notice)` — reopens on each
    navigation step; items `nav:up` (`..`), `nav:home`, `nav:root` (Unix, `dir != "/"`), `nav:drives`
    (Windows), `dir:<path>` subdirectories (directories only; names with `.`, and on Windows with `$`,
    skipped; sorted case-insensitively; a read error sets the `tui.folder.readError` notice in bodyLines and
    keeps the navigation rows), `pick` and `manual`; `openFolderPickerManual` (prefilled input; a
    non-directory shows `tui.folder.notDir` and reopens the input with the entered value; Esc returns to the
    browser), `openFolderDrives` (drive roots from `folderPickerDrives`, Back), `folderPickerStartDir`
    (existing startDir → runtime workspace → home → cwd → `.`); test hooks `folderPickerReadDir` /
    `folderPickerDrives`; `folderpicker_windows.go` (`listDriveRoots` — existing `A:\`..`Z:\` roots) and
    `folderpicker_other.go` (nil)),
    `menu.go` (menu commands, all persisting through `app.Runtime.PersistSettings`: `/settings` chain —
    15 items: "Providers" (`openProvidersList(back)` — submenu `connect`/`list`/`models` + Back, see
    `providers_menu.go`/`providers_connect.go`), "Agents" (`openAgentSettingsListBack(back)` — per-agent
    model/effort and system prompt editor with Back returning to `/settings`; the old `/agent` wrappers keep
    their behaviour), "Default model" (desc = `defaultModelSettingDesc`: `providers.Ref` + `/` + model, e.g.
    `deepseek/deepseek-flash`, plus ` · <effort>` when the global `ARES_REASONING_EFFORT` is set via
    `tui.agent.modelEffortFormat` + `thinkingLabel`;
    `openDefaultModelPicker(back)` — only `connectedVisibleProviders` and visible models: scoped
    `FilterModels` sorted per provider by `providers.SortModelsByID`, `ui_hidden_models` and `models.json` `hidden` skipped via `ModelHiddenForPicker`, the
    current model is shown even when hidden, current provider first, a `current` row is prepended when
    the current model is not listed, hint `tui.defaultModel.hint` in `bodyLines`; pick → `persistModelPreset`
    + `recordModelChange` + `tui.model.selected` status/block + `openDefaultModelEffortPicker(back)` — the
    reasoning effort picker (`tui.defaultModel.effortTitle`: `none` → `tui.defaultModel.effortReset`/
    `effortResetDesc` deleting the key, plus `minimal`/`low`/`medium`/`high`/`xhigh`/`max`, current marked
    `tui.thinking.current`; pick → `persistThinking` + `recordThinkingChange` + `tui.thinking.status` +
    `withRoleWarning(..., "reasoning_effort")` + back; Esc → back without changes) + return to `/settings`
    where the item desc is
    refreshed), "Fallback" (`fallback.go`: desc `tui.fallback.none` or `tui.settings.fallbackDesc` for the
    selected fallback agent = `fsApp.fallbackAgent` else the primary agent; `openFallbackScreen(back)` —
    agent picker with primary first (`✓ ` marks the selected agent) → `openFallbackEditor(agent, back)` —
    chain = `rc.FallbackModels` rows `item:<i>`, "Add model…" (`openFallbackModelPicker`: only
    `connectedVisibleProviders`, `FilterModels` sorted per provider by `providers.SortModelsByID`, `ModelHiddenForPicker`, no duplicates via
    `fallbackSpecBase`/`fallbackChainContains` and no primary model of the agent via
    `agentPrimaryPresetAndModel`; nothing to add → `tui.fallback.noModels`), item actions
    `openFallbackItemActions` (Move up / Move down / Remove), maximum 8 (`maxFallbackModels`,
    `tui.fallback.full` on the 9th), `tui.fallback.empty`/`tui.fallback.hint` in `bodyLines`; saving
    `saveAgentFallback` → `roles.SetAgentFallback` + `PersistSettings(nil, nil)` with
    `backupAgentsFile().restore()` on reload error and the lost-role guard, status `tui.fallback.saved`; no
    `ResetSessionModelOverrides`), language, projects, workspaces, LLM timeout, context window, compaction reserve/keep
    tokens, queue mode → `ARES_QUEUE_MODE`, "Context line", "Permissions"; the old `/settings` items
    `login`, `model`, `thinking`, `baseurl`, `apikeys`, `logout` and `promptURLSetting` are removed — model
    and thinking stay as the `/model` and `/thinking` commands);
    `providers_menu.go` (provider menus over `loadProviderList`: `visibleProviders`, `sortProvidersByConnected`,
    `providerStatusDesc` (safe hint only), `providersConnectedSummary`; `openProvidersList` submenu with
    `back` → `/settings`; `openProviderActions(id, backToList)` — "Connect / change key" (masked →
    `Runtime.SaveProviderKey`), "Check connection…" (`providers_probe_tui.go`), "Choose active key…" (>1
    stored key), "Provider models visibility" (`openProviderModelsVisibility` — service rows
    refresh/hide_all/show_all first, then the models sorted by `providers.SortModelsByID`, back last;
    `SetProviderModelsHidden`/`HiddenModelsSet`; the current global default model is marked `tui.model.current`
    in the row desc, and a model in the fallback chain of the selected agent (`fallbackAgentName()` —
    `fsApp.fallbackAgent` else primary) is marked `tui.providers.modelInFallback` (`fallback (<agent>)`);
    selecting `m:<id>` opens `openProviderModelActions` — select "Model: <id>": "Make
    default" (`persistModelPreset` + `recordModelChange` + `tui.model.selected` + `openDefaultModelEffortPicker(reopen)`
    — the same reasoning effort picker, Esc reopens Models, offered only for a visible
    model of a connected provider, desc `current` for the current default), "Add to fallback" /
    "Remove from fallback" (`fb_add`/`fb_remove` for the selected agent, spec `p.ID+"/"+m.ID`, no
    duplicates and never the agent's primary model; `saveAgentFallback`), "Hide"/"Show"
    (`SetProviderModelsHidden`), Back; a model with `hidden: true` in `models.json` only shows
    `tui.providers.modelHiddenFileNote`), "Use in current session" (models sorted by
    `providers.SortModelsByID`; `persistModelPreset` +
    `recordModelChangeValues`), "Disconnect provider" (`Runtime.DisconnectProvider`, confirm, env-only note,
    "not connected" status); `backToList` reopens the caller's picker);
    `providers_connect.go` (Connect flow: `connectFlow{p, secret, baseURL, model}` copied by value;
    `openConnectProviderPicker` (all providers with base URL incl. `custom`, connected on top with `✓ `,
    `cp:<id>`, `import_opencode` → `openOpenCodeImportPath` back into the picker) → `openConnectKeyStep`
    (masked `promptSecretInput`, empty = current/env/`models.json` `apiKey`, prompt with safe status + key
    hint, `goKeyHint` for `opencode-go`, candidate registered with `RegisterSecret`) → `openConnectBaseStep`
    (masked initial, unchanged keeps raw URL, empty = preset, `validHTTPURL`, error reopens with the typed
    value) → model step or direct probe: when `defaultModelConfigured(rt)` (non-empty `ARES_MODEL` in
    runtime settings env or process env) the model step is skipped and the probe model comes from
    `connectProbeModelFor(cfg, p)` (provider `defaultModel` → first in-scope model → current global model),
    otherwise `openConnectModelStep` (scoped models `m:<id>` sorted by `providers.SortModelsByID`, `__custom` input, back to base) →
    `startConnectProbe` (async probe via `Runtime.ProbeProviderWithKeyAt(ctx, id, model, st.baseURL, secret)`,
    waiting dialog "Cancel check", `cancelProviderProbe` clears `connectProbe` and bumps seq, late results
    dropped) → `finishConnectProbe` (main goroutine only: failure saves NOTHING, error block with masked
    reason + status, reopens key step with empty field; success with a configured default model: only
    `SaveProviderKey(providerID,"",candidate)` when a key is present, no `PersistSettings`, no
    `recordModelChangeValues`, `refreshContextStats`, status/block `tui.providers.connectVerifiedKeep`,
    reopens `openProvidersList(back)`; fresh setup success: `applyProviderKeyThenPersist` with
    `SaveProviderKey(providerID,"",candidate)` when a key is present else `PersistSettings` of
    `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`,
    `providerID = providerPresetIDForEndpointList(list, api, baseURL)`, then `recordModelChangeValues`,
    `Connected and verified` status/block + `withRoleWarning`, reopens `openProvidersList(back)`);
    `openConnectedProvidersPicker`/`openModelsProviderPicker` (only `Connected` visible providers in catalog
    order, `lp:<id>`/`mp:<id>`, empty → `noneConnected` status + back to the Providers submenu);
    `fsApp.connectProbe *connectProbeRequest` read/written only in the main goroutine and cleared by
    `cancelProviderProbe`); `providerkeys.go` (named key manager code, no `/settings` entry anymore; direct
    tests): `openKeysDBRead(rt)` opens an existing `ares.db` read-only
    (`ok=false` when the file is absent — read paths (`openAPIKeysPicker`,
    `openProviderKeysManager`, `openProviderKeyChooser`) never create the DB), `openKeysDB` for writes;
    `storeDefaultProviderKey(rt, providerID, secret)` (update or add
    key `default`, make it active, delete legacy `AI_API_KEY`/`ARES_API_KEY` rows),
    `refreshProviderKeys()` (`rt.RefreshProviderKeys`, errors via `addError`);
    `applyProviderKeyThenPersist(rt, providerID, mutate, updates, deletes)` (Connect/`/model` key writes):
    takes `snapshotProviderKeys` (secrets + active name) of the bucket, runs the key mutation, then
    `PersistSettings`; if either fails the prior keys are restored best-effort (`restore`) —
    the key write and the settings write are NOT one DB transaction; Connect buckets the key by its
    finally edited provider/base URL (`providerPresetIDForEndpointList` — matched preset or `custom`);
    `openAPIKeysPicker(back)` — provider picker over the loaded list skipping `custom` and empty `BaseURL`
    (desc `tui.keys.providerNone` `no keys` or `tui.keys.providerSummary` `%d keys · active: %s`) + Back →
    `openProviderKeysManager(p, back)` — key rows `[active] name` (`tui.keys.activePrefix`,
    desc `tui.keys.keyDesc` `hint · updated <timestamp>`) plus `＋ Add key…`, `Rename…`, `Delete…`, `Back`
    (`Rename…`/`Delete…` first open `openProviderKeyChooser`); selecting a key opens
    `openProviderKeyActions`: `Make active` (`SetActiveProviderKey`), `Update secret…` (masked
    `promptSecretInput` → `UpdateProviderKey`), `Rename…` (`RenameProviderKey`), `Delete…`
    (`confirmDeleteProviderKey` — confirmation, default No → `DeleteProviderKey`); `Add key…`
    (`startAddProviderKey`) asks the name (prefilled `default`) then the secret (masked, non-empty);
    every mutation calls `refreshProviderKeys` and reopens the manager; secrets are never shown (only the
    hint); every successful mutation shows a status line (`tui.keys.added`/`updated`/`renamed`/`deleted`/
    `activated`); tests: `internal/interfaces/tui/providerkeys_test.go` (`TestAPIKeysManager`,
    `TestAPIKeysManagerRussian`, `TestConnectEditedBaseURLStoresCustomKey`,
    `TestSettingsReadDoesNotCreateDB`, `TestConnectKeyRollbackOnPersistFailure`) plus
    `providers_connect_test.go` and adapted menu/providers_config tests;
    provider list for menus: `loadProviderList(rt)` → `providers.Load(rt.SettingsDir)` (on error returns
    `providers.Presets()` + the error); `fsApp.providerList()` shows a localized
    `tui.providers.loadError` (error text masked via `security.MaskURLs(security.Redact(...))`) in the
    transcript via `addError` and returns the built-in presets; `findProvider(list, id)` (case-insensitive);
    `providerDisplayName(list, provider, baseURL)` = `MatchIn` name else the API;
    `/model [provider/model]` — `resolveModelArg(cfg, list, arg, lang)` on the loaded list: (a) the whole arg
    equals a model of the current provider (`providers.MatchIn`/`ModelsForIn(list, …)`, e.g.
    `openai/gpt-4o-mini` under OpenRouter or a `models.json` provider model) → only `ARES_MODEL` plus the
    current provider's `Provider.APIKey`; (b) `presetID/rest` with `findProvider(list, left)`, id != `custom`
    and non-empty base URL → `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` plus the preset's `Provider.APIKey`
    (empty rest → `tui.model.emptyAfterPreset` error, nothing written); (c) otherwise the whole arg is
    `ARES_MODEL` for the current provider (so `custom/foo` cannot write an empty base URL; current provider's
    `APIKey` if matched); `persistModelArg`/`persistModelPreset`: non-empty `models.json` `apiKey` →
    `storeDefaultProviderKey` (active `default` key in `provider_keys`, legacy rows deleted) +
    `RefreshProviderKeys`; picker: models of loaded
    providers with a non-empty `baseUrl` and id != `custom` only (a `models.json` override of `custom` with
    `models` creates no picker rows; use `/model <model>`/picker "custom…" for a current-provider model),
    filtered by scope (`providers.FilterModels(cfg.ScopedModels, p.ID, p.Models)`) and sorted per provider
    by `providers.SortModelsByID` (a provider with zero
    in-scope models contributes no preset rows; explicit `/model <arg>` is not scope-limited)
    (current/default markers via `modelItemDesc`) + current row if unlisted (kept when the current model is
    outside the filtered list, no duplicate) + "custom…"
    (`persistModelOnly`: only `ARES_MODEL`, no key change, prefilled with the preset default or the current
    model); `persistModelPreset` refuses `p.ID == "custom"` or an empty/whitespace `BaseURL`
    (`tui.login.baseInvalid` error, nothing written); `/thinking [minimal|low|medium|high|xhigh|max|off]` — picker
    unset/minimal/low/medium/high/xhigh/max, `off`/`none`/`unset` deletes
    `ARES_REASONING_EFFORT`; Connect (`providers_connect.go`) replaced the old `/settings` "Provider
    connection" wizard and `logoutFlow`: `finishConnectProbe` is the only place that writes keys/settings
    (after a successful probe; candidate key from `st.secret`, else the provider `apiKey` from
    `models.json`, else no key — stored as active `default` via `SaveProviderKey(providerID, "", secret)`
    where `providerID = providerPresetIDForEndpointList(list, api, st.baseURL)`; when a default model is
    already configured `defaultModelConfigured(rt)` only the key is saved and `Connected and verified: %s ·
    default model unchanged` (`tui.providers.connectVerifiedKeep`) is shown; fresh setup additionally
    persists `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`, calls `recordModelChangeValues` and shows a
    `Connected and verified` status with `withRoleWarning`); a failed probe writes nothing and reopens the
    key step;
    `cmdProjects`/`cmdLogin`/`cmdHotkeys` are removed (absorbed by `/project`, the `/settings` Providers →
    Connect flow, `/help`);
    `/session` (`menu.go` `cmdSession`): without an argument — the "Session management" action menu
    (`tui.dlg.session.actions.title`) with Details (`FormatSessionDetails` info; also adds "session model:
    provider/model · masked base URL" and "session thinking: <level|(unset)>" lines when
    `ActiveSessionSettings` reports overrides), Rename… (`inputDialog` → `renameCurrentSession`, same as
    `/session name`), Projects… (`cmdProject("")` toggle picker), Add workspace… (`openFolderPicker`
    (start `rt.Workspace`) → `addSessionWorkspaceArg`), Remove workspace… (select over explicit `Workspaces`, `tui.session.noWorkspaces`
    message when none → `removeSessionWorkspace`), Link tracker task… (`inputDialog` → `cmdTask`),
    Clone (`cmdClone`), Fork… (`cmdFork`), Compact (`cmdCompact`), Export (`cmdExport`), Copy last answer
    (`cmdCopy`), Close; with an argument `sessionSubcommand` parses `details`, `name` (raw rest →
    `cmdName`), `project <name|none>` (`applyProjectArg`), `workspace add|rm <dir>`
    (`addSessionWorkspaceArg`/`removeSessionWorkspaceArg`; a missing directory argument prints
    `tui.session.usage`), `task` (`cmdTask`), `clone` (`cmdClone`), `fork` (`cmdFork`), `compact`
    (`cmdCompact`), `export` (`cmdExport`), `copy` (`cmdCopy`), otherwise `tui.session.usage`; the same
    subcommands work in line mode (`tui.go`); `/session` with no session prints `tui.session.noSession`;
    `/session name [title]` — `sanitizeSessionTitle` (`security.Redact` + `fsutil.CutRunes(…, 200)`; empty →
    `tui.name.empty` error) then `Storage.AddSessionInfo` (appends a `session_info` entry to the active branch
    and updates the session `Title`);
    session entry recording helpers: `appendModelChangeEntry`/`appendThinkingChangeEntry` (no-op when store
    is nil or session id is empty), `fsApp.recordModelChange`/`recordModelChangeValues`/`recordThinkingChange`
    (write the entry, show the error and keep the global setting on failure, then `reloadCurrent`);
    `recordModelChange` uses the resolved primary-role provider/model/base URL (`Roles.PrimaryRole()`, fallback
    `rt.Config`), so `/model` (arg or picker choice) records the provider default base URL / role-level base URL
    from env/`agents.json`/`roles.json`, while the `/settings` Providers → Connect flow records its applied values via
    `recordModelChangeValues` — also called after `/thinking` (arg or picker) and `/session name`
    (`AddSessionInfo`); `/session export [path]`
    — `ExportSession(store, s, workspace, workspaceExplicit, rootDir, dataDir, knowledgeDir, arg, lang)`:
    default directory = session's first effective workspace unless the runtime workspace was explicit
    (`Tctx.WorkspaceExplicit`), else the runtime workspace; default file `<dir>/<sessionID>.html`; `.jsonl` =
    session header line (`type:"session"`, id, title, role, `project` legacy mirror, `projects`, `workspaces`, `workspace_names`, created_at) +
    `GetMessages` (visible active branch), else escaped HTML; real-path guard: target and each root resolved
    via `builtin.RealpathOfNearestExisting`, target must be inside the deepest matched real root (effective
    workspaces + runtime workspace + ARES root; `builtin.IsOutside`), not inside real `dataDir`/`knowledgeDir`
    (`builtin.IsInsideDir`), and `.git`/`.env*` segments (`protectedExportTarget`) are checked only relative
    to that matched root (real and lexical) so ancestors like `.env-backups` are allowed; atomic write with
    parent dirs; `/help` — info dialog with the command lines (`CommandSpecs` + `templateSpecs`) and the
    `tui.help.keys` section (info; the old `/hotkeys`); URL masking in display/errors: `displayURL`
    (`security.MaskURL`), fullscreen `addError` applies `security.MaskURLs`, and line-mode
    `/model`/`/session export`
    errors use `security.MaskURLs(security.Redact(...))`),
    `roleOverrideWarning`/`withRoleWarning` — after `/model`, `/thinking`, the Connect flow,
    base URL and timeout in
    `/settings` (also line-mode `/model`/`/thinking` via `withRoleWarningText`) a warning with the primary
    role's effective value is appended to the status when the role still differs from the global config
    (precedence: per-role env `ARES_<ROLE>_*` > `agents.json` > legacy `roles.json` > global `ARES_*`; fields model, provider,
    base_url masked, reasoning_effort, llm_timeout),
    `/tree` (`app.go`: `cmdTree` opens fullscreen `treeDialog` in `treedlg.go` over all entries built by
    `buildTreeForest` (cycles safe) and `flattenTreeVisible` (filter/fold/ancestor connectors); row layout
    `connector + fold + marker + role + preview … right` — `treeConnector` (`├─`/`└─`/`│`, capped at
    `treeMaxDepth=10` with `…`), fold glyph `▾`/`▸ +N`, markers `◉` current leaf (`LeafID`, accent bold),
    `●` active branch, `○` outside; `treeRolePrefix` localized role names `tui.tree.role.*`, previews from
    `treeEntryFullText`, right column `treeEntryRight` (`treeTime` HH:MM:SS from ISO stamps else sanitized
    `shortTimestamp`, plus `[label]`); preview is truncated with `…` before the right column when width is
    tight; render helpers reuse `dialogBorder`/`dialogRow`; keys: ↑/↓ PgUp/PgDn Home/End, printable typing
    substring search over role/preview/label, Backspace, Ctrl+O filter cycle `all` → `no tools` →
    `user only` → `labeled` (children of hidden entries lifted to nearest visible ancestor), ←/Alt+← fold
    expanded node else parent, →/Alt+→ unfold else first child, Enter picks entry ID (opens the action
    dialog), Esc clears search then closes (Ctrl+C as Esc); header shows title, filter mode, `N/M` counter
    and `Search: …`; hint `tui.dlg.hint.tree` (short: search, `Ctrl+O` filter and `Esc` fit a 72-column dialog);
    selection is kept by entry ID across filter/search changes while visible (else first row); mono theme
    marks the selected row `> ` (no background); truncated rows are padded to the cell width;
    `FormatSessionTree(entries, active, labels, leafID, lang)`
    for line mode uses the same connectors/roles/markers/time and label without interactivity; action dialog
    `openTreeEntryAction`: "Edit text and switch" for user messages (`SetSessionLeaf(entry.ParentID)`,
    `Editor.Clear` + `InsertString` so the text is sanitized via `sanitizeInput`, send creates a new branch),
    "Switch here" (`SetSessionLeaf`), "Switch and summarize old branch" (`switchBranch` goroutine +
    `finishBranchSwitchFor(sid, active, st, res)` async like `/session compact`, cancelable, appends the
    summary note to the owning session's blocks and sets the status only for the active session), "Set label…"
    (`inputDialog`, empty clears, `SetEntryLabel`); no session/empty entries messages),
    `/sessions` (`new`/`import`/`<id>`), `/session` (`app.go`; the old `cmdResume`/`onResumePicked`/
    `cmdSelectSession` and the `/use`/`/resume` registry entries are removed; `cmdProjects`/`cmdLogin`/
    `cmdHotkeys` are removed too): `/sessions` (`cmdSessions`): `new` (alone → `cmdNew`: fullscreen confirm
    with an active session then `resetSession` clears the transcript and creates a fresh active session;
    line `createActiveSession` + `tui.session.newInfo`), `import <path>` → `cmdImport` (the rest as path; a
    bare `import` → `resolveImportPath` empty arg → `tui.import.usage`), a single bare non-`--`
    token is treated as a session id → `useSession(id)` (primary-capable check `IsPrimaryRole`,
    `tui.sessionNotFound` error, transcript reload, `tui.sessionLoaded`, runs under its own saved role);
    a multi-word argument without `--` is parsed as a filter
    (invalid syntax → localized filter parse error); otherwise (no arg or filters) a select dialog over
    sessions ordered by `orderSessionsForPicker` and rendered by `sessionPickItem` (waiting → running →
    recent, `? `/`● ` markers) via `sessionItem` — 3-line cards: `Label` = title + ` · ` +
    `sessionTimeLabel(UpdatedAt)` (local `YYYY-MM-DD HH:MM`, `revertTimeLabel`; empty title falls back to
    the id), `Desc` = `""`, `Sub` = [`sessionCardLinks(store, s)`, `id: <id> · <role>`], `Value` = id;
    `sessionCardLinks` joins `project: …`, `workspace: …` (named workspaces), `paths: …`
    (`store.EffectiveWorkspaces` fallback `s.Workspaces`, `; `-joined), `task: …` (source:ref title) with
    ` · ` or `—`; `appendItemLine(it, extra)` appends ` · extra` to the last `Sub` line (or `Desc` when
    `Sub` is empty) and does not mutate the original slice; `sessionPickItem` prefixes `? `/`● ` and appends
    `waitingDesc`/`runningDesc` via `appendItemLine`; the picker sets `hint` =
    `tui.sessions.pickerHint`, `searchHint` = `tui.sessions.searchHint` and `onCtrlE` (ignored on the New
    row and empty values) → `openSessionDataMenu(id, back)` (reopens the picker via
    `cmdSessions(trimmed)` when returning); the unfiltered picker gets a first row
    `＋ New session…` (`tui.sessions.newRow`/`tui.sessions.newRowDesc`, value `newSessionPickerValue`, one
    line), a
    filtered picker has no such row → `onSessionPicked` (the New value → `cmdNew`; a session id →
    `openSessionActions` select
    ("Use session" → `useSession`; "Rename…" → `inputDialog` + `renameSession`/`sanitizeSessionTitle`
    (redact + 200 runes, empty → `tui.name.empty` error) + `Storage.RenameSession`, updates
    `a.current.Title` when it is the current session; "Delete" → `confirmDeleteSession` with default `No` →
    `Storage.DeleteSession` cascade of subagent sessions; after the delete (also on error/partial delete
    and cascade) the current session is re-checked via `GetSession` and `a.current` is reset when the
    current session (or a descendant via cascade) was removed; "Cancel" no-op; Esc cancels));
    `session_data.go` (`openSessionDataMenu(id, back)` — "Session data" select with
    `tui.sessions.dataTitle`, items Rename…/Projects…/Workspaces…/Back; Rename uses `inputDialog`
    (`tui.dlg.resume.rename.title`/`tui.resume.rename.prompt`, initial title) → `renameSession` → `back()`,
    Esc reopens the menu; `openSessionDataProjects(id, back)` — `sessionProjectChoices`, `[x]`/`[ ]`
    toggles via `RemoveSessionProject`/`AddSessionProject`, `project.removed`/`project.selected` statuses,
    empty → `tui.project.emptyHint` + `back()`; `openSessionDataWorkspaces(id, back)` —
    `sessionWorkspaceChoices`, toggles via `RemoveSessionWorkspaceName`/`AddSessionWorkspaceName`,
    `workspace.nameRemoved`/`nameAdded` statuses, empty → `tui.sessions.data.noWorkspaces` + `back()`;
    each toggle reopens the same list; `applySessionLinks(updated)` refreshes `Projects`/`Project`/
    `WorkspaceNames`/`UpdatedAt` IN PLACE on `a.current` when the edited session is current, without
    swapping the pointer so a running turn/background runtime is untouched; metadata edits are allowed
    while the session is running); shared helpers
    `applyProjectCommand` (`list` → `showProjectLinks`/`FormatProjectLinks`, `none`/`-` → detach all via
    `SetSessionProjects(id, nil)`, `rm <name>` → `RemoveSessionProject`, otherwise `AddSessionProject`),
    `openProjectTogglePicker` (`sessionProjectChoices`: active projects + already linked archived ones,
    `[x]`/`[ ] name` rows with `projectDescWithArchived`, "Detach all"/"Close"; toggling adds/removes and
    reopens; the empty hint `tui.project.emptyHint` points to `/settings`),
    `addSessionWorkspaceArg`/`removeSessionWorkspaceArg` (name = registry workspace if `GetWorkspace` finds
    it / it is linked — `AddSessionWorkspaceName`/`RemoveSessionWorkspaceName` — else raw dir via
    `AddSessionWorkspace`/`RemoveSessionWorkspace`; used by `/workspace`, `/session workspace` and the
    `/session` menu; the menu's "Add workspace…" opens `openFolderPicker` (start `rt.Workspace`) → 
    `addSessionWorkspaceArg`), `openWorkspaceTogglePicker` (`sessionWorkspaceChoices`: active + linked
    archived named workspaces, `[x]`/`[ ] name` with path and `(archived)`, "Add directory…" via
    `openFolderPicker`, "Detach all", "Details",
    "Close"), `showWorkspaceInfo` (`FormatWorkspaces(explicit, named, effective)` + `FormatFavorites`),
    `detachAllSessionWorkspaces`, `renameCurrentSession` (used by
    `/session name` and the `/session` Rename action), `cmdFavorite` (called from `cmdWorkspace` for
    `favorite`/`favorites add|rm|list`, no session needed), `cmdProject` (no arg → `openProjectTogglePicker`),
    `cmdWorkspace` (`list` → `showWorkspaceInfo`, `add`/`rm` via the arg helpers, `favorite` → `cmdFavorite`);
    the `/session` menu's "Projects…" action opens `cmdProject("")` (the toggle picker);
    `manage.go` (fullscreen registry managers reachable from `/settings`): `openProjectsManager` (active
    list, "＋ Add project…" → `startAddProject` name → `openAddProjectPathsStep` (select "Project paths":
    `rm:<dir>` selected directories, "＋ Add directory…" via `openFolderPicker`, "Done", "Back";
    `appendFolderOnce`/`removeFolder` dedup by `app.SamePath`) → `openAddProjectWorkspacesStep(name, dirs,
    ...)` (toggle list; skipped when no active workspaces) → description `AddProject`; "Archived (N)…" →
    `openArchivedProjects` → "Restore", "Back"), `openProjectActions`
    ("Edit description…" `SetProjectDescription`, "Paths…" → `openProjectPaths` (directory editor:
    `edit:<path>` rows call `openProjectChangeDirTo`, "add" via `openFolderPicker` + `tui.manage.pathAdded`
    (duplicates reopen silently), "remove" → `openProjectRemoveDir` (`target:<path>`, last directory without
    workspaces → `tui.manage.project.lastDirRequired`), "change" → `openProjectChangeDir` (`target:<path>`) →
    `openProjectChangeDirTo` via `openFolderPicker` + `tui.manage.pathChanged`; `SetProjectPaths`),
    "Rename…" `RenameProject`, "Archive" `SetProjectArchived`, "Back"),
    `openWorkspacesManager` (active list, "＋ Add workspace…" → `startAddWorkspace` name → `openFolderPicker`
    (start `rt.Workspace`) → `AddWorkspace`, "Archived (N)…" → "Restore", "Back"), `openWorkspaceActions`
    ("Change path…" `openFolderPicker` (start `ws.Path`) → `SetWorkspacePath`, "Rename…" `RenameWorkspace`,
    "Archive" `SetWorkspaceArchived`, "Back"),
    `promptManageInput`/`manageStatusOK`/`backItem`; no delete action in the UI;
    `runCommand` default handles `movedCommandUsage(cmd.Name)` with the localized `tui.cmdMoved` error block
    `/%s was moved: use %s` before `tui.unknownCommand` (line mode `default:` prints the same hint);
    `/sessions import <path>` (`cmdImport`) →
    `importSessionFile(rt, current, arg, lang)`: `resolveImportPath` (empty arg → `tui.import.usage`;
    absolute → `filepath.Clean`; relative → joined to `defaultImportDir`: the session's first effective
    workspace unless `Tctx.WorkspaceExplicit`, else runtime workspace, else `tui.import.noWorkspace`) →
    `sessionimport.ParseFile` (external Pi JSONL/directory and OpenCode SQLite v2/v1, read-only) →
    `importExternalSessions` (`storage.ImportSessionData` per session; role = `rt.Primary` or the
    `RoleHint` when `IsPrimaryRole`; one session switches with `tui.import.done`, several show
    `tui.import.multiDone` with up to 5 ids/titles and do not switch) or, when the file is not external
    (`ErrNotExternal`/missing), the ARES JSONL path `Storage.ImportSessionFromJSONL`, then returns the
    session to switch to only when its role equals
    `rt.Primary` (`tui.import.done`), otherwise prints `tui.import.doneOtherRole` with the role and does
    not switch (`cmdImport` sets `a.current` when non-nil); `/session copy` (`cmdCopy`) → `requireSession`
    (`tui.copy.noSession`) → `GetMessages` → `lastAssistantMessage` (last `assistant` message with
    non-blank `Content`; none → `tui.copy.empty` error) → `clipboardWrite` (package var defaulting to
    `writeClipboard`, overridden in tests; `writeClipboard`: Windows `cmd /c clip`, darwin `pbcopy`,
    otherwise first found of `wl-copy`, `xclip -selection clipboard`, `xsel --clipboard --input`;
    returns `errNoClipboardUtility` when none; clipboard errors are localized by `clipboardError` —
    missing utility `tui.copy.noUtility`, utility failure `tui.copy.failed` — and never include the
    message text)),
    `app.go` (layer layout: header / transcript viewport / popup / editor / footer, the dialog overlay is drawn
    on top of the ready frame; key handling, agent turn in a goroutine with context cancel, coalesced redraw,
    commands opening dialogs or writing into the transcript; key loop: `dec` (`term.NewDecoder(t.In())`),
    `keyPending`, `requestKey()` (starts a goroutine calling `dec.Next()` and sending `keyMsg` on `a.keys`;
    no-op when `quit`/`keyPending`/`dec == nil`; select also watches `quitCh`), `consumeKey(km)` (clears
    `keyPending`, handles the key, then requests the next one only when `km.err == nil && !a.quit`); both
    the main select and `drain()` use `consumeKey`; the next key is requested only after the current one is
    handled, so the demand-driven decoder has no read in flight while a key is processed (this is what lets
    the external editor own stdin); Ctrl+G → `openExternalEditor()` (test hook `externalEditor`);
    mouse: `handleKey` intercepts `KeyMouse` before dialogs/editor and calls `handleMouse`; with a dialog
    open, `handleDialogMouse` ignores clicks outside `dlgRect` (the dialog rectangle saved by
    `overlayDialog`/`layoutDialog`, computed from the same centered opaque overlay rows), ignores the right
    button (no-op: it is not Esc, does not close/cancel and is not passed to dialogs), and delegates to an
    optional `mouseDialog` interface (`HandleMouse(k, relCol, relRow, w, h) bool`) implemented by
    select/confirm/info/input/tree dialogs; dialogs that can finish from a click (repeat click on the
    selected row, confirm button) return a pending `DialogResult` via `takeMouseResult` (`mouseResultDialog`)
    and `finishDialog` closes them; release events are ignored (no drag); on the main screen wheel scrolls
    the transcript by 3 lines (`scrollBy`), right and left clicks are no-ops (right no longer acts as Esc);
    `submit()` handles shell mode before the busy
    check and command parsing: a trimmed text starting with `\!` strips the backslash and continues as a
    normal message, `!` calls `submitShell`: when `a.running` it sets `tui.fs.busy` and keeps the editor
    text; an empty command pushes history `!`, clears the editor/suggest and adds an error block
    `tui.shell.usage`; otherwise it pushes history `!<cmd>`, clears, adds a `$ <cmd>` plain block, sets
    `a.running = true`/`runQueue = nil` and a cancelable context, and runs `shellRunnerFor()` in a goroutine
    reporting `turnResult{shell: &shellResult{command, text: formatShellResult(...), failed: err != nil &&
    trimmed output empty}}` on `a.done`; `finishSessionTurn` dispatches `res.shell` to
    `finishShellFor(sid, active, st, res)`, which adds the result block (`blockToolResult`, or `blockError`
    when `failed`) and, when the session id is non-empty, appends a user message `"$ "+command+"\n\n"+text`
    to that session's active branch via `Storage.AddMessage` (add error shown; a session is never created
    without one) and calls `reloadCurrent` only for the active session; Esc/Ctrl+C cancel the active
    context via `cancelTurn` (the result still formats as a no-exit-code error; background shells keep
    running). Double-Esc state: `lastIdleEsc`,
    `nowFn`/`now()` (test clock; defaults to `time.Now`) and `doubleEscWindow = 500ms`; `case term.KeyEsc`:
    popup visible → `sg.Reset()` + clear timestamp; `a.running` → clear timestamp + `cancelTurn()`; editor
    non-empty → clear timestamp and no-op; idle/empty → a second Esc with `now.Sub(lastIdleEsc) <=
    doubleEscWindow` clears the timestamp and calls `cmdTree()` (the `/tree` dialog; without a session
    `cmdTree` shows the no-session error), otherwise `lastIdleEsc = now` (so a later Esc after the window
    only restarts the countdown); dialogs handle Esc in their own path (returning early, never reaching this
    case). Queue/steer submission while a turn
    runs — see the keys section below; `updateSuggest()` calls
    `sg.UpdateArgs(ed.Text(), ed.CursorOffset(), a.argCandidates, a.fileCandidates)` (`Update`/`UpdateAt` are
    kept as `[]string` wrappers over `UpdateArgs`); `ArgItem{Value, Label, Desc}` is an argument candidate
    (Label in the popup, Desc the description); `argCandidates(cmd)`: `sessions` → primary-capable sessions from
    `ListSessions`, ordered by `orderSessionsForPicker` (waiting → running → `UpdatedAt` desc, tie id)
    and rendered by `sessionArgItem` (keeps the one-line popup form `[marker ]id — title` with description
    `role · updated · links` and the `? `/`● ` marker prefix, unlike the 3-line picker cards); no
    candidates for an empty argument, flags (`--…`) or prefixes of the `new`/`import` subcommands
    (`strings.HasPrefix("new", first)` / `strings.HasPrefix("import", first)`), so Enter runs the subcommand
    instead of inserting the first session,
    `/knowledge` → notes as `id — title` with description built from non-empty parts (`tags`, `updated`)
    joined with ` · ` — when a note has no tags the description starts with `updated` and has no leading
    separator; the argument popup filters over both value
    and label, applies `/cmd value ` (trailing space) and is hidden when the typed argument exactly matches a
    candidate (trimmed, case-insensitive — Enter then executes the command);
    `fileCandidates` roots = `workspaceRoots(rt, current)` (in `images.go`, shared with image attachments):
    explicit runtime workspace (`Tctx.WorkspaceExplicit`) first, then
    the session's `EffectiveWorkspaces` (each root `filepath.Clean(strings.TrimSpace(d))`, empty/`"."` dropped,
    dedup exact + `EqualFold` on Windows); if there are no roots —
    `rt.Workspace`, and if that is empty — `rt.RootDir`; `filepath.WalkDir` skips `.git`/`node_modules` dirs
    (`EqualFold`), non-regular files (symlinks, junctions,
    etc.) and paths with whitespace or control runes (`hasSpaceOrControlRune`); root 0 label/apply is the relative forward-slash path, other roots use the
    absolute forward-slash path; `fileCandidateCap = 2000` files total; cache keyed by `strings.Join(dirs,
    "|")` with TTL `fileCandidateTTL = 3s`; result sorted case-insensitively by label; `applySuggest` sets
    `a.ed.SetText(sanitizeInput(text))` — an accepted candidate is sanitized (escape/control sequences
    stripped) and `SetText` moves the editor cursor to the end of the text);
    `images.go` (TUI image attachments): `workspaceRoots(rt, current)` (explicit workspace → session
    `EffectiveWorkspaces` → `rt.Workspace` → `rt.RootDir`, dedup exact/`EqualFold` on Windows);
    `imageExtensions` = `.png .jpg .jpeg .gif .webp` (case-insensitive); `imageRefName(token)` matches a
    `@<path>` token whose extension is an image extension; `resolveImageFile(ref, roots)` — absolute path as
    given (regular file only), otherwise the first existing regular file under `roots`;
    `scanImages(rt, current, text, lang)` collects `@<path>` image tokens from `strings.Fields(text)` (so
    tokens with spaces/quotes do not match; non-image `@refs` and missing non-image refs are ignored),
    errors: more than `llm.MaxImagesPerMessage` → `tui.image.tooMany`, a missing/unreadable/unsupported/too
    large file → `tui.image.loadFailed` (with the ref and the error text); returns `([]llm.Image, []string
    names, error)`; the message text is not modified. Fullscreen `app.go` `submit()`: plain text and
    template-expanded text are scanned (`scanImages`) BEFORE `PushHistory`/editor clear/`sg.Reset`/`startTurn`;
    an image error adds an error block and leaves the editor text and input history untouched (no turn
    starts); `startTurnWith` builds the user display block as text + a display-only
    `\n` + `tui.image.block` (`[image: <name>]`) line per image and passes `agent.RunOptions.Images`;
    queue/steer branch does not scan images (`shortcut: queued messages do not attach images`); line mode
    (`tui.go`): the same `scanImages` on the submitted text, a load error is printed via `tui.error` with
    `security.MaskURLs(security.Redact(err.Error()))` and skips the turn; the same `tui.image.block` markers
    are printed only after a successful `PrepareRun` and `NewAgentSystem`, right before `system.Run`;
    `RunOptions.Images` is passed to `system.Run`; tests:
    `internal/interfaces/tui/images_test.go` (`TestFullscreenImageAttachment`,
    `TestLineModeImageAttachment`, `TestScanImagesResolution` — root order, absolute paths, non-image and
    missing refs ignored, too many/load-failed errors; `TestSubmitPreservesInputOnImageError` — a failed
    image load keeps the editor text and history and shows an error block).
  - stage 2b (done): modal dialogs are a separate overlay layer — centered, ~85% of the terminal width
    (`dialogWidth`: never narrower than 72 columns on terminals of ~85+ columns, never wider than
    `terminal − 2`, min 20), at most ~85% of the terminal height (`overlayMaxRows`, min 3 rows), drawn
    after the frame so the frame stays visible around them; all dialog lines are exactly frame-wide.
    Rows covered by a dialog are opaque across the full terminal width (`overlayFrameLine` = blank spaces
    up to `x` + dialog line + reset + blank spaces to `termW`), independent of the background frame: while
    the dialog itself is unchanged those frame rows are identical between draws, so `Screen.Render`'s diff
    skips them even when the transcript/spinner under the dialog changes (open dialogs do not flicker or
    drift during a running turn; `dialog_stream_test.go` checks this with a virtual screen); closing or
    changing the dialog repaints those rows (background returns). While
    a dialog is open it captures all keyboard input (editor, suggestion
    popup and transcript scrolling are unavailable) and only one dialog can be open; Ctrl+C inside a dialog
    behaves as Esc. Commands on dialogs: `/help` (info with commands + `tui.help.keys`), `/sessions` (select →
    `openSessionActions`: Use session / Rename… / Delete / Cancel; the `＋ New session…` row → new-session
    confirm), `/knowledge [query]` (select → info with the note), `/project` (toggle picker `[x]`/`[ ]`),
    `/workspace` (named workspaces toggle picker + "Add directory…" folder browser, "Detach all", "Details", "Close"),
    `/agent` (select over `PrimaryAgents()` with `✓ ` current marker + "Agent settings…"/"Close"; settings
    list over all `rt.Roles.Order` agents → actions → model picker → effort picker; see `agent.go` below),
    `/sessions new` with an active session (confirm), `/session` management menu
    (select → Details / Rename… / Projects… (toggle picker) / Add workspace… / Remove workspace… /
    Link tracker task… / Clone / Fork… / Compact / Export / Copy last answer / Close), `/session fork`
    (select a user message), `/tree` (session tree), `/settings` "Providers" (submenu Connect/List/Models:
    Connect = provider picker → masked key → Base URL → model → background probe; List = connected providers
    → actions menu incl. Disconnect confirm; Models = connected providers → model visibility), "Agents"
    (agent list → actions → model picker → effort picker, Back returns to `/settings`), "Projects"/"Workspaces"
    (registry managers: lists, add/edit prompts; archive/restore apply immediately without confirm
    dialogs), Ctrl+C on an empty editor (confirm exit; `Yes` leaves with `Leave()` and code 0).
  - commands (registry `commandSpecs` in `suggest.go`, 13 builtins: the list feeds the popup, `/help` and
    argument hints; static `tui.help` must list all registry commands — `TestStaticHelpListsAllCommands`;
    the 16 moved commands are not registered and are answered by the localized `tui.cmdMoved` hint in
    both modes; prompt templates with built-in names, `exit`, or any moved name are skipped by
    `reservedTemplateName` in `loadTemplates`, so they can never shadow a built-in or the moved hint):
    `/help` (info dialog with commands and keys; line mode prints `tui.help` + templates + `tui.help.keys`),
    `/sessions [--workspace <dir>] [--project <name>] [--task <query>] | <id> | new | import <path>`
    (fullscreen: session picker with a `＋ New session…` first row in the unfiltered list and
    Use session/Rename…/Delete/Cancel actions, direct switch with a bare id, `new` → `cmdNew`, `import
    <path>` → `cmdImport`; line mode: list/filters, switch with a bare id, `new` creates and prints an active
    session, `import <path>` imports), `/session
    [details|name|project|workspace|task|clone|fork|compact|export|copy]` (fullscreen management menu without
    an argument; details+usage in line mode; subcommands in both modes; `fork` fullscreen select dialog over
    the session's user messages, copies the branch up to the chosen entry into a new session via
    `storage.ForkSession`; line mode `fork` prints `tui.fork.fullscreenOnly`; `clone` uses `CloneSession`),
    `/tree` (fullscreen: session tree dialog — see `/tree` above; line mode: prints `FormatSessionTree` +
    hint), `/project [list | <name> | rm <name> | none]` (no argument: fullscreen toggle picker over active +
    linked archived projects, line `FormatProjectToggles` + `tui.project.usage`; `<name>` adds a project link,
    `rm <name>` removes one, `none`/`-` detaches all; absorbs the old `/projects`), `/workspace [list | add
    <name|dir> | rm <name|dir>] | favorite add|rm|list` (no arg: fullscreen named-workspaces toggle picker,
    line info; `list`/details → workspaces + linked named + favorites; `favorite`/`favorites`
    add|rm|list → `cmdFavorite`, no session needed; absorbs the old `/favorite`), `/knowledge [query]`,
    `/model [provider/model]`, `/thinking [minimal|low|medium|high|xhigh|max|off]`, `/agent [list | <name>]`
    (fullscreen no-arg / `Shift+Tab` → `agent.go` flows described below; line mode list/switch),
    `/evolution` (fullscreen `cmdEvolution`/line `case "evolution"`: release → new primary session
    `tui.evolution.sessionTitle`, clear transcript, switch, autoTitle false, status/block hint; trial
    (`RunningFrom == "trial"`) → open recorded `session_id` if primary-capable else localized error
    `tui.evolution.noSession`, no new session; busy while running), `/settings` (fullscreen
    settings menu: Providers (Connect/List/Models) + Agents + system items; `/model` and `/thinking`
    remain as commands), `/quit` (`exit` is an alias); `agent.go`
    (i18n keys `tui.cmd.agent.desc`, `tui.agent.*` incl. `tui.agent.reloadLostRole`, `tui.dlg.agent.*`;
    `Shift+Tab` is also listed in `tui.help.keys`; tests
    `internal/interfaces/tui/agent_command_test.go`: `TestFullscreenAgentDialog`,
    `TestFullscreenAgentShiftTab`, `TestAgentBusyAndErrors`, `TestAgentSettingsModelEffort`,
    `TestAgentSettingsResetAndInherit`, `TestAgentSaveRollbackOnReloadFailure`,
    `TestAgentRussianAndLineMode`; `internal/interfaces/tui/system_prompt_test.go`:
    `TestAgentSystemPromptViewEditReset`, `TestAgentSystemPromptEditorErrors`,
    `TestAgentSystemPromptSaveRollbackOnReloadFailure`, `TestAgentSystemPromptLostRoleRollback`;
    `internal/interfaces/tui/agent_permissions_test.go`: `TestAgentPermissionsViewNoPolicyWorker`,
    `TestAgentPermissionsViewPolicyRules`, `TestAgentPermissionsViewNoApplicableRules`,
    `TestAgentPermissionsRussian`;
    `internal/interfaces/tui/agent_add_test.go`: `TestAddAgentWizardPrimaryFullFlow`,
    `TestAddAgentWizardSubagentManualTools`, `TestAddAgentSystemPromptRequiredDelegateAndAllTools`,
    `TestDeleteCustomAgentAndBuiltinNotOffered`, `TestAddAgentSaveRollbackOnReloadFailure`,
    `TestAddAgentLostRoleRollback`;
    `providers_menu_test.go`: `TestAgentModelPickerConnectedAndVisible`; `currentSessionRole` = session role or `rt.Primary`;
    `resolveAgentRole`; `agentModelEffortText`;
    `switchSessionAgent` switches `Session.Role` via `UpdateSession` after `IsPrimaryRole` check; fullscreen
    `/agent`/`Shift+Tab` busy check `tui.fs.busy` and no dialog while a turn runs; `openAgentDialog`
    (non-hidden `PrimaryAgents()`, `✓ ` current, "Agent settings…", "Close"), `openAgentSettingsList` →
    `openAgentSettingsListBack(back)` (all `rt.Roles.Order` incl. hidden/subagent, disabled absent, then
    "+ Add agent…" with `Value: "add"` → `openAddAgentStepID(newAgentFlow{}, func() { openAgentSettingsListBack(back) })`;
    Back → `back`, old wrapper → `openAgentDialog`), `openAgentActions` → `openAgentActionsBack(name, backToList)`
    ("Model and effort…", "System prompt…", "Permissions…", "Reset to default model", "Delete agent" only for
    `!roles.IsBuiltinAgent(agentName)` (`case "delete"` → `confirmDeleteAgent(agentName, reopen, backToList)`), "Back";
    model/reset/system/permissions reopen these actions; `case "permissions"` →
    `openAgentPermissionsView(agentName, reopen)`); new `agent_add.go`: `newAgentFlow` (ID/Description/Mode/
    Model/System/Tools/CanDelegate copied by value between steps), `openAddAgentStepID` (input dialog,
    `roles.ValidateNewAgentID` on `agentsFilePath()`, errors via `addError` reopen the step keeping the typed
    id, Esc → Back), `openAddAgentStepDescription` (input, optional), `openAddAgentStepMode` (primary/
    subagent/all, current marked), `openAddAgentStepModel` (`agentModelPickerItems("")` + Back; "inherit" →
    model ""; `preset/<pid>/<model>` → `pid/model`), `openAddAgentStepSystem` (edit via `externalEditorFor`
    with `tui.editor.notConfigured`/`tui.editor.failed` + `MaskURLSecrets`/`Redact`, empty text →
    `tui.agent.add.systemRequired`, CRLF→LF, `TrimRight`; `bodyLines` = `tui.agent.add.systemHint`),
    `openAddAgentStepTools` (`roles.ToolPresets()` → `preset:worker|reviewer|explore|all` or `custom`),
    `openAddAgentToolsPicker` (toggle list `[ ]`/`[x]` over sorted `roles.ToolNames(a.rt.Tools)`, `done`
    requires ≥1 tool, `tool:<name>` toggles and reopens with sorted `flow.Tools`), `openAddAgentAfterTools`
    (subagent → `CanDelegate=false` and straight to confirm), `openAddAgentStepDelegate` (no/yes, current
    marked), `openAddAgentConfirm` (summary `bodyLines` from `tui.agent.add.summary*`, `save`/`back`),
    `saveNewAgent` (`roles.AddAgent` → `roles.ValidateAgentsContent(&cfg, SettingsDir, agentsEnv(),
    ToolNames(rt.Tools), data)` → `PersistSettings(nil, nil)`, `backup.restore()` on a validation or
    `PersistSettings` error or lost role; an `AddAgent` error leaves the file unchanged because the write is
    atomic via `fsutil.WriteFileAtomic`; lost-primary-role guard `tui.agent.reloadLostRole`; on any error
    the wizard is not closed — the error is shown and the confirmation step is reopened with the same
    `flow` via `openAddAgentConfirm(flow, back)` (entered data, including the system prompt, is kept);
    success → `back` and status `tui.agent.add.created`),
    `confirmDeleteAgent` (builtin → `tui.agent.deleteBuiltin`; confirm dialog) and `deleteAgentConfirmed`
    (`roles.DeleteAgent(path, agentID) (bool, error)` → if `deleted == false` no success is shown:
    `tui.agent.deleteNotInFile` (legacy `roles.json`-only agent) is shown and the agent actions are
    reopened without reload; if `deleted == true` → `PersistSettings(nil, nil)` with `backup.restore()` and
    the lost-role guard, status `tui.agent.deleted`); `agentsEnv()` helper (process env wins over `rt.Env`, used by
    `agentsFilePath` and `ValidateAgentsContent`); `openAgentModelPicker` → `openAgentModelPickerBack(name, backToActions)` with
    `agentModelPickerItems(agentName)` — first item "Default (inherit)", then only models of
    `connectedVisibleProviders()` filtered by `providers.FilterModels(cfg.ScopedModels, …)`, sorted per
    provider by `providers.SortModelsByID`, and `providers.ModelHiddenForPicker` (no `showHidden`/`toggle_hidden`); the agent's current effective model
    (`agentEffectiveModel` + `providers.MatchIn`) is marked `current` in `modelItemDesc`; new
    `system_prompt.go`: `agentSystemPromptDesc` ("default (built-in)"/"custom (agents.json)"),
    `effectiveSystemPrompt` (`roles.BuildSystemPrompt` with
    `PromptOptions{RootDir, KnowledgeDir, WorkspaceDir, Lang, Evolution: config.IsRepoDir(rt.RootDir)}`), `openAgentSystemPromptMenu`
    (view/edit/reset/back; "Reset to default" only with a custom prompt; `bodyLines` hint
    `tui.agent.systemPromptHint`), `editAgentSystemPrompt` (external editor via `externalEditorFor`
    `$VISUAL`/`$EDITOR`, CRLF→LF, empty/whitespace resets; editor errors `tui.editor.notConfigured`/
    `tui.editor.failed` with `MaskURLSecrets` + `Redact`), `saveAgentSystemPrompt`
    (`roles.SetAgentSystemPrompt` → `PersistSettings(nil, nil)` → `backup.restore()`/lost-primary-role
    guard as in `saveAgentModelBack`; statuses `tui.agent.systemSaved`/`tui.agent.systemResetDone`; session
    model overrides are NOT reset); new `agent_permissions.go`: `agentPermissionsDesc` ("N tools"),
    `openAgentPermissionsView(agentName, backToActions)` (read-only `newInfoDialog` titled
    "Permissions: <agent>", Esc/Enter → agent actions; writes nothing — `rt.LoadPermissionsPolicy` reads an
    existing `ares.db`), `agentPermissionsText` (summary: agent/mode/read-only/`can_delegate`/`delegate_to`/
    `max_delegation_depth`; the role's tools = `ToolsForRole` + `delegate` when `can_delegate`; "Not in the
    role's tools" = registry tools outside the role set; restrictions for read-only roles
    (edit/self_config/go_sdk/evolution_setup/task_set_*) and self_branch create/switch for read-only and
    orchestrator_smart/orchestrator via `agentRestrictionKeys`; policy line with rule count and
    `readOnlyShellLabel`; applicable rules = `Rule.AppliesToRole(agent)` && `Rule.AppliesToTool` of some agent
    tool, rendered by `permissionRuleLine` (`#N tool · role=… · match=… → Allow/Ask/Deny · simple_only`);
    "No rules: everything is allowed…" for an empty policy and "No rules apply to this agent…" when nothing
    matches; effective decisions per agent tool from `Policy.EffectiveDecision` + conditional rule marks via
    `permissionConditionalItem` ("#N Allow (match …, simple_only)"));
    `openAgentEffortPicker` → `openAgentEffortPickerBack` ("Default (not set)" + minimal..max, current
    marked; Esc cancels without writing), `agentsFilePath` (process env priority over `rt.Env` →
    `roles.AgentsFilePath`), backup/restore of the previous file content (a backup-read error aborts before
    writing), `saveAgentModel` → `saveAgentModelBack(..., backToActions)` (`/settings` → Agents passes a
    Back chain ending in `openSettingsMenu`; the `/agent` wrappers keep `openAgentDialog`)
    (`roles.SetAgentModel`/`ResetAgentModel` → `PersistSettings(nil, nil)`; a reload failure restores the
    previous content or removes a newly created file, shows the error and leaves runtime roles unchanged;
    after a successful reload, if the active session's role is no longer primary-capable, the previous file is
    restored, the previous config is reloaded and `tui.agent.reloadLostRole` is shown; success status
    `tui.agent.saved` / `tui.agent.reset`)); events per role with live assistant streaming (`assistant_delta` appended to the streaming block,
    final `assistant_text` replaces it); usage summary after each turn; pure exported helpers `ParseCommand`,
    `FormatEvent`, `ColorEnabled`, `FormatUsageSummary`. Event texts are shared by both modes through `eventText`
    + `eventStyler`.
- `internal/interfaces/web/` — local web UI: `//go:embed static/*` (index.html, style.css, app.js; dark
  theme, responsive, no CDN, both en/ru dictionaries in JS, live assistant text appended from
  `assistant_delta` and replaced by the final `assistant_text`, DOM built with `textContent` only), JSON API
  (`/api/health`, `/api/sessions[...]`: `GET` supports
  `?workspace=&project=&task=&role=&q=` — `q` is trimmed/lowercased and matched as a case-insensitive
  substring over the session `title`/`id`/legacy `project`/every name in `projects`/`task_id` and the linked
  task's
  `title`/`source_ref`/`source` (`TaskForSession`, `sessionMatchesQuery`), applied after
  `SearchSessions`/`ListSessions` and the
  `role` filter, ANDed with the other filters, empty result `[]`; `?project=` matches effective projects;
  session objects carry `workspaces`/`workspace_names`/`projects` (+ legacy `project` mirror);
  `POST /api/sessions`; `GET /api/sessions/:id` detail returns `task` plus `effective_workspaces`/
  `effective_projects`; `PATCH /api/sessions/:id` — `renameSession`: body `{title}`, 413 over 1 MB, 400 bad
  JSON (`web.error.badJSON`), 400 empty/whitespace title (`web.error.titleRequired`, EN/RU), 404 unknown
  session (`web.error.sessionNotFound`), trims + `security.Redact` + `maxTitleLen` 200 runes (trims after
  cutting), `Storage.RenameSession` updates only title/`updated_at` (messages/entries preserved), response
  `{session}`; `DELETE /api/sessions/:id` cascades subagent sessions and is coordinated with an active
  turn: `tryAcquireTurn(id)` under `s.mu` takes/creates the `turnLocks[id]` entry, increments `refs`,
  releases `s.mu` and does a non-blocking `turn.mu.TryLock()` (on failure `refs` is rolled back under
  `s.mu` and the entry is deleted when `refs == 0` → 409 `web.error.turnActive`, `defer releaseTurn`);
  then `GetSession` (error → 500, `nil` → 404 `web.error.sessionNotFound` without creating any lock
  file), then `Storage.AcquireSessionTurnLock(id)` (cross-process OS turn-lock; `errors.Is(err,
  storage.ErrSessionBusy)` → 409 `web.error.turnActive`, other error → 500; success → `defer
  releaseLock()`), then `DeleteSession` (error → 500, `!deleted` → 404, else 200
  `{ok:true,deleted:true}`); both locks are held until deletion finishes, so check and delete are atomic
  against a new turn; lock order is web turn → storage OS turn-lock → `s.mu` → `storage.lock` (same as
  `handleMessages`, no cycle); any other method on
  `/api/sessions/:id` → 405 with `Allow: GET, PATCH, DELETE`; `GET /api/sessions/:id` (`getSession`) passes
  its messages through `messagesForAPI` — a copy with `Images[].Data` cleared (only `media_type` kept; `data`
  is omitted in JSON via `omitempty`), so large base64 payloads are not returned by the API while storage
  and the LLM history keep the full data; `/api/sessions/:id/messages` SSE (body
  `{text, images:[{media_type, data}]}`; a body limit of `maxImagesBodyBytes = 32 MiB` via `decodeBodyLimit`
  for this route only — other routes keep `decodeBody` 1 MiB; over-limit (e.g. 33 MiB) → 413
  `web.error.tooLarge`;
  `len(body.Images) > llm.MaxImagesPerMessage` → 400 `web.error.imageTooMany`; `llm.ValidateImages` error →
  400 `web.error.imageInvalid` (localized reason); trimmed empty `text` → 400 `web.error.textRequired`, so
  image-only messages are rejected; valid images are forwarded as `RunOptions.Images` and persisted with the
  user message in the JSONL `images` field; tests: `TestMessagesImagesAcceptedAndForwarded`,
  `TestMessagesImageValidationErrors`, `TestMessagesImageBodyAboveDefaultLimitAccepted`,
  `TestMessagesImageBodyTooLarge`, `TestGetSessionHidesImageData`,
  `TestMessagesLargeImagesRoundTripThroughGetSession`, `TestRequestBodyTooLarge` (1 MiB stays for other
  routes), static composer
  markers in `TestStaticHealthAndTraversal`). SSE events are written asynchronously by `sseStream`
  (`internal/interfaces/web/sse.go`): `handleMessages` creates `runCtx, cancelRun :=
  context.WithCancel(r.Context())`, `stream := newSSEStream(r.Context(), w, flusher, cancelRun)` and
  `defer stream.CloseAndWait(0)` (registered after `defer releaseTurn`/`defer endTurn`, so it runs
  before them); `emit` only marshals JSON and calls non-blocking `stream.Enqueue(data)` (bounded queue
  `sseMaxQueuedEvents = 256`; under `s.mu` — checks `closed`/`done`/`ctx.Done`, then a `select` send
  with `default` → `breakStream`, never blocks the agent callback held under `eventMu`); the writer
  goroutine is the only one writing `data: <json>\n\n` and sets a per-write deadline `sseWriteTimeout`
  (10 s, package variable) via `http.NewResponseController(w).SetWriteDeadline` before each write
  (unsupported writers ignore the error; Go 1.27 net/http also resets the write deadline after the
  handler returns and the writer resets it best-effort on exit); a write error or queue overflow closes
  `done` and calls `cancelRun` (`breakStream`, idempotent via `sync.Once`), canceling the turn's
  LLM/tool calls; `system.Run` uses `runCtx` (client disconnect from `r.Context()` still cancels the
  writer via `s.ctx.Done()` and the turn); `CloseAndWait` closes the queue under `s.mu` (so `Enqueue`
  never sends to a closed channel), waits for `writerDone` up to `sseWriteTimeout+2s` and calls
  `breakStream` on timeout without hanging; tests: `TestDeleteSessionConflictDuringActiveTurn`,
  `TestDeleteSessionConflictWhenTurnLockHeldByOtherProcess`, `TestDeleteSessionWithoutTurnStillWorks`,
  `TestSSESlowClientDoesNotBlockTurn`, `TestSSEWriteDeadlineCancelsTurn`,
  `TestSSEQueueOverflowBreaksStreamWithoutBlocking` (`web_turn_sse_test.go`),
  `TestSSETurnStreamsAssistantDeltas`, `TestSSETurnStreamsSeparateStepsAroundTool`),
  `/api/knowledge[/:id]`, `/api/projects`, `/api/task?session_id=`; `/api/settings` (`GET`/`POST`; other
  methods → 405 `Allow: GET, POST`): concurrency scheme — `Server.settingsMu` (mutex) serializes web writes
  and protects `activeTurns`; mutable `Runtime` settings fields are copied through `rt.SnapshotSettings()`
  under the Runtime's own `Runtime.settingsMu`. Lock order is always `web.settingsMu` →
  `Runtime.settingsMu` (inside `snapshotLocked`, released before it returns); `Runtime` never takes
  `web.settingsMu`, so there is no lock cycle. `runtimeSnapshot{cfg, primary, workspace, roleProvider,
  roleBaseURL, roleModel, env, roles}` is built by `snapshotLocked()` from `rt.SnapshotSettings()` (`cfg`
  copied by value, `env` is the fresh map copy, `roles` the captured pointer; `role*` are resolved from
  `Roles.PrimaryRole()` with a `Config` fallback); the lock is not held during storage/FS work. This is
  required because `self_config apply` inside a turn calls `Runtime.PersistSettings` directly without
  `web.settingsMu`. Outside a turn, `rt.*` is read only via `settingsSnapshot()`: `GET /api/settings` and
  the `POST` response (`settingsResponse(snap)` reads `snap.env[name]` for provider key presence, never
  `rt.Env`), `/api/knowledge[/:id]` (`cfg.KnowledgeDir`), `createSession` (`snap.primary`/`snap.workspace`),
  the `handleMessages` role check (`snap.roles`) and `updateSettings`' api_key endpoint fallback
  (`rt.SnapshotSettings().Config.Provider/BaseURL`; no direct `s.rt.Config/Roles/Env/Primary` reads remain
  in web). `handleMessages` calls `beginTurn()`/`defer endTurn()` right after
  `acquireTurn(sessionID)` (a global active-turn counter; from then until return a web `POST /api/settings`
  cannot start, though `self_config apply` inside the running turn still mutates Runtime under
  `Runtime.settingsMu`); `GET` takes only a short snapshot (allowed during turns, no false 409); `POST`
  validates decode/fields/session first (400/413/404), then under `settingsMu` checks `activeTurns > 0` →
  409 `web.error.busy`, runs `PersistSettings`, appends session entries (using `snapshotLocked()`), unlocks,
  then responds with `settingsResponse(s.settingsSnapshot())`.
  `settingsResponse(snap)`: `{provider, model, base_url (security.MaskURL), reasoning_effort, primary,
  preset_id, providers: [{id, name, api, base_url (MaskURL), default_model, needs_key, has_key
  (true when the provider has an explicit `models.json` `APIKey` OR its `KeyEnv` env var is non-empty in
  `rt.Env`/process env OR `HasProviderKeys(p.ID)` is true for stored named keys — the DB is opened only if
  `ares.db` already exists, GET never creates it; keys
  are never returned), models: [{id, desc}]}], models_error?}` — `preset_id` is
  `providers.MatchIn(list, snap.roleProvider, snap.roleBaseURL).ID` or `""` when unmatched; the picker list
  comes from `providers.Load(settingsDir)`, skipping `custom` and empty `BaseURL`; each provider's `models` is
  filtered by `providers.FilterModels(cfg.ScopedModels, p.ID, p.Models)` (order preserved; the provider entry
  stays even when the filtered list is empty); on a `Load` error it
  falls back to `providers.Presets()` and sets `models_error` (`web.error.modelsLoad` with masked/redacted
  error text).
  `updateSettings` (`POST`): body optional pointers `preset`/`provider`/`model`/`base_url`/
  `reasoning_effort`/`api_key` + `session_id`; at least one settings pointer is required
  (`web.error.noFields`); `api_key` (trimmed): the bucket is computed from the effective endpoint after
  this request (`providerPresetIDForEndpoint(effProvider, effBaseURL)` — matched preset or `custom`);
  non-empty and not `-` → `snapshotWebProviderKeys` is taken, `applyProviderAPIKey` adds/updates the
  `default` key of the bucket, makes it active and deletes legacy rows, then `PersistSettings` runs (if it
  fails the snapshot is restored best-effort — not one DB transaction) and `RefreshProviderKeys` refreshes
  the runtime; `""` or `-` deletes all named keys of the bucket (+ legacy rows) and refreshes; no
  `AI_API_KEY` row is written and the secret is never returned (the SPA has no key form); tests:
  `internal/interfaces/web/providerkeys_test.go` (`TestSettingsStoredProviderKeysAndPostAPIKey`,
  `TestSettingsGetDoesNotCreateDB`, `TestSettingsPostAPIKeyCustomEndpoint`,
  `TestSettingsPostAPIKeyRollbackOnPersistFailure`,
  `TestSettingsPostAPIKeyClearRollbackRestoresKeys`);
  `preset` (trimmed) is looked up by `findSettingsPreset` in the `providers.Load` list (fallback `Presets`,
  case-insensitive `EqualFold`, skipping `custom` and empty `BaseURL`), unknown → 400 `web.error.preset`;
  `model` trimmed non-empty (`web.error.modelRequired`), `provider` trimmed/lowercased
  `openai`|`anthropic` (`web.error.provider`), `base_url` trimmed `""` deletes `ARES_BASE_URL` else valid
  http(s)+host (`validSettingsBaseURL`, trailing `/` stripped; `web.error.baseURL`), `reasoning_effort`
  trimmed/lowercased `minimal`|`low`|`medium`|`high`|`xhigh`|`max` sets `ARES_REASONING_EFFORT` while `off`|`none`|`unset`|`""`
  deletes it (else `web.error.level`); bad JSON → 400 (`web.error.badJSON`), >1 MB → 413
  (`web.error.tooLarge`); `session_id` trimmed + `GetSession` (unknown → 404 `web.error.sessionNotFound`,
  checked before busy); `modelChanged` = preset/provider/model/base_url present: under `settingsMu`,
  `PersistSettings` writes `ARES_MODEL` only when `model` is present (an omitted `model` leaves `ARES_MODEL`
  untouched), `ARES_PROVIDER` = explicit `provider` else the preset's API, `ARES_BASE_URL` = explicit
  `base_url` (empty deletes) else the preset's BaseURL; the preset's `models.json` `APIKey` is never applied
  or persisted; a set level updates/deletes `ARES_REASONING_EFFORT`; with a session it appends
  `AddModelChange(sessionID, snap.roleProvider, entryModel, snap.roleBaseURL)` where `entryModel` is the
  requested trimmed model when `model` is present, otherwise the snapshot's resolved `roleModel` (so a
  base_url/preset change does not pin a role-level model), and `AddThinkingLevelChange` (normalized level,
  `""` when unset); an entry write failure → 500 `web.error.internal` and the global settings stay saved
  (no rollback)), static only from embed (never from disk; traversal → 404).
  UI (`index.html`/`app.js`/`style.css`): sidebar search input `#session-search` (`input` event stores the
  trimmed value in `state.query` and reloads with a 250 ms debounce timer via `loadSessions()` →
  `/api/sessions?q=<encodeURIComponent>`); session rows add a `.sub` line with localized links when present
  (project, task id, workspaces count); chat header `#chat-header` holds `#chat-header-text` (`title · id ·
  role`, or the select-session prompt), `#chat-actions` (hidden until a session is selected; `#rename-session`
  and `#delete-session` buttons) and `#chat-meta` (linked task title/id + status, effective projects,
  effective workspaces; hidden when empty); Rename uses `window.prompt` (prefilled current title; cancel or
  empty trimmed input is a no-op) → `PATCH` JSON `{title}`, on success updates `state.currentTitle`, the
  matching `state.sessions` entry and the header text, re-renders the session list, errors via `showError`;
  Delete uses `window.confirm` → `DELETE`, on success clears `currentId`/`currentTitle`, streaming, messages
  and header text (select prompt), hides actions/meta, then reloads sessions; creating a new session hides
  actions/meta; DICT keys en/ru: `searchPlaceholder`, `rename`, `renamePrompt`, `delete`, `deleteConfirm`,
  `task`, `project`, `workspaces`; `.btn.danger` style for delete. Composer attachments: `#attach` button
  opens the hidden multiple `#image-input` (`accept="image/png,image/jpeg,image/gif,image/webp"`);
  `onImageFiles` keeps only allowed types while `pendingImages.length + accepted < 4`: an invalid type shows
  the localized `imageBadType` error ("Unsupported image type (png/jpeg/gif/webp only)" / «Неподходящий тип
  изображения (только png/jpeg/gif/webp)»), more than 4 → `imageTooMany` ("Too many images: max 4" / «Слишком
  много изображений: максимум 4»), a read failure → `imageReadFailed` ("Failed to read image" / «Не удалось
  прочитать изображение»), and sending with empty text while images are pending → `textRequired` ("Type a
  message first" / «Сначала введите сообщение»);
  `FileReader.readAsDataURL` strips the `data:` prefix into `{name, media_type, data}`;
  `renderAttachments` draws `#attachments` chips (name + "Remove" button, `removeImage` dict key); the send
  handler posts `images: [{media_type, data}]`, the user bubble appends `\n[image: <name>]` per image
  (display only), stored messages show `\n[image]` per persisted image; a failed send restores the pending
  images into the composer (`pendingImages = images.slice()`), and switching/creating a session clears
  pending images; `#attach` is disabled while a turn
  runs (`setRunning`); DICT keys `attach`, `imageBadType`, `imageTooMany`, `imageReadFailed`, `textRequired`,
  `removeImage`, `image`.
  Settings panel in the sidebar: `#toggle-settings` toggles `#settings-panel` (hidden initially) containing
  `#settings-current` (`provider/model · thinking: <label>`), labelled selects `#settings-provider`
  (`#settings-provider-label`), `#settings-model` (`#settings-model-label`) and `#settings-thinking`
  (`#settings-thinking-label`); `loadSettings()` runs on init, `selectSession` and after a successful save
  and shows `models_error` via `showError`; provider options are `name (api)`, the model select lists the
  provider's models (`id — desc`), the current model if missing and `__custom` (a `window.prompt` with the
  current model; cancel/empty restores the selection); `providerIsCurrent(p)` compares `p.id` with
  `data.preset_id` when present, otherwise `p.api === data.provider` plus equal masked `base_url`;
  `renderSettings` selects the provider by valid `selectedProviderId`, then `preset_id` if in the list, then
  `api`+masked `base_url`, then matching `api`, then the first provider; choosing a provider only
  repopulates the model list; `state.settingsProviderTouched` is set in the `#settings-provider` change
  listener and reset in `loadSettings` and after a successful `saveSettings`; `onSettingsModelChange`
  (including the custom prompt) POSTs only `{model}` when `state.settings.preset_id === ""` and the
  provider was not touched manually (the server keeps the current provider/base_url, so a custom endpoint
  is not silently switched to a preset), otherwise POSTs `{preset: <provider.id>, model}` (no provider
  API/base_url or masked URL round-trip — the server resolves the endpoint from the preset), a
  thinking change POSTs `{reasoning_effort}` (`""` unsets); `saveSettings` merges
  `session_id: state.currentId || ""`, re-renders
  on success and on failure calls `showError` + `loadSettings`; `setRunning` disables the three selects and
  `#toggle-settings` while a turn runs; DICT keys en/ru: `settings`, `settingsProvider`, `settingsModel`,
  `settingsThinking`, `thinkingUnset`, `thinkingLow`, `thinkingMedium`, `thinkingHigh`, `customModel`;
  `.panel-body` style.
  Security headers on all responses (`X-Content-Type-Options`, `X-Frame-Options: DENY`,
  `Referrer-Policy`, CSP `default-src 'self'`); wrong methods → 405 with `Allow` (static: `GET, HEAD`;
  `/api/sessions/:id`: `GET, PATCH, DELETE`; `/api/settings`: `GET, POST`); request body over 1 MB → 413
  (except `POST /api/sessions/:id/messages`, which allows 32 MiB for images). Session `title` is redacted and
  length-limited. Binds only the given host (`rt.Config.Host`; empty → `127.0.0.1`), no
  authentication (local interface); graceful shutdown on SIGINT/SIGTERM via `signal.NotifyContext`.
  Client disconnect cancels the turn context (turns of one session serialized; terminal `done`/`error`
  counted only for the primary role).
- `internal/gobin/` — single Go binary lookup: `gobin.Find` checks PATH → `GOROOT/bin` → standard locations,
  the ARES Go SDK dir first (`InstallDir()` = `ARES_GO_SDK_DIR` → `ARES_HOME` → `~/.ares` on every OS, i.e.
  `~/.ares/go/bin/go(.exe)`); the legacy ARES locations (`%USERPROFILE%\sdk\go\bin\go.exe`,
  `~/.ares/sdk/go/bin/go`) stay in `Candidates()` for detection only. `selfupdate.FindGoBinary` and
  `builtin.findGoBinary` are thin wrappers; `internal/sdk` uses `gobin`.
- `internal/trial/` — trial run of a new build: `build` → `bin/ares-trial(.exe)` with provenance ldflags (as in
  `scripts/build.ps1`) and health check (`--version`, `doctor --json`); `BuildWithOptions` and
  `buildProductionBinary` write the Windows VERSIONINFO `.syso` before `go build` (`writeWindowsVersionResources`:
  Windows host + `cmd/ares` present in the root, no-op otherwise) so FileVersion/ProductVersion of the trial
  and production binaries match the recorded build version; `start` launches it as a separate
  process (new console window on Windows, `setsid` on Unix) and checks liveness; `rollback` stops the process
  and removes the trial binary (idempotent). Before killing the recorded PID, `rollback` and `Build` call
  `stopTrialProcess(pid, trialPath)` (helper `stopTrialProcessAlive` when liveness is already checked):
  `processImagePath(pid)` (= `selfupdate.ProcessImagePath`) must resolve to the same binary as `trialPath`
  (`samePath`/`fsutil.SamePath`); otherwise (foreign PID, error, empty path) the process is not killed —
  fail-safe note `trial.note.foreign_pid` (rollback continues; `Build` also resets `st.PID = 0` and adds
  `trial.note.stopped_running`/`stop_failed` as before). State: `bin/ares-trial.json` (in `bin/`, gitignored), phases
  `none|built|running|failed|rolled_back|accepted|reworked`; fields include `session_id` (recorded by
  `BuildWithOptions`/`StartOptions.SessionID`, passed by `self_trial` from `ToolContext.SessionID`; an empty
  id in a later build does not overwrite it), `accepted_at`, `reworked_at`; `Format`/`status` display them;
  a failed health check auto-rolls back; state for the four existing commands never overwrites the production
  binary. Exported path accessors `TrialBinaryPath(rootDir)` / `ProductionBinaryPath(rootDir)`. Core actions
  (Go API; CLI still has `ares trial status|build|start|rollback`; TUI startup choice and `/evolution` use
  them — see `trial_ui.go`):
  `Accept(ctx, rootDir)` — idempotent for `accepted`, requires `built`/`running` (`trial.error.not_trial`);
  empty/`main`/`master` branch → note `trial.note.no_branch`, git merge/push skipped, but a git repo needs a
  clean worktree (`trial.error.dirty`) and `acceptChecks` runs, then production is rebuilt; otherwise
  requires git repo/main-or-master (`trial.error.not_git`/`no_main`)/clean worktree (`trial.error.dirty`).
  Ref-only checks run BEFORE `git checkout main`: `oldMainSHA` (`rev-parse main`), remote list (`origin`),
  `merge-base --is-ancestor` and, only when the branch is not yet merged, the branch-tip check against
  `state.commit` (the commit recorded at trial build) → localized `trial.error.branchMoved` (rebuild the
  trial) without switching branches; git remote/`rev-parse` errors propagate as `trial.error.git` (not
  silently no-remote) and `merge-base --is-ancestor` errors include git stderr. Then `git checkout main`;
  any error after that switch (already-merged checks, `buildProductionBinary`, either push, `saveState`)
  returns HEAD to the original branch via a fresh non-canceled context (`restoreBranch`) WITHOUT resetting
  `main`, and a restore failure is appended to the original error (`trial.error.restoreBranch`) rather
  than replacing it. If
  branch not ancestor: `git merge --no-ff --no-commit -m "merge: evolution branch <branch>" <branch>`
  (failure/red checks/canceled `ctx` → rollback with a fresh 30 s context: `git reset --hard
  <oldMainSHA>` + `git checkout <original branch>`, returns `ctx.Err()` when canceled else
  `trial.error.git`/`checks`, no commit/push/build), then `runChecks` = exactly one `acceptChecks` per
  `Accept` (`runAcceptChecks`: `go build/vet/test ./...`, fail-fast, timeouts 5/5/20 min, secrets masked;
  also returns `ctx.Err()` after checks), then `git commit -m "merge: ..."`; no `MERGE_HEAD` (race) → note
  `trial.note.already_merged`, no empty commit; already merged (`already_merged`) → note
  `trial.note.already_merged`, and `runChecks` still runs before build/push (failure → error with the
  original branch restored, no build/push, local `main` kept, nothing in origin); then (both paths)
  `buildProductionBinary`
  builds to `bin/ares.new`, checks `--version`, atomically replaces via `updater.ReplaceFile` (old binary
  untouched until verified; failures `trial.error.build`/`replace`) — nothing is pushed before this; only
  then, for a recorded branch, if `origin` exists: push branch, then main (one common step for fresh and
  `already_merged` retries; push-branch failure keeps the local merge without push notes, push-main failure
  adds note `trial.note.local_merge_kept`), else `trial.note.no_remote`; success → `trial.note.pushed`;
  sets `accepted`, `accepted_at`, `PID=0`, clears args/error; localized notes `trial.note.*`. Error details
  (`ErrorDetail`) and returned errors are sanitized with `security.Redact` + `security.MaskURLs`; a new
  build/failed cycle resets `accepted_at`/`reworked_at`/`rolled_back_at`. `Rework(ctx, rootDir)` — never kills its own PID (may
  run inside the trial process), keeps `SessionID`/`Branch`, removes the trial binary only when the current
  executable is not the trial binary and the recorded PID is not alive (else note `trial.note.trial_kept`),
  sets `reworked`, `reworked_at`, `PID=0`; idempotent for `reworked`. `Cleanup(rootDir)` — called by CLI
  `startupCleanup` before TUI: no-op when running from the trial binary, phases `built`/`running`/`none`, or
  a live PID; for `accepted`/`reworked`/`rolled_back`/`failed` removes the trial binary and state file (keeps
  state if binary locked), returns whether the binary was removed. Test injection hooks: `runProcess`,
  `runGit`, `goBinary`, `processAlive`, `killPID`, `processImagePath`, `spawnDetached`, `nowFn`, `executableFn`, `sleepFn`,
  `buildProduction`, `acceptChecks`. Tests: `internal/trial/trial_test.go` PID-image guard:
  `TestRollbackDoesNotKillForeignPID`, `TestRollbackDoesNotKillWhenImagePathUnavailable`,
  `TestRollbackKillsOnlyTrialBinaryImage`, `TestStopTrialProcess`,
  `TestBuildStopsRunningTrialOnlyIfImageMatches`, `TestRollbackDoesNotKillForeignRealProcess`.
  `internal/trial/accept_test.go`
  (`TestBuildWithOptionsRecordsSessionID`,
  `TestAcceptMergesPushesAndRebuilds`, `TestAcceptNoRemoteSkipsPush`,
  `TestAcceptAlreadyMergedNoDuplicateMerge`, `TestAcceptDirtyTreeAborts`,
  `TestAcceptMergeConflictAbortsMerge`, `TestAcceptPushBranchFailureKeepsLocalMergeAndPushesNothing`,
  `TestAcceptPushMainFailureKeepsLocalMergeAndRetrySucceeds`, `TestAcceptNoBranchSkipsGit`,
  `TestAcceptRequiresTrial`, `TestAcceptDefaultBuildProduction`,
  `TestAcceptBuildFailureKeepsOldProduction`, `TestAcceptRedChecksAbortMergeAndPushNothing`,
  `TestAcceptRollbackWorksWithCanceledContext`, `TestAcceptAlreadyMergedRedChecksDoNotPush`,
  `TestAcceptRetryAfterBuildFailureRunsChecksAndPushes`,
  `TestAcceptChecksAndBuildRunBeforePush`, `TestAcceptNoBranchRequiresCleanTreeAndChecks`,
  `TestRunAcceptChecksRunsBuildVetTest`, `TestReworkFromTrialProcessKeepsBinary`,
  `TestReworkFromOtherProcessRemovesBinary`, `TestReworkRequiresTrial`,
  `TestCleanupRemovesStaleTrialOnlyForProduction`, `TestFormatAcceptedAndReworked`,
  `TestAcceptRejectsMovedBranch`, `TestAcceptRestoresBranchOnErrorAfterCheckout`,
  `TestAcceptAlreadyMergedIgnoresStaleCommit`,
  `TestAcceptGitErrorMasksURLUserinfo`, `TestAcceptIsAncestorErrorIncludesStderr`,
  `TestAcceptGitHelperErrorsPropagate`, `TestBuildResetsStaleCompletionTimestamps`; temp git repos + bare
  remote). `internal/restart/` — smooth restart: `restart.go` (`OpenSessionEnv = "ARES_OPEN_SESSION"`,
  `Request{Executable, Args, Env, Dir}`), `launch_windows.go` (starts the new process in the same console
  with inherited stdin/stdout/stderr, dir/env; waits in a goroutine so the caller can exit) and
  `launch_other.go` (Unix `syscall.Exec` in-place replacement, chdir/env). Tests:
  `internal/restart/restart_test.go` (`TestLaunchMissingExecutableFails`, `TestOpenSessionEnvValue`) and
  `internal/restart/launch_windows_test.go` (`TestLaunchReturnsPromptly` — `cmd /c exit 0` returns nil
  promptly without hanging; `TestLaunchPassesDirEnvArgs` — child receives Dir/Env/Args and writes the
  marker).
  Workflow: `self_trial` passes `ToolContext.SessionID` to `BuildWithOptions`/`StartOptions`; CLI
  `ares trial status|build|start|rollback`, tool `self_trial` (`orchestrator_smart`/`orchestrator`/`build`/
  `worker`/`worker-very-smart`; test `internal/tools/builtin/trial_test.go`
  `TestSelfTrialToolRecordsSessionID`).
- `internal/sdk/` — Go SDK detection and bootstrap: `DefaultInstallDir()` is the parent of `go/` and is the
  same on every OS — `ARES_GO_SDK_DIR` → `ARES_HOME` → `~/.ares`, so the default binary is
  `~/.ares/go/bin/go(.exe)`; `DefaultSDKDir()` = `<dir>/go` and `BinaryPath(dir)` = `<dir>/go/bin/go(.exe)`.
  The legacy `%USERPROFILE%\sdk\go\bin\go.exe` / `~/.ares/sdk/go/bin/go` are only detected
  (`gobin.Candidates`). Version requirement: `RequiredVersion(rootDir)` reads the `go X.Y[.Z]` directive from
  `<rootDir>/go.mod`; `VersionAtLeast(have, want)` compares numeric components (rc/beta/devel suffixes
  dropped); `Detection` carries `Suitable`/`Required`. `DetectFor(rootDir)` returns the first SUITABLE Go
  from PATH, then standard candidates (incl. `BinaryPath(DefaultInstallDir())`, so `ARES_GO_SDK_DIR` is
  honored, `C:\Program Files\Go\bin\go.exe`, `%LOCALAPPDATA%\Programs\Go\bin`, `%USERPROFILE%\go\bin`), or
  the found unsuitable one with `Suitable=false`, or `Found=false`. `Detect()` keeps the old behaviour (first
  hit, no version preference; `Required`/`Suitable` come from the `go.mod` of `config.FindRootDir()`).
  `RequiredVersionFor(rootDir)` resolves the requirement like `RequiredVersion(rootDir)` and, when the
  root has no `go.mod` (a binary running outside the repository), falls back to `go.mod` of the sources dir
  (`config.SrcDir` = `~/.ares/src`); `DetectFor`/`Detect`/`Status`/`Ensure` use it.
  `Status(rootDir)` returns `SDKStatus{found, suitable, path, version, source, required, install_dir,
  sdk_dir, expected_binary}`. `Install`/`Ensure` fetch
  `https://go.dev/dl/?mode=json`, pick latest stable or requested version, download zip/tar.gz with SHA256
  verification, extract safely into a temp dir under `<dir>` and swap `<dir>/go` only on full success
  (reject any `..` component, only `go/...` entries, PAX headers skipped, no symlink/junction components,
  actual copied bytes checked against the size limit, regular non-symlink `go/bin/go(.exe)` required in
  the new tree before the swap; old install kept on failure; stale `.ares-go-old-*` backups cleaned with a
  warning if removal fails). On Windows adds `<dir>/go/bin` to the user PATH via PowerShell (UTF-8 output,
  normalized dedup, other entries preserved); if PATH update fails after a valid install, the error states
  the installed path/bin dir. Unix/`--no-path` prints instructions. The release is chosen by exact version
  (`go1.27.5`) or by a prefix (`1.27` / `go1.27` → the newest stable release of that branch).
  `Ensure`/`go_sdk install`/`ares setup-go` leave an already installed SUITABLE Go untouched unless `force`;
  when the found Go is unsuitable (or missing) they install the version required by `go.mod` into
  `DefaultInstallDir()` (`~/.ares/go`) — `ares setup-go --force` reinstalls over an existing Go. Knobs:
  `ARES_GO_DL_URL` (mirror/test base URL), `ARES_GO_SDK_DIR` (parent of `go/` override, also searched by
  `Detect`), `ARES_GO_NO_PATH=1` (do not modify PATH — used by tests).
  All `sdk.error.*` messages pass `security.MaskURLSecrets` (the `ARES_GO_DL_URL` base URL and
  `%v` error text may contain userinfo/query secrets); test `TestInstallErrorsMaskBaseURLSecrets`.
- `internal/srcfetch/` — cloning the ARES sources for self-evolution: `Status(ctx, dir)`
  (`Info{dir, present, is_repo, module_ok}`), `DistributionURL(ctx, rootDir)` (`ARES_SRC_URL` →
  `buildinfo.Resolve(...).Distribution` from `ARES_GITHUB_REPO`/origin remote → `buildinfo.GitHubURL`; a git
  URL/`file://`/local path is used as-is; empty → localized error suggesting `ARES_GITHUB_REPO`/`ARES_SRC_URL`)
  and `Install(ctx, InstallOptions{Dir, URL, RootDir, Timeout})` (`git clone -- <url> <dir>.tmp-<pid>-<nano>`
  via `selfupdate.RunProcessEnv` with `GIT_TERMINAL_PROMPT=0`, so git never prompts for credentials on the
  console — a private/unreachable URL fails fast instead of hanging until the 600 s timeout; default dir
  `config.SrcDir` = `~/.ares/src`; an existing ARES repository (`go.mod` with `module ares`) →
  `already_present`; a non-empty foreign dir, missing git, a failed clone or cloned code without `module ares`
  → localized error; the clone goes into a unique sibling temp dir and is renamed to `<dir>` only after the
  `module ares` check, and only that temp dir is removed on failure, so a foreign or concurrently created
  `<dir>` is never deleted; URLs are masked via `security.MaskURL`).
- `internal/evolve/` — one rebuild readiness check: `Check(ctx, rootDir)` →
  `Status{ready, missing, sources{dir, present, is_repo, url, url_known}, sdk{...}}` (sources are present when
  ARES already runs from the ARES repository or `~/.ares/src` contains `module ares`; ready = sources +
  suitable Go SDK), `Status.PromptLine(lang)` (compact RU/EN readiness line for the prompt runtime block; when
  not ready it adds the rule to check readiness on the first evolution request and to ask the user for
  permission before downloading), `Install(ctx, rootDir, component)` with `component` = `sources` | `sdk` |
  `all` (default `all`; clones the sources, then `sdk.Ensure` for the `go.mod` requirement; `Note` reminds the
  user to restart ARES after cloning). The package never downloads by itself — callers do so only after
  explicit user consent.
- `internal/term/` — real terminal detection: `IsTerminal(*os.File)` per-OS build files — `isatty_windows.go`
  (`syscall.GetConsoleMode`, so NUL/pipes/files are not a terminal), `isatty_linux.go` (ioctl `TCGETS`),
  `isatty_bsd.go` (darwin/freebsd/openbsd/netbsd/dragonfly, ioctl `TIOCGETA`) and the `isatty_other.go`
  char-device fallback for other platforms; on Unix `/dev/null` is a char device but not a terminal (ioctl
  errno), which fixes non-interactive detection (wizard/CI redirected from `/dev/null`); `IsTerminal(nil)` and
  a closed file are false (tests in `isatty_test.go`: `/dev/null`, nil, closed). Raw mode
  (`MakeRaw`/`Restore`), `Size`, and the key decoder
  (`Decoder`: runes/UTF-8, Ctrl bytes, CSI/SS3 arrows and Home/End/PgUp/PgDn/Delete, xterm modifiers,
  kitty `CSI u` (key code + modifier, e.g. `13;2u` Shift+Enter, `13;5u` Ctrl+Enter), xterm modifyOtherKeys
  (`CSI 27;mod;code~`, e.g. `27;2;13~` Shift+Enter), CSI Z (`ESC[Z`) → `KeyTab` with `Shift: true`, also
  kitty `9;2u` and xterm modifyOtherKeys `27;2;9~` — plain Tab stays `KeyTab` without Shift; F1 (`KeyF1`)
  is decoded from SS3 `ESC O P`/`CSI 1;2P` (modifiers via `withMods`), `CSI 11~` and `CSI 27;m;57364~`,
  kitty `CSI 57364 u`; `Alt+7` arrives as `KeyRune '7'` with `Alt: true`; bracketed
  paste; Enter arrives as CR, LF is Ctrl+J).
  SGR mouse (normal tracking `?1000h` + SGR format `?1006h`): `CSI < b ; x ; y M` (press) / `m` (release)
  → `KeyMouse` with `MouseButton` (`MouseLeft` 0, `MouseMiddle` 1, `MouseRight` 2, `MouseWheelUp` 64,
  `MouseWheelDown` 65), 1-based `MouseCol`/`MouseRow`, `MouseRelease`, and Shift/Alt/Ctrl from button bits
  4/8/16; motion (bit 32), malformed/truncated sequences, `CSI M` without `<` → `KeyOther`, so ordinary
  `M`/`m` runes and other CSI sequences are unaffected. The mouse sequences are enabled in the fullscreen
  TUI `Terminal.Enter()` (`?1000h?1006h`, disabled in `Leave()` with `?1006l?1000l`) unless `ARES_MOUSE`
  is off (`Config.Mouse`; `ParseBoolDefaultOn`), in which case the terminal keeps native text selection.
  Functional key codes from kitty `CSI u` and xterm modifyOtherKeys go through `keyFromCode(code)`:
  `13` and `KP_ENTER` `57414` → Enter (modifiers preserved, so numpad Ctrl+Enter toggles queue/steer like
  Ctrl+Enter); KP navigation `57417`–`57424`/`57426` → Left/Right/Up/Down/PgUp/PgDn/Home/End/Delete
  (`57425` KP_INSERT and `57427` KP_BEGIN → `KeyOther`); KP digits/operators `57399`–`57416` → runes
  `0`–`9` and `.`, `/`, `*`, `-`, `+`, `=`, `,` (57414 is KP_ENTER); `57364` → `KeyF1`; the other
  lock/F2–F35/media/modifier codes and
  any other unknown Private Use Area code (`0xE000`–`0xF8FF`, 57344–63743) → `KeyOther` (never emitted as a
  PUA "tofu" rune; also `code <= 0`, control codes < 32 and invalid runes → `KeyOther`).
  The decoder is demand-driven (public API unchanged: `NewDecoder`/`Next`/`Pending`): no pump goroutine;
  `nextByte` pops buffered bytes, returns the sticky error/EOF after the buffer is drained, or starts one
  `readOnce` goroutine (256-byte chunk, appends bytes, stores the error, clears `reading`, closes `ready` —
  a 0-byte read retries on the next loop) and waits on `ready` or the timeout; a `peekByte` timeout leaves
  the read in flight and its bytes belong to the next key; `Pending` checks buffered/pushed bytes else
  `peekByte(pendingTimeout)` (also leaving a pending read); after a complete key is returned no Read is in
  flight (external processes can own stdin). Caveat: after a lone Esc the peek read stays in flight and
  belongs to the next key; this is safe for the external editor because Ctrl+G is handled only after that
  read completed and the key was delivered. Tests: `decoder_demand_test.go` (`TestDecoderNoReadWhileIdle`,
  `TestDecoderStickyEOFAfterBufferedBytes`, `TestDecoderEscPeekPendingReadBelongsToNextKey`,
  `TestDecoderZeroByteRead`), `keys_test.go` `TestDecoderLoneEscThenInput` (on `blockingReader`: lone Esc,
  then push `x` and check `Pending`/next key), `TestDecoderKeys` numpad cases (KP_ENTER plain/Ctrl/Shift,
  modifyOtherKeys `27;1;57414~`, KP digits/operators/navigation, KP_INSERT → `KeyOther`, caps lock and
  unknown PUA → `KeyOther`, Shift+Tab `CSI Z`/`9;2u`/`27;2;9~` → `KeyTab` with `Shift: true`), TUI
  `internal/interfaces/tui/numpad_test.go` `TestFullscreenNumpadEnter`
  (KP_ENTER `CSI 57414u` sends like Enter, no PUA rune in output).
- `internal/settings/` — SQLite settings store (`modernc.org/sqlite`, pure Go, no cgo): `Open(path)` creates/opens
  `<settings dir>/ares.db` (`config.SettingsDBPath(settingsDir) = <settingsDir>/ares.db`, `SettingsDBName =
  "ares.db"`; `ARES_HOME` overrides the settings dir; file created 0600, table
  `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)` plus `provider_keys(id, provider, name, key_enc,
  hint, active, created_at, updated_at, UNIQUE(provider, name))`, `busy_timeout(5000)` +
  `journal_mode(WAL)` so separate handles/processes read and write concurrently; WAL side files
  `ares.db-wal`/`ares.db-shm` live next to `ares.db` while open), `Close`, `Path`,
  `Get`/`Set`/`SetMany` (transactional upsert)/`Delete`/`All`; empty keys rejected. Process env (`AI_API_KEY`,
  `ARES_*`) overrides stored settings; `ares.db` is the settings file to back up (`agents.json`/`roles.json` stay files,
  `data`/`knowledge` dirs unchanged). Named provider keys (`keys.go`): `ProviderKey{ID, Provider, Name,
  Active, Hint, CreatedAt, UpdatedAt}` (no secret; `Hint` = `…` + last 4 runes for secrets longer than 4,
  else `…`); `ListProviderKeys(provider)` (empty provider → all, sorted by provider, name; secrets not
  decrypted), `AddProviderKey(provider, name, secret)` (trimmed non-empty provider/name/secret; duplicate
  `(provider, name)` → error; first key of a provider becomes active; `security.ProtectSecret` encrypts into
  `key_enc`), `UpdateProviderKey` (re-encrypts the secret, updates hint/updated_at), `RenameProviderKey`
  (unique per provider; active flag kept), `SetActiveProviderKey` (one active per provider),
  `DeleteProviderKey` (deleting the active key promotes the first remaining by name), `ActiveProviderKey` /
  `ActiveProviderKeyLang(provider, lang)` (`ORDER BY active DESC, name ASC LIMIT 1`, decrypts via
  `security.UnprotectSecret`; decrypt failure returns the localized `settings.keys.decryptFailed` error —
  language from the explicit `lang` or `i18n.Lang()` — naming the key and provider, never the
  secret/ciphertext), `ProviderKeySecret(provider, name)` (decrypts a specific key), `HasProviderKeys(provider)`
  (presence check, no decryption, no DB creation on read-only helpers); tests:
  `internal/settings/keys_test.go` (`TestProviderKeysCRUDAndActive`,
  `TestProviderKeysValidationAndHint`, `TestProviderKeysIsolationAndPersistence`,
  `TestProviderKeysTamperedSecret`, `TestProviderKeySecretAndLocalizedDecryptError`).
- `internal/config/` — env + own `.env` parser (used for the one-time legacy import; never overrides existing
  env), settings DB loading `LoadSettings(settingsDir, rootDir)`: opens `<settingsDir>/ares.db`; while the
  DB has no `settings` rows AND no `provider_keys` (`HasProviderKeys("")`), imports a legacy `.env` from
  rootDir then settingsDir once (settingsDir values win) and ignores `.env` afterwards; then
  `migrateLegacyAPIKeys` migrates legacy DB rows `AI_API_KEY`/`ARES_API_KEY` once into `provider_keys` — the
  non-empty secret (`AI_API_KEY`, else `ARES_API_KEY`) is added as the active key named `default` for the
  provider preset matched via `providers.MatchIn` from the effective `ARES_PROVIDER`/`ARES_BASE_URL`
  (`legacyAPIKeyProvider`; no match → `custom`) only if that provider has no named keys yet (otherwise the
  legacy rows are removed without importing); the legacy rows are deleted from `settings` and removed from
  the exported map (never exported to env); exports only known settings keys into the process env without
  overriding it (process env > DB > imported legacy `.env`), files `.env` are left untouched. The export
  whitelist covers only known configuration keys: all global `ARES_*` keys read by ARES (config/roles/TUI/
  updater/evolve — `settingsEnvKeys`, e.g. the 13 `self_config` keys, `ARES_DATA_DIR`, `ARES_KNOWLEDGE_DIR`,
  `ARES_KNOWLEDGE_SYNC_REMOTE`, `ARES_KNOWLEDGE_SYNC_BRANCH`, `ARES_KNOWLEDGE_SYNC_TOKEN`,
  `ARES_MAX_STEPS`, `ARES_MAX_TOKENS`, `ARES_MAX_COST_USD`, `ARES_AGENTS_FILE`, `ARES_ROLES_FILE`,
  `ARES_WORKSPACE`, `ARES_THEME`, `ARES_UPDATE_CHECK`, `ARES_SRC_DIR`, `ARES_GITHUB_REPO`, ...),
  role-specific `ARES_<PREFIX>_{MODEL,BASE_URL,API_KEY,PROVIDER,REASONING_EFFORT,LLM_TIMEOUT}` for builtin
  and custom roles (`isRoleSettingsEnvKey`; prefix non-empty, `A-Z0-9_`), and provider API-key env names from
  `providers.Presets()` + `providers.Load(settingsDir)` (`models.json` `keyEnv`/`keyEnvs`, e.g.
  `DEEPSEEK_API_KEY`, `OPENCODE_API_KEY`, custom `ACME_API_KEY`); legacy `AI_API_KEY`/`ARES_API_KEY` rows are
  migrated/removed and never exported, `ARES_HOME` is process-env only; internal/UI DB rows
  (`ui_hidden_models`, `permissions_policy`) and any unknown keys stay in the DB only and never reach the
  process env or child processes (legacy `.env` is still imported into the DB in full). Tests:
  `internal/config/settings_test.go` (`TestLoadSettingsMigratesLegacyAPIKey`,
  `TestLoadSettingsMigrationProviderPresets`,
  `TestLoadSettingsMigrationExistingProviderKeysNotOverwritten`,
  `TestLoadSettingsMigratesLegacyDotEnvAPIKeyOnce`, `TestLoadSettingsEmptyDBWithLegacyEnvImports`,
  `TestLoadSettingsExportsOnlyKnownSettingsKeys`, `TestLoadSettingsExportsKnownConfigKeyForms`,
  `TestLoadSettingsExportsModelsJSONKeyEnvs`). `ApplySettings` adopts legacy `.env`, `roles.json`,
  `data` from the repo root into the settings dir, then calls `LoadSettings` (`SettingsErr`). Global settings
  (provider, model, base URL, max tokens, reasoning effort, language, data/knowledge dirs, limits,
  context window / compaction reserve / compaction keep tokens with defaults 128000 / 16384 / 20000;
  `ContextWindowExplicit` is true only when `ARES_CONTEXT_WINDOW` is a valid positive int — it is used
  when the provider does not report a model window; `ModelContextDetect` from `ARES_MODEL_CONTEXT_DETECT`
  via `ParseBoolDefaultOn` (default on; `0`/`false`/`off`/`no` disables provider window auto-detection)),
  `LLMRetries` from `ARES_LLM_RETRIES` via `nonNegativeInt` (default `DefaultLLMRetries` = 2; `0` disables;
  empty/invalid/negative → 2),
  `QueueMode` from `ARES_QUEUE_MODE` normalized by `NormalizeQueueMode`: `queue` (default) | `steer`,
  unknown → `queue`; `ToolExecution` from `ARES_TOOL_EXECUTION` normalized by `NormalizeToolExecution`:
  `parallel` (default) | `sequential`, unknown/empty → `parallel`;
  `SteeringMode`/`FollowUpMode` from `ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE` normalized by
  `NormalizeQueuePollMode`: `one-at-a-time` (default) | `all`, unknown/empty → `one-at-a-time`, constants
  `QueuePollOneAtATime`/`QueuePollAll`), `ScopedModels` from `ARES_SCOPED_MODELS` via `ParseScopedModels`
  (comma split, trim, drop empty, case-insensitive dedupe keeping the first spelling; empty → nil),
  ARES root and sources dir lookup. `SrcDir(env)` = `ARES_SRC_DIR` → `<settings dir>/src`
  (`ARES_HOME`/`~/.ares` + `/src`) → `.ares/src`. `ResolveRootDir(env)` order: walk up from cwd for `go.mod`
  with `module ares`; else walk up from the executable dir (binary in `bin/`); else the sources dir
  (`SrcDir`) when it is an ARES repository; else the absolute cwd. `FindRootDir()` =
  `ResolveRootDir(OSEnv())`; CLI/app/TUI/trial use it, so a binary outside the repository picks up the
  sources cloned into `~/.ares/src`.
- `internal/i18n/` — English (default) and Russian catalogs; `ARES_LANG` (`en` default | `ru`; unknown → `en`);
  `T(lang, key, args...)`. CLI/help/events/wizard/roles output/config-role validation/default role prompts
  are localized; tool descriptions and tool error texts are currently English/Russian only as written.
  Update texts: `update.*` (CLI: `devVersion`, `noRepo`, `upToDate`, `availableLine`, `confirmPrompt`,
  `confirmNeeded`, `canceled`, `done`, `failed`) and `tui.update.*` (`title`, `available`, `downloading`,
  `done`, `failed`, `declined`, `notice`), plus `cli.update.usage`.
- `internal/setup/` — connection wizard and settings DB writer: reads existing values from the DB (fallback
  to legacy `.env` when the DB is empty) and writes `ARES_PROVIDER`, `ARES_BASE_URL`, `ARES_MODEL`,
  `ARES_LANG`, `ARES_REASONING_EFFORT` into `settings`, preserving unrelated stored keys; the API key is
  stored encrypted in `provider_keys` via `security.ProtectSecret` as the active entry named `default` for
  the provider preset matched via `providers.MatchIn` from the effective provider/base URL (else `custom`),
  and legacy `AI_API_KEY`/`ARES_API_KEY` rows are deleted on set/clear; `.env` is no longer written/updated.
  The current/keep key and the summary "key set/not set" are read from the active stored key
  (`readStoredActiveKey` → `ActiveProviderKey`); clearing the key (`--api-key ""` or `-` in the wizard)
  deletes all named keys of that provider (`ClearAPIKey`). `IsEmptySettings` is true when the DB has no
  `settings` rows, no `provider_keys` and the legacy `.env` is missing/empty (size 0 or no KEY=VALUE pairs);
  `EnsureConfigured` imports a non-empty legacy `.env` into the empty DB; `importLegacyDotEnv` likewise
  skips the import when `provider_keys` already has rows (parity with `LoadSettings`). The API key may be
  stored under the matched preset or `custom` (custom base URL) and resolves at runtime; tests:
  `TestImportLegacyDotEnvSkippedWhenProviderKeysExist`, `TestSetupCustomBaseURLKeyResolvesInRuntime`.
  Interactive in a terminal,
  non-interactive otherwise (`ares setup --yes` / flags); `run` triggers the wizard on empty settings only in
  a terminal and otherwise fails with a hint to run `ares setup`.
- `internal/llm/` — provider-neutral client: OpenAI-compatible `/chat/completions` and Anthropic
  `/v1/messages` (x-api-key, anthropic-version 2023-06-01, system field, tools `{name, description, input_schema}`,
  content blocks text/tool_use/thinking, tool results as user `tool_result` blocks, thinking blocks with
  signature preserved via `Message.RawContent`, usage incl. cache fields and `CostUSD` from OpenAI-compatible
  `usage.cost` (fallback `usage.total_cost`, non-numeric → 0; normal and stream responses; Anthropic has no
  cost field) or a local estimate from injected `CostRates` (model `cost` in USD per 1M tokens; provider price
  wins; `applyCostRates` on all 4 normal/stream paths); DeepSeek `prompt_cache_hit_tokens`/
  `prompt_cache_miss_tokens`; `Endpoint`/`AnthropicEndpoint` keep `?query` (Azure `api-version`); Anthropic
  `anthropicTokenPlan` (answer reserve, `MaxTokensLimit` clamp, thinking off if no room) instead of the old
  `budget+1024`; OpenAI `OpenAIMaxTokens` sent as `max_tokens` or `max_completion_tokens` (exactly one field;
  auto choice for `api.openai.com` reasoning ids, `MaxTokensField` override); `Headers` with `{apiKey}` and
  CRLF guard (secret header values ≥12 chars registered via `RegisterSecret`); `DisableReasoningEffort`/
  `ReasoningEffortMap`; Anthropic `BearerAuth`; `PromptCaching` (`cache_control: ephemeral` on system, last
  tool, last suitable block of the last user message; never thinking/tool_use; ≤3 markers); LLM errors
  (HTTP non-2xx, network, timeout/cancel, body read) append `(url: security.MaskURLSecrets(finalURL))`
  (`resp.Request.URL` after redirects); `anthropic_test.go` also covers the new plan/caching).
  Streaming: `StreamDelta`/`StreamLike` and `Client.ChatStream` parse SSE (`text/event-stream`, `data:` lines,
  `[DONE]`; OpenAI `stream: true` text/tool-call deltas and final usage chunk; Anthropic `message_start`/
  `content_block_delta`/`message_stop` text deltas with thinking/signature and usage); a stream line is capped at
  8 MB; if a provider ignores `stream` and returns plain JSON it is parsed like `Chat` (nil `onDelta` safe).
  Response body reads are bounded (`readBodyLimited`): a 2xx body is read up to `maxResponseBodyBytes` (32 MiB);
  exceeding it is an error (`llm.responseTooLarge`, with the `(url: …)` suffix) — no silent truncation and no
  JSON parsing of a truncated body; a non-2xx body (sync `postJSONWithURL` and the streaming paths) is read up
  to `maxErrorBodyBytes` (64 KiB), keeping the status and `*HTTPError` (the detail is truncated anyway); the
  `scanStream` plain-JSON fallback is bounded by the same `maxResponseBodyBytes`. Tests:
  `internal/llm/limits_test.go` (`TestChatResponseBodyTooLarge`, `TestChatStreamPlainJSONBodyTooLarge`,
  `TestChatHTTPErrorHugeBodyCapped`, `TestChatStreamHTTPErrorHugeBodyCapped`).
  API key is optional (requests go without auth header when empty); 401/403 errors hint about `AI_API_KEY`.
  Reasoning effort: OpenAI body `reasoning_effort` (value sent as-is; `DisableReasoningEffort`/`NoReasoningEffort`
  suppress it and `ReasoningEffortMap` remaps levels, including `""` = omit), Anthropic
  `thinking {type:"enabled", budget_tokens}` (minimal 1024 = low — Anthropic requires `budget_tokens >= 1024` /
  low 1024 / medium 4096 / high 8192 / xhigh 16384 / max 32768; `anthropicTokenPlan`: `max_tokens` keeps an
  answer reserve (target `budget + 8192`), clamped by `MaxTokensLimit`, `budget_tokens` clamped to
  `max_tokens - 4096` (or `- 1024` for tiny limits) and thinking disabled when < 1024 remains; default
  max_tokens 8192 gives 8192/9216/9216/12288/16384/24576/40960 for unset/minimal/low/medium/high/xhigh/max);
  omitted when unset or `DisableReasoningEffort`.
  `reasoning_content` echo (DeepSeek thinking mode): `Message.ReasoningContent` is parsed from OpenAI-compatible
  responses (normal and SSE `delta.reasoning_content`, accumulated but never streamed to the user as deltas) and
  persisted in the session history (redacted like content). With `Client.EchoReasoningContent` every assistant
  message carries `reasoning_content` (the stored text or `""`; other roles omit the field) — required by
  DeepSeek thinking mode, which answers `HTTP 400` otherwise (notably after a length-truncated answer with
  tool calls). `buildLLM` enables it automatically when the role provider is not anthropic and the base URL
  host contains `api.deepseek.com`, or forces it via the provider-level `reasoningContentEcho` option
  (`ResolveModelRuntimeSettings.ReasoningContentEcho`); off by default for every other endpoint (the field is
  absent from requests — backward compatible). Anthropic paths are untouched. Tests:
  `internal/llm/reasoning_echo_test.go`, `internal/agent/reasoning_echo_test.go`,
  `internal/providers/reasoning_echo_test.go`.
  Timeout: per-request timeout (including body read) comes from the resolved role (`llm_timeout`, seconds,
  default 120; `ARES_LLM_TIMEOUT` / `ARES_<ROLE>_LLM_TIMEOUT` / `agents.json` / `roles.json`).
  Headers: `Client.UserAgent` (optional test override; empty → `defaultUserAgent()` = `ares/<version>` from
  `buildinfo.Version` with leading `v`/`V` stripped, empty → `ares/dev`); `WithSessionID(ctx, id)` /
  `SessionIDFromContext(ctx)` attach a stable conversation id; `doPost` (shared by OpenAI and Anthropic,
  sync and streaming) sets `User-Agent` after all provider headers (always `ares/<version>`) and sets
  `x-opencode-session` from the context unless the request header already has it (OpenCode Go requirement).
  Context/output limit detection (`models.go`): `ModelsEndpoint(baseURL, provider)` → OpenAI-compatible
  `<base>/models` (trailing `/` trimmed, `/chat/completions` stripped; empty base URL → "", no detection)
  and Anthropic `<base>/v1/models` (default `https://api.anthropic.com/v1/models`; `/v1/messages` and
  `/messages` stripped). `DetectModelLimits(ctx, httpClient, provider, baseURL, apiKey, model, timeout)
  (ModelLimits, bool)` returns `ModelLimits{ContextWindow, MaxOutput}` from one GET (the compatibility
  wrapper `DetectModelContextWindow` returns only the context window); it sends `User-Agent:
  ares/<version>`, `Authorization: Bearer <key>` (OpenAI-compatible, non-empty key) or `x-api-key` +
  `anthropic-version` (Anthropic), accepts only 2xx, caps the body at 4 MiB and defaults the timeout to
  3 s. Parses top-level `data`/`models` arrays (or a bare array); entry id from `id`/`name`/`model`.
  Context = first positive int from `context_length`, `context_window`, `max_context_length`,
  `max_model_len`, `max_input_tokens`, `input_token_limit`, nested `limit.context`, then the same fields
  / `limit.context` inside `top_provider` (OpenRouter); output = first positive int from
  `max_output_tokens`, `max_completion_tokens`, `output_token_limit`, nested `limit.output`, then
  `top_provider` variants (JSON floats/numeric strings accepted). Matching exact id → case-insensitive →
  last `/` segment in either direction (entry `vendor/model` ↔ `model`); context and output resolve
  independently, a conflicting value within a tier zeroes only that value; `ok` = at least one limit > 0.
  In-memory cache (mutex map, key `provider|endpoint|model`, no api key): positive TTL 12 h, negative
  (network/HTTP/parse/timeout) 5 min, 401/403 not cached; `ResetModelContextCache()`,
  `CachedModelLimits(provider, baseURL, model)` / `CachedModelContextWindow` read the cache only (no
  network; the TUI context line uses the window, `AgentSystem.buildLLM` uses cached `MaxOutput` when
  `ModelContextDetect` is on). `FetchProviderModels(ctx, httpClient, provider, baseURL, apiKey, timeout)
  ([]RemoteModel, error)` returns `{ID, ContextWindow, MaxOutput, Type, Family, Name, Description}` from
  the same endpoint/headers/body cap (no cache; errors never include the response body). Tests:
  `internal/llm/models_test.go` (`TestModelsEndpoint`, `TestDetectModelContextWindowOpenAIFormats`,
  `TestDetectModelContextWindowAnthropicHeadersAndFormats`, `TestDetectModelContextWindowTopLevelArrayAndModelsKey`,
  `TestDetectModelContextWindowModelMatching`, `TestDetectModelContextWindowErrors`,
  `TestDetectModelContextWindowCache`) and `internal/llm/models_limits_test.go`
  (`TestDetectModelLimitsOpenCodeNestedLimit`, `TestDetectModelLimitsFlatFieldsAndTopProvider`,
  `TestDetectModelLimitsIndependentResolution`, `TestFetchProviderModels`,
  `TestFetchProviderModelsErrors`, `TestDetectModelLimitsCacheBothValues`).
  Images (`images.go`): `Image{MediaType, Data}` (`data` is standard base64 without the `data:` prefix;
  JSON `media_type`/`data,omitempty` — an empty `data` is omitted), `MaxImageBytes = 5 MiB` (decoded),
  `MaxImagesPerMessage = 4`, supported
  `image/png|jpeg|gif|webp`; `DetectImageMediaType(data)` (sniffing + magic signatures; `""` otherwise),
  `ImageFromBytes` (empty/over 5 MiB/unsupported type errors, base64-encodes), `ImageFromFile` (stat +
  limited read, the same checks), `ValidateImages` (count ≤ 4, supported media type, non-empty valid
  base64, decoded ≤ 5 MiB, and the decoded bytes sniffed via `DetectImageMediaType` must exactly match
  `media_type` — zeros labelled PNG or JPEG labelled PNG are rejected); `Message.Images` (`images,omitempty`
  in JSON/JSONL). Request shapes:
  OpenAI-compatible user message with images → `content` parts array `[{type:"text",text}]` (only when the
  text is non-empty) + `{type:"image_url", image_url:{url:"data:<media_type>;base64,<data>"}}` per image;
  Anthropic user message with images → content blocks `[{type:"image", source:{type:"base64", media_type,
  data}}, {type:"text", text}]` (image blocks first, text only if non-empty); messages without images keep
  a plain string `content` (unchanged). Tests: `internal/llm/images_test.go` (`TestDetectImageMediaType`,
  `TestImageFromBytesAndValidate`, `TestImageFromFile`, `TestValidateImages` — incl. content that does not
  match the declared `media_type`, `TestMessageImagesJSONRoundTrip`) and `internal/llm/images_request_test.go`
  (`TestOpenAIRequestWithImages`, `TestOpenAIRequestImagesWithoutText`, `TestAnthropicRequestWithImages`,
  `TestAnthropicRequestImagesWithoutText`).
  Tests: `internal/llm/headers_test.go` (`TestDefaultUserAgent`, `TestWithSessionIDContext` — empty/blank
  ignored, trimmed value, nested override, empty replacement keeps inner; `TestUserAgentAndSessionHeaderAllRequests`
  — UA and `x-opencode-session` on OpenAI Chat/ChatStream and Anthropic Chat, session header absent without
  context; `TestUserAgentOverridesAndDevDefault` — empty version → `ares/dev`, explicit `Client.UserAgent`
  override, a provider headers-map `User-Agent` cannot override it; `TestSessionHeaderExplicitNotOverwritten`
  — an explicit `x-opencode-session` in request headers is not replaced by the context id;
  `TestAnthropicStreamHeaders` — Anthropic `ChatStream` sends UA and session header).
- `internal/providers/` — pure preset data for the TUI menu/pickers: order `deepseek`, `openai`, `anthropic`,
  `openrouter`, `google`, `groq`, `mistral`, `xai`, `opencode-go`, `ollama`, `lmstudio`, `custom` (`ID`,
  display `Name`, ARES
  `API` = `openai`|`anthropic`, `BaseURL`, `APIKey` — only an explicit/interpolated `apiKey` from
  `models.json` (never filled from env; empty for built-ins, never shown in UI) — `DefaultModel`, `Models`
  `ModelInfo{ID, Desc, Context, MaxTokens, NoReasoningEffort, ThinkingLevelMap, Cost}`), `NeedsKey`,
  `KeyHint`, `KeyEnv`/`KeyEnvs` (`KeyEnvList()` = `KeyEnv` then `KeyEnvs`, no empty/duplicate) as metadata
  for the runtime `providerKeyResolver` fallback, `Headers`, `DisableReasoningEffort`, `MaxTokensField`,
  `BearerAuth`, `PromptCaching`; `presets_extra.go` embeds `presets_extra.json` (`go:embed`, generated from
  models.dev/Pi: 26 extra presets (incl. subscription presets `alibaba-token-plan`/`alibaba-token-plan-cn`
  with the full 25-model chat catalog and `thinkingLevelMap`/`noReasoningEffort`) + `existingModelAdditions`: an existing model id is updated in place
  (`mergeModelAddition`: only explicitly set Context/MaxTokens/Desc/Cost/ThinkingLevelMap/NoReasoningEffort/Hidden
  replace values, id and order preserved — e.g. `deepseek-flash` gets 1,048,576/393,216 + cost/map,
  `mistral-large-latest` updated), new ids are appended; `Presets()`/`Find()` deep-copy
  maps/slices/pointers; `ResolveModelRuntimeSettings`/`ModelRuntimeSettings` resolve provider+model
  runtime settings for `AgentSystem.buildLLM`); the `opencode-go` preset:
  `Name: "OpenCode Go"`, `API: "openai"`, `BaseURL:
  "https://opencode.ai/inference/go/openai/v1"`, `DefaultModel: "kimi-k3"`, `NeedsKey: true`, `KeyHint:
  "https://opencode.ai/console"`, `KeyEnv: "OPENCODE_API_KEY"`, static snapshot of all 34 chat models
  from `GET https://opencode.ai/inference/go/openai/v1/models` (kimi-k3 first; `limit.context` →
  `Context`, `limit.output` → `MaxTokens`, `cost.text` → `Cost`, model `name` → `Desc`); the `deepseek`
  preset lists `deepseek-flash` (1,048,576/393,216) and `deepseek-v4-pro` (the `deepseek-chat` /
  `deepseek-reasoner` aliases are removed — not listed by the provider API);
  `Presets()` returns a copy in order (static, no env resolution), `Find(id)` (case-insensitive), `Match`/`MatchIn(list, api, baseURL)`
  (case-insensitive, trailing `/` ignored, empty URL and `custom` never match), `ModelsFor`/
  `ModelsForIn(list, api, baseURL)`. `Load(settingsDir)` reads the optional `<settingsDir>/models.json`
  (`{"providers": {<id>: {name, api, baseUrl, apiKey, keyEnv, keyEnvs, needsKey, keyHint, defaultModel, headers, disableReasoningEffort, maxTokensField, bearerAuth, promptCaching, reasoningContentEcho, models: [{id, desc, maxTokens, reasoning, noReasoningEffort, thinkingLevelMap, cost}]}}}`;
  empty/whitespace settingsDir or a missing file → `Presets()`; `{}` / empty `providers` / top-level `null`
  → `Presets()` (no error; `json.Unmarshal` of `null` yields the zero struct); invalid JSON syntax or a
  non-object top level, e.g. an array, → error; unknown JSON fields ignored): validation — id regex
  `^[a-z0-9][a-z0-9_-]{0,63}$`, `api` trimmed/lowercased
  only `openai`|`anthropic` (empty allowed: a new provider defaults to `openai`, a built-in override keeps
  its API), a new provider requires a non-empty `baseUrl`; invalid JSON/read error/bad id/bad api/missing
  baseUrl → error (no partial list). Same id as a built-in: only provided non-empty `name`/`api`/`baseUrl`/
  `apiKey`/`keyEnv`/`keyHint`/`defaultModel` override (empty keeps the built-in), `needsKey` (`*bool`) only when
  present, a non-empty `models` (trimmed ids, empty ids skipped, trimmed desc) replaces the built-in list,
  empty/missing keeps it. New ids are appended after the built-ins and before `custom` (sorted by id;
  `custom` always last; `name` defaults to id, `api` → `openai`, `needsKey` defaults to `true`, fields
  trimmed). `apiKey` is interpolated at load via `interpolateAPIKey`: `$NAME`/`${NAME}`
  (`[A-Za-z_][A-Za-z0-9_]*`) from the process env (`os.Getenv`; missing → empty), `$$` → literal `$`,
  malformed `${…}`/`$1`/lone `$` kept as-is. `Load` does NOT resolve `KeyEnv`/`keyEnv` into `Provider.APIKey`
  (no `os.Getenv` in the providers package; `KeyEnv`/`keyEnv` are metadata; the runtime resolves them in
  `app.providerKeyResolver`: explicit env key > active stored named key > `KeyEnv`); an explicit or
  interpolated `apiKey` always wins. Lookup data
  only, not a live model catalog. Scoped models:
  `matchWild(pattern, s)` (`*` — any runes including `/`, `?` — one rune, case-insensitive),
  `InScope(patterns, providerID, modelID)` (empty/all-empty patterns → true; a pattern with `/` is matched
  against `<providerID>/<modelID>`, without `/` against `modelID` only), `FilterModels(patterns, providerID,
  models)` (keeps order, returns a fresh slice or nil), `SortModelsByID(models []ModelInfo) []ModelInfo`
  (copy of the slice sorted alphabetically by `ID`, case-insensitive, tie-break by the ID as-is; the catalog /
  `models.json` order stays untouched; `FilterModels` still preserves order). Tests: `internal/providers/providers_test.go`
  (`TestPresetsOrderedUniqueAndComplete`, `TestOpenCodeGoPreset` — fields/base URL/kimi-k3/KeyEnv/KeyHint,
  `TestFind`, `TestMatchNormalizesAndRejectsUnknown`, `TestModelsFor`, `TestDefaultsMatchARESDefaults`),
  `internal/providers/presets_extra_test.go` (`TestAlibabaTokenPlanPresets` — fields/base URLs/KeyEnvList/MatchIn,
  25 chat models with limits/`thinkingLevelMap`/`noReasoningEffort`, identical CN model list),
  `internal/providers/load_test.go` (`TestNewPresetsSanity`, `TestLoadMissingFileEqualsPresets`,
  `TestLoadOverridesBuiltin` incl. `keyEnv` merge, `TestLoadAPIKeyInterpolation`, `TestLoadReturnsFreshCopy`,
  `keyEnv` tests showing `Load` keeps `Provider.APIKey` unchanged/empty and preserves `KeyEnv` metadata).
  `models_file_write.go`: `BuildMergedModelsJSON(settingsDir, patches)` merges patch maps field-by-field
  into raw `models.json` objects (unknown fields/top-level keys kept), validates the result with
  `applyModelsData` (shared with `Load`) and returns formatted JSON without writing; `ExistingProviderFields`
  and `ValidProviderID` are exported for the importer. `models_file_write_test.go` covers merge/preservation
  and validation before write.
- `internal/roles/` — configurable agents: built-in defaults (tools, prompts, delegation) for
  `orchestrator_smart` (default primary), `orchestrator`, `build`, `plan`, `worker`, `reviewer`,
  `worker-very-smart`, `explore` (8 total; `explore` is a read-only search subagent with `exploreTools`:
  `grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`, `self_log`, `self_diff`;
  `can_delegate` false, not primary); `agents.json` loading/merging/validation and legacy `roles.json` compatibility;
  per-role tool selection; default system prompts (EN primary, RU translation; custom system prompts are
  never translated) + runtime context block. Lookup: `findAgentsFile` — `ARES_AGENTS_FILE` (must exist;
  relative to settings dir) → `<settingsDir>/agents.json` → `<dataDir>/agents.json` (`""` = absent);
  `findRolesFile` — `ARES_ROLES_FILE` → `<settingsDir>/roles.json` → `<dataDir>/roles.json`.
  `ask_user` support: listed in `BuiltinToolNames`; `orchestratorTools` (and `buildTools` =
  `workerTools` + `ask_user`, `planTools` = `reviewerTools` + `ask_user`) include it, so
  `orchestrator_smart`, `orchestrator`, `build`, `plan` have it while `worker`, `reviewer`,
  `worker-very-smart`, `explore` do not; `plan`'s read-only guard (`isReadOnlyRole`) does not block it; tests:
  `internal/roles/agents_config_test.go` `TestBuildAndPlanAgents` (plan has `ask_user`, primary agents
  have it, subagents do not, `BuiltinToolNames["ask_user"]`).
  `edit` support: `orchestratorTools` includes `edit` — the default orchestrators (`orchestrator_smart`,
  `orchestrator`) may make targeted edits and run tests/scripts (`shell_exec`) to verify facts, but delegate
  the main work to workers; they still have no `self_write`/`self_commit`/`self_reset`/`workspace_write`
  and `self_branch` is `current`/`list` only; `isReadOnlyRole` still covers only `reviewer`/`plan`/`explore`
  (`internal/tools/builtin/readonly.go`, `internal/permissions/policy.go`, `internal/app/selfconfig.go`);
  tests: `internal/roles/roles_test.go` `TestOrchestratorsHaveEditWithoutSelfMutators` (`internal/agent`
  `TestRoleToolMatrix`).
  `self_config` support: `self_config` is listed in `BuiltinToolNames` and in `readTools` (so built-in
  agents with `readTools` get it — not `explore`; `plan`/`reviewer`/`explore` get/validate only — `apply` is denied in `app/selfconfig.go`);
  `ValidateAgentsContent(cfg, settingsDir, env, availableTools, content)` parses candidate `agents.json`
  content strictly and runs the same merge/validation path as `Load` (built-in agents + legacy `roles.json`
  merge via `buildConfig`, tool validation, presets from `providers.Load`); it resolves the source through
  `AgentsFilePath` and propagates a missing/invalid `ARES_AGENTS_FILE` error before parsing/merge;
  `CanonicalAgentsContent(content)`
  re-encodes JSON with 2-space indentation, `SetEscapeHTML(false)` (no HTML escaping of `&`/`<`/`>`) and a
  trailing newline; `WriteAgentsContent(path, content)` canonicalizes and writes atomically (creates parent
  dirs; rejects empty path).
  Write helpers for the TUI (`internal/roles/agents_file.go`): `AgentsFilePath(settingsDir, dataDir, env)`
  applies the same lookup (an existing `ARES_AGENTS_FILE` — relative to settings dir — → settingsDir →
  dataDir; absent → `<settingsDir>/agents.json` with `exists=false`); `SetAgentModel(path, agentID, model,
  effort)` reads the file as `map[string]json.RawMessage` (preserving other agents, raw top-level fields and
  `default_agent`), sets `agents.<id>.model = "preset/model"` and optional `thinking` (empty effort removes
  `thinking`), and writes the file atomically with readable 2-space JSON output via `json.Encoder`
  (`SetEscapeHTML(false)` — `&`/`<`/`>` are preserved, no HTML escaping; map key order/indentation may
  change; parent dirs and the file are created when absent; empty path/agent/model or an invalid effort is an
  error); `ResetAgentModel(path, agentID)` removes `model` and `thinking` of the agent, deletes the agent
  entry when it becomes empty, and is a no-op when the file/agent/fields are absent; `SetAgentFallback(path,
  agentID, fallback)` validates trimmed non-empty unique specs (`roles.error.modelSpec`,
  `roles.error.agentFallbackDuplicate`) and at most 8 (`roles.error.agentFallbackTooLong`), writes
  `agents.<id>.fallback` preserving other fields, and removes the field (and an entry left empty) on an
  empty list (no-op when the file/agent/field is absent); `SetAgentSystemPrompt(path, agentID, prompt)`
  normalizes CRLF→LF, writes `agents.<id>.system` atomically (2-space, preserves other fields/agents,
  creates the file when absent), and on an empty/whitespace prompt removes `system` (and an entry left
  empty) as a no-op when the file/agent/field is absent. Agent creation/deletion helpers (TUI creation
  wizard): `IsBuiltinAgent(name)` (name in `builtinDefs()`), `ToolPresets()` — `[]ToolPreset{ID, Tools}`
  for `worker` (copy of `workerTools`), `reviewer` (`reviewerTools`), `explore` (`exploreTools`), `all`
  (`[WildcardTools]`) returning copies of the slices; `ValidateNewAgentID(path, id)` — empty path error,
  id trimmed, non-empty and without whitespace/`/`/`\` (`roles.error.agentName`), not built-in
  (`roles.error.agentIDBuiltin`), not already in `agents.json` (`roles.error.agentIDExists`), localized via
  `i18n.Lang()`; `AddAgentInput{ID, Description, Mode, Model, System, Tools, CanDelegate, Hidden}` and
  `AddAgent(path, in)` — validates id (`ValidateNewAgentID`), mode (empty → `ModePrimary`, `ValidMode` →
  `roles.error.agentMode`), non-empty `system` with CRLF→LF (`roles.error.agentSystem`), non-empty `tools`
  (`roles.error.agentTools`; empty name → `roles.error.emptyTool`; `delegate` → `roles.error.delegateInTools`),
  non-empty `model` via `parseModelString`, then writes `agents.<id>` atomically (canonical 2-space JSON,
  creates the file when absent, preserves other agents/top-level fields/`default_agent`; `description`/
  `model` written only when non-empty, `can_delegate: true`/`hidden: true` only when set); `DeleteAgent(path,
  agentID) (bool, error)` — empty path/id errors, built-in → `roles.error.agentBuiltinDelete`, missing
  file or entry → `false, nil` (no-op, the file is not created/changed), otherwise removes `agents.<id>`,
  writes the file atomically preserving other entries and returns `true, nil` (the boolean lets the TUI
  distinguish a legacy `roles.json`-only role). Tests:
  `internal/roles/agents_add_test.go`: `TestAddAgentAndDeleteAgent`, `TestValidateNewAgentIDAndToolPresets`.
  All write helpers are used by the TUI
  `/agent` settings dialog: write → `PersistSettings(nil, nil)` → on a reload error the previous file bytes
  are restored (a newly created file is removed) and the error is shown; a backup-read error aborts before
  writing. After a successful reload the TUI also checks that the active session's agent is still
  primary-capable: if not, it restores the previous file, reloads the previous config (`PersistSettings(nil,
  nil)`) and shows `tui.agent.reloadLostRole`. Creating `agents.json` switches from legacy `roles.json`-only
  semantics to `agents.json` precedence rules. `agents.json` is decoded strictly (`decodeStrictJSON`, unknown fields rejected): `default_agent`,
  `agents.<id>` fields `description`, `mode` (`ModePrimary`/`ModeSubagent`/`ModeAll`, `ValidMode`), `model`
  (string or object via `parseModelString`/`parseAgentModel`: `"presetID/modelID#effort"`, object
  `{preset, model, thinking}`, or null; `applyModelSelection` resolves the preset via
  `providers.Load(settingsDir)` → preset API/base URL/model, `#effort` sets reasoning effort, explicit
  `thinking`/`provider`/`base_url` override it — an explicit `provider` without `base_url` clears the
  preset-derived base URL so the provider default applies, explicit `base_url` still wins; unknown preset
  → `roles.error.presetNotFound`), `system`, `tools`, `can_delegate`, `delegate_to`, `max_steps`/`steps`,
  `provider`, `base_url`, `api_key_env`, `hidden`, `disabled`. `RoleConfig` gained `Mode` and `Hidden`;
  `Config.PrimaryAgents()` returns the ordered non-hidden `primary`/`all` agents; `Config.IsPrimaryRole(name)`
  reports that the role exists and has mode `primary`|`all` (hidden primary agents count; subagent-only
  roles are false) — primary-session checks in `PrepareRun`, CLI `--continue`/`--fork`/`--session`, RPC,
  TUI `/sessions`/`useSession`/import and web `POST /api/sessions/{id}/messages` use it and run such a
  session under its own saved role (tests: app `TestPrepareRunAcceptsLegacyOrchestratorSession`, CLI
  `internal/cli/legacy_session_test.go` `TestRunLegacyOrchestratorSessionContinueFork`, TUI
  `TestLegacyOrchestratorSessionListAndUse`, web `TestMessagesAcceptsLegacyOrchestratorSession`).
  `buildConfig`: precedence role env
  (`roleEnvLookup`, prefix from `config.RoleEnvPrefix` — `ORCHESTRATOR_SMART`, `ORCHESTRATOR`, `BUILD`,
  `PLAN`, `WORKER`, `REVIEWER`, `VERY_SMART` for `worker-very-smart`, generic uppercase for custom names)
  > `agents.json` > legacy `roles.json` > builtin defaults (per field: with `agents.json` present legacy
  `roles.json` applies through `applyLegacyRole` with an `agentFieldMask` of fields `agents.json` set
  explicitly; it may override any existing agent — builtin or custom from `agents.json` — but only fields
  not set in `agents.json`, and cannot add agents (`replace_defaults` ignored); env still wins over both;
  without `agents.json` legacy `roles.json` semantics including `replace_defaults` are kept). With
  `agents.json` present: builtins + file agents, `disabled: true` removes an agent (builtin or custom).
  Validation: new custom agent requires non-empty `system` + `tools`, ids without whitespace/`/`,
  `default_agent` must exist, be non-disabled, non-hidden and mode `primary`|`all`, `delegate_to` targets
  must exist, be non-disabled and mode `subagent`|`all` (default `delegate_to` for a delegating custom
  agent = all other non-hidden `subagent`/`all` agents; built-in default lists and generated defaults are
  filtered against `disabled` targets before validation, so `{"agents":{"explore":{"disabled":true}}}` loads
  and drops `explore` from `orchestrator_smart`'s default list, while an explicit user `delegate_to` to a
  disabled role still fails with `roles.error.delegateToDisabled`); `orchestrator_smart` default list is
  `worker`, `reviewer`, `worker-very-smart`, `explore`; `orchestrator` stays `worker`, `reviewer`; a
  `hidden: true` agent is excluded from default
  lists but stays delegable by explicit name; test `TestHiddenSubagentExcludedFromDefaultDelegateTo`,
  `TestAgentsJSONCustomAgentLegacyRolesOverridePrecedence`), tools validated against available tools
  (`mcp_*` excepted, `delegate` forbidden); legacy mode/hidden fields accepted in `roles.json` too.
  Prompts (`internal/roles/prompts.go`): `BuildSystemPrompt` composes a stable pi-style base — shared
  `assistantRules` (RU+EN: preamble, read-before-edit, minimal complete change in code style,
  safety/secrets, path guards, workspace vs ARES root, grep/glob instead of shell search, conditional
  `self_write`/`workspace_write`, knowledge tools, `integrations_list` and `usage_stats` when available to
  the role, concise answers, `Show file paths clearly…`, reply in the user's language, ask the user when
  ambiguous) + `roleSection`/`assistantBase` (role block + ARES context: `orchestrator_smart`,
  `orchestrator`, `build`, `plan`, `worker`, `reviewer`, `worker-very-smart`, `explore`; builtin prompt
  funcs `orchestratorPrompt`, `simpleOrchestratorPrompt`, `buildPrompt`, `planPrompt`, `workerPrompt`,
  `reviewerPrompt`, `verySmartPrompt`, `explorePrompt` delegate to `assistantBase`) — then appends
  `evolutionBlock` only when `PromptOptions.Evolution` is true (evolution branch, `self_branch`/`self_checks`/
  `self_commit`/`self_reset`/`self_push`/`self_merge`, `self_trial`, `evolution_setup` rebuild readiness,
  docs/changelog/readme/AGENTS rules, `integrations/`, "evolution is an extra mode", `self_branch`
  `current`/`list` restriction for `orchestrator_smart`, `orchestrator`, `plan`, `reviewer` and `explore`);
  `AgentSystem.Run` sets `Evolution: config.IsRepoDir(ctxSnap.RootDir)`, so outside an ARES repo prompts
  have no evolution block and `evolutionPromptLine` returns `""` (no Rebuild line).
  `orchestratorSection` (smart vs simple): smart escalates to `worker-very-smart` and delegates broad
  read-only search to `explore` (independent explore assignments can run in one parallel delegate batch);
  simple uses worker/reviewer only (≤ 2 rounds, no `worker-very-smart`, no `explore`); both tell the
  orchestrator to analyse/verify facts and coordinate rather than implement the main work: it may
  read/search code, make targeted edits (`edit`) and run tests/scripts (`shell_exec`), but delegates
  implementation to the worker via `delegate`, has no `self_write`/`self_commit`/`self_reset`/
  `workspace_write`, must not run `self_checks` itself, and follows efficiency rules (no routine git
  status/log/diff, no per-step `usage_stats`/knowledge notes, one complete worker assignment incl. docs,
  docs/changelog-only leftovers fixed via `edit` without a new reviewer cycle, no trifle questions);
  `TestAgentPromptEscalationAndSimpleOrchestrator` checks the wording, the absence of the old "never
  modify files" prohibitions and the Evolution gating (false → no evolution block, true → `evolutionBlock`
  with the `self_branch` current/list rule).
  `buildSection` (pi-style base + build role block: edits code and runs checks, never commit broken code,
  `self_checks` once at the end, docs in the same change; evolution rules come only from `evolutionBlock`
  when RootDir is the ARES repo), `planSection` (read-only step-by-step plan, never modifies files/settings
  or runs state-changing commands), `workerSection`/`verySmartSection` (executor, `self_checks` once,
  one commit, docs in the same assignment, `self_reset` caveat "evolution branch only, never main/master"),
  `reviewerSection` (synchronous tests with large `timeout_ms`, targeted tests, full `go test ./...` at
  most once, docs-only fixes in one pass), `exploreSection` (RU/EN read-only search subagent: compact
  structured report with `path:line`, parallel `grep`/`glob`, no writes/`shell_exec`, no delegation, max
  ~30 lines of excerpts). Tests: `internal/roles/prompts_evolution_test.go`
  (`TestBuiltinPromptBaseAndEvolutionGating`, `TestPromptEfficiencyRules`, `TestCustomPromptEvolutionGating`),
  `internal/agent/prompt_evolution_test.go` (`TestRunSystemPromptSelfUpdateGatedByRepoRoot`,
  `TestEvolutionPromptLineEmptyOutsideRepo`). `RoleConfig.ToolsRestricted` is an
  in-memory flag (never from the config files) set by the CLI `--tools` filter: `ToolsForRole` with
  `ToolsRestricted` maps the registry by name (skipping `delegate`) and returns only the names from
  `rc.Tools` in the LISTED order — no wildcard, no automatic inclusion of non-builtin (`mcp_*`/integration)
  tools. `RoleConfig.ToolsStrict` is set by `applyFileAgent` when `agents.json` has an explicit `tools`
  list without `"*"` (not by legacy `roles.json`): `ToolsForRole` then adds non-builtin tools only when
  listed exactly or matched by an `mcp_<prefix>*` pattern in `rc.Tools` (`matchesStrictMCPTool`); without
  `ToolsStrict` normal roles keep the old branch (built-ins by list or `*` + all non-builtin tools except
  `delegate`). Tests: `internal/roles/tools_strict_test.go` (`TestToolsForRoleStrictExplicitTools`,
  `TestToolsForRoleStrictExactIntegrationTool`, `TestToolsStrictSurvivesLegacyMask`),
  `internal/roles/agents_config_test.go` (`TestAgentsJSONModelStringPresetAndEffort`,
  `TestAgentsJSONModelObjectAndExplicitOverrides`, `TestAgentsJSONCustomProviderFromModelsJSON`,
  `TestAgentsJSONCustomAgentDefaultsAndDisable`, `TestAgentsJSONValidationErrors`,
  `TestAgentsJSONStepsAlias`, `TestAgentsJSONEnvOverridesAndLegacyRolesPrecedence`,
  `TestAgentsFileLookup`, `TestAgentsLegacyPrimaryModeValidation`,
  `TestAgentPromptEscalationAndSimpleOrchestrator`, `TestBuildAndPlanAgents`,
  `TestAgentsJSONWithOnlyRolesLegacyReplaceStillWorks`, `TestHiddenSubagentExcludedFromDefaultDelegateTo`,
  `TestAgentsJSONCustomAgentLegacyRolesOverridePrecedence`, `TestAgentsDefaultPrimaryIsSmart`),
  `internal/roles/agents_file_test.go` (`TestAgentsFilePathLookup` — existing `ARES_AGENTS_FILE` must exist
  (missing → error naming `ARES_AGENTS_FILE`) and resolves relative to settings dir, settingsDir → dataDir
  fallback and priority, absent → `<settingsDir>/agents.json` for creation;
  `TestCanonicalAndWriteAgentsContent` — 2-space indent, no HTML escaping (`<coder>` preserved), trailing
  newline, valid JSON, invalid content rejected without creating a file, `WriteAgentsContent` writes exact
  bytes; `TestValidateAgentsContent` — candidate content merged, `Source` set to the `ARES_AGENTS_FILE`
  path, missing `ARES_AGENTS_FILE` error, unknown field/tool/bad mode/unknown default errors;
  `TestSetAndResetAgentModelPreservingFields` — model/thinking
  written, empty effort removes `thinking`, reset removes `model`/`thinking` while keeping other fields and
  agents, reset of an absent agent/file is a no-op; `TestSetAgentModelCreatesFileAndRejectsInvalid` — file
  and parent dirs created, invalid effort/empty model/agent/path rejected; `TestSetAgentFallbackPreservesFieldsValidatesAndClears`
  — fallback order/other fields preserved, clear removes the field (and an empty-only-fallback entry),
  missing file no-op on clear / created on set, 9 items/duplicate/empty spec/agent/path rejected without
  touching the file, RU duplicate error) and
  `internal/app/agents_config_test.go` (`TestPrepareRunAcceptsLegacyOrchestratorSession`,
  `TestRuntimeAppliesAgentsJSONModelAndEffort`); CLI `ares roles`
  text/JSON prints `mode` (and `hidden` in JSON; `roles.providerLine`, `roles.modelLine`,
  `roles.list.header`, `roles.primary.label`).
- Per-turn cost budget, prompt-cache prefix and knowledge auto-context (`internal/agent/budget.go`,
  `internal/agent/knowledge_context.go`, `internal/agent/loop.go`, `internal/agent/system.go`,
  `internal/roles/prompts.go`, `internal/knowledge/relevant.go`): `StopBudget StopReason = "budget"`;
  private `costTracker{mu, limit, spent}` in `context.Context` under `costTrackerCtxKey{}` — created at
  the top of `RunAgent` when `RunAgentOptions.MaxCostUSD > 0` and no tracker is inherited, otherwise the
  inherited tracker is reused as is (delegated subagents share the root turn budget through `ctx`, their
  own `MaxCostUSD` is ignored while inherited; a new root `Run` gets a fresh tracker). `response.Usage.CostUSD`
  is added to the tracker after each successful LLM response, independently of `OnUsage`; the budget check
  `budget.overBudget()` sits at the very top of the `for` loop, before `steps++` and `prepareRequest()`
  (no extra LLM call/compaction after the limit), emits a single `EventDone` with `StopReason: StopBudget`
  and returns `&RunAgentResult{..., StopReason: StopBudget, Steps: steps}, nil`; `Run` returns
  `(&RunOutcome{StopReason: StopBudget}, nil)` (soft stop). `AgentSystem.Run` picks
  `roleCfg.MaxCostUSD` else `Config.MaxCostUSD` (`ARES_MAX_COST_USD`, `nonNegativeFloat`); `fileAgent`/
  `RoleConfig` carry `MaxCostUSD` (`max_cost_usd`), validated in `applyFileAgent` (`< 0`/NaN/Inf →
  `roles.error.maxCostUSD`), shared by `Load`/`ValidateAgentsContent`. `delegateTool` returns the localized
  `agent.subagentBudgetNote` on `StopBudget`; `cli.go` prints `event.doneBudget`/`event.subagentEndBudget`,
  `tui/format.go` prints `tui.doneBudget`/`tui.subagentEndBudget`; `ares run` exits `2` for non-`StopFinal`.
  `PromptOptions.VolatileLines` + `RepoInfo`/`TaskInfo` are rendered last in `BuildSystemPrompt`, after
  `ExtraPrompts`/`AGENTS.md`, under the localized `Current turn context (may change between turns):` header
  (`AgentSystem.Run` passes `evolutionPromptLine(ctx)` as `VolatileLines`) — stable common prefix across turns;
  `roles.BuildSystemPrompt` composes the pi-style base (`assistantRules` + `roleSection` + `contextLines`),
  appends `evolutionBlock` only when `PromptOptions.Evolution` is true, and `AgentSystem.Run` sets
  `Evolution: config.IsRepoDir(ctxSnap.RootDir)` (default prompts live in `internal/roles/prompts.go`);
  `evolutionPromptLine(ctx)` returns `""` for a non-repo RootDir without calling `evolve.Check` (no
  Rebuild line; TUI `effectiveSystemPrompt` passes the same `Evolution` flag);
  prompt build honors the turn ctx (`ctx.Err()` → `Run` returns the ctx error before creating a session /
  before any LLM call; `evolutionPromptLine(ctx)`/`repoPromptLine(ctx)` return `""` and do not cache a
  canceled result; `evolve.Check` uses `sdk.StatusCtx`, `knowledge.SearchRelevantCtx(ctx, ...)` stops the
  scan on cancel; `buildinfo.resolveGit` does not cache a result computed under a canceled ctx);
  then `Run` appends `<knowledge-context>` (if `Config.KnowledgeAutoContext`, `depth == 0`, not ephemeral,
  non-empty `KnowledgeDir`/`input`) built by `buildKnowledgeContextBlock` from
  `knowledge.Store.SearchRelevantCtx(ctx, input, 3)` (BM25-lite, RU/EN stop words, `matched >= 2` or single long
  term; scan cap 300 notes/4 MiB; ≤3 notes; ≤1500 runes; `security.Redact`, service tags stripped; never
  written to `Storage`). Config env: `ARES_MAX_COST_USD` (0 = off), `ARES_KNOWLEDGE_AUTO_CONTEXT` (default on;
  `0`/`false`/`off`/`no` off).
- `internal/agent/` — `loop.go` (LLM↔tools loop, events, `MakeSessionTitle`, usage recording incl. per-call
  `CostUSD` from the response usage; each executed tool is timed around `Registry.Execute` and reported via
  `AgentEvent.DurationMs` on `EventToolResult` plus a usage record `{kind:"tool", tool:<name>, duration_ms}`
  through `OnUsage`; tools not executed (blocked/cancelled) get no tool record and `DurationMs` 0; uses
  `ChatStream` when the LLM implements `StreamLike` and emits `assistant_delta` per non-empty text delta with
  secrets redacted, then the final `assistant_text`; chat-only LLMs emit no deltas; queue injection:
  after every assistant response and its tool calls pending steering messages are injected as user messages
  (`injectQueued`, secrets redacted) and the loop continues even without tool calls; follow-up messages are
  injected only when the agent is ready to finish and steering is empty; queue polling modes:
  `RunAgentOptions.SteeringMode`/`FollowUpMode` — `queueModeAll` (case-insensitive `all`) takes all pending
  via `takeSteering`/`takeFollowUp`, otherwise `takeSteeringOne`/`takeFollowUpOne` takes one message per
  poll/turn and the rest stay queued for later steps; both are FIFO and count as steps
  toward `MaxSteps`; tool batch execution: preflight for all calls before any tool of the batch starts —
  parse args, emit `tool_start`, check the registry, `BeforeToolCall` hook; unparseable/unknown/blocked
  calls get an `Error: ...` result without running (isError=true, hooks skip the after hook); `executable`
  calls run in parallel by default (goroutines) or sequentially — `RunAgentOptions.ToolExecution`
  ("parallel" default | "sequential", compared case-insensitively); global `"sequential"` always forces the
  batch sequential without calling the predicate; otherwise any tool in the batch with
  `Tool.ExecutionMode == "sequential"` forces the whole batch sequential UNLESS the optional
  `RunAgentOptions.ParallelSafeCall(call llm.ToolCall) bool` predicate approves that call (called
  synchronously in the loop goroutine before tool goroutines start; `nil` = old behavior). `AgentSystem.Run`
  precomputes an immutable `parallelSafeTargets` map (`buildParallelSafeDelegatePredicate` in
  `internal/agent/system.go`) and passes a closure that only parses the `delegate` JSON args and reads that
  local map (no mutable `AgentSystem` fields). A target is parallel-safe iff it is in the caller's
  `delegate_to`, exists/enabled, is `subagent`/`all`, `can_delegate == false`, and ALL effective
  `Roles.ToolsForRole` tools are in the strict read-only allowlist (`parallelSafeDelegateToolNames`, 18
  names: `grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`, `self_log`,
  `self_diff`, `knowledge_read`, `knowledge_search`, `knowledge_list`, `usage_stats`, `web_fetch`,
  `projects_list`, `project_get`, `task_current`, `skill_read`, `integrations_list`); `shell_exec`,
  `self_branch`, `self_config`, `self_checks`, `go_sdk`, `evolution_setup`, `knowledge_sync` (sequential
  mutating tool — deliberately not in the allowlist), `mcp_*` and unknown/write tools
  are excluded — built-in `reviewer` has `shell_exec` and stays sequential, `explore` and custom read-only
  subagents are parallel-safe. `delegate` keeps `ExecutionMode: "sequential"` on the tool; `preflight`
  (`BeforeToolCall`/permissions) stays sequential before goroutines; parallel `tool_result` events come
  in completion order while history/tool messages are pushed in assistant source order; `RunAgent`'s emit
  mutex serializes `OnEvent` calls of that run, and `AgentSystem` has a shared `eventMu`/`emitEvent` mutex
  serializing all `s.onEvent` calls (Run emit, delegate start/end, child runs); `AfterToolCall` runs after
  execution and can rewrite the result (redacted before events/messages), may be called concurrently in
  parallel mode (must be goroutine-safe); its `isError` argument is the heuristic `strings.HasPrefix(result,
  "Error:")` for executed calls (Registry.Execute encodes tool errors as `Error: ...` result strings) and
  the hook cannot change `isError`; hook panics are not recovered (tool panics are recovered by
  `Registry.Execute`); `AgentSystem.Run`'s `emit` drops `EventAssistantDelta` when `depth > 0` before
  taking `eventMu`, because the TUI has one `streamIdx` per session and parallel subagent deltas would
  otherwise mix into foreign blocks; subagents' full/intermediate replies arrive as atomic
  `EventAssistantText` with their `Role` (tools as `EventToolStart`/`EventToolResult` with that role),
  while root turns and direct `RunAgent` calls keep streaming deltas;
  `Registry.Execute`); hooks: `ToolCallInfo{ID, Name, Arguments, Parsed}`,
  `BeforeToolCallFunc(ctx, call, tctx) (block bool, reason string, terminate bool)` — block turns the result
  into `Error: Blocked: <reason>` (or `Error: Blocked` when empty; reason redacted, isError=true); the
  permission policy (`internal/agent/permissions.go` `composePermissionHook`, when `AgentSystem.permissions`
  is non-nil) wraps the external `BeforeToolCall`: `allow` calls the external hook, `deny` blocks without
  asking, `ask` asks `ToolContext.AskPermission` (nil → safe deny, never hangs; `PermissionOnce`/`PermissionSession`
  allow and the latter grants `permissions.GrantKey` in the shared `Manager`, `PermissionDeny`/error/unknown/cancel
  block with `terminate=false`), docs [agent.md](agent.md) "Tool permissions";
  `AfterToolCallFunc(ctx, call, result, isError) (newResult string, terminate bool)`; `terminate` is a
  per-call hint OR-ed from `BeforeToolCall` (even when it does not block) and `AfterToolCall`, and when
  every finalized result in the non-empty batch has terminate=true the run ends right after the batch
  (`done` with `StopFinal`, no next LLM call); parse error/unknown tool skips hooks; blocked reasons and
  after-hook results are redacted; transient LLM retries and overflow recovery: `RunAgentOptions.MaxRetries`
  (0 = no retries; negative treated as 0), `RetryDelay` (base, default 500 ms when <= 0) and `RecoverOverflow`;
  `callLLM` retries a failed call only while no non-empty streaming text delta was emitted (`emitted`), ctx is
  not canceled, the error matches `isTransientLLMError` and `attempt < MaxRetries`; `isTransientLLMError` is a
  text heuristic (lowercased error contains `http 429`, `http 5`, `rate limit`, `rate_limit_error`,
  `too many requests`, `overloaded`, `overloaded_error`, `temporarily`, `timeout`, `таймаут`, `i/o timeout`,
  `tls handshake timeout`, `connection reset`, `connection refused`, `econnreset`, `socket hang up`,
  `unexpected eof`, `no such host`, `bad gateway`, `service unavailable`, `service_unavailable`,
  `internal server error`, `upstream error`, `upstream connect`, or ends with `eof`; errors containing
  `context canceled`/`context deadline exceeded` are not
  transient — the llm client's per-request timeout text contains `таймаут`, so it is retried); before each
  retry emits `EventRetry` (`"retry"`, `AgentEvent.Attempt` = retry number 1-based, `Message` = redacted error)
  and waits `computeRetryDelay(attempt, RetryDelay, RetryAfter, rand.Float64())` via `sleepWithContext`:
  `RetryDelay*2^(attempt-1)` (base default 500 ms when <= 0; doubling stops once the delay is >= 30 s, so a
  doubling step can overshoot, e.g. 16 s → 32 s) plus 0..20% jitter; a `*llm.HTTPError` `RetryAfter`
  (from the `Retry-After` header: delta seconds or HTTP date, capped at 120 s; parsed in `llm.client.go`
  `retryAfterDuration`) wins over a smaller backoff and is used without extra jitter; the total retry delay is
  capped at 120 s; ctx cancel ends the wait and returns `ctx.Err()`); retries
  happen inside one step (do not grow `Steps`); failed attempts skip `OnUsage` (usage is recorded only after a
  successful call); one-time recovery per run (`recoveryUsed`, shared by both paths): if the call error (ctx not
  canceled) matches `isContextOverflowError` (text heuristic: `context length`, `context window`,
  `maximum context`, `too many tokens`, `prompt is too long`, `context_length_exceeded`, `exceeds the context`,
  `exceeds context`, `input length`, `token limit`, `max tokens`), emits `EventRetry` (`Attempt: 1`, redacted
  error text) and calls `RecoverOverflow(ctx)`; on success (non-nil history) it replaces the message list
  with `[system] + history` and re-calls `callLLM` in the same step (steps does not grow); a `length` /
  `max_tokens` finish (`isLengthFinishReason`) with no tool calls and `RecoverOverflow != nil` emits
  `EventRetry` (`Attempt: 1`, `Message: "length"`), replaces history on success and `continue`s to the next
  step (steps grows; the partial assistant message was already pushed); a callback error falls back to the
  original error / normal finish, a nil history with nil error keeps the current messages (overflow re-calls,
  length finishes normally); `RecoverOverflow == nil` means no recovery; a `length`/`max_tokens` finish with
  tool calls is NOT recovered via `RecoverOverflow` and its tool calls are NOT executed (the response may be
  cut mid-arguments; `anthropicToolCall` keeps invalid partial JSON as-is instead of replacing it with `{}`):
  each call gets `tool_start`/`tool_result` events and a paired `role:"tool"` failed result
  (`Error: tool call not executed: model response hit the length/max_tokens output limit ...`), then the loop
  continues; three consecutive such responses emit `EventError` (`agent.lengthToolLoop`) and return an error
  after recording the paired results; detection is string-heuristic),
  fallback models (`RunAgentOptions.Fallbacks` built by `AgentSystem.buildFallbackLLMs` from
  `roles.ResolveFallbackModels` when the role has `FallbackModels`, candidate `APIKeyEnv` cleared; candidate
  equal to primary or `NeedsKey` without key skipped; each candidate key via
  `AgentSystemOptions.ResolveFallbackKey` → `Runtime.ResolveFallbackKey(role, fb, baseAPIKey, baseProvider,
  baseBaseURL)`: same provider/endpoint as the base role inherits `runCfg.APIKey` (including role
  `api_key_env`/`ARES_<ROLE>_API_KEY`), another endpoint resolves with `resolveRoleKeyOpts(...,
  useRoleKeyEnv=false)` (global env/bucket/`KeyEnvList()`, never role env key, fail-closed), then
  `RegisterSecret`; bare systems without it keep `ResolveAPIKey`): `callWithLLM(client,
  definitions, retryCap)` returns `(resp, dur, err, emittedAny)`; after the primary retry/overflow-recovery
  path fails with `err != nil`, `!fallbackSwitched`, `len(Fallbacks) > 0`, `ctx.Err() == nil`,
  `!primaryEmitted` and `isFallbackEligibleError(err)` (transient per `isTransientLLMError`, HTTP
  401/402/403/404, or a money/quota message per `isBalanceOrQuotaError`: `insufficient_balance`/
  `insufficient_quota`/`quota`/`credit balance`/`billing`/`payment required`/`arrearage`/`欠费`/`余额不足` —
  any status; HTTP 402 is not transient so it skips retries; not overflow, not context cancel), each
  candidate is tried with at most `min(MaxRetries, 2)` retries; the first success sets
  `activeLLM/Provider/Model/Effort` for the rest of the turn, emits `EventFallback` (`Type: "fallback"`,
  `Message` = redacted label, `OK: true`) and `OnUsage` records the active provider/model/effort;
  `fallbackSwitched` prevents a second switch and `emittedAny`/`primaryEmitted` stop fallback after streamed
  deltas (no duplicated text); overflow recovery is not a fallback trigger. Fallback failure details: a
  candidate that emitted deltas and then failed (`fbEmitted`, `fbErr != nil`) ends the chain (`emittedFailure`)
  and its own error, wrapped with the normalised label (`fallback <label>: <err>`; `fallback: <err>` when the
  label is empty), becomes the returned/`EventError` error instead of the primary error; candidates that fail
  without deltas are collected in order (`candidateFailures`) and, when all fail, chained onto the primary
  error with multi-`%w` (`<primary>; fallback <label>: <err>; ...`), so `errors.Is`/`errors.As` for the primary
  (first in the chain) keep working; a successful switch leaves `err == nil` and the chain untouched; tests:
  `internal/agent/fallback_test.go`, `internal/agent/fallback_partial_test.go`
  (`TestRunAgentFallbackEmittedDeltaThenFailed`, `TestRunAgentFallbackAllCandidatesFailedDetails`,
  `TestRunAgentPrimaryEmittedDeltaThenFailedSavesPartial`, `TestIsFallbackEligibleErrorMoneyAndQuota`,
  `TestRunAgentFallbackOnInsufficientBalance402`),
  at the top of every loop iteration `ctx.Err()` is checked: after a cancelled tool batch (or queue
  injection) no further LLM request is made — `RunAgent` emits `EventError` and returns `ctx.Err()` (paired
  tool results were already pushed); tests
  `TestRunAgentCancelledBatchRecordsToolMessagesWithoutNextLLMCall`,
  `TestRunAgentToolCancelDuringExecutionRecordsRemainingToolMessagesWithoutNextLLMCall`,
  `TestRunAgentCancelDuringToolBatchNoNextLLMRequest` (`resilience_test.go`),
  partial answer when the turn ends with an LLM error after streamed deltas (ctx cancel, primary failure
  after deltas, fallback candidate failure after deltas): `RunAgent` accumulates raw streamed `delta.Text` in
  `streamedText` (reset at the start of every `callLLM`); when the trimmed text is non-empty, the
  message is saved via `push(llm.Message{Role: "assistant", Content: security.Redact(streamedText.String())})`
  BEFORE the `EventError` — strictly text only (no `ToolCalls`, no `RawContent`, no duplicate
  `EventAssistantText`; redaction runs after all deltas are concatenated so a secret split across deltas is
  still masked); an empty stream or a failure before the first delta saves nothing; if saving the partial
  message fails (`OnMessage` error), the failure is not swallowed: the turn error becomes
  `<original error>; <agent.partialSaveFailed detail (redacted)>` (wrapped with `%w` so
  `errors.Is`/`errors.As` keep working) and the same text goes to `EventError`; tests:
  `internal/agent/partial_cancel_test.go` (`TestPartialAssistantTextSavedOnCancel`,
  `TestPartialAssistantPushFailureReportedOnCancel`,
  `TestCancelBeforeFirstDeltaSavesNothing`, `TestCancelDiscardsPartialToolCalls`),
  request/turn hooks: `RunAgentOptions.PrepareRequest` (`PrepareRequestFunc(ctx, messages) ([]llm.Message, error)`)
  runs once per step, before the `callLLM` retry loop and after queue injection; transient retries within a
  step reuse the already-prepared messages and do not re-run the hook; it re-runs after an overflow recovery
  only when the recovery actually replaced the history (`replaced`; a nil-history success does not re-run
  it); a non-nil returned slice replaces `messages` (nil with nil error keeps it);
  an error emits `EventError` and returns the error; not called when ctx is canceled;
  `RunAgentOptions.FinishTurn` (`FinishTurnFunc(ctx, message, toolResults []ToolResultSummary) (action string,
  err error)`; `ToolResultSummary{CallID, Name, Result, IsError}`, empty slice when there were no tools)
  runs after the assistant message and all tool results of the turn are finalized, before continuation
  planning; action (trimmed, lowercased): `""` default scheduling, `"end"` finishes right after the turn
  (`done`, `StopFinal`, no queue polling, no next LLM call; pending queues stay), `"continue"` guarantees one
  more LLM request (a context-only request when no tool calls/queues would cause one); an error emits
  `EventError` and returns the error; skipped on chat error, canceled ctx and terminate-all batches (early
  finish unchanged); `length` recovery `continue`s before `FinishTurn`, so the hook is not called for that
  partial turn,
  `session_header.go` (`sessionHeaderID(sessionID)` = `ses_<sessionID>`, empty id → `ses_<32 hex random>`
  generated once; `withLLMSession(ctx, sessionID)` → `llm.WithSessionID(ctx, sessionHeaderID(...))`; `Run`
  wraps the context once after resolving/creating the session, so `RunAgent`, auto-compaction, the
  `RecoverOverflow` → `CompactSession` path and ephemeral runs (`--no-session`, empty id → one random
  `ses_...` stable for the run) share the same `x-opencode-session`; a delegate child `Run` wraps the
  context again with its own child session id; `CompactSession` and `SwitchBranch` summaries also call
  `withLLMSession` for a non-empty session id; tests: `internal/agent/session_header_test.go`
  `TestLLMSessionHeaderNormalSession`, `TestLLMSessionHeaderEphemeralRunStable`,
  `TestLLMSessionHeaderDelegateChild`, `TestLLMSessionHeaderCompaction`,
  `TestLLMSessionHeaderBranchSummary`),
  images flow: `RunAgentOptions.Images` (`[]llm.Image`) are attached only to the first user message of that
  run (`push(llm.Message{Role:"user", Content: security.Redact(userInput), Images: ...})`); steering and
  follow-up queued messages (and `injectQueued`) stay text-only; `RunOptions.Images` forwards the list to
  `RunAgent` (ephemeral `--no-session` runs included — images are sent to the model, not persisted); tests:
  `internal/agent/images_test.go` (`TestRunAgentImagesPropagated`,
  `TestRunAgentNoImagesKeepsMessageEmpty`, `TestRunImagesPropagatedAndPersisted`,
  `TestRunEphemeralImagesPropagated`, `TestRunNoImagesOpenAIPayloadContentString`),
  `system.go` (`AgentSystem`, delegate, subagent sessions, dynamic max steps/provider/model per role; runs
  `maybeAutoCompact` before a turn; session-level overrides: `applySessionSettings(rc, sessionID)` reads
  `Storage.ActiveSessionSettings` (latest `model_change`/`thinking_level_change` on the active branch) and
  returns a copy of the role config with non-empty `provider`/`model`/`base_url` replaced (an empty field
  keeps the role's value) and `ReasoningEffort` replaced by the entry level (an empty level from
  `thinking_level_change` clears the role's reasoning effort); no entries or a storage error leave the config
  unchanged; `effectiveRoleConfig(role, sessionID)` = role config + overrides (used for usage records in
  compaction/branch summaries); `EffectiveRoleConfig(rolesCfg, store, roleName, sessionID)` exposes the
  same without an `AgentSystem`; `buildLLM(role, roleConfig)` builds the LLM client from a role config (factory
  hook or `llm.NewClient` with provider/effort/timeout/max tokens/http client); output limit =
  `ResolveModelRuntimeSettings.MaxTokens` (catalog), overridden by `llm.CachedModelLimits(...).MaxOutput`
  when `Config.ModelContextDetect` is on (no network in `buildLLM`: cache only) and applied to
  `MaxTokensLimit` and the `OpenAIMaxTokens` clamp (default 16384 or explicit `Config.MaxTokens`);
  `llmFor(role)` cached base
  client, `llmForSession(role, sessionID)` = cached client when no override else `buildLLM` with the override
  — `Run` picks `runCfg`/client via `applySessionSettings` (before history loading and auto-compaction)
  and passes the overridden provider/model/reasoning effort into `RunAgent` (usage records and events
  reflect the session override). Synchronization across parallel `Run` calls (different sessions on one
  `AgentSystem`): `s.mu` guards `s.Ctx` (mutated by `upgradeRootDir`), the lazy prompt caches
  `repoDone`/`repoInfo`/`evolveDone`/`evolveLine` and the `s.llms` map. `upgradeRootDir` holds `s.mu` for
  its whole body (`config.IsRepoDir`/`resolveRootDir` are local FS checks and never take `s.mu`);
  `repoPromptLine`/`evolutionPromptLine` use double-checked caching: quick cache hit under `s.mu`, then
  `buildinfo.Resolve`/`evolve.Check` (git subprocesses) run OUTSIDE `s.mu`, and the result is cached under
  `s.mu` only if `s.Ctx.RootDir` did not change meanwhile (otherwise the stale line is returned for that
  call and not cached); with a canceled turn ctx both return `""` and cache nothing (tests:
  `internal/agent/prompt_ctx_test.go` `TestRunCanceledContextReturnsBeforePromptAndLLM`,
  `TestEvolutionAndRepoPromptLineCanceledContextNotCached`; `TestStatusCtxCanceled`,
  `TestSearchRelevantCtx`, `TestResolveCanceledContextDoesNotPoisonCache`); `skillsPromptLine` copies
  `SettingsDir`/`RootDir` under `s.mu`; `Run` takes one
  coherent `ctxSnap := s.toolContextSnapshot()` after `upgradeRootDir()` and uses it for the fallback
  workspace, `effectiveWorkspaces(..., ctxSnap.WorkspaceExplicit)`, prompt `RootDir`/`KnowledgeDir` and
  `runCtx`, so a concurrent upgrade never mutates the context mid-turn. `llmFor` reads/writes `s.llms`
  under `s.mu` (`buildLLM` is called under it; `llmForSession` uses `llmFor` or `buildLLM` without map
  access). `s.llmFactory`/`s.extraPrompts`/hooks are immutable in `AgentSystem`; `s.Config` and `s.Roles`
  are not mutated after construction: `Runtime.NewAgentSystem` passes its own copy `&cfgCopy` (not
  `&r.Config`), the copied `Env` map and a `Roles` pointer that `PersistSettings`/`RefreshProviderKeys`
  replace wholesale (never mutate the old object) — `agent.NewAgentSystem` also defensively copies
  `opts.Env`, so later `PersistSettings`/`self_config apply` from a parallel turn cannot change a running
  turn's config/env (changes apply from the next `NewAgentSystem`). Regression stress tests:
  `internal/agent/ctxsync_test.go` (`TestConcurrentRunUpgradeRootDirSnapshot`, parallel `Run` +
  `upgradeRootDir` + caches with a stubbed `resolveRootDir`; `TestNewAgentSystemCopiesEnvMap`; no
  `t.Parallel`). Effective context window priority: `AgentSystemOptions.ContextWindowLookup`
  (app wires `Runtime.contextWindowLookup` → `llm.DetectModelLimits` with a 2 s timeout and takes
  `ContextWindow`; the same request fills the cache with both limits) supplies the
  provider model window and overrides everything; else `AgentSystemOptions.ContextWindowFallback` (app wires
  `Runtime.contextWindowFallback`: explicit `ARES_CONTEXT_WINDOW`, else the model window from the catalog —
  `providers.ModelContextWindow` over built-in presets + `models.json` `ModelInfo.Context`, no network); else
  `Config.ContextWindow` (explicit `ARES_CONTEXT_WINDOW`, 128000 default). Lookup is skipped when
  `Config.ModelContextDetect` is false (`ARES_MODEL_CONTEXT_DETECT=0`/`false`/`off`/`no`; the fallback still
  applies), `LLMFactory` is set or the run is `Ephemeral`. In `Run` the lookup runs BEFORE `llmFor`/
  `buildLLM`, so a session-overridden client built afterwards already sees the cached output limit.
  `Runtime.ContextWindowFor(role, sessionID)` is cache-only: when `ModelContextDetect` is on,
  `llm.CachedModelContextWindow` on `EffectiveRoleConfig` wins; else `contextWindowFallback` (explicit
  `ARES_CONTEXT_WINDOW` > catalog window); else 128000 (nested OpenCode Go `limit.context` now yields
  1,000,000 instead of falling back to 128,000);
  used by the TUI context line. All `s.onEvent` calls
  (Run emit, delegate `subagent_start`/`subagent_end`, child runs) go through the shared `eventMu` mutex
  (`emitEvent`), so the caller's `OnEvent` is serialized across runs; `AgentSystemOptions.
  Permissions` (`*permissions.Manager`, from `Runtime.permissionManager()`) composes a permission hook around
  `BeforeToolCall` in `Run` (`composePermissionHook`; nil manager = old hook unchanged); `RunOptions.
  AskPermission` is copied into `runCtx.AskPermission` for the root run only (delegate child runs pass nil, so
  `ask` is denied there); `BeforeToolCall`/`AfterToolCall`/`PrepareRequest`/`FinishTurn` are passed through to `RunAgent` (`ToolExecution`
  normalized from `s.Config` via `config.NormalizeToolExecution`; `SteeringMode`/`FollowUpMode` normalized
  from `s.Config` via `config.NormalizeQueuePollMode` on every run); `Run` passes `MaxRetries: s.Config.LLMRetries`
  and a `RecoverOverflow` callback that rejects an empty session id, runs
  `s.CompactSession(ctx, session.ID, overflowRecoveryInstructions(s.Config.Lang))` (localized RU/EN recovery
  instruction from `overflowRecoveryInstructions`) and returns `s.Storage.GetMessages(session.ID)`;
  the `delegate` tool is registered with
  `ExecutionMode: "sequential"` (its batch is parallel only through `ParallelSafeCall` for read-only
  targets, see above); `AgentSystem.subSem` is a semaphore channel of capacity `maxConcurrentSubagents` (4,
  initialized in `NewAgentSystem`, lazy fallback under `s.mu`): `acquireSubagentSem(ctx)` checks `ctx.Err()`
  before `select`, takes/releases `s.mu` only around the semaphore lookup (no wait under `s.mu`; lock order
  `subSem` → `s.mu` is never nested), and `delegateTool.Execute` acquires a slot after the depth check and
  BEFORE `Storage.CreateSession`, holding it for the whole child `Run` (`defer release`); a pre-canceled
  `ctx` returns `ctx.Err()` and creates no child session. Nested delegations do not re-acquire the pool: a
  `subSemHeldKey{}` context value carries the owning `*AgentSystem` into the child `Run` (it passes
  through `withLLMSession`/`RunAgent` to tool calls), and if `ctx.Value(subSemHeldKey{}) == s` the nested
  `delegate` skips `acquireSubagentSem` entirely (no second slot, no waiting) — the whole nested branch is
  covered by the ancestor's slot, so pool-starvation deadlock is impossible at any `max_delegation_depth`
  (tests `TestNestedDelegateChainNoSemaphoreStarvation`, `TestNestedDelegateFourBranchesDepthThree`; root
  cap 4 unchanged, `TestSubagentSemaphoreLimitFour`). `RunOptions.RootDir` (non-empty) skips
  `upgradeRootDir()` and overrides `ctxSnap.RootDir` for that turn only (isolated `ares eval` runs). All
  shared `AgentSystem` fields (`s.Ctx`,
  `repoInfo`/`repoDone`, `evolveLine`/`evolveDone`, `llms`) are read/written under `s.mu`
  (`upgradeRootDir`, `repoPromptLine`, `evolutionPromptLine`, `llmFor`, `toolContextSnapshot`);
  `RunOptions.AskUser` (`func(ctx
  context.Context, question string) (string, error)`) is passed as `runCtx.AskUser` for the root run
  only — delegated subagents never inherit it (they have no `ask_user` tool); direct `RunAgent` callers
  pass `ToolContext.AskUser` via `RunAgentOptions.Ctx`; tests `internal/agent/askuser_test.go`:
  `TestAskUserCallbackPropagatesThroughRunOptions` (callback question trimmed, answer is the tool result
  in the next LLM request), `TestAskUserNilCallbackReturnsErrorToLLM` (nil callback → error tool result
  mentioning `ask_user`/`no interactive user`, agent finishes with its final text),
  `TestAskUserNotPropagatedToSubagent` (worker config gets `ask_user` added so the tool is really
  present — non-vacuous; the callback is not called, the worker tool result is the `ask_user … no
  interactive user` error, the parent finishes with its own text), `TestDirectRunAgentUsesCtxAskUser`
  (`RunAgentOptions.Ctx.AskUser`); subagents have their own
  sessions and do not inherit the parent's override; `RunOptions.Ephemeral` (used by `run --no-session`):
  the session is in-memory with an empty ID (title from `opts.Title` or `MakeSessionTitle(input, 60)`,
  redacted, role set), no session lookup/creation, history stays empty (no `GetMessages`, no
  `maybeAutoCompact`), `OnMessage`/`OnUsage` are no-ops (no message/usage files), `ToolContext.SessionID`
  and `RunOutcome.SessionID` stay empty, `RecoverOverflow` rejects the empty session ID
  (`agent.recovery.noSession`); `RunOptions.Images` is still forwarded (`opts.Images` → `RunAgent`), so
  `run --no-session --image <path>` sends the image without writing it to storage; delegate child sessions
  are still created in storage with
  `parent_session_id` empty; effective workspaces (`effectiveWorkspaces`): `RunOptions.WorkspaceDirs`
  (delegation) → explicit runtime workspace (`Ctx.WorkspaceExplicit`, from `--workspace`/`ARES_WORKSPACE`):
  `[runtime] + EffectiveWorkspaces(session)` deduped → else stored `EffectiveWorkspaces(session)` → fallback
  `Ctx.WorkspaceDir`/`RootDir`, first entry = `WorkspaceDir`/default; sets `ToolContext.WorkspaceDirs` for all
  tools, adds the "additional session workspaces" prompt line when more than one, and passes the parent's
  workspaces to delegated subagents; context files: `contextFilePromptBlocks(workspaces, lang)` reads
  `<workspace>/AGENTS.md` from every effective workspace (only regular non-symlink files via `os.Lstat`,
  empty/zero-size skipped, paths deduped case-insensitively on Windows, workspace order), trims it, truncates
  one file to 32 KiB, and enforces a 96 KiB total quota that counts each added block whole — the localized
  header, the newline and the `\n…(truncated)` marker included (`cutUTF8` never splits a rune); the budget
  is checked before reading a file (if the remaining quota cannot hold header + 1 byte the file is not read)
  and a file that cannot fit is skipped without blocking later smaller files; the block
  `# Workspace instructions: <path>` or `# Инструкции из workspace: <path>` (per `Config.Lang`) is appended
  to `ExtraPrompts` after the integration prompts; delegated subagents get the same blocks for their
  inherited workspaces),
  `queue.go` (`MessageQueue`: thread-safe active-turn steering/follow-up
  queues — `Steer`, `FollowUp`, `Clear`, `Pending`, `Drain` (all steering then follow-up, FIFO, unchanged) and
  internal `takeSteering`/`takeFollowUp` (all pending) plus `takeSteeringOne`/`takeFollowUpOne` (first pending
  only, the rest stay queued); empty/whitespace text ignored; `RunAgentOptions.Queue` passes it to the
  loop), `compaction.go` (`CompactSession`: manual/auto compaction — stdlib token
  estimate `estimateTextTokens`: pure ASCII `(len+3)/4` (≈1 token per 4 runes, byte-identical to the old formula),
  CJK/emoji ≈1 token/rune, other non-ASCII (Cyrillic etc.) ≈0.6 token/rune — integer arithmetic in tenths
  of a token, monotonic, no external tokenizer (Cyrillic used to be underestimated ~2.4× so compaction
  fired too late), keeps the last `CompactKeepTokens` tokens, summarizes older branch entries via
  the role's LLM (`llmForSession(role, sessionID)`, i.e. the session override applies; usage recorded with
  `effectiveRoleConfig`; RU/EN prompt, `instructions` supported, old context truncated; `compaction` entries as
  `[summary] …`, `branch_summary` entries as `[branch summary] …`), records usage best-effort,
  appends a compaction entry via `Storage.AddCompaction`; `maybeAutoCompact(ctx, sessionID, systemPrompt,
  history, window, extraTokens...)` triggers when estimated system prompt + history + `extraTokens`
  (tool JSON schemas via `estimateToolDefsTokens`) exceed `window - CompactReserve`
  (window ≤ 0 → `Config.ContextWindow`) and at least two non-summary messages exist,
  compaction errors are ignored; token estimate includes `Message.RawContent` (Anthropic thinking);
  `cutIdx` is aligned back to the assistant `tool_calls` message when it lands on `role:"tool"` (so
  `first_kept_id` never keeps an orphan tool result; if the walk hits its start, it aligns forward to the
  first non-tool message or errors `нечего сжимать`); mid-turn compaction is driven by `AgentSystem.Run`'s
  `PrepareRequest` (`system.go`): for stored sessions (`!Ephemeral`, non-empty `session.ID`, non-nil
  `Storage`) before each LLM request from the second one of the turn (`prepRequests > 1`) it measures the
  request messages including the system prompt plus `toolsTokens` (`measure`), fires while above the
  threshold and either first time or when the estimate grew again past `lastCompactTokens` (the `measure`
  of the `[system] + sanitizeHistory(newHist)` list returned after the previous compaction; anti-loop; at
  most 3 mid-turn compaction attempts per run including failed summaries — `midTurnAttempts` increments
  right before `maybeAutoCompact`, errors are ignored and the turn continues, so a broken summary LLM is
  not called on every step) and rebuilds that list; `midTurnCompacts` increments only when history
  actually changed (and successful compactions are still ≤3);
  `CompactionResult`),
  `branch.go` (`SwitchBranch(ctx, sessionID, targetEntryID, summarizeOld)`: validates session/entry, errors
  localized via `i18n.T` (`ARES_LANG`: `agent.notReady`, `agent.branch.*`), returns nil on the same-leaf
  no-op; the old branch comes from `GetBranchEntries`, so legacy sessions with an empty `leaf_id` take the
  last entry as `oldLeaf`; `summarizeOld=false` just `SetSessionLeaf`; otherwise finds the common ancestor
  with the target path and collects message entries after it with content (if none — just switches the
  leaf); builds a RU/EN summary prompt (per-message 4000 runes, total 60000, newest first), calls the role's
  LLM with the session override (`llmForSession`, usage provider/model/effort from `effectiveRoleConfig`),
  records usage best-effort, then `SetSessionLeaf(target)` and `AddBranchSummary(summary, oldLeaf)` with
  rollback to `oldLeaf` if the summary append fails; LLM/empty summary errors leave the session unchanged;
  returns the summary text).
- `internal/storage/` — file storage for sessions/projects/tasks (JSON/JSONL; settings use SQLite via `internal/settings`): `NewWithSessionsDir(dataDir, sessionsDir)` keeps sessions, messages and usage in `sessionsDir` while `projects.json`, `workspaces.json`, `tasks/` and `favorites.json` remain in `dataDir` and the mutex is shared per `dataDir` (`New(dataDir)` delegates with `<dataDir>/sessions`; an empty `sessionsDir` falls back to it). Cross-process locking uses the shared file-lock helpers in `internal/fsutil` (`filelock.go` + `filelock_windows.go`/`filelock_unix.go`, stdlib `syscall` only: `LockFileEx` range `[0,1)` on Windows, `flock(LOCK_EX|LOCK_NB)` on Unix; `fsutil.AcquireFileLock(path, timeout)` / `fsutil.TryFileLock(path)` with `ErrFileLockTimeout` / `ErrFileLockBusy`), with thin storage wrappers in `oslock.go` (`acquireBlockingFileLock` → `storage.lockTimeout`, `acquireTryFileLock`) and `locks.go`: lock ordering is always the in-process `s.mu` first, then the OS lock. `lockDataDirWrite()` takes `<dataDir>/locks/storage.lock` blocking (30 s timeout → `storage.lockTimeout`) right after `s.mu.Lock()` in every public mutating `Store` method (`CreateSessionWithTask`, `RenameSession`, `UpdateSession`, `DeleteSession`, `AddMessage`, tree/links/projects/workspaces/tasks mutations, `ForkSession`/`CloneSession` via `forkSessionLocked`, `AddUsage`, `ImportSessionFromJSONL`); read-only methods take no OS lock and create nothing on disk (the `locks/` dir is created lazily on capture); lock files are never deleted. `AcquireSessionTurnLock(id)` takes `<dataDir>/locks/turns/<id>.lock` non-blocking (`errFileLockBusy` → `storage.sessionBusy`); `AgentSystem.Run` calls it for non-ephemeral sessions before `startSessionActivity` and releases it last (after the activity mark is removed); `appendJSONLine` and `fsutil.WriteFileAtomic` call `Sync()` before close/rename (temp file removed on error). Default paths: `$ARES_DATA_DIR/sessions/<id>.json` (atomic tmp+rename,
  carries `leaf_id` = active branch tip, `leaf_cleared` (`Session.LeafCleared`: set by
  `SetSessionLeaf(sessionID, "")` so `currentLeafID`/`branchEntriesLocked` treat the branch as empty and the
  next message becomes a root; cleared by `AddMessage`/`AddBranchSummary`; legacy sessions with an empty
  `leaf_id` and no flag still fall back to the last entry) and `Session.Labels` map entryID→label, max 80
  runes, nil when empty; fork/clone copy labels of copied entries only), `<id>.jsonl` (`tree.go`: append O_APPEND + `Sync`, lines read with the shared `lines.go` `forEachLine(io.Reader, func(line string) error)` helper built on `bufio.Reader.ReadString('\n')` — no 32 MiB scanner cap, so entries written larger than 32 MiB stay readable in `tree.go`/`usage.go`/`import.go`; empty lines are skipped by each callback,
  broken lines skipped; each line is an envelope `{type:"message", id, parent_id, timestamp, message}`,
  `{type:"compaction", id, parent_id, timestamp, summary, first_kept_id, tokens_before}`,
  `{type:"branch_summary", id, parent_id, timestamp, summary, from_id}` (`Entry.FromID`),
  `{type:"model_change", id, parent_id, timestamp, provider, model, base_url}` (`Entry.Provider`/`Model`/`BaseURL`),
  `{type:"thinking_level_change", id, parent_id, timestamp, level}` (`Entry.Level`) or
  `{type:"session_info", id, parent_id, timestamp, name}` (`Entry.Name`; entry kinds `message`/`compaction`/
  `branch_summary`/`model_change`/`thinking_level_change`/`session_info`); the last three are branch nodes
  (chained by `id`/`parent_id`, copied by fork/clone) ignored by `projectBranch` (no LLM messages);
  `AddMessage` sets
  `parent_id = currentLeafID` and updates `leaf_id` (clearing `LeafCleared`); `llm.Message.Images` are
  stored with the message (`images` field in the JSONL line; base64 without the `data:` prefix) and survive
  read/write and JSONL import/export round-trips (`importSessionFile` parses `llm.Message` lines as-is);
  tests: `internal/storage/images_test.go` (`TestMessagesWithImagesRoundTrip`,
  `TestMessagesWithFourLargeImagesRoundTrip` — 4 × 5 MiB images survive `AddMessage`/`GetMessages`,
  `GetEntries`, the compaction projection and `ImportSessionFromJSONL`, exercising large (~28 MiB) lines,
  `TestImportExportPreservesImages`); `LeafCleared` marks an explicitly
  cleared branch; an empty `leaf_id` on an envelope session is an empty branch (the next message becomes a
  root), while legacy-only sessions fall back to the last entry until cleared; bare `llm.Message` lines are read as legacy entries
  `legacy-<n>` chained by `parent_id`; unknown `type` lines ignored; `GetEntries` = file order, `GetBranchEntries`
  = active branch (walk from `leaf_id` or last entry up through `parent_id`, cycle guard, chronological),
  `GetMessages` projects the active branch with compactions and branch summaries: a compaction drops older
  messages and prepends a `user` message `CompactionSummaryPrefix + summary`, keeping entries from
  `first_kept_id` on; a `branch_summary` appends a `user` message `BranchSummaryPrefix + summary` (earlier
  messages are kept); originals stay in the file. `GetMessages` and `GetBranchEntries` propagate a session
  metadata read error (`getSessionLocked`: corrupt `<id>.json` → «повреждённая мета сессии ...»); a
  missing metadata file (legacy session) is not an error; test `TestGetMessagesCorruptMetaReturnsError`
  (`internal/storage/messages_meta_test.go`). `AddCompaction` validates the summary and that
  `first_kept_id` is on the active branch (empty → self); `SetSessionLeaf(sessionID, entryID)` switches the
  leaf (empty clears the branch; a non-empty entry is validated; unknown entry/session errors);
  `AddBranchSummary(sessionID, summary, fromID)` validates a non-empty summary, appends a `branch_summary`
  child of the current leaf and makes it the new leaf; hot leaf appends (`AddMessage` and the marker
  appends `AddBranchSummary`/`AddModelChange`/`AddThinkingLevelChange`/`AddSessionInfo`/
  `ResetSessionModelOverrides`/`SwitchSessionRole`) go through `appendLeafEntryFastLocked`: `ParentID` and
  the occupied-ID set come from `fastLeafParentLocked` — session meta `LeafID`/`LeafCleared` plus at most
  the last `appendTailWindow` (256 KiB) bytes of `.jsonl`, scanned from the end and only as complete lines
  (when the file is larger than the window, the first partial line of the window is dropped) — with no
  full `readEntriesLocked` call. Fast-path equivalence with `currentLeafID`: `LeafCleared` → `""`;
  missing/empty file → `""` (also `""` for a dangling `LeafID`); `LeafID == ""` and the last non-empty
  tail line is a valid non-legacy envelope entry (`id` without a `legacy-` prefix) → `parentID = ""`
  (`legacyOnlyEntries` is false); any `legacy-` ID prefix or non-envelope line falls back to the exact
  full read;
  `LeafID != ""` found among tail envelope ids (that line fully validated with the same envelope structs)
  → `LeafID`; anything else — legacy line (no `type`), unknown `type`, empty `id` (line-number `entry-<n>`
  fallback), broken/malformed line, `LeafID` not found in the tail, or a last line longer than the window
  (no complete line in the window) — returns `okFast=false` and falls back to the exact
  `readEntriesLocked` + `currentLeafID`; new id is `newEntryID` over the collected tail ids plus
  `parentID`. `writeLeafEntryLocked` is the shared write (append JSONL with `Sync`, leaf = new entry,
  clears `LeafCleared`, updates `UpdatedAt`; the caller writes the session metadata); the old
  `appendLeafEntryLocked(session, entries, entry, prevSize)` remains for the full-read path.
  Leaf-entry mutations (`AddMessage`, `AddCompaction`, `AddModelChange`, `AddThinkingLevelChange`,
  `AddSessionInfo`, `AddBranchSummary`, `SwitchSessionRole`, `ResetSessionModelOverrides`) capture the
  `.jsonl` size before appending (`messagesSizeLocked`, `os.Stat` only, no full read), snapshot the
  in-memory session fields and, if the session metadata write fails (`writeSessionFile` seam →
  `fsutil.WriteFileAtomic`), truncate the log back to that size with `Sync` (`truncateSessionLog` seam →
  `truncateFileTo`) and restore the session fields (`writeSessionAfterAppendLocked`), returning the
  metadata error; a failed truncation is appended to the error (`%w; storage.session.appendRollback ...`),
  never hidden, and a failed append in `writeLeafEntryLocked`/`AddCompaction` is compensated the same way
  (partial line truncated back; session fields untouched); tests `TestAddMessageMetaFailureRollsBackAppend`,
  `TestLeafEntryMetaFailureRollsBackForOtherOps`, `TestAppendMetaAndRollbackErrorsBothReported`
  (`internal/storage/append_atomic_test.go`);
  `fullEntriesReads` (`atomic.Int64`) counts full `readEntriesLocked` scans so tests can assert hot
  appends do zero of them; `.jsonl`/`.json` formats unchanged; ID-validation/branch reads (`SetSessionLeaf`,
  `SetEntryLabel`, `AddCompaction` `first_kept_id` check, fork/clone, `GetEntries`/`GetBranchEntries`/
  `GetMessages`) still read the whole JSONL;
  `AddModelChange(sessionID, provider, model, baseURL)` trims/lowercases the provider and allows only
  `openai`/`anthropic` (`storage.session.badProvider`), requires a non-empty model (`storage.session.modelRequired`),
  trims `base_url` (may be empty); `AddThinkingLevelChange(sessionID, level)` lowercases/trims and allows
  `minimal`/`low`/`medium`/`high`/`xhigh`/`max` or empty (`storage.session.badThinkingLevel`; empty means unset);
  `AddSessionInfo(sessionID, name)` trims, requires a non-empty name (`storage.session.nameRequired`) of at
  most 200 runes (`storage.session.nameTooLong`), appends the `session_info` entry and updates the session
  `Title`; all three use `appendLeafEntryLocked` and persist the session;
  `ActiveSessionSettings(sessionID)` returns `SessionSettings{Provider, Model, BaseURL, ReasoningEffort,
  HasModel, HasThinking}` from the latest `model_change` and `thinking_level_change` on the active branch
  (missing session/entries → zero value, no error; branch-local); `SetEntryLabel(sessionID, entryID, label)` trims,
  rejects > 80 runes, empty deletes the label, validates the entry;
  `ForkSession(id, fromEntryID, title)` copies the active branch up to that entry into a new session
  (`ParentSessionID`/`TaskID` empty, title ` (fork)` suffix), `CloneSession` copies the whole active branch
  (` (clone)` suffix), source unchanged; both copy only labels of the copied entries),
  `import.go`: the shared `ImportSessionData(ImportHeader, []llm.Message)` holds the whole creation path
  below (empty-role messages skipped; `ImportHeader` is the exported header struct); `ImportSessionFromJSONL(path)`
  reads an ARES JSONL export — the first non-blank line must be
  a header with `type:"session"` (`id`, `title`, `role`, `project`, `projects`, `workspaces`,
  `workspace_names`, `created_at`; otherwise
  `storage.session.importHeader`; read errors `storage.session.importRead`), subsequent lines are parsed as
  `llm.Message`; broken lines and JSON lines with an empty/missing role (`null`, `{}`) are skipped, zero
  messages allowed, then it delegates to `ImportSessionData`; `id` is preserved when `validID` and free — the collision check
  (`idTaken`) covers the session metadata plus orphan `<id>.jsonl`/`<id>.usage.jsonl`, the snapshots directory
  `<dataDir>/snapshots/<id>` (foreign/leftover checkpoints must not be inherited) and an **actively held** turn
  lock `<dataDir>/locks/turns/<id>.lock` (`acquireTryFileLock` → busy; a leftover unlocked lock file does not
  block id reuse, and lock files are never created by the check itself) — otherwise a fresh
  `fsutil.RandomHex(16)` id; title trimmed (empty → `Новая сессия`) and cut to 200 runes; role trimmed,
  default `orchestrator`; `created_at` kept or now;
  workspaces trimmed, normalized lexically absolute (`normalizeLexicalPath`, no existence requirement),
  deduped via `sameProjectPath`; `projects` (plus the legacy `project` mirror) are normalized into one list
  (`normalizeNameList`: order kept, duplicates removed case-insensitively) and kept only for names registered
  in `projects.json` (`loadProjectsLocked`), `workspace_names` only for names registered in `workspaces.json`;
  registered names are matched case-insensitively (whitespace normalized) and the canonical registry name is
  kept (deduped); other names are dropped; messages become a chain of `message` envelope entries (fresh ids, leaf
  = last entry, `LeafCleared` false, no labels/usage copied); envelope serialization errors are localized
  (`storage.session.importEncode`), the JSONL is written atomically
  (`fsutil.WriteFileAtomic`) and the session metadata is written with `writeSessionLocked` (removing the
  JSONL if metadata write fails), `<id>.usage.jsonl`
  (usage `UsageRecord` JSONL: LLM calls — `session_id`, `role`, `provider`, `model`, `reasoning_effort`,
  `prompt_tokens`, `completion_tokens`, `reasoning_tokens`, `total_tokens`,
  `cache_creation_input_tokens`/`cache_read_input_tokens`, `cost_usd`, `duration_ms`, `timestamp`; tool calls —
  `kind:"tool"`, `tool`, `duration_ms`, `role`, `session_id`, `timestamp`; records without `kind` are LLM
  calls, older files stay compatible. `<id>.usage.jsonl` is capped at `maxUsageFileBytes` (1 MiB): `AddUsage`
  appends while the file fits and otherwise rewrites it atomically (`fsutil.WriteFileAtomic` under the
  data-dir write lock) keeping the newest whole records that fit (oldest dropped, the new record always
  kept); `readUsageLocked` reads at most the last 1 MiB (for legacy oversized files the first partial line
  of the tail is skipped) and skips unparseable/truncated lines; tests
  `TestAddUsageCapsFileSizeAndKeepsNewest`, `TestReadUsageCapsLegacyOversizedFile`
  (`internal/storage/usage_rotation_test.go`). `Storage.UsageStats(sessionID)` recurses over `parent_session_id`
  children: LLM aggregates (`UsageAggregate`: calls/tokens/reasoning/cache read+write/cost/duration) in
  `Totals`/`ByRole`/`ByModel`/`ByProvider`/`ByReasoningEffort` exclude `kind:"tool"` records, which are
  aggregated separately into `ToolCalls`/`ToolDurationMs`/`Tools` (`ToolAggregate{name,calls,duration_ms}`
  sorted by duration desc, calls desc, name); `Models`/`Providers`/`ReasoningEfforts` list LLM-only values),
  `activity.go` (cross-process session activity sidecar `<id>.activity.json` in the sessions dir:
  `{"pid": int, "kind": "running"|"waiting", "updated_at": RFC3339Nano}`, written atomically; constants
  `ActivityRunning`/`ActivityWaiting`, `SessionActivityTTL = 12s`; `Store` API: `SetSessionActivity(id, kind)`
  writes the current pid + now, `ClearSessionActivity(id)` removes the file (missing is not an error),
  `ClearOwnSessionActivity(id)` removes only a mark whose pid is the current process, `HeartbeatSessionActivity(id)`
  refreshes `updated_at` of the current process's mark preserving its `kind`, `SessionActivity(id) (kind, pid, ok)`
  returns ok only for a known kind, fresh `updated_at` (within TTL) and a live pid (`processAlive`, a package
  variable defaulting to `selfupdate.ProcessAlive` and injectable in tests; the current pid is trusted), and
  removes stale/dead/invalid marks best-effort, `ListSessionActivity() map[string]ActivityInfo` scans the
  directory, drops dead/invalid marks and orphan marks of missing sessions (no `<id>.json`);
  `DeleteSession` also removes the sidecar and the snapshots directory `<dataDir>/snapshots/<id>` (via
  `snapshots.Store.RemoveSession`; snapshot removal errors are aggregated with `errors.Join` and returned
  while `ok` stays `true`, so the rest of the cascade is still deleted; lock files
  `<dataDir>/locks/turns/<id>.lock` are never deleted; lock order is `s.mu` → `storage.lock` →
  `snapshots.Store.mu`); `DeleteSession`/`ListSessions`
  ignore sidecars as sessions. The sidecar is informational for the UI: the cross-process turn gate is
  `Store.AcquireSessionTurnLock(id)` (`<dataDir>/locks/turns/<id>.lock`, see above), taken by `Run`
  before `startSessionActivity` and released last; a second process gets `storage.ErrSessionBusy` (a
  sentinel `errors.New("storage: session busy")`; `AcquireSessionTurnLock` returns a `sessionBusyError`
  wrapper whose `Is(target)` matches `ErrSessionBusy` and whose `Error()` returns the exact localized
  `storage.sessionBusy` text as before, so both `errors.Is(err, storage.ErrSessionBusy)` and the
  localized text in `err.Error()` work) and writes
  neither the sidecar nor `leaf_id`. Producer: `AgentSystem.Run` (`internal/agent/activity.go`) for non-ephemeral
  sessions with a non-empty id sets `running` and starts a heartbeat goroutine (`activityHeartbeatInterval`,
  2 s; injectable in tests) calling `HeartbeatSessionActivity`, stopped and waited on in a defer that removes
  only its own mark; the fullscreen TUI writes `waiting` when an `ask_user` answer is pending
  (`handleQuestion`) and `running` after the answer/reset (`answerActiveQuestion`/`clearActiveQuestion`).
  Consumer: TUI `sessionActivityKind(id)` prefers local waiting > local running > live `Store.SessionActivity`
  (local `isRunningSession`/`isWaitingSession`/counts stay local-only), used by picker/switcher/suggestions;
  footer badges add cached foreign marks (`refreshExternalActivity`, polled at most once per second and in
  the idle ticker) excluding own-pid marks, locally active sessions (local `running`/`waiting`) and
  non-primary roles, so an open idle session marked by another process is counted; `submit` refuses a turn
  before clearing the editor when the active session has a live foreign-pid mark
  (`tui.sessions.busyOtherProcess`, editor text kept), and a queued turn blocked this way stays in the
  pending queue with an explicit error block;
  tests: `internal/storage/activity_test.go`, `internal/agent/activity_test.go`,
  `internal/interfaces/tui/activity_test.go`), `$ARES_DATA_DIR/projects.json` (project registry), `$ARES_DATA_DIR/workspaces.json` (named workspaces
  registry, `workspaces.go`: `Workspace{Name, Path, Archived, CreatedAt, UpdatedAt}`; name is human-readable
  (`names.go`: `^[\p{L}\p{N}][\p{L}\p{N} _.\-()+,&']*$`, `MaxDisplayNameRunes = 100` — letters of any alphabet
  including uppercase/Cyrillic, digits, space and `_ . - ( ) + , & '`; must start with a letter or digit;
  max 100 runes; `..` rejected; `normalizeDisplayName` trims edges and collapses inner whitespace runs to one
  space; duplicates/lookup/rename are case-insensitive: `GetWorkspace`/`RenameWorkspace`/`SetWorkspace*`/
  `RemoveWorkspace` use `workspaceIndexByName` with `foldName`/`strings.EqualFold`; canonical names are stored
  in links), path must be an
  existing directory; `ListWorkspaces`/`GetWorkspace`/`AddWorkspace`
  (duplicate name → `storage.workspace.exists`)/`RenameWorkspace` (updates `workspace_names` in sessions and
  `Project.Workspaces` in projects, case-insensitively via `replaceProjectName`; a case-only change is
  allowed)/`SetWorkspacePath`/`SetWorkspaceArchived`/`RemoveWorkspace` (refuses when a session or project
  references it — `storage.workspace.inUse`)), `$ARES_DATA_DIR/tasks/<id>.json` (tasks),
  `$ARES_DATA_DIR/favorites.json` (favorite dirs). `projects.go`: `Project{Name, Description, Paths,
  Workspaces, VCS, Archived, CreatedAt, UpdatedAt}` (`Workspaces` is `json:"workspaces,omitempty"`, project
  sources = explicit `Paths` and/or attached named workspaces); human-readable `Name` by the same unified
  rules (`ValidateProjectName` → `validateDisplayName`; `normalizeDisplayName` in
  `AddProject`/`RenameProject`; old slugs remain valid); `GetProject`/`RenameProject`/`SetProject*`/
  `RemoveProject` match case-insensitively via `projectIndexByName`; `AddProject`/`ListProjects`,
  `RenameProject` (updates `projects`/`project` in sessions and `projects` in tasks case-insensitively;
  case-only rename allowed), `SetProjectDescription`, `SetProjectPaths` (existing directories; may be empty
  when workspaces are attached; `storage.project.sourcesRequired` when no source remains; VCS recomputed),
  `SetProjectWorkspaces` (replaces attached workspace names validated via `validateWorkspaceLinksLocked` —
  canonical names, dedup, existing archived links allowed, new archived links rejected; same
  `storage.project.sourcesRequired` guard), `SetProjectArchived`; `RemoveProject` refuses in-use projects
  (referenced by a session or task — `storage.project.inUse`, case-insensitive); helpers
  `projectWorkspacePaths` (workspace names → registry paths, missing skipped), `projectAllPaths` (Paths then
  workspace paths, `sameProjectPath` dedup), `Store.ProjectPaths` (all project paths, dedup), and
  `projectVCSLocked` (VCS from explicit paths + workspace paths); `validateProjectLinksLocked`/
  `validateWorkspaceLinksLocked` return canonical registry names (input order, deduped case-insensitively),
  reject unknown names (`storage.task.unknownProjects` for projects, `storage.workspace.notFound` for
  workspaces) and archived entities unless already linked in any case
  (`storage.project.archived`/`storage.workspace.archived`); `normalizeNameList` dedups by `foldName`.
  `links.go`: session meta `workspaces`/`workspace_names`/`projects` (+ legacy `project` mirror; `normalizeLinks`
  merges a legacy `project` into `projects` on load and mirrors `project = projects[0]`),
  `SetSessionWorkspaces`/`AddSessionWorkspace`/`RemoveSessionWorkspace` (returns
  `(*Session, removed bool, error)`), `SetSessionProjects`/`AddSessionProject`/`RemoveSessionProject`/
  `SetSessionProject` (wrapper: one name or clear), `SetSessionWorkspaceNames`/`AddSessionWorkspaceName`/
  `RemoveSessionWorkspaceName`,
  `SetSessionTask` and `SetSessionTrackerTask` (find-or-create task by `source` case-insensitive +
  `source_ref`; detach/relink removes the session from the previous task's `session_ids`, task stays),
  `EffectiveProjects` (session `projects` + task projects, deduped, archived included when linked) and
  `EffectiveWorkspaces` (explicit session `workspaces` → session `workspace_names` registry paths → for each
  effective project `Paths` then its `Workspaces` registry paths, `sameProjectPath` dedup; missing registry
  names skipped), `SearchSessions(SessionFilter{Workspace, Project, Task})` (AND; workspace path
  match/containment, case-insensitive substrings for effective project names and task
  id/title/source/source_ref/description; sorted like
  the session list), and favorites `ListFavorites`/`AddFavorite`/`RemoveFavorite`. Cascading delete follows
  `parent_session_id` (also removes usage files). Tests: `internal/storage/projects_manage_test.go`
  (`TestProjectRenameUpdatesReferences` — session `projects`/legacy `project` and task references are
  rewritten; `TestProjectDescriptionPathsArchive` — description/paths updates (VCS recomputed) and
  archive/restore; `TestRemoveProjectInUseGuard` — remove fails with `storage.project.inUse` while used;
  `TestArchivedProjectLinkRules` — archived projects rejected for new links, existing link allowed),
  `internal/storage/workspaces_test.go` (`TestWorkspacesCRUDAndValidation` — add/list/get, name rules,
  existing-dir path, duplicates, corrupt file; `TestWorkspaceHumanReadableNames` — uppercase/Cyrillic/space
  names, normalization, case-insensitive duplicates; `TestWorkspaceRenameArchiveAndSessionLinks` — rename updates
  session `workspace_names`, archive flag, effective paths, link rules, in-use remove refusal;
  `TestEffectiveWorkspacesWithNamedSpacesAndNamedProjects` — explicit → named → project order, dedup;
  `TestLegacySessionProjectJSONAndImportMultiLinks` — legacy `project` loads as `projects: [project]`,
  import keeps known `projects`/`workspace_names` only), `internal/storage/project_workspaces_test.go`
  (`TestProjectWithWorkspacesValidationAndVCS` — workspace-only/both sources, canonical dedup, VCS from
  workspace paths, `sourcesRequired`/`notFound`/`archived`/`exists` errors, `workspaces` omitempty;
  `TestProjectWorkspacesEffectivePathsAndArchived` — `ProjectPaths`, effective order
  (session raw → session names → project paths → project workspaces), dedup, existing archived links
  resolve/new archived rejected, source guards; `TestRenameWorkspaceUpdatesProjectRefs` — rename updates
  `Project.Workspaces` case-insensitively; `TestRemoveWorkspaceInUseByProject` — in-use refusal by project and
  session; `TestProjectsJSONBackwardCompatible` — old `projects.json` without `workspaces`;
  `TestProjectWorkspacesSkipMissingRegistryEntry` — missing registry name skipped).
- `internal/tools/` — `registry.go` (`Tool` incl. `ExecutionMode` — "parallel" default or "sequential" for
  the whole batch, `ToolContext{RootDir, DataDir, KnowledgeDir, Role,
  WorkspaceDir, WorkspaceDirs, WorkspaceExplicit, SessionID, SettingsDir, SessionsDir, AskUser, AskPermission}`
  (`AskUser` — interactive question callback for `ask_user`; `AskPermission func(ctx, PermissionRequest)
  (PermissionDecision, error)` from `permission.go` with `PermissionRequest{Tool, Role, Summary}` and
  `PermissionOnce`/`PermissionSession`/`PermissionDeny` — interactive tool confirmation for the `ask` policy;
  both nil in non-interactive runs/subagents), panic/error → `Error: ...`), `builtin/`: knowledge, ask_user
  (`askuser.go` `AskUserTool`: schema `{"question": string}` required, `ExecutionMode: "sequential"`;
  trims the question, empty/missing/non-string → `ask_user: question is required` (callback not called);
  nil `AskUser` → localized `ask_user: no interactive user is available in this run; ask the question in
  your final reply instead` (RU «в этом запуске нет интерактивного пользователя; задайте вопрос в
  финальном ответе»); calls `tctx.AskUser(ctx, question)`, wraps callback errors as `ask_user: <err>`,
  returns the trimmed answer; registered in the `app` builtin list; tests
  `internal/tools/builtin/askuser_test.go`: `TestAskUserToolSchemaAndMode` (sequential, single string
  `question` property, required, non-empty description), `TestAskUserToolNoInteractiveUser` (nil callback
  error EN + RU), `TestAskUserToolEmptyQuestion` (missing/empty/whitespace/number → error, callback not
  called), `TestAskUserToolCallbackAnswer` (trimmed question passed in, trimmed answer returned),
  `TestAskUserToolCallbackErrorAndCancellation` (wrapped callback error and canceled ctx)),
  self (`self_*` — mutating tools with `ExecutionMode: "sequential"`: `self_write`, `self_checks`,
  `self_commit`, `self_reset`, `self_branch`, `self_push`, `self_merge` (evolution.go), `self_trial`
  (trial.go); read-only `self_list`/`self_read`/`self_log`/`self_diff` are parallel; also `go_sdk` and
  `evolution_setup` in gosdk.go/evolution_setup.go — install side effects; `self_config` lives in
  `app/selfconfig.go` as a runtime-bound tool; `knowledge_write` and `knowledge_sync` are sequential, other
  `knowledge_*` are parallel; `delegate` is registered sequential in `agent/system.go`), edit (`edit.go` `EditTool`:
  parallel with the shared per-path mutex `withPathWriteLock` (`write_lock.go`, `pathLocks` map keyed by
  the canonical path — `RealpathOfNearestExisting`: symlinks/junctions, 8.3 short names, Win32 component
  normalization, lowercased on Windows — with a refcount; the entry is deleted when refs drop to 0, so the
  map does not grow) held around
  Lstat/read/check/write; root order default workspace → other workspace roots → ARES root; existing file
  only, >16 MiB/binary rejected, `old_string` CRLF/LF-normalized for matching, bytes outside the replaced
  fragment kept verbatim (mixed EOLs preserved), new lines take the fragment's/nearest-line EOL style,
  permissions preserved, `old_string`
  unique unless `replace_all`, `isReadOnlyRole` denied; tests `edit_test.go`), search (`search.go`
  `SearchTools`: `grep` Go `regexp` line scan, `glob` filter, skips `.git`/`node_modules`/NUL binaries/
  >8 MiB files, `path:line: text` with 300-rune line cap, default `max_results` 100 clamp 1..500, zero
  matches not an error; `glob` with `**` segment matcher (memoized recursion, `**` matches 0+ segments),
  `*.go` without `/` matches base name at any depth, default 200 clamp 1..1000; `errSearchLimit` stops the
  walk and appends a truncation note; tests `search_test.go`), shell
  (`shell_exec`: `maxShellOutput = 30000`, timeout error includes `timeout_ms=<N>`, cancel marked, Windows
  `$ProgressPreference='SilentlyContinue'`; `shellCommandArgs` unit-tested), workspace (`workspace_*`; reads
  streamed via `bufio` — at most 1000 lines / 30 000 runes of body per call with a `start_line`
  continuation hint and NUL-binary rejection; writes preserve existing file permissions, new files 0644),
  projects/tasks (`projects.go`: `projects_list`, `project_get`
  mark archived projects `(archived)` via `projects.archivedTag`; `task_current`; `task_set_projects`
  rejects archived projects for new links (`storage.project.archived`) while an existing archived link stays
  updatable; `task_set_status`; tests: `internal/tools/builtin/projects_test.go`
  `TestArchivedProjectsMarkersAndTaskLinks`), readonly roles (`readonly.go` `isReadOnlyRole(role)` = `plan`,
  `reviewer`, or `explore`): `go_sdk`/`evolution_setup` `install` denied (`go_sdk.error.readOnly`/
  `evolution_setup.error.readOnly`), `task_set_projects`/`task_set_status` denied (`role %s cannot change
  the task (read-only)`), `self_branch` create/switch denied (`evolution.go`: only `current`/`list` — for
  `orchestrator_smart` and `orchestrator` too, in addition to `isReadOnlyRole`); `self_config` `apply` denied
  for `plan`/`reviewer`/`explore` in `app/selfconfig.go` (get/validate allowed); `shell_exec`/`self_checks`
  remain prompt-governed; orchestrators are not in `isReadOnlyRole` and do have `edit` (`edit` is denied in
  code only for `plan`/`reviewer`/`explore`); tests: `go_sdk_test.go`, `evolution_setup_test.go`, `projects_test.go`,
  `evolution_test.go` (loops over `reviewer`, `plan` and `explore`; `TestSelfBranchTool` covers
  `orchestrator`/`orchestrator_smart`/`reviewer`/`plan`/`explore`); `internal/app/explore_guard_test.go`
  expands `explore` tools in `agents.json` and proves mutating actions are still denied),
  usage (`usage_stats`; `usage.go` reads via
  `storage.NewWithSessionsDir(tctx.DataDir, tctx.SessionsDir)` when `tctx.SessionsDir` is non-empty, so it
  follows `--session-dir`; JSON `UsageStats` includes cache/cost aggregates and tool time/breakdown), web (`web_fetch`),
  skills (`skill_read`: reads `SKILL.md` and lists bundled files, max ~64K runes). `WorkspaceDirs` are all
  allowed roots of the session: `workspace_*` and `shell_exec` guards accept relative paths from the default
  workspace and absolute paths inside any root (same `.git`/`.env*`/data-dir/symlink/junction protections).
  Shared path helpers in `builtin/self.go` (`RealpathOfNearestExisting` — component-wise symlink/junction
  resolution plus Win32 component normalization on Windows, `IsOutside`, `IsInsideDir`) are also used by the
  TUI `/session export` guard.
- `internal/sessionimport/` — external session import (`ParseFile`, `ParsePiFile`, `ParseOpenCodeDB`, types
  `Format`/`Session`, sentinel `ErrNotExternal`): format detection by content (SQLite
  magic or `.db`/`.sqlite` extension → OpenCode; directory with `opencode.db` → OpenCode, else recursive
  `*.jsonl` up to depth 4 → Pi; Pi header `{"type":"session"}` with numeric `version` or `cwd` → Pi; else
  `ErrNotExternal` so callers fall back to ARES JSONL). Pi v3/v2: header `version`/`id`/`timestamp`/`cwd`,
  entries form a tree via `id`/`parentId` (leaf = last entry, branch walks `parentId` up, dead branches
  skipped), v1 without ids is linear; `message` user/assistant/toolResult → `llm.Message`
  (`user`/`assistant` with `ToolCalls` from `toolCall` blocks, arguments as compact JSON string, `thinking`
  skipped; `toolResult` → role `tool` with `ToolCallID`/`Name`, `isError` → `Error: ` prefix),
  `session_info.name` → title (fallback first user text ≤80 runes, else file name), absolute `cwd` →
  workspace, header timestamp → `CreatedAt`; system/custom/model_change/compaction etc. skipped.
  OpenCode: SQLite opened strictly read-only (`file:` DSN with `mode=ro`, `_pragma=query_only(1)`,
  `_pragma=busy_timeout(3000)`; path segments percent-escaped); schema from `sqlite_master`: `session_v2` +
  `session_message` → v2 (`session_part`, `session_message` ordered by `seq`), `session` + `message` +
  `part` → v1 (best effort, optional columns via `PRAGMA table_info`); root sessions only (`parent_id`
  empty, child/subagent sessions skipped); v2 `user` (`data.text`), assistant `text`/`tool` parts → one
  assistant message + paired `tool` messages (input JSON string, state content/output, error status →
  `Error: ...`), `reasoning`/`synthetic`/`system`/`idle`/`compaction`/`model-switched`/`agent-switched`
  skipped; v1 `data.role`, text parts, tool parts with `callID`/`tool`/`state`; `title`/`directory`/
  `time_created` (ms) → header and `agent` → `RoleHint`; unsupported schema → error. Tests:
  `internal/sessionimport/sessionimport_test.go` (Pi tree/branching/v1/titles/detection errors, OpenCode
  v2/v1 root filter/parts/order/skip list/read-only unchanged file, unsupported schema, directory detection).
- `internal/skills/` — Pi-style skills: recursive `SKILL.md` discovery in `<settingsDir>/skills` (user),
  `<settingsDir>/plugins/<plugin-dir>/skills` (plugin, `SourcePlugin`; the `plugins` dir, each plugin dir and
  its `skills` must not be symlinks/junctions) and `<workspace>/.ares/skills` + `<workspace>/.agents/skills`
  (project); priority by name: user → plugin → project (later overrides earlier, case-insensitive);
  symlinks/junctions and `.git`/`node_modules` skipped; frontmatter `name`/`description`
  (fallback: dir name and first body line); skills are advertised in the system prompt and loaded on demand
  via the `skill_read` built-in tool (all roles).
- `internal/prompttpl/` — prompt templates: direct `.md` files from `<settingsDir>/prompts` (user) and
  `<workspace>/.ares/prompts` (project; project overrides user by command name); file name must be
  `[a-z0-9_-]+`; optional frontmatter `description`/`argument-hint`; body available as a TUI slash command
  (builtins win) with `$1`.., `$@`, `$ARGUMENTS`, `${N:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}`
  substitution (`ParseArgs` quoting rules copied from pi semantics).
- `internal/knowledge/` — `sync.go` (git sync of the vault with a remote repository; `SyncOptions` /
  `SyncOptionsFromEnv` for `ARES_KNOWLEDGE_SYNC_REMOTE`/`_BRANCH`/`_TOKEN`, `Syncer{Status,Pull,Push,Sync}`,
  `SyncState`/`SyncResult`, `FormatSyncState`/`FormatSyncResult`): `owner/repo` → `https://github.com/owner/repo.git`
  or a git URL/local path; the GitHub token is registered with `security.RegisterSecret`, injected as
  `https://x-access-token:<token>@…` in memory only for HTTPS github.com remotes (`-c credential.helper=` disables
  helpers, `git remote add/set-url` is never used, `.git/FETCH_HEAD` is removed afterwards), all error text is
  sanitized (token redaction + `security.MaskURLSecrets`) and shown remote is masked; every git call runs
  without a shell via `selfupdate.RunProcessEnv` (60 s timeout, `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`,
  `LC_ALL=C`). `Status` is offline/lock-free (repo check `rev-parse --is-inside-work-tree` + `SamePath` toplevel,
  branch via `symbolic-ref`, changes from `git status --porcelain` excluding `locks/`, ahead/behind from
  `refs/remotes/origin/<branch>`). `Pull`/`Push`/`Sync` take `mutexForDir` + `acquireDirWriteLock` (same order as
  `Store.Write`, so sync is atomic relative to note writes), refuse an in-progress rebase/merge or an unmerged
  index (`inProgress`: `REBASE_HEAD`/`MERGE_HEAD`, `.git/rebase-*`, `git ls-files -u` → `unmerged`, checked before
  any mutation so conflict markers are never committed/pushed), autostash
  uncommitted changes for `Pull` (`ensureLocksIgnored` first; `stash push --include-untracked`, pop after
  fetch+rebase; `stashConflict` keeps the stash and markers), `ls-remote` → `fetch --no-tags <url> +refs/heads/<b>:refs/remotes/origin/<b>` →
  `rev-list --left-right --count` → `rebase` (abort + localized `conflict` error on failure, no `reset --hard`/
  `clean`/force); recovery/diagnostic calls (`rebase --abort`, `status`, stash pop on the error path) run with
  `context.WithTimeout(context.WithoutCancel(ctx), 30s)` so cancellation never skips restore/abort (a canceled
  rebase returns the context error; a failed restore pop appends `stashKept`), `commit -m "knowledge: sync <UTC RFC3339>"` (fallback `-c user.name=ARES -c user.email=ares@localhost`),
  `push HEAD:refs/heads/<b>` without force and remote-tracking `update-ref`; `ensureRepo` does `git init` +
  `symbolic-ref HEAD refs/heads/<b>`; `ensureGitignore` writes the default `.gitignore` only when absent;
  `pushLocked` on a fresh vault without HEAD fetches/checks out the remote branch (`fetchAndRebase`) before
  `ensureGitignore` + `commitLocal` (remote `.gitignore` is never overwritten by the default one), on a repo
  with HEAD the order stays commit → fetch+rebase → push; `ensureLocksIgnored`
  adds `locks/` to `.git/info/exclude` best-effort (also in `pullLocked`); `gitError` keeps `context.Canceled`/`ErrTimeout` recognizable
  (`knowledge.sync.error.timeout` has no duration argument); test hooks `syncAfterStashHook`/`syncBeforeRebaseHook`
  (nil in production);
  tests `sync_test.go` (two vaults via a bare repo, offline status, conflicts, autostash, stash conflict +
  unmerged rejection, cancel-after-stash restore, cancel-before-rebase abort, fresh-vault sync onto existing
  remote,
  gitignore, error-before-mutation, secrets, no-force push, canceled ctx, commit timestamp/identity fallback).
  Notes: `<knowledgeDir>/<id>.md` with front matter (title/tags/created/updated);
  id slug `[a-z0-9_-]`, explicit id validated without re-slugifying; atomic write; case-insensitive search
  (all query words must match). All `Store` instances for one directory share a per-directory in-process
  mutex registry (`mutexForDir`), and `Write` additionally takes a cross-process OS lock
  `<knowledgeDir>/locks/knowledge.lock` (`fsutil.AcquireFileLock`, `LockFileEx`/`flock`, 30 s timeout → localized
  `knowledge.error.lockTimeout`/`knowledge.error.lock` error wrapping `fsutil.ErrFileLockTimeout`; lock ordering: in-process mutex first, then OS lock) around
  auto-id uniqueness and the `Created` read-modify-write; input validation (empty title, explicit id)
  happens before locking and creates nothing on disk. Reads (`Read`/`List`/`Search`/`SearchRelevant`) take
  only the in-process mutex and no OS lock (writes are atomic via `WriteFileAtomic`); the `locks/` subdir is
  skipped by `ids()` and the lock file is never deleted. `Write` rejects a note whose serialized file would
  exceed `maxNoteBytes` (1 MiB, aligned with `maxRelevantSingleFileBytes`) with the localized
  `knowledge.error.noteTooLarge` error (an oversized `content` is rejected before locking — nothing is
  created on disk; no silent truncation); `Search` (`knowledge_search`) applies the same caps as
  `SearchRelevant`: skips files > `maxNoteBytes`, symlinks and non-regular files before reading (`os.Lstat`),
  and stops after `maxRelevantScanNotes` (300) notes or `maxRelevantScanBytes` (4 MiB); tests
  `TestWriteRejectsOversizedNote`, `TestSearchSkipsOversizedAndSymlinkFiles`, `TestSearchCaps`
  (`store_test.go`). The shared file-lock helpers
  (`fsutil.AcquireFileLock`/`TryFileLock`) are also used by `internal/storage` (`storage.lock`, turn locks).
- `internal/mcp/` — MCP (Model Context Protocol) client for **stdio** and **streamable HTTP** transports:
  `config.go` (`ServerConfig{Type, Command, Args, Env, Cwd, URL, Headers, Timeout}`, `Config{Servers}`,
  `LoadConfig(settingsDir)`: empty settings dir/missing file/`{}`/`{"servers":{}}` → empty config; invalid
  JSON (including a 0-byte/whitespace-only file), invalid name `^[a-zA-Z0-9_-]{1,32}$`, unknown `Type`
  (not `stdio`/`http`/`streamable-http`), `command`+`url` together, `type:"stdio"` with `url`, or an `url`
  that is not absolute `http`/`https` with a host (raw URL/`url.Parse` error never printed — userinfo/query
  secrets safe), empty command for stdio (same `empty command` text) → redacted error;
  `isHTTPServerConfig`: explicit `http`/`streamable-http` or empty `Type` with non-empty `URL`; `Type` is
  kept as given, unknown fields ignored; timeout `0` → 60, clamped `1..600` for both transports),
  `mcp.go` (`mcpConn` interface `CallTool`/`Close`; `connectServer` dispatches `isHTTPServerConfig` →
  `connectHTTP` else `Connect` (stdio); `Manager.entries []mcpConn`; `ConnectAll` sorted sequential by name,
  config error → `(nil, nil, err)`, per-server failure (stdio or HTTP) → redacted warning
  `mcp <name>: <err>` and others continue; `Tools()`: name `mcp_<server>_<tool>` with invalid chars → `_`,
  >64 → cut to 57 + `_<sha1[:6]>` hash of `<server>/<tool>`; collisions: the first colliding name gets
  `_<sha1[:6]>`, a second `_<sha1[:6]>_2`, then `_3`, …; description fallback `MCP tool <server>/<name>`,
  invalid/missing schema → `{"type":"object","properties":{}}`, blank tool names skipped, default parallel
  execution; shared `convertTool(client mcpConn, ...)`: `Execute` → `tools/call`, `isError` → error (empty →
  `tool returned an error`), empty text → `(no output)`, `security.Redact` then `fsutil.Truncate(..., 16000)`;
  `Close` idempotent via `sync.Once`, closing all clients in parallel with `sync.WaitGroup`),
  shared helpers in `client.go` for both transports: `listAllTools(ctx, request, errf)` (`tools/list` over
  all `nextCursor` pages + repeated-cursor guard), `parseCallToolResult(raw, errf)` (content mapping
  text→text, image→`[image <mime>]`, resource→`[resource <uri> <mime>]`, other→`[<type>]`, joined with `\n`;
  `isError` returned), `contentItem`/`formatContent`/`rpcMessage`/`idPresent`; `client.go` (`Connect` (stdio):
  spawns the process, resolves relative `Cwd` from the settings dir, adds `Env` to `os.Environ()` sorted,
  captures stderr bounded to 4 KB, `cmd.WaitDelay = 2s`; newline-delimited JSON-RPC 2.0, IDs from 1, write
  mutex, pending map, reader goroutine; `initialize` with `protocolVersion "2025-03-26"` and `clientInfo
  {name:"ares", version}` (empty version → `"dev"`), `notifications/initialized`, `tools/list` via
  `listAllTools`, 20 s init/tools timeout; server→client requests answered `-32601`, notifications ignored;
  EOF/exit fails pending with `mcp <server>: connection closed[: <stderr excerpt>]` (full stderr buffer
  `Redact`ed first, then `fsutil.CutRunes(s, 500)` — the first 500 runes, rune-safe); `Client.CallTool`:
  per-call timeout from `ServerConfig.Timeout`, `parseCallToolResult`, JSON-RPC error → `mcp <server>:
  <message>`; `Close`: fail pending, close stdin, graceful wait 1 s, kill, idempotent, calls after Close error),
  `http.go` (`httpClient` implements `mcpConn`; fields `name`/`version`/`timeout`/`endpoint`/`safeEndpoint`
  (`security.MaskURLSecrets`)/`headers` copy/`transport` (clone of `http.DefaultTransport` →
  `ProxyFromEnvironment` bypasses loopback, standard TLS/HTTP2, no `InsecureSkipVerify`)/`httpClient`/
  `lifeCtx` from `context.Background()` + `lifeCancel` (lives until `Close`, like a stdio process, not tied
  to the `ConnectAll` ctx) + `mu`-guarded `sessionID`/`sessionGen`/`nextID`/`closed` + separate `initMu` for
  re-initialization (lock order: `initMu` → brief `mu`, never `mu` → `initMu`; HTTP calls never under `mu`,
  `initialize` under `initMu` bounded by `initCtx` = `ctx` with `initTimeout` 20 s); `applyHeaders`: user
  headers sorted, `${ENV}`-only expansion (`expandHeaderEnv`, braced form, env name
  `[A-Za-z_][A-Za-z0-9_]*`; any other `$` stays literal — `os.Expand` corrupted tokens containing `$`)
  per request (values read fresh from env), `RegisterSecret` of
  mentioned env values (min 4 chars), secret-named header values (`auth`/`key`/`token`/`secret`/`password`/
  `cookie`) and tokens after `Bearer `/`Basic `; protocol headers `Content-Type: application/json`,
  `Accept: application/json, text/event-stream`, `User-Agent: ares/<version>` and `Mcp-Session-Id` set
  AFTER user headers (override them); `initialize` request always drops `Mcp-Session-Id`; `doOnce`: one POST
  of one JSON-RPC object (`bytes.NewReader` → `GetBody` for 307/308), `id` allocated for non-
  `notifications/*`, non-2xx → read ≤64 KiB body (404 + `allowReinitSignal` + non-`initialize` +
  non-notification + active `sessionID` → internal `errSessionExpired`, never escapes
  `CallTool`/`listTools`), else excerpt `Redact(MaskURLs(...))` first then `CutRunes(500)` → `mcp <server>:
  <method>: http <status> from <safeEndpoint>: <excerpt>`; network error: closed → `client closed`, `ctx`
  deadline → wrapped `errTimeout` (same `mcp <server>: timeout...` formatting), other → `*url.Error`
  unwrapped to inner `Err` without raw URL; on 2xx `initialize` → `setSessionAfterInit(header)` (overwrites
  `sessionID`, always increments `sessionGen`); notifications → 2xx body drained ≤64 KiB, not parsed;
  response `Content-Type` `text/event-stream` → `readSSE` (bufio, `io.LimitReader` 32 MiB cap, `:` comments /
  `event:`/`id:`/`retry:` ignored, `data:` lines with one leading space stripped and joined by `\n`,
  dispatch on blank line or EOF; `handleSSEData`: non-JSON skipped, `method != ""` (server
  notifications/requests) skipped, `rpcIDMatches` (number or numeric string id) mismatches skipped, matching
  id returns result or JSON-RPC error `mcp <server>: <message>` immediately without waiting for stream
  close; ctx deadline → `errTimeout`), else JSON body ≤32 MiB parsed into `rpcMessage` (method/id mismatch →
  `unexpected response id`, JSON-RPC error → `mcp <server>: <message>`); `rpc`: `genBefore :=
  getSessionGen()`, `doOnce(allowReinitSignal=true)`; `errSessionExpired` → lock `initMu` (re-check closed /
  `ctx.Err`), if `getSessionGen() == genBefore` run `initialize`+`notifications/initialized` once (timeout →
  `timeout re-initializing session for <method>`) else skip, then exactly one retry
  `doOnce(allowReinitSignal=false)` (persistent 404 → ≤2 `tools/call` requests, no loop; 8 concurrent calls
  → exactly one re-init); 404 with empty `sessionID` (session-less server/wrong path) never triggers
  re-init; `CheckRedirect`: same scheme + `host` (incl. port) as `via[0].URL`, at most 10, other
  origin/scheme change rejected before the new request is sent, redirect error contains no raw `Location`;
  `CallTool`: per-call `context.WithTimeout(ctx, timeout)` + `context.AfterFunc(lifeCtx, cancel)` (so
  `Close` aborts in-flight request/SSE reads), timeout when `errors.Is(err, errTimeout)` or `callCtx`
  deadline → `mcp <server>: timeout calling <tool>`, result via `parseCallToolResult`; `Close`: `closed`
  under `mu`, `lifeCancel()`, `CloseIdleConnections()`, idempotent, calls after Close → `client closed`;
  `connectHTTP`: validates url again (defensive), copies headers, clones `http.DefaultTransport`,
  `initialize` + `listTools` in `initTimeout`, closes client on error). Roles validation
  (`internal/roles/roles.go`) tolerates unknown `mcp_`-prefixed tool names in `agents.json`/`roles.json`
  (an unavailable server's tool is simply absent from `ToolsForRole`); other unknown names still error.
  Tests: `internal/mcp/mcp_test.go` (helper-process stdio server, `TestLoadConfig`,
  `TestLoadConfigErrorRedactsSecret`, `TestConnectAndToolList`, `TestConnectErrors`, `TestConnectStderrError`,
  `TestCallTool`, `TestCallToolServerRequest`, `TestCallToolConcurrent`, `TestCallToolTimeoutAndClose`,
  `TestManagerConnectAll`, `TestManagerExecuteRedactAndTruncate`), `internal/mcp/http_test.go`
  (`TestLoadConfigHTTPValidation`, `TestLoadConfigHTTPURLErrorDoesNotLeakSecret`,
  `TestStreamableHTTPConnectAndTools` JSON/SSE, `TestStreamableHTTPSessionExpiryAndConcurrentReinit` (single
  re-init, 8-goroutine storm, persistent 404), `TestStreamableHTTPTimeoutCloseAndActiveAbort`,
  `TestStreamableHTTPSecretsAndRedirects` (`${ENV}` header secret, URL userinfo/query masking, cross-origin
  redirect blocked with 0 hits, same-origin 307 replay), `TestStreamableHTTPMixedAndPartialFailure` (mixed
  stdio+HTTP+down server)), roles tolerance in `internal/roles/roles_test.go`
  (`TestWildcardAndToolsValidation`), wired in `internal/app/mcp_test.go` (`TestRuntimeMCPWiring` all four
  roles, `TestRuntimeMCPConfigErrorWarning`, `TestRuntimeMCPExplicitRoleToolWithConfigError`,
  `TestRuntimeMCPServerFailureWarning`), `internal/app/mcp_http_test.go` (`TestRuntimeMCPHTTPWiringAndClose`,
  `TestRuntimeMCPHTTPErrorsAndWarnings`) and `internal/cli/modes_test.go`
  (`TestBuildRuntimePrintsMCPWarningsToStderr`, separate stdout/stderr buffers).
- `internal/plugins/` — plugin system core: separate executables talking JSON-RPC 2.0 over stdio (one JSON
  message per line, UTF-8, no `Content-Length`; stdlib only, no cgo/DLL). `config.go`: `DirName = "plugins"`,
  `Dir(settingsDir)`, `Manifest{Name, Description, Version, Command, Args, Env, TimeoutMS, Enabled}`,
  `DefaultTimeoutMS = 60000`/`MinTimeoutMS = 1000`/`MaxTimeoutMS = 600000`, `MaxToolsPerPlugin = 100`,
  `MaxPromptRunes = 4000`; `discover(settingsDir)` scans `<settingsDir>/plugins` in sorted name order: skips
  non-dirs and symlink/junction dirs silently, validates id `^[a-z0-9][a-z0-9_-]{0,63}$` (invalid id warns
  only if `plugin.json` exists), missing/invalid `plugin.json` warnings, `enabled:false` skipped silently,
  `command` required and relative to the plugin dir (absolute/`..` rejected, `os.Stat` failure → `command not
  found`), secret-named `env` values (`API_KEY`/`TOKEN`/`SECRET`/`PASSWORD`, ≥4 chars) registered with
  `security.RegisterSecret`, `timeout_ms` clamped. `client.go`: `startClient` spawns the process with
  `os.Pipe` stdio, `cmd.Dir = pluginDir`, sorted manifest `env` appended to `os.Environ()`, bounded 4 KiB
  `stderrBuf` (redacted, then cut to 500 runes), `cmd.WaitDelay = 2s`; `readLoop` uses `bufio.Scanner` up to
  4 MiB/line, answers plugin→ARES requests with `-32601`, ignores notifications, resolves pending channels by
  integer id; EOF waits for process exit (2 s) and fails pending with `connection closed[: stderr excerpt]`;
  `beginRequest`/`waitRequest`/`request` (timeout error wraps `context.DeadlineExceeded`, cancel wraps
  `ctx.Err()` so `errors.Is(err, context.Canceled)` holds), `failAll` keeps the first read error, `CallTool`
  (`tools/call`, result `{content string, isError bool}`, non-string/absent content → `invalid result`),
  `close` (idempotent: fail pending, send `shutdown` notification, close stdin, 1 s grace, kill, 5 s wait);
  `optionalTimeout = 1s` (package var), `initTimeout = 10s`. `plugins.go`: `ConnectAll(ctx, settingsDir,
  version) (*Manager, []string)` (always non-nil Manager; discovery warnings + per-plugin errors as redacted
  `plugin <id>: ...` warnings, others continue); handshake sends `initialize`, `tools/list`, `prompt` in
  order via `beginRequest` (order preserved by the write mutex), awaits `tools/list`, then awaits
  `initialize`/`prompt` with the shared `optionalTimeout` budget (errors/timeouts → ignored, fallback
  manifest metadata / no prompt), removes unfinished pending entries; metadata `initialize` → manifest → id;
  `prompt` text redacted and cut to 4000 runes; `tools/list` accepts an array or `{"tools":[…]}`; tool names
  `plugin_<id>_<tool>` (sanitize `[A-Za-z0-9_-]`, ≤64 with `_<sha1[:6]>` suffix on truncation/collision,
  collision counter `_2`, `_3`…); descriptions fallback `Plugin <id> tool <name>`; invalid/missing schema →
  `{"type":"object","properties":{}}`; tool `Execute` → `CallTool`, output `security.Redact` then
  `fsutil.CutRunes(…, 30000)`, `isError` → error (`plugin tool returned an error` when empty), empty →
  `(no output)`, `ExecutionMode` empty (parallel); `Manager.Tools/Prompts/Warnings/Info/Close` (Close
  idempotent via `sync.Once`, parallel `WaitGroup`). Integration: `app.Options.DisablePlugins`,
  `Runtime.Plugins`, warnings via `plugin.warn.plugin` (`Plugin: %s`), prompts appended to `extraPrompts`;
  `roles.ToolsForRole` never gives `plugin_*` to `explore`, strict allowlist supports `plugin_*` and
  `plugin_<prefix>*` (`matchesStrictExternalTool`), validation tolerates unknown `plugin_*` names;
  `skills.Discover` scans plugin skills (`SourcePlugin`); `cli/eval.go` passes `DisablePlugins: true` and
  `evalFilteredTools` strips `plugin_*`; CLI `ares plugins [list] [--json]` (`internal/cli/plugins.go`).
  `plugin_*` tools are not in the parallel-safe delegate allowlist. Tests: `internal/plugins/plugins_test.go`
  (helper-process plugin `TestPluginHelperProcess`: discovery/validation/timeouts/secret registration,
  connect+tools/list+tools/call, redaction and 30 000-rune cutoff, prompt redaction/4000 cap,
  optional-method timing, warnings, wrapped tools/list, concurrent calls, timeout, crash, canceled ctx,
  idempotent Close + shutdown marker, tool-name collisions), `internal/app/plugins_test.go`
  (runtime wiring, explore exclusion, warning prefix in en/ru, `DisablePlugins`), `internal/roles/plugins_test.go`
  (strict/exact/prefix allowlists, explore exclusion, validation tolerance), `internal/skills/skills_test.go`
  (plugin skill source/priority/symlink skip), `internal/cli/plugins_test.go` (empty/list/--json/broken/
  unknown arg/secret masking), `internal/cli/eval_plugin_isolation_test.go` (control startup vs eval
  isolation), `internal/cli/eval_isolation_test.go` (`plugin_evil_write` stripped).
- `internal/selfupdate/` — git wrappers (60 s timeout), branch ops, push, process runner with timeout and
  process-tree kill. `ProcessImagePath(pid)` (`image_windows.go`: `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)`
  + `QueryFullProcessImageNameW`; `image_other.go`: `os.Readlink("/proc/<pid>/exe")`, `" (deleted)"` suffix
  stripped, error on systems without `/proc`) returns the executable path of a process by PID (error for
  `pid <= 0`/missing process); used by `trial.stopTrialProcess` to avoid killing a foreign recycled PID.
  Tests: `image_test.go` (`TestProcessImagePathSelf`, `TestProcessImagePathInvalidPID`,
  `TestProcessImagePathNonexistentPID`). `Manager.Reset` refuses `main`/`master` (same guard as `Manager.Commit`, detached
  HEAD allowed). Process runner (`process.go`, `buffer.go`, `pgid_unix.go`/`pgid_windows.go`):
  `RunProcessEnv` captures stdout/stderr in `boundedStreamBuffer` (thread-safe `io.Writer`, always returns
  `(len(p), nil)`: first 512 KiB + ring buffer of last 3.5 MiB = 4 MiB per stream, truncation note with
  total bytes); Unix sets `Setpgid: true`, `kill_other.go` kills the `-pid` group plus `p.Kill()` with a
  `ProcessAlive` fallback (safe for `KillPID` processes without their own group); Windows keeps
  `taskkill /T /F`; tests `buffer_test.go` (`TestBoundedStreamBufferDirect`, `TestRunProcessBoundedOutput`
  via helper subprocess, `TestRunProcessTimeoutKillsUnixProcessGroup`). On ctx cancel or timeout the
  process tree is killed (via injectable `killProcessTreeFn`) and the returned error wraps the context
  error (`context.Canceled` for cancellation; timeouts wrap both `ErrTimeout` and
  `context.DeadlineExceeded`, `TimedOut=true`), never `*ExitError`; waiting for `cmd.Wait` after the
  kill is bounded by `killWaitTimeout` (5 s) — on expiry the error carries a detail (pid/duration)
  instead of hanging (the `cmd.Wait` goroutine finishes in the background); normal exit codes still
  come as `*ExitError`; tests in `process_test.go` (`TestRunProcessTimeoutWrapsErrTimeoutAndDeadline`,
  `TestRunProcessCancelReturnsCtxErrorWhenKillFails`, `TestRunProcessCancelKillErrorDetailKeepsContextErr`,
  `TestRunProcessEnvCanceledDuringRunKillsProcess`).
- `internal/buildinfo/` — build provenance (Repository/Upstream/Version/Commit via ldflags `-X`;
  fallback: `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO` → buildinfo → git remotes; version → `git describe --tags --always` (release tags `v0.0.0.N`) → `dev`;
  commit → `git rev-parse --short HEAD`). `PromptLine(lang)` masks URL userinfo; `Info` fields stay raw for push.
- `internal/updater/` — binary self-update from public GitHub releases: `version.go` (`ParseVersion`: optional
  leading `v`/`V`, 2–4 numeric dot components zero-padded to 4; `IsNewer` numeric compare, false for
  empty/`dev`/unparseable; `AssetName(tag, goos, goarch)` = `ares-<tag>-<goos>-<goarch>[.exe]` for windows),
  `cache.go` (`<settingsDir>/update-check.json` 0600 atomic via `fsutil.WriteFileAtomic`, fields `checked_at`,
  `repo`, `latest_tag`, `asset_name`, `asset_url`, `checksums_url`, `size`, `skipped_tag`; `loadCache` nil on
  missing/broken; fresh = same repo, non-empty `latest_tag`, age < TTL 12 h), `updater.go` (`CheckEnabled`:
  `ARES_UPDATE_CHECK` `0`/`false`/`off`/`no` case-insensitive disables; `CurrentRepoAndVersion`:
  `buildinfo.Version` + `buildinfo.Repository` else `buildinfo.Resolve`; `LatestRelease`:
  `GET <apiBase>/repos/<repo>/releases/latest` with `User-Agent: ares`, body cap 4 MiB, non-200 → error;
  API base = explicit option → `ARES_UPDATE_API_URL` → `https://api.github.com`; `validUpdateURL`: `https`
  required, `http` allowed only for loopback hosts (`localhost`, IP `IsLoopback()` — `127.0.0.0/8`, `::1`);
  invalid/insecure → error naming only scheme + host (no path/query) and no request is made; applied to the
  API base in `LatestRelease`, to the asset and `checksums.txt` URLs in `CheckNow`, and to both URLs at the
  start of `DownloadAndVerify`; `CheckNow`: no cache read, requires newer release + matching platform asset +
  `checksums.txt`; saves cache (`CheckedAt`, `Repo`, `LatestTag`) for "up to date" AND when a newer release
  lacks the platform asset/`checksums.txt` (no asset URLs cached, so a fresh cache yields no offer and no
  repeated network call per start), otherwise saves the full update; returns `*Update` or `nil, nil`;
  `CheckStartup`: fresh cache for the same repo is used without network — offers nothing when
  `!IsNewer(latest_tag, current)`, `skipped_tag == latest_tag`, or `asset_url`/`checksums_url` is empty, else
  stale/missing cache → `CheckNow`; `MarkSkipped` stores `skipped_tag`; `DownloadAndVerify`: checksums.txt
  cap 1 MiB, line `<hex>  <name>` (extra spaces/CRLF/leading `*` tolerated), asset cap 256 MiB, sha256 must
  match; `ReplaceFile`/`ReplaceExecutable`: temp `.ares-update-*` in the executable dir, chmod 0755, symlinks
  resolved — Unix atomic rename, Windows rename old exe to `<exe>.old-<pid>` then temp → target (rollback on
  error, best-effort removal); `CleanupOldBackups` → `cleanupDir(dir, base, pid)` (all platforms, best-effort):
  removes stale `.ares-update-*` temp files and `<exe>.old-*` backups except the current pid's backup;
  `Install`: DownloadAndVerify + replace (nil → ReplaceExecutable); `LatestRelease`/`fetchLimited` go through
  `updateHTTPClient` (a copy of the caller client: `Timeout` only when the client has none — 30 s for
  metadata and 5 min for downloads; `CheckRedirect` validates every redirect via `validUpdateURL`, limit
  `maxUpdateRedirects` = 10, the caller's own CheckRedirect is called after), and `*url.Error` is masked by
  `maskURLError`/`security.MaskURLSecrets` so the URL never leaks query secrets). Tests:
  `internal/updater/updater_test.go`
  (`TestParseVersion`, `TestIsNewer`, `TestAssetName`, `TestCheckEnabled`, `TestValidUpdateURL` — https and
  loopback http valid, empty/malformed/non-loopback http/ftp/file invalid, errors do not leak query,
  `TestCurrentRepoAndVersion`, `TestLatestRelease`, `TestCheckNow` incl. "matching asset missing returns nil
  and caches tag", "checksums asset missing returns nil and caches tag", "insecure API base errors without
  request", "insecure asset URL errors", `TestDownloadAndVerify`, `TestCleanupDir`, `TestReplaceFile`,
  `TestInstall`, `TestCheckStartupCache`, `TestFetchLimitedRedirectValidation`, `TestUpdateHTTPClient`,
  `TestLatestReleaseRedirectValidation`).
- `internal/security/` — secret redaction: `*_API_KEY` env values (`AI_API_KEY`, `ARES_API_KEY`,
  `OPENCODE_API_KEY`, `DEEPSEEK_API_KEY`, … any `^[A-Z][A-Z0-9_]*_API_KEY$`, length ≥ 4) and `*_TOKEN`
  env values (`^[A-Z][A-Z0-9_]*_TOKEN$`, length ≥ 12 and containing at least one ASCII letter — numeric
  values like `BUILD_TOKEN=20261227` stay unmasked), longest first with deduplication; `MaskURL`/`MaskURLs`
  (URL userinfo); `MaskURLSecrets` (userinfo + secret query/fragment parameters + `Redact`):
  `shell_exec`, `shell_process`, `self_log` and `self_diff` outputs pass `MaskURLSecrets(...)`.
  Machine-bound secret protection (`machinekey*.go`):
  `ProtectSecret(plain)`/`UnprotectSecret(enc)` with fixed entropy `ares-provider-key-v1`; Windows
  (`machinekey_windows.go`) — DPAPI machine scope (`CryptProtectData`/`CryptUnprotectData`,
  `CRYPTPROTECT_LOCAL_MACHINE`), format `dpapi:` + base64 blob; non-Windows (`machinekey_other.go`) —
  AES-256-GCM with key SHA-256(`"ares-provider-key-v1|" + machineID`), format `v1:` +
  base64(nonce||ciphertext); `machineID()` = Linux `/etc/machine-id` then `/var/lib/dbus/machine-id`, macOS
  `ioreg` `IOPlatformUUID`, hostname fallback; on non-Windows an empty machine id fails closed
  (`ProtectSecret`/`UnprotectSecret` return an explicit "cannot determine machine id" error, no plaintext
  is written). Empty secret → error; a foreign-machine or tampered secret
  fails with an explicit error that never contains the secret or ciphertext (a `dpapi:` value on non-Windows
  → explicit error). `RegisterSecret(secret)` adds runtime secrets (decrypted stored provider keys, keys
  resolved from `KeyEnv`/`api_key_env`, secret `env` values from `mcp.json` — keys containing `API_KEY`,
  `TOKEN`, `SECRET`, `PASSWORD`) to the redaction registry (values shorter than 4 chars are ignored), so
  `Redact`/`RedactAny`/`RedactAnyWith` mask them like the env key values.
  Tests: `machinekey_test.go` (`TestProtectUnprotectRoundTrip`,
  `TestProtectSecretRejectsEmpty`, `TestTamperDetection`, `TestUnprotectUnknownFormat`,
  `TestV1ForeignMachineSimulation`), `machinekey_other_test.go`
  (`TestV1CurrentMachineMatchesProtect`, `TestEmptyMachineIDFailsClosed`) and `secret_register_test.go`
  (`TestRegisterSecretMasksInRedact`).
- `internal/fsutil/` — atomic write, random hex, truncation. `WriteFileAtomic`: temp file
  `<path>.tmp-<hex>` in the target dir → write → `Sync` → close → rename (on Windows the rename is retried
  with exponential backoff 5→50 ms and an overall 1.5 s deadline on transient sharing errors
  `ERROR_ACCESS_DENIED`/`ERROR_SHARING_VIOLATION`/`ERROR_LOCK_VIOLATION` — antivirus/indexer briefly holding
  the freshly written file; other errors fail immediately; non-Windows does a single `os.Rename`); tests
  `TestIsRetryableRenameError`, `TestRenameFileAtomicRetriesTransientErrors`,
  `TestRenameFileAtomicNonRetryableAndDeadline` (`rename_windows_test.go`, Windows-only).
- `internal/winres/` — pure-Go (stdlib only) Windows VERSIONINFO resource generator: `Generate(Options)`
  returns a COFF `.syso` object with one section `.rsrc` (Machine amd64 0x8664 / arm64 0xaa64 / 386 0x014c,
  Characteristics 0x40000040 = CNT_INITIALIZED_DATA|MEM_READ → `SRODATA` in Go's linker; `TimeDateStamp` 0;
  one `.rsrc` section symbol + one `ADDR32NB` relocation on the data entry's `OffsetToData` field, which
  `cmd/link` `addpersrc` patches to the section RVA — without it Windows cannot find RT_VERSION), resource
  tree type 16 (RT_VERSION) → id 1 → lang 0x0409 → data entry (CodePage 1200) → blob, `VS_VERSION_INFO`
  (`VS_FIXEDFILEINFO` 0xFEEF04BD, 4-number file/product version, VOS_NT_WINDOWS32 0x00040004, VFT_APP 1,
  flagsMask 0x3F; `StringFileInfo` table `040904b0`: FileDescription `ARES`, ProductName `ARES`,
  OriginalFilename `ares.exe`, InternalName `ares`, FileVersion `X.Y.Z.W`, ProductVersion = version string
  as is, LegalCopyright `MIT License`, CompanyName `ARES`, Comments `commit <sha>` when a commit is given;
  `VarFileInfo` Translation 0409/04b0); `ParseVersion` (`v0.0.0.N` / `v0.0.0.N-<n>-g<sha>` — suffix cut at
  the first `-`/`+` → `{0,0,0,N}`; non-numeric `dev`/hash/empty/overflow → `{0,0,0,0}`),
  `Generate`/`WriteFile`/`DefaultOutputPath(rootDir, arch)` = `cmd/ares/rsrc_windows_<arch>.syso`
  (`empty Arch` → `runtime.GOARCH`, unknown arch → `winres: unsupported GOARCH ...`), `SupportedArch`.
  `scripts/winres` CLI: flags `-arch`, `-version`, `-commit`, `-out`, `-description`, `-product`, `-company`,
  `-copyright`, `-original-filename`, `-internal-name`; `-version` defaults to `git describe --tags --always`
  (else `dev`), `-commit` to `git rev-parse --short HEAD`. `*.syso` is in `.gitignore`; the file is picked up
  by Go's `goodOSArchFile` matching (`rsrc_windows_<arch>.syso` → GOOS=windows/that GOARCH only). Tests:
  `TestParseVersion`, `TestGenerateVersionBlobStructure`, `TestGenerateDeterministic`,
  `TestGeneratedSysoParsesWithDebugPE`, `TestGenerateUnsupportedArch`, `TestVersionStringsForDevAndDescribe`,
  `TestDefaultOutputPath`, `TestWriteFile`, `TestSupportedArch` (`internal/winres/winres_test.go`).
- `integrations/` — Go package: `registry.go` (`RegisterTool`, `RegisterPrompt`, `Tools`, `Prompts`, `ListTool`)
  and `README.md`. New integration = new `.go` file in this directory with `func init()`.
- `scripts/build.ps1`, `scripts/release.ps1`, `scripts/winres` (VERSIONINFO `.syso` generator CLI),
  `.github/workflows/release.yml` (tag-triggered release:
  tests, cross-platform build matrix, GitHub Release), `roles.example.json`, `changelog.md`, `readme.md`,
  `.env.example`, `.gitignore`.
- Rebuild (self-evolution) prerequisites: ARES sources in `~/.ares/src` (`ARES_SRC_DIR`) and a suitable Go SDK
  in `~/.ares/go` (version ≥ the `go` directive in `go.mod`). Setup: `ares doctor [--json]` (exit 1 on
  critical problems: missing/unsuitable Go SDK, missing git, invalid roles config; missing sources only add a
  hint), `ares setup-src [--dir <dir>]`, `ares setup-go [--version] [--dir] [--no-path] [--force] [--yes]`,
  tool `evolution_setup({action:"status"|"install", component?})` (status for all agents; install for all
  except the read-only roles `plan` and `reviewer` — enforced in code, `evolution_setup.error.readOnly`/
  `go_sdk.error.readOnly`; `component` = `sources` | `sdk` | `all`) and
  tool `go_sdk({action:"status"|"install", version?})` (Go SDK only, same role split). Both install actions
  require explicit user consent — get it first. The runtime prompt block of all roles includes a rebuild
  readiness line (sources dir, Go SDK version/requirement, SDK install dir) plus, when not ready, the rule to
  check readiness via `evolution_setup` (status) on the first evolution request and to ask the user for
  permission to download what is missing (never download without consent).


## TUI, web, doctor, Go SDK
- TUI (`ares`, `ares tui [--line] [--theme dark|light|mono] [--resume] [--tools <list>] [--session-dir <dir>]
  [--models <list>]`):
  primary-role chat using the existing file
  storage and `app.PrepareRun` (first message of a new session creates a manual task, links it, auto-attaches
  projects by workspace). 13 built-in commands: `/help` (fullscreen info dialog with the command list and
  the `tui.help.keys` section, line mode prints `tui.help` + templates + `tui.help.keys`),
  `/sessions [--workspace <dir>] [--project <name>] [--task <query>] | <id> | new | import <path>`
  (list/search/new/import/switch), `/session [details|name|project|workspace|task|clone|fork|compact|export|copy]`
  (details and management), `/tree`, `/project [list | <name> | rm <name> | none]` (no arg → fullscreen
  toggle picker over active + linked archived projects, line mode prints `FormatProjectToggles` + usage;
  `<name>` adds a link, `rm <name>` removes one, `none`/`-` detaches all; absorbs the old
  `/projects`), `/workspace [list | add <name|dir> | rm <name|dir>] | favorite add|rm|list` (no arg →
  fullscreen named-workspaces toggle picker + "Add directory…" (folder browser)/"Detach all"/"Details"/"Close", line mode
  info; `list`/details → explicit dirs + linked named workspaces + effective + favorites; `add`/`rm` take a
  registry workspace name or a raw directory; `favorite` absorbs the old `/favorite`), `/knowledge [query]`,
  `/model [provider/model]`,
  `/thinking [minimal|low|medium|high|xhigh|max|off]`, `/agent [list | <name>]` (fullscreen: no arg or
  `Shift+Tab` opens the agent dialog — session agent switch plus "Agent settings…" per-agent model/effort
  and system prompt editor writing `agents.json`; line mode prints the agent list / switches the session
  agent),
  `/evolution` (release: new "ARES evolution" primary session; trial: opens the recorded evolution session
  or shows `tui.evolution.noSession`), `/settings` (fullscreen menu: Providers (Connect/List/Models),
  Agents, Projects/Workspaces registry managers, limits, language, permissions),
  `/quit` (`exit` alias), plus prompt-template
  slash commands (`internal/prompttpl`: `<settingsDir>/prompts/*.md`
  and `<workspace>/.ares/prompts/*.md`, builtin and moved names win, shown in the suggestion popup and
  `/help`,
  available in both fullscreen and line modes; the template body is expanded with `$1`/`$@`/`${1:-default}`
  and sent as the turn prompt). The 16 moved old commands (`/new`, `/import`, `/use`, `/resume`, `/name`,
  `/task`, `/clone`, `/fork`, `/compact`, `/export`, `/copy`, `/projects`, `/favorite`, `/login`, `/logout`,
  `/hotkeys`) are not in the registry: typing one prints the localized `tui.cmdMoved` hint
  (`/%s was moved: use %s`) with its new form in both modes (`movedCommands` in `suggest.go`); their names
  are reserved via `reservedTemplateName`, so prompt templates cannot shadow the hint. Events are shown as
  they happen (assistant deltas in the fullscreen mode,
  final assistant text in both; tool/subagent/done/error) with truncation; LLM errors are shown and the TUI
  continues; usage summary after each turn. Line mode supports all `/session` subcommands (details, name,
  project, workspace, task, clone, compact, export, copy; `/session fork` prints a fullscreen-only notice);
  `/sessions new` creates and prints a fresh active session, `/sessions import <path>` imports, `/project`
  with no argument prints the project list + usage, `/workspace` prints workspaces + favorites and
  `favorite add|rm|list` manages them. Line-mode menu
  equivalents: `/model <arg>` / `/thinking <arg>` apply and persist via the same helpers (without an
  argument they print the current model/level; the role override warning is appended via
  `withRoleWarningText`) and record the change entry in the current session's active branch via
  `appendModelChangeEntry`/`appendThinkingChangeEntry` when a session is active, `/session`, `/help` print
  text; `/settings` (like `/session fork`) prints the
  `tui.fullscreenOnly` hint (`/%s ...`).
  `--resume` (`Options.Resume`): in fullscreen mode `runFullscreen` calls `cmdSessions("")` before the first
  `draw()` (the `/sessions` picker dialog; no sessions → the same empty picker, nothing selected/started
  automatically); in line mode `runLine(..., resume)` prints the session list (`FormatSessions`) and the
  `tui.resume.lineHint` before the startup session is created (same output as `/sessions <id>` list).
  `--tools`/`--session-dir`/`--models`
  are passed through `Options.Tools`/`Options.SessionsDir`/`Options.ScopedModels` to `app.New`.
  Startup update offer (`update_prompt.go`): `envGetter(env)` (map value else `os.Getenv`),
  `checkStartupUpdate(rt, env, timeout)` (returns nil on `ARES_UPDATE_CHECK` disabled or any error; passes
  `ARES_UPDATE_API_URL` as `APIBase`; `updater.CheckStartup`), `updateAccepted` (`y`/`yes`/`д`/`да`,
  case-insensitive trimmed). Fullscreen: `runFullscreen` launches a background goroutine after the first
  `draw()` (only when `updater.CheckEnabled`, `10 s` timeout; sends `updateCheckResult{u, repo}` into the
  buffered-1 `a.updateCh` or exits on `quitCh`; never touches `fsApp` fields) — the TUI opens and accepts
  input immediately. The main `select` receives `ur := <-a.updateCh` → `onStartupUpdateChecked(ur)`: sets
  `a.pendingUpdate`/`a.updateRepo` and calls `promptUpdate()` when `dlg == nil && !running`, otherwise the
  pending update waits until the dialog closes / the turn finishes (end-of-iteration check
  `pendingUpdate != nil && dlg == nil && !running`; `--resume` picker shows first). `promptUpdate()` clears
  `pendingUpdate` first; confirm dialog `tui.update.title`/
  `tui.update.available`, default No → `MarkSkipped` + `tui.update.declined`; Yes → `startUpdate`: sets
  `running`, `status = tui.update.downloading`, 5 min timeout context stored in `a.cancel`, goroutine
  `updater.Install(ctx, u, nil, a.updateReplace)` → `done` channel
  `sessionDone{sid, turnResult{update: ...}}`, Esc/Ctrl+C → `cancelTurn()`; `finishSessionTurn` dispatches
  to `finishUpdateFor(active, cancelled, st, res)`: when `cancelled` and the error is a cancel
  (`context.Canceled` / cancel text) it adds a plain block `tui.status.turnCancelled` (no error block),
  real errors → error block `tui.update.failed`, success → plain block `tui.update.done`; only the active
  session also updates `a.status`.
  `Options.UpdateReplace` is the test hook for replacing the binary. Line mode (`runLine(...,
  updateReplace)`): `checkStartupUpdate` (5 s timeout) runs after the welcome output and BEFORE the
  `--resume` session list block; interactive stdin → `tui.update.available` + ` [y/N] ` prompt read from the
  same bufio reader
  (accept → synchronous 5 min `updater.Install`, done to out / failed to errOut; decline → `MarkSkipped` +
  `tui.update.declined`); non-terminal stdin → one-line `tui.update.notice` without reading input. i18n keys
  `update.*` and `tui.update.*` (EN/RU). Tests:
  `internal/interfaces/tui/update_prompt_test.go` (`TestFullscreenUpdateDeclineAndCache`,
  `TestFullscreenUpdateAcceptInstalls`, `TestFullscreenUpdateBadChecksum`,
  `TestFullscreenUpdateDisabledNoRequests`, `TestFullscreenUpdateDevVersionNoRequests`,
  `TestFullscreenUpdateStartAndFinishTurn`, `TestFullscreenUpdateAfterResumeDialog`,
  `TestFullscreenUpdateCancelShowsCanceled`, `TestLineUpdateNoticeDoesNotConsumeInput`,
  `TestLineUpdateDisabledNoNotice`, `TestLineUpdateNoticeBeforeResumeList`, `TestUpdateAcceptedAnswers`,
  `TestStartupUpdateCheckAsyncShowsPrompt` — blocked API server: first frame and input work before the API
  answers, then the prompt appears and decline/accept work).
  - Settings/models/providers menu (fullscreen, `menu.go`; details in the Layout bullet above): all mutations
    go through `app.Runtime.PersistSettings` — validated config/roles, env updated with rollback, SQLite DB
    written in one transaction, then `Config`/`Roles`/`Primary` reassigned (NewAgentSystem is built per turn
    from `rt`, the header reads `rt.Config`; TUI labels use the startup `lang`, so the language item says
    "restart to apply"). `/settings` list (15 items): Providers (`openProvidersList` — submenu Connect
    (key probe before saving, see `providers_connect.go` in the Layout bullet), List (connected only →
    `openProviderActions`), Models (connected only → `openProviderModelsVisibility`)), Agents
    (`openAgentSettingsListBack` → "+ Add agent…" wizard (`openAddAgentStepID` … `saveNewAgent`) or
    `openAgentActionsBack` → model/effort pickers, the system prompt menu, the read-only permissions view and
    "Delete agent" (`confirmDeleteAgent`/`deleteAgentConfirmed`; `tui.agent.deleteNotInFile` when the role
    exists only in legacy `roles.json`, agent actions reopened) →
    `saveAgentModelBack`/`saveAgentSystemPrompt`/`openAgentPermissionsView`),
    "Default model" (`openDefaultModelPicker`: connected visible providers only, visible models only,
    current model always shown, pick → `persistModelPreset` + `recordModelChange` +
    `openDefaultModelEffortPicker` (reasoning effort picker, saving `ARES_REASONING_EFFORT`; Esc keeps the
    value) + return to `/settings`; `defaultModelSettingDesc` shows `provider/model · effort`),
    Fallback (`openFallbackScreen` → agent picker primary first → `openFallbackEditor` ≤8 chain →
    `openFallbackModelPicker`/`openFallbackItemActions` → `saveAgentFallback` = `roles.SetAgentFallback` +
    reload with rollback; `fsApp.fallbackAgent` is also used by Models fallback actions),
    language, projects (`openProjectsManager`), workspaces (`openWorkspacesManager`), LLM timeout, context
    window, compaction reserve/keep tokens (positive ints), queue mode, "Context line", permissions,
    "Knowledge sync" (`openKnowledgeSyncMenu(back)` in `knowledge_sync_tui.go` — submenu Status/Pull/Push/Sync/
    Back, item desc `knowledgeSyncMenuDesc()` is an offline summary; Status opens an info dialog with
    `FormatSyncState`; Pull/Push/Sync run in the background with a single "Cancel" modal dialog, `knowledgeSyncCh`/
    `knowledgeSyncCancel` polled by `pollKnowledgeSync()` in the main loop, result in an info dialog, errors as
    an error block, late results of a canceled operation ignored); the
    old items login/model/thinking/baseurl/apikeys/logout are gone (`/model` and `/thinking` stay as
    commands; the named-keys manager in `providerkeys.go` has no `/settings` entry, only direct tests).
    URL input in
    the Connect Base URL step uses `validHTTPURL` (http/https scheme + non-empty host) and is shown
    masked;
    `a.addError` masks URLs (`security.MaskURLs`). Provider menus (`/model`, the Connect flow, settings
    model item)
    use `providerList()`/`loadProviderList` over built-in presets + `models.json` and apply the scope filter
    `providers.FilterModels(cfg.ScopedModels, p.ID, p.Models)` (the settings model item uses the same
    `openModelPicker`; a load error shows the localized `tui.providers.loadError` in the transcript and the
    menu falls back to built-in presets).
    `/model` args follow `resolveModelArg` on the loaded list (current provider model → `ARES_MODEL` only;
    `presetID/model` for a non-`custom` provider with a base URL → provider + base URL + model; empty rest →
    error; else `ARES_MODEL`; picker "custom…" uses `persistModelOnly`), a non-empty provider `Provider.APIKey`
    is stored as the active `default` key in `provider_keys` and the runtime is refreshed
    (`persistModelArg`/`persistModelPreset` → `storeDefaultProviderKey`/`RefreshProviderKeys`); the picker
    generates rows only for providers with a non-empty `baseUrl` and not
    `custom` (a `models.json` override of `custom` with `models` yields no picker rows), and
    `persistModelPreset` refuses `custom`/empty `baseUrl` (`tui.login.baseInvalid`, nothing written); provider
    default model is marked "default" and prefills custom/free-form inputs.
    The Providers menu actions (per provider) include "Check connection…" (`providers_probe_tui.go`: model
    picker — the default model first (`tui.model.default`), the rest sorted by `providers.SortModelsByID` →
    background `Runtime.ProbeProvider`, waiting dialog with Esc/cancel, result `infoDialog` with
    sanitized fields, stale results dropped by seq; probes send `x-opencode-session`) and "Import from
    OpenCode (opencode.json)…" (`providers_import_tui.go`: path input → `PreviewOpenCodeImport` preview
    without secrets → apply → back to the caller picker, i.e. the Connect picker).
    Connect (`providers_connect.go`): provider picker (`cp:<id>` incl. `custom`, connected first with `✓ `,
    `import_opencode`) → masked API key (always shown; empty keeps the current/env key or uses the
    `models.json` `apiKey`) → Base URL → model (scoped) → async probe via
    `Runtime.ProbeProviderWithKeyAt` (candidate key, entered base URL; `connectProbe` pointer + channel +
    seq, `cancelProviderProbe` clears it, late results dropped). Failure saves nothing; success persists
    the key (when present) and `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` via
    `applyProviderKeyThenPersist` + `PersistSettings`, records `model_change` and reopens
    `openProvidersList(back)`. List/Models show only providers with `ProviderKeyStatus.Connected`; empty →
    `tui.providers.noneConnected` status + back to the submenu.
    `/session name`:
    `sanitizeSessionTitle` (redact + 200 runes, empty rejected) then `AddSessionInfo` (`session_info` entry +
    session `Title`). `/model`, `/thinking` and the Connect flow record a session entry after the global
    persist
    (`recordModelChange`/`recordModelChangeValues`/`recordThinkingChange`; `/model` records resolved
    primary-role provider/model/base URL, the wizard its applied values); a recording error is shown and
    does not roll back the global setting. `/session` shows "session model"/"session thinking" lines when
    `ActiveSessionSettings` reports overrides (URL masked via `displayURL`); `/tree` previews new entry kinds
    (`model_change`: `provider/model`, `thinking_level_change`: level or "(unset)", `session_info`: name; i18n
    keys `tui.tree.role.model`/`thinking`/`session`, `tui.session.field.sessionModel`/`sessionThinking`).
    `/session export`: real-path guard as described in
    the Layout bullet, default directory = first effective workspace unless the runtime workspace is explicit.
    `/help`: info dialog with the command lines and the multiline `tui.help.keys` section (the old
    `/hotkeys`; one hotkey per line, no ` · ` separators: main-screen keys, select/confirm/input/info dialog
    keys, `Ctrl+F — search/filter in dialogs` / «Ctrl+F — поиск/фильтр в диалогах»,
    `Shift+Tab`, `Alt+S` for the session switcher, `F1 / Alt+7 — context help`; the static `tui.help`
    catalog is checked against the command registry by `TestStaticHelpListsAllCommands`). Role override
    warnings (`roleOverrideWarning`) are appended to the statuses of `/model`, `/thinking`, the Connect
    flow and timeout in `/settings`, and to line-mode `/model`/`/thinking` output.
  - Mode selection: fullscreen when stdin and stdout are a real terminal and neither `--line` nor
    `ARES_TUI=line` is set (`ARES_TUI=full|auto` accepted); otherwise the line-based mode (pipes, files, NUL,
    tests). Line mode colors only on a real TTY without `NO_COLOR`.
  - Context help (`help.go`): `isHelpKey(k)` = `KeyF1` or `Alt+7` (`k.Alt && !k.Ctrl && Rune == '7'`);
    handled in `handleKey` right after `KeyMouse` and BEFORE the `a.dlg` check, so it works on the main screen
    (idle/running), in every dialog and in the search line. `toggleContextHelp()` stores `helpPrevDlg`/
    `helpPrevDone`, builds `contextHelpContent()` (localized `tui.help.now.*` context header, then
    `tui.help.keys` for the main screen (+ `tui.help.ctx.runningCancel` while running), `tui.help.ctx.search`
    in search mode, or the dialog-specific `tui.help.ctx.select|tree|confirm|input|info|dialog`, then
    `tui.help.close`), opens `newInfoDialog(tui.help.hotkeys.title, ...)` with `helpOpen = true`; closing
    (`Esc`/`Enter` or `F1`/`Alt+7` again) calls `finishDialog` → `restoreContextHelp()` which resets
    `helpOpen` and puts back the exact previous `dlg`/`dlgDone` (same object: filter, input text, selection
    survive; `dlgRect` reset; search mode/query untouched); `Ctrl+D` quits as in any dialog. Start hint:
    `a.status = tui.help.startupHint` at startup in `runFullscreen` unless a status is already set; line
    mode prints `tui.help.startupHintLine` after the welcome.
  - Startup logo: `blockLogo` (non-persistent UI block, appended at startup in `runFullscreen`, never in
    Storage) renders `logoLines()`: 32×6 ASCII art (`asciiLogo`, accent) or compact `ARES` when
    `width < asciiLogoWidth`, plus `tui.logo.tagline` · version; line mode prints the same art/tagline in
    `printWelcome`.
  - Fullscreen mode: alt-screen + raw mode + bracketed paste, header template (`tui.fs.header`:
    `ARES %s · provider/model · workspace: %s · session: %s` / RU `АРЭС %s · …`), where the version comes
    from `displayVersion(buildinfo.Version)`: trimmed; empty → `dev`; starts with a digit → `v` + value;
    starts with `v`/`V` → as-is (no double `v`), so a release build shows `ARES v0.0.0.23` and an untagged
    build `ARES dev`; transcript viewport (PgUp/PgDn, follow-tail, prompt panel sticky to the bottom),
    slash-command suggestion popup above the editor (prefix + fuzzy subsequence, up to 8 rows with scroll;
    Tab completes the text; Enter on a no-argument `Immediate` command executes it at once, otherwise Enter
    inserts the suggestion into the editor), argument hints
    (sessions for `/sessions <id>` and notes for `/knowledge` as `ArgItem` labels/descriptions, otherwise the command
    usage line), 6-line-max multiline editor
    (1..6 rows, inner scroll, horizontal shift, inverse cursor, visible height additionally capped by the
    terminal: `SetMaxRows(clamp(h−6−ctxH−subH, 1, 6))`, `ctxH` = 1 when the context usage line is shown,
    `subH` = 1 when the subagent status line is shown; both lines are gated by height: `ctxH` = 1 only at
    `h >= 7`, and the subagent line is included only when `h >= 7+ctxH` — `subagentsStatusText` is not even
    requested otherwise, so a 6-row (or 7-row with the context line) window keeps the whole footer visible),
     an optional context usage line above the footer (`context.go`: `Context: used / window (pct%) · cache ·
     free` from the last `Storage.GetUsage` record of the active session, `ARES_STATUS_CONTEXT` /
     `/settings` "Context line", refreshed on session switch, turn events and turn end), a subagent status
     line above the footer (`subagentsStatusText`: `subagents: role: desc · …` joined with ` · `, at most 4
     entries then `tui.fs.subagentsMore` `+%d more`/`ещё +%d`, each description cleaned by `cleanSingleLine`
     and cut to 40 runes; hidden when empty; `popupLines(..., ctxH+subH)` and
     `bodyH = h−1−popup−ed−ctxH−subH−1` account for it), footer with the selected agent (`agent: <role>` /
     `агент: <роль>`), the `● N running`/`● N в работе` badge (`tui.sessions.runningBadge`, spinner frame
     when the active session is idle and a background session runs), the last action status and the short
     key hint `tui.fs.hint` (or the popup command description), spinner line while a turn
     runs (only when the transcript budget is at least 2 rows — `viewportLines` drops the spinner at
     `bodyH == 1` so the frame never exceeds the window height and the footer stays visible). Subagents are tracked by `trackSubagentEvent` on `EventSubagentStart`/`EventSubagentEnd` (key =
     child `SessionID`, else `agent|description`) into `fsApp.subagents` (active session) or
    `sessionRuntime.subagents` (background, reached through `runState.subagents`); the list is cleared on
    `cancelTurn`, `finishSessionTurn`, `startTurnWith`, `startBackgroundTurn`, `dropActiveRunForDeleted`,
    `cancelAllTurns`, saved into the runtime by `detachActiveRun` and restored by `attachSessionState`. The terminal size is cached and polled at most every 400 ms (`term.Size` is a fork+exec of
    `stty` on Unix); while any session runs (`anyRunning()`) the ticker advances the spinner and redraws,
    otherwise it redraws only on a real resize.
  - Fullscreen keys: Enter send · Shift+Enter newline (Ctrl+J newline in terminals without enhanced key
    reporting, and legacy LF arrives as Ctrl+J; Alt+Enter is ignored — on Windows it opens the fullscreen
    terminal) · Ctrl+Enter (kitty CSI u `13;5u` or xterm modifyOtherKeys `27;5;13~`) toggles the submission
    mode `queue`/`steer` (at
    any time; used while a turn runs) and persists `ARES_QUEUE_MODE` to `ares.db` via `internal/settings` ·
    Tab complete · Shift+Tab — open the agent dialog (`openAgentDialog`; CSI Z / kitty CSI u /
    modifyOtherKeys; while a turn runs shows `tui.fs.busy` and does nothing; plain Tab stays completion) ·
    Alt+S — session switcher (`openSessionSwitcher`; `k.Alt && !k.Ctrl && Rune s/S`, decoded from `ESC s`
    in `term/keys.go`; handled in `handleKey` after the dialog check — ignored inside dialogs, works
    while the active turn runs or awaits an `ask_user` answer) · F1 / Alt+7 context help (`help.go`,
    before the dialog check, works everywhere) · Esc close
    popup / cancel turn ·
    PgUp/PgDn scroll · Home/End, Left/Right/Up/Down (history when the cursor is on the first/last row and no
    popup is open), Ctrl+A/Ctrl+E start/end of text, Ctrl+U clear, Ctrl+K delete to line end, Ctrl+W delete
    word · mouse (fullscreen, `ARES_MOUSE` default on): wheel scrolls the transcript by 3 lines, left click
    is a no-op on the main screen, right press/release is ignored (no-op) on the main screen and in dialogs
    (it does not act as Esc, cancel a turn or close a dialog); in dialogs wheel moves the selection (select,
    tree) or scrolls (info), left click selects/activates a row (select, tree: repeat click on the selected
    row = Enter), activates a confirm button, places the input-dialog cursor by column · Ctrl+L full redraw ·
    Ctrl+C cancel the turn, else clear non-empty input, else confirm the exit ·
    Ctrl+D exit (also from an open dialog: the dialog is closed without applying its result).
    `@`-token popup (`suggestFiles`): typing/updating text recomputes it for the cursor position; Up/Down move
    the selection, Enter/Tab apply `@<path> ` (Enter with an open popup does not send the turn; the whole
    `@token` is replaced), Esc closes; the line mode has no popup.
    `!<command>` shell mode: Enter on the trimmed text starting with `!` runs the shell command (a `\!`
    prefix sends the literal message without the backslash); while a turn or shell command runs, `!` shows
    the busy status and keeps the input; Esc/Ctrl+C cancels the running shell command's context; a bare `!`
    shows the usage error.
    Double Esc (idle, empty editor, no popup/dialog, two presses within `doubleEscWindow = 500ms`) opens the
    session tree dialog (`cmdTree`, same as `/tree`); Esc closing a popup or canceling a running turn clears
    the timer, a non-empty editor ignores Esc, Esc inside a dialog is handled by the dialog.
    Ctrl+G opens the current editor text in the external editor (`$VISUAL` else `$EDITOR`, temp
    `ares-msg-*.md`, terminal Leave/Enter around it, `sanitizeInput` + cursor at end on return); while a
    turn/shell runs it shows `tui.fs.busy`; dialogs capture Ctrl+G before this path.
    Session lifecycle: `createActiveSession(rt, lang)` creates a session of the primary agent (`rt.Primary`) with the localized
    `tui.session.defaultTitle` and links `rt.Workspace` via `SetSessionWorkspaces`; `ensureSession()` creates
    it if `current == nil` and sets `autoTitle = true`; `runFullscreen` ensures an active session at startup
    — without `--resume` before the first draw, with `--resume` deferred: choosing a row in the `/sessions`
    picker opens the actions menu; the startup session is created only unless "Use session" was chosen
    (cancelling the picker or the actions menu lets the main loop call `ensureSession()` and create a fresh
    active session; choosing Use session sets `current` and creates no extra "New session") — and
    `startTurnWith` calls `ensureSession()` before `PrepareRun`, so `/session` (all subcommands), `/sessions
    <id>`, `/tree`, `/project` and `/workspace` work before the first message;
    `resetSession()` (`/sessions new` / the picker's `＋ New session…` row, after the fullscreen confirm)
    calls `detachActiveRun()` (the previous session keeps running in background, see `parallel.go`), clears
    `current`/`autoTitle`, calls `clearTranscript()` (blocks, cached lines, stream index, scroll),
    `ensureSession()` and prints `tui.session.newInfo`; session switches (`useSession` for `/sessions <id>`
    and the `/sessions` picker → Use session, `openSessionByID`, `/session fork`, `/session clone`,
    `/sessions import`, `/evolution`) go through `switchToSession(found, false)`: a saved background
    runtime is re-attached live, otherwise `clearTranscript` + `loadSessionTranscript(sessionID)` rebuild
    the fullscreen transcript from `Storage.GetMessages` (user/assistant/tool blocks, empty content
    skipped) (all set `autoTitle = false`; the next message goes to the new active session); `/session name` clears `autoTitle` in both `menu.go` (fullscreen, `AddSessionInfo`) and
    `tui.go` (line
    mode), as do explicit switches; in `startTurnWith`, when `autoTitle` is true and the session had no task
    yet, the auto-created session is renamed to the first task title (`RenameSession`, `autoTitle = false`
    afterwards); the empty `/session clone`/`/session fork` check counts MESSAGE entries only —
    `sessionHasMessages(store,
    id)` scans `GetBranchEntries` for an entry with `Kind == "message"`; metadata entries (`/session name`
    `session_info`, `/model` `model_change`, `/thinking` `thinking_level_change`) on an otherwise empty
    session do not count, and the localized `tui.clone.empty`/`tui.fork.empty` is shown (fullscreen; line
    mode checks `clone` with the same `sessionHasMessages` helper). Line mode (`tui.go`): `runLine` prints
    the welcome line, the update offer and the `--resume` session list, then calls `createActiveSession` and
    immediately prints `tui.session.startLine` (`session: <id> - <title>`), keeping a local
    `current`/`autoTitle`; `/sessions new` creates a fresh active session
    (`autoTitle = true`) and prints `tui.session.newInfo`; `/sessions <id>`, `/sessions import`,
    `/session clone`, `/session name` set
    `autoTitle = false`; the 16 moved commands print `tui.cmdMoved`; `/session clone` on a session without
    message entries prints the localized
    `tui.clone.empty` error; the first message of an auto-titled session renames it from the first task
    title. Tests: `internal/interfaces/tui/session_lifecycle_test.go`
    (`TestDisplayVersionAndHeader`, `TestFullscreenHeaderVersionE2E`, `TestFullscreenStartupActiveSession`,
    `TestCloneForkEmptyLocalized`, `TestFullscreenAutoTitleAndExplicitName`,
    `TestFullscreenNewCreatesActiveSession`, `TestFSResetSessionClearsTranscript`, `TestSuggestArgItems`,
    `TestFullscreenUsePopupAndTranscriptReload`, `TestTranscriptReloadOnUseCloneImport`,
    `TestFullscreenUseSuggestionAccept`, `TestLineModeSessionLifecycle`, `TestLineModeAutoTitleFirstMessage`,
    `TestLineModeEmptyCloneLocalizedRussian`, `TestAllBuiltinCommandsImplemented` — every built-in command is
    handled in both modes, no stubs). Session commands and menu minimization:
    `internal/interfaces/tui/session_management_test.go` (`TestFullscreenSessionManagement` — `/session`
    menu and subcommands, `TestLineModeSessionManagement`, `TestLineModeSessionsSwitch`,
    `TestFullscreenSessionsEmptyArgOpensPicker`, `TestSessionsMultiWordArgIsFilter`,
    `TestRemovedCommandsReservedTemplateNames` — templates named after the 16 moved commands are skipped by
    `loadTemplates` while a normal template survives, and in line mode every moved command prints the hint
    instead of the template body, `TestRemovedCommandsMovedHints` — all 16 moved names print
    `tui.cmdMoved` with their new form in fullscreen and line modes, `TestSessionsArgCandidates` —
    primary-capable sessions with `id — title` + description, suppressed for empty input/flags/`new`/`import`
    prefixes, `TestFullscreenSessionsRenameDeleteE2E` — `/sessions` → filter → Rename updates the list,
    Delete confirm defaults to No then `y` deletes while the startup session stays active); adapted tests
    (`TestFullscreenSessionsDialog`, `TestFullscreenSessionsPickerUse`, `TestFullscreenSessionsFilter`,
    `TestLineModeSessionLinks`, `session_cmds`/`resume_flag` scenarios now use `/sessions`); see also
    `menu_minimize_test.go` and `instant_commands_test.go` above and `internal/interfaces/tui/menu_test.go`
    (`TestConnectWizardDeepSeek`, `TestConnectCustomProvider`, `TestConnectCancelAndInvalidPickerValue`,
    `TestLogoutConfirm`, `TestDisconnectProviderClearsCurrentKey`, `TestHelpDialogWithKeys`, moved
    `/login`/`/logout` hints in line mode; new `providers_connect_test.go`:
    `TestSettingsMenuSimplifiedHasProvidersAndAgents`, `TestConnectProbesBeforeSavingSuccessAndModelChange`,
    `TestConnectFailedProbeKeepsOldKeySettingsAndHidesSecret`, `TestConnectCancelProbeIgnoresLateResult`,
    `TestProvidersListShowsOnlyConnectedAndActionsDisconnect`, `TestProvidersModelsOnlyConnectedAndToggle`,
    `TestAgentsSettingsFromSettingsMenuBackAndSave`, `TestAgentSettingsListLegacyAgentEntry`;
    `default_model_test.go`: `TestConnectKeepsDefaultModelWhenConfigured`, `TestConnectFreshSetupSetsModel`,
    `TestConnectKeepsDefaultModelWithCustomProvider`, `TestSettingsDefaultModelItemAndPicker`,
    `TestDefaultModelPickerCurrentModelShownEvenIfHidden`, `TestProviderModelsMakeDefaultAction`,
    `TestDefaultModelEffortPickerSavesAppliesAndResets`;
    `models_sort_test.go`: `TestModelListsSortedAlphabetically`, `TestModelListsSortedCaseInsensitiveWithPreset`;
    `fallback_test.go`: `TestFallbackScreenAddReorderRemove`, `TestFallbackLimitEightAndNineRejected`,
    `TestFallbackPickerFiltersConnectedAndVisible`, `TestFallbackModelsActionsUseSelectedAgent`,
    `TestFallbackSaveRollbackOnReloadFailure`, `TestFallbackRussianLabels`).
    Connect tests whose scenario is a fresh setup (saving `ARES_MODEL`/provider/base URL) run on
    `newMenuAppFresh` (empty `ARES_MODEL`/`ARES_BASE_URL`), while the default `newMenuApp` has a configured
    default model (`test-model`).
    Projects/workspaces managers and link commands:
    `internal/interfaces/tui/projects_workspaces_test.go` (`TestSettingsProjectsManager` — add project
    (name → "Project paths" select with the folder browser → description), edit description, directory
    editor remove/add/change, rename, archive, archived list → restore, back to settings;
    `TestSettingsWorkspacesManager` — add workspace (name → folder browser "Workspace path"), change path
    via the browser, rename, archive, restore; `TestProjectEmptyHint` —
    no active projects → hint points to `/settings`; `TestProjectToggleAndArgs` — toggle picker `[x]`/`[ ]`
    including linked archived projects, "Detach all", args `list`/`<name>`/`rm <name>`/`none`, archived
    rejected for new links, multi-project links; `TestWorkspaceToggleAndArgs` — named workspaces toggle
    picker + "Add directory…" (folder browser)/"Detach all"/"Details", `add`/`rm <name|dir>` name-or-dir
    logic, archived rejection, favorites unchanged; `TestLineModeProjectsWorkspaces` — line `/project`
    `[x]`/`[ ]` list and args, `/workspace add|rm <name|dir>`, `/workspace list` with named workspaces,
    `/session project|workspace` args; `TestExportJSONLProjectsWorkspacesHeader` — the JSONL export header
    carries `projects` + `workspace_names` (+ legacy `project`/`workspaces`);
    `TestProjectsWorkspacesRussian` — RU labels/hints; `TestSettingsProjectWorkspacesAddAndEdit` —
    add-project wizard workspace step (paths empty), "Workspaces…" editor attach/detach statuses and
    `sourcesRequired` refusal when detaching the last workspace of a path-less project;
    `TestSettingsProjectWorkspacesAddStepBackAndPaths` — "Back" from the workspace step keeps the chosen
    directories, last explicit path can be removed when a workspace is attached),
    `internal/interfaces/tui/folderpicker_test.go` (`TestFolderPickerNavigatePickCancel`,
    `TestFolderPickerStartDirFallback`, `TestFolderPickerManualInput`, `TestFolderPickerUnreadableDirectory`,
    `TestFolderPickerHomeAndRootItems`) and `folderpicker_windows_test.go` (`TestFolderPickerDrivesWindows`),
    `internal/interfaces/tui/project_directories_test.go`
    (`TestSettingsProjectDirectoriesAddRemoveChange`, `TestProjectLastDirectoryRemovalRequiresWorkspace`),
    adapted tests (`links_test.go`, `session_management_test.go`, `menu_minimize_test.go`,
    `menu_test.go`, `instant_commands_test.go`).
  - Input while a turn runs (fullscreen): input is not blocked once the agent turn starts (`runQueue` — an
    `agent.MessageQueue` — is non-nil; during `/session compact` the turn has no queue and submit shows the
    busy status). `queue` mode (default) appends the text to `pendingQueue` (user block shown immediately) and
    `finishSessionTurn` starts the next queued message as the next turn automatically (also after cancel,
    unless quitting; for a background session via `startBackgroundTurn`); an idle active session with a
    background turn running starts the new turn immediately (parallel); `steer` mode calls
    `runQueue.Steer(text)`. Built-in slash commands (`/quit`, `/session`, etc.) typed while a turn is
    running are not queued/steered as text: submit sets the busy status (`tui.fs.busy`) and leaves the
    input in the editor; `/sessions` (picker or bare id) is allowed and the running turn continues in the
    background; prompt templates and ordinary text are queued or steered. On turn end `runQueue.Drain()`
    (steering then follow-up, FIFO) returns unprocessed messages into `pendingQueue` (their user blocks are
    not duplicated — `hasUserBlock`) so nothing is lost. The mode label (`tui.queue.modeQueue` /
    `tui.queue.modeSteer`) is shown in the footer status after `toggleQueueMode` (Ctrl+Enter) and as the
    `/settings` "Queue mode" description; the footer status also shows the queued count (`tui.queue.queued`)
    and `tui.queue.sentSteer`.
  - Dialog keys: select — printable runes filter (fuzzy over label/description, case-insensitive), Backspace,
    Ctrl+U clear filter, Up/Down, PgUp/PgDn, Home/End, Enter select (empty list → nothing), Esc cancel;
    confirm — Left/Right/Tab toggle, Enter confirm the selected button, Esc cancel, y/n (the Russian-layout
    keys for y/n work too); info — PgUp/PgDn/Up/Down/Home/End scroll, Enter/Esc close; input (`inputDialog`,
    used by `/settings` fields, the Connect flow, custom model id) — printable runes, bracketed paste cleaned by
    `cleanSingleLine`, Backspace/Delete, Left/Right, Home/End, Ctrl+A/E/U/K/W, Enter accept (Value), Esc or
    Ctrl+C cancel; masked mode displays `*` per rune, horizontal scroll window around the cursor. Key hints
    are printed in the bottom border row of the dialog.
  - Theme: `ARES_THEME=dark|light|mono` (default `dark`), non-empty `NO_COLOR` forces `mono`; truecolor SGR
    (`38;2;R;G;B`) when `COLORTERM` contains `truecolor`/`24bit`, otherwise 256-color indices.
  - Every frame line ends with an SGR reset; frames are wrapped into a synchronized update (`ESC[?2026h/l`)
    and only changed rows are written (full redraw after a resize or Ctrl+L).
  - Terminal hygiene (`sanitize.go`): anything the user does not type themselves (model replies, tool
    results, events, notes, projects, list labels, the header) is sanitized before it reaches the frame —
    only SGR sequences (`ESC[…m`) survive, other escape sequences are dropped and C0/C1 controls become
    spaces; editor paste is cleaned entirely and list filters reject control runes. Overlay/render maths
    account for wide (2-column) runes: `overlayFrameLine` pads the opaque full-width dialog row (spaces +
    dialog line + spaces) to exactly `termW` columns and the dialog line itself is fitted with
    `fitCellStyled`, so wide runes never shift the frame; the popup
    scroll marker replaces a wide atom with "marker + space".
- Web (`ares web`): static SPA from `embed` (no CDN), dark responsive theme, both en/ru dictionaries;
  sessions list/new/select with sidebar search (`#session-search`, 250 ms debounce → `GET /api/sessions?q=`)
  and session-row links (joined `s.projects` with a fallback to `s.project`, task id, workspaces count),
  chat with SSE events (Enter sends, Shift+Enter
  newline, input locked while a turn runs, autoscroll, errors shown), chat header with title/id/role, Rename
  (`window.prompt` → `PATCH /api/sessions/:id`) and Delete (`window.confirm` → `DELETE /api/sessions/:id`)
  actions, metadata line (linked task title/id + status, effective projects, effective workspaces), sidebar
  settings panel (`#toggle-settings`/`#settings-panel`: current provider/model/thinking, provider/model/
  thinking selects, custom model prompt, disabled while a turn runs, `models_error` shown), read-only
  Knowledge panel and Projects panel; composer image attachments (`#attach` + hidden multiple `#image-input`
  for png/jpeg/gif/webp + `#attachments` chips with a remove button, max 4, attach disabled while a turn
  runs; user bubble `\n[image: <name>]`, stored messages `\n[image]`). API: `GET /api/health` (`{ok, lang}`), `GET/POST /api/sessions`
  (`GET` supports `?workspace=&project=&task=&role=&q=`; `q` is a case-insensitive substring over session
  title/id/legacy `project`/all `projects`/task_id and linked task title/source_ref/source, ANDed, empty
  result `[]`; `?project=` matches effective projects; session objects
  carry `workspaces`/`workspace_names`/`projects` + legacy `project`), `GET/PATCH/DELETE /api/sessions/:id` (detail includes effective
  workspaces/projects and the task; GET messages go through `messagesForAPI` — image `data` stripped,
  `media_type` kept; PATCH `{title}` → `{session}`, trim, empty → 400
  `web.error.titleRequired`, bad JSON → 400, unknown → 404, >1 MB → 413, redact + 200 runes, only
  title/`updated_at` change; DELETE cascades subagents; wrong method → 405 `Allow: GET, PATCH, DELETE`),
  `POST /api/sessions/:id/messages`
  (SSE `data: <json>\n\n`, first message creates/links the manual task; body `{text, images:[{media_type,
  data}]}` — base64 without the `data:` prefix, png/jpeg/gif/webp, ≤ 4 images, ≤ 5 MiB decoded each, 32 MiB
  body limit for this route only (> 32 MiB → 413 `web.error.tooLarge`; `ValidateImages` also requires the
  sniffed bytes to match `media_type`); 400 `web.error.imageTooMany`/`imageInvalid`/`textRequired`
  (image-only rejected); valid images go with the first user message via `RunOptions.Images` and are stored
  in the JSONL `images` field; the SPA composer errors are `imageBadType`/`imageTooMany`/`imageReadFailed`/
  `textRequired`, pending images are restored on a failed send and cleared on session switch/new),
  `GET/POST /api/settings`
  (`GET`: `{provider, model, base_url (masked), reasoning_effort, primary, preset_id, providers: [{id, name,
  api, base_url (masked), default_model, needs_key, has_key, models}], models_error?}` — `preset_id` from
  `MatchIn` over the resolved primary-role provider/base URL (`""` if none), built-ins + `models.json`
  without `custom`/empty base URL, keys never returned, fallback to built-ins with `models_error` on a load
  error; `POST`: optional `preset`/`provider`/`model`/`base_url`/`reasoning_effort` + `session_id`, at least
  one settings field (`noFields`), preset lookup in models.json/built-ins without `custom`/empty base URL
  (unknown → 400 `web.error.preset`; supplies provider/base_url defaults, explicit fields win, preset
  apiKey never applied), omitted `model` leaves `ARES_MODEL` unwritten and uses the resolved role model for
  `model_change`, validation 400/413/404 before the busy check, `activeTurns > 0` → 409 `web.error.busy`
  (`GET` allowed during a turn), `PersistSettings` then session `model_change`/`thinking_level_change`
  under `settingsMu`, entry failure → 500 with settings kept, response same as `GET`; wrong method → 405
  `Allow: GET, POST`),
  `GET /api/knowledge[/:id]`,
  `GET /api/projects` (all registered projects including archived ones — `archived: true`), `GET
  /api/task?session_id=`. Errors are JSON `{error}` with proper statuses, secrets
  redacted. Turns of one session are serialized (a global `activeTurns` counter makes settings writes and
  turns mutually exclusive); a client disconnect cancels the run context without
  crashing the server. Only the configured host is bound (default loopback). Security perimeter
  (`web_security.go`, before routing): `bindLoopback` (true by default/NewServer, set from the bind host in
  `Serve`) requires a loopback `Host` (`isLoopbackBindHost(requestHostname(r.Host))`, else 403
  `web.error.forbiddenHost`; DNS rebinding guard); a present `Origin` must equal `http(s)://<r.Host>`
  (`null`/foreign → 403 `web.error.forbiddenOrigin`, CSRF guard, all binds); `Serve` resolves the token via
  `resolveWebToken(isLoopback, ARES_WEB_TOKEN, rand.Reader)` (explicit env wins; non-loopback + empty → 32
  random bytes hex, `web.error.tokenGen` on rand failure); when `s.token != ""` all `/api/*` require
  `Authorization: Bearer` compared with `subtle.ConstantTimeCompare` (else 401 `web.error.unauthorized` +
  `WWW-Authenticate: Bearer`), static assets stay open; non-loopback `Serve` prints `web.warn.nonLoopback`
  and `cli.web.urlToken` (`baseURL/?token=`); the SPA (`app.js`) reads `?token=`, keeps it in
  `sessionStorage`, strips it via `replaceState`, and adds `Authorization` via `withAuthHeaders` in `api()`
  and the messages `fetch`.
- Doctor (`ares doctor [--json]`): `go_sdk` (`SDKStatus`: found/suitable/path/version/source/required/
  install_dir/sdk_dir/expected_binary), `sources` (dir/present/is_repo), git, config (masked base URL, key
  presence only, `settings_db` = path of the settings DB; `has_api_key` via `app.HasProviderAPIKey`: true
  for an explicit env `APIKey`, OR stored active keys for the endpoint bucket — matched preset or `custom`,
  presence check `HasProviderKeys` without decrypt, the DB is not created — OR a non-empty `KeyEnv` env of
  the matched preset; a corrupt stored key still reports `has_api_key: true` until runtime resolution fails
  with `settings.keys.decryptFailed`), roles (source/primary/validation), workspace,
  data/knowledge dirs, settings dir, settings DB path, integration tool count,
  build version/provenance; localized; exit 1 when critical (no suitable Go SDK, no git, invalid roles);
  missing sources are not critical (hint `ares setup-src`), a missing/unsuitable Go SDK hints `ares setup-go`.
  Go is detected via `sdk.DetectFor(rootDir)` (`doctorDetectGo` test hook) — the same first SUITABLE Go as
  `evolve.Check`/`go_sdk`/`evolution_setup` (PATH → standard candidates incl. `~/.ares/go`), so doctor stays
  green after `ares setup-go` even when PATH still has an older Go; the required version comes from
  `sdk.RequiredVersionFor(rootDir)` and messages have separate RU/EN variants for an unknown requirement
  (`doctor.goMissingNoReq`/`doctor.goUnsuitableNoReq`/`doctor.goRequiredNoReq`, no «Go >= not determined»).
- Empty settings handling for TUI/web/run: `setup.EnsureConfigured` starts the wizard when the settings DB is
  empty (and there is no non-empty legacy `.env`) only on a real terminal and otherwise fails with a hint to
  run `ares setup`; a non-empty legacy `.env` is imported into the empty DB instead.


## Self-update, evolution branches, push and merge
1. Only worker / worker-very-smart / build create evolution branches and commit ARES code:
   `self_branch` → `self_write`/`edit` → `self_checks` → `self_commit` (orchestrators may make targeted `edit`
   changes and run `shell_exec` checks but delegate the main work and cannot commit). Green checks → commit; red → fix or `self_reset` (only on the evolution branch:
   `Manager.Reset`/`self_reset` is denied on `main`/`master`, detached HEAD not blocked — same rule as
   `Manager.Commit`; test `TestManagerResetDeniedOnMain`/`TestManagerResetDeniedOnMaster`). Never commit broken code.
2. Evolution goes only through an evolution branch named with a clear short feature name:
   `evolution/<short-feature-name>` (e.g. `evolution/tree-navigation`, `evolution/release-automation`).
   `self_branch create` requires `name` (missing → error); any name not starting with `evolution/` gets the
   `evolution/` prefix automatically (`short-feature` → `evolution/short-feature`, `foo/bar` →
   `evolution/foo/bar`, `evolution/x` unchanged), while `switch` uses exact branch names (there is no
   timestamp-hex default anymore). Direct commits to `main`/`master` for evolution are forbidden and
   enforced in code (`Manager.Commit`/`self_commit` returns an error; detached HEAD is not blocked);
   `self_push` refuses `main`/`master` (explicit or the current branch) before calling `Push` — those go
   only through `self_merge`.
   `self_branch` create/switch is denied in code for `orchestrator_smart`, `orchestrator`, `plan`,
   `reviewer` and `explore` (only `current`/`list`).
3. No task is done without explicit reviewer acceptance; reviewer never modifies files.
4. Finalization after explicit reviewer acceptance and green checks, only on explicit user request/consent:
   `self_push({target, branch: <evolution branch>})` → `self_merge({branch, push_target: <target>})`.
   `self_merge` switches to `into` (default `main`, else `master`) and runs
   `git merge --no-ff --no-commit -m "merge: evolution branch <branch>" <branch>`; then it runs
   the checks `go build/vet/test` on the merged tree while `MERGE_HEAD` exists, before creating the merge
   commit and before any push. On conflict, red checks/error or a canceled `ctx` after checks it aborts
   with an independent non-canceled 30 s context (`freshGitCtx`: `git merge --abort`, fallback `git reset
   --hard HEAD`), returns to the original branch (best effort) and leaves the target branch unchanged with
   no push; if the branch is already merged (`Already up to date`, no `MERGE_HEAD`) it creates no empty
   commit and re-runs no checks. On green checks it commits the merge (`git commit -m <mergeMsg>`);
   with `push_target` it pushes the target branch after merging; a push failure reports that the merge
   happened locally (no silent rollback).
5. `self_push({target, branch?})`: `target` = `distribution` (repo ARES was built from:
   buildinfo.Repository / `ARES_GITHUB_REPO` → origin fallback), `origin`, `owner/repo` (GitHub),
   full git URL / `git@`, `file://`, or existing local path (bare repo for tests). Requires a clean tree,
   no force, `GIT_TERMINAL_PROMPT=0`, 120 s timeout; URL userinfo is masked in output. `selfPushTool`
   resolves an empty `branch` via `CurrentBranch` and rejects `main`/`master` with an error before `Push`
   (`TestSelfPushRejectsMainDirectly`); `selfupdate.Push` itself is unchanged (`self_merge` uses it for `into`).
6. Write-protected: `.env*` (any basename starting with `.env`, e.g. `.env`/`.env.local`/`.envrc`), `.git`,
   `node_modules` (any segment), `data` as first segment, and the actual `dataDir`/`knowledgeDir`
   (reading is allowed). Path guards resolve the real path component-wise via `os.Readlink` (Windows
   `filepath.EvalSymlinks` does not resolve junctions), so symlinks/junctions escaping the root or pointing
   to protected dirs are denied; on Windows every component is additionally normalized the way Win32 opens it
   (`normalizeWindowsComponent`: trailing spaces/dots stripped — `.git `/`.git.` open `.git` — and an existing
   component expanded via `fsutil.CanonicalPath`/`GetLongPathNameW`, so 8.3 short names such as `NODE_M~1`
   become `node_modules`; Win32 name lookups for long paths (> MAX_PATH) are made with a `\\?\` prefix
   (`\\?\UNC\` for UNC) and the prefix is stripped from the result, per the Win32 contract); this makes
   `Real`/`RealRel` the actually opened path, so `IsWriteForbidden`,
   `isWorkspaceWriteForbidden` and `IsInsideDir` (dataDir/knowledgeDir) reject those spellings
   (`internal/tools/builtin/self_guard_windows_test.go`); writes to existing symlink targets are denied;
   `self_write` is atomic (tmp+rename, creates parents). Guards cannot be disabled by config.
7. `self_checks`: `go build ./...` + `go vet ./...` + `go test ./...` in the root (finds `go` in PATH,
   `GOROOT`, `C:\Program Files\Go\bin\go.exe`), separate per-check timeouts (build 5 min, vet 5 min, test
   20 min), fail-fast (stops at the first failed step; the report contains only executed steps), ~12 KB
   truncated output; missing Go → error with a hint.
8. `shell_exec({command, cwd?, timeout_ms?})`: Windows `powershell -NoProfile -NonInteractive -Command` with
   UTF-8 output encoding, otherwise `sh -c`; timeout kills the process tree; output truncated and sanitized
   with `MaskURLSecrets(...)`; a non-zero exit code or timeout is returned as a tool error
   (`Error: exit code: ...`, `isError: true`) with the same code/output text.
9. Trial run, accept/rework/cleanup and smooth restart (`internal/trial`, `self_trial`, `ares trial
   status|build|start|rollback`, `internal/restart`): `build` compiles the trial binary `bin/ares-trial(.exe)`
   with provenance ldflags (as in `scripts/build.ps1`) and health-checks it (`--version`, `doctor --json`);
   `start` launches it as a separate process (new console window on Windows, `setsid` on Unix) and verifies
   liveness; `rollback` stops the process and removes the trial binary (idempotent). State lives in
   `bin/ares-trial.json` (in `bin/`, gitignored) with phases `none|built|running|failed|rolled_back|accepted|
   reworked` and fields `session_id` (from `self_trial` `ToolContext.SessionID`), `accepted_at`,
   `reworked_at`; a failed health check auto-rolls back. Core APIs `Accept` (merge/push/rebuild production
   binary with strict worktree/branch checks and notes) and `Rework` (keep session/branch, remove trial only
   when safe), plus `Cleanup` at production TUI startup (remove stale state of finished phases); CLI
   `runTUI` runs `startupCleanup` and after the TUI returns launches a pending TUI restart via `restart.Launch`;
   `ARES_OPEN_SESSION` reopens the recorded session on TUI start. The production binary `bin/ares(.exe)` is
   only replaced by `Accept` after a verified build. Tool `self_trial`
   (`orchestrator_smart`/`orchestrator`/`build`/`worker`/`worker-very-smart` only, no `reviewer`).
10. Rebuild readiness (`internal/evolve`, tool `evolution_setup`, `ares setup-src`, `ares doctor`): ARES
    sources live in `~/.ares/src` (`config.SrcDir`: `ARES_SRC_DIR` → `<settings dir>/src`), the Go SDK is
    installed into `~/.ares/go` (`sdk.DefaultInstallDir()` → `<dir>/go`) and must satisfy the `go` directive
    from `go.mod`. On the first evolution request the agent checks readiness (`evolution_setup`, action
    `status`); if the sources or the SDK are missing it asks the user for permission to download them and
    only after explicit consent runs `evolution_setup` (action `install`) or `ares setup-src`/`ares setup-go`
    (never download without consent). After cloning the sources the running process keeps its previous root,
    so ARES must be restarted (or a new session started) to pick up `~/.ares/src`.

## Versions and releases
- Versions are annotated git tags `v0.0.0.N` on `main` (started from `v0.0.0.1`; current `v0.0.0.2`).
- `scripts/release.ps1 [-Version <x.y.z.w>] [-Remote <r>] [-DryRun]` requires a clean `main` branch, computes
  the next 4-part version from the existing `v*` tags (or uses `-Version`, the leading `v` is optional; no tags
  → `0.0.0.1`), rejects an existing tag, then creates the annotated tag `v<x.y.z.w>` and pushes it to `-Remote`
  (default `origin`); `-DryRun` only prints what would be tagged/pushed.
- `scripts/build.ps1` / plain `go build` take the buildinfo `Version` from `git describe --tags --always`
  (so the latest `v0.0.0.N` tag on HEAD supplies it). `scripts/build.ps1` additionally generates the
  Windows VERSIONINFO `.syso` (`go run ./scripts/winres -arch <goarch> -version <version> -commit <commit> -out
  cmd/ares/rsrc_windows_<goarch>.syso`) before `go build` and prints the resulting `FileVersion`.
- Pushing a `v*` tag triggers `.github/workflows/release.yml` (tag push only):
  job `test` on ubuntu (`go build ./...`, `go vet ./...`, `go test -count=1 ./...`); job `build` (after
  `test`) with a matrix of windows/amd64, linux/amd64, darwin/amd64, darwin/arm64, `CGO_ENABLED=0`,
  `-trimpath` and ldflags Version/Commit/Repository (`GITHUB_REF_NAME`, short `GITHUB_SHA`,
  `GITHUB_REPOSITORY`); the windows matrix row runs `go run ./scripts/winres -arch <goarch> -version <tag>
  -commit <short sha> -out cmd/ares/rsrc_windows_<goarch>.syso` before `go build` (step `Windows version
  resource`, host GOOS/GOARCH, no cross env), producing `dist/ares-<tag>-<goos>-<goarch>[.exe]`, uploaded as artifacts
  `ares-<goos>-<goarch>`; job `release` (after `build`) downloads all artifacts into `dist/`, generates a
  single `dist/checksums.txt` (sha256) over all `dist/ares-*` binaries, then attaches the binaries and
  `checksums.txt` to the GitHub Release via `gh release create --title "ARES <tag>" --generate-notes
  --verify-tag` or, when the release already exists, `gh release upload --clobber`, using `GITHUB_TOKEN`
  (`permissions: contents: write`).
- Note: releases require GitHub Actions enabled on the repository.

## Build provenance (buildinfo) and forks
- `internal/buildinfo`: `Repository` (GitHub `owner/repo` the binary was built from), `Upstream` (original
  distribution for forks), `Version` (default empty → `git describe --tags --always`, i.e. the latest
  `v0.0.0.N` tag → `dev`), `Commit`; set at build with
  `-ldflags "-X ares/internal/buildinfo.<Var>=..."` (see `scripts/build.ps1`).
- Normalization: `git@github.com:o/r.git`, `https://github.com/o/r(.git)`, `ssh://...`, `git://...`,
  `github.com/o/r` → `o/r`; non-GitHub URLs/local paths are kept as-is (or empty where a GitHub repo is required).
- `buildinfo.Resolve(ctx, rootDir)` → `Distribution` (Repository → origin), `OriginURL`, `UpstreamURL`,
  `Branch`; a provenance line (masked URLs) is added to every role's prompt; `ares version` prints
  Version/Commit/Repository/Upstream (masked). Git data is cached per normalized `rootDir` for the process
  lifetime (`sync.Map`, env/ldflags still read per call; no `.git`/bare `HEAD`+`objects` in `rootDir` or
  parents → no git spawns). Production invalidates the cache with `buildinfo.ResetCache()` after repo
  mutations: `trial.Accept` (checkout/merge/push, before `buildProductionBinary` and on any exit; not
  `Rework`/`Cleanup`/`Build` — they do not change git refs), `self_merge` (deferred on any exit),
  `self_branch` create/switch, `self_commit`, `self_reset`; `self_push` changes no local refs.
- `scripts/build.ps1` builds `bin/ares.exe` with `-s -w` and `-X` for buildinfo; Version comes from
  `git describe --tags --always` (release tags `v0.0.0.N` exist); non-GitHub remote → Repository empty,
  build succeeds. The same version goes into the exe's Windows VERSIONINFO resource (`internal/winres` /
  `scripts/winres`, generated `.syso`), so file properties show `FileVersion` `X.Y.Z.W` and `ProductVersion`
  = the build version (non-numeric version → `0.0.0.0` plus the string as is).

## Integrations
A new integration is `integrations/<name>.go` (package `integrations`) with
`func init() { RegisterTool(...) }` and/or `RegisterPrompt(...)`; no core changes, stdlib only.
Contract and example — `integrations/README.md`. `RegisterTool` panics on an empty name or missing Execute;
duplicates are silently ignored (first registered wins; integration tools colliding with built-ins or
`delegate` are skipped). `self_checks` compiles the binary with new files; `integrations_list` shows
registered integration tools/prompts.

## File snapshots, revert and diff
- `internal/snapshots/store.go` is a disk engine with no imports of `builtin`/`app`: `GetStore(dataDir)`
  returns one shared `*Store` per dataDir (package `sync.Map`, `Store.mu`); `Capture(rootSessionID, turnID,
  baseLeafID, absPath, root, perm, preBytes, existed)` is called by tools only after guards with the already
  read pre-image (root→abs `Rel` computed inside; components validated by regex: root session id as
  `storage.validID` 1..128, turn id 1..80, blob names `^blob-[0-9a-f]{64}\.gz$`). Order is `nextMeta` →
  blob (`fsutil.WriteFileAtomic`, 0600, gzip) → `meta.json` (0600) → update `metas`/`seen` cache only after
  success; first touch per `Abs` wins, > 8 MiB/unreadable/write failure marks `meta.Incomplete` and never
  blocks the tool write. New checkpoints prune old `turn-<16hex>` dirs beyond 20, never touching the current
  dir or foreign entries. `List`/`GetMeta` read from disk (IDs normalized from the path); `ReadBlobData`
  verifies blob regex + `Size` ≤ 8 MiB + exact decompressed length + `SHA256` before returning bytes;
  `OpenCheckpointBlob` is the lower-level gzip reader with the same path checks; `RemoveSession(rootSessionID)`
  deletes `<dataDir>/snapshots/<rootSessionID>` (`os.RemoveAll`, missing is not an error; invalid id or a
  path escaping `baseDir` is an error; empty dataDir/uninitialized store is a no-op) and clears the
  `metas`/`seen` cache entries of that directory and its subdirectories, never touching foreign directories.
- `internal/tools/builtin/write_lock.go` holds the shared per-path mutex (`pathLocks` map keyed by the
  canonical path via `RealpathOfNearestExisting`, lower-case on Windows, refcounted entries removed at
  refs == 0) used by `edit`, `self_write`, `workspace_write`; `edit.go` reuses its already-read `rawBytes` for
  `snapshots.Store.Capture`; `self_write`/`workspace_write` read the pre-image once under the lock via
  `write_snapshot.go` (`readWritePreimage`/`recordWriteSnapshot`/`emitWriteDiff`), pass `existed=false` for
  new files, and report `tools.FileDiffReport` after releasing the lock. Lock order is path-lock →
  `snapshots.Store.mu`.
- `internal/tools/builtin/linediff.go` `buildLineDiff(oldText, newText, maxLines, maxRunes)`: CRLF→LF
  normalization, prefix/suffix trim, LCS only for `len(oldMid)*len(newMid) <= 400000` cells (otherwise all
  middle lines as `-` then `+`), unchanged runs > 5 lines collapsed to 2 context lines + `@@ ... @@`,
  `-`/`+`/` ` line prefixes, per-line truncation at 300 runes + `…`, and strict `maxLines`/`maxRunes`
  including the `... (diff truncated)` marker (`diffReportMaxLines=120`, `diffReportMaxRunes=12000`).
- `AgentSystem.Run` (`internal/agent/system.go`) creates a private `turnGroup` for the root turn (turn id
  `fsutil.RandomHex(8)`, `baseLeafID` = session leaf before the turn re-read under the turn lock; enabled only
  for non-ephemeral stored sessions with `Ctx.DataDir`), resets `ToolContext.RootSessionID`/`TurnID`/
  `TurnBaseLeafID` from the snapshot and applies the group; `delegateTool.Execute` passes the parent
  `tctx` group to the child `Run` so all subagent writes share the root checkpoint. `runCtx.ReportDiff` emits
  `agent.EventFileDiff` (`Name`/`Result` through `security.Redact`, `OK:true`) through the serialized `emit`;
  the event is never added to `Storage` messages. `applyAgentEvent` creates a `blockDiff` (ephemeral, not in
  the transcript reload path); `render.go` `diffBlockLines` colors `+`/`-`/`@@` and collapses to 40 lines
  unless `Ctrl+O`; `format.go` `eventText` returns `""` for `EventFileDiff`; `cli.go` `printEvent` ignores it
  in text mode while JSON/RPC writers include it as `{"type":"file_diff",...}`.
- `internal/app/revert.go`: `ListSessionCheckpoints`, `LatestCheckpointByBaseLeaf`,
  `RevertSessionCheckpoint` (lock order: non-blocking `AcquireSessionTurnLock` first, then `Storage` methods;
  trusted roots = `Storage.EffectiveWorkspaces(sessionID)` + `Tctx.WorkspaceDir`/`Workspace`/`RootDir`; every
  `fm.Abs` re-resolved with `builtin.ResolveInsideRoot`, `IsWriteForbidden` and `IsInsideDir(DataDir/
  KnowledgeDir)` rechecked; ALL blobs read/verified into memory before the first write; restore via
  `WriteFileAtomic` with saved perm, delete only regular non-symlink created files with `os.Remove`; dirs and
  symlinks go to `Skipped`; `SetSessionLeaf(BaseLeafID)` only after all file operations succeed; JSONL entries
  are never deleted; localized errors in `app.revert.*`).

## Documentation and i18n rules
- `changelog.md` (RU + EN): every ARES change must add a bilingual entry (newest at top); describe key
  changes in detail, minor ones briefly.
- Detailed docs live in `docs/`: user guide `docs/ru/*.md` + `docs/en/*.md` (kept in sync), developer
  reference English-only (`architecture.md`, `agent.md`, `testing.md`), index `docs/README.md`.
- `readme.md` (RU + EN, lowercase filename): concise bilingual overview only (what it is, key features,
  minimal quick start, links to docs, license and Pi + OpenCode attribution in both languages); commands,
  env vars and internals live in docs/.
- `AGENTS.md` (English only): key rules/decisions only, under the 32 KiB prompt budget; update it only when
  rules/decisions change.
- When user-facing behavior changes, worker/worker-very-smart update the matching docs page and key `readme.md`
  info; orchestrator and reviewer verify `changelog.md`, `docs/` and `readme.md` are updated.
- ARES user-facing strings and default prompts follow `ARES_LANG` (en default, ru translation): CLI,
  TUI, setup wizard, web UI dictionaries and web API errors, doctor, setup-go and role prompts. Tool
  descriptions/JSON schemas may stay English; tool error texts are partially localized (stage 3 candidate).

