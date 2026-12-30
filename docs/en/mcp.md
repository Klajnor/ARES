# MCP client (stdio and streamable HTTP)

Navigation: [Documentation index](../README.md) · [CLI and RPC](cli-rpc.md) · [TUI](tui.md) · [Configuration](config.md) · [Agent core](agent.md)

ARES can connect to external MCP (Model Context Protocol) servers over **stdio** (a local child
process) and **streamable HTTP** (a remote or local HTTP endpoint) and expose their tools to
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
    },
    "remote-api": {
      "type": "http",
      "url": "https://mcp.example.com/mcp",
      "headers": {"Authorization": "Bearer ${MCP_REMOTE_TOKEN}"},
      "timeout": 60
    }
  }
}
```

Fields of a server entry:
- `type` (optional) — `"stdio"`, `"http"` or `"streamable-http"` (case-insensitive; `"http"` and
  `"streamable-http"` are synonyms for the MCP **streamable HTTP** transport). When `type` is omitted,
  the transport is auto-detected: a non-empty `url` selects HTTP, otherwise stdio (even then `command`
  and `url` cannot be set together). An unknown `type` is a configuration error. `type` is optional for
  stdio (`"type": "stdio"` is accepted);
- `command` — executable to spawn for **stdio** (no shell; `args` are passed as separate arguments);
  required and non-empty for stdio. For HTTP it must be absent/empty: specifying both `command` and
  `url` is a configuration error (including `type: "http"` with `command`, or an auto-typed entry with
  both fields);
- `args` — array of strings (stdio only);
- `env` — map of extra environment variables added to the inherited process environment of the child
  (stdio only). Warning: an MCP server inherits ARES's full process environment, including
  `AI_API_KEY`/`ARES_API_KEY`, `ARES_*` and any other secrets; only run MCP servers you trust. HTTP
  servers do not receive `env` or the ARES process environment — values needed in headers are
  substituted explicitly via `${ENV}`;
- `cwd` — working directory (stdio only); a relative path is resolved from the settings dir (an absolute
  path is used as-is);
- `url` — absolute URL with scheme **`http` or `https`** and a non-empty host (HTTP only; any other
  scheme or a missing host is a configuration error). The raw `url` is never included in configuration
  error messages (userinfo/query secrets are not printed);
- `headers` — map of extra HTTP headers (**HTTP only**; ignored for stdio). Values support `${ENV}`
  references (the braced form only, env name `[A-Za-z_][A-Za-z0-9_]*`) expanded from ARES's process
  environment on **every HTTP request** (not only at startup); a missing variable expands to an empty
  string, while any other `$` (`$NAME` without braces, `$1`, `$$`, a lone `$`) is kept literally — a token
  containing `$` is not corrupted. Values of environment variables mentioned in headers, values of
  secret-looking headers (`Authorization`, `key`, `token`, `secret`, `password`, `cookie`, …) and tokens
  after `Bearer `/`Basic ` prefixes are registered with `security.RegisterSecret` (length ≥ 4) and
  masked by `security.Redact` in errors and startup warnings; `headers` values are never printed in
  `mcp.json` error messages. Protocol headers `Content-Type: application/json`,
  `Accept: application/json, text/event-stream` and the server-issued `Mcp-Session-Id` are always set by
  the client **after** the user headers, overriding same-named entries from `headers` (a `mcp.json`
  cannot spoof the session through them);
- `timeout` — per tool call timeout in seconds (shared by stdio and HTTP): default 60 (`0` or omitted),
  clamped to `1..600`. It bounds one `tools/call`; the `initialize` + `notifications/initialized` +
  `tools/list` phase (and a session re-initialization) has its own 20 s limit (`initTimeout`, or the
  remaining call context for a re-init);
- server name keys must match `^[a-zA-Z0-9_-]{1,32}$`;
- unknown JSON fields are ignored.

Security note: stdio servers inherit the full ARES process environment, so run only servers you trust;
HTTP servers receive only the headers listed in `headers` plus the protocol headers — no ARES process
environment and no `env` values are sent. Use **`https`** for remote servers (plain `http` sends
tokens/headers in clear text; `http://127.0.0.1` is fine for local bridges). Prefer `${ENV}` references
over literal tokens in `mcp.json` (`mcp.json` itself is not encrypted).

## Loading and validation

- MCP is disabled (no error, no warning) only when the settings dir is empty, `mcp.json` is missing, or the
  file is `{}` or `{"servers":{}}`.
- Invalid JSON, a bad server name, an empty `command` (stdio), an unknown `type`, `command`+`url`
  together, `type: "stdio"` with `url`, or an `url` that is not `http`/`https` with a host is a
  configuration error: ARES prints a startup warning `MCP config error: …` (localized, secrets redacted,
  URLs masked) and starts without any MCP tools. An empty (0-byte) or whitespace-only `mcp.json` is
  invalid JSON, so it produces this config error warning rather than being treated as disabled.
- If a single server (stdio **or** HTTP) fails to start/connect, to complete `initialize` (e.g. an
  unreachable host, HTTP 401/403/404/500 at startup) or `tools/list`, ARES prints a warning
  `MCP: mcp <server>: …` (localized, redacted, URLs masked) and keeps connecting the other servers.
  Tools of the failed server are simply absent.
- Servers are connected sequentially in sorted name order at startup, before roles are loaded, so MCP tools
  are visible to the role tool matrix.
- Warnings are written to stderr at startup (headless `run`/`rpc`, `web`, line/fullscreen TUI); they do not
  abort the command.
- Connections are closed when ARES exits (`run`, `rpc`, TUI, `web`); a runtime construction failure
  after connecting also closes them. `Manager.Close` closes all clients (stdio processes and HTTP
  clients) in parallel through `mcpConn.Close`; `Runtime.Close` is idempotent. `ares eval` passes
  `app.Options.DisableMCP: true`: **neither stdio nor streamable HTTP MCP servers are started or
  contacted**, and `mcp_*` tools are excluded from roles.

## Connection details

### stdio

Newline-delimited JSON-RPC 2.0 over the server's stdin/stdout, `initialize`
(`protocolVersion: "2025-03-26"`, `clientInfo: {name: "ares", version}` — the ARES version or `"dev"`),
`notifications/initialized`, then `tools/list` following `nextCursor` pages (a repeated cursor is an error).
The initialization and `tools/list` phase has a 20 s timeout. Server requests to the client are answered
with JSON-RPC error `-32601` (method not supported); server notifications are ignored.

### streamable HTTP

- For every JSON-RPC message the client sends **one `POST`** to `url` carrying **one JSON-RPC object**
  (JSON-RPC batch arrays are never sent), with `Content-Type: application/json`,
  `Accept: application/json, text/event-stream` and `Mcp-Session-Id` once a session exists.
- Handshake: `initialize` (same `protocolVersion`/`capabilities`/`clientInfo`; always sent without
  `Mcp-Session-Id`), the response header `Mcp-Session-Id` is saved when the server issues one (both
  session and session-less HTTP servers are supported), then `POST notifications/initialized` **without
  `id`** (a 2xx such as `202 Accepted` is expected; the notification's response body is not parsed),
  then `tools/list` across all `nextCursor` pages with the shared cursor-loop guard. The whole
  initialization + `tools/list` phase has a 20 s timeout.
- Response forms for a POST with `id`:
  - `application/json` — a single JSON-RPC response object;
  - `text/event-stream` (Content-Type parameters are tolerated) — an SSE stream:
    - comments (`: ...`, keep-alives) and `event:`/`id:`/`retry:` fields are ignored;
    - `data:` lines are collected, one leading space after `data:` is removed, lines of one event are
      joined with `\n`, and the event is dispatched on an empty line (or at EOF);
    - non-JSON `data:` frames are skipped; **server notifications and server→client requests inside the
      stream** (non-empty `method`) are ignored without a reply (there is no response channel on this
      POST — unlike stdio there is nothing to send `-32601` on); frames with another `id` are skipped;
    - on the frame with the matching `id` (number or numeric string) the client returns the result (or
      the JSON-RPC error `mcp <server>: <message>`) **immediately**, without waiting for the server to
      close the stream, and closes the response body;
    - the whole stream/body is capped at 32 MiB (`io.LimitReader`) in addition to the `ctx` timeout, so
      an endless keep-alive stream cannot hang a call forever.
- Sessions and re-initialization: the `Mcp-Session-Id` issued by `initialize` is sent on all subsequent
  requests. On **HTTP 404** for a non-`initialize` request while a non-empty session is active, the
  session is treated as expired: one caller re-initializes under `initMu` (`initialize` without the old
  id + `notifications/initialized`) and retries the original request **at most once**. Parallel
  `tools/call` calls are coordinated by the session generation (`sessionGen`): if one call already
  refreshed the session, the others skip the repeated `initialize` and retry their own request with the
  new `Mcp-Session-Id` — there is no re-init storm (verified by 8 simultaneous calls with exactly one
  extra `initialize`). If the server also answers 404 on the retry, the call fails with the HTTP 404
  error (no more than 2 `tools/call` requests per call, no loops). A 404 received with an empty session
  (session-less server or a wrong URL path) does not trigger re-initialization — it is returned as an
  error immediately.
- HTTP redirects: the client follows redirects only to the **same origin** (same `scheme` and same
  `host`, including port, relative to the first request of the chain), at most 10. A redirect to another
  host/port or a scheme change (e.g. `https`→`http`) is rejected in `CheckRedirect` **before** the
  request to the new host is sent — headers and body never leak to a third-party address. The redirect
  error does not include the raw `Location` URL. Same-origin `307`/`308` redirects replay the `POST`
  with the JSON-RPC body (via `GetBody`).
- HTTP and network errors: a non-2xx response yields `mcp <server>: <method>: http <status> ...` with a
  body excerpt (at most 64 KiB of the body is read, the **whole buffer is redacted/masked first**, and
  only then cut with `CutRunes` to 500 runes — a secret across the 500-rune boundary does not leak, the
  same principle as stdio stderr). Safe URLs in errors (`MaskURLSecrets`) mask userinfo and secret
  query parameters; network `*url.Error`s are unwrapped to the inner `Err` without the raw URL, so
  secrets from query or redirect URLs never reach error text. A call timeout becomes
  `mcp <server>: timeout calling <tool>` (same `errTimeout` mechanism as stdio, including timeouts while
  reading JSON or a hanging SSE stream); a closed client yields `mcp <server>: client closed`.
- Closing an HTTP client: `Close()` is idempotent (a `closed` flag under a mutex); it cancels the
  internal `lifeCtx`, which cancels all active requests and SSE body reads via
  `context.AfterFunc(c.lifeCtx, cancel)`, and calls `httpClient.CloseIdleConnections()`. After `Close`,
  calls return `client closed` without touching the network. Closing an HTTP client does not stop the
  remote server (it is an external service, not a child process) — only the HTTP connections are closed.

## Tool exposure

The rules below are identical for stdio and streamable HTTP servers (all exported tools go through the
shared `convertTool`).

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
- Default execution mode is `parallel` (the HTTP client is thread-safe and supports parallel tool calls).

## Tool calls

- Arguments are sent as `tools/call` `{name, arguments}` (both transports); result `content` items are
  joined with `\n`: `text` → its text, `image` → `[image <mime>]` (or `[image]` without mime),
  `resource` → `[resource <uri> <mime>]` (empty parts omitted), any other type → `[<type>]` (`[unknown]`
  when empty).
- `isError: true` becomes a tool error with the joined text (an empty one becomes `tool returned an error`).
- Empty output becomes `(no output)`.
- The result is redacted (`*_API_KEY`, `*_TOKEN`, … and registered secrets, including secret `env` values
  from `mcp.json` whose keys contain `API_KEY`, `TOKEN`, `SECRET`, `PASSWORD`, plus HTTP `headers`
  `${ENV}` values, secret-named header values and `Bearer`/`Basic` tokens registered for HTTP servers)
  and truncated to 16000 characters.
- A JSON-RPC error response becomes an error `mcp <server>: <message>`; a timeout becomes
  `mcp <server>: timeout calling <tool>`. For stdio a closed connection becomes
  `mcp <server>: connection closed[: <stderr excerpt>]`: the server's stderr is captured up to 4 KB, the
  full buffer is redacted first and only then trimmed/cut (rune-safe) to the first 500 characters (head).
  HTTP transport errors are reported as described in "streamable HTTP" above (status + redacted excerpt,
  network error without the raw URL).
- Timeout per call is the server's `timeout` (default 60 s) for both transports.

## Limitations

- Transports: **stdio** and **streamable HTTP** (MCP revision `2025-03-26`); the legacy HTTP+SSE
  transport (`2024-11-05`: separate `GET /sse` event endpoint + `POST /messages?sessionId=...`) is not
  supported. The client does not open a standalone background `GET` SSE channel for server push
  messages outside responses to its POSTs (`GET` is never issued to the MCP URL); streamable HTTP
  responses are processed within the HTTP response to the corresponding `POST`. Server requests inside
  an HTTP/SSE stream are ignored (no reply channel on that POST), whereas on stdio they are answered
  with `-32601`; server notifications are ignored on both transports;
- tools only: MCP resources, prompts, sampling and roots are not supported;
- no OAuth 2.0 / Dynamic Client Registration / browser OAuth flow, `WWW-Authenticate` handling or
  automatic token refresh: credentials are passed explicitly — via `env` for stdio, via static or
  `${ENV}`-expanded `headers` for HTTP (header values are re-read from the environment on every request,
  but a 401 is returned as an error and no automatic refresh happens; the only automatic retry is a
  single session re-initialization on HTTP 404 with an active session);
- on exit ARES closes stdio servers' stdin, waits briefly and then kills the server process; grandchild
  processes spawned by the server are not explicitly killed (a wait delay prevents ARES from hanging on
  inherited pipes). `Manager.Close` closes all clients in parallel, but this does not cover grandchildren.
  HTTP clients are closed (active requests cancelled, idle connections dropped) while the remote server
  keeps running.
