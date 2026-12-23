# Bounded contexts и карта зависимостей

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

## Контексты

| Контекст | Пакет | Тип | Ответственность |
|---|---|---|---|
| Conversation | `internal/conversation` | Core | Диалоги, сообщения, активная генерация ответа, стрим ответа |
| Voice | `internal/voice` | Core | Голосовая сессия, сегментация речи, оркестрация STT/диалог/TTS/воспроизведение |
| Settings | `internal/settings` | Supporting | Профиль модели (системный промпт, sampling), выбор активных профилей движков, сохранение настроек |
| Integrations | `internal/integrations` | Supporting | Привязки внешних каналов (Discord, OpenCode) к диалогам, маппинг входящих/исходящих сообщений |
| Engine Registry | `internal/engines` | Generic | Реестр и фабрики движков LLM/STT/TTS, дескрипторы, capabilities, профили движков |
| Platform | `internal/platform` | Generic | Конфиг (koanf: JSON + `.env`/env), секреты (`SecretResolver`), логирование; не домен |
| Vision (future) | `internal/vision` | Supporting | Захват экрана/веб-камеры и описание кадра vision-моделью; в MVP отсутствует, см. [features/vision.md](../features/vision.md) |

Драйверы (Wails UI, Discord gateway/voice, OpenCode event subscriber) и исходящие адаптеры (HTTP-провайдеры, ONNX, аудио, SQLite, JSON-файлы) находятся вне контекстов: `internal/ui`, `adapters/...`. Их структура — в [project-structure.md](project-structure.md), схема хранения — в [persistence.md](persistence.md).

## Ubiquitous language

Термины используются в коде и документах без синонимов.

| Термин | Значение |
|---|---|
| `Conversation` | Диалог пользователя с ИИ: заголовок, упорядоченная история сообщений, не более одной активной генерации |
| `Message` | Сообщение диалога с ролью (`user`/`assistant`/`system`), статусом и текстом |
| `ModelProfile` | Профиль основной модели: ссылка на профиль LLM-движка, системный промпт, `GenerationParams` |
| `GenerationParams` | Sampling-параметры: temperature, top-p, top-k, max tokens, penalties, stop, seed |
| `Engine` | Реализация порта (`ChatModel`/`Transcriber`/`Synthesizer`), зарегистрированная под `EngineID` |
| `EngineProfile` | Сконфигурированный экземпляр движка: `ProfileID`, движок, endpoint, model, secret ref, engine-specific params |
| `Capabilities` | Заявленные возможности движка (стриминг, языки, голоса, частоты, форматы) |
| `SpeechSegment` | Фрагмент речи 16 кГц моно, выделенный VAD-сегментатором |
| `Transcript` | Распознанный текст сегмента |
| `VoiceSession` | Сессия голосового цикла с состоянием (`idle`/`listening`/`capturing`/`transcribing`/`thinking`/`speaking`) |
| `ChannelBinding` | Связь внешнего канала (`discord`, `opencode`) с диалогом Lily: `externalRef` — канал/голосовой канал Discord или session ID OpenCode |

## Классификация

- **Core**: `conversation`, `voice` — здесь продуктовая ценность и изменчивые правила (генерация, голосовой цикл).
- **Supporting**: `settings`, `integrations` — нужны продукту, но не являются его отличием; зависят от core-языка. `vision` — future supporting-контекст (в MVP не создаётся).
- **Generic**: `engines` (механика плагинов/фабрик), `platform` (конфиг/секреты/логи). Реализации конкретных провайдеров, VAD/аудио и хранение — адаптеры, не контексты.

## Карта зависимостей

```
                 ┌──────────────┐
                 │ conversation │ (core)
                 └──────▲───▲───┘
            app API     │   │  app API (conversation)
        ┌───────────────┘   └────────────────┐
   ┌────┴─────┐                        ┌─────┴────┐
   │  voice   │ (core)                 │ settings │ (supporting)
   └──────────┘                        └─────▲────┘
                                             │ domain VO (ModelProfile, GenerationParams)
                                        conversation/domain

  integrations ──app API──► conversation
       │
       └─► engines (ID/типы, через адаптеры)

  conversation/voice/settings/integrations ──► engines (только value types: EngineID, ProfileID, EngineType)
  adapters/* ──► ports потребителя + domain потребителя
  bootstrap  ──► все контексты, адаптеры, engines, ui (единственная точка склейки)
```

### Правила импортов

1. **Domain не знает инфраструктуры.** Пакеты `*/domain` импортируют только stdlib, `internal/engines` (идентификаторы/типы движков) и — для supporting-доменов — core-домены в объёме правила 5 (`settings/domain`, `integrations/domain` → `conversation/domain`). Запрещены `adapters/...`, `platform/...`, `net/http`, БД, Wails, `ui`, любые внешние SDK; core-домены (`conversation/domain`, `voice/domain`) не импортируют supporting-домены и domain других core-контекстов.
2. **App зависит от своего domain и своих портов.** `*/app` импортирует `*/domain`, `*/ports` (если выделены) и stdlib. Внешние пакеты — только через порты, объявленные потребителем.
3. **Порты объявляет потребитель.** `conversation/ports` содержит `ChatModel`, `ChatModelFactory`, `ConversationRepository`, `ProfileProvider`; `voice/ports` — `Transcriber`, `TranscriberFactory`, `Synthesizer`, `SynthesizerFactory`, `ActiveAudioProfiles`, `VoiceActivityDetector`, `AudioInput`, `AudioOutput`; `settings/ports` — `SettingsStore`; `integrations/ports` — `ChannelBindingRepository`. Адаптеры импортируют порт и реализуют его: `ConversationRepository` и `ChannelBindingRepository` — SQLite (`adapters/persistence/sqlite`), `SettingsStore` — JSON-файл (`adapters/settings/file`).
4. **Кросс-контекстные вызовы — только через публичный app API провайдера.** Разрешено: `voice/app` → `conversation/app` (создать диалог, отправить текст, читать `ReplyStream`); `integrations/app` → `conversation/app`; `adapters/*` и `ui` → публичные app-сервисы. Запрещено вызывать чужой repository или манипулировать чужими агрегатами.
5. **Supporting может ссылаться на core-язык.** `settings/domain` использует `conversation/domain.ModelProfile` и `GenerationParams`; `integrations/domain` использует `conversation/domain.ConversationID`. Обратное (core → supporting) запрещено: `conversation` и `voice` не импортируют `settings` и `integrations`; нужные данные core получает через собственные порты (например, `ProfileProvider`), реализуемые адаптером в composition root.
6. **Core-контексты не импортируют domain друг друга.** `voice` не импортирует `conversation/domain`; связь идёт через `conversation/app` и ID/стримы, которые он возвращает.
7. **`engines` — общий язык движков.** Содержит только value types и generic-registry без зависимостей на контексты (см. [engines.md](engines.md)); не импортирует `conversation`, `voice`, адаптеры.
8. **`bootstrap` — единственное место, где разрешено знать всех.** Только composition root импортирует одновременно контексты, адаптеры, `engines` и `ui`; `init()` для регистрации движков запрещён.
9. **`ui` и драйверы не содержат бизнес-правил.** Bound-сервисы валидируют форму входа, вызывают app-сервисы и транслируют события UI; адаптеры — только транспорт и маппинг.
10. **Циклы импортов запрещены.** Если появляется цикл, контракт переносится в порт потребителя, а не в общий пакет.

## Что где хранится (владение данными)

| Данные | Владелец | Комментарий |
|---|---|---|
| `Conversation`, `Message` | `conversation` | Доступ только через `conversation/app` и `ConversationRepository`; хранение — SQLite ([persistence.md](persistence.md)) |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `ModelProfile` — VO домена `conversation`, хранится агрегатом `Settings`; персист — JSON-файл (`adapters/settings/file`) |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | Аудио не персистится; MVP — ограниченные буферы в памяти, опциональный future-спул в Temp — [audio-pipeline.md](audio-pipeline.md) |
| `ChannelBinding` | `integrations` | Привязка внешнего канала к `ConversationID`; хранение — SQLite ([persistence.md](persistence.md)) |
| `EngineProfile` | `engines` (конфиг) | Конфигурационные данные (koanf), не агрегат; валидируется при сборке движка |

См. [domain-model.md](domain-model.md), [ports.md](ports.md) и решение [0002](../decisions/0002-modular-monolith-ddd.md).
