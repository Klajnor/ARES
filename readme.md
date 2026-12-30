# АРЭС

> **АРЭС** — Автономная рекурсивная эволюционирующая система (по-английски ARES — Autonomous Recursive Evolving System). Русская версия — ниже, английская — следом.

---

## АРЭС (Русский)

АРЭС — саморазвивающийся агентский помощник для рабочих задач: почта, трекеры задач (Redmine и др.),
анализ исходников (Git/SVN), работа с файлами задания, переносимое хранилище знаний, интеграции, которые
агент пишет сам, и полный автопилот самообновления (ветка эволюции → проверки → коммит → push → merge).
Написан на Go: переносимый одиночный бинарник без cgo и без зависимостей на машине пользователя
(SQLite — чистый Go, `modernc.org/sqlite`). За базис взяты базовые механизмы Pi
(https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.; пишется на TypeScript/Node.js), переписанные на Go.

Подробная документация: [docs/README.md](docs/README.md) (руководство пользователя RU/EN и справочник
разработчика на английском).

### Основа — Pi и OpenCode
- Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.) — базис АРЭС: его базовые механизмы
  переписаны с нуля на Go; код Pi не используется.
- OpenCode (https://opencode.ai, MIT) — образец для формата и UX конфигурации агентов: карта
  `agents.<id>`, `mode` (`primary`/`subagent`/`all`), модель `provider/model#variant`,
  системный промпт, `hidden`/`disabled`, `default_agent`, а также дух встроенных агентов `build`/`plan`;
  формат реализован в АРЭС самостоятельно (`agents.json`), код OpenCode не используется.
- Из Pi взяты и переписаны: единый API LLM (OpenAI-совместимый и Anthropic, SSE-стриминг, reasoning
  effort, таймауты, usage), агентный цикл с инструментами/субагентами/очередями steering/follow-up,
  параллельное выполнение инструментов и хуки вызовов/запроса/завершения хода, повторы временных ошибок
  и восстановление после переполнения контекста/`length`, ошибочные (не исполняемые) результаты
  инструментов при `length`/`max_tokens` с tool calls, механизмы терминального интерфейса
  (дифференциальная отрисовка, темы, редактор, слеш-подсказки, `@file`, `!command`, двойной Esc, Ctrl+G
  внешний редактор, диалоги, markdown, санитизация), JSONL-хранилище сессий как дерево записей
  (`/tree`, `/session fork`, `/session clone`, метки), сжатие контекста, JSON-поток событий (`run --mode json`), RPC-режим
  и флаги `run --continue/--fork/--name/--no-session`, skills, шаблоны промптов, меню провайдеров/моделей
  и настроек (`/settings`: «Провайдеры» — Подключиться/Список подключённых/Модели, «Агенты», «Модель по
  умолчанию» (пикер глобальной модели только из подключённых провайдеров и видимых моделей), «Fallback»
  (цепочка резервных моделей агента), лимиты;
  `/model`, `/thinking`, `models.json`, обновление моделей провайдера из `GET /models` в «Провайдеры» →
  «Модели»), пикер `/sessions`
  (`/sessions new`, `/sessions import`), импорт сессий Pi и OpenCode (`/sessions import`, `ares sessions
  import`), копирование `/session copy`, вложения изображений в сообщениях
  пользователя (png/jpeg/gif/webp, до 4 × 5 МиБ: `--image`, `@<path>`, веб-композер),
  контекстные файлы `AGENTS.md`, MCP-клиент по stdio и streamable HTTP (`mcp.json`,
  инструменты `mcp_<server>_<tool>`; только tools, без resources/prompts/sampling и legacy HTTP+SSE), пресет
  провайдера OpenCode Go (`opencode-go`, `OPENCODE_API_KEY`; обязательные заголовки `User-Agent:
  ares/<версия>` и `x-opencode-session: ses_<сессия>`).
- Не портировано из Pi: расширения/пакеты, OAuth-вход по подписке (вход только по API-ключу;
  пресеты и `models.json` — справочные данные), живой автообновляемый из сети мультипровайдерский
  каталог моделей (вместо него встроенный расширенный статичный каталог из снимка models.dev +
  `models.json` для своих провайдеров/моделей; свободный id вводится вручную), произвольные (custom)
  записи дерева сессий и отдельные usage-записи Pi (учёт usage — в `<session>.usage.jsonl`).
- Всё остальное в АРЭС — собственное: агенты и делегирование (`agents.json`, legacy `roles.json`), задачи и проекты, хранилище
  знаний, самообновление/ветки эволюции, обновление бинарника из GitHub-релизов (`ares update`),
  интеграции, веб-интерфейс, настройка Go SDK/готовность пересборки, пробные сборки.

### Возможности
- **Агенты и оркестрация** (8 встроенных агентов): `orchestrator_smart` (по умолчанию: планирует, делегирует,
  эскалирует; может точечно править файлы (`edit`) и запускать тесты/скрипты (`shell_exec`), но основную
  работу делегирует воркерам), `orchestrator` (простой; тоже может точечно править файлы и запускать
  тесты/скрипты, но основную работу делегирует), `build` (правит код и запускает проверки), `plan` (только чтение,
  составляет план), субагенты `worker`/`reviewer`/`worker-very-smart` и `explore` — быстрый read-only поиск
  по коду с компактным отчётом `путь:строка` (без `shell_exec`); `orchestrator_smart` может запускать
  несколько независимых read-only делегаций `explore` параллельно (до 4 одновременно; смешанные батчи и
  `ARES_TOOL_EXECUTION=sequential` — последовательно); агенты и их модели/thinking настраиваются в
  `agents.json` (legacy `roles.json` поддержан).
- **Провайдеры LLM**: OpenAI-совместимый API и Anthropic Messages API; встроенные пресеты — базовые
  (DeepSeek, OpenAI, Anthropic, OpenRouter, Google Gemini, Groq, Mistral, xAI, OpenCode Go, Ollama,
  LM Studio, custom) и расширенный статичный каталог из models.dev/Pi (Cerebras, Together, Fireworks,
  Hugging Face, NVIDIA, Baseten, DeepInfra, SiliconFlow, Alibaba/Qwen DashScope и Token Plan, Z.AI/Zhipu,
  Moonshot/Kimi, MiniMax, StepFun, Chutes, Requesty, Vercel AI Gateway и др.); свои провайдеры/модели и тонкая настройка
  через `models.json` (`headers`, `keyEnvs`, `maxTokensField`, `maxTokens`, `reasoning:false`/
  `noReasoningEffort`, `thinkingLevelMap`, `cost`, `disableReasoningEffort`, `bearerAuth`, `promptCaching`);
  стандартные env-ключи провайдеров (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`,
  `GEMINI_API_KEY`/`GOOGLE_API_KEY` и др.); уровни размышлений `minimal|low|medium|high|xhigh|max`;
  `max_tokens`/`max_completion_tokens` для OpenAI-совместимых (дефолт 16384, клампится лимитом модели,
  явный `ARES_MAX_TOKENS` важнее); prompt caching Anthropic (`cache_control` на system/последнем
  инструменте/последнем подходящем блоке последнего сообщения); локальная оценка цены запроса
  (`CostUSD`) по `cost` модели из каталога/`models.json`, если провайдер не вернул `usage.cost`;
  ограничение предлагаемых списков моделей `ARES_SCOPED_MODELS`/`--models`; ключ API опционален.
- **Именованные API-ключи провайдеров**: несколько ключей на провайдера с активным ключом, хранение
  в SQLite `ares.db` (`provider_keys`) в зашифрованном виде с привязкой к машине (DPAPI machine scope в
  Windows, AES-256-GCM по machine-id в остальных ОС); приоритет — env `AI_API_KEY`/`ARES_API_KEY` >
  активный сохранённый ключ корзины провайдера (`ProviderID` из `agents.json`/`models.json` или
  сопоставленный пресет/`custom`) > `KeyEnv`/`KeyEnvs`
  (`OPENCODE_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY` и др., только у сопоставленных
  пресетов); явный env-ключ важнее и в переопределениях роли; сохранённый ключ одного провайдера не
  подставляется роли другого провайдера/endpoint (пустой ключ вместо чужого), а `model_change` на другого
  провайдера пересчитывает ключ; `provider` в `agents.json` принимает и id провайдера (`alibaba` и др.);
  legacy-строка `AI_API_KEY` переносится автоматически; управление — `/settings` → «Провайдеры» (подменю
  «Подключиться» — ключ проверяется пробой ДО сохранения, при ошибке ничего не меняется, импорт
  `opencode.json` с превью и сохранением литеральных ключей только в `provider_keys`, ключи из `{env:VAR}`
  переносятся как `keyEnvs`, литеральные секретные заголовки (`authorization`/`api-key`/`api_key`/`token`/
  `secret`/`cookie`/`password` и др.) не пишутся в `models.json`; «Список подключённых» — только
  подключённые провайдеры: статусы без секретов, ключ, активный ключ, отключение только одного
  провайдера, модель в сессии, проверка подключения живым запросом с задержкой и безопасной ошибкой
  (учитывает `headers`/`bearerAuth` из `models.json`); «Модели» — скрытие/показ моделей только подключённых,
  маркер текущей модели по умолчанию и действие «сделать моделью по умолчанию»; подключение провайдера
  НЕ меняет уже настроенную дефолтную модель — сохраняется только ключ, шаг выбора модели пропускается),
  «Агенты» (модель/усилие агента — пикер только подключённых провайдеров и видимых моделей — и системный
  промпт агента: просмотр/редактирование/сброс; добавление и удаление агентов: мастер «+ Добавить агента…»
  (id, описание, режим, модель, системный промпт, инструменты-пресеты или ручной выбор, can_delegate) и
  «Удалить агента» для не-встроенных агентов (удаляется только запись в `agents.json`; роль только из legacy
  `roles.json` не удаляется — ошибка с подсказкой); с возвратом в `/settings`), «Модель по умолчанию» (глобальные
  `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` и уровень размышлений `ARES_REASONING_EFFORT`), «Fallback» (цепочка резервных моделей выбранного агента:
  добавить/удалить/переместить, до 8; в «Модели» — маркер `fallback (<агент>)` и действия
  «Добавить в fallback»/«Убрать из fallback»), `ares setup`, веб-API; `ares doctor`
  показывает наличие ключа (`has_api_key`).
- **Резервные модели (`fallback`)**: в `agents.json` у агента можно задать `"fallback": ["alibaba/qwen4-max", …]`
  (до 8 строк `"пресет/модель[#effort]"` или `"модель"`; редактируется в TUI `/settings` → «Fallback» и
  «Провайдеры» → «Модели» → «Добавить в fallback»/«Убрать из fallback»); при сбое основного провайдера (429/5xx/сеть/таймаут/
  401/402/403/404, нехватка денег/квоты: HTTP 402, `insufficient_balance`, `insufficient_quota`, `credit balance` и т.п.) после ретраев ход пробует кандидатов по порядку с key/endpoint каждого: кандидат на том же
  endpoint наследует ключ роли (включая `api_key_env`/`ARES_<ROLE>_API_KEY`), на другом — ключ своего бакета
  `ProviderID`/`KeyEnvList()` или глобальный `AI_API_KEY` (без ролевого env-ключа), без дублирования сообщения пользователя и без повтора после уже отправленных дельт
  стрима; успешный кандидат используется до конца хода, usage пишется на него, в событиях — `fallback`. Без
  `fallback` поведение прежнее.
- **Бюджет стоимости хода и авто-память знаний**: необязательный лимит цены хода в USD (`max_cost_usd`
  в `agents.json` или глобальный `ARES_MAX_COST_USD`; 0 = без лимита по умолчанию) — общий для
  корневого агента и делегированных субагентов, мягкая остановка между шагами с уведомлением в
  TUI/`ares run` (exit 2) и целой историей диалога. Системный промпт держит стабильный префикс под
  prompt cache провайдеров: волатильные строки хода (коммит/ветка, задача, статус эволюции) идут в
  конце после правил и `AGENTS.md`. Авто-память `knowledge` подмешивает до 3 релевантных заметок
  (локальный лексический поиск, ≤1500 символов) в справочный блок `<knowledge-context>` системного
  промпта корневого хода (не в историю; отключается `ARES_KNOWLEDGE_AUTO_CONTEXT=0`).
- **Снапшоты и откат правок файлов**: `edit`/`self_write`/`workspace_write` в ходе сессии сохраняют первое
  касание файлов (включая субагентов; кроме `--no-session`, файлы до 8 МиБ, до 20 чекпоинтов на сессию) в
  `<dataDir>/snapshots/`; в `/session` → «Откатить правки файлов…» (и в `/tree` у `user`-записи с
  чекпоинтом → «Откатить этот ход и файлы») можно вернуть файлы и ветку сессии к точке до хода — история в
  дереве сохраняется. Правки через `shell_exec`/MCP и внешние программы не отслеживаются. В полноэкранном
  TUI после правок показывается подсвеченный diff (`+`/`-`, `Ctrl+O` — полностью).
- **OpenCode Go**: подписка OpenCode Go (пресет `opencode-go`, ключ из `OPENCODE_API_KEY` как рантайм-fallback
  без записи в базу, или ключ, сохранённый в `/settings` → «Провайдеры» → «Подключиться»; base URL
  `https://opencode.ai/inference/go/openai/v1`, модель по
  умолчанию `kimi-k3`, статичный снимок Go-моделей); ключ — персональный ключ API OpenCode Console
  (`oc_sk_...`, API keys → Create API key, Expiration: Never, Models only), не OAuth-токен; АРЭС шлёт
  `User-Agent: ares/<версия>` и стабильный `x-opencode-session: ses_<сессия>` (в разговорах и пробах),
  а проба ключа сначала бесплатно проверяет `GET /inference/go/v1/usage` (401 — невалидный/истёкший/
  отозванный ключ, 403 — нет подписки Go) до chat-запроса.
- **Политика разрешений инструментов**: `/settings` → «Разрешения» — правила `allow`/`ask`/`deny` по
  инструменту/роли/`match` (`command` для `shell_exec`, `path` для файловых тулов; wildcard `*`/`?`,
  побеждает последнее подошедшее правило), `simple_only` для `shell_exec` против обхода `go test*; ...`,
  безопасный пресет (`self_reset` запрещён, простые go/git проверки разрешены, остальной shell спрашивает),
  `read_only_shell` для `reviewer`/`plan`/`explore`, разрешение «на эту сессию» в памяти (не перекрывает
  `deny`, не пишется в БД); пустая политика = всё как раньше. В полноэкранном TUI `ask` открывает диалог из
  трёх действий (Esc/Ctrl+C = запрет, сводка без секретов); в line/headless/RPC/web и у субагентов `ask`
  отклоняется сразу без зависаний. Число встроенных слэш-команд — 14.
- **TUI**: полноэкранный (pi-style) и построчный режимы, 14 встроенных команд — `/help` (команды и
  клавиши), `/sessions` (карточки сессий из 3 строк — название и время последней активности,
  проект/воркспейс/пути/задача, id и роль; поиск/переключение/`new`/`import`, переименование и удаление;
  `Ctrl+E` — меню «Данные сессии»: переименовать, проекты, воркспейсы),
  `/session` (сведения и управление: `name`, `project`, `workspace`, `task`, `clone`, `fork`, `compact`,
  `export`, `copy`), `/detail` (полная статистика сессии: токены и кэш, время LLM и инструментов, цена,
  если провайдер вернул; info-диалог, также `Alt+D`; работает и во время хода), `/tree`, `/project` (переключатель нескольких проектов сессии), `/workspace`
  (именованные воркспейсы, каталоги, `favorite`), `/knowledge`, `/model`, `/thinking`,
  `/agent` (выбор агента сессии, правка модели/размышлений и системного промпта агентов в `agents.json`, добавление
  и удаление агентов/субагентов (мастер «+ Добавить агента…» / «Удалить агента» для не-встроенных) и
  просмотр прав агента: тулы роли, ограничения, применимые правила политики и итоговые решения;
  в полноэкранном режиме также `Shift+Tab`), `/evolution` (сессия эволюции АРЭС: в release — новая, в пробной сборке —
  записанная сессия эволюции), `/settings` («Провайдеры» — подменю «Подключиться» (проверка ключа до
  сохранения, импорт из OpenCode), «Список подключённых» (статусы/ключи/отключение/проверка подключения/
  модель в сессии), «Модели» (скрытие/показ моделей, маркер и выбор модели по умолчанию, маркер
  `fallback (<агент>)` и действия «Добавить в fallback»/«Убрать из fallback»), «Агенты» —
  модель/усилие (только подключённые провайдеры и видимые модели), системный промпт агента
  (просмотр/редактирование/сброс), добавление агента мастером «+ Добавить агента…» и удаление
  не-встроенного агента («Удалить агента»), и просмотр прав агента с возвратом в `/settings`, «Модель по умолчанию» — пикер глобальной модели и уровня размышлений
  (только подключённые провайдеры и видимые модели), «Fallback» — цепочка резервных моделей агента
  (primary первым; добавление из подключённых/видимых моделей, вверх/вниз, удаление, до 8),
  «Разрешения» — политика allow/ask/deny с безопасным пресетом, менеджеры реестров
  «Проекты»/«Воркспейсы», язык, лимиты), `/quit`; старые команды (`/new`, `/import`, `/login`,
  `/logout`, `/copy` и др.) дают подсказку с новой формой; `@file`-подсказки, `!<команда>`, двойной Esc,
  Ctrl+G, шаблоны промптов, skills. Полноэкранный TUI поддерживает параллельные сессии: фоновые ходы
  продолжаются при переключении сессий, бейдж `● N running` в футере и маркер `● ` в `/sessions`,
  Ctrl+C/Esc отменяют только активный ход, выход отменяет все ходы (построчный режим — последовательный).
  В полноэкранном TUI `Ctrl+O` переключает подробный вывод инструментов (полные аргументы/результаты вместо
  свёрнутых), тул-блоки субагентов помечаются `[role]` (например `[worker]`/`[reviewer]`). Поиск по тексту
  транскрипта открывается `Ctrl+F` (вне диалогов, когда открыт диалог — работает его собственный `Ctrl+F`):
  строка поиска в футере со счётчиком `(k/N)`, Enter/↑/↓ — навигация по совпадениям, Esc/Ctrl+C/Ctrl+D
  закрывают только поиск, не отменяя ход и не выходя из АРЭС; 14 встроенных слэш-команд не меняются. В `ares run` и в
  построчном TUI `Ctrl+C` штатно отменяет контекст текущего хода и сохраняет уже сгенерированный текст
  ответа в историю сессии.
  Агент может задать вопрос через `ask_user`: блок вопроса и ответ в транскрипте сессии, бейдж `? M waiting`
  и маркер `? ` в `/sessions`, ответ — любой невстроенный ввод в том же ходе; с `options` открывается
  select-диалог вариантов (Enter — выбрать, Ctrl+E — дополнить, «✎ Свой ответ…»/Esc — свободный ввод);
  в line-режиме и headless инструмент возвращает ошибку (вопрос задаётся в финальном ответе). Переключатель сессий `Alt+S`
  (полноэкранный режим): ожидающие → выполняющиеся → недавние, текущая помечена, область «текущий
  проект/папка ↔ все» переключается `Ctrl+F`; `Ctrl+F` в диалогах выбора очищает фильтр и включает
  поиск; `←/→` в select- и info-диалогах листают длинные строки по горизонтали (шаг 8 колонок, `…` на
  скрытых краях, подсказка `←→ scroll`). После каждого хода печатается строка-итог usage (токены с кэшем, время LLM, время инструментов,
  цена если есть, модели). Контекстная справка по клавишам открывается `F1` или `Alt+7` в любом окне
  (основной экран, диалог, строка поиска) и при закрытии возвращает предыдущий диалог; при старте
  показываются ASCII-лого ARES и подсказка о справке, а проверка обновлений в полноэкранном TUI идёт в
  фоне (TUI открывается сразу) и при доступном обновлении предлагает обновиться.
- **Веб-интерфейс**: локальный SPA-чат с SSE, поиск/переименование/удаление сессий, панель настроек
  провайдера/модели/размышлений, Knowledge/Projects; защита от DNS rebinding (`Host` только loopback на
  loopback-бинде) и CSRF (`Origin` same-origin), на не-loopback бинде API закрыт Bearer-токеном
  (`ARES_WEB_TOKEN` или автосгенерированный, URL с `?token=`), статика открыта.
- **CLI и RPC**: `run` (в т.ч. `--continue`, `--fork`, `--name`, `--no-session`, `--mode json`),
  JSONL-протокол `rpc` (prompt/abort/state/messages/model/thinking/compact/clone/fork), `doctor`, `setup*`.
- **Сессии**: JSONL-дерево записей, ветки и метки, `model_change`/`thinking_level_change`, сжатие
  контекста, импорт/экспорт, поиск по workspace/проекту/задаче.
- **Изображения в сообщениях пользователя** (png/jpeg/gif/webp, до 4 × 5 МиБ): CLI `run --image <path>`,
  TUI `@<path>`, веб-кнопка прикрепления; хранятся в JSONL сессии и пересылаются модели (OpenAI-совместимые
  и Anthropic); текст-подпись обязателен, RPC и изображения в результатах инструментов пока не поддержаны.
- **Workspace, проекты и задачи**: несколько workspace и несколько проектов у сессии, реестры проектов и
  именованных воркспейсов (управление в `/settings` TUI: добавление, выбор папок файловым браузером,
  действия «добавить/удалить/изменить директорию» у проекта, пути, привязка воркспейсов,
  переименование с обновлением ссылок, архив вместо удаления используемых сущностей); проект задаётся
  явными путями и/или воркспейсами (`ares projects add ... [--workspace <имя>]...`, пути воркспейсов входят
  в проект), задачи, избранное, поиск сессий; жёсткие path-guards.
- **Хранилище знаний, skills, шаблоны промптов**, контекстные файлы `AGENTS.md`.
- **MCP**: клиент stdio и streamable HTTP (`~/.ares/mcp.json`, удалённые серверы с `url` и `headers`
  через `${ENV}`), инструменты `mcp_<server>_<tool>` для всех ролей без явного
  `tools` в `agents.json` (явный список — строгий allowlist с точными `mcp_*` и шаблонами `mcp_<prefix>*`);
  только tools (без resources/prompts/sampling, legacy HTTP+SSE и OAuth); ошибки конфигурации/серверов — предупреждения при старте.
- **Инструменты**: `self_*`, `workspace_*`, `shell_exec` (таймаут с `timeout_ms` в ошибке, вывод до 30 000
  символов, ограниченный буфер процесса ~4 МиБ и убийство группы процессов на Unix; `background: true`
  запускает длительную команду в фоне и возвращает `id`, не привязываясь к ходу), `shell_process`
  (`output`/`stop`: чтение логов и статуса фонового процесса с маскировкой секретов и остановка его
  дерева/группы; процессы переживают отмену хода и останавливаются при выходе АРЭС; доступен ролям с
  `shell_exec`, не `explore`; исключён в `ares eval`), `edit` (точечная
  замена в существующем файле; у `worker`/`worker-very-smart`/`build`/`orchestrator_smart`/`orchestrator`; `plan`/`reviewer`/`explore` запрещены в
  коде), `grep`/`glob` (поиск по коду без shell, все роли), чтение файлов страницами до 1000 строк/30 000
  символов с продолжением `start_line`; `edit`/`self_write`/`workspace_write` сохраняют права файла.
- **Самообновление**: ветки `evolution/<фича>`, `self_*`-инструменты (`self_push` не пушит `main`/`master` —
  только `self_merge`; `self_reset` запрещён на `main`/`master` — откат только в ветке эволюции), пробный запуск `self_trial`
  (состояние помнит `session_id`, `accepted_at`, `reworked_at`; ядро `Accept`/`Rework`/`Cleanup` — merge
  `--no-ff --no-commit`, проверки `go build/vet/test` до merge-коммита, откат при красных, пересборка
  `bin/ares(.exe)` до push ветки и `main`, доработка и очистка на старте; плавный перезапуск нового
  процесса с сохранением сессии через `ARES_OPEN_SESSION`), TUI-поток пробной сборки (`/evolution`,
  предложение перезапуска в новую пробную сборку после хода, стартовый выбор Accept/Test/Rework в пробной
  версии), релизы `v0.0.0.N` через теги и GitHub Actions,
  проверка готовности Go SDK/исходников. Перед заменой рабочего `bin/ares(.exe)` при принятии (`trial.Accept`)
  кандидат `bin/ares.new` проходит smoke-гейт в изолированном временном окружении: `--version`, `roles --json`
  и `doctor --json` (без сети, настроек и данных пользователя); при провале старый бинарник и фаза `built`
  остаются нетронутыми.
- **Оценка моделей (`ares eval`)**: встроенные офлайн-проверяемые мини-сценарии — правка кода (независимый
  `go test`-верификатор пишется после ответа модели) и ревью кода по маркерам найденного дефекта — с
  измерением процента прохождения, времени, шагов, LLM/инструментальных вызовов и стоимости USD по
  записанному usage; `--models`, `--repeats`, `--timeout-sec`, лимит бюджета `--max-cost-usd`, JSON-отчёт
  (`--out`, `--json`); сессии/usage/знания и рабочие папки полностью изолированы от пользовательских данных.
- **Самоперенастройка**: инструмент `self_config` — агент по запросу пользователя меняет `agents.json`
  и глобальные настройки (13 разрешённых ключей) после валидации схемы и живой проверки моделей, с откатом
  при ошибке; `plan`/`reviewer` — только `get`/`validate`; API-ключи не управляются.
- **Обновление из GitHub-релизов**: предложение обновления на старте TUI (полноэкранный диалог / запрос или
  уведомление в построчном; отключается `ARES_UPDATE_CHECK=0`), команда `ares update [--check] [--yes]`,
  проверка sha256 по `checksums.txt`, замена бинарника (нужен перезапуск); только публичные релизы.
- **i18n**: `ARES_LANG=en|ru` — локализованы CLI, TUI, мастер, веб, doctor, промпты ролей.

### Требования и быстрый старт
- Go 1.27 для сборки (на этой машине — `C:\Program Files\Go\bin`, может отсутствовать в PATH);
  готовый бинарник переносим, без cgo и внешних зависимостей. Сеть нужна только для LLM, `web_fetch`,
  загрузки Go-модулей при первой сборке, Go SDK (`ares setup-go`) и исходников (`ares setup-src`).
- Windows PowerShell (основная платформа) или другая ОС; git — для самообновления.

```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./... ; go vet ./... ; go test ./...
go run ./cmd/ares setup                         # мастер подключения LLM (база настроек ~/.ares/ares.db)
go run ./cmd/ares                               # полноэкранный/построчный TUI-чат (или: ares tui)
go run ./cmd/ares web                           # веб-интерфейс: http://127.0.0.1:5887
go run ./cmd/ares run "Проверь статус проекта"  # headless-прогон (роли/делегирование)
go run ./cmd/ares doctor                        # диагностика (Go SDK, git, конфиг, роли, исходники)
go run ./cmd/ares update --check                # проверить обновление из GitHub-релизов
go run ./cmd/ares --help
powershell -File scripts/build.ps1              # → bin/ares.exe с версией/происхождением (+ Windows VersionInfo: FileVersion/ProductVersion)
powershell -File scripts/release.ps1            # следующий тег релиза v0.0.0.N: создать и запушить
```

### Команды
| Команда | Назначение |
|---------|------------|
| `ares` / `ares tui [--workspace <dir>] [--project <имя>]... [--line] [--theme dark\|light\|mono] [--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]` | TUI-чат (полноэкранный или построчный) |
| `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <имя>]... [--tools <list>] [--session-dir <dir>] [--models <list>]` | локальный веб-интерфейс (`127.0.0.1:5887`) |
| `ares run "<задача>" [флаги]` | headless-прогон: `--session <id>` \| `--continue` \| `--fork <id>` \| `--no-session`, `--name <title>`, `--workspace <dir>`, `--model <m>`, `--provider openai\|anthropic`, `--task-file <path>` (или `ares run -` — задача из stdin), `--project <имя>` (повторяемый), `--mode text\|json`, `--tools <list>`, `--session-dir <dir>`, `--models <list>` |
| `ares rpc [--workspace <dir>] [--project <имя>]... [--session <id>] [--model <m>] [--provider openai\|anthropic] [--tools <list>] [--session-dir <dir>] [--models <list>]` | JSONL RPC-режим (stdin/stdout) |
| `ares sessions list\|show\|attach\|detach\|import` | просмотр/привязка/импорт сессий (workspace, проект, задача; Pi, OpenCode) |
| `ares projects add\|list\|show\|rename\|remove` | реестр проектов |
| `ares favorites add\|remove\|list` | избранные каталоги |
| `ares roles [--json]` | агенты/роли: режим, модели, инструменты, делегирование |
| `ares setup [флаги]` / `ares setup-go` / `ares setup-src` | мастер настроек, Go SDK (`~/.ares/go`), исходники (`~/.ares/src`) |
| `ares doctor [--json]` | диагностика; exit 1 при критичных проблемах |
| `ares eval [--agent <имя>] [--models <m1,m2,...>] [--repeats N] [--timeout-sec S] [--max-cost-usd X] [--out <файл>] [--json]` | офлайн-проверяемая оценка моделей: кодовые сценарии (настоящий `go test` после ответа) и ревью по маркерам; изолированные временные сессии и папки |
| `ares trial status\|build\|start\|rollback` | пробная сборка/запуск/откат |
| `ares update [--check] [--yes]` | обновление бинарника из GitHub-релизов (`--check` — только проверить) |
| `ares version` / `--version` | версия, коммит, Repository/Upstream |

Подробности: [CLI и RPC](docs/ru/cli-rpc.md) · [TUI](docs/ru/tui.md) · [Веб](docs/ru/web.md).

### Ключевые переменные окружения
`AI_API_KEY` (или `ARES_API_KEY`; опционален — явное переопределение сохранённых ключей), `ARES_PROVIDER` (`openai`|`anthropic`), `ARES_MODEL`
(`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192 для Anthropic; для OpenAI-совместимых — явный лимит ответа, по умолчанию 16384 с клампом по лимиту модели), `ARES_REASONING_EFFORT`
(`minimal|low|medium|high|xhigh|max`), `ARES_LLM_TIMEOUT` (секунды, 120), `ARES_LLM_RETRIES` (повторы временных ошибок, 2;
`0` отключает), `ARES_CONTEXT_WINDOW` (явное окно контекста; приоритет: окно из `GET <base>/models`
провайдера > явное > окно модели из справочника (встроенные пресеты + поле `context` в `models.json`)
> 128000), `ARES_MODEL_CONTEXT_DETECT` (`0`/`false`/`off`/`no` отключает
автоопределение окна у провайдера; по умолчанию включено), `ARES_COMPACT_RESERVE` (16384),
`ARES_COMPACT_KEEP_TOKENS` (20000), `ARES_LANG` (`en`|`ru`), `ARES_HOME` (`~/.ares`), `ARES_DATA_DIR`
(`<каталог настроек>/data`), `ARES_KNOWLEDGE_DIR`, `ARES_WORKSPACE`, `ARES_MAX_STEPS` (0 = без ограничения),
`ARES_MAX_COST_USD` (лимит стоимости хода в USD включая субагентов; 0 = без лимита по умолчанию;
`max_cost_usd` агента в `agents.json` важнее), `ARES_KNOWLEDGE_AUTO_CONTEXT` (`0`/`false`/`off`/`no` отключает
авто-подбор до 3 релевантных заметок знаний в блок `<knowledge-context>` системного промпта корневого хода;
по умолчанию включён),
`ARES_PORT` (5887), `ARES_HOST` (127.0.0.1), `ARES_WEB_TOKEN` (Bearer-токен веб-API; на loopback опционален, на не-loopback бинде при пустом значении генерируется случайный), `ARES_AGENTS_FILE`, `ARES_ROLES_FILE`, `ARES_QUEUE_MODE` (`queue`|`steer`),
`ARES_OPEN_SESSION` (TUI открывает указанную сессию при старте), `ARES_TOOL_EXECUTION` (`parallel`|`sequential`),
`ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE`
(`one-at-a-time`|`all`), `ARES_SRC_DIR` (`~/.ares/src`), `ARES_SRC_URL`, `ARES_GO_SDK_DIR`,
`ARES_GO_DL_URL`, `ARES_GO_NO_PATH`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`, стандартные env-ключи
провайдеров (`OPENCODE_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`,
`GEMINI_API_KEY`/`GOOGLE_API_KEY` и др. — рантайм-fallback через `KeyEnv`/`KeyEnvs` пресета, не
сохраняются в базу), `ARES_SCOPED_MODELS`
(шаблоны моделей через запятую для ограничения списков выбора), `ARES_UPDATE_CHECK` (`0`/`false`/`off`/`no`
отключает стартовую проверку обновлений в TUI), `ARES_STATUS_CONTEXT` (`0`/`false`/`off`/`no` скрывает
строку занятого контекста над футером полноэкранного TUI; по умолчанию включена), `ARES_MOUSE`
(`0`/`false`/`off`/`no` отключает мышь в полноэкранном TUI и возвращает нативное выделение текста;
по умолчанию включена), `ARES_UPDATE_API_URL`
(базовый адрес GitHub API для обновлений).

Настройки хранятся в SQLite-базе `~/.ares/ares.db` (переопределяется `ARES_HOME`); переменные окружения
процесса важнее базы; старый `.env` один раз импортируется в пустую базу. Полный список переменных,
`models.json`, `agents.json`, `roles.json`, `mcp.json`, приоритеты и детали — в [docs/ru/config.md](docs/ru/config.md).

### Документация
- [docs/README.md](docs/README.md) — оглавление.
- Руководство пользователя: [TUI](docs/ru/tui.md) · [CLI и RPC](docs/ru/cli-rpc.md) ·
  [Веб](docs/ru/web.md) · [Конфигурация](docs/ru/config.md) · [MCP](docs/ru/mcp.md) ·
  [Сессии](docs/ru/sessions.md) · [Самообновление](docs/ru/evolution.md).
- Для разработчиков (EN): [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) ·
  [testing](docs/en/testing.md).
- `AGENTS.md` — ключевые правила/инварианты (EN), `changelog.md` — история изменений (RU + EN).

### Лицензия
MIT — см. файл `LICENSE`. АРЭС основан на Pi (https://github.com/earendil-works/pi), также MIT,
© 2026 Earendil Inc.

---

## ARES (English)

ARES (Autonomous Recursive Evolving System; Russian: **АРЭС**) is a self-evolving agent assistant for work
tasks: email, issue trackers (Redmine etc.), source analysis (Git/SVN), editing task files, a portable
knowledge store, agent-written integrations, and full self-update autopilot (evolution branch → checks →
commit → push → merge). Written in Go as a portable single binary: no cgo, no runtime dependencies on the
user machine (SQLite is pure Go, `modernc.org/sqlite`). It is built on the base mechanisms of Pi
(https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.; written in TypeScript/Node.js), rewritten in Go.

Detailed documentation: [docs/README.md](docs/README.md) (user guide RU/EN and developer reference in
English).

### Based on Pi and OpenCode
- Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.) is the basis of ARES: its base
  mechanisms were reimplemented from scratch in Go; no Pi code is used.
- OpenCode (https://opencode.ai, MIT) is the inspiration for the agent configuration format and UX: the
  `agents.<id>` map, `mode` (`primary`/`subagent`/`all`), `provider/model#variant` model syntax, system
  prompt, `hidden`/`disabled`, `default_agent`, and the spirit of the built-in `build`/`plan` agents; the
  format is implemented by ARES itself (`agents.json`), no OpenCode code is used.
- Mechanisms ported from Pi: unified LLM API (OpenAI-compatible and Anthropic, SSE streaming, reasoning
  effort, timeouts, usage), agent loop with tools/subagents/steering & follow-up queues, parallel tool
  execution and tool/request/turn hooks, transient retries and overflow/`length` recovery, failed
  (non-executed) tool results for `length`/`max_tokens` finishes with tool calls, terminal UI
  mechanisms (differential rendering, themes, editor, slash suggestions, `@file`, `!command`, double-Esc,
  Ctrl+G external editor, dialogs, markdown, sanitization), JSONL session storage as an entry tree
  (`/tree`, `/session fork`, `/session clone`, labels), context compaction, JSON event stream (`run --mode json`), RPC mode
  and `run --continue/--fork/--name/--no-session` flags, skills, prompt templates, provider/model and
  settings menus (`/settings`: Providers — Connect/List/Models with refresh of provider models from
  `GET /models`, Agents, Default model (global default model and reasoning effort picker over connected providers and visible
  models), Fallback (per-agent backup model chain), limits; `/model`, `/thinking`, `models.json`), session
  picker `/sessions` (`/sessions new`, `/sessions import`), import of Pi and OpenCode sessions
  (`/sessions import`, `ares sessions import`), copy via `/session copy`, image attachments in
  user messages (png/jpeg/gif/webp, up to 4 × 5 MiB: `--image`, `@<path>`, web composer), workspace context
  files `AGENTS.md`, MCP client over stdio and streamable HTTP (`mcp.json`, tools
  `mcp_<server>_<tool>`; tools only — no resources/prompts/sampling, no legacy HTTP+SSE), OpenCode Go provider
  preset (`opencode-go`, `OPENCODE_API_KEY`; required `User-Agent: ares/<version>` and
  `x-opencode-session: ses_<session>` headers).
- NOT ported from Pi: extensions/packages, subscription OAuth login (API-key only; presets and
  `models.json` are lookup data), a live network-refreshed multi-provider model catalog (instead ARES ships
  an expanded static catalog generated from a models.dev snapshot plus `models.json` for custom
  providers/models; a free-form id can be typed), arbitrary (custom) session tree entries and Pi's separate
  usage entries (ARES keeps usage in `<session>.usage.jsonl`).
- Everything else is ARES's own: agents and delegation (`agents.json`, legacy `roles.json`), tasks and projects, the knowledge
  store, self-update/evolution branches, binary self-update from GitHub releases (`ares update`),
  integrations, the web UI, Go SDK setup/rebuild readiness, trial builds.

### Features
- **Agents and orchestration** (8 built-in agents): `orchestrator_smart` (default: plans, delegates,
  escalates; can make targeted edits (`edit`) and run tests/scripts (`shell_exec`) but delegates the main
  work to workers), `orchestrator` (simple; also can make targeted edits and run tests/scripts but delegates
  the main work), `build` (edits code and runs checks), `plan` (read-only planner),
  subagents `worker`/`reviewer`/`worker-very-smart` and `explore` — fast read-only code search with a
  compact `path:line` report (no `shell_exec`); `orchestrator_smart` can run several independent read-only
  `explore` delegations in parallel (up to 4 at once; mixed batches and `ARES_TOOL_EXECUTION=sequential`
  stay sequential); agents and their model/thinking are configured in `agents.json` (legacy `roles.json`
  supported).
- **LLM providers**: OpenAI-compatible API and Anthropic Messages API; built-in presets — original ones
  (DeepSeek, OpenAI, Anthropic, OpenRouter, Google Gemini, Groq, Mistral, xAI, OpenCode Go, Ollama,
  LM Studio, custom) and an expanded static catalog from models.dev/Pi (Cerebras, Together, Fireworks,
  Hugging Face, NVIDIA, Baseten, DeepInfra, SiliconFlow, Alibaba/Qwen DashScope and Token Plan, Z.AI/Zhipu,
  Moonshot/Kimi, MiniMax, StepFun, Chutes, Requesty, Vercel AI Gateway and more); custom providers/models and fine-tuning
  via `models.json` (`headers`, `keyEnvs`, `maxTokensField`, `maxTokens`, `reasoning:false`/
  `noReasoningEffort`, `thinkingLevelMap`, `cost`, `disableReasoningEffort`, `bearerAuth`, `promptCaching`);
  standard provider env keys (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`,
  `GEMINI_API_KEY`/`GOOGLE_API_KEY`, ...); thinking levels `minimal|low|medium|high|xhigh|max`;
  `max_tokens`/`max_completion_tokens` for OpenAI-compatible providers (default 16384, clamped by the model
  output limit, explicit `ARES_MAX_TOKENS` wins); Anthropic prompt caching (`cache_control` on system/last
  tool/last suitable block of the last message); local request cost estimate (`CostUSD`) from the catalog/
  `models.json` model `cost` when the provider does not return `usage.cost`; scoped model lists via
  `ARES_SCOPED_MODELS`/`--models`; the API key is optional.
- **Named provider API keys**: several keys per provider with one active key, stored in the SQLite
  `ares.db` (`provider_keys`) encrypted and machine-bound (DPAPI machine scope on Windows, AES-256-GCM keyed
  by the machine id elsewhere); precedence — `AI_API_KEY`/`ARES_API_KEY` env > active stored key of the
  provider bucket (`ProviderID` from `agents.json`/`models.json`, else matched preset or `custom`) >
  `KeyEnv`/`KeyEnvs` (`OPENCODE_API_KEY`, `DEEPSEEK_API_KEY`,
  `GEMINI_API_KEY`/`GOOGLE_API_KEY`, ...; matched presets only); an explicit env key also wins over role overrides;
  a stored key of one provider is never substituted for a role on another provider/endpoint (empty key
  instead), and a `model_change` to another provider re-resolves the key; `provider` in `agents.json` also
  accepts a provider id (`alibaba`, ...); the legacy `AI_API_KEY` row is migrated automatically;
  managed in `/settings` → "Providers": Connect (the key is probed BEFORE saving; on failure nothing changes;
  import of providers/models/keys from `opencode.json` with preview and literal keys stored only in
  `provider_keys`; `{env:VAR}` keys become `keyEnvs`, literal secret headers
  (`authorization`/`api-key`/`api_key`/`token`/`secret`/`cookie`/`password` etc.) are not written to
  `models.json`), List (connected providers only: statuses without secrets, set/change key, active key,
  disconnect only one provider, use a provider model in the session, live connection check with latency and
  sanitized errors that honors `models.json` `headers`/`bearerAuth`), Models (visibility of connected
  providers, a marker on the current default model and a "make default" action), Agents (per-agent
  model/effort — picker shows connected providers and visible models only — and the agent system prompt:
  view/edit/reset, Back returns to `/settings`), Default model (sets the global
  `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` and reasoning effort `ARES_REASONING_EFFORT`), Fallback (per-agent backup model chain: add from connected
  providers/visible models, remove, move up/down, max 8; Models adds `fallback (<agent>)` markers and
  "Add to fallback"/"Remove from fallback" actions for the selected agent); connecting a provider never changes an already configured
  default model — only the key is saved and the model step is skipped; `ares setup` and the web API.
- **Fallback models**: `agents.json` accepts `"fallback": ["alibaba/qwen4-max", ...]` (up to 8 specs
  `"preset/model[#effort]"` or `"model"`; edited in the TUI via `/settings` → "Fallback" and Providers → Models →
  "Add to fallback"/"Remove from fallback"); when the primary provider fails (429/5xx/network/timeout/401/402/403/404,
  or a money/quota error: HTTP 402, `insufficient_balance`, `insufficient_quota`, `credit balance`, etc.)
  after retries, the turn tries the candidates in order with each candidate's key and endpoint: a candidate on
  the same endpoint inherits the role key (including `api_key_env`/`ARES_<ROLE>_API_KEY`), another endpoint
  uses its own `ProviderID`/`KeyEnvList()` bucket or global `AI_API_KEY` (never the role env key), without
  duplicating the user message and without switching after streamed deltas; the
  first working candidate is used for the rest of the turn, usage is recorded for it and a `fallback` event is
  emitted. Without `fallback` behavior is unchanged.
- **Per-turn cost budget and knowledge auto-memory**: optional per-turn cost limit in USD (`max_cost_usd`
  in `agents.json` or global `ARES_MAX_COST_USD`; 0 = no limit by default) — shared by the root agent and
  delegated subagents, a soft stop between steps with a notice in the TUI/`ares run` (exit 2) and an
  intact conversation history. The system prompt keeps a stable prefix for provider prompt caches:
  volatile turn lines (commit/branch, task, evolution status) go last, after the rules and `AGENTS.md`.
  The `knowledge` auto-memory adds up to 3 relevant notes (local lexical search, ≤1500 runes) as a
  reference `<knowledge-context>` block of the root turn system prompt (never into the history; disable
  with `ARES_KNOWLEDGE_AUTO_CONTEXT=0`).
- **File snapshots and revert**: `edit`/`self_write`/`workspace_write` in a stored session save the first
  touch of each file (including delegated subagents; not in `--no-session`, files up to 8 MiB, up to 20
  checkpoints per session) under `<dataDir>/snapshots/`; `/session` → "Revert file edits…" (and `/tree` on a
  `user` entry with a checkpoint → "Revert this turn and its files") restores files and moves the session
  branch back to before the turn while keeping history in the tree. Writes via `shell_exec`/MCP/external
  programs are not tracked. The fullscreen TUI shows a highlighted diff after tool writes (`+`/`-`, `Ctrl+O`
  for full).
- **OpenCode Go**: OpenCode Go subscription (preset `opencode-go`, key from `OPENCODE_API_KEY` as a runtime
  fallback not saved to the DB, or a key stored via `/settings` → "Providers" → "Connect"; base URL
  `https://opencode.ai/inference/go/openai/v1`, default
  model `kimi-k3`, static Go model snapshot); the key is a Personal API key from OpenCode Console
  (`oc_sk_...`, API keys → Create API key, Expiration: Never, Models only), not an OAuth token; ARES sends
  `User-Agent: ares/<version>` and a stable `x-opencode-session: ses_<session>` (chats and probes), and the
  key probe first checks `GET /inference/go/v1/usage` for free (401 — invalid/expired/revoked key, 403 — no
  Go subscription) before any chat request.
- **Tool permission policy**: `/settings` → "Permissions" — `allow`/`ask`/`deny` rules by tool/role/`match`
  (`command` for `shell_exec`, `path` for file tools; `*`/`?` wildcards, last matching rule wins), `simple_only`
  for `shell_exec` against `go test*; ...` bypasses, a safe preset (`self_reset` denied, simple go/git checks
  allowed, other shell asks), `read_only_shell` for `reviewer`/`plan`/`explore`, in-memory "allow on this
  session" grants (never override `deny`, never written to the DB); an empty policy behaves exactly as before.
  In the fullscreen TUI `ask` opens a three-choice dialog (Esc/Ctrl+C = deny, summary without secrets); in
  line/headless/RPC/web and all subagents `ask` is declined immediately without hanging. Built-in slash
  commands stay at 14.
- **TUI**: fullscreen (pi-style) and line modes, 14 built-in commands — `/help` (commands and keys),
  `/sessions` (3-line session cards — title and last-activity time, project/workspace/paths/task, id and
  role; list/search/switch/`new`/`import`, rename and delete; `Ctrl+E` — "Session data" menu: rename,
  projects, workspaces), `/session` (details and management:
  `name`, `project`, `workspace`, `task`, `clone`, `fork`, `compact`, `export`, `copy`), `/detail` (full
  session usage: tokens and cache, LLM and tool time, cost when the provider returns it; info dialog, also
  `Alt+D`; works while a turn runs), `/tree`, `/project`
  (multi-project toggle for the session), `/workspace` (named workspaces, directories, `favorite`),
  `/knowledge`, `/model`, `/thinking`, `/agent` (session agent picker, per-agent model/effort and system
  prompt editing in `agents.json`, adding and deleting agents/subagents ("+ Add agent…" wizard / "Delete
  agent" for non-built-in agents), and the read-only agent permissions view: role tools, restrictions,
  applicable policy rules and effective decisions; also `Shift+Tab` in fullscreen), `/evolution` (ARES evolution session: new in release,
  recorded evolution session in a trial build), `/settings` ("Providers" - submenu Connect (key probed before
  saving, OpenCode import), List (statuses/keys/disconnect/connection probe/model in session), Models (model
  visibility, marker and "make default" action for the current default model), "Agents" - per-agent
  model/effort (connected providers and visible models only), system prompt (view/edit/reset), agent
  creation wizard "+ Add agent…" and deletion of non-built-in agents ("Delete agent"; only the `agents.json`
  entry is removed — a legacy `roles.json`-only role is not deleted and an error is shown), and the
  read-only agent permissions view with Back
  to `/settings`, "Default model" - global default model and reasoning effort picker (connected providers
  and visible models only), "Fallback" - per-agent backup model chain (primary first; add from connected/visible
  models, move up/down, remove, max 8), Models screen marks `fallback (<agent>)` and offers
  "Add to fallback"/"Remove from fallback", "Permissions" - allow/ask/deny
  policy with a safe preset, "Projects"/"Workspaces" registry managers, language, limits), `/quit`; old commands (`/new`, `/import`, `/login`,
  `/logout`, `/copy` etc.) print a hint with
  the new form; `@file` completion, `!<command>`, double-Esc, Ctrl+G, prompt templates, skills. The
  fullscreen TUI supports parallel sessions: background turns keep running across session switches, a
  `● N running` footer badge and `● ` markers in `/sessions`, Ctrl+C/Esc cancel only the active turn,
  exiting cancels all turns (line mode stays sequential; its Ctrl+C during a turn cancels the turn context
  and saves the partial text). Fullscreen `Ctrl+O` toggles verbose tool output (full args/results instead of
  truncated), tool blocks carry `[role]` tags (e.g. `[worker]`/`[reviewer]`). `Ctrl+F` (fullscreen, outside
  dialogs) opens transcript search: a search line in the footer with a `(k/N)` counter, Enter/Up/Down to
  navigate matches, and Esc/Ctrl+C/Ctrl+D closing only the search without cancelling the turn or quitting
  ARES; the 14 built-in slash commands are unchanged. Context key help opens with `F1` or `Alt+7` in any
  window (main screen, dialogs, search line) and closing it restores the previous dialog; startup shows an
  ARES ASCII logo and a key-help hint, and the fullscreen startup update check runs in the background (the
  TUI opens immediately) offering to update when a newer release is available. Agents can ask questions with `ask_user`: a
  question block and the answer in the session transcript, a `? M waiting` badge and `? ` markers in
  `/sessions`, the answer is any non-builtin input in the same turn; with `options` a select dialog of
  suggested answers opens (Enter — pick, Ctrl+E — add details, `✎ Custom answer…`/Esc — free typing);
  line mode and headless runs get a
  tool error (the question goes into the final reply). Session switcher `Alt+S` (fullscreen): waiting →
  running → recent, current marked, scope "current project/folder ↔ all" toggled with `Ctrl+F`; `Ctrl+F`
  in select dialogs clears the filter and enters search mode; `←/→` in select and info dialogs scrolls
  long lines horizontally (step 8 columns, `…` at hidden edges, `←→ scroll` hint). Each turn is followed by a one-line usage
  summary (tokens with cache, LLM time, tool time, cost when available, models).
- **Web UI**: local SPA chat with SSE, session search/rename/delete, provider/model/thinking settings
  panel, Knowledge/Projects panels; DNS rebinding guard (`Host` must be loopback on a loopback bind) and
  CSRF guard (same-origin `Origin`); on a non-loopback bind the API requires a Bearer token
  (`ARES_WEB_TOKEN` or an auto-generated one, URL with `?token=`), static assets stay open.
- **CLI and RPC**: `run` (incl. `--continue`, `--fork`, `--name`, `--no-session`, `--mode json`), JSONL
  `rpc` protocol (prompt/abort/state/messages/model/thinking/compact/clone/fork), `doctor`, `setup*`.
- **Sessions**: JSONL entry tree, branches and labels, `model_change`/`thinking_level_change`, context
  compaction, import/export, search by workspace/project/task.
- **Images in user messages** (png/jpeg/gif/webp, up to 4 × 5 MiB): CLI `run --image <path>`, TUI `@<path>`,
  web attach button; stored in the session JSONL and re-sent to the model (OpenAI-compatible and Anthropic);
  a text caption is required, RPC and tool-result images are not supported yet.
- **Workspaces, projects and tasks**: multiple session workspaces and multiple projects per session,
  project and named-workspace registries (managed in the TUI `/settings`: add, folder selection in the file
  browser, project directory add/remove/change actions, paths, attaching workspaces,
  rename updating links, archive instead of delete for used entities); a project is defined by explicit paths
  and/or workspaces (`ares projects add ... [--workspace <name>]...`, workspace paths become project paths),
  tasks, favorites, session search; strict path guards.
- **Knowledge store, skills, prompt templates**, workspace context files `AGENTS.md`.
- **MCP**: stdio and streamable HTTP client (`~/.ares/mcp.json`, remote servers via `url` and `headers` with
  `${ENV}`), tools `mcp_<server>_<tool>` for all roles without an explicit
  `tools` in `agents.json` (an explicit list is a strict allowlist with exact `mcp_*` names and
  `mcp_<prefix>*` patterns); tools only (no resources/prompts/sampling, legacy HTTP+SSE or OAuth); config/server errors are startup warnings.
- **Tools**: `self_*`, `workspace_*`, `shell_exec` (timeout error states `timeout_ms`, output capped at
  30 000 runes, bounded ~4 MiB process stream buffer and Unix process-group kill; `background: true` starts
  a long-running command in the background and returns an `id`, independent of the turn), `shell_process`
  (`output`/`stop`: reads status and logs of a background process with secrets masked and stops its
  process tree/group; processes survive turn cancellation and are stopped when ARES exits; available to
  roles with `shell_exec`, never to `explore`; excluded in `ares eval`), `edit` (targeted fragment
  replacement in an existing file; only `worker`/`worker-very-smart`/`build`/`orchestrator_smart`/`orchestrator`, denied in code for
  `plan`/`reviewer`/`explore`), `grep`/`glob` (code search without a shell, all roles), paged file reads up to
  1000 lines / 30 000 chars with `start_line` continuation; `edit`/`self_write`/`workspace_write` preserve
  the existing file permissions.
- **Self-update**: `evolution/<feature>` branches, `self_*` tools (`self_push` refuses `main`/`master` — use
  `self_merge`; `self_reset` is refused on `main`/`master` — roll back only in the evolution branch), `self_trial` (state records `session_id`,
  `accepted_at`, `reworked_at`; core `Accept`/`Rework`/`Cleanup` merge `--no-ff --no-commit`, checks
  `go build/vet/test` before the merge commit, rollback on red checks, rebuild `bin/ares(.exe)` before
  pushing the branch and `main`, rework and startup cleanup; smooth restart of the new process keeping the session via `ARES_OPEN_SESSION`),
  TUI trial flow (`/evolution`, post-turn restart offer into a new trial build, trial startup choice
  Accept/Test/Rework), `v0.0.0.N` releases via tags and GitHub Actions, Go SDK/sources readiness check.
  Before the production `bin/ares(.exe)` is replaced on accept (`trial.Accept`), the candidate `bin/ares.new`
  passes a smoke gate in an isolated temp environment: `--version`, `roles --json` and `doctor --json` (no
  network, no user settings/data); on failure the old binary and the `built` phase stay untouched.
- **Model evaluation (`ares eval`)**: built-in offline-verified mini-scenarios — code fixing (an independent
  `go test` verifier is written after the model's answer) and code review by defect markers — measuring pass
  rate, time, steps, LLM/tool calls and USD cost from recorded usage; `--models`, `--repeats`,
  `--timeout-sec`, `--max-cost-usd` budget stop, JSON report (`--out`, `--json`); sessions/usage/knowledge
  and workspaces are fully isolated from user data.
- **Self-reconfiguration**: the `self_config` tool lets an agent change `agents.json` and global settings
  (13 allowed keys) on user request after schema validation and a live model health probe, with rollback on
  failure; `plan`/`reviewer` may only `get`/`validate`; API keys are not managed.
- **Update from GitHub releases**: startup offer in the TUI (fullscreen dialog / line-mode prompt or notice;
  disable with `ARES_UPDATE_CHECK=0`), `ares update [--check] [--yes]`, sha256 verification against
  `checksums.txt`, binary replacement (restart required); public releases only.
- **i18n**: `ARES_LANG=en|ru` localizes CLI, TUI, wizard, web, doctor and role prompts.

### Requirements and quick start
- Go 1.27 for building (on this machine: `C:\Program Files\Go\bin`, may not be in PATH); the resulting
  binary is portable, cgo-free and needs no third-party runtime. Network is needed only for LLM calls,
  `web_fetch`, Go modules on the first build, the Go SDK (`ares setup-go`) and sources (`ares setup-src`).
- Windows PowerShell (primary platform) or any OS; git for self-update.

```powershell
$env:Path = "C:\Program Files\Go\bin;$env:Path"
go build ./... ; go vet ./... ; go test ./...
go run ./cmd/ares setup                         # LLM connection wizard (settings DB ~/.ares/ares.db)
go run ./cmd/ares                               # fullscreen/line TUI chat (or: ares tui)
go run ./cmd/ares web                           # web UI: http://127.0.0.1:5887
go run ./cmd/ares run "Check project status"    # headless run (roles/delegation)
go run ./cmd/ares doctor                        # diagnostics (Go SDK, git, config, roles, sources)
go run ./cmd/ares update --check                # check for a GitHub release update
go run ./cmd/ares --help
powershell -File scripts/build.ps1              # → bin/ares.exe with version/provenance (+ Windows VersionInfo: FileVersion/ProductVersion)
powershell -File scripts/release.ps1            # next release tag v0.0.0.N: create and push
```

### Commands
| Command | Purpose |
|---------|---------|
| `ares` / `ares tui [--workspace <dir>] [--project <name>]... [--line] [--theme dark\|light\|mono] [--resume] [--tools <list>] [--session-dir <dir>] [--models <list>]` | TUI chat (fullscreen or line mode) |
| `ares web [--port <n>] [--host <h>] [--workspace <dir>] [--project <name>]... [--tools <list>] [--session-dir <dir>] [--models <list>]` | local web UI (`127.0.0.1:5887`) |
| `ares run "<task>" [flags]` | headless run: `--session <id>` \| `--continue` \| `--fork <id>` \| `--no-session`, `--name <title>`, `--workspace <dir>`, `--model <m>`, `--provider openai\|anthropic`, `--task-file <path>` (or `ares run -` — task from stdin), `--project <name>` (repeatable), `--mode text\|json`, `--tools <list>`, `--session-dir <dir>`, `--models <list>` |
| `ares rpc [--workspace <dir>] [--project <name>]... [--session <id>] [--model <m>] [--provider openai\|anthropic] [--tools <list>] [--session-dir <dir>] [--models <list>]` | JSONL RPC mode (stdin/stdout) |
| `ares sessions list\|show\|attach\|detach\|import` | view/link/import sessions (workspace, project, task; Pi, OpenCode) |
| `ares projects add\|list\|show\|rename\|remove` | project registry |
| `ares favorites add\|remove\|list` | favorite directories |
| `ares roles [--json]` | agents/roles: mode, models, tools, delegation |
| `ares setup [flags]` / `ares setup-go` / `ares setup-src` | settings wizard, Go SDK (`~/.ares/go`), sources (`~/.ares/src`) |
| `ares doctor [--json]` | diagnostics; exit 1 on critical problems |
| `ares eval [--agent <name>] [--models <m1,m2,...>] [--repeats N] [--timeout-sec S] [--max-cost-usd X] [--out <file>] [--json]` | offline-verified model evaluation: code scenarios (real `go test` after the model's turn) and review marker checks; isolated temp sessions/workspaces |
| `ares trial status\|build\|start\|rollback` | trial build/start/rollback |
| `ares update [--check] [--yes]` | update the binary from GitHub releases (`--check` — check only) |
| `ares version` / `--version` | version, commit, Repository/Upstream |

Details: [CLI and RPC](docs/en/cli-rpc.md) · [TUI](docs/en/tui.md) · [Web](docs/en/web.md).

### Key environment variables
`AI_API_KEY` (or `ARES_API_KEY`; optional explicit override of stored keys), `ARES_PROVIDER` (`openai`|`anthropic`), `ARES_MODEL`
(`deepseek-flash`), `ARES_BASE_URL`, `ARES_MAX_TOKENS` (8192 for Anthropic; explicit answer limit for OpenAI-compatible too — 16384 by default clamped by the model output limit), `ARES_REASONING_EFFORT`
(`minimal|low|medium|high|xhigh|max`), `ARES_LLM_TIMEOUT` (seconds, 120), `ARES_LLM_RETRIES` (transient retries, 2; `0`
disables), `ARES_CONTEXT_WINDOW` (explicit context window; priority: provider `GET <base>/models` window >
explicit > model window from the catalog (built-in presets + the `context` field in `models.json`) >
128000), `ARES_MODEL_CONTEXT_DETECT` (`0`/`false`/`off`/`no` disables provider window
auto-detection; default on), `ARES_COMPACT_RESERVE` (16384), `ARES_COMPACT_KEEP_TOKENS`
(20000), `ARES_LANG` (`en`|`ru`), `ARES_HOME` (`~/.ares`), `ARES_DATA_DIR` (`<settings dir>/data`),
`ARES_KNOWLEDGE_DIR`, `ARES_WORKSPACE`, `ARES_MAX_STEPS` (0 = unlimited),
`ARES_MAX_COST_USD` (per-turn cost limit in USD including subagents; 0 = no limit by default; per-agent
`max_cost_usd` in `agents.json` wins), `ARES_KNOWLEDGE_AUTO_CONTEXT` (`0`/`false`/`off`/`no` disables the
auto-selection of up to 3 relevant knowledge notes into the root turn `<knowledge-context>` system prompt
block; default on), `ARES_PORT` (5887), `ARES_HOST`
(127.0.0.1), `ARES_WEB_TOKEN` (web API Bearer token; optional on loopback, a random one is generated when empty on a non-loopback bind), `ARES_AGENTS_FILE`, `ARES_ROLES_FILE`, `ARES_QUEUE_MODE` (`queue`|`steer`), `ARES_OPEN_SESSION`
(TUI opens the given session id on start), `ARES_TOOL_EXECUTION`
(`parallel`|`sequential`), `ARES_STEERING_MODE`/`ARES_FOLLOWUP_MODE` (`one-at-a-time`|`all`),
`ARES_SRC_DIR` (`~/.ares/src`), `ARES_SRC_URL`, `ARES_GO_SDK_DIR`, `ARES_GO_DL_URL`, `ARES_GO_NO_PATH`,
`ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`, standard provider env keys (`OPENCODE_API_KEY`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`, ... — runtime fallback via the matched preset `KeyEnv`/`KeyEnvs`, not saved to the DB),
`ARES_SCOPED_MODELS` (comma-separated model patterns limiting the
offered model lists), `ARES_UPDATE_CHECK` (`0`/`false`/`off`/`no` disables the TUI startup update check),
`ARES_STATUS_CONTEXT` (`0`/`false`/`off`/`no` hides the context usage line above the fullscreen TUI footer;
default on), `ARES_MOUSE` (`0`/`false`/`off`/`no` disables mouse reactions in the fullscreen TUI and
restores native text selection; default on), `ARES_UPDATE_API_URL` (GitHub API base for update checks).

Settings live in the SQLite DB `~/.ares/ares.db` (overridden by `ARES_HOME`); process env overrides the
DB; a legacy `.env` is imported once into an empty DB. Full variable list, `models.json`, `agents.json`,
`roles.json`, `mcp.json`, precedence and details: [docs/en/config.md](docs/en/config.md).

### Documentation
- [docs/README.md](docs/README.md) — documentation index.
- User guide: [TUI](docs/en/tui.md) · [CLI and RPC](docs/en/cli-rpc.md) · [Web](docs/en/web.md) ·
  [Configuration](docs/en/config.md) · [MCP](docs/en/mcp.md) · [Sessions](docs/en/sessions.md) ·
  [Self-update](docs/en/evolution.md).
- Developer docs: [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) ·
  [testing](docs/en/testing.md).
- `AGENTS.md` — key rules/invariants (EN), `changelog.md` — change history (RU + EN).

### License
MIT — see the `LICENSE` file. ARES is based on Pi (https://github.com/earendil-works/pi), also MIT,
© 2026 Earendil Inc.; the agent configuration format/UX is inspired by OpenCode (https://opencode.ai,
MIT) — no Pi or OpenCode code is used.
