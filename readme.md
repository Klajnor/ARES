# АРЭС

> **АРЭС** — Автономная рекурсивная эволюционирующая система (по-английски ARES — Autonomous Recursive Evolving System). Русская версия — ниже, английская — следом.

---

## АРЭС (Русский)

АРЭС (Autonomous Recursive Evolving System) — саморазвивающийся агентский помощник для рабочих задач:
почта, трекеры задач (Redmine и др.), анализ исходников (Git/SVN), работа с файлами задания вне
репозитория АРЭС, переносимое хранилище знаний, интеграции, которые агент пишет сам, и полный автопилот
самообновления (ветка эволюции → проверки → коммит → push → merge). Написан на Go: переносимый одиночный
бинарник без cgo и без зависимостей на машине пользователя (SQLite — чистый Go, `modernc.org/sqlite`).
За базис взяты базовые механизмы Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.),
переписанные на Go.

### Основа — Pi
- Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.) — базис АРЭС: его базовые механизмы
  переписаны с нуля на Go (без cgo; единственная сторонняя Go-зависимость проекта — pure-Go драйвер SQLite
  `modernc.org/sqlite`). Код Pi (он на TypeScript/Node.js) в АРЭС не
  используется — механизмы реализованы заново.
- Из Pi взяты и переписаны на Go: единый API для LLM (провайдеры `openai` OpenAI-совместимый и `anthropic`
  Anthropic Messages, потоковый вывод ответа через SSE (`stream: true` + событие `assistant_delta` до
  финального `assistant_text`), reasoning effort, таймаут запроса, учёт usage), агентный цикл с вызовом
  инструментов/событиями/лимитом шагов/субагентами и очередями steering/follow-up активного хода
  (дополнение в текущий ход и отложенные следующие сообщения), механизмы терминального интерфейса (дифференциальная
  отрисовка экрана с синхронизированными обновлениями, alt-screen/raw-режим/bracketed paste, темы
  dark/light/mono с `NO_COLOR` и truecolor, ширины рун и перенос по словам, многострочный редактор,
  подсказки слеш-команд, модальные диалоги, минимальный markdown, очистка недоверенного вывода), JSONL-
  хранилище сессий как дерево записей (у записей `id`/`parent_id`, активная ветка через `leaf_id`,
  совместимость с прежним форматом из голых сообщений, compaction-записи, `/fork` и `/clone`), сжатие
  контекста (ручное `/compact [инструкции]` и автоматическое при приближении к окну модели), режим потока
  событий в JSON (`ares run --mode json`) и RPC-режим (`ares rpc`, JSONL-
  команды `prompt`/`abort`/`get_state`/`new_session`/`shutdown`), навыки (skills: поиск `SKILL.md` в
  пользовательском каталоге `<каталог настроек>/skills` и проектных `<workspace>/.ares/skills`,
  `<workspace>/.agents/skills`, объявление в системном промпте, загрузка по запросу тулом `skill_read`,
  доступным всем ролям) и шаблоны промптов (`.md`-файлы из `<каталог настроек>/prompts` и
  `<workspace>/.ares/prompts` доступны как слеш-команды TUI с подстановкой `$1`..`$N`, `$@`/`$ARGUMENTS`,
  `${1:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}`).
- Всё остальное в АРЭС — собственное: роли и делегирование (`roles.json`), задачи и проекты, хранилище
  знаний, самообновление/ветки эволюции, интеграции, веб-интерфейс, настройка Go SDK/проверка готовности
  пересборки, пробные сборки.
- Честно о не портированном из Pi: расширения/пакеты, MCP, OAuth-вход, мультипровайдерский каталог
  моделей и навигация по ветвям `/tree` внутри сессии (ветвление сделано через `/fork` и `/clone`).

### Возможности
- **Роли и оркестрация**: `orchestrator` планирует и делегирует через `delegate`, `worker` и
  `worker-very-smart` правят код/файлы и запускают проверки, `reviewer` проверяет и принимает работу.
  У субагентов чистый контекст, своя сессия, своя модель/провайдер и свой лимит шагов.
- **Настраиваемые роли**: `roles.json` (пример — `roles.example.json`) переопределяет тулы, промпты,
  модели, провайдеров, reasoning effort, `llm_timeout`, `can_delegate`/`delegate_to`, `max_delegation_depth`,
  `max_steps`, `primary`; поддерживаются новые роли и `replace_defaults`. `ares roles [--json]` показывает
  итоговый `llm_timeout` роли.
- **Провайдеры LLM**: OpenAI-совместимый API (`openai`: DeepSeek, OpenAI, Ollama, другой URL) и
  Anthropic Messages API (`anthropic`). Ключ опционален: без ключа запросы идут без заголовка
  авторизации (удобно для Ollama и локальных endpoint'ов). Выбор модели — `ARES_MODEL` (default
  `deepseek-flash`), per-role env, `roles.json`, флаги `run --model/--provider`. Reasoning effort:
  `low|medium|high` (`ARES_REASONING_EFFORT` / per-role): для OpenAI — поле `reasoning_effort`, для
  Anthropic — `thinking {type:"enabled", budget_tokens}`. Таймаут LLM-запроса (включая чтение тела ответа):
  `ARES_LLM_TIMEOUT` / `ARES_<ROLE>_LLM_TIMEOUT` / `llm_timeout` в `roles.json` (секунды, default 120).
- **Потоковые ответы**: и OpenAI-совместимый, и Anthropic-клиенты запрашивают ответ потоком (SSE,
  `text/event-stream`, `stream: true`) и отдают текст дельтами (`ChatStream`/`StreamLike`, `StreamDelta`);
  агентный цикл шлёт событие `assistant_delta` (секреты маскируются) до итогового `assistant_text`. Ответ
  ассистента выводится вживую в полноэкранном TUI и веб-интерфейсе; headless `run --mode text` печатает
  итоговый ответ как раньше (`--mode json` и RPC-события включают `assistant_delta`). Если провайдер
  проигнорировал `stream` и вернул обычный JSON, ответ разбирается как обычно.
- **Дерево сессий и ветвление**: записи JSONL сессии хранят `id`/`parent_id` и тип (`message`/`compaction`);
  активная ветка определяется `leaf_id` сессии (история для модели — цепочка от листа к корню). Старые JSONL
  из голых сообщений читаются без миграции (цепочка `legacy-<n>`). `/fork` создаёт новую сессию с копией
  ветки до выбранного сообщения пользователя (полноэкранный TUI), `/clone` — копию всей активной ветки в
  новую сессию (оба режима TUI). Исходная сессия и её записи не изменяются.
- **Сжатие контекста (compaction)**: `/compact [инструкции]` вручную в TUI и автоматически перед ходом
  агента, когда оценка «system prompt + история» (≈1 токен на 4 руни) превышает
  `ContextWindow − CompactReserve`. Сводка генерируется LLM и сохраняется compaction-записью в том же
  дереве; в последующих запросах старые сообщения заменяются этой сводкой, оригиналы записей остаются в
  файле. Последние `CompactKeepTokens` токенов истории сохраняются. Настройки: `ARES_CONTEXT_WINDOW`
  (default 128000), `ARES_COMPACT_RESERVE` (16384), `ARES_COMPACT_KEEP_TOKENS` (20000). Ошибка
  автосжатия не роняет ход.
- **Мастер подключения**: если база настроек пуста (и нет непустого legacy `.env`), АРЭС в терминале
  спрашивает язык, провайдера, base URL, модель, ключ (можно пропустить) и reasoning effort и пишет
  настройки в SQLite-базу `~/.ares/ares.db` (`%USERPROFILE%\.ares\ares.db` на Windows; каталог настроек
  переопределяется `ARES_HOME`). В неинтерактивном режиме — ошибка с подсказкой `ares setup`. Команда
  `ares setup` работает интерактивно или флагами (`--provider`, `--base-url`, `--model`, `--api-key`,
  `--reasoning-effort`, `--lang`, `--yes`), пишет в ту же базу и показывает её путь; `.env` команда больше
  не создаёт и не обновляет. Старый `.env` из каталога настроек (затем из корня АРЭС) один раз
  импортируется в пустую базу, после чего `.env` игнорируется; переменные окружения процесса (`AI_API_KEY`,
  `ARES_*`) по-прежнему приоритетнее сохранённых в базе значений. Очистка ключа: `--api-key ""` (или `-`
  в мастере; Enter — оставить текущий) удаляет из базы и `AI_API_KEY`, и алиас `ARES_API_KEY`; прочие
  сохранённые настройки не затрагиваются. Credentials в URL маскируются в выводе (`ares roles`, сводка
  setup, ошибки `web_fetch`/LLM); в запросах URL остаётся сырым.
- **Workspace**: `ares run "<задача>" --workspace <dir>` (или `ARES_WORKSPACE`; по умолчанию cwd) —
  рабочая папка задания по умолчанию, отдельная от репозитория АРЭС. Тулы `workspace_list/read/write` и
  `shell_exec` работают в ней и в остальных разрешённых workspace сессии; выход за пределы/через
  symlink/junction запрещён; запись в `.git`, `.env*` и каталоги данных запрещена.
- **Проекты и задачи**: реестр проектов (`ares projects add <имя> --path <dir> [--path <dir>...]
  [--description ...]`, `list [--json]`, `show`, `remove`; `$ARES_DATA_DIR/projects.json`), задачи
  (`$ARES_DATA_DIR/tasks/<id>.json`, `source` = `manual`/`file`/интеграция, `source_ref`,
  привязанные проекты, статус, связанные сессии). `ares run --task-file <path>` читает текст задачи из
  файла, `--project <имя>` (можно повторять) привязывает проекты, без `--project` проект с путём,
  равным workspace, привязывается автоматически; приоритет workspace: `--workspace`/`ARES_WORKSPACE` >
  сохранённые эффективные workspace сессии (явные workspace + пути проекта/задачи) > первая папка первого
  проекта > cwd. Задача и её проекты (с путями) попадают в промпт всех ролей; тулы
  `projects_list`, `project_get`, `task_current`, `task_set_projects` (переназначить/отвязать проекты),
  `task_set_status({status:"open"|"in_progress"|"done"})` (статус текущей задачи, для субагента — задачи
  корневой сессии; reviewer — только чтение, тула нет). Промпты orchestrator/worker/very-smart требуют
  помечать задачу `in_progress` в начале и `done` после приёмки reviewer/успешного завершения; для
  HTML/JS/UI/3D-задач worker/very-smart/reviewer обязаны проверять реальное поведение в headless-браузере
  через `shell_exec` (Edge/Chrome `--headless`: консоль, DOM, рендер/скриншот), если браузер доступен.
- **Рабочие каталоги сессии, проекты и избранное**: у сессии есть явные `workspaces` (список
  абсолютных каталогов; их может быть несколько, в том числе из разных VCS/репозиториев). Новая сессия
  (`run`, TUI, веб-API `POST /api/sessions`, RPC `new_session`) запоминает начальный workspace. Тулы
  `workspace_list/read/write` и `shell_exec` работают во всех
  эффективных workspace сессии (те же защиты: `.git`, `.env*`, каталоги данных, выход через
  symlink/junction запрещён); субагенты наследуют workspace родителя; дополнительные workspace
  перечислены в системном промпте. Эффективные workspace = явные `workspaces` сессии + пути
  привязанного проекта (`project`) + пути проектов её задачи (дедупликация). Для существующей сессии
  явный `--workspace` или непустой `ARES_WORKSPACE` становится workspace по умолчанию хода и первым
  элементом эффективного списка, а сохранённые workspace сессии (явные + пути проекта/задачи)
  добавляются после него как дополнительные корни (дедупликация); без явного флага/env побеждают
  сохранённые эффективные workspace сессии, а workspace рантайма — только фолбэк, если у сессии их
  нет. Проект — заранее
  настроенный именованный набор каталогов (`projects.json`); избранные каталоги
  (`$ARES_DATA_DIR/favorites.json`) добавляются в избранное и быстро привязываются к сессии
  (`--favorite <dir>` — каталог из уже добавленных в избранное).
  В метаданных сессии (`sessions/<id>.json`) хранятся `workspaces` и `project`.
- **Связь с задачей трекера и поиск сессий**: сессию можно привязать к задаче трекера — она хранится
  как задача с `source` (имя трекера/интеграции) и `source_ref` (внешний id/URL) через
  `SetSessionTrackerTask`; задача с тем же `source`+`source_ref` переиспользуется; отвязка или
  перепривязка сессии убирает её из `session_ids` старой задачи, сама задача остаётся. Поиск сессий:
  по workspace (точный путь или сессии, чей эффективный workspace лежит внутри
  указанного каталога), по проекту (подстрока без учёта регистра в именах эффективных проектов), по
  задаче (подстрока без учёта регистра в id/заголовке/`source`/`source_ref`/описании связанной задачи);
  комбинация фильтров — И, сортировка как у списка сессий.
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
  токены/время/модели/провайдеров/усилия по сессии и субагентам (снимок на момент вызова; для итогового
  отчёта промпты требуют запрашивать его в конце и указывать время снимка); headless `run` печатает
  итоговую сводку.
- **TUI**: `ares` без аргументов (или `ares tui [--workspace <dir>] [--project <имя>]... [--line]
  [--theme dark|light|mono]`) — два режима: полноэкранный в стиле pi на настоящем терминале и построчный
  (line) как фолбэк для пайпов/файлов и по `--line`/`ARES_TUI=line`; primary-роль, события
  по ролям/делегированию/тулам, живой вывод ответа ассистента по `assistant_delta` в полноэкранном режиме
  (line-режим печатает итоговый ответ), сводка usage после хода, команды `/help`, `/new`, `/sessions`,
  `/use <id>`, `/knowledge [запрос]`, `/projects`, `/project [имя|none]`, `/workspace [add|rm <dir>]`,
  `/favorite [add|rm <dir>]`, `/task <source> <ref> [заголовок...]` (`none` — отвязать),
  `/sessions [--workspace <dir>] [--project <имя>] [--task <запрос>]`, `/compact [инструкции]`, `/clone`,
  `/fork` (только полноэкранный режим), `/quit` (Ctrl+C/Ctrl+D); `/fork` и `/clone` переключают на новую сессию; во время
  хода ввод доступен в режиме `queue` (сообщения в очередь, следующие ходы запускаются автоматически) или
  `steer` (дополнение агенту в текущий ход), режим переключается Ctrl+Enter; цвета
  только в реальном терминале и без `NO_COLOR`; первое сообщение новой сессии создаёт задачу (source
  `manual`).
  Клавиши, флаги и переменные полноэкранного режима — в разделе «Полноэкранный TUI (в стиле pi)» ниже.
- **Веб-интерфейс**: `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <имя>]...`
  (по умолчанию `http://127.0.0.1:5887`, только локальный интерфейс без авторизации). SPA встроена в
  бинарь (`//go:embed`, без CDN, тёмная адаптивная тема, en/ru), API: `/api/health`, `/api/sessions[...]`,
  SSE-чат `/api/sessions/:id/messages`, поиск `GET /api/sessions?workspace=&project=&task=` (поля
  сессии `workspaces`/`project`; детали сессии отдают `effective_workspaces`/`effective_projects` и
  `task`), read-only `/api/knowledge[/:id]`, `/api/projects`, `/api/task`.
  Ответ ассистента выводится вживую по событиям `assistant_delta`, финальный `assistant_text` заменяет
  накопленный текст.
  Security-заголовки (`nosniff`, `X-Frame-Options`, CSP `default-src 'self'`), неверный метод → 405 с
  `Allow`, заголовок сессии редактируется и ограничивается по длине. Корректная остановка по
  Ctrl+C/SIGTERM; обрыв клиента отменяет ход, но не роняет сервер.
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
- **Инструменты**: `self_*`, `workspace_*`, `knowledge_*`, `projects_list`/`project_get`/`task_current`/
  `task_set_projects`/`task_set_status`, `shell_exec`, `web_fetch` (HTTP(S) GET, 20 с, 10 редиректов, до 2 МБ, усечение по
  `max_chars`), `usage_stats`, `go_sdk`, `evolution_setup`, `integrations_list`, `delegate`.
- **JSON-поток событий и RPC**: `ares run --mode text|json` (`text` по умолчанию; `json` печатает события
  хода в stdout как строгий JSONL: строку сессии `session`, события и при сбое одну терминальную запись
  `{"type":"error","role":...,"message":...}` — в том числе для ранних ошибок, до/без какого-либо события;
  диагностика и мастер идут в stderr). `ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>]
  [--model <m>] [--provider openai|anthropic]` — RPC-режим с JSONL-командами `prompt`, `abort`, `get_state`,
  `new_session`, `shutdown` (события — также JSONL; `abort` отвечает после фактической остановки текущего
  хода; `new_session` редактирует секреты и ограничивает заголовок по длине, как веб-интерфейс;
  `get_state` возвращает `{session_id, title, model, provider, workspace, is_streaming}`). В поток событий
  входят и `assistant_delta` (до финального `assistant_text`), остальное без изменений.
- **Навыки (skills)**: `SKILL.md` рекурсивно ищутся в `<каталог настроек>/skills` (пользовательские) и
  `<workspace>/.ares/skills`, `<workspace>/.agents/skills` (проектные; проектный навык перекрывает
  пользовательский с тем же именем), симлинки/junction пропускаются; навыки объявляются в системном
  промпте и загружаются по запросу тулом `skill_read` (доступен всем ролям).
- **Шаблоны промптов**: прямые `.md`-файлы из `<каталог настроек>/prompts` и `<workspace>/.ares/prompts`
  (проектный перекрывает пользовательский с тем же именем; симлинки/junction и файлы больше 256 КБ
  пропускаются) доступны в TUI (и в полноэкранном, и в построчном режиме; видны в попапе подсказок и
  `/help`; встроенные команды имеют приоритет) как слеш-команды с подстановкой аргументов `$1`..`$N`,
  `$@`/`$ARGUMENTS`, `${1:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}`.
- **Интеграции**: новый `.go` файл в `integrations/` с `func init() { RegisterTool(...) }` и/или
  `RegisterPrompt(...)`; компилируется в бинарь, контракт — `integrations/README.md`.
- **i18n**: `ARES_LANG` (`en` по умолчанию, `ru`); локализованы CLI, TUI, мастер, веб-интерфейс и его
  API-ошибки, `doctor`/`setup-go`, события headless, ошибки валидации конфигурации/ролей и дефолтные
  системные промпты ролей (английские — основные, русские — перевод). Пользовательский `system_prompt`
  не переводится.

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
go run ./cmd/ares web                           # веб-интерфейс: http://127.0.0.1:5887
go run ./cmd/ares doctor                        # диагностика (Go SDK, git, конфиг, роли)
go run ./cmd/ares setup-go                      # скачать/настроить Go SDK (~/.ares/go, версия из go.mod)
go run ./cmd/ares setup-src                     # скачать исходники АРЭС в ~/.ares/src
go run ./cmd/ares roles                         # роли: источник, модели, тулы, делегирование
go run ./cmd/ares sessions list                 # поиск сессий по workspace/проекту/задаче
go run ./cmd/ares favorites add C:\work\repo    # добавить каталог в избранное
go run ./cmd/ares version                       # версия/коммит/Repository/Upstream
go run ./cmd/ares --help

powershell -File scripts/build.ps1              # → bin\ares.exe с версией/происхождением
```
Флаги `run`: `--session <id>`, `--workspace <dir>`, `--model <m>`, `--provider openai|anthropic`,
`--task-file <path>`, `--project <name>` (повторяемый), `--mode text|json` (`text` по умолчанию, `json` —
события в JSONL-потоке); `ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>] [--model <m>]
[--provider openai|anthropic]` — JSONL RPC-режим (`prompt`/`abort`/`get_state`/`new_session`/`shutdown`).
Проекты: `ares projects add|list|show|remove`.
Сессии и избранное: `ares sessions list [--workspace <dir>] [--project <имя>] [--task <запрос>] [--json]`,
`ares sessions show <id> [--json]`, `ares sessions attach <id> [--workspace <dir>]... [--favorite <dir>]...
[--project <имя>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]]`,
`ares sessions detach <id> [--workspace <dir>]... [--project] [--task]`,
`ares favorites add|remove|list [--json]`.
TUI: `ares` / `ares tui [--workspace <dir>] [--project <имя>] [--line] [--theme dark|light|mono]`; веб:
`ares web [--port <n>] [--host <h>]` (по умолчанию `127.0.0.1:5887`; локальный интерфейс без авторизации).

### Полноэкранный TUI (в стиле pi)
Включается сам на настоящем терминале (alt-screen, raw-режим, скрытый курсор, bracketed paste); на
пайпах/файлах и в тестах остаётся построчный режим.
- **Режим и тема**: `--line` или `ARES_TUI=line` — построчный режим, `ARES_TUI=full|auto` — разрешить
  полноэкранный (неизвестное значение трактуется как `auto`); `--theme dark|light|mono` или `ARES_THEME`
  (`dark` по умолчанию), непустой `NO_COLOR` принудительно включает `mono`; truecolor при `COLORTERM`
  с `truecolor`/`24bit`, иначе 256-цветная палитра.
- **Экран**: шапка (`АРЭС v<версия> · провайдер/модель · workspace · сессия`), транскрипт с прокруткой,
  попап подсказок, рамка редактора с приглашением `› `, футер с подсказкой по клавишам/описанием команды и
  статусом последнего действия; кадр выводится синхронно (`ESC[?2026h/l`), перерисовываются только
  изменившиеся строки, полная перерисовка — при изменении размера окна и по Ctrl+L. Размер окна
  опрашивается не чаще раза в 400 мс (на Unix это fork+exec `stty`), а на низком терминале редактор и
  попап подсказок сжимаются, чтобы кадр помещался в высоту окна. Самый компактный кадр занимает 6 строк
  (шапка, строка транскрипта, рамка редактора в 3 строки и футер): при высоте окна 6 строк и больше кадр
  помещается целиком, а в окне ниже 6 строк он обрезается по высоте.
- **Подсказки слеш-команд**: ввод `/` открывает попап (фильтр по префиксу и fuzzy-подпоследовательности,
  до 8 строк); Up/Down — выбор, Tab или Enter — подставить (Enter при открытом попапе не отправляет
  сообщение), Esc — закрыть; для `/use` подсказываются id сессий, для `/knowledge` — id заметок; в футере
  показывается описание выбранной команды.
- **Клавиши**: Enter — отправить · Shift+Enter — перенос строки (в терминалах без расширенного ввода —
  Ctrl+J) · Ctrl+Enter — переключить режим отправки во время хода («в очередь» / «дополнение агенту»;
  текущий режим и статус показаны в футере) · Tab — дополнить · Esc — закрыть
  попап / отменить ход · PgUp/PgDn — прокрутка · стрелки, Home/End — курсор (Up/Down на первой/последней
  строке — история ввода) · Ctrl+A/Ctrl+E — начало/конец текста · Ctrl+U — очистить · Ctrl+K — удалить до
  конца строки · Ctrl+W — удалить слово · Ctrl+L — перерисовать · Ctrl+C — отменить ход, иначе очистить
  непустой ввод, иначе подтвердить выход · Ctrl+D — выход (в том числе из открытого диалога).
  Alt+Enter не используется (на Windows он открывает полноэкранный терминал).
- **Ввод во время хода (queue/steer)**: пока агент работает, ввод не блокируется. В режиме `queue`
  («в очередь», по умолчанию) отправленное сообщение встаёт в очередь как пользовательское и
  автоматически запускается следующим ходом после завершения текущего (в том числе после отмены;
  сообщения, не успевшие попасть в завершившийся ход, не теряются и становятся следующими ходами).
  В режиме `steer` («дополнение агенту») сообщение вставляется в идущий ход: после текущего
  ответа/инструментов агент видит его и продолжает работу (семантика steering/follow-up). Встроенные
  слеш-команды (`/quit`, `/new`, `/compact` и т.п.), набранные во время хода, не ставятся в очередь и не
  отправляются агенту как текст: показывается статус «идёт ход», а ввод остаётся в редакторе; шаблоны
  промптов и обычный текст ставятся в очередь (`queue`) или отправляются агенту (`steer`). Во время
  `/compact` ввод по-прежнему занят: отправка показывает статус «идёт ход». Текущий режим и число
  сообщений в очереди показывает футер.
- **Настройка режима**: `ARES_QUEUE_MODE` = `queue` (по умолчанию) | `steer`; хранится в базе настроек
  SQLite (`~/.ares/ares.db`), переменная окружения важнее сохранённого значения; Ctrl+Enter переключает
  режим и сохраняет его в базу; неизвестное значение → `queue`.
- **Терминал и ввод**: при старте полноэкранный TUI включает расширенный ввод (kitty keyboard protocol
  disambiguate + xterm modifyOtherKeys), чтобы различать Shift+Enter и Ctrl+Enter; терминалы без
  поддержки молча игнорируют эти последовательности, и остаётся Enter/Ctrl+J.
- **Диалоги**: модальные окна поверх кадра (по центру, ширина `min(терминал − 4, 72)`, не выше
  `терминал − 2` строк; остальной кадр остаётся видимым); пока диалог открыт, он забирает всё управление.
  Список с фильтром: печать — в фильтр (fuzzy по названию и описанию), Backspace, Up/Down, PgUp/PgDn,
  Home/End, Enter — выбрать, Esc — отмена, счётчик «N/M» и строка «ничего не найдено» при пустом
  результате. Подтверждение: две кнопки (`Нет` слева и выбрана по умолчанию), Left/Right/Tab — переключить,
  Enter — подтвердить, Esc — отмена, y/n — быстрый ответ. Справка/заметка/проект: прокрутка
  PgUp/PgDn/стрелки/Home/End, Enter или Esc — закрыть. На диалоги переведены `/help`, `/sessions`, `/use` без
  аргумента, `/knowledge` (список и поиск → заметка), `/projects` (список → детали), `/new` при активной
  сессии, `/fork` (выбор сообщения пользователя для копии ветки) и Ctrl+C при пустом вводе («Выйти из
  АРЭС?»; в открытом диалоге Ctrl+C = Esc).
- **Ход агента**: спиннер и подсказка «выполняется» в футере; Esc/Ctrl+C отменяют ход, приложение остаётся
  живым; ответ ассистента выводится вживую по `assistant_delta` и по завершении показывается с минимальным
  markdown (заголовки, списки, блоки кода, инлайн-код, `**жирный**`); usage-сводка печатается после хода;
  вывод слеш-команд и ошибок идёт в транскрипт. `/compact [инструкции]` сжимает историю текущей сессии,
  `/clone` копирует активную ветку в новую сессию.
- **Гигиена вывода**: текст модели, результатов инструментов, событий, заметок и проектов очищается перед
  выводом — в кадр проходят только SGR-последовательности (цвета темы), остальные escape-последовательности
  (очистка экрана, перемещение курсора, OSC) удаляются, управляющие символы заменяются пробелом; вставка в
  редактор чистится так же, поэтому чужой вывод не может очистить экран или сдвинуть курсор.

### Конфигурация (база настроек и окружение)
Настройки хранятся в SQLite-базе `~/.ares/ares.db` (`<каталог настроек>/ares.db`, на Windows
`%USERPROFILE%\.ares\ares.db`; функция `config.SettingsDBPath`), таблица `settings(key TEXT PRIMARY KEY,
value TEXT NOT NULL)`; пакет `internal/settings`, драйвер `modernc.org/sqlite` (чистый Go, без cgo).
Файл `ares.db` (в нём ключ API) — то, что стоит сохранять/копировать при бэкапе настроек. При загрузке
переменные окружения процесса (`AI_API_KEY`, `ARES_*`) важнее значений из базы. Старый `.env` (сначала
`<каталог настроек>/.env`, затем `.env` корня АРЭС; значения каталога настроек приоритетнее) один раз
импортируется в базу, пока в таблице `settings` нет строк; дальше `.env` игнорируется, а `ares setup` его
не создаёт и не обновляет. `roles.json` по-прежнему обычный файл, каталоги `data`/`knowledge` не изменились.

См. `.env.example` (справочник имён переменных окружения). Ключевые переменные: `AI_API_KEY` (или `ARES_API_KEY`; необязателен),
`ARES_PROVIDER` (`openai`|`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`,
`ARES_MAX_TOKENS` (8192), `ARES_REASONING_EFFORT` (`low|medium|high`), `ARES_LLM_TIMEOUT` (секунды, 120),
`ARES_CONTEXT_WINDOW` (128000), `ARES_COMPACT_RESERVE` (16384), `ARES_COMPACT_KEEP_TOKENS` (20000),
`ARES_LANG` (`en`|`ru`),
`ARES_<ROLE>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT/_LLM_TIMEOUT`,
`ARES_HOME`, `ARES_DATA_DIR` (`<каталог настроек>/data`), `ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`),
`ARES_WORKSPACE`, `ARES_MAX_STEPS` (25), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`,
`ARES_PORT`, `ARES_HOST`, `ARES_TUI` (`line`|`full`|`auto`), `ARES_THEME` (`dark`|`light`|`mono`),
`ARES_QUEUE_MODE` (`queue`|`steer`, по умолчанию `queue`; хранится в `ares.db`, переключается Ctrl+Enter в TUI),
`ARES_SRC_DIR` (`<каталог настроек>/src`, т.е. `~/.ares/src`), `ARES_SRC_URL` (git URL/локальный путь
репозитория исходников АРЭС), `ARES_GO_SDK_DIR` (родитель каталога `go/` для Go SDK; по умолчанию —
каталог настроек, т.е. SDK ставится в `~/.ares/go`), `ARES_GO_DL_URL`, `ARES_GO_NO_PATH`.

Каталог настроек — `~/.ares` (`%USERPROFILE%\.ares` на Windows), переопределяется `ARES_HOME` (читается
только из окружения процесса, не из базы настроек и не из `.env`); относительные пути (`data`, `roles.json`,
устаревший `.env`) считаются от него. При запуске (CLI/TUI/web) отсутствующие в каталоге настроек `.env`,
`roles.json` и `data/` копируются туда из корня репозитория АРЭС; оригиналы не изменяются, при ошибке
переноса работа продолжается в корне репозитория. База настроек `ares.db` загружается при старте в
CLI/TUI/web (включая `--help`, чтобы `ARES_LANG` из неё влиял на справку); переменные окружения процесса
не перетираются.

### Роли (`roles.json`)
Ищется `ARES_ROLES_FILE` (обязан существовать; относительный путь — от каталога настроек), затем
`<каталог настроек>/roles.json`, затем `<ARES_DATA_DIR>/roles.json`. Без файла — встроенные роли. Поля роли:
`description`, `provider`, `model`, `base_url`, `api_key_env`, `reasoning_effort`, `llm_timeout` (секунды,
положительное целое), `system_prompt`, `tools` (список имён или `"*"`), `can_delegate`, `delegate_to` (`[]` = никому), `max_steps`;
верхний уровень: `primary`, `max_delegation_depth` (default 1), `replace_defaults`. Роли из файла
мерджатся со встроенными; новая роль требует `system_prompt` и `tools`. Пример — `roles.example.json`.

### Самообновление и форки
Эволюция идёт через ветку: `self_branch(create)` → правки (`self_write`) → `self_checks`
(`go build/vet/test`) → `self_commit` → приёмка reviewer → `self_push({target, branch})` →
`self_merge({branch, push_target})` (мердж в main/master через `--no-ff` и push). `target`:
`distribution` (откуда собран АРЭС), `origin`, `owner/repo`, git URL, `file://` или локальный путь.
Сборка с происхождением: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); без ldflags
Repository/Upstream/Version/Commit выводятся из git и `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`.
Пробный запуск новой сборки: `ares trial status|build|start|rollback` (или тул `self_trial`) — `build` собирает
тестовый бинарник `bin/ares-trial(.exe)` с провенансом и проверяет его (`--version`, `doctor --json`), `start`
запускает его отдельным процессом в новом окне консоли, `rollback` останавливает процесс и удаляет тестовый
бинарник. Рабочая сборка `bin/ares(.exe)` не затрагивается; состояние — `bin/ares-trial.json`.
Готовность к пересборке: исходники АРЭС — `~/.ares/src` (`ARES_SRC_DIR`), Go SDK — `~/.ares/go` (версия не
ниже директивы `go` из `go.mod`). Проверка и подготовка: тул `evolution_setup` (`status` / `install`),
`ares setup-src`, `ares setup-go`, `ares doctor`. При первом запросе на эволюцию агент проверяет готовность
и, если исходников или Go SDK нет, спрашивает у пользователя разрешение скачать их; скачивание — только
после явного согласия. После скачивания исходников АРЭС нужно перезапустить (или начать новую сессию) —
новый корень исходников подхватывается при следующем запуске.

### Документация и тесты
- `AGENTS.md` — правила для агентов (на английском).
- `changelog.md` — история изменений (RU + EN), `readme.md` — этот файл (RU + EN).
- Тесты: `go test ./...` (без сети: httptest, временные каталоги, локальные git/go).

### Лицензия
MIT — см. файл `LICENSE`. АРЭС основан на Pi (https://github.com/earendil-works/pi), также MIT,
© 2026 Earendil Inc.

---

## ARES (English)

ARES (Autonomous Recursive Evolving System) — in Russian: **АРЭС** (Автономная рекурсивная
эволюционирующая система) — is a self-evolving agent assistant for work tasks: email,
issue trackers (Redmine etc.), source analysis (Git/SVN), editing task files outside the ARES repository,
a portable knowledge store, agent-written integrations, and full self-update autopilot (evolution branch →
checks → commit → push → merge). Written in Go as a portable single binary: no cgo, no runtime dependencies
on the user machine (SQLite is pure Go, `modernc.org/sqlite`). It is built on the base
mechanisms of Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.), rewritten in Go.

### Based on Pi
- Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.) is the basis of ARES: its base
  mechanisms were reimplemented from scratch in Go (without cgo; the only third-party Go module is the
  pure-Go SQLite driver `modernc.org/sqlite`). No Pi code (Pi is
  TypeScript/Node.js) is used in ARES — the mechanisms are new Go implementations.
- Mechanisms taken from Pi and rewritten in Go: unified LLM API (OpenAI-compatible `openai` and Anthropic
  Messages `anthropic` providers, streaming responses via SSE (`stream: true` + `assistant_delta` events
  before the final `assistant_text`), reasoning effort, request timeout, usage accounting), the agent loop
  with tool calling/events/step limit/subagents and active-turn steering/follow-up queues (an addition to
  the current turn and deferred next messages), terminal UI mechanisms (differential screen rendering with
  synchronized updates, alternate screen/raw mode/bracketed paste, dark/light/mono themes with `NO_COLOR`
  and truecolor, rune width and word wrap, multiline editor, slash-command suggestions, modal dialogs,
  minimal markdown rendering, untrusted-output sanitization), JSONL session storage as an entry tree
  (`id`/`parent_id` per entry, active branch via `leaf_id`, compatibility with the old bare-message format,
  compaction entries, `/fork` and `/clone`), context compaction (manual `/compact [instructions]` and
  automatic when approaching the model window), the JSON event-stream
  mode (`ares run --mode json`) and the RPC mode (`ares rpc`, JSONL commands
  `prompt`/`abort`/`get_state`/`new_session`/`shutdown`), skills (`SKILL.md` discovery in
  `<settings dir>/skills` and the project dirs `<workspace>/.ares/skills`, `<workspace>/.agents/skills`,
  advertised in the system prompt, loaded on demand via the `skill_read` tool available to all roles) and
  prompt templates (`.md` files from `<settings dir>/prompts` and `<workspace>/.ares/prompts` available as
  TUI slash commands with `$1`..`$N`, `$@`/`$ARGUMENTS`, `${1:-default}`, `${@:-default}`, `${@:N}`,
  `${@:N:L}` substitution).
- Everything else in ARES is ARES's own: roles and delegation (`roles.json`), tasks and projects, the
  knowledge store, self-update/evolution branches, integrations, the web UI, Go SDK setup/rebuild
  readiness, trial builds.
- Honestly, what is NOT ported from Pi yet: extensions/packages, MCP, OAuth login, the multi-provider
  model catalog and in-session `/tree` branch navigation (branching is done via `/fork` and `/clone`).

### Features
- **Roles and orchestration**: `orchestrator` plans and delegates via `delegate`; `worker` and
  `worker-very-smart` edit code/files and run checks; `reviewer` reviews and accepts work. Subagents get
  a clean context, their own session, model/provider and step limit.
- **Configurable roles**: `roles.json` (example — `roles.example.json`) overrides tools, prompts, models,
  providers, reasoning effort, `llm_timeout`, `can_delegate`/`delegate_to`, `max_delegation_depth`, `max_steps`,
  `primary`; supports new roles and `replace_defaults`. `ares roles [--json]` shows each role's resolved
  `llm_timeout`.
- **LLM providers**: OpenAI-compatible API (`openai`: DeepSeek, OpenAI, Ollama, any URL) and Anthropic
  Messages API (`anthropic`). The API key is optional: without it requests go with no auth header (Ollama
  and local endpoints). Model selection: `ARES_MODEL` (default `deepseek-flash`), per-role env,
  `roles.json`, `run --model/--provider`. Reasoning effort `low|medium|high` (`ARES_REASONING_EFFORT` /
  per-role): OpenAI `reasoning_effort`, Anthropic `thinking {type:"enabled", budget_tokens}`. LLM request
  timeout (including body read): `ARES_LLM_TIMEOUT` / `ARES_<ROLE>_LLM_TIMEOUT` / `llm_timeout` in
  `roles.json` (seconds, default 120).
- **Streaming responses**: both the OpenAI-compatible and Anthropic clients request a streaming response
  (SSE, `text/event-stream`, `stream: true`) and emit text deltas (`ChatStream`/`StreamLike`, `StreamDelta`);
  the agent loop emits `assistant_delta` events (secrets redacted) before the final `assistant_text`. The
  assistant reply is shown live in the fullscreen TUI and the web UI; headless `run --mode text` prints the
  final reply as before (`--mode json` and RPC events include `assistant_delta`). If a provider ignores
  `stream` and returns plain JSON, the response is parsed as usual.
- **Session tree and branching**: session JSONL entries carry `id`/`parent_id` and a kind
  (`message`/`compaction`); the active branch is resolved via the session `leaf_id` (the model history is
  the chain from the leaf to the root). Old JSONL files with bare messages are read without migration
  (`legacy-<n>` chain). `/fork` creates a new session with a copy of the branch up to the chosen user
  message (fullscreen TUI), `/clone` copies the whole active branch into a new session (both TUI modes).
  The original session and its entries are never modified.
- **Context compaction**: manual `/compact [instructions]` in the TUI and automatic before an agent turn
  when the estimate of "system prompt + history" (≈1 token per 4 runes) exceeds
  `ContextWindow − CompactReserve`. The summary is produced by the LLM and stored as a compaction entry in
  the same tree; subsequent requests replace older messages with that summary while the original entries
  stay in the file. The last `CompactKeepTokens` tokens of history are kept. Knobs: `ARES_CONTEXT_WINDOW`
  (default 128000), `ARES_COMPACT_RESERVE` (16384), `ARES_COMPACT_KEEP_TOKENS` (20000). An auto-compaction
  error never fails the turn.
- **Setup wizard**: when the settings DB is empty (and there is no non-empty legacy `.env`), ARES in a
  terminal asks for language, provider, base URL, model, API key (may be skipped) and reasoning effort and
  writes settings to the SQLite DB `~/.ares/ares.db` (`%USERPROFILE%\.ares\ares.db` on Windows; the settings
  dir is overridden by `ARES_HOME`). Non-interactive mode fails with a hint to run `ares setup`. `ares setup`
  works interactively or with flags (`--provider`, `--base-url`, `--model`, `--api-key`,
  `--reasoning-effort`, `--lang`, `--yes`), writes to the same DB and prints its path; it no longer creates
  or updates `.env`. A legacy `.env` from the settings dir (then from the ARES repo root) is imported once
  into an empty DB and ignored afterwards; process environment variables (`AI_API_KEY`, `ARES_*`) still
  override stored settings. Key clearing: `--api-key ""` (or `-` in the wizard; Enter keeps the current key)
  deletes both `AI_API_KEY` and the `ARES_API_KEY` alias from the DB; other stored settings are preserved.
  URL credentials are masked in output (`ares roles`, setup summary, `web_fetch`/LLM errors); the URL stays
  raw in requests.
- **Workspace**: `ares run "<task>" --workspace <dir>` (or `ARES_WORKSPACE`; default cwd) is the default task
  folder, separate from the ARES repository. `workspace_list/read/write` and `shell_exec` operate there and
  in the session's other allowed workspaces; escapes and symlink/junction escapes are denied; writes to
  `.git`, `.env*` and data dirs are forbidden.
- **Projects and tasks**: project registry (`ares projects add <name> --path <dir> [--path <dir>...]
  [--description ...]`, `list [--json]`, `show`, `remove`; `$ARES_DATA_DIR/projects.json`) and tasks
  (`$ARES_DATA_DIR/tasks/<id>.json`: `source` = `manual`/`file`/integration, `source_ref`, linked projects,
  status, linked sessions). `ares run --task-file <path>` reads the task text from a file; `--project <name>`
  (repeatable) attaches projects; without `--project`, a project whose path equals the workspace is attached
  automatically. Workspace priority: `--workspace`/`ARES_WORKSPACE` > stored effective workspaces of the
  session (explicit workspaces + project/task paths) > first path of the first project > cwd.
  The task and its projects (with paths) are injected into every role's prompt; tools `projects_list`,
  `project_get`, `task_current`, `task_set_projects` (reassign/detach projects), `task_set_status({status:
  "open"|"in_progress"|"done"})` (current task; for subagents the root session task; reviewer has no such
  tool and is read-only). Prompts tell orchestrator/worker/very-smart to mark the task `in_progress` at the
  start and `done` after reviewer acceptance/successful completion; for HTML/JS/UI/3D tasks worker/very-smart/
  reviewer must verify real behavior in a headless browser via `shell_exec` (Edge/Chrome `--headless`:
  console errors, DOM, rendering/screenshot) when a browser is available.
- **Session workspaces, projects and favorites**: a session has explicit `workspaces` (a list of absolute
  directories; several are allowed, possibly from different VCS/repositories). A new session (`run`, TUI,
  web API `POST /api/sessions`, RPC `new_session`) persists its initial workspace. `workspace_list/read/write`
  and `shell_exec` operate inside all effective
  workspaces of the session (same protections: `.git`, `.env*`, data dirs, symlink/junction escapes
  denied); subagents inherit the parent's workspaces; additional workspaces are listed in the system
  prompt. Effective workspaces = explicit session `workspaces` + paths of the linked project (`project`)
  + paths of the linked task's projects (deduped). For an existing session, an explicit `--workspace` or
  non-empty `ARES_WORKSPACE` becomes the run's default workspace and the first entry of the effective
  list, with the session's stored workspaces (explicit + project/task paths) added after it as additional
  roots (deduped); without the explicit flag/env the stored effective workspaces win, and the runtime
  workspace is only a fallback when the session has none. A project is a preconfigured named set of
  directories
  (`projects.json`); favorite directories (`$ARES_DATA_DIR/favorites.json`) can be favorited and quickly
  attached to a session (`--favorite <dir>` — a directory already in favorites). Session metadata
  (`sessions/<id>.json`) carries `workspaces` and `project`.
- **Tracker task link and session search**: a session can be linked to a task tracker task — stored as a
  task with `source` (tracker/integration name) and `source_ref` (external id/URL) via
  `SetSessionTrackerTask`; an existing task with the same `source`+`source_ref` is reused; detaching or
  relinking the session removes it from the old task's `session_ids` while the task itself stays. Session
  search: by workspace (exact path, or sessions whose effective workspace is inside the
  given directory), by project (case-insensitive substring of effective project names), by task
  (case-insensitive substring of linked task id/title/`source`/`source_ref`/description); filters combine
  with AND and results are sorted like the session list.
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
  tokens/time/models/providers/effort over the session and all subagents (a snapshot at call time; prompts
  require calling it at the very end for a final report and stating the snapshot time); headless `run`
  prints a summary.
- **TUI**: `ares` (or `ares tui [--workspace <dir>] [--project <name>]... [--line]
  [--theme dark|light|mono]`) — two modes: a pi-style fullscreen UI on a real terminal and the line-based
  chat as a fallback for pipes/files and with `--line`/`ARES_TUI=line`; primary role, events per
  role/delegation/tool, live assistant output from `assistant_delta` in the fullscreen mode (line mode
  prints the final reply), usage summary after each turn, commands `/help`, `/new`, `/sessions`, `/use <id>`,
  `/knowledge [query]`, `/projects`, `/project [name|none]`, `/workspace [add|rm <dir>]`,
  `/favorite [add|rm <dir>]`, `/task <source> <ref> [title...]` (`none` detaches),
  `/sessions [--workspace <dir>] [--project <name>] [--task <query>]`, `/compact [instructions]`, `/clone`,
  `/fork` (fullscreen only), `/quit`
  (Ctrl+C/Ctrl+D); `/fork` and `/clone` switch to the new session; while a turn runs, input stays available
  in `queue` mode (messages are queued and started automatically as the next turns) or `steer` mode (sent to
  the running agent turn), Ctrl+Enter toggles the mode; colors only on a real TTY without
  `NO_COLOR`; the first message of a new session creates a manual task. Keys, flags and environment
  variables of the fullscreen mode are described in the "Fullscreen TUI (pi-style)" section below.
- **Web UI**: `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]...` (default
  `http://127.0.0.1:5887`; local interface, no authentication). Embedded SPA (`//go:embed`, no CDN, dark
  responsive theme, en/ru), API: `/api/health`, `/api/sessions[...]`, SSE chat `/api/sessions/:id/messages`,
  search `GET /api/sessions?workspace=&project=&task=` (session fields `workspaces`/`project`; session
  detail returns `effective_workspaces`/`effective_projects` and `task`), read-only `/api/knowledge[/:id]`,
  `/api/projects`, `/api/task`. The assistant reply is rendered live
  from `assistant_delta` events and the final `assistant_text` replaces the accumulated text. Security headers (`nosniff`,
  `X-Frame-Options`, CSP `default-src 'self'`), wrong method → 405 with `Allow`, session title redacted
  and length-limited. Graceful shutdown on Ctrl+C/SIGTERM; client disconnect cancels the turn without
  crashing the server.
- **Diagnostics, rebuild and Go SDK**: `ares doctor [--json]` (Go SDK with `found`/`suitable`/`required`,
  git, masked config (JSON includes the settings DB path `settings_db`), roles, ARES sources, workspace,
  data dirs, settings dir, settings DB path, integrations, version; exit 1
  on critical problems: no suitable Go SDK/git/valid roles; missing sources are not critical — only a hint to
  run `ares setup-src`). `ares setup-go [--version <v>] [--dir <dir>] [--no-path] [--force] [--yes]`
  downloads the Go SDK from go.dev/dl with SHA256 verification, safe zip/tar.gz extraction via a temp dir
  (old install kept on failure), user PATH update on Windows without duplicates and instructions on
  Unix/`--no-path`. Go is detected exactly as in `evolve.Check`/`go_sdk`/`evolution_setup`: the first
  SUITABLE Go (PATH first, then standard locations incl. `~/.ares/go`), so after `ares setup-go` doctor no
  longer stays red because of an older Go in PATH. The ARES sources for self-evolution live in
  `~/.ares/src` (`ARES_SRC_DIR`; repository URL — `ARES_SRC_URL` → `ARES_GITHUB_REPO` → origin remote):
  `ares setup-src [--dir <dir>]` clones them there via `git clone` (idempotent: an existing ARES
  repository is left alone, a non-empty foreign dir is an error; the clone runs with `GIT_TERMINAL_PROMPT=0`
  into a temp sibling dir and is renamed to the target only after the `module ares` check). The Go SDK is
  installed into `~/.ares/go` by default (install dir — `ARES_GO_SDK_DIR` → `ARES_HOME` → `~/.ares`,
  binary `<dir>/go/bin/go(.exe)`; the previous `%USERPROFILE%\sdk` and `~/.ares/sdk` are only detected as
  legacy installations), and the required Go version comes from `go.mod`
  (the `go X.Y` directive, e.g. `1.27`; when ARES runs from a binary outside the repository — from the
  `go.mod` of the sources dir `~/.ares/src`): a suitable Go is never reinstalled, a found unsuitable one is
  replaced by installing the required branch (reinstalling over an existing one requires `--force`). Tool
  `evolution_setup({action:"status"|"install", component?})` checks rebuild readiness (`{ready, missing,
  sources{...}, sdk{...}}`) and downloads what is missing (`component`: `sources` | `sdk` | `all`, default
  `all`): `status` for all roles, `install` for orchestrator/worker/worker-very-smart (reviewer `status`
  only) and only after explicit user consent. Tool `go_sdk({action:"status"|"install", version?})` manages
  the Go SDK alone (`status` for all roles, `install` for the same roles, also after consent). The runtime
  prompt block of all roles carries a rebuild readiness line (sources, Go SDK, required version) and, when
  not ready, a rule to check readiness on the first evolution request and ask the user for permission to
  download what is missing.
- **Tools**: `self_*`, `workspace_*`, `knowledge_*`, `projects_list`/`project_get`/`task_current`/
  `task_set_projects`/`task_set_status`, `shell_exec`, `web_fetch` (HTTP(S) GET, 20 s, 10 redirects, up to 2 MB, truncated to
  `max_chars`), `usage_stats`, `go_sdk`, `evolution_setup`, `integrations_list`, `delegate`.
- **JSON event stream and RPC**: `ares run --mode text|json` (`text` is the default; `json` writes turn
  events to stdout as strict JSONL: a `session` line, events and, on failure, one terminal
  `{"type":"error","role":...,"message":...}` record — including for early errors before/without any event;
  diagnostics and the wizard go to stderr). `ares rpc [--workspace <dir>] [--project <name>]...
  [--session <id>] [--model <m>] [--provider openai|anthropic]` is an RPC mode with JSONL commands
  `prompt`, `abort`, `get_state`, `new_session`, `shutdown` (events are JSONL too; `abort` responds after
  the current turn has actually stopped; `new_session` redacts secrets and length-limits the title like the
  web UI; `get_state` returns `{session_id, title, model, provider, workspace, is_streaming}`). The event
  stream also includes `assistant_delta` (before the final `assistant_text`); everything else is unchanged.
- **Skills**: `SKILL.md` files are discovered recursively in `<settings dir>/skills` (user) and
  `<workspace>/.ares/skills`, `<workspace>/.agents/skills` (project; a project skill overrides a user skill
  with the same name), symlinks/junctions are skipped; skills are advertised in the system prompt and loaded
  on demand via the `skill_read` tool (available to all roles).
- **Prompt templates**: direct `.md` files from `<settings dir>/prompts` and `<workspace>/.ares/prompts`
  (a project template overrides a user one with the same name; symlinks/junctions and files over 256 KB are
  skipped) are available in the TUI (both fullscreen and line modes; shown in the suggestion popup and
  `/help`; builtin commands take priority) as slash commands with `$1`..`$N`, `$@`/`$ARGUMENTS`,
  `${1:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}` argument substitution.
- **Integrations**: a new `.go` file in `integrations/` with `func init() { RegisterTool(...) }` and/or
  `RegisterPrompt(...)`; compiled into the binary, contract in `integrations/README.md`.
- **i18n**: `ARES_LANG` (`en` default, `ru`); CLI, TUI, wizard, web UI and web API errors, `doctor`/
  `setup-go`, headless events, config/role validation errors and default role system prompts are localized
  (English primary, Russian translation). Client-provided `system_prompt` is never translated.

### Requirements
- Go 1.27 for building/development (on this machine: `C:\Program Files\Go\bin`, may be missing from PATH).
  The first build downloads the Go modules from `go.mod` (including `modernc.org/sqlite` and its indirect
  dependencies) into the module cache; the user machine needs no third-party dependencies — the resulting
  binary is portable, cgo-free and self-contained (the SQLite driver is pure Go).
  On a fresh machine without Go: `ares setup-go` (or the `go_sdk`/`evolution_setup` tool, action `install`)
  downloads and configures the Go SDK into `~/.ares/go` — the version from `go.mod` (SHA256 verified, added
  to the user PATH; a terminal restart may be needed). ARES itself also needs the sources in `~/.ares/src`
  for self-evolution (`ares setup-src` or the `evolution_setup` tool); `ares doctor` and role prompts report
  rebuild readiness, and downloads happen only after user consent.
- Windows PowerShell (primary platform) or any OS; the resulting `ares.exe` is a portable single binary; git
  for self-update.
- Network is needed only for real LLM calls, `web_fetch`, downloading the Go modules on the first build,
  downloading the Go SDK (`ares setup-go` / `go_sdk`) and downloading the ARES sources (`ares setup-src` /
  `evolution_setup`); tests run offline.

### Build and run
```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./...                                  # build all packages
go vet ./... ; go test ./...                    # checks
go run ./cmd/ares setup                         # LLM connection wizard (settings DB ~/.ares/ares.db)
go run ./cmd/ares                               # TUI chat (or: ares tui)
go run ./cmd/ares run "Check project status"    # headless run
go run ./cmd/ares web                           # web UI: http://127.0.0.1:5887
go run ./cmd/ares doctor                        # diagnostics (Go SDK, git, config, roles)
go run ./cmd/ares setup-go                      # download/configure the Go SDK (~/.ares/go, version from go.mod)
go run ./cmd/ares setup-src                     # clone the ARES sources into ~/.ares/src
go run ./cmd/ares roles                         # roles: source, models, tools, delegation
go run ./cmd/ares sessions list                 # search sessions by workspace/project/task
go run ./cmd/ares favorites add C:\work\repo    # add a directory to favorites
go run ./cmd/ares version                       # version/commit/Repository/Upstream
go run ./cmd/ares --help

powershell -File scripts/build.ps1              # → bin\ares.exe with version/provenance
```
`run` flags: `--session <id>`, `--workspace <dir>`, `--model <m>`, `--provider openai|anthropic`,
`--task-file <path>`, `--project <name>` (repeatable), `--mode text|json` (`text` is the default, `json` —
events as a JSONL stream); `ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>]
[--provider openai|anthropic]` is the JSONL RPC mode (`prompt`/`abort`/`get_state`/`new_session`/`shutdown`).
Projects: `ares projects add|list|show|remove`.
Sessions and favorites: `ares sessions list [--workspace <dir>] [--project <name>] [--task <query>] [--json]`,
`ares sessions show <id> [--json]`, `ares sessions attach <id> [--workspace <dir>]... [--favorite <dir>]...
[--project <name>] [--task-source <s> --task-ref <r> [--task-title <t>] [--task-desc <d>]]`,
`ares sessions detach <id> [--workspace <dir>]... [--project] [--task]`,
`ares favorites add|remove|list [--json]`.
TUI: `ares` / `ares tui [--workspace <dir>] [--project <name>] [--line] [--theme dark|light|mono]`; web:
`ares web [--port <n>] [--host <h>]` (default `127.0.0.1:5887`; local interface, no auth).

### Fullscreen TUI (pi-style)
Enabled automatically on a real terminal (alt-screen, raw mode, hidden cursor, bracketed paste); pipes, files
and tests keep the line-based mode.
- **Mode and theme**: `--line` or `ARES_TUI=line` selects the line-based mode, `ARES_TUI=full|auto` allows the
  fullscreen one (unknown values are treated as `auto`); `--theme dark|light|mono` or `ARES_THEME` (`dark` by
  default), a non-empty `NO_COLOR` forces `mono`; truecolor when `COLORTERM` contains `truecolor`/`24bit`,
  otherwise the 256-color palette.
- **Screen**: header (`ARES v<version> · provider/model · workspace · session`), scrollable transcript,
  suggestion popup, editor frame with the `› ` prompt, footer with key hints/command description and the last
  action status; frames are written as a synchronized update (`ESC[?2026h/l`), only changed rows are redrawn,
  a full redraw happens on resize and on Ctrl+L. The window size is polled at most every 400 ms (on Unix
  that is a fork+exec of `stty`), and on a short terminal the editor and the suggestion popup shrink so the
  frame fits the window height: the most compact frame is 6 rows (header, a transcript row, the editor frame
  with its two borders and an input row, and the footer), so a window of 6 rows or more always fits, while a
  lower window clips the frame.
- **Slash-command suggestions**: typing `/` opens the popup (prefix filter + fuzzy subsequence, up to 8 rows);
  Up/Down select, Tab or Enter accept (Enter with an open popup does not send the message), Esc closes; `/use`
  suggests session ids, `/knowledge` suggests note ids; the footer shows the selected command description.
- **Keys**: Enter send · Shift+Enter newline (Ctrl+J in terminals without enhanced input) ·
  Ctrl+Enter toggles the message-submission mode while a turn runs ("queue" / "steer"; the current mode
  and status are shown in the footer) · Tab complete · Esc close popup / cancel turn ·
  PgUp/PgDn scroll · arrows, Home/End move the cursor (Up/Down on the first/last row walk the input history) ·
  Ctrl+A/Ctrl+E start/end of text · Ctrl+U clear · Ctrl+K delete to line end · Ctrl+W delete word ·
  Ctrl+L redraw · Ctrl+C cancels a turn, else clears non-empty input, else asks to confirm the exit ·
  Ctrl+D exit (also from an open dialog). Alt+Enter is not used (on Windows it opens the fullscreen terminal).
- **Input while a turn runs (queue/steer)**: input is not blocked while the agent is working. In `queue`
  mode ("queue", the default) a submitted message is queued as a user message and starts automatically as
  the next turn after the current one finishes (also after cancel; messages that did not make it into the
  finished turn are not lost and become the next turns). In `steer` mode ("steer") the message is injected
  into the running agent turn: after the current assistant turn/tools the agent sees it and continues
  (steering/follow-up semantics). Built-in slash commands (`/quit`, `/new`, `/compact`, etc.) typed while a
  turn is running are not queued or steered as text: they show the "a turn is running" status and the input
  stays in the editor; prompt templates and ordinary text are queued (`queue`) or steered (`steer`). During
  `/compact` input stays busy: submitting shows the "a turn is running" status. The footer shows the current
  mode and the number of queued messages.
- **Mode setting**: `ARES_QUEUE_MODE` = `queue` (default) | `steer`; stored in the SQLite settings DB
  (`~/.ares/ares.db`), the environment variable overrides the stored value; Ctrl+Enter toggles the mode
  and persists it to the DB; an unknown value → `queue`.
- **Terminal input**: on startup the fullscreen TUI enables enhanced key reporting (kitty keyboard protocol
  disambiguate + xterm modifyOtherKeys) so Shift+Enter and Ctrl+Enter are distinguishable; terminals
  without support silently ignore these sequences, and Enter/Ctrl+J remain.
- **Dialogs**: modal windows over the frame (centered, `min(terminal − 4, 72)` wide, at most
  `terminal − 2` rows; the rest of the frame stays visible); an open dialog captures all input. Filterable
  list: typing filters (fuzzy over label and description), Backspace, Up/Down, PgUp/PgDn, Home/End, Enter
  selects, Esc cancels, an "N/M" counter and a "nothing found" row for an empty result. Confirmation: two
  buttons (`No` on the left, selected by default), Left/Right/Tab toggle, Enter confirms, Esc cancels, y/n
  answers instantly. Help/note/project: PgUp/PgDn/arrows/Home/End scroll, Enter or Esc closes. Dialogs are
  used by `/help`, `/sessions`, `/use` without an argument, `/knowledge` (list and search → note), `/projects`
  (list → details), `/new` with an active session, `/fork` (pick a user message to copy the branch up to)
  and Ctrl+C on an empty editor ("Exit ARES?"; inside a dialog Ctrl+C behaves as Esc).
- **Agent turn**: spinner and a "working" hint in the footer; Esc/Ctrl+C cancel the turn while the app stays
  alive; the assistant reply streams live from `assistant_delta` and is rendered with minimal markdown on
  completion (headings, lists, code blocks, inline code, `**bold**`); the usage summary is printed after the
  turn; slash commands and errors write into the transcript. `/compact [instructions]` compacts the current
  session history; `/clone` copies the active branch into a new session.
- **Output hygiene**: model text, tool results, events, notes and projects are sanitized before rendering —
  only SGR sequences (theme colors) reach the frame; other escape sequences (screen clear, cursor movement,
  OSC) are dropped and control characters become spaces; editor paste is cleaned the same way, so foreign
  output can neither clear the screen nor move the cursor.

### Configuration (settings DB and environment)
Settings live in the SQLite DB `~/.ares/ares.db` (`<settings dir>/ares.db`, on Windows
`%USERPROFILE%\.ares\ares.db`; `config.SettingsDBPath`), table `settings(key TEXT PRIMARY KEY, value TEXT
NOT NULL)`; package `internal/settings`, driver `modernc.org/sqlite` (pure Go, no cgo). `ares.db` (it holds
the API key) is the settings file to back up. Process environment variables (`AI_API_KEY`, `ARES_*`) override
stored settings. A legacy `.env` (first `<settings dir>/.env`, then the ARES repo root `.env`; settings dir
values win) is imported once into the DB while the `settings` table has no rows; afterwards `.env` is ignored
and `ares setup` neither creates nor updates it. `roles.json` stays a regular file; the `data`/`knowledge`
dirs are unchanged.

See `.env.example` (a reference of environment variable names). Key variables: `AI_API_KEY` (or `ARES_API_KEY`; optional), `ARES_PROVIDER`
(`openai`|`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192),
`ARES_REASONING_EFFORT` (`low|medium|high`), `ARES_LLM_TIMEOUT` (seconds, 120), `ARES_CONTEXT_WINDOW`
(128000), `ARES_COMPACT_RESERVE` (16384), `ARES_COMPACT_KEEP_TOKENS` (20000), `ARES_LANG` (`en`|`ru`),
`ARES_<ROLE>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT/_LLM_TIMEOUT`, `ARES_HOME`,
`ARES_DATA_DIR` (`<settings dir>/data`),
`ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`), `ARES_WORKSPACE`, `ARES_MAX_STEPS` (25),
`ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`, `ARES_PORT`, `ARES_HOST`, `ARES_TUI`
(`line`|`full`|`auto`), `ARES_THEME` (`dark`|`light`|`mono`), `ARES_QUEUE_MODE` (`queue`|`steer`, default
`queue`; stored in `ares.db`, toggled by Ctrl+Enter in the TUI), `ARES_SRC_DIR` (`<settings dir>/src`, i.e.
`~/.ares/src`), `ARES_SRC_URL` (git URL/local path of the ARES sources repository), `ARES_GO_SDK_DIR` (parent
of `go/` for the Go SDK; defaults to the settings dir, i.e. the SDK goes into `~/.ares/go`), `ARES_GO_DL_URL`,
`ARES_GO_NO_PATH`.

Settings dir — `~/.ares` (`%USERPROFILE%\.ares` on Windows), overridden by `ARES_HOME` (read from the process
env only, not from the settings DB or `.env`); relative paths (`data`, `roles.json`, legacy `.env`) resolve
against it. On startup (CLI/TUI/web) `.env`, `roles.json` and `data/` missing in the settings dir are copied
there from the ARES repo root; the originals are left untouched, and on an adopt error ARES keeps working in
the repo root. The settings DB `ares.db` is loaded at startup in CLI/TUI/web (including `--help`, so
`ARES_LANG` from it affects the help); existing process env is never overridden.

### Roles (`roles.json`)
Lookup: `ARES_ROLES_FILE` (must exist; relative paths from the settings dir) → `<settings dir>/roles.json`
→ `<ARES_DATA_DIR>/roles.json`; no file → built-in defaults. Role fields: `description`, `provider`, `model`,
`base_url`, `api_key_env`, `reasoning_effort`, `llm_timeout` (positive integer seconds), `system_prompt`,
`tools` (list of names or `"*"`), `can_delegate`, `delegate_to` (`[]` = nobody), `max_steps`; top level: `primary`, `max_delegation_depth`
(default 1), `replace_defaults`. File roles merge with built-ins; a new role requires `system_prompt` and
`tools`. Example — `roles.example.json`.

### Self-update and forks
Evolution goes through a branch: `self_branch(create)` → edits (`self_write`) → `self_checks`
(`go build/vet/test`) → `self_commit` → reviewer acceptance → `self_push({target, branch})` →
`self_merge({branch, push_target})` (merge into main/master with `--no-ff` and push). `target`:
`distribution` (where ARES was built from), `origin`, `owner/repo`, git URL, `file://` or local path.
Provenance build: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); without ldflags
Repository/Upstream/Version/Commit are derived from git and `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`.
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

### Documentation and tests
- `AGENTS.md` — agent rules (English).
- `changelog.md` — change history (RU + EN), `readme.md` — this file (RU + EN).
- Tests: `go test ./...` (offline: httptest, temp dirs, local git/go).

### License
MIT — see the `LICENSE` file. ARES is based on Pi (https://github.com/earendil-works/pi), also MIT,
© 2026 Earendil Inc.
