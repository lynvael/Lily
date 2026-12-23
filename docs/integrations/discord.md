# Интеграция Discord

Статус: черновик на согласование
Дата: 2026-12-23

Первый этап — **только текст**: входящие сообщения Discord мапятся на диалог Lily, ответ (LLM/OpenCode — в зависимости от привязки) отправляется обратно в канал. Голос Discord — later и не входит в MVP. Библиотека — `github.com/bwmarrin/discordgo` **v0.29.0** (последний релиз на 2026-12-23, опубликован 2025-05-24; проверено по GitHub Releases). Источник: <https://github.com/bwmarrin/discordgo>.

## Где живёт бот

Discord-бот работает в **server/headless** режиме (Wails server build: `go build -tags server`, см. [project-structure.md](../architecture/project-structure.md)): постоянный процесс с gateway-подключением, без окна и без локального аудио. Desktop-режим может включать интеграцию опционально, но это не основной сценарий.

Конфигурация интеграции (профиль/настройки):
- `enabled` (bool);
- `token_ref` — ссылка на секрет (`DISCORD_BOT_TOKEN` в env через `SecretResolver` в MVP); сам токен в конфиг-файл не пишется;
- `allowed_channels` — список ID каналов/тредов (и/или гильдий), где бот отвечает; пустой список = бот не отвечает (fail-closed);
- `reply_mode` — `final` (MVP) или `edit_stream` (future).

Один процесс — одна gateway-сессия discordgo; `Session.Open()` и переподключение — на стороне discordgo. Sharding в MVP не нужен.

## Текстовый поток и маппинг

1. `Session.AddHandler` на `MessageCreate`; игнорировать сообщения ботов (включая себя), пустой текст, каналы вне `allowed_channels`.
2. Ключ привязки: `externalRef = channelID` (канал, тред или DM-канал). `integrations/app` ищет `ChannelBinding{ChannelDiscord, externalRef}`; если нет — создаёт диалог через `conversation/app.CreateConversation` и сохраняет `ChannelBinding`. Итог: один Discord-канал ↔ один диалог Lily (история канала = история диалога).
3. Текст сообщения → `conversation/app.SendMessage` (или OpenCode-bridge, если так настроена привязка); чтение `ReplyStream` до терминального события.
4. MVP `reply_mode=final`: накопить полный текст и отправить после `ReplyDone`; длинные ответы резать на части ≤ 2000 символов (Discord-лимит), предпочтительно по переводу строки/пробелу; не отправлять пустые сообщения. `ReplyFailed` → короткое сообщение об ошибке (без внутренних деталей и секретов).
5. `edit_stream` (future): периодически редактировать одно сообщение с дельтой, throttling под rate limit Discord; в MVP не делаем, чтобы не усложнять и не ловить 429.

**Intents и права:**
- Нужны `IntentGuilds`, `IntentGuildMessages`, `IntentDirectMessages`, `IntentMessageContent`. `MessageContent` — privileged intent: включить в Discord Developer Portal (Bot → Privileged Gateway Intents). Без него текст сообщений в гильдиях приходит пустым.
- Минимальные права бота: View Channels, Send Messages, Read Message History (в тред-каналах — те же права); Administrator не выдавать.
- Бот работает только с allowlist каналов; DM — по решению владельца (включать `IntentDirectMessages` только при необходимости).

## Маппинг на домен

| Discord | Lily | Примечание |
|---|---|---|
| Канал/тред/DM-канал (`channelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: channelID}` | Уникальность `(channel, externalRef)` обеспечивает `integrations` |
| `MessageCreate.Content` | пользовательское сообщение в `Conversation` | Через `conversation/app` |
| Ответ Lily (текст) | `ChannelMessageSend` / `ChannelMessageSendComplex` | Разбивка по 2000 символов, MVP — одно финальное сообщение |
| Ошибка генерации | короткое сообщение об ошибке | Детали — в лог, не в Discord |

Данные Discord (автор, guildID, messageID) в домен не проникают; максимум — метаданные входящего события в `integrations/app`.

## Границы адаптера

- `adapters/integrations/discord`: обёртка над discordgo (создание `discordgo.Session`, intents, handlers, отправка/разбиение сообщений, маппинг `discordgo.Message` → `integrations` DTO), конфигурация через Functional Options (`WithSession`/`WithLogger`/...) для тестов. Импортирует discordgo только этот пакет.
- `integrations/app`: `ChannelService` — привязки, allowlist-политика (или политика в адаптере? — allowlist в app, чтобы единообразно тестировать), вызовы `conversation/app`, маршрутизация исходящих сообщений в `ChannelResponder`/адаптер.
- `conversation`/`voice` про Discord не знают. Голосовой ответ в Discord не отправляется в MVP.

## Тестирование

- Без реального Discord в CI: фейковый gateway/`ChannelResponder`, табличные тесты маппинга событий, allowlist, разбиения текста, обработки ошибок; `go test -race` для конкурентных handler'ов (discordgo вызывает handlers из goroutine).
- Контрактный smoke-тест — только вручную/в dev-окружении с тестовым ботом и тестовым сервером; токен через env, не в репозитории и не в логах.
- Детали подхода — [testing.md](../standards/testing.md).

## Голос Discord (later, вне MVP)

Проверенные ограничения:
- `discordgo` v0.29.0 предоставляет голосовой транспорт в `voice.go`: `OpusSend chan []byte` (исходящий **уже закодированный** Opus) и `OpusRecv chan *Packet` (входящий Opus). Кодек в библиотеку не входит; README отсылает к `dgvoice` и `dca` (обёртка над `ffmpeg`). Понадобятся Opus-энкодер/декодер (libopus через cgo) и, вероятно, ffmpeg, плюс ресемплинг 16 кГц ↔ 48 кГц и 20-мс кадры (960 сэмплов).
- **DAVE (E2EE)**: по официальному блогу Discord, с 1 марта 2026 клиенты обязаны поддерживать DAVE для участия в голосовых/видеозвонках; к началу марта 2026 миграция завершена, и E2EE по умолчанию включён для всех звонков (DMs, группы, голосовые каналы, Go Live; исключение — Stage-каналы). Анонс от 18 мая 2026 (<https://discord.com/blog/every-voice-and-video-call-on-discord-is-now-end-to-end-encrypted>) констатирует завершение миграции и удаление fallback на незашифрованные соединения; спецификация — <https://daveprotocol.com/>. В исходниках `discordgo` v0.29.0 (`voice.go`) поддержки DAVE нет — проверено 2026-12-23. Значит, голос на discordgo v0.29.0, скорее всего, не заработает без обновления библиотеки/внешнего DAVE-слоя.
- Решение по голосу принимать после проверки: появится ли DAVE в discordgo, либо переходить на другую библиотеку (например, disgo + GoDave) — отдельный ADR. До этого голос Discord не проектируем и не обещаем.

## Безопасность

- Токен — только из `SecretResolver` (env/keyring later), не логируется, не попадает в ошибки/UI; при утечке — ротация в Developer Portal.
- Принцип наименьших прав и allowlist каналов; бот игнорирует свои сообщения и сообщения других ботов.
- Тексты пользователей не пишутся в логи целиком (только метаданные/размеры); message content не включается в метрики.
- Не принимать вложения/команды в MVP; если включать — отдельно валидировать размеры/типы.
