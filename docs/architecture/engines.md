# Движки: Factory / Registry и профили

Статус: черновик на согласование
Дата: 2026-12-23

Движки STT и TTS (и LLM) подключаются через обобщённый реестр фабрик. Новый провайдер = новый адаптер + одна строка регистрации в composition root; реестр и домен не меняются. Регистрация только явная, без `init()`-магии.

## Пакет `internal/engines`

Пакет содержит только типы и generic-реестр, не импортирует контексты и адаптеры.

```go
package engines

type EngineType string

const (
    EngineLLM EngineType = "llm"
    EngineSTT EngineType = "stt"
    EngineTTS EngineType = "tts"
)

type EngineID string    // реализация движка: "openai", "omnivoice"
type ProfileID string   // сконфигурированный экземпляр: "openai-main", "omnivoice-local"

type Capabilities struct {
    Streaming        bool     // поддержка потокового вывода (LLM/TTS) или частичных гипотез (STT)
    Languages        []string // BCP-47; пусто = не заявлено/любой
    Voices           []string // TTS: идентификаторы голосов; пусто = не заявлено
    SampleRates      []int    // поддерживаемые частоты аудио, Гц; пусто = не заявлено
    Formats          []string // MIME/кодеки, которые принимает/отдаёт адаптер ("wav", "pcm_s16le", ...)
    MaxContextTokens int      // LLM: окно контекста; 0 = неизвестно
}

type Descriptor struct {
    EngineID     EngineID
    Type         EngineType
    DisplayName  string
    Description  string
    Capabilities Capabilities
}

type Profile struct {
    ID        ProfileID       // уникален в рамках Type
    Engine    EngineID        // ссылка на зарегистрированный движок
    Type      EngineType
    Endpoint  string          // базовый URL; для локальных движков может быть пустым, если не нужен
    Model     string          // имя модели/голоса по умолчанию; конкретика — в Params
    SecretRef string          // ссылка на секрет, не значение; пусто = без ключа
    Params    json.RawMessage // engine-specific настройки; схему задаёт адаптер
}

type SecretResolver interface {
    Resolve(ctx context.Context, ref string) (string, error)
}

// BuildConfig — всё, что фабрика получает от реестра/композиции.
type BuildConfig struct {
    Profile   Profile
    Secret    string        // разрешённое значение секрета; пусто, если SecretRef пуст
    HTTPClient *http.Client // общий клиент; адаптер вправе игнорировать
    Logger    *slog.Logger
}

type Factory[T any] func(ctx context.Context, cfg BuildConfig) (T, error)

// Registry[T] — потокобезопасный реестр фабрик одного типа движков.
type Registry[T any] struct { /* mu sync.RWMutex; kind EngineType; items map[EngineID]entry[T] */ }

func NewRegistry[T any](kind EngineType) *Registry[T]
func (r *Registry[T]) Register(desc Descriptor, factory Factory[T]) error
func (r *Registry[T]) Lookup(id EngineID) (Descriptor, bool)
func (r *Registry[T]) List() []Descriptor // копия, детерминированный порядок по EngineID
func (r *Registry[T]) Build(ctx context.Context, profile Profile, deps BuildDeps) (T, error)

type BuildDeps struct {
    HTTPClient *http.Client
    Logger     *slog.Logger
    Secrets    SecretResolver // Resolve(ctx, ref) (string, error); nil → секрет не разрешается
}
```

Семантика:
- `Register` проверяет: `desc.EngineID != ""`, `desc.Type == r.kind`, `factory != nil`, ID не занят; иначе `ErrInvalidDescriptor` / `ErrKindMismatch` / `ErrDuplicateEngine`.
- `Build` проверяет `profile.Type == r.kind`, находит фабрику по `profile.Engine` (иначе `ErrUnknownEngine`), разрешает `SecretRef` через `BuildDeps.Secrets` (ошибка → `ErrSecretResolve`), вызывает фабрику вне блокировки. Ошибка фабрики оборачивается в `ErrEngineBuild` с `EngineID` и `ProfileID`.
- `Build` создаёт новый экземпляр; реестр не кэширует и не закрывает движки. В MVP активный движок собирается на turn по актуальному `ProfileID` через фабрику приложения (`conversation/ports.ChatModelFactory`, `voice/ports.TranscriberFactory`/`SynthesizerFactory`), а старый экземпляр закрывается (`Close`) по завершении/отмене его последнего стрима. Источники активных профилей: `conversation/ports.ProfileProvider` (LLM `ModelProfile`) и `voice/ports.ActiveAudioProfiles` (STT/TTS `ProfileID`, реализуется адаптером над `settings/app`; не выбранный профиль → `ErrNoActiveProfile`). Смена профиля в настройках применяется к следующему turn; активные стримы продолжают работать на прежнем экземпляре. Кэш по `ProfileID` с учётом активных использований допустим позже для адаптеров с дорогой инициализацией. Движки обязаны быть безопасны для конкурентных вызовов после сборки.
- Capabilities статичны для движка и задаются при регистрации. Динамические возможности провайдера (например, список моделей) в MVP не поддерживаются.

Ошибки пакета: `ErrInvalidDescriptor`, `ErrKindMismatch`, `ErrDuplicateEngine`, `ErrUnknownEngine`, `ErrSecretResolve`, `ErrEngineBuild`.

## Три реестра

Реестр параметризуется типом порта потребителя; экземпляры создаются в composition root:

| Реестр | Тип `T` | Порт |
|---|---|---|
| LLM | `*engines.Registry[conversation/ports.ChatModel]` | [ports.md](ports.md), раздел LLM |
| STT | `*engines.Registry[voice/ports.Transcriber]` | [ports.md](ports.md), раздел STT |
| TTS | `*engines.Registry[voice/ports.Synthesizer]` | [ports.md](ports.md), раздел TTS |

LLM использует тот же механизм, но без лишних абстракций: один порт `ChatModel`, один-два адаптера. OpenAI-совместимые серверы (включая локальные) не требуют нового движка — только новый профиль с тем же `EngineID("openai")` и другим `Endpoint`/`Model`.

## Профили и конфигурация

Профили — данные конфигурации (JSON-файл в пользовательской конфиг-директории; загрузка/валидация — `internal/platform/config`). Агрегат `Settings` хранит только выбранные `ProfileID` и `ModelProfile` (см. [domain-model.md](domain-model.md)).

```json
{
  "engines": {
    "llm": [
      {
        "id": "openai-main",
        "engine": "openai",
        "type": "llm",
        "endpoint": "https://api.openai.com/v1",
        "model": "<model-name>",
        "secret_ref": "OPENAI_API_KEY",
        "params": {}
      }
    ],
    "stt": [
      {
        "id": "openai-stt",
        "engine": "openai",
        "type": "stt",
        "endpoint": "https://api.openai.com/v1",
        "model": "whisper-1",
        "secret_ref": "OPENAI_API_KEY",
        "params": {}
      },
      {
        "id": "omnivoice-local",
        "engine": "omnivoice",
        "type": "stt",
        "endpoint": "http://127.0.0.1:<port>",
        "model": "",
        "secret_ref": "",
        "params": {}
      }
    ],
    "tts": [
      {
        "id": "omnivoice-local-tts",
        "engine": "omnivoice",
        "type": "tts",
        "endpoint": "http://127.0.0.1:<port>",
        "model": "",
        "secret_ref": "",
        "params": {}
      }
    ]
  }
}
```

Правила:
- `id` уникален в пределах `type`; `engine` должен быть зарегистрирован к моменту сборки. Проверка при загрузке конфига — структура и уникальность; семантику `params` валидирует фабрика (для неё это `json.RawMessage`).
- Значение секрета никогда не пишется в профиль; только `secret_ref`. Секреты в логах запрещены.
- Плейсхолдеры `<...>` в примере — не реальные значения; конкретные модели/порты задаёт пользователь.
- Профиль с `type`, не совпадающим с типом реестра, отклоняется при сборке (`ErrKindMismatch`).

## Адаптеры и capabilities

| `EngineID` | Тип | Статус | Примечание |
|---|---|---|---|
| `openai` | LLM | selected | OpenAI-compatible Chat Completions, SSE-стриминг; база URL настраивается профилем |
| `openai` | STT | selected | OpenAI-compatible `/audio/transcriptions`, multipart WAV 16 кГц моно |
| `openai` | TTS | selected | OpenAI-compatible `/audio/speech`; адаптер просит PCM/WAV и отдаёт `AudioClip` |
| `omnivoice` | STT/TTS | planned, **API уточняется** | `omnivoice.cpp` — кастомный HTTP-сервер; контракт `/…` и формат аудио неизвестны (см. [open-questions.md](../open-questions.md)) |

Для `omnivoice` фиксируем только границы: адаптер реализует `Transcriber`/`Synthesizer`, профиль содержит `endpoint` + `params`, DTO и вызовы HTTP изолированы внутри адаптера. Никаких «предположительных» путей и полей не добавляем до получения API. Capabilities для `omnivoice` заполняются после уточнения API; до этого движок не регистрируется в проде (допустим только заготовка адаптера с явной ошибкой `ErrUnsupportedCapability`/`ErrEngineBuild`).

## Регистрация в composition root

Регистрация выполняется явно в `internal/bootstrap` после загрузки конфига; порядок: создать реестры → зарегистрировать адаптеры → собрать активные движки по профилям → передать порты в app-сервисы.

```go
func registerEngines(llm *engines.Registry[conversationports.ChatModel],
    stt *engines.Registry[voiceports.Transcriber],
    tts *engines.Registry[voiceports.Synthesizer],
) error {
    if err := llm.Register(openai.LLMDescriptor(), openai.NewChatModel); err != nil {
        return err
    }
    if err := stt.Register(openai.STTDescriptor(), openai.NewTranscriber); err != nil {
        return err
    }
    if err := tts.Register(openai.TTSDescriptor(), openai.NewSynthesizer); err != nil {
        return err
    }
    // omnivoice регистрируется здесь же, когда API и capabilities зафиксированы
    return nil
}
```

Descriptor и фабрика живут в пакете адаптера (`adapters/llm/openai`, `adapters/stt/openai`, `adapters/tts/openai`, ...); `engines` их не импортирует. Тестами реестр проверяется с фейковыми адаптерами без сети.

## Чек-лист добавления движка

1. Реализовать порт потребителя (`ChatModel`/`Transcriber`/`Synthesizer`) в `adapters/<kind>/<engine>`.
2. Добавить `Descriptor()` с честными capabilities и фабрику `func(ctx, engines.BuildConfig) (Port, error)` с Functional Options для необязательных зависимостей.
3. Замапить ошибки провайдера в sentinel-ошибки порта ([ports.md](ports.md)).
4. Зарегистрировать в `registerEngines` (composition root); добавить пример профиля в документацию/конфиг-схему.
5. Контрактные тесты адаптера на httptest-сервере ([testing.md](../standards/testing.md)).
6. Проверить, что `Close()` освобождает ресурсы и идемпотентен.

Решение о паттерне — [ADR-0003](../decisions/0003-engine-registry.md).
