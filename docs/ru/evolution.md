# Самообновление, релизы и происхождение сборки

Навигация: [Оглавление документации](../README.md) · [TUI](tui.md) · [CLI и RPC](cli-rpc.md) · [Веб-интерфейс](web.md) · [Конфигурация](config.md) · [Сессии](sessions.md)

- **Самообновление**: `self_list/read/write/checks/commit/reset/log/diff`, ветки эволюции
  `self_branch` (create/switch только у worker/very-smart; имя ветки — короткое имя фичи, напр.
  `evolution/tree-navigation`; `name` для create обязателен, а любое имя, не начинающееся с `evolution/`,
  получает префикс `evolution/` автоматически), `self_push` (distribution/origin/owner/repo/
  URL/локальный путь) и `self_merge` (проверки на ветке, `--no-ff`, abort при конфликте, опциональный
  push). Прямые коммиты в main для эволюции запрещены; push/merge — только после приёмки reviewer и
  по явной просьбе пользователя.
- **Происхождение сборки, версии и релизы**: `buildinfo` (Repository/Upstream/Version/Commit через
  `-ldflags -X`, fallback на git remotes и env; Version — из `git describe --tags --always`, т.е. из
  тега релиза `v0.0.0.N`), `scripts/build.ps1`, `scripts/release.ps1` (следующий тег `v0.0.0.N` и push),
  автоматическая публикация релиза GitHub Actions по тегу `v*` (тесты, сборки под Windows/Linux/macOS),
  `self_push({target:"distribution"})` пушит в исходный дистрибутив или указанный пользователем форк.

### Самообновление и форки
Эволюция идёт через ветку: `self_branch(create)` → правки (`self_write`) → `self_checks`
(`go build/vet/test`) → `self_commit` → приёмка reviewer → `self_push({target, branch})` →
`self_merge({branch, push_target})` (мердж в main/master через `--no-ff` и push). `target`:
`distribution` (откуда собран АРЭС), `origin`, `owner/repo`, git URL, `file://` или локальный путь.
Ветка эволюции называется по короткому имени фичи: `evolution/<фича>` (например,
`evolution/tree-navigation`, `evolution/release-automation`). `self_branch create` требует `name`
(без него — ошибка), а любое имя, не начинающееся с `evolution/`, получает префикс `evolution/`
автоматически (`short-feature` → `evolution/short-feature`, `foo/bar` → `evolution/foo/bar`,
`evolution/x` без изменений); `switch` использует точные имена веток.
Сборка с происхождением: `scripts/build.ps1` (`-ldflags -X ares/internal/buildinfo.*`); без ldflags
Repository/Upstream/Version/Commit выводятся из git и `ARES_GITHUB_REPO`/`ARES_UPSTREAM_REPO`, а Version —
из `git describe --tags --always` (теги релизов уже есть: `v0.0.0.1`, `v0.0.0.2`).
Версии и релизы: версии — аннотированные git-теги `v0.0.0.N` на `main` (начали с `v0.0.0.1`, текущий —
`v0.0.0.2`). `scripts/release.ps1 [-Version <x.y.z.w>] [-Remote <r>] [-DryRun]` проверяет чистую ветку
`main`, вычисляет следующий 4-составной номер из существующих тегов `v*` (или берёт `-Version`; без тегов —
`0.0.0.1`), создаёт аннотированный тег и пушит его в `-Remote` (по умолчанию `origin`); `-DryRun` только
показывает, что будет сделано. Push тега `v*` запускает GitHub Actions (`.github/workflows/release.yml`;
нужны включённые Actions в репозитории): job `test` (ubuntu: `go build`/`go vet`/`go test`), job `build`
(матрица windows/amd64, linux/amd64, darwin/amd64, darwin/arm64; `CGO_ENABLED=0`; ldflags
Version/Commit/Repository; файлы `dist/ares-<тег>-<goos>-<goarch>[.exe]` в артефактах), job `release`
(скачивает все артефакты в `dist/`, формирует один общий `checksums.txt` (sha256) по всем бинарникам
`dist/ares-*` и прикрепляет бинарники и контрольные суммы к GitHub Release с авто-заметками
`gh release create --generate-notes`; существующий релиз — `gh release upload --clobber`; права
`contents: write`).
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

