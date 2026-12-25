# CLI, запуск и RPC-режим

Навигация: [Оглавление документации](../README.md) · [TUI](tui.md) · [Веб-интерфейс](web.md) · [Конфигурация](config.md) · [Сессии](sessions.md) · [Самообновление](evolution.md)

- **Диагностика, пересборка и Go SDK**: `ares doctor [--json]` (Go SDK с полями `found`/`suitable`/`required`,
  git, конфиг с маскированием (в JSON — путь к базе настроек `settings_db`), роли, исходники АРЭС, workspace,
  каталоги данных, каталог настроек, путь к базе настроек, интеграции, версия; exit 1 при критичных
  проблемах: нет подходящего Go SDK/git/валидных ролей;
  отсутствие исходников не критично — только подсказка `ares setup-src`).
  `ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]` скачивает Go SDK с go.dev/dl
  (SHA256, безопасная распаковка zip/tar.gz через временный каталог с сохранением прежней установки при
  ошибке, добавление в пользовательский PATH на Windows без дублей, инструкция на Unix/`--no-path`).
  Go SDK ищется так же, как в `evolve.Check`/`go_sdk`/`evolution_setup`: первый ПОДХОДЯЩИЙ Go (сначала PATH,
  затем стандартные места, включая `~/.ares/go`), поэтому после `ares setup-go` doctor не остаётся
  красным из-за старого Go в PATH.
  Исходники АРЭС для самоэволюции хранятся в `~/.ares/src` (`ARES_SRC_DIR`; URL репозитория — `ARES_SRC_URL`
  → `ARES_GITHUB_REPO` → remote origin): `ares setup-src [--dir <dir>]` клонирует их туда через `git clone`
  (идемпотентно: уже склонированный репозиторий АРЭС не трогается, непустой чужой каталог — ошибка;
  клон идёт с `GIT_TERMINAL_PROMPT=0` во временный каталог-сосед и переименовывается в целевой только после
  проверки `module ares`).
  Go SDK по умолчанию ставится в `~/.ares/go` (каталог установки — `ARES_GO_SDK_DIR` → `ARES_HOME` → `~/.ares`,
  бинарник — `<каталог>/go/bin/go(.exe)`; прежние `%USERPROFILE%\sdk` и `~/.ares/sdk` только обнаруживаются
  как legacy-установки), а требуемая версия Go берётся из `go.mod` (директива `go X.Y`, например `1.27`;
  если АРЭС запущен бинарником вне репозитория — из `go.mod` каталога исходников `~/.ares/src`):
  подходящий Go не переустанавливается, найденный неподходящий — заменяется установкой нужной ветки
  (повторная установка поверх — только с `--force`). Тул `evolution_setup({action:"status"|"install",
  component?})` проверяет готовность пересборки (`{ready, missing, sources{...}, sdk{...}}`) и скачивает
  недостающее (`component`: `sources` | `sdk` | `all`, по умолчанию `all`): `status` — всем ролям,
  `install` — orchestrator/worker/worker-very-smart (reviewer только `status`) и только после явного
  согласия пользователя. Тул `go_sdk({action:"status"|"install", version?})` управляет только Go SDK
  (`status` — всем ролям, `install` — тем же ролям, тоже после согласия). В runtime-блоке промптов всех
  ролей есть строка о готовности пересборки (исходники, Go SDK, требуемая версия), а при неготовности —
  правило проверить готовность при первом запросе на эволюцию и спросить у пользователя разрешение скачать
  недостающее.

- **JSON-поток событий и RPC**: `ares run --mode text|json` (`text` по умолчанию; `json` печатает события
  хода в stdout как строгий JSONL: строку сессии `session`, события и при сбое одну терминальную запись
  `{"type":"error","role":...,"message":...}` — в том числе для ранних ошибок, до/без какого-либо события;
  диагностика и мастер идут в stderr). `ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>]
  [--model <m>] [--provider openai|anthropic]` — RPC-режим с JSONL-командами `prompt`, `abort`, `get_state`,
  `new_session`, `set_model`, `set_thinking_level`, `compact`, `get_messages`, `clone`, `fork`, `shutdown`
  (подробности — в разделе «RPC-режим (`ares rpc`)» ниже; события — также JSONL; `abort` отвечает после
  фактической остановки текущего хода; `new_session` редактирует секреты и ограничивает заголовок по длине,
  как веб-интерфейс; `get_state` возвращает `{session_id, title, model, provider, reasoning_effort,
  workspace, is_streaming}`). В поток событий входят и `assistant_delta` (до финального `assistant_text`),
  остальное без изменений. У `ares run` также есть `--continue`, `--name <title>`, `--fork <id>` и
  `--no-session` (см. «Запуск: `--continue`, `--name`, `--fork`, `--no-session`» ниже).

### Требования
- Go 1.27 для сборки/разработки (на текущей машине — `C:\Program Files\Go\bin`, может отсутствовать в PATH).
  Первая сборка скачивает Go-модули из `go.mod` (включая `modernc.org/sqlite` и его косвенные зависимости)
  в кэш модулей; на машине пользователя сторонние зависимости не нужны — готовый бинарник переносим,
  без cgo и без внешних зависимостей (SQLite-драйвер на чистом Go).
  На новой машине без Go: `ares setup-go` (или тул `go_sdk`/`evolution_setup`, action `install`) скачает и
  настроит Go SDK в `~/.ares/go` — версию из `go.mod` (с проверкой SHA256 и добавлением в пользовательский
  PATH; может понадобиться перезапуск терминала). Сам АРЭС для своей самоэволюции требует ещё и исходники
  в `~/.ares/src` (`ares setup-src` или тул `evolution_setup`); `ares doctor` и промпты ролей сообщают о
  готовности к пересборке, а скачивание выполняется только после согласия пользователя.
- Windows PowerShell (основная платформа) или другая ОС; готовый `ares.exe` — переносимый одиночный
  бинарник; git для самообновления.
- Сеть нужна только для реальных LLM-запросов, `web_fetch`, скачивания Go-модулей при первой сборке,
  скачивания Go SDK (`ares setup-go` / `go_sdk`) и
  скачивания исходников АРЭС (`ares setup-src` / `evolution_setup`); тесты работают без сети.

### Сборка и запуск
```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./...                                  # собрать все пакеты
go vet ./... ; go test ./...                    # проверки
go run ./cmd/ares setup                         # мастер подключения LLM (база настроек ~/.ares/ares.db)
go run ./cmd/ares                               # TUI-чат (или: ares tui)
go run ./cmd/ares run "Проверь статус проекта"  # headless-прогон
go run ./cmd/ares run "Что на этом скриншоте?" --image shot.png   # прикрепить изображения (--image повторяемый, до 4)
go run ./cmd/ares web                           # веб-интерфейс: http://127.0.0.1:5887
go run ./cmd/ares doctor                        # диагностика (Go SDK, git, конфиг, роли)
go run ./cmd/ares setup-go                      # скачать/настроить Go SDK (~/.ares/go, версия из go.mod)
go run ./cmd/ares setup-src                     # скачать исходники АРЭС в ~/.ares/src
go run ./cmd/ares roles                         # роли: источник, модели, тулы, делегирование
go run ./cmd/ares sessions list                 # поиск сессий по workspace/проекту/задаче
go run ./cmd/ares favorites add C:\work\repo    # добавить каталог в избранное
go run ./cmd/ares version                       # версия/коммит/Repository/Upstream
go run ./cmd/ares --help

powershell -File scripts/build.ps1              # → bin\ares.exe с версией/происхождением (версия из git describe --tags)
powershell -File scripts/release.ps1            # следующий тег релиза v0.0.0.N: создать и запушить
```
Флаги `run`: `--session <id>`, `--continue`, `--fork <id>`, `--name <title>`, `--no-session`,
`--workspace <dir>`, `--model <m>`, `--provider openai|anthropic`, `--task-file <path>`, `--project <name>`
(повторяемый), `--image <path>` (повторяемый), `--mode text|json` (`text` по умолчанию, `json` — события в
JSONL-потоке), `--tools <list>`,
`--session-dir <dir>`, `--models <list>`; значения флагов принимаются и как `--flag value`, и как
`--flag=value`. `ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>] [--model <m>]
[--provider openai|anthropic] [--tools <list>] [--session-dir <dir>] [--models <list>]` — JSONL RPC-режим
(`prompt`/`abort`/`get_state`/`new_session`/`set_model`/`set_thinking_level`/`compact`/`get_messages`/
`clone`/`fork`/`shutdown`; см. «RPC-режим (`ares rpc`)» ниже).
Проекты: `ares projects add|list|show|remove`.
Сессии и избранное: `ares sessions list [--workspace <dir>] [--project <имя>] [--task <запрос>] [--json]`,
`ares sessions show <id> [--json]`, `ares sessions attach <id> [--workspace <dir>]... [--favorite <dir>]...
[--project <имя>]... [--workspace-name <имя>]... [--task-source <s> --task-ref <r> [--task-title <t>]
[--task-desc <d>]]`,
`ares sessions detach <id> [--workspace <dir>]... [--project] [--task]`,
`ares favorites add|remove|list [--json]`.
TUI: `ares` / `ares tui [--workspace <dir>] [--project <имя>]... [--line] [--theme dark|light|mono]
[--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]`; веб: `ares web [--port <n>] [--host <h>]
[--workspace <dir>] [--project <имя>]... [--tools <list>] [--session-dir <dir>] [--models <list>]` (по
умолчанию `127.0.0.1:5887`; локальный интерфейс без авторизации). См. «Дополнительные флаги: `--tools`,
`--session-dir`, `--models`, `--resume`» ниже.
Обновление: `ares update [--check] [--yes]` (а также `-h`/`--help` — справка) — самообновление бинарника из
опубликованных GitHub-релизов: явная свежая проверка (без учёта свежести кэша; кэш
`<каталог настроек>/update-check.json`), `--check` только сообщает о доступной версии (ничего не
скачивает, exit 0), без `--yes` в терминале выводится запрос `[y/N]` (stdin не терминал → ошибка «запустите
в терминале или укажите --yes», exit 1); отказ помечает тег пропущенным и даёт exit 0; установка проверяет
sha256 и заменяет бинарник (exit 0, нужен перезапуск) или печатает «Ошибка обновления: …» (exit 1).
Dev/неразобранная версия → сообщение и exit 0; неизвестный репозиторий → ошибка и exit 1; актуальная
версия → сообщение и exit 0. Полное поведение, ограничения и коды выхода: [evolution.md](evolution.md),
«Обновление из GitHub-релизов».

### RPC-режим (`ares rpc`)
`ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>] [--model <m>] [--provider openai|anthropic]
[--tools <list>] [--session-dir <dir>] [--models <list>]` держит долгоживущий JSONL-протокол на
stdin/stdout: запрос — один JSON-объект на строку
(`{id?, type, message?, title?, model?, provider?, base_url?, level?, instructions?, session_id?, entry_id?}`),
ответ — `{id?, type:"response", command, success, data?, error?}`; события агента идут отдельными
JSON-строками. Новый `AgentSystem` создаётся на каждый `prompt`, поэтому `set_model`/`set_thinking_level`
применяются со следующего хода. Команды:
- `prompt {message}` — запустить ход (текущая сессия или новая); пока идёт потоковый ход, отвечает `busy`.
- `abort {}` — отменить текущий ход и ответить после его фактической остановки.
- `get_state {}` — `{session_id, title, model, provider, reasoning_effort, workspace, is_streaming}`
  (добавлено поле `reasoning_effort`; без проверки занятости).
- `get_messages {session_id?}` — сообщения текущей (без `session_id`) или указанной сессии:
  `{session_id, messages}` (видимая активная ветка, как её видит модель; при отсутствии сообщений — `[]`);
  без активной сессии и без `session_id` или с неизвестной сессией — ошибка; разрешено во время хода.
- `new_session {title?}` — новая сессия основной роли с начальным workspace (заголовок редактируется по
  секретам и ограничивается 200 рунами, пустой → «Новая сессия»/“New session” по `ARES_LANG`).
- `set_model {provider?, model, base_url?}` — `model` обязателен (trim); `provider`, если указан, — только
  `openai`|`anthropic` (trim, без учёта регистра; пустая строка — ошибка); `base_url`, если указан:
  пустая строка удаляет `ARES_BASE_URL`, иначе валидный http(s)-URL с непустым хостом (trim, концевые `/`
  убираются). Сохраняет через `PersistSettings` (`ARES_MODEL`; при наличии — `ARES_PROVIDER`/
  `ARES_BASE_URL`), опущенные поля не меняются. Ответ и запись `model_change` (при активной сессии — в её
  активную ветку) используют разрешённую конфигурацию основной роли (`Roles.PrimaryRole()`): `provider` и
  `base_url` берутся из неё (поэтому при `provider=anthropic` без `ARES_BASE_URL` это
  `https://api.anthropic.com`, а role-level base URL из env/roles.json учитывается), `model` — запрошенная
  модель (trim). Ответ: `{provider, model, base_url, session_entry}` (`base_url` маскируется),
  `session_entry=true`, если запись в сессию сделана, иначе `false` (нет активной сессии).
  Если запись в сессию не удалась уже после сохранения настроек, ответ `success:false` с текстом ошибки
  (секреты маскируются), глобальные настройки при этом сохранены и не откатываются.
- `set_thinking_level {level}` — `minimal|low|medium|high|xhigh|max` (trim, без учёта регистра) пишут
  `ARES_REASONING_EFFORT`; `off`/`none`/`unset`/`""` (и отсутствующий `level`) удаляют ключ; иное —
  ошибка. Сохраняет через `PersistSettings`; при активной сессии пишет `thinking_level_change` в активную
  ветку (пустой уровень при снятии). Ответ: `{level, session_entry}` (`level` нормализован, `""` при
  снятии; `false` без активной сессии; при ошибке записи в сессию — `success:false`, как у `set_model`).
- `compact {instructions?}` — синхронное сжатие истории текущей сессии (нужна активная сессия;
  `instructions` необязательны, trim). Ответ: `{summary, tokens_before, tokens_after, removed_messages,
  kept_messages, first_kept_id}`.
- `clone {}` — копия текущей сессии (`CloneSession`: вся активная ветка, заголовок `<исходный> (clone)`, без
  задачи/родителя) становится новой текущей сессией; ответ `{session_id, title}`. Пустая сессия (нет записей
  в активной ветке) — локализованная ошибка `rpc.error.emptySession` (без сырого текста хранилища).
- `fork {entry_id}` — ветка текущей сессии до `entry_id` (`ForkSession`: `entry_id` обязателен; заголовок
  `<исходный> (fork)`) становится новой текущей сессией; ответ `{session_id, title}`. Пустая сессия —
  `rpc.error.emptySession`, `entry_id` не из активной ветки — `rpc.error.entryNotFound` (локализованные
  ошибки, без сырого текста хранилища).
- `shutdown {}` — остановить текущий ход и завершить процесс.

Пока идёт потоковый ход `prompt`, команды `set_model`, `set_thinking_level`, `compact`, `clone`, `fork` и
`prompt` отвечают `busy` (проверка аргументов и наличия активной сессии выполняется раньше проверки
занятости, поэтому некорректный запрос может получить ошибку валидации); `get_state`, `get_messages`,
`abort` и `shutdown` доступны. Ошибки команд редактируются (`security.Redact`), URL в ответах маскируются
(`security.MaskURL`).

### Запуск: `--continue`, `--name`, `--fork`, `--no-session`
Дополнительные флаги `ares run` (значения принимаются и как `--flag value`, и как `--flag=value`).
Конфликты флагов проверяются раньше проверки значения `--name` (например, `--name "" --session x` сообщает
конфликт, а не ошибку значения):
- `--continue` — продолжить последнюю обновлённую сессию основной роли (первая подходящая в
  `ListSessions`); несовместим с `--session`; если сессий основной роли нет — ошибка. Новая задача не
  создаётся, продолжается задача сессии.
- `--name <title>` — заголовок новой сессии или клона (и новой задачи): trim, пустое значение — ошибка,
  секреты редактируются (`security.Redact`), обрезка до 200 рун; несовместим с `--session` и `--continue`,
  сочетается с `--fork` (задаёт заголовок клона).
- `--fork <session-id>` — клонировать сессию основной роли (`CloneSession`, вся активная ветка) и выполнить
  ход в клоне с новой задачей (`--project` привязывается к задаче клона; `--task-file` работает; исходная
  сессия не меняется); текст задачи и `--task-file` проверяются до клонирования, поэтому неудачный запуск
  (отсутствующий/нечитаемый `--task-file`; пустой `--task-file` без позиционного уточнения → ошибка) клон не
  создаёт; пустая сессия основной роли (нет записей) — ошибка `cli.error.emptySession`; несовместим с
  `--session` и `--continue`; неизвестная сессия или сессия другой роли — ошибка.
- `--no-session` — эфемерный прогон: ни сессия, ни задача, ни сообщения, ни usage не пишутся в хранилище
  (в памяти — сессия с пустым id и ролью основной роли, история пуста, автоматическое сжатие не выполняется,
  запись сообщений/usage отключена, `SessionID` результата пуст; делегированные субагенты, если они
  вызываются, по-прежнему создают свои дочерние сессии в хранилище с пустым `parent_session_id`). В
  текстовом режиме баннер показывает `-` вместо id и заголовка сессии и сводка usage не печатается; в
  `--mode json` строка `session` выходит с пустыми `id`/`title`/`timestamp` и ролью основной роли.
  Несовместим с `--session`, `--continue`, `--fork`, `--name`. Пустой/пробельный текст задачи (включая
  пустой `--task-file`) — ошибка `cli.error.taskRequired`. `--no-session` не создаёт задачу, поэтому
  `task_current`/проекты задачи в промпт не попадают.

### Изображения: `--image <path>`
`ares run "<задача>" --image <path>` прикрепляет изображения к сообщению пользователя (флаг повторяемый;
`--image=<path>` тоже работает). Поддерживаемые типы: png, jpeg, gif, webp — определяются по содержимому (не
по расширению), не больше 5 МиБ на изображение (decoded) и не больше 4 изображений в сообщении. Файл
читается через `llm.ImageFromFile`; отсутствующий/нечитаемый файл, неподдерживаемое содержимое или
изображение больше 5 МиБ завершают прогон до какого-либо LLM-вызова локализованной ошибкой
`cli.error.imageLoad` (путь и отредактированная ошибка), а больше 4 флагов `--image` — ошибкой
`cli.error.imageTooMany`. Текст-подпись задачи по-прежнему обязателен (пустой/пробельный текст —
`cli.error.taskRequired`; режима «только изображения» нет). Изображения работают с `--no-session`
(эфемерный прогон: отправляются модели, но не пишутся в хранилище) и сохраняются с сообщением пользователя в
JSONL сессии (поле `images`) для сессионных прогонов; в запросе к модели они идут в первом сообщении
пользователя хода (OpenAI-совместимые `image_url` data URL или base64-блоки Anthropic). RPC `prompt` пока
изображения не принимает (только текст).

### CLI сессий и проектов: связи, архив, JSON
- Флаги `ares sessions attach <id>`: `--workspace <dir>`..., `--favorite <dir>`..., `--project <имя>`...
  (повторяемый, аддитивно: существующие привязки проектов сохраняются, новые имена добавляются, дубликаты
  игнорируются; все имена проверяются атомарно до любых изменений — неизвестный → `projects.notFound`,
  архивный, если ещё не привязан → `storage.project.archived`), `--workspace-name <имя>`... (повторяемый,
  аддитивно: привязанные именованные воркспейсы сохраняются, новые добавляются; неизвестный →
  `storage.workspace.notFound`, архивный, если ещё не привязан → `storage.workspace.archived`),
  `--task-source`/`--task-ref` (+ опциональные `--task-title` и `--task-desc`). `--favorite <dir>`
  разрешает каталог из избранного и прикрепляет его как сырой workspace сессии (отвязывается затем через
  `detach --workspace <dir>`). `ares sessions detach <id>`
  принимает только `--workspace <dir>`..., `--project` и `--task` (без имён отвязываются все
  проекты / связь с задачей трекера).
- Объекты сессий в `ares sessions list --json` и `show <id> --json` несут `projects` (все привязанные имена
  проектов) и `workspace_names` (привязанные именованные воркспейсы) наряду с legacy-зеркалом `project`
  (первое имя), `workspaces` (явные каталоги) и `effective_projects`/`effective_workspaces`; текстовый вывод
  показывает объединённые имена проектов в списке и строки `проект:` (объединённые) и `имена воркспейсов:`
  в `show`.
- `ares projects list` / `show` помечают архивные проекты `(в архиве)` (`projects.archivedTag`); `ares
  projects remove <имя>` отказывает для проекта, используемого сессией или задачей
  (`storage.project.inUse`) — архивируйте его (TUI `/settings` → «Проекты»); архивные проекты нельзя
  привязать заново через `run --project` или `sessions attach --project` (`storage.project.archived`, уже
  существующая связь сохраняется). Реестр проектов — `$ARES_DATA_DIR/projects.json`, именованные
  воркспейсы — `$ARES_DATA_DIR/workspaces.json` (управляются в TUI `/settings` → «Воркспейсы»).

### Дополнительные флаги: `--tools`, `--session-dir`, `--models`, `--resume`

Общие флаги `ares run`, `ares rpc`, `ares tui` и `ares web` (значения: `--flag value` или `--flag=value`):
- `--tools <list>` — список имён зарегистрированных инструментов через запятую (принимаются встроенные,
  интеграционные и MCP-имена; пробелы вокруг элементов обрезаются, дубли удаляются с сохранением первого
  вхождения). Пустое значение или пустой элемент (`--tools=`, `shell_exec,`) — ошибка (`cli.error.flagValue`
  с упоминанием `--tools`). Флаг ограничивает ТОЛЬКО инструменты основной роли: с `ToolsRestricted`
  (in-memory) основная роль получает РОВНО перечисленные инструменты в ПОРЯДКЕ ИХ ПЕРЕЧИСЛЕНИЯ (не в
  порядке реестра) с отключённым wildcard (`ToolsWildcard=false`). Не-встроенные инструменты — MCP
  (`mcp_*`) и инструменты интеграций — включаются ТОЛЬКО если перечислены; автоматического добавления
  всех не-встроенных инструментов у ограниченной роли нет (в отличие от обычных ролей). Остальные роли и
  делегированные субагенты не меняются (у них прежнее поведение: встроенные по списку роли,
  интеграционные/MCP автоматически, wildcard `"*"`). `delegate` допустим только если указан: `delegate` в
  списке включает делегирование и не попадает в список инструментов (иначе у основной роли
  `CanDelegate=false` и делегировать она не может). Имена `mcp_<server>_<tool>` принимаются даже при
  отсутствующем сервере (инструмент просто отсутствует); любое другое неизвестное имя — ошибка при старте
  «неизвестный инструмент %q в --tools» / `unknown tool %q in --tools` (`app.tools.unknown`). Фильтр
  хранится в рантайме (`Runtime.ToolFilter`) и применяется заново после перечитывания настроек
  (`PersistSettings`), поэтому смена настроек в TUI/веб/RPC его не сбрасывает.
- `--session-dir <dir>` — переопределить каталог сессий: метаданные сессий, сообщения (`<id>.json`,
  `<id>.jsonl`) и usage (`<id>.usage.jsonl`) пишутся туда; `projects.json`, `tasks/` и `favorites.json`
  остаются в каталоге данных (`ARES_DATA_DIR`), общий мьютекс хранилища по-прежнему привязан к каталогу
  данных. Относительный путь превращается в абсолютный от текущего рабочего каталога; пустое значение
  (`--session-dir=` или пустой аргумент) — ошибка (`cli.error.flagValue`). По умолчанию — `<dataDir>/sessions`.
  Флаг поддерживают только `run`/`rpc`/`tui`/`web`; у `ares sessions`/`projects`/`favorites` флага
  `--session-dir` нет, они всегда работают с `<dataDir>/sessions` и НЕ видят пользовательский
  `--session-dir` (совпадают, только если этот каталог равен `<dataDir>/sessions`). Инструмент `usage_stats`
  следует за пользовательским каталогом сессий (читает сессии и usage через `ToolContext.SessionsDir`,
  который всегда равен абсолютному `--session-dir` или `<dataDir>/sessions`).
- `--models <list>` — шаблоны ограничения моделей через запятую: правила списка те же, что у `--tools` (trim
  вокруг элементов, пустое значение или пустой элемент, например `--models=`, `a,,b`, — ошибка
  `cli.error.flagValue` с упоминанием `--models`; `--flag value` и `--flag=value` работают оба), плюс
  дедупликация без учёта регистра с сохранением первого написания (`config.ParseScopedModels`; `--tools`
  дедуплицирует с учётом регистра). Переопределяет `ARES_SCOPED_MODELS` для процесса (`Runtime.ScopedModelsOverride`,
  нормализуется `config.ParseScopedModels`); override сохраняется после смены настроек (`PersistSettings`
  применяет его заново, даже если `ARES_SCOPED_MODELS` изменился в базе/env). Ограничение действует только
  на предлагаемые списки моделей (пикер `/model` в TUI, шаг модели в мастере «Подключение провайдера»
  (`/settings`), список моделей в веб-настройках); правила сопоставления и поведение — в [config.md](config.md) («Ограничение списков
  моделей»). Явный выбор — `/model <arg>`, `--model`, модели ролей (`roles.json`/env) и ручной ввод «своя
  модель…» — не ограничивается.
- `ares tui --resume` (только TUI) — сразу при старте открыть выбор сессии: в полноэкранном режиме до первой
  отрисовки открывается пикер `/sessions` (без сессий — тот же пустой пикер, что у `/sessions`; выбор
  строки открывает меню действий, и стартовая сессия создаётся, только если не выбрано «Открыть сессию» —
  после отмены пикера или меню действий создаётся свежая активная сессия); в построчном
  режиме список сессий и подсказка печатаются до создания стартовой сессии; автоматически никакая сессия
  не выбирается и ход не запускается.

