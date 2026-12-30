# Self-update, releases and build provenance

Navigation: [Documentation index](../README.md) · [TUI](tui.md) · [CLI and RPC](cli-rpc.md) · [Web UI](web.md) · [Configuration](config.md) · [Sessions](sessions.md)

- **Self-update**: `self_list/read/write/checks/commit/reset/log/diff`, evolution branches `self_branch`
  (create/switch only for workers; the branch name is a short feature name, e.g. `evolution/tree-navigation`;
  `name` is required for create and any name not starting with `evolution/` gets the `evolution/` prefix
  automatically), `self_push`
  (distribution/origin/owner/repo/URL/local path; a direct push of `main`/`master` — explicit or as the
  current branch — is refused in code, use `self_merge`) and
  `self_merge` (merges `--no-ff --no-commit` into the target, runs `go build/vet/test` on the merged tree
  before creating the merge commit and before any push; a conflict, red checks or a canceled `ctx` after
  checks run `merge --abort` (fallback `reset --hard HEAD`) with an independent non-canceled context and
  leave the target branch and push untouched; optional push). Direct
  commits to `main`/`master` are forbidden in code (`self_commit`/`Manager.Commit` returns an error — create an
  `evolution/<name>` branch); push/merge only after reviewer acceptance and on explicit user request.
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
Evolution goes through a branch: `self_branch(create)` → edits (`self_write`, or `edit` for targeted
fragment replacements / `grep`/`glob` to search code) → `self_checks`
(`go build/vet/test`) → `self_commit` → reviewer acceptance → `self_push({target, branch})` →
`self_merge({branch, push_target})` (merge into main/master with `--no-ff`, checks on the merged tree before
the merge commit, then push). `self_merge` does not create a merge commit when the branch is already merged.
`self_commit` refuses direct commits on `main`/`master`; `self_reset` (lightweight `git reset --hard` +
`git clean -fd` rollback) is also refused on `main`/`master` (detached HEAD is allowed) — roll back only in
the evolution branch; `self_push` refuses pushing `main`/`master`
(explicit or current branch) — those go only through `self_merge`. `target`:
`distribution` (where ARES was built from), `origin`, `owner/repo`, git URL, `file://` or local path.
An evolution branch is named after a short feature name: `evolution/<feature>` (e.g.
`evolution/tree-navigation`, `evolution/release-automation`). `self_branch create` requires `name` (missing →
error), and any name not starting with `evolution/` gets the `evolution/` prefix automatically
(`short-feature` → `evolution/short-feature`, `foo/bar` → `evolution/foo/bar`, `evolution/x` unchanged);
`switch` uses exact branch names.
Provenance build: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); without ldflags
Repository/Upstream/Version/Commit are derived from git and `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`, and
Version comes from `git describe --tags --always` (release tags already exist: `v0.0.0.1`, `v0.0.0.2`).
Windows builds also stamp the version into the exe properties (`FileVersion` `X.Y.Z.W`, `ProductVersion` =
the build version `v0.0.0.N`/git describe): before `go build` `scripts/build.ps1` regenerates
`cmd/ares/rsrc_windows_<arch>.syso` via `go run ./scripts/winres` (the release workflow and
`ares trial build` do the same; `.syso` is in `.gitignore`).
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
Before stopping the process recorded by PID in state, `rollback` (and `build`, which stops a running trial
before rebuilding) verifies that the process image is exactly the trial binary (`selfupdate.ProcessImagePath`:
`QueryFullProcessImageNameW` on Windows, `/proc/<pid>/exe` on Unix; comparison via `fsutil.SamePath` —
symlinks/8.3 short names/case): if the PID belongs to another process or the image path cannot be resolved,
the process is left untouched (fail-safe) and rollback continues normally with note `trial.note.foreign_pid`
(`build` also does not kill a foreign PID and resets the recorded PID).
On Windows the child process is created with `CREATE_NEW_CONSOLE` and without `STARTF_USESTDHANDLES`
(`syscall.CreateProcess` directly), so the trial TUI gets the real handles of that new console window and runs
interactively; the parent never inherits its stdio to the child. On Unix a new terminal window cannot be
created without a terminal emulator, so the process is spawned detached with NUL stdio and the fullscreen TUI
of the trial build is not interactive there — for an interactive trial run use the trial restart from the TUI
(`/evolution`) or start `bin/ares-trial tui` in your own terminal.
State fields now include `session_id` (recorded by `self_trial` `build`/`start` from the tool session),
`accepted_at` and `reworked_at`; phases are `built`, `running`, `failed`, `rolled_back`, `accepted` and
`reworked` (plus `none` when no file), and `Format`/`status` show them.

Core accept/rework/cleanup actions (`trial.Accept`, `trial.Rework`, `trial.Cleanup`; exposed in the TUI
via the trial startup choice and `/evolution` — see "TUI flow" below; the CLI still has
`status|build|start|rollback`, with no accept/rework subcommands):
- `Accept(ctx, rootDir)`: idempotent for phase `accepted`; requires phase `built` or `running` (otherwise
  `trial.error.not_trial`). If no branch is recorded (empty/`main`/`master`), it adds note
  `trial.note.no_branch`, skips git merge/push, but still requires a clean worktree when `rootDir` is a git
  repository (`trial.error.dirty`), runs the accept checks (`go build ./...`, `go vet ./...`, `go test
  ./...`, fail-fast, secrets masked) and then rebuilds the production binary. Otherwise it requires a git
  repository, a `main` (or `master`) branch and a clean worktree (`git status --porcelain`). Ref-only
  checks run BEFORE `git checkout main`: `rev-parse main` (`oldMainSHA`), the remote list (`origin`),
  `merge-base --is-ancestor`, and (only when the branch is not yet merged) the branch-tip check against
  the commit recorded at trial build (`state.commit`) — if the branch moved, it fails with the localized
  `trial.error.branchMoved` ("rebuild the trial") without switching branches; git remote/`rev-parse`
  errors propagate as `trial.error.git` (not silently treated as no remote), and `merge-base
  --is-ancestor` errors include git stderr. Only then it runs `git checkout main`. Any error after that
  switch (already-merged checks, production build, either push, saving state) returns HEAD to the
  original branch with a fresh non-canceled context (`restoreBranch`) WITHOUT resetting `main` —
  `reset --hard <oldMainSHA>` runs only for the post-merge stages (merge/checks/commit failure,
  `rollbackMerge`); if restoring the branch fails, the failure is appended to the original error
  (`trial.error.restoreBranch`) and never replaces it. If the branch is not an ancestor of main it
  remembers `oldMainSHA` (`rev-parse main`) and runs `git merge --no-ff --no-commit -m "merge: evolution
  branch <branch>" <branch>`, then runs the accept
  checks (`go build/vet/test ./...`, timeouts 5/5/20 min) on the merged, still uncommitted tree; red
  checks, a canceled `ctx` (`ctx.Err()` is checked even after checks report success) or a merge/commit
  error roll back with an independent non-canceled context (30 s timeout): `git reset --hard <oldMainSHA>`
  (removes `MERGE_HEAD`, index and worktree changes in one step) and `git checkout <original branch>`;
  `main`, `origin` and the production binary stay untouched and `trial.error.checks`/`ctx.Err()` is
  returned. Only green checks create the merge commit (`git commit -m "merge: ..."`); a branch that turned
  out already merged in a race gets note `trial.note.already_merged` and no empty commit. The
  `already_merged` path (a retry or recovery) ALSO runs the accept checks once before the production build
  and before any push: red checks return the error without building or pushing (the local merge commit
  stays on local `main`, nothing goes to `origin`); `acceptChecks` runs exactly once per `Accept` call on
  each path. Next, for both paths, the production binary `bin/ares(.exe)` is rebuilt: `go build` into the
  temporary `bin/ares.new(.exe)`, then the **smoke gate** of the candidate, then `updater.ReplaceFile`; the
  old binary stays untouched until the smoke gate passes. The smoke gate (`smokeTestCandidate`) runs the
  candidate in an isolated temporary environment (`os.MkdirTemp("", "ares-smoke-*")`, removed on exit):
  `ARES_HOME`, `ARES_SRC_DIR`, `ARES_DATA_DIR`, `ARES_KNOWLEDGE_DIR` point inside that temp dir, a valid
  empty `agents.json` is passed via `ARES_AGENTS_FILE` (and `ARES_ROLES_FILE` is cleared), the cwd is a
  temp folder inside it with a `go.mod` marker (`module ares`) so the child's `ResolveRootDir` never sees
  the real ARES repository or user settings, `ARES_UPDATE_CHECK=0` and `ARES_MODEL_CONTEXT_DETECT=0` are
  set, and `HTTP_PROXY`/`HTTPS_PROXY` point to `http://127.0.0.1:1` (no network). Three fail-fast checks:
  (1) `--version` — exit 0, no timeout (30 s), stdout contains `Version:` (the previous contract);
  (2) `roles --json` — exit 0, no timeout (60 s), stdout is a valid JSON object or array (`null`, scalars
  like `123`/`"x"`/`true` and non-JSON are rejected); (3) `doctor --json` — exit 0 or 1 allowed (exit 1 is normal when the isolated
  environment lacks sources/SDK but the report works), no timeout (60 s), valid JSON with a non-empty
  `version` field (same `verifyDoctorJSON` as the trial build health check). Errors are localized
  (`trial.error.build`), sanitized and truncated. On any failure the temp `bin/ares.new` is removed,
  `updater.ReplaceFile` is NOT called, `bin/ares(.exe)` stays untouched and the state stays at phase
  `built` (no `accepted_at`) — the trial can be fixed and accepted again. The trial binary's own
  `Build` health check (`--version` + `doctor --json`) is unchanged; the smoke gate applies only to the
  production binary rebuild in `Accept`/`buildProductionBinary` — nothing is pushed before this succeeds. Only then, for a recorded evolution
  branch, if `origin` exists it pushes the branch and then `main` (the same common step for fresh and
  `already_merged` retries: a push-branch failure keeps the local merge without push notes, a push-main
  failure adds note `trial.note.local_merge_kept`; a retry re-runs checks, rebuilds and re-pushes both),
  otherwise adds `trial.note.no_remote`; a successful push adds `trial.note.pushed`. Finally it sets
  phase `accepted`, `accepted_at`, `PID=0`, clears args/error and returns localized notes. Errors:
  `not_trial`, `not_git`, `no_main`, `dirty`, `git`, `checks`, `build`, `replace`, `branchMoved`,
  `restoreBranch`; error
  details and returned errors are sanitized with `security.Redact` + `security.MaskURLs`. Starting a new
  build cycle (and a failed build) resets the timestamps `accepted_at`, `reworked_at` and `rolled_back_at`.
- `Rework(ctx, rootDir)`: never kills its own PID (it may be called from the trial ARES itself); keeps
  `session_id` and `branch`; removes the trial binary only when the current executable is not the trial binary
  and the recorded PID is not alive (otherwise note `trial.note.trial_kept`); sets phase `reworked`,
  `reworked_at`, `PID=0`; idempotent for `reworked`.
- `Cleanup(rootDir)`: called at startup of the production binary (CLI `runTUI` before the TUI starts); no-op
  when running from the trial binary, phases `built`/`running`/`none`, or the recorded PID is alive; for
  phases `accepted`/`reworked`/`rolled_back`/`failed` it removes the trial binary and the state file (the
  state is kept if the binary is still locked) and returns whether the binary was removed.

Smooth restart (`internal/restart`): `Request{Executable, Args, Env, Dir}`; `Launch` on Windows spawns the new
process in the same console with inherited stdin/stdout/stderr, directory and env (the caller exits), on Unix
replaces the current process in-place via `syscall.Exec`. The TUI records a pending restart via
`tui.RequestRestart`/`ConsumeRestart` (`BuildRestartRequest` builds the request with the same args/cwd/env);
after the TUI returns (terminal restored) the CLI `runTUI` consumes the pending request and launches it
(`restartLaunch`, default `restart.Launch`); a launch failure prints the localized `cli.error.restart` and
exits 1, success exits 0. `ARES_OPEN_SESSION=<session id>` (also set by the restart request): TUI startup
(fullscreen and line modes) opens that session if it exists and is primary-capable (`IsPrimaryRole`) —
transcript loaded, no extra empty session, `autoTitle=false`; in line mode it is opened before the greeting
and the `--resume` list, so both show it as the current session (then `tui.sessionLoaded` is printed); an
unknown/foreign/subagent-only id silently falls back to normal startup.

#### TUI flow (end-to-end)
1. In the production TUI run `/evolution`: a new session "ARES evolution" (RU: «Эволюция АРЭС») with the
   primary role is created, the transcript is cleared and the TUI switches to it (no confirmation); describe
   what should change. The agent evolves ARES on an `evolution/<slug>` branch (`self_branch` → edits →
   `self_checks` → `self_commit`, reviewer acceptance).
2. The agent runs `self_trial build` (or `start`); the trial state records `session_id` of that evolution
   session and the trial binary `bin/ares-trial(.exe)` is built.
3. After the turn the production TUI checks for a new trial build (`phase == built`, `BuiltAt` newer than
   the TUI start time, not offered before). Fullscreen shows a confirm dialog "Trial build ready ... Restart
   into trial?": Yes smoothly restarts into the trial binary with `ARES_OPEN_SESSION` = current session;
   No/Esc remembers that build (no repeat offer for the same `BuiltAt`; a newer `BuiltAt` is offered
   again). Line mode prints a one-time notice after the turn (no
   prompt): restart ARES to try the build and use `/evolution` in the trial. Alternatively start it with
   `ares trial start` (or restart ARES manually).
4. On startup the trial TUI (`RunningFrom == "trial"`, phase `built`/`running`) asks for the action:
   fullscreen modal select "Trial build (vX, branch Y)" (plain "Trial build" when neither version nor
   branch is known) with safe item order: Test first (default selection — Enter/Esc = Test; fuzzy
   `t`+Enter picks Test), then Accept changes (merge & push, rebuild, restart), then Send for rework. The
   trial dialog has priority over the update prompt at startup; it is deferred only by an already open
   dialog (e.g. the `--resume` picker). Line mode prints `[1] Accept changes ... [2] Test [3] Send for
   rework` and reads one line (empty/2 = Test; 1/accept = Accept; 3/rework = Rework); with
   non-interactive/piped stdin the prompt is skipped (test hint printed, input not consumed).
   - **Accept** runs `trial.Accept` (shows "Applying changes…"): in the fullscreen TUI it runs in the
     background (`trialBusy`, the result is picked up non-blockingly by `pollTrialAccept` in the main loop,
     so the UI stays responsive during `go build/vet/test`; a repeated Accept and starting a turn/`!`
     command are blocked while busy, only `/sessions`/`/detail` work; `/quit` and starting new turns are
     blocked by busy while the background Accept runs, exiting is possible via Ctrl+D, confirmed Ctrl+C or
     closing the window — in all these cases the TUI cancels the Accept `ctx` and waits for the rollback to
     finish (`shutdownTrialAccept`, up to a 15 s guard timeout) so the working tree is not left with
     `MERGE_HEAD`; the accept runs with a cancellable `ctx` and `pollTrialAccept` cancels it when the
     result arrives. Success requests a smooth restart into the production binary `bin/ares(.exe)` with
     `ARES_OPEN_SESSION` = current session; an error is shown in the transcript and the trial stays
     current. Line mode stays synchronous.
   - **Test** (or Esc) stays in the trial and shows the trial-mode hint; use `/evolution` to open the
     evolution session for fixes, `/agent` to choose an agent; restart ARES to return to production.
   - **Send for rework** runs `trial.Rework` (shows "Applying changes…"). Because the process runs FROM the
     trial binary, Rework sets phase `reworked` and keeps the trial binary (note `trial_kept`); the binary
     and state are removed at the next start of the production TUI by `trial.Cleanup`. On success the TUI
     requests a smooth restart into production with `ARES_OPEN_SESSION` = the evolution session recorded in
     the trial state (`session_id`; if empty — the current session); an error is shown and the trial stays
     current.
5. `/evolution` in the TUI: in a release/production run it creates a new "ARES evolution" primary session,
   clears the transcript and switches to it; in a trial build it opens the recorded evolution session from
   the trial state (transcript loaded, `autoTitle=false`) or shows the localized error
   `tui.evolution.noSession` when the recorded id is missing/invalid (no new session is created). Both
   modes; during a running turn the command shows the busy status and does nothing.

Limitations: the post-turn trial build notice in line mode is informational only (no prompt). After an
Accept/Rework error the dialog (fullscreen) / prompt (line mode) is closed and not re-opened — accept/rework
retry is only by restarting ARES (in line mode the normal input loop continues after the error).

Prompts: every agent uses a pi-style coding-assistant base; self-evolution instructions (evolution branch,
`self_branch`/`self_checks`/`self_commit`/`self_push`/`self_merge`, `self_trial`, `evolution_setup`, docs,
integrations) are added as a separate block only when the ARES root is a repository (`PromptOptions.Evolution`);
a normal task is to work as an assistant.

Rebuild readiness: ARES sources — `~/.ares/src` (`ARES_SRC_DIR`), Go SDK — `~/.ares/go` (version not lower
than the `go` directive in `go.mod`). Checking and preparing: the `evolution_setup` tool (`status` /
`install`), `ares setup-src`, `ares setup-go`, `ares doctor`. On the first evolution request the agent checks
readiness and, if the sources or the Go SDK are missing, asks the user for permission to download them;
downloads happen only after explicit consent. After the sources are cloned into `~/.ares/src` the new root
is picked up automatically on the next agent turn (no restart or new session needed): `AgentSystem.Run`
switches `RootDir` from a non-repo directory to the resolved repo root and resets the cached repo/evolution
prompt lines; an explicit repo root is never replaced. Trial-UI hints/offers and update checks read
`rt.RootDir` and therefore pick up the new sources only after an ARES restart.

### Self-update from GitHub releases
A separate binary update from published GitHub releases (the git-based `self_*` evolution, `self_trial` and
`evolution_setup` above are unchanged).

- **When the check runs**: on TUI startup (fullscreen: a background check after the first frame — the TUI
  opens and accepts input immediately; line mode: a synchronous check after the welcome output but BEFORE
  the `--resume` session list, so a `y/N` answer is read from the same input reader before the list is
  printed) and on the explicit `ares update` command. `ares run`, `rpc`, `web` and
  other commands do not run the startup check. Skipped when `ARES_UPDATE_CHECK` is `0`, `false`, `off` or
  `no` (case-insensitive; default on; when disabled, the fullscreen background goroutine and network
  request are not started), when the current version is empty, `dev` or not parseable (numeric
  `vX.Y.Z`-style with 2–4 components; release tags are `v0.0.0.N`), or when no GitHub repository is known.
- **Repository and API**: the repo is `buildinfo.Repository`, else resolved from git/`ARES_GITHUB_REPO`
  (`buildinfo.Resolve`); the check is `GET <apiBase>/repos/<owner>/<repo>/releases/latest` with a 10 s
  context timeout in the fullscreen TUI (background) and 5 s in line mode (synchronous); network/API
  errors are ignored silently. `ARES_UPDATE_API_URL` overrides the API base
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
- **Fullscreen TUI**: the update is checked in a background goroutine after the first frame (10 s timeout;
  only when the check is enabled), so the TUI opens and accepts input immediately. When a newer release is
  found, `onStartupUpdateChecked` stores the pending update and opens a confirm dialog "Update available"
  ("ARES <latest> is available (current <current>). Update now?") only if no dialog is open and no
  turn/update is running (`dlg == nil && !running`); otherwise the offer waits and is shown after the dialog
  closes or the turn finishes (with `--resume` the `/sessions` picker opens first and the update dialog is
  shown after the picker closes — the pending update is kept until then). The dialog has the safe
  default **No**. No → the tag is remembered as `skipped_tag` in the
  cache and the status shows "update skipped" (the same tag is not offered again from a fresh cache;
  `ares update` still checks explicitly). Yes → asynchronous install (status "downloading update:", input
  locked, 5 min timeout): download, sha256 verification, binary replacement; success adds "ARES updated to
  <latest>. Restart ARES.", real failures an error block "update failed: …" (secrets redacted, URLs masked).
  Esc/Ctrl+C cancels the download/replace and shows the canceled status/plain block instead of an error. The
  new version runs after a restart.
- **Line-mode TUI**: the check is synchronous with a 5 s timeout after the welcome output; the update offer
  comes before the `--resume` session list. With an interactive terminal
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

### Lineage: Pi and OpenCode

- Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.; written in TypeScript/Node.js) is the
  basis of ARES: its base mechanisms were reimplemented from scratch in Go; no Pi code is used.
- OpenCode (https://opencode.ai, MIT) is the inspiration for the agent configuration format and UX: the
  `agents.<id>` map, `mode` (`primary`/`subagent`/`all`), the `provider/model#variant` model syntax, system
  prompt, `hidden`/`disabled`, `default_agent`, and the spirit of the built-in `build`/`plan` agents; the
  format is implemented by ARES itself (`agents.json`), no OpenCode code is used.
- Mechanisms ported from Pi: unified LLM API (OpenAI-compatible and Anthropic, SSE streaming, reasoning
  effort, timeouts, usage), agent loop with tools/subagents/steering & follow-up queues, parallel tool
  execution and tool/request/turn hooks, transient retries and overflow/`length` recovery, failed
  (non-executed) tool results for `length`/`max_tokens` finishes with tool calls, TUI mechanisms
  (differential rendering, themes, editor, slash suggestions, `@file`, `!command`, double-Esc, Ctrl+G
  external editor, dialogs, markdown, sanitization), JSONL session storage as an entry tree (`/tree`,
  `/session fork`, `/session clone`, labels), context compaction, JSON event stream (`run --mode json`), RPC
  mode and `run --continue/--fork/--name/--no-session` flags, skills, prompt templates, provider/model and
  settings menus (`/settings`: Providers — Connect/List/Models, Agents, Default model, Fallback, limits;
  `/model`, `/thinking`, `models.json`, refresh of provider models from `GET /models`), session picker
  `/sessions` (`/sessions new`, `/sessions import`), import of Pi and OpenCode sessions (`/sessions import`,
  `ares sessions import`), copy via `/session copy`, image attachments in user messages
  (png/jpeg/gif/webp, up to 4 × 5 MiB: `--image`, `@<path>`, web composer), workspace context files
  `AGENTS.md`, MCP client over stdio and streamable HTTP (`mcp.json`, tools `mcp_<server>_<tool>`; tools
  only — no resources/prompts/sampling, no legacy HTTP+SSE), OpenCode Go provider preset (`opencode-go`,
  `OPENCODE_API_KEY`; `User-Agent: ares/<version>` and `x-opencode-session: ses_<session>` headers).
- NOT ported from Pi: extensions/packages, subscription OAuth login (API-key only; presets and `models.json`
  are lookup data), a live network-refreshed multi-provider model catalog (instead ARES ships an expanded
  static catalog generated from a models.dev snapshot plus `models.json` for custom providers/models; a
  free-form id can be typed), arbitrary (custom) session tree entries and Pi's separate usage entries (ARES
  keeps usage in `<session>.usage.jsonl`).
- Everything else is ARES's own: agents and delegation (`agents.json`, legacy `roles.json`), tasks and
  projects, the knowledge store, self-update/evolution branches, binary self-update from GitHub releases
  (`ares update`), integrations, the web UI, Go SDK setup/rebuild readiness, trial builds.

