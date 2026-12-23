# Тестирование

Статус: черновик на согласование
Дата: 2026-12-23

Инструменты: стандартный `testing`, табличные тесты, `github.com/stretchr/testify` (`require` для обязательных проверок, `assert` — для дополнительных), `net/http/httptest` для HTTP-адаптеров, `testcontainers-go` v0.45.0 (Docker) для интеграционных тестов. Версии — [libraries.md](libraries.md).

## Пирамида

| Уровень | Что тестируем | Где | Зависимости |
|---|---|---|---|
| Unit: domain | Инварианты и переходы `Conversation`, `VoiceSession`, `Settings`, `ChannelBinding`; VO и ошибки | `*/domain/*_test.go` | Нет; только stdlib/testify |
| Unit: app | Use cases, `ReplyStream`, сегментатор VAD, `SentenceSplitter`, ресемплер | `*/app`, `internal/audio` | Фейковые порты, in-memory репозитории |
| Adapter contract | Маппинг запросов/ответов, стриминг, ошибки провайдеров, capabilities | `adapters/<kind>/<engine>/*_test.go` | `httptest.Server`, фикстуры; без сети |
| Integration | Реальные внешние зависимости в контейнерах/процессах | `*_integration_test.go`, build tag `integration` | Docker (testcontainers-go), ONNX Runtime (если установлен), опционально OpenCode |
| Manual / smoke | Реальный микрофон/динамики, Discord-бот, живой OpenCode | вручную | Вне CI |

Правило: бизнес-логика (domain/app) не зависит от cgo, сети, Docker и Wails — все внешние зависимости подменяются через порты. Тесты адаптеров проверяют контракт порта, а не реализацию провайдера.

## Табличные тесты и testify

- Каждый behavior-тест — таблица кейсов (`name`, вход, ожидание/ошибка) + `t.Run(tc.name, ...)`; `t.Parallel()` там, где нет общего состояния.
- Ошибки проверяем через `require.ErrorIs(t, err, ErrX)`; сообщения — только если они часть контракта.
- Домен: тесты на невалидные переходы и граничные значения `GenerationParams` (temperature 0/2/-0.1, top-p, max tokens, stop > 4), на одну активную генерацию, на идемпотентность/запрет повторных переходов.
- Детерминированное время: `time.Time` передаётся аргументом в методы домена; в тестах — фиксированные значения, без `time.Now()` внутри домена.
- `-race` обязателен для app-сервисов и адаптеров с горутинами (voice pipeline, SSE).

Пример стиля:

```go
func TestGenerationParamsValidate(t *testing.T) {
    tests := []struct {
        name    string
        params  domain.GenerationParams
        wantErr error
    }{
        {name: "defaults", params: domain.DefaultGenerationParams(), wantErr: nil},
        {name: "temperature too high", params: domain.GenerationParams{Temperature: 3, TopP: 1, MaxTokens: 1}, wantErr: domain.ErrInvalidGenerationParams},
    }
    for _, tc := range tests {
        t.Run(tc.name, func(t *testing.T) {
            err := tc.params.Validate()
            if tc.wantErr != nil {
                require.ErrorIs(t, err, tc.wantErr)
                return
            }
            require.NoError(t, err)
        })
    }
}
```

## Фейки и httptest

- Фейки портов — вручную написанные структуры в `_test.go` (или `internal/<context>/testutil`), без генерации моков; для `ChatModel`/`Transcriber`/`Synthesizer`/`VoiceActivityDetector`/`AudioInput`/`AudioOutput` — с управляемыми каналами и ошибками.
- `ChatStream`-фейк выдаёт заданные чанки/ошибку/`io.EOF` и проверяет отмену контекста и вызов `Close`.
- Аудио-конвейер тестируется с fake VAD (заданная последовательность вероятностей), fake input/output (WAV/буферы) и детерминированными часами; реальные микрофон/динамики не используются.
- HTTP-адаптеры (OpenAI-compatible LLM/STT/TTS, OpenCode): `httptest.NewServer`; проверяем метод/путь/заголовки (включая auth), тело запроса, разбор SSE (включая разбиение чанков посреди строки/события), ретраи/ошибки статусов (401/429/5xx), отмену контекста, закрытие тела. Фикстуры SSE/REST — в `testdata/`; для OpenCode снять golden-ответы с тестового сервера.
- Секреты в тестах — фиктивные строки; тесты не должны логировать auth-заголовки.

## Контрактные тесты адаптеров

- Для каждого движка STT/TTS/LLM — один набор тестов на порт: пустой/валидный запрос, ошибки провайдера → sentinel-ошибки порта, отмена, закрытие, стриминг (`Recv` до `io.EOF`, ошибка посреди стрима), отсутствие утечек горутин.
- `Descriptor()`/capabilities: проверяем, что заявленный `EngineID`/`Type` не пустые, значения capabilities соответствуют поведению адаптера (например, `Streaming=true` действительно отдаёт >1 чанк при стриме).
- Для VAD-адаптера Silero: golden-тест на WAV-фикстурах (тишина/речь) с порогом по вероятности; если ONNX Runtime библиотека недоступна — `t.Skip("onnxruntime shared library not found")`; детерминированность на CPU.
- Адаптер OpenCode: фикстуры REST/SSE + проверка переподключения и resync-логики; реальный сервер — только в integration/manual.

## testcontainers-go

Когда использовать: только если зависимость нельзя осмысленно проверить фейком/httptest — например, будущая БД (PostgreSQL), реальный OpenCode-сервер (если есть воспроизводимый образ — **требует проверки**) или контейнеризованный мок провайдера для сквозного SSE.

Правила:
- Интеграционные тесты — отдельные файлы с `//go:build integration`; в обычном `go test ./...` не запускаются.
- Требуют Docker; если Docker недоступен — тест должен явно падать с понятным сообщением (в CI Docker есть), локально допускается `testing.Short()`/пропуск по флагу.
- Контейнеры поднимаются в `TestMain` или в тесте, очищаются через `testcontainers.CleanupContainer(t, c)` (или `defer Terminate`), образы фиксируются тегами (не `latest`).
- Никаких секретов/токенов реальных сервисов в интеграционных тестах; только локальные/тестовые креды.
- Тесты должны быть параллелизуемы или явно изолированы (уникальные имена/порты).

## Что не тестируем реальным железом в CI

- Реальный микрофон и динамики, malgo-устройства, задержки звука — только ручной smoke на desktop; в CI — фейковые порты и WAV-фикстуры.
- Реальный Discord gateway и токены — только ручной smoke с тестовым ботом; в CI — фейковый gateway/транспорт.
- Реальные внешние API OpenAI/OpenCode — только ручная проверка/записанные фикстуры; ключи в CI не используются.
- UI (Wails-окно) — в CI проверяется сборка (`wails3 build`/`go build`) и, при наличии, тесты чистых функций фронтенда; e2e-браузерных тестов в MVP нет.
- Кросс-платформенные cgo-сборки — отдельные job'ы CI (Windows MinGW, Linux GTK4/WebKitGTK); тесты ONNX/audio на платформе, где библиотека присутствует, иначе skip.

## Команды

```bash
go test ./...                          # unit + adapter contract (без cgo-зависимых тестов при отсутствии lib)
go test -race ./...                    # обязательный прогон для конкурентного кода
go test -short ./...                   # быстрый локальный прогон
go test -tags integration ./...        # интеграционные (Docker/testcontainers)
go test -tags integration -run TestOpenCode -v ./adapters/integrations/opencode/...
go test ./internal/voice/... -run TestSegmenter -v
go build -tags server ./cmd/lily       # серверная сборка (без GUI)
golangci-lint run                      # конфиг .golangci.yml
```

CI-пайплайн (`.github/workflows/ci.yml`) в идеале: `go test -race ./...`, сборка desktop/server, линтер, интеграционные тесты — отдельной job с Docker. Конкретные шаги CI в этом документе не фиксируются.
