# Библиотеки и зависимости

Статус: черновик на согласование
Дата: 2026-12-23

Проверено через веб 2026-12-23. Принцип: минимум зависимостей; где хватает стандартной библиотеки Go — берём stdlib. Большие бинарники и нативные библиотеки в репозиторий не коммитятся (кроме модели Silero VAD ~2,2 МБ с фиксированной версией/checksum).

| Модуль | Версия | Назначение | Статус | Источник |
|---|---|---|---|---|
| Go | `go.mod` пинит `1.27.5`; минимум для Wails v3 — `1.26`, рекомендация — 1.26.10 / 1.27.3+ | Язык/тулчейн; требование Wails v3 | selected | <https://wails.io/blog/wails-v3-released/> |
| `github.com/wailsapp/wails/v3` | `v3.1.0` (2026-11-01) | Desktop (Wails v3) + server build без окна (`-tags server`), bindings | selected | <https://wails.io/blog/wails-v3-1-released/>, <https://wails.io/guides/server-build/> |
| `github.com/yalue/onnxruntime_go` | `v1.38.0` | Go-обвязка ONNX Runtime (cgo, динамическая загрузка shared library); Silero VAD | selected | <https://github.com/yalue/onnxruntime_go> |
| ONNX Runtime | `1.31.x` (например, 1.31.0/1.31.1) shared libraries | C API, совместимый с `onnxruntime_go` v1.38.0 (его заголовки — 1.31.0) | selected (внешний бинарник, не коммитить) | <https://github.com/microsoft/onnxruntime/releases>, README onnxruntime_go |
| Silero VAD | тег `v6.3` (2026-11-23), `src/silero_vad/data/silero_vad.onnx` (~2,2 МБ), лицензия MIT | Модель VAD; вход 16 кГц, кадр 512 + контекст 64 | selected (модель в `assets/models/`) | <https://github.com/snakers4/silero-vad> |
| `github.com/gen2brain/malgo` | `v0.11.28` | Захват/воспроизведение звука (биндинг miniaudio, cgo; WASAPI/CoreAudio/ALSA/PulseAudio; на Windows/macOS без внешних lib, на Linux `-ldl`) | selected | <https://github.com/gen2brain/malgo> |
| `github.com/bwmarrin/discordgo` | `v0.29.0` (2025-05-24) | Discord API (текст MVP); voice — под вопросом (нет DAVE) | selected (text only) | <https://github.com/bwmarrin/discordgo/releases/tag/v0.29.0> |
| `github.com/stretchr/testify` | `v1.12.1` (2026-08-19) | Утверждения (`require`/`assert`), табличные тесты | selected | <https://github.com/stretchr/testify/releases/tag/v1.12.1> |
| `github.com/testcontainers/testcontainers-go` | `v0.45.0` (2026-11-05) | Интеграционные тесты с контейнерами (Docker), в т.ч. будущие БД/OpenCode/моки | selected (build tag `integration`) | <https://github.com/testcontainers/testcontainers-go/releases/tag/v0.45.0> |
| `github.com/google/uuid` | `v1.6.0` | ID (UUIDv7) для доменных VO | selected | <https://github.com/google/uuid/releases/tag/v1.6.0> |
| `github.com/golangci/golangci-lint` (CLI) | `v2.16.0` (2026-12-09) | Линтер (конфиг `.golangci.yml`) | selected (dev tool) | <https://github.com/golangci/golangci-lint/releases/tag/v2.16.0> |

## stdlib вместо библиотек

| Задача | Решение | Почему |
|---|---|---|
| HTTP-клиент/сервер, SSE-парсинг OpenCode | `net/http` + `bufio`/`encoding/json` | OpenAI-compatible и OpenCode — обычный HTTP/SSE; SDK не нужен |
| Конфигурация | `encoding/json` + `os.Getenv` (env-оверрайды) | Один JSON-файл и переменные окружения; кандидат на будущее — `github.com/knadh/koanf/v2` v2.4.1 (2026-10-18), только если появится много слоёв/форматов |
| Логирование | `log/slog` | Структурные логи в stdlib |
| WAV-кодирование для STT (multipart) | `encoding/binary` (свой минимальный RIFF/WAV writer в адаптере) или готовый writer в `internal/audio` | Небольшой объём кода, нет лишней зависимости |
| Ресемплинг/нарезка аудио | свой пакет `internal/audio` (чистый Go) | Частоты 48→16 кГц для речи; избегаем cgo-зависимости libsamplerate |
| AES/шифрование секретов | MVP: env; будущее — OS keyring (библиотека не выбрана) | Не тащим keyring до решения по секретам |

## Кандидаты и альтернативы (не выбраны)

| Модуль/подход | Оценка | Почему не selected сейчас |
|---|---|---|
| `github.com/gordonklaus/portaudio` | cgo + системная библиотека PortAudio | malgo не требует внешних библиотек на Windows/macOS и покрывает capture+playback |
| `github.com/hajimehoshi/oto` | чистый Go/без capture (только воспроизведение) | Нет захвата микрофона; нужен второй стек для input |
| `streamer45/silero-vad-go` v0.2.1 | обёртка Silero VAD | Не нужна: прямой адаптер через `onnxruntime_go` проще контролировать по контракту и версии модели |
| OpenAI Go SDK | — | Достаточно `net/http`: только Chat Completions/transcriptions/speech |
| `github.com/knadh/koanf/v2` | v2.4.1 | Пока хватает stdlib; кандидат при росте конфигурации |
| `github.com/gorilla/websocket` | v1.5.3 | Прямо не нужен: SSE — stdlib, Discord — внутри discordgo (там зафиксирован старый v1.4.2 в его go.mod; MVS может поднять) |
| disgo + GoDave | другая Discord-библиотека с DAVE | Рассматривать только если понадобится голос Discord (см. [discord.md](../integrations/discord.md)) |

## Платформенные и cgo-последствия

- **Wails v3.1.0**: CGO по умолчанию; `WAILS_PUREGO=1` (CGO-free) — экспериментальный backend для macOS/Linux и не покрывает ONNX/аудио, поэтому не опорный. Desktop на Windows требует C-компилятор (MinGW) для cgo-пакетов; Linux — GTK4/WebKitGTK и libdl; macOS — CoreAudio (через malgo).
- **ONNX Runtime**: `onnxruntime_go` требует cgo и загрузки shared library (`onnxruntime.dll` / `libonnxruntime.so.1.31.x` / `libonnxruntime.dylib`) по пути, задаваемому `ort.SetSharedLibraryPath`; версия должна соответствовать 1.31.x. Бинарники не коммитятся; упаковка/скачивание — в сборке/установщике (исключения — в `.gitignore`).
- **malgo**: cgo, но без внешних библиотек на Windows/macOS; на Linux линкуется `-ldl`. В server-сборке без cgo адаптеры VAD/аудио исключаются build-тегом `cgo`.
- **Discord voice (later)**: Opus (libopus) и, вероятно, ffmpeg; DAVE обязателен — см. [discord.md](../integrations/discord.md).
- **Секреты**: в MVP только env (`SecretResolver`); keyring-библиотека будет выбрана отдельно (открытый вопрос).

## Проверка версий перед реализацией

Версии выше зафиксированы на 2026-12-23 и проверены по GitHub Releases/README. Перед стартом разработки и при обновлении зависимостей перепроверить: Wails v3 (патчи/Go toolchain), `onnxruntime_go` ↔ ONNX Runtime (совпадение C API заголовков), Silero VAD (тег/размер/checksum модели), discordgo (особенно в части voice/DAVE), testcontainers-go. Факты, помеченные в других документах как «требует проверки», приведены в [open-questions.md](../open-questions.md).
