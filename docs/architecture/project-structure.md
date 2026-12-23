# Структура проекта

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Дерево ниже — целевая раскладка Go-бэкенда и фронтенда. Правила зависимостей между пакетами — в [contexts.md](contexts.md); здесь только физическая структура, точки сборки и границы. Схема БД, индексы и миграции — в [persistence.md](persistence.md); стек фронтенда — в [frontend.md](../standards/frontend.md).

```
Lily/
├── assets.go                       # package lily; //go:embed all:frontend/dist (embed только из корня репо)
├── cmd/
│   └── lily/
│       └── main.go                 # точка входа: signal ctx → bootstrap.Run
├── internal/
│   ├── bootstrap/
│   │   └── app.go                  # composition root (desktop-срез; server-режим — план)
│   ├── conversation/
│   │   ├── domain/                 # Conversation, Message, VO, события, ошибки
│   │   ├── app/                    # use cases, ReplyStream, публичный API
│   │   └── ports/                  # ChatModel, ChatModelFactory, ConversationRepository, ProfileProvider
│   ├── settings/
│   │   ├── domain/                 # Settings, события; ModelProfile — из conversation/domain
│   │   ├── app/                    # загрузка/сохранение настроек, валидация, use cases
│   │   └── ports/                  # SettingsStore
│   ├── engines/                    # generic Registry[T], Descriptor, Capabilities, Profile, ошибки
│   ├── platform/
│   │   ├── config/                 # koanf: JSON-конфиг + .env + env (см. «Конфигурация и окружение»)
│   │   ├── secrets/                # SecretResolver: env/.env (future — OS keyring)
│   │   └── logging/                # log/slog настройка
│   ├── ui/                         # chat_service.go, settings_service.go, dto.go (тонкий presentation)
│   ├── voice/                      # план: domain/, app/, ports/ (голосовой цикл)
│   ├── integrations/               # план: domain/, app/, ports/ (OpenCode, Discord)
│   └── audio/                      # план: чистый Go downmix/resample/кадрирование/ring buffer
├── adapters/
│   ├── llm/openai/                 # ChatModel: OpenAI-compatible Chat Completions (SSE)
│   ├── persistence/sqlite/         # ConversationRepository; db.go, migrations.go, migrations/00001_init.sql
│   ├── settings/file/              # SettingsStore: JSON-файл, атомарная запись
│   ├── stt/openai/                 # план: Transcriber (/audio/transcriptions, WAV 16k mono)
│   ├── tts/openai/                 # план: Synthesizer (/audio/speech, PCM/WAV)
│   ├── tts/omnivoice/              # план: Synthesizer (POST /v1/audio/speech)
│   ├── vad/sileroonnx/             # план: VoiceActivityDetector на onnxruntime_go (cgo)
│   ├── audio/malgo/                # план: AudioInput/AudioOutput на gen2brain/malgo (cgo)
│   └── integrations/               # план: opencode/ (HTTP+SSE), discord/ (disgo voice/DAVE)
├── frontend/
│   ├── src/
│   │   ├── app/                    # App.tsx, AppSidebar.tsx, main.tsx
│   │   ├── features/chat/          # чат, стрим-ответы, отмена генерации
│   │   ├── features/settings/      # профиль модели, sampling, промпт
│   │   ├── components/             # common/, ui/ (shadcn)
│   │   ├── stores/                 # Zustand: chatStore, settingsStore, uiStore
│   │   ├── lib/                    # backend.ts, wailsBackend.ts, mockBackend.ts, utils.ts
│   │   └── styles/                 # Tailwind (globals.css)
│   ├── bindings/                   # сгенерировано wails3; .gitignore; не редактировать руками
│   ├── dist/                       # vite build; .gitkeep — placeholder для embed (dist/* игнорируется)
│   ├── index.html
│   ├── package.json / package-lock.json / vite.config.ts / tsconfig.json / components.json
│   └── public/                     # статика Vite
├── build/                          # Wails scaffold (Taskfile, иконки, упаковка); build/ios/app_options_default.go удалён
├── assets/models/                  # план: silero_vad.onnx (v6.3, ~2,2 МБ) + checksum в docs/CI
├── config.example.json             # пример конфига: engines.{llm,stt,tts}, dbPath, logLevel
├── .env.example                    # шаблон секретов/переменных окружения (реальный .env gitignored)
├── docs/                           # этот пакет документов
├── go.mod / go.sum                 # модуль github.com/lynvael/Lily
├── .github/workflows/ci.yml        # CI: Windows-only lint/build/test; шаги пропускаются без *.go
├── .golangci.yml                   # линтер; исключает ^build/ (vendored Wails scaffold)
├── .gitignore                      # правила игнорирования (.env, dist/*, bindings/, /build/bin/ и т.п.)
├── .gitattributes                  # атрибуты git
└── .editorconfig                   # настройки редактора
```

Фактический первый срез: Go — `conversation` (domain/app/ports), `settings`, реестр `engines`, `platform` (config/secrets/logging), `ui` (`ChatService`, `SettingsService`), адаптеры `llm/openai`, `persistence/sqlite`, `settings/file`; фронтенд — чат и настройки (React/TS). Пакеты `voice`, `integrations`, `audio`, адаптеры STT/TTS/VAD/Discord/OpenCode, голосовые/интеграционные UI-экраны и server-режим в дереве помечены «план» (целевая архитектура сохранена). `docs/README.md` — индекс документации.

Корневые элементы первого среза:
- `assets.go` — `package lily` с `//go:embed all:frontend/dist`; директива обязана находиться в корне репозитория, так как Go не позволяет `embed` из родительских каталогов. В `bootstrap` встраиваемый `lily.Assets` передаётся в `application.AssetFileServerFS`.
- `config.example.json` — пример конфигурации (схема и переменные — в разделе «Конфигурация и окружение»); `.env.example` — шаблон секретов/переменных, реальный `.env` игнорируется git.
- `frontend/dist/.gitkeep` — placeholder для Go embed: `.gitignore` игнорирует `frontend/dist/*`, кроме `.gitkeep`, поэтому чистый клон собирается; `vite build` пересоздаёт `dist` (placeholder не мешает).
- `build/` — vendored Wails scaffold; `build/ios/app_options_default.go` удалён (неиспользуемый файл ломал `go build ./...`), `.golangci.yml` исключает путь `^build/` из линтинга и форматирования.
  - Вендорные Taskfile/Dockerfile в `build/` вызывают `go build` с пакетом `./cmd/lily` (точка входа; корневой пакет `lily` — библиотека с `assets.go`); при обновлении scaffold (`wails3 update build-assets`) это можно потерять — проверять после обновления.
  - `build/ios` и `build/android` — overlay-задачи, по-прежнему рассчитанные на `main` в корне, и временно нерабочие (Windows-first; мобильные платформы не используются) — известное ограничение.

## Composition root

Единственное место, где сходятся все слои, — `internal/bootstrap` + `cmd/lily/main.go`. Порядок инициализации:

1. `main.go` создаёт signal-context (SIGINT/SIGTERM) и вызывает `bootstrap.Run(ctx)`; разбор флагов и явный выбор режима — план (server-режим — план).
2. `platform/config.Load()` читает JSON-конфиг и env-оверрайды, затем `platform/secrets.New(config.EnvFilePath())` создаёт `SecretResolver` поверх env/`.env` (см. «Конфигурация и окружение»).
3. Создаётся реестр LLM (`engines.NewRegistry[ports.ChatModel](EngineLLM)`), регистрируется адаптер `openai` — только явный `Register`, без `init()`. Реестры и адаптеры STT/TTS — план.
4. Создаются фабрики движков поверх реестров (реестры + профили + `SecretResolver`), без сборки экземпляров на старте; открывается SQLite (`adapters/persistence/sqlite.Open` → `Migrate` → `NewConversationRepository`; схема — [persistence.md](persistence.md)); создаётся `adapters/settings/file` (`settings.json` в конфиг-директории). При `cgo` — `vad/sileroonnx`, `audio/malgo` и голосовая часть `integrations/discord`; интеграции OpenCode/Discord — план.
5. Собираются app-сервисы: `settings/app` — источник настроек (с `ProfileLookup` по конфигу); `conversation/app` получает `ChatModelFactory` (`registryChatFactory` в bootstrap поверх реестра и профилей) и `ProfileProvider` (`settingsProfileProvider` — адаптер над `settings/app`, реализованный в bootstrap). Адаптеры `ActiveAudioProfiles` для `voice/app` и `integrations/app` — план. Внешние зависимости передаются через порты; для тестов здесь же возможна подмена на фейки (в т.ч. хранилище).
6. Режим:
   - **desktop** (реализовано): создаётся Wails-приложение (`application.New(application.Options{Services: ..., Assets: ...})`), bound-сервисы из `internal/ui` (`ChatService`, `SettingsService`) оборачивают app-сервисы, регистрируются типы событий `reply.*`, окно создаётся в bootstrap.
   - **server** (план): Wails server build (`go build -tags server`) либо headless-раннер; локальные аудио-адаптеры не регистрируются (build tag `!cgo`/`server`), голосовой ввод с микрофона недоступен; голос Discord работает через сетевой транспорт интеграции (нужен `cgo` + `libdave`).
7. Закрытие в обратном порядке: UI/app-сервисы → адаптеры → `db.Close()` (в `OnShutdown` и по завершении `Run`) → `ort.DestroyEnvironment` (когда появится ONNX).

`internal/ui` не содержит бизнес-логики: методы bound-сервисов принимают примитивы/DTO, вызывают app-сервисы и транслируют `ReplyStream`/события во фронтенд через Wails events. Фактическая форма (ориентир):

```go
type ChatBackend interface { /* методы conversation/app */ }

type ChatService struct {
    chat    ChatBackend
    emitter EventEmitter
}

func (s *ChatService) SendMessage(conversationID string, text string) (string, error) { /* ... */ }
```

## Конфигурация и окружение

Данные конфигурации ищутся так (`internal/platform/config`, `internal/platform/secrets`, `internal/bootstrap`):

| Переменная | Назначение | Значение по умолчанию |
|---|---|---|
| `LILY_CONFIG` | путь к JSON-конфигу | Windows: `%APPDATA%\Lily\config.json` (`os.UserConfigDir()/Lily/config.json`); Linux позже |
| `LILY_ENV_FILE` | путь к `.env` | `<configDir>/.env`, если существует, иначе `./.env`; отсутствие файла допустимо |
| `LILY_DB_PATH` | путь к SQLite | `<configDir>/lily.db` (`%APPDATA%\Lily\lily.db` на Windows) |
| `LILY_LOG_LEVEL` | уровень `log/slog`: `debug`/`info`/`warn`/`error` (неизвестное значение → `info`) | `info` |

- **Приоритет**: JSON-конфиг < `.env` < переменные окружения процесса. `config.Load()` подключает `.env` (путь из `EnvFilePath`) между JSON и env; из `.env`/env для конфига используются `LILY_DB_PATH` и `LILY_LOG_LEVEL`, остальные переменные `.env` доступны как секреты. `LILY_CONFIG` и `LILY_ENV_FILE` читаются напрямую из окружения процесса. `SecretResolver` читает `.env` (тот же `EnvFilePath`) и отдаёт приоритет переменным окружения процесса над файлом; неизвестный/пустой `secret_ref` — ошибка.
- **`config.example.json`**: `engines.llm` / `engines.stt` / `engines.tts` — массивы профилей (`id`, `engine`, `type`, `endpoint`, `model`, `secret_ref`, `params`); `dbPath` и `logLevel` — скалярные поля. Пустой `dbPath` → путь по умолчанию. При загрузке проверяются: непустые `id` и `engine`, совпадение `type` с секцией, уникальность `id` внутри секции; отсутствующий файл конфига — не ошибка (пустые профили, пути по умолчанию). В примере — один LLM-профиль `openai-main` (`engine: "openai"`, `secret_ref: "OPENAI_API_KEY"`), пустые `stt`/`tts`.
- **`.env.example`** (репозиторий; реальный `.env` в `.gitignore`): примеры имён секретов `OPENAI_API_KEY`, `OPENCODE_PASSWORD`, `DISCORD_BOT_TOKEN`; в профилях хранится только имя (`secret_ref`), не значение. Теми же переменными можно задавать `LILY_DB_PATH`/`LILY_LOG_LEVEL` (см. приоритет выше).
- **`settings.json`**: настройки приложения (`Settings` — профиль модели, выбранные STT/TTS-профили) пишутся `adapters/settings/file` в `configDir` (`%APPDATA%\Lily\settings.json`) отдельно от `config.json`; при отсутствии файла возвращаются значения по умолчанию.
- **SQLite**: файл `lily.db` открывается в bootstrap до сборки app-сервисов; миграции goose накатываются при старте; путь и PRAGMA — [persistence.md](persistence.md).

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
