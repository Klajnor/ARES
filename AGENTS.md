# AGENTS.md

## Проект
ARES (Autonomous Recursive Evolving System) — саморазвивающийся агентский помощник для работы:
почта, трекеры задач (Redmine и др.), анализ исходников (Git/SVN), TUI/веб-чат (этап 2),
переносимое хранилище знаний, самообновление (полный автопилот: агент правит свой код, проверяет,
коммитит, пушит и мерджит эволюционную ветку). LLM — DeepSeek (OpenAI-совместимый `/chat/completions`,
tools/tool_calls). Интеграции агент пишет сам.

## Стек
- Go 1.27, только стандартная библиотека, без cgo и внешних зависимостей (`go.mod`: `module ares`).
- На этой машине Go в `C:\Program Files\Go\bin` (не всегда в PATH): в PowerShell
  `$env:Path = "C:\Program Files\Go\bin;$env:Path"`.
- Команды: `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt -w .`.
  Один тест: `go test ./internal/... -run TestName`.
  Запуск: `go run ./cmd/ares run "<задача>" [--session <id>]`, `--help`, `version` (`--version`).
  Сборка с версией/происхождением: `powershell -File scripts/build.ps1` → `bin/ares.exe`.
- Без ldflags `go build ./...` работает: buildinfo выводит Repository/Upstream/Version/Commit из git
  (remote `origin`/`upstream`, `git describe`, `git rev-parse --short HEAD`) и env.

## Границы каталогов
- `cmd/ares/main.go` — точка входа; импортирует `_ "ares/integrations"` (все файлы интеграций
  компилируются в бинарь).
- `internal/cli/` — CLI: `run`, `web` (заглушка, этап 2), `version`, `--help`.
- `internal/config/` — env + `.env` (свой парсер, существующие env не перетираются), роли,
  поиск корня ARES. Корень = вверх от cwd до `go.mod` с `module ares`; если не найден — вверх от
  каталога исполняемого файла (бинарь в `bin/`); иначе cwd (бинарь вне репозитория).
- `internal/llm/` — клиент `/chat/completions`: tools/tool_calls, content строкой или частями,
  таймаут на весь запрос включая чтение тела, инъекция BaseURL/HTTPClient/Model/APIKey (httptest),
  уникальные fallback-id для tool_calls без id.
- `internal/storage/` — файловое хранилище без SQLite: `$ARES_DATA_DIR/sessions/<id>.json` (мета,
  атомарно tmp+rename) и `<id>.jsonl` (append O_APPEND, сканер 16 МБ, битые/оборванные строки
  пропускаются). Каскадное удаление дочерних сессий по `parent_session_id`.
- `internal/roles/` — конфигурируемые роли: встроенные дефолты (тулы, промпты, делегирование),
  загрузка/слияние `roles.json`, валидация, выбор тулов роли и сборка системного промпта.
- `internal/agent/` — `roles.go` (имена/константы ролей), `loop.go` (цикл LLM↔тулы, события,
  `MakeSessionTitle`), `system.go` (`AgentSystem`, `delegate`, сессии субагентов).
- `internal/tools/` — `registry.go` (`Tool`, `ToolContext`, `ToolRegistry`, panic/ошибка тула →
  `Error: ...`), `builtin/` — knowledge, self, shell.
- `internal/knowledge/` — markdown-заметки `<knowledgeDir>/<id>.md` с front matter
  (title/tags/created/updated); id — slug `[a-z0-9_-]`, явный id валидируется без переслагивания;
  запись атомарная; поиск регистронезависимый (все слова запроса).
- `internal/selfupdate/` — git-обёртки (status/diff/log/commit/reset, ветки, push) и запуск
  процессов без shell с таймаутом и убийством дерева процессов.
- `internal/buildinfo/` — происхождение сборки (см. ниже).
- `internal/security/` — маскирование секретов (`DEEPSEEK_API_KEY`, `ARES_API_KEY`,
  `ARES_*_API_KEY`, длина ≥ 4) в результатах тулов, событиях, тексте/аргументах ассистента,
  заголовках, сообщениях, промптах субагентов, ошибках; `MaskURL` маскирует userinfo в URL.
- `internal/fsutil/` — атомарная запись, random hex, усечение текста.
- `integrations/` — Go-пакет интеграций: `registry.go` (`RegisterTool`, `RegisterPrompt`,
  `Tools`, `Prompts`, `ListTool`) и `README.md`. Новая интеграция = новый `.go` файл в этом каталоге.
- TUI/веб, `doctor`, `setup-go`, тул `go_sdk` — этап 2 (сейчас только заглушка `ares web`).

## Хранилище знаний
Заметки в `$ARES_KNOWLEDGE_DIR` (default `$ARES_DATA_DIR/knowledge`) — обычные `.md` с front matter,
переносятся между машинами копированием каталога. Меняются только через `knowledge_*`-тулы.

## Роли и оркестрация
Роли: встроенные дефолты — `orchestrator`, `worker`, `reviewer`, `worker-very-smart`; набор, тулы,
промпты, модели и делегирование настраиваются `roles.json` (см. ниже). **Дефолтная** матрица тулов
(переопределяется конфигом; интеграционные тулы доступны всем ролям, имя `delegate` зарезервировано):
- `orchestrator`: self_list/read/log/diff/checks/branch, self_push, self_merge, knowledge_read/search/list/write,
  integrations_list, shell_exec (только чтение), `delegate`. НЕТ self_write/self_commit/self_reset.
  self_branch у orchestrator только `current`/`list`.
- `worker` и `worker-very-smart`: всё из чтения + self_write/commit/reset, self_branch (все действия),
  self_push, self_merge, knowledge_*, shell_exec, integrations_list. БЕЗ delegate (по умолчанию).
- `reviewer`: чтение, self_checks, self_branch (только current/list), shell_exec, knowledge_read/search/list,
  integrations_list. БЕЗ записи, self_push, self_merge, delegate.
- `delegate({agent, description, prompt})`: доступен роли с `can_delegate: true` только на глубине
  `depth < max_delegation_depth` (default 1 — делегирует только корневая роль; 2+ — вложенность
  разрешена) и только в роли из `delegate_to` (enum параметра `agent` динамический). Субагент получает
  только свой системный промпт + prompt (чистый контекст), свой лимит шагов роли (`max_steps`,
  default `ARES_MAX_STEPS`), свою модель/baseUrl/ключ по роли, отдельную сессию с `role` и
  `parent_session_id`; ошибка субагента возвращается текстом `Error: ...` и не роняет родителя.
- Сценарий: план → worker → reviewer → до 2 раундов доработки worker → эскалация на worker-very-smart
  (до 2 раундов) → иначе возврат пользователю с точным файлом/строкой, блокирующим замечанием и причиной.
- Лимиты раундов и эскалация — только правила в системном промпте (LLM-driven).
  Жёстко в коде: guard'ы путей и запреты записи в защищённые каталоги (не отключаются конфигом),
  проверка `delegate_to`/глубины/наличия роли, `self_branch` create/switch только не-orchestrator/
  не-reviewer, `self_checks` перед merge, `max_steps` роли.
- События цикла с полем `role`: `assistant_text`, `tool_start`, `tool_result`,
  `subagent_start`/`subagent_end`, `done`, `error`; callback `OnEvent`. Headless `run` печатает `[роль]`.

### Настраиваемые роли (roles.json)
- Поиск файла: `ARES_ROLES_FILE` (если задан — обязан существовать, иначе ошибка) → `<корень>/roles.json`
  → `$ARES_DATA_DIR/roles.json`. Файла нет → встроенные дефолты. `roles.json` в `.gitignore` (личное,
  не в upstream); пример — `roles.example.json`. `roles` в корне можно загрузить локально.
- Схема: `primary` (default `orchestrator`; роль для `ares run`/чата, `--session` проверяет роль == primary),
  `max_delegation_depth` (default 1), `replace_defaults` (default false), `roles.<имя>`:
  `description`, `model`, `base_url`, `api_key_env`, `system_prompt`, `tools`, `can_delegate` (default false),
  `delegate_to`, `max_steps` (default `ARES_MAX_STEPS`).
- Слияние: по умолчанию роли файла мерджатся со встроенными по имени (переопределяются только указанные
  поля); новая роль обязана иметь `system_prompt` и `tools`; `replace_defaults: true` — только роли из
  файла, `primary` обязателен.
- `tools`: список имён тулов (валидируется после сборки списка тулов, включая интеграционные; неизвестное
  имя → ошибка загрузки); `"*"` — все зарегистрированные тулы кроме `delegate`; `delegate` в `tools` не
  указывается (управляется `can_delegate`). Интеграционные (не встроенные) тулы по-прежнему доступны
  всем ролям, кроме `delegate`.
- `delegate_to`: по умолчанию все остальные роли (у встроенного orchestrator — `worker`, `reviewer`,
  `worker-very-smart`); валидируется, что цели существуют.
- Модели/endpoint/ключ: приоритет env-переопределения роли (`ARES_<UPPER_NAME>_MODEL`/`_BASE_URL`/`_API_KEY`,
  для `worker-very-smart` также legacy `ARES_VERY_SMART_*`; кастомная роль `code-reviewer` → `CODE_REVIEWER`)
  > `roles.json` > встроенные дефолты > глобальные `ARES_MODEL`/`ARES_BASE_URL`/`DEEPSEEK_API_KEY`/`ARES_API_KEY`.
  Ключ: env из `api_key_env` → `ARES_<ROLE>_API_KEY` → глобальный; ключи в файл не пишутся.
- Промпты: пользовательский `system_prompt` используется как есть + краткий runtime-блок (корень, знания,
  происхождение сборки/форк, список ролей, делегирование, правила самообновления); встроенные дефолтные
  промпты адаптированы под ARES; промпты интеграций добавляются в обоих случаях.
- `ares roles [--json]` — источник конфига, primary, роли, модели/endpoint (без ключей), тулы,
  can_delegate/delegate_to, max_steps; ошибки валидации → понятный текст и ненулевой exit.

## Самообновление, ветки эволюции, push и merge
1. Код ARES правят только worker / worker-very-smart: `self_branch` → `self_write` → `self_checks`
   → `self_commit`. Зелёные проверки → коммит; красные → исправить или `self_reset`.
2. Эволюция — только через ветку эволюции (`self_branch create`, по умолчанию
   `evolution/<timestamp>-<hex>`). Прямые коммиты в `main`/`master` для эволюции запрещены.
3. Без явной приёмки reviewer задача не выполнена; reviewer файлы не меняет.
4. Финализация после явной приёмки reviewer и зелёных проверок, только по явной просьбе/согласию
   пользователя: `self_push({target, branch: <ветка эволюции>})` → `self_merge({branch, push_target: <target>})`.
   `self_merge` сам запускает `go build/vet/test` на ветке `branch`, переключается на `into`
   (по умолчанию `main`, иначе `master`), делает `git merge --no-ff`, при конфликте `git merge --abort`;
   с `push_target` после мерджа пушит целевую ветку. Ошибка push после мерджа сообщает, что мердж
   выполнен локально (не откатывается молча).
5. `self_push({target, branch?})`: `target` = `distribution` (репозиторий, из которого собран ARES:
   buildinfo.Repository / `ARES_GITHUB_REPO` → fallback origin), `origin`, `owner/repo` (GitHub),
   полный git URL, `file://` или существующий локальный путь (bare-репо для тестов). Требует чистого
   дерева, без force, `GIT_TERMINAL_PROMPT=0`, таймаут; userinfo в URL маскируется в выводе.
6. Запрещено писать в `.env*`, `.git`, `node_modules`, `data/` первым сегментом, а также в фактические
   `dataDir`/`knowledgeDir` из конфига (читать можно). data/ меняется только через knowledge-тулы.
   Guard путей: только внутри корня ARES — лексически и по реальному пути (`EvalSymlinks` ближайшего
   существующего предка; сравнение без учёта регистра на Windows); symlink/junction наружу запрещён
   для self_read/self_list/self_write и `shell_exec` cwd; junction внутри корня на защищённый каталог
   не обходит запрет (проверка по реальному пути относительно реального корня); запись в
   существующий symlink запрещена; `self_write` атомарен (tmp+rename, создаёт каталоги).
7. `self_checks`: `go build ./...` + `go vet ./...` + `go test ./...` в корне (ищет `go` в PATH,
   `GOROOT`, `C:\Program Files\Go\bin\go.exe`), таймаут 5 мин, вывод усечён ~12 КБ; без Go — ошибка-подсказка.
8. `shell_exec({command, cwd?, timeout_ms?})`: Windows — `powershell -NoProfile -NonInteractive -Command`
   с UTF-8 output encoding, иначе `sh -c`; cwd через тот же guard; таймаут с убийством дерева процессов;
   вывод усечён и замаскирован.

## Происхождение сборки (buildinfo) и форки
- `internal/buildinfo`: переменные `Repository` (GitHub `owner/repo`, откуда собран бинарь),
  `Upstream` (исходный дистрибутив форка), `Version`, `Commit`; задаются на сборке:
  `-ldflags "-X ares/internal/buildinfo.Repository=owner/repo ..."` (см. `scripts/build.ps1`).
- Fallback без ldflags: `Repository` — `ARES_GITHUB_REPO` → buildinfo → git remote `origin`
  (нормализация `git@github.com:o/r.git`, `https://github.com/o/r(.git)`, `ssh://...` → `o/r`);
  `Upstream` — `ARES_UPSTREAM_REPO` → buildinfo → remote `upstream`; версия — buildinfo → `git describe` → `dev`;
  коммит — buildinfo → `git rev-parse --short HEAD`. Env переопределяет buildinfo.
- `buildinfo.Resolve(ctx, rootDir)` → `Distribution` (Repository → origin), `OriginURL`, `UpstreamURL`,
  `Branch`; строка о происхождении добавляется в системный промпт всех ролей («ARES собран из
  GitHub-репозитория …; origin: …; upstream: …»), чтобы агент осознавал форк и цель пуша.
- `ares version` / `ares --version` печатает Version, Commit, Repository, Upstream.
- `scripts/build.ps1` собирает `bin/ares.exe` с `-s -w` и `-X` для buildinfo; не-GitHub remote →
  Repository пустой, сборка не падает.

## Интеграции
Новый файл `integrations/<name>.go` (package `integrations`) с `func init() { RegisterTool(...) }`
и/или `RegisterPrompt(...)`; без правок ядра, только stdlib. Контракт и пример — `integrations/README.md`.
`self_checks` собирает бинарь с новым файлом; тул `integrations_list` показывает зарегистрированные
интеграционные тулы и число промптов. Имя `delegate` зарезервировано; дубликаты имён игнорируются.

## Окружение (см. `.env.example`)
`DEEPSEEK_API_KEY` (или `ARES_API_KEY`), `ARES_MODEL` (`deepseek-chat`, orchestrator),
`ARES_BASE_URL` (`https://api.deepseek.com`), `ARES_WORKER_MODEL` / `ARES_REVIEWER_MODEL` /
`ARES_VERY_SMART_MODEL` (fallback на `ARES_MODEL`), `ARES_<ORCHESTRATOR|WORKER|REVIEWER|VERY_SMART>_BASE_URL`
/ `_API_KEY` (fallback на глобальные), `ARES_DATA_DIR` (`./data` от корня ARES),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_MAX_STEPS` (25), `ARES_PORT` (5887),
`ARES_HOST` (127.0.0.1), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`.
`.env` из корня ARES загружается без перетирания существующих env; `.env` в git не попадает.

## Тесты
`*_test.go` на `testing`, без сети (httptest/временные каталоги, git и go — локально): config/.env,
LLM-клиент (tool_calls, ошибки, таймаут с зависшим телом, fallback id), storage (сессии/сообщения/
каскад/битые строки/большие строки), knowledge, guard путей self (регистр, `..`, абсолютные пути,
symlink/junction наружу и внутрь на защищённые каталоги, кастомные dataDir/knowledgeDir), shell_exec,
redact/MaskURL, selfupdate (git-обёртки, ветки, push в bare/file://), self_checks/self_merge на
маленьком temp go-модуле (зелёный, красные тесты/сборка, конфликт → abort, push_target), buildinfo,
конфигурируемые роли (дефолты без файла, частичный merge, новая роль и primary, replace_defaults,
`"*"`, неизвестный тул, delegate_to/can_delegate, max_delegation_depth 1 и 2, приоритет env,
api_key_env, поиск/ошибки файла, `ares roles`), оркестрация (delegate, чистый контекст, дефолтная
матрица тулов, роли/модели, ошибки субагента, лимит шагов, сценарий worker→reviewer→very-smart,
события, сессии, маскирование секретов).
