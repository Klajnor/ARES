# Changelog / История изменений

Формат: новые записи сверху. Каждая запись — на русском и английском. /
Newest entries first. Every entry is bilingual RU + EN.

## 2026-12-31 — pi-style база промптов, блок эволюции только для репозитория ARES, правила эффективности

### Русский
- **Промпты ролей** (`internal/roles/prompts.go`): все встроенные роли получили общую pi-style базу помощника-программиста (`assistantRules`: преамбула «Ты — умный помощник-программист внутри ARES (АРЭС), coding agent harness…», чтение перед правкой, минимальное полное изменение в стиле кода, безопасность/секреты, path-guards, workspace vs корень АРЭС, grep/glob вместо shell-поиска, knowledge-тулы, integrations_list, usage_stats, «Отвечай кратко», «при работе с файлами явно показывай пути», вопрос пользователю при неоднозначности) + краткий блок роли (`assistantBase`/`roleSection`: orchestrator_smart, orchestrator, build, plan, worker, reviewer, worker-very-smart, explore) + контекст АРЭС; прежняя always-on идентичность «Ты — orchestrator…»/«Ты — worker, исполнитель…» заменена. Workflow-требования сохранены (делегирование worker/reviewer, ≤2 раундов → worker-very-smart → возврат с файлом/строкой, task_set_status, приёмка reviewer, read-only plan/reviewer/explore, наборы тулов не менялись).
- **Блок эволюции** (`evolutionBlock`): инструкции по самоэволюции (пересборка ~/.ares/src и Go SDK ~/.ares/go, `evolution_setup` с согласием, ветка эволюции `self_branch`, `self_write`/`edit` → `self_checks` → `self_commit`, `self_reset` только в ветке эволюции, `self_push` → `self_merge` после приёмки reviewer и согласия, docs/changelog/readme/AGENTS, `integrations/`, `self_trial`, кто создаёт ветки/пушит, фрейминг «эволюция — дополнительный режим») вынесены из always-on правил в отдельный блок и добавляются только при `PromptOptions.Evolution`. `AgentSystem.Run` передаёт `Evolution: config.IsRepoDir(ctxSnap.RootDir)`; `evolutionPromptLine` вне репозитория ARES возвращает `""` без вызова `evolve.Check` и без строки пересборки; TUI `effectiveSystemPrompt` передаёт тот же флаг. При `Evolution=false` эволюционных инструкций в промпте нет.
- **Эффективность по ревью сессий** (RU+EN в ролях): reviewer — синхронный `shell_exec` с большим `timeout_ms` (420000–600000) вместо background + `Start-Sleep`, точечные тесты затронутых пакетов, полный `go test ./...` максимум один раз и только при нужде, чисто docs/changelog правки принимаются без нового полного раунда; worker/worker-very-smart — `self_checks` один раз в конце, точечные `go test` в процессе, все правки docs/changelog/readme в том же поручении, один коммит после зелёных проверок; orchestrator/orchestrator_smart — без рутинных git status/log/diff, без `usage_stats`/`self_checks`/knowledge-записей на каждом шаге, поручение worker одним куском, docs-only остатки правятся самим без нового цикла reviewer, без переспрашивания по мелочам; общее — не повторять идентичные вызовы и не перечитывать файл без нужды.
- **Исправления по ревью**: общая база формулирует write/knowledge/integrations/usage-инструкции условно (`self_write`/`workspace_write`, knowledge-тулы, `integrations_list`, `usage_stats` — «если доступны роли»; у `explore` нет integration/knowledge тулов); у worker/worker-very-smart/build в always-on строке про `self_reset` возвращена оговорка «только в ветке эволюции, никогда в main/master»; в EN-базе добавлено «Reply in the user's language (default: English)»; в `docs/en/architecture.md` абзац о промптах переписан под фактическую структуру (`assistantRules`/`assistantBase`/`roleSection`/`evolutionBlock`, гейтинг Evolution, эффективность оркестраторов, build-эволюция только при repo-RootDir).
- **Тесты и документация**: обновлены `internal/roles/agents_config_test.go`, `internal/agent/agent_test.go`, `internal/interfaces/tui/system_prompt_test.go`, `internal/interfaces/tui/agent_command_test.go`; новые `internal/roles/prompts_evolution_test.go` (pi-style база, гейтинг Evolution для всех ролей и custom-промпта, правила эффективности) и `internal/agent/prompt_evolution_test.go` (промпт и строка пересборки только в repo-RootDir); обновлены `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `docs/en|ru/tui.md`, `docs/en|ru/evolution.md`, `AGENTS.md`.

### English
- **Role prompts** (`internal/roles/prompts.go`): every built-in role now shares a pi-style coding-assistant base (`assistantRules`: "You are a coding assistant running inside ARES, a coding agent harness…" preamble, read before edit, minimal complete change in code style, safety/secrets, path guards, workspace vs ARES root, grep/glob instead of shell search, knowledge tools, integrations_list, usage_stats, "Be concise in your responses", "Show file paths clearly when working with files", ask the user when ambiguous) + a concise role block (`assistantBase`/`roleSection`: orchestrator_smart, orchestrator, build, plan, worker, reviewer, worker-very-smart, explore) + ARES context; the old always-on "You are orchestrator…"/"You are worker, the executor…" identity is replaced. Workflow requirements are preserved (worker/reviewer delegation, ≤2 rounds → worker-very-smart → report with file/line, task_set_status, reviewer acceptance, read-only plan/reviewer/explore, tool sets unchanged).
- **Evolution block** (`evolutionBlock`): self-evolution instructions (rebuild sources ~/.ares/src and Go SDK ~/.ares/go, `evolution_setup` with consent, `self_branch` evolution branch, `self_write`/`edit` → `self_checks` → `self_commit`, `self_reset` only on the evolution branch, `self_push` → `self_merge` after reviewer acceptance and consent, docs/changelog/readme/AGENTS, `integrations/`, `self_trial`, who creates branches/pushes, "evolution is an extra mode" framing) moved out of always-on rules into a separate block added only when `PromptOptions.Evolution` is set. `AgentSystem.Run` passes `Evolution: config.IsRepoDir(ctxSnap.RootDir)`; `evolutionPromptLine` returns `""` outside an ARES repository without calling `evolve.Check` or emitting the Rebuild line; TUI `effectiveSystemPrompt` passes the same flag. With `Evolution=false` the prompt has no evolution instructions.
- **Session-review efficiency rules** (RU+EN in role blocks): reviewer — synchronous `shell_exec` with a large `timeout_ms` (420000–600000) instead of background + `Start-Sleep`, targeted tests of the affected packages, full `go test ./...` at most once and only when needed, pure docs/changelog edits accepted without a new full round; worker/worker-very-smart — `self_checks` once at the end, targeted `go test` while working, all docs/changelog/readme edits in the same assignment, one commit after green checks; orchestrator/orchestrator_smart — no routine git status/log/diff, no `usage_stats`/`self_checks`/knowledge writes on every step, one complete worker assignment, docs-only leftovers fixed by the orchestrator itself without a new reviewer cycle, no trifle questions; general — do not repeat identical calls or re-read the same file without need.
- **Review fixes**: the shared base now states write/knowledge/integrations/usage instructions conditionally (`self_write`/`workspace_write`, knowledge tools, `integrations_list`, `usage_stats` — "when available to the role"; `explore` gets no integration/knowledge tools); worker/worker-very-smart/build keep the always-on `self_reset` caveat "evolution branch only, never in main/master"; the EN base adds "Reply in the user's language (default: English)"; the `docs/en/architecture.md` prompts paragraph is rewritten to the actual structure (`assistantRules`/`assistantBase`/`roleSection`/`evolutionBlock`, Evolution gating, orchestrator efficiency, build evolution only for a repo RootDir).
- **Tests and docs**: updated `internal/roles/agents_config_test.go`, `internal/agent/agent_test.go`, `internal/interfaces/tui/system_prompt_test.go`, `internal/interfaces/tui/agent_command_test.go`; new `internal/roles/prompts_evolution_test.go` (pi-style base, Evolution gating for all roles and custom prompts, efficiency rules) and `internal/agent/prompt_evolution_test.go` (prompt and Rebuild line only in a repo RootDir); updated `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `docs/en|ru/tui.md`, `docs/en|ru/evolution.md`, `AGENTS.md`.

---

## 2026-12-31 — эхо `reasoning_content` для DeepSeek thinking mode (фикс HTTP 400)
## 2026-12-31 — `reasoning_content` echo for DeepSeek thinking mode (HTTP 400 fix)

### Русский
- **Исправление**: DeepSeek (OpenAI-совместимый API, thinking mode) отвечал `HTTP 400: The reasoning_content in the thinking mode must be passed back to the API`, когда assistant-сообщения (особенно с tool_calls после обрезки по длине ответа) отправлялись обратно без поля `reasoning_content`. Теперь `llm.Message` хранит сырой `ReasoningContent` (парсится из ответов `choices[0].message.reasoning_content` и SSE `delta.reasoning_content` — накапливается, пользователю как дельты не показывается), сохраняется в истории сессии (session JSONL, `omitempty`; маскируется `security.Redact`, как контент) и эхом возвращается в запрос.
- **Эхо в запросе** (`llm.Client.EchoReasoningContent`): каждый assistant-сообщение несёт `reasoning_content` — сохранённый текст или `""` (DeepSeek не должен отвечать 400); у не-assistant ролей поле отсутствует. По умолчанию выключено — поле в запрос к OpenAI-совместимому API вообще не добавляется (обратная совместимость). Включение: авто-детект (провайдер роли не anthropic + host base URL содержит `api.deepseek.com`) либо принудительно через provider-level опцию `reasoningContentEcho` (`true`/`false`) в `models.json`; значение прокидывается `ResolveModelRuntimeSettings.ReasoningContentEcho` → `buildLLM`. Anthropic-ветки не тронуты. Это устраняет 400 и на пути recovery «length с tool_calls» (`loop.go`): усечённый assistant-ответ с partial tool_calls и reasoning_content теперь уносит reasoning в историю, и следующий запрос проходит.

### English
- **Fix**: DeepSeek (OpenAI-compatible API, thinking mode) answered `HTTP 400: The reasoning_content in the thinking mode must be passed back to the API` when assistant messages (especially tool-call ones after a length-truncated answer) were sent back without `reasoning_content`. Now `llm.Message` keeps the raw `ReasoningContent` (parsed from `choices[0].message.reasoning_content` and SSE `delta.reasoning_content` — accumulated, never streamed to the user as deltas), is persisted in the session history (session JSONL, `omitempty`; redacted via `security.Redact` like content) and echoed back into the request.
- **Request echo** (`llm.Client.EchoReasoningContent`): every assistant message carries `reasoning_content` — the stored text or `""` (DeepSeek must not answer 400); non-assistant roles omit the field. Off by default — the field is never added to OpenAI-compatible requests (backward compatible). Enabled: automatic detection (role provider is not anthropic + base URL host contains `api.deepseek.com`) or forced via the provider-level `reasoningContentEcho` (`true`/`false`) option in `models.json`; plumbed through `ResolveModelRuntimeSettings.ReasoningContentEcho` → `buildLLM`. Anthropic paths are untouched. This also fixes the 400 on the "length with tool calls" recovery path (`loop.go`): the truncated assistant answer with partial tool calls and reasoning_content now keeps the reasoning in history and the next request passes.

---

## 2026-12-31 — ядро системы плагинов ARES (JSON-RPC 2.0 поверх stdio)
## 2026-12-31 — ARES plugin system core (JSON-RPC 2.0 over stdio)

### Русский
- **Пакет `internal/plugins`** (stdlib, без cgo/DLL/сторонних зависимостей): плагины — отдельные исполняемые файлы в `<settingsDir>/plugins/<plugin-id>/` с манифестом `plugin.json` (`name`, `description`, `version`, `command` — обязательный относительный путь внутри каталога плагина, абсолютные пути и `..` запрещены, `args`, `env` — поверх унаследованного окружения, секретные имена `API_KEY`/`TOKEN`/`SECRET`/`PASSWORD` → `security.RegisterSecret`, `timeout_ms` по умолчанию 60000, диапазон 1000..600000, `enabled` по умолчанию true). Id — имя каталога `^[a-z0-9][a-z0-9_-]{0,63}$`; symlink/junction-каталоги и `enabled:false` пропускаются молча; предупреждения `plugin <id>: ...` (redacted) для отсутствующего/битого манифеста, пустой команды, отсутствующей команды и т.п. Обнаружение детерминировано по id.
- **Протокол** (`client.go`/`plugins.go`): построчный JSON-RPC 2.0 по stdin/stdout (одно сообщение на строку, UTF-8, до 4 MiB/строка), stderr не парсится (буфер 4 KiB, redacted, обрезка до 500 рун). Запросы АРЭС: `initialize` (опционально, метаданные перекрывают манифест), `tools/list` (обязателен; массив или `{"tools":[...]}`; ≤100 тулов; невалидная схема → `{"type":"object","properties":{}}`), `tools/call` (`{content string, isError bool}`, таймаут `timeout_ms` → ошибка с `context.DeadlineExceeded`, отмена сохраняет `errors.Is(err, context.Canceled)`), `prompt` (опционально; redacted, ≤4000 рун), уведомление `shutdown` при остановке (затем закрытие stdin, 1 с на выход, kill). `initialize`/`prompt` ждутся с общим бюджетом `optionalTimeout` (~1 с), ошибка `-32601` принимается без задержки. Запросы плагин→АРЭС получают `-32601`, уведомления игнорируются. `Manager` (`ConnectAll`, `Tools`, `Prompts`, `Warnings`, `Info`, идемпотентный `Close`): тулы `plugin_<id>_<tool>` (санитизация `[A-Za-z0-9_-]`, ≤64, суффикс `_<sha1[:6]>` при обрезке/коллизии), вывод redacted и обрезан до 30 000 рун, `isError` → ошибка тула, режим parallel.
- **Интеграция**: `app.Options.DisablePlugins`, `Runtime.Plugins`, предупреждения через i18n `plugin.warn.plugin` (`Plugin: %s`), промпты плагинов в `extraPrompts` после промптов интеграций; `roles.ToolsForRole` никогда не отдаёт `plugin_*` роли `explore`, строгий `agents.json` `tools` поддерживает `plugin_*` и `plugin_<prefix>*` (`matchesStrictExternalTool`), валидация терпит неизвестные `plugin_*`; `skills.Discover` сканирует `<settingsDir>/plugins/<id>/skills/**/SKILL.md` (источник `plugin`, приоритет user → plugin → project); `--tools` принимает `plugin_*`; `ares eval` — `DisablePlugins: true` + фильтр `plugin_*`; plugin-тулы не в parallel-safe allowlist.
- **CLI**: `ares plugins [list] [--json]` (`internal/cli/plugins.go`) — список плагинов (id, имя, версия, описание, `plugin_*`-тулы, флаг промпта) и предупреждений; коды выхода 0/1. Новые i18n-ключи `plugin.warn.plugin`, `plugins.usage/empty/header/tools/prompt/warnings` (en/ru паритет), строка в `cli.help`.
- **Тесты и документация**: `internal/plugins/plugins_test.go`, `internal/app/plugins_test.go`, `internal/roles/plugins_test.go`, `internal/skills/skills_test.go`, `internal/cli/plugins_test.go`, `internal/cli/eval_plugin_isolation_test.go`, обновлён `internal/cli/eval_isolation_test.go`; новые `docs/en|ru/plugins.md`; обновлены `docs/README.md`, `docs/en|ru/config.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

### English
- **`internal/plugins` package** (stdlib only, no cgo/DLL/third-party deps): plugins are separate executables in `<settingsDir>/plugins/<plugin-id>/` with a `plugin.json` manifest (`name`, `description`, `version`, `command` — required path relative to the plugin dir, absolute paths and `..` rejected, `args`, `env` appended to the inherited environment, secret-named values `API_KEY`/`TOKEN`/`SECRET`/`PASSWORD` → `security.RegisterSecret`, `timeout_ms` default 60000, range 1000..600000, `enabled` default true). Id is the directory name matching `^[a-z0-9][a-z0-9_-]{0,63}$`; symlink/junction dirs and `enabled:false` are skipped silently; redacted warnings `plugin <id>: ...` for a missing/broken manifest, empty command, missing command, etc. Discovery order is deterministic by id.
- **Protocol** (`client.go`/`plugins.go`): newline-delimited JSON-RPC 2.0 over stdin/stdout (one message per line, UTF-8, up to 4 MiB/line), stderr is not parsed (4 KiB buffer, redacted, cut to 500 runes). ARES requests: `initialize` (optional, metadata overrides the manifest), `tools/list` (required; an array or `{"tools":[...]}`; ≤100 tools; invalid schema → `{"type":"object","properties":{}}`), `tools/call` (`{content string, isError bool}`, `timeout_ms` timeout → error wrapping `context.DeadlineExceeded`, cancel wraps `context.Canceled`), `prompt` (optional; redacted, ≤4000 runes), `shutdown` notification on stop (then stdin close, 1 s grace, kill). `initialize`/`prompt` share the `optionalTimeout` budget (~1 s) and `-32601` is accepted without delay. Plugin→ARES requests get `-32601`, notifications are ignored. `Manager` (`ConnectAll`, `Tools`, `Prompts`, `Warnings`, `Info`, idempotent `Close`): tools `plugin_<id>_<tool>` (sanitize `[A-Za-z0-9_-]`, ≤64, `_<sha1[:6]>` suffix on truncation/collision), output redacted and cut to 30 000 runes, `isError` → tool error, parallel mode.
- **Integration**: `app.Options.DisablePlugins`, `Runtime.Plugins`, warnings via i18n `plugin.warn.plugin` (`Plugin: %s`), plugin prompts appended to `extraPrompts` after integration prompts; `roles.ToolsForRole` never gives `plugin_*` to `explore`, strict `agents.json` `tools` supports `plugin_*` and `plugin_<prefix>*` (`matchesStrictExternalTool`), validation tolerates unknown `plugin_*`; `skills.Discover` scans `<settingsDir>/plugins/<id>/skills/**/SKILL.md` (source `plugin`, priority user → plugin → project); `--tools` accepts `plugin_*`; `ares eval` uses `DisablePlugins: true` + a `plugin_*` filter; plugin tools are not in the parallel-safe allowlist.
- **CLI**: `ares plugins [list] [--json]` (`internal/cli/plugins.go`) — plugin list (id, name, version, description, `plugin_*` tools, prompt flag) and warnings; exit codes 0/1. New i18n keys `plugin.warn.plugin`, `plugins.usage/empty/header/tools/prompt/warnings` (en/ru parity), a `cli.help` line.
- **Tests and docs**: `internal/plugins/plugins_test.go`, `internal/app/plugins_test.go`, `internal/roles/plugins_test.go`, `internal/skills/skills_test.go`, `internal/cli/plugins_test.go`, `internal/cli/eval_plugin_isolation_test.go`, updated `internal/cli/eval_isolation_test.go`; new `docs/en|ru/plugins.md`; updated `docs/README.md`, `docs/en|ru/config.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-30 — git-синхронизация хранилища знаний (vault = каталог знаний АРЭС)
## 2026-12-30 — git sync of the knowledge vault (vault = ARES knowledge directory)

### Русский
- **Движок синхронизации** (`internal/knowledge/sync.go`): git-синхронизация каталога знаний (`ARES_KNOWLEDGE_DIR`) с удалённым репозиторием — обычно приватным GitHub-репозиторием по HTTPS-токену. Новые env-ключи: `ARES_KNOWLEDGE_SYNC_REMOTE` (`owner/repo` → `https://github.com/owner/repo.git`, git URL или локальный путь; иначе `git remote origin`), `ARES_KNOWLEDGE_SYNC_BRANCH` (по умолчанию текущая ветка vault или `main`), `ARES_KNOWLEDGE_SYNC_TOKEN` (секрет: регистрируется `security.RegisterSecret`, маскируется везде, подставляется только в памяти для HTTPS `github.com` — `https://x-access-token:<token>@…`, `-c credential.helper=` отключает helper'ы, `git remote add/set-url` не вызывается, `.git/FETCH_HEAD` удаляется; в `.git/config`, логи, ошибки, конфиг не пишется). API: `SyncOptions`/`SyncOptionsFromEnv`, `NewSyncer`, `Syncer.Status` (офлайн, без блокировок и сети: репозиторий/ветка/маскированный remote/наличие токена, незакоммиченные изменения без `locks/`, ahead/behind по последнему fetch), `Pull` (fetch + rebase; локальные правки прячутся в autostash и возвращаются; конфликт rebase → abort, локальные коммиты и файлы сохранены, дерево чистое; конфликт возврата stash → запись остаётся в `git stash`), `Push`/`Sync` (`git init` при необходимости, `.gitignore` создаётся только при отсутствии, `locks/` не коммитится, коммит `knowledge: sync <UTC RFC3339>` с фолбэком идентичности `ARES <ares@localhost>`, push без force/`-u`, remote-tracking `update-ref`), `FormatSyncState`/`FormatSyncResult`. Все git-вызовы — без shell (`selfupdate.RunProcessEnv`, таймаут 60 с, `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`, `LC_ALL=C`), блокировки каталога как у `Store.Write` (процессный мьютекс + `locks/knowledge.lock`), ошибки санитизируются (токен + `security.MaskURLSecrets`). Новые i18n-ключи `knowledge.sync.*`/`knowledge.usage` (en/ru паритет).
- **Тул `knowledge_sync`** (`internal/tools/builtin/knowledge.go`, sequential; `status`/`pull`/`push`/`sync`): доступен ролям с набором чтения знаний (worker/worker-very-smart/reviewer/orchestrator/build/plan), `explore` — нет; read-only ролям разрешён только `status`; в parallel-safe allowlist не входит; `ares eval` исключает `knowledge_sync`.
- **CLI `ares knowledge status|pull|push|sync`** (`internal/cli/knowledge.go`; `status --json`): коды выхода 0/1; ошибки маскируются.
- **TUI**: `/settings` теперь 15 пунктов — добавлен «Синхронизация знаний» (краткая офлайн-сводка состояния в описании; подменю «Статус» (info-диалог), Pull/Push/Sync (фоном, модальный диалог «Отмена», результат в info-диалоге, ошибка в транскрипт), «Назад»; поздние результаты отменённой операции игнорируются). Встроенных slash-команд по-прежнему 14.
- **Исправления по ревью** (`internal/knowledge/sync.go`, `store.go`, TUI): восстановительные/диагностические git-вызовы (`rebase --abort`, `status`, возврат stash при ошибке) идут отдельным неотменяемым контекстом (30 с), поэтому отмена Pull не теряет локальные правки и не оставляет незавершённый rebase; ошибка возврата stash дописывается сообщением `knowledge.sync.error.stashKept`, отменённый rebase возвращает ошибку контекста; незавершённый конфликт (`git ls-files -u`, unmerged) блокирует `pull`/`push`/`sync` ошибкой `knowledge.sync.error.unmerged` (маркеры конфликта не коммитятся); на свежем vault без коммитов `push`/`sync` сначала получают удалённую ветку, затем создают `.gitignore` (только при отсутствии) и коммитят — без add/add-конфликта; `pull` вызывает `ensureLocksIgnored` до stash; сообщение таймаута без длительности (`knowledge.sync.error.timeout`); локализованы ошибки блокировки (`knowledge.error.lockTimeout`/`knowledge.error.lock`); TUI при отмене синхронизации ставит статус «Синхронизация знаний отменена» (`tui.knowledgeSync.canceledStatus`).
- **Тесты и документация**: `internal/knowledge/sync_test.go`, `internal/tools/builtin/knowledge_sync_test.go`, `internal/cli/knowledge_test.go`, `internal/interfaces/tui/knowledge_sync_test.go`; обновлены `docs/en|ru/config.md`, `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`, `.env.example`.

### English
- **Sync engine** (`internal/knowledge/sync.go`): git sync of the knowledge directory (`ARES_KNOWLEDGE_DIR`) with a remote repository — typically a private GitHub repo over HTTPS token. New env keys: `ARES_KNOWLEDGE_SYNC_REMOTE` (`owner/repo` → `https://github.com/owner/repo.git`, git URL or local path; otherwise `git remote origin`), `ARES_KNOWLEDGE_SYNC_BRANCH` (default: current vault branch or `main`), `ARES_KNOWLEDGE_SYNC_TOKEN` (secret: registered with `security.RegisterSecret`, masked everywhere, injected only in memory for HTTPS `github.com` — `https://x-access-token:<token>@…`, `-c credential.helper=` disables helpers, `git remote add/set-url` is never called, `.git/FETCH_HEAD` is removed; never written to `.git/config`, logs, errors or config). API: `SyncOptions`/`SyncOptionsFromEnv`, `NewSyncer`, `Syncer.Status` (offline, lock-free, no network: repository/branch/masked remote/token presence, uncommitted changes excluding `locks/`, ahead/behind from the last fetch), `Pull` (fetch + rebase; local changes are autostashed and restored; rebase conflict → abort, local commits and files preserved, clean tree; stash pop conflict → the entry stays in `git stash`), `Push`/`Sync` (`git init` when needed, `.gitignore` created only when absent and never overwritten, `locks/` is not committed, commit `knowledge: sync <UTC RFC3339>` with identity fallback `ARES <ares@localhost>`, push without force/`-u`, remote-tracking `update-ref`), `FormatSyncState`/`FormatSyncResult`. All git calls run without a shell (`selfupdate.RunProcessEnv`, 60 s timeout, `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`, `LC_ALL=C`), directory locks match `Store.Write` (process mutex + `locks/knowledge.lock`), all error text is sanitized (token + `security.MaskURLSecrets`). New i18n keys `knowledge.sync.*`/`knowledge.usage` (en/ru parity).
- **`knowledge_sync` tool** (`internal/tools/builtin/knowledge.go`, sequential; `status`/`pull`/`push`/`sync`): available to roles with the knowledge read set (worker/worker-very-smart/reviewer/orchestrator/build/plan), not `explore`; read-only roles may only use `status`; not in the parallel-safe allowlist; `ares eval` excludes `knowledge_sync`.
- **CLI `ares knowledge status|pull|push|sync`** (`internal/cli/knowledge.go`; `status --json`): exit codes 0/1; errors are masked.
- **TUI**: `/settings` now has 15 items — "Knowledge sync" added (short offline state summary in the description; submenu Status (info dialog), Pull/Push/Sync (background, modal "Cancel" dialog, result in an info dialog, errors as an error block), Back; late results of a canceled operation are ignored). The built-in command count stays 14.
- **Review fixes** (`internal/knowledge/sync.go`, `store.go`, TUI): recovery/diagnostic git calls (`rebase --abort`, `status`, stash pop on the error path) use a separate non-canceled context (30 s), so a canceled Pull never loses local changes and leaves no rebase in progress; a failed restore pop appends `knowledge.sync.error.stashKept`, a canceled rebase returns the context error; an unresolved conflict (`git ls-files -u`, unmerged index) blocks `pull`/`push`/`sync` with `knowledge.sync.error.unmerged` (conflict markers are never committed); on a fresh vault without commits `push`/`sync` fetches the remote branch first, then creates `.gitignore` only when absent and commits — no add/add conflict; `pull` calls `ensureLocksIgnored` before stashing; the timeout message carries no duration (`knowledge.sync.error.timeout`); lock errors are localized (`knowledge.error.lockTimeout`/`knowledge.error.lock`); TUI cancel sets the status line to `Knowledge sync canceled` (`tui.knowledgeSync.canceledStatus`).
- **Tests and docs**: `internal/knowledge/sync_test.go`, `internal/tools/builtin/knowledge_sync_test.go`, `internal/cli/knowledge_test.go`, `internal/interfaces/tui/knowledge_sync_test.go`; updated `docs/en|ru/config.md`, `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`, `.env.example`.

---

## 2026-12-30 — модели в списках моделей TUI отсортированы по алфавиту (без учёта регистра)
## 2026-12-30 — models in TUI model lists sorted alphabetically (case-insensitive)

### Русский
- **Сортировка моделей по алфавиту во всех пикерах TUI** (`internal/providers/providers.go`, `internal/interfaces/tui`): новый хелпер `providers.SortModelsByID(models []ModelInfo) []ModelInfo` возвращает копию среза, отсортированную по алфавиту без учёта регистра по ID модели (при равенстве без учёта регистра — по ID как есть); исходный порядок каталога пресета / `models.json` и `presets_extra.json` не меняется, `providers.FilterModels` по-прежнему сохраняет порядок. Хелпер применён во всех списках/пикерах моделей: `/model` (`openModelPicker`), «Default model» в `/settings` (`openDefaultModelPicker`), пикер модели агента (`agentModelPickerItems`, `Model and effort…`), пикер добавления Fallback-модели (`openFallbackModelPicker`), «Use in current session» / «Использовать в текущей сессии» (`useProviderInSession`), экран «Модели» (видимость моделей провайдера, `openProviderModelsVisibility`), шаг выбора модели Connect (`openConnectModelStep`) и пикер модели пробы провайдера (`openProviderProbeModelPicker` — default-модель остаётся первой, остальные по алфавиту). Порядок провайдеров/групп (подключённые первыми, «По умолчанию (наследовать)», «своя модель…», `current`) и служебные пункты (refresh/hide_all/show_all/back) не изменились.
- **Тесты и документация**: `TestSortModelsByID` (`internal/providers/scope_test.go`), `TestModelListsSortedAlphabetically` и `TestModelListsSortedCaseInsensitiveWithPreset` (`internal/interfaces/tui/models_sort_test.go`); обновлены `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Alphabetical model sorting in all TUI model pickers** (`internal/providers/providers.go`, `internal/interfaces/tui`): new helper `providers.SortModelsByID(models []ModelInfo) []ModelInfo` returns a copy of the slice sorted alphabetically by model ID, case-insensitive (tie-break by the ID as-is); the preset catalog / `models.json` / `presets_extra.json` order stays unchanged and `providers.FilterModels` still preserves order. The helper is applied to every model list/picker: `/model` (`openModelPicker`), `/settings` "Default model" (`openDefaultModelPicker`), the agent model picker (`agentModelPickerItems`, `Model and effort…`), the Fallback add-model picker (`openFallbackModelPicker`), "Use in current session" (`useProviderInSession`), the provider "Models" visibility screen (`openProviderModelsVisibility`), the Connect model step (`openConnectModelStep`) and the provider probe model picker (`openProviderProbeModelPicker` — the default model stays first, the rest sorted). The provider/group order (connected first, `Default (inherit)`, `custom…`, `current`) and the service rows (refresh/hide_all/show_all/back) keep their places.
- **Tests and docs**: `TestSortModelsByID` (`internal/providers/scope_test.go`), `TestModelListsSortedAlphabetically` and `TestModelListsSortedCaseInsensitiveWithPreset` (`internal/interfaces/tui/models_sort_test.go`); updated `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — TUI: краткий футер (3 подсказки + выбранный агент), статусная строка работающих субагентов
## 2026-12-30 — TUI: minimal footer (3 hints + selected agent), running subagents status line

### Русский
- **Краткий футер полноэкранного TUI** (`internal/interfaces/tui/app.go`, `footerLine`): подсказка по клавишам сокращена до `Enter отправить · Shift+Enter новая строка · Ctrl+Enter очередь/steer` (EN `Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode`); остальные хоткеи остаются в справке F1/`/help` (`tui.help.keys`) и документации. Убрана постоянная метка режима queue/steer из футера и ключ `tui.fs.hintRunning`: при переключении Ctrl+Enter новый режим показывается в статусе футера (`mode: steer`/`mode: queue`), а пункт «Режим очереди» в `/settings` по-прежнему показывает текущий режим в описании. В футере добавлен выбранный агент сессии (`агент: <имя>`, EN `agent: <name>`; `footerAgentName` = `currentSessionRole`), обновляется при `/agent` и смене сессии. Новые ключи i18n `tui.fs.agent`, `tui.fs.subagents`, `tui.fs.subagentsMore` (EN/RU паритет).
- **Статусная строка работающих субагентов** (`internal/interfaces/tui/parallel.go`, `app.go`): отдельная строка над футером `субагенты: worker: <задача> · explore: <задача>` (EN `subagents: …`), не больше 4 позиций, далее `ещё +N` (EN `+N more`), описание режется до 40 рун; строится по событиям `subagent_start`/`subagent_end` (`trackSubagentEvent`, ключ — id дочерней сессии), хранится в `fsApp.subagents` / `sessionRuntime.subagents` (фоновая сессия держит свой список и показывает его при возврате), очищается при отмене/завершении хода и старте нового хода; при отсутствии субагентов строка не показывается, кадр не меняется (без строки субагентов — бит-в-бит прежняя раскладка). Строка учитывается в геометрии: `SetMaxRows(clamp(h−6−ctxH−subH, 1, 6))`, `popupLines(..., ctxH+subH)`, `bodyH = h−1−popup−ed−ctxH−subH−1`.
- **Тесты и документация**: новые `TestFooterMinimalHintAndAgent`, `TestFooterSubagentStatusLine` (`internal/interfaces/tui/footer_test.go`); обновлены `TestSwitcherHelpAndRussian`, `TestSettingsMenuQueueAndTimeout`, `TestFullscreenCtrlEnterTogglesQueueMode`, `TestFullscreenQueueMode`, `TestFullscreenSteerMode`, `TestFullscreenQueueModeFromSettingsDB`, `waitIdleAfterCancel`; обновлены `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Minimal fullscreen TUI footer** (`internal/interfaces/tui/app.go`, `footerLine`): the key hint is reduced to `Enter send · Shift+Enter newline · Ctrl+Enter queue/steer mode` (RU `Enter отправить · Shift+Enter новая строка · Ctrl+Enter очередь/steer`); the remaining shortcuts stay in F1/`/help` (`tui.help.keys`) and the docs. The permanent queue/steer mode label was removed from the footer and the `tui.fs.hintRunning` key was deleted: Ctrl+Enter shows the new mode in the footer status (`mode: steer`/`mode: queue`), while the `/settings` "Queue mode" item still shows the current mode in its description. The footer now shows the selected agent (`agent: <name>`, RU `агент: <имя>`; `footerAgentName` = `currentSessionRole`), updated on `/agent` and session switches. New i18n keys `tui.fs.agent`, `tui.fs.subagents`, `tui.fs.subagentsMore` (EN/RU parity).
- **Running subagents status line** (`internal/interfaces/tui/parallel.go`, `app.go`): a separate row above the footer `subagents: worker: <task> · explore: <task>` (RU `субагенты: …`), at most 4 entries then `+N more` (RU `ещё +N`), each description cut to 40 runes; driven by the `subagent_start`/`subagent_end` events (`trackSubagentEvent`, key = child session id), kept in `fsApp.subagents` / `sessionRuntime.subagents` (a background session keeps its own list and shows it when switched back to), cleared on cancel/turn end and on a new turn start; hidden when there are no subagents and the frame stays the same (bit-identical layout without the row). The row is accounted for in the geometry: `SetMaxRows(clamp(h−6−ctxH−subH, 1, 6))`, `popupLines(..., ctxH+subH)`, `bodyH = h−1−popup−ed−ctxH−subH−1`.
- **Tests and docs**: new `TestFooterMinimalHintAndAgent`, `TestFooterSubagentStatusLine` (`internal/interfaces/tui/footer_test.go`); updated `TestSwitcherHelpAndRussian`, `TestSettingsMenuQueueAndTimeout`, `TestFullscreenCtrlEnterTogglesQueueMode`, `TestFullscreenQueueMode`, `TestFullscreenSteerMode`, `TestFullscreenQueueModeFromSettingsDB`, `waitIdleAfterCancel`; updated `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — минификация readme.md: только базовое описание проекта, возможностей, быстрый старт и ссылки на docs
## 2026-12-30 — readme.md minified: only the basic project/feature overview, quick start and docs links

### Русский
- **`readme.md` сокращён с 652 строк (76 183 байта) до 135 строк (10 703 байта)**: оставлены описание АРЭС (что это и на чём основано), краткий список возможностей, минимальный быстрый старт (`go build/vet/test`, `ares setup`, TUI, `ares web`, `ares run`, `ares doctor`, `scripts/build.ps1`), ссылки на документацию и лицензия/кредиты (MIT, Pi/OpenCode) — двуязычно (RU + EN, паритет разделов). Убраны длинные таблицы команд, список переменных окружения, описание внутренностей и подробные перечни: всё это уже есть в `docs/` (команды и quick start — `docs/en|ru/cli-rpc.md`, все `ARES_*`-переменные — `docs/en|ru/config.md`, TUI — `docs/en|ru/tui.md`, сессии и снапшоты — `docs/en|ru/sessions.md`, самообновление/eval/trial — `docs/en|ru/evolution.md`).
- **Перенесено в docs то, чего там не было**: раздел «Происхождение: Pi и OpenCode» (что взято и переписано из Pi, что вдохновлено OpenCode, что не портировано, что собственное) добавлен в конец `docs/ru/evolution.md` и `docs/en/evolution.md` («Происхождение: Pi и OpenCode» / «Lineage: Pi and OpenCode»); файловые инструменты и лимиты чтения добавлены в `docs/en/config.md` и `docs/ru/config.md` буллетом «File tools and read limits» / «Файловые инструменты и лимиты чтения» сразу после списка инструментов (`grep`/`glob` — поиск без shell, `edit` — точечная замена, чтение страницами до 1000 строк / 30 000 символов с продолжением `start_line`, отклонение бинарных файлов с NUL, сохранение прав файла при `edit`/`self_write`/`workspace_write`).
- **Правила и документация**: в `AGENTS.md` две точечные правки — «New env vars in docs + `.env.example`» (новые env-переменные описываются в docs и `.env.example`, не в readme) и «`readme.md`: concise bilingual overview (what/features/quick start/links)»; LF-размер 32 755 байт (< 32 KiB). В `docs/en/architecture.md` обновлено описание `readme.md` в разделе «Documentation and i18n rules» (краткий обзор: что это, возможности, минимальный quick start, ссылки, лицензия и атрибуция Pi + OpenCode; команды, env и внутренности — в docs/). Код Go не изменялся.

### English
- **`readme.md` reduced from 652 lines (76,183 bytes) to 135 lines (10,703 bytes)**: kept the ARES description (what it is and what it is built on), a brief feature list, a minimal quick start (`go build/vet/test`, `ares setup`, TUI, `ares web`, `ares run`, `ares doctor`, `scripts/build.ps1`), documentation links and license/credits (MIT, Pi/OpenCode) — bilingual (RU + EN, section parity). Removed the long command tables, the environment variable list, internals and detailed enumerations: all of that already lives in `docs/` (commands and quick start — `docs/en|ru/cli-rpc.md`, all `ARES_*` variables — `docs/en|ru/config.md`, TUI — `docs/en|ru/tui.md`, sessions and snapshots — `docs/en|ru/sessions.md`, self-update/eval/trial — `docs/en|ru/evolution.md`).
- **Moved to docs what was missing there**: the "Lineage: Pi and OpenCode" section (what was taken and reimplemented from Pi, what is inspired by OpenCode, what was not ported, what is ARES's own) was appended to `docs/en/evolution.md` and `docs/ru/evolution.md` ("Lineage: Pi and OpenCode" / «Происхождение: Pi и OpenCode»); file tools and read limits were added to `docs/en/config.md` and `docs/ru/config.md` as the "File tools and read limits" / «Файловые инструменты и лимиты чтения» bullet right after the tools list (`grep`/`glob` — search without a shell, `edit` — targeted replacement, paged reads up to 1000 lines / 30 000 runes with `start_line` continuation, NUL-binary files rejected, file permission bits preserved by `edit`/`self_write`/`workspace_write`).
- **Rules and docs**: two targeted edits in `AGENTS.md` — "New env vars in docs + `.env.example`" (new env variables are documented in docs and `.env.example`, not in readme) and "`readme.md`: concise bilingual overview (what/features/quick start/links)"; LF size 32,755 bytes (< 32 KiB). `docs/en/architecture.md` now describes `readme.md` in "Documentation and i18n rules" as a concise overview (what it is, features, minimal quick start, docs links, license and Pi + OpenCode attribution; commands, env vars and internals live in docs/). No Go code changed.

---

## 2026-12-30 — настройки моделей, часть 3: reasoning effort для модели по умолчанию и fallback при нехватке денег/квоты (HTTP 402)
## 2026-12-30 — model management, part 3: default model reasoning effort and fallback on missing money/quota (HTTP 402)

### Русский
- **`/settings` → «Модель по умолчанию»: выбор уровня размышлений** (`internal/interfaces/tui/menu.go`, `providers_menu.go`): после выбора модели открывается пикер уровня размышлений «Модель по умолчанию: уровень размышлений» — `minimal`/`low`/`medium`/`high`/`xhigh`/`max` или «По умолчанию (сбросить)», текущее значение помечено «текущий». Выбор сохраняет `ARES_REASONING_EFFORT` (как `/thinking`: `persistThinking` + `recordThinkingChange`, пишет `thinking_level_change` в активную ветку) и показывает `Thinking: <уровень>`; сброс удаляет ключ `ARES_REASONING_EFFORT`; Esc/«Назад» — без изменений. Описание пункта «Default model» показывает `провайдер/модель · усилие` (например `deepseek/deepseek-flash · high`), значение применяется к агентам без своего thinking-override (и к текущей сессии). Тот же пикер спрашивается после «Сделать моделью по умолчанию» в «Провайдеры» → «Модели» (возврат — экран видимости Models). Новые ключи i18n `tui.defaultModel.effortTitle`/`effortReset`/`effortResetDesc` (en/ru), обновлена подсказка `tui.defaultModel.hint`. В «Провайдеры» → «Fallback» явный выбор модели (только подключённые и видимые) остаётся без изменений.
- **Fallback при нехватке денег/квоты** (`internal/agent/loop.go`): `isFallbackEligibleError` теперь считает fallback-eligible не только 401/403/404 и transient-ошибки (429/5xx/сеть/таймаут), но и HTTP 402 Payment Required, и сообщения про баланс/квоту/оплату в любом статусе (`isBalanceOrQuotaError`: `insufficient_balance`, `insufficient balance`, `insufficient_quota`, `insufficient quota`, `quota`, `credit balance`, `credit_balance`, `insufficient credit`, `out of credits`, `no credits`, `insufficient funds`, `insufficient_funds`, `balance is too low`, `balance too low`, `low balance`, `balance is zero`, `zero balance`, `payment required`, `billing`, `arrearage`, `arrears`, `欠费`, `余额不足`) — например Anthropic 400 «credit balance is too low», OpenAI 429 `insufficient_quota`, DeepSeek 402 «Insufficient Balance». Голое `balance` намеренно не в списке, чтобы не срабатывать на «load balancer». Отмена контекста и переполнение контекста по-прежнему не fallback-eligible. HTTP 402 не transient и не ретраится (сразу идёт fallback), а 429/5xx ретраятся как раньше (`ARES_LLM_RETRIES`) и затем дают fallback.
- **Тесты и документация**: обновлены `TestSettingsDefaultModelItemAndPicker`, `TestProviderModelsMakeDefaultAction`, `TestRunAgentFallbackEligibility`; новые `TestDefaultModelEffortPickerSavesAppliesAndResets`, `TestIsFallbackEligibleErrorMoneyAndQuota`, `TestRunAgentFallbackOnInsufficientBalance402`; обновлены `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, строка 45 `AGENTS.md`.

### English
- **`/settings` → "Default model": reasoning effort picker** (`internal/interfaces/tui/menu.go`, `providers_menu.go`): after picking a model a reasoning effort picker opens ("Default model: reasoning effort") — `minimal`/`low`/`medium`/`high`/`xhigh`/`max` plus "Default (unset)", the current value marked `current`. Picking a level saves `ARES_REASONING_EFFORT` (same as `/thinking`: `persistThinking` + `recordThinkingChange`, writes `thinking_level_change` to the active branch) and shows `Thinking: <level>`; "Default (unset)" deletes the `ARES_REASONING_EFFORT` key; Esc/Back changes nothing. The item description shows `provider/model · effort` (e.g. `deepseek/deepseek-flash · high`), and the value applies to agents without their own thinking override (and to the active session). The same picker opens after "Make default" in Providers → Models (then the Models visibility screen reopens). New i18n keys `tui.defaultModel.effortTitle`/`effortReset`/`effortResetDesc` (en/ru), the `tui.defaultModel.hint` hint was updated. The explicit model picker in Providers → Fallback (connected + visible models only) is unchanged.
- **Fallback on missing money/quota** (`internal/agent/loop.go`): `isFallbackEligibleError` now treats as fallback-eligible not only 401/403/404 and transient errors (429/5xx/network/timeout) but also HTTP 402 Payment Required and messages about balance/quota/payment in any status (`isBalanceOrQuotaError`: `insufficient_balance`, `insufficient balance`, `insufficient_quota`, `insufficient quota`, `quota`, `credit balance`, `credit_balance`, `insufficient credit`, `out of credits`, `no credits`, `insufficient funds`, `insufficient_funds`, `balance is too low`, `balance too low`, `low balance`, `balance is zero`, `zero balance`, `payment required`, `billing`, `arrearage`, `arrears`, `欠费`, `余额不足`) — e.g. Anthropic 400 "credit balance is too low", OpenAI 429 `insufficient_quota`, DeepSeek 402 "Insufficient Balance". Bare `balance` is deliberately not in the list to avoid matching "load balancer". Context cancel and context overflow are still not fallback-eligible. HTTP 402 is not transient and is not retried (goes straight to fallback), while 429/5xx are retried as before (`ARES_LLM_RETRIES`) and then fall back.
- **Tests and docs**: updated `TestSettingsDefaultModelItemAndPicker`, `TestProviderModelsMakeDefaultAction`, `TestRunAgentFallbackEligibility`; new `TestDefaultModelEffortPickerSavesAppliesAndResets`, `TestIsFallbackEligibleErrorMoneyAndQuota`, `TestRunAgentFallbackOnInsufficientBalance402`; updated `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, line 45 of `AGENTS.md`.

---

## 2026-12-30 — GitHub Actions: экшены обновлены до Node-24 мажоров (убрано предупреждение Node.js 20)
## 2026-12-30 — GitHub Actions: actions updated to Node-24 majors (Node.js 20 deprecation warning removed)

### Русский
- **`.github/workflows/ci.yml` и `.github/workflows/release.yml`**: `actions/checkout@v4` → `actions/checkout@v7` (v7.0.1), `actions/setup-go@v5` → `actions/setup-go@v7` (v7.1.0), `actions/upload-artifact@v4` → `actions/upload-artifact@v7` (v7.0.2), `actions/download-artifact@v4` → `actions/download-artifact@v8` (v8.0.2) — все на Node 24, предупреждение «Node.js 20 is deprecated» уходит. Входы (`go-version-file`, `cache: false`, `name`/`path`, `path`/`merge-multiple: true`) в новых мажорах не менялись и остались валидными; логика workflow не изменилась. ARES Node.js не использует — это рантайм JS-экшенов; `AGENTS.md` не изменялся.

### English
- **`.github/workflows/ci.yml` and `.github/workflows/release.yml`**: `actions/checkout@v4` → `actions/checkout@v7` (v7.0.1), `actions/setup-go@v5` → `actions/setup-go@v7` (v7.1.0), `actions/upload-artifact@v4` → `actions/upload-artifact@v7` (v7.0.2), `actions/download-artifact@v4` → `actions/download-artifact@v8` (v8.0.2) — all on Node 24, so the "Node.js 20 is deprecated" warning goes away. The inputs (`go-version-file`, `cache: false`, `name`/`path`, `path`/`merge-multiple: true`) are unchanged and remain valid in the new majors; workflow logic is unchanged. ARES itself does not use Node.js — this is the JS action runtime; `AGENTS.md` unchanged.

---

## 2026-12-30 — карточки сессий в /sessions, хоткей Ctrl+E (данные сессии), горизонтальная прокрутка ←/→ в диалогах
## 2026-12-30 — session cards in /sessions, Ctrl+E (session data) hotkey, horizontal ←/→ scroll in dialogs

### Русский
- **Карточки сессий в пикере `/sessions` и переключателе `Alt+S`**: каждая сессия — 3 строки (строка 1 — `? `/`● ` + название + ` · ` локальное время последней активности `YYYY-MM-DD HH:MM`; строка 2 — связи `project: …` / `workspace: …` / `paths: …` / `task: …` через ` · ` или `—`; строка 3 — `id: <id> · <role>` + слова `running`/`waiting for answer`/`current`). Маркеры `? `/`● `, порядок «ожидающие → выполняющиеся → недавние» и сортировка сохранены; fuzzy-фильтр теперь ищет и по строкам карточки (id сессии, проекты/воркспейсы/пути/задача). Подсказки `/sessions <id>` сохранили прежний однострочный вид `id — название`. Select-диалог поддерживает многострочные элементы (`selectItem.Sub []string`: высота 1+len(Sub), видимое окно/PgUp/PgDn/clamp/мышь по сумме высот, подсветка всех строк выбранной карточки, поиск по Sub).
- **Ctrl+E в `/sessions` — меню «Данные сессии»** (`internal/interfaces/tui/session_data.go`): «Переименовать…» (ввод названия), «Проекты…» (переключаемый список `[x]`/`[ ]` активных и привязанных архивных проектов), «Воркспейсы…» (переключаемый список именованных воркспейсов), «Назад». Изменения идут через storage, список переоткрывается со свежими данными, заголовок/статус обновляются; ссылки текущей сессии обновляются на месте без подмены `a.current`; разрешено и для выполняющейся сессии (активной или в другом процессе). На строке «＋ New session…» Ctrl+E не срабатывает.
- **Горизонтальная прокрутка ←/→ в диалогах**: в select-диалогах и read-only info-просмотрах (промпт, права, справка, детали) `←/→` листают длинные строки по горизонтали (шаг 8 колонок, кламп по самой широкой строке, `…` на скрытых левом/правом краях, суффикс `←→ scroll` в нижней рамке при переполнении, сброс при смене выбора/фильтра); в info-просмотрах длинные неразрывные токены (пути, URL, правила) больше не рвутся посимвольно — токен целиком выносится на отдельную строку и листается. Хелперы `cutCells`/`wrapKeepWords` (`width.go`).
- **i18n, тесты, документация**: новые ключи en/ru (`tui.sessions.pickerHint`/`searchHint`/`dataTitle`/`data.*`, `tui.dlg.hint.scrollX`, дополнены `tui.help.ctx.select`/`info`); тесты `dialog_cards_scroll_test.go`, `session_cards_test.go`, `session_data_test.go`, обновлены тесты пикера/переключателя/ссылок/подсказок; обновлены `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` не изменялся.

### English
- **Session cards in the `/sessions` picker and `Alt+S` switcher**: every session is 3 lines (line 1 — `? `/`● ` + title + ` · ` local last-activity time `YYYY-MM-DD HH:MM`; line 2 — links `project: …` / `workspace: …` / `paths: …` / `task: …` joined by ` · ` or `—`; line 3 — `id: <id> · <role>` + the `running`/`waiting for answer`/`current` words). The `? `/`● ` markers, waiting → running → recent ordering and sorting are kept; the fuzzy filter now also searches the card lines (session id, projects/workspaces/paths/task). `/sessions <id>` argument suggestions keep the old one-line `id — title` form. The select dialog supports multi-line items (`selectItem.Sub []string`: height 1+len(Sub), visible window/PgUp/PgDn/clamp/mouse by summed heights, highlight of all rows of the selected card, filter over Sub).
- **Ctrl+E in `/sessions` — "Session data" menu** (`internal/interfaces/tui/session_data.go`): Rename… (title input), Projects… (toggle list `[x]`/`[ ]` of active and linked archived projects), Workspaces… (toggle list of named workspaces), Back. Edits go through storage, the list reopens with fresh data, title/status are refreshed; current-session links are updated in place without swapping `a.current`; metadata edits are allowed while the session is running (active or in another process). Ctrl+E does nothing on the "＋ New session…" row.
- **Horizontal ←/→ scroll in dialogs**: in select dialogs and read-only info views (prompt, permissions, help, details) `←/→` scroll long lines horizontally (step 8 columns, clamped to the widest line, `…` at hidden left/right edges, `←→ scroll` suffix in the bottom border when the content overflows, reset on selection/filter change); in info views long unbreakable tokens (paths, URLs, rules) are no longer split character by character — the whole token goes on its own line and is scrolled. Helpers `cutCells`/`wrapKeepWords` (`width.go`).
- **i18n, tests, docs**: new en/ru keys (`tui.sessions.pickerHint`/`searchHint`/`dataTitle`/`data.*`, `tui.dlg.hint.scrollX`, extended `tui.help.ctx.select`/`info`); tests `dialog_cards_scroll_test.go`, `session_cards_test.go`, `session_data_test.go`, updated picker/switcher/links/suggestion tests; updated `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` unchanged.

---

## 2026-12-30 — новые пресеты провайдеров: Alibaba Token Plan и Alibaba Token Plan (China) (Qwen Token Plan)
## 2026-12-30 — new provider presets: Alibaba Token Plan and Alibaba Token Plan (China) (Qwen Token Plan)

### Русский
- **Пресеты `alibaba-token-plan` и `alibaba-token-plan-cn`** (`internal/providers/presets_extra.json`): OpenAI-совместимые подписочные эндпоинты `https://token-plan.maas.qwencloudapi.com/compatible-mode/v1` («Alibaba Token Plan») и `https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1` («Alibaba Token Plan (China)»); ключ `ALIBABA_TOKEN_PLAN_API_KEY` (алиас `QWEN_TOKEN_PLAN_API_KEY`), модель по умолчанию `qwen4-max`.
- **Полный каталог плана**: по 25 chat-моделей с инструментами из каталога models.dev (`qwen4-max`, `deepseek-v4-pro-0813`, `glm-5.4`, `kimi-k3.1-pro`, …; context/maxTokens из каталога, cost 0 — подписка; image- и decision-модели исключены). `thinkingLevelMap` сопоставляет неподдерживаемые ARES-уровни effort с ближайшим доступным уровнем модели (вариант `none` не выражается через `reasoning_effort` и игнорируется); у `glm-5`, `glm-5.1` и `MiniMax-M2.5` нет effort-вариантов → `noReasoningEffort: true`.
- **Тесты и документация**: тест `TestAlibabaTokenPlanPresets`, обновлены `providers_test.go` (порядок пресетов) и `presets_extra_test.go`, `docs/en|ru/config.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` не изменялся.

### English
- **Presets `alibaba-token-plan` and `alibaba-token-plan-cn`** (`internal/providers/presets_extra.json`): OpenAI-compatible subscription endpoints `https://token-plan.maas.qwencloudapi.com/compatible-mode/v1` ("Alibaba Token Plan") and `https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1` ("Alibaba Token Plan (China)"); key `ALIBABA_TOKEN_PLAN_API_KEY` (alias `QWEN_TOKEN_PLAN_API_KEY`), default model `qwen4-max`.
- **Full plan catalog**: 25 tool-calling chat models each from the models.dev catalog (`qwen4-max`, `deepseek-v4-pro-0813`, `glm-5.4`, `kimi-k3.1-pro`, …; context/maxTokens from the catalog, cost 0 — subscription; image and decision models excluded). `thinkingLevelMap` maps unsupported ARES effort levels to the nearest effort level the model exposes (the `none` variant is not expressible via `reasoning_effort` and is ignored); `glm-5`, `glm-5.1` and `MiniMax-M2.5` have no effort variants → `noReasoningEffort: true`.
- **Tests and docs**: `TestAlibabaTokenPlanPresets`, updated `providers_test.go` (preset order) and `presets_extra_test.go`, `docs/en|ru/config.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` unchanged.

---

## 2026-12-30 — файловый браузер для выбора папок в TUI и действия «добавить/удалить/изменить директорию» у проекта
## 2026-12-30 — folder browser for choosing folders in the TUI and project directory add/remove/change actions

### Русский
- **Файловый браузер** (`internal/interfaces/tui/folderpicker.go`, `openFolderPicker`): переиспользуемый диалог выбора существующего каталога — список подкаталогов (скрытые с `.` пропускаются во всех ОС, на Windows также имена с `$`; файлы и симлинки пропускаются; недоступный для чтения каталог показывает «Не удалось прочитать каталог: …», навигация остаётся), `..`, «Домашний каталог», «/ (корень)» (Unix) / «Диски…» со списком корней дисков (Windows; `folderpicker_windows.go`/`folderpicker_other.go`), «Выбрать эту папку», «Ввести путь вручную…» (текстовый ввод сохранён, ошибка «не каталог: …» с повторным вводом), Esc — отмена, прокрутка/фильтр/мышь существующего select-диалога.
- **Где используется**: везде, где в TUI вводится путь папки — мастер добавления проекта (шаг «Пути проекта»: список выбранных директорий + «＋ Добавить директорию…» + «Готово»/«Назад», можно пусто при выборе воркспейсов), редактор директорий проекта, добавление/смена пути воркспейса в `/settings`, «Добавить каталог…» в пикере воркспейсов сессии, «Добавить workspace…» в меню сессии; line-режим без изменений.
- **Редактор директорий проекта** (`/settings` → «Проекты» → «Пути…»): список директорий (выбор строки меняет директорию), «＋ Добавить директорию…», «Удалить директорию…» (выбор из списка; последнюю директорию у проекта без воркспейсов удалить нельзя — понятная ошибка `tui.manage.project.lastDirRequired`), «Изменить директорию…» (выбор существующей → браузер/ручной ввод → замена); статусы `tui.manage.pathAdded`/`pathChanged`/`pathRemoved`.
- **i18n, тесты, документация**: новые ключи en/ru (паритет), тесты `internal/interfaces/tui/folderpicker_test.go`, `folderpicker_windows_test.go`, `project_directories_test.go` и обновлённые тесты менеджеров; обновлены `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` не изменялся.

### English
- **Folder browser** (`internal/interfaces/tui/folderpicker.go`, `openFolderPicker`): a reusable dialog to pick an existing folder — subdirectory list (hidden `.` names skipped on all OSes, on Windows also `$` names; files and symlinks skipped; an unreadable directory shows "Cannot read directory: …" and keeps navigation), `..`, "Home", "/ (root)" (Unix) / "Drives…" with drive roots (Windows; `folderpicker_windows.go`/`folderpicker_other.go`), "Select this folder", "Enter path manually…" (text input kept; "not a directory: …" error reopens the input), Esc cancels, scrolling/filter/mouse from the existing select dialog.
- **Where used**: everywhere the TUI asks for a folder path — add-project wizard ("Project paths" step: chosen directories list + "＋ Add directory…" + "Done"/"Back", may be empty when workspaces are chosen), project directory editor, workspace add/change path in `/settings`, "Add directory…" in the session workspace picker, "Add workspace…" in the session menu; line mode unchanged.
- **Project directory editor** (`/settings` → "Projects" → "Paths…"): directory rows (selecting a row changes it), "＋ Add directory…", "Remove directory…" (pick from the list; the last directory of a project without workspaces cannot be removed — clear `tui.manage.project.lastDirRequired` error), "Change directory…" (pick an existing one → browser/manual input → replace); statuses `tui.manage.pathAdded`/`pathChanged`/`pathRemoved`.
- **i18n, tests, docs**: new en/ru keys (parity), tests `internal/interfaces/tui/folderpicker_test.go`, `folderpicker_windows_test.go`, `project_directories_test.go` and updated manager tests; updated `docs/en|ru/tui.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` unchanged.

---

## 2026-12-30 — проект может быть задан явными папками и/или воркспейсами
## 2026-12-30 — a project can be defined by explicit folders and/or workspaces

### Русский
- **`Project.Workspaces` (`json:"workspaces,omitempty"`)**: проект задаётся явными `Paths` и/или привязанными именованными workspace (хотя бы один источник, `storage.project.sourcesRequired`). Имена workspace валидируются по реестру `workspaces.json` (канонические имена, дубликаты убираются; несуществующий → `storage.workspace.notFound`, архивный для новой привязки → `storage.workspace.archived`; уже существующая архивная привязка продолжает резолвиться).
- **Эффективные workspace и VCS**: после путей проекта добавляются пути его привязанных workspace (порядок: `session.Workspaces` → `session.WorkspaceNames` → для каждого эффективного проекта `Paths`, затем `Workspaces`; дедуп по `sameProjectPath`); VCS проекта определяется по явным путям и путям workspace'ов; новый `Store.ProjectPaths` (пути проекта без дублей); `AddProject`/`SetProjectPaths` допускают пустые `Paths` при наличии workspace; новый `SetProjectWorkspaces`.
- **Переименование/удаление workspace**: `RenameWorkspace` обновляет ссылки в проектах (`Project.Workspaces`) наряду с сессиями; `RemoveWorkspace` отказывает `storage.workspace.inUse`, если на workspace ссылается проект (теперь «сессиями или проектами»).
- **CLI**: `ares projects add <name> [--path <dir>]... [--workspace <name>]... [--description <text>]` (можно только `--workspace`); `list`/`show` показывают workspace'ы; `ares run --project` берёт первый путь проекта из явных путей или путей его workspace'ов, автопривязка проекта по workspace учитывает все пути проекта.
- **TUI**: в действиях проекта появилось «Воркспейсы…» (переключаемый список активных и привязанных архивных workspace'ов, статусы привязки/отвязки; у проекта без путей нельзя отвязать последний workspace); мастер добавления проекта получил шаг выбора workspace'ов (пути можно оставить пустыми, «Назад» возвращает к вводу путей); описание проекта в списке показывает `ws: …`.
- **i18n, тесты, документация**: новые ключи en/ru, тесты storage/CLI/app/TUI/tools, обновлены `docs/en|ru/*` и `readme.md`. `AGENTS.md` не изменялся.

### English
- **`Project.Workspaces` (`json:"workspaces,omitempty"`)**: a project is defined by explicit `Paths` and/or attached named workspaces (at least one source, `storage.project.sourcesRequired`). Workspace names are validated against the `workspaces.json` registry (canonical names, duplicates removed; missing → `storage.workspace.notFound`, archived for a new link → `storage.workspace.archived`; an existing archived link keeps resolving).
- **Effective workspaces and VCS**: attached workspace paths are added after the project paths (order: `session.Workspaces` → `session.WorkspaceNames` → for each effective project `Paths`, then `Workspaces`; dedup by `sameProjectPath`); project VCS is detected from explicit paths and workspace paths; new `Store.ProjectPaths` (deduplicated project paths); `AddProject`/`SetProjectPaths` allow empty `Paths` when workspaces are attached; new `SetProjectWorkspaces`.
- **Workspace rename/remove**: `RenameWorkspace` updates project references (`Project.Workspaces`) alongside sessions; `RemoveWorkspace` refuses with `storage.workspace.inUse` when a project references the workspace (now "sessions or projects").
- **CLI**: `ares projects add <name> [--path <dir>]... [--workspace <name>]... [--description <text>]` (workspaces only is allowed); `list`/`show` display workspaces; `ares run --project` picks the first project path from explicit paths or its workspace paths, and project auto-attach by workspace considers all project paths.
- **TUI**: project actions gained "Workspaces…" (toggle list of active and linked archived workspaces, attach/detach statuses; a project without paths cannot detach its last workspace); the add-project wizard gained a workspace selection step (paths may be empty, "Back" returns to path input); the project list description shows `ws: …`.
- **i18n, tests, docs**: new en/ru keys, storage/CLI/app/TUI/tools tests, updated `docs/en|ru/*` and `readme.md`. `AGENTS.md` unchanged.

---

## 2026-12-30 — человекочитаемые имена проектов и workspace (единые правила, поиск без учёта регистра)
## 2026-12-30 — human-readable project and workspace names (unified rules, case-insensitive lookup)

### Русский
- **Единые правила имён** (`internal/storage/names.go`: `MaxDisplayNameRunes = 100`, `displayNameRe`, `normalizeDisplayName`, `validateDisplayName`): первый символ — буква или цифра любого алфавита (кириллица/латиница, любой регистр); далее буквы, цифры, пробел и спецсимволы `_ . - ( ) + , & '`; длина 1..100 рун; запрещены `/`, `\`, `"`, `:`, `*`, `?`, `<`, `>`, `|`, управляющие символы и `..`. Нормализация (trim краёв + схлопывание внутренних пробельных серий в один пробел) теперь применяется и к проектам, и к workspace.
- **Проекты получили человекочитаемые имена**: вместо slug `^[a-z0-9][a-z0-9_-]{0,63}$` — те же правила, что у именованных workspace. Старые slug-имена (`core-1_x`) остаются валидными (обратная совместимость `projects.json`/`workspaces.json`).
- **Уникальность, поиск и переименование без учёта регистра** для проектов и workspace: дубликаты (в т.ч. отличающиеся регистром) отклоняются; `GetProject`/`GetWorkspace`, `Rename*`, `Remove*`, `Set*`, ссылки сессий/задач, `--project` и TUI-пикеры работают с человекочитаемым именем (включая пробелы и другой регистр: `GetProject("my project")` находит `My Project`); ссылки в сессиях/задачах хранятся в каноническом (как в реестре) виде; `Rename*` обновляет ссылки, в том числе записанные в другом регистре; смена только регистра разрешена.
- **Лимит имени workspace поднят с 64 до 100 рун**, набор спецсимволов расширен (`( ) + , & '`); проверка `..` сохранена.
- **CLI**: новая подкоманда `ares projects rename <old> <new>` (обновлён `projects.usage`); `add`/`show`/`remove` принимают человекочитаемые имена (в кавычках для пробелов) и работают без учёта регистра.
- **Импорт сессий** (`ImportSessionFromJSONL`): известные проекты/workspace сопоставляются без учёта регистра и нормализации пробелов, в ссылки пишутся канонические имена (дубли убираются).
- **TUI**: статусы добавления/переименования показывают нормализованное/каноническое имя (`created.Name`/`renamed.Name`); `[x]`/`[ ]`-метки и привязанные архивные проекты/workspace в пикерах/`/project`/`/workspace`/`/session` ищутся без учёта регистра; `containsName` — регистронезависим.
- **i18n** (en/ru, паритет): обновлены `storage.project.badName`, `storage.workspace.badName`, `tui.manage.project.addNamePrompt`, `tui.manage.workspace.addNamePrompt`, `projects.usage`; новый ключ `projects.renamed`.
- **Тесты**: новые `TestProjectsHumanReadableNames`, `TestProjectsRenameCaseAndReferences`, `TestProjectLinkValidationCanonicalizes` (`internal/storage/names_test.go`), `TestRemoveSessionLinksNormalizeWhitespace`, `TestRenameReplacesCaseVariantReferences`, `TestWorkspaceCaseInsensitiveRenameAndLinks`, `TestCLIProjectsHumanReadableNamesAndRename`, `TestSettingsProjectsHumanReadableNames`, `TestCLISessionsAttachArchivedCaseInsensitive`; обновлены `TestProjectsCRUDAndValidation`, `TestWorkspacesCRUDAndValidation`, `TestWorkspaceHumanReadableNames`, `TestWorkspaceRenameCaseOnly`, `TestProjectRenameUpdatesReferences`, `TestCLIProjectsAndRunWithTaskFile`, `TestSettingsProjectsManager`.
- **Полировка**: поиск/уникальность проектов и workspace используют единый предикат `strings.EqualFold`; `sessions attach` проверяет уже привязанные архивные имена без учёта регистра и с нормализацией пробелов (`--project`/`--workspace-name`); удаление привязанного проекта/workspace нормализует пробелы (`RemoveSessionProject`/`RemoveSessionWorkspaceName`); `ares projects rename` печатает каноническое старое имя из реестра.
- **Документация**: `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en|ru/sessions.md`, `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` не изменялся.

### English
- **Unified name rules** (`internal/storage/names.go`: `MaxDisplayNameRunes = 100`, `displayNameRe`, `normalizeDisplayName`, `validateDisplayName`): the first character is a letter or digit of any alphabet (Cyrillic/Latin, any case); the rest may contain letters, digits, space and the special characters `_ . - ( ) + , & '`; length 1..100 runes; `/`, `\`, `"`, `:`, `*`, `?`, `<`, `>`, `|`, control characters and `..` are forbidden. Normalization (trim edges + collapse inner whitespace runs to one space) now applies to both projects and workspaces.
- **Projects gained human-readable names**: instead of the slug `^[a-z0-9][a-z0-9_-]{0,63}$` they follow the same rules as named workspaces. Old slug names (`core-1_x`) remain valid (backward compatibility of `projects.json`/`workspaces.json`).
- **Case-insensitive uniqueness, lookup and rename** for projects and workspaces: duplicates (including different case) are rejected; `GetProject`/`GetWorkspace`, `Rename*`, `Remove*`, `Set*`, session/task links, `--project` and TUI pickers work with the human-readable name (including spaces and different case: `GetProject("my project")` finds `My Project`); links in sessions/tasks are stored in canonical (registry) form; `Rename*` updates references, including ones recorded in different case; changing only the case is allowed.
- **Workspace name limit raised from 64 to 100 runes**, the special character set expanded (`( ) + , & '`); the `..` check is kept.
- **CLI**: new `ares projects rename <old> <new>` subcommand (updated `projects.usage`); `add`/`show`/`remove` accept human-readable names (quoted when they contain spaces) and work case-insensitively.
- **Session import** (`ImportSessionFromJSONL`): known projects/workspaces are matched case-insensitively with whitespace normalization, canonical names are written to links (duplicates removed).
- **TUI**: add/rename statuses show the normalized/canonical name (`created.Name`/`renamed.Name`); `[x]`/`[ ]` markers and linked archived projects/workspaces in pickers/`/project`/`/workspace`/`/session` are matched case-insensitively; `containsName` is case-insensitive.
- **i18n** (en/ru, parity): updated `storage.project.badName`, `storage.workspace.badName`, `tui.manage.project.addNamePrompt`, `tui.manage.workspace.addNamePrompt`, `projects.usage`; new key `projects.renamed`.
- **Tests**: new `TestProjectsHumanReadableNames`, `TestProjectsRenameCaseAndReferences`, `TestProjectLinkValidationCanonicalizes` (`internal/storage/names_test.go`), `TestRemoveSessionLinksNormalizeWhitespace`, `TestRenameReplacesCaseVariantReferences`, `TestWorkspaceCaseInsensitiveRenameAndLinks`, `TestCLIProjectsHumanReadableNamesAndRename`, `TestSettingsProjectsHumanReadableNames`, `TestCLISessionsAttachArchivedCaseInsensitive`; updated `TestProjectsCRUDAndValidation`, `TestWorkspacesCRUDAndValidation`, `TestWorkspaceHumanReadableNames`, `TestWorkspaceRenameCaseOnly`, `TestProjectRenameUpdatesReferences`, `TestCLIProjectsAndRunWithTaskFile`, `TestSettingsProjectsManager`.
- **Polish**: project/workspace lookup and uniqueness use a single `strings.EqualFold` predicate; `sessions attach` checks already-linked archived names case-insensitively with whitespace normalization (`--project`/`--workspace-name`); removing a linked project/workspace normalizes whitespace (`RemoveSessionProject`/`RemoveSessionWorkspaceName`); `ares projects rename` prints the canonical old name from the registry.
- **Docs**: `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en|ru/sessions.md`, `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en/testing.md`, `readme.md`. `AGENTS.md` unchanged.

---

## 2026-12-30 — оркестраторы могут точечно править файлы (edit) и запускать тесты/скрипты; промпты: не делать основную работу самому, а делегировать воркеру
## 2026-12-30 — orchestrators may make targeted edits (edit) and run tests/scripts; prompts: do not do the main work yourself — delegate to the worker

### Русский
- **Дефолтные оркестраторы** (`orchestrator_smart`, `orchestrator`): `orchestratorTools` += `edit` — могут точечно править файлы, запускать тесты/скрипты (`shell_exec`) и проверять факты. Основную реализацию и коммиты по-прежнему делают воркеры/`build`: `self_write`/`self_commit`/`self_reset`/`workspace_write` у оркестраторов нет, `self_branch` только `current`/`list`, `isReadOnlyRole` (reviewer/plan/explore) не изменён.
- **Промпты оркестраторов** (`orchestratorPrompt`, `simpleOrchestratorPrompt`, RU+EN): явно зафиксировано «не выполнять основную работу самому — анализировать, проверять факты, декомпозировать и отдавать задачу на реализацию воркеру через `delegate`»; убраны старые запреты на редактирование файлов («не создавать, менять и удалять файлы», «shell_exec только для команд чтения», «Меняющие состояние команды и файлы АРЭС меняют только воркеры»).
- **Следствие**: `ares eval --agent orchestrator_smart` теперь выбирает 4 code-сценария (эвристика по наличию `edit`/`self_write`/`workspace_write`); `plan`/`reviewer`/`explore` остаются read-only (`edit` запрещён в коде).
- **Тесты/доки**: новый `TestOrchestratorsHaveEditWithoutSelfMutators`; обновлены `TestNewEditAndSearchToolsInRoleMatrix`, `TestAgentPromptEscalationAndSimpleOrchestrator`, `TestRoleToolMatrix`, `TestAgentPermissionsViewPolicyRules`, `TestEvalDisablesDelegationAndAttributesSingleModel`; `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en|ru/config.md`, `docs/en|ru/cli-rpc.md` (матрица тулов), `docs/en/testing.md`, `readme.md` (матрица тулов), `AGENTS.md`.

### English
- **Default orchestrators** (`orchestrator_smart`, `orchestrator`): `orchestratorTools` += `edit` — they may make targeted edits, run tests/scripts (`shell_exec`) and verify facts. The main implementation and commits are still done by workers/`build`: orchestrators have no `self_write`/`self_commit`/`self_reset`/`workspace_write`, `self_branch` stays `current`/`list` only, and `isReadOnlyRole` (reviewer/plan/explore) is unchanged.
- **Orchestrator prompts** (`orchestratorPrompt`, `simpleOrchestratorPrompt`, RU+EN): explicitly state "do not do the main work yourself — analyse, verify facts, break the task down and delegate implementation to the worker via `delegate`"; the old edit prohibitions ("must not create, modify or delete files", "Use shell_exec only for read-only commands", "State-changing commands and ARES files are changed only by workers") were removed.
- **Consequence**: `ares eval --agent orchestrator_smart` now selects the 4 code scenarios (heuristic based on `edit`/`self_write`/`workspace_write` presence); `plan`/`reviewer`/`explore` remain read-only (`edit` denied in code).
- **Tests/docs**: new `TestOrchestratorsHaveEditWithoutSelfMutators`; updated `TestNewEditAndSearchToolsInRoleMatrix`, `TestAgentPromptEscalationAndSimpleOrchestrator`, `TestRoleToolMatrix`, `TestAgentPermissionsViewPolicyRules`, `TestEvalDisablesDelegationAndAttributesSingleModel`; `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en|ru/config.md`, `docs/en|ru/cli-rpc.md` (tool matrix), `docs/en/testing.md`, `readme.md` (tool matrix), `AGENTS.md`.

---

## 2026-12-30 — настройки агентов, часть C: добавление и удаление агентов/субагентов в TUI («+ Добавить агента…», мастер создания; «Удалить агента»)
## 2026-12-30 — agent settings, part C: add/delete agents and subagents in the TUI ("+ Add agent…" creation wizard; "Delete agent")

### Русский
- **Мастер создания агента**: в `/settings` → Agents (список агентов) добавлен пункт «+ Добавить агента…» (`value: "add"`, последний перед «Назад»). Пошаговый диалог пишет нового агента в `agents.json` (`agents.<id>`): 1) id — валидация `roles.ValidateNewAgentID` (непустой, без пробелов и `/`/`\`, не встроенный, не занят в `agents.json`; локализованные ошибки, введённое значение сохраняется в поле при ошибке); 2) описание (необязательно); 3) mode — `primary` | `subagent` | `all` (текущий помечен); 4) модель — пикер «Default (inherit)» + только подключённые провайдеры и видимые модели (как часть A), для пустого имени агента эффективная модель — глобальная; 5) системный промпт — обязателен, ввод через внешний редактор `$VISUAL`/`$EDITOR` (`externalEditorFor`), пустой текст — ошибка, ошибки редактора `tui.editor.notConfigured`/`tui.editor.failed` с маскированием URL-секретов; 6) tools — пресеты «Как worker» / «Как reviewer» / «Как explore» / «Все инструменты (*)» или ручной переключаемый список `[x]`/`[ ]` доступных тулов (встроенные и интеграции/MCP из `roles.ToolNames(a.rt.Tools)`, `[ ]`/`[x]`, «Готово», нужен хотя бы один); 7) can_delegate — только для `primary`/`all` (для `subagent` не спрашивается — `false`); `hidden`/`disabled` не спрашиваются; 8) подтверждение со сводкой (id, режим, модель, инструменты, длина промпта, делегирование). Esc/«Назад» возвращает на предыдущий шаг; из первого шага Esc возвращает к списку агентов.
- **Сохранение**: `roles.AddAgent` (каноническая 2-space атомарная запись в `agents.json`, создаёт файл при отсутствии, сохраняет прочие поля/агентов/`default_agent`) → `roles.ValidateAgentsContent` на кандидате → `PersistSettings(nil, nil)`; при ошибке валидации/reload файл откатывается (`backup.restore()`; ошибка `AddAgent` файл не меняет — атомарная запись), при потере primary-роли текущей сессии — откат и `tui.agent.reloadLostRole`. При любой ошибке мастер не закрывается: введённые данные сохраняются, шаг подтверждения переоткрывается (`openAddAgentConfirm` с тем же `flow`). Новый агент сразу появляется в списке `/settings` → Agents, в `/agent` (если `primary`/`all` и не `hidden`), в пикерах и в `ares roles`.
- **Удаление агента**: в действиях агента для НЕ-builtin агента пункт «Удалить агента» (`value: "delete"`) с подтверждением («Удалить агента %q из agents.json?»); `roles.DeleteAgent` → `PersistSettings(nil, nil)` с откатом файла и проверкой потери primary-роли (как сохранение модели); успех (запись реально удалена из `agents.json`) — статус `tui.agent.deleted` и возврат к списку агентов. Для агента, заданного только в legacy `roles.json` (записи в `agents.json` нет), успех НЕ показывается: ошибка `tui.agent.deleteNotInFile` с подсказкой удалить роль из `roles.json`, действия агента переоткрываются, файл/reload не трогаются. Для встроенных агентов пункт не показывается (`roles.IsBuiltinAgent`), `roles.DeleteAgent` также запрещает удаление builtin.
- **`internal/roles/agents_file.go`**: новые `IsBuiltinAgent`, `ToolPresets`/`ToolPreset` (worker/reviewer/explore/all), `ValidateNewAgentID`, `AddAgentInput`/`AddAgent` (валидация: id, mode, непустой system с CRLF→LF, непустой tools без пустых имён и без `delegate`, модель через `parseModelString`; существование пресета/модели/тулов проверяют `roles.Load`/`ValidateAgentsContent`), `DeleteAgent(path, agentID) (bool, error)` (`true` — запись удалена из `agents.json`; `false, nil` — no-op: файла или записи нет, файл не создаётся; builtin — `roles.error.agentBuiltinDelete`).
- **`internal/interfaces/tui/agent_add.go`** (`newAgentFlow`, шаги `openAddAgentStepID/Description/Mode/Model/System/Tools/Delegate/Confirm`, `openAddAgentToolsPicker`, `openAddAgentAfterTools`, `saveNewAgent`, `confirmDeleteAgent`/`deleteAgentConfirmed`); в `agent.go` — `agentsEnv()` (process env важнее `rt.Env`), пункт «+ Добавить агента…» в списке агентов и условный «Удалить агента» в действиях.
- **i18n** (en/ru, паритет ключей и %-глаголов): `tui.agent.add*` (все шаги мастера, сводка, статусы; в `tui.agent.add.idPrompt` явно указан запрет `\`), `tui.agent.delete`/`deleteDesc`/`deleteTitle`/`deleteQuestion`/`deleted`/`deleteBuiltin`/`deleteNotInFile`, `roles.error.agentIDBuiltin`/`agentIDExists`/`agentBuiltinDelete`.
- **Тесты**: `TestAddAgentAndDeleteAgent`, `TestValidateNewAgentIDAndToolPresets` (`internal/roles/agents_add_test.go`); `TestAddAgentWizardPrimaryFullFlow`, `TestAddAgentWizardSubagentManualTools`, `TestAddAgentSystemPromptRequiredDelegateAndAllTools`, `TestDeleteCustomAgentAndBuiltinNotOffered`, `TestDeleteLegacyAgentReportsError`, `TestAddAgentSaveRollbackOnReloadFailure`, `TestAddAgentLostRoleRollback`, `TestDeleteAgentRollbackOnReloadFailure`, `TestDeleteAgentLostRoleRollback` (`internal/interfaces/tui/agent_add_test.go`); в `TestSettingsMenuSimplifiedHasProvidersAndAgents` расширен RU-паритет ключей.
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.

### English
- **Agent creation wizard**: `/settings` → Agents (agent list) gained a "+ Add agent…" item (`value: "add"`, the last one before "Back"). A step-by-step dialog writes a new agent into `agents.json` (`agents.<id>`): 1) id — validated by `roles.ValidateNewAgentID` (non-empty, no spaces or `/`/`\`, not built-in, not already in `agents.json`; localized errors, the typed value is kept in the field on error); 2) description (optional); 3) mode — `primary` | `subagent` | `all` (current marked); 4) model — picker "Default (inherit)" + only connected providers and visible models (like part A), with the empty agent name the effective model is the global one; 5) system prompt — required, edited in the external `$VISUAL`/`$EDITOR` editor (`externalEditorFor`), empty text is an error, editor errors `tui.editor.notConfigured`/`tui.editor.failed` with URL secrets masked; 6) tools — presets "Like worker" / "Like reviewer" / "Like explore" / "All tools (*)" or a manual toggle list `[x]`/`[ ]` of available tools (built-in and integration/MCP from `roles.ToolNames(a.rt.Tools)`, `[ ]`/`[x]`, "Done", at least one required); 7) can_delegate — only for `primary`/`all` (for `subagent` not asked — `false`); `hidden`/`disabled` are not asked; 8) confirmation with a summary (id, mode, model, tools, prompt length, delegation). Esc/"Back" returns to the previous step; Esc on the first step returns to the agent list.
- **Saving**: `roles.AddAgent` (canonical 2-space atomic write to `agents.json`, creates the file if absent, preserves other fields/agents/`default_agent`) → `roles.ValidateAgentsContent` on the candidate → `PersistSettings(nil, nil)`; on a validation/reload error the file is rolled back (`backup.restore()`; an `AddAgent` error leaves the file unchanged thanks to the atomic write), and on losing the current session's primary role — rollback plus `tui.agent.reloadLostRole`. On any error the wizard stays open: the entered data is kept and the confirmation step is reopened (`openAddAgentConfirm` with the same `flow`). The new agent appears immediately in `/settings` → Agents, in `/agent` (when `primary`/`all` and not `hidden`), in pickers and in `ares roles`.
- **Agent deletion**: agent actions for a NON-builtin agent gained a "Delete agent" item (`value: "delete"`) with confirmation ("Delete agent %q from agents.json?"); `roles.DeleteAgent` → `PersistSettings(nil, nil)` with file rollback and the lost-primary-role guard (like saving the model); success (the entry was really removed from `agents.json`) — status `tui.agent.deleted` and return to the agent list. For an agent defined only in legacy `roles.json` (no entry in `agents.json`) no success is shown: the error `tui.agent.deleteNotInFile` explains to remove it from `roles.json`, the agent actions are reopened, and neither the file nor the reload is touched. Built-in agents do not show the item (`roles.IsBuiltinAgent`), and `roles.DeleteAgent` also refuses deleting a builtin.
- **`internal/roles/agents_file.go`**: new `IsBuiltinAgent`, `ToolPresets`/`ToolPreset` (worker/reviewer/explore/all), `ValidateNewAgentID`, `AddAgentInput`/`AddAgent` (validation: id, mode, non-empty system with CRLF→LF, non-empty tools without empty names and without `delegate`, model via `parseModelString`; preset/model/tool existence is checked by `roles.Load`/`ValidateAgentsContent`), `DeleteAgent(path, agentID) (bool, error)` (`true` — the entry was removed from `agents.json`; `false, nil` — no-op: the file or entry is absent, the file is not created; builtin — `roles.error.agentBuiltinDelete`).
- **`internal/interfaces/tui/agent_add.go`** (`newAgentFlow`, steps `openAddAgentStepID/Description/Mode/Model/System/Tools/Delegate/Confirm`, `openAddAgentToolsPicker`, `openAddAgentAfterTools`, `saveNewAgent`, `confirmDeleteAgent`/`deleteAgentConfirmed`); in `agent.go` — `agentsEnv()` (process env wins over `rt.Env`), the "+ Add agent…" item in the agent list and the conditional "Delete agent" in actions.
- **i18n** (en/ru, key and %-verb parity): `tui.agent.add*` (all wizard steps, summary, statuses; `tui.agent.add.idPrompt` now explicitly forbids `\`), `tui.agent.delete`/`deleteDesc`/`deleteTitle`/`deleteQuestion`/`deleted`/`deleteBuiltin`/`deleteNotInFile`, `roles.error.agentIDBuiltin`/`agentIDExists`/`agentBuiltinDelete`.
- **Tests**: `TestAddAgentAndDeleteAgent`, `TestValidateNewAgentIDAndToolPresets` (`internal/roles/agents_add_test.go`); `TestAddAgentWizardPrimaryFullFlow`, `TestAddAgentWizardSubagentManualTools`, `TestAddAgentSystemPromptRequiredDelegateAndAllTools`, `TestDeleteCustomAgentAndBuiltinNotOffered`, `TestDeleteLegacyAgentReportsError`, `TestAddAgentSaveRollbackOnReloadFailure`, `TestAddAgentLostRoleRollback`, `TestDeleteAgentRollbackOnReloadFailure`, `TestDeleteAgentLostRoleRollback` (`internal/interfaces/tui/agent_add_test.go`); `TestSettingsMenuSimplifiedHasProvidersAndAgents` extended with the new RU key parity entries.
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.

---

## 2026-12-30 — настройки агентов, часть B: просмотр прав агента («Permissions…»: тулы роли, ограничения, применимые правила политики, итоговые решения)
## 2026-12-30 — agent settings, part B: read-only agent permissions view ("Permissions…": role tools, restrictions, applicable policy rules, effective decisions)

### Русский
- **Просмотр прав агента**: в `/settings` → Agents → агент → действия добавлен пункт «Права…» (`value: "permissions"`, описание — число доступных инструментов, `tui.agent.permissionsDesc`). Открывает read-only прокручиваемый info-диалог `openAgentPermissionsView` («Права: <агент>», Esc/Enter закрывает и возвращает к действиям агента); настройки не меняются, `ares.db` не создаётся (`LoadPermissionsPolicy` читает существующую БД).
- **Содержимое экрана прав** (`internal/interfaces/tui/agent_permissions.go`): 1) сводка — агент, режим, read-only (`permissions.IsReadOnlyRole`), `can_delegate`, `delegate_to`, `max_delegation_depth`; 2) доступные тулы роли (`roles.ToolsForRole` + `delegate` при `can_delegate`, с глубиной), недоступные — тулы реестра, не входящие в набор роли (`Not in the role's tools`), ограничения роли: read-only (`edit`, `self_config` apply, `go_sdk`/`evolution_setup` install, `task_set_*`), а также `self_branch` create/switch у read-only и `orchestrator_smart`/`orchestrator`; 3) применимые правила `permissions_policy` (role == агент или `*`/wildcard, tool покрывает хотя бы один тул агента; порядок политики, last-match-wins; строка `#N tool · role=… · match=… → Allow/Ask/Deny · simple_only`); при пустой политике — «Правил нет: разрешено всё (с учётом роли только для чтения)», при правилах, ни одно из которых не применимо — «К этому агенту правила не применяются…»; 4) итоговые решения по каждому тулу агента (`Policy.EffectiveDecision`: базовое решение `Evaluate` без аргументов + пометка применимых условных правил `#N Allow (match …, simple_only)` — они могут изменить решение в зависимости от аргументов вызова).
- **`internal/permissions/policy.go`**: новые экспортируемые хелперы `Rule.AppliesToRole`, `Rule.AppliesToTool`, `Rule.Conditional`, `Policy.EffectiveDecision`, `IsReadOnlyRole`; `Evaluate` переиспользует `AppliesToTool`/`AppliesToRole` (одна реализация сопоставления, семантика прежняя).
- **i18n** (en/ru, паритет ключей и %-глаголов): `tui.agent.permissions`, `permissionsDesc`, `permissionsTitle`, `permSummaryLine`, `permDelegateLine`, `permYes`, `permNo`, `permNone`, `permToolsHeader`, `permToolDelegate`, `permUnavailable`, `permRestrictionsHeader`, `permRestrictEdit`, `permRestrictSelfConfig`, `permRestrictGoSDK`, `permRestrictEvolutionSetup`, `permRestrictTaskSet`, `permRestrictSelfBranch`, `permPolicyHeader`, `permPolicyNoRules`, `permPolicyNoApplicable`, `permRulesHeader`, `permDecisionsHeader`, `permConditional`, `permMatchLabel`, `permSimpleOnlyLabel`.
- **Тесты**: `TestPolicyAgentViewHelpers` (`internal/permissions/policy_test.go`); `TestAgentPermissionsViewNoPolicyWorker`, `TestAgentPermissionsViewPolicyRules`, `TestAgentPermissionsViewNoApplicableRules`, `TestAgentPermissionsRussian` (`internal/interfaces/tui/agent_permissions_test.go`); в `TestSettingsMenuSimplifiedHasProvidersAndAgents` расширен RU-паритет ключей.
- **Документация**: `docs/en/architecture.md`, `docs/en/tui.md`, `docs/ru/tui.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`.

### English
- **Agent permissions view**: `/settings` → Agents → agent → actions gained a "Permissions…" item (`value: "permissions"`, description — number of available tools, `tui.agent.permissionsDesc`). It opens a read-only scrollable `openAgentPermissionsView` info dialog ("Permissions: <agent>", Esc/Enter closes it and returns to the agent actions); nothing is changed and `ares.db` is not created (`LoadPermissionsPolicy` reads an existing DB).
- **Contents of the view** (`internal/interfaces/tui/agent_permissions.go`): 1) summary — agent, mode, read-only (`permissions.IsReadOnlyRole`), `can_delegate`, `delegate_to`, `max_delegation_depth`; 2) the role's available tools (`roles.ToolsForRole` + `delegate` when `can_delegate`, with the depth), tools of the registry that are not in the role's set ("Not in the role's tools"), role restrictions: read-only (`edit`, `self_config` apply, `go_sdk`/`evolution_setup` install, `task_set_*`) and `self_branch` create/switch for read-only roles and `orchestrator_smart`/`orchestrator`; 3) applicable `permissions_policy` rules (role == agent or `*`/wildcard, tool covers at least one agent tool; policy order, last-match-wins; line `#N tool · role=… · match=… → Allow/Ask/Deny · simple_only`); with an empty policy — "No rules: everything is allowed (taking the read-only role into account)", when rules exist but none applies — "No rules apply to this agent…"; 4) effective decisions for every agent tool (`Policy.EffectiveDecision`: base `Evaluate` decision without arguments + applicable conditional rules marked `#N Allow (match …, simple_only)` — they may change the decision depending on call arguments).
- **`internal/permissions/policy.go`**: new exported helpers `Rule.AppliesToRole`, `Rule.AppliesToTool`, `Rule.Conditional`, `Policy.EffectiveDecision`, `IsReadOnlyRole`; `Evaluate` now reuses `AppliesToTool`/`AppliesToRole` (a single matching implementation, same semantics).
- **i18n** (en/ru, key and verb parity): `tui.agent.permissions`, `permissionsDesc`, `permissionsTitle`, `permSummaryLine`, `permDelegateLine`, `permYes`, `permNo`, `permNone`, `permToolsHeader`, `permToolDelegate`, `permUnavailable`, `permRestrictionsHeader`, `permRestrictEdit`, `permRestrictSelfConfig`, `permRestrictGoSDK`, `permRestrictEvolutionSetup`, `permRestrictTaskSet`, `permRestrictSelfBranch`, `permPolicyHeader`, `permPolicyNoRules`, `permPolicyNoApplicable`, `permRulesHeader`, `permDecisionsHeader`, `permConditional`, `permMatchLabel`, `permSimpleOnlyLabel`.
- **Tests**: `TestPolicyAgentViewHelpers` (`internal/permissions/policy_test.go`); `TestAgentPermissionsViewNoPolicyWorker`, `TestAgentPermissionsViewPolicyRules`, `TestAgentPermissionsViewNoApplicableRules`, `TestAgentPermissionsRussian` (`internal/interfaces/tui/agent_permissions_test.go`); `TestSettingsMenuSimplifiedHasProvidersAndAgents` extended with the new RU key parity entries.
- **Docs**: `docs/en/architecture.md`, `docs/en/tui.md`, `docs/ru/tui.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`.

---

## 2026-12-30 — настройки агентов, часть A: пикер модели только подключённые/видимые модели, «System prompt…» (просмотр/редактирование/сброс)
## 2026-12-30 — agent settings, part A: model picker shows only connected/visible models, "System prompt…" (view/edit/reset)

### Русский
- **Пикер модели агента**: `/settings` → Agents → агент → «Model and effort…» теперь показывает «Default (inherit)» + ТОЛЬКО модели подключённых видимых провайдеров и ТОЛЬКО видимые модели — те же правила, что «Default model»/`/model`: `connectedVisibleProviders()`, scope `ARES_SCOPED_MODELS` (`providers.FilterModels`), `ui_hidden_models` и `hidden: true` в `models.json` (`providers.ModelHiddenForPicker`). Убраны «Show hidden models»/«Hide hidden models» (`toggle_hidden`) и пометка `(hidden)` (ключи `tui.agent.hiddenModels`/`hideHiddenModels`/`hiddenTag` удалены); `agentModelPickerItems(agentName)` без `showHidden`, `openAgentModelPickerBack(agentName, backToActions)` вместо режимов; текущая эффективная модель агента (`agentEffectiveModel` + `providers.MatchIn`) помечается «current» в описании (`modelItemDesc`).
- **System prompt агента**: в действиях агента новый пункт «System prompt…» (`value: "system"`, описание — «по умолчанию (встроенный)» / «свой (agents.json)»): экран `openAgentSystemPromptMenu` — «Показать эффективный промпт» (read-only info-диалог `newInfoDialog`: свой `agents.<id>.system` + runtime-контекст `roles.BuildSystemPrompt` или встроенный дефолт, прокрутка, Esc возвращает в меню), «Редактировать свой промпт…» (внешний редактор `$VISUAL`/`$EDITOR` через `externalEditorFor`, стартует с текущего своего промпта, `\r\n` нормализуется в `\n`, пустой/пробельный текст — сброс override), «Сбросить к умолчанию» (только когда свой промпт задан). Ошибки редактора: `tui.editor.notConfigured` / `tui.editor.failed` (URL-секреты маскируются `MaskURLSecrets`); диалог переоткрывается, файл не создаётся. Запись через новый `roles.SetAgentSystemPrompt` → `PersistSettings(nil, nil)` с откатом файла и проверкой потери primary-роли (как `saveAgentModelBack`); session-level overrides не сбрасываются (промпт не меняет модель сессии); статусы `tui.agent.systemSaved` / `systemResetDone`.
- **`roles.SetAgentSystemPrompt(path, agentID, prompt)`** (`internal/roles/agents_file.go`): нормализация CRLF→LF; пустой/пробельный prompt удаляет `system` (и запись агента, если она опустела), без файла — no-op (файл не создаётся); иначе пишет `agents.<id>.system` атомарно 2-space, сохраняя прочие поля/агентов/`default_agent`, создаёт файл при отсутствии; битый JSON — ошибка без перезаписи; пустые path/agentID — ошибки.
- **i18n** (en/ru, паритет): новые ключи `tui.agent.systemPrompt`, `systemPromptDefaultDesc`, `systemPromptCustomDesc`, `systemPromptTitle`, `systemView`/`systemViewDesc`, `systemEdit`/`systemEditDesc`, `systemReset`/`systemResetDesc`, `systemPromptHint`, `systemSaved`, `systemResetDone`; удалены `tui.agent.hiddenModels`, `tui.agent.hideHiddenModels`, `tui.agent.hiddenTag`.
- **Тесты**: `TestSetAgentSystemPromptWritesPreservesAndResets`, `TestAgentSystemPromptPreservedByModelAndFallbackEdits` (`internal/roles/agents_system_test.go`); `TestAgentSystemPromptViewEditReset`, `TestAgentSystemPromptEditorErrors`, `TestAgentSystemPromptSaveRollbackOnReloadFailure`, `TestAgentSystemPromptLostRoleRollback` (`internal/interfaces/tui/system_prompt_test.go`); `TestAgentModelPickerHiddenModels` заменён на `TestAgentModelPickerConnectedAndVisible` (`providers_menu_test.go`); в `TestAgentSettingsModelEffort`/`TestAgentSettingsResetAndInherit` и `TestAgentsSettingsFromSettingsMenuBackAndSave` провайдеры (openai/deepseek) подключаются перед выбором `preset/...` (пикер теперь только подключённые).
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

### English
- **Agent model picker**: `/settings` → Agents → agent → "Model and effort…" now shows "Default (inherit)" + ONLY models of connected visible providers and ONLY visible models — the same rules as "Default model"/`/model`: `connectedVisibleProviders()`, `ARES_SCOPED_MODELS` scope (`providers.FilterModels`), `ui_hidden_models` and `hidden: true` in `models.json` (`providers.ModelHiddenForPicker`). "Show hidden models"/"Hide hidden models" (`toggle_hidden`) and the `(hidden)` tag were removed (keys `tui.agent.hiddenModels`/`hideHiddenModels`/`hiddenTag` deleted); `agentModelPickerItems(agentName)` without `showHidden`, `openAgentModelPickerBack(agentName, backToActions)` instead of modes; the agent's current effective model (`agentEffectiveModel` + `providers.MatchIn`) is marked "current" in the description (`modelItemDesc`).
- **Agent system prompt**: agent actions gained a new "System prompt…" item (`value: "system"`, description "default (built-in)" / "custom (agents.json)"): `openAgentSystemPromptMenu` — "View effective prompt" (read-only `newInfoDialog`: custom `agents.<id>.system` + runtime context from `roles.BuildSystemPrompt` or the built-in default, scrollable, Esc returns to the menu), "Edit custom prompt…" (external `$VISUAL`/`$EDITOR` editor via `externalEditorFor`, starts with the current custom prompt, `\r\n` normalized to `\n`, empty/whitespace text resets the override), "Reset to default" (only when a custom prompt is set). Editor errors: `tui.editor.notConfigured` / `tui.editor.failed` (URL secrets masked with `MaskURLSecrets`); the menu reopens, no file is created. Saving goes through the new `roles.SetAgentSystemPrompt` → `PersistSettings(nil, nil)` with file rollback and the lost-primary-role guard (like `saveAgentModelBack`); session-level overrides are not reset (the prompt does not change the session model); statuses `tui.agent.systemSaved` / `systemResetDone`.
- **`roles.SetAgentSystemPrompt(path, agentID, prompt)`** (`internal/roles/agents_file.go`): CRLF→LF normalization; empty/whitespace prompt removes `system` (and the agent entry when empty), no-op without a file (no file created); otherwise writes `agents.<id>.system` atomically with 2-space indent, preserving other fields/agents/`default_agent`, creates the file when absent; broken JSON returns an error without overwriting; empty path/agentID return errors.
- **i18n** (en/ru, key parity): new keys `tui.agent.systemPrompt`, `systemPromptDefaultDesc`, `systemPromptCustomDesc`, `systemPromptTitle`, `systemView`/`systemViewDesc`, `systemEdit`/`systemEditDesc`, `systemReset`/`systemResetDesc`, `systemPromptHint`, `systemSaved`, `systemResetDone`; removed `tui.agent.hiddenModels`, `tui.agent.hideHiddenModels`, `tui.agent.hiddenTag`.
- **Tests**: `TestSetAgentSystemPromptWritesPreservesAndResets`, `TestAgentSystemPromptPreservedByModelAndFallbackEdits` (`internal/roles/agents_system_test.go`); `TestAgentSystemPromptViewEditReset`, `TestAgentSystemPromptEditorErrors`, `TestAgentSystemPromptSaveRollbackOnReloadFailure`, `TestAgentSystemPromptLostRoleRollback` (`internal/interfaces/tui/system_prompt_test.go`); `TestAgentModelPickerHiddenModels` replaced by `TestAgentModelPickerConnectedAndVisible` (`providers_menu_test.go`); `TestAgentSettingsModelEffort`/`TestAgentSettingsResetAndInherit` and `TestAgentsSettingsFromSettingsMenuBackAndSave` connect providers (openai/deepseek) before picking `preset/...` (the picker now shows connected providers only).
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-30 — model management: /settings «Fallback» (резервные модели агента) и действия fallback в Models
## 2026-12-30 — model management: /settings "Fallback" (per-agent fallback models) and fallback actions in Models

### Русский
- **Фича 1 (`/settings` → «Fallback»)**: новый пункт сразу после «Модель по умолчанию» — экран просмотра/редактирования цепочки резервных моделей (`agents.json` `agents.<id>.fallback`, ≤8, порядок = порядок попыток). Список агентов (`openFallbackScreen`, primary-агент первым, выбранный помечен «✓ », описание — строка агента + число резервных моделей), выбор агента открывает редактор цепочки (`openFallbackEditor`: позиции «1. <spec>» + «Добавить модель…»; пустая цепочка — подсказка `tui.fallback.empty`, иначе `tui.fallback.hint`); пикер добавления (`openFallbackModelPicker`) — только подключённые видимые провайдеры и видимые модели (scope `ARES_SCOPED_MODELS`, `ui_hidden_models`, `hidden: true` в `models.json`), без дублей (`fallbackChainContains`/`fallbackSpecBase`) и без основной модели самого агента (`agentPrimaryPresetAndModel`); выбор позиции — действия «Переместить вверх» / «Переместить вниз» / «Удалить» (`openFallbackItemActions`); 9-я модель отклоняется ошибкой `tui.fallback.full` (пункт показывает «достигнут максимум 8»); Esc/«Назад»: редактор → список агентов → `/settings`.
- **Запись**: новый `roles.SetAgentFallback(path, agentID, fallback)` (`internal/roles/agents_file.go`) — валидация (непустые trim-спецификации, без дублей — новый ключ `roles.error.agentFallbackDuplicate`, ≤8 — `roles.error.agentFallbackTooLong`), атомарная запись 2-space с сохранением прочих полей/агентов/`default_agent`, создание файла при отсутствии; пустой список удаляет поле `fallback` (и запись агента, если больше полей нет), без файла — no-op. TUI `saveAgentFallback`: `SetAgentFallback` → `PersistSettings(nil, nil)` → при ошибке перезагрузки откат файла (`backupAgentsFile().restore()`), проверка потери primary-роли как в «Агенты», статус `tui.fallback.saved`; session-level overrides не сбрасываются (fallback не меняет модель сессии).
- **Фича 2 (Providers → Models)**: строки моделей помечаются маркером `fallback (<агент>)` (`tui.providers.modelInFallback`) для выбранного агента (выбран в Fallback, иначе primary); действия модели получили «Добавить в fallback» / «Убрать из fallback» (`fb_add`/`fb_remove`, в описании — имя агента, без дублей и без основной модели агента, доступно для видимых моделей) с тем же сохранением/откатом.
- **i18n** (en/ru, паритет): `tui.settings.item.fallback`, `tui.settings.fallbackDesc`, `tui.fallback.*` (`none`, `title`, `agentsTitle`, `agentDesc`, `empty`, `hint`, `add`, `addDesc`, `fullDesc`, `full`, `addTitle`, `noModels`, `itemDesc`, `itemActionsTitle`, `moveUp`/`moveUpDesc`, `moveDown`/`moveDownDesc`, `remove`/`removeDesc`, `saved`), `tui.providers.modelFallbackAdd`/`modelFallbackAddDesc`, `tui.providers.modelFallbackRemove`/`modelFallbackRemoveDesc`, `tui.providers.modelInFallback`, `roles.error.agentFallbackDuplicate`.
- **Тесты**: новые `internal/interfaces/tui/fallback_test.go` (`TestFallbackScreenAddReorderRemove`, `TestFallbackLimitEightAndNineRejected`, `TestFallbackPickerFiltersConnectedAndVisible`, `TestFallbackModelsActionsUseSelectedAgent`, `TestFallbackSaveRollbackOnReloadFailure`, `TestFallbackRussianLabels`), `TestSetAgentFallbackPreservesFieldsValidatesAndClears` в `internal/roles/fallback_test.go`; обновлены `TestSettingsMenuSimplifiedHasProvidersAndAgents`/`TestSettingsMenuHasProvidersItem` (14 пунктов, «Fallback» после «Default model»), RU-паритет ключей.
- **Документация**: `docs/en/architecture.md`, `docs/en/tui.md`, `docs/ru/tui.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`.

### English
- **Feature 1 (`/settings` → "Fallback")**: a new item right after "Default model" — a screen to view/edit the fallback model chain (`agents.json` `agents.<id>.fallback`, ≤8, order = try order). Agent picker (`openFallbackScreen`, primary agent first, selected marked `✓ `, description = agent row + fallback count) opens the chain editor (`openFallbackEditor`: rows `1. <spec>` + "Add model…"; empty chain shows `tui.fallback.empty`, otherwise `tui.fallback.hint`); the add picker (`openFallbackModelPicker`) offers only connected visible providers and visible models (scope `ARES_SCOPED_MODELS`, `ui_hidden_models`, `hidden: true` in `models.json`), never duplicates (`fallbackChainContains`/`fallbackSpecBase`) and never the agent's own primary model (`agentPrimaryPresetAndModel`); selecting a position opens "Move up" / "Move down" / "Remove" (`openFallbackItemActions`); a 9th model is rejected with `tui.fallback.full` (the item shows `maximum 8 reached`); Esc/Back: editor → agent picker → `/settings`.
- **Saving**: new `roles.SetAgentFallback(path, agentID, fallback)` (`internal/roles/agents_file.go`) — validation (trimmed non-empty specs, no duplicates via the new `roles.error.agentFallbackDuplicate`, ≤8 via `roles.error.agentFallbackTooLong`), atomic 2-space write preserving other fields/agents/`default_agent`, creates the file when absent; an empty list removes `fallback` (and the agent entry when nothing else is left), no-op without a file. TUI `saveAgentFallback`: `SetAgentFallback` → `PersistSettings(nil, nil)` → on a reload error the file is rolled back (`backupAgentsFile().restore()`), lost-primary-role guard as in Agents, status `tui.fallback.saved`; session-level overrides are not reset (fallback does not change the session model).
- **Feature 2 (Providers → Models)**: model rows carry a `fallback (<agent>)` marker (`tui.providers.modelInFallback`) for the selected agent (chosen in Fallback, else primary); model actions gained "Add to fallback" / "Remove from fallback" (`fb_add`/`fb_remove`, item description names the agent, no duplicates and never the agent's primary model, visible models only) with the same save/rollback path.
- **i18n** (en/ru, key parity): `tui.settings.item.fallback`, `tui.settings.fallbackDesc`, `tui.fallback.*` (`none`, `title`, `agentsTitle`, `agentDesc`, `empty`, `hint`, `add`, `addDesc`, `fullDesc`, `full`, `addTitle`, `noModels`, `itemDesc`, `itemActionsTitle`, `moveUp`/`moveUpDesc`, `moveDown`/`moveDownDesc`, `remove`/`removeDesc`, `saved`), `tui.providers.modelFallbackAdd`/`modelFallbackAddDesc`, `tui.providers.modelFallbackRemove`/`modelFallbackRemoveDesc`, `tui.providers.modelInFallback`, `roles.error.agentFallbackDuplicate`.
- **Tests**: new `internal/interfaces/tui/fallback_test.go` (`TestFallbackScreenAddReorderRemove`, `TestFallbackLimitEightAndNineRejected`, `TestFallbackPickerFiltersConnectedAndVisible`, `TestFallbackModelsActionsUseSelectedAgent`, `TestFallbackSaveRollbackOnReloadFailure`, `TestFallbackRussianLabels`), `TestSetAgentFallbackPreservesFieldsValidatesAndClears` in `internal/roles/fallback_test.go`; updated `TestSettingsMenuSimplifiedHasProvidersAndAgents`/`TestSettingsMenuHasProvidersItem` (14 items, "Fallback" after "Default model"), RU key parity.
- **Docs**: `docs/en/architecture.md`, `docs/en/tui.md`, `docs/ru/tui.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`.

---

## 2026-12-30 — model management: подключение провайдера не меняет настроенную модель по умолчанию, пункт /settings «Модель по умолчанию», действия по модели в Models
## 2026-12-30 — model management: connecting a provider keeps the configured default model, /settings "Default model" item, per-model actions in Models

### Русский
- **Фича 1 (подключение провайдера не меняет дефолтную модель)**: мастер `/settings` → «Провайдеры» → «Подключиться» записывал `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` и `model_change` в сессию при каждом успешном подключении, даже если глобальная модель уже настроена. **Фикс**: `defaultModelConfigured(rt)` (непустой `ARES_MODEL` в env настроек или процесса) — шаг выбора модели пропускается, модель для пробы берёт `connectProbeModelFor(cfg, p)` (`defaultModel` провайдера → первая модель в scope → текущая глобальная модель); после успешной пробы сохраняется ТОЛЬКО ключ (активным, `SaveProviderKey`), настройки модели и сессия не меняются, статус `tui.providers.connectVerifiedKeep` («Подключено и проверено: X · модель по умолчанию не изменена»). Для первичной настройки (`ARES_MODEL` пуст) поток прежний: ключ → Base URL → модель → проба → ключ + `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` + `model_change`. Веб `POST /api/settings` с одним `api_key` настройки модели не трогает (регрессионный тест).
- **Фича 2 (`/settings` → «Модель по умолчанию»)**: новый пункт сразу после «Агенты» — описание `провайдер/модель` (`providers.Ref` + `/` + `ARES_MODEL`), `openDefaultModelPicker`: только подключённые видимые провайдеры и видимые модели (scope `ARES_SCOPED_MODELS`/`--models`, `ui_hidden_models`, `hidden: true` в `models.json`; текущая модель показывается даже скрытой), текущий провайдер первым, строка `current` при отсутствии текущей в списке, подсказка `tui.defaultModel.hint` над списком; выбор явно задаёт глобальные `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` (`persistModelPreset`), пишет `model_change`, показывает `tui.model.selected` и возвращается в `/settings` с обновлённым описанием пункта.
- **Фича 3 (Models провайдера: маркер и действия по модели)**: в `/settings` → «Провайдеры» → «Модели» → провайдер строка текущей глобальной модели помечена «текущая · »; выбор модели открывает действия `tui.providers.modelActionsTitle` («Модель: <id>»): «Сделать моделью по умолчанию» (только видимая модель подключённого провайдера; `persistModelPreset` + `recordModelChange` + смена глобальных настроек, как `/model`; у текущей модели описание «текущая»), «Скрыть»/«Показать» (`SetProviderModelsHidden`, работает и для скрытых в UI моделей), «Назад»; модель с `hidden: true` в `models.json` только показывает пояснение `tui.providers.modelHiddenFileNote`. Прежний прямой toggle по `m:<id>` заменён этими действиями.
- **i18n** (en/ru, паритет ключей): `tui.settings.item.defaultModel`, `tui.defaultModel.hint`, `tui.providers.connectVerifiedKeep`, `tui.providers.modelActionsTitle`, `tui.providers.modelMakeDefault`/`modelMakeDefaultDesc`, `tui.providers.modelHideAction`/`modelHideActionDesc`, `tui.providers.modelShowAction`/`modelShowActionDesc`.
- **Тесты**: новые `internal/interfaces/tui/default_model_test.go` (`TestConnectKeepsDefaultModelWhenConfigured`, `TestConnectFreshSetupSetsModel`, `TestConnectKeepsDefaultModelWithCustomProvider`, `TestSettingsDefaultModelItemAndPicker`, `TestDefaultModelPickerCurrentModelShownEvenIfHidden`, `TestProviderModelsMakeDefaultAction`); `internal/interfaces/web/providerkeys_test.go` (`TestSettingsPostAPIKeyAloneKeepsDefaultModel`); обновлены `TestSettingsMenuSimplifiedHasProvidersAndAgents`/`TestSettingsMenuHasProvidersItem` (13 пунктов, «Default model» после «Agents», desc `openai/test-model`), `TestProvidersModelsOnlyConnectedAndToggle` (действия модели вместо toggle), `TestProviderModelsRefreshMenuItemSuccessAndApply` (действия → «Hide»), тесты Connect с первичной настройкой переведены на fresh-env `newMenuAppFresh` (и `ARES_MODEL=""`/`ARES_BASE_URL=""` в `newScopedMenuApp`, `TestProviderProbeResultAppearsWithoutKeysInFullscreen`, `TestOpenCodeGoKeyEnvNotPersistedToDB`). Проверки: `go test ./internal/interfaces/tui/ ./internal/i18n/ ./internal/buildinfo/ ./internal/interfaces/web/ -count=1` и полный `go build ./...` + `go vet ./...` + `go test ./...` — зелено; кросс-`go vet` для linux/darwin.
- **Документация**: `docs/en/architecture.md`, `docs/en/tui.md`, `docs/ru/tui.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

### English
- **Feature 1 (connecting a provider keeps the configured default model)**: the `/settings` → "Providers" → "Connect" wizard wrote `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` and a session `model_change` on every successful connect, even when a global default model was already configured. **Fix**: `defaultModelConfigured(rt)` (non-empty `ARES_MODEL` in the settings or process env) — the model step is skipped and the probe model comes from `connectProbeModelFor(cfg, p)` (provider `defaultModel` → first in-scope model → current global model); after a successful probe ONLY the key is saved (as the active key via `SaveProviderKey`), the model settings and the session stay untouched, the status is `tui.providers.connectVerifiedKeep` ("Connected and verified: X · default model unchanged"). For a fresh setup (empty `ARES_MODEL`) the flow is unchanged: key → Base URL → model → probe → key + `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` + `model_change`. Web `POST /api/settings` with an `api_key` alone does not touch model settings (regression test).
- **Feature 2 (`/settings` → "Default model")**: a new item right after "Agents" — description `provider/model` (`providers.Ref` + `/` + `ARES_MODEL`), `openDefaultModelPicker`: only connected visible providers and visible models (scope `ARES_SCOPED_MODELS`/`--models`, `ui_hidden_models`, `hidden: true` in `models.json`; the current model is listed even when hidden), the current provider first, a `current` row when the current model is not listed, the `tui.defaultModel.hint` hint above the list; a choice explicitly sets the global `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` (`persistModelPreset`), writes `model_change`, shows `tui.model.selected` and returns to `/settings` with the item description updated.
- **Feature 3 (provider Models: marker and per-model actions)**: in `/settings` → "Providers" → "Models" → provider the current global default model row is prefixed "current · "; selecting a model opens the `tui.providers.modelActionsTitle` ("Model: <id>") actions: "Make default" (a visible model of a connected provider only; `persistModelPreset` + `recordModelChange` + global settings, same as `/model`; the current default's description is "current"), "Hide"/"Show" (`SetProviderModelsHidden`, also for UI-hidden models), "Back"; a model with `hidden: true` in `models.json` only shows the `tui.providers.modelHiddenFileNote` note. The old direct `m:<id>` toggle is replaced by these actions.
- **i18n** (en/ru, key parity): `tui.settings.item.defaultModel`, `tui.defaultModel.hint`, `tui.providers.connectVerifiedKeep`, `tui.providers.modelActionsTitle`, `tui.providers.modelMakeDefault`/`modelMakeDefaultDesc`, `tui.providers.modelHideAction`/`modelHideActionDesc`, `tui.providers.modelShowAction`/`modelShowActionDesc`.
- **Tests**: new `internal/interfaces/tui/default_model_test.go` (`TestConnectKeepsDefaultModelWhenConfigured`, `TestConnectFreshSetupSetsModel`, `TestConnectKeepsDefaultModelWithCustomProvider`, `TestSettingsDefaultModelItemAndPicker`, `TestDefaultModelPickerCurrentModelShownEvenIfHidden`, `TestProviderModelsMakeDefaultAction`); `internal/interfaces/web/providerkeys_test.go` (`TestSettingsPostAPIKeyAloneKeepsDefaultModel`); updated `TestSettingsMenuSimplifiedHasProvidersAndAgents`/`TestSettingsMenuHasProvidersItem` (13 items, "Default model" after "Agents", desc `openai/test-model`), `TestProvidersModelsOnlyConnectedAndToggle` (model actions instead of toggle), `TestProviderModelsRefreshMenuItemSuccessAndApply` (actions → "Hide"), fresh-setup Connect tests moved to the fresh env (`newMenuAppFresh`, plus `ARES_MODEL=""`/`ARES_BASE_URL=""` in `newScopedMenuApp`, `TestProviderProbeResultAppearsWithoutKeysInFullscreen`, `TestOpenCodeGoKeyEnvNotPersistedToDB`). Checks: `go test ./internal/interfaces/tui/ ./internal/i18n/ ./internal/buildinfo/ ./internal/interfaces/web/ -count=1` and the full `go build ./...` + `go vet ./...` + `go test ./...` — green; cross `go vet` for linux/darwin.
- **Docs**: `docs/en/architecture.md`, `docs/en/tui.md`, `docs/ru/tui.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-30 — build: версия в свойствах exe (Windows VERSIONINFO resource)
## 2026-12-30 — build: version in exe properties (Windows VERSIONINFO resource)

### Русский
- **Фича**: версия сборки теперь видна в свойствах `ares.exe` (Проводник → Свойства → Подробно: `FileVersion`/`ProductVersion`, `FileDescription`, `ProductName`, `CompanyName`, `InternalName`, `OriginalFilename`, `LegalCopyright`, `Comments` = `commit <sha>`).
- Генератор `internal/winres` (чистый Go, только stdlib): собирает COFF-объект `.syso` с одной секцией `.rsrc` (RT_VERSION 16 → id 1 → lang 0x0409 → data entry codepage 1200) и блоком `VS_VERSION_INFO` (`VS_FIXEDFILEINFO` 0xFEEF04BD, 4-числовые file/product version, VOS_NT_WINDOWS32, VFT_APP, flagsMask 0x3F; `StringFileInfo` 040904b0; `VarFileInfo` Translation 0409/04b0). Машины: amd64 0x8664, arm64 0xaa64, 386 0x014c.
- Важно: в объекте есть section symbol `.rsrc` и одна релокация ADDR32NB по полю `IMAGE_RESOURCE_DATA_ENTRY.OffsetToData` — линкер (Go `cmd/link` `addpersrc`) патчит это поле в RVA образа секции; без релокации Windows не находит ресурс (`GetFileVersionInfoSize` → `ERROR_RESOURCE_TYPE_NOT_FOUND`, свойства exe пустые). Вывод детерминирован (TimeDateStamp 0, фиксированный порядок строк, без обхода map).
- `ParseVersion` (git describe): `v0.0.0.84` → `{0,0,0,84}`; `v0.0.0.84-5-gabcdef1` (суффикс срезается с первого `-`/`+`) → `{0,0,0,84}`; `v1.2.3` → `{1,2,3,0}`; нечисловое (`dev`, голый хеш, пустая строка, компонент > 65535) → `{0,0,0,0}`; `ProductVersion` — строка версии как есть, `FileVersion` — `X.Y.Z.W` из чисел.
- CLI `scripts/winres`: `go run ./scripts/winres [-arch amd64|arm64|386] [-version V] [-commit SHA] [-out PATH] [-description S] [-product S] [-company S] [-copyright S] [-original-filename S] [-internal-name S]`; `-version`/`-commit` по умолчанию берутся из git (`git describe --tags --always` / `git rev-parse --short HEAD`), выход по умолчанию `cmd/ares/rsrc_windows_<arch>.syso`.
- Интеграция: `scripts/build.ps1` перед `go build` пересоздаёт `.syso` через `go run ./scripts/winres` и печатает `FileVersion`/`ProductVersion`/`FileDescription` собранного exe; `.github/workflows/release.yml` (windows-строка матрицы) добавляет шаг `Windows version resource` перед сборкой; `internal/trial` (`BuildWithOptions` и `buildProductionBinary`) пишет `.syso` перед `go build` (только Windows-хост, только при наличии `cmd/ares`; иначе no-op; ошибка → тот же путь «сборка не удалась»). `*.syso` добавлен в `.gitignore`.
- **Тесты**: `internal/winres/winres_test.go` (`TestParseVersion`, `TestGenerateVersionBlobStructure`, `TestGenerateDeterministic`, `TestGeneratedSysoParsesWithDebugPE`, `TestGenerateUnsupportedArch`, `TestVersionStringsForDevAndDescribe`, `TestDefaultOutputPath`, `TestWriteFile`, `TestSupportedArch`); `internal/trial/winres_test.go` (`TestWriteWindowsVersionResourcesNoPackageDirIsNoop`, `TestWriteWindowsVersionResourcesWritesSyso`, `TestBuildWritesWindowsVersionResource`). Проверено реальной линковкой (`go build ./cmd/ares` с `.syso`): `FileVersion` 0.0.0.84, `ProductVersion` v0.0.0.84, для `dev` — 0.0.0.0 / dev.
- **Документация**: `docs/en/architecture.md` (Build with provenance, Layout, Versions and releases, Build provenance), `docs/en/evolution.md`, `docs/ru/evolution.md`, `docs/en/testing.md`, `readme.md`.

### English
- **Feature**: the build version is now visible in `ares.exe` properties (Explorer → Properties → Details: `FileVersion`/`ProductVersion`, `FileDescription`, `ProductName`, `CompanyName`, `InternalName`, `OriginalFilename`, `LegalCopyright`, `Comments` = `commit <sha>`).
- Generator `internal/winres` (pure Go, stdlib only): builds a COFF `.syso` object with a single `.rsrc` section (RT_VERSION 16 → id 1 → lang 0x0409 → data entry codepage 1200) and a `VS_VERSION_INFO` blob (`VS_FIXEDFILEINFO` 0xFEEF04BD, 4-number file/product version, VOS_NT_WINDOWS32, VFT_APP, flagsMask 0x3F; `StringFileInfo` 040904b0; `VarFileInfo` Translation 0409/04b0). Machines: amd64 0x8664, arm64 0xaa64, 386 0x014c.
- Note: the object carries a `.rsrc` section symbol and one ADDR32NB relocation on `IMAGE_RESOURCE_DATA_ENTRY.OffsetToData` — the linker (Go `cmd/link` `addpersrc`) patches that field to the image RVA of the section; without the relocation Windows does not find the resource (`GetFileVersionInfoSize` → `ERROR_RESOURCE_TYPE_NOT_FOUND`, exe properties stay empty). Output is deterministic (TimeDateStamp 0, fixed string order, no map iteration).
- `ParseVersion` (git describe): `v0.0.0.84` → `{0,0,0,84}`; `v0.0.0.84-5-gabcdef1` (suffix cut at the first `-`/`+`) → `{0,0,0,84}`; `v1.2.3` → `{1,2,3,0}`; non-numeric (`dev`, bare hash, empty string, component > 65535) → `{0,0,0,0}`; `ProductVersion` is the version string as is, `FileVersion` is `X.Y.Z.W` from the numbers.
- CLI `scripts/winres`: `go run ./scripts/winres [-arch amd64|arm64|386] [-version V] [-commit SHA] [-out PATH] [-description S] [-product S] [-company S] [-copyright S] [-original-filename S] [-internal-name S]`; `-version`/`-commit` default to git (`git describe --tags --always` / `git rev-parse --short HEAD`), default output `cmd/ares/rsrc_windows_<arch>.syso`.
- Integration: `scripts/build.ps1` regenerates the `.syso` via `go run ./scripts/winres` before `go build` and prints `FileVersion`/`ProductVersion`/`FileDescription` of the built exe; `.github/workflows/release.yml` (windows matrix row) adds a `Windows version resource` step before the build; `internal/trial` (`BuildWithOptions` and `buildProductionBinary`) writes the `.syso` before `go build` (Windows host only, only when `cmd/ares` exists; otherwise no-op; an error goes through the same "build failed" path). `*.syso` added to `.gitignore`.
- **Tests**: `internal/winres/winres_test.go` (`TestParseVersion`, `TestGenerateVersionBlobStructure`, `TestGenerateDeterministic`, `TestGeneratedSysoParsesWithDebugPE`, `TestGenerateUnsupportedArch`, `TestVersionStringsForDevAndDescribe`, `TestDefaultOutputPath`, `TestWriteFile`, `TestSupportedArch`); `internal/trial/winres_test.go` (`TestWriteWindowsVersionResourcesNoPackageDirIsNoop`, `TestWriteWindowsVersionResourcesWritesSyso`, `TestBuildWritesWindowsVersionResource`). Verified with a real link (`go build ./cmd/ares` with the `.syso`): `FileVersion` 0.0.0.84, `ProductVersion` v0.0.0.84, for `dev` — 0.0.0.0 / dev.
- **Docs**: `docs/en/architecture.md` (Build with provenance, Layout, Versions and releases, Build provenance), `docs/en/evolution.md`, `docs/ru/evolution.md`, `docs/en/testing.md`, `readme.md`.

---

## 2026-12-30 — audit lows: лимит knowledge_write и капы knowledge_search, ограниченный usage.jsonl, проверка ctx между шагами, ошибка записи частичного ответа, ретрай rename на Windows
## 2026-12-30 — audit lows: knowledge_write size limit and knowledge_search caps, bounded usage.jsonl, loop ctx check, partial-save error detail, Windows rename retry

### Русский
- **Дефект 1 (high, knowledge: обход капов и symlink в поиске, «мёртвые» большие заметки)**: `Store.Write` принимал заметку любого размера, но в авто-контекст она никогда не попадала (`SearchRelevantCtx` пропускает файлы > 1 MiB), а `Store.Search` (`knowledge_search`) читал все `.md` целиком без капов и без проверки symlink/нерегулярных файлов. **Фикс**: `maxNoteBytes = 1 << 20` (в `relevant.go` `maxRelevantSingleFileBytes = maxNoteBytes`); `Write` отклоняет слишком большую заметку локализованной ошибкой `knowledge.error.noteTooLarge` (ранняя проверка размера `content` до локов — на диске ничего не создаётся; точная проверка сериализованного файла перед записью; без молчаливой обрезки); `Search` применяет те же капы, что `SearchRelevant` (`os.Lstat`, пропуск symlink/нерегулярных/>1 MiB, `maxRelevantScanNotes`/`maxRelevantScanBytes`), обновлено описание тула `knowledge_write`. **Тесты**: `TestWriteRejectsOversizedNote`, `TestSearchSkipsOversizedAndSymlinkFiles`, `TestSearchCaps` (`internal/knowledge/store_test.go`); `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`, `docs/en/testing.md`.
- **Дефект 2 (medium, неограниченный рост usage.jsonl)**: `AddUsage` дописывал записи в `<session>.usage.jsonl` без лимита, `readUsageLocked` читал файл целиком. **Фикс**: лимит `maxUsageFileBytes` (1 MiB): `AddUsage` дописывает, пока файл влезает, иначе атомарно переписывает файл (`rewriteUsageLocked` → `fsutil.WriteFileAtomic` под `s.mu` и `lockDataDirWrite`), оставляя самые свежие целые записи (новая сохраняется всегда); `readUsageLocked` читает не больше последнего 1 MiB (первая частичная строка хвоста пропускается), неразбираемые/оборванные строки по-прежнему пропускаются. **Тесты**: `internal/storage/usage_rotation_test.go` (`TestAddUsageCapsFileSizeAndKeepsNewest`, `TestReadUsageCapsLegacyOversizedFile`); `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`, `docs/en/agent.md`, `docs/en/testing.md`.
- **Дефект 3 (medium, лишний запрос к LLM после отмены)**: после батча инструментов при отменённом ctx (или инъекции очереди) цикл `RunAgent` начинал новый шаг и делал ещё один LLM-запрос. **Фикс**: `internal/agent/loop.go` — в начале каждой итерации цикла проверяется `ctx.Err()`: при отмене испускается `EventError` и возвращается `ctx.Err()` (парные tool-результаты уже записаны в историю). **Тесты**: переписаны `TestRunAgentCancelledBatchRecordsToolMessagesWithoutNextLLMCall`, `TestRunAgentToolCancelDuringExecutionRecordsRemainingToolMessagesWithoutNextLLMCall`, новый `TestRunAgentCancelDuringToolBatchNoNextLLMRequest` (`internal/agent/resilience_test.go`); `docs/en/architecture.md`.
- **Дефект 4 (medium, молчаливая потеря частичного ответа)**: ошибка `push(partial)` при сохранении частичного assistant-текста после стриминговых дельт игнорировалась. **Фикс**: ошибка записи добавляется к ошибке хода `<исходная ошибка>; <agent.partialSaveFailed: деталь (redacted)>` через `%w` (`errors.Is`/`errors.As` сохраняются) и попадает в `EventError`; новый i18n-ключ `agent.partialSaveFailed` (en/ru). **Тест**: `TestPartialAssistantPushFailureReportedOnCancel` (`internal/agent/partial_cancel_test.go`); `docs/en/architecture.md`, `docs/en/testing.md`.
- **Дефект 5 (medium, флейк rename на Windows)**: `WriteFileAtomic` вызывал `os.Rename` один раз; на Windows `MoveFileEx` падает с `ERROR_ACCESS_DENIED`/`ERROR_SHARING_VIOLATION`/`ERROR_LOCK_VIOLATION`, если целевой файл на мгновение открыт другим процессом (антивирус/индексатор/читатель) — флейк `TestEditParallelFileLock`. **Фикс**: `rename_windows.go` — ограниченный ретрай rename с экспоненциальным backoff 5→50 мс и общим дедлайном 1.5 с только для временных ошибок шаринга (прочие ошибки сразу), `rename_other.go` — один `os.Rename` для не-Windows. **Тесты**: `internal/fsutil/rename_windows_test.go` (`TestIsRetryableRenameError`, `TestRenameFileAtomicRetriesTransientErrors`, `TestRenameFileAtomicNonRetryableAndDeadline`, Windows-only); `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Defect 1 (high, knowledge: cap/symlink bypass in search, oversized notes never reached auto-context)**: `Store.Write` accepted a note of any size, but it could never enter the auto-context (`SearchRelevantCtx` skips files > 1 MiB), while `Store.Search` (`knowledge_search`) read every `.md` file whole without caps and without symlink/non-regular checks. **Fix**: `maxNoteBytes = 1 << 20` (`relevant.go`: `maxRelevantSingleFileBytes = maxNoteBytes`); `Write` rejects an oversized note with the localized `knowledge.error.noteTooLarge` error (early `content` size check before locking — nothing is created on disk; exact serialized-file check before writing; no silent truncation); `Search` applies the same caps as `SearchRelevant` (`os.Lstat`, skips symlinks/non-regular/>1 MiB, `maxRelevantScanNotes`/`maxRelevantScanBytes`), `knowledge_write` tool description updated. **Tests**: `TestWriteRejectsOversizedNote`, `TestSearchSkipsOversizedAndSymlinkFiles`, `TestSearchCaps` (`internal/knowledge/store_test.go`); `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`, `docs/en/testing.md`.
- **Defect 2 (medium, unbounded usage.jsonl growth)**: `AddUsage` appended to `<session>.usage.jsonl` without a limit and `readUsageLocked` read the whole file. **Fix**: `maxUsageFileBytes` (1 MiB): `AddUsage` appends while the file fits, otherwise atomically rewrites it (`rewriteUsageLocked` → `fsutil.WriteFileAtomic` under `s.mu` and `lockDataDirWrite`), keeping the newest whole records (the new record is always kept); `readUsageLocked` reads at most the last 1 MiB (the first partial line of the tail is skipped), unparseable/truncated lines are still skipped. **Tests**: `internal/storage/usage_rotation_test.go` (`TestAddUsageCapsFileSizeAndKeepsNewest`, `TestReadUsageCapsLegacyOversizedFile`); `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`, `docs/en/agent.md`, `docs/en/testing.md`.
- **Defect 3 (medium, extra LLM request after cancel)**: after a tool batch with a cancelled ctx (or queue injection) the `RunAgent` loop started a new step and issued one more LLM request. **Fix**: `internal/agent/loop.go` — every loop iteration starts with a `ctx.Err()` check: on cancel it emits `EventError` and returns `ctx.Err()` (paired tool results are already pushed). **Tests**: rewritten `TestRunAgentCancelledBatchRecordsToolMessagesWithoutNextLLMCall`, `TestRunAgentToolCancelDuringExecutionRecordsRemainingToolMessagesWithoutNextLLMCall`, new `TestRunAgentCancelDuringToolBatchNoNextLLMRequest` (`internal/agent/resilience_test.go`); `docs/en/architecture.md`.
- **Defect 4 (medium, silent loss of partial answer)**: the `push(partial)` error when saving the partial assistant text after streamed deltas was ignored. **Fix**: the save failure is appended to the turn error as `<original error>; <agent.partialSaveFailed detail (redacted)>` via `%w` (`errors.Is`/`errors.As` keep working) and reaches `EventError`; new i18n key `agent.partialSaveFailed` (en/ru). **Test**: `TestPartialAssistantPushFailureReportedOnCancel` (`internal/agent/partial_cancel_test.go`); `docs/en/architecture.md`, `docs/en/testing.md`.
- **Defect 5 (medium, Windows rename flake)**: `WriteFileAtomic` called `os.Rename` once; on Windows `MoveFileEx` fails with `ERROR_ACCESS_DENIED`/`ERROR_SHARING_VIOLATION`/`ERROR_LOCK_VIOLATION` when the target file is briefly open in another process (antivirus/indexer/reader) — the `TestEditParallelFileLock` flake. **Fix**: `rename_windows.go` — bounded rename retry with exponential backoff 5→50 ms and an overall 1.5 s deadline only for transient sharing errors (other errors fail immediately), `rename_other.go` — a single `os.Rename` on non-Windows. **Tests**: `internal/fsutil/rename_windows_test.go` (`TestIsRetryableRenameError`, `TestRenameFileAtomicRetriesTransientErrors`, `TestRenameFileAtomicNonRetryableAndDeadline`, Windows-only); `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — input/parse lows: смешанные переводы строк в edit, канонические refcounted path-локи, `${ENV}`-only в MCP headers, ошибка меты в GetMessages
## 2026-12-30 — input/parse lows: mixed EOLs preserved in edit, canonical refcounted path write locks, `${ENV}`-only MCP header expansion, GetMessages meta error

### Русский
- **Дефект 1 (medium, порча переводов строк в edit)**: `internal/tools/builtin/edit.go` при наличии хотя бы одного `\r\n` перезаписывал файл целиком в CRLF (`strings.ReplaceAll(replaced, "\n", "\r\n")`), молча меняя окончания строк LF в смешанном файле (а файл только с LF никогда не получал CRLF из `new_string`). **Фикс**: байт-точная замена — хелперы `normalizeNewlines` (norm + карта индексов `idx`) и `eolStyle`; меняются только байты заменяемых фрагментов, новые строки `new_string` получают стиль перевода строки фрагмента (или ближайшей строки файла), `\n`/`\r\n` в `old_string` по-прежнему совпадают с любым переводом строки, байты вне фрагмента не тронуты; обновлены `Description` и doc-комментарии. **Тесты**: `TestEditMixedLineEndingsPreserved`; `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`.
- **Дефект 2 (medium, гонка path-локов и рост карты)**: `internal/tools/builtin/write_lock.go` (`pathWriteLocks sync.Map`) использовал ключ `filepath.Clean` — разные написания одного файла (junction, 8.3 short name, хвостовые пробелы, регистр) получали разные мьютексы, а записи карты никогда не удалялись. **Фикс**: `pathLockKey` (канонический путь через `RealpathOfNearestExisting`, на Windows в нижнем регистре), `acquirePathWriteLock` с подсчётом ссылок (`pathLocks` map + `pathLocksMu`), запись удаляется при `refs == 0`; порядок захвата `pathLocksMu` (кратко) → `entry.mu`, порядок path-lock → `snapshots.Store.mu` сохранён. **Тесты**: `write_lock_test.go` (`TestPathLockKeyCanonical`, `TestWithPathWriteLockSerializesSameFileSpellings`, `TestPathWriteLocksMapNoGrowth`, `TestPathWriteLockMutualExclusion`), `write_lock_windows_test.go` (`TestPathLockKeyWindowsNormalization`); `docs/en/architecture.md`, `docs/en/testing.md`.
- **Дефект 3 (medium, порча токенов с `$` в MCP headers)**: `applyHeaders` (`internal/mcp/http.go`) раскрывал значения через `os.Expand`, трактуя `$NAME` без скобок и `$1`/`$$`/`$@` как ссылки — токен `Bearer ab$cd12` превращался в `Bearer ab` (тихая поломка авторизации). **Фикс**: `expandHeaderEnv` раскрывает только `${NAME}` (имя `[A-Za-z_][A-Za-z0-9_]*`, отсутствующая переменная → пустая строка, значение регистрируется как секрет), любой другой `$` остаётся буквально; `applyHeaders` использует его, остальная логика (secret-заголовки, `authSchemeToken`, протокольные заголовки) не изменена. **Тесты**: `TestExpandHeaderEnv`; `docs/en/mcp.md`, `docs/ru/mcp.md`, `docs/en/architecture.md`, `AGENTS.md`.
- **Дефект 4 (medium, молчаливая ошибка меты в GetMessages)**: `readMessagesLocked` (`internal/storage/tree.go`) игнорировал ошибку `getSessionLocked` (`session, _ := ...`) — при повреждённом `<id>.json` транскрипт молча строился от последней записи файла, тогда как `GetBranchEntries` возвращал ошибку. **Фикс**: `readMessagesLocked` возвращает ошибку чтения/повреждения меты (отсутствие меты по-прежнему не ошибка). **Тесты**: `messages_meta_test.go` (`TestGetMessagesCorruptMetaReturnsError`); `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Defect 1 (medium, EOL corruption in edit)**: `internal/tools/builtin/edit.go` rewrote the whole file as CRLF whenever it contained at least one `\r\n` (`strings.ReplaceAll(replaced, "\n", "\r\n")`), silently changing LF line endings in a mixed file (and a pure-LF file could never receive CRLF from `new_string`). **Fix**: byte-exact replacement — helpers `normalizeNewlines` (norm + `idx` index map) and `eolStyle`; only bytes of the replaced fragments change, new lines of `new_string` take the EOL style of the replaced fragment (or of the nearest file line), `\n`/`\r\n` in `old_string` still match any line ending, bytes outside the fragment are untouched; `Description` and doc comments updated. **Tests**: `TestEditMixedLineEndingsPreserved`; `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`.
- **Defect 2 (medium, path lock race and map growth)**: `internal/tools/builtin/write_lock.go` (`pathWriteLocks sync.Map`) used a `filepath.Clean` key — different spellings of one file (junction, 8.3 short name, trailing spaces, case) got different mutexes, and map entries were never deleted. **Fix**: `pathLockKey` (canonical path via `RealpathOfNearestExisting`, lowercased on Windows), `acquirePathWriteLock` with refcounting (`pathLocks` map + `pathLocksMu`), the entry is deleted at `refs == 0`; lock order `pathLocksMu` (brief) → `entry.mu`, path-lock → `snapshots.Store.mu` preserved. **Tests**: `write_lock_test.go` (`TestPathLockKeyCanonical`, `TestWithPathWriteLockSerializesSameFileSpellings`, `TestPathWriteLocksMapNoGrowth`, `TestPathWriteLockMutualExclusion`), `write_lock_windows_test.go` (`TestPathLockKeyWindowsNormalization`); `docs/en/architecture.md`, `docs/en/testing.md`.
- **Defect 3 (medium, `$` tokens corrupted in MCP headers)**: `applyHeaders` (`internal/mcp/http.go`) expanded values via `os.Expand`, treating `$NAME` without braces and `$1`/`$$`/`$@` as references — `Bearer ab$cd12` became `Bearer ab` (silent auth breakage). **Fix**: `expandHeaderEnv` expands only `${NAME}` (name `[A-Za-z_][A-Za-z0-9_]*`, missing variable → empty string, value registered as a secret), any other `$` stays literal; `applyHeaders` uses it, the rest (secret headers, `authSchemeToken`, protocol headers) unchanged. **Tests**: `TestExpandHeaderEnv`; `docs/en/mcp.md`, `docs/ru/mcp.md`, `docs/en/architecture.md`, `AGENTS.md`.
- **Defect 4 (medium, swallowed metadata error in GetMessages)**: `readMessagesLocked` (`internal/storage/tree.go`) ignored the `getSessionLocked` error (`session, _ := ...`) — with a corrupt `<id>.json` the transcript was silently built from the last file entry, while `GetBranchEntries` returned an error. **Fix**: `readMessagesLocked` propagates a metadata read/corruption error (a missing metadata file is still not an error). **Tests**: `messages_meta_test.go` (`TestGetMessagesCorruptMetaReturnsError`); `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — security: маскировка query-секретов в выводе тулов, URL в ошибках sdk/updater, редиректы updater, IPv4-translated в web_fetch, handle в KillPID
## 2026-12-30 — security: query-secret masking in tool output, masked sdk/updater URLs, updater redirects, IPv4-translated web_fetch skip, KillPID handle release

### Русский
- **Дефект 1 (high, утечка query/fragment-секретов)**: `shell_exec`, `shell_process`, `self_log`, `self_diff` маскировали только userinfo (`security.Redact(security.MaskURLs(...))`), поэтому `?api_key=`, `?token=`, `#access_token=` попадали в результат тула, сессию и контекст LLM. **Фикс**: `internal/tools/builtin/shell.go`, `internal/tools/builtin/self.go`, `internal/selfupdate/bgproc.go` — вывод проходит `security.MaskURLSecrets` (userinfo + секретные query/fragment-параметры + `Redact`). **Тесты**: `TestShellExecMasksQuerySecrets`, `TestSelfLogAndDiffMaskQuerySecrets`, расширен `TestShellProcessMasksSecretAndCapsOutput`; обновлены `AGENTS.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/config.md`, `docs/ru/config.md`.
- **Дефект 2 (high, сырой base URL в ошибках)**: `sdkErr` (`internal/sdk/install.go`) подставлял сырой `BaseURL` (`ARES_GO_DL_URL`, возможны userinfo и query-секреты) и `%v *url.Error` в `sdk.error.index`/`sdk.error.download`, уходящие в CLI и тулы `go_sdk`/`evolution_setup`. **Фикс**: `sdkErr` прогоняет текст через `security.MaskURLSecrets`. **Тесты**: `TestInstallErrorsMaskBaseURLSecrets`; `docs/en/architecture.md` (`internal/sdk/`).
- **Дефект 3 (high, редиректы и таймаут updater)**: `LatestRelease` и `fetchLimited` (`internal/updater/updater.go`) использовали клиент без `CheckRedirect`/`Timeout`: редирект мог уйти на `http://`/другой хост мимо `validUpdateURL`, а запрос без дедлайна висел бесконечно. **Фикс**: `updateHTTPClient` (копия клиента: таймаут 30 s — метаданные, 5 min — скачивание; `CheckRedirect` валидирует каждый редирект, лимит 10, прежний CheckRedirect вызывается после) и `maskURLError` (маскирует URL в `*url.Error`, сохраняя `Unwrap`). **Тесты**: `TestFetchLimitedRedirectValidation`, `TestUpdateHTTPClient`, `TestLatestReleaseRedirectValidation`; `docs/en/architecture.md`, `docs/en/testing.md`.
- **Дефект 4 (medium, SSRF-дыра web_fetch)**: IPv4-translated адреса (`::ffff:0:127.0.0.1`, `::ffff:0:10.0.0.1`, `::ffff:0:169.254.169.254`) не блокировались (префикс `::ffff:0:0:0/96` отсутствовал), а проверка схемы в `validateWebFetchURL` была мёртвой (вызывающие проверяют схему сами). **Фикс**: `internal/tools/builtin/webfetch.go` — добавлены префиксы `::ffff:0:0:0/96` (IPv4-translated) и `::ffff:0:0/96` (mapped, defense-in-depth), мёртвая проверка схемы удалена, doc-комментарий уточнён. **Тесты**: расширены `TestIsBlockedWebFetchIP` и `TestWebFetchBlocksNonPublicTargets`, новый `TestWebFetchRejectsUnsupportedSchemeRedirect`; обновлены `docs/en/agent.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`.
- **Дефект 5 (medium, утечка handle на Windows)**: `KillPID` (`internal/selfupdate/kill_windows.go`) не закрывал handle процесса, открытый `os.FindProcess`; кроме того, после успешного `taskkill /T /F` повторный `TerminateProcess` возвращал `Access denied` и `KillPID` ошибочно сообщал ошибку для уже убитого процесса. **Фикс**: `defer p.Release()` (как в `ProcessAlive`); в `killProcessTree` при успешном `taskkill` возвращается `nil`. **Тест**: новый `internal/selfupdate/kill_windows_test.go` `TestKillPIDStopsChildProcess`.

### English
- **Defect 1 (high, query/fragment secret leak)**: `shell_exec`, `shell_process`, `self_log` and `self_diff` masked only URL userinfo (`security.Redact(security.MaskURLs(...))`), so `?api_key=`, `?token=`, `#access_token=` values reached the tool result, session and LLM context. **Fix**: `internal/tools/builtin/shell.go`, `internal/tools/builtin/self.go`, `internal/selfupdate/bgproc.go` — output passes `security.MaskURLSecrets` (userinfo + secret query/fragment parameters + `Redact`). **Tests**: `TestShellExecMasksQuerySecrets`, `TestSelfLogAndDiffMaskQuerySecrets`, extended `TestShellProcessMasksSecretAndCapsOutput`; updated `AGENTS.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/config.md`, `docs/ru/config.md`.
- **Defect 2 (high, raw base URL in errors)**: `sdkErr` (`internal/sdk/install.go`) interpolated the raw `BaseURL` (`ARES_GO_DL_URL` may carry userinfo and query secrets) and `%v *url.Error` into `sdk.error.index`/`sdk.error.download` messages reaching the CLI and the `go_sdk`/`evolution_setup` tools. **Fix**: `sdkErr` passes the text through `security.MaskURLSecrets`. **Tests**: `TestInstallErrorsMaskBaseURLSecrets`; `docs/en/architecture.md` (`internal/sdk/`).
- **Defect 3 (high, updater redirects and timeout)**: `LatestRelease` and `fetchLimited` (`internal/updater/updater.go`) used a client without `CheckRedirect`/`Timeout`: a redirect could go to `http://`/another host bypassing `validUpdateURL`, and a request without a deadline could hang forever. **Fix**: `updateHTTPClient` (client copy: timeout 30 s for metadata, 5 min for downloads; `CheckRedirect` validates every redirect, limit 10, the caller's CheckRedirect is called after) and `maskURLError` (masks the URL in `*url.Error`, preserving `Unwrap`). **Tests**: `TestFetchLimitedRedirectValidation`, `TestUpdateHTTPClient`, `TestLatestReleaseRedirectValidation`; `docs/en/architecture.md`, `docs/en/testing.md`.
- **Defect 4 (medium, web_fetch SSRF hole)**: IPv4-translated addresses (`::ffff:0:127.0.0.1`, `::ffff:0:10.0.0.1`, `::ffff:0:169.254.169.254`) were not blocked (the `::ffff:0:0:0/96` prefix was missing) and the scheme check in `validateWebFetchURL` was dead (callers check the scheme themselves). **Fix**: `internal/tools/builtin/webfetch.go` — added `::ffff:0:0:0/96` (IPv4-translated) and `::ffff:0:0/96` (mapped, defense-in-depth), removed the dead scheme check, updated the doc comment. **Tests**: extended `TestIsBlockedWebFetchIP` and `TestWebFetchBlocksNonPublicTargets`, new `TestWebFetchRejectsUnsupportedSchemeRedirect`; updated `docs/en/agent.md`, `docs/en/config.md`, `docs/ru/config.md`, `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`.
- **Defect 5 (medium, Windows handle leak)**: `KillPID` (`internal/selfupdate/kill_windows.go`) did not release the process handle opened by `os.FindProcess`; also, after a successful `taskkill /T /F` the follow-up `TerminateProcess` returned `Access denied`, so `KillPID` reported an error for an already killed process. **Fix**: `defer p.Release()` (as in `ProcessAlive`); `killProcessTree` returns `nil` when `taskkill` succeeded. **Test**: new `internal/selfupdate/kill_windows_test.go` `TestKillPIDStopsChildProcess`.

---

## 2026-12-30 — config: в env экспортируются только известные ключи настроек (whitelist)
## 2026-12-30 — config: only known settings keys are exported into env (whitelist)

### Русский
- **Дефект (medium, утечка служебных настроек в окружение)**: `config.LoadSettings`
  (`internal/config/dotenv.go`) экспортировал в окружение процесса ВСЕ строки таблицы `settings`. Вместе с
  конфиг-ключами в env процесса и всех дочерних процессов (`go test`/`self_checks`/`self_merge`/`shell_exec`/
  MCP) попадали служебные/UI-ключи, которые ARES читает напрямую из БД: `ui_hidden_models`
  (`internal/app/hidden_models.go`) и `permissions_policy` (`internal/app/permissions.go`), а также любые
  неизвестные строки; это загрязняло дочернее окружение и ломало изоляцию тестов.
- **Фикс**: `internal/config/dotenv.go` — whitelist известных конфиг-ключей. Глобальный набор
  `settingsEnvKeys` (`buildSettingsEnvKeys()`) — ВСЕ глобальные ключи `ARES_*`, читаемые прод-кодом: 13 ключей
  `self_config` (`ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`,
  `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`,
  `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION`); ключи `LoadConfig`
  (`ARES_DATA_DIR`, `ARES_KNOWLEDGE_DIR`, `ARES_HOST`, `ARES_PORT`, `ARES_MAX_TOKENS`, `ARES_LLM_RETRIES`,
  `ARES_MAX_STEPS`, `ARES_MAX_COST_USD`, `ARES_KNOWLEDGE_AUTO_CONTEXT`, `ARES_MODEL_CONTEXT_DETECT`,
  `ARES_SCOPED_MODELS`, `ARES_STATUS_CONTEXT`, `ARES_MOUSE`); файлы ролей (`ARES_AGENTS_FILE`,
  `ARES_ROLES_FILE`); прочие (`ARES_WORKSPACE`, `ARES_OPEN_SESSION`, `ARES_UPDATE_CHECK`, `ARES_UPDATE_API_URL`,
  `ARES_THEME`, `ARES_TUI`, `ARES_WEB_TOKEN`, `ARES_GO_SDK_DIR`, `ARES_GO_DL_URL`, `ARES_GO_NO_PATH`,
  `ARES_SRC_DIR`, `ARES_SRC_URL`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`). Плюс роль-специфичные ключи
  `ARES_<PREFIX>_<SUFFIX>` (`isRoleSettingsEnvKey`: суффиксы `MODEL`, `BASE_URL`, `API_KEY`, `PROVIDER`,
  `REASONING_EFFORT`, `LLM_TIMEOUT`; `<PREFIX>` непустой из `A-Z0-9_` — встроенные и кастомные роли; сюда не
  попадают `ARES_API_KEY`/`ARES_LLM_TIMEOUT`). Плюс env-имена ключей провайдеров: набор встроенных пресетов в
  `settingsEnvKeys` И рантайм-набор `providers.Load(settingsDir)` (`models.json` `keyEnv`/`keyEnvs`). В
  export-цикле `LoadSettings` ключи вне whitelist пропускаются: `ui_hidden_models`, `permissions_policy` и
  неизвестные строки остаются только в БД. `AI_API_KEY`/`ARES_API_KEY` мигрируют в `provider_keys` и не
  экспортируются, `ARES_HOME` — только process-env. Приоритет env > DB, импорт legacy `.env` в БД целиком и
  миграция `AI_API_KEY`/`ARES_API_KEY` в `provider_keys` не изменены; doc-комментарии `settingsEnvKeys` и
  `LoadSettings` уточнены.
- **Тесты** (`internal/config/settings_test.go`): новый `TestLoadSettingsExportsOnlyKnownSettingsKeys`
  (whitelisted-ключи экспортируются, env важнее БД, `ui_hidden_models`/`permissions_policy`/неизвестные ключи
  не попадают в env и остаются в БД); новые `TestLoadSettingsExportsKnownConfigKeyForms` (глобальные ключи
  `ARES_DATA_DIR`/`ARES_MAX_STEPS`/`ARES_MAX_TOKENS`/`ARES_AGENTS_FILE`/`ARES_THEME`, роль-ключи
  `ARES_WORKER_MODEL`/`ARES_WORKER_API_KEY`/`ARES_CODE_REVIEWER_API_KEY` и `DEEPSEEK_API_KEY` экспортируются;
  служебные и неизвестные — нет) и `TestLoadSettingsExportsModelsJSONKeyEnvs` (`models.json` `keyEnv` нового
  провайдера и переопределение встроенного экспортируются; без `models.json` неизвестный ключ не
  экспортируется); обновлены под whitelist `TestLoadSettingsLegacyImportPrecedence` (плюс
  `ARES_MAX_STEPS`/`ARES_THEME` экспортируются, неизвестный ключ `UX_INTERNAL` импортируется в БД, но не в env),
  `TestLoadSettingsDBAndPrecedence`, `TestLoadSettingsEmptyDBWithLegacyEnvImports` и
  `TestApplySettings*`/`TestAdoptLegacySettingsCopiesMissingItems` (`.env`-фикстура `ARES_MODEL=from-root`).
  Docs: `docs/en/architecture.md`, `docs/en/config.md`, `docs/ru/config.md`.

### English
- **Defect (medium, internal settings leaking into the environment)**: `config.LoadSettings`
  (`internal/config/dotenv.go`) exported ALL `settings` table rows into the process environment. Along with
  config keys, internal/UI keys that ARES reads directly from the DB — `ui_hidden_models`
  (`internal/app/hidden_models.go`) and `permissions_policy` (`internal/app/permissions.go`) — plus any unknown
  rows reached the process env and every child process (`go test`/`self_checks`/`self_merge`/`shell_exec`/MCP),
  polluting the child environment and breaking test isolation.
- **Fix**: `internal/config/dotenv.go` — whitelist of known configuration keys. The global set
  `settingsEnvKeys` (`buildSettingsEnvKeys()`) holds ALL global `ARES_*` keys read by production code: the 13
  `self_config` keys (`ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`,
  `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`,
  `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION`); `LoadConfig` keys
  (`ARES_DATA_DIR`, `ARES_KNOWLEDGE_DIR`, `ARES_HOST`, `ARES_PORT`, `ARES_MAX_TOKENS`, `ARES_LLM_RETRIES`,
  `ARES_MAX_STEPS`, `ARES_MAX_COST_USD`, `ARES_KNOWLEDGE_AUTO_CONTEXT`, `ARES_MODEL_CONTEXT_DETECT`,
  `ARES_SCOPED_MODELS`, `ARES_STATUS_CONTEXT`, `ARES_MOUSE`); role files (`ARES_AGENTS_FILE`,
  `ARES_ROLES_FILE`); the rest (`ARES_WORKSPACE`, `ARES_OPEN_SESSION`, `ARES_UPDATE_CHECK`, `ARES_UPDATE_API_URL`,
  `ARES_THEME`, `ARES_TUI`, `ARES_WEB_TOKEN`, `ARES_GO_SDK_DIR`, `ARES_GO_DL_URL`, `ARES_GO_NO_PATH`,
  `ARES_SRC_DIR`, `ARES_SRC_URL`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`). Plus role-specific keys
  `ARES_<PREFIX>_<SUFFIX>` (`isRoleSettingsEnvKey`: suffixes `MODEL`, `BASE_URL`, `API_KEY`, `PROVIDER`,
  `REASONING_EFFORT`, `LLM_TIMEOUT`; non-empty `A-Z0-9_` prefix — builtin and custom roles; `ARES_API_KEY`/
  `ARES_LLM_TIMEOUT` do not match). Plus provider API-key env names: the builtin-preset set in
  `settingsEnvKeys` AND the runtime set from `providers.Load(settingsDir)` (`models.json` `keyEnv`/`keyEnvs`).
  The export loop in `LoadSettings` skips keys outside the whitelist: `ui_hidden_models`, `permissions_policy`
  and unknown rows stay in the DB only. `AI_API_KEY`/`ARES_API_KEY` are migrated into `provider_keys` and never
  exported, `ARES_HOME` is process-env only. Env > DB precedence, full legacy `.env` import into the DB and the
  `AI_API_KEY`/`ARES_API_KEY` → `provider_keys` migration are unchanged; the `settingsEnvKeys` and `LoadSettings`
  doc comments were updated.
- **Tests** (`internal/config/settings_test.go`): new `TestLoadSettingsExportsOnlyKnownSettingsKeys`
  (whitelisted keys are exported, env beats DB, `ui_hidden_models`/`permissions_policy`/unknown keys are not
  exported and stay in the DB); new `TestLoadSettingsExportsKnownConfigKeyForms` (global keys
  `ARES_DATA_DIR`/`ARES_MAX_STEPS`/`ARES_MAX_TOKENS`/`ARES_AGENTS_FILE`/`ARES_THEME`, role keys
  `ARES_WORKER_MODEL`/`ARES_WORKER_API_KEY`/`ARES_CODE_REVIEWER_API_KEY` and `DEEPSEEK_API_KEY` are exported;
  internal/unknown ones are not) and `TestLoadSettingsExportsModelsJSONKeyEnvs` (a new provider's `models.json`
  `keyEnv` and a builtin `keyEnv` override are exported; without `models.json` the unknown key is not exported);
  updated for the whitelist: `TestLoadSettingsLegacyImportPrecedence` (plus `ARES_MAX_STEPS`/`ARES_THEME`
  exported, unknown key `UX_INTERNAL` imported into the DB but not into env), `TestLoadSettingsDBAndPrecedence`,
  `TestLoadSettingsEmptyDBWithLegacyEnvImports` and `TestApplySettings*`/`TestAdoptLegacySettingsCopiesMissingItems`
  (`.env` fixture `ARES_MODEL=from-root`). Docs: `docs/en/architecture.md`, `docs/en/config.md`,
  `docs/ru/config.md`.

---

## 2026-12-30 — trial: откат не убивает посторонний процесс по устаревшему PID
## 2026-12-30 — trial: rollback does not kill a foreign process by a stale PID

### Русский
- **Дефект (medium, убийство постороннего процесса)**: `trial.Rollback`
  (`internal/trial/trial.go`) брал PID из файла состояния `bin/ares-trial.json` и вызывал `killPID(st.PID)`
  без проверки, что процесс — действительно тестовая сборка `bin/ares-trial(.exe)`. Если PID устарел и
  переиспользован ОС другим процессом, убивался посторонний процесс (на Windows `taskkill /T /F`, на Unix —
  группа `-pid` SIGKILL). То же в `BuildWithOptions` (остановка запущенной тестовой сборки перед
  пересборкой).
- **Фикс**: `internal/selfupdate` — новый экспортируемый `ProcessImagePath(pid int) (string, error)`:
  `image_windows.go` (`OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` + `QueryFullProcessImageNameW`),
  `image_other.go` (`os.Readlink("/proc/<pid>/exe")`, снимается суффикс `" (deleted)"`; на системах без
  `/proc` — ошибка, осознанно fail-safe «не убивать»). `internal/trial/trial.go`: точка инъекции
  `processImagePath = selfupdate.ProcessImagePath`; helper `stopTrialProcess(pid, trialPath)`
  (и `stopTrialProcessAlive` без повторной проверки живости): `pid <= 0` → ничего; не жив → заметка
  `trial.note.kill_ignored`; образ не проверить/пуст/не совпадает с тестовым бинарником (`samePath` —
  symlink/8.3/регистр) → процесс не убивается, заметка `trial.note.foreign_pid`; совпал → `killPID`,
  при ошибке kill — `trial.note.kill_ignored`, иначе `trial.note.stopped_running`. Применено в `Rollback`
  (чужой PID — не фатальная ошибка, откат завершается штатно: бинарник удаляется, фаза `rolled_back`,
  `PID=0`) и в `BuildWithOptions` (при живом записанном PID: совпал образ → `stopped_running`, ошибка kill →
  `stop_failed`, чужой PID → `foreign_pid`; `st.PID = 0`; для мёртвого PID поведение прежнее).
  `Rework`/`Cleanup` не убивают процессы и не менялись. i18n: новый ключ `trial.note.foreign_pid` (en+ru).
- **Тесты**: `internal/selfupdate/image_test.go` (`TestProcessImagePathSelf`,
  `TestProcessImagePathInvalidPID`, `TestProcessImagePathNonexistentPID`); `internal/trial/trial_test.go`:
  обновлены `TestRollbackStopsProcessRemovesTrialKeepsProduction` и `TestRollbackKillErrorIsNotFatal`
  (добавлены стабы `stubProcessAlive`/`stubProcessImagePath` — теперь kill идёт только при совпадении
  образа), новые `TestRollbackDoesNotKillForeignPID`, `TestRollbackDoesNotKillWhenImagePathUnavailable`,
  `TestRollbackKillsOnlyTrialBinaryImage`, `TestStopTrialProcess`,
  `TestBuildStopsRunningTrialOnlyIfImageMatches`, `TestRollbackDoesNotKillForeignRealProcess`
  (настоящий посторонний helper-процесс остаётся жив). Docs: `docs/en/evolution.md`,
  `docs/ru/evolution.md`, `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Defect (medium, killing a foreign process)**: `trial.Rollback` (`internal/trial/trial.go`) took the PID
  from the `bin/ares-trial.json` state file and called `killPID(st.PID)` without checking that the process
  was really the trial build `bin/ares-trial(.exe)`. If the PID was stale and reused by the OS for another
  process, that foreign process was killed (Windows `taskkill /T /F`, Unix `-pid` group SIGKILL). Same in
  `BuildWithOptions` (stopping a running trial build before rebuilding).
- **Fix**: `internal/selfupdate` — new exported `ProcessImagePath(pid int) (string, error)`:
  `image_windows.go` (`OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` + `QueryFullProcessImageNameW`),
  `image_other.go` (`os.Readlink("/proc/<pid>/exe")`, strips the `" (deleted)"` suffix; an error on systems
  without `/proc` — deliberately fail-safe "do not kill"). `internal/trial/trial.go`: injection point
  `processImagePath = selfupdate.ProcessImagePath`; helper `stopTrialProcess(pid, trialPath)` (and
  `stopTrialProcessAlive` without a repeated liveness check): `pid <= 0` → nothing; not alive → note
  `trial.note.kill_ignored`; image unavailable/empty/not the trial binary (`samePath` —
  symlink/8.3/case) → process is not killed, note `trial.note.foreign_pid`; matches → `killPID`, on kill
  error `trial.note.kill_ignored`, else `trial.note.stopped_running`. Applied in `Rollback` (a foreign PID is
  not a fatal error: the binary is removed, phase `rolled_back`, `PID=0`) and in `BuildWithOptions` (for a
  live recorded PID: matching image → `stopped_running`, kill error → `stop_failed`, foreign PID →
  `foreign_pid`; `st.PID = 0`; dead PID behaviour unchanged). `Rework`/`Cleanup` never kill processes and
  are unchanged. i18n: new key `trial.note.foreign_pid` (en+ru).
- **Tests**: `internal/selfupdate/image_test.go` (`TestProcessImagePathSelf`,
  `TestProcessImagePathInvalidPID`, `TestProcessImagePathNonexistentPID`); `internal/trial/trial_test.go`:
  updated `TestRollbackStopsProcessRemovesTrialKeepsProduction` and `TestRollbackKillErrorIsNotFatal`
  (added `stubProcessAlive`/`stubProcessImagePath` stubs — the kill now happens only on image match), new
  `TestRollbackDoesNotKillForeignPID`, `TestRollbackDoesNotKillWhenImagePathUnavailable`,
  `TestRollbackKillsOnlyTrialBinaryImage`, `TestStopTrialProcess`,
  `TestBuildStopsRunningTrialOnlyIfImageMatches`, `TestRollbackDoesNotKillForeignRealProcess` (a real
  foreign helper process stays alive). Docs: `docs/en/evolution.md`, `docs/ru/evolution.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — cli/llm: лимиты чтения входной строки RPC и тела ответа LLM
## 2026-12-30 — cli/llm: input line and LLM response body read limits

### Русский
- **Дефект 1 (medium, OOM в `ares rpc`)**: `runRPCWith` (`internal/cli/rpc.go`) читал строки stdin через
  `bufio.Reader.ReadString('\n')` без ограничения длины — гигантская строка (без `'\n'` или огромный
  JSON) целиком копилась в памяти.
- **Дефект 2 (medium, OOM при ответе LLM)**: `postJSONWithURL` (`internal/llm/client.go`) читал тело 2xx
  ответа через `io.ReadAll(resp.Body)` без лимита (таймаут 120 с ограничивает время, но не объём); без
  лимита читались тело не-2xx в streaming-путях (`chatOpenAIStream`, `chatAnthropicStream`) и
  plain-JSON fallback в `scanStream` (`io.ReadAll(r)`).
- **Фикс (rpc)**: константа `maxRPCLineBytes = 16 << 20` (16 MiB) и helper `readRPCLine(r, max)`:
  строка длиннее лимита не буферизуется — остаток строки сбрасывается вхолостую (до `'\n'`/EOF),
  в stdout пишется `{"type":"response","success":false,"error":"<локализованный cli.error.rpcLineTooLarge>"}`,
  при найденном `'\n'` чтение продолжается со следующей строки, при EOF/ошибке — цикл завершается.
  Новый i18n-ключ `cli.error.rpcLineTooLarge` (en+ru).
- **Фикс (llm)**: константы `maxResponseBodyBytes = 32 << 20` (тело 2xx) и `maxErrorBodyBytes = 64 << 10`
  (тело не-2xx), helper `readBodyLimited(r, max)` (читает `max+1` байт и сообщает `truncated`),
  `responseTooLargeError` с новым i18n-ключом `llm.responseTooLarge` (en+ru, с URL-суффиксом). 2xx-тело
  больше 32 MiB → ошибка (без молчаливой обрезки и без парсинга битого JSON); тело не-2xx читается до
  64 KiB (статус и `*HTTPError` сохраняются); `scanStream` plain-JSON fallback ограничен тем же
  `maxResponseBodyBytes` с учётом уже прочитанной первой строки. Контракт нормальных ответов не изменён.
- **Тесты**: `internal/cli/rpc_test.go` `TestRPCLineTooLargeDoesNotOOMAndContinues` (слишком длинная
  строка + продолжение чтения; слишком длинная последняя строка без `'\n'`); новый
  `internal/llm/limits_test.go`: `TestChatResponseBodyTooLarge`,
  `TestChatStreamPlainJSONBodyTooLarge`, `TestChatHTTPErrorHugeBodyCapped`,
  `TestChatStreamHTTPErrorHugeBodyCapped`. Docs: `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Defect 1 (medium, OOM in `ares rpc`)**: `runRPCWith` (`internal/cli/rpc.go`) read stdin lines via
  `bufio.Reader.ReadString('\n')` with no length limit — a giant line (no `'\n'` or huge JSON) was copied
  into memory in full.
- **Defect 2 (medium, OOM on an LLM response)**: `postJSONWithURL` (`internal/llm/client.go`) read a 2xx
  body via `io.ReadAll(resp.Body)` without a limit (the 120 s timeout bounds time, not size); non-2xx bodies
  in the streaming paths (`chatOpenAIStream`, `chatAnthropicStream`) and the plain-JSON fallback in
  `scanStream` (`io.ReadAll(r)`) were unbounded too.
- **Fix (rpc)**: `maxRPCLineBytes = 16 << 20` (16 MiB) and helper `readRPCLine(r, max)`: an over-long line
  is not buffered — the rest of the line is drained (up to `'\n'`/EOF), stdout receives
  `{"type":"response","success":false,"error":"<localized cli.error.rpcLineTooLarge>"}`, reading continues
  with the next line when `'\n'` was found and the loop ends on EOF/error. New i18n key
  `cli.error.rpcLineTooLarge` (en+ru).
- **Fix (llm)**: `maxResponseBodyBytes = 32 << 20` (2xx body) and `maxErrorBodyBytes = 64 << 10` (non-2xx
  body), helper `readBodyLimited(r, max)` (reads `max+1` bytes and reports `truncated`),
  `responseTooLargeError` with the new i18n key `llm.responseTooLarge` (en+ru, with the URL suffix). A 2xx
  body over 32 MiB is an error (no silent truncation and no JSON parsing of a truncated body); a non-2xx
  body is read up to 64 KiB (status and `*HTTPError` are preserved); the `scanStream` plain-JSON fallback is
  bounded by the same `maxResponseBodyBytes` accounting for the already-read first line. Normal response
  contracts are unchanged.
- **Tests**: `internal/cli/rpc_test.go` `TestRPCLineTooLargeDoesNotOOMAndContinues` (over-long line plus
  continued reading; over-long final line without `'\n'`); new `internal/llm/limits_test.go`:
  `TestChatResponseBodyTooLarge`, `TestChatStreamPlainJSONBodyTooLarge`,
  `TestChatHTTPErrorHugeBodyCapped`, `TestChatStreamHTTPErrorHugeBodyCapped`. Docs:
  `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — web: удаление сессии во время хода и неблокирующая SSE-запись
## 2026-12-30 — web: session deletion during an active turn and non-blocking SSE writes

### Русский
- **Дефект 1 (medium, потеря данных при удалении во время хода)**: `deleteSession`
  (`internal/interfaces/web/web.go`) вызывал `Storage.DeleteSession(id)` без согласования с ходом
  сессии: `DELETE /api/sessions/:id` во время идущего `POST /api/sessions/:id/messages` удалял файлы
  сессии на ходу (`AddMessage` падал «сессия не найдена», ответ/частичные сообщения терялись), а
  межпроцессный turn-lock хранилища не проверялся вовсе.
- **Дефект 2 (medium, зависший клиент блокирует агент)**: SSE `emit` в `handleMessages` писал в
  `http.ResponseWriter` (`fmt.Fprintf` + `Flush`) прямо в колбэке событий агента, который вызывается
  под внутренним `AgentSystem.eventMu`: медленный/зависший клиент блокировал весь цикл агента (все
  события, включая субагентов/тулы), без write-deadline и привязки к ctx.
- **Фикс (удаление)**: `storage/locks.go` — новый sentinel `ErrSessionBusy` и обёртка
  `sessionBusyError` (её `Is(target)` сопоставляет с `ErrSessionBusy`, а `Error()` возвращает точный
  локализованный текст `storage.sessionBusy` как раньше — без английского префикса;
  `errors.Is(err, storage.ErrSessionBusy)` — новый контракт, `err.Error()` прежний). `web.go`:
  `Server.tryAcquireTurn` (неблокирующий `turn.mu.TryLock` под `s.mu`/refcount, при неудаче `refs--`
  и очистка `turnLocks`), `deleteSession`: `tryAcquireTurn` → 409 `web.error.turnActive` (`defer
  releaseTurn`) → `GetSession` (500/404 без создания lock-файла) → `AcquireSessionTurnLock` (409 при
  `ErrSessionBusy`, иначе 500; `defer releaseLock`) → `DeleteSession` (500/404/200); оба лока
  удерживаются до конца удаления, проверка и удаление атомарны относительно нового хода; порядок
  захвата web turn → storage OS turn-lock → `s.mu` → `storage.lock` (как у `handleMessages`, дедлока
  нет). i18n: новый ключ `web.error.turnActive` (en+ru).
- **Фикс (SSE)**: новый `internal/interfaces/web/sse.go` — `sseStream` с writer-горутиной и
  ограниченной очередью (`sseMaxQueuedEvents = 256`): `emit` только маршалит JSON и неблокирующе
  кладёт в буфер (`Enqueue`, под `s.mu`; `closed`/`done`/`ctx.Done` → no-op, переполнение →
  `breakStream`), writer — единственный, кто пишет `data: <json>\n\n`, с per-write deadline
  `sseWriteTimeout = 10s` через `http.ResponseController.SetWriteDeadline` (ошибка неподдерживающего
  writer'а игнорируется; Go 1.27 `net/http` сам сбрасывает write-deadline после возврата обработчика
  — `server.go`, — и writer дополнительно сбрасывает его best-effort при выходе); ошибка записи или
  переполнение буфера → `breakStream` (`close(done)` + `cancel(runCtx)`, идемпотентно через
  `sync.Once`), LLM/тулы отменяются; `system.Run` получает `runCtx`, `defer stream.CloseAndWait(0)`
  зарегистрирован после `defer releaseTurn`/`endTurn` (выполняется раньше них; закрывает очередь под
  `s.mu`, ждёт `writerDone` до `sseWriteTimeout+2s`, по таймауту `breakStream` без зависания). Формат
  SSE и отмена при обрыве клиента сохранены.
- **Тесты**: новый `internal/interfaces/web/web_turn_sse_test.go`
  (`TestDeleteSessionConflictDuringActiveTurn`,
  `TestDeleteSessionConflictWhenTurnLockHeldByOtherProcess`, `TestDeleteSessionWithoutTurnStillWorks`,
  `TestSSESlowClientDoesNotBlockTurn`, `TestSSEWriteDeadlineCancelsTurn`,
  `TestSSEQueueOverflowBreaksStreamWithoutBlocking`); в `internal/storage/crossproc_test.go`
  проверка `errors.Is(err, ErrSessionBusy)` при занятом turn-lock. Документация: `docs/en/web.md`,
  `docs/ru/web.md`, `docs/en/architecture.md`, `docs/en/testing.md`.
- **Попутно (ревью, тест/флейк)**: `SearchRelevantCtx` (`internal/knowledge/relevant.go`) получил
  финальную проверку `ctx.Err()` после цикла скана (истёкший во время скана ctx всегда даёт ошибку, без
  частичного результата); `TestSearchRelevantCtx` детерминирован — истёкший дедлайн задаётся в прошлом
  (`WithDeadline(..., time.Now().Add(-time.Second))`) без `Sleep`, флейк на main устранён. В
  `internal/interfaces/web/web_turn_sse_test.go`: `TestSSEQueueOverflowBreaksStreamWithoutBlocking`
  после `close(writer.unblock)` ждёт фактическую запись writer'а (happens-before через мьютекс
  `blockingSSEWriter`), устраняя DATA RACE на `sseWriteTimeout` под `-race`; `deadlineSSEWriter.Write`
  инкрементирует `writes` только при успешной записи (поле живое, проверка `writeCount() == 0`
  осмысленна).

### English
- **Defect 1 (medium, data loss when deleting during a turn)**: `deleteSession`
  (`internal/interfaces/web/web.go`) called `Storage.DeleteSession(id)` without coordinating with the
  session turn: `DELETE /api/sessions/:id` during a running `POST /api/sessions/:id/messages` deleted
  the session files mid-turn (`AddMessage` failed with "session not found", response/partial messages
  were lost), and the cross-process storage turn lock was not checked at all.
- **Defect 2 (medium, hung client blocks the agent)**: the SSE `emit` in `handleMessages` wrote to
  `http.ResponseWriter` (`fmt.Fprintf` + `Flush`) directly inside the agent event callback, which is
  invoked under the internal `AgentSystem.eventMu`: a slow/hung client blocked the whole agent loop
  (all events, including subagents/tools) with no write deadline and no ctx binding.
- **Fix (deletion)**: `storage/locks.go` — new `ErrSessionBusy` sentinel and a `sessionBusyError`
  wrapper (its `Is(target)` matches `ErrSessionBusy`, and `Error()` returns the exact localized
  `storage.sessionBusy` text as before — no English prefix; `errors.Is(err, storage.ErrSessionBusy)` is
  the new contract, `err.Error()` stays the same). `web.go`:
  `Server.tryAcquireTurn` (non-blocking `turn.mu.TryLock` under `s.mu`/refcount, on failure `refs--`
  and `turnLocks` cleanup), `deleteSession`: `tryAcquireTurn` → 409 `web.error.turnActive` (`defer
  releaseTurn`) → `GetSession` (500/404 without creating a lock file) → `AcquireSessionTurnLock` (409
  on `ErrSessionBusy`, else 500; `defer releaseLock`) → `DeleteSession` (500/404/200); both locks are
  held until deletion finishes, so check and delete are atomic against a new turn; lock order web turn
  → storage OS turn-lock → `s.mu` → `storage.lock` (same as `handleMessages`, no cycle). i18n: new
  `web.error.turnActive` key (en+ru).
- **Fix (SSE)**: new `internal/interfaces/web/sse.go` — `sseStream` with a writer goroutine and a
  bounded queue (`sseMaxQueuedEvents = 256`): `emit` only marshals JSON and enqueues non-blockingly
  (`Enqueue`, under `s.mu`; `closed`/`done`/`ctx.Done` → no-op, overflow → `breakStream`), the writer is
  the only one writing `data: <json>\n\n`, with a per-write deadline `sseWriteTimeout = 10s` via
  `http.ResponseController.SetWriteDeadline` (the unsupported-writer error is ignored; Go 1.27
  `net/http` already resets the write deadline after the handler returns — `server.go` — and the writer
  also resets it best-effort on exit); a write error or queue overflow → `breakStream` (`close(done)` +
  `cancel(runCtx)`, idempotent via `sync.Once`), canceling LLM/tool calls; `system.Run` gets `runCtx`,
  `defer stream.CloseAndWait(0)` is registered after `defer releaseTurn`/`endTurn` (runs before them;
  closes the queue under `s.mu`, waits for `writerDone` up to `sseWriteTimeout+2s`, on timeout calls
  `breakStream` without hanging). The SSE format and client-disconnect cancellation are unchanged.
- **Tests**: new `internal/interfaces/web/web_turn_sse_test.go`
  (`TestDeleteSessionConflictDuringActiveTurn`,
  `TestDeleteSessionConflictWhenTurnLockHeldByOtherProcess`, `TestDeleteSessionWithoutTurnStillWorks`,
  `TestSSESlowClientDoesNotBlockTurn`, `TestSSEWriteDeadlineCancelsTurn`,
  `TestSSEQueueOverflowBreaksStreamWithoutBlocking`); `internal/storage/crossproc_test.go` checks
  `errors.Is(err, ErrSessionBusy)` on a busy turn lock. Docs: `docs/en/web.md`, `docs/ru/web.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`.
- **Incidental (review, test/flake)**: `SearchRelevantCtx` (`internal/knowledge/relevant.go`) gained a
  final `ctx.Err()` check after the scan loop (a ctx expired during the scan always returns an error,
  no partial result); `TestSearchRelevantCtx` is deterministic — the expired deadline is set in the past
  (`WithDeadline(..., time.Now().Add(-time.Second))`) with no `Sleep`, removing the flake on main. In
  `internal/interfaces/web/web_turn_sse_test.go`:
  `TestSSEQueueOverflowBreaksStreamWithoutBlocking` waits after `close(writer.unblock)` until the writer
  actually performs the deferred write (happens-before via the `blockingSSEWriter` mutex), removing the
  DATA RACE on `sseWriteTimeout` under `-race`; `deadlineSSEWriter.Write` increments `writes` only on a
  successful write (the field is live and the `writeCount() == 0` check is meaningful).

---

## 2026-12-30 — agent/sdk: сборка системного промпта не игнорирует отмену ctx хода
## 2026-12-30 — agent/sdk: system prompt build honors turn ctx cancellation

### Русский
- **Дефект (medium, отмена хода не работает во время сборки промпта)**: `AgentSystem.Run`
  (`internal/agent/system.go`) собирал системный промпт, игнорируя отмену ctx хода.
  `evolutionPromptLine()` вызывала `evolve.Check(context.Background(), rootDir)` на каждом ходе
  (git-подпроцессы `srcfetch`/`buildinfo` и `go version` до ~10 с; кэш `evolveDone` живёт на
  экземпляре `AgentSystem`, а `NewAgentSystem` создаётся заново — то есть проверка шла каждый ход),
  поэтому Esc во время сборки промпта не прерывал работу. `sdk.versionOf(goPath)` использовал
  собственный `context.WithTimeout(context.Background(), 10s)` без возможности отмены;
  `knowledge.Store.SearchRelevant` сканировал до 300 заметок/4 MiB без ctx; `buildinfo.resolveGit`
  клал в процессный `gitCache` результат git-вызовов, прерванных отменённым ctx (пустые
  ветка/коммит отравляли кэш на время жизни процесса); `Run` не проверял `ctx.Err()` до создания
  сессии/взятия turn lock — отменённый ход всё равно создавал сессию, брал лок и собирал промпт.
- **Фикс**: ctx протянут через всю сборку промпта. `sdk`: `versionOfCtx(ctx, goPath)` (таймаут 10 с
  наследуется от ctx), seam `versionOfFn` теперь `func(context.Context, string) string`,
  `detectFirstCtx`/`detectForCtx`, экспортируемый `StatusCtx(ctx, rootDir)` (`Detect`/`DetectFor`/
  `Status` делегируют с `context.Background()`). `evolve.Check(ctx, rootDir)` использует
  `sdk.StatusCtx(ctx, rootDir)`. `knowledge`: новый `SearchRelevantCtx(ctx, query, maxNotes)`
  (проверка `ctx.Err()` до лока и на каждой итерации скана; отмена → ошибка ctx без частичного
  результата), `SearchRelevant` делегирует с `context.Background()`. `buildinfo.resolveGit`: при
  `ctx.Err() != nil` результат не сохраняется в `gitCache`. `agent`: `evolutionPromptLine(ctx)` и
  `repoPromptLine(ctx)` при отменённом ctx возвращают `""` и не кэшируют (в т.ч. отменённый
  `evolve.Check`/`buildinfo.Resolve`), `VolatileLines: []string{s.evolutionPromptLine(ctx)}`,
  knowledge-блок через `SearchRelevantCtx(ctx, ...)`. `Run`: `ctx.Err()` проверяется сразу после
  проверки инициализации (без создания сессии/turn lock) и ещё раз после сборки `systemPrompt`
  (быстрый возврат ctx-ошибки без вызова LLM). Формат и порядок секций промпта не изменены.
- **Тесты**: новый `internal/agent/prompt_ctx_test.go`
  (`TestRunCanceledContextReturnsBeforePromptAndLLM`,
  `TestEvolutionAndRepoPromptLineCanceledContextNotCached`),
  `internal/knowledge/relevant_test.go` (`TestSearchRelevantCtx`),
  `internal/buildinfo/buildinfo_test.go` (`TestResolveCanceledContextDoesNotPoisonCache`),
  `internal/sdk/version_test.go` (`TestStatusCtxCanceled`); стаб `versionOfFn` в
  `internal/sdk/version_test.go` обновлён под новую сигнатуру. Документация: `docs/en/agent.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`.

### English
- **Defect (medium, turn cancel ignored during prompt build)**: `AgentSystem.Run`
  (`internal/agent/system.go`) built the system prompt ignoring turn ctx cancellation.
  `evolutionPromptLine()` called `evolve.Check(context.Background(), rootDir)` on every turn
  (`srcfetch`/`buildinfo` git subprocesses and `go version`, up to ~10 s; the `evolveDone` cache lives
  on the `AgentSystem` instance and `NewAgentSystem` is created anew — so it ran each turn), so Esc
  during prompt build did not interrupt the work. `sdk.versionOf(goPath)` used its own
  `context.WithTimeout(context.Background(), 10s)` with no way to cancel;
  `knowledge.Store.SearchRelevant` scanned up to 300 notes/4 MiB without ctx; `buildinfo.resolveGit`
  stored into the process-wide `gitCache` the result of git calls aborted by a canceled ctx (empty
  branch/commit poisoned the cache for the process lifetime); `Run` did not check `ctx.Err()` before
  creating a session / taking the turn lock — a canceled turn still created the session, took the lock
  and built the prompt.
- **Fix**: ctx is threaded through prompt building. `sdk`: `versionOfCtx(ctx, goPath)` (the 10 s timeout
  inherits from ctx), the `versionOfFn` seam is now `func(context.Context, string) string`,
  `detectFirstCtx`/`detectForCtx`, exported `StatusCtx(ctx, rootDir)` (`Detect`/`DetectFor`/`Status`
  delegate with `context.Background()`). `evolve.Check(ctx, rootDir)` uses `sdk.StatusCtx(ctx, rootDir)`.
  `knowledge`: new `SearchRelevantCtx(ctx, query, maxNotes)` (checks `ctx.Err()` before the lock and on
  every scan iteration; cancel → ctx error with no partial result), `SearchRelevant` delegates with
  `context.Background()`. `buildinfo.resolveGit`: with `ctx.Err() != nil` the result is not stored in
  `gitCache`. `agent`: `evolutionPromptLine(ctx)` and `repoPromptLine(ctx)` return `""` and do not cache
  when ctx is canceled (including a canceled `evolve.Check`/`buildinfo.Resolve`),
  `VolatileLines: []string{s.evolutionPromptLine(ctx)}`, knowledge block via
  `SearchRelevantCtx(ctx, ...)`. `Run`: `ctx.Err()` is checked right after the init check (no session
  creation / turn lock) and again after building `systemPrompt` (fast ctx-error return without an LLM
  call). Prompt section format/order is unchanged.
- **Tests**: new `internal/agent/prompt_ctx_test.go`
  (`TestRunCanceledContextReturnsBeforePromptAndLLM`,
  `TestEvolutionAndRepoPromptLineCanceledContextNotCached`),
  `internal/knowledge/relevant_test.go` (`TestSearchRelevantCtx`),
  `internal/buildinfo/buildinfo_test.go` (`TestResolveCanceledContextDoesNotPoisonCache`),
  `internal/sdk/version_test.go` (`TestStatusCtxCanceled`); the `versionOfFn` stub in
  `internal/sdk/version_test.go` is updated to the new signature. Docs: `docs/en/agent.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`.

---

## 2026-12-30 — agent: ошибка fallback-кандидата вместо ошибки primary и partial при падении после дельт
## 2026-12-30 — agent: fallback candidate error instead of the primary error and partial text on failure after deltas

### Русский
- **Дефект (medium, потеря диагностики + расхождение UI/истории)**: в `RunAgent` (`internal/agent/loop.go`)
  при падении primary без дельт перебирались кандидаты `opts.Fallbacks`. Если кандидат успел отстримить
  текст (`fbEmitted=true`) и затем упал, `anyEmitted` прекращал перебор, но `err` оставался ошибкой
  **primary** — `EventError` и возвращаемая ошибка указывали не на тот провайдер. При падении всех
  кандидатов без дельт причины кандидатов терялись (возвращалась только ошибка primary). А показанный
  дельтами текст кандидата сохранялся как partial assistant-сообщение только при отмене (`ctx.Err() != nil`) →
  в UI дельты видны, а в истории сообщения нет.
- **Фикс**: метка кандидата нормализована общим хелпером `fallbackLabel` (Label, иначе Model — для
  `EventFallback` и для ошибок). Ошибки кандидатов оборачиваются как `fallback <метка>: <ошибка>`:
  кандидат, отстримивший дельты и упавший, прерывает перебор, и **его** ошибка становится возвращаемой и
  текстом `EventError` (ошибка primary не подменяет её); при падении всех кандидатов без дельт ошибки
  присоединяются к ошибке primary multi-`%w` цепочкой `primary down; fallback p1/fb1: ...; fallback p2/fb2: ...`
  — `errors.Is`/`errors.As` для primary продолжают работать (`errors.As(*llm.HTTPError)` находит primary
  первым). Успешное переключение (`EventFallback`, `fallbackSwitched`) не изменилось.
- **Partial**: уже показанный дельтами текст сохраняется как partial assistant-сообщение (`Role: "assistant"`,
  `security.Redact`, без `ToolCalls`/`RawContent`, до `EventError`, без `EventAssistantText`) при **любой**
  терминирующей ошибке LLM-вызова — отмена ctx, падение primary после дельт, падение кандидата fallback
  после дельт (условие `ctx.Err() != nil` убрано); при пустом тексте ничего не сохраняется.
- **Тесты**: новый `internal/agent/fallback_partial_test.go` (`TestRunAgentFallbackEmittedDeltaThenFailed`,
  `TestRunAgentFallbackAllCandidatesFailedDetails`, `TestRunAgentPrimaryEmittedDeltaThenFailedSavesPartial`);
  существующие `internal/agent/fallback_test.go`, `partial_cancel_test.go`, `retry_test.go` проходят без
  изменения ассертов. Документация: `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/config.md`,
  `docs/ru/config.md`, `docs/en/testing.md`.

### English
- **Defect (medium, lost diagnostics + UI/history divergence)**: in `RunAgent` (`internal/agent/loop.go`),
  when the primary failed without deltas, `opts.Fallbacks` candidates were tried. If a candidate streamed text
  (`fbEmitted=true`) and then failed, `anyEmitted` stopped the loop but `err` stayed the **primary** error, so
  `EventError` and the returned error named the wrong provider. When all candidates failed without deltas,
  candidate reasons were lost (only the primary error came back). And the text already shown as deltas was
  saved as a partial assistant message only on cancel (`ctx.Err() != nil`), so the UI showed deltas while the
  history had no message.
- **Fix**: candidate label is normalised by the shared `fallbackLabel` helper (Label, else Model — used both
  for `EventFallback` and for error context). Candidate errors are wrapped as `fallback <label>: <err>`: a
  candidate that emitted deltas and then failed ends the loop and **its own** error becomes the returned and
  `EventError` text (never replaced by the primary error); when all candidates fail without deltas, their
  errors are chained onto the primary error with multi-`%w`
  (`primary down; fallback p1/fb1: ...; fallback p2/fb2: ...`), so `errors.Is`/`errors.As` for the primary keep
  working (`errors.As(*llm.HTTPError)` finds the primary first). The successful switch (`EventFallback`,
  `fallbackSwitched`) is unchanged.
- **Partial**: text already streamed as deltas is saved as a partial assistant message (`Role: "assistant"`,
  `security.Redact`, no `ToolCalls`/`RawContent`, before `EventError`, no `EventAssistantText`) on **any**
  terminating LLM-call error — ctx cancel, primary failure after deltas, fallback candidate failure after
  deltas (the `ctx.Err() != nil` condition is gone); an empty text saves nothing.
- **Tests**: new `internal/agent/fallback_partial_test.go` (`TestRunAgentFallbackEmittedDeltaThenFailed`,
  `TestRunAgentFallbackAllCandidatesFailedDetails`, `TestRunAgentPrimaryEmittedDeltaThenFailedSavesPartial`);
  existing `internal/agent/fallback_test.go`, `partial_cancel_test.go`, `retry_test.go` pass unchanged. Docs:
  `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/config.md`, `docs/ru/config.md`,
  `docs/en/testing.md`.

---

## 2026-12-30 — storage: удаление снапшотов при DeleteSession и занятость id в импорте
## 2026-12-30 — storage: snapshot removal in DeleteSession and id collision in import

### Русский
- **Дефект 1 (medium, утечка диска)**: `storage.Store.DeleteSession` удалял `<id>.json/.jsonl/.usage.jsonl/.activity.json`
  и каскад дочерних сессий, но каталог снапшотов `<dataDir>/snapshots/<sessionID>/` оставался навсегда
  (pruning работает только внутри живой сессии, ≤20 чекпоинтов).
- **Дефект 2 (medium, потеря данных/чужой откат)**: `ImportSessionData` (`idTaken`) при импорте ARES JSONL
  проверял только файлы сессии, но не каталог снапшотов `<dataDir>/snapshots/<id>` и не удерживаемый
  turn-lock `<dataDir>/locks/turns/<id>.lock`. После удаления/при висящих снапшотах импорт с `header.id == "X"`
  переиспользовал id, и новая сессия «наследовала» чужие чекпоинты — `Runtime.RevertSessionCheckpoint`
  мог применить чужие файлы (для первого хода `BaseLeafID == ""` проверка пропускается).
- **Фикс**: новый `snapshots.Store.RemoveSession(rootSessionID)` — удаляет `<dataDir>/snapshots/<rootSessionID>`
  (`os.RemoveAll`, отсутствие каталога не ошибка; невалидный id/выход из `baseDir` — ошибка; пустой
  dataDir — no-op) и очищает кэш-записи `metas`/`seen` этого каталога и вложенных; чужие каталоги не
  трогает. `DeleteSession` вызывает его для каждой удаляемой сессии каскада (seam `removeSessionSnapshots`
  для тестов); ошибки удаления снапшотов агрегируются (`errors.Join`) с локализованным контекстом
  (новый ключ `storage.session.snapshotsRemove`, en/ru, хелпер `storageErrWrap`) и возвращаются при `ok=true`,
  не прерывая удаление остальных сессий; ошибки удаления файлов возвращаются как раньше. Lock-файлы
  (`locks/turns/<id>.lock`) намеренно НЕ удаляются (инвариант «lock files are never deleted»); порядок
  блокировок `s.mu` → `storage.lock` → `snapshots.Store.mu` (обратного пути нет). `idTaken` в
  `ImportSessionData` теперь считает id занятым также при существовании каталога
  `<dataDir>/snapshots/<id>` и **удерживаемого** turn-лока (неблокирующая `acquireTryFileLock` → busy);
  устаревший неудерживаемый lock-файл не мешает переиспользованию id, а для свободных id lock-файлы
  при проверке не создаются (`os.Stat` до попытки захвата).
- **Тесты**: `internal/snapshots/store_test.go` — `TestRemoveSessionRemovesDirAndCache`;
  `internal/storage/delete_snapshots_test.go` — `TestDeleteSessionRemovesSnapshots`,
  `TestImportDoesNotReuseIDWithSnapshots`, `TestImportTurnLockHeldBlocksIDReuse`,
  `TestDeleteSessionSnapshotErrorAggregated`.
- **Документация**: `docs/en/architecture.md` (`internal/storage/`, snapshot engine), `docs/en/sessions.md`
  и `docs/ru/sessions.md` (правила импорта, хранение снапшотов).
- **Файлы**: `internal/snapshots/store.go`, `internal/snapshots/store_test.go`, `internal/storage/store.go`,
  `internal/storage/import.go`, `internal/storage/projects.go`, `internal/storage/delete_snapshots_test.go`,
  `internal/i18n/catalog.go`, `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`,
  `changelog.md`.

### English
- **Defect 1 (medium, disk leak)**: `storage.Store.DeleteSession` removed `<id>.json/.jsonl/.usage.jsonl/.activity.json`
  and cascaded to child sessions, but the snapshots directory `<dataDir>/snapshots/<sessionID>/` stayed
  forever (pruning only runs inside a live session, ≤20 checkpoints).
- **Defect 2 (medium, data loss / foreign revert)**: `ImportSessionData` (`idTaken`) checked only the session
  files during ARES JSONL import, not the snapshots directory `<dataDir>/snapshots/<id>` and not a held
  turn lock `<dataDir>/locks/turns/<id>.lock`. After a delete / with leftover snapshots, an import with
  `header.id == "X"` reused the id and the new session "inherited" foreign checkpoints —
  `Runtime.RevertSessionCheckpoint` could apply foreign files (for the first turn `BaseLeafID == ""` skips
  the check).
- **Fix**: new `snapshots.Store.RemoveSession(rootSessionID)` deletes `<dataDir>/snapshots/<rootSessionID>`
  (`os.RemoveAll`, missing directory is not an error; invalid id / escape from `baseDir` is an error; empty
  dataDir is a no-op) and clears the `metas`/`seen` cache entries of that directory and its subdirectories,
  never touching foreign directories. `DeleteSession` calls it for every session in the cascade (test seam
  `removeSessionSnapshots`); snapshot removal errors are aggregated (`errors.Join`) with a localized context
  (new key `storage.session.snapshotsRemove`, en/ru, helper `storageErrWrap`) and returned with `ok=true`
  without aborting the rest of the cascade; file removal errors keep their old immediate-return behavior.
  Lock files (`locks/turns/<id>.lock`) are intentionally NOT deleted (invariant "lock files are never
  deleted"); lock order is `s.mu` → `storage.lock` → `snapshots.Store.mu` (no reverse path). `idTaken` in
  `ImportSessionData` now also treats an id as taken when the snapshots directory `<dataDir>/snapshots/<id>`
  exists or a turn lock is **held** (non-blocking `acquireTryFileLock` → busy); a stale unlocked lock file
  does not block id reuse, and the check creates no lock files for free ids (`os.Stat` before the lock
  attempt).
- **Tests**: `internal/snapshots/store_test.go` — `TestRemoveSessionRemovesDirAndCache`;
  `internal/storage/delete_snapshots_test.go` — `TestDeleteSessionRemovesSnapshots`,
  `TestImportDoesNotReuseIDWithSnapshots`, `TestImportTurnLockHeldBlocksIDReuse`,
  `TestDeleteSessionSnapshotErrorAggregated`.
- **Documentation**: `docs/en/architecture.md` (`internal/storage/`, snapshot engine), `docs/en/sessions.md`
  and `docs/ru/sessions.md` (import rules, snapshot storage).
- **Files**: `internal/snapshots/store.go`, `internal/snapshots/store_test.go`, `internal/storage/store.go`,
  `internal/storage/import.go`, `internal/storage/projects.go`, `internal/storage/delete_snapshots_test.go`,
  `internal/i18n/catalog.go`, `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`,
  `changelog.md`.

---

## 2026-12-30 — storage: откат `.jsonl` при ошибке записи меты сессии после append
## 2026-12-30 — storage: rollback of `.jsonl` when session metadata write fails after append

### Русский
- **Дефект (medium, потеря сообщения)**: двухфазная запись «дописать запись в `<id>.jsonl` (с Sync) →
  записать мету `<id>.json` (`writeSessionLocked`)» не компенсировалась: при ошибке записи меты
  (Windows sharing violation, диск полон и т.п.) запись оставалась в JSONL, а мета сохраняла старый
  `LeafID`; следующий успешный `AddMessage` брал parent от старого листа, и новая запись становилась
  сиблингом-сиротой — предыдущее сообщение молча выпадало из активной ветки/проекции.
  Затронуты `store.go` `AddMessage` и все leaf-мутаторы `tree.go`: `AddCompaction`, `AddBranchSummary`,
  `AddModelChange`, `ResetSessionModelOverrides`, `SwitchSessionRole`, `AddThinkingLevelChange`,
  `AddSessionInfo`.
- **Фикс**: перед append фиксируется размер `.jsonl` (`messagesSizeLocked`, только `os.Stat`, без
  полного чтения — горячий путь не читает файл целиком), снимается копия полей `session`; после
  append мета пишется через `writeSessionAfterAppendLocked`: при ошибке лог усекается обратно до
  прежнего размера с `Sync` (`truncateSessionLog` → `truncateFileTo`) и поля `session` восстанавливаются
  (`Role`/`Title`/`LeafID`/`UpdatedAt`), возвращается исходная ошибка меты; если усечение не удалось,
  обе причины сообщаются составной ошибкой (`%w; storage.session.appendRollback ...`), исходная ошибка
  сохранена (`errors.Is`). Ошибка самого append в `writeLeafEntryLocked`/`AddCompaction` (частичная
  запись) тоже компенсируется усечением; поля `session` при этом не меняются. Сигнатуры
  `writeLeafEntryLocked`/`appendLeafEntryLocked`/`appendLeafEntryFastLocked` получили `prevSize`.
  Новый i18n-ключ `storage.session.appendRollback` (en/ru). Seam-переменные `writeSessionFile`,
  `truncateSessionLog` для тестов; формат JSONL и порядок блокировок не изменились.
- **Тесты**: `internal/storage/append_atomic_test.go` — `TestAddMessageMetaFailureRollsBackAppend`,
  `TestLeafEntryMetaFailureRollsBackForOtherOps`,
  `TestAppendMetaAndRollbackErrorsBothReported`.
- **Документация**: `docs/en/architecture.md` (`internal/storage/`), `docs/en/testing.md`.
- **Файлы**: `internal/storage/store.go`, `internal/storage/tree.go`,
  `internal/storage/append_atomic_test.go`, `internal/i18n/catalog.go`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `changelog.md`.

### English
- **Defect (medium, lost message)**: the two-phase write "append an entry to `<id>.jsonl` (with Sync) →
  write session metadata `<id>.json` (`writeSessionLocked`)" had no compensation: if the metadata write
  failed (Windows sharing violation, disk full, etc.) the entry stayed in JSONL while the metadata kept
  the old `LeafID`; the next successful `AddMessage` took its parent from the old leaf, so the new entry
  became an orphan sibling and the previous message silently dropped out of the active branch/projection.
  Affected: `store.go` `AddMessage` and all leaf mutators in `tree.go`: `AddCompaction`,
  `AddBranchSummary`, `AddModelChange`, `ResetSessionModelOverrides`, `SwitchSessionRole`,
  `AddThinkingLevelChange`, `AddSessionInfo`.
- **Fix**: the `.jsonl` size is captured before the append (`messagesSizeLocked`, `os.Stat` only, no full
  read — the hot path never reads the whole file) and the in-memory session fields are snapshotted; after
  the append the metadata is written via `writeSessionAfterAppendLocked`: on failure the log is truncated
  back to the previous size with `Sync` (`truncateSessionLog` → `truncateFileTo`) and the session fields
  are restored (`Role`/`Title`/`LeafID`/`UpdatedAt`), returning the original metadata error; if the
  truncation also fails both causes are reported in a composite error (`%w; storage.session.appendRollback ...`)
  preserving the original error (`errors.Is`). A failed append in `writeLeafEntryLocked`/`AddCompaction`
  (partial line) is compensated the same way; session fields stay untouched. `writeLeafEntryLocked`/
  `appendLeafEntryLocked`/`appendLeafEntryFastLocked` signatures gained `prevSize`. New i18n key
  `storage.session.appendRollback` (en/ru). Test seams `writeSessionFile`, `truncateSessionLog`; JSONL
  format and lock ordering unchanged.
- **Tests**: `internal/storage/append_atomic_test.go` — `TestAddMessageMetaFailureRollsBackAppend`,
  `TestLeafEntryMetaFailureRollsBackForOtherOps`,
  `TestAppendMetaAndRollbackErrorsBothReported`.
- **Docs**: `docs/en/architecture.md` (`internal/storage/`), `docs/en/testing.md`.
- **Files**: `internal/storage/store.go`, `internal/storage/tree.go`,
  `internal/storage/append_atomic_test.go`, `internal/i18n/catalog.go`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `changelog.md`.

---

## 2026-12-30 — `selfupdate.RunProcess`: ошибка контекста при отмене/таймауте и ограниченное ожидание после kill
## 2026-12-30 — `selfupdate.RunProcess`: context error on cancel/timeout and bounded wait after kill

### Русский
- **Дефект (medium, зависание и неверная ошибка)**: `internal/selfupdate/process.go` — при отмене ctx
  (`context.Canceled`) функция убивала процесс, затем `waitErr = <-done` получал `*exec.ExitError` от
  убитого процесса и возвращала `&ExitError{Code: -1}` вместо ошибки контекста: `errors.Is(err,
  context.Canceled)` не срабатывал (например, TUI-отмена в `internal/interfaces/tui/shell.go`), а
  `self_push`/`go_sdk`/`self_checks` видели ложную «команда завершилась с кодом -1». Проверка
  `runCtx.Err()` была фактически мертва (выполнялась только при `waitErr == nil`). Кроме того, после
  kill `waitErr = <-done` ждал неограниченно: если процесс не умирал после `killProcessTree`, вызов
  `RunProcess`/`RunProcessEnv` висел вечно (ход агента не отменялся даже по Esc); `cmd.WaitDelay = 5s`
  ограничивает только закрытие пайпов, а не сам выход процесса.
- **Фикс**: `killProcessTree` вызывается через инъектируемую переменную `killProcessTreeFn` (в
  продакшене — `killProcessTree`), ожидание `<-done` после kill ограничено `killWaitTimeout` (5 с,
  `time.NewTimer` + `Stop`). При отмене ctx возвращается ошибка, оборачивающая `context.Canceled`; при
  таймауте — `fmt.Errorf("%w: %w", ErrTimeout, runCtx.Err())` (одновременно `errors.Is(err,
  ErrTimeout)` и `errors.Is(err, context.DeadlineExceeded)`, `res.TimedOut = true`). Ошибка kill
  («ошибка остановки процесса: ...») и истёкшее ожидание («процесс (pid N) не завершился за ... после
  kill») добавляются как детали, НЕ теряя причину (`%w`). В ветке отмены/таймаута `*ExitError` не
  возвращается даже при `*exec.ExitError` от убитого процесса; `res.ExitCode` по-прежнему заполняется
  из `*exec.ExitError` для диагностики. При истечении `killWaitTimeout` горутина `cmd.Wait` продолжает
  ждать в фоне и завершается, когда процесс выйдет (`done` буферизован на 1 — блокировки/паники нет).
  Обычный путь (`<-done` без отмены) не изменился: ненулевой код → `*ExitError`, гонка «процесс
  завершился, а ctx отменён» по-прежнему возвращает `res, runCtx.Err()`.
- **Тесты**: `internal/selfupdate/process_test.go` — расширен
  `TestRunProcessEnvCanceledDuringRunKillsProcess` (`errors.Is(err, context.Canceled)`, не `*ExitError`),
  новые `TestRunProcessTimeoutWrapsErrTimeoutAndDeadline`,
  `TestRunProcessCancelReturnsCtxErrorWhenKillFails` (kill не убивает процесс, `killWaitTimeout = 200ms`:
  возврат быстрый, есть деталь «не завершился», helper-подпроцесс `TestRunProcessSleepHelper`),
  `TestRunProcessCancelKillErrorDetailKeepsContextErr` (ошибка kill в деталях, `context.Canceled`
  сохранён); `TestRunProcessTimeoutAndKillTree`, `TestRunProcessTimeoutKillsUnixProcessGroup`,
  `TestRunProcessExitCodeAndOutput`, `TestRunProcessBoundedOutput`,
  `TestRunProcessEnvCanceledBeforeStartDoesNotSpawn` проходят без изменений.
- **Документация**: `docs/en/architecture.md` (`internal/selfupdate/`), `docs/en/testing.md`.
- **Файлы**: `internal/selfupdate/process.go`, `internal/selfupdate/process_test.go`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `changelog.md`.

### English
- **Defect (medium, hang and wrong error)**: `internal/selfupdate/process.go` — on ctx cancellation
  (`context.Canceled`) the function killed the process, then `waitErr = <-done` received
  `*exec.ExitError` from the killed process and returned `&ExitError{Code: -1}` instead of the context
  error: `errors.Is(err, context.Canceled)` did not match (e.g. TUI cancel in
  `internal/interfaces/tui/shell.go`), and `self_push`/`go_sdk`/`self_checks` saw a bogus "command
  exited with code -1". The `runCtx.Err()` check was effectively dead (only reached when `waitErr ==
  nil`). Also, after the kill `waitErr = <-done` waited unboundedly: if the process did not die after
  `killProcessTree`, `RunProcess`/`RunProcessEnv` hung forever (the agent turn could not be cancelled
  even with Esc); `cmd.WaitDelay = 5s` only bounds pipe closing, not process exit.
- **Fix**: `killProcessTree` is invoked via the injectable `killProcessTreeFn` variable (production —
  `killProcessTree`), and the post-kill `<-done` wait is bounded by `killWaitTimeout` (5 s,
  `time.NewTimer` + `Stop`). On ctx cancel the returned error wraps `context.Canceled`; on timeout —
  `fmt.Errorf("%w: %w", ErrTimeout, runCtx.Err())` (both `errors.Is(err, ErrTimeout)` and
  `errors.Is(err, context.DeadlineExceeded)`, `res.TimedOut = true`). Kill errors ("ошибка остановки
  процесса: ...") and an expired wait ("процесс (pid N) не завершился за ... после kill") are appended
  as details without losing the cause (`%w`). The cancel/timeout branch never returns `*ExitError` even
  when `waitErr` is `*exec.ExitError` from the killed process; `res.ExitCode` is still populated from
  `*exec.ExitError` for diagnostics. When `killWaitTimeout` expires, the `cmd.Wait` goroutine keeps
  waiting in the background and finishes when the process exits (`done` is buffered with capacity 1 —
  no blocking or panic). The normal path (`<-done` without cancellation) is unchanged: non-zero exit →
  `*ExitError`, the "process finished while ctx was cancelled" race still returns `res, runCtx.Err()`.
- **Tests**: `internal/selfupdate/process_test.go` — extended
  `TestRunProcessEnvCanceledDuringRunKillsProcess` (`errors.Is(err, context.Canceled)`, not
  `*ExitError`), new `TestRunProcessTimeoutWrapsErrTimeoutAndDeadline`,
  `TestRunProcessCancelReturnsCtxErrorWhenKillFails` (kill does not stop the process,
  `killWaitTimeout = 200ms`: fast return, "не завершился" detail, helper subprocess
  `TestRunProcessSleepHelper`), `TestRunProcessCancelKillErrorDetailKeepsContextErr` (kill error in
  details, `context.Canceled` preserved); `TestRunProcessTimeoutAndKillTree`,
  `TestRunProcessTimeoutKillsUnixProcessGroup`, `TestRunProcessExitCodeAndOutput`,
  `TestRunProcessBoundedOutput`, `TestRunProcessEnvCanceledBeforeStartDoesNotSpawn` pass unchanged.
- **Docs**: `docs/en/architecture.md` (`internal/selfupdate/`), `docs/en/testing.md`.
- **Files**: `internal/selfupdate/process.go`, `internal/selfupdate/process_test.go`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `changelog.md`.

---

## 2026-12-30 — `knowledge.Store`: общий per-dir мьютекс и межпроцессный OS-лок записи (TOCTOU id и потеря `Created`)
## 2026-12-30 — `knowledge.Store`: shared per-dir mutex and cross-process OS write lock (auto-id TOCTOU and `Created` loss)

### Русский
- **Дефект (medium, потеря данных)**: `internal/knowledge/store.go` — поле `Store.mu sync.Mutex` было
  мьютексом экземпляра, а все вызовы создают `knowledge.New(dir)` заново (`internal/tools/builtin/knowledge.go`,
  `internal/agent/system.go`, TUI, web), поэтому он ничего не сериализовал. Два одновременных `Write`
  с одинаковым title и без id проходили TOCTOU (`os.Stat` → `ErrNotExist` → оба берут один и тот же id) —
  второй молча перезаписывал первый; read-modify-write `Created` при обновлении тоже мог теряться, а между
  процессами (TUI+web, два процесса ARES) защиты не было вовсе.
- **Фикс**: (1) общий механизм OS-блокировки файла вынесен из `internal/storage` в `internal/fsutil`
  (`filelock.go`, `filelock_windows.go`, `filelock_unix.go`: `AcquireFileLock(path, timeout)` с
  `ErrFileLockTimeout`, `TryFileLock(path)` с `ErrFileLockBusy`; `LockFileEx`/`UnlockFileEx` на Windows,
  `flock` на Unix, lock-файлы не удаляются); `internal/storage/oslock.go` оставлен тонкими обёртками
  (`acquireBlockingFileLock` → локализованная `storage.lockTimeout`, `acquireTryFileLock`), поведение и
  тесты storage не изменились, `oslock_windows.go`/`oslock_unix.go` удалены; (2) в `internal/knowledge`
  вместо поля `Store.mu` — реестр мьютексов по каталогу (`mutexForDir`, как `dataDirLocks` в storage):
  все экземпляры `Store` одного каталога сериализуются; `Write` после валидации входа (пустой title,
  некорректный явный id — без создания каталогов) берёт сначала процессный мьютекс каталога, затем
  межпроцессный OS-лок `<knowledgeDir>/locks/knowledge.lock` (`fsutil.AcquireFileLock`, таймаут 30 с,
  ошибка оборачивает `fsutil.ErrFileLockTimeout`) на генерацию auto-id, чтение `existing` и запись;
  `Read`/`List`/`Search`/`SearchRelevant` берут только процессный мьютекс (записи атомарны через
  `WriteFileAtomic`), каталог `locks/` пропускается `ids()`.
- **Тесты**: `internal/knowledge/lock_test.go` — `TestConcurrentWriteSameTitleNoLoss` (16 горутин со
  своими `New(dir)` с одинаковым title: все id уникальны, ни одна заметка не потеряна; на старом коде
  падает — все получают id `same-title`), `TestConcurrentWriteUpdatesKeepCreated`,
  `TestConcurrentWriteDifferentIDsKeepCreated`, `TestInvalidWriteCreatesNoLockDir`,
  межпроцессный `TestCrossProcKnowledgeLockBlocksWriteNotReads` (helper-процесс держит knowledge.lock:
  Write ждёт, List/Read завершаются); `internal/fsutil/filelock_test.go` — таймаут
  `ErrFileLockTimeout`, busy `ErrFileLockBusy`, идемпотентный release; существующие тесты storage и
  knowledge проходят без изменений.
- **Документация**: `docs/en/architecture.md` (разделы `internal/storage/` и `internal/knowledge/`),
  `docs/en/sessions.md`, `docs/ru/sessions.md`.
- **Файлы**: `internal/fsutil/filelock.go`, `internal/fsutil/filelock_windows.go`,
  `internal/fsutil/filelock_unix.go`, `internal/fsutil/filelock_test.go`, `internal/storage/oslock.go`
  (удалены `internal/storage/oslock_windows.go`, `internal/storage/oslock_unix.go`),
  `internal/knowledge/store.go`, `internal/knowledge/relevant.go`, `internal/knowledge/lock_test.go`,
  `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`, `changelog.md`.

### English
- **Defect (medium, data loss)**: `internal/knowledge/store.go` — the `Store.mu sync.Mutex` field was a
  per-instance mutex, while every call site creates `knowledge.New(dir)` afresh
  (`internal/tools/builtin/knowledge.go`, `internal/agent/system.go`, TUI, web), so it serialized nothing.
  Two concurrent `Write` calls with the same title and no id passed the TOCTOU check (`os.Stat` →
  `ErrNotExist` → both pick the same id) — the second silently overwrote the first; the `Created`
  read-modify-write on updates could be lost too, and there was no protection at all between processes
  (TUI+web, two ARES processes).
- **Fix**: (1) the shared OS file-lock mechanism moved from `internal/storage` to `internal/fsutil`
  (`filelock.go`, `filelock_windows.go`, `filelock_unix.go`: `AcquireFileLock(path, timeout)` with
  `ErrFileLockTimeout`, `TryFileLock(path)` with `ErrFileLockBusy`; `LockFileEx`/`UnlockFileEx` on Windows,
  `flock` on Unix, lock files are never deleted); `internal/storage/oslock.go` keeps thin wrappers
  (`acquireBlockingFileLock` → localized `storage.lockTimeout`, `acquireTryFileLock`), storage behavior and
  tests are unchanged, `oslock_windows.go`/`oslock_unix.go` removed; (2) in `internal/knowledge`, instead
  of the `Store.mu` field there is a per-directory mutex registry (`mutexForDir`, like `dataDirLocks` in
  storage): all `Store` instances for one directory serialize; `Write`, after input validation (empty
  title, invalid explicit id — creating no directories), takes the in-process directory mutex first, then
  the cross-process OS lock `<knowledgeDir>/locks/knowledge.lock` (`fsutil.AcquireFileLock`, 30 s timeout,
  error wraps `fsutil.ErrFileLockTimeout`) around auto-id generation, reading `existing` and the write;
  `Read`/`List`/`Search`/`SearchRelevant` take only the in-process mutex (writes are atomic via
  `WriteFileAtomic`), `ids()` skips the `locks/` directory.
- **Tests**: `internal/knowledge/lock_test.go` — `TestConcurrentWriteSameTitleNoLoss` (16 goroutines with
  their own `New(dir)` and the same title: all ids unique, no note lost; fails on the old code — all get
  id `same-title`), `TestConcurrentWriteUpdatesKeepCreated`,
  `TestConcurrentWriteDifferentIDsKeepCreated`, `TestInvalidWriteCreatesNoLockDir`, cross-process
  `TestCrossProcKnowledgeLockBlocksWriteNotReads` (helper process holds knowledge.lock: Write waits,
  List/Read complete); `internal/fsutil/filelock_test.go` — `ErrFileLockTimeout`, `ErrFileLockBusy`,
  idempotent release; existing storage and knowledge tests pass unchanged.
- **Docs**: `docs/en/architecture.md` (`internal/storage/` and `internal/knowledge/` sections),
  `docs/en/sessions.md`, `docs/ru/sessions.md`.
- **Files**: `internal/fsutil/filelock.go`, `internal/fsutil/filelock_windows.go`,
  `internal/fsutil/filelock_unix.go`, `internal/fsutil/filelock_test.go`, `internal/storage/oslock.go`
  (`internal/storage/oslock_windows.go`, `internal/storage/oslock_unix.go` removed),
  `internal/knowledge/store.go`, `internal/knowledge/relevant.go`, `internal/knowledge/lock_test.go`,
  `docs/en/architecture.md`, `docs/en/sessions.md`, `docs/ru/sessions.md`, `changelog.md`.

---

## 2026-12-30 — `trial.Accept`: проверки до `checkout main` и возврат исходной ветки при ошибке после переключения
## 2026-12-30 — `trial.Accept`: ref checks before `checkout main` and restore of the original branch on error after the switch

### Русский
- **Дефект (medium, риск прямых коммитов в main)**: `internal/trial/trial.go` — `Accept` в ветке с
  веткой эволюции делал `git checkout main`, а затем выполнял `rev-parse main`, `git remote`,
  `merge-base --is-ancestor`, проверку `branchMoved` (`rev-parse <branch>`), а в пути `already_merged` —
  ещё и `acceptChecks`; их ошибочные `return fail(...)` не возвращали исходную ветку: HEAD оставался на
  `main`, хотя merge не выполнялся (пользователь/агент продолжал работу не в своей ветке).
- **Фикс**: (1) проверки, читающие только refs (`rev-parse main` → `oldMainSHA`, список remote,
  `merge-base --is-ancestor`, `branchMoved` при `!merged`), перенесены ДО `git checkout main` — при
  ошибке HEAD остаётся на исходной ветке; (2) после успешного `checkout main` любая ошибка
  (`runChecks` в `already_merged`-пути, `buildProduction`, обе ошибки push, `saveState`) идёт через
  `failRestore`: `restoreBranch` возвращает исходную ветку `git checkout <cur>` с независимым от отмены
  ctx (30 с) БЕЗ сброса main; ошибка возврата не маскирует исходную — добавляется к ней через
  `trial.error.restoreBranch` (`%w; ...`, `errors.Is` сохраняется) — и на путях после merge
  (`failAfterRollback`: merge/checks/commit, где `rollbackMerge` теперь возвращает ошибку
  `restoreBranch`, в т.ч. при отменённом ctx деталь добавляется к `ctx.Err()`), а не только в
  `failRestore`; `rollbackMerge` (reset --hard `oldMainSHA` — ошибка reset по-прежнему игнорируется —
  + возврат ветки) по-прежнему только для стадий после merge (merge/checks/commit);
  успешный путь остаётся на `main`, для `no_branch` (`cur == ""`) `restoreBranch` — no-op.
- **i18n**: новый ключ `trial.error.restoreBranch` (en/ru).
- **Тесты**: `TestAcceptRejectsMovedBranch` теперь вызывает Accept с HEAD на `evolution/x` и проверяет,
  что HEAD остался на `evolution/x`, main не изменился, дерево чистое; новый
  `TestAcceptRestoresBranchOnErrorAfterCheckout` (ошибка проверок в `already_merged`-пути, ошибка
  сборки, ошибка возврата ветки не маскирует исходную — HEAD остаётся на main), а также
  `TestAcceptAfterMergeRestoreFailureDoesNotMaskOriginalError` (путь после merge: красные проверки +
  ошибка возврата ветки — исходная ошибка и деталь восстановления в тексте, main сброшен, HEAD на main). Существующие тесты не
  ослаблены: повторные Accept после ошибок push/build сами переключаются на main (`cur != mainBranch`).
- **Документация**: `docs/en/evolution.md`, `docs/ru/evolution.md`, `docs/en/architecture.md`.
- **Файлы**: `internal/trial/trial.go`, `internal/trial/accept_test.go`, `internal/i18n/catalog.go`,
  `docs/en/evolution.md`, `docs/ru/evolution.md`, `docs/en/architecture.md`, `changelog.md`.

### English
- **Defect (medium, risk of direct commits to main)**: `internal/trial/trial.go` — `Accept` on a branch
  with an evolution branch ran `git checkout main` and only then performed `rev-parse main`, `git remote`,
  `merge-base --is-ancestor`, the `branchMoved` check (`rev-parse <branch>`) and, on the `already_merged`
  path, `acceptChecks`; their error `return fail(...)` paths did not return the original branch: HEAD
  stayed on `main` although no merge had happened (the user/agent kept working outside its branch).
- **Fix**: (1) ref-only checks (`rev-parse main` → `oldMainSHA`, remote list, `merge-base --is-ancestor`,
  `branchMoved` when `!merged`) moved BEFORE `git checkout main` — on error HEAD stays on the original
  branch; (2) after a successful `checkout main` any error (`runChecks` on the `already_merged` path,
  `buildProduction`, either push failure, `saveState`) goes through `failRestore`: `restoreBranch` returns
  to the original branch with `git checkout <cur>` on a fresh non-canceled ctx (30 s) WITHOUT resetting
  main; a restore failure never masks the original error — it is appended via `trial.error.restoreBranch`
  (`%w; ...`, `errors.Is` preserved) — on post-merge paths too (`failAfterRollback`: merge/checks/commit,
  where `rollbackMerge` now returns the `restoreBranch` error; on a canceled ctx the detail is appended to
  `ctx.Err()`), not only in `failRestore`; `rollbackMerge` (reset --hard `oldMainSHA` — reset errors are
  still ignored — + branch restore) still
  covers only post-merge stages (merge/checks/commit); the success path stays on `main`, and for
  `no_branch` (`cur == ""`) `restoreBranch` is a no-op.
- **i18n**: new key `trial.error.restoreBranch` (en/ru).
- **Tests**: `TestAcceptRejectsMovedBranch` now calls Accept with HEAD on `evolution/x` and asserts HEAD
  stayed on `evolution/x`, main unchanged, clean worktree; new
  `TestAcceptRestoresBranchOnErrorAfterCheckout` (checks failure on the `already_merged` path, build
  failure, branch-restore failure does not mask the original error — HEAD stays on main), plus
  `TestAcceptAfterMergeRestoreFailureDoesNotMaskOriginalError` (post-merge path: red checks + branch
  restore failure — original error and restore detail in the message, main reset, HEAD stays on main). Existing tests
  were not weakened: repeated Accept after push/build errors re-checks out main itself (`cur != mainBranch`).
- **Docs**: `docs/en/evolution.md`, `docs/ru/evolution.md`, `docs/en/architecture.md`.
- **Files**: `internal/trial/trial.go`, `internal/trial/accept_test.go`, `internal/i18n/catalog.go`,
  `docs/en/evolution.md`, `docs/ru/evolution.md`, `docs/en/architecture.md`, `changelog.md`.

---

## 2026-12-30 — `MaskURLSecrets`: вложенный `?` в fragment (hash-router) и перенесённый по строке URL (`&`-продолжение)
## 2026-12-30 — `MaskURLSecrets`: nested `?` inside a fragment (hash-router) and line-wrapped URL (`&` continuation)

### Русский
- **Дефект 1 (medium, утечка секрета)**: `internal/security/redact.go` — `maskQuerySegment` отделял
  fragment по первому `#`, но `maskQueryParams` резал параметры только по `&` и первому `=`, поэтому
  hash-router fragment с вложенным `?` (`https://app.example/#/callback?access_token=SECRET`,
  `#?token=SECRET`, `#section?token=SECRET&x=1`) не маскировался: имя параметра получалось
  `/callback?access_token`, значение `SECRET` не содержало `?` и рекурсии не было.
- **Дефект 2 (medium, регрессия)**: `urlQuerySegmentRe = [?#][^\s"'<>]*` останавливал сегмент на
  переносе строки, поэтому перенесённый URL (`?model=x\n&api_key=SECRET`) оставлял `api_key=SECRET`
  сырым (раньше весь остаток после `?` делился по `&`). Реальный сценарий — URL, перенесённый в тексте
  ошибки/превью (`internal/agent/permissions.go` `maskAndCut` → `MaskURLSecrets`).
- **Фикс**: regexp-поиск сегментов заменён явным сканером: `querySegmentEnd` (стоп на кавычках/угловых
  скобках и на пробельном прогоне, кроме прогона с `\n`/`\r`, за которым сразу идёт `&` — тогда сегмент
  продолжается, включая `&`), `maskQuerySegment` (чанки, разделённые пробельными прогонами, прогоны
  сохраняются байт-в-байт; первый чанк с ведущим `?`/`#`, следующие — с `&`), `maskQueryBody`
  (сначала fragment по `#`, затем query по `?` в остатке; каждая часть рекурсивно через
  `maskQuerySegment`). `maskQueryParams` без изменений. Сигнатура `MaskURLSecrets`, `MaskURL` перед
  маскированием и `Redact` в конце — как прежде; несекретный текст не меняется байт-в-байт, повторное
  применение идемпотентно, рекурсия всегда на строго более короткой подстроке.
- **Тесты**: `internal/security/maskurlsecrets_test.go` — `TestMaskURLSecretsFragmentNestedQuery`,
  `TestMaskURLSecretsNewlineContinuation`, `TestMaskURLSecretsIdempotent`, расширен
  `TestMaskURLSecretsPathologicalInputs` (200 вложенных `#a?b`, многострочные `&`-продолжения, битый `%`);
  `internal/agent/permission_hook_test.go` — `TestPermissionSummaryMasksMultilineAndHashRouterSecrets`.
  Существующие тесты не ослаблены.
- **Документация**: `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md` (описание `MaskURLSecrets`: вложенный `?`
  в fragment и `&`-продолжение с переносом строки).
- **Файлы**: `internal/security/redact.go`, `internal/security/maskurlsecrets_test.go`,
  `internal/agent/permission_hook_test.go`, `changelog.md`, `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`.

### English
- **Defect 1 (medium, secret leak)**: `internal/security/redact.go` — `maskQuerySegment` split the
  fragment at the first `#`, but `maskQueryParams` only split on `&` and the first `=`, so a hash-router
  fragment with a nested `?` (`https://app.example/#/callback?access_token=SECRET`, `#?token=SECRET`,
  `#section?token=SECRET&x=1`) was not masked: the parameter name became `/callback?access_token`, the
  value `SECRET` had no `?` and no recursion happened.
- **Defect 2 (medium, regression)**: `urlQuerySegmentRe = [?#][^\s"'<>]*` stopped a segment at a newline,
  so a line-wrapped URL (`?model=x\n&api_key=SECRET`) left `api_key=SECRET` raw (previously the whole
  remainder after `?` was split on `&`). Real scenario: a URL wrapped across lines in an error message or
  preview (`internal/agent/permissions.go` `maskAndCut` → `MaskURLSecrets`).
- **Fix**: regexp segment search replaced with an explicit scanner: `querySegmentEnd` (stops at
  quotes/angle brackets and at a whitespace run, except a run containing `\n`/`\r` immediately followed by
  `&` — the segment continues, including `&`), `maskQuerySegment` (chunks separated by whitespace runs,
  runs preserved byte-for-byte; first chunk with leading `?`/`#`, following chunks with `&`),
  `maskQueryBody` (fragment by `#` first, then query by `?` in the rest; each part recurses through
  `maskQuerySegment`). `maskQueryParams` unchanged. `MaskURLSecrets` signature, `MaskURL` before masking
  and `Redact` at the end unchanged; text without secrets is returned byte-for-byte, repeated application
  is idempotent, recursion is always on a strictly shorter substring.
- **Tests**: `internal/security/maskurlsecrets_test.go` — `TestMaskURLSecretsFragmentNestedQuery`,
  `TestMaskURLSecretsNewlineContinuation`, `TestMaskURLSecretsIdempotent`, extended
  `TestMaskURLSecretsPathologicalInputs` (200 nested `#a?b`, multi-line `&` continuations, broken `%`);
  `internal/agent/permission_hook_test.go` — `TestPermissionSummaryMasksMultilineAndHashRouterSecrets`.
  Existing tests were not weakened.
- **Docs**: `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md` (`MaskURLSecrets` description: nested `?` in a
  fragment and newline `&` continuation).
- **Files**: `internal/security/redact.go`, `internal/security/maskurlsecrets_test.go`,
  `internal/agent/permission_hook_test.go`, `changelog.md`, `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`.

---

## 2026-12-30 — Windows: префикс `\\?\`/`\\?\UNC\` для Win32-вызовов на длинных путях и корректное снятие префикса UNC
## 2026-12-30 — Windows: `\\?\`/`\\?\UNC\` prefix for Win32 long-path calls and correct UNC prefix stripping

### Русский
- **Дефект (high, path-guard)**: `internal/fsutil/path_windows.go` `longPathName` вызывал
  `GetLongPathNameW` напрямую с сырым путём (без префикса расширенной длины `\\?\`). По контракту
  Win32 Unicode-версия `GetLongPathNameW` для путей длиннее `MAX_PATH` (260) требует префикс `\\?\`
  (для UNC — `\\?\UNC\`); без него на системах/конфигурациях с действующим ограничением `MAX_PATH`
  вызов возвращает 0 → `longPathName` возвращает путь как есть → `fsutil.CanonicalPath` не раскрывает
  8.3 short name (`NODE_M~1`) → Windows-нормализация guard'а (`normalizeWindowsComponent`) видит
  неразвёрнутый компонент → guard'ы (`IsWriteForbidden`, `isWorkspaceWriteForbidden`, `IsInsideDir`)
  могли пропустить запись в `node_modules`/`.git`/dataDir через длинный 8.3-путь. На тестовой машине
  (Windows 10 19044, `LongPathsEnabled=0`) пробник показал, что непрефиксованный вызов для путей
  356/1000 символов всё равно раскрывал short name (регрессия локально не воспроизводилась), но код
  нарушал документированный контракт Win32 и не гарантирован на других системах.
- **Второй баг в том же коде**: снятие префикса (`strings.TrimPrefix(s, "\\?\")`, затем `"\??\"`)
  ломало UNC-форму: `\\?\UNC\server\share\x` превращалось в `UNC\server\share\x` (терялись `\\`).
- **Фикс**: добавлены пакетные помощники `winLongPathArg` (короткие/относительные/уже префиксованные
  пути — как есть; длинные `>= 248` абсолютные: `\\` → `\\?\UNC\` + остаток, иначе `\\?\` + путь) и
  `stripWinLongPathPrefix` (`\\?\UNC\`/`\\.\UNC\`/`\??\UNC\` регистронезависимо → `\\` + остаток;
  `\\?\`/`\\.\`/`\??\` → без префикса); `longPathName` вызывает `GetLongPathNameW` с `winLongPathArg(p)`
  и снимает префикс результата через `stripWinLongPathPrefix`. Сигнатуры `CanonicalPath`/`SamePath` и
  поведение на не-Windows не изменены.
- **Тесты**: `internal/fsutil/path_windows_test.go` — `TestWinLongPathArg`, `TestStripWinLongPathPrefix`
  (контракт префиксов, включая UNC и уже префиксованные формы) и `TestCanonicalPathLongPathShortNames`
  (реальный путь > 260 символов: 8.3 short name раскрывается, `SamePath` в обе стороны, `\\?\`-форма
  канонизируется так же); `internal/tools/builtin/self_guard_windows_test.go` —
  `TestSelfWriteGuardsLongPathShortNames` (длинный путь: 8.3 short name в `node_modules` не обходит
  guard (`self_write`/`edit` отклоняют, файлы не созданы/не изменены), запись в `.git `/`.git.` на длинном пути
  отклоняется, легитимная запись по длинному пути разрешена, `workspace_write` отклоняет 8.3 short
  name dataDir/`.git `/`.git.`). Существующие
  тесты не изменены. На тестовой Windows 10 новые интеграционные тесты проходили бы и до фикса
  (см. выше); контракт фиксируют юнит-тесты `TestWinLongPathArg`/`TestStripWinLongPathPrefix` (до фикса
  этих функций не было — тесты не скомпилировались бы; старое снятие префикса дало бы
  `\\?\UNC\server\share\x` → `UNC\server\share\x`, что и зафиксировано в `TestStripWinLongPathPrefix`).
- **Документация**: `docs/en/architecture.md` (раздел 6, path guards — про `\\?\`/`\\?\UNC\` для
  длинных путей), `docs/en/agent.md` (workspace guards), `AGENTS.md` (строка 15, с подгонкой размера
  под лимит < 32 KiB).
- **Файлы**: `internal/fsutil/path_windows.go`, `internal/fsutil/path_windows_test.go`,
  `internal/tools/builtin/self_guard_windows_test.go`, `changelog.md`, `docs/en/architecture.md`,
  `docs/en/agent.md`, `AGENTS.md`.
- **Попутно (тест)**: `internal/config/settings_test.go`
  `TestLoadSettingsMigrationExistingProviderKeysNotOverwritten` не изолировал `ARES_PROVIDER`/`ARES_BASE_URL`
  из окружения процесса — при нестандартных настройках провайдера пользователя (например
  `ARES_PROVIDER=openai`, `ARES_BASE_URL=https://api.kimi.ai/coding/v1`) legacy-ключ импортировался
  поверх существующего, тест падал и блокировал `self_checks`/`self_merge`; добавлен
  `unsetEnv` для этих переменных (как в соседних тестах).

### English
- **Defect (high, path guard)**: `internal/fsutil/path_windows.go` `longPathName` called
  `GetLongPathNameW` directly with the raw path (no extended-length `\\?\` prefix). Per the Win32
  contract the Unicode `GetLongPathNameW` needs the `\\?\` prefix (`\\?\UNC\` for UNC) for paths longer
  than `MAX_PATH` (260); without it, on systems/configurations enforcing `MAX_PATH`, the call returns 0 →
  `longPathName` returns the path unchanged → `fsutil.CanonicalPath` does not expand 8.3 short names
  (`NODE_M~1`) → the Windows guard normalization (`normalizeWindowsComponent`) sees an unexpanded
  component → guards (`IsWriteForbidden`, `isWorkspaceWriteForbidden`, `IsInsideDir`) could let writes to
  `node_modules`/`.git`/dataDir through a long 8.3 path. On the test machine (Windows 10 19044,
  `LongPathsEnabled=0`) a probe showed the unprefixed call still expanded short names for 356/1000-char
  paths (the regression did not reproduce locally), but the code violated the documented Win32 contract
  and is not guaranteed on other systems.
- **Second bug in the same code**: prefix stripping (`strings.TrimPrefix(s, "\\?\")`, then `"\??\"`)
  broke UNC: `\\?\UNC\server\share\x` became `UNC\server\share\x` (the leading `\\` was lost).
- **Fix**: added package helpers `winLongPathArg` (short/relative/already-prefixed paths unchanged; long
  `>= 248` absolute paths: `\\` → `\\?\UNC\` + rest, else `\\?\` + path) and `stripWinLongPathPrefix`
  (`\\?\UNC\`/`\\.\UNC\`/`\??\UNC\` case-insensitively → `\\` + rest; `\\?\`/`\\.\`/`\??\` → without
  prefix); `longPathName` calls `GetLongPathNameW` with `winLongPathArg(p)` and strips the prefix from the
  result via `stripWinLongPathPrefix`. `CanonicalPath`/`SamePath` signatures and non-Windows behavior are
  unchanged.
- **Tests**: `internal/fsutil/path_windows_test.go` — `TestWinLongPathArg`, `TestStripWinLongPathPrefix`
  (prefix contract incl. UNC and already-prefixed forms) and `TestCanonicalPathLongPathShortNames` (a real
  > 260-char path: 8.3 short name expands, `SamePath` both ways, the `\\?\` form canonicalizes the same);
  `internal/tools/builtin/self_guard_windows_test.go` — `TestSelfWriteGuardsLongPathShortNames` (long
  path: a short name in `node_modules` does not bypass `self_write`/`edit`, `.git `/`.git.` on a long path
  are rejected, a legitimate long-path write is allowed, `workspace_write` rejects an 8.3 short name of
  the dataDir plus `.git ` and `.git.`). Existing tests are unchanged. On the test Windows 10 the new
  integration tests would pass before the fix too (see above); the contract is pinned by the unit tests
  `TestWinLongPathArg`/`TestStripWinLongPathPrefix` (those helpers did not exist before the fix, so the
  tests would not compile; the old prefix stripping turned `\\?\UNC\server\share\x` into
  `UNC\server\share\x`, which `TestStripWinLongPathPrefix` pins).
- **Docs**: `docs/en/architecture.md` (section 6, path guards — `\\?\`/`\\?\UNC\` for long paths),
  `docs/en/agent.md` (workspace guards), `AGENTS.md` (line 15, size kept under the < 32 KiB limit).
- **Files**: `internal/fsutil/path_windows.go`, `internal/fsutil/path_windows_test.go`,
  `internal/tools/builtin/self_guard_windows_test.go`, `changelog.md`, `docs/en/architecture.md`,
  `docs/en/agent.md`, `AGENTS.md`.
- **Incidental (test)**: `internal/config/settings_test.go`
  `TestLoadSettingsMigrationExistingProviderKeysNotOverwritten` did not isolate `ARES_PROVIDER`/`ARES_BASE_URL`
  from the process environment — with non-default user provider settings (e.g. `ARES_PROVIDER=openai`,
  `ARES_BASE_URL=https://api.kimi.ai/coding/v1`) the legacy key was imported over the existing one, the
  test failed and blocked `self_checks`/`self_merge`; added `unsetEnv` for those variables (as in the
  neighbouring tests).

---

## 2026-12-29 — `web_fetch`: SSRF-защита (только публичные адреса назначения, включая редиректы и dial)
## 2026-12-29 — `web_fetch`: SSRF guard (public destination addresses only, including redirects and dial)

### Русский
- **Дефект (high, SSRF)**: `web_fetch` (`internal/tools/builtin/webfetch.go`) проверял только схему
  `http`/`https` (`url.Parse` + `Scheme`), а хост/IP назначения не проверял вообще: `CheckRedirect`
  также ограничивался схемой следующего перехода, `http.Client` использовал транспорт по умолчанию
  (`ProxyFromEnvironment`, произвольный `DialContext`) и следовал редиректам на любой хост. Сценарий:
  промпт-инъекция/модель вызывает `web_fetch {"url":"http://127.0.0.1:5887/api/sessions"}` — локальный
  web-UI АРЭС на loopback-бинде (`docs/en/config.md`, web UI) пропускает такой запрос (loopback `Host`,
  отсутствие `Origin`, пустой `ARES_WEB_TOKEN`) и история сессий (`~/.ares/data`) попадает в контекст
  LLM. Также были достижимы `http://169.254.169.254/latest/meta-data/` (cloud metadata),
  `http://10.0.0.5/…`, `http://[::1]:…` и редирект с внешнего URL на внутренний адрес. `web_fetch`
  входит в `readTools`, то есть доступен даже read-only ролям (`plan`/`reviewer`/`explore`).
- **Фикс**: добавлен валидатор не-публичных адресов `isBlockedWebFetchIP(ip net.IP) bool`
  (нормализация через `net/netip`: `Unmap()` для IPv4-mapped, IPv4-compatible `::a.b.c.d`, 6to4
  `2002::/16` и NAT64 `64:ff9b::/96`, `64:ff9b:1::/48`). Блокируются: loopback (`127/8`, `::1`),
  приватные сети (`10/8`, `172.16/12`, `192.168/16`, `fc00::/7`), link-local и metadata
  (`169.254/16`, `fe80::/10`), multicast/broadcast и зарезервированные (`224/4`, `240/4`,
  `255.255.255.255`, `ff00::/8`), «this network» (`0/8`, `::`), CGNAT (`100.64/10`); нераспознанный
  адрес тоже считается заблокированным (fail-closed). Новые функции `resolveWebFetchHost` /
  `validateWebFetchURL`: для IP-литерала проверяется сам адрес, для имени — резолв
  `net.DefaultResolver.LookupIP` и отказ, если ЛЮБОЙ из полученных адресов не-публичный (или адресов
  нет, или резолв не удался). Проверка выполняется для исходного URL и для КАЖДОГО редиректа в
  `CheckRedirect` (лимит 10 редиректов и проверка схемы сохранены). Защита от DNS-rebinding: собственный
  `http.Transport` (`webFetchTransport`) с `DialContext`, который резолвит хост заново непосредственно
  перед соединением, снова проверяет все адреса и подключается напрямую к разрешённому IP-литералу
  (`net.JoinHostPort(ip, port)`); `Proxy: nil` (прокси из окружения не используются, чтобы политика
  проверяла фактический адрес назначения), `TLSHandshakeTimeout` 10 с, `ResponseHeaderTimeout` 20 с,
  `defer transport.CloseIdleConnections()`. Ошибки отказа — понятный текст через `webFetchError`
  (`MaskURLs` + маскировка query + `Redact`, без userinfo/секретов), локализованы новыми ключами
  i18n `webfetch.error.hostEmpty`, `webfetch.error.resolve`, `webfetch.error.noAddresses`,
  `webfetch.error.nonPublic` (en + ru паритет); ошибка политики не оборачивается в
  «request failed». Seam-переменные `webFetchLookupIP` / `webFetchBlockedIP` / `webFetchDialContext`
  нужны только тестам (прод-значения — настоящие резолвер, валидатор и dialer); существующие тесты
  адаптированы через helper `allowLoopbackWebFetch` (loopback разрешается только в тестах, `t.Parallel`
  в этих тестах снят). Новые тесты: табличный `TestIsBlockedWebFetchIP`, отказ по SSRF-целям без
  подмены валидатора (`TestWebFetchBlocksNonPublicTargets` — запрос к loopback-серверу не уходит
  вовсе), имя с приватным IP / пустой ответ / ошибка резолва
  (`TestWebFetchBlocksHostnameResolvingToNonPublicIP`), редирект на `169.254.169.254`
  (`TestWebFetchBlocksRedirectToNonPublicAddress`), успешный fetch публичного адреса через seam'ы
  (`TestWebFetchPublicHostViaSeams`), отказ при DNS-rebinding на этапе dial
  (`TestWebFetchBlocksDNSRebindingAtDial`), локализация отказа
  (`TestWebFetchBlockedMessageLocalized`).

### English
- **Defect (high, SSRF)**: `web_fetch` (`internal/tools/builtin/webfetch.go`) validated only the
  `http`/`https` scheme (`url.Parse` + `Scheme`) and never checked the destination host/IP:
  `CheckRedirect` also only checked the next hop's scheme, `http.Client` used the default transport
  (`ProxyFromEnvironment`, arbitrary `DialContext`) and followed redirects to any host. Scenario: a
  prompt injection / the model calls `web_fetch {"url":"http://127.0.0.1:5887/api/sessions"}` — the
  local ARES web UI on a loopback bind (`docs/en/config.md`, web UI) accepts such a request (loopback
  `Host`, no `Origin`, empty `ARES_WEB_TOKEN`) and the session history (`~/.ares/data`) lands in the
  LLM context. `http://169.254.169.254/latest/meta-data/` (cloud metadata), `http://10.0.0.5/...`,
  `http://[::1]:...` and a redirect from an external URL to an internal address were reachable as
  well. `web_fetch` is part of `readTools`, i.e. available even to read-only roles
  (`plan`/`reviewer`/`explore`).
- **Fix**: added the non-public address validator `isBlockedWebFetchIP(ip net.IP) bool` (normalised
  via `net/netip`: `Unmap()` for IPv4-mapped, IPv4-compatible `::a.b.c.d`, 6to4 `2002::/16` and NAT64
  `64:ff9b::/96`, `64:ff9b:1::/48`). Blocked: loopback (`127/8`, `::1`), private networks (`10/8`,
  `172.16/12`, `192.168/16`, `fc00::/7`), link-local and metadata (`169.254/16`, `fe80::/10`),
  multicast/broadcast and reserved (`224/4`, `240/4`, `255.255.255.255`, `ff00::/8`), "this network"
  (`0/8`, `::`), CGNAT (`100.64/10`); an unrecognised address is blocked too (fail-closed). New
  helpers `resolveWebFetchHost` / `validateWebFetchURL`: an IP literal is checked directly, a hostname
  is resolved with `net.DefaultResolver.LookupIP` and refused if ANY returned address is non-public
  (or no addresses are returned, or resolution fails). The check runs for the original URL and for
  EVERY redirect in `CheckRedirect` (the 10-redirect limit and the scheme check are preserved).
  DNS-rebinding protection: a dedicated `http.Transport` (`webFetchTransport`) with a `DialContext`
  that resolves the host again right before connecting, re-validates every address and dials the
  allowed IP literal directly (`net.JoinHostPort(ip, port)`); `Proxy: nil` (environment proxies are
  not used so that the policy checks the real destination address), `TLSHandshakeTimeout` 10 s,
  `ResponseHeaderTimeout` 20 s, `defer transport.CloseIdleConnections()`. Refusals are readable
  errors built through `webFetchError` (`MaskURLs` + query masking + `Redact`, no userinfo/secrets)
  and localised with the new i18n keys `webfetch.error.hostEmpty`, `webfetch.error.resolve`,
  `webfetch.error.noAddresses`, `webfetch.error.nonPublic` (en + ru parity); a policy error is not
  wrapped into "request failed". The seam variables `webFetchLookupIP` / `webFetchBlockedIP` /
  `webFetchDialContext` exist for tests only (production values are the real resolver, validator and
  dialer); the existing tests are adapted via the `allowLoopbackWebFetch` helper (loopback is allowed
  in tests only, `t.Parallel` removed from those tests). New tests: table-driven
  `TestIsBlockedWebFetchIP`, SSRF refusals with the real validator (`TestWebFetchBlocksNonPublicTargets`
  — the request never reaches the loopback server), hostname with a private IP / empty answer /
  resolution error (`TestWebFetchBlocksHostnameResolvingToNonPublicIP`), redirect to `169.254.169.254`
  (`TestWebFetchBlocksRedirectToNonPublicAddress`), successful public fetch via seams
  (`TestWebFetchPublicHostViaSeams`), DNS-rebinding refusal at dial time
  (`TestWebFetchBlocksDNSRebindingAtDial`), localised refusal text
  (`TestWebFetchBlockedMessageLocalized`).

---

## 2026-12-29 — `security.MaskURLSecrets`: маскировка секретных параметров во всех `?`/`#`-сегментах текста
## 2026-12-29 — `security.MaskURLSecrets`: mask secret parameters in every `?`/`#` segment of the text

### Русский
- **Дефект (medium, утечка секретов)**: `security.MaskURLSecrets` (`internal/security/redact.go`)
  маскировал значения секретных query-параметров только в группе после ПЕРВОГО символа `?` во всём
  тексте, причём `rest` забирал весь остаток текста до конца (включая последующие URL и кавычки). Если
  в этой единственной группе (`strings.Split(rest, "&")` до `#`/конца) не было секретного имени
  параметра, `changed` оставался `false` и текст возвращался без маскировки вообще — вместе с
  последующими `?api_key=`/`?token=`. Fragment (`#access_token=…`) не проверялся никогда: `frag`
  отрезался и приклеивался обратно как есть. Значение маскируется только по имени параметра, поэтому
  `Redact` (env-ключи/`RegisterSecret`) такой секрет не скрывает. Подтверждённые сценарии:
  (1) превью команды `shell_exec` в диалоге разрешений и в событии
  (`internal/agent/permissions.go` `permissionSummary` → `maskAndCut` →
  `security.MaskURLSecrets`): команда `echo "why?"; curl "https://api.example.com/v1?api_key=SECRET"`
  — первый `?` попадает в `why?`, имя «параметра» получается `"; curl "https://h/p?api_key` →
  `changed=false` → `?api_key=SECRET` показывается как есть; (2) текст с двумя URL
  (`Get "https://a/?x=1": Get "https://b/?token=SECRET"`): первый `?` даёт группу `x=1` →
  `changed=false` → `token=SECRET` не маскируется; (3) `https://api.example.com/cb#access_token=SECRET`
  — `#`-фрагмент не проверялся. Тот же `MaskURLSecrets` используется в ошибках провайдеров/импорта/
  MCP/LLM (`internal/llm/client.go`, `internal/mcp/http.go`, `internal/app/provider_probe.go`,
  `provider_models_refresh.go`, `opencode_import.go`, `internal/cli/eval.go`, TUI-меню провайдеров).
- **Фикс**: `MaskURLSecrets` теперь = `Redact(maskURLQuerySecrets(MaskURL(raw)))`. После `MaskURL`
  (userinfo) регулярка `[?#][^\s"'<>]*` находит ВСЕ query/fragment-сегменты текста (до пробела,
  кавычки, `<`, `>`), и каждый обрабатывается отдельно: сегмент разбивается по первому `#` на
  query-часть и fragment-часть (fragment обрабатывается как отдельный сегмент со своим `#`),
  содержимое делится по `&`, для каждого параметра `name, value, hasEq := strings.Cut(part, "=")`,
  имя декодируется `url.QueryUnescape` (ошибка → сырое имя) и при `hasEq` +
  `strings.ToLower(decoded)` ∈ `urlSecretQueryKeys` (`key`, `api_key`, `apikey`, `api-key`, `token`,
  `access_token`, `auth_token`, `authorization`, `password`, `secret`, `sig`, `signature`) значение
  заменяется на `name + "=" + "***"` — исходное (в т.ч. percent-encoded) имя, порядок и остальные
  параметры сохраняются. Значения со вложенным `?` (`?next=https://a/?token=x`) обрабатываются
  рекурсивно (`maskQueryParams` → `maskURLQuerySecrets`); аргумент рекурсии каждый раз строго короче
  (сегмент/значение — подстрока предыдущего), поэтому зацикливание невозможно. Сегменты без секретных
  параметров возвращаются побайтово без изменений (обычные URL и проза с `?` не искажаются), пустой
  `?`/`#`, параметр без `=` (`?token`), пустые параметры и мусорный вход не паникуют. `MaskURL`-часть и
  финальный `Redact` не менялись.
- **Тесты**: `internal/security/maskurlsecrets_test.go` — существующий `TestMaskURLSecrets` не менялся
  (все кейсы проходят); добавлены `TestMaskURLSecretsAllSegments` (12 подкейсов: `?` в прозе перед URL,
  два URL в одном тексте, `#access_token=`, `#token=…&state=ok`, вложенный `?next=https://a/?token=…&x=1`,
  `Api%5FKey=` в смешанном регистре/percent-encoding, `?key=…#token=…#`-сочетание, несколько секретных
  параметров подряд, `?&&token&`, пустые `?`/`#`, проза с несколькими `?` без секретов — текст не
  меняется, обычный текст без `?`/`#`) и `TestMaskURLSecretsPathologicalInputs` (20+ мусорных и глубоко
  вложенных входов: нет паники, нет утечки). `internal/agent/permission_hook_test.go` —
  `TestPermissionSummaryMasksQuerySecretBeforeFirstQuestionMark`: `permissionSummary` для команды
  `echo "why?"; curl "https://api.example.com/v1?api_key=SECRET"` и для аргументов не-shell-тула с
  `?x=1` + `#token=…` не содержит секрет (он не зарегистрирован в env/`RegisterSecret`, поэтому
  маскирует только `MaskURLSecrets`) и содержит `api_key=***`; текст команды до URL сохранён.
- **Документация**: `docs/ru/cli-rpc.md`, `docs/en/cli-rpc.md` (уточнено: маскируются секретные
  параметры во всех `?`/`#`-сегментах текста, включая вложенные), `changelog.md`. `AGENTS.md` не
  менялся (действующая формулировка «`MaskURLSecrets` masks query params (`key`, `token`)+`Redact`»
  остаётся верной; размер файла у лимита `TestAgentsDocSizeAndAnchors`).

### English
- **Defect (medium, secret leak)**: `security.MaskURLSecrets` (`internal/security/redact.go`) masked
  secret query parameter values only in the group after the FIRST `?` of the whole text, and `rest`
  swallowed the entire remainder of the text (including following URLs and quotes). When that single
  group (`strings.Split(rest, "&")` up to `#`/end) had no secret parameter name, `changed` stayed
  `false` and the text was returned completely unmasked — together with any following `?api_key=`/
  `?token=`. The fragment (`#access_token=…`) was never inspected: `frag` was cut off and re-attached
  verbatim. Masking is by parameter name only, so `Redact` (env keys/`RegisterSecret`) does not hide such
  a secret. Confirmed scenarios: (1) `shell_exec` command preview in the permission dialog and event
  (`internal/agent/permissions.go` `permissionSummary` → `maskAndCut` → `security.MaskURLSecrets`):
  `echo "why?"; curl "https://api.example.com/v1?api_key=SECRET"` — the first `?` lands in `why?`, the
  bogus "parameter" name becomes `"; curl "https://h/p?api_key` → `changed=false` → `?api_key=SECRET`
  is shown as is; (2) a text with two URLs (`Get "https://a/?x=1": Get "https://b/?token=SECRET"`): the
  first `?` yields the `x=1` group → `changed=false` → `token=SECRET` is not masked; (3)
  `https://api.example.com/cb#access_token=SECRET` — the `#` fragment is never checked. The same
  `MaskURLSecrets` is used in provider/import/MCP/LLM errors (`internal/llm/client.go`,
  `internal/mcp/http.go`, `internal/app/provider_probe.go`, `provider_models_refresh.go`,
  `opencode_import.go`, `internal/cli/eval.go`, TUI provider menus).
- **Fix**: `MaskURLSecrets` is now `Redact(maskURLQuerySecrets(MaskURL(raw)))`. After `MaskURL`
  (userinfo) the `[?#][^\s"'<>]*` regexp finds EVERY query/fragment segment of the text (up to a space,
  quote, `<`, `>`), and each is processed separately: the segment is split at the first `#` into a query
  part and a fragment part (the fragment is handled as its own segment with its `#`), the content is
  split on `&`, for every parameter `name, value, hasEq := strings.Cut(part, "=")`, the name is decoded
  with `url.QueryUnescape` (error → raw name) and, when `hasEq` and
  `strings.ToLower(decoded)` ∈ `urlSecretQueryKeys` (`key`, `api_key`, `apikey`, `api-key`, `token`,
  `access_token`, `auth_token`, `authorization`, `password`, `secret`, `sig`, `signature`), the value is
  replaced by `name + "=" + "***"` — the original (possibly percent-encoded) name, the order and the
  other parameters are preserved. Values containing a nested `?` (`?next=https://a/?token=x`) are
  processed recursively (`maskQueryParams` → `maskURLQuerySecrets`); the recursion argument is strictly
  shorter every time (a segment/value is a substring of the previous one), so looping is impossible.
  Segments with no secret parameters are returned byte-for-byte unchanged (plain URLs and prose with `?`
  stay intact); an empty `?`/`#`, a parameter without `=` (`?token`), empty parameters and garbage input
  never panic. The `MaskURL` part and the final `Redact` are unchanged.
- **Tests**: `internal/security/maskurlsecrets_test.go` — the existing `TestMaskURLSecrets` is untouched
  (all cases pass); added `TestMaskURLSecretsAllSegments` (12 subcases: `?` in prose before a URL, two
  URLs in one text, `#access_token=`, `#token=…&state=ok`, nested `?next=https://a/?token=…&x=1`,
  `Api%5FKey=` mixed case/percent-encoding, `?key=…#token=…#` combination, several secret parameters in a
  row, `?&&token&`, empty `?`/`#`, prose with several `?` and no secrets — text unchanged, plain text
  without `?`/`#`) and `TestMaskURLSecretsPathologicalInputs` (20+ garbage and deeply nested inputs: no
  panic, no leak). `internal/agent/permission_hook_test.go` —
  `TestPermissionSummaryMasksQuerySecretBeforeFirstQuestionMark`: `permissionSummary` for
  `echo "why?"; curl "https://api.example.com/v1?api_key=SECRET"` and for non-shell tool arguments with
  `?x=1` + `#token=…` contains no secret (it is not registered in env/`RegisterSecret`, so only
  `MaskURLSecrets` can mask it) and does contain `api_key=***`; the command text before the URL is kept.
- **Docs**: `docs/ru/cli-rpc.md`, `docs/en/cli-rpc.md` (clarified: secret parameters are masked in every
  `?`/`#` segment of the text, nested ones included), `changelog.md`. `AGENTS.md` unchanged (the current
  wording "`MaskURLSecrets` masks query params (`key`, `token`)+`Redact`" stays true; the file is at the
  `TestAgentsDocSizeAndAnchors` size limit).

---

## 2026-12-29 — `trial start`: интерактивное окно консоли для тестовой сборки (Windows)
## 2026-12-29 — `trial start`: interactive console window for the trial build (Windows)

### Русский
- **Дефект (high)**: `trial.Start` / `self_trial start` / `ares trial start` фактически не работал на
  Windows. `spawnDetachedProcess` (`internal/trial/spawn_windows.go`) запускал `bin/ares-trial.exe tui`
  через `os/exec` с `Stdin/Stdout/Stderr = nil`, а `os/exec` при этом всегда выставляет
  `STARTF_USESTDHANDLES` и подставляет вместо потоков `os.DevNull` (NUL-хендлы). Дочерний TUI получал NUL
  на stdin/stdout, `fullscreenEnabled` (`internal/interfaces/tui/tui.go`) возвращал false, TUI уходил в
  line-режим, `ReadString('\n')` сразу давал EOF, и процесс выходил с кодом 0. Через
  `launchGracePeriod` (1.5 c) `processAlive(pid)` давал false → `startFailed` → авто-откат с удалением
  тестового бинарника. Комментарий обещал «новое окно консоли», но консольные хендлы не передавались.
  Эмпирически подтверждено пробником (родитель с перенаправленным stdio, как у агента/CI): до фикса
  `GetConsoleMode(Stdin)`/`GetConsoleMode(Stdout)` в дочернем процессе — `The handle is invalid`; после
  фикса — реальные консольные хендлы (режимы 0x1f7 и 0x7).
- **Фикс**: `spawnDetachedProcess` (Windows) переписан на `syscall.CreateProcess` напрямую (сигнатура и
  переменная `spawnDetached` не менялись): `appName` — UTF-16 путь, `commandLine` — `syscall.EscapeArg`
  для пути и каждого аргумента (`buildCommandLine`), `currentDir` — UTF-16 каталог (пустой → nil),
  `env = nil` (наследование окружения родителя), `inheritHandles = false`,
  `creationFlags = CREATE_NEW_CONSOLE | CREATE_NEW_PROCESS_GROUP`, `StartupInfo` с `Cb` и `Flags = 0`
  (без `STARTF_USESTDHANDLES`) — консольная подсистема сама инициализирует stdin/stdout/stderr хендлами
  новой консоли, поэтому TUI стартует интерактивно. После успеха `pi.Process`/`pi.Thread` закрываются
  (раньше хендл держал фоновый `cmd.Wait`); `selfupdate.ProcessAlive(pid)` и `KillPID(pid)` работают с
  этим PID как обычно.
- **Unix**: поведение `spawn_other.go` не менялось (detached-сессия, stdio = NUL): новое окно терминала
  без эмулятора терминала не создать, поэтому интерактивный пробный запуск на Unix — через рестарт в
  trial из TUI (`/evolution`) или `bin/ares-trial tui` в своём терминале. Ограничение задокументировано в
  комментарии кода и в `docs/ru|en/evolution.md`, `docs/ru|en/cli-rpc.md`.
- **Тесты**: новый `internal/trial/spawn_windows_test.go` (`//go:build windows`):
  `TestSpawnDetachedProcessNewConsole` (helper-процесс — сам тестовый бинарник с
  `-test.run=^TestTrialSpawnHelperProcess$`, проверяет `syscall.GetConsoleMode` для stdin и stdout и
  пишет результат в файл), `TestSpawnDetachedProcessMissingBinary` (несуществующий путь → ошибка) и
  `TestBuildCommandLine`. Проверено, что тест ловит регресс: со старой реализацией на `os/exec` он падает
  с `stdin/stdout дочернего процесса не консольные`.
- **Документация**: `docs/ru/evolution.md`, `docs/en/evolution.md`, `docs/ru/cli-rpc.md`,
  `docs/en/cli-rpc.md`, `changelog.md`.

### English
- **Defect (high)**: `trial.Start` / `self_trial start` / `ares trial start` did not work on Windows.
  `spawnDetachedProcess` (`internal/trial/spawn_windows.go`) launched `bin/ares-trial.exe tui` via `os/exec`
  with `Stdin/Stdout/Stderr = nil`, and `os/exec` always sets `STARTF_USESTDHANDLES` while substituting
  `os.DevNull` (NUL handles) for those streams. The child TUI got NUL on stdin/stdout, `fullscreenEnabled`
  (`internal/interfaces/tui/tui.go`) returned false, the TUI fell back to line mode, `ReadString('\n')` hit
  EOF immediately and the process exited with code 0. After `launchGracePeriod` (1.5 s) `processAlive(pid)`
  was false → `startFailed` → auto-rollback removing the trial binary. The comment promised a "new console
  window", but console handles were never handed over. Confirmed empirically with a probe (redirected-stdio
  parent, as in an agent/CI): before the fix `GetConsoleMode(Stdin)`/`GetConsoleMode(Stdout)` in the child
  reported `The handle is invalid`; after the fix they return real console handles (modes 0x1f7 and 0x7).
- **Fix**: the Windows `spawnDetachedProcess` is rewritten to call `syscall.CreateProcess` directly (the
  signature and the `spawnDetached` variable are unchanged): `appName` is the UTF-16 path, `commandLine` is
  built with `syscall.EscapeArg` for the path and every argument (`buildCommandLine`), `currentDir` is the
  UTF-16 directory (empty → nil), `env = nil` (parent environment inherited), `inheritHandles = false`,
  `creationFlags = CREATE_NEW_CONSOLE | CREATE_NEW_PROCESS_GROUP`, and `StartupInfo` has `Cb` and
  `Flags = 0` (no `STARTF_USESTDHANDLES`) — the console subsystem initializes stdin/stdout/stderr with the
  handles of the new console, so the TUI starts interactively. On success `pi.Process`/`pi.Thread` are
  closed (previously the background `cmd.Wait` held the handle); `selfupdate.ProcessAlive(pid)` and
  `KillPID(pid)` keep working with that PID.
- **Unix**: `spawn_other.go` behavior is unchanged (detached session, stdio = NUL): a new terminal window
  cannot be created without a terminal emulator, so an interactive trial run on Unix goes through the TUI
  trial restart (`/evolution`) or `bin/ares-trial tui` in your own terminal. The limitation is documented in
  the code comment and in `docs/ru|en/evolution.md`, `docs/ru|en/cli-rpc.md`.
- **Tests**: new `internal/trial/spawn_windows_test.go` (`//go:build windows`):
  `TestSpawnDetachedProcessNewConsole` (the helper process is the test binary itself with
  `-test.run=^TestTrialSpawnHelperProcess$`, it checks `syscall.GetConsoleMode` for stdin and stdout and
  writes the result to a file), `TestSpawnDetachedProcessMissingBinary` (nonexistent path → error) and
  `TestBuildCommandLine`. Verified that the test catches the regression: with the old `os/exec` version it
  fails with `stdin/stdout дочернего процесса не консольные`.
- **Docs**: `docs/ru/evolution.md`, `docs/en/evolution.md`, `docs/ru/cli-rpc.md`, `docs/en/cli-rpc.md`,
  `changelog.md`.

---

## 2026-12-29 — Нормализация имён Windows в path-guard'ах (`.git `, `.git.`, 8.3 short names)
## 2026-12-29 — Windows name normalization in path guards (`.git `, `.git.`, 8.3 short names)

### Русский
- **Дефект безопасности**: guard'ы записи обходились написанием имён, которое Win32 нормализует при
  открытии файла. `resolvePathLinks` (`internal/tools/builtin/self.go`) раскрывал только reparse points
  (`os.Readlink`) и сравнивал компоненты пути буквально, поэтому `.git./config` (Win32 отбрасывает
  хвостовую точку) и `NODE_M~1/x.js` (8.3 short name для `node_modules`) проходили проверки
  `IsWriteForbidden` / `isWorkspaceWriteForbidden` / `IsInsideDir`: `self_write`, `edit` и `workspace_write`
  писали в `.git`, `node_modules`, `data/` и в фактические `dataDir`/`knowledgeDir` — вопреки инварианту
  «Path guards can't be disabled». Подтверждено тестом на реальной Windows-машине (до фикса создавались
  файлы в `.git`/`node_modules`/`data`, перезаписывался `.git/config`).
- **Фикс**: в `resolvePathLinks` для каждого компонента (после проверки `os.Readlink`, только при
  `runtime.GOOS == "windows"`) новый помощник `normalizeWindowsComponent` снимает хвостовые пробелы и точки
  (`strings.TrimRight(part, " .")`: `.git ` / `.git.` → `.git`) и для существующего компонента берёт
  канонический путь через `fsutil.CanonicalPath` (`GetLongPathNameW` раскрывает 8.3 short names). Теперь
  `Real`/`RealRel` — фактически открываемый путь, поэтому guard'ы, проверка `dataDir`/`knowledgeDir` и откат
  (`internal/app/revert.go`) отклоняют такие написания. Поведение вне Windows не менялось, рекурсия по
  symlink-целям сохранена. Примечание: на проверенной Windows-сборке хвостовой пробел в промежуточном
  компоненте (`…\.git \config`) Win32 не разрешает (`ERROR_PATH_NOT_FOUND`), а хвостовая точка разрешается;
  теперь оба написания отклоняет сам guard, а не ОС.
- **Тесты**: новый `internal/tools/builtin/self_guard_windows_test.go` (`//go:build windows`):
  `TestSelfWriteGuardsWin32PathNormalization` (запрет `.git /newfile`, `.git./newfile`, `.GIT ./newfile`,
  `.git /hooks/pre-commit`, `node_modules /a.js`, `node_modules./a.js`, `data /x.txt`, `data./x.txt`,
  `store /x.txt`, `store./nested/new.txt`, `kb /note.md` + проверка, что файлы не созданы; запрет `edit`
  для `.git /config` без изменения содержимого; разрешённые `src/a.txt`, `data2/x.txt`, `.gitignore`,
  `.github/workflows/ci.yml`, `my notes/file name.txt`, `node_modules_backup/x.txt`),
  `TestWorkspaceWriteGuardWin32PathNormalization` (`workspace_write` с `.git /config`, `.git./config`,
  `.git /hooks/x`, `store /x.txt`, `store./x.txt`, `kb /note.md`) и `TestSelfWriteGuardShortNames` (8.3
  short name `NODE_M~1/x.js`; если 8.3 имена отключены — `t.Skip`). До фикса эти тесты падали: файлы
  реально создавались в защищённых каталогах.
- **Документация**: `docs/en/architecture.md`, `docs/en/agent.md`, `AGENTS.md` (нормализация имён Windows в
  path guards), `changelog.md`.

### English
- **Security defect**: write guards were bypassed by spelling names the way Win32 normalizes them when
  opening a file. `resolvePathLinks` (`internal/tools/builtin/self.go`) only expanded reparse points
  (`os.Readlink`) and compared path components literally, so `.git./config` (Win32 strips the trailing dot)
  and `NODE_M~1/x.js` (8.3 short name of `node_modules`) passed `IsWriteForbidden` /
  `isWorkspaceWriteForbidden` / `IsInsideDir`: `self_write`, `edit` and `workspace_write` wrote into `.git`,
  `node_modules`, `data/` and the actual `dataDir`/`knowledgeDir`, violating the "path guards can't be
  disabled" invariant. Confirmed by a test on a real Windows machine (before the fix files were created in
  `.git`/`node_modules`/`data` and `.git/config` was overwritten).
- **Fix**: in `resolvePathLinks`, for every component (after the `os.Readlink` check and only when
  `runtime.GOOS == "windows"`), the new `normalizeWindowsComponent` helper strips trailing spaces and dots
  (`strings.TrimRight(part, " .")`: `.git ` / `.git.` → `.git`) and, for an existing component, takes the
  canonical path via `fsutil.CanonicalPath` (`GetLongPathNameW` expands 8.3 short names). `Real`/`RealRel` are
  now the path that is actually opened, so the guards, the `dataDir`/`knowledgeDir` check and revert
  (`internal/app/revert.go`) reject those spellings. Non-Windows behavior is unchanged and recursion through
  symlink targets is preserved. Note: on the tested Windows build a trailing space in an intermediate
  component (`…\.git \config`) is not resolved by Win32 (`ERROR_PATH_NOT_FOUND`) while a trailing dot is;
  now the guard itself rejects both spellings instead of the OS.
- **Tests**: new `internal/tools/builtin/self_guard_windows_test.go` (`//go:build windows`):
  `TestSelfWriteGuardsWin32PathNormalization` (rejects `.git /newfile`, `.git./newfile`, `.GIT ./newfile`,
  `.git /hooks/pre-commit`, `node_modules /a.js`, `node_modules./a.js`, `data /x.txt`, `data./x.txt`,
  `store /x.txt`, `store./nested/new.txt`, `kb /note.md` and asserts no file was created; rejects `edit` on
  `.git /config` and keeps its content; allows `src/a.txt`, `data2/x.txt`, `.gitignore`,
  `.github/workflows/ci.yml`, `my notes/file name.txt`, `node_modules_backup/x.txt`),
  `TestWorkspaceWriteGuardWin32PathNormalization` (`workspace_write` with `.git /config`, `.git./config`,
  `.git /hooks/x`, `store /x.txt`, `store./x.txt`, `kb /note.md`) and `TestSelfWriteGuardShortNames` (8.3
  short name `NODE_M~1/x.js`; `t.Skip` when 8.3 names are disabled). Before the fix these tests failed: files
  were really created inside protected directories.
- **Docs**: `docs/en/architecture.md`, `docs/en/agent.md`, `AGENTS.md` (Windows name normalization in path
  guards), `changelog.md`.

---

## 2026-12-29 — Изоляция тестов от окружения процесса (ARES_LANG, ui_hidden_models)
## 2026-12-29 — Test isolation from the process environment (ARES_LANG, ui_hidden_models)

### Русский
- **Дефект**: `go test ./...` зависел от окружения процесса. ARES экспортирует настройки пользователя
  в окружение процесса (`os.Setenv`), поэтому при сохранённом `ARES_LANG=ru` в `~/.ares/ares.db`
  тесты, ожидающие английские тексты по умолчанию (сообщения тулов, ошибки storage/sdk/setup, вывод
  `setup-go`, мастер настройки), падали — а вместе с ними `self_merge` и `trial.Accept`, которые
  запускают `go build/vet/test` с `os.Environ()`. Второй источник — унаследованная внешняя переменная
  `ui_hidden_models`: `TestRuntimeHiddenModelsPersistAcrossRestart` проверяет, что ARES не пишет её в
  env (`os.LookupEnv`), и падал при наличии такой переменной в окружении машины.
- **Фикс (только тесты, production-код не менялся)**: в каждом тесте, проверяющем английские тексты,
  язык зафиксирован явно — `t.Setenv("ARES_LANG", "en")` в начале теста (тесты, проверяющие обе локали,
  после проверки `ru` по-прежнему возвращают `""` → en): `internal/app/explore_guard_test.go`
  (`TestExploreExpandedToolsStillDeniedMutatingActions`), `internal/app/provider_models_refresh_test.go`
  (`TestFetchProviderModelsFiltersAndErrors`), `internal/cli/stage2_test.go`
  (`TestSetupGoInstallWithFakeServer`), `internal/sdk/sdk_test.go` (`TestExtractRejectsGoParentTraversal`,
  `TestExtractSizeLimitZipAndTar`, `TestInstallExplicitVersion`, `TestInstallWrongSHA256`,
  `TestExtractZipSlipAndTarSlip`), `internal/setup/setup_test.go`
  (`TestWizardInteractiveAnthropicEnglishDefault`, `TestWizardInteractiveOpenAIDefaultsNoKey`,
  `TestRunValidationErrors`, `TestInvalidLangFlagAndUnknownEnvFallback`),
  `internal/storage/projects_manage_test.go` (`TestRemoveProjectInUseGuard`),
  `internal/storage/workspaces_test.go` (`TestWorkspaceRenameArchiveAndSessionLinks`),
  `internal/tools/builtin/projects_test.go` (`TestProjectsAndTaskTools`,
  `TestArchivedProjectsMarkersAndTaskLinks`). Ожидаемые строки и проверки не ослаблены.
- **ui_hidden_models**: в `internal/app/provider_admin_test.go`
  (`TestRuntimeHiddenModelsPersistAcrossRestart`) внешняя переменная изолируется:
  `t.Setenv("ui_hidden_models", "")` (сохраняет исходное значение для восстановления) +
  `os.Unsetenv("ui_hidden_models")`; ассерт `os.LookupEnv` после `SetProviderModelsHidden` оставлен.
- **Проверка**: полный `go test ./... -count=1` зелёный и в текущем окружении (с `ARES_LANG=ru` и
  `ui_hidden_models`), и с очищенными `ARES_LANG`/`ui_hidden_models` (поведение по умолчанию `en`
  сохранено). Тесты не параллельные — `t.Setenv` допустим.

### English
- **Defect**: `go test ./...` depended on the process environment. ARES exports user settings into the
  process environment (`os.Setenv`), so with `ARES_LANG=ru` stored in `~/.ares/ares.db` the tests that
  expect the default English texts (tool messages, storage/sdk/setup errors, `setup-go` output, the setup
  wizard) failed — and so did `self_merge` and `trial.Accept`, which run `go build/vet/test` with
  `os.Environ()`. A second source was the inherited ambient `ui_hidden_models` variable:
  `TestRuntimeHiddenModelsPersistAcrossRestart` asserts ARES never stores it in env (`os.LookupEnv`) and
  failed whenever the machine environment already had it.
- **Fix (tests only, no production code changes)**: every test that checks English texts now pins the
  language explicitly with `t.Setenv("ARES_LANG", "en")` at the start of the test (tests that check both
  locales still reset it to `""` → en after the `ru` check): `internal/app/explore_guard_test.go`
  (`TestExploreExpandedToolsStillDeniedMutatingActions`), `internal/app/provider_models_refresh_test.go`
  (`TestFetchProviderModelsFiltersAndErrors`), `internal/cli/stage2_test.go`
  (`TestSetupGoInstallWithFakeServer`), `internal/sdk/sdk_test.go` (`TestExtractRejectsGoParentTraversal`,
  `TestExtractSizeLimitZipAndTar`, `TestInstallExplicitVersion`, `TestInstallWrongSHA256`,
  `TestExtractZipSlipAndTarSlip`), `internal/setup/setup_test.go`
  (`TestWizardInteractiveAnthropicEnglishDefault`, `TestWizardInteractiveOpenAIDefaultsNoKey`,
  `TestRunValidationErrors`, `TestInvalidLangFlagAndUnknownEnvFallback`),
  `internal/storage/projects_manage_test.go` (`TestRemoveProjectInUseGuard`),
  `internal/storage/workspaces_test.go` (`TestWorkspaceRenameArchiveAndSessionLinks`),
  `internal/tools/builtin/projects_test.go` (`TestProjectsAndTaskTools`,
  `TestArchivedProjectsMarkersAndTaskLinks`). Expected strings and assertions are not weakened.
- **ui_hidden_models**: `internal/app/provider_admin_test.go`
  (`TestRuntimeHiddenModelsPersistAcrossRestart`) isolates the ambient variable with
  `t.Setenv("ui_hidden_models", "")` (registers restoring the original value) plus
  `os.Unsetenv("ui_hidden_models")`; the `os.LookupEnv` assertion after `SetProviderModelsHidden` is kept.
- **Verification**: full `go test ./... -count=1` is green both in the current environment (with
  `ARES_LANG=ru` and `ui_hidden_models`) and with `ARES_LANG`/`ui_hidden_models` cleared (default `en`
  behaviour preserved). The tests are not parallel, so `t.Setenv` is allowed.

---

## 2026-12-29 — Tagline баннера с полным названием ARES и человекочитаемые имена workspace
## 2026-12-29 — Banner tagline with the full ARES name and human-readable workspace names

### Русский
- **Tagline стартового баннера**: в полноэкранном и построчном TUI вместо «автономный эволюционирующий
  ассистент» печатается полное название программы — «Автономная рекурсивная эволюционирующая система»
  (EN: `Autonomous Recursive Evolving System`); ключ `tui.logo.tagline` в `internal/i18n/catalog.go`,
  обновлены `internal/interfaces/tui/logo_test.go`.
- **Человекочитаемые имена workspace**: имя именованного рабочего пространства больше не slug —
  допускаются буквы любого алфавита (включая заглавные и кириллицу), цифры, пробел, `-`, `_`, `.`;
  первый символ — буква или цифра; длина 1..64 символа (в рунах); `..`, `/`, `\` и управляющие символы
  запрещены. В `AddWorkspace`/`RenameWorkspace` имя нормализуется (пробелы по краям обрезаются, внутренние
  последовательности пробельных символов схлопываются в один пробел), дубликаты отклоняются без учёта
  регистра (`strings.EqualFold`), поиск по имени остаётся точным; переименование меняет только регистр
  без конфликта. Правило для имён проектов не изменилось. Обновлены `internal/storage/workspaces.go`,
  сообщения `storage.workspace.badName` и подсказка `tui.manage.workspace.addNamePrompt`
  (`internal/i18n/catalog.go`), статус в TUI показывает нормализованное имя (`internal/interfaces/tui/manage.go`),
  тесты `internal/storage/workspaces_test.go` (отказы, позитивные кейсы `SAMO-incoming trunk`, `Работа`,
  `  my   ws  ` → `my ws`, `v1.2`, дубликаты без учёта регистра, переименование в `Bad Name` и отказ
  `Bad/Name`).
- **Документация**: `docs/en|ru/tui.md` (правило имён в менеджере «Воркспейсы»), `docs/en|ru/sessions.md`,
  `docs/en/architecture.md`, `changelog.md`.
- **Полировка по ревью**: текст ошибки `storage.workspace.badName` явно упоминает запрет `..`; в
  `docs/en/architecture.md` регэксп имён приведён к фактическому
  `^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,63}$`; добавлены тесты RU-tagline
  (`internal/interfaces/tui/logo_test.go`) и переименования только регистра
  (`internal/storage/workspaces_test.go`).

### English
- **Startup banner tagline**: fullscreen and line TUI print the full program name —
  `Autonomous Recursive Evolving System` (RU: «Автономная рекурсивная эволюционирующая система») instead of
  "autonomous evolving assistant"; key `tui.logo.tagline` in `internal/i18n/catalog.go`, updated
  `internal/interfaces/tui/logo_test.go`.
- **Human-readable workspace names**: a named workspace is no longer a slug — letters of any alphabet
  (including uppercase and Cyrillic), digits, space, `-`, `_`, `.` are allowed; the first character must be
  a letter or digit; length 1..64 runes; `..`, `/`, `\` and control characters are rejected. `AddWorkspace`/
  `RenameWorkspace` normalize the name (trim edges, collapse inner whitespace runs to one space), duplicates
  are rejected case-insensitively (`strings.EqualFold`), name lookups stay exact, and a case-only rename is
  allowed. Project name rules are unchanged. Updated `internal/storage/workspaces.go`, the
  `storage.workspace.badName` message and `tui.manage.workspace.addNamePrompt` hint
  (`internal/i18n/catalog.go`), the TUI status shows the normalized name (`internal/interfaces/tui/manage.go`),
  tests in `internal/storage/workspaces_test.go` (rejections, positive cases `SAMO-incoming trunk`, `Работа`,
  `  my   ws  ` → `my ws`, `v1.2`, case-insensitive duplicates, rename to `Bad Name` and rejection of
  `Bad/Name`).
- **Docs**: `docs/en|ru/tui.md` (name rule in the "Workspaces" manager), `docs/en|ru/sessions.md`,
  `docs/en/architecture.md`, `changelog.md`.
- **Review polish**: the `storage.workspace.badName` message now mentions the `..` ban explicitly;
  `docs/en/architecture.md` shows the actual name regexp `^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,63}$`; added
  tests for the RU tagline (`internal/interfaces/tui/logo_test.go`) and for a case-only rename
  (`internal/storage/workspaces_test.go`).

---

## 2026-12-29 — Обновление моделей провайдера, импорт сессий Pi и OpenCode, примеры внешнего редактора
## 2026-12-29 — Provider models refresh, Pi and OpenCode session import, external editor examples

### Русский
- **«Обновить модели провайдера»** (`/settings` → «Провайдеры» → «Модели»): первый пункт экрана видимости
  моделей запрашивает `GET <base>/models` в фоне с ключом своего бакета, фильтрует chat-модели
  (`embedding`/`decision` и дубли исключаются), показывает диалог подтверждения со сводкой
  «найдено / новых / обновлено / отсутствуют» и по согласию сливает результат в `models.json`
  (`Runtime.FetchProviderModels`/`RefreshProviderModels`/`ApplyProviderModelsRefresh`): существующие поля
  моделей (`desc`, `cost`, `thinkingLevelMap`, hidden, ...) сохраняются, обновляются только
  `context`/`maxTokens`, новые модели добавляются, отсутствующие в API и другие провайдеры не удаляются;
  запись атомарная, ошибки маскируются, отказ/ошибка ничего не пишут.
- **Импорт сессий Pi и OpenCode**: `/sessions import <path>` и новая CLI-команда `ares sessions import
  <path>` принимают дополнительно Pi JSONL (файл или каталог `*.jsonl` до глубины 4; дерево по
  `parentId`, v1 линейно; `toolCall` → `ToolCalls`, `toolResult` → роль `tool`), `opencode.db` SQLite
  (схемы v2 и v1, только чтение `mode=ro`+`query_only`, корневые сессии, части `text`/`tool`) и прежний
  ARES JSONL. Новый пакет `internal/sessionimport`; общий путь записи — `storage.ImportSessionData`;
  OpenCode `agent` используется как роль только если это primary-роль ARES. Не переносятся смена модели,
  thinking, usage, изображения и compaction; дочерние сессии OpenCode пропускаются.
- **Документация**: `docs/en|ru/tui.md` — как назначить внешний редактор (`VISUAL`/`EDITOR`, примеры для
  PowerShell/bash, `Ctrl+G`), форматы импорта и обновление моделей; `docs/en|ru/sessions.md`,
  `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.

### English
- **Refresh provider models** (`/settings` → Providers → Models): the first row of the model visibility
  screen fetches `GET <base>/models` in the background with the provider's own key bucket, keeps chat
  models only (`embedding`/`decision` and duplicates filtered out), shows a confirmation summary
  "found / new / updated / missing" and on confirm merges into `models.json` via
  `Runtime.FetchProviderModels`/`RefreshProviderModels`/`ApplyProviderModelsRefresh`: existing model fields
  (`desc`, `cost`, `thinkingLevelMap`, hidden, ...) are preserved, only `context`/`maxTokens` are updated,
  new models are appended, models missing from the API and other providers are never deleted; the write is
  atomic, errors are redacted, decline/error writes nothing.
- **Pi and OpenCode session import**: `/sessions import <path>` and the new CLI command `ares sessions
  import <path>` also accept Pi JSONL (a file or a directory of `*.jsonl` up to depth 4; `parentId` tree,
  v1 linear; `toolCall` → `ToolCalls`, `toolResult` → role `tool`), `opencode.db` SQLite (schemas v2 and
  v1, read-only `mode=ro`+`query_only`, root sessions only, `text`/`tool` parts) and the existing ARES
  JSONL. New package `internal/sessionimport`; the shared write path is `storage.ImportSessionData`;
  OpenCode `agent` becomes the role only when it is a primary ARES role. Model changes, thinking, usage,
  images and compaction are not transferred; OpenCode child sessions are skipped.
- **Docs**: `docs/en|ru/tui.md` — how to configure the external editor (`VISUAL`/`EDITOR`, PowerShell/bash
  examples, `Ctrl+G`), import formats and model refresh; `docs/en|ru/sessions.md`,
  `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.

---

## 2026-12-29 — Контекстная справка F1/Alt+7, ASCII-лого ARES и фоновая проверка обновлений при старте
## 2026-12-29 — F1/Alt+7 context help, ARES ASCII logo and background startup update check

### Русский
- **Контекстная справка по клавишам (`F1` / `Alt+7`)**: открывается в любом окне и в любой момент —
  основной экран (idle и во время хода), любой диалог (select/confirm/input/info/tree и др.) и строка
  поиска `Ctrl+F`; первая строка называет текущий контекст, закрытие (`Esc`/`Enter` или повторный
  `F1`/`Alt+7`) возвращает тот же диалог с сохранёнными фильтром, вводом и выделением. Декодер
  `internal/term` получил `KeyF1` (SS3 `ESC O P`, CSI `11~`, kitty `CSI 57364 u`, xterm
  modifyOtherKeys). Список хоткеев `tui.help.keys` переписан многострочно — одна строка на хоткей; при
  старте показывается подсказка про `F1`/`Alt+7` и `/help`.
- **ASCII-лого ARES при старте**: блочный логотип с tagline и версией в полноэкранном TUI (компактный
  `ARES` на терминале уже 32 колонок) и в построчном режиме; баннер — только UI, в Storage не пишется.
- **Стартовая проверка обновлений в фоне**: полноэкранный TUI открывается и принимает ввод сразу, проверка
  идёт в фоне (таймаут 10 с) и при доступном обновлении показывает диалог «Доступно обновление» с
  предложением обновиться (ждёт закрытия другого диалога или завершения хода); в построчном режиме —
  синхронная проверка с таймаутом 5 с.

### English
- **Context key help (`F1` / `Alt+7`)**: opens in any window at any moment — main screen (idle or during
  a turn), any dialog (select/confirm/input/info/tree etc.) and the `Ctrl+F` search line; the first line
  names the current context, closing (`Esc`/`Enter` or `F1`/`Alt+7` again) restores the exact same dialog
  with its filter, input text and selection. The `internal/term` decoder now understands `KeyF1` (SS3
  `ESC O P`, CSI `11~`, kitty `CSI 57364 u`, xterm modifyOtherKeys). The `tui.help.keys` list is now
  multiline — one hotkey per line; startup shows an `F1`/`Alt+7` and `/help` hint.
- **ARES ASCII logo at startup**: block-letter logo with tagline and version in the fullscreen TUI
  (compact `ARES` on terminals narrower than 32 columns) and in line mode; the banner is UI-only and
  never written to Storage.
- **Background startup update check**: the fullscreen TUI opens and accepts input immediately, the check
  runs in the background (10 s timeout) and offers the available update via the "Update available" confirm
  dialog (waits for another dialog to close or the turn to finish); line mode keeps a synchronous 5 s check.

---

## 2026-12-28 — Лимиты модели `limit.context`/`limit.output`, стабильные диалоги поверх чата, ПКМ больше не отменяет
## 2026-12-28 — Model limits `limit.context`/`limit.output`, stable dialogs over a running chat, right mouse no longer cancels

### Русский
- **Детект лимитов модели (`internal/llm/models.go`)**: разбор списка моделей провайдера теперь читает
  вложенные `limit.context` и `limit.output` (OpenCode Go), а также `max_output_tokens` (DeepSeek),
  `max_completion_tokens`, `output_token_limit` и варианты внутри `top_provider`; окно и лимит вывода
  разрешаются независимо, конфликт одного значения обнуляет только его. Новые публичные API:
  `ModelLimits{ContextWindow, MaxOutput}`, `DetectModelLimits` (один HTTP-запрос, кэш обоих лимитов),
  `CachedModelLimits`, `FetchProviderModels` (список `RemoteModel` для будущего обновления каталога);
  `DetectModelContextWindow`/`CachedModelContextWindow` сохранены как совместимые обёртки, 401/403
  по-прежнему не кэшируются. `limit.context` починил окно OpenCode Go (1 000 000 вместо 128 000).
- **Лимит вывода применяется как `maxTokens`**: при включённом `ARES_MODEL_CONTEXT_DETECT` закэшированный
  `limit.output` провайдера важнее каталога — ставит `MaxTokensLimit` (Anthropic) и клампит
  `OpenAIMaxTokens` (дефолт 16384 и явный `ARES_MAX_TOKENS`); в `Run` детект идёт до `buildLLM`/`llmFor`.
- **Пресеты обновлены**: `opencode-go` — все 34 chat-модели из API (окно, лимит вывода, цена, имя);
  `deepseek-flash` получил 1 048 576 контекста и 393 216 вывода (цена, thinkingLevelMap); из `deepseek`
  удалены устаревшие алиасы `deepseek-chat`/`deepseek-reasoner`; `existingModelAdditions` теперь
  обновляет существующие модели на месте (объединяя явно заданные поля, сохраняя порядок и id), а не
  пропускает дубликаты (`deepseek-flash`, `mistral-large-latest`).
- **Диалоги поверх активного чата больше не «плывут»**: строки, занятые диалогом, стали непрозрачными на
  всю ширину терминала и не зависят от фона, поэтому при неизменном диалоге дифференциальный рендер не
  переотправляет их, даже когда транскрипт/спиннер/статус под ним меняются; при закрытии диалога фон
  восстанавливается. Регрессионный тест с виртуальным экраном (`dialog_stream_test.go`).
- **Правая кнопка мыши больше не отменяет**: ПКМ — no-op и на основном экране (не отменяет ход, не
  сбрасывает подсказки), и в любом диалоге (не закрывает и не передаётся диалогу); Esc/Ctrl+C работают.
- **Мелкие исправления**: `scripts/release.ps1` не падает от stderr git под PowerShell 5.1; граница
  сегмента `/inference/go` в проверке OpenCode Go (`/inference/go-something` не матчится); код возврата
  фонового процесса при `exec.ErrWaitDelay` берётся из `ProcessState`; `initMu` в MCP HTTP отпускается
  до ретрая. Добавлены постоянные CI-тесты гигиены: паритет i18n `en`/`ru` (ключи и `%`-глаголы) и
  размер/якоря `AGENTS.md`.

### English
- **Model limit detection (`internal/llm/models.go`)**: the provider model list parser now reads nested
  `limit.context` and `limit.output` (OpenCode Go), plus `max_output_tokens` (DeepSeek),
  `max_completion_tokens`, `output_token_limit` and the `top_provider` variants; the context window and
  the output limit resolve independently, a conflict for one value zeroes only that value. New public API:
  `ModelLimits{ContextWindow, MaxOutput}`, `DetectModelLimits` (one HTTP request, caches both limits),
  `CachedModelLimits`, `FetchProviderModels` (`RemoteModel` list for the future catalog refresh);
  `DetectModelContextWindow`/`CachedModelContextWindow` stay as compatible wrappers, 401/403 are still not
  cached. `limit.context` fixed the OpenCode Go window (1,000,000 instead of 128,000).
- **The output limit is applied as `maxTokens`**: with `ARES_MODEL_CONTEXT_DETECT` on, the cached provider
  `limit.output` wins over the catalog — it sets `MaxTokensLimit` (Anthropic) and clamps `OpenAIMaxTokens`
  (default 16384 and explicit `ARES_MAX_TOKENS`); in `Run` detection now happens before `buildLLM`/`llmFor`.
- **Presets updated**: `opencode-go` — all 34 chat models from the API (context, output limit, cost,
  name); `deepseek-flash` got 1,048,576 context and 393,216 output (cost, thinkingLevelMap); obsolete
  aliases `deepseek-chat`/`deepseek-reasoner` were removed from `deepseek`; `existingModelAdditions` now
  merges into existing models in place (explicitly set fields only, order and id preserved) instead of
  skipping duplicates (`deepseek-flash`, `mistral-large-latest`).
- **Dialogs over a running chat no longer drift**: rows covered by a dialog are opaque across the whole
  terminal width and independent of the background, so while the dialog itself is unchanged the
  differential renderer does not re-send them even when the transcript/spinner/status underneath changes;
  closing the dialog restores the background. Regression test with a virtual screen (`dialog_stream_test.go`).
- **The right mouse button no longer cancels**: right click is a no-op on the main screen (no turn cancel,
  no popup dismiss) and in every dialog (no close/cancel, not passed to dialogs); Esc/Ctrl+C still work.
- **Small fixes**: `scripts/release.ps1` no longer dies on git stderr under PowerShell 5.1;
  `/inference/go` segment boundary in the OpenCode Go check (`/inference/go-something` no longer matches);
  background process exit code on `exec.ErrWaitDelay` comes from `ProcessState`; MCP HTTP releases `initMu`
  before the retry. Permanent CI hygiene tests added: i18n `en`/`ru` parity (keys and `%` verbs) and
  `AGENTS.md` size/anchors.

---

## 2026-12-28 — Меню провайдеров в /settings, настройка агентов и исправление проверки ключей OpenCode Go
## 2026-12-28 — Providers menu in /settings, Agents settings and OpenCode Go key checks

### Русский
- **Меню `/settings` упрощено**: вместо отдельных пунктов `Login`, `Providers`, `Model`, `Thinking`,
  `Base URL`, `API keys`, `Logout` оставлен один пункт **`Providers`** с тремя действиями — **`Connect`**
  (подключение провайдера с проверкой ключа в фоне **до** сохранения и импортом `opencode.json`), **`List`**
  (только подключённые провайдеры с действиями смены/выбора ключа, проверки, использования модели в сессии
  и отключения) и **`Models`** (включение/скрытие моделей только подключённых провайдеров). При ошибке
  проверки ключ, настройки и сессия не меняются, причина показывается с маскированием секретов, открывается
  повторный ввод ключа; отмена проверки отменяет запрос и игнорирует поздний ответ. В `/settings` добавлен
  пункт **`Agents`** — настройка модели и reasoning effort агентов (`agents.json`) с возвратом обратно в
  `/settings`. Модель и усилие текущей сессии по-прежнему выбираются командами `/model` и `/thinking` —
  встроенных слэш-команд по-прежнему 14. Подсказки перенесённых команд `/login` и `/logout` ведут в новые
  разделы: `/settings (Providers -> Connect)` и `/settings (Providers -> List)`.
- **Исправлена проверка API-ключей (`ProbeProvider` и проверки `self_config`)**: проба теперь отправляет
  заголовок `x-opencode-session`, который требует OpenCode Go, поэтому тест больше не падает с
  `400 MissingSessionID` до проверки ключа. Для OpenCode Go добавлена предварительная бесплатная проверка
  `GET /inference/go/v1/usage`, которая до тратящего токены запроса точно различает
  недействительный/истёкший/отозванный ключ (`401`) и отсутствие активной подписки Go (`403`), с понятной
  локализованной подсказкой, где выпустить персональный ключ (`oc_sk_...`, Console → API keys, Expiration:
  Never, Models only). Добавлен `ProbeProviderWithKey` (кандидатный ключ проверяется без чтения и записи
  БД) и `ProbeProviderWithKeyAt` (проба на введённом Base URL).
- **Исправлен текст ошибки `401/403`**: убрана жёстко зашитая русская подсказка «проверьте ключ
  `AI_API_KEY`» — теперь сообщение локализовано (`en`/`ru`) и указывает и на меню `Providers`, и на env
  ключи (`AI_API_KEY`, env провайдера), упоминая возможность истечения или отзыва ключа.

### English
- **Simplified `/settings` menu**: instead of separate `Login`, `Providers`, `Model`, `Thinking`,
  `Base URL`, `API keys`, `Logout` items there is one **`Providers`** item with three actions — **`Connect`**
  (connect to a provider with a background key probe **before** saving, plus `opencode.json` import),
  **`List`** (connected providers only: change/choose key, probe, use a model in the session, disconnect) and
  **`Models`** (enable/hide models of connected providers only). A failed probe changes no key, settings or
  session, shows the masked reason and reopens the key input; cancelling a probe aborts the request and
  ignores a late result. `/settings` gains an **`Agents`** item — per-agent model and reasoning effort
  settings (`agents.json`) returning to `/settings`. The current session's model and effort are still chosen
  with `/model` and `/thinking` — still 14 built-in slash commands. Moved `/login` and `/logout` hints point
  to the new sections: `/settings (Providers -> Connect)` and `/settings (Providers -> List)`.
- **Fixed API key probes (`ProbeProvider` and `self_config` checks)**: probes now send the
  `x-opencode-session` header required by OpenCode Go, so the check no longer fails with
  `400 MissingSessionID` before checking the key. For OpenCode Go a free `GET /inference/go/v1/usage`
  pre-check now distinguishes an invalid/expired/revoked key (`401`) from a missing Go subscription (`403`)
  before any token-spending request, with a localized hint where to create a Personal API key
  (`oc_sk_...`, Console → API keys, Expiration: Never, Models only). Added `ProbeProviderWithKey` (probes a
  candidate key without reading or writing the DB) and `ProbeProviderWithKeyAt` (probes the entered Base URL).
- **Fixed the `401/403` error text**: the hardcoded Russian «проверьте ключ `AI_API_KEY`» hint is gone — the
  message is now localized (`en`/`ru`) and points to the `Providers` menu, provider env and `AI_API_KEY`,
  mentioning that the key may be expired or revoked.

---

## 2026-12-28 — Удалённые MCP-серверы по streamable HTTP (JSON и SSE)
## 2026-12-28 — Remote MCP servers over streamable HTTP (JSON and SSE)

### Русский
- **Streamable HTTP транспорт для MCP (`internal/mcp/http.go`, `config.go`, `mcp.go`, `client.go`)**: в
  `<каталог настроек>/mcp.json` у сервера появились `type` (`stdio`/`http`/`streamable-http`, регистр не
  важен; пусто — авто по `url`), `url` (абсолютный `http`/`https` с хостом) и `headers` (только HTTP,
  подстановка `${ENV}`/`$ENV` через `os.Expand` из окружения при каждом запросе). Прежний stdio не
  изменился (`command`/`args`/`env`/`cwd`; `timeout` 1..600 с общий для обоих транспортов). Схема
  проверяется в `LoadConfig`: `command`+`url` вместе, неизвестный `type`, `type: "stdio"` с `url`, `url`
  не `http`/`https` или без хоста — ошибка конфигурации; сырой `url`/ошибка `url.Parse` в текст ошибки не
  попадают. `Manager` держит `entries []mcpConn` (`CallTool`/`Close`), `connectServer` выбирает транспорт,
  `convertTool`/`listAllTools` (пагинация `nextCursor` + защита от цикла)/`parseCallToolResult` общие для
  stdio и HTTP; имя `mcp_<server>_<tool>`, семантика `isError`/`(no output)`/`Redact`+`Truncate(16000)` и
  доступность ролям не изменились.
- **Протокол streamable HTTP (ревизия MCP `2025-03-26`)**: один `POST` на JSON-RPC сообщение (один объект,
  без батчей) с `Content-Type: application/json` и `Accept: application/json, text/event-stream`;
  рукопожатие `initialize` (без `Mcp-Session-Id`) → сохранение заголовка `Mcp-Session-Id` →
  `notifications/initialized` без `id` (2xx, тело не парсится) → `tools/list` по всем страницам
  `nextCursor` (общий лимит 20 с). Ответы `application/json` или SSE `text/event-stream`:
  комментарии/`event:`/`id:`/`retry:` игнорируются, строки `data:` склеиваются через `\n` (многострочный
  `data:` поддерживается), не-JSON кадры, уведомления и серверные запросы (`method` непустой — в HTTP они
  игнорируются, в stdio по-прежнему `-32601`) и кадры с чужим `id` пропускаются; на своём `id` результат
  (или JSON-RPC ошибка `mcp <сервер>: <сообщение>`) возвращается сразу, не дожидаясь закрытия потока
  сервером; общий предел тела/потока 32 MiB.
- **Сессии и повторная инициализация**: `Mcp-Session-Id` передаётся во всех последующих запросах. HTTP 404
  при активной сессии считается истечением: один вызов под `initMu` заново выполняет `initialize` +
  `notifications/initialized` и повторяет исходный запрос не более одного раза (через `sessionGen`; 8
  одновременных вызовов дают ровно один лишний `initialize` — шторма реинитов нет; постоянный 404 — не
  более 2 запросов `tools/call`, без циклов). 404 при пустой сессии (бес-сессионный сервер/неверный путь)
  реинита не запускает. Бес-сессионные HTTP-серверы поддерживаются.
- **Безопасность и сетевое поведение HTTP**: заголовки `headers` раскрываются из окружения на каждый запрос;
  значения упомянутых env-переменных, секретных по имени заголовков (`auth`/`key`/`token`/`secret`/
  `password`/`cookie`) и токены после `Bearer `/`Basic ` регистрируются через `security.RegisterSecret` и
  маскируются `Redact` в ошибках и стартовых предупреждениях. Протокольные заголовки (`Content-Type`,
  `Accept`, `User-Agent`, `Mcp-Session-Id`) выставляются после пользовательских и переопределяют их. Текст
  не-2xx ошибки: тело читается до 64 KiB, сначала `Redact`/`MaskURLs` по всему буферу, затем `CutRunes(500)`;
  URL в ошибках — `security.MaskURLSecrets` (userinfo и секретные query-параметры скрыты); сетевые
  `*url.Error` разворачиваются до внутренней ошибки без сырого URL; редиректы разрешены только на тот же
  origin (тот же scheme+host с портом, ≤10) и отклоняются в `CheckRedirect` до отправки запроса на чужой
  хост (ошибка не содержит `Location`); same-origin `307`/`308` повторяют POST с телом (через `GetBody`).
  `Close` идемпотентен, отменяет активные запросы/чтение SSE через `lifeCtx`+`context.AfterFunc` и закрывает
  idle-соединения (`CloseIdleConnections`); после `Close` вызовы сразу дают `client closed`. Таймаут вызова
  общий (`timeout`, включая зависший SSE-поток) — `mcp <сервер>: timeout calling <tool>`.
- **Модель ошибок и совместимость**: ошибка схемы `mcp.json` по-прежнему даёт локализованное предупреждение
  «Ошибка конфигурации MCP / MCP config error» и `rt.MCP == nil` (все MCP отключены); сбой отдельного
  сервера (stdio или HTTP: недоступный хост, HTTP 401/403/404/500 на старте, ошибка `initialize`/`tools/list`)
  даёт только предупреждение о нём (`MCP: mcp <сервер>: …`, без секретов), остальные серверы подключаются.
  `Runtime.Close` закрывает и stdio, и HTTP клиентов; `ares eval` (`DisableMCP`) не запускает и не опрашивает
  ни stdio-, ни HTTP-серверы. Новых env-переменных, зависимостей и изменений `.env.example` нет;
  `docs/*/mcp.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md` обновлены;
  новые тесты — `internal/mcp/http_test.go` и `internal/app/mcp_http_test.go` (офлайн `httptest` loopback).

### English
- **Streamable HTTP transport for MCP (`internal/mcp/http.go`, `config.go`, `mcp.go`, `client.go`)**: a
  server entry in `<settings dir>/mcp.json` now accepts `type` (`stdio`/`http`/`streamable-http`,
  case-insensitive; omitted — auto by `url`), `url` (absolute `http`/`https` with a host) and `headers`
  (HTTP only; `${ENV}`/`$ENV` expanded via `os.Expand` from the environment on every request). The existing
  stdio behaviour is unchanged (`command`/`args`/`env`/`cwd`; `timeout` 1..600 s shared by both transports).
  `LoadConfig` validates the schema: `command`+`url` together, an unknown `type`, `type: "stdio"` with `url`,
  or a `url` that is not `http`/`https` with a host is a configuration error; the raw `url`/`url.Parse` error
  never appears in error text. `Manager` holds `entries []mcpConn` (`CallTool`/`Close`), `connectServer`
  picks the transport, and `convertTool`/`listAllTools` (`nextCursor` pagination + cursor-loop guard)/
  `parseCallToolResult` are shared by stdio and HTTP; the `mcp_<server>_<tool>` naming, `isError`/`(no output)`
  semantics, `Redact`+`Truncate(16000)` and role visibility are unchanged.
- **Streamable HTTP protocol (MCP revision `2025-03-26`)**: one `POST` per JSON-RPC message (a single
  object, no batches) with `Content-Type: application/json` and `Accept: application/json, text/event-stream`;
  handshake `initialize` (no `Mcp-Session-Id`) → save the `Mcp-Session-Id` response header →
  `notifications/initialized` without `id` (2xx, body not parsed) → `tools/list` over all `nextCursor` pages
  (20 s shared limit). Responses are `application/json` or an SSE `text/event-stream`: comments /
  `event:`/`id:`/`retry:` are ignored, `data:` lines are joined with `\n` (multi-line `data:` supported),
  non-JSON frames, notifications and server requests (non-empty `method` — ignored over HTTP, still `-32601`
  on stdio) and frames with a foreign `id` are skipped; on the matching `id` the result (or the JSON-RPC
  error `mcp <server>: <message>`) is returned immediately without waiting for the server to close the
  stream; the total body/stream cap is 32 MiB.
- **Sessions and re-initialization**: `Mcp-Session-Id` is sent on all subsequent requests. HTTP 404 with an
  active session is treated as expiry: one caller under `initMu` re-runs `initialize` +
  `notifications/initialized` and retries the original request at most once (coordinated by `sessionGen`;
  8 simultaneous calls produce exactly one extra `initialize` — no re-init storm; a persistent 404 gives at
  most 2 `tools/call` requests, no loops). A 404 with an empty session (session-less server or a wrong path)
  does not trigger re-initialization. Session-less HTTP servers are supported.
- **HTTP security and network behaviour**: `headers` are expanded from the environment on every request;
  values of the mentioned env variables, secret-named headers (`auth`/`key`/`token`/`secret`/`password`/
  `cookie`) and tokens after `Bearer `/`Basic ` prefixes are registered via `security.RegisterSecret` and
  masked by `Redact` in errors and startup warnings. Protocol headers (`Content-Type`, `Accept`,
  `User-Agent`, `Mcp-Session-Id`) are set after user headers and override them. Non-2xx error text: up to
  64 KiB of the body is read, the whole buffer is redacted/masked first and then cut with `CutRunes(500)`;
  URLs in errors use `security.MaskURLSecrets` (userinfo and secret query parameters hidden); network
  `*url.Error`s are unwrapped to the inner error without the raw URL; redirects are allowed only to the
  same origin (same scheme+host incl. port, ≤10) and are rejected in `CheckRedirect` before any request is
  sent to another host (the error contains no `Location`); same-origin `307`/`308` replay the POST body
  (via `GetBody`). `Close` is idempotent, cancels active requests/SSE reads via `lifeCtx` +
  `context.AfterFunc` and drops idle connections (`CloseIdleConnections`); after `Close` calls immediately
  return `client closed`. The per-call timeout is shared (`timeout`, including a hanging SSE stream) —
  `mcp <server>: timeout calling <tool>`.
- **Error model and compatibility**: an `mcp.json` schema error still yields the localized
  `MCP config error` / «Ошибка конфигурации MCP» warning and `rt.MCP == nil` (all MCP disabled); a failure of
  one server (stdio or HTTP: unreachable host, HTTP 401/403/404/500 at startup, `initialize`/`tools/list`
  error) produces only a warning about that server (`MCP: mcp <server>: …`, no secrets) while the others
  connect. `Runtime.Close` closes stdio and HTTP clients; `ares eval` (`DisableMCP`) starts and contacts
  neither stdio nor HTTP servers. No new env variables, dependencies or `.env.example` changes;
  `docs/*/mcp.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md` updated; new
  tests — `internal/mcp/http_test.go` and `internal/app/mcp_http_test.go` (offline `httptest` loopback).

---

## 2026-12-28 — Поиск по транскрипту TUI (Ctrl+F) и фоновые процессы shell_exec + shell_process
## 2026-12-28 — TUI transcript search (Ctrl+F) and background shell_exec + shell_process

### Русский
- **Поиск по транскрипту в полноэкранном TUI (`Ctrl+F`)**: на главном экране вне диалогов (в простое, во
  время идущего хода и при ожидании ответа `ask_user`) открывается строка поиска в нижней строке футера
  вместо подсказки футера; геометрия кадра не меняется. В открытых диалогах `Ctrl+F` работает по-прежнему
  (свой поиск/фильтр `selectDialog`, переключение области в переключателе сессий `Alt+S`). Поиск
  регистронезависимый (подстрока `strings.ToLower`, RU/EN) по очищенным от ANSI/SGR строкам транскрипта;
  счётчик `(k/N)` (`(0/0)` при пустом запросе/без совпадений), изменение запроса сразу переходит к первому
  совпадению сверху и центрирует его в окне (`a.scroll`), новые блоки хода обновляют совпадения без сброса
  позиции. В строке поиска: печать и вставка (очищается до одной строки) дописывают запрос, `Backspace`
  удаляет последнюю руну, `Ctrl+U` очищает запрос; `Enter`/`Ctrl+F`/`Down` — следующее совпадение,
  `Shift+Enter`/`Up` — предыдущее (циклически, строка поиска остаётся открытой); `Esc`, `Ctrl+C`, `Ctrl+D`
  только закрывают поиск — не отменяют идущий ход и не завершают АРЭС. Введённые буквы не попадают в
  редактор сообщения (черновик сохраняется); при переключении сессии поиск сбрасывается. Новой слэш-команды
  нет — встроенных команд по-прежнему 14; `Ctrl+F` — горячая клавиша. Подробнее: `docs/*/tui.md`,
  «Поиск по транскрипту».
- **Фоновый запуск команд (`shell_exec` с `background: true`) и инструмент `shell_process`**: `background`
  проходит те же проверки `command`/`cwd` (общий `resolveShellCwd`), что обычный режим, использует тот же
  `shellCommandArgs`, игнорирует `timeout_ms`, возвращает `background process started (id: <hex>)` и не
  привязан к контексту хода (`exec.Command`, а не `exec.CommandContext`: отмена хода процесс не убивает;
  уже отменённый контекст на входе не запускает процесс). `shell_process({id, action?})`: `output` (по
  умолчанию) возвращает `status: running` или `status: exited (exit code: N)` и хвост общего
  stdout+stderr-лога (секреты маскируются `Redact`/`MaskURLs` до усечения, вывод ограничен); чтение
  работающего или упавшего процесса — успешный результат; `stop` останавливает дерево/группу процессов
  (`killProcessTree`) и идемпотентен для завершённого. Ошибки инструмента — только пустой/неизвестный `id`,
  неизвестный `action` или недоступный менеджер. Общий `BgManager` на `Runtime`
  (`ToolContext.BgShells`/`tools.BgShellRunner`): общий кольцевой буфер 4 MiB, один `cmd.Wait()`, лимит 16
  одновременно работающих процессов, ≤128 хранимых записей, `CloseAll` идемпотентен и вызывается из
  `Runtime.Close` (штатный выход любого интерфейса останавливает все фоновые процессы; при аварийном
  `SIGKILL` самого АРЭС дети могут пережить его). `shell_process` доступен ролям с `shell_exec`
  (`readTools`/`BuiltinToolNames`), но не `explore`; в `ares eval` исключён вместе с `shell_exec`
  (`evalExcludedToolNames`, 7 имён). Новых env-переменных нет. Подробнее: `docs/en/agent.md`,
  `docs/*/config.md`, `docs/en/testing.md`.

### English
- **Fullscreen TUI transcript search (`Ctrl+F`)**: on the main screen outside dialogs (idle, during a running
  turn and while an `ask_user` answer is pending) a search line opens in the footer's bottom line instead of
  the footer hint; the frame geometry does not change. In open dialogs `Ctrl+F` keeps its old meaning (the
  `selectDialog` search/filter, the `Alt+S` session switcher scope toggle). The search is case-insensitive
  (`strings.ToLower` substring, RU/EN) over ANSI/SGR-stripped transcript lines; the `(k/N)` counter (`(0/0)`
  for an empty query/no matches), editing the query jumps to the first match from the top and centres it in
  the visible window (`a.scroll`), new turn blocks update matches without resetting the user's position.
  In the search line: printable characters and paste (cleaned to one line) append to the query, `Backspace`
  deletes the last rune, `Ctrl+U` clears it; `Enter`/`Ctrl+F`/`Down` go to the next match,
  `Shift+Enter`/`Up` to the previous one (cyclically, the search line stays open); `Esc`, `Ctrl+C`, `Ctrl+D`
  only close the search — they never cancel the running turn and never quit ARES. Typed letters never reach
  the message editor (the draft is kept); switching sessions resets the search. There is no new slash
  command — still 14 built-in commands; `Ctrl+F` is a hotkey. Details: `docs/*/tui.md`, "Transcript search".
- **Background commands (`shell_exec` with `background: true`) and the `shell_process` tool**: `background`
  goes through the same `command`/`cwd` guards (shared `resolveShellCwd`) and the same `shellCommandArgs`
  shell as the normal mode, ignores `timeout_ms`, returns `background process started (id: <hex>)` and is not
  bound to the turn context (`exec.Command`, not `exec.CommandContext`: cancelling the turn does not kill
  it; an already cancelled context on entry starts nothing). `shell_process({id, action?})`: `output`
  (default) returns `status: running` or `status: exited (exit code: N)` plus the recent combined
  stdout+stderr log tail (secrets masked with `Redact`/`MaskURLs` before truncation, output capped) — reading
  a running or failed process is a successful result; `stop` kills the process tree/group (`killProcessTree`)
  and is idempotent for a finished process. Tool errors are returned only for an empty/unknown `id`, an
  unknown `action` or an unavailable manager. One `BgManager` per `Runtime` (`ToolContext.BgShells` /
  `tools.BgShellRunner`): a shared 4 MiB ring buffer, one `cmd.Wait()`, at most 16 simultaneously running
  processes, ≤128 retained records, an idempotent `CloseAll` called from `Runtime.Close` (a normal exit of
  any interface stops all background processes; if the ARES process itself is `SIGKILL`ed, its children may
  survive). `shell_process` is available to roles with `shell_exec` (`readTools`/`BuiltinToolNames`) but not
  to `explore`; it is excluded from `ares eval` together with `shell_exec` (`evalExcludedToolNames`, 7 names).
  No new env variables. Details: `docs/en/agent.md`, `docs/*/config.md`, `docs/en/testing.md`.

---

## 2026-12-28 — Бюджет стоимости хода, стабильный префикс системного промпта под prompt cache и авто-память знаний
## 2026-12-28 — Per-turn cost budget, stable system prompt prefix for prompt caching, and knowledge auto-memory

### Русский
- **Бюджет стоимости хода (`max_cost_usd` / `ARES_MAX_COST_USD` → `StopBudget`)**: `RoleConfig.MaxCostUSD`
  (`agents.json` `max_cost_usd`, строгий JSON, число `>= 0`, дефолт `0` = без лимита; отрицательное/NaN/Inf —
  локализованная ошибка `roles.error.maxCostUSD`; поле сохраняется при правке модели через
  `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent`, та же схема в `Load` и `ValidateAgentsContent`) или
  глобальный `ARES_MAX_COST_USD` (дефолт `0`; env или запись `settings` в `ares.db`); приоритет
  `max_cost_usd` роли > глобального. На ход создаётся общий трекер (`costTracker` в `context.Context`),
  делегированные субагенты наследуют его через `ctx` (расход суммируется, потолок — лимит корневого хода;
  новый ход пользователя получает свежий трекер). Учитывается `Usage.CostUSD` успешных LLM-ответов (та же
  величина, что в usage/`/detail`); проверка `spent >= limit` — в начале итерации цикла **до** `steps++` и
  `PrepareRequest`, поэтому компакция и лишний LLM-вызов после лимита не запускаются, а история остаётся
  валидной (парные `tool_call` → `tool`). Остановка мягкая: `StopBudget` (`"budget"`), `err == nil`, один
  `EventDone`; `ares run` возвращает exit `2`, TUI и `ares run` печатают локализованное уведомление
  (`event.doneBudget`/`tui.doneBudget`, `event.subagentEndBudget`/`tui.subagentEndBudget`), субагент
  возвращает родителю заметку `agent.subagentBudgetNote`. Подробнее: `docs/*/config.md`, «Бюджет стоимости хода».
- **Стабильный префикс системного промпта под prompt cache**: `PromptOptions.VolatileLines`; волатильные
  строки хода (`RepoInfo` — коммит/ветка, `TaskInfo`, статус эволюции из `evolutionPromptLine`) перенесены
  в самый конец `BuildSystemPrompt` — после длинных правил, `ExtraPrompts` интеграций и `AGENTS.md`
  (`# Workspace instructions`), под локализованным заголовком «Контекст текущего хода (может меняться между
  ходами):». Смена коммита/задачи/статуса меняет только хвост — общий префикс между ходами сохраняется под
  кэш провайдеров, кэширующих по общему префиксу; внутри хода промпт фиксирован. Тексты и форматы строк не
  менялись. Anthropic `cache_control` (`llm/client.go`) не менялся.
- **Авто-память `knowledge` (`<knowledge-context>`)**: локальный отбор (`knowledge.Store.SearchRelevant`,
  BM25-lite без сети и эмбеддингов, стоп-слова RU/EN, порог ≥2 разных содержательных токена или один длинный
  термин ≥6 рун в заголовке/повторе, кап сканирования 300 заметок / 4 MiB) до 3 релевантных заметок в
  справочный блок ≤1500 рун в конце системного промпта корневого не-ephemeral хода (текст заметок проходит
  `security.Redact`, служебные теги вырезаются; блок никогда не пишется в историю сообщений и не даётся
  субагентам; пустая/несуществующая папка знаний ничего не добавляет и не создаётся). Настройка
  `ARES_KNOWLEDGE_AUTO_CONTEXT` (по умолчанию включено; `0`/`false`/`off`/`no` отключает).
- **Документация и конфиг**: `.env.example` (закомментированные `ARES_MAX_COST_USD`, `ARES_KNOWLEDGE_AUTO_CONTEXT`),
  `readme.md` (RU+EN), `docs/*/config.md`, `docs/*/sessions.md`, `docs/*/cli-rpc.md`, `docs/en/agent.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `AGENTS.md`.

### English
- **Per-turn cost budget (`max_cost_usd` / `ARES_MAX_COST_USD` → `StopBudget`)**: `RoleConfig.MaxCostUSD`
  (`agents.json` `max_cost_usd`, strict JSON, number `>= 0`, default `0` = no limit; negative/NaN/Inf →
  localized `roles.error.maxCostUSD`; preserved by `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent`;
  same schema in `Load` and `ValidateAgentsContent`) or global `ARES_MAX_COST_USD` (default `0`; env or a
  `settings` row in `ares.db`); role `max_cost_usd` wins over global. One shared tracker per turn
  (`costTracker` in `context.Context`); delegated subagents inherit it through `ctx` (spending adds up, the
  ceiling is the root turn limit; a new user turn gets a fresh tracker). `Usage.CostUSD` of successful LLM
  responses is counted (same value as in usage/`/detail`); `spent >= limit` is checked at the start of the
  loop iteration **before** `steps++` and `PrepareRequest`, so no compaction or extra LLM call happens after
  the limit and the history stays valid (paired `tool_call` → `tool`). Soft stop: `StopBudget` (`"budget"`),
  `err == nil`, one `EventDone`; `ares run` exits `2`, TUI and `ares run` print a localized notice
  (`event.doneBudget`/`tui.doneBudget`, `event.subagentEndBudget`/`tui.subagentEndBudget`), a subagent
  returns the `agent.subagentBudgetNote` to the parent. Details: `docs/*/config.md`, "Per-turn cost budget".
- **Stable system prompt prefix for prompt caching**: `PromptOptions.VolatileLines`; volatile turn lines
  (`RepoInfo` — commit/branch, `TaskInfo`, evolution status from `evolutionPromptLine`) moved to the very end
  of `BuildSystemPrompt` — after the long rules, integration `ExtraPrompts` and `AGENTS.md`
  (`# Workspace instructions`), under the localized "Current turn context (may change between turns):"
  header. A new commit/task/status changes only the tail — the common prefix across turns is kept for
  providers that cache by common prefix; within a turn the prompt is fixed. Texts and line formats are
  unchanged. Anthropic `cache_control` (`llm/client.go`) is unchanged.
- **`knowledge` auto-memory (`<knowledge-context>`)**: local selection (`knowledge.Store.SearchRelevant`,
  BM25-lite, no network/embeddings, RU/EN stop words, threshold ≥2 different meaningful tokens or a single
  long ≥6-rune term in the title/repeated, scan cap 300 notes / 4 MiB) of up to 3 relevant notes into a
  ≤1500-rune reference block at the end of the root non-ephemeral turn system prompt (note text passes
  `security.Redact`, service tags stripped; never written to the message history, never given to subagents;
  an empty/missing knowledge dir adds nothing and is not created). Setting `ARES_KNOWLEDGE_AUTO_CONTEXT`
  (default on; `0`/`false`/`off`/`no` disables).
- **Docs and config**: `.env.example` (commented `ARES_MAX_COST_USD`, `ARES_KNOWLEDGE_AUTO_CONTEXT`),
  `readme.md` (RU+EN), `docs/*/config.md`, `docs/*/sessions.md`, `docs/*/cli-rpc.md`, `docs/en/agent.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `AGENTS.md`.

---

## 2026-12-28 — Команда `ares eval`, smoke-гейт рабочего бинарника перед принятием эволюции и защита семафора вложенной делегации
## 2026-12-28 — `ares eval` command, production binary smoke gate before evolution accept, and nested delegation semaphore guard

### Русский
- **Команда `ares eval` (`internal/cli/eval.go`, `eval_scenarios.go`)**: оценка моделей на встроенных
  офлайн-проверяемых сценариях — 4 кодовых (`code`: правка `fix.go`, харнесс пишет скрытый
  `zz_verify_test.go` строго ПОСЛЕ хода модели и запускает настоящий `go test -count=1 ./...` с
  `GOPROXY=off`/`GOSUMDB=off`/`GOTOOLCHAIN=local`/`CGO_ENABLED=0`) и 2 ревью (`review`: неизменность файлов
  фикстуры + термины-маркеры имени функции и сути дефекта в финальном ответе). Флаги: `--agent` (по
  умолчанию `worker`; набор сценариев выбирается по инструментам роли), `--models` (спеки
  `preset/model[#effort]` через запятую, резолв `roles.ResolveModelSpec` до старта; `fallback` роли в
  эвалах отключён), `--repeats 1..5`, `--timeout-sec 10..900`, `--max-cost-usd` (стоп по записанной
  стоимости `total_cost_usd >= max_cost_usd`, `stopped_by_budget`), `--out <файл>`, `--json`, `--help`.
  Отчёт JSON (`version: 1`): `runs` (`scenario`, `kind`, `model_spec`, `provider`, `model`, `repeat`,
  `pass`, `duration_ms`, `steps`, `llm_calls`, `tool_calls`, `cost_usd`, `stop_reason`, `error`,
  `verifier_output`) и `summaries` (`total`, `passed`, `pass_rate` в процентах 0..100, `avg_duration_ms`,
  `total_cost_usd`, `avg_steps`); `cost_usd`/`llm_calls`/`tool_calls` берутся из `UsageStats` изолированного
  `storage.New`. Все сессии/usage/снапшоты и рабочие папки сценариев лежат во временном `evalRoot`
  (`ares-eval-*`, удаляется `RemoveAll`), пользовательский `dataDir` не изменяется; ход идёт с явным
  `RunOptions.RootDir` (отключает `upgradeRootDir`), `Permissions: nil`, `DataDir`/`KnowledgeDir`/`SettingsDir`
  внутри `evalRoot` (пользовательский `settingsDir` в инструменты не передаётся). В прогонах отключено
  делегирование (`CanDelegate=false`/`DelegateTo=nil` в копии ролей), подключение MCP отключено
  (`app.Options.DisableMCP: true` — серверы из `mcp.json` не запускаются, `Runtime.MCP == nil`), а из
  инструментов исключены `self_config`/`shell_exec`/`go_sdk`/`evolution_setup`/`self_trial`/`web_fetch`
  и все `mcp_*` — модель работает только оставшимися файловыми/читающими инструментами во временной папке
  сценария (без чужих MCP-процессов, shell и сетевых GET), измеряется ровно одна модель, а
  `agents.json`/настройки пользователя не изменяются и не утекают модели. Коды выхода: `0` при сформированном отчёте даже с `pass:false`/остановкой по бюджету, `1`
  на ошибках флагов/роли/спека/отсутствия ключа (`NeedsKey`) или Go/`--out`. `roles.ResolveModelSpec` —
  экспортируемый хелпер одного спека, вынесенный из `ResolveFallbackModels` (поведение последней не
  изменилось). `RunOptions.RootDir` — новое поле хода (изоляция от `upgradeRootDir`).
- **Smoke-гейт рабочего бинарника при принятии эволюции (`internal/trial/smoke.go`, `trial.go`)**:
  `trial.Accept`/`buildProductionBinary` после `go build` в `bin/ares.new(.exe)` прогоняют кандидата в
  изолированном временном окружении (`ares-smoke-*`: `ARES_HOME`/`ARES_SRC_DIR`/`ARES_DATA_DIR`/
  `ARES_KNOWLEDGE_DIR` внутри temp, пустой валидный `agents.json` через `ARES_AGENTS_FILE`, `cwd` с
  маркером `module ares`, `ARES_UPDATE_CHECK=0`, `ARES_MODEL_CONTEXT_DETECT=0`, `HTTP(S)_PROXY` →
  `127.0.0.1:1`): fail-fast `--version` (exit 0, `Version:`, 30 с), `roles --json` (exit 0, валидный не-null
  JSON, 60 с), `doctor --json` (exit 0/1, JSON с непустым `version`, 60 с; переиспользована
  `verifyDoctorJSON`). Провал любого шага удаляет `bin/ares.new`, НЕ вызывает `updater.ReplaceFile`,
  оставляет старый `bin/ares(.exe)` и фазу `built` без `accepted_at`; ошибки локализованы
  (`trial.error.build`), замаскированы и усечены.
- **Защита семафора субагентов от pool-starvation дедлока (`internal/agent/system.go`)**:
  `delegateTool.Execute` помечает контекст слота приватным ключом `subSemHeldKey` (указатель на
  `*AgentSystem`); вложенный `delegate`, увидевший этот маркер для того же `AgentSystem`, не захватывает
  второй слот `subSem` и не ждёт пул (вся ветвь учитывается слотом предка) — дедлок ожидания слотов
  исключён при любом `max_delegation_depth`; делегации первого уровня по-прежнему берут слот (≤4
  одновременно). `TestSubagentSemaphoreLimitFour` проходит без изменений; добавлены тесты цепочки
  `chain1..chain7` при `max_delegation_depth=8` и 4 веток глубины 3.
- **Мелочи**: `waitChan`/`waitBoth` в TUI-тесте параллельных explore теперь возвращают ошибку по
  таймауту барьера (честный провал теста вместо тихого `nil`); подписи read-only ролей обновлены
  (`reviewer/plan/explore`) в i18n и описаниях `go_sdk`/`evolution_setup`; в доках сессий уточнено, что
  откат проверяет объединение разрешённых множеств записи `edit`/`self_write` и `workspace_write`.

### English
- **`ares eval` command (`internal/cli/eval.go`, `eval_scenarios.go`)**: model evaluation on built-in
  offline-verifiable scenarios — 4 `code` (edit `fix.go`; the harness writes a hidden `zz_verify_test.go`
  strictly AFTER the model turn and runs a real `go test -count=1 ./...` with
  `GOPROXY=off`/`GOSUMDB=off`/`GOTOOLCHAIN=local`/`CGO_ENABLED=0`) and 2 `review` (fixture files unchanged +
  final-answer markers for the function name and defect essence). Flags: `--agent` (default `worker`; the
  scenario set is chosen from the role's tools), `--models` (comma-separated `preset/model[#effort]` specs,
  resolved via `roles.ResolveModelSpec` before any run; the role `fallback` chain is disabled in eval runs),
  `--repeats 1..5`, `--timeout-sec 10..900`, `--max-cost-usd` (stop when recorded
  `total_cost_usd >= max_cost_usd`, `stopped_by_budget`), `--out <file>`, `--json`, `--help`. JSON report
  (`version: 1`): `runs` (`scenario`, `kind`, `model_spec`, `provider`, `model`, `repeat`, `pass`,
  `duration_ms`, `steps`, `llm_calls`, `tool_calls`, `cost_usd`, `stop_reason`, `error`,
  `verifier_output`) and `summaries` (`total`, `passed`, `pass_rate` as a 0..100 percentage,
  `avg_duration_ms`, `total_cost_usd`, `avg_steps`); `cost_usd`/`llm_calls`/`tool_calls` come from
  `UsageStats` of the isolated `storage.New`. All sessions/usage/snapshots and per-run scenario folders
  live in a temp `evalRoot` (`ares-eval-*`, removed with `RemoveAll`), the user `dataDir` is not modified;
  each turn uses an explicit `RunOptions.RootDir` (skips `upgradeRootDir`), `Permissions: nil`, and
  `DataDir`/`KnowledgeDir`/`SettingsDir` inside `evalRoot` (the user's `settingsDir` is never passed into
  tool contexts). Eval runs disable delegation (`CanDelegate=false`/`DelegateTo=nil` in the roles copy),
  disable MCP (`app.Options.DisableMCP: true` — no servers from `mcp.json` are started, `Runtime.MCP ==
  nil`) and exclude `self_config`/`shell_exec`/`go_sdk`/`evolution_setup`/`self_trial`/`web_fetch` plus
  every `mcp_*` tool, so the model works only with the remaining file/read tools inside the scenario
  folder (no foreign MCP processes, shell or network GETs), exactly one model is measured, and the
  user's `agents.json`/settings are neither modified nor leaked to the model. Exit codes: `0` when the report was produced even with
  `pass:false`/budget stop, `1` on flag/role/spec errors, missing key (`NeedsKey`) or Go/`--out` failure.
  `roles.ResolveModelSpec` is the exported single-spec helper extracted from `ResolveFallbackModels`
  (behaviour of the latter unchanged); `RunOptions.RootDir` is the new per-turn override.
- **Production binary smoke gate on accept (`internal/trial/smoke.go`, `trial.go`)**: after `go build`
  into `bin/ares.new(.exe)`, `trial.Accept`/`buildProductionBinary` run the candidate in an isolated temp
  environment (`ares-smoke-*`: `ARES_HOME`/`ARES_SRC_DIR`/`ARES_DATA_DIR`/`ARES_KNOWLEDGE_DIR` inside temp,
  a valid empty `agents.json` via `ARES_AGENTS_FILE`, cwd with a `module ares` marker,
  `ARES_UPDATE_CHECK=0`, `ARES_MODEL_CONTEXT_DETECT=0`, `HTTP(S)_PROXY` → `127.0.0.1:1`): fail-fast
  `--version` (exit 0, `Version:`, 30 s), `roles --json` (exit 0, valid non-null JSON, 60 s),
  `doctor --json` (exit 0/1, JSON with non-empty `version`, 60 s; reuses `verifyDoctorJSON`). Any failure
  removes `bin/ares.new`, does NOT call `updater.ReplaceFile`, keeps the old `bin/ares(.exe)` and phase
  `built` without `accepted_at`; errors are localized (`trial.error.build`), masked and truncated.
- **Subagent semaphore pool-starvation guard (`internal/agent/system.go`)**: `delegateTool.Execute` marks
  the slot context with the private `subSemHeldKey` (the `*AgentSystem` pointer); a nested `delegate`
  seeing that marker for the same `AgentSystem` skips re-acquiring `subSem` and never waits for the pool
  (the whole branch is covered by the ancestor slot) — slot-wait deadlock is impossible for any
  `max_delegation_depth`; root-level delegations still take one slot each (≤4 concurrent).
  `TestSubagentSemaphoreLimitFour` passes unchanged; added `chain1..chain7` at `max_delegation_depth=8`
  and four depth-3 branches tests.
- **Minor**: TUI parallel-explore test `waitChan`/`waitBoth` now return a barrier timeout error instead of
  a silent `nil`; read-only role labels updated (`reviewer/plan/explore`) in i18n and `go_sdk`/
  `evolution_setup` descriptions; session docs clarify that revert checks the union of allowed write sets
  of `edit`/`self_write` and `workspace_write`.

---

## 2026-12-28 — Встроенный read-only субагент `explore`, параллельная делегация read-only субагентов и надёжность отката
## 2026-12-28 — Built-in read-only `explore` subagent, parallel read-only subagent delegation and revert reliability

### Русский
- **Встроенный субагент `explore` (8-й встроенный агент, `internal/roles`)**: быстрый поиск по коду только на
  чтение с компактным структурированным отчётом (`путь:строка`, ключевые выдержки ≤ ~30 строк). Тулы —
  ровно `exploreTools`: `grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`,
  `self_log`, `self_diff` (все параллельные read-only); нет `shell_exec`, `self_config`, `self_branch`,
  `go_sdk`, `evolution_setup`, write-тулов, `ask_user` и `delegate`; `mode: "subagent"`, `can_delegate: false`,
  не primary (в пикеры основных агентов `/agent` не попадает). `explore` добавлен в `isReadOnlyRole`
  (`internal/tools/builtin/readonly.go`, `internal/app/selfconfig.go`) — защита в глубину: даже при явном
  расширении `tools` в `agents.json` `edit`, `self_branch` create/switch, `self_config apply`,
  `task_set_*`, `go_sdk`/`evolution_setup` install и `edit` роли `explore` запрещены. `orchestrator_smart`
  по умолчанию делегирует `worker`, `reviewer`, `worker-very-smart`, `explore` (в конец списка) и в промпте
  (RU/EN) получил правило делегировать широкий поиск `explore`; простой `orchestrator` по-прежнему только
  `worker`/`reviewer`. Дефолтные списки `delegate_to` фильтруются при `disabled` цели
  (`{"agents":{"explore":{"disabled":true}}}` загружается без ошибки и убирает `explore` из списка
  `orchestrator_smart`), а явный `delegate_to` на disabled-роль остаётся ошибкой валидации
  `roles.error.delegateToDisabled`. `agents.json` позволяет задать `explore` модель/thinking/`disabled`.
- **Параллельная делегация read-only субагентов (`internal/agent`)**: тул `delegate` по-прежнему имеет
  `ExecutionMode: "sequential"`. Планировщик батча (`toolExecutionSequential` + опциональный
  `RunAgentOptions.ParallelSafeCall`) запускает батч параллельно, только если `ToolExecution` не
  `"sequential"` (`ARES_TOOL_EXECUTION=sequential` полностью отключает параллельную делегацию) и КАЖДЫЙ
  sequential-вызов одобрен предикатом; предикат предвычисляет неизменяемую map параллельно-безопасных целей
  (`buildParallelSafeDelegatePredicate`): цель в `delegate_to`, включена, `can_delegate: false`, режим
  `subagent`/`all`, и ВСЕ её эффективные тулы `ToolsForRole` входят в строгий read-only белый список из 18
  имён без `shell_exec`/`self_branch`/`self_config`/`mcp_*`/write-тулов. Поэтому `explore` и кастомные
  read-only субагенты без `shell_exec` параллелятся, а встроенный `reviewer` (в его тулах есть `shell_exec`)
  и смешанные батчи (`explore` + `worker`/`reviewer`/`self_write`) исполняются последовательно как раньше.
  `preflightToolCall` (включая `BeforeToolCall` и проверки `permissions`) остаётся последовательным до
  старта горутин; `role:"tool"` сообщения пишутся строго в исходном порядке `ToolCalls`. Семафор
  `AgentSystem.subSem` (ёмкость 4) берёт слот до `Storage.CreateSession` и держит весь дочерний `Run`;
  при уже отменённом `ctx` возвращается `ctx.Err()` и пустая дочерняя сессия не создаётся. События
  субагентов сериализуются `eventMu`; полноэкранный TUI получает их через канал в главный цикл.
- **Надёжность отката (ревью `v0.0.0.53`)**: `RevertSessionCheckpoint` согласован с правилами
  `workspace_write` — путь запрещён, только если его запрещают ОБА инструмента записи (`.git`/`.env*`
  запрещены обоими, а `<workspace>/data/note.txt` откатывается; реальные `dataDir`/`knowledgeDir`
  по-прежнему защищены отдельно); `BaseLeafID` из `meta.json` проверяется до любых изменений файлов на
  диске (локализованная ошибка `app.revert.badBaseLeaf` при отсутствии записи в дереве); TUI
  `openRevertConfirmByID` при отсутствии чекпоинта показывает `tui.revert.notFound` вместо тихого no-op.
- **Разделение блоков ответов параллельных субагентов в TUI**: `AgentSystem.Run`'s `emit` отбрасывает
  потоковые `EventAssistantDelta` дочерних субагентов (`Depth > 0`) до `eventMu` — в TUI один `streamIdx`
  на сессию, поэтому дельты параллельных `explore` больше не склеиваются в чужой блок и не дробятся чужими
  событиями; полные и промежуточные ответы субагентов приходят атомарными `EventAssistantText` с ролью
  субагента и показываются отдельными блоками (тулы — `EventToolStart`/`EventToolResult` с тегом роли).
  Корневой ход (`Depth == 0`) и прямые вызовы `RunAgent` по-прежнему стримят `assistant_delta`.

### English
- **Built-in `explore` subagent (8th built-in agent, `internal/roles`)**: fast read-only code search with a
  compact structured report (`path:line`, key excerpts ≤ ~30 lines). Tools are exactly `exploreTools`:
  `grep`, `glob`, `self_list`, `self_read`, `workspace_list`, `workspace_read`, `self_log`, `self_diff` (all
  parallel read-only); no `shell_exec`, `self_config`, `self_branch`, `go_sdk`, `evolution_setup`, write
  tools, `ask_user` or `delegate`; `mode: "subagent"`, `can_delegate: false`, not primary (absent from
  `/agent` primary pickers). `explore` is added to `isReadOnlyRole` (`internal/tools/builtin/readonly.go`,
  `internal/app/selfconfig.go`) as defense in depth: even if `tools` is explicitly expanded in `agents.json`,
  `edit`, `self_branch` create/switch, `self_config apply`, `task_set_*`, `go_sdk`/`evolution_setup` install
  and `edit` are denied for `explore`. `orchestrator_smart` delegates by default to `worker`, `reviewer`,
  `worker-very-smart`, `explore` (appended last) and its RU/EN prompt gained a rule to delegate broad search
  to `explore`; simple `orchestrator` stays `worker`/`reviewer` only. Default `delegate_to` lists drop
  disabled targets (`{"agents":{"explore":{"disabled":true}}}` loads cleanly and removes `explore` from
  `orchestrator_smart`'s list), while an explicit `delegate_to` to a disabled role still fails with
  `roles.error.delegateToDisabled`. `agents.json` can set `explore` model/thinking/`disabled`.
- **Parallel read-only subagent delegation (`internal/agent`)**: the `delegate` tool keeps
  `ExecutionMode: "sequential"`. The batch scheduler (`toolExecutionSequential` + optional
  `RunAgentOptions.ParallelSafeCall`) runs a batch in parallel only when `ToolExecution` is not `"sequential"`
  (`ARES_TOOL_EXECUTION=sequential` disables parallel delegation completely) and EVERY sequential call is
  approved by the predicate; the predicate precomputes an immutable map of parallel-safe targets
  (`buildParallelSafeDelegatePredicate`): target in `delegate_to`, enabled, `can_delegate: false`,
  `subagent`/`all` mode, and ALL its effective `ToolsForRole` tools inside a strict 18-name read-only
  allowlist without `shell_exec`/`self_branch`/`self_config`/`mcp_*`/write tools. Thus `explore` and custom
  read-only subagents without `shell_exec` run in parallel, while built-in `reviewer` (its tools include
  `shell_exec`) and mixed batches (`explore` + `worker`/`reviewer`/`self_write`) stay sequential as before.
  `preflightToolCall` (including `BeforeToolCall` and `permissions` checks) remains sequential before tool
  goroutines start; `role:"tool"` messages are appended strictly in the original `ToolCalls` order. The
  `AgentSystem.subSem` semaphore (capacity 4) acquires a slot before `Storage.CreateSession` and holds it
  for the whole child `Run`; with an already canceled `ctx` it returns `ctx.Err()` and creates no empty child
  session. Subagent events are serialized by `eventMu`; the fullscreen TUI receives them via a channel in its
  main loop.
- **Revert reliability (v0.0.0.53 review)**: `RevertSessionCheckpoint` now agrees with `workspace_write` rules
  — a path is forbidden only when BOTH write tools forbid it (`.git`/`.env*` are forbidden by both, while
  `<workspace>/data/note.txt` is revertible; real `dataDir`/`knowledgeDir` stay protected separately);
  `BaseLeafID` from `meta.json` is checked before any file changes on disk (localized
  `app.revert.badBaseLeaf` when the entry is absent from the tree); TUI `openRevertConfirmByID` shows
  `tui.revert.notFound` instead of a silent no-op when the checkpoint is missing.
- **Separate answer blocks for parallel subagents in the TUI**: `AgentSystem.Run`'s `emit` drops streaming
  `EventAssistantDelta` events of child subagents (`Depth > 0`) before `eventMu` — the TUI has a single
  `streamIdx` per session, so parallel `explore` deltas no longer glue into foreign blocks or get split by
  other events; complete and intermediate subagent replies arrive as atomic `EventAssistantText` with the
  subagent role and render as separate blocks (tools as `EventToolStart`/`EventToolResult` tagged with the
  role). Root turns (`Depth == 0`) and direct `RunAgent` calls keep streaming `assistant_delta`.

---

## 2026-12-28 — Снапшоты файлов хода, откат к точке дерева вместе с файлами и diff правок в TUI
## 2026-12-28 — Per-turn file snapshots, tree-point revert with files and edit diff in the TUI

### Русский
- **Движок снапшотов (`internal/snapshots/store.go`, новый пакет без импорта `builtin`/`app`)**: чекпоинт на
  корневой ход сессии — `<dataDir>/snapshots/<rootSessionID>/turn-<turnID>/` с `meta.json` (`version: 1`,
  `id`, `root_session_id`, `base_leaf_id`, `created_at`/`updated_at`, `incomplete`, `files[]` из
  `FileMeta{Root, Rel, Abs, Existed, Perm, Size, SHA256, Blob}`) и gzip-блобами `blob-<sha256>.gz` (0600,
  каталоги 0700, атомарная запись `fsutil.WriteFileAtomic` с `Sync`). `GetStore(dataDir)` — один общий
  `*Store` на процесс (`sync.Map`, `Store.mu`). `Capture` (вызывается инструментом после guards с уже
  прочитанным pre-image) дедуплицирует первое касание файла за ход по `Abs`, пишет по порядку
  `nextMeta → blob → meta.json` и обновляет кэш `metas`/`seen` только после успеха; слишком большие
  (> 8 МиБ) файлы и сбои записи помечают `Incomplete` без записи в `Files` и не блокируют правку файла.
  Компоненты путей и имена блобов валидируются regex (`rootSessionID` до 128 символов как `storage.validID`,
  `turnID`, `^blob-[0-9a-f]{64}\.gz$`), `List`/`GetMeta` читают с диска и ничего не создают, `ReadBlobData`
  проверяет имя блоба, размер (`≤ 8 МиБ`) и `SHA256` до выдачи данных; pruning на новом чекпоинте оставляет
  ≤ 20 каталогов `turn-<16hex>` на сессию и не трогает текущий/чужие файлы. Тесты
  `internal/snapshots/store_test.go` (дедуп первого касания, невалидные ID/path traversal, битый gzip/
  размер/sha256, oversized `Incomplete`, read-only `List` с сортировкой и копиями, pruning ≤ 20 с
  `keep.txt`, 16 параллельных `Capture` под одним `Store`).
- **Инструменты (`internal/tools/builtin`: `write_lock.go`, `write_snapshot.go`, `edit.go`, `self.go`,
  `workspace.go`, `linediff.go`)**: общий per-path мьютекс записи `withPathWriteLock` для `edit`/`self_write`/
  `workspace_write` (порядок локов: path-lock → `snapshots.Store.mu`); `edit` использует уже прочитанный
  `rawBytes` (без второго чтения с диска), `self_write`/`workspace_write` читают pre-image один раз под
  локом (≤ 8 МиБ; новый файл → `existed: false`), `Capture` вызывается после guards до `WriteFileAtomic`,
  тексты результатов инструментов для модели не изменились. `Tools.ToolContext` получил строковые
  `RootSessionID`/`TurnID`/`TurnBaseLeafID` и `ReportDiff func(FileDiffReport)`; тип
  `tools.FileDiffReport{Tool, Path, Diff}`. `buildLineDiff(old, new, maxLines, maxRunes)`: нормализация
  CRLF→LF, отрезание общего префикса/суффикса, LCS при `len(oldMid)*len(newMid) ≤ 400000` ячеек (иначе вся
  середина `-` затем `+`), сворачивание неизменённых серий > 5 строк до 2 строк контекста с каждой стороны
  и маркера `@@ ... @@`, префиксы `-`/`+`/` `, обрезка одиночной строки до 300 рун + `…`, строгие лимиты
  `maxLines`/`maxRunes` (120 строк / 12 000 рун по умолчанию) включая маркер `... (diff truncated)`.
  Diff отправляется через `ReportDiff` только после отпускания path-lock. Тесты
  `linediff_test.go`, `write_snapshot_test.go`.
- **Связка хода и событие (`internal/agent/system.go`, `loop.go`)**: приватная `turnGroup{rootSessionID,
  turnID, baseLeafID, enabled}` в `RunOptions`; корневой `Run` создаёт её для не-ephemeral сессии с
  `Ctx.DataDir` (turn id `fsutil.RandomHex(8)`, `baseLeafID` — лист сессии до user-сообщения хода, свежий
  под turn lock), делегированные субагенты наследуют группу через `tctx` в `delegateTool` — все их файлы
  попадают в тот же чекпоинт корневой сессии; при `--no-session` (`Ephemeral`) группа выключена и каталог
  `snapshots/` не создаётся. `runCtx.ReportDiff` испускает `EventFileDiff = "file_diff"` (`Name` = путь,
  `Result` = diff, `OK: true`, оба через `security.Redact`) через сериализованный `emit`; событие НЕ
  пишется в `Storage.AddMessage` и модель видит только прежний краткий результат тула. Тесты
  `internal/agent/filediff_test.go` (событие/редакция/отсутствие diff в истории модели, общий чекпоинт
  для двух субагентов, ephemeral без `snapshots/`).
- **Откат (`internal/app/revert.go`)**: `Runtime.ListSessionCheckpoints`, `LatestCheckpointByBaseLeaf`,
  `RevertSessionCheckpoint` (`RevertResult{CheckpointID, BaseLeafID, FilesRestored, FilesRemoved, Skipped,
  Incomplete}`). Порядок: проверка сессии/меты (и отказ при пустом `Files`) → неблокирующий
  `AcquireSessionTurnLock` (занятость → `storage.sessionBusy`, без ожидания) → повторное чтение сессии →
  доверенные корни ТОЛЬКО из актуальной сессии: `Storage.EffectiveWorkspaces` + `Tctx.WorkspaceDir`/
  `Workspace`/`RootDir` (никогда `fm.Root` из `meta.json`) → каждый `fm.Abs` перепроверяется
  `builtin.ResolveInsideRoot`, `IsWriteForbidden` (`Rel`/`RealRel`) и `IsInsideDir` (`DataDir`/
  `KnowledgeDir`) → ВСЕ блобы читаются и проверяются по размеру/`SHA256` в память ДО первой записи →
  восстановление через `WriteFileAtomic` с исходными правами и удаление только обычных не-symlink файлов
  через `os.Remove` (каталоги/symlink → `Skipped` с локализованной причиной) → только после успешных
  файловых операций `SetSessionLeaf(sessionID, BaseLeafID)` (JSONL-записи не удаляются, старая ветка
  остаётся в `/tree`). Ошибка предпроверки или записи/удаления возвращается без переключения ветки;
  повторный откат идемпотентен для файлов; все сообщения об ошибках локализованы (`app.revert.*` en/ru).
  Тесты `internal/app/revert_test.go` (файлы+ветка+сохранность JSONL, подделанный `meta.json` с `Abs` вне
  доверенных корней, занятый turn lock, битый блоб до записи, неполный чекпоинт/symlink/каталог,
  запрещённый `.git`-путь, пустой/невалидный список).
- **TUI/CLI (`internal/interfaces/tui`: `revert_ui.go`, `render.go`, `parallel.go`, `format.go`, `menu.go`,
  `app.go`; `internal/cli/cli.go`)**: без новых слэш-команд (их по-прежнему 14): в меню `/session` добавлен
  пункт «Откатить правки файлов…» (`revert`) — список чекпоинтов от новых к старым с числом файлов,
  путями и пометкой `[неполный снапшот]`, диалог подтверждения с `bodyLines` (предупреждения о файлах,
  ветке и неполном снапшоте, до 6 действий restore/delete, «… и ещё N») и кнопками «Откатить файлы и ветку
  сессии»/«Отмена» (Esc/Отмена ничего не меняют; на 80×24 обе кнопки видны); в `/tree` у `user`-записи с
  совпадающим `BaseLeafID` появляется пункт «Откатить этот ход и файлы», у записей без чекпоинта пункта нет
  (прежние индексы сохранены). Событие `EventFileDiff` создаёт эфемерный `blockDiff` (не
  перестраивается из истории): заголовок `diff <путь>`, `+` — `RoleSuccess`, `-` — `RoleError`, `@@` —
  `RoleMuted`; без `Ctrl+O` первые 40 строк + локализованная пометка `tui.diff.more`, в `Ctrl+O` — все
  строки. В line TUI `FormatEvent` для `file_diff` пуст, `cli.go printEvent` в text-режиме молчит, а
  JSON-поток `ares run --mode json`/RPC отдаёт `{"type":"file_diff","name":...,"result":...,"ok":true}`
  (web игнорирует неизвестное событие). Тесты `internal/interfaces/tui/revert_ui_test.go`,
  `diff_render_test.go`, `internal/cli/filediff_event_test.go`.
- **Документация**: `docs/en/sessions.md` + `docs/ru/sessions.md` (новый раздел о снапшотах/откате и честных
  ограничениях), `docs/en/tui.md` + `docs/ru/tui.md` (diff-блоки, пункты `/session` и `/tree`),
  `docs/en/cli-rpc.md` + `docs/ru/cli-rpc.md` (`file_diff` в JSON-потоке), `docs/en/agent.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md` (RU+EN), `AGENTS.md` (LF-блоб 32 499 байт,
  все прежние backtick-токены сохранены).

### English
- **Snapshot engine (`internal/snapshots/store.go`, new package importing neither `builtin` nor `app`)**: one
  checkpoint per root session turn at `<dataDir>/snapshots/<rootSessionID>/turn-<turnID>/` with `meta.json`
  (`version: 1`, `id`, `root_session_id`, `base_leaf_id`, timestamps, `incomplete`, `files[]` of
  `FileMeta{Root, Rel, Abs, Existed, Perm, Size, SHA256, Blob}`) and gzip `blob-<sha256>.gz` files (0600,
  dirs 0700, atomic `fsutil.WriteFileAtomic` with `Sync`). `GetStore(dataDir)` is one shared `*Store` per
  process (`sync.Map`, `Store.mu`). `Capture` (called by tools after guards with the already-read pre-image)
  de-duplicates the first touch per `Abs`, writes `nextMeta → blob → meta.json` and updates `metas`/`seen`
  only on success; files > 8 MiB and write failures set `Incomplete` without a `Files` entry and never block
  the tool write. Path components and blob names are regex-validated (`rootSessionID` up to 128 chars like
  `storage.validID`, `turnID`, `^blob-[0-9a-f]{64}\.gz$`); `List`/`GetMeta` read from disk and create
  nothing; `ReadBlobData` verifies blob name, size (≤ 8 MiB) and `SHA256` before returning data; pruning on
  a new checkpoint keeps ≤ 20 `turn-<16hex>` dirs per session and never touches the current or foreign
  entries. Tests `internal/snapshots/store_test.go` (first-touch dedup, invalid IDs/path traversal,
  corrupt gzip/size/sha256, oversized `Incomplete`, read-only sorted deep-copy `List`, pruning ≤ 20 keeping
  `keep.txt`, 16 parallel `Capture` calls on one `Store`).
- **Tools (`internal/tools/builtin`: `write_lock.go`, `write_snapshot.go`, `edit.go`, `self.go`,
  `workspace.go`, `linediff.go`)**: shared per-path write mutex `withPathWriteLock` for
  `edit`/`self_write`/`workspace_write` (lock order: path-lock → `snapshots.Store.mu`); `edit` reuses the
  already-read `rawBytes` (no second disk read), `self_write`/`workspace_write` read the pre-image once
  under the lock (≤ 8 MiB; new file → `existed: false`), `Capture` runs after guards before
  `WriteFileAtomic`, and the model-visible tool result strings are unchanged. `tools.ToolContext` gained
  `RootSessionID`/`TurnID`/`TurnBaseLeafID` and `ReportDiff func(FileDiffReport)`;
  `tools.FileDiffReport{Tool, Path, Diff}`. `buildLineDiff(old, new, maxLines,
  maxRunes)`: CRLF→LF normalization, common prefix/suffix trim, LCS for `len(oldMid)*len(newMid) ≤ 400000`
  cells (otherwise the whole middle as `-` then `+`), unchanged runs > 5 lines collapsed to 2 context lines
  per side + `@@ ... @@`, `-`/`+`/` ` prefixes, a single line truncated to 300 runes + `…`, and strict
  `maxLines`/`maxRunes` (defaults 120 lines / 12 000 runes) including the `... (diff truncated)` marker.
  Diff is reported only after the path lock is released. Tests `linediff_test.go`,
  `write_snapshot_test.go`.
- **Turn wiring and event (`internal/agent/system.go`, `loop.go`)**: private `turnGroup{rootSessionID,
  turnID, baseLeafID, enabled}` in `RunOptions`; a root `Run` creates it for a non-ephemeral stored session
  with `Ctx.DataDir` (turn id `fsutil.RandomHex(8)`, `baseLeafID` = session leaf before the turn's user
  message, re-read under the turn lock); delegated subagents inherit the group via `tctx` in
  `delegateTool`, so all their files land in the same root-session checkpoint; `--no-session` (`Ephemeral`)
  disables the group and creates no `snapshots/`. `runCtx.ReportDiff` emits `EventFileDiff = "file_diff"`
  (`Name` = path, `Result` = diff, `OK: true`, both through `security.Redact`) via the serialized `emit`; the
  event is never written to `Storage.AddMessage` and the model still sees only the short tool result. Tests
  `internal/agent/filediff_test.go` (event/redaction, no diff in model history, one checkpoint for two
  subagents, ephemeral creates no `snapshots/`).
- **Revert (`internal/app/revert.go`)**: `Runtime.ListSessionCheckpoints`, `LatestCheckpointByBaseLeaf`,
  `RevertSessionCheckpoint` (`RevertResult{CheckpointID, BaseLeafID, FilesRestored, FilesRemoved, Skipped,
  Incomplete}`). Order: validate session/meta (refuse empty `Files`) → non-blocking
  `AcquireSessionTurnLock` (busy → `storage.sessionBusy`, no waiting) → re-read session → trusted roots ONLY
  from the live session: `Storage.EffectiveWorkspaces` + `Tctx.WorkspaceDir`/`Workspace`/`RootDir` (never
  `fm.Root` from `meta.json`) → every `fm.Abs` re-checked by `builtin.ResolveInsideRoot`,
  `IsWriteForbidden` (`Rel`/`RealRel`) and `IsInsideDir` (`DataDir`/`KnowledgeDir`) → ALL blobs read and
  verified by size/`SHA256` into memory BEFORE the first write → restore via `WriteFileAtomic` with the
  original permission bits and delete only regular non-symlink created files via `os.Remove` (directories
  and symlinks go to `Skipped` with a localized reason) → only after all file operations succeed
  `SetSessionLeaf(sessionID, BaseLeafID)` (JSONL entries are preserved; the old branch stays in `/tree`).
  Any pre-check or write/remove error returns without switching the branch; repeated revert is idempotent
  for files; all errors are localized (`app.revert.*` en/ru). Tests `internal/app/revert_test.go`.
- **TUI/CLI (`internal/interfaces/tui`: `revert_ui.go`, `render.go`, `parallel.go`, `format.go`, `menu.go`,
  `app.go`; `internal/cli/cli.go`)**: no new slash commands (still 14): the `/session` menu gains "Revert
  file edits…" (`revert`) — checkpoints newest first with file count, paths and `[partial snapshot]` mark, a
  confirmation dialog with `bodyLines` (file/branch/partial warnings, up to 6 restore/delete actions, "… and
  N more files") and "Revert files and session branch"/"Cancel" buttons (Esc/Cancel change nothing; both
  buttons visible at 80×24); `/tree` adds "Revert this turn and its files" only for a `user` entry matching a
  checkpoint `BaseLeafID` (entries without a checkpoint keep the old item list). `EventFileDiff` creates an
  ephemeral `blockDiff` (not rebuilt from history): `diff <path>` title, `+` `RoleSuccess`, `-` `RoleError`,
  `@@` `RoleMuted`; without `Ctrl+O` the first 40 lines + localized `tui.diff.more`, with `Ctrl+O` all
  lines. Line TUI `FormatEvent` returns empty for `file_diff`, `cli.go printEvent` is quiet in text mode,
  while `ares run --mode json`/RPC emit `{"type":"file_diff","name":...,"result":...,"ok":true}` (web
  ignores unknown events). Tests `internal/interfaces/tui/revert_ui_test.go`, `diff_render_test.go`,
  `internal/cli/filediff_event_test.go`.
- **Docs**: `docs/en/sessions.md` + `docs/ru/sessions.md` (new snapshot/revert section with honest limits),
  `docs/en/tui.md` + `docs/ru/tui.md` (diff blocks, `/session`/`/tree` items), `docs/en/cli-rpc.md` +
  `docs/ru/cli-rpc.md` (`file_diff` in the JSON stream), `docs/en/agent.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md` (RU+EN), `AGENTS.md` (LF blob 32 499 bytes, all previous backtick
  tokens preserved).

## 2026-12-28 — Политика разрешений инструментов (`allow`/`ask`/`deny`), меню «Разрешения» и диалог подтверждения в TUI; добор секретных заголовков импорта OpenCode
## 2026-12-28 — Tool permission policy (`allow`/`ask`/`deny`), "Permissions" settings menu and TUI confirmation dialog; OpenCode import secret-header follow-up

### Русский
- **Пакет `internal/permissions` (stdlib only)**: `Policy{Rules []Rule, ReadOnlyShell}` c полями правила
  `tool`/`role`/`match`/`action`/`simple_only`; `Validate` (≤200 правил, непустой `tool`, `action` ∈
  allow/ask/deny, `simple_only` только для `shell_exec`, `read_only_shell` ∈ allow/ask/deny); `Evaluate` —
  стартовое `allow` (для `shell_exec` у `reviewer`/`plan`/`explore` — `read_only_shell`), затем правила по
  порядку с победой последнего подошедшего; wildcard `*` (любые руны, включая `/`) и `?` (одна руна) с
  линейным жадным алгоритмом (исчерпывающий property-тест против рекурсивного эталона — 85 995 пар);
  `simple_only` отсекает команды с `; | & > <` `` ` `` переносами строк, `(` `)` `@` `{` `}` (включая
  PowerShell-подвыражения `(...)`/`@(...)` и `$(`). `Manager` (потокобезопасный,
  один на `Runtime`): сессионные гранты в памяти по `sessionID`+точному вызову, никогда не перекрывают `deny`,
  кап 2000 грантов на сессию, `ClearSessionGrants`; `SafePreset` (`self_reset` deny, `shell_exec` ask, простые
  `go build/vet/test/list*` и `git status/diff/log/show*` с `simple_only` allow, но опасные флаги `-exec`,
  `-toolexec`, `--exec`, `--toolexec`, `--ext-diff`, `--textconv` после пробела/табуляции перекрываются
  обратно в `ask`; файловые тулы/mcp allow).
- **Интеграция (`internal/tools`, `internal/agent`, `internal/app`)**: `ToolContext.AskPermission` +
  `PermissionRequest`/`PermissionDecision` (`once`/`session`/`deny`); `RunOptions.AskPermission` (только
  primary-ход полноэкранного TUI; `delegate` детям не передаёт); `composePermissionHook` оборачивает внешний
  `BeforeToolCall` (allow вызывает его; deny блокирует с `terminate=false`; ask без колбэка — безопасный
  `Error: Blocked` с локализованной причиной; ask с колбэком — сводка без секретов через
  `security.MaskURLSecrets` + усечение, `once`/`session`/`deny`, ошибка/неизвестный ответ/отмена = deny;
  `session` вызывает `Manager.GrantSession`). Ключ `permissions_policy` в `settings`:
  `Runtime.LoadPermissionsPolicy`/`SavePermissionsPolicy` (чтение только существующей `ares.db`, пусто = allow
  all; валидация до записи; живое применение к общему `Manager`, включая уже идущий ход; битый JSON →
  `Load` возвращает ошибку, менеджер деградирует в пустую политику), `Runtime.NewAgentSystem` передаёт
  `Permissions`. Новые i18n-ключи `agent.perm*`/`tui.perm.*` в en и ru.
- **Полноэкранный TUI (`permission_ui.go`, `permissions_menu.go`, `dialog.go`, `app.go`, `parallel.go`)**:
  канал `permRequests` принимается только в главном `select` (не в `drain`/`flushEvents`), очередь
  `permQueue` обслуживается по одному модальному `selectDialog` через `pumpPermissionDialog` (вызывается
  также каждый виток главного цикла рядом с `maybeOpenQuestionDialog`); сводка вызова показывается в новом
  поле `selectDialog.bodyLines` (перенос по ширине, до 8 строк, `sanitizeText`; при `nil` рендер прежний);
  пункты «Разрешить один раз» (по умолчанию), «Разрешить на эту сессию», «Запретить»; Esc и Ctrl+C = запрет;
  устаревшие запросы завершённых/неизвестных ходов сразу получают deny без диалога; `cancelTurn`/
  `finishSessionTurn` отклоняют очередь сессии и закрывают её открытый диалог; горутина колбэка работает
  только с локальными копиями каналов (без гонок). `/settings` → «Разрешения»: безопасный пресет, сброс по
  умолчанию, `read_only_shell` (reviewer/plan), сброс запомненных грантов, быстрые базовые правила для
  `shell_exec`, `edit`, `self_write`, `workspace_write`, `self_reset`, `mcp_*`. Новых слэш-команд нет —
  встроенных по-прежнему 14; число встроенных агентов — 7.
- **Импорт OpenCode (`internal/app/opencode_import.go`)**: новые секретные маркеры имён заголовков
  `subscription-key`/`functions-key`/`rapidapi-key`; значение — чистый шаблон только если после вырезания
  `${...}`/`{env:...}`/`{apiKey}` и отбрасывания пробелов/разделителей и слов схем `Bearer`/`Basic`/`Token`/
  `Digest`/`Negotiate`/`NTLM` не осталось ни одного фрагмента — смешанные значения вроде
  `Bearer sk-literal-123456789 ${TOKEN}` и `Bearer ${TOKEN} sk-short` пропускаются с предупреждением и не
  попадают в `models.json`/превью.
- **Раунд 1 ревью (блокеры безопасного пресета и гонка `settings.Open`)**: `simple_only` блокирует также
  `(`, `)`, `@`, `{`, `}`; `SafePreset` перекрывает auto-allow в `ask` для `-exec`/`-toolexec`/`--exec`/
  `--toolexec`/`--ext-diff`/`--textconv` (пробел или табуляция перед флагом, last-match-wins); `Rule.Role`
  матчится без учёта регистра, проверка `shell_exec` для `simple_only`/`read_only_shell` — без учёта
  регистра; `settings.Open` сериализует инициализацию схемы (`openDDLmu`) и повторяет идемпотентные DDL
  до 8 раз с паузами 25..175 мс на `SQLITE_BUSY`/`database is locked` (тексты ошибок-обёрток прежние);
  сквозные тесты на PowerShell `(...)` с реальным `shell_exec` и на опасные флаги до вызова `Execute`.
- **Тесты и документация**: `internal/permissions/{policy,manager}_test.go`,
  `internal/agent/permission_hook_test.go`, `internal/app/{permissions_runtime,opencode_import_mixed}_test.go`,
  `internal/interfaces/tui/permission_ui_test.go`; обновлены `docs/en|ru/{config,tui,cli-rpc}.md`,
  `docs/en/{agent,architecture,testing}.md`, `readme.md`, `AGENTS.md`.

### English
- **`internal/permissions` package (stdlib only)**: `Policy{Rules []Rule, ReadOnlyShell}` with rule fields
  `tool`/`role`/`match`/`action`/`simple_only`; `Validate` (≤200 rules, non-empty `tool`, `action` ∈
  allow/ask/deny, `simple_only` only on `shell_exec`, `read_only_shell` ∈ allow/ask/deny); `Evaluate` — initial
  `allow` (`read_only_shell` for `shell_exec` of `reviewer`/`plan`/`explore`), then rules in order with the
  last match winning; wildcards `*` (any runes including `/`) and `?` (one rune) via a linear greedy matcher
  (exhaustive property test against the recursive reference — 85,995 pairs); `simple_only` rejects commands
  containing `; | & > <` backtick, newlines, `(`, `)`, `@`, `{`, `}` (including PowerShell `(...)`/`@(...)`
  subexpressions and `$(`). `Manager` (thread-safe, one per `Runtime`): in-memory
  session grants keyed by `sessionID` + exact call, never override `deny`, capped at 2000 grants per session,
  `ClearSessionGrants`; `SafePreset` (`self_reset` deny, `shell_exec` ask, simple
  `go build/vet/test/list*` and `git status/diff/log/show*` with `simple_only` allow, but dangerous flags
  `-exec`, `-toolexec`, `--exec`, `--toolexec`, `--ext-diff`, `--textconv` after a space/tab are overridden
  back to `ask`; file tools/mcp allow).
- **Integration (`internal/tools`, `internal/agent`, `internal/app`)**: `ToolContext.AskPermission` +
  `PermissionRequest`/`PermissionDecision` (`once`/`session`/`deny`); `RunOptions.AskPermission` (primary
  fullscreen TUI turn only; `delegate` children never get it); `composePermissionHook` wraps the external
  `BeforeToolCall` (allow calls it; deny blocks with `terminate=false`; ask without a callback gives a safe
  `Error: Blocked` with a localized reason; ask with a callback sends a secret-free summary via
  `security.MaskURLSecrets` + truncation and handles `once`/`session`/`deny`, error/unknown/cancel = deny;
  `session` calls `Manager.GrantSession`). `settings` key `permissions_policy`:
  `Runtime.LoadPermissionsPolicy`/`SavePermissionsPolicy` (reads an existing `ares.db` only, empty = allow
  all; validation before write; live apply to the shared `Manager`, including a running turn; corrupt JSON →
  `Load` returns an error while the manager degrades to an empty policy), `Runtime.NewAgentSystem` passes
  `Permissions`. New i18n keys `agent.perm*`/`tui.perm.*` in en and ru.
- **Fullscreen TUI (`permission_ui.go`, `permissions_menu.go`, `dialog.go`, `app.go`, `parallel.go`)**:
  `permRequests` is accepted only in the main `select` (never in `drain`/`flushEvents`); `permQueue` is served
  one modal `selectDialog` at a time via `pumpPermissionDialog` (also called every main-loop iteration next to
  `maybeOpenQuestionDialog`); the call summary is shown in the new `selectDialog.bodyLines` field
  (word-wrapped, up to 8 lines, `sanitizeText`; `nil` keeps the old render); choices "Allow once" (default),
  "Allow on this session", "Deny"; Esc and Ctrl+C mean deny; stale requests of finished/unknown turns are
  denied immediately without a dialog; `cancelTurn`/`finishSessionTurn` reject that session's queue and close
  its open dialog; the callback goroutine uses only local channel snapshots (race-free). `/settings` →
  "Permissions": safe preset, reset to default, `read_only_shell` (reviewer/plan), clear remembered grants,
  quick basic rules for `shell_exec`, `edit`, `self_write`, `workspace_write`, `self_reset`, `mcp_*`. No new
  slash commands — 14 built-ins stay; built-in agents stay at 7.
- **OpenCode import (`internal/app/opencode_import.go`)**: new secret header markers
  `subscription-key`/`functions-key`/`rapidapi-key`; a value is a pure template only if removing
  `${...}`/`{env:...}`/`{apiKey}` and dropping whitespace/separators and the scheme words
  `Bearer`/`Basic`/`Token`/`Digest`/`Negotiate`/`NTLM` leaves nothing — mixed values like
  `Bearer sk-literal-123456789 ${TOKEN}` and `Bearer ${TOKEN} sk-short` are skipped with a warning and never
  reach `models.json`/preview.
- **Review round 1 (safe-preset blockers and `settings.Open` race)**: `simple_only` also blocks `(`, `)`,
  `@`, `{`, `}`; `SafePreset` overrides auto-allow back to `ask` for `-exec`/`-toolexec`/`--exec`/`--toolexec`/
  `--ext-diff`/`--textconv` (space or tab before the flag, last-match-wins); `Rule.Role` matches
  case-insensitively and the `shell_exec` check for `simple_only`/`read_only_shell` is case-insensitive;
  `settings.Open` serializes schema init (`openDDLmu`) and retries idempotent DDL up to 8 times with
  25..175 ms backoff on `SQLITE_BUSY`/`database is locked` (error wrapper texts unchanged); end-to-end tests
  cover a PowerShell `(...)` command on real `shell_exec` and dangerous flags blocked before `Execute`.
- **Tests and docs**: `internal/permissions/{policy,manager}_test.go`,
  `internal/agent/permission_hook_test.go`, `internal/app/{permissions_runtime,opencode_import_mixed}_test.go`,
  `internal/interfaces/tui/permission_ui_test.go`; updated `docs/en|ru/{config,tui,cli-rpc}.md`,
  `docs/en/{agent,architecture,testing}.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-28 — Проверка подключения провайдера, импорт opencode.json, резервные модели (`fallback`) и правки ревью v0.0.0.50
## 2026-12-28 — Provider connection probe, opencode.json import, fallback models and v0.0.0.50 review fixes

### Русский
- **Хранилище (`internal/storage`)**: `fastLeafParentLocked` при пустом `LeafID` принимает envelope только
  без префикса `legacy-` (иначе `okFast=false` — полное чтение `readEntriesLocked`, без ложного
  `ParentID`); ошибка сериализации `entry.Kind=="message"` снова `не удалось сериализовать сообщение: %w`,
  остальные — `%s`. Тест `TestFastAppendLegacyPrefixedEnvelopeFallsBack`. Уточнено описание в
  `docs/en/architecture.md`.
- **Проверка провайдера (`internal/app/provider_probe.go`)**: `Runtime.ProbeProvider(ctx, providerID, model)`
  — живой минимальный запрос, переиспользующий `probeSelfConfigModel` (`MaxTokens: 8`, таймаут ≤60 с);
  ключ только проверяемого провайдера через `ResolveRoleAPIKey` (`"probe"`), результат
  `ProviderProbeResult{ProviderID, Provider, Model, BaseURL, OK, LatencyMs, Error, KeySource, KeyName,
  KeyHint}`; `BaseURL`/`Error` очищены `security.Redact`+`MaskURLSecrets`, в UI/ошибках только имя/env-имя/
  `…last4`, без секретов. TUI: пункт «Проверить подключение…» в действиях провайдера (`providers_probe_tui.go`),
  выбор модели (или default при пустом списке), фоновая горутина через буферизованный канал (1),
  `providerProbeSeq`-инвалидация, `pollProviderProbe()` в главном цикле, `defer a.cancelProviderProbe()`;
  ожидание — `openSelect` с отменой (Esc/Enter отменяет HTTP-запрос и возвращает в действия), результат —
  `openInfo`. Тесты `internal/app/provider_probe_test.go` (`TestProbeProviderUsesOwnBucketKeyAndMasksErrors`,
  `TestProbeProviderEnvKeyAndCancel`) и `internal/interfaces/tui/providers_probe_test.go`
  (`TestProviderProbeMenuItemAndSuccess`, `TestProviderProbeCancelInvalidatesLateResult`).
- **Импорт OpenCode (`internal/app/opencode_import.go`, `internal/providers/models_file_write.go`)**:
  `PreviewOpenCodeImport(path)` читает JSONC (`stripJSONC`: `//`/`/* */` и висячие запятые вне строк, лимит
  8 МиБ, обычный файл) и возвращает `OpenCodeImportPlan` (провайдеры, предупреждения, sha256 источника,
  приватные патчи/ключи) без записи; `ApplyOpenCodeImport(plan)` отвергает изменённый файл, мержит поля
  через `providers.BuildMergedModelsJSON` (поле-в-поле поверх сырых объектов, неизвестные поля/верхние ключи
  сохраняются, валидация `applyModelsData` — тот же путь, что у `Load`, `ExistingProviderFields`,
  `ValidProviderID`), атомарно пишет `models.json` (0600, откат при ошибке), литеральные `apiKey` сохраняет
  только зашифрованно в `provider_keys` через `SaveProviderKey` и вызывает `RefreshProviderKeys`.
  `{env:VAR}`-ключи → `keyEnvs` (мерж), `{env:VAR}` в заголовках → `${VAR}`, литеральные секретные заголовки
  (`Authorization`/`api-key`/`apikey`/`x-api-key`) и `{file:...}` не переносятся (предупреждения); `cost`
  копируется как USD за 1 млн токенов (единицы OpenCode/models.dev); `npm` с `anthropic` (или id
  `anthropic`) → `api: anthropic`, иначе `openai`; `defaultModel` из верхнего `"model"` (`<ocID>/<model>`)
  или первая отсортированная модель (без моделей — существующий/встроенный default); коллизии id
  санитайзятся (`custom`→`custom-import`, `-2`…). TUI: пункт «Импорт из
  OpenCode (opencode.json)…» (`providers_import_tui.go`), путь с дефолтом из существующих
  `<workspace>/opencode.json`, `<root>/opencode.json`, `~/.config/opencode/opencode.json`; превью `openSelect`
  без секретов (сводка, провайдеры, предупреждения), «Отмена»/Esc ничего не меняет, «Импортировать»
  применяет и возвращает обновлённый список провайдеров. Тесты
  `internal/providers/models_file_write_test.go`, `internal/app/opencode_import_test.go`
  (`TestOpenCodeImportPreviewApplyAndKeys`, `TestStripJSONC`, `TestPreviewOpenCodeImportNoSideEffectsAndChangedFile`),
  `internal/interfaces/tui/providers_probe_test.go` (`TestProvidersListHasImportOpenCodeAndImportFlow`).
- **Резервные модели (`internal/roles`, `internal/agent`)**: `agents.json` `fallback` у агента (до 8 строк
  `"пресет/модель[#effort]"` или `"модель[#effort]"`; валидация при загрузке, ошибки
  `roles.error.agentFallbackTooLong`/`presetNotFound`/`agentThinking`, вложенных fallback нет), сохраняется
  при `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent`, доступен как `RoleConfig.FallbackModels`;
  `roles.ResolveFallbackModels` очищает ключи. `AgentSystem.buildFallbackLLMs` пропускает дубликат основной
  модели и `NeedsKey` без ключа (без `LLMFactory`), резолвит ключ каждого кандидата через `s.resolveAPIKey`
  (своя корзина/endpoint; без резолвера — только тот же endpoint) и регистрирует его. `RunAgent`:
  `callWithLLM` вместо `callLLM`, `[]FallbackLLM`, `EventFallback` (`type: "fallback"`, `message` = безопасная
  метка, `OK: true`); переключение `activeLLM/Provider/Model/Effort` внутри того же хода (без второго
  сообщения пользователя) только при `err != nil && !fallbackSwitched && len(Fallbacks) > 0 &&
  ctx.Err() == nil && !primaryEmitted && isFallbackEligibleError(err)` (429/5xx/сеть/таймаут/401/403/404;
  не 400, не overflow, не отмена), ретраев кандидата ≤`min(MaxRetries, 2)`; успешный кандидат остаётся до
  конца хода, usage пишется на него, при провале всех возвращается исходная ошибка primary. Событие
  `fallback` печатается в TUI (`tui.eventFallback`) и CLI (`event.fallback`), RU/EN ключи i18n.
  Тесты `internal/roles/fallback_test.go`, `internal/agent/fallback_test.go`,
  `internal/app/fallback_e2e_test.go` (2 httptest-сервера: A всегда 503, B SSE-текст; проверка ключей
  каждого провайдера, одного user-сообщения, пропуска кандидата без ключа при `needsKey: true`).
- **Доработка раунда 1 (B1–B3, ревью)**: TUI-цикл не уходит в `continue` при `providerProbeCh != nil`, поэтому
  результат фоновой пробы появляется без нажатий (e2e `TestProviderProbeResultAppearsWithoutKeysInFullscreen`);
  ключ `fallback` резолвится `Runtime.ResolveFallbackKey`/`resolveRoleKeyOpts`: `ResolveFallbackModels` очищает
  `APIKeyEnv`, кандидат на том же endpoint наследует ключ роли (включая `api_key_env`/`ARES_<ROLE>_API_KEY`),
  на другом — глобальный env/свой бакет/`KeyEnvList()` без ролевого env-ключа (`fallback_key_e2e_test.go`);
  литеральные секретные заголовки определяет `isSecretHeaderName` (подстроки `authorization`/`api-key`/
  `api_key`/`apikey`/`token`/`secret`/`cookie`/`password`/`private-key`/`privatekey`, шаблоны
  `${VAR}`/`{apiKey}` разрешены); `OpenCodeImportPlan.String()`/`GoString()` не печатают `dbKeys`; превью
  импорта выводит имя провайдера/заголовка в начале полной строки `Label` (читаемо на ширине 100); проба
  применяет `providers.ResolveModelRuntimeSettings` (`headers`/`bearerAuth`/`maxTokensField`/...) — провайдеры
  с авторизацией только через заголовок проходят пробу; web `app.js` показывает событие `fallback`.
- **Документация**: `docs/en/config.md`, `docs/ru/config.md`, `docs/en/tui.md`, `docs/ru/tui.md`,
  `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`, `docs/en/agent.md`, `docs/en/architecture.md`, `readme.md`,
  `AGENTS.md` (сокращён под бюджет: LF-blob ≤ 32 500 байт, все прежние backtick-токены сохранены).

### English
- **Storage (`internal/storage`)**: with an empty `LeafID`, `fastLeafParentLocked` accepts an envelope only
  when its id has no `legacy-` prefix (otherwise `okFast=false` — full `readEntriesLocked`, no false
  `ParentID`); serialization errors for `entry.Kind=="message"` are `не удалось сериализовать сообщение: %w`
  again, others use `%s`. Test `TestFastAppendLegacyPrefixedEnvelopeFallsBack`. `docs/en/architecture.md`
  updated.
- **Provider probe (`internal/app/provider_probe.go`)**: `Runtime.ProbeProvider(ctx, providerID, model)` is a
  live minimal request reusing `probeSelfConfigModel` (`MaxTokens: 8`, timeout ≤60 s); the key is the probed
  provider's own via `ResolveRoleAPIKey` (`"probe"`); returns
  `ProviderProbeResult{ProviderID, Provider, Model, BaseURL, OK, LatencyMs, Error, KeySource, KeyName,
  KeyHint}` with `security.Redact`+`MaskURLSecrets` on URL/error and only name/env name/`…last4` in UI and
  errors (never secrets). TUI: "Check connection…" in provider actions (`providers_probe_tui.go`), model
  picker (default when empty), background goroutine via a buffered channel (1), `providerProbeSeq`
  invalidation, `pollProviderProbe()` in the main loop, `defer a.cancelProviderProbe()`; waiting `openSelect`
  with cancel (Esc/Enter cancels the HTTP request and returns to actions), result `openInfo`. Tests
  `internal/app/provider_probe_test.go`, `internal/interfaces/tui/providers_probe_test.go`.
- **OpenCode import (`internal/app/opencode_import.go`, `internal/providers/models_file_write.go`)**:
  `PreviewOpenCodeImport(path)` parses JSONC (`stripJSONC`: `//`/`/* */` and trailing commas outside strings,
  8 MiB limit, regular file) into `OpenCodeImportPlan` (providers, warnings, source sha256, private
  patches/keys) without writes; `ApplyOpenCodeImport(plan)` rejects a changed source, merges fields via
  `providers.BuildMergedModelsJSON` (field-by-field over raw objects, unknown fields/top-level keys kept,
  validation through `applyModelsData` — the same path as `Load`; `ExistingProviderFields`,
  `ValidProviderID`), writes `models.json` atomically (0600, rollback on error), stores literal `apiKey`
  values only encrypted in `provider_keys` via `SaveProviderKey` and calls `RefreshProviderKeys`.
  `{env:VAR}` keys → `keyEnvs` (merged), `{env:VAR}` headers → `${VAR}`, literal secret headers
  (`Authorization`/`api-key`/`apikey`/`x-api-key`) and `{file:...}` are skipped with warnings; `cost` is
  copied as USD per 1M tokens (OpenCode/models.dev units); `npm` containing `anthropic` (or id `anthropic`)
  → `api: anthropic`, else `openai`; `defaultModel` from top-level `"model"` (`<ocID>/<model>`) or the first
  sorted model (with no models — existing/builtin default); id collisions sanitized
  (`custom`→`custom-import`, `-2`…). TUI: "Import from OpenCode (opencode.json)…"
  (`providers_import_tui.go`), path prefilled from an existing `<workspace>/opencode.json`,
  `<root>/opencode.json` or `~/.config/opencode/opencode.json`; secret-free `openSelect` preview (summary,
  providers, warnings), "Cancel"/Esc changes nothing, "Import" applies and reopens the refreshed providers
  list. Tests `internal/providers/models_file_write_test.go`, `internal/app/opencode_import_test.go`,
  `internal/interfaces/tui/providers_probe_test.go`.
- **Fallback models (`internal/roles`, `internal/agent`)**: `agents.json` per-agent `fallback` (max 8 specs
  `"preset/model[#effort]"` or `"model[#effort]"`; load-validated, errors
  `roles.error.agentFallbackTooLong`/`presetNotFound`/`agentThinking`, no nested fallback), preserved by
  `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent`, exposed as `RoleConfig.FallbackModels`;
  `roles.ResolveFallbackModels` clears keys. `AgentSystem.buildFallbackLLMs` skips a candidate equal to the
  primary and `NeedsKey` without a key (no `LLMFactory`), resolves each candidate's own key via
  `s.resolveAPIKey` (own bucket/endpoint; without a resolver only the same endpoint inherits) and registers
  it. `RunAgent`: `callWithLLM` replaces `callLLM`, `[]FallbackLLM`, `EventFallback` (`type: "fallback"`,
  `message` = safe label, `OK: true`); switch of `activeLLM/Provider/Model/Effort` inside the same turn (no
  second user message) only when `err != nil && !fallbackSwitched && len(Fallbacks) > 0 && ctx.Err() == nil &&
  !primaryEmitted && isFallbackEligibleError(err)` (429/5xx/network/timeout/401/403/404; not 400, not
  overflow, not cancel), candidate retries ≤`min(MaxRetries, 2)`; the first success sticks for the turn,
  usage records it, all-failed returns the original primary error. The `fallback` event is printed in TUI
  (`tui.eventFallback`) and CLI (`event.fallback`), RU/EN i18n keys. Tests `internal/roles/fallback_test.go`,
  `internal/agent/fallback_test.go`, `internal/app/fallback_e2e_test.go` (two httptest servers: A always 503,
  B SSE text; per-provider key checks, one user message, keyless `needsKey: true` candidate skipped).
- **Round 1 fixes (B1–B3, review)**: the TUI loop no longer `continue`s while `providerProbeCh != nil`, so the
  background probe result appears without key presses
  (`TestProviderProbeResultAppearsWithoutKeysInFullscreen`); the fallback key is resolved by
  `Runtime.ResolveFallbackKey`/`resolveRoleKeyOpts`: `ResolveFallbackModels` clears `APIKeyEnv`, a candidate on
  the same endpoint inherits the role key (including `api_key_env`/`ARES_<ROLE>_API_KEY`), another endpoint
  uses global env/its own bucket/`KeyEnvList()` without the role env key (`fallback_key_e2e_test.go`); literal
  secret headers are detected by `isSecretHeaderName` (substrings `authorization`/`api-key`/`api_key`/
  `apikey`/`token`/`secret`/`cookie`/`password`/`private-key`/`privatekey`, templated `${VAR}`/`{apiKey}`
  kept); `OpenCodeImportPlan.String()`/`GoString()` never print `dbKeys`; import preview puts the
  provider/header name first in the full `Label` line (readable at width 100); the probe applies
  `providers.ResolveModelRuntimeSettings` (`headers`/`bearerAuth`/`maxTokensField`/...), so header-only auth
  providers probe OK; web `app.js` shows the `fallback` event.
- **Docs**: `docs/en/config.md`, `docs/ru/config.md`, `docs/en/tui.md`, `docs/ru/tui.md`,
  `docs/en/cli-rpc.md`, `docs/ru/cli-rpc.md`, `docs/en/agent.md`, `docs/en/architecture.md`, `readme.md`,
  `AGENTS.md` (trimmed under budget: LF blob ≤ 32 500 bytes, all previous backtick tokens preserved).

## 2026-12-28 — Быстрый листовой append в хранилище (без O(N²) перечитывания JSONL), лимит попыток межшаговой компакции и оценка токенов кириллицы/CJK
## 2026-12-28 — Fast leaf append in storage (no O(N²) JSONL rereads), mid-turn compaction attempt cap and Cyrillic/CJK token estimate

### Русский
- **Хранилище (`internal/storage`)**: горячие листовые append (`AddMessage`, `AddBranchSummary`,
  `AddModelChange`, `AddThinkingLevelChange`, `AddSessionInfo`, `ResetSessionModelOverrides`,
  `SwitchSessionRole`) больше не читают `.jsonl` целиком: `ParentID` и множество занятых ID берутся из
  меты сессии (`LeafID`/`LeafCleared`) и хвоста `.jsonl` не длиннее 256 КиБ (`appendTailWindow`,
  `fastLeafParentLocked` / `appendLeafEntryFastLocked`), без полного `readEntriesLocked`; новый ID —
  `newEntryID` по занятым ID хвоста. Любой нештатный случай (старый лист вне окна, legacy-строки,
  неизвестный `type`, пустой id, битая/невалидная строка, последняя строка длиннее окна, отсутствие
  полной строки в окне) уходит в точный fallback на прежний `readEntriesLocked` + `currentLeafID`, так что
  семантика `ParentID` идентична. Валидация существующих ID и чтения ветки (`SetSessionLeaf`,
  `SetEntryLabel`, `AddCompaction` с проверкой `first_kept_id`, fork/clone, `GetEntries`/
  `GetBranchEntries`/`GetMessages`) по-прежнему читают весь JSONL. Формат `.jsonl`/`.json`, `Sync()`/
  `fsync`, порядок локов `s.mu` → `storage.lock` и отсутствие побочных файлов не изменились.
  Счётчик `fullEntriesReads` (atomic) позволяет тестам детерминированно проверять «ноль полных чтений»
  на горячем пути. Локальный бенчмарк `BenchmarkAddMessageScaling` (Windows, AMD Ryzen 7 5800H, Go 1.27,
  предзаполненная сессия из N сообщений): на N=30000 — с ~242 мс до ~25 мс на `AddMessage` (≈10×) и с
  ~85 МБ до ~0,28 МБ аллокаций на запись; на N=10000 — ~100 мс → ~25 мс; на N=1000 — ~40 мс → ~31 мс
  (остаток — фиксированная цена `Sync()` JSONL и атомарной записи меты). Тесты:
  `fast_append_test.go` (ноль полных чтений, эквивалентность `ParentID`/истории, лист внутри/вне окна,
  legacy, пустой/битый `LeafID`, неизвестный `type`, пустой id, битый envelope, сообщение > окна),
  `TestCrossProcAddMessageNoLostUpdates` (3 процесса × 20 `AddMessage` в одну сессию через `storage.lock`:
  все 60 записей, линейная цепочка `ParentID`, уникальные ID, каждая строка JSONL валидна),
  `bench_test.go` (`BenchmarkAddMessageScaling`, обычным `go test` не запускается).
- **Межшаговая авто-компакция (`internal/agent/system.go`)**: в `midTurnPrepare` добавлен счётчик попыток
  `midTurnAttempts` — не больше 3 попыток межшагового сжатия за ход в сумме, включая неудачные сводки
  (раньше лимит считал только успешные сжатия, и при сломанной модели сводки падающий summary-вызов
  повторялся на каждом шаге). Ошибка сводки по-прежнему best-effort и не валит ход; условие повторного
  сжатия по росту контекста (`used > lastCompactTokens`) и лимит успешных сжатий сохранены. Тест
  `TestMidTurnAutoCompactionFailureAttemptsCapped`: ход из 12 шагов не падает, `StopMaxSteps`, ровно 3
  summary-вызова, 0 compaction-записей, полная несжатая история и парные tool-результаты.
- **Оценка токенов (`internal/agent/compaction.go`)**: `estimateTextTokens` — stdlib-эвристика без
  внешних токенизаторов: для чистого ASCII результат ровно прежний `(len+3)/4` (проверка байтов
  `>= 0x80`); для строк с non-ASCII — ASCII-часть по прежней формуле, CJK (Han/хирагана/катакана/
  хангыль) и эмодзи ≈1 токен/символ, прочий non-ASCII (кириллица и т.п.) ≈0,6 токена/символ,
  целочисленно в десятых долях токена, монотонно. Раньше кириллица занижалась в ~2.4 раза и компакция
  срабатывала поздно. Тесты `token_estimate_test.go` (ASCII, кириллица, CJK/эмодзи, смешанный текст и
  монотонность); существующие тесты `internal/agent` не изменялись и проходят.
- **Документация**: `AGENTS.md` (горячий append, лимит попыток компакции, оценка токенов; размер
  ≤ 32550 байт), `docs/en/architecture.md`, `docs/en|ru/sessions.md`, `docs/en/agent.md`,
  `docs/en/testing.md`, `changelog.md`.

### English
- **Storage (`internal/storage`)**: hot leaf appends (`AddMessage`, `AddBranchSummary`, `AddModelChange`,
  `AddThinkingLevelChange`, `AddSessionInfo`, `ResetSessionModelOverrides`, `SwitchSessionRole`) no longer
  read the whole `.jsonl`: `ParentID` and the occupied-ID set come from session metadata (`LeafID`/
  `LeafCleared`) and at most the last 256 KiB of `.jsonl` (`appendTailWindow`, `fastLeafParentLocked` /
  `appendLeafEntryFastLocked`), with no full `readEntriesLocked`; the fresh ID is `newEntryID` over the
  tail IDs. Any non-standard case (stale leaf outside the window, legacy lines, unknown `type`, empty id,
  broken/invalid line, last line longer than the window, no complete line in the window) falls back to the
  exact old `readEntriesLocked` + `currentLeafID`, so `ParentID` semantics are identical. Existing-ID
  validation and branch reads (`SetSessionLeaf`, `SetEntryLabel`, `AddCompaction` `first_kept_id` check,
  fork/clone, `GetEntries`/`GetBranchEntries`/`GetMessages`) still read the whole JSONL. `.jsonl`/`.json`
  formats, `Sync()`/`fsync`, lock order `s.mu` → `storage.lock` and the absence of sidecar files are
  unchanged. The atomic `fullEntriesReads` counter lets tests assert zero full reads on the hot path.
  Local benchmark `BenchmarkAddMessageScaling` (Windows, AMD Ryzen 7 5800H, Go 1.27, session seeded with
  N messages): at N=30000 ~242 ms → ~25 ms per `AddMessage` (≈10×) and ~85 MB → ~0.28 MB allocations per
  call; at N=10000 ~100 ms → ~25 ms; at N=1000 ~40 ms → ~31 ms (the rest is the fixed cost of JSONL
  `Sync()` and the atomic meta write). Tests: `fast_append_test.go` (zero full reads, identical
  `ParentID`/history, leaf inside/outside the window, legacy, empty/broken `LeafID`, unknown `type`, empty
  id, malformed envelope, message larger than the window), `TestCrossProcAddMessageNoLostUpdates` (3
  processes × 20 `AddMessage` into one session via `storage.lock`: all 60 entries, linear `ParentID`
  chain, unique IDs, every JSONL line valid), `bench_test.go` (`BenchmarkAddMessageScaling`, not run by
  plain `go test`).
- **Mid-turn auto-compaction (`internal/agent/system.go`)**: `midTurnPrepare` gains an attempt counter
  `midTurnAttempts` — at most 3 mid-turn compaction attempts per run in total, including failed summaries
  (previously only successful compactions counted, so a broken summary model retried the failing summary
  call on every step). Summary errors stay best-effort and never fail the turn; the growth re-fire
  condition (`used > lastCompactTokens`) and the successful-compaction cap are kept. Test
  `TestMidTurnAutoCompactionFailureAttemptsCapped`: a 12-step turn succeeds (`StopMaxSteps`), exactly 3
  summary calls, 0 compaction entries, full uncompacted history with paired tool results.
- **Token estimate (`internal/agent/compaction.go`)**: `estimateTextTokens` is a stdlib heuristic with no
  external tokenizer: for pure ASCII the result is exactly the old `(len+3)/4` (checks bytes `>= 0x80`);
  for strings with non-ASCII — the ASCII part by the old formula, CJK (Han/hiragana/katakana/Hangul) and
  emoji ≈1 token/rune, other non-ASCII (Cyrillic etc.) ≈0.6 token/rune, integer arithmetic in tenths of a
  token, monotonic. Cyrillic used to be underestimated ~2.4× so compaction fired too late. Tests in
  `token_estimate_test.go` (ASCII, Cyrillic, CJK/emoji, mixed text and monotonicity); existing
  `internal/agent` tests are unchanged and pass.
- **Docs**: `AGENTS.md` (hot append, compaction attempt cap, token estimate; size ≤ 32550 bytes),
  `docs/en/architecture.md`, `docs/en|ru/sessions.md`, `docs/en/agent.md`, `docs/en/testing.md`,
  `changelog.md`.

---

## 2026-12-28 — Снимки настроек в RPC/TUI, `Retry-After` и джиттер ретраев, компакция с тулами и между шагами, отмена поиска и `ares run -`
## 2026-12-28 — Settings snapshots in RPC/TUI, `Retry-After` and retry jitter, tool-aware and mid-turn compaction, search cancellation and `ares run -`

### Русский
- **Снимки настроек (RPC/TUI)**: `rpc.go` (`state`, `handleSetModel`, `sessionTitle`, `handleNewSession`,
  `handlePrompt`, `runRPCWith`), `modes.go` (`buildRuntime`) и горячие чтения TUI (`providers_menu.go`,
  `app.go`, `context.go`, `agent.go`) берут один `Runtime.SnapshotSettings()` вместо прямых
  `rt.Config`/`rt.Roles`/`rt.Primary`/`rt.Env`; в `providers_menu.go` добавлен
  `sessionEffectiveRoleForSnapshot`, кэш `sessionEffectiveModel` ключуется по указателям
  `rs.Roles`/`rs.Primary`. Диалоги TUI (`menu.go`, `trial_ui.go`, большая часть `agent.go`) не менялись.
- **Ретраи LLM (`internal/llm`, `internal/agent`)**: `llm.HTTPError` экспортирует `StatusCode` и
  `RetryAfter` (плюс `NewHTTPError`), `Retry-After` парсится из секунд или HTTP-даты
  (`retryAfterDuration`, кап 120 с; невалид/прошлое/переполнение → 0); прежний текст
  `LLM: HTTP ...` и маскирование URL/секретов сохранены для всех 4 путей (OpenAI/Anthropic × Chat/Stream).
  Задержка повтора — `computeRetryDelay`: экспонента от `RetryDelay` (кап 30 с) + джиттер 0..20%;
  `Retry-After` больше backoff побеждает (без лишнего джиттера), общий кап 120 с; отмена контекста
  мгновенно прерывает ожидание. `isTransientLLMError` дополнительно распознаёт `rate_limit_error`,
  `overloaded_error`, `bad gateway`, `service unavailable`/`service_unavailable`, `internal server error`,
  `upstream error`/`upstream connect`, `econnreset`, `socket hang up`, `tls handshake timeout`,
  `i/o timeout`; ошибки контекста по-прежнему не ретраятся.
- **Компакция (`internal/agent`)**: оценка истории учитывает `Message.RawContent`; `maybeAutoCompact(...,
  extraTokens...)` и `estimateToolDefsTokens` учитывают JSON-схемы тулов. `CompactSession` выравнивает
  `cutIdx` назад к assistant с `tool_calls`, если граница `first_kept_id` попадала на `role:"tool"`
  (или вперёд, если упёрлась в начало) — сохранённая история не начинается с осиротевшего tool-результата.
  Межшаговая авто-компакция в `AgentSystem.Run` через `PrepareRequest` (`midTurnPrepare`): для сессий
  хранилища, со второго запроса хода, при оценке сообщений запроса с system prompt и схемами тулов
  выше порога; повторно — только когда оценка снова выросла относительно значения сразу после
  прошлого сжатия, но не больше 3 сжатий за ход; ошибки не валят ход.
- **Поиск и чтение (`internal/tools/builtin`)**: `grep`/`glob` проверяют `ctx` (в начале, на каждом файле,
  каждые 64 строки и после обхода) и возвращают `context.Canceled`; `readFileTool` принимает `ctx` и тоже
  проверяет отмену (`self_read`/`workspace_read`). Пометка `max_results` появляется только при реальном
  превышении лимита: ровно N результатов выводятся без пометки, (N+1)-е — с пометкой и не выводятся.
- **CLI (`internal/cli`)**: `ares run -` (ровно один позиционный `-`, без `--task-file`) читает задачу из
  stdin (`readTaskFromStdin`, trim, лимит 16 МиБ; превышение — `cli.error.stdinTooLarge`, ошибка чтения —
  `cli.error.stdinRead`, пустой ввод — `cli.error.taskRequired`); обновлены `cli.help` и справка.
- **Тесты и документация**: `internal/llm/retry_after_test.go`, `internal/agent/retry_delay_test.go`,
  `internal/agent/context_compaction_test.go`, `internal/tools/builtin/search_ctx_test.go`,
  `internal/cli/stdin_task_test.go`; обновлены `docs/en|ru/{agent,config,sessions,cli-rpc}.md`,
  `docs/en/architecture.md`, `readme.md`, `AGENTS.md`.

### English
- **Settings snapshots (RPC/TUI)**: `rpc.go` (`state`, `handleSetModel`, `sessionTitle`, `handleNewSession`,
  `handlePrompt`, `runRPCWith`), `modes.go` (`buildRuntime`) and TUI hot reads (`providers_menu.go`,
  `app.go`, `context.go`, `agent.go`) take one `Runtime.SnapshotSettings()` instead of raw
  `rt.Config`/`rt.Roles`/`rt.Primary`/`rt.Env`; `providers_menu.go` adds `sessionEffectiveRoleForSnapshot`
  and the `sessionEffectiveModel` cache is keyed by the `rs.Roles`/`rs.Primary` pointers. TUI dialogs
  (`menu.go`, `trial_ui.go`, most of `agent.go`) are untouched.
- **LLM retries (`internal/llm`, `internal/agent`)**: `llm.HTTPError` exports `StatusCode` and `RetryAfter`
  (plus `NewHTTPError`); `Retry-After` is parsed from seconds or an HTTP date (`retryAfterDuration`, cap
  120 s; invalid/past/overflow → 0); the old `LLM: HTTP ...` text and URL/secret masking are preserved for
  all 4 paths (OpenAI/Anthropic × Chat/Stream). Retry delay — `computeRetryDelay`: `RetryDelay` exponential
  backoff (cap 30 s) + 0..20% jitter; a larger `Retry-After` wins (no extra jitter), overall cap 120 s;
  context cancel interrupts the wait immediately. `isTransientLLMError` also recognizes `rate_limit_error`,
  `overloaded_error`, `bad gateway`, `service unavailable`/`service_unavailable`, `internal server error`,
  `upstream error`/`upstream connect`, `econnreset`, `socket hang up`, `tls handshake timeout`,
  `i/o timeout`; context errors are still never retried.
- **Compaction (`internal/agent`)**: the history estimate now counts `Message.RawContent`;
  `maybeAutoCompact(..., extraTokens...)` and `estimateToolDefsTokens` count tool JSON schemas.
  `CompactSession` aligns `cutIdx` back to the `assistant` with `tool_calls` when the `first_kept_id`
  boundary landed on `role:"tool"` (or forward if the walk hits its start) — kept history never begins with
  an orphan tool result. Mid-turn auto-compaction in `AgentSystem.Run` via `PrepareRequest`
  (`midTurnPrepare`): stored sessions only, from the second request of a turn, when the request messages
  estimate including the system prompt and tool schemas exceeds the threshold; it repeats only when the
  estimate has grown again past its post-compaction value, at most 3 compactions per turn; errors never
  fail the turn.
- **Search and reads (`internal/tools/builtin`)**: `grep`/`glob` check `ctx` (at entry, per file, every 64
  lines and after the walk) and return `context.Canceled`; `readFileTool` takes `ctx` and checks
  cancellation too (`self_read`/`workspace_read`). The `max_results` note appears only on actual overflow:
  exactly N results print without a note, the (N+1)-th triggers the note and is not printed.
- **CLI (`internal/cli`)**: `ares run -` (exactly one positional `-`, no `--task-file`) reads the task from
  stdin (`readTaskFromStdin`, trimmed, cap 16 MiB; overflow → `cli.error.stdinTooLarge`, read errors →
  `cli.error.stdinRead`, empty input → `cli.error.taskRequired`); `cli.help` and usage updated.
- **Tests and docs**: `internal/llm/retry_after_test.go`, `internal/agent/retry_delay_test.go`,
  `internal/agent/context_compaction_test.go`, `internal/tools/builtin/search_ctx_test.go`,
  `internal/cli/stdin_task_test.go`; updated `docs/en|ru/{agent,config,sessions,cli-rpc}.md`,
  `docs/en/architecture.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-28 — Инструменты `edit`/`grep`/`glob`, пагинация чтения, защита shell/процессов, Ctrl+C Ctrl+O и CI `gofmt` + `-race`
## 2026-12-28 — `edit`/`grep`/`glob` tools, paged reads, shell/process hardening, Ctrl+C Ctrl+O and `gofmt` + `-race` CI

### Русский
- **Новые встроенные инструменты (`internal/tools/builtin`, `internal/roles`, `internal/app`)**: `edit`
  (точечная замена `old_string`/`new_string` в существующем файле; уникальность или `replace_all`;
  CRLF/LF и права файла сохраняются; бинарники и файлы >16 МиБ отклоняются; мьютекс на путь — разные
  файлы правятся параллельно, один файл — последовательно; корни: workspace → остальные workspace →
  корень ARES; тот же path guards) и `grep`/`glob` (только чтение, Go regexp и glob с `**`, пропуск
  `.git`/`node_modules`/бинарников/>8 МиБ, `max_results` с пометкой лимита, 0 совпадений — не ошибка).
  `BuiltinToolNames` дополнен `edit`/`grep`/`glob`; `readTools` += `grep`/`glob`, `workerTools` += `edit`;
  `isReadOnlyRole` (`plan`/`reviewer`) запрещает `edit` в коде. Промпты ролей (RU/EN) подсказывают
  `edit`/`grep`/`glob` вместо перезаписи целых файлов и поиска через shell; `self_reset` — только в
  ветке эволюции.
- **Чтение и запись (`self_read`/`workspace_read`, `self_write`/`workspace_write`, `edit`)**: чтение
  потоковое, до 1000 строк / 30 000 символов тела за вызов, продолжение `start_line`, без ошибки
  «диапазон слишком большой»; NUL-бинарники отклоняются; запись сохраняет права существующего файла
  (новые — 0644).
- **Shell и процессы (`shell_exec`, `internal/selfupdate`)**: `maxShellOutput` = 30 000; ошибка таймаута
  явно содержит `timeout_ms` и вывод; отмена помечается; PowerShell на Windows отключает прогресс-бары
  (`$ProgressPreference='SilentlyContinue'`); буфер stdout/stderr ограничен 4 МиБ на поток (первые
  512 КиБ + последние 3.5 МиБ) — защита от OOM; на Unix процессы запускаются в своей группе (`Setpgid`)
  и таймаут/отмена убивают всю группу с fallback `p.Kill()`. `self_reset`/`Manager.Reset` запрещены на
  `main`/`master` (detached HEAD разрешён).
- **Отмена и частичный ответ (`internal/agent`, `internal/cli`, TUI)**: при отмене хода `RunAgent`
  сохраняет уже сгенерированный текст обычным `assistant`-сообщением (через `security.Redact` после
  склейки дельт, без `ToolCalls` и `RawContent`, без дубля события) — следующий ход продолжает с
  осмысленной историей. `ares run` использует `signal.NotifyContext` (Ctrl+C/SIGTERM → штатная отмена,
  exit code 1); построчный TUI отменяет Ctrl+C/SIGTERM только текущий ход (свежий контекст на
  следующий), вне хода Ctrl+C завершает как раньше.
- **Полноэкранный TUI (`render.go`, `app.go`, `parallel.go`)**: тул-блоки хранят полные аргументы и
  результаты и помечаются `[role]`; `Ctrl+O` переключает подробный вывод (полные аргументы с
  pretty-print JSON и результаты, до 20 000 рун на блок с пометкой, в свёрнутом режиме — прежние
  200/400 рун; escape-последовательности чистятся в обоих режимах; в диалогах `Ctrl+O` не переключает,
  в дереве сессий сохраняет фильтр). Число встроенных команд TUI остаётся 14.
- **CI и репозиторий**: `.gitattributes` (`*.go text eol=lf`); в `test-ubuntu` добавлен шаг `gofmt -l .`
  (базовая неформатированность `internal/cli/trial_test.go` исправлена), новая джоба `test-race` на
  `ubuntu-latest` (`CGO_ENABLED=1` для `go test -race -count=1 ./...`). Обновлены `AGENTS.md`, `docs/`
  (RU/EN), `readme.md`; добавлены тесты (`edit_test.go`, `search_test.go`, `buffer_test.go`,
  `partial_cancel_test.go`, `verbose_tools_test.go`, матрица ролей, пагинация `self_test.go`).
- **Исправления по `-race`**: включённый в CI race detector нашёл и помог исправить две существующие
  гонки. (1) `AgentSystem`: `upgradeRootDir` читал/писал `s.Ctx.RootDir`/`WorkspaceDir` не целиком под
  `s.mu`, а параллельные `Run` читали `s.Ctx` без лока — теперь `upgradeRootDir` целиком под `s.mu`,
  чтения `s.Ctx` в `skillsPromptLine`/`Run` идут под локом или через единый согласованный снимок
  `toolContextSnapshot()` (кэши `repoDone`/`evolveDone`/`llms` — под `s.mu`); регрессия
  `internal/agent/ctxsync_test.go`. (2) Web: `settingsResponse` читал карту `s.rt.Env` уже ПОСЛЕ
  освобождения `settingsMu`, пока `PersistSettings` писал в неё — теперь снимок
  `runtimeSnapshot` под `settingsMu` копирует `Env` (и захватывает указатель `Roles`), а
  `settingsResponse`/проверка роли в `handleMessages` читают только снимок; регрессия
  `internal/interfaces/web/settings_concurrent_test.go`. Дополнительно синхронизация настроек `Runtime`
  вынесена в собственный `Runtime.settingsMu` и снимок `Runtime.SnapshotSettings()` (копия `Config` по
  значению, копия map `Env`, указатель `Roles`): `PersistSettings`/`RefreshProviderKeys`/`self_config`
  rollback пишут поля только под ним, а `NewAgentSystem` получает собственную `&cfgCopy` и копию `Env`
  (не `&r.Config`/`r.Env`) — закрывает гонку с `self_config apply` внутри параллельного хода и с
  web-снимками (`TestSettingsGetConcurrentWithSelfConfigApply`,
  `TestParallelSelfConfigApplyAndSnapshots`, `TestSnapshotSettingsIsolatedFromPersist`,
  `TestNewAgentSystemIsolatedFromPersist`); `repoPromptLine`/`evolutionPromptLine` больше не держат
  `s.mu` во время git-подпроцессов (double-check по неизменности `RootDir`).

### English
- **New built-in tools (`internal/tools/builtin`, `internal/roles`, `internal/app`)**: `edit` (targeted
  `old_string`/`new_string` replacement in an existing file; unique match or `replace_all`; CRLF/LF and file
  permissions preserved; binaries and files >16 MiB rejected; per-path mutex — different files edit in
  parallel, one file is serialized; roots: workspace → other workspaces → ARES root; same path guards) and
  `grep`/`glob` (read-only; Go regexp and glob with `**`; skips `.git`/`node_modules`/binaries/>8 MiB;
  `max_results` with a limit note; zero matches are not an error). `BuiltinToolNames` gained
  `edit`/`grep`/`glob`; `readTools` += `grep`/`glob`, `workerTools` += `edit`; `isReadOnlyRole`
  (`plan`/`reviewer`) denies `edit` in code. Role prompts (RU/EN) point to `edit`/`grep`/`glob` instead of
  full-file rewrites and shell search; `self_reset` — evolution branch only.
- **Reads and writes (`self_read`/`workspace_read`, `self_write`/`workspace_write`, `edit`)**: reads are
  streamed, up to 1000 lines / 30 000 characters of body per call with `start_line` continuation, no
  "range too large" error; NUL binaries are rejected; writes preserve the existing file's permissions
  (new files 0644).
- **Shell and processes (`shell_exec`, `internal/selfupdate`)**: `maxShellOutput` = 30 000; timeout errors
  explicitly include `timeout_ms` and output; cancellations are marked; Windows PowerShell disables progress
  bars (`$ProgressPreference='SilentlyContinue'`); stdout/stderr buffers are capped at 4 MiB per stream
  (first 512 KiB + last 3.5 MiB) against OOM; on Unix children run in their own group (`Setpgid`) and a
  timeout/cancel kills the whole group with a `p.Kill()` fallback. `self_reset`/`Manager.Reset` are refused
  on `main`/`master` (detached HEAD allowed).
- **Cancellation and partial answer (`internal/agent`, `internal/cli`, TUI)**: on a cancelled turn
  `RunAgent` saves the already streamed text as a plain `assistant` message (through `security.Redact`
  after concatenating deltas, no `ToolCalls`/`RawContent`, no duplicate event) — the next turn continues
  from meaningful history. `ares run` uses `signal.NotifyContext` (Ctrl+C/SIGTERM → clean cancel, exit
  code 1); the line TUI cancels only the current turn on Ctrl+C/SIGTERM (fresh context next turn); outside
  a turn Ctrl+C exits as before.
- **Fullscreen TUI (`render.go`, `app.go`, `parallel.go`)**: tool blocks keep full arguments/results and
  carry `[role]` tags; `Ctrl+O` toggles verbose output (full arguments with JSON pretty-print and full
  results, up to 20 000 runes per block with a note; collapsed keeps the old 200/400 runes; escape sequences
  are sanitized in both modes; dialogs ignore `Ctrl+O`, the tree dialog keeps its filter cycle). The TUI
  built-in command count stays 14.
- **CI and repository**: `.gitattributes` (`*.go text eol=lf`); `test-ubuntu` gains a `gofmt -l .` step
  (the baseline unformatted `internal/cli/trial_test.go` is fixed) and a new `test-race` job on
  `ubuntu-latest` (`CGO_ENABLED=1` for `go test -race -count=1 ./...`). Updated `AGENTS.md`, `docs/`
  (RU/EN) and `readme.md`; added tests (`edit_test.go`, `search_test.go`, `buffer_test.go`,
  `partial_cancel_test.go`, `verbose_tools_test.go`, role matrix, `self_test.go` paging).
- **Race-detector fixes**: the CI race detector surfaced two pre-existing races, now fixed.
  (1) `AgentSystem`: `upgradeRootDir` read/wrote `s.Ctx.RootDir`/`WorkspaceDir` outside one full `s.mu`
  critical section while parallel `Run` calls read `s.Ctx` unlocked — `upgradeRootDir` now holds `s.mu`
  for the whole body, `skillsPromptLine`/`Run` read `s.Ctx` under the lock or via one coherent
  `toolContextSnapshot()` snapshot (caches `repoDone`/`evolveDone`/`llms` under `s.mu`); regression
  `internal/agent/ctxsync_test.go`. (2) Web: `settingsResponse` read the `s.rt.Env` map after
  `settingsMu` was released while `PersistSettings` wrote it — `runtimeSnapshot` now copies `Env` and
  captures the `Roles` pointer under `settingsMu`, and `settingsResponse`/the `handleMessages` role
  check read only the snapshot; regression
  `internal/interfaces/web/settings_concurrent_test.go`. In addition, `Runtime` settings synchronization
  moved to its own `Runtime.settingsMu` and `Runtime.SnapshotSettings()` (Config by value, Env map copy,
  Roles pointer): `PersistSettings`/`RefreshProviderKeys`/`self_config` rollback write those fields only
  under it, and `NewAgentSystem` receives its own `&cfgCopy` and Env copy (not `&r.Config`/`r.Env`) —
  closing the race with `self_config apply` inside a parallel turn and with web snapshots
  (`TestSettingsGetConcurrentWithSelfConfigApply`, `TestParallelSelfConfigApplyAndSnapshots`,
  `TestSnapshotSettingsIsolatedFromPersist`, `TestNewAgentSystemIsolatedFromPersist`); `repoPromptLine`/
  `evolutionPromptLine` no longer hold `s.mu` during git subprocesses (double-check that `RootDir` did
  not change).

---

## 2026-12-28 — Ключи по провайдеру и изоляция чужих ключей, модель выбранного агента, меню «Провайдеры» и скрытие моделей
## 2026-12-28 — Per-provider keys and foreign-key isolation, selected-agent model, Providers menu and hidden models

### Русский
- **Провайдер роли и ключи (`internal/roles`, `internal/app`, `internal/agent`)**: `RoleConfig.ProviderID`
  хранит канонический id провайдера из пресетов/`models.json` (выставляется из `"preset/model"` и из
  `provider: "alibaba"`); `provider` в `agents.json` принимает как API-тип (`openai`/`anthropic`), так и id
  провайдера (с base URL пресета; явный `base_url` важнее, `ProviderID` остаётся; неизвестный id —
  ошибка `roles.error.agentProviderIDUnknown`); `ares roles --json` показывает `provider_id`. Ключ роли
  ищется в корзине `roleKeyBucket` (сначала `ProviderID`, иначе `providers.MatchIn`/`custom`), `KeyEnvList()`
  берётся у провайдера роли. Сохранённый ключ БД/`KeyEnv` одного провайдера больше не наследуется ролью
  другого провайдера/endpoint — роль получает `""` (вместо чужого ключа и 401); явный `AI_API_KEY`/
  `ARES_API_KEY` и ключ того же endpoint наследуются как раньше. `model_change` на ТОТ ЖЕ endpoint
  (провайдер без учёта регистра, base URL без учёта регистра/хвостовых `/`) сохраняет `ProviderID` и корзину
  провайдера (прокси к `alibaba`), а при реальной смене endpoint сбрасывает `ProviderID` и пересчитывает
  ключ роли (`Runtime.ResolveRoleAPIKey`, опция `AgentSystemOptions.ResolveAPIKey`); любая ошибка резолвера
  даёт `""` (fail-closed, старый ключ не возвращается). CLI `--provider`/`--model` (`applyPrimaryOverrides`
  для `run`, `rpc`/`buildRuntime`, primary и session-роли) сбрасывает `ProviderID` только при реальной смене
  endpoint, пересчитывает ключ (сохраняя явный `api_key_env`/`ARES_<ROLE>_API_KEY` роли) и не оставляет
  ключ исходного провайдера на новом endpoint. `ProviderKeyStatus`/`ProviderKeyStatuses`
  (пакетно, одно открытие `ares.db`)/`ProviderKeySummaries`/`SaveProviderKey`/`SetActiveProviderKeyFor`/
  `DisconnectProvider` на `Runtime`, атомарный `settings.DB.DeleteProviderKeys(provider)` (только ключи
  указанного провайдера), живое обновление через `RefreshProviderKeys`.
- **Модель выбранного агента (`internal/storage`, `internal/app`, TUI)**: `model_change` получил поле
  `reset` (`reset: true`) — `ActiveSessionSettings` сбрасывает накопленные override модели/thinking;
  `Store.ResetSessionModelOverrides` дописывает reset-маркер листом ветки без потери истории сообщений;
  `Runtime.SwitchSessionAgent` (единый путь для `/agent`, `Shift+Tab`, line-режима) при смене роли вызывает
  атомарный `Store.SwitchSessionRole` (одни `s.mu` + `lockDataDirWrite`, одни `writeSessionLocked`: роль,
  `LeafID` reset-маркера и `UpdatedAt` вместе); смена модели агента в Agent settings для текущей сессии тоже
  сбрасывает override; явный новый `/model` после этого снова действует. Шапка TUI, пункт «Модель» в
  `/settings` и line-режим `/model` (через `sessionModelLabelFor`) показывают эффективную модель выбранного
  агента (а не глобальный конфиг); `/tree` показывает reset-маркер как «model: reset» / «модель: сброс»;
  баннер `run` учитывает session-override.
- **Меню «Провайдеры» в `/settings`** (число встроенных команд TUI остаётся 14): статусы провайдеров без
  секретов (ключ БД — имя и `…last4`, env — только имя переменной), подключённые сверху; подключить/сменить
  ключ, выбрать активный ключ, «Использовать в текущей сессии», «Отключить провайдер» (удаляет ключи только
  него, с подтверждением), «Видимость моделей провайдера». В мастере подключения у подключённых провайдеров
  в описании `✓ подключён`.
- **Скрытие моделей (`internal/providers`, `internal/app`, TUI)**: поле модели `hidden: true` в
  `models.json` и UI-скрытие в `settings` (`ui_hidden_models`, JSON-массив `"providerID/modelID"`, не env,
  переживает перезапуск) через `Runtime.SetProviderModelsHidden`/`HiddenModelsSet` и
  `providers.ModelHiddenForPicker`; скрытые модели не показываются в `/model` и пикере модели агента
  (подключённые провайдеры первыми; в пикере агента пункт «Показать скрытые модели (N)» / «Скрыть скрытые
  модели», скрытые — с пометкой), в меню видимости — скрыть/показать одну, скрыть все, показать все.
- **Тесты**: `roles` (`ProviderID`, `provider` в `agents.json`, ошибки en/ru, env-override), `settings`
  (`DeleteProviderKeys`, идемпотентность, изоляция), `providers` (`hidden`, `ModelHiddenForPicker`), `app`
  (сквозная оркестрация двух провайдеров/двух ключей + отсутствие утечки ключа, `SwitchSessionAgent` +
  reset + история, персистентность скрытых моделей, живое обновление/отключение провайдера), `cli` (баннер),
  `tui` (меню «Провайдеры», отсутствие секретов в строках диалогов, подключение/разлогин, скрытие моделей).

### English
- **Role provider and keys (`internal/roles`, `internal/app`, `internal/agent`)**: `RoleConfig.ProviderID`
  stores the canonical provider id from presets/`models.json` (set from `"preset/model"` and from
  `provider: "alibaba"`); `provider` in `agents.json` accepts an API type (`openai`/`anthropic`) or a
  provider id (preset base URL applied; explicit `base_url` wins and `ProviderID` stays; unknown id →
  `roles.error.agentProviderIDUnknown`); `ares roles --json` exposes `provider_id`. Role keys use the
  `roleKeyBucket` bucket (`ProviderID` first, else `providers.MatchIn`/`custom`) and the role provider's
  `KeyEnvList()`. A stored/`KeyEnv` key of one provider is no longer inherited by a role on another
  provider/endpoint — the role gets `""` (instead of a foreign key and a 401); explicit `AI_API_KEY`/
  `ARES_API_KEY` and the same-endpoint key are inherited as before. A `model_change` to the SAME endpoint
  (provider case-insensitive, base URL ignoring case/trailing `/`) keeps `ProviderID` and the provider bucket
  (an `alibaba` proxy), while a real endpoint change clears `ProviderID` and re-resolves the role key
  (`Runtime.ResolveRoleAPIKey`, `AgentSystemOptions.ResolveAPIKey`); any resolver error returns `""`
  (fail-closed, never the old key). CLI `--provider`/`--model` (`applyPrimaryOverrides` for `run`,
  `rpc`/`buildRuntime`, primary and session roles) clears `ProviderID` only on a real endpoint change,
  re-resolves the key (preserving an explicit role `api_key_env`/`ARES_<ROLE>_API_KEY`) and never leaves the
  source provider's key on the new endpoint. `ProviderKeyStatus`/`ProviderKeyStatuses` (batch, one `ares.db` open)/
  `ProviderKeySummaries`/`SaveProviderKey`/`SetActiveProviderKeyFor`/`DisconnectProvider` on `Runtime`,
  atomic `settings.DB.DeleteProviderKeys(provider)` (only that provider's keys), live refresh via
  `RefreshProviderKeys`.
- **Selected-agent model (`internal/storage`, `internal/app`, TUI)**: `model_change` gained `reset`
  (`reset: true`) — `ActiveSessionSettings` resets accumulated model/thinking overrides;
  `Store.ResetSessionModelOverrides` appends a reset marker as the branch leaf without losing message
  history; `Runtime.SwitchSessionAgent` (single path for `/agent`, `Shift+Tab`, line mode) calls the atomic
  `Store.SwitchSessionRole` on role change (one `s.mu` + `lockDataDirWrite`, one `writeSessionLocked`: role,
  reset-marker `LeafID` and `UpdatedAt` together); editing the agent model in Agent settings for the current
  session also resets the override; a later explicit `/model` works again. The TUI header, the `/settings`
  "Model" row and line-mode `/model` (via `sessionModelLabelFor`) show the selected agent's effective model
  (not the global config); `/tree` renders the reset marker as "model: reset" / "модель: сброс"; the `run`
  banner honours session overrides.
- **"Providers" menu in `/settings`** (TUI still has 14 built-in commands): provider statuses without
  secrets (DB key name + `…last4`, env var name only), connected first; connect/change key, choose active
  key, "Use in current session", "Disconnect provider" (deletes only its keys, with confirmation), "Provider
  models visibility". The connect wizard marks connected providers with `✓ connected` in the description.
- **Model hiding (`internal/providers`, `internal/app`, TUI)**: model field `hidden: true` in `models.json`
  and UI hiding in `settings` (`ui_hidden_models`, JSON array of `"providerID/modelID"`, not env, survives
  restart) via `Runtime.SetProviderModelsHidden`/`HiddenModelsSet` and `providers.ModelHiddenForPicker`;
  hidden models are skipped in `/model` and the agent model picker (connected providers first; the picker
  has "Show hidden models (N)" / "Hide hidden models", hidden rows tagged), the visibility dialog can
  hide/show one, hide all, show all.
- **Tests**: `roles` (`ProviderID`, `provider` in `agents.json`, en/ru errors, env override), `settings`
  (`DeleteProviderKeys`, idempotency, isolation), `providers` (`hidden`, `ModelHiddenForPicker`), `app`
  (two-provider/two-key orchestration e2e + no key leak, `SwitchSessionAgent` + reset + history, hidden
  model persistence, live provider refresh/disconnect), `cli` (banner), `tui` ("Providers" menu, no secrets
  in dialog rows, connect/logout, hidden models).

---

## 2026-12-28 — Расширенный каталог провайдеров, лимиты ответа, кэш Anthropic, цены и URL в ошибках LLM
## 2026-12-28 — Expanded provider catalog, answer limits, Anthropic caching, costs and URLs in LLM errors

### Русский
- **Каталог пресетов провайдеров (`internal/providers`, `presets_extra.json` через `go:embed`)**: добавлены
  24 статичных пресета из снимка models.dev (`api.json`) и Pi — `cerebras`, `together`, `fireworks`,
  `huggingface`, `nvidia`, `baseten`, `deepinfra`, `siliconflow`, `siliconflow-cn`, `alibaba`,
  `alibaba-cn`, `zai`, `zai-coding-plan`, `zhipuai`, `moonshotai`, `moonshotai-cn`, `kimi-code`, `minimax`,
  `minimax-cn`, `minimax-coding-plan`, `stepfun`, `chutes`, `requesty`, `vercel-gateway`; исходные пресеты
  сохранили первые модели и порядок, свежие модели из models.dev дописаны в конец без дубликатов id;
  `custom` по-прежнему последний; сеть в рантайме не используется. Новые поля `Provider`:
  `KeyEnvs`, `Headers`, `DisableReasoningEffort`, `MaxTokensField`, `BearerAuth`, `PromptCaching`;
  `ModelInfo`: `MaxTokens`, `NoReasoningEffort`, `ThinkingLevelMap`, `Cost`. Добавлен
  `Provider.KeyEnvList()` (`KeyEnv`, затем `KeyEnvs`, без пустых/дублей); стандартные env-ключи пресетов
  (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`,
  `OPENROUTER_API_KEY`, `GROQ_API_KEY`, `MISTRAL_API_KEY`, `XAI_API_KEY`, `ZHIPU_API_KEY`/`ZAI_API_KEY`,
  `MOONSHOT_API_KEY`, `MINIMAX_API_KEY`/`MINIMAX_CN_API_KEY` и др.) резолвятся в рантайме с прежним
  приоритетом (ниже явного `AI_API_KEY`/`ARES_API_KEY` и сохранённых ключей) и не пишутся в базу.
  `cloneProvider`/`Presets()`/`Find()` глубоко копируют map/срезы/указатели.
- **`models.json`**: новые поля провайдера `keyEnvs`, `headers` (интерполяция `$ENV`/`${ENV}`, защита от
  CRLF, `{apiKey}` в клиенте), `disableReasoningEffort`, `maxTokensField` (`max_tokens` |
  `max_completion_tokens`), `bearerAuth` (Anthropic Bearer вместо `x-api-key`), `promptCaching` (Anthropic
  `cache_control`: авто только для `api.anthropic.com`); поля модели `maxTokens`, `reasoning: false` /
  `noReasoningEffort`, `thinkingLevelMap`, `cost` (`input`/`output`/`cacheRead`/`cache_read`/
  `cacheWrite`/`cache_write`, USD за 1 млн токенов). Единая валидация и общий код преобразования для
  `Load` и встроенного каталога (ошибки `providers: ...` в стиле пакета).
- **Рантайм (`internal/agent`, `internal/config`, `internal/app`)**: `Config.MaxTokensExplicit` (явный
  `ARES_MAX_TOKENS`); `AgentSystem.buildLLM` применяет `providers.ResolveModelRuntimeSettings`
  (headers, `maxTokensField`, лимит вывода, `DisableReasoningEffort`, `ThinkingLevelMap`, `CostRates`,
  `BearerAuth`, `PromptCaching`); OpenAI-совместимым ролям по умолчанию шлётся `max_tokens`/
  `max_completion_tokens` 16384 с клампом по лимиту модели (явный `ARES_MAX_TOKENS` важнее);
  проба `self_config` (`MaxTokens: 8`) получила `OpenAIMaxTokens: 8`.
- **LLM-клиент (`internal/llm`)**: `max_tokens`/`max_completion_tokens` (ровно одно поле; авто-выбор
  `max_completion_tokens` для `api.openai.com` с `o1*/o3*/o4*/gpt-5*/gpt-6*`), `Headers` с `{apiKey}` и
  регистрацией секретных значений, `ReasoningEffortMap`/`DisableReasoningEffort`, Anthropic `BearerAuth`,
  Anthropic prompt caching (`cache_control: ephemeral` на system, последнем инструменте и последнем
  подходящем блоке последнего user-сообщения; не на `thinking`/`tool_use`, ≤ 3 маркеров),
  `anthropicTokenPlan` (при thinking на ответ резервируется `budget+8192` с клампом по лимиту модели,
  при нехватке места thinking отключается; probe `max_tokens: 8` сохранён), `Endpoint`/
  `AnthropicEndpoint` сохраняют query (Azure `?api-version=`), DeepSeek `prompt_cache_hit_tokens`/
  `prompt_cache_miss_tokens` в usage, локальная оценка `Usage.CostUSD` по `CostRates` в стриме и нестриме
  OpenAI/Anthropic (цена провайдера `usage.cost` всегда важнее).
- **URL в ошибках LLM и маскирование (`internal/llm`, `internal/security`)**: ошибки не-2xx HTTP-ответов,
  сети, таймаута/отмены и чтения тела содержат `(url: <фактический URL>)` — для HTTP-ответов это конечный
  URL после редиректов (`resp.Request.URL`). Новый `security.MaskURLSecrets` маскирует userinfo, значения
  секретных query-параметров (`key`, `api_key`, `apikey`, `api-key`, `token`, `access_token`,
  `auth_token`, `authorization`, `password`, `secret`, `sig`, `signature`) и все секреты `Redact`;
  несекретные параметры (`api-version`) остаются видимыми.
- **Тесты**: валидация нового каталога и `models.json` (включая негативные кейсы), `KeyEnvList`,
  глубокое копирование пресетов, `ResolveModelRuntimeSettings`, `buildLLM`, env-ключи пресетов в `app`;
  `httptest`-проверки `max_tokens`/`max_completion_tokens`, заголовков, `reasoning_effort`, prompt caching,
  BearerAuth, `anthropicTokenPlan`, цен в стриме/нестриме, URL в ошибках (включая редирект, сеть,
  таймаут и отсутствие утечки секретов); изоляция тестов от стандартных env-ключей провайдеров.
- **Доработка по ревью**: `stepfun` по умолчанию — текстовая reasoning-модель `step-5` (не
  `stepaudio-3-chat`), тест каталога требует у `DefaultModel` каждого нового пресета `Context > 0`,
  `MaxTokens > 0` и отсутствие `audio`/`tts`/`whisper`/`embedding`/`video`/`image` в id; `applyExtraHeaders`
  не отправляет шаблонный заголовок с `{apiKey}` при пустом ключе (раньше уходил `Authorization: Bearer`);
  явный `maxTokensField: ""` в `models.json` сбрасывает поле в авто; интеграционный e2e-тест
  `TestModelsJSONRuntimeSettingsE2E` (`internal/app`) проверяет, что `Runtime.NewAgentSystem` берёт
  провайдеров из `models.json` через `providers.Load` (заголовки/keyEnv, кламп `max_tokens` по `maxTokens`
  модели, подавление `reasoning_effort`, локальный `CostUSD` в usage).

### English
- **Provider preset catalog (`internal/providers`, `presets_extra.json` via `go:embed`)**: 24 static
  presets generated from a models.dev (`api.json`) snapshot and Pi base URLs are added — `cerebras`,
  `together`, `fireworks`, `huggingface`, `nvidia`, `baseten`, `deepinfra`, `siliconflow`,
  `siliconflow-cn`, `alibaba`, `alibaba-cn`, `zai`, `zai-coding-plan`, `zhipuai`, `moonshotai`,
  `moonshotai-cn`, `kimi-code`, `minimax`, `minimax-cn`, `minimax-coding-plan`, `stepfun`, `chutes`,
  `requesty`, `vercel-gateway`; the original presets keep their first models and order, fresh models from
  models.dev are appended without duplicate ids; `custom` stays last; nothing is fetched at runtime. New
  `Provider` fields: `KeyEnvs`, `Headers`, `DisableReasoningEffort`, `MaxTokensField`, `BearerAuth`,
  `PromptCaching`; `ModelInfo`: `MaxTokens`, `NoReasoningEffort`, `ThinkingLevelMap`, `Cost`.
  `Provider.KeyEnvList()` (`KeyEnv`, then `KeyEnvs`, no empty/duplicate names) is added; standard preset env
  keys (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`,
  `OPENROUTER_API_KEY`, `GROQ_API_KEY`, `MISTRAL_API_KEY`, `XAI_API_KEY`, `ZHIPU_API_KEY`/`ZAI_API_KEY`,
  `MOONSHOT_API_KEY`, `MINIMAX_API_KEY`/`MINIMAX_CN_API_KEY`, ...) resolve at runtime with the old priority
  (below explicit `AI_API_KEY`/`ARES_API_KEY` and stored keys) and are never written to the DB.
  `cloneProvider`/`Presets()`/`Find()` deep-copy maps/slices/pointers.
- **`models.json`**: new provider fields `keyEnvs`, `headers` (`$ENV`/`${ENV}` interpolation, CRLF
  protection, `{apiKey}` substitution in the client), `disableReasoningEffort`, `maxTokensField`
  (`max_tokens` | `max_completion_tokens`), `bearerAuth` (Anthropic Bearer instead of `x-api-key`),
  `promptCaching` (Anthropic `cache_control`: auto only for `api.anthropic.com`); model fields `maxTokens`,
  `reasoning: false` / `noReasoningEffort`, `thinkingLevelMap`, `cost` (`input`/`output`/`cacheRead`/
  `cache_read`/`cacheWrite`/`cache_write`, USD per 1M tokens). Shared validation and conversion code for
  `Load` and the embedded catalog (`providers: ...` errors in package style).
- **Runtime (`internal/agent`, `internal/config`, `internal/app`)**: `Config.MaxTokensExplicit` (explicit
  `ARES_MAX_TOKENS`); `AgentSystem.buildLLM` applies `providers.ResolveModelRuntimeSettings` (headers,
  `maxTokensField`, output limit, `DisableReasoningEffort`, `ThinkingLevelMap`, `CostRates`, `BearerAuth`,
  `PromptCaching`); OpenAI-compatible roles send `max_tokens`/`max_completion_tokens` 16384 by default,
  clamped by the model output limit (explicit `ARES_MAX_TOKENS` wins); the `self_config` probe
  (`MaxTokens: 8`) also got `OpenAIMaxTokens: 8`.
- **LLM client (`internal/llm`)**: `max_tokens`/`max_completion_tokens` (exactly one field; auto
  `max_completion_tokens` for `api.openai.com` with `o1*/o3*/o4*/gpt-5*/gpt-6*`), `Headers` with `{apiKey}`
  and secret-value registration, `ReasoningEffortMap`/`DisableReasoningEffort`, Anthropic `BearerAuth`,
  Anthropic prompt caching (`cache_control: ephemeral` on system, the last tool and the last suitable block
  of the last user message; never on `thinking`/`tool_use`, at most 3 markers), `anthropicTokenPlan`
  (with thinking the answer keeps a `budget+8192` reserve, clamped by the model limit; thinking is disabled
  when the limit leaves no room; the `max_tokens: 8` probe is preserved), `Endpoint`/`AnthropicEndpoint`
  preserve the query string (Azure `?api-version=`), DeepSeek `prompt_cache_hit_tokens`/
  `prompt_cache_miss_tokens` in usage, local `Usage.CostUSD` estimate from `CostRates` in stream and
  non-stream OpenAI/Anthropic paths (the provider's `usage.cost` always wins).
- **URL in LLM errors and masking (`internal/llm`, `internal/security`)**: non-2xx HTTP errors, network,
  timeout/cancellation and body-read errors include `(url: <actual URL>)` — for HTTP responses it is the
  final URL after redirects (`resp.Request.URL`). The new `security.MaskURLSecrets` masks userinfo, secret
  query parameter values (`key`, `api_key`, `apikey`, `api-key`, `token`, `access_token`, `auth_token`,
  `authorization`, `password`, `secret`, `sig`, `signature`) and all `Redact` secrets; non-secret
  parameters (`api-version`) stay visible.
- **Tests**: validation of the new catalog and `models.json` (including negative cases), `KeyEnvList`,
  preset deep-copy, `ResolveModelRuntimeSettings`, `buildLLM`, preset env keys in `app`; `httptest` checks
  for `max_tokens`/`max_completion_tokens`, headers, `reasoning_effort`, prompt caching, BearerAuth,
  `anthropicTokenPlan`, costs in stream/non-stream, URLs in errors (redirect, network, timeout and no
  secret leaks); test isolation from standard provider env keys.
- **Review follow-up**: `stepfun` defaults to the text reasoning model `step-5` (not `stepaudio-3-chat`);
  the catalog test requires `DefaultModel` of every new preset to have `Context > 0`, `MaxTokens > 0` and
  no `audio`/`tts`/`whisper`/`embedding`/`video`/`image` substring; `applyExtraHeaders` sends no
  `{apiKey}` template header when the key is empty (previously `Authorization: Bearer` leaked out); an
  explicit `maxTokensField: ""` in `models.json` resets the field to auto; the e2e test
  `TestModelsJSONRuntimeSettingsE2E` (`internal/app`) verifies that `Runtime.NewAgentSystem` takes
  providers from `models.json` via `providers.Load` (headers/keyEnv, `max_tokens` clamp by the model
  `maxTokens`, `reasoning_effort` suppression, local `CostUSD` in usage).

---

## 2026-12-27 — Межпроцессные блокировки хранилища, turn-lock сессии, durability и JSONL без лимита строки
## 2026-12-27 — Cross-process storage locks, session turn lock, durability and no JSONL line cap

### Русский
- **OS-блокировки (`internal/storage/oslock*.go`, `locks.go`)**: только stdlib `syscall` — `LockFileEx`
  (диапазон `[0,1)`, `LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY`, ошибки 33/167 = занято) в Windows и
  `flock(LOCK_EX|LOCK_NB)` в Unix; общий `tryLockFile`/`unlockFileHandle`, `acquireBlockingFileLock`
  (таймаут 30 с, ступенчатая пауза 10→50 мс, ошибка `storage.lockTimeout`), `acquireTryFileLock`
  (`errFileLockBusy`, handle закрывается при занятости/ошибке), `release` идемпотентен (`sync.Once`).
  Lock-файлы в `<dataDir>/locks/` создаются лениво и никогда не удаляются.
- **Межпроцессная сериализация RMW записей `Store`**: все публичные мутирующие методы (`CreateSessionWithTask`,
  `RenameSession`, `UpdateSession`, `DeleteSession`, `AddMessage`, `AddCompaction`, `ForkSession`/
  `CloneSession` через `forkSessionLocked`, `SetSessionLeaf`, `AddBranchSummary`, `AddModelChange`,
  `AddThinkingLevelChange`, `AddSessionInfo`, `SetEntryLabel`, `AddFavorite`/`RemoveFavorite`,
  `Set/Add/RemoveSessionWorkspace*`, `Set/Add/RemoveSessionProject*`, `Set/Add/RemoveSessionWorkspaceName*`,
  `SetSessionTask`, `SetSessionTrackerTask`, `Add/Remove/RenameProject`, `SetProject*`, `Add/Rename/
  Set/RemoveWorkspace*`, `CreateTask`, `UpdateTask`, `SetTaskProjects`/`SetTaskStatus`/`AddTaskSession`,
  `AddUsage`, `ImportSessionFromJSONL`) берут после `s.mu` OS-лок `<dataDir>/locks/storage.lock`
  (`lockDataDirWrite()`, порядок `s.mu` → `storage.lock`, вложенности нет); при ошибке — fail-closed.
  Чтения OS-лок не берут и не создают `locks/`. `activity.go` оставлен на `s.mu` + атомарной замене
  `WriteFileAtomic` (горячие heartbeat-файлы не смешиваются с длинным `storage.lock`; конкурентные ходы
  одной сессии исключает turn-lock).
- **Turn-lock хода сессии**: `Store.AcquireSessionTurnLock(id)` неблокирующе берёт
  `<dataDir>/locks/turns/<id>.lock`; занято → локализованная `storage.sessionBusy` (`en`/`ru`).
  `AgentSystem.Run` для не-ephemeral сессий захватывает его ДО `startSessionActivity` и отпускает
  последним (после снятия activity-метки): второй процесс не перезаписывает `.activity.json` и `LeafID`
  (раньше сообщения проигравшего выпадали из ветки), а при смерти процесса ОС снимает блокировку.
  Субагенты берут локи своих дочерних сессий, `--no-session` — без лока. `.activity.json` — UI-маркер.
- **Durability и JSONL**: `appendJSONLine` вызывает `file.Sync()` перед закрытием; `fsutil.WriteFileAtomic`
  пишет через `OpenFile` + `Write` + `Sync` + `Close` + `Rename` и удаляет временный файл при любой
  ошибке. `bufio.Scanner` с лимитом 32 МиБ заменён общим `forEachLine` (`bufio.Reader.ReadString`) в
  `tree.go`/`usage.go`/`import.go`: строка >32 МиБ (которую `AddMessage` и так писал) больше не роняет
  чтение сессии `ErrTooLong`; нумерация строк для `entry-N` сохранена.
- **SQLite WAL**: DSN `internal/settings` — `busy_timeout(5000)&_pragma=journal_mode(WAL)`: несколько
  процессов/независимых `Open` читают и пишут без «database is locked»; `ares.db-wal`/`ares.db-shm`
  добавлены в `.gitignore`. Тесты WAL и двух экземпляров добавлены.
- **CI-гейт (`.github/workflows/ci.yml`)**: `build`/`vet`/`test` на `ubuntu-latest` и `windows-latest`
  для push в `main` и `evolution/**`, а также ручного запуска `workflow_dispatch`.
- **Сравнение путей на Windows с 8.3 short names**: новый `fsutil.CanonicalPath`/`fsutil.SamePath`
  (stdlib: `filepath.Abs` + `EvalSymlinks` + `GetLongPathNameW`; на Windows без учёта регистра) подключён
  в `selfupdate.samePath` (`IsRepo`/`EnsureRepo`) и `trial.samePath` (`Status`/`RunningFrom`, `Rework`,
  `Cleanup`): на путях вида `C:\Users\RUNNER~1\...` git возвращает `--show-toplevel` в длинной форме,
  и раньше валидный репозиторий считался «не корнем git-репозитория», а пробный бинарник не распознавался
  как trial/prod. Тесты `shell_exec` cwd (`workspace_test.go`) сравнивают напечатанный cwd через
  `fsutil.SamePath` (равенство, а не подстроку), `TestFullscreenProjectPicker` получил ширину окна 200;
  добавлены Windows-регрессии `fsutil`, `selfupdate`, `trial`.

### English
- **OS file locks (`internal/storage/oslock*.go`, `locks.go`)**: stdlib `syscall` only — `LockFileEx`
  (range `[0,1)`, `LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY`, errors 33/167 = busy) on Windows and
  `flock(LOCK_EX|LOCK_NB)` on Unix; shared `tryLockFile`/`unlockFileHandle`, `acquireBlockingFileLock`
  (30 s timeout, stepped 10→50 ms sleep, `storage.lockTimeout` error), `acquireTryFileLock` (`errFileLockBusy`,
  handle closed when busy/on error), idempotent `release` (`sync.Once`). Lock files under
  `<dataDir>/locks/` are created lazily and never deleted.
- **Cross-process RMW serialization of `Store` writes**: every public mutating method (same list as the
  Russian section: sessions/tree/links/projects/workspaces/tasks/usage/import; `ForkSession`/`CloneSession`
  via `forkSessionLocked`) takes, after `s.mu`, the OS lock `<dataDir>/locks/storage.lock`
  (`lockDataDirWrite()`, order `s.mu` → `storage.lock`, no nesting; fail-closed on error). Read-only
  methods take no OS lock and create no `locks/` dir. `activity.go` stays on `s.mu` + atomic
  `WriteFileAtomic` (hot heartbeat files do not mix with long `storage.lock` holds; the turn lock excludes
  concurrent turns of one session).
- **Session turn lock**: `Store.AcquireSessionTurnLock(id)` takes `<dataDir>/locks/turns/<id>.lock`
  non-blocking; busy → localized `storage.sessionBusy`. `AgentSystem.Run` (non-ephemeral) takes it before
  `startSessionActivity` and releases it last (after removing the activity mark): a second process neither
  overwrites `.activity.json` nor `LeafID` (the loser's messages used to fall out of the branch), and the OS
  frees the lock if the process dies. Subagents lock their own child session ids, `--no-session` takes
  none. `.activity.json` is the UI marker.
- **Durability and JSONL**: `appendJSONLine` calls `file.Sync()` before close; `fsutil.WriteFileAtomic`
  does `OpenFile` + `Write` + `Sync` + `Close` + `Rename` and removes the temp file on any error. The
  32 MiB-capped `bufio.Scanner` is replaced by the shared `forEachLine` (`bufio.Reader.ReadString`) in
  `tree.go`/`usage.go`/`import.go`: a >32 MiB line (which `AddMessage` always allowed) no longer breaks
  session reads with `ErrTooLong`; `entry-N` line numbering is preserved.
- **SQLite WAL**: `internal/settings` DSN is `busy_timeout(5000)&_pragma=journal_mode(WAL)`: several
  processes/independent `Open` handles read and write without "database is locked"; `ares.db-wal`/
  `ares.db-shm` added to `.gitignore`. WAL and two-handle tests added.
- **CI gate (`.github/workflows/ci.yml`)**: `build`/`vet`/`test` on `ubuntu-latest` and `windows-latest`
  for pushes to `main` and `evolution/**`, plus manual `workflow_dispatch`.
- **Windows 8.3 short-name path comparison**: new `fsutil.CanonicalPath`/`fsutil.SamePath`
  (stdlib: `filepath.Abs` + `EvalSymlinks` + `GetLongPathNameW`; case-insensitive on Windows) is used by
  `selfupdate.samePath` (`IsRepo`/`EnsureRepo`) and `trial.samePath` (`Status`/`RunningFrom`, `Rework`,
  `Cleanup`): with paths like `C:\Users\RUNNER~1\...` git returns `--show-toplevel` in long form, so a valid
  repo used to be reported as "not a git repository root" and the trial binary was not recognized as
  trial/prod. `shell_exec` cwd tests (`workspace_test.go`) compare the printed cwd via `fsutil.SamePath`
  (equality, not substring), `TestFullscreenProjectPicker` uses width 200; added Windows regression tests
  in `fsutil`, `selfupdate`, `trial`.

---

## 2026-12-27 — Периметр безопасности: web Host/Origin/токен, запрет push main, проверки Accept и строгий tools
## 2026-12-27 — Security perimeter: web Host/Origin/token, main push ban, Accept checks and strict tools

### Русский
- **Web (DNS rebinding, CSRF, RCE на не-loopback)**: `Server` получил `bindLoopback` (по умолчанию true в
  `NewServer`, в `Serve` — по bind-хосту) и `token`; `web_security.go` проверяет до маршрутов: на
  loopback-бинде `Host` обязан быть loopback-именем (`127.0.0.0/8`, `localhost`, `::1`), иначе 403
  `web.error.forbiddenHost`; непустой `Origin` обязан совпадать с `http(s)://<Host>` (`null`/чужой → 403
  `web.error.forbiddenOrigin`) для всех биндов; при заданном токене все `/api/*` требуют
  `Authorization: Bearer` со сравнением `subtle.ConstantTimeCompare` (иначе 401 `web.error.unauthorized` +
  `WWW-Authenticate: Bearer`), статика открыта. `Serve` берёт `ARES_WEB_TOKEN` или генерирует случайный
  32-байтный hex на не-loopback бинде (`resolveWebToken`, ошибка → `web.error.tokenGen`); на не-loopback
  печатаются `web.warn.nonLoopback` и `cli.web.urlToken` (`?token=`). SPA (`app.js`) читает `?token=`,
  хранит его в `sessionStorage`, убирает из адресной строки и шлёт Bearer во всех `fetch`
  (`withAuthHeaders` в `api()` и отправке сообщения).
- **`self_push`**: прямой push `main`/`master` (явно или текущей веткой) запрещён в коде до вызова
  `selfupdate.Push` — для main/master только `self_merge`.
- **`trial.Accept`**: новый порядок — чистое дерево → `checkout main` → `merge --no-ff --no-commit` →
  `acceptChecks` (`go build/vet/test ./...`, fail-fast, секреты маскируются) → merge-коммит → сборка и
  проверка prod-бинаря → push ветки и main. При красных проверках/конфликте merge откатывается
  (`merge --abort`, запасной `reset --hard HEAD`) с возвратом на исходную ветку, без коммита, push и
  сборки; `no_branch` требует чистое дерево и `acceptChecks`; при ошибке push локальный merge остаётся
  для идемпотентного повтора (общий шаг push ветки и main). TUI fullscreen выполняет Accept в фоне
  (`trialBusy`/`trialAcceptCh`, `pollTrialAccept` в главном цикле), блокируя повторный Accept и запуск
  хода/`!`-команды, но не интерфейс.
- **Надёжная отмена/откат**: `trial.Accept` и `self_merge` откатывают merge при ошибке, красных проверках
  или отмене `ctx` независимым от отмены контекстом (30 с) — `reset --hard <oldMainSHA>`/`merge --abort`
  снимает `MERGE_HEAD` и грязь, возвращает исходную ветку; `ctx.Err()` проверяется и после формально
  успешных проверок. Путь `already_merged` в `trial.Accept` теперь тоже один раз прогоняет `acceptChecks`
  перед сборкой и push: при провале локальный `main` остаётся локально, в origin ничего не пушится.
  Выход из fullscreen TUI во время фонового Accept отменяет его `ctx` и ждёт отката (`shutdownTrialAccept`,
  до 15 с). Web: пустой `Host` → 403, завершающая точка FQDN (`localhost.`) нормализуется, URL с токеном
  для wildcard-бинда (`0.0.0.0`/`::`) показывает `127.0.0.1`; `self_push` оборачивает ошибку
  `CurrentBranch` префиксом `self_push`; уточнено, что префикс `mcp_<prefix>*` сравнивается буквально;
  `selfupdate.RunProcessEnv` не запускает процесс на уже отменённом `ctx` (как `exec.CommandContext`).
- **`agents.json` явный `tools`**: `RoleConfig.ToolsStrict` (ставится `applyFileAgent` для списка без
  `"*"`) делает список строгим allowlist: MCP/интеграционные тулы не добавляются автоматически,
  поддержаны точные `mcp_*` и префиксные `mcp_<prefix>*`; без явного `tools` (встроенные роли, legacy
  `roles.json`) прежнее поведение (все не-встроенные тулы всем ролям), `"*"` — все тулы кроме `delegate`.
  Маска `agents.json` над legacy `roles.json` сохраняет `ToolsStrict`.
- **Тесты и docs**: новые security-тесты `internal/interfaces/web` (Host/Origin/токен/`resolveWebToken`),
  `internal/trial` (красные проверки, порядок checks/build до push, `no_branch`, `runAcceptChecks`),
  `internal/roles/tools_strict_test.go`, `internal/interfaces/tui` (асинхронный Accept), `evolution_test.go`
  (запрет push main); обновлены `AGENTS.md`, `readme.md`, `docs/{en,ru}/{web,config,evolution}.md`,
  `docs/en/{agent,architecture}.md`, `integrations/README.md`, `.env.example`.

### English
- **Web (DNS rebinding, CSRF, non-loopback RCE)**: `Server` gained `bindLoopback` (true by default in
  `NewServer`, set from the bind host in `Serve`) and `token`; `web_security.go` runs before routing: on a
  loopback bind `Host` must be a loopback name (`127.0.0.0/8`, `localhost`, `::1`), else 403
  `web.error.forbiddenHost`; a non-empty `Origin` must equal `http(s)://<Host>` (`null`/foreign → 403
  `web.error.forbiddenOrigin`) for every bind; when a token is set, all `/api/*` require
  `Authorization: Bearer` compared with `subtle.ConstantTimeCompare` (else 401 `web.error.unauthorized` +
  `WWW-Authenticate: Bearer`), static assets stay open. `Serve` takes `ARES_WEB_TOKEN` or generates a
  random 32-byte hex token on a non-loopback bind (`resolveWebToken`, failure → `web.error.tokenGen`); a
  non-loopback bind prints `web.warn.nonLoopback` and `cli.web.urlToken` (`?token=`). The SPA (`app.js`)
  reads `?token=`, keeps it in `sessionStorage`, strips it from the address bar and sends Bearer on all
  `fetch` calls (`withAuthHeaders` in `api()` and message sending).
- **`self_push`**: a direct push of `main`/`master` (explicit or the current branch) is refused in code
  before `selfupdate.Push` — main/master go only through `self_merge`.
- **`trial.Accept`**: new order — clean tree → `checkout main` → `merge --no-ff --no-commit` →
  `acceptChecks` (`go build/vet/test ./...`, fail-fast, secrets masked) → merge commit → production
  binary build/verification → push branch and main. Red checks or a merge conflict roll back
  (`merge --abort`, fallback `reset --hard HEAD`) and restore the original branch, with no commit, push or
  build; `no_branch` requires a clean tree and `acceptChecks`; a push failure keeps the local merge for an
  idempotent retry (one common push step for the branch and main). The fullscreen TUI runs Accept in the
  background (`trialBusy`/`trialAcceptCh`, `pollTrialAccept` in the main loop), blocking a repeated Accept
  and starting a turn/`!` command while keeping the UI responsive.
- **Reliable cancel/rollback**: `trial.Accept` and `self_merge` roll back the merge on error, red checks
  or a canceled `ctx` with an independent non-canceled context (30 s) — `reset --hard <oldMainSHA>`/
  `merge --abort` clears `MERGE_HEAD` and dirty files and restores the original branch; `ctx.Err()` is
  checked even after checks formally report success. The `already_merged` path of `trial.Accept` now also
  runs `acceptChecks` once before the build and push: on failure the local `main` stays local and nothing
  is pushed to origin. Exiting the fullscreen TUI during a background Accept cancels its `ctx` and waits
  for the rollback (`shutdownTrialAccept`, up to 15 s). Web: an empty `Host` → 403, a trailing FQDN dot
  (`localhost.`) is normalized, the token URL for a wildcard bind (`0.0.0.0`/`::`) shows `127.0.0.1`;
  `self_push` wraps a `CurrentBranch` error with the `self_push` prefix; the literal `mcp_<prefix>*` prefix
  match is documented; `selfupdate.RunProcessEnv` does not spawn a process on an already canceled `ctx`
  (like `exec.CommandContext`).
- **`agents.json` explicit `tools`**: `RoleConfig.ToolsStrict` (set by `applyFileAgent` for a list without
  `"*"`) makes the list a strict allowlist: MCP/integration tools are not added automatically, exact
  `mcp_*` names and `mcp_<prefix>*` patterns are supported; without an explicit `tools` (built-ins, legacy
  `roles.json`) the old behavior stays (all non-builtin tools for every role), `"*"` means all tools except
  `delegate`. The `agents.json` mask over legacy `roles.json` preserves `ToolsStrict`.
- **Tests and docs**: new security tests in `internal/interfaces/web` (Host/Origin/token/`resolveWebToken`),
  `internal/trial` (red checks, checks/build before push, `no_branch`, `runAcceptChecks`),
  `internal/roles/tools_strict_test.go`, `internal/interfaces/tui` (async Accept), `evolution_test.go`
  (main push ban); updated `AGENTS.md`, `readme.md`, `docs/{en,ru}/{web,config,evolution}.md`,
  `docs/en/{agent,architecture}.md`, `integrations/README.md`, `.env.example`.

---

## 2026-12-27 — Безопасность эволюции: секреты, ошибки shell/self_*, проверки merge и защита от усечённых tool calls
## 2026-12-27 — Evolution safety: secrets, shell/self_* errors, merge checks and truncated tool-call protection

### Русский
- **Секреты**: `security.Redact` маскирует любые env-значения `*_API_KEY` (от 4 символов) и `*_TOKEN` (от
  12 символов и с ASCII-буквой; числовые вроде `BUILD_TOKEN=20261227` не маскируются, сортировка по
  убыванию длины и дедупликация сохранены). Ключи из `KeyEnv` (ветки `p.KeyEnv` в `app.go`), из
  `api_key_env`/резолва роли (`roles.go`) и секретные значения `env` из `mcp.json` (ключи, содержащие
  `API_KEY`, `TOKEN`, `SECRET`, `PASSWORD`) регистрируются через `security.RegisterSecret`; значения
  короче 4 символов `RegisterSecret` игнорирует. `shell_exec` (успех и ошибка), `self_log` и `self_diff`
  очищаются `security.Redact(security.MaskURLs(...))`.
- **`shell_exec`**: ненулевой код выхода и таймаут теперь возвращаются как ошибка инструмента
  (`Error: exit code: ...`, `isError: true`) с тем же текстом кода/вывода для модели; успех — прежний
  `return s, nil`. TUI `!`-команды не затронуты.
- **`self_checks`/`self_merge` fail-fast и проверки смерженного дерева**: проверки идут последовательно
  build → vet → test и останавливаются на первом упавшем (отчёт только по выполненным шагам). `self_merge`
  переключается на `into`, делает `merge --no-ff --no-commit`, запускает `projectChecks` на смерженном
  дереве до merge-коммита и до push; при конфликте, ошибке или красных проверках откатывает мердж
  (`merge --abort`, запасной `reset --hard HEAD`), возвращает исходную ветку и ничего не пушит.
  Уже влитая ветка (`Already up to date`) не создаёт пустой коммит и не гоняет проверки.
- **`self_commit` и `.gitignore`**: `Manager.Commit` запрещает прямой коммит в `main`/`master` (detached
  HEAD не блокируется); `.gitignore` дополнен `.env.*` и `agents.json`.
- **Параллелизм инструментов**: read-only `self_list`/`self_read`/`self_log`/`self_diff` больше не
  `ExecutionMode: "sequential"`; `knowledge_write` стал sequential (остальные `knowledge_*` параллельны).
- **Усечённые tool calls (`length`/`max_tokens`)**: такие вызовы больше не исполняются — модель получает
  парные failed-результаты `role:"tool"` (`Error: tool call not executed: ...`) и события
  `tool_start`/`tool_result`, цикл продолжает следующий шаг; три таких ответа подряд испускают `error`
  (`agent.lengthToolLoop`, en/ru) и останавливают запуск с ошибкой. В Anthropic невалидный
  `partial_json` (обрезанный `max_tokens`) сохраняется как есть, а не подменяется на `{}`; пустой/null
  input по-прежнему даёт `{}`, валидный JSON — компактный вид.
- **TUI-тесты**: `TestTreeDialogMonoSelectedMarker` изолирован от внешнего `NO_COLOR`.
- **`AGENTS.md`**: сокращён под бюджет 32 КиБ без потери инвариантов и синхронизирован с изменениями.
- **Docs/тесты**: `readme.md`, `docs/{ru,en}/{config,evolution,mcp}.md`, `docs/en/{agent,architecture,testing}.md`,
  `integrations/README.md`; тесты `internal/security`, `internal/llm`, `internal/agent/retry_test.go`,
  `internal/selfupdate`, `internal/tools/builtin/{shell,self,evolution}_test.go`, `internal/app/keyenv_test.go`,
  `internal/roles/roles_test.go`, `internal/mcp/mcp_test.go`, `internal/interfaces/tui/treedlg_test.go`.

### English
- **Secrets**: `security.Redact` masks any `*_API_KEY` env value (≥ 4 chars) and `*_TOKEN` env value (≥ 12
  chars with an ASCII letter; numeric values like `BUILD_TOKEN=20261227` stay unmasked; longest-first sorting
  and dedup kept). Keys from `KeyEnv` (both `p.KeyEnv` branches in `app.go`), `api_key_env`/role resolution
  (`roles.go`) and secret `env` values from `mcp.json` (keys containing `API_KEY`, `TOKEN`, `SECRET`,
  `PASSWORD`) are registered via `security.RegisterSecret`; values shorter than 4 chars are ignored.
  `shell_exec` (success and error), `self_log` and `self_diff` pass through
  `security.Redact(security.MaskURLs(...))`.
- **`shell_exec`**: a non-zero exit code or timeout is now a tool error (`Error: exit code: ...`,
  `isError: true`) with the same code/output text for the model; success is unchanged. TUI `!` commands are
  unaffected.
- **`self_checks`/`self_merge` fail-fast and merged-tree checks**: checks run sequentially build → vet →
  test and stop at the first failed step (report covers only executed steps). `self_merge` switches to
  `into`, runs `merge --no-ff --no-commit`, runs `projectChecks` on the merged tree before the merge commit
  and before any push; on conflict, error or red checks it aborts (`merge --abort`, fallback
  `reset --hard HEAD`), restores the original branch and pushes nothing. An already merged branch
  (`Already up to date`) creates no empty commit and runs no checks.
- **`self_commit` and `.gitignore`**: `Manager.Commit` refuses direct commits on `main`/`master` (detached
  HEAD is not blocked); `.gitignore` now includes `.env.*` and `agents.json`.
- **Tool parallelism**: read-only `self_list`/`self_read`/`self_log`/`self_diff` are no longer
  `ExecutionMode: "sequential"`; `knowledge_write` became sequential (other `knowledge_*` stay parallel).
- **Truncated tool calls (`length`/`max_tokens`)**: such calls are no longer executed — the model gets
  paired failed `role:"tool"` results (`Error: tool call not executed: ...`) and `tool_start`/`tool_result`
  events, and the loop continues; three such responses in a row emit `error` (`agent.lengthToolLoop`,
  en/ru) and stop the run with an error. In Anthropic invalid `partial_json` (cut by `max_tokens`) is kept
  raw instead of being replaced with `{}`; empty/null input still yields `{}`, valid JSON is compacted.
- **TUI tests**: `TestTreeDialogMonoSelectedMarker` is isolated from an external `NO_COLOR`.
- **`AGENTS.md`**: trimmed under the 32 KiB budget without losing invariants and synced with the changes.
- **Docs/tests**: `readme.md`, `docs/{ru,en}/{config,evolution,mcp}.md`, `docs/en/{agent,architecture,testing}.md`,
  `integrations/README.md`; tests in `internal/security`, `internal/llm`, `internal/agent/retry_test.go`,
  `internal/selfupdate`, `internal/tools/builtin/{shell,self,evolution}_test.go`, `internal/app/keyenv_test.go`,
  `internal/roles/roles_test.go`, `internal/mcp/mcp_test.go`, `internal/interfaces/tui/treedlg_test.go`.

---

## 2026-12-27 — Окно контекста из справочника моделей и провайдер в строках «провайдер/модель»
## 2026-12-27 — Model context window from the model catalog and provider names in "provider/model" strings

### Русский
- **Окно контекста из справочника моделей**: у моделей пресетов появилось поле `ModelInfo.Context`
  (`deepseek-flash` — 1 000 000; `openai`/`anthropic`/`openrouter`/`google`/`groq` — по таблице
  документации; `mistral`, `xai`, `opencode-go`, `ollama`, `lmstudio`, `custom` — неизвестно). В
  `models.json` у модели поддержано необязательное окно контекста — первый непустой ключ из `context`,
  `contextWindow`, `context_window`, `contextLength`, `context_length` (JSON-число или числовая строка,
  целое `0…1<<40`; отрицательное/нечисловое/слишком большое — ошибка загрузки
  `providers: provider %q model %q: invalid context`). Новая `providers.ModelContextWindow(list, api,
  baseURL, model)` (без сети; провайдер — через `MatchIn`, модель — точное id → без учёта регистра → по
  последнему сегменту после `/`; неоднозначность → `(0, false)`). Цепочка приоритетов окна: список
  моделей провайдера (`GET <base>/models`, кэш) > явный `ARES_CONTEXT_WINDOW` > окно модели из
  справочника (встроенные пресеты + `models.json`) > 128000 — в `ContextWindowFor`
  (`Runtime.PresetContextWindow`/`contextWindowFallback`) и в `AgentSystem` (новый колбэк
  `AgentSystemOptions.ContextWindowFallback`); при `ARES_MODEL_CONTEXT_DETECT=0` провайдер не
  опрашивается, но справочник работает. Так `deepseek-flash` с DeepSeek API получает 1 000 000 вместо
  128 000.
- **Провайдер вместо API-типа в строках «провайдер/модель»**: новая `providers.Ref(list, api, baseURL)` —
  id пресета (или провайдера из `models.json`) по паре api/base URL, иначе сам api. Показывают провайдера:
  шапка полноэкранного TUI (результат кэшируется в `fsApp` по `api|baseURL`, `models.json` не читается на
  каждый кадр), диалог агента (`Shift+Tab`/`/agent`), список настроек агентов, `/agent list`, строка
  «модель сессии» в `/session` (`FormatSessionDetails(..., provs ...[]providers.Provider)`) и баннер CLI —
  `deepseek/deepseek-flash` вместо `openai/deepseek-flash`.
- **Docs/тесты**: `AGENTS.md`, `docs/{ru,en}/config.md`, `docs/{ru,en}/tui.md`, `.env.example`; тесты
  `internal/providers/{providers_test.go,load_test.go}`, `internal/app/app_test.go`,
  `internal/agent/context_window_test.go`, `internal/interfaces/tui/providers_ref_test.go`,
  `internal/interfaces/tui/session_settings_test.go` (ожидания строки модели сессии обновлены).

### English
- **Context window from the model catalog**: preset models now carry `ModelInfo.Context` (`deepseek-flash` —
  1,000,000; `openai`/`anthropic`/`openrouter`/`google`/`groq` as documented; `mistral`, `xai`,
  `opencode-go`, `ollama`, `lmstudio`, `custom` — unknown). In `models.json` a model accepts an optional
  context window — the first non-empty key of `context`, `contextWindow`, `context_window`,
  `contextLength`, `context_length` (JSON number or numeric string, an integer `0…1<<40`; a negative,
  non-numeric or too large value is a load error `providers: provider %q model %q: invalid context`). New
  `providers.ModelContextWindow(list, api, baseURL, model)` (no network; provider via `MatchIn`, model by
  exact id → case-insensitive → last segment after `/`; ambiguity → `(0, false)`). Window priority chain:
  provider model list (`GET <base>/models`, cached) > explicit `ARES_CONTEXT_WINDOW` > model window from the
  catalog (built-in presets + `models.json`) > 128000 — in `ContextWindowFor`
  (`Runtime.PresetContextWindow`/`contextWindowFallback`) and in `AgentSystem` (new
  `AgentSystemOptions.ContextWindowFallback` callback); with `ARES_MODEL_CONTEXT_DETECT=0` the provider is
  not polled, but the catalog still applies. So `deepseek-flash` on the DeepSeek API gets 1,000,000 instead
  of 128,000.
- **Provider instead of the API type in "provider/model" strings**: new `providers.Ref(list, api, baseURL)` —
  the preset id (or a `models.json` provider id) resolved by the api/base URL pair, else the api itself. The
  provider is now shown in the fullscreen TUI header (cached in `fsApp` per `api|baseURL`, so `models.json`
  is not read on every frame), the agent dialog (`Shift+Tab`/`/agent`), the agent settings list,
  `/agent list`, the "session model" line in `/session` (`FormatSessionDetails(..., provs
  ...[]providers.Provider)`) and the CLI banner — `deepseek/deepseek-flash` instead of
  `openai/deepseek-flash`.
- **Docs/tests**: `AGENTS.md`, `docs/ru/config.md`, `docs/en/config.md`, `docs/ru/tui.md`, `docs/en/tui.md`,
  `.env.example`; tests `internal/providers/providers_test.go`, `internal/providers/load_test.go`,
  `internal/app/app_test.go`, `internal/agent/context_window_test.go`,
  `internal/interfaces/tui/providers_ref_test.go`,
  `internal/interfaces/tui/session_settings_test.go` (session model line expectations updated).
---

## 2026-12-27 — Окно контекста модели из списка моделей провайдера
## 2026-12-27 — Model context window from the provider model list

### Русский
- **Окно контекста (автоопределение)**: приоритет окна — окно из списка моделей провайдера
  (`GET <base>/models`; Anthropic — `/v1/models`; поля `context_length`, `context_window`,
  `max_context_length`, `max_model_len`, `max_input_tokens`, `input_token_limit`, у OpenRouter
  `top_provider.context_length`) > явный `ARES_CONTEXT_WINDOW` > 128000; окно используется в автосжатии
  (`window − CompactReserve`) и в строке контекста TUI. Новый `ARES_MODEL_CONTEXT_DETECT` (по умолчанию
  включён; `0`/`false`/`off`/`no` отключает автоопределение — тогда действует явный `ARES_CONTEXT_WINDOW`,
  иначе 128000). Результат кэшируется в памяти (`llm.DetectModelContextWindow`: положительный 12 ч,
  отрицательный 5 мин; `CachedModelContextWindow` только читает кэш); lookup не вызывается при
  `ARES_MODEL_CONTEXT_DETECT=0`, `LLMFactory` и ephemeral-ходе; TUI-футер читает только кэш.
- **Docs/тесты**: `docs/{ru,en}/config.md`, `docs/{ru,en}/tui.md`, `docs/{ru,en}/sessions.md`,
  `docs/en/architecture.md`, `docs/en/agent.md`, `readme.md`, `AGENTS.md`; тесты
  `internal/llm/models_test.go`, `internal/agent/context_window_test.go`,
  `internal/interfaces/tui/context_test.go`, `internal/config/config_test.go`; тесты с httptest-LLM
  изолированы `ARES_MODEL_CONTEXT_DETECT=0`.

### English
- **Context window auto-detection**: priority is the provider model list window (`GET <base>/models`;
  Anthropic `/v1/models`; fields `context_length`, `context_window`, `max_context_length`,
  `max_model_len`, `max_input_tokens`, `input_token_limit`, OpenRouter `top_provider.context_length`) >
  explicit `ARES_CONTEXT_WINDOW` > 128000; the window is used by auto-compaction (`window − CompactReserve`)
  and the TUI context line. New `ARES_MODEL_CONTEXT_DETECT` (default on; `0`/`false`/`off`/`no` disables
  auto-detection — then the explicit `ARES_CONTEXT_WINDOW` applies, otherwise 128000). Results are cached in
  memory (`llm.DetectModelContextWindow`: positive 12 h, negative 5 min; `CachedModelContextWindow` reads
  the cache only); the lookup is skipped with `ARES_MODEL_CONTEXT_DETECT=0`, `LLMFactory` and ephemeral
  runs; the TUI footer reads the cache only.
- **Docs/tests**: `docs/ru/config.md`, `docs/en/config.md`, `docs/ru/tui.md`, `docs/en/tui.md`,
  `docs/ru/sessions.md`, `docs/en/sessions.md`, `docs/en/architecture.md`, `docs/en/agent.md`,
  `readme.md`, `AGENTS.md`; tests `internal/llm/models_test.go`,
  `internal/agent/context_window_test.go`, `internal/interfaces/tui/context_test.go`,
  `internal/config/config_test.go`; httptest-LLM tests isolated with `ARES_MODEL_CONTEXT_DETECT=0`.

---

## 2026-12-27 — План дальнейшего улучшения и мелкие фиксы
## 2026-12-27 — Roadmap and small fixes

### Русский
- **План развития**: `docs/ru/roadmap.md` и `docs/en/roadmap.md` — живой план улучшений по идеям Pi и
  OpenCode: принципы АРЭС, чек-лист сделанного (декабрь 2026), приоритеты P1 (быстрые победы), P2
  (средние), P3 (крупные), осознанные ограничения и источники; ссылка добавлена в `docs/README.md`.
- **Исправления**: в `changelog.md` размер `AGENTS.md` исправлен на 32 417 → 31 149 байт (размер
  git-blob; 31 490 — рабочая копия с CRLF); `terminal_osc_test.go` — `bellCount` вырезает
  OSC-последовательности (их терминатор — тоже `\a`) перед подсчётом звонков; `docs/{ru,en}/tui.md` —
  OSC 9;4 горит при любом локальном ходе или операции (shell, compact, переключение ветки, обновление).

### English
- **Roadmap**: `docs/ru/roadmap.md` and `docs/en/roadmap.md` — a living improvement plan based on Pi and
  OpenCode ideas: ARES principles, a checklist of what is done (December 2026), P1 (quick wins), P2
  (medium), P3 (large) priorities, deliberate constraints and sources; linked from `docs/README.md`.
- **Fixes**: `changelog.md` now states the `AGENTS.md` size as 32 417 → 31 149 bytes (git-blob size;
  31 490 is the CRLF working copy); `terminal_osc_test.go` — `bellCount` strips OSC sequences (their
  terminator is also `\a`) before counting bells; `docs/{ru,en}/tui.md` — OSC 9;4 stays busy for any
  local turn or operation (shell, compact, branch switch, update).

---

## 2026-12-27 — Финал полировки: заголовок окна/прогресс/сигнал терминала и мелкие фиксы
## 2026-12-27 — Final polish: terminal title/progress/bell and small fixes

### Русский
- **Интеграция с терминалом (только полноэкранный TUI)**: заголовок окна OSC 0 `ARES — <название сессии
  или id>` при старте, переключении и переименовании активной сессии (управляющие символы вырезаются;
  без сессии — `ARES`); прогресс в табе OSC 9;4 (`3` при локальных ходах, `0` когда их не осталось,
  только по переходам); при `Leave` оба сбрасываются. Звуковой сигнал `\a` при завершении/ошибке хода
  **фоновой** сессии (активный ход и отмена — без сигнала). `terminal_osc.go`, тесты
  `terminal_osc_test.go`, `docs/{ru,en}/tui.md`.
- **Исправления**: `TestFullscreenSmoke` (и мышиный полноэкранный тест) ждёт конца хода перед Ctrl+D —
  флейк «вывод не содержит Usage:»; `resolveRootDir` использует окружение `AgentSystem` (фолбэк
  `config.OSEnv()`); тесты rootdir: неявный workspace сохраняется после апгрейда, явный
  `RunOptions.WorkspaceDirs` не затирается; `changelog.md` — 32 417 → 31 149 байт; `AGENTS.md` вернул
  факты (`already_merged` + re-push main, switcher scope/title, `ask_user` cleared on finish/cancel/quit,
  `self_config` 2-space JSON/no HTML escaping) и оговорку про trial-UI/проверку обновлений после
  перезапуска; `docs/{ru,en}/evolution.md` — та же оговорка.

### English
- **Terminal integration (fullscreen TUI only)**: OSC 0 window title `ARES — <session title or id>` on
  start, session switch and rename (control characters stripped; no session → `ARES`); OSC 9;4 tab
  progress (`3` while local turns run, `0` when none is left, transitions only); both reset on `Leave`.
  Bell `\a` when a **background** session's turn finishes/fails (active turn and cancels are silent).
  `terminal_osc.go`, `terminal_osc_test.go`, `docs/{ru,en}/tui.md`.
- **Fixes**: `TestFullscreenSmoke` (and the fullscreen mouse test) waits for the turn end before Ctrl+D
  (flake "output lacks Usage:"); `resolveRootDir` uses the `AgentSystem` env (fallback `config.OSEnv()`);
  rootdir tests: implicit workspace survives the upgrade, explicit `RunOptions.WorkspaceDirs` is not
  overwritten; `changelog.md` — 32 417 → 31 149 bytes; `AGENTS.md` restored facts (`already_merged` +
  re-push main, switcher scope/title, `ask_user` cleared on finish/cancel/quit, `self_config` 2-space
  JSON/no HTML escaping) and the trial-UI/update-check restart caveat; `docs/{ru,en}/evolution.md` —
  same caveat.

---

## 2026-12-27 — RootDir после установки исходников, фиксы TUI/CLI и пасс чистки
## 2026-12-27 — RootDir after sources install, TUI/CLI fixes and cleanup pass

### Русский
- **RootDir после `evolution_setup install sources`** (`internal/agent/system.go`): в начале `Run`
  не-repo `RootDir` переключается на найденный репозиторий ARES (`resolveRootDir` = `config.
  ResolveRootDir(config.OSEnv())`, в тестах подменяется), ленивые кэши строк промпта о репозитории и
  готовности к пересборке сбрасываются; явный repo-root и не-repo → не-repo не меняются, неявный
  workspace (пустой `WorkspaceDir`) сохраняет прежний каталог. `self_*`-инструменты видят новые
  исходники уже со следующего хода — перезапуск ARES не обязателен; тексты `evolve.note.restart`,
  `setupsrc.noteRestart`, `docs/{en,ru}/evolution.md` и `AGENTS.md` обновлены.
- **CLI/TUI**: `ares roles` показывает `max_steps: 0 (unlimited)` / `0 (без ограничения)` (JSON — число 0);
  `/detail` без вызовов LLM и инструментов печатает `tui.detail.noData` вместо нулей; цены < `$0.0001`
  печатаются как `<$0.0001` (общий `fsutil.FormatCostUSD` для сводки, деталей, `/session` и CLI);
  `cache_write=` в сводке — через i18n (`tui.usageSummary.cacheWrite`).
- **TUI**: подсказка дерева `tui.dlg.hint.tree` сокращена (поиск, `Ctrl+O`, `Esc` видны в диалоге 72
  колонки); смена фильтра/поиска сохраняет выделение по ID, пока запись видима; усечённые строки
  добиваются до ширины ячейки; в mono-теме выбранная строка помечается `> `; `Leave()` выключает мышь,
  если она была включена в `Enter()` (даже после `SetMouse(false)`); при `ARES_MOUSE=0` мышиные события
  игнорируются полностью; отмена хода не перезаписывает sidecar-метку активности в `running`; очередь
  фоновой сессии не запускается, пока сессию ведёт другой процесс (сообщение остаётся в `pending`);
  расширенные кнопки мыши (бит 128) → `KeyOther`.
- **Чистка**: удалены неиспользуемые i18n-ключи (`setup.confirm.saved`, `doctor.error.json`,
  `web.ui.title`, старые `tui.tree.kind.*` — используются `tui.tree.role.*`), в `tui/format.go` общий
  `msToSeconds`; `AGENTS.md` поджат под бюджет 32 KiB (32 417 → 31 149 байт) без потери правил;
  `docs/en/architecture.md` (`SetMaxRows(clamp(h−6−ctxH,1,6))`), `docs/{en,ru}/tui.md`, `docs/en/testing.md`.

### English
- **RootDir after `evolution_setup install sources`** (`internal/agent/system.go`): at the start of
  `Run` a non-repo `RootDir` is switched to the resolved ARES repository (`resolveRootDir` = `config.
  ResolveRootDir(config.OSEnv())`, stubbed in tests) and the lazy repo/rebuild-readiness prompt caches are
  reset; an explicit repo root and non-repo → non-repo stay untouched, an implicit workspace (empty
  `WorkspaceDir`) keeps the previous directory. `self_*` tools see the new sources from the next turn —
  no ARES restart needed; `evolve.note.restart`, `setupsrc.noteRestart`, `docs/{en,ru}/evolution.md` and
  `AGENTS.md` are updated.
- **CLI/TUI**: `ares roles` prints `max_steps: 0 (unlimited)` / `0 (без ограничения)` (JSON stays numeric
  0); `/detail` with no LLM/tool calls prints `tui.detail.noData` instead of zeros; costs below `$0.0001`
  print as `<$0.0001` (shared `fsutil.FormatCostUSD` for the summary, details, `/session` and CLI);
  `cache_write=` in the summary goes through i18n (`tui.usageSummary.cacheWrite`).
- **TUI**: the tree hint `tui.dlg.hint.tree` is shorter (search, `Ctrl+O`, `Esc` fit a 72-column dialog);
  filter/search changes keep the selection by ID while the entry stays visible; truncated rows are padded
  to the cell width; in mono theme the selected row is marked `> `; `Leave()` disables mouse reporting if
  `Enter()` enabled it (even after `SetMouse(false)`); with `ARES_MOUSE=0` mouse events are ignored
  completely; cancelling a turn no longer overwrites the activity sidecar back to `running`; a background
  session queue is not started while another process runs that session (message stays in `pending`);
  extended mouse buttons (bit 128) → `KeyOther`.
- **Cleanup**: unused i18n keys removed (`setup.confirm.saved`, `doctor.error.json`, `web.ui.title`, old
  `tui.tree.kind.*` — `tui.tree.role.*` are used), shared `msToSeconds` in `tui/format.go`; `AGENTS.md`
  trimmed to the 32 KiB budget (32 417 → 31 149 bytes) without losing rules; `docs/en/architecture.md`
  (`SetMaxRows(clamp(h−6−ctxH,1,6))`), `docs/{en,ru}/tui.md`, `docs/en/testing.md`.

---

## 2026-12-27 — ускорение тестов и фиксы флейков
## 2026-12-27 — test speedups and flake fixes

### Русский
- **Кэш git-данных `buildinfo.Resolve`** (`internal/buildinfo/buildinfo.go`): git-данные кэшируются по
  `rootDir` на время жизни процесса (`sync.Map`), env `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO` и ldflags
  читаются на каждый вызов; без `.git` в `rootDir` и его родителях git-команды не запускаются вовсе
  (пять процессов git на каждый `Resolve` в каталогах без репозитория больше не создаются). Для тестов,
  меняющих репозиторий на лету, есть `buildinfo.ResetCache()`; фикстурные хелперы `trial`/`selfupdate`/
  `buildinfo` вызывают его после git-команд. Прод-код сбрасывает кэш после изменений репозитория:
  `trial.Accept` (после checkout/merge/push, до `buildProductionBinary` и на любом выходе; `Rework`/
  `Cleanup`/`Build` git-ссылки не меняют), `self_merge` (deferred), `self_branch` create/switch,
  `self_commit`, `self_reset`; `self_push` локальные ссылки не меняет. `Resolve` остаётся
  детерминированным для прод-запуска.
- **Тесты быстрее и стабильнее**: `self_merge`/`self_checks` в `internal/tools/builtin` подменяют
  `projectChecks` стабом (реальный `go build/vet/test` остался только в `TestSelfChecksGoModule` на
  крошечном модуле); `TestRunProcessTimeoutAndKillTree` ждёт `Start-Sleep 15` при пороге 10 с (сон не
  прерван → тест падает, kill-дерево работает → возврат за ~1–3 с); `t.Parallel()` включён в
  независимых тестах `internal/agent`, `internal/selfupdate`, `internal/tools/builtin` (без `t.Setenv`
  и глобальных хуков).
- **Фиксы флейков**: `runFullscreen` дожидается (`sync.WaitGroup`) отменённых горутин ходов/операций перед
  возвратом — `t.TempDir` больше не гоняется с записью сессии (`TestAskUserQuitWhileWaitingFullscreen`);
  MCP-клиент после EOF stdout ждёт завершения процесса (`cmd.Wait`), чтобы stderr-маркер не терялся в
  гонке с копировщиком stderr (`TestConnectStderrError`); TUI-тесты ждут завершение хода по смещению
  вывода (`outputMark`/`waitOutputAfter`/`waitTurnDoneAfter`: `Usage: calls=N ` после метки, не старые
  совпадения из накопительного буфера) и признак простоя после отмены; темы в TUI-тестах задаются явной
  картой env (не `nil`), поэтому прогон зелёный и при `NO_COLOR=1 TERM=dumb`. Документация:
  `docs/en/testing.md`.

### English
- **`buildinfo.Resolve` git data cache** (`internal/buildinfo/buildinfo.go`): git data is cached per
  `rootDir` for the process lifetime (`sync.Map`); `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO` env and ldflags
  are still read on every call; when no `.git` exists in `rootDir` or its parents no git process runs at
  all (five git spawns per `Resolve` in non-repository dirs are gone). Tests that mutate a repository at
  runtime call `buildinfo.ResetCache()`; `trial`/`selfupdate`/`buildinfo` fixture helpers call it after git
  commands. Production invalidates the cache after repo mutations: `trial.Accept` (after
  checkout/merge/push, before `buildProductionBinary` and on any exit; `Rework`/`Cleanup`/`Build` do not
  change git refs), `self_merge` (deferred), `self_branch` create/switch, `self_commit`, `self_reset`;
  `self_push` changes no local refs. Production `Resolve` stays deterministic.
- **Faster and more stable tests**: `self_merge`/`self_checks` in `internal/tools/builtin` stub
  `projectChecks` (a real `go build/vet/test` remains only in `TestSelfChecksGoModule` on a tiny module);
  `TestRunProcessTimeoutAndKillTree` runs `Start-Sleep 15` with a 10 s threshold (uninterrupted sleep →
  test fails; working kill-tree → returns in ~1–3 s); `t.Parallel()` is enabled in independent
  `internal/agent`, `internal/selfupdate`, `internal/tools/builtin` tests (no `t.Setenv`, no global hooks).
- **Flake fixes**: `runFullscreen` waits (`sync.WaitGroup`) for cancelled turn/operation goroutines before
  returning, so `t.TempDir` no longer races with session writes (`TestAskUserQuitWhileWaitingFullscreen`);
  the MCP client waits for process exit (`cmd.Wait`) after stdout EOF so the stderr marker is not lost to a
  race with the stderr copier (`TestConnectStderrError`); TUI tests wait for turn completion by output
  offset (`outputMark`/`waitOutputAfter`/`waitTurnDoneAfter`: `Usage: calls=N ` after the mark, not stale
  matches in the cumulative buffer) and for the idle footer after cancel; TUI test themes use an explicit
  env map (not `nil`), so the run is green under `NO_COLOR=1 TERM=dumb`. Docs: `docs/en/testing.md`.

---

## 2026-12-27 — активность сессии видна между процессами
## 2026-12-27 — session activity across processes

### Русский
- **Межпроцессная активность сессий** (`internal/storage/activity.go`, `internal/agent/activity.go`,
  `internal/interfaces/tui/parallel.go`, `app.go`, `question.go`, `switcher.go`, i18n EN+RU): каждый
  не-ephemeral `AgentSystem.Run` пишет sidecar `sessions/<id>.activity.json` (`pid`, `kind` =
  `running`|`waiting`, `updated_at` RFC3339; атомарная запись), обновляет `updated_at` каждые 2 с
  (heartbeat) и на выходе удаляет только свою метку (чужую не трогает); `AgentSystem.Run` — общая точка
  для TUI, `ares run`, RPC и web, ephemeral-сессии метку не пишут. Полноэкранный TUI ставит `waiting`,
  пока ждёт ответа `ask_user`, и возвращает `running` после ответа/сброса (heartbeat сохраняет `kind`).
  Метка живая при свежем `updated_at` (TTL 12 с) и живом pid (`selfupdate.ProcessAlive`, свой pid
  доверяется); протухшие/битые/мёртвые игнорируются и удаляются best-effort. `DeleteSession` удаляет и
  sidecar. API `storage.Store`: `SetSessionActivity`, `ClearSessionActivity`,
  `ClearOwnSessionActivity`, `HeartbeatSessionActivity`, `SessionActivity`, `ListSessionActivity`, константы
  `ActivityRunning`/`ActivityWaiting`/`SessionActivityTTL`. TUI: `sessionActivityKind` (локальное
  ожидание > локальный ход > внешняя метка) используют `sessionPickItem`, `orderSessionsForPicker`,
  `Alt+S` и подсказки `/sessions <id>`; бейджи футера `● N running` / `? M waiting` складывают локальные
  и внешние метки без дублей (опрос sidecar не чаще раза в секунду, в простое — перерисовка при
  изменении без нажатий); локальные `isRunningSession`/`isWaitingSession`/счётчики не изменились.
  Отправка сообщения/шаблона в сессию с живой чужой меткой не запускает ход: статус «Сессия выполняется
  в другом процессе (pid N)» / EN "Session is running in another process (pid N)", текст в редакторе
  сохраняется; протухшая метка не блокирует. Документация: `docs/*/sessions.md`, `docs/*/tui.md`,
  `docs/en/architecture.md`. Тесты: `internal/storage/activity_test.go`,
  `internal/agent/activity_test.go`, `internal/interfaces/tui/activity_test.go`.

### English
- **Cross-process session activity** (`internal/storage/activity.go`, `internal/agent/activity.go`,
  `internal/interfaces/tui/parallel.go`, `app.go`, `question.go`, `switcher.go`, EN+RU i18n): every
  non-ephemeral `AgentSystem.Run` writes a sidecar `sessions/<id>.activity.json` (`pid`, `kind` =
  `running`|`waiting`, `updated_at` RFC3339; atomic write), refreshes `updated_at` every 2 s (heartbeat)
  and removes only its own mark on exit (a foreign mark is never removed); `AgentSystem.Run` is the shared
  path for TUI, `ares run`, RPC and web, ephemeral sessions write no mark. The fullscreen TUI sets
  `waiting` while an `ask_user` answer is pending and `running` after the answer/reset (the heartbeat keeps
  `kind`). A mark is live while `updated_at` is fresh (TTL 12 s) and the pid is alive
  (`selfupdate.ProcessAlive`, own pid trusted); stale/broken/dead marks are ignored and removed
  best-effort. `DeleteSession` removes the sidecar too. `storage.Store` API: `SetSessionActivity`,
  `ClearSessionActivity`, `ClearOwnSessionActivity`, `HeartbeatSessionActivity`, `SessionActivity`,
  `ListSessionActivity`, constants `ActivityRunning`/`ActivityWaiting`/`SessionActivityTTL`. TUI:
  `sessionActivityKind` (local waiting > local running > live sidecar mark) drives `sessionPickItem`,
  `orderSessionsForPicker`, `Alt+S` and `/sessions <id>` suggestions; footer `● N running` / `? M waiting`
  badges add local and foreign marks without duplicates (sidecars polled at most once a second; while idle
  the TUI redraws on change without a keypress); local `isRunningSession`/`isWaitingSession`/counts are
  unchanged. Submitting a message/template to a session with a live foreign mark does not start a turn:
  status "Session is running in another process (pid N)" (RU «Сессия выполняется в другом процессе (pid
  N)») and the editor text is kept; an expired mark does not block. Docs: `docs/*/sessions.md`,
  `docs/*/tui.md`, `docs/en/architecture.md`. Tests: `internal/storage/activity_test.go`,
  `internal/agent/activity_test.go`, `internal/interfaces/tui/activity_test.go`.

---

## 2026-12-27 — мышь в полноэкранном TUI (как в Far Manager)
## 2026-12-27 — mouse support in the fullscreen TUI (Far Manager style)

### Русский
- **Мышь** (`internal/term/keys.go`, `internal/config/config.go`, `internal/interfaces/tui/terminal.go`,
  `app.go`, `dialog.go`, `input.go`, `treedlg.go`, i18n не требуется): декодер разбирает SGR-мышь
  `CSI < b ; x ; y M/m` → `KeyMouse` (`MouseButton`: левая/средняя/правая, колесо вверх/вниз; 1-based
  `MouseCol`/`MouseRow`; `MouseRelease`; Shift/Alt/Ctrl из битов 4/8/16); motion (бит 32), битые и
  обрезанные последовательности → `KeyOther`, обычные `M`/`m` и соседние CSI/paste не ломаются.
  Полноэкранный TUI включает normal tracking + SGR (`?1000h?1006h`) в `Enter()` и выключает
  (`?1006l?1000l`) в `Leave()`, если не задано `ARES_MOUSE=0`/`false`/`off`/`no` (`Config.Mouse`,
  по умолчанию включено; при выключенном терминал сохраняет нативное выделение). Мышь перехватывается
  в `handleKey` до диалогов/редактора и не попадает в текст, фильтр или поиск.
  Основной экран: колесо прокручивает транскрипт по 3 строки (clamp), ПКМ = `Esc` (отмена хода/сброс
  подсказок), левая кнопка — no-op. Диалоги (клик вне прямоугольника диалога игнорируется): в списках
  выбора и дереве `/tree` колесо двигает выделение по строке, левый клик выделяет строку, повторный
  клик по выделенной — активирует (как `Enter`); в подтверждении «Да/Нет» клик по кнопке активирует её;
  info-диалоги прокручиваются колесом по 3 строки; в диалоге ввода клик по строке ставит курсор по
  колонке (с учётом широких рун и маски); ПКМ в любом диалоге = `Esc`. Отпускание кнопок игнорируется
  (drag не поддержан). Настройка `ARES_MOUSE` описана в `docs/*/config.md`, `docs/*/tui.md`, `readme.md`,
  `.env.example`. Тесты: `internal/term/keys_test.go` (SGR press/release/колесо/кнопки/модификаторы/
  motion/битые/соседние), `internal/config/config_test.go` (`ARES_MOUSE`), TUI `mouse_test.go`.

### English
- **Mouse** (`internal/term/keys.go`, `internal/config/config.go`, `internal/interfaces/tui/terminal.go`,
  `app.go`, `dialog.go`, `input.go`, `treedlg.go`, no i18n needed): the decoder parses SGR mouse
  `CSI < b ; x ; y M/m` → `KeyMouse` (`MouseButton`: left/middle/right, wheel up/down; 1-based
  `MouseCol`/`MouseRow`; `MouseRelease`; Shift/Alt/Ctrl from bits 4/8/16); motion (bit 32), malformed and
  truncated sequences → `KeyOther`; plain `M`/`m` runes and neighboring CSI/paste are unaffected.
  The fullscreen TUI enables normal tracking + SGR (`?1000h?1006h`) in `Enter()` and disables it
  (`?1006l?1000l`) in `Leave()` unless `ARES_MOUSE=0`/`false`/`off`/`no` (`Config.Mouse`, default on;
  when off the terminal keeps native text selection). Mouse events are intercepted in `handleKey` before
  dialogs/editor and never leak into text, filter or search.
  Main screen: wheel scrolls the transcript by 3 lines (clamped), right button = `Esc` (cancel the turn /
  dismiss popups), left button is a no-op. Dialogs (clicks outside the dialog rectangle are ignored): in
  select lists and the `/tree` dialog the wheel moves the selection by one row, left click selects a row,
  a repeated click on the selected row activates it (like `Enter`); in Yes/No confirmation a click on a
  button activates that button; info dialogs scroll by 3 lines on wheel; in the input dialog a click on
  the input row places the cursor by column (wide runes and masking included); right button in any dialog
  = `Esc`. Button releases are ignored (no drag). `ARES_MOUSE` is documented in `docs/*/config.md`,
  `docs/*/tui.md`, `readme.md`, `.env.example`. Tests: `internal/term/keys_test.go` (SGR
  press/release/wheel/buttons/modifiers/motion/malformed/neighbors), `internal/config/config_test.go`
  (`ARES_MOUSE`), TUI `mouse_test.go`.

---

## 2026-12-27 — читаемое дерево сессии `/tree`: ветвление, роли, поиск, фильтры, свёртка веток
## 2026-12-27 — readable session tree `/tree`: branching, roles, search, filters, branch folding

### Русский
- **Дерево сессии** (`internal/interfaces/tui/treedlg.go`, `app.go`, `format.go`, `tui.go`, i18n):
  `/tree` в полноэкранном TUI открывает новый полноэкранный диалог `treeDialog` вместо `selectDialog`
  (и двойной Esc в простое). Строка записи: коннекторы ветвления `├─`/`└─`/`│` (до 10 уровней, глубже
  `…`), индикатор свёртки `▾`/`▸ +N` (N скрытых потомков), маркер (`◉` текущий лист `LeafID` accent bold,
  `●` активная ветка accent, `○` вне ветки dim), локализованная роль (`user:`, `assistant:`,
  `tool <имя>:`, `compaction:`, `branch summary:`, `model:`, `thinking:`, `session:`), превью (с
  обрезкой по остатку ширины и `…`; для assistant без текста — имена tool calls, `model` —
  `provider/model`, `thinking` — уровень или «(не задано)», `session` — имя), справа время `HH:MM:SS`
  (из ISO-timestamp, иначе очищенная метка) и `[метка]`; при нехватке ширины сначала режется превью,
  время остаётся по возможности. Верхняя рамка: заголовок, режим фильтра, счётчик `N/M`, при поиске
  `Search: …`; нижняя — подсказка клавиш. Клавиши: `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`; печатный ввод —
  поиск по подстроке без учёта регистра по роли/превью/метке, `Backspace` стирает символ; `Ctrl+O` —
  цикл фильтров `all` → `no tools` → `user only` → `labeled` (дети скрытой записи поднимаются к
  ближайшему видимому предку); `←`/`Alt+←` — свернуть развёрнутый узел с детьми иначе к родителю;
  `→`/`Alt+→` — развернуть свёрнутый иначе к первому ребёнку; `Enter` — меню действий записи
  (`openTreeEntryAction` без изменений); `Esc` — очистить поиск, затем закрыть (`Ctrl+C` — как `Esc`).
  `FormatSessionTree(entries, active, labels, leafID, lang)` для line-режима печатает дерево в том же
  стиле (коннекторы, роли, маркеры, время и метка, без интерактива). Новые ключи i18n (EN+RU):
  `tui.tree.role.*`, `tui.tree.filter.*`, `tui.tree.search`, `tui.dlg.hint.tree`.
- **Ответ `ask_user` из диалога** (`question.go`, `app.go`, `parallel.go`): `answerActiveQuestion(text,
  keepDraft)` — выбор варианта в диалоге (Enter на опции / Ctrl+E) сохраняет черновик редактора
  (`keepDraft=true`), свободный ввод из редактора (`submit`) по-прежнему очищает редактор и подсказки;
  `finishSessionTurn` дополнительно сбрасывает `qOptions` и `qDlgDismissed`.
- **Тесты**: `internal/interfaces/tui/treedlg_test.go` (рендер коннекторов/нескольких корней/цикла,
  роли, маркеры листа и активной ветки, метки, правая колонка, усечение превью и глубины, fold `▸ +N`,
  навигация, поиск, 4 режима Ctrl+O, ←/→/Alt-стрелки, Enter → действия, пустая сессия, EN/RU), обновлены
  `tree_test.go`, `session_settings_test.go`, `double_escape_test.go`; в `ask_user_options_tui_test.go`
  добавлены `TestAskUserOptionsPreserveEditorDraft` и `TestFinishSessionTurnClearsQuestionOptions`.
- **Документация**: `docs/ru|en/tui.md` (раздел `/tree`: вид, клавиши, фильтры, fold), `docs/en/architecture.md`.

### English
- **Session tree** (`internal/interfaces/tui/treedlg.go`, `app.go`, `format.go`, `tui.go`, i18n): fullscreen
  `/tree` now opens a fullscreen `treeDialog` instead of `selectDialog` (and idle double Esc too). Entry row:
  branch connectors `├─`/`└─`/`│` (up to 10 levels, deeper `…`), fold indicator `▾`/`▸ +N` (N hidden
  descendants), marker (`◉` current `LeafID` leaf, accent bold; `●` active branch, accent; `○` outside, dim),
  localized role (`user:`, `assistant:`, `tool <name>:`, `compaction:`, `branch summary:`, `model:`,
  `thinking:`, `session:`), preview (cut to the remaining width with `…`; assistant without text — tool call
  names, `model` — `provider/model`, `thinking` — level or "(unset)", `session` — name), right column time
  `HH:MM:SS` (from ISO timestamps, otherwise the sanitized stamp) and `[label]`; when width is tight the
  preview is cut first and time stays where possible. Top border: title, filter mode, `N/M` counter,
  `Search: …` while searching; bottom border: key hint. Keys: `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`; printable
  typing — case-insensitive substring search over role/preview/label, `Backspace` deletes a character;
  `Ctrl+O` — filter cycle `all` → `no tools` → `user only` → `labeled` (children of a hidden entry are lifted
  to the nearest visible ancestor); `←`/`Alt+←` — fold an expanded node with children, otherwise jump to the
  parent; `→`/`Alt+→` — unfold a folded node, otherwise jump to the first child; `Enter` — entry actions
  (`openTreeEntryAction` unchanged); `Esc` — clear search, then close (`Ctrl+C` acts as `Esc`).
  `FormatSessionTree(entries, active, labels, leafID, lang)` prints the same style in line mode (connectors,
  roles, markers, time and label, no interactivity). New i18n keys (EN+RU): `tui.tree.role.*`,
  `tui.tree.filter.*`, `tui.tree.search`, `tui.dlg.hint.tree`.
- **`ask_user` dialog answers** (`question.go`, `app.go`, `parallel.go`): `answerActiveQuestion(text,
  keepDraft)` — picking an option in the dialog (Enter on an option / Ctrl+E) keeps the editor draft
  (`keepDraft=true`), free typing from the editor (`submit`) still clears the editor and suggestions;
  `finishSessionTurn` also clears `qOptions` and `qDlgDismissed`.
- **Tests**: `internal/interfaces/tui/treedlg_test.go` (connectors/multiple roots/cycle rendering, roles,
  leaf and active-branch markers, labels, right column, preview and depth truncation, `▸ +N` fold,
  navigation, search, all 4 Ctrl+O modes, ←/→/Alt arrows, Enter → actions, empty session, EN/RU), updated
  `tree_test.go`, `session_settings_test.go`, `double_escape_test.go`; `ask_user_options_tui_test.go` gained
  `TestAskUserOptionsPreserveEditorDraft` and `TestFinishSessionTurnClearsQuestionOptions`.
- **Docs**: `docs/ru|en/tui.md` (`/tree` section: view, keys, filters, fold), `docs/en/architecture.md`.

---

## 2026-12-27 — `ask_user` с вариантами ответа: диалог выбора, «Свой ответ…», дополнить (Ctrl+E)
## 2026-12-27 — `ask_user` with answer options: select dialog, custom answer, add details (Ctrl+E)

### Русский
- **Инструмент и контракт** (`internal/tools/registry.go`, `builtin/askuser.go`, `internal/agent/system.go`):
  новый необязательный параметр `options` — массив объектов `{label, description?}` (схема:
  `label` обязателен). `label`/`description` обрезаются по краям; элементы без непустого строкового
  `label`, не-объекты и не-массив `options` отбрасываются; не более 20 вариантов (`maxAskUserOptions`),
  лишние отбрасываются. Ответ при выборе варианта — его `label`. `Description` тула упоминает `options`.
  Типы `tools.AskUserOption{Label, Description}` и `tools.AskUserRequest{Question, Options}`; сигнатура
  `ToolContext.AskUser`/`RunOptions.AskUser` — `func(ctx, tools.AskUserRequest) (string, error)`.
  Остальное поведение (обязательный `question`, ошибка без интерактивного пользователя, trim ответа)
  прежнее; вопрос без `options` идёт старым путём.
- **Полноэкранный TUI** (`internal/interfaces/tui/question.go`, `parallel.go`, `app.go`, `dialog.go`,
  `render.go`, i18n): `questionEvent` несёт `options`; `runState`/`sessionRuntime` хранят `qOptions` и
  `qDlgDismissed` (копируются при detach/attach, чистятся при ответе/отмене/завершении хода).
  Блок вопроса в транскрипте выводит варианты `1) label — description` (тусклый стиль, перенос).
  Вопрос с непустыми `options` в активной сессии открывает `selectDialog` (заголовок — текст вопроса;
  пункты — варианты + последний «✎ Свой ответ…» / «✎ Custom answer…»; фильтр вводом, ↑/↓, Enter;
  подсказка `Enter — выбрать · Ctrl+E — дополнить · Esc — свой ответ`). Enter на варианте →
  `answerActiveQuestion(label)` (канал, user-блок, сброс ожидания/статуса); Enter на «Свой ответ…» и Esc
  закрывают диалог и оставляют свободный ввод (`qDlgDismissed=true`, повторно не открывается). `Ctrl+E`
  на варианте открывает `inputDialog` с предзаполненным `label` (курсор в конце): Enter отправляет
  исправленный/дополненный текст через `answerActiveQuestion`, Esc или пустой ввод возвращают к
  select-диалогу с прежним выделением (`Ctrl+E` на «Свой ответ…» — no-op). `selectDialog` получил
  `onCtrlE` и `Selected()`. Вопрос с вариантами у фоновой сессии диалог не открывает; при переключении
  на неё `attachSessionState` открывает диалог; `runFullscreen` вызывает `maybeOpenQuestionDialog()`
  после `drain()`. Новые ключи i18n (EN+RU): `tui.question.customOption`, `tui.question.editTitle`,
  `tui.question.editPrompt`, `tui.dlg.hint.question`.
- **Тесты**: `internal/tools/builtin/askuser_test.go` (схема с `options`, разбор/отбрасывание/лимит,
  старый контракт), `internal/agent/askuser_test.go` (`TestAskUserOptionsPropagateThroughRunOptions`,
  обновлённые сигнатуры), `internal/interfaces/tui/ask_user_options_tui_test.go`
  (`TestAskUserOptionsPick`, `…Custom`, `…Esc`, `…CtrlE`, `…Background`, `…Russian`,
  `TestAskUserNoOptionsNoDialog`).
- **Документация**: `docs/ru|en/tui.md` (варианты, клавиши, пример), `docs/en/agent.md` (контракт
  `ask_user`/`AskUserRequest`), `docs/en/architecture.md`, `readme.md`, `AGENTS.md`.

### English
- **Tool and contract** (`internal/tools/registry.go`, `builtin/askuser.go`, `internal/agent/system.go`):
  new optional `options` parameter — array of `{label, description?}` objects (`label` required in the
  schema). `label`/`description` are trimmed; items without a non-empty string `label`, non-object items
  and non-array `options` are dropped; at most 20 options (`maxAskUserOptions`), extras dropped. Picking
  an option returns its `label`. The tool `Description` mentions `options`. New types
  `tools.AskUserOption{Label, Description}` and `tools.AskUserRequest{Question, Options}`;
  `ToolContext.AskUser`/`RunOptions.AskUser` signature is `func(ctx, tools.AskUserRequest) (string, error)`.
  The rest (required `question`, no-interactive-user error, trimmed answer) is unchanged; a question
  without `options` keeps the old flow.
- **Fullscreen TUI** (`internal/interfaces/tui/question.go`, `parallel.go`, `app.go`, `dialog.go`,
  `render.go`, i18n): `questionEvent` carries `options`; `runState`/`sessionRuntime` store `qOptions` and
  `qDlgDismissed` (copied on detach/attach, cleared on answer/cancel/finish). The transcript question
  block lists options as `1) label — description` (dim, wrapped). An active-session question with
  non-empty `options` opens a `selectDialog` (title = question text; items = options + last
  `✎ Custom answer…`; type to filter, ↑/↓, Enter; hint `Enter — pick · Ctrl+E — add details · Esc — type
  your own answer`). Enter on an option → `answerActiveQuestion(label)` (channel, user block,
  awaiting/status cleared); Enter on custom and Esc close the dialog and leave free typing
  (`qDlgDismissed=true`, no reopen). `Ctrl+E` on an option opens an `inputDialog` prefilled with the
  `label` (cursor at end): Enter sends the edited/appended text via `answerActiveQuestion`, Esc or empty
  input returns to the select dialog with the same selection (`Ctrl+E` on custom is a no-op).
  `selectDialog` gained `onCtrlE` and `Selected()`. A background-session question with options opens no
  dialog; switching to it opens the dialog from `attachSessionState`; `runFullscreen` calls
  `maybeOpenQuestionDialog()` after `drain()`. New i18n keys (EN+RU): `tui.question.customOption`,
  `tui.question.editTitle`, `tui.question.editPrompt`, `tui.dlg.hint.question`.
- **Tests**: `internal/tools/builtin/askuser_test.go` (schema with `options`, parsing/dropping/cap, old
  contract), `internal/agent/askuser_test.go` (`TestAskUserOptionsPropagateThroughRunOptions`, updated
  signatures), `internal/interfaces/tui/ask_user_options_tui_test.go` (`TestAskUserOptionsPick`,
  `…Custom`, `…Esc`, `…CtrlE`, `…Background`, `…Russian`, `TestAskUserNoOptionsNoDialog`).
- **Docs**: `docs/ru|en/tui.md` (options, keys, example), `docs/en/agent.md` (`ask_user`/`AskUserRequest`
  contract), `docs/en/architecture.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-27 — Статистика по сессии: строка-итог после хода, `/detail` / `Alt+D`, кэш, цена, время инструментов
## 2026-12-27 — Per-session statistics: post-turn summary line, `/detail` / `Alt+D`, cache, cost, tool time

### Русский
- **Время инструментов и tool-записи** (`internal/agent/loop.go`, `compaction.go`, `branch.go`):
  `executeToolCall` замеряет `time.Since(start)` вокруг `Registry.Execute`; `AgentEvent.DurationMs` (для
  `EventToolResult`; у неисполненных/отменённых — 0, tool-запись не пишется). После исполнения
  инструмента через `OnUsage` пишется запись `llm.UsageRecord{Kind:"tool", Tool:<имя>, DurationMs,
  Role, SessionID, Timestamp}` в тот же `<session>.usage.jsonl`. Новые поля `UsageRecord`: `Kind`
  (`json:"kind,omitempty"`, пусто = LLM-вызов), `Tool` (`json:"tool,omitempty"`), `CostUSD`
  (`json:"cost_usd,omitempty"`). Старые файлы без `kind` читаются как LLM-вызовы.
- **Цена (cost)** (`internal/llm/types.go`, `client.go`): `Usage.CostUSD`;
  `parseOpenAIUsage` читает `usage.cost`, при отсутствии/нуле — `usage.total_cost`, нечисловое → 0
  (обычный и стрим-ответ; Anthropic cost не отдаёт). Цена пишется из usage в `loop.go`,
  `compaction.go`, `branch.go`.
- **Агрегация** (`internal/storage/usage.go`): `UsageAggregate` дополнен `CacheCreationTokens`,
  `CacheReadTokens`, `CostUSD` (суммируются в `Totals`/`ByRole`/`ByModel`/`ByProvider`/`ByReasoningEffort`);
  `UsageStats` — `ToolCalls`, `ToolDurationMs`, `Tools []ToolAggregate{Name, Calls, DurationMs}`
  (сортировка DurationMs desc, Calls desc, Name). Записи `kind:"tool"` в LLM-агрегаты, `Models`,
  `ByModel`, `ByProvider`, `ByReasoningEffort` не входят; рекурсия по субагентам сохранена.
  `usage_stats` JSON получает новые поля; строка контекста TUI (`context.go`) берёт последнюю
  LLM-запись (пропуская tool-записи).
- **Строка-итог после хода** (`internal/interfaces/tui/format.go`, i18n): EN `Usage: calls=… prompt=…
  completion=… reasoning=… cache_read=… total=… · LLM …s` + опционально `cache_write=…`, `tools: N · Xs`,
  `cost: $0.0000`, `models: …`; RU `Итог: вызовов=… prompt=… completion=… reasoning=… cache_read=…
  total=… · LLM …с` + `cache_write=…`, `инструменты: N · Xс`, `цена: $0.0000`, `модели: …`.
  Тот же формат в line-режиме TUI. `/session details` показывает кэш, инструменты (если >0) и цену
  (если >0); headless `ares run` (`cli.summary`) дописывает `cache: read=… write=…`, `tools: N · X s`,
  `cost: $0.0000` при ненулевых значениях.
- **`/detail` и `Alt+D`** (`internal/interfaces/tui/app.go`, `suggest.go`, `format.go`, `tui.go`, i18n):
  новая встроенная команда `/detail` (14 команд; `Immediate`, `tui.cmd.detail.desc`) и `Alt+D` в
  `handleKey` открывают info-диалог со снимком `Storage.UsageStats(sessionID)` на момент открытия:
  id сессии, роль, число сессий (субагенты входят), модели; **Токены** (вызовы LLM, prompt с кэшем
  read/write, completion, reasoning, всего); **Время** (LLM всего и в среднем, инструменты: вызовов,
  всего, в среднем, разбивка по инструментам по времени desc); **Модели** (вызовов,
  prompt/completion/кэш/всего/время/цена); **Цена** только если `CostUSD > 0` (итого и по моделям).
  `/detail` разрешён во время хода/операции и ожидания ответа `ask_user` (рядом с `/sessions`), ход и
  вопрос не затрагиваются. В line-режиме `/detail` печатает тот же текст. i18n: `tui.cmd.detail.desc`,
  `tui.dlg.detail.title`, `tui.detail.*`, `tui.usageSummary(.tools/.cost/.models)`,
  `tui.session.usage.cache/tools/cost`, `cli.summary.cache/tools/cost` (EN+RU).
- **Документация**: `docs/ru/tui.md`, `docs/en/tui.md`, `docs/ru/cli-rpc.md`, `docs/en/cli-rpc.md`,
  `docs/en/architecture.md`, `readme.md`, `AGENTS.md`. Тесты: `internal/llm/client_test.go`,
  `internal/storage/usage_test.go`, `internal/agent/usage_tool_test.go`, `internal/interfaces/tui/detail_test.go`,
  обновлены `suggest_test.go`, `instant_commands_test.go`, `cli_test.go`, `agent_test.go`, `web_test.go`.

### English
- **Tool time and tool records** (`internal/agent/loop.go`, `compaction.go`, `branch.go`): `executeToolCall`
  measures `time.Since(start)` around `Registry.Execute`; `AgentEvent.DurationMs` on `EventToolResult`
  (0 for unexecuted/cancelled tools, no tool record written). After a tool runs, `OnUsage` gets
  `llm.UsageRecord{Kind:"tool", Tool:<name>, DurationMs, Role, SessionID, Timestamp}` appended to the same
  `<session>.usage.jsonl`. New `UsageRecord` fields: `Kind` (`json:"kind,omitempty"`, empty = LLM call),
  `Tool` (`json:"tool,omitempty"`), `CostUSD` (`json:"cost_usd,omitempty"`). Old files without `kind` read
  as LLM calls.
- **Cost** (`internal/llm/types.go`, `client.go`): `Usage.CostUSD`; `parseOpenAIUsage` reads `usage.cost`,
  falls back to `usage.total_cost`, non-numeric → 0 (normal and stream responses; Anthropic has no cost).
  Written from usage in `loop.go`, `compaction.go`, `branch.go`.
- **Aggregation** (`internal/storage/usage.go`): `UsageAggregate` adds `CacheCreationTokens`,
  `CacheReadTokens`, `CostUSD` (summed in `Totals`/`ByRole`/`ByModel`/`ByProvider`/`ByReasoningEffort`);
  `UsageStats` adds `ToolCalls`, `ToolDurationMs`, `Tools []ToolAggregate{Name, Calls, DurationMs}` (sorted
  DurationMs desc, Calls desc, Name). `kind:"tool"` records never enter LLM aggregates, `Models`,
  `ByModel`, `ByProvider`, `ByReasoningEffort`; subagent recursion unchanged. `usage_stats` JSON gains the
  new fields; the TUI context line (`context.go`) takes the last LLM record (skipping tool records).
- **Post-turn summary line** (`internal/interfaces/tui/format.go`, i18n): EN `Usage: calls=… prompt=…
  completion=… reasoning=… cache_read=… total=… · LLM …s` plus optional `cache_write=…`, `tools: N · Xs`,
  `cost: $0.0000`, `models: …`; RU `Итог: вызовов=… prompt=… completion=… reasoning=… cache_read=…
  total=… · LLM …с` + `cache_write=…`, `инструменты: N · Xс`, `цена: $0.0000`, `модели: …`. Same format
  in line mode. `/session details` shows cache, tools (if >0) and cost (if >0); headless `ares run`
  (`cli.summary`) appends `cache: read=… write=…`, `tools: N · X s`, `cost: $0.0000` when non-zero.
- **`/detail` and `Alt+D`** (`internal/interfaces/tui/app.go`, `suggest.go`, `format.go`, `tui.go`, i18n):
  new built-in `/detail` (14 commands; `Immediate`, `tui.cmd.detail.desc`) and `Alt+D` in `handleKey` open
  an info dialog with a `Storage.UsageStats(sessionID)` snapshot at open time: session id, role, sessions
  count (subagents included), models; **Tokens** (LLM calls, prompt with cache read/write, completion,
  reasoning, total); **Time** (LLM total and average, tools: calls/total/average and per-tool breakdown by
  duration desc); **Models** (calls, prompt/completion/cache/total/time/cost); **Cost** only when
  `CostUSD > 0` (total and per model). `/detail` is allowed during a turn/operation and while awaiting an
  `ask_user` answer (next to `/sessions`) without touching the turn or question. Line mode `/detail`
  prints the same text. i18n: `tui.cmd.detail.desc`, `tui.dlg.detail.title`, `tui.detail.*`,
  `tui.usageSummary(.tools/.cost/.models)`, `tui.session.usage.cache/tools/cost`,
  `cli.summary.cache/tools/cost` (EN+RU).
- **Documentation**: `docs/ru/tui.md`, `docs/en/tui.md`, `docs/ru/cli-rpc.md`, `docs/en/cli-rpc.md`,
  `docs/en/architecture.md`, `readme.md`, `AGENTS.md`. Tests: `internal/llm/client_test.go`,
  `internal/storage/usage_test.go`, `internal/agent/usage_tool_test.go`, `internal/interfaces/tui/detail_test.go`,
  updated `suggest_test.go`, `instant_commands_test.go`, `cli_test.go`, `agent_test.go`, `web_test.go`.

---

## 2026-12-27 — TUI: диалоги ~85% экрана, строка занятого контекста в футере с настройкой отключения
## 2026-12-27 — TUI: dialogs at ~85% of the screen, context usage line above the footer with a disable setting

### Русский
- **Диалоги ~85% экрана (п.6)** (`internal/interfaces/tui/dialog.go`, `app.go`, `dialog_test.go`):
  `dialogWidth(termW)` = `termW*85/100`, но не уже 72 колонок (на 80-колоночных не хуже прежнего), не шире
  `termW − 2` и не меньше 20 (20×20 → 20, 24 → 22, 30 → 28, 40 → 38, 80 → 72, 100 → 85, 120 → 102,
  200 → 170). Высота оверлея `overlayMaxRows(termH)` = `max(3, termH*85/100)` (было `termH − 2`) — список,
  info, confirm и input растягиваются до ~85% высоты терминала. В `selectDialog` доля ширины под метку
  увеличена с `cw/2` до `cw*3/5` (длинные метки читаются целиком, описание усекается по остатку).
- **Строка занятого контекста в футере (п.7)** (`internal/interfaces/tui/context.go`, `app.go`,
  `parallel.go`, `menu.go`): над строкой футера в полноэкранном TUI выводится тусклая строка
  `Контекст: 71 912 / 128 000 (56%) · кэш 71 552 · свободно 56 088` (EN `Context: … · cache … · free …`;
  без usage — `Контекст: 0 / 128 000 (0%) · свободно 128 000`; процент >100 показывается как есть,
  `свободно` не меньше 0, кэш — только при >0). Источник — последняя usage-запись активной сессии
  (`Storage.GetUsage`, персистентный файл, переживает перезапуск), окно — `ARES_CONTEXT_WINDOW`
  (128 000 по умолчанию). Кэш значения обновляется при смене/старте сессии, по событиям хода
  (`assistant_text`, `tool_result`, `done`; не на дельту и не на каждый кадр) и в конце хода.
- **Настройка отключения**: `ARES_STATUS_CONTEXT` (`0`/`false`/`off`/`no` — выкл, пусто — вкл; новый
  `config.ParseBoolDefaultOn`, поле `config.Config.StatusContext`), пункт `/settings` «Строка контекста»
  (`вкл`/`выкл`) сохраняет ключ в `ares.db` и применяется на лету. Строка не показывается на терминалах
  ниже 7 строк. В `self_config` ключ не добавлен. i18n: `tui.fs.contextLine/contextCache/contextFree`,
  `tui.settings.item.statusContext`, `tui.settings.on/off` (EN+RU).
- **Документация**: `docs/ru/config.md`, `docs/en/config.md`, `docs/ru/tui.md`, `docs/en/tui.md`,
  `readme.md`, `.env.example`.

### English
- **Dialogs at ~85% of the screen (item 6)** (`internal/interfaces/tui/dialog.go`, `app.go`, `dialog_test.go`):
  `dialogWidth(termW)` = `termW*85/100`, but never narrower than 72 columns (no regression on 80-column
  terminals), never wider than `termW − 2` and at least 20 (20×20 → 20, 24 → 22, 30 → 28, 40 → 38, 80 → 72,
  100 → 85, 120 → 102, 200 → 170). Overlay height `overlayMaxRows(termH)` = `max(3, termH*85/100)` (was
  `termH − 2`): list, info, confirm and input dialogs grow to ~85% of the terminal height. In `selectDialog`
  the label column share is raised from `cw/2` to `cw*3/5` (long labels read in full, the description is
  truncated to the rest).
- **Context usage line above the footer (item 7)** (`internal/interfaces/tui/context.go`, `app.go`,
  `parallel.go`, `menu.go`): a dim line above the footer of the fullscreen TUI:
  `Context: 71 912 / 128 000 (56%) · cache 71 552 · free 56 088` (RU `Контекст: … · кэш … · свободно …`;
  with no usage yet — `Context: 0 / 128 000 (0%) · free 128 000`; >100% is shown as is, free is never
  negative, cache only when >0). Source: the last usage record of the active session (`Storage.GetUsage`,
  persistent file, survives restart), window: `ARES_CONTEXT_WINDOW` (default 128 000). The cached value is
  refreshed on session start/switch, on turn events (`assistant_text`, `tool_result`, `done`; not on deltas
  or every frame) and at turn end.
- **Disable setting**: `ARES_STATUS_CONTEXT` (`0`/`false`/`off`/`no` — off, empty — on; new
  `config.ParseBoolDefaultOn`, `config.Config.StatusContext`); `/settings` item "Context line" (on/off)
  persists the key in `ares.db` and applies live. The line is hidden on terminals lower than 7 rows. Not
  added to `self_config`. i18n: `tui.fs.contextLine/contextCache/contextFree`,
  `tui.settings.item.statusContext`, `tui.settings.on/off` (EN+RU).
- **Documentation**: `docs/ru/config.md`, `docs/en/config.md`, `docs/ru/tui.md`, `docs/en/tui.md`,
  `readme.md`, `.env.example`.

---

## 2026-12-27 — Надёжность агента: шаги без лимита, санитайзер истории, прерванные тулы, таймауты self_checks
## 2026-12-27 — Agent resilience: unlimited steps, history sanitizer, interrupted tools, self_checks timeouts

### Русский
- **Лимит шагов: `0` = без ограничения (новый дефолт)** (`internal/config/config.go`,
  `internal/agent/loop.go`, `internal/roles/roles.go`, `internal/i18n/catalog.go`): `ARES_MAX_STEPS`
  пустой/невалидный/отрицательный/`0` → `0` (без ограничения), положительное число — прежний лимит
  и останов `StopMaxSteps`. В `agents.json`/`roles.json` `max_steps`/`steps` разрешает `0` (раньше
  требовалось `>= 1`), отрицательные — ошибка (`roles.error.maxSteps`: `>= 0 (0 = unlimited)`); явный `0`
  в файле не перекрывается глобальным `ARES_MAX_STEPS`, незаданное поле его наследует. При `0` останов
  `StopMaxSteps` и примечание субагенту о лимите недостижимы.
- **Санитайзер истории перед запросом к LLM** (`internal/agent/history.go`, `loop.go`): `sanitizeHistory`
  возвращает новый срез (вход и стор не меняются); после каждого assistant с `tool_calls` гарантированы
  tool-сообщения на каждый `tool_call_id` (недостающие синтезируются как
  `Error: interrupted (session resumed)` в порядке `tool_calls`), осиротевшие и дублирующиеся
  tool-сообщения удаляются, остальной порядок сохраняется. Применяется при сборке `messages` в `RunAgent`
  и после замены истории в `recoverOverflow` — сессия больше не «залипает» на HTTP 400 после падения
  процесса между записью assistant с tool_calls и tool-ответов.
- **Прерванные вызовы инструментов при отмене контекста (Esc)** (`internal/agent/loop.go`):
  `executeToolCall` при уже отменённом `ctx` не запускает инструмент и сразу кладёт в историю/события
  результат `Error: interrupted (cancelled)`; на каждый `tool_call` из assistant в историю через `push`
  попадает tool-сообщение (и в последовательном, и в параллельном режиме).
- **Раздельные таймауты `self_checks`/`self_merge`** (`internal/tools/builtin/self.go`): build — 5 мин,
  vet — 5 мин, test — 20 мин (вместо общего 5-минутного на все проверки, из-за которого полный
  `go test ./...` всегда давал `[test: TIMEOUT]`); каждая проверка со своим context/timeout.
- **Документация**: `docs/ru/config.md`, `docs/en/config.md`, `docs/en/agent.md`, `docs/en/architecture.md`,
  `readme.md`, `AGENTS.md`, `.env.example`.

### English
- **Step limit: `0` = unlimited (new default)** (`internal/config/config.go`, `internal/agent/loop.go`,
  `internal/roles/roles.go`, `internal/i18n/catalog.go`): `ARES_MAX_STEPS` empty/invalid/negative/`0` →
  `0` (no limit), a positive value keeps the old limit and `StopMaxSteps`. In `agents.json`/`roles.json`
  `max_steps`/`steps` accepts `0` (previously `>= 1`), negative values are an error
  (`roles.error.maxSteps`: `>= 0 (0 = unlimited)`); an explicit `0` in the file is not overridden by the
  global `ARES_MAX_STEPS`, an unset field inherits it. With `0` the `StopMaxSteps` stop and the subagent
  step-limit note are unreachable.
- **History sanitizer before LLM requests** (`internal/agent/history.go`, `loop.go`): `sanitizeHistory`
  returns a new slice (input and store are not modified); every assistant with `tool_calls` is followed by
  a tool message for each `tool_call_id` (missing ones are synthesized as
  `Error: interrupted (session resumed)` in `tool_calls` order), orphaned and duplicate tool messages are
  dropped, the rest of the order is preserved. Applied when building `messages` in `RunAgent` and after
  the history replacement in `recoverOverflow` — a session no longer gets stuck on HTTP 400 after the
  process dies between writing an assistant with tool_calls and its tool results.
- **Interrupted tool calls on context cancellation (Esc)** (`internal/agent/loop.go`): with an already
  canceled `ctx`, `executeToolCall` does not run the tool and records `Error: interrupted (cancelled)` in
  history/events; every `tool_call` from the assistant gets a tool message pushed into history in both
  sequential and parallel modes.
- **Separate `self_checks`/`self_merge` timeouts** (`internal/tools/builtin/self.go`): build — 5 min,
  vet — 5 min, test — 20 min (instead of one shared 5-minute timeout that made a full `go test ./...`
  always return `[test: TIMEOUT]`); each check has its own context/timeout.
- **Docs**: `docs/ru/config.md`, `docs/en/config.md`, `docs/en/agent.md`, `docs/en/architecture.md`,
  `readme.md`, `AGENTS.md`, `.env.example`.

---

## 2026-12-26 — Предложение подключить LLM-провайдера при первом запуске
## 2026-12-26 — Offer to connect an LLM provider on first start

### Русский
- **Необязательное предложение подключить провайдера при первом запуске** (`internal/setup/connect.go`,
  `internal/interfaces/tui/tui.go`, `internal/cli/modes.go`, `internal/cli/stage2.go`): если при запуске
  TUI/CLI ни один LLM-провайдер не подключён (`setup.AnyProviderConnected`: нет ключа в `provider_keys`
  в ares.db, не заданы KeyEnv пресетов и `AI_API_KEY`/`ARES_API_KEY` в окружении), ARES предлагает
  подключить провайдера (`setup.OfferProviderConnect`) — мастер выбора провайдера, модели и ключа.
  Шаг необязательный: можно отказаться (Enter/`n`) и подключить позже — `ares setup`, а в TUI
  `/settings` → «Подключить провайдера». Отказ не считается ошибкой и ничего не пишет в настройки.
- **Неинтерактивный режим**: вместо жёсткой ошибки — подсказка в stderr; stdout JSON-режима остаётся
  чистым. Прежний обязательный мастер `setup.EnsureConfigured` больше не вызывается из точек входа.
- **i18n**: ключи `setup.connect.none`, `setup.connect.offer`, `setup.connect.hint`,
  `setup.connect.nonInteractive` (RU/EN).

### English
- **Optional offer to connect a provider on first start** (`internal/setup/connect.go`,
  `internal/interfaces/tui/tui.go`, `internal/cli/modes.go`, `internal/cli/stage2.go`): when the TUI/CLI
  starts and no LLM provider is connected (`setup.AnyProviderConnected`: no key in `provider_keys` in
  ares.db, no preset KeyEnv and no `AI_API_KEY`/`ARES_API_KEY` in the environment), ARES offers to
  connect a provider (`setup.OfferProviderConnect`) — the provider/model/key wizard. The step is
  optional: decline (Enter/`n`) and connect later via `ares setup` or, in the TUI, `/settings` →
  "Connect a provider". Declining is not an error and writes nothing to the settings.
- **Non-interactive mode**: instead of a hard error a hint is printed to stderr; stdout of JSON mode
  stays clean. The former mandatory `setup.EnsureConfigured` wizard is no longer called from the entry
  points.
- **i18n**: keys `setup.connect.none`, `setup.connect.offer`, `setup.connect.hint`,
  `setup.connect.nonInteractive` (RU/EN).

---

## 2026-12-26 — Переключатель сессий `Alt+S` и поиск `Ctrl+F` в диалогах TUI
## 2026-12-26 — `Alt+S` session switcher and `Ctrl+F` dialog search in the TUI

### Русский
- **Переключатель сессий (`Alt+S`, только полноэкранный TUI)** (`internal/interfaces/tui/switcher.go`,
  `app.go`, `dialog.go`): `Alt+S` (декодируется из `ESC s`, указан в `tui.help.keys` и подсказке
  `tui.fs.hint`) открывает список сессий; в диалогах игнорируется; работает, пока активный ход
  выполняется или ждёт ответа `ask_user` (переключение через `switchToSession` сохраняет фоновые ходы и
  ожидающие вопросы). Список: только primary-capable сессии; порядок — ожидающие ответа первыми (`? ` +
  «ждёт ответа»; ожидание важнее выполнения), затем выполняющиеся без ожидания (`● `), затем остальные;
  внутри групп по `UpdatedAt` desc (при равенстве — id); текущая сессия помечена «текущая» (EN
  `current`) в описании. Область по умолчанию — текущий проект/папка активной сессии: при наличии
  эффективных проектов — сессии с любым общим именем проекта (без учёта регистра); иначе папка: корни =
  эффективные workspace активной сессии или `rt.Workspace` как фолбэк, включаются сессии с
  пересекающимися workspace (совпадение/вложенность/родитель; на Windows без учёта регистра); текущая
  сессия входит в список, только если попадает в область (в «все» — всегда); без проектов и корней
  список падает на все сессии при заголовке «текущая папка».
  Заголовки: «Сессии — текущий проект» / «Сессии — текущая папка» / «Сессии — все» (EN `Sessions —
  current project` / `Sessions — current folder` / `Sessions — all`); подсказка «Enter — выбрать ·
  Ctrl+F — область · ввод — поиск · Esc — закрыть» (EN `Enter — switch · Ctrl+F — scope · type —
  search · Esc — close`; RU-подсказка сокращена и помещается в нижнюю рамку диалога). `Ctrl+F` в переключателе переключает область текущая ↔ все: перестраивает
  элементы с живыми статусами и сортировкой, очищает текстовый фильтр, выбирает текущую сессию (или
  первый элемент), обновляет заголовок/подсказку, диалог остаётся открытым. Ввод фильтрует список
  (fuzzy без учёта регистра), Backspace/Ctrl+U правят/очищают, Enter переключает на выбранную сессию
  (живой runtime фоновой сессии или транскрипт; фоновые ходы и вопросы сохраняются), Esc закрывает. В
  построчном режиме переключателя `Alt+S` и диалогов `Ctrl+F` нет.
- **Поиск в диалогах (`Ctrl+F`)**: в любом `selectDialog` (пикер `/sessions`, проекты, воркспейсы,
  знания, модели, агент, настройки агентов, меню настроек, менеджеры реестров и т.д.) `Ctrl+F` очищает
  текущий фильтр и меняет подсказку диалога на локализованную подсказку поиска «Ввод — фильтр · Enter —
  выбрать · Esc — закрыть» (EN `Type to filter · Enter — select · Esc — close`; ключ
  `tui.dlg.hint.search`); ввод фильтрует как раньше (fuzzy без учёта регистра по метке/описанию),
  Backspace/Ctrl+U правят/очищают, Enter выбирает, Esc по-прежнему закрывает диалог (даже с непустым
  фильтром; Ctrl+U очищает). Переключатель сессий перехватывает `Ctrl+F` для переключения области.
- **`/sessions` и подсказки**: пикер `/sessions` и подсказки аргумента `/sessions <id>` используют тот же
  порядок (`orderSessionsForPicker`: ожидающие → выполняющиеся → недавние по `UpdatedAt` desc) и маркеры
  `? `/`● ` (`sessionPickItem`); фильтры `--workspace/--project/--task` не меняются.
- **i18n и подсказки**: ключи `tui.dlg.hint.search`, `tui.sessions.currentDesc`,
  `tui.switcher.title.{project,folder,all}`, `tui.switcher.hint` (EN/RU); `tui.fs.hint` и `tui.help.keys`
  перечисляют `Alt+S` (переключатель сессий).
- **Тесты**: новый `internal/interfaces/tui/session_switcher_test.go` — `TestSessionSwitcherAltSOpens`
  (подтесты `idle and esc`, `while turn running`, `while awaiting question`, `raw fullscreen input`),
  `TestSessionSwitcherOrderingAndMarkers`, `TestSessionSwitcherScopeProjectFolderFallback` (`project`,
  `folder nested and containing`, `rt workspace fallback`, `no roots falls back to all`),
  `TestSessionSwitcherCtrlFScopeToggle`, `TestSessionSwitcherCtrlFFallbackFirstItem`,
  `TestSessionSwitcherTypingFilter`, `TestSessionSwitcherSelectWaitingAndRunning` (`waiting`, `running
  live runtime`), `TestSelectDialogCtrlFSearchMode`, `TestCtrlFInAppSelectDialogs`,
  `TestSessionsPickerOrderingAndSuggestions`, `TestSwitcherHelpAndRussian`; обновлены тесты пикера
  `/sessions` (порядок/маркеры).
- **Документация**: `docs/en|ru/tui.md` (разделы «Переключатель сессий (`Alt+S`)», «Фильтр/поиск в
  диалогах (`Ctrl+F`)», клавиши, диалоги, `/sessions`, `/help`), `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Пост-ревью**: область переключателя строгая — текущая сессия не добавляется принудительно в
  «текущий проект/папку» (входит, только если совпадает; в «все» есть всегда), после `Ctrl+F` при
  отсутствии текущей выбирается первый элемент; RU-подсказка `tui.switcher.hint` сокращена до «Enter — выбрать · Ctrl+F — область ·
  ввод — поиск · Esc — закрыть» и полностью помещается в нижнюю рамку диалога (все четыре действия
  видны); `Alt+S` добавлен в подсказку идущего хода `tui.fs.hintRunning` (EN/RU); поле `searchMode`
  удалено — `Ctrl+F` просто очищает фильтр и меняет подсказку на `tui.dlg.hint.search` (тесты
  проверяют подсказку/поведение); в строку клавиш диалогов `tui.help.keys` добавлено `Ctrl+F —
  search/filter in dialogs` / «Ctrl+F — поиск/фильтр в диалогах»; новые проверки — рендер нижней
  рамки переключателя (RU/EN, ширина 72), `hintRunning` с `Alt+S`, подтесты области (`windows paths
  case-insensitive`, ложный префикс `root`/`rootbar`, регистронезависимое имя проекта), тест
  `TestSessionSwitcherCtrlFFallbackFirstItem` (выбор первого элемента, если текущей сессии нет в
  области); доки синхронизированы.

### English
- **Session switcher (`Alt+S`, fullscreen only)** (`internal/interfaces/tui/switcher.go`, `app.go`,
  `dialog.go`): `Alt+S` (decoded from `ESC s`, listed in `tui.help.keys` and `tui.fs.hint`) opens the
  session list; ignored inside dialogs; works while the active turn runs or waits for an `ask_user`
  answer (switching via `switchToSession` preserves background turns and pending questions). The list
  shows primary-capable sessions only; order: waiting for an answer first (`? ` + `waiting for answer`;
  waiting wins over running), then running non-waiting (`● `), then the rest; within groups `UpdatedAt`
  desc (tie id); the current session is marked `current` (RU «текущая») in the description. Default
  scope = the active session's current project/folder: with effective projects — sessions sharing any
  project name (case-insensitive); otherwise folder: roots = the active session's effective workspaces
  or `rt.Workspace` as fallback, including sessions with intersecting workspaces (equal/nested/
  containing; case-insensitive on Windows); the current session is included only if it matches the
  scope (always present in "all"); with no projects and no roots the list falls back to all sessions
  while the title says current folder. Titles: `Sessions —
  current project` / `Sessions — current folder` / `Sessions — all` (RU «Сессии — текущий проект» /
  «Сессии — текущая папка» / «Сессии — все»); hint `Enter — switch · Ctrl+F — scope · type — search ·
  Esc — close` (RU «Enter — выбрать · Ctrl+F — область · ввод — поиск · Esc — закрыть»; fits the
dialog bottom border). `Ctrl+F`
  inside the switcher toggles scope current ↔ all: rebuilds items with live statuses/sort, clears the
  text filter, selects the current session (or the first item), updates title/hint, keeps the dialog
  open. Typing filters the list (case-insensitive fuzzy); Backspace/Ctrl+U edit/clear; Enter switches to
  the selected session (live background runtime or transcript; background runs/pending questions
  preserved); Esc closes. Line mode has no `Alt+S` switcher and no `Ctrl+F` dialogs.
- **Dialog search (`Ctrl+F`)**: in every `selectDialog` (`/sessions` picker, projects, workspaces,
  knowledge, models, agent, agent settings, settings menus, registry managers, etc.) `Ctrl+F` clears
  the current filter and switches the dialog hint to the localized search hint `Type to filter · Enter
  — select · Esc — close` (RU «Ввод — фильтр · Enter — выбрать · Esc — закрыть»; key
  `tui.dlg.hint.search`); typing filters as before (case-insensitive fuzzy over label/description),
  Backspace/Ctrl+U edit/clear, Enter selects, Esc still closes the dialog (even with a non-empty filter;
  Ctrl+U clears). The session switcher overrides `Ctrl+F` for its scope toggle.
- **`/sessions` and suggestions**: the `/sessions` picker and `/sessions <id>` argument suggestions use
  the same order (`orderSessionsForPicker`: waiting → running → recent by `UpdatedAt` desc) and `? `/`● `
  markers (`sessionPickItem`); `--workspace/--project/--task` filters are unchanged.
- **i18n and hints**: keys `tui.dlg.hint.search`, `tui.sessions.currentDesc`,
  `tui.switcher.title.{project,folder,all}`, `tui.switcher.hint` (EN/RU); `tui.fs.hint` and
  `tui.help.keys` list `Alt+S` (session switcher).
- **Tests**: new `internal/interfaces/tui/session_switcher_test.go` — `TestSessionSwitcherAltSOpens`
  (subtests `idle and esc`, `while turn running`, `while awaiting question`, `raw fullscreen input`),
  `TestSessionSwitcherOrderingAndMarkers`, `TestSessionSwitcherScopeProjectFolderFallback` (`project`,
  `folder nested and containing`, `rt workspace fallback`, `no roots falls back to all`),
  `TestSessionSwitcherCtrlFScopeToggle`, `TestSessionSwitcherCtrlFFallbackFirstItem`,
  `TestSessionSwitcherTypingFilter`, `TestSessionSwitcherSelectWaitingAndRunning` (`waiting`, `running
  live runtime`), `TestSelectDialogCtrlFSearchMode`, `TestCtrlFInAppSelectDialogs`,
  `TestSessionsPickerOrderingAndSuggestions`, `TestSwitcherHelpAndRussian`; updated `/sessions` picker
  tests (order/markers).
- **Docs**: `docs/en|ru/tui.md` ("Session switcher (`Alt+S`)", "Dialog filter/search (`Ctrl+F`)"
  sections, keys, dialogs, `/sessions`, `/help`), `docs/en/architecture.md`, `docs/en/testing.md`,
  `readme.md`, `AGENTS.md`.
- **Post-review**: the switcher scope is strict — the current session is not force-included in the
  current project/folder (it appears only if it matches; always present in "all"), and after `Ctrl+F`
  the first item is selected when the current session is absent; the RU `tui.switcher.hint` was
  shortened to «Enter — выбрать · Ctrl+F — область ·
  ввод — поиск · Esc — закрыть» and fits the dialog bottom border (all four actions visible); `Alt+S`
  was added to the running-turn hint `tui.fs.hintRunning` (EN/RU); the `searchMode` field was removed —
  `Ctrl+F` simply clears the filter and switches the hint to `tui.dlg.hint.search` (tests assert
  hint/behavior); the help keys dialog line now includes `Ctrl+F — search/filter in dialogs` / «Ctrl+F —
  поиск/фильтр в диалогах»; new checks — switcher bottom-border rendering (RU/EN, width 72),
  `hintRunning` with `Alt+S`, scope subtests (`windows paths case-insensitive`, false prefix
  `root`/`rootbar`, case-insensitive project name), `TestSessionSwitcherCtrlFFallbackFirstItem` (first
  item selected when the current session is absent from the scope); docs synced.

---

## 2026-12-26 — Инструмент `ask_user`: вопросы агента пользователю в TUI, ожидание ответа и уведомления
## 2026-12-26 — `ask_user` tool: agent questions to the user in the TUI, waiting and notifications

### Русский
- **Инструмент `ask_user`** (`internal/tools/builtin/askuser.go`, `internal/tools/registry.go`,
  `internal/agent/system.go`, `internal/roles/roles.go`, `internal/app/app.go`): параметр
  `{"question": string}` (обязательный, непустой; пустой/отсутствующий/не-строка →
  `ask_user: question is required`), `ExecutionMode: "sequential"`; доступен только основным агентам —
  `orchestrator_smart`, `orchestrator`, `build`, `plan` (`orchestratorTools`/`buildTools`/`planTools`;
  у `worker`, `reviewer`, `worker-very-smart` его нет; read-only проверка `plan` его не блокирует);
  в `BuiltinToolNames`. Вызывает `ToolContext.AskUser(ctx, question)` (заполняется из
  `RunOptions.AskUser` для корневого запуска; субагентам не передаётся; прямой `RunAgent` —
  `ToolContext.AskUser`), возвращает ответ пользователя без крайних пробелов как результат инструмента —
  агент продолжает тот же ход; ошибка callback'а оборачивается `ask_user: <err>`. Без интерактивного
  пользователя (построчный режим TUI, `ares run`, RPC, веб, субагенты; callback `nil`) возвращается
  локализованная ошибка «ask_user: в этом запуске нет интерактивного пользователя; задайте вопрос в
  финальном ответе» / "ask_user: no interactive user is available in this run; ask the question in your
  final reply instead", и агент задаёт вопрос в финальном ответе.
- **Поток вопроса в полноэкранном TUI** (`internal/interfaces/tui/question.go`, `parallel.go`,
  `app.go`, `render.go`): при вызове `ask_user` в транскрипт сессии добавляется блок вопроса `? Агент
  спрашивает: <вопрос>` (EN `? Agent asks: …`); у активной сессии статус-подсказка «Жду ответа —
  введите ответ и нажмите Enter» (EN "Waiting for your answer — type it and press Enter") и best-effort
  звонок терминала (`\a`); фоновая сессия не трогает активный транскрипт/статус. Уведомления: бейдж в
  футере `? M в ожидании` (EN `? M waiting`) рядом с `● N running` через ` · `; в `/sessions` маркер
  `? ` + описание «ждёт ответа»/`waiting for answer` (важнее маркера `● ` выполнения). Ответ: пока
  активная сессия ждёт, из встроенных слеш-команд выполняется только `/sessions` (пикер/переключение
  с сохранением вопроса в runtime ожидающей сессии), остальные встроенные команды (`/help`, `/agent`,
  `/evolution`, `/session` включая compact, `/tree`, `/model`, `/thinking`, `/settings`, `/quit` и
  т.п.) показывают статус «идёт ход» (`tui.fs.busy`) и оставляют ввод в редакторе и вопрос активным;
  любой другой непустой невстроенный ввод (включая `!`-оболочку, шаблоны промптов и невстроенные
  `/...` буквально) уходит как ответ — в историю ввода, редактор/попап очищаются, показывается
  пользовательский блок с ответом, статус сбрасывается; режимы queue/steer обходятся (ответ не идёт в
  очередь агента/`pendingQueue`), новый ход/`PrepareRun` и задача не создаются, ответ сохраняется
  только как результат `ask_user`; агент продолжает тот же ход. Один ход может вызывать `ask_user`
  несколько раз подряд: канал ответа живёт весь ход и очищается только при завершении/отмене/выходе.
  Состояние вопроса (`qAwaiting`/`qText`/`answerCh`) хранится в runtime сессии: переключение и возврат
  восстанавливают блок вопроса и подсказку; фоновая ожидающая сессия ждёт переключения и ответа; два
  ожидающих вопроса → `? 2`, после ответа/завершения счётчики/маркеры уменьшаются/исчезают. Ctrl+C/Esc
  отменяют только активный ход (его вопрос очищается; фоновые ожидающие не затрагиваются); пока активный
  ход ждёт ответа, `/quit` занят (`tui.fs.busy`), как и остальные встроенные команды, кроме `/sessions`
  (выход — Ctrl+D/EOF или `/quit`, когда активная сессия простаивает); Ctrl+D и EOF отменяют все ходы и
  разблокируют ожидающие callback'и (без зависания). Следующий ход из очереди фоновой сессии сбрасывает состояние вопроса.
- **Тесты**: `internal/tools/builtin/askuser_test.go` (`TestAskUserToolSchemaAndMode`,
  `TestAskUserToolNoInteractiveUser`, `TestAskUserToolEmptyQuestion`, `TestAskUserToolCallbackAnswer`,
  `TestAskUserToolCallbackErrorAndCancellation`); `internal/agent/askuser_test.go`
  (`TestAskUserCallbackPropagatesThroughRunOptions`, `TestAskUserNilCallbackReturnsErrorToLLM`,
  `TestAskUserNotPropagatedToSubagent`, `TestDirectRunAgentUsesCtxAskUser`);
  `internal/interfaces/tui/ask_user_tui_test.go` (`TestAskUserActiveFlow`,
  `TestAskUserSecondQuestionSameTurn`, `TestAskUserLiteralAnswers`,
  `TestAskUserAnswerBypassesSteerQueue`, `TestAskUserBackgroundFlow`,
  `TestAskUserTwoWaitingSessions`, `TestAskUserCancelActiveKeepsBackground`,
  `TestAskUserQuitWhileWaitingFullscreen`, `TestAskUserRussian`, `TestAskUserLineModeNoInteractive`);
  матрица ролей — `internal/roles/agents_config_test.go` `TestBuildAndPlanAgents` (`ask_user` у
  основных агентов, нет у субагентов, `BuiltinToolNames`).
- **Документация**: `docs/en|ru/tui.md` («Вопросы агента (`ask_user`)», параллельные сессии/бейджи),
  `docs/en/agent.md`, `docs/en|ru/config.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Пост-ревью**: пока активный ход ждёт ответа, из встроенных команд выполняется только `/sessions`
  (переключение сохраняет вопрос в runtime); остальные встроенные команды — busy (`tui.fs.busy`), ввод
  остаётся в редакторе, вопрос активен; невстроенный непустой ввод (`!`, шаблоны, невстроенные `/...`)
  — буквальный ответ, queue/steer обходятся; один ход может задать несколько вопросов `ask_user`
  подряд (`answerCh` живёт до конца хода, очищается при завершении/отмене/выходе); русский бейдж
  ожидания — `? M в ожидании`; `TestAskUserNotPropagatedToSubagent` сделан не-вакуумным (worker-конфиг
  получает `ask_user`, callback не пробрасывается); новые тесты `TestAskUserSecondQuestionSameTurn`,
  `TestAskUserLiteralAnswers` (`shell literal`/`unknown slash literal`/`template literal`),
  `TestAskUserAnswerBypassesSteerQueue`; исправлен дублированный фрагмент в `architecture.md`.

### English
- **`ask_user` tool** (`internal/tools/builtin/askuser.go`, `internal/tools/registry.go`,
  `internal/agent/system.go`, `internal/roles/roles.go`, `internal/app/app.go`): parameter
  `{"question": string}` (required, non-empty; empty/missing/non-string → `ask_user: question is
  required`), `ExecutionMode: "sequential"`; available only to primary agents — `orchestrator_smart`,
  `orchestrator`, `build`, `plan` (`orchestratorTools`/`buildTools`/`planTools`; `worker`, `reviewer`,
  `worker-very-smart` do not have it; `plan`'s read-only guard does not block it); in
  `BuiltinToolNames`. Calls `ToolContext.AskUser(ctx, question)` (filled from `RunOptions.AskUser` for
  the root run; never passed to subagents; direct `RunAgent` uses `ToolContext.AskUser`), returns the
  trimmed user answer as the tool result — the agent continues the same turn; callback errors are wrapped
  as `ask_user: <err>`. Without an interactive user (line-mode TUI, `ares run`, RPC, web, subagents; nil
  callback) it returns the localized error "ask_user: no interactive user is available in this run; ask
  the question in your final reply instead" / «ask_user: в этом запуске нет интерактивного пользователя;
  задайте вопрос в финальном ответе», and the agent asks the question in its final reply.
- **Question flow in the fullscreen TUI** (`internal/interfaces/tui/question.go`, `parallel.go`,
  `app.go`, `render.go`): when `ask_user` is called, a question block `? Agent asks: <question>` (RU `?
  Агент спрашивает: …`) is added to that session's transcript; the active session gets the status hint
  "Waiting for your answer — type it and press Enter" (RU «Жду ответа — введите ответ и нажмите
  Enter») and a best-effort terminal bell (`\a`); a background session does not touch the active
  transcript/status. Notifications: footer badge `? M waiting` (RU `? M в ожидании`) next to `● N
  running` via ` · `; `/sessions` marker `? ` + description `waiting for answer`/«ждёт ответа» (takes
  precedence over the `● ` running marker). Answering: while the active session waits, only `/sessions`
  (picker or direct switch, keeping the question in the waiting session's runtime) executes among builtin
  slash commands; all other builtins (`/help`, `/agent`, `/evolution`, `/session` incl. compact, `/tree`,
  `/model`, `/thinking`, `/settings`, `/quit`, etc.) show the busy status (`tui.fs.busy`), keep the input
  in the editor and leave the question active; any other non-empty non-builtin input (including `!` shell
  commands, prompt templates and non-builtin `/...` literally) becomes the answer — pushed to input
  history, editor/popup cleared, a user block with the answer shown, status cleared; queue/steer modes
  are bypassed (the answer never goes to the agent's queues/`pendingQueue`); no new turn/`PrepareRun` and
  no task are created, the answer is persisted only as the `ask_user` tool result; the agent continues
  the same turn. One turn may call `ask_user` several times in a row: the answer channel lives for the
  whole turn and is cleared only on turn finish/cancel/quit. Question state
  (`qAwaiting`/`qText`/`answerCh`) is kept in the session runtime: switching away and back restores the
  question block and hint; a background waiting session waits for a switch and answer; two waiting
  sessions show `? 2`, after an answer/finish counts/markers decrease/disappear. Ctrl+C/Esc cancel the
  active turn only (its question is cleared; background waiting ones are unaffected); while the active
  turn waits for an answer `/quit` is busy (`tui.fs.busy`) like the other built-ins except `/sessions`
  (exit via Ctrl+D/EOF or `/quit` once the active session is idle); Ctrl+D and EOF cancel all turns and
  unblock waiting callbacks (no hang). A background session's next queued turn resets the question state.
- **Tests**: `internal/tools/builtin/askuser_test.go` (`TestAskUserToolSchemaAndMode`,
  `TestAskUserToolNoInteractiveUser`, `TestAskUserToolEmptyQuestion`, `TestAskUserToolCallbackAnswer`,
  `TestAskUserToolCallbackErrorAndCancellation`); `internal/agent/askuser_test.go`
  (`TestAskUserCallbackPropagatesThroughRunOptions`, `TestAskUserNilCallbackReturnsErrorToLLM`,
  `TestAskUserNotPropagatedToSubagent`, `TestDirectRunAgentUsesCtxAskUser`);
  `internal/interfaces/tui/ask_user_tui_test.go` (`TestAskUserActiveFlow`,
  `TestAskUserSecondQuestionSameTurn`, `TestAskUserLiteralAnswers`,
  `TestAskUserAnswerBypassesSteerQueue`, `TestAskUserBackgroundFlow`,
  `TestAskUserTwoWaitingSessions`, `TestAskUserCancelActiveKeepsBackground`,
  `TestAskUserQuitWhileWaitingFullscreen`, `TestAskUserRussian`, `TestAskUserLineModeNoInteractive`);
  role matrix — `internal/roles/agents_config_test.go` `TestBuildAndPlanAgents` (`ask_user` on primary
  agents, absent on subagents, `BuiltinToolNames`).
- **Docs**: `docs/en|ru/tui.md` ("Agent questions (`ask_user`)", parallel sessions/badges),
  `docs/en/agent.md`, `docs/en|ru/config.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Post-review**: while the active turn awaits an answer only `/sessions` executes among builtins (the
  switch keeps the question in the waiting session's runtime); all other builtins (`/help`, `/agent`,
  `/evolution`, `/session` incl. compact, `/tree`, `/model`, `/thinking`, `/settings`, `/quit`, etc.)
  show the busy status (`tui.fs.busy`), keep the input in the editor and leave the question active; any
  other non-empty non-builtin input (`!`, templates, non-builtin `/...`) is the literal answer with
  queue/steer bypassed; one turn may call `ask_user` repeatedly (the answer channel lives for the whole
  turn and is cleared on finish/cancel/quit); the Russian waiting badge is `? M в ожидании`;
  `TestAskUserNotPropagatedToSubagent` is non-vacuous (the worker config gets `ask_user`, the callback is
  not propagated); new tests `TestAskUserSecondQuestionSameTurn`, `TestAskUserLiteralAnswers`
  (`shell literal`/`unknown slash literal`/`template literal`), `TestAskUserAnswerBypassesSteerQueue`;
  a duplicated fragment was removed from `architecture.md`.

---

## 2026-12-26 — Параллельные сессии в полноэкранном TUI: фоновые ходы, индикаторы и отмена по сессии
## 2026-12-26 — Parallel sessions in the fullscreen TUI: background turns, indicators and per-session cancel

### Русский
- **Параллельные сессии (фоновые ходы, `internal/interfaces/tui/parallel.go`)**: у каждой сессии свой
  runtime по id сессии (блоки/потоковое состояние, идущий ход или операция со своей горутиной/контекстом/
  отменой, очередь сообщений и очередь ожидающих), несколько сессий могут выполнять ходы одновременно.
  События агента и итоги ходов идут через `a.events chan sessionEvent{sid, ev}` и `a.done chan
  sessionDone{sid, res}` (все асинхронные операции — ход агента, оболочка `!`, обновление, compact,
  переключение ветки — шлют `sessionDone` со своим `sid`); main-loop и `drain()` маршрутизируют события
  активной сессии в её представление, фоновой — в её runtime без влияния на активный экран, статус и
  usage. Переключение сессии (`/sessions <id>`, пикер `/sessions` → Use session, `/sessions new`,
  `/sessions import`, `/session fork`, `/session clone`, `/evolution`, `--resume`/`ARES_OPEN_SESSION` при
  старте; `switchToSession` = `detachActiveRun` + `attachSessionState`) сохраняет живое состояние
  покидаемой сессии и не останавливает её ход; возврат подключает живой/потоковый транскрипт (или
  перезагружает его из хранилища). Если активная сессия простаивает, пока фоновая выполняется, отправка
  сразу запускает ход в активной (без busy/очереди); если выполняется активная — ввод ставится в
  очередь/steer только для неё. `/sessions` доступна во время любой активной операции — ход агента,
  `!`-команда оболочки, асинхронное обновление, переключение ветки, `/session compact` — (работа
  продолжается в фоне), остальные встроенные команды, пока активная сессия занята, — busy. Завершение фонового хода
  (`finishSessionTurn`) оставляет в его сессии блоки ошибок, отмену (только для отменённой сессии),
  usage-сводку, разбор очереди (следующие ходы этой сессии запускаются в фоне через
  `startBackgroundTurn`), авто-заголовок (`RenameSession`), результаты `!`/compact/обновления/переключения
  ветки (`finishShellFor`/`finishUpdateFor`/`finishBranchSwitchFor`); предложение перезапуска в пробную
  сборку после хода — только для активного хода. Завершённый фоновый runtime остаётся в памяти до
  просмотра сессии; состояние простаивающей сессии удаляется при уходе. Удаление сессии отменяет и
  убирает её фоновый runtime; удаление активной во время хода отменяет ход и сбрасывает на новую сессию.
- **Отмена и выход**: Esc/Ctrl+C (`cancelTurn`) отменяют только активный ход, фоновые продолжаются;
  `/quit` (при простаивающей активной сессии; пока активная сессия занята — занят, как раньше), Ctrl+D и
  EOF при выходе вызывают `cancelAllTurns` — отменяются активный и все фоновые ходы; горутины шлют
  события/итоги через `select` с `quitCh` (блокирующих отправок при выходе нет; `-race` на Windows не
  запускается).
- **Индикаторы**: бейдж в футере `● N running` (RU `● N в работе`) со спиннером, пока активная сессия
  простаивает и есть фоновые ходы (`runningSessionCount`/`anyRunning`, `footerLine`), исчезает при 0;
  маркер выполняющихся сессий в пикере `/sessions` (`sessionPickItem`: префикс метки `● ` и суффикс
  «выполняется»/`running` в описании); хелперы `isRunningSession`/`runningSessionCount`/`anyRunning`/
  `runtimeFor`/`sessionPickItem` готовы для следующего этапа. i18n-ключи `tui.sessions.runningBadge`,
  `tui.sessions.runningLabel`, `tui.sessions.runningDesc` (EN/RU).
- **Прочее**: `trial_ui.go` `/evolution` переключается через `switchToSession`; `update_prompt.go` —
  `finishUpdateFor(active, cancelled, st, res)` (статус обновляет только активная сессия); построчный
  режим (`tui.go`) не менялся — последовательный. Ограничения: `-race` не запускается на Windows (нет
  cgo); уведомления о фоновых `ask_user`/вопросах, переключатель сессий Alt+S и фильтры Ctrl+F — в
  следующих этапах.
- **Тесты**: новый `internal/interfaces/tui/parallel_sessions_test.go` — `TestParallelTwoSessionsConcurrent`,
  `TestParallelStreamingDeltasBackground`, `TestParallelBadgeAndSessionsPickerMarkers`,
  `TestParallelCancelActiveKeepsBackground` (Ctrl+C/Esc), `TestParallelCancelAllTurnsBackgroundMessage`,
  `TestParallelQueueDrainsInBackground`, `TestParallelQuitCancelsAllFullscreen` (`/quit` при простаивающей
  активной, Ctrl+D), `TestParallelSessionsPickerUseAndNewWhileRunning`, `TestParallelBackgroundErrorMessages`,
  `TestParallelDeletedSessionWhileRunning`, `TestParallelDeleteActiveSessionWhileRunning`,
  `TestParallelBackgroundAutoTitle`, `TestParallelBackgroundFinishNoTrialOffer`,
  `TestParallelSwitchOperationsKeepBackgroundRun` (`/new`, clone, fork, import, `/evolution`),
  `TestParallelSessionsWhileShellRunning`, `TestParallelCascadeDeleteStopsRuns`; обновлены хелперы
  `fullscreen_test.go` (`newTestFSApp` с `runs`/`sessionEvent`/`sessionDone`, `awaitTurnDone`) и
  `session_cmds_test.go` (`newSessionFSApp`).
- **Документация**: `docs/en|ru/tui.md` (раздел «Параллельные сессии»), `docs/en/architecture.md`
  (`parallel.go`, изменения `app.go`/`trial_ui.go`/`update_prompt.go`), `docs/en/testing.md`, `readme.md`
  (RU + EN), `AGENTS.md`.
- **Пост-ревью**: `/sessions` разрешена при любом `a.running` — ход агента, `!`-команда оболочки,
  асинхронное обновление, переключение ветки, `/session compact` (остальные встроенные команды в этих
  состояниях заняты, `tui.fs.busy`); `deleteSession` отменяет/убирает runtime сессий, исчезнувших из
  хранилища при каскадном удалении (`purgeDeletedRuns`), и сбрасывает активный ход удалённой/каскадно
  удалённой текущей сессии (`dropActiveRunForDeleted`) перед `resetSession`; уточнена формулировка про
  отмену при выходе (горутины шлют через `select` с `quitCh`, `-race` на Windows не запускается).

### English
- **Parallel sessions (background turns, `internal/interfaces/tui/parallel.go`)**: each session has its
  own runtime keyed by session id (blocks/streaming state, running turn or operation with its own
  goroutine/context/cancel, message queue and pending queue); several sessions can run turns at the same
  time. Agent events and turn results travel through `a.events chan sessionEvent{sid, ev}` and `a.done
  chan sessionDone{sid, res}` (every async operation — agent turn, `!` shell, update, compact, branch
  switch — sends `sessionDone` with its `sid`); the main loop and `drain()` route the active session's
  events into its view and a background session's events into its runtime without touching the active
  screen, status or usage. Switching sessions (`/sessions <id>`, the `/sessions` picker → Use session,
  `/sessions new`, `/sessions import`, `/session fork`, `/session clone`, `/evolution`,
  `--resume`/`ARES_OPEN_SESSION` at startup; `switchToSession` = `detachActiveRun` + `attachSessionState`)
  saves the live state of the session being left and never stops its turn; switching back attaches the
  live/streamed transcript (or reloads it from storage). If the active session is idle while a background
  run is going, submitting starts a turn in the active session immediately (no busy/queue); if the active
  session runs, input is queued/steered for it only. `/sessions` is allowed while any active run/operation is
  in progress — agent turn, `!` shell, async update, branch switch, `/session compact` — (the work
  continues in the background), other built-ins stay busy while the active session runs. Background
  completion (`finishSessionTurn`) keeps its results in that session: error blocks, cancel notice (only
  for the cancelled session), usage summary, queue drain (further turns of that session start in the
  background via `startBackgroundTurn`), auto-title (`RenameSession`), and `!`/compact/update/branch-switch
  results (`finishShellFor`/`finishUpdateFor`/`finishBranchSwitchFor`); the post-turn trial restart offer
  is only for the active turn. A completed background runtime stays in memory until the session is
  viewed; idle session state is dropped on leave. Deleting a session cancels and drops its background
  runtime; deleting the active running session cancels the turn and resets to a new session.
- **Cancel and exit**: Esc/Ctrl+C (`cancelTurn`) cancel only the active turn, background turns continue;
  `/quit` (idle active session; busy while the active session runs as before), Ctrl+D and EOF call
  `cancelAllTurns` on exit — the active and all background turns are cancelled; goroutines send events and
  results through a `select` with `quitCh` (no blocked sends on exit; `-race` is not run on Windows).
- **Indicators**: footer badge `● N running` (RU `● N в работе`) with a spinner while the active session
  is idle and background turns exist (`runningSessionCount`/`anyRunning`, `footerLine`), disappears at 0;
  `/sessions` picker marker for running sessions (`sessionPickItem`: `● ` label prefix and
  `running`/`выполняется` description suffix); helpers `isRunningSession`/`runningSessionCount`/
  `anyRunning`/`runtimeFor`/`sessionPickItem` are prepared for the next stage. i18n keys
  `tui.sessions.runningBadge`, `tui.sessions.runningLabel`, `tui.sessions.runningDesc` (EN/RU).
- **Other**: `trial_ui.go` `/evolution` switches via `switchToSession`; `update_prompt.go` —
  `finishUpdateFor(active, cancelled, st, res)` (only the active session updates the status); line mode
  (`tui.go`) is unchanged (sequential). Limitations: `-race` is not run on Windows (no cgo); notifications
  for background `ask_user`/questions, an Alt+S session switcher and Ctrl+F filters are for next stages.
- **Tests**: new `internal/interfaces/tui/parallel_sessions_test.go` — `TestParallelTwoSessionsConcurrent`,
  `TestParallelStreamingDeltasBackground`, `TestParallelBadgeAndSessionsPickerMarkers`,
  `TestParallelCancelActiveKeepsBackground` (Ctrl+C/Esc), `TestParallelCancelAllTurnsBackgroundMessage`,
  `TestParallelQueueDrainsInBackground`, `TestParallelQuitCancelsAllFullscreen` (`/quit` with idle active,
  Ctrl+D), `TestParallelSessionsPickerUseAndNewWhileRunning`, `TestParallelBackgroundErrorMessages`,
  `TestParallelDeletedSessionWhileRunning`, `TestParallelDeleteActiveSessionWhileRunning`,
  `TestParallelBackgroundAutoTitle`, `TestParallelBackgroundFinishNoTrialOffer`,
  `TestParallelSwitchOperationsKeepBackgroundRun` (`/new`, clone, fork, import, `/evolution`),
  `TestParallelSessionsWhileShellRunning`, `TestParallelCascadeDeleteStopsRuns`; updated helpers
  `fullscreen_test.go` (`newTestFSApp` with `runs`/`sessionEvent`/`sessionDone`, `awaitTurnDone`) and
  `session_cmds_test.go` (`newSessionFSApp`).
- **Docs**: `docs/en|ru/tui.md` ("Parallel sessions" section), `docs/en/architecture.md` (`parallel.go`,
  `app.go`/`trial_ui.go`/`update_prompt.go` changes), `docs/en/testing.md`, `readme.md` (RU + EN),
  `AGENTS.md`.
- **Post-review**: `/sessions` is allowed for any `a.running` state — agent turn, `!` shell command,
  async update, branch switch, `/session compact` (other built-ins stay busy, `tui.fs.busy`);
  `deleteSession` cancels/drops runtimes of sessions gone from storage after cascade deletion
  (`purgeDeletedRuns`) and resets the active turn of a deleted/cascade-deleted current session
  (`dropActiveRunForDeleted`) before `resetSession`; the exit-cancel wording was corrected (goroutines
  send via `select` with `quitCh`; `-race` is not run on Windows).

---

## 2026-12-26 — TUI-поток пробной сборки: стартовый выбор Accept/Test/Rework, предложение перезапуска после хода и `/evolution`
## 2026-12-26 — TUI trial flow: startup Accept/Test/Rework choice, post-turn restart offer and `/evolution`

### Русский
- **`/evolution` (13-я встроенная команда TUI)** (`internal/interfaces/tui/trial_ui.go`, `app.go`, `tui.go`,
  `suggest.go`): `Immediate=true`, usage `/evolution`, desc `tui.cmd.evolution.desc`, `tui.help` перечисляет
  13 команд. В release/рабочем запуске создаёт новую сессию «Эволюция АРЭС» (`ARES evolution`) с основной
  ролью (`rt.Primary`), очищает транскрипт, переключается на неё без подтверждения и показывает
  статус/блок-подсказку. В пробной сборке (`trial.Status(rootDir).RunningFrom == "trial"`) открывает
  записанную в состоянии `session_id` сессию эволюции (primary-capable, транскрипт загружается,
  `autoTitle=false`, статус/блок); отсутствующий/неверный/пустой id → локализованный блок ошибки
  `tui.evolution.noSession` без создания новой сессии. Оба режима; во время хода — стандартный busy-статус,
  ввод сохраняется.
- **Стартовый выбор в пробной сборке** (фаза `built`/`running`): полноэкранный модальный select «Пробная
  сборка (vX, ветка Y)» (пустые части версии/ветки опускаются; простой заголовок «Пробная сборка», если
  нет ни версии, ни ветки) с безопасным порядком пунктов: «Тестировать» первым (по умолчанию;
  Enter/Esc = Test, fuzzy `t`+Enter тоже Test), затем «Принять изменения (merge и push, пересборка,
  перезапуск)» и «Отправить на доработку». Стартовый диалог имеет приоритет над предложением обновления;
  откладывается только уже открытым диалогом (например, `--resume` пикером). Accept показывает «Применяю
  изменения…» и вызывает `trial.Accept`: успех — плавный перезапуск в рабочий бинарник `bin/ares(.exe)` с
  `ARES_OPEN_SESSION` = текущая сессия; ошибка — блок ошибки, диалог закрыт, остаёмся в пробной сборке.
  Rework показывает «Применяю изменения…» и вызывает `trial.Rework`: вызванный из пробного бинарника он
  ставит фазу `reworked` и оставляет тестовый бинарник (заметка `trial_kept`; бинарник и состояние
  удаляются при следующем старте рабочего TUI через `trial.Cleanup`), успех — плавный перезапуск в
  рабочий бинарник с `ARES_OPEN_SESSION` = сессия эволюции из состояния (`session_id`; если пусто —
  текущая сессия); ошибка — блок, остаёмся. После ошибки Accept/Rework диалог закрыт, повтор только
  перезапуском ARES. Построчный режим: после приветствия/открытия сессии печатает заголовок и `[1]
  Accept changes (merge & push, rebuild, restart)  [2] Test  [3] Send for rework`, приглашение
  `Choice [2]: ` и читает строку (пусто/`2`/иное → Test; `1`/`a`/`accept`; `3`/`r`/`rework`); при
  неинтерактивном/пайповом stdin приглашение пропускается (печатается подсказка Test, ввод не
  потребляется); успех Accept/Rework запрашивает перезапуск и завершает цикл ввода (CLI запускает новый
  процесс); ошибки печатаются в stderr, цикл продолжается; стартовое приглашение при ошибке заново не
  открывается.
- **Предложение перезапуска после хода**: в рабочем полноэкранном TUI после завершения хода (нет диалога,
  ход не идёт, нет выхода, запуск не из тестового бинарника), если `trial.Status(rootDir)` даёт фазу
  `built` с валидной `BuiltAt` новее старта TUI и ещё не предложенной, показывается confirm «Пробная
  сборка готова … Перезагрузиться на пробу?» (с версией/веткой, если известны). Yes — плавный перезапуск в
  `bin/ares-trial(.exe)` с `ARES_OPEN_SESSION` = текущая сессия; No/Esc запоминается (та же сборка не
  предлагается повторно; новый `BuiltAt` предлагается снова). Старые/равные `BuiltAt`, фаза `running`, невалидные метки и запуск из пробного
  бинарника предложение не вызывают. В построчном режиме после хода печатается одноразовое уведомление
  (без запроса).
- **Реализация**: `internal/trial` экспортирует `TrialBinaryPath`/`ProductionBinaryPath`; `trial_ui.go`
  содержит инъекции `trialStatusFn`/`trialAcceptFn`/`trialReworkFn`/`trialNowFn`, `trialPending`,
  `takeNewTrialBuild`, `maybePromptTrialStartup`/`promptTrialStartupIfNeeded` (отложенный старт),
  `trialAccept`/`trialRework`/`restartInto`, `maybeOfferTrialRestart` (вызывается из `finishSessionTurn`),
  `cmdEvolution`, `lineTrialStartupChoice`, `trialLineNotice`; поля `app.go` `startedAt`,
  `lastOfferedBuiltAt`, `trialPrompted`; i18n-ключи `tui.cmd.evolution.desc`, `tui.evolution.*`,
  `tui.dlg.trial.*`, `tui.trial.*`, `tui.restart.*`; `suggest.go` — 13 команд (`evolution` с
  `Immediate=true`), `tui.go` — построчная обработка `/evolution` и стартовый выбор/уведомление.
- **Тесты**: `internal/interfaces/tui/trial_ui_test.go` — `TestTrialStartupDialogAndTestChoice`,
  `TestTrialStartupNotShownInProductionOrNone`, `TestTrialStartupAcceptSuccess`,
  `TestTrialStartupAcceptFailure`, `TestTrialStartupReworkSuccess`,
  `TestTrialStartupReworkFallbackSessionAndFailure`, `TestFullscreenTrialStartupEndToEnd`,
  `TestTrialStartupDialogRussian`, `TestPostTurnOfferYesRestartsIntoTrial`, `TestPostTurnOfferNoNoRepeat`,
  `TestPostTurnOfferOldBuildAndTrialNoOffer`, `TestEvolutionReleaseCreatesSession`,
  `TestEvolutionTrialOpensRecordedSession`, `TestEvolutionLineMode`, `TestLineTrialStartupChoice`,
  `TestLinePostTurnTrialNotice`, `TestTrialStartupDeferredWhileDialogOpen`,
  `TestFullscreenTrialStartupDeferredAfterResumePicker`, `TestTrialTitlesPartialAndPlain`,
  `TestLineTrialStartupNonInteractiveDoesNotConsumeInput`, `TestLinePostTurnOfferNewBuiltAtAgain`; обновлены
  `suggest_test.go`/`instant_commands_test.go`/help-тесты (13 команд, 12 immediate) и
  `TestAllBuiltinCommandsImplemented`.
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/evolution.md`, `docs/en|ru/cli-rpc.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Пост-ревью**: в TUI-потоке Rework вызван из пробного бинарника — ставит фазу `reworked` и оставляет
  бинарник (`trial_kept`), удаление при следующем старте рабочего TUI через `trial.Cleanup`; стартовый
  диалог имеет приоритет над предложением обновления и откладывается только уже открытым диалогом
  (например, `--resume`); после ошибки Accept/Rework в полноэкранном режиме диалог закрыт и повтор только
  перезапуском ARES (как в line-режиме); порядок пунктов стартового диалога — Test первым (по умолчанию,
  Enter/Esc/fuzzy `t`+Enter = Test), Accept, Rework; в line-режиме неинтерактивный/пайповый stdin
  пропускает приглашение (подсказка Test, ввод не потребляется, `trialLineInteractiveFn`); простой/частичный
  заголовок `trialDialogTitle`; новый `BuiltAt` предлагается снова (fullscreen и line). Тесты добавлены в
  `trial_ui_test.go` (список — в разделе «Тесты» выше); доки синхронизированы.

### English
- **`/evolution` (13th built-in TUI command)** (`internal/interfaces/tui/trial_ui.go`, `app.go`, `tui.go`,
  `suggest.go`): `Immediate=true`, usage `/evolution`, desc `tui.cmd.evolution.desc`, `tui.help` lists 13
  commands. In a release/production run it creates a new "ARES evolution" session with the primary role
  (`rt.Primary`), clears the transcript, switches to it without confirmation and shows a status/block hint.
  In a trial build (`trial.Status(rootDir).RunningFrom == "trial"`) it opens the evolution session recorded
  in the trial state (`session_id`; must exist and be primary-capable; transcript loaded, `autoTitle=false`,
  status/block); a missing/invalid/empty id shows the localized error block `tui.evolution.noSession` and
  creates no new session. Both modes; during a running turn the standard busy status is shown and input is
  kept.
- **Trial build startup choice** (phase `built`/`running`): fullscreen modal select "Trial build (vX, branch
  Y)" (missing version/branch parts omitted; plain "Trial build" when neither is known) with safe item
  order: Test first (default; Enter/Esc = Test, fuzzy `t`+Enter = Test), then Accept changes (merge & push,
  rebuild, restart), then Send for rework. The startup dialog has priority over the update prompt and is
  deferred only by an already open dialog (e.g. the `--resume` picker). Accept shows "Applying changes…"
  and calls `trial.Accept`: success — smooth restart into the production binary `bin/ares(.exe)` with
  `ARES_OPEN_SESSION` = current session; error — error block, dialog closed, stays in the trial. Rework
  shows "Applying changes…" and calls `trial.Rework` (called from the trial binary it sets phase `reworked`
  and keeps the trial binary — note `trial_kept`; binary/state are removed at the next production TUI
  start by `trial.Cleanup`): success — smooth restart into production with `ARES_OPEN_SESSION` = the
  evolution session from the trial state (`session_id`; current session when empty); error — error block,
  stays. After an Accept/Rework error the dialog is closed and retry is only by restarting ARES. Line mode:
  after the welcome/session open it prints the title and `[1] Accept changes (merge & push, rebuild,
  restart)  [2] Test  [3] Send for rework`, prompts `Choice [2]: ` and reads one line (empty/`2`/other →
  Test; `1`/`a`/`accept`; `3`/`r`/`rework`); with non-interactive/piped stdin the prompt is skipped (test
  hint printed, input not consumed); Accept/Rework success requests the restart and exits the input loop
  (the CLI launches the new process); errors go to stderr and the loop continues; the startup prompt is not
  re-opened on error.
- **Post-turn restart offer**: in the production fullscreen TUI after a turn finishes (no dialog, not
  running, not quitting, not running from the trial binary), if `trial.Status(rootDir)` reports phase
  `built` with a valid `BuiltAt` newer than the TUI start time and not yet offered, a confirm "Trial build
  ready ... Restart into trial?" is shown (with version/branch when known). Yes — smooth restart into
  `bin/ares-trial(.exe)` with `ARES_OPEN_SESSION` = current session; No/Esc is remembered (the same build is
  not offered again; a newer `BuiltAt` is offered again). Old/equal `BuiltAt`, phase `running`, invalid timestamps and running from the trial
  binary never trigger the offer. Line mode prints a one-time notice after the turn (no prompt).
- **Implementation**: `internal/trial` exports `TrialBinaryPath`/`ProductionBinaryPath`; `trial_ui.go`
  contains injections `trialStatusFn`/`trialAcceptFn`/`trialReworkFn`/`trialNowFn`, `trialPending`,
  `takeNewTrialBuild`, `maybePromptTrialStartup`/`promptTrialStartupIfNeeded` (deferred startup),
  `trialAccept`/`trialRework`/`restartInto`, `maybeOfferTrialRestart` (called from `finishSessionTurn`),
  `cmdEvolution`, `lineTrialStartupChoice`, `trialLineNotice`; `app.go` fields `startedAt`,
  `lastOfferedBuiltAt`, `trialPrompted`; i18n keys `tui.cmd.evolution.desc`, `tui.evolution.*`,
  `tui.dlg.trial.*`, `tui.trial.*`, `tui.restart.*`; `suggest.go` — 13 commands (`evolution` with
  `Immediate=true`), `tui.go` — line-mode `/evolution`, startup choice and notice handling.
- **Tests**: `internal/interfaces/tui/trial_ui_test.go` — `TestTrialStartupDialogAndTestChoice`,
  `TestTrialStartupNotShownInProductionOrNone`, `TestTrialStartupAcceptSuccess`,
  `TestTrialStartupAcceptFailure`, `TestTrialStartupReworkSuccess`,
  `TestTrialStartupReworkFallbackSessionAndFailure`, `TestFullscreenTrialStartupEndToEnd`,
  `TestTrialStartupDialogRussian`, `TestPostTurnOfferYesRestartsIntoTrial`, `TestPostTurnOfferNoNoRepeat`,
  `TestPostTurnOfferOldBuildAndTrialNoOffer`, `TestEvolutionReleaseCreatesSession`,
  `TestEvolutionTrialOpensRecordedSession`, `TestEvolutionLineMode`, `TestLineTrialStartupChoice`,
  `TestLinePostTurnTrialNotice`, `TestTrialStartupDeferredWhileDialogOpen`,
  `TestFullscreenTrialStartupDeferredAfterResumePicker`, `TestTrialTitlesPartialAndPlain`,
  `TestLineTrialStartupNonInteractiveDoesNotConsumeInput`, `TestLinePostTurnOfferNewBuiltAtAgain`; updated
  `suggest_test.go`/`instant_commands_test.go`/help tests (13 commands, 12 immediate) and
  `TestAllBuiltinCommandsImplemented`.
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/evolution.md`, `docs/en|ru/cli-rpc.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Post-review**: in the TUI flow Rework runs from the trial binary — it sets phase `reworked` and keeps
  the trial binary (note `trial_kept`), removed at the next production TUI start by `trial.Cleanup`; the
  startup dialog has priority over the update prompt and is deferred only by an already open dialog (e.g.
  the `--resume` picker); after an Accept/Rework error in fullscreen the dialog is closed and retry is only
  by restarting ARES (same limitation as line mode); startup dialog item order is Test first (default;
  Enter/Esc/fuzzy `t`+Enter = Test), Accept, Rework; line-mode non-interactive/piped stdin skips the prompt
  (test hint printed, input not consumed, `trialLineInteractiveFn`); plain/partial title via
  `trialDialogTitle`; a newer `BuiltAt` is offered again (fullscreen and line). Tests added in
  `trial_ui_test.go` (list in the "Tests" section above); docs synced.

---

## 2026-12-26 — Ядро trial accept/rework/cleanup, плавный перезапуск и `ARES_OPEN_SESSION`
## 2026-12-26 — Trial accept/rework/cleanup core, smooth restart and `ARES_OPEN_SESSION`

### Русский
- **Состояние пробного запуска** (`internal/trial/trial.go`): новые поля `session_id` (записывается
  `self_trial` `build`/`start` из `ToolContext.SessionID`; пустой id в следующей сборке не затирает
  сохранённый), `accepted_at`, `reworked_at`; фазы `accepted`, `reworked`; `Format`/`status` показывают их
  и локализованные заметки. Команды `ares trial` по-прежнему `status|build|start|rollback`.
- **Основные действия** (Go API; пока не подкоманды CLI и не диалоги TUI):
  `trial.Accept(ctx, rootDir)` — идемпотентен для `accepted`, требует `built`/`running`
  (`trial.error.not_trial`); пустая/`main`/`master` ветка → заметка `no_branch`, git пропускается, но
  рабочий бинарник пересобирается; иначе нужны git-репозиторий, `main`/`master`, чистое дерево
  (`git status --porcelain`), `git checkout main`; если ветка не предок main — push ветки в `origin` при
  наличии remote (ошибка push прерывает до merge) → `git merge --no-ff -m "merge: evolution branch
  <branch>" <branch>` (ошибка → `git merge --abort`) → push main (ошибка push main → ошибка и заметка
  `local_merge_kept`, локальный merge сохранён, без пересборки); уже влита → заметка `already_merged` и
  повторный push main при наличии remote; затем пересборка `bin/ares(.exe)` через `bin/ares.new`,
  проверку `--version` и `updater.ReplaceFile` (старый бинарник не трогается до проверки), фаза
  `accepted`, `accepted_at`, `PID=0`; ошибки `not_trial`, `not_git`, `no_main`, `dirty`, `git`, `build`,
  `replace`. `trial.Rework(ctx, rootDir)` — не убивает собственный PID (может вызываться из тестового
  АРЭС), сохраняет `session_id`/ветку, удаляет тестовый бинарник только если запуск не из него и
  записанный PID не жив (иначе заметка `trial_kept`), фаза `reworked`, `reworked_at`, `PID=0`.
  `trial.Cleanup(rootDir)` вызывается на старте рабочего TUI (`runTUI` → `startupCleanup`) и удаляет
  тестовый бинарник и состояние только для завершённых фаз `accepted`/`reworked`/`rolled_back`/`failed`
  (не трогает запуск из тестового бинарника, активные `built`/`running` и живой PID; состояние остаётся,
  если бинарник занят).
- **Плавный перезапуск** (`internal/restart`): `Request{Executable, Args, Env, Dir}`; `Launch` на Windows
  запускает дочерний процесс в той же консоли с наследованием stdin/stdout/stderr, каталога и env
  (вызывающий завершается), на Unix — `syscall.Exec` с заменой процесса на месте. TUI (`restart.go`):
  `RequestRestart`/`ConsumeRestart` (мьютекс, get-and-clear), `BuildRestartRequest` (текущий exe/args/cwd/env
  и `ARES_OPEN_SESSION`), `lookupPrimarySession`; CLI `runTUI` после выхода TUI (терминал восстановлен)
  через `finishTUI` забирает запрос и запускает его (`restartLaunch`, по умолчанию `restart.Launch`);
  ошибка → локализованная `cli.error.restart`, exit 1; успех → exit 0.
- **`ARES_OPEN_SESSION`**: новая переменная окружения; старт TUI (полноэкранный и построчный режимы)
  открывает указанный id сессии, если она существует и primary-capable (`IsPrimaryRole`) — транскрипт
  загружается, лишняя пустая сессия не создаётся, `autoTitle=false`; неизвестный/чужой/subagent-овый id
  молча откатывает к обычному старту. Переменная добавлена в `.env.example` и списки env в `readme.md`.
- **Тесты**: `internal/trial/accept_test.go` (Accept/Rework/Cleanup/SessionID/Format на временных git-репо
  с bare remote и инъекциями), `internal/restart/restart_test.go`, TUI `restart_test.go`
  (`TestBuildRestartRequest`, `TestRequestRestartConsume`, `TestLineOpenSessionFromEnv`,
  `TestFullscreenOpenSessionFromEnv`), CLI `restart_test.go` (`TestFinishTUILaunchesRestart`,
  `TestStartupCleanupRemovesAcceptedAndKeepsRunning`), `internal/tools/builtin/trial_test.go`
  `TestSelfTrialToolRecordsSessionID`; стабилизирован флейки `workspace_test.go` `TestUsageStatsTool`
  (убрана голая проверка `strings.Contains(out, "1998")`, из-за которой падал CI v0.0.0.34; теперь
  JSON-проверки `ByModel["other-model"] == nil` и точных `"total_tokens":1998`/`"duration_ms":999`).
- **Документация**: `docs/en|ru/evolution.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`, `.env.example`.
- **Пост-ревью**: `Accept` перед merge проверяет, что вершина ветки эволюции всё ещё равна `state.commit`
  (коммиту сборки пробной версии); если ветка ушла — новая локализованная ошибка
  `trial.error.branchMoved` («пересоберите пробную сборку») без merge/пересборки (уже влитая ветка
  проверку коммита не делает, `already_merged`). Детали ошибок (`ErrorDetail`) и возвращаемые ошибки
  санитизируются `security.Redact` + `security.MaskURLs` (включая stderr git, вывод build/doctor);
  ошибки `git remote` и `rev-parse` передаются как `trial.error.git` и не трактуются молча как отсутствие
  remote; ошибки `merge-base --is-ancestor` включают stderr git. Новый цикл сборки (`Build`, включая
  неудачную сборку) сбрасывает `accepted_at`/`reworked_at`/`rolled_back_at`. В построчном TUI
  `ARES_OPEN_SESSION` открывается до приветствия и списка `--resume`, поэтому оба показывают сессию
  текущей (строка `tui.sessionLoaded` печатается после списка); неверный/чужой/subagent id откатывает к
  обычному старту. Тесты: новые `TestAcceptRejectsMovedBranch`,
  `TestAcceptAlreadyMergedIgnoresStaleCommit`, `TestAcceptGitErrorMasksURLUserinfo`,
  `TestAcceptIsAncestorErrorIncludesStderr`, `TestAcceptGitHelperErrorsPropagate`,
  `TestBuildResetsStaleCompletionTimestamps`; Windows-тесты `launch_windows_test.go`
  (`TestLaunchReturnsPromptly`, `TestLaunchPassesDirEnvArgs`); subagent-fallback проверки в TUI
  (`TestFullscreenOpenSessionSubagentFallsBack`, подтест `subagent session falls back` в
  `TestLineOpenSessionFromEnv`); доки синхронизированы.

### English
- **Trial state** (`internal/trial/trial.go`): new fields `session_id` (recorded by `self_trial` `build`/
  `start` from `ToolContext.SessionID`; an empty id in a later build does not overwrite it), `accepted_at`,
  `reworked_at`; phases `accepted`, `reworked`; `Format`/`status` show them and localized notes. `ares trial`
  commands remain `status|build|start|rollback`.
- **Core actions** (Go API; not yet CLI subcommands or TUI dialogs): `trial.Accept(ctx, rootDir)` —
  idempotent for `accepted`, requires `built`/`running` (`trial.error.not_trial`); empty/`main`/`master`
  branch → note `no_branch`, git skipped, production still rebuilt; otherwise requires a git repo,
  `main`/`master`, clean worktree (`git status --porcelain`), `git checkout main`; if the branch is not an
  ancestor of main: push branch to `origin` when remote exists (push failure aborts before merge) →
  `git merge --no-ff -m "merge: evolution branch <branch>" <branch>` (failure → `git merge --abort`) → push
  main (push-main failure → error + note `local_merge_kept`, local merge kept, no rebuild); already merged →
  note `already_merged` and re-push main when remote exists; then rebuild `bin/ares(.exe)` via
  `bin/ares.new`, `--version` check and `updater.ReplaceFile` (old binary untouched until verified), phase
  `accepted`, `accepted_at`, `PID=0`; errors `not_trial`, `not_git`, `no_main`, `dirty`, `git`, `build`,
  `replace`. `trial.Rework(ctx, rootDir)` — never kills its own PID (may be called from the trial ARES),
  keeps `session_id`/branch, removes the trial binary only when not running from it and the recorded PID is
  not alive (else note `trial_kept`), phase `reworked`, `reworked_at`, `PID=0`. `trial.Cleanup(rootDir)` is
  called at production TUI startup (`runTUI` → `startupCleanup`) and removes the trial binary/state only for
  finished phases `accepted`/`reworked`/`rolled_back`/`failed` (does not touch running from the trial binary,
  active `built`/`running`, or a live PID; state is kept if the binary is locked).
- **Smooth restart** (`internal/restart`): `Request{Executable, Args, Env, Dir}`; `Launch` on Windows spawns
  the child in the same console with inherited stdin/stdout/stderr, directory and env (caller exits), on
  Unix `syscall.Exec` replaces the process in-place. TUI (`restart.go`): `RequestRestart`/`ConsumeRestart`
  (mutex, get-and-clear), `BuildRestartRequest` (current exe/args/cwd/env and `ARES_OPEN_SESSION`),
  `lookupPrimarySession`; CLI `runTUI` after TUI exits (terminal restored) consumes and launches the request
  via `finishTUI` (`restartLaunch`, default `restart.Launch`); failure → localized `cli.error.restart`,
  exit 1; success → exit 0.
- **`ARES_OPEN_SESSION`**: new environment variable; TUI startup (fullscreen and line modes) opens the given
  session id if it exists and is primary-capable (`IsPrimaryRole`) — transcript loaded, no extra empty
  session, `autoTitle=false`; unknown/foreign/subagent-only id silently falls back to normal startup. Added
  to `.env.example` and the env lists in `readme.md`.
- **Tests**: `internal/trial/accept_test.go` (Accept/Rework/Cleanup/SessionID/Format on temp git repos with a
  bare remote and injected hooks), `internal/restart/restart_test.go`, TUI `restart_test.go`
  (`TestBuildRestartRequest`, `TestRequestRestartConsume`, `TestLineOpenSessionFromEnv`,
  `TestFullscreenOpenSessionFromEnv`), CLI `restart_test.go` (`TestFinishTUILaunchesRestart`,
  `TestStartupCleanupRemovesAcceptedAndKeepsRunning`), `internal/tools/builtin/trial_test.go`
  `TestSelfTrialToolRecordsSessionID`; stabilized flaky `workspace_test.go` `TestUsageStatsTool` (removed the
  bare `strings.Contains(out, "1998")` check that broke CI v0.0.0.34; now JSON-aware checks
  `ByModel["other-model"] == nil` and exact `"total_tokens":1998`/`"duration_ms":999` absence).
- **Docs**: `docs/en|ru/evolution.md`, `docs/en|ru/cli-rpc.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`, `.env.example`.
- **Post-review**: `Accept` verifies before merging that the evolution branch tip still equals
  `state.commit` (the commit recorded at trial build); if the branch moved it fails with the new localized
  `trial.error.branchMoved` ("rebuild the trial") without merging/rebuilding (an already merged branch
  skips the commit check, `already_merged`). Error details (`ErrorDetail`) and returned errors are sanitized
  with `security.Redact` + `security.MaskURLs` (including git stderr and build/doctor output); `git remote`
  and `rev-parse` errors propagate as `trial.error.git` and are not silently treated as no remote;
  `merge-base --is-ancestor` errors include git stderr. A new build cycle (`Build`, including a failed
  build) resets `accepted_at`/`reworked_at`/`rolled_back_at`. In the line-mode TUI `ARES_OPEN_SESSION` is
  opened before the greeting and the `--resume` list, so both show the session as current (`tui.sessionLoaded`
  is printed after the list); an invalid/foreign/subagent id falls back to normal startup. Tests: new
  `TestAcceptRejectsMovedBranch`, `TestAcceptAlreadyMergedIgnoresStaleCommit`,
  `TestAcceptGitErrorMasksURLUserinfo`, `TestAcceptIsAncestorErrorIncludesStderr`,
  `TestAcceptGitHelperErrorsPropagate`, `TestBuildResetsStaleCompletionTimestamps`; Windows tests
  `launch_windows_test.go` (`TestLaunchReturnsPromptly`, `TestLaunchPassesDirEnvArgs`); subagent-fallback
  checks in TUI (`TestFullscreenOpenSessionSubagentFallsBack`, subtest `subagent session falls back` in
  `TestLineOpenSessionFromEnv`); docs synced.

---

## 2026-12-26 — Инструмент `self_config`: самоперенастройка АРЭС с валидацией и проверкой моделей
## 2026-12-26 — `self_config` tool: ARES self-reconfiguration with validation and model health probe

### Русский
- **Инструмент `self_config`** (`internal/app/selfconfig.go`; плейсхолдер в `BuildTools` заменяется в
  `app.New` runtime-bound замыканием; `ExecutionMode: "sequential"`; доступен всем 7 встроенным агентам
  через `readTools` в `internal/roles/roles.go` (`BuiltinToolNames`, `readTools`)): действия `get`,
  `validate`, `apply` (обязательный `action`); параметры `config` — полный документ `agents.json` (та же
  строгая схема) и/или `settings` — карта из **13 разрешённых глобальных ключей**: `ARES_PROVIDER`,
  `ARES_MODEL`, `ARES_BASE_URL`, `ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`,
  `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`, `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`,
  `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`, `ARES_TOOL_EXECUTION`; другие ключи отклоняются.
- **`get`**: JSON `{agents_file:{path, exists, content}, default_agent, agents, settings}` —
  `agents_file.content` (объект или `null`), эффективные агенты (disabled опущены, `base_url`
  маскируется), эффективные настройки; никогда не возвращает API-ключи/секреты.
- **`validate`**: нужен хотя бы один из `config`/`settings`; проверка схемы идёт тем же путём слияния, что
  и загрузка `agents.json` (`roles.ValidateAgentsContent`: встроенные агенты + legacy `roles.json`,
  проверка инструментов); ошибки схемы/значений → `{ok:false, errors, warnings, probed:[], default_agent,
  agents_count}` без сетевых вызовов. Для валидного кандидата — живая проверка моделей: минимальный
  реальный запрос чата (`llm.Client.Chat`, «Reply with OK», `MaxTokens: 8`) для каждой уникальной
  эффективной пары `(provider, base_url, model)`: при заданном `config` — все эффективные агенты, при
  только `settings` — итоговая глобальная модель и эффективная модель агента по умолчанию; таймаут
  `min(LLMTimeout, 60 с)`; ключ разрешается с приоритетом рантайма, ошибки редактируются; ответ
  `{ok, errors, warnings, probed[{provider, base_url, model, ok, error?}], default_agent, agents_count}`.
  Проверка делает реальные сетевые запросы (расход токенов) — так задумано.
- **`apply`**: сначала та же валидация + проба; при `ok=false` никаких изменений. При успехе —
  каноническая запись `agents.json` (`roles.CanonicalAgentsContent`/`WriteAgentsContent`: 2 пробела, без
  HTML-экранирования, завершающий перевод строки, атомарно; создаёт `<каталог настроек>/agents.json` при
  отсутствии; учитывает `ARES_AGENTS_FILE`/settingsDir/dataDir) и/или `PersistSettings`, перечитывание
  ролей/конфига; ответ `{ok, applied:{agents_file?, settings, probed}, default_agent, note}` (изменения
  действуют со следующего хода). Любая ошибка после первого изменения откатывается best-effort:
  восстановление/удаление `agents.json`, восстановление настроек БД и снимков env процесса/рантайма,
  перечитывание конфига.
- **Роли только для чтения**: `plan` и `reviewer` могут `get`/`validate`; `apply` запрещён
  (`self_config: role %q is read-only; apply is not allowed`); остальные роли — полный доступ. API-ключи
  инструментом **не** управляются (их нет среди разрешённых настроек, `get` их не возвращает; используйте
  `/settings` → API-ключи или env).
- **Тесты**: `internal/app/selfconfig_test.go` — `TestSelfConfigToolRegistrationAndRoleMatrix`,
  `TestSelfConfigGetNoSecrets`, `TestSelfConfigValidateSchemaErrorsNoNetwork`,
  `TestSelfConfigValidateProbeSuccess`, `TestSelfConfigProbeFailureBlocksApply`,
  `TestSelfConfigApplyConfigWritesCanonicalAndReloads`, `TestSelfConfigApplySettingsOnly`,
  `TestSelfConfigApplyBothConfigAndSettings`, `TestSelfConfigSettingsValidationErrorsNoWrite`,
  `TestSelfConfigRequiresConfigOrSettings`, `TestSelfConfigApplyRollbackRemovesCreatedFile`,
  `TestSelfConfigApplyRollbackRestoresExistingFileAndSettings`,
  `TestSelfConfigInvalidBaseURLMasksUserinfo`, `TestSelfConfigValidateMissingAgentsFileNoProbe`,
  `TestSelfConfigFailedApplyBeforePersistCreatesNoDB`, `TestSelfConfigProbeDedupeIncludesAPIKey`,
  `TestSelfConfigGetMasksUserinfoInFileContent`, `TestSelfConfigGetDoesNotMaskNonURLStrings`,
  `TestSelfConfigAnthropicProbe`, `TestSelfConfigReadOnlyRoleDeniesApply`; `internal/roles/agents_file_test.go`
  — `TestAgentsFilePathLookup`, `TestCanonicalAndWriteAgentsContent`, `TestValidateAgentsContent`,
  `TestSetAndResetAgentModelPreservingFields`, `TestSetAgentModelCreatesFileAndRejectsInvalid`.
- **Документация**: `docs/en/agent.md`, `docs/en|ru/config.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `docs/en|ru/evolution.md`, `docs/en|ru/cli-rpc.md`, `readme.md`, `AGENTS.md`.
- **Пост-ревью**: `get` маскирует userinfo только в настоящих URL-строках с userinfo (через `url.Parse` +
  `User != nil`, например `base_url`) рекурсивно внутри `agents_file.content`; остальные строки (системные
  промпты/описания с `x:y@`) не меняются; вывод остаётся валидным JSON, `content_masked: true` и
  предупреждение в `warnings` — только когда реальный userinfo URL был замаскирован (учётные данные в
  `base_url` нужно вводить заново при `apply`); секреты не возвращаются. Описание инструмента обновлено
  (поля `get`, уникальность пробы `(provider, base_url, model, разрешённый API-ключ)` с раздельной
  проверкой разных ключей, санитизация ошибок, отсутствующий/некорректный `ARES_AGENTS_FILE` до любой
  пробы). Ошибки валидации/настроек/пробы и URL санитизируются (`security.Redact` + `security.MaskURLs`);
  поля `probed[].provider`/`base_url`/`model` тоже санитизируются. Проба поддерживает
  OpenAI-совместимые и Anthropic (`x-api-key`, `/v1/messages`). Неудачный `apply` до первого изменения не
  создаёт ни `agents.json`, ни `ares.db` (снимок настроек проверяет БД и не создаёт её); откат
  перечитывает рантайм только если он был затронут. Тесты добавлены/обновлены в обоих пакетах
  (`internal/app/selfconfig_test.go`, `internal/roles/agents_file_test.go`; полный список — в разделе
  «Тесты» выше); доки синхронизированы.

### English
- **`self_config` tool** (`internal/app/selfconfig.go`; placeholder in `BuildTools` replaced in `app.New`
  by a runtime-bound closure; `ExecutionMode: "sequential"`; available to all 7 built-in agents via
  `readTools` in `internal/roles/roles.go` (`BuiltinToolNames`, `readTools`)): actions `get`, `validate`,
  `apply` (required `action`); parameters `config` — a full `agents.json` document (same strict schema)
  and/or `settings` — a map of **13 allowed global keys**: `ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`,
  `ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`,
  `ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`,
  `ARES_TOOL_EXECUTION`; other keys are rejected.
- **`get`**: JSON `{agents_file:{path, exists, content}, default_agent, agents, settings}` —
  `agents_file.content` (object or `null`), effective agents (disabled omitted, `base_url` masked),
  effective settings; never returns API keys/secrets.
- **`validate`**: requires `config` and/or `settings`; schema validation goes through the same merge path
  as `agents.json` loading (`roles.ValidateAgentsContent`: built-in agents + legacy `roles.json`, tool
  validation); schema/value errors → `{ok:false, errors, warnings, probed:[], default_agent, agents_count}`
  with no network calls. For a valid candidate — live model health probe: a minimal real chat request
  (`llm.Client.Chat`, "Reply with OK", `MaxTokens: 8`) per distinct effective `(provider, base_url, model)`:
  all effective agents when `config` is given, or the resulting global model plus the default agent's
  effective model for settings-only; timeout `min(LLMTimeout, 60 s)`; key resolved with runtime precedence,
  errors redacted; response `{ok, errors, warnings, probed[{provider, base_url, model, ok, error?}],
  default_agent, agents_count}`. The probe performs real network calls (token cost) by design.
- **`apply`**: runs the same validation + probe first; `ok=false` means no mutations. On success — canonical
  `agents.json` write (`roles.CanonicalAgentsContent`/`WriteAgentsContent`: 2-space indent, no HTML
  escaping, trailing newline, atomic; creates `<settings dir>/agents.json` when absent; respects
  `ARES_AGENTS_FILE`/settingsDir/dataDir) and/or `PersistSettings`, reloads roles/config; response `{ok,
  applied:{agents_file?, settings, probed}, default_agent, note}` (changes take effect from the next turn).
  Any failure after the first mutation rolls back best-effort: restore/remove `agents.json`, restore DB
  settings and process/runtime env snapshots, reload config.
- **Read-only roles**: `plan` and `reviewer` may use `get`/`validate`; `apply` is denied
  (`self_config: role %q is read-only; apply is not allowed`); other roles have full access. API keys are
  **not** managed by the tool (not among allowed settings, never returned by `get`; use `/settings` API
  keys or env).
- **Tests**: `internal/app/selfconfig_test.go` — `TestSelfConfigToolRegistrationAndRoleMatrix`,
  `TestSelfConfigGetNoSecrets`, `TestSelfConfigValidateSchemaErrorsNoNetwork`,
  `TestSelfConfigValidateProbeSuccess`, `TestSelfConfigProbeFailureBlocksApply`,
  `TestSelfConfigApplyConfigWritesCanonicalAndReloads`, `TestSelfConfigApplySettingsOnly`,
  `TestSelfConfigApplyBothConfigAndSettings`, `TestSelfConfigSettingsValidationErrorsNoWrite`,
  `TestSelfConfigRequiresConfigOrSettings`, `TestSelfConfigApplyRollbackRemovesCreatedFile`,
  `TestSelfConfigApplyRollbackRestoresExistingFileAndSettings`,
  `TestSelfConfigInvalidBaseURLMasksUserinfo`, `TestSelfConfigValidateMissingAgentsFileNoProbe`,
  `TestSelfConfigFailedApplyBeforePersistCreatesNoDB`, `TestSelfConfigProbeDedupeIncludesAPIKey`,
  `TestSelfConfigGetMasksUserinfoInFileContent`, `TestSelfConfigGetDoesNotMaskNonURLStrings`,
  `TestSelfConfigAnthropicProbe`, `TestSelfConfigReadOnlyRoleDeniesApply`; `internal/roles/agents_file_test.go`
  — `TestAgentsFilePathLookup`, `TestCanonicalAndWriteAgentsContent`, `TestValidateAgentsContent`,
  `TestSetAndResetAgentModelPreservingFields`, `TestSetAgentModelCreatesFileAndRejectsInvalid`.
- **Docs**: `docs/en/agent.md`, `docs/en|ru/config.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `docs/en|ru/evolution.md`, `docs/en|ru/cli-rpc.md`, `readme.md`, `AGENTS.md`.
- **Post-review**: `get` masks userinfo only in actual URL strings with userinfo (via `url.Parse` +
  `User != nil`, e.g. `base_url`) recursively inside `agents_file.content`; other strings (system
  prompts/descriptions with `x:y@`) stay unchanged; output stays valid JSON, `content_masked: true` and a
  `warnings` entry only when a real URL userinfo was masked (credentials in `base_url` must be re-entered
  on apply); never returns secrets. The tool description is updated (get fields, probe uniqueness
  `(provider, base_url, model, resolved API key)` with different keys probed separately, sanitized errors,
  missing/invalid `ARES_AGENTS_FILE` before any probe). Validation/settings/probe errors and URLs are
  sanitized (`security.Redact` + `security.MaskURLs`); `probed[].provider`/`base_url`/`model` are sanitized
  too. The probe supports OpenAI-compatible and Anthropic (`x-api-key`, `/v1/messages`). A failed `apply`
  before the first mutation creates neither `agents.json` nor `ares.db` (the settings snapshot checks for
  the DB and does not create it); rollback reloads the runtime only if it was touched. Tests were
  added/updated in both packages (`internal/app/selfconfig_test.go`, `internal/roles/agents_file_test.go`;
  full list in the "Tests" section above); docs synced.

---

## 2026-12-26 — TUI `/agent` и `Shift+Tab`: выбор агента сессии и правка модели/размышлений агентов
## 2026-12-26 — TUI `/agent` and `Shift+Tab`: session agent picker and per-agent model/effort editing

### Русский
- **`/agent` (12-я встроенная команда TUI) и `Shift+Tab`** (`internal/interfaces/tui/agent.go`, `app.go`,
  `tui.go`, `suggest.go`, `internal/roles/agents_file.go`, `internal/term/keys.go`): команда видна в попапе
  (`/agent [list | <имя>]`, `Immediate=true`, `tui.cmd.agent.desc`), `tui.help` перечисляет 12 команд.
- **Агент сессии = `Session.Role`**: переключение только на primary-capable агента (`IsPrimaryRole`: режим
  `primary`|`all`; скрытые основные разрешены, `plan` разрешён; `worker`/`reviewer` только с `subagent`
  отклоняются), роль сохраняется в сессии (`UpdateSession`, `updated_at` обновляется), следующие ходы идут
  под новым агентом; новые сессии по-прежнему используют `rt.Primary` (`orchestrator_smart`, если не
  изменён `default_agent`). Во время хода `/agent` и `Shift+Tab` показывают статус занятости и ничего не
  делают.
- **Диалог «Агент»** (полноэкранный `/agent` без аргумента или `Shift+Tab`): не-скрытые primary-capable
  агенты (`PrimaryAgents()`, текущий отмечен `✓ `; описание — сводка модель/размышления + описание
  агента), пункты «Настройки агентов…» и «Закрыть»; выбор переключает агента, Esc закрывает.
- **«Настройки агентов…»**: все настроенные агенты (`rt.Roles.Order`, включая hidden/subagent; disabled
  отсутствуют; описание — режим · модель · размышления · описание) → действия «Модель и размышления…»,
  «Сбросить модель (по умолчанию)», «Назад». Пикер модели — «По умолчанию (наследовать)» + тот же список
  пресетов/`models.json`, что у `/model` (`custom` и пустой base URL исключены, scoped-фильтр); затем
  пикер размышлений: «По умолчанию (не задано)» + minimal/low/medium/high/xhigh/max (текущий отмечен).
  Esc в любом пикере отменяет всё изменение без записи.
- **Запись `agents.json`** (`agents_file.go`: `AgentsFilePath`, `SetAgentModel`, `ResetAgentModel`):
  сохраняется `agents.<id>.model = "пресет/модель"` и `thinking` (опускается при default); остальные
  агенты, поля верхнего уровня и `default_agent` сохраняются (порядок ключей/отступы могут измениться),
  запись атомарная. «По умолчанию (наследовать)»/Reset удаляют `model` и `thinking`. Путь: существующий
  `ARES_AGENTS_FILE` → `<каталог настроек>/agents.json` → `<dataDir>/agents.json`; если файла нет,
  создаётся `<каталог настроек>/agents.json` (переключает с legacy-семантики только `roles.json` на
  приоритет `agents.json`). После записи `PersistSettings(nil, nil)` перечитывает роли/конфиг; при ошибке
  перезагрузки прежнее содержимое файла восстанавливается (новый файл удаляется), ошибка показывается,
  роли рантайма не меняются.
- **Построчный режим**: `/agent` печатает список (текущий `*`, модель/размышления, описание) + usage,
  `/agent list` — только список, `/agent <имя>` переключает агента (нужна активная сессия; неизвестный →
  notFound, не primary → notPrimary); интерактивного редактора модели/размышлений в line-режиме нет.
- **Терминал**: `ESC[Z` (CSI Z), kitty CSI u `ESC[9;2u` и xterm modifyOtherKeys `ESC[27;2;9~` дают
  `Shift+Tab` (`KeyTab`, `Shift=true`); обычный Tab по-прежнему дополняет.
- **Тесты**: `internal/roles/agents_file_test.go` (`TestAgentsFilePathLookup`,
  `TestSetAndResetAgentModelPreservingFields`, `TestSetAgentModelCreatesFileAndRejectsInvalid`);
  `internal/interfaces/tui/agent_command_test.go` (`TestFullscreenAgentDialog`,
  `TestFullscreenAgentShiftTab`, `TestAgentBusyAndErrors`, `TestAgentSettingsModelEffort`,
  `TestAgentSettingsResetAndInherit`, `TestAgentSaveRollbackOnReloadFailure`, `TestAgentRussianAndLineMode`);
  обновлены тесты suggest/instant/help/keys (12 команд, `/agent`, Shift+Tab).
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en|ru/sessions.md`,
  `docs/en|ru/cli-rpc.md`, `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`,
  `readme.md`, `AGENTS.md`.
- **Пост-ревью**: уточнено, что после смены агента сессии следующие ходы используют промпт/тулы/конфиг и
  модель/размышления нового агента, но записи уровня сессии `model_change`/`thinking_level_change` в
  активной ветке сохраняют приоритет над моделью/размышлением агента (новая модель агента применяется,
  когда переопределения сессии нет). Запись `agents.json` — читаемый 2-пробельный JSON без
  HTML-экранирования (`&`/`<`/`>` сохраняются, `json.Encoder` с `SetEscapeHTML(false)`);
  `ResetAgentModel` удаляет запись агента, если после удаления `model`/`thinking` она пуста. Ошибка чтения
  резервной копии в TUI прерывает сохранение до записи; после успешной перезагрузки проверяется, что агент
  активной сессии остаётся primary-capable — иначе файл откатывается, прежний конфиг перезагружается
  (`PersistSettings(nil, nil)`), показывается `tui.agent.reloadLostRole`, статус успеха не ставится.
  `Shift+Tab` добавлен в раздел клавиш `/help` (`tui.help.keys`). Тесты: расширен
  `TestSetAndResetAgentModelPreservingFields` (пустая запись агента удаляется), новые
  `TestAgentSaveRollbackLostSessionRole`, `TestAgentBackupReadErrorAborts`, обновлены help/keys-тесты;
  доки синхронизированы.

### English
- **`/agent` (12th built-in TUI command) and `Shift+Tab`** (`internal/interfaces/tui/agent.go`, `app.go`,
  `tui.go`, `suggest.go`, `internal/roles/agents_file.go`, `internal/term/keys.go`): the command is visible
  in the popup (`/agent [list | <name>]`, `Immediate=true`, `tui.cmd.agent.desc`) and `tui.help` lists 12
  commands.
- **Session agent = `Session.Role`**: switching is allowed only to a primary-capable agent (`IsPrimaryRole`:
  mode `primary`|`all`; hidden primary agents allowed, `plan` allowed; subagent-only `worker`/`reviewer`
  rejected); the role is persisted in the session (`UpdateSession`, `updated_at` bumped) and following turns
  run under the new agent; new sessions still use `rt.Primary` (`orchestrator_smart` unless `default_agent`
  changed). While a turn runs, `/agent` and `Shift+Tab` show the busy status and do nothing.
- **"Agent" dialog** (fullscreen `/agent` without an argument or `Shift+Tab`): non-hidden primary-capable
  agents (`PrimaryAgents()`, the current one marked `✓ `; description = model/effort summary + agent
  description), items "Agent settings…" and "Close"; selecting switches the agent, Esc closes.
- **"Agent settings…"**: all configured agents (`rt.Roles.Order`, including hidden/subagent; disabled
  absent; description = mode · model · effort · description) → actions "Model and effort…", "Reset to
  default model", "Back". Model picker = "Default (inherit)" + the same provider presets/`models.json` list
  as `/model` (`custom` and empty base URL excluded, scoped filter applied); then the effort picker:
  "Default (not set)" + minimal/low/medium/high/xhigh/max (current marked). Esc in either picker cancels the
  whole change without writing.
- **`agents.json` writes** (`agents_file.go`: `AgentsFilePath`, `SetAgentModel`, `ResetAgentModel`):
  `agents.<id>.model = "preset/model"` and `thinking` (omitted when default) are saved; other agents,
  top-level fields and `default_agent` are preserved (map key order/indentation may change) with atomic
  writes. "Default (inherit)" / Reset remove `model` and `thinking`. Path: existing `ARES_AGENTS_FILE` →
  `<settings dir>/agents.json` → `<dataDir>/agents.json`; if no file exists, `<settings dir>/agents.json`
  is created (switches from legacy `roles.json`-only semantics to `agents.json` precedence). After the
  write `PersistSettings(nil, nil)` reloads roles/config; on a reload error the previous file content is
  restored (a newly created file is removed), the error is shown and runtime roles stay unchanged.
- **Line mode**: `/agent` prints the list (current `*`, model/effort, description) + usage, `/agent list`
  prints only the list, `/agent <name>` switches the agent (requires an active session; unknown → notFound,
  not primary → notPrimary); there is no interactive model/effort editor in line mode.
- **Terminal**: `ESC[Z` (CSI Z), kitty CSI u `ESC[9;2u` and xterm modifyOtherKeys `ESC[27;2;9~` produce
  `Shift+Tab` (`KeyTab`, `Shift=true`); plain Tab remains completion.
- **Tests**: `internal/roles/agents_file_test.go` (`TestAgentsFilePathLookup`,
  `TestSetAndResetAgentModelPreservingFields`, `TestSetAgentModelCreatesFileAndRejectsInvalid`);
  `internal/interfaces/tui/agent_command_test.go` (`TestFullscreenAgentDialog`,
  `TestFullscreenAgentShiftTab`, `TestAgentBusyAndErrors`, `TestAgentSettingsModelEffort`,
  `TestAgentSettingsResetAndInherit`, `TestAgentSaveRollbackOnReloadFailure`, `TestAgentRussianAndLineMode`);
  updated suggest/instant/help/keys tests (12 commands, `/agent`, Shift+Tab).
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/config.md`, `docs/en|ru/sessions.md`,
  `docs/en|ru/cli-rpc.md`, `docs/en/agent.md`, `docs/en/architecture.md`, `docs/en/testing.md`,
  `readme.md`, `AGENTS.md`.
- **Post-review**: clarified that after switching the session agent, following turns use the new agent's
  prompt/tools/config and model/effort, but session-level `model_change`/`thinking_level_change` entries on
  the active branch keep priority over the agent's model/effort (the new agent model applies when no
  session-level override exists). `agents.json` is rewritten as readable 2-space JSON without HTML escaping
  (`&`/`<`/`>` preserved, `json.Encoder` with `SetEscapeHTML(false)`); `ResetAgentModel` deletes the agent
  entry when it becomes empty after removing `model`/`thinking`. A backup-read error in the TUI aborts
  saving before writing; after a successful reload the TUI checks that the active session's agent is still
  primary-capable — otherwise the file is rolled back, the previous config is reloaded
  (`PersistSettings(nil, nil)`), `tui.agent.reloadLostRole` is shown and no success status is set.
  `Shift+Tab` is listed in `/help` keys (`tui.help.keys`). Tests: `TestSetAndResetAgentModelPreservingFields`
  extended (empty agent entry removed), new `TestAgentSaveRollbackLostSessionRole`,
  `TestAgentBackupReadErrorAborts`, help/keys tests updated; docs synced.

---

## 2026-12-25 — Конфигурация агентов в `agents.json` и встроенные агенты `build`/`plan`/`orchestrator_smart`
## 2026-12-25 — Agent configuration in `agents.json` and built-in `build`/`plan`/`orchestrator_smart` agents

### Русский
- **`agents.json`** (`internal/roles/roles.go`, `prompts.go`, `internal/config/roles.go`): поиск —
  `ARES_AGENTS_FILE` (обязан существовать; относительный путь — от каталога настроек) →
  `<каталог настроек>/agents.json` → `<ARES_DATA_DIR>/agents.json`; нет файла — встроенные агенты плюс
  legacy `roles.json`. Строгий JSON (неизвестные поля отклоняются): `default_agent` (по умолчанию
  `orchestrator_smart`), `agents.<id>`: `description`, `mode` (`primary`|`subagent`|`all`; для нового
  кастомного по умолчанию `primary`), `model` (строка `"пресет/модель#effort"` или объект
  `{preset, model, thinking}` или `null`), `thinking` (важнее `#effort`), `system`, `tools` (`"*"` или
  список), `can_delegate`, `delegate_to`, `max_steps` (алиас `steps`), `provider`, `base_url`,
  `api_key_env`, `hidden`, `disabled`.
- **Разрешение модели**: `пресет` ищется через `providers.Load(settingsDir)` (встроенные пресеты +
  `models.json`) → API/base URL/модель пресета; `#effort` задаёт reasoning effort; явные
  `thinking`/`provider`/`base_url` перекрывают пресет; модель без `/` — имя модели с дефолтами;
  неизвестный пресет — локализованная ошибка.
- **Встроенные агенты** (порядок): `orchestrator_smart` (основной по умолчанию; orchestratorTools;
  делегирует `worker`/`reviewer`/`worker-very-smart`; прежний промпт с эскалацией), `orchestrator`
  (основной; orchestratorTools; только `worker`/`reviewer`; простой промпт без `worker-very-smart`,
  worker ≤ 2 раунда затем отчёт пользователю), `build` (основной; workerTools: запись/проверки/`self_*`/
  push/merge/trial/`workspace_write`/`knowledge_write`/`task_set_*`; без делегирования; краткий промпт
  агента-разработчика EN/RU по мотивам build-агентов Pi/OpenCode), `plan` (основной; read-only
  reviewerTools; без делегирования; промпт: только пошаговый план, никогда не менять файлы/настройки и не
  запускать state-changing команды), `worker`/`reviewer`/`worker-very-smart` (субагенты, прежние промпты и
  тулы). `RoleConfig` получил `Mode` и `Hidden`; `PrimaryAgents()` — упорядоченный список не-скрытых
  `primary`/`all`.
- **Приоритет и совместимость**: env роли `ARES_<ROLE>_*` (верхний регистр, прочие символы → `_`;
  `orchestrator_smart` → `ORCHESTRATOR_SMART`, `build` → `BUILD`, `plan` → `PLAN`, `worker-very-smart` →
  `VERY_SMART`; кастомные — generic) > `agents.json` > legacy `roles.json` > встроенные дефолты. При
  наличии `agents.json`: набор = встроенные + агенты из файла, `disabled: true` удаляет агента, legacy
  `roles.json` только переопределяет поля существующих агентов (`replace_defaults` игнорируется). Без
  `agents.json` семантика `roles.json` (включая `replace_defaults` и новые роли) сохранена.
- **Валидация**: кастомному агенту нужны непустые `system` + `tools`; id без пробелов и `/`;
  `default_agent` существует, не disabled/hidden, режим `primary`|`all`; цели `delegate_to` существуют, не
  disabled, режим `subagent`|`all` (по умолчанию для делегирующего кастомного — все остальные
  `subagent`/`all`); тулы проверяются по доступным (`mcp_*` допускаются, `delegate` в `tools` запрещён).
- **CLI**: `ares roles [--json]` показывает `mode` (в тексте строка `mode: … | provider: … |
  reasoning_effort: …`, в JSON ещё `hidden`), primary по умолчанию `orchestrator_smart`; существующие
  сессии с ролью `orchestrator` продолжают работать как простой оркестратор; новые сессии используют
  `orchestrator_smart`, если не переопределены `default_agent`/legacy `primary`.
- **Атрибуция**: формат/UX конфигурации агентов вдохновлён OpenCode (https://opencode.ai, MIT) — карта
  `agents.<id>`, `mode`, `provider/model#variant`, системный промпт, `hidden`/`disabled`, `default_agent`,
  дух `build`/`plan`; код OpenCode не используется, реализация самостоятельная; атрибуция Pi сохранена.
- **Тесты**: `internal/roles/agents_config_test.go` (13 тестов), `internal/app/agents_config_test.go`
  (`TestRuntimeAppliesAgentsJSONModelAndEffort`), адаптированные тесты roles/agent/config/cli.
- **Документация**: `docs/en|ru/config.md`, `docs/en/agent.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `docs/en|ru/cli-rpc.md`, `readme.md`, `AGENTS.md`, `.env.example`.
- **Пост-ревью**: роли только для чтения `plan` и `reviewer` обрабатываются единообразно и проверяются в
  коде (`internal/tools/builtin/readonly.go` `isReadOnlyRole`): запрещены `install` у `go_sdk`/
  `evolution_setup` (`go_sdk.error.readOnly`/`evolution_setup.error.readOnly`), `task_set_projects`/
  `task_set_status` и `self_branch` create/switch (`current`/`list` разрешены); `shell_exec`/`self_checks`
  по-прежнему регулируются промптом. Доки и тесты (`go_sdk_test.go`, `evolution_setup_test.go`,
  `projects_test.go`, `evolution_test.go` — циклы по `reviewer` и `plan`) обновлены.
- **Пост-ревью 2**: primary-capable сессии — `(*roles.Config).IsPrimaryRole(name)` (роль существует и
  имеет режим `primary`|`all`; скрытые основные агенты подходят, роли только с `subagent` — нет); все
  проверки основной сессии принимают сессию любого primary-capable агента и выполняют её под собственной
  сохранённой ролью: `PrepareRun`/`ares run --session`, `--continue` (последняя primary-capable), `--fork`,
  RPC, TUI `/sessions` (список/открытие/импорт), веб `POST /api/sessions/{id}/messages`; legacy-сессии с
  ролью `orchestrator` остаются доступны как простой оркестратор, дефолтная роль импорта `orchestrator` —
  валидный primary-capable агент. `self_branch` create/switch запрещён в коде для `orchestrator_smart`,
  `orchestrator`, `plan` и `reviewer` (только `current`/`list`; тексты правил в промптах обновлены).
  Промпт `build` получил общие правила безопасности/эволюции АРЭС (ветка эволюции, без прямых коммитов в
  main/master, не коммитить сломанный код, push/merge только после приёмки reviewer и явного согласия
  пользователя, чистое дерево/без force-push, обновление доков/changelog, секреты, AGENTS.md; EN+RU).
  `hidden: true` исключаются из `delegate_to` по умолчанию, но делегируемы по явному имени. Legacy
  `roles.json` при наличии `agents.json` может переопределять поля любого существующего агента (включая
  кастомных из `agents.json`), только не заданные явно в `agents.json` (по полям env > agents.json >
  roles.json > builtin). Явный `provider` без `base_url` сбрасывает base URL из пресета — применяется
  дефолт провайдера (явный `base_url` всё равно важнее). Индекс `docs/README.md`, доки и тесты обновлены
  (`TestPrepareRunAcceptsLegacyOrchestratorSession`, `TestRunLegacyOrchestratorSessionContinueFork`,
  `TestLegacyOrchestratorSessionListAndUse`, `TestMessagesAcceptsLegacyOrchestratorSession`,
  `TestHiddenSubagentExcludedFromDefaultDelegateTo`, `TestAgentsJSONCustomAgentLegacyRolesOverridePrecedence`,
  тесты промптов/матрицы/провайдера).
- **Пост-ревью 3**: явный `provider` без `base_url` сбрасывает base URL пресета, но если legacy
  `roles.json` (не заданный явно в `agents.json`) содержит `base_url`, применяется именно этот legacy
  `base_url` вместо дефолта провайдера. `ares run --model`/`--provider`/`--tools` и стартовые
  `ares rpc --model`/`--provider` применяются к собственной primary-capable роли запуска сессии (не только
  к `rt.Primary`): при продолжении legacy-сессий `orchestrator`/`build`/`plan` переопределения действуют
  на их роль, а баннер показывает провайдера/модель роли запуска.

### English
- **`agents.json`** (`internal/roles/roles.go`, `prompts.go`, `internal/config/roles.go`): lookup —
  `ARES_AGENTS_FILE` (must exist; relative to the settings dir) → `<settings dir>/agents.json` →
  `<ARES_DATA_DIR>/agents.json`; no file → built-in agents plus legacy `roles.json`. Strict JSON (unknown
  fields rejected): `default_agent` (default `orchestrator_smart`), `agents.<id>`: `description`, `mode`
  (`primary`|`subagent`|`all`; default `primary` for a new custom agent), `model` (string
  `"preset/model#effort"` or object `{preset, model, thinking}` or null), `thinking` (overrides `#effort`),
  `system`, `tools` (`"*"` or list), `can_delegate`, `delegate_to`, `max_steps` (alias `steps`),
  `provider`, `base_url`, `api_key_env`, `hidden`, `disabled`.
- **Model resolution**: the preset is looked up via `providers.Load(settingsDir)` (built-in presets +
  `models.json`) → preset API/base URL/model; `#effort` sets reasoning effort; explicit
  `thinking`/`provider`/`base_url` override the preset; a model without `/` is the model name with
  defaults; unknown preset → localized error.
- **Built-in agents** (order): `orchestrator_smart` (default primary; orchestratorTools; delegates
  `worker`/`reviewer`/`worker-very-smart`; the existing escalation prompt), `orchestrator` (primary;
  orchestratorTools; `worker`/`reviewer` only; simple prompt without `worker-very-smart`, worker ≤ 2 rounds
  then report to the user), `build` (primary; workerTools: write/checks/`self_*`/push/merge/trial/
  `workspace_write`/`knowledge_write`/`task_set_*`; no delegate; concise coding-agent prompt EN/RU inspired
  by Pi/OpenCode build agents), `plan` (primary; read-only reviewerTools; no delegate; prompt: step-by-step
  plan only, never modify files/settings or run state-changing commands), `worker`/`reviewer`/
  `worker-very-smart` (subagents, existing prompts/tools). `RoleConfig` gained `Mode` and `Hidden`;
  `PrimaryAgents()` returns the ordered non-hidden `primary`/`all` agents.
- **Precedence and compatibility**: role env `ARES_<ROLE>_*` (uppercase, other characters → `_`;
  `orchestrator_smart` → `ORCHESTRATOR_SMART`, `build` → `BUILD`, `plan` → `PLAN`, `worker-very-smart` →
  `VERY_SMART`; generic for custom names) > `agents.json` > legacy `roles.json` > built-in defaults. With
  `agents.json`: built-ins + file agents, `disabled: true` removes an agent, legacy `roles.json` only
  overrides fields of existing agents (`replace_defaults` ignored). Without `agents.json` the `roles.json`
  semantics (including `replace_defaults` and new roles) are preserved.
- **Validation**: a custom agent requires non-empty `system` + `tools`; ids without whitespace/`/`;
  `default_agent` exists, not disabled/hidden, mode `primary`|`all`; `delegate_to` targets exist, not
  disabled, mode `subagent`|`all` (default for a delegating custom agent = all other `subagent`/`all`
  agents); tools validated against available tools (`mcp_*` excepted, `delegate` forbidden in `tools`).
- **CLI**: `ares roles [--json]` shows `mode` (text line `mode: … | provider: … | reasoning_effort: …`,
  JSON also `hidden`), default primary `orchestrator_smart`; existing sessions with role `orchestrator`
  keep running as the simple orchestrator; new sessions use `orchestrator_smart` unless `default_agent`/
  legacy `primary` overrides it.
- **Attribution**: the agent configuration format/UX is inspired by OpenCode (https://opencode.ai, MIT) —
  the `agents.<id>` map, `mode`, `provider/model#variant`, system prompt, `hidden`/`disabled`,
  `default_agent`, and the spirit of `build`/`plan`; no OpenCode code is used, the implementation is ARES's
  own; the Pi attribution is kept.
- **Tests**: `internal/roles/agents_config_test.go` (13 tests), `internal/app/agents_config_test.go`
  (`TestRuntimeAppliesAgentsJSONModelAndEffort`), adapted roles/agent/config/cli tests.
- **Docs**: `docs/en|ru/config.md`, `docs/en/agent.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `docs/en|ru/cli-rpc.md`, `readme.md`, `AGENTS.md`, `.env.example`.
- **Post-review**: the read-only roles `plan` and `reviewer` are handled uniformly and enforced in code
  (`internal/tools/builtin/readonly.go` `isReadOnlyRole`): `install` of `go_sdk`/`evolution_setup` is
  denied (`go_sdk.error.readOnly`/`evolution_setup.error.readOnly`), as are `task_set_projects`/
  `task_set_status` and `self_branch` create/switch (`current`/`list` allowed); `shell_exec`/`self_checks`
  remain prompt-governed. Docs and tests (`go_sdk_test.go`, `evolution_setup_test.go`, `projects_test.go`,
  `evolution_test.go` — loops over `reviewer` and `plan`) updated.
- **Post-review 2**: primary-capable sessions — `(*roles.Config).IsPrimaryRole(name)` (the role exists and
  has mode `primary`|`all`; hidden primary agents count, subagent-only roles do not); every primary-session
  check accepts any primary-capable agent's session and runs it under its own saved role: `PrepareRun` /
  `ares run --session`, `--continue` (newest primary-capable), `--fork`, RPC, TUI `/sessions`
  (list/use/import), web `POST /api/sessions/{id}/messages`; legacy sessions with role `orchestrator`
  remain usable as the simple orchestrator, and the storage/import default role `orchestrator` stays a
  valid primary-capable agent. `self_branch` create/switch is denied in code for `orchestrator_smart`,
  `orchestrator`, `plan` and `reviewer` (only `current`/`list`; prompt rule texts updated). The `build`
  prompt now carries the shared ARES safety/evolution rules (evolution branch only, no direct main/master
  commits, never commit broken code, push/merge only after reviewer acceptance and explicit user consent,
  clean tree/no force-push, docs/changelog updates, secrets, AGENTS.md; EN+RU). `hidden: true` agents are
  excluded from default `delegate_to` lists but stay delegable by explicit name. Legacy `roles.json` with
  `agents.json` present may override fields of any existing agent (including custom agents from
  `agents.json`), only fields not set explicitly in `agents.json` (per field env > agents.json > roles.json
  > builtin). An explicit `provider` without `base_url` clears the preset-derived base URL so the provider
  default applies (explicit `base_url` still wins). `docs/README.md` index, docs and tests updated
  (`TestPrepareRunAcceptsLegacyOrchestratorSession`, `TestRunLegacyOrchestratorSessionContinueFork`,
  `TestLegacyOrchestratorSessionListAndUse`, `TestMessagesAcceptsLegacyOrchestratorSession`,
  `TestHiddenSubagentExcludedFromDefaultDelegateTo`, `TestAgentsJSONCustomAgentLegacyRolesOverridePrecedence`,
  prompt/matrix/provider tests).
- **Post-review 3**: an explicit `provider` without `base_url` clears the preset-derived base URL, but if
  legacy `roles.json` (not set explicitly in `agents.json`) supplies `base_url`, that legacy `base_url`
  applies instead of the provider default. `ares run --model`/`--provider`/`--tools` and `ares rpc` startup
  `--model`/`--provider` apply to the session's own primary-capable run role (not only `rt.Primary`):
  continuing legacy `orchestrator`/`build`/`plan` sessions applies the overrides to that role, and the
  banner reflects the run role's provider/model.

---

## 2026-12-25 — Именованные API-ключи провайдеров (шифрование с привязкой к машине, SQLite)
## 2026-12-25 — Named provider API keys (machine-bound encryption, SQLite)

### Русский
- **Именованные ключи в SQLite** (`internal/settings/keys.go`): таблица `provider_keys(id, provider, name,
  key_enc, hint, active, created_at, updated_at, UNIQUE(provider, name))` в `ares.db`;
  `ProviderKey` без секрета (`hint` = `…` + последние 4 символа); `ListProviderKeys`/`AddProviderKey`
  (первый ключ провайдера авто-активный; дубликат имени — ошибка)/`UpdateProviderKey`/`RenameProviderKey`/
  `SetActiveProviderKey`/`DeleteProviderKey` (удаление активного делает активным первый оставшийся по
  имени)/`ActiveProviderKey`/`HasProviderKeys`; секрет шифруется перед записью и расшифровывается только
  активный ключ.
- **Шифрование с привязкой к машине** (`internal/security/machinekey*.go`): `ProtectSecret`/
  `UnprotectSecret`; Windows — DPAPI machine scope (`CryptProtectData`/`CryptUnprotectData`,
  `CRYPTPROTECT_LOCAL_MACHINE`, фиксированная энтропия `ares-provider-key-v1`), формат `dpapi:`+base64;
  остальные ОС — AES-256-GCM с ключом SHA-256(`"ares-provider-key-v1|" + machineID`) (Linux
  `/etc/machine-id`/`/var/lib/dbus/machine-id`, macOS `ioreg` `IOPlatformUUID`, фолбэк hostname), формат
  `v1:`+base64(nonce||ct); чужая машина/подмена → явная ошибка без секрета и шифртекста
  (`settings.keys.decryptFailed`).
- **Миграция и разрешение ключей** (`internal/config/dotenv.go`, `internal/app/app.go`): при старте legacy
  строки БД `AI_API_KEY`/`ARES_API_KEY` один раз переносятся в `provider_keys` (`default`, активный,
  провайдер по `providers.MatchIn` от действующих provider/base URL, иначе `custom`) и удаляются (в env не
  экспортируются); если у провайдера уже есть ключи — строки просто удаляются; наличие `provider_keys`
  подавляет повторный импорт legacy `.env`. Приоритет: явный env `AI_API_KEY`/`ARES_API_KEY` (и
  `ARES_<ROLE>_API_KEY`/`api_key_env`) > активный сохранённый ключ сопоставленного пресета > `KeyEnv`
  (`OPENCODE_API_KEY`); переопределения роли (`roles.json`/`ARES_<ROLE>_*`) теперь тоже разрешают
  сохранённые ключи своего пресета (прежнее ограничение снято). `RefreshProviderKeys()` перечитывает
  `Config`/`Roles` без записи; ошибка расшифровки — ошибка `New`/`PersistSettings`/`RefreshProviderKeys`.
- **TUI** (`internal/interfaces/tui/providerkeys.go`, `menu.go`): пункт `/settings` «API-ключи» заменяет
  одиночный «API-ключ» — пикер провайдеров (без `custom`/пустого base URL; описание «нет ключей» или
  «N ключей · активный: имя») → менеджер ключей (`[активный] имя`, hint и время; «＋ Добавить ключ…»,
  «Переименовать…», «Удалить…», действия ключа «Сделать активным»/«Обновить секрет…»/«Переименовать…»/
  «Удалить…» с подтверждением; секрет только маскированным вводом); каждое изменение вызывает
  `RefreshProviderKeys`. Мастер подключения, ввод ключа в `/model` и пресеты сохраняют непустой ключ как
  `default` активный в `provider_keys` (без записи `AI_API_KEY` в БД); `-` удаляет `default` (другие ключи
  остаются); «Выйти (удалить API-ключ)» удаляет все ключи текущего сопоставленного провайдера.
- **Веб** (`internal/interfaces/web/web.go`): `has_key` истинен при явном `models.json` `apiKey`, ИЛИ
  непустой `KeyEnv` в рантайме, ИЛИ наличии `provider_keys`; `POST /api/settings` `api_key` (непустой, не
  `-`) сохраняет/обновляет `default` активный + `RefreshProviderKeys`, `""`/`-` удаляет все ключи
  провайдера; секрет не возвращается; в SPA формы ключа нет.
- **Setup** (`internal/setup/setup.go`): `ares setup` сохраняет ключ в `provider_keys` (`default`
  активный; пресет через `MatchIn`, иначе `custom`), удаляет legacy-строки при установке/очистке;
  `ClearAPIKey` очищает ключи провайдера; «оставить текущий»/сводка читают активный ключ;
  `IsEmptySettings` учитывает `provider_keys`.
- **Тесты**: `internal/security/machinekey_test.go`, `machinekey_other_test.go`; `internal/settings/
  keys_test.go`; `internal/config/settings_test.go` (миграция); `internal/app/providerkeys_test.go`;
  `internal/interfaces/tui/providerkeys_test.go` + адаптированные menu/providers_config тесты;
  `internal/interfaces/web/providerkeys_test.go`; setup/CLI тесты.
- **Ограничения**: ключи привязаны к машине (копия `ares.db` на другой машине не расшифруется — введите
  ключ заново); `models.json` `apiKey`/`keyEnv` без изменений; env-переменные остаются явным
  переопределением; в веб-интерфейсе формы ключа нет (только API); секреты не показываются (только hint).
- **Документация**: `docs/en|ru/config.md`, `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`,
  `docs/en|ru/web.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Пост-ревью**: runtime разрешает сохранённые ключи для корзины endpoint'а — сопоставленного пресета или
  `custom` (`providerKeyID`), поэтому ключи `custom`/несопоставленных URL (миграция, setup, мастер с
  изменённым base URL, веб) разрешаются; `KeyEnv` действует только у сопоставленных пресетов. Приоритет:
  явный env `AI_API_KEY`/`ARES_API_KEY` (и `ARES_<ROLE>_API_KEY`/`api_key_env`) важнее везде, включая
  переопределения роли; без явного глобального env роль со своим endpoint берёт активный сохранённый ключ
  своей корзины → `KeyEnv` своего пресета → унаследованный глобальный ключ. `ares doctor` (`has_api_key`)
  теперь истинен для явного env-ключа, сохранённых активных ключей корзины (проверка наличия без
  расшифровки, БД не создаётся) или `KeyEnv` сопоставленного пресета (повреждённый ключ тоже true до
  ошибки в рантайме). Расшифрованные сохранённые ключи регистрируются в `security.RegisterSecret` и
  маскируются `Redact`/`RedactAny` как env-ключи. Запись ключей TUI/web идёт ДО `PersistSettings` с
  best-effort восстановлением прежних ключей при ошибке (не одна транзакция БД); пути чтения (`/settings`,
  пикеры, `GET /api/settings`) не создают `ares.db`; `setup.importLegacyDotEnv` пропускает импорт `.env`
  при наличии `provider_keys`; пустой machine-id в не-Windows — fail-closed с явной ошибкой; ошибка
  расшифровки локализуется с учётом `ARES_LANG` резолвера (`ActiveProviderKeyLang`). Тесты:
  `security/secret_register_test.go`, `machinekey_other_test.go` (`TestEmptyMachineIDFailsClosed`),
  `internal/cli/providerkeys_test.go` (`TestDoctorHasAPIKeyStoredEnvAndNone`), обновлённые app/TUI/web/
  settings/setup/config тесты (`TestMigrationCustomEndpointResolvesInNew`,
  `TestStoredProviderKeyRegisteredForRedaction`, `TestHasProviderAPIKey`,
  `TestProviderKeySecretAndLocalizedDecryptError`, `TestLoginWizardEditedBaseURLStoresCustomKey`,
  `TestSettingsReadDoesNotCreateDB`, `TestLoginKeyRollbackOnPersistFailure`,
  `TestSettingsGetDoesNotCreateDB`, `TestSettingsPostAPIKeyCustomEndpoint`,
  `TestSettingsPostAPIKeyRollbackOnPersistFailure`, `TestSettingsPostAPIKeyClearRollbackRestoresKeys`,
  `TestImportLegacyDotEnvSkippedWhenProviderKeysExist`, `TestSetupCustomBaseURLKeyResolvesInRuntime`).

### English
- **Named keys in SQLite** (`internal/settings/keys.go`): table `provider_keys(id, provider, name, key_enc,
  hint, active, created_at, updated_at, UNIQUE(provider, name))` in `ares.db`; `ProviderKey` without the
  secret (`hint` = `…` + last 4 runes); `ListProviderKeys`/`AddProviderKey` (the first key of a provider is
  auto-active; duplicate name → error)/`UpdateProviderKey`/`RenameProviderKey`/`SetActiveProviderKey`/
  `DeleteProviderKey` (deleting the active key promotes the first remaining by name)/`ActiveProviderKey`/
  `HasProviderKeys`; the secret is encrypted before writing and only the active key is decrypted.
- **Machine-bound encryption** (`internal/security/machinekey*.go`): `ProtectSecret`/`UnprotectSecret`;
  Windows — DPAPI machine scope (`CryptProtectData`/`CryptUnprotectData`, `CRYPTPROTECT_LOCAL_MACHINE`,
  fixed entropy `ares-provider-key-v1`), format `dpapi:`+base64; elsewhere — AES-256-GCM with key
  SHA-256(`"ares-provider-key-v1|" + machineID`) (Linux `/etc/machine-id`/`/var/lib/dbus/machine-id`, macOS
  `ioreg` `IOPlatformUUID`, hostname fallback), format `v1:`+base64(nonce||ct); another machine/tampering →
  explicit error without the secret or ciphertext (`settings.keys.decryptFailed`).
- **Migration and key resolution** (`internal/config/dotenv.go`, `internal/app/app.go`): on startup legacy
  DB rows `AI_API_KEY`/`ARES_API_KEY` are migrated once into `provider_keys` (`default`, active, provider by
  `providers.MatchIn` from the effective provider/base URL, else `custom`) and removed (not exported to
  env); if the provider already has named keys the rows are removed without import; `provider_keys`
  presence suppresses legacy `.env` re-import. Precedence: explicit env `AI_API_KEY`/`ARES_API_KEY` (and
  `ARES_<ROLE>_API_KEY`/`api_key_env`) > active stored key of the matched preset > `KeyEnv`
  (`OPENCODE_API_KEY`); role-level overrides (`roles.json`/`ARES_<ROLE>_*`) now resolve stored keys for
  their own preset too (previous limitation removed). `RefreshProviderKeys()` reloads `Config`/`Roles`
  without writing; a decrypt failure is an error from `New`/`PersistSettings`/`RefreshProviderKeys`.
- **TUI** (`internal/interfaces/tui/providerkeys.go`, `menu.go`): the `/settings` item "API keys" replaces
  the single "API key" — provider picker (skipping `custom`/empty base URL; description `no keys` or
  `N keys · active: name`) → keys manager (`[active] name`, hint and timestamp; `＋ Add key…`,
  `Rename…`, `Delete…`; per-key actions `Make active`/`Update secret…`/`Rename…`/`Delete…` with
  confirmation; the secret is entered masked only); every mutation calls `RefreshProviderKeys`. The
  connect wizard, `/model` key prompt and presets store a non-empty key as the active `default` in
  `provider_keys` (no `AI_API_KEY` DB writes); `-` deletes `default` (other keys stay); "Log out (delete API
  key)" deletes all keys of the current matched provider.
- **Web** (`internal/interfaces/web/web.go`): `has_key` is true for an explicit `models.json` `apiKey`, OR
  a non-empty `KeyEnv` at runtime, OR `provider_keys` rows; `POST /api/settings` `api_key` (non-empty, not
  `-`) stores/updates the active `default` + `RefreshProviderKeys`, `""`/`-` deletes all keys of the
  provider; the secret is never returned; the SPA has no key form.
- **Setup** (`internal/setup/setup.go`): `ares setup` stores the key in `provider_keys` (`default` active;
  preset via `MatchIn`, else `custom`), deletes legacy rows on set/clear; `ClearAPIKey` clears the
  provider's keys; "keep current"/summary read the active key; `IsEmptySettings` counts `provider_keys`.
- **Tests**: `internal/security/machinekey_test.go`, `machinekey_other_test.go`; `internal/settings/
  keys_test.go`; `internal/config/settings_test.go` (migration); `internal/app/providerkeys_test.go`;
  `internal/interfaces/tui/providerkeys_test.go` + adapted menu/providers_config tests;
  `internal/interfaces/web/providerkeys_test.go`; setup/CLI tests.
- **Limitations**: keys are machine-bound (a copied `ares.db` does not decrypt on another machine — re-enter
  the key); `models.json` `apiKey`/`keyEnv` unchanged; env vars remain an explicit
  override; the web UI has no key form (API only); secrets are never shown (hint only).
- **Docs**: `docs/en|ru/config.md`, `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en|ru/web.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.
- **Post-review**: the runtime resolves stored keys for the endpoint bucket — matched preset or `custom`
  (`providerKeyID`), so `custom`/unmatched-URL keys (migration, setup, wizard with an edited base URL, web)
  resolve; `KeyEnv` applies only to matched presets. Precedence: explicit env `AI_API_KEY`/`ARES_API_KEY`
  (and `ARES_<ROLE>_API_KEY`/`api_key_env`) wins everywhere, including role-level overrides; without an
  explicit global env key a role with its own endpoint resolves the active stored key of its own bucket →
  its preset `KeyEnv` → the inherited global key. `ares doctor` (`has_api_key`) is now true for an explicit
  env key, stored active keys of the bucket (presence check without decryption, the DB is not created) or a
  matched preset's `KeyEnv` (a corrupt key still reports true until runtime failure). Decrypted stored keys
  are registered with `security.RegisterSecret` and masked by `Redact`/`RedactAny` like env keys. TUI/web
  key writes happen BEFORE `PersistSettings` with best-effort restore of the prior keys on failure (not one
  DB transaction); read paths (`/settings`, pickers, `GET /api/settings`) do not create `ares.db`;
  `setup.importLegacyDotEnv` skips `.env` import when `provider_keys` has rows; an empty machine id on
  non-Windows fails closed with an explicit error; the decrypt error is localized with the resolver's
  `ARES_LANG` (`ActiveProviderKeyLang`). Tests: `security/secret_register_test.go`,
  `machinekey_other_test.go` (`TestEmptyMachineIDFailsClosed`), `internal/cli/providerkeys_test.go`
  (`TestDoctorHasAPIKeyStoredEnvAndNone`), updated app/TUI/web/settings/setup/config tests
  (`TestMigrationCustomEndpointResolvesInNew`, `TestStoredProviderKeyRegisteredForRedaction`,
  `TestHasProviderAPIKey`, `TestProviderKeySecretAndLocalizedDecryptError`,
  `TestLoginWizardEditedBaseURLStoresCustomKey`, `TestSettingsReadDoesNotCreateDB`,
  `TestLoginKeyRollbackOnPersistFailure`, `TestSettingsGetDoesNotCreateDB`,
  `TestSettingsPostAPIKeyCustomEndpoint`, `TestSettingsPostAPIKeyRollbackOnPersistFailure`,
  `TestSettingsPostAPIKeyClearRollbackRestoresKeys`, `TestImportLegacyDotEnvSkippedWhenProviderKeysExist`,
  `TestSetupCustomBaseURLKeyResolvesInRuntime`).

---

## 2026-12-25 — Несколько проектов и именованные воркспейсы у сессии; реестры в `/settings`, архив вместо удаления
## 2026-12-25 — Multiple projects and named workspaces per session; registries in `/settings`, archive instead of delete

### Русский
- **Реестр именованных воркспейсов** (`internal/storage/workspaces.go`): `Workspace{Name, Path, Archived,
  CreatedAt, UpdatedAt}` в `<dataDir>/workspaces.json`; имя — slug по тем же правилам, что и у проектов,
  путь — существующий каталог; `ListWorkspaces`/`GetWorkspace`/`AddWorkspace`/`RenameWorkspace` (обновляет
  `workspace_names` сессий)/`SetWorkspacePath`/`SetWorkspaceArchived`/`RemoveWorkspace` (отказ, если на
  воркспейс ссылается сессия).
- **Проекты** (`internal/storage/projects.go`): поле `Project.Archived`; `RenameProject` (обновляет ссылки в
  сессиях и задачах), `SetProjectDescription`, `SetProjectPaths` (только существующие каталоги, минимум
  один; VCS пересчитывается), `SetProjectArchived`, `RemoveProject` (отказ для используемого —
  `storage.project.inUse`); привязка архивного проекта отклоняется (`storage.project.archived`), если он
  ещё не привязан.
- **Несколько проектов и именованные воркспейсы у сессии** (`store.go`, `links.go`): `Session.Projects`
  (несколько; legacy `Project` зеркалит первый; старые сессии только с `project` загружаются как
  `projects: [project]`) и `Session.WorkspaceNames`; `SetSessionProjects`/`AddSessionProject`/
  `RemoveSessionProject`/`SetSessionProject`, `SetSessionWorkspaceNames`/`AddSessionWorkspaceName`/
  `RemoveSessionWorkspaceName`; сырые `Workspaces` не изменились. Эффективные проекты = проекты сессии +
  проекты задачи (архивные включаются, если привязаны); эффективные workspace = явные каталоги → пути
  именованных воркспейсов → пути эффективных проектов (дедупликация). `import.go` поддерживает в
  заголовке `projects`, `workspace_names` и legacy `project` (неизвестные имена отбрасываются).
- **TUI `/settings` — менеджеры реестров** (`internal/interfaces/tui/manage.go`, `menu.go`): пункты
  «Проекты» и «Воркспейсы» с описанием «%d активных, %d в архиве». Проекты: активный список, «＋ Добавить
  проект…» (имя → папки через `;` → описание), действия «Изменить описание…», «Пути…» (добавить/убрать
  папку), «Переименовать…», «В архив», «Назад»; архив → «Восстановить». Воркспейсы: активный список,
  «＋ Добавить воркспейс…» (имя → путь), «Изменить путь…», «Переименовать…», «В архив», «Назад»; архив →
  «Восстановить». Удаления в UI нет — архив вместо удаления; переименование обновляет ссылки.
- **Команды сессии** (`app.go`, `tui.go`, `suggest.go`): `/project [list | <name> | rm <name> | none]` —
  полноэкранный пикер-переключатель `[x]`/`[ ]` по активным и уже привязанным архивным проектам (выбор
  переключает и переоткрывает; «Отвязать все», «Закрыть»; пустая подсказка указывает на `/settings`),
  аргументы в обоих режимах; `/workspace [list | add <name|dir> | rm <name|dir>] | favorite add|rm|list` —
  пикер-переключатель именованных воркспейсов + «＋ Добавить каталог…», «Отвязать все», «Сведения»,
  «Закрыть»; `list`/сведения показывают явные каталоги, привязанные имена, эффективные workspace и
  избранное; `add`/`rm` принимают имя воркспейса реестра или сырой каталог; `favorite` без изменений.
  `/session project` (без аргумента — пикер; пункт меню «Задать проект…» ведёт в тот же пикер) и
  `/session workspace add|rm <name|dir>` используют ту же логику. Строки usage обновлены.
- **Экспорт JSONL** (`menu.go`): заголовок добавляет `projects` и `workspace_names` (legacy `project` =
  первый и `workspaces` сохранены).
- **CLI** (`internal/cli/sessions.go`, `cli.go`): `ares sessions attach --project <name>` — повторяемый и
  аддитивный (существующие привязки сохраняются, атомарная проверка до изменений), новый повторяемый
  `--workspace-name <name>`; `sessions list/show --json` несут `projects` и `workspace_names` (legacy
  `project` сохранён), текст показывает объединённые проекты и строку `имена воркспейсов:`; `ares projects
  list/show` помечают архивные `(в архиве)`, `projects remove` отказывает для используемых (архив — в TUI
  `/settings`).
- **Веб** (`internal/interfaces/web/web.go`, `app.js`): `GET /api/sessions/{id}` и список сессий отдают
  `projects`/`workspace_names` (legacy `project`); `?q=` ищет по всем привязанным проектам, `?project=` —
  по эффективным; `/api/projects` включает архивные (`archived: true`); SPA показывает объединённые
  `s.projects` (фолбэк `s.project`).
- **Инструменты** (`internal/tools/builtin/projects.go`): `projects_list`/`project_get` помечают архивные
  `(в архиве)`; `task_set_projects` отклоняет архивный проект для новых привязок, существующая архивная
  связь остаётся обновляемой.
- **Тесты**: `internal/storage/projects_manage_test.go`, `internal/storage/workspaces_test.go`,
  `internal/interfaces/tui/projects_workspaces_test.go`, `internal/cli/sessions_test.go`
  (`TestCLISessionsMultiProjectsAndWorkspaceNames`), `internal/tools/builtin/projects_test.go`
  (`TestArchivedProjectsMarkersAndTaskLinks`), web
  `TestSessionsMultipleProjectsAndWorkspaceNamesAPI`, адаптированные тесты TUI/CLI/web/tools.
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/sessions.md`, `docs/en|ru/cli-rpc.md`,
  `docs/en|ru/web.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

### English
- **Named workspaces registry** (`internal/storage/workspaces.go`): `Workspace{Name, Path, Archived,
  CreatedAt, UpdatedAt}` in `<dataDir>/workspaces.json`; the name is a slug with the project rules, the
  path must be an existing directory; `ListWorkspaces`/`GetWorkspace`/`AddWorkspace`/`RenameWorkspace`
  (updates sessions' `workspace_names`)/`SetWorkspacePath`/`SetWorkspaceArchived`/`RemoveWorkspace` (refused
  while a session references the workspace).
- **Projects** (`internal/storage/projects.go`): `Project.Archived`; `RenameProject` (updates session and
  task references), `SetProjectDescription`, `SetProjectPaths` (existing directories only, at least one; VCS
  recomputed), `SetProjectArchived`, `RemoveProject` (refused when in use — `storage.project.inUse`); linking
  an archived project is rejected (`storage.project.archived`) unless it is already linked.
- **Multiple projects and named workspaces per session** (`store.go`, `links.go`): `Session.Projects`
  (several; legacy `Project` mirrors the first; legacy sessions with only `project` load as
  `projects: [project]`) and `Session.WorkspaceNames`; `SetSessionProjects`/`AddSessionProject`/
  `RemoveSessionProject`/`SetSessionProject`, `SetSessionWorkspaceNames`/`AddSessionWorkspaceName`/
  `RemoveSessionWorkspaceName`; raw `Workspaces` unchanged. Effective projects = session projects + task
  projects (archived included when linked); effective workspaces = explicit directories → named workspace
  paths → effective project paths (dedup). `import.go` accepts `projects`, `workspace_names` and the legacy
  `project` in the header (unknown names dropped).
- **TUI `/settings` registry managers** (`internal/interfaces/tui/manage.go`, `menu.go`): "Projects" and
  "Workspaces" items with a `%d active, %d archived` description. Projects: active list, "＋ Add project…"
  (name → `;`-separated folders → description), actions "Edit description…", "Paths…" (add/remove a
  folder), "Rename…", "Archive", "Back"; archived list → "Restore". Workspaces: active list, "＋ Add
  workspace…" (name → path), "Change path…", "Rename…", "Archive", "Back"; archived list → "Restore".
  No delete action in the UI — archive instead; rename updates references.
- **Session commands** (`app.go`, `tui.go`, `suggest.go`): `/project [list | <name> | rm <name> | none]` — a
  fullscreen toggle picker `[x]`/`[ ]` over active and already linked archived projects (selecting toggles
  and reopens; "Detach all", "Close"; the empty hint points to `/settings`), arguments in both modes;
  `/workspace [list | add <name|dir> | rm <name|dir>] | favorite add|rm|list` — named workspaces toggle
  picker + "Add directory…", "Detach all", "Details", "Close"; `list`/details show explicit directories,
  linked names, effective workspaces and favorites; `add`/`rm` take a registry workspace name or a raw
  directory; `favorite` unchanged. `/session project` (no argument → the toggle picker; the session menu's
  "Set project…" opens the same picker) and `/session workspace add|rm <name|dir>` use the same logic; usage
  strings updated.
- **JSONL export** (`menu.go`): the header adds `projects` and `workspace_names` (legacy `project` = first
  and `workspaces` kept).
- **CLI** (`internal/cli/sessions.go`, `cli.go`): `ares sessions attach --project <name>` is repeatable and
  additive (existing links are kept, atomic validation before any change), plus a new repeatable
  `--workspace-name <name>`; `sessions list/show --json` carry `projects` and `workspace_names` (legacy
  `project` kept), text shows joined projects and a `workspace names:` line; `ares projects list/show` mark
  archived ones `(archived)`, `projects remove` refuses in-use projects (archive via the TUI `/settings`).
- **Web** (`internal/interfaces/web/web.go`, `app.js`): `GET /api/sessions/{id}` and the session list return
  `projects`/`workspace_names` (legacy `project`); `?q=` matches every linked project, `?project=` matches
  effective projects; `/api/projects` includes archived ones (`archived: true`); the SPA shows joined
  `s.projects` (fallback `s.project`).
- **Tools** (`internal/tools/builtin/projects.go`): `projects_list`/`project_get` mark archived projects
  `(archived)`; `task_set_projects` rejects an archived project for new links while an existing archived
  link stays updatable.
- **Tests**: `internal/storage/projects_manage_test.go`, `internal/storage/workspaces_test.go`,
  `internal/interfaces/tui/projects_workspaces_test.go`, `internal/cli/sessions_test.go`
  (`TestCLISessionsMultiProjectsAndWorkspaceNames`), `internal/tools/builtin/projects_test.go`
  (`TestArchivedProjectsMarkersAndTaskLinks`), web
  `TestSessionsMultipleProjectsAndWorkspaceNamesAPI`, adapted TUI/CLI/web/tools tests.
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/sessions.md`, `docs/en|ru/cli-rpc.md`, `docs/en|ru/web.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-25 — Мультимодальные изображения в сообщениях пользователя
## 2026-12-25 — Multimodal images in user messages

### Русский
- **Изображения в сообщениях пользователя** (`internal/llm/images.go`, `types.go`, `client.go`): `Image{
  MediaType, Data }` (base64 без префикса `data:`), лимиты `MaxImageBytes = 5 МиБ` (decoded) и
  `MaxImagesPerMessage = 4`, типы `image/png|jpeg|gif|webp`; `DetectImageMediaType` (сниффинг + магические
  сигнатуры), `ImageFromBytes`/`ImageFromFile`, `ValidateImages`; `Message.Images` (`images` в JSON/JSONL).
  Запросы: OpenAI-совместимый user-месседж с изображениями — `content` массивом (`text`-часть только при
  непустом тексте + `image_url` с `data:<media_type>;base64,<data>`), Anthropic — блоки `image` (base64
  source) + `text`; сообщения без изображений — прежняя строка.
- **Поток через агента** (`internal/agent/loop.go`, `system.go`): `RunAgentOptions.Images` /
  `RunOptions.Images` прикрепляются только к первому user-сообщению хода; сообщения очереди
  steering/follow-up остаются текстовыми; работает и для эфемерного `--no-session`.
- **CLI** (`internal/cli/cli.go`): `ares run --image <path>` (повторяемый, `--image=<path>`), загрузка
  `llm.ImageFromFile` (ошибки `cli.error.imageLoad`, больше 4 — `cli.error.imageTooMany`), usage/help
  обновлены.
- **TUI** (`internal/interfaces/tui/images.go`, `app.go`, `tui.go`): токены `@<path>` с расширением
  png/jpg/jpeg/gif/webp (без учёта регистра; абсолютные пути принимаются) прикрепляют изображение в обоих
  режимах; корни — явный workspace → эффективные workspace сессии → runtime workspace → корень АРЭС
  (`workspaceRoots`, общий с `fileCandidates`); текст сообщения не меняется, не-изображения игнорируются;
  ошибки `tui.image.loadFailed`/`tui.image.tooMany` — error-блок без запуска хода; маркер
  `[image: <имя>]` (`tui.image.block`) только в транскрипте; шаблоны промптов тоже сканируются;
  limitation: сообщения в очереди во время хода изображения не прикрепляют.
- **Веб** (`internal/interfaces/web/web.go`, SPA): `POST /api/sessions/:id/messages` принимает
  `{text, images:[{media_type,data}]}`; лимит тела 32 МиБ только для этого маршрута (`decodeBodyLimit`,
  остальные — 1 МиБ; > лимита → 413 `web.error.tooLarge`); > 4 → 400 `web.error.imageTooMany`, ошибка
  `llm.ValidateImages` → 400 `web.error.imageInvalid`, пустой текст → 400 `web.error.textRequired`
  (сообщение только с изображением отклоняется); изображения уходят в `RunOptions.Images`. SPA: кнопка
  `#attach` + скрытый `#image-input` (png/jpeg/gif/webp, multiple), чипы `#attachments` с удалением (до 4,
  локализованная ошибка), пузырь пользователя показывает `\n[image: <имя>]`, сохранённые сообщения —
  `\n[image]`; прикрепление отключено во время хода.
- **Тесты**: `internal/llm/images_test.go`, `internal/llm/images_request_test.go`,
  `internal/agent/images_test.go`, `internal/storage/images_test.go`, `internal/cli/images_test.go`
  (`TestRunImageFlagSendsImageURL`, `TestRunImageFlagErrors`), `internal/interfaces/tui/images_test.go`
  (`TestFullscreenImageAttachment`, `TestLineModeImageAttachment`, `TestScanImagesResolution`), web
  (`TestMessagesImagesAcceptedAndForwarded`, `TestMessagesImageValidationErrors`,
  `TestMessagesImageBodyAboveDefaultLimitAccepted`, маркеры композера в `TestStaticHealthAndTraversal`).
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en|ru/web.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.
- **Ограничения**: изображения только в сообщениях пользователя из этих точек входа (RPC `prompt` и
  изображения в результатах инструментов пока не поддержаны); текст-подпись обязателен; сообщения в очереди
  во время хода без изображений; сжатие контекста/оценка токенов не учитывают payload изображений;
  `@<path>` матчится только без пробелов/кавычек.
- **Пост-ревью**: лимит строки JSONL поднят до 32 МиБ (`maxLineSize`, 4 × 5 МиБ base64 + JSON; сканеры
  `tree.go`/`import.go`/`usage.go`) — `TestMessagesWithFourLargeImagesRoundTrip` (4 × 5 МиБ через
  `AddMessage`/`GetMessages`, `GetEntries`, проекцию compaction и импорт JSONL); `GET /api/sessions/:id`
  отдаёт сообщения через `messagesForAPI` — только `media_type` изображений, base64 `data` опускается
  (`omitempty`), полные данные остаются в хранилище и истории LLM; `ValidateImages` дополнительно сниффит
  decoded-байты и требует точного совпадения с `media_type` (нули под видом PNG, JPEG под видом PNG
  отклоняются → 400 `web.error.imageInvalid`); SPA: ошибки `imageBadType`/`imageReadFailed`/`textRequired`,
  прикреплённые изображения возвращаются в композер при неудачной отправке и очищаются при
  переключении/создании сессии; TUI: полноэкранный `submit()` сканирует изображения до `PushHistory`/
  очистки редактора (при ошибке текст и история сохраняются — `TestSubmitPreservesInputOnImageError`),
  построчный режим печатает маркеры `[image: …]` только после успешных `PrepareRun`/`NewAgentSystem` и
  маскирует ошибку загрузки (`MaskURLs`/`Redact`); тесты web: `TestMessagesImageBodyTooLarge` (33 МиБ →
  413), `TestGetSessionHidesImageData`, `TestMessagesLargeImagesRoundTripThroughGetSession`,
  `TestRequestBodyTooLarge` (1 МиБ для остальных маршрутов).

### English
- **Images in user messages** (`internal/llm/images.go`, `types.go`, `client.go`): `Image{MediaType,
  Data}` (base64 without the `data:` prefix), limits `MaxImageBytes = 5 MiB` (decoded) and
  `MaxImagesPerMessage = 4`, types `image/png|jpeg|gif|webp`; `DetectImageMediaType` (sniffing + magic
  signatures), `ImageFromBytes`/`ImageFromFile`, `ValidateImages`; `Message.Images` (`images` in
  JSON/JSONL). Requests: OpenAI-compatible user message with images → `content` parts array (a `text` part
  only when the text is non-empty + `image_url` with `data:<media_type>;base64,<data>`), Anthropic →
  `image` blocks (base64 source) + `text`; messages without images keep the plain string.
- **Agent flow** (`internal/agent/loop.go`, `system.go`): `RunAgentOptions.Images` / `RunOptions.Images`
  attach only to the first user message of the turn; steering/follow-up queued messages stay text-only;
  works for ephemeral `--no-session` runs too.
- **CLI** (`internal/cli/cli.go`): `ares run --image <path>` (repeatable, `--image=<path>`), loading via
  `llm.ImageFromFile` (errors `cli.error.imageLoad`, more than 4 → `cli.error.imageTooMany`), usage/help
  updated.
- **TUI** (`internal/interfaces/tui/images.go`, `app.go`, `tui.go`): `@<path>` tokens with a
  png/jpg/jpeg/gif/webp extension (case-insensitive; absolute paths accepted) attach the image in both
  modes; roots — explicit workspace → session effective workspaces → runtime workspace → ARES root
  (`workspaceRoots`, shared with `fileCandidates`); the message text is unchanged, non-image refs are
  ignored; errors `tui.image.loadFailed`/`tui.image.tooMany` add an error block and start no turn; the
  `[image: <name>]` marker (`tui.image.block`) is display-only; prompt templates are scanned too;
  limitation: queued messages during a running turn do not attach images.
- **Web** (`internal/interfaces/web/web.go`, SPA): `POST /api/sessions/:id/messages` accepts `{text,
  images:[{media_type,data}]}`; body limit 32 MiB for this route only (`decodeBodyLimit`; other routes stay
  1 MiB; over-limit → 413 `web.error.tooLarge`); > 4 → 400 `web.error.imageTooMany`, `llm.ValidateImages`
  error → 400 `web.error.imageInvalid`, empty text → 400 `web.error.textRequired` (image-only rejected);
  images are forwarded as `RunOptions.Images`. SPA: `#attach` button + hidden `#image-input`
  (png/jpeg/gif/webp, multiple), `#attachments` chips with remove (max 4, localized error), the user bubble
  shows `\n[image: <name>]`, stored messages show `\n[image]`; attaching is disabled while a turn runs.
- **Tests**: `internal/llm/images_test.go`, `internal/llm/images_request_test.go`,
  `internal/agent/images_test.go`, `internal/storage/images_test.go`, `internal/cli/images_test.go`
  (`TestRunImageFlagSendsImageURL`, `TestRunImageFlagErrors`), `internal/interfaces/tui/images_test.go`
  (`TestFullscreenImageAttachment`, `TestLineModeImageAttachment`, `TestScanImagesResolution`), web
  (`TestMessagesImagesAcceptedAndForwarded`, `TestMessagesImageValidationErrors`,
  `TestMessagesImageBodyAboveDefaultLimitAccepted`, composer markers in `TestStaticHealthAndTraversal`).
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/cli-rpc.md`, `docs/en|ru/web.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.
- **Limitations**: images only in user messages from these entry points (RPC `prompt` and tool-result
  images are not supported yet); a text caption is required; queued messages during a running turn do not
  attach images; compaction/token estimation ignore image payloads; `@<path>` only matches tokens without
  spaces/quotes.
- **Post-review**: the JSONL line limit is raised to 32 MiB (`maxLineSize`, 4 × 5 MiB base64 + JSON; the
  scanners in `tree.go`/`import.go`/`usage.go`) — `TestMessagesWithFourLargeImagesRoundTrip` (4 × 5 MiB
  through `AddMessage`/`GetMessages`, `GetEntries`, the compaction projection and JSONL import);
  `GET /api/sessions/:id` returns messages through `messagesForAPI` — only image `media_type`, base64 `data`
  is omitted (`omitempty`), the full data stays in storage and the LLM history; `ValidateImages` also
  sniffs the decoded bytes and requires an exact match with `media_type` (zeros as PNG, JPEG as PNG are
  rejected → 400 `web.error.imageInvalid`); SPA: separate errors `imageBadType`/`imageReadFailed`/
  `textRequired`, pending images are restored into the composer on a failed send and cleared on session
  switch/new; TUI: fullscreen `submit()` scans images before `PushHistory`/editor clear (on error the text
  and history are preserved — `TestSubmitPreservesInputOnImageError`), line mode prints the `[image: …]`
  markers only after a successful `PrepareRun`/`NewAgentSystem` and masks the load error
  (`MaskURLs`/`Redact`); web tests: `TestMessagesImageBodyTooLarge` (33 MiB → 413),
  `TestGetSessionHidesImageData`, `TestMessagesLargeImagesRoundTripThroughGetSession`,
  `TestRequestBodyTooLarge` (1 MiB stays for other routes).

---

## 2026-12-25 — TUI: меню сокращено до 11 команд, старые команды перенесены
## 2026-12-25 — TUI: menu minimized to 11 commands, old commands moved

### Русский
- **Видимых встроенных команд — 11** (`internal/interfaces/tui/suggest.go`, `app.go`, `menu.go`, `tui.go`):
  `commandSpecs` теперь содержит `/help`, `/sessions`, `/session`, `/tree`, `/project`, `/workspace`,
  `/knowledge`, `/model`, `/thinking`, `/settings`, `/quit` (алиас `exit`). Остальные функции перенесены в
  подкоманды и пункты меню; поведение сохранено.
- **Таблица переноса**:

  | было | стало |
  |------|-------|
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
  | `/login [provider]` | `/settings` |
  | `/logout` | `/settings` |
  | `/hotkeys` | `/help` |

- **Подсказки перенесённых команд** (`movedCommands`, `movedCommandUsage`, `tui.cmdMoved` =
  `/%s was moved: use %s` / `/%s перенесена: используйте %s`): ввод старого имени в обоих режимах TUI
  печатает локализованную подсказку с новой формой (а не «Unknown command»); все 16 имён зарезервированы в
  `reservedTemplateName`, поэтому шаблон промпта с таким именем не загружается и не перекрывает подсказку.
- **`/sessions`**: новые подкоманды `new` (старый `/new`: в полноэкранном режиме подтверждение при активной
  сессии, очистка транскрипта, свежая активная сессия; в построчном — создаёт и печатает сессию) и
  `import <path>` (старый `/import`; голый `import` печатает `usage: /sessions import <path>`); первая
  строка нефильтрованного пикера — «＋ Новая сессия…» (в отфильтрованном её нет); `/sessions <id>` —
  переключение; подсказки id сессий в попапе аргументов подавляются для пустого ввода, флагов `--…` и
  подкоманд `new`/`import`.
- **`/session`**: без аргумента в полноэкранном режиме — меню управления: «Сведения», «Переименовать…»,
  «Задать проект…», «Добавить workspace…», «Удалить workspace…», «Привязать задачу-трекер…», «Клонировать»,
  «Ответвить…», «Сжать», «Экспортировать», «Копировать последний ответ», «Закрыть»; подкоманды в обоих режимах:
  `details`, `name [title]`, `project <name|none>`, `workspace add|rm <dir>`, `task <source> <ref>
  [title...]|none`, `clone`, `fork` (в полноэкранном — пикер сообщений, в построчном — подсказка о
  полноэкранном TUI), `compact [instructions]`, `export [path]`, `copy`.
- **`/project`** поглощает `/projects` (без аргумента в построчном режиме печатает список проектов и usage,
  в полноэкранном — пикер со строкой отвязки); **`/workspace`** поглощает `/favorite` (`favorite add|rm|list`
  и `favorites` — без активной сессии; info `/workspace` включает избранное); **`/settings`** поглощает
  `/login` (пункт «Подключение провайдера» — мастер) и `/logout` (пункт «Выйти (удалить API-ключ)»,
  `logoutFlow`); **`/help`** поглощает `/hotkeys` (info-диалог команд и раздела клавиш `tui.help.keys`).
  Удалены `cmdProjects`, `cmdLogin`, `cmdHotkeys`; обновлены `tui.help` (11 команд) и тексты usage.
- **Флаги `Immediate`**: `true` у 10 команд, открывающих диалог/меню/info (help, sessions, session, tree,
  project, workspace, knowledge, model, thinking, settings); `quit` — `false` (Enter в попапе только
  подставляет `/quit `, второй Enter выходит).
- **Тесты**: новый `internal/interfaces/tui/menu_minimize_test.go` (`TestFullscreenSessionsNewRowAndNewCommand`,
  `TestLineSessionsNewAndImportUsage`, `TestFullscreenSessionSubcommands`, `TestLineModeSessionSubcommands`,
  `TestLineModeProjectListAndWorkspaceFavorites`, `TestFullscreenWorkspaceFavorites`,
  `TestSettingsMenuContainsLogout`, `TestFullscreenMovedHintRussian`); обновлены
  `instant_commands_test.go` (`TestImmediateCommandFlags`, `TestFullscreenInstantCommandsEnter`,
  `TestFullscreenMovedOldCommandsHint`, `TestFullscreenInstantCommandTab`,
  `TestFullscreenInstantCommandBusyWhileRunning`, `TestFullscreenQuitSuggestionInsertsOnly`),
  `session_management_test.go` (`TestRemovedCommandsReservedTemplateNames`, `TestRemovedCommandsMovedHints`,
  `TestSessionsArgCandidates`) и адаптированные тесты TUI.
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/sessions.md`, `docs/en|ru/cli-rpc.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

### English
- **11 visible built-in commands** (`internal/interfaces/tui/suggest.go`, `app.go`, `menu.go`, `tui.go`):
  `commandSpecs` now holds `/help`, `/sessions`, `/session`, `/tree`, `/project`, `/workspace`,
  `/knowledge`, `/model`, `/thinking`, `/settings`, `/quit` (`exit` alias). Everything else moved into
  subcommands and menu items; behavior is preserved.
- **Mapping**:

  | old | new |
  |-----|-----|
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
  | `/login [provider]` | `/settings` |
  | `/logout` | `/settings` |
  | `/hotkeys` | `/help` |

- **Moved-command hints** (`movedCommands`, `movedCommandUsage`, `tui.cmdMoved` = `/%s was moved: use %s` /
  `/%s перенесена: используйте %s`): typing an old name in either TUI mode prints the localized hint with
  the new form (not "Unknown command"); all 16 names are reserved in `reservedTemplateName`, so a prompt
  template with such a name is not loaded and cannot shadow the hint.
- **`/sessions`**: new subcommands `new` (the old `/new`: fullscreen confirm with an active session,
  transcript cleared, fresh active session; line mode creates and prints it) and `import <path>` (the old
  `/import`; bare `import` prints `usage: /sessions import <path>`); the unfiltered picker's first row is
  `＋ New session…` (a filtered picker has none); `/sessions <id>` switches; argument suggestions are
  suppressed for empty input, `--…` flags and the `new`/`import` subcommands.
- **`/session`**: without an argument in fullscreen — the management menu: Details, Rename…, Set project…,
  Add workspace…, Remove workspace…, Link tracker task…, Clone, Fork…, Compact, Export, Copy last answer,
  Close; subcommands in both modes: `details`, `name [title]`, `project <name|none>`, `workspace add|rm
  <dir>`, `task <source> <ref> [title...]|none`, `clone`, `fork` (fullscreen message picker; line mode
  prints a fullscreen-only hint), `compact [instructions]`, `export [path]`, `copy`.
- **`/project`** absorbs `/projects` (no argument: line prints the project list and usage, fullscreen opens
  a picker with a detach row); **`/workspace`** absorbs `/favorite` (`favorite add|rm|list` and `favorites`,
  no session needed; the `/workspace` info includes favorites); **`/settings`** absorbs `/login` ("Provider
  connection" item — the wizard) and `/logout` ("Log out (delete API key)" item, `logoutFlow`);
  **`/help`** absorbs `/hotkeys` (info dialog with commands and the `tui.help.keys` section). `cmdProjects`,
  `cmdLogin`, `cmdHotkeys` removed; `tui.help` (11 commands) and usage texts updated.
- **`Immediate` flags**: `true` on the 10 dialog/menu/info commands (help, sessions, session, tree,
  project, workspace, knowledge, model, thinking, settings); `quit` is `false` (popup Enter only inserts
  `/quit `, a second Enter exits).
- **Tests**: new `internal/interfaces/tui/menu_minimize_test.go` (`TestFullscreenSessionsNewRowAndNewCommand`,
  `TestLineSessionsNewAndImportUsage`, `TestFullscreenSessionSubcommands`, `TestLineModeSessionSubcommands`,
  `TestLineModeProjectListAndWorkspaceFavorites`, `TestFullscreenWorkspaceFavorites`,
  `TestSettingsMenuContainsLogout`, `TestFullscreenMovedHintRussian`); updated
  `instant_commands_test.go` (`TestImmediateCommandFlags`, `TestFullscreenInstantCommandsEnter`,
  `TestFullscreenMovedOldCommandsHint`, `TestFullscreenInstantCommandTab`,
  `TestFullscreenInstantCommandBusyWhileRunning`, `TestFullscreenQuitSuggestionInsertsOnly`),
  `session_management_test.go` (`TestRemovedCommandsReservedTemplateNames`, `TestRemovedCommandsMovedHints`,
  `TestSessionsArgCandidates`) and adapted TUI tests.
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/sessions.md`, `docs/en|ru/cli-rpc.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md`.

---

## 2026-12-25 — TUI: мгновенное выполнение команд из попапа подсказок
## 2026-12-25 — TUI: instant execution of commands from the suggestion popup

### Русский
- **Мгновенные команды** (`internal/interfaces/tui/suggest.go`, `app.go`): у `CommandSpec` и
  `SuggestItem` появился флаг `Immediate`; Enter на выделенной в попапе команде без обязательного
  аргумента сразу выполняет её через обычный `submit` (редактор очищается, в историю пишется команда без
  хвостового пробела, открывается диалог/меню/info — второй Enter не нужен). `Immediate: true` у команд,
  чей вызов без аргументов — законченное действие диалога/меню/info: `/help`, `/new`, `/sessions`, `/fork`,
  `/tree`, `/knowledge`, `/projects`, `/project`, `/workspace`, `/favorite`, `/settings`, `/model`,
  `/thinking`, `/login`, `/logout`, `/session`, `/name`, `/hotkeys`. Не мгновенные: команды с побочным
  эффектом/выходом `/quit`, `/clone`, `/compact`, `/export`, `/copy` (чтобы случайный короткий префикс
  `/q`, `/cl`, `/e`, `/com` не завершил работу, не клонировал, не экспортировал и не сжал сессию),
  команды с обязательным аргументом `/task`, `/import`, шаблоны промптов (`templateSpecs` —
  `Immediate=false`), а также элементы попапов аргументов и `@file` — для них Enter подставляет `/cmd ` в
  редактор (второй Enter выполняет); Tab всегда только подставляет текст команды (затем Enter выполняет её).
  Enter в попапе выполняет команду без аргументов: необязательные аргументы (`/model gpt-4o`,
  `/thinking high`, `/name <заголовок>`, `/sessions <id>` ...) набираются вручную или после Tab-дополнения
  команды — через Enter в попапе они не применяются. `buildCommandItems` копирует флаг в `SuggestItem`,
  `applySuggestEnter` обрабатывает Enter (Immediate → trimmed `Apply` + `updateSuggest()` + `submit()`;
  иначе → `applySuggest()`). Во время идущего хода немедленная команда показывает статус занятости и
  сохраняет ввод (как набранная встроенная команда).
- **Тесты**: новый `internal/interfaces/tui/instant_commands_test.go` (`TestImmediateCommandFlags` — флаги
  (Immediate только у диалоговых/меню/info; `/quit`/`/clone`/`/compact`/`/export`/`/copy` и
  `/task`/`/import` — нет) и их проброс, аргументы/шаблоны не Immediate; `TestFullscreenInstantCommandsEnter` —
  `/`+Enter → `/help`, полный `/settings`+Enter, `/sett`+Enter → пикер, `/ne`+Enter → подтверждение;
  `TestFullscreenNonImmediateTaskImport` — подстановка и usage-ошибка по второму Enter;
  `TestFullscreenInstantCommandTab` — Tab только подставляет текст; `TestFullscreenInstantCommandBusyWhileRunning`
  — busy-статус во время хода); `TestFullscreenEnterAppliesSuggestion` переработан вокруг `/task`.
- **Документация**: `docs/en|ru/tui.md` (подсказки слеш-команд), `docs/en/architecture.md`,
  `docs/en/testing.md`.
- **Пост-ревью**: `Immediate` сужен до диалоговых/меню/info команд; `/quit`, `/clone`, `/compact`,
  `/export`, `/copy` перенесены в не-мгновенные (защита от случайного короткого префикса); формулировка
  исправлена на «без обязательного аргумента» с пояснением, что необязательные аргументы через Enter в
  попапе не применяются.

### English
- **Instant commands** (`internal/interfaces/tui/suggest.go`, `app.go`): `CommandSpec` and `SuggestItem`
  gained an `Immediate` flag; Enter on a highlighted popup command without a required argument executes it
  right away through the normal `submit` path (editor cleared, history gets the command without a trailing
  space, the dialog/menu/info opens — no second Enter). `Immediate: true` for commands whose call without
  arguments is a finished dialog/menu/info action: `/help`, `/new`, `/sessions`, `/fork`, `/tree`,
  `/knowledge`, `/projects`, `/project`, `/workspace`, `/favorite`, `/settings`, `/model`, `/thinking`,
  `/login`, `/logout`, `/session`, `/name`, `/hotkeys`. Not immediate: side-effect/exit commands `/quit`,
  `/clone`, `/compact`, `/export`, `/copy` (so an accidental short prefix `/q`, `/cl`, `/e`, `/com` cannot
  quit, clone, export or compact), commands with a required argument `/task`, `/import`, prompt templates
  (`templateSpecs` — `Immediate=false`), argument popup items and `@file` items — Enter inserts `/cmd `
  into the editor (a second Enter runs); Tab always only completes the command text (then Enter runs it).
  Popup Enter runs the command with no arguments: optional arguments (`/model gpt-4o`, `/thinking high`,
  `/name <title>`, `/sessions <id>` ...) are typed manually or after Tab-completing the command — they are
  not applied via popup Enter. `buildCommandItems` copies the flag into `SuggestItem`; `applySuggestEnter`
  handles Enter (Immediate → trimmed `Apply` + `updateSuggest()` + `submit()`; otherwise →
  `applySuggest()`). During a running turn an immediate command shows the busy status and keeps the input
  (same as a typed built-in command).
- **Tests**: new `internal/interfaces/tui/instant_commands_test.go` (`TestImmediateCommandFlags` — flags
  (immediate only for dialog/menu/info commands; `/quit`/`/clone`/`/compact`/`/export`/`/copy` and
  `/task`/`/import` are not) and propagation, arguments/templates not immediate; `TestFullscreenInstantCommandsEnter` —
  `/`+Enter → `/help`, full `/settings`+Enter, `/sett`+Enter → picker, `/ne`+Enter → confirm;
  `TestFullscreenNonImmediateTaskImport` — insertion then usage error on the second Enter;
  `TestFullscreenInstantCommandTab` — Tab only inserts text; `TestFullscreenInstantCommandBusyWhileRunning` —
  busy status during a turn); `TestFullscreenEnterAppliesSuggestion` reworked around `/task`.
- **Docs**: `docs/en|ru/tui.md` (slash-command suggestions), `docs/en/architecture.md`,
  `docs/en/testing.md`.
- **Post-review**: `Immediate` narrowed to dialog/menu/info commands; `/quit`, `/clone`, `/compact`,
  `/export`, `/copy` moved to non-immediate (guards against an accidental short prefix); wording fixed to
  "without a required argument" with a note that optional arguments are not applied via popup Enter.

---

## 2026-12-25 — Провайдер OpenCode Go и заголовки LLM-запросов
## 2026-12-25 — OpenCode Go provider and LLM request headers

### Русский
- **Пресет `opencode-go`** (`internal/providers/providers.go`): подписка OpenCode Go — `Name: "OpenCode Go"`,
  API `openai`, base URL `https://opencode.ai/inference/go/openai/v1`, модель по умолчанию `kimi-k3`,
  `NeedsKey: true`, `KeyHint: "https://opencode.ai/console"`, `KeyEnv: "OPENCODE_API_KEY"`, статичный снимок
  из 12 Go-моделей (kimi-k3 первой, затем kimi-k3.1-pro, kimi-k3.2-flash, glm-5.4, glm-5.3,
  deepseek-v4.1-flash, deepseek-v4-pro, claude-haiku-5-5, gpt-6-luna, minimax-m4, qwen3.8-max,
  muse-ember-1.1). Порядок пресетов: после `xai`, перед `ollama`.
- **`KeyEnv` и `models.json` `keyEnv`**: у `Provider` появилось поле `KeyEnv`, у записей `models.json` —
  необязательное поле `keyEnv` (те же правила слияния, что у встроенных полей); это метаданные — `Load` не
  подставляет env-ключ в `Provider.APIKey` (там только явный `apiKey` из `models.json`, интерполированный
  при загрузке; явный ключ важнее). Ключ разрешается в рантайме: `app.New` и `PersistSettings` вызывают
  `applyKeyEnv` — если `Config.APIKey` пуст, а у провайдера, сопоставленного через
  `providers.MatchIn(providers.Load(settingsDir), cfg.Provider, cfg.BaseURL)`, задан `KeyEnv` и переменная
  окружения непуста, ключ используется для запросов (все интерфейсы) без записи в `ares.db`/env; выбор
  `opencode-go` в `/model`/`/login` с пустым вводом ключа не сохраняет `OPENCODE_API_KEY` в `AI_API_KEY`;
  ротация переменной действует со следующего запуска/перезагрузки; `has_key` в веб-`GET /api/settings`
  истинен при явном `apiKey` или непустой env-переменной `keyEnv`.
- **Заголовки LLM-запросов** (`internal/llm/client.go`): `Client.UserAgent` (переопределение для тестов) и
  `defaultUserAgent()` = `ares/<версия>` из `buildinfo.Version` без ведущей `v`/`V` (пусто → `ares/dev`);
  `WithSessionID`/`SessionIDFromContext`; `doPost` (общий для OpenAI и Anthropic, sync и stream) всегда
  ставит `User-Agent` после заголовков провайдера и выставляет `x-opencode-session` из контекста, если он
  ещё не задан (требование OpenCode Go для маршрутизации/кэша промптов).
- **Привязка сессии к запросам** (`internal/agent/session_header.go`, `system.go`, `compaction.go`,
  `branch.go`): `sessionHeaderID` = `ses_<sessionID>` (пустой id → случайный `ses_<32 hex>`);
  `withLLMSession`; `Run` оборачивает контекст один раз после создания/выбора сессии (покрывает `RunAgent`,
  авто-сжатие, восстановление переполнения и эфемерные прогоны `--no-session` — один случайный
  `ses_...` на прогон); субагент в своём `Run` получает собственный `ses_<childID>`; `CompactSession` и
  `SwitchBranch` (сводка ветки) также привязывают id сессии.
- **i18n/справка и `.env.example`**: закомментированная `OPENCODE_API_KEY=` с пояснением.
- **Тесты**: `internal/providers/providers_test.go` (`TestOpenCodeGoPreset`,
  `TestPresetsOrderedUniqueAndComplete`), `internal/providers/load_test.go` (`TestLoadDoesNotResolveKeyEnv`
  — `Load` не подставляет env-ключ в `APIKey`, `KeyEnv` остаётся метаданными, `TestLoadKeyEnvMergeAndExplicitAPIKey`
  — слияние `keyEnv` и приоритет явного `apiKey`, `TestLoadCustomProviderKeyEnv`, `TestLoadReturnsFreshCopy`),
  `internal/app/keyenv_test.go` (`TestKeyEnvResolvesOpenCodeGo`, `TestKeyEnvExplicitAIAPIKeyWins`,
  `TestKeyEnvProviderMismatchLeavesKeyEmpty`, `TestKeyEnvModelsJSONCustomProvider`,
  `TestKeyEnvSurvivesPersistSettings`), web `TestSettingsKeyEnvHasKey`, TUI
  `TestOpenCodeGoKeyEnvNotPersistedToDB`; `internal/llm/headers_test.go` (`TestDefaultUserAgent`,
  `TestWithSessionIDContext`, `TestUserAgentAndSessionHeaderAllRequests`,
  `TestUserAgentOverridesAndDevDefault`, `TestSessionHeaderExplicitNotOverwritten`,
  `TestAnthropicStreamHeaders`), `internal/agent/session_header_test.go` (`TestLLMSessionHeaderNormalSession`,
  `TestLLMSessionHeaderEphemeralRunStable`, `TestLLMSessionHeaderEphemeralRunsDiffer`,
  `TestLLMSessionHeaderAutoCompactionInRun`, `TestLLMSessionHeaderDelegateChild`,
  `TestLLMSessionHeaderCompaction`, `TestLLMSessionHeaderBranchSummary`).
- **Документация**: `docs/en|ru/config.md` (пресет, раздел «OpenCode Go», `keyEnv`, `OPENCODE_API_KEY`),
  `docs/en|ru/tui.md` (таблица пресетов/`/login`), `docs/en/architecture.md`, `docs/en/agent.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`, `.env.example`.

### English
- **`opencode-go` preset** (`internal/providers/providers.go`): OpenCode Go subscription — `Name: "OpenCode
  Go"`, API `openai`, base URL `https://opencode.ai/inference/go/openai/v1`, default model `kimi-k3`,
  `NeedsKey: true`, `KeyHint: "https://opencode.ai/console"`, `KeyEnv: "OPENCODE_API_KEY"`, a static
  12-model Go snapshot (kimi-k3 first, then kimi-k3.1-pro, kimi-k3.2-flash, glm-5.4, glm-5.3,
  deepseek-v4.1-flash, deepseek-v4-pro, claude-haiku-5-5, gpt-6-luna, minimax-m4, qwen3.8-max,
  muse-ember-1.1). Preset order: after `xai`, before `ollama`.
- **`KeyEnv` and `models.json` `keyEnv`**: `Provider` gained `KeyEnv` and `models.json` entries gained an
  optional `keyEnv` field (same merge rules as built-in fields); these are metadata — `Load` does not copy
  the env key into `Provider.APIKey` (only an explicit `models.json` `apiKey`, interpolated at load; an
  explicit key wins). The key is resolved at runtime: `app.New` and `PersistSettings` call `applyKeyEnv` —
  if `Config.APIKey` is empty and the provider matched via
  `providers.MatchIn(providers.Load(settingsDir), cfg.Provider, cfg.BaseURL)` has `KeyEnv` set and that env
  var is non-empty, the key is used for requests (all interfaces) without writing it into `ares.db`/env;
  selecting `opencode-go` in `/model`/`/login` with an empty key input does not persist `OPENCODE_API_KEY`
  into `AI_API_KEY`; rotating the env var takes effect on the next start/reload; web `GET /api/settings`
  `has_key` is true for an explicit `apiKey` OR a non-empty `keyEnv` env var.
- **LLM request headers** (`internal/llm/client.go`): `Client.UserAgent` (test override) and
  `defaultUserAgent()` = `ares/<version>` from `buildinfo.Version` with leading `v`/`V` stripped (empty →
  `ares/dev`); `WithSessionID`/`SessionIDFromContext`; `doPost` (shared by OpenAI and Anthropic, sync and
  streaming) always sets `User-Agent` after provider headers and sets `x-opencode-session` from the context
  unless already present (OpenCode Go requirement for routing/prompt caching).
- **Session binding** (`internal/agent/session_header.go`, `system.go`, `compaction.go`, `branch.go`):
  `sessionHeaderID` = `ses_<sessionID>` (empty id → random `ses_<32 hex>`); `withLLMSession`; `Run` wraps the
  context once after resolving/creating the session (covers `RunAgent`, auto-compaction, overflow recovery
  and ephemeral `--no-session` runs — one random `ses_...` per run); a subagent `Run` gets its own
  `ses_<childID>`; `CompactSession` and `SwitchBranch` summaries also bind the session id.
- **i18n/help and `.env.example`**: commented `OPENCODE_API_KEY=` with a note.
- **Tests**: `internal/providers/providers_test.go` (`TestOpenCodeGoPreset`,
  `TestPresetsOrderedUniqueAndComplete`), `internal/providers/load_test.go` (`TestLoadDoesNotResolveKeyEnv`
  — `Load` does not copy the env key into `APIKey`, `KeyEnv` stays metadata,
  `TestLoadKeyEnvMergeAndExplicitAPIKey` — `keyEnv` merge and explicit `apiKey` precedence,
  `TestLoadCustomProviderKeyEnv`, `TestLoadReturnsFreshCopy`), `internal/app/keyenv_test.go`
  (`TestKeyEnvResolvesOpenCodeGo`, `TestKeyEnvExplicitAIAPIKeyWins`,
  `TestKeyEnvProviderMismatchLeavesKeyEmpty`, `TestKeyEnvModelsJSONCustomProvider`,
  `TestKeyEnvSurvivesPersistSettings`), web `TestSettingsKeyEnvHasKey`, TUI
  `TestOpenCodeGoKeyEnvNotPersistedToDB`; `internal/llm/headers_test.go` (`TestDefaultUserAgent`,
  `TestWithSessionIDContext`, `TestUserAgentAndSessionHeaderAllRequests`,
  `TestUserAgentOverridesAndDevDefault`, `TestSessionHeaderExplicitNotOverwritten`,
  `TestAnthropicStreamHeaders`), `internal/agent/session_header_test.go` (`TestLLMSessionHeaderNormalSession`,
  `TestLLMSessionHeaderEphemeralRunStable`, `TestLLMSessionHeaderEphemeralRunsDiffer`,
  `TestLLMSessionHeaderAutoCompactionInRun`, `TestLLMSessionHeaderDelegateChild`,
  `TestLLMSessionHeaderCompaction`, `TestLLMSessionHeaderBranchSummary`).
- **Docs**: `docs/en|ru/config.md` (preset, "OpenCode Go" section, `keyEnv`, `OPENCODE_API_KEY`),
  `docs/en|ru/tui.md` (presets/`/login` table), `docs/en/architecture.md`, `docs/en/agent.md`,
  `docs/en/testing.md`, `readme.md`, `AGENTS.md`, `.env.example`.

---

## 2026-12-25 — TUI: объединение команд сессий (`/sessions`, `/session`)
## 2026-12-25 — TUI: session command consolidation (`/sessions`, `/session`)

### Русский
- **`/sessions` поглощает `/use` и `/resume`** (`internal/interfaces/tui/suggest.go`, `app.go`): в реестре
  команд осталось 25 встроенных (записи `use` и `resume` удалены, `/sessions` и `/session` получили
  обновлённые usage/описания). `/sessions [--workspace <dir>] [--project <имя>] [--task <запрос>]` — список
  и поиск сессий: в полноэкранном режиме пикер (фильтр fuzzy по id/названию/описанию) → меню действий
  «Открыть сессию» / «Переименовать…» / «Удалить» / «Отмена» (`openSessionActions`; удаление спрашивает
  подтверждение с выбором по умолчанию «Нет» и каскадно удаляет субагент-сессии, после удаления текущая
  сессия перепроверяется); в построчном — печать списка с фильтрами. Голый аргумент (не `--`)
  `/sessions <id>` сразу переключает на сессию основной роли (`useSession`: проверка роли, перезагрузка
  транскрипта, `tui.sessionLoaded`). Старые `/use` и `/resume` в обоих режимах печатают локализованную
  подсказку `tui.cmdMergedSessions` («/use и /resume объединены в /sessions (используйте /sessions или
  /sessions <id>)») и ничего не меняют. Флаг `--resume` открывает пикер `/sessions` при старте (в
  построчном — список и подсказка до создания стартовой сессии). Подсказки аргумента `/sessions <id>`
  показывают только сессии основной роли (`id — название` + описание роль/обновлено/связи).
- **`/session` получил управление сессией** (`internal/interfaces/tui/menu.go`, `app.go`): без аргумента в
  полноэкранном режиме — меню «Управление сессией»: «Сведения», «Переименовать…», «Задать проект…»,
  «Добавить workspace…», «Удалить workspace…», «Закрыть» (`openSessionActionsMenu`/`runSessionAction`;
  «Сведения» — info-диалог `FormatSessionDetails`; «Удалить workspace…» при отсутствии явных workspaces
  сообщает `tui.session.noWorkspaces`); в построчном — сведения и подсказка usage. Подкоманды работают в
  обоих режимах: `/session project <имя|none>` (привязка/отвязка проекта) и `/session workspace add <dir>` /
  `/session workspace rm <dir>` (привязка/отвязка каталога).
- **Общие помощники и удалённый код**: `applyProjectArg`, `addSessionWorkspace`, `removeSessionWorkspace`
  (используются `/project`, `/workspace`, `/session` и меню `/session`), `renameCurrentSession` (для `/name`
  и действия «Переименовать…»); удалены `cmdResume`/`onResumePicked`/`cmdSelectSession`; `/project`,
  `/workspace` и `/name` по-прежнему доступны.
- **i18n/справка**: `tui.cmdMergedSessions`, `tui.session.usage`,
  `tui.dlg.session.actions.title`, `tui.session.action.*`, `tui.session.addWs.*`, `tui.session.rmWs.title`,
  `tui.session.noWorkspaces`, обновлены `tui.help`, `tui.sessions.usage` и `tui.resume.lineHint` (указывает
  на `/sessions`).
- **Тесты**: новый `internal/interfaces/tui/session_management_test.go` (`TestFullscreenSessionManagement`,
  `TestLineModeSessionManagement`, `TestLineModeSessionsSwitch`, `TestOldCommandsMergedHint`,
  `TestSessionsArgCandidates`, `TestFullscreenSessionsRenameDeleteE2E`); адаптированы
  `TestAllBuiltinCommandsImplemented` (25 команд, `/use` и `/resume` дают подсказку), существующие тесты
  пикера/фильтров/ссылок/`resume_flag_test.go`/`session_lifecycle_test.go` переведены на `/sessions`.
- **Документация**: `docs/en|ru/tui.md`, `docs/en|ru/sessions.md`, `docs/en|ru/cli-rpc.md` (`--resume`),
  `docs/en|ru/evolution.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `docs/README.md`, `readme.md`,
  `AGENTS.md`.
- **Пост-ревью**: `--resume` — выбор строки открывает меню действий, стартовая сессия создаётся только если
  не выбрано «Открыть сессию» (после отмены пикера или меню действий создаётся свежая активная сессия);
  пустой аргумент `/sessions`/`/knowledge` не показывает попап подсказок (подсказки появляются после
  непустого префикса, поэтому `/sessions ` + Enter открывает пикер); на `/sessions` id сессии — только
  одиночный голый токен без `--`, многословный аргумент без `--` разбирается как фильтр (невалидный
  синтаксис — ошибка разбора фильтра); неполные `/session workspace add|rm` без каталога печатают
  `tui.session.usage` в обоих режимах; имена шаблонов `use`/`resume` снова зарезервированы (подсказка об
  объединении показывается всегда); удалены неиспользуемые i18n-ключи.

### English
- **`/sessions` absorbs `/use` and `/resume`** (`internal/interfaces/tui/suggest.go`, `app.go`): the
  command registry now has 25 built-ins (the `use` and `resume` entries are removed; `/sessions` and
  `/session` got updated usage/descriptions). `/sessions [--workspace <dir>] [--project <name>]
  [--task <query>]` — session list/search: in fullscreen mode a picker (fuzzy filter over id/title/
  description) → action menu Use session / Rename… / Delete / Cancel (`openSessionActions`; Delete asks
  confirmation with default No and cascades subagent sessions, the current session is re-checked after a
  delete); in line mode it prints the list with filters. A bare argument (not `--`) `/sessions <id>`
  switches directly to that primary-role session (`useSession`: role check, transcript reload,
  `tui.sessionLoaded`). The old `/use` and `/resume` in both modes print the localized
  `tui.cmdMergedSessions` hint ("/use and /resume were merged into /sessions (use /sessions or /sessions
  <id>)") and change nothing. The `--resume` flag opens the `/sessions` picker at startup (line mode: the
  list and hint before the startup session is created). `/sessions <id>` argument suggestions show
  primary-role sessions only (`id — title` + role/updated/links description).
- **`/session` gained session management** (`internal/interfaces/tui/menu.go`, `app.go`): without an
  argument in fullscreen mode — the "Session management" menu: Details, Rename…, Set project…, Add
  workspace…, Remove workspace…, Close (`openSessionActionsMenu`/`runSessionAction`; Details opens the
  `FormatSessionDetails` info dialog; Remove workspace… reports `tui.session.noWorkspaces` when there are
  no explicit workspaces); in line mode — details and the usage hint. Subcommands work in both modes:
  `/session project <name|none>` (attach/detach the project) and `/session workspace add <dir>` /
  `/session workspace rm <dir>` (attach/detach a directory).
- **Shared helpers and removed code**: `applyProjectArg`, `addSessionWorkspace`, `removeSessionWorkspace`
  (used by `/project`, `/workspace`, `/session` and the `/session` menu), `renameCurrentSession` (for `/name`
  and the Rename action); `cmdResume`/`onResumePicked`/`cmdSelectSession` are removed; `/project`,
  `/workspace` and `/name` remain available.
- **i18n/help**: `tui.cmdMergedSessions`, `tui.session.usage`, `tui.dlg.session.actions.title`,
  `tui.session.action.*`, `tui.session.addWs.*`, `tui.session.rmWs.title`, `tui.session.noWorkspaces`;
  updated `tui.help`, `tui.sessions.usage` and `tui.resume.lineHint` (points to `/sessions`).
- **Tests**: new `internal/interfaces/tui/session_management_test.go` (`TestFullscreenSessionManagement`,
  `TestLineModeSessionManagement`, `TestLineModeSessionsSwitch`, `TestOldCommandsMergedHint`,
  `TestSessionsArgCandidates`, `TestFullscreenSessionsRenameDeleteE2E`); adapted
  `TestAllBuiltinCommandsImplemented` (25 commands, `/use` and `/resume` show the hint); existing picker/
  filter/links tests, `resume_flag_test.go` and `session_lifecycle_test.go` switched to `/sessions`.
- **Docs**: `docs/en|ru/tui.md`, `docs/en|ru/sessions.md`, `docs/en|ru/cli-rpc.md` (`--resume`),
  `docs/en|ru/evolution.md`, `docs/en/architecture.md`, `docs/en/testing.md`, `docs/README.md`, `readme.md`,
  `AGENTS.md`.
- **Post-review**: `--resume` — picking a row opens the actions menu and the startup session is created
  only if "Use session" was not chosen (cancelling the picker or the actions menu creates a fresh active
  session); an empty argument for `/sessions`/`/knowledge` shows no suggestion popup (suggestions appear
  only after a non-empty prefix, so `/sessions ` + Enter opens the picker); on `/sessions` a session id is
  only a single bare non-`--` token, a multi-word argument without `--` is parsed as a filter (invalid
  syntax → filter parse error); incomplete `/session workspace add|rm` without a directory prints
  `tui.session.usage` in both modes; template names `use`/`resume` are reserved again (the merged hint is
  always shown); unused i18n keys removed.

---

## 2026-12-25 — TUI: исправления команд и жизненного цикла сессии
## 2026-12-25 — TUI: command and session lifecycle fixes

### Русский
- **Шапка без двойного «v»** (`internal/interfaces/tui/app.go`): `displayVersion(buildinfo.Version)` —
  trim; пустая версия → `dev`; ведущая цифра → `v` + значение; `v`/`V` уже есть → как есть. Шаблоны шапки
  `ARES %s` / `АРЭС %s` (`tui.fs.header`): релизная сборка показывает `ARES v0.0.0.23`, сборка без
  тега/версии — `ARES dev`.
- **Активная сессия с самого старта TUI** (оба режима): `createActiveSession` создаёт сессию основной роли
  с локализованным названием по умолчанию (`tui.session.defaultTitle`) и привязывает начальный workspace;
  `ensureSession` вызывается в `runFullscreen` при старте (до первой отрисовки) и в `startTurnWith`, в
  построчном режиме сессия создаётся после приветствия/`--resume`/предложения обновления. Поэтому `/name`,
  `/session`, `/clone`, `/tree`, `/project`, `/workspace`, `/task`, `/export`, `/compact`, `/copy` работают
  до первого сообщения. Первое сообщение автосозданной сессии задаёт её название из заголовка первой задачи
  (`autoTitle`), если до этого не было `/name` или явного переключения сессии.
- **`/new` и пустые `/clone`/`/fork`**: `resetSession` очищает транскрипт (`clearTranscript`), создаёт
  свежую активную сессию и печатает `tui.session.newInfo` (в полноэкранном режиме — после подтверждения;
  построчный `/new` создаёт свежую активную сессию и печатает её). Пустые `/clone` и `/fork` дают
  локализованные сообщения `tui.clone.empty` / `tui.fork.empty` («нечего клонировать/ответвить…») без
  сырого текста хранилища.
- **Перезагрузка транскрипта при переключении сессии**: `loadSessionTranscript` перестраивает транскрипт
  полноэкранного TUI из сохранённых сообщений (блоки user/assistant/tool) после `/use`, выбора в
  `/sessions`, `/resume` → «Использовать», `/fork`, `/clone`, `/import`; следующее сообщение уходит в
  выбранную сессию.
- **Подсказки аргументов** (`internal/interfaces/tui/suggest.go`): `ArgItem{Value, Label, Desc}` и
  `UpdateArgs` (обёртки `Update`/`UpdateAt` сохранены); `argCandidates` отдаёт для `/use` сессии
  `id — название` с описанием (роль · обновлено · связи), для `/knowledge` — заметки `id — название` с
  тегами/датой. Попап фильтрует по значению и метке, подставляет `/команда значение ` с хвостовым
  пробелом и скрывается при точном совпадении набранного аргумента с кандидатом (trim, без учёта регистра),
  так что Enter выполняет команду.
- **Аудит команд**: все 27 встроенных команд реализованы и обрабатываются в обоих режимах (без заглушек и
  «неизвестная команда») — проверено тестом `TestAllBuiltinCommandsImplemented`.
- **Тесты**: новый `internal/interfaces/tui/session_lifecycle_test.go` (`TestDisplayVersionAndHeader`,
  `TestFullscreenHeaderVersionE2E`, `TestFullscreenStartupActiveSession`, `TestCloneForkEmptyLocalized`,
  `TestFullscreenAutoTitleAndExplicitName`, `TestFullscreenNewCreatesActiveSession`,
  `TestFSResetSessionClearsTranscript`, `TestSuggestArgItems`, `TestFullscreenUsePopupAndTranscriptReload`,
  `TestTranscriptReloadOnUseCloneImport`, `TestFullscreenUseSuggestionAccept`,
  `TestLineModeSessionLifecycle`, `TestLineModeAutoTitleFirstMessage`,
  `TestLineModeEmptyCloneLocalizedRussian`, `TestAllBuiltinCommandsImplemented`).
- **Документация**: `docs/en|ru/tui.md` (формат версии в шапке, жизненный цикл сессии, подсказки
  `/use`/`/knowledge`), `docs/en/architecture.md`, `docs/en/testing.md`.
- **Пост-ревью**: проверка пустых `/clone`/`/fork` считает только записи-сообщения — метаданные
  `/name`/`/model`/`/thinking` в пустой сессии не считаются (по-прежнему «нечего клонировать/ответвить»);
  при `--resume` стартовая сессия создаётся отложенно: в полноэкранном режиме только после закрытия пикера
  без выбранной сессии (выбор существующей не создаёт лишнюю «Новую сессию», отмена пикера создаёт свежую
  активную сессию), в построчном список `--resume` печатается до создания новой активной сессии, а сразу
  после создания выводится строка созданной сессии (`session: <id> - <title>`, `tui.session.startLine`);
  `/name` снимает `autoTitle` в обоих режимах (`menu.go` и
  `tui.go`); описание заметки в подсказке `/knowledge` собирается из непустых частей и не начинается с
  разделителя при отсутствии тегов; в документации `new session: <id> — <title>` / «новая сессия: <id> —
  <название>» приведено к em dash.

### English
- **Header without a double `v`** (`internal/interfaces/tui/app.go`): `displayVersion(buildinfo.Version)` —
  trimmed; empty → `dev`; a leading digit → `v` + value; an existing `v`/`V` → as-is. Header templates
  `ARES %s` / `АРЭС %s` (`tui.fs.header`): a release build shows `ARES v0.0.0.23`, an untagged build
  `ARES dev`.
- **Active session from TUI start** (both modes): `createActiveSession` creates a primary-role session with
  the localized default title (`tui.session.defaultTitle`) and links the initial workspace;
  `ensureSession` is called by `runFullscreen` at startup (before the first draw) and by `startTurnWith`; in
  line mode the session is created after the welcome/`--resume`/update offer. So `/name`, `/session`,
  `/clone`, `/tree`, `/project`, `/workspace`, `/task`, `/export`, `/compact`, `/copy` work before the first
  message. The first message auto-titles the auto-created session from the first task title (`autoTitle`)
  unless `/name` or an explicit session switch happened first.
- **`/new` and empty `/clone`/`/fork`**: `resetSession` clears the transcript (`clearTranscript`), creates a
  fresh active session and prints `tui.session.newInfo` (fullscreen after confirmation; line-mode `/new`
  creates a fresh active session and prints it). Empty `/clone` and `/fork` show localized
  `tui.clone.empty` / `tui.fork.empty` ("nothing to clone/fork…") messages with no raw storage error.
- **Transcript reload on session switch**: `loadSessionTranscript` rebuilds the fullscreen transcript from
  stored messages (user/assistant/tool blocks) after `/use`, the `/sessions` picker, `/resume` → Use
  session, `/fork`, `/clone`, `/import`; the next message goes to the selected session.
- **Argument suggestions** (`internal/interfaces/tui/suggest.go`): `ArgItem{Value, Label, Desc}` and
  `UpdateArgs` (`Update`/`UpdateAt` wrappers kept); `argCandidates` returns primary sessions as
  `id — title` with description (role · updated · links) for `/use` and notes as `id — title` with
  tags/updated for `/knowledge`. The argument popup filters over value and label, applies
  `/cmd value ` with a trailing space, and hides when the typed argument exactly matches a candidate
  (trimmed, case-insensitive) so Enter executes the command.
- **Command audit**: all 27 built-in commands are implemented and handled in both modes (no stubs, no
  "unknown command") — verified by `TestAllBuiltinCommandsImplemented`.
- **Tests**: new `internal/interfaces/tui/session_lifecycle_test.go` (`TestDisplayVersionAndHeader`,
  `TestFullscreenHeaderVersionE2E`, `TestFullscreenStartupActiveSession`, `TestCloneForkEmptyLocalized`,
  `TestFullscreenAutoTitleAndExplicitName`, `TestFullscreenNewCreatesActiveSession`,
  `TestFSResetSessionClearsTranscript`, `TestSuggestArgItems`, `TestFullscreenUsePopupAndTranscriptReload`,
  `TestTranscriptReloadOnUseCloneImport`, `TestFullscreenUseSuggestionAccept`,
  `TestLineModeSessionLifecycle`, `TestLineModeAutoTitleFirstMessage`,
  `TestLineModeEmptyCloneLocalizedRussian`, `TestAllBuiltinCommandsImplemented`).
- **Docs**: `docs/en|ru/tui.md` (header version format, session lifecycle, `/use`/`/knowledge`
  suggestions), `docs/en/architecture.md`, `docs/en/testing.md`.
- **Post-review**: the empty `/clone`/`/fork` check counts MESSAGE entries only — `/name`/`/model`/`/thinking`
  metadata entries on an otherwise empty session do not count (still "nothing to clone/fork yet"); with
  `--resume` the startup session is deferred: in fullscreen it is created only after the resume picker closes
  without a chosen session (choosing an existing session creates no extra "New session"; cancelling the
  picker creates a fresh active session), in line mode the `--resume` session list is printed before a new
  active session is created and the created session is printed right after it (`session: <id> - <title>`,
  `tui.session.startLine`); `/name` clears `autoTitle` in both
  modes (`menu.go` and `tui.go`); the `/knowledge` suggestion description joins non-empty parts and has no
  leading separator when a note has no tags; docs use the em dash in `new session: <id> — <title>`.

---

## 2026-12-25 — Исправлен Numpad Enter (kitty CSI u)
## 2026-12-25 — Numpad Enter fix (kitty CSI u)

### Русский
- **Исправление**: Numpad Enter (и другие функциональные клавиши цифровой клавиатуры) в kitty keyboard
  protocol (`CSI 57414u`) отправлял private-use руну-«тофу» вместо Enter, потому что коды функциональных
  клавиш kitty (`57414` и др.) трактовались как обычные Unicode-руны.
- **`keyFromCode`** (`internal/term/keys.go`): коды kitty `CSI u` и xterm modifyOtherKeys теперь
  сопоставляются явно — `KP_ENTER` `57414` (и `13`) → Enter с сохранением модификаторов (Ctrl+Enter на
  цифровой клавиатуре переключает queue/steer); навигация цифровой клавиатуры
  `57417`–`57424`/`57426` → Left/Right/Up/Down/PgUp/PgDn/Home/End/Delete (`57425` KP_INSERT и `57427`
  KP_BEGIN → `KeyOther`); цифры/операторы `57399`–`57416` → руны `0`–`9`, `.`, `/`, `*`, `-`, `+`, `=`,
  `,`; lock/F1–F35/media/modifier и любые неизвестные коды Private Use Area (`0xE000`–`0xF8FF`,
  57344–63743) → `KeyOther` (никогда не выводятся как PUA-руна); также `code <= 0`, управляющие коды < 32 и
  невалидные руны → `KeyOther`.
- **Тесты**: `internal/term/keys_test.go` (`TestDecoderKeys`: numpad Enter plain/Ctrl/Shift и
  modifyOtherKeys `27;1;57414~`, KP-цифры/операторы/навигация, KP_INSERT, caps lock, неизвестный PUA →
  `KeyOther`), `internal/interfaces/tui/numpad_test.go` (`TestFullscreenNumpadEnter`: KP_ENTER `CSI 57414u`
  в пустом редакторе ничего не отправляет, после ввода `hello` — отправляет как Enter, PUA-руны U+E046 в
  выводе нет).
- **Документация**: `docs/en/architecture.md` (маппинг `keyFromCode` в секции `internal/term`),
  `docs/en|ru/tui.md` (Numpad Enter и навигация работают как основные клавиши; numpad Ctrl+Enter
  переключает queue/steer), `docs/en/testing.md`.

### English
- **Fix**: Numpad Enter (and other keypad functional keys) in the kitty keyboard protocol (`CSI 57414u`)
  emitted a Private Use Area "tofu" rune instead of Enter, because kitty functional key codes (`57414` etc.)
  were treated as plain Unicode runes.
- **`keyFromCode`** (`internal/term/keys.go`): kitty `CSI u` and xterm modifyOtherKeys codes are now mapped
  explicitly — `KP_ENTER` `57414` (and `13`) → Enter with modifiers preserved (numpad Ctrl+Enter toggles
  queue/steer); KP navigation `57417`–`57424`/`57426` → Left/Right/Up/Down/PgUp/PgDn/Home/End/Delete
  (`57425` KP_INSERT and `57427` KP_BEGIN → `KeyOther`); KP digits/operators `57399`–`57416` → runes `0`–`9`,
  `.`, `/`, `*`, `-`, `+`, `=`, `,`; lock/F1–F35/media/modifier codes and any unknown Private Use Area code
  (`0xE000`–`0xF8FF`, 57344–63743) → `KeyOther` (never emitted as a PUA rune); `code <= 0`, control codes
  < 32 and invalid runes also → `KeyOther`.
- **Tests**: `internal/term/keys_test.go` (`TestDecoderKeys`: numpad Enter plain/Ctrl/Shift and
  modifyOtherKeys `27;1;57414~`, KP digits/operators/navigation, KP_INSERT, caps lock, unknown PUA →
  `KeyOther`), `internal/interfaces/tui/numpad_test.go` (`TestFullscreenNumpadEnter`: KP_ENTER `CSI 57414u`
  sends nothing in an empty editor, sends like Enter after typing `hello`, no U+E046 PUA rune in the
  output).
- **Docs**: `docs/en/architecture.md` (`keyFromCode` mapping in the `internal/term` section),
  `docs/en|ru/tui.md` (Numpad Enter and navigation work like main-keyboard keys; numpad Ctrl+Enter toggles
  queue/steer), `docs/en/testing.md`.

---

## 2026-12-25 — Обновление бинарника из GitHub-релизов
## 2026-12-25 — Binary self-update from GitHub releases

### Русский
- **Пакет `internal/updater`** (`updater.go`, `version.go`, `cache.go`): обновление бинарника из публичных
  GitHub-релизов (отдельно от git-эволюции `self_*`).
  - `ParseVersion` (необязательный `v`/`V`, 2–4 числовых компонента, дополнение нулями), `IsNewer`
    (числовое сравнение, `v0.0.0.9` < `v0.0.0.10`; пустая/`dev`/неразобранная версия → false),
    `AssetName` — `ares-<tag>-<goos>-<goarch>[.exe]` (для windows — `.exe`).
  - `CheckEnabled`: `ARES_UPDATE_CHECK` = `0`/`false`/`off`/`no` (без учёта регистра и пробелов) отключает
    проверку, по умолчанию включена. `CurrentRepoAndVersion`: `buildinfo.Version`, репозиторий —
    `buildinfo.Repository`, иначе `buildinfo.Resolve`. `LatestRelease`: `GET
    <apiBase>/repos/<repo>/releases/latest` (User-Agent `ares`, тело до 4 МиБ); базовый адрес API —
    опция → `ARES_UPDATE_API_URL` → `https://api.github.com`.
  - `CheckNow` — сетевая проверка без чтения кэша: предлагается только численно более новый релиз, у
    которого есть подходящий ассет платформы и `checksums.txt`; сохраняет кэш (в т.ч. факт «актуально»).
    `CheckStartup` — свежий кэш того же репозитория (TTL 12 ч) используется без сети; при
    `skipped_tag == latest_tag` или не-новее — предложения нет; отсутствующий/просроченный/чужой/битый кэш →
    `CheckNow`. `MarkSkipped` запоминает `skipped_tag`. `DownloadAndVerify`: `checksums.txt` (лимит 1 МиБ,
    строка `<hex>  <имя>`, допускает лишние пробелы/CRLF/`*`), ассет (лимит 256 МиБ), sha256 обязателен.
    `ReplaceFile`/`ReplaceExecutable`: временный `.ares-update-*` в каталоге exe (0755), симлинки
    разрешаются; Unix — атомарный rename, Windows — старый exe в `<exe>.old-<pid>`, затем новый файл
    (откат при ошибке); `CleanupOldBackups` best-effort удаляет устаревшие `<exe>.old-*` (кроме текущего pid)
    и временные `.ares-update-*`.
  - Кэш `<каталог настроек>/update-check.json` (0600, атомарно): `checked_at`, `repo`, `latest_tag`,
    `asset_name`, `asset_url`, `checksums_url`, `size`, `skipped_tag`.
- **Стартовое предложение в TUI** (`internal/interfaces/tui/update_prompt.go`, `app.go`, `tui.go`):
  полноэкранный режим — проверка до входа в alt-screen; перед первой отрисовкой диалог подтверждения
  (`tui.update.title`/`tui.update.available`, безопасный выбор по умолчанию Нет): Нет → `MarkSkipped` +
  статус `tui.update.declined`; Да → асинхронная установка (статус `tui.update.downloading`, ввод
  заблокирован, таймаут 5 мин, Esc/Ctrl+C отменяет), результат — блок `tui.update.done` или
  `tui.update.failed`; нужен перезапуск. Построчный режим: на терминале запрос `y/N` (`y`/`yes`/`д`/`да`),
  синхронная установка; при не-терминальном stdin — однострочное уведомление `tui.update.notice` без чтения
  ввода. `Options.UpdateReplace` — хук для тестов. Проверка пропускается при `ARES_UPDATE_CHECK` off,
  dev/неразобранной версии, отсутствии репозитория; сетевые ошибки игнорируются молча.
- **CLI `ares update [--check] [--yes]`** (`internal/cli/update.go`, диспетчер в `cli.go`): `-h`/`--help` —
  справка, неизвестный аргумент — ошибка с `cli.update.usage`; сначала `CleanupOldBackups()`; явная свежая
  проверка (`CheckNow`, таймаут 15 с); dev/неразобранная версия → `update.devVersion` exit 0; нет
  репозитория → `update.noRepo` exit 1; актуально → `update.upToDate` exit 0; `--check` →
  `update.availableLine` exit 0; без `--yes` не-терминал → `update.confirmNeeded` exit 1, в терминале
  запрос `[y/N]` (отказ → `MarkSkipped` + `update.canceled` exit 0); установка через инъектируемую
  `updateInstall` (таймаут 5 мин) → `update.done` exit 0 или `update.failed` exit 1 (секреты
  вырезаются, URL маскируются).
- **i18n/справка и `.env.example`**: ключи `update.*`, `tui.update.*`, `cli.update.usage` (EN/RU);
  обновлены `cli.help`, `.env.example` (закомментированные `ARES_UPDATE_CHECK`/`ARES_UPDATE_API_URL`).
- **Тесты**: `internal/updater/updater_test.go` (`TestParseVersion`, `TestIsNewer`, `TestAssetName`,
  `TestCheckEnabled`, `TestCurrentRepoAndVersion`, `TestLatestRelease`, `TestCheckNow`,
  `TestDownloadAndVerify`, `TestReplaceFile`, `TestInstall`, `TestCheckStartupCache`),
  `internal/cli/update_test.go` (`TestUpdateCheckNewer`, `TestUpdateCheckUpToDate`,
  `TestUpdateYesInstallsVerified`, `TestUpdateNonTerminalNeedsYes`, `TestUpdateBadChecksumFails`,
  `TestUpdateDevVersion`, `TestUpdateUnknownFlag`), `internal/interfaces/tui/update_prompt_test.go`
  (`TestFullscreenUpdateDeclineAndCache`, `TestFullscreenUpdateAcceptInstalls`,
  `TestFullscreenUpdateBadChecksum`, `TestFullscreenUpdateDisabledNoRequests`,
  `TestFullscreenUpdateDevVersionNoRequests`, `TestFullscreenUpdateStartAndFinishTurn`,
  `TestLineUpdateNoticeDoesNotConsumeInput`, `TestLineUpdateDisabledNoNotice`,
  `TestUpdateAcceptedAnswers`).
- **Ограничения**: только публичные GitHub-релизы (без токена/авторизации; приватные репозитории не
  поддерживаются, анонимный лимит API); только подходящий ассет платформы + `checksums.txt`; числовое
  сравнение версий; без автоперезапуска; стартовая проверка — только в TUI и по `ares update`; git-эволюция
  (`self_*`, `self_trial`, `evolution_setup`) не изменилась.
- **Документация**: `docs/en|ru/evolution.md` (раздел «Обновление из GitHub-релизов»),
  `docs/en|ru/config.md` (`ARES_UPDATE_CHECK`, `ARES_UPDATE_API_URL`, `update-check.json`),
  `docs/en|ru/tui.md` (предложение на старте), `docs/en|ru/cli-rpc.md` (`ares update`),
  `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `AGENTS.md`, `readme.md`.
- **Пост-ревью**: проверка URL обновлений (`validUpdateURL`): `https` обязателен, `http` разрешён только для
  loopback-хостов (`localhost`, `127.0.0.0/8`, `::1`) для локальных зеркал/тестов; невалидный/небезопасный
  URL — ошибка (только схема и хост, без пути/query) без запроса; применяется к базовому адресу API, URL
  ассета и `checksums.txt` в `CheckNow` и к обоим URL в `DownloadAndVerify`. `CheckNow` сохраняет кэш
  `{CheckedAt, Repo, LatestTag}` и тогда, когда релиз новее, но ассета/`checksums.txt` для платформы нет —
  свежий кэш в `CheckStartup` не даёт предложения и не делает повторных сетевых запросов на каждом старте.
  `CleanupOldBackups`/`cleanupDir` удаляют рядом с бинарником устаревшие `<exe>.old-*` (кроме текущего pid) и
  оставшиеся `.ares-update-*` временные файлы (best-effort; вызывается при старте TUI и в `ares update`, не в
  `run`/`rpc`/`web`/`doctor`). В построчном TUI проверка/предложение
  обновления идут ДО списка сессий `--resume` (ответ `y/N` читается из того же reader); в полноэкранном с
  `--resume` диалог обновления показывается после закрытия пикера (`promptUpdate` сначала сбрасывает
  `pendingUpdate`). Отмена загрузки по Esc/Ctrl+C показывает локализованный статус/обычный блок отмены
  (`tui.status.turnCancelled`), а не ошибку; реальные ошибки по-прежнему `tui.update.failed`. Новые тесты:
  `TestValidUpdateURL`, кейсы кэширования при отсутствии ассета в `TestCheckNow`/`TestCheckStartupCache`,
  `TestCleanupDir`, `TestFullscreenUpdateAfterResumeDialog`, `TestFullscreenUpdateCancelShowsCanceled`,
  `TestLineUpdateNoticeBeforeResumeList`; обновлены `docs/en|ru/evolution.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`.

### English
- **`internal/updater` package** (`updater.go`, `version.go`, `cache.go`): binary update from public GitHub
  releases (separate from git-based `self_*` evolution).
  - `ParseVersion` (optional `v`/`V`, 2–4 numeric components zero-padded), `IsNewer` (numeric compare,
    `v0.0.0.9` < `v0.0.0.10`; empty/`dev`/unparseable → false), `AssetName` —
    `ares-<tag>-<goos>-<goarch>[.exe]` (`.exe` for windows).
  - `CheckEnabled`: `ARES_UPDATE_CHECK` = `0`/`false`/`off`/`no` (case-insensitive, trimmed) disables the
    check, default on. `CurrentRepoAndVersion`: `buildinfo.Version`; repo = `buildinfo.Repository`, else
    `buildinfo.Resolve`. `LatestRelease`: `GET <apiBase>/repos/<repo>/releases/latest` (`User-Agent: ares`,
    body cap 4 MiB); API base = option → `ARES_UPDATE_API_URL` → `https://api.github.com`.
  - `CheckNow` — network check ignoring cache: only a numerically newer release with a matching platform
    asset and `checksums.txt` is offered; saves the cache (including an "up to date" record). `CheckStartup` —
    a fresh cache for the same repo (TTL 12 h) is used without network; no offer when
    `skipped_tag == latest_tag` or not newer; missing/stale/foreign/broken cache → `CheckNow`. `MarkSkipped`
    stores `skipped_tag`. `DownloadAndVerify`: `checksums.txt` (cap 1 MiB, line `<hex>  <name>`, extra
    spaces/CRLF/`*` tolerated), asset (cap 256 MiB), sha256 required. `ReplaceFile`/`ReplaceExecutable`: temp
    `.ares-update-*` in the exe dir (0755), symlinks resolved; Unix atomic rename, Windows old exe →
    `<exe>.old-<pid>` then new file (rollback on error); `CleanupOldBackups` best-effort removes stale
    `<exe>.old-*` (except the current pid) and `.ares-update-*` temp files.
  - Cache `<settings dir>/update-check.json` (0600, atomic): `checked_at`, `repo`, `latest_tag`,
    `asset_name`, `asset_url`, `checksums_url`, `size`, `skipped_tag`.
- **TUI startup offer** (`internal/interfaces/tui/update_prompt.go`, `app.go`, `tui.go`): fullscreen — the
  check runs before entering the alt-screen; before the first draw a confirm dialog
  (`tui.update.title`/`tui.update.available`, safe default No): No → `MarkSkipped` + status
  `tui.update.declined`; Yes → asynchronous install (status `tui.update.downloading`, input locked, 5 min
  timeout, Esc/Ctrl+C cancels), result block `tui.update.done` or `tui.update.failed`; restart required. Line
  mode: interactive terminal `y/N` prompt (`y`/`yes`/`д`/`да`), synchronous install; non-terminal stdin →
  one-line `tui.update.notice` without consuming input. `Options.UpdateReplace` is the test hook. The check
  is skipped when `ARES_UPDATE_CHECK` is off, for dev/unparseable versions or no repo; network errors are
  ignored silently.
- **CLI `ares update [--check] [--yes]`** (`internal/cli/update.go`, dispatch in `cli.go`): `-h`/`--help` —
  help; unknown arg → error with `cli.update.usage`; `CleanupOldBackups()` first; explicit fresh check
  (`CheckNow`, 15 s timeout); dev/unparseable version → `update.devVersion` exit 0; no repo → `update.noRepo`
  exit 1; up to date → `update.upToDate` exit 0; `--check` → `update.availableLine` exit 0; without `--yes`
  non-terminal → `update.confirmNeeded` exit 1, terminal `[y/N]` prompt (decline → `MarkSkipped` +
  `update.canceled` exit 0); install via the injectable `updateInstall` (5 min timeout) → `update.done`
  exit 0 or `update.failed` exit 1 (secrets redacted, URLs masked).
- **i18n/help and `.env.example`**: keys `update.*`, `tui.update.*`, `cli.update.usage` (EN/RU); updated
  `cli.help`, `.env.example` (commented `ARES_UPDATE_CHECK`/`ARES_UPDATE_API_URL`).
- **Tests**: `internal/updater/updater_test.go` (`TestParseVersion`, `TestIsNewer`, `TestAssetName`,
  `TestCheckEnabled`, `TestCurrentRepoAndVersion`, `TestLatestRelease`, `TestCheckNow`,
  `TestDownloadAndVerify`, `TestReplaceFile`, `TestInstall`, `TestCheckStartupCache`),
  `internal/cli/update_test.go` (`TestUpdateCheckNewer`, `TestUpdateCheckUpToDate`,
  `TestUpdateYesInstallsVerified`, `TestUpdateNonTerminalNeedsYes`, `TestUpdateBadChecksumFails`,
  `TestUpdateDevVersion`, `TestUpdateUnknownFlag`), `internal/interfaces/tui/update_prompt_test.go`
  (`TestFullscreenUpdateDeclineAndCache`, `TestFullscreenUpdateAcceptInstalls`,
  `TestFullscreenUpdateBadChecksum`, `TestFullscreenUpdateDisabledNoRequests`,
  `TestFullscreenUpdateDevVersionNoRequests`, `TestFullscreenUpdateStartAndFinishTurn`,
  `TestLineUpdateNoticeDoesNotConsumeInput`, `TestLineUpdateDisabledNoNotice`,
  `TestUpdateAcceptedAnswers`).
- **Limits**: public GitHub releases only (no token/auth; private repositories unsupported, anonymous API
  rate limits); only the matching platform asset + `checksums.txt`; numeric version compare; no auto-restart;
  the startup check runs only in the TUI and via `ares update`; git-based evolution (`self_*`, `self_trial`,
  `evolution_setup`) is unchanged.
- **Docs**: `docs/en|ru/evolution.md` ("Self-update from GitHub releases" section),
  `docs/en|ru/config.md` (`ARES_UPDATE_CHECK`, `ARES_UPDATE_API_URL`, `update-check.json`),
  `docs/en|ru/tui.md` (startup offer), `docs/en|ru/cli-rpc.md` (`ares update`),
  `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `AGENTS.md`, `readme.md`.
- **Post-review**: update URL validation (`validUpdateURL`): `https` is required, `http` is allowed only for
  loopback hosts (`localhost`, `127.0.0.0/8`, `::1`) for local mirrors/tests; an invalid/insecure URL fails
  with an error (scheme + host only, no path/query) without making a request; applied to the API base, the
  asset and `checksums.txt` URLs in `CheckNow`, and to both URLs in `DownloadAndVerify`. `CheckNow` now also
  saves the cache `{CheckedAt, Repo, LatestTag}` when the release is newer but has no platform
  asset/`checksums.txt` — a fresh cache in `CheckStartup` yields no offer and no repeated network request per
  start. `CleanupOldBackups`/`cleanupDir` remove stale `<exe>.old-*` (except the current pid) and leftover
  `.ares-update-*` temp files next to the binary (best-effort; called at TUI start and in `ares update`, not
  in `run`/`rpc`/`web`/`doctor`). In line-mode TUI the update notice/prompt runs
  BEFORE the `--resume` session list (the `y/N` answer is read from the same reader); in fullscreen with
  `--resume` the update dialog appears after the picker closes (`promptUpdate` clears `pendingUpdate` first).
  Cancelling a download with Esc/Ctrl+C shows the localized canceled status/plain block
  (`tui.status.turnCancelled`) instead of an error block; real errors still show `tui.update.failed`. New
  tests: `TestValidUpdateURL`, cache-on-missing-asset cases in `TestCheckNow`/`TestCheckStartupCache`,
  `TestCleanupDir`, `TestFullscreenUpdateAfterResumeDialog`, `TestFullscreenUpdateCancelShowsCanceled`,
  `TestLineUpdateNoticeBeforeResumeList`; updated `docs/en|ru/evolution.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`.

---

## 2026-12-25 — Ограничение списков моделей (`ARES_SCOPED_MODELS`, `--models`)
## 2026-12-25 — Scoped model lists (`ARES_SCOPED_MODELS`, `--models`)

### Русский
- **Шаблоны ограничения моделей** (`internal/providers/providers.go`, `internal/config/config.go`):
  `ARES_SCOPED_MODELS` — шаблоны через запятую (`config.ParseScopedModels`: trim, пустые отбрасываются,
  дубли удаляются без учёта регистра с сохранением первого написания; пусто — все модели). Сопоставление
  `providers.InScope`/`matchWild`: без учёта регистра, `*` — любые руны включая `/`, `?` — одна руна;
  шаблон с `/` сверяется с `providerID/modelID` (id пресета или провайдера из `models.json`; для моделей с
  `/` в id, например OpenRouter, нужны `openrouter/*` или полный путь), без `/` — только с id модели.
  `providers.FilterModels` сохраняет порядок и возвращает новый срез (nil при отсутствии совпадений).
- **Флаг `--models <list>`** (`internal/cli/modes.go` `parseModelsList`, `cli.go`/`stage2.go`/`rpc.go`,
  `internal/app/app.go`): для `run`/`tui`/`web`/`rpc` — `--models value` и `--models=value`, та же
  грамматика, что у `--tools`, пустой список/элемент → `cli.error.flagValue` (`--models`). Переопределяет
  `ARES_SCOPED_MODELS` для процесса (`Options.ScopedModels` → `Runtime.ScopedModelsOverride`) и сохраняется
  после смены настроек (`PersistSettings` применяет override заново). Обновлены usage/help и
  `cli.tui.usage` (EN+RU).
- **Ограничение только предлагаемых списков**: пикер `/model` и `/settings` в TUI (`menu.go`
  `openModelPicker`: каждый провайдер фильтруется `FilterModels`; провайдер без моделей в scope не даёт
  строк пресетов; строка текущей модели сохраняется без дубля; «своя модель…» всегда), шаг модели в
  `/login` (фильтр по id пресета; при нуле моделей — сразу ввод id с моделью по умолчанию) и `GET
  /api/settings` в вебе (`providers[].models` фильтруется по провайдеру; записи провайдеров остаются даже с
  пустым списком) — список моделей в панели настроек отражает фильтр. Явный выбор (`/model <arg>`,
  `--model`, модели ролей, ручной ввод «своя модель…», `model` в `POST /api/settings`) не ограничивается.
- **i18n/справка**: обновлены `cli.help`, usage `tui`/`rpc`/`web`, `.env.example`.
- **Тесты**: `internal/providers/scope_test.go` (`TestInScope`, `TestFilterModels`),
  `internal/config/config_test.go` (`TestParseScopedModels`, `TestLoadConfigScopedModels`),
  `internal/app/scoped_models_test.go` (`TestRuntimeScopedModelsOverrideAndEnv`,
  `TestRuntimeScopedModelsPersistSettings`), `internal/cli/scoped_test.go` (`TestParseModelsList`,
  `TestRunScopedModelsFlag`, `TestRunScopedModelsFlagErrors`, `TestParseWebArgsScopedModels`,
  `TestRPCExtraFlagsScopedModels`, `TestTUIExtraFlagsScopedModelsErrors`),
  `internal/interfaces/tui/scoped_models_test.go` (`TestScopedModelPicker`, `TestScopedLoginModelList`,
  `TestScopedExplicitModelArgStillAllowed`), web `TestSettingsScopedModels`.
- **Документация**: `docs/en|ru/config.md` (раздел «Ограничение списков моделей»), `docs/en|ru/cli-rpc.md`
  (флаг `--models`, usage/сводки флагов), `docs/en|ru/tui.md` (пикер `/model`, `/login`, `--models`),
  `docs/en|ru/web.md` (`GET /api/settings`, панель настроек, `--models`), `docs/en/architecture.md`,
  `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md` (строка команд).

### English
- **Model scope patterns** (`internal/providers/providers.go`, `internal/config/config.go`):
  `ARES_SCOPED_MODELS` — comma-separated patterns (`config.ParseScopedModels`: trim, empty items dropped,
  duplicates removed case-insensitively keeping the first spelling; empty → all models). Matching
  `providers.InScope`/`matchWild`: case-insensitive, `*` — any runes including `/`, `?` — one rune; a pattern
  with `/` is matched against `providerID/modelID` (preset id or `models.json` provider id; model ids with
  `/`, like OpenRouter's, need `openrouter/*` or the full path), without `/` — against the model id only.
  `providers.FilterModels` preserves order and returns a fresh slice (nil when nothing matches).
- **`--models <list>` flag** (`internal/cli/modes.go` `parseModelsList`, `cli.go`/`stage2.go`/`rpc.go`,
  `internal/app/app.go`): for `run`/`tui`/`web`/`rpc` — `--models value` and `--models=value`, the same
  grammar as `--tools`, an empty value/item → `cli.error.flagValue` (`--models`). It overrides
  `ARES_SCOPED_MODELS` for the process (`Options.ScopedModels` → `Runtime.ScopedModelsOverride`) and survives
  settings changes (`PersistSettings` re-applies the override). Usage/help and `cli.tui.usage` updated
  (EN+RU).
- **Scope limits only the offered lists**: the TUI `/model` and `/settings` picker (`menu.go`
  `openModelPicker`: each provider is filtered by `FilterModels`; a provider with no in-scope models gives no
  preset rows; the current model row is kept without a duplicate; "custom…" is always present), the `/login`
  model step (filtered by preset id; zero models → straight to the id input prefilled with the default
  model) and web `GET /api/settings` (`providers[].models` filtered per provider; provider entries stay even
  with an empty list) — the settings panel model list reflects the filter. Explicit selection
  (`/model <arg>`, `--model`, role models, the custom model input, `model` in `POST /api/settings`) is not
  restricted.
- **i18n/help**: `cli.help`, `tui`/`rpc`/`web` usage, `.env.example` updated.
- **Tests**: `internal/providers/scope_test.go` (`TestInScope`, `TestFilterModels`),
  `internal/config/config_test.go` (`TestParseScopedModels`, `TestLoadConfigScopedModels`),
  `internal/app/scoped_models_test.go` (`TestRuntimeScopedModelsOverrideAndEnv`,
  `TestRuntimeScopedModelsPersistSettings`), `internal/cli/scoped_test.go` (`TestParseModelsList`,
  `TestRunScopedModelsFlag`, `TestRunScopedModelsFlagErrors`, `TestParseWebArgsScopedModels`,
  `TestRPCExtraFlagsScopedModels`, `TestTUIExtraFlagsScopedModelsErrors`),
  `internal/interfaces/tui/scoped_models_test.go` (`TestScopedModelPicker`, `TestScopedLoginModelList`,
  `TestScopedExplicitModelArgStillAllowed`), web `TestSettingsScopedModels`.
- **Docs**: `docs/en|ru/config.md` ("Scoped model lists" section), `docs/en|ru/cli-rpc.md` (`--models` flag,
  usage/flag summaries), `docs/en|ru/tui.md` (`/model` picker, `/login`, `--models`),
  `docs/en|ru/web.md` (`GET /api/settings`, settings panel, `--models`), `docs/en/architecture.md`,
  `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md` (Commands line).

---

## 2026-12-25 — CLI: флаги `--tools`, `--session-dir`, `--resume`
## 2026-12-25 — CLI: `--tools`, `--session-dir`, `--resume` flags

### Русский
- **Флаг `--tools <list>`** (`internal/app/app.go`, `internal/cli/modes.go`, `cli.go`/`stage2.go`/`rpc.go`):
  для `run`/`rpc`/`tui`/`web` — список имён инструментов через запятую (`--flag value` и `--flag=value`;
  `parseToolsList`: trim, удаление дублей, пустое значение/элемент → ошибка `cli.error.flagValue`).
  Ограничивает ТОЛЬКО инструменты основной роли перечисленным набором в заданном порядке с отключённым
  wildcard; `delegate` включается только если указан в списке (`CanDelegate=false` иначе, в `Tools` не
  попадает); имена встроенных/интеграционных/MCP-инструментов допустимы, `mcp_*` — даже без сервера;
  неизвестное имя — локализованная ошибка `app.tools.unknown`; остальные роли и субагенты не меняются.
  Фильтр хранится в `Runtime.ToolFilter` и применяется заново после `PersistSettings`.
- **Флаг `--session-dir <dir>`** (`internal/storage/store.go` `NewWithSessionsDir`, `internal/app/app.go`):
  отдельный каталог сессий для `run`/`rpc`/`tui`/`web`: метаданные сессий, сообщения и usage пишутся в него,
  `projects.json`/`tasks/`/`favorites.json` остаются в каталоге данных, мьютекс общий по dataDir;
  относительный путь → абсолютный от cwd, пустое значение — ошибка `cli.error.flagValue`; по умолчанию
  `<dataDir>/sessions`. `ares sessions`/`projects`/`favorites` флаг не принимают.
- **Флаг `ares tui --resume`** (`internal/interfaces/tui/tui.go`, `app.go`): открыть выбор сессии сразу при
  старте — в полноэкранном режиме пикер `/resume` до первой отрисовки (без сессий — тот же пустой пикер),
  в построчном — список сессий и подсказка `/resume` до первого приглашения; автоматически сессия не
  выбирается.
- **i18n и справка**: ключ `app.tools.unknown` («неизвестный инструмент %q в --tools» / `unknown tool %q in
  --tools`), обновлены `cli.help`, `cli.tui.usage`, usage `web`/`rpc`; общие флаги принимаются во всех
  четырёх командах.
- **Тесты**: `internal/storage/sessionsdir_test.go` (`TestNewWithSessionsDir`),
  `internal/app/toolfilter_test.go` (`TestRuntimeToolFilter`, `TestRuntimeToolFilterPersistsAfterPersistSettings`,
  `TestRuntimeSessionsDir`, `TestUsageStatsToolUsesSessionsDir`), `internal/cli/extraflags_test.go`
  (`TestRunExtraFlagsToolsAndSessionDir`, `TestRunExtraFlagsToolsErrors`, `TestParseWebArgsExtraFlags`,
  `TestRPCExtraFlagsToolsAndSessionDir`, `TestTUIExtraFlagsErrors`),
  `internal/interfaces/tui/resume_flag_test.go` (полноэкранный пикер/Esc/без
  сессий, построчный список/без сессий).
- **Документация**: `docs/en|ru/cli-rpc.md` (раздел «Дополнительные флаги»), `docs/en|ru/tui.md`,
  `docs/en|ru/web.md`, `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`,
  `AGENTS.md` (строка команд).
- **Пост-ревью**: `--tools` действительно ограничивает и MCP/интеграционные инструменты — у основной роли
  выставляется in-memory `RoleConfig.ToolsRestricted`, и `ToolsForRole` возвращает РОВНО перечисленные
  инструменты в порядке их перечисления (не в порядке реестра), без автодобавления не-встроенных; `delegate`
  только если указан; обычные роли по-прежнему получают не-встроенные инструменты автоматически. Инструмент
  `usage_stats` учитывает `--session-dir`: `ToolContext.SessionsDir` всегда задан (абсолютный
  `--session-dir` или `<dataDir>/sessions`), и `usage_stats` читает сессии/usage через
  `storage.NewWithSessionsDir`. Подкоманды `ares sessions`/`projects`/`favorites` пользовательский
  `--session-dir` не видят (работают с `<dataDir>/sessions`). Тесты: `TestRuntimeToolFilter` с фиктивным
  `mcp_a_b` (точный список, порядок из `--tools`, `mcp_a_b` только если указан, `worker` его по-прежнему
  видит), `TestUsageStatsToolUsesSessionsDir`, переименованные `TestRunExtraFlagsToolsAndSessionDir`,
  `TestRunExtraFlagsToolsErrors`, `TestRPCExtraFlagsToolsAndSessionDir`, `TestTUIExtraFlagsErrors`; обновлены
  `docs/en|ru/cli-rpc.md`, `docs/en/{agent,architecture,testing}.md`.

### English
- **`--tools <list>` flag** (`internal/app/app.go`, `internal/cli/modes.go`, `cli.go`/`stage2.go`/`rpc.go`):
  for `run`/`rpc`/`tui`/`web` — a comma-separated list of tool names (`--flag value` and `--flag=value`;
  `parseToolsList`: trim, dedupe, an empty value/item → `cli.error.flagValue` error). It restricts ONLY the
  primary role's tools to the listed set in the given order with the wildcard disabled; `delegate` is enabled
  only when listed (`CanDelegate=false` otherwise and it is never put into `Tools`); built-in, integration and
  MCP tool names are accepted, `mcp_*` even without a server; an unknown name is the localized
  `app.tools.unknown` error; other roles and subagents are unchanged. The filter is kept in
  `Runtime.ToolFilter` and re-applied after `PersistSettings`.
- **`--session-dir <dir>` flag** (`internal/storage/store.go` `NewWithSessionsDir`, `internal/app/app.go`): a
  separate sessions directory for `run`/`rpc`/`tui`/`web`: session metadata, messages and usage go there while
  `projects.json`/`tasks/`/`favorites.json` stay in the data dir and the mutex stays shared per dataDir; a
  relative path becomes absolute from cwd; an empty value is a `cli.error.flagValue` error; the default is
  `<dataDir>/sessions`. `ares sessions`/`projects`/`favorites` do not accept the flag.
- **`ares tui --resume` flag** (`internal/interfaces/tui/tui.go`, `app.go`): open session selection at startup —
  in the fullscreen mode the `/resume` picker dialog before the first draw (no sessions → the same empty
  picker), in line mode the session list and the `/resume` hint before the first prompt; no session is
  selected/started automatically.
- **i18n and usage**: `app.tools.unknown` key ("unknown tool %q in --tools" / «неизвестный инструмент %q в
  --tools»), updated `cli.help`, `cli.tui.usage`, `web`/`rpc` usage; the shared flags are accepted by all four
  commands.
- **Tests**: `internal/storage/sessionsdir_test.go` (`TestNewWithSessionsDir`),
  `internal/app/toolfilter_test.go` (`TestRuntimeToolFilter`, `TestRuntimeToolFilterPersistsAfterPersistSettings`,
  `TestRuntimeSessionsDir`, `TestUsageStatsToolUsesSessionsDir`), `internal/cli/extraflags_test.go`
  (`TestRunExtraFlagsToolsAndSessionDir`, `TestRunExtraFlagsToolsErrors`, `TestParseWebArgsExtraFlags`,
  `TestRPCExtraFlagsToolsAndSessionDir`, `TestTUIExtraFlagsErrors`),
  `internal/interfaces/tui/resume_flag_test.go` (fullscreen picker/Esc/no sessions,
  line list/no sessions).
- **Docs**: `docs/en|ru/cli-rpc.md` ("Extra flags" section), `docs/en|ru/tui.md`, `docs/en|ru/web.md`,
  `docs/en/architecture.md`, `docs/en/agent.md`, `docs/en/testing.md`, `readme.md`, `AGENTS.md` (Commands
  line).
- **Post-review**: `--tools` now truly restricts MCP/integration tools too — the primary role gets the
  in-memory `RoleConfig.ToolsRestricted`, and `ToolsForRole` returns EXACTLY the listed tools in the LISTED
  order (not registry order) with no automatic inclusion of non-builtin tools; `delegate` only when listed;
  normal roles still get non-builtin tools automatically. The `usage_stats` tool honors `--session-dir`:
  `ToolContext.SessionsDir` is always set (absolute `--session-dir` or `<dataDir>/sessions`) and `usage_stats`
  reads sessions/usage via `storage.NewWithSessionsDir`. The `ares sessions`/`projects`/`favorites`
  subcommands do not see a custom `--session-dir` (they use `<dataDir>/sessions`). Tests:
  `TestRuntimeToolFilter` with a fake `mcp_a_b` (exact list, `--tools` order, `mcp_a_b` only when listed,
  `worker` still sees it), `TestUsageStatsToolUsesSessionsDir`, renamed
  `TestRunExtraFlagsToolsAndSessionDir`, `TestRunExtraFlagsToolsErrors`,
  `TestRPCExtraFlagsToolsAndSessionDir`, `TestTUIExtraFlagsErrors`; updated
  `docs/en|ru/cli-rpc.md`, `docs/en/{agent,architecture,testing}.md`.

---

## 2026-12-25 — Уровни размышлений: добавлены minimal, xhigh и max
## 2026-12-25 — Thinking levels: added minimal, xhigh and max

### Русский
- **Шесть уровней reasoning effort** (`internal/config/config.go`): допустимые значения — `minimal`, `low`,
  `medium`, `high`, `xhigh`, `max` и пусто/не задан (`ValidReasoningEffort`; `off`/`none`/`unset` остаются
  способом снять уровень в командах/RPC/веб, а не значениями настройки). Новые уровни поддержаны в
  `ARES_REASONING_EFFORT`, per-role env, `roles.json` (`reasoning_effort`), `AddThinkingLevelChange`
  (`internal/storage/tree.go`), RPC `set_thinking_level` (`internal/cli/rpc.go`), веб-настройках
  (`updateSettings`, селект и словари EN/RU в `static/app.js`/`index.html`) и TUI (`/thinking`, пикер и
  подсказки `suggest.go`, `menu.go`); тексты ошибок/подсказок и справка обновлены (`internal/i18n`), а также
  `.env.example`.
- **Anthropic thinking-бюджеты** (`internal/llm/client.go`): `anthropicThinkingBudget` — minimal 1024
  (= low, Anthropic Messages API требует `budget_tokens >= 1024`), low 1024, medium 4096, high 8192,
  xhigh 16384, max 32768; `anthropicMaxTokens` поднимает `max_tokens` до
  `budget + 1024`, если настроенный `max_tokens` ≤ бюджета (по умолчанию 8192 → 8192/8192/8192/9216/17408/
  33792 для minimal/low/medium/high/xhigh/max). OpenAI отправляет значение `reasoning_effort` как есть
  (включая `minimal`).
- **Тесты**: `TestValidReasoningEffort` (config), `TestAnthropicThinkingByEffortAndMaxTokens` (llm:
  бюджеты и подъём `max_tokens`), приём `minimal`/`xhigh`/`max` в `roles` и `setup` (и отклонение
  невалидных), все шесть уровней в `AddThinkingLevelChange` (`TestSessionSettingsValidation`),
  `set_thinking_level` с `" XHIGH "` в RPC, уровни и селект/словари в web, порядок пикера и аргумент
  `" XHIGH "` в TUI (`TestThinkingPickerAndArgs`).
- **Документация**: `docs/en|ru/config.md` (значения, бюджеты Anthropic, подъём `max_tokens`, OpenAI как
  есть), `docs/en|ru/tui.md` (`/thinking`, пикер), `docs/en|ru/web.md` (значения `POST /api/settings`,
  селект), `docs/en|ru/cli-rpc.md` (`set_thinking_level`), `docs/en/agent.md`,
  `docs/en/architecture.md`, `docs/en/testing.md`, `readme.md`.
- **Пост-ревью**: бюджет Anthropic для `minimal` теперь 1024 (как `low`), потому что Anthropic Messages API
  требует `budget_tokens >= 1024`; OpenAI по-прежнему получает `reasoning_effort: "minimal"` как есть.
  Примеры `max_tokens` при значении по умолчанию 8192 не изменились: minimal/low/medium 8192, high 9216,
  xhigh 17408, max 33792. Тест `TestSessionSettingsValidation` проверяет отклонение `off`/`none`/`unset` как
  уровней; документация и тесты обновлены.

### English
- **Six reasoning effort levels** (`internal/config/config.go`): allowed values are `minimal`, `low`,
  `medium`, `high`, `xhigh`, `max` and unset/empty (`ValidReasoningEffort`; `off`/`none`/`unset` remain the
  way to clear a level in commands/RPC/web, not stored values). The new levels are accepted in
  `ARES_REASONING_EFFORT`, per-role env, `roles.json` (`reasoning_effort`), `AddThinkingLevelChange`
  (`internal/storage/tree.go`), RPC `set_thinking_level` (`internal/cli/rpc.go`), web settings
  (`updateSettings`, select and EN/RU dictionaries in `static/app.js`/`index.html`) and the TUI (`/thinking`,
  picker and suggestions in `suggest.go`, `menu.go`); error/hint texts and help updated (`internal/i18n`),
  plus `.env.example`.
- **Anthropic thinking budgets** (`internal/llm/client.go`): `anthropicThinkingBudget` — minimal 1024
  (= low, because the Anthropic Messages API requires `budget_tokens >= 1024`), low 1024, medium 4096,
  high 8192, xhigh 16384, max 32768; `anthropicMaxTokens` raises `max_tokens` to
  `budget + 1024` when the configured `max_tokens` ≤ budget (default 8192 → 8192/8192/8192/9216/17408/33792
  for minimal/low/medium/high/xhigh/max). OpenAI sends the `reasoning_effort` value as-is (including
  `minimal`).
- **Tests**: `TestValidReasoningEffort` (config), `TestAnthropicThinkingByEffortAndMaxTokens` (llm: budgets
  and `max_tokens` raising), acceptance of `minimal`/`xhigh`/`max` in `roles` and `setup` (and rejection of
  invalid values), all six levels in `AddThinkingLevelChange` (`TestSessionSettingsValidation`),
  `set_thinking_level` with `" XHIGH "` in RPC, levels and select/dictionaries in web, picker order and
  `" XHIGH "` argument in the TUI (`TestThinkingPickerAndArgs`).
- **Docs**: `docs/en|ru/config.md` (values, Anthropic budgets, `max_tokens` raising, OpenAI as-is),
  `docs/en|ru/tui.md` (`/thinking`, picker), `docs/en|ru/web.md` (`POST /api/settings` values, select),
  `docs/en|ru/cli-rpc.md` (`set_thinking_level`), `docs/en/agent.md`, `docs/en/architecture.md`,
  `docs/en/testing.md`, `readme.md`.
- **Post-review**: the Anthropic budget for `minimal` is now 1024 (same as `low`) because the Anthropic
  Messages API requires `budget_tokens >= 1024`; OpenAI still receives `reasoning_effort: "minimal"` as-is.
  The default `max_tokens` 8192 examples are unchanged: minimal/low/medium 8192, high 9216, xhigh 17408,
  max 33792. `TestSessionSettingsValidation` now checks that `off`/`none`/`unset` are rejected as levels;
  docs and tests updated.

---

## 2026-12-25 — MCP-клиент (stdio-серверы)
## 2026-12-25 — MCP client (stdio servers)

### Русский
- **Пакет `internal/mcp`** (`config.go`, `client.go`, `mcp.go`): MCP-клиент поверх stdio.
  - `LoadConfig(settingsDir)` читает `<каталог настроек>/mcp.json` (`{"servers": {<имя>: {command, args, env,
    cwd, timeout}}}`): пустой каталог настроек, отсутствие файла, `{}` или пустой `servers` → MCP выключен;
    невалидный JSON, имя сервера не по `^[a-zA-Z0-9_-]{1,32}$` или пустой `command` → ошибка (секреты
    вырезаны); неизвестные поля игнорируются; `timeout` — секунды на вызов инструмента (0 → 60, диапазон
    1..600). `cwd` относительный — от каталога настроек; `env` добавляется к окружению процесса.
  - `Connect`: запуск процесса, JSON-RPC 2.0 по строкам, `initialize` (`protocolVersion "2025-03-26"`,
    `clientInfo {name:"ares", version}` или `"dev"`), `notifications/initialized`, `tools/list` с обходом
    страниц `nextCursor` (повтор курсора — ошибка), таймаут инициализации 20 с; запросы сервера к клиенту
    получают ошибку `-32601`, уведомления игнорируются; EOF/выход → ошибки ожидающих запросов
    `mcp <server>: connection closed[: <stderr>]` (stderr ограничен); `CallTool` — таймаут сервера, маппинг
    content (`text`, `[image <mime>]`, `[resource <uri> <mime>]`, `[<type>]`), JSON-RPC ошибка →
    `mcp <server>: <message>`, флаг `isError`; `Close` идемпотентен (закрытие stdin, ожидание, kill).
  - `Manager`: `ConnectAll` подключает серверы последовательно в порядке имён; ошибка конфигурации →
    `(nil, nil, err)`, сбой сервера → предупреждение `mcp <name>: <err>` (секреты вырезаны), остальные
    продолжают подключаться; инструменты называются `mcp_<server>_<tool>` (недопустимые символы → `_`,
    длиннее 64 — обрезка и суффикс `_<sha1[:6]>`, коллизии суффиксируются), описание по умолчанию
    `MCP tool <server>/<name>`, схема по умолчанию `{"type":"object","properties":{}}`, `Execute`:
    `tools/call`, `isError` → ошибка (пусто → `tool returned an error`), пустой вывод → `(no output)`,
    `Redact` и `Truncate` до 16000 символов; режим выполнения по умолчанию `parallel`.
- **Интеграция в рантайм и CLI** (`internal/app/app.go`, `internal/cli/{modes,cli,rpc,stage2}.go`,
  `internal/interfaces/tui/tui.go`): `app.New` вызывает `mcp.ConnectAll` после `BuildTools` и до
  `roles.Load`, добавляет MCP-инструменты в список рантайма (доступны всем ролям); ошибка конфигурации →
  локализованное предупреждение `mcp.warn.config` («Ошибка конфигурации MCP: …»), сбой сервера —
  `mcp.warn.server` («MCP: …»), URL маскируются, ARES продолжает работу; `Runtime.MCP`, `Runtime.Warnings`,
  идемпотентный `Runtime.Close()` (закрывает MCP), при ошибке `New` после подключения менеджер закрывается.
  Предупреждения печатаются в stderr при старте (`run`/`rpc` — `buildRuntime`, `web`, TUI); `defer rt.Close()`
  в `run`/`rpc`/`web`/TUI, `buildRuntime` закрывает рантайм при ошибке `--model`/`--provider`.
- **i18n**: ключи `mcp.warn.config`, `mcp.warn.server` (en/ru).
- **Тесты**: `internal/mcp/mcp_test.go` (`TestMCPHelperProcess`, `TestLoadConfig`, `TestConnectAndToolList`,
  `TestConnectErrors`, `TestCallTool`, `TestCallToolTimeoutAndClose`, `TestManagerConnectAll`,
  `TestManagerExecuteRedactAndTruncate`), `internal/app/mcp_test.go` (`TestMCPAppHelperProcess`,
  `TestRuntimeMCPWiring`, `TestRuntimeMCPConfigErrorWarning`, `TestRuntimeMCPServerFailureWarning`),
  `internal/cli/modes_test.go` (`TestBuildRuntimePrintsMCPWarningsToStderr`).
- **Документация**: новые `docs/en/mcp.md` и `docs/ru/mcp.md`; обновлены `docs/README.md`,
  `docs/en|ru/config.md` (`mcp.json`), `docs/en/architecture.md` (`internal/mcp`, рантайм/CLI, жизненный
  цикл), `docs/en/agent.md` (MCP-инструменты всем ролям), `docs/en/testing.md`, `AGENTS.md`, `readme.md`
  (MCP-клиент в портированном списке Pi с ограничениями; убран из «не портировано»).
- **Пост-ревью исправления**: выдержка stderr в ошибке соединения — сначала `Redact` всего буфера (до 4 КБ),
  затем обрезка до первых 500 рун (безопасно для рун); в `roles.json` имена `mcp_*` допустимы при
  отсутствующем сервере (инструмент просто отсутствует, прочие неизвестные имена — ошибка); `Manager.Close`
  закрывает клиентов параллельно; пустой/пробельный `mcp.json` — ошибка конфигурации (MCP выключен только
  при отсутствии файла, `{}`, `{"servers":{}}` или пустом каталоге настроек); предупреждение, что сервер
  наследует всё окружение процесса АРЭС (включая ключи API), и про неявное убийство внучатых процессов;
  новые тесты (`TestLoadConfigErrorRedactsSecret`, `TestCallToolConcurrent`, `TestCallToolServerRequest`,
  `TestConnectStderrError`, `TestRuntimeMCPExplicitRoleToolWithConfigError`, все четыре роли в
  `TestRuntimeMCPWiring`, допуск `mcp_*` в `roles_test.go`, раздельные stdout/stderr в CLI) и обновлённые
  `docs/{en,ru}/mcp.md`, `docs/en/{architecture,agent,testing}.md`.

### English
- **`internal/mcp` package** (`config.go`, `client.go`, `mcp.go`): MCP client over stdio.
  - `LoadConfig(settingsDir)` reads `<settings dir>/mcp.json` (`{"servers": {<name>: {command, args, env,
    cwd, timeout}}}`): empty settings dir, missing file, `{}` or empty `servers` → MCP disabled; invalid JSON,
    a server name not matching `^[a-zA-Z0-9_-]{1,32}$` or an empty `command` → error (secrets redacted);
    unknown fields ignored; `timeout` — seconds per tool call (0 → 60, range 1..600). Relative `cwd` resolves
    from the settings dir; `env` is added to the process environment.
  - `Connect`: spawns the process, newline-delimited JSON-RPC 2.0, `initialize` (`protocolVersion
    "2025-03-26"`, `clientInfo {name:"ares", version}` or `"dev"`), `notifications/initialized`, `tools/list`
    with `nextCursor` pagination (a repeated cursor is an error), 20 s initialization timeout; server→client
    requests get error `-32601`, notifications are ignored; EOF/exit fails pending requests with
    `mcp <server>: connection closed[: <stderr>]` (stderr is bounded); `CallTool` — server timeout, content
    mapping (`text`, `[image <mime>]`, `[resource <uri> <mime>]`, `[<type>]`), JSON-RPC error →
    `mcp <server>: <message>`, `isError` flag; `Close` is idempotent (close stdin, wait, kill).
  - `Manager`: `ConnectAll` connects servers sequentially in name order; a config error → `(nil, nil, err)`,
    a per-server failure → warning `mcp <name>: <err>` (redacted) while others continue; tools are named
    `mcp_<server>_<tool>` (invalid chars → `_`, >64 chars — cut plus `_<sha1[:6]>` suffix, collisions
    suffixed), default description `MCP tool <server>/<name>`, default schema `{"type":"object","properties":{}}`;
    `Execute`: `tools/call`, `isError` → error (empty → `tool returned an error`), empty output → `(no output)`,
    `Redact` and `Truncate` to 16000 chars; default execution mode `parallel`.
- **Runtime and CLI wiring** (`internal/app/app.go`, `internal/cli/{modes,cli,rpc,stage2}.go`,
  `internal/interfaces/tui/tui.go`): `app.New` calls `mcp.ConnectAll` after `BuildTools` and before
  `roles.Load` and appends MCP tools to the runtime tool list (available to all roles); a config error →
  localized `mcp.warn.config` warning ("MCP config error: …"), a server failure → `mcp.warn.server`
  ("MCP: …"), URLs masked, ARES keeps running; `Runtime.MCP`, `Runtime.Warnings`, idempotent
  `Runtime.Close()` (closes MCP); a `New` error after connecting closes the manager. Warnings are printed to
  stderr at startup (`run`/`rpc` via `buildRuntime`, `web`, TUI); `defer rt.Close()` in `run`/`rpc`/`web`/TUI,
  `buildRuntime` closes the runtime if `--model`/`--provider` overrides fail.
- **i18n**: keys `mcp.warn.config`, `mcp.warn.server` (en/ru).
- **Tests**: `internal/mcp/mcp_test.go` (`TestMCPHelperProcess`, `TestLoadConfig`, `TestConnectAndToolList`,
  `TestConnectErrors`, `TestCallTool`, `TestCallToolTimeoutAndClose`, `TestManagerConnectAll`,
  `TestManagerExecuteRedactAndTruncate`), `internal/app/mcp_test.go` (`TestMCPAppHelperProcess`,
  `TestRuntimeMCPWiring`, `TestRuntimeMCPConfigErrorWarning`, `TestRuntimeMCPServerFailureWarning`),
  `internal/cli/modes_test.go` (`TestBuildRuntimePrintsMCPWarningsToStderr`).
- **Docs**: new `docs/en/mcp.md` and `docs/ru/mcp.md`; updated `docs/README.md`, `docs/en|ru/config.md`
  (`mcp.json`), `docs/en/architecture.md` (`internal/mcp`, runtime/CLI, lifecycle), `docs/en/agent.md` (MCP
  tools for all roles), `docs/en/testing.md`, `AGENTS.md`, `readme.md` (MCP client in the ported-from-Pi list
  with limits; removed from "NOT ported").
- **Post-review fixes**: the stderr excerpt in a connection-closed error is `Redact`ed over the full 4 KB
  buffer first and then cut to the first 500 runes (rune-safe); `mcp_*` names in `roles.json` are tolerated
  when the server is absent (the tool is simply absent; other unknown names still error); `Manager.Close`
  closes clients in parallel; an empty/whitespace-only `mcp.json` is a config error (MCP is disabled only
  for a missing file, `{}`, `{"servers":{}}` or an empty settings dir); docs warn that a server inherits the
  full ARES process environment (including API keys) and that grandchild processes are not explicitly
  killed; new tests (`TestLoadConfigErrorRedactsSecret`, `TestCallToolConcurrent`, `TestCallToolServerRequest`,
  `TestConnectStderrError`, `TestRuntimeMCPExplicitRoleToolWithConfigError`, all four roles in
  `TestRuntimeMCPWiring`, `mcp_*` tolerance in `roles_test.go`, separate stdout/stderr buffers in CLI) and
  updated `docs/{en,ru}/mcp.md`, `docs/en/{architecture,agent,testing}.md`.

---

## 2026-12-25 — Документация: `AGENTS.md` и `readme.md` сокращены, детали вынесены в `docs/`
## 2026-12-25 — Docs restructuring: `AGENTS.md` and `readme.md` slimmed, details moved to `docs/`

### Русский
- **Структура документации**: логика ARES не менялась — перенос и сокращение текстов. `AGENTS.md`
  теперь содержит только ключевые правила, инварианты и решения (около 150 строк, в пределах бюджета 32 КиБ)
  и ссылки на подробные документы.
- **Правило о документации в промптах ролей** (`internal/roles/prompts.go`): orchestrator, worker,
  worker-very-smart и reviewer теперь ссылаются на `changelog.md` (RU+EN), страницы `docs/` (руководство
  пользователя RU+EN, справочник разработчика EN) и ключевую информацию в `readme.md` (RU+EN); `AGENTS.md`
  обновляется только при изменении правил/решений (изменены только тексты промптов, Go-логика не менялась).
- **Новый `docs/README.md`** — двуязычное оглавление: руководства пользователя (RU и EN, синхронизированы) и
  справочник разработчика (только английский).
- **Руководство пользователя** (`docs/ru/*.md` + `docs/en/*.md`, техническое содержание перенесено из
  `readme.md` без изменений): `tui.md` (полноэкранный и построчный режимы, клавиши, слеш-команды, диалоги,
  меню настроек/моделей/`/login`, `@file`, `!command`, двойной Esc, Ctrl+G, темы, санитизация, пикер сессий
  и импорт/копирование), `cli-rpc.md` (запуск, флаги `run`, JSON-поток событий, протокол `rpc`, `doctor`,
  `setup*`, `roles`, `projects`, `sessions`, `favorites`, `trial`, `web`, `tui`), `web.md` (веб-интерфейс и
  HTTP API, SSE, security-заголовки), `config.md` (база настроек SQLite, переменные окружения, пресеты
  провайдеров, `models.json`, `roles.json`, skills, шаблоны промптов, `AGENTS.md`-контекст, интеграции,
  i18n), `sessions.md` (JSONL-дерево записей, ветки, метки, `model_change`/`thinking_level_change`,
  compaction/`branch_summary`, импорт/экспорт, workspace/проекты/задачи/избранное, usage), `evolution.md`
  (самообновление, ветки эволюции, `self_trial`, `evolution_setup`/`go_sdk`, релизы, `buildinfo`,
  готовность пересборки).
- **Справочник разработчика** (только английский, перенесено из `AGENTS.md`): `docs/en/architecture.md`
  (стек, команды, подробный файловый layout, TUI/web/doctor/Go SDK, self-update/merge, релизы, происхождение
  сборки, интеграции, i18n), `docs/en/agent.md` (роли и оркестрация, `roles.json`, workspace/usage/`web_fetch`,
  проекты/задачи/сессии/поиск, база настроек и окружение), `docs/en/testing.md` (полный перечень тестов).
- **`readme.md`** сокращён до краткого обзора (RU + EN): возможности, быстрый старт, таблица команд,
  ключевые переменные окружения, честная атрибуция Pi (что портировано / что нет) и ссылки на `docs/`.

### English
- **Documentation structure**: ARES logic unchanged — only relocation and slimming of text. `AGENTS.md` now
  holds key rules, invariants and decisions only (about 150 lines, within the 32 KiB budget) plus pointers to
  the detailed documents.
- **Role prompt docs rule** (`internal/roles/prompts.go`): orchestrator, worker, worker-very-smart and
  reviewer now refer to `changelog.md` (RU+EN), `docs/` pages (user guide RU+EN, developer reference EN) and
  key `readme.md` info (RU+EN); `AGENTS.md` is updated only when rules/decisions change (prompt texts only,
  no Go logic changed).
- **New `docs/README.md`** — bilingual index: user guides (RU and EN, kept in sync) and the developer
  reference (English only).
- **User guide** (`docs/ru/*.md` + `docs/en/*.md`, technical content moved from `readme.md` unchanged):
  `tui.md` (fullscreen and line modes, keys, slash commands, dialogs, settings/model/`/login` menus, `@file`,
  `!command`, double-Esc, Ctrl+G, themes, sanitization, session picker and import/copy), `cli-rpc.md` (run,
  `run` flags, JSON event stream, `rpc` protocol, `doctor`, `setup*`, `roles`, `projects`, `sessions`,
  `favorites`, `trial`, `web`, `tui`), `web.md` (web UI and HTTP API, SSE, security headers), `config.md`
  (SQLite settings DB, environment variables, provider presets, `models.json`, `roles.json`, skills, prompt
  templates, `AGENTS.md` context, integrations, i18n), `sessions.md` (JSONL entry tree, branches, labels,
  `model_change`/`thinking_level_change`, compaction/`branch_summary`, import/export, workspaces/projects/
  tasks/favorites, usage), `evolution.md` (self-update, evolution branches, `self_trial`,
  `evolution_setup`/`go_sdk`, releases, `buildinfo`, rebuild readiness).
- **Developer reference** (English only, moved from `AGENTS.md`): `docs/en/architecture.md` (stack, commands,
  detailed file layout, TUI/web/doctor/Go SDK, self-update/merge, releases, build provenance, integrations,
  i18n), `docs/en/agent.md` (roles and orchestration, `roles.json`, workspace/usage/`web_fetch`,
  projects/tasks/sessions/search, settings DB and environment), `docs/en/testing.md` (full test inventory).
- **`readme.md`** slimmed to a concise overview (RU + EN): features, quick start, command table, key
  environment variables, honest Pi attribution (what is ported / not ported) and links to `docs/`.

---

## 2026-12-25 — TUI: внешний редактор (Ctrl+G) и декодер ввода по требованию
## 2026-12-25 — TUI: external editor (Ctrl+G) and demand-driven input decoder

### Русский
- **Внешний редактор `Ctrl+G`** (`internal/interfaces/tui/external_editor.go`, `internal/interfaces/tui/app.go`):
  открывает текущий текст редактора во внешнем редакторе — `$VISUAL`, иначе `$EDITOR` (значение делится
  `strings.Fields` по пробелам без разбора кавычек; пути с пробелами не поддерживаются), во временном файле
  `ares-msg-*.md` (0600, удаляется после), с наследуемыми stdin/stdout/stderr. На время работы редактора
  терминал выходит из полноэкранного режима (`term.Leave`), затем возвращается (`term.Enter`) с полной
  перерисовкой (`scr.Invalidate`); после успеха текст заменяется результатом через
  `sanitizeInput` (многострочность сохраняется, управляющие/escape-последовательности вырезаются, курсор в
  конец), обновляются подсказки и статус `tui.editor.done`. Во время хода/команды `!` — статус
  `tui.fs.busy`; диалоги перехватывают Ctrl+G раньше. Если не заданы `$VISUAL`/`$EDITOR` — ошибка
  `tui.editor.notConfigured`, при сбое редактора — `tui.editor.failed` с именем редактора и причиной (без
  текста сообщения; секреты/URL маскируются). `fsApp.externalEditor` — хук для тестов.
- **Декодер ввода по требованию** (`internal/term/keys.go`): убран фоновый pump-goroutine; `Decoder`
  читает по требованию — `nextByte` забирает байты из буфера, возвращает «липкую» ошибку/EOF после его
  опустошения или запускает один `readOnce`-goroutine (чанк 256 байт, ошибка сохраняется, `ready`
  закрывается; чтение 0 байт повторяется) и ждёт `ready`/таймаут; таймаут `peekByte` оставляет чтение в
  полёте — его байты относятся к следующей клавише; `Pending` проверяет буфер/подсмотренный байт, иначе
  `peekByte(pendingTimeout)`; публичный API (`NewDecoder`/`Next`/`Pending`) не изменился. После выдачи
  готовой клавиши в простое на входе нет висящего `Read`.
- **Цикл клавиш TUI** (`internal/interfaces/tui/app.go`): `runFullscreen` создаёт `dec` и вызывает
  `requestKey()`; `consumeKey` снимает `keyPending`, обрабатывает клавишу и запрашивает следующую только
  при `err == nil && !quit` (главный select и `drain`); следующая клавиша запрашивается только после
  обработки текущей, поэтому на время работы внешнего редактора stdin свободен и редактор получает его
  целиком. Ctrl+G → `openExternalEditor()`.
- **i18n, тесты и документация**: ключи `tui.editor.notConfigured`/`failed`/`done` (en/ru) и строка
  `Ctrl+G — edit the message in $VISUAL/$EDITOR` / «Ctrl+G — редактировать сообщение во внешнем редакторе
  ($VISUAL/$EDITOR)» в `tui.help.keys`; тесты `external_editor_test.go` (`TestEditorCommandFromEnv`,
  `TestExternalEditorHelperProcess`, `TestRunExternalEditorFakeEditor`, `TestRunExternalEditorErrors`,
  `TestFullscreenExternalEditor`, `TestFullscreenExternalEditorMultilineAndSanitize`,
  `TestFullscreenExternalEditorEmptyEditor`, `TestFullscreenExternalEditorErrors`,
  `TestFullscreenExternalEditorNoReadWhileEditing`, `TestFullscreenExternalEditorBusyAndDialog`),
  `internal/term/decoder_demand_test.go` (`TestDecoderNoReadWhileIdle`,
  `TestDecoderStickyEOFAfterBufferedBytes`, `TestDecoderEscPeekPendingReadBelongsToNextKey`,
  `TestDecoderZeroByteRead`) и обновлённый `TestDecoderLoneEscThenInput` в `keys_test.go`; обновлены
  `readme.md` (RU + EN: клавиши полноэкранного TUI, «Терминал и ввод» / "Terminal input", `/hotkeys`,
  «Основа — Pi» / "Based on Pi") и `AGENTS.md`.
- **Пост-ревью исправления**: поиск `$VISUAL`/`$EDITOR` идёт через `envLookup` — точный ключ, затем
  регистронезависимо (`EqualFold`, как в Windows) по непустым значениям карты окружения, затем `os.Getenv`;
  стандартный хук проверяет наличие редактора до `term.Leave()`, поэтому без редактора
  `errNoExternalEditor` возвращается без выхода из alt-screen (терминал не трогается); текст статуса
  `tui.editor.done` — «сообщение обновлено во внешнем редакторе» / "message updated from external editor";
  оговорка к «нет висящего `Read`»: после одиночного Esc чтение-подглядывание остаётся в полёте и
  относится к следующей клавише (для редактора безопасно — Ctrl+G обрабатывается только после завершения
  этого чтения и выдачи клавиши); добавлены `TestEnvLookupCaseInsensitive`,
  `TestDefaultExternalEditorHookNoEditorKeepsTerminal`, задержка helper-редактора 500 мс,
  `TestDecoderLoneEscThenInput` переписан на `blockingReader`.

### English
- **External editor `Ctrl+G`** (`internal/interfaces/tui/external_editor.go`, `internal/interfaces/tui/app.go`):
  opens the current editor text in the external editor — `$VISUAL`, else `$EDITOR` (split by
  `strings.Fields` on whitespace without quote handling; paths with spaces are unsupported) — in a temporary
  file `ares-msg-*.md` (0600, removed afterwards) with inherited stdin/stdout/stderr. While the editor runs
  the terminal leaves the fullscreen mode (`term.Leave`), then re-enters (`term.Enter`) with a full redraw
  (`scr.Invalidate`); on success the text is replaced with the result via `sanitizeInput` (multiline
  preserved, control/escape sequences stripped, cursor at the end), suggestions are refreshed and the status
  becomes `tui.editor.done`. While a turn/`!` command runs — status `tui.fs.busy`; dialogs capture Ctrl+G
  earlier. When neither `$VISUAL` nor `$EDITOR` is set — error `tui.editor.notConfigured`, on an editor
  failure — `tui.editor.failed` with the editor name and cause (no message text; secrets/URLs masked).
  `fsApp.externalEditor` is the test hook.
- **Demand-driven input decoder** (`internal/term/keys.go`): the background pump goroutine is gone; the
  `Decoder` reads on demand — `nextByte` pops buffered bytes, returns the sticky error/EOF after the buffer
  is drained, or starts one `readOnce` goroutine (256-byte chunk, stores the error, closes `ready`; a
  0-byte read retries) and waits for `ready`/timeout; a `peekByte` timeout leaves the read in flight and
  its bytes belong to the next key; `Pending` checks buffered/peeked bytes, else `peekByte(pendingTimeout)`;
  the public API (`NewDecoder`/`Next`/`Pending`) is unchanged. After a complete key is returned while idle
  there is no Read in flight.
- **TUI key loop** (`internal/interfaces/tui/app.go`): `runFullscreen` creates `dec` and calls
  `requestKey()`; `consumeKey` clears `keyPending`, handles the key and requests the next one only when
  `err == nil && !quit` (main select and `drain`); the next key is requested only after the current one is
  handled, so while the external editor runs stdin is free and the editor owns it entirely. Ctrl+G →
  `openExternalEditor()`.
- **i18n, tests and docs**: keys `tui.editor.notConfigured`/`failed`/`done` (en/ru) and the
  `Ctrl+G — edit the message in $VISUAL/$EDITOR` / «Ctrl+G — редактировать сообщение во внешнем редакторе
  ($VISUAL/$EDITOR)» line in `tui.help.keys`; tests `external_editor_test.go` (`TestEditorCommandFromEnv`,
  `TestExternalEditorHelperProcess`, `TestRunExternalEditorFakeEditor`, `TestRunExternalEditorErrors`,
  `TestFullscreenExternalEditor`, `TestFullscreenExternalEditorMultilineAndSanitize`,
  `TestFullscreenExternalEditorEmptyEditor`, `TestFullscreenExternalEditorErrors`,
  `TestFullscreenExternalEditorNoReadWhileEditing`, `TestFullscreenExternalEditorBusyAndDialog`),
  `internal/term/decoder_demand_test.go` (`TestDecoderNoReadWhileIdle`,
  `TestDecoderStickyEOFAfterBufferedBytes`, `TestDecoderEscPeekPendingReadBelongsToNextKey`,
  `TestDecoderZeroByteRead`) and the updated `TestDecoderLoneEscThenInput` in `keys_test.go`; updated
  `readme.md` (RU + EN: the fullscreen TUI keys, "Terminal input" / «Терминал и ввод», `/hotkeys`,
  "Based on Pi" / «Основа — Pi») and `AGENTS.md`.
- **Post-review fixes**: `$VISUAL`/`$EDITOR` lookup goes through `envLookup` — exact key, then
  case-insensitive (`EqualFold`, Windows-style) over non-empty env map values, then `os.Getenv`; the
  default hook checks for an editor before `term.Leave()`, so with no editor `errNoExternalEditor` is
  returned without leaving the alt-screen (the terminal is not touched); the `tui.editor.done` text is
  "message updated from external editor" / «сообщение обновлено во внешнем редакторе»; caveat to "no read
  in flight": after a lone Esc the peek read stays in flight and belongs to the next key (safe for the
  editor because Ctrl+G is handled only after that read completes and the key is delivered); added
  `TestEnvLookupCaseInsensitive`, `TestDefaultExternalEditorHookNoEditorKeepsTerminal`, a 500 ms helper
  editor delay, and `TestDecoderLoneEscThenInput` rewritten on `blockingReader`.

---

## 2026-12-25 — TUI: двойной Esc открывает дерево сессии
## 2026-12-25 — TUI: double Escape opens the session tree

### Русский
- **Двойной Esc** (`internal/interfaces/tui/app.go`): два нажатия Esc в течение `doubleEscWindow = 500 мс`
  в простое с пустым редактором (без открытого попапа/диалога и без идущего хода) открывают диалог дерева
  сессии — тот же `cmdTree()`, что и `/tree`; без активной сессии показывается её ошибка (`No active
  session` / локализованная). Состояние — `lastIdleEsc` и `nowFn`/`now()` (подмена часов в тестах);
  `case term.KeyEsc`: видимый попап → `sg.Reset()` и сброс отметки; идущий ход → сброс отметки и
  `cancelTurn()`; непустой редактор → сброс отметки и no-op (текст не меняется); в простое с пустым
  редактором второй Esc в окне `<= doubleEscWindow` сбрасывает отметку и вызывает `cmdTree()`, иначе
  записывает `now` (следующий Esc после окна лишь заново начинает отсчёт). Esc в диалоге обрабатывается
  самим диалогом. После открытия дерева и закрытия диалога следующий Esc только начинает отсчёт заново.
- **Подсказка `/hotkeys`** (`internal/i18n/catalog.go`): в `tui.help.keys` (en/ru) добавлено
  `Esc Esc — open the session tree dialog` / «Esc Esc — открыть дерево сессии (диалог)».
- **Тесты и документация**: `internal/interfaces/tui/double_escape_test.go` с `fakeClock` (через `nowFn`):
  `TestDoubleEscOpensTreeDialog`, `TestDoubleEscOutsideWindow`, `TestDoubleEscPopupResetsTimer`,
  `TestDoubleEscRunningTurnCancels`, `TestDoubleEscNonEmptyEditorDoesNothing`,
  `TestDoubleEscNoSessionShowsError`; в `fullscreen_test.go` `newTestFSApp` задаёт `nowFn: time.Now`;
  обновлены `readme.md` (RU + EN: клавиши полноэкранного TUI, `/hotkeys`, «Основа — Pi» / "Based on Pi")
  и `AGENTS.md`.

### English
- **Double Escape** (`internal/interfaces/tui/app.go`): two Esc presses within `doubleEscWindow = 500 ms`
  while idle with an empty editor (no open popup/dialog and no running turn) open the session tree dialog —
  the same `cmdTree()` as `/tree`; without an active session its error is shown (`No active session` /
  localized). State: `lastIdleEsc` and `nowFn`/`now()` (test clock override); `case term.KeyEsc`: popup
  visible → `sg.Reset()` and clear the timestamp; running turn → clear the timestamp and `cancelTurn()`;
  non-empty editor → clear the timestamp and no-op (text unchanged); idle/empty → a second Esc within
  `<= doubleEscWindow` clears the timestamp and calls `cmdTree()`, otherwise stores `now` (an Esc after
  the window only restarts the countdown). Esc inside a dialog is handled by the dialog. After the tree
  opens and its dialog closes, the next Esc only restarts the countdown.
- **`/hotkeys` help** (`internal/i18n/catalog.go`): `tui.help.keys` (en/ru) now includes
  `Esc Esc — open the session tree dialog` / «Esc Esc — открыть дерево сессии (диалог)».
- **Tests and docs**: `internal/interfaces/tui/double_escape_test.go` with a `fakeClock` (via `nowFn`):
  `TestDoubleEscOpensTreeDialog`, `TestDoubleEscOutsideWindow`, `TestDoubleEscPopupResetsTimer`,
  `TestDoubleEscRunningTurnCancels`, `TestDoubleEscNonEmptyEditorDoesNothing`,
  `TestDoubleEscNoSessionShowsError`; `newTestFSApp` in `fullscreen_test.go` sets `nowFn: time.Now`;
  updated `readme.md` (RU + EN: the fullscreen TUI keys, `/hotkeys`, "Based on Pi" / «Основа — Pi») and
  `AGENTS.md`.

---

## 2026-12-25 — TUI: режим оболочки `!<команда>`
## 2026-12-25 — TUI: `!<command>` shell mode

### Русский
- **Оболочка `!<команда>`** (`internal/interfaces/tui/shell.go`): команда в начале строки `!` выполняется в
  workspace по умолчанию (`shellWorkingDir`: runtime workspace, иначе корень АРЭС) той же оболочкой, что и
  `shell_exec` (Windows — `powershell -NoProfile -NonInteractive -Command` с префиксом UTF-8 вывода, иначе
  `sh -c`), без хода LLM; таймаут 60 с (`shellBangTimeout`), вывод — trim(stdout+stderr), затем
  `security.Redact` и усечение `fsutil.TruncateLang(..., 8000, lang)` (`shellBangMaxOutput`).
  `formatShellResult`: при успехе — вывод или локализованное `tui.shell.empty`; при ошибке — строка
  `tui.shell.exitCode` с кодом `selfupdate.ExitError` (или `tui.shell.noExitCode`: «нет (таймаут или ошибка
  запуска)»); для `ExitError` без вывода — только строка кода выхода (без русского `err.Error()`), пустой
  `context.Canceled` — локализованное `tui.shell.canceled`, прочие ошибки сохраняют `err.Error()`.
  `Options.ShellRunner`/`fsApp.shellRunner` — подмена запуска в тестах.
- **Полноэкранный TUI** (`internal/interfaces/tui/app.go`): `submit` до проверки занятости и разбора команд
  обрабатывает `\!` (снимает обратный слэш и отправляет обычное сообщение) и `!` (`submitShell`): во время
  хода/команды `!` ввод занят (`tui.fs.busy`, текст остаётся в редакторе); пустая команда — история `!`,
  очистка и ошибка `tui.shell.usage`; иначе история `!<cmd>`, очистка, блок `$ <cmd>`, `running=true`,
  `runQueue=nil`, отменяемый контекст; запуск асинхронный (`a.done`, `turnResult.shell`), спиннер, Esc/Ctrl+C
  отменяет контекст. `finishTurn` → `finishShell`: блок результата (`blockToolResult`, либо `blockError`,
  если ошибка и вывод пуст) и при активной сессии дописывание пользовательского сообщения
  `"$ <cmd>\n\n<результат>"` в активную ветку (`Storage.AddMessage`, `reloadCurrent`); новая сессия не
  создаётся.
- **Построчный режим** (`internal/interfaces/tui/tui.go`): `\!` — обычное сообщение; `!cmd` выполняется
  синхронно (`ShellRunner` или `runShellCommand`), печатаются `sanitizeText("$ "+cmd)` и
  `sanitizeText(formatShellResult(...))`,
  сообщение дописывается в текущую сессию, если она есть (сессия не создаётся); пустая команда — ошибка
  `tui.shell.usage`.
- **i18n, тесты и документация**: новые ключи `tui.shell.empty`, `tui.shell.usage`, `tui.shell.exitCode`,
  `tui.shell.noExitCode`, `tui.shell.canceled` (en/ru) и обновлённый `tui.help.keys` (`!<cmd>`/`\!`); тесты
  `internal/interfaces/tui/shell_bang_test.go` (`TestFormatShellResult`, `TestFullscreenShellBang`,
  `TestFullscreenShellBangNoSession`, `TestFullscreenShellBangErrors`, `TestFullscreenShellBangBusyAndUsage`,
  `TestFullscreenShellBangEscape`, `TestLineModeShellBang`, `TestLineModeShellBangNoSession`,
  `TestLineModeShellBangEscapeAndUsage`, `TestFullscreenShellBangExitErrorLocale`,
  `TestFullscreenShellBangCancel`, `TestLineModeShellBangExitError`); обновлены `readme.md` (RU + EN:
  полноэкранный TUI, `/hotkeys`, «Основа — Pi» / "Based on Pi") и `AGENTS.md`.
- **Пост-ревью исправления**: `formatShellResult` усекает через `fsutil.TruncateLang(..., lang)` (сообщение
  усечения локализовано); `*selfupdate.ExitError` без вывода возвращает только локализованную строку кода
  выхода (без русского `err.Error()`), `context.Canceled` без вывода — локализованное `tui.shell.canceled`
  («отменено»/«canceled»), прочие ошибки сохраняют текст; в построчном режиме строка `$ <команда>`
  выводится через `sanitizeText`; добавлены тесты `TestFullscreenShellBangExitErrorLocale`,
  `TestFullscreenShellBangCancel`, `TestLineModeShellBangExitError` и обновлён `TestFormatShellResult`.

### English
- **`!<command>` shell** (`internal/interfaces/tui/shell.go`): a command at the start of the line after `!`
  runs in the default workspace (`shellWorkingDir`: runtime workspace, else the ARES root) with the same
  shell convention as `shell_exec` (Windows — `powershell -NoProfile -NonInteractive -Command` with the UTF-8
  output prefix, otherwise `sh -c`), without an LLM turn; timeout 60 s (`shellBangTimeout`), output =
  trim(stdout+stderr), then `security.Redact` and truncation `fsutil.TruncateLang(..., 8000, lang)`
  (`shellBangMaxOutput`).
  `formatShellResult`: on success — the output or localized `tui.shell.empty`; on failure — a
  `tui.shell.exitCode` line with the `selfupdate.ExitError` code (or `tui.shell.noExitCode`: "none (timeout
  or start error)"); an `ExitError` without output returns only the exit-code line (no Russian error text),
  an empty `context.Canceled` uses localized `tui.shell.canceled`, other errors keep `err.Error()`.
  `Options.ShellRunner`/`fsApp.shellRunner` override the
  runner in tests.
- **Fullscreen TUI** (`internal/interfaces/tui/app.go`): `submit` handles `\!` (strips the backslash and
  sends a normal message) and `!` (`submitShell`) before the busy check and command parsing: while a turn or
  shell command runs, `!` is busy (`tui.fs.busy`, the editor text stays); an empty command pushes history
  `!`, clears the editor and shows the `tui.shell.usage` error; otherwise it pushes history `!<cmd>`, clears,
  adds a `$ <cmd>` block, sets `running=true`, `runQueue=nil` and a cancelable context; the run is async
  (`a.done`, `turnResult.shell`) with a spinner, Esc/Ctrl+C cancels the context. `finishTurn` →
  `finishShell`: a result block (`blockToolResult`, or `blockError` when it failed with an empty output) and,
  with an active session, appends the user message `"$ <cmd>\n\n<result>"` to the active branch
  (`Storage.AddMessage`, `reloadCurrent`); no session is created.
- **Line mode** (`internal/interfaces/tui/tui.go`): `\!` — a normal message; `!cmd` runs synchronously
  (`ShellRunner` or `runShellCommand`), prints `sanitizeText("$ "+cmd)` and
  `sanitizeText(formatShellResult(...))`, appends
  the message to the current session when one exists (never creates one); an empty command shows the
  `tui.shell.usage` error.
- **i18n, tests and docs**: new keys `tui.shell.empty`, `tui.shell.usage`, `tui.shell.exitCode`,
  `tui.shell.noExitCode`, `tui.shell.canceled` (en/ru) and the updated `tui.help.keys` (`!<cmd>`/`\!`); tests
  `internal/interfaces/tui/shell_bang_test.go` (`TestFormatShellResult`, `TestFullscreenShellBang`,
  `TestFullscreenShellBangNoSession`, `TestFullscreenShellBangErrors`, `TestFullscreenShellBangBusyAndUsage`,
  `TestFullscreenShellBangEscape`, `TestLineModeShellBang`, `TestLineModeShellBangNoSession`,
  `TestLineModeShellBangEscapeAndUsage`, `TestFullscreenShellBangExitErrorLocale`,
  `TestFullscreenShellBangCancel`, `TestLineModeShellBangExitError`); updated `readme.md` (RU + EN: the
  fullscreen TUI section,
  `/hotkeys`, "Based on Pi" / «Основа — Pi») and `AGENTS.md`.
- **Post-review fixes**: `formatShellResult` truncates via `fsutil.TruncateLang(..., lang)` (localized
  truncation marker); an `*selfupdate.ExitError` empty output returns only the localized exit-code line (no
  Russian `err.Error()`), an empty `context.Canceled` uses localized `tui.shell.canceled`
  ("canceled"/«отменено»), other errors keep their text; line-mode prints the `$ <command>` echo via
  `sanitizeText`; added `TestFullscreenShellBangExitErrorLocale`, `TestFullscreenShellBangCancel`,
  `TestLineModeShellBangExitError` and updated `TestFormatShellResult`.

---

## 2026-12-25 — TUI: автодополнение `@file`-ссылок в полноэкранном редакторе
## 2026-12-25 — TUI: `@file` reference autocomplete in the fullscreen editor

### Русский
- **Попап `@file`** (`internal/interfaces/tui/suggest.go`): новый режим `suggestFiles`; `Suggest.Update` делегирует
  в `UpdateAt(text, cursor, argFn, files)`, где `cursor` — смещение в рунах (`Editor.CursorOffset()` в
  `editor.go`), а провайдер файлов `files` вызывается лениво — только когда курсор стоит в токене, начинающемся
  с `@` на границе пробела (начало токена ищется назад до пробела; первый символ — `@`, поэтому `user@host`
  не срабатывает); запрос — `token[1:cursor]` в нижнем регистре; `tokenEnd` захватывает не-пробельные символы
  после курсора; пустой запрос сохраняет порядок провайдера и останавливается на 100, непустой сортируется по
  `fuzzyMatch` (префикс 2 → подпоследовательность 1), затем короче путь, лексикографически (без учёта
  регистра), исходный путь; `suggestFilesLimit = 100`, пути с пробелами/управляющими символами пропускаются; `Apply` заменяет весь
  токен: `text[:tokenStart] + "@" + path + " " + text[tokenEnd:]`. Приоритет слеш-команд сохраняется только
  для однострочного текста, начинающегося с `/` (например, `/use @ma` — аргумент команды); многострочный
  текст (`/help\n@ma`) обрабатывается как файловый токен.
- **Источники файлов и кэш** (`internal/interfaces/tui/app.go`): `updateSuggest` передаёт курсор редактора и
  `fileCandidates`; корни — явный runtime workspace (`--workspace`/`ARES_WORKSPACE`) первым, затем эффективные
  workspaces сессии (дедупликация, на Windows без учёта регистра); если корней нет — `rt.Workspace`, а если он пуст — `rt.RootDir`;
  `filepath.WalkDir` пропускает каталоги `.git`/`node_modules`, не-обычные файлы (симлинки/junction и т.п.) и
  пути с пробелами/управляющими символами; файлы первого корня идут относительным путём с `/`, остальных корней — абсолютным с `/`;
  собирается не более 2000 файлов; результат отсортирован по пути без учёта регистра и кэшируется по ключу из
  списка корней на 3 с (`fileCandidateTTL`).
- **Клавиши**: Up/Down — выбор в попапе, Enter/Tab — вставить `@<путь> ` (Enter при открытом попапе не
  отправляет ход; заменяется весь токен), Esc — закрыть; в построчном режиме TUI попапа нет. `@path` — обычный
  текст сообщения, видимый агенту.
- **Тесты и документация**: `internal/interfaces/tui/suggest_files_test.go` (`TestSuggestFilesTokens`,
  `TestSuggestFilesControlRunes`, `TestApplySuggestSanitizesControlRunes`, `TestEditorCursorOffset`,
  `TestSuggestFilesFilter`, `TestSuggestFilesSlashPriority`, `TestFileCandidates`, `TestFullscreenFileRefs`);
  обновлены `readme.md` (RU + EN: полноэкранный TUI и «Основа — Pi» / "Based on Pi") и `AGENTS.md`.
- **Пост-ревью исправления**: кандидаты с пробелами или управляющими символами (`hasSpaceOrControlRune`)
  отфильтровываются и в `updateFiles`, и в `fileCandidates`; корни нормализуются `filepath.Clean` перед
  дедупликацией/ключом кэша, `.git`/`node_modules` пропускаются без учёта регистра (`EqualFold`);
  `applySuggest` пропускает принятый текст через `sanitizeInput` (управляющие/escape-последовательности
  вырезаются), а `SetText` ставит курсор в конец текста; добавлены тесты `TestSuggestFilesControlRunes`,
  `TestApplySuggestSanitizesControlRunes`, `TestEditorCursorOffset`, вторая строка в
  `TestFullscreenFileRefs` и файл с управляющими символами (не Windows) в `TestFileCandidates`.

### English
- **`@file` popup** (`internal/interfaces/tui/suggest.go`): new `suggestFiles` mode; `Suggest.Update` delegates
  to `UpdateAt(text, cursor, argFn, files)`, where `cursor` is a rune offset (`Editor.CursorOffset()` in
  `editor.go`) and the `files` provider is called lazily — only when the cursor is inside a token starting
  with `@` at a whitespace boundary (the token start scans back to whitespace; the first rune must be `@`, so
  `user@host` does not match); query = `token[1:cursor]` lowercased; `tokenEnd` covers non-space characters
  after the cursor; an empty query keeps the provider order and stops at 100, a non-empty one is sorted by
  `fuzzyMatch` (prefix 2 → subsequence 1), then shorter path, lowercased lexical, original path;
  `suggestFilesLimit = 100`, paths with spaces/control characters are skipped; `Apply` replaces the whole token:
  `text[:tokenStart] + "@" + path + " " + text[tokenEnd:]`. Slash-command priority applies only to a
  single-line text starting with `/` (e.g. `/use @ma` is a command argument); multiline text (`/help\n@ma`)
  is handled as a file token.
- **File sources and cache** (`internal/interfaces/tui/app.go`): `updateSuggest` passes the editor cursor and
  `fileCandidates`; roots are the explicit runtime workspace (`--workspace`/`ARES_WORKSPACE`) first, then the
  session's effective workspaces (deduplicated, case-insensitive on Windows); with no roots —
  `rt.Workspace`, and if it is empty — `rt.RootDir`; `filepath.WalkDir` skips `.git`/`node_modules` directories, non-regular files
  (symlinks/junctions etc.) and paths with spaces/control characters; files of the first root use relative forward-slash paths,
  other roots use absolute forward-slash paths; at most 2000 files are collected; the result is sorted
  case-insensitively by path and cached per root list for 3 s (`fileCandidateTTL`).
- **Keys**: Up/Down select in the popup, Enter/Tab insert `@<path> ` (Enter with an open popup does not send
  the turn; the whole token is replaced), Esc closes; the line-based TUI has no popup. `@path` is plain
  message text visible to the agent.
- **Tests and docs**: `internal/interfaces/tui/suggest_files_test.go` (`TestSuggestFilesTokens`,
  `TestSuggestFilesControlRunes`, `TestApplySuggestSanitizesControlRunes`, `TestEditorCursorOffset`,
  `TestSuggestFilesFilter`, `TestSuggestFilesSlashPriority`, `TestFileCandidates`, `TestFullscreenFileRefs`);
  updated `readme.md` (RU + EN: the fullscreen TUI section and "Based on Pi" / «Основа — Pi») and `AGENTS.md`.
- **Post-review fixes**: candidates with spaces or control characters (`hasSpaceOrControlRune`) are filtered
  both in `updateFiles` and in `fileCandidates`; roots are normalized with `filepath.Clean` before dedup/cache
  key, `.git`/`node_modules` are skipped case-insensitively (`EqualFold`); `applySuggest` passes the accepted
  text through `sanitizeInput` (escape/control sequences stripped), and `SetText` moves the cursor to the end
  of the text; added `TestSuggestFilesControlRunes`, `TestApplySuggestSanitizesControlRunes`,
  `TestEditorCursorOffset`, a second-line case in `TestFullscreenFileRefs` and a control-character filename
  (non-Windows) case in `TestFileCandidates`.

---

## 2026-12-25 — Веб-интерфейс: настройки провайдера, модели и размышлений
## 2026-12-25 — Web UI: provider, model and thinking settings

### Русский
- **API настроек** (`internal/interfaces/web/web.go`): `GET /api/settings` возвращает
  `{provider, model, base_url (маскируется `security.MaskURL`), reasoning_effort, primary, preset_id,
  providers, models_error?}` (`preset_id` — совпадение через `providers.MatchIn` по разрешённым
  провайдеру/base URL основной роли, `""` если нет); `providers` — список для пикера из встроенных
  пресетов + `models.json` без `custom` и
  провайдеров с пустым base URL, элементы `{id, name, api, base_url (маскируется), default_model,
  needs_key, has_key, models: [{id, desc}]}` (`has_key` — есть ли непустой `apiKey` провайдера из
  `models.json`; API-ключи никогда не отдаются); при ошибке `providers.Load` список строится из
  `Presets()`, а в `models_error` — локализованная ошибка (`web.error.modelsLoad`, секреты/URL
  маскируются). `POST /api/settings` принимает опциональные `preset`, `provider`, `model`, `base_url`,
  `reasoning_effort` и `session_id`: нужно хотя бы одно поле настроек (`web.error.noFields`); `preset` —
  id из списка `providers` (trim, без учёта регистра; `custom`/пустой base URL не допускаются;
  неизвестный → `web.error.preset`) — дефолты для `ARES_PROVIDER`/`ARES_BASE_URL`, явные
  `provider`/`base_url` важнее, `apiKey` из `models.json` не применяется; `model` trim
  непустой (`web.error.modelRequired`); `provider` trim/lower `openai`|`anthropic` (`web.error.provider`);
  `base_url` trim: `""` удаляет `ARES_BASE_URL`, иначе валидный http(s)-URL с хостом и без концевых `/`
  (`web.error.baseURL`); `reasoning_effort` trim/lower `low`|`medium`|`high` или
  `off`/`none`/`unset`/`""` (удаляет ключ) (`web.error.level`); невалидный JSON → 400, тело > 1 МБ → 413,
  неизвестный `session_id` → 404 (`web.error.sessionNotFound`). Валидация и проверка сессии выполняются до
  проверки занятости. Сохранение идёт через `PersistSettings` одним вызовом; при указанной сессии в её
  активную ветку пишутся `model_change` (при изменении preset/provider/model/base_url: провайдер и base
  URL — разрешённые значения основной роли `Roles.PrimaryRole()`, модель — запрошенная, а если `model` не
  передан, `ARES_MODEL` не пишется и запись берёт разрешённую модель основной роли) и/или
  `thinking_level_change` (пустой уровень при снятии); ошибка записи в сессию → 500, но
  глобальные настройки остаются сохранены (без отката). Ответ `POST` — той же формы, что `GET`. Неверный
  метод → 405 с `Allow: GET, POST`. Новые ключи i18n (en/ru): `web.error.busy`, `web.error.noFields`,
  `web.error.modelRequired`, `web.error.provider`, `web.error.baseURL`, `web.error.level`,
  `web.error.modelsLoad`, `web.error.preset`.
- **Конкурентность** (`settingsMu`, `activeTurns`, `beginTurn`/`endTurn`, `settingsSnapshot`,
  `runtimeSnapshot`): запись настроек и активные ходы взаимоисключающие — `handleMessages` берёт
  `beginTurn`/`endTurn` сразу после `acquireTurn` (глобальный счётчик), `POST /api/settings` под
  `settingsMu` при `activeTurns > 0` отвечает 409 `web.error.busy` (валидация выполняется раньше),
  `GET /api/settings`, пути knowledge, создание сессии и проверка роли в ходе читают снимок
  `runtimeSnapshot` (конфиг, primary, workspace, разрешённые провайдер/base URL/модель primary-роли) под
  тем же мьютексом; `GET` во время хода разрешён (без ложного 409); записи в сессию добавляются в той же
  критической секции.
- **UI** (`internal/interfaces/web/static/index.html`, `app.js`, `style.css`): панель «Настройки» в
  сайдбаре (`#toggle-settings`, `#settings-panel`, `#settings-current`) с селектами провайдера, модели и
  размышлений (`#settings-provider`, `#settings-model`, `#settings-thinking` и подписи); выбор провайдера
  обновляет список моделей (модели провайдера + текущая + «Своя модель…» через `window.prompt`), текущий
  провайдер определяется по `preset_id` (иначе API + маскированный `base_url`), выбор модели отправляет
  `POST /api/settings` с `session_id` текущей сессии и `{preset: <id>, model}` (без обратной передачи
  маскированного URL; на несовпавшем с пресетом эндпоинте без явной смены провайдера — только `{model}`),
  выбор размышлений отправляет
  `reasoning_effort`; при ошибке сохранения — сообщение и перезагрузка настроек; во время хода селекты и
  кнопка панели отключены; при `models_error` ошибка показывается, встроенные пресеты работают; новые
  ключи DICT en/ru: `settings`, `settingsProvider`, `settingsModel`, `settingsThinking`, `thinkingUnset`,
  `thinkingLow`, `thinkingMedium`, `thinkingHigh`, `customModel`; стиль `.panel-body`.
- **Тесты и документация**: `internal/interfaces/web/web_test.go` (`TestSettingsGetAPI`,
  `TestSettingsPresetID`, `TestSettingsPostAPI` включая preset/omittedModelKeepsModel,
  `TestSettingsBusyWhileTurnRuns`, `TestSettingsGetConcurrentWithPost` включая GET knowledge и POST
  sessions, обновлённые
  статические проверки `TestStaticHealthAndTraversal` (preset_id, `payload.preset = provider.id`) и
  `TestMethodNotAllowedAllowAndSecurityHeaders` с `Allow: GET, POST` для `/api/settings`); обновлены
  `readme.md` (RU + EN: «Веб-интерфейс» / "Web UI", «Основа — Pi» / "Based on Pi") и `AGENTS.md`.
- **Пост-ревью исправления**: добавлены `preset_id` в `GET /api/settings` (по `MatchIn` разрешённых
  primary-роли provider/base URL) и поле `preset` в `POST` (дефолты provider/base_url, явные поля важнее,
  неизвестный пресет → 400 `web.error.preset`, `apiKey` пресета не сохраняется); опущенный `model` больше
  не пишет `ARES_MODEL`, а запись `model_change` берёт разрешённую модель primary-роли; чтения
  изменяемых полей рантайма переведены на `runtimeSnapshot` (`GET /api/settings`, knowledge, создание
  сессии, проверка роли в ходе), `beginTurn` вызывается сразу после `acquireTurn`; UI определяет текущего
  провайдера по `preset_id` (fallback API + маскированный base_url) и шлёт `{preset: <id>, model}` без
  замаскированного URL; новые тесты `TestSettingsPresetID`, `omittedModelKeepsModel`, расширенный
  `TestSettingsGetConcurrentWithPost` и ключ `web.error.preset`. При выборе модели/своей модели на
  несовпавшем с пресетом эндпоинте (`preset_id` пуст) без ручной смены провайдера UI шлёт только
  `{model}` (свой base URL не переключается незаметно), а `{preset: <id>, model}` — только при явном
  выборе провайдера или если эндпоинт уже совпадал с пресетом (`state.settingsProviderTouched`
  сбрасывается при загрузке и успешном сохранении).

### English
- **Settings API** (`internal/interfaces/web/web.go`): `GET /api/settings` returns
  `{provider, model, base_url (masked by `security.MaskURL`), reasoning_effort, primary, preset_id,
  providers, models_error?}` (`preset_id` — `providers.MatchIn` over the resolved primary-role provider/base
  URL, `""` if unmatched); `providers` is the picker list from built-in presets + `models.json` without
  `custom` and
  providers with an empty base URL, items `{id, name, api, base_url (masked), default_model, needs_key,
  has_key, models: [{id, desc}]}` (`has_key` — whether the provider has a non-empty `apiKey` from
  `models.json`; API keys are never returned); when `providers.Load` fails the list is built from
  `Presets()` and `models_error` carries the localized error (`web.error.modelsLoad`, secrets/URLs masked).
  `POST /api/settings` accepts optional `preset`, `provider`, `model`, `base_url`, `reasoning_effort` and
  `session_id`: at least one settings field is required (`web.error.noFields`); `preset` — an id from the
  `providers` list (trimmed, case-insensitive; `custom`/empty base URL excluded; unknown →
  `web.error.preset`) — supplies defaults for `ARES_PROVIDER`/`ARES_BASE_URL`, explicit `provider`/`base_url`
  win, a `models.json` `apiKey` is not applied; `model` trimmed non-empty
  (`web.error.modelRequired`); `provider` trimmed/lowercased `openai`|`anthropic` (`web.error.provider`);
  `base_url` trimmed: `""` deletes `ARES_BASE_URL`, otherwise a valid http(s) URL with a host and trailing
  `/` stripped (`web.error.baseURL`); `reasoning_effort` trimmed/lowercased `low`|`medium`|`high` or
  `off`/`none`/`unset`/`""` (deletes the key) (`web.error.level`); bad JSON → 400, body > 1 MB → 413, unknown
  `session_id` → 404 (`web.error.sessionNotFound`). Validation and the session lookup run before the busy
  check. Saving goes through `PersistSettings` in one call; with a session, `model_change` (when
  preset/provider/model/base_url changed: provider and base URL are the resolved primary-role values from
  `Roles.PrimaryRole()`, the model is the requested one, and when `model` is omitted `ARES_MODEL` is not
  written and the entry takes the resolved primary-role model) and/or
  `thinking_level_change` (empty level when unset) are appended to its active branch; an entry write failure
  → 500, but the global settings stay saved (no rollback). The `POST` response has the same shape as `GET`.
  A wrong method → 405 with `Allow: GET, POST`. New i18n keys (en/ru): `web.error.busy`,
  `web.error.noFields`, `web.error.modelRequired`, `web.error.provider`, `web.error.baseURL`,
  `web.error.level`, `web.error.modelsLoad`, `web.error.preset`.
- **Concurrency** (`settingsMu`, `activeTurns`, `beginTurn`/`endTurn`, `settingsSnapshot`,
  `runtimeSnapshot`): settings writes
  and active turns are mutually exclusive — `handleMessages` calls `beginTurn`/`endTurn` right after
  `acquireTurn` (a global counter), `POST /api/settings` under `settingsMu` replies 409 `web.error.busy` while
  `activeTurns > 0` (validation runs earlier), `GET /api/settings`, the knowledge paths, session creation
  and the in-turn role check read a `runtimeSnapshot` (config, primary, workspace, resolved primary-role
  provider/base URL/model) under the same mutex; `GET` is allowed during a turn (no false 409); session
  entries are appended inside the same
  critical section.
- **UI** (`internal/interfaces/web/static/index.html`, `app.js`, `style.css`): the sidebar "Settings" panel
  (`#toggle-settings`, `#settings-panel`, `#settings-current`) with provider, model and thinking selects
  (`#settings-provider`, `#settings-model`, `#settings-thinking` and their labels); choosing a provider
  refreshes the model list (provider models + current model + "Custom model…" via `window.prompt`); the
  current provider is determined by `preset_id` (falling back to the API plus the masked `base_url`);
  choosing a model POSTs `/api/settings` with the current session's `session_id` and `{preset: <id>, model}`
  (no masked URL is sent back; on an endpoint not matching a preset without an explicit provider change —
  only `{model}`); changing thinking sends `reasoning_effort`; on a
  save error an error is shown and settings are reloaded; while a turn runs the selects and the panel toggle
  are disabled; a `models_error` is shown and built-in presets keep working; new DICT keys en/ru: `settings`,
  `settingsProvider`, `settingsModel`, `settingsThinking`, `thinkingUnset`, `thinkingLow`, `thinkingMedium`,
  `thinkingHigh`, `customModel`; `.panel-body` style.
- **Tests and docs**: `internal/interfaces/web/web_test.go` (`TestSettingsGetAPI`, `TestSettingsPresetID`,
  `TestSettingsPostAPI` incl. preset/omittedModelKeepsModel,
  `TestSettingsBusyWhileTurnRuns`, `TestSettingsGetConcurrentWithPost` incl. GET knowledge and POST
  sessions, updated static checks in
  `TestStaticHealthAndTraversal` (preset_id, `payload.preset = provider.id`) and
  `TestMethodNotAllowedAllowAndSecurityHeaders` with `Allow: GET, POST`
  for `/api/settings`); updated `readme.md` (RU + EN: "Web UI" / «Веб-интерфейс», "Based on Pi" / «Основа —
  Pi») and `AGENTS.md`.
- **Post-review fixes**: added `preset_id` to `GET /api/settings` (`MatchIn` over the resolved primary-role
  provider/base URL) and the `preset` field to `POST` (provider/base_url defaults, explicit fields win,
  unknown preset → 400 `web.error.preset`, preset `apiKey` not persisted); an omitted `model` no longer
  writes `ARES_MODEL` and the `model_change` entry takes the resolved primary-role model; mutable runtime
  reads moved to `runtimeSnapshot` (`GET /api/settings`, knowledge, session creation, in-turn role check)
  and `beginTurn` runs right after `acquireTurn`; the UI picks the current provider via `preset_id`
  (fallback API + masked base URL) and sends `{preset: <id>, model}` without the masked URL; new
  `TestSettingsPresetID`, `omittedModelKeepsModel`, extended `TestSettingsGetConcurrentWithPost` and the
  `web.error.preset` key. When a model/custom model is chosen on an endpoint not matching a preset
  (`preset_id` empty) without a manual provider change, the UI sends only `{model}` (a custom base URL is
  not silently switched), while `{preset: <id>, model}` is sent only on an explicit provider choice or when
  the endpoint already matched a preset (`state.settingsProviderTouched` is reset on load and a successful
  save).

---

## 2026-12-25 — Веб-интерфейс: поиск сессий, ссылки/метаданные, переименование и удаление
## 2026-12-25 — Web UI: session search, links/metadata, rename and delete

### Русский
- **Поиск сессий `q`** (`internal/interfaces/web/web.go`): `GET /api/sessions` поддерживает опциональный
  фильтр `q`: значение trim + lower, регистронезависимый поиск подстроки по заголовку, id, проекту и
  `task_id` сессии, а также по заголовку/`source_ref`/`source` связанной задачи (`TaskForSession`);
  применяется после `SearchSessions`/`ListSessions` и фильтра `role`, складывается по И с
  `workspace`/`project`/`task`/`role`; пустой/пробельный `q` игнорируется, пустой результат — `[]`.
- **Переименование `PATCH /api/sessions/:id`** (`renameSession`): тело `{title}`; trim, пустой/пробельный
  заголовок → 400 `web.error.titleRequired`, секреты редактируются (`security.Redact`), обрезка до 200 рун
  (`maxTitleLen`), невалидный JSON → 400 `web.error.badJSON`, неизвестная сессия → 404
  `web.error.sessionNotFound`, тело больше 1 МБ → 413; ответ `{session}`; меняются только заголовок и
  `updated_at` (`Storage.RenameSession`), сообщения/записи сохраняются. Неверный метод для
  `/api/sessions/:id` → 405 с `Allow: GET, PATCH, DELETE`. Новый ключ i18n `web.error.titleRequired` (en/ru).
- **UI** (`internal/interfaces/web/static/index.html`, `app.js`, `style.css`): поле поиска в сайдбаре
  `#session-search` (debounce 250 мс → `GET /api/sessions?q=...`); строки сессий показывают связи
  (проект, id задачи, число workspaces) с локализованными подписями; шапка чата (`#chat-header-text`,
  `#chat-actions`, `#chat-meta`) — `заголовок · id · роль`, кнопки «Переименовать» (`window.prompt` →
  `PATCH`) и «Удалить» (`window.confirm` → `DELETE`, каскадное удаление субагентских сессий, очистка
  текущего выбора/сообщений/streaming/метаданных и перезагрузка списка) и метаданные выбранной сессии
  (связанная задача с заголовком/статусом, эффективные проекты и workspaces); ошибки операций — в баре
  ошибок; стиль `.btn.danger`; новые ключи DICT en/ru: `searchPlaceholder`, `rename`, `renamePrompt`,
  `delete`, `deleteConfirm`, `task`, `project`, `workspaces`.
- **Тесты и документация**: `internal/interfaces/web/web_test.go` (`TestRenameSessionAPI` — PATCH/trim/
  redact/лимит 200 рун/сохранение сообщений/400/404/413/ru-локализация; `TestSessionsSearchQuery` — `q`
  по всем полям, AND, пробелы, пустой результат; `TestMethodNotAllowedAllowAndSecurityHeaders` —
  `Allow: GET, PATCH, DELETE` для `/api/sessions/:id`; `TestStaticHealthAndTraversal` — id/элементы
  index.html и маркеры app.js без `innerHTML`); обновлены `readme.md` (RU + EN: «Веб-интерфейс» /
  "Web UI", поиск сессий) и `AGENTS.md`.

### English
- **Session search `q`** (`internal/interfaces/web/web.go`): `GET /api/sessions` supports the optional
  `q` filter: the value is trimmed + lowercased and matched as a case-insensitive substring over the session
  title, id, project and `task_id`, and the linked task's title/`source_ref`/`source` (`TaskForSession`);
  applied after `SearchSessions`/`ListSessions` and the `role` filter, ANDed with
  `workspace`/`project`/`task`/`role`; an empty/whitespace `q` is ignored, an empty result is `[]`.
- **Rename `PATCH /api/sessions/:id`** (`renameSession`): body `{title}`; trim, an empty/whitespace title →
  400 `web.error.titleRequired`, secrets redacted (`security.Redact`), cut to 200 runes (`maxTitleLen`), bad
  JSON → 400 `web.error.badJSON`, unknown session → 404 `web.error.sessionNotFound`, a body over 1 MB → 413;
  response `{session}`; only the title and `updated_at` change (`Storage.RenameSession`), messages/entries
  are preserved. A wrong method on `/api/sessions/:id` → 405 with `Allow: GET, PATCH, DELETE`. New i18n key
  `web.error.titleRequired` (en/ru).
- **UI** (`internal/interfaces/web/static/index.html`, `app.js`, `style.css`): sidebar search field
  `#session-search` (250 ms debounce → `GET /api/sessions?q=...`); session rows show links (project, task
  id, workspaces count) with localized labels; the chat header (`#chat-header-text`, `#chat-actions`,
  `#chat-meta`) shows `title · id · role`, the "Rename" (`window.prompt` → `PATCH`) and "Delete"
  (`window.confirm` → `DELETE`, cascading subagent sessions, clearing the current selection/messages/
  streaming/metadata and reloading the list) buttons, and the selected session metadata (linked task
  title/status, effective projects and workspaces); operation errors go to the error bar; `.btn.danger`
  style; new DICT keys en/ru: `searchPlaceholder`, `rename`, `renamePrompt`, `delete`, `deleteConfirm`,
  `task`, `project`, `workspaces`.
- **Tests and docs**: `internal/interfaces/web/web_test.go` (`TestRenameSessionAPI` — PATCH/trim/redact/
  200-rune limit/messages preserved/400/404/413/ru localization; `TestSessionsSearchQuery` — `q` over all
  fields, AND, whitespace, empty result; `TestMethodNotAllowedAllowAndSecurityHeaders` — `Allow: GET, PATCH,
  DELETE` for `/api/sessions/:id`; `TestStaticHealthAndTraversal` — index.html ids/elements and app.js
  markers without `innerHTML`); updated `readme.md` (RU + EN: "Web UI" / «Веб-интерфейс», session search)
  and `AGENTS.md`.

---

## 2026-12-25 — RPC-команды управления сессией и флаги `run` (`--continue`, `--name`, `--fork`, `--no-session`)
## 2026-12-25 — RPC session-control commands and `run` flags (`--continue`, `--name`, `--fork`, `--no-session`)

### Русский
- **Новые RPC-команды** (`internal/cli/rpc.go`): в `ares rpc` добавлены типы запросов
  `set_model`, `set_thinking_level`, `compact`, `get_messages`, `clone`, `fork` (поля запроса:
  `id?`, `type`, `message?`, `title?`, `model?`, `provider?`, `base_url?`, `level?`, `instructions?`,
  `session_id?`, `entry_id?`). `set_model {provider?, model, base_url?}`: `model` обязателен (trim);
  `provider`, если указан, — только `openai`|`anthropic` (trim, без учёта регистра); `base_url` — валидный
  http(s)-URL с хостом (trim, концевые `/` убираются) или пустая строка (удаляет `ARES_BASE_URL`); сохраняет
  через `PersistSettings` (опущенные поля не меняются), при активной сессии дописывает `model_change` в её
  активную ветку, ответ `{provider, model, base_url (маскируется), session_entry}`. `set_thinking_level
  {level}`: `low|medium|high` пишут `ARES_REASONING_EFFORT`, `off|none|unset|""` (и отсутствующий `level`)
  удаляют ключ, иное — ошибка; при активной сессии пишет `thinking_level_change`, ответ `{level,
  session_entry}` (`level` — нормализованный, `""` при снятии). Если запись в сессию
  (`AddModelChange`/`AddThinkingLevelChange`) не удалась уже после успешного `PersistSettings`, ответ
  `success:false` с отредактированной ошибкой, глобальные настройки остаются сохранены и не откатываются.
  `compact {instructions?}` — синхронное `CompactSession` текущей сессии (нужна активная сессия), ответ
  `{summary, tokens_before, tokens_after, removed_messages, kept_messages, first_kept_id}`.
  `get_messages {session_id?}` — сообщения текущей или указанной сессии (`{session_id, messages}`, пустой
  список — `[]`; без сессии/неизвестная сессия — ошибка). `clone {}` и `fork {entry_id}` создают копию
  (`CloneSession`/`ForkSession` текущей сессии) и делают её новой текущей сессией, ответ `{session_id,
  title}` (`fork` требует непустой `entry_id`; неизвестная запись — ошибка). `get_state` теперь отдаёт также
  `reasoning_effort`. Пока идёт потоковый ход `prompt`, `set_model`/`set_thinking_level`/`compact`/`clone`/
  `fork` отвечают `busy`, а `get_state`/`get_messages` разрешены. Новый `AgentSystem` создаётся на каждый
  `prompt`, поэтому `set_model`/`set_thinking_level` применяются со следующего хода. Ошибки редактируются
  (`security.Redact`), URL маскируются (`security.MaskURL`).
- **Новые флаги `ares run`** (`internal/cli/cli.go`): значения флагов принимаются как `--flag value` и
  `--flag=value`. `--continue` — продолжить последнюю обновлённую сессию основной роли (первая подходящая
  в `ListSessions`, ошибка `cli.error.continueNone`, если её нет; новая задача не создаётся); конфликт с
  `--session`. `--name <title>` — заголовок новой сессии/клона и задачи (trim, пустое значение — ошибка,
  `security.Redact`, обрезка до 200 рун); конфликт с `--session`/`--continue`, сочетается с `--fork`.
  `--fork <session-id>` — клонировать сессию основной роли (`CloneSession`, вся активная ветка) и работать
  в клоне с новой задачей; ошибки для неизвестной сессии (`cli.error.sessionNotFound`) и сессии другой роли
  (`cli.error.sessionRole`); конфликт с `--session`/`--continue`. `--no-session` — эфемерный прогон без
  сессии/задачи/сообщений/usage в хранилище (конфликты с `--session`/`--continue`/`--fork`/`--name`): в
  текстовом режиме баннер показывает `-` вместо id и заголовка сессии, сводка usage не печатается; в
  `--mode json` строка `session` выходит с пустыми `id`/`title`/`timestamp` и ролью основной роли; конфликты
  флагов сообщаются через `cli.error.conflict`.
- **Эфемерный режим в агенте** (`internal/agent/system.go`, `RunOptions.Ephemeral`): сессия создаётся
  только в памяти (пустой `SessionID`, заголовок из `Title`/текста задачи, роль), история пуста,
  `maybeAutoCompact` не вызывается, запись сообщений и usage отключена (`OnMessage`/`OnUsage` — no-op),
  `RunOutcome.SessionID` и `ToolContext.SessionID` пусты, восстановление переполнения отклоняет пустой id
  сессии (`agent.recovery.noSession`); делегированные субагенты по-прежнему создают дочерние сессии в
  хранилище (с пустым `parent_session_id`).
- **Пост-ревью исправления**: `set_model` и запись `model_change` в RPC используют разрешённую
  конфигурацию основной роли (`Roles.PrimaryRole()`): провайдер и base URL — из неё (поэтому при
  `provider=anthropic` без `ARES_BASE_URL` это `https://api.anthropic.com`, а role-level base URL из
  env/roles.json учитывается), модель — запрошенная (trim); те же разрешённые значения записывают
  `model_change` в TUI `/model` (`recordModelChange` в полноэкранном режиме и `/model` в построчном,
  `internal/interfaces/tui/menu.go`, `tui.go`), тогда как `/login` по-прежнему пишет значения мастера.
  RPC `clone` на сессии без записей возвращает локализованную `rpc.error.emptySession`, `fork` с
  `entry_id` не из активной ветки — `rpc.error.entryNotFound` (без сырого текста хранилища). В `ares run`
  `--fork` проверяет текст задачи и `--task-file` до клонирования (отсутствующий/нечитаемый файл — ошибка до
  клонирования; пустой итоговый текст задачи, например пустой `--task-file` без позиционного уточнения, —
  `cli.error.taskRequired`; клон в обоих случаях не создаётся), `--fork` на пустой сессии основной роли — `cli.error.emptySession`,
  `--no-session` с пустым/пробельным текстом задачи (включая пустой `--task-file`) — `cli.error.taskRequired`,
  а конфликты флагов проверяются раньше проверки значения `--name` (например, `--name "" --session x`
  сообщает конфликт).
- **i18n, тесты и документация**: обновлены `cli.help` (en/ru) — новые флаги `run` и RPC-команды; новые
  ключи `cli.error.conflict`, `cli.error.continueNone`, `cli.error.emptySession`, `rpc.error.modelRequired`,
  `rpc.error.provider`, `rpc.error.baseURL`, `rpc.error.level`, `rpc.error.noSession`,
  `rpc.error.entryRequired`, `rpc.error.emptySession`, `rpc.error.entryNotFound`; тесты
  `internal/cli/rpc_test.go` (`TestRPCSetModelAndThinkingLevel`, `TestRPCSetModelProviderDefaultBaseURL`,
  `TestRPCSetModelRoleBaseURL`, `TestRPCSetModelAppliesToNextPrompt`,
  `TestRPCNewCommandsBusyWhileStreaming`, `TestRPCCompactMessagesCloneFork` — включая сбой записи
  `model_change` при сохранённой глобальной настройке, пустую сессию для `clone`/`fork` и
  `entryNotFound`), `internal/cli/modes_test.go` (`TestRunContinueFlag`, `TestRunNameAndForkFlags` —
  включая `--fork` с отсутствующим `--task-file` без создания клона, `--fork --project`, пустую сессию
  для `--fork` и конфликт `--name ""` + `--session`, `TestRunNoSessionEphemeral` — включая пустой и
  непустой `--task-file`), `internal/agent/system_ephemeral_test.go` (`TestRunEphemeralNoStorageWrites`),
  `internal/interfaces/tui/session_settings_test.go` (`TestRecordModelChangeUsesResolvedRoleBaseURL`,
  `TestLineModeModelChangeUsesResolvedRoleBaseURL`); обновлены `readme.md` (RU + EN: разделы «RPC-режим
  (`ares rpc`)» / "RPC mode (`ares rpc`)" и «Запуск: `--continue`, `--name`, `--fork`, `--no-session`» /
  "Run flags: `--continue`, `--name`, `--fork`, `--no-session`", обзоры команд и «Основа — Pi» /
  "Based on Pi"), `AGENTS.md`.

### English
- **New RPC commands** (`internal/cli/rpc.go`): `ares rpc` gained request types `set_model`,
  `set_thinking_level`, `compact`, `get_messages`, `clone`, `fork` (request fields: `id?`, `type`,
  `message?`, `title?`, `model?`, `provider?`, `base_url?`, `level?`, `instructions?`, `session_id?`,
  `entry_id?`). `set_model {provider?, model, base_url?}`: `model` is required (trimmed); `provider`, when
  given, only `openai`|`anthropic` (trimmed, case-insensitive); `base_url` is a valid http(s) URL with a host
  (trimmed, trailing `/` stripped) or an empty string (deletes `ARES_BASE_URL`); persists via
  `PersistSettings` (omitted fields stay unchanged), with an active session appends `model_change` to its
  active branch, reply `{provider, model, base_url (masked), session_entry}`. `set_thinking_level {level}`:
  `low|medium|high` write `ARES_REASONING_EFFORT`, `off|none|unset|""` (and an omitted `level`) delete the
  key, anything else is an error; with an active session writes `thinking_level_change`, reply `{level,
  session_entry}` (`level` normalized, `""` when unset). If the session entry write
  (`AddModelChange`/`AddThinkingLevelChange`) fails after a successful `PersistSettings`, the reply is
  `success:false` with the redacted error; the global settings stay saved and are not rolled back.
  `compact {instructions?}` — synchronous `CompactSession` of the current session (requires an active
  session), reply `{summary, tokens_before, tokens_after, removed_messages, kept_messages, first_kept_id}`.
  `get_messages {session_id?}` — messages of the current or the given session (`{session_id, messages}`,
  empty list — `[]`; no session/unknown session — error). `clone {}` and `fork {entry_id}` create a copy
  (`CloneSession`/`ForkSession` of the current session) and make it the new current session, reply
  `{session_id, title}` (`fork` requires a non-empty `entry_id`; an unknown entry is an error). `get_state`
  now also returns `reasoning_effort`. While a streaming `prompt` turn is running,
  `set_model`/`set_thinking_level`/`compact`/`clone`/`fork` reply `busy`, while `get_state`/`get_messages`
  are allowed. A new `AgentSystem` is created for every `prompt`, so `set_model`/`set_thinking_level` apply
  from the next turn. Errors are redacted (`security.Redact`), URLs are masked (`security.MaskURL`).
- **New `ares run` flags** (`internal/cli/cli.go`): flag values accept both `--flag value` and
  `--flag=value`. `--continue` — continue the most recently updated primary-role session (the first match in
  `ListSessions`, error `cli.error.continueNone` when none; no new task is created); conflicts with
  `--session`. `--name <title>` — the title of a new session/clone and its task (trimmed, empty value is an
  error, `security.Redact`, cut to 200 runes); conflicts with `--session`/`--continue`, works with `--fork`.
  `--fork <session-id>` — clone a primary-role session (`CloneSession`, the whole active branch) and run in
  the clone with a new task; errors for an unknown session (`cli.error.sessionNotFound`) and a session of
  another role (`cli.error.sessionRole`); conflicts with `--session`/`--continue`. `--no-session` —
  ephemeral run with no session/task/messages/usage in storage (conflicts with
  `--session`/`--continue`/`--fork`/`--name`): in text mode the banner shows `-` instead of the session id
  and title and no usage summary is printed; in `--mode json` the `session` line has an empty `id`/`title`/
  `timestamp` and the primary role; flag conflicts are reported via `cli.error.conflict`.
- **Ephemeral mode in the agent** (`internal/agent/system.go`, `RunOptions.Ephemeral`): the session is
  in-memory only (empty `SessionID`, title from `Title`/the task text, role set), history stays empty,
  `maybeAutoCompact` is not called, message and usage writes are disabled (`OnMessage`/`OnUsage` are no-ops),
  `RunOutcome.SessionID` and `ToolContext.SessionID` stay empty, overflow recovery rejects the empty session
  id (`agent.recovery.noSession`); delegated subagents still create child sessions in storage (with an empty
  `parent_session_id`).
- **Post-review fixes**: `set_model` and the RPC `model_change` entry use the resolved primary-role
  configuration (`Roles.PrimaryRole()`): provider and base URL come from it (so `provider=anthropic` without
  `ARES_BASE_URL` gives `https://api.anthropic.com`, and a role-level base URL from env/roles.json is
  respected), model is the requested trimmed model; the same resolved values are written to `model_change`
  by the TUI `/model` (`recordModelChange` in fullscreen and line-mode `/model`,
  `internal/interfaces/tui/menu.go`, `tui.go`), while `/login` still records the wizard's values. RPC
  `clone` on a session without entries returns the localized `rpc.error.emptySession`, `fork` with an
  `entry_id` not on the active branch — `rpc.error.entryNotFound` (no raw storage error). In `ares run`
  `--fork` validates the task text and `--task-file` before cloning (a missing/unreadable file fails before
  cloning; an empty resulting task text, e.g. an empty `--task-file` without a positional clarification, is
  `cli.error.taskRequired`; no clone is created in either case), `--fork` on an empty primary-role session — `cli.error.emptySession`,
  `--no-session` with empty/whitespace task text (including an empty `--task-file`) — `cli.error.taskRequired`,
  and flag conflicts are checked before `--name` value validation (e.g. `--name "" --session x` reports the
  conflict).
- **i18n, tests and docs**: updated `cli.help` (en/ru) — new `run` flags and RPC commands; new keys
  `cli.error.conflict`, `cli.error.continueNone`, `cli.error.emptySession`, `rpc.error.modelRequired`,
  `rpc.error.provider`, `rpc.error.baseURL`, `rpc.error.level`, `rpc.error.noSession`,
  `rpc.error.entryRequired`, `rpc.error.emptySession`, `rpc.error.entryNotFound`; tests
  `internal/cli/rpc_test.go` (`TestRPCSetModelAndThinkingLevel`, `TestRPCSetModelProviderDefaultBaseURL`,
  `TestRPCSetModelRoleBaseURL`, `TestRPCSetModelAppliesToNextPrompt`,
  `TestRPCNewCommandsBusyWhileStreaming`, `TestRPCCompactMessagesCloneFork` — including the
  `model_change` write failure with the global setting kept, empty-session `clone`/`fork`, and
  `entryNotFound`), `internal/cli/modes_test.go` (`TestRunContinueFlag`, `TestRunNameAndForkFlags` —
  including `--fork` with a missing `--task-file` without creating a clone, `--fork --project`, empty-session
  `--fork`, and the `--name ""` + `--session` conflict, `TestRunNoSessionEphemeral` — including empty and
  non-empty `--task-file`), `internal/agent/system_ephemeral_test.go` (`TestRunEphemeralNoStorageWrites`),
  `internal/interfaces/tui/session_settings_test.go` (`TestRecordModelChangeUsesResolvedRoleBaseURL`,
  `TestLineModeModelChangeUsesResolvedRoleBaseURL`); updated `readme.md` (RU + EN: the "RPC mode (`ares
  rpc`)" / «RPC-режим (`ares rpc`)» and "Run flags: `--continue`, `--name`, `--fork`, `--no-session`" /
  «Запуск: `--continue`, `--name`, `--fork`, `--no-session`» sections, command overviews and "Based on Pi" /
  «Основа — Pi»), `AGENTS.md`.

---

## 2026-12-25 — Провайдеры из `models.json` и новые пресеты провайдеров
## 2026-12-25 — `models.json` providers and new provider presets

### Русский
- **Новые пресеты провайдеров** (`internal/providers/providers.go`): добавлены `google` (Google Gemini,
  OpenAI-совместимый endpoint `https://generativelanguage.googleapis.com/v1beta/openai`, модель по умолчанию
  `gemini-2.5-flash`), `groq` (`https://api.groq.com/openai/v1`, `llama-3.3-70b-versatile`), `mistral`
  (`https://api.mistral.ai/v1`, `mistral-large-latest`) и `xai` (xAI (Grok), `https://api.x.ai/v1`,
  `grok-3`) — все с `API: "openai"`, `NeedsKey: true` и подсказкой `KeyHint`; порядок пресетов:
  deepseek, openai, anthropic, openrouter, google, groq, mistral, xai, ollama, lmstudio, custom.
  В `Provider` добавлено поле `APIKey` (разрешённый `apiKey` из `models.json`; у встроенных пусто, в UI не
  показывается), добавлены `MatchIn`/`ModelsForIn` (те же правила, что `Match`/`ModelsFor`, но по переданному
  списку провайдеров).
- **`models.json`** (`internal/providers/providers.go`, `providers.Load(settingsDir)`): необязательный файл
  `<каталог настроек>/models.json` (`{"providers": {<id>: {name, api, baseUrl, apiKey, needsKey, keyHint,
  defaultModel, models: [{id, desc}]}}}`). Тот же id, что у встроенного пресета, переопределяет только
  заданные непустые поля (`needsKey` — только если поле присутствует; непустой `models` заменяет встроенный
  список, пустой id модели пропускаются); новые провайдеры добавляются после встроенных и перед `custom`
  (отсортированы по id; `custom` всегда последний), требуют непустого `baseUrl`, по умолчанию `api` =
  `openai`, `name` = id, `needsKey` = `true`. Проверка: id по `^[a-z0-9][a-z0-9_-]{0,63}$`, `api` только
  `openai`/`anthropic`, иначе (или невалидный JSON / нет `baseUrl` у нового провайдера) — ошибка загрузки;
  неизвестные поля JSON игнорируются, пустой `providers` или отсутствие файла — встроенные пресеты.
  `apiKey` интерполируется при загрузке: `$NAME`/`${NAME}` из окружения процесса, `$$` → `$`,
  отсутствующая переменная → пустая строка, некорректные `$…` остаются как есть. Провайдеры — статичные
  справочные данные (без живого каталога моделей).
- **TUI `/model` и `/login` на загруженном списке** (`internal/interfaces/tui/menu.go`,
  `internal/interfaces/tui/tui.go`): `loadProviderList`/`providerList` загружают встроенные пресеты +
  `models.json`; при ошибке загрузки полноэкранные меню показывают локализованную `tui.providers.loadError`
  (текст ошибки маскируется) и работают на встроенных пресетах, а построчный `/model` печатает ошибку и
  тоже использует встроенные пресеты. `resolveModelArg` работает по загруженному списку (`MatchIn`/
  `ModelsForIn`, поиск id без учёта регистра), пикер `/model` показывает провайдеров/модели из
  `models.json` с пометками «текущая»/«по умолчанию». Выбор модели/провайдера с непустым `apiKey` провайдера
  (пикер, `/model preset/model` или модель текущего провайдера из списка) в той же транзакции
  `PersistSettings` пишет `AI_API_KEY` и удаляет `ARES_API_KEY`; «своя модель…» пишет только `ARES_MODEL`.
  `/login` работает по загруженному списку; пустой ввод ключа берёт `apiKey` провайдера (если непустой,
  `AI_API_KEY` + удаление `ARES_API_KEY`), `-` удаляет оба алиаса, введённый ключ важнее ключа провайдера;
  при `needsKey: false` шаг ключа пропускается, но непустой `apiKey` провайдера всё равно применяется.
- **i18n, тесты и документация**: ключ `tui.providers.loadError` (en/ru) в `internal/i18n/catalog.go`;
  `internal/providers/load_test.go` (`TestNewPresetsSanity`, `TestLoadMissingFileEqualsPresets`,
  `TestLoadInvalidJSON`, `TestLoadInvalidProviderID`, `TestLoadInvalidAPI`,
  `TestLoadNewProviderMissingBaseURL`, `TestLoadEmptyProvidersIsBuiltins`, `TestLoadOverridesBuiltin`,
  `TestLoadNewProvidersSortedBeforeCustom`, `TestLoadAPIKeyInterpolation`, `TestLoadReturnsFreshCopy`),
  обновлён `internal/providers/providers_test.go` (порядок пресетов), TUI
  `internal/interfaces/tui/providers_config_test.go` (`TestModelPickerCustomProviderFromModelsJSON`,
  `TestLoginCustomProviderAPIKey`, `TestModelsJSONOverrideBuiltinBaseURL`,
  `TestInvalidModelsJSONShowsErrorAndFallsBack`, `TestResolveModelArgWithLoadedList`); обновлены `readme.md`
  (RU + EN: пресеты провайдеров, раздел «Свои провайдеры и модели (`models.json`)» / «Custom providers and
  models (`models.json`)», `/model`, `/login`, «Основа — Pi» / "Based on Pi"), `AGENTS.md`.

### English
- **New provider presets** (`internal/providers/providers.go`): added `google` (Google Gemini, an
  OpenAI-compatible endpoint `https://generativelanguage.googleapis.com/v1beta/openai`, default model
  `gemini-2.5-flash`), `groq` (`https://api.groq.com/openai/v1`, `llama-3.3-70b-versatile`), `mistral`
  (`https://api.mistral.ai/v1`, `mistral-large-latest`) and `xai` (xAI (Grok), `https://api.x.ai/v1`,
  `grok-3`) — all with `API: "openai"`, `NeedsKey: true` and a `KeyHint`; preset order: deepseek, openai,
  anthropic, openrouter, google, groq, mistral, xai, ollama, lmstudio, custom. Added the `APIKey` field to
  `Provider` (the resolved `apiKey` from `models.json`; empty for built-ins, never shown in the UI) and
  `MatchIn`/`ModelsForIn` (same rules as `Match`/`ModelsFor` but over a given provider list).
- **`models.json`** (`internal/providers/providers.go`, `providers.Load(settingsDir)`): the optional
  `<settings dir>/models.json` file (`{"providers": {<id>: {name, api, baseUrl, apiKey, needsKey, keyHint,
  defaultModel, models: [{id, desc}]}}}`). The same id as a built-in preset overrides only the provided
  non-empty fields (`needsKey` only when present; a non-empty `models` replaces the built-in list, empty model
  ids are skipped); new providers are appended after the built-ins and before `custom` (sorted by id; `custom`
  always last) and require a non-empty `baseUrl`; defaults are `api` = `openai`, `name` = id, `needsKey` =
  `true`. Validation: id by `^[a-z0-9][a-z0-9_-]{0,63}$`, `api` only `openai`/`anthropic`; otherwise (or
  invalid JSON / a new provider without `baseUrl`) a load error. Unknown JSON fields are ignored; an empty
  `providers` or a missing file means built-in presets. `apiKey` is interpolated at load: `$NAME`/`${NAME}`
  from the process environment, `$$` → `$`, a missing variable → an empty string, malformed `$…` stays
  as-is. Providers are static lookup data (no live model catalog).
- **TUI `/model` and `/login` on the loaded list** (`internal/interfaces/tui/menu.go`,
  `internal/interfaces/tui/tui.go`): `loadProviderList`/`providerList` load built-in presets + `models.json`;
  on a load error the fullscreen menus show the localized `tui.providers.loadError` (the error text is masked)
  and work on built-in presets, while line-mode `/model` prints the error and also uses built-in presets.
  `resolveModelArg` works on the loaded list (`MatchIn`/`ModelsForIn`, case-insensitive id lookup), and the
  `/model` picker shows `models.json` providers/models with the "current"/"default" markers. Selecting a
  model/provider with a non-empty provider `apiKey` (picker, `/model preset/model` or a model of the current
  provider from the list) writes `AI_API_KEY` and deletes `ARES_API_KEY` in the same `PersistSettings`
  transaction; "custom…" writes only `ARES_MODEL`. `/login` works on the loaded list: an empty key input uses
  the provider `apiKey` (if non-empty; `AI_API_KEY` + `ARES_API_KEY` deleted), `-` deletes both aliases, a
  typed key wins over the provider key; for `needsKey: false` the key step is skipped, but a non-empty
  provider `apiKey` is still applied.
- **i18n, tests and docs**: the `tui.providers.loadError` key (en/ru) in `internal/i18n/catalog.go`;
  `internal/providers/load_test.go` (`TestNewPresetsSanity`, `TestLoadMissingFileEqualsPresets`,
  `TestLoadInvalidJSON`, `TestLoadInvalidProviderID`, `TestLoadInvalidAPI`,
  `TestLoadNewProviderMissingBaseURL`, `TestLoadEmptyProvidersIsBuiltins`, `TestLoadOverridesBuiltin`,
  `TestLoadNewProvidersSortedBeforeCustom`, `TestLoadAPIKeyInterpolation`, `TestLoadReturnsFreshCopy`), updated
  `internal/providers/providers_test.go` (preset order), TUI
  `internal/interfaces/tui/providers_config_test.go` (`TestModelPickerCustomProviderFromModelsJSON`,
  `TestLoginCustomProviderAPIKey`, `TestModelsJSONOverrideBuiltinBaseURL`,
  `TestInvalidModelsJSONShowsErrorAndFallsBack`, `TestResolveModelArgWithLoadedList`); updated `readme.md`
  (RU + EN: provider presets, the "Custom providers and models (`models.json`)" / «Свои провайдеры и модели
  (`models.json`)» section, `/model`, `/login`, "Based on Pi" / «Основа — Pi»), `AGENTS.md`.

---

## 2026-12-25 — Режимы опроса очередей и хуки запроса/завершения хода
## 2026-12-25 — Queue polling modes and request/turn-completion hooks

### Русский
- **Режимы опроса очередей** (`internal/agent/loop.go`, `internal/agent/queue.go`,
  `internal/config/config.go`): опрос очередей steering и follow-up настраивается раздельно через
  `ARES_STEERING_MODE` и `ARES_FOLLOWUP_MODE`: `one-at-a-time` (по умолчанию; неизвестное/пустое →
  `one-at-a-time`) забирает из очереди только одно ожидающее сообщение за опрос/ход (`takeSteeringOne`/
  `takeFollowUpOne`), остальные остаются в очереди до следующих ходов; `all` забирает все ожидающие
  сообщения за один опрос (`takeSteering`/`takeFollowUp`, сравнение без учёта регистра и пробелов —
  `queueModeAll`). Новые константы `QueuePollOneAtATime`/`QueuePollAll`, `NormalizeQueuePollMode` и поля
  `Config.SteeringMode`/`Config.FollowUpMode`; у встраивающих — `RunAgentOptions.SteeringMode`/`FollowUpMode`.
  Очереди по-прежнему FIFO, а `MessageQueue.Drain` (и восстановление остатка в TUI `pendingQueue`) не
  изменился: всё оставшееся забирается при завершении хода. `AgentSystem.Run` передаёт нормализованные
  режимы из конфига на каждый запуск.
- **Хуки `PrepareRequest` и `FinishTurn`** (`internal/agent/loop.go`): `PrepareRequestFunc(ctx, messages)
  ([]llm.Message, error)` (`RunAgentOptions.PrepareRequest`) вызывается непосредственно перед каждым запросом
  LLM шага — после инъекции очередей — и повторно после восстановления переполнения контекста перед повторным
  вызовом; может заменить список сообщений (nil-слайс при nil-ошибке оставляет текущие сообщения), ошибка
  эмитит событие `error` (секреты маскируются) и возвращается из `RunAgent`; при отменённом контексте хук не
  вызывается. `FinishTurnFunc(ctx, message, toolResults []ToolResultSummary) (action string, err error)`
  (`RunAgentOptions.FinishTurn`; `ToolResultSummary{CallID, Name, Result, IsError}`, пустой срез без
  инструментов) вызывается после финализации ответа ассистента и всех результатов инструментов хода, до
  планирования продолжения. `action` (trim + lower): `""` — обычное планирование; `"end"` — остановиться
  сразу после хода с `done` (`StopFinal`, без опроса очередей и следующего вызова LLM; ожидающие сообщения
  остаются в `MessageQueue`); `"continue"` — обеспечить ещё один LLM-запрос (контекстный, если ни инструменты,
  ни очереди его бы не вызвали; шаг растёт). Ошибка хука эмитит `error` и возвращается. `FinishTurn` не
  вызывается при ошибке чата, отменённом контексте и для батча с terminate-all (ранний останов прежний), а
  `continue` после восстановления `length` выполняется до `FinishTurn` — для такого частичного ответа хук не
  вызывается.
- **Проброс в `AgentSystem`** (`internal/agent/system.go`): `AgentSystemOptions.PrepareRequest`/
  `FinishTurn` передаются в `RunAgentOptions`; `SteeringMode`/`FollowUpMode` нормализуются из
  `Config.SteeringMode`/`Config.FollowUpMode` через `config.NormalizeQueuePollMode` при каждом запуске.
- **Тесты и документация**: `internal/agent/queue_modes_test.go` (`TestMessageQueueTakeOne`,
  `TestRunAgentSteeringOneAtATime`, `TestRunAgentSteeringAllMode`,
  `TestRunAgentSteeringUnknownModeIsOneAtATime`, `TestRunAgentFollowUpOneAtATime`, `TestRunAgentFollowUpAllMode`),
  `internal/agent/request_hooks_test.go` (`TestPrepareRequestCalledAndReplacesMessages`,
  `TestPrepareRequestCalledAgainAfterOverflowRecovery`, `TestPrepareRequestError`,
  `TestPrepareRequestSeesInjectedSteering`, `TestFinishTurnEndOnFinalAnswer`, `TestFinishTurnEndOnToolCallTurn`,
  `TestFinishTurnContinueOnFinalAnswerNoQueues`, `TestFinishTurnContinueWithToolCallsNoExtraRequest`,
  `TestFinishTurnSummariesRedactedAndBlocked`, `TestFinishTurnError`, `TestFinishTurnSkippedOnChatError`,
  `TestFinishTurnSkippedOnTerminatedBatch`),
  `internal/agent/system_hooks_modes_test.go` (`TestAgentSystemPrepareRequestAndFinishTurnHooks`,
  `TestAgentSystemQueueModesFromConfig`), `internal/config/config_test.go` (`TestQueuePollModesConfig`);
  обновлены `readme.md` (RU + EN: «Режимы очередей и хуки запроса/хода» / "Queue modes and request/turn
  hooks", `ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE`, «Основа — Pi» / "Based on Pi"), `AGENTS.md` и
  `.env.example`.

### English
- **Queue polling modes** (`internal/agent/loop.go`, `internal/agent/queue.go`,
  `internal/config/config.go`): steering and follow-up queue polling are configured separately via
  `ARES_STEERING_MODE` and `ARES_FOLLOWUP_MODE`: `one-at-a-time` (default; unknown/empty → `one-at-a-time`)
  takes only one queued message per poll/turn (`takeSteeringOne`/`takeFollowUpOne`), leaving the rest queued
  for later turns; `all` takes all pending messages in one poll (`takeSteering`/`takeFollowUp`,
  case-insensitive and trimmed — `queueModeAll`). New constants `QueuePollOneAtATime`/`QueuePollAll`,
  `NormalizeQueuePollMode` and `Config.SteeringMode`/`Config.FollowUpMode` fields; for embedders —
  `RunAgentOptions.SteeringMode`/`FollowUpMode`. Queues stay FIFO, and `MessageQueue.Drain` (and leftover
  recovery into the TUI `pendingQueue`) is unchanged: everything remaining is taken at turn end.
  `AgentSystem.Run` passes the normalized modes from config on every run.
- **`PrepareRequest` and `FinishTurn` hooks** (`internal/agent/loop.go`): `PrepareRequestFunc(ctx, messages)
  ([]llm.Message, error)` (`RunAgentOptions.PrepareRequest`) is called immediately before each LLM request of
  a step — after queue injection — and again after context-overflow recovery before the re-call; it may
  replace the message list (a nil slice with a nil error keeps the current messages), an error emits an
  `error` event (secrets redacted) and is returned from `RunAgent`; it is not called on a canceled context.
  `FinishTurnFunc(ctx, message, toolResults []ToolResultSummary) (action string, err error)`
  (`RunAgentOptions.FinishTurn`; `ToolResultSummary{CallID, Name, Result, IsError}`, empty slice when there
  were no tools) is called after the assistant message and all tool results of the turn are finalized, before
  continuation planning. `action` (trim + lower): `""` — default scheduling; `"end"` — stop right after the
  turn with `done` (`StopFinal`, no queue polling, no next LLM call; pending messages stay in
  `MessageQueue`); `"continue"` — guarantee one more LLM request (a context-only request when neither tools
  nor queues would cause one; the step grows). A hook error emits `error` and is returned. `FinishTurn` is not
  called on a chat error, a canceled context or a terminate-all batch (early finish unchanged), and a `length`
  recovery `continue` runs before `FinishTurn` — the hook is not called for that partial turn.
- **`AgentSystem` pass-through** (`internal/agent/system.go`): `AgentSystemOptions.PrepareRequest`/
  `FinishTurn` are passed to `RunAgentOptions`; `SteeringMode`/`FollowUpMode` are normalized from
  `Config.SteeringMode`/`Config.FollowUpMode` via `config.NormalizeQueuePollMode` on every run.
- **Tests and docs**: `internal/agent/queue_modes_test.go` (`TestMessageQueueTakeOne`,
  `TestRunAgentSteeringOneAtATime`, `TestRunAgentSteeringAllMode`,
  `TestRunAgentSteeringUnknownModeIsOneAtATime`, `TestRunAgentFollowUpOneAtATime`, `TestRunAgentFollowUpAllMode`),
  `internal/agent/request_hooks_test.go` (`TestPrepareRequestCalledAndReplacesMessages`,
  `TestPrepareRequestCalledAgainAfterOverflowRecovery`, `TestPrepareRequestError`,
  `TestPrepareRequestSeesInjectedSteering`, `TestFinishTurnEndOnFinalAnswer`, `TestFinishTurnEndOnToolCallTurn`,
  `TestFinishTurnContinueOnFinalAnswerNoQueues`, `TestFinishTurnContinueWithToolCallsNoExtraRequest`,
  `TestFinishTurnSummariesRedactedAndBlocked`, `TestFinishTurnError`, `TestFinishTurnSkippedOnChatError`,
  `TestFinishTurnSkippedOnTerminatedBatch`),
  `internal/agent/system_hooks_modes_test.go` (`TestAgentSystemPrepareRequestAndFinishTurnHooks`,
  `TestAgentSystemQueueModesFromConfig`), `internal/config/config_test.go` (`TestQueuePollModesConfig`);
  updated `readme.md` (RU + EN: "Режимы очередей и хуки запроса/хода" / "Queue modes and request/turn hooks",
  `ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE`, "Основа — Pi" / "Based on Pi"), `AGENTS.md` and `.env.example`.

---

## 2026-12-25 — Повторы временных ошибок LLM и восстановление после переполнения контекста
## 2026-12-25 — Transient LLM retries and context-overflow recovery

### Русский
- **Повторы временных ошибок LLM** (`internal/agent/loop.go`): `callLLM` повторяет неудачный LLM-вызов при
  временной ошибке — эвристика `isTransientLLMError` по тексту ошибки (в нижнем регистре): `http 429`,
  `http 5`, `rate limit`, `too many requests`, `overloaded`, `temporarily`, `timeout`, `таймаут`,
  `connection reset`, `connection refused`, `unexpected eof`, `no such host` или текст, оканчивающийся на
  `eof`. Ошибки с `context canceled`/`context deadline exceeded`, 401/403 и прочие 4xx без признаков
  временной ошибки и ошибки разбора не повторяются; отмена контекста завершает ожидание
  (`sleepWithContext`). Таймаут одного LLM-запроса
  («LLM: таймаут запроса (...)» клиента) содержит `таймаут` и потому считается временным: при
  `ARES_LLM_RETRIES=2` (по умолчанию) запрос может занять до 3 попыток плюс две задержки. Число повторов —
  `ARES_LLM_RETRIES` (default 2; `0` отключает; невалидное/отрицательное → 2), опции встраивающих —
  `RunAgentOptions.MaxRetries` (отрицательное → 0), `RetryDelay` (база, по умолчанию 500 мс, <= 0 → 500 мс)
  и `RecoverOverflow`. Задержка экспоненциальная: `RetryDelay*2^(retry-1)`; удвоение прекращается, когда
  задержка достигает 30 с (шаг удвоения может немного превысить — например 16 с → 32 с). Повторяются только
  вызовы, не успевшие выдать ни одной непустой streaming-дельты текста (`emitted`); неудачные попытки не
  пишут usage (`OnUsage` только после успешного вызова); повторы идут внутри одного шага (`Steps` не растёт).
  Перед каждым повтором эмитится событие `retry` (`EventRetry = "retry"`): `AgentEvent.Attempt` — номер
  повтора с 1, `Message` — причина с маскировкой секретов (`security.Redact`).
- **Восстановление после переполнения контекста/length** (`internal/agent/loop.go`,
  `internal/agent/system.go`): однократно за запуск агента (`recoveryUsed`, общий для обоих путей) при
  ошибке переполнения контекста (эвристика `isContextOverflowError`: `context length`, `context window`,
  `maximum context`, `too many tokens`, `prompt is too long`, `context_length_exceeded`, `exceeds the
  context`, `exceeds context`, `input length`, `token limit`, `max tokens`) вызывается `RecoverOverflow(ctx)`:
  эмитится `retry` (`Attempt: 1`, redacted текст ошибки), при успехе история заменяется на
  `[system] + возвращённая история`, и тот же шаг повторяет вызов LLM (шаг не растёт). Для
  `finish_reason` `length` (OpenAI) / `max_tokens` (Anthropic) без вызовов инструментов (`isLengthFinishReason`)
  эмитится `retry` (`Attempt: 1`, `Message: "length"`), история заменяется, и цикл переходит на следующий шаг
  (`continue`; шаг растёт, частичный ответ уже добавлен в историю). Ошибка восстановления возвращает обычную
  ошибку/обычное завершение; пустая история с nil-ошибкой оставляет текущие сообщения; `RecoverOverflow == nil`
  отключает восстановление. В `AgentSystem` колбэк проверяет непустой id сессии, вызывает
  `CompactSession(ctx, session.ID, overflowRecoveryInstructions(s.Config.Lang))` (локализованная RU/EN
  инструкция восстановления) и возвращает `Storage.GetMessages(session.ID)`.
- **Конфигурация** (`internal/config/config.go`): `Config.LLMRetries` из `ARES_LLM_RETRIES` через
  `nonNegativeInt` (пустое/невалидное/отрицательное → `DefaultLLMRetries = 2`; `0` допустим и отключает
  повторы); `AgentSystem.Run` передаёт `MaxRetries: s.Config.LLMRetries`.
- **Событие `retry` в интерфейсах**: TUI `format.go` (`eventText`, ключ `tui.eventRetry`: `%s retry #%d: %s`
  / `%s повтор #%d: %s`, сообщение приглушённым стилем); CLI `printEvent` (`event.retry`: `\n[%s] retry #%d:
  %s` / `\n[%s] повтор #%d: %s`, для headless `run --mode text`); веб `app.js` — ветка `ev.type === "retry"`
  сбрасывает streaming и добавляет в транскрипт сообщение `state.t.retry` (`retry`/`повтор`) с `#attempt`;
  потоки `--mode json` и RPC передают событие как обычный `AgentEvent`. Ключи i18n: `event.retry`,
  `tui.eventRetry` (en + ru).
- **Ограничения**: обнаружение переполнения/временных ошибок основано на строковых эвристиках;
  `length`/`max_tokens` с вызовами инструментов не восстанавливается (синтетические результаты инструментов
  не создаются — обычная обработка `tool_calls`).
- **Тесты и документация**: `internal/agent/retry_test.go` (`TestRunAgentRetriesTransientError`,
  `TestRunAgentNoRetryWhenMaxRetriesZero`, `TestRunAgentNonTransientErrorNoRetry`,
  `TestRunAgentRetriesExhausted`, `TestRunAgentStreamingNoRetryAfterDelta`,
  `TestRunAgentStreamingRetryBeforeDelta`, `TestRunAgentRetryDelayCanceledByContext`,
  `TestRunAgentOverflowRecoveryReplacesHistory`, `TestRunAgentOverflowRecoveryOnlyOnce`,
  `TestRunAgentRecoveryErrorReturnsOriginalError`, `TestRunAgentLengthRecovery`,
  `TestRunAgentLengthRecoveryOnlyOnce`, `TestRunAgentLengthWithToolCallsNoRecovery`),
  `internal/agent/system_recovery_test.go` (`TestAgentSystemOverflowRecovery`,
  `TestAgentSystemTransientRetry`, `TestAgentSystemTransientRetryDisabled`),
  `internal/config/config_test.go` (`TestLLMRetriesConfig`, проверка `DefaultLLMRetries` в
  `TestLoadConfigDefaults`), `internal/interfaces/tui/format_retry_test.go` (`TestFormatEventRetry`),
  `internal/interfaces/web/web_test.go` (проверка ветки `retry` в `app.js`), `internal/agent/agent_test.go`
  (`TestLLMTimeoutFromRoleConfig` с `ARES_LLM_RETRIES=0`); обновлены `readme.md` (RU + EN: «Повторы и
  восстановление контекста» / "Retries and context recovery", `ARES_LLM_RETRIES`, «Основа — Pi» /
  "Based on Pi"), `AGENTS.md` и `.env.example`.

### English
- **Transient LLM error retries** (`internal/agent/loop.go`): `callLLM` retries a failed LLM call on a
  transient error via the `isTransientLLMError` text heuristic (lowercased error contains `http 429`, `http 5`,
  `rate limit`, `too many requests`, `overloaded`, `temporarily`, `timeout`, `таймаут`, `connection reset`,
  `connection refused`, `unexpected eof`, `no such host`, or ends with `eof`). Errors containing
  `context canceled`/`context deadline exceeded`, 401/403 and other 4xx without transient markers and parse
  errors are not retried; context cancellation ends the wait (`sleepWithContext`). A per-request LLM timeout
  ("LLM: таймаут запроса (...)" from the client) contains `таймаут`, so it is transient: with
  `ARES_LLM_RETRIES=2` (default) a request can
  take up to 3 attempts plus two delays. Retry count — `ARES_LLM_RETRIES` (default 2; `0` disables;
  invalid/negative → 2); embedder options — `RunAgentOptions.MaxRetries` (negative → 0), `RetryDelay` (base,
  default 500 ms, <= 0 → 500 ms) and `RecoverOverflow`. Backoff is exponential:
  `RetryDelay*2^(retry-1)`; doubling stops once the delay reaches 30 s (a doubling step can overshoot, e.g.
  16 s → 32 s). Only calls that emitted no non-empty streaming text delta yet (`emitted`) are retried; failed
  attempts record no usage (`OnUsage` only after a successful call); retries happen inside one step (`Steps`
  does not grow). Before each retry a `retry` event is emitted (`EventRetry = "retry"`): `AgentEvent.Attempt`
  is the 1-based retry number, `Message` is the redacted reason (`security.Redact`).
- **Context-overflow/length recovery** (`internal/agent/loop.go`, `internal/agent/system.go`): once per agent
  run (`recoveryUsed`, shared by both paths) a context-overflow error (the `isContextOverflowError` heuristic:
  `context length`, `context window`, `maximum context`, `too many tokens`, `prompt is too long`,
  `context_length_exceeded`, `exceeds the context`, `exceeds context`, `input length`, `token limit`,
  `max tokens`) calls `RecoverOverflow(ctx)`: a `retry` event is emitted (`Attempt: 1`, redacted error text),
  and on success the history becomes `[system] + returned history` while the same step re-calls the LLM (the
  step does not grow). For a `length` (OpenAI) / `max_tokens` (Anthropic) finish reason with no tool calls
  (`isLengthFinishReason`), a `retry` event is emitted (`Attempt: 1`, `Message: "length"`), the history is
  replaced and the loop `continue`s to the next step (the step grows; the partial reply was already pushed).
  A recovery error falls back to the normal error/finish; a nil history with a nil error keeps the current
  messages; `RecoverOverflow == nil` disables recovery. In `AgentSystem` the callback rejects an empty session
  id, runs `CompactSession(ctx, session.ID, overflowRecoveryInstructions(s.Config.Lang))` (localized RU/EN
  recovery instruction) and returns `Storage.GetMessages(session.ID)`.
- **Configuration** (`internal/config/config.go`): `Config.LLMRetries` from `ARES_LLM_RETRIES` via
  `nonNegativeInt` (empty/invalid/negative → `DefaultLLMRetries = 2`; `0` is valid and disables retries);
  `AgentSystem.Run` passes `MaxRetries: s.Config.LLMRetries`.
- **`retry` event in interfaces**: TUI `format.go` (`eventText`, key `tui.eventRetry`: `%s retry #%d: %s` /
  `%s повтор #%d: %s`, message in the muted style); CLI `printEvent` (`event.retry`: `\n[%s] retry #%d: %s` /
  `\n[%s] повтор #%d: %s`, for headless `run --mode text`); web `app.js` — the `ev.type === "retry"` branch
  resets streaming and adds a `state.t.retry` (`retry`/`повтор`) message with `#attempt` to the transcript;
  `--mode json` and RPC streams carry the event as a regular `AgentEvent`. i18n keys: `event.retry`,
  `tui.eventRetry` (en + ru).
- **Limitations**: overflow/transient detection is based on string heuristics; `length`/`max_tokens` with tool
  calls is not recovered (no synthetic tool results are created — normal `tool_calls` handling runs).
- **Tests and docs**: `internal/agent/retry_test.go` (`TestRunAgentRetriesTransientError`,
  `TestRunAgentNoRetryWhenMaxRetriesZero`, `TestRunAgentNonTransientErrorNoRetry`,
  `TestRunAgentRetriesExhausted`, `TestRunAgentStreamingNoRetryAfterDelta`,
  `TestRunAgentStreamingRetryBeforeDelta`, `TestRunAgentRetryDelayCanceledByContext`,
  `TestRunAgentOverflowRecoveryReplacesHistory`, `TestRunAgentOverflowRecoveryOnlyOnce`,
  `TestRunAgentRecoveryErrorReturnsOriginalError`, `TestRunAgentLengthRecovery`,
  `TestRunAgentLengthRecoveryOnlyOnce`, `TestRunAgentLengthWithToolCallsNoRecovery`),
  `internal/agent/system_recovery_test.go` (`TestAgentSystemOverflowRecovery`,
  `TestAgentSystemTransientRetry`, `TestAgentSystemTransientRetryDisabled`),
  `internal/config/config_test.go` (`TestLLMRetriesConfig`, `DefaultLLMRetries` assertion in
  `TestLoadConfigDefaults`), `internal/interfaces/tui/format_retry_test.go` (`TestFormatEventRetry`),
  `internal/interfaces/web/web_test.go` (checks the `retry` branch in `app.js`), `internal/agent/agent_test.go`
  (`TestLLMTimeoutFromRoleConfig` with `ARES_LLM_RETRIES=0`); updated `readme.md` (RU + EN: "Повторы и
  восстановление контекста" / "Retries and context recovery", `ARES_LLM_RETRIES`, "Основа — Pi" / "Based on
  Pi"), `AGENTS.md` and `.env.example`.

---

## 2026-12-25 — Параллельное выполнение инструментов, режимы выполнения и хуки вызова
## 2026-12-25 — Parallel tool execution, execution modes and tool-call hooks

### Русский
- **Параллельное выполнение инструментов** (`internal/agent/loop.go`): независимые вызовы инструментов из
  одного ответа ассистента по умолчанию выполняются параллельно (горутины на вызов). События `tool_result`
  приходят в порядке завершения, а сообщения истории (`tool`) и вызовы `OnMessage` — всегда в исходном
  порядке вызовов ассистента. Вызов `OnEvent` сериализуется мьютексом внутри `RunAgent` (на один запуск),
  а в `AgentSystem` общий мьютекс `eventMu`/`emitEvent` сериализует все вызовы `s.onEvent` (эмит хода,
  `subagent_start`/`subagent_end` делегирования, дочерние запуски), так что события из параллельных
  горутин и делегирования не перемешиваются. Префлайт всех вызовов батча (разбор аргументов, `tool_start`,
  поиск в реестре, хук `BeforeToolCall`) идёт до запуска любого инструмента; неисполняемые вызовы (ошибка
  разбора JSON, неизвестный инструмент, блокировка хуком) получают результат `Error: ...` (isError=true)
  сразу и не выполняются, после-хук для них не вызывается; их `tool_start` и
  `tool_result` всё равно эмитятся. `tool_result` для параллельного батча эмитится из горутины после
  выполнения и `AfterToolCall`.
- **Режимы выполнения**: глобальный режим батча — `ARES_TOOL_EXECUTION` (`parallel` по умолчанию |
  `sequential`; неизвестное/пустое → `parallel`, сравнение без учёта регистра и с обрезкой пробелов;
  `config.ToolExecution`, `config.NormalizeToolExecution`), передаётся в `RunAgentOptions.ToolExecution`
  (из `Config` в `internal/agent/system.go`). На уровне инструмента — `tools.Tool.ExecutionMode: "sequential"`
  (`internal/tools/registry.go`): если в батче есть хотя бы один последовательный инструмент, весь батч
  выполняется последовательно в исходном порядке. Все `self_*` инструменты (git/самообновление/пробный
  запуск: `self.go`, `evolution.go`, `trial.go`), а также `go_sdk` и `evolution_setup` (install-побочные
  эффекты) помечены `ExecutionMode: "sequential"`; тул `delegate` регистрируется последовательным в
  `internal/agent/system.go`.
- **Хуки вызова инструмента** (`internal/agent/loop.go`, доступны встраивающим):

  - `ToolCallInfo{ID, Name, Arguments, Parsed}` — сведения о вызове для хуков.
  - `BeforeToolCallFunc(ctx, call, tctx) (block bool, reason string, terminate bool)` — вызывается в
    префлайте после валидации аргументов и до запуска любого инструмента батча; `block=true` отменяет
    выполнение, результатом становится `Error: Blocked: <reason>` (`Error: Blocked` при пустой причине;
    причина маскируется от секретов; isError=true), `terminate=true` — подсказка завершить ход (даже при
    `block=false`). Ошибка разбора аргументов/неизвестный инструмент хуки не вызывают.
  - `AfterToolCallFunc(ctx, call, result, isError) (newResult string, terminate bool)` — вызывается после
    выполнения; `newResult` заменяет результат (маскируется перед событиями/историей), `terminate` —
    подсказка завершить ход. В параллельном режиме может вызываться конкурентно (хук должен быть
    потокобезопасным). `isError` для выполненных вызовов — эвристика `strings.HasPrefix(result, "Error:")`
    (ошибки инструментов `Registry.Execute` кодирует строками результата с префиксом `Error: `); хук
    `isError` изменить не может. Panic хуков не перехватывается (panic инструментов ловит
    `Registry.Execute`).
  - `terminate` — подсказка на вызов, объединяется по ИЛИ: `terminate=true` из `BeforeToolCall` (даже без
    блокировки) или из `AfterToolCall`; если все финализированные результаты непустого батча (включая
    заблокированные/неисполняемые) имеют `terminate=true`, ход заканчивается сразу после батча (`done`
    со `StopFinal`, следующего вызова LLM нет); смешанный батч продолжается как обычно.
  - `AgentSystemOptions.BeforeToolCall`/`AfterToolCall` прокидываются в `RunAgent`; `ToolExecution`
    нормализуется из `Config` при каждом ходе.
- **Тесты и документация**: `internal/agent/parallel_test.go` (параллельный порядок завершения
  `tool_result` при исходном порядке истории/`OnMessage`, глобальный `sequential`, per-tool `sequential`
  на весь батч, `BeforeToolCall` с блокировкой/маскированием/пустой причиной и terminate, `AfterToolCall`
  с перезаписью/маскированием, эвристикой `isError` по префиксу и terminate-всеми vs смешанным батчем,
  правило ИЛИ для terminate до/после-хуков, ошибка разбора/неизвестный инструмент без хуков),
  `internal/agent/system_hooks_test.go` (прохождение хуков и `ToolExecution` из конфига;
  `TestAgentSystemSequentialToolExecution` — последовательный `ToolExecution` в `AgentSystem.Run`;
  `TestAgentSystemOnEventSerialized` — не более одного одновременного вызова `OnEvent` при `delegate` +
  батче инструментов), `internal/config/config_test.go` (`TestToolExecutionConfig`); обновлены `readme.md` (RU + EN:
  «Выполнение инструментов», `ARES_TOOL_EXECUTION`, раздел «Основа — Pi»), `AGENTS.md` и `.env.example`.

### English
- **Parallel tool execution** (`internal/agent/loop.go`): independent tool calls from one assistant
  response run concurrently by default (one goroutine per call). `tool_result` events arrive in completion
  order, while history (`tool`) messages and `OnMessage` calls always keep the assistant's source order;
  `OnEvent` is serialized by a mutex inside `RunAgent` (per run), and `AgentSystem` has a shared
  `eventMu`/`emitEvent` mutex serializing all `s.onEvent` calls (run emit, delegate
  `subagent_start`/`subagent_end`, child runs), so events from parallel goroutines and delegation never
  interleave. Preflight of every call in the batch (argument parsing, `tool_start`, registry lookup,
  `BeforeToolCall` hook) runs before any tool of the batch starts; non-executable calls (JSON parse error,
  unknown tool, hook block) get an `Error: ...` result (isError=true) right away and do not execute, the
  after hook is not called for them; their `tool_start` and `tool_result` are still emitted. For a parallel
  batch `tool_result` is emitted from the goroutine after execution and `AfterToolCall`.
- **Execution modes**: the global batch mode is `ARES_TOOL_EXECUTION` (`parallel` default | `sequential`;
  unknown/empty → `parallel`, compared case-insensitively with trimmed spaces; `config.ToolExecution`,
  `config.NormalizeToolExecution`), passed as `RunAgentOptions.ToolExecution` (from `Config` in
  `internal/agent/system.go`). Per tool — `tools.Tool.ExecutionMode: "sequential"`
  (`internal/tools/registry.go`): if at least one sequential tool is in the batch, the whole batch runs
  sequentially in source order. All `self_*` tools (git/self-update/trial: `self.go`, `evolution.go`,
  `trial.go`), plus `go_sdk` and `evolution_setup` (install side effects) are marked
  `ExecutionMode: "sequential"`; the `delegate` tool is registered sequential in `internal/agent/system.go`.
- **Tool-call hooks** (`internal/agent/loop.go`, available to embedders):

  - `ToolCallInfo{ID, Name, Arguments, Parsed}` — call details for hooks.
  - `BeforeToolCallFunc(ctx, call, tctx) (block bool, reason string, terminate bool)` — runs in preflight
    after argument validation and before any tool of the batch starts; `block=true` cancels execution and
    the result becomes `Error: Blocked: <reason>` (`Error: Blocked` for an empty reason; the reason is
    redacted; isError=true), `terminate=true` hints terminating the turn (even with `block=false`). Parse
    errors/unknown tools do not call the hooks.
  - `AfterToolCallFunc(ctx, call, result, isError) (newResult string, terminate bool)` — runs after
    execution; `newResult` replaces the result (redacted before events/history), `terminate` hints
    terminating the turn. In parallel mode it may be called concurrently (the hook must be goroutine-safe).
    For executed calls `isError` is the heuristic `strings.HasPrefix(result, "Error:")` (tool errors from
    `Registry.Execute` are result strings prefixed with `Error: `); the hook cannot change `isError`. Hook
    panics are not recovered (tool panics are recovered by `Registry.Execute`).
  - `terminate` is a per-call hint OR-ed from `BeforeToolCall` (even without blocking) and `AfterToolCall`:
    if every finalized result in the non-empty batch (including blocked/non-executable ones) has
    `terminate=true`, the run ends right after the batch (`done` with `StopFinal`, no next LLM call); a
    mixed batch continues as usual.
  - `AgentSystemOptions.BeforeToolCall`/`AfterToolCall` are passed through to `RunAgent`; `ToolExecution`
    is normalized from `Config` on every run.
- **Tests and docs**: `internal/agent/parallel_test.go` (parallel completion order of `tool_result` with
  source-order history/`OnMessage`, global `sequential`, per-tool `sequential` forcing the whole batch,
  `BeforeToolCall` block/redaction/empty reason + terminate, `AfterToolCall` rewrite/redaction and `isError`
  prefix heuristic, Before/After terminate OR rule, terminate-all vs mixed batch, parse error/unknown tool
  skipping hooks), `internal/agent/system_hooks_test.go` (hooks and `ToolExecution` from config pass
  through; `TestAgentSystemSequentialToolExecution` — sequential `ToolExecution` in `AgentSystem.Run`;
  `TestAgentSystemOnEventSerialized` — at most one concurrent `OnEvent` callback with a delegate + tool
  batch), `internal/config/config_test.go` (`TestToolExecutionConfig`); updated `readme.md` (RU + EN:
  "Tool execution", `ARES_TOOL_EXECUTION`, "Based on Pi"), `AGENTS.md` and `.env.example`.

---

## 2026-12-25 — Пикер сессий `/resume`, импорт сессии `/import` и копирование ответа `/copy`
## 2026-12-25 — Session picker `/resume`, session import `/import` and reply copy `/copy`

### Русский
- **Импорт сессии из JSONL** (`internal/storage/import.go`): `ImportSessionFromJSONL(path)` создаёт
  сессию из JSONL-формата экспорта АРЭС (`/export x.jsonl`): первая непустая строка — заголовок
  `{"type":"session","id","title","role","project","workspaces","created_at"}` (иначе ошибка
  `storage.session.importHeader`, ошибки чтения — `storage.session.importRead`), далее строки
  `llm.Message`; битые строки и JSON-строки с пустой/отсутствующей ролью (`null`, `{}`) пропускаются,
  ноль сообщений допускается. `id` заголовка
  сохраняется, если он валиден и свободен (занятыми считаются метаданные сессии и осиротевшие
  `<id>.jsonl`/`<id>.usage.jsonl`), иначе генерируется свежий; заголовок обрезается по краям
  (пустой → «Новая сессия») и ограничивается 200 рунами; роль по умолчанию `orchestrator`; `created_at`
  сохраняется или берётся текущее время; workspaces обрезаются, приводятся к лексически абсолютным путям
  (существование не требуется) и дедуплицируются; `project` сохраняется, только если проект есть в
  `projects.json`; сообщения записываются цепочкой envelope-записей `message` (лист — последняя,
  метки и usage не копируются), ошибки сериализации локализованы (`storage.session.importEncode`), JSONL
  пишется атомарно, при ошибке записи метаданных файл удаляется.
- **TUI `/resume`** (`internal/interfaces/tui/app.go`): полноэкранный пикер всех сессий (список
  `sessionItem` с fuzzy-фильтром по id, заголовку и описанию: роль, время, проект, задача, эффективные
  workspaces) → меню действий: «Открыть сессию» (только основная роль, как `/use`),
  «Переименовать…» (ввод, секреты чистятся, до 200 рун, пустое имя — ошибка), «Удалить» (подтверждение,
  по умолчанию «Нет»; каскад субагент-сессий; после удаления текущая сессия проверяется заново и
  сбрасывается, если её удалили — саму, каскадом или частично с ошибкой), «Отмена». В построчном
  режиме `/resume` печатает список сессий (`FormatSessions`) и подсказку `tui.resume.lineHint`; заголовки
  и связи сессий в выводе очищаются от управляющих последовательностей.
- **TUI `/import <path>`**: импорт сессии в обоих режимах; путь: относительный — от каталога по умолчанию,
  как у `/export` (первый эффективный workspace сессии, если runtime workspace не задан явно, иначе
  runtime workspace), абсолютный — как есть. Импортированная сессия с основной ролью становится текущей;
  сессия другой роли создаётся без переключения (в статусе её роль). Ошибки с маскировкой URL; пустой
  аргумент — `tui.import.usage`. Строки статуса `/import`/`/resume`/`/session` в построчном режиме
  очищаются санитайзером (ESC/управляющие символы из импортированного JSONL не попадают в терминал).
- **TUI `/copy`**: копирует последний непустой ответ ассистента текущей сессии в системный буфер обмена
  (Windows `cmd /c clip`, macOS `pbcopy`, Linux первая найденная из `wl-copy`, `xclip -selection
  clipboard`, `xsel --clipboard --input`). Нет активной сессии/ответа — локализованная ошибка; нет
  утилиты буфера или она не сработала — локализованная ошибка (`tui.copy.noUtility`/`tui.copy.failed`)
  без текста сообщения. `clipboardWrite` подменяется в тестах; работает в обоих
  режимах.
- **Реестр, справка, i18n, тесты и документация**: `commandSpecs` — 27 команд (`/resume`, `/import`,
  `/copy` с описаниями), статическая справка `tui.help` обновлена; новые ключи i18n en/ru
  (`tui.dlg.resume.*`, `tui.resume.action.*`, `tui.resume.rename.prompt`/`delete.question`/`deleted`/
  `lineHint`, `tui.cmd.resume/import/copy.desc`, `tui.import.usage`/`noWorkspace`/`done`/`doneOtherRole`,
  `tui.copy.noSession`/`empty`/`done`/`noUtility`/`failed`, `storage.session.importHeader`/`importRead`/
  `importEncode`); тесты
  `storage/import_test.go`, `tui/session_cmds_test.go` (пикер, переименование/удаление, импорт, копирование,
  построчный режим, полноэкранный `/resume` end-to-end); обновлены `readme.md` (RU + EN: раздел «Пикер
  сессий, импорт и копирование», цикл `/export x.jsonl` ↔ `/import x.jsonl`) и `AGENTS.md`.

### English
- **Session import from JSONL** (`internal/storage/import.go`): `ImportSessionFromJSONL(path)` creates a
  session from ARES's JSONL export format (`/export x.jsonl`): the first non-blank line is the header
  `{"type":"session","id","title","role","project","workspaces","created_at"}` (otherwise
  `storage.session.importHeader`; read errors — `storage.session.importRead`), followed by `llm.Message`
  lines; broken lines and JSON lines with an empty/missing role (`null`, `{}`) are skipped, zero messages
  are allowed. The header `id` is preserved when it
  is valid and free (session metadata as well as orphaned `<id>.jsonl`/`<id>.usage.jsonl` count as taken),
  otherwise a fresh id is generated; the title is trimmed (empty → `Новая сессия`) and
  limited to 200 runes; the role defaults to `orchestrator`; `created_at` is kept or set to now;
  workspaces are trimmed, normalized to lexically absolute paths (existence not required) and deduped;
  `project` is kept only when the project exists in `projects.json`; messages are written as a chain of
  `message` envelope entries (leaf = last, labels/usage not copied); serialization errors are localized
  (`storage.session.importEncode`), the JSONL is written atomically and removed if writing the metadata
  fails.
- **TUI `/resume`** (`internal/interfaces/tui/app.go`): fullscreen picker over all sessions (a `sessionItem`
  list with fuzzy filter over id, title and description: role, timestamp, project, task, effective
  workspaces) → action menu: "Use session" (primary role only, like `/use`), "Rename…" (input, secrets
  redacted, up to 200 runes, empty name — error), "Delete" (confirmation, default "No"; cascade of subagent
  sessions; after the delete the current session is re-checked and reset if it was removed — itself, by
  cascade or partially with an error), "Cancel". In line mode `/resume` prints the session list
  (`FormatSessions`) and the `tui.resume.lineHint` hint; session titles and links in the output are
  sanitized (no control sequences).
- **TUI `/import <path>`**: imports a session in both TUI modes; path: a relative path resolves against the
  same default directory as `/export` (the session's first effective workspace unless the runtime workspace
  is explicit, else the runtime workspace), an absolute path is used as given. An imported session with
  the primary role becomes current; a session of another role is created without switching (the status
  shows its role). Errors mask URLs; an empty argument → `tui.import.usage`. `/import`/`/resume`/`/session`
  status lines in line mode pass through the sanitizer (ESC/control characters from the imported JSONL
  never reach the terminal).
- **TUI `/copy`**: copies the last non-empty assistant message of the current session to the system
  clipboard (Windows `cmd /c clip`, macOS `pbcopy`, Linux the first found of `wl-copy`, `xclip -selection
  clipboard`, `xsel --clipboard --input`). No active session/message — a localized error; clipboard
  utility missing or failed — a localized error (`tui.copy.noUtility`/`tui.copy.failed`) without the
  message text. `clipboardWrite` is overridable in tests; works in both TUI
  modes.
- **Registry, help, i18n, tests and docs**: `commandSpecs` — 27 commands (`/resume`, `/import`, `/copy`
  with descriptions), static `tui.help` updated; new en/ru i18n keys (`tui.dlg.resume.*`,
  `tui.resume.action.*`, `tui.resume.rename.prompt`/`delete.question`/`deleted`/`lineHint`,
  `tui.cmd.resume/import/copy.desc`, `tui.import.usage`/`noWorkspace`/`done`/`doneOtherRole`,
  `tui.copy.noSession`/`empty`/`done`/`noUtility`/`failed`, `storage.session.importHeader`/`importRead`/
  `importEncode`); tests
  `storage/import_test.go`, `tui/session_cmds_test.go` (picker, rename/delete, import, copy, line mode,
  fullscreen `/resume` end-to-end); updated `readme.md` (RU + EN: "Session picker, import and copy" section,
  `/export x.jsonl` ↔ `/import x.jsonl` round-trip) and `AGENTS.md`.

---

## 2026-12-25 — Записи дерева сессии о модели/размышлениях/имени, переопределения модели и thinking на уровне сессии, исправление определения TTY на Unix
## 2026-12-25 — Session tree entries for model/thinking/name, session-level model and thinking overrides, Unix TTY detection fix

### Русский
- **Новые виды записей дерева сессии** (`internal/storage/tree.go`): в `Entry` добавлены поля `Provider`,
  `Model`, `BaseURL`, `Level`, `Name` и виды `model_change` (`{type:"model_change", id, parent_id, timestamp,
  provider, model, base_url}`), `thinking_level_change` (`{type:"thinking_level_change", id, parent_id,
  timestamp, level}`; пустой `level` — уровень снят) и `session_info` (`{type:"session_info", id, parent_id,
  timestamp, name}`). Это обычные узлы ветки (цепляются к текущему листу по `parent_id` и становятся новым
  листом через общий `appendLeafEntryLocked`, копируются `/fork` и `/clone`, метки работают), но в историю
  для модели не проецируются (LLM-сообщений не дают). Новые методы: `AddModelChange` (провайдер только
  `openai`/`anthropic`, модель обязательна, `base_url` может быть пустым), `AddThinkingLevelChange`
  (`low`/`medium`/`high` или пусто), `AddSessionInfo` (непустое имя до 200 рун, обновляет `Title` сессии);
  ошибки валидации локализованы (`storage.session.badProvider`/`modelRequired`/`badThinkingLevel`/
  `nameRequired`/`nameTooLong`). `ActiveSessionSettings` возвращает последние `model_change` и
  `thinking_level_change` активной ветки (`SessionSettings{Provider, Model, BaseURL, ReasoningEffort,
  HasModel, HasThinking}`; нет записей/сессии — нулевое значение).
- **Модель и thinking на уровне сессии** (`internal/agent/system.go`): `applySessionSettings` применяет к
  копии конфигурации роли переопределение сессии — непустые `provider`/`model`/`base_url` заменяют значения
  роли (пустые оставляют значение роли), уровень из `thinking_level_change` заменяет `reasoning_effort`
  (пустой уровень снимает reasoning effort роли); нет записей или ошибка хранилища — конфигурация не
  меняется. `effectiveRoleConfig` (роль + переопределение), `buildLLM` (клиент LLM из конфигурации роли),
  `llmForSession` (кэшированный клиент роли или клиент с переопределением сессии). Ход агента (`Run`)
  использует `runCfg`/клиент сессии и передаёт в `RunAgent` переопределённые провайдер/модель/reasoning
  effort (записи usage отражают их); сжатие контекста (`compaction.go`) и сводки покинутых веток
  (`branch.go`) тоже идут через `llmForSession` и пишут usage с `effectiveRoleConfig`. Переопределение
  локально для ветки (переключение листа в `/tree` меняет действующую запись); субагенты работают в своих
  сессиях и переопределение родителя не наследуют.
- **TUI** (`internal/interfaces/tui/menu.go`, `tui.go`, `format.go`): при активной сессии `/model`,
  `/thinking` и `/login` после успешного `PersistSettings` дописывают `model_change`/`thinking_level_change`
  в активную ветку текущей сессии (хелперы `appendModelChangeEntry`/`appendThinkingChangeEntry`,
  `recordModelChange`/`recordModelChangeValues`/`recordThinkingChange`; ошибка записи показывается, но
  глобальную настройку не откатывает); `/name` пишет `session_info` через `AddSessionInfo` (заголовок
  обновляется, чистка секретов и лимит 200 рун сохранены). То же в построчном режиме для `/model <arg>`,
  `/thinking <arg>` и `/name`. `/session` (`FormatSessionDetails`) показывает строки «модель сессии» (URL
  маскируется) и «размышления сессии», если они переопределены. `/tree` и `FormatSessionTree` показывают
  превью новых записей: `model_change` — `провайдер/модель`, `thinking_level_change` — уровень или
  «(не задано)», `session_info` — имя; новые i18n-ключи `tui.tree.kind.modelChange`/`thinkingLevel`/
  `sessionInfo`, `tui.session.field.sessionModel`/`sessionThinking` (en/ru).
- **Определение TTY на Unix** (`internal/term/`): `IsTerminal` разнесён по платформам — `isatty_linux.go`
  (ioctl `TCGETS`), `isatty_bsd.go` (darwin/freebsd/openbsd/netbsd/dragonfly, ioctl `TIOCGETA`),
  `isatty_windows.go` (`GetConsoleMode`), `isatty_other.go` (символьное устройство как фолбэк для прочих
  платформ); прежние `term_windows.go`/`term_other.go` удалены. На Unix `/dev/null` — символьное устройство,
  но не терминал, поэтому перенаправление ввода с `/dev/null` больше не считается интерактивным терминалом
  (исправлено определение неинтерактивного запуска мастера/CI). `IsTerminal(nil)` и закрытый файл — `false`;
  тест `isatty_test.go`.
- **Тесты и документация**: `storage/session_entries_test.go`, `agent/system_session_test.go`,
  `tui/session_settings_test.go`, `term/isatty_test.go`; в тестовом хелпере `newGoRepo`
  (`internal/tools/builtin/helpers_test.go`) `.gitignore` тестового репозитория игнорирует `example`;
  обновлены `readme.md` (RU + EN) и `AGENTS.md`.

### English
- **New session tree entry kinds** (`internal/storage/tree.go`): `Entry` gains `Provider`, `Model`, `BaseURL`,
  `Level`, `Name` and the kinds `model_change` (`{type:"model_change", id, parent_id, timestamp, provider,
  model, base_url}`), `thinking_level_change` (`{type:"thinking_level_change", id, parent_id, timestamp,
  level}`; an empty `level` means unset) and `session_info` (`{type:"session_info", id, parent_id, timestamp,
  name}`). They are ordinary branch nodes (chained to the current leaf by `parent_id`, become the new leaf via
  the shared `appendLeafEntryLocked`, copied by `/fork` and `/clone`, labels work), but are ignored by the
  model projection (produce no LLM messages). New methods: `AddModelChange` (provider only
  `openai`/`anthropic`, the model is required, `base_url` may be empty), `AddThinkingLevelChange`
  (`low`/`medium`/`high` or empty), `AddSessionInfo` (non-empty name up to 200 runes, updates the session
  `Title`); validation errors are localized (`storage.session.badProvider`/`modelRequired`/
  `badThinkingLevel`/`nameRequired`/`nameTooLong`). `ActiveSessionSettings` returns the latest `model_change`
  and `thinking_level_change` on the active branch (`SessionSettings{Provider, Model, BaseURL,
  ReasoningEffort, HasModel, HasThinking}`; missing entries/session → zero value).
- **Session-level model and thinking** (`internal/agent/system.go`): `applySessionSettings` applies the
  session override to a copy of the role config — non-empty `provider`/`model`/`base_url` replace the role's
  values (empty fields keep the role's value), the `thinking_level_change` level replaces `reasoning_effort`
  (an empty level clears the role's reasoning effort); no entries or a storage error leave the config
  unchanged. `effectiveRoleConfig` (role + override), `buildLLM` (LLM client from a role config),
  `llmForSession` (cached role client or a client with the session override). The agent turn (`Run`) uses the
  session `runCfg`/client and passes the overridden provider/model/reasoning effort into `RunAgent` (usage
  records reflect them); context compaction (`compaction.go`) and abandoned-branch summaries (`branch.go`)
  also go through `llmForSession` and record usage with `effectiveRoleConfig`. The override is branch-local
  (switching the leaf in `/tree` changes which entry applies); subagents run in their own sessions and do not
  inherit the parent's override.
- **TUI** (`internal/interfaces/tui/menu.go`, `tui.go`, `format.go`): when a session is active, `/model`,
  `/thinking` and `/login` append `model_change`/`thinking_level_change` to the current session's active
  branch after a successful `PersistSettings` (helpers `appendModelChangeEntry`/`appendThinkingChangeEntry`,
  `recordModelChange`/`recordModelChangeValues`/`recordThinkingChange`; a recording error is shown but does
  not roll back the global setting); `/name` records `session_info` via `AddSessionInfo` (the title is updated,
  secret redaction and the 200-rune limit stay). The same applies in line mode for `/model <arg>`,
  `/thinking <arg>` and `/name`. `/session` (`FormatSessionDetails`) shows "session model" (URL masked) and
  "session thinking" lines when overridden. `/tree` and `FormatSessionTree` preview the new entries:
  `model_change` — `provider/model`, `thinking_level_change` — the level or "(unset)", `session_info` — the
  name; new i18n keys `tui.tree.kind.modelChange`/`thinkingLevel`/`sessionInfo`,
  `tui.session.field.sessionModel`/`sessionThinking` (en/ru).
- **Unix TTY detection** (`internal/term/`): `IsTerminal` is split per platform — `isatty_linux.go` (ioctl
  `TCGETS`), `isatty_bsd.go` (darwin/freebsd/openbsd/netbsd/dragonfly, ioctl `TIOCGETA`), `isatty_windows.go`
  (`GetConsoleMode`), `isatty_other.go` (char device fallback for other platforms); the old
  `term_windows.go`/`term_other.go` are removed. On Unix `/dev/null` is a char device but not a terminal, so
  input redirected from `/dev/null` is no longer treated as an interactive terminal (fixes non-interactive
  wizard/CI detection). `IsTerminal(nil)` and a closed file are `false`; test `isatty_test.go`.
- **Tests and docs**: `storage/session_entries_test.go`, `agent/system_session_test.go`,
  `tui/session_settings_test.go`, `term/isatty_test.go`; the `newGoRepo` test helper
  (`internal/tools/builtin/helpers_test.go`) now writes `.gitignore` ignoring `example` in the test repo;
  updated `readme.md` (RU + EN) and `AGENTS.md`.

---

## 2026-12-25 — Именование веток эволюции и автоматизация релизов (GitHub Actions, `scripts/release.ps1`)
## 2026-12-25 — Evolution branch naming and release automation (GitHub Actions, `scripts/release.ps1`)

### Русский
- **Именование веток эволюции** (`internal/tools/builtin/evolution.go`): ветка эволюции называется по
  короткому имени фичи — `evolution/<фича>` (например, `evolution/tree-navigation`,
  `evolution/release-automation`). `self_branch create` теперь требует `name` (без него — ошибка), а любое
  имя, не начинающееся с `evolution/`, получает префикс `evolution/` автоматически (`short-feature` →
  `evolution/short-feature`, `foo/bar` → `evolution/foo/bar`, `evolution/x` без изменений; `switch` —
  точные имена); прежний дефолт `evolution/<timestamp>-<hex>` удалён.
  Валидация имени (`ValidateBranchName`) и ограничения ролей (orchestrator/reviewer — только current/list)
  сохранены.
- **Релизный workflow** (`.github/workflows/release.yml`): запускается только по push тега `v*`, права
  `contents: write`. Job `test` (ubuntu: `go build ./...`, `go vet ./...`,
  `go test -count=1 ./...`); job `build` (матрица windows/amd64, linux/amd64, darwin/amd64, darwin/arm64,
  `CGO_ENABLED=0`, `-trimpath`, ldflags Version/Commit/Repository) собирает
  `dist/ares-<тег>-<goos>-<goarch>[.exe]` и загружает бинарники артефактами `ares-<goos>-<goarch>`;
  job `release` скачивает все артефакты в `dist/`, формирует один общий `checksums.txt` (SHA256 по всем
  `dist/ares-*`) и прикрепляет бинарники и контрольные суммы к GitHub Release
  (`gh release create --generate-notes --verify-tag`; если релиз уже есть — `gh release upload --clobber`)
  с `GITHUB_TOKEN`. Нужны включённые GitHub Actions в репозитории.
- **Скрипт релиза** (`scripts/release.ps1`): `[-Version <x.y.z.w>] [-Remote <r>] [-DryRun]` — требует
  чистую ветку `main`, вычисляет следующий 4-составной номер из существующих тегов `v*` (без тегов —
  `0.0.0.1`; `-Version` задаёт версию вручную, ведущая `v` допускается), отклоняет уже существующий тег,
  создаёт аннотированный тег `v<x.y.z.w>` и пушит его в `-Remote` (по умолчанию `origin`); `-DryRun` только
  печатает план.
- **Версионирование**: версии — аннотированные git-теги `v0.0.0.N` на `main` (начали с `v0.0.0.1`, текущий —
  `v0.0.0.2`). `scripts/build.ps1` и `go build` без ldflags берут Version из `git describe --tags --always`,
  т.е. из последнего тега релиза; документация и `AGENTS.md` обновлены (правило именования веток, раздел
  «Versions and releases», раскладка, тесты).
- **Тесты и документация**: `internal/tools/builtin/evolution_test.go` — `self_branch create` без `name`
  (ошибка), имя не с `evolution/` → префикс `evolution/`, невалидные/дублирующиеся имена, ограничения
  ролей, switch; обновлены `readme.md` (RU + EN) и `AGENTS.md`.

### English
- **Evolution branch naming** (`internal/tools/builtin/evolution.go`): an evolution branch is named after a
  short feature name — `evolution/<feature>` (e.g. `evolution/tree-navigation`,
  `evolution/release-automation`). `self_branch create` now requires `name` (missing → error), and any name
  not starting with `evolution/` gets the `evolution/` prefix automatically (`short-feature` →
  `evolution/short-feature`, `foo/bar` → `evolution/foo/bar`, `evolution/x` unchanged; `switch` keeps exact
  names); the old `evolution/<timestamp>-<hex>` default is removed. Name validation (`ValidateBranchName`) and role restrictions (orchestrator/reviewer — current/list
  only) are kept.
- **Release workflow** (`.github/workflows/release.yml`): triggered on a `v*` tag push only, permissions
  `contents: write`. Job `test` (ubuntu: `go build ./...`, `go vet ./...`,
  `go test -count=1 ./...`); job `build` (matrix windows/amd64, linux/amd64, darwin/amd64, darwin/arm64,
  `CGO_ENABLED=0`, `-trimpath`, ldflags Version/Commit/Repository) produces
  `dist/ares-<tag>-<goos>-<goarch>[.exe]` and uploads the binaries as artifacts
  `ares-<goos>-<goarch>`; job `release` downloads all artifacts into `dist/`, generates one shared
  `checksums.txt` (SHA256 over all `dist/ares-*`) and attaches the binaries and checksums to the GitHub Release
  (`gh release create --generate-notes --verify-tag`; if the release already exists — `gh release upload
  --clobber`) using `GITHUB_TOKEN`. GitHub Actions must be enabled on the repository.
- **Release script** (`scripts/release.ps1`): `[-Version <x.y.z.w>] [-Remote <r>] [-DryRun]` — requires a
  clean `main` branch, computes the next 4-part version from the existing `v*` tags (no tags → `0.0.0.1`;
  `-Version` sets the version explicitly, a leading `v` is accepted), rejects an existing tag, creates the
  annotated tag `v<x.y.z.w>` and pushes it to `-Remote` (default `origin`); `-DryRun` only prints the plan.
- **Versioning**: versions are annotated git tags `v0.0.0.N` on `main` (started from `v0.0.0.1`, current is
  `v0.0.0.2`). `scripts/build.ps1` and plain `go build` take Version from `git describe --tags --always`,
  i.e. from the latest release tag; docs and `AGENTS.md` updated (branch naming rule, "Versions and releases"
  section, layout, tests).
- **Tests and docs**: `internal/tools/builtin/evolution_test.go` — `self_branch create` without `name`
  (error), a name not starting with `evolution/` → `evolution/` prefix, invalid/duplicate names, role
  restrictions, switch;
  updated `readme.md` (RU + EN) and `AGENTS.md`.

---

## 2026-12-25 — Навигация по дереву сессии `/tree`, сводки покинутых веток и метки записей
## 2026-12-25 — Session tree navigation `/tree`, abandoned-branch summaries and entry labels

### Русский
- **Дерево сессии `/tree`** (полноэкранный TUI, `internal/interfaces/tui/app.go`, `format.go`): новая команда
  (реестр `suggest.go` — 24 встроенные команды, `tui.help` и i18n-строки en/ru обновлены). `/tree` открывает
  select-диалог со всеми записями сессии в DFS-порядке (`flattenTreeEntries`: отступы по глубине, `●` на
  активной ветке, вид/роль с превью до 80 рун, время и метка `[label]`). Для выбранной записи — меню
  действий (`openTreeEntryAction`): «Переключиться сюда» (`SetSessionLeaf`); «Изменить текст и
  переключиться» (только сообщения пользователя: лист → родитель записи, текст в редактор, отправка создаёт
  новую ветку); «Переключиться и суммировать покинутую ветку» (асинхронно, как `/compact`: горутина +
  отмена, статус и заметка со сводкой); «Задать метку…» (`inputDialog`, пусто — удалить); «Отмена».
  Без активной сессии/записей — сообщения.
- **Хранение дерева** (`internal/storage/tree.go`, `store.go`): `Entry.FromID`, новый тип записи
  `branch_summary` с envelope `{type:"branch_summary", id, parent_id, timestamp, summary, from_id}`;
  проекция в историю модели — user-сообщение `BranchSummaryPrefix + summary`
  (`[Summary of abandoned branch]\n…`), прежние сообщения не отбрасываются; `SetSessionLeaf` (пустой id
  очищает ветку, несуществующая запись/сессия — ошибка); `AddBranchSummary` (непустая сводка, запись
  цепляется к текущему листу и становится новым листом); `SetEntryLabel` и `Session.Labels`
  (`labels` в `sessions/<id>.json`, метка до 80 рун, пустая удаляет); `/fork` и `/clone` копируют метки
  только скопированных записей и сохраняют поля `branch_summary`.
- **Переключение ветки со сводкой** (`internal/agent/branch.go`): `AgentSystem.SwitchBranch(ctx, sessionID,
  targetEntryID, summarizeOld)` — валидация сессии/записи, no-op при том же листе; без сводки — просто
  `SetSessionLeaf`; иначе покидаемая ветка (записи после общего предка старого и нового листа) отбирается
  по сообщениям с содержимым (если их нет — переключение без сводки), суммируется LLM роли сессии (промпт
  RU/EN, лимиты 4000 рун на сообщение и 60000 всего, свежие сообщения важнее), usage пишется best-effort в
  `<session>.usage.jsonl`, затем `SetSessionLeaf(target)` и `AddBranchSummary(summary, oldLeaf)` с откатом
  листа на `oldLeaf` при ошибке записи сводки; при ошибке LLM/пустой сводке сессия не меняется.
- **Построчный режим** (`tui.go`): `/tree` печатает дерево (`FormatSessionTree`) с активным маркером,
  временем, метками и подсказкой, что переключение веток, правка сообщений и метки доступны в полноэкранном
  TUI.
- **Тесты и документация**: `storage/tree_nav_test.go` (`SetSessionLeaf`, `AddBranchSummary`, метки,
  fork/clone), `agent/branch_test.go` (`SwitchBranch`: без/со сводкой, RU/EN промпт, общий предок,
  ошибки/пустая сводка, no-op), `tui/tree_test.go` (диалог, действия, метки, сводка/отмена, end-to-end,
  `FormatSessionTree`, line-режим), тесты реестра команд; обновлены `readme.md` (RU + EN) и `AGENTS.md`.

### English
- **Session tree `/tree`** (fullscreen TUI, `internal/interfaces/tui/app.go`, `format.go`): new command
  (registry `suggest.go` — 24 builtins, `tui.help` and en/ru i18n strings updated). `/tree` opens a select
  dialog over all session entries in DFS order (`flattenTreeEntries`: depth indentation, `●` on the active
  branch, kind/role preview up to 80 runes, timestamp and `[label]`). The selected entry opens an action menu
  (`openTreeEntryAction`): "Switch here" (`SetSessionLeaf`); "Edit text and switch" (user messages only:
  leaf → entry parent, text into the editor, sending creates a new branch); "Switch and summarize old branch"
  (asynchronous like `/compact`: goroutine + cancel, status and summary note); "Set label…" (`inputDialog`,
  empty clears); "Cancel". No active session/entries — messages.
- **Tree storage** (`internal/storage/tree.go`, `store.go`): `Entry.FromID`, new `branch_summary` entry kind
  with envelope `{type:"branch_summary", id, parent_id, timestamp, summary, from_id}`; projected into the
  model history as a user message `BranchSummaryPrefix + summary` (`[Summary of abandoned branch]\n…`),
  earlier messages are kept; `SetSessionLeaf` (empty id clears the branch, unknown entry/session errors);
  `AddBranchSummary` (non-empty summary, appended to the current leaf and becomes the new leaf);
  `SetEntryLabel` and `Session.Labels` (`labels` in `sessions/<id>.json`, label up to 80 runes, empty
  removes); `/fork` and `/clone` copy labels of copied entries only and preserve `branch_summary` fields.
- **Branch switch with summary** (`internal/agent/branch.go`): `AgentSystem.SwitchBranch(ctx, sessionID,
  targetEntryID, summarizeOld)` — validates session/entry, same-leaf no-op; without summary — just
  `SetSessionLeaf`; otherwise the abandoned branch (entries after the common ancestor of the old and new
  leaf) keeps message entries with content (if none — switch without a summary) and is summarized by the
  session role's LLM (RU/EN prompt, 4000 runes per message / 60000 total, newest first), usage is recorded
  best-effort in `<session>.usage.jsonl`, then `SetSessionLeaf(target)` and `AddBranchSummary(summary,
  oldLeaf)` with leaf rollback to `oldLeaf` if appending the summary fails; an LLM error / empty summary
  leaves the session unchanged.
- **Line mode** (`tui.go`): `/tree` prints the tree (`FormatSessionTree`) with the active marker, timestamp,
  labels and a hint that switching branches, editing messages and labels are available in the fullscreen TUI.
- **Tests and docs**: `storage/tree_nav_test.go` (`SetSessionLeaf`, `AddBranchSummary`, labels,
  fork/clone), `agent/branch_test.go` (`SwitchBranch`: without/with summary, RU/EN prompt, common ancestor,
  errors/empty summary, no-op), `tui/tree_test.go` (dialog, actions, labels, summarize/cancel, end-to-end,
  `FormatSessionTree`, line mode), command registry tests; updated `readme.md` (RU + EN) and `AGENTS.md`.

---

## 2026-12-25 — Меню TUI в стиле Pi: настройки, модели, провайдеры, контекстные файлы `AGENTS.md`
## 2026-12-25 — Pi-style TUI menu: settings, models, providers, `AGENTS.md` context files

### Русский
- **Новые команды TUI** (реестр `commandSpecs` в `suggest.go`, 23 встроенные команды: попап, `/help` и
  подсказки аргументов): `/settings` (меню настроек), `/model [provider/model]`, `/thinking
  [low|medium|high|off]`, `/login [provider]`, `/logout`, `/session`, `/name [title]`, `/export [path]`,
  `/hotkeys`; обновлена статическая справка `tui.help`. В построчном режиме `/model <arg>` и
  `/thinking <arg>` применяются так же (без аргумента печатают текущее значение), `/session`, `/name`,
  `/export`, `/hotkeys` выводят текст, а `/settings`, `/login`, `/logout` печатают подсказку, что команда
  только для полноэкранного TUI (`tui.fullscreenOnly`).
- **Пресеты провайдеров** (`internal/providers/providers.go`): DeepSeek, OpenAI, Anthropic, OpenRouter,
  Ollama, LM Studio и `custom` (id, имя, API `openai`/`anthropic`, base URL, модели с пометками, нужен ли
  ключ, ссылка на ключ); хелперы `Presets`, `Find` (без учёта регистра), `Match` (по API и base URL без
  учёта регистра и концевых `/`; пустой URL и `custom` не матчатся), `ModelsFor`. Пресеты — справочные
  данные (endpoint, подсказка, список моделей), не живой каталог; OAuth-вход по подписке не добавлен.
- **`/login [provider]` / `/logout`** (полноэкранный режим): мастер быстрого подключения — провайдер
  (список или сразу пресет из аргумента) → API-ключ (только для пресетов с `NeedsKey=true`; маскированный
  ввод: Enter — оставить текущий, `-` — удалить сохранённый, значение — новый ключ) → base URL (в поле
  маскированный URL, неизменный ввод сохраняет исходный; пусто — URL пресета, для `custom` обязательно;
  `http`/`https` с непустым хостом, иначе ошибка и повтор; концевой `/` убирается) → модель (список
  моделей пресета с пометкой «по умолчанию» + «своя модель…», для `custom` обязательный ввод; поле
  предзаполнено моделью по умолчанию). В конце одной транзакцией пишутся `ARES_PROVIDER` (= API пресета),
  `ARES_BASE_URL`, `ARES_MODEL` и ключ (значение → `AI_API_KEY` с удалением `ARES_API_KEY`, `-` → удаление
  обоих, Enter → без изменений); при обязательном ключе без сохранённого ключа в статус добавляется
  предупреждение; Esc отменяет мастер. `/logout` с подтверждением удаляет оба ключа
  `AI_API_KEY`/`ARES_API_KEY`, не меняя провайдера, модель и URL. Неизвестный пресет — ошибка.
- **`/model` и `/thinking`**: `/model` без аргумента — пикер моделей всех пресетов (текущая помечена,
  модель по умолчанию пресета помечена «по умолчанию»), строка текущей модели вне списков и «своя
  модель…» (свободный id, сохраняется только `ARES_MODEL`); с аргументом — сразу: модель пресета
  текущего провайдера (напр. `openai/gpt-4o-mini` у OpenRouter) меняет только `ARES_MODEL`,
  `пресет/модель` (известный пресет с непустым base URL, не `custom`) переключает
  `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`, иначе весь аргумент — id модели для текущего провайдера
  (`ARES_MODEL`), API-ключ не меняется. `/thinking` без аргумента — пикер «(не задано)/low/medium/high»;
  `low`/`medium`/`high` пишут `ARES_REASONING_EFFORT`, `off`/`none`/`unset` удаляют ключ, неизвестный
  уровень — ошибка.
- **`/settings`** (полноэкранный режим): меню с возвратом после каждого пункта — подключение провайдера
  (`/login`), модель (`/model`), размышления (`/thinking`), base URL (маскированный показ и ввод, пусто —
  удалить `ARES_BASE_URL`, иначе проверка `http`/`https` с непустым хостом), API-ключ (маскированный ввод:
  пусто — оставить, `-` — удалить оба ключа, значение → `AI_API_KEY` + удаление алиаса), язык (`ARES_LANG`,
  подписи меняются после перезапуска), таймаут LLM (`ARES_LLM_TIMEOUT`), окно контекста
  (`ARES_CONTEXT_WINDOW`), резерв сжатия (`ARES_COMPACT_RESERVE`), хранить токенов при сжатии
  (`ARES_COMPACT_KEEP_TOKENS`, положительные целые), режим очереди (`ARES_QUEUE_MODE`, применяется сразу).
  Все изменения идут через новый `app.Runtime.PersistSettings`: валидация конфига и ролей, обновление
  окружения процесса (с откатом при ошибке) и запись в SQLite-базу `ares.db` одной транзакцией, затем
  `Config`/`Roles`/`Primary` — новые настройки действуют в шапке и со следующего хода (для ролей без
  переопределений; иначе в статус добавляется предупреждение о переопределении роли).
- **`/session`, `/name`, `/export`, `/hotkeys`**: `/session` — сведения о сессии (id, название, роль,
  проект, задача, явные и эффективные workspace, число сообщений, usage: вызовы LLM, токены, длительность;
  info-диалог в полноэкранном режиме, текст в построчном); `/name [title]` — показать или переименовать
  сессию: секреты маскируются (`security.Redact`), длина ограничена 200 рунами, пустое имя — ошибка без
  переименования (`Storage.RenameSession`); `/export [path]` — экспорт сессии: по умолчанию каталог —
  первый эффективный workspace сессии (если runtime workspace не задан явно `Tctx.WorkspaceExplicit`),
  иначе runtime workspace, файл `<каталог>/<id>.html`, для расширения `.jsonl` — JSONL (заголовок
  `type:"session"` с id, title, role, project, workspaces, created_at + видимые сообщения активной ветки),
  иначе автономный HTML с экранированием; guard по реальным путям (`RealpathOfNearestExisting`: symlink/
  junction разрешаются по компонентам), цель — внутри реального корня (эффективные workspace, runtime
  workspace или корень АРЭС) и не в реальных `dataDir`/`knowledgeDir` (`IsInsideDir`), сегменты `.git`/
  `.env*` проверяются относительно самого глубокого совпавшего корня (предки вроде `.env-backups`
  разрешены), каталоги создаются, запись атомарная; `/hotkeys` — справка по клавишам (`tui.help.keys`,
  теперь и клавиши диалогов/поля ввода); ошибки в транскрипте маскируют URL (`MaskURLs`).
- **Диалог ввода** (`internal/interfaces/tui/input.go`, `inputDialog`): однострочное поле с курсором,
  печать/вставка (чистится `cleanSingleLine`), Backspace/Delete, стрелки, Home/End, Ctrl+A/E/U/K/W, Enter —
  принять, Esc/Ctrl+C — отмена; маскированный режим показывает `*` на руну; используется полями `/settings`,
  мастером `/login` и вводом своей модели. В подсказках диалогов/описаниях команд — новые строки en/ru.
- **Контекстные файлы `AGENTS.md`** (`internal/agent/system.go`): `<workspace>/AGENTS.md` из каждого
  эффективного workspace сессии добавляется в системный промпт (в `ExtraPrompts` после промптов
  интеграций) с заголовком `# Инструкции из workspace: <путь>` / `# Workspace instructions: <path>` по
  языку; берутся только обычные файлы (не symlink/junction и не каталог; `os.Lstat`), пустые/отсутствующие
  пропускаются, пути дедуплицируются (без учёта регистра на Windows), порядок — порядок workspace'ов;
  один файл усекается до 32 КиБ, общая квота 96 КиБ считается на каждый добавленный блок целиком, включая
  локализованный заголовок, перевод строки и маркер усечения `…(truncated)` (UTF-8-руны не рвутся);
  бюджет проверяется до чтения файла, файл, который не влезает, пропускается, не мешая следующим
  (меньшим); субагенты наследуют контекстные файлы через свои workspace'ы.
- **Уточнения после ревью**:
  - `/model <arg>`: если весь аргумент — модель пресета текущего провайдера (`providers.ModelsFor`, напр.
    `openai/gpt-4o-mini` у OpenRouter) → только `ARES_MODEL`; иначе `пресет/модель` для пресета `Find` с
    непустым base URL и не `custom` → провайдер + base URL + модель (пустая модель после `пресет/` —
    ошибка); иначе весь аргумент — `ARES_MODEL`; `/model custom/foo` больше не пишет пустой base URL;
    «custom…» в пикере (`persistModelOnly`) сохраняет только `ARES_MODEL`; модель по умолчанию пресета
    помечена «по умолчанию» в списках `/model` и `/login`, а поля своей модели предзаполняются ею.
  - `/login`: шаг API-ключа пропускается для пресетов с `NeedsKey=false` (`ollama`, `lmstudio`, `custom`);
    если ключ обязателен, введён пусто и сохранённого ключа нет — предупреждение `tui.login.noKeyWarning`
    в статусе «Подключено». Base URL проверяется разбором URL (`validHTTPURL`: `http`/`https` и непустой
    хост, `https://` без хоста отклоняется) и в `/settings`, и в `/login`; URL в меню и подсказках
    показываются маскированными (`displayURL`), неизменный маскированный ввод сохраняет исходный URL;
    `addError` маскирует URL (`MaskURLs`).
  - `/name`: маскирование секретов и лимит 200 рун; `/export`: guard по реальным путям (см. выше),
    каталог по умолчанию — первый эффективный workspace без явного runtime workspace.
  - Предупреждение о переопределении роли (`roleOverrideWarning`): меню пишет глобальные `ARES_*`, а
    приоритет у роли — env роли (`ARES_<ROLE>_*`) > `roles.json` > глобальные настройки; если primary-роль
    всё ещё использует своё значение, к статусу `/model`, `/thinking`, `/login`, base URL и таймаута в
    `/settings` (и к выводу `/model`/`/thinking` в построчном режиме) добавляется предупреждение с
    эффективным значением роли (`tui.menu.roleOverride`).
  - `Runtime.PersistSettings`: пустой `SettingsDir` отклоняется; новые `Config`/`Roles` валидируются на
    объединённом env (env процесса + пробелы из `r.Env`) до любых изменений; затем env процесса меняется с
    откатом при ошибке; база пишется одной транзакцией (ошибка БД откатывает env); `Config`/`Roles`/
    `Primary` присваиваются только после успеха; update побеждает delete в том же вызове.
  - Статический `tui.help` проверяется тестом против реестра команд (`TestStaticHelpListsAllCommands`).
- **Документация и i18n**: `readme.md` (RU+EN, раздел «Меню настроек, моделей и подключение
  провайдеров» / «Settings, models and provider connect», списки команд, контекстные файлы, «Основа —
  Pi»), `AGENTS.md`; новые ключи `tui.*` (en/ru) для команд, меню, мастера, экспорта и диалога ввода.
- **Тесты**: `internal/providers/providers_test.go` (`Presets` — порядок/уникальность/полнота, `Find`,
  `Match`, `ModelsFor`, совпадение дефолтов с АРЭС), `app_test.go` (`PersistSettings`: БД + окружение +
  перечитывание ролей, удаление ключей, nil `Env`, `TestPersistSettingsMergesCustomEnv`,
  `TestPersistSettingsEmptySettingsDir`, `TestPersistSettingsInvalidRolesLeavesNoPartialState`,
  `TestPersistSettingsRollsBackEnvOnDBError`, `TestPersistSettingsUpdateWinsOverDelete`),
  `tui/input_test.go` (редактирование/курсор, Enter/Esc/Ctrl+C, маска, вставка, узкая ширина),
  `tui/menu_test.go` (пикер/аргументы `/model`, `TestModelArgResolution`, `TestDefaultModelMarkersAndPrefill`,
  `/thinking`, мастер `/login` deepseek/custom/очистка ключа/неизвестный провайдер/отмена base URL,
  `TestLoginOllamaSkipsKeyAndNoKeyWarning`, `TestURLValidationMaskingAndAddError`,
  `TestLoginBaseURLMaskedDisplayAndRestore`, `/logout`, `/settings` очередь/таймаут/язык/контекст/base
  URL/API-ключ с записью в БД, `TestNameRedactionAndLimit`, `/session`, `/export`
  HTML/JSONL/защита путей/`TestExportEffectiveWorkspaceAndGuards`/`TestExportSymlinkGuards`,
  `TestRoleOverrideWarning`, `/hotkeys`, команды меню в построчном режиме, `/model` end-to-end в
  полноэкранном TUI), `agent/context_test.go` (`AGENTS.md`: один/несколько workspace и порядок,
  пропуск отсутствующего/пустого/каталога/symlink, усечение файла и общий лимит,
  `TestContextFilesTotalCapCountsHeaders`, `TestContextFilesSmallLaterFileAfterUnfitLarge`, сохранение
  промптов интеграций), `suggest_test.go` (`TestStaticHelpListsAllCommands`).

### English
- **New TUI commands** (`commandSpecs` registry in `suggest.go`, 23 builtin commands: popup, `/help` and
  argument hints): `/settings` (settings menu), `/model [provider/model]`, `/thinking
  [low|medium|high|off]`, `/login [provider]`, `/logout`, `/session`, `/name [title]`, `/export [path]`,
  `/hotkeys`; the static `tui.help` text is updated. In line mode `/model <arg>` and `/thinking <arg>` apply
  the same way (without an argument they print the current value), `/session`, `/name`, `/export`,
  `/hotkeys` print text, and `/settings`, `/login`, `/logout` print a hint that the command needs the
  fullscreen TUI (`tui.fullscreenOnly`).
- **Provider presets** (`internal/providers/providers.go`): DeepSeek, OpenAI, Anthropic, OpenRouter, Ollama,
  LM Studio and `custom` (id, display name, API `openai`/`anthropic`, base URL, models with short notes,
  whether a key is needed, key hint URL); helpers `Presets`, `Find` (case-insensitive), `Match` (by API and
  base URL, case-insensitive, trailing `/` ignored; an empty URL and `custom` never match), `ModelsFor`.
  Presets are lookup data (endpoint, hint, model list), not a live catalog; subscription OAuth login was not
  added.
- **`/login [provider]` / `/logout`** (fullscreen mode): quick connect wizard — provider (a list or the
  preset straight from the argument) → API key (only for presets with `NeedsKey=true`; masked input: Enter
  keeps the current key, `-` clears the stored one, a value is a new key) → base URL (the field shows the
  masked URL, an unchanged value keeps the original; empty keeps the preset URL, required for `custom`;
  `http`/`https` with a non-empty host, otherwise an error and the step repeats; a trailing `/` is stripped) →
  model (the preset model list with the default marked "default" + "custom…", an id is required for `custom`;
  the input is prefilled with the default model). At the end one transaction writes `ARES_PROVIDER` (= the
  preset API), `ARES_BASE_URL`, `ARES_MODEL` and the key (a value → `AI_API_KEY` with `ARES_API_KEY` deleted,
  `-` → both deleted, Enter → unchanged); when a key is required but none is stored, a warning is added to
  the status; Esc cancels the wizard. `/logout` with confirmation deletes both `AI_API_KEY`/`ARES_API_KEY`
  without changing the provider, model or URL. An unknown preset is an error.
- **`/model` and `/thinking`**: `/model` without an argument — a picker of all preset models (the current
  one is marked, the preset default model is marked "default"), a row for the current model when not listed
  and "custom…" (free-form id, only `ARES_MODEL` is saved); with an argument it applies immediately: a model
  of the current provider's preset (e.g. `openai/gpt-4o-mini` under OpenRouter) changes only `ARES_MODEL`,
  `preset/model` (a known preset with a non-empty base URL, not `custom`) switches
  `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`, otherwise the whole argument is the model id for the current
  provider (`ARES_MODEL`); the API key is untouched. `/thinking` without an argument — a picker
  "(unset)/low/medium/high"; `low`/`medium`/`high` write `ARES_REASONING_EFFORT`, `off`/`none`/`unset`
  delete the key, an unknown level is an error.
- **`/settings`** (fullscreen mode): a menu returning to itself after every item — provider connection
  (`/login`), model (`/model`), thinking (`/thinking`), base URL (masked display and input, empty deletes
  `ARES_BASE_URL`, otherwise `http`/`https` with a non-empty host), API key (masked input: empty keeps, `-`
  deletes both keys, a value → `AI_API_KEY` + alias deleted), language (`ARES_LANG`, labels change after a
  restart), LLM timeout (`ARES_LLM_TIMEOUT`), context window (`ARES_CONTEXT_WINDOW`), compaction reserve
  (`ARES_COMPACT_RESERVE`), compaction keep tokens (`ARES_COMPACT_KEEP_TOKENS`, positive integers), queue mode
  (`ARES_QUEUE_MODE`, applied immediately). All changes go through the new `app.Runtime.PersistSettings`:
  config and roles are validated, the process env is updated (rolled back on error) and the `ares.db` SQLite
  DB is written in one transaction, then `Config`/`Roles`/`Primary` are reassigned — the header and the next
  turns use the new settings (for roles without overrides; otherwise the status gets a role override warning).
- **`/session`, `/name`, `/export`, `/hotkeys`**: `/session` — session details (id, title, role, project,
  task, explicit and effective workspaces, message count, usage: LLM calls, tokens, duration; an info dialog
  in fullscreen mode, text in line mode); `/name [title]` — show or rename the session: secrets are redacted
  (`security.Redact`), the title is capped at 200 runes, an empty name is an error without renaming
  (`Storage.RenameSession`); `/export [path]` — session export: the default directory is the session's first
  effective workspace unless the runtime workspace is explicit (`Tctx.WorkspaceExplicit`), else the runtime
  workspace, the default file is `<dir>/<id>.html`, for a `.jsonl` extension JSONL (a `type:"session"` header
  with id, title, role, project, workspaces, created_at + the visible messages of the active branch),
  otherwise standalone HTML with escaping; the guard works on real paths (`RealpathOfNearestExisting`:
  symlinks/junctions resolved component-wise), the target must stay inside a real root (effective
  workspaces, runtime workspace or the ARES root) and outside the real `dataDir`/`knowledgeDir`
  (`IsInsideDir`), `.git`/`.env*` segments are checked relative to the deepest matched root (ancestors like
  `.env-backups` are allowed), parent dirs are created and the write is atomic; `/hotkeys` — keyboard
  shortcuts help (`tui.help.keys`, now also dialog/input keys); transcript errors mask URLs (`MaskURLs`).
- **Input dialog** (`internal/interfaces/tui/input.go`, `inputDialog`): a single-line field with a cursor,
  typing/paste (cleaned by `cleanSingleLine`), Backspace/Delete, arrows, Home/End, Ctrl+A/E/U/K/W, Enter
  accepts, Esc/Ctrl+C cancels; the masked mode shows `*` per rune; used by `/settings` fields, the `/login`
  wizard and the custom model input. Dialog/command hints and descriptions got new en/ru strings.
- **`AGENTS.md` context files** (`internal/agent/system.go`): `<workspace>/AGENTS.md` from every effective
  workspace of the session is appended to the system prompt (in `ExtraPrompts` after the integration
  prompts) with the header `# Workspace instructions: <path>` / `# Инструкции из workspace: <path>` per
  language; only regular files are used (not symlinks/junctions or directories; `os.Lstat`), empty/missing
  ones are skipped, paths are deduped (case-insensitively on Windows), order = workspace order; one file is
  truncated to 32 KiB, and the 96 KiB total quota counts every added block whole, including the localized
  header, the newline and the `…(truncated)` marker (UTF-8 runes are never split); the budget is checked
  before reading a file, and a file that does not fit is skipped without blocking later (smaller) files;
  subagents inherit the context files through their workspaces.
- **Review-round refinements**:
  - `/model <arg>`: if the whole argument is a model of the current provider's preset
    (`providers.ModelsFor`, e.g. `openai/gpt-4o-mini` under OpenRouter) → only `ARES_MODEL`; otherwise
    `preset/model` for a `Find` preset with a non-empty base URL and not `custom` → provider + base URL +
    model (an empty model after `preset/` is an error); otherwise the whole argument is `ARES_MODEL`;
    `/model custom/foo` no longer writes an empty base URL; the picker "custom…" (`persistModelOnly`) saves
    only `ARES_MODEL`; the preset default model is marked "default" in the `/model` and `/login` lists and
    prefills the custom model inputs.
  - `/login`: the API key step is skipped for presets with `NeedsKey=false` (`ollama`, `lmstudio`, `custom`);
    when a key is required, the input is empty and no key is stored — the `tui.login.noKeyWarning` warning is
    added to the "Connected" status. The base URL is validated by URL parsing (`validHTTPURL`: `http`/`https`
    and a non-empty host, `https://` without a host is rejected) in both `/settings` and `/login`; URLs in
    menus and prompts are shown masked (`displayURL`), and an unchanged masked value keeps the original raw
    URL; `addError` masks URLs (`MaskURLs`).
  - `/name`: secret redaction and the 200-rune limit; `/export`: real-path guard (see above), default
    directory = first effective workspace without an explicit runtime workspace.
  - Primary role override warning (`roleOverrideWarning`): the menu writes global `ARES_*`, while a role
    resolves with the precedence per-role env (`ARES_<ROLE>_*`) > `roles.json` > global settings; if the
    primary role still resolves its own value, a warning with the role's effective value
    (`tui.menu.roleOverride`) is appended to the statuses of `/model`, `/thinking`, `/login`, base URL and
    timeout in `/settings` (and to line-mode `/model`/`/thinking` output).
  - `Runtime.PersistSettings`: an empty `SettingsDir` is rejected; new `Config`/`Roles` are validated on the
    merged env (process env + gaps filled from `r.Env`) before any change; then the process env is mutated
    with rollback on error; the DB is written in one transaction (a DB error rolls the env back);
    `Config`/`Roles`/`Primary` are assigned only after success; an update wins over a delete in the same
    call.
  - The static `tui.help` catalog is checked against the command registry by a test
    (`TestStaticHelpListsAllCommands`).
- **Docs and i18n**: `readme.md` (RU+EN, the "Settings, models and provider connect" / «Меню настроек,
  моделей и подключение провайдеров» section, command lists, context files, "Based on Pi"), `AGENTS.md`;
  new `tui.*` keys (en/ru) for commands, menu, wizard, export and the input dialog.
- **Tests**: `internal/providers/providers_test.go` (`Presets` order/uniqueness/completeness, `Find`,
  `Match`, `ModelsFor`, defaults matching ARES defaults), `app_test.go` (`PersistSettings`: DB + env + roles
  reload, key deletion, nil `Env`, `TestPersistSettingsMergesCustomEnv`,
  `TestPersistSettingsEmptySettingsDir`, `TestPersistSettingsInvalidRolesLeavesNoPartialState`,
  `TestPersistSettingsRollsBackEnvOnDBError`, `TestPersistSettingsUpdateWinsOverDelete`),
  `tui/input_test.go` (editing/cursor, Enter/Esc/Ctrl+C, masking, paste, narrow width), `tui/menu_test.go`
  (`/model` picker/args, `TestModelArgResolution`, `TestDefaultModelMarkersAndPrefill`, `/thinking`,
  `/login` wizard deepseek/custom/key clear/unknown provider/base URL cancel,
  `TestLoginOllamaSkipsKeyAndNoKeyWarning`, `TestURLValidationMaskingAndAddError`,
  `TestLoginBaseURLMaskedDisplayAndRestore`, `/logout`, `/settings` queue/timeout/language/context/base
  URL/API key with DB persistence, `TestNameRedactionAndLimit`, `/session`, `/export`
  HTML/JSONL/path guards/`TestExportEffectiveWorkspaceAndGuards`/`TestExportSymlinkGuards`,
  `TestRoleOverrideWarning`, `/hotkeys`, line-mode menu commands, fullscreen `/model` end-to-end),
  `agent/context_test.go` (`AGENTS.md`: single/multiple workspaces and order, missing/empty/dir/symlink
  skipped, per-file truncation and total cap, `TestContextFilesTotalCapCountsHeaders`,
  `TestContextFilesSmallLaterFileAfterUnfitLarge`, integration prompts preserved), `suggest_test.go`
  (`TestStaticHelpListsAllCommands`).

---

## 2026-12-24 — Сессии: несколько рабочих каталогов, проекты, избранное, задача трекера и поиск
## 2026-12-24 — Sessions: multiple workspaces, projects, favorites, tracker task link and search

### Русский
- **Рабочие каталоги сессии** (`internal/storage/links.go`, `Session.workspaces`): у сессии появился список
  явных рабочих каталогов (абсолютные нормализованные пути, без дублей; их может быть несколько, в том
  числе из разных VCS/репозиториев). Новые сессии (`PrepareRun` в `internal/app`, веб-API
  `POST /api/sessions`, RPC `new_session`) запоминают начальный runtime workspace; у существующих сессий
  ссылки не меняются. Операции хранилища: `SetSessionWorkspaces`, `AddSessionWorkspace`,
  `RemoveSessionWorkspace` (возвращает признак `removed`), `SetSessionProject`, `SetSessionTask`,
  `EffectiveProjects` и `EffectiveWorkspaces` (эффективные workspace = явные workspace сессии + пути
  привязанного проекта + пути проектов её задачи, дедупликация с сохранением порядка).
- **Проекты и избранное**: проект — заранее настроенный именованный набор каталогов (`projects.json`);
  сессия привязывается к проекту (`Session.project`) и/или к произвольным каталогам. Избранные каталоги
  хранятся в `$ARES_DATA_DIR/favorites.json` (сортировка без учёта регистра; `ListFavorites`,
  `AddFavorite` — идемпотентно, `RemoveFavorite`); избранный каталог быстро привязывается к сессии.
- **Задача трекера**: `SetSessionTrackerTask(sessionID, source, ref, title, description)` находит задачу с
  тем же `source` (без учёта регистра) и `source_ref` или создаёт новую (`title` по умолчанию = `ref`),
  связывает её с сессией; отвязка или перепривязка сессии (`SetSessionTask(id, "")`) убирает её из
  `session_ids` старой задачи, а сама задача остаётся.
- **Поиск сессий** (`SearchSessions(SessionFilter{Workspace, Project, Task})`): по workspace (точный путь
  или сессии, чей эффективный workspace лежит внутри указанного каталога), по проекту (подстрока без учёта
  регистра в именах эффективных проектов), по задаче (подстрока без учёта регистра в id/заголовке/
  `source`/`source_ref`/описании связанной задачи); сочетание фильтров — И; сортировка как у списка
  сессий (`updated_at` по убыванию, затем id).
- **Runtime и тулы**: `AgentSystem.Run` определяет эффективные workspace хода: явный
  `--workspace`/`ARES_WORKSPACE` (`Ctx.WorkspaceExplicit`) становится workspace по умолчанию и первым
  элементом эффективного списка, а сохранённые workspace сессии (`EffectiveWorkspaces`: явные + пути
  проекта/задачи) идут после него как дополнительные корни (дедупликация); без явного override побеждают
  сохранённые `EffectiveWorkspaces`, а workspace рантайма — фолбэк, если у сессии их нет; при
  делегировании используется `RunOptions.WorkspaceDirs`. Заполняются `ToolContext.WorkspaceDirs`/первый
  `WorkspaceDir`, в системный промпт добавляется строка «Дополнительные workspaces сессии» (при
  нескольких), субагенты наследуют workspace родителя. `workspace_list/read/write` и `shell_exec` работают
  во всех разрешённых корнях сессии (относительные пути — от workspace по умолчанию, абсолютные — из
  любого корня; те же защиты: `.git`, `.env*`, каталоги данных, выход через symlink/junction запрещён).
- **CLI, TUI, веб**: `ares sessions list [--workspace <dir>] [--project <имя>] [--task <запрос>] [--json]`,
  `ares sessions show <id> [--json]`, `ares sessions attach <id> [--workspace <dir>]... [--favorite <dir>]...
  [--project <имя>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]]`,
  `ares sessions detach <id> [--workspace <dir>]... [--project] [--task]`, `ares favorites add|remove|list
  [--json]`; в TUI — `/project`, `/workspace`, `/favorite`, `/task` и `/sessions [--workspace <dir>]
  [--project <имя>] [--task <запрос>]` (`/workspace rm` сообщает об удалении только реально привязанного
  пути; парсер фильтра отвергает пропущенные значения вроде `--workspace --project`; описания сессий в
  списках/диалогах показывают проект, задачу и эффективные workspace); в веб-API — поиск
  `GET /api/sessions?workspace=&project=&task=` и поля сессии `workspaces`/`project` (детали сессии
  отдают `effective_workspaces`/`effective_projects` и задачу).
- **i18n и документация**: новые строки для команд/ошибок (en/ru); `readme.md` (RU+EN), `AGENTS.md` —
  описание рабочих каталогов сессии, проектов/избранного, связи с задачей трекера и поиска.
- **Тесты**: хранилище (`links_test.go`: избранное — добавление/удаление/сортировка/идемпотентность/
  повреждённый файл, workspaces сессии, проект/задача/трекер, переиспользование задачи и отвязка,
  `EffectiveProjects`/`EffectiveWorkspaces`, поиск по workspace/проекту/задаче и И), `PrepareRun`/веб
  `POST /api/sessions`/RPC `new_session` сохраняют начальный workspace новой сессии и не трогают
  существующую, явный override workspace первым в эффективном списке, многокорневые
  `workspace_*`/`shell_exec`, наследование и строка промпта в агенте, парсер фильтра TUI и подписи связей
  сессии.

### English
- **Session workspaces** (`internal/storage/links.go`, `Session.workspaces`): a session now has a list of
  explicit working directories (absolute normalized paths, deduped; several are allowed, possibly from
  different VCS/repositories). New sessions (`PrepareRun` in `internal/app`, web API `POST /api/sessions`,
  RPC `new_session`) persist their initial runtime workspace; existing sessions keep their links. Storage
  API: `SetSessionWorkspaces`, `AddSessionWorkspace`, `RemoveSessionWorkspace` (returns a `removed` flag),
  `SetSessionProject`, `SetSessionTask`, `EffectiveProjects` and `EffectiveWorkspaces` (effective workspaces
  = explicit session workspaces + linked project paths + linked task project paths, deduped preserving
  order).
- **Projects and favorites**: a project is a preconfigured named set of directories (`projects.json`); a
  session links to a project (`Session.project`) and/or arbitrary directories. Favorite directories live in
  `$ARES_DATA_DIR/favorites.json` (case-insensitive sort; `ListFavorites`, `AddFavorite` — idempotent,
  `RemoveFavorite`); a favorite directory can be attached to a session quickly.
- **Tracker task**: `SetSessionTrackerTask(sessionID, source, ref, title, description)` finds a task with
  the same `source` (case-insensitive) and `source_ref` or creates one (`title` defaults to `ref`), links it
  to the session; detaching or relinking the session (`SetSessionTask(id, "")`) removes it from the old
  task's `session_ids`, while the task itself stays.
- **Session search** (`SearchSessions(SessionFilter{Workspace, Project, Task})`): by workspace (exact path
  or sessions whose effective workspace is inside the given directory), by project (case-insensitive
  substring of effective project names), by task (case-insensitive substring of linked task id/title/
  `source`/`source_ref`/description); filters combine with AND; sorted like the session list (`updated_at`
  desc, then id).
- **Runtime and tools**: `AgentSystem.Run` resolves the turn's effective workspaces: an explicit
  `--workspace`/`ARES_WORKSPACE` (`Ctx.WorkspaceExplicit`) is the default workspace and the first entry of
  the effective list, with the session's stored workspaces (`EffectiveWorkspaces`: explicit + project/task
  paths) following as additional roots (deduped); without the explicit override the stored
  `EffectiveWorkspaces` win, and the runtime workspace is only a fallback when the session has none;
  `RunOptions.WorkspaceDirs` is used for delegation. It fills `ToolContext.WorkspaceDirs`/first
  `WorkspaceDir`, adds the "Additional session workspaces" prompt line (when several), and passes the
  parent's workspaces to delegated subagents. `workspace_list/read/write` and `shell_exec` work across
  all allowed session roots (relative paths from the default workspace, absolute paths inside any root; same
  protections: `.git`, `.env*`, data dirs, symlink/junction escapes denied).
- **CLI, TUI, web**: `ares sessions list [--workspace <dir>] [--project <name>] [--task <query>] [--json]`,
  `ares sessions show <id> [--json]`, `ares sessions attach <id> [--workspace <dir>]... [--favorite <dir>]...
  [--project <name>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]]`,
  `ares sessions detach <id> [--workspace <dir>]... [--project] [--task]`, `ares favorites add|remove|list
  [--json]`; TUI commands `/project`, `/workspace`, `/favorite`, `/task` and `/sessions [--workspace <dir>]
  [--project <name>] [--task <query>]` (`/workspace rm` reports "removed" only for a path actually attached;
  the filter parser rejects missing values such as `--workspace --project`; session rows/dialog descriptions
  show project, task and effective workspaces); web API search `GET /api/sessions?workspace=&project=&task=`
  and session fields `workspaces`/`project` (session detail returns
  `effective_workspaces`/`effective_projects` and the task).
- **i18n and docs**: new keys for commands/errors (en/ru); `readme.md` (RU+EN), `AGENTS.md` — session
  workspaces, projects/favorites, tracker task link and search.
- **Tests**: storage (`links_test.go`: favorites add/remove/sort/idempotency/corrupted file, session
  workspaces, project/task/tracker links, task reuse and detach/relink, `EffectiveProjects`/`EffectiveWorkspaces`,
  search by workspace/project/task and AND), `PrepareRun`/web `POST /api/sessions`/RPC `new_session`
  persisting a new session's initial workspace and leaving existing ones untouched, explicit workspace
  override first in the effective list, multi-root `workspace_*`/`shell_exec`, agent inheritance and prompt
  line, TUI filter parser and session link descriptions.

---

## 2026-12-24 — Ввод во время хода (queue/steer), Shift+Enter и Ctrl+Enter
## 2026-12-24 — Input while a turn runs (queue/steer), Shift+Enter and Ctrl+Enter

### Русский
- **Клавиши полноэкранного TUI**: `Alt+Enter` больше не используется (на Windows он открывает полноэкранный
  терминал и игнорируется), перенос строки — `Shift+Enter` (фолбэк `Ctrl+J` в терминалах без расширенного
  ввода). `Ctrl+Enter` переключает режим отправки сообщений во время хода: «в очередь» (`queue`) /
  «дополнение агенту» (`steer`); режим и число сообщений в очереди показывает футер.
- **Расширенный ввод терминала**: при старте полноэкранный TUI включает kitty keyboard protocol
  (disambiguate) и xterm modifyOtherKeys и выключает их на выходе, чтобы различать Shift+Enter и
  Ctrl+Enter; декодер клавиш (`internal/term`) разбирает `CSI u` и `CSI 27;mod;code~`. Терминалы без
  поддержки молча игнорируют последовательности и остаются на Enter/Ctrl+J.
- **Ввод во время хода агента**: в полноэкранном TUI ввод больше не блокируется. В режиме `queue`
  (по умолчанию) отправленные сообщения встают в очередь как пользовательские и автоматически запускаются
  следующими ходами после завершения текущего (в том числе после отмены); в режиме `steer` сообщение
  вставляется в идущий ход. Не успевшие попасть в завершившийся ход сообщения не теряются — при
  завершении хода остаток очереди (`Drain`) возвращается в очередь следующих ходов, блок пользователя не
  дублируется. Во время `/compact` ввод по-прежнему занят.
- **Очереди агента** (новый `internal/agent/queue.go`, по механизму Pi): `MessageQueue` с потоками
  steering/follow-up (`Steer`, `FollowUp`, `Clear`, `Pending`, `Drain`, FIFO). Цикл агента
  (`RunAgentOptions.Queue`) после каждого ответа и его инструментов вставляет ожидающие steering-сообщения
  как пользовательские (секреты маскируются) и продолжает ход даже без tool_calls; follow-up вставляются,
  только когда агент готов завершить ход и steering пуст; сообщения учитываются в лимите шагов.
- **Настройка `ARES_QUEUE_MODE`**: `queue` (по умолчанию) | `steer`; `Ctrl+Enter` переключает режим и
  сохраняет его в SQLite-базу настроек (`~/.ares/ares.db`, ключ `ARES_QUEUE_MODE`, через `internal/settings`);
  переменная окружения процесса важнее сохранённого значения; неизвестное значение нормализуется в `queue`
  (`config.NormalizeQueueMode`).
- **i18n и документация**: новые строки `tui.queue.modeQueue`/`modeSteer`/`queued`/`sentSteer` и обновлённые
  подсказки футера/`/help` (en/ru); `readme.md` (RU+EN), `AGENTS.md`, `.env.example` — клавиши, ввод во время
  хода, настройка и терминальные заметки.
- **Тесты**: декодирование `CSI u` и modifyOtherKeys (Shift+Enter/Ctrl+Enter/Ctrl+J, модификаторы, битые
  последовательности), `MessageQueue` и инъекция очереди в цикле агента (steering без tool_calls, steer после
  инструментов, follow-up при завершении, маскировка секретов, пустой текст/nil, лимит шагов),
  полноэкранный TUI (новые клавиши переноса, переключение режима Ctrl+Enter с сохранением в `ares.db`,
  очередь и автостарт следующего хода, steer в идущий ход, однократный блок пользователя, возврат остатка
  очереди), `ARES_QUEUE_MODE` в конфиге.

### English
- **Fullscreen TUI keys**: `Alt+Enter` is no longer used (on Windows it opens the fullscreen terminal and is
  ignored); newline is `Shift+Enter` (fallback `Ctrl+J` in terminals without enhanced input). `Ctrl+Enter`
  toggles the message-submission mode while a turn runs: "queue" (`queue`) / "steer" (`steer`); the footer
  shows the mode and the number of queued messages.
- **Enhanced terminal input**: on startup the fullscreen TUI enables kitty keyboard protocol (disambiguate)
  and xterm modifyOtherKeys and disables them on exit so Shift+Enter and Ctrl+Enter are distinguishable; the
  key decoder (`internal/term`) parses `CSI u` and `CSI 27;mod;code~`. Terminals without support silently
  ignore the sequences and keep Enter/Ctrl+J.
- **Input while an agent turn runs**: the fullscreen TUI no longer blocks input. In `queue` mode (default)
  submitted messages are queued as user messages and started automatically as the next turns after the
  current one finishes (also after cancel); in `steer` mode the message is injected into the running turn.
  Messages that did not make it into the finished turn are not lost — on turn end the leftover queue
  (`Drain`) is returned to the next-turn queue and the user block is not duplicated. During `/compact` input
  stays busy.
- **Agent queues** (new `internal/agent/queue.go`, a Pi mechanism): `MessageQueue` with thread-safe
  steering/follow-up queues (`Steer`, `FollowUp`, `Clear`, `Pending`, `Drain`, FIFO). The agent loop
  (`RunAgentOptions.Queue`) injects pending steering messages as user messages after every response and its
  tool calls (secrets redacted) and continues the turn even without tool_calls; follow-up messages are
  injected only when the agent is ready to finish and steering is empty; injected messages count toward the
  step limit.
- **`ARES_QUEUE_MODE` setting**: `queue` (default) | `steer`; `Ctrl+Enter` toggles the mode and persists it in
  the SQLite settings DB (`~/.ares/ares.db`, key `ARES_QUEUE_MODE`, via `internal/settings`); the process
  environment variable overrides the stored value; an unknown value is normalized to `queue`
  (`config.NormalizeQueueMode`).
- **i18n and docs**: new keys `tui.queue.modeQueue`/`modeSteer`/`queued`/`sentSteer` and updated
  footer/`/help` hints (en/ru); `readme.md` (RU+EN), `AGENTS.md`, `.env.example` — keys, input while a turn
  runs, the setting and terminal notes.
- **Tests**: decoding of `CSI u` and modifyOtherKeys (Shift+Enter/Ctrl+Enter/Ctrl+J, modifiers, malformed
  sequences), `MessageQueue` and queue injection in the agent loop (steering without tool_calls, steer after
  tools, follow-up on finish, secret redaction, empty text/nil, step limit), fullscreen TUI (new newline keys,
  Ctrl+Enter mode toggle with persistence to `ares.db`, queue and auto-start of the next turn, steer into the
  running turn, user block shown once, leftover queue recovery), `ARES_QUEUE_MODE` config.

---

## 2026-12-24 — Настройки в SQLite (`~/.ares/ares.db`) вместо `.env`
## 2026-12-24 — Settings moved from `.env` to SQLite (`~/.ares/ares.db`)

### Русский
- **Хранилище настроек** (новый `internal/settings`): настройки хранятся в SQLite-базе
  `<каталог настроек>/ares.db` (`~/.ares/ares.db`, `config.SettingsDBPath`; каталог переопределяется
  `ARES_HOME`), таблица `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`. Драйвер
  `modernc.org/sqlite` — чистый Go, без cgo; проект остаётся переносимым одиночным бинарником без
  зависимостей на машине пользователя (единственная сторонняя Go-зависимость — `modernc.org/sqlite` и её
  косвенные зависимости в `go.mod`/`go.sum`, скачиваются при сборке). API пакета: `Open`/`Close`/`Path`,
  `Get`/`Set`/`SetMany`/`Delete`/`All`; файл создаётся с правами 0600, `busy_timeout(5000)`, пустой ключ
  отклоняется.
- **Загрузка и приоритет** (`internal/config`): `config.LoadSettings(settingsDir, rootDir)` открывает базу и
  выставляет сохранённые значения в окружение процесса, не перетирая уже заданные переменные окружения
  (окружение процесса `AI_API_KEY`/`ARES_*` важнее базы). Пока в базе нет строк, legacy `.env` из каталога
  настроек, затем (как фолбэк) из корня репозитория АРЭС один раз импортируется в базу (значения каталога
  настроек приоритетнее); после этого `.env` игнорируется и сам файл не изменяется. `ApplySettings`/
  `resolveSettings` переведены на `LoadSettings`/`SettingsErr`.
- **Мастер и `ares setup`** (`internal/setup`, `internal/cli`): мастер пишет настройки в базу (`ARES_PROVIDER`,
  `ARES_BASE_URL`, `ARES_MODEL`, `ARES_LANG`, `AI_API_KEY`/алиас `ARES_API_KEY`, `ARES_REASONING_EFFORT`),
  сохраняя прочие ключи базы; `.env` больше не создаётся и не обновляется. Очистка ключа (`--api-key ""` или
  `-` в мастере) удаляет из базы и `AI_API_KEY`, и `ARES_API_KEY`. `IsEmptySettings` считает настройки
  пустыми, когда в базе нет строк и нет непустого legacy `.env`; `EnsureConfigured` при непустом legacy
  `.env` и пустой базе импортирует его. `ares setup` печатает путь к базе (`~/.ares/ares.db`).
- **`doctor`, help и i18n**: в JSON `ares doctor --json` в `config` добавлено поле `settings_db`, в тексте —
  строка «База настроек»/«Settings DB»; справка и сообщения мастера/ошибок говорят о базе настроек вместо
  `.env` (en/ru). `roles.json` остаётся файлом, `data`/`knowledge` не изменились.
- **Документация**: `readme.md` (RU+EN), `AGENTS.md`, `.env.example` — новый инвариант зависимостей
  (переносимый одиночный бинарник без cgo и без runtime-зависимостей; единственная сторонняя Go-зависимость —
  pure-Go `modernc.org/sqlite`; модули качаются при сборке), раздел конфигурации про базу настроек, приоритет
  окружения и разовый импорт legacy `.env`.
- **Тесты**: `internal/settings` (создание SQLite-файла и таблицы, round-trip, пустой ключ, персистентность
  после переоткрытия, конкурентный доступ), импорт legacy `.env` в базу и приоритет окружения, мастер/CLI
  пишут в базу и не трогают `.env`, очистка ключа, `doctor` с `settings_db`.

### English
- **Settings store** (new `internal/settings`): settings are stored in the SQLite DB
  `<settings dir>/ares.db` (`~/.ares/ares.db`, `config.SettingsDBPath`; the dir is overridden by `ARES_HOME`),
  table `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`. The driver is `modernc.org/sqlite` — pure Go,
  no cgo; the project stays a portable single binary with no runtime dependencies on the user machine (the
  only third-party Go module is `modernc.org/sqlite` plus its indirect deps in `go.mod`/`go.sum`, downloaded
  at build time). Package API: `Open`/`Close`/`Path`, `Get`/`Set`/`SetMany`/`Delete`/`All`; the file is
  created 0600 with `busy_timeout(5000)`, empty keys are rejected.
- **Loading and precedence** (`internal/config`): `config.LoadSettings(settingsDir, rootDir)` opens the DB and
  exports stored values into the process environment without overriding existing variables (process env
  `AI_API_KEY`/`ARES_*` beats the DB). While the DB has no rows, a legacy `.env` from the settings dir, then
  (as a fallback) from the ARES repo root is imported once into the DB (settings dir values win); afterwards
  `.env` is ignored and the file itself is left untouched. `ApplySettings`/`resolveSettings` now use
  `LoadSettings`/`SettingsErr`.
- **Wizard and `ares setup`** (`internal/setup`, `internal/cli`): the wizard writes settings to the DB
  (`ARES_PROVIDER`, `ARES_BASE_URL`, `ARES_MODEL`, `ARES_LANG`, `AI_API_KEY`/`ARES_API_KEY` alias,
  `ARES_REASONING_EFFORT`) while preserving other stored keys; `.env` is no longer created or updated. Key
  clearing (`--api-key ""` or `-` in the wizard) deletes both `AI_API_KEY` and `ARES_API_KEY` from the DB.
  `IsEmptySettings` treats settings as empty when the DB has no rows and there is no non-empty legacy `.env`;
  `EnsureConfigured` imports a non-empty legacy `.env` into an empty DB. `ares setup` prints the DB path
  (`~/.ares/ares.db`).
- **`doctor`, help and i18n**: `ares doctor --json` gained `config.settings_db` and the text output a
  "Settings DB"/«База настроек» line; CLI help and wizard/error messages talk about the settings DB instead
  of `.env` (en/ru). `roles.json` stays a file; `data`/`knowledge` dirs are unchanged.
- **Docs**: `readme.md` (RU+EN), `AGENTS.md`, `.env.example` — new dependency invariant (portable single
  binary, no cgo, no runtime deps; the only third-party Go module is pure-Go `modernc.org/sqlite`; modules
  are fetched at build time), configuration section for the settings DB, env precedence and the one-time
  legacy `.env` import.
- **Tests**: `internal/settings` (SQLite file and table creation, round-trip, empty key, persistence across
  reopen, concurrent access), legacy `.env` import into the DB and env precedence, wizard/CLI write to the DB
  and leave `.env` alone, key clearing, `doctor` `settings_db`.

---

## 2026-12-24 — Механизмы Pi (раунд 2): потоковые ответы, дерево сессий и ветвление, сжатие контекста
## 2026-12-24 — Pi mechanisms (round 2): streaming responses, session tree and branching, context compaction

### Русский
- **Потоковые ответы модели** (`internal/llm/client.go`): SSE-чтение ответа (`text/event-stream`, строки
  `data:`, `[DONE]`) в OpenAI-совместимом клиенте (`stream: true`, текст и tool-call дельты, финальный
  чанк с usage) и в Anthropic Messages (`message_start`/`content_block_delta`/`message_stop`, текст,
  thinking с подписью, usage). Новый `ChatStream` (+ `StreamLike`/`StreamDelta`); если провайдер
  проигнорировал `stream` и вернул обычный JSON, ответ разбирается как в `Chat`. Агентный цикл использует
  `ChatStream`, когда клиент его поддерживает, и шлёт событие `assistant_delta` (секреты маскируются) до
  финального `assistant_text`; LLM только с `Chat` работает как раньше. Headless `run --mode text` не
  изменился, `--mode json` и RPC-события включают `assistant_delta`.
- **Живой вывод в TUI и вебе**: полноэкранный TUI дописывает дельты в блок ассистента (финальный
  `assistant_text` заменяет текст), веб-интерфейс (`app.js`) так же показывает ответ вживую по SSE.
- **Дерево сессий и ветвление** (`internal/storage/tree.go`, `store.go`): записи JSONL хранятся
  конвертами `{type:"message", id, parent_id, timestamp, message}` и `{type:"compaction", id, parent_id,
  timestamp, summary, first_kept_id, tokens_before}`; у сессии появилось поле `leaf_id` (активная ветка —
  цепочка от листа к корню по `parent_id`, с защитой от циклов), `AddMessage` привязывает новую запись к
  текущему листу и обновляет `leaf_id`. Старые JSONL из голых `llm.Message` читаются без миграции
  (записи `legacy-<n>`, связанные цепочкой). Новые методы `GetEntries`, `GetBranchEntries`,
  `AddCompaction`, `ForkSession` (копия активной ветки до указанной записи в новую сессию), `CloneSession`
  (копия всей активной ветки); исходные записи не изменяются. TUI: команды `/fork` (выбор сообщения
  пользователя в полноэкранном диалоге) и `/clone` (оба режима).
- **Сжатие контекста** (`internal/agent/compaction.go`): `CompactSession` — ручное `/compact [инструкции]`
  в TUI и автоматическое перед ходом агента (`maybeAutoCompact`), когда оценка «system prompt + история»
  (≈1 токен на 4 руни) превышает `ContextWindow − CompactReserve` и в истории есть хотя бы два
  не-сводных сообщения. Сводка генерируется LLM роли (RU/EN промпт, инструкции пользователя, усечение
  старого контекста), usage пишется best effort, результат — compaction-запись в дереве; последние
  `CompactKeepTokens` токенов сохраняются. В последующих запросах старые сообщения заменяются
  user-сообщением `[Summary of earlier conversation]\n<сводка>` (после `first_kept_id` — исходные
  сообщения); оригиналы остаются в файле. Ошибка автосжатия игнорируется; ручное возвращает ошибку.
- **Конфигурация**: `ARES_CONTEXT_WINDOW` (128000), `ARES_COMPACT_RESERVE` (16384),
  `ARES_COMPACT_KEEP_TOKENS` (20000) — положительные целые, при некорректном значении берётся default.
- **Документация**: `readme.md` (RU+EN) — потоковые ответы, дерево/ветвление, сжатие контекста перенесены
  в портированное из Pi (не портированы расширения/пакеты, MCP, OAuth, каталог моделей и `/tree`);
  `.env.example` и `AGENTS.md` обновлены.
- **Тесты**: SSE-потоки OpenAI/Anthropic (текст, tool calls, thinking, usage, fallback на обычный JSON,
  ошибки, таймаут), `assistant_delta` в агентном цикле (редактирование секретов, tool calls, LLM без
  потока), дерево хранения (конверты, legacy-совместимость, обход ветки, проекция compaction, форк),
  `CompactSession`/автосжатие и конфиг-параметры, SSE-стриминг веба и `app.js`, TUI-команды.

### English
- **Streaming model responses** (`internal/llm/client.go`): SSE response parsing (`text/event-stream`,
  `data:` lines, `[DONE]`) in the OpenAI-compatible client (`stream: true`, text and tool-call deltas,
  final usage chunk) and in Anthropic Messages (`message_start`/`content_block_delta`/`message_stop`, text,
  signed thinking, usage). New `ChatStream` (+ `StreamLike`/`StreamDelta`); if a provider ignores `stream`
  and returns plain JSON, the response is parsed like `Chat`. The agent loop uses `ChatStream` when the
  client supports it and emits `assistant_delta` (secrets redacted) before the final `assistant_text`;
  chat-only LLMs behave as before. Headless `run --mode text` is unchanged; `--mode json` and RPC events
  include `assistant_delta`.
- **Live output in TUI and web**: the fullscreen TUI appends deltas to the assistant block (the final
  `assistant_text` replaces the text); the web UI (`app.js`) renders the reply live from SSE the same way.
- **Session tree and branching** (`internal/storage/tree.go`, `store.go`): JSONL entries are stored as
  envelopes `{type:"message", id, parent_id, timestamp, message}` and `{type:"compaction", id, parent_id,
  timestamp, summary, first_kept_id, tokens_before}`; sessions gained `leaf_id` (the active branch is the
  chain from the leaf to the root via `parent_id`, with a cycle guard), `AddMessage` links a new entry to
  the current leaf and updates `leaf_id`. Old JSONL files with bare `llm.Message` lines are read without
  migration (`legacy-<n>` entries chained through `parent_id`). New methods `GetEntries`,
  `GetBranchEntries`, `AddCompaction`, `ForkSession` (copy of the active branch up to an entry into a new
  session), `CloneSession` (copy of the whole active branch); original entries are never modified. TUI:
  `/fork` (user-message selection dialog in the fullscreen mode) and `/clone` (both modes).
- **Context compaction** (`internal/agent/compaction.go`): `CompactSession` — manual `/compact [instructions]`
  in the TUI and automatic before an agent turn (`maybeAutoCompact`) when the estimate of "system prompt +
  history" (≈1 token per 4 runes) exceeds `ContextWindow − CompactReserve` and the history has at least two
  non-summary messages. The summary is generated by the role's LLM (RU/EN prompt, user instructions, old
  context truncation), usage is recorded best effort, and the result is a compaction entry in the tree;
  the last `CompactKeepTokens` tokens are kept. In subsequent requests older messages are replaced by a
  `user` message `[Summary of earlier conversation]\n<summary>` (entries from `first_kept_id` on are kept);
  the originals stay in the file. Auto-compaction errors are ignored; a manual call returns the error.
- **Configuration**: `ARES_CONTEXT_WINDOW` (128000), `ARES_COMPACT_RESERVE` (16384),
  `ARES_COMPACT_KEEP_TOKENS` (20000) — positive integers, invalid values fall back to the default.
- **Docs**: `readme.md` (RU+EN) — streaming responses, tree/branching and compaction moved to the ported
  from Pi list (not ported: extensions/packages, MCP, OAuth, model catalog and `/tree`); `.env.example` and
  `AGENTS.md` updated.
- **Tests**: OpenAI/Anthropic SSE streams (text, tool calls, thinking, usage, plain-JSON fallback, errors,
  timeout), `assistant_delta` in the agent loop (secret redaction, tool calls, chat-only LLM), storage tree
  (envelopes, legacy compatibility, branch walk, compaction projection, fork), `CompactSession`/auto-compaction
  and config knobs, web SSE streaming and `app.js`, TUI commands.

---

## 2026-12-24 — Базис Pi, лицензия MIT и портированные на Go механизмы Pi: JSON-режим, RPC, навыки, шаблоны промптов
## 2026-12-24 — Pi as the basis, MIT license and Pi mechanisms ported to Go: JSON mode, RPC, skills, prompt templates

### Русский
- **Лицензия и честное указание базиса**: новый `LICENSE` (MIT, `Copyright (c) 2026 ARES authors`, с
  указанием Pi — https://github.com/earendil-works/pi, Copyright (c) 2026 Earendil Inc., MIT). В
  `readme.md` (RU+EN) добавлены честное заявление о том, что АРЭС построен на базовых механизмах Pi,
  переписанных на Go (код Pi не используется), раздел «Основа — Pi» (что взято, что в АРЭС своё, что из Pi
  ещё не портировано: потоковый вывод, дерево/форк сессий, сжатие контекста, расширения/пакеты, MCP,
  OAuth, каталог моделей), раздел «Лицензия» и пункты в «Возможностях»; в `AGENTS.md` — раздел
  «Basis and license».
- **JSON-режим потока событий**: `ares run --mode json` выводит события хода в виде JSON-потока.
- **RPC-режим**: `ares rpc` принимает JSONL-команды `prompt`, `abort`, `get_state`, `new_session`,
  `shutdown`, события отдаёт тоже строками JSONL.
- **Навыки (skills)** (новый `internal/skills`): поиск `SKILL.md` в каталогах навыков пользователя и
  проекта (`<каталог настроек>/skills`, `<workspace>/.ares/skills`, `.agents/skills`), объявление в
  системном промпте и загрузка по запросу встроенным тулом `skill_read` (доступен всем ролям).
- **Шаблоны промптов** (новый `internal/prompttpl`): `.md`-файлы из `<каталог настроек>/prompts` и
  `<workspace>/.ares/prompts` доступны в TUI как слеш-команды с подстановкой аргументов `$1`, `$@`,
  `${1:-default}`.
- **Документация**: `readme.md` (RU+EN) и `AGENTS.md` описывают базис Pi, лицензию MIT и новые механизмы.

### English
- **License and honest attribution**: new `LICENSE` (MIT, `Copyright (c) 2026 ARES authors`, with Pi
  attribution — https://github.com/earendil-works/pi, Copyright (c) 2026 Earendil Inc., MIT). `readme.md`
  (RU+EN) gained an honest statement that ARES is built on the base mechanisms of Pi, reimplemented in Go
  (no Pi code is used), a "Based on Pi" section (what was taken, what is ARES's own, what is not ported
  from Pi yet: streaming, session tree/fork, context compaction, extensions/packages, MCP, OAuth, model
  catalog), a "License" section and Features bullets; `AGENTS.md` gained a "Basis and license" section.
- **JSON event-stream mode**: `ares run --mode json` emits turn events as a JSON stream.
- **RPC mode**: `ares rpc` accepts JSONL commands `prompt`, `abort`, `get_state`, `new_session`,
  `shutdown` and emits events as JSONL lines too.
- **Skills** (new `internal/skills`): `SKILL.md` discovery in the user and project skill dirs
  (`<settings dir>/skills`, `<workspace>/.ares/skills`, `.agents/skills`), advertised in the system prompt
  and loaded on demand via the built-in `skill_read` tool (available to all roles).
- **Prompt templates** (new `internal/prompttpl`): `.md` files from `<settings dir>/prompts` and
  `<workspace>/.ares/prompts` are available in the TUI as slash commands with `$1`, `$@`, `${1:-default}`
  argument substitution.
- **Docs**: `readme.md` (RU+EN) and `AGENTS.md` describe the Pi basis, the MIT license and the new
  mechanisms.

---

## 2026-12-24 — Концепция пересборки: исходники в ~/.ares/src, Go SDK в ~/.ares/go, проверка и согласие при первом запросе эволюции
## 2026-12-24 — Rebuild concept: sources in ~/.ares/src, Go SDK in ~/.ares/go, readiness check and user consent on the first evolution request

### Русский
- **Исходники АРЭС** (новый `internal/srcfetch`): `Status` (каталог, наличие, git-репозиторий, `go.mod`
  `module ares`), `DistributionURL` (`ARES_SRC_URL` → `buildinfo.Resolve(...).Distribution` из
  `ARES_GITHUB_REPO`/remote origin; `owner/repo` → `https://github.com/owner/repo.git`, git URL/`file://`/
  локальный путь — как есть) и `Install` (`git clone` в каталог исходников, 600 с, `GIT_TERMINAL_PROMPT=0`).
  Каталог по умолчанию — `~/.ares/src` (`config.SrcDir`: `ARES_SRC_DIR` → `<каталог настроек>/src`, т.е.
  `ARES_HOME`/`~/.ares` + `/src`). Уже существующий репозиторий АРЭС — `already_present` (идемпотентно),
  непустой чужой каталог — ошибка. Клон идёт через `selfupdate.RunProcessEnv` с `GIT_TERMINAL_PROMPT=0`
  (приватный/недоступный URL не зависает на запросе логина) во временный каталог-сосед
  `<dir>.tmp-<pid>-<nano>` и переименовывается в `<dir>` только после проверки `module ares`; при ошибке удаляется
  только этот временный каталог, так что чужой/параллельно созданный `<dir>` не теряется;
  URL в выводе и ошибках маскируется.
- **Go SDK в ~/.ares/go** (`internal/gobin`, `internal/sdk`): каталог установки по умолчанию стал одинаковым
  на всех ОС — `~/.ares` (бинарник `~/.ares/go/bin/go(.exe)`); переопределяется `ARES_GO_SDK_DIR` (родитель
  каталога `go/`) и `ARES_HOME`. Прежние места установки (`%USERPROFILE%sdk\go\bin\go.exe` на Windows,
  `~/.ares/sdk/go/bin/go`) остались в `Candidates()` как legacy и по-прежнему обнаруживаются, но по
  умолчанию SDK теперь ставится в `~/.ares/go`.
- **Требование версии Go из go.mod** (`internal/sdk`): `RequiredVersion(rootDir)` читает директиву
  `go X.Y[.Z]` из `go.mod`; `VersionAtLeast(have, want)` сравнивает по числовым компонентам (суффиксы
  `rc1`/`beta`/`devel` отбрасываются); `Detection` получил поля `Suitable`/`Required`, появились
  `DetectFor(rootDir)` (первый ПОДХОДЯЩИЙ Go: PATH → стандартные места; если подходящего нет, возвращается
  найденный неподходящий с `Suitable=false`) и `Status(rootDir)` (`SDKStatus`: `found`, `suitable`, `path`,
  `version`, `source`, `required`, `install_dir`, `sdk_dir`, `expected_binary`). `selectRelease` понимает
  версию-префикс (`1.27`/`go1.27` → самый старший стабильный релиз ветки), `Ensure`/`ares setup-go`/
  тул `go_sdk` при найденном неподходящем Go ставят нужную версию в `~/.ares/go` (подходящий Go не
  переустанавливается, `--force` работает как раньше). `RequiredVersionFor(rootDir)` берёт требование из
  `go.mod` корня АРЭС, а если его нет (запуск бинарником вне репозитория) — из `go.mod` каталога
  исходников (`~/.ares/src`); её используют `Detect`/`DetectFor`/`Status`/`Ensure`.
- **Единая проверка пересборки** (новый `internal/evolve`): `Check(ctx, rootDir)` →
  `{ready, missing, sources{dir,present,is_repo,url,url_known}, sdk{...}}`; исходники считаются на месте,
  если АРЭС уже работает из репозитория АРЭС или `~/.ares/src` содержит `module ares`; готовность =
  исходники + подходящий Go SDK. `PromptLine(lang)` — компактная RU/EN-строка о готовности для
  runtime-блока промптов, `Install(ctx, rootDir, component)` — `sources` | `sdk` | `all` (с примечанием о
  перезапуске после клонирования исходников).
- **Тул `evolution_setup`** (`internal/tools/builtin/evolution_setup.go`): `action "status"` — JSON
  готовности (всем ролям), `action "install"` с `component` (`sources`/`sdk`/`all`, по умолчанию `all`) —
  только после явного согласия пользователя; `reviewer` может только `status` (install отклоняется в
  туле). Тул зарегистрирован в `app.BuildTools`, `roles.BuiltinToolNames` и в списке read-тулов, поэтому
  доступен всем ролям.
- **CLI**: `ares setup-src [--dir <dir>]` клонирует исходники АРЭС в `~/.ares/src` (или `--dir`) и печатает
  напоминание перезапустить АРЭС/начать новую сессию; `ares setup-go` и `go_sdk install` учитывают
  требование `go.mod` (при найденном неподходящем Go выводят сообщение и ставят нужную версию).
  Справка `--help` и usage обновлены (RU+EN).
- **`ares doctor`**: блок `go_sdk` стал `SDKStatus` (`suitable`, `required`, `install_dir`, `sdk_dir`,
  `expected_binary`), добавлен блок `sources` (`dir`, `present`, `is_repo`); в текстовом выводе — строки
  «требуется Go >= X; SDK ставится в ~/.ares/go» и «Исходники: <dir> — найдены/не найдены». Отсутствие
  исходников НЕ критично (только подсказка `ares setup-src`); критичны отсутствие/неподходящесть Go SDK,
  отсутствие git и невалидные роли. Go ищется через `sdk.DetectFor(rootDir)` (инъекция `doctorDetectGo`) — тот же
  первый ПОДХОДЯЩИЙ Go, что у `evolve.Check`/`go_sdk`/`evolution_setup`, поэтому после `ares setup-go` doctor не остаётся
  красным из-за старого Go в PATH; требуемая версия — из `sdk.RequiredVersionFor(rootDir)`. Для неопределённого
  требования есть отдельные сообщения `doctor.goMissingNoReq`/`doctor.goUnsuitableNoReq`/`doctor.goRequiredNoReq`
  (без «Go >= не определено»). Все новые сообщения локализованы (RU+EN).
- **Корень АРЭС** (`internal/config/root.go`): `SrcDir(env)` и `ResolveRootDir(env)`; порядок поиска корня:
  вверх от cwd до `go.mod` `module ares` → вверх от каталога бинарника → `~/.ares/src` (если это репозиторий
  АРЭС) → cwd. `FindRootDir()` = `ResolveRootDir(OSEnv())`; вызовы в `app`, `cli`, `tui`, `trial`
  обновлены — собранный бинарь вне репозитория подхватывает скачанные исходники.
- **Промпты ролей**: runtime-блок всех ролей вместо строки о Go SDK содержит строку о готовности пересборки
  (каталог исходников, найденный Go SDK с версией и требованием из go.mod, каталог установки SDK), а при
  неготовности — требование при первом запросе на эволюцию проверить готовность (`evolution_setup`,
  `status`) и спросить у пользователя разрешение скачать недостающее; без явного согласия ничего не
  скачивать. Инструкции в `internal/roles/prompts.go` (RU+EN) переписаны под новую концепцию.
- **Окружение**: новые `ARES_SRC_DIR` (каталог исходников, по умолчанию `~/.ares/src`) и `ARES_SRC_URL`
  (git URL/`file://`/локальный путь репозитория исходников); `ARES_HOME` теперь влияет и на каталог
  установки Go SDK, `ARES_GO_SDK_DIR` — по-прежнему родитель каталога `go/`.
- **Документация**: `readme.md` (RU+EN), `AGENTS.md` и справка `--help` — пути `~/.ares/src` и
  `~/.ares/go`, требуемая версия Go, порядок `setup-src`/`setup-go`/`evolution_setup`, проверка готовности
  и согласие пользователя при первом запросе эволюции, обновлённые поля `doctor`; устаревшие утверждения о
  дефолте `%USERPROFILE%\sdk`/`~/.ares/sdk` заменены на «только обнаружение legacy-установок».
- **Тесты**: `internal/config/root_test.go` (`SrcDir`, порядок `ResolveRootDir`), `internal/srcfetch/srcfetch_test.go`
  (клонирование локального репозитория и идемпотентность, непустой чужой каталог, плохой URL с уборкой
  каталога, репозиторий без `module ares`, `DistributionURL` из env/buildinfo, статус отсутствующего
  каталога), `internal/evolve/evolve_test.go` (`Check` в репозитории/вне его/без исходников/с
  недостижимым требованием Go, `PromptLine` в готовом и неготовом состоянии, `Install` исходников,
  неизвестный компонент), `internal/sdk/version_test.go` (`RequiredVersion`, `VersionAtLeast`, префиксный
  выбор релиза, `DetectFor` со старым Go и без Go, `Ensure` ставит требуемую версию при старом Go),
  `internal/tools/builtin/evolution_setup_test.go` (JSON статуса, установка исходников), обновлены тесты
  `gobin`, `cli`, `sdk`, `go_sdk`, `agent` (матрица ролей с `evolution_setup`).

### English
- **ARES sources** (new `internal/srcfetch`): `Status` (dir, presence, git repository, `go.mod` with
  `module ares`), `DistributionURL` (`ARES_SRC_URL` → `buildinfo.Resolve(...).Distribution` from
  `ARES_GITHUB_REPO`/origin remote; `owner/repo` → `https://github.com/owner/repo.git`, git URL/`file://`/
  local path used as-is) and `Install` (`git clone` into the sources dir, 600 s, `GIT_TERMINAL_PROMPT=0`).
  The default dir is `~/.ares/src` (`config.SrcDir`: `ARES_SRC_DIR` → `<settings dir>/src`, i.e.
  `ARES_HOME`/`~/.ares` + `/src`). An existing ARES repository → `already_present` (idempotent), a non-empty
  foreign dir → error. The clone runs via `selfupdate.RunProcessEnv` with `GIT_TERMINAL_PROMPT=0` (a
  private/unreachable URL never waits for console credentials) into a unique sibling temp dir
  `<dir>.tmp-<pid>-<nano>` and is renamed to `<dir>` only after the `module ares` check; on failure only that
  temp dir is removed, so a foreign or concurrently created `<dir>` is never deleted; URLs are masked in
  output and errors.
- **Go SDK in ~/.ares/go** (`internal/gobin`, `internal/sdk`): the default install dir is now the same on all
  OSes — `~/.ares` (binary `~/.ares/go/bin/go(.exe)`); overridden by `ARES_GO_SDK_DIR` (parent of `go/`) and
  `ARES_HOME`. The previous locations (`%USERPROFILE%\sdk\go\bin\go.exe` on Windows, `~/.ares/sdk/go/bin/go`)
  stay in `Candidates()` as legacy and are still detected, but by default the SDK is installed into
  `~/.ares/go`.
- **Go version requirement from go.mod** (`internal/sdk`): `RequiredVersion(rootDir)` reads the `go X.Y[.Z]`
  directive from `go.mod`; `VersionAtLeast(have, want)` compares numeric components (`rc1`/`beta`/`devel`
  suffixes are dropped); `Detection` gained `Suitable`/`Required`, plus new `DetectFor(rootDir)` (the first
  SUITABLE Go: PATH → standard locations; when none is suitable the found one is returned with
  `Suitable=false`) and `Status(rootDir)` (`SDKStatus`: `found`, `suitable`, `path`, `version`, `source`,
  `required`, `install_dir`, `sdk_dir`, `expected_binary`). `RequiredVersionFor(rootDir)` resolves the
  requirement from the `go.mod` of the ARES root and falls back to the `go.mod` of the sources dir
  (`~/.ares/src`) when the root has none (a binary running outside the repository); `Detect`/`DetectFor`/
  `Status`/`Ensure` use it. `selectRelease` accepts a prefix version
  (`1.27`/`go1.27` → the newest stable release of that branch); `Ensure`/`ares setup-go`/the `go_sdk` tool
  install the required version into `~/.ares/go` when the found Go is unsuitable (a suitable Go is never
  reinstalled, `--force` works as before).
- **Single rebuild readiness check** (new `internal/evolve`): `Check(ctx, rootDir)` →
  `{ready, missing, sources{dir,present,is_repo,url,url_known}, sdk{...}}`; sources count as present when ARES
  already runs from the ARES repository or `~/.ares/src` contains `module ares`; readiness = sources + a
  suitable Go SDK. `PromptLine(lang)` is the compact RU/EN readiness line for the prompt runtime block,
  `Install(ctx, rootDir, component)` takes `sources` | `sdk` | `all` (with a restart note after cloning the
  sources).
- **`evolution_setup` tool** (`internal/tools/builtin/evolution_setup.go`): `action "status"` returns the
  readiness JSON (all roles), `action "install"` with `component` (`sources`/`sdk`/`all`, default `all`) only
  after explicit user consent; `reviewer` may only use `status` (install is rejected in the tool). The tool is
  registered in `app.BuildTools`, `roles.BuiltinToolNames` and the read-tools list, so every role has it.
- **CLI**: `ares setup-src [--dir <dir>]` clones the ARES sources into `~/.ares/src` (or `--dir`) and prints a
  note to restart ARES / start a new session; `ares setup-go` and `go_sdk install` honor the `go.mod`
  requirement (an unsuitable found Go is reported and the required version is installed). `--help` and usage
  updated (RU+EN).
- **`ares doctor`**: the `go_sdk` block is now `SDKStatus` (`suitable`, `required`, `install_dir`, `sdk_dir`,
  `expected_binary`) and a `sources` block (`dir`, `present`, `is_repo`) was added; the text output shows
  "Go >= X required; the SDK is installed into ~/.ares/go" and "Sources: <dir> — found/not found". Missing
  sources are NOT critical (only a hint to run `ares setup-src`); critical are a missing/unsuitable Go SDK,
  missing git and an invalid roles config. All new messages are localized (RU+EN).
- **ARES root** (`internal/config/root.go`): `SrcDir(env)` and `ResolveRootDir(env)`; root lookup order: up
  from cwd for `go.mod` with `module ares` → up from the executable dir → `~/.ares/src` (if it is an ARES
  repository) → cwd. `FindRootDir()` = `ResolveRootDir(OSEnv())`; calls in `app`, `cli`, `tui`, `trial` were
  updated, so a binary outside the repository picks up the downloaded sources.
- **Role prompts**: the runtime block of every role now carries a rebuild readiness line (sources dir, the
  found Go SDK with its version and the go.mod requirement, the SDK install dir) and, when not ready, a rule
  to check readiness on the first evolution request (`evolution_setup`, `status`) and ask the user for
  permission to download what is missing; never download anything without explicit consent. The instructions
  in `internal/roles/prompts.go` (RU+EN) were rewritten for the new concept.
- **Environment**: new `ARES_SRC_DIR` (sources dir, default `~/.ares/src`) and `ARES_SRC_URL` (git URL/
  `file://`/local path of the sources repository); `ARES_HOME` now also drives the Go SDK install dir, while
  `ARES_GO_SDK_DIR` remains the parent of `go/`.
- **Docs**: `readme.md` (RU+EN), `AGENTS.md` and `--help` — `~/.ares/src` and `~/.ares/go` paths, the required
  Go version, the `setup-src`/`setup-go`/`evolution_setup` flow, the readiness check and user consent on the
  first evolution request, updated `doctor` fields; stale claims about the `%USERPROFILE%\sdk`/`~/.ares/sdk`
  default were replaced with "legacy installations are only detected".
- **Tests**: `internal/config/root_test.go` (`SrcDir`, `ResolveRootDir` order),
  `internal/srcfetch/srcfetch_test.go` (cloning a local repository and idempotency, non-empty foreign dir, bad
  URL with dir cleanup, repository without `module ares`, `DistributionURL` from env/buildinfo, status of a
  missing dir), `internal/evolve/evolve_test.go` (`Check` inside/outside the repository/without sources/with
  an unreachable Go requirement, `PromptLine` ready and not ready, `Install` of sources, unknown component),
  `internal/sdk/version_test.go` (`RequiredVersion`, `VersionAtLeast`, prefix release selection, `DetectFor`
  with an old Go and with no Go, `Ensure` installing the required version when the found Go is old),
  `internal/tools/builtin/evolution_setup_test.go` (status JSON, sources install); updated tests: `gobin`,
  `cli`, `sdk`, `go_sdk`, `agent` (role matrix with `evolution_setup`).

---

## 2026-12-24 — Полноэкранный TUI (этап 2a/2b): правки по ревью, раунд 1 — перенос первой строки ответа ассистента, входная кодовая страница Windows, санитизация событий
## 2026-12-24 — Fullscreen TUI (stage 2a/2b): review fixes, round 1 — assistant block first line wrapping, Windows console input code page, event sanitization

### Русский
- **Первая строка ответа ассистента** (`render.go`, `width.go`): первая строка блока ассистента несёт метку
  роли, поэтому её текст переносится на ширину метки уже (`ширина − ширина метки − 1`), а последующие строки —
  `ширина − 2`; для этого у переноса появился вариант с шириной по номеру строки (`WordWrapFunc`,
  `wrapLineFunc`), а markdown (`mdLines`, `mdLine`, `codeLines`) считает доступную ширину каждой строки блока.
  Раньше первая строка абзаца выходила шире окна, `Screen.buildFrame` резал её с «…» и терялось около 14
  символов текста. Если метка не оставляет места тексту (очень узкое окно), она выносится отдельной строкой;
  строки блока всегда не шире окна.
- **Консоль Windows** (`console_windows.go`): `enableUTF8Console` переключает не только выходную, но и входную
  кодовую страницу (`GetConsoleCP`/`SetConsoleCP`, 65001) и восстанавливает обе в возвращаемой функции
  очистки — в conhost с CP 866 в raw-режиме ломался ввод кириллицы.
- **События** (`render.go`, `eventLines`): собранный текст события дополнительно чистится `sanitizeText` (SGR
  темы сохраняются) — защита в глубину: `eventText` подмешивает поля и аргументы события.
- **Документация** (`readme.md`, RU+EN): уточнено, что кадр помещается в высоту окна при высоте 6 строк и
  больше (самый компактный кадр — 6 строк: шапка, строка транскрипта, рамка редактора и футер), а в окне ниже
  6 строк кадр обрезается по высоте.
- **Тесты** (`render_test.go`): `TestRenderAssistantFirstLineWidth` — длинный первый абзац ответа ассистента
  (`strings.Repeat("word ", 30)`): все строки не шире окна, метка роли в первой строке, обрезки «…» нет, ни одно
  слово не потеряно (ширины 80/60/40/20/12, темы mono и dark); `TestRenderEventSanitized` —
  escape-последовательности из текста события в кадр не попадают.

### English
- **Assistant block first line** (`render.go`, `width.go`): the first line of the assistant block carries the
  role label, so its text is wrapped at the label-aware width (`width − label width − 1`) while the following
  lines use `width − 2`; wrapping gained a per-row width variant (`WordWrapFunc`, `wrapLineFunc`) and the
  markdown code (`mdLines`, `mdLine`, `codeLines`) asks for the width of every block row. Previously the first
  paragraph line was wider than the window, `Screen.buildFrame` truncated it with "…" and about 14 characters of
  the reply were lost. When the label leaves no room for text (a very narrow window) it moves to its own line;
  block lines never exceed the window width.
- **Windows console** (`console_windows.go`): `enableUTF8Console` now also switches the input code page
  (`GetConsoleCP`/`SetConsoleCP`, 65001) and restores both in the returned cleanup function — in conhost with
  CP 866 Cyrillic input broke in raw mode.
- **Events** (`render.go`, `eventLines`): the assembled event text is sanitized again (`sanitizeText`, theme SGR
  kept) — defense in depth, since `eventText` mixes in event fields and arguments.
- **Docs** (`readme.md`, RU+EN): clarified that the frame fits the window height at 6 rows and above (the most
  compact frame is 6 rows: header, a transcript row, the editor frame and the footer), while a window lower than
  6 rows clips the frame.
- **Tests** (`render_test.go`): `TestRenderAssistantFirstLineWidth` — a long first paragraph of the assistant
  reply (`strings.Repeat("word ", 30)`): every line fits the window, the role label is on the first line, there
  is no "…" truncation and no word is lost (widths 80/60/40/20/12, mono and dark themes);
  `TestRenderEventSanitized` — escape sequences from the event text never reach the frame.

---

## 2026-12-24 — Полноэкранный TUI (этап 2a/2b): правки по ревью — широкие руны в оверлее, гигиена вывода, лимиты высоты
## 2026-12-24 — Fullscreen TUI (stage 2a/2b): review fixes — wide runes in the overlay, output hygiene, height limits

### Русский
- **Оверлей диалога** (`dialog.go`): `cutAtoms` больше не включает широкий символ в префикс, если он не
  влезает в колонку `x` (раньше префикс получался на 2 колонки шире: рамка диалога сдвигалась, а строка
  кадра вылезала за ширину терминала и обрезалась «…»); правая часть строки кадра ограничена бюджетом
  `ширина base − (x + ширина patch)`, поэтому ширина строки кадра не меняется даже при широкой руне
  ровно на границе разреза.
- **Маркер прокрутки попапа** (`suggest.go`, `overlayMarker`): маркер ↑/↓ занимает одну колонку, поэтому
  заменяемый широкий символ (две колонки) компенсируется целиком — «маркер + пробел», а если колонка
  маркера приходится на середину широкого символа — «пробел + маркер»; ширина строк попапа больше не
  меняется.
- **Лимиты высоты и ширины**: редактор ограничивается высотой терминала (`SetMaxRows(clamp(h−6, 1, 6))`),
  попап подсказок не вытесняет кадр на низком терминале (скрывается, если места нет), `confirmDialog`
  никогда не отдаёт больше `maxRows` строк (на высоте 6 убирается пустая строка-разделитель), строка
  кнопок уплотняется (снимаются внутренние пробелы и отступ) и усекается по доступной ширине, поэтому
  `fitDialogLines` не срезает правую рамку диалога шириной 20.
- **Размер терминала**: TUI кэширует размер и опрашивает его не чаще раза в 400 мс (на Unix `term.Size` —
  это fork+exec `stty`, а кадр рисуется на каждое нажатие и 10 раз/с во время хода); в простое тикер
  проверяет размер и перерисовывает кадр только при реальном изменении размера окна.
- **Гигиена терминала** (`sanitize.go`): текст, попадающий в кадр (ответы модели, результаты инструментов,
  события, заметки, проекты, заголовки списков, шапка), очищается — сохраняются только
  SGR-последовательности (`\x1b[…m`), остальные escape-последовательности (очистка экрана, перемещение
  курсора, OSC) удаляются, C0/C1-управляющие символы (кроме `\n` и `\t`) заменяются пробелом; вставка в
  редактор чистится целиком (escape-последовательности в текст не попадают), фильтр списков не принимает
  управляющие руны.
- **Клавиши и статусы**: Ctrl+D выходит из приложения и при открытом диалоге (диалог закрывается без
  применения результата); попытка отправить сообщение во время хода показывает в футере подсказку
  `tui.fs.busy` («идёт ход — Esc/Ctrl+C для отмены»), она снимается при завершении хода.
- **i18n**: в `cli.help` (en и ru) для `ares [tui]` дописаны флаги `--line` и `--theme dark|light|mono`.
- **Чистка**: убраны мёртвый пустой `switch` в `fullscreenEnabled` (`tui.go`) и неиспользуемая функция
  `fsVersion()` (`app.go`).
- **Тесты**: новый `sanitize_test.go` (escape-последовательности и управляющие символы не попадают в кадр
  и в редактор, оформление темы сохраняется); в `dialog_test.go` — широкая руна на границе разреза
  (`overlayFrameLine` и оверлей целиком: ширина строк не меняется, обрезки «…» нет), лимит высоты
  подтверждения на высоте 6, ширина кнопок на диалоге шириной 20 (en и ru) и кадр целиком на высотах
  6/8/10/12/24; в `suggest_test.go` — маркер прокрутки на широком символе и строки попапа с широкими
  метками; в `fullscreen_test.go` шаг «Esc закрывает попап» теперь действительно проверяется (Esc
  отправляется с паузой, Enter после Esc отправляет `/he` как неизвестную команду), тест выхода по Ctrl+D
  из открытого диалога и подсказка `tui.fs.busy` при отправке сообщения во время хода.

### English
- **Dialog overlay** (`dialog.go`): `cutAtoms` no longer pulls a wide rune into the prefix when it does
  not fit into column `x` (the prefix used to be 2 columns wider: the dialog frame shifted and the frame
  line overflowed the terminal width and got truncated with "…"); the right part of the frame line is now
  limited by the `base width − (x + patch width)` budget, so the frame line width stays the same even with
  a wide rune exactly on the cut boundary.
- **Popup scroll marker** (`suggest.go`, `overlayMarker`): the ↑/↓ marker takes one column, so the replaced
  wide atom (two columns) is compensated as a whole — "marker + space", and when the marker column lands in
  the middle of a wide rune — "space + marker"; popup line widths no longer change.
- **Height and width limits**: the editor is capped by the terminal height (`SetMaxRows(clamp(h−6, 1, 6))`),
  the suggestion popup never pushes the frame out on a short terminal (it is hidden when there is no room),
  `confirmDialog` never returns more than `maxRows` rows (the empty separator row is dropped at height 6) and
  the buttons row is compacted (inner spaces and the leading indent are removed) and truncated to the
  available width, so `fitDialogLines` no longer cuts the right dialog border at width 20.
- **Terminal size**: the TUI caches the size and polls it at most every 400 ms (on Unix `term.Size` is a
  fork+exec of `stty`, while a frame is drawn on every key press and 10 times/s during a turn); when idle
  the ticker checks the size and redraws the frame only on a real window size change.
- **Terminal hygiene** (`sanitize.go`): any text that reaches the frame (model replies, tool results,
  events, notes, projects, list labels, the header) is sanitized — only SGR sequences (`\x1b[…m`) survive,
  other escape sequences (screen clear, cursor movement, OSC) are dropped and C0/C1 control characters
  (except `\n` and `\t`) become a space; editor paste is cleaned entirely (escape sequences never reach the
  text) and list filters reject control runes.
- **Keys and statuses**: Ctrl+D exits the app even from an open dialog (the dialog is closed without
  applying its result); trying to send a message while a turn is running shows the `tui.fs.busy` hint in the
  footer ("a turn is running — Esc/Ctrl+C to cancel"), which is cleared when the turn ends.
- **i18n**: `cli.help` (en and ru) now lists `--line` and `--theme dark|light|mono` for `ares [tui]`.
- **Cleanup**: removed the dead empty `switch` in `fullscreenEnabled` (`tui.go`) and the unused `fsVersion()`
  (`app.go`).
- **Tests**: new `sanitize_test.go` (escape sequences and control characters never reach the frame or the
  editor, theme styling stays); in `dialog_test.go` — a wide rune on the cut boundary (`overlayFrameLine`
  and the whole overlay: line widths unchanged, no "…" truncation), the confirmation height limit at height
  6, the buttons width in a 20-wide dialog (en and ru) and the whole frame at heights 6/8/10/12/24; in
  `suggest_test.go` — the scroll marker over a wide rune and popup lines with wide labels; in
  `fullscreen_test.go` the "Esc closes the popup" step is now really verified (Esc is sent with a pause,
  Enter after Esc sends `/he` as an unknown command), plus a test for exiting with Ctrl+D from an open
  dialog and for the `tui.fs.busy` hint when sending a message during a turn.
## 2026-12-24 — Полноэкранный TUI в стиле pi (этап 2b): модальные диалоги (Select с фильтром, Confirm, Info)
## 2026-12-24 — Fullscreen pi-style TUI (stage 2b): modal dialogs (filterable Select, Confirm, Info)

### Русский
- **Модальные диалоги** (`internal/interfaces/tui/dialog.go`): отдельный слой оверлеев поверх кадра.
  Интерфейс `Dialog` — `Title()`, `Render(width)` и `HandleKey(k) DialogResult` (закрыт/принят/значение).
  Диалог рисуется после обычного кадра, по центру, шириной `min(терминал − 4, 72)` (не меньше 20) и высотой
  не больше `терминал − 2` строк; за его пределами кадр остаётся видимым, все строки — ровно в ширину кадра.
  Пока диалог открыт, он захватывает всё клавиатурное управление (редактор, попап подсказок и скролл
  транскрипта недоступны); одновременно открыт только один диалог.
- **`selectDialog`**: список с заголовком, строкой фильтра (fuzzy-фильтр по label/description без учёта
  регистра — общая функция `fuzzyMatch` из `suggest.go`), счётчиком «N/M», окном прокрутки и подсветкой
  выбранного фоном `selectedBg`; рамка `╭─ Заголовок ─╮ … ╰─ подсказка клавиш ─╯` цветом `borderAccent`.
  Клавиши: печать — в фильтр, Backspace, Ctrl+U — очистить фильтр, Up/Down, PgUp/PgDn, Home/End, Enter —
  выбрать, Esc — отмена; пустой результат — строка «ничего не найдено», Enter ничего не делает.
- **`confirmDialog`**: вопрос и две кнопки (`[ Нет ]` слева и выбрана по умолчанию, `[ Да ]` справа; подписи
  из i18n), Left/Right/Tab — переключение, Enter — подтвердить выбранную, Esc — отмена, горячие клавиши y/n
  (работают и в русской раскладке: н/т).
- **`infoDialog`**: заголовок и прокручиваемый текст (PgUp/PgDn/Up/Down/Home/End), Enter/Esc — закрыть.
- **Команды на диалогах**: `/help` → info-диалог со списком команд из реестра и подсказкой клавиш;
  `/sessions` → select-диалог сессий (Enter переключает сессию так же, как `/use`: та же проверка роли
  `rt.Primary` и тот же текст `tui.sessionLoaded`); `/use` без аргумента → тот же список, только сессии
  основной роли; `/knowledge` без аргумента → список заметок, `/knowledge <запрос>` → результаты поиска
  (`Search(query, 10)`), Enter → info-диалог с заметкой (id, заголовок, теги, текст), пустой результат —
  уведомление в транскрипте, как раньше; `/projects` → select-диалог проектов, Enter → info-диалог с
  деталями (имя, пути, vcs, описание); `/new` при активной сессии → подтверждение «Начать новую сессию?».
- **Ctrl+C**: при пустом вводе и без активного хода — подтверждение «Выйти из АРЭС?» («Да» — корректный
  выход с `Leave()` и кодом 0, «Нет» — возврат в обычный режим); в открытом диалоге Ctrl+C ведёт себя как
  Esc; во время хода агента по-прежнему отменяет ход. Ctrl+D — мгновенный выход, как и раньше.
- **i18n**: новые ключи `tui.dlg.*` (заголовки диалогов, «Да»/«Нет», «ничего не найдено», подсказки клавиш,
  вопросы подтверждений) в обоих словарях (en + ru).
- **Тесты**: `dialog_test.go` — навигация/скролл и fuzzy-фильтр `selectDialog`, выбор/отмена, пустой
  список, `confirmDialog` (переключение кнопок, y/n, Esc), `infoDialog` (скролл, закрытие), раскладка
  оверлея (центрирование, рамка с заголовком, ширина/высота в пределах терминала, включая 30×10, все строки
  ровно в ширину кадра); прикладные тесты на `memTerminal` + fake LLM: `/sessions` → выбор переключает
  сессию, `/use` → только сессии основной роли, `/help` → Esc закрывает и печать не попадает в редактор,
  `/projects` → info-диалог, `/knowledge` → заметка и пустой поиск, `/new` → подтверждение, Ctrl+C →
  подтверждение выхода («n» — обычный режим, «y» — выход с кодом 0). В `fullscreen_test.go` обновлены два
  теста под новое поведение: `/help` теперь модальный диалог (закрывается Esc перед следующим вводом) и
  Ctrl+C с пустым вводом спрашивает подтверждение вместо немедленного выхода.

### English
- **Modal dialogs** (`internal/interfaces/tui/dialog.go`): a separate overlay layer above the frame. The
  `Dialog` interface — `Title()`, `Render(width)` and `HandleKey(k) DialogResult` (closed/accepted/value).
  A dialog is drawn after the regular frame, centered, `min(terminal − 4, 72)` wide (never less than 20) and
  at most `terminal − 2` rows high; the frame stays visible around it and every line is exactly frame-wide.
  While a dialog is open it captures all keyboard input (the editor, the suggestion popup and transcript
  scrolling are unavailable); only one dialog can be open at a time.
- **`selectDialog`**: title, filter line (case-insensitive fuzzy filter over label/description — the shared
  `fuzzyMatch` from `suggest.go`), an "N/M" counter, a scroll window and the selected item highlighted with
  `selectedBg`; border `╭─ Title ─╮ … ╰─ key hints ─╯` in `borderAccent`. Keys: printable runes feed the
  filter, Backspace, Ctrl+U clears the filter, Up/Down, PgUp/PgDn, Home/End, Enter selects, Esc cancels; an
  empty result shows "nothing found" and Enter does nothing.
- **`confirmDialog`**: question plus two buttons (`[ No ]` on the left and selected by default, `[ Yes ]` on
  the right; labels from i18n), Left/Right/Tab toggle, Enter confirms the selected button, Esc cancels, y/n
  hotkeys (the Russian layout н/т works too).
- **`infoDialog`**: title and scrollable text (PgUp/PgDn/Up/Down/Home/End), Enter/Esc closes.
- **Commands moved to dialogs**: `/help` → info dialog with the registry command list and key hints;
  `/sessions` → session select dialog (Enter switches the session exactly like `/use`: the same `rt.Primary`
  role check and the same `tui.sessionLoaded` text); `/use` without an argument → the same list limited to
  primary-role sessions; `/knowledge` without an argument → note list, `/knowledge <query>` → search results
  (`Search(query, 10)`), Enter → info dialog with the note (id, title, tags, content), an empty result → a
  transcript notice as before; `/projects` → project select dialog, Enter → info dialog with details (name,
  paths, vcs, description); `/new` with an active session → "Start a new session?" confirmation.
- **Ctrl+C**: with an empty editor and no running turn — an "Exit ARES?" confirmation ("Yes" leaves cleanly
  with `Leave()` and exit code 0, "No" returns to the normal mode); inside an open dialog Ctrl+C behaves as
  Esc; during a turn it still cancels the turn. Ctrl+D still exits immediately.
- **i18n**: new `tui.dlg.*` keys (dialog titles, Yes/No, "nothing found", key hints, confirmation questions)
  in both dictionaries (en + ru).
- **Tests**: `dialog_test.go` — `selectDialog` navigation/scrolling and fuzzy filter, accept/cancel, empty
  list, `confirmDialog` (button toggle, y/n, Esc), `infoDialog` (scroll, close), overlay layout (centering,
  bordered title, width/height within the terminal, including 30×10, every line exactly frame-wide); app-level
  tests on `memTerminal` + fake LLM: `/sessions` → picking switches the session, `/use` → only primary-role
  sessions, `/help` → Esc closes and typing never reaches the editor, `/projects` → info dialog, `/knowledge` →
  note and empty search, `/new` → confirmation, Ctrl+C → exit confirmation ("n" returns to the normal mode,
  "y" exits with code 0). Two tests in `fullscreen_test.go` were updated for the new behaviour: `/help` is now
  a modal dialog (closed with Esc before the next input) and Ctrl+C with an empty editor asks for confirmation
  instead of exiting immediately.

## 2026-12-24 — Полноэкранный TUI в стиле pi (этап 2a): внешний вид, тема, редактор, подсказки слеш-команд
## 2026-12-24 — Fullscreen pi-style TUI (stage 2a): look and feel, theme, editor, slash-command suggestions

### Русский
- **Полноэкранный режим** (`internal/interfaces/tui/`: `terminal.go`, `console_windows.go`,
  `console_other.go`, `theme.go`, `width.go`, `screen.go`, `editor.go`, `suggest.go`, `render.go`,
  `app.go`): alt-screen, raw-режим, скрытый курсор, bracketed paste (на Windows — кодовая страница UTF-8);
  выход из режима гарантирован (`Leave` через `defer`, в том числе по Ctrl+C/Ctrl+D/EOF и при ошибке
  входа); на не-TTY (пайпы, файлы, NUL, тесты) полноэкранный режим не включается никогда. Кадр собирается
  слоями: шапка / транскрипт (viewport) / попап подсказок / рамка редактора / футер.
- **Внешний вид**: шапка `АРЭС v<версия> · провайдер/модель · workspace · сессия`, транскрипт с прокруткой
  PgUp/PgDn и прижатием к низу, рамка редактора `╭─╮ │ ╰─╯` с приглашением `› ` и инверсным курсором,
  футер с подсказкой по клавишам (или описанием выбранной команды) и статусом последнего действия; ответы
  ассистента — с минимальным markdown (заголовки, списки, блоки кода, инлайн-код, `**жирный**`); вывод
  слеш-команд и ошибок идёт в транскрипт. Кадр обёрнут в синхронный вывод (`ESC[?2026h/l`), пишутся
  только изменившиеся строки, полная перерисовка — при смене размера окна и по Ctrl+L.
- **Палитра-тема**: `dark` (по умолчанию), `light`, `mono`; выбор — `--theme dark|light|mono` или
  `ARES_THEME`, непустой `NO_COLOR` принудительно включает `mono`; truecolor SGR (`38;2;R;G;B`) при
  `COLORTERM` с `truecolor`/`24bit`, иначе 256-цветные индексы; 18 ролей палитры (accent, border,
  borderAccent, borderMuted, text, muted, dim, success, error, warning, userBg/userText, selectedBg,
  toolTitle, toolOutput, thinking, headerTitle, footerHint).
- **Многострочный редактор**: текст как `[]rune`, курсор по строкам/символам (стрелки, Home/End,
  Ctrl+A/Ctrl+E), Backspace/Delete, Ctrl+K — до конца строки, Ctrl+W — слово, Ctrl+U — очистить; высота
  1..6 строк с внутренним скроллом и горизонтальным сдвигом длинной строки; история ввода (до 100 записей,
  Up/Down на первой/последней строке); перенос строки — Alt+Enter или Ctrl+J; вставка — bracketed paste.
- **Подсказки слеш-команд**: единый реестр команд (`/help`, `/new`, `/sessions`, `/use <id>`,
  `/knowledge [query]`, `/projects`, `/quit`) питает попап, справку `/help` и подсказку аргумента; фильтр
  по префиксу и fuzzy-подпоследовательности, до 8 видимых строк со скроллом; Up/Down — выбор, Tab/Enter —
  применить (Enter при открытом попапе подставляет подсказку, а не отправляет сообщение), Esc — закрыть;
  для `/use` кандидатами идут id сессий основной роли, для `/knowledge` — id заметок, иначе показывается
  строка использования команды; описание выбранной команды выводится в футере.
- **Ход агента**: спиннер (`| / - \`, тик 100 мс) и подсказка «выполняется» в футере; Esc или Ctrl+C во
  время хода отменяют ход без выхода из приложения; Ctrl+C с непустым вводом очищает ввод, с пустым —
  выходит; Ctrl+D — выход; события агента (assistant/tool/subagent/done/error) и текст usage-сводки общие
  с line-режимом (i18n-шаблоны через `eventText` + `eventStyler`).
- **Выбор режима**: `ARES_TUI=line|full|auto` (неизвестное значение — как `auto`) и флаг `--line`;
  полноэкранный режим включается только при настоящем терминале на вводе и выводе; line-режим не изменился.
- **`internal/term`**: LF (0x0A) больше не считается Enter — это Ctrl+J (перенос строки), Enter в
  raw-режиме приходит как CR; тест декодера обновлён.
- **i18n**: новые ключи `tui.fs.*`, `tui.help.*`, `tui.cmd.*.desc`, `tui.status.*`, `cli.tui.usage`,
  `cli.error.theme` (en + ru).
- **Тесты**: `internal/interfaces/tui` — `theme_test.go`, `width_test.go`, `screen_test.go`,
  `editor_test.go`, `suggest_test.go`, `render_test.go`, `fullscreen_test.go` (smoke на `memTerminal` 100×30
  с fakeLLM, Enter применяет подсказку вместо отправки, Ctrl+C отменяет ход и приложение живо, Ctrl+C
  очищает ввод/выходит, line-режим на не-TTY, выбор режима); `internal/cli` — `tuiflags_test.go`
  (`--line`, `--theme`); `internal/term` — LF как Ctrl+J.
- **Осталось на этап 2b**: модальные диалоги (Select/Confirm/Help) — отдельный слой кадра в `app.go`.

### English
- **Fullscreen mode** (`internal/interfaces/tui/`: `terminal.go`, `console_windows.go`, `console_other.go`,
  `theme.go`, `width.go`, `screen.go`, `editor.go`, `suggest.go`, `render.go`, `app.go`): alt-screen, raw
  mode, hidden cursor, bracketed paste (UTF-8 console code page on Windows); leaving the mode is guaranteed
  (`Leave` via `defer`, including Ctrl+C/Ctrl+D/EOF and a failed Enter); the fullscreen mode is never
  enabled on a non-TTY (pipes, files, NUL, tests). The frame is assembled from layers: header / transcript
  viewport / suggestion popup / editor frame / footer.
- **Look and feel**: header `ARES v<version> · provider/model · workspace · session`, scrollable transcript
  pinned to the bottom, editor frame `╭─╮ │ ╰─╯` with the `› ` prompt and an inverse cursor, footer with key
  hints (or the selected command description) and the last action status; assistant replies use minimal
  markdown (headings, lists, code blocks, inline code, `**bold**`); slash-command output and errors go into
  the transcript. Frames are wrapped into a synchronized update (`ESC[?2026h/l`), only changed rows are
  written, a full redraw happens on resize and on Ctrl+L.
- **Theme palette**: `dark` (default), `light`, `mono`; chosen by `--theme dark|light|mono` or `ARES_THEME`,
  a non-empty `NO_COLOR` forces `mono`; truecolor SGR (`38;2;R;G;B`) when `COLORTERM` contains
  `truecolor`/`24bit`, otherwise 256-color indices; 18 palette roles (accent, border, borderAccent,
  borderMuted, text, muted, dim, success, error, warning, userBg/userText, selectedBg, toolTitle,
  toolOutput, thinking, headerTitle, footerHint).
- **Multiline editor**: text as `[]rune`, cursor across rows/characters (arrows, Home/End, Ctrl+A/Ctrl+E),
  Backspace/Delete, Ctrl+K to line end, Ctrl+W a word, Ctrl+U clear; 1..6 rows high with inner scroll and a
  horizontal shift for long lines; input history (up to 100 entries, Up/Down on the first/last row); newline
  via Alt+Enter or Ctrl+J; insertion via bracketed paste.
- **Slash-command suggestions**: one command registry (`/help`, `/new`, `/sessions`, `/use <id>`,
  `/knowledge [query]`, `/projects`, `/quit`) feeds the popup, the `/help` output and the argument hints;
  prefix filter plus fuzzy subsequence, up to 8 visible rows with scrolling; Up/Down select, Tab/Enter accept
  (Enter with an open popup applies the suggestion instead of sending the message), Esc closes; `/use`
  suggests primary-role session ids, `/knowledge` suggests note ids, otherwise the command usage line is
  shown; the selected command description is displayed in the footer.
- **Agent turn**: spinner (`| / - \`, 100 ms tick) and a "working" hint in the footer; Esc or Ctrl+C cancels
  the turn without leaving the app; Ctrl+C with non-empty input clears it, with empty input exits; Ctrl+D
  exits; agent events (assistant/tool/subagent/done/error) and the usage summary text are shared with the
  line mode (i18n templates through `eventText` + `eventStyler`).
- **Mode selection**: `ARES_TUI=line|full|auto` (an unknown value behaves as `auto`) and the `--line` flag;
  the fullscreen mode is enabled only when both stdin and stdout are a real terminal; the line mode is
  unchanged.
- **`internal/term`**: LF (0x0A) is no longer an Enter — it is Ctrl+J (newline), Enter arrives as CR in raw
  mode; the decoder test is updated.
- **i18n**: new keys `tui.fs.*`, `tui.help.*`, `tui.cmd.*.desc`, `tui.status.*`, `cli.tui.usage`,
  `cli.error.theme` (en + ru).
- **Tests**: `internal/interfaces/tui` — `theme_test.go`, `width_test.go`, `screen_test.go`,
  `editor_test.go`, `suggest_test.go`, `render_test.go`, `fullscreen_test.go` (smoke on a 100×30
  `memTerminal` with a fake LLM, Enter applies a suggestion instead of sending, Ctrl+C cancels a turn and
  the app stays alive, Ctrl+C clears input/exits, line mode on a non-TTY, mode selection); `internal/cli` —
  `tuiflags_test.go` (`--line`, `--theme`); `internal/term` — LF as Ctrl+J.
- **Left for stage 2b**: modal dialogs (Select/Confirm/Help) — another frame layer in `app.go`.

## 2026-12-24 — Пробный запуск новой сборки (trial) и единый поиск Go
## 2026-12-24 — Trial run of a new build (trial) and unified Go lookup

### Русский
- **Пробный запуск (`internal/trial`, тул `self_trial`, CLI `ares trial`)**: сборка тестового бинарника
  `bin/ares-trial(.exe)` с провенансом (`-ldflags` как в `scripts/build.ps1`) и health-check (`--version` и
  `doctor --json`); `start` запускает его отдельным процессом (новое окно консоли на Windows, `setsid` на
  Unix) с проверкой живучести; идемпотентный `rollback` останавливает процесс и удаляет тестовый бинарник.
  Состояние — `bin/ares-trial.json`, фазы `built|running|failed|rolled_back`; при провале проверки —
  авто-откат. Production-бинарник `bin/ares(.exe)` никогда не перезаписывается. `self_trial` доступен
  `orchestrator`/`worker`/`worker-very-smart`, у `reviewer` отсутствует. i18n-ключи `trial.*` (en+ru),
  строка в `--help`.
- **Единый поиск Go (`internal/gobin`)**: `gobin.Find` — PATH → `GOROOT/bin` → стандартные места, первым —
  каталог SDK АРЭС (`ARES_GO_SDK_DIR` / `%USERPROFILE%\sdk` / `~/.ares/sdk`); `selfupdate.FindGoBinary` и
  `builtin.findGoBinary` — обёртки, `internal/sdk` переведён на `gobin`. Исправляет «Go not found» в
  `self_checks`, когда Go установлен в каталог SDK АРЭС.
- **Доводка trial по замечаниям ревью**: `self_trial` с `action=start` без явных `args` добавляет
  `--workspace <рабочая папка>` (явно переданные args не меняются); при провале `go build` устаревший
  тестовый бинарник удаляется; отчёт `build` всегда содержит обе проверки (`--version` и `doctor --json`),
  а без go — фазу `failed` и пути; `ares trial` использует общий `printErr`.
- **Вывод `ares trial` при неверной подкоманде**: текст использования печатается отдельной строкой, а сообщение
  об ошибке формируется через `cli.error.unknownArg` — без `%!s(MISSING)` (раньше в формат `cli.error.prefix`
  передавался один аргумент вместо двух).
- **Тесты**: `internal/trial` (15 функций), `internal/gobin`, `internal/tools/builtin` (`self_trial`),
  `internal/cli` (`ares trial`), матрица ролей.

### English
- **Trial run (`internal/trial`, `self_trial` tool, `ares trial` CLI)**: builds the trial binary
  `bin/ares-trial(.exe)` with provenance (`-ldflags` as in `scripts/build.ps1`) and health-checks it
  (`--version` and `doctor --json`); `start` launches it as a separate process (new console window on Windows,
  `setsid` on Unix) and verifies liveness; idempotent `rollback` stops the process and removes the trial
  binary. State lives in `bin/ares-trial.json`, phases `built|running|failed|rolled_back`; a failed health
  check triggers auto-rollback. The production binary `bin/ares(.exe)` is never overwritten. `self_trial` is
  available to `orchestrator`/`worker`/`worker-very-smart` and absent for `reviewer`. i18n keys `trial.*`
  (en+ru), a line in `--help`.
- **Unified Go lookup (`internal/gobin`)**: `gobin.Find` — PATH → `GOROOT/bin` → standard locations, the ARES
  Go SDK dir first (`ARES_GO_SDK_DIR` / `%USERPROFILE%\sdk` / `~/.ares/sdk`); `selfupdate.FindGoBinary` and
  `builtin.findGoBinary` are wrappers; `internal/sdk` now uses `gobin`. Fixes "Go not found" in `self_checks`
  when Go lives in the ARES SDK dir.
- **Trial refinements from review**: `self_trial` with `action=start` and no explicit `args` appends
  `--workspace <workspace dir>` (explicit args are left untouched); a failed `go build` removes the stale
  trial binary; the `build` report always contains both checks (`--version` and `doctor --json`), and with no
  Go SDK reports phase `failed` with paths; `ares trial` now uses the shared `printErr`.
- **`ares trial` usage on a wrong subcommand**: the usage text is printed on its own line and the error message
  is built via `cli.error.unknownArg` — no `%!s(MISSING)` any more (the `cli.error.prefix` format used to
  receive one argument instead of two).
- **Tests**: `internal/trial` (15 functions), `internal/gobin`, `internal/tools/builtin` (`self_trial`),
  `internal/cli` (`ares trial`), role matrix.

## 2026-12-23 — Каталог настроек пользователя (~/.ares)
## 2026-12-23 — User settings dir (~/.ares)

### Русский
- **Каталог настроек**: `.env`, `roles.json` и `data/` теперь живут в `~/.ares` (`%USERPROFILE%\.ares`
  на Windows), а не в корне репозитория АРЭС; каталог переопределяется `ARES_HOME` (читается только из
  окружения процесса, не из `.env`). Если домашний каталог не определяется — фолбэк на корень репозитория.
- **Перенос старых настроек**: на старте CLI/TUI/web `config.ApplySettings` копирует из корня репозитория
  АРЭС в каталог настроек отсутствующие там `.env` (режим 0600), `roles.json` и `data/` (рекурсивно);
  оригиналы не удаляются и не изменяются, совпадающие каталоги и не-репозиторий — no-op. Ошибка переноса
  выводится предупреждением, работа продолжается по-старому — в корне репозитория.
- **Загрузка `.env`**: сначала `<каталог настроек>/.env`, затем `.env` в корне репозитория АРЭС — фолбэк
  для ещё не заданных ключей; переменные окружения процесса не перетираются, отсутствие файла — не ошибка.
- **`ares setup` и `ares doctor`**: мастер пишет/обновляет `.env` в каталоге настроек; `data` и
  `roles.json` (`ARES_ROLES_FILE` → `<каталог настроек>/roles.json` → `<dataDir>/roles.json`) ищутся от
  него; `ares doctor [--json]` показывает каталог настроек (поле `settings_dir`).
- **Тесты**: `internal/config` — выбор каталога, `ARES_HOME`, перенос/идемпотентность/фолбэк, приоритет
  `.env`; CLI-тесты изолированы через `ARES_HOME` во временном каталоге.

### English
- **Settings dir**: `.env`, `roles.json` and `data/` now live in `~/.ares` (`%USERPROFILE%\.ares` on
  Windows) instead of the ARES repository root; the dir is overridden by `ARES_HOME` (read from the process
  environment only, not from `.env`). If the home dir cannot be determined, it falls back to the repo root.
- **Legacy settings adoption**: on startup CLI/TUI/web call `config.ApplySettings`, which copies `.env`
  (mode 0600), `roles.json` and `data/` (recursively) from the ARES repo root into the settings dir only
  when missing there; the originals are left untouched, identical dirs or a non-repo root are a no-op.
  An adopt error is reported and the run falls back to the old repo-root layout.
- **`.env` loading**: `<settings dir>/.env` first, then the ARES repo root `.env` as a fallback for keys
  still missing; process env vars are never overwritten, a missing file is not an error.
- **`ares setup` and `ares doctor`**: the wizard writes/updates `.env` in the settings dir; `data` and
  `roles.json` (`ARES_ROLES_FILE` → `<settings dir>/roles.json` → `<dataDir>/roles.json`) are resolved from
  it; `ares doctor [--json]` shows the settings dir (the `settings_dir` field).
- **Tests**: `internal/config` — dir resolution, `ARES_HOME`, adoption/idempotency/fallback, `.env`
  precedence; CLI tests are isolated via `ARES_HOME` in a temp dir.

---

## 2026-12-23 — Настраиваемый таймаут LLM, статус задачи, проверки UI и usage-снимок
## 2026-12-23 — Configurable LLM timeout, task status, UI runtime checks and usage snapshot

### Русский
- **Таймаут LLM**: `ARES_LLM_TIMEOUT` (секунды, целое > 0; default 120), per-role
  `ARES_<UPPER_NAME>_LLM_TIMEOUT` и `llm_timeout` в `roles.json`; приоритет роль → `roles.json` → global
  → 120; некорректные значения env/файла — ошибка загрузки ролей. `RoleConfig.LLMTimeout` применяется
  LLM-клиентом; `ares roles [--json]` показывает `llm_timeout`; обновлены `.env.example`, `roles.example.json`.
- **Тул `task_set_status({status:"open"|"in_progress"|"done"})`**: меняет статус текущей задачи (для
  субагента — задачи корневой сессии), валидирует значение и наличие задачи; доступен
  orchestrator/worker/worker-very-smart, у reviewer тула нет (и защита в туле). `storage.SetTaskStatus`;
  в промпт добавлен статус текущей задачи. Промпты orchestrator/worker/very-smart требуют ставить
  `in_progress` в начале и `done` после приёмки reviewer/успешного завершения.
- **Промпты**: worker/worker-very-smart/reviewer обязаны для HTML/JS/UI/3D-задач проверять реальное
  поведение в headless-браузере через `shell_exec` (Edge/Chrome `--headless`: консоль, DOM,
  рендер/скриншот), если браузер доступен; `usage_stats` — снимок на момент вызова, для итогового отчёта
  запрашивать в самом конце и указывать время снимка (или пересчитывать/помечать).
- **Тесты**: env/роль/`roles.json`/валидация таймаута; реальный короткий таймаут в клиенте через
  `AgentSystem`; смена статуса задачи (субагент/корневая сессия, персистентность, валидация, reviewer),
  матрица ролей/промпты/CLI-вывод `llm_timeout`.

### English
- **LLM timeout**: `ARES_LLM_TIMEOUT` (seconds, positive integer; default 120), per-role
  `ARES_<UPPER_NAME>_LLM_TIMEOUT` and `llm_timeout` in `roles.json`; priority role → `roles.json` → global
  → 120; invalid env/file values fail role loading. `RoleConfig.LLMTimeout` is applied by the LLM client;
  `ares roles [--json]` shows `llm_timeout`; `.env.example` and `roles.example.json` updated.
- **Tool `task_set_status({status:"open"|"in_progress"|"done"})`**: changes the current task status (root
  session task for subagents), validates the value and task presence; available to
  orchestrator/worker/worker-very-smart, reviewer has no such tool (also rejected inside the tool).
  `storage.SetTaskStatus`; the task status is shown in the prompt block. Prompts of orchestrator/worker/
  very-smart require setting `in_progress` at the start and `done` after reviewer acceptance/success.
- **Prompts**: worker/worker-very-smart/reviewer must verify real behavior of HTML/JS/UI/3D tasks in a
  headless browser via `shell_exec` (Edge/Chrome `--headless`: console errors, DOM, rendering/screenshot)
  when available; `usage_stats` is a snapshot at call time — for a final report call it at the very end and
  state the snapshot time (or recompute/mark it).
- **Tests**: timeout env/role/`roles.json`/validation; a real short timeout applied by the client through
  `AgentSystem`; task status changes (subagent/root session, persistence, validation, reviewer), role
  matrix/prompts/CLI `llm_timeout` output.

---

## 2026-12-23 — Этап 2, раунд 2: исправления по ревью
## 2026-12-23 — Stage 2, round 2: review fixes

### Русский
- **SDK-распаковка**: до замены `<dir>/go` проверяется наличие обычного не-symlink файла
  `go/bin/go(.exe)` в новом дереве — архив без бинарника или с каталогом вместо него отклоняется,
  старая установка и временные каталоги не затрагиваются; пропускаются служебные PAX-заголовки tar
  (`TypeXGlobalHeader`/`TypeXHeader`); старые `.ares-go-old-*` чистятся при следующих установках, ошибка
  удаления backup даёт предупреждение (не молча).
- **SDK PATH/Install**: чтение пользовательского PATH через PowerShell в UTF-8 (кириллица не портится);
  при ошибке обновления PATH после успешной распаковки ошибка сообщает, что SDK установлен, и путь к
  бинарнику/каталогу для ручного добавления.
- **Локализация ошибок приложения**: `app.ResolveWorkspace`/`ResolveTaskFile`/`app.New` берут язык из
  `Env["ARES_LANG"]`/`cfg.Lang`, а не из process env; `ResolveTaskFile` принимает `lang`.
- **Web**: `Allow: GET, HEAD` для статики; тело запроса больше 1 МБ → 413 (`web.error.tooLarge`);
  тесты на не-ASCII/длинный title, 413, отсутствие бинарника/каталог вместо него, PAX, не-ASCII PATH,
  ошибки PATH, очистку/предупреждение backup, локализацию через `Env`.

### English
- **SDK extraction**: before swapping `<dir>/go`, the new tree must contain a regular non-symlink
  `go/bin/go(.exe)` — an archive without the binary or with a directory in its place is rejected, the old
  install and temp dirs are untouched; tar PAX headers (`TypeXGlobalHeader`/`TypeXHeader`) are skipped;
  stale `.ares-go-old-*` backups are cleaned on later installs, a backup removal failure warns instead of
  being ignored.
- **SDK PATH/Install**: user PATH is read from PowerShell in UTF-8 (Cyrillic paths survive); if PATH
  update fails after a successful extraction, the error states that the SDK is installed and gives the
  binary/bin dir to add manually.
- **App error localization**: `app.ResolveWorkspace`/`ResolveTaskFile`/`app.New` take the language from
  `Env["ARES_LANG"]`/`cfg.Lang`, not process env; `ResolveTaskFile` accepts `lang`.
- **Web**: `Allow: GET, HEAD` for static files; request body over 1 MB → 413 (`web.error.tooLarge`); tests
  for non-ASCII/long title, 413, missing/dir Go binary, PAX, non-ASCII PATH, PATH failure, backup
  cleanup/warning, localization via `Env`.

---

## 2026-12-23 — Этап 2, раунд 1: исправления по ревью
## 2026-12-23 — Stage 2, round 1: review fixes

### Русский
- **Go SDK**: `DefaultInstallDir()` теперь родитель `go/` (`%USERPROFILE%\sdk` / `~/.ares/sdk`), поэтому
  `BinaryPath(DefaultInstallDir())` = `.../go/bin/go(.exe)`; `Detect`/`standardCandidates` включают
  `BinaryPath(DefaultInstallDir())` (учитывает `ARES_GO_SDK_DIR`) с дедупликацией; `doctor` и `go_sdk
  status` показывают согласованные `expected_dir`/`expected_binary`.
- **Безопасная распаковка SDK**: отклоняются любые компоненты `..` до `Clean` и всё вне `go/...`,
  распаковка идёт во временный каталог под `destDir` с проверкой отсутствия симлинков/junction, замена
  `<destDir>/go` — только после полного успеха (старая установка сохраняется при ошибке/неподдерживаемом
  архиве); лимит размера проверяется до приведения/сложения и по фактически скопированным байтам (zip и tar).
- **TUI**: `FormatEvent` использует i18n для всех веток (session, done, step limit, error, tool,
  subagent), `fsutil.TruncateLang` — язык пометки об усечении; тесты en/ru.
- **Web**: `title` сессии проходит `security.Redact` и ограничение длины; неверные методы → 405 с
  `Allow`; security-заголовки (`nosniff`, `X-Frame-Options`, `Referrer-Policy`, CSP `default-src 'self'`);
  пустой `Host` → `127.0.0.1`; вывод URL/остановки на языке `rt.Config.Lang`; SSE-fallback учитывает
  `done`/`error` только primary-роли; отмена контекста до/после блокировки не создаёт сообщений/задач;
  `turnLocks` очищаются после ходов; тесты на параллельные ходы, отмену, заголовки и 405/Allow.
- **Прочее**: `Ensure`/`go_sdk install` не переустанавливают уже установленный Go без `--force`;
  `addUserPath` нормализует сравнение записей PATH (регистр/слэш) и сохраняет чужие записи; локализованное
  усечение (en/ru) вместо русского в EN; `app.New`/`ResolveWorkspace` используют `cfg.Lang`; убраны
  устаревшие i18n-ключи и упоминание «этапа 2» в ошибке `self_checks`; RU-сводка usage — «Итог:».

### English
- **Go SDK**: `DefaultInstallDir()` is now the parent of `go/` (`%USERPROFILE%\sdk` / `~/.ares/sdk`), so
  `BinaryPath(DefaultInstallDir())` = `.../go/bin/go(.exe)`; `Detect`/`standardCandidates` include
  `BinaryPath(DefaultInstallDir())` (honoring `ARES_GO_SDK_DIR`) with dedup; `doctor` and `go_sdk status`
  report consistent `expected_dir`/`expected_binary`.
- **Safe SDK extraction**: any `..` component is rejected before `Clean` and only `go/...` entries are
  allowed; extraction goes to a temp dir under `destDir` with symlink/junction checks and swaps
  `<destDir>/go` only on full success (old install kept on failure/unsupported archive); the size limit is
  checked before casts/additions and against actual copied bytes (zip and tar).
- **TUI**: `FormatEvent` uses i18n for every branch (session, done, step limit, error, tool, subagent);
  `fsutil.TruncateLang` localizes the truncation marker; en/ru tests.
- **Web**: session `title` is passed through `security.Redact` and length-limited; wrong methods → 405
  with `Allow`; security headers (`nosniff`, `X-Frame-Options`, `Referrer-Policy`, CSP `default-src
  'self'`); empty `Host` → `127.0.0.1`; URL/stop output uses `rt.Config.Lang`; SSE fallback counts
  `done`/`error` only for the primary role; canceled context before/after the lock creates no messages or
  tasks; `turnLocks` are cleaned up; tests for parallel turns, cancel, headers and 405/Allow.
- **Misc**: `Ensure`/`go_sdk install` do not reinstall an existing Go without `--force`; `addUserPath`
  normalizes PATH comparison (case/trailing slash) and preserves other entries; localized truncation
  (en/ru) instead of Russian in EN; `app.New`/`ResolveWorkspace` use `cfg.Lang`; removed stale i18n keys
  and the "stage 2" mention in the `self_checks` error; RU usage summary now says «Итог:».

---

## 2026-12-23 — Раунд 5: маскирование username-only токенов при нестандартных слэшах
## 2026-12-23 — Round 5: username-only token masking with non-standard slashes

### Русский
- **Маскирование URL**: `security.MaskURL`/`MaskURLs` теперь скрывают и username-only токены (без
  пароля) при одном и более слэшах после схемы (`http:///token@host/x`, `http:/token@host/x`,
  `ftp:///token@host/x`) и у URL без схемы (`://token@host`, `:/token@host`). Пути Windows (`C:/…`,
  `C:\…`), `file:///…`, `git@github.com:o/r.git`, обычный email/`mailto:` и нормальные URL
  (включая `@` в пути, например `https://host/path@file`) не искажаются. Ошибки `web_fetch` и
  LLM-клиента не раскрывают секреты ни в одной из этих форм.

### English
- **URL masking**: `security.MaskURL`/`MaskURLs` now also hide username-only tokens (no password)
  with one or more slashes after the scheme (`http:///token@host/x`, `http:/token@host/x`,
  `ftp:///token@host/x`) and in scheme-less URLs (`://token@host`, `:/token@host`). Windows paths
  (`C:/…`, `C:\…`), `file:///…`, `git@github.com:o/r.git`, plain email/`mailto:` and normal URLs
  (including `@` in a path, e.g. `https://host/path@file`) are not distorted. `web_fetch` and LLM
  client errors no longer leak secrets in any of these forms.

---

## 2026-12-23 — Раунд 4: маскирование credentials и полная очистка API-ключа
## 2026-12-23 — Round 4: credentials masking and full API key clearing

### Русский
- **Маскирование URL**: `security.MaskURL`/`MaskURLs` теперь скрывают credentials и в нестандартных
  формах URL (`://user:pass@host`, `http:///user:pass@host/x`, `user:pass@host/x`), не задевая обычный
  email, `mailto:`-ссылки и пути Windows. Ошибки `web_fetch` (недопустимый URL, сетевые, чтение тела,
  таймаут) и LLM-клиента больше не раскрывают секреты в таких формах.
- **Query-секреты**: значения query-параметров (`?token=...`) маскируются в ошибках `web_fetch`;
  в самих запросах URL и query остаются сырыми.
- **Вывод без секретов**: `ares roles` (текст и `--json`) и сводка `ares setup` печатают `base_url`
  через `MaskURL` (`https://***@proxy.example/v1`); вопрос мастера про base URL тоже показывает
  замаскированное значение. В `.env`/конфиге/запросах к провайдеру URL остаётся сырым.
- **Очистка ключа в `ares setup`**: `--api-key ""` очищает обе строки — `AI_API_KEY` и алиас
  `ARES_API_KEY` (алиас трогается только если присутствует в файле); установка нового ключа также
  обновляет алиас, поэтому старый ключ не «воскресает» через fallback `config.LoadConfig`, а сводка
  «not set» соответствует факту. Чужие строки `.env` сохраняются.
- **Мастер**: ввод `-` на вопросе про API-ключ явно очищает ключ (Enter по-прежнему «оставить текущий»).

### English
- **URL masking**: `security.MaskURL`/`MaskURLs` now hide credentials in non-standard URL forms too
  (`://user:pass@host`, `http:///user:pass@host/x`, `user:pass@host/x`) without touching plain email,
  `mailto:` links or Windows paths. `web_fetch` errors (invalid URL, network, body read, timeout) and
  LLM client errors no longer leak secrets in those forms.
- **Query secrets**: query parameter values (`?token=...`) are masked in `web_fetch` errors; requests
  themselves still use the raw URL and query.
- **Secret-free output**: `ares roles` (text and `--json`) and the `ares setup` summary print `base_url`
  via `MaskURL` (`https://***@proxy.example/v1`); the wizard's base URL question also shows the masked
  value. The URL stays raw in `.env`/config/provider requests.
- **Key clearing in `ares setup`**: `--api-key ""` clears both lines — `AI_API_KEY` and the
  `ARES_API_KEY` alias (the alias is touched only if present in the file); setting a new key also
  updates the alias, so the old key cannot "resurrect" via the `config.LoadConfig` fallback and the
  "not set" summary matches reality. Unrelated `.env` lines are preserved.
- **Wizard**: typing `-` at the API key question explicitly clears the key (Enter still keeps the current one).

---

## 2026-12-23 — Этап 2: TUI, веб-интерфейс, doctor, setup-go и go_sdk
## 2026-12-23 — Stage 2: TUI, web UI, doctor, setup-go and go_sdk

### Русский
- **Общий рантайм** `internal/app`: сборка конфига/ролей/тулов/хранилища, workspace и проектов,
  общая `PrepareRun` (задача + связь с сессией) для `run`, TUI и веба; `internal/term` — настоящее
  определение терминала (Windows `GetConsoleMode`, чтобы NUL/пайпы не считались терминалом).
- **TUI** (`ares` без аргументов или `ares tui [--workspace] [--project]`): line-based чат с primary-ролью,
  события по ролям (`assistant_text`, `tool_start/result` с усечением, `subagent_start/end`, `done`,
  `error`), статус во время хода, сводка usage после хода, ошибки LLM не роняют TUI; ANSI-цвета только в
  реальном терминале и без `NO_COLOR`; команды `/help`, `/new`, `/sessions`, `/use <id>`,
  `/knowledge [запрос]`, `/projects`, `/quit` (Ctrl+C/Ctrl+D); первое сообщение новой сессии создаёт
  задачу (`manual`, заголовок из сообщения, авто-привязка проекта по workspace). Чистые функции
  `ParseCommand`, `FormatEvent`, `ColorEnabled`, `FormatUsageSummary`; пустой `.env` — мастер в терминале
  или ошибка с подсказкой `ares setup`.
- **Веб-интерфейс** (`ares web [--port] [--host] [--workspace] [--project]`): SPA встроена через
  `//go:embed` (index.html/style.css/app.js, тёмная адаптивная тема, без CDN, словари en/ru, DOM только
  через `textContent` — без XSS), API: `GET /api/health` (`{ok, lang}`), `GET/POST /api/sessions`,
  `GET/DELETE /api/sessions/:id` (каскад), `POST /api/sessions/:id/messages` (SSE `data: <json>\n\n`,
  первое сообщение создаёт/связывает задачу), `GET /api/knowledge[/:id]` (read-only), `GET /api/projects`,
  `GET /api/task?session_id=`; ошибки JSON со статусами и redact; статика только из embed (path traversal →
  404); ходы одной сессии сериализуются; обрыв клиента отменяет контекст хода; корректная остановка по
  SIGINT/SIGTERM; по умолчанию только loopback `127.0.0.1:5887`, без авторизации (локальный интерфейс).
- **Go SDK bootstrap** `internal/sdk`: `Detect()` (PATH и стандартные места, версия/источник),
  `Install`/`Ensure` — индекс `go.dev/dl/?mode=json`, последний стабильный или заданная версия, скачивание
  zip/tar.gz с проверкой SHA256, безопасная распаковка (защита от zip-slip/tar-slip, лимиты размера) в
  `<dir>/go/bin/go(.exe)`, добавление в пользовательский PATH на Windows через PowerShell без дублей
  (Unix/`--no-path` — инструкция). `ARES_GO_DL_URL`, `ARES_GO_SDK_DIR`, `ARES_GO_NO_PATH=1` — зеркало/каталог/тесты.
- **CLI**: `ares doctor [--json]` (Go SDK, git, конфиг с маскированием URL и только признаком наличия ключа,
  роли, workspace, каталоги данных, интеграции, версия; exit 1 при критичном: нет Go SDK/git/валидных
  ролей; подсказка `ares setup-go`; локализовано); `ares setup-go [--version] [--dir] [--no-path]
  [--force] [--yes]` (подтверждение в терминале или `--yes`, проверка версии установленного бинарника,
  вывод пути/инструкции); обновлены `--help` (en/ru) и подсказки.
- **Тул `go_sdk({action:"status"|"install", version?})`**: `status` — JSON (found/path/version/source/
  expected_dir/expected_binary), доступен всем ролям; `install` — orchestrator/worker/worker-very-smart
  (reviewer только status), только после согласия пользователя; в runtime-блок промптов всех ролей
  добавлен статус Go SDK и подсказка предложить установку через `go_sdk`/`ares setup-go` при отсутствии.
- **Тесты**: sdk (fake-индекс, установка, SHA256 mismatch, zip/tar-slip, версия не найдена, Ensure),
  TUI (команды, форматирование, NO_COLOR, fake stdin/out + fake LLM, /new, /use, ошибки, ru), web
  (embed-статика, health, CRUD/каскад, SSE с delegate→worker→ответ, задача, 400/404/405, traversal,
  knowledge/projects/task API, ru, реальный сервер на :0 с остановкой), CLI (doctor JSON/критичные
  случаи/маскирование, setup-go с фейковым сервером, parseWebArgs, пустой `.env`), go_sdk tool.

### English
- **Shared runtime** `internal/app`: config/roles/tools/store assembly, workspace and project resolution,
  shared `PrepareRun` (task + session linking) for `run`, TUI and web; `internal/term` — real terminal
  detection (Windows `GetConsoleMode` so NUL/pipes are not treated as a terminal).
- **TUI** (`ares` with no args or `ares tui [--workspace] [--project]`): line-based chat with the primary
  role, per-role events (`assistant_text`, truncated `tool_start/result`, `subagent_start/end`, `done`,
  `error`), in-turn status, usage summary after each turn, LLM errors do not crash the TUI; ANSI colors only
  on a real TTY without `NO_COLOR`; commands `/help`, `/new`, `/sessions`, `/use <id>`, `/knowledge [query]`,
  `/projects`, `/quit` (Ctrl+C/Ctrl+D); the first message of a new session creates a task (`manual`, title
  from the message, project auto-attach by workspace). Pure helpers `ParseCommand`, `FormatEvent`,
  `ColorEnabled`, `FormatUsageSummary`; empty `.env` → wizard in a terminal or an error hinting `ares setup`.
- **Web UI** (`ares web [--port] [--host] [--workspace] [--project]`): embedded SPA via `//go:embed`
  (index.html/style.css/app.js, dark responsive theme, no CDN, en/ru dictionaries, DOM via `textContent`
  only — no XSS), API: `GET /api/health` (`{ok, lang}`), `GET/POST /api/sessions`, `GET/DELETE
  /api/sessions/:id` (cascade), `POST /api/sessions/:id/messages` (SSE `data: <json>\n\n`, first message
  creates/links the task), `GET /api/knowledge[/:id]` (read-only), `GET /api/projects`, `GET
  /api/task?session_id=`; JSON errors with statuses and redaction; static only from embed (path traversal →
  404); turns of one session are serialized; client disconnect cancels the turn context; graceful shutdown
  on SIGINT/SIGTERM; default loopback `127.0.0.1:5887`, no auth (local interface).
- **Go SDK bootstrap** `internal/sdk`: `Detect()` (PATH and standard locations, version/source),
  `Install`/`Ensure` — `go.dev/dl/?mode=json` index, latest stable or requested version, zip/tar.gz
  download with SHA256 verification, safe extraction (zip-slip/tar-slip protection, size limits) into
  `<dir>/go/bin/go(.exe)`, user PATH update on Windows via PowerShell without duplicates (Unix/`--no-path`
  → instructions). `ARES_GO_DL_URL`, `ARES_GO_SDK_DIR`, `ARES_GO_NO_PATH=1` — mirror/dir/tests.
- **CLI**: `ares doctor [--json]` (Go SDK, git, config with masked URL and key presence only, roles,
  workspace, data dirs, integrations, version; exit 1 on critical: no Go SDK/git/valid roles; hint `ares
  setup-go`; localized); `ares setup-go [--version] [--dir] [--no-path] [--force] [--yes]` (confirmation in
  a terminal or `--yes`, installed binary version check, prints path/instruction); `--help` updated (en/ru).
- **Tool `go_sdk({action:"status"|"install", version?})`**: `status` — JSON (found/path/version/source/
  expected_dir/expected_binary), available to all roles; `install` — orchestrator/worker/worker-very-smart
  (reviewer status only), only after user consent; every role's runtime prompt block includes the Go SDK
  status and a hint to offer installation via `go_sdk`/`ares setup-go` when missing.
- **Tests**: sdk (fake index, install, SHA256 mismatch, zip/tar-slip, version not found, Ensure), TUI
  (commands, formatting, NO_COLOR, fake stdin/out + fake LLM, /new, /use, errors, ru), web (embedded
  static, health, CRUD/cascade, SSE with delegate→worker→answer, task creation, 400/404/405, traversal,
  knowledge/projects/task API, ru, real server on :0 with shutdown), CLI (doctor JSON/critical cases/
  masking, setup-go with fake server, parseWebArgs, empty `.env`), go_sdk tool.

---

## 2026-12-23 — Раунд 3: исправления по ревью
## 2026-12-23 — Round 3: review fixes

### Русский
- **Маскирование userinfo в ошибках**: `web_fetch` и LLM-клиент (`postJSON`, `apiError`) маскируют URL и
  текст ошибок через `security.MaskURL`/`MaskURLs` (включая username-токены, которые Go не скрывает).
- **`task_set_projects`**: строгая валидация — только массив непустых строк (`null`/строка/число/объект/
  нестроковый элемент → ошибка, задача не меняется; `[]` — отвязать).
- **Очистка в `ares setup`/мастере**: явная очистка `AI_API_KEY` (`--api-key ""`) и
  `ARES_REASONING_EFFORT` (`--reasoning-effort ""`, интерактивный Enter на effort) заменяет строку на
  пустое значение; «не трогать» отличается от «очистить»; сводка CLI совпадает с фактом. Неизвестный
  непустой `--lang` — ошибка (неизвестный `ARES_LANG` из env по-прежнему → `en`).
- **i18n**: `.env` загружается до обработки `--help`, запуска без аргументов, `roles --help` и `projects`
  без аргументов (язык из `.env` работает); локализованы ошибки `resolveWorkspace`/`resolveTaskFile`,
  ошибки storage проектов/задач и RU-подписи `ares roles`.
- **Надёжность**: общий мьютекс `storage.Store` по `dataDir` (проекты/задачи/usage/сессии не теряют
  обновления между экземплярами); при устаревшем/битом `task_id` у сессии создаётся новая задача и
  `session.task_id` обновляется; путь проекта для workspace проверяется на существование.
- **Прочее**: `web_fetch` разрешает ровно 10 редиректов; OpenAI-запросы не отправляют `raw_content`
  (Anthropic thinking-блоки) и `created_at`; пустые значения `--workspace=`/`--provider=`/`--task-file=`
  у `run` — понятная ошибка; обновлены описание `cwd` в `shell_exec` и `ToolContext` в
  `integrations/README.md`.

### English
- **Userinfo masking in errors**: `web_fetch` and the LLM client (`postJSON`, `apiError`) mask URLs and
  error text via `security.MaskURL`/`MaskURLs` (including username tokens that Go does not hide).
- **`task_set_projects`**: strict validation — array of non-empty strings only (`null`/string/number/
  object/non-string element → error, task unchanged; `[]` detaches all).
- **Clearing in `ares setup`/wizard**: explicit clearing of `AI_API_KEY` (`--api-key ""`) and
  `ARES_REASONING_EFFORT` (`--reasoning-effort ""`, interactive Enter on effort) overwrites the line with
  an empty value; "leave untouched" differs from "clear"; CLI summary matches reality. Unknown non-empty
  `--lang` is an error (unknown `ARES_LANG` from env still falls back to `en`).
- **i18n**: `.env` is loaded before `--help`, no-args start, `roles --help` and `projects` with no args
  (`ARES_LANG` from `.env` works); localized `resolveWorkspace`/`resolveTaskFile` errors, storage
  projects/tasks errors and RU labels of `ares roles`.
- **Robustness**: shared `storage.Store` mutex per `dataDir` (projects/tasks/usage/sessions do not lose
  updates across instances); a stale/broken `task_id` on a session creates a new task and updates
  `session.task_id`; a project path chosen as workspace is checked for existence.
- **Misc**: `web_fetch` allows exactly 10 redirects; OpenAI requests omit `raw_content` (Anthropic thinking
  blocks) and `created_at`; empty `--workspace=`/`--provider=`/`--task-file=` values for `run` fail
  clearly; `shell_exec` cwd description and `ToolContext` in `integrations/README.md` updated.

---

## 2026-12-23 — Раунд 3: русское название АРЭС, проекты и задачи
## 2026-12-23 — Round 3: Russian name АРЭС, projects and tasks

### Русский
- **Русское название**: по-русски проект называется **АРЭС** — «Автономная рекурсивная эволюционирующая
  система». Используется в русских текстах i18n (help/приветствие/ошибки/мастер), русских дефолтных
  промптах ролей, строке происхождения сборки (`АРЭС собран из GitHub-репозитория …`), `readme.md` (RU) и
  `changelog.md` (RU). В английских текстах — ARES (Autonomous Recursive Evolving System).
- **Проекты**: реестр `$ARES_DATA_DIR/projects.json` (атомарная запись, мьютекс): `name` (слаг),
  `description`, `paths` (1+ существующих абсолютных нормализованных папок), `vcs` (`git`/`svn`/`unknown`
  по наличию `.git`/`.svn`), `created_at`/`updated_at`. CLI: `ares projects add <name> --path <dir>
  [--path <dir>...] [--description ...]`, `list [--json]`, `show <name>`, `remove <name>`; валидация имени
  и путей, понятные ошибки.
- **Задачи**: `$ARES_DATA_DIR/tasks/<id>.json` (атомарно, мьютекс): `id`, `title`, `description`, `source`
  (`manual` | `file` | имя интеграции), `source_ref`, `projects`, `status` (`open`/`in_progress`/`done`),
  `created_at`/`updated_at`, `session_ids`; у сессии — `task_id`. `ares run --task-file <path>` читает текст
  задачи из файла (позиционный `<task>` опционален и добавляется как уточнение), `--project <name>`
  (повторяемый) привязывает проекты, без `--project` проект с путём, равным workspace, привязывается
  автоматически. Приоритет workspace: `--workspace`/`ARES_WORKSPACE` > первая папка первого проекта > cwd.
  При `--session` продолжается задача сессии.
- **Тулы и промпты**: `projects_list`, `project_get`, `task_current` (для субагента — задача корневой
  сессии; мета + привязанные проекты с путями), `task_set_projects` (переназначить/отвязать `[]`,
  валидация проектов; orchestrator/worker/very-smart; reviewer — только чтение). В runtime-блок промптов
  всех ролей добавлены текущая задача, привязанные проекты с путями и инструкция работать в их контексте,
  не менять исходники проектов без необходимости, результат — в workspace. Интеграции источников задач
  source-agnostic (свои тулы через `RegisterTool`); раздел добавлен в `integrations/README.md`.
- `AGENTS.md` (English), `readme.md` (RU+EN), `changelog.md` (RU+EN) обновлены; матрица тулов по
  умолчанию и `--help` дополнены.

### English
- **Russian name**: in Russian the project is called **АРЭС** — «Автономная рекурсивная эволюционирующая
  система»; used in Russian i18n texts (help/welcome/errors/wizard), Russian default role prompts, the
  build provenance line (`АРЭС собран из GitHub-репозитория …`), Russian `readme.md` and `changelog.md`.
  English texts keep ARES (Autonomous Recursive Evolving System).
- **Projects**: registry `$ARES_DATA_DIR/projects.json` (atomic, mutex): `name` (slug), `description`,
  `paths` (1+ existing absolute normalized folders), `vcs` (`git`/`svn`/`unknown` detected from
  `.git`/`.svn`), `created_at`/`updated_at`. CLI: `ares projects add <name> --path <dir> [--path <dir>...]
  [--description ...]`, `list [--json]`, `show <name>`, `remove <name>`; name/path validation with clear errors.
- **Tasks**: `$ARES_DATA_DIR/tasks/<id>.json` (atomic, mutex): `id`, `title`, `description`, `source`
  (`manual` | `file` | integration name), `source_ref`, `projects`, `status` (`open`/`in_progress`/`done`),
  `created_at`/`updated_at`, `session_ids`; sessions carry `task_id`. `ares run --task-file <path>` reads the
  task text from a file (positional `<task>` then optional and appended as clarification), `--project <name>`
  (repeatable) attaches projects, and without `--project` a project whose path equals the workspace is
  attached automatically. Workspace priority: `--workspace`/`ARES_WORKSPACE` > first path of the first
  project > cwd. With `--session` the session's task is continued.
- **Tools and prompts**: `projects_list`, `project_get`, `task_current` (for subagents — the task of the root
  session; task meta + linked projects with paths), `task_set_projects` (reassign/detach with `[]`, validates
  projects; orchestrator/worker/very-smart only, reviewer read-only). The runtime prompt block of all roles
  now includes the current task, attached projects with paths and guidance to work in their context, not to
  modify project sources without need, and to put the result in the workspace. Task-source integrations are
  source-agnostic (own tools via `RegisterTool`); a section was added to `integrations/README.md`.
- `AGENTS.md` (English), `readme.md` (RU+EN), `changelog.md` (RU+EN) updated; default tool matrix and
  `--help` extended.

---

## 2026-12-23 — Раунд 2: AI_API_KEY, провайдеры/Anthropic, setup, workspace, usage, i18n, web_fetch, документация
## 2026-12-23 — Round 2: AI_API_KEY, providers/Anthropic, setup, workspace, usage, i18n, web_fetch, docs

### Русский
- **Замечания ревью**: userinfo из git remote больше не утекает в промпт и `ares version`
  (`security.MaskURL` в `buildinfo.PromptLine` и `versionText`; поля `Info` для `self_push` не тронуты);
  явный `delegate_to: []` означает «никому нельзя» (nil и пустой список различаются); `self_merge` при
  красных проверках/ошибке до мерджа возвращает на исходную ветку (best effort); `buildinfo.Version` по
  умолчанию пустой (fallback `git describe` → `dev`); относительный `ARES_ROLES_FILE` резолвится от корня
  АРЭС; у `git`-команд таймаут 60 с; `knowledge.Store` защищён мьютексом; `integrations/README.md`
  синхронизирован с кодом (дубликаты молча игнорируются); guard `.env*` запрещает все имена, начинающиеся
  с `.env` (включая `.envrc`).
- **Нейтральный ключ**: `DEEPSEEK_API_KEY` переименован в `AI_API_KEY` (код, redact, документация,
  `.env.example`, реальный `.env`); `ARES_API_KEY` сохранён как альтернатива.
- **Работа без ключа и новые дефолты**: ключ опционален — пустой ключ не ошибка, запрос уходит без
  заголовка авторизации (Ollama/локальные endpoint'ы); при 401/403 — подсказка про `AI_API_KEY`.
  `ARES_MODEL` по умолчанию — `deepseek-flash`; у `run` появились `--model`, `--provider` (переопределяют
  primary-роль на запуск) и `--workspace`.
- **Anthropic Messages API**: `ARES_PROVIDER=anthropic` (+ per-role `ARES_<ROLE>_PROVIDER`, `provider` в
  `roles.json`): endpoint `<base>/v1/messages`, заголовки `x-api-key` (только при непустом ключе) и
  `anthropic-version: 2023-06-01`, `system` отдельно, tools `{name, description, input_schema}`, content
  blocks (`text`, `tool_use`, `thinking`), tool results как user-блоки `tool_result`, сохранение
  `thinking`-блоков с signature в истории (`Message.RawContent`), `max_tokens` (`ARES_MAX_TOKENS`, default
  8192), usage (`input_tokens`/`output_tokens` + cache-поля).
- **Reasoning effort**: `ARES_REASONING_EFFORT` и per-role/`roles.json` (`low|medium|high`, валидация,
  пусто = не задан): OpenAI — `reasoning_effort` в теле; Anthropic — `thinking {type:"enabled",
  budget_tokens}` (low 1024 / medium 4096 / high 8192, `max_tokens` поднимается выше бюджета); при
  незаданном значении ничего не отправляется.
- **Мастер подключения и `ares setup`**: пустой `.env` (нет файла, size 0 или нет ни одной пары KEY=VALUE)
  включает интерактивный мастер (язык, провайдер, base URL, модель, ключ, reasoning effort) с записью
  `.env` в корень; неинтерактивный stdin → понятная ошибка с подсказкой `ares setup`. Команда
  `ares setup [--provider] [--base-url] [--model] [--api-key] [--reasoning-effort] [--lang] [--yes]`
  обновляет/создаёт `.env`, сохраняя чужие строки. Дефолты: openai → `deepseek-flash` /
  `https://api.deepseek.com`; anthropic → `claude-sonnet-4-5` / `https://api.anthropic.com`.
- **Workspace**: `--workspace`/`ARES_WORKSPACE`/cwd; новые тулы `workspace_list/read/write` (guard
  лексически и по реальному пути, symlink/junction наружу запрещены, запись запрещена в `.git`, `.env*` и
  фактические dataDir/knowledgeDir, атомарная запись); роли: orchestrator/reviewer — только чтение,
  worker/very-smart — запись; `shell_exec` по умолчанию в workspace, `cwd` — внутри workspace или корня АРЭС.
- **Учёт usage**: записи в `<session>.usage.jsonl` (session_id, role, provider, model, reasoning_effort,
  prompt/completion/reasoning/total tokens, cache-поля, duration_ms, timestamp); тул `usage_stats` (все
  роли) — компактный JSON-агрегат по текущей и всем дочерним сессиям (роли/модели/провайдеры/усилия,
  итог, время начала/конца); headless `run` печатает итоговую сводку.
- **i18n**: пакет `internal/i18n`, `ARES_LANG` (`en` по умолчанию, `ru`; неизвестное → `en`); локализованы
  CLI (help, ошибки, события, сводка, `roles`), мастер `ares setup`, ошибки валидации ролей/конфига,
  дефолтные системные промпты ролей (английские — основные, русские — перевод); пользовательский
  `system_prompt` не переводится; язык выбирается в мастере.
- **`web_fetch`**: HTTP(S) GET через `net/http` (таймаут 20 с, до 10 редиректов, тело до 2 МБ, текст
  усечён до `max_chars`, по умолчанию 20000), валидация схемы, маскирование секретов; доступен всем
  дефолтным ролям и входит в `"*"`.
- **Документация**: добавлены `changelog.md` и `readme.md` (двуязычные), `AGENTS.md` переписан на
  английский; правило поддерживать changelog/readme закреплено в промптах ролей и AGENTS.md.

### English
- **Review fixes**: git remote userinfo no longer leaks into prompts or `ares version` (`security.MaskURL`
  in `buildinfo.PromptLine` and `versionText`; `Info` fields used by `self_push` stay raw); explicit
  `delegate_to: []` means nobody (nil vs empty distinguished); `self_merge` returns to the original branch
  (best effort) when checks fail before merging; `buildinfo.Version` defaults to empty (`git describe` →
  `dev`); relative `ARES_ROLES_FILE` is resolved from the ARES root; git commands have a 60 s timeout;
  `knowledge.Store` is mutex-protected; `integrations/README.md` matches the code (duplicates silently
  ignored); `.env*` guard forbids every name starting with `.env` (including `.envrc`).
- **Neutral key**: `DEEPSEEK_API_KEY` renamed to `AI_API_KEY` (code, redaction, docs, `.env.example`, real
  `.env`); `ARES_API_KEY` kept as an alternative.
- **Keyless operation and new defaults**: an empty key is allowed — requests go without an auth header
  (Ollama/local endpoints); 401/403 errors hint about `AI_API_KEY`. `ARES_MODEL` defaults to
  `deepseek-flash`; `run` gained `--model`, `--provider` (override the primary role for one run) and
  `--workspace`.
- **Anthropic Messages API**: `ARES_PROVIDER=anthropic` (+ per-role `ARES_<ROLE>_PROVIDER`, `provider` in
  `roles.json`): endpoint `<base>/v1/messages`, `x-api-key` (only when key is non-empty) and
  `anthropic-version: 2023-06-01`, separate `system`, tools `{name, description, input_schema}`, content
  blocks (`text`, `tool_use`, `thinking`), tool results as user `tool_result` blocks, thinking blocks with
  signature preserved in history (`Message.RawContent`), `max_tokens` (`ARES_MAX_TOKENS`, default 8192),
  usage (`input_tokens`/`output_tokens` + cache fields).
- **Reasoning effort**: `ARES_REASONING_EFFORT` and per-role/`roles.json` (`low|medium|high`, validated,
  empty = unset): OpenAI — `reasoning_effort` in the body; Anthropic — `thinking {type:"enabled",
  budget_tokens}` (low 1024 / medium 4096 / high 8192, `max_tokens` raised above the budget); nothing is
  sent when unset.
- **Setup wizard and `ares setup`**: an empty `.env` (missing, size 0, or no KEY=VALUE pairs) starts the
  interactive wizard (language, provider, base URL, model, API key, reasoning effort) writing `.env` in the
  root; non-interactive stdin fails with a hint to run `ares setup`. `ares setup [--provider] [--base-url]
  [--model] [--api-key] [--reasoning-effort] [--lang] [--yes]` creates/updates `.env` preserving unrelated
  lines. Defaults: openai → `deepseek-flash` / `https://api.deepseek.com`; anthropic → `claude-sonnet-4-5` /
  `https://api.anthropic.com`.
- **Workspace**: `--workspace`/`ARES_WORKSPACE`/cwd; new tools `workspace_list/read/write` (lexical + real
  path guards, symlink/junction escapes denied, writes forbidden to `.git`, `.env*` and actual
  dataDir/knowledgeDir, atomic writes); roles: orchestrator/reviewer read-only, worker/very-smart can write;
  `shell_exec` runs in the workspace by default, `cwd` allowed inside workspace or ARES root.
- **Usage accounting**: records in `<session>.usage.jsonl` (session_id, role, provider, model,
  reasoning_effort, prompt/completion/reasoning/total tokens, cache fields, duration_ms, timestamp);
  `usage_stats` tool (all roles) returns a compact JSON aggregate over the current and all descendant
  sessions (by role/model/provider/effort, totals, start/end time); headless `run` prints a final summary.
- **i18n**: `internal/i18n` package, `ARES_LANG` (`en` default, `ru`; unknown → `en`); CLI (help, errors,
  events, summary, `roles`), the setup wizard, role/config validation errors and default role system prompts
  are localized (English primary, Russian translation); client `system_prompt` is never translated; the
  wizard asks for the language.
- **`web_fetch`**: HTTP(S) GET via `net/http` (20 s timeout, up to 10 redirects, 2 MB body cap, text capped
  at `max_chars`, default 20000), scheme validation, secret redaction; available to all default roles and
  included in `"*"`.
- **Docs**: added bilingual `changelog.md` and `readme.md`; `AGENTS.md` rewritten in English; the rule to
  keep changelog/readme current is embedded in role prompts and AGENTS.md.

---

## 2026-12-23 — Раунд 1: bootstrap Go-ядра ARES
## 2026-12-23 — Round 1: ARES Go core bootstrap

### Русский
- Чистая Go-история: TypeScript-версия удалена, `go.mod` (`module ares`, Go 1.27), только стандартная
  библиотека, без cgo и внешних зависимостей.
- Ядро: `internal/config` (env + свой `.env`, роли, поиск корня АРЭС), `internal/llm`
  (OpenAI-совместимый `/chat/completions`: tools/tool_calls, content-части, таймаут на весь запрос,
  fallback-id), `internal/storage` (файловые сессии: `<id>.json` + `<id>.jsonl`, атомарная мета, каскад),
  `internal/agent` (цикл LLM↔тулы, события, заголовок сессии; `AgentSystem` с `delegate`, чистым
  контекстом субагентов, отдельными сессиями и лимитами шагов), `internal/cli` (`run`, `--session`,
  `--help`, `--version`; TUI/web — заглушки этапа 2).
- Конфигурируемые роли: `roles.json` (`ARES_ROLES_FILE` → `<root>/roles.json` → `<dataDir>/roles.json`),
  merge с встроенными дефолтами, `replace_defaults`, `primary`, `max_delegation_depth`, `tools` + `"*"`,
  `can_delegate`/`delegate_to`, `max_steps`, `api_key_env`; приоритет env > файл > дефолты > глобальные;
  CLI `ares roles [--json]`.
- Тулы: `knowledge_*` (markdown с front matter, slug/валидация id, поиск), `self_*`
  (list/read/write/checks/commit/reset/log/diff/branch/push/merge) с guard'ами путей (лексически и по
  реальному пути, symlink/junction наружу и на защищённые каталоги, `.git`/`node_modules`/`data`/`.env*`,
  кастомные dataDir/knowledgeDir, атомарная запись), `shell_exec` (PowerShell/sh, таймаут с убийством
  дерева процессов, redact), `integrations_list`; интеграции — Go-пакет `integrations/`
  (`RegisterTool`/`RegisterPrompt`), компилируется в бинарь.
- Безопасность: redact ключей (`AI_API_KEY`/`ARES_API_KEY`/`ARES_*_API_KEY`) в событиях, сообщениях,
  заголовках, результатах тулов; маскирование userinfo URL.
- Самообновление: ветки эволюции (`self_branch`), пуш (`self_push`: distribution/origin/owner/repo/
  git URL/`file://`/локальный путь, без force, `GIT_TERMINAL_PROMPT=0`, маскирование userinfo) и
  `self_merge` (проверки `go build/vet/test` на ветке, `--no-ff`, abort при конфликте, опциональный
  `push_target`); происхождение сборки `internal/buildinfo` (`-ldflags -X`, fallback на git remote/env),
  `scripts/build.ps1`; `self_merge`/ветки доступны orchestrator/worker/very-smart, не reviewer.
- Тесты (`go test ./...`, без сети) на всё ядро: config, storage, knowledge, llm, self/workspace/shell
  тулы, guard'ы, redact, git-обёртки, buildinfo, роли, setup, оркестрация, CLI.

### English
- Clean Go history: the TypeScript version was removed; `go.mod` (`module ares`, Go 1.27), standard
  library only, no cgo, no third-party dependencies.
- Core: `internal/config` (env + own `.env`, roles, ARES root lookup), `internal/llm` (OpenAI-compatible
  `/chat/completions`: tools/tool_calls, content parts, whole-request timeout, fallback ids),
  `internal/storage` (file sessions: `<id>.json` + `<id>.jsonl`, atomic metadata, cascade),
  `internal/agent` (LLM↔tools loop, events, session titles; `AgentSystem` with `delegate`, clean subagent
  context, separate sessions and step limits), `internal/cli` (`run`, `--session`, `--help`, `--version`;
  TUI/web are stage 2 stubs).
- Configurable roles: `roles.json` (`ARES_ROLES_FILE` → `<root>/roles.json` → `<dataDir>/roles.json`),
  merge with built-in defaults, `replace_defaults`, `primary`, `max_delegation_depth`, `tools` + `"*"`,
  `can_delegate`/`delegate_to`, `max_steps`, `api_key_env`; priority env > file > defaults > global;
  CLI `ares roles [--json]`.
- Tools: `knowledge_*` (markdown with front matter, slug/id validation, search), `self_*`
  (list/read/write/checks/commit/reset/log/diff/branch/push/merge) with path guards (lexical + real path,
  symlink/junction escapes and protected-dir junctions, `.git`/`node_modules`/`data`/`.env*`, custom
  dataDir/knowledgeDir, atomic writes), `shell_exec` (PowerShell/sh, timeout killing the process tree,
  redaction), `integrations_list`; integrations are the Go package `integrations/`
  (`RegisterTool`/`RegisterPrompt`) compiled into the binary.
- Security: key redaction (`AI_API_KEY`/`ARES_API_KEY`/`ARES_*_API_KEY`) in events, messages, titles and
  tool results; URL userinfo masking.
- Self-update: evolution branches (`self_branch`), push (`self_push`: distribution/origin/owner/repo/git
  URL/`file://`/local path, no force, `GIT_TERMINAL_PROMPT=0`, userinfo masking) and `self_merge` (runs
  `go build/vet/test` on the branch, `--no-ff`, abort on conflict, optional `push_target`); build
  provenance `internal/buildinfo` (`-ldflags -X`, fallback to git remote/env), `scripts/build.ps1`;
  `self_merge`/branches are available to orchestrator/worker/very-smart, not reviewer.
- Tests (`go test ./...`, offline) cover the whole core: config, storage, knowledge, llm, self/workspace/
  shell tools, guards, redaction, git wrappers, buildinfo, roles, setup, orchestration, CLI.
