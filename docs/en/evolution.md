# Self-update, releases and build provenance

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [CLI and RPC](cli-rpc.md) · [Web UI](web.md) · [Configuration](config.md) · [Sessions](sessions.md)

- **Self-update**: `self_list/read/write/checks/commit/reset/log/diff`, evolution branches `self_branch`
  (create/switch only for workers; the branch name is a short feature name, e.g. `evolution/tree-navigation`;
  `name` is required for create and any name not starting with `evolution/` gets the `evolution/` prefix
  automatically), `self_push`
  (distribution/origin/owner/repo/URL/local path) and
  `self_merge` (checks on the branch, `--no-ff`, abort on conflict, optional push). Direct commits to main
  for evolution are forbidden; push/merge only after reviewer acceptance and on explicit user request.
- **Self-reconfiguration**: the `self_config` tool lets an agent change ARES configuration on the user's
  request — a full `agents.json` document and/or 13 allowed global settings keys — with schema validation
  and a live model health probe before any write; any failure after the first mutation rolls back
  best-effort. Read-only roles (`plan`, `reviewer`) may only `get`/`validate` (no `apply`); API keys are not
  managed by the tool. Details: [config.md](config.md), "Self-reconfiguration (`self_config`)".
- **Build provenance, versions and releases**: `buildinfo` (Repository/Upstream/Version/Commit via `-ldflags -X`,
  fallback to git remotes and env; Version comes from `git describe --tags --always`, i.e. the release tag
  `v0.0.0.N`), `scripts/build.ps1`, `scripts/release.ps1` (next `v0.0.0.N` tag and push), automatic GitHub
  release publishing via GitHub Actions on `v*` tags (tests, Windows/Linux/macOS builds),
  `self_push({target:"distribution"})` pushes to the
  original distribution or a user-specified fork.
- **Binary self-update from GitHub releases**: an optional startup offer in the TUI (fullscreen dialog / line
  prompt or notice) and the explicit `ares update [--check] [--yes]` command download the matching release
  asset, verify its sha256 against `checksums.txt` and replace the running binary (restart required). This is
  separate from git-based evolution (`self_*`, `self_trial`, `evolution_setup`), which is unchanged; see
  "Self-update from GitHub releases" below.

### Self-update and forks
Evolution goes through a branch: `self_branch(create)` → edits (`self_write`) → `self_checks`
(`go build/vet/test`) → `self_commit` → reviewer acceptance → `self_push({target, branch})` →
`self_merge({branch, push_target})` (merge into main/master with `--no-ff` and push). `target`:
`distribution` (where ARES was built from), `origin`, `owner/repo`, git URL, `file://` or local path.
An evolution branch is named after a short feature name: `evolution/<feature>` (e.g.
`evolution/tree-navigation`, `evolution/release-automation`). `self_branch create` requires `name` (missing →
error), and any name not starting with `evolution/` gets the `evolution/` prefix automatically
(`short-feature` → `evolution/short-feature`, `foo/bar` → `evolution/foo/bar`, `evolution/x` unchanged);
`switch` uses exact branch names.
Provenance build: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); without ldflags
Repository/Upstream/Version/Commit are derived from git and `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`, and
Version comes from `git describe --tags --always` (release tags already exist: `v0.0.0.1`, `v0.0.0.2`).
Versions and releases: versions are annotated git tags `v0.0.0.N` on `main` (started from `v0.0.0.1`,
current is `v0.0.0.2`). `scripts/release.ps1 [-Version <x.y.z.w>] [-Remote <r>] [-DryRun]` requires a clean
`main` branch, computes the next 4-part version from the existing `v*` tags (or takes `-Version`; no tags →
`0.0.0.1`), creates the annotated tag and pushes it to `-Remote` (default `origin`); `-DryRun` only prints
what would be done. Pushing a `v*` tag triggers GitHub Actions (`.github/workflows/release.yml`; GitHub
Actions must be enabled on the repository): job `test` (ubuntu: `go build`/`go vet`/`go test`), job `build`
(matrix windows/amd64, linux/amd64, darwin/amd64, darwin/arm64; `CGO_ENABLED=0`; ldflags
Version/Commit/Repository; files `dist/ares-<tag>-<goos>-<goarch>[.exe]` in artifacts), job `release`
(downloads all artifacts into `dist/`, generates one shared `checksums.txt` (sha256) over all `dist/ares-*`
binaries and attaches the binaries and checksums to the GitHub Release with generated notes via
`gh release create --generate-notes`; an existing release is updated with `gh release upload --clobber`;
permissions `contents: write`).
Trial run of a new build: `ares trial status|build|start|rollback` (or the `self_trial` tool) — `build` compiles
the trial binary `bin/ares-trial(.exe)` with provenance and health-checks it (`--version`, `doctor --json`),
`start` launches it as a separate process in a new console window, `rollback` stops the process and removes the
trial binary. The production binary `bin/ares(.exe)` is never touched; state lives in `bin/ares-trial.json`.
Rebuild readiness: ARES sources — `~/.ares/src` (`ARES_SRC_DIR`), Go SDK — `~/.ares/go` (version not lower
than the `go` directive in `go.mod`). Checking and preparing: the `evolution_setup` tool (`status` /
`install`), `ares setup-src`, `ares setup-go`, `ares doctor`. On the first evolution request the agent checks
readiness and, if the sources or the Go SDK are missing, asks the user for permission to download them;
downloads happen only after explicit consent. After the sources are cloned ARES has to be restarted (or a
new session started) — the new root is picked up on the next launch.

### Self-update from GitHub releases
A separate binary update from published GitHub releases (the git-based `self_*` evolution, `self_trial` and
`evolution_setup` above are unchanged).

- **When the check runs**: on TUI startup (fullscreen before entering the alt-screen, line mode after the
  welcome output but BEFORE the `--resume` session list, so a `y/N` answer is read from the same input
  reader before the list is printed) and on the explicit `ares update` command. `ares run`, `rpc`, `web` and
  other commands do not run the startup check. Skipped when `ARES_UPDATE_CHECK` is `0`, `false`, `off` or
  `no` (case-insensitive; default on), when the current version is empty, `dev` or not parseable (numeric
  `vX.Y.Z`-style with 2–4 components; release tags are `v0.0.0.N`), or when no GitHub repository is known.
- **Repository and API**: the repo is `buildinfo.Repository`, else resolved from git/`ARES_GITHUB_REPO`
  (`buildinfo.Resolve`); the check is `GET <apiBase>/repos/<owner>/<repo>/releases/latest` with a 2 s
  context timeout; network/API errors are ignored silently. `ARES_UPDATE_API_URL` overrides the API base
  (mirror/tests; default `https://api.github.com`). URL safety: update URLs must use `https`; `http` is
  allowed only for loopback hosts — `localhost`, `127.0.0.0/8` and `::1` — for local mirrors/tests. An
  invalid or insecure URL fails with an error (mentioning only scheme and host, no path/query) without making
  any request; this check applies to the API base, the asset and `checksums.txt` URLs in the check, and both
  URLs before downloading.
- **Cache**: `<settings dir>/update-check.json` (0600, atomic; fields `checked_at`, `repo`, `latest_tag`,
  `asset_name`, `asset_url`, `checksums_url`, `size`, `skipped_tag`). A fresh cache for the same repo (TTL
  12 h) is used without network; a missing/stale/foreign/broken cache triggers a fresh network check. Only a
  numerically newer release is offered (`v0.0.0.9` < `v0.0.0.10`); the release must contain the matching
  asset `ares-<tag>-<goos>-<goarch>[.exe]` and `checksums.txt` (release assets exist for windows/amd64,
  linux/amd64, darwin/amd64, darwin/arm64; other platforms get no offer). When the release is newer but has
  no asset/checksums for this platform, the check still caches the tag (without asset URLs), so a fresh cache
  returns no offer without a repeated network request on every start.
- **Fullscreen TUI**: the update is checked before entering fullscreen; a confirm dialog "Update available"
  ("ARES <latest> is available (current <current>). Update now?") opens before the first draw with the safe
  default **No**. With `--resume` the `/sessions` picker opens first and the update dialog is shown after the
  picker closes (the pending update is kept until then). No → the tag is remembered as `skipped_tag` in the
  cache and the status shows "update skipped" (the same tag is not offered again from a fresh cache;
  `ares update` still checks explicitly). Yes → asynchronous install (status "downloading update:", input
  locked, 5 min timeout): download, sha256 verification, binary replacement; success adds "ARES updated to
  <latest>. Restart ARES.", real failures an error block "update failed: …" (secrets redacted, URLs masked).
  Esc/Ctrl+C cancels the download/replace and shows the canceled status/plain block instead of an error. The
  new version runs after a restart.
- **Line-mode TUI**: the update offer comes before the `--resume` session list. With an interactive terminal
  a `y/N` prompt is shown ("ARES <latest> is available (current <current>). Update now? [y/N] ", accepts `y`,
  `yes`, `д`, `да`, case-insensitive); decline marks the tag skipped ("update skipped"), accept installs
  synchronously (success/skipped/failed text). With a non-terminal stdin (pipes) only a one-line notice is
  printed — "ARES <latest> is available (current <current>) - run 'ares update'" — without consuming input.
- **CLI**: `ares update [--check] [--yes]` (also `-h`/`--help` for help). It cleans stale `<exe>.old-<pid>`
  backups and `.ares-update-*` temp files next to the binary (best-effort, except the current process
  backup), resolves repo/version (15 s), then performs an explicit fresh check ignoring cache freshness:
  - dev/unparseable version → "current version … cannot be checked (dev build)", exit 0;
  - no repository known → error "cannot determine the GitHub repository for updates", exit 1;
  - up to date (or no matching asset/checksums) → "ARES is up to date (<version>)", exit 0;
  - `--check` → prints "ARES <latest> is available (current <current>)", exit 0, downloads nothing;
  - without `--yes`: a non-terminal stdin → error "run in a terminal or pass --yes", exit 1; in a terminal a
    `[y/N]` prompt; decline/empty answer → tag marked skipped, "update skipped", exit 0;
  - install → "ARES updated to <latest>. Restart ARES to use the new version." exit 0, or "update failed: …"
    exit 1; network/API check errors also print "update failed: …" and exit 1; unknown arguments → error
    exit 1.
- **Download and replacement**: `checksums.txt` (cap 1 MiB) is fetched first, the entry `<sha256>  <asset>`
  is looked up (extra spaces, CRLF and a `*` binary marker are tolerated; missing entry → error), then the
  asset is fetched (cap 256 MiB) and its sha256 must match. The new binary is written to a temp file in the
  executable's directory (mode 0755) and renamed over the executable (symlinks resolved): on Unix an atomic
  rename; on Windows the running exe is renamed to `<exe>.old-<pid>` and the new file placed in its place
  (rolled back on failure; stale `.old-*` backups and leftover `.ares-update-*` temp files are removed
  best-effort at the next TUI start or `ares update` run — `run`/`rpc`/`web`/`doctor` do not clean them).
- **Limits**: public GitHub releases only — no token/auth (private repositories are unsupported and the
  anonymous API is rate-limited); only the matching platform asset + `checksums.txt`; numeric version
  comparison; no automatic restart (you restart ARES yourself); the startup check is only in the TUI and the
  explicit command.

