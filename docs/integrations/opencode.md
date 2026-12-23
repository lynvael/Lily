# Интеграция OpenCode

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Lily выступает **клиентом** HTTP API OpenCode: привязывает диалог Lily к сессии OpenCode, отправляет пользовательский текст как prompt и собирает ответ агента из потока событий. OpenCode — не LLM-движок Lily: у него свои сессии, модели, инструменты и разрешения, поэтому это отдельный адаптер и supporting-контекст `integrations`, а не `ChatModel` ([engines.md](../architecture/engines.md)).

Источники (проверено 2026-12-23):
- API reference: <https://opencode.ai/docs/build/api> (OpenAPI: <https://opencode.ai/docs/openapi.json>)
- Client guide (SSE, headers, service discovery): <https://opencode.ai/docs/build/client.md>
- CLI/сервис: <https://opencode.ai/docs/cli.md>

Статус API в документации: **Experimental HttpApi** (`info.version: 0.0.1`, «Experimental HttpApi surface for selected instance routes»; 214 операций / 628 схем в OpenAPI). Контракт может меняться между версиями OpenCode.

## Референс claudian

Референс — Obsidian-плагин [YishenTu/claudian](https://github.com/YishenTu/claudian) (поддерживает OpenCode среди агентов; изучено 2026-12-23 по shallow-клону `main`). Код не копируем — только паттерны и подтверждённые пути/поля API.

| Тема | Что делает claudian | Пути в репозитории claudian | Вывод для Lily |
|---|---|---|---|
| Версия | Поддерживает только OpenCode v2; v1 явно отвергается (`Unsupported OpenCode version`), проверка — через `--version` | `src/providers/opencode/runtime/OpencodeVersion.ts` | При подключении проверять `GET /api/info`/версию; фиксировать мажор 2.x; при несовпадении — понятная ошибка |
| Запуск и auth | Сам запускает `opencode serve --stdio --hostname 127.0.0.1 --port 0` с `OPENCODE_PASSWORD` (случайный base64url); заголовок `Authorization: Basic base64("opencode:"+password)`; endpoint читает из JSON-строки готовности в stdout; в каждый запрос добавляет `location[directory]=cwd` | `src/providers/opencode/http/OpencodeHTTPClient.ts`, `runtime/OpencodeCLILaunch.ts` | Подтверждает схему Basic `opencode:<password>` и `location[directory]`; Lily в MVP подключается к внешнему серверу — схему его auth (Bearer pairing-токен vs Basic) всё ещё нужно проверить на живом сервере |
| События | `GET /api/event` SSE, ждёт `server.connected` с таймаутом; разбирает `{type, data}`; при обрыве потока не делает тихий ретрай, а явно фейлит и перечитывает нативную историю; multi-line `data`, лимит размера события | `http/OpencodeHTTPClient.ts` (класс `OpencodeSSEDecoder`) | Та же модель у Lily: live-only поток, обрыв → сверка через REST, без «зависших» turn'ов |
| История и resync | Читает `/api/session/{id}/message?limit=&cursor=&order=asc\|desc` курсорами (макс. 200 на страницу; обратный порядок — от свежих с растущим размером страницы); проверяет отсутствие повторного курсора; сообщения собирает из `info`+`parts` | `http/OpencodeHTTPHistory.ts`, `history/OpencodeHistoryStore.ts` | Для сверки после reconnect брать страницы назад от хвоста; дедуплицировать по ID сообщений/ординалу |
| Каталог моделей | Читает `/api/model` (только `enabled`) и `/api/provider`; пустой каталог может наполняться до ~60 с после готовности сервера — поллит с дедлайном; `/api/integration` как readiness-проба | `http/OpencodeNativeModelCatalog.ts`, `http/OpencodeServerService.ts` (`waitForActivation`) | Не считать пустой каталог ошибкой сразу; ограниченный поллинг с таймаутом |
| Prompt и очередь | `POST /api/session/{id}/prompt` с `id` (идемпотентность) и `delivery: 'steer'` для вставки в inbox; `POST .../command`, `.../compact`; ждёт подтверждения admission и границы пользовательского сообщения; recall неотданного steer — `DELETE /api/session/{id}/inbox/{id}` | `execution/OpencodeHTTPSessionKernel.ts` | Подтверждает семантику `id`+`steer` и то, что `POST /prompt` возвращает факт постановки в очередь; recall inbox — задел на barge-in |
| Прерывание | `POST /api/session/{id}/interrupt?resume=false`; ждёт `session.execution.interrupted`; отменённый prompt остаётся в нативной истории | `execution/OpencodeHTTPSessionKernel.ts` | Использовать `?resume=false`; после interrupt сверять сообщения |
| Разрешения и формы | `permission.asked` → `POST /api/session/{sessionID}/permission/{id}/reply` `{decision: 'once'\|...}`; `form.created` → `POST .../form/{id}/reply` `{answer}` или `DELETE`; pending-формы при открытии сессии — `GET /api/form`; режимы `normal` (ask) и `yolo` (авто-`once`); `permission.replied`/`form.replied` закрывают ожидание | `execution/OpencodeHTTPSessionKernel.ts` (`interact`), `http/OpencodeHTTPForms.ts`, `permissionModes.ts` | В MVP Lily не авто-подтверждает разрешения; политику и ответы на permission/form заложить через порт взаимодействия |
| Сессии и персистентность | Создание `POST /api/session` (с `location.directory`, `agent`), resume — `GET /api/session/{id}` (404 → missing); эфемерные сессии удаляются `DELETE /api/session/{id}` при disposed; привязка к `OPENCODE_DB` (разные БД — разные процессы сервера) | `execution/OpencodeSessionPersistence.ts`, `runtime/OpencodeBindingDatabase.ts` | Сессия — источник истины для истории; удалять только созданные Lily эфемерные сессии |
| Настройки/профили | Провайдер-конфиг (CLI path по хостам, env, алиасы/видимые модели, thinking); профили (модель+effort+permission mode+prompt) — отдельная фича плагина в `.claudian/profiles/<id>.json` | `config.ts`, `settings.ts`, `src/app/profiles/*`, `docs/profiles.md` | Профили Lily (модель/движок/endpoint/секрет) хранятся в конфиге Lily, а не в OpenCode; не смешивать |

Ссылка: <https://github.com/YishenTu/claudian>. Особенно полезны `src/providers/opencode/AGENTS.md` (ограничения OpenCode v2), `http/OpencodeHTTPClient.ts` (SSE/auth/stdio-launch), `execution/OpencodeHTTPSessionKernel.ts` (события, inbox, permissions), `http/OpencodeHTTPHistory.ts` (курсорная история).

## Проверенные эндпоинты (OpenCode 2.x HttpApi)

| Назначение | Метод и путь | Тело/ответ (по OpenAPI) |
|---|---|---|
| Информация о сервере | `GET /api/info` | `ServerInfo`: `version`, `pid`, `hostname?`, `urls[]`, `paths.tmp`, `capabilities?` |
| Создать сессию | `POST /api/session` | Body: `id?`, `parentID?`, `title?`, `agent?`, `model?`, `location?`, `metadata?`, `permissions?`. Ответ `{ "data": Session.Info }`; повтор с тем же `id` идемпотентен; `location` по умолчанию — рабочая директория сервера |
| Список/получить/удалить | `GET /api/session`, `GET/DELETE /api/session/{sessionID}` | `SessionsResponse` (`data[]`, `cursor`) / `Session.Info` |
| Отправить prompt | `POST /api/session/{sessionID}/prompt` | Body: `text` (обязателен), `id?` (идемпотентность), `files?`, `agents?`, `skills?`, `metadata?`, `delivery?` (`"steer"`\|`"queue"`), `resume?`. Ответ `{ "data": Session.Inbox.User }`. **Возвращается после постановки в очередь, не после завершения агента** |
| Сообщения сессии | `GET /api/session/{sessionID}/message`, `GET .../message/{messageID}` | Для чтения финального ответа/сверки после реконнекта. Пагинация курсором: `limit` (≤ 200), `cursor`, `order=asc\|desc` (подтверждено референсом claudian) |
| Прервать выполнение | `POST /api/session/{sessionID}/interrupt` | Остановка текущего выполнения |
| Дождаться завершения | `POST /api/experimental/session/{sessionID}/wait` | Экспериментальный путь; альтернатива — события |
| События | `GET /api/event?types=...` | `text/event-stream`; поле `data` — `V2EventEncoded` (JSON-строка события) |

Ключевые факты по событиям (из OpenAPI/клиентского гайда):
- Поток **live-only**: без replay и `Last-Event-ID`; события за время разрыва теряются, медленный потребитель приводит к переполнению и разрыву потока. При переподключении поздний подписчик получает только `server.connected` — состояние нужно сверять через REST.
- Сервер фильтрует по `types` (например, `session.text.delta`, `session.text.ended`, `session.execution.started|succeeded|failed|interrupted`, `session.idle`, `server.connected`), но **не по сессии** — фильтрация по `sessionID` на стороне Lily. Клиентский гайд также предупреждает: буферизовать события до медленной обработки.
- Полезные события: `session.text.delta` → `data: { sessionID, assistantMessageID, ordinal, delta }`; `session.text.started/ended`; `session.execution.*`; `session.idle`.
- ID сообщений OpenCode: `Session.Message.ID` соответствует `^msg_`; ID сессий — `Session.ID`.

**Аутентификация и запуск (схема внешнего сервера требует проверки на живом сервере):**
- Официальные docs упоминают `OPENCODE_PASSWORD` и pairing flow: `POST /api/pair` → `{code, expires_in}`; `GET /auth/connect/{code}` для JSON-запроса возвращает `{token}`, который используется как пароль. Клиентский пример передаёт заголовок `authorization: Bearer <token>`.
- Референс claudian для **самозапущенного** сервера подтверждает: `OPENCODE_PASSWORD` + `Authorization: Basic base64("opencode:"+password)` и `location[directory]` в query (см. раздел выше). Для **внешнего** сервера Lily точная схема (Bearer pairing-токен vs Basic с логином `opencode`, поведение при `401`) официально не зафиксирована однозначно — **проверить перед реализацией** и покрыть контрактным тестом.
- В OpenCode 2.x по умолчанию работает общий фоновый сервис (`opencode serve --service`, `--server http://localhost:4096`); без `OPENCODE_PASSWORD` пароль генерируется при каждом старте.
- Lily не запускает и не останавливает сервер OpenCode в MVP: пользователь задаёт `endpoint` и `secret_ref` в профиле/настройках интеграции. Биндить сервер только на localhost; наружу не публиковать. Путь сессии/каталога (`location`) задаётся настройкой интеграции.

## Маппинг на домен

| Lily | OpenCode | Примечание |
|---|---|---|
| `Conversation` ↔ сессия | `sessionID` | Хранится в `ChannelBinding{Channel: "opencode", ExternalRef: sessionID, ConversationID}`. Сессия создаётся лениво при первом сообщении либо привязывается к существующей |
| Пользовательское сообщение | `prompt.text` | `BeginExternalTurn` создаёт user-сообщение и pending-ответ в `Conversation`; затем `POST .../prompt`. В референсе claudian `id` генерируется клиентом (формат `msg_...`) и передаётся в `prompt` для идемпотентности — использовать тот же подход |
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
4. **Аутентификация**: для внешнего сервера схема заголовка (Bearer pairing-токен vs Basic `opencode:<password>`) и поведение при `401` остаются **требующими проверки**; хранить пароль/токен только через `SecretResolver`; не логировать.
5. **Разрешения и инструменты**: OpenCode может запрашивать `permission.asked` и выполнять команды/менять файлы. Нужна политика: MVP — не авто-подтверждать разрешения (создавать сессии с ограниченным `permissions` ruleset или игнорировать запросы до решения владельца), не отправлять события permission как текст пользователю. Формат ответа (как в claudian): `POST /api/session/{sessionID}/permission/{id}/reply` с `{decision: "once"|...}`, формы — `.../form/{id}/reply` / `DELETE`.
6. **Владение сервером**: кто запускает OpenCode и на какой директории (`location`) — открытый вопрос; в MVP внешний сервер.
7. **Идемпотентность**: клиентский `id` (`msg_...`) передаётся в `prompt`; повтор с тем же `id` безопасен (подтверждено референсом claudian), `409` при переиспользовании ID — обрабатывать как конфликт; покрыть контрактным тестом.
8. **Совместимость событий**: payload'ы `session.text.delta/ended`, `session.execution.*` сверить с тестовым сервером и закрепить golden-фикстурами (схемы OpenAPI — основной источник; при расхождении — баг адаптера/версии).

Перед кодом: зафиксировать тестовый стенд (Docker/локальный OpenCode), снять golden-фикстуры SSE и REST-ответов, оформить контрактные тесты адаптера (`httptest` + записанные фикстуры, см. [testing.md](../standards/testing.md)).
