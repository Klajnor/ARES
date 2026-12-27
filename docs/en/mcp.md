# MCP client (stdio servers)

Navigation: [Documentation index](../README.md) · [CLI and RPC](cli-rpc.md) · [TUI](tui.md) · [Configuration](config.md) · [Agent core](agent.md)

ARES can connect to external MCP (Model Context Protocol) servers over stdio and expose their tools to
roles without an explicit `tools` list in `agents.json`. Configuration lives in `<settings dir>/mcp.json`
(usually `~/.ares/mcp.json`; the settings dir is overridden by `ARES_HOME`).

## Configuration (`mcp.json`)

```json
{
  "servers": {
    "my-tools": {
      "command": "node",
      "args": ["C:/tools/mcp-server/index.js"],
      "env": {"MY_TOOLS_KEY": "value"},
      "cwd": "tools",
      "timeout": 60
    }
  }
}
```

Fields of a server entry:
- `command` (required, non-empty) — executable to spawn (no shell; `args` are passed as separate arguments);
- `args` — array of strings;
- `env` — map of extra environment variables added to the inherited process environment of the child.
  Warning: an MCP server inherits ARES's full process environment, including `AI_API_KEY`/`ARES_API_KEY`,
  `ARES_*` and any other secrets; only run MCP servers you trust;
- `cwd` — working directory; a relative path is resolved from the settings dir (an absolute path is used
  as-is);
- `timeout` — per tool call timeout in seconds: default 60 (`0` or omitted), clamped to `1..600`;
- server name keys must match `^[a-zA-Z0-9_-]{1,32}$`;
- unknown JSON fields are ignored.

## Loading and validation

- MCP is disabled (no error, no warning) only when the settings dir is empty, `mcp.json` is missing, or the
  file is `{}` or `{"servers":{}}`.
- Invalid JSON, a bad server name or an empty `command` is a configuration error: ARES prints a startup
  warning `MCP config error: …` (localized, secrets redacted, URLs masked) and starts without any MCP tools.
  An empty (0-byte) or whitespace-only `mcp.json` is invalid JSON, so it produces this config error warning
  rather than being treated as disabled.
- If a single server fails to start or initialize, ARES prints a warning `MCP: mcp <server>: …` (localized,
  redacted) and keeps connecting the other servers.
- Servers are connected sequentially in sorted name order at startup, before roles are loaded, so MCP tools
  are visible to the role tool matrix.
- Warnings are written to stderr at startup (headless `run`/`rpc`, `web`, line/fullscreen TUI); they do not
  abort the command.
- Child server processes are closed when ARES exits (`run`, `rpc`, TUI, `web`); a runtime construction
  failure after connecting also closes them. `Manager.Close` closes all server clients in parallel.

Connection details: newline-delimited JSON-RPC 2.0 over the server's stdin/stdout, `initialize`
(`protocolVersion: "2025-03-26"`, `clientInfo: {name: "ares", version}` — the ARES version or `"dev"`),
`notifications/initialized`, then `tools/list` following `nextCursor` pages (a repeated cursor is an error).
The initialization and `tools/list` phase has a 20 s timeout. Server requests to the client are answered
with JSON-RPC error `-32601` (method not supported); server notifications are ignored.

## Tool exposure

- ARES tool name: `mcp_<server>_<tool>`. Characters outside `[A-Za-z0-9_-]` are replaced with `_`; names
  longer than 64 characters are cut to 57 characters and get a deterministic `_<sha1[:6]>` suffix (the hash
  is taken from `<server>/<tool>`). A collision within the runtime renames a name using the same
  deterministic scheme: the first colliding name gets `_<sha1[:6]>`, a second collision
  `_<sha1[:6]>_2`, then `_<sha1[:6]>_3`, and so on.
- Description and input schema come from the server; an empty description falls back to
  `MCP tool <server>/<name>`, an invalid/missing schema falls back to
  `{"type":"object","properties":{}}`.
- MCP tools are available to all roles automatically (like integration tools) when the role has no explicit
  `tools` list in `agents.json`; `"*"` covers all tools (still excluding the reserved `delegate`). An
  explicit `tools` list in `agents.json` is a strict allowlist (`RoleConfig.ToolsStrict`): only exact
  `mcp_<server>_<tool>` names listed and prefix patterns `mcp_<prefix>*` are exposed (the prefix before `*`
  is matched literally — include `_` for a server: `mcp_github_*`, not `mcp_github*`), other MCP/integration
  tools are not added. Explicit `mcp_*` names/patterns are tolerated even when the server is
  absent/unavailable — the tool is simply absent from the role; any other unknown tool name still fails
  validation.
- Default execution mode is `parallel`.

## Tool calls

- Arguments are sent as `tools/call` `{name, arguments}`; result `content` items are joined with `\n`:
  `text` → its text, `image` → `[image <mime>]` (or `[image]` without mime), `resource` →
  `[resource <uri> <mime>]` (empty parts omitted), any other type → `[<type>]` (`[unknown]` when empty).
- `isError: true` becomes a tool error with the joined text (an empty one becomes `tool returned an error`).
- Empty output becomes `(no output)`.
- The result is redacted (`*_API_KEY`, `*_TOKEN`, … and registered secrets, including secret `env` values
  from `mcp.json` whose keys contain `API_KEY`, `TOKEN`, `SECRET`, `PASSWORD`) and truncated to 16000 characters.
- A JSON-RPC error response becomes an error `mcp <server>: <message>`; a timeout becomes
  `mcp <server>: timeout calling <tool>`; a closed connection becomes
  `mcp <server>: connection closed[: <stderr excerpt>]`: the server's stderr is captured up to 4 KB, the full
  buffer is redacted first and only then trimmed/cut (rune-safe) to the first 500 characters (head).
- Timeout per call is the server's `timeout` (default 60 s).

## Limitations

- stdio transport only: HTTP/SSE endpoints and remote URLs are not supported;
- tools only: MCP resources, prompts, sampling and roots are not supported; server→client requests are
  answered with method-not-found (`-32601`) and server notifications are ignored;
- no OAuth or other MCP authentication handling — pass any needed credentials via the server `env`;
- on exit ARES closes the server's stdin, waits briefly and then kills the server process; grandchild
  processes spawned by the server are not explicitly killed (a wait delay prevents ARES from hanging on
  inherited pipes). `Manager.Close` closes all clients in parallel, but this does not cover grandchildren.
