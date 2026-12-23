# AGENTS.md

Lily — приложение для общения с ИИ: текстовый и голосовой диалог с подключаемыми LLM, STT и TTS,
локальный Silero VAD (ONNX Runtime), десктоп на Wails v3 и headless/server-режим.

Сейчас этап архитектуры: кода приложения нет, в репозитории документация (`docs/`) и scaffold
(`go.mod`, CI, конфиги инструментов).

## Стек

- Go 1.27.5, модуль `github.com/lynvael/Lily`, зависимостей пока нет.
- Desktop: Wails v3; server-сборка — `go build -tags server` (план).
- Язык документации — русский; код и идентификаторы — английские.

## Правила

1. Используем DDD и ООП; функциональный стиль — по месту, где он убирает бойлерплейт.
   Пример: Functional Options для конструкторов/конфигурации лучше, чем ООП-бойлерплейт.
2. Комментарии НЕ пересказывают код. Комментарии короткие и только там, где код сложный или неочевидный.
3. Go-тесты табличные, используем testify и testcontainers (интеграционные — под build tag
   `integration`; подробности в [docs/standards/testing.md](docs/standards/testing.md)).
4. Домен не зависит от инфраструктуры; правила импортов — [docs/architecture/contexts.md](docs/architecture/contexts.md).
5. Новые зависимости — осознанно, через [docs/standards/libraries.md](docs/standards/libraries.md).
6. Архитектурные решения с trade-offs фиксируются короткими ADR в [docs/decisions/](docs/decisions/).
7. Изменение считается готовым после code review.

## Карта документов

- Архитектура: [overview](docs/architecture/overview.md), [contexts](docs/architecture/contexts.md),
  [domain-model](docs/architecture/domain-model.md), [ports](docs/architecture/ports.md),
  [engines](docs/architecture/engines.md), [audio-pipeline](docs/architecture/audio-pipeline.md),
  [project-structure](docs/architecture/project-structure.md)
- Интеграции: [opencode](docs/integrations/opencode.md), [discord](docs/integrations/discord.md)
- Стандарты: [libraries](docs/standards/libraries.md), [testing](docs/standards/testing.md)
- Решения: [ADR-0001 Wails v3](docs/decisions/0001-wails-v3.md) (Принято),
  [ADR-0002 модульный монолит](docs/decisions/0002-modular-monolith-ddd.md),
  [ADR-0003 реестр движков](docs/decisions/0003-engine-registry.md),
  [ADR-0004 Silero VAD](docs/decisions/0004-audio-vad-onnx.md) (Предложены)
- Открытые вопросы: [open-questions](docs/open-questions.md)

Полный индекс с описаниями и статусами: [docs/README.md](docs/README.md).

## Команды

```bash
go build ./...        # сборка
go test ./...         # тесты
go test -race ./...   # тесты с детектором гонок
golangci-lint run     # линтеры (конфиг: .golangci.yml)
```

CI: [.github/workflows/ci.yml](.github/workflows/ci.yml) — lint, build, `go test -race`;
шаги пропускаются, пока в репозитории нет `*.go` файлов.