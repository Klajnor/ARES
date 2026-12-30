# Agent core reference (developer)

Navigation: [Documentation index](../README.md) · [Architecture](architecture.md) · [Testing](testing.md) · User guide: [English](../en/tui.md) / [Русский](../ru/tui.md)

Agent loop, role configuration, delegation, tools, workspaces, context files, usage, projects/tasks/session links and settings precedence.

## Agents and orchestration
Built-in agents (order, 8 total): `orchestrator_smart` (default), `orchestrator`, `build`, `plan`, `worker`,
`reviewer`, `worker-very-smart`, `explore`; the agent set, tools, prompts, models, per-agent thinking and delegation are
configured by `agents.json` (or legacy `roles.json`). Non-builtin tools — integration tools, MCP tools
`mcp_<server>_<tool>` from `<settings dir>/mcp.json` (stdio and streamable HTTP servers, see [mcp.md](mcp.md))
and plugin tools `plugin_<plugin-id>_<tool>` from `<settings dir>/plugins/<id>/plugin.json` (see
[plugins.md](plugins.md)) — are available automatically to roles without an explicit `tools` list in
`agents.json` (built-ins, legacy `roles.json`) and with `"tools": ["*"]`; the `explore` subagent never receives
`plugin_*` tools. An explicit `tools` list in `agents.json` (without `"*"`) is a strict allowlist
(`RoleConfig.ToolsStrict`): only listed built-ins plus exact `mcp_*`/`plugin_*` names from the list and prefix
patterns `mcp_<prefix>*`/`plugin_<prefix>*` are provided, integration/MCP/plugin tools are not added
automatically. `delegate` is reserved. Explicit `mcp_*`/`plugin_*` names/patterns are tolerated when the
server/plugin is absent or unavailable (the tool is simply absent from `ToolsForRole`); other unknown tool
names still fail validation.

| agent | mode | tools | delegation | prompt purpose |
|-------|------|-------|------------|----------------|
| `orchestrator_smart` (default) | primary | orchestratorTools (incl. `edit`) | `can_delegate`; `worker`, `reviewer`, `worker-very-smart`, `explore` | pi-style base + orchestrator_smart role block: planning, delegation, escalation to `worker-very-smart`; targeted edits (`edit`) and tests/scripts (`shell_exec`) for fact checking, main work delegated; parallel read-only search via `explore`; efficiency rules |
| `orchestrator` | primary | orchestratorTools (incl. `edit`) | `can_delegate`; `worker`, `reviewer` only | pi-style base + simple orchestrator role block: worker ≤ 2 rounds, then report to the user (no `worker-very-smart`); targeted edits (`edit`) and tests/scripts (`shell_exec`) for fact checking, main work delegated |
| `build` | primary | workerTools (write/edit/checks/`self_*`/push/merge/trial/`workspace_write`/`knowledge_write`/`task_set_*`) + `ask_user` | no | pi-style base + build role block (inspired by the Pi/OpenCode build agents): edits code and runs checks; self-evolution rules (branch, commits, checks, docs, integrations) come from the evolution block only when RootDir is the ARES repository |
| `plan` | primary | reviewerTools (read-only) + `ask_user` | no | pi-style base + read-only plan role block: studies the task and produces a step-by-step plan; never modifies files/settings or runs state-changing commands (read-only also enforced in code via `isReadOnlyRole`, see below) |
| `worker` | subagent | workerTools | — | pi-style base + worker role block: executor, one `self_checks` at the end, commits once, docs in the same assignment |
| `reviewer` | subagent | reviewerTools | — | pi-style base + reviewer role block: critic/acceptance, synchronous tests with large `timeout_ms`, targeted package tests, docs-only fixes in one pass |
| `worker-very-smart` | subagent | workerTools | — | pi-style base + stronger executor role block (escalation) |
| `explore` | subagent | exploreTools (`grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`, `self_log`, `self_diff`) | no (`can_delegate` false; not a primary role, not in `/agent` primary pickers) | pi-style base + explore role block: fast read-only code search subagent: finds files/symbols/line ranges and returns a compact `path:line` summary; no `shell_exec`/`shell_process`, no write/config/branch tools; parallel-safe target for `delegate` |

Default tool matrix:
- `orchestrator_smart`, `orchestrator`: self_list/read/log/diff/checks/branch, self_push, self_merge,
  self_config (get/validate/apply), workspace_list/read, grep, glob, `edit` (targeted edits),
  usage_stats, web_fetch, projects_list, project_get, task_current, task_set_projects, task_set_status,
  go_sdk (status+install), evolution_setup (status+install), skill_read, knowledge_read/search/list/write/sync,
  integrations_list, shell_exec (tests/scripts/checks and read commands), shell_process, `ask_user`, `delegate`.
  No self_write/self_commit/self_reset, no workspace_write; self_branch only current/list. Orchestrators are
  not read-only roles (`isReadOnlyRole` covers only `plan`/`reviewer`/`explore`), so `edit` works for them;
  the main work is still delegated to the worker.
- `build`, `worker`, `worker-very-smart`: all read tools above (incl. `grep`/`glob`, `go_sdk` and `evolution_setup` with install,
  `skill_read`, `self_config` with all actions) + self_write/commit/reset, `edit`, workspace_write, task_set_projects, task_set_status,
  knowledge_write/sync, self_push/self_merge, self_branch (all actions). No delegate by default (`build` has none).
  `build` additionally has `ask_user`; `worker` and `worker-very-smart` do not.
- `plan`, `reviewer`: read tools (`readTools` + `knowReadTools`: self_list/read/log/diff/checks/branch,
  self_config (get/validate only — `apply` is denied), workspace_list/read, `grep`, `glob`, usage_stats, web_fetch,
  projects_list, project_get, task_current, go_sdk,
  evolution_setup, shell_exec, shell_process, integrations_list, skill_read, knowledge_read/search/list/sync —
  `knowledge_sync` action `status` is allowed for read-only roles, `pull`/`push`/`sync` are denied with
  `knowledge_sync: role %q is read-only; <action> is not allowed`). No write tools,
  `edit`, task_set_projects, task_set_status, self_push/self_merge, delegate. `plan` and `reviewer` are read-only
  roles enforced in code (`internal/tools/builtin/readonly.go` `isReadOnlyRole`): the `install` action of
  `go_sdk`/`evolution_setup` is denied (`go_sdk.error.readOnly`/`evolution_setup.error.readOnly`),
  `self_config` `apply` is denied (`self_config: role %q is read-only; apply is not allowed`),
  `task_set_projects`/`task_set_status` are denied, and `self_branch` allows only `current`/`list`
  (create/switch denied); `shell_exec`/`self_checks` remain prompt-governed as before. `edit` is denied in
  code for `isReadOnlyRole` even if explicitly listed in `agents.json` `tools`. `plan` additionally
  has `ask_user` (the read-only guard does not block it); `reviewer` does not.
- `explore`: exactly `exploreTools` (`grep`, `glob`, `self_list`, `self_read`, `workspace_list`,
  `workspace_read`, `self_log`, `self_diff`) — all parallel read-only tools, no `shell_exec`/`shell_process`, `self_config`,
  `self_branch`, `self_checks`, `go_sdk`, `evolution_setup`, `usage_stats`, `web_fetch`, `skill_read`,
  `ask_user`, write/commit/push tools, `plugin_*` tools (never, even if listed) or `delegate`. `explore` is also in `isReadOnlyRole`
  (`internal/tools/builtin/readonly.go`, `internal/app/selfconfig.go`): if a user explicitly adds `edit`,
  `self_config`, `task_set_*` or `self_branch` to its `tools` in `agents.json`, those mutating actions are
  still denied in code (defense in depth). `explore` is a `subagent`, not primary-capable, so it is absent
  from `PrimaryAgents()` and `/agent` primary pickers; it is callable via `delegate` (default `delegate_to`
  of `orchestrator_smart` ends with `explore`; simple `orchestrator` stays `worker`, `reviewer` only).
  Default `delegate_to` lists are filtered when a target is disabled in `agents.json`
  (`{"agents":{"explore":{"disabled":true}}}` loads cleanly and drops `explore` from
  `orchestrator_smart`'s default list); an explicit user `delegate_to` pointing at a disabled role is still
  the `roles.error.delegateToDisabled` validation error.

### Search/edit tools and read limits
- `BuiltinToolNames` includes `edit`, `grep`, `glob` (plus every other built-in tool), so they are never
  treated as integration tools; an explicit `tools` allowlist in `agents.json` stays strict.
- `grep({pattern, path?, glob?, max_results?, case_insensitive?})` (read-only, all roles): Go `regexp`/RE2
  line search without shell/`rg`; output `path:line: text` relative to the search base (single file →
  file name), lines truncated to 300 runes, default `max_results` 100 (1..500) with a truncation note
  only when results actually exceed `max_results` (exactly N matches show all N without a warning),
  zero matches → `(no matches)` (not an error). Always skips `.git` and `node_modules` directories, binary
  files (NUL in the first 8192 bytes) and files > 8 MiB; `glob` filters file names (`*.go`) or paths (`dir/*.go`).
  Long searches honor `ctx` cancellation (checked per file and every 64 lines of a file) — Esc/Ctrl+C stops
  the walk promptly.
- `glob({pattern, path?, max_results?})` (read-only, all roles): file paths only, `**` matches zero or more
  segments (`**/*.go` matches root `a.go` too), `*.go` without `/` matches the base name at any depth;
  skips `.git`/`node_modules`; default `max_results` 200 (1..1000); lists files, not directories; the
  truncation note appears only when more than `max_results` files match; the walk stops on `ctx` cancel.
- `edit({path, old_string, new_string, replace_all?})` (`ExecutionMode` parallel, per-path mutex so
  concurrent edits of one file in a batch are serialized while different files edit in parallel): replaces an
  exact fragment in an existing file (never creates files); `old_string` must be unique unless
  `replace_all: true`, `new_string: ""` deletes, `old_string == new_string` is an error, `\n`/`\r\n` in
  `old_string` match any line ending; bytes outside the replaced fragment are kept verbatim (mixed EOLs
  preserved) and new lines of `new_string` take the EOL style of the replaced fragment (or of the nearest
  file line); permissions are preserved; files > 16 MiB and binary files are
  rejected. Root resolution order: default workspace → other workspace roots → ARES root (the first root
  where the path exists wins). Same path guards as `self_write`/`workspace_write` (`.git`, `.env*`,
  `node_modules`, `data` first segment, real dataDir/knowledgeDir, symlink targets, escapes).
- `ask_user({question, options?})`: asks the interactive user a question and waits for the answer
  (`ExecutionMode: "sequential"`; parameter `question` — non-empty string, required; optional `options` —
  array of `{label, description?}` suggested answers: `label` is a non-empty trimmed string, `description`
  is trimmed, at most 20 options; items with an empty/non-string `label` and non-object items are dropped,
  non-array `options` is treated as absent). Available only to primary agents:
  `orchestrator_smart`, `orchestrator`, `build`, `plan` (orchestratorTools/buildTools/planTools include
  it; `worker`, `reviewer`, `worker-very-smart`, `explore` do not have it). It calls `ToolContext.AskUser(ctx,
  tools.AskUserRequest{Question, Options})` (`AskUserOption{Label, Description}`; filled from
  `RunOptions.AskUser`; the fullscreen TUI sets it per turn, subagents never inherit it; direct
  `RunAgent` callers pass `ToolContext.AskUser`) and returns the trimmed user answer as the tool result —
  the agent continues the same turn with the answer. Picking an option returns its `label` (the TUI can
  also send an edited/custom text). Errors: empty/missing/non-string
  `question` → `ask_user: question is required` (callback not called); callback error/cancel →
  `ask_user: <err>`; callback `nil` (line-mode TUI, `ares run`, RPC, web, subagents) → localized
  `ask_user: no interactive user is available in this run; ask the question in your final reply instead`
  (RU «ask_user: в этом запуске нет интерактивного пользователя; задайте вопрос в финальном ответе»);
  with that error result the agent asks the question in its final reply instead. Example:
  `{"question":"Use option B?","options":[{"label":"Yes","description":"apply the change"},{"label":"No"}]}`.
  TUI question flow (select dialog with options, `✎ Custom answer…`, `Ctrl+E`, Esc): see [tui.md](tui.md),
  "Agent questions (`ask_user`)".
- Tool permissions (`permissions.Manager`, `ToolContext.AskPermission`, `RunOptions.AskPermission`): when
  `AgentSystemOptions.Permissions` is a non-nil `*permissions.Manager` (set by `app.Runtime.NewAgentSystem` from
  the shared `Runtime` manager; `nil` = policy disabled, allow all), `AgentSystem.Run` composes the tool hook
  `internal/agent/permissions.go` `composePermissionHook` around the external `BeforeToolCall`. Policy
  (`allow`/`ask`/`deny`, rules, `simple_only`, `read_only_shell`, session grants, safe preset) is documented in
  [config.md](config.md), "Tool permissions (`permissions_policy`)". In the fullscreen TUI the effective
  permissions of a concrete agent are shown read-only via `/agent` → "Agent settings…" → agent →
  "Permissions…" (role tools, restrictions, applicable policy rules, effective decisions per tool; nothing is
  changed). Per tool call (`preflightToolCall`, before any
  tool of the batch starts): `deny` blocks with localized reason `agent.permDenied` (no callback), `ask` with no
  `ToolContext.AskPermission` blocks with `agent.permNoInteractive` (safe deny for line TUI, `ares run`, RPC, web
  and all subagents — the turn continues, the model sees the paired `role:"tool"` result
  `Error: Blocked: <reason>`), `ask` with a callback builds `tools.PermissionRequest{Tool, Role, Summary}`
  (summary: shell command masked/truncated to 600 runes, `path: ...` for file tools, otherwise redacted JSON
  arguments; `security.MaskURLSecrets`) and maps `PermissionOnce` → allow this call, `PermissionSession` → allow
  plus in-memory `Manager.GrantSession(sessionID, permissions.GrantKey(tool, args))`, `PermissionDeny`/error/
  unknown/cancel → block (`agent.permDeniedByUser` / `agent.permInterrupted`, `terminate=false`). `allow` (or an
  approved `ask`) still calls the external `BeforeToolCall` when present — its block is never lost. The callback
  is set only by the primary fullscreen TUI turn (`RunOptions.AskPermission`; `runCtx.AskPermission =
  opts.AskPermission`); `delegate` child runs never pass it. `TestPermission*` in
  `internal/agent/permission_hook_test.go` cover deny pairing, once/session grants, live deny over a grant,
  no-callback denial, delegate isolation, SafePreset chain blocking, secret masking in Summary and empty-policy
  allow-all.
- `self_trial`: available to `orchestrator_smart`, `orchestrator`, `build`, `worker`, `worker-very-smart`; not
  available to `plan`, `reviewer`, `explore`.
- `self_config({action, config?, settings?})`: self-configuration on user request, `ExecutionMode:
  "sequential"`; available to all built-in agents with `readTools` (not `explore`). `action` is required: `get` returns the
  current `agents.json` file info (`path`, `exists`, `content` — the JSON object or `null`, `content_masked`,
  `warnings`), effective `default_agent`, effective agents (disabled omitted; `base_url` masked) and
  effective global settings — never API keys or secrets. Masking applies only to actual URL strings with
  userinfo (`scheme://…`, `url.Parse` + `User != nil`, e.g. `base_url`) recursively inside `content`; other
  strings (system prompts/descriptions with `x:y@`) stay unchanged. `content` remains valid JSON (masked
  URLs); `content_masked: true` and a warning are set only when a real URL userinfo was masked; credentials
  in `base_url` must be re-entered on apply. `validate` requires `config` and/or `settings`: `config` is a full `agents.json` document (same
  schema/strict parsing; merged with built-ins and legacy `roles.json` via `roles.ValidateAgentsContent`,
  tool validation included) and `settings` is a map of string values for 13 allowed global keys only
  (`ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`,
  `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`,
  `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION`; other keys are
  rejected). Schema/settings errors and a missing/invalid `ARES_AGENTS_FILE` path (for both `config` and settings-only
  requests) return `{ok:false, errors,...}` before any network probe; all error text/URLs are sanitized
  (`security.Redact` + `security.MaskURLs`). On a valid
  candidate `validate` performs a live model health probe — a minimal real chat request per distinct
  effective `(provider, base_url, model, resolved API key)` (different keys on the same endpoint/model are
  probed separately; OpenAI-compatible or Anthropic Messages: `x-api-key`, `/v1/messages`): all effective
  agents when `config` is given, or the global model plus the default agent's effective model for
  settings-only; timeout min(`LLMTimeout`, 60 s); the key is
  resolved with runtime precedence and errors are redacted/sanitized (`security.Redact`+`MaskURLs`, as are
  the `probed[].provider`/`base_url`/`model` fields). Returns `{ok, errors, warnings, probed[{provider,
  base_url, model, ok, error?}], default_agent, agents_count}`; the probe makes real network calls with
  token cost by design. `apply` runs the same validation + probe first; if not ok, nothing is written (a failed apply before the
  first mutation creates neither `agents.json` nor `ares.db`). On
  success it writes canonical `agents.json` (`config` given; 2-space JSON, no HTML escaping, trailing
  newline, atomic; creates `<settingsDir>/agents.json` if absent; same `ARES_AGENTS_FILE`/settingsDir/dataDir
  lookup) and/or applies `settings` via `PersistSettings`, reloads runtime roles/config and returns
  `{ok, applied:{agents_file?, settings, probed}, default_agent, note}` (changes take effect from the next
  turn). Any failure after the first mutation rolls back best-effort (restores/removes `agents.json`,
  restores DB settings and process/runtime env snapshots, reloads). `plan`/`reviewer`/`explore` may use `get`/`validate`
  only; `apply` is denied. API keys are not managed by `self_config` (use `/settings` → Providers →
  Connect/List or env).
  Examples: `{"action":"get"}`; `{"action":"validate","config":{"default_agent":"build","agents":{"worker":
  {"model":"openai/gpt-4o-mini","thinking":"high"}}}}`; `{"action":"apply","settings":{"ARES_MODEL":
  "deepseek-v4-pro","ARES_REASONING_EFFORT":"high"}}`; `{"action":"apply","config":{...full document...},
  "settings":{...}}`.
- `delegate({agent, description, prompt})`: `ExecutionMode: "sequential"` on the tool itself (the tool
  matrix contract does not change); available to a role with `can_delegate: true` only at
  `depth < max_delegation_depth` (default 1 = only the root primary role delegates; 2+ = nested allowed)
  and only to roles from `delegate_to` (dynamic enum). Subagent gets a clean context (its system prompt + prompt),
  its own max steps (`max_steps`, default `ARES_MAX_STEPS`; `0` = unlimited), its own provider/model/endpoint/key, its own session
  with `role` and `parent_session_id`; subagent errors return `Error: ...` text and never crash the parent.
- Parallel read-only delegation: the batch scheduler (`internal/agent/loop.go` `toolExecutionSequential` +
  optional `RunAgentOptions.ParallelSafeCall`) runs a batch in parallel only when `ToolExecution` is not
  `"sequential"` (`ARES_TOOL_EXECUTION=sequential` disables parallel delegation completely) AND every call
  whose tool has `ExecutionMode: "sequential"` is approved by the predicate. `AgentSystem.Run` precomputes an
  immutable map of parallel-safe targets (`buildParallelSafeDelegatePredicate` in `internal/agent/system.go`)
  once per run; the predicate synchronously parses the `delegate` JSON arguments and reads only that local
  map (no mutable `AgentSystem` fields). A target is parallel-safe only if: it exists/enabled, is in the
  caller's `delegate_to`, has mode `subagent`/`all`, `can_delegate == false`, and ALL its effective
  `Roles.ToolsForRole` tools are inside the strict read-only allowlist:
  `grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`, `self_log`, `self_diff`,
  `knowledge_read`, `knowledge_search`, `knowledge_list`, `usage_stats`, `web_fetch`, `projects_list`,
  `project_get`, `task_current`, `skill_read`, `integrations_list` (18 names; no `shell_exec`, `self_branch`,
  `self_config`, `self_checks`, `go_sdk`, `evolution_setup`, `knowledge_sync` (sequential), `mcp_*`/`plugin_*`,
  write/commit/push or unknown tools).
  Built-in `reviewer` has `shell_exec` in its effective tools and is therefore intentionally NOT
  parallel-safe; `explore` and custom read-only subagents without `shell_exec`/`mcp_*` are. A mixed batch
  (`explore` + `worker`/`reviewer`/`self_write` etc.) and any batch with a non-approved sequential call
  executes entirely sequentially as before. `preflightToolCall` (including `BeforeToolCall` and
  `permissions.Manager` checks) always runs sequentially in the loop goroutine before tool goroutines
  start; `role:"tool"` messages are appended strictly in the original `ToolCalls` order regardless of
  completion order. Subagent concurrency is capped by an `AgentSystem` semaphore (`subSem`, capacity 4)
  acquired before `Storage.CreateSession` and held for the whole child `Run`: a pre-canceled `ctx` returns
  `ctx.Err()` and creates no child session. Pool-starvation guard: a nested `delegate` called from a
  context that already holds a slot of this `AgentSystem` (private context marker `subSemHeldKey` →
  `*AgentSystem`) does **not** acquire a second slot and never waits for the pool — the whole nested
  branch is accounted for by the ancestor's slot, so slot-wait deadlock is impossible for any
  `max_delegation_depth`/width; root-level delegations still take one slot each (≤ 4 concurrent
  subagents) exactly as before. Subagent events stay serialized by `eventMu`; fullscreen TUI
  receives them through its `events` channel in the main loop. Streaming `assistant_delta` events from
  subagents (`Depth > 0`) are filtered out in `AgentSystem.Run`'s `emit` before `eventMu` — the TUI has a
  single `streamIdx` per session, so parallel subagent deltas would otherwise glue into each other's
  blocks. Subagents still stream inside `RunAgent`, but their complete answers and intermediate replies
  reach UI/events as atomic `assistant_text` events with the subagent `Role` (and tools as
  `tool_start`/`tool_result` with that role), so each subagent answer renders as its own block and is never
  overwritten by another subagent's deltas or split by foreign tool events. Direct `RunAgent` callers and
  root turns (`Depth == 0`) stream `assistant_delta` unchanged.
- Workflow (`orchestrator_smart` prompt): plan → worker → reviewer → up to 2 worker revision rounds → escalate
  to worker-very-smart (up to 2 rounds) → otherwise return to the user with exact file/line, blocking finding
  and reason. The smart prompt also tells the orchestrator to delegate broad read-only code search to `explore`
  (independent `explore` assignments can be batched in parallel; writing subagents run sequentially). The simple
  `orchestrator` prompt has no escalation and no `explore`: worker ≤ 2 rounds, then report to the user.
- All built-in prompts share a pi-style assistant base (`internal/roles/prompts.go`: `assistantRules`,
  `assistantBase`): preamble ("You are a coding assistant running inside ARES, a coding agent harness." / RU
  equivalent), concise rules (read before edit, minimal complete change in code style, safety/secrets,
  path guards, workspace vs ARES root, grep/glob instead of shell search, conditional
  `self_write`/`workspace_write`, knowledge tools, `integrations_list` and `usage_stats` when available
  to the role, `Be concise in your responses`, `Show file paths clearly when working with files`,
  reply in the user's language, ask the user when ambiguous), then a role block (`roleSection`). Both
  orchestrator blocks (`orchestratorSection`, used by
  `orchestrator_smart` and `orchestrator`) state that the orchestrator must analyse, verify facts and
  coordinate rather than implement the main work: it may read/search code, run tests/scripts (`shell_exec`)
  and make targeted edits (`edit`), but delegates implementation to the worker via `delegate`. They note
  that `self_write`/`self_commit`/`self_reset` are absent; orchestrator efficiency rules forbid routine
  git status/log/diff checks, per-step `usage_stats`/`self_checks`, per-step knowledge writes/re-reads, ask
  for one complete worker assignment (including docs/changelog), let the orchestrator fix docs/changelog-only
  leftovers itself without a new full reviewer cycle, and avoid trifle questions in autonomous tasks.
- Evolution instructions (evolution branch rule, `self_branch`/`self_checks`/`self_commit`/`self_reset`/
  `self_push`/`self_merge`, `self_trial`, `evolution_setup` rebuild readiness, docs/changelog/readme/AGENTS
  rules, `integrations/`, "evolution is an extra mode" framing, role branch/push restrictions) live in
  `evolutionBlock` and are appended only when `PromptOptions.Evolution` is true (`AgentSystem.Run` passes
  `Evolution: config.IsRepoDir(ctxSnap.RootDir)`); outside an ARES repository the prompt contains no
  evolution instructions and `evolutionPromptLine` returns `""` without calling `evolve.Check`.
- Round limits and escalation live only in the orchestrator prompts (LLM-driven). Enforced in code:
  path guards and write-protected dirs (not configurable), delegate target/depth/role checks,
  `self_branch` create/switch role restriction (`orchestrator_smart`, `orchestrator`, `plan`, `reviewer`
  and `explore` can only use `current`/`list`), `self_commit` refuses direct commits on `main`/`master`,
  `self_merge` runs checks on the merged tree before the merge commit (aborts on conflict/red checks),
  `knowledge_write` and `knowledge_sync` are sequential, per-role max_steps.
- Events with `role`: `assistant_delta` (streaming text chunks before the final answer), `assistant_text`,
  `tool_start`, `tool_result`, `subagent_start`/`subagent_end`, `retry` (`attempt`, redacted `message`),
  `done`, `error`; `OnEvent` callback. Headless `run --mode text` prints `[role]` lines for final answers
  (deltas ignored) plus `retry` lines (`event.retry`) and a final usage summary; `--mode json` and RPC emit
  `assistant_delta` and `retry` too; TUI shows retries via `tui.eventRetry` (`eventText` retry case) and the
  web UI via its `app.js` `retry` branch (localized `state.t.retry` label, `#attempt`, redacted message).
- The agent system may auto-compact the session before a turn AND between steps of a long turn (through
  `PrepareRequest`, just before each LLM request; stored sessions only, not `--no-session`; at most 3
  mid-turn compaction attempts per run including failed summaries — a failing summary LLM never fails the
  turn (best effort) but still spends one of the 3 attempts, so a broken summary model cannot fire on
  every step; plus the pre-turn one; mid-turn is checked from the second request of a turn and re-fires
  only when the request estimate (messages including the system prompt + tool schemas) has grown again
  above its value right after the previous successful compaction and is still over the threshold).
  Code-side, all roles: assistant turns and delegated subagents alike; see `internal/agent/compaction.go`.
  The estimate includes the system prompt, history, `RawContent` (Anthropic thinking blocks) and tool JSON
  schemas; `estimateTextTokens` is a stdlib heuristic: pure ASCII `(len+3)/4` (≈1 token per 4 runes, as
  before), CJK/emoji ≈1 token/rune, other non-ASCII (Cyrillic etc.) ≈0.6 token/rune — text without any
  non-ASCII bytes keeps the old result exactly; `first_kept_id` is aligned to the start of a tool batch so
  the kept history never begins with an orphan `role:"tool"` message. Not driven by prompts.

### Configurable agents (`agents.json`) and legacy `roles.json`
- Lookup: `ARES_AGENTS_FILE` (must exist; relative to the settings dir) → `<settings dir>/agents.json` →
  `<ARES_DATA_DIR>/agents.json`; no file → built-in agents plus legacy `roles.json`. Full schema, examples and
  validation rules: [config user guide](config.md), "Agents (`agents.json`)".
- `agents.json` is strict JSON (unknown fields rejected): `default_agent` (default `orchestrator_smart`;
  the primary agent for `ares run` and new sessions) and `agents.<id>`: `description`, `mode`
  (`primary`|`subagent`|`all`; default `primary` for a new custom agent), `model` (string
  `"presetID/modelID#effort"` or object `{"preset","model","thinking"}` or null), `thinking` (overrides
  `#effort`), `system`, `tools` (`"*"` or list), `can_delegate`, `delegate_to`, `max_steps` (alias
  `steps`; `0` = unlimited), `provider` (`openai` | `anthropic`), `base_url`, `api_key_env`, `hidden`, `disabled`.
  `(*roles.Config).IsPrimaryRole(name)` is true when the role exists and has mode `primary` or `all`
  (hidden primary agents count; subagent-only roles are false); every primary-session check accepts any
  primary-capable agent's session and runs it under its own saved role (`session.Role`) with that agent's
  config/model/prompt — `PrepareRun`/`ares run --session`/`--continue` (newest primary-capable)/`--fork`,
  RPC, TUI `/sessions` list/use/import and web `POST /api/sessions/{id}/messages`. Legacy sessions with
  role `orchestrator` stay usable as the simple orchestrator; the storage/import default role
  `orchestrator` remains a valid primary-capable agent.
- TUI agent selection and model/effort editing: `Shift+Tab` (fullscreen) and `/agent [list | <name>]`
  (both modes) switch the session's saved role (`Session.Role`) among primary-capable agents
  (`IsPrimaryRole`; hidden primary agents allowed, subagent-only roles rejected; `plan` allowed) via
  `Runtime.SwitchSessionAgent(sessionID, agentName)` (fullscreen, line mode and tests use one path): it
  persists the role (`UpdateSession`, `updated_at` bumped) and, when the role changed, appends a
  `model_change` reset marker (`reset: true`, `Store.ResetSessionModelOverrides`) to the active branch so
  inherited session-level `model_change`/`thinking_level_change` overrides no longer shadow the new agent's
  model/effort; the reset marker becomes the session leaf, history messages stay in `GetMessages`, and a
  later explicit `/model`/`/thinking` records a new override that works again. Same-agent selection writes
  nothing. Editing the agent's model in Agent settings resets overrides too when that agent is the current
  session's role. New sessions still use `rt.Primary`. The fullscreen `/agent` →
  "Agent settings…" dialog edits per-agent `model`/`thinking` in `agents.json` via
  `internal/roles/agents_file.go` helpers: `AgentsFilePath(settingsDir, dataDir, env)` (existing
  `ARES_AGENTS_FILE` → `<settingsDir>/agents.json` → `<dataDir>/agents.json`; absent → returns
  `<settingsDir>/agents.json` for creation), `SetAgentModel(path, agentID, model, effort)` (`model` =
  `"preset/model"`, optional `thinking`; preserves other agents/raw fields via `map[string]json.RawMessage`
  and writes atomically) and `ResetAgentModel(path, agentID)` (removes `model`/`thinking`, no-op when absent).
  After the write `PersistSettings(nil, nil)` reloads roles/config; on a reload error the previous file is
  restored (newly created file removed) and runtime roles stay unchanged. Warning: creating `agents.json`
  switches from legacy `roles.json`-only semantics to `agents.json` precedence rules. In the fullscreen TUI
  custom agents are created via `/agent` → "Agent settings…" → "+ Add agent…" (a step-by-step wizard: id,
  description, mode, model, system prompt, tools preset or manual toggle list, `can_delegate` for
  primary/all; saved by `roles.AddAgent` → `roles.ValidateAgentsContent` → `PersistSettings(nil, nil)` with
  file rollback and the lost-primary-role guard; on a saving error the wizard reopens the confirmation step
  with the entered data kept) and deleted there via "Delete agent" (non-built-in agents only; `roles.DeleteAgent`,
  built-ins are refused with `roles.error.agentBuiltinDelete`; only the `agents.<id>` entry in `agents.json`
  is deleted — an agent defined only in legacy `roles.json` yields `tui.agent.deleteNotInFile` instead of a
  false success).
- Model resolution: `presetID` is looked up via `providers.Load(settingsDir)` (built-in presets +
  `models.json`, case-insensitive) and supplies the preset API, base URL, model and `RoleConfig.ProviderID`
  (canonical preset id — the `provider_keys` bucket for role keys); `#effort` sets the reasoning effort;
  explicit `thinking` wins. Explicit `provider`/`base_url` override preset values: `provider` is an API type
  (`openai`/`anthropic`) or a provider preset/`models.json` id (`alibaba`, `deepseek`, ...). An API type
  without `base_url` clears the preset-derived base URL so the provider default applies
  (`"opencode-go/kimi-k3"` + `provider: "anthropic"` → `https://api.anthropic.com`) and clears `ProviderID`;
  a provider id sets `ProviderID`, `provider = preset.API` and, without `base_url`, the preset base URL (not
  cleared); an explicit `base_url` still wins while `ProviderID` stays (proxy to a known provider). Unknown
  provider → localized error (`roles.error.agentProviderIDUnknown`). Per-role `ARES_<ROLE>_PROVIDER` clears
  `ProviderID`. A model without `/` is the model name with defaults; legacy `roles.json` `provider` semantics
  are unchanged (`openai`/`anthropic`); unknown preset → localized error.
- Fallback models (`agents.json` `"fallback": ["preset/model#effort", ...]`, max 8, validated at load against
  preset ids/effort; localized `roles.error.agentFallbackTooLong`/`agentFallbackDuplicate`/`presetNotFound`/`agentThinking`, no nested
  fallback; preserved by `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent`; edited in the TUI via
  `/settings` → Fallback and Providers → Models → "Add to fallback"/"Remove from fallback"
  (`roles.SetAgentFallback`, same `agents.json` schema; ≤8, unique, order preserved); `RoleConfig.FallbackModels`):
  `roles.ResolveFallbackModels(list, base, lang)` returns candidate `RoleConfig`s (`APIKey`/`APIKeyEnv`/nested
  fallback cleared; `"model"` keeps the base provider/base URL/`ProviderID`) — it loops over
  `roles.ResolveModelSpec(presets, base, spec, lang)`, the exported single-spec helper (`parseModelString` +
  `applyModelSelection`, same clearing) used by `ares eval` for `--models`. `AgentSystem.Run` builds
  `[]FallbackLLM{Provider, Model, ReasoningEffort, Label, LLM}` for the effective run config (`runCfg` after
  session overrides): skips a candidate equal to the primary model, resolves each candidate's key via
  `AgentSystemOptions.ResolveFallbackKey` (wired by `Runtime.NewAgentSystem` to
  `Runtime.ResolveFallbackKey(role, fb, baseAPIKey, baseProvider, baseBaseURL)`): a candidate on the SAME
  provider/endpoint as the base role inherits the base role's resolved key (`runCfg.APIKey`, including
  `api_key_env`/`ARES_<ROLE>_API_KEY`); a candidate on ANOTHER endpoint uses
  `resolveRoleKeyOpts(..., useRoleKeyEnv=false)` — global `AI_API_KEY`/`ARES_API_KEY`, its own
  `ProviderID`/`MatchIn`/`KeyEnvList()` bucket, never role-level `api_key_env`/`ARES_<ROLE>_API_KEY`
  (fail-closed `""` on resolver errors). Without `ResolveFallbackKey` (bare `AgentSystem` tests) the old path
  is kept (`ResolveAPIKey`, or the same endpoint inherits `runCfg.APIKey`). The key is registered and a
  candidate whose preset has `NeedsKey` without a key is skipped (when no `LLMFactory`); `Label` is `preset-or-ProviderID/model`
  (`security.Redact`). `RunAgent` switches inside the same turn (no second user message): `callWithLLM` is
  parameterized by client; fallback is tried only when `!primaryEmitted`, `ctx.Err()==nil`,
  `isFallbackEligibleError` (429/5xx/network/timeout via `isTransientLLMError`, HTTP 401/402/403/404, or a
  money/quota message via `isBalanceOrQuotaError` in any status: `insufficient_balance`, `insufficient_quota`,
  `quota`, `credit balance`, `billing`, `payment required`, `arrearage`, `欠费`, `余额不足` …; HTTP 402 is not
  transient and skips retries; not a plain 400, not overflow, not context cancel) and the primary retries are
  exhausted. Fallback attempts use at most
  `min(MaxRetries, 2)` retries each; the first success sets `activeLLM/activeProvider/activeModel/
  activeEffort` for the rest of the turn, emits `EventFallback` (`Type:"fallback"`, `Message: label`, `OK`),
  and usage records use the fallback metadata; later failures in the same turn do not try another fallback
  (`fallbackSwitched`). Streamed deltas from any failed attempt stop fallback (`emittedAny`) so partial text
  is never duplicated: a candidate that emitted deltas and then failed ends the chain and the returned
  `EventError`/error is that candidate's own error wrapped with its label (`fallback <label>: <err>`, not the
  primary error), while the streamed text is saved as a partial assistant message; when every candidate fails
  without deltas the returned error wraps the primary error and each failed candidate
  (`primary; fallback <label>: <err>`, multi-`%w`), so `errors.Is`/`errors.As` for the primary keep working.
  `format.go`/`cli.go` print the
  `fallback` event via `tui.eventFallback`/`event.fallback`.
- Provider probe/import (`internal/app/provider_probe.go`, `opencode_import.go`, `internal/providers/
  models_file_write.go`): `Runtime.ProbeProvider(ctx, providerID, model)` loads `providers.Load`, resolves the
  provider's own key via `ResolveRoleAPIKey` (registers secret), applies the model's runtime settings from
  `providers.ResolveModelRuntimeSettings` (`headers`/`bearerAuth`/`maxTokensField`/`disableReasoningEffort`/
  `ThinkingLevelMap`/`PromptCaching`, headers already `${VAR}`-interpolated by `Load`) and reuses
  `probeSelfConfigModel` (minimal `MaxTokens: 8`, timeout ≤60 s; `self_config` probes keep `Runtime == nil`);
  returns `ProviderProbeResult{ProviderID, Provider, Model, BaseURL, OK,
  LatencyMs, Error, KeySource, KeyName, KeyHint}` with `Redact`+`MaskURLSecrets` on URL/error and only safe key
  name/`…last4`/env name (never the secret). `probeSelfConfigModel` always attaches `llm.WithSessionID`
  (`SessionID` from the target, else a fresh `"ses_probe_"+fsutil.RandomHex(8)`), so every probe sends
  `x-opencode-session`; an explicit `x-opencode-session` header from `models.json` is not overwritten
  (`llm.Client` sets the header only when absent). `Runtime.ProbeProviderWithKey(ctx, providerID, model,
  apiKey)` probes a candidate key (trimmed; empty delegates to `ProbeProvider`): the candidate is used
  instead of `ResolveRoleAPIKey`, registered with `security.RegisterSecret` before any request/error text,
  returns `KeySource: "candidate"` (empty `KeyName`/`KeyHint`) and is NEVER stored in the DB or settings.
  `Runtime.ProbeProviderWithKeyAt(ctx, providerID, model, baseURL, apiKey)` is the same with an explicit Base
  URL (the Connect flow checks the endpoint typed on its Base URL step before saving). For OpenCode Go
  (`p.ID == "opencode-go"` or an `opencode.ai` URL with the path segment `/inference/go` — exactly
  `/inference/go` or `/inference/go/...`, not `/inference/go-something`) the shared probe helper
  first performs a free `GET <prefix>/inference/go/v1/usage` (built from the Base URL by
  `openCodeGoUsageURL`, timeout `min(LLMTimeout, 15 s)`, `Authorization: Bearer <key>`, `User-Agent`,
  `x-opencode-session`): `401` returns `OK=false` with the localized `app.probe.go401` message immediately,
  `403` returns `OK=false` with `app.probe.go403` plus the server message excerpt (JSON `error.message`/
  `message`, `Redact`+`MaskURLs` first, then `CutRunes(300)`); both skip the chat probe (no tokens spent).
  Any other status (200, 404 on a proxy, ...) or a network error falls back to the chat probe. The 401/403
  chat error hint from `llm.newHTTPError` is localized by `ARES_LANG` (`llm.authKeyHint*`, always contains the
  literal `AI_API_KEY` and points to the Providers menu / provider env / `x-api-key` for anthropic).
  `PreviewOpenCodeImport(path)` parses JSONC (`stripJSONC`: comments
  and trailing commas outside strings, 8 MiB limit, regular file) and returns an `OpenCodeImportPlan`
  (provider previews + warnings + private patches/keys, sha256 of source) without writing anything;
  `ApplyOpenCodeImport(plan)` rejects a changed source, rebuilds and validates merged `models.json` through
  `providers.BuildMergedModelsJSON(settingsDir, patches)` (field-by-field merge over raw JSON objects, unknown
  top-level keys/existing fields preserved, validation via `applyModelsData` — the same path as `Load`;
  `ExistingProviderFields`/`ValidProviderID` exported), atomically writes `models.json` 0600 (rollback on
  failure), saves literal keys encrypted via `SaveProviderKey` (never into `models.json`) and calls
  `RefreshProviderKeys`; `NewAgentSystem` reads `providers.Load` per creation so imported providers apply
  immediately. Mapping: `npm` containing `anthropic` (or id `anthropic`) → `api: anthropic` else `openai`;
  `options.baseURL` (fallback `baseUrl`), trimmed preset base URL when absent; `{env:VAR}` key → `keyEnvs`
  merge; headers `{env:VAR}` → `${VAR}` (ARES `Load` interpolation); literal secret headers skipped with a
  warning naming only the header (`isSecretHeaderName`: header name contains `authorization`/`api-key`/
  `api_key`/`apikey`/`token`/`secret`/`cookie`/`password`/`private-key`/`privatekey`, e.g. `X-Goog-Api-Key`,
  `Proxy-Authorization`, `Cookie`, `X-Auth-Token`), while templated `${VAR}`/`{apiKey}` values are kept;
  `OpenCodeImportPlan.String()`/`GoString()` never print `dbKeys`; `{file:...}` key refs and disabled
  providers/new providers without base URL/models skipped with warnings; models get `context`/`maxTokens`/
  `cost` (`input`/`output`/`cacheRead`/`cacheWrite`, USD per 1M tokens — OpenCode/models.dev units) copied
  as-is; `defaultModel` from top-level `"model": "<ocID>/<model>"` or the first sorted model (existing/builtin
  default when there are no models).
- File snapshots, revert and diff (package `internal/snapshots`, `internal/tools/builtin`, `internal/app/revert.go`):
  - `tools.ToolContext` carries `RootSessionID`, `TurnID`, `TurnBaseLeafID` (snapshot group; empty = snapshots
    off, e.g. ephemeral or direct tool tests) and `ReportDiff func(tools.FileDiffReport)` (`Tool`/`Path`/`Diff`).
    `RunOptions` has a private `turnGroup *turnGroup{rootSessionID, turnID, baseLeafID, enabled}`: a root `Run`
    creates it (fresh `fsutil.RandomHex(8)` turn id; `BaseLeafID` = session leaf before the turn, re-read after
    the turn lock) only when `!Ephemeral && session.ID != "" && Storage != nil && Ctx.DataDir != ""`;
    `delegateTool.Execute` passes the parent's `tctx` group to the child `Run` (ephemeral parent → empty fields
    → `enabled:false`, so no `snapshots/` directory is created), and `runCtx` always resets the three fields
    before applying the group and sets `ReportDiff` to `emit(AgentEvent{Type: EventFileDiff, Role: role,
    Name: security.Redact(path), Result: security.Redact(diff), OK: true})`.
    `RunOptions.RootDir` is an explicit per-turn tool `RootDir` override: when non-empty,
    `upgradeRootDir()` is skipped for that turn (so `s.Ctx` is not mutated and a non-repo root is not
    replaced with the ARES sources repository) and `ctxSnap.RootDir` is set to it once right after
    `toolContextSnapshot()`, so the tool context, system prompt and workspace fallback all see it; empty =
    previous behaviour. Used by `ares eval` (and covered by `TestRunExplicitRootDirSkipsUpgrade`);
    eval runs also filter the 6 excluded tools (`self_config`/`go_sdk`/`evolution_setup`/`self_trial`/
    `shell_exec`/`web_fetch`) and every `mcp_*`/`plugin_*` tool out of `AgentSystemOptions.Tools`, build the
    `Runtime` with `app.Options.DisableMCP: true` and `DisablePlugins: true` (no MCP servers from `mcp.json`
    and no plugins from `<settingsDir>/plugins` are started or contacted, `MCP == nil`, `Plugins == nil`)
    and set `CanDelegate=false`/`DelegateTo=nil` on every role of the isolated roles copy (a user's
    `rt.Roles` is untouched), so no subagent `Run` can start with an empty `RootDir` and `upgradeRootDir`
    cannot redirect it outside the scenario folder.
  - `edit`/`self_write`/`workspace_write` share the per-path mutex `withPathWriteLock` (`write_lock.go`; order:
    path lock → `snapshots.Store.mu`). `edit` reuses the already-read `rawBytes` for `Capture` (no second disk
    read); `self_write`/`workspace_write` read the pre-image once (≤ `snapshots.MaxSnapshotFileBytes` = 8 MiB)
    inside the lock when the file exists, and pass `existed=false` for new files. `Capture` is called after all
    guards, before `WriteFileAtomic`; on oversized/unreadable pre-image the tools call `MarkIncomplete`
    (edit between 8 and 16 MiB gets `Incomplete` from `Capture`) and still write the file. `ReportDiff` is
    emitted only after the path lock is released; the tool result string for the model is unchanged.
  - `snapshots`: `<dataDir>/snapshots/<rootSessionID>/turn-<turnID>/` with `meta.json` (`version:1`, `id`,
    `root_session_id`, `base_leaf_id`, timestamps, `incomplete`, `files[]` of `FileMeta{Root, Rel, Abs, Existed,
    Perm, Size, SHA256, Blob}`) and `blob-<sha256>.gz`; `GetStore(dataDir)` is one shared `*Store` per dataDir
    (`sync.Map`, `mu` serializes disk cache `metas`/`seen`). Components are validated (`rootSessionID` =
    `^[A-Za-z0-9_-]{1,128}$` matching storage IDs; `turnID` `^[A-Za-z0-9_-]{1,80}$`; blob name
    `^blob-[0-9a-f]{64}\.gz$`). `Capture` de-duplicates the first touch per `Abs`, builds `nextMeta` → writes
    the blob → writes `meta.json` atomically (0600, dir 0700) → updates cache/seen only on success; files > 8 MiB
    set `Incomplete` without a `Files` entry; pruning on a new checkpoint keeps ≤ 20 `turn-<16hex>` dirs
    (never the current one and never foreign files). `List`/`GetMeta` read from disk (normalize ID/Root ID
    from the validated path), `ReadBlobData` checks size ≤ 8 MiB, blob regex, exact decompressed size and
    sha256 before returning data.
  - `Runtime.ListSessionCheckpoints`, `LatestCheckpointByBaseLeaf` and `RevertSessionCheckpoint` live in
    `internal/app/revert.go` (`RevertResult{CheckpointID, BaseLeafID, FilesRestored, FilesRemoved, Skipped,
    Incomplete}`): load session/meta → non-blocking `AcquireSessionTurnLock` (before file work/`Storage`;
    `storage.sessionBusy` on a running turn) → re-read session → trusted roots =
    `Storage.EffectiveWorkspaces(sessionID)` + `Tctx.WorkspaceDir`/`Workspace`/`RootDir` (never `fm.Root`) →
    validate every `fm.Abs` with `builtin.ResolveInsideRoot` against a trusted root, `IsWriteForbidden` on
    `Rel`/`RealRel`, `IsInsideDir` against `DataDir`/`KnowledgeDir`, read/verify ALL blobs via
    `ReadBlobData` into memory before any write → restore via `WriteFileAtomic` with saved perm / delete only
    regular non-symlink created files via `os.Remove` (dirs/symlinks go to `Skipped`) → only then
    `SetSessionLeaf(BaseLeafID)` (JSONL entries stay). Any pre-validation error or write/remove error returns
    without switching the branch; localized errors in `app.revert.*`.
  - `buildLineDiff(old, new, maxLines, maxRunes)` (`internal/tools/builtin/linediff.go`): normalizes `\r\n`→`\n`,
    splits lines, strips common prefix/suffix, LCS for `len(oldMid)*len(newMid) <= 400000` cells (else whole
    middle as `-` then `+`), collapses unchanged runs > 2*2+1 lines to 2 context lines + `"@@ ... @@"`,
    prefixes `-`/`+`/` `, truncates a single line to 300 runes + `…`, and enforces strict `maxLines`/`maxRunes`
    including `"... (diff truncated)"` (`diffReportMaxLines = 120`, `diffReportMaxRunes = 12000`).
  - `AgentEvent` type `EventFileDiff = "file_diff"` (`Name` path, `Result` diff, `OK:true`) is never passed to
    `Storage.AddMessage`; fullscreen TUI shows an ephemeral `blockDiff` (`+` `RoleSuccess`, `-` `RoleError`,
    `@@` `RoleMuted`; 40 lines collapsed / all in `Ctrl+O`), `format.go` returns `""` for line TUI, `cli.go`
    `printEvent` ignores it in text mode while JSON/RPC writers emit it structurally; `web` ignores unknown
    events.
- Merge and precedence: per-role env `ARES_<ROLE>_*` > `agents.json` > legacy `roles.json` > built-in
  defaults (per field: with `agents.json` present `roles.json` may override any existing agent — a built-in
  or a custom agent defined in `agents.json` — but only fields not explicitly set in `agents.json`; env
  still wins over both). With `agents.json` present the set is built-ins + `agents.json` entries;
  `disabled: true` removes an agent; `roles.json` cannot add agents and `replace_defaults` is ignored.
  Without `agents.json` the legacy `roles.json` semantics are preserved (`primary`, `roles`,
  `max_delegation_depth`, `replace_defaults`, new roles require `system_prompt` + `tools`).
- Validation: a new custom agent requires non-empty `system` + `tools`; ids contain no whitespace or `/`;
  in the TUI, new custom agents are created via `/agent` → "Agent settings…" → "+ Add agent…" (id,
  description, mode, model, system prompt, tools, `can_delegate`; `roles.AddAgent`) and deleted there via
  "Delete agent" (not built-in; `roles.DeleteAgent`, removes the `agents.json` entry only — legacy
  `roles.json`-only roles are reported with `tui.agent.deleteNotInFile`);
  `default_agent` must exist, not be disabled/hidden and have mode `primary`|`all`; `delegate_to` targets must
  exist, not be disabled and have mode `subagent`|`all` (a `primary`-only agent cannot be delegated to, a
  `subagent`-only agent cannot be primary); `hidden` hides an agent from pickers/subagent lists and default
  delegation lists but it stays runnable and delegable by explicit name; `PrimaryAgents()` returns the
  ordered non-hidden `primary`/`all` agents.
- `delegate_to`: default for a delegating custom agent = all other non-hidden agents with mode
  `subagent`|`all`; explicit `[]` means nobody; targets are validated.
- `tools`: names of registered tools, validated after the tool list (including integrations) is built;
  unknown name → load error; `"*"` — all registered tools except `delegate`; `delegate` must not be listed
  (controlled by `can_delegate`). An explicit `tools` list in `agents.json` (without `"*"`) sets
  `ToolsStrict`: a strict allowlist that does not add MCP/plugin/integration tools automatically (exact
  `mcp_*`/`plugin_*` names and prefix patterns `mcp_<prefix>*`/`plugin_<prefix>*` are supported — the prefix
  before `*` is literal, use `_` for a server/plugin: `mcp_github_*`, `plugin_ponytail_*`; `mcp_*`/`plugin_*`
  names are tolerated by validation).
  Without an explicit `tools` (built-in agents, legacy `roles.json`) integration/MCP/plugin tools remain
  available to all roles as before (the `explore` subagent never gets `plugin_*`); `"*"` keeps "all tools".
- Runtime tool filter (`--tools <list>` of `ares run`/`rpc`/`tui`/`web`): an in-memory restriction of the
  primary role's tools applied after roles are loaded (and re-applied after `PersistSettings` reloads settings
  and roles). It sets `ToolsRestricted` on the primary role: `ToolsForRole` then returns EXACTLY the listed
  tools in the LISTED order (the wildcard is off); non-builtin tools — MCP `mcp_*`, plugin `plugin_*` and
  integration tools — are included ONLY if listed (normal roles keep the old behavior and get all non-builtin
  tools automatically). `delegate` is enabled only when listed; `mcp_*`/`plugin_*` names are tolerated even
  when the server/plugin is absent; other
  roles and delegated subagents are unchanged. Details: [cli-rpc user guide](cli-rpc.md), "Extra flags".
- Model/provider/effort/timeout resolution priority: role env (`ARES_<UPPER_NAME>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT/_LLM_TIMEOUT`;
  uppercase prefix with other characters → `_`: `orchestrator_smart` → `ORCHESTRATOR_SMART`, `build` →
  `BUILD`, `plan` → `PLAN`; `worker-very-smart` also legacy `ARES_VERY_SMART_*`; custom agent `code-reviewer`
  → `CODE_REVIEWER`) > `agents.json` > legacy `roles.json` > global env (`ARES_PROVIDER`, `ARES_MODEL`,
  `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LLM_TIMEOUT`, `AI_API_KEY`/`ARES_API_KEY`) > defaults
  (openai: deepseek-flash / https://api.deepseek.com; anthropic: claude-sonnet-4-5 /
  https://api.anthropic.com; timeout 120 s). API key: `api_key_env` env → `ARES_<ROLE>_API_KEY` → global;
  keys are never stored in `agents.json`/`roles.json` or printed. On top of that, for a
  running session, the latest `model_change`/`thinking_level_change` entries on its active branch override
  provider/model/base URL/reasoning effort in `AgentSystem` (`applySessionSettings`), including its compaction
  and branch-summary LLM calls; a `model_change` that changes provider/base URL clears `ProviderID` and
  re-resolves the API key for the effective provider via the `ResolveAPIKey` option (`Runtime.ResolveRoleAPIKey`;
  stored keys of another provider are never substituted — empty key instead), and a `model_change` with
  `reset: true` resets accumulated overrides; `ares roles` still shows the config-level resolution only.
- `ares roles [--json]` shows each role's resolved `llm_timeout` (seconds) and `provider_id`
  (`RoleConfig.ProviderID`, the key bucket preset id; `ares roles --json` only when set).
- Prompts: built-in default prompts live in `internal/roles/prompts.go` (`assistantRules`, `assistantBase`,
  `roleSection`, `evolutionBlock`, `BuildSystemPrompt`): pi-style assistant base + role block + ARES context
  in `ARES_LANG` (EN primary, RU translation); `evolutionBlock` is added only when `PromptOptions.Evolution`
  is set (RootDir is an ARES repository, `config.IsRepoDir`). A custom `system_prompt` is used as-is + a
  brief runtime block (root, workspace, knowledge, repo provenance, roles, delegation, safety) in
  `ARES_LANG` (+ `evolutionBlock` when Evolution is set); integration prompts are appended in both cases.
  In the fullscreen TUI the per-agent
  custom prompt (`agents.<id>.system`) can be viewed (effective prompt), edited in the external editor and
  reset from `/agent` → "Agent settings…" → agent → "System prompt…" via `roles.SetAgentSystemPrompt`.
  New custom agents (with a required system prompt) are created/deleted from the same TUI settings screens
  ("+ Add agent…" → `roles.AddAgent`, "Delete agent" → `roles.DeleteAgent`, non-built-in only).
- `ares roles [--json]` — source, primary (default `orchestrator_smart`), agents/roles, `mode` (and
  `hidden` in JSON), model/provider/base URL/reasoning effort (no keys), tools,
  can_delegate/delegate_to, max_steps; validation errors → clear message and non-zero exit.

## Cost budget (`StopBudget`), prompt-cache prefix and knowledge auto-context

### Per-turn cost budget
- **Config**: `RoleConfig.MaxCostUSD` (`internal/roles/roles.go`), parsed from `fileAgent.MaxCostUSD`
  (`json:"max_cost_usd,omitempty"`; strict JSON — a non-number is a JSON error) in `applyFileAgent`, which
  rejects `< 0`/`NaN`/`Inf` with the localized `roles.error.maxCostUSD` and sets
  `agentFieldMask.maxCostUSD`. The same `applyFileAgent` path is used by `Load` and `ValidateAgentsContent`
  (so `self_config validate` and the TUI accept it); `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent`
  rewrite only `model`/`thinking` and keep `max_cost_usd`. `config.Config.MaxCostUSD` comes from
  `ARES_MAX_COST_USD` via `nonNegativeFloat` (empty/invalid/negative/NaN/Inf → 0). Precedence in
  `AgentSystem.Run`: `RoleConfig.MaxCostUSD` > `Config.MaxCostUSD` (`0` = no limit; both default to `0`).
- **Tracker** (`internal/agent/budget.go`): private `costTracker{mu sync.Mutex; limit, spent float64}` in
  `context.Context` under the private key `costTrackerCtxKey{}`; `add(c)` ignores `c <= 0`, `overBudget()`
  is `limit > 0 && spent >= limit`. `RunAgentOptions.MaxCostUSD` is the per-turn limit; right at the start
  of `RunAgent` (before any closure) the tracker is taken from `ctx` (`costTrackerFromContext`); if absent
  and `opts.MaxCostUSD > 0` a new one is created and stored in `ctx`. All descendants — `executeToolCall` →
  `delegateTool.Execute` → `s.Run(ctx, ...)` → child `RunAgent` — receive that `ctx`, so a delegated subagent
  **inherits the same tracker** and its limit (the root turn's `max_cost_usd`/`ARES_MAX_COST_USD`); its own
  `opts.MaxCostUSD` is ignored while a tracker is inherited. Each new root `Run` starts from a fresh `ctx`
  (Background from the caller) → a fresh tracker with `spent = 0`.
- **Accounting**: on every successful LLM response the loop adds `response.Usage.CostUSD` to the tracker
  (`if budget != nil && response.Usage != nil { budget.add(...) }`), independently of `opts.OnUsage` — the
  same `CostUSD` that is recorded to `Storage.AddUsage` for the main steps of the `RunAgent` loop and its
  subagents. Summary calls made by auto-compaction outside that loop (`compaction.go` records them via
  `Storage.AddUsage` directly) are **not** added to the tracker, so after an auto-compaction
  `UsageStats.Totals.CostUSD` can exceed the tracker `spent` by the cost of those summary calls.
- **Stop**: at the top of each `for` iteration in `RunAgent`, **before** `steps++` and `prepareRequest()`
  (mid-turn auto-compaction), `if budget != nil && budget.overBudget()` emits one
  `AgentEvent{Type: EventDone, Role: role, Steps: steps, StopReason: StopBudget}` and returns
  `&RunAgentResult{Messages: added, StopReason: StopBudget, Steps: steps}, nil` (`StopBudget = "budget"`).
  No extra LLM call and no `PrepareRequest` happen after the limit is reached; all tool results of the
  previous step are already pushed (paired `tool_call` → `tool`), so the history stays valid; `Run` returns
  `(&RunOutcome{..., StopReason: StopBudget}, nil)` — a soft stop, not an error.
- **Events/exit codes**: `delegateTool` returns the localized `agent.subagentBudgetNote` (plus `outcome.Text`
  when non-empty) when `outcome.StopReason == StopBudget`; `EventSubagentEnd` already carries
  `outcome.StopReason`. `cli.go` (`printEvent`) prints `event.doneBudget`/`event.subagentEndBudget`,
  `tui/format.go` (`eventText`) prints `tui.doneBudget`/`tui.subagentEndBudget`; `ares run` returns exit
  code `2` for any non-`StopFinal` outcome.

### System prompt order (prompt cache) and knowledge auto-context
- `roles.PromptOptions.VolatileLines` (plus `RepoInfo`, `TaskInfo`) are rendered **last** in
  `BuildSystemPrompt`, after the stable `base` (prompt + `contextLines` without `RepoInfo`/`TaskInfo`, with
  stable `ExtraLines`: workspace/skills lines) and after `ExtraPrompts` (integration prompts + `AGENTS.md`
  context blocks). The volatile tail is `\n\n` + `Current turn context (may change between turns):` /
  `Контекст текущего хода (может меняться между ходами):` + `\n` + lines (`- <RepoInfo>`, `TaskInfo` lines,
  `VolatileLines` verbatim); with no volatile lines the result is exactly the stable part.
  `AgentSystem.Run` passes `VolatileLines: []string{s.evolutionPromptLine(ctx)}` and
  `Evolution: config.IsRepoDir(ctxSnap.RootDir)` and keeps `RepoInfo`/`TaskInfo` as before — so a new
  commit/branch, task or evolution status only changes the prompt tail, keeping a long common prefix for
  prefix-based provider prompt caches inside and across turns. When `Evolution` is false the stable base
  has no evolution block; `evolutionPromptLine(ctx)` returns `""` for a non-repo RootDir without calling
  `evolve.Check` (no rebuild line).
  Prompt build honors the turn ctx: `Run` returns the ctx error before creating a session (no turn
  lock) and again before any LLM call when `ctx.Err() != nil` after prompt build;
  `evolutionPromptLine(ctx)`/`repoPromptLine(ctx)` return `""` and do not cache a canceled result;
  `evolve.Check(ctx, ...)` uses `sdk.StatusCtx(ctx, ...)` (`versionOfCtx` inherits ctx cancel);
  `buildinfo.resolveGit` does not cache a result computed under a canceled ctx.
- After `BuildSystemPrompt`, `Run` (root, non-ephemeral, `depth == 0`, `Config.KnowledgeAutoContext`,
  non-empty `KnowledgeDir` and `input`) calls `knowledge.New(dir).SearchRelevantCtx(ctx, input, 3)` (best-effort;
  errors ignored, the scan stops on cancel) and appends `buildKnowledgeContextBlock(notes, lang, 1500)` to the end of `systemPrompt`:
  `<knowledge-context>\n<header>\n\n### <title>\n<snippet>...\n</knowledge-context>`. The block is fixed for
  the turn and never written to `Storage`; it is included in the system prompt token estimate.
  `SearchRelevant` is local BM25-lite (`k1=1.5`, `b=0.75`, `idf=ln(1+(N-df+0.5)/(df+0.5))`) with RU/EN stop
  words, `matched >= 2` or a single long (`>= 6` runes) term confirmed by title/`tf >= 2`, scan cap 300
  notes/4 MiB, ≤3 notes, ≤1500 runes, `security.Redact` and tag stripping. Details: [sessions.md](sessions.md),
  "Knowledge auto-context".

## Workspace, usage, web_fetch
- `--workspace <dir>` (default cwd; `ARES_WORKSPACE`; must exist; normalized to absolute) = task workspace,
  separate from the ARES repository. `workspace_list/read` (orchestrator, reviewer, workers) and
  `workspace_write` (workers only) are restricted to the workspace (lexical + real path; symlink/junction
  escapes denied; Windows case-insensitive, and on Windows each component is normalized as Win32 opens it —
  trailing spaces/dots stripped, 8.3 short names expanded — so `.git `, `.git.` or `NODE_M~1` are rejected
  too; long-path Win32 lookups use a `\\?\`/`\\?\UNC\` prefix per the Win32 contract); write forbidden to `.git`, `.env*` (any name starting with
  `.env`) and the actual dataDir/knowledgeDir (real paths, including junction intersections); atomic writes,
  parent dirs created. `self_write`/`workspace_write`/`edit` preserve the existing file's permission bits
  (new files 0644). `self_read`/`workspace_read` stream the file line by line and return at most 1000 lines
  and 30 000 characters of body per call (whole lines only), with a continuation hint
  `start_line=<next>`; there is no "range too large" error — pass `start_line` to page through; NUL-binary
  files are rejected. `shell_exec` runs in the workspace by default; explicit `cwd` must exist and be inside
  the workspace OR the ARES root (guards as above); a non-zero exit code or timeout is a tool error
  (`Error: exit code: ...`, `isError: true`) with redacted/masked output; output is capped at 30 000 runes
  (head 25% + tail 75%); timeout errors explicitly include `timeout_ms=<N>`; cancelled runs are marked as
  cancelled; on Windows PowerShell runs with UTF-8 output and `$ProgressPreference='SilentlyContinue'`.
  Process output buffers are bounded (4 MiB per stream: first 512 KiB + last 3.5 MiB); on Unix the child is
  started in its own process group (`Setpgid`) and a timeout/cancel kills the whole group (plus a direct
  `Kill` fallback for processes not started in their own group).
- **Background shell (`shell_exec(background: true)`) and `shell_process`**: `shell_exec` accepts an
  optional boolean `background` (default `false`). `background: true` validates `command` and `cwd` with
  the same `resolveShellCwd` guards and the same `shellCommandArgs` shell as the normal mode, but starts
  the command in the background without waiting and returns `background process started (id: <hex>)`
  (16 hex chars). `timeout_ms` is ignored for background runs; an already cancelled turn context returns
  an error without starting anything, and a missing `ToolContext.BgShells` returns an error. The turn
  context after the start does **not** own the process: commands use `exec.Command`, not
  `exec.CommandContext`, so cancelling one turn does not kill a background process. `shell_process({id,
  action?})`: `id` is required, `action` is `"output"` (default) or `"stop"`. `output` returns the first
  line `status: running` or `status: exited (exit code: N)` plus the recent combined stdout+stderr tail
  (secrets masked with `security.MaskURLSecrets(...)` before truncation, output capped at
  30 000 runes plus a short truncation note with head 25% + tail 75%) — reading a running or already
  finished process (including a non-zero exit code) is a **successful** result with the status in the
  text. `stop` terminates the process tree/group (`killProcessTree`: `taskkill /T /F` on Windows,
  `Kill(-pid, SIGKILL)` + `Kill()` on Unix) and returns the exited status; it is idempotent for an
  already finished process. Tool errors (`isError: true`) are returned only for an empty/unknown `id`,
  an unknown `action` or an unavailable manager. `ExecutionMode` is empty (parallel; the manager is
  mutex-protected). **Lifecycle** (`internal/selfupdate/bgproc.go`): each `Runtime` owns one
  `*selfupdate.BgManager` exposed as `ToolContext.BgShells` (`tools.BgShellRunner` interface; `tools`
  does not import `selfupdate` and vice versa; `toolContextSnapshot` copies the whole `ToolContext`
  value, so agents and subagents share the same manager). Limits are internal constants (no new env
  variables): at most 16 simultaneously running processes per manager (limit check and `cmd.Start()` are
  atomic under the manager mutex), at most 128 retained records (oldest already-exited records are
  evicted first, live ones are never removed), one shared 4 MiB ring buffer for stdout+stderr (fixed
  memory, chronological tail) and exactly one `cmd.Wait()` in a goroutine (`exited`/`exitCode` are
  written under the record mutex before `done` is closed). `Runtime.Close()` calls the idempotent
  `BgManager.CloseAll()` (`sync.Once`): it closes the manager for new starts and kills all live
  processes in parallel with a common wait timeout. `Runtime.Close` is called by every interface (TUI,
  `run`, RPC, web), so a normal ARES exit stops all background processes; a hard kill of the ARES
  process itself (`SIGKILL`/Task Manager) cannot run `CloseAll`, so the OS may keep its children alive.
  `shell_process` is in `roles.BuiltinToolNames` and `readTools`, available to the roles that have
  `shell_exec` (`build`/`worker`/`worker-very-smart` get both via read tools and their own lists;
  `plan`/`reviewer` read-only prompt-governed like `shell_exec`) and **not** to `explore`; it is
  excluded from `ares eval` together with `shell_exec`; permission rules address it by tool name
  `shell_process` (or `*`).
- Usage: every successful LLM call appends a record to `$ARES_DATA_DIR/sessions/<sessionID>.usage.jsonl`
  (the usage file is capped at 1 MiB: the oldest records are rotated out)
  (session_id, role, provider, model, reasoning_effort, prompt/completion/reasoning/total tokens, duration_ms,
  timestamp, cache fields). `usage_stats({})` (all roles, read-only) returns compact JSON aggregated over the
  current session and all descendant sessions recursively (totals, by_role, by_model, by_provider,
  by_reasoning_effort, started_at/ended_at). Headless `run` prints a final usage summary.
- `web_fetch({url, max_chars?})` (all roles, included in `"*"`): HTTP(S) GET via net/http, 20 s timeout,
  max 10 redirects, response body capped at 2 MB, text truncated to `max_chars` (default 20000); validates
  http/https; only **public destination addresses** are allowed (SSRF guard:
  `isBlockedWebFetchIP`/`resolveWebFetchHost`/`validateWebFetchURL` block loopback, private
  RFC 1918/ULA, link-local/cloud metadata `169.254.169.254`, CGNAT `100.64/10`, multicast/broadcast,
  `0/8`, unspecified and their IPv4-mapped/compatible/NAT64/IPv4-translated (`::ffff:0:0:0/96`)/6to4
  forms; a hostname is refused if ANY
  resolved address is non-public; the same check runs for every redirect in `CheckRedirect`; the
  dedicated `http.Transport` resolves and re-validates right before connecting — DNS-rebinding
  protection — and dials the allowed IP literal directly, environment proxies are not used (ignores
  `HTTP(S)_PROXY`); refusals
  are localized via `webfetch.error.*` keys); returns status, content-type and text; secrets redacted.


## Projects and tasks
- **Projects** (`$ARES_DATA_DIR/projects.json`, atomic write, mutex): `name` (human-readable, the same
  rules as named workspaces: letters/digits of any alphabet, spaces, `_ . - ( ) + , & '`; first char a
  letter or digit; 1..100 runes; no `..`; normalized — edges trimmed, inner whitespace collapsed;
  case-insensitive duplicates/lookup/rename), `description`, `paths` (0..N existing absolute normalized
  folders), `workspaces` (0..N names of attached named workspaces; their paths come from the
  `workspaces.json` registry; at least one of `paths`/`workspaces` is required —
  `storage.project.sourcesRequired`; names are canonical registry names, duplicates removed, archived
  workspaces rejected for a new link — `storage.workspace.archived` — while an existing archived link keeps
  resolving), `vcs` (`git`/`svn`/`unknown`, detected from explicit paths and attached workspace paths),
  `created_at`/`updated_at`.
  CLI: `ares projects add <name> [--path <dir>]... [--workspace <name>]... [--description ...]` (workspaces
  only is allowed), `list [--json]`, `show <name>`, `rename <old> <new>`, `remove <name>`; `list`/`show`
  display workspaces; `RenameWorkspace` updates project references, `RemoveWorkspace` refuses a workspace
  used by a project (`storage.workspace.inUse`).
  Agents cannot create projects/tasks (users do via CLI/UI; evolution may add this later).
- **Tasks** (`$ARES_DATA_DIR/tasks/<id>.json`, atomic, mutex): `id`, `title`, `description`, `source`
  (`manual` | `file` | integration name), `source_ref` (file path/URL/external id), `projects` (0..N names),
  `status` (`open` | `in_progress` | `done`), `created_at`/`updated_at`, `session_ids`. Sessions carry
  `task_id` (omitted when empty). `ares run`: `--task-file <path>` reads task text from a file (source
  `file`, `source_ref` = absolute path; positional `<task>` then optional and appended as clarification);
  `ares run -` (single positional `-`, no `--task-file`) reads the task from stdin (`manual`, trimmed, max
  16 MiB; empty → `cli.error.taskRequired`);
  `--project <name>` (repeatable) attaches projects; without `--project`, a registered project whose path
  equals the workspace is attached automatically. Workspace priority: explicit `--workspace` /
  `ARES_WORKSPACE` > stored effective workspaces of the session (explicit session workspaces + linked
  project/task paths) > first path of the first `--project` > cwd. A new run creates a task and links it to
  the orchestrator session; `--session` continues the session's task (and re-applies explicit `--project`);
  `--continue` continues the task of the latest primary-capable session (it runs under its own saved role);
  `--fork <id>` clones a primary-capable session (the clone keeps the source's role) and creates a new task
  for the clone (the source stays unchanged); `--name <title>` sets the new session/clone and task title;
  `--no-session` creates no session/task (ephemeral).
- Agent tools: `projects_list`, `project_get`, `task_current` (current task incl. for a subagent — task of
  its root session; task + linked projects with paths), `task_set_projects({projects, reason?})` (reassign
  or detach with `[]`, validates projects exist; orchestrator/worker/very-smart only, reviewer read-only),
  `task_set_status({status: "open"|"in_progress"|"done"})` (changes the current/root task status; validates
  the value; orchestrator/worker/very-smart only, reviewer has no such tool and it is rejected in the tool).
  The runtime prompt block of all roles includes the current task (with status) and attached projects plus
  guidance: work primarily in the context of attached projects, use `task_set_projects` to attach/reassign
  after analysis, do not modify project sources without explicit need/request, put the task result in the
  workspace. Prompts tell orchestrator/worker/very-smart to set `in_progress` at the start and `done` after
  reviewer acceptance/successful completion (leave open/in_progress when unfinished; `plan`/`reviewer` are
  read-only and have no such tool).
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
the fullscreen TUI menu (`/settings` — "Providers" (Connect with a probe before saving, List of connected
providers with actions, Models visibility), "Agents" (per-agent model/effort via `agents.json`, "+ Add
agent…" creation wizard and "Delete agent" for non-built-in agents — `roles.AddAgent`/`roles.DeleteAgent` —
Back returns to `/settings`), limits, language, permissions — plus `/model`, `/thinking`) writes the same keys via
`app.Runtime.PersistSettings` (validated before any change; env rolled back on DB error) and applies them
live for roles without overrides (language after restart; the menu warns when the primary role keeps its own
`roles.json`/per-role env value); `ares.db` is the settings file
to back up. Process environment variables listed below override stored
settings; a legacy `.env` (settings dir, then repo root; settings dir wins) is imported once when the DB has
no rows and ignored afterwards; `agents.json`/`roles.json` remain files, `data`/`knowledge` dirs are unchanged.
`AI_API_KEY` (or `ARES_API_KEY`; optional — empty = no auth header), `ARES_PROVIDER` (`openai` default |
`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192 for Anthropic; explicit answer limit for OpenAI-compatible too — 16384 by default clamped by the model output limit; `Config.MaxTokensExplicit` covers both),
`ARES_REASONING_EFFORT` (`minimal|low|medium|high|xhigh|max`; empty = unset), `ARES_LLM_TIMEOUT` (seconds, default 120),
`ARES_LLM_RETRIES` (retries for transient LLM errors, default `DefaultLLMRetries` = 2; `0` disables;
non-negative int via `nonNegativeInt`, invalid/negative → 2),
`ARES_CONTEXT_WINDOW` (explicit model context window, default 128000; priority: provider model list
`GET <base>/models` — context fields `context_length`/`context_window`/`max_context_length`/
`max_model_len`/`max_input_tokens`/`input_token_limit` and nested `limit.context` (plus `top_provider`
variants); output fields `max_output_tokens`/`max_completion_tokens`/`output_token_limit` and nested
`limit.output` — > explicit value > model catalog window (preset `ModelInfo.Context`/`models.json` model
`context`) > 128000; the detected output limit is applied as `maxTokens` — `MaxTokensLimit` and the
`OpenAIMaxTokens` clamp — while detection is on; `llm.DetectModelLimits` caches both limits from one
request, `llm.FetchProviderModels` exposes the raw model list. This fixed OpenCode Go's nested
`limit.context` (1,000,000 instead of the 128,000 fallback) and DeepSeek `max_output_tokens` (393,216);
`ARES_MODEL_CONTEXT_DETECT=0`/`false`/`off`/`no` disables provider detection (window and output limit;
catalog only)), `ARES_COMPACT_RESERVE` (tokens reserved
before auto-compaction, default 16384), `ARES_COMPACT_KEEP_TOKENS` (recent history kept on compaction,
default 20000; all three positive ints via `positiveInt`, invalid → default),
`ARES_LANG` (`en` default | `ru`),
`ARES_WORKER_MODEL` / `ARES_REVIEWER_MODEL` / `ARES_VERY_SMART_MODEL`,
`ARES_<ORCHESTRATOR_SMART|ORCHESTRATOR|BUILD|PLAN|WORKER|REVIEWER|VERY_SMART|EXPLORE>_PROVIDER` / `_MODEL` / `_BASE_URL` / `_API_KEY` / `_REASONING_EFFORT` / `_LLM_TIMEOUT`
(fallback to globals; custom agents use `ARES_<UPPER_NAME>_*`), `ARES_AGENTS_FILE`, `ARES_DATA_DIR` (`<settings dir>/data`),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_WORKSPACE`, `ARES_MAX_STEPS` (0 = unlimited; default 0),
`ARES_MAX_COST_USD` (per-turn cost budget in USD incl. subagents, 0 = off by default, `nonNegativeFloat`),
`ARES_KNOWLEDGE_AUTO_CONTEXT` (`0`/`false`/`off`/`no` — off, default on; `ParseBoolDefaultOn`), `ARES_PORT` (5887),
`ARES_HOST` (127.0.0.1), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`,
`OPENCODE_API_KEY` (OpenCode Go key: the lowest-priority runtime fallback for the `opencode-go` preset
via its `keyEnv` — used by `app.providerKeyResolver` only after an explicit `AI_API_KEY`/`ARES_API_KEY`
env key and the active stored named key for the matched provider preset; never persisted — role-level
provider/base URL overrides resolve their own preset's keys the same way; see [config.md](config.md)
"API keys (named, encrypted)" and "OpenCode Go"; alternatively store a provider key via `/settings` →
Providers → Connect (or a List action) or `ares setup` — it is saved in `provider_keys` as the provider's
active key (created as `default` when no key exists yet)),
`ARES_SCOPED_MODELS` (comma-separated model patterns limiting the offered model lists — TUI `/model` picker,
the `/settings` Providers → Connect model step, web settings; the CLI `--models <list>` overrides it for the process and survives
`PersistSettings`; explicit `/model <arg>`/`--model`/role models are unaffected; matching rules in
[config.md](config.md) "Scoped model lists"), `ARES_UPDATE_CHECK` (`0`/`false`/`off`/`no` disables the TUI
startup update check; default on), `ARES_UPDATE_API_URL` (GitHub API base for update checks; default
`https://api.github.com`; see [evolution.md](evolution.md)).
LLM request headers: `User-Agent: ares/<version>` on every LLM request (all providers; version from
`buildinfo.Version` without leading `v`, empty → `ares/dev`) and a stable `x-opencode-session:
ses_<sessionID>` per conversation (OpenCode Go requirement: the same id covers the run, auto-compaction and
compaction/branch summaries; subagents use their own `ses_<childID>`; ephemeral `--no-session` runs get a
random `ses_...` stable for the run; probes (`probeSelfConfigModel` via `llm.WithSessionID`) send
`ses_probe_<hex>` unless `models.json` sets the header explicitly — OpenCode Go returns `400` otherwise).
`/agent` settings (model/effort editor) are also reachable from `/settings` → "Agents" through the Back-parametrized
screens (`openAgentSettingsListBack`/`openAgentActionsBack`/`openAgentModelPickerModeBack`/
`openAgentEffortPickerBack`/`saveAgentModelBack`); the old wrappers keep the `/agent` behaviour (Back →
agent dialog).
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
written by `ares setup`; `.env`, `agents.json` and `roles.json` are not committed.

