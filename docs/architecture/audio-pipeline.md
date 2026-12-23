# Голосовой конвейер

Статус: черновик на согласование
Дата: 2026-12-23

MVP-цикл: захват микрофона → ресемплинг в 16 кГц моно → Silero VAD (ONNX) → сегмент речи → STT → LLM (через `conversation/app`) → TTS → воспроизведение. Цикл half-duplex: на время воспроизведения захват приостанавливается. Barge-in (прерывание ответа голосом) — future, требования к нему описаны ниже и не реализуются в MVP. Порты — в [ports.md](ports.md), состояния — в [domain-model.md](domain-model.md).

## Схема

```
AudioInput.OpenCapture (нативная частота, напр. 48 кГц)
        │  AudioFrame (float32)
        ▼
 internal/audio: downmix→mono, resample→16 кГц, нарезка 512 сэмплов (32 мс)
        │  frame [512]float32
        ▼
 VAD adapter (Silero ONNX): ProcessFrame → speechProb
        │
        ▼
 Segmenter (правила): pre-roll 30 мс, старт/конец речи, max duration
        │  SpeechSegment (16 кГц моно)
        ▼
 Turn worker (последовательно, один на VoiceSession)
   ├─ Transcriber.Transcribe ──► Transcript
   ├─ conversation/app.SendMessage ──► ReplyStream (дельты)
   ├─ SentenceSplitter ──► фразы
   ├─ Synthesizer.Synthesize ──► AudioClip
   └─ AudioOutput (PlaybackStream.Write / Drain)
```

## Silero VAD через ONNX Runtime

Источник контракта модели — `OnnxWrapper` в репозитории Silero VAD: [`src/silero_vad/utils_vad.py`](https://github.com/snakers4/silero-vad/blob/master/src/silero_vad/utils_vad.py) (проверено 2026-12-23, тег v6.3). Модель: [`src/silero_vad/data/silero_vad.onnx`](https://github.com/snakers4/silero-vad/blob/v6.3/src/silero_vad/data/silero_vad.onnx), ~2,2 МБ (2 204 103 байт на master), лицензия MIT. Контрольную сумму зафиксировать при добавлении файла в `assets/models/`.

**Входы/выходы модели (batch = 1, 16 кГц):**

| Имя | Форма | Тип | Смысл |
|---|---|---|---|
| `input` | `[1, 576]` | float32 | 64 сэмпла контекста (хвост прошлого кадра) + 512 новых сэмплов. Адаптер сам хранит 64-сэмпловый контекст, как `OnnxWrapper` |
| `state` | `[2, 1, 128]` | float32 | Рекуррентное состояние (LSTM), нули на старте сессии; адаптер хранит и обновляет |
| `sr` | `[]` (скаляр) | int64 | Частота дискретизации, всегда `16000` |
| `output` (выход) | `[1, 1]` | float32 | Вероятность речи в кадре |
| `stateN` (выход) | `[2, 1, 128]` | float32 | Новое состояние для следующего кадра |

Имена входов `input`/`state`/`sr` подтверждены кодом `OnnxWrapper`; имена выходов (`output`/`stateN`) сверить с метаданными ONNX-файла при интеграции.

Детали, которые обязан повторить адаптер:
- Кадр — ровно **512 сэмплов** при 16 кГц (32 мс); другое число сэмплов модель не принимает. Адаптер проверяет `len(frame) == 512` и возвращает ошибку иначе.
- Контекст: первые 64 сэмпла входа — последние 64 сэмпла предыдущего входа (включая контекст); на первом кадре — нули. Эквивалент: `input = concat(prevInput[512:], frame)`.
- `state` инициализируется нулями и обновляется из `stateN`; `Reset()` обнуляет состояние и контекст.
- Конвейер фиксирован на 16 кГц; `silero_vad.onnx` из v6.3 поддерживает также 8 кГц (кадр 256), но 8 кГц не используется. Отдельный файл `silero_vad_16k_op15.onnx` не берём.

**Реализация адаптера** (`adapters/vad/sileroonnx`):
- `github.com/yalue/onnxruntime_go` + ONNX Runtime **1.31.x** shared library ([libraries.md](../standards/libraries.md)). `ort.SetSharedLibraryPath` и `ort.InitializeEnvironment` вызываются один раз в composition root/server-режиме с cgo, не в `init()`; путь к библиотеке — из конфига/окружения или рядом с бинарником.
- Один `ort.AdvancedSession` на `VoiceSession`; тензоры `input`, `state`, `sr`, `output`, `stateN` аллоцируются один раз и переиспользуются. Вызовы `ProcessFrame` сериализуются мьютексом (тензоры не потокобезопасны), `intra/inter_op_num_threads = 1` — как в референсе Silero; 32 мс аудио обрабатываются существенно быстрее реального времени.
- `ProcessFrame` проверяет `ctx.Err()` до вызова; `Close()` идемпотентно уничтожает сессию и тензоры. `FrameSize()` возвращает 512.
- Пакет собирается только с cgo; регистрация в bootstrap изолирована build-тегом `cgo`, чтобы server-сборка без cgo не тянула ONNX Runtime.

## Захват, ресемплинг, кадрирование

- `AudioInput.OpenCapture` открывает устройство через malgo в нативной частоте (обычно 44,1/48 кГц, 1–2 канала). Запрашивать 16 кГц у ОС не полагаемся: адаптер сообщает фактические `SampleRate`/`Channels` в `CaptureStream.Info()`.
- `internal/audio` (чистый Go, без cgo) делает: downmix в моно (среднее каналов), ресемплинг в 16 кГц, накопление буфера и нарезку на кадры по 512 сэмплов. Ресемплер — линейная интерполяция с предварительным усреднением/децимацией при понижении (соотношение 48→16 кратно 3); это сознательный компромисс для речи, качество проверяется тестами на тональных фикстурах. Апгрейд на windowed-sinc возможен внутри пакета без изменения портов.
- Захват пишет кадры в буферизованный канал (например, ёмкость 8); при переполнении кадры **отбрасываются** и инкрементируется счётчик потерь — лучше потерять 32 мс, чем копить задержку. VAD-обработка дешёвая и не должна отставать.

## Сегментация речи

Правила сегментатора (не в движке) повторяют логику Silero `VADIterator`/`get_speech_timestamps` с дефолтами:
- `threshold = 0.5` — вероятность начала речи; `negThreshold = 0.35` (`max(threshold-0.15, 0.01)`) — порог выхода.
- `minSpeechDuration = 250 мс`, `minSilenceDuration = 100 мс`, `speechPad = 30 мс` (pre-roll и хвост).
- `maxSegmentDuration = 30 с` (конфигурируемо; защита от бесконечной речи) — принудительное завершение сегмента с сохранением текущего буфера.
- Сегментатор хранит кольцевой буфер последних 30 мс и накопленный сегмент; состояния: `silence → speech → trailingSilence`. Кадр, на котором сработал порог выхода, не теряется.
- Сегмент короче `minSpeechDuration` отбрасывается (`SpeechDiscarded`), сессия возвращается в `listening`.
- В `capturing` сегменты не отправляются, пока `VoiceSession` не в `listening`; в MVP при занятом turn worker сегмент отбрасывается (half-duplex: новые сегменты во время transcribing/thinking/speaking игнорируются, захват на время speaking приостановлен).

## STT и диалог

- Перед речевым turn'ом `voice/app` берёт активные `ProfileID` через `voice/ports.ActiveAudioProfiles` (адаптер над `settings/app`) и собирает `Transcriber`/`Synthesizer` соответствующими фабриками по этому `ProfileID`; смена профиля в настройках применяется к следующему turn, не выбранный профиль → `ErrNoActiveProfile` (ошибка turn'а, возврат в `listening`).
- Сегмент → `Transcriber.Transcribe(ctx, TranscribeRequest{Audio, Language, Prompt})`; пустой текст/ошибка → `TranscriptionFailed`, возврат в `listening`.
- Текст → `conversation/app.Service.SendMessage` для диалога сессии (создаётся при первом сегменте через `CreateConversation`). `VoiceSession.TranscriptReady` → `thinking`.
- `ReplyStream` читается до терминального события; дельты накапливаются и одновременно режутся на фразы `SentenceSplitter`: границы `.!?…` и перевод строки; для длинных фрагментов без границ — по запятой/пробелу с минимальной длиной ~40 символов; первая фраза отправляется в TTS как только накоплен terminus. При `ReplyFailed` — `ReplyFailed` сессии, возврат в `listening`.

## TTS и воспроизведение

- `Synthesizer.Synthesize` вызывается **последовательно** по фразам (адаптер может быть не потоковым); готовые `AudioClip` кладутся в ограниченную очередь воспроизведения (ёмкость 4–8 фраз). Когда очередь полна, TTS/чтение `ReplyStream` приостанавливаются — естественный backpressure, без неограниченной памяти.
- Аудио-конвейер приводит `AudioClip` (моно, частота движка, напр. 22,05/24 кГц) к частоте/каналам `PlaybackStream` (нативная частота устройства) тем же пакетом `internal/audio`.
- `PlaybackStream.Write` блокируется по заполнению буфера; `Drain` — по завершении последней фразы; затем `SpeakingFinished` → `listening` и возобновление захвата.
- Первое воспроизведение начинается после синтеза первой фразы; для коротких ответов задержка = STT + первый токен LLM + первый TTS. Перфузию TTS можно начинать параллельно чтению LLM (очередь фраз), но порядок воспроизведения строго последовательный.

## Отмена, ошибки, backpressure

- На `VoiceSession` один контекст `turnCtx` с `cancel`; `Stop`/ошибка/закрытие приложения отменяет его. Отмена проходит по цепочке: `PlaybackStream.Close` → TTS-воркер → `ReplyStream.Close` → `ChatStream.Close` → HTTP-запросы.
- Захват не блокируется на downstream: канал кадров маленький с отбрасыванием; канал сегментов ёмкостью 1; turn worker один. Ошибки адаптеров не роняют сессию: логируются (без текста пользователя/секретов), транслируются в событие/состояние UI и возвращают сессию в `listening`, кроме `Stop`.
- Все горутины принадлежат `voice/app.Service` и завершаются по `Stop`/`ctx`; утечек горутин не допускаем (проверяется тестами с fake-портами).

## Barge-in (future, не в MVP)

Целевое поведение: во время `speaking` захват продолжается; VAD обнаруживает речь пользователя → мгновенно отменяются TTS/воспроизведение и текущая генерация LLM, сессия переходит в `capturing`. Для этого потребуются:
- переход `speaking → capturing` в `VoiceSession` (метод `Interrupted`);
- разделение контекстов: контекст генерации и контекст воспроизведения отменяются независимо;
- эхоподавление/порог, чтобы голос ассистента из динамиков не триггерил VAD (в MVP этой проблемы нет, т.к. захват на паузе);
- возможно, `delivery: "steer"` для OpenCode-сессий (см. [integrations/opencode.md](../integrations/opencode.md)).

Решение о VAD/ONNX — [ADR-0004](../decisions/0004-audio-vad-onnx.md); тесты конвейера — [testing.md](../standards/testing.md).
