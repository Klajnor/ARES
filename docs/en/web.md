# Web UI and HTTP API

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [CLI and RPC](cli-rpc.md) · [Configuration](config.md) · [Sessions](sessions.md) · [Self-update](evolution.md)

- **Web UI**: `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]...
  [--tools <list>] [--session-dir <dir>] [--models <list>]` (default `http://127.0.0.1:5887`; loopback
  interface, no token by default; Host/Origin/token security model below; `--tools`/`--session-dir`/`--models`
  behave as in [cli-rpc.md](cli-rpc.md), "Extra flags"). Embedded SPA (`//go:embed`, no CDN, dark
  responsive theme, en/ru): session list with search (a sidebar field, 250 ms input debounce, request
  `GET /api/sessions?q=<text>`), session rows show the title, `role · id` and links (joined `s.projects`
  with a fallback to `s.project`, task id, workspaces count), session select/create, chat with SSE events (live `assistant_delta`, the final
  `assistant_text` replaces the accumulated text), read-only Knowledge and Projects panels. The composer has
  an attach button (`#attach` + a hidden multiple file input accepting `image/png`, `image/jpeg`,
  `image/gif`, `image/webp`) and attachment chips (`#attachments`: file name, "Remove" button, at most 4
  images; localized composer errors: invalid type → `imageBadType` ("Unsupported image type
  (png/jpeg/gif/webp only)"), more than 4 images → `imageTooMany` ("Too many images: max 4"), a read failure
  → `imageReadFailed` ("Failed to read image"), sending with an empty text and pending images → `textRequired`
  ("Type a message first"); the attach button is disabled while a turn runs). Sending posts `{text, images:
  [{media_type, data}]}` (base64 without the `data:` prefix); when a send fails, the pending images are
  restored into the composer; switching or creating a session clears pending images; the user bubble shows
  the text plus a display-only `\n[image: <name>]` line per attached image, and stored messages show
  `\n[image]` per persisted image. The sidebar also
  has a "Settings" panel (toggle button): the current `provider/model · thinking`, a provider select
  (built-in presets + `models.json`, without `custom` and empty base URLs), a model select (provider models
  filtered by `ARES_SCOPED_MODELS`/`--models`, see [config.md](config.md) "Scoped model lists"
  + the current model + "Custom model…" with an id prompt) and a thinking select (not set / minimal / low /
  medium / high / xhigh / max); a change is applied immediately via `POST /api/settings` with the current session id, so
  `model_change`/`thinking_level_change` are recorded in its active branch. Choosing a provider only
  refreshes the model list (saving happens when a model is chosen); the current provider is determined by
  `preset_id` (falling back to the API plus the masked `base_url`). If the current endpoint matches no preset
  (`preset_id` is empty) and the provider was not changed manually in the select, choosing a model
  (including "Custom model…") sends only `{model}` — the server keeps the current provider/base_url, so a
  custom endpoint is not silently switched to a preset; otherwise (the endpoint matched a preset or the
  provider was selected explicitly) it sends `{preset: <id>, model}` — the server resolves the provider and
  base URL, no masked URL goes back, and a preset is applied only on an explicit provider choice (or when
  the endpoint already matched a preset); a `models.json` `apiKey` is never applied or
  saved by web settings. While a turn is running,
  the selects and the settings toggle are disabled; when `models.json` fails to load, `models_error` is
  shown and built-in presets keep working. The chat header
  shows `title · id · role`, the "Rename" button (an input dialog prefilled with the current title →
  `PATCH /api/sessions/:id {title}`: only the session title changes, messages are preserved; cancel/empty
  input sends no request, errors go to the error bar) and the "Delete" button (confirmation →
  `DELETE /api/sessions/:id`, cascades subagent sessions; the current selection, messages, streaming and
  metadata are cleared and the list is reloaded), plus the selected session metadata: linked task (title or
  id and status), effective projects and effective workspaces. API: `/api/health`, `GET/POST /api/sessions`,
  `GET/PATCH/DELETE /api/sessions/:id`, SSE chat `POST /api/sessions/:id/messages`, `/api/knowledge[/:id]`,
  `/api/projects`, `/api/task?session_id=`. `POST /api/sessions/:id/messages` accepts `{text, images:
  [{media_type, data}]}`: the session's saved role must be primary-capable (`IsPrimaryRole`: the role
  exists with mode `primary` or `all`; such a session runs under its own saved role), otherwise 400
  `web.error.sessionRole` (subagent-only roles are rejected); `images` is optional, `media_type` is
  `image/png`|`image/jpeg`|`image/gif`|
  `image/webp`, `data` is base64 without the `data:` prefix, at most 4 images (`llm.MaxImagesPerMessage`) and
  at most 5 MiB decoded each (`llm.MaxImageBytes`). The body limit for this route is 32 MiB (other routes stay
  at 1 MiB); an oversized body (above 32 MiB) → 413 `web.error.tooLarge`. Validation: more than 4 images →
  400 `web.error.imageTooMany`, `llm.ValidateImages` failure (unsupported `media_type`, empty/invalid base64,
  over 5 MiB, or decoded bytes not matching `media_type` — the content is sniffed, so zeros labelled PNG or
  JPEG labelled PNG are rejected) → 400 `web.error.imageInvalid` (localized reason), and `text` is still
  required after trimming — an empty or image-only message → 400 `web.error.textRequired`. Valid images are
  sent with the first user message of the turn (`RunOptions.Images`) and persisted with the user message in
  the session JSONL (`images` field, full base64 data). `GET /api/sessions/:id` returns the messages through
  `messagesForAPI`: image metadata only — `media_type` is kept and base64 `data` is omitted (`data` is
  `omitempty`); the full data stays in storage and in the LLM history and is re-sent on later turns, while
  messages without images are returned unchanged. `GET /api/sessions` supports
  `?workspace=&project=&task=&role=&q=`: `q` is a case-insensitive substring search over the session title,
  id, the legacy `project` and every name in `projects`, `task_id`, and the linked task's
  title/`source_ref`/`source` (AND with the other filters;
  an empty/whitespace `q` is ignored; an empty result is `[]`; `?project=` matches effective projects —
  session projects plus task projects; session objects carry `workspaces`, `workspace_names`, `projects`
  and the legacy `project` mirror (first name), session
  detail returns `task`, `effective_projects`, `effective_workspaces`). `GET /api/projects` returns all
  registered projects including archived ones (`archived: true`). `PATCH /api/sessions/:id` accepts
  `{title}` and returns `{session}`: trim, an empty/whitespace title → 400,
  secrets redacted (`security.Redact`), cut to 200 runes, bad JSON → 400, unknown session → 404, a body over
  1 MB → 413; only the title and `updated_at` change, messages/entries are preserved. A wrong method → 405
  with `Allow` (`GET, PATCH, DELETE` for `/api/sessions/:id`). `DELETE /api/sessions/:id` while a turn is
  active for that session — in this web server or in another ARES process holding the cross-process turn
  lock (`<dataDir>/locks/turns/<id>.lock`) — returns 409 `web.error.turnActive` and deletes nothing; the
  check and the deletion are atomic (the web turn lock via a non-blocking `TryLock` and the cross-process
  turn lock are held until the deletion finishes), and a repeated DELETE after the turn finishes works.
  SSE chat events from `POST /api/sessions/:id/messages` are written by a separate writer goroutine via a
  bounded queue (256 events) with a per-write deadline (`sseWriteTimeout`, 10 s, through
  `http.ResponseController.SetWriteDeadline`); a slow or hung client never blocks the agent, and a queue
  overflow or a write error breaks the stream and cancels the turn (LLM/tool calls are canceled). The SSE
  wire format stays `data: <json>\n\n`. `/api/settings`: `GET` returns
  `{provider, model, base_url (masked by MaskURL), reasoning_effort, primary, preset_id, providers,
  models_error?}`; `preset_id` is the id of the matched preset from the loaded list for the resolved
  primary-role provider/base URL (`providers.MatchIn`; `""` when unmatched);
  `providers` is the picker list (built-in presets + `models.json`, without `custom` and providers with an
  empty base URL), items `{id, name, api, base_url (masked), default_model, needs_key, has_key,
  models: [{id, desc}]}` (`has_key` is true when the provider has an explicit `models.json` `apiKey`, OR its
  `KeyEnv` environment variable is non-empty at runtime, OR it has stored named keys in the `provider_keys`
  table of `ares.db` (presence check; the DB file is opened read-only and is not created when absent);
  API keys themselves are never returned); `providers[].models` is filtered per provider by
  `ARES_SCOPED_MODELS`/`--models` (`providers.FilterModels`), preserving order — provider entries stay even
  when their filtered `models` list is empty; the settings panel model select reflects this filter, while an
  explicit `model` in `POST /api/settings` is not restricted by the scope; when `models.json` fails to load the list falls back to built-in
  presets and `models_error` carries the localized error (secrets/URLs masked). `POST` accepts optional
  `preset`, `provider`, `model`, `base_url`, `reasoning_effort`, `api_key` (an omitted field stays unchanged)
  and
  optional `session_id`: at least one settings field is required (otherwise 400 `web.error.noFields`);
  `preset` — a provider id from the `providers` list (trimmed, case-insensitive; `custom` and an empty base
  URL are not allowed; unknown → 400 `web.error.preset`) — supplies defaults for `ARES_PROVIDER` (the
  preset API) and `ARES_BASE_URL`, while explicit `provider`/`base_url` win; a `models.json` preset `apiKey`
  is never applied or saved by web settings; `model` —
  trimmed, non-empty (otherwise 400); `provider` — `openai`|`anthropic` (trimmed, case-insensitive;
  otherwise 400); `base_url` — a valid http(s) URL with a host (trimmed, trailing `/` stripped) or `""`
  (deletes `ARES_BASE_URL`; otherwise 400); `reasoning_effort` — `minimal`|`low`|`medium`|`high`|`xhigh`|`max` (trimmed,
  case-insensitive) or `off`/`none`/`unset`/`""` (deletes `ARES_REASONING_EFFORT`; otherwise 400); `api_key` —
  a non-empty value (not `-`) is stored encrypted as the active `default` key of the endpoint bucket of the
  effective provider/base URL after this request (`providers.MatchIn`; unmatched or `custom` → `custom`) in
  the `provider_keys` table and the runtime is refreshed (`RefreshProviderKeys`), while `""` or `-` deletes
  all stored named keys of that bucket (and legacy `AI_API_KEY`/`ARES_API_KEY` rows); the key write happens
  BEFORE `PersistSettings`, with a best-effort restore of the prior provider keys if `PersistSettings` fails
  (not a single DB transaction); `AI_API_KEY` DB rows are not written, and the secret is never returned in
  the response — the SPA itself has no key form, so `api_key` is API-only; bad JSON
  → 400, a body over 1 MB → 413; an unknown `session_id` → 404 (`web.error.sessionNotFound`). Validation
  and the session lookup run before the busy check. While a turn is running, a write is rejected with 409
  `web.error.busy` (`GET /api/settings` is allowed during a turn); saving goes through `PersistSettings` in
  one call, then, when a session is given, `model_change` (if preset/provider/model/base_url changed;
  provider and base URL are the resolved primary-role values, like RPC `set_model`; when `model` is omitted,
  `ARES_MODEL` is not written at all and the `model_change` entry takes the resolved primary-role model
  `Roles.PrimaryRole()` rather than the global one) and/or `thinking_level_change` (an empty level when
  unset) are appended to its active branch; if the session entry write fails — 500, the global settings stay
  saved and are not rolled back. The `POST` response has the same shape as `GET`. A wrong method → 405 with
  `Allow: GET, POST`. The mutable runtime fields are read through a `runtimeSnapshot` under `settingsMu`
  (config, primary, workspace, resolved primary-role provider/base URL/model), also used by the knowledge
  paths, session creation and the in-turn role check, so those reads do not race with settings writes.
  Security headers (`nosniff`,
  `X-Frame-Options`, CSP `default-src 'self'`). Security model: on a loopback bind (the default) the `Host`
  header must be a loopback name (`127.0.0.0/8`, `localhost`, `::1`), otherwise 403 `web.error.forbiddenHost`
  (DNS rebinding protection; a non-loopback bind does not restrict `Host`). The `Origin` header, when
  present, must be same-origin (`http(s)://` + the same `host[:port]` as `Host`; `null` or a foreign origin →
  403 `web.error.forbiddenOrigin`, CSRF protection) for every bind. A token (`ARES_WEB_TOKEN`, or a random
  32-byte hex token generated on start when the variable is empty) requires `Authorization: Bearer <token>`
  (constant-time compare) on every `/api/*` request: without it → 401 `web.error.unauthorized` +
  `WWW-Authenticate: Bearer`; static assets (`/`, `/app.js`, `/style.css`) stay open (they hold no secrets).
  On a loopback bind an empty `ARES_WEB_TOKEN` means no token; an explicit `ARES_WEB_TOKEN` also protects
  loopback. On a non-loopback bind (`--host 0.0.0.0`/LAN IP) a token is always required, `ares web` prints
  the localized warning `web.warn.nonLoopback` and the URL with the token (`cli.web.urlToken`,
  `<baseURL>/?token=<token>`); the SPA reads `?token=` on start, keeps it in `sessionStorage`, strips it
  from the address bar and sends `Authorization: Bearer` on all `fetch` calls. Graceful shutdown on
  Ctrl+C/SIGTERM; client disconnect cancels the turn without crashing the server.
