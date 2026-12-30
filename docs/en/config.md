# Configuration, roles, providers and extensions

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [CLI and RPC](cli-rpc.md) · [Web UI](web.md) · [Sessions](sessions.md) · [Self-update](evolution.md)

- **Agents and orchestration** (8 built-in agents): primary `orchestrator_smart` (default; plans, delegates and
  escalates to `worker-very-smart`, can make targeted edits (`edit`) and run tests/scripts (`shell_exec`) to
  verify facts, but delegates the main work to the worker, and can delegate read-only code search to `explore`),
  `orchestrator` (simple: delegates to `worker`/`reviewer` only; also can make targeted edits (`edit`) and run
  tests/scripts (`shell_exec`) but delegates the main work), `build` (coding agent: edits files, runs checks), `plan`
  (read-only planner: produces a plan, never modifies files or settings), plus subagents `worker`,
  `reviewer`, `worker-very-smart` and `explore` (fast read-only code search subagent: returns a compact
  `path:line` summary; tools `grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`,
  `self_log`, `self_diff`; no `shell_exec`/`shell_process`, no writes, `can_delegate` false; not a primary agent, so it is
  not in `/agent` primary pickers; configurable/disableable via `agents.json`). Subagents get
  a clean context, their own session, model/provider and step limit. Independent read-only `explore`
  delegations (and other parallel-safe read-only subagents without `shell_exec`/`mcp_*`) may run in
  parallel — up to 4 at once; mixed batches with writers and `ARES_TOOL_EXECUTION=sequential` stay
  sequential (see [agent.md](agent.md), "Parallel read-only delegation").
- **Configurable agents**: `agents.json` (the modern format; schema below) configures the agent map, the
  default agent, per-agent `model`/`thinking` (`"preset/model#effort"` or object), prompts, tools,
  delegation and `hidden`/`disabled`; legacy `roles.json` (example — `roles.example.json`) still works —
  field overrides, new roles and `replace_defaults` when no `agents.json` exists. `ares roles [--json]`
  shows each agent's resolved mode, `llm_timeout`, model and effort.
- **LLM providers**: OpenAI-compatible API (`openai`: DeepSeek, OpenAI, Ollama, any URL) and Anthropic
  Messages API (`anthropic`). TUI presets: DeepSeek, OpenAI, Anthropic, OpenRouter,
  Google Gemini (OpenAI-compatible endpoint), Groq, Mistral, xAI (Grok), OpenCode Go, Ollama, LM Studio and
  `custom`;
  custom providers and models are added via the optional `<settings dir>/models.json` (see below).
  The API key is optional: without it requests go with no auth header (Ollama
  and local endpoints). Model selection: `ARES_MODEL` (default `deepseek-flash`), per-role env,
  `roles.json`, `run --model/--provider`. Reasoning effort `minimal|low|medium|high|xhigh|max` or unset/empty
  (`ARES_REASONING_EFFORT` / per-role / `ARES_<ROLE>_REASONING_EFFORT` / `roles.json` `reasoning_effort`):
  OpenAI sends the value as-is in `reasoning_effort` (including `minimal`; a model/provider may remap or
  suppress it via `thinkingLevelMap`/`noReasoningEffort`/`disableReasoningEffort`); Anthropic enables
  `thinking {type:"enabled", budget_tokens}` with budgets minimal 1024 (= low, because the Anthropic Messages
  API requires `budget_tokens >= 1024`), low 1024, medium 4096, high 8192, xhigh 16384, max 32768. With
  thinking, `max_tokens` keeps an answer reserve (target `budget + 8192`), is clamped by the model output
  limit `maxTokens` (when known), and `budget_tokens` is clamped to the remaining room (`max_tokens - 4096`,
  or `max_tokens - 1024` for tiny limits; thinking is disabled when less than 1024 tokens remain for it).
  LLM request
  timeout (including body read): `ARES_LLM_TIMEOUT` / `ARES_<ROLE>_LLM_TIMEOUT` / `llm_timeout` in
  `roles.json` (seconds, default 120).
- **Streaming responses**: both the OpenAI-compatible and Anthropic clients request a streaming response
  (SSE, `text/event-stream`, `stream: true`) and emit text deltas (`ChatStream`/`StreamLike`, `StreamDelta`);
  the agent loop emits `assistant_delta` events (secrets redacted) before the final `assistant_text`. The
  assistant reply is shown live in the fullscreen TUI and the web UI; headless `run --mode text` prints the
  final reply as before (`--mode json` and RPC events include `assistant_delta`). If a provider ignores
  `stream` and returns plain JSON, the response is parsed as usual.
- **Retries and context recovery**: transient LLM call errors are retried automatically — heuristic on the
  error text: HTTP 429, HTTP 5xx, `rate limit`, `rate_limit_error`, `too many requests`, `overloaded`,
  `overloaded_error`, `temporarily`, `timeout`/`таймаут`/`i/o timeout`/`tls handshake timeout` (including a
  per-request timeout, which the client reports as "таймаут запроса"), `connection reset`/`connection
  refused`/`econnreset`/`socket hang up`, `unexpected eof`/text ending in `eof`, `no such host` (DNS),
  `bad gateway`, `service unavailable`/`service_unavailable`, `internal server error`, `upstream error`/
  `upstream connect`;
  401/403 and other 4xx errors without transient markers, parse errors and context cancellation/deadline are
  not retried. HTTP 402 Payment Required is not transient either (it is not retried and goes straight to
  fallback, see Fallback models). The retry count is `ARES_LLM_RETRIES` (default 2; `0` disables; invalid/negative → 2). Backoff
  is exponential: 500 ms base
  (`RetryDelay` for embedders; 0 → 500 ms), doubling stops once the delay reaches 30 s; a positive jitter of
  0..20% is added on top of the backoff. A non-2xx LLM response is an `llm.HTTPError` carrying `RetryAfter`
  parsed from the `Retry-After` response header (seconds or HTTP date, capped at 120 s); when it is longer
  than the calculated backoff, the retry waits at least `Retry-After` (without extra jitter). The total retry
  delay is capped at 120 s and the wait is canceled immediately by the context (Esc/Ctrl+C). Only calls that
  have not emitted any streaming text delta yet are retried; failed attempts record no usage; retries do not
  consume steps (`MaxSteps`). Before each retry a `retry` event is emitted (`attempt` — retry number from 1,
  `message` — redacted reason); the TUI and CLI display it, the web UI adds it to the transcript, and
  `--mode json`/RPC streams carry it as a regular event. A per-request timeout (e.g. `ARES_LLM_TIMEOUT=120`)
  is retried, so with the default retries (2) a request can take up to 3 attempts plus two delays. Once per run
  (one agent run), overflow recovery runs: when the LLM returns a context-overflow error (text heuristic:
  `context length`, `context window`, `maximum context`, `too many tokens`, `prompt is too long`,
  `context_length_exceeded`, `exceeds the context`, `exceeds context`, `input length`, `token limit`,
  `max tokens`) or a `length`/`max_tokens` finish reason with no tool calls, `RecoverOverflow` is called: in
  `AgentSystem` it runs `CompactSession` with a localized recovery instruction and reloads the history
  (`GetMessages`). Before the recovery callback runs, a `retry` event with `attempt: 1` is emitted (for
  `length` the message is `length`); on success the history is replaced with the compacted one and the request
  is retried/continued: a context-overflow error retries the same step (the step count does not grow), `length`
  moves to the next step (the partial reply is already stored in the history). Recovery runs at most once per
  run; its failure falls back to the normal error/finish, and an empty returned history keeps the current
  messages. Honest
  limitation: detection is string-heuristic based. A `length`/`max_tokens` finish with tool calls is not
  recovered via `RecoverOverflow`; because the response may be cut mid-arguments, its tool calls are NOT
  executed: each call gets `tool_start`/`tool_result` events and a paired `role:"tool"` failed result
  (`Error: tool call not executed: model response hit the length/max_tokens output limit ...`) and the loop
  continues to the next step. Three consecutive such truncated tool-call responses emit an `error` event
  (`agent.lengthToolLoop`) and stop the run with an error after recording the paired tool results.
- **Tool execution**: independent tool calls from one assistant response run in parallel by default
  (`tool_result` events arrive in completion order, while history messages keep the assistant's source
  order); the global mode is `ARES_TOOL_EXECUTION` (`parallel` default | `sequential`) and the per-tool
  mode is `ExecutionMode: "sequential"` (any sequential tool in the batch makes the whole batch sequential;
  mutating `self_*` tools (`self_write/checks/commit/reset/branch/push/merge/trial`, `self_config`), `go_sdk`,
  `evolution_setup`, `delegate`, `ask_user` and `knowledge_write` are sequential; read-only
  `self_list/read/log/diff` and the other `knowledge_*` tools stay parallel). Tool-call hooks are available to embedders via
  `AgentSystemOptions`: `BeforeToolCall` (can block a call with `Blocked: <reason>` and hint termination)
  and `AfterToolCall` (can rewrite the result and hint termination; in parallel mode it may be called
  concurrently and must be goroutine-safe; its `isError` is a heuristic from an `Error: ` result prefix and
  the hook cannot change it); `terminate` is a hint OR-ed from both hooks, and if every finalized result in
  a non-empty batch hints termination, the run ends right after the batch (no next LLM call).
- **Queue modes and request/turn hooks**: steering and follow-up queue polling are configured separately via
  `ARES_STEERING_MODE` and `ARES_FOLLOWUP_MODE` (`one-at-a-time` default | `all`; unknown/empty →
  `one-at-a-time`). In `one-at-a-time` mode one poll/turn injects only one queued message into the history,
  leaving the rest queued for later turns; `all` injects all pending messages at once. TUI submission mode
  (`ARES_QUEUE_MODE`: queue/steer) and leftover recovery via `Drain` (`pendingQueue`) are unchanged.
  Embedders get cycle hooks via `AgentSystemOptions`: `PrepareRequest`
  (`PrepareRequestFunc(ctx, messages) ([]llm.Message, error)`) is called once per step — before the LLM retry
  loop and after queue injection; transient retries within a step reuse the already-prepared messages and do
  not re-run the hook; after overflow recovery it re-runs only when the recovery actually replaced the history
  (a nil-history success does not re-run it); it can replace the message list (a nil
  slice with a nil error keeps the current one); an error emits an `error` event and is returned; it is not
  called on a canceled context. `FinishTurn`
  (`FinishTurnFunc(ctx, message, toolResults []ToolResultSummary) (action string, err error)`) is called
  after the assistant message and all tool results of the turn are finalized (an empty slice when there were
  no tools); `action`: `""` — default scheduling, `"end"` — stop right after the turn with `done` (`StopFinal`,
  no queue polling, no next LLM call; pending queues stay), `"continue"` — guarantee one more LLM request (a
  context-only request when neither tools nor queues would cause one); an error emits an `error` event. The
  hook is skipped on a chat error, on abort and for a terminated batch (terminate-all early finish is
  unchanged), and a `length`-recovery continue runs before `FinishTurn` (so the hook is not called for that
  partial turn).

- **Provider connect offer / setup wizard**: when the TUI/CLI starts and no provider is connected (no key in
  the DB `provider_keys` table, no preset KeyEnv and no `AI_API_KEY`/`ARES_API_KEY`), ARES offers to connect
  a provider: the wizard asks for provider, base URL, model, API key (may be skipped) and reasoning effort
  and writes settings to the SQLite DB `~/.ares/ares.db` (`%USERPROFILE%\.ares\ares.db` on Windows; the
  settings dir is overridden by `ARES_HOME`). The step is optional: decline (Enter/`n`) and connect later
  via `ares setup` or, in the TUI, `/settings` → "Providers" → "Connect". Non-interactive mode prints a hint
  to stderr (not an error); JSON mode stdout stays clean. `ares setup`
  works interactively or with flags (`--provider`, `--base-url`, `--model`, `--api-key`,
  `--reasoning-effort minimal|low|medium|high|xhigh|max` (empty clears), `--lang`, `--yes`), writes to the
  same DB and prints its path; it no longer creates
  or updates `.env`. A legacy `.env` from the settings dir (then from the ARES repo root) is imported once
  into an empty DB and ignored afterwards; process environment variables (`AI_API_KEY`, `ARES_*`) still
  override stored settings. The setup key is stored encrypted in the named key table (an entry named
  `default`, active, for the provider preset matched by `providers.MatchIn` from the effective
  provider/base URL — otherwise provider `custom`); the summary and the "keep current key" prompt read the
  active stored key. Key clearing: `--api-key ""` (or `-` in the wizard; Enter keeps the current key)
  deletes all stored named keys for that provider (and legacy `AI_API_KEY`/`ARES_API_KEY` rows); other
  stored settings are preserved. An empty settings DB with stored named keys is not treated as
  unconfigured. URL credentials are masked in output (`ares roles`, setup summary, `web_fetch`/LLM errors);
  the URL stays raw in requests.

- **Knowledge store**: markdown notes with front matter in `ARES_KNOWLEDGE_DIR` (portable by copying the
  directory), tools `knowledge_write/read/search/list` + `knowledge_sync` (git sync of the vault; sequential).

- **Knowledge vault sync (git)**: the vault (`ARES_KNOWLEDGE_DIR`, default `$ARES_DATA_DIR/knowledge`) can be
  synchronized with a remote git repository — typically a private GitHub repo over HTTPS — via
  `ares knowledge status|pull|push|sync`, the `knowledge_sync` tool and the TUI `/settings` → Knowledge sync item
  (see "Knowledge vault sync (git)" below).

- **Tools**: `self_*`, `workspace_*`, `knowledge_*`, `projects_list`/`project_get`/`task_current`/
  `task_set_projects`/`task_set_status`, `shell_exec` (output truncated and `MaskURLSecrets` sanitized;
  a non-zero exit code or timeout is a tool error — `Error: exit code: ...`, `isError: true`, with the same
  code/output text for the model; optional `background: true` starts the command in the background via the
  Runtime's `BgManager`, returns `background process started (id: <hex>)`, ignores `timeout_ms`, is not
  bound to the turn context and is stopped on ARES exit or via `shell_process`), `shell_process`
  (`{id, action?}`: `output` (default) returns `status: running` or `status: exited (exit code: N)` plus
  the masked log tail — a normal result even for a non-zero exit code; `stop` kills the process tree/group
  and is idempotent; tool errors only for an empty/unknown id, unknown action or unavailable manager;
  a normal ARES exit (`Runtime.Close` → `CloseAll`) stops all background processes, while a hard kill
  (`SIGKILL`) of the ARES process itself may leave them alive;
  available to roles with `shell_exec`, never to `explore`; excluded from `ares eval`; limits: ≤16 running
  processes, 4 MiB shared ring buffer, ≤128 retained records, no new env variables),
  `web_fetch` (HTTP(S) GET, 20 s, 10 redirects, up to 2 MB, truncated to
  `max_chars`; only public destination addresses — loopback, private, link-local/metadata, CGNAT and
  multicast are refused, on the original URL, on every redirect and at dial time; ignores
  `HTTP(S)_PROXY` (dials the vetted address directly)),
  `usage_stats`, `go_sdk`, `evolution_setup`, `integrations_list`, `delegate`, `ask_user`
  (`{question}` — primary agents only: `orchestrator_smart`, `orchestrator`, `build`, `plan`; sequential;
  asks the interactive user in the fullscreen TUI and returns the trimmed answer as the tool result; in
  non-interactive runs — line mode, `ares run`, RPC, web, subagents — returns the localized "no interactive
  user is available in this run; ask the question in your final reply instead" error and the agent asks in
  its final reply; see [tui.md](tui.md), "Agent questions (`ask_user`)" and [agent.md](agent.md)).
- **File tools and read limits**: `grep`/`glob` — read-only code search without a shell (all roles; skipped
  `.git`/`node_modules`, binary files, caps for results/files); `edit` — targeted replacement in an existing
  file (workers/`build`/orchestrators; denied in code for `plan`/`reviewer`/`explore`); reads are paged: up
  to 1000 lines / 30 000 runes per call with `start_line` continuation (NUL-binary files rejected);
  `edit`/`self_write`/`workspace_write` preserve the existing file permission bits.

- **Skills**: `SKILL.md` files are discovered recursively in `<settings dir>/skills` (user),
  `<settings dir>/plugins/<plugin-id>/skills` (plugin, source `plugin`) and `<workspace>/.ares/skills`,
  `<workspace>/.agents/skills` (project; priority user → plugin → project — a later source overrides an
  earlier one with the same name), symlinks/junctions are skipped; skills are advertised in the system prompt
  and loaded on demand via the `skill_read` tool (available to all roles). See [plugins.md](plugins.md).
- **Prompt templates**: direct `.md` files from `<settings dir>/prompts` and `<workspace>/.ares/prompts`
  (a project template overrides a user one with the same name; symlinks/junctions and files over 256 KB are
  skipped) are available in the TUI (both fullscreen and line modes; shown in the suggestion popup and
  `/help`; builtin commands take priority) as slash commands with `$1`..`$N`, `$@`/`$ARGUMENTS`,
  `${1:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}` argument substitution.
- **Context files `AGENTS.md`**: `AGENTS.md` from the root of each effective workspace of the session is
  read and appended to the system prompt (header `# Workspace instructions: <path>` /
  `# Инструкции из workspace: <path>` per `ARES_LANG`, order = workspace order); only a regular file is
  used (symlinks/junctions and directories are skipped), a missing or empty file is ignored; one file is
  truncated to 32 KiB, and the 96 KiB total quota counts every added block whole, including the headers and
  the `…(truncated)` markers (UTF-8 runes are never split). The budget is checked before a file is read; a
  file that cannot fit the remaining quota is skipped without blocking later (smaller) files. Subagents
  inherit the context files through their effective workspaces.
- **Integrations**: a new `.go` file in `integrations/` with `func init() { RegisterTool(...) }` and/or
  `RegisterPrompt(...)`; compiled into the binary, contract in `integrations/README.md`.
- **Plugins**: separate executables in `<settings dir>/plugins/<plugin-id>/plugin.json` (JSON-RPC 2.0 over
  stdio) expose tools `plugin_<plugin-id>_<tool>` to all roles except `explore`; see [plugins.md](plugins.md).
- **i18n**: `ARES_LANG` (`en` default, `ru`); CLI, TUI, wizard, web UI and web API errors, `doctor`/
  `setup-go`, headless events, config/role validation errors and default role system prompts are localized
  (English primary, Russian translation). Client-provided `system_prompt` is never translated.


### Configuration (settings DB and environment)
Settings live in the SQLite DB `~/.ares/ares.db` (`<settings dir>/ares.db`, on Windows
`%USERPROFILE%\.ares\ares.db`; `config.SettingsDBPath`), table `settings(key TEXT PRIMARY KEY, value TEXT
NOT NULL)` plus the named provider key table `provider_keys(id, provider, name, key_enc, hint, active,
created_at, updated_at, UNIQUE(provider, name))`; package `internal/settings`, driver
`modernc.org/sqlite` (pure Go, no cgo). The DB runs in WAL mode (`journal_mode(WAL)` with
`busy_timeout(5000)`): several ARES processes and independent `settings.Open` handles read and write
concurrently without "database is locked", and each handle sees fresh committed data. While the DB is open,
SQLite keeps side files `ares.db-wal` and `ares.db-shm` next to `ares.db` (checkpointed and removed on a
clean close; back them up together with `ares.db`, or copy after ARES exits). `ares.db` (it holds the
encrypted API keys) is the settings file to back up. Process environment variables (`AI_API_KEY`, `ARES_*`) override
stored settings. From `ares.db` only known configuration keys are exported into the process environment (and hence
into child processes): all global `ARES_*` keys read by ARES (the 13 `self_config` keys, `ARES_DATA_DIR`,
`ARES_KNOWLEDGE_DIR`, `ARES_KNOWLEDGE_SYNC_REMOTE`, `ARES_KNOWLEDGE_SYNC_BRANCH`, `ARES_KNOWLEDGE_SYNC_TOKEN`,
`ARES_MAX_STEPS`, `ARES_MAX_TOKENS`, `ARES_MAX_COST_USD`, `ARES_LLM_RETRIES`,
`ARES_AGENTS_FILE`, `ARES_ROLES_FILE`, `ARES_WORKSPACE`, `ARES_THEME`, `ARES_UPDATE_CHECK`, `ARES_SRC_DIR`, ...),
role-specific keys `ARES_<PREFIX>_{MODEL,BASE_URL,API_KEY,PROVIDER,REASONING_EFFORT,LLM_TIMEOUT}` (builtin and
custom roles) and provider API-key env names (`providers.Presets()` + `providers.Load(settingsDir)` /
`models.json` `keyEnv`/`keyEnvs`, e.g. `DEEPSEEK_API_KEY`, `OPENCODE_API_KEY`); `AI_API_KEY`, `ARES_API_KEY`
are migrated into `provider_keys` and never exported, `ARES_HOME` is process-env only, and internal/UI DB rows
(`ui_hidden_models`, `permissions_policy`) plus unknown keys stay in the DB only. A legacy `.env` (first `<settings dir>/.env`, then the ARES repo root `.env`; settings dir
values win) is imported once into the DB while the `settings` table has no rows and no named keys exist;
afterwards `.env` is ignored
and `ares setup` neither creates nor updates it. Settings keys are written by the TUI menu (`/settings`:
"Providers" → "Connect"/"List"/"Models", "Agents", "Default model" (model and reasoning effort `ARES_REASONING_EFFORT`), "Fallback", limits, language, permissions; plus `/model`,
`/thinking`) and applied immediately for roles without overrides (except the
language — after a restart; when `roles.json` or a per-role env sets its own value, the menu shows a warning
with the effective value).

### API keys (named, encrypted)
- **Named keys per provider** (`provider_keys` table in `ares.db`): a provider may have several named keys
  (e.g. `default`, `work`, `personal`), one of them active. A stored key row keeps only metadata (`provider`,
  `name`, `active`, `hint` — `…` plus the last 4 characters for long secrets, timestamps) and `key_enc`; the
  secret is never shown in UI, logs or API responses. The first key added for a provider becomes active; a
  key name is trimmed and must be unique per provider. Deleting the active key makes the first remaining key
  (by name) active.
- **Encryption is machine-bound** (`internal/security` `ProtectSecret`/`UnprotectSecret`): on Windows the
  secret is protected with DPAPI machine scope (`CryptProtectData`/`CryptUnprotectData`,
  `CRYPTPROTECT_LOCAL_MACHINE`, fixed entropy `ares-provider-key-v1`), stored as `dpapi:<base64>`; on other
  systems it is AES-256-GCM with a key derived as SHA-256(`"ares-provider-key-v1|" + machineID`) (Linux
  `/etc/machine-id` or `/var/lib/dbus/machine-id`, macOS `ioreg` `IOPlatformUUID`, hostname fallback),
  stored as `v1:<base64(nonce||ciphertext)>`. A copied `ares.db` or a tampered secret fails to decrypt on
  another machine with an explicit, localized error (`settings.keys.decryptFailed`) that never contains the
  secret or ciphertext; re-enter the key in that case. Moving a backup to another machine therefore loses the
  stored keys (other settings are unaffected). On non-Windows an empty machine id fails closed (explicit
  encryption/decryption error, no plaintext is written). Read-only paths (provider statuses in `/settings` →
  "Providers", key pickers, `GET /api/settings`, `ares doctor`) open an existing `ares.db` without creating
  it when the file is absent.
- **Precedence at runtime** (`app.providerKeyResolver` in `app.New`, `PersistSettings`,
  `RefreshProviderKeys`): explicit environment key (`AI_API_KEY`/`ARES_API_KEY`, and for a role
  `ARES_<ROLE>_API_KEY` or `api_key_env`) wins everywhere, including role-level provider/base URL overrides.
  Without an explicit global env key, the key is resolved in this order: active stored named key of the
  config's endpoint bucket — the provider preset matched via
  `providers.MatchIn(providers.Load(settingsDir), provider, baseURL)` or the `custom` bucket for
  custom/unmatched endpoints (`providerKeyID`) → the matched preset's `KeyEnv`/`KeyEnvs` environment variable
  (`OPENCODE_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`, etc.; `KeyEnv`/`KeyEnvs` apply
  only to matched presets, `custom` has none) → empty. Roles resolve their key in the same order with their
  own bucket: explicit role key env (`ARES_<ROLE>_API_KEY`/`api_key_env`) → role on the same endpoint as the
  global config (api type + normalized base URL) inherits the resolved global key → explicit global
  `AI_API_KEY`/`ARES_API_KEY` → active stored key of the role bucket (`roleKeyBucket`: canonical provider id
  by `RoleConfig.ProviderID` when set and found in the catalog, else `providers.MatchIn` by
  `(provider, baseURL)` or `custom`) → the role provider's `KeyEnv`/`KeyEnvs` → **empty**. A role on another
  provider/endpoint never inherits the global key when that key is a stored/KeyEnv key of a different
  provider: no foreign stored key is substituted, the role gets `""` (401 instead of using provider A's key
  against provider B). When an explicit global `AI_API_KEY`/`ARES_API_KEY` is set, every role inherits it
  unless the role sets its own explicit key env. A session `model_change` that really switches the
  provider/base URL clears `ProviderID` and re-resolves the role key for the effective provider (via the same
  resolver), so the turn uses that provider's key (or `""`), not the original role key; a `model_change` to
  the SAME endpoint (provider compared case-insensitively, base URL ignoring case and trailing `/`) keeps
  `ProviderID` and the provider bucket (e.g. `alibaba` behind a proxy `base_url`). Any key-resolver error
  (`ResolveRoleAPIKey`, e.g. a broken `key_enc`) fails closed to an empty key — the old provider key is
  never returned. CLI `--provider`/`--model` (`applyPrimaryOverrides`, the single point for `ares run`,
  `ares rpc`/`buildRuntime` and the primary/session role) clears `ProviderID` only when the resulting
  provider/base URL really changed, re-resolves the key for the new endpoint (an explicit role
  `api_key_env`/`ARES_<ROLE>_API_KEY` is preserved), and is applied in `run`, `rpc` and `buildRuntime`.
  Stored keys are used at runtime for requests only — they are not copied into the process environment or
  into `settings` rows; decrypted stored keys, keys resolved from `KeyEnv`/`api_key_env` and secret values
  from `mcp.json` `env` (keys containing `API_KEY`, `TOKEN`, `SECRET`, `PASSWORD`) are registered with
  `security.RegisterSecret`, so `security.Redact`/`RedactAny` mask them (as well as env `*_API_KEY` values and
  `*_TOKEN` values of at least 12 chars with a letter). Legacy migration, `ares setup`, the TUI `/settings`
  → Providers → Connect flow (using its finally edited provider/base URL), web `api_key` and the `/model` key
  prompt store keys under the matched preset id or `custom`; `custom`-bucket keys ARE resolved at runtime for
  custom/unmatched endpoints. A decrypt failure (localized with the resolver's `ARES_LANG`) is an error from
  `New`/`PersistSettings`/`RefreshProviderKeys`. `RefreshProviderKeys` re-reads `Config`/`Roles` from
  env + DB without writing settings or env (used by the TUI/web after key mutations).
- **Legacy migration**: on startup `config.LoadSettings` migrates legacy DB rows `AI_API_KEY`/`ARES_API_KEY`
  once into `provider_keys` as the active key named `default` for the preset matched from the effective
  `ARES_PROVIDER`/`ARES_BASE_URL` (no match → `custom`), then removes the legacy rows (they are no longer
  exported to the environment). If the provider already has named keys, the legacy rows are removed without
  importing. Process env `AI_API_KEY`/`ARES_API_KEY` still work as an explicit runtime override.
- **Management**: the named-keys manager lives in code (`providerkeys.go`: provider picker → keys list; add,
  make active, update secret, rename, delete with confirmation; direct unit tests only — there is no
  `/settings` entry for it anymore, see [tui.md](tui.md)). `/settings` → "Providers" (`Connect` and `List`
  actions; `Models` for model visibility) provides: status per provider without secrets, enter/change the
  provider key as the active key or `default` (probed before saving in Connect), choose the active key when
  several exist, disconnect = delete only that provider's keys in one transaction, use a provider model in
  the current session, model visibility; creating/renaming/deleting named keys is NOT available from the
  menu; `Runtime.SaveProviderKey`/`SetActiveProviderKeyFor`/
  `DisconnectProvider`/`ProviderKeySummaries`/`ProviderKeyStatus`, `settings.DB.DeleteProviderKeys`, live
  `RefreshProviderKeys`; "Check connection…" via `Runtime.ProbeProvider` — a live minimal request reusing the
  `self_config` probe client (`MaxTokens: 8`, timeout ≤60 s) with the model's runtime settings from
  `providers.ResolveModelRuntimeSettings` (`headers`/`bearerAuth`/`maxTokensField`/`disableReasoningEffort`;
  providers with header-only auth probe OK), key resolved for the probed provider through
  `ResolveRoleAPIKey` (never another provider's key), result `OK`/latency ms/key source (`db` name + `…last4`,
  env var name only, local, none)/masked URL/error sanitized with `Redact`+`MaskURLSecrets`; "Import from
  OpenCode (opencode.json)…" via `PreviewOpenCodeImport` → `ApplyOpenCodeImport` — JSONC parser (comments,
  trailing commas, 8 MiB limit), preview without secrets, sha256 check that the file did not change between
  preview and apply, literal OpenCode `apiKey` values stored only encrypted in `provider_keys` (never in
  `models.json`), `{env:VAR}` → `keyEnvs`/`${VAR}` headers, literal secret headers not copied (warning) — any
  header name containing `authorization`/`api-key`/`api_key`/`apikey`/`token`/`secret`/`cookie`/`password`/
  `private-key`/`privatekey`/`subscription-key`/`functions-key`/`rapidapi-key` (e.g. `X-Goog-Api-Key`,
  `Proxy-Authorization`, `Cookie`, `X-Auth-Token`, `Ocp-Apim-Subscription-Key`);
  pure template values are kept: the value must contain `${VAR}`/`{apiKey}`/`{env:VAR}` and after removing
  all templates, whitespace and separators (`:`, `=`, `,`, `;`) and dropping the known auth-scheme words
  (`Bearer`/`Basic`/`Token`/`Digest`/`Negotiate`/`NTLM`) nothing else may remain; any leftover literal
  fragment — even a short one — is treated as a secret, so e.g. `Bearer sk-literal-123456789 ${TOKEN}` and
  `Bearer ${TOKEN} sk-short` are skipped (warning), while `Bearer ${TOKEN}`/`Basic ${AUTH_B64}`/`${A}${B}` are
  kept,
  `{file:...}` key refs not copied (warning), existing
  `models.json` fields preserved via
  `providers.BuildMergedModelsJSON` field-by-field merge + validation through the same `Load` path, atomic
  `models.json` write (0600, rollback on failure) and live `RefreshProviderKeys`), `/settings` → Providers →
  Connect (key probed before saving), the `/model` key prompt and the List action "Disconnect provider"
  (deletes all keys of that provider only), the web settings API `api_key` field (see [web.md](web.md)), and
  `ares setup`. `models.json`
  `apiKey`/`keyEnv` behavior is unchanged (see "Custom providers and models"). `roles.json`, the optional `<settings dir>/models.json` (custom providers/models
for the TUI menus, see above), the optional `<settings dir>/mcp.json` (MCP stdio and streamable HTTP
servers, see [mcp.md](mcp.md); not copied from the repo root) and `<settings dir>/plugins/` (plugin directories,
see [plugins.md](plugins.md)) stay regular files; `<settings dir>/update-check.json` is the
self-update check cache (0600, TTL 12 h, fields incl. `latest_tag`/`skipped_tag`; see
[evolution.md](evolution.md)); the `data`/`knowledge` dirs are unchanged.

See `.env.example` (a reference of environment variable names). Key variables: `AI_API_KEY` (or `ARES_API_KEY`; optional explicit override that wins over stored named keys), `ARES_PROVIDER`
(`openai`|`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192 for Anthropic; explicit positive value for OpenAI-compatible too — see "Custom providers and models"; default request limit for OpenAI-compatible is 16384, clamped by the model output limit),
`ARES_REASONING_EFFORT` (`minimal|low|medium|high|xhigh|max`; empty = unset), `ARES_LLM_TIMEOUT` (seconds, 120), `ARES_LLM_RETRIES` (retries
for transient LLM errors, default 2; `0` disables; invalid/negative → 2), `ARES_CONTEXT_WINDOW`
(explicit model context window in tokens; priority: the provider model list — `GET <base>/models`,
context fields `context_length`/`context_window`/`max_context_length`/`max_model_len`/`max_input_tokens`/
`input_token_limit` and the nested `limit.context` (plus the same fields and `limit.context` inside
`top_provider`, e.g. OpenRouter), output fields `max_output_tokens`/`max_completion_tokens`/
`output_token_limit` and the nested `limit.output` (plus `top_provider.*`) — > explicit
`ARES_CONTEXT_WINDOW` > the
model window from the model catalog (built-in provider presets and the `context` model field in
`models.json`, no network request) > 128000; the explicit limit is used when the provider does not report
a window). One request fills both limits (`llm.DetectModelLimits`/`CachedModelLimits`): the detected
`limit.output`/`max_output_tokens` is applied as the model's `maxTokens` (sets the Anthropic planner
`MaxTokensLimit` and clamps `OpenAIMaxTokens`/`Config.MaxTokens`) while detection is on. `ARES_MODEL_CONTEXT_DETECT`
(`0`/`false`/`off`/`no` disables provider window/output auto-detection; default on; when disabled the explicit
`ARES_CONTEXT_WINDOW`, the model catalog window, otherwise 128000 apply, and `maxTokens` comes from the catalog
only), `ARES_COMPACT_RESERVE` (16384),
`ARES_COMPACT_KEEP_TOKENS` (20000), `ARES_LANG` (`en`|`ru`),
`ARES_<ROLE>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT/_LLM_TIMEOUT`, `ARES_HOME`,
`ARES_DATA_DIR` (`<settings dir>/data`),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`),
`ARES_KNOWLEDGE_SYNC_REMOTE` / `ARES_KNOWLEDGE_SYNC_BRANCH` / `ARES_KNOWLEDGE_SYNC_TOKEN` (knowledge vault git
sync — remote, branch and GitHub token; the token is a secret and is never written to config/logs; see
"Knowledge vault sync (git)" below), `ARES_WORKSPACE`, `ARES_MAX_STEPS` (0 = unlimited steps; positive = step limit),
`ARES_MAX_COST_USD` (global per-turn cost budget in USD, 0 = off by default; see "Per-turn cost budget" below),
`ARES_KNOWLEDGE_AUTO_CONTEXT` (`1` default; `0`/`false`/`off`/`no` disables the knowledge auto-context block; see below),
`ARES_AGENTS_FILE` (path to `agents.json`; must exist; relative to the settings dir), `ARES_ROLES_FILE`,
`ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`, `ARES_PORT`, `ARES_HOST`, `ARES_WEB_TOKEN` (web API Bearer token:
on loopback optional — empty means no token; on a non-loopback bind a random 32-byte hex token is generated
when empty and printed in the URL; an explicit value also protects loopback — see [web.md](web.md)),
`ARES_TUI`
(`line`|`full`|`auto`), `ARES_OPEN_SESSION` (session id for TUI startup: opens it if it exists and is
primary-capable; used by smooth restart; an invalid/foreign/subagent id silently falls back; see
[evolution.md](evolution.md)), `ARES_THEME` (`dark`|`light`|`mono`), `ARES_QUEUE_MODE` (`queue`|`steer`, default
`queue`; stored in `ares.db`, toggled by Ctrl+Enter in the TUI), `ARES_TOOL_EXECUTION` (`parallel` default
| `sequential`; unknown → `parallel`), `ARES_STEERING_MODE` / `ARES_FOLLOWUP_MODE` (`one-at-a-time` default
| `all` — steering/follow-up queue polling mode; unknown/empty → `one-at-a-time`),
`ARES_SRC_DIR` (`<settings dir>/src`, i.e.
`~/.ares/src`), `ARES_SRC_URL` (git URL/local path of the ARES sources repository), `ARES_GO_SDK_DIR` (parent
of `go/` for the Go SDK; defaults to the settings dir, i.e. the SDK goes into `~/.ares/go`), `ARES_GO_DL_URL`,
`ARES_GO_NO_PATH`, `OPENCODE_API_KEY` (OpenCode Go key: runtime fallback via the `opencode-go` preset
`KeyEnv` when `AI_API_KEY`/`ARES_API_KEY` is empty; not copied into `ares.db`/env; the same applies to the
other presets' standard key env vars `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`,
`GEMINI_API_KEY`/`GOOGLE_API_KEY`, `OPENROUTER_API_KEY`, `GROQ_API_KEY`, `MISTRAL_API_KEY`, `XAI_API_KEY`,
`ZHIPU_API_KEY`/`ZAI_API_KEY`, `MOONSHOT_API_KEY`, `MINIMAX_API_KEY`/`MINIMAX_CN_API_KEY`, `CEREBRAS_API_KEY`,
`TOGETHER_API_KEY`, `FIREWORKS_API_KEY`, `HF_TOKEN`, `NVIDIA_API_KEY`, `BASETEN_API_KEY`,
`DEEPINFRA_API_KEY`, `SILICONFLOW_API_KEY`, `SILICONFLOW_CN_API_KEY`, `DASHSCOPE_API_KEY`,
`ALIBABA_TOKEN_PLAN_API_KEY`, `QWEN_TOKEN_PLAN_API_KEY`, `KIMI_API_KEY`, `STEPFUN_API_KEY`,
`CHUTES_API_KEY`, `REQUESTY_API_KEY`, `AI_GATEWAY_API_KEY`), `ARES_SCOPED_MODELS` (comma-separated model patterns limiting the offered model lists,
see below), `ARES_UPDATE_CHECK` (`0`/`false`/`off`/`no` disables the TUI startup update check; default on),
`ARES_STATUS_CONTEXT` (`0`/`false`/`off`/`no` hides the context usage line above the fullscreen TUI footer;
default on; toggled live in `/settings` → "Context line", stored in `ares.db`; the line shows the last usage
record of the active session: used / window (pct%) · cache · free),
`ARES_MOUSE` (`0`/`false`/`off`/`no` disables mouse reactions in the fullscreen TUI: the terminal
does not enable mouse reporting and keeps native text selection; default on; see
[tui.md](tui.md), "Mouse"),
`ARES_UPDATE_API_URL` (GitHub API base for update checks; default `https://api.github.com`; see
[evolution.md](evolution.md), "Self-update from GitHub releases").

Settings dir — `~/.ares` (`%USERPROFILE%\.ares` on Windows), overridden by `ARES_HOME` (read from the process
env only, not from the settings DB or `.env`); relative paths (`data`, `roles.json`, legacy `.env`) resolve
against it. On startup (CLI/TUI/web) `.env`, `roles.json` and `data/` missing in the settings dir are copied
there from the ARES repo root; the originals are left untouched, and on an adopt error ARES keeps working in
the repo root. The settings DB `ares.db` is loaded at startup in CLI/TUI/web (including `--help`, so
`ARES_LANG` from it affects the help); existing process env is never overridden.

### Tool permissions (`permissions_policy`)
Tool calls may be gated by an allow/ask/deny policy stored in the SQLite `settings` table under key
`permissions_policy` as JSON `{"rules":[{"tool","role","match","action","simple_only"}],"read_only_shell":"ask|deny"}`.
It is edited in fullscreen TUI `/settings` → "Permissions" (no new slash command: 14 built-in commands stay);
`Runtime.LoadPermissionsPolicy`/`SavePermissionsPolicy` read/write it (reads open an existing `ares.db` only and
never create it; an empty/absent policy = allow all, 100% backward compatible). Saving validates first
(`permissions.Policy.Validate`: ≤200 rules, non-empty `tool`, `action` ∈ allow/ask/deny, `simple_only` only for
`shell_exec`, `read_only_shell` ∈ allow/ask/deny) and then writes the DB and applies the policy to the shared
thread-safe `permissions.Manager` on `Runtime` immediately — the next tool preflight of an already running turn
sees the new policy. Corrupt JSON/invalid policy in the DB makes `LoadPermissionsPolicy` return an error while
`permissionManager` degrades to an empty (allow-all) policy without failing startup. In the fullscreen TUI the
effective permissions of a concrete agent/subagent can be viewed (read-only, nothing is changed and `ares.db`
is not created) in `/agent` → "Agent settings…" → agent → "Permissions…": the role's tools and restrictions,
the policy rules applicable to the agent and the effective decision per tool (see [tui.md](tui.md), "/agent").
- Matching (`permissions.Policy.Evaluate`): initial decision is `allow`; for `shell_exec` of a read-only role
  (`reviewer`, `plan`, `explore`, case-insensitive) a non-empty `read_only_shell` (`ask`/`deny`; `allow` = default)
  sets the initial decision. Then `rules` are checked in order and the **last matching rule wins** (put specific
  `allow` rules AFTER broad `ask` ones). `tool` (required) and `role` (optional) are wildcards: `*` — any run,
  including `/` and `\`; `?` — one rune; `role` matching is case-insensitive, tool names are matched as written
  (the built-in `shell_exec` recognition in `read_only_shell`/`simple_only` is case-insensitive). `match`
  (optional) is matched against the call subject: `command` for `shell_exec`, `path` for any tool with a string
  `path` argument (empty subject matches only a pattern that matches an empty string, e.g. `*`). An explicit
  rule (e.g. with `role`) always overrides the initial `read_only_shell` decision. `simple_only: true` (only
  allowed on `shell_exec` rules) makes the rule skip commands containing shell control operators/subexpressions
  `;`, `|`, `&`, `>`, `<`, `` ` ``, `\n`, `\r`, `(`, `)`, `@`, `{`, `}` (covers `$(...)` and PowerShell
  subexpressions `(...)`/`@(...)`/script blocks `{...}`, which execute pipelines in argument position even for
  native programs) — so a whitelist `go test*` cannot be bypassed by `go test ./...; Remove-Item ...` or
  `go test (Set-Content ...)` (such commands fall through to later rules/ask). Rules without `simple_only`
  match the raw command string.
- "Allow on this session" (`PermissionSession`) is remembered in memory in the `permissions.Manager` keyed by
  `sessionID` and the exact command (`shell_exec`) / exact call (`path` or marshaled args): it survives turns
  (new `AgentSystem`s of the same `Runtime` remember it), is **never written to the DB**, is lost on restart,
  never overrides a `deny` rule, and is capped at 2000 grants per session; `/settings` → "Permissions" →
  "Clear remembered session grants" clears them immediately.
- Interactive confirmation is provided only by the primary turn in the fullscreen TUI (`AskPermission` callback);
  line TUI, `ares run`, RPC, web and **all subagents** have no callback: `ask` is safely declined immediately
  (paired tool result `Error: Blocked: ...`, the turn continues and the model sees the reason; nothing hangs, no
  modal dialogs from background goroutines). In the fullscreen dialog Esc and Ctrl+C mean **deny** (never allow);
  the summary is redacted (`security.MaskURLSecrets`) and truncated. Permission decisions never weaken built-in
  path guards (`.git`, `.env*`, `data`, symlink/workspace checks still apply to allowed tools).
- Safe preset (`permissions.SafePreset`, `/settings` → "Permissions" → "Apply safe preset"): `self_reset` →
  `deny`; all `shell_exec` → `ask` by default, but simple `go build*`/`go vet*`/`go test*`/`go list*`/`git
  status*`/`git diff*`/`git log*`/`git show*` commands without shell control operators/subexpressions → `allow`
  (so simple checks work for subagents too, while chained/redirected/subexpression commands are blocked for them
  and asked in the main TUI). Safe preset then overrides those auto-allows back to `ask` for flags that execute
  external programs: `-exec`, `-toolexec`, `--exec`, `--toolexec` (Go flag accepts both spellings),
  `--ext-diff` and `--textconv`, each matched after a space or a tab (e.g. `go test -exec cmd`, `go test\t-exec`,
  `git diff --ext-diff`) — last-match-wins puts these rules after the allow rules. `edit`/`self_write`/
  `workspace_write`/`mcp_*` remain `allow` (path-guarded as before). "Reset to default" saves an empty allow-all
  policy.

### Scoped model lists (`ARES_SCOPED_MODELS`)
`ARES_SCOPED_MODELS` — comma-separated model patterns limiting which models are offered in the selection
menus. Parsing (`config.ParseScopedModels`): split by `,`, trim, empty items are dropped, duplicates are
removed case-insensitively keeping the first spelling; empty/unset = all models. Matching
(`providers.InScope`): case-insensitive; `*` matches any runes including `/`, `?` matches one rune; a pattern
with `/` is matched against `providerID/modelID` (preset id or `models.json` provider id; model ids that
contain `/`, like OpenRouter's, need `openrouter/*` or the full path such as `openrouter/openai/gpt-4o-mini`);
a pattern without `/` matches only the model id. Scoping limits only the offered lists: the TUI `/model`
picker (a provider with no in-scope models contributes no preset rows; the current model row is kept and no
duplicate is added; "custom…" is always present), the model step of `/settings` → Providers → Connect (zero
in-scope models skip the
list and go straight to the model id input prefilled with the default model) and the web settings model
list (`GET /api/settings` `providers[].models` is filtered per provider; provider entries stay even when
empty). Explicit selection is not restricted: `/model <arg>`, `--model`, role models
(`roles.json`/per-role env) and the custom model input accept out-of-scope models. The CLI `--models <list>`
flag (`run`/`tui`/`web`/`rpc`) overrides the variable for the process and is kept after settings changes; see
[cli-rpc.md](cli-rpc.md), "Extra flags".

### OpenCode Go
`opencode-go` is a preset for the OpenCode Go subscription from the OpenCode Console
(https://opencode.ai/console/go; key hint https://opencode.ai/console): API `openai`, OpenAI-compatible
Chat Completions base URL `https://opencode.ai/inference/go/openai/v1` (the gateway translates every Go text
model to the requested API family; an Anthropic-compatible alternative base URL
`https://opencode.ai/inference/go/anthropic` can be set via a `models.json` override), default model
`kimi-k3`. The bundled model list is a static snapshot of all 34 chat models from
`GET https://opencode.ai/inference/go/openai/v1/models` (`type: "chat"` only, `decision`/`embedding`
excluded): `limit.context` → context window, `limit.output` → `maxTokens`, `cost.text` → prices,
model `name` → `desc` (e.g. `kimi-k3`, `deepseek-v4.1-flash`, `deepseek-v4-pro`, `glm-5.4`, `glm-5.3`,
`grok-4.7`, `gpt-6-luna`, `claude-haiku-5-5`, `qwen3.8-max`, `muse-ember-1.1`, `subq-savant-1.5`, …).
The live list at https://opencode.ai/inference/go/v1/models changes over time — override or add models
via `models.json`.
The preset declares `KeyEnv: "OPENCODE_API_KEY"` (metadata; `providers.Load` does not copy it into
`Provider.APIKey`). At runtime the key is resolved by `app.providerKeyResolver` (`app.New`, `PersistSettings`,
`RefreshProviderKeys`): explicit env `AI_API_KEY`/`ARES_API_KEY` (or a role's `ARES_<ROLE>_API_KEY`/
`api_key_env`) > the active stored named key for the matched provider preset (see "API keys (named,
encrypted)") > the `KeyEnv` environment variable `OPENCODE_API_KEY` when the provider matched for the
config (or for a role's own provider/base URL override) has `KeyEnv` set and the variable is non-empty. The
env fallback is used for requests (all interfaces: `run`, `rpc`, `tui`, `web`) WITHOUT writing it into
`ares.db` or the process env. Selecting the `opencode-go` preset/model in the TUI (`/model`, the `/settings`
→ "Providers" → "Connect" flow with an empty key input) does not persist `OPENCODE_API_KEY` elsewhere; the
DB gets a key only when the user types one, Connect applies a `models.json` explicit `apiKey`, or a named
key is stored via `/settings` → "Providers" → "List" → actions. Rotating `OPENCODE_API_KEY` in the
environment takes effect on the next start/reload; the key can alternatively be stored via `/settings` →
"Providers" → "Connect" (or a List action) or `AI_API_KEY`. The key must be a Personal API key created in
OpenCode Console → API keys → Create API key (`oc_sk_...`, Expiration: Never, Models only), not an OAuth
login token.
Subscription plans (Go $10/mo, Go Plus, Go Teams; the shared monthly allowance with 5-hour = 20% and weekly
= 50% windows — see the Console/docs). Authentication: `Authorization: Bearer <Console API key oc_sk_...>`.

Client requirements ARES follows (required by OpenCode Go for routing/prompt caching):
- `User-Agent: ares/<version>` on all LLM requests (all providers; version from `buildinfo.Version` without
  the leading `v`, empty → `ares/dev`);
- stable `x-opencode-session: ses_<session>` per conversation — the same id for compaction and branch
  summaries of the session; subagents use their own `ses_<childID>`; ephemeral runs (`--no-session`) get a
  random `ses_...` that stays stable for the run. Key probes (`self_config` validate and
  `Runtime.ProbeProvider`/`ProbeProviderWithKey`/`ProbeProviderWithKeyAt`) also send it (`ses_probe_<hex>`
  unless the model has an explicit `x-opencode-session` header from `models.json`) — OpenCode Go answers
  `400 MissingSessionID` otherwise, before checking the key.

Error notes: 401 — invalid/expired/revoked/incompletely copied key; 403 `EntitlementError` ("OpenCode Go
subscription required") when the workspace has no active Go subscription; free-tier chat models return 403
for third-party clients (use paid/Go models); workspace privacy/region settings may restrict some models
(Global region / training opt-in — set in the Console). Usage/limits endpoint:
`https://opencode.ai/inference/go/v1/usage` — a free `GET` with `Authorization: Bearer <key>` that does not
spend generation/limits; key probes use it as a pre-check: `401` fails immediately with a localized
"invalid/expired/revoked" message and `403` fails with the server message (key valid, no Go subscription),
both without a chat request; other statuses or network errors fall back to the minimal chat probe. The
`401`/`403` chat error hint is localized (`en`/`ru`) and points to the Providers menu / `AI_API_KEY` / env.

### Agents (`agents.json`)
Lookup: `ARES_AGENTS_FILE` (must exist; a relative path resolves against the settings dir) →
`<settings dir>/agents.json` → `<ARES_DATA_DIR>/agents.json`; no file → built-in agents, plus legacy
`roles.json` (see below). The file is strict JSON: unknown fields are rejected.

Top level: `default_agent` (default `orchestrator_smart`; the primary agent for new sessions and CLI runs)
and `agents` — a map `id → agent`. Agent fields:

| field | meaning |
|-------|---------|
| `description` | human-readable description |
| `mode` | `primary` \| `subagent` \| `all` (default `primary` for a new custom agent) |
| `model` | string `"presetID/modelID#effort"` (or just `"modelID"`), object `{"preset", "model", "thinking"}`, or `null` |
| `fallback` | ordered list (max 8) of backup model specs `"preset/model[#effort]"` or `"model[#effort]"` tried when the primary provider fails (429/5xx/network/timeout/401/402/403/404, balance/quota errors) |
| `thinking` | `minimal`\|`low`\|`medium`\|`high`\|`xhigh`\|`max`; overrides `#effort` from `model` |
| `system` | system prompt (required, non-empty, for a new custom agent) |
| `tools` | `"*"` or a list of tool names (required for a new custom agent; `delegate` is forbidden here) |
| `can_delegate` | allow the `delegate` tool |
| `delegate_to` | list of agent ids; `[]` = nobody; default for a delegating custom agent = all other non-hidden `subagent`/`all` agents; default lists (incl. `orchestrator_smart`'s `worker`, `reviewer`, `worker-very-smart`, `explore`) are filtered when a target is `disabled`, while an explicit `delegate_to` to a disabled role is a validation error |
| `max_steps` (alias `steps`) | per-agent step limit; `0` = unlimited; default inherits `ARES_MAX_STEPS` |
| `max_cost_usd` | per-turn cost budget in USD for the root turn including delegated subagents; number `>= 0`, `0` = no limit (default); wins over the global `ARES_MAX_COST_USD` when `> 0`; see "Per-turn cost budget" |
| `provider` | `openai` \| `anthropic` |
| `base_url` | explicit endpoint |
| `api_key_env` | env var name for the agent's key |
| `hidden` | hidden from pickers/subagent lists and default delegation lists, still runnable and delegable by explicit name |
| `disabled` | `true` removes the agent (built-in or custom) from the configuration |

Model resolution: `presetID` is looked up via `providers.Load(settingsDir)` (built-in presets +
`models.json`, case-insensitive) and supplies the preset's API, base URL, model and `RoleConfig.ProviderID`
(the canonical preset/models.json id, e.g. `alibaba` — used to pick the `provider_keys` key bucket); `#effort`
sets the reasoning effort (`minimal|low|medium|high|xhigh|max`); an explicit `thinking` wins over `#effort`.
Explicit `provider`/`base_url` override the preset values: `provider` is an API type (`openai`/`anthropic`,
case-insensitive) or a provider preset/models.json id (`alibaba`, `deepseek`, ...). An API type without
`base_url` clears the preset-derived base URL so the provider default applies (e.g.
`model: "opencode-go/kimi-k3"` + `provider: "anthropic"` → `https://api.anthropic.com`) and clears
`ProviderID`; a provider id sets `ProviderID` to the canonical preset id, `provider` to the preset API and,
without `base_url`, takes the preset's base URL (it is NOT cleared); an explicit `base_url` still wins while
`ProviderID` stays (a proxy to a known provider). An unknown provider string is a localized error
(`roles.error.agentProviderIDUnknown`). Legacy `roles.json` `provider` semantics are unchanged
(`openai`/`anthropic`); with `agents.json` present it may still supply `base_url` when `agents.json` did not
set it explicitly. A model without `/` is used as the model name with defaults; an unknown preset or invalid
effort is a localized error. Per-role env `ARES_<ROLE>_PROVIDER` (API type) overrides explicit `provider` and
clears `ProviderID`.

Fallback models (`agents.json` `"fallback": ["alibaba/qwen4-max", ...]`): up to 8 specs, each parsed like
`model` (`"preset/model[#effort]"`, or `"model[#effort]"` which keeps the role's provider/base URL/`ProviderID`);
an unknown preset or invalid `#effort` is a localized `agents.json` load error (`roles.error.presetNotFound`
/ `roles.error.agentThinking`), duplicate specs give `roles.error.agentFallbackDuplicate`, more than 8 gives
`roles.error.agentFallbackTooLong`; no nested fallback. The list is edited in the TUI via `/settings` →
"Fallback" and Providers → Models → "Add to fallback" / "Remove from fallback" (`roles.SetAgentFallback`:
trimmed non-empty unique specs, ≤8, written 2-space atomically preserving other fields; an empty list removes
the field; the roles reload and the file is rolled back on error). The
list is preserved by `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent` and exposed as
`RoleConfig.FallbackModels`. At runtime `AgentSystem.Run` resolves candidates with
`roles.ResolveFallbackModels` (clears the candidate's `APIKey`/`APIKeyEnv`/nested fallback), skips a candidate
equal to the primary model, resolves each candidate's API key via `Runtime.ResolveFallbackKey`: a candidate on
the SAME provider/endpoint as the base role inherits the base role's resolved key (`runCfg.APIKey`, including
a key from the role's `api_key_env`/`ARES_<ROLE>_API_KEY`); a candidate on ANOTHER endpoint gets only the
global `AI_API_KEY`/`ARES_API_KEY`, the active key of its own `ProviderID`/`MatchIn` bucket or its
`KeyEnvList()` — never the role's `api_key_env`/`ARES_<ROLE>_API_KEY` (fail-closed on resolver errors) — and
skips a candidate whose preset has `needsKey: true` but no key (when no `LLMFactory`). A
fallback is tried inside the current turn only after primary retries are exhausted or on 401/402/403/404 or a
money/quota error (`insufficient_balance`, `insufficient_quota`, `quota exceeded`, `credit balance`, `billing`,
`payment required`, `arrearage`, `欠费`, `余额不足` … in any status — e.g. Anthropic 400 `credit balance is too
low`, OpenAI 429 `insufficient_quota`, DeepSeek 402 `Insufficient Balance`); HTTP 402 is not transient and is
not retried (goes straight to fallback) while 429/5xx are retried per `ARES_LLM_RETRIES` and then fall back.
Only
when the failure is a provider/network/timeout/auth/not-found/money error — never on context cancel (Esc/Ctrl+C),
never when the primary already streamed text deltas (no duplicated output), and never on context overflow
(that path stays with the existing `RecoverOverflow`/compaction). The first working candidate becomes the active
LLM for the rest of the turn (later tool-call steps use it without re-calling the failed primary; the next turn
starts from the role's primary model again); usage records use the fallback provider/model/effort and a
`fallback` event (`type: "fallback"`, `message: "preset/model"`, no secrets) is emitted; if all candidates fail
the returned error wraps the primary error and each failed candidate (`primary; fallback <label>: <err>`, so
`errors.Is`/`errors.As` for the primary keep working), and a candidate that streamed deltas and then failed
stops the chain — its own error (wrapped with its label) is returned while the already streamed text is saved
as a partial assistant message. Without `fallback` behavior is unchanged.

Merge and precedence: per-role env `ARES_<ROLE>_*` (uppercase prefix: letters/digits kept, other characters
→ `_`; `worker-very-smart` → `VERY_SMART`, `orchestrator_smart` → `ORCHESTRATOR_SMART`, custom agent `foo`
→ `ARES_FOO_MODEL`/`_BASE_URL`/`_API_KEY`/`_PROVIDER`/`_REASONING_EFFORT`/`_LLM_TIMEOUT`) > `agents.json` >
legacy `roles.json` > built-in defaults (per field: `roles.json` may override any existing agent — a
built-in or a custom agent defined in `agents.json` — but only fields not explicitly set in `agents.json`;
env still wins over both). With `agents.json` present the agent set is built-ins + entries from
`agents.json`; `disabled: true` removes an agent; `roles.json` cannot add agents, and `replace_defaults` is
ignored. Without `agents.json` the legacy `roles.json` semantics are preserved.

Validation: a new custom agent needs a non-empty `system` and `tools`; ids must not contain whitespace or
`/`; in the fullscreen TUI custom agents are created and deleted directly: `/agent` → "Agent settings…" →
"+ Add agent…" (step-by-step wizard: id with validation, description, mode, model, required system prompt,
tools preset or manual selection, `can_delegate`; saved via `roles.AddAgent` with a strict-schema check and
atomic write) and "Delete agent" (non-built-in agents only; `roles.DeleteAgent` deletes only the
`agents.<id>` entry from `agents.json` — a role defined only in legacy `roles.json` is not deleted and the
TUI shows `tui.agent.deleteNotInFile`);
`default_agent` must exist, not be disabled or hidden, and have mode `primary` or `all`; every
`delegate_to` target must exist, not be disabled, and have mode `subagent` or `all` (a `primary`-only agent
cannot be delegated to; a `subagent`-only agent cannot be the default primary; an explicit `delegate_to` to a
disabled role is an error, while inherited built-in/generated default lists automatically drop disabled
targets, e.g. `{"agents":{"explore":{"disabled":true}}}` loads and removes `explore` from
`orchestrator_smart`'s default list); tools are checked against
the available tools (`mcp_*` and `plugin_*` names are tolerated; `delegate` is forbidden in `tools`). An
explicit `tools` list in `agents.json` (without `"*"`) is a strict allowlist (`RoleConfig.ToolsStrict`):
besides the listed built-in tools it enables only exact `mcp_*`/`plugin_*` names from the list and prefix
patterns `mcp_<prefix>*`/`plugin_<prefix>*` (the prefix before `*` is matched literally — include `_` for a
server/plugin: `mcp_github_*`, `plugin_ponytail_*`, not `mcp_github*`); MCP, plugin and integration tools are
not added automatically. Without an explicit `tools` (built-in agents, legacy `roles.json`) the old behavior
stays (all non-builtin tools are available to every role, except `plugin_*` for `explore`); `"*"` still means
all tools except `delegate`. `PrimaryAgents()`
returns the ordered list of non-hidden `primary`/`all` agents (used by agent pickers). `hidden` agents are
excluded from pickers and default delegation lists but can still be delegated to by name.

Examples:

```json
{
  "default_agent": "orchestrator_smart",
  "agents": {
    "worker": { "model": "opencode-go/kimi-k3#high" },
    "plan": { "disabled": true },
    "researcher": {
      "description": "Read-only researcher",
      "mode": "subagent",
      "model": { "preset": "deepseek", "model": "deepseek-v4-pro", "thinking": "medium" },
      "system": "You research the codebase and report findings.",
      "tools": ["workspace_read", "workspace_list", "knowledge_search", "knowledge_read", "knowledge_list"]
    }
  }
}
```

Default primary is `orchestrator_smart`. Primary-capable sessions: a session whose saved role exists and
has mode `primary` or `all` (including a hidden primary-capable agent and legacy `orchestrator`) can be
continued, forked or opened/switched (CLI `--continue`/`--fork`/`--session`, RPC, TUI `/sessions`, web
`POST /api/sessions/{id}/messages`) and runs under its own saved role with that agent's config, model and
prompt; subagent-only roles are rejected. `--continue` picks the newest primary-capable session. Existing
sessions with role `orchestrator` keep running as the simple orchestrator; the storage/import default role
`orchestrator` remains a valid primary-capable agent. New sessions use `orchestrator_smart` unless
`default_agent` (or the legacy `primary`) overrides it.

The fullscreen TUI can edit per-agent model/effort directly (`/agent` → "Agent settings…" → agent →
"Model and effort…"; see [tui.md](tui.md), "/agent"): saving writes `agents.<id>.model = "preset/model"`
and optional `agents.<id>.thinking` into `agents.json` (other agents, top-level fields and `default_agent`
are preserved; map key order/indentation may change) and reloads roles via `PersistSettings(nil, nil)`
(rollback of the file on a reload error). "Default (inherit)" / "Reset to default model" removes the
`model` and `thinking` fields of the agent. The same TUI settings also edit the agent's system prompt
(`/agent` → "Agent settings…" → agent → "System prompt…": view the effective prompt, edit the custom
`agents.<id>.system` in the external editor (`$VISUAL`/`$EDITOR`), reset to the built-in default) via
`roles.SetAgentSystemPrompt`, which writes `agents.<id>.system` atomically (other fields preserved, the file
is created when absent) and removes the field when the prompt is empty/whitespace. The file is chosen by
the same lookup rules; if no `agents.json`
exists, `<settings dir>/agents.json` is created — creating it switches from legacy `roles.json`-only
semantics to `agents.json` precedence rules above.

### Per-turn cost budget (`max_cost_usd` / `ARES_MAX_COST_USD`)
Optional cost limit for one agent turn in USD, including delegated subagents.

- **Configuration**: `max_cost_usd` in `agents.json` (number `>= 0`, default `0` = no limit; negative, `NaN`,
  `Infinity` or a non-number is rejected: `roles.error.maxCostUSD` for a negative value, a JSON error for a
  non-number; the same strict schema is used by `Load`, `ValidateAgentsContent` and `self_config`) or the global
  `ARES_MAX_COST_USD` (0/empty/invalid = no limit; read from the process env or a `settings` row of `ares.db`,
  since settings are loaded into the env map; it is **not** one of the 13 `self_config` settings keys).
  Precedence: the root role's `max_cost_usd` (`> 0`) wins over the global `ARES_MAX_COST_USD`; a role value of
  `0` inherits the global one. The field is preserved by `/agent` "Agent settings" (`roles.SetAgentModel` /
  `ResetAgentModel` / `WriteAgentsContent` rewrite only `model`/`thinking`). It works for normal TUI/`run`
  sessions and for `ares run --no-session` (ephemeral) runs alike. Legacy `roles.json` has no `max_cost_usd`.
- **Shared tracker**: the root `AgentSystem.Run` + `RunAgent` creates one tracker in `context.Context`
  (`costTracker`: mutex-protected `limit`/`spent`) with the root turn limit. Every delegated subagent of that
  turn shares the **same** tracker through `ctx` — their spending is added to the root turn total. A subagent's
  own `max_cost_usd` in `agents.json` does **not** override an already created root turn tracker (one budget per
  turn — the root limit is the ceiling); a subagent's own `max_cost_usd` applies only when it runs as an
  independent root turn without an inherited tracker. Each new user turn (a new `Run` call) starts a fresh
  tracker with `spent = 0`, so work can continue with the full budget after a budget stop.
- **What is counted**: `Usage.CostUSD` of successful LLM responses — the same value saved in the session usage
  and shown in `/detail` (`usage_stats`), including the local `CostUSD` estimate from the model `cost` when the
  provider did not return `usage.cost`. Tool executions (`Kind="tool"`) add nothing. The budget is checked at
  the start of each loop iteration, **before** `steps++`, `PrepareRequest` (mid-turn auto-compaction) and the
  next LLM call. Therefore a turn stops between steps, not mid-request: the final completed step may overshoot
  the limit by its own cost, while all tool results of the previous step are already saved (the model history
  holds paired `tool_call` → `tool` results and remains valid). Background summary LLM calls made by
  auto-compaction are not part of the loop's LLM responses and are not added to the tracker.
- **Behavior on limit (`spent >= limit`)**: the loop ends **softly** with `err == nil` and
  `StopReason = "budget"` (`agent.StopBudget`); one `EventDone` with `stop_reason: "budget"` is emitted
  (`ares run --mode json` / RPC see it; text `ares run` prints `event.doneBudget`, TUI prints `tui.doneBudget`).
  No fake error message is added to the session history; the user sees a localized notice that the cost budget
  limit was reached. `FormatUsageSummary` in the TUI still shows the real `cost:` value when `CostUSD > 0`.
  If a subagent stopped by the shared budget, the `delegate` tool result returned to the parent model starts
  with the localized note `agent.subagentBudgetNote` (and `EventSubagentEnd` carries `stop_reason: "budget"` /
  `event.subagentEndBudget` / `tui.subagentEndBudget`), after which the parent also stops at the start of its
  next iteration without spending another LLM call.
- **Exit code**: `ares run` exits with **`2`** on `budget` (same as `max_steps`; `0` = final answer, `1` =
  error) — see [cli-rpc.md](cli-rpc.md).
- **Continuing**: send the next message in the same session — the new turn gets a fresh tracker (`spent = 0`)
  and the full budget, and the previous turn's history is intact.

### Knowledge auto-context (`ARES_KNOWLEDGE_AUTO_CONTEXT`)
Default on (`ARES_KNOWLEDGE_AUTO_CONTEXT` unset/`1`/`true`; `0`/`false`/`off`/`no`, case-insensitive, disable it;
can also be set as a `settings` row of `ares.db`, it is **not** one of the 13 `self_config` settings keys).
On the first turn step the root agent locally selects up to 3 relevant notes from the knowledge store
(`<knowledgeDir>`) for the user request and appends a reference `<knowledge-context>` block (≤ 1500 runes,
local BM25-like lexical match, no network/embeddings, note text passes `security.Redact`, service tags are
stripped) to the **end** of the system prompt of that turn only. The block is added only for a root
non-ephemeral turn (`depth == 0`, not `--no-session`) with a non-empty `ARES_KNOWLEDGE_DIR`; subagents never
get it; an empty/missing knowledge dir, small talk or insufficient matches give an empty block (no tokens
added, the directory is never created by reading). The block is never written to the session message history
(`Storage`) — it exists only in the turn's `SystemPrompt`; full algorithm, thresholds, caps and examples are
in [sessions.md](sessions.md), "Knowledge auto-context".

### Knowledge vault sync (git)

The knowledge vault (`ARES_KNOWLEDGE_DIR`, default `$ARES_DATA_DIR/knowledge`) can be synchronized between
computers through a remote git repository — typically a private GitHub repo over HTTPS. An Obsidian-compatible
vault is a normal git repository: `.obsidian/` config is tracked, `.obsidian/workspace*.json`, `.obsidian/cache`,
`.trash/`, `.DS_Store`, `Thumbs.db` and `locks/` are ignored. The engine lives in `internal/knowledge/sync.go`;
it is exposed by `ares knowledge status|pull|push|sync` (CLI), the `knowledge_sync` tool and the TUI
`/settings` → "Knowledge sync" item.

Environment variables (also exportable as `settings` rows of `ares.db`; they are **not** among the 13
`self_config` settings keys):

- `ARES_KNOWLEDGE_SYNC_REMOTE` — remote: `owner/repo` (expanded to `https://github.com/owner/repo.git`), a git
  URL (`https://…`, `ssh://…`, `git@github.com:owner/repo.git`, `file:///…`) or a local path. If unset, the
  vault repository's `origin` remote is used.
- `ARES_KNOWLEDGE_SYNC_BRANCH` — branch to sync (default: the current vault branch, else `main`); validated
  before any repository/working-tree change (the directory lock file `locks/knowledge.lock` is a normal
  artifact of taking the lock).
- `ARES_KNOWLEDGE_SYNC_TOKEN` — GitHub token for HTTPS remotes (secret). It is registered via
  `security.RegisterSecret` and masked in every error/output; for HTTPS `github.com` remotes it is passed as
  `https://x-access-token:<token>@github.com/...` only as a git command argument (`-c credential.helper=`
  disables credential helpers, `.git/FETCH_HEAD` is removed, `git remote add/set-url` is never called, so the
  token is never written to `.git/config`, `FETCH_HEAD`, logs or errors; like any process argv it is visible
  to other processes of the same user). For ssh, local paths and non-github hosts the token is ignored. The
  masked remote (`https://***@github.com/…`) is what `status`, the tool and the TUI show.

Behavior:

- `status` is offline (no network, no locks): repository/branch/masked remote/token presence, uncommitted
  changes (excluding `locks/`), and ahead/behind against `refs/remotes/origin/<branch>` from the last fetch
  (detached HEAD is reported; no remote is not an error).
- `pull` (vault must already be a git repository, otherwise a `notRepo` error): `locks/` is added to
  `.git/info/exclude` best-effort before stashing; local changes are autostashed
  (`git stash push --include-untracked`), remote branch is fetched by explicit refspec (no URL stored in the
  config) and the local branch is rebased onto it; the stash is popped afterwards. A rebase conflict aborts the
  rebase and restores the original state (`local commits and files are preserved, working tree is clean`).
  Cancellation/timeout never skips recovery: `rebase --abort`, the diagnostic `status` and restoring the stash
  run with a separate non-canceled context (30 s timeout), so a canceled pull still returns local changes to
  the working tree (if the stash pop fails, the error says local changes are kept in `git stash`) and leaves no
  rebase in progress; a canceled rebase reports the context error rather than a conflict.
  Unknown remote branch → nothing to pull. A stash pop conflict keeps the entry in `git stash` and leaves
  conflict markers in the working tree (`stashConflict`); while the index has unmerged entries, `pull`/`push`/
  `sync` fail with `unmerged` until the conflict is resolved manually (conflict markers are never committed or
  pushed). No `reset --hard`, `clean` or force is ever used.
- `push`/`sync`: initialize the repository if needed (`git init` + `symbolic-ref HEAD refs/heads/<branch>`,
  `locks/` is added to `.git/info/exclude` best-effort). On a fresh vault without commits the remote branch is
  fetched first (`checkout -B <branch> <trackingRef>` when the remote branch exists), then the default
  `.gitignore` is created only when absent (a `.gitignore` received from the remote is kept as-is and never
  overwritten), then local changes are committed as `knowledge: sync <UTC RFC3339>` (fallback identity
  `-c user.name=ARES -c user.email=ares@localhost` when git identity is unset) and pushed; on a repository with
  commits the order is commit → fetch+rebase → push. Push is `HEAD:refs/heads/<branch>` without force/-u
  (fast-forward only; on rejection the local commit stays). If HEAD already equals the remote-tracking ref,
  nothing is pushed. Failures are reported before any repository/working-tree change (the directory lock file
  `locks/knowledge.lock` is a normal artifact of taking the lock); an invalid branch or missing remote is
  reported before the repository is even initialized.
- `pull`/`push`/`sync` take the same per-directory process mutex + OS file lock (`locks/knowledge.lock`) as
  `knowledge_write`, so sync is atomic relative to note writes; a rebase/merge already in progress or an
  unmerged index aborts with `inProgress`/`unmerged`. All git calls run without a shell
  (`selfupdate.RunProcessEnv`, 60 s timeout per command, `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`,
  `LC_ALL=C`), and all error text is sanitized (token redaction + `security.MaskURLSecrets`).
- CLI exit codes: 0 on success (including up to date), 1 on error. `ares knowledge status --json` prints the
  `SyncState` JSON.
- Read-only roles (`reviewer`, `plan`): the `knowledge_sync` tool is available and only the `status` action is
  allowed; `pull`/`push`/`sync` are denied. `explore` does not get the tool; all other roles with the knowledge
  read set do.
- `ares eval` excludes `knowledge_sync` (a real remote from the user's env is outside the eval sandbox).

### Self-reconfiguration (`self_config`)
The `self_config` agent tool lets an agent reconfigure ARES on the user's request with validation before
any change; it is available to all built-in agents with `readTools` (not `explore`) and is `ExecutionMode: "sequential"`.
Actions (required `action`): `get` (current `agents.json` `path`/`exists`/`content` plus
`content_masked`, effective `default_agent`, effective agents with disabled omitted and `base_url` masked,
effective global settings, and `warnings` — never API keys or secrets; masking applies only to actual URL
strings with userinfo (`scheme://…`, parsed by `url.Parse` with `User != nil`, e.g. `base_url`) recursively
inside the returned `agents.json` content — other strings (system prompts/descriptions containing `x:y@`)
stay unchanged; the output remains valid JSON, `content_masked: true` and a warning are set only when a
real URL userinfo was masked — credentials in `base_url` must be re-entered on apply), `validate`,
`apply`. Parameters: `config` — optional full `agents.json` document (same schema,
strict JSON; the whole candidate file content, validated through the same merge/validation path as
`agents.json` loading, including built-in and legacy `roles.json` merge and tool validation), and/or
`settings` — optional map of string values for **13 allowed global keys only**: `ARES_PROVIDER`,
`ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`,
`ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`,
`ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION` (other keys are rejected). At least one of
`config`/`settings` is required for `validate`/`apply`.

Validation (`validate`, and the first phase of `apply`): schema/settings validation through the same
config/roles rules (schema failures and a missing/invalid `ARES_AGENTS_FILE` path return `ok:false` with
`errors` and make no network calls — for both `config` and settings-only requests), then a live model health
probe — a minimal real chat request for every distinct effective `(provider, base_url, model, resolved API
key)` (the same endpoint/model with different keys is probed separately; OpenAI-compatible or Anthropic
Messages: `x-api-key`/`/v1/messages`). With `config` given, all effective agents are probed; for
settings-only, the resulting global model and the default agent's effective model are probed. Probe timeout
is `min(LLMTimeout, 60 s)`; the API key is resolved with runtime precedence (explicit env > stored named key
of the endpoint bucket > preset `KeyEnv`). All error text and URLs are sanitized (`security.Redact` +
`security.MaskURLs`; userinfo in URLs is masked in validation and probe errors; `probed[].provider`,
`probed[].base_url` and `probed[].model` are sanitized too). The probe performs real
network requests and may spend tokens by design. `validate` returns `{ok, errors, warnings,
probed[{provider, base_url, model, ok, error?}], default_agent, agents_count}`.

`apply` runs the same validation + probe first; if `ok` is false nothing is written. A failed `apply`
before the first mutation creates neither `agents.json` nor `ares.db` (the settings snapshot stats the DB
first and does not create it). Only when everything passes it writes canonical `agents.json` (when `config` is given: 2-space JSON without HTML escaping and
with a trailing newline, atomic; creates `<settings dir>/agents.json` if no file exists; same
`ARES_AGENTS_FILE` → settings dir → data dir lookup as above) and/or applies `settings` through
`PersistSettings`, reloads runtime roles/config, and returns `{ok, applied:{agents_file?, settings, probed},
default_agent, note}` — changes take effect from the next turn. Any failure after the first mutation rolls
back best-effort (restores the previous `agents.json` or removes a newly created one, restores DB settings
and process/runtime env snapshots, reloads). Creating `agents.json` switches from legacy `roles.json`-only
semantics to `agents.json` precedence rules (see above).

Read-only roles (`plan`, `reviewer`) may use `get` and `validate` only; `apply` is denied
(`self_config: role %q is read-only; apply is not allowed`). API keys are **not** managed by `self_config`
(`AI_API_KEY`/`ARES_API_KEY` and stored named provider keys are not allowed settings and are never returned
by `get`); manage them via `/settings` → Providers → `Connect`/`List` or environment variables. The tool is
described in the agent core reference — [agent.md](agent.md), "Agents and orchestration".

### Legacy roles (`roles.json`)
Lookup: `ARES_ROLES_FILE` (must exist; relative paths from the settings dir) → `<settings dir>/roles.json`
→ `<ARES_DATA_DIR>/roles.json`; no file → built-in defaults. Role fields: `description`, `provider`, `model`
(a plain model name, no preset resolution), `base_url`, `api_key_env`, `reasoning_effort`
(`minimal|low|medium|high|xhigh|max` or empty), `llm_timeout` (positive integer seconds), `system_prompt`,
`tools` (list of names or `"*"`), `can_delegate`, `delegate_to` (`[]` = nobody), `max_steps` (`0` = unlimited), `mode`,
`hidden`; top level: `primary`, `max_delegation_depth` (default 1), `replace_defaults`. Without
`agents.json` file roles merge with built-ins and a new role requires `system_prompt` and `tools`; with
`agents.json` present only fields of existing agents (built-ins and custom agents from `agents.json`) that
`agents.json` did not explicitly set are overridden. Example — `roles.example.json`.

### Built-in provider presets
Besides the original presets (`deepseek`, `openai`, `anthropic`, `openrouter`, `google`, `groq`, `mistral`,
`xai`, `opencode-go`, `ollama`, `lmstudio`, `custom`) ARES bundles an expanded static catalog generated from
the public [models.dev](https://models.dev) catalog (`api.json`) and Pi base URLs. Every preset has a static
`baseUrl`, `api`, key env names, default model and up to 6 of the newest tool-calling text models (context
window, output limit, prices in USD per 1M tokens where known; the Alibaba Token Plan presets list the full
25-model plan catalog instead of 6). Nothing is fetched at runtime. The original
presets keep their first models and get new models appended to the end. An `existingModelAdditions` entry
whose id already exists updates that model in place (context/MaxTokens/desc/cost/thinkingLevelMap are
merged when explicitly set, order and id are preserved — e.g. `deepseek-flash` gets 1,048,576 context,
393,216 output and its cost/thinkingLevelMap); other entries are appended. The DeepSeek preset contains
`deepseek-flash` and `deepseek-v4-pro`; the old aliases `deepseek-chat`/`deepseek-reasoner` were removed
(the provider `/models` no longer lists them).

| `id` | Name | api | baseUrl | keyEnv / keyEnvs | defaultModel |
| --- | --- | --- | --- | --- | --- |
| `deepseek` | DeepSeek | openai | `https://api.deepseek.com` | `DEEPSEEK_API_KEY` | `deepseek-flash` |
| `openai` | OpenAI | openai | `https://api.openai.com/v1` | `OPENAI_API_KEY` | `gpt-4o-mini` |
| `anthropic` | Anthropic | anthropic | `https://api.anthropic.com` | `ANTHROPIC_API_KEY` | `claude-sonnet-4-5` |
| `openrouter` | OpenRouter | openai | `https://openrouter.ai/api/v1` | `OPENROUTER_API_KEY` | `openai/gpt-4o-mini` |
| `google` | Google (Gemini) | openai | `https://generativelanguage.googleapis.com/v1beta/openai` | `GEMINI_API_KEY`, `GOOGLE_API_KEY` | `gemini-2.5-flash` |
| `groq` | Groq | openai | `https://api.groq.com/openai/v1` | `GROQ_API_KEY` | `llama-3.3-70b-versatile` |
| `mistral` | Mistral | openai | `https://api.mistral.ai/v1` | `MISTRAL_API_KEY` | `mistral-large-latest` |
| `xai` | xAI (Grok) | openai | `https://api.x.ai/v1` | `XAI_API_KEY` | `grok-3` |
| `opencode-go` | OpenCode Go | openai | `https://opencode.ai/inference/go/openai/v1` | `OPENCODE_API_KEY` | `kimi-k3` |
| `ollama` | Ollama | openai | `http://localhost:11434/v1` | вЂ” | `llama3.2` |
| `lmstudio` | LM Studio | openai | `http://localhost:1234/v1` | вЂ” | `local-model` |
| `custom` | Custom | openai |  | вЂ” |  |
| `cerebras` | Cerebras | openai | `https://api.cerebras.ai/v1` | `CEREBRAS_API_KEY` | `inkling-2-small` |
| `together` | Together AI | openai | `https://api.together.ai/v1` | `TOGETHER_API_KEY` | `deepseek-ai/DeepSeek-V4.1-Flash-1214` |
| `fireworks` | Fireworks AI | openai | `https://api.fireworks.ai/inference/v1/` | `FIREWORKS_API_KEY` | `accounts/fireworks/models/hy4p1-flash` |
| `huggingface` | Hugging Face | openai | `https://router.huggingface.co/v1` | `HF_TOKEN` | `tencent/Hy4.1-flash` |
| `nvidia` | Nvidia | openai | `https://integrate.api.nvidia.com/v1` | `NVIDIA_API_KEY` | `qwen/qwen4-35b-a3b` |
| `baseten` | Baseten | openai | `https://inference.baseten.co/v1` | `BASETEN_API_KEY` | `deepseek-ai/DeepSeek-V4.1-Flash-1214` |
| `deepinfra` | Deep Infra | openai | `https://api.deepinfra.com/v1/openai` | `DEEPINFRA_API_KEY` | `inclusionAI/Ling-3.3-flash` |
| `siliconflow` | SiliconFlow | openai | `https://api.siliconflow.com/v1` | `SILICONFLOW_API_KEY` | `deepseek-ai/DeepSeek-V4-Flash-Vision-Exp` |
| `siliconflow-cn` | SiliconFlow (China) | openai | `https://api.siliconflow.cn/v1` | `SILICONFLOW_CN_API_KEY` | `deepseek-ai/DeepSeek-V4.1-Flash` |
| `alibaba` | Alibaba | openai | `https://dashscope-intl.aliyuncs.com/compatible-mode/v1` | `DASHSCOPE_API_KEY` | `deepseek-v4.1-flash-1214` |
| `alibaba-cn` | Alibaba (China) | openai | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `DASHSCOPE_API_KEY` | `deepseek-v4.1-flash` |
| `zai` | Z.AI | openai | `https://api.z.ai/api/paas/v4` | `ZHIPU_API_KEY`, `ZAI_API_KEY` | `glm-5.4` |
| `zai-coding-plan` | Z.AI Coding Plan | openai | `https://api.z.ai/api/coding/paas/v4` | `ZHIPU_API_KEY`, `ZAI_API_KEY` | `glm-5.4` |
| `zhipuai` | Zhipu AI | openai | `https://open.bigmodel.cn/api/paas/v4` | `ZHIPU_API_KEY` | `glm-5.4` |
| `moonshotai` | Moonshot AI | openai | `https://api.moonshot.ai/v1` | `MOONSHOT_API_KEY` | `kimi-k3.1-pro` |
| `moonshotai-cn` | Moonshot AI (China) | openai | `https://api.moonshot.cn/v1` | `MOONSHOT_API_KEY` | `kimi-k3.1-pro` |
| `kimi-code` | Kimi For Coding (kimi.ai) | openai | `https://api.kimi.ai/coding/v1` | `KIMI_API_KEY` | `k3.2-flash` |
| `minimax` | MiniMax (minimax.io) | anthropic | `https://api.minimax.io/anthropic/v1` | `MINIMAX_API_KEY` | `DeepSeek-Flash` |
| `minimax-cn` | MiniMax (minimax.cn) | anthropic | `https://api.minimax.cn/anthropic/v1` | `MINIMAX_API_KEY`, `MINIMAX_CN_API_KEY` | `DeepSeek-Flash` |
| `minimax-coding-plan` | MiniMax Token Plan (minimax.io) | anthropic | `https://api.minimax.io/anthropic/v1` | `MINIMAX_API_KEY` | `DeepSeek-Flash` |
| `stepfun` | StepFun (China) | openai | `https://api.stepfun.com/v1` | `STEPFUN_API_KEY` | `stepaudio-3-chat` |
| `chutes` | Chutes | openai | `https://llm.chutes.ai/v1` | `CHUTES_API_KEY` | `tencent/Hy4.1-Flash-TEE` |
| `requesty` | Requesty | openai | `https://router.requesty.ai/v1` | `REQUESTY_API_KEY` | `claude-opus-5-6` |
| `vercel-gateway` | Vercel AI Gateway | anthropic | `https://ai-gateway.vercel.sh` | `AI_GATEWAY_API_KEY` | `tencent/hy4.1-flash` |
| `alibaba-token-plan` | Alibaba Token Plan | openai | `https://token-plan.maas.qwencloudapi.com/compatible-mode/v1` | `ALIBABA_TOKEN_PLAN_API_KEY`, `QWEN_TOKEN_PLAN_API_KEY` | `qwen4-max` |
| `alibaba-token-plan-cn` | Alibaba Token Plan (China) | openai | `https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1` | `ALIBABA_TOKEN_PLAN_API_KEY`, `QWEN_TOKEN_PLAN_API_KEY` | `qwen4-max` |

Notes:
- `keyEnv` is the primary environment variable, `keyEnvs` are additional accepted names, checked in order by
  `Provider.KeyEnvList()` (`KeyEnv` first, then `KeyEnvs`, no duplicates). Standard provider env vars
  (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`, ...) resolve
  the key at runtime with lower priority than explicit `AI_API_KEY`/`ARES_API_KEY` and stored named keys and
  are never written to `ares.db`/env.
- Providers with a provider-specific thinking protocol (`together`, `nvidia`, `zai`, `zai-coding-plan`,
  `zhipuai`, `moonshotai`, `moonshotai-cn`) ship with `disableReasoningEffort: true`: ARES does not send
  `reasoning_effort` to them by default (override in `models.json` if the provider supports it).
- `minimax`, `minimax-cn`, `minimax-coding-plan` and `vercel-gateway` use `api: "anthropic"`; the MiniMax
  presets set `bearerAuth: true` (`Authorization: Bearer`), `vercel-gateway` uses `x-api-key` (as Pi does).
- `chutes` sets `maxTokensField: "max_tokens"`; other OpenAI-compatible presets use the automatic choice
  described under `models.json` below.
- Alibaba Token Plan presets (international and China endpoints) are subscription plans: they list the full
  plan catalog — all 25 tool-calling chat models, not capped at 6 (`qwen4-max` is the default;
  `deepseek-v4-pro-0813`, `glm-5.4`, `kimi-k3.1-pro`, …) — image and decision models are excluded; catalog
  prices are zero; keys come from `ALIBABA_TOKEN_PLAN_API_KEY` (alias `QWEN_TOKEN_PLAN_API_KEY`);
  `thinkingLevelMap` maps ARES effort levels to the effort variants a model exposes (nearest available level
  for unsupported ones); models without effort variants (`glm-5`, `glm-5.1`, `MiniMax-M2.5`) set
  `noReasoningEffort: true`.
- Not bundled natively (these require provider-specific OAuth/SigV4/ADC, not implemented in ARES):
  `amazon-bedrock` (AWS SigV4), `google-vertex` (Google ADC), `openai-codex` and `github-copilot` (OAuth
  subscriptions). Use OpenRouter, an OpenAI-compatible gateway via `models.json`, or a provider API key
  endpoint instead.

### Custom providers and models (`models.json`)
The optional `<settings dir>/models.json` file (usually `~/.ares/models.json`; the settings dir is
overridden by `ARES_HOME`) adds and overrides providers and models for the TUI menus: the `/model` picker
and arguments, the `/settings` → Providers → Connect flow (provider list, models, base URL, key hint,
`apiKey`). It is static
lookup data — no live model catalog is fetched (the built-in presets are a shipped snapshot of models.dev,
see "Built-in provider presets"); by itself the file does not change
`ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` (choose via `/model`, the `/settings` Providers → Connect flow, env or
the settings DB). Besides providers/models, it can configure HTTP headers, extra key env names, the
`max_tokens` field, reasoning effort suppression, Anthropic Bearer auth / prompt caching and model prices.
Schema:

```json
{
  "providers": {
    "myproxy": {
      "name": "My Proxy",
      "api": "openai",
      "baseUrl": "http://127.0.0.1:9999/v1",
      "apiKey": "$MY_PROXY_KEY",
      "keyEnv": "MY_PROXY_KEY",
      "needsKey": true,
      "keyHint": "https://proxy.example/keys",
      "defaultModel": "m1",
      "models": [
        {"id": "m1", "desc": "first", "context": 200000},
        {"id": "m2"}
      ]
    },
    "openai": {
      "baseUrl": "https://proxy.example/v1"
    }
  }
}
```

Provider fields: `name` (display name; defaults to the id for a new provider), `api` (`openai` |
`anthropic`; empty for a new provider → `openai`, empty for a built-in override keeps the built-in value),
`baseUrl`, `apiKey` (the provider key; never shown in the UI), `keyEnv` (optional environment variable name —
metadata like the built-in `KeyEnv`: the runtime reads that env var as a fallback key when no explicit key is
configured; it is not copied into `Provider.APIKey` by `providers.Load`, an explicit `apiKey` wins and a
`keyEnv`-derived key is never written to `ares.db`/env by menu selection), `needsKey` (defaults to `true` for a new
provider; overrides the built-in value only when present), `keyHint` (where to get the key), `defaultModel`,
`models` (`[{"id", "desc", "context", "hidden"}]`; entries with an empty `id` are skipped, `desc` is trimmed;
`hidden: true` sets `ModelInfo.Hidden` and hides the model from the TUI model pickers by default). UI-hidden
models (per user, without editing `models.json`) are stored as a JSON array of `"providerID/modelID"` strings
under the `ui_hidden_models` key of the `settings` table in `ares.db` (never in env), cached on `Runtime`;
`providers.ModelHiddenForPicker` hides a model when `hidden: true` or the UI key is present. The `/settings`
→ "Providers" → "Provider models visibility" dialog lists all models of a provider with hide/show
single-model and hide-all/show-all actions.
The optional model context window is accepted under any of the keys `context`, `contextWindow`,
`context_window`, `contextLength`, `context_length` (the first non-empty one wins; a JSON number or a
numeric string, an integer >= 0 and at most `1<<40`; `0` or a missing field means an unknown window; a
negative, non-numeric or too large value is a load error `providers: provider %q model %q: invalid context`).
The catalog window is used when the provider does not report a window in `GET <base>/models` (for example
DeepSeek: `deepseek-flash` — 1,048,576 tokens, output limit 393,216; the same values come from the
provider list) and yields to an explicit `ARES_CONTEXT_WINDOW`.

Additional provider fields (`providerFile`):
- `keyEnvs` — array of extra environment variable names for the key; every non-empty entry must match
  `^[A-Za-z_][A-Za-z0-9_]*$` (`keyEnv` itself is validated by the same pattern); empty entries are skipped;
  `KeyEnvList()` checks `keyEnv` first, then `keyEnvs`, without duplicates; `providers.Load` keeps them as
  metadata only (never copies keys into `Provider.APIKey`).
- `headers` — static HTTP headers: a name must be non-empty and contain no spaces, `:`, CR or LF; a value must
  not contain CR/LF (header injection); values support the same `$NAME`/`${NAME}` interpolation as `apiKey`.
  The LLM client substitutes `{apiKey}` in a value with the resolved role/session API key; when the key is
  empty such a header is dropped (the header is not sent empty). ARES always sends its own
  `User-Agent: ares/<version>` (setting it in `headers` does not override it). A header whose name contains
  `authorization`, `api-key`, `apikey`, `x-key`, `token` or `secret` and whose value is at least 12 chars is
  registered with `security.RegisterSecret` so `security.Redact` masks it.
- `disableReasoningEffort` — `true`: never send `reasoning_effort` for this provider (overrides the
  provider preset default when present).
- `maxTokensField` — `"max_tokens"` | `"max_completion_tokens"`; empty/absent = automatic:
  `max_completion_tokens` for `https://api.openai.com` (`api.openai.com`) with model ids starting with
  `o1`, `o3`, `o4`, `gpt-5` or `gpt-6`, otherwise `max_tokens`. An unknown value is a load error.
- `bearerAuth` — `true` for `api: "anthropic"`: send the key as `Authorization: Bearer <key>` instead of
  `x-api-key` (default false; the built-in default stays `x-api-key`).
- `promptCaching` — `true`/`false` for `api: "anthropic"` (Anthropic `cache_control`); omitted = automatic:
  enabled only when the base URL contains `api.anthropic.com`. With caching enabled the request marks the
  system prompt (sent as an array of text blocks), the last tool in `tools`, and the last suitable block
  (`text`/`image`/`tool_result`) of the last user message with `cache_control: {"type": "ephemeral"}` — never
  `thinking`/`redacted_thinking`/`tool_use`; at most 3 markers (Anthropic's limit is 4). With caching off the
  `system` field stays a plain string and no `cache_control` is sent.
- `reasoningContentEcho` — `true`/`false`: echo the `reasoning_content` field back in assistant messages
  (DeepSeek thinking mode requires it — without it the API answers `HTTP 400: The reasoning_content in the
  thinking mode must be passed back to the API`, notably after a length-truncated answer with tool calls).
  Omitted = automatic: enabled for DeepSeek endpoints (base URL host contains `api.deepseek.com`,
  non-anthropic providers only). With echo on every assistant message carries `reasoning_content` (the
  stored reasoning text or `""`); other providers never receive the field (full backward compatibility).
  The reasoning text is stored in the session history (redacted) and is never shown to the user as content.

For an override of a built-in preset these fields replace the built-in values when present (`headers`,
`keyEnvs`, `disableReasoningEffort`, `bearerAuth`, `promptCaching`, `reasoningContentEcho`, `maxTokensField`); explicit empty
`headers: {}` / `keyEnvs: []` clears them, omitted fields keep the built-in values.

Additional model fields:
- `maxTokens` — integer output limit (`limit.output`); `0`/absent = unknown; negative (or absurdly large) is a
  load error `providers: provider %q model %q: invalid maxTokens`. Used for the OpenAI-compatible
  `max_tokens`/`max_completion_tokens` default clamp and the Anthropic `max_tokens` clamp. With
  `ARES_MODEL_CONTEXT_DETECT` on, a provider-reported `limit.output`/`max_output_tokens` cached for the
  model takes priority over the catalog `maxTokens` (both clamps use it).
- `reasoning` — boolean; `false` is a shorthand for `noReasoningEffort: true` (do not send `reasoning_effort`
  for this model); `noReasoningEffort` — boolean with the same effect.
- `thinkingLevelMap` — object mapping a level (`minimal`|`low`|`medium`|`high`|`xhigh`|`max`) to the
  `reasoning_effort` value sent for it; `""` as a value means "do not send `reasoning_effort` for this level";
  a missing key sends the level unchanged; any other key is a load error (`invalid thinkingLevelMap key`),
  control characters in values are rejected. The built-in catalog maps unsupported levels of generated
  models to the nearest supported effort value. `reasoning_effort` controls (`disableReasoningEffort`,
  `noReasoningEffort`/`reasoning: false`, `thinkingLevelMap`) apply to the OpenAI-compatible API
  (`reasoning_effort`); in the Anthropic Messages API thinking is driven by `thinking.budget_tokens` from
  the `ReasoningEffort` level (`thinkingLevelMap` is not used there; `disableReasoningEffort`/
  `noReasoningEffort` turn thinking off).
- `cost` — `{"input", "output", "cacheRead"|"cache_read", "cacheWrite"|"cache_write"}` in USD per 1M tokens
  (non-negative; negative → `invalid cost`). Used for a local `Usage.CostUSD` estimate when the provider does
  not return its own price (`usage.cost`); a provider-returned price always wins. Missing cache read/write
  rates fall back to the input rate when estimating.

`ARES_MAX_TOKENS` and request limits:
- OpenAI-compatible roles (`api: "openai"`): by default ARES sends `max_tokens` (or `max_completion_tokens`
  per the auto rule above/preset/`maxTokensField`) set to `16384`, clamped by the model's `maxTokens` when
  known (several providers default to a small server-side limit such as 4096 and cut off long file writes).
  An explicit valid positive `ARES_MAX_TOKENS` (`Config.MaxTokensExplicit`) replaces 16384 (still clamped by
  the model's `maxTokens`); an empty/invalid/zero value is ignored and the 16384 default applies.
- Anthropic roles: `max_tokens` defaults to 8192 or the explicit `ARES_MAX_TOKENS`, clamped by the model's
  `maxTokens`. When extended thinking (`reasoning_effort`) is active, `max_tokens` is raised so the answer
  keeps a reserve (target `thinking budget + 8192`; the thinking budget is limited to `max_tokens - 4096`,
  or `max_tokens - 1024` for tiny limits); if the limit leaves less than 1024 tokens for thinking, thinking
  is disabled for the request (no `thinking` field). The `max_tokens: 8` self_config probe stays 8.

Examples (`models.json`):

```json
{
  "providers": {
    "azure-openai": {
      "name": "Azure OpenAI (deployment d1)",
      "api": "openai",
      "baseUrl": "https://my.openai.azure.com/openai/deployments/d1?api-version=2024-10-21",
      "keyEnv": "AZURE_OPENAI_API_KEY",
      "headers": {"api-key": "{apiKey}"},
      "needsKey": true,
      "defaultModel": "gpt-4o-mini",
      "models": [
        {"id": "gpt-4o-mini", "context": 128000, "maxTokens": 16384, "cost": {"input": 0.15, "output": 0.6}}
      ]
    },
    "cerebras-manual": {
      "name": "Cerebras (manual)",
      "api": "openai",
      "baseUrl": "https://api.cerebras.ai/v1",
      "keyEnv": "CEREBRAS_API_KEY",
      "defaultModel": "gpt-oss-120b",
      "models": [
        {"id": "gpt-4o-mini", "reasoning": false},
        {"id": "gpt-oss-120b", "reasoning": true, "thinkingLevelMap": {"minimal": "low", "xhigh": "high"}, "maxTokens": 40960}
      ]
    },
    "minimax-anthropic": {
      "name": "MiniMax Anthropic API",
      "api": "anthropic",
      "baseUrl": "https://api.minimax.io/anthropic/v1",
      "keyEnv": "MINIMAX_API_KEY",
      "bearerAuth": true,
      "promptCaching": false,
      "defaultModel": "MiniMax-M4",
      "models": [{"id": "MiniMax-M4", "context": 1000000, "maxTokens": 262144, "cost": {"input": 0.3, "output": 1.2}}]
    }
  }
}
```

The Azure example uses a query string in `baseUrl` (`Endpoint` appends `/chat/completions` before the query,
preserving `?api-version=...`), an `api-key` header filled from the resolved role key via `{apiKey}`, and a
model context/output limit. A provider from the models.dev catalog can be added the same way: use `api`
(usually `openai`), the provider's `api` field as `baseUrl`, its `env[0]` as `keyEnv`/`keyEnvs`, and model
ids from its `models` map (fields `limit.context`, `limit.output`, `cost.input/output/cache_read/cache_write`
map to `context`, `maxTokens`, `cost`); `api: "openai"` with `baseUrl` + `models` is enough for most
OpenAI-compatible entries (`@ai-sdk/openai-compatible`). The third example shows an Anthropic-compatible
provider with `bearerAuth` and explicit `promptCaching`.

Merge and validation rules:
- provider id — `^[a-z0-9][a-z0-9_-]{0,63}$` (lowercase Latin letters, digits, `_`, `-`; up to 64 chars);
- the same id as a built-in preset overrides only the provided non-empty fields (`name`, `api`, `baseUrl`,
  `apiKey`, `keyEnv`, `keyHint`, `defaultModel`); `needsKey` only when present; a non-empty `models` replaces the
  built-in list, empty/missing keeps it; the remaining built-in fields are preserved;
- a new id requires a non-empty `baseUrl`; new providers are appended after the built-ins and before
  `custom`, sorted by id; `custom` always stays last; `name` defaults to the id, `api` to `openai`,
  `needsKey` to `true`;
- invalid JSON, a bad id, an `api` other than `openai`/`anthropic`, a new provider without `baseUrl` or an
  invalid model context window (`context`) —
  a load error: the TUI shows a localized error (`tui.providers.loadError`: "cannot load provider config
  models.json: … (using built-in presets)", the error is masked), and the menus (`/settings` → Providers → Connect and
the fullscreen menus, `/model` and `/model <arg>` in both modes) work on built-in presets; unknown JSON fields are ignored;
  a missing file, `{}`, an empty `providers` or a top-level `null` means built-in presets without an error.

`apiKey` interpolation happens when the file is loaded: `$NAME` and `${NAME}` (`NAME` —
`[A-Za-z_][A-Za-z0-9_]*`) are replaced with the process environment variable value, `$$` becomes a literal
`$`, a missing variable gives an empty string; malformed `${…}`/`$1` and a lone `$` stay as-is.
`keyEnv` is metadata: `providers.Load` does not fill `Provider.APIKey` from it (`Provider.APIKey` holds only
an explicit `models.json` `apiKey`, interpolated at load). At runtime `config.LoadConfig` reads
`AI_API_KEY`/`ARES_API_KEY`, then `app.providerKeyResolver` (`app.New`, `PersistSettings`,
`RefreshProviderKeys`) resolves keys in the order: explicit env key > active stored named key of the
endpoint bucket (the provider preset matched by
`providers.MatchIn(providers.Load(settingsDir), provider, baseURL)`, or `custom` for custom/unmatched
endpoints) > `keyEnv` environment variable (matched presets only). An explicit key or `models.json`
`apiKey` always wins; rotating the env variable takes
effect on the next start/reload. The web settings `has_key` flag is true when the provider has an explicit
`models.json` `apiKey`, OR its `keyEnv` env var is non-empty at runtime, OR it has stored named keys in
`provider_keys`.

How `apiKey` reaches the settings (keys are stored in `provider_keys`; `AI_API_KEY` DB rows are not written
anymore, legacy rows are migrated/removed):
- `/model`: picking a model/provider in the picker or `/model [preset/]model` where the selected (or current
  from the list) provider has a non-empty `models.json` `apiKey` stores it as the active `default` key of
  that preset (and deletes legacy `AI_API_KEY`/`ARES_API_KEY` rows) and refreshes the runtime; "custom…"
  (`persistModelOnly`) writes only `ARES_MODEL` and leaves the key unchanged;
- the `/settings` → Providers → Connect flow (the old `/login` wizard): the candidate key (typed key, or a
  non-empty `models.json` provider `apiKey` when the input is empty, or the current stored/env key) is probed
  before saving; only after a successful probe the key is stored as the active `default` key of the bucket
  of the final provider/base URL (`SaveProviderKey` via `applyProviderKeyThenPersist`) together with
  `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`; when a global default model is already configured
  (non-empty `ARES_MODEL` in the settings/process env) the Connect wizard skips the model step and saves
  ONLY the key — `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` and the session stay unchanged (the probe uses
  the provider `defaultModel`, else the first in-scope model, else the current global model); an explicit
  model choice goes through `/settings` → "Default model", `/model` or Models → "Make default". On failure
  nothing is written and the old key stays; an
  empty input with no provider `apiKey` keeps the current keys and probes them; a failed probe reopens the
  key input; the runtime is refreshed after the change;
- the `/model` picker shows `models.json` provider models with the "current"/"default" markers; picker rows
  exist only for providers with a non-empty `baseUrl` and not `custom` (a provider without `models` or an
  overridden `custom` with `models` creates no picker rows; use `/model <model>` or "custom…" for a model of
  the current provider, `/settings` → Providers → Connect or `/model provider/model` for a new provider), and choosing a preset from
  the picker for `custom`/an empty `baseUrl` is rejected with an error and changes nothing; the
  `/model <arg>` rules (match with a model of the current provider, `preset/model`, else a model for the
  current provider) work on the loaded list, the preset id is looked up case-insensitively.
