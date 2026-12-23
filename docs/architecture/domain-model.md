# Доменная модель

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Модель — поведенческая: состояние агрегатов закрыто, изменения только через методы с проверкой инвариантов. Go-сниппеты ниже — ориентир для реализации, а не готовый код. Доменные события — факты прошлого; они накапливаются в агрегате и забираются приложением (`PullEvents`), брокер сообщений в MVP не вводится. Дельты стриминга — транспортное событие, а не доменное.

Идентификаторы: `ConversationID`, `MessageID`, `VoiceSessionID`, `BindingID` — строковые VO с префиксами (`conv_`, `msg_`, `vs_`, `bind_`) и UUIDv7 внутри; генерация — `NewXxxID()` (в `conversation/domain` — `NewConversationID() (ConversationID, error)` и `NewMessageID() (MessageID, error)`), разбор/валидация — `ParseConversationID`/`ParseMessageID` и `Validate()`. VO валидируются в конструкторе.

## Контекст `conversation` (core)

### Value objects

```go
package domain

type ConversationID string
type MessageID string

type Role string

const (
    RoleUser      Role = "user"
    RoleAssistant Role = "assistant"
    RoleSystem    Role = "system"
)

type GenerationParams struct {
    Temperature      float64   // 0..2; default 0.7
    TopP             float64   // (0..1]; default 1
    TopK             int       // >= 0; 0 = не задано
    MaxTokens        int       // > 0
    PresencePenalty  float64   // -2..2
    FrequencyPenalty float64   // -2..2
    Stop             []string  // до 4 строк
    Seed             *int64
}

func DefaultGenerationParams() GenerationParams
func (p GenerationParams) Validate() error // ErrInvalidGenerationParams с причиной

type ModelProfile struct {
    LLMProfile   engines.ProfileID // ссылка на EngineProfile вида llm
    SystemPrompt string
    Params       GenerationParams
}

func (p ModelProfile) Validate() error // ErrInvalidModelProfile (пустой LLMProfile) или ErrInvalidGenerationParams
```

`ModelProfile` принадлежит языку core-домена (`conversation/domain`), но хранится и редактируется агрегатом `Settings` (см. ниже и [contexts.md](contexts.md)).

### Агрегат `Conversation`

Корень агрегата. Хранит сообщения целиком; персистенция — SQLite через `ConversationRepository` (`adapters/persistence/sqlite`, схема и миграции — [persistence.md](persistence.md)), агрегат целиком загружается в память для операций и сохраняется приложением после каждого изменения.

```go
type MessageStatus string

const (
    MessagePending   MessageStatus = "pending"
    MessageStreaming MessageStatus = "streaming"
    MessageCompleted MessageStatus = "completed"
    MessageFailed    MessageStatus = "failed"
    MessageCancelled MessageStatus = "cancelled"
)

type Message struct {
    id        MessageID
    role      Role
    content   string
    status    MessageStatus
    createdAt time.Time
    updatedAt time.Time
}

func (m Message) ID() MessageID
func (m Message) Role() Role
func (m Message) Text() string
func (m Message) Status() MessageStatus
func (m Message) CreatedAt() time.Time
func (m Message) UpdatedAt() time.Time

type Conversation struct {
    id        ConversationID
    title     string
    createdAt time.Time
    updatedAt time.Time
    messages  []Message
    events    []Event
}

func NewConversation(id ConversationID, title string, now time.Time) (*Conversation, error)
// RestoreConversation восстанавливает агрегат из персистенции: валидирует ID/заголовок,
// роли/статусы и инвариант «≤1 активной генерации», событий не порождает (PullEvents пуст).
func RestoreConversation(id ConversationID, title string, createdAt, updatedAt time.Time, messages []Message) (*Conversation, error)
func RestoreMessage(id MessageID, role Role, content string, status MessageStatus, createdAt, updatedAt time.Time) (Message, error)
func (c *Conversation) ID() ConversationID
func (c *Conversation) Title() string
func (c *Conversation) CreatedAt() time.Time
func (c *Conversation) UpdatedAt() time.Time
func (c *Conversation) Messages() []Message // копия среза
// Message возвращает копию сообщения по ID; ok=false, если сообщение не найдено.
func (c *Conversation) Message(id MessageID) (Message, bool)

func (c *Conversation) AppendUserMessage(id MessageID, text string, now time.Time) (Message, error)
func (c *Conversation) BeginAssistantReply(id MessageID, now time.Time) (Message, error)
// StartAssistantStreaming переводит pending → streaming; технический переход без события.
func (c *Conversation) StartAssistantStreaming(id MessageID, now time.Time) error
func (c *Conversation) AppendAssistantDelta(id MessageID, delta string, now time.Time) error
func (c *Conversation) CompleteAssistantReply(id MessageID, now time.Time) error
func (c *Conversation) FailAssistantReply(id MessageID, reason string, now time.Time) error
func (c *Conversation) CancelAssistantReply(id MessageID, now time.Time) error
func (c *Conversation) Rename(title string, now time.Time) error
func (c *Conversation) PullEvents() []Event
```

**Инварианты и поведение**
- Заголовок после `strings.TrimSpace` не пустой и не длиннее 200 символов; `NewConversation` и `Rename` отклоняют пустой/длинный заголовок с `ErrInvalidTitle`. Подстановку заголовка по умолчанию (например, `"New conversation"`) при необходимости выполняет приложение до вызова метода.
- Пользовательский текст не пустой после trim; сообщение создаётся сразу в `MessageCompleted`.
- В диалоге не более одной активной генерации: `BeginAssistantReply` возвращает `ErrGenerationInProgress`, если есть сообщение в `MessagePending` или `MessageStreaming`. Активной может быть только assistant-реплика (`RestoreMessage`/`RestoreConversation` также отклоняют pending/streaming у не-assistant и >1 активной генерации).
- `BeginAssistantReply` создаёт assistant-сообщение в `MessagePending` и фиксирует `AssistantReplyStarted`; `StartAssistantStreaming` переводит `pending` → `streaming` без доменного события (технический переход, допустим только из `pending`, иначе `ErrInvalidMessageState`).
- `AppendAssistantDelta` допустим только для сообщения в `MessageStreaming` и непустой дельты; пустая дельта игнорируется; текст накапливается.
- `CompleteAssistantReply` переводит `streaming` → `completed` и фиксирует `AssistantReplyCompleted`; пустой итоговый текст допустим (модель вернула пустой ответ), но `CompleteAssistantReply`/`FailAssistantReply`/`CancelAssistantReply` из `completed` запрещены (`ErrInvalidMessageState`).
- `FailAssistantReply` (`streaming` → `failed`) сохраняет причину в событии; `CancelAssistantReply` (`pending`/`streaming` → `cancelled`). Повторный вызов того же перехода запрещён ошибкой состояния.
- Любое изменение обновляет `updatedAt`; история сообщений не переупорядочивается.
- `Messages()` и `Message(id)` возвращают копии, чтобы внешний код не мог мутировать агрегат.

Переходы статусов assistant-сообщения:

| Из | Метод | В | Событие |
|---|---|---|---|
| — | `BeginAssistantReply` | `pending` | `AssistantReplyStarted` |
| `pending` | `StartAssistantStreaming` | `streaming` | — |
| `streaming` | `AppendAssistantDelta` | `streaming` | — |
| `streaming` | `CompleteAssistantReply` | `completed` | `AssistantReplyCompleted` |
| `streaming` | `FailAssistantReply` | `failed` | `AssistantReplyFailed` |
| `pending`, `streaming` | `CancelAssistantReply` | `cancelled` | `AssistantReplyCancelled` |

Пользовательское сообщение создаётся сразу в `completed`; `pending`/`streaming` — только у assistant. Сообщения в `failed`/`cancelled`/`completed` дальше не меняются.

### Доменные события (`conversation/domain`)

```go
type Event interface{ isConversationEvent() }

type ConversationCreated struct {
    ConversationID ConversationID
    Title          string
    OccurredAt     time.Time
}

type UserMessageAdded struct {
    ConversationID ConversationID
    MessageID      MessageID
    Text           string
    OccurredAt     time.Time
}

type AssistantReplyStarted struct {
    ConversationID ConversationID
    MessageID      MessageID
    OccurredAt     time.Time
}

type AssistantReplyCompleted struct {
    ConversationID ConversationID
    MessageID      MessageID
    Text           string
    OccurredAt     time.Time
}

type AssistantReplyFailed struct {
    ConversationID ConversationID
    MessageID      MessageID
    Reason         string
    OccurredAt     time.Time
}

type AssistantReplyCancelled struct {
    ConversationID ConversationID
    MessageID      MessageID
    OccurredAt     time.Time
}
```

### Ошибки домена

`ErrInvalidTitle`, `ErrEmptyMessage`, `ErrGenerationInProgress`, `ErrMessageNotFound`, `ErrInvalidMessageState`, `ErrInvalidGenerationParams`, `ErrInvalidModelProfile` — sentinel-ошибки пакета `conversation/domain`; оборачиваются через `fmt.Errorf("%w: ...", err)`. Потребители проверяют `errors.Is`. `ModelProfile.Validate` возвращает `ErrInvalidModelProfile` при пустом `LLMProfile` и пробрасывает `ErrInvalidGenerationParams` из `GenerationParams.Validate`.

## Контекст `settings` (supporting)

```go
package domain

import (
    "time"

    convdomain "github.com/lynvael/Lily/internal/conversation/domain"
    "github.com/lynvael/Lily/internal/engines"
)

type Settings struct {
    defaultModel convdomain.ModelProfile // ModelProfile из core-домена conversation
    sttProfile   engines.ProfileID       // активный профиль STT; "" = не выбран
    ttsProfile   engines.ProfileID       // активный профиль TTS; "" = не выбран
    updatedAt    time.Time
    events       []Event
}

func NewSettings(now time.Time) Settings
// RestoreSettings восстанавливает настройки из персистенции без событий;
// пустой LLMProfile допустим (модель ещё не выбрана), непустой валидируется.
func RestoreSettings(defaultModel convdomain.ModelProfile, stt, tts engines.ProfileID, updatedAt time.Time) (Settings, error)
func (s *Settings) DefaultModel() convdomain.ModelProfile
func (s *Settings) STTProfile() engines.ProfileID
func (s *Settings) TTSProfile() engines.ProfileID
func (s *Settings) UpdatedAt() time.Time
func (s *Settings) UpdateDefaultModel(p convdomain.ModelProfile, now time.Time) error
func (s *Settings) SelectSTTProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) SelectTTSProfile(id engines.ProfileID, now time.Time) error
func (s *Settings) PullEvents() []Event
```

**Инварианты**
- `NewSettings` создаёт пустые настройки (`defaultModel.LLMProfile == ""`, профили STT/TTS не выбраны).
- `UpdateDefaultModel` валидирует `ModelProfile` (`ErrInvalidModelProfile` на пустой `LLMProfile`, `ErrInvalidGenerationParams` на невалидные sampling-параметры); существование профиля LLM проверяет прикладной слой (`settings/app` через `ProfileLookup`).
- `SelectSTTProfile`/`SelectTTSProfile` допускают пустой ID (движок выключен/не выбран); существование непустого ID проверяет прикладной слой по конфигурации (`engines`), а не агрегат.
- `RestoreSettings` не порождает событий (`PullEvents()` пуст); невалидный непустой `defaultModel` отклоняется.
- События: `SettingsUpdated{Field, OccurredAt}`; значения `Field` — `FieldDefaultModel = "defaultModel"`, `FieldSTTProfile = "sttProfile"`, `FieldTTSProfile = "ttsProfile"`.
- Профили движков (`engines.Profile`) — конфигурационные данные (koanf), не часть агрегата `Settings` (см. [engines.md](engines.md)). Агрегат `Settings` сохраняется JSON-файлом (`adapters/settings/file`, путь — [project-structure.md](project-structure.md#конфигурация-и-окружение)).

## Контекст `voice` (core)

### Value objects

```go
package domain

type VoiceSessionID string

type SpeechSegment struct {
    Samples    []float32 // PCM float32, mono, нормализовано [-1, 1]
    SampleRate int       // обязателен 16000
    StartedAt  time.Duration // смещение от старта сессии
}

func NewSpeechSegment(samples []float32, sampleRate int, startedAt time.Duration) (SpeechSegment, error)
func (s SpeechSegment) Duration() time.Duration

type Transcript struct {
    Text       string // trim, не пустой
    Language   string // BCP-47 или ""
}

func NewTranscript(text, language string) (Transcript, error)
```

`NewSpeechSegment` отклоняет пустой буфер и `sampleRate != 16000` (`ErrInvalidSegment`); аудио копируется. `NewTranscript` отклоняет пустой текст после trim (`ErrEmptyTranscript`).

### Агрегат `VoiceSession`

Состояние голосового цикла. Ссылка на диалог (`ConversationID`) в агрегате не хранится: соответствие `VoiceSessionID → ConversationID` ведёт приложение `voice/app`, чтобы domain не зависел от `conversation/domain`.

```go
type VoiceState string

const (
    VoiceIdle         VoiceState = "idle"
    VoiceListening    VoiceState = "listening"
    VoiceCapturing    VoiceState = "capturing"
    VoiceTranscribing VoiceState = "transcribing"
    VoiceThinking     VoiceState = "thinking"
    VoiceSpeaking     VoiceState = "speaking"
)

type VoiceSession struct {
    id          VoiceSessionID
    state       VoiceState
    startedAt   time.Time
    segment     *SpeechSegment // текущий сегмент на этапах transcribing/thinking
    transcript  string         // последний распознанный текст
    events      []Event
}

func NewVoiceSession(id VoiceSessionID, now time.Time) (*VoiceSession, error) // состояние idle
func (v *VoiceSession) ID() VoiceSessionID
func (v *VoiceSession) State() VoiceState

func (v *VoiceSession) Start(now time.Time) error                        // idle → listening
func (v *VoiceSession) SpeechStarted(now time.Time) error                // listening → capturing
func (v *VoiceSession) SpeechEnded(seg SpeechSegment, now time.Time) error // capturing → transcribing
func (v *VoiceSession) SpeechDiscarded(now time.Time) error              // capturing → listening
func (v *VoiceSession) TranscriptReady(t Transcript, now time.Time) error // transcribing → thinking
func (v *VoiceSession) TranscriptionFailed(now time.Time) error          // transcribing → listening
func (v *VoiceSession) SpeakingStarted(now time.Time) error              // thinking → speaking
func (v *VoiceSession) SpeakingFinished(now time.Time) error             // speaking → listening
func (v *VoiceSession) ReplyFailed(now time.Time) error                  // thinking → listening
func (v *VoiceSession) Stop(now time.Time) error                         // any → idle
func (v *VoiceSession) PullEvents() []Event
```

**Инварианты**
- Все переходы строго по таблице выше; недопустимый переход возвращает `ErrInvalidStateTransition` с парой состояний. `Stop` из `idle` — no-op без события и без ошибки.
- `Start` вызывается при включении микрофона кнопкой в UI (голосовой UX MVP), `Stop` — при выключении; громкость воспроизведения — настройка приложения/аудио-адаптера, в состояние `VoiceSession` не входит.
- `SpeechEnded` принимает только валидный `SpeechSegment` и сохраняет его до `TranscriptReady`/`TranscriptionFailed`; `TranscriptReady` очищает сегмент.
- `TranscriptReady` допустим только из `transcribing` и с валидным `Transcript`.
- Режим по умолчанию — half-duplex: на время `speaking` захват приостановлен. В MVP нет перехода `speaking → capturing`: для future barge-in добавить метод `Interrupted(now)` (`speaking → capturing`) и отмену контекстов LLM/TTS/воспроизведения в `voice/app`; текущая таблица его не содержит. Wake-word — future-триггер `Start`/начала сессии, в MVP отсутствует (подробнее — [audio-pipeline.md](audio-pipeline.md)).
- `Stop` из любого состояния (кроме `idle`) → `idle`, очищает сегмент и генерирует `VoiceSessionStopped`.
- Аудио целиком не сохраняется: сегменты и клипы живут в ограниченных буферах памяти; временный спул в Temp-папке при нехватке памяти — опциональный future-механизм ([audio-pipeline.md](audio-pipeline.md)).

### Доменные события (`voice/domain`)

`VoiceSessionStarted{SessionID, OccurredAt}`, `SpeechStarted{SessionID, OccurredAt}`, `SpeechSegmentCaptured{SessionID, Segment, OccurredAt}`, `TranscriptReady{SessionID, Transcript, OccurredAt}`, `SpeakingStarted{SessionID, OccurredAt}`, `SpeakingFinished{SessionID, OccurredAt}`, `VoiceSessionStopped{SessionID, OccurredAt}`.

### Голосовой UX (границы)

Референс — голосовой режим приложения OpenAI. MVP: кнопка вкл/выкл микрофона (`voice/app.Service.Start`/`Stop` → `VoiceSession.Start`/`Stop`), регулировка громкости воспроизведения, half-duplex по умолчанию. Целевые future-фичи: barge-in (голос пользователя во время `speaking` отменяет LLM/TTS/воспроизведение и переводит сессию `speaking → capturing` через `Interrupted`) и wake-word (альтернативный триггер начала сессии). Подробности конвейера и отмены — [audio-pipeline.md](audio-pipeline.md).

## Контекст `integrations` (supporting)

```go
package domain

import (
    "time"

    convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

type BindingID string

type ChannelKind string

const (
    ChannelDiscord  ChannelKind = "discord"
    ChannelOpenCode ChannelKind = "opencode"
)

type ChannelBinding struct {
    id             BindingID
    channel        ChannelKind
    externalRef    string                   // Discord: channel/user key; OpenCode: session ID
    conversationID convdomain.ConversationID // ID-тип core-домена conversation
    createdAt      time.Time
    events         []Event
}

func NewChannelBinding(id BindingID, channel ChannelKind, externalRef string, convID convdomain.ConversationID, now time.Time) (*ChannelBinding, error)
// RestoreChannelBinding восстанавливает привязку из персистенции без доменных событий.
func RestoreChannelBinding(id BindingID, channel ChannelKind, externalRef string, convID convdomain.ConversationID, createdAt time.Time) (*ChannelBinding, error)
func (b *ChannelBinding) ID() BindingID
func (b *ChannelBinding) Channel() ChannelKind
func (b *ChannelBinding) ExternalRef() string
func (b *ChannelBinding) ConversationID() convdomain.ConversationID
func (b *ChannelBinding) CreatedAt() time.Time
func (b *ChannelBinding) PullEvents() []Event
```

**Инварианты**: `channel` — одно из известных значений, `externalRef` не пустой после trim, `conversationID` не пустой. Пара `(channel, externalRef)` уникальна в рамках репозитория; привязка неизменяема (перепривязка = новая привязка). События: `ChannelBound`, `ChannelUnbound`. Хранение — SQLite через `ChannelBindingRepository` (`adapters/persistence/sqlite`, [persistence.md](persistence.md)).

## Сводка инвариантов и границ транзакций

| Агрегат | Граница согласованности | Ключевой инвариант |
|---|---|---|
| `Conversation` | один диалог | ≤ 1 активной генерации; валидные переходы статусов сообщений |
| `VoiceSession` | одна голосовая сессия | строгая машина состояний; сегмент только 16 кГц моно |
| `Settings` | настройки приложения | валидный `ModelProfile`; выбранные профили существуют (проверка в app) |
| `ChannelBinding` | одна привязка | уникальность `(channel, externalRef)`, неизменяемость |

Репозитории и порты — в [ports.md](ports.md); регистрация движков — в [engines.md](engines.md).
