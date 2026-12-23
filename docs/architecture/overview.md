# Lily — архитектурный обзор

Статус: черновик на согласование
Дата: 2026-12-23

## Назначение

Lily — приложение для общения с ИИ: текстовый и голосовой диалог с подключаемыми движками LLM, STT и TTS, с локальным VAD и внешними интеграциями (OpenCode, Discord). Продукт поставляется как один Go-модуль `github.com/lynvael/Lily` в двух runtime-режимах: десктоп на Wails v3 и headless/server без окна. Архитектурная форма — модульный монолит с DDD-границами внутри одного процесса (см. [0002](../decisions/0002-modular-monolith-ddd.md)).

Документ описывает только контекст, компоненты, потоки и ограничения. Детали по зонам ответственности — по ссылкам:
- границы контекстов и правила импортов — [contexts.md](contexts.md);
- агрегаты, VO, события, инварианты — [domain-model.md](domain-model.md);
- Go-порты и контракты — [ports.md](ports.md);
- Factory/Registry движков — [engines.md](engines.md);
- голосовой конвейер и Silero VAD — [audio-pipeline.md](audio-pipeline.md);
- дерево пакетов и composition root — [project-structure.md](project-structure.md);
- интеграции — [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md);
- библиотеки и тесты — [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md).

## Контекст системы (C4 L1)

```
                 ┌──────────────────────────┐
   пользователь ─┤ Desktop UI (Wails v3)    │
                 └────────────┬─────────────┘
                              │ bindings / events
┌─────────────┐     ┌─────────▼──────────┐     ┌───────────────────────────┐
│ Discord API │◄───►│                    │◄───►│ OpenAI-compatible servers  │
└─────────────┘     │      Lily          │     │ (LLM / STT / TTS)          │
┌─────────────┐     │  (modular monolith)│     ├───────────────────────────┤
│ OpenCode    │◄───►│                    │◄───►│ omnivoice.cpp (API TBD)    │
│ HTTP API    │     │                    │     ├───────────────────────────┤
└─────────────┘     │                    │     │ mic / speakers (local)     │
                    └─────────┬──────────┘     └───────────────────────────┘
                              │
                     ONNX Runtime (Silero VAD, локально)
```

Вне системы остаются сами провайдеры моделей, сервер OpenCode, Discord и ОС-аудиоустройства. Lily хранит только собственную конфигурацию и (в future) историю; на MVP история живёт в памяти процесса, а секреты — вне конфиг-файлов (см. [open-questions.md](../open-questions.md)).

## Компоненты

| Компонент | Ответственность | Документ |
|---|---|---|
| Presentation (Wails services) | Тонкие bound-сервисы для фронтенда: валидация входа, вызов application-слоя, проброс событий/стримов в UI | [project-structure.md](project-structure.md) |
| Context `conversation` | Диалоги, сообщения, жизненный цикл генерации ответа | [domain-model.md](domain-model.md) |
| Context `voice` | Голосовая сессия, VAD-сегментация, оркестрация STT → диалог → TTS → воспроизведение | [audio-pipeline.md](audio-pipeline.md) |
| Context `settings` | Профиль основной модели (системный промпт + sampling), выбор профилей STT/TTS | [domain-model.md](domain-model.md) |
| Context `integrations` | Привязка внешних каналов (Discord, OpenCode) к диалогам Lily | [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md) |
| Engine Registry (generic) | Регистрация и сборка движков LLM/STT/TTS по профилям, capabilities | [engines.md](engines.md) |
| Adapters (outbound) | HTTP-провайдеры, ONNX VAD, аудио I/O, OpenCode, Discord, хранилища | [project-structure.md](project-structure.md) |
| Platform | Конфиг, секреты, логирование | [project-structure.md](project-structure.md) |

## Потоки данных

### Текстовый чат
1. UI вызывает bound-сервис → `conversation/app.Service.SendMessage`.
2. Сервис добавляет пользовательское сообщение в агрегат `Conversation`, получает активный профиль через порт `ProfileProvider` и открывает стрим `ChatModel.Stream` (OpenAI-совместимый или другой зарегистрированный движок).
3. Дельта-чанки идут потребителю (UI) через `ReplyStream`; по завершении агрегат фиксирует завершённый ответ. Один диалог — одна активная генерация; отмена делается через `context.Context` и `ChatStream.Close`.
4. Контракт LLM-порта и профилей — [ports.md](ports.md), [engines.md](engines.md).

### Голосовой цикл
1. Захват микрофона → ресемплинг в 16 кГц моно → кадры по 512 сэмплов → Silero VAD (ONNX) → сегментация речи.
2. Сегмент → STT (`Transcriber`) → текст → тот же `conversation/app.Service` → потоковый ответ LLM → разбиение на фразы → TTS (`Synthesizer`) → очередь воспроизведения.
3. MVP работает в half-duplex: захват приостанавливается на время воспроизведения. Прерывание речи (barge-in) — future. Детали, буферизация и backpressure — [audio-pipeline.md](audio-pipeline.md).

### Внешние интеграции
- **OpenCode** — мост к агентской сессии OpenCode через её HTTP API: сессия OpenCode ↔ диалог Lily; prompt уходит в `/api/session/{id}/prompt`, ответ собирается из SSE-событий `/api/event`. OpenCode не является LLM-движком Lily (свой агент, модели, инструменты). См. [integrations/opencode.md](../integrations/opencode.md).
- **Discord** — входящие текстовые сообщения через discordgo v0.29.0 мапятся на диалог Lily, ответ отправляется обратно. Бот живёт в server/headless режиме. Голос Discord — later и под вопросом из-за обязательного DAVE. См. [integrations/discord.md](../integrations/discord.md).

## Runtime-режимы

| Режим | Сборка/запуск | Что доступно |
|---|---|---|
| Desktop | Wails v3, CGO (по умолчанию) | Окно, embedded frontend, локальные микрофон/динамики, все движки и настройки |
| Server / headless | Wails server build: `go build -tags server` | HTTP-раздача приложения без GUI-окна, Discord/OpenCode интеграции, движки по HTTP; локальный захват звука не предполагается |

Оба режима используют один composition root и один application-слой; различаются только зарегистрированные драйверы/адаптеры и наличие UI. CGO-адаптеры (локальный VAD и аудио) не должны ломать сборку server-режима: их регистрация изолируется build-тегом `cgo`, а VAD-порт в server-режиме недоступен (голосовой ввод в headless не входит в MVP). В Wails v3.1.0 экспериментальный CGO-free (purego) backend для macOS/Linux не используется как основной: CGO остаётся обязательным для ONNX Runtime и аудио (см. [0001](../decisions/0001-wails-v3.md)).

## Платформенные ограничения и cgo

- **Go**: Wails v3 требует Go ≥ 1.26 (рекомендованы 1.26.10 / 1.27.3+).
- **CGO обязателен** для: Wails desktop (по умолчанию), `gen2brain/malgo` (miniaudio; на Windows/macOS не требует внешних библиотек, на Linux — `-ldl`), `yalue/onnxruntime_go` (нужен C-компилятор, на Windows — MinGW).
- **ONNX Runtime shared library** (1.31.x) не коммитится в репозиторий: поставляется/скачивается под платформу; путь задаётся `ort.SetSharedLibraryPath`. Модель Silero VAD (~2,2 МБ) может лежать в `assets/models/` с зафиксированной версией и checksum. Детали — [libraries.md](../standards/libraries.md).
- **Linux desktop**: GTK4/WebKitGTK (требования Wails); **Windows**: C-компилятор MinGW для cgo; **macOS**: CoreAudio через malgo.
- **Discord voice**: потребует кодирование Opus и ffmpeg/нативных библиотек; DAVE-шифрование обязательно для голоса Discord с 2026 года — см. риски в [integrations/discord.md](../integrations/discord.md).

## Границы MVP и future

| В MVP | Вне MVP (future) |
|---|---|
| Текстовый чат через OpenAI-совместимый LLM | Отдельный VLLM (text-to-text) — открытый вопрос, не проектируется |
| Голосовой half-duplex цикл с Silero VAD, OpenAI-совместимыми и omnivoice.cpp STT/TTS | Barge-in (прерывание речи), wake-word |
| Настройки: системный промпт и sampling основной модели, выбор профилей движков | Хранение истории в БД, аудиоархив |
| Интеграция OpenCode (HTTP/SSE) и Discord (текст) | Голос Discord, полноценный keyring секретов |
| In-memory репозитории за портами | Реализации портов хранения на диске/в БД |

Открытые вопросы, включая перечисленные выше, собраны в [open-questions.md](../open-questions.md).
