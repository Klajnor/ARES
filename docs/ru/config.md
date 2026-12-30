# Конфигурация, роли, провайдеры и расширения

Навигация: [Оглавление документации](../README.md) · [TUI](tui.md) · [CLI и RPC](cli-rpc.md) · [Веб-интерфейс](web.md) · [Сессии](sessions.md) · [Самообновление](evolution.md)

- **Агенты и оркестрация** (8 встроенных агентов): основные `orchestrator_smart` (по умолчанию: планирует,
  делегирует и эскалирует на `worker-very-smart`, может точечно править файлы (`edit`) и запускать
  тесты/скрипты (`shell_exec`) для проверки фактов, но основную работу делегирует воркерам, а также может
  поручать быстрый read-only поиск по коду `explore`), `orchestrator` (простой: делегирует только
  `worker`/`reviewer`; также может точечно править файлы (`edit`) и запускать тесты/скрипты (`shell_exec`),
  но основную работу делегирует), `build` (агент разработки:
  правит файлы, запускает проверки), `plan` (планировщик только для чтения: составляет план, никогда не
  меняет файлы/настройки), плюс субагенты `worker`, `reviewer`, `worker-very-smart` и `explore` (быстрый
  read-only субагент поиска по коду: возвращает компактную выжимку с `путь:строка`; тулы `grep`, `glob`,
  `self_list`, `self_read`, `workspace_list`, `workspace_read`, `self_log`, `self_diff`; без `shell_exec`/`shell_process`,
  без записи, `can_delegate` false; не primary — в переключатель основных агентов `/agent` не попадает;
  настраивается/отключается через `agents.json`). У субагентов чистый контекст, своя сессия, своя
  модель/провайдер и свой лимит шагов. Независимые read-only делегации `explore` (и других
  parallel-safe read-only субагентов без `shell_exec`/`mcp_*`) могут выполняться параллельно — до 4
  одновременно; смешанные батчи с исполнителями и режим `ARES_TOOL_EXECUTION=sequential` работают
  последовательно (см. [agent.md](../en/agent.md), «Parallel read-only delegation»).
- **Настраиваемые агенты**: `agents.json` (современный формат; схема ниже) задаёт карту агентов, агента по
  умолчанию, `model`/`thinking` на агента (`"пресет/модель#effort"` или объект), промпты, тулы,
  делегирование и `hidden`/`disabled`; legacy `roles.json` (пример — `roles.example.json`) по-прежнему
  работает — переопределение полей, новые роли и `replace_defaults`, когда `agents.json` отсутствует.
  `ares roles [--json]` показывает итоговые режим, `llm_timeout`, модель и effort агента.
- **Провайдеры LLM**: OpenAI-совместимый API (`openai`: DeepSeek, OpenAI, Ollama, другой URL) и
  Anthropic Messages API (`anthropic`). Пресеты TUI: DeepSeek, OpenAI, Anthropic, OpenRouter,
  Google Gemini (OpenAI-совместимый endpoint), Groq, Mistral, xAI (Grok), OpenCode Go, Ollama, LM Studio и
  `custom`;
  свои провайдеры и модели добавляются необязательным `<каталог настроек>/models.json` (см. ниже).
  Ключ опционален: без ключа запросы идут без заголовка
  авторизации (удобно для Ollama и локальных endpoint'ов). Выбор модели — `ARES_MODEL` (default
  `deepseek-flash`), per-role env, `roles.json`, флаги `run --model/--provider`. Reasoning effort:
  `minimal|low|medium|high|xhigh|max` или не задан/пусто (`ARES_REASONING_EFFORT` / per-role /
  `ARES_<ROLE>_REASONING_EFFORT` / `reasoning_effort` в `roles.json`):
  для OpenAI — поле `reasoning_effort` со значением как есть (включая `minimal`; модель/провайдер может
  переопределить или отключить его через `thinkingLevelMap`/`noReasoningEffort`/`disableReasoningEffort`),
  для Anthropic — `thinking {type:"enabled", budget_tokens}` с бюджетами minimal 1024 (= low, так как
  Anthropic Messages API требует `budget_tokens >= 1024`), low 1024, medium 4096, high 8192, xhigh 16384,
  max 32768. При thinking `max_tokens` сохраняет резерв на ответ (цель — `budget + 8192`), клампится
  лимитом вывода модели `maxTokens` (если известен), а `budget_tokens` клампится по остатку
  (`max_tokens - 4096`, или `max_tokens - 1024` для маленьких лимитов; если на thinking остаётся меньше
  1024 токенов — thinking отключается). Таймаут LLM-запроса (включая чтение тела ответа):
  `ARES_LLM_TIMEOUT` / `ARES_<ROLE>_LLM_TIMEOUT` / `llm_timeout` в `roles.json` (секунды, default 120).
- **Потоковые ответы**: и OpenAI-совместимый, и Anthropic-клиенты запрашивают ответ потоком (SSE,
  `text/event-stream`, `stream: true`) и отдают текст дельтами (`ChatStream`/`StreamLike`, `StreamDelta`);
  агентный цикл шлёт событие `assistant_delta` (секреты маскируются) до итогового `assistant_text`. Ответ
  ассистента выводится вживую в полноэкранном TUI и веб-интерфейсе; headless `run --mode text` печатает
  итоговый ответ как раньше (`--mode json` и RPC-события включают `assistant_delta`). Если провайдер
  проигнорировал `stream` и вернул обычный JSON, ответ разбирается как обычно.
- **Повторы и восстановление контекста**: временные ошибки LLM-вызова повторяются автоматически — эвристика
  по тексту ошибки: HTTP 429, HTTP 5xx, `rate limit`, `rate_limit_error`, `too many requests`, `overloaded`,
  `overloaded_error`, `temporarily`, `timeout`/`таймаут`/`i/o timeout`/`tls handshake timeout` (включая
  таймаут одного запроса, который клиент оформляет как «таймаут запроса»), `connection reset`/`connection
  refused`/`econnreset`/`socket hang up`, `unexpected eof`/ответ, оканчивающийся на `eof`, `no such host`
  (DNS), `bad gateway`, `service unavailable`/`service_unavailable`, `internal server error`, `upstream
  error`/`upstream connect`;
  ошибки 401/403 и прочие 4xx без признаков временной ошибки, ошибки разбора и отмена/дедлайн
  контекста не повторяются. HTTP 402 Payment Required тоже не временная ошибка (не ретраится и сразу идёт в
  fallback, см. «Резервные модели»). Число повторов — `ARES_LLM_RETRIES` (по умолчанию 2; `0` отключает;
  невалидное/отрицательное значение → 2). Задержка
  экспоненциальная: база 500 мс (`RetryDelay` у встраивающих; 0 → 500 мс), удвоение прекращается при
  достижении 30 с; сверху добавляется положительный джиттер 0..20%. Не-2xx ответ LLM — это
  `llm.HTTPError` с `RetryAfter`, разобранным из заголовка `Retry-After` (секунды или HTTP-дата, кап 120 с);
  если он больше рассчитанного backoff, повтор ждёт не меньше `Retry-After` (без лишнего джиттера).
  Итоговая задержка повтора ограничена 120 с, а ожидание мгновенно прерывается отменой контекста
  (Esc/Ctrl+C). Повторяются только вызовы, не успевшие выдать ни одной streaming-дельты текста;
  неудачные попытки не пишут usage; повторы не расходуют шаги (`MaxSteps`). Перед каждым повтором
  испускается событие `retry` (`attempt` — номер повтора с 1, `message` — причина с маскировкой секретов);
  его показывают TUI и CLI, веб-интерфейс выводит его в транскрипт, а потоки `--mode json`/RPC передают как
  обычное событие. При таймауте одного запроса (например, `ARES_LLM_TIMEOUT=120`) попытка повторяется,
  поэтому при повторах по умолчанию (2) запрос может занять до 3 попыток плюс две задержки.
  Однократно за ход (на запуск агента) выполняется восстановление при переполнении контекста: если LLM
  вернул ошибку переполнения (эвристика по тексту: `context length`, `context window`, `maximum context`,
  `too many tokens`, `prompt is too long`, `context_length_exceeded`, `exceeds the context`,
  `exceeds context`, `input length`, `token limit`, `max tokens`) или ответ с `finish_reason`
  `length`/`max_tokens` и без вызовов инструментов, вызывается `RecoverOverflow`: в `AgentSystem` это
  `CompactSession` с локализованной инструкцией восстановления и перечитывание истории (`GetMessages`).
  Перед вызовом восстановления испускается `retry` с `attempt: 1` (для `length` — сообщение `length`); при
  успехе история заменяется сжатой, и запрос повторяется/продолжается: ошибка переполнения повторяет тот же
  шаг (шаг не растёт), `length` переходит на следующий шаг (частичный ответ уже сохранён в истории).
  Восстановление выполняется
  не более одного раза за запуск; его ошибка возвращает обычную ошибку/обычное завершение, а пустая
  возвращённая история оставляет текущие сообщения. Честное ограничение: обнаружение основано на строковых
  эвристиках. Ответ `length`/`max_tokens` с вызовами инструментов через `RecoverOverflow` не
  восстанавливается; так как ответ мог быть обрезан посреди аргументов, его инструменты НЕ исполняются:
  для каждого вызова испускаются `tool_start`/`tool_result` и пишется парный failed-результат `role:"tool"`
  (`Error: tool call not executed: model response hit the length/max_tokens output limit ...`), после чего
  цикл продолжает следующий шаг. Три таких усечённых ответа подряд испускают событие `error`
  (`agent.lengthToolLoop`) и останавливают запуск с ошибкой, записав парные tool-результаты.
- **Выполнение инструментов**: независимые вызовы инструментов из одного ответа ассистента по умолчанию
  выполняются параллельно (события `tool_result` приходят в порядке завершения, а сообщения истории — в
  исходном порядке вызовов ассистента); глобальный режим — `ARES_TOOL_EXECUTION` (`parallel` по
  умолчанию | `sequential`), на уровне инструмента — `ExecutionMode: "sequential"` (если в батче есть
  хотя бы один последовательный инструмент, весь батч выполняется последовательно; изменяющие `self_*` —
  `self_write/checks/commit/reset/branch/push/merge/trial` и `self_config` — последовательные, как и
  `go_sdk`, `evolution_setup`, `delegate`, `ask_user` и `knowledge_write`; read-only
  `self_list/read/log/diff` и остальные `knowledge_*` остаются параллельными).
  Хуки вызова инструмента доступны встраивающим через
  `AgentSystemOptions`: `BeforeToolCall` (может заблокировать вызов, вернув `Blocked: <причина>`, и
  подсказать завершение) и `AfterToolCall` (может переписать результат и подсказать завершение; в
  параллельном режиме может вызываться конкурентно и должен быть потокобезопасным; его `isError` —
  эвристика по префиксу `Error: ` у результата, изменить его хук не может); `terminate` — подсказка
  (ИЛИ от обоих хуков), и если все финализированные результаты непустого батча подсказывают завершение,
  ход заканчивается сразу после батча (без следующего вызова LLM).
- **Режимы очередей и хуки запроса/хода**: опрос очередей steering и follow-up настраивается раздельно —
  `ARES_STEERING_MODE` и `ARES_FOLLOWUP_MODE` (`one-at-a-time` по умолчанию | `all`; неизвестное/пустое →
  `one-at-a-time`). В режиме `one-at-a-time` за один опрос/ход в историю вставляется только одно ожидающее
  сообщение очереди, остальные остаются в очереди до следующих ходов; `all` вставляет все ожидающие
  сообщения сразу. Режим отправки в TUI (`ARES_QUEUE_MODE`: queue/steer) и восстановление остатка очереди
  через `Drain` (`pendingQueue`) не меняются. Встраивающим доступны хуки цикла через
  `AgentSystemOptions`: `PrepareRequest` (`PrepareRequestFunc(ctx, messages) ([]llm.Message, error)`)
  вызывается один раз на шаг — до цикла повторов LLM-вызова и после инъекции очередей; временные повторы
  внутри шага используют уже подготовленные сообщения и хук повторно не запускают; после восстановления
  переполнения хук перезапускается только если восстановление реально заменило историю (успех с
  nil-историей хук не перезапускает); может заменить список сообщений (nil-слайс при nil-ошибке оставляет
  текущий), ошибка → событие `error` и возврат ошибки, при отменённом контексте не вызывается. `FinishTurn`
  (`FinishTurnFunc(ctx, message, toolResults []ToolResultSummary) (action string, err error)`) вызывается
  после финализации ответа ассистента и всех результатов инструментов хода (пустой срез, если инструментов
  не было); `action`: `""` — обычное планирование, `"end"` — остановиться сразу после хода с `done`
  (`StopFinal`, без опроса очередей и следующего вызова LLM; ожидающие очереди остаются), `"continue"` —
  обеспечить ещё один LLM-запрос (контекстный, если ни инструменты, ни очереди его бы не вызвали); ошибка →
  событие `error`; хук не вызывается при ошибке чата/отмене и для батча с terminate-all (ранний останов
  прежний), а продолжение после восстановления `length` выполняется до `FinishTurn` (для такого частичного
  ответа хук не вызывается).

- **Мастер подключения**: если при запуске TUI/CLI ни один провайдер не подключён (нет ключа в
  `provider_keys` базы, не заданы KeyEnv пресетов и `AI_API_KEY`/`ARES_API_KEY`), АРЭС предлагает
  подключить провайдера: мастер спрашивает провайдера, base URL, модель, ключ (можно пропустить) и
  reasoning effort и пишет настройки в SQLite-базу `~/.ares/ares.db` (`%USERPROFILE%\.ares\ares.db` на
  Windows; каталог настроек переопределяется `ARES_HOME`). Шаг необязательный: можно отказаться
  (Enter/`n`) и подключить позже командой `ares setup` или в TUI через `/settings` → «Провайдеры» →
  «Подключиться». В неинтерактивном режиме — подсказка в stderr (не ошибка), stdout JSON-режима остаётся
  чистым. Команда
  `ares setup` работает интерактивно или флагами (`--provider`, `--base-url`, `--model`, `--api-key`,
  `--reasoning-effort minimal|low|medium|high|xhigh|max` (пусто — сбросить), `--lang`, `--yes`), пишет в ту
  же базу и показывает её путь; `.env` команда больше
  не создаёт и не обновляет. Старый `.env` из каталога настроек (затем из корня АРЭС) один раз
  импортируется в пустую базу, после чего `.env` игнорируется; переменные окружения процесса (`AI_API_KEY`,
  `ARES_*`) по-прежнему приоритетнее сохранённых в базе значений. Ключ из setup сохраняется зашифрованным в
  таблице именованных ключей (запись `default`, активная, для пресета провайдера, сопоставленного
  `providers.MatchIn` по действующим provider/base URL — иначе провайдер `custom`); сводка и вопрос
  «оставить текущий ключ» читают активный сохранённый ключ. Очистка ключа: `--api-key ""` (или `-`
  в мастере; Enter — оставить текущий) удаляет все сохранённые именованные ключи этого провайдера (и
  legacy-строки `AI_API_KEY`/`ARES_API_KEY`); прочие
  сохранённые настройки не затрагиваются. Пустая база настроек при наличии именованных ключей не считается
  ненастроенной. Credentials в URL маскируются в выводе (`ares roles`, сводка
  setup, ошибки `web_fetch`/LLM); в запросах URL остаётся сырым.

- **Хранилище знаний**: markdown-заметки с front matter в `ARES_KNOWLEDGE_DIR` (переносятся копированием
  каталога), тулы `knowledge_write/read/search/list` + `knowledge_sync` (git-синхронизация хранилища;
  sequential).

- **Синхронизация хранилища знаний (git)**: хранилище (`ARES_KNOWLEDGE_DIR`, по умолчанию
  `$ARES_DATA_DIR/knowledge`) можно синхронизировать с удалённым git-репозиторием — обычно приватным
  GitHub-репозиторием по HTTPS — через `ares knowledge status|pull|push|sync`, тул `knowledge_sync` и пункт
  TUI `/settings` → «Синхронизация знаний» (подробно — «Синхронизация хранилища знаний (git vault)» ниже).

- **Инструменты**: `self_*`, `workspace_*`, `knowledge_*`, `projects_list`/`project_get`/`task_current`/
  `task_set_projects`/`task_set_status`, `shell_exec` (вывод усекается и очищается `MaskURLSecrets`;
  ненулевой код выхода или таймаут — ошибка инструмента — `Error: exit code: ...`, `isError: true` — с тем же
  текстом кода/вывода для модели; необязательный `background: true` запускает команду в фоне через
  `BgManager` Runtime, возвращает `background process started (id: <hex>)`, игнорирует `timeout_ms`, не
  привязан к контексту хода и останавливается при выходе АРЭС или через `shell_process`), `shell_process`
  (`{id, action?}`: `output` (по умолчанию) возвращает `status: running` или
  `status: exited (exit code: N)` и замаскированный хвост лога — штатный результат даже при ненулевом
  коде выхода; `stop` убивает дерево/группу процессов и идемпотентен; ошибки инструмента — только пустой/
  неизвестный id, неизвестный action или недоступный менеджер; штатный выход АРЭС (`Runtime.Close` →
  `CloseAll`) останавливает все фоновые процессы, а аварийное убийство самого процесса АРЭС (`SIGKILL`)
  может оставить их живыми; доступен ролям с `shell_exec`, но не
  `explore`; исключён из `ares eval`; лимиты: ≤16 работающих процессов, общий кольцевой буфер 4 MiB,
  ≤128 хранимых записей, новых env-переменных нет), `web_fetch` (HTTP(S) GET, 20 с, 10 редиректов, до 2 МБ, усечение по
  `max_chars`; только публичные адреса назначения — loopback, приватные, link-local/metadata, CGNAT
  и multicast отклоняются, причём для исходного URL, для каждого редиректа и на этапе dial; игнорирует
  `HTTP(S)_PROXY` (соединяется напрямую с проверенным адресом)),
  `usage_stats`, `go_sdk`, `evolution_setup`, `integrations_list`, `delegate`, `ask_user`
  (`{question}` — только основные агенты: `orchestrator_smart`, `orchestrator`, `build`, `plan`;
  последовательный; задаёт вопрос интерактивному пользователю в полноэкранном TUI и возвращает ответ без
  крайних пробелов как результат инструмента; в неинтерактивных запусках — построчный режим, `ares run`,
  RPC, веб, субагенты — возвращает локализованную ошибку «в этом запуске нет интерактивного
  пользователя; задайте вопрос в финальном ответе», и агент задаёт вопрос в финальном ответе; см.
  [tui.md](tui.md), «Вопросы агента (`ask_user`, полноэкранный режим)» и [agent.md](../en/agent.md)).
- **Файловые инструменты и лимиты чтения**: `grep`/`glob` — поиск по коду без shell (только чтение, все
  роли; пропускают `.git`/`node_modules`, бинарные файлы; лимиты результатов/файлов); `edit` — точечная
  замена в существующем файле (worker/`build`/оркестраторы; в коде запрещён `plan`/`reviewer`/`explore`);
  чтение страницами: до 1000 строк / 30 000 символов за вызов с продолжением `start_line` (бинарные файлы
  с NUL отклоняются); `edit`/`self_write`/`workspace_write` сохраняют права существующего файла.

- **Навыки (skills)**: `SKILL.md` рекурсивно ищутся в `<каталог настроек>/skills` (пользовательские),
  `<каталог настроек>/plugins/<plugin-id>/skills` (плагинные, источник `plugin`) и
  `<workspace>/.ares/skills`, `<workspace>/.agents/skills` (проектные; приоритет user → plugin → project —
  поздний источник перекрывает ранний с тем же именем), симлинки/junction пропускаются; навыки объявляются
  в системном промпте и загружаются по запросу тулом `skill_read` (доступен всем ролям). См.
  [plugins.md](plugins.md).
- **Шаблоны промптов**: прямые `.md`-файлы из `<каталог настроек>/prompts` и `<workspace>/.ares/prompts`
  (проектный перекрывает пользовательский с тем же именем; симлинки/junction и файлы больше 256 КБ
  пропускаются) доступны в TUI (и в полноэкранном, и в построчном режиме; видны в попапе подсказок и
  `/help`; встроенные команды имеют приоритет) как слеш-команды с подстановкой аргументов `$1`..`$N`,
  `$@`/`$ARGUMENTS`, `${1:-default}`, `${@:-default}`, `${@:N}`, `${@:N:L}`.
- **Контекстные файлы `AGENTS.md`**: из корня каждого эффективного workspace сессии читается `AGENTS.md`
  и добавляется в системный промпт (заголовок `# Инструкции из workspace: <путь>` /
  `# Workspace instructions: <path>` по `ARES_LANG`, порядок — порядок workspace'ов); берётся только
  обычный файл (symlink/junction и каталог пропускаются), отсутствующий или пустой не добавляется; один
  файл усекается до 32 КиБ, а общая квота 96 КиБ считается на все добавленные блоки целиком, включая
  заголовки и маркеры усечения `…(truncated)` (UTF-8-руны не рвутся). Бюджет проверяется до чтения файла;
  файл, который не влезает в остаток квоты, пропускается, не мешая следующим (меньшим) файлам. Субагенты
  наследуют контекстные файлы через свои эффективные workspace'ы.
- **Интеграции**: новый `.go` файл в `integrations/` с `func init() { RegisterTool(...) }` и/или
  `RegisterPrompt(...)`; компилируется в бинарь, контракт — `integrations/README.md`.
- **Плагины**: отдельные исполняемые файлы в `<каталог настроек>/plugins/<plugin-id>/plugin.json`
  (JSON-RPC 2.0 поверх stdio) отдают инструменты `plugin_<plugin-id>_<tool>` всем ролям, кроме `explore`;
  см. [plugins.md](plugins.md).
- **i18n**: `ARES_LANG` (`en` по умолчанию, `ru`); локализованы CLI, TUI, мастер, веб-интерфейс и его
  API-ошибки, `doctor`/`setup-go`, события headless, ошибки валидации конфигурации/ролей и дефолтные
  системные промпты ролей (английские — основные, русские — перевод). Пользовательский `system_prompt`
  не переводится.


### Конфигурация (база настроек и окружение)
Настройки хранятся в SQLite-базе `~/.ares/ares.db` (`<каталог настроек>/ares.db`, на Windows
`%USERPROFILE%\.ares\ares.db`; функция `config.SettingsDBPath`), таблица `settings(key TEXT PRIMARY KEY,
value TEXT NOT NULL)` плюс таблица именованных ключей провайдеров `provider_keys(id, provider, name,
key_enc, hint, active, created_at, updated_at, UNIQUE(provider, name))`; пакет `internal/settings`, драйвер
`modernc.org/sqlite` (чистый Go, без cgo). База работает в режиме WAL (`journal_mode(WAL)` и
`busy_timeout(5000)`): несколько процессов АРЭС и независимые handle `settings.Open` читают и пишут
параллельно без «database is locked», и каждый handle видит свежие зафиксированные данные. Пока база
открыта, рядом с `ares.db` лежат служебные файлы `ares.db-wal` и `ares.db-shm` (при чистом закрытии
выполняется checkpoint и они удаляются; для бэкапа копируйте их вместе с `ares.db` или копируйте после
выхода АРЭС).
Файл `ares.db` (в нём зашифрованные ключи API) — то, что стоит сохранять/копировать при бэкапе настроек. При загрузке
переменные окружения процесса (`AI_API_KEY`, `ARES_*`) важнее значений из базы. Из `ares.db` в окружение процесса
(и дочерних процессов) экспортируются только известные конфиг-ключи: все глобальные ключи `ARES_*`, читаемые
АРЭС (13 ключей `self_config`, `ARES_DATA_DIR`, `ARES_KNOWLEDGE_DIR`, `ARES_KNOWLEDGE_SYNC_REMOTE`,
`ARES_KNOWLEDGE_SYNC_BRANCH`, `ARES_KNOWLEDGE_SYNC_TOKEN`, `ARES_MAX_STEPS`, `ARES_MAX_TOKENS`,
`ARES_MAX_COST_USD`, `ARES_LLM_RETRIES`, `ARES_AGENTS_FILE`, `ARES_ROLES_FILE`, `ARES_WORKSPACE`, `ARES_THEME`,
`ARES_UPDATE_CHECK`, `ARES_SRC_DIR`, ...), роль-специфичные ключи
`ARES_<PREFIX>_{MODEL,BASE_URL,API_KEY,PROVIDER,REASONING_EFFORT,LLM_TIMEOUT}` (встроенные и кастомные роли) и
env-имена ключей провайдеров (`providers.Presets()` + `providers.Load(settingsDir)` / `models.json`
`keyEnv`/`keyEnvs`, например `DEEPSEEK_API_KEY`, `OPENCODE_API_KEY`); `AI_API_KEY` и `ARES_API_KEY` мигрируют в
`provider_keys` и не экспортируются, `ARES_HOME` — только process-env; служебные ключи БД (`ui_hidden_models`,
`permissions_policy`) и неизвестные ключи остаются только в базе. Старый `.env` (сначала
`<каталог настроек>/.env`, затем `.env` корня АРЭС; значения каталога настроек приоритетнее) один раз
импортируется в базу, пока в таблице `settings` нет строк и нет именованных ключей; дальше `.env`
игнорируется, а `ares setup` его
не создаёт и не обновляет. Ключи настроек пишет меню TUI (`/settings`: «Провайдеры» →
«Подключиться»/«Список подключённых»/«Модели», «Агенты», «Модель по умолчанию» (модель и уровень размышлений `ARES_REASONING_EFFORT`), «Fallback», лимиты, язык, разрешения; а также `/model`,
`/thinking`) и сразу применяет их для ролей без переопределений (кроме языка — после перезапуска; если
`roles.json` или env роли задаёт своё значение, меню показывает предупреждение с эффективным значением).

### API-ключи (именованные, зашифрованные)
- **Именованные ключи провайдера** (таблица `provider_keys` в `ares.db`): у провайдера может быть
  несколько именованных ключей (например, `default`, `work`, `personal`), один из них активный. Строка
  ключа хранит только метаданные (`provider`, `name`, `active`, `hint` — `…` и последние 4 символа для
  длинных секретов, временные метки) и `key_enc`; сам секрет никогда не показывается в UI, логах и
  ответах API. Первый добавленный ключ провайдера автоматически становится активным; имя ключа
  обрезается по краям и уникально в пределах провайдера. Удаление активного ключа делает активным первый
  оставшийся (по имени).
- **Шифрование привязано к машине** (`internal/security` `ProtectSecret`/`UnprotectSecret`): в Windows
  секрет защищается DPAPI в области машины (`CryptProtectData`/`CryptUnprotectData`,
  `CRYPTPROTECT_LOCAL_MACHINE`, фиксированная энтропия `ares-provider-key-v1`), хранится как
  `dpapi:<base64>`; в остальных системах — AES-256-GCM с ключом SHA-256(`"ares-provider-key-v1|" +
  machineID`) (Linux `/etc/machine-id` или `/var/lib/dbus/machine-id`, macOS `ioreg` `IOPlatformUUID`,
  фолбэк — hostname), хранится как `v1:<base64(nonce||ciphertext)>`. Скопированная `ares.db` или
  подменённый секрет не расшифровываются на другой машине — явная локализованная ошибка
  (`settings.keys.decryptFailed`), не содержащая секрет или шифртекст; в этом случае ключ нужно ввести
  заново. Перенос бэкапа на другую машину поэтому теряет сохранённые ключи (остальные настройки не
  затрагиваются). В не-Windows пустой machine-id приводит к отказу (явная ошибка шифрования/расшифровки,
  открытый текст не пишется). Пути только чтения (статусы провайдеров в `/settings` → «Провайдеры», пикеры
  ключей, `GET /api/settings`, `ares doctor`) открывают существующую `ares.db`, но не создают её при
  отсутствии файла.
- **Приоритет в рантайме** (`app.providerKeyResolver` в `app.New`, `PersistSettings`,
  `RefreshProviderKeys`): явный ключ из окружения (`AI_API_KEY`/`ARES_API_KEY`, а для роли —
  `ARES_<ROLE>_API_KEY` или `api_key_env`) важнее везде, включая переопределения уровня роли
  (provider/base URL). Без явного глобального env-ключа порядок такой: активный сохранённый именованный
  ключ корзины endpoint'а конфига — пресет провайдера, сопоставленный через
  `providers.MatchIn(providers.Load(settingsDir), provider, baseURL)`, либо корзина `custom` для
  произвольных/несопоставленных URL (`providerKeyID`) → переменная окружения `KeyEnv`/`KeyEnvs`
  сопоставленного пресета (`OPENCODE_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY` и т.п.;
  `KeyEnv`/`KeyEnvs` действуют только для сопоставленных пресетов, у `custom` их нет) → пусто. Роли разрешают свой ключ в том же порядке со своей корзиной: явный ключ роли (`ARES_<ROLE>_API_KEY`/`api_key_env`) → роль на том же endpoint'е, что и глобальный конфиг (тип API + нормализованный base URL), наследует разрешённый глобальный ключ → явный глобальный `AI_API_KEY`/`ARES_API_KEY` → активный сохранённый ключ корзины роли (`roleKeyBucket`: канонический id провайдера по `RoleConfig.ProviderID`, если задан и найден в каталоге, иначе `providers.MatchIn` по `(provider, baseURL)` или `custom`) → `KeyEnv`/`KeyEnvs` провайдера роли → **пусто**. Роль на другом провайдере/endpoint'е никогда не наследует глобальный ключ, если тот получен из сохранённого/`KeyEnv` ключа другого провайдера: чужой сохранённый ключ не подставляется, роль получает `""` (401 вместо ключа провайдера A на сервере провайдера B). При явном глобальном `AI_API_KEY`/`ARES_API_KEY` роль наследует его, если не задаёт собственный явный env ключа (`ARES_<ROLE>_API_KEY`/`api_key_env`). Session-level `model_change`, реально меняющий провайдера/base URL, очищает `ProviderID` и пересчитывает ключ роли под фактический провайдер (тем же резолвером), поэтому ход идёт с ключом этого провайдера (или `""`), а не с ключом исходного провайдера роли; `model_change` на ТОТ ЖЕ endpoint (провайдер без учёта регистра, base URL без учёта регистра и хвостовых `/`) сохраняет `ProviderID` и корзину провайдера (например, `alibaba` за прокси-`base_url`). Любая ошибка резолвера ключа (`ResolveRoleAPIKey`, например битый `key_enc`) даёт пустой ключ (fail-closed) — старый ключ провайдера не возвращается. CLI `--provider`/`--model` (`applyPrimaryOverrides` — единая точка для `ares run`, `ares rpc`/`buildRuntime` и primary/session-роли) сбрасывает `ProviderID` только при реальной смене провайдера/base URL, пересчитывает ключ под новый endpoint (явный `api_key_env`/`ARES_<ROLE>_API_KEY` роли сохраняется) и применяется в `run`, `rpc` и `buildRuntime`.
  Сохранённый ключ используется в рантайме только для запросов — он не копируется в окружение процесса и в
  строки `settings`; расшифрованные сохранённые ключи, ключи из `KeyEnv`/`api_key_env` и секретные
  значения `env` из `mcp.json` (ключи, содержащие `API_KEY`, `TOKEN`, `SECRET`, `PASSWORD`) регистрируются
  через `security.RegisterSecret`, поэтому `security.Redact`/`RedactAny` маскируют их (а также env-значения
  `*_API_KEY` и `*_TOKEN` от 12 символов с буквой). Legacy-миграция, `ares setup`, поток «Провайдеры» →
  «Подключиться» в TUI (по финальному изменённому provider/base URL), веб-поле `api_key` и ввод
  ключа в `/model` сохраняют ключи под id сопоставленного пресета или `custom`; ключи корзины `custom`
  РАЗРЕШАЮТСЯ в рантайме для произвольных/несопоставленных endpoint'ов. Ошибка расшифровки (локализуется с
  учётом `ARES_LANG` резолвера) — ошибка `New`/`PersistSettings`/`RefreshProviderKeys`.
  `RefreshProviderKeys` перечитывает `Config`/`Roles` из env + базы без записи настроек и env
  (используется TUI/web после изменения ключей).
- **Перенос legacy-ключей**: при старте `config.LoadSettings` один раз переносит legacy-строки базы
  `AI_API_KEY`/`ARES_API_KEY` в `provider_keys` как активный ключ `default` для пресета, сопоставленного
  по действующим `ARES_PROVIDER`/`ARES_BASE_URL` (нет совпадения → `custom`), затем удаляет legacy-строки
  (в окружение они больше не экспортируются). Если у провайдера уже есть именованные ключи, legacy-строки
  удаляются без импорта. Env процесса `AI_API_KEY`/`ARES_API_KEY` по-прежнему работает как явное
  переопределение рантайма.
- **Управление**: менеджер именованных ключей в коде `providerkeys.go` (экраны пикер провайдера → список
  ключей: добавить, сделать активным, обновить секрет, переименовать, удалить с подтверждением; прямые
  unit-тесты, входа из `/settings` больше нет — см. [tui.md](tui.md)),
  меню `/settings` → «Провайдеры» (потоки «Подключиться» и «Список подключённых»: статус каждого
  провайдера без секретов, подключить/сменить ключ как активный или `default`, выбрать активный ключ при нескольких, отключить = удалить ключи только этого
  провайдера одной транзакцией, использовать модель провайдера в текущей сессии, видимость моделей;
  `Runtime.SaveProviderKey`/`SetActiveProviderKeyFor`/`DisconnectProvider`/`ProviderKeySummaries`/
  `ProviderKeyStatus`, `settings.DB.DeleteProviderKeys`, живое обновление `RefreshProviderKeys`;
  «Проверить подключение…» через `Runtime.ProbeProvider` — живой минимальный запрос, переиспользующий
  клиент пробы `self_config` (`MaxTokens: 8`, таймаут ≤60 с) с рантайм-настройками модели из
  `providers.ResolveModelRuntimeSettings` (`headers`/`bearerAuth`/`maxTokensField`/`disableReasoningEffort`;
  провайдеры с авторизацией только через заголовок проходят пробу), ключ проверяемого провайдера через
  `ResolveRoleAPIKey` (никогда ключ другого провайдера), результат `OK`/задержка мс/источник ключа (`db` —
  имя + `…last4`, env — только имя переменной, локальный, нет)/маскированный URL/ошибка с
  `Redact`+`MaskURLSecrets`; «Импорт из OpenCode (opencode.json)…» через `PreviewOpenCodeImport` →
  `ApplyOpenCodeImport` — JSONC-парсер (комментарии, висячие запятые, лимит 8 МиБ), превью без секретов,
  sha256-проверка неизменности файла между превью и применением, литеральные `apiKey` из OpenCode хранятся
  только зашифрованно в `provider_keys` (никогда в `models.json`), `{env:VAR}` → `keyEnvs`/заголовки
  `${VAR}`, литеральные секретные заголовки не переносятся (предупреждение) — любое имя заголовка с
  `authorization`/`api-key`/`api_key`/`apikey`/`token`/`secret`/`cookie`/`password`/`private-key`/
  `privatekey`/`subscription-key`/`functions-key`/`rapidapi-key` (например `X-Goog-Api-Key`,
  `Proxy-Authorization`, `Cookie`, `X-Auth-Token`, `Ocp-Apim-Subscription-Key`); чистые шаблонные значения
  сохраняются: значение должно содержать `${VAR}`/`{apiKey}`/`{env:VAR}`, а после удаления всех шаблонов,
  пробелов/разделителей (`:`, `=`, `,`, `;`) и отбрасывания известных слов схем авторизации
  (`Bearer`/`Basic`/`Token`/`Digest`/`Negotiate`/`NTLM`) не должно оставаться ничего другого; любой
  оставшийся литеральный фрагмент — даже короткий — считается секретом, поэтому `Bearer sk-literal-123456789 ${TOKEN}`
  и `Bearer ${TOKEN} sk-short` пропускаются (предупреждение), а `Bearer ${TOKEN}`/`Basic ${AUTH_B64}`/`${A}${B}`
  переносятся; ссылки `{file:...}` не переносятся (предупреждение), поля
  существующего `models.json` сохраняются поле-в-поле через
  `providers.BuildMergedModelsJSON` с валидацией тем же путём `Load`, атомарная запись `models.json` (0600,
  откат при ошибке) и живое обновление `RefreshProviderKeys`),
  поток «Провайдеры» → «Подключиться»/«Список подключённых» и ввод ключа в `/model` (отключение через
  «Список подключённых» → действия → «Отключить провайдер» удаляет все ключи только выбранного
  провайдера), поле `api_key`
  веб-API настроек (см.
  [web.md](web.md)) и `ares setup`. Поведение `apiKey`/`keyEnv` из `models.json` не изменилось (см. «Свои
  провайдеры и модели»).
`roles.json`, необязательный `<каталог настроек>/models.json` (свои провайдеры/модели для меню TUI, см.
выше), необязательный `<каталог настроек>/mcp.json` (MCP-серверы stdio и streamable HTTP, см.
[mcp.md](mcp.md); из корня репозитория не копируется) и `<каталог настроек>/plugins/` (каталоги плагинов, см.
[plugins.md](plugins.md)) по-прежнему обычные файлы; `<каталог настроек>/update-check.json` — кэш проверки
самообновления (0600, TTL 12 ч, поля включая `latest_tag`/`skipped_tag`; см. [evolution.md](evolution.md));
каталоги `data`/`knowledge` не изменились.

См. `.env.example` (справочник имён переменных окружения). Ключевые переменные: `AI_API_KEY` (или `ARES_API_KEY`; необязательное явное переопределение, важнее сохранённых именованных ключей),
`ARES_PROVIDER` (`openai`|`anthropic`), `ARES_MODEL` (`deepseek-flash`), `ARES_BASE_URL`,
`ARES_MAX_TOKENS` (8192 для Anthropic; явное положительное значение действует и для OpenAI-совместимых — см. «Свои провайдеры и модели»; дефолтный лимит запроса для OpenAI-совместимых — 16384, клампится лимитом вывода модели), `ARES_REASONING_EFFORT` (`minimal|low|medium|high|xhigh|max`; пусто = не задан), `ARES_LLM_TIMEOUT` (секунды, 120),
`ARES_LLM_RETRIES` (повторы временных ошибок LLM, по умолчанию 2; `0` отключает; невалидное/отрицательное → 2),
`ARES_CONTEXT_WINDOW` (явное окно контекста модели в токенах; приоритет: список моделей провайдера —
`GET <base>/models`, поля окна `context_length`/`context_window`/`max_context_length`/
`max_model_len`/`max_input_tokens`/`input_token_limit` и вложенный `limit.context` (а также те же поля
и `limit.context` внутри `top_provider`, напр. OpenRouter), поля лимита вывода `max_output_tokens`/
`max_completion_tokens`/`output_token_limit` и вложенный `limit.output` (и `top_provider.*`) — > явный
`ARES_CONTEXT_WINDOW` > окно модели из справочника моделей (встроенные пресеты провайдеров и
поле `context` у модели в `models.json`, без обращения к сети) > 128000; явный лимит используется,
если провайдер окно не сообщил). Один запрос заполняет оба лимита (`llm.DetectModelLimits`/
`CachedModelLimits`): обнаруженный `limit.output`/`max_output_tokens` применяется как `maxTokens`
модели (ставит `MaxTokensLimit` Anthropic-планировщика и клампит `OpenAIMaxTokens`/`Config.MaxTokens`),
пока детект включён. `ARES_MODEL_CONTEXT_DETECT` (`0`/`false`/`off`/`no` отключает автоопределение
окна/лимита вывода у провайдера; по умолчанию включено; при отключении остаются явный
`ARES_CONTEXT_WINDOW`, окно из справочника моделей, иначе 128000, а `maxTokens` берётся только из
справочника),
`ARES_COMPACT_RESERVE` (16384), `ARES_COMPACT_KEEP_TOKENS` (20000),
`ARES_LANG` (`en`|`ru`),
`ARES_<ROLE>_PROVIDER/_MODEL/_BASE_URL/_API_KEY/_REASONING_EFFORT/_LLM_TIMEOUT`,
`ARES_HOME`, `ARES_DATA_DIR` (`<каталог настроек>/data`), `ARES_KNOWLEDGE_DIR` (`$ARES_DATA_DIR/knowledge`),
`ARES_KNOWLEDGE_SYNC_REMOTE` / `ARES_KNOWLEDGE_SYNC_BRANCH` / `ARES_KNOWLEDGE_SYNC_TOKEN` (git-синхронизация
хранилища знаний — remote, ветка и GitHub-токен; токен — секрет и не пишется в конфиг/логи; см.
«Синхронизация хранилища знаний (git vault)» ниже),
`ARES_WORKSPACE`, `ARES_MAX_STEPS` (0 = без ограничения шагов; положительное число — лимит),
`ARES_MAX_COST_USD` (глобальный бюджет стоимости хода в USD; 0 = выключен по умолчанию; см. «Бюджет стоимости хода» ниже),
`ARES_KNOWLEDGE_AUTO_CONTEXT` (по умолчанию `1`; `0`/`false`/`off`/`no` отключает авто-блок знаний; см. ниже),
`ARES_AGENTS_FILE` (путь к `agents.json`; обязан существовать;
относительный — от каталога настроек), `ARES_ROLES_FILE`, `ARES_GITHUB_REPO`, `ARES_UPSTREAM_REPO`,
`ARES_PORT`, `ARES_HOST`, `ARES_WEB_TOKEN` (Bearer-токен веб-API: на loopback опционален — пусто значит
без токена; на не-loopback бинде при пустом значении генерируется случайный 32-байтный hex-токен и
печатается в URL; явное значение защищает и loopback — см. [web.md](web.md)), `ARES_TUI` (`line`|`full`|`auto`), `ARES_OPEN_SESSION` (id сессии для старта TUI:
открывает её, если она существует и primary-capable; используется плавным перезапуском; неверный/чужой/
subagent-id молча откатывает к обычному старту; см. [evolution.md](evolution.md)), `ARES_THEME`
(`dark`|`light`|`mono`),
`ARES_QUEUE_MODE` (`queue`|`steer`, по умолчанию `queue`; хранится в `ares.db`, переключается Ctrl+Enter в TUI),
`ARES_TOOL_EXECUTION` (`parallel` по умолчанию | `sequential`; неизвестное → `parallel`),
`ARES_STEERING_MODE` / `ARES_FOLLOWUP_MODE` (`one-at-a-time` по умолчанию | `all` — режим опроса очередей
steering/follow-up; неизвестное/пустое → `one-at-a-time`),
`ARES_SRC_DIR` (`<каталог настроек>/src`, т.е. `~/.ares/src`), `ARES_SRC_URL` (git URL/локальный путь
репозитория исходников АРЭС), `ARES_GO_SDK_DIR` (родитель каталога `go/` для Go SDK; по умолчанию —
каталог настроек, т.е. SDK ставится в `~/.ares/go`), `ARES_GO_DL_URL`, `ARES_GO_NO_PATH`,
`OPENCODE_API_KEY` (ключ OpenCode Go: рантайм-fallback через `KeyEnv` пресета `opencode-go`, когда
`AI_API_KEY`/`ARES_API_KEY` пуст; не копируется в `ares.db`/env; то же действует для стандартных env-ключей
других пресетов: `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`,
`OPENROUTER_API_KEY`, `GROQ_API_KEY`, `MISTRAL_API_KEY`, `XAI_API_KEY`, `ZHIPU_API_KEY`/`ZAI_API_KEY`,
`MOONSHOT_API_KEY`, `MINIMAX_API_KEY`/`MINIMAX_CN_API_KEY`, `CEREBRAS_API_KEY`, `TOGETHER_API_KEY`,
`FIREWORKS_API_KEY`, `HF_TOKEN`, `NVIDIA_API_KEY`, `BASETEN_API_KEY`, `DEEPINFRA_API_KEY`,
`SILICONFLOW_API_KEY`, `SILICONFLOW_CN_API_KEY`, `DASHSCOPE_API_KEY`,
`ALIBABA_TOKEN_PLAN_API_KEY`, `QWEN_TOKEN_PLAN_API_KEY`, `KIMI_API_KEY`, `STEPFUN_API_KEY`,
`CHUTES_API_KEY`, `REQUESTY_API_KEY`, `AI_GATEWAY_API_KEY`),
`ARES_SCOPED_MODELS` (шаблоны ограничения списков моделей через запятую, см. ниже), `ARES_UPDATE_CHECK`
(`0`/`false`/`off`/`no` отключает стартовую проверку обновлений в TUI; по умолчанию включено),
`ARES_STATUS_CONTEXT` (`0`/`false`/`off`/`no` скрывает строку занятого контекста над футером
полноэкранного TUI; по умолчанию включена; переключается на лету в `/settings` → «Строка контекста»,
хранится в `ares.db`; строка показывает последнюю usage-запись активной сессии: занято / окно (процент) ·
кэш · свободно),
`ARES_MOUSE` (`0`/`false`/`off`/`no` отключает реакции на мышь в полноэкранном TUI: терминал
не включает репортинг мыши и оставляет нативное выделение текста; по умолчанию включено; см.
[tui.md](tui.md), «Мышь»),
`ARES_UPDATE_API_URL` (базовый адрес GitHub API для проверки обновлений; по умолчанию
`https://api.github.com`; см. [evolution.md](evolution.md), «Обновление из GitHub-релизов»).

Каталог настроек — `~/.ares` (`%USERPROFILE%\.ares` на Windows), переопределяется `ARES_HOME` (читается
только из окружения процесса, не из базы настроек и не из `.env`); относительные пути (`data`, `roles.json`,
устаревший `.env`) считаются от него. При запуске (CLI/TUI/web) отсутствующие в каталоге настроек `.env`,
`roles.json` и `data/` копируются туда из корня репозитория АРЭС; оригиналы не изменяются, при ошибке
переноса работа продолжается в корне репозитория. База настроек `ares.db` загружается при старте в
CLI/TUI/web (включая `--help`, чтобы `ARES_LANG` из неё влиял на справку); переменные окружения процесса
не перетираются.

### Политика разрешений инструментов (`permissions_policy`)
Вызовы инструментов могут проходить через политику allow/ask/deny, хранящуюся в таблице SQLite `settings`
под ключом `permissions_policy` как JSON `{"rules":[{"tool","role","match","action","simple_only"}],"read_only_shell":"ask|deny"}`.
Редактируется в полноэкранном TUI `/settings` → «Разрешения» (новых слэш-команд нет: встроенных команд
по-прежнему 14); `Runtime.LoadPermissionsPolicy`/`SavePermissionsPolicy` читают/пишут её (чтение открывает
только существующую `ares.db` и не создаёт её; пустая/отсутствующая политика = разрешено всё, полная обратная
совместимость). Сохранение сначала валидирует (`permissions.Policy.Validate`: ≤200 правил, непустой `tool`,
`action` ∈ allow/ask/deny, `simple_only` только для `shell_exec`, `read_only_shell` ∈ allow/ask/deny), затем
пишет БД и сразу применяет политику к общему потокобезопасному `permissions.Manager` в `Runtime` — следующий
preflight инструмента уже идущего хода видит новую политику. Битый JSON/невалидная политика в БД:
`LoadPermissionsPolicy` возвращает ошибку, а `permissionManager` деградирует к пустой политике (allow all) без
падения старта. В полноэкранном TUI права конкретного агента/субагента можно посмотреть (read-only, ничего не
меняется и `ares.db` не создаётся) в `/agent` → «Настройки агентов…» → агент → «Права…»: тулы роли и
ограничения, применимые к агенту правила политики и итоговое решение по каждому тулу (см. [tui.md](tui.md),
«/agent»).
- Сопоставление (`permissions.Policy.Evaluate`): стартовое решение — `allow`; для `shell_exec` у роли только
  для чтения (`reviewer`, `plan`, `explore`, без учёта регистра) непустой `read_only_shell` (`ask`/`deny`;
  `allow` = по умолчанию) задаёт стартовое решение. Затем `rules` перебираются по порядку, и побеждает
  **последнее подошедшее правило** (специфичные `allow` ставьте ПОСЛЕ общих `ask`). `tool` (обязателен) и
  `role` (необязателен) — wildcard: `*` — любые руны, включая `/` и `\`; `?` — одна руна; `role` матчится
  без учёта регистра, имена инструментов — как записаны (распознавание встроенного `shell_exec` в
  `read_only_shell`/`simple_only` — без учёта регистра). `match` (необязателен) сверяется с предметом вызова:
  `command` для `shell_exec`, `path` для любого тула со строковым `path` (пустой предмет матчится только
  шаблоном, матчащим пустую строку, например `*`). Явное правило (например с `role`) всегда перекрывает
  стартовое `read_only_shell`. `simple_only: true` (допустим только для `shell_exec`) заставляет правило
  пропускать команды с shell-операторами/подвыражениями `;`, `|`, `&`, `>`, `<`, `` ` ``, `\n`, `\r`, `(`,
  `)`, `@`, `{`, `}` (покрывает `$(...)` и PowerShell-подвыражения `(...)`/`@(...)`/script blocks `{...}`,
  которые выполняют pipeline в позиции аргумента даже у нативных программ) — белый список `go test*` нельзя
  обойти командой `go test ./...; Remove-Item ...` или `go test (Set-Content ...)` (она провалится в
  следующие правила/ask). Правила без `simple_only` сравнивают сырую строку команды.
- «Разрешить на эту сессию» (`PermissionSession`) запоминается в памяти `permissions.Manager` по `sessionID`
  и точной команде (`shell_exec`)/точному вызову (`path` или сериализованные аргументы): переживает ходы
  (новые `AgentSystem` того же `Runtime` его помнят), **никогда не пишется в БД**, теряется при перезапуске,
  никогда не перекрывает правило `deny`, ограничен 2000 грантами на сессию; `/settings` → «Разрешения» →
  «Сбросить запомненные разрешения на сессии» очищает их сразу.
- Интерактивное подтверждение доступно только primary-ходу полноэкранного TUI (колбэк `AskPermission`); в
  построчном TUI, `ares run`, RPC, web и **у всех субагентов** колбэка нет: `ask` безопасно отклоняется сразу
  (парный tool-результат `Error: Blocked: ...`, ход продолжается и модель видит причину; ничего не виснет, из
  фоновых горутин модальных окон нет). В полноэкранном диалоге Esc и Ctrl+C означают **запрет** (никогда не
  разрешение); сводка маскируется (`security.MaskURLSecrets`) и усекается. Разрешение политики не ослабляет
  встроенные path guards (`.git`, `.env*`, `data`, symlink/workspace-проверки по-прежнему действуют).
- Безопасный пресет (`permissions.SafePreset`, `/settings` → «Разрешения» → «Применить безопасный пресет»):
  `self_reset` → `deny`; весь `shell_exec` → `ask` по умолчанию, но простые `go build*`/`go vet*`/`go test*`/
  `go list*`/`git status*`/`git diff*`/`git log*`/`git show*` без shell-операторов/подвыражений → `allow`
  (простые проверки работают и у субагентов, а цепочки/перенаправления/подвыражения им запрещены и
  спрашиваются в основном TUI). Затем безопасный пресет перекрывает auto-allow обратно в `ask` для флагов
  запуска внешних программ: `-exec`, `-toolexec`, `--exec`, `--toolexec` (Go flag принимает оба написания),
  `--ext-diff` и `--textconv`, каждый после пробела или табуляции (например `go test -exec cmd`,
  `go test\t-exec`, `git diff --ext-diff`) — last-match-wins ставит эти правила после allow. `edit`/
  `self_write`/`workspace_write`/`mcp_*` остаются `allow` (path guards как раньше). «Сбросить по
  умолчанию» сохраняет пустую политику allow all.

### Ограничение списков моделей (`ARES_SCOPED_MODELS`)
`ARES_SCOPED_MODELS` — шаблоны моделей через запятую, ограничивающие, какие модели предлагаются в меню
выбора. Разбор (`config.ParseScopedModels`): деление по `,`, trim, пустые элементы отбрасываются, дубли
удаляются без учёта регистра с сохранением первого написания; пусто/не задано — все модели. Сопоставление
(`providers.InScope`): без учёта регистра; `*` — любая последовательность рун, включая `/`, `?` — одна
руна; шаблон с `/` сверяется с `providerID/modelID` (id пресета или провайдера из `models.json`; для
моделей с `/` в id, например у OpenRouter, нужны `openrouter/*` или полный путь вроде
`openrouter/openai/gpt-4o-mini`); шаблон без `/` сверяется только с id модели. Ограничение действует только
на предлагаемые списки: пикер `/model` в TUI (провайдер без моделей в scope не даёт строк пресетов; строка
текущей модели сохраняется и не дублируется; «своя модель…» есть всегда), шаг выбора модели потока
«Провайдеры» → «Подключиться» в `/settings`
(при нуле моделей в scope список пропускается и сразу вводится id модели с подсказкой модели по умолчанию) и
список моделей в веб-настройках (`GET /api/settings` `providers[].models` фильтруется по провайдеру; записи
провайдеров остаются даже с пустым списком). Явный выбор не ограничивается: `/model <arg>`, `--model`,
модели ролей (`roles.json`/per-role env) и ручной ввод «своя модель…» принимают модели вне scope. Флаг CLI
`--models <list>` (`run`/`tui`/`web`/`rpc`) переопределяет переменную для процесса и сохраняется после смены
настроек; см. [cli-rpc.md](cli-rpc.md), «Дополнительные флаги».

### OpenCode Go
`opencode-go` — пресет подписки OpenCode Go из OpenCode Console (https://opencode.ai/console/go; подсказка
ключа — https://opencode.ai/console): API `openai`, OpenAI-совместимый base URL Chat Completions
`https://opencode.ai/inference/go/openai/v1` (шлюз переводит каждую Go-модель в запрошенное семейство API;
Anthropic-совместимый альтернативный base URL `https://opencode.ai/inference/go/anthropic` можно задать
переопределением в `models.json`), модель по умолчанию `kimi-k3`. Встроенный список моделей — статичный
снимок всех 34 chat-моделей из `GET https://opencode.ai/inference/go/openai/v1/models` (только
`type: "chat"`, без `decision`/`embedding`): `limit.context` → окно контекста, `limit.output` →
`maxTokens`, `cost.text` → цены, `name` модели → `desc` (например, `kimi-k3`, `deepseek-v4.1-flash`,
`deepseek-v4-pro`, `glm-5.4`, `glm-5.3`, `grok-4.7`, `gpt-6-luna`, `claude-haiku-5-5`, `qwen3.8-max`,
`muse-ember-1.1`, `subq-savant-1.5`, …); живой список на https://opencode.ai/inference/go/v1/models со временем
меняется — переопределяйте/добавляйте модели через `models.json`. У пресета `KeyEnv: "OPENCODE_API_KEY"` (метаданные; `providers.Load` не копирует его в `Provider.APIKey`).
Во время работы ключ разрешает `app.providerKeyResolver` (`app.New`, `PersistSettings`,
`RefreshProviderKeys`): явный env `AI_API_KEY`/`ARES_API_KEY` (или `ARES_<ROLE>_API_KEY`/`api_key_env` роли)
> активный сохранённый именованный ключ сопоставленного пресета провайдера (см. «API-ключи (именованные,
зашифрованные)») > переменная окружения `KeyEnv` — `OPENCODE_API_KEY`, если у провайдера, сопоставленного
для конфига (или для переопределения роли своим provider/base URL), задан `KeyEnv` и переменная непуста.
Env-fallback используется для запросов (во всех интерфейсах: `run`, `rpc`, `tui`, `web`) БЕЗ записи в
`ares.db` или окружение процесса. Выбор пресета/модели `opencode-go` в TUI (`/model`, поток
«Провайдеры» → «Подключиться» в `/settings` с пустым вводом ключа) не сохраняет `OPENCODE_API_KEY`
куда-либо ещё; в базу ключ попадает только если пользователь его ввёл, «Подключиться» применил явный
`apiKey` из `models.json` или именованный ключ сохранён через `/settings` → «Провайдеры» → «Список
подключённых» → действия. Ротация `OPENCODE_API_KEY` в
окружении действует со следующего запуска/перезагрузки; ключ также можно сохранить через
«Провайдеры» → «Подключиться» (или действие в «Списке подключённых») или `AI_API_KEY`. Ключ должен быть
персональным ключом API, созданным в OpenCode Console → API keys → Create API key (`oc_sk_...`,
Expiration: Never, Models only), а не OAuth-токеном входа. Тарифы подписки (Go $10/мес, Go Plus, Go Teams; общий
месячный лимит с окнами 5 часов = 20% и неделя = 50% — см. Console/документацию). Аутентификация:
`Authorization: Bearer <Console API key oc_sk_...>`.

Требования клиента, которые соблюдает АРЭС (нужны OpenCode Go для маршрутизации/кэша промптов):
- `User-Agent: ares/<версия>` во всех LLM-запросах (все провайдеры; версия из `buildinfo.Version` без
  ведущей `v`, пусто → `ares/dev`);
- стабильный `x-opencode-session: ses_<сессия>` на разговор — тот же id для сжатия и сводок ветки этой
  сессии; субагенты используют свой `ses_<childID>`; эфемерные прогоны (`--no-session`) получают
  случайный `ses_...`, стабильный на весь прогон. Пробы ключа (`self_config` validate и
  `Runtime.ProbeProvider`/`ProbeProviderWithKey`/`ProbeProviderWithKeyAt`) тоже его отправляют
  (`ses_probe_<hex>`, если у модели нет явного заголовка `x-opencode-session` из `models.json`) — иначе
  OpenCode Go отвечает `400 MissingSessionID` раньше проверки ключа.

Заметки об ошибках: 401 — неверный/истёкший/отозванный/неполный ключ; 403 `EntitlementError` («OpenCode
Go subscription required»), если у workspace нет активной подписки Go; бесплатные чат-модели возвращают
403 сторонним клиентам (используйте платные/Go-модели); настройки приватности/региона workspace могут
ограничивать часть моделей (Global region / training opt-in — задаются в Console). Эндпоинт
usage/лимитов `https://opencode.ai/inference/go/v1/usage` — бесплатный `GET` с `Authorization: Bearer
<ключ>`, не тратящий генерацию/лимиты; пробы ключа используют его как предпроверку: `401` сразу даёт
локализованное сообщение «невалиден/истёк/отозван» без chat-запроса, `403` — сообщение сервера (ключ
валиден, подписки Go нет) тоже без chat-запроса, а прочие статусы/сетевые ошибки переходят к обычной
минимальной chat-пробе. Подсказка к ошибке `401`/`403` локализована (`en`/`ru`) и указывает на меню
Providers / `AI_API_KEY` / env.

### Агенты (`agents.json`)
Ищется `ARES_AGENTS_FILE` (обязан существовать; относительный путь — от каталога настроек) →
`<каталог настроек>/agents.json` → `<ARES_DATA_DIR>/agents.json`; без файла — встроенные агенты плюс
legacy `roles.json` (см. ниже). Файл — строгий JSON: неизвестные поля отклоняются.

Верхний уровень: `default_agent` (по умолчанию `orchestrator_smart`; основной агент новых сессий и
CLI-прогонов) и `agents` — карта `id → агент`. Поля агента:

| поле | значение |
|------|----------|
| `description` | человекочитаемое описание |
| `mode` | `primary` \| `subagent` \| `all` (для нового кастомного по умолчанию `primary`) |
| `model` | строка `"пресетID/модельID#effort"` (или просто `"модельID"`), объект `{"preset", "model", "thinking"}` или `null` |
| `fallback` | упорядоченный список (до 8) резервных моделей `"пресет/модель[#effort]"` или `"модель[#effort]"`, пробуемых при сбое основного провайдера (429/5xx/сеть/таймаут/401/402/403/404, ошибки баланса/квоты) |
| `thinking` | `minimal`\|`low`\|`medium`\|`high`\|`xhigh`\|`max`; важнее `#effort` из `model` |
| `system` | системный промпт (обязателен, непустой, для нового кастомного агента) |
| `tools` | `"*"` или список имён тулов (обязателен для нового кастомного; `delegate` здесь запрещён) |
| `can_delegate` | разрешить тул `delegate` |
| `delegate_to` | список id агентов; `[]` = никому; по умолчанию для делегирующего кастомного — все остальные не-скрытые агенты с режимом `subagent`/`all`; дефолтные списки (включая `orchestrator_smart`: `worker`, `reviewer`, `worker-very-smart`, `explore`) фильтруются при `disabled` у цели, а явный `delegate_to` на отключённую роль — ошибка валидации |
| `max_steps` (алиас `steps`) | лимит шагов агента; `0` = без ограничения; по умолчанию наследует `ARES_MAX_STEPS` |
| `max_cost_usd` | бюджет стоимости корневого хода в USD включая делегированных субагентов; число `>= 0`, `0` = без лимита (по умолчанию); при `> 0` важнее глобального `ARES_MAX_COST_USD`; см. «Бюджет стоимости хода» |
| `provider` | `openai` \| `anthropic` |
| `base_url` | явный endpoint |
| `api_key_env` | имя env-переменной для ключа агента |
| `hidden` | скрыт из пикеров/списков субагентов и списков делегирования по умолчанию, но запускаем и делегируем по явному имени |
| `disabled` | `true` удаляет агента (встроенного или кастомного) из конфигурации |

Разрешение модели: `пресетID` ищется через `providers.Load(settingsDir)` (встроенные пресеты +
`models.json`, без учёта регистра) и даёт API, base URL, модель пресета и `RoleConfig.ProviderID`
(канонический id пресета/models.json, например `alibaba` — по нему выбирается корзина ключа в
`provider_keys`); `#effort` задаёт reasoning effort (`minimal|low|medium|high|xhigh|max`); явный
`thinking` важнее `#effort`. Явные `provider`/`base_url` перекрывают значения пресета: `provider` — это
тип API (`openai`/`anthropic`, без учёта регистра) или id провайдера из пресетов/models.json (`alibaba`,
`deepseek`, ...). Тип API без `base_url` сбрасывает base URL из пресета, чтобы применился дефолт
провайдера (например, `model: "opencode-go/kimi-k3"` + `provider: "anthropic"` →
`https://api.anthropic.com`), и очищает `ProviderID`; id провайдера ставит `ProviderID` в канонический id
пресета, `provider` в API пресета и, без `base_url`, берёт base URL пресета (он НЕ сбрасывается); явный
`base_url` всё равно важнее, а `ProviderID` остаётся (прокси к известному провайдеру). Неизвестная строка
провайдера — локализованная ошибка (`roles.error.agentProviderIDUnknown`). Семантика `provider` в legacy
`roles.json` не изменилась (`openai`/`anthropic`); при наличии `agents.json` legacy `roles.json` всё ещё
может задать `base_url`, если `agents.json` не задал его явно. Модель без `/` используется как имя модели
с дефолтами; неизвестный пресет или недопустимый effort — локализованная ошибка. Env-переопределение роли
`ARES_<ROLE>_PROVIDER` (тип API) перекрывает явный `provider` и очищает `ProviderID`.

Резервные модели (`agents.json` `"fallback": ["alibaba/qwen4-max", ...]`): до 8 строк, каждая разбирается как
`model` (`"пресет/модель[#effort]"`; `"модель[#effort]"` без пресета сохраняет провайдера/base URL/`ProviderID`
роли); неизвестный пресет или неверный `#effort` — локализованная ошибка загрузки `agents.json`
(`roles.error.presetNotFound` / `roles.error.agentThinking`), дубликаты — `roles.error.agentFallbackDuplicate`,
больше 8 — `roles.error.agentFallbackTooLong`; вложенных fallback нет. Список редактируется в TUI через
`/settings` → «Fallback» и «Провайдеры» → «Модели» → «Добавить в fallback» / «Убрать из fallback»
(`roles.SetAgentFallback`: обрезанные непустые уникальные спецификации, ≤8, атомарная запись с отступом 2 с
сохранением прочих полей; пустой список удаляет поле; роли перезагружаются, при ошибке файл откатывается).
Список сохраняется при `SetAgentModel`/`ResetAgentModel`/`WriteAgentsContent` и
доступен как `RoleConfig.FallbackModels`. В рантайме `AgentSystem.Run` резолвит кандидатов через
`roles.ResolveFallbackModels` (очищает у кандидата `APIKey`/`APIKeyEnv`/вложенный fallback), пропускает
кандидата, совпадающего с основной моделью, резолвит ключ каждого кандидата через `Runtime.ResolveFallbackKey`:
кандидат на ТОМ ЖЕ провайдере/endpoint, что базовая роль, наследует разрешённый ключ базовой роли
(`runCfg.APIKey`, включая ключ из `api_key_env`/`ARES_<ROLE>_API_KEY` роли); кандидат на ДРУГОМ endpoint
получает только глобальный `AI_API_KEY`/`ARES_API_KEY`, активный ключ своего бакета `ProviderID`/`MatchIn`
или `KeyEnvList()` — никогда ролевой `api_key_env`/`ARES_<ROLE>_API_KEY` (fail-closed при ошибке
резолвера), и пропускает кандидата с пресетом `needsKey: true` без ключа (если нет `LLMFactory`). Fallback
пробуется внутри текущего хода только после исчерпания ретраев основной модели или
при 401/402/403/404 либо ошибке баланса/квоты (`insufficient_balance`, `insufficient_quota`, `quota exceeded`,
`credit balance`, `billing`, `payment required`, `arrearage`, `欠费`, `余额不足` … в любом статусе — например,
Anthropic 400 `credit balance is too low`, OpenAI 429 `insufficient_quota`, DeepSeek 402 `Insufficient
Balance`); HTTP 402 не является временной ошибкой и не ретраится (сразу идёт fallback), а 429/5xx ретраятся
по `ARES_LLM_RETRIES` и затем дают fallback. Только для ошибки
провайдера/сети/таймаута/авторизации/404/нехватки денег — не при отмене контекста
(Esc/Ctrl+C), не после уже отправленных дельт стрима основной модели (без дублирования текста) и не при
переполнении контекста (этот путь остаётся за существующим `RecoverOverflow`/компакцией). Первый сработавший
кандидат становится активной LLM до конца хода (следующие шаги с tool calls идут на него без повторного
вызова упавшего primary; следующий ход снова начинает с основной модели роли); usage пишется с
провайдером/моделью/effort кандидата и испускается событие `fallback` (`type: "fallback"`, `message:
"пресет/модель"`, без секретов); если все кандидаты не сработали — возвращаемая ошибка оборачивает ошибку primary и причину каждого
упавшего кандидата (`primary; fallback <метка>: <ошибка>`, поэтому `errors.Is`/`errors.As` для primary
продолжают работать), а кандидат, отстримивший дельты и затем упавший, прерывает перебор — возвращается его
собственная ошибка (с меткой), а уже показанный текст сохраняется как частичное assistant-сообщение. Без
`fallback` поведение прежнее.

Слияние и приоритет: env-переопределения роли `ARES_<ROLE>_*` (верхний регистр: буквы/цифры сохраняются,
остальные символы → `_`; `worker-very-smart` → `VERY_SMART`, `orchestrator_smart` → `ORCHESTRATOR_SMART`,
кастомный агент `foo` → `ARES_FOO_MODEL`/`_BASE_URL`/`_API_KEY`/`_PROVIDER`/`_REASONING_EFFORT`/`_LLM_TIMEOUT`)
> `agents.json` > legacy `roles.json` > встроенные дефолты (по полям: `roles.json` может переопределять
любого существующего агента — встроенного или кастомного из `agents.json` — но только поля, которые
`agents.json` явно не задавал; env важнее обоих). При наличии `agents.json` набор агентов — встроенные +
записи из `agents.json`; `disabled: true` удаляет агента; `roles.json` не добавляет новых агентов,
`replace_defaults` игнорируется. Без `agents.json` сохраняется прежняя семантика `roles.json`.

Валидация: новому кастомному агенту нужны непустые `system` и `tools`; id — без пробелов и `/`;
в полноэкранном TUI кастомные агенты создаются и удаляются прямо в интерфейсе: `/agent` → «Настройки
агентов…» → «+ Добавить агента…» (пошаговый мастер: id с валидацией, описание, режим, модель, обязательный
системный промпт, пресет инструментов или ручной выбор, `can_delegate`; сохранение через `roles.AddAgent`
со strict-проверкой схемы и атомарной записью) и «Удалить агента» (только не-встроенные; `roles.DeleteAgent`
удаляет лишь запись `agents.<id>` из `agents.json` — роль, заданная только в legacy `roles.json`, не
удаляется, и TUI показывает `tui.agent.deleteNotInFile`);
`default_agent` должен существовать, не быть disabled/hidden и иметь режим `primary` или `all`; каждая цель
`delegate_to` должна существовать, не быть disabled и иметь режим `subagent` или `all` (агента только с
`primary` нельзя делегировать; агента только с `subagent` нельзя сделать основным по умолчанию; явный
`delegate_to` на отключённую роль — ошибка, но унаследованные встроенные/сгенерированные списки по
умолчанию автоматически отбрасывают disabled-цели, например `{"agents":{"explore":{"disabled":true}}}`
загружается и убирает `explore` из дефолтного списка `orchestrator_smart`); тулы
проверяются по доступным (имена `mcp_*` и `plugin_*` допускаются; `delegate` в `tools` запрещён). Явный
список `tools` в `agents.json` (без `"*"`) — строгий allowlist (`RoleConfig.ToolsStrict`): кроме
перечисленных встроенных тулов доступны только точные имена `mcp_*`/`plugin_*` из списка и префиксные
шаблоны `mcp_<prefix>*`/`plugin_<prefix>*` (префикс до `*` сравнивается буквально — для сервера/плагина
указывайте разделитель `_`: `mcp_github_*`, `plugin_ponytail_*`, а не `mcp_github*`); MCP-, плагинные и
интеграционные тулы автоматически не добавляются. Без явного `tools` (встроенные агенты, legacy
`roles.json`) сохраняется прежнее поведение (все не-встроенные тулы доступны каждой роли, кроме
`plugin_*` у `explore`); `"*"` — по-прежнему все тулы кроме `delegate`. `PrimaryAgents()`
возвращает упорядоченный список не-скрытых агентов `primary`/`all` (для пикеров агентов). Скрытые (`hidden`)
агенты исключаются из пикеров и списков делегирования по умолчанию, но к ним можно делегировать по имени.

Примеры:

```json
{
  "default_agent": "orchestrator_smart",
  "agents": {
    "worker": { "model": "opencode-go/kimi-k3#high" },
    "plan": { "disabled": true },
    "researcher": {
      "description": "Read-only researcher",
      "mode": "subagent",
      "model": { "preset": "deepseek", "model": "deepseek-v4-pro", "thinking": "medium" },
      "system": "You research the codebase and report findings.",
      "tools": ["workspace_read", "workspace_list", "knowledge_search", "knowledge_read", "knowledge_list"]
    }
  }
}
```

Основной по умолчанию — `orchestrator_smart`. Primary-capable сессии: сессия, чья сохранённая роль
существует и имеет режим `primary` или `all` (включая скрытого primary-capable агента и legacy
`orchestrator`), может продолжаться, форкаться и открываться/переключаться (CLI `--continue`/`--fork`/
`--session`, RPC, TUI `/sessions`, веб `POST /api/sessions/{id}/messages`) и выполняется под своей
сохранённой ролью с конфигом, моделью и промптом этого агента; роли только с режимом `subagent`
отклоняются. `--continue` выбирает последнюю primary-capable сессию. Существующие сессии с ролью
`orchestrator` продолжают работать как простой оркестратор; роль по умолчанию в хранилище/импорте
`orchestrator` остаётся допустимым primary-capable агентом. Новые сессии используют `orchestrator_smart`,
если только его не переопределяют `default_agent` (или legacy `primary`).

Полноэкранный TUI умеет редактировать модель/размышления агента напрямую (`/agent` → «Настройки
агентов…» → агент → «Модель и размышления…»; см. [tui.md](tui.md), «/agent»): сохранение пишет
`agents.<id>.model = "пресет/модель"` и необязательный `agents.<id>.thinking` в `agents.json` (остальные
агенты, поля верхнего уровня и `default_agent` сохраняются; порядок ключей map и отступы могут
измениться) и перечитывает роли через `PersistSettings(nil, nil)` (откат файла при ошибке перезагрузки).
«По умолчанию (наследовать)» / «Сбросить модель (по умолчанию)» удаляют поля `model` и `thinking` агента.
Там же настраивается системный промпт агента (`/agent` → «Настройки агентов…» → агент → «Системный
промпт…»: просмотр эффективного промпта, редактирование своего `agents.<id>.system` во внешнем редакторе
(`$VISUAL`/`$EDITOR`), сброс к встроенному по умолчанию) через `roles.SetAgentSystemPrompt` — атомарная
запись `agents.<id>.system` (прочие поля сохраняются, файл создаётся при отсутствии), пустой/пробельный
промпт удаляет поле. Файл выбирается по тем же правилам поиска; если `agents.json` нет, создаётся
`<каталог настроек>/agents.json` — это переключает с legacy-семантики только `roles.json` на правила
приоритета `agents.json` выше.

### Бюджет стоимости хода (`max_cost_usd` / `ARES_MAX_COST_USD`)
Необязательный лимит стоимости одного хода агента в USD, включая делегированных субагентов.

- **Настройка**: `max_cost_usd` в `agents.json` (число `>= 0`, по умолчанию `0` = без лимита; отрицательное
  значение, `NaN`, `Infinity` или не-число отклоняются: для отрицательного — `roles.error.maxCostUSD`, для
  не-числа — ошибка JSON; та же строгая схема используется в `Load`, `ValidateAgentsContent` и `self_config`)
  или глобальный `ARES_MAX_COST_USD` (0/пусто/некорректно = без лимита; читается из окружения процесса или
  записи `settings` в `ares.db` — настройки подкладываются в env map; **не входит в 13 ключей `self_config`**).
  Приоритет: `max_cost_usd` корневой роли (`> 0`) важнее глобального `ARES_MAX_COST_USD`; `0` у роли наследует
  глобальный. Поле сохраняется при правке модели в `/agent` «Настройки агента» (`roles.SetAgentModel` /
  `ResetAgentModel` / `WriteAgentsContent` переписывают только `model`/`thinking`). Работает и в обычных
  сессиях TUI/`run`, и в `ares run --no-session` (ephemeral). В legacy `roles.json` поля `max_cost_usd` нет.
- **Общий трекер**: корневой `AgentSystem.Run` + `RunAgent` создаёт один трекер в `context.Context`
  (`costTracker`: `limit`/`spent` под мьютексом) с лимитом корневого хода; все делегированные субагенты этого
  хода разделяют **один и тот же** трекер через `ctx` — их расход суммируется с расходом родителя. Свой
  `max_cost_usd` субагента в `agents.json` **не** переопределяет уже созданный трекер корневого хода (бюджет
  хода один — потолок корневого хода); собственный `max_cost_usd` субагента действует только когда он
  запускается как самостоятельный корневой ход без унаследованного трекера. Каждый новый ход пользователя
  (новый вызов `Run`) начинает со свежего трекера (`spent = 0`), поэтому после остановки по бюджету работу
  можно продолжить с полным бюджетом.
- **Что учитывается**: `CostUSD` успешных LLM-ответов — та же величина, что сохраняется в usage сессии и
  показывается в `/detail` (`usage_stats`), включая локальный расчёт `CostUSD` по `cost` модели, если
  провайдер не прислал `usage.cost`. Трекер считает основные шаги цикла `RunAgent` хода и его субагентов,
  но **не** включает стоимость отдельных summary-вызовов авто-компакции вне цикла (`compaction.go` пишет их
  в `Storage.AddUsage` напрямую), поэтому при сработавшей авто-компакции `UsageStats.Totals.CostUSD` может
  быть больше суммы трекера на стоимость этих summary-вызовов. Исполнение инструментов (`Kind="tool"`) ничего не добавляет. Бюджет
  проверяется в начале каждой итерации цикла — **до** `steps++`, `PrepareRequest` (межшаговая авто-компакция)
  и очередного LLM-вызова. Поэтому остановка происходит между шагами, а не посреди HTTP-запроса: последний
  завершённый шаг может превысить лимит на свою стоимость, но все результаты инструментов предыдущего шага уже
  сохранены (в истории модели парные `tool_call` → `tool` результаты, история остаётся валидной). Фоновые
  summary-вызовы LLM при авто-компакции не входят в ответы цикла и трекером не учитываются.
- **Поведение при достижении (`spent >= limit`)**: цикл завершается **мягко**, с `err == nil` и
  `StopReason = "budget"` (`agent.StopBudget`); испускается один `EventDone` со `stop_reason: "budget"`
  (`ares run --mode json` / RPC видят его; текстовый `ares run` печатает `event.doneBudget`, TUI —
  `tui.doneBudget`). Фейкового сообщения об ошибке в историю сессии не добавляется; пользователь видит
  локализованное уведомление о достижении лимита бюджета. `FormatUsageSummary` в TUI при `CostUSD > 0`
  по-прежнему показывает реальную сумму `cost:`. Если по общему бюджету остановился субагент, результат
  `delegate` для модели-родителя начинается с локализованной заметки `agent.subagentBudgetNote` (а
  `EventSubagentEnd` несёт `stop_reason: "budget"` / `event.subagentEndBudget` / `tui.subagentEndBudget`),
  после чего родитель тоже сразу останавливается в начале следующей итерации, не тратя ещё один LLM-вызов.
- **Код выхода**: `ares run` при `budget` возвращает **`2`** (как при `max_steps`; `0` — финальный ответ,
  `1` — ошибка) — см. [cli-rpc.md](cli-rpc.md).
- **Продолжение**: отправьте следующее сообщение в той же сессии — новый ход получает свежий трекер
  (`spent = 0`) и полный бюджет, история предыдущего хода цела.

### Авто-память знаний (`ARES_KNOWLEDGE_AUTO_CONTEXT`)
По умолчанию включена (пусто/`1`/`true`; `0`/`false`/`off`/`no`, без учёта регистра, отключают; задаётся и
через env, и записью `settings` в `ares.db`; **не входит в 13 ключей `self_config`**). На первом шаге хода
корневой агент локально подбирает до 3 релевантных заметок из хранилища знаний (`<knowledgeDir>`) под запрос
пользователя и добавляет справочный блок `<knowledge-context>` (≤ 1500 рун, локальный BM25-подобный
лексический поиск, без сети и эмбеддингов, текст заметок прогоняется через `security.Redact`, служебные теги
вырезаются) в **конец** системного промпта только этого хода. Блок добавляется только в корневой
не-ephemeral ход (`depth == 0`, не `--no-session`) при непустом `ARES_KNOWLEDGE_DIR`; субагенты его не
получают; пустая/несуществующая папка знаний, бытовой запрос или недостаточные совпадения дают пустой блок
(0 лишних токенов, каталог при чтении не создаётся). В историю сообщений сессии (`Storage`) блок не
пишется — существует только в `SystemPrompt` хода; полный алгоритм, пороги, капы и примеры — в
[sessions.md](sessions.md), «Авто-память знаний».

### Синхронизация хранилища знаний (git vault)

Хранилище знаний (`ARES_KNOWLEDGE_DIR`, по умолчанию `$ARES_DATA_DIR/knowledge`) можно синхронизировать между
компьютерами через удалённый git-репозиторий — обычно приватный GitHub-репозиторий по HTTPS. Vault,
совместимый с Obsidian, — это обычный git-репозиторий: конфиг `.obsidian/` отслеживается, а
`.obsidian/workspace*.json`, `.obsidian/cache`, `.trash/`, `.DS_Store`, `Thumbs.db` и `locks/` игнорируются.
Движок — `internal/knowledge/sync.go`; точки входа: `ares knowledge status|pull|push|sync` (CLI), тул
`knowledge_sync` и пункт TUI `/settings` → «Синхронизация знаний».

Переменные окружения (можно хранить и в таблице `settings` базы `ares.db`; в 13 ключей `self_config` они
**не** входят):

- `ARES_KNOWLEDGE_SYNC_REMOTE` — remote: `owner/repo` (→ `https://github.com/owner/repo.git`), git URL
  (`https://…`, `ssh://…`, `git@github.com:owner/repo.git`, `file:///…`) или локальный путь. Если не задан,
  используется remote `origin` git-репозитория хранилища.
- `ARES_KNOWLEDGE_SYNC_BRANCH` — ветка синхронизации (по умолчанию текущая ветка vault-репозитория, иначе
  `main`); проверяется до любых изменений репозитория/рабочего дерева (файл блокировки
  `locks/knowledge.lock` — штатный артефакт взятия блокировки каталога).
- `ARES_KNOWLEDGE_SYNC_TOKEN` — токен GitHub для HTTPS-remote (секрет). Регистрируется через
  `security.RegisterSecret` и маскируется во всех ошибках/выводе; для HTTPS remote `github.com` передаётся
  как `https://x-access-token:<token>@github.com/...` только аргументом git-команды (`-c credential.helper=`
  отключает credential helper'ы, `.git/FETCH_HEAD` удаляется, `git remote add/set-url` не вызывается — токен
  не пишется в `.git/config`, `FETCH_HEAD`, логи и ошибки; как любой argv процесса он виден процессам того же
  пользователя). Для ssh, локальных путей и других хостов токен игнорируется. Наружу
  (status/тул/TUI) показывается только маскированный remote (`https://***@github.com/…`).

Поведение:

- `status` — офлайн (без сети и без блокировок): репозиторий/ветка/маскированный remote/наличие токена,
  незакоммиченные изменения (без `locks/`), ahead/behind относительно `refs/remotes/origin/<branch>` по
  последнему fetch (detached HEAD показывается; отсутствие remote — не ошибка).
- `pull` (vault обязан быть git-репозиторием, иначе ошибка `notRepo`): перед stash `locks/` best-effort
  дописывается в `.git/info/exclude`; локальные правки прячутся в autostash
  (`git stash push --include-untracked`), удалённая ветка забирается явным refspec (URL в конфиг не пишется),
  локальная ветка перебазируется на неё (rebase), затем stash возвращается. Конфликт rebase отменяет операцию
  (`локальные коммиты и файлы сохранены, рабочее дерево чистое`). Отмена/таймаут не пропускают
  восстановление: `rebase --abort`, диагностический `status` и возврат stash выполняются отдельным
  неотменяемым контекстом (таймаут 30 с), поэтому отменённый Pull всё равно возвращает локальные правки в
  рабочее дерево (если `stash pop` не удался, ошибка сообщает, что правки остались в `git stash`) и не
  оставляет незавершённый rebase; отменённый rebase возвращает ошибку контекста, а не «conflict».
  Несуществующая удалённая ветка — нечего получать. Конфликт при возврате stash оставляет запись в
  `git stash` и маркеры конфликта в рабочем дереве (`stashConflict`); пока в индексе есть unmerged-записи,
  `pull`/`push`/`sync` падают с ошибкой `unmerged` до ручного разрешения конфликта (маркеры конфликта никогда
  не коммитятся и не пушатся). `reset --hard`, `clean` и force никогда не используются.
- `push`/`sync`: при необходимости создают репозиторий (`git init` + `symbolic-ref HEAD refs/heads/<branch>`;
  `locks/` best-effort дописывается в `.git/info/exclude`). На свежем vault без коммитов сначала получается
  удалённая ветка (`checkout -B <branch> <trackingRef>` при наличии удалённой ветки), затем дефолтный
  `.gitignore` создаётся только при отсутствии (`.gitignore`, полученный из remote, сохраняется как есть и не
  перезаписывается), затем локальные изменения коммитятся сообщением `knowledge: sync <UTC RFC3339>`
  (фолбэк-идентичность `-c user.name=ARES -c user.email=ares@localhost`, если git-идентичность не задана) и
  пушатся; в репозитории с коммитами порядок — коммит → fetch+rebase → push. Push — `HEAD:refs/heads/<branch>`
  без force и `-u` (только fast-forward; при отказе локальный коммит остаётся). Если HEAD уже равен
  remote-tracking ссылке, push не выполняется. Ошибки сообщаются до любых изменений репозитория/рабочего
  дерева (файл блокировки `locks/knowledge.lock` — штатный артефакт взятия блокировки каталога); невалидная
  ветка или отсутствие remote сообщаются ещё до инициализации репозитория.
- `pull`/`push`/`sync` берут те же блокировки, что и `knowledge_write` (процессный мьютекс каталога +
  межпроцессный OS-лок `locks/knowledge.lock`), поэтому синхронизация атомарна относительно записи заметок;
  незавершённый rebase/merge или unmerged-индекс дают ошибку `inProgress`/`unmerged`. Все git-вызовы — без
  shell (`selfupdate.RunProcessEnv`, таймаут 60 с на команду, `GIT_TERMINAL_PROMPT=0`, `GCM_INTERACTIVE=never`,
  `LC_ALL=C`), текст ошибок санитизируется (редактирование токена + `security.MaskURLSecrets`).
- Коды выхода CLI: 0 при успехе (включая «уже актуально»), 1 при ошибке. `ares knowledge status --json`
  печатает JSON состояния `SyncState`.
- Read-only роли (`reviewer`, `plan`): тул `knowledge_sync` доступен и разрешён только `status`;
  `pull`/`push`/`sync` запрещены. `explore` тул не получает; остальные роли с набором чтения знаний —
  получают.
- `ares eval` исключает `knowledge_sync` (реальный remote из окружения пользователя — выход за пределы
  песочницы eval).

### Самоперенастройка (`self_config`)
Инструмент `self_config` позволяет агенту перенастроить АРЭС по запросу пользователя с проверкой до любых
изменений; доступен всем встроенным агентам с `readTools` (не `explore`), `ExecutionMode: "sequential"`. Действия
(обязательный `action`): `get` (текущие `path`/`exists`/`content` файла `agents.json` плюс
`content_masked`, эффективный `default_agent`, эффективные агенты без disabled и с маскированным
`base_url`, эффективные глобальные настройки и `warnings` — никогда не возвращает API-ключи и секреты;
маскирование применяется только к настоящим URL-строкам с userinfo (`scheme://…`, успешно разобранным
`url.Parse` с `User != nil`, например `base_url`) рекурсивно внутри возвращаемого содержимого
`agents.json` — остальные строки (системные промпты/описания с `x:y@`) не меняются; вывод остаётся
валидным JSON, `content_masked: true` и предупреждение выставляются только когда реальный userinfo URL
был замаскирован — учётные данные в `base_url` нужно вводить заново при `apply`), `validate`, `apply`. Параметры: `config` — необязательный полный документ
`agents.json` (та же схема, строгий JSON; это всё содержимое файла-кандидата, валидируется тем же путём
слияния/проверки, что и загрузка `agents.json`, включая слияние со встроенными и legacy `roles.json` и
проверку инструментов), и/или `settings` — необязательная карта строковых значений только для **13
разрешённых глобальных ключей**: `ARES_PROVIDER`, `ARES_MODEL`, `ARES_BASE_URL`,
`ARES_REASONING_EFFORT`, `ARES_LANG`, `ARES_LLM_TIMEOUT`, `ARES_CONTEXT_WINDOW`, `ARES_COMPACT_RESERVE`,
`ARES_COMPACT_KEEP_TOKENS`, `ARES_QUEUE_MODE`, `ARES_STEERING_MODE`, `ARES_FOLLOWUP_MODE`,
`ARES_TOOL_EXECUTION` (другие ключи отклоняются). Для `validate`/`apply` нужен хотя бы один из
`config`/`settings`.

Проверка (`validate` и первая фаза `apply`): валидация схемы/настроек по тем же правилам конфига и ролей
(ошибки схемы и отсутствующий/некорректный путь `ARES_AGENTS_FILE` возвращают `ok:false` с `errors` и не
делают сетевых вызовов — одинаково для `config` и запросов только с `settings`), затем живая проверка
моделей — минимальный реальный запрос чата для каждой уникальной эффективной пары `(provider, base_url,
model, разрешённый API-ключ)` (один endpoint/модель с разными ключами проверяется отдельно;
OpenAI-совместимый или Anthropic Messages: `x-api-key`/`/v1/messages`).
При заданном `config` проверяются все эффективные агенты; при только `settings` — итоговая глобальная
модель и эффективная модель агента по умолчанию. Таймаут проверки — `min(LLMTimeout, 60 с)`; API-ключ
разрешается с приоритетом рантайма (явный env > сохранённый именованный ключ корзины endpoint'а > `KeyEnv`
пресета). Все тексты ошибок и URL санитизируются (`security.Redact` + `security.MaskURLs`; userinfo в URL
маскируется в ошибках валидации и пробы; поля `probed[].provider`, `probed[].base_url` и
`probed[].model` тоже санитизируются). Проверка делает реальные сетевые запросы и может тратить
токены — так задумано. `validate` возвращает `{ok, errors, warnings, probed[{provider, base_url, model,
ok, error?}], default_agent, agents_count}`.

`apply` сначала выполняет ту же проверку + пробу моделей; если `ok` ложен, ничего не пишется. Неудачный
`apply` до первого изменения не создаёт ни `agents.json`, ни `ares.db` (снимок настроек сначала проверяет
наличие БД и не создаёт её). Только если
всё прошло, он записывает канонический `agents.json` (при заданном `config`: JSON с отступом в 2 пробела
без HTML-экранирования и с завершающим переводом строки, атомарно; создаёт `<каталог настроек>/agents.json`,
если файла нет; те же правила поиска `ARES_AGENTS_FILE` → каталог настроек → каталог данных, что выше) и/или
применяет `settings` через `PersistSettings`, перечитывает роли/конфиг рантайма и возвращает `{ok,
applied:{agents_file?, settings, probed}, default_agent, note}` — изменения действуют со следующего хода.
Любая ошибка после первого изменения откатывается best-effort (прежний `agents.json` восстанавливается или
созданный файл удаляется, настройки БД и снимки env процесса/рантайма восстанавливаются, конфиг
перечитывается). Создание `agents.json` переключает с legacy-семантики только `roles.json` на правила
приоритета `agents.json` (см. выше).

Роли только для чтения (`plan`, `reviewer`) могут использовать только `get` и `validate`; `apply`
запрещён (`self_config: role %q is read-only; apply is not allowed`). API-ключи **не** управляются
`self_config` (`AI_API_KEY`/`ARES_API_KEY` и сохранённые именованные ключи провайдеров не входят в
разрешённые настройки и никогда не возвращаются `get`); управляйте ими через `/settings` → «Провайдеры» → «Подключиться»/«Список подключённых» или
переменные окружения. Инструмент описан в справочнике ядра агента — [agent.md](../en/agent.md), «Агенты и
оркестрация».

### Legacy-роли (`roles.json`)
Ищется `ARES_ROLES_FILE` (обязан существовать; относительный путь — от каталога настроек), затем
`<каталог настроек>/roles.json`, затем `<ARES_DATA_DIR>/roles.json`. Без файла — встроенные роли. Поля роли:
`description`, `provider`, `model` (обычное имя модели, без разрешения пресетов), `base_url`,
`api_key_env`, `reasoning_effort` (`minimal|low|medium|high|xhigh|max` или пусто), `llm_timeout` (секунды,
положительное целое), `system_prompt`, `tools` (список имён или `"*"`), `can_delegate`, `delegate_to`
(`[]` = никому), `max_steps` (`0` = без ограничения), `mode`, `hidden`; верхний уровень: `primary`, `max_delegation_depth`
(default 1), `replace_defaults`. Без `agents.json` роли из файла мерджатся со встроенными и новая роль
требует `system_prompt` и `tools`; при наличии `agents.json` переопределяются только поля существующих
агентов (встроенных и кастомных из `agents.json`), которые `agents.json` явно не задавал. Пример —
`roles.example.json`.

### Встроенные пресеты провайдеров
Кроме исходных пресетов (`deepseek`, `openai`, `anthropic`, `openrouter`, `google`, `groq`, `mistral`,
`xai`, `opencode-go`, `ollama`, `lmstudio`, `custom`) АРЭС содержит расширенный статичный каталог,
сгенерированный из публичного каталога [models.dev](https://models.dev) (`api.json`) и base URL из Pi.
У каждого пресета статичные `baseUrl`, `api`, имена env-переменных ключа, модель по умолчанию и до 6 самых
свежих текстовых моделей с `tool_call` (окно контекста, лимит вывода, цены в USD за 1 млн токенов, где
известны; у пресетов Alibaba Token Plan перечислен весь каталог плана — 25 моделей вместо 6). В рантайме
сеть не используется. Исходные пресеты сохраняют первые модели, новые дописываются
в конец. Дополнение `existingModelAdditions` с уже существующим id обновляет модель на месте
(объединение context/MaxTokens/desc/cost/thinkingLevelMap только по явно заданным полям, порядок и id
сохраняются — например `deepseek-flash` получает 1 048 576 контекста, 393 216 вывода, цену и
thinkingLevelMap); прочие дополнения дописываются. Пресет DeepSeek содержит `deepseek-flash` и
`deepseek-v4-pro`; старые алиасы `deepseek-chat`/`deepseek-reasoner` удалены (провайдер `/models`
их больше не отдаёт).

| `id` | Name | api | baseUrl | keyEnv / keyEnvs | defaultModel |
| --- | --- | --- | --- | --- | --- |
| `deepseek` | DeepSeek | openai | `https://api.deepseek.com` | `DEEPSEEK_API_KEY` | `deepseek-flash` |
| `openai` | OpenAI | openai | `https://api.openai.com/v1` | `OPENAI_API_KEY` | `gpt-4o-mini` |
| `anthropic` | Anthropic | anthropic | `https://api.anthropic.com` | `ANTHROPIC_API_KEY` | `claude-sonnet-4-5` |
| `openrouter` | OpenRouter | openai | `https://openrouter.ai/api/v1` | `OPENROUTER_API_KEY` | `openai/gpt-4o-mini` |
| `google` | Google (Gemini) | openai | `https://generativelanguage.googleapis.com/v1beta/openai` | `GEMINI_API_KEY`, `GOOGLE_API_KEY` | `gemini-2.5-flash` |
| `groq` | Groq | openai | `https://api.groq.com/openai/v1` | `GROQ_API_KEY` | `llama-3.3-70b-versatile` |
| `mistral` | Mistral | openai | `https://api.mistral.ai/v1` | `MISTRAL_API_KEY` | `mistral-large-latest` |
| `xai` | xAI (Grok) | openai | `https://api.x.ai/v1` | `XAI_API_KEY` | `grok-3` |
| `opencode-go` | OpenCode Go | openai | `https://opencode.ai/inference/go/openai/v1` | `OPENCODE_API_KEY` | `kimi-k3` |
| `ollama` | Ollama | openai | `http://localhost:11434/v1` | вЂ” | `llama3.2` |
| `lmstudio` | LM Studio | openai | `http://localhost:1234/v1` | вЂ” | `local-model` |
| `custom` | Custom | openai |  | вЂ” |  |
| `cerebras` | Cerebras | openai | `https://api.cerebras.ai/v1` | `CEREBRAS_API_KEY` | `inkling-2-small` |
| `together` | Together AI | openai | `https://api.together.ai/v1` | `TOGETHER_API_KEY` | `deepseek-ai/DeepSeek-V4.1-Flash-1214` |
| `fireworks` | Fireworks AI | openai | `https://api.fireworks.ai/inference/v1/` | `FIREWORKS_API_KEY` | `accounts/fireworks/models/hy4p1-flash` |
| `huggingface` | Hugging Face | openai | `https://router.huggingface.co/v1` | `HF_TOKEN` | `tencent/Hy4.1-flash` |
| `nvidia` | Nvidia | openai | `https://integrate.api.nvidia.com/v1` | `NVIDIA_API_KEY` | `qwen/qwen4-35b-a3b` |
| `baseten` | Baseten | openai | `https://inference.baseten.co/v1` | `BASETEN_API_KEY` | `deepseek-ai/DeepSeek-V4.1-Flash-1214` |
| `deepinfra` | Deep Infra | openai | `https://api.deepinfra.com/v1/openai` | `DEEPINFRA_API_KEY` | `inclusionAI/Ling-3.3-flash` |
| `siliconflow` | SiliconFlow | openai | `https://api.siliconflow.com/v1` | `SILICONFLOW_API_KEY` | `deepseek-ai/DeepSeek-V4-Flash-Vision-Exp` |
| `siliconflow-cn` | SiliconFlow (China) | openai | `https://api.siliconflow.cn/v1` | `SILICONFLOW_CN_API_KEY` | `deepseek-ai/DeepSeek-V4.1-Flash` |
| `alibaba` | Alibaba | openai | `https://dashscope-intl.aliyuncs.com/compatible-mode/v1` | `DASHSCOPE_API_KEY` | `deepseek-v4.1-flash-1214` |
| `alibaba-cn` | Alibaba (China) | openai | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `DASHSCOPE_API_KEY` | `deepseek-v4.1-flash` |
| `zai` | Z.AI | openai | `https://api.z.ai/api/paas/v4` | `ZHIPU_API_KEY`, `ZAI_API_KEY` | `glm-5.4` |
| `zai-coding-plan` | Z.AI Coding Plan | openai | `https://api.z.ai/api/coding/paas/v4` | `ZHIPU_API_KEY`, `ZAI_API_KEY` | `glm-5.4` |
| `zhipuai` | Zhipu AI | openai | `https://open.bigmodel.cn/api/paas/v4` | `ZHIPU_API_KEY` | `glm-5.4` |
| `moonshotai` | Moonshot AI | openai | `https://api.moonshot.ai/v1` | `MOONSHOT_API_KEY` | `kimi-k3.1-pro` |
| `moonshotai-cn` | Moonshot AI (China) | openai | `https://api.moonshot.cn/v1` | `MOONSHOT_API_KEY` | `kimi-k3.1-pro` |
| `kimi-code` | Kimi For Coding (kimi.ai) | openai | `https://api.kimi.ai/coding/v1` | `KIMI_API_KEY` | `k3.2-flash` |
| `minimax` | MiniMax (minimax.io) | anthropic | `https://api.minimax.io/anthropic/v1` | `MINIMAX_API_KEY` | `DeepSeek-Flash` |
| `minimax-cn` | MiniMax (minimax.cn) | anthropic | `https://api.minimax.cn/anthropic/v1` | `MINIMAX_API_KEY`, `MINIMAX_CN_API_KEY` | `DeepSeek-Flash` |
| `minimax-coding-plan` | MiniMax Token Plan (minimax.io) | anthropic | `https://api.minimax.io/anthropic/v1` | `MINIMAX_API_KEY` | `DeepSeek-Flash` |
| `stepfun` | StepFun (China) | openai | `https://api.stepfun.com/v1` | `STEPFUN_API_KEY` | `stepaudio-3-chat` |
| `chutes` | Chutes | openai | `https://llm.chutes.ai/v1` | `CHUTES_API_KEY` | `tencent/Hy4.1-Flash-TEE` |
| `requesty` | Requesty | openai | `https://router.requesty.ai/v1` | `REQUESTY_API_KEY` | `claude-opus-5-6` |
| `vercel-gateway` | Vercel AI Gateway | anthropic | `https://ai-gateway.vercel.sh` | `AI_GATEWAY_API_KEY` | `tencent/hy4.1-flash` |
| `alibaba-token-plan` | Alibaba Token Plan | openai | `https://token-plan.maas.qwencloudapi.com/compatible-mode/v1` | `ALIBABA_TOKEN_PLAN_API_KEY`, `QWEN_TOKEN_PLAN_API_KEY` | `qwen4-max` |
| `alibaba-token-plan-cn` | Alibaba Token Plan (China) | openai | `https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1` | `ALIBABA_TOKEN_PLAN_API_KEY`, `QWEN_TOKEN_PLAN_API_KEY` | `qwen4-max` |

Примечания:
- `keyEnv` — основная переменная окружения, `keyEnvs` — дополнительные принимаемые имена; порядок проверки
  задаёт `Provider.KeyEnvList()` (сначала `KeyEnv`, затем `KeyEnvs`, без дублей). Стандартные env-ключи
  провайдеров (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`,
  …) резолвят ключ в рантайме с приоритетом ниже явного `AI_API_KEY`/`ARES_API_KEY` и сохранённых
  именованных ключей и никогда не записываются в `ares.db`/env.
- Провайдеры со своим протоколом thinking (`together`, `nvidia`, `zai`, `zai-coding-plan`, `zhipuai`,
  `moonshotai`, `moonshotai-cn`) идут с `disableReasoningEffort: true`: АРЭС по умолчанию не шлёт им
  `reasoning_effort` (при необходимости переопределяется в `models.json`).
- `minimax`, `minimax-cn`, `minimax-coding-plan` и `vercel-gateway` используют `api: "anthropic"`; у
  пресетов MiniMax включён `bearerAuth: true` (`Authorization: Bearer`), `vercel-gateway` использует
  `x-api-key` (как в Pi).
- У `chutes` задано `maxTokensField: "max_tokens"`; остальные OpenAI-совместимые пресеты используют
  авто-выбор поля (см. `models.json` ниже).
- Пресеты Alibaba Token Plan (международный и китайский эндпоинты) — подписочные тарифы: перечислен весь
  каталог плана — все 25 chat-моделей с инструментами, без ограничения в 6 (`qwen4-max` по умолчанию;
  `deepseek-v4-pro-0813`, `glm-5.4`, `kimi-k3.1-pro`, …); image- и decision-модели не включены; цены
  каталога нулевые; ключ — `ALIBABA_TOKEN_PLAN_API_KEY` (алиас `QWEN_TOKEN_PLAN_API_KEY`);
  `thinkingLevelMap` сопоставляет уровни ARES с вариантами effort модели (ближайший доступный для
  неподдерживаемых); у моделей без вариантов effort (`glm-5`, `glm-5.1`, `MiniMax-M2.5`) —
  `noReasoningEffort: true`.
- Нативно не встроены (требуют провайдер-специфичного OAuth/SigV4/ADC, в АРЭС не реализованы):
  `amazon-bedrock` (AWS SigV4), `google-vertex` (Google ADC), `openai-codex` и `github-copilot` (OAuth-
  подписки). Используйте OpenRouter, OpenAI-совместимый шлюз через `models.json` или API-ключ провайдера.

### Свои провайдеры и модели (`models.json`)
Необязательный файл `<каталог настроек>/models.json` (обычно `~/.ares/models.json`; каталог настроек
переопределяется `ARES_HOME`) добавляет и переопределяет провайдеров и модели для меню TUI: пикер и
аргументы `/model`, поток `/settings` → «Провайдеры» → «Подключиться» (список провайдеров, модели, base URL,
подсказка о ключе, `apiKey`).
Это статичные справочные данные — живой каталог моделей не запрашивается (встроенные пресеты — поставляемый
снимок models.dev, см. «Встроенные пресеты провайдеров»); сам по себе файл не меняет
`ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` (выбор — через `/model` или поток «Провайдеры» → «Подключиться» в `/settings`,
env или базу настроек). Помимо провайдеров/моделей файл позволяет задать HTTP-заголовки, дополнительные
имена env ключа, поле `max_tokens`, отключение `reasoning_effort`, Bearer-авторизацию и prompt caching
Anthropic и цены моделей.
Схема:

```json
{
  "providers": {
    "myproxy": {
      "name": "My Proxy",
      "api": "openai",
      "baseUrl": "http://127.0.0.1:9999/v1",
      "apiKey": "$MY_PROXY_KEY",
      "keyEnv": "MY_PROXY_KEY",
      "needsKey": true,
      "keyHint": "https://proxy.example/keys",
      "defaultModel": "m1",
      "models": [
        {"id": "m1", "desc": "first", "context": 200000},
        {"id": "m2"}
      ]
    },
    "openai": {
      "baseUrl": "https://proxy.example/v1"
    }
  }
}
```

Поля провайдера: `name` (отображаемое имя; у нового по умолчанию — его id), `api` (`openai` |
`anthropic`; у нового пустое → `openai`, у переопределения встроенного пустое оставляет встроенное),
`baseUrl`, `apiKey` (ключ провайдера; не показывается в UI), `keyEnv` (необязательное имя переменной
окружения — метаданные, как у встроенного `KeyEnv`: рантайм читает её как запасной ключ, когда явный ключ
не задан; `providers.Load` не копирует её в `Provider.APIKey`, явный `apiKey` важнее, а полученный из
`keyEnv` ключ никогда не записывается в `ares.db`/env при выборе в меню), `needsKey` (у нового по умолчанию `true`;
меняет значение только если поле присутствует), `keyHint` (подсказка, где взять ключ), `defaultModel`,
`models` (`[{"id", "desc", "context", "hidden"}]`; записи с пустым `id` пропускаются, `desc` обрезается по
пробелам; `hidden: true` ставит `ModelInfo.Hidden` и по умолчанию скрывает модель из пикеров выбора модели
в TUI). UI-скрытые модели (пользовательские, без правки `models.json`) хранятся как JSON-массив строк
`"providerID/modelID"` под ключом `ui_hidden_models` таблицы `settings` в `ares.db` (не в env) и кэшируются
в `Runtime`; `providers.ModelHiddenForPicker` скрывает модель при `hidden: true` или наличии UI-ключа.
Диалог `/settings` → «Провайдеры» → «Видимость моделей провайдера» показывает все модели провайдера со
скрытием/показом одной модели и «скрыть все»/«показать все».
Необязательное поле окна контекста модели принимается под любым из ключей `context`, `contextWindow`,
`context_window`, `contextLength`, `context_length` (берётся первый непустой; JSON-число или числовая
строка, целое >= 0, не больше `1<<40`; `0` или отсутствие — окно неизвестно; отрицательное,
нечисловое или слишком большое — ошибка загрузки `providers: provider %q model %q: invalid context`).
Окно из справочника используется, когда провайдер не сообщает окно в `GET <base>/models` (например,
DeepSeek: `deepseek-flash` — 1 048 576 токенов, лимит вывода 393 216; те же значения приходят из
списка провайдера), и уступает явному `ARES_CONTEXT_WINDOW`.

Дополнительные поля провайдера (`providerFile`):
- `keyEnvs` — массив дополнительных имён переменных окружения для ключа; каждое непустое имя должно
  соответствовать `^[A-Za-z_][A-Za-z0-9_]*$` (сам `keyEnv` проверяется тем же шаблоном); пустые элементы
  пропускаются; `KeyEnvList()` сначала проверяет `keyEnv`, затем `keyEnvs`, без дублей; `providers.Load`
  хранит их только как метаданные (ключи никогда не копируются в `Provider.APIKey`).
- `headers` — статические HTTP-заголовки: имя непустое и без пробелов, `:`, CR и LF; значение без CR/LF
  (защита от header injection); в значениях работает та же интерполяция `$NAME`/`${NAME}`, что у `apiKey`.
  LLM-клиент подставляет `{apiKey}` в значении ключом роли/сессии; при пустом ключе такой заголовок не
  отправляется (пустым он не уходит). АРЭС всегда шлёт свой `User-Agent: ares/<версия>` (задать другой в
  `headers` нельзя). Заголовок, имя которого содержит `authorization`, `api-key`, `apikey`, `x-key`,
  `token` или `secret`, а значение — не короче 12 символов, регистрируется через
  `security.RegisterSecret`, чтобы `security.Redact` его маскировал.
- `disableReasoningEffort` — `true`: не отправлять `reasoning_effort` для провайдера (при наличии
  переопределяет значение пресета).
- `maxTokensField` — `"max_tokens"` | `"max_completion_tokens"`; пусто/не задано = авто:
  `max_completion_tokens` для `https://api.openai.com` (`api.openai.com`) с id модели, начинающимися с
  `o1`, `o3`, `o4`, `gpt-5` или `gpt-6`, иначе `max_tokens`. Неизвестное значение — ошибка загрузки.
- `bearerAuth` — `true` для `api: "anthropic"`: отправлять ключ как `Authorization: Bearer <key>` вместо
  `x-api-key` (по умолчанию false; встроенное поведение — `x-api-key`).
- `promptCaching` — `true`/`false` для `api: "anthropic"` (Anthropic `cache_control`); не задано = авто:
  включается только при base URL, содержащем `api.anthropic.com`. При включённом кэшировании запрос
  помечает системный промпт (передаётся массивом текстовых блоков), последний инструмент в `tools` и
  последний подходящий блок (`text`/`image`/`tool_result`) последнего user-сообщения маркером
  `cache_control: {"type": "ephemeral"}` — никогда `thinking`/`redacted_thinking`/`tool_use`; всего не
  больше 3 маркеров (лимит Anthropic — 4). При выключенном кэшировании `system` остаётся обычной строкой
  и `cache_control` не отправляется.
- `reasoningContentEcho` — `true`/`false`: эхом возвращать поле `reasoning_content` в
  assistant-сообщениях (DeepSeek thinking mode требует обратной передачи — без него API отвечает
  `HTTP 400: The reasoning_content in the thinking mode must be passed back to the API`, особенно после
  обрезанного по длине ответа с tool calls). Не задано = авто: включается для DeepSeek endpoint'ов
  (host base URL содержит `api.deepseek.com`, только не-anthropic провайдеры). При включённом эхе каждое
  assistant-сообщение несёт `reasoning_content` (сохранённый reasoning-текст или `""`); прочие провайдеры
  поле не получают (полная обратная совместимость). Текст reasoning хранится в истории сессии (redacted)
  и пользователю как content не показывается.

Для переопределения встроенного пресета эти поля при наличии заменяют встроенные значения (`headers`,
`keyEnvs`, `disableReasoningEffort`, `bearerAuth`, `promptCaching`, `reasoningContentEcho`, `maxTokensField`); явные пустые
`headers: {}` / `keyEnvs: []` очищают их, отсутствующие поля сохраняют встроенные значения.

Дополнительные поля модели:
- `maxTokens` — целочисленный лимит вывода (`limit.output`); `0`/отсутствие = неизвестно; отрицательное
  (или абсурдно большое) — ошибка загрузки `providers: provider %q model %q: invalid maxTokens`.
  Используется для клампа дефолтного `max_tokens`/`max_completion_tokens` (OpenAI-совместимые) и
  `max_tokens` (Anthropic). При включённом `ARES_MODEL_CONTEXT_DETECT` закэшированный провайдерский
  `limit.output`/`max_output_tokens` модели важнее `maxTokens` справочника (оба клампа используют его).
- `reasoning` — булево; `false` — синоним `noReasoningEffort: true` (не слать `reasoning_effort` для
  модели); `noReasoningEffort` — булево с тем же эффектом.
- `thinkingLevelMap` — объект, отображающий уровень (`minimal`|`low`|`medium`|`high`|`xhigh`|`max`) в
  значение `reasoning_effort`, отправляемое для него; `""` в значении — «не отправлять `reasoning_effort`
  для этого уровня»; отсутствующий ключ — уровень отправляется как есть; любой другой ключ — ошибка
  загрузки (`invalid thinkingLevelMap key`), управляющие символы в значениях запрещены. Встроенный
  каталог для сгенерированных моделей сопоставляет неподдерживаемые уровни с ближайшим поддерживаемым.
  Управление `reasoning_effort` (`disableReasoningEffort`, `noReasoningEffort`/`reasoning: false`,
  `thinkingLevelMap`) относится к OpenAI-совместимому API (`reasoning_effort`); в Anthropic Messages API
  размышлениями управляет `thinking.budget_tokens` по уровню `ReasoningEffort` (`thinkingLevelMap` там не
  используется; `disableReasoningEffort`/`noReasoningEffort` отключают thinking).
- `cost` — `{"input", "output", "cacheRead"|"cache_read", "cacheWrite"|"cache_write"}` в USD за 1 млн
  токенов (неотрицательные; отрицательное → `invalid cost`). Используется для локальной оценки
  `Usage.CostUSD`, когда провайдер сам не вернул цену (`usage.cost`); цена от провайдера всегда важнее.
  Если отдельная цена чтения/записи кэша не задана, при оценке берётся цена входа.

`ARES_MAX_TOKENS` и лимиты запроса:
- Роли с OpenAI-совместимым API (`api: "openai"`): по умолчанию АРЭС шлёт `max_tokens` (или
  `max_completion_tokens` по авто-правилу выше/пресету/`maxTokensField`) со значением `16384`,
  ограниченным сверху лимитом вывода модели `maxTokens`, если он известен (у ряда провайдеров маленький
  серверный дефолт вроде 4096 обрезает длинные записи файлов). Явное валидное положительное
  `ARES_MAX_TOKENS` (`Config.MaxTokensExplicit`) заменяет 16384 (всё равно клампится по `maxTokens`
  модели); пустое/невалидное/нулевое значение игнорируется и применяется дефолт 16384.
- Роли с Anthropic: `max_tokens` по умолчанию 8192 или явный `ARES_MAX_TOKENS`, клампится по `maxTokens`
  модели. При включённом extended thinking (`reasoning_effort`) `max_tokens` поднимается так, чтобы на
  ответ оставался резерв (цель — `бюджет thinking + 8192`; бюджет thinking ограничен
  `max_tokens - 4096`, а при маленьком лимите — `max_tokens - 1024`); если на thinking остаётся меньше
  1024 токенов, thinking для запроса отключается (поля `thinking` нет). Проба `self_config` с
  `max_tokens: 8` остаётся 8.

Примеры (`models.json`):

```json
{
  "providers": {
    "azure-openai": {
      "name": "Azure OpenAI (развёртывание d1)",
      "api": "openai",
      "baseUrl": "https://my.openai.azure.com/openai/deployments/d1?api-version=2024-10-21",
      "keyEnv": "AZURE_OPENAI_API_KEY",
      "headers": {"api-key": "{apiKey}"},
      "needsKey": true,
      "defaultModel": "gpt-4o-mini",
      "models": [
        {"id": "gpt-4o-mini", "context": 128000, "maxTokens": 16384, "cost": {"input": 0.15, "output": 0.6}}
      ]
    },
    "cerebras-manual": {
      "name": "Cerebras (вручную)",
      "api": "openai",
      "baseUrl": "https://api.cerebras.ai/v1",
      "keyEnv": "CEREBRAS_API_KEY",
      "defaultModel": "gpt-oss-120b",
      "models": [
        {"id": "gpt-4o-mini", "reasoning": false},
        {"id": "gpt-oss-120b", "reasoning": true, "thinkingLevelMap": {"minimal": "low", "xhigh": "high"}, "maxTokens": 40960}
      ]
    },
    "minimax-anthropic": {
      "name": "MiniMax Anthropic API",
      "api": "anthropic",
      "baseUrl": "https://api.minimax.io/anthropic/v1",
      "keyEnv": "MINIMAX_API_KEY",
      "bearerAuth": true,
      "promptCaching": false,
      "defaultModel": "MiniMax-M4",
      "models": [{"id": "MiniMax-M4", "context": 1000000, "maxTokens": 262144, "cost": {"input": 0.3, "output": 1.2}}]
    }
  }
}
```

Пример Azure использует query в `baseUrl` (`Endpoint` дописывает `/chat/completions` до query, сохраняя
`?api-version=...`), заголовок `api-key` из разрешённого ключа роли через `{apiKey}` и лимиты
контекста/вывода модели. Провайдера из каталога models.dev можно добавить так же: `api` (обычно
`openai`), поле провайдера `api` как `baseUrl`, его `env[0]` как `keyEnv`/`keyEnvs` и id моделей из его
карты `models` (поля `limit.context`, `limit.output`, `cost.input/output/cache_read/cache_write`
соответствуют `context`, `maxTokens`, `cost`); для большинства OpenAI-совместимых записей
(`@ai-sdk/openai-compatible`) достаточно `api: "openai"` + `baseUrl` + `models`. Третий пример —
Anthropic-совместимый провайдер с `bearerAuth` и явным `promptCaching`.

Правила слияния и проверки:
- id провайдера — `^[a-z0-9][a-z0-9_-]{0,63}$` (строчные латинские буквы, цифры, `_`, `-`; до 64 символов);
- тот же id, что у встроенного пресета, переопределяет только заданные непустые поля (`name`, `api`,
  `baseUrl`, `apiKey`, `keyEnv`, `keyHint`, `defaultModel`); `needsKey` — только если поле присутствует; непустой
  `models` заменяет встроенный список, пустой/отсутствующий оставляет встроенный; остальные поля встроенного
  пресета сохраняются;
- новый id требует непустой `baseUrl`; новые провайдеры добавляются после встроенных и перед `custom`,
  отсортированные по id; `custom` всегда остаётся последним; `name` по умолчанию = id, `api` = `openai`,
  `needsKey` = `true`;
- невалидный JSON, недопустимый id, `api` не из `openai`/`anthropic`, новый провайдер без `baseUrl` или
  некорректное окно контекста модели (`context`) —
  ошибка загрузки: TUI показывает локализованную ошибку (`tui.providers.loadError`: «не удалось загрузить
  models.json провайдеров: … (используются встроенные пресеты)», ошибка маскируется), а меню (поток «Провайдеры» → «Подключиться» в `/settings` и
  полноэкранные меню, `/model` и `/model <arg>` в обоих режимах) работают на встроенных пресетах;
  неизвестные поля JSON игнорируются; отсутствие файла, `{}`, пустой `providers` или верхнеуровневый
  `null` — встроенные пресеты без ошибки.

Интерполяция `apiKey` выполняется при загрузке файла: `$NAME` и `${NAME}` (`NAME` —
`[A-Za-z_][A-Za-z0-9_]*`) заменяются значением переменной окружения процесса, `$$` — литеральный `$`,
отсутствующая переменная даёт пустую строку; некорректные `${…}`/`$1` и одиночный `$` остаются как есть.
`keyEnv` — метаданные: `providers.Load` не заполняет из него `Provider.APIKey` (там только явный
`apiKey` из `models.json`, интерполированный при загрузке). В рантайме `config.LoadConfig` читает
`AI_API_KEY`/`ARES_API_KEY`, затем `app.providerKeyResolver` (`app.New`, `PersistSettings`,
`RefreshProviderKeys`) разрешает ключи по порядку: явный env-ключ > активный сохранённый именованный ключ
корзины endpoint'а (пресет провайдера, найденный через
`providers.MatchIn(providers.Load(settingsDir), provider, baseURL)`, либо `custom` для
произвольных/несопоставленных URL) > переменная окружения `keyEnv` (только сопоставленные пресеты). Явный
ключ или `apiKey` из `models.json` всегда важнее; ротация переменной
действует со следующего запуска/перезагрузки. Флаг `has_key` в веб-настройках истинен, если у провайдера
есть явный `apiKey` из `models.json`, ИЛИ переменная его `keyEnv` непуста в рантайме, ИЛИ у него есть
сохранённые именованные ключи в `provider_keys`.

Как `apiKey` попадает в настройки (ключи хранятся в `provider_keys`; строки `AI_API_KEY` в базе больше не
пишутся, legacy-строки переносятся/удаляются):
- `/model`: выбор модели/провайдера в пикере или `/model [пресет/]модель`, где у выбранного (или текущего
  из списка) провайдера непустой `apiKey` из `models.json`, сохраняет его как активный ключ `default` этого
  пресета (и удаляет legacy-строки `AI_API_KEY`/`ARES_API_KEY`) и обновляет рантайм; «своя модель…»
  (`persistModelOnly`) пишет только `ARES_MODEL` и ключ не меняет;
- поток `/settings` → «Провайдеры» → «Подключиться» (бывший мастер `/login`): кандидатный ключ (введённый,
  или непустой `apiKey` провайдера из `models.json` при пустом вводе, или текущий сохранённый/env ключ)
  проверяется пробой ДО сохранения; только после успешной пробы ключ сохраняется как активный ключ
  `default` корзины финального provider/base URL (`SaveProviderKey` внутри `applyProviderKeyThenPersist`)
  вместе с `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL`; если глобальная модель по умолчанию уже
  настроена (непустой `ARES_MODEL` в env настроек/процесса), мастер «Подключиться» пропускает шаг модели
  и сохраняет ТОЛЬКО ключ — `ARES_PROVIDER`/`ARES_BASE_URL`/`ARES_MODEL` и сессия не меняются (проба идёт
  моделью `defaultModel` провайдера, иначе первой моделью в scope, иначе текущей глобальной моделью);
  явный выбор модели — через `/settings` → «Модель по умолчанию», `/model` или «Модели» → «Сделать
  моделью по умолчанию». При неуспехе ничего не пишется и прежний ключ
  остаётся; пустой ввод без `apiKey` провайдера оставляет текущие ключи и проверяет их; неудачная проба
  переоткрывает ввод ключа; после изменения рантайм обновляется;
- пикер `/model` показывает модели провайдеров из `models.json` с пометками «текущая»/«по умолчанию»;
  строки пикера создаются только для провайдеров с непустым `baseUrl` и не `custom` (провайдер без `models`
  или переопределённый `custom` с `models` в пикер не попадают; для модели текущего провайдера — `/model
  <модель>` или «своя модель…», для нового провайдера — поток «Провайдеры» → «Подключиться» в `/settings` или `/model провайдер/модель`), а выбор
  пресета из пикера для `custom`/пустого `baseUrl` отклоняется ошибкой без изменения настроек;
  правила `/model <arg>` (совпадение с моделью текущего провайдера, `пресет/модель`, иначе модель для
  текущего провайдера) работают по загруженному списку, id пресета ищется без учёта регистра.
