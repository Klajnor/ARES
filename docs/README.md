# Документация ARES / ARES documentation

Оглавление документации. Подробные руководства вынесены из `readme.md` и `AGENTS.md`, чтобы корневые
файлы оставались краткими.

Documentation index. Detailed guides were moved out of `readme.md` and `AGENTS.md` to keep the root files
concise.

## Русский

Пользовательские руководства (RU, синхронизированы с EN):
- [TUI: полноэкранный и построчный режимы](ru/tui.md) — клавиши, слеш-команды, диалоги, меню настроек в `/settings` (Провайдеры: Подключиться/Список подключённых/Модели; Агенты; лимиты; разрешения), `/model`, `models.json`, шаблоны промптов, `@file`, `!command`, двойной Esc, Ctrl+G, темы, санитизация.
- [CLI, запуск и RPC-режим](ru/cli-rpc.md) — `run` и его флаги (`--continue`, `--name`, `--fork`, `--no-session`, `--mode json`, `--task-file`, `--project`, `--workspace`, `--model`, `--provider`, `--session`), JSON-поток событий, протокол `rpc`, `doctor`, `setup*`, `sessions`, `projects`, `favorites`, `trial`, `roles`, `web`, `tui`.
- [Веб-интерфейс и HTTP API](ru/web.md) — панели/поиск/переименование/настройки, `/api/health`, `/api/sessions*`, `/api/settings`, `/api/knowledge*`, `/api/projects`, `/api/task`, SSE, security-заголовки и лимиты.
- [Конфигурация, агенты, провайдеры и расширения](ru/config.md) — база настроек, переменные окружения, пресеты и `models.json`, `agents.json` (встроенные агенты `orchestrator_smart`/`orchestrator`/`build`/`plan`, субагенты, модели/thinking, режимы, делегирование) и приоритеты, legacy `roles.json`, промпты/контекст, skills, шаблоны промптов, `AGENTS.md`-контекст, интеграции, i18n.
- [MCP-клиент (stdio и streamable HTTP)](ru/mcp.md) — `mcp.json` в каталоге настроек (`stdio` и `streamable HTTP`: `type`/`url`/`headers` с `${ENV}`), поля и загрузка, стартовые предупреждения, сессии и SSE-ответы, инструменты `mcp_<server>_<tool>` для всех ролей, вызовы/таймауты/обрезка, ограничения (stdio или streamable HTTP, только tools).
- [Плагины (JSON-RPC 2.0 поверх stdio)](ru/plugins.md) — отдельные исполняемые файлы в `<каталог настроек>/plugins/<id>/` (`plugin.json`, относительный `command`, `env`, `timeout_ms`, `enabled`), протокол `initialize`/`tools/list`/`tools/call`/`prompt`/`shutdown`, инструменты `plugin_<id>_<tool>` (все роли, кроме `explore`), навыки плагинов, `ares plugins [list] [--json]`, изоляция в `ares eval`, безопасность и лимиты.
- [Сессии, workspace, проекты, задачи и usage](ru/sessions.md) — JSON/JSONL-хранилище и дерево записей, primary-capable сессии и их роли, ветвление, метки, `model_change`/`thinking_level_change`, compaction/`branch_summary`, импорт/экспорт, `/sessions` (пикер/переключение/`new`/`import`), `/session` (сведения и управление, в т.ч. `copy`), изображения в сообщениях пользователя, workspace/проекты/задачи/избранное/поиск, usage.
- [Самообновление, релизы и происхождение сборки](ru/evolution.md) — `self_*`, ветки эволюции, `self_trial`, `evolution_setup`/`go_sdk`, `scripts/release.ps1`, `build.ps1`, workflow релиза, `buildinfo`/происхождение, готовность пересборки.
- [План дальнейшего улучшения](ru/roadmap.md) — живой план развития: принципы АРЭС, чек-лист сделанного (декабрь 2026), приоритеты P1/P2/P3 по идеям Pi и OpenCode, что осознанно не берём, источники.

Разработчикам (только английский): см. раздел English ниже — `en/architecture.md`, `en/agent.md`,
`en/testing.md`.

## English

User guides (EN, kept in sync with RU):
- [TUI: fullscreen and line modes](en/tui.md) — keys, slash commands, dialogs, settings menu in `/settings` (Providers: Connect/List/Models; Agents; limits; permissions), `/model`, `models.json`, prompt templates, `@file`, `!command`, double-Esc, Ctrl+G, themes, sanitization.
- [CLI, run flags and RPC mode](en/cli-rpc.md) — `run` and its flags (`--continue`, `--name`, `--fork`, `--no-session`, `--mode json`, `--task-file`, `--project`, `--workspace`, `--model`, `--provider`, `--session`), JSON event stream, `rpc` protocol, `doctor`, `setup*`, `sessions`, `projects`, `favorites`, `trial`, `roles`, `web`, `tui`.
- [Web UI and HTTP API](en/web.md) — panels/search/rename/settings, `/api/health`, `/api/sessions*`, `/api/settings`, `/api/knowledge*`, `/api/projects`, `/api/task`, SSE, security headers and limits.
- [Configuration, agents, providers and extensions](en/config.md) — settings DB, environment variables, presets and `models.json`, `agents.json` (built-in agents `orchestrator_smart`/`orchestrator`/`build`/`plan`, subagents, model/thinking, modes, delegation) and precedence, legacy `roles.json`, prompts/context, skills, prompt templates, `AGENTS.md` context, integrations, i18n.
- [MCP client (stdio and streamable HTTP)](en/mcp.md) — `mcp.json` in the settings dir (`stdio` and `streamable HTTP`: `type`/`url`/`headers` with `${ENV}`), fields and loading, startup warnings, sessions and SSE responses, `mcp_<server>_<tool>` tools for all roles, calls/timeouts/truncation, limitations (stdio or streamable HTTP, tools only).
- [Plugins (JSON-RPC 2.0 over stdio)](en/plugins.md) — separate executables in `<settings dir>/plugins/<id>/` (`plugin.json`, relative `command`, `env`, `timeout_ms`, `enabled`), protocol `initialize`/`tools/list`/`tools/call`/`prompt`/`shutdown`, `plugin_<id>_<tool>` tools (all roles except `explore`), plugin skills, `ares plugins [list] [--json]`, `ares eval` isolation, security and limits.
- [Sessions, workspaces, projects, tasks and usage](en/sessions.md) — JSON/JSONL storage and entry tree, primary-capable sessions and their roles, branching, labels, `model_change`/`thinking_level_change`, compaction/`branch_summary`, import/export, `/sessions` (picker/switch/`new`/`import`), `/session` (details and management, incl. `copy`), images in user messages, workspaces/projects/tasks/favorites/search, usage.
- [Self-update, releases and build provenance](en/evolution.md) — `self_*`, evolution branches, `self_trial`, `evolution_setup`/`go_sdk`, `scripts/release.ps1`, `build.ps1`, release workflow, `buildinfo`/provenance, rebuild readiness.
- [Roadmap](en/roadmap.md) — living improvement plan: ARES principles, a checklist of what is done (December 2026), P1/P2/P3 priorities based on Pi and OpenCode ideas, deliberate non-goals, sources.

Developer docs (English only):
- [Architecture reference](en/architecture.md) — stack/commands, file-by-file layout (CLI, app, TUI, web, term, storage, settings, config, providers, roles, agent, tools, infrastructure), runtime details, integrations, evolution/release internals.
- [Agent core reference](en/agent.md) — agents/roles/tools matrix, `agents.json` config, delegation, loop hooks/retries/overflow/queues/parallel tools, workspaces/context files, usage, projects/tasks/session links/search, settings DB/env precedence.
- [Testing reference](en/testing.md) — full offline test inventory.

Root files: [readme.md](../readme.md) — concise bilingual overview and honest Pi + OpenCode attribution;
[AGENTS.md](../AGENTS.md) — key rules and decisions (English, under the 32 KiB prompt budget);
[changelog.md](../changelog.md) — bilingual change history (newest first).
