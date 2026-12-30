# АРЭС

> **АРЭС** — Автономная рекурсивная эволюционирующая система (по-английски ARES — Autonomous Recursive Evolving System). Русская версия — ниже, английская — следом.

---

## АРЭС (Русский)

АРЭС — саморазвивающийся агентский помощник для рабочих задач: почта, трекеры задач (Redmine и др.),
анализ исходников (Git/SVN), файлы задания, переносимое хранилище знаний, интеграции, которые агент пишет
сам, и самообновление (ветка эволюции → проверки → ревью → commit → push → merge). Написан на Go:
переносимый одиночный бинарник без cgo и без зависимостей на машине пользователя (SQLite — чистый Go).
Базис — механизмы Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil Inc.), переписанные на
Go; UX конфигурации агентов вдохновлён OpenCode (https://opencode.ai, MIT); код Pi/OpenCode не
используется. Подробности: [docs/README.md](docs/README.md).

### Возможности
- **Агенты и оркестрация**: 8 встроенных агентов — `orchestrator_smart` (по умолчанию), `orchestrator`
  (планируют, проверяют факты, делегируют; могут точечно править `edit` и запускать `shell_exec`),
  `build`, read-only `plan`, субагенты `worker`/`reviewer`/`worker-very-smart` и read-only поиск `explore`;
  модели/thinking, промпты, инструменты и делегирование — в `agents.json`.
- **Провайдеры LLM**: OpenAI-совместимый API и Anthropic Messages API; пресеты (DeepSeek, OpenAI, Anthropic,
  OpenRouter, Google, Groq, Mistral, xAI, OpenCode Go, Ollama, LM Studio, Alibaba/Qwen, Z.AI/Zhipu,
  Moonshot/Kimi, MiniMax и др.), свои провайдеры/модели через `models.json`, именованные API-ключи в
  зашифрованной БД, уровни размышлений, fallback-модели (в т.ч. при нехватке денег/квоты).
- **TUI** (полноэкранный и построчный): 14 команд — `/sessions`, `/session`, `/detail`, `/tree`, `/project`,
  `/workspace`, `/knowledge`, `/model`, `/thinking`, `/agent`, `/evolution`, `/settings`, `/help`, `/quit`;
  параллельные сессии, поиск `Ctrl+F`, вопросы агента `ask_user`, файловый браузер.
- **CLI и RPC**: `ares run` (headless, `--mode json`), JSONL `rpc`, `doctor`, `setup*`, `eval`, `trial`,
  `update`, `sessions`/`projects`/`favorites`/`roles`, `plugins`, `web`.
- **Веб-интерфейс**: локальный SPA-чат (SSE) с настройками; защита loopback/CSRF/Bearer.
- **Сессии и рабочее пространство**: JSONL-дерево с ветками и метками, сжатие контекста, импорт/экспорт,
  workspace'ы, проекты (явные папки и/или воркспейсы), задачи, избранное, снапшоты и откат правок файлов.
- **Инструменты**: файловые (`edit`, `grep`, `glob`, чтение/запись), `shell_exec`/`shell_process` (в т.ч.
  фоновые процессы), MCP-клиент (stdio и streamable HTTP), плагины (отдельные исполняемые файлы, JSON-RPC по
  stdio), знания (в т.ч. git-синхронизация хранилища), skills, шаблоны промптов, `AGENTS.md`.
- **Безопасность**: path-guards (`.git`, `.env*`, `data`, symlink-побеги), редакция секретов, политика
  разрешений `allow`/`ask`/`deny`.
- **Самообновление и эволюция**: ветки эволюции (`self_*`), проверки, ревью, push/merge, пробные сборки
  (`self_trial`), `self_config`, обновление бинарника из GitHub-релизов (`ares update`).
- **i18n**: `ARES_LANG=en|ru` — локализованы CLI, TUI, веб, doctor, промпты ролей.

### Быстрый старт
Нужны Go 1.27 для сборки и git для самообновления; готовый бинарник переносим (без cgo и зависимостей).
Подробнее — [CLI и RPC](docs/ru/cli-rpc.md).

```powershell
go build ./... ; go vet ./... ; go test ./...
go run ./cmd/ares setup      # мастер подключения LLM (настройки: ~/.ares/ares.db)
go run ./cmd/ares            # TUI-чат (полноэкранный/построчный; или: ares tui)
go run ./cmd/ares web        # веб-интерфейс: http://127.0.0.1:5887
go run ./cmd/ares run "Проверь статус проекта"
go run ./cmd/ares doctor
powershell -File scripts/build.ps1   # → bin/ares.exe
```

### Документация
- [docs/README.md](docs/README.md) — оглавление.
- Руководство пользователя (RU/EN): [TUI](docs/ru/tui.md) · [CLI и RPC](docs/ru/cli-rpc.md) ·
  [Веб](docs/ru/web.md) · [Конфигурация, агенты, провайдеры и все переменные](docs/ru/config.md) ·
  [MCP](docs/ru/mcp.md) · [Плагины](docs/ru/plugins.md) · [Сессии](docs/ru/sessions.md) ·
  [Самообновление](docs/ru/evolution.md) · [Roadmap](docs/ru/roadmap.md).
- Разработчикам (EN): [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) ·
  [testing](docs/en/testing.md).
- `AGENTS.md` — ключевые правила и инварианты (EN), `changelog.md` — история изменений (RU + EN).

### Лицензия
MIT — см. файл `LICENSE`. АРЭС основан на Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil
Inc.); формат и UX конфигурации агентов вдохновлены OpenCode (https://opencode.ai, MIT). Код Pi и
OpenCode не используется.

---

## ARES (English)

ARES (Autonomous Recursive Evolving System; Russian: **АРЭС**) is a self-evolving agent assistant for work
tasks: email, issue trackers (Redmine etc.), source analysis (Git/SVN), task files, a portable knowledge
store, agent-written integrations, and self-update (evolution branch → checks → review → commit → push →
merge). Written in Go as a portable single binary: no cgo, no runtime dependencies on the user machine
(SQLite is pure Go). It is built on the base mechanisms of Pi (https://github.com/earendil-works/pi, MIT,
© 2026 Earendil Inc.), rewritten in Go; the agent configuration format/UX is inspired by OpenCode
(https://opencode.ai, MIT); no Pi or OpenCode code is used. Details: [docs/README.md](docs/README.md).

### Features
- **Agents and orchestration**: 8 built-in agents — `orchestrator_smart` (default), `orchestrator` (plan,
  verify facts, delegate; may make targeted edits (`edit`) and run `shell_exec`), `build`, read-only `plan`,
  subagents `worker`/`reviewer`/`worker-very-smart` and the read-only search subagent `explore`;
  model/thinking, prompts, tools and delegation live in `agents.json`.
- **LLM providers**: OpenAI-compatible API and Anthropic Messages API; presets (DeepSeek, OpenAI, Anthropic,
  OpenRouter, Google, Groq, Mistral, xAI, OpenCode Go, Ollama, LM Studio, Alibaba/Qwen, Z.AI/Zhipu,
  Moonshot/Kimi, MiniMax and more), custom providers/models via `models.json`, named API keys in an
  encrypted DB, thinking levels, fallback models (including missing-money/quota errors).
- **TUI** (fullscreen and line modes): 14 commands — `/sessions`, `/session`, `/detail`, `/tree`, `/project`,
  `/workspace`, `/knowledge`, `/model`, `/thinking`, `/agent`, `/evolution`, `/settings`, `/help`, `/quit`;
  parallel sessions, `Ctrl+F` search, agent questions `ask_user`, folder browser.
- **CLI and RPC**: `ares run` (headless, `--mode json`), JSONL `rpc`, `doctor`, `setup*`, `eval`, `trial`,
  `update`, `sessions`/`projects`/`favorites`/`roles`, `plugins`, `web`.
- **Web UI**: local SPA chat (SSE) with settings; loopback/CSRF/Bearer guards.
- **Sessions and workspace**: JSONL entry tree with branches and labels, context compaction, import/export,
  workspaces, projects (explicit folders and/or workspaces), tasks, favorites, file snapshots and revert.
- **Tools**: file tools (`edit`, `grep`, `glob`, read/write), `shell_exec`/`shell_process` (including
  background processes), MCP client (stdio and streamable HTTP), plugins (separate executables, JSON-RPC over
  stdio), knowledge (incl. git vault sync), skills, prompt templates, `AGENTS.md`.
- **Security**: path guards (`.git`, `.env*`, `data`, symlink escapes), secret redaction, `allow`/`ask`/`deny`
  permission policy.
- **Self-update and evolution**: evolution branches (`self_*`), checks, review, push/merge, trial builds
  (`self_trial`), `self_config`, binary update from GitHub releases (`ares update`).
- **i18n**: `ARES_LANG=en|ru` localizes CLI, TUI, web, doctor and role prompts.

### Quick start
Go 1.27 is needed for building and git for self-update; the resulting binary is portable (no cgo, no
dependencies). Details: [CLI and RPC](docs/en/cli-rpc.md).

```powershell
go build ./... ; go vet ./... ; go test ./...
go run ./cmd/ares setup      # LLM connection wizard (settings: ~/.ares/ares.db)
go run ./cmd/ares            # TUI chat (fullscreen/line; or: ares tui)
go run ./cmd/ares web        # web UI: http://127.0.0.1:5887
go run ./cmd/ares run "Check project status"
go run ./cmd/ares doctor
powershell -File scripts/build.ps1   # → bin/ares.exe
```

### Documentation
- [docs/README.md](docs/README.md) — documentation index.
- User guide (EN/RU): [TUI](docs/en/tui.md) · [CLI and RPC](docs/en/cli-rpc.md) · [Web](docs/en/web.md) ·
  [Configuration, agents, providers and all variables](docs/en/config.md) · [MCP](docs/en/mcp.md) ·
  [Plugins](docs/en/plugins.md) · [Sessions](docs/en/sessions.md) · [Self-update](docs/en/evolution.md) ·
  [Roadmap](docs/en/roadmap.md).
- Developer docs (EN): [architecture](docs/en/architecture.md) · [agent core](docs/en/agent.md) ·
  [testing](docs/en/testing.md).
- `AGENTS.md` — key rules/invariants (EN), `changelog.md` — change history (RU + EN).

### License
MIT — see the `LICENSE` file. ARES is based on Pi (https://github.com/earendil-works/pi, MIT, © 2026 Earendil
Inc.); the agent configuration format/UX is inspired by OpenCode (https://opencode.ai, MIT). No Pi or
OpenCode code is used.
