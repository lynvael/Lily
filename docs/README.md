# Документация Lily

Статус: черновик на согласование
Дата: 2026-12-23

Язык документации — русский; код и идентификаторы — английские.
Индекс по зонам ответственности; рекомендуемый порядок чтения — в конце.
Правила работы с репозиторием — в [../AGENTS.md](../AGENTS.md).

## Архитектура

| Документ | О чём | Статус |
|---|---|---|
| [overview.md](architecture/overview.md) | назначение, компоненты (C4 L1), потоки данных, ограничения | Черновик |
| [contexts.md](architecture/contexts.md) | bounded contexts, ubiquitous language, карта зависимостей и правила импортов | Черновик |
| [domain-model.md](architecture/domain-model.md) | агрегаты, value objects, доменные события, инварианты | Черновик |
| [ports.md](architecture/ports.md) | контракты Go-портов: LLM, STT, TTS, VAD, аудио, репозитории | Черновик |
| [engines.md](architecture/engines.md) | Factory/Registry движков, профили, capabilities, явная регистрация | Черновик |
| [audio-pipeline.md](architecture/audio-pipeline.md) | голосовой цикл: захват → VAD → STT → LLM → TTS → воспроизведение | Черновик |
| [project-structure.md](architecture/project-structure.md) | целевое дерево пакетов, composition root, точки сборки (desktop/server) | Черновик |

## Интеграции

| Документ | О чём | Статус |
|---|---|---|
| [opencode.md](integrations/opencode.md) | Lily как клиент HTTP API OpenCode: сессии, поток событий, ограничения API | Черновик |
| [discord.md](integrations/discord.md) | текстовый Discord-бот в server-режиме (discordgo); голос — later | Черновик |

## Стандарты

| Документ | О чём | Статус |
|---|---|---|
| [libraries.md](standards/libraries.md) | выбранные зависимости и версии, принцип «минимум зависимостей» | Черновик |
| [testing.md](standards/testing.md) | пирамида тестов, табличные тесты, testify, testcontainers под tag `integration` | Черновик |

## Решения (ADR)

| ADR | Решение | Статус |
|---|---|---|
| [0001-wails-v3.md](decisions/0001-wails-v3.md) | Wails v3 как desktop- и server-оболочка | Принято |
| [0002-modular-monolith-ddd.md](decisions/0002-modular-monolith-ddd.md) | модульный монолит с DDD-границами | Предложено |
| [0003-engine-registry.md](decisions/0003-engine-registry.md) | Factory/Registry для STT/TTS/LLM | Предложено |
| [0004-audio-vad-onnx.md](decisions/0004-audio-vad-onnx.md) | локальный VAD: Silero VAD в ONNX Runtime | Предложено |

## Открытые вопросы

| Документ | О чём | Статус |
|---|---|---|
| [open-questions.md](open-questions.md) | вопросы к владельцу с рекомендациями (10 пунктов) | Черновик |

## Порядок чтения

1. [overview](architecture/overview.md) — контекст системы
2. [contexts](architecture/contexts.md) — границы и зависимости
3. [domain-model](architecture/domain-model.md) — агрегаты и инварианты
4. [ports](architecture/ports.md) — контракты
5. [engines](architecture/engines.md) — реестр движков
6. [audio-pipeline](architecture/audio-pipeline.md) — голосовой цикл
7. [project-structure](architecture/project-structure.md) — дерево пакетов
8. Стандарты: [libraries](standards/libraries.md), [testing](standards/testing.md)
9. Интеграции: [opencode](integrations/opencode.md), [discord](integrations/discord.md)
10. Решения: [ADR-0001](decisions/0001-wails-v3.md), [ADR-0002](decisions/0002-modular-monolith-ddd.md), [ADR-0003](decisions/0003-engine-registry.md), [ADR-0004](decisions/0004-audio-vad-onnx.md)
11. [open-questions](open-questions.md) — что ещё не решено