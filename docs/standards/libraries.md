# Библиотеки и зависимости

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Проверено через `proxy.golang.org` и GitHub 2026-12-23. Принцип: минимум зависимостей; где хватает стандартной библиотеки Go — берём stdlib. Большие бинарники и нативные библиотеки в репозиторий не коммитятся (кроме модели Silero VAD ~2,2 МБ с фиксированной версией/checksum). Фронтенд-зависимости не дублируются здесь — см. [frontend.md](frontend.md).

## Выбранные зависимости (Go)

| Модуль | Версия | Назначение | Статус / примечание | Источник |
|---|---|---|---|---|
| Go | `go.mod` пинит `1.27.5`; минимум для Wails v3 — `1.26` | Язык/тулчейн | selected | <https://wails.io/blog/wails-v3-released/> |
| `github.com/wailsapp/wails/v3` | `v3.1.0` (2026-11-01) | Desktop (Wails v3) + server build без окна (`-tags server`), bindings | selected | <https://wails.io/blog/wails-v3-1-released/>, <https://wails.io/guides/server-build/> |
| `github.com/knadh/koanf/v2` | `v2.4.1` (2026-10-18) | Конфигурация: JSON-файл + `.env` + env-оверрайды | selected | <https://github.com/knadh/koanf> |
| `github.com/knadh/koanf/providers/file` | `v1.2.1` | Провайдер файла конфига (JSON) | selected (подмодуль koanf) | proxy.golang.org |
| `github.com/knadh/koanf/providers/env/v2` | `v2.0.2` | Провайдер переменных окружения | selected (подмодуль koanf) | proxy.golang.org |
| `github.com/knadh/koanf/parsers/json` | `v1.0.1` | Парсер JSON | selected (подмодуль koanf) | proxy.golang.org |
| `github.com/knadh/koanf/parsers/dotenv` | `v1.1.3` | Парсер `.env` (для `SecretResolver`/конфига) | selected (подмодуль koanf) | proxy.golang.org |
| `github.com/jmoiron/sqlx` | `v1.4.0` | Обёртка над `database/sql` для репозиториев | selected | <https://github.com/jmoiron/sqlx> |
| `modernc.org/sqlite` | `v1.64.0` (2026-12-01) | Драйвер SQLite на чистом Go (без CGO) | selected | <https://gitlab.com/cznic/sqlite> |
| `github.com/pressly/goose/v3` | `v3.30.2` (2026-11-25) | Миграции SQLite (embed, `goose.SetBaseFS`) | selected | <https://github.com/pressly/goose> |
| `github.com/disgoorg/disgo` | `v0.21.0` (2026-12-20) | Discord REST + gateway + voice; DAVE через golibdave | selected (текст+голос) | <https://github.com/disgoorg/disgo> |
| `github.com/disgoorg/godave/golibdave` | `v0.3.0` (2026-07-16) | CGO-биндинг `libdave` для DAVE E2EE в disgo voice; требует `libdave` (release.txt: v1.1.0 для v0.3.0) | selected | <https://github.com/disgoorg/godave> |
| `github.com/kazzmir/opus-go` | `v1.7.1` (2026-10-22) | Opus encode/decode на чистом Go (транспилированный libopus, без cgo, PCM 48 кГц) | selected | <https://github.com/kazzmir/opus-go> |
| `github.com/gorilla/websocket` | `v1.5.3` | WebSocket | selected при необходимости (WebSocket); сейчас транзитивно через disgo | <https://github.com/gorilla/websocket> |
| `github.com/yalue/onnxruntime_go` | `v1.38.0` | Go-обвязка ONNX Runtime (cgo, динамическая загрузка shared library); Silero VAD | selected | <https://github.com/yalue/onnxruntime_go> |
| ONNX Runtime | `1.31.x` shared libraries (`onnxruntime.dll` на Windows) | C API, совместимый с `onnxruntime_go` v1.38.0 | selected (внешний бинарник, не коммитить) | <https://github.com/microsoft/onnxruntime/releases> |
| Silero VAD | тег `v6.3` (2026-11-23), `silero_vad.onnx` (~2,2 МБ), MIT | Модель VAD; 16 кГц, кадр 512 + контекст 64 | selected (модель в `assets/models/`) | <https://github.com/snakers4/silero-vad> |
| `github.com/gen2brain/malgo` | `v0.11.28` (2026-11-14) | Захват/воспроизведение звука (биндинг miniaudio, cgo; WASAPI на Windows) | selected | <https://github.com/gen2brain/malgo> |
| `github.com/stretchr/testify` | `v1.12.1` (2026-08-17) | Утверждения (`require`/`assert`), табличные тесты | selected | <https://github.com/stretchr/testify> |
| `github.com/testcontainers/testcontainers-go` | `v0.45.0` (2026-11-05) | Интеграционные тесты с Docker-контейнерами: только внешние сервисы (OpenCode/моки); для SQLite не нужен | selected (build tag `integration`) | <https://github.com/testcontainers/testcontainers-go> |
| `github.com/google/uuid` | `v1.6.0` | ID (UUIDv7) для доменных VO | selected | <https://github.com/google/uuid> |
| `github.com/golangci/golangci-lint` (CLI) | `v2.16.0` (2026-12-09) | Линтер (конфиг `.golangci.yml`) | selected (dev tool) | <https://github.com/golangci/golangci-lint> |

Frontend (TypeScript + React, Zustand, shadcn/ui, Tailwind, Vite и т.д.) — отдельный документ: [frontend.md](frontend.md).

## stdlib вместо библиотек

| Задача | Решение | Почему |
|---|---|---|
| HTTP-клиент/сервер, SSE-парсинг OpenCode | `net/http` + `bufio`/`encoding/json` | OpenAI-compatible и OpenCode — обычный HTTP/SSE; SDK не нужен |
| Логирование | `log/slog` | Структурные логи в stdlib |
| WAV-кодирование/декодирование для STT и `omnivoice` | `encoding/binary` (минимальный RIFF/WAV writer/reader в `internal/audio`) | Небольшой объём кода, нет лишней зависимости |
| Ресемплинг/нарезка аудио | свой пакет `internal/audio` (чистый Go) | Частоты 48↔16 кГц и 16↔48 кГц для речи; без cgo-зависимости libsamplerate |
| Секреты | env + `.env` через koanf (`SecretResolver`); future: OS keyring — отдельный адаптер того же интерфейса | Не тащим keyring-библиотеку сейчас; в репозитории только `.env.example` |

## Платформенные и cgo-последствия

Целевая ОС сейчас — **Windows** (desktop и server); Linux — позже, когда созреет; macOS не приоритет.

- **Wails v3.1.0**: CGO по умолчанию; `WAILS_PUREGO=1` (CGO-free) — экспериментальный backend для macOS/Linux и не покрывает ONNX/аудио, поэтому не опорный. Desktop на Windows требует C-компилятор (MinGW) для cgo-пакетов; Linux позже — GTK4/WebKitGTK и libdl.
- **ONNX Runtime**: `onnxruntime_go` требует cgo и загрузки shared library (`onnxruntime.dll` на Windows, `libonnxruntime.so.1.31.x` / `libonnxruntime.dylib` на других ОС) по пути, задаваемому `ort.SetSharedLibraryPath`; версия должна соответствовать 1.31.x. Бинарники не коммитятся; упаковка/скачивание — в сборке/установщике (исключения — в `.gitignore`).
- **malgo**: cgo, но без внешних библиотек на Windows (WASAPI); на Linux линкуется `-ldl` (ALSA/PulseAudio). В server-сборке без cgo адаптеры VAD/аудио исключаются build-тегом `cgo`.
- **Discord voice**: `disgo` — чистый Go, но `golibdave` требует cgo и `libdave` (Windows: MinGW + `libdave_install.ps1` из godave; версия `libdave` — по `libdave/release.txt` установленного godave, для v0.3.0 — v1.1.0). Opus — `kazzmir/opus-go` (чистый Go, без cgo и ffmpeg). DLL `libdave` не коммитятся; при обновлении godave с изменением minor может потребоваться переустановка `libdave`.
- **SQLite**: `modernc.org/sqlite` — чистый Go, CGO не нужен; миграции `goose` встраиваются в бинарник (`embed`). Подробности схемы и прагм — [persistence.md](../architecture/persistence.md).
- **Секреты**: env + `.env` (gitignored, в репозитории `.env.example`); future: OS keyring.

## Проверка версий перед реализацией

Версии выше зафиксированы на 2026-12-23 и проверены по `proxy.golang.org` и GitHub Releases/README. Перед стартом разработки и при обновлении зависимостей перепроверить: Wails v3 (патчи/Go toolchain), `onnxruntime_go` ↔ ONNX Runtime (совпадение C API заголовков), Silero VAD (тег/размер/checksum модели), disgo/godave (голос и DAVE, `libdave` версия), koanf-подмодули, sqlx/`modernc.org/sqlite`/goose, testcontainers-go. Реально непроверенные факты (auth внешнего OpenCode, имена выходов Silero ONNX, скорость/качество ресемплера) перечислены в [product-decisions.md](../product-decisions.md).
