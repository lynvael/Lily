# Документация Lily

Статус: актуально (архитектура согласована 2026-12-23)
Дата: 2026-12-23

Язык документации — русский; код и идентификаторы — английские.
Индекс по зонам ответственности; рекомендуемый порядок чтения — в конце.
Правила работы с репозиторием — в [../AGENTS.md](../AGENTS.md).
Решения владельца — в [product-decisions.md](product-decisions.md).

## Архитектура

| Документ | О чём | Статус |
|---|---|---|
| [overview.md](architecture/overview.md) | назначение, компоненты (C4 L1), потоки данных, ограничения | Актуально |
| [contexts.md](architecture/contexts.md) | bounded contexts, ubiquitous language, карта зависимостей и правила импортов | Актуально |
| [domain-model.md](architecture/domain-model.md) | агрегаты, value objects, доменные события, инварианты | Актуально |
| [ports.md](architecture/ports.md) | контракты Go-портов: LLM, STT, TTS, VAD, аудио, репозитории | Актуально |
| [engines.md](architecture/engines.md) | Factory/Registry движков, профили, capabilities, явная регистрация | Актуально |
| [audio-pipeline.md](architecture/audio-pipeline.md) | голосовой цикл: захват → VAD → STT → LLM → TTS → воспроизведение | Актуально |
| [persistence.md](architecture/persistence.md) | хранение SQLite: порты и адаптеры, схема, миграции goose, PRAGMA, тесты | Актуально |
| [project-structure.md](architecture/project-structure.md) | целевое дерево пакетов, composition root, точки сборки (desktop/server) | Актуально |

## Фичи

| Документ | О чём | Статус |
|---|---|---|
| [vision.md](features/vision.md) | VLLM как «глаза» text-only основной LLM: экран и веб-камера; не MVP | Future / backlog |

## Интеграции

| Документ | О чём | Статус |
|---|---|---|
| [opencode.md](integrations/opencode.md) | Lily как клиент HTTP API OpenCode: сессии, поток событий, ограничения API | Актуально |
| [discord.md](integrations/discord.md) | Discord-бот в server-режиме: текст и голос (disgo + golibdave/libdave + opus-go), allowlist, Windows-first | Актуально |

## Стандарты

| Документ | О чём | Статус |
|---|---|---|
| [libraries.md](standards/libraries.md) | выбранные зависимости и версии, принцип «минимум зависимостей» | Актуально |
| [testing.md](standards/testing.md) | пирамида тестов, табличные тесты, testify, testcontainers под tag `integration` | Актуально |
| [frontend.md](standards/frontend.md) | фронтенд TypeScript + React: Zustand, Tailwind, shadcn/ui, Wails bindings/события, голосовой UX | Актуально |

## Решения (ADR)

| ADR | Решение | Статус |
|---|---|---|
| [0001-wails-v3.md](decisions/0001-wails-v3.md) | Wails v3 как desktop- и server-оболочка | Принято |
| [0002-modular-monolith-ddd.md](decisions/0002-modular-monolith-ddd.md) | модульный монолит с DDD-границами | Принято |
| [0003-engine-registry.md](decisions/0003-engine-registry.md) | Factory/Registry для STT/TTS/LLM | Принято |
| [0004-audio-vad-onnx.md](decisions/0004-audio-vad-onnx.md) | локальный VAD: Silero VAD в ONNX Runtime | Принято |

## Продуктовые решения

| Документ | О чём | Статус |
|---|---|---|
| [product-decisions.md](product-decisions.md) | 10 решений владельца (2026-12-23) и что осталось на будущее | Актуально |

## Порядок чтения

1. [overview](architecture/overview.md) — контекст системы
2. [contexts](architecture/contexts.md) — границы и зависимости
3. [domain-model](architecture/domain-model.md) — агрегаты и инварианты
4. [ports](architecture/ports.md) — контракты
5. [engines](architecture/engines.md) — реестр движков
6. [audio-pipeline](architecture/audio-pipeline.md) — голосовой цикл
7. [persistence](architecture/persistence.md) — SQLite: схема и миграции
8. [project-structure](architecture/project-structure.md) — дерево пакетов
9. Стандарты: [libraries](standards/libraries.md), [testing](standards/testing.md), [frontend](standards/frontend.md)
10. Интеграции: [opencode](integrations/opencode.md), [discord](integrations/discord.md)
11. Решения: [ADR-0001](decisions/0001-wails-v3.md), [ADR-0002](decisions/0002-modular-monolith-ddd.md), [ADR-0003](decisions/0003-engine-registry.md), [ADR-0004](decisions/0004-audio-vad-onnx.md)
12. [product-decisions](product-decisions.md) — решения владельца и future-пункты
13. [vision](features/vision.md) — будущая фича «зрение» (не MVP)
