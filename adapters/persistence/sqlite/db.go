// Package sqlite implements the SQLite persistence adapters.
package sqlite

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// DB owns the shared SQLite connection pool used by all persistence adapters.
type DB struct {
	sql *sqlx.DB
}

// Open creates the data directory, opens the SQLite file and verifies connectivity.
// An existing database is checked before any write or journal-mode change; a
// legacy or otherwise incompatible schema is rejected without modifying it.
// Migrations are applied separately via Migrate.
func Open(ctx context.Context, path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("sqlite: create data dir: %w", err)
	}
	info, statErr := os.Stat(path)
	switch {
	case statErr == nil && info.Size() > 0:
		if err := validateOnDisk(ctx, path); err != nil {
			return nil, err
		}
	case statErr != nil && !errors.Is(statErr, os.ErrNotExist):
		return nil, fmt.Errorf("sqlite: stat %s: %w", path, statErr)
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

// Close releases the connection pool.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	if err := d.sql.Close(); err != nil {
		return fmt.Errorf("sqlite: close: %w", err)
	}
	return nil
}

// validateOnDisk inspects an existing database through a read-only connection
// so an incompatible schema is rejected before the file is touched.
func validateOnDisk(ctx context.Context, path string) error {
	db, err := sqlx.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return fmt.Errorf("sqlite: open %s for validation: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("sqlite: inspect %s: %w", path, err)
	}
	validateErr := validateSchema(ctx, db)
	closeErr := db.Close()
	if validateErr != nil {
		return fmt.Errorf("sqlite: %s: %w", path, validateErr)
	}
	if closeErr != nil {
		return fmt.Errorf("sqlite: close validation connection %s: %w", path, closeErr)
	}
	return nil
}

// dsn builds the modernc.org/sqlite DSN; pragmas are applied to every new connection.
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

// readOnlyDSN builds a SQLite URI that opens the file read-only and cannot
// create it or alter persistent pragmas. A clean database is opened immutable
// so validation creates no -wal/-shm sidecars; a database with a live WAL
// needs SQLite to read through it.
func readOnlyDSN(path string) string {
	query := "mode=ro&immutable=1&_pragma=busy_timeout(5000)"
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		query = "mode=ro&_pragma=busy_timeout(5000)"
	}
	return sqliteFileURI(path) + "?" + query
}

func sqliteFileURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

var expectedTables = map[string][]string{
	"messages": {
		"seq", "id", "role", "content", "status", "created_at", "updated_at",
		"reasoning", "activity_version",
	},
	"message_tool_calls": {
		"message_id", "position", "id", "name", "arguments", "result",
		"status", "is_error", "duration_ms", "truncated",
	},
	"message_activity_rounds": {
		"message_id", "round_number", "boundary", "started_at_ns", "ended_at_ns", "duration_ns",
	},
	"message_activity_entries": {
		"message_id", "position", "entry_id", "kind", "placement", "round_number",
		"range_source", "range_start", "range_end", "started_at_ns", "ended_at_ns", "duration_ns",
		"metadata_kind", "metadata_label", "metadata_icon", "metadata_group", "tool_call_id",
	},
	"message_stats": {
		"message_id", "model", "profile_id", "context_window", "usage_known",
		"prompt_tokens", "completion_tokens", "total_tokens", "cached_prompt_tokens",
		"cache_write_tokens", "reasoning_tokens", "model_ms", "tool_ms", "decode_ms", "steps_json",
	},
	"usage_records": {
		"id", "message_id", "session_id", "kind", "profile_id", "model", "tool", "outcome",
		"occurred_at", "duration_ms", "ttft_ms", "tokens_known", "prompt_tokens",
		"completion_tokens", "total_tokens", "cached_prompt_tokens", "cache_write_tokens",
		"reasoning_tokens", "audio_in_ms", "chars_in", "audio_out_ms",
		"pricing_json", "cost_micros", "detail_json",
	},
	"voice_event_spool": {"seq", "priority", "payload"},
}

var expectedReceiptTables = map[string][]string{
	"background_receipts": {
		"id", "instance", "project", "location", "session_id", "prompt_id",
		"server_msg_id", "state", "outcome", "queue_seq",
		"created_at", "submitted_at", "completed_at", "closed_at",
	},
	"background_report_links": {"receipt_id", "reply_id", "created_at"},
}

var legacyForbiddenColumns = map[string][]string{
	"messages":      {"conversation_id", "position"},
	"usage_records": {"conversation_id"},
}

var expectedIndexes = []string{
	"idx_messages_single_active_reply",
	"idx_messages_context",
	"idx_messages_assistant_seq",
	"idx_message_activity_entries_round",
	"idx_message_activity_entries_tool",
	"idx_usage_records_occurred_id",
	"idx_usage_records_message_id",
}

var expectedReceiptIndexes = []string{
	"idx_background_receipts_outstanding",
	"idx_background_receipts_identity_prompt",
	"idx_background_receipts_queue",
}

const (
	schemaVersionV1 = 1
	schemaVersionV2 = 2
)

// validateSchema accepts only an empty database, a goose database with no applied
// migration, or one exact known schema version: the v1 single-dialogue schema
// (upgrade path) or the current v2 schema with background receipts. Legacy,
// partial, mixed and unknown schemas fail closed.
func validateSchema(ctx context.Context, q sqlx.QueryerContext) error {
	tableNames, err := queryNames(ctx, q,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`,
	)
	if err != nil {
		return fmt.Errorf("inspect tables: %w", err)
	}
	if len(tableNames) == 0 {
		return nil
	}
	tables := make(map[string]struct{}, len(tableNames))
	domainTables := 0
	receiptTables := 0
	for _, name := range tableNames {
		tables[name] = struct{}{}
		if _, ok := expectedTables[name]; ok {
			domainTables++
			continue
		}
		if _, ok := expectedReceiptTables[name]; ok {
			receiptTables++
			continue
		}
		if name != "goose_db_version" {
			return fmt.Errorf("%w: unexpected table %q", ErrIncompatibleSchema, name)
		}
	}
	if domainTables == 0 && receiptTables == 0 {
		if _, ok := tables["goose_db_version"]; !ok {
			return fmt.Errorf("%w: no known tables", ErrIncompatibleSchema)
		}
		if err := validateGooseTable(ctx, q); err != nil {
			return err
		}
		var version int64
		if err := sqlx.GetContext(ctx, q, &version,
			`SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = 1`,
		); err != nil {
			return fmt.Errorf("inspect goose version: %w", err)
		}
		if version > 0 {
			return fmt.Errorf("%w: migration %d is recorded without a schema", ErrIncompatibleSchema, version)
		}
		return nil
	}
	var schemaVersion int64
	switch {
	case domainTables == len(expectedTables) && receiptTables == 0:
		schemaVersion = schemaVersionV1
	case domainTables == len(expectedTables) && receiptTables == len(expectedReceiptTables):
		schemaVersion = schemaVersionV2
	default:
		return fmt.Errorf("%w: partial dialogue schema", ErrIncompatibleSchema)
	}
	if _, ok := tables["goose_db_version"]; !ok {
		return fmt.Errorf("%w: missing goose_db_version table", ErrIncompatibleSchema)
	}
	if err := validateTableColumns(ctx, q, expectedTables); err != nil {
		return err
	}
	if schemaVersion == schemaVersionV2 {
		if err := validateTableColumns(ctx, q, expectedReceiptTables); err != nil {
			return err
		}
	}
	if err := validateGooseTable(ctx, q); err != nil {
		return err
	}
	var version int64
	if err := sqlx.GetContext(ctx, q, &version,
		`SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = 1`,
	); err != nil {
		return fmt.Errorf("inspect goose version: %w", err)
	}
	if version != schemaVersion {
		return fmt.Errorf("%w: unsupported migration version %d", ErrIncompatibleSchema, version)
	}
	indexNames, err := queryNames(ctx, q,
		`SELECT name FROM sqlite_master WHERE type = 'index' AND name NOT LIKE 'sqlite_%'`,
	)
	if err != nil {
		return fmt.Errorf("inspect indexes: %w", err)
	}
	indexes := make(map[string]struct{}, len(indexNames))
	for _, name := range indexNames {
		indexes[name] = struct{}{}
	}
	requiredIndexes := expectedIndexes
	if schemaVersion == schemaVersionV2 {
		requiredIndexes = append(append([]string{}, expectedIndexes...), expectedReceiptIndexes...)
	}
	for _, name := range requiredIndexes {
		if _, ok := indexes[name]; !ok {
			return fmt.Errorf("%w: missing index %q", ErrIncompatibleSchema, name)
		}
	}
	return nil
}

func validateTableColumns(ctx context.Context, q sqlx.QueryerContext, expected map[string][]string) error {
	for table, required := range expected {
		columns, err := queryNames(ctx, q, fmt.Sprintf(`SELECT name FROM pragma_table_info('%s')`, table))
		if err != nil {
			return fmt.Errorf("inspect table %s: %w", table, err)
		}
		set := make(map[string]struct{}, len(columns))
		for _, column := range columns {
			set[column] = struct{}{}
		}
		for _, forbidden := range legacyForbiddenColumns[table] {
			if _, ok := set[forbidden]; ok {
				return fmt.Errorf("%w: legacy column %s.%s", ErrIncompatibleSchema, table, forbidden)
			}
		}
		for _, column := range required {
			if _, ok := set[column]; !ok {
				return fmt.Errorf("%w: missing column %s.%s", ErrIncompatibleSchema, table, column)
			}
		}
	}
	return nil
}

func validateGooseTable(ctx context.Context, q sqlx.QueryerContext) error {
	columns, err := queryNames(ctx, q, `SELECT name FROM pragma_table_info('goose_db_version')`)
	if err != nil {
		return fmt.Errorf("inspect goose_db_version: %w", err)
	}
	set := make(map[string]struct{}, len(columns))
	for _, column := range columns {
		set[column] = struct{}{}
	}
	for _, column := range []string{"id", "version_id", "is_applied", "tstamp"} {
		if _, ok := set[column]; !ok {
			return fmt.Errorf("%w: invalid goose_db_version table", ErrIncompatibleSchema)
		}
	}
	return nil
}

func queryNames(ctx context.Context, q sqlx.QueryerContext, query string) ([]string, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return names, nil
}
