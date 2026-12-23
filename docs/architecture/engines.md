# Движки: Factory / Registry и профили

Статус: актуально (согласовано 2026-12-23)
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
    SoundTags        []string // TTS: инлайн-теги звуков, встраиваемые в текст (например, "[laughter]")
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

Профили — данные конфигурации: загрузка/валидация — `internal/platform/config` через koanf (JSON-файл в пользовательской конфиг-директории + `.env`/переменные окружения). Агрегат `Settings` хранит только выбранные `ProfileID` и `ModelProfile` (см. [domain-model.md](domain-model.md)); JSON-файл настроек пишет `adapters/settings/file`. Значения секретов в профили не пишутся — только `secret_ref` (`SecretResolver` читает env/`.env`).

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
      }
    ],
    "tts": [
      {
        "id": "omnivoice-local",
        "engine": "omnivoice",
        "type": "tts",
        "endpoint": "http://127.0.0.1:8080",
        "model": "",
        "secret_ref": "",
        "params": {
          "instructions": "mita",
          "language": "ru",
          "response_format": "wav"
        }
      },
      {
        "id": "openai-tts",
        "engine": "openai",
        "type": "tts",
        "endpoint": "https://api.openai.com/v1",
        "model": "<tts-model>",
        "secret_ref": "OPENAI_API_KEY",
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
- `model` у `omnivoice` не передаётся в запросе: сервер `tts-server.exe` запускается с `--model`/`--codec` и фиксирует голос на своей стороне; поле остаётся для единообразия и подсказок UI.

## Адаптеры и capabilities

| `EngineID` | Тип | Статус | Примечание |
|---|---|---|---|
| `openai` | LLM | selected | OpenAI-compatible Chat Completions, SSE-стриминг; база URL настраивается профилем |
| `openai` | STT | selected | OpenAI-compatible `/audio/transcriptions`, multipart WAV 16 кГц моно |
| `openai` | TTS | selected | OpenAI-compatible `/audio/speech`; адаптер просит PCM/WAV и отдаёт `AudioClip` |
| `omnivoice` | TTS | selected | `omnivoice.cpp` TTS-сервер, `POST /v1/audio/speech`; отдельный адаптер (свой набор полей и дефолтов) |

`omnivoice` — это **отдельный адаптер** `adapters/tts/omnivoice` (`EngineID("omnivoice")`), а не профиль `openai`: у него собственная схема запроса (`instructions`, `seed`, `response_format`, `num_step`, ...), свои дефолты (`instructions: "mita"`, `language: "ru"`) и инлайн-теги звуков. STT-сервера у `omnivoice.cpp` нет — движок регистрируется только в TTS-реестре.

### Адаптер `omnivoice` (TTS)

Контракт зафиксирован по локальному репозиторию `omnivoice-lora` (README от 2026-12-23; GGUF-сервер `tts-server.exe` из `build/windows-x64/{vulkan,cuda}`), модель — `omnivoice-mita-base-Q8_0.gguf` + обязательный `omnivoice-mita-tokenizer-F32.gguf`.

- **Запуск сервера** (вне Lily, вручную/скриптом):
  `tts-server.exe --model models_gguf\omnivoice-mita-base-Q8_0.gguf --codec models_gguf\omnivoice-mita-tokenizer-F32.gguf --host 127.0.0.1 --port 8080`
  (Vulkan-пакет по умолчанию; CUDA-пакету нужны драйвер NVIDIA и VC++ Redistributable x64; `--device CPU` при отсутствии GPU). Сервер локальный, авторизация не нужна (`secret_ref` пустой).
- **Endpoint**: `POST {endpoint}/v1/audio/speech`, `Content-Type: application/json`; JSON-ответ не используется — тело ответа содержит аудио в выбранном `response_format` (`wav` или `pcm`). Адаптер просит `wav` по умолчанию (самоописывающий заголовок) или `pcm` (raw PCM); результат распаковывается в `AudioClip` (моно float32, частота — из WAV-заголовка/ответа). Ошибки HTTP/сети мапятся в sentinel-ошибки порта (`ErrProviderUnavailable`, `ErrInvalidRequest`, `ErrUnsupportedCapability`, ...).
- **Поля запроса:**

  | Поле | Обязательное | Смысл / дефолт Lily |
  |---|---|---|
  | `input` | да | Текст для синтеза; можно встраивать инлайн-теги звуков (см. ниже) |
  | `language` | нет | Язык; дефолт профиля `ru` |
  | `instructions` | нет | Инструкция голоса; дефолт профиля `mita` (LoRA-адаптер Миты) |
  | `voice` | нет | Имя голоса (если задано в профиле/запросе); иначе не передаётся |
  | `seed` | нет | Семя генерации; по умолчанию не передаётся (недетерминированно) |
  | `response_format` | нет | `wav` (дефолт Lily) или `pcm` |
  | `speed` | нет | 0.25–4.0, >1 быстрее; 0/не задано = дефолт сервера; пробрасывается из `SynthesizeRequest.Speed` |
  | `duration` | нет | Секунды, ≤ 300; точный однократный вывод, перебивает `speed` |
  | `num_step` / `steps` | нет | Число шагов синтеза |
  | `guidance_scale`, `t_shift`, температуры | нет | Сэмплер |
  | `denoise`, `preprocess_prompt` | нет | Обработка промпта |
  | `chunk_duration`, `chunk_threshold` | нет | Чанкинг длинного текста |

  Неизвестные поля сервер игнорирует. Поля, не указанные в `SynthesizeRequest`, берутся из `Profile.Params` (json), затем из дефолтов адаптера; дефолты профиля: `instructions: "mita"`, `language: "ru"`, `response_format: "wav"`, `seed` и сэмплер — не заданы (дефолты сервера).
- **Звуковые теги**: 13 инлайн-тегов невербальных звуков в квадратных скобках, точное строчное написание, работают на любом языке, ставятся в начале фразы или в месте звука; через `instructions` не передаются: `[laughter]`, `[sigh]`, `[confirmation-en]`, `[question-en]`, `[question-ah]`, `[question-oh]`, `[question-ei]`, `[question-yi]`, `[surprise-ah]`, `[surprise-oh]`, `[surprise-wa]`, `[surprise-yo]`, `[dissatisfaction-hnn]`. Теги добавляют вокальный звук, но не меняют эмоцию всей фразы; эмоций `[happy]`/`[angry]` нет. Адаптер передаёт текст как есть (теги — часть `input`), в `Capabilities.SoundTags` публикует этот список для UI/подсказок.
- **Capabilities**: `Streaming: false`, `Languages: ["ru"]` (теги — на любом языке, но LoRA обучена на русском корпусе Миты), `Voices: ["mita"]` (соответствует `instructions: "mita"`; пустой список голосов не заявляем), `Formats: ["wav", "pcm"]`, `SoundTags` — 13 тегов выше. `SampleRates` не заявляются (адаптер определяет частоту из ответа WAV/контракта PCM и отдаёт `AudioClip.SampleRate`; ресемплинг — `internal/audio`).
- **Границы адаптера**: DTO запроса/ответа, парсинг WAV/PCM, маппинг `SynthesizeRequest` (`Text`→`input`, `Language`, `Speed`, `Voice`) в поля API; `Close()` идемпотентен (HTTP-клиент без долгоживущих соединений); контрактные тесты — `httptest.NewServer` с записанными WAV/PCM-фикстурами.

## Регистрация в composition root

Регистрация выполняется явно в `internal/bootstrap` после загрузки конфига; порядок: создать реестры → зарегистрировать адаптеры → передать фабрики в app-сервисы (активные движки собираются на turn по профилям).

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
    if err := tts.Register(omnivoice.TTSDescriptor(), omnivoice.NewSynthesizer); err != nil {
        return err
    }
    return nil
}
```

Descriptor и фабрика живут в пакете адаптера (`adapters/llm/openai`, `adapters/stt/openai`, `adapters/tts/openai`, `adapters/tts/omnivoice`); `engines` их не импортирует. Тестами реестр проверяется с фейковыми адаптерами без сети.

## Чек-лист добавления движка

1. Реализовать порт потребителя (`ChatModel`/`Transcriber`/`Synthesizer`) в `adapters/<kind>/<engine>`.
2. Добавить `Descriptor()` с честными capabilities и фабрику `func(ctx, engines.BuildConfig) (Port, error)` с Functional Options для необязательных зависимостей.
3. Замапить ошибки провайдера в sentinel-ошибки порта ([ports.md](ports.md)).
4. Зарегистрировать в `registerEngines` (composition root); добавить пример профиля в документацию/конфиг-схему.
5. Контрактные тесты адаптера на httptest-сервере ([testing.md](../standards/testing.md)).
6. Проверить, что `Close()` освобождает ресурсы и идемпотентен.

Решение о паттерне — [ADR-0003](../decisions/0003-engine-registry.md); контракт `omnivoice` — [product-decisions.md](../product-decisions.md) (п. 6); будущий vision-движок — [features/vision.md](../features/vision.md).
