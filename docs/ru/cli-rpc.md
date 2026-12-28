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
  недостающее (`component`: `sources` | `sdk` | `all`, по умолчанию `all`): `status` — всем агентам,
  `install` — всем, кроме ролей только для чтения `plan` и `reviewer` (им только `status` — запрет в коде,
  `go_sdk.error.readOnly`/`evolution_setup.error.readOnly`), и только после явного
  согласия пользователя. Тул `go_sdk({action:"status"|"install", version?})` управляет только Go SDK
  (`status` — всем агентам, `install` — тем же агентам, тоже после согласия). Ролям только для чтения
  `plan` и `reviewer` также запрещены `task_set_projects`/`task_set_status`, `self_config` `apply`
  (`get`/`validate` разрешены) и `self_branch` create/switch
  (`current`/`list` разрешены); `shell_exec`/`self_checks` по-прежнему регулируются промптом. В runtime-блоке промптов всех
  ролей есть строка о готовности пересборки (исходники, Go SDK, требуемая версия), а при неготовности —
  правило проверить готовность при первом запросе на эволюцию и спросить у пользователя разрешение скачать
  недостающее.

- **Оценка моделей**: `ares eval [--agent <имя>] [--models <m1,m2,...>] [--repeats N] [--timeout-sec S]
  [--max-cost-usd X] [--out <файл>] [--json]` — встроенные офлайн-проверяемые сценарии кода/ревью
  (настоящий `go test`-верификатор пишется после хода модели), доля прохождения/время/шаги/LLM и
  инструментальные вызовы/стоимость USD по записанному usage, остановка по бюджету, JSON-отчёт (`--out`,
  `--json`), полностью изолированные временные хранилища и папки (см. «Оценка моделей (`ares eval`)»).

- **JSON-поток событий и RPC**: `ares run --mode text|json` (`text` по умолчанию; `json` печатает события
  хода в stdout как строгий JSONL: строку сессии `session`, события и при сбое одну терминальную запись
  `{"type":"error","role":...,"message":...}` — в том числе для ранних ошибок, до/без какого-либо события;
  диагностика и мастер идут в stderr). `ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>]
  [--model <m>] [--provider openai|anthropic]` — RPC-режим с JSONL-командами `prompt`, `abort`, `get_state`,
  `new_session`, `set_model`, `set_thinking_level`, `compact`, `get_messages`, `clone`, `fork`, `shutdown`
  (подробности — в разделе «RPC-режим (`ares rpc`)» ниже; события — также JSONL; `abort` отвечает после
  фактической остановки текущего хода; `new_session` редактирует секреты и ограничивает заголовок по длине,
  как веб-интерфейс; `get_state` возвращает `{session_id, title, model, provider, reasoning_effort,
  workspace, is_streaming}`). В поток событий входят и `assistant_delta` для основного агента хода
  (`Depth == 0`, до финального `assistant_text`); делегированные субагенты `assistant_delta` не шлют — их
  полные ответы приходят событием `assistant_text` с ролью субагента (а также `subagent_start`/
  `subagent_end` и события тулов с этой ролью); остальное без изменений. При `agents.json` `fallback` у роли успешное переключение даёт событие
  `{"type":"fallback","role":...,"message":"пресет/модель"}` (без секретов); `usage`/`assistant_text` этого
  хода относятся к модели-кандидату. После успешной записи `edit`/`self_write`/`workspace_write` в поток
  также попадает информационное событие
  `{"type":"file_diff","role":...,"name":"<путь>","result":"<diff>","ok":true}` (текст очищен `Redact`;
  `name` — относительный путь файла, `result` — компактный unified-подобный diff со строками `-`/`+`/контекст/
  `@@ ... @@`, не более 120 строк / 12 000 рун). Оно **не** пишется как сообщение сессии и не видно модели; в
  текстовом режиме `ares run` (`--mode text`) `file_diff` не выводится (текстовый вывод не меняется); RPC
  также отдаёт его обычной строкой события агента.
  У `ares run` также есть `--continue`, `--name <title>`, `--fork <id>` и `--no-session` (см. «Запуск:
  `--continue`, `--name`, `--fork`, `--no-session`» ниже).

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
go run ./cmd/ares roles                         # агенты/роли: источник, режим, модели, тулы, делегирование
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
`--flag=value`. `ares run -` (ровно один позиционный `-`, без `--task-file`) читает текст задачи из stdin —
для пайпов вида `git diff | ares run -`; ввод обрезается по краям, лимит 16 МиБ (`cli.error.stdinTooLarge`,
ошибки чтения → `cli.error.stdinRead`), пустой/пробельный ввод — `cli.error.taskRequired`.
`ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>] [--model <m>]
[--provider openai|anthropic] [--tools <list>] [--session-dir <dir>] [--models <list>]` — JSONL RPC-режим
(`prompt`/`abort`/`get_state`/`new_session`/`set_model`/`set_thinking_level`/`compact`/`get_messages`/
`clone`/`fork`/`shutdown`; см. «RPC-режим (`ares rpc`)» ниже). `ares run --model`/`--provider`/`--tools` и
`ares rpc --model`/`--provider` применяются к собственной primary-capable роли запуска сессии (не только к
`rt.Primary`), поэтому при продолжении legacy-сессии `orchestrator`/`build`/`plan` переопределения
действуют на её роль, а текстовый баннер показывает провайдера/модель роли запуска.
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
умолчанию `127.0.0.1:5887`; loopback-интерфейс, проверка Host/Origin, Bearer-токен для `/api/*` на
не-loopback бинде — см. [web.md](web.md)). См. «Дополнительные флаги: `--tools`,
`--session-dir`, `--models`, `--resume`» ниже. Вопросы агента (`ask_user`) интерактивны только в
полноэкранном TUI; в `ares run` (text/json), `ares rpc`, `ares web` и построчном режиме TUI (`--line`)
UI вопроса нет — инструмент возвращает ошибку (`ask_user: в этом запуске нет интерактивного пользователя;
задайте вопрос в финальном ответе`), и агент продолжает работу/задаёт вопрос в финальном ответе.
Политика разрешений инструментов (`permissions_policy`, см. [config.md](config.md) «Политика разрешений
инструментов») действует и в headless-запусках: `deny` всегда блокирует инструмент; у `ask` в `ares run`
(text/json), `ares rpc`, `ares web` и построчном TUI нет колбэка интерактивного подтверждения, поэтому вызов
сразу безопасно отклоняется парным tool-результатом `Error: Blocked: <локализованная причина>`, а ход
продолжается — headless никогда не ждёт ввода с терминала. Для автономных скриптов задайте явные правила
`allow`/`deny`.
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
stdin/stdout (стартовые `--model`/`--provider` применяются к собственной primary-capable роли запуска
сессии; `set_model` по-прежнему сохраняет глобальные настройки и пишет разрешённые значения основной
роли): запрос — один JSON-объект на строку
(`{id?, type, message?, title?, model?, provider?, base_url?, level?, instructions?, session_id?, entry_id?}`),
ответ — `{id?, type:"response", command, success, data?, error?}`; события агента идут отдельными
JSON-строками. Новый `AgentSystem` создаётся на каждый `prompt`, поэтому `set_model`/`set_thinking_level`
применяются со следующего хода. Команды:
- `prompt {message}` — запустить ход (текущая сессия или новая); текущая/`--session` сессия должна быть
  primary-capable (роль существует и имеет режим `primary` или `all`) и выполняется под своей сохранённой
  ролью; пока идёт потоковый ход, отвечает `busy`.
- `abort {}` — отменить текущий ход и ответить после его фактической остановки.
- `get_state {}` — `{session_id, title, model, provider, reasoning_effort, workspace, is_streaming}`
  (добавлено поле `reasoning_effort`; без проверки занятости).
- `get_messages {session_id?}` — сообщения текущей (без `session_id`) или указанной сессии:
  `{session_id, messages}` (видимая активная ветка, как её видит модель; при отсутствии сообщений — `[]`);
  без активной сессии и без `session_id` или с неизвестной сессией — ошибка; разрешено во время хода.
- `new_session {title?}` — новая сессия основного агента (`rt.Primary`) с начальным workspace (заголовок
  редактируется по секретам и ограничивается 200 рунами, пустой → «Новая сессия»/“New session” по `ARES_LANG`).
- `set_model {provider?, model, base_url?}` — `model` обязателен (trim); `provider`, если указан, — только
  `openai`|`anthropic` (trim, без учёта регистра; пустая строка — ошибка); `base_url`, если указан:
  пустая строка удаляет `ARES_BASE_URL`, иначе валидный http(s)-URL с непустым хостом (trim, концевые `/`
  убираются). Сохраняет через `PersistSettings` (`ARES_MODEL`; при наличии — `ARES_PROVIDER`/
  `ARES_BASE_URL`), опущенные поля не меняются. Ответ и запись `model_change` (при активной сессии — в её
  активную ветку) используют разрешённую конфигурацию основной роли (`Roles.PrimaryRole()`): `provider` и
  `base_url` берутся из неё (поэтому при `provider=anthropic` без `ARES_BASE_URL` это
  `https://api.anthropic.com`, а role-level base URL из env/`agents.json`/`roles.json` учитывается), `model` — запрошенная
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
конфликт, а не ошибку значения). `--session <id>` и RPC `--session` принимают любую primary-capable
сессию (`IsPrimaryRole`: роль существует и имеет режим `primary` или `all`, включая скрытых основных
агентов и legacy `orchestrator`), которая затем выполняется под своей сохранённой ролью с конфигом,
моделью и промптом этого агента; `ares run --model`/`--provider`/`--tools` и стартовые
`ares rpc --model`/`--provider` применяются к этой роли запуска (так продолженная legacy-сессия
`orchestrator`/`build`/`plan` получает переопределения на свою роль, а баннер показывает
провайдера/модель роли запуска):
- `--continue` — продолжить последнюю обновлённую primary-capable сессию (сохранённая роль существует и
  имеет режим `primary` или `all`, например `orchestrator_smart` или legacy `orchestrator`; первая
  подходящая в `ListSessions`; выполняется под своей сохранённой ролью); несовместим с `--session`; если
  primary-capable сессий нет — ошибка. Новая задача не создаётся, продолжается задача сессии.
- `--name <title>` — заголовок новой сессии или клона (и новой задачи): trim, пустое значение — ошибка,
  секреты редактируются (`security.Redact`), обрезка до 200 рун; несовместим с `--session` и `--continue`,
  сочетается с `--fork` (задаёт заголовок клона).
- `--fork <session-id>` — клонировать primary-capable сессию (`CloneSession`, вся активная ветка; клон
  сохраняет роль исходной сессии) и выполнить ход в клоне с новой задачей (`--project` привязывается к
  задаче клона; `--task-file` работает; исходная сессия не меняется); текст задачи и `--task-file`
  проверяются до клонирования, поэтому неудачный запуск (отсутствующий/нечитаемый `--task-file`; пустой
  `--task-file` без позиционного уточнения → ошибка) клон не создаёт; пустая primary-capable сессия (нет
  записей) — ошибка `cli.error.emptySession`; несовместим с `--session` и `--continue`; неизвестная сессия
  или роль только с `subagent` — ошибка.
- `--no-session` — эфемерный прогон: ни сессия, ни задача, ни сообщения, ни usage не пишутся в хранилище
  (в памяти — сессия с пустым id и ролью основной роли, история пуста, автоматическое сжатие не выполняется,
  запись сообщений/usage отключена, `SessionID` результата пуст; делегированные субагенты, если они
  вызываются, по-прежнему создают свои дочерние сессии в хранилище с пустым `parent_session_id`). В
  текстовом режиме баннер показывает `-` вместо id и заголовка сессии и сводка usage не печатается; в
  `--mode json` строка `session` выходит с пустыми `id`/`title`/`timestamp` и ролью основной роли.
  Несовместим с `--session`, `--continue`, `--fork`, `--name`. Пустой/пробельный текст задачи (включая
  пустой `--task-file` или пустой stdin для `ares run -`) — ошибка `cli.error.taskRequired`. `--no-session` не создаёт задачу, поэтому
  `task_current`/проекты задачи в промпт не попадают.
- **Ctrl+C / SIGTERM**: `ares run` выполняет ход под `signal.NotifyContext(context.Background(),
  os.Interrupt, syscall.SIGTERM)`; прерывание/завершение отменяет контекст хода, а не убивает процесс
  посреди записи. Уже сгенерированный текст отменённого хода сохраняется в историю сессии обычным
  `assistant`-сообщением (секреты замаскированы, без `tool_calls` и без thinking `RawContent`; при
  `--no-session` не пишется), цикл корректно завершается через `defer`, а `ares run` выходит с кодом `1`
  и ошибкой отмены (в `--mode json` ошибка выводится как обычно). Коды выхода: `0` — финальный ответ
  (`StopFinal`), `1` — ошибка/отмена, `2` — иная причина остановки (например, лимит шагов).
- **Usage-сводка в текстовом режиме**: после сессионного прогона (не `--no-session`) `ares run` печатает
  строку `cli.summary` и при ненулевых значениях дописывает ` · кэш: read=R write=W`,
  ` · инструменты: N · X с`, ` · цена: $0.0000` (те же агрегаты, что у `usage_stats`, субагент-сессии
  входят). JSON агрегатов `usage_stats` дополнен `cache_creation_tokens`, `cache_read_tokens`, `cost_usd`
  и верхнеуровневыми `tool_calls`, `tool_duration_ms`, `tools` (`{name, calls, duration_ms}`, сортировка
  по времени desc, вызовам desc, имени); tool-записи (`kind:"tool"`) не входят в LLM-агрегаты
  `calls`/токенов/моделей/провайдеров.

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

### Мастер настройки и API-ключи
`ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K]
[--reasoning-effort minimal|low|medium|high|xhigh|max] [--lang en|ru] [--yes]` пишет настройки в
`<каталог настроек>/ares.db` и печатает путь к базе (файл `.env` не создаёт и не обновляет). Непустой
`--api-key` (или ключ, введённый в интерактивном мастере) сохраняется зашифрованным (привязка к машине) в
таблице именованных ключей `provider_keys` как активная запись `default` для пресета провайдера,
сопоставленного `providers.MatchIn` по действующим provider/base URL (иначе провайдер `custom`);
legacy-строки `AI_API_KEY`/`ARES_API_KEY` удаляются. Пустой ввод ключа (Enter) оставляет текущий ключ,
который читается из активного сохранённого ключа; `--api-key ""` или `-` в мастере очищает его: удаляются
все сохранённые именованные ключи этого провайдера (и legacy-строки). Сводка показывает ключ
«задан/не задан» по активному сохранённому ключу. База настроек с сохранёнными именованными ключами, но
без строк `settings`, не считается ненастроенной для стартового мастера. Приоритет ключей в рантайме
(env `AI_API_KEY`/`ARES_API_KEY` > активный сохранённый именованный ключ > `KeyEnv` провайдера), детали
шифрования и менеджеры ключей в TUI/web — в [config.md](config.md) «API-ключи (именованные,
зашифрованные)». `ares doctor --json` сообщает `config.has_api_key` (истинен при явном env-ключе, ИЛИ
сохранённых активных ключах корзины endpoint'а — сопоставленного пресета или `custom`, проверка наличия без
расшифровки, база не создаётся, ИЛИ непустой env `KeyEnv` сопоставленного пресета; повреждённый
сохранённый ключ тоже даёт true, пока разрешение в рантайме не упадёт с ошибкой).

Ошибки запросов LLM показывают фактический целевой URL: к ошибкам не-2xx HTTP-ответов, сетевым ошибкам,
таймаутам/отмене и ошибкам чтения тела добавляется `(url: <безопасный URL>)` (конечный URL после
HTTP-редиректов из `resp.Request.URL`, иначе URL запроса). URL всегда санитизируется через
`security.MaskURLSecrets`: userinfo (`user:pass@` → `***@`), секретные query-параметры (`key`, `api_key`,
`apikey`, `api-key`, `token`, `access_token`, `auth_token`, `authorization`, `password`, `secret`, `sig`,
`signature`) и все секреты `security.Redact` (зарегистрированные ключи, env-секреты) маскируются;
несекретные query-параметры вроде `api-version` остаются видимыми. Пример: `LLM: HTTP 401 Unauthorized:
Authentication Fails... (request_id: ...) (url: https://api.deepseek.com/chat/completions) (проверьте
ключ AI_API_KEY; ...)`.

### Пробные сборки (`ares trial`)
`ares trial status|build|start|rollback` работает с тестовым бинарником `bin/ares-trial(.exe)` и файлом
состояния `bin/ares-trial.json` (рабочий `bin/ares(.exe)` этими четырьмя командами не изменяется; см.
[evolution.md](evolution.md) про пробный запуск). Поля состояния/отчёта включают `session_id`
(записывается тулом `self_trial` `build`/`start` из `ToolContext.SessionID`), `accepted_at` и
`reworked_at`; фазы — `none` (нет файла состояния), `built`, `running`, `failed`, `rolled_back`,
`accepted`, `reworked`; текстовый вывод (`trial.Format`) и `status` показывают эти поля/фазы и
локализованные заметки. На старте TUI рабочего бинарника (`ares` / `ares tui`) CLI вызывает
`trial.Cleanup` до запуска TUI: устаревшие тестовые бинарники и файлы состояния завершённых фаз
(`accepted`/`reworked`/`rolled_back`/`failed`) удаляются best-effort; активные фазы (`built`/`running`),
живой записанный PID и процесс, запущенный из самого тестового бинарника, не трогаются. Основные Go-API
`trial.Accept(ctx, rootDir)` и `trial.Rework(ctx, rootDir)` (merge/push/пересборка и доработка/очистка) не
представлены как подкоманды `ares trial`; в TUI они доступны через стартовый выбор пробной сборки
(«Принять изменения» / «Тестировать» / «Отправить на доработку» — полноэкранный диалог, в построчном
режиме приглашение `[1]/[2]/[3]`; при успехе Accept/Rework TUI запрашивает плавный перезапуск в рабочий
бинарник с `ARES_OPEN_SESSION`) и команду `/evolution` (release: новая сессия «Эволюция АРЭС»; пробная
сборка: открывает записанную сессию эволюции, при отсутствии — ошибка `tui.evolution.noSession`); см.
[tui.md](tui.md) и [evolution.md](evolution.md). Новая пробная сборка также предлагается для плавного
перезапуска после хода рабочего TUI (полноэкранный диалог подтверждения; в построчном режиме —
одноразовое уведомление).
`trial.Accept` пересобирает рабочий бинарник через `go build` в `bin/ares.new(.exe)` и затем прогоняет
**smoke-гейт** кандидата в изолированном временном окружении (`--version`, `roles --json`, `doctor
--json`, fail-fast, без сети) до `updater.ReplaceFile`; любой провал удаляет `bin/ares.new`, оставляет
старый `bin/ares(.exe)` нетронутым и фазу состояния `built` (см. [evolution.md](evolution.md)).
`ARES_OPEN_SESSION=<id сессии>`: старт TUI (полноэкранный и построчный режимы) открывает эту сессию, если
она существует и primary-capable (`IsPrimaryRole`; транскрипт загружается, лишняя пустая сессия не
создаётся, `autoTitle=false`); неизвестный/чужой/subagent-овый id молча откатывает к обычному старту.
Запросы плавного перезапуска, записанные TUI (`tui.RequestRestart`), CLI запускает после выхода TUI
(когда терминал восстановлен) через `restart.Launch`; ошибка запуска печатает `cli.error.restart` и
даёт exit 1.

### Оценка моделей (`ares eval`)

`ares eval [--agent <имя>] [--models <m1,m2,...>] [--repeats N] [--timeout-sec S] [--max-cost-usd X] [--out <файл>] [--json]`
прогоняет небольшой встроенный набор офлайн-проверяемых сценариев на выбранных моделях и измеряет долю
прохождения, время, шаги, число LLM/инструментальных вызовов и реальную стоимость (USD) по записанному
usage. Это только CLI-подкоманда (не слэш-команда TUI; в TUI по-прежнему **14** встроенных команд).

- **`--agent <имя>`** (по умолчанию `worker`): любая настроенная (не отключённая) роль; роль запускается
  напрямую (не обязана быть primary). Набор сценариев выбирается автоматически по эффективным
  инструментам роли: роль с `edit`/`self_write`/`workspace_write` получает **4 кодовых сценария**
  (`code`), иначе **2 сценария ревью кода** (`review`).
- **`--models <m1,m2,...>`** (по умолчанию: текущая модель агента): спеки через запятую
  `preset/model[#effort]` (или просто `model` — сохраняет провайдера/endpoint базовой роли), разрешаемые
  `roles.ResolveModelSpec` до запуска любых прогонов (невалидный спек → локализованная ошибка, exit 1,
  ни одного вызова LLM). Ключи резолвятся через `Runtime.ResolveRoleAPIKey` (fail-closed резолвер ключей
  провайдеров). Цепочка `fallback` роли в прогонах eval отключается (`FallbackModels = nil`), чтобы
  измерялась ровно одна модель. Для реальных прогонов (без тестового fake LLM) модель, у провайдера
  которой `NeedsKey`, с пустым ключом падает до старта с `cli.eval.error.missingKey` (exit 1; только
  имена модели/провайдера, никогда сам ключ).
- **`--repeats N`** (по умолчанию `1`, диапазон `1..5`): число повторов каждого сценария на модель.
- **`--timeout-sec S`** (по умолчанию `180`, диапазон `10..900`): таймаут одного прогона (один сценарий
  одной модели в одном повторе). Прогон по таймауту получает `pass: false` и причину таймаута в `error`;
  остальные прогоны продолжаются.
- **`--max-cost-usd X`** (по умолчанию `0` — без лимита; конечное число `>= 0`): перед запуском каждого
  следующего прогона проверяется `total_cost_usd >= X` (при `X > 0`); при достижении лимита новые
  прогоны не запускаются, в отчёте `stopped_by_budget: true`, `planned_runs` содержит полное
  запланированное число прогонов, а `runs` — только выполненные (никаких фиктивных fail-строк). Отчёт
  печатается/пишется штатно, `ares eval` возвращает exit `0`.
- **`--out <файл>`**: атомарно записывает полный JSON-отчёт (создаёт недостающие родительские каталоги);
  ошибка записи → ошибка в stderr и exit `1` (stdout в этом случае остаётся пустым).
- **`--json`**: печатает в stdout только JSON-отчёт (ошибки идут в stderr).
- **`--help`**: локализованная краткая справка (`cli.eval.usage`). Невалидные аргументы, неизвестная или
  отключённая роль, невалидный `--models`, отсутствие ключа или Go toolchain — exit `1` до любых
  прогонов (ни одного вызова LLM).

**Сценарии.** Кодовые (`code`): `code_sum_range` (`SumRange` пропускает последний элемент),
`code_count_runes` (`CountSymbols` возвращает байты вместо рун), `code_max_negative` (`MaxIntVal`
инициализирует максимум нулём на отрицательных числах), `code_clamp_percent` (`ClampPercent` с
перепутанными границами). Ревью (`review`): `review_divzero` (`MeanInt` делит на ноль на пустом срезе),
`review_inverted_expiry` (`IsExpired` возвращает `now.Before(expiresAt)` вместо `After`).

Каждый прогон получает свою свежую временную папку (`<evalRoot>/run-NNN`) с копией файлов фикстуры
(`go.mod` (`module scen`) + `fix.go` для code, только `fix.go` для review); модель работает под
выбранной ролью с её системным промптом и инструментами. Кодовые сценарии оцениваются **только
настоящим `go test -count=1 ./...`**: скрытый `zz_verify_test.go` записывает харнесс **строго после**
завершения хода модели (модель его не видит и не может перезаписать до проверки), а `go test` идёт
офлайн (`GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, таймаут 120 с; общий кэш
сборки Go). Верификатор запускается только если ход завершился штатно (без ошибки прогона и таймаута).
Для кодовых сценариев нужен Go toolchain (иначе `cli.eval.error.goMissing`, exit 1 до прогонов). Промпты
задач просят модель править `fix.go` и не использовать git и `shell_exec`; оценка — только от
независимого верификатора. Сценарий ревью засчитывается, если (а) все файлы фикстуры на месте и не
изменены (нормализация CRLF→LF; удалённый файл считается изменением → `cli.eval.fixtureModified` в
`verifier_output`) и (б) финальный текст модели (`RunOutcome.Text`) содержит хотя бы один синоним из
каждой ожидаемой группы маркеров (регистронезависимо: имя функции + суть дефекта; нет группы →
`cli.eval.markersMissing` в `verifier_output`), а ход завершился без ошибки/таймаута.

**Изоляция.** Сессии, сообщения и usage всех прогонов пишутся в отдельный временный `storage.New` внутри
временного `evalRoot` (`os.MkdirTemp("", "ares-eval-*")`), который полностью удаляется при выходе:
пользовательский `dataDir` (сессии/сообщения/usage/задачи/снапшоты) не изменяется и не получает ни одной
сессии eval. Контекст инструментов каждого прогона прибит к папке сценария: `RootDir`, `WorkspaceDir`,
`WorkspaceDirs` = папка сценария, а ход явно задаёт `RunOptions.RootDir`, что **отключает
`upgradeRootDir`** (иначе не-repo `RootDir` мог бы на следующем ходе смениться на настоящий репозиторий
исходников АРЭС) и не мутирует `AgentSystem.Ctx` для других ходов; `DataDir` и `KnowledgeDir` контекста
инструментов указывают внутрь `evalRoot`. Политика разрешений в прогонах eval не применяется
(`Permissions: nil`: неинтерактивно, правило `ask` блокировало бы правки), при этом path guards
инструментов (`.git`/`.env*`, symlink-выходы, ограничение корнем) продолжают действовать внутри
временных папок. Сетевая детекция окна контекста провайдера не запрашивается (`ContextWindowLookup`
nil). Настройки и ключи читаются из обычных `settingsDir`/`provider_keys`/env; в пользовательский
`dataDir` ничего не пишется. Предел модели угроз: прогоны eval — не OS-песочница; модель, намеренно
злоупотребляющая `shell_exec` (есть в наборе инструментов роли), ограничена path guards инструментов и
временным workspace, а не контейнером.

**Отчёт (`version: 1`).** Верхний уровень: `version`, `created_at` (UTC RFC3339), `agent`, `kind`
(`code`/`review`), `repeats`, `max_cost_usd` (опускается при 0), `stopped_by_budget`, `planned_runs`,
`total_cost_usd`, `runs` (массив, `[]` когда пуст), `summaries` (массив). Элемент `runs`: `scenario`,
`kind`, `model_spec`, `provider`, `model`, `repeat` (с 1), `pass`, `duration_ms`, `steps`
(`RunOutcome.Steps`, 0 если ход упал до завершения), `llm_calls` (`UsageStats.Totals.Calls` — реальные
записанные вызовы LLM, включая ретраи), `tool_calls` (`UsageStats.ToolCalls`), `cost_usd`
(`UsageStats.Totals.CostUSD` — записанная стоимость изолированной сессии, включая сессии субагентов),
`stop_reason`, опциональные `error` (замаскировано `Redact`+`MaskURLSecrets`, усечено до ~600 рун) и
`verifier_output` (замаскированный/усечённый вывод `go test` или причина отказа проверки ревью для
неуспешного прогона, ~1500 рун; пусто при успехе). Элемент `summaries`: `model_spec`, `total` (реально
выполненные прогоны — меньше запланированного при остановке по бюджету), `passed`, `pass_rate`
(**процент 0..100**: `100 * passed / total`, например `75` = 75%), `avg_duration_ms`, `total_cost_usd`,
`avg_steps`.

**Коды выхода.** `0` — отчёт сформирован (и записан в `--out`, если указан), даже если часть или все
прогоны имеют `pass: false` или бюджет остановил дальнейшие прогоны (неуспех модели — результат
измерения, а не сбой команды); `1` — ошибки аргументов/флагов, неизвестная/отключённая роль `--agent`,
невалидный `--models`, отсутствие API-ключа до старта, отсутствие Go toolchain для кодовых сценариев,
ошибка создания окружения или записи `--out`.

Пример:
```powershell
ares eval --agent worker --models deepseek/deepseek-chat,alibaba/qwen4-max --repeats 2 --max-cost-usd 1.5 --out eval-report.json
ares eval --agent reviewer --json --out review-eval.json
```

### Конфигурация агентов (`agents.json`)
Набор агентов, агент по умолчанию, `model`/`thinking`, промпты, тулы и делегирование задаются
`agents.json` (поиск: `ARES_AGENTS_FILE` — обязан существовать, относительный путь — от каталога настроек →
`<каталог настроек>/agents.json` → `<ARES_DATA_DIR>/agents.json`; нет файла → встроенные агенты + legacy
`roles.json`). Встроенные (по порядку): `orchestrator_smart` (основной по умолчанию), `orchestrator`,
`build`, `plan`, `worker`, `reviewer`, `worker-very-smart`, `explore` (read-only субагент поиска, режим
`subagent`, не в переключателе основных агентов); env роли `ARES_<ROLE>_*` (например
`ARES_ORCHESTRATOR_SMART_MODEL`) > `agents.json` > legacy `roles.json` > встроенные дефолты.
Встроенные тулы поиска/правки `grep`, `glob` (только чтение, все роли включая `plan`/`reviewer`) и
`edit` (точечная замена в существующем файле; у `worker`/`worker-very-smart`/`build`, в коде запрещён
`isReadOnlyRole`-ролям `plan`/`reviewer` даже при явном `tools` в `agents.json`) входят в
`BuiltinToolNames`: явный `tools` в `agents.json` остаётся строгим allowlist и не подмешивает
интеграционные тулы.
`ares roles [--json]` печатает итоговый `mode` агента (строка `mode: … | provider: … | reasoning_effort:
…`, в JSON ещё `hidden`), источник, primary, модель/base URL/таймаут, тулы и делегирование. Сохранённая
роль сессии — это её агент; команда TUI `/agent` (или `Shift+Tab` в полноэкранном TUI) переключает его на
другого primary-capable агента и редактирует `model`/`thinking` агентов в `agents.json` (флага CLI/RPC для
смены агента существующей сессии нет). Полная схема,
примеры и валидация — в [config.md](config.md) «Агенты (`agents.json`)».

### Дополнительные флаги: `--tools`, `--session-dir`, `--models`, `--resume`

Общие флаги `ares run`, `ares rpc`, `ares tui` и `ares web` (значения: `--flag value` или `--flag=value`):
- `--tools <list>` — список имён зарегистрированных инструментов через запятую (принимаются встроенные,
  интеграционные и MCP-имена; пробелы вокруг элементов обрезаются, дубли удаляются с сохранением первого
  вхождения). Пустое значение или пустой элемент (`--tools=`, `shell_exec,`) — ошибка (`cli.error.flagValue`
  с упоминанием `--tools`). Флаг ограничивает ТОЛЬКО инструменты primary-capable роли запуска (собственной
  роли сессии при продолжении существующей primary-capable сессии, иначе `rt.Primary`): с `ToolsRestricted`
  (in-memory) эта роль получает РОВНО перечисленные инструменты в ПОРЯДКЕ ИХ ПЕРЕЧИСЛЕНИЯ (не в
  порядке реестра) с отключённым wildcard (`ToolsWildcard=false`). Не-встроенные инструменты — MCP
  (`mcp_*`) и инструменты интеграций — включаются ТОЛЬКО если перечислены; автоматического добавления
  всех не-встроенных инструментов у ограниченной роли нет (в отличие от обычных ролей). Остальные роли и
  делегированные субагенты не меняются (у них прежнее поведение: встроенные по списку роли,
  интеграционные/MCP автоматически, wildcard `"*"`). `delegate` допустим только если указан: `delegate` в
  списке включает делегирование и не попадает в список инструментов (иначе у роли запуска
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
  моделей»). Явный выбор — `/model <arg>`, `--model`, модели ролей/агентов (`agents.json`/`roles.json`/env) и ручной ввод «своя
  модель…» — не ограничивается.
- `ares tui --resume` (только TUI) — сразу при старте открыть выбор сессии: в полноэкранном режиме до первой
  отрисовки открывается пикер `/sessions` (без сессий — тот же пустой пикер, что у `/sessions`; выбор
  строки открывает меню действий, и стартовая сессия создаётся, только если не выбрано «Открыть сессию» —
  после отмены пикера или меню действий создаётся свежая активная сессия); в построчном
  режиме список сессий и подсказка печатаются до создания стартовой сессии; автоматически никакая сессия
  не выбирается и ход не запускается.

