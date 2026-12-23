# Lily

Lily — приложение для общения с ИИ: текстовый и голосовой диалог с подключаемыми движками LLM, STT и TTS.
Голосовой ввод сегментируется локальным Silero VAD (ONNX Runtime), без облачных сервисов.
Архитектура — модульный монолит на Go с DDD-границами; две поставки: десктоп на Wails v3
(фронтенд TypeScript + React) и headless/server.
История диалогов и привязки каналов хранятся в SQLite, настройки — в JSON, секреты — в `.env`/переменных
окружения. Целевая платформа — Windows (Linux позже).
Интеграции: OpenCode (HTTP API) и Discord — текст и голос (DAVE, Opus).
В планах (future, не MVP) — «зрение»: VLLM как «глаза» text-only основной модели для экрана и веб-камеры.

## Статус

Архитектура согласована 2026-12-23; кода приложения ещё нет.
В репозитории — `docs/` (архитектура, интеграции, стандарты, ADR, продуктовые решения), `go.mod`, CI и конфиги инструментов.

## Репозиторий

| Путь | Что это |
|---|---|
| [docs/](docs/README.md) | документация: [индекс](docs/README.md), [продуктовые решения](docs/product-decisions.md) |
| [AGENTS.md](AGENTS.md) | правила работы, стек, команды, карта документов |
| [go.mod](go.mod) | модуль `github.com/lynvael/Lily`, Go 1.27.5 |
| [.env.example](.env.example) | шаблон секретов и переменных окружения (`.env` gitignored) |
| [.github/workflows/ci.yml](.github/workflows/ci.yml) | CI: Linux — lint, build, тесты с `-race`; Windows — build и тесты |
| [.golangci.yml](.golangci.yml), [.editorconfig](.editorconfig), [.gitattributes](.gitattributes), [.gitignore](.gitignore) | конфиги инструментов |
| `cmd/`, `internal/`, `adapters/`, `frontend/` | код приложения — план, целевая раскладка в [project-structure](docs/architecture/project-structure.md) |

## Требования

- Go 1.27.5 — для сборки и тестов; код появится позже.
- Wails v3 CLI и Node 26 — понадобятся позже, для фронтенда и desktop-сборки.
- SQLite — отдельно ставить не нужно: встроен через драйвер `modernc.org/sqlite` (pure Go).
- Windows-first: MinGW-w64/CGO и нативные библиотеки (`onnxruntime`, `libdave`) — на этапе кода; Linux — позже.

Пока Go-кода нет, проверять нечего. Команды (`go build ./...`, `go test ./...`, `go test -race ./...`,
`golangci-lint run`) — в [AGENTS.md](AGENTS.md).

## Документация

- [docs/README.md](docs/README.md) — индекс документации: описание, статусы, порядок чтения
- [AGENTS.md](AGENTS.md) — правила, стек, команды
- [docs/product-decisions.md](docs/product-decisions.md) — решения владельца и что осталось на будущее
