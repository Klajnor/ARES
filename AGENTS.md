# AGENTS.md

Rules, invariants and decisions only. Reference:
- Index: [docs/README.md](docs/README.md)
- Developer reference (English): [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) · [testing](docs/en/testing.md)
- User guide (RU + EN): `docs/ru/*.md`, `docs/en/*.md`

## Project essence
ARES (Russian: АРЭС = Автономная рекурсивная эволюционирующая система; Russian texts/prompts) is a self-evolving agent assistant for work tasks (email,
trackers, Git/SVN analysis, workspace files, portable knowledge, integrations, self-update). Interfaces:
headless `run`, line/fullscreen TUI, local web UI, JSONL `rpc`. Based on Pi
(https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.), written from scratch in Go (no Pi
code); Config/UX follows OpenCode (https://opencode.ai, MIT: `agents.<id>`, `mode`, `provider/model#variant`,
`hidden`/`disabled`, `default_agent`, `build`/`plan` agents; no OpenCode code). MIT
(`LICENSE`); `readme.md` keeps Pi + OpenCode attribution (ported/inspired vs not).

## Hard invariants
- Portable single Go binary: no cgo, no runtime dependencies/services/DLLs on user machines.
- Only third-party Go module: `modernc.org/sqlite` (pure Go) + indirect deps in `go.mod`/`go.sum`; rest
  stdlib. Modules fetched at build time, never runtime.
- Go 1.27 (`go.mod`); on this machine Go lives in `C:\Program Files\Go\bin` (not always in PATH):
  `$env:Path = "C:\Program Files\Go\bin;$env:Path"`.
- Secrets never printed: `security.Redact` masks env `*_API_KEY` (≥4 chars), `*_TOKEN` (≥12 chars with a
  letter) and `RegisterSecret` values (stored keys, `KeyEnv`/`api_key_env`, secret `mcp.json` env);
  `MaskURL`/`MaskURLs` hide URL userinfo in output/errors/events/logs/docs examples
  (`shell_exec`/`self_log`/`self_diff` use `Redact(MaskURLs(...))`); `MaskURLSecrets` also masks secret
  query params (`key`, `token`, ...) and runs `Redact`.
- Path guards can't be disabled: `.git`, `.env*` (any `.env`-prefixed basename), `node_modules`,
  `data` as first segment, actual `dataDir`/`knowledgeDir` are write-protected; symlink/junction escapes
  are denied via component-wise real-path resolution (`os.Readlink`, not just `filepath.EvalSymlinks` on
  Windows). Reading allowed.
- i18n: `ARES_LANG` = `en` (default) | `ru`; user-facing strings (CLI, TUI, wizard, web, doctor, setup-go,
  events, prompts) are localized with en/ru key parity; tool descriptions/schemas may stay English.
- `delegate` is reserved and controlled by `can_delegate`/`delegate_to`/`max_delegation_depth`, never
  listed in a role's `tools`; role tool matrix enforced in code (see [agent.md](docs/en/agent.md)).
- `self_*` mutating tools (`self_write/checks/commit/reset/branch/push/merge/trial`, `self_config`) plus
  `go_sdk`, `evolution_setup`, `knowledge_write`, `delegate`, `ask_user` are `ExecutionMode: "sequential"`;
  read-only `self_list/read/log/diff` and other `knowledge_*` stay parallel. `edit` (parallel, per-path
  mutex, not sequential) / `grep` / `glob` are `BuiltinToolNames`; `readTools` += grep/glob, `workerTools`
  += edit, `isReadOnlyRole` denies edit. `grep`/`glob`/reads honor `ctx` cancel.
- `shell_exec` non-zero exit/timeout is a tool error (`Error: exit code: ...`, `isError: true`);
  `length`/`max_tokens` finish with tool calls never executes tools: paired failed `role:"tool"` results
  (`Error: tool call not executed ...`), 3 consecutive → `agent.lengthToolLoop`; invalid Anthropic partial
  JSON stays raw (never `{}`).
- Reads stream pages ≤1000 lines / 30 000 runes (`start_line` continuation, NUL-binary rejected); writes keep
  perms. `shell_exec` cap 30 000 runes, timeout error has `timeout_ms`; `RunProcess` 4 MiB/stream head+tail,
  Unix `Setpgid` + group kill. `self_reset`/`Manager.Reset` banned on `main`/`master` (detached HEAD ok).
- Cancel: `RunAgent` saves streamed text (Redact, no `ToolCalls`/`RawContent`); `ares run`
  `signal.NotifyContext`; line TUI per-turn cancel (`runWithSignalCancel`). TUI `Ctrl+O` verbose tools
  (`verboseTools`, 20 000 runes/block, full data in blocks, `[role]` tags).
- No live model catalog (static presets + `models.json`) or plugins. MCP stdio via `<settingsDir>/mcp.json`: tools
  `mcp_<server>_<tool>` all roles, except explicit `tools` in `agents.json` = strict allowlist.

## Commands
- Checks: `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt -w .` (no network in tests).
- Main: `ares` or `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]
  [--resume]`; `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]...`;
  `ares run "<task>" [--session <id> | --continue | --fork <id> | --no-session] [--name <title>]
  [--workspace <dir>] [--model <m>] [--provider openai|anthropic] [--task-file <path>]
  [--project <name>]... [--mode text|json]`; `ares rpc`; `tui`/`web`/`rpc` also accept `[--tools <list>]`
  and `[--session-dir <dir>] [--models <list>]`;
  `ares doctor [--json]`; `ares setup [--provider ...] [--yes]`; `ares setup-go`/`setup-src`; `ares roles [--json]`;
  `ares projects add|list|show|remove`; `ares sessions list|show|attach|detach`; `ares favorites
  add|remove|list`; `ares trial status|build|start|rollback`; `ares update [--check] [--yes]`;
  `ares version` / `--version`.
- Build/release: `scripts/build.ps1` → `bin/ares.exe` (buildinfo ldflags); `scripts/release.ps1` tags next
  `v0.0.0.N` and pushes (tag triggers release workflow). Ref: [cli-rpc](docs/en/cli-rpc.md).

## Workflow
- Agents: `orchestrator_smart` (default primary) plans/delegates with escalation; `orchestrator` delegates
  to `worker`/`reviewer` only; `build` edits code and runs checks (prompt carries safety/evolution rules);
  `plan`/`reviewer` are read-only; subagents `worker`/`worker-very-smart` edit and check. Only workers and
  `build` edit ARES code.
- Task done only with explicit reviewer acceptance; findings fixed in rounds (worker → reviewer, ≤2 →
  `worker-very-smart`, ≤2 → report exact file/line, blocking finding and reason). Round limits live in
  orchestrator prompts.
- One feature = one branch `evolution/<short-feature-name>` (no timestamp; `self_branch create` requires
  `name`, adds `evolution/` prefix). Direct commits/`self_push` to `main`/`master` are forbidden in code —
  use `self_merge` for main/master.
- Loop: `self_branch` → `self_write`/`edit` → `self_checks` → `self_commit`; never commit broken code (red
  checks → fix or `self_reset` only on the evolution branch — banned on main/master).
- Finalization needs explicit reviewer acceptance, green checks and user consent: `self_push({target,
  branch})` → `self_merge({branch, push_target})`. `self_merge` switches to `into` (default `main`, else
  `master`), `merge --no-ff --no-commit`, runs `go build/vet/test` on the merged tree before commit/push; on
  conflict/red checks aborts (`merge --abort`, fallback `reset --hard HEAD`), restores original branch, no
  push; already-merged branch skips checks/commit; push failure reports local merge; default: no push/merge
  without consent. After merge rebuild `scripts/build.ps1`; version = tag `v0.0.0.N`.
- Trial (`self_trial`, CLI `ares trial status|build|start|rollback`, `trial_ui.go`): `build`/`start` record
  `SessionID`; fields `session_id`/`accepted_at`/`reworked_at`, phases
  `none|built|running|failed|rolled_back|accepted|reworked` (`trial.Format`). `trial.Accept`: idempotent for
  `accepted`, needs `built`/`running`; `no_branch` (empty/main/master) → clean tree (if repo) +
  `acceptChecks` (`go build/vet/test ./...`); else repo+main/master+clean tree → `checkout main`,
  `merge --no-ff --no-commit`, `acceptChecks`, `commit` (red/cancel/merge fail: fresh-ctx rollback
  `reset --hard <oldMainSHA>` + original branch, no push/build); `already_merged` before build/push (red →
  keep local main); rebuild `bin/ares(.exe)` via `bin/ares.new` + `--version` + `updater.ReplaceFile`;
  push branch then main (`push` fail keeps local merge; main fail `local_merge_kept`); errors include
  `checks`. `trial.Rework`: never kills own PID, keeps session/branch, removes trial binary unless running/PID
  alive (`trial_kept`); `trial.Cleanup` at TUI start removes trial binary/state only for
  `accepted`/`reworked`/`rolled_back`/`failed`.
  Smooth restart (`internal/restart` `Request`/`Launch`): Windows child same console/stdio/dir/env, Unix
  `syscall.Exec`; TUI `RequestRestart`/`ConsumeRestart`; `runTUI`: `startupCleanup`, then pending restart
  (error → `cli.error.restart`, exit 1). `ARES_OPEN_SESSION` opens that primary-capable session
  at TUI startup (`autoTitle=false`; invalid/foreign/subagent ignored). Trial UI: `built`/`running` startup
  choice (fullscreen select / line `[1] accept [2] test [3] rework`, Esc/empty = Test, deferred by open
  dialog): Accept → background
  `trial.Accept` (`trialBusy`/`pollTrialAccept`, UI live, turns blocked; exit
  cancels, waits rollback ≤15 s) + restart; Test → hint; Rework → `trial.Rework` + restart; errors stay.
  New trial build after a turn (`phase built`, `BuiltAt` after TUI start) offers restart into trial with
  current session (confirm, No/Esc remembered; line notice). `/evolution`: release → new "ARES evolution"
  primary session (clear transcript, switch, autoTitle false); trial → recorded session else
  `tui.evolution.noSession`; busy during turn.
- Rebuild readiness: sources `~/.ares/src` (`ARES_SRC_DIR`), Go SDK `~/.ares/go` (`ARES_GO_SDK_DIR` →
  `ARES_HOME` → `~/.ares`), version ≥ `go` in `go.mod`; first evolution request checks `evolution_setup`
  after consent. `AgentSystem.Run` upgrades a non-repo RootDir next turn (resets
  cached prompts; explicit repo root never replaced); trial-UI hints/update checks read `rt.RootDir` →
  new sources after restart.
## Key decisions and invariants
- Settings: SQLite `<settingsDir>/ares.db` (`~/.ares/ares.db`; `ARES_HOME` overrides settings dir;
  `busy_timeout(5000)` + `journal_mode(WAL)`, side files `ares.db-wal`/`-shm`), tables
  `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)` and `provider_keys(id, provider, name, key_enc,
  hint, active, created_at, updated_at, UNIQUE(provider, name))`. Precedence: process env > DB > legacy
  `.env` (imported once into an empty DB with no `provider_keys`, then ignored). `ares setup`/TUI menu
  write the same keys and apply live for roles without overrides.
- API keys: named per provider, encrypted/machine-bound in `provider_keys` (`security.ProtectSecret`/
  `UnprotectSecret`: Windows DPAPI `dpapi:`; else AES-256-GCM from `machine-id` `v1:`,
  empty id fails closed); copied `ares.db` fails to decrypt (`settings.keys.decryptFailed`); hints only
  (`…last4`), secrets never in UI/logs/responses; decrypted stored keys, `KeyEnv`/`api_key_env` and secret
  `mcp.json` env values register via `security.RegisterSecret` (`Redact`/`RedactAny`).
  Precedence (`app.providerKeyResolver` in `New`/`PersistSettings`/`RefreshProviderKeys`): env
  `AI_API_KEY`/`ARES_API_KEY` (role `ARES_<ROLE>_API_KEY`/`api_key_env`) > same-endpoint global key >
  role-bucket active key (`roleKeyBucket`: `RoleConfig.ProviderID`, else
  `providers.MatchIn`/`custom`) > preset `KeyEnvList()` (`KeyEnv`, then `KeyEnvs`; matched presets only) >
  ""; other providers/endpoints never inherit; keys never in env/`settings`.
  Session `model_change` to the SAME endpoint keeps `ProviderID`/bucket; a real provider/base-url change
  clears `ProviderID` and re-resolves (`Runtime.ResolveRoleAPIKey`; errors fail closed to `""`).
  Legacy DB rows `AI_API_KEY`/`ARES_API_KEY` migrate once at startup (`default`, active), removed;
  `setup.importLegacyDotEnv` skips legacy `.env` when `provider_keys` has rows. `/settings` →
  Providers/API keys, wizard/model/logout/`ares setup` and web `api_key` write/clear the `default` key of
  the final endpoint bucket (best-effort rollback; reads never create `ares.db`); `has_api_key` checks
  env, stored keys or `KeyEnv`/`KeyEnvs`. `Runtime.ProbeProvider` reuses
  `probeSelfConfigModel` (own key, `Redact`+`MaskURLSecrets`, `ResolveModelRuntimeSettings` headers/
  bearerAuth); `PreviewOpenCodeImport`/`ApplyOpenCodeImport` import `opencode.json` JSONC (preview no
  secrets, literal `apiKey` only in `provider_keys`; `isSecretHeaderName` skips literal secret headers —
  authorization/api-key/api_key/apikey/token/secret/cookie/password/private-key, `${VAR}`/`{apiKey}` kept).
- Agent config: `agents.json` (lookup: `ARES_AGENTS_FILE` must exist, relative to settingsDir →
  `<settingsDir>/agents.json` → `<dataDir>/agents.json`) strict JSON: `default_agent` (default
  `orchestrator_smart`), `agents.<id>` (`description`, `mode` `primary`|`subagent`|`all`, default `primary`
  for new custom), `model` (`"preset/model#effort"` or `{preset, model, thinking}`; preset via
  `providers.Load` + `models.json`; `RoleConfig.ProviderID` = preset id (key bucket); explicit
  `thinking`/`provider`/`base_url` — `provider` = API type `openai`/`anthropic` (no `base_url` →
  preset base URL cleared) or provider id (`alibaba`... -> preset API/base URL, `ProviderID` kept, explicit
  `base_url` wins; unknown -> `roles.error.agentProviderIDUnknown`); legacy `roles.json` `provider` unchanged),
  `fallback` (≤8 specs, validated, `RoleConfig.FallbackModels`),
  `system`, `tools` (`"*"` or list; explicit list = strict allowlist for non-builtin: `mcp_*`/`mcp_<prefix>*`
  only), `can_delegate`, `delegate_to`, `max_steps` (alias `steps`; `0` = unlimited, default
  `ARES_MAX_STEPS` = 0, negative rejected), `provider`, `base_url`, `api_key_env`, `hidden`, `disabled`.
  Builtins: `orchestrator_smart` (default primary; delegates worker/reviewer/worker-very-smart;
  escalation prompt), `orchestrator` (primary; worker/reviewer only; simple prompt), `build` (primary;
  workerTools; no delegate), `plan` (primary; read-only reviewerTools; no delegate), `worker`, `reviewer`,
  `worker-very-smart` (subagent). Precedence: per-role env `ARES_<ROLE>_*` (uppercase name for custom) >
  `agents.json` > legacy `roles.json` > global env/DB > defaults. With `agents.json`: builtins + file
  agents, `disabled: true` removes an agent, legacy `roles.json` overrides only fields not set in
  `agents.json` (per-field `env` > `agents.json` > `roles.json` > builtin; `replace_defaults` ignored);
  without it `replace_defaults` stays. Validation: custom agent needs non-empty `system` +
  `tools`, ids without whitespace/`/`; `default_agent` must be non-disabled/non-hidden
  `primary`|`all`; `delegate_to` targets existing non-disabled `subagent`|`all` (default: other
  non-hidden subagent-capable); `PrimaryAgents()` = ordered non-hidden `primary`/`all`; `hidden`
  hides from pickers/default delegation, stays callable by name. Primary-capable sessions:
  `IsPrimaryRole(name)` (exists, mode `primary`|`all`; hidden allowed, subagent-only false) — every
  primary-session check (`PrepareRun`, CLI, RPC, TUI `/sessions`/import, web) accepts them under their
  saved role/config/model/prompt; legacy `orchestrator` stays simple, the storage/import default; new
  sessions use `rt.Primary` (`orchestrator_smart`). `ares roles [--json]` shows `mode` (+
  `hidden`, `provider_id`).
  See [agent.md](docs/en/agent.md) · [config.md](docs/en/config.md).
- `self_config` (all 7 builtin agents via `readTools`; sequential): `get`, `validate`, `apply`; `config` =
  strict `agents.json` (`roles.ValidateAgentsContent` + builtin/legacy merge) and/or `settings` = 13 keys
  (`ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`,
  `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`,
  `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION`). `get` returns
  `agents_file{path, exists, content, content_masked}`, effective agents/settings, `warnings` (masked URL
  userinfo, valid JSON, `content_masked: true`, never secrets). `validate`/`apply`: schema + settings +
  live probe (chat per distinct `(provider, base_url, model, API key)`, timeout min(LLMTimeout, 60 s);
  errors `Redact`+`MaskURLs`; bad schema/`ARES_AGENTS_FILE` → `ok:false` before probe, no network). `apply` writes canonical `agents.json`
  (`roles.WriteAgentsContent`, 2-space, atomic) / `PersistSettings` only when ok, reloads, notes "changes
  take effect from the next turn"; before first mutation creates neither `agents.json` nor `ares.db`;
  rollback best-effort. `plan`/`reviewer` only `get`/`validate`; API keys NOT managed.
- Runtime settings: `Runtime.settingsMu` guards `Env`/`Config`/`Roles`/`Primary` writes (`PersistSettings`,
  `RefreshProviderKeys`, `self_config` rollback); `SnapshotSettings()` copies; `NewAgentSystem` gets
  `&cfgCopy`+Env copy; RPC/TUI hot reads use one `SnapshotSettings()`.
- Session-level overrides: latest `model_change`/`thinking_level_change` on the active branch override
  provider/model/base URL/effort in `AgentSystem` (and compaction/summaries); empty fields keep role values,
  empty thinking clears effort; `model_change` with `reset: true` resets model+thinking
  overrides (`Store.ResetSessionModelOverrides` on agent switch/model edit); provider/base URL change
  clears `ProviderID` and re-resolves the API key (`ResolveAPIKey` → `Runtime.ResolveRoleAPIKey`);
  branch-local; subagents don't inherit overrides.
- Fallback (`agents.json` `fallback`, `RoleConfig.FallbackModels`): `AgentSystem.Run` builds `[]FallbackLLM`
  (candidate `APIKeyEnv` cleared; skip primary/`NeedsKey` without key); `ResolveFallbackKey`/
  `resolveRoleKeyOpts`: same endpoint inherits `runCfg.APIKey` (incl. role `api_key_env`/
  `ARES_<ROLE>_API_KEY`), other endpoint global env/own bucket/`KeyEnvList()` only (`useRoleKeyEnv=false`,
  fail-closed); `RunAgent` switches `activeLLM` in-turn after retries/401/403/404 when `!emitted`, emits
  `EventFallback`.
- Context window: effective = provider `GET <base>/models` window (OpenAI-compatible `/models`, Anthropic
  `/v1/models`; fields `context_length`/`context_window`/`max_context_length`/`max_model_len`/
  `max_input_tokens`/`input_token_limit`, OpenRouter `top_provider.context_length`) > explicit
  `ARES_CONTEXT_WINDOW` > catalog window (preset `ModelInfo.Context` + `models.json` `context`/
  `contextWindow`/`context_window`/`contextLength`/`context_length`; `providers.ModelContextWindow`, no
  network) > 128000; `models.json` sets runtime LLM options (`headers`, `keyEnvs`, `maxTokensField`,
  `disableReasoningEffort`, `bearerAuth`, `promptCaching`, model `maxTokens`/`noReasoningEffort`/
  `thinkingLevelMap`/`cost`/`hidden`) via `providers.ResolveModelRuntimeSettings` (`buildLLM`).
  `llm.DetectModelContextWindow` caches per `provider|endpoint|model` (12h/5min),
  `CachedModelContextWindow` cache-only for TUI; `ARES_MODEL_CONTEXT_DETECT` (default on;
  `0`/`false`/`off`/`no` off; skipped with `LLMFactory`/ephemeral);
  auto-compaction threshold `window - CompactReserve`; token estimate counts `RawContent` + tool schemas
  (ASCII `(len+3)/4`, CJK/emoji ~1/rune, other non-ASCII e.g. Cyrillic ~0.6); mid-turn auto-compaction
  via `PrepareRequest` (stored sessions, req>1, `msgs+tools` incl. system, ≤3 attempts/run incl. failed
  summary, turn continues; repeats only on `> lastCompactTokens` above threshold); `first_kept_id`
  aligns to tool-batch start.
- "provider/model" strings (TUI header, agent dialog, session details, CLI banner) show the
  effective model of the session's selected agent (incl. overrides; header follows agent/session
  switch), provider = `ProviderID` or preset id by `(api, baseURL)` (`providers.Ref`:
  `deepseek/deepseek-flash`), else API type.
- Recording a `model_change` (TUI/line `/model`, RPC `set_model`, web `POST /api/settings`) uses the
  resolved primary-role config (`Roles.PrimaryRole()`: provider/base URL, default base URL and role
  env/`agents.json`/`roles.json`, else `Config`); `/settings` wizard records them.
- Provider menus use presets + `models.json` (overrides built-ins, new providers before `custom`,
  invalid file falls back, `apiKey` never shown; `custom`/empty base URL never picked
  in web; `persistModelPreset` refuses them). `/settings` → Providers: statuses without secrets (DB key
  name/hint `…last4` or env var name; connected first), `SaveProviderKey` (active key update/add
  `default`), `SetActiveProviderKeyFor`, `DisconnectProvider`, `ProviderKeyStatuses` (batch, one DB open),
  use model in session (`/model`), model visibility (`ui_hidden_models` in
  `settings` DB, `SetProviderModelsHidden`/`HiddenModelsSet`; `models.json` `hidden: true`), `probe`
  (`ProbeProvider`, `pollProviderProbe`) and `import_opencode` (`PreviewOpenCodeImport` →
  `ApplyOpenCodeImport`); hidden models skipped in `/model` and agent picker ("Show hidden models (N)" toggle).
- Workspace resolution: explicit workspace (`--workspace`/`ARES_WORKSPACE`) → saved session
  `EffectiveWorkspaces` (explicit workspaces → workspace names → project paths: `projects` + task
  projects) → first `--project` path → cwd. All roots go into `ToolContext.WorkspaceDirs`; guards apply to each.
- Projects/tasks only by users via CLI/UI; agents attach/detach projects and set task status
  via `task_set_projects`/`task_set_status` (`orchestrator_smart`/`orchestrator`/`build`/workers only;
  read-only in code — `isReadOnlyRole`: `task_set_*`, `go_sdk`/`evolution_setup` `install`, `self_config`
  `apply`, `edit` denied — for `plan`/`reviewer`). `self_branch` create/switch denied for
  `orchestrator_smart`/`orchestrator`/`plan`/`reviewer` (only `current`/`list`); `shell_exec`/`self_checks`
  stay prompt-governed.
- Project/workspace registries (`projects.json`, `workspaces.json`): a session links several projects
  (`Session.Projects`, legacy `project` mirrors the first) and named workspaces (`Session.WorkspaceNames`);
  TUI `/settings` manages both (add/edit/rename/archive/restore, no delete); archived entries resolve for
  existing links, hidden from pickers, rejected for new (`storage.project.archived`/
  `storage.workspace.archived`); rename updates references; remove refused when in use (`storage.project.inUse`/
  `storage.workspace.inUse`).
- Sessions: JSONL entry tree (`id`/`parent_id`, active branch `leaf_id`), `model_change`/
  `thinking_level_change`/`session_info` are branch nodes ignored by model projection; compactions and
  `branch_summary` project into LLM history; import/export JSONL; `/sessions` (`new`/`import`/`<id>`),
  `/session` (name/project/workspace/task/clone/fork/compact/export/copy; /copy → /session copy);
  primary-session checks accept any `IsPrimaryRole` session under its saved role. TUI has 14 built-in
  commands: /help /sessions /session /detail /tree /project /workspace /knowledge /model /thinking /agent
  /evolution /settings /quit. `/detail` (also `Alt+D`; line prints text) shows usage (tokens/cache, times,
  cost, models; subagents included), allowed during a turn or pending `ask_user`. `/evolution` starts an
  ARES evolution session (release) or opens the recorded one in a trial build. `/agent` (or fullscreen
  `Shift+Tab`, CSI Z / kitty `9;2u` / modifyOtherKeys `27;2;9~`) switches via
  `Runtime.SwitchSessionAgent` (`Session.Role`, primary-capable only; changed role calls atomic
  `Store.SwitchSessionRole`: role + reset `model_change` leaf marker in one meta write, history kept); its
  Agent settings edit per-agent `model`/`thinking` in `agents.json` (`roles.SetAgentModel`/
  `ResetAgentModel`; reload `PersistSettings(nil, nil)` with file rollback; creates
  `<settingsDir>/agents.json` if absent; editing the current agent resets overrides). Moved names
  print `/%s was moved: use %s`; prompt templates reserved.
- Cross-process storage: public mutating `Store` methods take, after `s.mu`, an OS lock
  `<dataDir>/locks/storage.lock` (`LockFileEx`/`flock` via stdlib `syscall`; 30 s wait →
  `storage.lockTimeout`; files never deleted); reads take no OS lock/files (order `s.mu` → `storage.lock`,

  never nested). `AgentSystem.Run` (non-ephemeral) takes non-blocking `Store.AcquireSessionTurnLock(id)` on
  `<dataDir>/locks/turns/<id>.lock` before `startSessionActivity` (busy → `storage.sessionBusy`, no
  activity/`LeafID` overwrite), releases last; subagents lock child ids, `--no-session`
  none; `.activity.json` is UI info only. `appendJSONLine`/`fsutil.WriteFileAtomic` `Sync()` before
  close/rename (tmp removed on error); JSONL reads via `forEachLine` (no 32 MiB cap). Hot leaf appends
  (`AddMessage`, `model_change`/`thinking_level_change`/reset/`branch_summary`/`session_info`) get
  `ParentID` from meta `LeafID` + ≤256 KiB `.jsonl` tail, not full `readEntriesLocked` (exact fallback:
  stale leaf, legacy, odd lines); formats/`Sync` unchanged; old-ID checks (`SetSessionLeaf`/
  `SetEntryLabel`/`AddCompaction`/fork) still read the branch.
- Parallel sessions (fullscreen, `parallel.go`): `runs map[string]*sessionRuntime`;
  events/results `sessionEvent`/`sessionDone` with `sid`; background turns continue across switches (live
  blocks/stream/queue; queue/steer active only); only `/sessions`/`/detail` run while `a.running`; footer
  badges `● N running`/`? M waiting` (RU), picker markers (`? ` wins); Esc/Ctrl+C cancel active only;
  `/quit` (idle active), Ctrl+D/EOF cancel all; post-turn trial offer active only; line serial.
- Agent questions (`ask_user`; `ToolContext.AskUser`/`RunOptions.AskUser`; primary only
  `orchestrator_smart`/`orchestrator`/`build`/`plan`; sequential; required `question`, optional
  `options[{label, description?}]` ≤20): fullscreen TUI sets per-turn callback (`question.go`); nil
  (line/run/RPC/web/subagents) → localized "no interactive user" error; trimmed answer = tool result;
  repeated ok. Fullscreen: block, status hint, bell, footer badge, `/sessions` `? ` marker; while awaiting
  only `/sessions`/`/detail` run; any other non-builtin input answers (bypasses queue/steer);
  options dialog (`✎ Custom answer…`; Enter → label, Ctrl+E → prefilled, custom/Esc → typing); Esc/Ctrl+C
  cancel active only; Ctrl+D/EOF (`/quit` idle) unblock.
- Session switcher (`Alt+S`, fullscreen, `switcher.go`; ignored in dialogs; works during a turn or
  `ask_user`): primary-capable sessions ordered waiting (`? `) → running (`● `) → rest, `UpdatedAt` desc
  (tie id), current `current`/«текущая»; scope default = current project (shared name, case-insensitive)
  else folder (workspaces/`rt.Workspace`, equal/nested; none → all); `Ctrl+F` toggles
  current ↔ all (clears filter, selects current else first); Enter switches (background turns/questions
  kept), Esc closes. Other `selectDialog`s: `Ctrl+F` clears filter/search (`tui.dlg.hint.search`); `/sessions`
  picker/`<id>` suggestions share order/markers; no line mode.
- Web UI (loopback `127.0.0.1:5887`): loopback bind requires loopback `Host` (DNS rebinding); `Origin` must
  equal `http(s)://<Host>`; non-loopback bind or `ARES_WEB_TOKEN` (auto hex) requires Bearer on `/api/*`
  (constant-time; static open; warn + `?token=`); embed-only assets, security headers, 405 `Allow`, 1 MB
  body; SSE, settings, rename/search.
- Self-update: TUI startup offer (fullscreen confirm, line prompt/notice;
  `ARES_UPDATE_CHECK=0|false|off|no` disables) and `ares update [--check] [--yes]`; cache
  `<settingsDir>/update-check.json` (TTL 12h, `skipped_tag`), `ARES_UPDATE_API_URL`; asset only after
  sha256 vs `checksums.txt`; restart after replace; git `self_*` unchanged.
- LLM requests: `User-Agent: ares/<version>` (no leading `v`; empty → `ares/dev`) and stable
  `x-opencode-session: ses_<sessionID>` per conversation (compaction/branch summaries too; subagents
  `ses_<childID>`; `--no-session` random). OpenAI-compatible roles send
  `max_tokens`/`max_completion_tokens` (16384 default, clamped by model `maxTokens`; explicit
  `ARES_MAX_TOKENS` wins); Anthropic `max_tokens` via `anthropicTokenPlan` (reserve, clamp, thinking off
  if no room); Anthropic prompt caching (`cache_control`, ≤3 markers) only for `api.anthropic.com` unless
  `promptCaching`; local `CostUSD` from model `cost` when `usage.cost` absent; LLM errors append
  `(url: ...)` via `security.MaskURLSecrets`. Non-2xx → `*llm.HTTPError` (`StatusCode`, `RetryAfter`);
  retry = backoff (30 s cap) + 0..20% jitter, larger `RetryAfter` wins, total cap 120 s; transient
  heuristic extended (ctx errors excluded). Preset `opencode-go` (base
  `https://opencode.ai/inference/go/openai/v1`, default `kimi-k3`) declares `KeyEnv: OPENCODE_API_KEY`;
  `providers.Load` keeps `Provider.APIKey` explicit-only.
- MCP: `<settingsDir>/mcp.json` (stdio: command/args/env/cwd/timeout); config/server errors are localized
  warnings (`Runtime.Warnings` → stderr), ARES continues without/with other servers; tools
  `mcp_<server>_<tool>` all roles; closed in `Runtime.Close`.
- Commits: never commit secrets, `.env*`, `agents.json`, `roles.json`, `data/` (`.gitignore`: `.env`,
  `.env.*`, `agents.json`); honest messages. New env vars in `readme.md`/docs and `.env.example`.

## Repository map
- `cmd/ares` — entry point (imports `_ "ares/integrations"`); `integrations` — registry (`integrations/README.md`).
- `internal/cli` — `run`, `rpc`, `web`, `doctor`, `setup*`, `roles`, `projects`, `sessions`, `favorites`, `trial`.
- `internal/app` — runtime assembly, `PrepareRun`, `Runtime.PersistSettings`; `internal/interfaces/tui` — line/fullscreen TUI;
  `internal/interfaces/web` — SPA + HTTP API; `internal/term` — terminal/raw mode/keys.
- `internal/storage` — session/project/task/favorite/usage storage; `internal/settings` — SQLite store;
  `internal/config` — env/DB config; `internal/providers` — presets (+`presets_extra.json`) + `models.json`; `internal/roles` — roles/prompts.
- `internal/agent` — agent loop/system (tools, delegation, queues, retries, compaction, branches); `internal/tools` —
  registry + built-ins; `internal/skills`, `internal/prompttpl`, `internal/knowledge`; `internal/mcp` — stdio client (`mcp.json`).
- `internal/selfupdate`, `internal/buildinfo`, `internal/security`, `internal/fsutil`, `internal/updater`,
  `internal/gobin`, `internal/sdk`, `internal/srcfetch`, `internal/evolve` — infrastructure/Go SDK/self-update.
- `internal/trial` — trial build/start/rollback + Accept/Rework/Cleanup; `internal/restart` — `Launch` + `ARES_OPEN_SESSION`;
  `internal/i18n` — en/ru catalogs; `scripts` — `build.ps1`, `release.ps1`; `.github/workflows/release.yml` — tag release.
- `docs` — user guide (ru/en) + developer reference (en); `readme.md` — bilingual overview; `changelog.md` — bilingual history.

## Documentation rules and i18n
- Every change adds a bilingual `changelog.md` entry (newest top, RU+EN).
- `docs/`: `docs/ru/*.md` + `docs/en/*.md` in sync; English dev reference (`architecture.md`,
  `agent.md`, `testing.md`), index `docs/README.md`.
- `readme.md`: concise bilingual overview (features, quick start, commands, env vars, Pi attribution);
  `AGENTS.md`: rules/decisions only, English, < 32 KiB.
- Behavior changes update matching docs (RU+EN user docs, EN dev docs), key `readme.md` and `AGENTS.md`
  when rules change; workers update docs, reviewer verifies.

## Testing rules
- `go test ./...` stays offline: `httptest`/temp dirs/local git/go, no network; fake LLMs, deterministic
  fixtures. No `-race` on Windows (no cgo). CI on ubuntu also runs `gofmt -l .` and `test-race`
  (`CGO_ENABLED=1`); `.gitattributes`: `*.go text eol=lf`.

## Releases
- Versions = annotated tags `v0.0.0.N` on `main`; `scripts/release.ps1 [-Version x.y.z.w] [-Remote r]
  [-DryRun]` takes the next 4-part version from existing `v*` tags, tags and pushes.
- `.github/workflows/ci.yml`: ubuntu+windows `build`/`vet`/`test`; ubuntu also `gofmt -l .` and `test-race`
  (push `main`/`evolution/**`, manual). Tag `v*` → `release.yml`: tests, matrix
  windows/linux/macos (`CGO_ENABLED=0`, `-trimpath`, provenance ldflags), assets
  `ares-<tag>-<goos>-<goarch>[.exe]` + `checksums.txt`.
- Build provenance (`internal/buildinfo` `Repository`/`Upstream`/`Version`/`Commit` via `-ldflags -X`,
  fallbacks env `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`, git remotes, `git describe`, short HEAD; non-GitHub
  remotes → empty Repository): docs/en/architecture.md.
