# Agent core reference (developer)

Navigation: [Documentation index](../README.md) · [Architecture](architecture.md) · [Testing](testing.md) · User guide: [English](../en/tui.md) / [Русский](../ru/tui.md)

Agent loop, role configuration, delegation, tools, workspaces, context files, usage, projects/tasks/session links and settings precedence.

## Roles and orchestration
Built-in default roles: `orchestrator`, `worker`, `reviewer`, `worker-very-smart`; role set, tools, prompts,
models and delegation are configured by `roles.json`. Non-builtin tools — integration tools and MCP tools
`mcp_<server>_<tool>` from `<settings dir>/mcp.json` (see [mcp.md](mcp.md)) — are available to all
roles automatically; they can be listed explicitly in `roles.json` `tools` or covered by `"*"`; `delegate`
is reserved. Explicit `mcp_<server>_<tool>` names in `roles.json` are tolerated when the server is absent or
unavailable (the tool is simply absent from `ToolsForRole`); other unknown tool names still fail validation.
Default tool matrix:
- `orchestrator`: self_list/read/log/diff/checks/branch, self_push, self_merge, workspace_list/read,
  usage_stats, web_fetch, projects_list, project_get, task_current, task_set_projects, task_set_status,
  go_sdk (status+install), evolution_setup (status+install), skill_read, knowledge_read/search/list/write,
  integrations_list, shell_exec (read-only use), `delegate`. No self_write/self_commit/self_reset;
  self_branch only current/list.
- `worker`, `worker-very-smart`: all read tools above (incl. `go_sdk` and `evolution_setup` with install,
  `skill_read`) + self_write/commit/reset, workspace_write, task_set_projects, task_set_status,
  knowledge_write, self_push/self_merge, self_branch (all actions). No delegate by default.
- `reviewer`: read tools (incl. `skill_read`), self_checks, self_branch current/list, workspace_list/read,
  usage_stats, web_fetch, projects_list, project_get, task_current, go_sdk and evolution_setup (status only —
  install rejected in the tools), shell_exec, knowledge_read/search/list, integrations_list. No write tools,
  task_set_projects, task_set_status, self_push/self_merge, delegate.
- `self_trial`: available to `orchestrator`, `worker`, `worker-very-smart`; not available to `reviewer`.
- `delegate({agent, description, prompt})`: available to a role with `can_delegate: true` only at
  `depth < max_delegation_depth` (default 1 = only the root primary role delegates; 2+ = nested allowed)
  and only to roles from `delegate_to` (dynamic enum). Subagent gets a clean context (its system prompt + prompt),
  its own max steps (`max_steps`, default `ARES_MAX_STEPS`), its own provider/model/endpoint/key, its own session
  with `role` and `parent_session_id`; subagent errors return `Error: ...` text and never crash the parent.
- Workflow: plan → worker → reviewer → up to 2 worker revision rounds → escalate to worker-very-smart
  (up to 2 rounds) → otherwise return to the user with exact file/line, blocking finding and reason.
- Round limits and escalation live only in the orchestrator prompt (LLM-driven). Enforced in code:
  path guards and write-protected dirs (not configurable), delegate target/depth/role checks,
  self_branch create/switch role restriction, self_checks before merge, per-role max_steps.
- Events with `role`: `assistant_delta` (streaming text chunks before the final answer), `assistant_text`,
  `tool_start`, `tool_result`, `subagent_start`/`subagent_end`, `retry` (`attempt`, redacted `message`),
  `done`, `error`; `OnEvent` callback. Headless `run --mode text` prints `[role]` lines for final answers
  (deltas ignored) plus `retry` lines (`event.retry`) and a final usage summary; `--mode json` and RPC emit
  `assistant_delta` and `retry` too; TUI shows retries via `tui.eventRetry` (`eventText` retry case) and the
  web UI via its `app.js` `retry` branch (localized `state.t.retry` label, `#attempt`, redacted message).
- Before each turn the agent system may auto-compact the session (code-side, all roles: assistant turns and
  delegated subagents alike; see `internal/agent/compaction.go`), not driven by prompts.

### Configurable roles (`roles.json`)
- Lookup: `ARES_ROLES_FILE` (must exist; relative paths from the settings dir) → `<settings dir>/roles.json`
  → `<ARES_DATA_DIR>/roles.json`; no file → built-in defaults. `roles.json` is gitignored (personal);
  example — `roles.example.json`.
- Schema: `primary` (default `orchestrator`; role for `ares run`, `--session` requires role == primary),
  `max_delegation_depth` (default 1), `replace_defaults` (default false), `roles.<name>`: `description`,
  `provider` (`openai` | `anthropic`), `model`, `base_url`, `api_key_env`, `reasoning_effort` (`minimal|low|medium|high|xhigh|max` or empty),
  `llm_timeout` (positive integer seconds; invalid in env/file → load error), `system_prompt`, `tools`,
  `can_delegate` (default false), `delegate_to`, `max_steps` (default `ARES_MAX_STEPS`).
- Merge: by default file roles merge with built-ins by name (only specified fields override); a new role must
  have `system_prompt` and `tools`; `replace_defaults: true` keeps only file roles and requires `primary`.
- `tools`: names of registered tools, validated after the tool list (including integrations) is built;
  unknown name → load error; `"*"` — all registered tools except `delegate`; `delegate` must not be listed
  (controlled by `can_delegate`). Integration tools remain available to all roles.
- Runtime tool filter (`--tools <list>` of `ares run`/`rpc`/`tui`/`web`): an in-memory restriction of the
  primary role's tools applied after roles are loaded (and re-applied after `PersistSettings` reloads settings
  and roles). It sets `ToolsRestricted` on the primary role: `ToolsForRole` then returns EXACTLY the listed
  tools in the LISTED order (the wildcard is off); non-builtin tools — MCP `mcp_*` and integration tools — are
  included ONLY if listed (normal roles keep the old behavior and get all non-builtin tools automatically).
  `delegate` is enabled only when listed; `mcp_*` names are tolerated even when the server is absent; other
  roles and delegated subagents are unchanged. Details: [cli-rpc user guide](cli-rpc.md), "Extra flags".
- `delegate_to`: default all other roles (built-in orchestrator: `worker`, `reviewer`, `worker-very-smart`);
  explicit `[]` means nobody; targets are validated.
- Model/provider/effort/timeout resolution priority: role env (`ARES_<UPPER_NAME>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT/_LLM_TIMEOUT`;
  for `worker-very-smart` also legacy `ARES_VERY_SMART_*`; custom role `code-reviewer` → `CODE_REVIEWER`)
  > `roles.json` > global env (`ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`,
  `ARES_LLM_TIMEOUT`, `AI_API_KEY`/`ARES_API_KEY`) > defaults (openai: deepseek-flash / https://api.deepseek.com;
  anthropic: claude-sonnet-4-5 / https://api.anthropic.com; timeout 120 s). API key: `api_key_env` env →
  `ARES_<ROLE>_API_KEY` → global; keys are never stored in `roles.json` or printed. On top of that, for a
  running session, the latest `model_change`/`thinking_level_change` entries on its active branch override
  provider/model/base URL/reasoning effort in `AgentSystem` (`applySessionSettings`), including its compaction
  and branch-summary LLM calls; `ares roles` still shows the config-level resolution only.
- `ares roles [--json]` shows each role's resolved `llm_timeout` (seconds).
- Prompts: custom `system_prompt` is used as-is + a brief runtime block (root, workspace, knowledge, repo
  provenance, roles, delegation, self-update rules) in `ARES_LANG`; built-in default prompts are EN primary
  and RU translation; integration prompts are appended in both cases.
- `ares roles [--json]` — source, primary, roles, model/provider/base URL/reasoning effort (no keys), tools,
  can_delegate/delegate_to, max_steps; validation errors → clear message and non-zero exit.

## Workspace, usage, web_fetch
- `--workspace <dir>` (default cwd; `ARES_WORKSPACE`; must exist; normalized to absolute) = task workspace,
  separate from the ARES repository. `workspace_list/read` (orchestrator, reviewer, workers) and
  `workspace_write` (workers only) are restricted to the workspace (lexical + real path; symlink/junction
  escapes denied; Windows case-insensitive); write forbidden to `.git`, `.env*` (any name starting with
  `.env`) and the actual dataDir/knowledgeDir (real paths, including junction intersections); atomic writes,
  parent dirs created. `shell_exec` runs in the workspace by default; explicit `cwd` must exist and be inside
  the workspace OR the ARES root (guards as above).
- Usage: every successful LLM call appends a record to `$ARES_DATA_DIR/sessions/<sessionID>.usage.jsonl`
  (session_id, role, provider, model, reasoning_effort, prompt/completion/reasoning/total tokens, duration_ms,
  timestamp, cache fields). `usage_stats({})` (all roles, read-only) returns compact JSON aggregated over the
  current session and all descendant sessions recursively (totals, by_role, by_model, by_provider,
  by_reasoning_effort, started_at/ended_at). Headless `run` prints a final usage summary.
- `web_fetch({url, max_chars?})` (all roles, included in `"*"`): HTTP(S) GET via net/http, 20 s timeout,
  max 10 redirects, response body capped at 2 MB, text truncated to `max_chars` (default 20000); validates
  http/https; returns status, content-type and text; secrets redacted.


## Projects and tasks
- **Projects** (`$ARES_DATA_DIR/projects.json`, atomic write, mutex): `name` (slug `[a-z0-9_-]`),
  `description`, `paths` (1+ existing absolute normalized folders), `vcs` (`git`/`svn`/`unknown`,
  detected from `.git`/`.svn`), `created_at`/`updated_at`. CLI: `ares projects add <name> --path <dir>
  [--path <dir>...] [--description ...]`, `list [--json]`, `show <name>`, `remove <name>`.
  Agents cannot create projects/tasks (users do via CLI/UI; evolution may add this later).
- **Tasks** (`$ARES_DATA_DIR/tasks/<id>.json`, atomic, mutex): `id`, `title`, `description`, `source`
  (`manual` | `file` | integration name), `source_ref` (file path/URL/external id), `projects` (0..N names),
  `status` (`open` | `in_progress` | `done`), `created_at`/`updated_at`, `session_ids`. Sessions carry
  `task_id` (omitted when empty). `ares run`: `--task-file <path>` reads task text from a file (source
  `file`, `source_ref` = absolute path; positional `<task>` then optional and appended as clarification);
  `--project <name>` (repeatable) attaches projects; without `--project`, a registered project whose path
  equals the workspace is attached automatically. Workspace priority: explicit `--workspace` /
  `ARES_WORKSPACE` > stored effective workspaces of the session (explicit session workspaces + linked
  project/task paths) > first path of the first `--project` > cwd. A new run creates a task and links it to
  the orchestrator session; `--session` continues the session's task (and re-applies explicit `--project`);
  `--continue` continues the task of the latest primary-role session; `--fork <id>` clones a primary-role
  session and creates a new task for the clone (the source stays unchanged); `--name <title>` sets the new
  session/clone and task title; `--no-session` creates no session/task (ephemeral).
- Agent tools: `projects_list`, `project_get`, `task_current` (current task incl. for a subagent — task of
  its root session; task + linked projects with paths), `task_set_projects({projects, reason?})` (reassign
  or detach with `[]`, validates projects exist; orchestrator/worker/very-smart only, reviewer read-only),
  `task_set_status({status: "open"|"in_progress"|"done"})` (changes the current/root task status; validates
  the value; orchestrator/worker/very-smart only, reviewer has no such tool and it is rejected in the tool).
  The runtime prompt block of all roles includes the current task (with status) and attached projects plus
  guidance: work primarily in the context of attached projects, use `task_set_projects` to attach/reassign
  after analysis, do not modify project sources without explicit need/request, put the task result in the
  workspace. Prompts tell orchestrator/worker/very-smart to set `in_progress` at the start and `done` after
  reviewer acceptance/successful completion (leave open/in_progress when unfinished).
- Task sources are integration-agnostic: source integrations (Redmine/Jira/email/notifications) register
  their own tools via `integrations/` (`RegisterTool`) and can use knowledge tools; no separate API is required.

### Sessions: workspaces, projects, favorites, tracker tasks, search
- **Session workspaces**: session metadata (`sessions/<id>.json`) has `workspaces` (list of absolute dirs,
  several allowed, possibly from different VCS/repos) and `project` (linked project name). A new session
  created by `PrepareRun` (run/TUI), web `POST /api/sessions` or RPC `new_session` persists its initial
  runtime workspace in `workspaces`; existing sessions keep their links. Effective workspaces = explicit
  session workspaces + paths of the linked project + paths of the linked task's projects (deduped, order
  preserved; `storage.EffectiveWorkspaces`). Effective projects = linked session project + task projects
  (deduped; `storage.EffectiveProjects`).
- **Runtime and tools**: `AgentSystem.Run` resolves the turn's workspaces. If an explicit
  `--workspace`/`ARES_WORKSPACE` override is present, it is the default workspace (`ToolContext.WorkspaceDir`
  and `WorkspaceDirs[0]`) and the session's stored `EffectiveWorkspaces` (explicit + project/task paths)
  follow as additional roots (deduped); without the override the stored `EffectiveWorkspaces` win and the
  runtime workspace is only a fallback when the session has none. All roots go into
  `ToolContext.WorkspaceDirs`; delegated subagents inherit the parent's workspaces via
  `RunOptions.WorkspaceDirs`. When there is more than one workspace the system prompt gets an
  "additional session workspaces" / «Дополнительные workspaces сессии» line. `workspace_list/read/write`
  accept relative paths from the default workspace and absolute paths inside any root; `shell_exec` allows
  `cwd` inside any workspace root or the ARES root; protections are unchanged (`.git`, `.env*`, data dirs,
  symlink/junction escapes denied).
- **Favorites**: `$ARES_DATA_DIR/favorites.json` (JSON array of absolute normalized existing dirs, sorted
  case-insensitively; `ListFavorites`/`AddFavorite` (idempotent)/`RemoveFavorite`). CLI
  `ares favorites add|remove|list [--json]`; a favorite dir can be attached to a session directly
  (`sessions attach --favorite <dir>`), resolving to a session workspace.
- **Tracker task link**: `SetSessionTrackerTask(sessionID, source, ref, title, description)` finds a task
  with the same `source` (case-insensitive) + `source_ref` or creates one (`title` defaults to `ref`), links
  the session (`task_id`, `session_ids`) and returns the task; empty source/ref are rejected. Detaching
  (`SetSessionTask(id, "")` / `sessions detach --task` / TUI `/session task none`) or relinking to another task
  removes the session from the old task's `session_ids`; the task itself stays.
- **Session search**: `SearchSessions(SessionFilter{Workspace, Project, Task})` — all non-empty fields AND:
  workspace matches an effective workspace equal to or inside the given directory (lexical path containment);
  project is a case-insensitive substring of any effective project name; task is a case-insensitive
  substring of the linked task's id/title/source/source_ref/description; results sorted by `updated_at`
  desc, then id (like `ListSessions`). Surfaces: CLI `ares sessions list|show|attach|detach`
  (`sessions.go`; `--favorite <dir>` must already be in favorites; attach without flags is an error),
  TUI `/sessions [--workspace ...] [--project ...] [--task ...]`, `/project [name|none]`,
  `/workspace [add|rm <dir>]` (no arg/list shows explicit + effective; `rm` reports "removed" only when the
  path was actually attached), `/workspace favorite add|rm|list` (the old `/favorite`),
  `/session task <source> <ref> [title...]` (`none` detaches; the old `/task`) in both TUI modes (filter parser rejects missing values
  such as `--workspace --project`; session rows/dialog descriptions show project, task and effective
  workspaces), web
  `GET /api/sessions?workspace=&project=&task=&role=&q=` (`q` = case-insensitive substring over session
  title/id/project/`task_id` and linked task title/`source_ref`/`source`, ANDed) with session fields
  `workspaces`/`project` and session detail adding `effective_projects`/`effective_workspaces` + `task`;
  `PATCH /api/sessions/:id` renames the session title only (messages preserved).


## Settings DB and environment (see `.env.example`)
Settings are stored in the SQLite DB `<settings dir>/ares.db` (`~/.ares/ares.db`; `ARES_HOME` overrides the
settings dir; `config.SettingsDBPath`), table `settings(key, value)`; `ares setup`/the wizard writes there;
the fullscreen TUI menu (`/settings` — incl. the "Provider connection" wizard and the "Log out (delete API
key)" item — plus `/model`, `/thinking`) writes the same keys via
`app.Runtime.PersistSettings` (validated before any change; env rolled back on DB error) and applies them
live for roles without overrides (language after restart; the menu warns when the primary role keeps its own
`roles.json`/per-role env value); `ares.db` is the settings file
to back up. Process environment variables listed below override stored
settings; a legacy `.env` (settings dir, then repo root; settings dir wins) is imported once when the DB has
no rows and ignored afterwards; `roles.json` remains a file, `data`/`knowledge` dirs are unchanged.
`AI_API_KEY` (or `ARES_API_KEY`; optional — empty = no auth header), `ARES_PROVIDER` (`openai` default |
`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192),
`ARES_REASONING_EFFORT` (`minimal|low|medium|high|xhigh|max`; empty = unset), `ARES_LLM_TIMEOUT` (seconds, default 120),
`ARES_LLM_RETRIES` (retries for transient LLM errors, default `DefaultLLMRetries` = 2; `0` disables;
non-negative int via `nonNegativeInt`, invalid/negative → 2),
`ARES_CONTEXT_WINDOW` (model context window, default 128000), `ARES_COMPACT_RESERVE` (tokens reserved
before auto-compaction, default 16384), `ARES_COMPACT_KEEP_TOKENS` (recent history kept on compaction,
default 20000; all three positive ints via `positiveInt`, invalid → default),
`ARES_LANG` (`en` default | `ru`),
`ARES_WORKER_MODEL` / `ARES_REVIEWER_MODEL` / `ARES_VERY_SMART_MODEL`,
`ARES_<ORCHESTRATOR|WORKER|REVIEWER|VERY_SMART>_PROVIDER` / `_MODEL` / `_BASE_URL` / `_API_KEY` / `_REASONING_EFFORT` / `_LLM_TIMEOUT`
(fallback to globals; custom roles use `ARES_<UPPER_NAME>_*`), `ARES_DATA_DIR` (`<settings dir>/data`),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_WORKSPACE`, `ARES_MAX_STEPS` (25), `ARES_PORT` (5887),
`ARES_HOST` (127.0.0.1), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`,
`OPENCODE_API_KEY` (OpenCode Go key: the lowest-priority runtime fallback for the `opencode-go` preset
via its `keyEnv` — used by `app.providerKeyResolver` only after an explicit `AI_API_KEY`/`ARES_API_KEY`
env key and the active stored named key for the matched provider preset; never persisted — role-level
provider/base URL overrides resolve their own preset's keys the same way; see [config.md](config.md)
"API keys (named, encrypted)" and "OpenCode Go"; alternatively store a named key via the `/settings`
"Provider connection" wizard / "API keys" manager or `ares setup`),
`ARES_SCOPED_MODELS` (comma-separated model patterns limiting the offered model lists — TUI `/model` picker,
the `/settings` "Provider connection" wizard's model step, web settings; the CLI `--models <list>` overrides it for the process and survives
`PersistSettings`; explicit `/model <arg>`/`--model`/role models are unaffected; matching rules in
[config.md](config.md) "Scoped model lists"), `ARES_UPDATE_CHECK` (`0`/`false`/`off`/`no` disables the TUI
startup update check; default on), `ARES_UPDATE_API_URL` (GitHub API base for update checks; default
`https://api.github.com`; see [evolution.md](evolution.md)).
LLM request headers: `User-Agent: ares/<version>` on every LLM request (all providers; version from
`buildinfo.Version` without leading `v`, empty → `ares/dev`) and a stable `x-opencode-session:
ses_<sessionID>` per conversation (OpenCode Go requirement: the same id covers the run, auto-compaction and
compaction/branch summaries; subagents use their own `ses_<childID>`; ephemeral `--no-session` runs get a
random `ses_...` stable for the run).
`ARES_QUEUE_MODE` (`queue` default | `steer` — fullscreen TUI message submission while a turn runs; stored
in `ares.db`, toggled and persisted by Ctrl+Enter in the TUI; unknown → `queue`),
`ARES_TOOL_EXECUTION` (`parallel` default | `sequential` — tool batch execution mode; unknown → `parallel`;
a tool with `ExecutionMode: "sequential"` forces its batch sequential),
`ARES_STEERING_MODE` / `ARES_FOLLOWUP_MODE` (`one-at-a-time` default | `all` — steering/follow-up queue
polling mode; unknown/empty → `one-at-a-time`),
`ARES_HOME` (settings dir, default `~/.ares`; it is also the default parent of the SDK `go/` dir),
`ARES_SRC_DIR` (ARES sources dir, default `<settings dir>/src` = `~/.ares/src`), `ARES_SRC_URL` (git URL/
`file://`/local path of the ARES sources repository for `ares setup-src` and `evolution_setup`).
Go SDK bootstrap knobs: `ARES_GO_DL_URL` (download base, default `https://go.dev/dl`, mirrors/tests),
`ARES_GO_SDK_DIR` (parent of `go/` override; default `ARES_HOME`/`~/.ares` → `~/.ares/go`),
`ARES_GO_NO_PATH=1` (do not modify PATH, tests).
Settings live in `~/.ares/ares.db`; a legacy `.env` is only imported once into an empty DB and is never
written by `ares setup`; `.env` and `roles.json` are not committed.

