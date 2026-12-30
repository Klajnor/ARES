# Testing reference (developer)

Navigation: [Documentation index](../README.md) · [Architecture](architecture.md) · [Agent core](agent.md)

Full test inventory. Rules: tests run offline (httptest, temp dirs, local git/go; no network), use fake LLMs and deterministic fixtures; no `-race` on Windows (no cgo). Run with `go test ./...`.

Cost budget / prompt prefix / knowledge auto-context tests: `internal/roles/max_cost_test.go`
(`TestAgentsJSONMaxCostUSD` — `Load` + `ValidateAgentsContent` + `SetAgentModel`/`ResetAgentModel` round-trip
of `max_cost_usd`), `internal/roles/prompts_cache_test.go` (`TestBuildSystemPromptStablePrefixUnderVolatileChanges`),
`internal/agent/budget_test.go` (`TestRunAgentBudgetStopsBeforeStepAndPrepare`,
`TestRunAgentZeroBudgetKeepsMaxSteps`, `TestAgentSystemSharedBudgetWithSubagent` — shared tracker with
`delegate`, fresh budget on the next turn of the same session, `TestAgentSystemBudgetPriorityRoleOverGlobal`),
`internal/agent/prompt_prefix_test.go` (`TestRunSystemPromptKeepsCommonPrefixAcrossTurnChanges`),
`internal/agent/knowledge_context_test.go` (`TestBuildKnowledgeContextBlockLimitsAndSanitize`,
`TestAgentSystemKnowledgeAutoContext` — block only for root non-ephemeral turns, never in history),
`internal/knowledge/relevant_test.go` (`SearchRelevant` ranking, stop words, single-token threshold, caps,
missing/corrupt dirs), `internal/knowledge/store_test.go` (`TestWriteRejectsOversizedNote`,
`TestSearchSkipsOversizedAndSymlinkFiles`, `TestSearchCaps` — note size limit and search caps/symlink skip),
`internal/cli/budget_test.go` (`TestRunExitCodeOnBudgetLimit` — exit 2 + localized
notice), `internal/interfaces/tui/tui_test.go` (`TestEventTextBudgetDone`), `internal/config/config_test.go`
(`TestLoadConfigMaxCostUSDBudget`, `TestLoadConfigKnowledgeAutoContext`).

Test speed and environment isolation:
- `buildinfo.Resolve` caches git data per normalized `rootDir` (`Abs`+`Clean`, lowercase on Windows) for
  the process lifetime (`sync.Map`; env `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO` and ldflags globals are
  still read on every call) and skips git entirely when no `.git`/bare repo (`HEAD`+`objects`) exists in
  `rootDir` or its parents. Production invalidates the cache with `buildinfo.ResetCache()` after repo
  mutations (`trial.Accept` after git ops and before `buildProductionBinary` + deferred on exit;
  `self_merge` deferred; `self_branch` create/switch; `self_commit`; `self_reset`). Tests that mutate a
  repository in the same directory at runtime call `buildinfo.ResetCache()` too (`trial`/`selfupdate`/
  `buildinfo` fixture helpers do this after fixture git commands); `TestResolveCacheHit` proves that a
  warmed cache still returns old git data after a new commit/remote until `ResetCache`.
- TUI tests are isolated from the process environment: `NewTheme`/`ResolveThemeName` are called with an
  explicit env map (never `nil`) where the theme matters, and `TestResolveThemeName` sets `NO_COLOR`,
  `ARES_THEME`, `COLORTERM` to empty; full runs stay green under `NO_COLOR=1 TERM=dumb`.
- Fullscreen TUI tests wait for `Usage: calls=N` (session usage after a finished turn) instead of counting
  repeated `Usage:` substrings in redrawn frames, so they do not race with the turn goroutine; `/quit` is
  only sent when the turn is finished. `runFullscreen` waits (`WaitGroup`) for cancelled turn/operation
  goroutines before returning, so `t.TempDir` cleanup cannot race with session writes.
- `tools/builtin` stubs `projectChecks` in `self_merge`/`self_checks` tests; only `TestSelfChecksGoModule`
  runs a real `go build/vet/test` on a tiny module.
- `internal/mcp` waits for process exit (`cmd.Wait`) after stdout EOF before formatting the stderr tail, so
  the stderr marker is not lost to a race with the stderr copier.
- `t.Parallel()` is used only by tests that do not call `t.Setenv`/`t.Chdir` or touch package-level state.
- RootDir upgrade tests (`internal/agent/rootdir_test.go`) stub the package-level `resolveRootDir` with a
  temp `module ares` repo (env-aware resolver; these tests are not `t.Parallel()` because the stub is
  global); existing agent tests whose temp `RootDir` is a non-repo dir mark it as an
  explicit repo root (tiny `go.mod`) where they rely on `self_list` seeing that directory. `internal/interfaces/tui`
  tests cover the tree hint/selection/wide truncation/mono marker, mouse disable (`ARES_MOUSE=0`), terminal
  `Leave` after `SetMouse(false)`, cancelled-turn activity marker and background foreign-busy queue; new
  tests for cost formatting (`fsutil.FormatCostUSD`, TUI, CLI), `ares roles` unlimited steps,
  `internal/term` extended mouse buttons (`b&128`), and terminal OSC 0 title / OSC 9;4 progress / bell
  (`terminal_osc_test.go`).
- CI (`.github/workflows/ci.yml`): `test-ubuntu` runs Build, Vet, `Gofmt` (`gofmt -l .` recursively checks
  every `.go` file in the checkout working tree; gofmt does not skip dot-directories, but `.git` is absent
  from a checkout, so all tracked `.go` files are checked and empty output means clean formatting) and
  Test; `test-windows` runs Build, Vet, Test; both with `CGO_ENABLED=0`.
  `test-race` on `ubuntu-latest` builds with `CGO_ENABLED=0` and runs `go test -race -count=1 ./...` with
  `CGO_ENABLED=1` (race needs cgo; still no `-race` locally on Windows). `.gitattributes` pins
  `*.go text eol=lf`, so gofmt on Linux sees LF blobs (a CRLF Windows working tree makes local `gofmt -l .`
  noisy — verify blobs via `git cat-file blob HEAD:<path>` before committing).
- New tools/UX tests: `internal/tools/builtin/edit_test.go` (`TestEditUniqueReplaceAndRootPriority`,
  `TestEditCRLFAndLFPreserved`, `TestEditMixedLineEndingsPreserved`, `TestEditErrorsAndNoChange`,
  `TestEditGuards`, `TestEditReadOnlyRolesDenied`,
  `TestEditParallelFileLock`, `TestEditPreservesFilePermissions`), `write_lock_test.go`
  (`TestPathLockKeyCanonical`, `TestWithPathWriteLockSerializesSameFileSpellings`,
  `TestPathWriteLocksMapNoGrowth`, `TestPathWriteLockMutualExclusion`,
  Windows-only `TestPathLockKeyWindowsNormalization`), `internal/fsutil/rename_windows_test.go` (Windows-only:
  `TestIsRetryableRenameError`, `TestRenameFileAtomicRetriesTransientErrors`,
  `TestRenameFileAtomicNonRetryableAndDeadline`), `search_test.go`
  (`TestGrepMatchesSkipsAndFormat`, `TestGlobPatternsAndLimits`, `TestMatchGlobEdgeCases`), `self_test.go`
  paging of `big.txt` (`start_line=1001`), binary/long-line/20 MB file; `shell_test.go`
  (`TestShellCommandArgs`, `TestShellExecTimeoutWithOutput`, `TestShellExecOutputLimitKeepsHeadAndTail`);
  `internal/selfupdate/buffer_test.go` (`TestBoundedStreamBufferDirect`, `TestRunProcessBoundedOutput`,
  `TestRunProcessTimeoutKillsUnixProcessGroup` — Unix-only at runtime), `process_test.go`
  (`TestRunProcessTimeoutWrapsErrTimeoutAndDeadline`, `TestRunProcessCancelReturnsCtxErrorWhenKillFails`,
  `TestRunProcessCancelKillErrorDetailKeepsContextErr`, `TestRunProcessEnvCanceledDuringRunKillsProcess`),
  `manager_test.go`
  (`TestManagerResetDeniedOnMain`/`TestManagerResetDeniedOnMaster`); `internal/agent/partial_cancel_test.go`
  (`TestPartialAssistantTextSavedOnCancel`, `TestPartialAssistantPushFailureReportedOnCancel`,
  `TestCancelBeforeFirstDeltaSavesNothing`,
  `TestCancelDiscardsPartialToolCalls`), `internal/agent/fallback_partial_test.go`
  (`TestRunAgentFallbackEmittedDeltaThenFailed`, `TestRunAgentFallbackAllCandidatesFailedDetails`,
  `TestRunAgentPrimaryEmittedDeltaThenFailedSavesPartial`), `internal/agent/fallback_test.go`
  (`TestRunAgentFallbackEligibility` with 402/balance/quota cases, `TestIsFallbackEligibleErrorMoneyAndQuota`,
  `TestRunAgentFallbackOnInsufficientBalance402`), `internal/agent/prompt_ctx_test.go`
  (`TestRunCanceledContextReturnsBeforePromptAndLLM`,
  `TestEvolutionAndRepoPromptLineCanceledContextNotCached`),
  `internal/knowledge/relevant_test.go` (`TestSearchRelevantCtx`),
  `internal/buildinfo/buildinfo_test.go` (`TestResolveCanceledContextDoesNotPoisonCache`),
  `internal/sdk/version_test.go` (`TestStatusCtxCanceled`);
  `internal/interfaces/tui/verbose_tools_test.go`
  (`TestVerboseToolsToggleCtrlO`, `TestVerboseToolsCtrlODuringRunAndLegacyKey`,
  `TestVerboseToolsCtrlOIgnoredInDialog`, `TestToolBlocksShowRoleTags`,
  `TestVerboseToolResultSanitizesANSI`, `TestVerboseToolResultLimitInVerboseMode`,
  `TestLoadSessionTranscriptFullToolTextAndVerbose`, `TestRunWithSignalCancel`,
  `TestRunTurnWithSignalsNormalTurn`); `internal/roles` (`TestNewEditAndSearchToolsInRoleMatrix` —
  `edit`/`grep`/`glob` in the role matrix: `build`/`worker`/`worker-very-smart`/`orchestrator_smart`/
  `orchestrator` have `edit`, while read-only `reviewer`/`plan` do not (also not via `ToolsForRole`);
  `TestOrchestratorsHaveEditWithoutSelfMutators` — orchestrators have `edit`/`shell_exec`/`self_checks`/
  `grep`/`glob` and `delegate` but no `self_write`/`self_commit`/`self_reset`/`workspace_write`, and their
  RU/EN prompts allow targeted edits/tests while requiring delegation of the main work to the worker).
- Tool permissions tests: `internal/permissions` (`policy_test.go`: `TestWildcardMatchExhaustive` —
  exhaustive greedy-vs-recursive wildcard comparison over all patterns of length ≤5 from `{a,b,*,?}` ×
  strings of length ≤5 from `{a,b}`, plus validation/last-match-wins/`simple_only`/`read_only_shell`/
  `SafePreset`/`GrantKey`/`TestPolicyAgentViewHelpers` (`AppliesToRole`/`AppliesToTool`/`Conditional`/
  `EffectiveDecision`/`IsReadOnlyRole`); `manager_test.go`: grants isolation, deny never overridden, grant cap, concurrent
  `Decide`/`GrantSession`/`SetPolicy` for `-race`); `internal/agent/permission_hook_test.go`
  (`TestPermission*`: deny blocks with paired `Error: Blocked`, once is not remembered, session grant spans
  new `AgentSystem`s and is session-scoped, live deny over a grant, no-callback denial, delegate isolation,
  SafePreset chain block, secret masking in Summary, empty-policy allow-all + external `BeforeToolCall`
  preserved); `internal/app/permissions_runtime_test.go` (DB persistence/validation, corrupt JSON fallback,
  live update on an existing `AgentSystem`, shared grants across `NewAgentSystem`, empty policy no callback)
  and `opencode_import_mixed_test.go` (mixed literal+template secret headers and new secret markers);
  `internal/interfaces/tui/permission_ui_test.go` (Esc/Ctrl+C = deny, once/session picks, sanitized wrapped
  summary in dialog, two-session queue without cross-talk, stale request denied without dialog, cancel closes
  dialog/rejects queue, `/settings` → "Permissions" preset and `read_only_shell`, clear grants).
- Race-detector regressions (found by CI `test-race`): `internal/agent/ctxsync_test.go`
  `TestConcurrentRunUpgradeRootDirSnapshot` (parallel `Run` on different sessions + direct
  `upgradeRootDir()`/cache/snapshot reads on one `AgentSystem` with non-repo `RootDir` and a stubbed
  `resolveRootDir`, implicit and explicit workspace branches; no `t.Parallel`) covers the
  `upgradeRootDir`/`s.Ctx` race; `internal/interfaces/web/settings_concurrent_test.go`
  `TestSettingsEnvConcurrentReadsWrites` (8 goroutines × 25 iterations of parallel HTTP `GET /api/settings`,
  `/api/knowledge`, `GET`/`POST /api/sessions` and `POST /api/settings` changing `ARES_MODEL`/
  `ARES_REASONING_EFFORT`; no `t.Parallel`) covers reading the `rt.Env` map in `settingsResponse` vs
  `PersistSettings` writing it; `TestSettingsGetConcurrentWithSelfConfigApply` (parallel `GET /api/settings`
  + `/api/knowledge` while the real `self_config` tool runs `action:"apply"` with a local `httptest` model
  probe; asserts `ok:true` applies and probe calls > 0) covers `self_config apply` inside a turn racing with
  web snapshots. `internal/app/settings_snapshot_test.go`: `TestSnapshotSettingsIsolatedFromPersist`
  (`Config` by value + `Env` map copy isolated from `PersistSettings`),
  `TestNewAgentSystemIsolatedFromPersist` (own `&cfgCopy`, never `&r.Config`) and
  `TestParallelSelfConfigApplyAndSnapshots` (real `self_config apply` on a local `httptest` probe parallel
  with `SnapshotSettings`/`NewAgentSystem`/`runtimeEnv`; asserts `ok:true` and probe calls > 0).
  `internal/agent` `TestNewAgentSystemCopiesEnvMap` (defensive `Env` copy). Existing
  `TestSettingsGetConcurrentWithPost` stays unchanged.

`*_test.go` with `testing`, no network (httptest/temp dirs; local git/go; the `internal/tools/builtin` helper
`newGoRepo` creates a test repo whose `.gitignore` ignores `example`): settings DB (`internal/settings`:
SQLite file/table creation, round-trip, empty-key rejection, persistence across reopen, concurrent access;
named provider keys `keys_test.go`: `TestProviderKeysCRUDAndActive` — add/list/update/rename/set active/
delete, first key auto-active, deleting the active key promotes the first remaining, `ActiveProviderKey`
decrypts, `HasProviderKeys`; `TestProviderKeysValidationAndHint` — empty provider/name/secret rejected,
duplicate name per provider rejected, hint `…`+last4 (or `…` for short secrets), secrets absent from the
`ProviderKey` metadata; `TestProviderKeysIsolationAndPersistence` — keys are per provider, survive reopen,
one active per provider; `TestProviderKeysTamperedSecret`, `TestProviderKeySecretAndLocalizedDecryptError` —
a tampered `key_enc` → localized `settings.keys.decryptFailed` error without secret/ciphertext, error
language follows the requested language, `ProviderKeySecret` decrypts a specific key), machine-bound
encryption
(`internal/security`: `machinekey_test.go` `TestProtectUnprotectRoundTrip`, `TestProtectSecretRejectsEmpty`,
`TestTamperDetection`, `TestUnprotectUnknownFormat`, `TestV1ForeignMachineSimulation` — a `v1:` secret
encrypted for another machine cannot be decrypted; `machinekey_other_test.go`
`TestV1CurrentMachineMatchesProtect` — on non-Windows `ProtectSecret` produces `v1:` and round-trips,
`TestEmptyMachineIDFailsClosed` — an empty machine id fails with an explicit error; `secret_register_test.go`
`TestRegisterSecretMasksInRedact` — `security.RegisterSecret` makes `Redact`/`RedactAny` mask the secret),
CLI doctor key presence (`internal/cli/providerkeys_test.go` `TestDoctorHasAPIKeyStoredEnvAndNone` —
`has_api_key` true for an explicit env key, stored `provider_keys` (matched preset or `custom`, presence
check without decrypt), or a non-empty `KeyEnv` env; false otherwise; no DB creation),
config/settings DB loading (legacy `.env` import once with settings-dir precedence, non-empty DB ignores
`.env`, process env overrides DB, missing files), `TestValidReasoningEffort` (empty, `minimal`, `low`,
`medium`, `high`, `xhigh`, `max` valid; `off`, `none`, `unset`, `extreme`, `turbo`, `HIGH`, ` min ` invalid),
language, i18n en/ru,
LLM client (OpenAI + Anthropic request/response mapping, tool loop, empty key, 401/403 hints, timeout on
hung body, fallback ids, usage incl. reasoning/cache; streaming OpenAI/Anthropic SSE text/tool-call/thinking/
usage deltas, plain-JSON fallback, HTTP error, timeout; `anthropic_test.go`
`TestAnthropicThinkingByEffortAndMaxTokens`: budgets minimal 1024 (= low) / low 1024 / medium 4096 / high 8192 /
xhigh 16384 / max 32768, no thinking when unset; `anthropicTokenPlan`: default `max_tokens` 8192 →
8192 (no thinking) / 9216 / 9216 / 12288 / 16384 / 24576 / 40960 (thinking target `budget + 8192`), limit clamp
(e.g. limit 12000 → max_tokens 12000, budget 7904; limit 1000 → thinking off), probe 8 stays 8; new
`features_test.go` covers max_tokens fields, headers, reasoning map, prompt caching, BearerAuth, CostRates
and `errors_url_test.go` covers URL in errors/redirect/secret masking; `auth_hint_test.go`
(`TestAuthHTTPErrorHintLocalized`) checks the 401/403 key hint is localized by `ARES_LANG` (EN has no
Russian text, still contains `AI_API_KEY`/`Providers`, anthropic adds `x-api-key`), while the older
`AI_API_KEY` substring assertions stay untouched), storage
(sessions/messages/cascade/broken lines/
large lines/usage; usage file rotation (`usage_rotation_test.go`: `TestAddUsageCapsFileSizeAndKeepsNewest`,
`TestReadUsageCapsLegacyOversizedFile`); entry tree: message envelope round-trip, legacy bare-message compatibility, branch walk via
`leaf_id`/`parent_id`, compaction projection, fork/clone; `tree_nav_test.go`: `SetSessionLeaf` (prefix,
sibling, clear + new root, unknown entry/session), `TestSetSessionLeafClearsLegacySession` (legacy last-entry
fallback, `leaf_cleared` empty history, next message becomes a root, switch back to a legacy entry clears
the flag), `AddBranchSummary` (envelope/`from_id`, projection,
subsequent message, raw JSONL, fork/clone), entry labels (`SetEntryLabel`: trim, 80-rune limit, rename/update
keep labels, fork/clone copy only copied labels, no shared map, remove), `session_entries_test.go`
(`TestSessionSettingsEntriesRoundTrip`: trims/lowercases, envelopes, branch walk, projection ignores the new
kinds; `TestActiveSessionSettingsBranchLocalAndLatest`: latest on the active branch, branch-local, empty
level/empty fields; `TestSessionSettingsValidation`: bad provider/model/level (`ultra`, `off`, `none` and
`unset` are rejected as levels)/empty/201-rune name, all six levels `minimal`/`low`/`medium`/`high`/`xhigh`/`max`
accepted by `AddThinkingLevelChange`, unknown
session errors; `TestSessionSettingsForkClone`: clone/fork copy the entries and their labels),
`messages_meta_test.go` (`TestGetMessagesCorruptMetaReturnsError`: corrupt `<id>.json` → error from
`GetMessages`/`GetBranchEntries`, missing metadata not an error),
`images_test.go` (`TestMessagesWithImagesRoundTrip` — user message `Images` survive a JSONL write/read and
`GetMessages`; `TestMessagesWithFourLargeImagesRoundTrip` — 4 × 5 MiB images go through
`AddMessage`/`GetMessages`, `GetEntries`, the compaction projection and `ImportSessionFromJSONL` (large
~28 MiB lines); `TestImportExportPreservesImages` — export + import keep the persisted images),
`import_test.go` (`TestImportSessionFromJSONL`: header + `llm.Message` lines roundtrip, header `id`
preserved, title/role trimmed, `created_at` kept, workspaces normalized lexically and deduped, registered
`project` kept, chained entries with leaf = last, no labels; `TestImportSessionFromJSONLMetaRules`: taken id
→ fresh 32-hex id, 200-rune title cap, unknown project cleared, default role/title, invalid header id
(`../evil`) → fresh id, orphan `<id>.jsonl` → fresh id and the orphan file is left untouched;
`TestImportSessionFromJSONLZeroMessagesAndBrokenLine`: zero messages allowed, broken message lines and
`null`/`{}` lines (empty/missing role) skipped, chain/leaf intact; `TestImportSessionFromJSONLErrorsAndReimport`: missing
file, empty/invalid/bare-message/wrong-type/null/array headers → error and no sessions created, re-import
preserves the first id and gives the second a fresh one), `import_data_test.go` (`TestImportSessionData`:
the shared `ImportSessionData(ImportHeader, msgs)` path — role/title/created_at preserved, duplicate
workspaces deduped, empty-role messages skipped, tool calls/results kept, entries chained with leaf = last,
defaults `Новая сессия`/`orchestrator`/now, header `id` reused when free, zero messages allowed);
`internal/sessionimport/sessionimport_test.go` (`TestParsePiV3TreeLeafAndToolCalls` — Pi v3 tree: leaf =
last entry, dead branch excluded, `thinking` skipped, `toolCall.arguments` compact JSON string,
`toolResult` → role `tool`, `isError` → `Error: ` prefix, `session_info` title, `cwd` → workspace,
`compaction`/`model_change` skipped; `TestParsePiV1LinearAndTitleFallback` — linear v1 order, title from
first user text (whitespace collapsed) or file name; `TestParseFilePiDirectoryAndDetectionErrors` — recursive
`*.jsonl` up to depth 4 sorted, ARES JSONL/empty → `ErrNotExternal`, missing → not-exist, broken line and
empty dir → errors; `TestParseOpenCodeV2` — temp SQLite fixture: root sessions only (child skipped), `seq`
order, `text`/`tool` parts → assistant + paired `tool` messages, error tool part → `Error: ...`,
`reasoning`/`synthetic`/`idle`/`compaction` skipped, `directory`/`agent`/`time_created`, DB bytes/mtime
unchanged, no `-wal`/`-shm`/`-journal` sidecars; `TestParseOpenCodeV1` — v1 `session`/`message`/`part`
fixture, root filter, text + tool output; `TestParseOpenCodeUnsupportedSchemaAndDir` — unknown schema error,
directory with `opencode.db` → OpenCode), knowledge, self/workspace path guards (case, `..`, absolute paths, symlink/junction
escapes and protected-dir junctions, custom dataDir/knowledgeDir, `.env*` incl. `.envrc`), shell_exec,
redact/MaskURL, selfupdate (git wrappers, branches, push to bare/file://, merge with checks/conflict/abort/
push target), `self_branch` (`internal/tools/builtin/evolution_test.go`: `create` requires `name`, any name
not starting with `evolution/` gets the `evolution/` prefix, invalid/duplicate names and role restrictions,
switch with exact names), `ask_user` tool (`internal/tools/builtin/askuser_test.go`):
`TestAskUserToolSchemaAndMode` (sequential, one `question` string property, required, non-empty
description), `TestAskUserToolNoInteractiveUser` (nil callback → error EN `no interactive user`/final-reply
hint and RU «нет интерактивного пользователя»), `TestAskUserToolEmptyQuestion` (missing/empty/whitespace/
number → `question is required`, callback not called), `TestAskUserToolCallbackAnswer` (trimmed question
passed to the callback, trimmed answer returned), `TestAskUserToolCallbackErrorAndCancellation` (callback
error wrapped `ask_user: …`; canceled context error),
buildinfo (fallback, masking), configurable agents/roles (defaults, merge, custom role/primary,
replace_defaults, `"*"`, unknown tool, delegate_to incl. `[]`, max_delegation_depth 1/2, env priority,
api_key_env, relative ARES_ROLES_FILE, provider/reasoning validation incl. global env and `roles.json`
levels `minimal`/`xhigh`/`max` accepted and invalid `extreme`/`turbo` rejected, llm_timeout
resolution/validation; `agents.json` — `internal/roles/agents_config_test.go`:
`TestAgentsJSONModelStringPresetAndEffort` (`"preset/model#effort"` resolves preset API/base URL/model and
reasoning effort; explicit `provider` without `base_url` clears the preset-derived base URL so the
provider default applies, explicit `base_url` still wins), `TestAgentsJSONModelObjectAndExplicitOverrides`
(object form `{preset, model, thinking}`, explicit `thinking`/`provider`/`base_url` override preset),
`TestAgentsJSONCustomProviderFromModelsJSON`
(preset from `models.json`), `TestAgentsJSONCustomAgentDefaultsAndDisable` (custom agent defaults: mode
`primary`, default `delegate_to`; `disabled: true` removes builtin/custom; hidden kept out of
`PrimaryAgents`), `TestAgentsJSONValidationErrors`
(strict JSON/unknown fields, missing `system`/`tools`, bad ids, unknown preset, `default_agent`
missing/disabled/hidden/mode, `delegate_to` unknown/disabled/mode, unknown tool, `delegate` in tools),
`TestAgentsJSONStepsAlias` (`steps` alias), `TestAgentsJSONEnvOverridesAndLegacyRolesPrecedence`
(role env > agents.json > legacy roles.json > defaults; with agents.json `roles.json` only overrides
existing agents), `TestAgentsFileLookup` (`ARES_AGENTS_FILE` must exist; settingsDir → dataDir),
`TestAgentsLegacyPrimaryModeValidation`, `TestAgentPromptEscalationAndSimpleOrchestrator` (pi-style base +
role blocks: smart prompt escalates to worker-very-smart; simple orchestrator has no escalation and never
mentions worker-very-smart; `Evolution=false` has no evolution instructions, `Evolution=true` adds
`evolutionBlock` with the self_branch current/list restriction; orchestrator prompts allow targeted edits
(`edit`) and tests/scripts (`shell_exec`) but require delegating the main work to the worker),
`TestBuildAndPlanAgents` (build: worker tools, no delegate, pi-style base + role block, evolution block
with Evolution=true; plan: read-only tools, prompt forbids modifications; tool matrix extended for the new
agents, including the `ask_user` matrix — `orchestrator_smart`/`orchestrator`/`build`/`plan` have it,
`worker`/`reviewer`/`worker-very-smart` do not, `BuiltinToolNames["ask_user"]`),
`internal/roles/prompts_evolution_test.go` (`TestBuiltinPromptBaseAndEvolutionGating` — all built-in roles
have the pi-style base, no evolution tokens without `Evolution` and the block with it;
`TestPromptEfficiencyRules` — reviewer sync tests/large timeout, worker single `self_checks`/docs in the
same assignment, orchestrator anti-churn rules; `TestCustomPromptEvolutionGating`),
`internal/agent/prompt_evolution_test.go` (`TestRunSystemPromptSelfUpdateGatedByRepoRoot` — non-repo RootDir
has no evolution block/Rebuild line, ARES repo RootDir has both; `TestEvolutionPromptLineEmptyOutsideRepo`),
`TestAgentsJSONWithOnlyRolesLegacyReplaceStillWorks`
(legacy `roles.json` semantics without agents.json), `TestHiddenSubagentExcludedFromDefaultDelegateTo`
(hidden agent excluded from default `delegate_to` lists but delegable by explicit name),
`TestAgentsJSONCustomAgentLegacyRolesOverridePrecedence` (legacy `roles.json` may override fields of a
custom agent from `agents.json`, only fields `agents.json` did not set; env still wins),
`TestAgentsDefaultPrimaryIsSmart` (default `orchestrator_smart`); read-only roles `plan`/`reviewer`/`explore`
enforced in tools (`internal/tools/builtin/readonly.go` `isReadOnlyRole`; covered in `go_sdk_test.go`,
`evolution_setup_test.go`, `projects_test.go`, `evolution_test.go`, `edit_test.go` — `install` of `go_sdk`/
`evolution_setup` denied, `task_set_projects`/`task_set_status` denied, `self_branch` create/switch denied
while `current`/`list` allowed, `edit` denied — only for `plan`/`reviewer`/`explore`; `orchestrator_smart`/
`orchestrator` are not read-only roles and do have `edit`; `TestSelfBranchTool` loops over `orchestrator_smart`,
`orchestrator`, `reviewer`, `plan` and `explore`); built-in `explore` role tests
(`internal/roles/explore_test.go`: role properties, `builtinOrder` once, `orchestrator_smart` default
delegate list ends with `explore`, simple `orchestrator` stays `worker`/`reviewer` only, real builtin
`ToolsForRole` = 8 parallel read-only `exploreTools`, RU/EN prompts and orchestrator prompt rule,
`agents.json` model override, `disabled: true` filtered from the default `delegate_to`, explicit
`delegate_to` to disabled still errors); `internal/app/explore_guard_test.go` expands `explore` `tools` in
`agents.json` and proves `edit`/`self_branch` create/`self_config` apply/`task_set_status` are still denied;
parallel delegation (`internal/agent/explore_parallel_test.go`): `toolExecutionSequential` unit cases
(global sequential never calls the predicate, all/any approved, nil predicate, unknown tool),
`buildParallelSafeDelegatePredicate` unit cases (`explore`/custom read-only yes; `worker`/`reviewer`
with `shell_exec`/custom `shell_exec`/`mcp_*`/ghost/invalid JSON no), barrier end-to-end test proving two
`explore` delegations actually overlap (`maxSeen == 2`, `role:"tool"` order `call_a`,`call_b`, distinct child
sessions, two subagent start/end OK events), non-overlap tests for mixed batches (`explore`+`worker`,
`explore`+`reviewer`, `explore`+`self_write`) and `ARES_TOOL_EXECUTION=sequential` (`maxSeen == 1`),
semaphore limit test (6 parallel `explore` → `maxSeen <= 4` and `>= 2`, 6 ordered results/events),
canceled-context `delegate` creates no child session, ghost/explore and orchestrator-explore denial batches,
custom `finder_pure` parallel vs `finder_sh` sequential; primary-capable sessions (any role with mode `primary`|`all`, incl. legacy
`orchestrator`, run under their own saved role): `internal/app/agents_config_test.go`
`TestPrepareRunAcceptsLegacyOrchestratorSession` and `TestRuntimeAppliesAgentsJSONModelAndEffort`
(runtime uses the agents.json model/base URL/effort), CLI `internal/cli/legacy_session_test.go`
`TestRunLegacyOrchestratorSessionContinueFork` (`--session`/`--continue`/`--fork` accept the legacy
orchestrator session, clone keeps the role, subagent-only roles rejected), TUI
`internal/interfaces/tui/legacy_session_test.go` `TestLegacyOrchestratorSessionListAndUse` (fullscreen
`useSession` and `/sessions <id>` candidates accept it; subagent-only roles rejected) and web
`internal/interfaces/web/legacy_session_test.go` `TestMessagesAcceptsLegacyOrchestratorSession`
(`POST /api/sessions/:id/messages` accepts it, worker session rejected 400 `web.error.sessionRole`));
agents.json write helpers (`internal/roles/agents_file_test.go`): `TestAgentsFilePathLookup` (existing
`ARES_AGENTS_FILE` must exist — missing → error naming `ARES_AGENTS_FILE` — and resolves relative to
settings dir; settingsDir → dataDir fallback and priority; absent → `<settingsDir>/agents.json` for
creation), `TestCanonicalAndWriteAgentsContent` (2-space indent, no HTML escaping — `<coder>` preserved —
trailing newline, valid JSON; invalid content rejected without creating a file; `WriteAgentsContent` writes
exact bytes), `TestValidateAgentsContent` (candidate content merged, `Source` = `ARES_AGENTS_FILE` path,
missing `ARES_AGENTS_FILE` error, unknown field/tool/bad mode/unknown default errors),
`TestSetAndResetAgentModelPreservingFields`
(model/thinking saved, empty effort removes `thinking`, reset removes `model`/`thinking` while keeping other
fields/agents, reset of an agent whose entry becomes empty deletes the entry, reset of an absent agent/file is
a no-op), `TestSetAgentModelCreatesFileAndRejectsInvalid`
(file/parent dirs created; empty model/agent/path and invalid effort rejected),
`TestSetAgentFallbackPreservesFieldsValidatesAndClears` (`internal/roles/fallback_test.go`: fallback order and
other fields/agents preserved; clear removes `fallback` and an entry that held only fallback; missing file is
a no-op on clear and created on set; 9 items / duplicate / empty spec / empty agent / empty path rejected
without changing the file; RU duplicate error);
agent creation/deletion helpers (`internal/roles/agents_add_test.go`): `TestAddAgentAndDeleteAgent`
(`AddAgent` writes canonical `agents.<id>` with CRLF→LF `system`, `description`/`model`/`can_delegate`
handling, `Load` resolves mode/model/system/tools/delegate_to; validation errors: built-in/duplicate/empty/
space/slash id, bad mode, empty system, empty tools, empty tool name, `delegate` in tools, empty path —
the file stays unchanged; other agents/`default_agent`/fields preserved; `DeleteAgent` returns `true, nil`
and removes the entry, `false, nil` on repeat or missing file (file not created), refuses built-in/empty
id/empty path with `false, err`; RU localized
errors), `TestValidateNewAgentIDAndToolPresets` (`ValidateNewAgentID` format/built-in/already-exists;
`IsBuiltinAgent`; `ToolPresets()` ids `worker,reviewer,explore,all`, `all` = `["*"]`, worker has
`edit`/`shell_exec`, explore = the read-only search set, returned slices are copies);
self-configuration (`internal/app/selfconfig_test.go`): `TestSelfConfigToolRegistrationAndRoleMatrix`
(`self_config` registered with `ExecutionMode: "sequential"`, actions get/validate/apply, available to
built-in agents with `readTools` (not `explore`) / tool matrix), `TestSelfConfigGetNoSecrets` (agents_file path/exists/content,
effective default agent/agents/settings, base_url masked, no API keys/secrets), `TestSelfConfigGetMasksUserinfoInFileContent`
(`agents_file.content` stays valid JSON with userinfo in `base_url` masked, `content_masked: true`, warning,
password not leaked), `TestSelfConfigGetDoesNotMaskNonURLStrings` (system prompt containing `x:y@` and a
normal `base_url` without userinfo stay unchanged, `content_masked: false`, empty warnings),
`TestSelfConfigValidateSchemaErrorsNoNetwork`
(schema errors for validate/apply return `ok:false` with no probe requests), `TestSelfConfigValidateProbeSuccess`
(httptest probe server; distinct effective models probed, secrets not leaked), `TestSelfConfigProbeDedupeIncludesAPIKey`
(same endpoint/model with good/bad API keys probed separately — 2 probes, one ok, one failed, both keys
sent; probes now send `x-opencode-session` via `llm.WithSessionID`), `TestSelfConfigAnthropicProbe` (Anthropic agent probed via `x-api-key` on `/v1/messages`, no
Authorization header; validate + apply), `TestSelfConfigInvalidBaseURLMasksUserinfo` (invalid `ARES_BASE_URL`
with userinfo: errors/output do not leak the password, no probe), `TestSelfConfigValidateMissingAgentsFileNoProbe`
(missing `ARES_AGENTS_FILE` → `ok:false` error naming it, zero probes), `TestSelfConfigProbeFailureBlocksApply`
(probe failure → `ok:false`, no file write, runtime roles unchanged), `TestSelfConfigApplyConfigWritesCanonicalAndReloads`
(canonical `agents.json` written, `applied.agents_file`, runtime reloaded, note next turn),
`TestSelfConfigApplySettingsOnly` (settings persisted without creating `agents.json`, single probe),
`TestSelfConfigApplyBothConfigAndSettings` (2 probes, both applied), `TestSelfConfigSettingsValidationErrorsNoWrite`
(invalid setting values rejected without writes/probe; unsupported key e.g. `AI_API_KEY` rejected),
`TestSelfConfigRequiresConfigOrSettings`, `TestSelfConfigApplyRollbackRemovesCreatedFile` (hook failure after
mutations: created `agents.json` removed, DB/global settings and roles restored),
`TestSelfConfigApplyRollbackRestoresExistingFileAndSettings` (previous file bytes and DB settings restored),
`TestSelfConfigFailedApplyBeforePersistCreatesNoDB` (hook error at write before settings persist: created
`agents.json` removed and no `ares.db` created), `TestSelfConfigReadOnlyRoleDeniesApply` (`plan`/`reviewer`
get/validate allowed, apply denied with read-only error, nothing written),
setup wizard (interactive fake
stdin/out, non-interactive, flags, DB write, unrelated stored keys preserved, the key stored encrypted in
`provider_keys` as active `default` for the matched preset (else `custom`), keep/clear rules reading the
active stored key, `ClearAPIKey` deleting all named keys of the provider + legacy `AI_API_KEY`/
`ARES_API_KEY` rows, `IsEmptySettings` counting `provider_keys`, `--reasoning-effort` levels
`minimal`/`xhigh`/`max` accepted and `extreme`
rejected, legacy `.env` import (`TestImportLegacyDotEnvSkippedWhenProviderKeysExist` — the legacy `.env`
import is skipped when `provider_keys` has rows), `TestSetupCustomBaseURLKeyResolvesInRuntime` (a custom
base URL stores the key under `custom` and it resolves at runtime), language), CLI (`roles`, help, version masking,
`--workspace`, summary formatter), web_fetch, usage_stats, orchestration (delegate, clean context, default
matrix, models/providers, subagent errors, step limits, worker→reviewer→very-smart scenario, events,
sessions, secret masking), TUI (command parsing, event formatting, NO_COLOR, fake stdin/out run with fake
LLM, /sessions (new/import), /session subcommands, error resilience, ru localization; fullscreen stage 2a: width/wrap/truncate/pad with SGR,
theme palette mono/dark/light + truecolor, screen diff render/resize/invalidate, editor ops/history/render,
suggest filter/accept/usage hints, `@file` references (`suggest_files_test.go`: `TestSuggestFilesTokens` —
token start/end/middle/after-space/multiline, cursor out of range clamps, `user@host`/`a@b`/plain/nil
provider/no match do not open the popup; `TestSuggestFilesControlRunes` — candidates with spaces, tab, ESC/CSI,
C0/C1 control runes are filtered out; `TestSuggestFilesFilter` — prefix over subsequence, case-insensitive,
shorter first, middle-token replacement, 100-item limit; `TestSuggestFilesSlashPriority` — single-line `/…`
and `/sessions @ma` stay commands/args, multiline `/help\n@ma` opens files; `TestFileCandidates` — relative paths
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
fakeLLM, `TestFullscreenEnterAppliesSuggestion` (reworked around `/qu`: Enter on the `/quit` popup inserts
`/quit ` only and does not send the message or exit), Ctrl+C cancels a turn and the app stays alive,
line mode on non-TTY; stage 2b: dialog select navigation/filter/scroll/accept/cancel/empty list, confirm
button toggle + y/n + Esc, info scroll/close, overlay centering/border/width/height incl. 30x10 with every
line exactly frame-wide, app-level /sessions picker → actions menu, /sessions <id> primary-only switch, /help + Esc (typing never reaches
the editor), /project info dialog, /knowledge note + empty search, `/sessions new` confirm, Ctrl+C exit confirm n/y),
dialog overlay stability (`internal/interfaces/tui/dialog_stream_test.go` `TestDialogRowsStableWhileTranscriptStreams`:
virtual screen emulator (CUP/`ESC[2J`, SGR/OSC ignored) with `running=true`, >30 transcript lines and an open
confirm dialog; after streaming `EventAssistantDelta` deltas (growing transcript), `a.spin++`,
`EventToolStart` and `EventAssistantText` each `draw()` keeps the `dlgRect` rectangle/content exact on
screen, `dlgRect.y/x` unchanged, and no CUP is emitted for dialog rows while the dialog itself did not
change (old code fails: background rows re-sent together with the dialog); closing the dialog repaints
the background; `dialog_test.go` `TestOverlayFrameLine*`/`TestDialogOverlayLayout`/`TestDialogOverlayWideRuneInFrame`
check opaque full-width rows: spaces left/right of the dialog, identical dialog rows for a different
background frame, wide runes never change `termW`),
web (embed static, health, sessions CRUD/cascade, SSE
turn with delegate→worker→answer, task creation, API validation/404/405, path traversal, knowledge/projects/
task API, ru localization, real server on ephemeral port with graceful shutdown; `TestRenameSessionAPI` —
PATCH trims title, redacts secrets + 200-rune limit, preserves messages, bad JSON → 400, empty/whitespace
title → 400 `web.error.titleRequired` (EN/RU), unknown → 404 (localized), >1 MB → 413;
`TestSessionsSearchQuery` — `q` by title/ID/project/task fields case-insensitively, AND with `project`/`task`,
whitespace `q` ignored, no match → `[]`; `TestSessionsMultipleProjectsAndWorkspaceNamesAPI` — session JSON
carries `projects`/`workspace_names` (+ legacy `project` mirror), `?q=` matches any linked project,
`?project=` matches effective projects, `/api/projects` includes archived projects (`archived: true`), SPA
session row shows joined `s.projects`; `TestSettingsGetAPI` — provider/model/base_url masked/effort/primary,
`preset_id` empty for an unmatched base URL, picker list fields, no `custom`/empty base URL, `has_key` +
masked URL + no API key leak with `models.json` (`has_key` is also true for stored `provider_keys` and for a
non-empty `KeyEnv` env), invalid `models.json` → 200 + built-in presets +
`models_error` with redacted secret; `TestSettingsPresetID` — `preset_id` resolved via `MatchIn` over the
resolved primary-role provider/base URL (deepseek default URL, anthropic default URL without
`ARES_BASE_URL`, unmatched custom URL → `""`); `TestSettingsPostAPI` —
model-only persists only `ARES_MODEL`, provider+model+base_url (trim/lowercase, masked in reply, trailing `/`
stripped, URL credentials kept in DB), empty `base_url` deletes `ARES_BASE_URL` (response shows the default),
thinking `HIGH`/`minimal`/`xhigh`/`max`/`off`/`none`/`unset`/`""`/invalid, validation 400 (`no settings fields` incl. `preset`-only
unknown/invalid checks: empty `preset`, `nope`, `custom` → `unknown provider preset`; `model is required`;
invalid provider/base URL/level; bad JSON) and 413, invalid requests persist nothing, preset cases (built-in
`preset: deepseek` sets provider/openai, base URL and `preset_id`, explicit `provider`/`base_url` win,
`models.json` preset keeps masked URL in reply and raw URL in DB with `apiKey` never persisted or leaked),
`omittedModelKeepsModel` (preset without `model` does not write `ARES_MODEL`; base_url-only with a session
and a role-level model writes the `model_change` entry with the resolved primary-role model), session entries
(`model_change` with resolved primary-role base URL, `thinking_level_change` incl. `xhigh` and empty on `off`), unknown
`session_id` → 404 without writes; `TestSettingsBusyWhileTurnRuns` — POST during a turn → 409
`web.error.busy`, validation 400 still wins before busy, GET during a turn → 200, POST works after the turn;
`TestSettingsGetConcurrentWithPost` — parallel `GET /api/settings`, `POST /api/settings`, `GET
/api/knowledge` and `POST /api/sessions` all succeed (200/201, snapshot reads do not race the writer, no
false 409); `TestStaticHealthAndTraversal`
static checks — index.html ids `session-search`/`chat-actions`/`chat-meta`/`rename-session`/`delete-session`/
`chat-header-text`/`toggle-settings`/`settings-panel`/`settings-provider`/`settings-model`/
`settings-thinking`/`settings-current`, app.js `method: "PATCH"`, `?q=`, `window.prompt`/`window.confirm`,
`/api/settings`, `preset_id`, `payload.preset = provider.id`, `settingsProviderTouched`,
`state.settings.preset_id === ""`, `loadSettings`/`saveSettings`, en/ru DICT strings incl. `thinkingMinimal`/
`thinkingXHigh`/`thinkingMax` and select options minimal/low/medium/high/xhigh/max, image composer markers
(`image-input`, `pendingImages`, `media_type`, `FileReader`, localized «Прикрепить изображение»), no
`innerHTML`; web image messages (`TestMessagesImagesAcceptedAndForwarded` — `POST
/api/sessions/:id/messages` with `{text, images:[{media_type, data}]}` forwards the image to the LLM as an
OpenAI `image_url` data URL part and persists it in the session; a message without images keeps a plain
string content; `TestMessagesImageValidationErrors` — 5 images → 400 `web.error.imageTooMany`, bad base64 /
unsupported `media_type` → 400 `web.error.imageInvalid`, image-only (empty text) → 400
`web.error.textRequired`, no LLM call, RU localization of the count error;
`TestMessagesImageBodyAboveDefaultLimitAccepted` — a body above the old 1 MiB limit (PNG-signature
fixtures) is accepted on the messages route and the turn runs; `TestMessagesImageBodyTooLarge` — a 33 MiB
body on the messages route → 413 `web.error.tooLarge`; `TestRequestBodyTooLarge` — the 1 MiB limit still
applies to other routes (`POST /api/sessions` over 1 MiB → 413); `TestGetSessionHidesImageData` — a
message posted with an image, the `GET /api/sessions/:id` response contains no base64 (`media_type` kept,
`data` empty/omitted) while storage still holds the full image and the next turn works;
`TestMessagesLargeImagesRoundTripThroughGetSession` — 3 × 5 MiB images posted, the session re-read via
GET (a ~20 MiB JSONL line) returns all 3 images with `data` stripped);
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
headers, default host, serialized parallel turns, canceled requests, delete-vs-active-turn guards
(`TestDeleteSessionConflictDuringActiveTurn`, `TestDeleteSessionConflictWhenTurnLockHeldByOtherProcess`,
`TestDeleteSessionWithoutTurnStillWorks`), async SSE writer
(`TestSSESlowClientDoesNotBlockTurn`, `TestSSEWriteDeadlineCancelsTurn`,
`TestSSEQueueOverflowBreaksStreamWithoutBlocking`); app error localization from
`Env["ARES_LANG"]`; task status
tool (subagent/root task, validation, reviewer rejection, persistence, agent loop), configurable LLM timeout
resolved per role and applied by the client; prompt rules for headless UI checks, usage snapshot timing and
task status; skills discovery/`skill_read`, prompt template argument substitution, JSON event-stream mode
(`run --mode json`) and RPC mode (`prompt`/`abort`/`get_state`/`new_session`/`shutdown`; new RPC commands in
`cli/rpc_test.go`: `TestRPCLineTooLargeDoesNotOOMAndContinues` — an RPC input line over `maxRPCLineBytes`
(16 MiB) is drained without buffering, replies with the localized `cli.error.rpcLineTooLarge` error response,
and reading continues with the next line (also covered: a too-long final line without a trailing newline);
`TestRPCSetModelAndThinkingLevel` — set_model model-only/provider/base_url (masked in
reply, trailing `/` stripped), empty `base_url` deletes `ARES_BASE_URL`, invalid model/provider/base_url
leave settings unchanged, `get_state.reasoning_effort`, set_thinking_level `HIGH`/` XHIGH ` (trimmed, new level
writes `ARES_REASONING_EFFORT` and the session entry)/off|none|unset|empty/invalid,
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
`TestRunContinueFlag` — error with no sessions, continues the latest primary-capable session ignoring newer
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
`app.js` handling; TUI `/session fork`, `/session clone`, `/session compact` and live streaming; key decoding of kitty `CSI u` and
xterm modifyOtherKeys (Shift+Enter/Ctrl+Enter/Ctrl+J, modifiers, malformed sequences; numpad cases in
`internal/term/keys_test.go` `TestDecoderKeys`: KP_ENTER `CSI 57414u` plain/Ctrl/Shift → Enter with
modifiers, `CSI 27;1;57414~` modifyOtherKeys → Enter, KP digit `57400` → `1`, KP `+` `57413` → `+`, KP
navigation `57417`/`57420`/`57424`/`57426` → Left/Down/End/Delete, KP_INSERT `57425` → `KeyOther`, caps
lock `57358` → `KeyOther`, unknown PUA `57499` → `KeyOther`, Shift+Tab `CSI Z` (`\x1b[Z`), kitty
`9;2u` and modifyOtherKeys `27;2;9~` → `KeyTab` with `Shift: true` (plain Tab stays without Shift); TUI
`internal/interfaces/tui/numpad_test.go`
`TestFullscreenNumpadEnter`: fullscreen KP_ENTER in an empty editor sends nothing, after typing `hello` it
sends like Enter and no private-use rune U+E046 appears in the output); F1/Alt+7 (`internal/term/keys_test.go`
`TestDecoderKeys`: F1 SS3 `\x1bOP`, CSI `\x1b[11~`, `\x1b[11;2~`, `\x1b[1;2P`, kitty `\x1b[57364u`,
modifyOtherKeys `\x1b[27;1;57364~` → `KeyF1`; `\x1b7` → `KeyRune '7'` with `Alt: true`;
`TestKittyFunctionalKeyCodes` `57364` → `KeyF1`; TUI `help_test.go`: `TestHelpKeyOpensContextHelpEverywhere`
— F1/Alt+7 in main idle/running, select/confirm/input/info/tree dialogs and search mode opens the info
help with context-specific text, Esc/repeat closes it and restores the same dialog/filter/input/query
(confirm not answered by help), `TestHelpKeysMultilineOneHotkeyPerLine` — multiline `tui.help.keys` en/ru,
at most one ` — ` per line, required substrings, `TestStartupHelpHintShown` — startup hint in fullscreen
footer and line mode; `logo_test.go`: `TestFullscreenLogoStartupBanner` — ASCII logo + tagline in the
first frames and 0 Storage messages, `TestLogoNarrowAndWideRendering` — compact `< 32` columns and widths
bounded, `TestFullscreenLogoNarrowTerminal`, `TestLineLogoAndWelcome`; `update_prompt_test.go`
`TestStartupUpdateCheckAsyncShowsPrompt` — blocked API server, TUI draws and takes input before the answer,
then asks and decline/accept work); mouse (`internal/term/keys_test.go`
`TestDecoderKeys`: SGR press/release/wheel/buttons/modifiers/coordinates, motion and malformed/truncated
sequences → `KeyOther`, ordinary `M`/`m` runes and neighboring CSI/paste unaffected;
`internal/config/config_test.go` `TestLoadConfigMouse`: `ARES_MOUSE` default on, `0`/`false`/`off`/`no`
off; TUI `internal/interfaces/tui/mouse_test.go`: select/tree click selects and repeat click activates,
wheel moves/clamps, confirm button click, info wheel scroll, input cursor by column (wide runes, mask),
right click is a no-op in every dialog and on the main screen (dialog stays open, turn is not cancelled,
popup/search/dialog state unchanged; right release too), click outside a dialog ignored, main-screen wheel
scrolls the transcript with clamp, mouse never leaks into editor/filter/search, `TestTerminalMouseSequences`
(memTerminal Enter/Leave sequences on/off), `TestFullscreenMouseEnabledByDefault` (Enter/Leave sequences,
mouse events do not leak into the sent message), `TestFullscreenMouseDisabledByConfig` (`ARES_MOUSE=0` — no
mouse sequences)); config queue mode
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
`TestRunAgentLengthWithToolCallsSkipsExecution` — `length` with tool calls skips execution, writes paired
failed tool results (no `RecoverOverflow`), `TestRunAgentLengthToolCallsLoopStopsAfterThree` — 3 consecutive
truncated tool-call responses stop with an error and paired results; `agent/system_recovery_test.go`:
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
LLM model limits (`internal/llm/models_limits_test.go`, `internal/llm/models_test.go`):
`TestDetectModelLimitsOpenCodeNestedLimit` (nested `limit.{context,output}` → both limits; context-only/
output-only candidates; `DetectModelContextWindow` compatibility returns only the window; `CachedModelLimits`),
`TestDetectModelLimitsFlatFieldsAndTopProvider` (DeepSeek `context_window`+`max_output_tokens`, old
`context_length`, `max_completion_tokens`/`output_token_limit`, `top_provider` flat/`limit`, flat wins over
`limit`), `TestDetectModelLimitsIndependentResolution` (context/output resolved independently; ambiguity
zeroes only that value; candidate without output keeps the window), `TestFetchProviderModels` (all entries
with id/type/family/name/description/limits, `/models` path, Bearer, UA), `TestFetchProviderModelsErrors`
(401/403/500, bad JSON, >4 MiB, timeout, empty base URL; body never leaks into the error),
`TestDetectModelLimitsCacheBothValues` (401/403 not cached, success caches both values, cached read does
not hit the network); `internal/agent/runtime_settings_test.go` `TestBuildLLMAppliesDetectedOutputLimit`
(detected `limit.output` 4096 clamps default 16384 and explicit `ARES_MAX_TOKENS`; 100000 keeps
`OpenAIMaxTokens` 16384 and sets `MaxTokensLimit` 100000; Anthropic `MaxTokensLimit` 8192; detection off
uses the catalog only); `internal/i18n/catalog_parity_test.go` `TestCatalogParityENRU` (identical key
sets, equal `%` verb count and order per key); `internal/buildinfo/agents_doc_test.go`
`TestAgentsDocSizeAndAnchors` (AGENTS.md LF size < 32 KiB, 10 anchor phrases).
LLM body limits (`internal/llm/limits_test.go`): `TestChatResponseBodyTooLarge` (2xx body over
`maxResponseBodyBytes` 32 MiB → `llm.responseTooLarge`, not a JSON parse error), `TestChatStreamPlainJSONBodyTooLarge`
(`scanStream` plain-JSON fallback over the cap), `TestChatHTTPErrorHugeBodyCapped` and
`TestChatStreamHTTPErrorHugeBodyCapped` (non-2xx body over `maxErrorBodyBytes` 64 KiB → `*HTTPError` with the
status preserved, short message).
LLM headers (`internal/llm/headers_test.go`): `TestDefaultUserAgent` - `v0.0.0.25`/`0.0.0.25`/` V1.2.3 `/
`vv1.0` → `ares/<version>`, empty/spaces/`v` → `ares/dev`; `TestWithSessionIDContext` — empty context and
blank id ignored, trimmed value stored, nested `WithSessionID` override, empty replacement keeps the inner
id; `TestUserAgentAndSessionHeaderAllRequests` — `User-Agent` and `x-opencode-session` on OpenAI `Chat`,
OpenAI `ChatStream` and Anthropic `Chat` requests, session header absent without a context id;
`TestUserAgentOverridesAndDevDefault` — empty version → `ares/dev`, explicit `Client.UserAgent` override,
a `User-Agent` key in the provider headers map cannot override it;
`TestSessionHeaderExplicitNotOverwritten` — an explicit `x-opencode-session` supplied in the request
headers is not overwritten by the context id (and `User-Agent` is still `ares/...`);
`TestAnthropicStreamHeaders` — Anthropic `ChatStream` also sends `User-Agent: ares/<version>` and
`x-opencode-session`.
LLM images (`internal/llm/images_test.go`, `internal/llm/images_request_test.go`):
`TestDetectImageMediaType` — png/jpeg/gif/webp detected, empty/other → `""`;
`TestImageFromBytesAndValidate` — base64 encoding without the `data:` prefix, empty/unsupported/over-5-MiB
errors; `TestImageFromFile` — reads a file, missing/over-limit/unsupported errors;
`TestValidateImages` — count > 4, unsupported `media_type`, empty/invalid base64, decoded over 5 MiB, and
declared `media_type` not matching the sniffed content (zeros as PNG, JPEG as PNG);
`TestMessageImagesJSONRoundTrip` — `Message.Images` (`images`) survives JSON/JSONL;
`TestOpenAIRequestWithImages` / `TestOpenAIRequestImagesWithoutText` — OpenAI user `content` parts
(`text` part only when non-empty, `image_url` data URL `data:<mt>;base64,<data>`);
`TestAnthropicRequestWithImages` / `TestAnthropicRequestImagesWithoutText` — Anthropic user blocks `image`
(base64 source `media_type`/`data`) + `text` (text only when non-empty); messages without images keep a
plain string content.
Agent `ask_user` (`internal/agent/askuser_test.go`): `TestAskUserCallbackPropagatesThroughRunOptions`
(`RunOptions.AskUser` callback receives the trimmed question; the answer is the tool result in the next
LLM request; the run finishes), `TestAskUserNilCallbackReturnsErrorToLLM` (nil callback → error tool result
mentioning `ask_user` and `no interactive user`; the agent finishes with its final text),
`TestAskUserNotPropagatedToSubagent` (worker config gets `ask_user` added so the tool is really present
— non-vacuous; the callback is not called, the worker tool result is the `ask_user … no interactive user`
error, the parent finishes with its own text), `TestDirectRunAgentUsesCtxAskUser` (direct `RunAgent` gets
the callback via `RunAgentOptions.Ctx.AskUser`).
Agent images (`internal/agent/images_test.go`): `TestRunAgentImagesPropagated` (images attached to the
first user message in the LLM request, `OnMessage` and `RunAgent` result; the assistant message carries
none), `TestRunAgentNoImagesKeepsMessageEmpty`, `TestRunImagesPropagatedAndPersisted` (`RunOptions.Images`
→ OpenAI `image_url` data URL in the request and persisted in the session JSONL),
`TestRunEphemeralImagesPropagated` (`RunOptions.Images` on an ephemeral run: sent, not persisted),
`TestRunNoImagesOpenAIPayloadContentString` (no images → plain string content).
Agent session header (`internal/agent/session_header_test.go`): `TestLLMSessionHeaderNormalSession`
(`x-opencode-session: ses_<sessionID>` on all requests of a run),
`TestLLMSessionHeaderEphemeralRunStable` (ephemeral `--no-session` run: one random `ses_<hex>` stable across
its requests), `TestLLMSessionHeaderEphemeralRunsDiffer` (two ephemeral runs get different random ids),
`TestLLMSessionHeaderAutoCompactionInRun` (auto-compaction triggered inside `Run` uses the same session
header), `TestLLMSessionHeaderDelegateChild` (child run sends its own `ses_<childID>`),
`TestLLMSessionHeaderCompaction` (compaction summary request uses the session id),
`TestLLMSessionHeaderBranchSummary` (branch summary request uses the session id);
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
and 19-rune truncation, line-mode `/tree`; `tui/treedlg_test.go`: `treeDialog` rendering
(connectors for branching/multiple roots/cycles, roles, leaf/active/inactive markers, labels, right column,
preview truncation keeping time, depth cap `…`, fold `▸ +N`), navigation ↑/↓/PgUp/PgDn/Home/End,
←/→/Alt+←/Alt+→ fold/unfold and parent/child jumps, typed search + Backspace + Esc clear/close, Ctrl+O filter
cycle (all/no tools/user only/labeled), Enter → action dialog, empty session and RU labels); session-level overrides (`agent/system_session_test.go`:
`TestSessionModelOverrideUsesSessionConfig`, `TestSessionModelOverrideBranchLocal`,
`TestSessionModelOverrideThinkingUnset`, `TestSessionModelOverrideAnthropic` — the turn uses the session
provider/model/base URL/effort, branch switch changes the override, empty level clears the role's reasoning
effort, usage records reflect the override; `tui/session_settings_test.go`: `TestModelChangeEntries`,
`TestThinkingChangeEntries`, `TestConnectRecordsModelChange`, `TestNameSessionInfoEntry`,
`TestSessionInfoShowsSessionSettings` incl. masked URL, `TestTreeSessionEntryPreviews`,
`TestLineModeSessionEntries`); `tui/session_cmds_test.go` (test names predate the `/sessions` consolidation;
the flows now run through `/sessions`): `TestResumePickerUseAndCancel` (`/sessions` picker items
with role descriptions, action menu labels, Use session switches only primary-capable sessions, cancel/Esc no-op),
`TestResumeRenameAndDelete` (rename redacts secrets + updates `a.current`, empty rejected, non-current
rename keeps `a.current`, delete confirm default No / `n`/Esc no-op, `y` cascades subagent sessions,
deleting the current session resets it), `TestResumeDeleteParentResetsChildCurrent`, `TestImportCommand` (usage error, missing file, relative path
from workspace, absolute path, non-primary role imported but not switched, effective-workspace default
path), `TestCopyCommand` (no session, last non-empty assistant message copied, no assistant message error,
clipboard error without message text), `TestLineModeResumeImportCopy` (line-mode `/sessions <id>`,
`/session copy`, `/sessions import` output + clipboard calls), `TestFullscreenResumeDialog` (end-to-end
fullscreen `/sessions` picker,
sorted sessions, Use session, Esc, `/session copy` without messages); `internal/interfaces/tui/session_import_external_test.go`
(`TestSessionsImportPiFileAndDirectory` — Pi file: `/sessions import <abs>` imports user/assistant/tool
messages, tool calls, title, cwd workspace, `created_at`, primary role, switches; Pi directory: several
files → `Imported 2 sessions`, no switch; `TestSessionsImportOpenCodeV2` — temp SQLite v2 DB: root only,
`agent:"build"` role, text+tool parts, reasoning/child skipped, DB unchanged, unsupported DB and broken Pi
→ error blocks without new sessions; `TestLineModeImportPiSession` — line mode `/sessions import` Pi file);
`providers_models_refresh_test.go` (`TestProviderModelsRefreshMenuItemSuccessAndApply` — first row
`refresh`, background refresh, status `Refreshing models of …`, confirm summary counts, decline leaves
`models.json` unchanged, confirm applies (new model appended, old context/maxTokens updated, `cost` kept,
missing model and other provider preserved, embedding filtered), status `Provider models updated: …`,
reopened visibility screen has `m:new`, toggle hides it; `TestProviderModelsRefreshErrorDoesNotWrite` —
401 and empty chat list show redacted error blocks without the key, `models.json` unchanged, screen
reopened); i18n keys `tui.dlg.resume.*` (action
menu
title/rename/delete texts reused by `/sessions` and `/session`), `tui.resume.action.*`,
`tui.resume.rename.prompt`/`delete.question`/`deleted`/`lineHint` (now points to `/sessions`), `tui.cmdMoved`,
`tui.import.usage`/`noWorkspace`/`done`/`doneOtherRole`, `tui.copy.noSession`/`empty`/`done`/`noUtility`/`failed`,
`storage.session.importHeader`/`importRead`/`importEncode`; `term/isatty_test.go` (`IsTerminal(/dev/null)`/nil/closed = false);
projects registry management (`internal/storage/projects_manage_test.go`): `TestProjectRenameUpdatesReferences`
(session `projects`/legacy `project` and task refs rewritten), `TestProjectDescriptionPathsArchive`
(description/paths updates with VCS recomputed, archive/restore), `TestRemoveProjectInUseGuard`
(`storage.project.inUse`), `TestArchivedProjectLinkRules` (archived rejected for new links, existing link
kept); human-readable project names (`internal/storage/names_test.go`): `TestProjectsHumanReadableNames`
(letters/digits/spaces/special chars `_ . - ( ) + , & '`, normalization, 100 vs 101 runes, old slugs still
valid, case-insensitive duplicates/lookup, error text contains "already exists"),
`TestProjectsRenameCaseAndReferences` (same-name and case-only rename, case-only duplicate rejection, refs
updated), `TestProjectLinkValidationCanonicalizes` (`SetSessionProjects`/`AddSessionProject`/`RemoveSessionProject`
canonical and case-insensitive, `SetTaskProjects` canonical, archived link kept in any case, new archived link
rejected), updated `TestProjectsCRUDAndValidation` (`Bad Name`/`UPPER` are now valid; `Bad/Name`, `a:b`, etc.
rejected); project workspaces (`internal/storage/project_workspaces_test.go`):
`TestProjectWithWorkspacesValidationAndVCS` (workspace-only/both sources, canonical dedup, VCS from workspace
paths, `sourcesRequired`/`notFound`/`archived`/`exists`, `workspaces` omitempty),
`TestProjectWorkspacesEffectivePathsAndArchived` (`ProjectPaths`, effective order, dedup, existing archived
links resolve, new archived rejected, source guards), `TestRenameWorkspaceUpdatesProjectRefs`,
`TestRemoveWorkspaceInUseByProject`, `TestProjectsJSONBackwardCompatible`,
`TestProjectWorkspacesSkipMissingRegistryEntry`; CLI `TestCLIProjectsAddWithWorkspaces`
(`projects add --workspace` repeated/`--workspace=`, workspace-only, `list`/`show`/`--json` show workspaces,
`NoSrc`/`BadWs`/`--workspace` without value errors, usage contains `--workspace`); app
(`internal/app/project_workspaces_test.go`): `TestNewProjectWorkspaceOnlyResolvesWorkspace` (workspace-only
project resolves the runtime workspace from its workspace path, session effective workspaces include it),
`TestNewAutoAttachesProjectByWorkspacePath` (auto-attach by explicit path and by workspace path); tools
(`internal/tools/builtin/projects_test.go`): `TestProjectGetAndListShowWorkspaces` (`projects_list`/
`project_get` show `workspaces:` and omit empty `paths:`, `paths: —`/`воркспейсы:` in RU);
named workspaces (`internal/storage/workspaces_test.go`): `TestWorkspacesCRUDAndValidation`
(101-rune rejected; 100-rune accepted (`TestWorkspaceHumanReadableNames`); the old 65-rune limit no longer
applies), `TestWorkspaceHumanReadableNames` (case-insensitive lookup, special chars, 100 vs 101 runes), `TestWorkspaceRenameCaseOnly`, `TestWorkspaceCaseInsensitiveRenameAndLinks` (rename by
other case, canonical session links, case-only rename, case-insensitive archive), updated
`TestWorkspaceRenameArchiveAndSessionLinks`, `TestEffectiveWorkspacesWithNamedSpacesAndNamedProjects`
(explicit → named → project order, dedup), `TestLegacySessionProjectJSONAndImportMultiLinks`; CLI projects:
`TestCLIProjectsHumanReadableNamesAndRename` (`projects add "My Project"`/`Работа`, case-insensitive
duplicate/show/remove, `projects rename`, `--json`, rename errors, usage contains `rename`),
`TestCLIProjectsAndRunWithTaskFile` (`Bad/Name` rejected); CLI sessions:
`TestCLISessionsMultiProjectsAndWorkspaceNames` (repeatable additive `--project` and `--workspace-name`,
atomic validation, archived rejection, JSON/text `projects`/`workspace_names`, `projects remove` in-use
refusal); `internal/cli/sessions_import_test.go` (`TestCLISessionsImport` — `ares sessions import`:
ARES JSONL fallback, Pi file (title/workspace/tool call/tool result/default primary role), Pi directory (2
files → 2 lines), OpenCode v2 temp DB (`agent:"plan"` → role `plan`, child skipped, `time_created` →
`created_at`), ARES + Pi + dir + OpenCode = 5 sessions, errors: no path, missing file, unknown DB schema
(exit 1, no sessions added)); `internal/app/provider_models_refresh_test.go`
(`TestFetchAndRefreshProviderModels` — httptest `/v1/models`: embedding/decision filtered, empty id and
duplicate removed, API order kept, own key in `Authorization: Bearer`, `Added`/`Updated`/`Missing`
counts, case-insensitive provider ID, unknown provider / empty base URL errors;
`TestFetchProviderModelsFiltersAndErrors` — only embedding/decision → `no chat models` error, 401 error
without key/body/URL-query secrets; `TestApplyProviderModelsRefreshMergePreservesFields` — merge keeps
`desc`/`cost`/`thinkingLevelMap`/`noReasoningEffort`, updates `context`/`maxTokens`, appends new model
with desc, preserves missing model and other provider, `providers.Load`/`PresetContextWindow` see the
new catalog, second Apply is idempotent (0/0, same bytes), built-in preset `deepseek` gets a `models`-only
patch preserving preset fields incl. `cost`, unknown provider error); projects/tasks tools: `internal/tools/builtin/projects_test.go`
`TestArchivedProjectsMarkersAndTaskLinks` (`projects_list`/`project_get` show `(archived)`,
`task_set_projects` rejects an archived project for new links, keeps an existing archived link updatable);
cross-process storage (`internal/storage/crossproc_test.go`, `over32_test.go`): `TestCrossProcLockHelper`
is a helper process (`os.Args[0] -test.run=^TestCrossProcLockHelper$`, mode via `ARES_TEST_STORAGE_HELPER`,
`exec.CommandContext` with a 20 s timeout and cleanup kill) that holds `storage.lock` (`READY` on stdout,
waits for stdin EOF); `TestCrossProcStorageLockBlocksWrite` proves a mutating `AddFavorite` waits while a
foreign process holds `storage.lock` (fails if the OS lock in `lockDataDirWrite` is removed),
`TestCrossProcFavoritesNoLostUpdates` runs 2×40 concurrent `AddFavorite` in two processes and expects all
80 unique entries (no lost RMW updates), `TestReadPathsCreateNoFiles` (only read methods → empty dataDir,
no `locks/`), `TestAcquireSessionTurnLockSameProcess` (second acquire → busy, release idempotent, lock file
kept), `TestCrossProcTurnLockBusyAndKilledProcessReleases` (helper holds turn lock → parent fails fast,
`Process.Kill` without release → OS frees the lock and parent acquires it), `TestAcquireBlockingFileLockTimeout`
(100 ms timeout → `storage.lockTimeout`), `TestReadSessionWithEntryOver32MiB` (33 MiB `AddMessage` entry +
next message read back by `GetMessages`/`GetEntries`; old 32 MiB scanner failed with `ErrTooLong`),
`TestForEachLine` (no trailing newline, empty lines, 5 MiB line, callback error stops reading);
fast leaf appends (`internal/storage/fast_append_test.go`, `bench_test.go`): `TestFastAppendZeroFullReads`
(2000-message session; 200 `AddMessage` + marker appends + cleared-leaf append make zero full
`readEntriesLocked` scans per the package `fullEntriesReads` counter), `TestFastAppendEquivalence`
(`ParentID`/`LeafID`/history projection through messages and all marker kinds), `TestFastAppendLeafInAndOutOfTailWindow`
(leaf inside the 256 KiB tail → fast path; stale leaf outside → exact fallback), `TestFastAppendLeafIDEmptyOnEnvelopeFile`,
`TestFastAppendLegacyFallback`, `TestFastAppendFallbackEdgeCases` (missing/empty jsonl, dangling `LeafID`,
unknown `type`, empty id, malformed envelope), `TestFastAppendHugeLastLineFallsBack` (last line > window),
`TestCrossProcAddMessageNoLostUpdates` (3 helper processes × 20 concurrent `AddMessage` on one session:
all 60 entries, linear `ParentID` chain, unique ids, every raw JSONL line valid JSON); benchmark
`BenchmarkAddMessageScaling` (`N=1000/10000/30000` seeded sessions, `-run=^$ -bench . -benchmem`, not run
by plain `go test`);
append/rollback atomicity (`internal/storage/append_atomic_test.go`):
`TestAddMessageMetaFailureRollsBackAppend` (metadata write failure after append truncates `.jsonl`
byte-for-byte back, `LeafID`/`UpdatedAt` unchanged, next `AddMessage` keeps the branch consistent),
`TestLeafEntryMetaFailureRollsBackForOtherOps` (same for `AddModelChange`, `AddThinkingLevelChange`,
`AddSessionInfo` (title), `AddBranchSummary`, `SwitchSessionRole` (role), `AddCompaction`,
`ResetSessionModelOverrides`, then succeeds once the seam is restored),
`TestAppendMetaAndRollbackErrorsBothReported` (metadata error and truncation error both reported,
`errors.Is` keeps the metadata error);
agent turn lock (`internal/agent/turnlock_test.go`): `TestRunTurnLockRejectsSecondRunSameSession` (while a
blocking first `Run` is in flight, a second `AgentSystem`/`Store` on the same dataDir gets
`storage.sessionBusy`, LLM is not called again, the activity mark stays; after completion the lock is
free), `TestRunTurnLockParallelDifferentSessions`, `TestRunTurnLockEphemeralNoLockFiles` (ephemeral run
works while another session's lock is held and creates no turn lock file); settings WAL
(`internal/settings/settings_test.go`): `TestOpenEnablesWAL` (`PRAGMA journal_mode` = wal,
`busy_timeout` = 5000), `TestTwoInstancesSeeFreshDataInWAL` (two `Open` handles on one file see each
other's writes without errors);
session links/workspaces (`storage` links: favorites add/remove/list/idempotency/
corruption, session workspaces add/remove/set incl. removed flag, project/task/tracker links incl. reuse,
detach/relink removing the session from the old task's `session_ids` while keeping the task,
`EffectiveProjects`/`EffectiveWorkspaces`, `SearchSessions` workspace containment/project/task/AND/
sorting), `PrepareRun`/web `POST /api/sessions`/RPC `new_session` persisting the initial workspace (and not
touching existing sessions), multi-root
tool guards (`workspace_*`/`shell_exec` with `WorkspaceDirs`, absolute path in another root, empty fallback),
agent effective workspaces (explicit override first + stored roots; stored win without override)/prompt
line/subagent inheritance, CLI `sessions`/`favorites`, TUI `/project`/
`/workspace` (`favorite`)/`/session task`/filtered `/sessions`, web search/detail fields;
providers package (`providers_test.go`: `TestPresetsOrderedUniqueAndComplete` — order/uniqueness/
completeness incl. `google`/`groq`/`mistral`/`xai`/`opencode-go` before `ollama`/`lmstudio`/`custom`,
`TestOpenCodeGoPreset` — Name "OpenCode Go", API openai, base URL
`https://opencode.ai/inference/go/openai/v1`, default model `kimi-k3` (first in `Models` and present),
`NeedsKey`, KeyHint `https://opencode.ai/console`, `KeyEnv "OPENCODE_API_KEY"`; `TestPresetContextWindows` —
34 chat models in `opencode-go` (all with `Context`/`MaxTokens > 0`; windows e.g. `kimi-k3` 1,048,576,
`deepseek-v4.1-flash` 1,000,000, `grok-4.7` 500,000, `subq-savant-1.5` 4,194,304), `deepseek` =
`deepseek-flash`/`deepseek-v4-pro` (1,048,576, `deepseek-flash` MaxTokens 393,216, aliases
`deepseek-chat`/`deepseek-reasoner` absent), `ollama`/`lmstudio` Context 0; `Find`, `Match`
normalization and rejection of unknown/empty/`custom`, `ModelsFor`, defaults matching ARES defaults;
`presets_extra_test.go`: `TestPresetsExtraCatalog` — built-in expanded catalog sanity/order/deep copy, `KeyEnvList`, new `models.json` fields and negative validation, `ResolveModelRuntimeSettings`, `existingModelAdditions` merge (`deepseek-flash` Context 1048576/MaxTokens 393216/Cost 0.15/0.6/0.003/ThinkingLevelMap, order kept; `deepseek-v4-pro` appended; `mistral-large-latest` updated); `TestAlibabaTokenPlanPresets` — `alibaba-token-plan`/`alibaba-token-plan-cn` fields/base URLs/KeyEnvList/MatchIn, 25 chat models with limits/`thinkingLevelMap`, `noReasoningEffort` for `glm-5`/`glm-5.1`/`MiniMax-M2.5`, identical CN model list, no image/decision models; `load_test.go`: `TestNewPresetsSanity`,
`TestLoadMissingFileEqualsPresets`, `TestLoadInvalidJSON`, `TestLoadInvalidProviderID`,
`TestLoadInvalidAPI`, `TestLoadNewProviderMissingBaseURL`, `TestLoadEmptyProvidersIsBuiltins`,
`TestLoadOverridesBuiltin` (non-empty overrides/empty keeps built-in, `needsKey` only when present, non-empty
`models` replaces, override keeps preset count), `TestLoadNewProvidersSortedBeforeCustom` (sorted before
`custom`, defaults, `MatchIn`/`ModelsForIn` on the loaded list), `TestLoadAPIKeyInterpolation`
(`$NAME`/`${NAME}`/`$$`/missing env/malformed), `TestLoadReturnsFreshCopy`, plus `keyEnv` tests: `Load`
does NOT fill `Provider.APIKey` from `KeyEnv` (the field stays explicit-only: empty when no `apiKey` is
given, even with the env var set; `KeyEnv` is kept as metadata), a `models.json` override `keyEnv` is
merged like other built-in fields, custom-provider `keyEnv`, and an explicit/interpolated `apiKey` wins);
runtime key resolution (`internal/app/providerkeys_test.go`): `TestStoredProviderKeyResolvedForMatchedPreset`
(active stored named key of the matched preset is used when no env key), `TestExplicitEnvKeyWinsOverStoredProviderKey`,
`TestProviderKeyEnvFallbackOnlyWithoutStoredKey` (`KeyEnv` like `OPENCODE_API_KEY` used only when no stored
key), `TestRoleProviderOverrideUsesItsStoredKey` (a role's own provider/base URL resolves its preset's
stored key), `TestMigrationCustomEndpointResolvesInNew` and
`TestRoleOverrideCustomEndpointUsesCustomStoredKey` (custom/unmatched endpoints and role overrides resolve
the `custom` bucket), `TestStoredProviderKeyRegisteredForRedaction` (decrypted stored keys are masked by
`security.Redact`), `TestHasProviderAPIKey` (explicit key / stored `custom` or matched bucket / `KeyEnv`/`KeyEnvs` (via `KeyEnvList()`),
no DB creation, corrupt key still true), `TestMigrationEndToEndLoadSettingsThenNew` (legacy DB row →
`provider_keys` → runtime), `TestPersistSettingsAndRefreshReresolveProviderKeys` (key changes take effect
after `PersistSettings` / `RefreshProviderKeys`), `TestStoredProviderKeyDecryptFailureSurfacesError`
(foreign/tampered secret → error from `New`, localized with the resolver's `ARES_LANG`); legacy `KeyEnv` rules still covered (an empty `OPENCODE_API_KEY` leaves no key; rotating the
env var takes effect on reload); config migration (`internal/config/settings_test.go`):
`TestLoadSettingsMigratesLegacyAPIKey`, `TestLoadSettingsMigrationProviderPresets` (preset matched from
effective provider/base URL, else `custom`), `TestLoadSettingsMigrationExistingProviderKeysNotOverwritten`
(legacy rows removed without import), `TestLoadSettingsMigratesLegacyDotEnvAPIKeyOnce`,
`TestLoadSettingsEmptyDBWithLegacyEnvImports`; web `has_key` is true for an explicit `models.json` `apiKey`,
OR a non-empty `keyEnv` env var, OR stored `provider_keys`; web settings key API
(`internal/interfaces/web/providerkeys_test.go`: `TestSettingsStoredProviderKeysAndPostAPIKey`,
`TestSettingsGetDoesNotCreateDB` — `GET /api/settings` does not create `ares.db`,
`TestSettingsPostAPIKeyCustomEndpoint` — custom base URL stores under `custom` and resolves,
`TestSettingsPostAPIKeyRollbackOnPersistFailure` and `TestSettingsPostAPIKeyClearRollbackRestoresKeys` —
key writes happen before `PersistSettings` and prior keys are restored best-effort on failure: non-empty
`api_key` stored as active `default`, `-`/empty deletes all provider keys for the bucket,
no `AI_API_KEY` row, no secret in the response, `has_key` reflects stored keys); TUI `/model` /
`/settings` → Providers → Connect selection of `opencode-go` with an empty key input does not persist
`OPENCODE_API_KEY` (`provider_keys` gets a key only from a `models.json` explicit `apiKey` or a typed
one)), `internal/app/provider_probe_go_test.go` (`TestProbeSendsSessionIDHeader` — probe sends a non-empty
`ses_...` `x-opencode-session` and Bearer key, DB unchanged, server answers 400 without the header;
`TestProbeProviderWithKeyUsesCandidateAndDoesNotSave` — candidate key passes/fails (401 with echoed
candidate masked via `RegisterSecret`+`Redact`), `KeySource: "candidate"`, stored key never overwritten;
`TestProbeProviderWithKeyAtOverridesBaseURL` — explicit Base URL override probed without saving;
`TestProbeOpenCodeGoUsagePrecheck` — local `opencode-go` base URL override: `/inference/go/v1/usage` 401 →
`app.probe.go401` with `chatHits == 0`, 403 → `app.probe.go403` + server message with `chatHits == 0`,
200 → chat probe `chatHits == 1`, 404 → fallback chat probe; `TestOpenCodeGoSegmentBoundary` —
`/inference/go` only matches as a path segment: `/inference/go`, `/inference/go/...`,
`/proxy/inference/go/...` match; `/inference/go-something/...` and `/inference/go2/...` do not for either
`isOpenCodeGoPresetOrURL` or `openCodeGoUsageURL`), TUI
`providers_config_test.go` (`TestModelPickerCustomProviderFromModelsJSON` — picker items/descriptions,
the key is stored as `default` active in `provider_keys` (legacy rows deleted), `model_change` recorded,
`/model preset/model` arg too;
`TestConnectCustomProviderAPIKey` — empty input uses the `models.json` provider key and probes with it,
Disconnect removes the stored key (empty List → `noneConnected`), typed key wins and is used by the probe;
`TestConnectNoKeyProviderStillAppliesAPIKey` — `needsKey: false` provider still stores its non-empty
`models.json` `apiKey` after a verified probe; `TestModelsJSONOverrideBuiltinBaseURL` — overridden built-in base URL in
picker, empty key stores nothing; `TestInvalidModelsJSONShowsErrorAndFallsBack` — localized error in fullscreen and line mode,
built-in presets still work; `TestResolveModelArgWithLoadedList` — rules (a)/(b), empty rest error, fallback
after baseUrl error), `app.Runtime.PersistSettings` (DB +
env update/delete, Config/Roles reload, LLM factory kept, nil `Env`, merged custom `r.Env`, empty
`SettingsDir` rejected, invalid roles leave no partial state, env rollback on DB error, update wins over
delete in the same call), TUI `inputDialog` (typing/editing/cursor, Enter/Esc/Ctrl+C, masked display, paste
cleaning, narrow width), TUI menu flows (`menu_test.go`: `/model` picker/args/custom/cancel,
`TestModelArgResolution` — current-preset model with a slash vs `presetID/model` vs `custom/foo` vs
`deepseek/` error vs picker "custom…", `TestDefaultModelMarkersAndPrefill`, `/thinking` picker
(`TestThinkingPickerAndArgs`: item order none, minimal, low, medium, high, xhigh, max) and args incl.
`" XHIGH "` accepted, invalid arg error leaving the setting unchanged, the Connect flow
(`TestConnectWizardDeepSeek` — deepseek key → base URL → model → async probe → save, status
`Connected and verified`; `TestConnectCustomProvider` — custom empty/ftp URL rejected, base step reopens
with the typed value, empty model rejected, verified probe with empty key; `TestConnectCancelAndInvalidPickerValue`
— Esc chain through key/base/Connect/Providers/Settings, unknown `cp:nope` safely reopens the Connect
picker, cancel writes nothing; `TestConnectLocalNoKeyAndValidation` — `needsKey:false` provider, default
model marker, empty key with no current key → 401 error block and retry input without writes, host-less
`https://` rejected),
`TestURLValidationMaskingAndAddError` (Connect Base URL masked display, unchanged value keeps the raw URL,
invalid URL reopens with masked typed value, no userinfo leak in status/error),
`TestConnectBaseURLMaskedDisplayAndRestore`, `TestLogoutConfirm` / `TestDisconnectProviderClearsCurrentKey`
(Disconnect via List → actions → confirm: No keeps keys, Yes deletes only that provider's keys and the
provider disappears from List; current key cleared; empty List → `noneConnected`),
`/settings` → Providers → List/Models (`providers_connect_test.go`: `TestProvidersListShowsOnlyConnectedAndActionsDisconnect`,
`TestProvidersModelsOnlyConnectedAndToggle` — model row opens the model actions `Model: <id>` with
make-default/hide/show), `/settings` → Default model and Connect default-model behavior
(`internal/interfaces/tui/default_model_test.go`: `TestConnectKeepsDefaultModelWhenConfigured` — with a
configured `ARES_MODEL` the wizard skips the model step, probes with the provider default model and saves
only the key; `TestConnectFreshSetupSetsModel` — empty `ARES_MODEL`/`ARES_BASE_URL` (`newMenuAppFresh`):
model picker → key + `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` + `model_change`;
`TestConnectKeepsDefaultModelWithCustomProvider` — custom endpoint keeps the current global model;
`TestSettingsDefaultModelItemAndPicker` — 15-item `/settings` with "Default model" right after "Agents",
picker lists only connected providers and visible models, pick sets `ARES_PROVIDER`/`ARES_BASE_URL`/
`ARES_MODEL` and `model_change`, then opens the reasoning effort picker (default `none` = current);
`TestDefaultModelPickerCurrentModelShownEvenIfHidden`;
`TestProviderModelsMakeDefaultAction` — Models screen marks the current default, actions make-default
(then the reasoning effort picker) / hide / show, no make-default for an unconnected provider;
`TestDefaultModelEffortPickerSavesAppliesAndResets` — effort picker saves `ARES_REASONING_EFFORT`
(applies to roles and the active session, item desc `provider/model · effort`), `none` deletes the key,
Esc keeps the value, Models "Make default" also asks the effort and reopens Models;
TUI model list sorting (`internal/interfaces/tui/models_sort_test.go`: `TestModelListsSortedAlphabetically` —
`/model`, Default model, agent model picker, Fallback picker, Models visibility (service rows
refresh/hide_all/show_all kept first), Use in current session, probe picker (default model first) and Connect
model step list models alphabetically case-insensitively with the group/service rows in place;
`TestModelListsSortedCaseInsensitiveWithPreset` — real `alibaba-token-plan` preset, all 25 models sorted
case-insensitively); Fallback (`internal/interfaces/tui/fallback_test.go`:
`TestFallbackScreenAddReorderRemove` — /settings → Fallback (item right after Default model), agent picker with
primary first, add/reorder/remove in the chain with agents.json other fields preserved, back navigation;
`TestFallbackLimitEightAndNineRejected` — 8 models shown as `maximum 8 reached`, 9th rejected with an error and
no picker; `TestFallbackPickerFiltersConnectedAndVisible` — picker offers only connected providers and visible
models (ui-hidden/`models.json` hidden skipped), no models → status and editor reopen;
`TestFallbackModelsActionsUseSelectedAgent` — Models screen `fallback (<agent>)` marker and
Add/Remove to fallback for the selected/primary agent, own primary model not offered;
`TestFallbackSaveRollbackOnReloadFailure` — broken roles.json rolls agents.json back;
`TestFallbackRussianLabels` — RU/EN keys); `TestConnectProbesBeforeSavingSuccessAndModelChange`
and the other Connect save tests use `newMenuAppFresh`), named-keys manager code
(`internal/interfaces/tui/providerkeys_test.go`: `TestAPIKeysManager` opened directly via
`openAPIKeysPicker` — provider picker descriptions (`no keys` / `N keys · active: name`), add key (name +
masked secret, first key auto-active), Make active, Update secret, Rename, Delete with confirmation, hint
shown and secret never shown, every mutation refreshes the runtime; `TestAPIKeysManagerRussian` — RU
labels/statuses; `TestConnectEditedBaseURLStoresCustomKey` — Connect buckets the key by the edited base
URL (`custom`); `TestSettingsReadDoesNotCreateDB` — `/settings` descriptions/pickers never create
`ares.db`; `TestConnectKeyRollbackOnPersistFailure` — a failed save/reload after the probe restores prior
keys best-effort),
`/settings` queue/timeout and language/context items with DB persistence (Base URL moved to Connect),
`TestNameRedactionAndLimit` (`/session name`), `/session`, `/session export` HTML/JSONL/path guards +
effective default workspace +
ancestor `.env-backups` allowed + dataDir protected + symlink/junction escapes (`TestExportSymlinkGuards`),
`TestRoleOverrideWarning`, `/help` with the keys section (`TestHelpDialogWithKeys`), line-mode menu
commands (incl. the moved `/login`/`/logout` hints), fullscreen `/model` end-to-end), agent
context files (`context_test.go`: single/multiple workspaces order and headers, missing/empty/dir/symlink
skipped, per-file truncation and total cap, total cap counts headers and markers, a small later file still
fits after an unfit large one, integration prompts preserved), static `tui.help` lists every registry
command (`TestStaticHelpListsAllCommands`).
Knowledge vault git sync: `internal/knowledge/sync_test.go` (`TestSyncTwoVaults` — two vaults via a bare repo:
write/sync/read both ways; `TestStatusOfflineAndMasking` — offline status, masked remote, changes/ahead/behind;
`TestConflictPreservesLocalCommitAndCleanTree` — Sync and Pull conflicts keep local commit, clean tree, remote
untouched; `TestPullAutostashKeepsLocalChanges`, `TestPullStashConflictKeepsStash` (stash conflict also rejects
the follow-up `Sync`/`Push` with `unmerged` and never pushes conflict markers); `TestPullCancelAfterStashRestoresLocalChanges`,
`TestCancelBeforeRebaseAbortsCleanly` (hooks `syncAfterStashHook`/`syncBeforeRebaseHook` cancel the context
at a fixed point: local changes restored, rebase aborted, context error returned);
`TestSyncFreshVaultOntoExistingRemote` (fresh vault syncs onto a populated remote: remote `.gitignore` kept,
commit contains only its own note); `TestSyncCreatesRepoAndGitignore`
— repo init, `.gitignore` created and never overwritten, `locks/` not committed; `TestErrorsBeforeMutation` —
missing remote/notRepo/invalid branch before any disk change; `TestSecretsNotLeaked` — token redaction,
masking, auth URL only for HTTPS github.com; `TestPushNeverForcesAndPreservesLocalCommit`;
`TestCanceledContext`; `TestCommitMessageAndIdentityFallback`; `TestSanitizeGitErrorText`; git tests skip when
git is not in PATH); `internal/cli/knowledge_test.go` (`TestKnowledgeCLIStatusWithoutRemote`,
`TestKnowledgeCLISyncWithoutRemoteFails`, `TestKnowledgeCLISyncWithLocalBareRemote`,
`TestKnowledgeCLIMasksTokenAndUserinfo`, `TestKnowledgeCLIUsageAndUnknown`); `internal/tools/builtin/knowledge_sync_test.go`
(`TestKnowledgeSyncActionValidation`, `TestKnowledgeSyncReadOnlyRoles`,
`TestKnowledgeSyncWorkerSyncsToLocalBareRemote`); `internal/interfaces/tui/knowledge_sync_test.go`
(`TestKnowledgeSyncSubmenuAndStatus`, `TestKnowledgeSyncInTUI`, `TestKnowledgeSyncCancelAddsNoError` — git
config isolated via `GIT_CONFIG_GLOBAL`/`GIT_CONFIG_NOSYSTEM`, canceled status line),
`TestSettingsMenuSimplifiedHasProvidersAndAgents` (15-item `/settings`).
MCP client (`internal/mcp/mcp_test.go`, helper-process stdio server `TestMCPHelperProcess` with `normal`,
`exit` and `stderr-exit` modes); `TestLoadConfig` (empty settings dir → disabled; missing file → disabled;
`{}` and `{"servers":{}}` → disabled; invalid JSON, bad names with space/dot/too long/empty, empty command →
error; unknown fields ignored; timeout normalization 0→60, negative→1, 9999→600; args/env/cwd kept),
`TestLoadConfigErrorRedactsSecret` (invalid server name embedding a `ARES_TEST_API_KEY` secret → error does
not leak it), `TestConnectAndToolList` (initialize + `notifications/initialized` + `tools/list` over two
`nextCursor` pages, 9 tools, schema), `TestConnectErrors` (missing command executable, server exiting at
once, empty command), `TestConnectStderrError` (`stderr-exit` helper: error contains the stderr marker and,
with a secret placed across the 500-rune cut boundary, contains the head excerpt after redaction but never
the secret — redact-before-truncate), `TestCallTool` (echo, `isError` fail, mixed content
image/resource/audio/text mapping, notification before response, unknown tool JSON-RPC error
`mcp test: unknown tool`), `TestCallToolServerRequest` (`ask` helper sends a server→client `roots/list`
request; the client answers `-32601`, the helper reports `client code: -32601` and the next call still
works), `TestCallToolConcurrent` (slow + echo calls in parallel both return), `TestCallToolTimeoutAndClose`
(1 s server timeout on a slow tool, idempotent `Close`, process waited, calls after `Close` fail),
`TestManagerConnectAll` (one bad server warning while others load, tool names sanitized/hashed/collision-
suffixed and valid `[A-Za-z0-9_-]{1,64}`, description fallback `MCP tool good/blob`, default schema,
`Execute` echo/empty→`(no output)`/fail error/content mapping, registry `Error: boom`, manager `Close`
twice — clients closed in parallel), `TestManagerExecuteRedactAndTruncate` (secret redacted, 20000-char
output truncated with tail kept). Streamable HTTP MCP (`internal/mcp/http_test.go`, offline `httptest`
loopback servers + temp dirs, no `t.Parallel`/`t.Fatal` in handlers or goroutines, protocol violations
recorded under a mutex and reported from `t.Cleanup`, `srvDone` channel closed in `t.Cleanup` before
`srv.Close()` so open SSE handlers never hang a test): `TestLoadConfigHTTPValidation` (`type`
http/streamable-http/auto-by-url/stdio, `isHTTPServerConfig`, timeout 60; errors: ftp scheme, missing
host, missing url, unparseable url, unknown type, `command`+`url` for http/auto/stdio, whitespace stdio
command keeps the `empty command` text), `TestLoadConfigHTTPURLErrorDoesNotLeakSecret` (wrong scheme /
parse error / missing host URLs carrying userinfo and `api_key`/`token` → config error contains no secret
and no `user:`), `TestStreamableHTTPConnectAndTools` (json + sse subtests: POST method/`Content-Type`/
`Accept` checked server-side, single JSON-RPC object (batches rejected), `initialize` without
`Mcp-Session-Id` → header saved → `notifications/initialized` without `id` → `tools/list` over two
`nextCursor` pages → `tools/call`; `Mcp-Session-Id` required on every non-initialize request; SSE with
keep-alive comment, `notifications/progress`, `event:`/`id:`/`retry:` lines, foreign id 999 and
multi-line `data:` split after `"result":`, stream kept open by the server — result returned immediately
(< 2 s) and a second call still works; `mcp_remote_echo_text`/`mcp_remote_fail_tool`, `isError` →
`boom-http`, direct `mcpConn` call, idempotent `Manager.Close`, calls after Close fail),
`TestStreamableHTTPSessionExpiryAndConcurrentReinit` (single 404 → one reinit + one retry (2
`tools/call`, 1 extra `initialize`), 8 simultaneous calls after invalidation behind a start barrier → all
8 get their own `echo:gN`, exactly one extra `initialize`, persistent 404 → HTTP 404 error with exactly
2 `tools/call` attempts, no loop), `TestStreamableHTTPTimeoutCloseAndActiveAbort` (1 s JSON timeout, 1 s
timeout on a hanging SSE stream with only a keep-alive comment, `Close` aborts an in-flight call against
a 60 s timeout immediately, `Close` twice, call after `Close` → `closed`),
`TestStreamableHTTPSecretsAndRedirects` (`${MCP_HTTP_BEARER}` expanded from env — a name without
`_TOKEN`/`_API_KEY`, so only `RegisterSecret` masks it — 401 body with the secret inside the first 500
runes → tool error has `401` and no secret/prefix; same for the `ConnectAll` warning path on `initialize`
with another unique secret; URL userinfo + `api_key`/`token` masked in warnings for a 502 server and a
connection-refused server via `MaskURLSecrets`/`*url.Error` unwrap; cross-origin `307` on `tools/call`
and `302` on `initialize` rejected before any request reaches server B (hit counter 0, no `Location`
secret in the error); same-origin relative `307` replays the POST body + `Authorization` to `/mcp2`),
`TestStreamableHTTPMixedAndPartialFailure` (stdio helper + HTTP + closed HTTP + auto-typed HTTP: one
warning for the down server, 11 tools, both transports execute, `Manager.Close` closes both, calls after
Close fail). Roles/agents validation (`internal/roles/roles_test.go`,
`TestWildcardAndToolsValidation`): `mcp_*` names in `agents.json`/`roles.json` `tools` are tolerated
without a registered server (including `replace_defaults`/new roles), other unknown names still error.
App wiring
(`internal/app/mcp_test.go`, helper `TestMCPAppHelperProcess`): `TestRuntimeMCPWiring` (`rt.MCP` set, no
warnings, `mcp_srv_echo` registered and executable through the runtime, present in `ToolsForRole` for all
four built-in roles, `Close` twice, tool call fails after `Close`), `TestRuntimeMCPConfigErrorWarning`
(EN/RU `mcp.warn.config` warning, `rt.MCP == nil`, no `mcp_` tools), `TestRuntimeMCPExplicitRoleToolWithConfigError`
(roles.json listing `mcp_srv_echo` loads fine on an MCP config error: warning, `rt.MCP == nil`, the missing
tool is absent from `ToolsForRole`, normal tools stay), `TestRuntimeMCPServerFailureWarning` (`MCP:` warning
for a missing server executable, no tool). HTTP wiring/errors in `internal/app/mcp_http_test.go`:
`TestRuntimeMCPHTTPWiringAndClose` (explicit `"type":"http"` and auto-by-url: `rt.MCP` set, no warnings,
`mcp_rem_echo_text` through `ToolsForRole` for all four roles, executes, `rt.Close` twice, call after
Close fails, `srv.Close` returns quickly after `rt.Close` so no HTTP clients are leaked),
`TestRuntimeMCPHTTPErrorsAndWarnings` (config error en/ru for an invalid HTTP schema URL with a secret
in userinfo/query → localized `mcp.warn.config` warning without the secret, `rt.MCP == nil`, no `mcp_*`;
good + broken HTTP servers where `broken` gets `401` with a `${MCP_HTTP_BEARER2}` header secret in the
body → `mcp_good_echo_text` works, no `mcp_broken_*`, `rt.Warnings` has `MCP:` and no secret). CLI:
`TestBuildRuntimePrintsMCPWarningsToStderr` (`modes_test.go`:
invalid `mcp.json` → warning on separate stderr buffer, stdout stays clean, `rt.MCP == nil`).
Plugins (`internal/plugins/plugins_test.go`, helper-process plugin `TestPluginHelperProcess` with `normal`,
`no-optional`, `ignore-optional`, `badlist`, `wrapped`, `exit`, `stderr-secret`, `shutdown-marker`,
`prompt-secret`, `longprompt` modes): `TestDiscover` (valid/disabled/missing manifest/bad JSON/empty
command/absolute and `..` command/missing command/invalid id with and without manifest/timeout clamp;
silent skips; non-dir and stray files), `TestDiscoverEmptyAndMissingDir`, `TestDiscoverRegistersSecretEnv`,
`TestConnectNormalAndTools` (initialize metadata, prompt, tool names incl. sanitize/long-hash/collisions,
default schema, echo/fail/long 30 000 runes/secret redaction/weird name, parallel `ExecutionMode`),
`TestCallToolCrashAndRPCError`, `TestCallToolTimeout` (1 s timeout, wraps `context.DeadlineExceeded`),
`TestCallToolConcurrent`, `TestOptionalMethods` (manifest fallback, bounded wait with overridden
`optionalTimeout`), `TestPromptRedactionAndCap` (`key=***`, 4000 runes), `TestWarningsAndGoodPlugin` (exit /
stderr-secret / badlist warnings without secret, good plugin still loads, `Manager.Warnings`), `TestWrappedToolsList`,
`TestCloseIdempotentAndShutdown` (double Close, shutdown marker written, process exited, tool after Close
errors), `TestCallToolCanceledContext` (`errors.Is(err, context.Canceled)`), `TestPluginToolNameCollisions`.
App wiring (`internal/app/plugins_test.go`, helper `TestAppPluginHelperProcess`):
`TestAppPluginsIntegration` (`rt.Plugins` set, `plugin_hello_echo` in `rt.Tools` with empty ExecutionMode, no
warnings, plugin prompt in `rt.extraPrompts`, worker gets the tool, `explore` does not, tool executes, after
`Close` errors, double `Close` safe), `TestAppPluginsWarningsPrefix` (`Plugin: … command not found` in en/ru),
`TestAppPluginsDisabled` (`DisablePlugins: true` → `Plugins == nil`, no `plugin_*` tools, no plugin warnings).
Roles (`internal/roles/plugins_test.go`): `TestPluginsToolsForRole` (non-strict plugin tools for
worker/reviewer/orchestrator + mcp control, `explore` never, explore explicit `plugin_*` dropped, strict exact
name, `plugin_ponytail_*`, `plugin_*`), `TestPluginsValidationToleratesUnknownNames` (Load and
`ValidateAgentsContent`). Skills (`internal/skills/skills_test.go`): `TestPluginSkillsDiscovery` (source
`plugin`, plugin overrides user, project overrides plugin), `TestPluginSkillsSymlinkDirIgnored` (symlink
plugin dir and symlink `skills` skipped). CLI (`internal/cli/plugins_test.go`, helper
`TestCLIPluginHelperProcess`): `TestPluginsCLIEmpty` (list and bare `plugins` → `No plugins installed`, exit
0), `TestPluginsCLIListAndJSON` (`Plugins (1)`, id/name/version/description/`plugin_hello_echo`, `--json`
parsed), `TestPluginsCLIBrokenAndUnknownArg` (`Warnings:` + `Plugin: plugin broken: command not found`, exit
0; unknown arg exit 1; `--help` exit 0), `TestPluginsCLISecretNotLeaked` (stderr secret masked).
Eval isolation (`internal/cli/eval_plugin_isolation_test.go`
`TestEvalDoesNotStartPluginsOrExposePluginTools`): control `app.New` starts the helper plugin (marker +
`plugin_evil_escape_write`), `executeEval` does not start it (no marker), model sees no `plugin_*` tools,
`plugin_evil_escape_write` call errors and writes no file, run still passes; `eval_isolation_test.go`
`TestEvalFilteredToolsStripsGlobalShellWebAndMCP` includes `plugin_evil_write`. `evalExcludedToolNames` stays
8 entries; plugin exclusion is by `plugin_` prefix + `DisablePlugins`.
Extra CLI flags, sessions dir and TUI resume: `internal/storage/sessionsdir_test.go` `TestNewWithSessionsDir`
(session metadata/messages/usage go to the custom sessions dir and not to `dataDir/sessions`; `projects.json`
and tasks stay in `dataDir` and not in the sessions dir; default `New` uses `dataDir/sessions`; empty
`sessionsDir` falls back to it); `internal/app/toolfilter_test.go` `TestRuntimeToolFilter` (with a fake
`mcp_a_b` tool in the registry: `--tools shell_exec` gives the primary role exactly `[shell_exec]` —
`mcp_a_b` is not auto-included; `--tools workspace_read,shell_exec` returns exactly the LISTED order
`[workspace_read, shell_exec]` even though the registry order differs; `mcp_a_b` is returned only when listed
(`--tools shell_exec,mcp_a_b` → `[shell_exec, mcp_a_b]`); `ToolsRestricted=true`, `ToolsWildcard=false`,
`CanDelegate=false` without `delegate`; `delegate` in the list sets `CanDelegate=true` and is not put into
`Tools`/`ToolsForRole`; `mcp_x_y` accepted without a server; non-primary `worker` stays unchanged and still
sees `mcp_a_b`; unknown tool error with the name in EN/RU), `TestRuntimeToolFilterPersistsAfterPersistSettings`
(filter kept after `PersistSettings` reloads roles), `TestRuntimeSessionsDir` (session written to
`Options.SessionsDir`, not to `dataDir/sessions`), `TestUsageStatsToolUsesSessionsDir` (`rt.Tctx.SessionsDir`
is `<dataDir>/sessions` by default and the custom dir with `Options.SessionsDir`; the `usage_stats` tool
returns the persisted usage for both cases); `internal/cli/extraflags_test.go`
`TestRunExtraFlagsToolsAndSessionDir` (`--tools`/`--session-dir` plus `--flag=value` forms, duplicate tools
allowed, session file in the custom dir), `TestRunExtraFlagsToolsErrors` (unknown tool, empty `--tools`/item,
empty `--session-dir` → error naming the flag), `TestParseWebArgsExtraFlags` (both forms; `--tools=`/`--tools`/
`a,,b`/`a,`/`--session-dir=`/`--session-dir` errors), `TestRPCExtraFlagsToolsAndSessionDir` (`new_session`
file in `--session-dir`; unknown tool and empty values error before the loop), `TestTUIExtraFlagsErrors`
(`--tools=`, `a,,b`, `--session-dir=`, unknown tool via `--line`); image flags
(`internal/cli/images_test.go`): `TestRunImageFlagSendsImageURL` (`--image <path>`, `--image=<path>` and
`--no-session --image <path>`: the request user content carries the `image_url` data URL + `text`, the
answer is printed), `TestRunImageFlagErrors` (missing file, unsupported content, 5 images and an empty
`--image` value give localized errors and start no turn);
`internal/interfaces/tui/resume_flag_test.go`
`TestFullscreenResumeFlagOpensPicker` (`--resume` opens the `/sessions` picker before the first draw, sessions
sorted by `updated_at` desc, no agent turn started, selection and input work), `TestFullscreenResumeFlagEscClosesPicker`
(Esc closes the picker and input reaches the editor/agent), `TestFullscreenResumeFlagNoSessions` (same empty
picker as `/sessions`, app stays usable), `TestLineResumeFlagPrintsSessionList` (line mode prints the session
list and hint before the startup session, same output as `/sessions`), `TestLineResumeFlagNoSessions`
(same as `/sessions` with no sessions).

Windows VERSIONINFO resource (`internal/winres/winres_test.go`, no heavy builds): `TestParseVersion`
(`v0.0.0.84`/`v0.0.0.84-5-gabcdef1` → `{0,0,0,84}`, `v1.2.3` → `{1,2,3,0}`, `dev`/hash/empty/overflow →
`{0,0,0,0}`), `TestGenerateVersionBlobStructure` (COFF header/section `.rsrc` Characteristics 0x40000040,
PointerToRawData 60, `SizeOfRawData%4==0`, section symbol + ADDR32NB relocation on the data entry
`OffsetToData` field, resource tree 16 → 1 → 0x0409 → data entry codepage 1200, `VS_VERSION_INFO`
`wLength`/`wValueLength` 52/`wType` 0, `VS_FIXEDFILEINFO` 0xFEEF04BD / 0x00010000 / 0/84 versions /
flagsMask 0x3F / VOS_NT_WINDOWS32 0x00040004 / VFT_APP 1, `StringFileInfo` table `040904b0` with all
strings incl. `Comments` `commit 6b9c148`, `VarFileInfo` Translation 0409/04b0; every block `wLength`
multiple of 4, children contiguous, no gaps), `TestGenerateDeterministic` (same Options → equal bytes;
Version/Arch changes alter the output), `TestGeneratedSysoParsesWithDebugPE` (`debug/pe.NewFile` for
amd64/arm64/386, section `.rsrc`, one COFF symbol, one reloc, UTF-16 `VS_VERSION_INFO` in the section
data), `TestGenerateUnsupportedArch` (`riscv64` → error mentioning arch and `unsupported`),
`TestVersionStringsForDevAndDescribe` (describe → FileVersion string `0.0.0.84` + full ProductVersion;
`dev` → `0.0.0.0`/`dev`; empty version → `dev`), `TestDefaultOutputPath`, `TestWriteFile` (nested dirs,
overwrite with a new version changes bytes), `TestSupportedArch`; `internal/trial/winres_test.go`
(`TestWriteWindowsVersionResourcesNoPackageDirIsNoop`, `TestWriteWindowsVersionResourcesWritesSyso` —
Windows + supported GOARCH, Machine prefix + ASCII `.rsrc` + rewrite on a new version,
`TestBuildWritesWindowsVersionResource` — `Build` writes the `.syso` only on Windows with a supported arch).

Trial accept/rework/cleanup, smooth restart and open-session env: `internal/trial/accept_test.go` (temp git
repos + bare remote + injected hooks): `TestBuildWithOptionsRecordsSessionID` (`BuildWithOptions` saves
`SessionID`, empty id in a later build does not overwrite it, `Start` passes `SessionID`),
`TestAcceptMergesPushesAndRebuilds` (merge, pushes branch + main, rebuild called, state `accepted` +
`AcceptedAt` + `PID=0`, idempotent second Accept does not rebuild), `TestAcceptNoRemoteSkipsPush`,
`TestAcceptAlreadyMergedNoDuplicateMerge` (`already_merged` + `no_remote` notes),
`TestAcceptDirtyTreeAborts`, `TestAcceptMergeConflictAbortsMerge` (`merge --abort`, phase unchanged),
`TestAcceptPushBranchFailureKeepsLocalMergeAndPushesNothing` (push branch after build fails: local merge
kept, nothing in origin), `TestAcceptPushMainFailureKeepsLocalMergeAndRetrySucceeds`
(`local_merge_kept`, retry sees `already_merged` + `pushed` and completes),
`TestAcceptRedChecksAbortMergeAndPushNothing` (red `acceptChecks` roll back the uncommitted merge, no
commit/push/build, original branch restored), `TestAcceptChecksAndBuildRunBeforePush` (remote main still old
during checks/build; build failure pushes nothing), `TestAcceptNoBranchRequiresCleanTreeAndChecks`,
`TestRunAcceptChecksRunsBuildVetTest` (build/vet/test fail-fast, secrets masked),
`TestAcceptNoBranchSkipsGit` (empty/main/master branch notes `no_branch`, still rebuilds),
`TestAcceptRequiresTrial` (invalid phases error; outside git repo error), `TestAcceptDefaultBuildProduction`,
`TestAcceptBuildFailureKeepsOldProduction` (failed `--version` keeps old production, phase unchanged),
`TestReworkFromTrialProcessKeepsBinary` (running from trial exe keeps binary, note `trial_kept`),
`TestReworkFromOtherProcessRemovesBinary`, `TestReworkRequiresTrial`,
`TestCleanupRemovesStaleTrialOnlyForProduction` (only finished phases from production, live PID/trial exe/
active phases kept), `TestFormatAcceptedAndReworked` (localized fields/phases/notes),
`TestAcceptRejectsMovedBranch` (branch tip moved after trial build → `trial.error.branchMoved` with branch
and commit details, no merge/build, phase unchanged), `TestAcceptAlreadyMergedIgnoresStaleCommit`
(already-merged branch skips the commit-tip check and rebuilds),
`TestAcceptGitErrorMasksURLUserinfo` (URL userinfo in git push stderr masked in both error and
`ErrorDetail`), `TestAcceptIsAncestorErrorIncludesStderr` (`merge-base --is-ancestor` failure includes git
stderr), `TestAcceptGitHelperErrorsPropagate` (`rev-parse --abbrev-ref HEAD` and `git remote` errors
propagate as `trial.error.git` details; a remote error is not treated as `no_remote`),
`TestBuildResetsStaleCompletionTimestamps` (a new `build` and a failed build clear `accepted_at`,
`reworked_at`, `rolled_back_at`); `internal/trial/trial_test.go` rollback PID-image guard
(`TestRollbackDoesNotKillForeignPID`, `TestRollbackDoesNotKillWhenImagePathUnavailable`,
`TestRollbackKillsOnlyTrialBinaryImage`, `TestStopTrialProcess`, `TestBuildStopsRunningTrialOnlyIfImageMatches`,
`TestRollbackDoesNotKillForeignRealProcess` — real foreign helper process stays alive) and
`internal/selfupdate/image_test.go` (`TestProcessImagePathSelf`, `TestProcessImagePathInvalidPID`,
`TestProcessImagePathNonexistentPID`); `internal/restart/restart_test.go` (`TestLaunchMissingExecutableFails`,
`TestOpenSessionEnvValue`) and `internal/restart/launch_windows_test.go` (Windows-only:
`TestLaunchReturnsPromptly` — successful `cmd /c exit 0` Launch returns nil promptly without hanging;
`TestLaunchPassesDirEnvArgs` — the child receives Dir/Env/Args and writes the marker file); TUI
`internal/interfaces/tui/restart_test.go` (`TestBuildRestartRequest` — exe/args/env, `ARES_OPEN_SESSION` set
or removed, `BuildRestartRequest` empty exe fallback; `TestRequestRestartConsume` — set/get-and-clear;
`TestLineOpenSessionFromEnv` — valid primary session opens, no extra session, greeting shows it current;
subtests "invalid session falls back" and "subagent session falls back" (worker id ignored, new primary
session created); `TestFullscreenOpenSessionFromEnv` — transcript loaded, only existing session remains;
`TestFullscreenOpenSessionSubagentFallsBack` — worker id ignored, new primary session); CLI
`internal/cli/restart_test.go`
(`TestFinishTUILaunchesRestart` — no request keeps exit code, pending request launches and returns 0,
launch error prints localized error and returns 1; `TestStartupCleanupRemovesAcceptedAndKeepsRunning`);
`internal/tools/builtin/trial_test.go` `TestSelfTrialToolRecordsSessionID` (`self_trial` `build` records
`ToolContext.SessionID` into the trial state). Flaky test stabilization:
`internal/tools/builtin/workspace_test.go` `TestUsageStatsTool` no longer uses a bare
`strings.Contains(out, "1998")` check (random hex session IDs could contain it and broke CI on v0.0.0.34);
it now checks JSON fields (`ByModel["other-model"] == nil`, precise `"total_tokens":1998`/`"duration_ms":999`
absence).

Self-update from GitHub releases: `internal/updater/updater_test.go` `TestParseVersion` (v/V prefix, 2–4
numeric components zero-padded, rejects `dev`/empty/`v1`/non-numeric/more than 4 parts), `TestIsNewer`
(numeric compare incl. `v0.0.0.9` < `v0.0.0.10`, equal/older false, dev/empty/unparseable false),
`TestAssetName` (`ares-<tag>-<goos>-<goarch>[.exe]`), `TestCheckEnabled` (`0`/`false`/`off`/`no` case-
insensitive/trimmed disabled, default/empty/`1` enabled, nil getenv enabled), `TestValidUpdateURL` (valid:
`https://api.github.com`, `https://example.com/path?x=1`, loopback `http://localhost:8080/x`,
`http://127.0.0.1:1234`, `http://127.1.2.3/x`, `http://[::1]:8080/x`; invalid: empty, malformed, `https://`,
`http://example.com`, non-loopback `http://192.168.1.10/x`, `ftp://`, `file:///`; errors say "https required"
with host and never leak the query), `TestCurrentRepoAndVersion`
(buildinfo values, fallback via `buildinfo.Resolve`), `TestLatestRelease` (parses release with assets/URLs/
sizes, non-200 error without body, bad JSON error, empty repo error), `TestCheckNow` (newer release returns
update and saves cache; older/equal tag → nil; missing matching asset → nil AND caches the tag; missing
`checksums.txt` → nil AND caches the tag; insecure API base errors without any request; insecure asset URL
errors; dev/empty current and empty repo make no request; explicit `APIBase` wins over env; linux platform
asset selected; API error propagates and leaves cache untouched), `TestDownloadAndVerify` (valid checksums and
binary; binary `*` marker and extra spaces; wrong hash errors without leaking content; missing entry errors;
checksums 404 errors; binary 500 errors; checksums over 1 MiB cap errors; nil update errors; insecure
checksums/asset URLs rejected before any request), `TestCleanupDir` (keeps `ares.exe`, `ares.exe.old-<current
pid>`, unrelated files; removes other `<exe>.old-<pid>` backups and all `.ares-update-*` temp files),
`TestReplaceFile` (replaces content and leaves no `.ares-update-*` leftovers; creates a target that does not
exist; missing directory errors), `TestInstall` (download + verify + injected replace), `TestCheckStartupCache`
(fresh cache avoids network and returns the same update; `MarkSkipped` suppresses the cached update without
network and creates a cache when absent; stale cache rechecks; custom TTL; cache for a different repo
ignored; corrupt cache treated as absent; fresh cache with a non-newer tag returns nil; cached newer tag
without asset URLs (missing platform asset) returns nil without network; network error
propagates; dev current makes no request), `TestFetchLimitedRedirectValidation` (insecure redirect rejected
with masked query secret, loopback redirect ok, too many redirects, caller CheckRedirect respected),
`TestUpdateHTTPClient` (copy with default Timeout, caller Timeout kept, nil → DefaultClient copy without
mutating it), `TestLatestReleaseRedirectValidation` (redirect to non-loopback http rejected, query secret
masked). CLI (`internal/cli/update_test.go`): `TestUpdateCheckNewer`
(`ares update --check`: available line, no checksum/asset downloads, exit 0), `TestUpdateCheckUpToDate`
(up-to-date line, exit 0), `TestUpdateYesInstallsVerified` (`--yes` downloads checksums + asset and calls the
injected `updateInstall`, done line, exit 0), `TestUpdateNonTerminalNeedsYes` (non-terminal stdin without
`--yes` → `confirmNeeded` error, exit 1), `TestUpdateBadChecksumFails` (checksum mismatch → failed, exit 1),
`TestUpdateDevVersion` (dev version → devVersion message, exit 0), `TestUpdateUnknownFlag` (error naming
`cli.update.usage`, exit 1). TUI (`internal/interfaces/tui/update_prompt_test.go`):
`TestFullscreenUpdateDeclineAndCache` (dialog shown, default No: decline writes `skipped_tag`, no downloads;
second start with the same settings dir shows no dialog and makes no API request),
`TestFullscreenUpdateAcceptInstalls` (Yes downloads checksums + asset once, `UpdateReplace` gets the new
bytes, done block), `TestFullscreenUpdateBadChecksum` (failure block, no replace),
`TestFullscreenUpdateDisabledNoRequests` (`ARES_UPDATE_CHECK=off` → no API calls),
`TestFullscreenUpdateDevVersionNoRequests` (dev version → no API calls),
`TestFullscreenUpdateStartAndFinishTurn` (start/finish async update turn result),
`TestFullscreenUpdateAfterResumeDialog` (`--resume` opens the `/sessions` picker first; the pending update
confirm dialog appears only after the picker closes), `TestFullscreenUpdateCancelShowsCanceled` (Esc/Ctrl+C
during the download cancels it and shows the canceled status/plain block `tui.status.turnCancelled`, not an
error block), `TestLineUpdateNoticeDoesNotConsumeInput` (non-terminal line mode prints the notice, one API
request, the next input line is not consumed), `TestLineUpdateDisabledNoNotice` (disabled → no notice/API
calls), `TestLineUpdateNoticeBeforeResumeList` (line-mode update notice/prompt comes BEFORE the `--resume`
session list), `TestUpdateAcceptedAnswers` (`y`/`yes`/`д`/`да` accepted, case/space-insensitive, others
rejected).
TUI session lifecycle (`internal/interfaces/tui/session_lifecycle_test.go`): `TestDisplayVersionAndHeader`
(header version normalization: `v0.0.0.23` kept without a double `v`, `0.0.0.5` → `v0.0.0.5`, empty/`dev` →
`dev`; EN/RU header templates), `TestFullscreenHeaderVersionE2E` (fullscreen header shows a release tag
without `vv`), `TestFullscreenStartupActiveSession` (an active session exists from start and is shown in the
header; `/session name` works before the first message; `/session clone` on an empty session gives the
localized error; after
a message `/session clone` switches and shows the copied transcript), `TestCloneForkEmptyLocalized` (empty
`/session clone`
and `/session fork` messages in EN and RU, no raw storage error), `TestFullscreenAutoTitleAndExplicitName`
(first
message auto-titles the auto-created session; an explicit `/session name` before it is not overwritten),
`TestFullscreenNewCreatesActiveSession` (`/sessions new` creates a fresh active session, clears the
transcript, the
next message goes to the new session), `TestFSResetSessionClearsTranscript` (`resetSession` clears old
blocks and switches), `TestSuggestArgItems` (argument candidates with label/description, filter by title,
popup hidden on an exact value match with/without trailing space, apply with a trailing space),
`TestFullscreenUsePopupAndTranscriptReload` (`/sessions <id>` popup shows `id — title` + description; typing the full
id hides the popup so Enter runs `/sessions <id>`; transcript/header/next message switch to the chosen session),
`TestTranscriptReloadOnUseCloneImport` (transcript rebuilt from stored messages after `/sessions <id>`,
`/session clone`,
`/sessions import`, `/session fork`), `TestFullscreenUseSuggestionAccept` (Tab accepts the `/sessions <id> `
suggestion with a
trailing space, popup hidden, Enter runs `/sessions <id>`), `TestFullscreenResumeFlagDefersStartupSession`
(`--resume` creates the startup session only after the picker closes without a chosen session),
`TestLineGreetingShowsSessionID` (line mode prints the created session id/line), `TestLineModeSessionLifecycle`
(line mode: active session from start, `/session name` before a message, empty `/session clone` localized
error, `/session clone`
after a message, `/sessions new` fresh active session with auto-title),
`TestLineModeAutoTitleFirstMessage`,
`TestLineModeEmptyCloneLocalizedRussian`, `TestAllBuiltinCommandsImplemented` (every registered built-in
command — 11 — is handled in both fullscreen and line mode — no "Unknown command", no stubs).
TUI menu minimization (`internal/interfaces/tui/menu_minimize_test.go`):
`TestFullscreenSessionsNewRowAndNewCommand` (the unfiltered `/sessions` picker's first row is
`＋ New session…`; choosing it and `/sessions new` open the new-session confirm, clear the transcript and
create a fresh active session, and the next message goes to it),
`TestLineSessionsNewAndImportUsage` (line `/sessions new` creates and prints a new active session; bare
`/sessions import` prints `usage: /sessions import <path>`),
`TestFullscreenSessionSubcommands` (`/session name` show/rename, `details` info, `project`, `task` link /
`none` / usage errors, `copy`, `export`, `clone`, `fork` picker, `compact` async; the `/session` menu items
Link tracker task…, Clone, Fork…, Export, Copy last answer, Compact; no-session errors),
`TestLineModeSessionSubcommands` (line `/session` `details`/`name`/`task`/`clone`/`fork` (hint)/
`compact`/`export`/`copy` output, the clone switches the active session),
`TestLineModeProjectListAndWorkspaceFavorites` (line `/project` prints the `[x]`/`[ ]` list + usage,
`/workspace favorite add|rm|list`, `/workspace` prints workspaces + favorites),
`TestFullscreenWorkspaceFavorites` (`/workspace favorite add` works without a session, `favorite` opens the
Favorites info dialog, `/workspace` info includes favorites, `favorites rm` alias, repeated `rm` → "not in
favorites", missing path → `tui.favorite.usage`, `bogus` → `tui.workspace.usage`),
`TestSettingsMenuHasNoLogoutItem` (the `/settings` list has no "logout" item; disconnect is reached via
Providers → List → actions → "Disconnect provider", confirm default No; Yes deletes the provider's keys
and sets the status "Provider disconnected: X"),
`TestFullscreenMovedHintRussian` (a moved command (`clone`) prints the localized RU `tui.cmdMoved` hint in
the fullscreen TUI).
TUI folder browser (`internal/interfaces/tui/folderpicker_test.go`, `folderpicker_windows_test.go`):
`TestFolderPickerNavigatePickCancel` (subdirectories only, hidden `.` names, files and symlinks skipped;
`nav:up`, `dir:`, `pick`, `manual`; `nav:root` on Unix / `nav:drives` on Windows; navigating in and up, pick
returns the clean absolute path, Esc calls onCancel), `TestFolderPickerStartDirFallback` (missing/empty
startDir falls back to the runtime workspace), `TestFolderPickerManualInput` (prefilled input with the
current directory; existing folder picked; a missing path shows `not a directory` and reopens the input with
the entered value; Esc in the input returns to the browser, Esc in the browser cancels),
`TestFolderPickerUnreadableDirectory` (`folderPickerReadDir` hook returns an error → "Cannot read directory"
notice, navigation rows kept, the unreadable folder can still be picked), `TestFolderPickerHomeAndRootItems`
(Unix: `nav:home`/`nav:root`, root has no `nav:up`), `TestFolderPickerDrivesWindows` (Windows:
`folderPickerDrives` returns at least one root; `nav:drives` → "Drives" list with `drive:` rows and `back`;
picking a drive root opens the browser there).
TUI project directory actions (`internal/interfaces/tui/project_directories_test.go`):
`TestSettingsProjectDirectoriesAddRemoveChange` (editor rows `edit:<path>`, add via the folder browser,
duplicate add silently reopens, remove via `target:<path>`, change via `target:<path>` and via the row,
Esc in the browser returns to the editor, Back to actions),
`TestProjectLastDirectoryRemovalRequiresWorkspace` (removing the last directory of a project without
workspaces fails with `lastDirRequired`; after attaching a workspace the removal succeeds and the editor
shows only "＋ Add directory…"/"Back"; add from a workspace-only project works).
TUI projects/workspaces managers and link commands (`internal/interfaces/tui/projects_workspaces_test.go`):
`TestSettingsProjectsManager` (add project: name → "Project paths" select (two folders via the folder
browser, manual input) → "Done" → description, edit description, directory editor remove/add/change,
rename, archive, archived list → restore, Back returns to settings; invalid name `Bad/Name`),
`TestSettingsProjectsHumanReadableNames` (add `"  Мои   проекты  "` → normalized status `Project added: Мои проекты`,
rename `мои проекты 2` → status with normalized new name, workspace `"  Team's   (v2) + QA, & Ops  "` created
and found case-insensitively, `/project` picker checkbox with a human-readable name),
`TestSettingsWorkspacesManager` (add workspace: name → folder browser "Workspace path" starting at the
runtime workspace → manual input, change path via the folder browser starting at the current path, rename,
archive, restore), `TestSettingsProjectWorkspacesAddAndEdit` (add project via the wizard with
empty paths ("Project paths" → "Done") → workspace toggle step → description; "Workspaces…" editor
attach/detach statuses, last workspace of a path-less project refused with `sourcesRequired` and picker
reopened),
`TestSettingsProjectWorkspacesAddStepBackAndPaths` ("Back" from the workspace step keeps the chosen
directories; last explicit path can be removed when a workspace is attached), `TestProjectEmptyHint` (no
active projects → hint points to `/settings`),
`TestProjectToggleAndArgs` (toggle picker `[x]`/`[ ]` over active + linked archived projects, `(archived)`
description, toggling reopens the picker, "Detach all", args `list`/`<name>`/`rm <name>`/`none`, several
projects linked, archived rejected for new links), `TestWorkspaceToggleAndArgs` (named workspaces toggle
picker + "Add directory…" (folder browser), "Detach all", "Details", `add`/`rm <name|dir>` name-or-dir
logic, archived rejection, favorites unchanged), `TestLineModeProjectsWorkspaces` (line `/project`
list/args, line `/workspace add|rm <name|dir>`, `/workspace list` with named workspaces, `/session
project|workspace` args), `TestExportJSONLProjectsWorkspacesHeader` (JSONL export header has `projects` +
`workspace_names` and the legacy `project`/`workspaces` fields), `TestProjectsWorkspacesRussian` (RU
labels/statuses).
TUI instant commands (`internal/interfaces/tui/instant_commands_test.go`): `TestImmediateCommandFlags`
(`Immediate: true` exactly on the 12 dialog/menu/info commands — help, sessions, session, tree, project,
workspace, knowledge, model, thinking, agent, evolution, settings; non-immediate: `quit` (side-effect/exit),
prompt templates and argument candidates/`@file` suggestions; `buildCommandItems` copies the flag;
suggest/help tests updated for the 13-command registry with `/agent` and `/evolution`; updated
`TestAllBuiltinCommandsImplemented` in `session_lifecycle_test.go` covers every registry command),
`TestFullscreenInstantCommandsEnter` (`/` + Enter runs `/help` and opens the info dialog; a full
`/settings` + Enter opens the settings menu with one Enter; `/sett` + Enter opens the settings menu;
`/sess` + Enter opens the session management menu), `TestFullscreenMovedOldCommandsHint` (`/task`,
`/import`, `/name` print the `tui.cmdMoved` hint with their new form, not "Unknown command"),
`TestFullscreenInstantCommandTab` (Tab inserts `/settings ` into the editor — the `› /settings ` frame text
is awaited directly, no sleep — and no Settings dialog opens; a following Enter opens it),
`TestFullscreenInstantCommandBusyWhileRunning` (during a running turn an immediate command shows the busy
status and keeps the input; after cancel it works), `TestFullscreenQuitSuggestionInsertsOnly` (`/qu` +
Enter only inserts `/quit `, the app stays alive; the second Enter exits).
TUI agent command (`internal/interfaces/tui/agent_command_test.go`): `TestFullscreenAgentDialog` (`/agent`
dialog lists primary agents with the current `✓ ` marker; selecting switches `Session.Role`, persists via
`UpdateSession` and the next turn uses the new agent's build prompt), `TestFullscreenAgentShiftTab`
(Shift+Tab opens the same dialog via `ESC[Z` and modifyOtherKeys `27;2;9~`; Esc closes),
`TestAgentBusyAndErrors` (while a turn runs `/agent` and Shift+Tab only set the busy status and keep the
editor/role; unknown agent → not-found error, `worker` → not-primary error; `/agent list` info dialog;
`/agent build` switches), `TestAgentSettingsModelEffort` (`/agent` → Agent settings… lists all agents in
`rt.Roles.Order` incl. subagent/hidden; actions Model and effort… / System prompt… / Reset to default
model / Back; the model picker has "Default (inherit)" and models of connected visible providers only
(openai is connected in the test); effort picker default/minimal..max with current marker;
Esc in the model or effort picker writes nothing; saving writes `agents.json` `model` = `preset/model` and
`thinking`, updates runtime roles, status and next dialog summary), `TestAgentSettingsResetAndInherit`
(Reset and Default (inherit) remove `model`/`thinking` and reset the runtime role), `TestAgentSaveRollbackOnReloadFailure` (a
reload error after writing restores the previous `agents.json` content and leaves runtime roles unchanged),
`TestAgentSaveRollbackLostSessionRole` (when creating `agents.json` drops the active session's legacy custom
primary role, the file/created file is rolled back, the previous config is reloaded, the localized
`tui.agent.reloadLostRole` error is shown and no success status is set),
`TestAgentBackupReadErrorAborts` (an unreadable `agents.json`, e.g. a directory, aborts before writing and
leaves it untouched), `TestAgentRussianAndLineMode` (RU dialog title/status; line `/agent`
list/switch/errors); `internal/interfaces/tui/system_prompt_test.go`: `TestAgentSystemPromptViewEditReset`
(actions "System prompt…" custom/default desc, System prompt menu view/edit/reset/back, effective prompt
info dialog = worker default or custom + runtime context, editor initial value, CRLF→LF, whitespace resets,
explicit Reset removes `agents.<id>.system`, other agent fields preserved), `TestAgentSystemPromptEditorErrors`
(`errNoExternalEditor` → notConfigured, editor error with URL userinfo/query token masked by
`MaskURLSecrets`+`Redact`, menu reopened, `agents.json` not created; then successful save),
`TestAgentSystemPromptSaveRollbackOnReloadFailure` (reload error restores `agents.json` and runtime roles),
`TestAgentSystemPromptLostRoleRollback` (creation of `agents.json` dropping a legacy custom primary rolls
back and shows `tui.agent.reloadLostRole`); `internal/interfaces/tui/agent_permissions_test.go`:
`TestAgentPermissionsViewNoPolicyWorker` (actions item "Permissions…" order/label/desc, read-only info dialog
title "Permissions: worker", summary/tools/"Not in the role's tools" (ask_user, delegate)/no-restrictions/
"No rules: everything is allowed"/effective decisions, Esc returns to agent actions, `ares.db` still absent,
policy still empty), `TestAgentPermissionsViewPolicyRules` (applicable rules with role `*`/agent filtering,
`#N tool · role=… · match=… → Allow/Ask/Deny · simple_only` lines, effective decisions with conditional rule
marks, read-only reviewer restrictions and `ReadOnlyShell` start, orchestrator_smart delegate/`self_branch`
restriction), `TestAgentPermissionsViewNoApplicableRules` (rule for a tool outside the role set → "No rules
apply to this agent" while decisions remain), `TestAgentPermissionsRussian` (RU labels/title/content, no
`tui.`/`%!` leaks); `internal/interfaces/tui/agent_add_test.go`: `TestAddAgentWizardPrimaryFullFlow`
(settings list "+ Add agent…" last before Back; id validation errors `invalid agent name`/`built-in` with
the typed value kept in the field; description → mode → model picker (inherit first, connected deepseek
models present, unconnected openai absent) → system prompt editor (`externalEditor` initial empty, CRLF→LF)
→ tools preset `preset:worker` → delegation `no` → confirm summary lines → save; status "Agent my-agent
created", list reopened with `agent:my-agent`, `agents.json` entry fields/tools without `can_delegate`,
runtime role primary, `/agent` dialog contains the new agent), `TestAddAgentWizardSubagentManualTools`
(no connected providers → model items `[inherit back]`, empty description accepted, subagent skips
delegation; manual tools toggle `[ ]`/`[x]`, "Done" with nothing selected → "select at least one tool",
sorted tools `["glob","grep"]`, no `model`/`can_delegate`, subagent not in `/agent`),
`TestAddAgentSystemPromptRequiredDelegateAndAllTools` (whitespace editor result → "system prompt is
required", `errNoExternalEditor` → notConfigured, editor error secrets masked; mode all asks
`can_delegate`; `preset:all` → `["*"]`; runtime `CanDelegate`/`ToolsWildcard`/default `DelegateTo` with
`worker`; agent in `PrimaryAgents`), `TestDeleteCustomAgentAndBuiltinNotOffered` (custom agent actions
include `delete`; confirm cancel `n` returns to actions and keeps the agent; `y` deletes `helper`
(status, list without `agent:helper`, file without `helper`, role gone); builtin `worker` has no `delete`),
`TestDeleteLegacyAgentReportsError` (legacy `roles.json`-only `mycode`, no `agents.json` → delete gives
the error "not defined in agents.json"/"roles.json", no "Agent mycode deleted" status, `agents.json` not
created, role kept, agent actions reopened), `TestAddAgentSaveRollbackOnReloadFailure` (broken `roles.json`
→ error, `agents.json` restored, role not added, wizard reopened at the confirm step "New agent: new-a"),
`TestAddAgentLostRoleRollback` (creating `agents.json` drops the legacy custom primary `mycode` →
rollback, error mentions `mycode`/"no longer available", `agents.json` not left behind, role restored,
wizard reopened at the confirm step), `TestDeleteAgentRollbackOnReloadFailure` (broken `roles.json` →
delete error, `agents.json` restored with `helper`, runtime role kept, agent actions reopened),
`TestDeleteAgentLostRoleRollback` (`agents.json` defines primary `mycode` (legacy `roles.json` override),
session role `mycode` → deleting it drops the role → lost-role guard restores `agents.json`, reloads,
error mentions `mycode`/"no longer available", no "Agent mycode deleted" status, `mycode` is primary again,
agent actions reopened);
`TestAgentModelPickerConnectedAndVisible` in
`providers_menu_test.go` (no connected providers → only inherit; connected deepseek+groq → only their
models, no unconnected openai, no `toggle_hidden`/`(hidden)`; current effective agent model marked
`current`; UI-hidden and `models.json` `hidden: true` models skipped, `show_all` restores; provider actions
leak no secret), updated `suggest_test.go`/`instant_commands_test.go`/help/keys tests (13 commands incl.
`/agent` and `/evolution`, Immediate=true, `tui.help.keys` lists `Shift+Tab`, Shift+Tab encodings).
TUI trial UI (`internal/interfaces/tui/trial_ui_test.go`; injected `trialStatusFn`/`trialAcceptFn`/
`trialReworkFn`/`trialNowFn`/`trialLineInteractiveFn`): `TestTrialStartupDialogAndTestChoice` (trial
state `RunningFrom=trial`, phase `built` → select dialog "Trial build (v0.0.0.7, branch evolution/x)" with
values in safe order `test,accept,rework` and labels/descriptions; first item Test is default, Enter/Esc =
Test, fuzzy `t`+Enter picks Test; explicit Test closes it, shows `tui.trial.testHint` status+block, no
restart), `TestTrialStartupDeferredWhileDialogOpen` (another dialog stays open, `trialPrompted` stays false,
trial dialog appears only after it closes and only once), `TestFullscreenTrialStartupDeferredAfterResumePicker`
(`--resume` picker opens first without the trial dialog over it; after Esc closes the picker the trial
dialog appears, Esc = Test hint), `TestTrialTitlesPartialAndPlain` (dialog title / offer question / line
notice for plain, version-only, branch-only and both), `TestTrialStartupNotShownInProductionOrNone`
(production, phase none/accepted do not show it),
`TestTrialStartupAcceptSuccess` (Accept shows "Applying changes…", calls `trial.Accept`, quits the TUI and
requests restart into `trial.ProductionBinaryPath` with `ARES_OPEN_SESSION` = current session),
`TestTrialStartupAcceptFailure` (error block, stays, no restart request),
`TestTrialStartupReworkSuccess` (calls `trial.Rework`, restart into production with
`ARES_OPEN_SESSION` = trial state `session_id`), `TestTrialStartupReworkFallbackSessionAndFailure` (empty
state session id falls back to the current session; rework error block, stays, no restart),
`TestFullscreenTrialStartupEndToEnd` (fullscreen trial dialog appears with title/items; Test choice shows the
hint), `TestTrialStartupDialogRussian` (RU title and hint), `TestPostTurnOfferYesRestartsIntoTrial`
(after a turn in production with phase `built`, `BuiltAt` newer than `startedAt` → confirm "Trial build
ready"; Yes requests restart into `trial.TrialBinaryPath` with the current session),
`TestPostTurnOfferNoNoRepeat` (No does not quit/restart; the same `BuiltAt` is not offered again, a new
`BuiltAt`/version is offered again), `TestPostTurnOfferOldBuildAndTrialNoOffer` (old/equal `BuiltAt`,
running from trial, phase `running`, invalid timestamp → no offer), `TestEvolutionReleaseCreatesSession` (`/evolution` in release creates a new
"ARES evolution" session with primary role, clears/switches, autoTitle false, status/block; busy while a turn
runs), `TestEvolutionTrialOpensRecordedSession` (trial `/evolution` opens the recorded primary session
without new session; missing/invalid/empty id → error `tui.evolution.noSession`, current session stays),
`TestEvolutionLineMode` (line `/evolution` release creates, trial opens recorded session, missing id
prints error, no extra sessions), `TestLineTrialStartupChoice` (options/prompt/empty→Test hint; `1` accept →
`trial.Accept` + restart into production with current session; `3` rework → `trial.Rework` + restart with
evolution session; accept error printed and loop continues, no restart; rework error `"line rework boom"`
printed to stderr, no restart, loop continues), `TestLineTrialStartupNonInteractiveDoesNotConsumeInput`
(non-tty/piped stdin: prompt is skipped, test hint printed, first input line reaches the agent — 1 LLM
call and message stored, no restart request), `TestLinePostTurnTrialNotice` (line-mode one-time notice
after a turn for a new trial build), `TestLinePostTurnOfferNewBuiltAtAgain` (a newer `BuiltAt`/version
prints a second notice once each).
TUI parallel sessions (`internal/interfaces/tui/parallel_sessions_test.go`; gated fake LLM; helpers
`newParallelApp`/`newParallelPair`, `waitStartedCall`/`waitParallel`): `TestParallelTwoSessionsConcurrent`
(A and B run concurrently; switching to B leaves A running in background and idle B starts its own turn
immediately; background finish does not change active status/blocks; usage and stored messages; completed
background runtime stays in `runs`), `TestParallelStreamingDeltasBackground` (background deltas stay in A's
runtime; switching to A attaches the live stream and continues it; back-and-forth preserves; final
reply), `TestParallelBadgeAndSessionsPickerMarkers` (footer `● 1 running`; `/sessions` picker marks the
running session with a `● ` label prefix and `running` description, idle session unmarked; marker follows
the background session after a switch; badge disappears at 0; RU `● 1 в работе` / `выполняется`),
`TestParallelCancelActiveKeepsBackground` (subtests `ctrl+c`/`esc`: only active B is cancelled with the
cancel notice, background A keeps running and finishes with its reply, cancelled B has no reply),
`TestParallelCancelAllTurnsBackgroundMessage` (`cancelAllTurns` cancels background A, marks its blocks
with `tui.status.turnCancelled`, leaves active B status/blocks untouched), `TestParallelQueueDrainsInBackground`
(queued message of A starts a second background turn for A, active B untouched), `TestParallelQuitCancelsAllFullscreen`
(subtests `quit idle active`: `/quit` with an idle active session and a background turn cancels the
background LLM call and exits; `ctrl+d active and background`: Ctrl+D cancels both LLM calls and exits),
`TestParallelSessionsPickerUseAndNewWhileRunning` (picker Use and `/sessions new` during a turn switch
sessions while A keeps running in background), `TestParallelBackgroundErrorMessages` (background error
event and finish error stay in A's runtime; active B untouched, active running stays false),
`TestParallelDeletedSessionWhileRunning` (deleting background A with a queued message: the queued turn
fails `PrepareRun` into A's runtime error block, active B untouched, one LLM call),
`TestParallelDeleteActiveSessionWhileRunning` (deleting the running active session cancels it, resets to
an idle new session, the drained cancel is ignored), `TestParallelBackgroundAutoTitle` (background runtime
with `autoTitle` renames the stored session from the first message), `TestParallelBackgroundFinishNoTrialOffer`
(background finish opens no trial dialog and does not touch active blocks), `TestParallelSwitchOperationsKeepBackgroundRun`
(subtests `new`/`clone`/`fork`/`import`/`evolution`: the operation switches the session, background A
keeps running and finishes with `reply-1` in its runtime and storage), `TestParallelSessionsWhileShellRunning`
(`/sessions` picker and `/sessions <id>` work during a `!` shell command (`runQueue == nil`): the shell
keeps running in background A and finishes with its result in A's runtime and storage, active B
untouched; `/help` during the shell still shows the busy status and keeps the input),
`TestParallelCascadeDeleteStopsRuns` (deleting a parent session cascades to active and background child
sessions: their turns are cancelled, runtimes removed, current resets to a new session, both LLM calls
are cancelled and no leftover events/done remain). Adapted helpers: `fullscreen_test.go`
(`newTestFSApp` sets `runs`, `events chan sessionEvent`, `done chan sessionDone`; `awaitTurnDone` unwraps
`sd.res`) and `session_cmds_test.go` (`newSessionFSApp` likewise).
TUI agent questions (`internal/interfaces/tui/ask_user_tui_test.go`; scripted `askLLM` fake calling
`ask_user` then finishing with `answer=<tool result>`, `maxAsks` for repeated questions):
`TestAskUserActiveFlow` (question block `? Agent asks: Q: go`, status hint, footer `● 1 running` +
`? 1 waiting`; while waiting `/help`, `/session compact`, `/tree`, `/quit` show `tui.fs.busy`, keep the
input and leave the question active; `/sessions` opens the picker and preserves the question; answer
clears `qAwaiting`/`qText`/editor/status but keeps the same `answerCh` for the rest of the turn, adds a
user block, reaches `ask_user` as `"yes please"`, final assistant text contains the answer; storage has
one user message + the tool result, one task, no extra turn; question state and badges clear at finish),
`TestAskUserSecondQuestionSameTurn` (two `ask_user` calls in one turn reuse the same `answerCh`; the
second question adds another question block and shows the answer hint again; both answers `[first second]`
in the last LLM request and in storage tool results, one user message; `answerCh` cleared at turn end),
`TestAskUserLiteralAnswers` (subtests `shell literal`, `unknown slash literal`, `template literal`:
`!echo hi`, `/unknown` and a template `/note hi` are not executed/expanded and become the literal tool
result; no extra user message), `TestAskUserAnswerBypassesSteerQueue` (`queueMode=steer`: the answer does
not go to `runQueue` (`Pending()` 0/0) or `pendingQueue` and reaches `ask_user` as `"steer-answer"`),
`TestAskUserBackgroundFlow` (`/sessions <id>` while waiting keeps A's question in its runtime, active B
status/blocks untouched, footer badges `● 1 running` + `? 1 waiting`, picker `? ` marker + `waiting for
answer` on A only; switching back restores the question block/prompt; answering finishes A and clears
markers), `TestAskUserTwoWaitingSessions` (`? 2 waiting` with two waiting turns; answering B drops to
`? 1 waiting` and clears B's marker; returning to A shows the hint, answering clears the badge),
`TestAskUserCancelActiveKeepsBackground` (subtests `ctrl+c`/`esc`: only active B is cancelled with the
cancel block and empty status, its question state cleared; background A keeps waiting (`? 1 waiting`) and
is answered after switching back), `TestAskUserQuitWhileWaitingFullscreen` (`/quit` while waiting shows
the busy status "a turn is running" and keeps the question; Ctrl+D exits within the timeout with one LLM
call — no answer, no continuation), `TestAskUserRussian` (RU block
`? Агент спрашивает: …`, hint, badges `● 1 в работе` + `? 1 в ожидании`, picker `ждёт ответа`, answer
`да`), `TestAskUserLineModeNoInteractive` (line-mode run: the `no interactive user` tool error reaches
the LLM/final reply, exit 0, >= 2 LLM calls).
TUI session switcher and dialog search (`internal/interfaces/tui/session_switcher_test.go`; helpers
`switcherSession`/`linkToWorkspace`/`altS`/`ctrlF`): `TestSessionSwitcherAltSOpens` (subtests `idle and
esc`: title "Sessions — current folder", hint `tui.switcher.hint`, Alt+S inside a dialog ignored, Esc
closes; `while turn running`; `while awaiting question` keeps `qAwaiting`/`answerCh`; `raw fullscreen
input` `\x1bs` shows the dialog with the Ctrl+F hint and exits via Esc + `/quit`),
`TestSessionSwitcherOrderingAndMarkers` (waiting → running → rest, `UpdatedAt` desc within groups, `? ` +
`waiting for answer`, `● ` + `running`, `current` desc on the active session only),
`TestSessionSwitcherScopeProjectFolderFallback` (subtests `project`: shared project name (current +
matching + case-insensitive legacy name), case-insensitive project name; `folder nested and containing`:
sub/parent dirs intersect, false name prefix `root`/`rootbar` sibling excluded; `windows paths
case-insensitive` (skipped off Windows); `rt workspace fallback`: current session has no workspaces →
`rt.Workspace` fallback, only matching sessions shown (the current one is not force-included); `no roots
falls back to all` with the folder title), `TestSessionSwitcherCtrlFScopeToggle` (Ctrl+F current project ↔ all: title/hint update,
filter cleared, live markers/order, current selected, Enter switches and background A keeps running),
`TestSessionSwitcherCtrlFFallbackFirstItem` (current session absent in the new scope → first item
selected; back to all → current selected), `TestSessionSwitcherTypingFilter`,
`TestSessionSwitcherSelectWaitingAndRunning` (subtests `waiting`: question block/hint restored; `running
live runtime`: live stream attached), `TestSelectDialogCtrlFSearchMode` (Ctrl+F clears the filter, sets
the search hint `tui.dlg.hint.search`, typing filters, Ctrl+U clears, Enter selects, Esc closes),
`TestCtrlFInAppSelectDialogs` (Ctrl+F search in the `/agent` dialog selects `build`),
`TestSessionsPickerOrderingAndSuggestions` (`/sessions` picker: New session row, then waiting → running
→ recent; arg suggestions same order and `? `/`● ` markers), `TestSessionsPickerCards`
(`/sessions` 3-line cards: label `title · local time`, `Desc` empty, `Sub` = links line
(`project:`/`workspace:`/`paths:`/`task:` or `—`) + `id: <id> · <role>`, rendered as 3 consecutive rows,
filter finds the session by id, hint mentions Ctrl+E), `TestSessionsPickerCtrlEDataMenu` (Ctrl+E ignored on
the New row; Session data menu Rename…/Projects…/Workspaces…/Back; rename updates storage/`a.current` and
reopens the picker; project and workspace toggle lists `[x]`/`[ ]` update storage with statuses and
reopen; Back returns to the menu and then to the picker; works for a running session with `● `),
`TestSessionsSwitcherCardsCurrentMarker` (switcher cards: `Label` `title · time`, `Desc` empty, `Sub[1]`
`id: <id> · <role> · current` for the current session only), `TestSelectDialogMultiLineRenderAndNav`, `TestSelectDialogMultiLineFilterMatchesSub`,
`TestSelectDialogMultiLineMouseClick`, `TestSelectDialogHScroll`, `TestInfoDialogHScroll`,
`TestWrapKeepWordsAndCutCells` (`internal/interfaces/tui/dialog_cards_scroll_test.go`: multi-line select
items — height/visibleEnd/visibleCount/listRows/clamp/PgDn, highlight of all rows of the selected card,
fuzzy filter over `Sub` lines, mouse hit-testing on `Sub` rows, horizontal `←/→` scroll with step 8,
clamp to widest content, `…` edges, reset on move/filter, `←→ scroll` hint on overflow; info dialog
horizontal scroll, no splitting of long tokens, short content clamped to 0; unit tests for
`cutCells`/`wrapKeepWords`), `TestSwitcherHelpAndRussian` (EN/RU
`tui.help.keys` mention Alt+S; the minimal `tui.fs.hint` is exactly
`Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode` / RU and does not mention Alt+S; help keys dialog line includes
`Ctrl+F — search/filter in dialogs`/«Ctrl+F — поиск/фильтр в диалогах»; RU switcher hint width ≤ 67 and
EN/RU switcher bottom border rendered at width 72 keeps `Ctrl+F`/`Esc` visible; RU title «Сессии —
текущий проект», hint with «Ctrl+F — область», `текущая` desc, Ctrl+F → «Сессии — все»).
Minimal footer and subagent status line (`internal/interfaces/tui/footer_test.go`):
`TestFooterMinimalHintAndAgent` (EN/RU minimal hint, `agent: <role>` label, no old shortcuts/mode
label/`working…` in the footer, `/agent` and session switch update the label), `TestFooterSubagentStatusLine`
(`subagent_start`/`subagent_end` tracking, `subagents: worker: Fix X · explore: Аудит` row above the
footer, `bodyH` +1 when hidden, 4 entries + `+2 more`, 40-rune description cut, clear on cancel/turn end,
kept per session across switches, dialog overlay, background session list); updated
`TestSettingsMenuQueueAndTimeout` (Queue mode item description `mode: steer`), `TestFullscreenCtrlEnterTogglesQueueMode`
/`TestFullscreenQueueMode`/`TestFullscreenSteerMode`/`TestFullscreenQueueModeFromSettingsDB` (footer shows
`agent: orchestrator_smart`; the mode appears in the status after Ctrl+Enter or in the `/settings` Queue
mode item).
TUI image attachments (`internal/interfaces/tui/images_test.go`): `TestFullscreenImageAttachment` (`@img.png`
in the fullscreen TUI attaches the image — a data URL in the LLM request, a display-only `[image: img.png]`
marker in the transcript, the stored user message keeps the original text + the image; `@note.txt` stays
text; `@missing.png` and 5 image refs add an error block and start no turn; a prompt template containing
`@img.png` also attaches the image), `TestLineModeImageAttachment` (line mode: `@img.png` attaches and
prints `[image: img.png]`, `@note.txt` stays text, `@missing.png` prints `Error: failed to attach image
missing.png:` (redacted/masked) and no turn starts; markers are printed only after a successful
`PrepareRun`/`NewAgentSystem`; the marker is not persisted), `TestScanImagesResolution` (relative refs
resolve through the workspace roots — explicit workspace + session effective workspaces; absolute paths
accepted; extensions are case-insensitive; non-image refs ignored), `TestSubmitPreservesInputOnImageError`
(a failed image load in the fullscreen `submit()` keeps the editor text and input history, shows an error
block and starts no turn).
TUI session commands (`internal/interfaces/tui/session_management_test.go`):
`TestFullscreenSessionManagement` (`/session` action menu: Details, Rename (redact+200, empty error), Set
project… picker, detach `(none)`, Add workspace…, Remove workspace… over explicit workspaces, no-workspaces
message, Close no-op; `/session project`/`/session workspace` subcommands; without an active session),
`TestLineModeSessionManagement` (line `/session` details + usage and project/workspace subcommands),
`TestLineModeSessionsSwitch` (`/sessions <id>` switches only primary-capable sessions; `/sessions` and filters
print the list), `TestFullscreenSessionsEmptyArgOpensPicker`, `TestSessionsMultiWordArgIsFilter`,
`TestRemovedCommandsReservedTemplateNames` (prompt templates named after all 16 moved commands are not
loaded by `loadTemplates`; a normal template survives; in line mode every moved command prints the hint
instead of the template body), `TestRemovedCommandsMovedHints` (all 16 moved names print
`tui.cmdMoved` with their new form in both modes), `TestSessionsArgCandidates` (`/sessions <id>`
suggestions: only primary-capable sessions, label `id — title`, description; suppressed for empty
input/`--` flags/`new`/`import` prefixes),
`TestFullscreenSessionsRenameDeleteE2E` (`/sessions` → filter → action menu → Rename updates the list;
Delete confirm defaults to No (Enter does not delete), then `y` deletes while the startup session stays
active).
Scoped model lists: `internal/providers/scope_test.go` `TestInScope` (empty patterns allow all; exact and
case-insensitive model/provider matches; `*` suffix/prefix, `?` one rune and length mismatch; model-only
pattern does not match an OpenRouter path, `openrouter/*` and `openrouter/openai/*` match it, `openai/*` does
not match `openrouter/openai/gpt-4o-mini`; `deepseek*` matches model id only; one of several patterns; empty
patterns ignored), `TestFilterModels` (order preserved, fresh slice — mutating the result does not change the
input, subset, nil when nothing matches, empty patterns return all), `TestSortModelsByID` (case-insensitive
alphabetical order by ID, input order untouched, fresh slice — mutating the result does not change the
input, tie-break by the ID as-is: `GLM` before `glm`, nil/empty → len 0); `internal/config/config_test.go`
`TestParseScopedModels` (empty/only commas → empty; trim, empty items dropped, case-insensitive dedupe
keeping the first spelling, e.g. `DeepSeek*`/`deepseek*`), `TestLoadConfigScopedModels` (default/blank →
empty; `ARES_SCOPED_MODELS` parsed); `internal/app/scoped_models_test.go`
`TestRuntimeScopedModelsOverrideAndEnv` (env-only path, no env/options → empty, `Options.ScopedModels`
overrides env and is normalized: trim, case-insensitive dedupe keeping the first spelling),
`TestRuntimeScopedModelsPersistSettings` (CLI override survives `PersistSettings` even when
`ARES_SCOPED_MODELS` is updated in settings; without an override the persisted/env value applies after the
reload); `internal/cli/scoped_test.go` `TestParseModelsList` (trim, case-insensitive dedupe keeping the first
spelling; errors for empty/blank/double-or-trailing comma naming `--models`), `TestRunScopedModelsFlag`
(`--models` and `--models=` run successfully), `TestRunScopedModelsFlagErrors` (`--models ""`, `--models=`,
`a,,b`, missing value), `TestParseWebArgsScopedModels` (both forms; bad values error), `TestRPCExtraFlagsScopedModels`
(bad values error before the loop; valid `--models` accepted and exits), `TestTUIExtraFlagsScopedModelsErrors`
(`--models=`, `a,,b`, missing value); `internal/interfaces/tui/scoped_models_test.go` `TestScopedModelPicker`
(provider/model pattern keeps only that model; `deepseek/*` provider wildcard; model-only `gpt-4o*`; empty
scope unchanged; no match keeps `[current, custom]`), `TestScopedLoginModelList` (filtered model list +
`custom`; zero scoped models go straight to the input prefilled with `gpt-4o-mini`),
`TestScopedExplicitModelArgStillAllowed` (`/model openai/gpt-4o-mini` out of scope still persists
provider/base URL/model); web `TestSettingsScopedModels` (`deepseek/deepseek-v4-pro` scope leaves one model for
deepseek while other providers stay present with empty `models`; empty scope unchanged; `models.json` provider
id `secure/sec-1` filters that provider).
- Snapshots/revert/diff: `internal/snapshots/store_test.go` (first-touch dedup, invalid IDs/path traversal,
  blob regex/size/sha256 corruption, oversized `Incomplete`, read-only `List` with deep copies and ordering,
  pruning ≤ 20 keeping foreign files, parallel `Capture` under one shared `Store`); `internal/tools/builtin/linediff_test.go`
  (CRLF-equal empty diff, context/`@@ ... @@` collapse, strict `maxLines`/`maxRunes` with marker, LCS fallback
  for huge middle, giant line truncation); `internal/tools/builtin/write_snapshot_test.go` (edit/self_write/
  workspace_write first-touch pre-images, new-file `existed=false`, diff reports, snapshot fields absent,
  > 8 MiB `Incomplete`); `internal/app/revert_test.go` (files + branch revert with preserved JSONL entries and
  idempotent repeat, tampered `meta.json` outside trusted roots refused, busy turn lock refused, corrupt blob
  validated before any write, incomplete checkpoint and symlink/dir skips, forbidden `.git` path from tampered
  meta refused); `internal/agent/filediff_test.go` (file_diff event redaction, no model-history pollution,
  delegate subagents share root checkpoint, ephemeral creates no `snapshots/`); TUI
  `internal/interfaces/tui/{revert_ui_test.go,diff_render_test.go}` (session menu item, picker/confirm
  Esc/Cancel/Apply, 80×24 button visibility, `/tree` action only with checkpoint, diff coloring/collapse/
  Ctrl+O/sanitization, no rebuild from history); `internal/cli/filediff_event_test.go` (quiet text mode,
  `file_diff` JSON shape).
- Model eval / smoke gate: `internal/cli/eval_test.go` — scripted fake LLMs driving the real tools into
  per-run temp scenario folders and a real `go test` verifier (`GOPROXY=off`, `GOSUMDB=off`,
  `GOTOOLCHAIN=local`, `CGO_ENABLED=0`): good model passes, lying model fails, a model that overwrites
  `zz_verify_test.go` still fails (the verifier is written strictly after the turn), review marker/file
  integrity checks (`reviewFilesUnchanged` ignores CRLF↔LF), timeout, `--max-cost-usd` stop from real
  usage, `--json`/`--out` + snapshot equality of the user `dataDir` before/after public `Run`, flag
  validation with zero LLM calls, secret masking in the report. `internal/agent/subsem_nested_test.go` —
  nested delegation pool-starvation guard (`chain1`..`chain7` at `max_delegation_depth=8`, four branches
  depth 3) plus `TestRunExplicitRootDirSkipsUpgrade` (`RunOptions.RootDir`). `internal/trial/smoke_test.go`
  — smoke gate with a fake `runSmokeProcess`, isolated-env assertions on `Accept`, and a real compiled
  stub binary exercising `--version`/`roles --json`/`doctor --json` (incl. `null` JSON, non-zero exits,
  timeout, canceled ctx, untouched user `ARES_HOME`).
- TUI `Ctrl+F` transcript search (`internal/interfaces/tui/search_test.go` — `TestTranscriptSearch*`):
  opening the search line without touching the editor draft, case-insensitive SGR-stripped matching
  against an independent `splitAtoms` scan, `(k/N)` counter, cyclic Enter/Down/Shift+Enter/Up navigation
  with viewport visibility via `viewportLines`, `Backspace` on Cyrillic runes, `Ctrl+U`, empty result
  without scroll changes, Esc/Ctrl+C/Ctrl+D closing only the search while a turn runs (`cancelled` stays
  false, `quit` stays false), dialogs keeping their own `Ctrl+F`, reset on `switchToSession`, live
  recompute on new blocks and an actual `draw()` frame keeping the geometry.
- Background shell (`internal/selfupdate/bgproc_test.go`: `TestBgRingBuffer` — 64-byte ring wrap/huge
  write/parallel writers with a fixed `len(buf)`; `TestBgManagerLimitStopAndClose`,
  `TestBgManagerLargeOutputAndRedaction` (> 6 MB output capped to ~30 000 runes, secret masked, fast
  stop), `TestBgManagerEvictRetainedEntries`; `internal/tools/builtin/shell_bg_test.go`:
  `TestShellBackgroundStartOutputStopAndCleanup` — non-blocking start, marker in log, `stop` kills the
  process tree/group well under 5 s, idempotent stop; `TestShellBackgroundSurvivesTurnContextCancel` —
  process stays `status: running` after cancelling the turn context; `TestShellBackgroundGuardsErrorsAndExitCodes`
  — the same cwd/command guards as normal `shell_exec`, cancelled context does not start, nil manager
  errors, empty/unknown id and unknown action errors, non-zero exit code read as a normal result;
  `TestShellProcessMasksSecretAndCapsOutput`; `TestShellToolSchemasValid`; `internal/app/bg_close_test.go` —
  `TestBuildToolsUniqueNamesAndShellProcess`, `TestRuntimeCloseStopsBackgroundProcesses` (Close kills live
  processes synchronously, repeated Close is safe), `TestAgentRunDeliversBgShellsAndTools` (fake LLM:
  `shell_exec(background:true)` then `shell_process output` through a real `AgentSystem.Run`).
