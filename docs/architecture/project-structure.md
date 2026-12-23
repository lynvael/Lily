# Структура проекта

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Дерево ниже — целевая раскладка Go-бэкенда и фронтенда. Правила зависимостей между пакетами — в [contexts.md](contexts.md); здесь только физическая структура, точки сборки и границы. Схема БД, индексы и миграции — в [persistence.md](persistence.md); стек фронтенда — в [frontend.md](../standards/frontend.md).

```
Lily/
├── cmd/
│   └── lily/
│       └── main.go                 # единственная точка входа: флаги/режим, вызов bootstrap
├── internal/
│   ├── bootstrap/                  # composition root: конфиг, секреты, реестры, адаптеры, сервисы, UI
│   │   ├── app.go
│   │   ├── desktop.go              # Wails desktop (CGO)
│   │   ├── server.go               # headless/server (build -tags server)
│   │   ├── engines.go              # регистрация движков (без init())
│   │   └── audio_cgo.go / audio_nocgo.go  # build tags cgo / !cgo
│   ├── conversation/
│   │   ├── domain/                 # Conversation, Message, VO, события, ошибки
│   │   ├── app/                    # use cases, ReplyStream, публичный API
│   │   └── ports/                  # ChatModel, ChatModelFactory, ConversationRepository, ProfileProvider
│   ├── voice/
│   │   ├── domain/                 # VoiceSession, SpeechSegment, Transcript, события
│   │   ├── app/                    # VoiceService, segmenter, turn worker, sentence splitter, голосовой UX
│   │   └── ports/                  # Transcriber/TranscriberFactory, Synthesizer/SynthesizerFactory, ActiveAudioProfiles, VoiceActivityDetector, AudioInput/Output
│   ├── settings/
│   │   ├── domain/                 # Settings, ModelProfile (из conversation/domain), события
│   │   ├── app/                    # загрузка/сохранение настроек, валидация, use cases Settings
│   │   └── ports/                  # SettingsStore
│   ├── integrations/
│   │   ├── domain/                 # ChannelBinding
│   │   ├── app/                    # ChannelService: привязки, приём/отправка сообщений канала
│   │   └── ports/                  # ChannelBindingRepository, ChannelResponder/исходящие шлюзы
│   ├── engines/                    # generic Registry[T], Descriptor, Capabilities, Profile, ошибки
│   ├── audio/                      # чистый Go: downmix, resample, кадрирование, ring buffer
│   ├── platform/
│   │   ├── config/                 # koanf: JSON-конфиг + .env + env-оверрайды, валидация профилей
│   │   ├── secrets/                # SecretResolver: env/.env (future — OS keyring)
│   │   └── logging/                # log/slog настройка
│   └── ui/                         # Wails-bound сервисы (тонкий presentation-адаптер)
│       ├── chat_service.go
│       ├── settings_service.go
│       ├── voice_service.go        # вкл/выкл микрофона, состояние сессии, громкость
│       └── integration_service.go
├── adapters/
│   ├── llm/openai/                 # ChatModel: OpenAI-compatible Chat Completions (SSE)
│   ├── stt/openai/                 # Transcriber: /audio/transcriptions, WAV 16k mono
│   ├── tts/openai/                 # Synthesizer: /audio/speech, PCM/WAV
│   ├── tts/omnivoice/              # Synthesizer: POST /v1/audio/speech (wav/pcm), instructions/language/seed/теги
│   ├── vad/sileroonnx/             # VoiceActivityDetector на onnxruntime_go (cgo)
│   ├── audio/malgo/                # AudioInput/AudioOutput на gen2brain/malgo (cgo)
│   ├── integrations/opencode/      # HTTP-клиент + SSE-подписка (OpenCode 2.x HttpApi)
│   ├── integrations/discord/       # disgo: gateway/REST + voice (golibdave/libdave, opus-go)
│   ├── settings/file/              # SettingsStore: JSON-файл, атомарная запись
│   └── persistence/sqlite/         # ConversationRepository, ChannelBindingRepository; goose-миграции (embed)
├── frontend/
│   ├── src/                        # TypeScript + React, Zustand, shadcn/ui, Tailwind (см. standards/frontend.md)
│   ├── bindings/                   # сгенерировано wails3 generate bindings; не редактировать руками
│   └── dist/                       # собранные ассеты, встраиваются в бинарник
├── assets/
│   └── models/
│       └── silero_vad.onnx         # модель Silero VAD v6.3 (~2,2 МБ) + зафиксированный checksum в docs/CI
├── docs/                           # этот пакет документов
├── .env.example                    # шаблон секретов/переменных окружения (сам .env gitignored)
├── go.mod / go.sum                 # модуль github.com/lynvael/Lily
├── .github/workflows/ci.yml        # CI: тесты, линтер, сборки
├── .golangci.yml                   # конфигурация линтера
├── .gitignore                      # правила игнорирования
├── .gitattributes                  # атрибуты git
└── .editorconfig                   # настройки редактора
```

Файлы root scaffold (`go.mod`, CI, линтер, git-атрибуты) здесь не описываются. `docs/README.md` — индекс документации.

## Composition root

Единственное место, где сходятся все слои, — `internal/bootstrap` + `cmd/lily/main.go`. Порядок инициализации:

1. `main.go` разбирает флаги/режим (`desktop` по умолчанию; `server` — при сборке с `-tags server`) и вызывает `bootstrap.Run(ctx, mode)`.
2. `platform/config` (koanf) читает JSON-конфиг (профили движков, выбор режимов, пути к ONNX Runtime/модели, настройки интеграций, путь к БД), затем `.env` и переменные окружения как оверрайды (env имеет приоритет); `platform/secrets` создаёт `SecretResolver` поверх env/`.env` (future — OS keyring).
3. Создаются реестры `engines.NewRegistry[T]` для LLM/STT/TTS и вызывается `registerEngines(...)` — только явные `Register`, без `init()`.
4. Создаются фабрики движков поверх реестров (реестры + профили + `SecretResolver`), без сборки экземпляров на старте; открывается SQLite (`adapters/persistence/sqlite`, миграции goose накатываются при старте; схема — [persistence.md](persistence.md)); адаптер `settings/file`; при `cgo` — `vad/sileroonnx`, `audio/malgo` и голосовая часть `integrations/discord`; при включённых интеграциях — `integrations/opencode` и/или `integrations/discord`.
5. Собираются app-сервисы: `settings/app` — источник настроек; адаптеры `ProfileProvider` и `ActiveAudioProfiles` реализуют соответствующие порты поверх `settings/app` в composition root (bootstrap/adapters) и передаются в `conversation/app` и `voice/app`; далее собираются `integrations/app` и остальные сервисы. Фабрики движков передаются в `conversation/app` и `voice/app`. Внешние зависимости передаются через порты; для тестов здесь же возможна подмена на фейки (в т.ч. хранилище).
6. Режим:
   - **desktop**: создаётся Wails-приложение (`application.New(application.Options{Services: ..., Assets: ...})`), bound-сервисы из `internal/ui` оборачивают app-сервисы; окно создаётся в коде bootstrap.
   - **server**: `internal/ui` не регистрируется как Wails-окно; Wails server build (`go build -tags server`) либо headless-раннер запускает интеграции и (при необходимости) HTTP-раздачу. Локальные аудио-адаптеры не регистрируются (build tag `!cgo`/`server`), голосовой ввод с микрофона недоступен; голос Discord работает через сетевой транспорт интеграции (нужен `cgo` + `libdave`).
7. `defer close()` в обратном порядке: UI → app-сервисы → движки → адаптеры → закрытие БД → `ort.DestroyEnvironment` (если инициализировали).

`internal/ui` не содержит бизнес-логики: методы bound-сервисов принимают примитивы/DTO, вызывают `app.Service` и транслируют `ReplyStream`/события во фронтенд через Wails events. Пример (ориентир):

```go
type ChatService struct {
    chat *conversationapp.Service
    app  *application.App
}

func (s *ChatService) SendMessage(conversationID string, text string) (string, error) { /* ... */ }
```

## Wails bindings и фронтенд

- Стек: **TypeScript + React**, состояние — **Zustand**, компоненты — **shadcn/ui**, стили — **Tailwind CSS**; версии, структура `frontend/` и правила — [frontend.md](../standards/frontend.md). Скаффолд — `wails3 init -t react`.
- Bound-сервисы живут в `internal/ui`; Wails генерирует модули под `frontend/bindings/github.com/lynvael/Lily/internal/ui/...` командой `wails3 generate bindings` (также автоматически при `wails3 dev` / `wails3 build`). Сгенерированные файлы перезаписываются при каждой генерации: руками не редактируются; в git не коммитятся (добавляются в `.gitignore`) и генерируются в CI/сборке.
- `frontend/dist` встраивается в бинарник через `embed.FS` в desktop-режиме (`application.AssetFileServerFS(assets)`); в server-режиме те же ассеты раздаются Wails server build.
- Контракт с бэкендом: сгенерированные bindings + Wails events для стримов (`reply.delta`, `voice.state`, и т.п.). Формат событий определяет `internal/ui`. Бизнес-логика, данные и секреты — только на Go; фронтенд — представление и локальный UI-state.

## Build tags и платформы

| Тег/условие | Что включает | Зачем |
|---|---|---|
| `server` (Wails) | server build Wails; без нативного окна | headless-развёртывание, Discord-бот |
| `cgo` | `adapters/vad/sileroonnx`, `adapters/audio/malgo`, голосовая часть `adapters/integrations/discord` (golibdave/libdave), их регистрация в bootstrap | ONNX Runtime, локальное аудио и Discord voice требуют CGO; без cgo эти части отсутствуют |
| `integration` (тесты) | интеграционные тесты с testcontainers | не запускаются в обычном `go test ./...`; SQLite-тесты сюда не относятся |

Целевая ОС сейчас — **Windows** (desktop и server); Linux — позже, когда созреет; macOS не приоритет. Desktop-сборка Wails использует CGO по умолчанию; экспериментальный purego-backend Wails 3.1.0 не является опорным (см. [0001](../decisions/0001-wails-v3.md)). На Windows для cgo нужен MinGW.

Нативные артефакты в репозиторий не коммитятся — правила в `.gitignore` + скачивание/упаковка на этапе сборки/установки:
- ONNX Runtime shared libraries 1.31.x (на Windows — `onnxruntime.dll`), путь через `ort.SetSharedLibraryPath`; модель Silero VAD (~2,2 МБ) хранится в `assets/models` с фиксированной версией/checksum.
- `libdave` для Discord voice (версия из `libdave/release.txt` godave v0.3.0 — v1.1.0; ставится скриптом `libdave_install.ps1` из репозитория godave; `libdave_install.sh` для Linux позже); Opus — `kazzmir/opus-go` (чистый Go, без cgo и без ffmpeg).
- Секреты — в `.env` (gitignored) и переменных окружения; в репозитории только `.env.example`.

## Правила размещения кода

- Новый адаптер — всегда в `adapters/<kind>/<engine>`; он не импортирует другие адаптеры и `internal/ui`.
- Новый use case — в `internal/<context>/app`; если ему нужен внешний мир, объявляется порт в `internal/<context>/ports` (или рядом с потребителем).
- Общие чистые алгоритмы (ресемплинг, нарезка кадров, сегментация VAD по вероятностям) — `internal/audio` и `internal/voice/app`; они не зависят от cgo и тестируются табличными тестами.
- `cmd/` содержит только `main.go`; никакой бизнес-логики и прямой регистрации адаптеров вне `bootstrap`.
- Тесты лежат рядом с кодом (`*_test.go`); общие фикстуры/фейки — `internal/<context>/...` или `adapters/<...>/testdata`. Подход — [testing.md](../standards/testing.md).
