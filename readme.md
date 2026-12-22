# АРЭС

> **АРЭС** — Автономная рекурсивная эволюционирующая система (по-английски ARES — Autonomous Recursive Evolving System). Русская версия — ниже, английская — следом.

---

## АРЭС (Русский)

АРЭС (Autonomous Recursive Evolving System) — саморазвивающийся агентский помощник для рабочих задач:
почта, трекеры задач (Redmine и др.), анализ исходников (Git/SVN), работа с файлами задания вне
репозитория АРЭС, переносимое хранилище знаний, интеграции, которые агент пишет сам, и полный автопилот
самообновления (ветка эволюции → проверки → коммит → push → merge). Написан на Go без внешних зависимостей.

### Возможности
- **Роли и оркестрация**: `orchestrator` планирует и делегирует через `delegate`, `worker` и
  `worker-very-smart` правят код/файлы и запускают проверки, `reviewer` проверяет и принимает работу.
  У субагентов чистый контекст, своя сессия, своя модель/провайдер и свой лимит шагов.
- **Настраиваемые роли**: `roles.json` (пример — `roles.example.json`) переопределяет тулы, промпты,
  модели, провайдеров, reasoning effort, `can_delegate`/`delegate_to`, `max_delegation_depth`,
  `max_steps`, `primary`; поддерживаются новые роли и `replace_defaults`.
- **Провайдеры LLM**: OpenAI-совместимый API (`openai`: DeepSeek, OpenAI, Ollama, другой URL) и
  Anthropic Messages API (`anthropic`). Ключ опционален: без ключа запросы идут без заголовка
  авторизации (удобно для Ollama и локальных endpoint'ов). Выбор модели — `ARES_MODEL` (default
  `deepseek-flash`), per-role env, `roles.json`, флаги `run --model/--provider`. Reasoning effort:
  `low|medium|high` (`ARES_REASONING_EFFORT` / per-role): для OpenAI — поле `reasoning_effort`, для
  Anthropic — `thinking {type:"enabled", budget_tokens}`.
- **Мастер подключения**: если `.env` отсутствует/пуст, АРЭС в терминале спрашивает язык, провайдера,
  base URL, модель, ключ (можно пропустить) и reasoning effort и пишет `.env` в корень. В
  неинтерактивном режиме — ошибка с подсказкой `ares setup`. Команда `ares setup` работает интерактивно
  или флагами (`--provider`, `--base-url`, `--model`, `--api-key`, `--reasoning-effort`, `--lang`, `--yes`),
  сохраняя чужие строки существующего `.env`. Очистка ключа: `--api-key ""` (или `-` в мастере; Enter —
  оставить текущий) очищает и `AI_API_KEY`, и алиас `ARES_API_KEY`. Credentials в URL маскируются
  в выводе (`ares roles`, сводка setup, ошибки `web_fetch`/LLM); в `.env` и запросах URL остаётся сырым.
- **Workspace**: `ares run "<задача>" --workspace <dir>` (или `ARES_WORKSPACE`; по умолчанию cwd) —
  рабочая папка задания, отдельная от репозитория АРЭС. Тулы `workspace_list/read/write` и `shell_exec`
  по умолчанию работают в ней; выход за пределы/через symlink/junction запрещён; запись в `.git`,
  `.env*` и каталоги данных запрещена.
- **Проекты и задачи**: реестр проектов (`ares projects add <имя> --path <dir> [--path <dir>...]
  [--description ...]`, `list [--json]`, `show`, `remove`; `$ARES_DATA_DIR/projects.json`), задачи
  (`$ARES_DATA_DIR/tasks/<id>.json`, `source` = `manual`/`file`/интеграция, `source_ref`,
  привязанные проекты, статус, связанные сессии). `ares run --task-file <path>` читает текст задачи из
  файла, `--project <имя>` (можно повторять) привязывает проекты, без `--project` проект с путём,
  равным workspace, привязывается автоматически; приоритет workspace: `--workspace`/`ARES_WORKSPACE` >
  первая папка первого проекта > cwd. Задача и её проекты (с путями) попадают в промпт всех ролей; тулы
  `projects_list`, `project_get`, `task_current`, `task_set_projects` (переназначить/отвязать проекты;
  reviewer — только чтение).
- **Хранилище знаний**: markdown-заметки с front matter в `ARES_KNOWLEDGE_DIR` (переносятся копированием
  каталога), тулы `knowledge_write/read/search/list`.
- **Самообновление**: `self_list/read/write/checks/commit/reset/log/diff`, ветки эволюции
  `self_branch` (create/switch только у worker/very-smart), `self_push` (distribution/origin/owner/repo/
  URL/локальный путь) и `self_merge` (проверки на ветке, `--no-ff`, abort при конфликте, опциональный
  push). Прямые коммиты в main для эволюции запрещены; push/merge — только после приёмки reviewer и
  по явной просьбе пользователя.
- **Происхождение сборки и форки**: `buildinfo` (Repository/Upstream/Version/Commit через `-ldflags -X`,
  fallback на git remotes и env), `scripts/build.ps1`, `self_push({target:"distribution"})` пушит в
  исходный дистрибутив или указанный пользователем форк.
- **Учёт usage**: каждый вызов LLM пишется в `<session>.usage.jsonl`; тул `usage_stats` агрегирует
  токены/время/модели/провайдеров/усилия по сессии и субагентам; headless `run` печатает итоговую сводку.
- **Инструменты**: `self_*`, `workspace_*`, `knowledge_*`, `shell_exec`, `web_fetch` (HTTP(S) GET, 20 с,
  10 редиректов, до 2 МБ, усечение по `max_chars`), `usage_stats`, `integrations_list`, `delegate`.
- **Интеграции**: новый `.go` файл в `integrations/` с `func init() { RegisterTool(...) }` и/или
  `RegisterPrompt(...)`; компилируется в бинарь, контракт — `integrations/README.md`.
- **i18n**: `ARES_LANG` (`en` по умолчанию, `ru`); локализованы CLI, мастер, события headless, ошибки
  валидации конфигурации/ролей и дефолтные системные промпты ролей (английские — основные, русские —
  перевод). Пользовательский `system_prompt` не переводится.

### Требования
- Go 1.27 (на текущей машине — `C:\Program Files\Go\bin`, может отсутствовать в PATH).
  В будущем (этап 2) АРЭС сможет сам предложить скачать/настроить Go (`setup-go`) — сейчас Go нужно
  установить вручную.
- Windows PowerShell (основная платформа) или другая ОС с Go; git для самообновления.
- Сеть нужна только для реальных LLM-запросов и `web_fetch`; тесты работают без сети.

### Сборка и запуск
```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./...                                  # собрать все пакеты
go vet ./... ; go test ./...                    # проверки
go run ./cmd/ares setup                         # мастер подключения LLM (.env)
go run ./cmd/ares run "Проверь статус проекта"  # headless-прогон
go run ./cmd/ares roles                         # роли: источник, модели, тулы, делегирование
go run ./cmd/ares version                       # версия/коммит/Repository/Upstream
go run ./cmd/ares --help

powershell -File scripts/build.ps1              # → bin\ares.exe с версией/происхождением
```
Флаги `run`: `--session <id>`, `--workspace <dir>`, `--model <m>`, `--provider openai|anthropic`,
`--task-file <path>`, `--project <name>` (повторяемый). Проекты: `ares projects add|list|show|remove`.
TUI и веб-интерфейс (`ares web`, интерактивный запуск по умолчанию) — следующий этап (сейчас заглушки).

### Конфигурация (`.env` и окружение)
См. `.env.example`. Ключевые переменные: `AI_API_KEY` (или `ARES_API_KEY`; необязателен),
`ARES_PROVIDER` (`openai`|`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`,
`ARES_MAX_TOKENS` (8192), `ARES_REASONING_EFFORT` (`low|medium|high`), `ARES_LANG` (`en`|`ru`),
`ARES_<ROLE>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT`,
`ARES_DATA_DIR` (`./data`), `ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_WORKSPACE`,
`ARES_MAX_STEPS` (25), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`, `ARES_PORT`,
`ARES_HOST`. `.env` из корня АРЭС загружается, не перетирая уже заданные переменные окружения.

### Роли (`roles.json`)
Ищется `ARES_ROLES_FILE` (обязан существовать; относительный путь — от корня АРЭС), затем
`<корень>/roles.json`, затем `<ARES_DATA_DIR>/roles.json`. Без файла — встроенные роли. Поля роли:
`description`, `provider`, `model`, `base_url`, `api_key_env`, `reasoning_effort`, `system_prompt`,
`tools` (список имён или `"*"`), `can_delegate`, `delegate_to` (`[]` = никому), `max_steps`;
верхний уровень: `primary`, `max_delegation_depth` (default 1), `replace_defaults`. Роли из файла
мерджатся со встроенными; новая роль требует `system_prompt` и `tools`. Пример — `roles.example.json`.

### Самообновление и форки
Эволюция идёт через ветку: `self_branch(create)` → правки (`self_write`) → `self_checks`
(`go build/vet/test`) → `self_commit` → приёмка reviewer → `self_push({target, branch})` →
`self_merge({branch, push_target})` (мердж в main/master через `--no-ff` и push). `target`:
`distribution` (откуда собран АРЭС), `origin`, `owner/repo`, git URL, `file://` или локальный путь.
Сборка с происхождением: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); без ldflags
Repository/Upstream/Version/Commit выводятся из git и `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`.

### Документация и тесты
- `AGENTS.md` — правила для агентов (на английском).
- `changelog.md` — история изменений (RU + EN), `readme.md` — этот файл (RU + EN).
- Тесты: `go test ./...` (без сети: httptest, временные каталоги, локальные git/go).

---

## ARES (English)

ARES (Autonomous Recursive Evolving System) — in Russian: **АРЭС** (Автономная рекурсивная
эволюционирующая система) — is a self-evolving agent assistant for work tasks: email,
issue trackers (Redmine etc.), source analysis (Git/SVN), editing task files outside the ARES repository,
a portable knowledge store, agent-written integrations, and full self-update autopilot (evolution branch →
checks → commit → push → merge). Written in Go with the standard library only.

### Features
- **Roles and orchestration**: `orchestrator` plans and delegates via `delegate`; `worker` and
  `worker-very-smart` edit code/files and run checks; `reviewer` reviews and accepts work. Subagents get
  a clean context, their own session, model/provider and step limit.
- **Configurable roles**: `roles.json` (example — `roles.example.json`) overrides tools, prompts, models,
  providers, reasoning effort, `can_delegate`/`delegate_to`, `max_delegation_depth`, `max_steps`,
  `primary`; supports new roles and `replace_defaults`.
- **LLM providers**: OpenAI-compatible API (`openai`: DeepSeek, OpenAI, Ollama, any URL) and Anthropic
  Messages API (`anthropic`). The API key is optional: without it requests go with no auth header (Ollama
  and local endpoints). Model selection: `ARES_MODEL` (default `deepseek-flash`), per-role env,
  `roles.json`, `run --model/--provider`. Reasoning effort `low|medium|high` (`ARES_REASONING_EFFORT` /
  per-role): OpenAI `reasoning_effort`, Anthropic `thinking {type:"enabled", budget_tokens}`.
- **Setup wizard**: when `.env` is missing/empty, ARES in a terminal asks for language, provider, base URL,
  model, API key (may be skipped) and reasoning effort and writes `.env` in the ARES root. Non-interactive
  mode fails with a hint to run `ares setup`. `ares setup` works interactively or with flags (`--provider`,
  `--base-url`, `--model`, `--api-key`, `--reasoning-effort`, `--lang`, `--yes`) and keeps unrelated
  existing `.env` lines. Key clearing: `--api-key ""` (or `-` in the wizard; Enter keeps the current key)
  clears both `AI_API_KEY` and the `ARES_API_KEY` alias. URL credentials are masked in output (`ares roles`,
  setup summary, `web_fetch`/LLM errors); the URL stays raw in `.env` and requests.
- **Workspace**: `ares run "<task>" --workspace <dir>` (or `ARES_WORKSPACE`; default cwd) is the task
  folder, separate from the ARES repository. `workspace_list/read/write` and `shell_exec` operate there by
  default; escapes and symlink/junction escapes are denied; writes to `.git`, `.env*` and data dirs are
  forbidden.
- **Projects and tasks**: project registry (`ares projects add <name> --path <dir> [--path <dir>...]
  [--description ...]`, `list [--json]`, `show`, `remove`; `$ARES_DATA_DIR/projects.json`) and tasks
  (`$ARES_DATA_DIR/tasks/<id>.json`: `source` = `manual`/`file`/integration, `source_ref`, linked projects,
  status, linked sessions). `ares run --task-file <path>` reads the task text from a file; `--project <name>`
  (repeatable) attaches projects; without `--project`, a project whose path equals the workspace is attached
  automatically. Workspace priority: `--workspace`/`ARES_WORKSPACE` > first path of the first project > cwd.
  The task and its projects (with paths) are injected into every role's prompt; tools `projects_list`,
  `project_get`, `task_current`, `task_set_projects` (reassign/detach projects; reviewer is read-only).
- **Knowledge store**: markdown notes with front matter in `ARES_KNOWLEDGE_DIR` (portable by copying the
  directory), tools `knowledge_write/read/search/list`.
- **Self-update**: `self_list/read/write/checks/commit/reset/log/diff`, evolution branches `self_branch`
  (create/switch only for workers), `self_push` (distribution/origin/owner/repo/URL/local path) and
  `self_merge` (checks on the branch, `--no-ff`, abort on conflict, optional push). Direct commits to main
  for evolution are forbidden; push/merge only after reviewer acceptance and on explicit user request.
- **Build provenance and forks**: `buildinfo` (Repository/Upstream/Version/Commit via `-ldflags -X`,
  fallback to git remotes and env), `scripts/build.ps1`, `self_push({target:"distribution"})` pushes to the
  original distribution or a user-specified fork.
- **Usage accounting**: every LLM call is recorded in `<session>.usage.jsonl`; `usage_stats` aggregates
  tokens/time/models/providers/effort over the session and all subagents; headless `run` prints a summary.
- **Tools**: `self_*`, `workspace_*`, `knowledge_*`, `shell_exec`, `web_fetch` (HTTP(S) GET, 20 s, 10
  redirects, up to 2 MB, truncated to `max_chars`), `usage_stats`, `integrations_list`, `delegate`.
- **Integrations**: a new `.go` file in `integrations/` with `func init() { RegisterTool(...) }` and/or
  `RegisterPrompt(...)`; compiled into the binary, contract in `integrations/README.md`.
- **i18n**: `ARES_LANG` (`en` default, `ru`); CLI, wizard, headless events, config/role validation errors
  and default role system prompts are localized (English primary, Russian translation). Client-provided
  `system_prompt` is never translated.

### Requirements
- Go 1.27 (on this machine: `C:\Program Files\Go\bin`, may be missing from PATH). Stage 2 will add
  `setup-go` so ARES can offer to download/configure Go itself; for now install Go manually.
- Windows PowerShell (primary platform) or any OS with Go; git for self-update.
- Network is needed only for real LLM calls and `web_fetch`; tests run offline.

### Build and run
```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./...                                  # build all packages
go vet ./... ; go test ./...                    # checks
go run ./cmd/ares setup                         # LLM connection wizard (.env)
go run ./cmd/ares run "Check project status"    # headless run
go run ./cmd/ares roles                         # roles: source, models, tools, delegation
go run ./cmd/ares version                       # version/commit/Repository/Upstream
go run ./cmd/ares --help

powershell -File scripts/build.ps1              # → bin\ares.exe with version/provenance
```
`run` flags: `--session <id>`, `--workspace <dir>`, `--model <m>`, `--provider openai|anthropic`,
`--task-file <path>`, `--project <name>` (repeatable). Projects: `ares projects add|list|show|remove`.
TUI and the web interface (`ares web`, default interactive start) are the next stage (stubs for now).

### Configuration (`.env` and environment)
See `.env.example`. Key variables: `AI_API_KEY` (or `ARES_API_KEY`; optional), `ARES_PROVIDER`
(`openai`|`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192),
`ARES_REASONING_EFFORT` (`low|medium|high`), `ARES_LANG` (`en`|`ru`),
`ARES_<ROLE>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT`, `ARES_DATA_DIR` (`./data`),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_WORKSPACE`, `ARES_MAX_STEPS` (25),
`ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`, `ARES_PORT`, `ARES_HOST`. The `.env` in the
ARES root is loaded without overriding existing process env.

### Roles (`roles.json`)
Lookup: `ARES_ROLES_FILE` (must exist; relative paths from the ARES root) → `<root>/roles.json` →
`<ARES_DATA_DIR>/roles.json`; no file → built-in defaults. Role fields: `description`, `provider`, `model`,
`base_url`, `api_key_env`, `reasoning_effort`, `system_prompt`, `tools` (list of names or `"*"`),
`can_delegate`, `delegate_to` (`[]` = nobody), `max_steps`; top level: `primary`, `max_delegation_depth`
(default 1), `replace_defaults`. File roles merge with built-ins; a new role requires `system_prompt` and
`tools`. Example — `roles.example.json`.

### Self-update and forks
Evolution goes through a branch: `self_branch(create)` → edits (`self_write`) → `self_checks`
(`go build/vet/test`) → `self_commit` → reviewer acceptance → `self_push({target, branch})` →
`self_merge({branch, push_target})` (merge into main/master with `--no-ff` and push). `target`:
`distribution` (where ARES was built from), `origin`, `owner/repo`, git URL, `file://` or local path.
Provenance build: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); without ldflags
Repository/Upstream/Version/Commit are derived from git and `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`.

### Documentation and tests
- `AGENTS.md` — agent rules (English).
- `changelog.md` — change history (RU + EN), `readme.md` — this file (RU + EN).
- Tests: `go test ./...` (offline: httptest, temp dirs, local git/go).
