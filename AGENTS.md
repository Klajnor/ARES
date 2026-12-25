# AGENTS.md

> This file is maintained in English. `changelog.md` and `readme.md` are bilingual (RU + EN).

## Project
ARES (Autonomous Recursive Evolving System); Russian name — **АРЭС** (Автономная рекурсивная
эволюционирующая система), used in all Russian texts/prompts. ARES is a self-evolving agent assistant for work tasks:
email, issue trackers (Redmine etc.), source analysis (Git/SVN), portable knowledge store,
self-update (full autopilot: the agent edits its own code, runs checks, commits, pushes and merges an
evolution branch). Interfaces: headless `run`, line-based TUI, local web UI, `doctor`, `setup-go`,
`setup-src`; agents check rebuild readiness and download the ARES sources (`~/.ares/src`) and the Go SDK
(`~/.ares/go`) themselves via the `evolution_setup` / `go_sdk` tools (only after user consent). LLM
providers: OpenAI-compatible
`/chat/completions` (DeepSeek/OpenAI/Ollama/other) and Anthropic Messages API. Integrations are
written by the agent itself.

## Basis and license
ARES is based on Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.): Pi's base mechanisms
are reimplemented from scratch in Go (no cgo; the only third-party Go module is the pure-Go SQLite driver
`modernc.org/sqlite`; no Pi code is used). ARES is MIT-licensed
(`LICENSE`); `readme.md` must honestly attribute Pi in both languages (what was ported, what was not).
Pi-inspired pieces include the TUI settings/model/provider menus (presets are lookup data only), the
`AGENTS.md` workspace context files, skills, prompt templates, compaction, session branching and `/tree`
navigation with branch summaries and labels; not ported: extensions/packages, MCP, subscription OAuth
login (API-key presets only), a live multi-provider model catalog.

## Stack and commands
- Go 1.27, `go.mod`: `module ares`. Invariant: a portable single Go binary — no cgo, no runtime dependencies
  on the user machine (standard library plus the pure-Go SQLite driver; no external DLLs/services). The only
  third-party Go module is `modernc.org/sqlite` (pure Go, no cgo) plus its indirect deps in
  `go.mod`/`go.sum`; Go modules are downloaded into the module cache at build time (a first build needs the
  network or a populated cache), never at runtime.
- On this machine Go lives in `C:\Program Files\Go\bin` (not always in PATH):
  `$env:Path = "C:\Program Files\Go\bin;$env:Path"`.
- `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt -w .`.
  Single test: `go test ./internal/... -run TestName`.
  Interactive TUI: `ares` or `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark|light|mono]`
  (fullscreen on a real terminal, line-based otherwise; `--line` / `ARES_TUI=line` force the line mode).
  Web UI: `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]...` (default `http://127.0.0.1:5887`).
  Diagnostics: `ares doctor [--json]`; rebuild prep: `ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]`
  (Go SDK into `~/.ares/go`, version from `go.mod`) and `ares setup-src [--dir <dir>]` (ARES sources into `~/.ares/src`).
  Run: `go run ./cmd/ares run "<task>" [--session <id> | --continue | --fork <session-id> | --no-session] [--name <title>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic] [--task-file <path>] [--project <name>]... [--mode text|json]` (value flags accept `--flag value` and `--flag=value`; `--continue` continues the most recently updated primary-role session and errors when none exists; `--fork <session-id>` clones a primary-role session via `CloneSession` and runs in the clone with a new task, unknown/other-role → error; `--name <title>` sets the title of a new session/clone and its task (trim, `security.Redact`, 200 runes); `--no-session` runs ephemerally via `RunOptions.Ephemeral` (no session/task/messages/usage written; text banner shows `-` for id/title and no usage summary; JSON emits a `session` header with empty id/title/timestamp); conflicts: `--continue`/`--fork`/`--name` vs `--session`, `--fork` and `--name` vs `--continue`, `--no-session` vs `--session`/`--continue`/`--fork`/`--name`, `--name` + `--fork` allowed; `--mode json` writes a JSONL event stream to stdout: a `session` header line, agent events, and an `error` line on failure; the setup wizard goes to stderr).
  RPC: `ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>] [--provider openai|anthropic]` — long-lived JSONL on stdin/stdout: requests `{id?, type, message?, title?, model?, provider?, base_url?, level?, instructions?, session_id?, entry_id?}` with `type` = `prompt` | `abort` | `get_state` | `new_session` | `set_model` | `set_thinking_level` | `compact` | `get_messages` | `clone` | `fork` | `shutdown`; replies `{id?, type:"response", command, success, data?, error?}` plus agent events as separate JSON lines; a new `AgentSystem` is built for every `prompt` (so `set_model`/`set_thinking_level` apply from the next turn); `get_state` data includes `reasoning_effort`; while a prompt turn streams, `prompt`/`set_model`/`set_thinking_level`/`compact`/`clone`/`fork` reply `busy` and `get_state`/`get_messages` are allowed; `shutdown` ends the process.
  Projects: `ares projects add <name> --path <dir> [--path <dir>...] [--description <text>]`, `ares projects list [--json]`, `ares projects show <name>`, `ares projects remove <name>`.
  Connection wizard: `go run ./cmd/ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K] [--reasoning-effort low|medium|high] [--lang en|ru] [--yes]` (writes settings to the SQLite DB `~/.ares/ares.db`, prints its path; `.env` is no longer created/updated).
  Roles: `ares roles [--json]`. Version: `ares version` / `--version`. Help: `--help`.
  Agent tools (for self-setup): `evolution_setup({action:"status"|"install", component?})` (ARES sources + Go SDK),
  `go_sdk({action:"status"|"install", version?})` (Go SDK only), plus `doctor`/`setup-go`/`setup-src` for humans.
  Build with provenance: `powershell -File scripts/build.ps1` → `bin/ares.exe` (Version from
  `git describe --tags --always`, so the released tags `v0.0.0.N` supply the version).
- Plain `go build ./...` works without ldflags: buildinfo derives Repository/Upstream/Version/Commit
  from git (remotes `origin`/`upstream`, `git describe --tags --always`, `git rev-parse --short HEAD`) and env.

## Layout
- `cmd/ares/main.go` — entry point; imports `_ "ares/integrations"` (all integration files compile into the binary).
- `internal/cli/` — CLI: no-arg TUI, `tui`, `run` (incl. `--mode text|json`; `json` writes a JSONL event stream via `modes.go`; new flags `--continue`, `--name <title>`, `--fork <session-id>`, `--no-session`: value flags parse both `--flag value` and `--flag=value`; conflict checks (in order `cli.error.conflict` — `--continue`+`--session`, `--fork`+`--session`/`--continue`, `--name`+`--session`/`--continue`, `--no-session`+`--session`/`--continue`/`--fork`/`--name`; `--name`+`--fork` allowed) run before `--name` value validation (e.g. `--name "" --session x` reports the conflict); `--name` requires a non-empty trimmed value and sets `fsutil.CutRunes(security.Redact(name), 200)` as the title of a new session/clone and its task; `--continue` picks the first session with role == primary in `ListSessions()` (error `cli.error.continueNone` when none; no new task); `--fork` reads/validates the task text and `--task-file` before cloning (a missing/unreadable task file fails before cloning; an empty resulting task text, e.g. an empty task file without a positional clarification, → `cli.error.taskRequired`; no clone session created either way), validates the source (`GetSession`: missing → `cli.error.sessionNotFound`, role != primary → `cli.error.sessionRole`), rejects an empty primary session (`GetBranchEntries` len 0 → `cli.error.emptySession`), then runs in `CloneSession(forkID, nameTitle)` with a new task (`--project` is attached to the clone's task); `--no-session` rejects empty/whitespace task text (including an empty `--task-file`) with `cli.error.taskRequired`, skips `PrepareRun` (in-memory `&storage.Session{Role: rt.Primary}`, input = task text), passes `RunOptions{Ephemeral: noSessionFlag}`, the text banner prints `-` for the session id and title and the usage summary is skipped (`!noSessionFlag`), and the JSON `session` header has empty id/title/timestamp/role = primary), `rpc` (JSONL commands `prompt`/`abort`/`get_state`/`new_session`/`set_model`/`set_thinking_level`/`compact`/`get_messages`/`clone`/`fork`/`shutdown` via `rpc.go`; request fields `id?`, `type`, `message?`, `title?`, `model?`, `provider?` (`*string`), `base_url?` (`*string`), `level?`, `instructions?`, `session_id?`, `entry_id?`; `rpcServer` keeps `sessionID`/`streaming`/`cancel`/`turnDone` under `mu`; `handlePrompt` builds `rt.NewAgentSystem` per prompt so `set_model`/`set_thinking_level` apply from the next turn; `handleSetModel`: required trimmed `model`, optional `provider` must be `openai`|`anthropic` (trimmed/lowercased; empty present value invalid), optional `base_url` (`*string`) — empty string deletes `ARES_BASE_URL`, otherwise `validBaseURL` (http/https + non-empty host, trimmed, trailing `/` stripped); validates → `busy` check → `PersistSettings(updates, deletes)` → resolves `provider`/`baseURL` from `s.rt.Roles.PrimaryRole()` (fallback `cfg.Provider`/`cfg.BaseURL` when nil; provider default base URL and role-level env/roles.json base URL respected) with `model` = requested trimmed model → optional `AddModelChange(sid, provider, model, baseURL)` on the current session → response `{provider, model, base_url (security.MaskURL), session_entry}`; if `AddModelChange` fails after `PersistSettings`, responds `success:false` with redacted error and the global settings stay saved (no rollback); `handleSetThinkingLevel`: level trimmed/lowercased `low|medium|high` sets `ARES_REASONING_EFFORT`, `off|none|unset|""` (or omitted) deletes it, else `rpc.error.level`; same busy/persist/`AddThinkingLevelChange` flow (entry write failure same as `set_model`); response `{level (normalized, "" when unset), session_entry}`; `handleCompact`: requires current session (`rpc.error.noSession`), busy check, fresh AgentSystem, synchronous `CompactSession(ctx, sid, trimmed instructions)`, response `{summary, tokens_before, tokens_after, removed_messages, kept_messages, first_kept_id}`; `handleGetMessages`: current or explicit `session_id` (unknown → `cli.error.sessionNotFound`, nil → `[]`), response `{session_id, messages}` (`Storage.GetMessages`), no busy check; `handleClone`: requires session, busy check, prechecks `GetBranchEntries` (empty branch → `rpc.error.emptySession`), `CloneSession(sid, "")`, sets new current session, response `{session_id, title}`; `handleFork`: requires session, non-empty trimmed `entry_id` (`rpc.error.entryRequired`), busy check, prechecks `GetBranchEntries` (empty branch → `rpc.error.emptySession`; `entry_id` not on the active branch → `rpc.error.entryNotFound`, localized, no raw storage error), `ForkSession(sid, entryID, "")`, sets new current session, response `{session_id, title}`; `state()` includes `reasoning_effort` from the primary role; busy: `prompt`/`set_model`/`set_thinking_level`/`compact`/`clone`/`fork` reply `busy` while `streaming`, `get_state`/`get_messages` are allowed; error texts localized `rpc.error.*`/`cli.error.conflict`/`cli.error.continueNone`/`cli.error.emptySession`, redacted), `web`, `doctor`, `setup-go`, `setup-src`, `setup`, `roles`, `projects`, `sessions` (`list [--workspace <dir>] [--project <name>] [--task <query>] [--json]`, `show <id> [--json]`, `attach <id> [--workspace <dir>]... [--favorite <dir>]... [--project <name>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]]`, `detach <id> [--workspace <dir>]... [--project] [--task]`), `favorites` (`add|remove|list [--json]`), `version`, `--help`.
- `internal/app/` — shared runtime assembly for CLI/TUI/web: config/roles/tools/store, workspace/projects
  resolution, `PrepareRun` (task/session linking logic shared by `run`, TUI and web; a new session persists
  its initial workspace into `session.workspaces` via `SetSessionWorkspaces`, existing sessions keep links;
  web `POST /api/sessions` and RPC `new_session` likewise persist the initial runtime workspace),
  `Runtime.PersistSettings(updates, deletes)` — used by the TUI menu: rejects an empty `SettingsDir`; builds
  the merged env (`config.OSEnv()` plus `r.Env` gaps, process env wins), applies deletes then updates in it
  and validates `config.LoadConfig` + `roles.Load` on it BEFORE any change; then mutates the real process env
  (and `r.Env`) key by key with rollback of the affected keys on any error; then writes the SQLite settings
  DB in one transaction (`settings.DB.Apply`; rolls the env back and returns the error if open/Apply fails);
  only after that reassigns `Config`/`Roles`/`Primary` so the new settings apply live (header and next
  turns; roles without per-role overrides).
- `internal/interfaces/tui/` — TUI with two modes sharing one runtime:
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
    or role-level base URL from env/roles.json is recorded), `/session`, `/name [title]` (records `session_info` via
    `Storage.AddSessionInfo`), `/export [path]`, `/hotkeys` print text;
    `/resume` prints `FormatSessions` (list with current marker) plus `tui.resume.lineHint`;
    `/import <path>` calls `importSessionFile` (the same path resolution and import as fullscreen, masks
    URLs in errors, switches `current` only when the imported role is the primary role) and prints the
    status text; `/copy` resolves the current session (`tui.copy.noSession`), takes
    `lastAssistantMessage` (`tui.copy.empty` when none) and calls `clipboardWrite`; errors go through
    `clipboardError` (missing utility `errNoClipboardUtility` → `tui.copy.noUtility`, other failures →
    `tui.copy.failed` with `security.Redact(err.Error())`), never including the message text;
    line-mode output sanitization: session titles and link text (`FormatSessions` cells and
    `sessionLinksText`, `FormatSessionDetails` fields, the `/import` status text in `importSessionFile`,
    `/use`/`/clone` lines) pass through `cleanSingleLine` (single line, escape/control sequences stripped),
    so imported JSONL cannot inject terminal sequences into line-mode output;
    `/tree` prints the session tree via `FormatSessionTree` (DFS order, active `●` marker, kind/role preview
    incl. `model_change`/`thinking_level_change`/`session_info`, timestamp, `[label]`, and a hint about the
    fullscreen TUI);
    `/settings`, `/login`, `/logout` (like `/fork`) only print the `tui.fullscreenOnly` hint.
  - fullscreen (pi-style): `terminal.go` (`Terminal` interface: `realTerminal` — raw mode, alt-screen, hidden
    cursor, bracketed paste, enhanced key reporting (kitty keyboard protocol disambiguate + xterm
    modifyOtherKeys) enabled on Enter and disabled on Leave; `memTerminal` for tests), `console_windows.go` (UTF-8 console code page on
    Windows) / `console_other.go` (no-op elsewhere), `theme.go`
    (role palette, `dark`/`light`/`mono`, `ARES_THEME`, `NO_COLOR`, truecolor via `COLORTERM`), `width.go`
    (rune widths, SGR-aware `WordWrap`/`Truncate`/`PadRight`/`PadLeft`), `screen.go` (frame buffer +
    differential render, DEC 2026 sync output, full redraw on resize/Ctrl+L), `editor.go` (multiline editor,
    cursor, history, wrapped frame; `CursorOffset()` = rune offset from the text start including `\n` rows),
    `suggest.go` (slash-command registry + popup + `/use` argument hints; `suggestFiles` mode: `Update` delegates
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
    `[Console]::OutputEncoding = UTF8` prefix on Windows, `sh -c` elsewhere, via `selfupdate.RunProcess`,
    output = trimmed `Stdout+Stderr`; `formatShellResult(output, err, lang)` — success: trimmed output or
    `tui.shell.empty`, redacted + `fsutil.TruncateLang(..., shellBangMaxOutput, lang)`; failure:
    `tui.shell.exitCode` with `ExitError.Code` or `tui.shell.noExitCode`; an `*selfupdate.ExitError` with an
    empty output returns only the localized exit-code line (never the Russian `err.Error()`); a
    `context.Canceled` with an empty output uses the localized `tui.shell.canceled`; any other error keeps
    `err.Error()` as the body; otherwise exit-code line + newline + output, redacted + `TruncateLang`;
    `shellWorkingDir(workspace, rootDir)` = runtime workspace else RootDir; `fsApp.shellCwd()` /
    `shellRunnerFor()` with test override `Options.ShellRunner`/`fsApp.shellRunner`),
    `render.go` (header, user/assistant/tool/event blocks, markdown minimum, spinner), `dialog.go` (modal
    dialogs: the `Dialog` interface — `Title()`, `Render(width)`, `HandleKey(k) DialogResult` — plus
    `selectDialog` (fuzzy filter, N/M counter, scroll window, `selectedBg` highlight), `confirmDialog`
    (safe `No` button first), `infoDialog` (scrollable text) and `inputDialog` (`input.go`: single-line
    input with cursor, editing keys, paste cleaned via `cleanSingleLine`, masked mode showing `*` per rune),
    overlay composition over the frame),
    `menu.go` (menu commands, all persisting through `app.Runtime.PersistSettings`: `/settings` chain —
    provider connection → `/login`, model → `/model`, thinking → `/thinking`, base URL (masked display, empty
    deletes `ARES_BASE_URL`, else `validHTTPURL`: `url.Parse`, scheme `http`/`https` + non-empty host, trailing
    `/` stripped; an unchanged masked value restores the raw URL via `promptURLSetting`), masked API key
    (empty keeps, `-` deletes both `AI_API_KEY`/`ARES_API_KEY`, value → `AI_API_KEY` + delete alias),
    language, LLM timeout, context window, compaction reserve/keep tokens, queue mode → `ARES_QUEUE_MODE`;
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
    `APIKey` if matched); `persistModelArg`/`persistModelPreset`: non-empty `apiKey` → in the same
    `PersistSettings` transaction sets `AI_API_KEY` and deletes `ARES_API_KEY`; picker: models of loaded
    providers with a non-empty `baseUrl` and id != `custom` only (a `models.json` override of `custom` with
    `models` creates no picker rows; use `/model <model>`/picker "custom…" for a current-provider model)
    (current/default markers via `modelItemDesc`) + current row if unlisted + "custom…"
    (`persistModelOnly`: only `ARES_MODEL`, no key change, prefilled with the preset default or the current
    model); `persistModelPreset` refuses `p.ID == "custom"` or an empty/whitespace `BaseURL`
    (`tui.login.baseInvalid` error, nothing written); `/thinking [low|medium|high|off]` — picker
    unset/low/medium/high, `off`/`none`/`unset` deletes
    `ARES_REASONING_EFFORT`; `/login [provider]` — wizard over the loaded list (provider picker via
    `findProvider`, unknown → `tui.login.unknownProvider`): provider → API
    key (only when `NeedsKey`, skipped for ollama/lmstudio/custom and `models.json` `needsKey: false`;
    warning `tui.login.noKeyWarning` when a key is required, the input was empty, the provider has no
    `APIKey` and no key is configured) → base URL (masked initial, unchanged
    masked value restores the raw URL, empty keeps the preset URL, `custom` requires a value, `validHTTPURL`)
    → model list (default marker) + custom input (prefilled with the preset default; `custom` requires an
    id), one `PersistSettings` transaction at the end plus a `model_change` entry in the active branch of the
    current session (when a session is active); `finishLogin` API key rules: empty input → provider
    `APIKey` if non-empty (`AI_API_KEY` + delete `ARES_API_KEY`), else unchanged; `-` → deletes both
    `AI_API_KEY`/`ARES_API_KEY`; any other value → `AI_API_KEY` + delete alias; a `needsKey: false` provider
    has no key step but its non-empty `APIKey` is still applied at the end; `/logout` — confirm, deletes both
    key aliases;
    `/session` — `FormatSessionDetails` info (also adds "session model: provider/model · masked base URL" and
    "session thinking: <level|(unset)>" lines when `ActiveSessionSettings` reports overrides);
    `/name [title]` — `sanitizeSessionTitle` (`security.Redact` + `fsutil.CutRunes(…, 200)`; empty →
    `tui.name.empty` error) then `Storage.AddSessionInfo` (appends a `session_info` entry to the active branch
    and updates the session `Title`);
    session entry recording helpers: `appendModelChangeEntry`/`appendThinkingChangeEntry` (no-op when store
    is nil or session id is empty), `fsApp.recordModelChange`/`recordModelChangeValues`/`recordThinkingChange`
    (write the entry, show the error and keep the global setting on failure, then `reloadCurrent`);
    `recordModelChange` uses the resolved primary-role provider/model/base URL (`Roles.PrimaryRole()`, fallback
    `rt.Config`), so `/model` (arg or picker choice) records the provider default base URL / role-level base URL
    from env/roles.json, while `/login` records the wizard's applied values via `recordModelChangeValues` —
    also called after `/thinking` (arg or picker) and `/name` (`AddSessionInfo`); `/export [path]`
    — `ExportSession(store, s, workspace, workspaceExplicit, rootDir, dataDir, knowledgeDir, arg, lang)`:
    default directory = session's first effective workspace unless the runtime workspace was explicit
    (`Tctx.WorkspaceExplicit`), else the runtime workspace; default file `<dir>/<sessionID>.html`; `.jsonl` =
    session header line (`type:"session"`, id, title, role, project, workspaces, created_at) +
    `GetMessages` (visible active branch), else escaped HTML; real-path guard: target and each root resolved
    via `builtin.RealpathOfNearestExisting`, target must be inside the deepest matched real root (effective
    workspaces + runtime workspace + ARES root; `builtin.IsOutside`), not inside real `dataDir`/`knowledgeDir`
    (`builtin.IsInsideDir`), and `.git`/`.env*` segments (`protectedExportTarget`) are checked only relative
    to that matched root (real and lexical) so ancestors like `.env-backups` are allowed; atomic write with
    parent dirs; `/hotkeys` — `tui.help.keys` info; URL masking in display/errors: `displayURL`
    (`security.MaskURL`), fullscreen `addError` applies `security.MaskURLs`, and line-mode `/model`/`/export`
    errors use `security.MaskURLs(security.Redact(...))`),
    `roleOverrideWarning`/`withRoleWarning` — after `/model`, `/thinking`, `/login`, base URL and timeout in
    `/settings` (also line-mode `/model`/`/thinking` via `withRoleWarningText`) a warning with the primary
    role's effective value is appended to the status when the role still differs from the global config
    (precedence: per-role env `ARES_<ROLE>_*` > `roles.json` > global `ARES_*`; fields model, provider,
    base_url masked, reasoning_effort, llm_timeout),
    `/tree` (`app.go`: `cmdTree` select dialog over all entries in `flattenTreeEntries` DFS order — `format.go`
    helpers `treeEntryLabel` (indent + `●` active marker + `treeEntryPreview`, 80-rune preview),
    `treeEntryDesc` (short timestamp + `[label]`; `shortTimestamp` runs `sanitizeInput`, makes valid UTF-8,
    collapses whitespace and `CutRunes(…, 19)`), `FormatSessionTree` for line mode; action dialog
    `openTreeEntryAction`: "Edit text and switch" for user messages (`SetSessionLeaf(entry.ParentID)`,
    `Editor.Clear` + `InsertString` so the text is sanitized via `sanitizeInput`, send creates a new branch),
    "Switch here" (`SetSessionLeaf`), "Switch and summarize old branch" (`switchBranch` goroutine +
    `finishBranchSwitch` async like `/compact`, cancelable, prints the summary note), "Set label…"
    (`inputDialog`, empty clears, `SetEntryLabel`); no session/empty entries messages),
    `/resume`, `/import`, `/copy` (`app.go`, handlers `cmdResume`/`cmdImport`/`cmdCopy` defined after
    `useSession`): `/resume` (`cmdResume`) opens a
    select dialog over all sessions via `sessionItem` (label id + title, description role · updated_at ·
    `sessionLinksText`: project, task, effective workspaces; fuzzy filter covers label + description) →
    `openResumeActions` select ("Use session" → `useSession` with the same primary-role check and
    `tui.sessionNotFound` error as `/use`; "Rename…" → `inputDialog` + `renameSession`/`sanitizeSessionTitle`
    (redact + 200 runes, empty → `tui.name.empty` error) + `Storage.RenameSession`, updates `a.current.Title`
    when it is the current session; "Delete" → `confirmDeleteSession` with default `No` →
    `Storage.DeleteSession` cascade of subagent sessions; after the delete (also on error/partial delete
    and cascade) the current session is re-checked via `GetSession` and `a.current` is reset when the
    current session (or a descendant via cascade) was removed; "Cancel" no-op; Esc cancels);
    `/import <path>` (`cmdImport`) →
    `importSessionFile(rt, current, arg, lang)`: `resolveImportPath` (empty arg → `tui.import.usage`;
    absolute → `filepath.Clean`; relative → joined to `defaultImportDir`: the session's first effective
    workspace unless `Tctx.WorkspaceExplicit`, else runtime workspace, else `tui.import.noWorkspace`) →
    `Storage.ImportSessionFromJSONL`, then returns the session to switch to only when its role equals
    `rt.Primary` (`tui.import.done`), otherwise prints `tui.import.doneOtherRole` with the role and does
    not switch (`cmdImport` sets `a.current` when non-nil); `/copy` (`cmdCopy`) → `requireSession`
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
    `submit()` handles shell mode before the busy
    check and command parsing: a trimmed text starting with `\!` strips the backslash and continues as a
    normal message, `!` calls `submitShell`: when `a.running` it sets `tui.fs.busy` and keeps the editor
    text; an empty command pushes history `!`, clears the editor/suggest and adds an error block
    `tui.shell.usage`; otherwise it pushes history `!<cmd>`, clears, adds a `$ <cmd>` plain block, sets
    `a.running = true`/`runQueue = nil` and a cancelable context, and runs `shellRunnerFor()` in a goroutine
    reporting `turnResult{shell: &shellResult{command, text: formatShellResult(...), failed: err != nil &&
    trimmed output empty}}` on `a.done`; `finishTurn` dispatches `res.shell` to `finishShell`, which adds the
    result block (`blockToolResult`, or `blockError` when `failed`) and, when `a.current` exists, appends a
    user message `"$ "+command+"\n\n"+text` to the session's active branch via `Storage.AddMessage` and
    `reloadCurrent` (add error shown; a session is never created without one); Esc/Ctrl+C cancel the context
    via `cancelTurn` (the result still formats as a no-exit-code error). Double-Esc state: `lastIdleEsc`,
    `nowFn`/`now()` (test clock; defaults to `time.Now`) and `doubleEscWindow = 500ms`; `case term.KeyEsc`:
    popup visible → `sg.Reset()` + clear timestamp; `a.running` → clear timestamp + `cancelTurn()`; editor
    non-empty → clear timestamp and no-op; idle/empty → a second Esc with `now.Sub(lastIdleEsc) <=
    doubleEscWindow` clears the timestamp and calls `cmdTree()` (the `/tree` dialog; without a session
    `cmdTree` shows the no-session error), otherwise `lastIdleEsc = now` (so a later Esc after the window
    only restarts the countdown); dialogs handle Esc in their own path (returning early, never reaching this
    case). Queue/steer submission while a turn
    runs — see the keys section below; `updateSuggest()` calls `sg.UpdateAt(ed.Text(), ed.CursorOffset(), argCandidates,
    fileCandidates)`; `fileCandidates` roots: explicit runtime workspace (`Tctx.WorkspaceExplicit`) first, then
    the session's `EffectiveWorkspaces` (each root `filepath.Clean(strings.TrimSpace(d))`, empty/`"."` dropped,
    dedup exact + `EqualFold` on Windows); if there are no roots —
    `rt.Workspace`, and if that is empty — `rt.RootDir`; `filepath.WalkDir` skips `.git`/`node_modules` dirs
    (`EqualFold`), non-regular files (symlinks, junctions,
    etc.) and paths with whitespace or control runes (`hasSpaceOrControlRune`); root 0 label/apply is the relative forward-slash path, other roots use the
    absolute forward-slash path; `fileCandidateCap = 2000` files total; cache keyed by `strings.Join(dirs,
    "|")` with TTL `fileCandidateTTL = 3s`; result sorted case-insensitively by label; `applySuggest` sets
    `a.ed.SetText(sanitizeInput(text))` — an accepted candidate is sanitized (escape/control sequences
    stripped) and `SetText` moves the editor cursor to the end of the text).
  - stage 2b (done): modal dialogs are a separate overlay layer — centered, `min(terminal − 4, 72)` wide (min
    20), at most `terminal − 2` rows, drawn after the frame so the frame stays visible around them; all dialog
    lines are exactly frame-wide. While a dialog is open it captures all keyboard input (editor, suggestion
    popup and transcript scrolling are unavailable) and only one dialog can be open; Ctrl+C inside a dialog
    behaves as Esc. Commands on dialogs: `/help` (info), `/sessions` and `/use` without an argument (select;
    Enter switches the session like `/use`), `/knowledge [query]` (select → info with the note), `/projects`
    (select → info with details), `/new` with an active session (confirm), Ctrl+C on an empty editor (confirm
    exit; `Yes` leaves with `Leave()` and code 0).
  - commands (registry `commandSpecs` in `suggest.go`, 27 builtins: the list feeds the popup, `/help` and
    argument hints; static `tui.help` must list all registry commands — `TestStaticHelpListsAllCommands`):
    `/help`, `/new`, `/sessions [--workspace <dir>] [--project <name>] [--task <query>]`, `/use <id>`,
    `/resume` (fullscreen: session picker with use/rename/delete actions; line mode: session list + hint),
    `/knowledge [query]`, `/projects`, `/project [name|none]`, `/workspace [add|rm <dir>]`,
    `/favorite [add|rm <dir>]`, `/task <source> <ref> [title...]` (`none` detaches),
    `/compact [instructions]`, `/clone`, `/fork` (fullscreen only: select dialog over the session's user messages,
    copies the branch up to the chosen entry into a new session via `storage.ForkSession`; `/clone` uses
    `CloneSession`, both TUI modes), `/tree` (fullscreen: session tree dialog — see `/tree` above; line mode:
    prints `FormatSessionTree` + hint), `/settings`, `/model [provider/model]`,
    `/thinking [low|medium|high|off]`, `/login [provider]`, `/logout`, `/session`, `/name [title]`,
    `/export [path]`, `/import <path>` (import an ARES JSONL export; both TUI modes, switches the current
    session only for the primary role), `/copy` (last non-empty assistant message of the current session to
    the system clipboard; both TUI modes), `/hotkeys`, `/quit` (`exit` is an alias); events per role with live assistant streaming (`assistant_delta` appended to the streaming block,
    final `assistant_text` replaces it); usage summary after each turn; pure exported helpers `ParseCommand`,
    `FormatEvent`, `ColorEnabled`, `FormatUsageSummary`. Event texts are shared by both modes through `eventText`
    + `eventStyler`.
- `internal/interfaces/web/` — local web UI: `//go:embed static/*` (index.html, style.css, app.js; dark
  theme, responsive, no CDN, both en/ru dictionaries in JS, live assistant text appended from
  `assistant_delta` and replaced by the final `assistant_text`, DOM built with `textContent` only), JSON API
  (`/api/health`, `/api/sessions[...]`: `GET` supports
  `?workspace=&project=&task=&role=&q=` — `q` is trimmed/lowercased and matched as a case-insensitive
  substring over the session `title`/`id`/`project`/`task_id` and the linked task's
  `title`/`source_ref`/`source` (`TaskForSession`), applied after `SearchSessions`/`ListSessions` and the
  `role` filter, ANDed with the other filters, empty result `[]`; session objects carry `workspaces`/`project`;
  `POST /api/sessions`; `GET /api/sessions/:id` detail returns `task` plus `effective_workspaces`/
  `effective_projects`; `PATCH /api/sessions/:id` — `renameSession`: body `{title}`, 413 over 1 MB, 400 bad
  JSON (`web.error.badJSON`), 400 empty/whitespace title (`web.error.titleRequired`, EN/RU), 404 unknown
  session (`web.error.sessionNotFound`), trims + `security.Redact` + `maxTitleLen` 200 runes (trims after
  cutting), `Storage.RenameSession` updates only title/`updated_at` (messages/entries preserved), response
  `{session}`; `DELETE /api/sessions/:id` cascades subagent sessions; any other method on
  `/api/sessions/:id` → 405 with `Allow: GET, PATCH, DELETE`; `/api/sessions/:id/messages` SSE,
  `/api/knowledge[/:id]`, `/api/projects`, `/api/task?session_id=`; `/api/settings` (`GET`/`POST`; other
  methods → 405 `Allow: GET, POST`): concurrency scheme — `Server.settingsMu` (mutex) serializes writes and
  protects `activeTurns` plus short snapshots of mutable runtime fields
  (`runtimeSnapshot{cfg, primary, workspace, roleProvider, roleBaseURL, roleModel}`, where `role*` are
  resolved from `Roles.PrimaryRole()` with a `Config` fallback) via `settingsSnapshot()`/`snapshotLocked()`;
  the lock is not held during storage/FS work. Outside a turn, `rt.*` is read only via `settingsSnapshot()`:
  `GET /api/settings` and the `POST` response (`settingsResponse(snap)`), `/api/knowledge[/:id]`
  (`cfg.KnowledgeDir`), `createSession` (`snap.primary`/`snap.workspace`) and the `handleMessages` role check
  (`snap.primary`). `handleMessages` calls `beginTurn()`/`defer endTurn()` right after
  `acquireTurn(sessionID)` (a global active-turn counter; from then until return `PersistSettings` cannot
  start, so in-turn `rt.*` reads are safe); `GET` takes only a short snapshot (allowed during turns, no
  false 409); `POST` validates decode/fields/session first (400/413/404), then under `settingsMu` checks
  `activeTurns > 0` → 409 `web.error.busy`, runs `PersistSettings`, appends session entries (using
  `snapshotLocked()`), unlocks, then responds with `settingsResponse(s.settingsSnapshot())`.
  `settingsResponse(snap)`: `{provider, model, base_url (security.MaskURL), reasoning_effort, primary,
  preset_id, providers: [{id, name, api, base_url (MaskURL), default_model, needs_key, has_key
  (Provider.APIKey != ""; keys are never returned), models: [{id, desc}]}], models_error?}` — `preset_id` is
  `providers.MatchIn(list, snap.roleProvider, snap.roleBaseURL).ID` or `""` when unmatched; the picker list
  comes from `providers.Load(settingsDir)`, skipping `custom` and empty `BaseURL`; on a `Load` error it
  falls back to `providers.Presets()` and sets `models_error` (`web.error.modelsLoad` with masked/redacted
  error text).
  `updateSettings` (`POST`): body optional pointers `preset`/`provider`/`model`/`base_url`/
  `reasoning_effort` + `session_id`; at least one settings pointer is required (`web.error.noFields`);
  `preset` (trimmed) is looked up by `findSettingsPreset` in the `providers.Load` list (fallback `Presets`,
  case-insensitive `EqualFold`, skipping `custom` and empty `BaseURL`), unknown → 400 `web.error.preset`;
  `model` trimmed non-empty (`web.error.modelRequired`), `provider` trimmed/lowercased
  `openai`|`anthropic` (`web.error.provider`), `base_url` trimmed `""` deletes `ARES_BASE_URL` else valid
  http(s)+host (`validSettingsBaseURL`, trailing `/` stripped; `web.error.baseURL`), `reasoning_effort`
  trimmed/lowercased `low`|`medium`|`high` sets `ARES_REASONING_EFFORT` while `off`|`none`|`unset`|`""`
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
  `task`, `project`, `workspaces`; `.btn.danger` style for delete.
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
  `/api/sessions/:id`: `GET, PATCH, DELETE`; `/api/settings`: `GET, POST`); request body over 1 MB → 413. Session `title` is redacted and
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
  `scripts/build.ps1`) and health check (`--version`, `doctor --json`); `start` launches it as a separate
  process (new console window on Windows, `setsid` on Unix) and checks liveness; `rollback` stops the process
  and removes the trial binary (idempotent). State: `bin/ares-trial.json` (in `bin/`, gitignored), phases
  `built|running|failed|rolled_back`; a failed health check auto-rolls back; the production binary
  `bin/ares(.exe)` is never overwritten. CLI `ares trial status|build|start|rollback`, tool `self_trial`.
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
  (`CSI 27;mod;code~`, e.g. `27;2;13~` Shift+Enter), bracketed paste; Enter arrives as CR, LF is Ctrl+J).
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
  then push `x` and check `Pending`/next key).
- `internal/settings/` — SQLite settings store (`modernc.org/sqlite`, pure Go, no cgo): `Open(path)` creates/opens
  `<settings dir>/ares.db` (`config.SettingsDBPath(settingsDir) = <settingsDir>/ares.db`, `SettingsDBName =
  "ares.db"`; `ARES_HOME` overrides the settings dir; file created 0600, table
  `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`, `busy_timeout(5000)`), `Close`, `Path`,
  `Get`/`Set`/`SetMany` (transactional upsert)/`Delete`/`All`; empty keys rejected. Process env (`AI_API_KEY`,
  `ARES_*`) overrides stored settings; `ares.db` is the settings file to back up (`roles.json` stays a file,
  `data`/`knowledge` dirs unchanged).
- `internal/config/` — env + own `.env` parser (used for the one-time legacy import; never overrides existing
  env), settings DB loading `LoadSettings(settingsDir, rootDir)`: opens `<settingsDir>/ares.db`; while the DB
  has no rows, imports a legacy `.env` from rootDir then settingsDir once (settingsDir values win) and ignores
  `.env` afterwards; exports stored values into the process env without overriding it (process env > DB >
  imported legacy `.env`), files `.env` are left untouched. `ApplySettings` adopts legacy `.env`, `roles.json`,
  `data` from the repo root into the settings dir, then calls `LoadSettings` (`SettingsErr`). Global settings
  (provider, model, base URL, max tokens, reasoning effort, language, data/knowledge dirs, limits,
  context window / compaction reserve / compaction keep tokens with defaults 128000 / 16384 / 20000,
  `LLMRetries` from `ARES_LLM_RETRIES` via `nonNegativeInt` (default `DefaultLLMRetries` = 2; `0` disables;
  empty/invalid/negative → 2),
  `QueueMode` from `ARES_QUEUE_MODE` normalized by `NormalizeQueueMode`: `queue` (default) | `steer`,
  unknown → `queue`; `ToolExecution` from `ARES_TOOL_EXECUTION` normalized by `NormalizeToolExecution`:
  `parallel` (default) | `sequential`, unknown/empty → `parallel`;
  `SteeringMode`/`FollowUpMode` from `ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE` normalized by
  `NormalizeQueuePollMode`: `one-at-a-time` (default) | `all`, unknown/empty → `one-at-a-time`, constants
  `QueuePollOneAtATime`/`QueuePollAll`),
  ARES root and sources dir lookup. `SrcDir(env)` = `ARES_SRC_DIR` → `<settings dir>/src`
  (`ARES_HOME`/`~/.ares` + `/src`) → `.ares/src`. `ResolveRootDir(env)` order: walk up from cwd for `go.mod`
  with `module ares`; else walk up from the executable dir (binary in `bin/`); else the sources dir
  (`SrcDir`) when it is an ARES repository; else the absolute cwd. `FindRootDir()` =
  `ResolveRootDir(OSEnv())`; CLI/app/TUI/trial use it, so a binary outside the repository picks up the
  sources cloned into `~/.ares/src`.
- `internal/i18n/` — English (default) and Russian catalogs; `ARES_LANG` (`en` default | `ru`; unknown → `en`);
  `T(lang, key, args...)`. CLI/help/events/wizard/roles output/config-role validation/default role prompts
  are localized; tool descriptions and tool error texts are currently English/Russian only as written.
- `internal/setup/` — connection wizard and settings DB writer: reads existing values from the DB (fallback
  to legacy `.env` when the DB is empty) and writes `ARES_PROVIDER`, `ARES_BASE_URL`, `ARES_MODEL`,
  `ARES_LANG`, `AI_API_KEY` (and the `ARES_API_KEY` alias when present), `ARES_REASONING_EFFORT` into the DB,
  preserving unrelated stored keys; `.env` is no longer written/updated. Clearing the key (`--api-key ""` or
  `-` in the wizard) deletes both `AI_API_KEY` and `ARES_API_KEY` from the DB. `IsEmptySettings` is true when
  the DB has no rows and the legacy `.env` is missing/empty (size 0 or no KEY=VALUE pairs); `EnsureConfigured`
  imports a non-empty legacy `.env` into the empty DB. Interactive in a terminal, non-interactive otherwise
  (`ares setup --yes` / flags); `run` triggers the wizard on empty settings only in a terminal and otherwise
  fails with a hint to run `ares setup`.
- `internal/llm/` — provider-neutral client: OpenAI-compatible `/chat/completions` and Anthropic
  `/v1/messages` (x-api-key, anthropic-version 2023-06-01, system field, tools `{name, description, input_schema}`,
  content blocks text/tool_use/thinking, tool results as user `tool_result` blocks, thinking blocks with
  signature preserved via `Message.RawContent`, usage incl. cache fields; `max_tokens` from `ARES_MAX_TOKENS`).
  Streaming: `StreamDelta`/`StreamLike` and `Client.ChatStream` parse SSE (`text/event-stream`, `data:` lines,
  `[DONE]`; OpenAI `stream: true` text/tool-call deltas and final usage chunk; Anthropic `message_start`/
  `content_block_delta`/`message_stop` text deltas with thinking/signature and usage); a stream line is capped at
  8 MB; if a provider ignores `stream` and returns plain JSON it is parsed like `Chat` (nil `onDelta` safe).
  API key is optional (requests go without auth header when empty); 401/403 errors hint about `AI_API_KEY`.
  Reasoning effort: OpenAI body `reasoning_effort`, Anthropic `thinking {type:"enabled", budget_tokens}`
  (low 1024 / medium 4096 / high 8192; max_tokens is raised above the budget if needed); omitted when unset.
  Timeout: per-request timeout (including body read) comes from the resolved role (`llm_timeout`, seconds,
  default 120; `ARES_LLM_TIMEOUT` / `ARES_<ROLE>_LLM_TIMEOUT` / `roles.json`).
- `internal/providers/` — pure preset data for the TUI menu/pickers: order `deepseek`, `openai`, `anthropic`,
  `openrouter`, `google`, `groq`, `mistral`, `xai`, `ollama`, `lmstudio`, `custom` (`ID`, display `Name`, ARES
  `API` = `openai`|`anthropic`, `BaseURL`, `APIKey` — resolved `apiKey` from `models.json`, empty for
  built-ins, never shown in UI — `DefaultModel`, `Models` (`ModelInfo{ID, Desc}`), `NeedsKey`, `KeyHint`);
  `Presets()` returns a copy in order, `Find(id)` (case-insensitive), `Match`/`MatchIn(list, api, baseURL)`
  (case-insensitive, trailing `/` ignored, empty URL and `custom` never match), `ModelsFor`/
  `ModelsForIn(list, api, baseURL)`. `Load(settingsDir)` reads the optional `<settingsDir>/models.json`
  (`{"providers": {<id>: {name, api, baseUrl, apiKey, needsKey, keyHint, defaultModel, models: [{id, desc}]}}}`;
  empty/whitespace settingsDir or a missing file → `Presets()`; `{}` / empty `providers` / top-level `null`
  → `Presets()` (no error; `json.Unmarshal` of `null` yields the zero struct); invalid JSON syntax or a
  non-object top level, e.g. an array, → error; unknown JSON fields ignored): validation — id regex
  `^[a-z0-9][a-z0-9_-]{0,63}$`, `api` trimmed/lowercased
  only `openai`|`anthropic` (empty allowed: a new provider defaults to `openai`, a built-in override keeps
  its API), a new provider requires a non-empty `baseUrl`; invalid JSON/read error/bad id/bad api/missing
  baseUrl → error (no partial list). Same id as a built-in: only provided non-empty `name`/`api`/`baseUrl`/
  `apiKey`/`keyHint`/`defaultModel` override (empty keeps the built-in), `needsKey` (`*bool`) only when
  present, a non-empty `models` (trimmed ids, empty ids skipped, trimmed desc) replaces the built-in list,
  empty/missing keeps it. New ids are appended after the built-ins and before `custom` (sorted by id;
  `custom` always last; `name` defaults to id, `api` → `openai`, `needsKey` defaults to `true`, fields
  trimmed). `apiKey` is interpolated at load via `interpolateAPIKey`: `$NAME`/`${NAME}`
  (`[A-Za-z_][A-Za-z0-9_]*`) from the process env (`os.Getenv`; missing → empty), `$$` → literal `$`,
  malformed `${…}`/`$1`/lone `$` kept as-is. Lookup data only, not a live model catalog.
- `internal/roles/` — configurable roles: built-in defaults (tools, prompts, delegation), `roles.json`
  loading/merging/validation, per-role tool selection, default system prompts (EN primary, RU translation;
  custom `system_prompt` is never translated) + runtime context block.
- `internal/agent/` — `loop.go` (LLM↔tools loop, events, `MakeSessionTitle`, usage recording; uses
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
  ("parallel" default | "sequential", compared case-insensitively) or any tool in the batch with
  `Tool.ExecutionMode == "sequential"` forces the whole batch sequential; parallel `tool_result` events come
  in completion order while history/tool messages are pushed in assistant source order; `RunAgent`'s emit
  mutex serializes `OnEvent` calls of that run, and `AgentSystem` has a shared `eventMu`/`emitEvent` mutex
  serializing all `s.onEvent` calls (Run emit, delegate start/end, child runs); `AfterToolCall` runs after
  execution and can rewrite the result (redacted before events/messages), may be called concurrently in
  parallel mode (must be goroutine-safe); its `isError` argument is the heuristic `strings.HasPrefix(result,
  "Error:")` for executed calls (Registry.Execute encodes tool errors as `Error: ...` result strings) and
  the hook cannot change `isError`; hook panics are not recovered (tool panics are recovered by
  `Registry.Execute`); hooks: `ToolCallInfo{ID, Name, Arguments, Parsed}`,
  `BeforeToolCallFunc(ctx, call, tctx) (block bool, reason string, terminate bool)` — block turns the result
  into `Error: Blocked: <reason>` (or `Error: Blocked` when empty; reason redacted, isError=true),
  `AfterToolCallFunc(ctx, call, result, isError) (newResult string, terminate bool)`; `terminate` is a
  per-call hint OR-ed from `BeforeToolCall` (even when it does not block) and `AfterToolCall`, and when
  every finalized result in the non-empty batch has terminate=true the run ends right after the batch
  (`done` with `StopFinal`, no next LLM call); parse error/unknown tool skips hooks; blocked reasons and
  after-hook results are redacted; transient LLM retries and overflow recovery: `RunAgentOptions.MaxRetries`
  (0 = no retries; negative treated as 0), `RetryDelay` (base, default 500 ms when <= 0) and `RecoverOverflow`;
  `callLLM` retries a failed call only while no non-empty streaming text delta was emitted (`emitted`), ctx is
  not canceled, the error matches `isTransientLLMError` and `attempt < MaxRetries`; `isTransientLLMError` is a
  text heuristic (lowercased error contains `http 429`, `http 5`, `rate limit`, `too many requests`,
  `overloaded`, `temporarily`, `timeout`, `таймаут`, `connection reset`, `connection refused`, `unexpected eof`,
  `no such host`, or ends with `eof`; errors containing `context canceled`/`context deadline exceeded` are not
  transient — the llm client's per-request timeout text contains `таймаут`, so it is retried); before each
  retry emits `EventRetry` (`"retry"`, `AgentEvent.Attempt` = retry number 1-based, `Message` = redacted error)
  and waits `RetryDelay*2^(retry-1)` via `sleepWithContext` (doubling stops once the delay is >= 30 s, so a
  doubling step can overshoot, e.g. 16 s → 32 s; ctx cancel ends the wait and returns `ctx.Err()`); retries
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
  length finishes normally); `RecoverOverflow == nil` means no recovery; `length` with tool calls is NOT
  recovered (no synthetic failed tool results; normal `tool_calls` handling); detection is string-heuristic),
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
  `system.go` (`AgentSystem`, delegate, subagent sessions, dynamic max steps/provider/model per role; runs
  `maybeAutoCompact` before a turn; session-level overrides: `applySessionSettings(rc, sessionID)` reads
  `Storage.ActiveSessionSettings` (latest `model_change`/`thinking_level_change` on the active branch) and
  returns a copy of the role config with non-empty `provider`/`model`/`base_url` replaced (an empty field
  keeps the role's value) and `ReasoningEffort` replaced by the entry level (an empty level from
  `thinking_level_change` clears the role's reasoning effort); no entries or a storage error leave the config
  unchanged; `effectiveRoleConfig(role, sessionID)` = role config + overrides (used for usage records in
  compaction/branch summaries); `buildLLM(role, roleConfig)` builds the LLM client from a role config (factory
  hook or `llm.NewClient` with provider/effort/timeout/max tokens/http client); `llmFor(role)` cached base
  client, `llmForSession(role, sessionID)` = cached client when no override else `buildLLM` with the override
  — `Run` picks `runCfg`/client via `applySessionSettings` and passes the overridden provider/model/reasoning
  effort into `RunAgent` (usage records and events reflect the session override); all `s.onEvent` calls
  (Run emit, delegate `subagent_start`/`subagent_end`, child runs) go through the shared `eventMu` mutex
  (`emitEvent`), so the caller's `OnEvent` is serialized across runs; `AgentSystemOptions.
  BeforeToolCall`/`AfterToolCall`/`PrepareRequest`/`FinishTurn` are passed through to `RunAgent` (`ToolExecution`
  normalized from `s.Config` via `config.NormalizeToolExecution`; `SteeringMode`/`FollowUpMode` normalized
  from `s.Config` via `config.NormalizeQueuePollMode` on every run); `Run` passes `MaxRetries: s.Config.LLMRetries`
  and a `RecoverOverflow` callback that rejects an empty session id, runs
  `s.CompactSession(ctx, session.ID, overflowRecoveryInstructions(s.Config.Lang))` (localized RU/EN recovery
  instruction from `overflowRecoveryInstructions`) and returns `s.Storage.GetMessages(session.ID)`;
  the `delegate` tool is registered with
  `ExecutionMode: "sequential"` (forces its whole batch sequential); subagents have their own
  sessions and do not inherit the parent's override; `RunOptions.Ephemeral` (used by `run --no-session`):
  the session is in-memory with an empty ID (title from `opts.Title` or `MakeSessionTitle(input, 60)`,
  redacted, role set), no session lookup/creation, history stays empty (no `GetMessages`, no
  `maybeAutoCompact`), `OnMessage`/`OnUsage` are no-ops (no message/usage files), `ToolContext.SessionID`
  and `RunOutcome.SessionID` stay empty, `RecoverOverflow` rejects the empty session ID
  (`agent.recovery.noSession`); delegate child sessions are still created in storage with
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
  loop), `compaction.go` (`CompactSession`: manual/auto compaction — token
  estimate ≈1 token per 4 runes, keeps the last `CompactKeepTokens` tokens, summarizes older branch entries via
  the role's LLM (`llmForSession(role, sessionID)`, i.e. the session override applies; usage recorded with
  `effectiveRoleConfig`; RU/EN prompt, `instructions` supported, old context truncated; `compaction` entries as
  `[summary] …`, `branch_summary` entries as `[branch summary] …`), records usage best-effort,
  appends a compaction entry via `Storage.AddCompaction`; `maybeAutoCompact` triggers when estimated system
  prompt + history exceed `ContextWindow - CompactReserve` and at least two non-summary messages exist,
  compaction errors are ignored; `CompactionResult`),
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
- `internal/storage/` — file storage for sessions/projects/tasks (JSON/JSONL; settings use SQLite via `internal/settings`): `$ARES_DATA_DIR/sessions/<id>.json` (atomic tmp+rename,
  carries `leaf_id` = active branch tip, `leaf_cleared` (`Session.LeafCleared`: set by
  `SetSessionLeaf(sessionID, "")` so `currentLeafID`/`branchEntriesLocked` treat the branch as empty and the
  next message becomes a root; cleared by `AddMessage`/`AddBranchSummary`; legacy sessions with an empty
  `leaf_id` and no flag still fall back to the last entry) and `Session.Labels` map entryID→label, max 80
  runes, nil when empty; fork/clone copy labels of copied entries only), `<id>.jsonl` (`tree.go`: append O_APPEND, 16 MB scanner,
  broken lines skipped; each line is an envelope `{type:"message", id, parent_id, timestamp, message}`,
  `{type:"compaction", id, parent_id, timestamp, summary, first_kept_id, tokens_before}`,
  `{type:"branch_summary", id, parent_id, timestamp, summary, from_id}` (`Entry.FromID`),
  `{type:"model_change", id, parent_id, timestamp, provider, model, base_url}` (`Entry.Provider`/`Model`/`BaseURL`),
  `{type:"thinking_level_change", id, parent_id, timestamp, level}` (`Entry.Level`) or
  `{type:"session_info", id, parent_id, timestamp, name}` (`Entry.Name`; entry kinds `message`/`compaction`/
  `branch_summary`/`model_change`/`thinking_level_change`/`session_info`); the last three are branch nodes
  (chained by `id`/`parent_id`, copied by fork/clone) ignored by `projectBranch` (no LLM messages);
  `AddMessage` sets
  `parent_id = currentLeafID` and updates `leaf_id` (clearing `LeafCleared`); `LeafCleared` marks an explicitly
  cleared branch; an empty `leaf_id` on an envelope session is an empty branch (the next message becomes a
  root), while legacy-only sessions fall back to the last entry until cleared; bare `llm.Message` lines are read as legacy entries
  `legacy-<n>` chained by `parent_id`; unknown `type` lines ignored; `GetEntries` = file order, `GetBranchEntries`
  = active branch (walk from `leaf_id` or last entry up through `parent_id`, cycle guard, chronological),
  `GetMessages` projects the active branch with compactions and branch summaries: a compaction drops older
  messages and prepends a `user` message `CompactionSummaryPrefix + summary`, keeping entries from
  `first_kept_id` on; a `branch_summary` appends a `user` message `BranchSummaryPrefix + summary` (earlier
  messages are kept); originals stay in the file. `AddCompaction` validates the summary and that
  `first_kept_id` is on the active branch (empty → self); `SetSessionLeaf(sessionID, entryID)` switches the
  leaf (empty clears the branch; a non-empty entry is validated; unknown entry/session errors);
  `AddBranchSummary(sessionID, summary, fromID)` validates a non-empty summary, appends a `branch_summary`
  child of the current leaf and makes it the new leaf; `appendLeafEntryLocked(session, entries, entry)` is
  the shared helper (fresh id, `parent_id = currentLeafID`, timestamp, append JSONL, leaf = new entry,
  clears `LeafCleared`, updates `UpdatedAt`; the caller writes the session metadata);
  `AddModelChange(sessionID, provider, model, baseURL)` trims/lowercases the provider and allows only
  `openai`/`anthropic` (`storage.session.badProvider`), requires a non-empty model (`storage.session.modelRequired`),
  trims `base_url` (may be empty); `AddThinkingLevelChange(sessionID, level)` lowercases/trims and allows
  `low`/`medium`/`high` or empty (`storage.session.badThinkingLevel`; empty means unset);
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
  `import.go`: `ImportSessionFromJSONL(path)` reads an ARES JSONL export — the first non-blank line must be
  a header with `type:"session"` (`id`, `title`, `role`, `project`, `workspaces`, `created_at`; otherwise
  `storage.session.importHeader`; read errors `storage.session.importRead`), subsequent lines are parsed as
  `llm.Message`; broken lines and JSON lines with an empty/missing role (`null`, `{}`) are skipped, zero
  messages allowed; `id` is preserved when `validID` and no file exists for it — the collision check
  (`idTaken`) covers the session metadata plus orphan `<id>.jsonl`/`<id>.usage.jsonl` — otherwise a fresh
  `fsutil.RandomHex(16)` id; title trimmed (empty → `Новая сессия`) and cut to 200 runes; role trimmed,
  default `orchestrator`; `created_at` kept or now;
  workspaces trimmed, normalized lexically absolute (`normalizeLexicalPath`, no existence requirement),
  deduped via `sameProjectPath`; `project` kept only when it exists in `projects.json`
  (`getProjectLocked`), else cleared; messages become a chain of `message` envelope entries (fresh ids, leaf
  = last entry, `LeafCleared` false, no labels/usage copied); envelope serialization errors are localized
  (`storage.session.importEncode`), the JSONL is written atomically
  (`fsutil.WriteFileAtomic`) and the session metadata is written with `writeSessionLocked` (removing the
  JSONL if metadata write fails), `<id>.usage.jsonl`
  (LLM usage records),
  `$ARES_DATA_DIR/projects.json` (project registry), `$ARES_DATA_DIR/tasks/<id>.json` (tasks),
  `$ARES_DATA_DIR/favorites.json` (favorite dirs). `links.go`: session meta `workspaces`/`project`/`task_id`,
  `SetSessionWorkspaces`/`AddSessionWorkspace`/`RemoveSessionWorkspace` (returns
  `(*Session, removed bool, error)`), `SetSessionProject`,
  `SetSessionTask` and `SetSessionTrackerTask` (find-or-create task by `source` case-insensitive +
  `source_ref`; detach/relink removes the session from the previous task's `session_ids`, task stays),
  `EffectiveProjects`/`EffectiveWorkspaces` (explicit workspaces + linked project paths + task project paths,
  deduped), `SearchSessions(SessionFilter{Workspace, Project, Task})` (AND; workspace path match/containment,
  case-insensitive substrings for project names and task id/title/source/source_ref/description; sorted like
  the session list), and favorites `ListFavorites`/`AddFavorite`/`RemoveFavorite`. Cascading delete follows
  `parent_session_id` (also removes usage files).
- `internal/tools/` — `registry.go` (`Tool` incl. `ExecutionMode` — "parallel" default or "sequential" for
  the whole batch, `ToolContext{RootDir, DataDir, KnowledgeDir, Role,
  WorkspaceDir, WorkspaceDirs, WorkspaceExplicit, SessionID, SettingsDir}`, panic/error → `Error: ...`), `builtin/`: knowledge,
  self (`self_*` — all tools with `ExecutionMode: "sequential"`: self.go, evolution.go, trial.go; also
  `go_sdk` and `evolution_setup` in gosdk.go/evolution_setup.go — install side effects; `delegate` is
  registered sequential in `agent/system.go`), shell
  (`shell_exec`), workspace (`workspace_*`), usage (`usage_stats`), web (`web_fetch`),
  skills (`skill_read`: reads `SKILL.md` and lists bundled files, max ~64K runes). `WorkspaceDirs` are all
  allowed roots of the session: `workspace_*` and `shell_exec` guards accept relative paths from the default
  workspace and absolute paths inside any root (same `.git`/`.env*`/data-dir/symlink/junction protections).
  Shared path helpers in `builtin/self.go` (`RealpathOfNearestExisting` — component-wise symlink/junction
  resolution, `IsOutside`, `IsInsideDir`) are also used by the TUI `/export` guard.
- `internal/skills/` — Pi-style skills: recursive `SKILL.md` discovery in `<settingsDir>/skills` (user) and
  `<workspace>/.ares/skills` + `<workspace>/.agents/skills` (project; project overrides user by name,
  case-insensitive); symlinks/junctions and `.git`/`node_modules` skipped; frontmatter `name`/`description`
  (fallback: dir name and first body line); skills are advertised in the system prompt and loaded on demand
  via the `skill_read` built-in tool (all roles).
- `internal/prompttpl/` — prompt templates: direct `.md` files from `<settingsDir>/prompts` (user) and
  `<workspace>/.ares/prompts` (project; project overrides user by command name); file name must be
  `[a-z0-9_-]+`; optional frontmatter `description`/`argument-hint`; body available as a TUI slash command
  (builtins win) with `$1`.., `$@`, `$ARGUMENTS`, `${N:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}`
  substitution (`ParseArgs` quoting rules copied from pi semantics).
- `internal/knowledge/` — `<knowledgeDir>/<id>.md` with front matter (title/tags/created/updated);
  id slug `[a-z0-9_-]`, explicit id validated without re-slugifying; atomic write; mutex around store ops;
  case-insensitive search (all query words must match).
- `internal/selfupdate/` — git wrappers (60 s timeout), branch ops, push, process runner with timeout and
  process-tree kill.
- `internal/buildinfo/` — build provenance (Repository/Upstream/Version/Commit via ldflags `-X`;
  fallback: `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO` → buildinfo → git remotes; version → `git describe --tags --always` (release tags `v0.0.0.N`) → `dev`;
  commit → `git rev-parse --short HEAD`). `PromptLine(lang)` masks URL userinfo; `Info` fields stay raw for push.
- `internal/security/` — secret redaction (`AI_API_KEY`, `ARES_API_KEY`, `ARES_*_API_KEY`, length ≥ 4),
  `MaskURL`/`MaskURLs` (URL userinfo).
- `internal/fsutil/` — atomic write, random hex, truncation.
- `integrations/` — Go package: `registry.go` (`RegisterTool`, `RegisterPrompt`, `Tools`, `Prompts`, `ListTool`)
  and `README.md`. New integration = new `.go` file in this directory with `func init()`.
- `scripts/build.ps1`, `scripts/release.ps1`, `.github/workflows/release.yml` (tag-triggered release:
  tests, cross-platform build matrix, GitHub Release), `roles.example.json`, `changelog.md`, `readme.md`,
  `.env.example`, `.gitignore`.
- Rebuild (self-evolution) prerequisites: ARES sources in `~/.ares/src` (`ARES_SRC_DIR`) and a suitable Go SDK
  in `~/.ares/go` (version ≥ the `go` directive in `go.mod`). Setup: `ares doctor [--json]` (exit 1 on
  critical problems: missing/unsuitable Go SDK, missing git, invalid roles config; missing sources only add a
  hint), `ares setup-src [--dir <dir>]`, `ares setup-go [--version] [--dir] [--no-path] [--force] [--yes]`,
  tool `evolution_setup({action:"status"|"install", component?})` (status all roles; install
  orchestrator/worker/worker-very-smart — reviewer status only; `component` = `sources` | `sdk` | `all`) and
  tool `go_sdk({action:"status"|"install", version?})` (Go SDK only, same role split). Both install actions
  require explicit user consent — get it first. The runtime prompt block of all roles includes a rebuild
  readiness line (sources dir, Go SDK version/requirement, SDK install dir) plus, when not ready, the rule to
  check readiness via `evolution_setup` (status) on the first evolution request and to ask the user for
  permission to download what is missing (never download without consent).

## Roles and orchestration
Built-in default roles: `orchestrator`, `worker`, `reviewer`, `worker-very-smart`; role set, tools, prompts,
models and delegation are configured by `roles.json`. Integration (non-builtin) tools are available to all
roles; `delegate` is reserved. Default tool matrix:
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
- Lookup: `ARES_ROLES_FILE` (must exist; relative paths resolved from the ARES root) → `<root>/roles.json`
  → `$ARES_DATA_DIR/roles.json`. No file → built-in defaults. `roles.json` is gitignored (personal);
  example — `roles.example.json`.
- Schema: `primary` (default `orchestrator`; role for `ares run`, `--session` requires role == primary),
  `max_delegation_depth` (default 1), `replace_defaults` (default false), `roles.<name>`: `description`,
  `provider` (`openai` | `anthropic`), `model`, `base_url`, `api_key_env`, `reasoning_effort` (`low|medium|high`),
  `llm_timeout` (positive integer seconds; invalid in env/file → load error), `system_prompt`, `tools`,
  `can_delegate` (default false), `delegate_to`, `max_steps` (default `ARES_MAX_STEPS`).
- Merge: by default file roles merge with built-ins by name (only specified fields override); a new role must
  have `system_prompt` and `tools`; `replace_defaults: true` keeps only file roles and requires `primary`.
- `tools`: names of registered tools, validated after the tool list (including integrations) is built;
  unknown name → load error; `"*"` — all registered tools except `delegate`; `delegate` must not be listed
  (controlled by `can_delegate`). Integration tools remain available to all roles.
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

## TUI, web, doctor, Go SDK
- TUI (`ares`, `ares tui [--line] [--theme dark|light|mono]`): primary-role chat using the existing file
  storage and `app.PrepareRun` (first message of a new session creates a manual task, links it, auto-attaches
  projects by workspace). Commands `/help`, `/new`, `/sessions [--workspace <dir>] [--project <name>]
  [--task <query>]`, `/use <id>`, `/knowledge [query]`, `/projects`, `/project`, `/workspace`, `/favorite`,
  `/task`, `/compact [instructions]`, `/clone`, `/fork` (fullscreen only), `/settings`, `/model [provider/model]`,
  `/thinking [low|medium|high|off]`, `/login [provider]`, `/logout`, `/session`, `/name [title]`,
  `/export [path]`, `/hotkeys`, `/quit` (`exit` alias), plus prompt-template
  slash commands (`internal/prompttpl`: `<settingsDir>/prompts/*.md`
  and `<workspace>/.ares/prompts/*.md`, builtin commands win, shown in the suggestion popup and `/help`,
  available in both fullscreen and line modes; the template body is expanded with `$1`/`$@`/`${1:-default}`
  and sent as the turn prompt). Events are shown as they happen (assistant deltas in the fullscreen mode,
  final assistant text in both; tool/subagent/done/error) with truncation; LLM errors are shown and the TUI
  continues; usage summary after each turn. Line mode supports `/clone` and `/compact` (and answers `/fork`
  with a fullscreen-only notice); `/fork` needs the fullscreen message-selection dialog. Line-mode menu
  equivalents: `/model <arg>` / `/thinking <arg>` apply and persist via the same helpers (without an
  argument they print the current model/level; the role override warning is appended via
  `withRoleWarningText`) and record the change entry in the current session's active branch via
  `appendModelChangeEntry`/`appendThinkingChangeEntry` when a session is active, `/session`, `/name [title]`
  (same `sanitizeSessionTitle`; records `session_info` via `Storage.AddSessionInfo`), `/export [path]`
  (same real-path guard), `/hotkeys` print text; `/settings`, `/login`, `/logout` print the
  `tui.fullscreenOnly` hint (`/%s ...`).
  - Settings/models/providers menu (fullscreen, `menu.go`; details in the Layout bullet above): all mutations
    go through `app.Runtime.PersistSettings` — validated config/roles, env updated with rollback, SQLite DB
    written in one transaction, then `Config`/`Roles`/`Primary` reassigned (NewAgentSystem is built per turn
    from `rt`, the header reads `rt.Config`; TUI labels use the startup `lang`, so the language item says
    "restart to apply"). `/settings` list: provider connection, model, thinking, base URL, API key, language,
    LLM timeout, context window, compaction reserve/keep tokens (positive ints), queue mode. URL input in
    `/settings` and `/login` uses `validHTTPURL` (http/https scheme + non-empty host) and is shown masked;
    `a.addError` masks URLs (`security.MaskURLs`). Provider menus (`/model`, `/login`, settings model item)
    use `providerList()`/`loadProviderList` over built-in presets + `models.json`; a load error shows the
    localized `tui.providers.loadError` in the transcript and the menu falls back to built-in presets.
    `/model` args follow `resolveModelArg` on the loaded list (current provider model → `ARES_MODEL` only;
    `presetID/model` for a non-`custom` provider with a base URL → provider + base URL + model; empty rest →
    error; else `ARES_MODEL`; picker "custom…" uses `persistModelOnly`), a non-empty provider `Provider.APIKey`
    is persisted as `AI_API_KEY` with `ARES_API_KEY` deleted in the same transaction (`persistModelArg`/
    `persistModelPreset`); the picker generates rows only for providers with a non-empty `baseUrl` and not
    `custom` (a `models.json` override of `custom` with `models` yields no picker rows), and
    `persistModelPreset` refuses `custom`/empty `baseUrl` (`tui.login.baseInvalid`, nothing written); provider
    default model is marked "default" and prefills custom/free-form inputs.
    `/login` is over the loaded list: API key step skipped when
    `NeedsKey=false` (a non-empty provider `APIKey` is still applied in `finishLogin`), empty key input uses
    the provider `APIKey` if any (else unchanged), `-` deletes both aliases, a typed key wins; warning
    `tui.login.noKeyWarning` in the status when a required key is missing (and the provider has no `APIKey`).
    `/name`:
    `sanitizeSessionTitle` (redact + 200 runes, empty rejected) then `AddSessionInfo` (`session_info` entry +
    session `Title`). `/model`, `/thinking` and `/login` record a session entry after the global persist
    (`recordModelChange`/`recordModelChangeValues`/`recordThinkingChange`; `/model` records resolved
    primary-role provider/model/base URL, `/login` the wizard-applied values); a recording error is shown and
    does not roll back the global setting. `/session` shows "session model"/"session thinking" lines when
    `ActiveSessionSettings` reports overrides (URL masked via `displayURL`); `/tree` previews new entry kinds
    (`model_change`: `provider/model`, `thinking_level_change`: level or "(unset)", `session_info`: name; i18n
    keys `tui.tree.kind.modelChange`/`thinkingLevel`/`sessionInfo`, `tui.session.field.sessionModel`/`sessionThinking`).
    `/export`: real-path guard as described in
    the Layout bullet, default directory = first effective workspace unless the runtime workspace is explicit.
    `/hotkeys`: info dialog with `tui.help.keys` (now also lists dialog/input keys; the static `tui.help`
    catalog is checked against the command registry by `TestStaticHelpListsAllCommands`). Role override
    warnings (`roleOverrideWarning`) are appended to the statuses of `/model`, `/thinking`, `/login`, base URL
    and timeout in `/settings`, and to line-mode `/model`/`/thinking` output.
  - Mode selection: fullscreen when stdin and stdout are a real terminal and neither `--line` nor
    `ARES_TUI=line` is set (`ARES_TUI=full|auto` accepted); otherwise the line-based mode (pipes, files, NUL,
    tests). Line mode colors only on a real TTY without `NO_COLOR`.
  - Fullscreen mode: alt-screen + raw mode + bracketed paste, header (`АРЭС v<version> · provider/model ·
    workspace · session`), transcript viewport (PgUp/PgDn, follow-tail, prompt panel sticky to the bottom),
    slash-command suggestion popup above the editor (prefix + fuzzy subsequence, up to 8 rows with scroll,
    Enter/Tab accept — Enter with an open popup applies the suggestion instead of sending), argument hints
    (session ids for `/use` from storage, otherwise the command usage line), 6-line-max multiline editor
    (1..6 rows, inner scroll, horizontal shift, inverse cursor, visible height additionally capped by the
    terminal: `SetMaxRows(clamp(h−6, 1, 6))`), footer with key hints/command description and the last action
    status, spinner line while a turn runs. The terminal size is cached and polled at most every 400 ms
    (`term.Size` is a fork+exec of `stty` on Unix); when idle the ticker redraws only on a real resize.
  - Fullscreen keys: Enter send · Shift+Enter newline (Ctrl+J newline in terminals without enhanced key
    reporting, and legacy LF arrives as Ctrl+J; Alt+Enter is ignored — on Windows it opens the fullscreen
    terminal) · Ctrl+Enter (kitty CSI u `13;5u` or xterm modifyOtherKeys `27;5;13~`) toggles the submission
    mode `queue`/`steer` (at
    any time; used while a turn runs) and persists `ARES_QUEUE_MODE` to `ares.db` via `internal/settings` ·
    Tab complete · Esc close
    popup / cancel turn ·
    PgUp/PgDn scroll · Home/End, Left/Right/Up/Down (history when the cursor is on the first/last row and no
    popup is open), Ctrl+A/Ctrl+E start/end of text, Ctrl+U clear, Ctrl+K delete to line end, Ctrl+W delete
    word · Ctrl+L full redraw · Ctrl+C cancel the turn, else clear non-empty input, else confirm the exit ·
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
  - Input while a turn runs (fullscreen): input is not blocked once the agent turn starts (`runQueue` — an
    `agent.MessageQueue` — is non-nil; during `/compact` the turn has no queue and submit shows the busy
    status). `queue` mode (default) appends the text to `pendingQueue` (user block shown immediately) and
    `finishTurn` starts the next queued message as the next turn automatically (also after cancel, unless
    quitting); `steer` mode calls `runQueue.Steer(text)`. Built-in slash commands (`/quit`, `/new`,
    `/compact`, etc.) typed while a turn is running are not queued/steered as text: submit sets the busy
    status (`tui.fs.busy`) and leaves the input in the editor; prompt templates and ordinary text are queued
    or steered. On turn end `runQueue.Drain()` (steering then
    follow-up, FIFO) returns unprocessed messages into `pendingQueue` (their user blocks are not duplicated —
    `hasUserBlock`) so nothing is lost. The footer shows the localized mode label (`tui.queue.modeQueue` /
    `tui.queue.modeSteer`), queued count (`tui.queue.queued`) and the last status (`tui.queue.sentSteer`).
  - Dialog keys: select — printable runes filter (fuzzy over label/description, case-insensitive), Backspace,
    Ctrl+U clear filter, Up/Down, PgUp/PgDn, Home/End, Enter select (empty list → nothing), Esc cancel;
    confirm — Left/Right/Tab toggle, Enter confirm the selected button, Esc cancel, y/n (the Russian-layout
    keys for y/n work too); info — PgUp/PgDn/Up/Down/Home/End scroll, Enter/Esc close; input (`inputDialog`,
    used by `/settings` fields, `/login`, custom model id) — printable runes, bracketed paste cleaned by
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
    account for wide (2-column) runes: `cutAtoms`/`overlayFrameLine` keep the frame line width, the popup
    scroll marker replaces a wide atom with "marker + space".
- Web (`ares web`): static SPA from `embed` (no CDN), dark responsive theme, both en/ru dictionaries;
  sessions list/new/select with sidebar search (`#session-search`, 250 ms debounce → `GET /api/sessions?q=`)
  and session-row links (project, task id, workspaces count), chat with SSE events (Enter sends, Shift+Enter
  newline, input locked while a turn runs, autoscroll, errors shown), chat header with title/id/role, Rename
  (`window.prompt` → `PATCH /api/sessions/:id`) and Delete (`window.confirm` → `DELETE /api/sessions/:id`)
  actions, metadata line (linked task title/id + status, effective projects, effective workspaces), sidebar
  settings panel (`#toggle-settings`/`#settings-panel`: current provider/model/thinking, provider/model/
  thinking selects, custom model prompt, disabled while a turn runs, `models_error` shown), read-only
  Knowledge panel and Projects panel. API: `GET /api/health` (`{ok, lang}`), `GET/POST /api/sessions`
  (`GET` supports `?workspace=&project=&task=&role=&q=`; `q` is a case-insensitive substring over session
  title/id/project/task_id and linked task title/source_ref/source, ANDed, empty result `[]`; session objects
  carry `workspaces`/`project`), `GET/PATCH/DELETE /api/sessions/:id` (detail includes effective
  workspaces/projects and the task; PATCH `{title}` → `{session}`, trim, empty → 400
  `web.error.titleRequired`, bad JSON → 400, unknown → 404, >1 MB → 413, redact + 200 runes, only
  title/`updated_at` change; DELETE cascades subagents; wrong method → 405 `Allow: GET, PATCH, DELETE`),
  `POST /api/sessions/:id/messages`
  (SSE `data: <json>\n\n`, first message creates/links the manual task), `GET/POST /api/settings`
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
  `GET /api/projects`, `GET /api/task?session_id=`. Errors are JSON `{error}` with proper statuses, secrets
  redacted. Turns of one session are serialized (a global `activeTurns` counter makes settings writes and
  turns mutually exclusive); a client disconnect cancels the run context without
  crashing the server. Only the configured host is bound (default loopback), no auth — local interface.
- Doctor (`ares doctor [--json]`): `go_sdk` (`SDKStatus`: found/suitable/path/version/source/required/
  install_dir/sdk_dir/expected_binary), `sources` (dir/present/is_repo), git, config (masked base URL, key
  presence only, `settings_db` = path of the settings DB), roles (source/primary/validation), workspace,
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
  (`SetSessionTask(id, "")` / `sessions detach --task` / TUI `/task none`) or relinking to another task
  removes the session from the old task's `session_ids`; the task itself stays.
- **Session search**: `SearchSessions(SessionFilter{Workspace, Project, Task})` — all non-empty fields AND:
  workspace matches an effective workspace equal to or inside the given directory (lexical path containment);
  project is a case-insensitive substring of any effective project name; task is a case-insensitive
  substring of the linked task's id/title/source/source_ref/description; results sorted by `updated_at`
  desc, then id (like `ListSessions`). Surfaces: CLI `ares sessions list|show|attach|detach`
  (`sessions.go`; `--favorite <dir>` must already be in favorites; attach without flags is an error),
  TUI `/sessions [--workspace ...] [--project ...] [--task ...]`, `/project [name|none]`,
  `/workspace [add|rm <dir>]` (no arg/list shows explicit + effective; `rm` reports "removed" only when the
  path was actually attached), `/favorite [add|rm <dir>]`,
  `/task <source> <ref> [title...]` (`none` detaches) in both TUI modes (filter parser rejects missing values
  such as `--workspace --project`; session rows/dialog descriptions show project, task and effective
  workspaces), web
  `GET /api/sessions?workspace=&project=&task=&role=&q=` (`q` = case-insensitive substring over session
  title/id/project/`task_id` and linked task title/`source_ref`/`source`, ANDed) with session fields
  `workspaces`/`project` and session detail adding `effective_projects`/`effective_workspaces` + `task`;
  `PATCH /api/sessions/:id` renames the session title only (messages preserved).

## Self-update, evolution branches, push and merge
1. Only worker / worker-very-smart edit ARES code: `self_branch` → `self_write` → `self_checks` → `self_commit`.
   Green checks → commit; red → fix or `self_reset`. Never commit broken code.
2. Evolution goes only through an evolution branch named with a clear short feature name:
   `evolution/<short-feature-name>` (e.g. `evolution/tree-navigation`, `evolution/release-automation`).
   `self_branch create` requires `name` (missing → error); any name not starting with `evolution/` gets the
   `evolution/` prefix automatically (`short-feature` → `evolution/short-feature`, `foo/bar` →
   `evolution/foo/bar`, `evolution/x` unchanged), while `switch` uses exact branch names (there is no
   timestamp-hex default anymore). Direct commits to `main`/`master` for evolution are forbidden.
3. No task is done without explicit reviewer acceptance; reviewer never modifies files.
4. Finalization after explicit reviewer acceptance and green checks, only on explicit user request/consent:
   `self_push({target, branch: <evolution branch>})` → `self_merge({branch, push_target: <target>})`.
   `self_merge` runs `go build/vet/test` on `branch`, switches to `into` (default `main`, else `master`),
   runs `git merge --no-ff -m "merge: evolution branch <branch>"`; on conflict `git merge --abort` (main
   unchanged); on failed checks before merge it returns to the original branch (best effort); with
   `push_target` it pushes the target branch after merging; a push failure reports that the merge happened
   locally (no silent rollback).
5. `self_push({target, branch?})`: `target` = `distribution` (repo ARES was built from:
   buildinfo.Repository / `ARES_GITHUB_REPO` → origin fallback), `origin`, `owner/repo` (GitHub),
   full git URL / `git@`, `file://`, or existing local path (bare repo for tests). Requires a clean tree,
   no force, `GIT_TERMINAL_PROMPT=0`, 120 s timeout; URL userinfo is masked in output.
6. Write-protected: `.env*` (any basename starting with `.env`, e.g. `.env`/`.env.local`/`.envrc`), `.git`,
   `node_modules` (any segment), `data` as first segment, and the actual `dataDir`/`knowledgeDir`
   (reading is allowed). Path guards resolve the real path component-wise via `os.Readlink` (Windows
   `filepath.EvalSymlinks` does not resolve junctions), so symlinks/junctions escaping the root or pointing
   to protected dirs are denied; writes to existing symlink targets are denied; `self_write` is atomic
   (tmp+rename, creates parents). Guards cannot be disabled by config.
7. `self_checks`: `go build ./...` + `go vet ./...` + `go test ./...` in the root (finds `go` in PATH,
   `GOROOT`, `C:\Program Files\Go\bin\go.exe`), 5 min timeout per run, ~12 KB truncated output; missing Go →
   error with a hint.
8. `shell_exec({command, cwd?, timeout_ms?})`: Windows `powershell -NoProfile -NonInteractive -Command` with
   UTF-8 output encoding, otherwise `sh -c`; timeout kills the process tree; output truncated and redacted.
9. Trial run and rollback (`internal/trial`, `self_trial`, `ares trial status|build|start|rollback`): `build`
   compiles the trial binary `bin/ares-trial(.exe)` with provenance ldflags (as in `scripts/build.ps1`) and
   health-checks it (`--version`, `doctor --json`); `start` launches it as a separate process (new console
   window on Windows, `setsid` on Unix) and verifies liveness; `rollback` stops the process and removes the
   trial binary (idempotent). State lives in `bin/ares-trial.json` (in `bin/`, gitignored), phases
   `built|running|failed|rolled_back`; a failed health check auto-rolls back. The production binary
   `bin/ares(.exe)` is never overwritten. Tool `self_trial` (orchestrator/worker/worker-very-smart only, no
   `reviewer`).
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
  (so the latest `v0.0.0.N` tag on HEAD supplies it).
- Pushing a `v*` tag triggers `.github/workflows/release.yml` (tag push only):
  job `test` on ubuntu (`go build ./...`, `go vet ./...`, `go test -count=1 ./...`); job `build` (after
  `test`) with a matrix of windows/amd64, linux/amd64, darwin/amd64, darwin/arm64, `CGO_ENABLED=0`,
  `-trimpath` and ldflags Version/Commit/Repository (`GITHUB_REF_NAME`, short `GITHUB_SHA`,
  `GITHUB_REPOSITORY`), producing `dist/ares-<tag>-<goos>-<goarch>[.exe]`, uploaded as artifacts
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
  Version/Commit/Repository/Upstream (masked).
- `scripts/build.ps1` builds `bin/ares.exe` with `-s -w` and `-X` for buildinfo; Version comes from
  `git describe --tags --always` (release tags `v0.0.0.N` exist); non-GitHub remote → Repository empty,
  build succeeds.

## Integrations
A new integration is `integrations/<name>.go` (package `integrations`) with
`func init() { RegisterTool(...) }` and/or `RegisterPrompt(...)`; no core changes, stdlib only.
Contract and example — `integrations/README.md`. `RegisterTool` panics on an empty name or missing Execute;
duplicates are silently ignored (first registered wins; integration tools colliding with built-ins or
`delegate` are skipped). `self_checks` compiles the binary with new files; `integrations_list` shows
registered integration tools/prompts.

## Documentation and i18n rules
- `changelog.md` (RU + EN): every ARES change must add an entry; describe key changes in detail, minor ones briefly.
- `readme.md` (RU + EN, lowercase filename): keep it current with capabilities, commands, env vars, providers,
  roles, workspace, usage, web_fetch, self-update, etc.
- `AGENTS.md` is English only. Worker/very-smart update changelog.md/readme.md when changing behavior;
  orchestrator and reviewer verify they are updated.
- ARES user-facing strings and default prompts follow `ARES_LANG` (en default, ru translation): CLI,
  TUI, setup wizard, web UI dictionaries and web API errors, doctor, setup-go and role prompts. Tool
  descriptions/JSON schemas may stay English; tool error texts are partially localized (stage 3 candidate).

## Settings DB and environment (see `.env.example`)
Settings are stored in the SQLite DB `<settings dir>/ares.db` (`~/.ares/ares.db`; `ARES_HOME` overrides the
settings dir; `config.SettingsDBPath`), table `settings(key, value)`; `ares setup`/the wizard writes there;
the fullscreen TUI menu (`/settings`, `/login`, `/logout`, `/model`, `/thinking`) writes the same keys via
`app.Runtime.PersistSettings` (validated before any change; env rolled back on DB error) and applies them
live for roles without overrides (language after restart; the menu warns when the primary role keeps its own
`roles.json`/per-role env value); `ares.db` is the settings file
to back up. Process environment variables listed below override stored
settings; a legacy `.env` (settings dir, then repo root; settings dir wins) is imported once when the DB has
no rows and ignored afterwards; `roles.json` remains a file, `data`/`knowledge` dirs are unchanged.
`AI_API_KEY` (or `ARES_API_KEY`; optional — empty = no auth header), `ARES_PROVIDER` (`openai` default |
`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192),
`ARES_REASONING_EFFORT` (`low|medium|high`), `ARES_LLM_TIMEOUT` (seconds, default 120),
`ARES_LLM_RETRIES` (retries for transient LLM errors, default `DefaultLLMRetries` = 2; `0` disables;
non-negative int via `nonNegativeInt`, invalid/negative → 2),
`ARES_CONTEXT_WINDOW` (model context window, default 128000), `ARES_COMPACT_RESERVE` (tokens reserved
before auto-compaction, default 16384), `ARES_COMPACT_KEEP_TOKENS` (recent history kept on compaction,
default 20000; all three positive ints via `positiveInt`, invalid → default),
`ARES_LANG` (`en` default | `ru`),
`ARES_WORKER_MODEL` / `ARES_REVIEWER_MODEL` / `ARES_VERY_SMART_MODEL`,
`ARES_<ORCHESTRATOR|WORKER|REVIEWER|VERY_SMART>_PROVIDER` / `_MODEL` / `_BASE_URL` / `_API_KEY` / `_REASONING_EFFORT` / `_LLM_TIMEOUT`
(fallback to globals; custom roles use `ARES_<UPPER_NAME>_*`), `ARES_DATA_DIR` (`./data` from ARES root),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_WORKSPACE`, `ARES_MAX_STEPS` (25), `ARES_PORT` (5887),
`ARES_HOST` (127.0.0.1), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`.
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

## Tests
`*_test.go` with `testing`, no network (httptest/temp dirs; local git/go; the `internal/tools/builtin` helper
`newGoRepo` creates a test repo whose `.gitignore` ignores `example`): settings DB (`internal/settings`:
SQLite file/table creation, round-trip, empty-key rejection, persistence across reopen, concurrent access),
config/settings DB loading (legacy `.env` import once with settings-dir precedence, non-empty DB ignores
`.env`, process env overrides DB, missing files), language, i18n en/ru,
LLM client (OpenAI + Anthropic request/response mapping, tool loop, empty key, 401/403 hints, timeout on
hung body, fallback ids, usage incl. reasoning/cache; streaming OpenAI/Anthropic SSE text/tool-call/thinking/
usage deltas, plain-JSON fallback, HTTP error, timeout), storage (sessions/messages/cascade/broken lines/
large lines/usage; entry tree: message envelope round-trip, legacy bare-message compatibility, branch walk via
`leaf_id`/`parent_id`, compaction projection, fork/clone; `tree_nav_test.go`: `SetSessionLeaf` (prefix,
sibling, clear + new root, unknown entry/session), `TestSetSessionLeafClearsLegacySession` (legacy last-entry
fallback, `leaf_cleared` empty history, next message becomes a root, switch back to a legacy entry clears
the flag), `AddBranchSummary` (envelope/`from_id`, projection,
subsequent message, raw JSONL, fork/clone), entry labels (`SetEntryLabel`: trim, 80-rune limit, rename/update
keep labels, fork/clone copy only copied labels, no shared map, remove), `session_entries_test.go`
(`TestSessionSettingsEntriesRoundTrip`: trims/lowercases, envelopes, branch walk, projection ignores the new
kinds; `TestActiveSessionSettingsBranchLocalAndLatest`: latest on the active branch, branch-local, empty
level/empty fields; `TestSessionSettingsValidation`: bad provider/model/level/empty/201-rune name, unknown
session errors; `TestSessionSettingsForkClone`: clone/fork copy the entries and their labels),
`import_test.go` (`TestImportSessionFromJSONL`: header + `llm.Message` lines roundtrip, header `id`
preserved, title/role trimmed, `created_at` kept, workspaces normalized lexically and deduped, registered
`project` kept, chained entries with leaf = last, no labels; `TestImportSessionFromJSONLMetaRules`: taken id
→ fresh 32-hex id, 200-rune title cap, unknown project cleared, default role/title, invalid header id
(`../evil`) → fresh id, orphan `<id>.jsonl` → fresh id and the orphan file is left untouched;
`TestImportSessionFromJSONLZeroMessagesAndBrokenLine`: zero messages allowed, broken message lines and
`null`/`{}` lines (empty/missing role) skipped, chain/leaf intact; `TestImportSessionFromJSONLErrorsAndReimport`: missing
file, empty/invalid/bare-message/wrong-type/null/array headers → error and no sessions created, re-import
preserves the first id and gives the second a fresh one)), knowledge, self/workspace path guards (case, `..`, absolute paths, symlink/junction
escapes and protected-dir junctions, custom dataDir/knowledgeDir, `.env*` incl. `.envrc`), shell_exec,
redact/MaskURL, selfupdate (git wrappers, branches, push to bare/file://, merge with checks/conflict/abort/
push target), `self_branch` (`internal/tools/builtin/evolution_test.go`: `create` requires `name`, any name
not starting with `evolution/` gets the `evolution/` prefix, invalid/duplicate names and role restrictions,
switch with exact names),
buildinfo (fallback, masking), configurable roles (defaults, merge, custom role/primary,
replace_defaults, `"*"`, unknown tool, delegate_to incl. `[]`, max_delegation_depth 1/2, env priority,
api_key_env, relative ARES_ROLES_FILE, provider/reasoning validation, llm_timeout resolution/validation),
setup wizard (interactive fake
stdin/out, non-interactive, flags, DB write, unrelated stored keys preserved, key clearing of
`AI_API_KEY`/`ARES_API_KEY`, legacy `.env` import, language), CLI (`roles`, help, version masking,
`--workspace`, summary formatter), web_fetch, usage_stats, orchestration (delegate, clean context, default
matrix, models/providers, subagent errors, step limits, worker→reviewer→very-smart scenario, events,
sessions, secret masking), TUI (command parsing, event formatting, NO_COLOR, fake stdin/out run with fake
LLM, /new, /use, error resilience, ru localization; fullscreen stage 2a: width/wrap/truncate/pad with SGR,
theme palette mono/dark/light + truecolor, screen diff render/resize/invalidate, editor ops/history/render,
suggest filter/accept/usage hints, `@file` references (`suggest_files_test.go`: `TestSuggestFilesTokens` —
token start/end/middle/after-space/multiline, cursor out of range clamps, `user@host`/`a@b`/plain/nil
provider/no match do not open the popup; `TestSuggestFilesControlRunes` — candidates with spaces, tab, ESC/CSI,
C0/C1 control runes are filtered out; `TestSuggestFilesFilter` — prefix over subsequence, case-insensitive,
shorter first, middle-token replacement, 100-item limit; `TestSuggestFilesSlashPriority` — single-line `/…`
and `/use @ma` stay commands/args, multiline `/help\n@ma` opens files; `TestFileCandidates` — relative paths
from the first root, `.git`/`node_modules` (case-insensitive skip)/space paths skipped, cache + TTL, fallback runtime workspace,
multiple roots with absolute paths and dedup, a control-rune filename (non-Windows) excluded;
`TestApplySuggestSanitizesControlRunes` — `applySuggest` runs `sanitizeInput` on the accepted text (ESC
stripped); `TestEditorCursorOffset` — rune offset with `\n` rows, MoveUp/Home/MoveDown/End/Left in
multibyte/emoji text; `TestFullscreenFileRefs` — Enter/Tab apply without sending,
Esc closes, Up/Down move, middle-token replacement, second-line multiline token (Enter and Tab), email-like token ignored), `!command` shell mode
(`shell_bang_test.go`: `TestFormatShellResult` — trimmed output, empty-output EN/RU texts, `ExitError` code
line with output and only the exit-code line without output (EN/RU, no Russian err text), generic error →
`noExitCode` + err text, `context.Canceled` empty output → localized `canceled`/`отменено` (no raw
`context canceled`), secret redaction, 8000-rune truncation;
`TestFullscreenShellBang` — `!echo hi` runs the injected runner in the workspace, no LLM call, `$ echo hi`
and output in the transcript, user message `"$ echo hi\n\nhi"` in the session;
`TestFullscreenShellBangNoSession` — result block shown, no session created;
`TestFullscreenShellBangErrors` — non-zero output block, launch/timeout error → error block with localized
no-exit-code; `TestFullscreenShellBangBusyAndUsage` — `!` during a running turn keeps the editor and shows
the busy status, bare `!` → usage error without running; `TestFullscreenShellBangEscape` — `\!hello` sends
the literal `!hello` message to the LLM; `TestLineModeShellBang` — synchronous run, `$ echo hi` + output,
message stored; `TestLineModeShellBangNoSession` — no session created; `TestLineModeShellBangEscapeAndUsage`
— `\!hi` as a normal message and bare `!` usage error; `TestLineModeShellBangExitError` — empty-output
`ExitError` prints/stores only `exit code: 2` (no Russian); `TestFullscreenShellBangExitErrorLocale` —
`ExitError` with output keeps the EN exit-code line and output without Russian text;
`TestFullscreenShellBangCancel` — canceling a running `!` command gives an error block with localized
`canceled`, `exit code: none`, no raw `context canceled`, and the result is still appended to the session), double Esc
(`double_escape_test.go` with a `fakeClock` via `nowFn`: `TestDoubleEscOpensTreeDialog` — single Esc opens
nothing, second Esc within the window opens the "Session tree" dialog with the fixture entries, Esc closes
it and does not reopen, the next Esc only restarts the countdown; `TestDoubleEscOutsideWindow` — an Esc
after `doubleEscWindow` does not open but becomes the new timestamp, a fast third Esc opens, exactly at
the `<=` window boundary opens; `TestDoubleEscPopupResetsTimer` — Esc closing the popup clears the timer,
the next Esc only starts the countdown; `TestDoubleEscRunningTurnCancels` — Esc during a turn cancels it
and clears the timer, the next Esc starts the countdown; `TestDoubleEscNonEmptyEditorDoesNothing` — Esc
with a non-empty editor neither opens the tree nor changes the text; `TestDoubleEscNoSessionShowsError` —
double Esc without a session shows the "No active session" error and opens no dialog), external editor
(`external_editor_test.go`: `TestEditorCommandFromEnv` — `$VISUAL` wins with args, `$EDITOR` fallback,
whitespace falls back, both empty/whitespace → `errNoExternalEditor`; `TestEnvLookupCaseInsensitive` —
exact key then case-insensitive `EqualFold` over the env map (`editor` found for `EDITOR`), empty map falls
back to `os.Getenv`; `TestDefaultExternalEditorHookNoEditorKeepsTerminal` — with no `$VISUAL`/`$EDITOR` the
default hook returns `errNoExternalEditor` without `Leave`/`Enter` or an alt-screen-off sequence;
`TestExternalEditorHelperProcess` (appends to the temp file; optional 500 ms delay for the no-read test) +
`TestRunExternalEditorFakeEditor` — helper-process editor appends to the temp file and the edited content is
returned; `TestRunExternalEditorErrors` — missing editor, error includes the editor name and never the
message text; `TestFullscreenExternalEditor` — hook gets the current text, result replaces the editor text,
no LLM call, status `tui.editor.done` ("message updated from external editor"); `TestFullscreenExternalEditorMultilineAndSanitize` — multiline
preserved and ESC/CSI stripped; `TestFullscreenExternalEditorEmptyEditor` — empty editor starts empty and
is filled; `TestFullscreenExternalEditorErrors` — EN/RU `tui.editor.notConfigured` and `failed` error
blocks, editor text unchanged; `TestFullscreenExternalEditorNoReadWhileEditing` — during the real
Leave → helper editor → Enter round-trip `activeReads()` is 0 and no new reads start, the next key works
after return; `TestFullscreenExternalEditorBusyAndDialog` — busy status during a turn, open dialog
ignores Ctrl+G), term decoder demand tests (`decoder_demand_test.go`, `TestDecoderLoneEscThenInput`),
render blocks/markdown/spinner, app smoke on 100x30 memTerminal with
fakeLLM, Enter accepts a suggestion instead of sending, Ctrl+C cancels a turn and the app stays alive,
line mode on non-TTY; stage 2b: dialog select navigation/filter/scroll/accept/cancel/empty list, confirm
button toggle + y/n + Esc, info scroll/close, overlay centering/border/width/height incl. 30x10 with every
line exactly frame-wide, app-level /sessions pick, /use primary-only list, /help + Esc (typing never reaches
the editor), /projects info dialog, /knowledge note + empty search, /new confirm, Ctrl+C exit confirm n/y),
web (embed static, health, sessions CRUD/cascade, SSE
turn with delegate→worker→answer, task creation, API validation/404/405, path traversal, knowledge/projects/
task API, ru localization, real server on ephemeral port with graceful shutdown; `TestRenameSessionAPI` —
PATCH trims title, redacts secrets + 200-rune limit, preserves messages, bad JSON → 400, empty/whitespace
title → 400 `web.error.titleRequired` (EN/RU), unknown → 404 (localized), >1 MB → 413;
`TestSessionsSearchQuery` — `q` by title/ID/project/task fields case-insensitively, AND with `project`/`task`,
whitespace `q` ignored, no match → `[]`; `TestSettingsGetAPI` — provider/model/base_url masked/effort/primary,
`preset_id` empty for an unmatched base URL, picker list fields, no `custom`/empty base URL, `has_key` +
masked URL + no API key leak with `models.json`, invalid `models.json` → 200 + built-in presets +
`models_error` with redacted secret; `TestSettingsPresetID` — `preset_id` resolved via `MatchIn` over the
resolved primary-role provider/base URL (deepseek default URL, anthropic default URL without
`ARES_BASE_URL`, unmatched custom URL → `""`); `TestSettingsPostAPI` —
model-only persists only `ARES_MODEL`, provider+model+base_url (trim/lowercase, masked in reply, trailing `/`
stripped, URL credentials kept in DB), empty `base_url` deletes `ARES_BASE_URL` (response shows the default),
thinking `HIGH`/`off`/`none`/`unset`/`""`/invalid, validation 400 (`no settings fields` incl. `preset`-only
unknown/invalid checks: empty `preset`, `nope`, `custom` → `unknown provider preset`; `model is required`;
invalid provider/base URL/level; bad JSON) and 413, invalid requests persist nothing, preset cases (built-in
`preset: deepseek` sets provider/openai, base URL and `preset_id`, explicit `provider`/`base_url` win,
`models.json` preset keeps masked URL in reply and raw URL in DB with `apiKey` never persisted or leaked),
`omittedModelKeepsModel` (preset without `model` does not write `ARES_MODEL`; base_url-only with a session
and a role-level model writes the `model_change` entry with the resolved primary-role model), session entries
(`model_change` with resolved primary-role base URL, `thinking_level_change` incl. empty on `off`), unknown
`session_id` → 404 without writes; `TestSettingsBusyWhileTurnRuns` — POST during a turn → 409
`web.error.busy`, validation 400 still wins before busy, GET during a turn → 200, POST works after the turn;
`TestSettingsGetConcurrentWithPost` — parallel `GET /api/settings`, `POST /api/settings`, `GET
/api/knowledge` and `POST /api/sessions` all succeed (200/201, snapshot reads do not race the writer, no
false 409); `TestStaticHealthAndTraversal`
static checks — index.html ids `session-search`/`chat-actions`/`chat-meta`/`rename-session`/`delete-session`/
`chat-header-text`/`toggle-settings`/`settings-panel`/`settings-provider`/`settings-model`/
`settings-thinking`/`settings-current`, app.js `method: "PATCH"`, `?q=`, `window.prompt`/`window.confirm`,
`/api/settings`, `preset_id`, `payload.preset = provider.id`, `settingsProviderTouched`,
`state.settings.preset_id === ""`, `loadSettings`/`saveSettings`, en/ru DICT strings, no `innerHTML`;
`TestMethodNotAllowedAllowAndSecurityHeaders` — `/api/sessions/:id` `Allow: GET, PATCH, DELETE` on PUT/POST,
`/api/settings` `Allow: GET, POST` on PUT/DELETE),
SDK (detect, fake index
install, SHA256 mismatch, zip/tar-slip, version not found, Ensure already installed; default install dir
layout and `ARES_GO_SDK_DIR` detection, `go/../evil`, pre-existing junction, size limits, old install kept
on failure, missing/dir Go binary, PAX tar headers, PATH dedup/UTF-8 and PATH-failure message; Go version
requirement: `RequiredVersion` from go.mod, `RequiredVersionFor` falling back to the sources `go.mod`,
`VersionAtLeast`, prefix release selection, `DetectFor` with an old Go and with no Go, `DetectFor` preferring
a suitable standard candidate over an unsuitable Go in PATH, `Ensure` installing the required version when the
found Go is old), doctor (JSON critical failures incl. `go_sdk.suitable`/`required`/`sdk_dir`, `sources` and
`config.settings_db`, masked URL, `DetectFor(rootDir)` wiring and suitable/unsuitable Go logic, text without a
Go requirement and the Settings DB line),
setup-go and setup-src with a fake download server / local git repository, go_sdk and evolution_setup tool
status/role checks; config root (`SrcDir`, `ResolveRootDir` order incl. `~/.ares/src`), srcfetch (clone of a
local repository and idempotency, non-empty foreign dir, bad URL cleanup, existing empty dir, no leftovers
from the temp sibling dir, repository without `module ares`, `DistributionURL`, status of a missing dir),
evolve (`Check` inside/outside the repository, missing sources/SDK, requirement from the sources `go.mod`,
`PromptLine`, `Install` of sources, unknown component);
TUI `FormatEvent` en/ru; web title redaction/limit, rename PATCH and `q` search tests (`TestRenameSessionAPI`,
`TestSessionsSearchQuery`), settings API tests (`TestSettingsGetAPI`, `TestSettingsPresetID`,
`TestSettingsPostAPI`, `TestSettingsBusyWhileTurnRuns`, `TestSettingsGetConcurrentWithPost`), `Allow` on 405 (incl. `GET, PATCH,
DELETE` for `/api/sessions/:id` and `GET, POST` for `/api/settings`), 413, security
headers, default host, serialized parallel turns, canceled requests; app error localization from
`Env["ARES_LANG"]`; task status
tool (subagent/root task, validation, reviewer rejection, persistence, agent loop), configurable LLM timeout
resolved per role and applied by the client; prompt rules for headless UI checks, usage snapshot timing and
task status; skills discovery/`skill_read`, prompt template argument substitution, JSON event-stream mode
(`run --mode json`) and RPC mode (`prompt`/`abort`/`get_state`/`new_session`/`shutdown`; new RPC commands in
`cli/rpc_test.go`: `TestRPCSetModelAndThinkingLevel` — set_model model-only/provider/base_url (masked in
reply, trailing `/` stripped), empty `base_url` deletes `ARES_BASE_URL`, invalid model/provider/base_url
leave settings unchanged, `get_state.reasoning_effort`, set_thinking_level HIGH/off|none|unset|empty/invalid,
global-only without a session with `session_entry:false`, missing session on entry write → `success:false`
while the global setting stays persisted; `TestRPCSetModelProviderDefaultBaseURL` — `ARES_PROVIDER=anthropic`
without `ARES_BASE_URL` resolves `https://api.anthropic.com` in the reply and `model_change` entry, clearing
`base_url` keeps that default; `TestRPCSetModelRoleBaseURL` — `ARES_ORCHESTRATOR_BASE_URL` is used for the
reply and the `model_change` entry; `TestRPCSetModelAppliesToNextPrompt` — a new
AgentSystem per prompt picks up the new provider/base_url/model; `TestRPCNewCommandsBusyWhileStreaming` —
set_model/set_thinking_level/compact/clone/fork reply `busy`, get_state/get_messages allowed;
`TestRPCCompactMessagesCloneFork` — no-session errors, get_messages current/explicit/missing, compact result
fields + compaction entry, clone (` (clone)` suffix)/fork (` (fork)` suffix, branch up to entry) switch the
current session, unknown fork entry → localized `rpc.error.entryNotFound`, clone/fork on an empty session →
`rpc.error.emptySession`); run flags and ephemeral mode (`cli/modes_test.go`:
`TestRunContinueFlag` — error with no sessions, continues the latest primary-role session ignoring newer
other-role sessions, no new task, `--continue`+`--session` conflict; `TestRunNameAndForkFlags` — `--name`
session/task title, empty values errors, conflicts, `--fork` clone + new task + source unchanged,
`--fork`+`--name`, `--fork`+`--project` attaches the project to the clone task, `--fork` with a missing
`--task-file` fails without creating a clone, `--fork` on an empty primary session → `cli.error.emptySession`,
missing/other-role session errors, `--name "" --session` reports the conflict; `TestRunNoSessionEphemeral` —
JSON header with empty id/title/timestamp + events/done, text banner `-`/`-` without usage summary, no files
in the data dir, conflicts, empty `--task-file` → `cli.error.taskRequired`, non-empty `--task-file` runs;
`agent/system_ephemeral_test.go` `TestRunEphemeralNoStorageWrites` — empty outcome SessionID,
done event, no sessions/tasks/files under data;
TUI `session_settings_test.go` `TestRecordModelChangeUsesResolvedRoleBaseURL` / `TestLineModeModelChangeUsesResolvedRoleBaseURL` —
fullscreen and line-mode `/model` with `ARES_PROVIDER=anthropic` and no `ARES_BASE_URL` record
`https://api.anthropic.com` in `model_change`/`ActiveSessionSettings`);
streaming agent events (`assistant_delta` then `assistant_text` with redaction for a streaming LLM, tool calls
still executed, chat-only LLMs emit no deltas); compaction (`CompactSession` manual with instructions/keep
tokens, nothing-to-compact and LLM error, auto-compaction in `Run` when over the threshold, skipped with a
large window, config defaults/overrides for the three knobs); web SSE streaming of `assistant_delta` and
`app.js` handling; TUI `/fork`, `/clone`, `/compact` and live streaming; key decoding of kitty `CSI u` and
xterm modifyOtherKeys (Shift+Enter/Ctrl+Enter/Ctrl+J, modifiers, malformed sequences); config queue mode
(`ARES_QUEUE_MODE` normalization, default `queue`, invalid → `queue`); config tool execution
(`TestToolExecutionConfig`: `ARES_TOOL_EXECUTION` normalization, default `parallel`, invalid → `parallel`);
queue polling modes config (`TestQueuePollModesConfig`: `ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE`
normalization, default/empty/unknown → `one-at-a-time`);
LLM retries and recovery config (`TestLLMRetriesConfig`: `ARES_LLM_RETRIES` default/0/3/`-1`/`abc`/empty;
`TestLoadConfigDefaults` checks `DefaultLLMRetries`); transient LLM retries (`agent/retry_test.go`:
`TestRunAgentRetriesTransientError` — 2 retries, attempt numbering, redacted message, only successful usage,
`TestRunAgentNoRetryWhenMaxRetriesZero`, `TestRunAgentNonTransientErrorNoRetry` — HTTP 401,
`TestRunAgentRetriesExhausted` — 1+MaxRetries calls, final error event, `TestRunAgentStreamingNoRetryAfterDelta`,
`TestRunAgentStreamingRetryBeforeDelta`, `TestRunAgentRetryDelayCanceledByContext`); overflow/length recovery
(`agent/retry_test.go`: `TestRunAgentOverflowRecoveryReplacesHistory` — `[system]+replacement`, same step,
retry event redacted, `TestRunAgentOverflowRecoveryOnlyOnce`, `TestRunAgentRecoveryErrorReturnsOriginalError`,
`TestRunAgentLengthRecovery` — `length` retry event, Steps=2, `TestRunAgentLengthRecoveryOnlyOnce`,
`TestRunAgentLengthWithToolCallsNoRecovery`; `agent/system_recovery_test.go`:
`TestAgentSystemOverflowRecovery` — compaction entry, summary in retried request, retry event, usage,
`TestAgentSystemTransientRetry`, `TestAgentSystemTransientRetryDisabled`; `agent/agent_test.go`
`TestLLMTimeoutFromRoleConfig` sets `ARES_LLM_RETRIES=0`); retry event presentation
(`tui/format_retry_test.go`: `TestFormatEventRetry` en/ru `tui.eventRetry`; web
`TestStaticHealthAndTraversal` checks the `ev.type === "retry"` branch in `app.js`);
parallel tool execution (`agent/parallel_test.go`: parallel completion-order `tool_result` with source-order
history/`OnMessage` and serialized events, global sequential mode, per-tool sequential forcing the batch,
`BeforeToolCall` block with redacted reason/empty reason + terminate, `AfterToolCall` rewrite + redaction and
isError prefix heuristic, Before/After terminate OR rule, terminate-all early finish / mixed terminate
continues, parse error and unknown tool skip hooks);
`agent/system_hooks_test.go` (`TestAgentSystemToolHooksPassThrough`: `AgentSystemOptions` hooks and
`ToolExecution` from config reach a run; `TestAgentSystemSequentialToolExecution`: `Run` with sequential
`ToolExecution` through `AgentSystem`; `TestAgentSystemOnEventSerialized`: max one concurrent `OnEvent`
callback with a delegate + tool batch);
`agent/queue_modes_test.go` (`TestMessageQueueTakeOne`: `takeSteeringOne`/`takeFollowUpOne` FIFO one by one,
`Drain` still takes the rest; `TestRunAgentSteeringOneAtATime`, `TestRunAgentSteeringAllMode`,
`TestRunAgentSteeringUnknownModeIsOneAtATime`, `TestRunAgentFollowUpOneAtATime`, `TestRunAgentFollowUpAllMode`);
`agent/request_hooks_test.go` (`TestPrepareRequestCalledAndReplacesMessages`,
`TestPrepareRequestCalledAgainAfterOverflowRecovery`,
`TestPrepareRequestNotRepeatedAfterNilOverflowRecovery`, `TestPrepareRequestError`,
`TestPrepareRequestSeesInjectedSteering`, `TestFinishTurnEndOnFinalAnswer`, `TestFinishTurnEndOnToolCallTurn`,
`TestFinishTurnContinueOnFinalAnswerNoQueues`, `TestFinishTurnContinueWithToolCallsNoExtraRequest`,
`TestFinishTurnSummariesRedactedAndBlocked`, `TestFinishTurnError`, `TestFinishTurnSkippedOnChatError`,
`TestFinishTurnSkippedOnTerminatedBatch`);
`agent/system_hooks_modes_test.go` (`TestAgentSystemPrepareRequestAndFinishTurnHooks`: `PrepareRequest`/
`FinishTurn` pass-through from `AgentSystemOptions`; `TestAgentSystemQueueModesFromConfig`: steering/follow-up
`all`/default/invalid from config);
`agent.MessageQueue` basics and
active-turn queue injection (steering without tool calls, steer after tool calls, follow-up only when
finishing, redaction, whitespace/nil ignored, `MaxSteps` honored); fullscreen TUI newline keys
(Shift+Enter/Ctrl+J, Alt+Enter ignored), Ctrl+Enter mode toggle + persistence to `ares.db`, queue mode
auto-start of the next turn, steer mode injection into the running turn, queued user block shown once,
leftover drain on turn end; session tree navigation (`agent/branch_test.go`: `SwitchBranch` without/with
summarize, only abandoned-branch entries after the common ancestor summarized, RU/EN prompt,
descendant/nothing-to-summarize, LLM error/empty summary leave the session unchanged, invalid inputs,
same-leaf no-op, localized errors per `ARES_LANG`, `TestSwitchBranchLegacySessionSummarize` and
`TestSwitchBranchLegacySameLeafNoop` (legacy sessions take the last entry as the old leaf); `agent/compaction_test.go`: prompt carries `[branch summary]`
for branch summaries; `tui/tree_test.go`: fullscreen `/tree` no session/empty, DFS order + active markers +
cancel, switch/edit, `TestFullscreenTreeEditSanitizesEditor` (message text sanitized when loaded into the
editor), labels set/clear, summarize async + cancel, end-to-end, `FormatSessionTree`, timestamp sanitization
and 19-rune truncation, line-mode `/tree`); session-level overrides (`agent/system_session_test.go`:
`TestSessionModelOverrideUsesSessionConfig`, `TestSessionModelOverrideBranchLocal`,
`TestSessionModelOverrideThinkingUnset`, `TestSessionModelOverrideAnthropic` — the turn uses the session
provider/model/base URL/effort, branch switch changes the override, empty level clears the role's reasoning
effort, usage records reflect the override; `tui/session_settings_test.go`: `TestModelChangeEntries`,
`TestThinkingChangeEntries`, `TestLoginRecordsModelChange`, `TestNameSessionInfoEntry`,
`TestSessionInfoShowsSessionSettings` incl. masked URL, `TestTreeSessionEntryPreviews`,
`TestLineModeSessionEntries`); `tui/session_cmds_test.go`: `TestResumePickerUseAndCancel` (picker items
with role descriptions, action menu labels, use switches only primary-role sessions, cancel/Esc no-op),
`TestResumeRenameAndDelete` (rename redacts secrets + updates `a.current`, empty rejected, non-current
rename keeps `a.current`, delete confirm default No / `n`/Esc no-op, `y` cascades subagent sessions,
deleting the current session resets it), `TestImportCommand` (usage error, missing file, relative path
from workspace, absolute path, non-primary role imported but not switched, effective-workspace default
path), `TestCopyCommand` (no session, last non-empty assistant message copied, no assistant message error,
clipboard error without message text), `TestLineModeResumeImportCopy` (line-mode `/copy`, `/import`,
`/resume` output + clipboard calls), `TestFullscreenResumeDialog` (end-to-end fullscreen picker, sorted
sessions, use, Esc, `/copy` without messages); new i18n keys `tui.dlg.resume.*`, `tui.resume.action.*`,
`tui.resume.rename.prompt`/`delete.question`/`deleted`/`lineHint`, `tui.cmd.resume/import/copy.desc`,
`tui.import.usage`/`noWorkspace`/`done`/`doneOtherRole`, `tui.copy.noSession`/`empty`/`done`/`noUtility`/`failed`,
`storage.session.importHeader`/`importRead`/`importEncode`; `term/isatty_test.go` (`IsTerminal(/dev/null)`/nil/closed = false);
session links/workspaces (`storage` links: favorites add/remove/list/idempotency/
corruption, session workspaces add/remove/set incl. removed flag, project/task/tracker links incl. reuse,
detach/relink removing the session from the old task's `session_ids` while keeping the task,
`EffectiveProjects`/`EffectiveWorkspaces`, `SearchSessions` workspace containment/project/task/AND/
sorting), `PrepareRun`/web `POST /api/sessions`/RPC `new_session` persisting the initial workspace (and not
touching existing sessions), multi-root
tool guards (`workspace_*`/`shell_exec` with `WorkspaceDirs`, absolute path in another root, empty fallback),
agent effective workspaces (explicit override first + stored roots; stored win without override)/prompt
line/subagent inheritance, CLI `sessions`/`favorites`, TUI `/project`/
`/workspace`/`/favorite`/`/task`/filtered `/sessions`, web search/detail fields;
providers package (`Presets` order/uniqueness/completeness incl. `google`/`groq`/`mistral`/`xai` before
`ollama`/`lmstudio`/`custom`, `Find`, `Match` normalization and rejection of unknown/empty/`custom`,
`ModelsFor`, defaults matching ARES defaults; `load_test.go`: `TestNewPresetsSanity`,
`TestLoadMissingFileEqualsPresets`, `TestLoadInvalidJSON`, `TestLoadInvalidProviderID`,
`TestLoadInvalidAPI`, `TestLoadNewProviderMissingBaseURL`, `TestLoadEmptyProvidersIsBuiltins`,
`TestLoadOverridesBuiltin` (non-empty overrides/empty keeps built-in, `needsKey` only when present, non-empty
`models` replaces, override keeps preset count), `TestLoadNewProvidersSortedBeforeCustom` (sorted before
`custom`, defaults, `MatchIn`/`ModelsForIn` on the loaded list), `TestLoadAPIKeyInterpolation`
(`$NAME`/`${NAME}`/`$$`/missing env/malformed), `TestLoadReturnsFreshCopy`), TUI
`providers_config_test.go` (`TestModelPickerCustomProviderFromModelsJSON` — picker items/descriptions,
`AI_API_KEY` persisted + `ARES_API_KEY` deleted, `model_change` recorded, `/model preset/model` arg too;
`TestLoginCustomProviderAPIKey` — empty input uses provider key, `-` clears both aliases, typed key wins;
`TestModelsJSONOverrideBuiltinBaseURL` — overridden built-in base URL in picker, empty key writes no
`AI_API_KEY`; `TestInvalidModelsJSONShowsErrorAndFallsBack` — localized error in fullscreen and line mode,
built-in presets still work; `TestResolveModelArgWithLoadedList` — rules (a)/(b), empty rest error, fallback
after baseUrl error), `app.Runtime.PersistSettings` (DB +
env update/delete, Config/Roles reload, LLM factory kept, nil `Env`, merged custom `r.Env`, empty
`SettingsDir` rejected, invalid roles leave no partial state, env rollback on DB error, update wins over
delete in the same call), TUI `inputDialog` (typing/editing/cursor, Enter/Esc/Ctrl+C, masked display, paste
cleaning, narrow width), TUI menu flows (`menu_test.go`: `/model` picker/args/custom/cancel,
`TestModelArgResolution` — current-preset model with a slash vs `presetID/model` vs `custom/foo` vs
`deepseek/` error vs picker "custom…", `TestDefaultModelMarkersAndPrefill`, `/thinking` picker and args
incl. invalid, `/login` wizard deepseek + custom + key clear + unknown provider + base URL cancel,
`TestLoginOllamaSkipsKeyAndNoKeyWarning` incl. host-less `https://` rejection,
`TestURLValidationMaskingAndAddError`, `TestLoginBaseURLMaskedDisplayAndRestore`, `/logout` confirm,
`/settings` queue/timeout and language/context/base URL/API key items with DB persistence,
`TestNameRedactionAndLimit`, `/session`, `/export` HTML/JSONL/path guards + effective default workspace +
ancestor `.env-backups` allowed + dataDir protected + symlink/junction escapes (`TestExportSymlinkGuards`),
`TestRoleOverrideWarning`, `/hotkeys`, line-mode menu commands, fullscreen `/model` end-to-end), agent
context files (`context_test.go`: single/multiple workspaces order and headers, missing/empty/dir/symlink
skipped, per-file truncation and total cap, total cap counts headers and markers, a small later file still
fits after an unfit large one, integration prompts preserved), static `tui.help` lists every registry
command (`TestStaticHelpListsAllCommands`).
