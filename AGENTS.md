# AGENTS.md

Key rules, invariants and decisions only. Detailed reference lives in `docs/`:
- Index: [docs/README.md](docs/README.md)
- Developer reference (English): [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) · [testing](docs/en/testing.md)
- User guide (RU + EN): `docs/ru/*.md`, `docs/en/*.md`

## Project essence
ARES (Russian: АРЭС, Автономная рекурсивная эволюционирующая система = Autonomous Recursive Evolving
System; used in all Russian texts/prompts) is a self-evolving agent assistant for work
tasks (email, trackers such as Redmine, Git/SVN source analysis, workspace files, portable knowledge,
agent-written integrations, full self-update autopilot). Interfaces: headless `run`, line/fullscreen TUI,
local web UI, JSONL `rpc`, plus `doctor`, `setup*`, `roles`, `projects`, `sessions`, `favorites`, `trial`.
Based on Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.), reimplemented from scratch
in Go (no Pi code used). The agent configuration format/UX follows OpenCode (https://opencode.ai, MIT:
`agents.<id>` map, `mode`, `provider/model#variant`, system prompt, `hidden`/`disabled`, `default_agent`,
`build`/`plan` agents) — implemented from scratch, no OpenCode code used. ARES is MIT-licensed (`LICENSE`);
`readme.md` must keep honest Pi + OpenCode attribution in both languages (what is ported/inspired and what
is not).

## Hard invariants
- Portable single Go binary: no cgo, no runtime dependencies/services/DLLs on the user machine.
- Only third-party Go module: `modernc.org/sqlite` (pure Go) and its indirect deps in `go.mod`/`go.sum`;
  everything else is the standard library. Modules are fetched at build time, never at runtime.
- Go 1.27 (`go.mod`); on this machine Go lives in `C:\Program Files\Go\bin` (not always in PATH):
  `$env:Path = "C:\Program Files\Go\bin;$env:Path"`.
- Secrets never printed: redact with `internal/security` (`Redact`) and mask URL userinfo (`MaskURL`/
  `MaskURLs`) in output, errors, events, logs and docs examples.
- Path guards cannot be disabled by config: `.git`, `.env*` (any basename starting with `.env`),
  `node_modules`, `data` as first segment, and the actual `dataDir`/`knowledgeDir` are write-protected;
  symlink/junction escapes are denied via component-wise real-path resolution (`os.Readlink`, not just
  `filepath.EvalSymlinks` on Windows). Reading is allowed.
- i18n: `ARES_LANG` = `en` (default) | `ru`; user-facing strings (CLI, TUI, wizard, web UI/API errors,
  doctor, setup-go, headless events, role prompts) are localized with en/ru key parity. Tool descriptions
  and JSON schemas may stay English.
- `delegate` is reserved and controlled by `can_delegate`/`delegate_to`/`max_delegation_depth`, never
  listed in a role's `tools`; the role tool matrix is enforced in code (see [agent.md](docs/en/agent.md)).
- `self_*` tools (self-update, trial, `go_sdk`, `evolution_setup`, `self_config`) are `ExecutionMode: "sequential"`.
- No live model catalog or plugin system; plugins/extensions are deferred (not present). MCP stdio client
  is supported via `<settingsDir>/mcp.json` (tools `mcp_<server>_<tool>` for all roles).

## Commands
- Checks: `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt -w .` (no network in tests).
- Main: `ares` or `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]
  [--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]`; `ares web [--port <n>] [--host <h>]
  [--tools <list>] [--session-dir <dir>] [--models <list>]`; `ares run "<task>" [--session <id> | --continue |
  --fork <id> | --no-session] [--name <title>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic]
  [--task-file <path>] [--project <name>]... [--mode text|json] [--tools <list>] [--session-dir <dir>]
  [--models <list>]`; `ares rpc [--tools <list>] [--session-dir <dir>] [--models <list>]`;
  `ares doctor [--json]`;
  `ares setup [--provider ...] [--yes]`; `ares setup-go` / `ares setup-src`; `ares roles [--json]`;
  `ares projects add|list|show|remove`; `ares sessions list|show|attach|detach`; `ares favorites
  add|remove|list`; `ares trial status|build|start|rollback`; `ares update [--check] [--yes]`;
  `ares version` / `--version`.
- Build/release scripts: `powershell -File scripts/build.ps1` → `bin/ares.exe` (version from
  `git describe --tags --always`, buildinfo ldflags); `scripts/release.ps1` tags the next `v0.0.0.N` and
  pushes it (tag push triggers `.github/workflows/release.yml`).
- Reference: [cli-rpc user guide](docs/en/cli-rpc.md) · [architecture](docs/en/architecture.md).

## Workflow
- Agents: `orchestrator_smart` (default primary) plans and delegates with escalation; simple `orchestrator`
  delegates to `worker`/`reviewer` only; `build` edits code and runs checks (prompt carries the shared ARES
  safety/evolution rules); `plan` is a read-only planner; subagents `worker` / `worker-very-smart` edit
  code/files and run checks; `reviewer` is read-only and verifies. Only workers and `build` edit ARES code.
- A task is not done without explicit reviewer acceptance; reviewer findings are fixed in rounds
  (worker → reviewer, up to 2 rounds → escalate to `worker-very-smart`, up to 2 rounds → otherwise report
  exact file/line, blocking finding and reason to the user). Round limits live in orchestrator prompts.
- One feature = one evolution branch `evolution/<short-feature-name>` (no timestamp suffix; `self_branch
  create` requires `name` and adds the `evolution/` prefix when missing). Direct commits to
  `main`/`master` for evolution are forbidden.
- Loop: `self_branch` → `self_write` → `self_checks` → `self_commit`; never commit broken code (red checks
  → fix or `self_reset`).
- Finalization only after explicit reviewer acceptance, green checks and explicit user consent/request:
  `self_push({target, branch})` → `self_merge({branch, push_target})`. `self_merge` checks the branch,
  merges with `--no-ff` into `main` (or `master`), aborts on conflict; push failure reports the local
  merge (no silent rollback). Default no push/merge without user consent.
- After a merge, rebuild the production binary with `scripts/build.ps1` as requested; version = annotated
  tag `v0.0.0.N` on `main` (current line started at `v0.0.0.1`).
- Trial accept/rework/cleanup, smooth restart and `/evolution`: `self_trial` `build`/`start` records
  `SessionID`; state fields `session_id`, `accepted_at`, `reworked_at`, phases
  `none|built|running|failed|rolled_back|accepted|reworked` (`trial.Format`; CLI `ares trial`:
  `status|build|start|rollback` only). `trial.Accept(ctx, rootDir)`: idempotent for `accepted`; requires
  `built`/`running`; empty/main/master branch → note `no_branch`, git skipped, production still rebuilt;
  else requires git repo + main/master + clean tree, `git checkout main`, pushes branch to `origin` if
  remote, `git merge --no-ff -m "merge: evolution branch <branch>" <branch>`, pushes main (push-main
  failure keeps local merge, note `local_merge_kept`); already merged → note `already_merged` + re-push
  main (`pushed`/`no_remote`); rebuilds
  `bin/ares(.exe)` via `bin/ares.new` + `--version` check + `updater.ReplaceFile` (old untouched until
  verified); errors `not_trial`/`not_git`/`no_main`/`dirty`/`git`/`build`/`replace`. `trial.Rework(ctx,
  rootDir)`: never kills own PID, keeps session/branch, removes trial binary unless running from it or
  recorded PID alive (else note `trial_kept`; phase `reworked`). `trial.Cleanup(rootDir)` at production
  TUI startup: removes trial binary/state only for finished phases `accepted`/`reworked`/`rolled_back`/
  `failed`, not when running from trial exe, live PID or active `built`/`running`. Smooth restart:
  `internal/restart` `Request`/`Launch` (Windows child same console/stdio/dir/env; Unix `syscall.Exec`);
  TUI `RequestRestart`/`ConsumeRestart`; CLI `runTUI` runs `startupCleanup` before TUI and launches a
  pending restart after exit (error → `cli.error.restart`, exit 1). `ARES_OPEN_SESSION=<session id>`
  opens that primary-capable session at TUI startup (`autoTitle=false`, no extra empty session;
  invalid/foreign/subagent id ignored). Trial UI (`trial_ui.go`): `built`/`running` startup choice
  (fullscreen select / line `[1] accept [2] test [3] rework`, Esc/empty = Test, deferred only by an
  open dialog): Accept → `trial.Accept` + restart into production; Test → hint; Rework → `trial.Rework`
  + restart (state `session_id`, fallback current); errors stay, line prompt not reopened. After a turn
  a new trial build (`phase built`, `BuiltAt` after TUI start) offers restart into trial with the
  current session (fullscreen confirm, No/Esc remembered; line one-time notice). `/evolution`: release
  → new "ARES evolution" primary session (clear transcript, switch, autoTitle false); trial → open
  recorded evolution session (primary-capable only) else error `tui.evolution.noSession`; busy while a
  turn runs.
- Rebuild readiness: sources in `~/.ares/src` (`ARES_SRC_DIR`), Go SDK in `~/.ares/go` (`ARES_GO_SDK_DIR`
  → `ARES_HOME` → `~/.ares`), version ≥ `go` directive in `go.mod`. On the first evolution request check
  `evolution_setup` status; download missing pieces only after explicit user consent. The new root is
  picked up on the next agent turn (`AgentSystem.Run` upgrades a non-repo RootDir to the resolved repo
  root and resets cached prompt lines; an explicit repo root is never replaced); trial-UI hints and
  update checks read `rt.RootDir` → new sources only after ARES restart. Details: evolution.md.
- Details: [evolution user guide](docs/en/evolution.md) · [architecture](docs/en/architecture.md).

## Key decisions and invariants
- Settings: SQLite `<settingsDir>/ares.db` (`~/.ares/ares.db`; `ARES_HOME` overrides settings dir), table
  `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)` plus named provider keys `provider_keys(id,
  provider, name, key_enc, hint, active, created_at, updated_at, UNIQUE(provider, name))`. Precedence:
  process env > DB > legacy `.env` (imported once into an empty DB with no `provider_keys`, then ignored).
  `ares setup`/TUI menu write the same keys; TUI menu changes apply live for roles without overrides
  (language after restart; role override warning shown).
- API keys: named per provider, stored encrypted and machine-bound in `provider_keys` (`security.
  ProtectSecret`/`UnprotectSecret`: Windows DPAPI machine scope `dpapi:`; elsewhere AES-256-GCM from
  `machine-id` `v1:`, empty machine id fails closed); a copied `ares.db` fails to decrypt on another
  machine (`settings.keys.decryptFailed`); hints only (`…last4`), secrets never in UI/logs/responses,
  decrypted keys registered with `security.RegisterSecret` for `Redact`/`RedactAny`. Runtime precedence
  (`app.providerKeyResolver` in `New`/`PersistSettings`/`RefreshProviderKeys`): explicit env
  `AI_API_KEY`/`ARES_API_KEY` (role `ARES_<ROLE>_API_KEY`/`api_key_env`) wins everywhere; else active
  stored key of the endpoint bucket (`providerKeyID`: matched preset via `providers.MatchIn` or `custom`;
  roles resolve their own bucket) > preset `KeyEnv` (`OPENCODE_API_KEY`, matched presets only) >
  inherited global key; stored keys are never copied into env/`settings`. Legacy DB rows
  `AI_API_KEY`/`ARES_API_KEY` are migrated once on startup (`default`, active) and removed;
  `setup.importLegacyDotEnv` skips legacy `.env` when `provider_keys` has rows. `/settings` → API keys,
  the wizard/model/logout/`ares setup` and web `api_key` write or clear the `default` key of the final
  endpoint bucket (writes before `PersistSettings`, best-effort rollback, not one DB transaction; read
  paths never create `ares.db`); `has_api_key` (`ares doctor`/`GET /api/settings`) checks explicit env,
  stored keys (presence, no decrypt) or matched `KeyEnv`. Details: [config.md](docs/en/config.md)
  "API keys (named, encrypted)".
- Agent config: `agents.json` (lookup: `ARES_AGENTS_FILE` must exist, relative to settingsDir →
  `<settingsDir>/agents.json` → `<dataDir>/agents.json`) — strict JSON: `default_agent` (default
  `orchestrator_smart`), `agents.<id>` with `description`, `mode` (`primary`|`subagent`|`all`, default
  `primary` for new custom), `model` (`"preset/model#effort"` or `{preset, model, thinking}`; preset
  resolved via `providers.Load` with `models.json`; explicit `thinking`/`provider`/`base_url` override —
  explicit `provider` without `base_url` clears the preset-derived base URL so the provider default
  applies, explicit `base_url` still wins),
  `system`, `tools` (`"*"` or list, `delegate` forbidden), `can_delegate`, `delegate_to`, `max_steps`
  (alias `steps`; `0` = unlimited, default `ARES_MAX_STEPS` = 0, negative rejected), `provider`, `base_url`, `api_key_env`, `hidden`, `disabled`. Builtin agents (order):
  `orchestrator_smart` (default primary; delegates worker/reviewer/worker-very-smart; escalation prompt),
  `orchestrator` (primary; worker/reviewer only; simple prompt), `build` (primary; workerTools; no delegate),
  `plan` (primary; read-only reviewerTools; no delegate), `worker`, `reviewer`, `worker-very-smart`
  (subagent). Precedence: per-role env `ARES_<ROLE>_*` (e.g. `ARES_ORCHESTRATOR_SMART_MODEL`; generic
  uppercase for custom names) > `agents.json` > legacy `roles.json` > global env/DB > defaults. With
  `agents.json`: builtins + file agents, `disabled: true` removes an agent, legacy `roles.json` may
  override any existing agent's fields (builtin or custom from `agents.json`) only when `agents.json` did
  not set them explicitly (per-field `env` > `agents.json` > `roles.json` > builtin; `replace_defaults`
  ignored); without it legacy `roles.json` semantics incl. `replace_defaults` are kept. Validation: custom
  agent needs non-empty `system` + `tools`, ids without whitespace/`/`, `default_agent` must exist and be
  non-disabled/non-hidden `primary`|`all`, `delegate_to` targets must exist and be non-disabled
  `subagent`|`all` (default: all other non-hidden subagent-capable agents); `PrimaryAgents()` = ordered
  non-hidden `primary`/`all`; `hidden` hides from pickers/default delegation lists but stays callable
  and delegable by explicit name. Primary-capable sessions: `IsPrimaryRole(name)` (exists, mode
  `primary`|`all`; hidden allowed, subagent-only false) — every primary-session check (`PrepareRun`,
  CLI, RPC, TUI `/sessions`/import, web) accepts them and runs them under their own saved role with
  that agent's config/model/prompt; `orchestrator` legacy sessions stay the simple orchestrator;
  storage/import default `orchestrator` remains valid primary-capable; new sessions use `rt.Primary`
  (`orchestrator_smart`). `ares roles [--json]` shows `mode` (+ `hidden`). Details:
  [agent.md](docs/en/agent.md) · [config.md](docs/en/config.md).
- `self_config` tool (all 7 builtin agents via `readTools`; sequential): actions `get`, `validate`,
  `apply`; `config` = full `agents.json` document (same strict schema, validated via
  `roles.ValidateAgentsContent` with builtin + legacy `roles.json` merge) and/or `settings` = map of 13
  allowed global keys only (`ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`,
  `ARES_LANG`, `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`,
  `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`,
  `ARES_TOOL_EXECUTION`). `get` returns `agents_file{path, exists, content, content_masked}`, effective
  agents/settings, `warnings`; URL userinfo inside `content` is masked recursively (valid JSON;
  `content_masked: true` + warning; credentials in `base_url` must be re-entered on apply); never
  secrets. `validate`/`apply` run schema + settings validation AND a live model health probe (real chat
  request per distinct effective `(provider, base_url, model, API key)`; OpenAI-compatible or Anthropic
  `x-api-key`/`/v1/messages`; timeout min(LLMTimeout, 60 s); all error text/URLs sanitized with
  `security.Redact`+`MaskURLs`; schema errors or missing/invalid `ARES_AGENTS_FILE` → `ok:false` before
  any probe, no network). `apply` writes canonical `agents.json` (`roles.WriteAgentsContent`; 2-space JSON,
  no HTML escaping; atomic;
  creates settingsDir file) / `PersistSettings` only when ok, reloads, returns note "changes take effect
  from the next turn"; before the first mutation it creates neither `agents.json` nor `ares.db`; any
  failure after it rolls back best-effort (file/DB/env snapshots + reload). `plan`/`reviewer` may only
  `get`/`validate` (`apply` denied in code: `self_config: role %q is read-only; apply is not allowed`).
  API keys are NOT managed (not allowed settings, never in `get`; use `/settings` API keys or env).
  Details: config.md "Self-reconfiguration".
- Session-level overrides: latest `model_change`/`thinking_level_change` on the active branch override
  provider/model/base URL/reasoning effort in `AgentSystem`; empty fields keep the role's value, empty
  `thinking_level_change` clears effort; branch-local; subagents do not inherit parent overrides.
- Context window: effective window = provider model list (`GET <base>/models`; OpenAI-compatible `/models`,
  Anthropic `/v1/models`; `context_length`/`context_window`/`max_context_length`/`max_model_len`/
  `max_input_tokens`/`input_token_limit`, OpenRouter `top_provider.context_length`) > explicit
  `ARES_CONTEXT_WINDOW` (`Config.ContextWindowExplicit`) > model window from the model catalog (preset
  `ModelInfo.Context` + `models.json` model field `context`/`contextWindow`/`context_window`/`contextLength`/
  `context_length`; `providers.ModelContextWindow`, no network) > 128000; `llm.DetectModelContextWindow`
  caches per `provider|endpoint|model` in memory (positive 12 h, negative 5 min),
  `CachedModelContextWindow` is cache-only for the TUI context line; `ARES_MODEL_CONTEXT_DETECT` (default
  on; `0`/`false`/`off`/`no` disables provider detection only — the catalog still applies; lookup is also
  skipped for `LLMFactory` or ephemeral runs); auto-compaction threshold `window - CompactReserve`.
- "provider/model" strings (TUI header, agent dialog Shift+Tab, session details, CLI banner) show the preset
  id by `(api, baseURL)` (`providers.Ref`: `deepseek/deepseek-flash`), else the API type.
- Recording a `model_change` (TUI `/model`, RPC `set_model`, web `POST /api/settings`, line-mode `/model`)
  uses the resolved primary-role config (`Roles.PrimaryRole()`: provider/base URL incl. default provider
  base URL and role-level env/`agents.json`/`roles.json`; fallback `Config`). The `/settings` "Provider connection" wizard
  records its values.
- TUI/web provider menus use provider presets + optional `<settingsDir>/models.json` (overrides built-ins,
  new providers sorted before `custom`, validation/fallback to built-in presets, env-interpolated `apiKey`
  never shown; `custom`/empty base URL never picked in the web picker and `persistModelPreset` refuses
  them; `models.json` static lookup data). Details: [config user guide](docs/en/config.md).
- Workspace resolution: explicit runtime workspace (`--workspace`/`ARES_WORKSPACE`) → saved session
  `EffectiveWorkspaces` (explicit workspaces → linked named workspace paths → effective project paths:
  session `projects` + task projects) → fallback: first `--project` path → cwd.
  All roots go to `ToolContext.WorkspaceDirs`; guards apply to every root.
- Projects and tasks are created only by users via CLI/UI; agents may attach/detach projects and set task
  status via `task_set_projects`/`task_set_status` (`orchestrator_smart`/`orchestrator`/`build`/workers only;
  `plan`/`reviewer` are read-only roles enforced in code — `isReadOnlyRole`: `task_set_*`, `go_sdk`/
  `evolution_setup` `install`, `self_config` `apply` denied). `self_branch` create/switch is denied in code for
  `orchestrator_smart`/`orchestrator`/`plan`/`reviewer` (only `current`/`list`); `shell_exec`/`self_checks`
  stay prompt-governed.
- Projects and named workspaces registries (`projects.json`, `workspaces.json`): a session may link several
  projects (`Session.Projects`, legacy `project` mirrors the first) and named workspaces
  (`Session.WorkspaceNames`); `/settings` in the TUI manages both registries (add/edit paths/rename/archive/
  restore, no UI delete). Archive instead of delete for used entities: archived entries are hidden from
  attach/toggle pickers and rejected for new links (`storage.project.archived`/`storage.workspace.archived`)
  but already-linked archived ones keep resolving; rename updates references (projects: sessions + tasks;
  workspaces: sessions); remove is refused when in use (`storage.project.inUse`/`storage.workspace.inUse`).
- Sessions: JSONL entry tree (`id`/`parent_id`, active branch via `leaf_id`), `model_change`/
  `thinking_level_change`/`session_info` are branch nodes ignored by the model projection; compactions and
  `branch_summary` project into LLM history; import/export JSONL (multi-project/workspace header);
  `/sessions` (`new`/`import`/`<id>`), `/session` (`name`/`project`/`workspace`/`task`/`clone`/`fork`/
  `compact`/`export`/`copy`), `/copy` moved to `/session copy`; primary-session checks accept any
  `IsPrimaryRole` session under its own saved role. TUI has 14 built-in commands: `/help`, `/sessions`,
  `/session`, `/detail`, `/tree`, `/project`, `/workspace`, `/knowledge`, `/model`, `/thinking`, `/agent`,
  `/evolution`, `/settings`, `/quit`. `/detail` (also `Alt+D`; line mode prints text) shows usage
  (tokens/cache, LLM/tool time, cost when returned, models; subagents included); allowed during a turn or
  pending `ask_user`. `/evolution` starts an ARES evolution session (release) or opens the recorded
  evolution session in a trial build. `/agent` (or fullscreen `Shift+Tab`, CSI Z / kitty `9;2u` /
  modifyOtherKeys `27;2;9~`) switches the session agent (`Session.Role`, primary-capable only, persisted
  via `UpdateSession`); its Agent settings edit per-agent `model`/`thinking` in `agents.json`
  (`roles.SetAgentModel`/`ResetAgentModel`, reload via `PersistSettings(nil, nil)` with file rollback;
  creates `<settingsDir>/agents.json` when absent — switches legacy `roles.json`-only to `agents.json`
  precedence). The 16 moved old names print `/%s was moved: use %s` and are reserved against prompt
  templates. Details: [sessions](docs/en/sessions.md) · [architecture](docs/en/architecture.md).
- Parallel sessions (fullscreen TUI, `parallel.go`): per-session runtime keyed by session id
  (`runs map[string]*sessionRuntime`); events/turn results flow via `sessionEvent`/`sessionDone` with
  `sid`; background turns continue across switches (live blocks/stream/queue in the runtime; active
  screen/status unaffected; idle active starts at once, active turn queues/steers only for the active
  session); `/sessions` and `/detail` are the only builtins allowed while `a.running` (any busy state:
  agent turn, `!` shell, update, branch switch, compact); footer badges `● N running`/`● N в работе` and
  `? M waiting`/`? M в ожидании`; `/sessions` picker markers `● ` running / `? ` waiting (waiting wins;
  `running`/`выполняется`, `waiting for answer`/`ждёт ответа`); Esc/Ctrl+C cancel active only; `/quit`
  (idle active), Ctrl+D/EOF cancel all; post-turn trial offer only for the active turn; line mode is
  sequential.
- Agent questions (`ask_user`; `ToolContext.AskUser`/`RunOptions.AskUser`; primary only
  `orchestrator_smart`/`orchestrator`/`build`/`plan`, not `worker`/`reviewer`/`worker-very-smart`;
  sequential; required `question`, empty → error; optional `options[{label, description?}]`, ≤20, empty
  labels dropped): fullscreen TUI sets a per-turn callback (`question.go`); nil (line/run/RPC/web/
  subagents) → localized "no interactive user" error (ask in final reply); trimmed answer is the tool
  result in the same turn; repeated `ask_user` allowed in a turn (answer channel lives for the turn,
  cleared on finish/cancel/quit).
  Fullscreen: question block `? Agent asks: …`, active status hint, bell, footer badge, `/sessions` `? `
  marker; while awaiting an answer only `/sessions` and `/detail` execute (switch keeps the question in
  the waiting runtime), other builtins busy; any other non-empty non-builtin input (`!`/templates/
  non-builtin `/...` literal) is the answer, bypassing queue/steer; question state kept per runtime
  across switches; background waiting sessions wait for a switch/answer. Options: active question opens
  a select dialog (options + `✎ Custom answer…`; Enter → label, Ctrl+E → prefilled input, custom/Esc →
  typing, not reopened), background on switch, no options = old flow. Esc/Ctrl+C cancel active only;
  Ctrl+D/EOF (and `/quit` when active idle) unblock callbacks.
- Session switcher (`Alt+S`, fullscreen, `switcher.go`; ignored in dialogs; works while a turn runs or
  awaits an `ask_user` answer): primary-capable sessions ordered waiting (`? `) → running (`● `) → rest,
  within groups `UpdatedAt` desc (tie id), current marked `current`/«текущая»; scope default = current
  project (shared name, case-insensitive) else folder (effective workspaces or `rt.Workspace` fallback,
  equal/nested/containing; no roots → all, title still folder); titles `Sessions — current project/current folder/all`
  (RU «Сессии — текущий проект/текущая папка/все»); hint `Enter — switch · Ctrl+F — scope · type —
  search · Esc — close`; `Ctrl+F` toggles scope current ↔ all (rebuilds items/statuses, clears filter,
  selects current if present else first; current is only in current scope when it matches, always in
  all); Enter switches (background turns/questions preserved); Esc
  closes. `Ctrl+F` in any other `selectDialog` clears filter, enters search mode
  (`tui.dlg.hint.search`: type filters, Enter selects, Esc closes, Ctrl+U clears). `/sessions` picker
  and `<id>` suggestions use the same order and `? `/`● ` markers. Line mode has no switcher/Ctrl+F
  dialogs; Alt+S is in `/help` keys and the input hint.
- Web UI is a local loopback interface without auth (default `127.0.0.1:5887`); embed-only static assets,
  security headers, 405 with `Allow`, 1 MB body limit; SSE turns, settings API, session rename/search.
  Details: [web user guide](docs/en/web.md).
- Self-update from GitHub releases: TUI startup offer (fullscreen confirm dialog, line-mode prompt/notice;
  off via `ARES_UPDATE_CHECK=0|false|off|no`) and explicit `ares update [--check] [--yes]`; cache
  `<settingsDir>/update-check.json` (TTL 12h, `skipped_tag`), `ARES_UPDATE_API_URL` overrides the API base;
  asset downloaded only after sha256 verification against `checksums.txt`; restart required after replacing
  the binary; git-based `self_*` evolution is unchanged. Details: [evolution user guide](docs/en/evolution.md).
- LLM requests: every request sends `User-Agent: ares/<version>` (version without leading `v`, empty →
  `ares/dev`) and a stable `x-opencode-session: ses_<sessionID>` per conversation (same id for
  compaction/branch summaries; subagents `ses_<childID>`; ephemeral `--no-session` one random `ses_...`
  per run). Provider preset `opencode-go` (OpenCode Go, base URL
  `https://opencode.ai/inference/go/openai/v1`, default `kimi-k3`) declares `KeyEnv: OPENCODE_API_KEY`
  (`models.json` has `keyEnv`); `providers.Load` keeps `Provider.APIKey` explicit-only (no env resolution) —
  `app.providerKeyResolver` in `New`/`PersistSettings`/`RefreshProviderKeys` resolves keys (explicit env >
  active stored key of the endpoint bucket > matched preset `KeyEnv`; never copied into env/`settings`).
  Details: config.md ("OpenCode Go", "API keys").
- MCP: `<settingsDir>/mcp.json` (stdio servers: command/args/env/cwd/timeout); config/server errors are
  localized startup warnings (`Runtime.Warnings` → stderr), ARES continues without MCP or with the other
  servers; tools `mcp_<server>_<tool>` are available to all roles; child processes are closed on exit
  (`Runtime.Close`). Details: [MCP user guide](docs/en/mcp.md).
- Commits: do not commit secrets, `.env*`, `agents.json`, `roles.json`, `data/`; keep commit messages honest. No new
  env vars without documenting them in `readme.md`/docs and `.env.example` (owned by maintainers).

## Repository map
- `cmd/ares` — entry point (imports `_ "ares/integrations"`).
- `internal/cli` — `run`, `rpc`, `web`, `doctor`, `setup*`, `roles`, `projects`, `sessions`, `favorites`, `trial`.
- `internal/app` — runtime assembly, `PrepareRun`, `Runtime.PersistSettings`.
- `internal/interfaces/tui` — line/fullscreen TUI (terminal, screen, editor, suggest/@file, shell `!`, external editor, dialogs, menus).
- `internal/interfaces/web` — embedded web SPA + HTTP API.
- `internal/term` — terminal detection/raw mode/key decoder (demand-driven).
- `internal/storage` — session/project/task/favorite/usage file storage.
- `internal/settings` — SQLite settings store; `internal/config` — env/DB config loading.
- `internal/providers` — provider presets + `models.json`; `internal/roles` — role config/prompts.
- `internal/agent` — agent loop/system (tools, delegation, queues, retries, compaction, branches).
- `internal/tools` — tool registry + built-in tools; `internal/skills`, `internal/prompttpl`, `internal/knowledge`.
- `internal/mcp` — MCP stdio client (`mcp.json`, `Manager`, tools `mcp_<server>_<tool>`); details in
  [MCP user guide](docs/en/mcp.md).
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
- Every change adds a bilingual entry to `changelog.md` (newest at top, RU + EN, existing format).
- Detailed docs live in `docs/`: user guide `docs/ru/*.md` + `docs/en/*.md` (kept in sync), developer
  reference English-only (`architecture.md`, `agent.md`, `testing.md`), index `docs/README.md`.
- `readme.md`: concise bilingual RU + EN overview (features, quick start, commands, key env vars, honest
  Pi attribution in both languages, links to docs). `AGENTS.md`: key rules/decisions only, English, must
  stay under the 32 KiB prompt budget.
- When user-facing behavior changes, update the matching docs page (user docs RU + EN, developer docs EN)
  and key `readme.md` info; update `AGENTS.md` only when rules/decisions change. Workers update docs,
  reviewer verifies; do not let details drift from code. `AGENTS.md` is English only.

## Testing rules
- `go test ./...` must stay offline: `httptest`/temp dirs/local git/go, no network; fake LLMs and
  deterministic fixtures (fake clocks for time-based behavior).
- Do not run `-race` on Windows (no cgo). Keep tests small and focused; verify real behavior of the
  changed package.
- Full test inventory and scenarios: [docs/en/testing.md](docs/en/testing.md).

## Releases
- Versions are annotated tags `v0.0.0.N` on `main`; `scripts/release.ps1 [-Version x.y.z.w] [-Remote r]
  [-DryRun]` computes the next 4-part version from existing `v*` tags, creates the tag and pushes it.
- Pushing a `v*` tag runs `.github/workflows/release.yml`: test job on ubuntu, build matrix
  windows/linux/macos (`CGO_ENABLED=0`, `-trimpath`, provenance ldflags), GitHub Release with binaries
  `ares-<tag>-<goos>-<goarch>[.exe]` and `checksums.txt` (sha256). GitHub Actions must be enabled.
- Build provenance: `internal/buildinfo` `Repository`/`Upstream`/`Version`/`Commit` via `-ldflags -X`
  (fallbacks: env `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`, git remotes, `git describe --tags --always`,
  short HEAD); non-GitHub remotes leave Repository empty. Details: [architecture](docs/en/architecture.md).
