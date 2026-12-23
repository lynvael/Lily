# Зрение: экран и веб-камера как «глаза» основной LLM

Статус: future / backlog (не MVP, код и зависимости не выбраны)
Дата: 2026-12-23

## Статус и цель

Фича зафиксирована на будущее: в MVP её нет, реализация и выбор зависимостей не начинаются. Цель — дать
текстовой основной модели (text-to-text) понимание экрана и веб-камеры: отдельная vision-language модель
(VLLM) получает кадр и возвращает текст для контекста основной LLM. VLLM нужен только text-only модели; если
основная модель сама vision-capable, внешний «зритель» не нужен (future-настройка, вне этой фичи).
Целевые ОС: Windows desktop → Linux desktop; захват только в desktop-режиме (server/headless источники не
регистрирует и возвращает «недоступно»). См. [overview.md](../architecture/overview.md); решение по VLLM — [product-decisions.md](../product-decisions.md) (п. 1).

## Границы

- В scope (future): разовый снимок монитора или веб-камеры по явному действию; периодический режим с видимым
  индикатором; сжатие кадра; OpenAI-совместимый vision-endpoint; описание в `conversation/app`; настройки
  устройств, лимитов и согласия.
- Вне scope: видео/поток кадров, запись, скрытый захват, хранение кадров, биометрия, маскирование окон (future),
  wake-word/голосовые триггеры (future), нативная мультимодальность основной модели, Linux-захват.

## Пользовательские сценарии

| Сценарий | Поведение |
|---|---|
| «Что на экране?» | Явный триггер (кнопка/горячая клавиша; голосовая команда — future) → индикатор → снимок активного/выбранного монитора → описание → вопрос в диалог с контекстом |
| Веб-камера | Пользователь выбирает камеру, видит индикатор/превью; снимок уходит в vision-модель, видео не пишется |
| Периодические снимки | Только при явном включении: заданные интервал и лимит кадров, постоянный видимый индикатор, выключение одной кнопкой |
| Настройки | Источник и устройство (монитор/камера), период, размер кадра, согласие, локальный/удалённый VLLM-endpoint, глобальный выключатель |

Без явного действия/согласия захват не выполняется; индикатор обязателен и не скрывается настройками; захват можно отменить до отправки и увидеть описание до передачи в диалог.

## Архитектура

Новый supporting-контекст `vision` (`internal/vision`: `domain`, `app`, `ports`): фича не ядро продукта и не
должна попадать в `conversation/domain`/`voice`; `vision` не импортирует `conversation`/`settings`, зависит только
от `engines` (ID/типы) и stdlib. Порты объявляет потребитель (`vision/app`) — `internal/vision/ports`; адаптеры —
`adapters/vision/*`. Правила — [contexts.md](../architecture/contexts.md).

```go
type SnapshotRequest struct{ DeviceID string; MaxWidth, MaxHeight int } // DeviceID "" = по умолчанию; 0 = из настроек
type ScreenSource interface { Snapshot(ctx context.Context, req SnapshotRequest) (domain.ImageFrame, error) }
type WebcamSource interface { Snapshot(ctx context.Context, req SnapshotRequest) (domain.ImageFrame, error) }
// Одиночный запрос без стриминга; промпт описания задаётся профилем.
type VisionDescriber interface {
    Describe(ctx context.Context, frame domain.ImageFrame) (domain.Description, error)
    Close() error
}
type VisionDescriberFactory interface { Build(ctx context.Context, profileID engines.ProfileID) (VisionDescriber, error) }
// Реализуется адаптером над settings/app в composition root.
type ActiveVisionProfile interface { ActiveVisionProfileID(ctx context.Context) (engines.ProfileID, error) }
```

`vision/domain`: `ImageSource` (`screen`/`webcam`), `ImageFrame{Bytes, MIME, Width, Height, CapturedAt, Source}`
(валидация: непустые bytes/MIME, размеры > 0, известный source), `Description{Text string}` (непустой после trim) и
sentinel-ошибки. Через порты ходит только сжатый кадр (JPEG/WebP), не сырой RGBA. `vision/app.Service` по триггеру
и согласию выбирает источник, получает кадр, берёт `ProfileID` через `ActiveVisionProfile`, собирает
`VisionDescriber` фабрикой, вызывает `Describe`, закрывает движок, возвращает `Description`; кадр не сохраняется.

**Движок.** В `engines` добавляется `EngineType("vision")` и реестр `*engines.Registry[vision/ports.VisionDescriber]`
(явная регистрация в `registerEngines`). Адаптер `adapters/vision/openai`, `EngineID("openai")`, `Type: "vision"`,
профиль `EngineProfile` с `endpoint` (локальный VLLM или OpenAI-совместимый сервер), `model`, `secret_ref`, `params`
(промпт, лимиты, таймаут). Запрос — `POST {endpoint}/chat/completions` с частью
`{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,..."}}`. `ChatModel` не перегружаем (он текстовый,
стриминговый, завязан на `conversation`); vision — отдельный одиночный порт. Для vision-capable основной модели
адаптер не используется (future-настройка «выключено/нативно»); реестр — [engines.md](../architecture/engines.md).

**Передача в основную LLM.** UI-bound сервис по триггеру вызывает `vision/app.CaptureAndDescribe`, затем
`conversation/app.SendMessage` с эфемерным контекстом (future-расширение):

```go
// conversation/app
type ContextNote struct{ Source, Text string } // Source: "vision:screen" | "vision:webcam"
// SendMessageCommand{ConversationID, Text, Context []ContextNote}
```

`conversation/app` добавляет `Context` в `ChatRequest` текущего turn как system-блок (рядом с системным промптом); в `Conversation` и историю заметки не пишутся; голосовой триггер future использует ту же связку через app API.

## Поток данных

1. Триггер → `vision/app`: проверка согласия/режима, лимитов частоты и размера; выбор устройства.
2. `ScreenSource`/`WebcamSource.Snapshot` → downscale (ориентир ≤1280–1568 px по большей стороне) → encode JPEG
   (stdlib `image/jpeg`; WebP — после проверки) с лимитом байт.
3. `VisionDescriber.Describe`: `POST /chat/completions` на выбранный профиль; таймаут, отмена по `ctx`, ограниченные
   повторы для транзиентных ошибок (без 4xx/отмены); кадр уходит только на этот endpoint.
4. Валидация `Description` (не пустой, обрезка до лимита контекста) → возврат в `vision/app`.
5. UI передаёт вопрос и `Description` в `conversation/app.SendMessage` → system-контекст в `ChatRequest` основной модели → `ReplyStream` → ответ.

## Конфиденциальность и безопасность

- Только явное согласие и триггер; индикатор захвата виден всегда, включая periodic; фонового захвата без индикатора нет. Глобальный выключатель, отмена до отправки, превью кадра/описания, где возможно.
- Локальный VLLM (loopback) — по умолчанию. Удалённый endpoint — только после явной настройки и предупреждения;
  удалённый URL только HTTPS (кроме loopback). Кадры не отправляются основной LLM отдельно.
- Кадры не пишутся на диск (в памяти до ответа, затем освобождаются), временные файлы запрещены по умолчанию.
  Логи — только метаданные (источник, размеры, байты, длительность, статус), без байтов/base64/текста описания.
  Секреты — только через `secret_ref`/`SecretResolver`.
- Лимиты: частота, размер и байты кадра, таймаут, не более одного кадра в работе; отмена контекста освобождает ресурсы.
- Маскирование/исключение окон (пароли, банки), пауза при блокировке экрана, размытие — future; сейчас снижение
  риска — осознанный запуск, превью/подтверждение и запрет хранения.
- Захват только в desktop-сборке; server/headless источники не регистрирует (удалённого захвата нет).

## Ошибки и деградация

- Sentinel-ошибки: `ErrNoActiveVisionProfile`, `ErrCaptureUnavailable`/`ErrPermissionDenied`, `ErrFrameTooLarge`,
  `ErrUnsupportedFormat`, `ErrVisionUnavailable`, `ErrVisionTimeout`, `ErrRateLimited`, `ErrInvalidResponse`; адаптер
  мапит HTTP-статусы/сеть в ошибки порта (`ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`,
  `ErrInvalidRequest` — как в [ports.md](../architecture/ports.md)).
- VLLM недоступен/таймаут/невалидный ответ → понятная ошибка; выдуманное описание в основную LLM **не** уходит.
  Можно повторить или спросить без зрения («не вижу экран, отвечу по тексту»); в periodic — пропуск цикла и backoff,
  индикатор «зрение недоступно», без накопления очереди.
- Отмена/закрытие окна → отмена `ctx` и `VisionDescriber.Close`; отказ захвата (нет прав камеры, защищённый
  контент/чёрный кадр) не роняет приложение и не ретраится бесконечно.

## Тестируемость

- `vision/app` — табличные тесты с fake `ScreenSource`/`WebcamSource`, fake `VisionDescriber`, fake `ActiveVisionProfile`:
  лимиты, отмена, закрытие движка, ошибки, отсутствие вызова describer без согласия/триггера.
- `adapters/vision/openai` — контрактные тесты на `httptest.NewServer`: JSON (data URL, MIME, base64), auth, ответ,
  401/429/5xx/timeout, отмена, `Close`; сеть и реальный VLLM не нужны.
- Downscale/encode/лимиты — чистые табличные тесты с golden-фикстурами JPEG в `testdata/`; реальный экран/камера в CI
  не используются (ручной smoke, в CI — фейковые источники).

## Технологии: проверить при старте реализации

- Windows screen capture: DXGI Desktop Duplication / Windows.Graphics.Capture / GDI BitBlt (syscall или библиотека);
  multi-monitor, DPI scaling, HDR, DRM/защищённые окна. Linux later: PipeWire/portal/Wayland + V4L2.
- Веб-камера: Media Foundation/DirectShow или библиотека; разрешения Windows, выбор устройства, отзыв доступа.
- Кодирование: `image/jpeg` stdlib (WebP — отдельная зависимость, не выбирать без нужды); `internal/vision/frame`
  (чистый Go) для downscale/encode и тестов.
- VLLM endpoint: OpenAI-совместимый `/v1/chat/completions` с `image_url` (data URL), base64, лимиты контекста/выхода,
  задержка; уточнить формат VLLM у владельца. См. [engines.md](../architecture/engines.md).
- CGO/сборка: захват — desktop-only, build tags; не ломать `-tags server`; зависимости и версии — только после
  прототипа и отдельного решения; в [libraries.md](../standards/libraries.md) пока ничего не добавляем.

## MVP vs future

В MVP фичи нет: ни захвата, ни портов `vision`, ни vision-профиля, ни изменения `SendMessage`. Всё выше — backlog; старт требует отдельного решения владельца и проверки технологий.
