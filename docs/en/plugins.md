# Plugins (JSON-RPC 2.0 over stdio)

Navigation: [Documentation index](../README.md) · [CLI and RPC](cli-rpc.md) · [TUI](tui.md) · [Configuration](config.md) · [MCP](mcp.md) · [Agent core](../en/agent.md)

ARES stays a single portable Go binary (no cgo, no DLL, no runtime services). Extensibility beyond
compiled-in integrations and MCP servers is provided by **plugins**: separate executable files (written in any
language) that ARES starts as child processes and talks to over **stdin/stdout using JSON-RPC 2.0**, one JSON
message per line (UTF-8, no `Content-Length` framing). A plugin exposes tools (visible to the agent as
`plugin_<plugin-id>_<tool>`), an optional system-prompt fragment and optional skills.

## Installation and layout

Plugins live in the settings directory (`~/.ares` by default, overridden by `ARES_HOME`):

```
<settings dir>/plugins/<plugin-id>/
    plugin.json            # manifest (required)
    <executable>           # command, relative to the plugin directory
    skills/<skill>/SKILL.md  # optional plugin skills (any depth)
```

- `<plugin-id>` is the directory name and must match `^[a-z0-9][a-z0-9_-]{0,63}$` (lowercase letters, digits,
  `_`, `-`).
- Directory entries are processed in sorted name order (deterministic).
- Symlinked/junction plugin directories are skipped silently.
- A directory without `plugin.json` produces a warning `Plugin: plugin <id>: plugin.json not found`.
- An invalid id warns only when the directory contains `plugin.json`
  (`invalid plugin id (allowed: a-z, 0-9, _, -)`), otherwise it is skipped silently.
- Invalid JSON in `plugin.json` warns `invalid plugin.json: <err>` (secrets redacted, shortened).

## Manifest (`plugin.json`)

```json
{
  "name": "Ponytail",
  "description": "Example plugin",
  "version": "1.0.0",
  "command": "ponytail.exe",
  "args": ["--stdio"],
  "env": {"PONYTAIL_API_KEY": "secret-value"},
  "timeout_ms": 60000,
  "enabled": true
}
```

Fields:
- `name`, `description`, `version` — optional metadata. Values returned by the plugin's `initialize` response
  override the manifest; the fallback chain for the name is `initialize.name` → manifest `name` → plugin id.
- `command` — **required**, a path to the executable **relative to the plugin directory**. Absolute paths and
  paths escaping the plugin directory (`..`) are rejected (`Plugin: plugin <id>: command must be relative to
  the plugin directory`); a missing file or a directory warns `command not found: <command>`. No shell is
  involved: `args` are passed as separate arguments.
- `args` — array of strings passed to the command as-is.
- `env` — extra environment variables added on top of ARES's inherited process environment (sorted by key).
  Values of secret-looking keys (name contains `API_KEY`, `TOKEN`, `SECRET` or `PASSWORD`, value length ≥ 4)
  are registered with `security.RegisterSecret` and masked in ARES output/errors.
- `timeout_ms` — per `tools/call` timeout in milliseconds: default `60000`, clamped to `1000..600000`.
- `enabled` — optional boolean; `false` disables the plugin silently (it is not started).
- Unknown JSON fields are ignored.
- An empty `command` warns `command is required`.

The plugin process runs with the plugin directory as its working directory, inherits ARES's full process
environment (including `AI_API_KEY`/`ARES_API_KEY`, `ARES_*` and any other secrets) and is **not sandboxed**.

## Startup, warnings and lifecycle

- Plugins are discovered and connected at startup (`app.New`, before roles are loaded), in plugin id order.
- A problem with one plugin becomes a startup warning `Plugin: <text>` (localized via the i18n key
  `plugin.warn.plugin`, secrets redacted, URLs masked) and the other plugins keep loading. The plugin's tools
  are simply absent. Typical warnings: missing/broken manifest, missing command, startup failure, a process
  that exits before answering `tools/list`, invalid `tools/list` result.
- An absent `<settings dir>/plugins` directory (or an empty settings dir) is not an error and produces no
  warnings.
- Connections are closed when ARES exits (`run`, `rpc`, TUI, `web`); a runtime construction failure after
  connecting closes them too. `Manager.Close` is idempotent.
- `ares eval` builds the runtime with `app.Options.DisablePlugins: true`: plugins are neither discovered nor
  started (`Runtime.Plugins == nil`), no `plugin_*` tools are added, and `plugin_*` names are additionally
  filtered out (defense in depth).

## Protocol

Newline-delimited JSON-RPC 2.0 over the plugin's stdin/stdout (one JSON object per line, UTF-8). stderr is
not parsed: up to 4 KiB are kept and included (redacted, first 500 runes) in connection-closed error details.
Each message line may be up to 4 MiB.

Client-to-plugin messages are JSON-RPC requests (`{"jsonrpc":"2.0","id":N,"method":"...","params":{...}}`)
with integer ids starting from 1. Plugin messages:
- a response has the same `id` and either `result` or `error` (`{code, message}`); an unknown id is ignored;
- a message with a non-empty `method` is a plugin→ARES notification (no `id`, ignored) or request (has `id`,
  answered with JSON-RPC error `-32601`, `method not supported: <method>`);
- empty lines are ignored; an invalid JSON line fails all pending requests and closes the read loop.

Methods (ARES sends `initialize`, `tools/list`, `prompt` in this order):

### `initialize` (optional)

ARES sends `params: {"client":"ares","version":"<ARES version>"}` together with `tools/list` (it does not
block on `initialize`). The result is optional metadata:
`{"name":"...","version":"...","description":"..."}`, which overrides the manifest metadata. A JSON-RPC error
(including `-32601`), a timeout or a broken result is ignored — metadata falls back to the manifest.

### `tools/list` (required)

Sent with `params: {}`. The result (awaited up to 10 s for the whole handshake, bounded by the caller context)
is either a JSON array:

```json
[{"name":"echo","description":"Echo text","parameters":{"type":"object","properties":{"text":{"type":"string"}}}}]
```

or an object `{"tools":[...]}` (also accepted). Validation:
- `name` is trimmed; empty names are skipped;
- `parameters` must be a JSON object schema; an empty/invalid/non-object value falls back to
  `{"type":"object","properties":{}}`;
- at most 100 tools per plugin (extra entries are dropped).

A JSON-RPC error, timeout, dead process or invalid result means the plugin is **not loaded** (warning).

### `tools/call` (required)

`params: {"name":"<tool>","arguments":{...}}` (arguments default to `{}`). ARES awaits the result up to the
manifest `timeout_ms`. The result shape:

```json
{"content":"text output","isError":false}
```

- empty/`null` result → empty output (`(no output)` in ARES);
- an unparsable result or a non-string `content` → tool error `plugin <id>: tools/call: invalid result: ...`;
- `isError: true` → tool error with `content` as the message (empty → `plugin tool returned an error`);
- `content` is redacted (`security.Redact`) and truncated to 30 000 runes;
- timeout → tool error `plugin <id>: timeout calling <tool>` (wraps `context.DeadlineExceeded`);
- a JSON-RPC error → `plugin <id>: <message>` (redacted, ≤500 runes);
- a dead process → `plugin <id>: connection closed: <stderr excerpt>` (no automatic restart).

### `prompt` (optional)

`params: {}`; result `{"text":"..."}`. The text is redacted and cut to 4000 runes; empty/whitespace text means
no prompt. It is appended to the system prompt (after integration prompts, cached per runtime). A JSON-RPC
error, timeout or broken result means no prompt.

**Optional method timing:** after `tools/list` succeeds ARES waits for `initialize` and `prompt` responses with
a shared budget of ~1 s. A plugin that implements them (or answers `-32601` immediately) adds no delay; a
plugin that silently ignores them adds ≤1 s to startup. Implement the methods you support, and answer
`-32601` (`method not found`) for unsupported methods.

### `shutdown` (optional notification)

When ARES stops a plugin it sends the notification `{"jsonrpc":"2.0","method":"shutdown"}` (no id), then
closes the plugin's stdin, waits up to 1 s for a graceful exit and kills the process if it is still running
(then waits up to 5 s for exit). After `Close`, tool calls fail with a connection-closed error.

## Tool names and availability

- ARES tool name: `plugin_<plugin-id>_<tool>`. Characters outside `[A-Za-z0-9_-]` become `_`; names longer
  than 64 characters are cut with a deterministic `_<sha1[:6]>` suffix (hash of `<plugin-id>/<tool>`);
  collisions use the same suffix scheme (`_<sha1[:6]>`, then `_<sha1[:6]>_2`, `_3`, …).
- Description: the plugin's description, or `Plugin <id> tool <name>` when empty.
- Default execution mode is `parallel` (`ExecutionMode` empty); plugin tools are **not** in the parallel-safe
  subagent allowlist.
- Availability: like integration/MCP tools, plugin tools are available to all roles without an explicit
  `tools` list in `agents.json` and with `"tools": ["*"]`. The `explore` subagent **never** receives any
  `plugin_*` tool (even if explicitly listed in its `tools`).
- Strict `agents.json` `tools` allowlist (`ToolsStrict`): only exact `plugin_*` names listed and prefix
  patterns `plugin_<prefix>*` (the prefix before `*` is matched literally, include `_`: `plugin_ponytail_*`);
  other plugin/integration/MCP tools are not added automatically. Explicit `plugin_*` names/patterns are
  tolerated by validation even when the plugin is absent.
- `--tools <list>` (run/tui/web/rpc) accepts `plugin_*` names (they are not validated against the registry).

## Plugin skills

Skills packaged with a plugin are discovered in `<settings dir>/plugins/<plugin-id>/skills/**/SKILL.md`
(symlinked plugin/skills directories are skipped) with source `plugin`. Priority by skill name:
user skill → plugin skill → project skill (later overrides earlier). They are advertised in the system prompt
and loaded via `skill_read` like any other skill.

## CLI: `ares plugins [list] [--json]`

```
ares plugins [list] [--json]
```

Lists discovered plugins: id, name, version, description, tool names (`plugin_<id>_<tool>`) and whether a
prompt is present, plus warnings. Exit code 0 (even with warnings); 1 only for an unknown argument.
`--help`/`-h`/`help` prints usage and exits 0.

Example output:

```
Plugins (1):
- ponytail — Ponytail 1.0.0: Example plugin
  tools (2): plugin_ponytail_ping, plugin_ponytail_echo
  prompt: yes
```

`--json` prints `{"plugins":[{"id":"ponytail","name":"Ponytail","version":"1.0.0","description":"Example plugin","dir":"...","tools":["plugin_ponytail_ping","plugin_ponytail_echo"],"prompt":true}],"warnings":[]}`.

## Security

Plugins are **trusted code**: they run as your user, inherit ARES's full environment (including API keys),
and are not sandboxed. Only install plugins you trust. Even so, ARES masks secrets in plugin output, error
messages, stderr excerpts and startup warnings (`security.Redact`, `security.MaskURLSecrets`), registers
secret-named `env` values for masking, and never passes plugin stderr raw.

Limits: ≤100 tools per plugin, 64-character tool names, 30 000-rune tool output, 4000-rune prompt, 4 KiB
stderr buffer, 4 MiB message line, `timeout_ms` 1000..600000 ms (default 60000), 10 s handshake.

## Example plugin (Python)

`plugin.json`:

```json
{
  "name": "Pony",
  "command": "pony.py",
  "args": [],
  "version": "1.0.0"
}
```

`pony.py`:

```python
import json, sys

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    msg = json.loads(line)
    method = msg.get("method", "")
    mid = msg.get("id")
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": mid, "result": {"name": "Pony", "version": "1.0.0"}})
    elif method == "tools/list":
        send({"jsonrpc": "2.0", "id": mid, "result": [
            {"name": "echo", "description": "Echo text",
             "parameters": {"type": "object", "properties": {"text": {"type": "string"}}}}
        ]})
    elif method == "tools/call":
        p = msg.get("params", {})
        if p.get("name") == "echo":
            text = (p.get("arguments") or {}).get("text", "")
            send({"jsonrpc": "2.0", "id": mid, "result": {"content": text, "isError": False}})
        else:
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32602, "message": "unknown tool"}})
    elif method == "prompt":
        send({"jsonrpc": "2.0", "id": mid, "result": {"text": "Use the echo tool to repeat text."}})
    elif method == "shutdown":
        break
    elif mid is not None:
        send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32601, "message": "method not found"}})
```

## Limitations

- JSON-RPC 2.0 over stdin/stdout only; no batch arrays, no HTTP transport;
- tools, one optional prompt fragment and skills; no resources/sampling/roots or other MCP features;
- no automatic restart after a plugin crashes; subsequent tool calls fail until ARES restarts;
- plugin processes are killed on exit (grandchildren spawned by a plugin are not explicitly killed; a wait
  delay prevents ARES from hanging on inherited pipes).
