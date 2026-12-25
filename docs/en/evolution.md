# Self-update, releases and build provenance

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [CLI and RPC](cli-rpc.md) · [Web UI](web.md) · [Configuration](config.md) · [Sessions](sessions.md)

- **Self-update**: `self_list/read/write/checks/commit/reset/log/diff`, evolution branches `self_branch`
  (create/switch only for workers; the branch name is a short feature name, e.g. `evolution/tree-navigation`;
  `name` is required for create and any name not starting with `evolution/` gets the `evolution/` prefix
  automatically), `self_push`
  (distribution/origin/owner/repo/URL/local path) and
  `self_merge` (checks on the branch, `--no-ff`, abort on conflict, optional push). Direct commits to main
  for evolution are forbidden; push/merge only after reviewer acceptance and on explicit user request.
- **Build provenance, versions and releases**: `buildinfo` (Repository/Upstream/Version/Commit via `-ldflags -X`,
  fallback to git remotes and env; Version comes from `git describe --tags --always`, i.e. the release tag
  `v0.0.0.N`), `scripts/build.ps1`, `scripts/release.ps1` (next `v0.0.0.N` tag and push), automatic GitHub
  release publishing via GitHub Actions on `v*` tags (tests, Windows/Linux/macOS builds),
  `self_push({target:"distribution"})` pushes to the
  original distribution or a user-specified fork.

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

