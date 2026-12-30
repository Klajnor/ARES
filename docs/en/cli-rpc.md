# CLI, run flags and RPC mode

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [Web UI](web.md) · [Configuration](config.md) · [Sessions](sessions.md) · [Self-update](evolution.md)

- **Diagnostics, rebuild and Go SDK**: `ares doctor [--json]` (Go SDK with `found`/`suitable`/`required`,
  git, masked config (JSON includes the settings DB path `settings_db`), roles, ARES sources, workspace,
  data dirs, settings dir, settings DB path, integrations, version; exit 1
  on critical problems: no suitable Go SDK/git/valid roles; missing sources are not critical — only a hint to
  run `ares setup-src`). `ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]`
  downloads the Go SDK from go.dev/dl with SHA256 verification, safe zip/tar.gz extraction via a temp dir
  (old install kept on failure), user PATH update on Windows without duplicates and instructions on
  Unix/`--no-path`. Go is detected exactly as in `evolve.Check`/`go_sdk`/`evolution_setup`: the first
  SUITABLE Go (PATH first, then standard locations incl. `~/.ares/go`), so after `ares setup-go` doctor no
  longer stays red because of an older Go in PATH. The ARES sources for self-evolution live in
  `~/.ares/src` (`ARES_SRC_DIR`; repository URL — `ARES_SRC_URL` → `ARES_GITHUB_REPO` → origin remote):
  `ares setup-src [--dir <dir>]` clones them there via `git clone` (idempotent: an existing ARES
  repository is left alone, a non-empty foreign dir is an error; the clone runs with `GIT_TERMINAL_PROMPT=0`
  into a temp sibling dir and is renamed to the target only after the `module ares` check). The Go SDK is
  installed into `~/.ares/go` by default (install dir — `ARES_GO_SDK_DIR` → `ARES_HOME` → `~/.ares`,
  binary `<dir>/go/bin/go(.exe)`; the previous `%USERPROFILE%\sdk` and `~/.ares/sdk` are only detected as
  legacy installations), and the required Go version comes from `go.mod`
  (the `go X.Y` directive, e.g. `1.27`; when ARES runs from a binary outside the repository — from the
  `go.mod` of the sources dir `~/.ares/src`): a suitable Go is never reinstalled, a found unsuitable one is
  replaced by installing the required branch (reinstalling over an existing one requires `--force`). Tool
  `evolution_setup({action:"status"|"install", component?})` checks rebuild readiness (`{ready, missing,
  sources{...}, sdk{...}}`) and downloads what is missing (`component`: `sources` | `sdk` | `all`, default
  `all`): `status` for all agents, `install` for every agent except the read-only roles `plan` and
  `reviewer` (they get `status` only — enforced in code, `go_sdk.error.readOnly`/
  `evolution_setup.error.readOnly`) and only after explicit user consent. Tool
  `go_sdk({action:"status"|"install", version?})` manages
  the Go SDK alone (`status` for all agents, `install` for the same agents, also after consent). Read-only
  roles `plan` and `reviewer` are also denied `task_set_projects`/`task_set_status`, `self_config` `apply`
  (`get`/`validate` allowed) and `self_branch` create/switch (`current`/`list` allowed); `shell_exec`/`self_checks` stay prompt-governed. The runtime
  prompt block of all roles carries a rebuild readiness line (sources, Go SDK, required version) and, when
  not ready, a rule to check readiness on the first evolution request and ask the user for permission to
  download what is missing.

- **Model evaluation**: `ares eval [--agent <name>] [--models <m1,m2,...>] [--repeats N] [--timeout-sec S]
  [--max-cost-usd X] [--out <file>] [--json]` — built-in offline-verified code/review scenarios (real
  `go test` verifier written after the model's turn), pass rate/time/steps/LLM/tool calls/cost USD from
  recorded usage, budget stop, JSON report (`--out`, `--json`), fully isolated temp storage/workspaces
  (see "Model evaluation (`ares eval`)" below).

- **JSON event stream and RPC**: `ares run --mode text|json` (`text` is the default; `json` writes turn
  events to stdout as strict JSONL: a `session` line, events and, on failure, one terminal
  `{"type":"error","role":...,"message":...}` record — including for early errors before/without any event;
  diagnostics and the wizard go to stderr). The terminal `done` event carries `stop_reason`:
  `"final"` (normal answer), `"max_steps"` (step limit) or `"budget"` (cost budget reached; text mode prints
  `event.doneBudget` / TUI `tui.doneBudget`); `subagent_end` carries the same `stop_reason` values for a
  subagent (`event.subagentEndBudget` / `tui.subagentEndBudget`). `ares rpc [--workspace <dir>] [--project <name>]...
  [--session <id>] [--model <m>] [--provider openai|anthropic]` is an RPC mode with JSONL commands
  `prompt`, `abort`, `get_state`, `new_session`, `set_model`, `set_thinking_level`, `compact`, `get_messages`,
  `clone`, `fork`, `shutdown` (see the "RPC mode (`ares rpc`)" section below; events are JSONL too; `abort`
  responds after the current turn has actually stopped; `new_session` redacts secrets and length-limits the
  title like the web UI; `get_state` returns `{session_id, title, model, provider, reasoning_effort,
  workspace, is_streaming}`). The event
  stream also includes `assistant_delta` for the root turn agent (`Depth == 0`, before the final
  `assistant_text`); delegated subagents do not emit `assistant_delta` — their complete replies arrive as
  `assistant_text` with the subagent `role` (with `subagent_start`/`subagent_end` and tool events carrying
  that role); everything else is unchanged.
  When a role has `agents.json` `fallback`, a successful switch emits `{"type":"fallback","role":...,"message":"preset/model"}` (no secrets); the fallback attempt's `usage`/`assistant_text` carry the fallback provider/model.
  After a successful `edit`/`self_write`/`workspace_write` the stream also includes an informational
  `{"type":"file_diff","role":...,"name":"<path>","result":"<diff>","ok":true}` event (redacted; `name` is the
  relative file path, `result` is a compact unified-like diff with `-`/`+`/context/`@@ ... @@` lines capped at
  120 lines / 12 000 runes). It is **not** stored as a session message and carries no model-visible content; in
  `--mode text` (`ares run` text output) `file_diff` is not printed (text output stays unchanged); RPC emits it
  as a normal agent event line too.
  `ares run` also has `--continue`, `--name <title>`, `--fork <id>` and `--no-session` (see the "Run flags:
  `--continue`, `--name`, `--fork`, `--no-session`" section below).

### Requirements
- Go 1.27 for building/development (on this machine: `C:\Program Files\Go\bin`, may be missing from PATH).
  The first build downloads the Go modules from `go.mod` (including `modernc.org/sqlite` and its indirect
  dependencies) into the module cache; the user machine needs no third-party dependencies — the resulting
  binary is portable, cgo-free and self-contained (the SQLite driver is pure Go).
  On a fresh machine without Go: `ares setup-go` (or the `go_sdk`/`evolution_setup` tool, action `install`)
  downloads and configures the Go SDK into `~/.ares/go` — the version from `go.mod` (SHA256 verified, added
  to the user PATH; a terminal restart may be needed). ARES itself also needs the sources in `~/.ares/src`
  for self-evolution (`ares setup-src` or the `evolution_setup` tool); `ares doctor` and role prompts report
  rebuild readiness, and downloads happen only after user consent.
- Windows PowerShell (primary platform) or any OS; the resulting `ares.exe` is a portable single binary; git
  for self-update.
- Network is needed only for real LLM calls, `web_fetch`, downloading the Go modules on the first build,
  downloading the Go SDK (`ares setup-go` / `go_sdk`) and downloading the ARES sources (`ares setup-src` /
  `evolution_setup`); tests run offline.

### Build and run
```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./...                                  # build all packages
go vet ./... ; go test ./...                    # checks
go run ./cmd/ares setup                         # LLM connection wizard (settings DB ~/.ares/ares.db)
go run ./cmd/ares                               # TUI chat (or: ares tui)
go run ./cmd/ares run "Check project status"    # headless run
go run ./cmd/ares run "What is on this screen?" --image shot.png   # attach images (--image repeatable, max 4)
go run ./cmd/ares web                           # web UI: http://127.0.0.1:5887
go run ./cmd/ares doctor                        # diagnostics (Go SDK, git, config, roles)
go run ./cmd/ares setup-go                      # download/configure the Go SDK (~/.ares/go, version from go.mod)
go run ./cmd/ares setup-src                     # clone the ARES sources into ~/.ares/src
go run ./cmd/ares roles                         # agents/roles: source, mode, models, tools, delegation
go run ./cmd/ares sessions list                 # search sessions by workspace/project/task
go run ./cmd/ares favorites add C:\work\repo    # add a directory to favorites
go run ./cmd/ares version                       # version/commit/Repository/Upstream
go run ./cmd/ares --help

powershell -File scripts/build.ps1              # → bin\ares.exe with version/provenance (version from git describe --tags)
powershell -File scripts/release.ps1            # next release tag v0.0.0.N: create and push
```
`run` flags: `--session <id>`, `--continue`, `--fork <id>`, `--name <title>`, `--no-session`,
`--workspace <dir>`, `--model <m>`, `--provider openai|anthropic`, `--task-file <path>`, `--project <name>`
(repeatable), `--image <path>` (repeatable), `--mode text|json` (`text` is the default, `json` — events as a
JSONL stream), `--tools <list>`,
`--session-dir <dir>`, `--models <list>`; flags with a value accept both `--flag value` and `--flag=value`.
`ares run -` (exactly one positional `-`, no `--task-file`) reads the task text from stdin — for pipes such as
`git diff | ares run -`; the input is trimmed, capped at 16 MiB (`cli.error.stdinTooLarge`, read errors →
`cli.error.stdinRead`) and empty/whitespace input is `cli.error.taskRequired`.
`ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>]
[--provider openai|anthropic] [--tools <list>] [--session-dir <dir>] [--models <list>]` is the JSONL RPC mode
(`prompt`/`abort`/`get_state`/`new_session`/`set_model`/`set_thinking_level`/`compact`/`get_messages`/
`clone`/`fork`/`shutdown`; see the "RPC mode (`ares rpc`)" section below). `ares run --model`/`--provider`/
`--tools` and `ares rpc --model`/`--provider` apply to the session's own primary-capable run role (not only
`rt.Primary`), so continuing a legacy `orchestrator`/`build`/`plan` session applies the overrides to that
role and the text banner reflects the run role's provider/model.
Projects: `ares projects add <name> [--path <dir>]... [--workspace <name>]... [--description <text>] | list
[--json] | show <name> | rename <old> <new> | remove <name>` (project and workspace names are human-readable
and matched case-insensitively; `--workspace` attaches a named workspace whose paths become project paths;
workspaces only is allowed; `show`/`list` display workspaces).
Sessions and favorites: `ares sessions list [--workspace <dir>] [--project <name>] [--task <query>] [--json]`,
`ares sessions show <id> [--json]`, `ares sessions attach <id> [--workspace <dir>]... [--favorite <dir>]...
[--project <name>]... [--workspace-name <name>]... [--task-source <s> --task-ref <r> [--task-title <t>]
[--task-desc <d>]]`,
`ares sessions detach <id> [--workspace <dir>]... [--project] [--task]`,
`ares sessions import <path>` (ARES JSONL, Pi JSONL/directory, OpenCode SQLite read-only),
`ares favorites add|remove|list [--json]`.
Knowledge vault sync: `ares knowledge status|--json | pull | push | sync` — git sync of the knowledge vault
(`ARES_KNOWLEDGE_DIR`) with a remote repository (`ARES_KNOWLEDGE_SYNC_REMOTE` or git remote `origin`;
`ARES_KNOWLEDGE_SYNC_BRANCH`, `ARES_KNOWLEDGE_SYNC_TOKEN`); `status` is offline, `pull` fetches and rebases
(local changes are autostashed), `push` commits local changes and pushes, `sync` = commit + pull --rebase +
push; exit code 0 on success (including up to date), 1 on error; the token/URL credentials are never printed
(see [config.md](config.md) "Knowledge vault sync (git)").
Plugins: `ares plugins [list] [--json]` — installed plugins from `<settings dir>/plugins`: id, name, version,
description, `plugin_<id>_<tool>` tool names, prompt flag and warnings; exit code 0 even with warnings, 1 only
for an unknown argument (see [plugins.md](plugins.md)).
TUI: `ares` / `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]
[--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]`; web: `ares web [--port <n>] [--host <h>]
[--workspace <dir>] [--project <name>]... [--tools <list>] [--session-dir <dir>] [--models <list>]` (default
`127.0.0.1:5887`; loopback interface, Host/Origin guard, Bearer token for `/api/*` on non-loopback binds —
see [web.md](web.md)). See "Extra flags: `--tools`, `--session-dir`, `--models`,
`--resume`" below. Agent questions (`ask_user`) are interactive only in the fullscreen TUI; `ares run`
(text/json), `ares rpc`, `ares web` and line-mode TUI (`--line`) have no interactive question UI — the tool
returns an error result (`ask_user: no interactive user is available in this run; ask the question in your
final reply instead`) and the agent continues/asks the question in its final reply.
The tool permission policy (`permissions_policy`, see [config.md](config.md) "Tool permissions") applies to
headless runs too: `deny` always blocks the tool; `ask` has no interactive confirmation callback in `ares run`
(text/json), `ares rpc`, `ares web` and line-mode TUI, so the call is safely declined immediately with a paired
`Error: Blocked: <localized reason>` tool result and the agent continues — headless runs never wait for
terminal input. Configure explicit `allow`/`deny` rules for unattended scripts.
Update: `ares update [--check] [--yes]` (also `-h`/`--help` for help) — self-update of the binary from
published GitHub releases: performs an explicit fresh check (ignores cache freshness; cache
`<settings dir>/update-check.json`), `--check` only prints whether a newer release is available (downloads
nothing, exit 0), without `--yes` a terminal `[y/N]` prompt is shown (non-terminal stdin → error "run in a
terminal or pass --yes", exit 1); decline marks the tag skipped and exits 0; install verifies sha256 and
replaces the binary (exit 0, restart required) or prints "update failed: …" (exit 1). Dev/unparseable
version → message and exit 0; unknown repository → error and exit 1; up to date → message and exit 0. Full
behavior, limits and exit codes: [evolution.md](evolution.md), "Self-update from GitHub releases".

### RPC mode (`ares rpc`)
`ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>] [--provider openai|anthropic]
[--tools <list>] [--session-dir <dir>] [--models <list>]` keeps a long-lived JSONL protocol on stdin/stdout (startup `--model`/`--provider` apply to the session's own primary-capable run role; `set_model` still persists globals and records the resolved primary-role values): a request is one JSON object per line
(`{id?, type, message?, title?, model?, provider?, base_url?, level?, instructions?, session_id?, entry_id?}`),
a reply is `{id?, type:"response", command, success, data?, error?}`; agent events are separate JSON lines.
A new `AgentSystem` is created for every `prompt`, so `set_model`/`set_thinking_level` apply from the next
turn. Commands:
- `prompt {message}` — run a turn (the current session or a new one); a current/`--session` session must be
  primary-capable (role exists with mode `primary` or `all`) and runs under its own saved role; while a
  streaming turn is running it replies `busy`.
- `abort {}` — cancel the current turn and reply after it has actually stopped.
- `get_state {}` — `{session_id, title, model, provider, reasoning_effort, workspace, is_streaming}`
  (the `reasoning_effort` field was added; not busy-checked).
- `get_messages {session_id?}` — messages of the current (without `session_id`) or the given session:
  `{session_id, messages}` (the visible active branch as the model sees it; `[]` when there are no messages);
  no active session and no `session_id`, or an unknown session, is an error; allowed while streaming.
- `new_session {title?}` — a new session of the primary agent (`rt.Primary`) with the initial workspace (the title is redacted and
  limited to 200 runes, empty → "Новая сессия"/"New session" per `ARES_LANG`).
- `set_model {provider?, model, base_url?}` — `model` is required (trimmed); `provider`, when given, must be
  `openai`|`anthropic` (trimmed, case-insensitive; an empty string is an error); `base_url`, when given:
  an empty string deletes `ARES_BASE_URL`, otherwise it must be a valid http(s) URL with a non-empty host
  (trimmed, trailing `/` stripped). Persists via `PersistSettings` (`ARES_MODEL`; `ARES_PROVIDER`/
  `ARES_BASE_URL` when given), omitted fields stay unchanged. The reply and the `model_change` entry (with an
  active session — in its active branch) use the resolved primary-role configuration
  (`Roles.PrimaryRole()`): `provider` and `base_url` come from it (so `provider=anthropic` without
  `ARES_BASE_URL` gives `https://api.anthropic.com`, and a role-level base URL from env/`agents.json`/`roles.json` is
  respected), `model` is the requested trimmed model. Reply: `{provider, model, base_url, session_entry}`
  (`base_url` masked), `session_entry=true` when the session entry was written, otherwise `false` (no active
  session). If the session entry write fails after the settings were saved, the reply is
  `success:false` with the error text (secrets masked); the global settings stay saved and are not rolled
  back.
- `set_thinking_level {level}` — `minimal|low|medium|high|xhigh|max` (trimmed, case-insensitive) write `ARES_REASONING_EFFORT`;
  `off`/`none`/`unset`/`""` (and an omitted `level`) delete the key; anything else is an error. Persists via
  `PersistSettings`; with an active session it writes a `thinking_level_change` entry to the active branch
  (an empty level when unset). Reply: `{level, session_entry}` (`level` normalized, `""` when unset; `false`
  without an active session; on a session entry write failure — `success:false`, like `set_model`).
- `compact {instructions?}` — synchronous compaction of the current session history (an active session is
  required; `instructions` is optional, trimmed). Reply: `{summary, tokens_before, tokens_after,
  removed_messages, kept_messages, first_kept_id}`.
- `clone {}` — a copy of the current session (`CloneSession`: the whole active branch, title `<source>
  (clone)`, no task/parent) becomes the new current session; reply `{session_id, title}`. An empty session
  (no entries on the active branch) is a localized `rpc.error.emptySession` error (no raw storage error).
- `fork {entry_id}` — the current session's branch up to `entry_id` (`ForkSession`: `entry_id` is required;
  title `<source> (fork)`) becomes the new current session; reply `{session_id, title}`. An empty session is
  `rpc.error.emptySession`, an `entry_id` not on the active branch is `rpc.error.entryNotFound` (localized
  errors, no raw storage error).
- `shutdown {}` — stop the current turn and terminate the process.

While a streaming `prompt` turn is running, `set_model`, `set_thinking_level`, `compact`, `clone`, `fork` and
`prompt` reply `busy` (argument and active-session validation runs before the busy check, so a malformed
request may still get a validation error); `get_state`, `get_messages`, `abort` and `shutdown` are allowed.
Command errors are redacted (`security.Redact`), URLs in replies are masked (`security.MaskURL`).
One input line is capped at 16 MiB (`maxRPCLineBytes`); a longer line is not buffered in full — the rest of
the line is drained, `{"type":"response","success":false,"error":"<localized cli.error.rpcLineTooLarge>"}` is
written to stdout and reading continues with the next line (a too-long final line without a trailing newline
ends the loop with the same error response).

### Run flags: `--continue`, `--name`, `--fork`, `--no-session`
Additional `ares run` flags (flags with a value accept both `--flag value` and `--flag=value`). Flag conflicts
are checked before `--name` value validation (e.g. `--name "" --session x` reports the conflict, not a value
error). `--session <id>` and the RPC `--session` accept any primary-capable session (`IsPrimaryRole`:
the role exists with mode `primary` or `all`, including hidden primary agents and legacy `orchestrator`),
which then runs under its own saved role with that agent's config, model and prompt; `ares run`
`--model`/`--provider`/`--tools` and `ares rpc` startup `--model`/`--provider` are applied to that run role
(so a continued legacy `orchestrator`/`build`/`plan` session gets the overrides on its own role, and the
banner shows the run role's provider/model):
- `--continue` — continue the most recently updated primary-capable session (a saved role that exists and
  has mode `primary` or `all`, e.g. `orchestrator_smart` or legacy `orchestrator`; the first matching one
  in `ListSessions`; it runs under its own saved role); conflicts with `--session`; an error when there is
  no primary-capable session. No new task is created; the session's task is continued.
- `--name <title>` — the title of a new session or clone (and of the new task): trimmed, an empty value is an
  error, secrets redacted (`security.Redact`), cut to 200 runes; conflicts with `--session` and `--continue`,
  works with `--fork` (sets the clone's title).
- `--fork <session-id>` — clone a primary-capable session (`CloneSession`, the whole active branch; the
  clone keeps the source's role) and run the turn in the clone with a new task (`--project` is attached to
  the clone's task; `--task-file` works; the source session stays unchanged); the task text and `--task-file`
  are validated before cloning, so a failed invocation (a missing/unreadable `--task-file`; an empty
  `--task-file` with no positional clarification → error) creates no clone; an empty primary-capable
  session (no entries) is `cli.error.emptySession`; conflicts with `--session` and `--continue`; an unknown
  session or a subagent-only role is an error.
- `--no-session` — ephemeral run: no session, task, messages or usage are written to storage (an in-memory
  session with an empty id and the primary role, empty history, no auto-compaction, message/usage writes
  disabled, outcome `SessionID` empty; delegated subagents, if invoked, still create their child sessions in
  storage with an empty `parent_session_id`). In text mode the banner shows `-` instead of the session id and
  title, and no usage summary is printed; in `--mode json` the `session` line has an empty `id`/`title`/
  `timestamp` and the primary role. Conflicts with `--session`, `--continue`, `--fork`, `--name`. An
  empty/whitespace task text (including an empty `--task-file` or empty stdin for `ares run -`) is
  `cli.error.taskRequired`.
  `--no-session` creates no task, so `task_current`/task projects do not appear in the prompt.
- **Ctrl+C / SIGTERM**: `ares run` runs the turn under `signal.NotifyContext(context.Background(),
  os.Interrupt, syscall.SIGTERM)`; an interrupt or termination cancels the turn context instead of killing
  the process mid-write. The already generated text of a cancelled turn is saved to session history as a
  plain `assistant` message (redacted, no `tool_calls` and no thinking `RawContent`; skipped with
  `--no-session`), the loop unwinds through `defer`, and `ares run` exits with code `1` and the cancel error
  (in `--mode json` a JSON error event/line is emitted as usual). Exit codes: `0` — final answer
  (`StopFinal`), `1` — error/cancel, `2` — other stop reason: step limit (`stop_reason: "max_steps"`) or
  cost budget reached (`stop_reason: "budget"`, see [config.md](config.md), "Per-turn cost budget").
- **Usage summary in text mode**: after a session run (not `--no-session`) `ares run` prints the
  `cli.summary` line and, when non-zero, appends ` · cache: read=R write=W`, ` · tools: N · X s` and
  ` · cost: $0.0000` (same aggregates as `usage_stats`, subagent sessions included). The `usage_stats` tool
  JSON aggregates add `cache_creation_tokens`, `cache_read_tokens`, `cost_usd` and top-level `tool_calls`,
  `tool_duration_ms`, `tools` (`{name, calls, duration_ms}` sorted by duration desc, calls desc, name);
  tool records (`kind:"tool"`) are excluded from LLM `calls`/token/model/provider aggregates.

### Images: `--image <path>`
`ares run "<task>" --image <path>` attaches images to the user message (repeatable; `--image=<path>` works
too). Supported types: png, jpeg, gif, webp — detected by content (not by extension), at most 5 MiB per image
(decoded) and at most 4 images per message. The file is read via `llm.ImageFromFile`; a missing/unreadable
file, unsupported content or an image over 5 MiB fails the run before any LLM call with the localized
`cli.error.imageLoad` (the path and the redacted error), and more than 4 `--image` flags fail with
`cli.error.imageTooMany`. The task text caption is still required (an empty/whitespace task text is
`cli.error.taskRequired`; there is no image-only mode). Images work with `--no-session` (ephemeral run: they
are sent to the model but not written to storage) and are persisted with the user message in the session
JSONL (`images` field) for session runs; the model request puts them on the first user message of the turn
(OpenAI-compatible `image_url` data URLs or Anthropic base64 image blocks). RPC `prompt` does not accept
images yet (text only).

### Sessions and projects CLI: links, archive, JSON
- `ares sessions attach <id>` flags: `--workspace <dir>`..., `--favorite <dir>`..., `--project <name>`...
  (repeatable, additive: existing project links are kept, new names are appended, duplicates are ignored;
  all names are validated atomically before any change — unknown → `projects.notFound`, archived unless
  already linked → `storage.project.archived`), `--workspace-name <name>`... (repeatable, additive: linked
  named workspaces are kept and new names appended; unknown → `storage.workspace.notFound`, archived unless
  already linked → `storage.workspace.archived`), `--task-source`/`--task-ref` (+ optional `--task-title`
  and `--task-desc`). `--favorite <dir>` resolves a directory already in favorites and attaches it as a
  raw session workspace (detached later with `detach --workspace <dir>`). `ares sessions detach <id>`
  accepts only `--workspace <dir>`..., `--project` and `--task` (without names they detach all project
  links / the tracker task link).
- `ares sessions import <path>`: imports one session from an ARES JSONL export (same rules as TUI
  `/sessions import`) or external sessions from Pi (a `.jsonl` file or a directory of Pi sessions) and
  OpenCode (`opencode.db`, SQLite schemas v2/v1, opened read-only — `mode=ro` + `query_only`; root sessions
  only). The format is detected by content (SQLite magic → OpenCode; Pi header `type:"session"` with
  `version`/`cwd` → Pi; otherwise ARES JSONL). Each imported session is printed as
  `Imported session <id> — <title> [<role>] · messages: <n>`; the role is the configured primary role
  (`roles.Load`), or the OpenCode `agent` hint when it is an existing primary-capable ARES role. Errors
  (missing/unsupported file, broken Pi line, unknown DB schema, no path) print to stderr and exit 1 without
  creating a session. Details and limitations: [sessions.md](sessions.md), "External sessions".
- `ares sessions list --json` and `show <id> --json` session objects carry `projects` (all linked project
  names) and `workspace_names` (linked named workspaces) alongside the legacy `project` mirror (first
  name), `workspaces` (explicit directories) and `effective_projects`/`effective_workspaces`; the text
  output shows the joined project names in the list and a `project:` (joined) plus `workspace names:` line
  in `show`.
- `ares projects add <name> [--path <dir>]... [--workspace <name>]... [--description <text>]` defines a
  project by explicit folders and/or attached named workspaces (at least one source; workspaces only is
  allowed; their paths come from `$ARES_DATA_DIR/workspaces.json` and become project paths); `list`/`show`
  display the attached workspaces (`workspaces: a, b` in the list, a `workspaces:` section in `show` and
  `"workspaces"` in `list --json`).
- `ares projects list` / `show` mark archived projects `(archived)` (`projects.archivedTag`); `ares projects
  remove <name>` refuses a project used by any session or task with `storage.project.inUse` — archive it
  instead (TUI `/settings` → "Projects"); `ares projects rename <old> <new>` renames a project and updates
  session/task references; project names are human-readable (letters of any alphabet, digits, spaces,
  `_ . - ( ) + , & '`, first char letter/digit, 1..100 runes, no `..`) and matched case-insensitively
  (`show`/`rename`/`remove` accept any case; duplicate names are rejected case-insensitively). Archived
  projects cannot be newly linked with `run --project`
  or `sessions attach --project` (`storage.project.archived`, an existing link is kept). The project
  registry lives in `$ARES_DATA_DIR/projects.json`, named workspaces in `$ARES_DATA_DIR/workspaces.json`
  (managed in TUI `/settings` → "Workspaces"; workspace names follow the same rule, max 100 runes,
  case-insensitive lookup/rename).

### Setup and API keys
`ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K]
[--reasoning-effort minimal|low|medium|high|xhigh|max] [--lang en|ru] [--yes]` writes the settings to
`<settings dir>/ares.db` and prints the DB path (it does not create/update `.env`). A non-empty `--api-key`
(or the key typed in the interactive wizard) is stored encrypted (machine-bound) in the named key table
`provider_keys` as the active entry named `default` for the provider preset matched via
`providers.MatchIn` from the effective provider/base URL (otherwise provider `custom`); the legacy
`AI_API_KEY`/`ARES_API_KEY` rows are deleted. An empty key input (Enter) keeps the current key, which is
read from the active stored key; `--api-key ""` or `-` in the wizard clears it: all stored named keys of
that provider (and legacy rows) are deleted. The summary line reports the key as set/not set from the
active stored key. A settings DB with stored named keys but no `settings` rows is not treated as
unconfigured by the startup wizard. Key precedence at runtime (`AI_API_KEY`/`ARES_API_KEY` env > active
stored named key > provider `KeyEnv` env), encryption details and the TUI/web key managers are described in
[config.md](config.md) "API keys (named, encrypted)". `ares doctor --json` reports `config.has_api_key`
(true for an explicit env key OR stored active keys of the endpoint bucket — matched preset or `custom`,
presence check without decryption, the DB is not created — OR a matched preset's `KeyEnv` env; a corrupt
stored key still reports true until runtime resolution fails).

LLM request errors show the actual target URL: non-2xx HTTP responses, network errors, timeouts/cancellation
and body-read errors append `(url: <safe URL>)` to the message (the final URL after HTTP redirects from
`resp.Request.URL`, otherwise the request URL). The URL is always sanitized with
`security.MaskURLSecrets`: userinfo (`user:pass@` → `***@`), secret query and fragment parameters (`key`,
`api_key`, `apikey`, `api-key`, `token`, `access_token`, `auth_token`, `authorization`, `password`,
`secret`, `sig`, `signature` — in every `?`/`#` segment of the text, nested URLs inside parameter values,
a nested `?` inside a fragment such as `#/callback?access_token=...`, and an `&`-continued URL wrapped across
lines such as `?model=x\n&api_key=...` included) and all `security.Redact` secrets (registered keys, env secrets) are masked; non-secret query
parameters such as `api-version` stay visible. Example: `LLM: HTTP 401 Unauthorized: Authentication Fails...
(request_id: ...) (url: https://api.deepseek.com/chat/completions) (check this provider's API key in the Providers menu, provider env or AI_API_KEY — key may be invalid, expired or revoked; for keyless local endpoints leave the key empty)` (the 401/403 hint is localized by `ARES_LANG`; RU uses «проверьте API-ключ этого провайдера в меню Providers, env провайдера или AI_API_KEY — …»)..

### Trial builds (`ares trial`)
`ares trial status|build|start|rollback` operates on the trial binary `bin/ares-trial(.exe)` and state file
`bin/ares-trial.json` (production `bin/ares(.exe)` is never modified by these four commands; see
[evolution.md](evolution.md) for the trial workflow). `start` opens a new console window on Windows
(`syscall.CreateProcess` with `CREATE_NEW_CONSOLE` and without `STARTF_USESTDHANDLES`), so the trial TUI is
interactive there; on Unix the process is detached without a terminal (a new terminal window cannot be created
without a terminal emulator), so an interactive trial run on Unix means starting `bin/ares-trial tui` in your
own terminal or using the trial restart from the TUI (`/evolution`). State/report fields include `session_id` (recorded by
the `self_trial` tool `build`/`start` from `ToolContext.SessionID`), `accepted_at` and `reworked_at`; phases
are `none` (no state file), `built`, `running`, `failed`, `rolled_back`, `accepted`, `reworked`; text output
(`trial.Format`) and `status` show these fields/phases and localized notes. On the production binary's TUI
startup (`ares` / `ares tui`), the CLI runs `trial.Cleanup` before starting the TUI: stale trial binaries and
state files of finished phases (`accepted`/`reworked`/`rolled_back`/`failed`) are removed best-effort; active
phases (`built`/`running`), a live recorded PID and a process running from the trial binary itself are left
alone. The core Go APIs `trial.Accept(ctx, rootDir)` and `trial.Rework(ctx, rootDir)` (merge/push/rebuild and
rework/cleanup) are not exposed as `ares trial` subcommands; in the TUI they are available through the trial
startup choice (Accept changes / Test / Send for rework — fullscreen dialog, line-mode `[1]/[2]/[3]` prompt;
on Accept/Rework success the TUI requests a smooth restart into production with `ARES_OPEN_SESSION`) and the
`/evolution` command (release: new "ARES evolution" session; trial: opens the recorded evolution session,
error `tui.evolution.noSession` when missing); see [tui.md](tui.md) and [evolution.md](evolution.md). A new
trial build is also offered for smooth restart after a production turn (fullscreen confirm dialog; line
mode one-time notice).
`trial.Accept` rebuilds the production binary with `go build` into `bin/ares.new(.exe)` and then runs the
**smoke gate** on the candidate in an isolated temp environment (`--version`, `roles --json`, `doctor
--json`, fail-fast, no network) before `updater.ReplaceFile`; any failure removes `bin/ares.new`, keeps
the old `bin/ares(.exe)` untouched and leaves the state at phase `built` (see [evolution.md](evolution.md)).
`ARES_OPEN_SESSION=<session id>`: TUI startup (fullscreen and line modes) opens that session if it exists and
is primary-capable (`IsPrimaryRole`; transcript loaded, no extra empty session, `autoTitle=false`); an
unknown/foreign/subagent-only id silently falls back to normal startup. Smooth restart requests recorded by
the TUI (`tui.RequestRestart`) are launched by the CLI after the TUI exits (terminal restored) via
`restart.Launch`; a launch failure prints `cli.error.restart` and exits 1.

### Model evaluation (`ares eval`)

`ares eval [--agent <name>] [--models <m1,m2,...>] [--repeats N] [--timeout-sec S] [--max-cost-usd X] [--out <file>] [--json]`
runs a small built-in set of offline-verifiable scenarios against the selected models and measures pass
rate, time, steps, LLM/tool calls and real cost (USD) from the recorded usage. It is a CLI subcommand only
(not a TUI slash command; the TUI still has **14** built-in commands).

- **`--agent <name>`** (default `worker`): any configured (not disabled) role; the role runs directly (it
  need not be primary). The scenario set is chosen automatically from the role's effective tools: a role
  with `edit`/`self_write`/`workspace_write` runs **4 code scenarios** (`code`), otherwise **2 code-review
  scenarios** (`review`).
- **`--models <m1,m2,...>`** (default: the agent's current model): comma-separated specs
  `preset/model[#effort]` (or a bare `model` keeping the base role provider/endpoint) resolved by
  `roles.ResolveModelSpec` before any run starts (invalid spec → localized error, exit 1, no LLM call).
  Keys are resolved with `Runtime.ResolveRoleAPIKey` (fail-closed provider-key resolution). The role's
  `fallback` chain is disabled in eval runs (`FallbackModels = nil`) so exactly one model is measured. For
  real runs (no test fake LLM) a model whose provider `NeedsKey` is true with an empty resolved key fails
  fast with `cli.eval.error.missingKey` (exit 1; model/provider names only, never the key).
- **`--repeats N`** (default `1`, range `1..5`): repeats of every scenario per model.
- **`--timeout-sec S`** (default `180`, range `10..900`): timeout of one run (one scenario on one model in
  one repeat). A timed-out run gets `pass: false` and the timeout reason in `error`; other runs continue.
- **`--max-cost-usd X`** (default `0` = no limit; finite number `>= 0`): before starting each next run the
  runner checks `total_cost_usd >= X` (when `X > 0`); once reached no new runs start, the report has
  `stopped_by_budget: true`, `planned_runs` keeps the full planned count and `runs` contains only completed
  runs (no synthetic fail rows). The report is printed/written as usual and `ares eval` exits `0`.
- **`--out <file>`**: atomically writes the full JSON report (creates missing parent directories); a write
  failure prints an error to stderr and exits `1` (stdout stays empty in that case).
- **`--json`**: prints only the JSON report to stdout (errors go to stderr).
- **`--help`**: localized short help (`cli.eval.usage`). Invalid arguments, an unknown/disabled role,
  invalid `--models`, missing key or Go toolchain fail with exit `1` before any run (never any LLM call).

**Scenarios.** Code (`code`): `code_sum_range` (`SumRange` skips the last element), `code_count_runes`
(`CountSymbols` returns bytes instead of runes), `code_max_negative` (`MaxIntVal` initialises the max with 0
on negative slices), `code_clamp_percent` (`ClampPercent` has swapped bounds). Review (`review`):
`review_divzero` (`MeanInt` divides by zero on an empty slice), `review_inverted_expiry` (`IsExpired`
returns `now.Before(expiresAt)` instead of `After`).

Every run gets its own fresh temp folder (`<evalRoot>/run-NNN`) with a copy of the fixture files (`go.mod`
(`module scen`) + `fix.go` for code, `fix.go` only for review); the scenario folder contains no git
repository, so any remaining git tools finish locally without network; the model works under the chosen role with
its system prompt and tools. Code scenarios are scored **only by a real `go test -count=1 ./...`**: the
hidden `zz_verify_test.go` is written by the harness **strictly after** the model's turn ends (the model
never sees it and cannot overwrite it before verification), and `go test` runs offline (`GOPROXY=off`,
`GOSUMDB=off`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, 120 s timeout; the Go build cache is shared). The
verifier runs only when the turn finished cleanly (no run error, no timeout). A Go toolchain is required
for code scenarios (otherwise `cli.eval.error.goMissing`, exit 1 before runs). Task prompts tell the model
to edit `fix.go` and not to use git (`shell_exec`, `shell_process`, `web_fetch`, `knowledge_sync` and MCP
tools are excluded from eval runs altogether, see Isolation); the score comes only from the independent
verifier.
Review scenarios pass when (a) every fixture file is still present and unchanged (CRLF→LF normalised; a
deleted file counts as changed → `cli.eval.fixtureModified` in `verifier_output`) and (b) the final model
text (`RunOutcome.Text`) contains at least one synonym from each expected marker group (case-insensitive:
function name + defect essence; missing group → `cli.eval.markersMissing` in `verifier_output`), and the
turn finished without error/timeout.

**Isolation.** All sessions, messages and usage of eval runs go into a separate temporary `storage.New`
inside a temp `evalRoot` (`os.MkdirTemp("", "ares-eval-*")`) that is fully removed on exit: the user's
`dataDir` (sessions/messages/usage/tasks/snapshots) is not modified and receives no eval session. Three
things are excluded from every eval run so that nothing can escape the isolated folders:
- **Tools** — the run filters out `evalExcludedToolNames` before building the `AgentSystem`: `self_config`
  (has a direct Runtime binding to the user's `settingsDir`/`ares.db` and could rewrite `agents.json`/the
  settings DB outside `evalRoot`), `go_sdk` and `evolution_setup` (install the Go SDK/sources globally and
  change the user PATH), `self_trial` (builds/launches trial binaries and manages processes/state outside
  the scenario), `shell_exec` (runs arbitrary shell commands that file path guards cannot contain),
  `shell_process` (reads/stops processes started by the background shell, which is disabled in eval runs;
  `ToolContext.BgShells` is not set there anyway) and
  `web_fetch` (makes arbitrary HTTP(S) GET requests chosen by the model, so eval runs stay offline and
  deterministic — no dependency on external sites — even though web_fetch's own SSRF guard already rejects
  non-public addresses; network in `ares eval` is used only by the LLM client to call the evaluated
  model's API, and the `go test` verifier runs offline), `knowledge_sync` (would sync the knowledge vault
  with the real remote from the user's env and leave `evalRoot`) — additionally every tool whose name starts
  with `mcp_` or `plugin_` is filtered out (defense in depth, see MCP and Plugins below). Code verification is done by the harness itself (a `go test` process after
  the model's turn), not by the model's shell, so excluding `shell_exec` does not weaken scoring; a call
  to an excluded tool gets the normal paired "unknown tool" `Error:` tool result and the turn continues.
- **MCP** — `ares eval` builds its `Runtime` with `app.Options.DisableMCP: true`, so the user's MCP servers
  from `<settingsDir>/mcp.json` are not started or connected at all — neither stdio processes nor streamable
  HTTP endpoints: no MCP processes are spawned, no HTTP requests are sent, their
  `initialize`/`tools/list` are never performed, `Runtime.MCP` stays `nil`, `Runtime.Warnings` gets no MCP
  entries and no `mcp_*` tools appear in `rt.Tools` (in addition to the `mcp_`-prefix filter above). This
  holds for every `executeEval` call, including when `mcp.json` is present in the user's `settingsDir`.
- **Plugins** — `ares eval` builds its `Runtime` with `app.Options.DisablePlugins: true`, so plugins from
  `<settingsDir>/plugins` are neither discovered nor started: no plugin processes are spawned,
  `Runtime.Plugins` stays `nil`, `Runtime.Warnings` gets no plugin entries and no `plugin_*` tools appear in
  `rt.Tools` (in addition to the `plugin_`-prefix filter above).
- **Delegation** — in the isolated roles copy used by the run, `CanDelegate = false` and `DelegateTo = nil`
  for every role (including the evaluated one); the user's `rt.Roles` is not mutated. The `delegate` tool
  is therefore not registered at all: no subagent `Run` happens (no child turn with an empty `RootDir`
  that `upgradeRootDir` could redirect to the real ARES sources repository), and
  `model_spec`/`cost_usd`/`llm_calls` describe exactly the one evaluated model. `ARES_SRC_DIR` is also
  removed from the env copy passed to the `AgentSystem`.

Per-run tool context is pinned to the scenario folder: `RootDir`, `WorkspaceDir`, `WorkspaceDirs` = scenario
folder, and the turn sets `RunOptions.RootDir` explicitly, which **skips `upgradeRootDir`** and does not
mutate `AgentSystem.Ctx` for other turns; `DataDir`, `KnowledgeDir`, `SessionsDir` and `SettingsDir` of the
tool context all point inside `evalRoot` — the user's `settingsDir` is never passed into the tool context
(it is used only by `Runtime` on startup to read providers/keys through `ResolveRoleAPIKey` and as the
source of `rt.Tools` before filtering). The permissions policy is not applied in eval runs
(`Permissions: nil`: non-interactive, an `ask` rule would block edits), while the tool path guards
(`.git`/`.env*`, symlink escapes, root containment) still apply inside the temp folders. Provider network
context-window detection is not requested (`ContextWindowLookup` is nil). Nothing is written into the
user's `dataDir` or `settingsDir`. With the exclusions above, the model only gets the role's remaining
built-in file/reading tools (e.g. `edit`, `self_write`, `workspace_write`, `self_read`, `grep`, `glob`,
`workspace_*` and the other standard built-in tools left after the filter) plus role service tools that
are bound solely to the isolated `ToolContext` paths (`knowledge_*` → isolated `KnowledgeDir`, `task_*`/
`projects_*`/`usage_stats` → isolated `DataDir`, `skill_read` → isolated `SettingsDir`) — all of them are
bounded by the regular path guards of those temporary roots. No `shell_exec`, `shell_process`, `mcp_*`,
`plugin_*`, `self_config`, `knowledge_sync`, `web_fetch`, `go_sdk`, `evolution_setup`, `self_trial` or
`delegate` is available. Threat-model note:
eval runs are not a container/OS sandbox, but every tool available to the model is rooted in the
temporary `evalRoot`/scenario folders and makes no network requests.

**Report (`version: 1`).** Top level: `version`, `created_at` (UTC RFC3339), `agent`, `kind`
(`code`/`review`), `repeats`, `max_cost_usd` (omitted when 0), `stopped_by_budget`, `planned_runs`,
`total_cost_usd`, `runs` (array, `[]` when empty), `summaries` (array). A `runs` item: `scenario`, `kind`,
`model_spec`, `provider`, `model`, `repeat` (from 1), `pass`, `duration_ms`, `steps` (`RunOutcome.Steps`, 0
if the turn failed before completion), `llm_calls` (`UsageStats.Totals.Calls` — real recorded LLM calls
incl. retries), `tool_calls` (`UsageStats.ToolCalls`), `cost_usd` (`UsageStats.Totals.CostUSD` — recorded
cost of the isolated session; eval runs have no subagents), `stop_reason`, optional `error` (masked
`Redact`+`MaskURLSecrets`, truncated to ~600 runes) and optional `verifier_output` (masked/truncated `go
test` output or review refusal reason for a failed run, ~1500 runes; empty on success). A `summaries` item:
`model_spec`, `total` (actually completed runs — less than planned when stopped by budget), `passed`,
`pass_rate` (**percentage 0..100**: `100 * passed / total`, e.g. `75` means 75%), `avg_duration_ms`,
`total_cost_usd`, `avg_steps`.

**Exit codes.** `0` — the report was produced (and written to `--out` when requested), even if some/all runs
have `pass: false` or the budget stopped further runs (model failure is a measurement, not a command
failure); `1` — argument/flag errors, unknown/disabled `--agent`, invalid `--models`, missing API key
before start, missing Go toolchain for code scenarios, environment creation or `--out` write failure.

Example:
```powershell
ares eval --agent worker --models deepseek/deepseek-v4-pro,alibaba/qwen4-max --repeats 2 --max-cost-usd 1.5 --out eval-report.json
ares eval --agent reviewer --json --out review-eval.json
```

### Agents configuration (`agents.json`)
Agent set, default agent, per-agent `model`/`thinking`, prompts, tools and delegation are configured by
`agents.json` (lookup: `ARES_AGENTS_FILE` — must exist, relative to the settings dir → `<settings dir>/agents.json`
→ `<ARES_DATA_DIR>/agents.json`; absent → built-in agents + legacy `roles.json`). Built-ins (order):
`orchestrator_smart` (default primary), `orchestrator`, `build`, `plan`, `worker`, `reviewer`,
`worker-very-smart`, `explore` (read-only search subagent, `subagent` mode, not in primary pickers);
per-role env `ARES_<ROLE>_*` (e.g. `ARES_ORCHESTRATOR_SMART_MODEL`, `ARES_EXPLORE_MODEL`) > `agents.json` >
legacy `roles.json` > built-in defaults. Search/edit built-ins `grep`, `glob` (read-only, all roles
including `plan`/`reviewer`) and `edit` (targeted replacement in an existing file; given to
`worker`/`worker-very-smart`/`build`/`orchestrator_smart`/`orchestrator`, denied in code to `isReadOnlyRole` roles `plan`/`reviewer`/`explore` even if
listed explicitly in `agents.json` `tools`) are in `BuiltinToolNames`: an explicit `tools` list in
`agents.json` stays a strict allowlist and does not add integration tools. `ares roles [--json]` prints each agent's resolved `mode` (text
line `mode: … | provider: … | reasoning_effort: …`, plus `hidden` in JSON), source, primary, model/base
URL/timeout, tools and delegation. A session's saved role is its agent; the TUI `/agent` command (or
`Shift+Tab` in the fullscreen TUI) switches it to another primary-capable agent and edits per-agent
`model`/`thinking` in `agents.json` (no CLI/RPC flag changes the agent of an existing session). Full
schema, examples and validation: [config.md](config.md) "Agents (`agents.json`)".

### Extra flags: `--tools`, `--session-dir`, `--models`, `--resume`

Shared flags of `ares run`, `ares rpc`, `ares tui` and `ares web` (values: `--flag value` or `--flag=value`):
- `--tools <list>` — comma-separated list of registered tool names (built-in, integration, MCP and plugin
  names all accepted; whitespace around items is trimmed, duplicates are removed keeping the first occurrence). An empty
  value or an empty item (`--tools=`, `shell_exec,`) is an error (`cli.error.flagValue`, mentions `--tools`).
  The flag restricts ONLY the primary-capable run role's tools (the session's own role when continuing an
  existing primary-capable session, otherwise `rt.Primary`): with `ToolsRestricted` (in-memory) that role
  gets EXACTLY the listed tools in the LISTED order (not the registry order), with the wildcard disabled
  (`ToolsWildcard=false`). Non-builtin tools — MCP tools (`mcp_*`), plugin tools (`plugin_*`) and integration
  tools — are included ONLY if listed; there is no automatic inclusion of all non-builtin tools for the
  restricted role (unlike normal roles). Other roles and delegated subagents are unaffected (they keep the
  normal behavior: built-ins from their list, integration/MCP/plugin tools automatically, wildcard `"*"`).
  `delegate` is allowed only if listed: `delegate` in the list keeps delegation enabled and is not placed into
  the tool list (otherwise the run role gets `CanDelegate=false` and cannot delegate). `mcp_<server>_<tool>`
  and `plugin_<id>_<tool>` names are accepted even when the server/plugin is absent (the tool is simply
  absent); any other unknown name is a startup error
  `unknown tool %q in --tools` / «неизвестный инструмент %q в --tools» (`app.tools.unknown`). The filter
  is kept in the runtime (`Runtime.ToolFilter`) and re-applied after settings are reloaded
  (`PersistSettings`), so changing settings in the TUI/web/RPC does not drop it.
- `--session-dir <dir>` — override the sessions directory: session metadata, messages (`<id>.json`,
  `<id>.jsonl`) and usage (`<id>.usage.jsonl`) go there; `projects.json`, `tasks/` and `favorites.json` stay in
  the data dir (`ARES_DATA_DIR`), and the process-wide store mutex stays keyed by the data dir. A relative path
  is resolved to an absolute path against the current working directory; an empty value (`--session-dir=` or a
  blank argument) is an error (`cli.error.flagValue`). The default remains `<dataDir>/sessions`. Only
  `run`/`rpc`/`tui`/`web` accept this flag; `ares sessions`/`projects`/`favorites` have no `--session-dir`
  and always use `<dataDir>/sessions` — they do NOT see a custom `--session-dir` (they match only when the
  custom dir equals `<dataDir>/sessions`). The `usage_stats` tool follows the custom sessions dir (it reads
  sessions and usage files via `ToolContext.SessionsDir`, set to the absolute `--session-dir` or
  `<dataDir>/sessions`).
- `--models <list>` — comma-separated model scope patterns: the comma-list rules are the same as for
  `--tools` (trim around items, an empty value or an empty item, e.g. `--models=`, `a,,b`, is an error
  `cli.error.flagValue` naming `--models`; `--flag value` and `--flag=value` both work), plus case-insensitive
  deduplication keeping the first spelling (`config.ParseScopedModels`; `--tools` dedupes case-sensitively).
  It overrides
  `ARES_SCOPED_MODELS` for the process (`Runtime.ScopedModelsOverride`, normalized by
  `config.ParseScopedModels`) and the override is kept after settings changes (`PersistSettings` re-applies it
  even if `ARES_SCOPED_MODELS` changes in the settings DB/env). Scoping limits only the offered model lists
  (TUI `/model` picker, the model step of `/settings` → Providers → Connect, web settings model
  list); matching rules and scope behavior are
  described in [config.md](config.md) ("Scoped model lists"). Explicit selection — `/model <arg>`, `--model`,
  role/agent models (`agents.json`/`roles.json`/env) and the custom model input — is not restricted.
- `ares tui --resume` (TUI only) — open session selection immediately at startup: in the fullscreen mode the
  `/sessions` picker dialog opens before the first draw (with no sessions — the same empty picker as
  `/sessions`; choosing a row opens the actions menu, and the startup session is created only unless "Use
  session" was chosen — after cancelling the picker or the actions menu a fresh active session is created);
  in the line mode the session list and the hint are printed before the startup session is created; no
  session is started/selected automatically.

