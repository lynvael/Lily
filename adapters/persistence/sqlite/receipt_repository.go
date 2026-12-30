package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// ReceiptState is the stored lifecycle state of a background receipt.
type ReceiptState string

const (
	ReceiptPrepared   ReceiptState = "prepared"
	ReceiptSubmitted  ReceiptState = "submitted"
	ReceiptCompleted  ReceiptState = "completed"
	ReceiptUnverified ReceiptState = "unverified"
	ReceiptLinked     ReceiptState = "linked"
	ReceiptFailed     ReceiptState = "failed"
	ReceiptCancelled  ReceiptState = "cancelled"
)

// ReceiptOutcome distinguishes a successful remote completion from a reportable
// remote failure.
type ReceiptOutcome string

const (
	ReceiptOutcomeSucceeded ReceiptOutcome = "succeeded"
	ReceiptOutcomeFailed    ReceiptOutcome = "failed"
)

// ReceiptInput carries the write-ahead fields persisted before prompt submission.
type ReceiptInput struct {
	ID        string
	Instance  string
	Project   string
	Location  string
	SessionID string
	PromptID  string
	CreatedAt time.Time
}

// Receipt is one stored background receipt. It holds verified identifiers,
// lifecycle state, FIFO order and timestamps only; no prompt, history or
// output content is stored.
type Receipt struct {
	ID          string
	Instance    string
	Project     string
	Location    string
	SessionID   string
	PromptID    string
	ServerMsgID string
	State       ReceiptState
	Outcome     ReceiptOutcome
	QueueSeq    int64
	CreatedAt   time.Time
	SubmittedAt time.Time
	CompletedAt time.Time
	ClosedAt    time.Time
}

// ReceiptRepository persists background receipts and report links over the
// shared database.
type ReceiptRepository struct {
	db *DB
}

// NewReceiptRepository creates a repository over the shared database.
func NewReceiptRepository(db *DB) *ReceiptRepository {
	return &ReceiptRepository{db: db}
}

type receiptRow struct {
	ID          string         `db:"id"`
	Instance    string         `db:"instance"`
	Project     string         `db:"project"`
	Location    string         `db:"location"`
	SessionID   string         `db:"session_id"`
	PromptID    string         `db:"prompt_id"`
	ServerMsgID sql.NullString `db:"server_msg_id"`
	State       string         `db:"state"`
	Outcome     sql.NullString `db:"outcome"`
	QueueSeq    sql.NullInt64  `db:"queue_seq"`
	CreatedAt   int64          `db:"created_at"`
	SubmittedAt sql.NullInt64  `db:"submitted_at"`
	CompletedAt sql.NullInt64  `db:"completed_at"`
	ClosedAt    sql.NullInt64  `db:"closed_at"`
}

const selectReceiptColumns = `SELECT id, instance, project, location, session_id, prompt_id,
	server_msg_id, state, outcome, queue_seq, created_at, submitted_at, completed_at, closed_at
	FROM background_receipts`

const receiptOutstandingStates = `('prepared', 'submitted', 'completed', 'unverified')`

// Prepare persists a write-ahead receipt in state prepared before the prompt is
// submitted. The outstanding uniqueness and identity prompt uniqueness are
// enforced by the database and surface as ErrReceiptConflict.
func (r *ReceiptRepository) Prepare(ctx context.Context, input ReceiptInput) (Receipt, error) {
	const op = "sqlite: prepare receipt"
	if err := validateReceiptInput(input); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()

	createdMs := input.CreatedAt.UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO background_receipts
		    (id, instance, project, location, session_id, prompt_id, state, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'prepared', ?)`,
		input.ID, input.Instance, input.Project, input.Location,
		input.SessionID, input.PromptID, createdMs,
	); err != nil {
		if isUniqueConstraint(err) {
			return Receipt{}, fmt.Errorf("%s: %w: %w", op, ErrReceiptConflict, err)
		}
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	receipt, err := readReceipt(ctx, tx, input.ID)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, fmt.Errorf("%s: commit: %w", op, err)
	}
	return receipt, nil
}

// MarkSubmitted records a verified accepted prompt: instance, location, project,
// session and server message id are already verified by the caller. It moves
// prepared to submitted only.
func (r *ReceiptRepository) MarkSubmitted(
	ctx context.Context,
	id string,
	serverMsgID string,
	now time.Time,
) (Receipt, error) {
	const op = "sqlite: mark receipt submitted"
	if err := validateReceiptID(id); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := validateServerMsgID(serverMsgID); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if now.IsZero() {
		return Receipt{}, fmt.Errorf("%s: %w: timestamp is zero", op, ErrReceiptInvalid)
	}
	nowMs := now.UTC().UnixMilli()

	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if current.State != ReceiptPrepared {
		return Receipt{}, stateTransitionError(op, id, current.State)
	}
	if nowMs < current.CreatedAt.UnixMilli() {
		return Receipt{}, fmt.Errorf("%s: %w: submitted_at before created_at", op, ErrReceiptInvalid)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE background_receipts
		    SET state = 'submitted', server_msg_id = ?, submitted_at = ?
		  WHERE id = ? AND state = 'prepared'`,
		serverMsgID, nowMs, id,
	)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := requireOneRow(op, res); err != nil {
		return Receipt{}, err
	}
	updated, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, fmt.Errorf("%s: commit: %w", op, err)
	}
	return updated, nil
}

// MarkUnverified parks an uncertain prepared or submitted receipt in the
// blocked unverified state for later read-only reconciliation. It stays
// outstanding and never enters the report FIFO.
func (r *ReceiptRepository) MarkUnverified(ctx context.Context, id string) (Receipt, error) {
	const op = "sqlite: mark receipt unverified"
	if err := validateReceiptID(id); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if current.State != ReceiptPrepared && current.State != ReceiptSubmitted {
		return Receipt{}, stateTransitionError(op, id, current.State)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE background_receipts SET state = 'unverified'
		  WHERE id = ? AND state IN ('prepared', 'submitted')`,
		id,
	)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := requireOneRow(op, res); err != nil {
		return Receipt{}, err
	}
	updated, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, fmt.Errorf("%s: commit: %w", op, err)
	}
	return updated, nil
}

// ResolveUnverified moves an unverified receipt back to submitted after a
// read-only reconciliation verified the server message id.
func (r *ReceiptRepository) ResolveUnverified(
	ctx context.Context,
	id string,
	serverMsgID string,
	now time.Time,
) (Receipt, error) {
	const op = "sqlite: resolve receipt unverified"
	if err := validateReceiptID(id); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := validateServerMsgID(serverMsgID); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if now.IsZero() {
		return Receipt{}, fmt.Errorf("%s: %w: timestamp is zero", op, ErrReceiptInvalid)
	}
	nowMs := now.UTC().UnixMilli()

	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if current.State != ReceiptUnverified {
		return Receipt{}, stateTransitionError(op, id, current.State)
	}
	if current.ServerMsgID != "" && current.ServerMsgID != serverMsgID {
		return Receipt{}, fmt.Errorf("%s: %w: server message id mismatch", op, ErrReceiptInvalid)
	}
	if nowMs < current.CreatedAt.UnixMilli() {
		return Receipt{}, fmt.Errorf("%s: %w: submitted_at before created_at", op, ErrReceiptInvalid)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE background_receipts
		    SET state = 'submitted', server_msg_id = ?, submitted_at = COALESCE(submitted_at, ?)
		  WHERE id = ? AND state = 'unverified'`,
		serverMsgID, nowMs, id,
	)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := requireOneRow(op, res); err != nil {
		return Receipt{}, err
	}
	updated, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, fmt.Errorf("%s: commit: %w", op, err)
	}
	return updated, nil
}

// MarkCompleted records an observed remote completion. Both successful
// completions and reportable remote failures enter the completion FIFO with a
// strictly increasing queue sequence; outcome distinguishes them.
func (r *ReceiptRepository) MarkCompleted(
	ctx context.Context,
	id string,
	outcome ReceiptOutcome,
	now time.Time,
) (Receipt, error) {
	const op = "sqlite: mark receipt completed"
	if err := validateReceiptID(id); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if outcome != ReceiptOutcomeSucceeded && outcome != ReceiptOutcomeFailed {
		return Receipt{}, fmt.Errorf("%s: %w: unknown outcome %q", op, ErrReceiptInvalid, outcome)
	}
	if now.IsZero() {
		return Receipt{}, fmt.Errorf("%s: %w: timestamp is zero", op, ErrReceiptInvalid)
	}
	nowMs := now.UTC().UnixMilli()

	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if current.State != ReceiptSubmitted {
		return Receipt{}, stateTransitionError(op, id, current.State)
	}
	if nowMs < current.SubmittedAt.UnixMilli() {
		return Receipt{}, fmt.Errorf("%s: %w: completed_at before submitted_at", op, ErrReceiptInvalid)
	}
	var nextSeq int64
	if err := tx.GetContext(ctx, &nextSeq,
		`SELECT COALESCE(MAX(queue_seq), 0) + 1 FROM background_receipts WHERE queue_seq IS NOT NULL`,
	); err != nil {
		return Receipt{}, fmt.Errorf("%s: next queue sequence: %w", op, err)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE background_receipts
		    SET state = 'completed', outcome = ?, queue_seq = ?, completed_at = ?
		  WHERE id = ? AND state = 'submitted'`,
		string(outcome), nextSeq, nowMs, id,
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return Receipt{}, fmt.Errorf("%s: %w: %w", op, ErrReceiptConflict, err)
		}
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := requireOneRow(op, res); err != nil {
		return Receipt{}, err
	}
	updated, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, fmt.Errorf("%s: commit: %w", op, err)
	}
	return updated, nil
}

// MarkFailed closes a prepared, submitted or unverified receipt as failed
// without a report. Completed receipts are not closable here.
func (r *ReceiptRepository) MarkFailed(ctx context.Context, id string, now time.Time) (Receipt, error) {
	return r.closeReceipt(ctx, "sqlite: mark receipt failed", id, ReceiptFailed, now)
}

// MarkCancelled closes a prepared, submitted or unverified receipt as cancelled
// without a report. Completed receipts are not cancellable here.
func (r *ReceiptRepository) MarkCancelled(ctx context.Context, id string, now time.Time) (Receipt, error) {
	return r.closeReceipt(ctx, "sqlite: mark receipt cancelled", id, ReceiptCancelled, now)
}

func (r *ReceiptRepository) closeReceipt(
	ctx context.Context,
	op string,
	id string,
	state ReceiptState,
	now time.Time,
) (Receipt, error) {
	if err := validateReceiptID(id); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if now.IsZero() {
		return Receipt{}, fmt.Errorf("%s: %w: timestamp is zero", op, ErrReceiptInvalid)
	}
	nowMs := now.UTC().UnixMilli()

	tx, err := r.db.sql.BeginTxx(ctx, nil)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()

	current, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if current.State != ReceiptPrepared &&
		current.State != ReceiptSubmitted &&
		current.State != ReceiptUnverified {
		return Receipt{}, stateTransitionError(op, id, current.State)
	}
	if nowMs < current.CreatedAt.UnixMilli() {
		return Receipt{}, fmt.Errorf("%s: %w: closed_at before created_at", op, ErrReceiptInvalid)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE background_receipts SET state = ?, closed_at = ?
		  WHERE id = ? AND state IN ('prepared', 'submitted', 'unverified')`,
		string(state), nowMs, id,
	)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := requireOneRow(op, res); err != nil {
		return Receipt{}, err
	}
	updated, err := readReceipt(ctx, tx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, fmt.Errorf("%s: commit: %w", op, err)
	}
	return updated, nil
}

// Get returns one receipt by id.
func (r *ReceiptRepository) Get(ctx context.Context, id string) (Receipt, error) {
	const op = "sqlite: get receipt"
	if err := validateReceiptID(id); err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	receipt, err := readReceipt(ctx, r.db.sql, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("%s: %w", op, err)
	}
	return receipt, nil
}

// OutstandingForSession returns the outstanding receipt for the instance and
// session identity, or nil when none exists. An unverified receipt counts as
// outstanding and keeps the session blocked.
func (r *ReceiptRepository) OutstandingForSession(
	ctx context.Context,
	instance string,
	sessionID string,
) (*Receipt, error) {
	const op = "sqlite: outstanding receipt"
	if strings.TrimSpace(instance) == "" || strings.TrimSpace(sessionID) == "" {
		return nil, fmt.Errorf("%s: %w: instance and session id are required", op, ErrReceiptInvalid)
	}
	var row receiptRow
	err := sqlx.GetContext(ctx, r.db.sql, &row,
		selectReceiptColumns+`
		  WHERE instance = ? AND session_id = ?
		    AND state IN `+receiptOutstandingStates+`
		  ORDER BY created_at, id LIMIT 1`,
		instance, sessionID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	receipt, err := restoreReceipt(row)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &receipt, nil
}

// ListByStates returns receipts in the given states ordered by creation time
// then id. It exists for restart reconciliation outside SQLite.
func (r *ReceiptRepository) ListByStates(ctx context.Context, states ...ReceiptState) ([]Receipt, error) {
	const op = "sqlite: list receipts"
	if len(states) == 0 {
		return nil, fmt.Errorf("%s: %w: no states", op, ErrReceiptInvalid)
	}
	placeholders := make([]string, 0, len(states))
	args := make([]any, 0, len(states))
	seen := make(map[ReceiptState]struct{}, len(states))
	for _, state := range states {
		if !isKnownReceiptState(state) {
			return nil, fmt.Errorf("%s: %w: unknown state %q", op, ErrReceiptInvalid, state)
		}
		if _, dup := seen[state]; dup {
			continue
		}
		seen[state] = struct{}{}
		placeholders = append(placeholders, "?")
		args = append(args, string(state))
	}
	var rows []receiptRow
	if err := sqlx.SelectContext(ctx, r.db.sql, &rows,
		selectReceiptColumns+` WHERE state IN (`+strings.Join(placeholders, ", ")+`)
		  ORDER BY created_at, id`,
		args...,
	); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	out := make([]Receipt, 0, len(rows))
	for _, row := range rows {
		receipt, err := restoreReceipt(row)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		out = append(out, receipt)
	}
	return out, nil
}

// NextCompleted returns the FIFO head of completed receipts awaiting a report
// turn, or nil when the queue is empty.
func (r *ReceiptRepository) NextCompleted(ctx context.Context) (*Receipt, error) {
	const op = "sqlite: next completed receipt"
	var row receiptRow
	err := sqlx.GetContext(ctx, r.db.sql, &row,
		selectReceiptColumns+` WHERE state = 'completed' ORDER BY queue_seq LIMIT 1`,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	receipt, err := restoreReceipt(row)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &receipt, nil
}

// ReceiptForReply returns the receipt linked to a report reply, or nil when the
// reply is not a linked report reply.
func (r *ReceiptRepository) ReceiptForReply(ctx context.Context, replyID string) (*Receipt, error) {
	const op = "sqlite: receipt for reply"
	if strings.TrimSpace(replyID) == "" {
		return nil, fmt.Errorf("%s: %w: reply id is required", op, ErrReceiptInvalid)
	}
	var row receiptRow
	err := sqlx.GetContext(ctx, r.db.sql, &row,
		`SELECT r.id, r.instance, r.project, r.location, r.session_id, r.prompt_id,
		        r.server_msg_id, r.state, r.outcome, r.queue_seq,
		        r.created_at, r.submitted_at, r.completed_at, r.closed_at
		   FROM background_receipts r
		   JOIN background_report_links l ON l.receipt_id = r.id
		  WHERE l.reply_id = ?`,
		replyID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	receipt, err := restoreReceipt(row)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return &receipt, nil
}

// linkReceiptToReply is the transactional link helper for BeginTurn: inside the
// caller's immediate transaction, after the pending assistant reply row has
// been inserted, it links one completed receipt to that reply and releases the
// session. It never commits or rolls back; the caller owns the transaction and
// must roll back on error. A receipt can be linked once; an already linked
// receipt is rejected and never re-reported.
func linkReceiptToReply(
	ctx context.Context,
	tx *sqlx.Tx,
	receiptID string,
	replyID string,
	now time.Time,
) error {
	const op = "sqlite: link receipt to reply"
	if err := validateReceiptID(receiptID); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if strings.TrimSpace(replyID) == "" {
		return fmt.Errorf("%s: %w: reply id is required", op, ErrReceiptInvalid)
	}
	if now.IsZero() {
		return fmt.Errorf("%s: %w: timestamp is zero", op, ErrReceiptInvalid)
	}
	nowMs := now.UTC().UnixMilli()

	receipt, err := readReceipt(ctx, tx, receiptID)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if receipt.State != ReceiptCompleted {
		return fmt.Errorf("%s: %w: receipt %s in state %q", op, ErrReceiptNotReportable, receiptID, receipt.State)
	}
	if nowMs < receipt.CompletedAt.UnixMilli() {
		return fmt.Errorf("%s: %w: linked_at before completed_at", op, ErrReceiptInvalid)
	}

	var reply struct {
		Role   string `db:"role"`
		Status string `db:"status"`
	}
	err = tx.GetContext(ctx, &reply,
		`SELECT role, status FROM messages WHERE id = ?`, replyID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w: reply %s not found", op, ErrReceiptReplyInvalid, replyID)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if reply.Role != "assistant" || (reply.Status != "pending" && reply.Status != "streaming") {
		return fmt.Errorf("%s: %w: reply %s is %s/%s, want pending assistant",
			op, ErrReceiptReplyInvalid, replyID, reply.Role, reply.Status)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO background_report_links (receipt_id, reply_id, created_at) VALUES (?, ?, ?)`,
		receiptID, replyID, nowMs,
	); err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("%s: %w: %w", op, ErrReceiptConflict, err)
		}
		return fmt.Errorf("%s: %w", op, err)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE background_receipts SET state = 'linked', closed_at = ?
		  WHERE id = ? AND state = 'completed'`,
		nowMs, receiptID,
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if err := requireOneRow(op, res); err != nil {
		return err
	}
	return nil
}

func readReceipt(ctx context.Context, q sqlx.QueryerContext, id string) (Receipt, error) {
	var row receiptRow
	err := sqlx.GetContext(ctx, q, &row, selectReceiptColumns+` WHERE id = ?`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, fmt.Errorf("%w: %s", ErrReceiptNotFound, id)
	}
	if err != nil {
		return Receipt{}, err
	}
	return restoreReceipt(row)
}

func restoreReceipt(row receiptRow) (Receipt, error) {
	state := ReceiptState(row.State)
	if !isKnownReceiptState(state) {
		return Receipt{}, fmt.Errorf("%w: unknown receipt state %q", ErrCorruptData, row.State)
	}
	receipt := Receipt{
		ID:        row.ID,
		Instance:  row.Instance,
		Project:   row.Project,
		Location:  row.Location,
		SessionID: row.SessionID,
		PromptID:  row.PromptID,
		State:     state,
	}
	if receipt.ID == "" || receipt.Instance == "" || receipt.Project == "" ||
		receipt.Location == "" || receipt.SessionID == "" || receipt.PromptID == "" {
		return Receipt{}, fmt.Errorf("%w: receipt %s has an empty identity field", ErrCorruptData, row.ID)
	}
	if row.ServerMsgID.Valid {
		receipt.ServerMsgID = row.ServerMsgID.String
	}
	if row.Outcome.Valid {
		receipt.Outcome = ReceiptOutcome(row.Outcome.String)
		if receipt.Outcome != ReceiptOutcomeSucceeded && receipt.Outcome != ReceiptOutcomeFailed {
			return Receipt{}, fmt.Errorf("%w: receipt %s has unknown outcome %q",
				ErrCorruptData, row.ID, row.Outcome.String)
		}
	}
	if row.QueueSeq.Valid {
		receipt.QueueSeq = row.QueueSeq.Int64
	}
	receipt.CreatedAt = time.UnixMilli(row.CreatedAt).UTC()
	if row.SubmittedAt.Valid {
		receipt.SubmittedAt = time.UnixMilli(row.SubmittedAt.Int64).UTC()
	}
	if row.CompletedAt.Valid {
		receipt.CompletedAt = time.UnixMilli(row.CompletedAt.Int64).UTC()
	}
	if row.ClosedAt.Valid {
		receipt.ClosedAt = time.UnixMilli(row.ClosedAt.Int64).UTC()
	}
	if err := validateReceiptStored(receipt); err != nil {
		return Receipt{}, fmt.Errorf("%w: receipt %s: %w", ErrCorruptData, row.ID, err)
	}
	return receipt, nil
}

func validateReceiptStored(r Receipt) error {
	hasServer := r.ServerMsgID != ""
	hasSubmitted := !r.SubmittedAt.IsZero()
	hasCompleted := !r.CompletedAt.IsZero()
	hasClosed := !r.ClosedAt.IsZero()
	hasOutcome := r.Outcome != ""
	hasQueue := r.QueueSeq != 0
	if hasQueue && r.QueueSeq < 1 {
		return errors.New("queue_seq below 1")
	}
	if hasSubmitted && r.SubmittedAt.Before(r.CreatedAt) {
		return errors.New("submitted_at before created_at")
	}
	if hasCompleted && hasSubmitted && r.CompletedAt.Before(r.SubmittedAt) {
		return errors.New("completed_at before submitted_at")
	}
	if hasClosed && hasCompleted && r.ClosedAt.Before(r.CompletedAt) {
		return errors.New("closed_at before completed_at")
	}
	if hasClosed && !hasCompleted && r.ClosedAt.Before(r.CreatedAt) {
		return errors.New("closed_at before created_at")
	}
	switch r.State {
	case ReceiptPrepared:
		if hasServer || hasSubmitted || hasCompleted || hasOutcome || hasQueue || hasClosed {
			return errors.New("prepared receipt carries later fields")
		}
	case ReceiptSubmitted:
		if !hasServer || !hasSubmitted || hasCompleted || hasOutcome || hasQueue || hasClosed {
			return errors.New("submitted receipt fields inconsistent")
		}
	case ReceiptCompleted:
		if !hasServer || !hasSubmitted || !hasCompleted || !hasOutcome || !hasQueue || hasClosed {
			return errors.New("completed receipt fields inconsistent")
		}
	case ReceiptLinked:
		if !hasServer || !hasSubmitted || !hasCompleted || !hasOutcome || !hasQueue || !hasClosed {
			return errors.New("linked receipt fields inconsistent")
		}
	case ReceiptUnverified:
		if hasCompleted || hasOutcome || hasQueue || hasClosed {
			return errors.New("unverified receipt fields inconsistent")
		}
	case ReceiptFailed, ReceiptCancelled:
		if hasCompleted || hasOutcome || hasQueue || !hasClosed {
			return errors.New("closed receipt fields inconsistent")
		}
	}
	return nil
}

func validateReceiptInput(input ReceiptInput) error {
	fields := []struct {
		name  string
		value string
	}{
		{"id", input.ID},
		{"instance", input.Instance},
		{"project", input.Project},
		{"location", input.Location},
		{"session id", input.SessionID},
		{"prompt id", input.PromptID},
	}
	for _, field := range fields {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("%w: %s is empty", ErrReceiptInvalid, field.name)
		}
	}
	if input.CreatedAt.IsZero() {
		return fmt.Errorf("%w: created_at is zero", ErrReceiptInvalid)
	}
	return nil
}

func validateReceiptID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: receipt id is empty", ErrReceiptInvalid)
	}
	return nil
}

func validateServerMsgID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: server message id is empty", ErrReceiptInvalid)
	}
	return nil
}

func isKnownReceiptState(state ReceiptState) bool {
	switch state {
	case ReceiptPrepared, ReceiptSubmitted, ReceiptCompleted, ReceiptUnverified,
		ReceiptLinked, ReceiptFailed, ReceiptCancelled:
		return true
	default:
		return false
	}
}

func stateTransitionError(op, id string, state ReceiptState) error {
	return fmt.Errorf("%s: %w: receipt %s in state %q",
		op, ErrReceiptInvalidTransition, id, state)
}

func requireOneRow(op string, res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: rows affected: %w", op, err)
	}
	if n != 1 {
		return fmt.Errorf("%s: %w: expected one row, changed %d", op, ErrReceiptConflict, n)
	}
	return nil
}

func isUniqueConstraint(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
