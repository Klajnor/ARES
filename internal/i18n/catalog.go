package i18n

// catalogs — сообщения en (основной) и ru (перевод).
var catalogs = map[string]map[string]string{
	LangEN: {
		// CLI
		"cli.help": `ARES — self-evolving agent assistant

Usage:
  ares run "<task>" [--session <id>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic]
             [--task-file <path>] [--project <name>]...
                                         headless run (role orchestration); --task-file reads the task text,
                                         --project attaches registered projects (repeatable)
  ares projects add <name> --path <dir> [--path <dir>...] [--description <text>]
  ares projects list [--json] | show <name> | remove <name>
                                         project registry (source folders for tasks; $ARES_DATA_DIR/projects.json)
  ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K]
             [--reasoning-effort low|medium|high] [--lang en|ru] [--yes]
                                         connection wizard: creates/updates .env in the ARES root
  ares roles [--json]                    show roles: primary, models, tools, delegation, source
  ares web                               web interface (next stage)
  ares version                           version, commit, Repository, Upstream
  ares --help                            this help
  ares --version                         same as version

--model/--provider of run override the primary role's model/provider for one run.
--workspace <dir> (or ARES_WORKSPACE, default cwd) — task workspace for workspace_* tools
and shell_exec; the directory must exist. If --workspace is not set but --project is given, the
workspace defaults to the first path of the first project; if neither is given, a registered project
whose path equals cwd is attached automatically. Tasks are stored in $ARES_DATA_DIR/tasks/<id>.json
and linked to the session (session.task_id); the agent sees the task and its projects in its prompt.

Development (from the repository root):
  go run ./cmd/ares run "<task>"         headless run without building
  go build ./...                         build all packages
  go vet ./...                           static analysis
  go test ./...                          tests
  go build -o bin/ares.exe ./cmd/ares    build the binary

Environment (see .env.example): AI_API_KEY (or ARES_API_KEY; optional — requests go without
auth when empty), ARES_PROVIDER (openai | anthropic), ARES_MODEL (deepseek-flash),
ARES_BASE_URL, ARES_MAX_TOKENS (8192), ARES_REASONING_EFFORT (low|medium|high),
ARES_LANG (en|ru, default en), ARES_WORKER_MODEL, ARES_REVIEWER_MODEL, ARES_VERY_SMART_MODEL,
ARES_<ROLE>_PROVIDER / ARES_<ROLE>_MODEL / ARES_<ROLE>_BASE_URL / ARES_<ROLE>_API_KEY /
ARES_<ROLE>_REASONING_EFFORT, ARES_DATA_DIR, ARES_KNOWLEDGE_DIR, ARES_WORKSPACE,
ARES_MAX_STEPS, ARES_PORT, ARES_HOST, ARES_ROLES_FILE, ARES_GITHUB_REPO,
ARES_UPSTREAM_REPO. The .env file in the ARES root is loaded automatically.

If .env is missing or empty (no KEY=VALUE pairs), the connection wizard starts in a terminal;
in non-interactive mode it fails with a hint to run "ares setup".

Roles are configured by roles.json (ARES_ROLES_FILE → <root>/roles.json →
<dataDir>/roles.json; example — roles.example.json); without the file built-in roles are used.`,
		"cli.default.tui":           "The interactive interface (TUI) is not implemented yet — that is the next stage.",
		"cli.default.runHint":       `Headless run: ares run "<task>"`,
		"cli.default.helpHint":      "Help: ares --help",
		"cli.web.next":              "The web interface is not implemented yet — that is the next stage.",
		"cli.error.prefix":          "Error: %s",
		"cli.warn.prefix":           "Warning: %s",
		"cli.error.unknownCommand":  "Unknown command: %s",
		"cli.error.unknownArg":      "Unknown argument %q (usage: %s)",
		"cli.error.taskRequired":    `no task given. Example: ares run "Check project status"`,
		"cli.error.sessionMissing":  "the session id is required after --session",
		"cli.error.flagValue":       "a value is required after %s",
		"cli.error.emptyModel":      "empty value for --model",
		"cli.error.sessionNotFound": "session %q not found",
		"cli.error.sessionRole":     "session %q belongs to role %q; run can only continue sessions of role %q",
		"cli.banner":                "ARES · session %s · «%s» · role %s (%s/%s) · workspace: %s · models: %s",
		"cli.summary":               "Usage summary: session %s · calls: %d · models: %s · providers: %s · reasoning_effort: %s · tokens: prompt=%d completion=%d reasoning=%d total=%d · time: %.1f s (%s — %s) · sessions: %d",
		"cli.summary.none":          "Usage summary: no usage data",
		"cli.setup.saved":           "Saved: %s",
		"cli.setup.savedLine":       "  provider: %s · base_url: %s · model: %s · API key: %s · reasoning_effort: %s",
		"cli.setup.keySet":          "set",
		"cli.setup.keyUnset":        "not set",
		"cli.setup.effortUnset":     "not set",
		"projects.added":            "Project added: %s",
		"projects.removed":          "Project removed: %s",
		"projects.notFound":         "project %q not found",
		"projects.empty":            "No projects registered.",
		"projects.usage":            "usage: ares projects add <name> --path <dir> [--path <dir>...] [--description <text>] | list [--json] | show <name> | remove <name>",

		// Events (headless)
		"event.subagentStart":    "\n[%s] ⇢ delegate → %s: %s (session %s)",
		"event.subagentEndDone":  "[%s] ⇠ %s: done (session %s)",
		"event.subagentEndLimit": "[%s] ⇠ %s: stopped by step limit (session %s)",
		"event.subagentEndError": "[%s] ⇠ %s: error: %s (session %s)",
		"event.doneFinal":        "\n[%s] [done: final answer, steps: %d]",
		"event.doneLimit":        "\n[%s] [done: step limit reached, steps: %d]",
		"event.error":            "\n[%s] Error: %s",

		// Roles command
		"roles.source.label":   "Source: %s",
		"roles.source.builtin": "built-in defaults (roles.json not found)",
		"roles.primary.label":  "Primary: %s",
		"roles.depth.label":    "Max delegation depth: %d",
		"roles.list.header":    "Roles (%d):",
		"roles.primary.mark":   " [primary]",
		"roles.description":    "  description: %s",
		"roles.modelLine":      "  model: %s | base_url: %s | max_steps: %d",
		"roles.providerLine":   "  provider: %s | reasoning_effort: %s",
		"roles.tools":          "  tools: %s",
		"roles.delegateYes":    "  can_delegate: yes → %s",
		"roles.delegateNo":     "  can_delegate: no",
		"roles.integrations":   " (+ integrations: %s)",
		"roles.none":           "—",

		// Setup wizard
		"setup.error.root":              "setup: ARES root is not set",
		"setup.error.lang":              "invalid language %q (available: en, ru)",
		"workspace.error.cwd":           "cannot determine current directory: %v",
		"workspace.error.abs":           "workspace %q: %v",
		"workspace.error.notFound":      "workspace %q not found: %v",
		"workspace.error.notDir":        "workspace %q is not a directory",
		"taskfile.error.notFound":       "task file %q not found",
		"taskfile.error.dir":            "task file %q is a directory",
		"storage.project.badName":       "invalid project name %q (allowed: a-z, 0-9, -, _; must start with a letter or digit)",
		"storage.project.pathEmpty":     "empty project path",
		"storage.project.pathAbs":       "invalid path %q: %v",
		"storage.project.pathMissing":   "path %q does not exist: %v",
		"storage.project.pathNotDir":    "path %q is not a directory",
		"storage.project.pathsRequired": "at least one --path is required",
		"storage.project.exists":        "project %q already exists",
		"storage.project.corrupted":     "corrupted projects file: %v",
		"storage.task.badStatus":        "invalid task status %q",
		"storage.task.titleRequired":    "task title is required",
		"storage.task.unknownProjects":  "unknown project(s): %s",
		"storage.task.notFound":         "task %q not found",
		"storage.task.badID":            "invalid task id %q",
		"storage.task.corrupted":        "corrupted task %s: %v",
		"setup.error.provider":          "invalid provider %q (available: openai, anthropic)",
		"setup.error.effort":            "invalid reasoning effort %q (available: low, medium, high or empty)",
		"setup.error.dir":               "%s is a directory, not a .env file",
		"setup.error.dotEnvEmpty":       ".env is missing or empty (no KEY=VALUE pairs). Run ARES in a terminal or run: ares setup",
		"setup.ask.language":            "Language / Язык [en/ru] (%s): ",
		"setup.ask.languageInvalid":     "Invalid language %q: enter en or ru.\n",
		"setup.ask.provider":            "LLM provider [1 — OpenAI-compatible (DeepSeek/OpenAI/Ollama/other URL), 2 — Anthropic] (%s): ",
		"setup.ask.providerInvalid":     "Invalid choice %q: enter 1 or 2.\n",
		"setup.ask.baseURL":             "Base URL (%s): ",
		"setup.ask.model":               "Model (%s): ",
		"setup.ask.apiKeyNone":          "API key (Enter — no key): ",
		"setup.ask.apiKeyKeep":          "API key (Enter — keep current, '-' — clear): ",
		"setup.ask.effort":              "Reasoning effort — low|medium|high (Enter — not set): ",
		"setup.ask.effortInvalid":       "Invalid reasoning effort %q — leaving it unset.\n",
		"setup.confirm.saved":           "saved",

		// Roles validation errors
		"roles.error.noConfig":          "roles: config is not provided",
		"roles.error.fileMissing":       "roles: ARES_ROLES_FILE=%q: file not found or unreadable (%s)",
		"roles.error.read":              "roles: cannot read %s: %v",
		"roles.error.json":              "roles: invalid JSON in %s: %v",
		"roles.error.maxDepth":          "roles: max_delegation_depth cannot be negative",
		"roles.error.replacePrimary":    "roles: replace_defaults: true requires primary",
		"roles.error.roleName":          "roles: invalid role name %q",
		"roles.error.newSystemPrompt":   "roles: new role %q: system_prompt is required",
		"roles.error.newTools":          `roles: new role %q: tools is required (list of tool names or ["*"])`,
		"roles.error.delegateInTools":   "roles: role %q: %q must not be listed in tools (controlled by can_delegate)",
		"roles.error.emptyTool":         "roles: role %q: empty tool name in tools",
		"roles.error.unknownDelegateTo": "roles: role %q: delegate_to references unknown role %q",
		"roles.error.primaryNotFound":   "roles: primary role %q not found (available: %s)",
		"roles.error.unknownTool":       "roles: role %q: unknown tool %q (available: %s)",
		"roles.error.provider":          "roles: role %q: invalid provider %q (available: openai, anthropic)",
		"roles.error.effort":            "roles: role %q: invalid reasoning_effort %q (available: low, medium, high or empty)",
		"roles.error.maxSteps":          "roles: role %q: max_steps must be > 0",
	},
	LangRU: {
		// CLI
		"cli.help": `АРЭС — саморазвивающийся агентский помощник

Использование:
  ares run "<задача>" [--session <id>] [--workspace <dir>] [--model <m>] [--provider openai|anthropic]
             [--task-file <path>] [--project <name>]...
                                         автономный headless-прогон (оркестрация по ролям); --task-file читает
                                         текст задачи из файла, --project привязывает проекты (можно повторять)
  ares projects add <имя> --path <dir> [--path <dir>...] [--description <текст>]
  ares projects list [--json] | show <имя> | remove <имя>
                                         реестр проектов (папки с исходниками для задач; $ARES_DATA_DIR/projects.json)
  ares setup [--provider openai|anthropic] [--base-url URL] [--model M] [--api-key K]
             [--reasoning-effort low|medium|high] [--lang en|ru] [--yes]
                                         мастер подключения: создаёт/обновляет .env в корне АРЭС
  ares roles [--json]                    показать роли: primary, модели, тулы, делегирование, источник
  ares web                               веб-интерфейс (следующий этап)
  ares version                           версия, коммит, Repository, Upstream
  ares --help                            эта справка
  ares --version                         то же, что version

--model/--provider у run переопределяют модель/провайдера primary-роли на один запуск.
--workspace <dir> (или ARES_WORKSPACE, по умолчанию cwd) — рабочая папка задания для
workspace_*-тулов и shell_exec; каталог должен существовать. Если --workspace не задан, но указан
--project, workspace = первая папка первого проекта; если не задано ни то, ни другое, проект,
чей путь совпадает с cwd, привязывается автоматически. Задачи хранятся в $ARES_DATA_DIR/tasks/<id>.json
и связываются с сессией (session.task_id); агент видит задачу и её проекты в промпте.

Разработка (из корня репозитория):
  go run ./cmd/ares run "<задача>"       headless-прогон без сборки
  go build ./...                         сборка всех пакетов
  go vet ./...                           статический анализ
  go test ./...                          тесты
  go build -o bin/ares.exe ./cmd/ares    собрать бинарь

Окружение (см. .env.example): AI_API_KEY (или ARES_API_KEY; необязателен — без ключа запросы
идут без авторизации), ARES_PROVIDER (openai | anthropic), ARES_MODEL (deepseek-flash),
ARES_BASE_URL, ARES_MAX_TOKENS (8192), ARES_REASONING_EFFORT (low|medium|high),
ARES_LANG (en|ru, по умолчанию en), ARES_WORKER_MODEL, ARES_REVIEWER_MODEL, ARES_VERY_SMART_MODEL,
ARES_<ROLE>_PROVIDER / ARES_<ROLE>_MODEL / ARES_<ROLE>_BASE_URL / ARES_<ROLE>_API_KEY /
ARES_<ROLE>_REASONING_EFFORT, ARES_DATA_DIR, ARES_KNOWLEDGE_DIR, ARES_WORKSPACE,
ARES_MAX_STEPS, ARES_PORT, ARES_HOST, ARES_ROLES_FILE, ARES_GITHUB_REPO,
ARES_UPSTREAM_REPO. .env из корня АРЭС загружается автоматически.

Если .env отсутствует или пуст (нет ни одной пары KEY=VALUE), в терминале запускается мастер
подключения; в неинтерактивном режиме — ошибка с подсказкой выполнить «ares setup».

Роли настраиваются файлом roles.json (ARES_ROLES_FILE → <корень>/roles.json →
<dataDir>/roles.json; пример — roles.example.json); без файла — встроенные роли.`,
		"cli.default.tui":           "Интерактивный интерфейс (TUI) ещё не реализован — это следующий этап.",
		"cli.default.runHint":       `Автономный запуск: ares run "<задача>"`,
		"cli.default.helpHint":      "Справка: ares --help",
		"cli.web.next":              "Веб-интерфейс ещё не реализован — это следующий этап.",
		"cli.error.prefix":          "Ошибка: %s",
		"cli.warn.prefix":           "Предупреждение: %s",
		"cli.error.unknownCommand":  "Неизвестная команда: %s",
		"cli.error.unknownArg":      "Неизвестный аргумент %q (использование: %s)",
		"cli.error.taskRequired":    `не указана задача. Пример: ares run "Проверь статус проекта"`,
		"cli.error.sessionMissing":  "после --session нужен id сессии",
		"cli.error.flagValue":       "после %s нужно значение",
		"cli.error.emptyModel":      "пустое значение --model",
		"cli.error.sessionNotFound": "сессия %q не найдена",
		"cli.error.sessionRole":     "сессия %q принадлежит роли %q; продолжать через run можно только сессии роли %q",
		"cli.banner":                "АРЭС · сессия %s · «%s» · роль %s (%s/%s) · workspace: %s · модели: %s",
		"cli.summary":               "Итог: сессия %s · вызовов: %d · модели: %s · провайдеры: %s · reasoning_effort: %s · токены: prompt=%d completion=%d reasoning=%d total=%d · время: %.1f с (%s — %s) · сессий: %d",
		"cli.summary.none":          "Итог: нет данных usage",
		"cli.setup.saved":           "Настройки сохранены: %s",
		"cli.setup.savedLine":       "  провайдер: %s · base_url: %s · модель: %s · API-ключ: %s · reasoning_effort: %s",
		"cli.setup.keySet":          "задан",
		"cli.setup.keyUnset":        "не задан",
		"cli.setup.effortUnset":     "не задан",
		"projects.added":            "Проект добавлен: %s",
		"projects.removed":          "Проект удалён: %s",
		"projects.notFound":         "проект %q не найден",
		"projects.empty":            "Проекты не зарегистрированы.",
		"projects.usage":            "использование: ares projects add <имя> --path <dir> [--path <dir>...] [--description <текст>] | list [--json] | show <имя> | remove <имя>",

		// Events (headless)
		"event.subagentStart":    "\n[%s] ⇢ delegate → %s: %s (сессия %s)",
		"event.subagentEndDone":  "[%s] ⇠ %s: готово (сессия %s)",
		"event.subagentEndLimit": "[%s] ⇠ %s: остановлен по лимиту шагов (сессия %s)",
		"event.subagentEndError": "[%s] ⇠ %s: ошибка: %s (сессия %s)",
		"event.doneFinal":        "\n[%s] [готово: финальный ответ, шагов: %d]",
		"event.doneLimit":        "\n[%s] [готово: достигнут лимит шагов, шагов: %d]",
		"event.error":            "\n[%s] Ошибка: %s",

		// Roles command
		"roles.source.label":   "Источник: %s",
		"roles.source.builtin": "встроенные роли по умолчанию (roles.json не найден)",
		"roles.primary.label":  "Основная роль: %s",
		"roles.depth.label":    "Максимальная глубина делегирования: %d",
		"roles.list.header":    "Роли (%d):",
		"roles.primary.mark":   " [primary]",
		"roles.description":    "  описание: %s",
		"roles.modelLine":      "  модель: %s | base_url: %s | max_steps: %d",
		"roles.providerLine":   "  провайдер: %s | reasoning_effort: %s",
		"roles.tools":          "  тулы: %s",
		"roles.delegateYes":    "  делегирование: да → %s",
		"roles.delegateNo":     "  делегирование: нет",
		"roles.integrations":   " (+ интеграционные: %s)",
		"roles.none":           "—",

		// Setup wizard
		"setup.error.root":              "setup: не задан корень АРЭС",
		"setup.error.lang":              "некорректный язык %q (доступны: en, ru)",
		"workspace.error.cwd":           "не удалось определить текущий каталог: %v",
		"workspace.error.abs":           "workspace %q: %v",
		"workspace.error.notFound":      "workspace %q не найден: %v",
		"workspace.error.notDir":        "workspace %q не является каталогом",
		"taskfile.error.notFound":       "файл задачи %q не найден",
		"taskfile.error.dir":            "файл задачи %q — каталог",
		"storage.project.badName":       "некорректное имя проекта %q (допустимы a-z, 0-9, -, _; начинается с буквы или цифры)",
		"storage.project.pathEmpty":     "пустой путь проекта",
		"storage.project.pathAbs":       "некорректный путь %q: %v",
		"storage.project.pathMissing":   "путь %q не существует: %v",
		"storage.project.pathNotDir":    "путь %q не является каталогом",
		"storage.project.pathsRequired": "требуется хотя бы один --path",
		"storage.project.exists":        "проект %q уже существует",
		"storage.project.corrupted":     "повреждённый файл проектов: %v",
		"storage.task.badStatus":        "некорректный статус задачи %q",
		"storage.task.titleRequired":    "требуется заголовок задачи",
		"storage.task.unknownProjects":  "неизвестные проекты: %s",
		"storage.task.notFound":         "задача %q не найдена",
		"storage.task.badID":            "некорректный id задачи %q",
		"storage.task.corrupted":        "повреждённая задача %s: %v",
		"setup.error.provider":          "некорректный провайдер %q (доступны: openai, anthropic)",
		"setup.error.effort":            "некорректный reasoning effort %q (доступны: low, medium, high или пусто)",
		"setup.error.dir":               "%s — это каталог, а не файл .env",
		"setup.error.dotEnvEmpty":       ".env пуст или не настроен (нет ни одной пары KEY=VALUE). Запустите АРЭС в терминале или выполните: ares setup",
		"setup.ask.language":            "Language / Язык [en/ru] (%s): ",
		"setup.ask.languageInvalid":     "Некорректный язык %q: введите en или ru.\n",
		"setup.ask.provider":            "Провайдер LLM [1 — OpenAI-совместимый (DeepSeek/OpenAI/Ollama/другой URL), 2 — Anthropic] (%s): ",
		"setup.ask.providerInvalid":     "Некорректный выбор %q: введите 1 или 2.\n",
		"setup.ask.baseURL":             "Base URL (%s): ",
		"setup.ask.model":               "Модель (%s): ",
		"setup.ask.apiKeyNone":          "API-ключ (Enter — без ключа): ",
		"setup.ask.apiKeyKeep":          "API-ключ (Enter — оставить текущий, '-' — очистить): ",
		"setup.ask.effort":              "Reasoning effort — low|medium|high (Enter — не задан): ",
		"setup.ask.effortInvalid":       "Некорректный reasoning effort %q — оставляю не заданным.\n",
		"setup.confirm.saved":           "сохранено",

		// Roles validation errors
		"roles.error.noConfig":          "roles: не передан конфиг",
		"roles.error.fileMissing":       "roles: ARES_ROLES_FILE=%q: файл не найден или недоступен (%s)",
		"roles.error.read":              "roles: не удалось прочитать %s: %v",
		"roles.error.json":              "roles: некорректный JSON в %s: %v",
		"roles.error.maxDepth":          "roles: max_delegation_depth не может быть отрицательным",
		"roles.error.replacePrimary":    "roles: при replace_defaults: true необходимо указать primary",
		"roles.error.roleName":          "roles: некорректное имя роли %q",
		"roles.error.newSystemPrompt":   "roles: новая роль %q: требуется system_prompt",
		"roles.error.newTools":          `roles: новая роль %q: требуется tools (список имён тулов или ["*"])`,
		"roles.error.delegateInTools":   "roles: роль %q: %q не указывается в tools (управляется полем can_delegate)",
		"roles.error.emptyTool":         "roles: роль %q: пустое имя тула в tools",
		"roles.error.unknownDelegateTo": "roles: роль %q: delegate_to указывает на несуществующую роль %q",
		"roles.error.primaryNotFound":   "roles: primary роль %q не найдена (доступны: %s)",
		"roles.error.unknownTool":       "roles: роль %q: неизвестный тул %q (доступны: %s)",
		"roles.error.provider":          "roles: роль %q: некорректный провайдер %q (доступны: openai, anthropic)",
		"roles.error.effort":            "roles: роль %q: некорректный reasoning_effort %q (доступны: low, medium, high или пусто)",
		"roles.error.maxSteps":          "roles: роль %q: max_steps должен быть > 0",
	},
}
