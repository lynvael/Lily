# ADR-0003: Factory/Registry для STT/TTS/LLM

Статус: Принято (2026-12-23)
Дата: 2026-12-23

## Контекст

Нужны сменные движки STT и TTS (OpenAI-совместимые и кастомный TTS-сервер `omnivoice.cpp` с собственным HTTP API и полями), а также LLM (OpenAI-совместимые и кастомные серверы). Набор движков будет расширяться; настройки задают, какой профиль движка активен. Нужна явная регистрация, тестируемость и отсутствие `init()`-магии, но без переусложнения и плагинной инфраструктуры (RPC, внешние процессы, динамическая загрузка).

## Решение

Обобщённый `Registry[T]` + `Factory[T]` в `internal/engines`, параметризованный портом потребителя (`ChatModel`, `Transcriber`, `Synthesizer`). Регистрация — только явно в composition root (`internal/bootstrap`); профили движков (`Profile`: движок, endpoint, model, secret ref, engine-specific params) — конфигурация; capabilities статичны и задаются в `Descriptor`; секреты подставляются через `SecretResolver` во время сборки. Реестр не кэширует экземпляры; кэширование/закрытие при смене профиля — на слое приложения/композиции. Детали — [engines.md](../architecture/engines.md).

Альтернативы: `switch` по имени движка в приложении (проще, но разрастается и смешивает конфиг с логикой); регистрация через `init()` (неявный порядок, трудно тестировать); полноценные плагины/отдельные процессы (не нужны, `omnivoice.cpp` уже HTTP-сервер).

## Последствия

- Проще: новый движок = адаптер + строка `Register`; профили позволяют несколько конфигураций одного движка; реестр тестируется фейками.
- Сложнее: generic-типы в API реестра, необходимость явной валидации `params` в фабриках и маппинга ошибок провайдеров в sentinel-ошибки портов.
- LLM проводится через тот же механизм, но остаётся простым: один порт, минимум адаптеров.
- `omnivoice.cpp` — отдельный TTS-адаптер `adapters/tts/omnivoice` (`EngineID("omnivoice")`): контракт `POST /v1/audio/speech` зафиксирован по README `omnivoice-lora` (`input`, `language`, `instructions`, `seed`, `response_format`, `speed`, теги звуков); STT-сервера у `omnivoice` нет ([engines.md](../architecture/engines.md)).
- Будущие движки (vision/VLLM) добавляются тем же механизмом отдельного реестра/адаптера ([features/vision.md](../features/vision.md)).

Связано с [ports.md](../architecture/ports.md), [product-decisions.md](../product-decisions.md).
