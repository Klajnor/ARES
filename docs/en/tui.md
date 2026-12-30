# TUI (fullscreen and line modes)

Navigation: [Documentation index](../README.md) · [CLI and RPC](cli-rpc.md) · [Web UI](web.md) · [Configuration](config.md) · [Sessions](sessions.md) · [Self-update](evolution.md)

- **TUI**: `ares` (or `ares tui [--workspace <dir>] [--project <name>]... [--line]
  [--theme dark|light|mono] [--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]`) — two modes:
  a pi-style fullscreen UI on a real terminal and the line-based
  chat as a fallback for pipes/files and with `--line`/`ARES_TUI=line`; primary role, events per
  role/delegation/tool, live assistant output from `assistant_delta` in the fullscreen mode (line mode
  prints the final reply), usage summary after each turn (tokens, cache, LLM time, tool time, cost when
  returned, models), 14 built-in commands (`/help`, `/sessions`,
  `/session`, `/detail`, `/tree`, `/project`, `/workspace`, `/knowledge`, `/model`, `/thinking`, `/agent`, `/evolution`,
  `/settings`, `/quit`): `/detail` (fullscreen: info dialog with the full session usage snapshot; works
  while the session is busy/running and while an `ask_user` answer is pending; also `Alt+D`; line mode
  prints the same text), `/sessions [--workspace <dir>] [--project <name>] [--task <query>] | <id> | new | import <path>`
  (list/search sessions: fullscreen picker with a first `＋ New session…` row in the unfiltered list →
  action menu Use session / Rename… / Delete / Cancel, Delete asks confirmation with default No and
  cascades subagent sessions; line mode prints the list with filters; `/sessions <id>` switches — only a
  single bare non-`--` token is a session id, only a primary-capable session (its saved role exists with
  mode `primary` or `all`, e.g. `orchestrator_smart` or legacy `orchestrator`) can be used/switched and it
  runs under its own saved role, the fullscreen transcript is reloaded; a multi-word argument
  without `--` is parsed as a filter and invalid filter syntax is a filter parse error; `/sessions new`
  starts a new session — fullscreen asks confirmation with an active session, clears the transcript and
  starts a fresh active session, line mode creates and prints it; `/sessions import <path>` imports a
  session from an ARES JSONL export or an external Pi JSONL / OpenCode SQLite session (see
  [sessions.md](sessions.md), "External sessions"), bare `import` prints the usage), `/session
  [details|name|project|workspace|task|clone|fork|compact|export|copy]` (session details and management:
  without an argument in fullscreen — the management menu Details, Rename…, Projects…, Add
  workspace…, Remove workspace…, Link tracker task…, Clone, Fork…, Compact, Export, Copy last answer,
  Close; in line mode — the current session details and the usage hint; subcommands in both modes:
  `name [title]`, `project [list | <name> | rm <name> | none]`, `workspace add|rm <name|dir>`, `task
  <source> <ref> [title...]|none`,
  `clone`, `fork`, `compact [instructions]`, `export [path]`, `copy`; `/session project` adds a project to
  the session (several projects are allowed; `rm <name>` removes one, `none` detaches all; in fullscreen no
  argument opens the toggle picker, and the session menu's "Projects…" opens the same picker), `/session
  workspace add|rm` attaches/detaches a named workspace or a raw directory; `/session fork` opens the
  message-picker in fullscreen and prints a fullscreen-only hint in line mode), `/tree` (fullscreen:
  session tree dialog — switch the active branch, edit a message, switch with a summary of the abandoned
  branch, labels; line mode: prints the tree with a hint), `/project [list | <name> | rm <name> | none]`
  (without an argument in fullscreen — a toggle picker over active projects plus linked archived ones:
  `[x]`/`[ ] name` with a VCS/paths description and an `(archived)` suffix, selecting toggles the link and
  reopens the picker, plus "Detach all" and "Close" rows; the empty hint points to `/settings`; line mode
  prints the `[x]`/`[ ]` list and the usage; `list` shows the linked/effective project info; `<name>` adds a
  project, `rm <name>` removes one, `none`/`-` detaches all; archived projects are hidden from the picker
  unless already linked and cannot be newly linked), `/workspace [list | add <name|dir> | rm <name|dir>] |
  favorite add|rm|list` (without an argument in fullscreen — a toggle picker over named workspaces (active
  plus linked archived, `[x]`/`[ ] name` with the path and an `(archived)` suffix) with "Add directory…"
  (opens the folder browser to pick a folder), "Detach all", "Details" and "Close" rows; `list`/details
  show explicit session directories, linked
  workspace names, effective workspaces and favorites (info dialog in fullscreen, text in line mode);
  `add <name|dir>` links a registry workspace by name (if it exists) or attaches a raw directory;
  `rm <name|dir>` detaches a linked named workspace or a raw directory; `favorite add|rm|list` manages
  favorite directories and needs no active session), `/knowledge [query]`, `/model [provider/model]`,
  `/thinking [minimal|low|medium|high|xhigh|max|off]`, `/agent [list | <name>]` (fullscreen: no argument
  or `Shift+Tab` opens the agent dialog — session agent picker plus per-agent model/effort editor; line
  mode: prints the agent list / switches the session agent — see the "/agent" section below),
  `/evolution` (start an evolution session for ARES itself: in a release creates a new primary session
  titled "ARES evolution" and switches to it; in a trial build opens the recorded evolution session — see
  the "/evolution" section below), `/settings`
  (fullscreen settings menu: "Providers" — Connect/List/Models, "Agents" — per-agent model/effort
  settings, "Default model" — global default model and reasoning effort picker, "Fallback" — per-agent fallback model chain,
  "Projects" and "Workspaces" registry managers, limits, language, permissions; line mode
  prints a hint), `/quit` (`exit`
  alias; Ctrl+C/Ctrl+D) — details in the "Settings, models and provider connect" section below (session
  picker/management and import are described in [sessions.md](sessions.md)). The old commands `/new`,
  `/import`, `/use`, `/resume`, `/name`, `/task`, `/clone`, `/fork`, `/compact`, `/export`, `/copy`,
  `/projects`, `/favorite`, `/login`, `/logout`, `/hotkeys` were moved: typing one prints the localized
  hint `/%s was moved: use %s` pointing at the new command (see the table below); the moved names are also
  reserved, so prompt templates cannot shadow the hint;
  when a session is active, `/model`, `/thinking` and the `/settings` Providers → Connect flow also
  record a model/thinking change entry in the session's active branch and `/session name` records
  `session_info` (see "Session-level model and thinking");
  `/session clone`, `/session fork` and `/sessions import` switch to the new session;
  `/settings` works in the fullscreen mode only (line mode prints a hint);
  `--resume` opens the `/sessions` picker immediately at startup (fullscreen: the picker dialog before the
  first draw, with no sessions — the same empty picker; choosing a row opens the actions menu and the
  startup session is created only if "Use session" was not chosen — after cancelling the picker or the
  actions menu a fresh active session is created; line mode prints the session list and hint before
  the startup session is created); `--tools <list>`
  restricts the primary role's tools, `--session-dir <dir>` overrides the sessions directory and
  `--models <list>` overrides `ARES_SCOPED_MODELS` (limits the offered model lists, see
  [cli-rpc.md](cli-rpc.md), "Extra flags" and [config.md](config.md), "Scoped model lists");
  `/model` and `/thinking` with an argument, `/session` subcommands, `/sessions new`, `/sessions import`,
  `/help` and `/tree` work in both modes (in line mode as text; `/tree` prints the tree and a hint about
  the fullscreen TUI; `/session fork` in line mode prints a fullscreen-only hint), and
  `/model`/`/thinking` without an argument print the current value in
  line mode; while a turn runs, input stays available
  in `queue` mode (messages are queued and started automatically as the next turns) or `steer` mode (sent to
  the running agent turn), Ctrl+Enter toggles the mode; colors only on a real TTY without
  `NO_COLOR`; the first message of a new session creates a manual task. In the fullscreen TUI the agent
  can ask you a question (`ask_user`) — see "Agent questions (`ask_user`)" below; line mode has no
  question UI (the tool returns an error). Keys, flags and environment
  variables of the fullscreen mode are described in the "Fullscreen TUI (pi-style)" section below.
- **Startup update offer**: both TUI modes check for a newer ARES release from GitHub on startup (disabled
  with `ARES_UPDATE_CHECK=0`/`false`/`off`/`no`; skipped for dev/unparseable versions, no known repository,
  no newer matching platform asset, or a fresh skip); details and limits in [evolution.md](evolution.md),
  "Self-update from GitHub releases". Fullscreen: the check runs in the background (10 s timeout) after the
  first frame — the TUI opens and accepts input immediately; when a newer release is found a confirm dialog
  "Update available" appears (safe default No) as soon as no other dialog is open and no turn/update is
  running (otherwise it waits and is shown after the dialog closes / turn finishes): Yes
  downloads/verifies/replaces the binary asynchronously with the status "downloading update:" and locked
  input (Esc/Ctrl+C cancels; 5 min timeout), then "ARES updated to <latest>. Restart ARES."; No/decline
  remembers the tag as skipped and shows "update skipped". Line mode: a synchronous check (5 s timeout);
  with an interactive terminal a `y/N` prompt (`y`/`yes`/`д`/`да`); decline → "update skipped", accept →
  synchronous install and result text; with a non-terminal stdin (pipes) only a one-line notice
  "ARES <latest> is available (current <current>) - run 'ares update'" is printed, without consuming
  input. The new version runs after ARES is restarted.

### Fullscreen TUI (pi-style)
Enabled automatically on a real terminal (alt-screen, raw mode, hidden cursor, bracketed paste); pipes, files
and tests keep the line-based mode.
- **Mode and theme**: `--line` or `ARES_TUI=line` selects the line-based mode, `ARES_TUI=full|auto` allows the
  fullscreen one (unknown values are treated as `auto`); `--theme dark|light|mono` or `ARES_THEME` (`dark` by
  default), a non-empty `NO_COLOR` forces `mono`; truecolor when `COLORTERM` contains `truecolor`/`24bit`,
  otherwise the 256-color palette.
- **Startup banner and hint**: on startup the transcript begins with a non-persistent ASCII logo block
  (`ARES`, 32×6 block letters, accent color, tagline + version; on terminals narrower than 32 columns a
  compact `ARES` line is shown) — it lives only in the UI transcript and is never written to Storage. The
  footer status shows the localized hint `Press F1 or Alt+7 for key help · /help — commands` (not
  overwritten if a status is already set); line mode prints the same logo, tagline and a `/help` hint line
  after the welcome banner.
- **Screen**: header (`ARES v0.0.0.23 · provider/model · workspace · session`; the model/provider are the
  effective model of the current session's selected agent — including a session-level `/model` override;
  the provider is the role's `ProviderID` when set, else the preset id
  resolved by the api/base URL pair, e.g. `deepseek/deepseek-flash`, and the API type `openai`/`anthropic`
  when the endpoint matches no preset; the header updates on `/agent`/`Shift+Tab`/session switch; the
  version is normalized:
  an empty version (untagged build) shows `dev`, a leading digit gets a `v` prefix, an existing `v`/`V` is
  kept as-is so there is no double `v`; RU template uses `АРЭС`), scrollable transcript,
  suggestion popup, editor frame with the `› ` prompt, a context usage line (last usage record of the active
  session: `Context: 71 912 / 128 000 (56%) · cache 71 552 · free 56 088`, EN/RU; persisted usage, survives a
  restart and refreshes after each agent step; the window is the cached provider model window (no network
  requests), else the explicit `ARES_CONTEXT_WINDOW`, else the model window from the model catalog (built-in
  provider presets and the `context` field in `models.json`, no network), else 128000 (with
  `ARES_MODEL_CONTEXT_DETECT=0` the provider is not polled, but `ARES_CONTEXT_WINDOW` and the catalog still
  apply); hidden with
  `ARES_STATUS_CONTEXT=0`/`false`/`off`/`no` or `/settings` → "Context line"); a subagent status line
  (`subagents: worker: <task> · explore: <task>`, RU `субагенты: …`) sits above the footer while the current
  turn has running subagents (at most 4 entries, then `+N more` / RU `ещё +N`, each description cut to 40
  runes; hidden when there are no running subagents); footer with the selected agent (`agent: <name>`, RU
  `агент: <имя>`), session activity badges, the last action status and the short key hint
  `Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode` (RU `Enter отправить · Shift+Enter новая
  строка · Ctrl+Enter очередь/steer`; the selected command description replaces the hint while a
  suggestion popup is open; the remaining shortcuts are listed in F1/`/help` and below); frames are written
  as a synchronized update (`ESC[?2026h/l`), only changed rows are redrawn,
  a full redraw happens on resize and on Ctrl+L. The window size is polled at most every 400 ms (on Unix
  that is a fork+exec of `stty`), and on a short terminal the editor and the suggestion popup shrink so the
  frame fits the window height: the most compact frame is 6 rows (header, a transcript row, the editor frame
  with its two borders and an input row, and the footer; the context line is shown when enabled on windows of
  7 rows or more; the subagent status line is shown above the footer only while subagents run and only when the
  frame fits with it — window height 7 rows or more, 8 with the context line — taking one more row and shrinking
  the transcript and the editor limit `h−6−ctxH−subH`), so a window of 6 rows or more always fits, while a
  lower window clips the frame; on a shorter window the footer stays visible without the subagent line.
- **Slash-command suggestions**: typing `/` opens the popup (prefix filter + fuzzy subsequence, up to 8 rows);
  Up/Down select, Esc closes. Enter on a highlighted command that has no required argument — `/help`,
  `/sessions`, `/session`, `/detail`, `/tree`, `/project`, `/workspace`, `/knowledge`, `/model`, `/thinking`,
  `/agent`, `/evolution`, `/settings` — executes it immediately (its dialog/menu/info opens with no second Enter; the editor is
  cleared and history gets the command without a trailing space); while a turn or other operation is
  running such an immediate command shows the busy status and keeps the input (the same as a typed
  built-in command); `/sessions` and `/detail` are still executed and the active work continues in the background. Popup Enter
  runs the command with no arguments: many immediate commands accept optional arguments (`/model gpt-4o`,
  `/thinking high`, `/sessions <id>` ...) — type those manually or Tab-complete the command first, then add
  the argument and press Enter; optional arguments are not applied via popup Enter. Tab only completes the
  command text into the editor (then Enter runs it). `/quit` (exit/side effect) as well as prompt templates
  insert `/cmd ` so you can review/type arguments (a second Enter runs the command); this prevents an
  accidental short prefix (`/q`) from quitting. The moved commands are not in the popup: typing one prints
  a hint with its new form. Argument popups (`/sessions <prefix>`, `/knowledge`) and the `@file` popup are
  unchanged: Enter accepts the suggestion into the editor; `/sessions` argument suggestions are suppressed
  for an empty argument, flags (`--…`) and the `new`/`import` subcommands, so Enter runs the subcommand
  instead of inserting the first session.
  `/sessions <id>` suggests primary-capable sessions as `id — title` with a description (role · updated ·
  links), `/knowledge` suggests notes
  as `id — title` with tags/updated (when a note has no tags the description starts with the updated date, no
  leading separator); suggestions appear only after a non-empty prefix is typed — an empty argument shows no
  popup (so `/sessions ` + Enter opens the picker); the argument popup filters over both value and label,
  applies `/command value ` (trailing space), and hides once the typed argument exactly matches a candidate
  (trimmed, case-insensitive) so Enter then runs the command; the footer shows the selected command description.
- **Session lifecycle**: an active session is created automatically on TUI start in both modes (localized
  default title "New session"; the initial workspace is linked; the header shows its id), so `/session`
  (all subcommands: `name`, `project`, `workspace`, `task`, `clone`, `fork`, `compact`, `export`, `copy`),
  `/sessions <id>`, `/tree`, `/project` and `/workspace` work before the first message. The first message
  auto-titles this auto-created session from the first task title unless `/session name` or an explicit
  session switch happened before (`/session name` clears the auto-title flag in both modes). With
  `--resume` the startup session is deferred: fullscreen creates it only unless "Use
  session" is chosen (picking a row opens the actions menu; cancelling the picker or the actions menu
  creates a fresh active session, choosing Use session switches with no extra "New session"); in line mode the `--resume` session list is printed
  before a new active session is created, and the created session is printed right after it (`session: <id>
  - <title>` line). `ARES_OPEN_SESSION=<id>` at TUI startup (both fullscreen and line modes) opens the given
  session if it exists and is primary-capable (`IsPrimaryRole`): it becomes the current session, its
  transcript is loaded in fullscreen, no extra empty session is created, `autoTitle=false`; in line mode the
  greeting and the `--resume` list show it as the current session. An invalid/foreign/subagent-only id
  silently falls back to normal startup (fresh active session or `--resume`). This is used by smooth restart
  to preserve the session (see [evolution.md](evolution.md)). `/sessions new` asks
  confirmation in fullscreen with an active session, clears the transcript and starts a fresh active session
  (`new session: <id> — <title>`); line mode creates a fresh active session and prints it. Empty
  `/session clone`/`/session fork` checks count MESSAGE entries only (`/session name`/`/model`/`/thinking`
  metadata entries on an otherwise empty session do not count) and show the localized "nothing to
  clone/fork: the session has no messages yet" message (no raw storage error; `/session fork` is
  fullscreen-only). After switching sessions (`/sessions <id>`, the `/sessions` picker → Use session,
  `/session fork`, `/session clone`, `/sessions import`) the fullscreen transcript shows the session's live
  background state if one is kept in memory, otherwise it is rebuilt from the session's stored messages
  (user/assistant/tool blocks) and the next message goes to that session; background turns keep running
  (see "Parallel sessions" below).
  `/sessions` without an argument opens a picker whose first row is `＋ New session…` (runs `/sessions
  new`: confirm with an active session, then a fresh active session); a filtered picker has no New row.
  Rows are 3-line cards: line 1 — optional `? `/`● ` marker + title + ` · ` local last-activity time
  `YYYY-MM-DD HH:MM`; line 2 — links `project: …` / `workspace: …` / `paths: …` / `task: …` joined by ` · `
  (or `—` when there are none); line 3 — `id: <id> · <role>` plus the `running` / `waiting for answer` word
  suffixes. Ordering is like the session switcher: waiting for an answer (`? ` prefix + `waiting for answer`
  suffix), then running (`● ` prefix + `running` suffix), then the rest, each group by `UpdatedAt` desc
  (tie by id); `/sessions <id>` argument suggestions keep the one-line `id — title` form with the same order
  and markers. The filter searches the card lines too (session id, links, paths, title). Choosing a session
  opens the actions menu (Use session / Rename… / Delete / Cancel). `Ctrl+E` in the picker opens the
  "Session data" menu for the selected session: Rename… (title input), Projects… (toggle list `[x]`/`[ ]` of
  active and linked archived projects), Workspaces… (toggle list of named workspaces), Back; changes are
  saved to storage, the list reopens with fresh data, and metadata edits are allowed while the session is
  running (active or in another process). The picker hint is `type filter · Enter actions · Ctrl+E data ·
  Esc` (the search-mode hint mentions Ctrl+E too); the New row is one line and has no Ctrl+E action.
- **Parallel sessions (background turns, fullscreen)**: each session has its own runtime keyed by session
  id (blocks/streaming state, running turn or operation with its goroutine/context/cancel, message queue
  and pending queue); several sessions can run turns at the same time. Line mode stays sequential (one
  turn at a time) and its Ctrl+C/SIGTERM cancel only the current turn's context, saving the partial text
  answer. Switching sessions (`/sessions <id>`, the `/sessions` picker → Use session,
  `/sessions new`, `/sessions import <path>`, `/session fork`, `/session clone`, `/evolution`, `--resume`
  and `ARES_OPEN_SESSION` at startup) saves the live state of the session being left and never stops its
  turn: a background turn's events (assistant deltas/text, tool starts/results, errors) accumulate in that
  session's runtime, and switching back shows the live/streamed transcript and continues it. The active
  screen, status and usage are not affected by background events or completions. If the active session is
  idle while a background session runs, submitting a message starts a turn in the active session
  immediately (no busy/queue); if the active session itself runs, input is queued/steered for the active
  session only (unless it waits for an `ask_user` answer — see "Agent questions" below). `/sessions`
  (picker or direct switch) and `/detail` (usage snapshot from the usage file on disk) are allowed while any active run/operation is in
  progress — agent turn, `!` shell command, async update, branch switch or `/session compact` — and that
  work continues in the background; other built-in slash commands still show the "a turn is running"
  status while the active session is busy. Background completion keeps its results in that session: error blocks (an
  active turn cancelled via Esc/Ctrl+C shows the cancel notice and background turns are not affected), the
  usage summary block, queue drain (leftover queued messages start the next turns for that session in the
  background), auto-title updates the stored session title, and shell `!`/compact/update/branch-switch
  results go to their own session; the post-turn trial restart offer is shown only after an active turn
  completes. A completed background runtime stays in memory until the session is viewed; idle session
  state is dropped when leaving it and the transcript is reloaded from storage next time. The footer shows
  a `● N running` badge (RU `● N в работе`), with a spinner while the active session is idle and any
  session is running, and a `? M waiting` badge (RU `? M в ожидании`) when M sessions wait for an
  `ask_user` answer; badges are joined with ` · ` and disappear at 0. The `/sessions` picker and the `Alt+S`
  switcher show 3-line session cards (title + local last-activity time; project/workspace/paths/task links
  or `—`; `id: <id> · <role>`); running sessions get a `● ` prefix and the `running`/`выполняется` word at
  the end of line 3, sessions waiting for an answer get a `? ` prefix and `waiting for answer`/`ждёт ответа`
  there (the waiting marker takes precedence over the running marker). Ctrl+C/Esc cancel only the active turn (background turns keep
  running); `/quit` (allowed while the active session is idle; busy while the active session runs, as
  before), Ctrl+D and EOF cancel all turns when exiting. Limitations: Ctrl+C cancels the active session
  only; `-race` is not run on Windows (no cgo).
- **Activity of other processes (fullscreen)**: running sessions and `ask_user` waits of other ARES
  processes sharing the same data directory are visible too. The footer `● N running` / `? M waiting`
  badges add live foreign marks (different processes; a locally active (running/waiting) session is counted once, own-pid
  marks such as subagents are not counted), and the `/sessions` picker, `Alt+S` switcher and `/sessions
  <id>` suggestions use the same waiting → running → recent order and `? `/`● ` markers. While idle the
  TUI polls the sidecar files about once a second and redraws when they change (no keypress needed).
  Submitting a message or prompt template to a session that another process is running does not start a
  turn: the status shows "Session is running in another process (pid N)" (RU «Сессия выполняется в другом
  процессе (pid N)») and the editor text stays untouched so it can be sent later or the session switched
  via `/sessions`; an expired mark (TTL 12 s) does not block. Local running state still drives queues,
  cancel and the spinner.
- **Agent questions (`ask_user`, fullscreen)**: the `ask_user({question, options?})` tool (`question` —
  string, required; optional `options` — array of `{label, description?}` suggested answers, `label`
  required, at most 20; `ExecutionMode: "sequential"`) is available to primary agents that have it — built-in
  `orchestrator_smart`, `orchestrator`, `build`, `plan` (`worker`, `reviewer`, `worker-very-smart`, `explore`
  do not have it; `plan`'s read-only guard does not block it); the agent waits for the answer, receives it as
  the `ask_user` tool result and continues the same turn. When an agent calls `ask_user`, a question
  block `? Agent asks: <question>` (RU `? Агент спрашивает: …`) is added to that session's transcript;
  for the active session the status hint "Waiting for your answer — type it and press Enter" (RU «Жду
  ответа — введите ответ и нажмите Enter») is shown and a best-effort terminal bell (`\a`) rings; for a
  background session the question does not touch the active transcript or status; the footer shows `? M
  waiting` (RU `? M в ожидании`) and `/sessions` marks waiting sessions with a `? ` label prefix and the
  `waiting for answer` (`ждёт ответа`) suffix in the card's third line (takes precedence over the `● `
  running marker); a
  turn has at most one pending question at a time, and the same turn may call `ask_user` several times
  in a row — the answer channel lives for the whole turn (cleared only on turn finish/cancel/quit), so
  each later question shows its own block and hint again. Answering: while the active session waits, any
  non-empty input is sent as the answer — pushed to input history, editor/popup cleared, a user block
  with the answer shown and the status cleared; the agent gets the answer as the `ask_user` tool result
  in the same turn (no new turn, no `PrepareRun`/queue/steer, no task created; the answer is persisted
  only as the tool result). Only `/sessions` (picker or direct switch) and `/detail` (read-only usage
  snapshot) execute among built-in slash
  commands while the active session waits — `/sessions` may switch away, keeping the question in the waiting
  session's runtime, `/detail` keeps the question untouched; all other built-in commands (`/help`, `/agent`, `/evolution`, `/session` incl.
  compact, `/tree`, `/model`, `/thinking`, `/settings`, `/quit`, etc.) show the busy status
  (`tui.fs.busy`), keep the input in the editor and leave the question active. Any other non-empty
  non-builtin input — including `!` shell commands, prompt templates and non-builtin `/...` — is sent
  literally as the answer text (not executed or expanded); queue/steer modes are bypassed (the answer
  never goes to the agent's steering/follow-up queue or `pendingQueue`). Switching/background: the question state (question text, answer channel) is kept in the
  session runtime — switching away and back restores the question block and the answer hint; a
  background waiting session waits until you switch to it and answer (its question stays in its
  transcript), answering affects only the active session; two waiting sessions show `? 2`; after an
  answer/finish the count and markers decrease/disappear. Ctrl+C/Esc cancel only the active turn (a
  waiting question on it is cleared; background waiting sessions are unaffected); while awaiting an
  answer `/quit` is busy like the other built-ins (use Ctrl+D or EOF to exit, or `/quit` once the active
  session is idle), and Ctrl+D/EOF cancel all turns and unblock waiting `ask_user` callbacks (no hang; no
  answer means no continuation call). The next queued turn of a background session resets the question
  state.
  Options (`options` non-empty): the question block lists them as `1) label — description`; for the
  active session a select dialog opens (title = question text; items = the options with their
  descriptions and, last, `✎ Custom answer…` / RU «✎ Свой ответ…»; type to filter, `↑`/`↓`, Enter). Keys
  (hint `Enter — pick · Ctrl+E — add details · Esc — type your own answer`): Enter on an option answers
  its `label` immediately (same answer path as free input: user block, channel, status cleared);
  Enter on `✎ Custom answer…` closes the dialog and leaves free typing in the editor; Esc closes the
  dialog, leaves free typing and does not reopen the dialog for this question; `Ctrl+E` on an option
  opens an input dialog prefilled with the option's `label` (cursor at the end) — edit/append and Enter
  sends that text as the answer, Esc (or an empty input) returns to the select dialog with the same
  selection (`Ctrl+E` on `✎ Custom answer…` does nothing). A question with options for a background
  session stores them in its runtime without opening a dialog; switching to that session opens the
  dialog (unless the dialog was already dismissed with Esc). A question without options keeps the plain
  flow above (no dialog). Example tool call: `{"question":"Apply the change?","options":[{"label":"Yes",
  "description":"apply the patch"},{"label":"No"}]}`. Limitations: options are shown in the select dialog
  and numbered in the transcript; the dialog is not available in line mode.
  Outside the interactive fullscreen TUI — line mode, `ares run`, RPC, web and subagents — there is no
  interactive user: `ask_user` returns the error "no interactive user is available in this run; ask the
  question in your final reply instead" (RU «в этом запуске нет интерактивного пользователя; задайте
  вопрос в финальном ответе»), and the agent continues/asks the question in its final reply. Custom
  agents get `ask_user` only if listed in their `tools`. Limitation: line mode has no question UI.
- **Read-only `explore` subagent and parallel subagent blocks**: the built-in `explore` agent is a `subagent`
  (mode `subagent`, not primary-capable), so it does not appear in `/agent` primary pickers or `Shift+Tab`
  switching — only the primary agents do. `orchestrator_smart` can issue several `delegate` calls to
  `explore` in one response: independent read-only `explore` delegations run in parallel (up to 4 at a time)
  and their subagent blocks/events arrive through the TUI event channel in the main loop (background turns
  and the active turn both keep working; history order follows the original tool call order). Mixed batches
  with writing subagents (`worker`) or a globally sequential `ARES_TOOL_EXECUTION=sequential` stay sequential.
  While the active turn has running subagents, a separate status line above the footer lists them
  (`subagents: worker: <task> · explore: <task>`; see "Screen" above) — it is driven by the
  `subagent_start`/`subagent_end` events and is kept per session (a background session keeps its own list in
  its runtime and shows it when switched back to).
- **Session switcher (`Alt+S`, fullscreen)**: `Alt+S` (decoded from `ESC s`, listed in `/help` keys)
  opens the session switcher; it is ignored inside dialogs and works while the
  active turn runs or waits for an `ask_user` answer — switching goes through the normal session switch
  and preserves background turns and pending questions. The list shows primary-capable sessions only,
  ordered: sessions waiting for an answer first (`? ` prefix, `waiting for answer` word in line 3; waiting
  wins over running), then running non-waiting (`● `), then the rest; within each group by activity
  descending (`UpdatedAt` desc, tie by id); the items are the same 3-line session cards as in the
  `/sessions` picker (title + time; links or `—`; `id: <id> · <role>`), and the current session gets
  `current` (RU «текущая») at the end of line 3. Scope: by default the current project/folder of the active session — if the active
  session has effective projects, sessions sharing any project name (case-insensitive); otherwise the
  folder: roots = the active session's effective workspaces or the runtime workspace
  (`--workspace`/`ARES_WORKSPACE`) as fallback, including sessions whose effective workspaces intersect
  the roots (equal, nested or containing; case-insensitive on Windows; a sibling sharing only a name
  prefix such as `root` vs `rootbar` is not matched); the current session is included only if it
  matches the scope (it is always present in the "all" scope); with no projects and no roots the list
  falls back to all sessions while the title still says current folder.
  Titles: `Sessions — current project` / `Sessions — current folder` / `Sessions — all` (RU «Сессии —
  текущий проект» / «Сессии — текущая папка» / «Сессии — все»); hint line `Enter — switch · Ctrl+F —
  scope · type — search · Esc — close` (RU «Enter — выбрать · Ctrl+F — область · ввод — поиск · Esc —
  закрыть»; the shortened RU hint fits the dialog bottom border so all four actions stay visible).
  `Ctrl+F` inside the switcher toggles scope current ↔ all: rebuilds the items with live statuses and
  sort order, clears the text filter, selects the current session (or the first item when the current
  session is not in the new scope), resets the hint to the switcher hint, updates the title and keeps
  the dialog open. Typing filters the list
  (case-insensitive fuzzy over label and description); Backspace/Ctrl+U edit/clear; Enter switches to
  the selected session (live runtime attached for a background session, otherwise transcript loaded;
  background runs and pending questions are preserved); Esc closes without switching. Line mode has no
  `Alt+S` switcher and no `Ctrl+F` dialogs. On macOS Terminal enable Option as Meta to send `Alt+S`.
- **Dialog filter/search (`Ctrl+F`)**: `Ctrl+F` in every `selectDialog` (sessions picker, project,
  workspace, knowledge, model, agent, agent settings, settings menus, registry managers, etc.) clears
  the current filter and switches the dialog hint to the localized search hint `Type to filter · Enter
  — select · Esc — close` (RU «Ввод — фильтр · Enter — выбрать · Esc — закрыть»); typing filters as
  before (case-insensitive fuzzy over label/description); Backspace/Ctrl+U edit/clear the filter; Enter
  selects; Esc still closes the dialog (even with a non-empty filter; Ctrl+U clears the filter). The
  session switcher overrides `Ctrl+F` for its scope toggle. Dialog hints are drawn in the bottom border
  and clipped to the dialog width (narrow terminals may cut the hint tail); when the content is wider than
  the dialog, a `←→ scroll` suffix (RU «←→ прокрутка») is appended to the hint. The `/help` dialog keys
  section also lists `Ctrl+F — search/filter in dialogs` (RU «Ctrl+F — поиск/фильтр в диалогах»).
- **Horizontal scroll (`←/→`) in dialogs**: `←/→` scroll long lines horizontally in every `selectDialog`
  (session picker, switcher, project/workspace/knowledge/model/agent/settings pickers, etc.) and in
  read-only info dialogs (prompt, permissions, help, details, etc.): step 8 columns, clamped to the widest
  content line (no overscroll), `…` at hidden left/right edges, `←→ scroll` suffix in the bottom border when
  the content overflows, and reset to the left edge on selection change/filter change (and in the switcher
  on scope toggle). The filter fuzzy-matches multi-line card rows (`Sub` lines) as well, so sessions can be
  found by id or by project/workspace/path/task text. In info dialogs long unbreakable tokens (paths, URLs,
  rules) are no longer split character by character: the whole token goes on its own line and is scrolled
  with `←/→`. Normal input/confirm/tree dialogs keep their own `←/→` behavior.
- **Context help (`F1` / `Alt+7`, fullscreen)**: `F1` (`ESC O P`, `ESC [ 11~`, kitty `CSI 57364 u`,
  modifyOtherKeys `CSI 27;1;57364~`) or `Alt+7` opens a key-help info dialog at any moment and in any
  window: main screen (idle or during a turn, with an extra line about cancelling the turn), any dialog
  (select/confirm/input/info/tree and others) and the `Ctrl+F` transcript search line. The first line
  names the current context (`Now: ...`), followed by one hotkey per line. Opening it over a dialog keeps
  that dialog; closing the help (`Esc`/`Enter` or `F1`/`Alt+7` again) restores the exact same dialog with
  its filter, input text and selection intact (for search mode the query stays). `Ctrl+D` in the help
  quits as in any dialog. Hotkeys never use `?` — only `F1`/`Alt+7`.
- **`@file` references with autocomplete**: typing `@` at the start of a word (anywhere in the text, including
  multiline input) opens a popup with files from the workspaces: the explicit runtime workspace
  (`--workspace`/`ARES_WORKSPACE`) first, then the session's effective workspaces (deduplicated; with no
  roots — the runtime workspace, and if that is empty — the ARES root). Files from the first root are shown as relative
  forward-slash paths, files from other roots as absolute forward-slash paths; `.git`, `node_modules`,
  symlinks/non-regular files and paths containing spaces or control characters are skipped; up to 2000 files
  are collected (the list is
  cached per root set for about 3 s) and up to 100 are shown. Typing refines the list with a case-insensitive
  fuzzy filter (prefix match first, then subsequence, shorter and lexicographically earlier paths first);
  Up/Down select, Enter/Tab inserts `@<path> ` (replacing the whole `@…` token, including the part after the
  cursor; the inserted text passes through input sanitization and the cursor moves to the end of the editor
  text), Esc closes. A single-line text starting with `/` gives priority to commands (`/sessions @ma` is a command
  argument, not a file); in multiline input `@` works. Tokens like `user@host` do not open the popup; the
  line-based TUI has no popup. `@path` is plain message text visible to the agent (it opens the file with
  its tools).
- **Image attachments (`@<path>`)**: an `@<path>` token whose extension is `.png`, `.jpg`, `.jpeg`, `.gif`
  or `.webp` (case-insensitive) attaches that image to the user message in both TUI modes (fullscreen and
  line). Resolution roots (first match): the explicit runtime workspace (`--workspace`/`ARES_WORKSPACE`, when
  given) → the session's effective workspaces → the runtime workspace → the ARES root; absolute paths are
  accepted as given. Tokens with other/no extensions (`@file.go`, `@notes`) and `@` tokens with spaces are
  left as ordinary text (no attachment, no error); the message text is not modified (the `@<path>` reference
  and any caption stay as typed and are sent as the message text). Limits: png/jpeg/gif/webp detected by
  content, at most 5 MiB per image (decoded) and at most 4 images per message. Errors (missing/unreadable
  file, unsupported content, too large, more than 4) are localized (`tui.image.loadFailed` /
  `tui.image.tooMany`) and shown as an error block; no turn starts and nothing is sent. The transcript shows
  a display-only marker line `[image: <ref>]` (`tui.image.block`) under the user message (the stored message
  keeps the original text). Attached images are saved with the user message in the session JSONL (`images`
  field) and sent to the model with the first user message of the turn (OpenAI-compatible `image_url` data
  URLs; Anthropic base64 image blocks); later turns re-send them as part of the history. While a turn is
  running (queue/steer), queued messages do not attach images — the text-only message is queued.
- **`!<command>` shell mode**: `!` at the start of the entered line runs a shell command in the default
  workspace (the runtime workspace, else the ARES root) with the same shell convention as `shell_exec`
  (Windows — PowerShell with UTF-8 output, otherwise `sh -c`), without an LLM turn; timeout 60 s, output
  (stdout+stderr) is truncated to ~8000 chars and secrets are redacted (`security.Redact`); on failure an
  "exit code: N" line is shown (or "none (timeout or start error)"), and an empty successful output shows
  "(no output)"; a non-zero exit with no output prints only the "exit code: N" line, and a canceled command
  with no output shows a localized "canceled". The transcript gets a `$ <command>` block and the result, and when a session is active the
  result is appended to its active branch as a user message `$ <command>\n\n<output>` — later LLM turns see
  it; no session is created (without a session the result is only displayed). While a turn or a `!` command
  is running, input stays busy (the busy status); in the fullscreen TUI `!` runs asynchronously (spinner) and
  Esc cancels the running command; in line mode it is synchronous and prints `$ <command>` (the line is
  sanitized) and the result.
  `\!text` sends a normal message starting with `!`; a bare `!` shows the usage hint.
- **Keys**: Enter send · Shift+Enter newline (Ctrl+J in terminals without enhanced input) ·
  Ctrl+Enter toggles the message-submission mode while a turn runs ("queue" / "steer"; the new mode is
  shown in the footer status) · Shift+Tab — open the agent dialog (fullscreen; plain Tab stays
  completion; while a turn runs shows the busy status and does nothing) · Alt+S — open the session
  switcher (fullscreen only; see "Session switcher" above; ignored inside dialogs) · Alt+D — open the
  session details dialog (same as `/detail`; fullscreen only, works while a turn runs or an `ask_user`
  answer is pending, ignored inside dialogs) · Ctrl+F — transcript search (fullscreen only, works while a
  turn runs or an `ask_user` answer is pending, ignored inside dialogs; see "Transcript search" below) · Tab complete · Esc
  close popup / cancel turn ·
  double Esc (two Esc within 500 ms while idle, with an empty editor and no open popup/dialog) — open the
  session tree dialog (same as `/tree`; an Esc that closed a popup or canceled a running turn resets the
  timer, an Esc inside a dialog is handled by the dialog; with a non-empty editor or while a turn runs a
  double Esc opens nothing) · Ctrl+G — open the current text in the external editor (`$VISUAL`, else
  `$EDITOR`; variable names are looked up case-insensitively as on Windows — first in the app env map, then
  falling back to the process env): a temporary file `ares-msg-*.md` (removed afterwards), the terminal leaves the fullscreen
  mode and re-enters with a full redraw; on exit the text is replaced with the edited content (multiline is
  preserved, control characters are stripped via `sanitizeInput`, the cursor moves to the end), the status
  is "message updated from external editor"; while a
  turn or a `!` command runs the busy status is shown, dialogs ignore Ctrl+G; when neither `$VISUAL` nor
  `$EDITOR` is set — the "set $VISUAL or $EDITOR…" error without leaving the fullscreen mode (the terminal
  is not touched), on an editor failure — an error with the editor
  name (no message content); the editor value is split by whitespace without quote handling (paths with
  spaces are unsupported) ·
  PgUp/PgDn scroll · arrows, Home/End move the cursor (Up/Down on the first/last row walk the input history) ·
  Ctrl+A/Ctrl+E start/end of text · Ctrl+U clear · Ctrl+K delete to line end · Ctrl+W delete word ·
  Ctrl+L redraw · Ctrl+C cancels the active turn, else clears non-empty input, else asks to confirm the
  exit · Ctrl+D exit (also from an open dialog). Alt+Enter is not used (on Windows it opens the fullscreen
  terminal).
- **Configuring the external editor**: set `VISUAL` (checked first) or `EDITOR`, e.g. in PowerShell
  `$env:VISUAL = "code --wait"` (current session only) or `setx VISUAL "notepad"` (persistent); in bash
  `export VISUAL="code --wait"`. `Ctrl+G` in the fullscreen TUI opens the current message text in that
  editor (see the key list above).
- **Input while a turn runs (queue/steer)**: input is not blocked while the agent is working. In `queue`
  mode ("queue", the default) a submitted message is queued as a user message and starts automatically as
  the next turn after the current one finishes (also after cancel; messages that did not make it into the
  finished turn are not lost and become the next turns). In `steer` mode ("steer") the message is injected
  into the running agent turn: after the current assistant turn/tools the agent sees it and continues
  (steering/follow-up semantics). Built-in slash commands (`/quit`, `/session`, `/settings`, etc.) typed
  while a turn or another operation is running are not queued or steered as text: they show the "a turn is
  running" status and the input stays in the editor; `/sessions` (picker or direct switch) and `/detail`
  are the exceptions — they run while the active work (agent turn, `!` shell command, async update, branch switch,
  `/session compact`) continues in the background (see "Parallel sessions" above). Prompt templates and
  ordinary text are queued (`queue`) or steered (`steer`). During `/session compact` other input stays
  busy (submitting shows the "a turn is running" status), only `/sessions` and `/detail` are allowed. When the active
  turn waits for an `ask_user` answer, any non-empty non-builtin input (ordinary text, plus `!` shell
  commands, prompt templates and other `/...` typed literally) becomes the answer — same-turn tool result,
  not a new turn/queue/steer (see "Agent questions (`ask_user`)" above). The mode is toggled by Ctrl+Enter
  and shown in the footer status; the number of queued messages is shown there too (`queued: N`).
- **Mode setting**: `ARES_QUEUE_MODE` = `queue` (default) | `steer`; stored in the SQLite settings DB
  (`~/.ares/ares.db`), the environment variable overrides the stored value; Ctrl+Enter toggles the mode
  and persists it to the DB; an unknown value → `queue`.
- **Terminal input**: on startup the fullscreen TUI enables enhanced key reporting (kitty keyboard protocol
  disambiguate + xterm modifyOtherKeys) so Shift+Enter and Ctrl+Enter are distinguishable; terminals
  without support silently ignore these sequences, and Enter/Ctrl+J remain. Numpad Enter (kitty `CSI 57414u`)
  and numpad navigation keys work like their main-keyboard equivalents (numpad Ctrl+Enter toggles
  queue/steer like Ctrl+Enter; numpad digits/operators are inserted as regular characters). The key decoder reads the
  terminal on demand (no background reading) and the next key is requested only after the current one is
  handled, so while the external editor runs there is no pending `Read` on stdin and the editor gets stdin
  entirely. Caveat: after a lone Esc the peek read stays in flight and belongs to the next key — safe for
  the external editor because Ctrl+G is handled only after that read completed and the key was delivered.
- **Dialogs**: modal windows over the frame (centered, `dialogWidth`: ~85% of the terminal width, never
  narrower than 72 columns on terminals of ~85+ columns and never wider than `terminal − 2`, minimum 20;
  at most ~85% of the terminal height (`overlayMaxRows`), minimum 3 rows; the rest of the frame stays
  visible); an open dialog captures all input. Dialog rows are opaque across the whole terminal width
  (blank theme spaces left/right of the box), so the dialog rectangle is independent of the transcript,
  spinner or status underneath: while the dialog itself does not change, its rows are identical frame to
  frame and the differential renderer (`Screen.Render`) does not re-send them even during a running turn
  (no flicker/drift); closing the dialog repaints the background. Filterable
  list: items may span several lines (card `Sub` lines under the label line, e.g. session cards), the
  window/height/PgUp/PgDn/mouse/selection highlight account for the item height; typing filters (fuzzy over
  label, description and card lines), Backspace, Up/Down, PgUp/PgDn, Home/End, Left/Right scroll long lines
  horizontally (step 8, clamped, `…` at hidden edges), Enter
  selects, Esc cancels, Ctrl+F clears the filter and enters explicit search mode (hint "Type to filter ·
  Enter — select · Esc — close"), Ctrl+U clears the filter, an "N/M" counter and a "nothing found" row
  for an empty result. Input: a single-line
  field, typing/pasting (paste is cleaned), Backspace/Delete, arrows, Home/End, Ctrl+A/E start/end,
  Ctrl+U clear, Ctrl+K delete to line end, Ctrl+W delete word, Enter accepts, Esc/Ctrl+C cancels; the masked
  mode (API key) shows only `*`. Confirmation: two
  buttons (`No` on the left, selected by default), Left/Right/Tab toggle, Enter confirms, Esc cancels, y/n
  answers instantly. Help/note/project/session: PgUp/PgDn/arrows/Home/End scroll; Left/Right scroll long
  lines horizontally (long unbreakable tokens are not split), Enter or Esc closes. Dialogs are
  used by `/help` (commands + keys info dialog), `/sessions` (3-line session cards → action menu: Use session,
  Rename…, Delete, Cancel, and Ctrl+E → Session data menu: Rename…, Projects…, Workspaces…, Back; the New row → new-session confirmation), `/knowledge` (list and search → note),
  `/project` (toggle picker `[x]`/`[ ]` → reopens after each toggle), `/workspace` (named workspaces toggle
  picker + "Add directory…" (folder browser), "Detach all", "Details", "Close"), `/agent` (agent dialog → session agent
  switch, or "Agent settings…" → agent list ("+ Add agent…" creation wizard) → actions "Model and effort…" /
  "System prompt…" / "Permissions…" / "Reset to default model" / "Delete agent" (non-built-in only) /
  "Back" → model picker → effort picker (or the System prompt
  menu / the read-only Permissions dialog); see "/agent"
  below), `/sessions new` with an active session,
  `/session fork` (pick a user message to copy the branch up to), `/tree` (session tree: pick an entry →
  action menu), `/settings` (list → nested lists and input fields; "Providers" opens the Connect/List/Models
  submenu: Connect = provider picker → masked key → Base URL → model (skipped when a default model is
  already configured) → background probe; List = connected providers → actions menu; Models = connected
  providers → model visibility with per-model actions (make default / hide / show); "Agents" opens the agent
  settings list → agent actions → model picker → effort picker (or the System prompt menu) with Back
  returning to `/settings`;
  "Default model" opens the global default model picker (connected providers and visible models only) and then the reasoning effort picker;
  "Fallback" opens the fallback chain editor (agent picker with the primary agent first → chain of
  `agents.<id>.fallback` models: add from connected providers/visible models, move up/down, remove,
  maximum 8);
  "Projects" / "Workspaces" open the registry managers: lists, folder paths chosen via the folder browser
  (project wizard "Project paths" step, project directory editor add/remove/change, workspace add/change
  path), rename/description inputs, archive/restore apply immediately without confirm dialogs),
  `/model` and `/thinking` (pickers), `/session` (management menu without an argument, details info dialog;
  Rename…/Projects… (the project toggle picker)/Add workspace…/Remove workspace…/Link tracker task…
  sub-dialogs), `/detail` (full session usage info dialog: session/id/role/sessions count, tokens with cache
  read/write, LLM time total and average, tool calls with total/average time and per-tool breakdown sorted by
  time desc, per-model tokens/time/cost, cost total and per model only when the provider returned a price;
  the snapshot is read from `Storage.UsageStats` on open, so it works for a session that is running right
  now; `Alt+D` opens the same dialog), and Ctrl+C on an empty
  editor ("Exit ARES?"; inside a dialog Ctrl+C behaves as Esc).
- **Agent turn**: a spinner line (`… working, please wait`) in the transcript above the editor; Esc/Ctrl+C cancel the active turn while the
  app stays alive (background turns are not affected); the assistant reply streams live from
  `assistant_delta` and is rendered with minimal markdown on
  completion (headings, lists, code blocks, inline code, `**bold**`); the usage summary is printed after the
  turn as one dim line — `Usage: calls=… prompt=… completion=… reasoning=… cache_read=… total=… · LLM …s`
  plus `cache_write=…` (when >0), `tools: N · Xs` (when tool calls > 0), `cost: $…` (when the provider
  returned a price; positive amounts below `$0.0001` show as `<$0.0001`) and `models: …`; subagent calls are included (recursive usage stats); slash commands and errors write into the transcript. `/session compact [instructions]` compacts the
  current session history; `/session clone` copies the active branch into a new session.
- **Transcript search (`Ctrl+F`, fullscreen)**: `Ctrl+F` on the main screen outside dialogs (idle, during a
  running turn and while an `ask_user` answer is pending) opens a search line in the footer's bottom line
  instead of the footer hint; the frame geometry does not change. In open dialogs `Ctrl+F` keeps its old
  meaning (`selectDialog` enters its own search/filter; the `Alt+S` session switcher toggles current
  project/all sessions). The search is case-insensitive (`strings.ToLower` substring, RU and EN) over the
  visible text lines of the current transcript with ANSI/SGR codes stripped, so colour never splits a word;
  matches are frame lines (wrapped long lines match per frame line, not per block). The counter `(k/N)` in
  the search line shows the current match and the total (`(0/0)` for an empty query or no matches); editing
  the query jumps to the first match from the top, centring it in the visible transcript window (scroll only
  moves when there is a match). Keys in the search line: printable characters and paste (`KeyPaste`, cleaned
  to a single line) are appended to the query; `Backspace` deletes the last rune; `Ctrl+U` clears the query
  and stays in the search line; `Enter`/`Ctrl+F`/`Down` go to the next match (cyclically) and
  `Shift+Enter`/`Up` to the previous one (cyclically) while the search line stays open; `Esc`, `Ctrl+C` and
  `Ctrl+D` only close the search line — they never cancel the running turn and never quit ARES (the scroll
  position stays on the found line). After closing, the normal keys (`Esc` cancel, typing into the editor,
  `Ctrl+O`, etc.) work as before. Letters typed in the search line never reach the message editor, and the
  editor draft is preserved. Switching to another session (`/sessions`, `Alt+S`, etc.) resets the search.
  Unlike `Alt+S` (which searches the session list), `Ctrl+F` searches text inside the current session's
  transcript; it is a hotkey, not a slash command — the 14 built-in slash commands are unchanged.
- **Tool blocks, roles and Ctrl+O**: tool calls/results render as `● name args` / `↳ result`; blocks that
  carry a role (subagent events for `worker`/`reviewer`/`worker-very-smart`, also after reloading a session's
  history) are prefixed with a `[role]` tag. Collapsed (default) arguments are truncated to 200 runes and
  results to 400 runes (head 25% + tail 75%); `Ctrl+O` toggles verbose tool output — works during a turn and
  while idle, never types `o` into the editor, and is ignored in dialogs (in the session tree dialog
  `Ctrl+O` keeps its filter-cycle meaning). Verbose mode shows full arguments (JSON pretty-printed when
  valid) and full results, each block capped at 20 000 runes with a truncation note; escape sequences are
  sanitized in both modes. Transcript blocks keep the full tool arguments/results (from events and from
  reloaded session history), so toggling re-renders existing blocks; the footer status reads
  "Verbose tool output: on/off (Ctrl+O)".
- **File diff blocks**: after a successful `edit`/`self_write`/`workspace_write` the transcript gets a
  `[role] ● diff <path>` block with unified-like lines: `+` lines are styled green (`RoleSuccess`), `-` lines
  red (`RoleError`), `@@ ... @@` separators muted. Without `Ctrl+O` the block shows the first 40 diff lines plus
  a localized `… (N more diff lines — Ctrl+O for full)` note; `Ctrl+O` (verbose tool output) shows all lines
  (the tool already caps one edit at 120 lines / 12 000 runes). Diff blocks are ephemeral UI: the
  `file_diff` event (`name` = path, `result` = diff) is emitted to UI/JSON listeners and never stored in
  session messages/history, so reloading a session or switching branches does not rebuild them and the model
  still receives only the short tool result. Line-mode TUI does not print diff (`FormatEvent` returns an
  empty string for `file_diff`); `ares run --mode text` stays quiet; `ares run --mode json` (and RPC) include
  `{"type":"file_diff","role":...,"name":"<path>","result":"<diff>","ok":true}`.
- **Line mode Ctrl+C**: during a turn Ctrl+C (or `SIGTERM`) cancels only the current turn's context — the
  TUI keeps running and the next turn gets a fresh context; Ctrl+C at an empty prompt outside a turn exits
  as before.
- **Output hygiene**: model text, tool results, events, notes and projects are sanitized before rendering —
  only SGR sequences (theme colors) reach the frame; other escape sequences (screen clear, cursor movement,
  OSC) are dropped and control characters become spaces; editor paste is cleaned the same way, so foreign
  output can neither clear the screen nor move the cursor.
- **Terminal integration** (fullscreen only; line mode and plain `memTerminal`-style output are untouched):
  window title via OSC 0 — `ARES — <session title or id>` on start and whenever the active session is
  switched or renamed (control characters/newlines stripped, no session → `ARES`), reset with `OSC 0;` on
  leave; taskbar/tab progress via OSC 9;4 — `3` (indeterminate) when at least one local turn or operation
  is running (shell, compact, branch switch, update) and `0` when none is left, sent on transitions only
  (and reset on leave); terminals that do not support
  these sequences ignore them. A bell (`\a`) rings when a **background** session's turn finishes (success
  or error; cancels are silent, an active turn is silent too — you are looking at it).

### Mouse
- **Enabling**: fullscreen TUI only; entering fullscreen turns on terminal mouse reporting (normal
  tracking + SGR format) and leaving turns it off (even on errors). Disabled with
  `ARES_MOUSE=0`/`false`/`off`/`no`: the sequences are not sent, so the terminal keeps its native text
  selection, and mouse events are ignored completely. Line mode and non-TTY input do not use the mouse.
- **Main screen** (no dialog open): wheel up/down scrolls the transcript by 3 lines (clamped, does not
  disturb a running turn or input); left and right buttons are no-ops (the right button no longer acts
  as `Esc`: it does not cancel the active turn or dismiss popups). Button releases are ignored (no
  dragging).
- **Dialogs**: clicks outside the dialog rectangle are ignored; the right button is a no-op in every
  dialog (it no longer acts as `Esc`: it does not close/cancel the dialog and is not passed to dialogs).
  Lists (`selectDialog`) and the tree (`/tree`): wheel moves the selection up/down
  by one row (clamped, no wrap); left click on a row selects it, a repeated click on the already selected
  row activates it (like `Enter`). Yes/No confirmation: left click on a button activates that button.
  Info dialogs (`/help`, `/detail`, notes): wheel scrolls by 3 lines. Input dialog: left click on the
  input row places the cursor by column (wide runes and masking taken into account).
- **Native text selection**: while the mouse is enabled the terminal sends drags to ARES. To select text
  the native way hold `Shift` while dragging (in most terminals) or start with `ARES_MOUSE=0`.

### Session tree (`/tree`)
- **Storage**: session JSONL is a tree of entries (`message`/`compaction`/`branch_summary`/`model_change`/
  `thinking_level_change`/`session_info`) with
  `id`/`parent_id`; the active branch is the chain from the session `leaf_id` to the root; the
  `leaf_cleared` flag in the metadata distinguishes an explicitly cleared branch (`SetSessionLeaf(..., "")`:
  empty history, the next message becomes a new root) from an old session without `leaf_id`, where the leaf
  is still taken from the last entry. A `branch_summary` is stored as envelope `{type:"branch_summary", id, parent_id, timestamp, summary,
  from_id}` (`from_id` is the leaf of the abandoned branch) and is projected into the model history as a
  user message prefixed with `[Summary of abandoned branch]\n…` (earlier messages are kept, unlike
  compaction). Setting-change entries are ordinary branch nodes and are ignored by the model projection
  (no LLM messages), while `id`/`parent_id`, labels, `/session fork` and `/session clone` work for them
  like for any other
  entry: `model_change` — `{type:"model_change", id, parent_id, timestamp, provider, model, base_url}`
  (`AddModelChange`: provider only `openai`/`anthropic`, the model must be non-empty, `base_url` may be
  empty); `thinking_level_change` — `{type:"thinking_level_change", id, parent_id, timestamp, level}`
  (`AddThinkingLevelChange`: `minimal`/`low`/`medium`/`high`/`xhigh`/`max` or empty = unset); `session_info` —
  `{type:"session_info", id, parent_id, timestamp, name}` (`AddSessionInfo`: a non-empty name of at most
  200 runes, which also updates the session `title`). All three entries are chained to the current leaf and
  become the new leaf. `ActiveSessionSettings` returns the latest `model_change` and
  `thinking_level_change` of the active branch (no entries — the session does not override anything).
  Entry labels live in the session metadata (`labels`: entry id → label; up to 80 runes, an
  empty label clears it); `/session fork` and `/session clone` copy labels of the copied entries only.
  Original entries
  and branches are never removed from the file.
- **Fullscreen TUI**: `/tree` opens a fullscreen tree dialog (`treeDialog`) over all entries: branching
  `├─`/`└─`/`│` (up to 10 connector levels, deeper `…`), a row
  `<connectors> <fold> <marker> <role>: <preview> … <time> · [label]`. Markers: `◉` — current leaf
  (`leaf_id`, accent bold), `●` — active-branch entry (accent), `○` — outside the active branch (dim).
  Roles: `user:`, `assistant:`, `tool <name>:`, `compaction:`, `branch summary:`, `model:`,
  `thinking:`, `session:` (localized EN/RU). Preview: message text (assistant without text — tool call
  names), `model` — `provider/model`, `thinking` — level or "(unset)", `session` — name; sanitized and
  cut to the remaining width with `…`. On the right — time `HH:MM:SS` (from an ISO timestamp; otherwise
  the sanitized stamp as is) and `[label]`; when width is tight the preview is cut first, then the right
  column. Nodes with children show `▾`, folded ones `▸ +N` (N hidden descendants). The top border shows
  the title, filter mode, `N/M` counter and `Search: …` while searching; the bottom border shows the short key
  hint (search, `Ctrl+O` filter and `Esc` fit a 72-column dialog). Changing the filter or the search keeps
  the selection on the same entry ID while it stays visible (otherwise the first row). In mono theme the
  selected row is marked `> ` (no background); truncated rows are padded to the cell width. Keys: `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End` — navigation; printable typing — case-insensitive
  substring search over role/preview/label, `Backspace` deletes a character; `Ctrl+O` — filter cycle
  `all` → `no tools` (hide tool messages) → `user only` → `labeled` (children of a hidden entry are
  lifted to the nearest visible ancestor); `←`/`Alt+←` — fold an expanded node with visible children,
  otherwise jump to the visible parent; `→`/`Alt+→` — unfold a folded node, otherwise jump to the first
  visible child; `Enter` — entry actions; `Esc` — clear the search, then close the dialog (`Ctrl+C` acts
  as `Esc`). Actions for the selected entry:
  "Switch here" (`SetSessionLeaf`); "Edit text and switch" (user messages only: the leaf switches to the
  entry's parent, the text is sanitized (`sanitizeInput`) and goes into the editor, sending creates a new
  branch); "Switch and summarize old
  branch" (asynchronously, like `/session compact`: `AgentSystem.SwitchBranch` summarizes the abandoned
  branch entries after the common ancestor of the old and new leaf with the session role's LLM, RU/EN
  prompt, usage is recorded in `<session>.usage.jsonl`, then the leaf switches and a `branch_summary` is
  added to the new branch; on an LLM error the session stays unchanged, errors are localized per
  `ARES_LANG`, cancellation works like `/session compact`; for old sessions without `leaf_id` the old
  leaf is taken from the last entry of the active branch);
  "Set label…" (input dialog, empty clears the label); "Revert this turn and its files" — shown only for a
  `user` message whose `ParentID` matches a checkpoint `BaseLeafID` (i.e. the turn wrote files via tools);
  opens the same revert confirmation dialog as `/session` → "Revert file edits…" (see
  [sessions.md](sessions.md#snapshots-and-reverting-file-edits)). Switching to the same leaf is a no-op; when
  the abandoned branch has no messages with content, no summary is created and the branch is just switched.
- **Line mode**: `/tree` prints the session tree as text in the same style — connectors `├─`/`└─`/`│`,
  roles with previews (including `model_change`/`thinking_level_change`/`session_info`), markers
  `●`/`○`/`◉`, time `HH:MM:SS` and `[label]` — plus a hint that switching branches, editing messages and
  labels are available in the fullscreen TUI.


### Settings, models and provider connect
Menu commands write changes to the SQLite settings DB `~/.ares/ares.db` and apply them live:
`Runtime.PersistSettings` first validates the new config and roles on the merged environment (process env
wins over `r.Env`; `r.Env` fills the gaps), then updates the process environment (rolling it back on error)
and writes the DB in one transaction, and only then reassigns `Config`/`Roles`/`Primary` — the header and
the following turns immediately use the new provider/model/base URL/timeout/limits. The exception is the UI
language: TUI labels change after a restart.
Primary role override warning: the menu writes global `ARES_*` keys, while a role resolves with the
precedence per-role env (`ARES_<ROLE>_*`) > `roles.json` > global settings. If the primary role still
resolves a different value (model, provider, base URL, reasoning effort, `llm_timeout`), a localized
"primary role override active: …" warning with the role's effective value is appended to the command status
(`/model`, `/thinking`, the `/settings` Providers → Connect flow, timeout in `/settings`;
URL credentials are masked). URLs and
credentials in menus and prompts are shown masked (`MaskURL`), and fullscreen TUI errors (plus `/model` and
`/session export` errors in line mode) additionally mask URLs (`MaskURLs`).
Models inside each provider/group are shown sorted alphabetically (case-insensitive by model id); the provider
order, the `current` row, `Default (inherit)`, `custom…` and service rows keep their places (the provider
probe picker keeps the default model first, the rest sorted).
- **`/settings`** (fullscreen mode): settings menu; Esc closes the menu, every item returns to the menu.
  Exactly 15 items in this order: "Providers", "Agents", "Default model", "Fallback", "Language", "Projects", "Workspaces", "LLM
  timeout", "Context window", "Compaction reserve", "Compaction keep tokens", "Queue mode", "Context
  line", "Permissions", "Knowledge sync". The old items "Provider connection", "Model", "Thinking", "Base URL", "API keys"
  and "Log out" were removed: the current session's model/effort are changed with the `/model` and
  `/thinking` slash commands (still 14 built-in commands), the global default model via `/settings` →
  "Default model", the agent model/effort via `/settings` →
  "Agents" (the same editor as `/agent` → agent settings, Back returns to `/settings`), and provider
  keys/Base URL via "Providers". Items and what they persist:
  - "Providers" — submenu with exactly three actions plus "Back" (see "Providers menu" below):
    "Connect" (connect to a provider with the key tested before saving, incl. `custom` and the
    `opencode.json` import), "List" (connected providers only → actions), "Models" (model visibility of
    connected providers only); description `connected N of M` (visible providers with a key in the DB/env);
  - "Agents" — per-agent model/effort and system prompt editor (`agents.json`), the same screens as
    `/agent` → "Agent settings…": list of all configured agents + "+ Add agent…" (creation wizard) → agent
    actions "Model and effort…" / "System prompt…" / "Permissions…" / "Reset to default model" / "Delete
    agent" (non-built-in only) → model picker → effort picker (System
    prompt: view/edit/reset; Permissions: read-only view); Esc/Back at any step returns to the previous screen and
    finally to `/settings` (never to the `/agent` dialog); description `%d agents · default %s` (from
    `rt.Roles.Order` and `rt.Primary`; empty when roles are not loaded);
  - "Default model" — shows the current global default model and reasoning effort (description
    `provider/model`, e.g. `deepseek/deepseek-flash`, plus ` · <level>` when the global
    `ARES_REASONING_EFFORT` is set, e.g. `deepseek/deepseek-flash · high`) and opens the global model
    picker: only Connected visible providers and
    visible models — `ARES_SCOPED_MODELS`/`--models` scope, models hidden in the UI (`ui_hidden_models`)
    and `hidden: true` in `models.json` are skipped; the current model is always listed (even when hidden,
    marked `current`), the current provider comes first, a `current` row is prepended when the current
    model is not among the listed ones; a hint above the list explains that the choice sets the global
    default model and then the reasoning effort. Picking a model sets `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` (same as
    `/model preset/model`, incl. storing a `models.json` provider `apiKey`), writes a `model_change` entry
    to the active session branch, shows `Model: <provider> · <model>` and then opens the reasoning effort
    picker "Default model: reasoning effort": "Default (unset)" (deletes `ARES_REASONING_EFFORT`) plus
    `minimal`/`low`/`medium`/`high`/`xhigh`/`max`, the current value marked `current`; picking a level
    saves `ARES_REASONING_EFFORT` (same as `/thinking`: `persistThinking` + `recordThinkingChange`),
    writes a `thinking_level_change` entry to the active session branch and shows `Thinking: <level>`,
    and the value applies to agents without their own thinking override; Esc/Back in the effort picker
    changes nothing; then returns to `/settings` with the item description updated; Esc/Back/"current"
    in the model picker writes nothing and returns to `/settings`;
  - "Fallback" — per-agent fallback model chain (`agents.json` `agents.<id>.fallback`, ≤8, order = try
    order; description `none` or `%d models · %s` for the selected agent): the agent picker lists all
    agents with the primary agent first (`✓ ` marks the selected one) and remembers the choice; the chain
    screen lists positions `1. <spec>` with "Add model…" (`position N of M`); the add picker offers only
    connected providers and visible models (same filters as "Default model": scoped models,
    `ui_hidden_models`, `models.json` `hidden`), never duplicates and never the agent's own primary model;
    at 8 models "Add model…" shows `maximum 8 reached` and picking it shows an error without adding;
    selecting a position opens "Move up" / "Move down" (when possible) / "Remove"; every change writes
    `agents.<id>.fallback` atomically (`roles.SetAgentFallback`, other fields and agents preserved, file
    created when absent), reloads the roles and rolls the file back on a reload error (and on a lost
    primary role, like the Agents screen); the status line shows `Fallback of <agent> saved (N)`; Esc/Back
    goes back to the agent picker and then to `/settings`; the empty chain shows a hint and the agent
    list description shows the fallback count;
  - "Projects" — the projects registry manager (description `%d active, %d archived`, see below);
  - "Workspaces" — the named workspaces registry manager (description `%d active, %d archived`, see
    below);
  - "Language" — English/Русский → `ARES_LANG` (labels change after a restart);
  - "LLM timeout" — a positive integer, seconds → `ARES_LLM_TIMEOUT`;
  - "Context window" → `ARES_CONTEXT_WINDOW` (an explicit value is used when the provider does not report a window),
    "Compaction reserve" → `ARES_COMPACT_RESERVE`,
    "Compaction keep tokens" → `ARES_COMPACT_KEEP_TOKENS` (positive integers; an invalid value shows an error
    in the transcript and returns to the menu);
  - "Queue mode" — queue/steer → `ARES_QUEUE_MODE` (the mode changes immediately);
  - "Context line" — on/off → `ARES_STATUS_CONTEXT` (the context usage line above the footer is shown/hidden
    immediately);
  - "Permissions" — the tool permission policy menu (description `%d rules · read-only shell: allow|ask|deny`;
    stored in the `settings` DB key `permissions_policy`, full description in [config.md](config.md) "Tool
    permissions (`permissions_policy`)"): "Apply safe preset", "Reset to default (allow all)", "Shell for
    read-only roles (reviewer/plan)" (submenu: Default / Ask / Deny), "Clear remembered session grants", quick
    basic-rule toggles for `shell_exec`, `edit`, `self_write`, `workspace_write`, `self_reset`, `mcp_*`
    (`Allow` / `Ask` / `Deny` / `Clear basic rule`; specific rules with `match`/`role` are kept) and "Back".
    Every change is validated, written to `ares.db` and applied live (the next tool preflight, even in a
    running turn, sees it); errors show a localized message and reopen the menu. No new slash command is added
    — the built-in command count stays 14;
  - "Knowledge sync" — git synchronization of the knowledge vault (see [config.md](config.md) "Knowledge
    vault sync (git)"): description is a short offline summary of the vault state (`not initialized`,
    `remote not configured`, or `<branch> · <masked remote>` plus `↑ahead ↓behind` when the remote-tracking
    ref exists; `status unavailable` on error); the submenu has "Status", "Pull", "Push", "Sync" and "Back".
    "Status" computes the offline state and shows it in an info dialog (repository/branch/masked remote/token
    presence, uncommitted changes, ahead/behind from the last fetch). "Pull"/"Push"/"Sync" run in the
    background while a modal dialog with a single "Cancel" item is open (Esc/Cancel cancels the context,
    sets the status line to `Knowledge sync canceled` and returns to the menu without adding an error; the
    git process is killed on cancel, while stash restore / rebase abort still run in a non-canceled recovery
    context); on completion the
    status line shows `Knowledge sync finished` and an info dialog shows the result; on error an error block
    is added to the transcript with the localized, masked message and the menu reopens. Late results of a
    cancelled operation are ignored.
- **Tool permission dialog** (fullscreen mode; policy `ask` rules, see [config.md](config.md) "Tool
  permissions (`permissions_policy`)"): when the policy evaluates a tool call to `ask` during a turn with an
  interactive callback, a modal select dialog opens (one at a time; requests from parallel/background sessions
  are queued in `permQueue` and served one by one through the main event loop — answers never cross between
  sessions). The title shows the tool and role (e.g. `Permission required: shell_exec [worker]`); the body
  above the choices shows the sanitized, word-wrapped call summary (shell command masked/truncated to 600
  runes, `path: ...` for file tools, redacted JSON arguments otherwise; up to 8 lines, control sequences
  stripped). Choices: "Allow once" (default, first item), "Allow on this session" (remembers this exact
  command/call in memory until restart, never overrides `deny`), "Deny". Enter confirms the selected item;
  **Esc and Ctrl+C mean deny** (never allow); any unknown dialog result is also deny. The dialog closes and
  the status line reports the decision. Stale requests from a finished/cancelled turn are denied immediately
  without opening a dialog; `cancelTurn` closes the active session's permission dialog and rejects its queued
  requests (`finishSessionTurn` rejects leftovers too), while background sessions keep their own queued
  requests. The callback goroutine never touches mutable UI fields (only channel snapshots), so it is
  race-free; line TUI/headless/RPC/web/subagents have no callback and treat `ask` as deny with a paired
  `Error: Blocked` tool result. The separate `ask_user` question dialog and the permission dialog share the
  single modal layer in the main loop: whichever can open first takes it, the other waits for the next loop
  iteration after it closes; permission requests are accepted only in the main `select` (never in
  `drain`/`flushEvents`).
- **Named keys manager** (code in `providerkeys.go`; fullscreen dialogs, no `/settings` entry anymore — the
  named-keys screens stay as code with direct unit tests only; keys are stored encrypted in the
  `provider_keys` table of `ares.db`, see [config.md](config.md) "API keys (named, encrypted)"). The main
  `/settings` menu has `Providers` (`Connect`/`List`/`Models`), `Agents` and the system items, but no
  `API keys` item. "Providers" only covers entering/changing the provider key (stored as the active key or
  `default`; probed before saving in Connect) and choosing the active stored key among several (`List` →
  provider → actions); creating/renaming/deleting named keys is NOT available from the menu. The manager's
  provider picker lists providers with a non-empty base URL and not `custom` (description `no keys` or
  `N keys · active: name`) plus "Back".
  Choosing a provider opens its keys manager: rows for each key (`[active] name`, description
  `…<last4> · updated <timestamp>`) and the rows "＋ Add key…", "Rename…", "Delete…", "Back". Selecting a
  key opens its actions: "Make active", "Update secret…", "Rename…", "Delete…" (confirmation, default No);
  "Rename…"/"Delete…" in the manager first ask which key. "Add key…" asks for a key name (prefilled
  `default`) and then the secret (masked input); the secret is never shown — only the hint. Every mutation
  calls `RefreshProviderKeys`, so the active key takes effect immediately. Read paths open an existing
  `ares.db` only and never create it; key writes are plain key-table mutations (no settings transaction).
- **Providers menu** (`/settings` → "Providers", fullscreen mode): a submenu with exactly three actions plus
  "Back": "Connect" (test key before saving), "List" (connected providers only), "Models" (enable/hide
  models of connected providers). Esc/Back returns to the `/settings` menu.
  - **Connect** — picker of ALL providers with a non-empty base URL, including `custom`; connected providers
    (key in the DB or non-empty `KeyEnvList()` env var) are sorted on top and prefixed `✓ `; the label is
    the provider name; the description starts with `✓ Connected · key <name> <hint>` for a stored key (only
    the name and the `…last4` hint — never the secret), `✓ Connected · env <VAR>` for an env key (only the
    variable name), `Local · no key required` for local providers without a key or `— Not connected`. The
    last rows are "Import from OpenCode (opencode.json)…" and "Back". Steps after choosing a provider:
    1. API key — masked input (always shown; an empty value keeps the current stored/env key, or uses the
       provider's `apiKey` from `models.json` when non-empty, or no key for local providers); the prompt
       shows the safe current status (`…last4`/env name) and the key hint; for `opencode-go` it says to
       create a Personal API key (`oc_sk_...`) in OpenCode Console → API keys (`Expiration: Never`,
       `Models only`).
    2. Base URL — prefilled from the preset/`models.json` (shown masked when it contains userinfo; an
       unchanged masked value keeps the original raw URL); empty keeps the preset URL, required for
       `custom`; validated by URL parsing (`http`/`https` scheme and a non-empty host, `https://` without a
       host is rejected — an error in the transcript and the step reopens with the typed value so it can be
       fixed); a trailing `/` is stripped.
    3. Model — the preset model list filtered by `ARES_SCOPED_MODELS`/`--models` for this preset id (default
       marked "default"), plus "custom…" with an id input prefilled with the default model; when zero
       models are in scope the id input is shown directly; an empty id is rejected. **Skipped** when a
       global default model is already configured (non-empty `ARES_MODEL` in the settings/process env):
       connecting a provider to an already configured ARES never changes the agents' default model; the
       probe uses the provider `defaultModel`, else the first in-scope model, else the current global
       model, and the step is not shown.
    4. Probe (async, no UI freeze) — the candidate key (typed key, else the provider `apiKey` from
       `models.json`, else the current stored/env key) is tested against the entered Base URL via
       `Runtime.ProbeProviderWithKeyAt` BEFORE anything is saved. The waiting dialog has "Cancel check";
       Esc/cancel cancels the HTTP request, invalidates the late result and returns to the key step; the
       idle main loop keeps polling the probe channel each tick, so the result appears without extra key
       presses. On failure NOTHING is written (stored keys, settings and session stay untouched, the old key
       is kept); the error (with `401`/`403` reason, secrets and URL secrets masked) is shown as an error
       block, the status says `Provider X: connection failed` and the key input reopens with an empty field
       for a retry (`Esc` exits to the provider picker). On success, when the default model is already
       configured, ONLY the key is saved (active `default` via `Runtime.SaveProviderKey(provider, "", secret)`,
       nothing when there is no key to store); `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` and the session
       stay untouched, the status/transcript shows
       `Connected and verified: <provider> · default model unchanged` and the Providers submenu reopens.
       For a fresh setup (no default model configured) the key (if typed, or the provider
       `apiKey` from `models.json`), `ARES_PROVIDER`, `ARES_BASE_URL` and `ARES_MODEL` are saved atomically
       with best-effort key rollback on failure: the key goes to the bucket of the final endpoint (matched
       preset, or `custom` when the edited base URL no longer matches a preset) via
       `Runtime.SaveProviderKey(provider, "", secret)` (active `default`, legacy rows deleted) inside
       `applyProviderKeyThenPersist`; with no key to store only `PersistSettings` runs. Then a
       `model_change` entry is written to the active session branch, the status/transcript shows
       `Connected and verified: <provider> · <model>` (plus the role override warning when present) and the
       Providers submenu reopens (the `connected N of M` counter in `/settings` and the List/Models pickers
       include the new provider immediately).
  - **List** — shows ONLY connected providers (stored key in the DB or non-empty `KeyEnvList()` env var) in
    catalog order; label is the provider name, description is the safe key status (`…last4`/env name, never
    the secret). When no provider is connected it sets the status `No connected providers yet — use Connect
    first` and returns to the Providers submenu. Choosing a provider (`lp:<id>`) opens its actions menu:
    "Connect / change key" (masked secret → `Runtime.SaveProviderKey`, reopens actions), "Check connection…"
    (model picker → background probe via `Runtime.ProbeProvider`; the probe sends `x-opencode-session`,
    applies the model's `models.json` runtime settings and shows the safe result dialog), "Choose active
    key…" (only when more than one stored key), "Provider models visibility" (per-model actions: make
    default / hide / show + Hide all/Show all, `Runtime.SetProviderModelsHidden`, `ui_hidden_models`;
    `hidden: true` from `models.json` stays file-hidden), "Use in current session" (pick a model → `PersistSettings` + `model_change`),
    "Disconnect provider" (deletes ALL stored keys of this provider only: `Runtime.DisconnectProvider` →
    `DeleteProviderKeys` → `RefreshProviderKeys`, with confirmation; an env-only key shows a note to unset
    the env variable; no keys → `Provider is not connected (no stored keys)`). Esc/Back from actions returns
    to List (a disconnected provider disappears from it) and then to the Providers submenu.
  - **Models** — lists ONLY connected providers; choosing one (`mp:<id>`) opens the model visibility screen
    (each row shows `✓ Visible in model pickers` / `Hidden` / hidden by the file, the current global
    default model is prefixed `current · `, and a model in the fallback chain of the selected agent (the
    agent chosen in `/settings` → Fallback, else the primary agent) is suffixed `fallback (<agent>)`;
    choosing a model row opens its actions "Model: <id>": "Make
    default" — sets the global `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`, the same as `/model`, writes
    `model_change`, shows `Model: <provider> · <model>`, then opens the same reasoning effort picker
    ("Default model: reasoning effort", saving `ARES_REASONING_EFFORT` like `/thinking`; Esc changes
    nothing) and reopens the screen (offered only for a visible
    model of a connected provider; for the current default its description is `current`), "Add to
    fallback" / "Remove from fallback" (visible models; applied to the selected agent named in the item
    description, never duplicates and never the agent's own primary model; same save/rollback path as the
    Fallback screen, reopens the visibility screen with the marker updated), "Hide"/"Show"
    (`Runtime.SetProviderModelsHidden`), "Back"; `hidden: true` in
    `models.json` is shown as hidden by the file and only shows a note; "Hide all provider models" / "Show all provider models"
    stay; the first row "Refresh
    provider models" runs `Runtime.RefreshProviderModels` in the background — `GET <base>/models` with the
    provider's own key bucket, chat models only (embedding/decision filtered out, duplicates removed); the
    confirm dialog shows the summary "Found N models: new N, updated N, missing N" and applies only on
    confirm via `Runtime.ApplyProviderModelsRefresh`: existing models keep their fields (`desc`, `cost`,
    `thinkingLevelMap`, hidden, ...), only `context`/`maxTokens` are updated from the API, new models are
    appended with id/desc/context/maxTokens, missing models and other providers are never deleted, the
    write is atomic and validated (`providers.BuildMergedModelsJSON`); No/Esc writes nothing; errors are
    shown redacted without the key); when no provider is
    connected the status `No connected providers yet — use Connect first` is shown and the Providers
    submenu reopens. Esc/Back returns to Models and then to the Providers submenu.
  - OpenCode Go (`opencode-go`): the probe first performs a free `GET <base>/inference/go/v1/usage` (with the
    candidate key, `User-Agent` and `x-opencode-session`): `401` fails immediately with a localized
    "invalid/expired/revoked/copied incompletely" message (no chat request, no tokens spent), `403` fails
    with the server message (key valid, no Go subscription), any other status (200, 404 on a proxy, ...) or
    a network error falls back to the regular minimal chat probe. Chat probes send `x-opencode-session`
    (`ses_probe_<hex>` unless the model has an explicit header), because OpenCode Go rejects requests
    without it (`400 MissingSessionID`) before checking the key.
  - "Import from OpenCode (opencode.json)…" — input path (prefilled with an existing
    `<workspace>/opencode.json`, `<rootDir>/opencode.json` or `~/.config/opencode/opencode.json`); the preview
    dialog lists "Import" with the summary (providers, keys to store, warnings), each provider (name, target
    id, model count, key kind: stored in provider_keys / env VAR / already saved / none) and warnings; each
    preview line is one full label with the provider/header name and the essence first (the warnings start
    with the header name, e.g. `X-Goog-Api-Key: literal header secret skipped`), so it stays readable on
    narrow terminals; no secret value ever appears in the preview or errors (only header names). "Cancel"/Esc
    changes nothing; "Import" applies only
    if the source file is unchanged since preview, writes `models.json` atomically after validating the
    merged file, stores literal keys encrypted in `provider_keys` for the target bucket and refreshes the
    provider list/role keys immediately (the Connect picker reopens). See [config.md](config.md) for the
    full mapping.
- **Projects and Workspaces managers** (`/settings` → "Projects" / "Workspaces", fullscreen mode; replace
  delete with archive):
  - **Folder browser** (`internal/interfaces/tui/folderpicker.go`, `openFolderPicker`): a reusable dialog to
    pick an existing folder instead of typing a path. It shows the current directory (a cleaned path line
    above the list), the subdirectories (hidden names starting with `.` are skipped on all OSes, and names
    starting with `$` on Windows, e.g. `$RECYCLE.BIN`; files and symlinks are skipped; sorted
    case-insensitively), `..` (unless at the root), "Home", "/ (root)" (Unix) or "Drives…" (Windows: a list
    of drive roots with "Back"), "Select this folder" and "Enter path manually…". Selecting a subdirectory
    opens the browser there (scroll/filter/mouse from the select dialog). An unreadable directory shows
    "Cannot read directory: …" above the list and keeps the navigation items. "Enter path manually…" opens
    a text input prefilled with the current directory: a non-directory path shows "not a directory: …" and
    reopens the input with the same value; Esc in the input returns to the browser (Esc in the browser
    cancels). The start directory falls back from the requested one to the runtime workspace, the home
    directory and the process cwd.
  - "Projects": a list of active projects (`name` + VCS/paths/`ws: …` description), "＋ Add project…" (steps:
    name → "Project paths" select (the list of chosen directories — selecting one removes it; "＋ Add
    directory…" opens the folder browser; "Done"; "Back"; may be empty when workspaces are chosen; VCS is
    recomputed) → workspaces step (when active workspaces exist: toggle list `[x]`/`[ ]` with "Done" and
    "Back" returning to the paths step with the chosen directories kept; skipped otherwise) → description
    (optional)), "Archived (N)…" and "Back". A project is defined by explicit folders and/or attached named
    workspaces (at least one source).
    Project names are human-readable by the same rule as
    named workspaces: letters of any alphabet (any case), digits, space and `_ . - ( ) + , & '`; the first
    character is a letter or digit; 1..100 characters; `..` is forbidden; leading/trailing spaces are trimmed
    and inner whitespace runs collapse to one space; duplicates, lookup and rename are case-insensitive.
    Selecting an active project opens its actions:
    "Edit description…", "Paths…" (directory editor: each current directory is a row — selecting a row
    changes it; "＋ Add directory…" picks a new folder in the folder browser, a duplicate is ignored;
    "Remove directory…" lists the directories and removes the chosen one — the last directory of a project
    without workspaces cannot be removed (`tui.manage.project.lastDirRequired`); "Change directory…" picks
    an existing directory and opens the folder browser to replace it; statuses "Path added/changed/removed"),
    "Workspaces…"
    (toggle list of active and already-linked archived workspaces; attaching/detaching shows a status; a
    project without explicit paths cannot detach its last workspace — `sourcesRequired`), "Rename…" (updates
    session and task references), "Archive" (hides from the
    active list; existing links keep working), "Back". The archived list offers "Restore" / "Back". There
    is no delete action — used projects cannot be removed, archive instead. Esc/Back/Esc return to the
    settings menu; every successful change shows a status line and reopens the manager.
  - "Workspaces": a list of active named workspaces (`name` + path), "＋ Add workspace…" (name — human-readable:
    letters of any alphabet including uppercase/Cyrillic, digits, space and `_ . - ( ) + , & '`; must start
    with a letter or digit; max 100 characters; `..` is forbidden; leading/trailing spaces are trimmed and
    inner whitespace runs collapse to one space; duplicates, lookup and rename are case-insensitive → path
    chosen in the folder browser (start: the runtime workspace; "Enter path manually…" for typing;
    the path must be an existing directory)), "Archived (N)…" and "Back". Selecting a workspace opens its
    actions: "Change
    path…" (folder browser, start: the current path), "Rename…" (updates session references), "Archive",
    "Back"; the archived list offers
    "Restore" / "Back". No delete action in the UI.
- **`/model [provider/model]`**: without an argument (fullscreen mode) — a picker: models of all providers
  in the loaded list (built-in presets + `models.json`, see [config.md](config.md); the current model is marked "current",
  the default model is marked "default"), a row for the
  current model when it is not in those lists, and "custom…" (free-form id, prefilled with the current
  provider's preset default model, else with the current model; only `ARES_MODEL` is saved, presets are not
  parsed and the API key stays unchanged). Picker rows are generated only for providers with a non-empty
  `baseUrl` and not `custom`: a `models.json` override of `custom` with `models` creates no picker rows —
  use `/model <model>` or "custom…" for a model of the current provider; choosing a preset from the picker
  refuses `custom`/a provider with an empty `baseUrl` (error, nothing changes). The model list is scoped by
  `ARES_SCOPED_MODELS`/`--models` (see [config.md](config.md), "Scoped model lists"): each provider offers
  only its in-scope models (`providers.FilterModels`), a provider with zero in-scope models contributes no
  preset rows, the current model row is still kept when it is not in the filtered list (no duplicate), and
  "custom…" is always present. Models hidden for pickers (`hidden: true` in `models.json` or UI-hidden in
  `ui_hidden_models`, unless it is the current model) are filtered out of the picker; connected providers
  (key in DB/env) are listed before the rest. With an argument it applies
  immediately (the rules work on the loaded list; explicit `/model <arg>` is NOT limited by the scope):
  - if the whole argument matches a model of the current provider from the list (e.g. `openai/gpt-4o-mini`
    under OpenRouter or a `models.json` provider model), only `ARES_MODEL` changes (provider and base URL
    stay);
  - otherwise `preset/model`, where `preset` is an id from the loaded list (case-insensitive) with a
    non-empty base URL and not `custom`, switches `ARES_PROVIDER` (the provider API), `ARES_BASE_URL` and
    `ARES_MODEL`; an empty model after `preset/` is an error and nothing changes;
  - in all other cases the whole argument is a model id for the current provider (`ARES_MODEL`); so
    `/model custom/foo` writes only `ARES_MODEL` and never an empty base URL.

  If the selected provider (or the current provider from the list) has a non-empty `apiKey` from
  `models.json`, the key is written to `provider_keys` (active `default` of the endpoint bucket — matched
  preset or `custom`) BEFORE `PersistSettings`, with a best-effort restore of the prior provider keys if
  `PersistSettings` fails (not a single DB transaction), legacy `AI_API_KEY`/`ARES_API_KEY` rows are deleted
  and the runtime is refreshed; providers without `apiKey` and the "custom…" input leave the key unchanged.
  When a session is
  active, the applied model (an argument or a picker
  choice) is also recorded in the session's active branch as a `model_change` with the resolved primary-role
  values (`Roles.PrimaryRole()`): provider, model and base URL — including the provider default base URL and a
  role-level base URL from env/roles.json (a recording error is shown but does not roll back the global
  setting). If
  `models.json` fails to load, a localized error is shown and the menus work on built-in presets. In
  line mode `/model <arg>` applies the same way (on the loaded list, with the same role
  override warning and the `model_change` recording when a session is active, with the same resolved
  primary-role values; a `models.json` load error is
  printed and built-in presets are used), and `/model` without an
  argument prints the effective model of the current session's selected agent (same
  `sessionModelLabelFor` logic as the fullscreen header/settings; fallback to the global config without a
  session/model). `/tree` shows a `model_change` reset marker (`reset: true`) as the localized
  `model: reset` / `модель: сброс` instead of an empty `model: /`.
- **`/thinking [minimal|low|medium|high|xhigh|max|off]`**: without an argument (fullscreen mode) — a picker
  "(unset) / minimal / low / medium / high / xhigh / max";
  `minimal`/`low`/`medium`/`high`/`xhigh`/`max` write `ARES_REASONING_EFFORT`, `off`/`none`/`unset` (and the
  "(unset)" item) delete the key; an unknown level is an error. In line mode `/thinking <arg>` applies the
  same way and without an argument prints the current level. When a session is active, the applied level (an
  empty one when unset) is also written to the active branch as a `thinking_level_change`.
- **`/agent [list | <name>]`**: the session's saved role (`Session.Role`) is its agent. In all modes only
  primary-capable agents can run a session (`IsPrimaryRole`: the role exists with mode `primary` or `all` —
  hidden primary agents are allowed, `plan`/`build`/`orchestrator_smart`/`orchestrator` are allowed;
  subagent-only agents such as `worker`/`reviewer` are rejected with a localized error). Switching goes
  through `Runtime.SwitchSessionAgent`: it persists the new role in the session (`UpdateSession`, `updated_at`
  bumped) and appends a `model_change` reset marker (`reset: true`) to the active branch, resetting inherited
  session-level `/model`/`/thinking` overrides (history messages are kept; the reset entry is not a model
  message) so following turns run under the new agent with its real model/effort; a later explicit
  `/model`/`/thinking` records a new override that works again. Selecting the same agent writes nothing.
  See "Session-level model and thinking" in [sessions.md](sessions.md); `/session details`. New sessions
  still start with the default agent (`rt.Primary`,
  `orchestrator_smart` unless `default_agent` changed). While a turn is running (including while it
  waits for an `ask_user` answer), `/agent` and `Shift+Tab` show the busy status (`tui.fs.busy`) and do
  nothing (the question stays active).
  - Fullscreen `/agent` without an argument — or `Shift+Tab` — opens the "Agent" dialog: items are the
    non-hidden primary-capable agents (`PrimaryAgents()`, the current one marked `✓ `; description = model ·
    reasoning effort summary + agent description; the model is shown as "provider/model" with the provider
    preset id, e.g. `deepseek/deepseek-flash`, not the connection API type), then "Agent settings…" and "Close". Selecting an agent
    switches the session agent (status/transcript `Session agent: <name>`); Esc closes the dialog.
  - "Agent settings…" lists all configured agents in `rt.Roles.Order` (including hidden and subagent
    agents; disabled agents are absent; description = mode · model · effort · agent description), then
    "+ Add agent…" (last item before "Back") → agent
    actions "Model and effort…", "System prompt…", "Permissions…", "Reset to default model", "Back", plus
    "Delete agent" for non-built-in agents only (see below). The
    "Permissions…" item (description "N tools") opens the read-only permissions view described below. The model picker has
    "Default (inherit)" first, then only models of connected visible providers and only visible models —
    the same rules as "Default model"/`/model`: `connectedVisibleProviders()`, the `ARES_SCOPED_MODELS`
    scope, UI-hidden models (`ui_hidden_models`) and `hidden: true` in `models.json` are skipped
    (`providers.ModelHiddenForPicker`); connected providers come in catalog order and the agent's current
    effective model (explicit agent model, else the global default) is marked `current`. There is no
    "Show hidden models" toggle and no `(hidden)` tag. Choosing a model opens the effort
    picker: "Default (not set)", minimal, low, medium, high, xhigh, max (the current level is marked). Esc in
    either picker cancels the whole change without writing. The same screens are reachable from `/settings`
    → "Agents"; there Esc/Back at every step returns to the previous screen and finally to `/settings`
    (never to the `/agent` dialog), while the `/agent` entry keeps returning to the agent dialog.
  - Saving writes `agents.json`: `agents.<id>.model = "preset/model"` and, when not default,
    `agents.<id>.thinking = <effort>`. "Default (inherit)" in the model picker and "Reset to default model"
    remove `model` and `thinking` from the agent entry (an agent entry that becomes empty is removed). After
    the write `PersistSettings(nil, nil)` reloads roles/config, so the next turns and dialog summaries use
    the new model/effort; if the reload fails, the previous file content is restored (a newly created file is
    removed), the error is shown and runtime roles stay unchanged. When the edited agent is the current
    session's agent, a `model_change` reset marker (`reset: true`) is appended to the session branch so the
    new agent model applies immediately (a reset error is shown without rolling back `agents.json`). If the
    active session's agent is no
    longer primary-capable after the reload, the previous file is restored, the previous config reloaded and
    the `tui.agent.reloadLostRole` error is shown; a backup-read error aborts before writing. Writing
    preserves other agents, top-level fields and `default_agent` (readable 2-space JSON without HTML
    escaping — `&`/`<`/`>` are preserved; map key order and indentation may change). File path: existing `ARES_AGENTS_FILE` → `<settingsDir>/agents.json` →
    `<dataDir>/agents.json`; if none exists, `<settingsDir>/agents.json` is created — note that creating
    `agents.json` switches from legacy `roles.json`-only semantics to `agents.json` precedence rules.
  - "System prompt…" (agent actions) opens "System prompt: <agent>": "View effective prompt" shows a
    read-only scrollable info dialog with the effective prompt — custom `agents.<id>.system` + runtime
    context (`roles.BuildSystemPrompt`) or the built-in default (pi-style base + role block, plus the
    evolution block when the ARES root is a repository; Enter/Esc closes and returns to the menu); "Edit custom prompt…" opens the external editor (`$VISUAL`/`$EDITOR`, `externalEditorFor`; starts
    with the current custom prompt, CRLF normalized to LF) and saves `agents.<id>.system`; empty or
    whitespace-only text resets the override; "Reset to default" (shown only when a custom prompt is set)
    removes `agents.<id>.system` (an empty agent entry is removed); "Back" returns to the agent actions.
    The agent actions item description is "default (built-in)" or "custom (agents.json)". Saving uses
    `roles.SetAgentSystemPrompt` (atomic 2-space write, creates the file when absent, preserves other
    fields) and the same `PersistSettings(nil, nil)` reload with file rollback and the lost-primary-role
    guard as the model editor; statuses `tui.agent.systemSaved` / `tui.agent.systemResetDone`;
    session-level model overrides are not reset (the prompt does not change the session model). Editor
    errors show `tui.editor.notConfigured` / `tui.editor.failed` (URL secrets masked) and reopen the menu;
    `agents.json` is not created on an editor error.
  - "+ Add agent…" (last item of the "Agent settings…" list, before "Back") opens a step-by-step creation
    wizard that writes `agents.<id>` into `agents.json`: 1) id — must be non-empty, without spaces or
    `/`/`\`, not a built-in agent and not already present in `agents.json` (localized errors; the typed
    value stays in the field on error); 2) description (optional); 3) mode — `primary`, `subagent` or
    `all`; 4) model — the same picker as "Default model": "Default (inherit)" first, then only models of
    connected visible providers and only visible models (with the empty agent name the effective model is
    the global one); 5) system prompt — required, edited in the external `$VISUAL`/`$EDITOR` editor
    (`externalEditorFor`, CRLF→LF); empty/whitespace text is an error, editor errors show
    `tui.editor.notConfigured` / `tui.editor.failed` (URL secrets masked) and reopen the step; 6) tools —
    presets "Like worker", "Like reviewer", "Like explore", "All tools (*)" (`"tools": ["*"]`) or
    "Choose tools manually…" — a toggle list `[ ]`/`[x]` of the available tools (built-in and
    integration/MCP from the registry) with "Done"; at least one tool is required; 7) `can_delegate` —
    asked only for `primary`/`all` ("Cannot delegate"/"Can delegate"); for `subagent` it is always `false`
    (the step is skipped); `hidden`/`disabled` are not asked; 8) confirmation with a summary (id, mode,
    model, tools, system prompt length, can_delegate) and "Save agent". Esc/"Back" returns to the previous
    step; Esc on the id step returns to the agent list. Saving calls `roles.AddAgent` (canonical 2-space
    atomic write, creates the file if absent, preserves other fields/agents/`default_agent`) →
    `roles.ValidateAgentsContent` on the candidate → `PersistSettings(nil, nil)`; on a validation or
    reload error the previous file content is restored (a newly created file is removed; an `AddAgent`
    error leaves the file unchanged because the write is atomic) and the error is shown; if the active
    session's agent is no longer primary-capable, the previous file is restored and
    `tui.agent.reloadLostRole` is shown. On any saving error the wizard is not closed: the entered data is
    kept and the confirmation step is reopened. The new agent appears immediately in the agent list, in `/agent`
    (when `primary`/`all` and not `hidden`), in pickers and in `ares roles`; status `tui.agent.add.created`.
  - "Delete agent" (agent actions, only for non-built-in agents — built-ins do not show the item) asks for
    confirmation ("Delete agent %q from agents.json?"); on "yes" `roles.DeleteAgent` removes
    `agents.<id>` from `agents.json` and `PersistSettings(nil, nil)` reloads roles with the same file
    rollback and lost-primary-role guard; success (the entry was really removed — `DeleteAgent` returns
    `true`) shows `tui.agent.deleted` and returns to the agent
    list; cancelling returns to the agent actions. Only the `agents.<id>` entry in `agents.json` is
    deleted: for an agent defined only in legacy `roles.json` (no entry in `agents.json`) no success is
    shown — `tui.agent.deleteNotInFile` tells to remove it from `roles.json`, the agent actions are
    reopened and neither the file nor the reload is touched. `roles.DeleteAgent` itself refuses built-in agents
    (`roles.error.agentBuiltinDelete`) and reports `false, nil` (no-op, the file is not created) when the
    file or entry is absent.
  - "Permissions…" (agent actions) opens a read-only scrollable info dialog "Permissions: <agent>"
    (Enter/Esc closes it and returns to the agent actions; nothing is written and `ares.db` is not created):
    the summary shows the agent, mode, read-only flag, `can_delegate`, `delegate_to` and the max delegation
    depth; "Tools (N):" lists the role's tools (`ToolsForRole`) plus `delegate (available at depth < N)`
    when `can_delegate` is set; "Not in the role's tools" lists registry tools outside the role's set;
    "Restrictions:" lists the role restrictions — for read-only roles (reviewer/plan/explore): `edit`,
    `self_config` apply, `go_sdk`/`evolution_setup` install, `task_set_projects`/`task_set_status`, and for
    read-only roles and `orchestrator_smart`/`orchestrator`: `self_branch` create/switch; the policy shows
    "Policy: N rules · read-only shell: <value>" (or "No rules: everything is allowed (taking the read-only
    role into account)" for an empty policy), then "Applicable rules (last match wins):" — policy rules whose
    `role` matches the agent (equal, `*` or wildcard) and whose `tool` covers at least one agent tool, in
    policy order, rendered as `#N tool · role=… · match=… → Allow/Ask/Deny` (with `· simple_only` when set);
    when rules exist but none applies — "No rules apply to this agent: everything is allowed (taking the
    read-only role into account)"; finally "Effective decisions:" shows every agent tool with its base
    policy decision (`Evaluate` without call arguments — so shell_exec of a read-only role starts with
    `ReadOnlyShell`) and marks applicable conditional rules (`match` other than `*` or `simple_only`):
    `conditional rules: #N Allow (match …, simple_only)` — they may change the decision depending on the
    call arguments.
  - Line mode: `/agent` (no argument) prints the agent list (current `*` marker, model/effort summary,
    description) plus the usage hint; `/agent list` prints the list only; `/agent <name>` switches the active
    session agent (requires an active session; unknown or not-primary agents print an error). There is no
    interactive model/effort editor in line mode — edit `agents.json` directly or use the fullscreen dialog.
  - Terminal decoding: `Shift+Tab` is recognized as CSI Z (`ESC[Z`), kitty CSI u (`ESC[9;2u`) and xterm
    modifyOtherKeys (`ESC[27;2;9~`); plain Tab remains completion.
- **`/evolution`**: both TUI modes; while a turn is running it shows the standard busy status and does
  nothing (input kept). In a release/production run it creates a NEW session titled "ARES evolution"
  (RU: «Эволюция АРЭС») with the primary role (`rt.Primary`), clears the transcript, switches to it (no
  confirmation) and shows the status/block hint to describe what should change. In a trial build
  (`trial.Status(rootDir).RunningFrom == "trial"`) it opens the evolution session recorded in the trial
  state (`session_id`): the id must exist and be primary-capable (same lookup as `ARES_OPEN_SESSION`);
  the transcript is loaded, the session becomes current with `autoTitle=false`, a status/block
  `Evolution session <id> opened` is shown. A missing/invalid/empty recorded id shows the localized error
  block `tui.evolution.noSession` (no new session is created; the current session stays).
- **Trial build startup choice**: when the TUI starts from the trial binary
  (`trial.Status(rootDir).RunningFrom == "trial"`) in phase `built` or `running`, the fullscreen TUI opens
  a modal select dialog titled "Trial build (vX, branch Y)" (missing version/branch parts are omitted; the
  plain title "Trial build" is used when both are missing) with three items in safe order: "Test" first
  (default selection — Enter/Esc = Test; fuzzy `t`+Enter also picks Test), then "Accept changes (merge &
  push, rebuild, restart)" and "Send for rework". Choosing Test (or Esc) closes the dialog and shows the
  status/block hint (trial mode; use `/evolution` to open the evolution session for fixes, `/agent` to
  choose an agent; restart ARES to return to production). Accept shows "Applying changes…" and runs
  `trial.Accept`; on error an error block is shown, the dialog is closed and the trial stays current; on
  success it requests a smooth restart into the production binary `bin/ares(.exe)` with
  `ARES_OPEN_SESSION` = the current session. Send for rework shows "Applying changes…" and runs
  `trial.Rework` (called from the trial binary it sets phase `reworked` and keeps the trial binary — note
  `trial_kept`; the binary and state are removed at the next start of the production TUI by
  `trial.Cleanup`); on error an error block is shown and the trial stays current; on success it requests a
  smooth restart into production with `ARES_OPEN_SESSION` = the evolution session recorded in the trial
  state (`session_id`, falling back to the current session when empty). After an accept/rework error the
  dialog is closed and retry is only by restarting ARES (same limitation as line mode). The startup dialog
  has priority over the update prompt at startup; it is deferred only by an already open dialog (e.g. the
  `--resume` picker) and shown once the dialog layer is free.
  Line mode: after the welcome/session open (and `ARES_OPEN_SESSION` handling) it prints the same title and
  the options `[1] Accept changes (merge & push, rebuild, restart)  [2] Test  [3] Send for rework`, prompts
  `Choice [2]: ` and reads one line; empty/`2` (and any other input) means Test, `1`/`a`/`accept` accepts,
  `3`/`r`/`rework` reworks. With non-interactive/piped stdin the prompt is skipped: a test hint is printed
  and the input is not consumed (normal processing continues). Accept/Rework print "Applying changes…" and
  on success request the restart and exit the input loop (the CLI then launches the new process); errors
  are printed to stderr and the normal loop continues. In line mode accept/rework errors do not re-open the
  prompt — restart ARES to retry.
- **Post-turn trial restart offer**: after a turn finishes in the fullscreen TUI (no dialog open, not
  running, not quitting, and NOT running from the trial binary), if `trial.Status(rootDir)` reports phase
  `built` with a valid `BuiltAt` timestamp newer than the TUI start time and this `BuiltAt` was not offered
  before, a confirm dialog "Trial build ready" asks whether to restart into the trial build (showing the
  version/branch when known). Yes requests a smooth restart into the trial binary `bin/ares-trial(.exe)`
  with `ARES_OPEN_SESSION` = the current session; No/Esc is remembered, so the same build is not offered
  again (a newer `BuiltAt` is offered again). Old/equal `BuiltAt` timestamps, phase `running`, invalid timestamps and running from the trial
  binary never trigger the offer. Line mode prints a one-time notice after the turn (no prompt) telling the
  user to restart ARES to try the build and use `/evolution` in the trial.
- **Provider presets reference** (used by `/settings` → Providers → Connect, fullscreen mode; the old
  `/login` wizard is replaced by the Connect flow described in "Providers menu" above):
  providers come from the presets in `internal/providers` and `models.json` (see
  [config.md](config.md); presets and `models.json` are lookup data only — endpoint, key hint, model
  list — not a live catalog):

  | id | API | Base URL | Models in the list | Key hint |
  |----|-----|----------|--------------------|----------|
  | `deepseek` | openai | `https://api.deepseek.com` | deepseek-flash (1 048 576 ctx / 393 216 out), deepseek-v4-pro (1 048 576 / 393 216) | required (https://platform.deepseek.com/api_keys) |
  | `openai` | openai | `https://api.openai.com/v1` | gpt-4o-mini (fast), gpt-4o, gpt-4.1-mini, gpt-4.1, o4-mini (reasoning), o3 (reasoning) | required (https://platform.openai.com/api-keys) |
  | `anthropic` | anthropic | `https://api.anthropic.com` | claude-sonnet-4-5, claude-haiku-4-5, claude-opus-4-1 | required (https://console.anthropic.com/settings/keys) |
  | `openrouter` | openai | `https://openrouter.ai/api/v1` | openai/gpt-4o-mini, anthropic/claude-sonnet-4.5, deepseek/deepseek-chat, google/gemini-2.5-flash | required (https://openrouter.ai/keys) |
  | `google` | openai | `https://generativelanguage.googleapis.com/v1beta/openai` | gemini-2.5-flash, gemini-2.5-pro (smart), gemini-2.5-flash-lite (fast) | required (https://aistudio.google.com/apikey) |
  | `groq` | openai | `https://api.groq.com/openai/v1` | llama-3.3-70b-versatile, llama-3.1-8b-instant (fast), deepseek-r1-distill-llama-70b (reasoning) | required (https://console.groq.com/keys) |
  | `mistral` | openai | `https://api.mistral.ai/v1` | mistral-large-latest, mistral-small-latest (fast), codestral-latest (code) | required (https://console.mistral.ai/api-keys) |
  | `xai` | openai | `https://api.x.ai/v1` | grok-3, grok-3-mini (fast), grok-4 | required (https://console.x.ai) |
  | `opencode-go` | openai | `https://opencode.ai/inference/go/openai/v1` | 34 chat models from the provider API with `limit.context`/`limit.output` and cost: kimi-k3 (default), deepseek-v4.1-flash, deepseek-v4-pro, deepseek-v4.1-flash-fast, glm-5.4, glm-5.3, glm-5.3-flash, glm-5.3-fast, gpt-6-luna, gpt-5.6-luna, claude-haiku-5-5, grok-4.7, mimo-v2.6-flash, mimo-v2.6-pro, minimax-m4, minimax-m3.1-flash, minimax-m3, qwen4-max, qwen3.8-max, qwen3.8-flash, qwen3.7-plus, kimi-k3.1-pro, kimi-k3.1-pro-fast, kimi-k3.2-flash, gemini-4-argon, hy4, hy4-flash, longcat-2.5, step-5, muse-ember-1.1, subq-savant-1.5, subq-savant-1.4, iceman-contributor-free, beam-contributor | required (https://opencode.ai/console; `OPENCODE_API_KEY` runtime fallback via KeyEnv, not saved to DB) |
  | `ollama` | openai | `http://localhost:11434/v1` | llama3.2, qwen2.5-coder, mistral | not needed (local) |
  | `lmstudio` | openai | `http://localhost:1234/v1` | local-model | not needed (local) |
  | `custom` | openai | typed in by hand | typed in by hand | not needed |

  Connect steps (provider → API key → Base URL → model → background probe) and the save/rollback rules are
  described in "Providers menu" above. Notes: the API key input is always shown (empty = keep the current
  stored/env key, or the provider `apiKey` from `models.json` when non-empty, or no key for local
  providers); keys are per endpoint bucket — Connect writes only the bucket of its final provider/base URL
  (the matched preset, or `custom` when the edited base URL no longer matches a preset), and an empty key
  input keeps the existing keys. For `opencode-go` the `OPENCODE_API_KEY` env fallback is used only when no
  explicit key and no stored named key exist for that provider; the key must be a Personal API key from
  OpenCode Console (`oc_sk_...`), not an OAuth login token — an invalid/expired/revoked key gets `401` and a
  valid key without an active Go subscription gets `403` (distinguished by the free usage pre-check before
  the chat probe). If `models.json` fails to load, a localized error is shown and the menu works on built-in
  presets. `/settings` is fullscreen-only: in line mode it prints a hint.
- **`/session [details|name|project|workspace|task|clone|fork|compact|export|copy]`**: without an argument
  in fullscreen mode — the session management menu: Details, Rename…, Projects…, Add workspace… (folder
  browser), Remove
  workspace…, Link tracker task…, Clone, Fork…, Compact, Export, Copy last answer, Revert file edits…,
  Close; in line mode —
  the current session details and the usage hint. Details show id, title, role, projects, task, linked
  named workspaces, explicit and
  effective workspaces (with lists), message count, usage (LLM calls, prompt/completion/total tokens,
  cache read/write, duration; tool calls and tool time when > 0; cost when > 0); when the active branch overrides the model or thinking, "session model: provider/model · base
  URL" (the provider is the preset id resolved by the api/base URL pair, e.g. `deepseek/deepseek-flash`,
  otherwise the API type; URL masked) and "session thinking: <level>" (or "(unset)") lines are added. Subcommands work in
  both modes (the `/session` usage error lists them):
  - "Revert file edits…" (fullscreen menu item, `Value: "revert"`) — lists session checkpoints newest first
    (time · files count, first file paths, `[partial snapshot]` mark); choosing one opens a confirmation
    dialog with a wrapped warning/body block (files restored/deleted, branch returns before the turn's
    message, partial-snapshot warning, up to 6 file actions + "… and N more files") and two buttons:
    "Revert files and session branch" / "Cancel". Esc or Cancel never changes files or the branch; on
    success the transcript is reloaded from the reverted branch and a summary block is added. With no
    checkpoints a plain localized message is shown (`No checkpoints yet — no tracked file edits in this
    session`). The number of built-in slash commands stays 14 (this is a menu item, not a command); see
    [sessions.md](sessions.md#snapshots-and-reverting-file-edits);
  - `details` — the details info dialog (fullscreen); prints the details in line mode;
  - `name [title]` — without an argument shows the current session title; with an argument it redacts
    secrets (`security.Redact`) and truncates the title to 200 runes, then renames the session (the title
    in the session metadata) and appends a `session_info` entry with that name to the active branch; a name
    that is empty after cleaning is an error without renaming;
  - `project [list | <name> | rm <name> | none]` — the same project link management as `/project`: in
    fullscreen without a further argument opens the toggle picker; `<name>` adds a project (several
    projects are allowed), `rm <name>` removes one, `none`/`-` detaches all, `list` prints the links; a
    bare `rm` without a name prints `tui.session.usage`;
  - `workspace add|rm <name|dir>` — attaches/detaches a named workspace (by registry name) or a raw session
    directory via the same logic as `/workspace add|rm` (a missing argument prints the `tui.session.usage`
    error; removing a raw directory when there are no explicit workspaces reports a message);
  - `task <source> <ref> [title...]` (`none` detaches) — link a tracker task (the old `/task`);
  - `clone` — clone the session (the old `/clone`);
  - `fork` — fork from a chosen user message (fullscreen message picker; line mode prints a fullscreen-only
    hint) (the old `/fork`);
  - `compact [instructions]` — compact the session history (the old `/compact`);
  - `export [path]` — export the current session (the old `/export`): the default directory is the
    session's first effective workspace when the runtime workspace was not given explicitly
    (`--workspace`/`ARES_WORKSPACE`), otherwise the runtime workspace; the default file is `<dir>/<session
    id>.html`. When the path extension is `.jsonl` (case-insensitive) — JSONL: the first line is the
    session header (`type: "session"`, id, title, role, `project` (legacy first-project mirror), `projects`
    (all linked project names), `workspaces` (explicit directories), `workspace_names` (linked named
    workspaces), created_at), followed by the
    visible messages of the active branch (as the model sees them, incl. the compaction summary); otherwise
    a standalone HTML file (dark theme, all data escaped). A relative path resolves against the default
    directory, an absolute path is allowed only inside the session's effective workspaces, the runtime
    workspace or the ARES root. The guard works on real paths: symlinks/junctions are resolved
    component-wise (`RealpathOfNearestExisting`), the target must stay inside a real root and must not land
    in the real data/knowledge dirs (`dataDir`/`knowledgeDir`); `.git` and `.env*` segments are checked
    relative to the deepest matched root (so a workspace under ancestors like `.env-backups`/`.gitlab-tools`
    can be exported). Parent dirs are created, the write is atomic; errors go to the transcript (URLs
    masked). `/session export x.jsonl` and `/sessions import x.jsonl` round-trip each other: header plus the
    visible messages of the active branch;
  - `copy` — copy the last non-empty assistant message of the current session to the system clipboard (the
    old `/copy`; an empty session gives the localized "no assistant message" error).

  Without an active session the command prints a message.
- **`/detail`** (fullscreen; also `Alt+D`): opens the session usage info dialog (see "Dialogs" above);
  works while a turn runs or an `ask_user` answer is pending, taking a fresh snapshot of the session and
  its subagent sessions from the usage file; line mode prints the same text.
- **`/help`**: in fullscreen mode an info dialog with the command list (14 built-ins and prompt templates,
  the `tui.help` block) and the multiline keys section (`tui.help.keys`, the old `/hotkeys`, one hotkey
  per line: main-screen keys including `Shift+Tab` for the agent dialog, `Alt+S` for the session
  switcher, `Alt+D` for the session details and `Ctrl+F — search/filter in dialogs`, plus select/confirm/
  input/info dialog keys, the `!<command>` shell mode (`\!` sends literal text), double Esc (open the
  session tree dialog), Ctrl+G (external editor `$VISUAL`/`$EDITOR`) and `F1 / Alt+7 — context help`);
  in line mode the command list, templates and the keys text are printed.
- **Moved commands** (typing one prints `/%s was moved: use %s` — `/name was moved: use /session name
  <title>`, etc.; both TUI modes; the 16 old names are also reserved, so a prompt template with such a
  name is ignored):

  | old command | new form |
  |-------------|----------|
  | `/new` | `/sessions new` |
  | `/import <path>` | `/sessions import <path>` |
  | `/use <id>` | `/sessions <id>` |
  | `/resume` | `/sessions` |
  | `/name <title>` | `/session name <title>` |
  | `/task <source> <ref> [title...]` | `/session task <source> <ref> [title...]` |
  | `/clone` | `/session clone` |
  | `/fork` | `/session fork` |
  | `/compact [instructions]` | `/session compact [instructions]` |
  | `/export [path]` | `/session export [path]` |
  | `/copy` | `/session copy` |
  | `/projects` | `/project` |
  | `/favorite [add\|rm <dir>]` | `/workspace favorite` |
  | `/login [provider]` | `/settings (Providers -> Connect)` |
  | `/logout` | `/settings (Providers -> List)` |
  | `/hotkeys` | `/help` |
- **`/project [list | <name> | rm <name> | none]`**: a session may link several projects. Without an
  argument in fullscreen — a toggle picker over active projects plus projects already linked to the
  session even if archived: rows `[x] name` / `[ ] name` with a `VCS · paths` description (and an
  `(archived)` suffix for archived ones); selecting a row toggles the link (adds or removes) and reopens
  the picker; extra rows "Detach all" and "Close". When the session has no choices at all (no active
  projects and none linked archived), the command prints the `tui.project.emptyHint` hint ("No active
  projects. Add or restore projects in /settings."). Line mode without an argument prints the
  `[x]`/`[ ]` list (`FormatProjectToggles`: active projects, plus linked archived ones when the session has
  them) and the usage line. Arguments work in both modes: `list` — info about the linked projects and the
  effective projects (task projects included); `<name>` — add a project link (additive; archived or unknown
  projects are rejected by storage); `rm <name>` — remove one link ("not linked" if absent); `none`/`-` —
  detach all projects. Absorbs the old `/projects` (list). Archived projects are rejected for new links
  unless already linked (`storage.project.archived`).
- **`/workspace [list | add <name|dir> | rm <name|dir>] | favorite add|rm|list`**: without an argument in
  fullscreen — a toggle picker over named registry workspaces (active plus linked archived ones):
  `[x] name` / `[ ] name` with the path as description and `(archived)` for archived ones; selecting a row
  links/unlinks the named workspace and reopens the picker; extra rows "Add directory…" (opens the folder
  browser to attach a raw session directory), "Detach all" (clears explicit directories and named links), "Details"
  and "Close". `list` (and the picker's "Details") opens the workspaces info: explicit session directories,
  linked named workspaces (`name — path`), effective workspaces and favorite directories (`FormatFavorites`)
  — an info dialog in fullscreen, text in line mode. `add <name|dir>` links the registry workspace when a
  workspace with that name exists (archived ones are rejected for new links — `storage.workspace.archived`),
  otherwise attaches the value as a raw session directory; `rm <name|dir>` detaches a linked named workspace
  when the name matches a linked one, otherwise removes the raw directory ("not attached" if absent).
  `favorite`/`favorites` list favorites (info dialog / text), `favorite add <dir>` / `favorite rm <dir>`
  add/remove a favorite directory (no active session needed; `favorite` is the old `/favorite`). The
  `/session workspace add|rm` subcommands use the same name-or-directory logic.
