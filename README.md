# Lily

Lily — приложение для общения с ИИ: текстовый и голосовой диалог с подключаемыми движками LLM, STT и TTS.
Голосовой ввод сегментируется локальным Silero VAD (ONNX Runtime), без облачных сервисов.
Архитектура — модульный монолит на Go с DDD-границами; две поставки: десктоп на Wails v3 и headless/server.
В планах — интеграции с OpenCode и Discord.

## Статус

Этап архитектуры: документация на согласовании, кода приложения ещё нет.
В репозитории — `docs/` (архитектура, интеграции, стандарты, ADR), `go.mod`, CI и конфиги инструментов.

## Репозиторий

| Путь | Что это |
|---|---|
| [docs/](docs/README.md) | документация: [индекс](docs/README.md), [открытые вопросы](docs/open-questions.md) |
| [go.mod](go.mod) | модуль `github.com/lynvael/Lily`, Go 1.27.5 |
| [.github/workflows/ci.yml](.github/workflows/ci.yml) | CI: lint, build, тесты |
| [.golangci.yml](.golangci.yml), [.editorconfig](.editorconfig), [.gitattributes](.gitattributes), [.gitignore](.gitignore) | конфиги инструментов |
| `cmd/`, `internal/`, `adapters/`, `frontend/` | код приложения — план, целевая раскладка в [project-structure](docs/architecture/project-structure.md) |

## Требования и проверки

- Go 1.27.5 — для сборки и тестов; код появится позже.
- Wails v3 CLI и Node 26 — понадобятся позже, для фронтенда и desktop-сборки.

Пока Go-кода нет, проверять нечего. Команды (`go build ./...`, `go test ./...`, `go test -race ./...`,
`golangci-lint run`), правила работы и карта документов — в [AGENTS.md](AGENTS.md).

## Документация

- [docs/README.md](docs/README.md) — индекс документации: описание, статусы, порядок чтения
- [AGENTS.md](AGENTS.md) — правила, стек, команды
- [docs/open-questions.md](docs/open-questions.md) — открытые вопросы к владельцу