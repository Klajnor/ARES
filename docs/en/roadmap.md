# Roadmap

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [CLI and RPC](cli-rpc.md) · [Configuration](config.md) · [Sessions](sessions.md) · [Self-update](evolution.md)

A living document: what ARES would like to do next, drawing on the most useful ideas from Pi and
OpenCode. Priorities and order may change — these are not promises or deadlines, just a working guide
for planning the next evolution branches.

## How to read

- **P1** — quick wins (S): small changes with high value per effort.
- **P2** — medium (M): visible features that touch several files and need UX design.
- **P3** — large (L): architectural work worth starting only after P1/P2.
- Each item names the source of inspiration (Pi or OpenCode) in brackets.

ARES principles that bound the choice of features:
- one portable Go binary with no external dependencies: standard library + `modernc.org/sqlite`, no new
  dependencies are added;
- i18n: EN and RU kept in sync (key parity), user-facing strings localized;
- offline tests only: `httptest`/temp dirs/local git and Go, no network;
- path guards (`.git`, `.env*`, `node_modules`, `data`) and secret redaction are never weakened;
- user questions (`ask_user`) are optional only, never mandatory at startup;
- settings live where they already do (`agents.json`, `models.json`, the settings DB, env).

## Done (December 2026)

A checklist of what is already shipped — so it is not planned again:
- offering to connect a provider on first launch (TUI and CLI);
- `max_steps` defaults to `0` — no step limit;
- history sanitizer (orphaned tool_calls) and interrupted tool results on cancel;
- separate `self_checks` timeouts: build/vet 5 min, test 20 min;
- dialogs ~85% of the screen;
- context usage line in the footer and the `ARES_STATUS_CONTEXT` variable;
- session stats (tokens/cache, LLM and tool time, cost when returned): a summary line after a turn,
  `/detail` and `Alt+D`;
- `ask_user` with answer options (select dialog, "Custom answer…", `Ctrl+E`);
- new `/tree` view: branching, roles, search, filters (`Ctrl+O`), fold;
- Far Manager-style mouse support (`ARES_MOUSE`);
- cross-process session activity (sidecar + footer and picker badges);
- faster tests (~258 → ~90 s) and flake fixes;
- window title (OSC 0), tab progress (OSC 9;4) and a bell when a background turn finishes;
- new sources (`evolution_setup`) picked up from the next turn without restarting ARES.

## P1 — quick wins (S, high value / effort)

- **Transcript search** in the fullscreen TUI (`Ctrl+F` or `/find`, jump between matches, highlight) — Pi.
- **Input editor**: undo/redo (`Ctrl+Z` / `Ctrl+Y`), word movement (`Alt+←`/`Alt+→`), yank
  (`Ctrl+Y`/`Alt+Y`), delete word forward (`Alt+D`; note `Alt+D` currently opens `/detail`) — Pi,
  OpenCode.
- **Message queue**: return the queue to the editor (`Alt+↑`), a small queue manager — Pi, OpenCode.
- **Collapsible blocks**: thinking (`Ctrl+T`), tool output (`Ctrl+O`), a verbosity choice — Pi, OpenCode.
- **`/btw <question>`** — a side question over the session context without changing history or the
  running turn — OpenCode.
- **Command templates with metadata** (frontmatter: `description`/`agent`/`model`) and shell blocks —
  OpenCode, Pi.
- **`/init`** — generate or update `AGENTS.md` from the current repository — OpenCode, Claude Code,
  Codex.
- **Format-on-edit** — auto-format (`gofmt` and other formatters) after file edits — OpenCode.
- **Attachments**: paste an image from the clipboard, `@file#20-45` references, PDF, attachment
  previews — Pi, OpenCode.
- **Model picker**: favourite and recent models (`F2`), per-model thinking — Pi, OpenCode.
- **Sessions**: pinning, sorting and filtering in the picker, quick slots 1–9 — OpenCode, Pi.

## P2 — medium (M)

- **Tool permissions and approvals**: allow/ask/deny rules for tool calls, autoaccept mode — Pi,
  OpenCode.
- **Turn undo with file rollback**: change snapshots, `/undo` or `/rewind` — OpenCode, Pi.
- **Diff viewer in the TUI**: `/diff` — review the current session's changes fullscreen.
- **Configurable keybindings**: `keybindings.json` in the settings dir.
- **`/reload`** — hot reload of skills, prompts, themes and `AGENTS.md` without a restart.
- **Nested `AGENTS.md`** and project trust confirmation.
- **Themes**: custom JSON themes and the system theme (`mode: system`).
- **Compaction**: a dedicated model, background run, limits.
- **Background subagents** and a task panel.
- **Git worktrees per session**.
- **Background shell jobs** and a terminal panel.

## P3 — large (L)

- **User hooks/plugins**: extensions with `tool_call` gates, custom commands and tools (the plugin
  system is deliberately deferred today).
- **LSP diagnostics** as feedback for the agent and the editor.
- **OAuth subscriptions** — deliberately not ported from Pi; revisit only if there is demand.
- **Code Mode** — run scripts instead of a series of separate tool calls.
- **`/share`** — export a session (file/page) to hand to colleagues.

## Deliberately out of scope / constraints

- No new dependencies: stdlib + `modernc.org/sqlite` only.
- No mandatory user questions at startup; hints and offers stay optional.
- Tests stay offline; features that cannot be checked without the network are tested with fakes/`httptest`.
- Path guards and secret redaction cannot be disabled by config.

## Sources

- Pi documentation: <https://github.com/earendil-works/pi> (`packages/coding-agent/docs`).
- OpenCode documentation: <https://opencode.ai/docs>.
- The Pi and OpenCode feature lists are re-checked against their current versions when planning each
  branch: some items may already exist there in a different form or may have been removed.
