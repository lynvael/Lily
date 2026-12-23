# Интеграция OpenCode

Статус: черновик на согласование
Дата: 2026-12-23

Lily выступает **клиентом** HTTP API OpenCode: привязывает диалог Lily к сессии OpenCode, отправляет пользовательский текст как prompt и собирает ответ агента из потока событий. OpenCode — не LLM-движок Lily: у него свои сессии, модели, инструменты и разрешения, поэтому это отдельный адаптер и supporting-контекст `integrations`, а не `ChatModel` ([engines.md](../architecture/engines.md)).

Источники (проверено 2026-12-23):
- API reference: <https://opencode.ai/docs/build/api> (OpenAPI: <https://opencode.ai/docs/openapi.json>)
- Client guide (SSE, headers, service discovery): <https://opencode.ai/docs/build/client.md>
- CLI/сервис: <https://opencode.ai/docs/cli.md>

Статус API в документации: **Experimental HttpApi** (`info.version: 0.0.1`, «Experimental HttpApi surface for selected instance routes»; 214 операций / 628 схем в OpenAPI). Контракт может меняться между версиями OpenCode.

## Проверенные эндпоинты (OpenCode 2.x HttpApi)

| Назначение | Метод и путь | Тело/ответ (по OpenAPI) |
|---|---|---|
| Информация о сервере | `GET /api/info` | `ServerInfo`: `version`, `pid`, `hostname?`, `urls[]`, `paths.tmp`, `capabilities?` |
| Создать сессию | `POST /api/session` | Body: `id?`, `parentID?`, `title?`, `agent?`, `model?`, `location?`, `metadata?`, `permissions?`. Ответ `{ "data": Session.Info }`; повтор с тем же `id` идемпотентен; `location` по умолчанию — рабочая директория сервера |
| Список/получить/удалить | `GET /api/session`, `GET/DELETE /api/session/{sessionID}` | `SessionsResponse` (`data[]`, `cursor`) / `Session.Info` |
| Отправить prompt | `POST /api/session/{sessionID}/prompt` | Body: `text` (обязателен), `id?` (идемпотентность), `files?`, `agents?`, `skills?`, `metadata?`, `delivery?` (`"steer"`\|`"queue"`), `resume?`. Ответ `{ "data": Session.Inbox.User }`. **Возвращается после постановки в очередь, не после завершения агента** |
| Сообщения сессии | `GET /api/session/{sessionID}/message`, `GET .../message/{messageID}` | Для чтения финального ответа/сверки после реконнекта |
| Прервать выполнение | `POST /api/session/{sessionID}/interrupt` | Остановка текущего выполнения |
| Дождаться завершения | `POST /api/experimental/session/{sessionID}/wait` | Экспериментальный путь; альтернатива — события |
| События | `GET /api/event?types=...` | `text/event-stream`; поле `data` — `V2EventEncoded` (JSON-строка события) |

Ключевые факты по событиям (из OpenAPI/клиентского гайда):
- Поток **live-only**: без replay и `Last-Event-ID`; события за время разрыва теряются, медленный потребитель приводит к переполнению и разрыву потока. При переподключении поздний подписчик получает только `server.connected` — состояние нужно сверять через REST.
- Сервер фильтрует по `types` (например, `session.text.delta`, `session.text.ended`, `session.execution.started|succeeded|failed|interrupted`, `session.idle`, `server.connected`), но **не по сессии** — фильтрация по `sessionID` на стороне Lily. Клиентский гайд также предупреждает: буферизовать события до медленной обработки.
- Полезные события: `session.text.delta` → `data: { sessionID, assistantMessageID, ordinal, delta }`; `session.text.started/ended`; `session.execution.*`; `session.idle`.
- ID сообщений OpenCode: `Session.Message.ID` соответствует `^msg_`; ID сессий — `Session.ID`.

**Аутентификация и запуск (требует проверки на живом сервере):**
- Официальные docs упоминают `OPENCODE_PASSWORD` и pairing flow: `POST /api/pair` → `{code, expires_in}`; `GET /auth/connect/{code}` для JSON-запроса возвращает `{token}`, который используется как пароль. Клиентский пример передаёт заголовок `authorization: Bearer <token>`.
- В OpenCode 2.x по умолчанию работает общий фоновый сервис (`opencode serve --service`, `--server http://localhost:4096`); без `OPENCODE_PASSWORD` пароль генерируется при каждом старте. Точная схема HTTP-аутентификации (Bearer vs Basic с логином `opencode`) в официальных docs однозначно не зафиксирована — **проверить перед реализацией** и покрыть контрактным тестом.
- Lily не запускает и не останавливает сервер OpenCode в MVP: пользователь задаёт `endpoint` и `secret_ref` в профиле/настройках интеграции. Биндить сервер только на localhost; наружу не публиковать.

## Маппинг на домен

| Lily | OpenCode | Примечание |
|---|---|---|
| `Conversation` ↔ сессия | `sessionID` | Хранится в `ChannelBinding{Channel: "opencode", ExternalRef: sessionID, ConversationID}`. Сессия создаётся лениво при первом сообщении либо привязывается к существующей |
| Пользовательское сообщение | `prompt.text` | `BeginExternalTurn` создаёт user-сообщение и pending-ответ в `Conversation`; затем `POST .../prompt`. Если формат `id` совместим с `^msg_`, передаём детерминированный ID для идемпотентных ретраев; иначе `id` не передаём (проверить) |
| Дельта ответа | `session.text.delta` | `ExternalTurn.AppendDelta`; дедупликация по `(assistantMessageID, ordinal)`, события чужих сессий игнорируются |
| Завершение ответа | `session.text.ended` + `session.execution.succeeded` (или `session.idle` с `outcome: succeeded`) | Прочитать финальный текст через `GET /api/session/{id}/message/{messageID}` при расхождении/после реконнекта, затем `Complete` |
| Ошибка | `session.execution.failed` / `session.idle.outcome: failed` | `Fail(reason)`; текст ошибки — структурированный, без утечки секретов |
| Отмена | `POST /api/session/{sessionID}/interrupt` | `CancelGeneration`/`ExternalTurn.Cancel`; дождаться `session.execution.interrupted` |
| Инструменты, reasoning, permission-события | `session.tool.*`, `session.reasoning.*`, `permission.asked` | В MVP в текст ответа не попадают; reasoning игнорируется, tool-события можно показывать как статус в UI (future) |

Поток: `ui/integration_service` или входящее сообщение → `integrations/app` (привязка) → адаптер OpenCode (`prompt`, подписка на события) → `conversation/app.BeginExternalTurn`/`ExternalTurn` → дельты в UI/озвучку.

## Границы адаптера

- `adapters/integrations/opencode`: HTTP-клиент (base URL, auth-заголовок, таймауты), DTO и JSON-теги OpenAPI-схем, SSE-парсер (поля `id`, `event`, `data`; мультистроковый `data`), переподключение с backoff + `server.connected` как сигнал resync, преобразование в собственные типы интеграции. Никаких типов OpenAPI в domain/app.
- `integrations/app`: привязки, выбор/создание сессии, обработка входящих событий, маппинг на `ExternalTurn`, политика ретраев prompt (только при сетевой ошибке до ACK; повтор с тем же `id` безопасен), idempotency ключ.
- `Conversation`/`Voice` не знают про OpenCode; озвучка ответа OpenCode идёт тем же путём, что и обычный ответ (если диалог голосовой).

## Риски и что проверить перед реализацией

1. **Экспериментальность API**: пути и схемы могут поменяться. Проверять `GET /api/info` при подключении, фиксировать поддерживаемую мажорную версию OpenCode, при несовместимости — понятная ошибка в UI, а не тихий сбой. Проверить матрицу версий (OpenCode 1.x `/session/...` vs 2.x `/api/...`).
2. **SSE без replay**: обязательны переподключение и сверка состояния (`/message`, `/session`) после каждого разрыва; активные turn'ы не должны «зависать» — таймаут/сверка переводят их в `Fail`/`Cancel`.
3. **Асинхронность prompt**: ответ приходит только событиями/поллингом; нельзя считать возврат `POST /prompt` завершением.
4. **Аутентификация**: уточнить схему заголовка и поведение при `401`; хранить пароль/токен только через `SecretResolver`; не логировать.
5. **Разрешения и инструменты**: OpenCode может запрашивать `permission.asked` и выполнять команды/менять файлы. Нужна политика: MVP — не авто-подтверждать разрешения (создавать сессии с ограниченным `permissions` ruleset или игнорировать запросы до решения владельца), не отправлять события permission как текст пользователю.
6. **Владение сервером**: кто запускает OpenCode и на какой директории (`location`) — открытый вопрос; в MVP внешний сервер.
7. **Идемпотентность**: проверить формат `id` и что повтор prompt с тем же `id` возвращает исходный элемент; `409` при переиспользовании ID.
8. **Совместимость событий**: проверить реальные payload'ы `session.text.delta/ended`, `session.execution.*` на тестовом сервере (схемы OpenAPI — единственный источник; при расхождении — баг адаптера/версии).

Перед кодом: зафиксировать тестовый стенд (Docker/локальный OpenCode), снять golden-фикстуры SSE и REST-ответов, оформить контрактные тесты адаптера (`httptest` + записанные фикстуры, см. [testing.md](../standards/testing.md)).
