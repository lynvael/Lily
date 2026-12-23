# Интеграция Discord

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Discord-интеграция включает **и текст, и голос**: без голоса интеграция не имеет смысла (решение владельца, [product-decisions.md](../product-decisions.md), п. 5). Текстовые сообщения мапятся на диалог Lily, ответ (LLM/OpenCode — в зависимости от привязки) отправляется обратно; в голосовом канале бот принимает речь пользователей (VAD → STT → диалог → TTS) и отвечает голосом. Голос Discord обязателен: с 1 марта 2026 E2EE (DAVE) обязателен для всех голосовых/видеозвонков, fallback на незашифрованные соединения удалён (анонс Discord от 18 мая 2026: <https://discord.com/blog/every-voice-and-video-call-on-discord-is-now-end-to-end-encrypted>, спецификация — <https://daveprotocol.com/>).

## Библиотеки

| Модуль | Версия | Роль |
|---|---|---|
| `github.com/disgoorg/disgo` | `v0.21.0` (2026-12-20) | REST + gateway + voice (connect/receive/send), DAVE-хук через `voice.WithDaveSessionCreateFunc(golibdave.NewSession)` |
| `github.com/disgoorg/godave/golibdave` | `v0.3.0` | CGO-биндинг `libdave` (реализация DAVE E2EE для disgo voice) |
| `github.com/kazzmir/opus-go` | `v1.7.1` | Opus encoder/decoder на чистом Go (транспилированный libopus, без cgo); PCM всегда 48 кГц |
| `github.com/gorilla/websocket` | `v1.5.3` | Транзитивно через disgo (gateway/voice websocket); напрямую в коде интеграции не используется |

Почему disgo: это выбранная библиотека с поддержкой DAVE и полным голосовым транспортом (REST+gateway+voice) в одном модуле; `libdave` — обязательный CGO-компонент (ставится скриптом из репозитория godave), Opus — чистый Go без отдельного ffmpeg. Версии и источники — [libraries.md](../standards/libraries.md).

## Где живёт бот

Discord-бот работает в **server/headless** режиме (Wails server build: `go build -tags server`, см. [project-structure.md](../architecture/project-structure.md)): постоянный процесс с gateway-подключением и голосовым транспортом, без окна и без локальных аудиоустройств. Голосовая часть требует CGO и `libdave` (сборка server с CGO); без cgo доступна только текстовая часть. Desktop-режим может включать интеграцию опционально, но это не основной сценарий.

Конфигурация интеграции (профиль/настройки через koanf, не в домене):
- `enabled` (bool);
- `token_ref` — ссылка на секрет (`DISCORD_BOT_TOKEN` в `.env`/env через `SecretResolver`); сам токен в конфиг-файл не пишется;
- `allowed_channels` — список ID текстовых каналов/тредов, где бот отвечает; пустой список = бот не отвечает в тексте (fail-closed);
- `voice_channels` — список пар `{guild_id, channel_id}` голосовых каналов, куда бот входит при старте и выходит при остановке; пустой список = голос выключен (fail-closed); каналы вне списка бот не посещает;
- `reply_mode` — `final` (MVP) или `edit_stream` (future).

Один процесс — одна gateway-сессия disgo; переподключение gateway — на стороне disgo. Sharding в MVP не нужен. Бот игнорирует собственные сообщения/аудио и сообщения других ботов.

## Текстовый поток и маппинг

1. Gateway handler на `MessageCreate`; игнорировать сообщения ботов (включая себя), пустой текст, каналы вне `allowed_channels`.
2. Ключ привязки: `externalRef = channelID` (канал, тред или DM-канал). `integrations/app` ищет `ChannelBinding{ChannelDiscord, externalRef}`; если нет — создаёт диалог через `conversation/app.CreateConversation` и сохраняет `ChannelBinding` (SQLite, [persistence.md](../architecture/persistence.md)). Итог: один Discord-канал ↔ один диалог Lily (история канала = история диалога).
3. Текст сообщения → `conversation/app.SendMessage` (или OpenCode-bridge, если так настроена привязка); чтение `ReplyStream` до терминального события.
4. MVP `reply_mode=final`: накопить полный текст и отправить после `ReplyDone`; длинные ответы резать на части ≤ 2000 символов (Discord-лимит), предпочтительно по переводу строки/пробелу; не отправлять пустые сообщения. `ReplyFailed` → короткое сообщение об ошибке (без внутренних деталей и секретов).
5. `edit_stream` (future): периодически редактировать одно сообщение с дельтой, throttling под rate limit Discord; в MVP не делаем, чтобы не усложнять и не ловить 429.

## Голосовой поток

Голос — полноценный сценарий, не «later». Конвейер симметричен локальному ([audio-pipeline.md](../architecture/audio-pipeline.md)), но транспорт — голосовой канал Discord и 48 кГц стерео на границе Discord.

**Подключение и DAVE:**
- При создании клиента: `gateway.WithIntents(...)` (см. ниже) и `bot.WithVoiceManagerConfigOpts(voice.WithDaveSessionCreateFunc(golibdave.NewSession))` — DAVE-сессия создаётся на каждое голосовое соединение; MLS-обмен, ротация ключей и шифрование пакетов — на стороне disgo+libdave, свой криптокод не пишем.
- Вход: `client.VoiceManager.CreateConn(guildID)` → `conn.Open(ctx, channelID, false, false)`; `conn.SetSpeaking(ctx, voice.SpeakingFlagMicrophone)` при передаче аудио. Выход: `conn.Close(ctx)`.
- Приём и передача кадров: `conn.SetOpusFrameReceiver(handler)` — disgo отдаёт **уже расшифрованные DAVE** Opus-пакеты с `userID` (`ReceiveOpusFrame(userID, packet)`); `conn.SetOpusFrameProvider(provider)` — disgo берёт Opus-кадры для отправки и сам шифрует их DAVE (`ProvideOpusFrame() ([]byte, error)`). Формат пакета — Opus 48 кГц стерео, кадр 20 мс (960 сэмплов на канал).

**Приём (Discord → диалог):**
1. `OpusFrameReceiver` фильтрует бота/ботов и пользователей вне разрешённых голосовых каналов; пакеты раскладываются по per-user буферам (SSRC/userID → пользователь).
2. `opus-go` decoder: Opus 48 кГц стерео → PCM s16le, конвертация в float32.
3. `internal/audio`: downmix в моно и ресемплинг 48→16 кГц; нарезка на кадры по 512 сэмплов (32 мс).
4. Silero VAD (тот же адаптер, что и для локального голоса) и сегментатор; `SpeechSegment` 16 кГц моно → STT → `conversation/app` (привязка `externalRef = voiceChannelID`; один голосовой канал ↔ один диалог).
5. Turn worker сериализует реплики (одна активная генерация на диалог); в half-duplex (по умолчанию) сегменты во время `speaking` отбрасываются, чтобы бот не отвечал сам себе и не перебивал сам себя. Несколько говорящих в канале обрабатываются по очереди; порядок — по времени окончания сегмента.

**Передача (диалог → Discord):**
1. Ответ LLM → `SentenceSplitter` → TTS (`Synthesizer`, включая `omnivoice`/`openai` по активному профилю) → `AudioClip`.
2. `internal/audio`: ресемплинг из частоты движка в 48 кГц стерео (дублирование моно в два канала), нарезка на 20-мс кадры (960 сэмплов на канал).
3. `opus-go` encoder: PCM → Opus-пакет на кадр; ограниченная очередь кадров (backpressure; при пустой очереди провайдер отдаёт Opus-кадр тишины, чтобы поток не рвался) → `OpusFrameProvider` → DAVE encrypt (disgo) → отправка в канал.
4. Порядок воспроизведения строго последовательный; `Stop`/ошибка отменяет TTS, очередь и закрывает соединение только по явному `Close`/остановке бота.

**Lily не сохраняет аудио** (ограниченные буферы в памяти; временный спул в Temp — опциональный future-механизм, [audio-pipeline.md](../architecture/audio-pipeline.md)).

## Маппинг на домен

| Discord | Lily | Примечание |
|---|---|---|
| Текстовый канал/тред/DM (`channelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: channelID}` | Уникальность `(channel, externalRef)` обеспечивает репозиторий |
| Голосовой канал (`voiceChannelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: voiceChannelID}` | Отдельная привязка; история голосового канала = история диалога |
| `MessageCreate.Content` | пользовательское сообщение в `Conversation` | Через `conversation/app` |
| Распознанная речь пользователя | пользовательское сообщение в `Conversation` | Через `conversation/app` после STT |
| Ответ Lily (текст) | `ChannelMessageSend` | Разбивка по 2000 символов, MVP — одно финальное сообщение |
| Ответ Lily (голос) | Opus-кадры через `OpusFrameProvider` | TTS → 48 кГц стерео → Opus 20 мс → DAVE |
| Ошибка генерации/STT/TTS | короткое сообщение об ошибке в тексте/логе | Детали — в лог, не в Discord |

Данные Discord (автор, guildID, messageID, SSRC) в домен не проникают; максимум — метаданные входящего события в `integrations/app`.

## Intents и права

- **Intents**: `gateway.IntentGuilds`, `gateway.IntentGuildMessages`, `gateway.IntentGuildVoiceStates` (обязателен для voice state/voice server updates), `gateway.IntentMessageContent` (privileged: включить в Discord Developer Portal → Bot → Privileged Gateway Intents; без него текст в гильдиях приходит пустым), `gateway.IntentDirectMessages` — только если DM включены осознанно.
- **Минимальные права бота**: View Channels, Send Messages, Read Message History, Connect, Speak (в тред-каналах — те же права). Administrator не выдавать.
- Бот работает только с allowlist текстовых и голосовых каналов; каналы/гильдии вне allowlist игнорируются (fail-closed). Вложение голоса в чужие каналы и смена канала без перезапуска/настройки не выполняются.

## Границы адаптера

- `adapters/integrations/discord`: обёртка над disgo (создание клиента, intents, voice state, handlers, allowlist-фильтры, отправка/разбиение текста), голосовой мост (Opus-кодеки `opus-go`, `golibdave`, ресемплинг через `internal/audio`, VAD/STT/TTS-вызовы через порты), маппинг событий в собственные DTO интеграции. Конфигурация через Functional Options (`WithClient`/`WithVoiceTransport`/`WithLogger`/...) для тестов. Импортирует disgo/golibdave/opus-go только этот пакет; `conversation`/`voice` про Discord не знают.
- `integrations/app`: `ChannelService` — привязки, allowlist-политика, вызовы `conversation/app`, маршрутизация исходящих сообщений в `ChannelResponder`/адаптер.
- Голосовой конвейер переиспользует `voice/ports` (`Transcriber`, `Synthesizer`, `VoiceActivityDetector`) и `internal/audio`; отдельная реализация STT/TTS для Discord не создаётся.

## Платформенные ограничения (Windows-first)

- `golibdave` требует **CGO** и динамически линкуется с `libdave`; на Windows нужен MinGW и установленная `libdave` (DLL должны находиться рядом с бинарником или в `PATH`).
- Установка `libdave` на Windows (PowerShell, из каталога скриптов godave):
  `Set-ExecutionPolicy RemoteSigned -Scope Process; .\libdave_install.ps1 <version>`
  Версию брать из `libdave/release.txt` тега `godave` v0.3.0 — **v1.1.0** (в README master примеры показывают v1.3.0; ориентироваться на `release.txt` установленной версии). При обновлении godave с изменением minor `libdave` может потребоваться переустановка.
- `kazzmir/opus-go` — чистый Go (транспилированный libopus), без cgo и без ffmpeg; требует Go 1.27+ (в проекте 1.27.5).
- Linux — позже: `libdave_install.sh` из godave; macOS не приоритет.
- `libdave` и нативные библиотеки в репозиторий не коммитятся: установка/упаковка на этапе сборки (`.gitignore`).

## Тестирование

- Без реального Discord в CI: голосовой конвейер тестируется через фейковый транспорт (fake `OpusFrameReceiver`/`OpusFrameProvider`, fake voice connection) и фейковый DAVE-слой; проверяются: маршрутизация по `userID`, игнор бота, декодирование/кодирование Opus (`opus-go` roundtrip на фикстурах), ресемплинг 48↔16 кГц, VAD-сегментация с fake VAD, ограниченная очередь и кадры тишины, отмена/остановка.
- Gateway/REST-маппинг — табличные тесты на фейковых событиях и `httptest`/инъецируемом HTTP-клиенте; allowlist, разбиение текста >2000, обработка ошибок; `go test -race` для конкурентных handler'ов и voice-буферов.
- `libdave`/CGO-часть в обычном `go test ./...` не требует реального голосового подключения; контрактный smoke — только вручную/в dev-окружении с тестовым ботом и тестовым сервером (токен через env, не в репозитории и не в логах).
- Никаких реальных gateway-соединений и голосовых UDP-пакетов в CI. Детали подхода — [testing.md](../standards/testing.md).

## Безопасность

- Токен — только из `SecretResolver` (env/`.env`; future — OS keyring), не логируется, не попадает в ошибки/UI; при утечке — ротация в Developer Portal.
- Принцип наименьших прав и allowlist каналов (текст и голос); бот игнорирует свои сообщения/аудио и других ботов. DM по умолчанию выключены.
- Тексты пользователей и транскрипты голоса не пишутся в логи целиком (только метаданные/размеры); message content не включается в метрики. Аудио не сохраняется (ограниченные буферы; временный спул в Temp — только future и с шифрованием/удалением, [audio-pipeline.md](../architecture/audio-pipeline.md)).
- DAVE включён всегда (обязателен Discord); свои ключи/сессии не экспортируются и не логируются.
- Не принимать вложения/команды в MVP; если включать — отдельно валидировать размеры/типы.
