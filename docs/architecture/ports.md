# Порты и контракты

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Принцип: интерфейс объявляет **потребитель** (в своём пакете портов), адаптер реализует его и импортирует порт. Все операции с I/O принимают `context.Context`; отмена контекста должна прерывать ожидание/стрим и возвращать `ctx.Err()` (или ошибку, оборачивающую его). Сигнатуры ниже — эталон для реализации. Доменные типы и инварианты — в [domain-model.md](domain-model.md), реестр движков — в [engines.md](engines.md).

## `conversation/ports` — LLM

```go
package ports

import (
    "context"
    "errors"
    "io"
    "time"

    "github.com/lynvael/Lily/internal/conversation/domain"
    "github.com/lynvael/Lily/internal/engines"
)

type ChatMessage struct {
    Role    domain.Role
    Content string
}

type ChatRequest struct {
    SystemPrompt string
    Messages     []ChatMessage // история диалога без system
    Params       domain.GenerationParams
}

type FinishReason string

const (
    FinishStop          FinishReason = "stop"
    FinishLength        FinishReason = "length"
    FinishToolCalls     FinishReason = "tool_calls"
    FinishContentFilter FinishReason = "content_filter"
    FinishError         FinishReason = "error"
)

type TokenUsage struct {
    PromptTokens     int
    CompletionTokens int
    TotalTokens      int
}

type ChatChunk struct {
    TextDelta    string       // может быть пустым
    FinishReason FinishReason // заполнен только в завершающем чанке
    Usage        *TokenUsage  // если провайдер вернул usage
}

// ChatStream отдаёт чанки по мере поступления. По нормальному завершению
// Recv возвращает io.EOF; после ошибки/отмены — соответствующую ошибку.
type ChatStream interface {
    Recv() (ChatChunk, error)
    Close() error
}

type ChatModel interface {
    // Stream открывает поток генерации. Реализация может отдавать один
    // чанк с полным текстом, если провайдер не поддерживает стриминг.
    Stream(ctx context.Context, req ChatRequest) (ChatStream, error)
    // Close освобождает ресурсы движка (пул соединений, локальные буферы).
    Close() error
}

// ChatModelFactory собирает движок под профиль LLM. Владелец экземпляра —
// вызывающий turn: он закрывает движок после завершения/отмены стрима.
type ChatModelFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (ChatModel, error)
}
```

Ошибки порта (sentinel, `errors.Is`): `ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`, `ErrContextLengthExceeded`, `ErrInvalidRequest`, `ErrUnsupportedCapability`. Адаптер обязан мапить HTTP-статусы/ошибки провайдера в эти значения.

## `conversation/ports` — профиль и хранилище

```go
type ProfileProvider interface {
    ActiveModelProfile(ctx context.Context) (domain.ModelProfile, error)
}

type ConversationSummary struct {
    ID        domain.ConversationID
    Title     string
    UpdatedAt time.Time
}

type ConversationRepository interface {
    Get(ctx context.Context, id domain.ConversationID) (*domain.Conversation, error)
    Save(ctx context.Context, c *domain.Conversation) error
    Delete(ctx context.Context, id domain.ConversationID) error
    List(ctx context.Context) ([]ConversationSummary, error)
}

var ErrNotFound = errors.New("not found")
```

`ProfileProvider` реализуется адаптером над `settings/app`; `ConversationRepository` — `adapters/persistence/sqlite` (SQLite + миграции goose, схема и индексы — [persistence.md](persistence.md)), альтернативы на будущее не вводятся. Сохранение — после каждого изменения агрегата в application-сервисе. `List` возвращает сводки, отсортированные по `UpdatedAt` (детали SQL — в persistence.md).

## `voice/ports` — STT, TTS, VAD, аудио

### STT

```go
package ports

import (
    "context"
    "errors"
    "time"

    "github.com/lynvael/Lily/internal/engines"
)

// AudioSegment — входной DTO STT-порта: PCM-буфер без привязки к сессии.
// Доменный VO SpeechSegment (voice/domain) дополнительно хранит StartedAt
// и создаётся в voice/app из AudioSegment и таймлайна сессии.
type AudioSegment struct {
    Samples    []float32 // PCM float32 mono [-1,1], 16 кГц
    SampleRate int       // 16000
}

func (s AudioSegment) Duration() time.Duration

type TranscribeRequest struct {
    Audio    AudioSegment
    Language string // подсказка BCP-47; "" = авто
    Prompt   string // опциональная подсказка словаря; "" = нет
}

type Transcript struct {
    Text     string
    Language string // BCP-47 или ""
}

type Transcriber interface {
    Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error)
    Close() error
}

type TranscriberFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (Transcriber, error)
}
```

`ports.Transcript` и `ports.AudioSegment` — DTO портов, а `domain.Transcript` и `domain.SpeechSegment` — VO агрегата; смешивать их нельзя. Единственное место маппинга — `voice/app`: `ports.AudioSegment` → `domain.SpeechSegment` (добавляет `StartedAt` из таймлайна сессии), `ports.Transcript` → `domain.Transcript` (валидация VO), обратные преобразования не требуются.

MVP: один запрос на сегмент после VAD. Стриминговый STT (частичные гипотезы) — future: добавить отдельный интерфейс `StreamingTranscriber` с `OpenStream(ctx) (TranscriptStream, error)`, не меняя `Transcriber`.

### TTS

```go
type SynthesizeRequest struct {
    Text     string
    Voice    string  // "" = голос по умолчанию из профиля
    Language string  // BCP-47; "" = авто/не задано
    Speed    float64 // 0 = по умолчанию; >0 — множитель (1.0 = обычная)
}

type AudioClip struct {
    Samples    []float32 // PCM float32 mono [-1,1]
    SampleRate int       // фактическая частота движка
    Channels   int       // всегда 1 в MVP
}

type Synthesizer interface {
    Synthesize(ctx context.Context, req SynthesizeRequest) (AudioClip, error)
    Close() error
}

type SynthesizerFactory interface {
    Build(ctx context.Context, profileID engines.ProfileID) (Synthesizer, error)
}
```

Адаптер обязан вернуть распакованный PCM (запрашивать у провайдера PCM/WAV, а не mp3); приведение частоты к устройству воспроизведения делает аудио-конвейер. Нулевые поля запроса означают «взять дефолт из конфигурации профиля» (engine-specific параметры — в `Profile.Params`); для `omnivoice` это `instructions`/`language`/`response_format` и др. (см. [engines.md](engines.md)). Один синтез — один `AudioClip`; ограничение размера и очередь фраз — в `voice/app`. Стриминговый TTS — future: отдельный интерфейс `StreamingSynthesizer` с `AudioClipStream` (`Recv() (AudioChunk, error)` / `Close() error`).

### Активные профили STT/TTS

```go
var ErrNoActiveProfile = errors.New("voice: no active audio profile")

// ActiveAudioProfiles объявлен потребителем (voice); реализуется адаптером
// над settings/app в composition root — voice не импортирует settings.
type ActiveAudioProfiles interface {
    ActiveSTTProfile(ctx context.Context) (engines.ProfileID, error)
    ActiveTTSProfile(ctx context.Context) (engines.ProfileID, error)
}
```

Семантика: пустой `ProfileID` = движок не выбран → реализация возвращает `ErrNoActiveProfile` (не пустую строку с `nil`). Перед речевым turn'ом `voice/app` получает активные `ProfileID` через `ActiveAudioProfiles`, затем вызывает `TranscriberFactory.Build(ctx, profileID)` / `SynthesizerFactory.Build(ctx, profileID)`; фабрики собирают движок строго по переданному `ProfileID`. Смена профиля в настройках применяется к следующему turn; при `ErrNoActiveProfile` turn завершается ошибкой, а сессия возвращается в `listening`.

### VAD

```go
type VoiceActivityDetector interface {
    // FrameSize — число сэмплов в одном кадре при 16 кГц (Silero: 512).
    FrameSize() int
    // ProcessFrame возвращает вероятность речи [0,1] для очередного кадра.
    // Кадры подаются последовательно; внутреннее состояние (контекст/state) ведёт адаптер.
    ProcessFrame(ctx context.Context, frame []float32) (speechProb float64, err error)
    Reset() error
    Close() error
}
```

Порт намеренно отдаёт вероятность, а не решение «начало/конец речи»: пороги, минимальная длительность и склейка сегментов — правило домена/приложения, поэтому тестируются без ONNX. Детали Silero — [audio-pipeline.md](audio-pipeline.md).

### Аудио I/O

```go
type CaptureRequest struct {
    SampleRate int // желаемая частота (например, нативная устройства); 0 = 16000
    Channels   int // желаемое число каналов; 1 = моно
}

type CaptureInfo struct {
    SampleRate int
    Channels   int
}

type AudioFrame struct {
    Samples    []float32 // interleaved при Channels > 1
    SampleRate int
    Channels   int
}

type CaptureStream interface {
    Info() CaptureInfo // фактическая конфигурация устройства
    // Read блокируется до очередного кадра; закрытие Close разблокирует Read.
    Read(ctx context.Context) (AudioFrame, error)
    Close() error
}

type AudioInput interface {
    OpenCapture(ctx context.Context, req CaptureRequest) (CaptureStream, error)
}

type PlaybackRequest struct {
    SampleRate int
    Channels   int
}

type PlaybackStream interface {
    // Write блокируется при переполнении буфера (backpressure), пока проигрывается очередь.
    Write(ctx context.Context, samples []float32) error
    // SetVolume задаёт громкость [0,1]; применяется к последующим и уже буферизованным сэмплам
    // по усмотрению адаптера. Регулировка громкости — MVP голосового UX.
    SetVolume(volume float64) error
    // Drain ждёт окончания воспроизведения записанного буфера.
    Drain(ctx context.Context) error
    Close() error
}

type AudioOutput interface {
    OpenPlayback(ctx context.Context, req PlaybackRequest) (PlaybackStream, error)
}
```

Конвейер сам приводит частоту/каналы: захват отдаёт нативную частоту, ресемплинг в 16 кГц моно — в `internal/audio`; перед воспроизведением PCM приводится к `PlaybackRequest`. `voice/app.Service` даёт UI управление голосовым UX: включение/выключение микрофона (`Start`/`Stop` → `VoiceSession.Start`/`Stop`), громкость (`SetVolume`), а также поток состояний `VoiceSession` (детали — [audio-pipeline.md](audio-pipeline.md)). Задел на future: barge-in — отдельный контекст захвата во время `speaking` и метод `Interrupted`; wake-word — отдельный триггер поверх `AudioInput`; стриминговые `StreamingTranscriber`/`StreamingSynthesizer` — отдельные интерфейсы, не меняющие текущие порты.

## `settings/ports` — хранилище настроек

```go
package ports

import (
    "context"
    "errors"

    "github.com/lynvael/Lily/internal/settings/domain"
)

type SettingsStore interface {
    Load(ctx context.Context) (domain.Settings, error)
    Save(ctx context.Context, s domain.Settings) error
}

var ErrSettingsNotFound = errors.New("settings not found") // Load возвращает значения по умолчанию адаптером/приложением
```

MVP-адаптер — `adapters/settings/file` (JSON в конфиг-директории, атомарная запись). Профили движков (`engines.Profile`) загружаются `platform/config` (koanf: JSON + `.env`/env) и передаются в `settings/app`/composition root.

## `integrations/ports` — привязки каналов

```go
package ports

import (
    "context"

    "github.com/lynvael/Lily/internal/integrations/domain"
)

type ChannelBindingRepository interface {
    GetByRef(ctx context.Context, channel domain.ChannelKind, externalRef string) (*domain.ChannelBinding, error)
    Save(ctx context.Context, b *domain.ChannelBinding) error
    Delete(ctx context.Context, id domain.BindingID) error
    ListByChannel(ctx context.Context, channel domain.ChannelKind) ([]domain.ChannelBinding, error)
}

var (
    ErrBindingNotFound = errors.New("binding not found")
    ErrBindingExists   = errors.New("channel binding already exists")
)
```

Реализация — `adapters/persistence/sqlite` (та же БД, что и диалоги; уникальность `(channel, external_ref)` — [persistence.md](persistence.md)); выполнение SQL и порядок `ListByChannel` — там же. Исходящий транспорт канала (Discord, OpenCode) объявляется в `integrations/ports` по необходимости (например, `ChannelResponder`) и реализуется адаптером интеграции.

## Платформенные порты

```go
package secrets

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}
```

`ref` — имя секрета (например, имя переменной окружения). В MVP — реализация из переменных окружения и `.env`-файла (gitignored; в репозитории только `.env.example`), загрузка через koanf parsers/dotenv + providers/env: `SecretResolver` читает `.env` и env, приоритет — у переменных окружения. Future: OS keyring (одна строка в контексте — тот же интерфейс, другой адаптер). Значения секретов не логируются и не попадают в профили на диске. Интерфейс структурно совпадает с `engines.SecretResolver` (объявлен потребителем в [engines.md](engines.md)); адаптер `platform/secrets` удовлетворяет обоим.

## Межконтекстные контракты (app API)

Потребители (voice, integrations, UI) вызывают публичный API `conversation/app`; domain и репозитории наружу не выставляются.

```go
package app

type ReplyEventKind string

const (
    ReplyStarted ReplyEventKind = "started"
    ReplyDelta   ReplyEventKind = "delta"
    ReplyDone    ReplyEventKind = "done"
    ReplyFailed  ReplyEventKind = "failed"
    ReplyCancelled ReplyEventKind = "cancelled"
)

type ReplyEvent struct {
    Kind      ReplyEventKind
    MessageID domain.MessageID
    Delta     string
    Text      string // заполнено в ReplyDone
    Err       error  // заполнено в ReplyFailed
}

type ReplyStream interface {
    Recv() (ReplyEvent, error) // io.EOF после терминального события
    Close() error              // отменяет генерацию
}

type SendMessageCommand struct {
    ConversationID domain.ConversationID
    Text           string
}

type Service struct { /* ... */ }

func NewService(store ports.ConversationRepository, chat ports.ChatModelFactory, profiles ports.ProfileProvider, opts ...Option) *Service
func (s *Service) CreateConversation(ctx context.Context, title string) (domain.Conversation, error)
func (s *Service) SendMessage(ctx context.Context, cmd SendMessageCommand) (ReplyStream, error)
func (s *Service) GetConversation(ctx context.Context, id domain.ConversationID) (domain.Conversation, error)
func (s *Service) ListConversations(ctx context.Context) ([]ports.ConversationSummary, error)
func (s *Service) CancelGeneration(ctx context.Context, id domain.ConversationID) error

// Внешний turn — ответ генерирует не ChatModel, а внешняя система
// (OpenCode bridge): app лишь проводит сообщения через инварианты агрегата.
type BeginExternalTurnCommand struct {
    ConversationID domain.ConversationID
    UserText       string
}

type ExternalTurn interface {
    MessageID() domain.MessageID
    AppendDelta(delta string) error
    Complete(text string) error
    Fail(reason string) error
    Cancel() error
}

func (s *Service) BeginExternalTurn(ctx context.Context, cmd BeginExternalTurnCommand) (ExternalTurn, error)
```

`SendMessage` создаёт «заготовку» ответа (assistant `pending`) и возвращает `ReplyStream`; при чтении стрима сервис транслирует `ChatChunk.TextDelta` в `ReplyDelta`, по завершении фиксирует `complete/fail/cancel` в агрегате и сохраняет его. `Close` стрима отменяет контекст генерации. UI-драйвер сам решает, как доставлять `ReplyEvent` фронтенду (Wails events). Аналогично `voice/app` и `integrations/app` предоставляют свои публичные сервисы по тем же правилам.

Смена активного движка: `SendMessage` получает актуальный `ModelProfile` через `ProfileProvider`, собирает движок `chat.Build(ctx, profile.LLMProfile)` на этот turn и открывает `Stream`. `ReplyStream` владеет экземпляром: по терминальному событию, ошибке или `Close` он закрывает `ChatStream` и вызывает `ChatModel.Close()`. Поэтому активный turn продолжает работать на старом экземпляре, а смена профиля в настройках применяется к следующему turn; старый движок закрывается, когда завершается/отменяется его последний стрим. Тот же принцип — у `TranscriberFactory`/`SynthesizerFactory` в `voice/app`: `ProfileID` берётся из `voice/ports.ActiveAudioProfiles` на речевой turn (см. раздел «Активные профили STT/TTS»).

## Functional Options

Используется для конструкторов адаптеров и сервисов, когда есть необязательные зависимости/настройки; доменные конструкторы и VO принимают обязательные аргументы явно.

```go
type Option func(*config)

type config struct {
    httpClient *http.Client
    logger     *slog.Logger
    timeout    time.Duration
}

func WithHTTPClient(c *http.Client) Option { return func(cfg *config) { cfg.httpClient = c } }
func WithLogger(l *slog.Logger) Option     { return func(cfg *config) { cfg.logger = l } }
func WithTimeout(d time.Duration) Option   { return func(cfg *config) { cfg.timeout = d } }

func NewOpenAI(cfg OpenAIConfig, opts ...Option) (*OpenAI, error) {
    c := config{httpClient: http.DefaultClient, logger: slog.Default(), timeout: 30 * time.Second}
    for _, opt := range opts {
        opt(&c)
    }
    // валидация cfg, сборка клиента
}
```

Правила: options применяются только в конструкторе; нулевые значения имеют безопасные дефолты; `Option` не возвращает ошибку (валидация — в конструкторе); для тестов достаточно `WithHTTPClient(server.Client())`.

## Отмены, таймауты, ошибки

- Каждый вызов с I/O принимает `ctx`; адаптеры пробрасывают его в `http.NewRequestWithContext`, ONNX-вызовы проверяют `ctx.Err()` до/после кадра, аудио-циклы завершаются по `Close`/`ctx.Done()`.
- Ретраи — не внутри портов, а в адаптере только для идемпотентных GET/мелких сетевых сбоев; стриминг LLM и prompt в OpenCode не ретраятся автоматически (идемпотентность — через ID запросов, см. интеграции).
- Ошибки оборачиваются с контекстом (`op`, `id`), не содержат секретов и полного текста пользователя в логах.
