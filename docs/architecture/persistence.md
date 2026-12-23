# Хранение данных: SQLite

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Решение владельца: история диалогов и привязки каналов сразу хранятся в SQLite; in-memory MVP для истории отменён (закрывает пункт 3 [product-decisions.md](../product-decisions.md)). Стек: `github.com/jmoiron/sqlx` v1.4.0, драйвер `modernc.org/sqlite` v1.64.0 (pure Go, без CGO), миграции `github.com/pressly/goose/v3` v3.30.2 с embedded SQL; ORM не используется. Целевая ОС сейчас Windows, Linux — позже. Версии проверены по Go module proxy на 2026-12-23.

Один файл БД `lily.db` на каталог данных приложения; SQL в коде и миграциях — явный. Всё остальное хранение — вне БД (см. таблицу).

## Границы и владельцы

| Данные | Владелец | Порт | Где лежит |
|---|---|---|---|
| `Conversation`, `Message` | `conversation` | `conversation/ports.ConversationRepository` | SQLite: `conversations`, `messages` |
| `ChannelBinding` | `integrations` | `integrations/ports.ChannelBindingRepository` | SQLite: `channel_bindings` |
| `Settings`, `ModelProfile`, `GenerationParams` | `settings` | `settings/ports.SettingsStore` | JSON `adapters/settings/file` |
| Профили движков (`engines.Profile`) | `platform/config` | — | конфиг-файл |
| Секреты | — | `secrets.SecretResolver` | `.env`/env (future keyring) |
| `VoiceSession`, `SpeechSegment`, `Transcript` | `voice` | — | не персистятся |

Правила:
- `adapters/persistence/sqlite` — один адаптер на оба порта (общий файл, пул, PRAGMA, миграции). Импортирует только порты потребителей, их домены и stdlib/библиотеки; контексты адаптер не импортируют ([contexts.md](contexts.md), правила 2–5). Ссылки `ChannelBinding → ConversationID` — разрешённое rule-5 направление supporting → core.
- В composition root ([project-structure.md](project-structure.md), шаг 4) вместо `persistence/memory` создаётся `persistence/sqlite`: `sqlite.Open(ctx, dbPath)` → `db.Migrate(ctx)` → `sqlite.NewConversationRepository(db)` в `conversation/app`, `sqlite.NewChannelBindingRepository(db)` в `integrations/app`; `db.Close()` — в обратном порядке закрытия (после app-сервисов и UI). Путь вычисляет bootstrap/platform, адаптер путь не угадывает.
- In-memory реализации портов остаются только тестовыми заменами app-слоя ([testing.md](../standards/testing.md)); в продукте они не используются.
- Контракты — как в [ports.md](ports.md): `conversation/ports.ConversationRepository` (`Get`, `Save`, `Delete`, `List`, `ErrNotFound`) и `integrations/ports.ChannelBindingRepository` (`GetByRef`, `Save`, `Delete`, `ListByChannel`):

```go
// integrations/ports (ports.md)
type ChannelBindingRepository interface {
	GetByRef(ctx context.Context, channel domain.ChannelKind, externalRef string) (*domain.ChannelBinding, error)
	Save(ctx context.Context, b *domain.ChannelBinding) error
	Delete(ctx context.Context, id domain.BindingID) error
	ListByChannel(ctx context.Context, channel domain.ChannelKind) ([]domain.ChannelBinding, error)
}

var (
	ErrBindingNotFound = errors.New("binding not found")              // GetByRef/Delete: строки нет
	ErrBindingExists   = errors.New("channel binding already exists") // Save: пара (channel, external_ref) занята другим BindingID
)
```

- Проверка соответствия портам — compile-time в адаптере: `var _ convports.ConversationRepository = (*ConversationRepository)(nil)` и `var _ intports.ChannelBindingRepository = (*ChannelBindingRepository)(nil)`.
- Персистенция опирается на доменный API из [domain-model.md](domain-model.md):
  - геттеры сохранённых полей: `Conversation.CreatedAt()`/`UpdatedAt()`, `Message.CreatedAt()`/`UpdatedAt()`, `ChannelBinding.CreatedAt()`;
  - конструкторы восстановления без доменных событий: `RestoreConversation(id, title, createdAt, updatedAt, messages)`, `RestoreMessage(id, role, content, status, createdAt, updatedAt)`, `RestoreChannelBinding(id, channel, externalRef, convID, createdAt)` — валидируют ID/VO, заголовок, роли/статусы и инвариант «≤1 активной генерации»; `PullEvents` восстановленного агрегата пуст;
  - Репозиторий не собирает агрегат через `NewConversation`/мутаторы (`AppendUserMessage`, `BeginAssistantReply`, ...): это породило бы события и потребовало бы проигрывать переходы статусов, которых в БД нет.

Раскладка пакета:

```
adapters/persistence/sqlite/
├── db.go                       # Open, Close, DSN/PRAGMA, пул
├── migrate.go                  # //go:embed migrations/*.sql, goose
├── migrations/
│   └── 00001_init.sql          # схема из этого документа
├── conversation_repository.go  # ConversationRepository
├── binding_repository.go       # ChannelBindingRepository
├── errors.go                   # ErrCorruptData, маппинг ошибок
└── *_test.go
```

## Файл БД, подключение, PRAGMA

- **Путь**: Windows — `%APPDATA%\Lily\lily.db` (`os.UserConfigDir()` + `Lily`). Каталог создаётся при старте с `0o700`; файл создаёт SQLite при первом открытии (на Unix после создания — `0o600`, на Windows права наследуются от профиля). Linux позже: данные (не конфиг) — `$XDG_DATA_HOME/lily/` (`~/.local/share/lily/`); точный путь — при добавлении платформы.
- `Open(ctx, path)` создаёт каталог, открывает `sqlx.Open("sqlite", dsn)`, настраивает пул и делает `PingContext` (создаёт файл/соединение). Миграции — отдельным вызовом `Migrate(ctx)` (см. ниже), не внутри `Open`.

```go
type DB struct {
	sql *sqlx.DB
}

func Open(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("sqlite: create data dir: %w", err)
	}
	db, err := sqlx.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: ping %s: %w", path, err)
	}
	return &DB{sql: db}, nil
}

// DSN: параметры драйвера modernc.org/sqlite; pragma применяются на каждом новом соединении.
func dsn(path string) string {
	q := url.Values{}
	for _, p := range []string{
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"foreign_keys(1)",
		"synchronous(NORMAL)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	return path + "?" + q.Encode()
}
```

Путём с `?` в DSN не используем `file:` URI — незачем возиться с экранированием Windows-путей и буквы диска.

| Параметр | Значение | Область | Зачем |
|---|---|---|---|
| `_pragma=journal_mode(WAL)` | `WAL` | файл (persistent) | читатели не блокируют писателя; дешевле коммиты |
| `_pragma=synchronous(NORMAL)` | `NORMAL` | соединение | с WAL целостность при крахе процесса сохраняется; последние транзакции могут потеряться только при отказе ОС/питания — для истории чата приемлемо (строже — `FULL`) |
| `_pragma=foreign_keys(1)` | `1` | соединение | в SQLite FK по умолчанию выключены; `ON DELETE CASCADE` без этого не работает; DSN применяет pragma к каждому соединению пула |
| `_pragma=busy_timeout(5000)` | 5000 мс | соединение | ждать чужую блокировку (второй процесс, будущий пул читателей) вместо мгновенного `SQLITE_BUSY` |
| `_txlock=immediate` | `immediate` | соединение (DSN) | `BeginTx` сразу берёт write-lock: нет дедлока «deferred → upgrade» и внезапных `SQLITE_BUSY` при записи |

Пул: `MaxOpenConns(1)`, `MaxIdleConns(1)` (остальные параметры — по умолчанию). SQLite всё равно допускает одного писателя, а единственное соединение в пуле исключает `SQLITE_BUSY`/дедлоки внутри процесса и даёт строгий порядок операций. Цена — чтение ждёт завершения чужой записи; транзакции короткие (см. `Save`). Если профилирование покажет ожидания на чтении — развести на writer-пул (1 соединение) и reader-пул (N) к тому же файлу; WAL это позволяет, порты и SQL не меняются.

Транзакции:
- Внутри транзакции **нельзя** обращаться к `*sql.DB` (при пуле 1 это самоблокировка до отмены контекста). Все запросы шага идут через `tx`; внутренние хелперы принимают `sqlx.ExtContext` — его реализуют и `*sqlx.DB`, и `*sqlx.Tx`.
- Запись — `BeginTxx(ctx, nil)` → `BEGIN IMMEDIATE` (благодаря `_txlock=immediate`).
- Чтение — `BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})`: modernc для `ReadOnly` делает обычный `BEGIN` (WAL-снимок без write-lock), тогда как `nil` дал бы `IMMEDIATE`. Нужно для согласованности нескольких выборок (`Get` читает заголовок и сообщения).
- `ctx` передаётся во все `ExecContext`/`QueryContext`/`BeginTxx`; отмена прерывает ожидание, драйвер возвращает `ctx.Err()`.

## Схема (`migrations/00001_init.sql`)

```sql
-- +goose Up

CREATE TABLE conversations (
    id         TEXT    NOT NULL PRIMARY KEY, -- conv_<uuidv7>
    title      TEXT    NOT NULL,
    created_at INTEGER NOT NULL,             -- unix millis, UTC
    updated_at INTEGER NOT NULL              -- unix millis, UTC
) STRICT;

CREATE TABLE messages (
    id              TEXT    NOT NULL PRIMARY KEY, -- msg_<uuidv7>
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    position        INTEGER NOT NULL CHECK (position >= 0), -- индекс в Conversation.Messages()
    role            TEXT    NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content         TEXT    NOT NULL,
    status          TEXT    NOT NULL CHECK (status IN ('pending', 'streaming', 'completed', 'failed', 'cancelled')),
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE (conversation_id, position)
) STRICT;

CREATE TABLE channel_bindings (
    id              TEXT    NOT NULL PRIMARY KEY, -- bind_<uuidv7>
    channel         TEXT    NOT NULL CHECK (channel IN ('discord', 'opencode')),
    external_ref    TEXT    NOT NULL,
    conversation_id TEXT    NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    created_at      INTEGER NOT NULL,
    UNIQUE (channel, external_ref)
) STRICT;

CREATE INDEX idx_channel_bindings_conversation_id ON channel_bindings (conversation_id);

-- +goose Down

DROP INDEX IF EXISTS idx_channel_bindings_conversation_id;
DROP TABLE IF EXISTS channel_bindings;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
```

Решения:
- **ID — `TEXT` с префиксом** (`conv_`/`msg_`/`bind_` + UUIDv7), и это же первичный ключ. Значение доменного VO пишется как есть: без surrogate-ключей, без маппинга. Префикс читается в логах/дампах, UUIDv7 даёт грубую временную сортировку.
- **Время — `INTEGER`, unix-миллисекунды UTC** (`UnixMilli()` / `time.UnixMilli(ms).UTC()`): компактно, сортируемо, без таймзон и строкового парсинга. Точность — до миллисекунды: `Get` возвращает время, усечённое до мс; наносекунды `time.Time` не переживают круг Save→Get (тесты это учитывают, домену это не важно).
- **`position`** — явный порядок сообщений (0..n−1, по индексу среза `Messages()`), `UNIQUE (conversation_id, position)`: история append-only и не переупорядочивается, а порядок не должен зависеть от разрешения часов (`created_at` двух сообщений может совпасть). Этот же индекс с ведущим `conversation_id` обслуживает выборку сообщений и каскад FK — отдельный индекс по `conversation_id` не нужен.
- **`STRICT`** — запрещает класть строку в INTEGER-колонку; требует SQLite ≥ 3.37 (в `modernc.org/sqlite` v1.64.0 новее).
- **`CHECK` на enum-текст** (`role`, `status`, `channel`) — ошибка маппинга ловится при записи, а не при чтении. Цена: новое значение enum'а требует миграции с пересозданием таблицы (SQLite не умеет менять CHECK на месте). Enum'ы меняются редко — барьер осознанный. `title`/`external_ref` CHECK не ограничиваем: пустоту/длину проверяет домен при восстановлении.
- **Каскады.** `messages` — часть агрегата, каскад очевиден. Для `channel_bindings` каскад вынужденный: `conversation` не знает `integrations` (правило импортов), поэтому удаление диалога не может отвязать каналы на уровне app; `ON DELETE CASCADE` не оставляет привязок в никуда. Штатное снятие привязки — `integrations/app` через `Delete` порта (с событием `ChannelUnbound`); каскад — страховка и путь удаления диалога.
- **Без колонки `version` в MVP**: в процессе один писатель (пул 1) и `conversation/app` сериализует изменения диалога; межпроцессная конкуренция не поддерживается (см. риски). Оптимистичная блокировка (версия + compare-and-set в `Save`) — future и потребует изменения домена/порта.

Маппинг:

| SQLite | Домен | Примечание |
|---|---|---|
| `conversations.id` | `ConversationID` | TEXT как есть |
| `conversations.title` | `Conversation.Title()` | |
| `conversations.created_at` / `updated_at` | `Conversation.CreatedAt()` / `UpdatedAt()` | unix ms → `time.Time` UTC |
| `messages.id` | `MessageID` | |
| `messages.conversation_id` | `ConversationID` | связь агрегата |
| `messages.position` | индекс в `Conversation.Messages()` | при загрузке `ORDER BY position` |
| `messages.role` | `domain.Role` | `user`/`assistant`/`system` |
| `messages.content` | `Message.Text()` | |
| `messages.status` | `domain.MessageStatus` | `pending`/`streaming`/`completed`/`failed`/`cancelled` |
| `messages.created_at` / `updated_at` | `Message.CreatedAt()` / `UpdatedAt()` | |
| `channel_bindings.id` | `BindingID` | |
| `channel_bindings.channel` | `domain.ChannelKind` | `discord`/`opencode` |
| `channel_bindings.external_ref` | `ChannelBinding.ExternalRef()` | |
| `channel_bindings.conversation_id` | `ChannelBinding.ConversationID()` | |
| `channel_bindings.created_at` | `ChannelBinding.CreatedAt()` | |

Строки сканируются в плоские структуры с `int64`-временами; преобразование в `time.Time`/enum — вручную (без `_time_format`). Неизвестный текст в enum-колонке — ошибка (`ErrCorruptData`), а не «тихое» приведение. Причина `failed` не хранится: в домене она есть только в событии `AssistantReplyFailed`, в `Message` её нет.

## `ConversationRepository`

```sql
-- Get: заголовок
SELECT id, title, created_at, updated_at
FROM conversations
WHERE id = ?;

-- Get: сообщения в порядке агрегата
SELECT id, position, role, content, status, created_at, updated_at
FROM messages
WHERE conversation_id = ?
ORDER BY position;
```

- `Get` выполняет обе выборки в одной read-only транзакции (снимок). `sql.ErrNoRows` на заголовке → `ports.ErrNotFound` (обёрнут: `fmt.Errorf("sqlite: get conversation %s: %w", id, ports.ErrNotFound)`). Ноль сообщений — валидный пустой диалог.
- Восстановление: строки сообщений → `domain.RestoreMessage(...)`, затем агрегат — `domain.RestoreConversation(id, title, createdAt, updatedAt, messages)` ([domain-model.md](domain-model.md)). Конструкторы валидируют ID/заголовок, известные роль/статус и «≤1 активной генерации», событий не порождают. Дополнительно репозиторий проверяет времена (`updated_at >= created_at`; иначе `ErrCorruptData`). Диалог с активной генерацией восстанавливается как есть — политика «что делать с зависшими `pending`/`streaming` после краха» принадлежит `conversation/app`, не репозиторию.
- Повреждённые записи **не пропускаются молча**: любая нечитаемая строка/невалидный домен → `sqlite.ErrCorruptData`, обёрнутая вместе с доменной ошибкой (двойной `%w`), без частично восстановленного агрегата. Иначе потеря сообщения выглядела бы как успешная загрузка.

`Save` — одна immediate-транзакция:

```go
func (r *ConversationRepository) Save(ctx context.Context, c *domain.Conversation) error {
	tx, err := r.db.sql.BeginTxx(ctx, nil) // BEGIN IMMEDIATE
	if err != nil {
		return fmt.Errorf("sqlite: begin save %s: %w", c.ID(), err)
	}
	defer func() { _ = tx.Rollback() }() // после Commit — sql.ErrTxDone, игнорируем

	// 1) upsert заголовка, 2) upsert сообщений по индексу среза, 3) delete отсутствующих
	if err := upsertConversation(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := syncMessages(ctx, tx, c); err != nil {
		return fmt.Errorf("sqlite: save conversation %s: %w", c.ID(), err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit save %s: %w", c.ID(), err)
	}
	return nil
}
```

Стратегия — **upsert + удаление отсутствующих** (не «удалить всё и вставить заново»): переписывание всей истории на каждый `Save` раздувало бы WAL и работу, а upsert с условием по изменённым колонкам переписывает только изменившиеся строки.

```sql
-- заголовок: created_at пишется только при вставке
INSERT INTO conversations (id, title, created_at, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    title      = excluded.title,
    updated_at = excluded.updated_at
WHERE conversations.title      <> excluded.title
   OR conversations.updated_at <> excluded.updated_at;

-- сообщение (position = индекс среза; батч — NamedExecContext по срезу строк)
INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    conversation_id = excluded.conversation_id,
    position        = excluded.position,
    content         = excluded.content,
    status          = excluded.status,
    created_at      = excluded.created_at,
    updated_at      = excluded.updated_at
WHERE messages.conversation_id <> excluded.conversation_id
   OR messages.position        <> excluded.position
   OR messages.content         <> excluded.content
   OR messages.status          <> excluded.status
   OR messages.created_at      <> excluded.created_at
   OR messages.updated_at      <> excluded.updated_at;

-- удаление сообщений, которых больше нет в срезе (домен сообщения не удаляет; защита от рассинхрона)
DELETE FROM messages
WHERE conversation_id = ?
  AND id NOT IN (?, ?, ...);   -- sqlx.In; если сообщений нет — без NOT IN
```

Из-за условия `WHERE` у `DO UPDATE` неизменённые сообщения не переписываются: `Save` после дельты стрима трогает 1 строку сообщения и строку заголовка, остальные лишь сравниваются. Это не общий diff, а дёшево для агрегата в десятки–сотни сообщений.

Ограничения стратегии (осознанные):
- `position` стабильны: история append-only. Если когда-нибудь появится переупорядочивание — в той же транзакции сначала удалить строки диалога, потом вставить заново (иначе `UNIQUE (conversation_id, position)` может нарушиться на промежуточном шаге).
- `Save` идемпотентен для агрегата; конкурентные `Save` одного диалога не поддерживаются — last-write-wins, сериализует `conversation/app`.
- Один `Save` = один атомарный коммит: «агрегат сохранён целиком или не изменён».

```sql
-- Delete: один оператор атомарен; сообщения и привязки уходят каскадом
DELETE FROM conversations WHERE id = ?;
```

`Delete` отсутствующего диалога → `ports.ErrNotFound` (`RowsAffected() == 0`). Каскад удаляет и `channel_bindings` без события `ChannelUnbound`.

```sql
-- List: сводки, свежие сверху; детерминированный tie-break
SELECT id, title, updated_at
FROM conversations
ORDER BY updated_at DESC, id DESC;
```

- Возвращает `[]ports.ConversationSummary`; при пустой таблице — пустой не-nil срез.
- Пагинации нет: порт `List(ctx)` не принимает limit, а локальная история MVP — сотни диалогов. Сортировка по `updated_at` идёт без индекса (скан + сортировка маленькой таблицы). Когда история вырастет — добавить в порт limit/курсор и индекс `conversations (updated_at DESC, id DESC)`; это осознанное изменение контракта, не заранее.

## `ChannelBindingRepository`

```sql
-- GetByRef (обслуживается UNIQUE (channel, external_ref))
SELECT id, channel, external_ref, conversation_id, created_at
FROM channel_bindings
WHERE channel = ? AND external_ref = ?;

-- Save, шаг 1: проверка пары в той же immediate-транзакции
SELECT id FROM channel_bindings WHERE channel = ? AND external_ref = ?;

-- Save, шаг 2: только вставка — привязка неизменяема, перепривязка = новая привязка
INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at)
VALUES (?, ?, ?, ?, ?);

-- Delete
DELETE FROM channel_bindings WHERE id = ?;

-- ListByChannel (ORDER BY для детерминированного результата; отбор — по индексу UNIQUE)
SELECT id, channel, external_ref, conversation_id, created_at
FROM channel_bindings
WHERE channel = ?
ORDER BY created_at, id;
```

Семантика:
- `GetByRef` не нашла → `integrations/ports.ErrBindingNotFound`. Восстановление — через `domain.RestoreChannelBinding(...)` (без событий: `ChannelBound` не должен всплывать при каждом чтении).
- `Save`: пара свободна → `INSERT`; пара занята тем же `BindingID` (повторный `Save` той же неизменяемой привязки) → no-op, `nil`; пара занята другим `BindingID` → `ErrBindingExists`. Проверка и вставка в одной `BEGIN IMMEDIATE`-транзакции (пул 1 + write-lock) не даёт гонке; `UNIQUE (channel, external_ref)` — окончательная гарантия, текст ошибки SQLite не парсим. `UPDATE` не предусмотрен.
- `Delete`: `RowsAffected() == 0` → `ErrBindingNotFound`.
- `ListByChannel`: возвращает `[]domain.ChannelBinding` (значения), порядок `created_at, id`; удаление диалога уносит его привязки каскадом (см. выше) — индекс `idx_channel_bindings_conversation_id` нужен именно для каскадного FK при `DELETE conversations`.

## Миграции (goose)

- Файлы: `adapters/persistence/sqlite/migrations/NNNNN_<name>.sql` (`00001_init.sql`), в каждом `-- +goose Up` / `-- +goose Down`, встраиваются `//go:embed migrations/*.sql`.
- Учёт применённых миграций goose ведёт сам в таблице `goose_db_version` (создаёт автоматически; это служебная таблица, руками не трогать). Версия — номер из имени файла.
- `Migrate` вызывается в bootstrap один раз при старте: после `Open`, до создания репозиториев/сервисов.

```go
//go:embed migrations/*.sql
var migrationsFS embed.FS

// goose.SetBaseFS/SetDialect — глобальные на процесс; сериализуем вызовы
// (параллельные тесты на разных файлах, повторные Open в одном процессе).
var migrateMu sync.Mutex

// Migrate применяет неприменённые миграции; повторный вызов — no-op.
func (d *DB) Migrate(ctx context.Context) error {
	migrateMu.Lock()
	defer migrateMu.Unlock()

	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite3"); err != nil { // диалект goose, не имя драйвера ("sqlite")
		return fmt.Errorf("sqlite: goose dialect: %w", err)
	}
	if err := goose.UpContext(ctx, d.sql.DB, "migrations"); err != nil {
		return fmt.Errorf("sqlite: migrate: %w", err)
	}
	return nil
}
```

Правила:
- **Только вперёд.** Применённая миграция не редактируется; любое изменение схемы — новый файл со следующим номером. `Down` в `00001_init.sql` нужен только для тестов/локальной разработки (проверка up → down → up на пустом файле); продукт вызывает только `UpContext`.
- **Идемпотентность**: повторный запуск `Migrate` — no-op по `goose_db_version`; проверяется тестом миграций.
- Каждая миграция по умолчанию идёт в транзакции goose (SQLite поддерживает транзакционный DDL). `PRAGMA foreign_keys` нельзя менять внутри транзакции: для будущих rebuild-миграций (пересоздание таблицы из-за нового значения enum/CHECK) — аннотация `-- +goose NO TRANSACTION`, `PRAGMA foreign_keys=OFF` до транзакции, пересоздание, `PRAGMA foreign_key_check`, `PRAGMA foreign_keys=ON`.
- Альтернатива глобальному API goose v3.30 — `goose.NewProvider(goose.DialectSQLite3, db, subFS)` (без глобального состояния, методы concurrency-safe); переход на него не меняет файлы миграций и при необходимости локален в `migrate.go`.
- ORM нет: схема и запросы — явный SQL; авто-генерации схемы из структур нет.

## Ошибки

| Ситуация | Ошибка | Проверка |
|---|---|---|
| нет строки (`Get`/`Delete` диалога; `GetByRef`/`Delete` привязки) | `ports.ErrNotFound` / `integrations/ports.ErrBindingNotFound` | `errors.Is` |
| занята пара `(channel, external_ref)` другим `BindingID` | `integrations/ports.ErrBindingExists` | `errors.Is` |
| повреждённая/невалидная строка при чтении | `sqlite.ErrCorruptData` (+ вложенная доменная ошибка через `%w`) | `errors.Is` |
| отмена/дедлайн контекста | `ctx.Err()` (обёрнут, не подменяется на `ErrNotFound`) | `errors.Is(err, context.Canceled)` |
| прочее (диск, блокировка, баг SQL, CHECK) | сырая ошибка с `op`/`id` через `%w` | — |

`sql.ErrNoRows` трактуется как «не найдено» только там, где строка ожидается одна (`Get`, `GetByRef`); ошибки сканирования и ограничений в `ErrNotFound` не превращаются. Текст ошибок не содержит секретов и полного текста сообщений; полный текст пользователя не логируется (общее правило [ports.md](ports.md)).

## Тестирование

SQLite встроена в процесс: тесты адаптера — обычные unit-тесты, **без** build tag `integration` и без testcontainers (testcontainers остаётся для внешних сервисов/будущей PostgreSQL, [testing.md](../standards/testing.md)). Тесты идут в общем `go test ./...` и в CI без Docker и CGO.

```go
func newTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lily.db")
	db, err := Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.Migrate(context.Background()))
	return db
}
```

- **Файл в `t.TempDir()`, не `:memory:`.** У `:memory:` каждое новое соединение — отдельная пустая БД (переоткрытие/пересоздание соединения пулом теряет схему), WAL для in-memory не поддерживается. Файл в `t.TempDir()` изолирует тесты: подтесты могут идти `t.Parallel()`, `Migrate` сериализуется мьютексом.
- **Миграции**: с нуля на пустом файле — после `Migrate` в `goose_db_version` ровно применённая версия 1 и есть таблицы; повторный `Migrate` — без ошибок и дублей (идемпотентность); down→up через goose (в тесте) подтверждает рабочий `Down`; повторный запуск после down применяет миграцию заново.
- **PRAGMA и ограничения** (табличные кейсы): `PRAGMA foreign_keys` = 1, `PRAGMA journal_mode` = `wal`, `PRAGMA synchronous` = 1 на каждом соединении пула; сообщение с несуществующим `conversation_id` → ошибка FK; `UNIQUE (channel, external_ref)` и `UNIQUE (conversation_id, position)` нарушаются; неизвестные `role`/`status`/`channel` отклоняются CHECK; `DELETE conversations` уносит `messages` и `channel_bindings` каскадом.
- **Репозиторий диалогов** (табличные тесты + testify, стиль [testing.md](../standards/testing.md)): round-trip `Save` → `Get` (поля, порядок сообщений, статусы, времена с точностью до мс); дозапись сообщений и смена статуса/текста (дельта) обновляет существующие строки; `Save` без изменений не падает; `Get`/`Delete` отсутствующего → `ErrNotFound`; `List` — пустой не-nil срез, сортировка `updated_at DESC, id DESC`; отмена контекста → `context.Canceled`/`DeadlineExceeded`.
- **Повреждённые данные**: моделируются прямым SQL в обход репозитория — например, `PRAGMA ignore_check_constraints=ON` и запись неизвестного статуса, либо два активных (`pending`+`streaming`) сообщения; `Get` обязан вернуть `ErrCorruptData`, без частичного агрегата.
- **Репозиторий привязок**: `Save` → `GetByRef` round-trip; повторный `Save` той же привязки — no-op; занятая пара с другим `BindingID` → `ErrBindingExists`; `Delete`/отсутствующая → `ErrBindingNotFound`; `ListByChannel` (отбор и порядок); удаление диалога уносит привязки каскадом.
- **Конкурентность**: N горутин пишут разные диалоги и параллельно читают на одном `*DB` под `-race` — без `SQLITE_BUSY` и гонок (пул 1 сериализует). Конкурентный `Save` одного агрегата корректностью не считается (сериализация — в `conversation/app`).
- Порты в тестах app-слоя — in-memory фейки, как и раньше.

## Эксплуатация, риски, future

- **Один процесс-владелец на каталог данных** (принятое ограничение MVP). Второй экземпляр (desktop и server на одной машине, ручной `sqlite3`) откроет файл — WAL это технически позволяет, — но `Save` работает по last-write-wins без версии, поэтому чужие изменения могут потеряться. Страховка на future: version/compare-and-set или лок-файл с fail-fast при старте.
- **Роуминговый `%APPDATA%`.** В домене Windows `%APPDATA%` может быть перенаправлен на сетевую шару; WAL на сетевых ФС не работает (нужна общая память/локальные блокировки). Если это встретится — для БД отводить локальный каталог (`%LOCALAPPDATA%`); в MVP путь по решению владельца, вопрос вынесен в platform/bootstrap.
- **WAL-файлы**: `lily.db-wal`, `lily.db-shm` лежат рядом с БД. Штатный `Close()` последнего соединения чекпоинтит и убирает их; после краха SQLite восстановится по WAL сам. При работающем приложении не копировать один `lily.db` — свежие коммиты могут быть ещё в `-wal`. `wal_autocheckpoint` по умолчанию не трогаем.
- **Бэкап**: `VACUUM INTO 'backup.db'` — консистентный снимок (учитывает WAL, не запускается внутри транзакции). Восстановление — при остановленном приложении заменить `lily.db` (удалив старые `-wal`/`-shm`). Обёртка — future CLI/UI.
- **Незавершённые генерации после краха**: `pending`/`streaming` остаются на диске и валидно восстанавливаются (≤1 активной). Перевод таких сообщений в `failed`/`cancelled` при старте — политика `conversation/app` (future); репозиторий при загрузке ничего не меняет.
- **Рост истории**: ретеншена и архивации нет; `DELETE` не уменьшает файл (страницы уходят в freelist), `auto_vacuum` не включаем, ручной `VACUUM` (нужно до 2× места и остановка записи) — по необходимости; экспорт/удаление старых диалогов — future.
- **Шифрования БД на диске нет**: защита — права каталога/профиль ОС; SQLCipher потребовал бы CGO/другой драйвер и отдельного решения — не планируется без требования.
- **Статистика планировщика** не ведётся: запросы — PK/индексные выборки, планы тривиальны; при росте — `PRAGMA optimize` на закрытии.
- Аудио не хранится (`voice`), настройки — JSON-файл, секреты — env; переезд на PostgreSQL/внешнюю БД остаётся возможным за портами ([product-decisions.md](../product-decisions.md)), но не проектируется.

## См. также

- [domain-model.md](domain-model.md) — агрегаты, VO, статусы сообщений, `ChannelKind`, события.
- [ports.md](ports.md) — `ConversationRepository`, `ChannelBindingRepository`, `ErrNotFound`/`ErrBindingNotFound`/`ErrBindingExists`, правила отмены/ошибок.
- [contexts.md](contexts.md) — владение данными и правила импортов.
- [project-structure.md](project-structure.md) — адаптеры и порядок сборки в composition root.
- [testing.md](../standards/testing.md) — табличные тесты, testify, testcontainers под тегом `integration`.
- [libraries.md](../standards/libraries.md) — версии зависимостей.
