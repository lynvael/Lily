# Lily — архитектурный обзор

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

## Назначение

Lily — приложение для общения с ИИ: текстовый и голосовой диалог с подключаемыми движками LLM, STT и TTS, с локальным VAD и внешними интеграциями (OpenCode, Discord). Продукт поставляется как один Go-модуль `github.com/lynvael/Lily` в двух runtime-режимах: десктоп на Wails v3 и headless/server без окна. Архитектурная форма — модульный монолит с DDD-границами внутри одного процесса (см. [0002](../decisions/0002-modular-monolith-ddd.md)).

Документ описывает только контекст, компоненты, потоки и ограничения. Детали по зонам ответственности — по ссылкам:
- границы контекстов и правила импортов — [contexts.md](contexts.md);
- агрегаты, VO, события, инварианты — [domain-model.md](domain-model.md);
- Go-порты и контракты — [ports.md](ports.md);
- Factory/Registry движков — [engines.md](engines.md);
- голосовой конвейер и Silero VAD — [audio-pipeline.md](audio-pipeline.md);
- хранение (SQLite, схема, миграции) — [persistence.md](persistence.md);
- дерево пакетов и composition root — [project-structure.md](project-structure.md);
- интеграции — [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md);
- стандарты — [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md), [frontend.md](../standards/frontend.md);
- будущая фича «зрение» (VLLM как «глаза» основной модели) — [features/vision.md](../features/vision.md);
- принятые решения владельца — [product-decisions.md](../product-decisions.md).

## Контекст системы (C4 L1)

```
                 ┌──────────────────────────────┐
   пользователь ─┤ Desktop UI (React, Wails v3) │
                 └──────────────┬───────────────┘
                                │ bindings / events
┌─────────────┐     ┌───────────▼────────────┐     ┌──────────────────────────────┐
│ Discord API │◄───►│                        │◄───►│ OpenAI-compatible servers    │
│ текст+голос │     │         Lily           │     │ (LLM / STT)                  │
└─────────────┘     │  (modular monolith)    │     ├──────────────────────────────┤
┌─────────────┐     │                        │◄───►│ omnivoice.cpp TTS            │
│ OpenCode    │◄───►│                        │     │ POST /v1/audio/speech        │
│ HTTP API    │     │                        │     ├──────────────────────────────┤
└─────────────┘     └───┬────────────┬───────┘     │ mic / speakers (local)       │
                        │            │             └──────────────────────────────┘
                        │            └────────────► SQLite (история, привязки)
                        └─────────────────────────► ONNX Runtime (Silero VAD, локально)
```

Вне системы остаются сами провайдеры моделей, сервер OpenCode, Discord и ОС-аудиоустройства. Lily хранит собственную конфигурацию (JSON + `.env`/переменные окружения через koanf), историю диалогов и привязки каналов в SQLite (сразу, не in-memory MVP; схема — [persistence.md](persistence.md)). Секреты в MVP — в `.env` (gitignored, в репозитории `.env.example`) и переменных окружения; OS keyring — future. Принятые решения собраны в [product-decisions.md](../product-decisions.md).

В будущем Lily работает с экраном и веб-камерой: VLLM — «глаза» основной модели, распознавание изображений/сцены для text-only основной LLM. Сейчас не делается, зафиксировано как фича в [features/vision.md](../features/vision.md).

## Компоненты

| Компонент | Ответственность | Документ |
|---|---|---|
| Presentation (Wails services) | Тонкие bound-сервисы для фронтенда (TypeScript + React): валидация входа, вызов application-слоя, проброс событий/стримов в UI | [project-structure.md](project-structure.md), [frontend.md](../standards/frontend.md) |
| Context `conversation` | Диалоги, сообщения, жизненный цикл генерации ответа | [domain-model.md](domain-model.md) |
| Context `voice` | Голосовая сессия, VAD-сегментация, оркестрация STT → диалог → TTS → воспроизведение, голосовой UX сессии | [audio-pipeline.md](audio-pipeline.md) |
| Context `settings` | Профиль основной модели (системный промпт + sampling), выбор профилей STT/TTS | [domain-model.md](domain-model.md) |
| Context `integrations` | Привязка внешних каналов (Discord, OpenCode) к диалогам Lily | [integrations/opencode.md](../integrations/opencode.md), [integrations/discord.md](../integrations/discord.md) |
| Context `vision` (future) | Захват экрана/веб-камеры и описание кадра vision-моделью; в MVP отсутствует | [features/vision.md](../features/vision.md) |
| Engine Registry (generic) | Регистрация и сборка движков LLM/STT/TTS по профилям, capabilities | [engines.md](engines.md) |
| Adapters (outbound) | HTTP-провайдеры, ONNX VAD, аудио I/O, OpenCode, Discord (текст+голос), SQLite, JSON-настройки | [project-structure.md](project-structure.md) |
| Platform | Конфиг (koanf), секреты (env/.env), логирование | [project-structure.md](project-structure.md) |

## Потоки данных

### Текстовый чат
1. UI вызывает bound-сервис → `conversation/app.Service.SendMessage`.
2. Сервис добавляет пользовательское сообщение в агрегат `Conversation`, получает активный профиль через порт `ProfileProvider` и открывает стрим `ChatModel.Stream` (OpenAI-совместимый или другой зарегистрированный движок).
3. Дельта-чанки идут потребителю (UI) через `ReplyStream`; по завершении агрегат фиксирует завершённый ответ и сохраняется в SQLite (`ConversationRepository`). Один диалог — одна активная генерация; отмена делается через `context.Context` и `ChatStream.Close`.
4. Контракт LLM-порта и профилей — [ports.md](ports.md), [engines.md](engines.md).

### Голосовой цикл
1. Пользователь включает микрофон кнопкой в UI; захват идёт в нативную частоту → ресемплинг в 16 кГц моно → кадры по 512 сэмплов → Silero VAD (ONNX) → сегментация речи.
2. Сегмент → STT (`Transcriber`) → текст → тот же `conversation/app.Service` → потоковый ответ LLM → разбиение на фразы → TTS (`Synthesizer`, в т.ч. `omnivoice` через `POST /v1/audio/speech`) → очередь воспроизведения.
3. MVP работает в half-duplex: захват приостанавливается на время воспроизведения (по умолчанию). Кнопка вкл/выкл микрофона и регулировка громкости — в MVP; barge-in и wake-word — целевые future-фичи. Референс голосового UX — голосовой режим OpenAI. Детали, буферизация и backpressure — [audio-pipeline.md](audio-pipeline.md).

### Внешние интеграции
- **OpenCode** — мост к агентской сессии OpenCode через её HTTP API: сессия OpenCode ↔ диалог Lily; prompt уходит в `/api/session/{id}/prompt`, ответ собирается из SSE-событий `/api/event`. OpenCode не является LLM-движком Lily (свой агент, модели, инструменты). Паттерны клиента сверены с референсом claudian. См. [integrations/opencode.md](../integrations/opencode.md).
- **Discord** — текст и голос (без голоса интеграция не имеет смысла): библиотека `disgo` v0.21.0 + `godave/golibdave` (DAVE E2EE) + `opus-go` (Opus, чистый Go). Входящие сообщения и голосовые сегменты мапятся на диалог Lily, ответ и синтезированная речь отправляются обратно. Бот живёт в server/headless режиме. См. [integrations/discord.md](../integrations/discord.md).

## Runtime-режимы

| Режим | Сборка/запуск | Что доступно |
|---|---|---|
| Desktop | Wails v3, CGO (по умолчанию) | Окно, embedded frontend, локальные микрофон/динамики, все движки и настройки, Discord (опционально) |
| Server / headless | Wails server build: `go build -tags server` | HTTP-раздача приложения без GUI-окна, Discord (текст+голос), OpenCode интеграции, движки по HTTP; локальный захват звука с устройства не предполагается |

Оба режима используют один composition root и один application-слой; различаются только зарегистрированные драйверы/адаптеры и наличие UI. CGO-адаптеры (VAD, аудио, Discord voice/DAVE) не должны ломать сборку server-режима: их регистрация изолируется build-тегом `cgo`. Локальный голосовой ввод (микрофон) в server-режиме не регистрируется; VAD-адаптер (`vad/sileroonnx`) собирается под тегом `cgo` и используется голосовым конвейером Discord. Голос Discord в server-режиме работает через сетевой голосовой транспорт Discord, а не через локальные устройства. В Wails v3.1.0 экспериментальный CGO-free (purego) backend для macOS/Linux не используется как основной: CGO остаётся обязательным для ONNX Runtime и аудио (см. [0001](../decisions/0001-wails-v3.md)).

## Платформенные ограничения и cgo

Целевая ОС сейчас — **Windows** (desktop и server). Linux — позже, когда созреет; macOS не приоритет. Детали версий и сборки — [libraries.md](../standards/libraries.md).

- **Go**: Wails v3 требует Go ≥ 1.26 (в `go.mod` — 1.27.5).
- **CGO обязателен** для: Wails desktop (по умолчанию), `gen2brain/malgo` (miniaudio; на Windows не требует внешних библиотек, на Linux — `-ldl`), `yalue/onnxruntime_go` (нужен C-компилятор, на Windows — MinGW), Discord voice через `godave`/`libdave` (CGO-биндинг). Opus (`kazzmir/opus-go`) — чистый Go, без cgo.
- **ONNX Runtime shared library** (1.31.x) не коммитится в репозиторий: поставляется/скачивается под платформу (`onnxruntime.dll` на Windows); путь задаётся `ort.SetSharedLibraryPath`. Модель Silero VAD (~2,2 МБ) может лежать в `assets/models/` с зафиксированной версией и checksum.
- **Windows-first**: MinGW для cgo; `onnxruntime.dll`; для Discord voice — `libdave` (версия из `libdave/release.txt` godave v0.3.0 — v1.1.0; ставится скриптом `libdave_install.ps1` из репозитория godave). Linux позже: GTK4/WebKitGTK, ALSA/PulseAudio, `libdave_install.sh`.

## Границы MVP и future

| В MVP | Вне MVP (future) |
|---|---|
| Текстовый чат через OpenAI-совместимый LLM | Фича «зрение»: VLLM как «глаза» text-only основной модели (экран, веб-камера) — [features/vision.md](../features/vision.md) |
| Голосовой half-duplex цикл с Silero VAD, OpenAI-совместимыми STT/TTS и `omnivoice` TTS | Barge-in (прерывание речи), wake-word |
| Голосовой UX: кнопка вкл/выкл микрофона, регулировка громкости | Дополнительные голосовые настройки и сценарии голосового режима |
| Настройки (системный промпт, sampling, профили STT/TTS); история и привязки в SQLite | Временный спул аудио в Temp при нехватке памяти (опционально; по умолчанию — память с ограниченными буферами) |
| Интеграция OpenCode (HTTP/SSE) и Discord (текст + голос, DAVE) | OS keyring секретов, i18n, фронтенд-тесты сверх базовых |
| Секреты из `.env`/env через koanf; конфиг koanf | Linux-десктоп, macOS |

Принятые решения и их последствия — [product-decisions.md](../product-decisions.md).
