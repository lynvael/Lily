# Lily

Lily — приложение для общения с ИИ: текстовый и голосовой диалог с подключаемыми движками LLM, STT и TTS.

## Статус

Архитектура согласована 2026-12-23; реализован первый вертикальный срез (текстовый чат + настройки).
В репозитории — код (`cmd/`, `internal/`, `adapters/`, `frontend/`), `docs/` (архитектура, интеграции, стандарты, ADR, продуктовые решения), `go.mod`, CI, `config.example.json` и конфиги инструментов.

## Репозиторий

| Путь                                                                                                                       | Что это                                                                                                |
| -------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| [docs/](docs/README.md)                                                                                                    | документация: [индекс](docs/README.md), [продуктовые решения](docs/product-decisions.md)               |
| [AGENTS.md](AGENTS.md)                                                                                                     | правила работы, стек, команды, карта документов                                                        |
| [go.mod](go.mod)                                                                                                           | модуль `github.com/lynvael/Lily`, Go 1.27.5                                                            |
| [.env.example](.env.example)                                                                                               | шаблон секретов и переменных окружения (`.env` gitignored)                                             |
| [.github/workflows/ci.yml](.github/workflows/ci.yml)                                                                       | CI (Windows-only): lint, build, тесты без `-race`; Linux-job вернётся при переходе на Linux            |
| [.golangci.yml](.golangci.yml), [.editorconfig](.editorconfig), [.gitattributes](.gitattributes), [.gitignore](.gitignore) | конфиги инструментов                                                                                   |
| `cmd/`, `internal/`, `adapters/`, `frontend/`                                                                              | код первого среза (чат + настройки); целевая раскладка — [project-structure](docs/architecture/project-structure.md) |

## Требования

- Go 1.27.5 — для сборки и тестов.
- Wails v3 CLI и Node 26 — для фронтенда и desktop-сборки.
- SQLite — отдельно ставить не нужно: встроен через драйвер `modernc.org/sqlite` (pure Go).
- Windows-first: MinGW-w64/CGO и нативные библиотеки (`onnxruntime`, `libdave`) — для голоса и интеграций; Linux — позже.

Команды сборки и тестов — в [AGENTS.md](AGENTS.md).

## Документация

- [docs/README.md](docs/README.md) — индекс документации: описание, статусы, порядок чтения
- [AGENTS.md](AGENTS.md) — правила, стек, команды
- [docs/product-decisions.md](docs/product-decisions.md) — решения владельца и что осталось на будущее
