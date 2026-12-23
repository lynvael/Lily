# Структура проекта

Статус: черновик на согласование
Дата: 2026-12-23

Дерево ниже — целевая раскладка Go-бэкенда и фронтенда. Правила зависимостей между пакетами — в [contexts.md](contexts.md); здесь только физическая структура, точки сборки и границы.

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
│   │   ├── app/                    # VoiceService, segmenter, turn worker, sentence splitter
│   │   └── ports/                  # Transcriber/TranscriberFactory, Synthesizer/SynthesizerFactory, ActiveAudioProfiles, VoiceActivityDetector, AudioInput/Output
│   ├── settings/
│   │   ├── domain/                 # Settings, ModelProfile (из conversation/domain), события
│   │   ├── app/                    # загрузка/сохранение настроек, валидация, use cases Settings
│   │   └── ports/                  # SettingsStore
│   ├── integrations/
│   │   ├── domain/                 # ChannelBinding
│   │   ├── app/                    # ChannelService: привязки, приём/отправка сообщений канала
│   │   └── ports/                  # ChannelResponder/исходящие шлюзы (по необходимости)
│   ├── engines/                    # generic Registry[T], Descriptor, Capabilities, Profile, ошибки
│   ├── audio/                      # чистый Go: downmix, resample, кадрирование, ring buffer
│   ├── platform/
│   │   ├── config/                 # загрузка конфиг-файла (JSON), env-оверрайды
│   │   ├── secrets/                # SecretResolver: env (MVP)
│   │   └── logging/                # log/slog настройка
│   └── ui/                         # Wails-bound сервисы (тонкий presentation-адаптер)
│       ├── chat_service.go
│       ├── settings_service.go
│       ├── voice_service.go
│       └── integration_service.go
├── adapters/
│   ├── llm/openai/                 # ChatModel: OpenAI-compatible Chat Completions (SSE)
│   ├── stt/openai/                 # Transcriber: /audio/transcriptions, WAV 16k mono
│   ├── stt/omnivoice/              # Transcriber: заготовка, API уточняется
│   ├── tts/openai/                 # Synthesizer: /audio/speech, PCM/WAV
│   ├── tts/omnivoice/              # Synthesizer: заготовка, API уточняется
│   ├── vad/sileroonnx/             # VoiceActivityDetector на onnxruntime_go (cgo)
│   ├── audio/malgo/                # AudioInput/AudioOutput на gen2brain/malgo (cgo)
│   ├── integrations/opencode/      # HTTP-клиент HttpApi + SSE-подписка
│   ├── integrations/discord/       # discordgo gateway/REST (текст)
│   ├── settings/file/              # SettingsStore: JSON-файл, атомарная запись
│   └── persistence/memory/         # ConversationRepository, ChannelBinding store (MVP)
├── frontend/
│   ├── src/                        # UI-код (стек — открытый вопрос)
│   ├── bindings/                   # сгенерировано wails3 generate bindings; не редактировать руками
│   └── dist/                       # собранные ассеты, встраиваются в бинарник
├── assets/
│   └── models/
│       └── silero_vad.onnx         # модель Silero VAD v6.3 (~2,2 МБ) + зафиксированный checksum в docs/CI
├── docs/                           # этот пакет документов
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
2. `platform/config` читает JSON-конфиг (профили движков, выбор режимов, пути к ONNX Runtime/модели, настройки интеграций) + env-оверрайды; `platform/secrets` создаёт `SecretResolver`.
3. Создаются реестры `engines.NewRegistry[T]` для LLM/STT/TTS и вызывается `registerEngines(...)` — только явные `Register`, без `init()`.
4. Создаются фабрики движков поверх реестров (реестры + профили + `SecretResolver`), без сборки экземпляров на старте; адаптеры `settings/file`, `persistence/memory`, а при `cgo` — `vad/sileroonnx` и `audio/malgo`; при включённых интеграциях — `integrations/opencode` и/или `integrations/discord`.
5. Собираются app-сервисы: `settings/app` — источник настроек; адаптеры `ProfileProvider` и `ActiveAudioProfiles` реализуют соответствующие порты поверх `settings/app` в composition root (bootstrap/adapters) и передаются в `conversation/app` и `voice/app`; далее собираются `integrations/app` и остальные сервисы. Фабрики движков передаются в `conversation/app` и `voice/app`. Внешние зависимости передаются через порты; для тестов здесь же возможна подмена на фейки.
6. Режим:
   - **desktop**: создаётся Wails-приложение (`application.New(application.Options{Services: ..., Assets: ...})`), bound-сервисы из `internal/ui` оборачивают app-сервисы; окно создаётся в коде bootstrap.
   - **server**: `internal/ui` не регистрируется как Wails-окно; Wails server build (`go build -tags server`) либо headless-раннер запускает интеграции и (при необходимости) HTTP-раздачу. Аудио-адаптеры не регистрируются (build tag `!cgo`/`server`), голосовой ввод недоступен.
7. `defer close()` в обратном порядке: UI → app-сервисы → движки → адаптеры → `ort.DestroyEnvironment` (если инициализировали).

`internal/ui` не содержит бизнес-логики: методы bound-сервисов принимают примитивы/DTO, вызывают `app.Service` и транслируют `ReplyStream`/события во фронтенд через Wails events. Пример (ориентир):

```go
type ChatService struct {
    chat *conversationapp.Service
    app  *application.App
}

func (s *ChatService) SendMessage(conversationID string, text string) (string, error) { /* ... */ }
```

## Wails bindings и фронтенд

- Bound-сервисы живут в `internal/ui`; Wails генерирует модули под `frontend/bindings/github.com/lynvael/Lily/internal/ui/...` командой `wails3 generate bindings` (также автоматически при `wails3 dev` / `wails3 build`). Сгенерированные файлы перезаписываются при каждой генерации: руками не редактируются; в git не коммитятся (добавляются в `.gitignore`) либо коммитятся по договорённости — по умолчанию **не коммитить** и генерировать в CI/сборке.
- `frontend/dist` встраивается в бинарник через `embed.FS` в desktop-режиме (`application.AssetFileServerFS(assets)`); в server-режиме те же ассеты раздаются Wails server build.
- Стек фронтенда (фреймворк, сборщик, state management) не зафиксирован — см. [open-questions.md](../open-questions.md). Контракт с бэкендом: сгенерированные bindings + Wails events для стримов (`reply.delta`, `voice.state`, и т.п.). Формат событий определяет `internal/ui`.

## Build tags и платформы

| Тег/условие | Что включает | Зачем |
|---|---|---|
| `server` (Wails) | server build Wails; без нативного окна | headless-развёртывание, Discord-бот |
| `cgo` | `adapters/vad/sileroonnx`, `adapters/audio/malgo`, их регистрация в bootstrap | ONNX Runtime и аудио требуют CGO; без cgo эти адаптеры отсутствуют |
| `integration` (тесты) | интеграционные тесты с testcontainers | не запускаются в обычном `go test ./...` |

Desktop-сборка Wails использует CGO по умолчанию; экспериментальный purego-backend Wails 3.1.0 не является опорным (см. [0001](../decisions/0001-wails-v3.md)). Большие бинарники (ONNX Runtime shared libs, ffmpeg/libopus для Discord voice later) в репозиторий не коммитятся — правила в `.gitignore` + скачивание/упаковка на этапе сборки/установки; модель Silero VAD (~2,2 МБ) хранится в `assets/models` с фиксированной версией/checksum.

## Правила размещения кода

- Новый адаптер — всегда в `adapters/<kind>/<engine>`; он не импортирует другие адаптеры и `internal/ui`.
- Новый use case — в `internal/<context>/app`; если ему нужен внешний мир, объявляется порт в `internal/<context>/ports` (или рядом с потребителем).
- Общие чистые алгоритмы (ресемплинг, нарезка кадров, сегментация VAD по вероятностям) — `internal/audio` и `internal/voice/app`; они не зависят от cgo и тестируются табличными тестами.
- `cmd/` содержит только `main.go`; никакой бизнес-логики и прямой регистрации адаптеров вне `bootstrap`.
- Тесты лежат рядом с кодом (`*_test.go`); общие фикстуры/фейки — `internal/<context>/...` или `adapters/<...>/testdata`. Подход — [testing.md](../standards/testing.md).
