# AGENTS.md

Key rules, invariants and decisions only. Detailed reference lives in `docs/`:
- Index: [docs/README.md](docs/README.md)
- Developer reference (English): [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) · [testing](docs/en/testing.md)
- User guide (RU + EN): `docs/ru/*.md`, `docs/en/*.md`

## Project essence
ARES (Russian: АРЭС, Автономная рекурсивная эволюционирующая система = Autonomous Recursive Evolving
System; used in all Russian texts/prompts) is a self-evolving agent assistant for work tasks (email,
trackers such as Redmine, Git/SVN analysis, workspace files, portable knowledge, agent-written
integrations, full self-update autopilot). Interfaces: headless `run`, line/fullscreen TUI, local web UI,
JSONL `rpc`, plus `doctor`, `setup*`, `roles`, `projects`, `sessions`, `favorites`, `trial`. Based on Pi
(https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.), rewritten from scratch in Go (no Pi
code). Config format/UX follows OpenCode (https://opencode.ai, MIT: `agents.<id>` map, `mode`,
`provider/model#variant`, system prompt, `hidden`/`disabled`, `default_agent`, `build`/`plan` agents),
written from scratch (no OpenCode code). ARES is MIT-licensed (`LICENSE`); `readme.md` keeps honest Pi +
OpenCode attribution in both languages (what is ported/inspired and what is not).

## Hard invariants
- Portable single Go binary: no cgo, no runtime dependencies/services/DLLs on the user machine.
- Only third-party Go module: `modernc.org/sqlite` (pure Go) and its indirect deps in `go.mod`/`go.sum`;
  everything else is the standard library. Modules are fetched at build time, never at runtime.
- Go 1.27 (`go.mod`); on this machine Go lives in `C:\Program Files\Go\bin` (not always in PATH):
  `$env:Path = "C:\Program Files\Go\bin;$env:Path"`.
- Secrets never printed: `security.Redact` masks env `*_API_KEY` (≥4 chars), `*_TOKEN` (≥12 chars with a
  letter) and `RegisterSecret` values (stored keys, `KeyEnv`/`api_key_env`, secret `mcp.json` env);
  `MaskURL`/`MaskURLs` hide URL userinfo in output/errors/events/logs/docs examples
  (`shell_exec`/`self_log`/`self_diff` use `Redact(MaskURLs(...))`); `MaskURLSecrets` also masks secret
  query params (`key`, `token`, ...) and runs `Redact` (LLM error URLs).
- Path guards can't be disabled by config: `.git`, `.env*` (any basename starting `.env`), `node_modules`,
  `data` as first segment, actual `dataDir`/`knowledgeDir` are write-protected; symlink/junction escapes
  are denied via component-wise real-path resolution (`os.Readlink`, not just `filepath.EvalSymlinks` on
  Windows). Reading is allowed.
- i18n: `ARES_LANG` = `en` (default) | `ru`; user-facing strings (CLI, TUI, wizard, web UI/API errors,
  doctor, setup-go, headless events, role prompts) are localized with en/ru key parity. Tool
  descriptions/JSON schemas may stay English.
- `delegate` is reserved and controlled by `can_delegate`/`delegate_to`/`max_delegation_depth`, never
  listed in a role's `tools`; role tool matrix enforced in code (see [agent.md](docs/en/agent.md)).
- `self_*` mutating tools (`self_write/checks/commit/reset/branch/push/merge/trial`, `self_config`) plus
  `go_sdk`, `evolution_setup`, `knowledge_write`, `delegate`, `ask_user` are `ExecutionMode: "sequential"`;
  read-only `self_list/read/log/diff` and other `knowledge_*` stay parallel.
- `shell_exec` non-zero exit/timeout is a tool error (`Error: exit code: ...`, `isError: true`);
  `length`/`max_tokens` finish with tool calls never executes tools: paired failed `role:"tool"` results
  (`Error: tool call not executed ...`), 3 consecutive → `agent.lengthToolLoop`; invalid Anthropic partial
  JSON stays raw (never `{}`).
- No live network model catalog (bundled static presets + `models.json`) or plugins (deferred). MCP stdio via `<settingsDir>/mcp.json`: tools
  `mcp_<server>_<tool>` all roles, except explicit `tools` in `agents.json` = strict allowlist (listed
  builtins + exact `mcp_*` + `mcp_<prefix>*`).

## Commands
- Checks: `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt -w .` (no network in tests).
- Main: `ares` or `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]
  [--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]`; `ares web [--port <n>] [--host <h>]
  [--tools <list>] [--session-dir <dir>] [--models <list>]`; `ares run "<task>" [--session <id> | --continue |
  --fork <id> | --no-session] [--name <title>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic]
  [--task-file <path>] [--project <name>]... [--mode text|json] [--tools <list>] [--session-dir <dir>]
  [--models <list>]`; `ares rpc [--tools <list>] [--session-dir <dir>] [--models <list>]`;
  `ares doctor [--json]`; `ares setup [--provider ...] [--yes]`; `ares setup-go`/`setup-src`; `ares roles [--json]`;
  `ares projects add|list|show|remove`; `ares sessions list|show|attach|detach`; `ares favorites
  add|remove|list`; `ares trial status|build|start|rollback`; `ares update [--check] [--yes]`;
  `ares version` / `--version`.
- Build/release scripts: `powershell -File scripts/build.ps1` → `bin/ares.exe` (version from
  `git describe --tags --always`, buildinfo ldflags); `scripts/release.ps1` tags next `v0.0.0.N` and pushes
  it (tag push triggers `.github/workflows/release.yml`).
- Reference: [cli-rpc](docs/en/cli-rpc.md).

## Workflow
- Agents: `orchestrator_smart` (default primary) plans/delegates with escalation; `orchestrator` delegates
  to `worker`/`reviewer` only; `build` edits code and runs checks (prompt carries safety/evolution rules);
  `plan` is read-only; subagents `worker`/`worker-very-smart` edit and check; `reviewer` is read-only.
  Only workers and `build` edit ARES code.
- A task is not done without explicit reviewer acceptance; reviewer findings are fixed in rounds
  (worker → reviewer, up to 2 rounds → escalate to `worker-very-smart`, up to 2 rounds → otherwise report
  exact file/line, blocking finding and reason to the user). Round limits live in orchestrator prompts.
- One feature = one branch `evolution/<short-feature-name>` (no timestamp; `self_branch create` requires
  `name`, adds `evolution/` prefix). Direct commits to `main`/`master` and `self_push` of `main`/`master`
  are forbidden in code — use `self_merge` for main/master.
- Loop: `self_branch` → `self_write` → `self_checks` → `self_commit`; never commit broken code (red checks
  → fix or `self_reset`).
- Finalization only after explicit reviewer acceptance, green checks and explicit user consent/request:
  `self_push({target, branch})` → `self_merge({branch, push_target})`. `self_merge` switches to `into`
  (default `main`, else `master`), runs `merge --no-ff --no-commit`, runs `go build/vet/test` on the merged
  tree before the merge commit and push; on conflict or red checks it aborts (`merge --abort`, fallback
  `reset --hard HEAD`), restores the original branch and does not push; an already-merged branch creates no
  commit and skips checks; push failure reports the local merge; default: no push/merge without
  consent.
- After a merge, rebuild the production binary with `scripts/build.ps1`; version = annotated
  tag `v0.0.0.N` on `main` (started at `v0.0.0.1`).
- Trial (`self_trial`, CLI `ares trial status|build|start|rollback`, `trial_ui.go`): `build`/`start` record
  `SessionID`; state fields `session_id`, `accepted_at`, `reworked_at`, phases
  `none|built|running|failed|rolled_back|accepted|reworked` (`trial.Format`). `trial.Accept`: idempotent
  for `accepted`; needs `built`/`running`; `no_branch` (empty/main/master) → clean tree (if repo) +
  `acceptChecks` (`go build/vet/test ./...`); else git repo+main/master+clean tree, `checkout main`,
  `merge --no-ff --no-commit` → `acceptChecks` → `commit` (red/cancel/merge fail: fresh-ctx rollback
  `reset --hard <oldMainSHA>` + original branch, no push/build); `already_merged` runs checks before
  build/push (red → no build/push, local main kept); rebuild `bin/ares(.exe)` via `bin/ares.new` +
  `--version` + `updater.ReplaceFile` (old intact until verified); remote: push branch then main (`push`
  fail keeps local merge; main fail notes `local_merge_kept`); errors include `checks`.
  `trial.Rework`: never kills own PID, keeps session/branch, removes trial binary unless running from it
  or PID alive (`trial_kept`); `trial.Cleanup` at production TUI start removes trial binary/state only
  for finished phases `accepted`/`reworked`/`rolled_back`/`failed`. Smooth restart (`internal/restart`
  `Request`/`Launch`): Windows child same console/stdio/dir/env, Unix `syscall.Exec`; TUI
  `RequestRestart`/`ConsumeRestart`; `runTUI` runs `startupCleanup`, then pending restart after exit
  (error → `cli.error.restart`, exit 1). `ARES_OPEN_SESSION` opens that primary-capable session at
  TUI startup (`autoTitle=false`, no extra empty session; invalid/foreign/subagent ignored). Trial UI:
  `built`/`running` startup choice (fullscreen select / line `[1] accept [2] test [3] rework`, Esc/empty =
  Test, deferred only by an open dialog): Accept → background `trial.Accept` (`trialBusy`/`pollTrialAccept`,
  UI live, turns blocked; exit cancels + waits rollback ≤15 s) + restart into production; Test → hint;
  Rework → `trial.Rework` + restart (state `session_id`, fallback current); errors stay, line prompt not
  reopened. New trial build after a turn (`phase built`, `BuiltAt` after TUI start) offers restart into
  trial with current session (fullscreen confirm, No/Esc remembered; line notice). `/evolution`: release →
  new "ARES evolution" primary session (clear transcript, switch, autoTitle false); trial → recorded
  primary-capable session else `tui.evolution.noSession`; busy during a turn.
- Rebuild readiness: sources in `~/.ares/src` (`ARES_SRC_DIR`), Go SDK in `~/.ares/go` (`ARES_GO_SDK_DIR`
  → `ARES_HOME` → `~/.ares`), version ≥ `go` directive in `go.mod`. First evolution request checks
  `evolution_setup` status; download missing pieces only after explicit user consent. New root is picked
  up on the next agent turn (`AgentSystem.Run` upgrades a non-repo RootDir and resets cached prompt lines;
  explicit repo root is never replaced); trial-UI hints and update checks read `rt.RootDir` → new sources
  only after ARES restart.
- Details: [evolution](docs/en/evolution.md) · [architecture](docs/en/architecture.md).

## Key decisions and invariants
- Settings: SQLite `<settingsDir>/ares.db` (`~/.ares/ares.db`; `ARES_HOME` overrides settings dir;
  `busy_timeout(5000)` + `journal_mode(WAL)`, side files `ares.db-wal`/`-shm`), tables
  `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)` and `provider_keys(id, provider, name, key_enc,
  hint, active, created_at, updated_at, UNIQUE(provider, name))`. Precedence: process env > DB > legacy
  `.env` (imported once into an empty DB with no `provider_keys`, then ignored). `ares setup`/TUI menu
  write the same keys and apply live for roles without overrides.
- API keys: named per provider, encrypted and machine-bound in `provider_keys` (`security.
  ProtectSecret`/`UnprotectSecret`: Windows DPAPI machine scope `dpapi:`; elsewhere AES-256-GCM from
  `machine-id` `v1:`, empty id fails closed); a copied `ares.db` fails to decrypt elsewhere
  (`settings.keys.decryptFailed`); hints only (`…last4`), secrets never in UI/logs/responses; decrypted
  stored keys, `KeyEnv`/`api_key_env` keys and secret `mcp.json` env values are registered with
  `security.RegisterSecret` for `Redact`/`RedactAny`. Runtime precedence (`app.providerKeyResolver` in
  `New`/`PersistSettings`/`RefreshProviderKeys`): explicit env `AI_API_KEY`/`ARES_API_KEY` (role
  `ARES_<ROLE>_API_KEY`/`api_key_env`) wins everywhere; else active stored key of the endpoint bucket
  (`providerKeyID`: matched preset via `providers.MatchIn` or `custom`; roles use their own bucket) >
  preset `KeyEnvList()` (`KeyEnv`, then `KeyEnvs`: `OPENCODE_API_KEY`, `OPENAI_API_KEY`/`GEMINI_API_KEY`/`GOOGLE_API_KEY`, ...; matched presets only) > inherited global key; stored keys never
  copied into env/`settings`. Legacy DB rows `AI_API_KEY`/`ARES_API_KEY` are migrated once on startup
  (`default`, active) and removed; `setup.importLegacyDotEnv` skips legacy `.env` when `provider_keys` has
  rows. `/settings` → API keys, the wizard/model/logout/`ares setup` and web `api_key` write or clear the
  `default` key of the final endpoint bucket (best-effort rollback, not one DB transaction; reads
  never create `ares.db`); `has_api_key` (`ares doctor`/`GET /api/settings`) checks explicit env, stored
  keys (presence, no decrypt) or matched `KeyEnv`/`KeyEnvs`. Details: config.md.
- Agent config: `agents.json` (lookup: `ARES_AGENTS_FILE` must exist, relative to settingsDir →
  `<settingsDir>/agents.json` → `<dataDir>/agents.json`) — strict JSON: `default_agent` (default
  `orchestrator_smart`), `agents.<id>` with `description`, `mode` (`primary`|`subagent`|`all`, default
  `primary` for new custom), `model` (`"preset/model#effort"` or `{preset, model, thinking}`; preset via
  `providers.Load` + `models.json`; explicit `thinking`/`provider`/`base_url` override — explicit
  `provider` without `base_url` clears the preset base URL, explicit `base_url` wins), `system`, `tools`
  (`"*"` or list; explicit list = strict allowlist for non-builtin: `mcp_*`/`mcp_<prefix>*` only),
  `can_delegate`, `delegate_to`, `max_steps` (alias `steps`; `0` = unlimited, default `ARES_MAX_STEPS` = 0,
  negative rejected), `provider`, `base_url`, `api_key_env`, `hidden`, `disabled`. Builtin agents (order):
  `orchestrator_smart` (default primary; delegates worker/reviewer/worker-very-smart; escalation prompt),
  `orchestrator` (primary; worker/reviewer only; simple prompt), `build` (primary; workerTools; no
  delegate), `plan` (primary; read-only reviewerTools; no delegate), `worker`, `reviewer`,
  `worker-very-smart` (subagent). Precedence: per-role env `ARES_<ROLE>_*` (e.g.
  `ARES_ORCHESTRATOR_SMART_MODEL`; generic uppercase for custom names) > `agents.json` > legacy `roles.json`
  > global env/DB > defaults. With `agents.json`: builtins + file agents, `disabled: true` removes an agent,
  legacy `roles.json` may override fields not set explicitly in `agents.json` (per-field `env` >
  `agents.json` > `roles.json` > builtin; `replace_defaults` ignored); without it legacy `roles.json`
  semantics incl. `replace_defaults` stay. Validation: custom agent needs non-empty `system` + `tools`,
  ids without whitespace/`/`, `default_agent` must be an existing non-disabled/non-hidden `primary`|`all`,
  `delegate_to` targets existing non-disabled `subagent`|`all` (default: all other non-hidden
  subagent-capable agents); `PrimaryAgents()` = ordered non-hidden `primary`/`all`; `hidden` hides from
  pickers/default delegation but stays callable/delegable by name. Primary-capable sessions:
  `IsPrimaryRole(name)` (exists, mode `primary`|`all`; hidden allowed, subagent-only false) — every
  primary-session check (`PrepareRun`, CLI, RPC, TUI `/sessions`/import, web) accepts them under their own
  saved role/config/model/prompt; legacy `orchestrator` sessions stay the simple orchestrator;
  storage/import default `orchestrator` remains valid; new sessions use `rt.Primary` (`orchestrator_smart`).
  `ares roles [--json]` shows `mode` (+ `hidden`). Details: [agent.md](docs/en/agent.md) ·
  [config.md](docs/en/config.md).
- `self_config` (all 7 builtin agents via `readTools`; sequential): actions `get`, `validate`, `apply`;
  `config` = full strict `agents.json` (validated via `roles.ValidateAgentsContent` with builtin +
  legacy `roles.json` merge) and/or `settings` = 13 allowed keys (`ARES_PROVIDER`, `ARES_MODEL`,
  `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`,
  `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`,
  `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION`). `get` returns `agents_file{path, exists, content,
  content_masked}`, effective agents/settings, `warnings`; URL userinfo in `content` is masked
  recursively (valid JSON; `content_masked: true` + warning); never secrets. `validate`/`apply` run
  schema + settings validation and a live model probe (real chat per distinct effective `(provider,
  base_url, model, API key)`, timeout min(LLMTimeout, 60 s); errors/URLs sanitized with
  `Redact`+`MaskURLs`; schema errors or missing/invalid `ARES_AGENTS_FILE` → `ok:false` before any
  probe, no network). `apply` writes canonical `agents.json` (`roles.WriteAgentsContent`, 2-space,
  atomic) / `PersistSettings` only when ok, reloads, returns note "changes take effect from the next
  turn"; before the first mutation it creates neither `agents.json` nor `ares.db`; failures after it roll
  back best-effort. `plan`/`reviewer` may only `get`/`validate`; API keys NOT managed.
- Session-level overrides: latest `model_change`/`thinking_level_change` on the active branch override
  provider/model/base URL/effort in `AgentSystem`; empty fields keep role values, empty
  `thinking_level_change` clears effort; branch-local; subagents don't inherit overrides.
- Context window: effective window = provider model list (`GET <base>/models`; OpenAI-compatible
  `/models`, Anthropic `/v1/models`; fields `context_length`/`context_window`/`max_context_length`/
  `max_model_len`/`max_input_tokens`/`input_token_limit`, OpenRouter `top_provider.context_length`) >
  explicit `ARES_CONTEXT_WINDOW` (`Config.ContextWindowExplicit`) > model catalog window (preset
  `ModelInfo.Context` + `models.json` `context`/`contextWindow`/`context_window`/`contextLength`/
  `context_length`; `providers.ModelContextWindow`, no network) > 128000;
  `models.json` also sets runtime LLM options (`headers`, `keyEnvs`, `maxTokensField`,
  `disableReasoningEffort`, `bearerAuth`, `promptCaching`, model `maxTokens`/`noReasoningEffort`/
  `thinkingLevelMap`/`cost`): `providers.ResolveModelRuntimeSettings` in `AgentSystem.buildLLM`.
  `llm.DetectModelContextWindow` caches per `provider|endpoint|model` (positive 12 h, negative 5 min),
  `CachedModelContextWindow` is cache-only for TUI; `ARES_MODEL_CONTEXT_DETECT` (default on;
  `0`/`false`/`off`/`no` disables provider detection only; lookup skipped for `LLMFactory`/ephemeral runs);
  auto-compaction threshold `window - CompactReserve`.
- "provider/model" strings (TUI header, agent dialog Shift+Tab, session details, CLI banner) show the preset
  id by `(api, baseURL)` (`providers.Ref`: `deepseek/deepseek-flash`), else the API type.
- Recording a `model_change` (TUI `/model`, RPC `set_model`, web `POST /api/settings`, line `/model`)
  uses the resolved primary-role config (`Roles.PrimaryRole()`: provider/base URL incl. default base URL
  and role env/`agents.json`/`roles.json`, else `Config`); the `/settings` "Provider connection" wizard
  records its values.
- TUI/web provider menus use presets + `models.json` (overrides built-ins, new providers sorted before
  `custom`, validation/fallback to presets, interpolated `apiKey` never shown; `custom`/empty base URL
  never picked in web; `persistModelPreset` refuses them).
- Workspace resolution: explicit runtime workspace (`--workspace`/`ARES_WORKSPACE`) → saved session
  `EffectiveWorkspaces` (explicit workspaces → linked named workspace paths → effective project paths:
  session `projects` + task projects) → fallback: first `--project` path → cwd. All roots go into
  `ToolContext.WorkspaceDirs`; guards apply to every root.
- Projects/tasks are created only by users via CLI/UI; agents attach/detach projects and set task status
  via `task_set_projects`/`task_set_status` (`orchestrator_smart`/`orchestrator`/`build`/workers only;
  read-only in code — `isReadOnlyRole`: `task_set_*`, `go_sdk`/`evolution_setup` `install`, `self_config`
  `apply` denied — for `plan`/`reviewer`). `self_branch` create/switch denied for
  `orchestrator_smart`/`orchestrator`/`plan`/`reviewer` (only `current`/`list`); `shell_exec`/`self_checks`
  stay prompt-governed.
- Project/workspace registries (`projects.json`, `workspaces.json`): a session links several projects
  (`Session.Projects`, legacy `project` mirrors the first) and named workspaces (`Session.WorkspaceNames`);
  TUI `/settings` manages both (add/edit/rename/archive/restore, no delete); archived entries resolve for
  existing links, hidden from pickers, rejected for new links (`storage.project.archived`/
  `storage.workspace.archived`); rename updates references; remove refused when in use
  (`storage.project.inUse`/`storage.workspace.inUse`).
- Sessions: JSONL entry tree (`id`/`parent_id`, active branch `leaf_id`), `model_change`/
  `thinking_level_change`/`session_info` are branch nodes ignored by the model projection; compactions and
  `branch_summary` project into LLM history; import/export JSONL; `/sessions` (`new`/`import`/`<id>`),
  `/session` (name/project/workspace/task/clone/fork/compact/export/copy; /copy → /session copy);
  primary-session checks accept any `IsPrimaryRole` session under its saved role. TUI has 14 built-in
  commands: /help /sessions /session /detail /tree /project /workspace /knowledge /model /thinking /agent
  /evolution /settings /quit. `/detail` (also `Alt+D`; line prints text) shows usage (tokens/cache, times,
  cost, models; subagents included); allowed during a turn or pending `ask_user`. `/evolution` starts an
  ARES evolution session (release) or opens the recorded evolution session in a trial build. `/agent` (or
  fullscreen `Shift+Tab`, CSI Z / kitty `9;2u` / modifyOtherKeys `27;2;9~`) switches the session agent
  (`Session.Role`, primary-capable only, persisted); its Agent settings edit per-agent `model`/`thinking`
  in `agents.json` (`roles.SetAgentModel`/`ResetAgentModel`, reload via `PersistSettings(nil, nil)` with
  file rollback; creates `<settingsDir>/agents.json` if absent). Old moved names print `/%s was moved:
  use %s`; reserved against prompt templates.
- Cross-process storage: public mutating `Store` methods take, after `s.mu`, an OS lock
  `<dataDir>/locks/storage.lock` (`LockFileEx`/`flock` via stdlib `syscall`; 30 s wait →
  `storage.lockTimeout`; lock files never deleted); reads take no OS lock and create no files (order
  `s.mu` → `storage.lock`, never nested). `AgentSystem.Run` (non-ephemeral) takes non-blocking
  `Store.AcquireSessionTurnLock(id)` on `<dataDir>/locks/turns/<id>.lock` before `startSessionActivity`
  (busy → `storage.sessionBusy`, no activity/`LeafID` overwrite), releases last (OS frees on process
  death); subagents lock child ids, `--no-session` none; `.activity.json` is UI info only.
  `appendJSONLine`/`fsutil.WriteFileAtomic` `Sync()` before close/rename (tmp removed on error); JSONL
  reads via `forEachLine` (no 32 MiB cap).
- Parallel sessions (fullscreen TUI, `parallel.go`): per-session runtime `runs map[string]*sessionRuntime`;
  events/results via `sessionEvent`/`sessionDone` with `sid`; background turns continue across switches
  (live blocks/stream/queue in runtime; screen/status unaffected; queues/steers active session only); only
  `/sessions`/`/detail` run while `a.running`; footer badges `● N running`/`? M waiting` (RU) and picker
  markers (`? ` wins); Esc/Ctrl+C cancel active only; `/quit` (idle active), Ctrl+D/EOF cancel all; post-turn
  trial offer active turn only; line mode sequential.
- Agent questions (`ask_user`; `ToolContext.AskUser`/`RunOptions.AskUser`; primary only
  `orchestrator_smart`/`orchestrator`/`build`/`plan`; sequential; required `question`, optional
  `options[{label, description?}]` ≤20): fullscreen TUI sets a per-turn callback (`question.go`); nil
  (line/run/RPC/web/subagents) → localized "no interactive user" error; trimmed answer is the tool result
  in the same turn; repeated allowed. Fullscreen: block, status hint, bell, footer badge, `/sessions` `? `
  marker; while awaiting only `/sessions`/`/detail` run; any other non-empty non-builtin input is the answer
  (bypasses queue/steer); state per runtime across switches; options open a select dialog (options +
  `✎ Custom answer…`; Enter → label, Ctrl+E → prefilled input, custom/Esc → typing); Esc/Ctrl+C cancel
  active only; Ctrl+D/EOF (`/quit` idle) unblock callbacks.
- Session switcher (`Alt+S`, fullscreen, `switcher.go`; ignored in dialogs; works while a turn runs or
  awaits `ask_user`): primary-capable sessions ordered waiting (`? `) → running (`● `) → rest, `UpdatedAt`
  desc (tie id), current marked `current`/«текущая»; scope default = current project (shared name,
  case-insensitive) else folder (effective workspaces or `rt.Workspace`, equal/nested; no roots → all);
  `Ctrl+F` toggles scope current ↔ all (clears filter, selects current else first); hint `Enter — switch ·
  Ctrl+F — scope · type — search · Esc — close`; Enter switches (background turns/questions kept), Esc
  closes. Other `selectDialog`s: `Ctrl+F` clears filter, enters search (`tui.dlg.hint.search`);
  `/sessions` picker and `<id>` suggestions share order/markers; line mode has none of this.
- Web UI (loopback `127.0.0.1:5887`): loopback bind requires loopback `Host` (DNS rebinding); `Origin` if
  set must equal `http(s)://<Host>`; non-loopback bind or `ARES_WEB_TOKEN` (auto random hex) requires Bearer
  on `/api/*` (constant-time; static open; warn + `?token=` URL). Embed-only assets, security headers, 405
  `Allow`, 1 MB body; SSE, settings, rename/search. Details: docs/en/web.md.
- Self-update from GitHub releases: TUI startup offer (fullscreen confirm, line prompt/notice; off via
  `ARES_UPDATE_CHECK=0|false|off|no`) and `ares update [--check] [--yes]`; cache
  `<settingsDir>/update-check.json` (TTL 12h, `skipped_tag`), `ARES_UPDATE_API_URL` API base; asset
  downloaded only after sha256 check against `checksums.txt`; restart required after replacing the binary;
  git `self_*` evolution unchanged.
- LLM requests: `User-Agent: ares/<version>` (no leading `v`; empty → `ares/dev`) and stable
  `x-opencode-session: ses_<sessionID>` per conversation (compaction/branch summaries too; subagents
  `ses_<childID>`; `--no-session` one random `ses_...` per run). OpenAI-compatible roles send
  `max_tokens`/`max_completion_tokens` (16384 default, clamped by model `maxTokens`; explicit
  `ARES_MAX_TOKENS` wins); Anthropic `max_tokens` via `anthropicTokenPlan` (answer reserve, clamp, thinking
  off if no room); Anthropic prompt caching (`cache_control`, ≤3 markers) only for `api.anthropic.com`
  unless `promptCaching`; local `CostUSD` from model `cost` when provider `usage.cost` is absent; LLM
  errors append `(url: ...)` via `security.MaskURLSecrets` (final URL after redirects). Preset
  `opencode-go` (base `https://opencode.ai/inference/go/openai/v1`, default `kimi-k3`) declares
  `KeyEnv: OPENCODE_API_KEY`; `providers.Load` keeps `Provider.APIKey` explicit-only; keys resolved by
  `app.providerKeyResolver` (explicit env > active stored key > matched preset `KeyEnvList()`; never copied
  into env/`settings`). Details: config.md.
- MCP: `<settingsDir>/mcp.json` (stdio: command/args/env/cwd/timeout); config/server errors are localized
  startup warnings (`Runtime.Warnings` → stderr), ARES continues without MCP or with other servers; tools
  `mcp_<server>_<tool>` all roles (except strict explicit `tools`); children closed in `Runtime.Close`.
  [MCP guide](docs/en/mcp.md).
- Commits: never commit secrets, `.env*`, `agents.json`, `roles.json`, `data/` (`.gitignore` covers `.env`,
  `.env.*`, `agents.json`); honest messages. New env vars must be documented in `readme.md`/docs and
  `.env.example` (owned by maintainers).

## Repository map
- `cmd/ares` — entry point (imports `_ "ares/integrations"`).
- `internal/cli` — `run`, `rpc`, `web`, `doctor`, `setup*`, `roles`, `projects`, `sessions`, `favorites`, `trial`.
- `internal/app` — runtime assembly, `PrepareRun`, `Runtime.PersistSettings`.
- `internal/interfaces/tui` — line/fullscreen TUI (terminal, editor, suggest/@file, shell `!`, dialogs, menus).
- `internal/interfaces/web` — embedded web SPA + HTTP API.
- `internal/term` — terminal detection/raw mode/key decoder (demand-driven).
- `internal/storage` — session/project/task/favorite/usage file storage.
- `internal/settings` — SQLite settings store; `internal/config` — env/DB config loading.
- `internal/providers` — provider presets (+`presets_extra.json`) + `models.json`; `internal/roles` — role config/prompts.
- `internal/agent` — agent loop/system (tools, delegation, queues, retries, compaction, branches).
- `internal/tools` — tool registry + built-in tools; `internal/skills`, `internal/prompttpl`, `internal/knowledge`.
- `internal/mcp` — MCP stdio client (`mcp.json`, `Manager`, tools `mcp_<server>_<tool>`; [MCP guide](docs/en/mcp.md)).
- `internal/selfupdate`, `internal/buildinfo`, `internal/security`, `internal/fsutil` — infrastructure.
- `internal/updater` — binary self-update from GitHub releases (check/cache/download-verify/replace).
- `internal/gobin`, `internal/sdk`, `internal/srcfetch`, `internal/evolve` — Go SDK/sources/rebuild readiness.
- `internal/trial` — trial binary build/start/rollback + core Accept/Rework/Cleanup; `internal/restart` —
  smooth restart `Launch` + `ARES_OPEN_SESSION`; `internal/i18n` — en/ru catalogs.
- `integrations` — integration contract/registry (`integrations/README.md`).
- `scripts` — `build.ps1`, `release.ps1`; `.github/workflows/release.yml` — tag release pipeline.
- `docs` — user guide (ru/en) and developer reference (en); `readme.md` — concise bilingual overview;
  `changelog.md` — bilingual change history. File-by-file layout: see architecture.

## Documentation rules and i18n
- Every change adds a bilingual `changelog.md` entry (newest top, RU + EN).
- `docs/`: user guide `docs/ru/*.md` + `docs/en/*.md` (in sync), English-only developer reference
  (`architecture.md`, `agent.md`, `testing.md`), index `docs/README.md`.
- `readme.md`: concise bilingual overview (features, quick start, commands, key env vars, honest Pi
  attribution, docs links). `AGENTS.md`: rules/decisions only, English, under the 32 KiB budget.
- Behavior changes: update the matching docs page (RU + EN user docs, EN developer docs), key `readme.md`
  info, and `AGENTS.md` only when rules change; workers update docs, reviewer verifies; no drift.

## Testing rules
- `go test ./...` must stay offline: `httptest`/temp dirs/local git/go, no network; fake LLMs and
  deterministic fixtures (fake clocks for time-based behavior).
- Do not run `-race` on Windows (no cgo). Keep tests small and focused; verify real behavior of the
  changed package.
- Full test inventory and scenarios: [docs/en/testing.md](docs/en/testing.md).

## Releases
- Versions are annotated tags `v0.0.0.N` on `main`; `scripts/release.ps1 [-Version x.y.z.w] [-Remote r]
  [-DryRun]` computes the next 4-part version from existing `v*` tags, creates the tag and pushes it.
- `.github/workflows/ci.yml`: `build`/`vet`/`test` on ubuntu+windows (push `main`/`evolution/**`, manual).
- Pushing a `v*` tag runs `.github/workflows/release.yml`: test job on ubuntu, build matrix
  windows/linux/macos (`CGO_ENABLED=0`, `-trimpath`, provenance ldflags), GitHub Release with binaries
  `ares-<tag>-<goos>-<goarch>[.exe]` and `checksums.txt` (sha256). GitHub Actions must be enabled.
- Build provenance: `internal/buildinfo` `Repository`/`Upstream`/`Version`/`Commit` via `-ldflags -X`
  (fallbacks: env `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`, git remotes, `git describe --tags --always`,
  short HEAD); non-GitHub remotes leave Repository empty. Details: [architecture](docs/en/architecture.md).
