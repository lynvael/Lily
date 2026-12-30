package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

func receiptInput(id, instance, session, prompt string, at time.Time) ReceiptInput {
	return ReceiptInput{
		ID:        id,
		Instance:  instance,
		Project:   `C:\work\project`,
		Location:  `C:\work\project`,
		SessionID: session,
		PromptID:  prompt,
		CreatedAt: at,
	}
}

func prepareSubmitted(t *testing.T, repo *ReceiptRepository, in ReceiptInput, serverMsgID string, at time.Time) Receipt {
	t.Helper()
	ctx := context.Background()
	_, err := repo.Prepare(ctx, in)
	require.NoError(t, err)
	receipt, err := repo.MarkSubmitted(ctx, in.ID, serverMsgID, at)
	require.NoError(t, err)
	require.Equal(t, ReceiptSubmitted, receipt.State)
	return receipt
}

func prepareCompleted(
	t *testing.T,
	repo *ReceiptRepository,
	in ReceiptInput,
	serverMsgID string,
	outcome ReceiptOutcome,
	submittedAt, completedAt time.Time,
) Receipt {
	t.Helper()
	prepareSubmitted(t, repo, in, serverMsgID, submittedAt)
	receipt, err := repo.MarkCompleted(context.Background(), in.ID, outcome, completedAt)
	require.NoError(t, err)
	require.Equal(t, ReceiptCompleted, receipt.State)
	return receipt
}

func TestReceiptMigrationV1ToV2PreservesData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lily-dialogue.db")
	db, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	provider := newMigrationProvider(t, db)
	_, err = provider.UpTo(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, int64(1), appliedVersion(t, db))
	require.Equal(t, 0, tableCount(t, db, "background_receipts"))
	execSQL(t, db,
		`INSERT INTO messages (id, role, content, status, created_at, updated_at) VALUES ('msg_keep', 'user', 'hi', 'completed', 1, 1)`)

	require.NoError(t, db.Migrate(ctx))
	require.Equal(t, int64(2), appliedVersion(t, db))
	require.Equal(t, 1, appliedRows(t, db, 2))
	require.Equal(t, 1, rowCount(t, db, "messages"))
	require.Equal(t, 1, tableCount(t, db, "background_receipts"))
	require.Equal(t, 1, tableCount(t, db, "background_report_links"))
	require.True(t, isStrictTable(t, db, "background_receipts"))
	require.True(t, isStrictTable(t, db, "background_report_links"))
	for _, index := range expectedReceiptIndexes {
		require.Equal(t, 1, indexCount(t, db, index), "index %s", index)
	}
	require.NoError(t, db.Close())

	reopened, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })
	require.NoError(t, reopened.Migrate(ctx))
	require.Equal(t, 1, rowCount(t, reopened, "messages"))
	require.Equal(t, int64(2), appliedVersion(t, reopened))
}

func TestReceiptSchemaValidationVersionAware(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("v1 schema with version 2 recorded rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "v1-claim-v2.db")
		db, err := Open(ctx, path)
		require.NoError(t, err)
		provider := newMigrationProvider(t, db)
		_, err = provider.UpTo(ctx, 1)
		require.NoError(t, err)
		execSQL(t, db, `UPDATE goose_db_version SET version_id = 2 WHERE version_id = 1`)
		require.NoError(t, db.Close())

		rejected, err := Open(ctx, path)
		require.ErrorIs(t, err, ErrIncompatibleSchema)
		require.Nil(t, rejected)
	})

	t.Run("v2 schema with version 1 recorded rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "v2-claim-v1.db")
		db, err := Open(ctx, path)
		require.NoError(t, err)
		require.NoError(t, db.Migrate(ctx))
		execSQL(t, db, `DELETE FROM goose_db_version WHERE version_id = 2`)
		require.NoError(t, db.Close())

		rejected, err := Open(ctx, path)
		require.ErrorIs(t, err, ErrIncompatibleSchema)
		require.Nil(t, rejected)
	})

	t.Run("partial v2 schema rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "partial-v2.db")
		db, err := Open(ctx, path)
		require.NoError(t, err)
		require.NoError(t, db.Migrate(ctx))
		execSQL(t, db, `DROP TABLE background_report_links`)
		require.NoError(t, db.Close())

		rejected, err := Open(ctx, path)
		require.ErrorIs(t, err, ErrIncompatibleSchema)
		require.Nil(t, rejected)
	})

	t.Run("receipt tables without base schema rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "receipt-only.db")
		raw, err := sqlx.Open("sqlite", path)
		require.NoError(t, err)
		_, err = raw.ExecContext(ctx, `CREATE TABLE background_receipts (id TEXT PRIMARY KEY)`)
		require.NoError(t, err)
		require.NoError(t, raw.Close())

		rejected, err := Open(ctx, path)
		require.ErrorIs(t, err, ErrIncompatibleSchema)
		require.Nil(t, rejected)
	})
}

func TestBackgroundReceiptSchemaConstraints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)

	tests := []struct {
		name string
		stmt string
	}{
		{
			name: "empty instance rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at) VALUES ('r1', '', 'p', 'l', 's', 'pr', 'prepared', 1)`,
		},
		{
			name: "empty project rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at) VALUES ('r1', 'i', '', 'l', 's', 'pr', 'prepared', 1)`,
		},
		{
			name: "empty location rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at) VALUES ('r1', 'i', 'p', '', 's', 'pr', 'prepared', 1)`,
		},
		{
			name: "unknown state rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'mystery', 1)`,
		},
		{
			name: "submitted without server message id rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at, submitted_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'submitted', 1, 2)`,
		},
		{
			name: "completed without outcome rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at, submitted_at, server_msg_id, queue_seq, completed_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'completed', 1, 2, 'm', 1, 3)`,
		},
		{
			name: "completed with zero queue sequence rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at, submitted_at, server_msg_id, outcome, queue_seq, completed_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'completed', 1, 2, 'm', 'succeeded', 0, 3)`,
		},
		{
			name: "unknown outcome rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at, submitted_at, server_msg_id, outcome, queue_seq, completed_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'completed', 1, 2, 'm', 'maybe', 1, 3)`,
		},
		{
			name: "failed without closed_at rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, created_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'failed', 1)`,
		},
		{
			name: "prepared with outcome rejected",
			stmt: `INSERT INTO background_receipts (id, instance, project, location, session_id, prompt_id, state, outcome, created_at) VALUES ('r1', 'i', 'p', 'l', 's', 'pr', 'prepared', 'failed', 1)`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.sql.ExecContext(ctx, tc.stmt)
			require.Error(t, err)
		})
	}
}

func TestReceiptPrepareAndOutstandingIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewReceiptRepository(db)
	base := testBaseTime

	first, err := repo.Prepare(ctx, receiptInput("rcp_1", "inst-a", "ses-1", "prompt-1", base))
	require.NoError(t, err)
	require.Equal(t, ReceiptPrepared, first.State)
	require.Equal(t, "inst-a", first.Instance)
	require.Equal(t, `C:\work\project`, first.Project)
	require.Equal(t, `C:\work\project`, first.Location)
	require.Empty(t, first.ServerMsgID)
	require.Empty(t, first.Outcome)
	require.Zero(t, first.QueueSeq)
	require.Zero(t, first.SubmittedAt)
	require.Zero(t, first.CompletedAt)
	require.Zero(t, first.ClosedAt)
	assertTimeMillis(t, base, first.CreatedAt)

	got, err := repo.Get(ctx, "rcp_1")
	require.NoError(t, err)
	require.Equal(t, first, got)

	outstanding, err := repo.OutstandingForSession(ctx, "inst-a", "ses-1")
	require.NoError(t, err)
	require.NotNil(t, outstanding)
	require.Equal(t, "rcp_1", outstanding.ID)

	// Same instance+session is blocked regardless of location, project or prompt.
	dupInput := receiptInput("rcp_2", "inst-a", "ses-1", "prompt-2", base.Add(time.Second))
	dupInput.Location = `D:\other`
	dupInput.Project = `D:\other`
	_, err = repo.Prepare(ctx, dupInput)
	require.ErrorIs(t, err, ErrReceiptConflict)

	// Same session id on another instance is a separate identity.
	otherInstance, err := repo.Prepare(ctx, receiptInput("rcp_3", "inst-b", "ses-1", "prompt-1", base.Add(time.Second)))
	require.NoError(t, err)
	require.Equal(t, ReceiptPrepared, otherInstance.State)

	// Same session id on another location within the instance stays blocked.
	otherLocation := receiptInput("rcp_4", "inst-a", "ses-1", "prompt-3", base.Add(time.Second))
	otherLocation.Location = `D:\elsewhere`
	_, err = repo.Prepare(ctx, otherLocation)
	require.ErrorIs(t, err, ErrReceiptConflict)

	none, err := repo.OutstandingForSession(ctx, "inst-a", "ses-unknown")
	require.NoError(t, err)
	require.Nil(t, none)

	_, err = repo.Get(ctx, "rcp_missing")
	require.ErrorIs(t, err, ErrReceiptNotFound)
}

func TestReceiptInputValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewReceiptRepository(db)
	base := testBaseTime

	tests := []struct {
		name  string
		input ReceiptInput
	}{
		{name: "empty id", input: receiptInput("", "i", "s", "p", base)},
		{name: "empty instance", input: receiptInput("rcp_1", " ", "s", "p", base)},
		{name: "empty project", input: ReceiptInput{ID: "rcp_1", Instance: "i", Location: "l", SessionID: "s", PromptID: "p", CreatedAt: base}},
		{name: "empty location", input: ReceiptInput{ID: "rcp_1", Instance: "i", Project: "p", SessionID: "s", PromptID: "p", CreatedAt: base}},
		{name: "empty session", input: receiptInput("rcp_1", "i", "", "p", base)},
		{name: "empty prompt", input: receiptInput("rcp_1", "i", "s", "", base)},
		{name: "zero created at", input: receiptInput("rcp_1", "i", "s", "p", time.Time{})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := repo.Prepare(ctx, tc.input)
			require.ErrorIs(t, err, ErrReceiptInvalid)
		})
	}
	require.Equal(t, 0, rowCount(t, db, "background_receipts"))

	_, err := repo.MarkSubmitted(ctx, "rcp_missing", "msg_1", base)
	require.ErrorIs(t, err, ErrReceiptNotFound)
	_, err = repo.MarkSubmitted(ctx, "", "msg_1", base)
	require.ErrorIs(t, err, ErrReceiptInvalid)

	_, err = repo.Prepare(ctx, receiptInput("rcp_1", "i", "s", "p", base))
	require.NoError(t, err)
	_, err = repo.MarkSubmitted(ctx, "rcp_1", " ", base)
	require.ErrorIs(t, err, ErrReceiptInvalid)
	_, err = repo.MarkSubmitted(ctx, "rcp_1", "srv-1", time.Time{})
	require.ErrorIs(t, err, ErrReceiptInvalid)
	_, err = repo.MarkCompleted(ctx, "rcp_1", ReceiptOutcomeSucceeded, base)
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)
	_, err = repo.MarkSubmitted(ctx, "rcp_1", "srv-1", base.Add(-time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalid)
	_, err = repo.MarkSubmitted(ctx, "rcp_1", "srv-1", base)
	require.NoError(t, err)
	_, err = repo.MarkCompleted(ctx, "rcp_1", ReceiptOutcome("unknown"), base)
	require.ErrorIs(t, err, ErrReceiptInvalid)
	_, err = repo.MarkCompleted(ctx, "rcp_1", ReceiptOutcomeSucceeded, base.Add(-time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalid)
}

func TestReceiptLifecycleFIFOAndOutcomes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewReceiptRepository(db)
	base := testBaseTime

	in1 := receiptInput("rcp_1", "inst", "ses-1", "prompt-1", base)
	in2 := receiptInput("rcp_2", "inst", "ses-2", "prompt-2", base)
	in3 := receiptInput("rcp_3", "inst", "ses-3", "prompt-3", base)
	for _, in := range []ReceiptInput{in1, in2, in3} {
		_, err := repo.Prepare(ctx, in)
		require.NoError(t, err)
	}

	// A prepared receipt cannot complete.
	_, err := repo.MarkCompleted(ctx, in1.ID, ReceiptOutcomeSucceeded, base.Add(time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)

	_, err = repo.MarkSubmitted(ctx, in1.ID, "srv-1", base.Add(time.Second))
	require.NoError(t, err)
	_, err = repo.MarkSubmitted(ctx, in2.ID, "srv-2", base.Add(time.Second))
	require.NoError(t, err)

	// MarkCompleted is rejected before submitted_at even if now is earlier.
	_, err = repo.MarkCompleted(ctx, in1.ID, ReceiptOutcomeSucceeded, base)
	require.ErrorIs(t, err, ErrReceiptInvalid)

	// Second submission is rejected.
	_, err = repo.MarkSubmitted(ctx, in1.ID, "srv-1", base.Add(2*time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)

	completed1, err := repo.MarkCompleted(ctx, in1.ID, ReceiptOutcomeSucceeded, base.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptCompleted, completed1.State)
	require.Equal(t, ReceiptOutcomeSucceeded, completed1.Outcome)
	require.Equal(t, int64(1), completed1.QueueSeq)
	assertTimeMillis(t, base.Add(2*time.Second), completed1.CompletedAt)

	// A reportable remote failure enters the same FIFO with a distinct outcome.
	completed2, err := repo.MarkCompleted(ctx, in2.ID, ReceiptOutcomeFailed, base.Add(3*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptCompleted, completed2.State)
	require.Equal(t, ReceiptOutcomeFailed, completed2.Outcome)
	require.Equal(t, int64(2), completed2.QueueSeq)

	// Completed receipts stay outstanding until linked.
	for _, session := range []string{"ses-1", "ses-2"} {
		outstanding, err := repo.OutstandingForSession(ctx, "inst", session)
		require.NoError(t, err)
		require.NotNil(t, outstanding)
		require.Equal(t, ReceiptCompleted, outstanding.State)
	}

	next, err := repo.NextCompleted(ctx)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, "rcp_1", next.ID)

	// In3 is still prepared: not in the FIFO.
	completedList, err := repo.ListByStates(ctx, ReceiptCompleted)
	require.NoError(t, err)
	require.Len(t, completedList, 2)
	require.Equal(t, []string{"rcp_1", "rcp_2"}, []string{completedList[0].ID, completedList[1].ID})

	// Repeated completion is rejected.
	_, err = repo.MarkCompleted(ctx, in1.ID, ReceiptOutcomeSucceeded, base.Add(4*time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)

	unverified, err := repo.ListByStates(ctx, ReceiptUnverified)
	require.NoError(t, err)
	require.Empty(t, unverified)

	prepared, err := repo.ListByStates(ctx, ReceiptPrepared)
	require.NoError(t, err)
	require.Len(t, prepared, 1)
	require.Equal(t, "rcp_3", prepared[0].ID)

	_, err = repo.ListByStates(ctx)
	require.ErrorIs(t, err, ErrReceiptInvalid)
	_, err = repo.ListByStates(ctx, ReceiptState("mystery"))
	require.ErrorIs(t, err, ErrReceiptInvalid)
}

func TestReceiptUnverifiedBlocksSessionAndReconciles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewReceiptRepository(db)
	base := testBaseTime

	in := receiptInput("rcp_1", "inst", "ses-1", "prompt-1", base)
	_, err := repo.Prepare(ctx, in)
	require.NoError(t, err)

	unverified, err := repo.MarkUnverified(ctx, "rcp_1")
	require.NoError(t, err)
	require.Equal(t, ReceiptUnverified, unverified.State)
	require.Empty(t, unverified.ServerMsgID)
	require.Zero(t, unverified.QueueSeq)

	// Uncertainty stays blocked: the session is still outstanding, not queued.
	outstanding, err := repo.OutstandingForSession(ctx, "inst", "ses-1")
	require.NoError(t, err)
	require.NotNil(t, outstanding)
	require.Equal(t, "rcp_1", outstanding.ID)
	_, err = repo.Prepare(ctx, receiptInput("rcp_2", "inst", "ses-1", "prompt-2", base.Add(time.Second)))
	require.ErrorIs(t, err, ErrReceiptConflict)
	next, err := repo.NextCompleted(ctx)
	require.NoError(t, err)
	require.Nil(t, next)

	// Unverified cannot submit or complete directly.
	_, err = repo.MarkSubmitted(ctx, "rcp_1", "srv-1", base.Add(time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)
	_, err = repo.MarkCompleted(ctx, "rcp_1", ReceiptOutcomeSucceeded, base.Add(time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)
	_, err = repo.MarkUnverified(ctx, "rcp_1")
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)

	resolved, err := repo.ResolveUnverified(ctx, "rcp_1", "srv-1", base.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptSubmitted, resolved.State)
	require.Equal(t, "srv-1", resolved.ServerMsgID)
	assertTimeMillis(t, base.Add(2*time.Second), resolved.SubmittedAt)

	completed, err := repo.MarkCompleted(ctx, "rcp_1", ReceiptOutcomeSucceeded, base.Add(3*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptCompleted, completed.State)

	// Submitted may become unverified and resolve back preserving fields.
	sub := prepareSubmitted(t, repo, receiptInput("rcp_2", "inst", "ses-2", "prompt-1", base), "srv-2", base.Add(time.Second))
	require.Equal(t, ReceiptSubmitted, sub.State)
	unverified2, err := repo.MarkUnverified(ctx, sub.ID)
	require.NoError(t, err)
	require.Equal(t, "srv-2", unverified2.ServerMsgID)
	assertTimeMillis(t, base.Add(time.Second), unverified2.SubmittedAt)

	_, err = repo.ResolveUnverified(ctx, sub.ID, "srv-other", base.Add(2*time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalid)
	resolved2, err := repo.ResolveUnverified(ctx, sub.ID, "srv-2", base.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptSubmitted, resolved2.State)
	assertTimeMillis(t, base.Add(time.Second), resolved2.SubmittedAt)

	_, err = repo.MarkUnverified(ctx, "rcp_1")
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)
}

func TestReceiptCloseFailedCancelledReleasesSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewReceiptRepository(db)
	base := testBaseTime

	_, err := repo.Prepare(ctx, receiptInput("rcp_1", "inst", "ses-1", "prompt-1", base))
	require.NoError(t, err)
	failed, err := repo.MarkFailed(ctx, "rcp_1", base.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptFailed, failed.State)
	assertTimeMillis(t, base.Add(time.Second), failed.ClosedAt)
	require.Empty(t, failed.Outcome)
	require.Zero(t, failed.QueueSeq)

	outstanding, err := repo.OutstandingForSession(ctx, "inst", "ses-1")
	require.NoError(t, err)
	require.Nil(t, outstanding)
	next, err := repo.NextCompleted(ctx)
	require.NoError(t, err)
	require.Nil(t, next)

	// Session is released for a new prompt id; prompt ids stay unique within identity.
	_, err = repo.Prepare(ctx, receiptInput("rcp_2", "inst", "ses-1", "prompt-1", base.Add(2*time.Second)))
	require.ErrorIs(t, err, ErrReceiptConflict)
	_, err = repo.Prepare(ctx, receiptInput("rcp_3", "inst", "ses-1", "prompt-2", base.Add(2*time.Second)))
	require.NoError(t, err)

	// Closing an already closed or completed receipt is rejected.
	_, err = repo.MarkCancelled(ctx, "rcp_1", base.Add(3*time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)
	prepareCompleted(t, repo, receiptInput("rcp_4", "inst", "ses-4", "prompt-4", base),
		"srv-4", ReceiptOutcomeSucceeded, base.Add(time.Second), base.Add(2*time.Second))
	_, err = repo.MarkFailed(ctx, "rcp_4", base.Add(3*time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)
	_, err = repo.MarkCancelled(ctx, "rcp_4", base.Add(3*time.Second))
	require.ErrorIs(t, err, ErrReceiptInvalidTransition)

	// Submitted and unverified receipts can be cancelled or failed.
	prepareSubmitted(t, repo, receiptInput("rcp_5", "inst", "ses-5", "prompt-5", base), "srv-5", base.Add(time.Second))
	cancelled, err := repo.MarkCancelled(ctx, "rcp_5", base.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptCancelled, cancelled.State)
	require.Equal(t, "srv-5", cancelled.ServerMsgID)
	assertTimeMillis(t, base.Add(2*time.Second), cancelled.ClosedAt)

	_, err = repo.Prepare(ctx, receiptInput("rcp_6", "inst", "ses-6", "prompt-6", base))
	require.NoError(t, err)
	_, err = repo.MarkUnverified(ctx, "rcp_6")
	require.NoError(t, err)
	failedUnverified, err := repo.MarkFailed(ctx, "rcp_6", base.Add(2*time.Second))
	require.NoError(t, err)
	require.Equal(t, ReceiptFailed, failedUnverified.State)
}

func TestReceiptLinkHelperLinksCompletedReceiptToPendingAssistantReply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	receipts := NewReceiptRepository(db)
	dialogue := NewDialogueRepository(db)
	base := testBaseTime

	in := receiptInput("rcp_1", "inst", "ses-1", "prompt-1", base)
	prepareCompleted(t, receipts, in, "srv-1", ReceiptOutcomeSucceeded, base.Add(time.Second), base.Add(2*time.Second))

	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"report question"}, base.Add(3*time.Second))
	require.NoError(t, dialogue.BeginTurn(ctx, turn))
	replyID := string(msgID(2))
	linkAt := base.Add(4 * time.Second)

	tx, err := db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, linkReceiptToReply(ctx, tx, "rcp_1", replyID, linkAt))
	require.NoError(t, tx.Commit())

	linked, err := receipts.Get(ctx, "rcp_1")
	require.NoError(t, err)
	require.Equal(t, ReceiptLinked, linked.State)
	assertTimeMillis(t, linkAt, linked.ClosedAt)

	// The link references the assistant reply, not a user message.
	forReply, err := receipts.ReceiptForReply(ctx, replyID)
	require.NoError(t, err)
	require.NotNil(t, forReply)
	require.Equal(t, "rcp_1", forReply.ID)
	require.Equal(t, ReceiptLinked, forReply.State)

	userReceipt, err := receipts.ReceiptForReply(ctx, string(msgID(1)))
	require.NoError(t, err)
	require.Nil(t, userReceipt)

	// Linked releases the session and leaves the FIFO; no re-report.
	outstanding, err := receipts.OutstandingForSession(ctx, "inst", "ses-1")
	require.NoError(t, err)
	require.Nil(t, outstanding)
	next, err := receipts.NextCompleted(ctx)
	require.NoError(t, err)
	require.Nil(t, next)

	again, err := receipts.Prepare(ctx, receiptInput("rcp_2", "inst", "ses-1", "prompt-2", base.Add(5*time.Second)))
	require.NoError(t, err)
	require.Equal(t, ReceiptPrepared, again.State)

	// Prompt ids stay unique within the identity even after linking.
	_, err = receipts.Prepare(ctx, receiptInput("rcp_3", "inst", "ses-1", "prompt-1", base.Add(5*time.Second)))
	require.ErrorIs(t, err, ErrReceiptConflict)

	// A linked receipt cannot be linked a second time.
	tx, err = db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	err = linkReceiptToReply(ctx, tx, "rcp_1", replyID, base.Add(6*time.Second))
	require.ErrorIs(t, err, ErrReceiptNotReportable)
	require.NoError(t, tx.Rollback())
	reloaded, err := receipts.Get(ctx, "rcp_1")
	require.NoError(t, err)
	require.Equal(t, ReceiptLinked, reloaded.State)
}

func TestReceiptLinkHelperRejectsNonReportableAndInvalidReplies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	receipts := NewReceiptRepository(db)
	dialogue := NewDialogueRepository(db)
	base := testBaseTime

	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"question"}, base)
	require.NoError(t, dialogue.BeginTurn(ctx, turn))
	pendingReply := string(msgID(2))
	userMessage := string(msgID(1))

	// A prepared receipt is not reportable, even with a valid pending reply.
	_, err := receipts.Prepare(ctx, receiptInput("rcp_prep", "inst", "ses-p", "p-1", base))
	require.NoError(t, err)
	tx, err := db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.ErrorIs(t, linkReceiptToReply(ctx, tx, "rcp_prep", pendingReply, base.Add(time.Second)), ErrReceiptNotReportable)
	require.NoError(t, tx.Rollback())

	// User message rejected, including missing reply and completed assistant reply.
	prepareCompleted(t, receipts, receiptInput("rcp_done", "inst", "ses-d", "p-1", base),
		"srv-d", ReceiptOutcomeSucceeded, base.Add(time.Second), base.Add(2*time.Second))
	for _, tc := range []struct {
		name    string
		replyID string
	}{
		{name: "user message", replyID: userMessage},
		{name: "missing reply", replyID: "msg_missing"},
		{name: "empty reply", replyID: " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := db.sql.BeginTxx(ctx, nil)
			require.NoError(t, err)
			err = linkReceiptToReply(ctx, tx, "rcp_done", tc.replyID, base.Add(3*time.Second))
			if tc.replyID == " " {
				require.ErrorIs(t, err, ErrReceiptInvalid)
			} else {
				require.ErrorIs(t, err, ErrReceiptReplyInvalid)
			}
			require.NoError(t, tx.Rollback())
		})
	}

	// A terminal assistant reply is not a valid link target.
	reply := turn.Reply
	require.NoError(t, reply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, reply.AppendDelta("done", base.Add(1500*time.Millisecond)))
	require.NoError(t, reply.Complete(base.Add(2*time.Second), nil))
	require.NoError(t, dialogue.FinalizeReply(ctx, reply))
	tx, err = db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.ErrorIs(t, linkReceiptToReply(ctx, tx, "rcp_done", pendingReply, base.Add(3*time.Second)), ErrReceiptReplyInvalid)
	require.NoError(t, tx.Rollback())

	// Non-completed receipts are not reportable.
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) string
	}{
		{
			name: "prepared",
			setup: func(t *testing.T) string {
				id := "rcp_prep2"
				_, err := receipts.Prepare(ctx, receiptInput(id, "inst", "ses-2", "p-2", base))
				require.NoError(t, err)
				return id
			},
		},
		{
			name: "submitted",
			setup: func(t *testing.T) string {
				id := "rcp_sub"
				prepareSubmitted(t, receipts, receiptInput(id, "inst", "ses-3", "p-3", base), "srv", base.Add(time.Second))
				return id
			},
		},
		{
			name: "unverified",
			setup: func(t *testing.T) string {
				id := "rcp_unv"
				_, err := receipts.Prepare(ctx, receiptInput(id, "inst", "ses-4", "p-4", base))
				require.NoError(t, err)
				_, err = receipts.MarkUnverified(ctx, id)
				require.NoError(t, err)
				return id
			},
		},
		{
			name: "failed",
			setup: func(t *testing.T) string {
				id := "rcp_fail"
				_, err := receipts.Prepare(ctx, receiptInput(id, "inst", "ses-5", "p-5", base))
				require.NoError(t, err)
				_, err = receipts.MarkFailed(ctx, id, base.Add(time.Second))
				require.NoError(t, err)
				return id
			},
		},
		{
			name: "cancelled",
			setup: func(t *testing.T) string {
				id := "rcp_cancel"
				_, err := receipts.Prepare(ctx, receiptInput(id, "inst", "ses-6", "p-6", base))
				require.NoError(t, err)
				_, err = receipts.MarkCancelled(ctx, id, base.Add(time.Second))
				require.NoError(t, err)
				return id
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := tc.setup(t)
			tx, err := db.sql.BeginTxx(ctx, nil)
			require.NoError(t, err)
			require.ErrorIs(t, linkReceiptToReply(ctx, tx, id, pendingReply, base.Add(3*time.Second)), ErrReceiptNotReportable)
			require.NoError(t, tx.Rollback())
		})
	}
	tx, err = db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.ErrorIs(t, linkReceiptToReply(ctx, tx, "rcp_missing", pendingReply, base.Add(3*time.Second)), ErrReceiptNotFound)
	require.NoError(t, tx.Rollback())
}

func TestReceiptLinkHelperRollbackAndReplyUniqueness(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	receipts := NewReceiptRepository(db)
	dialogue := NewDialogueRepository(db)
	base := testBaseTime

	turn1 := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"q1"}, base)
	require.NoError(t, dialogue.BeginTurn(ctx, turn1))
	reply1 := string(msgID(2))

	prepareCompleted(t, receipts, receiptInput("rcp_a", "inst", "ses-a", "p-a", base),
		"srv-a", ReceiptOutcomeSucceeded, base.Add(time.Second), base.Add(2*time.Second))
	prepareCompleted(t, receipts, receiptInput("rcp_b", "inst", "ses-b", "p-b", base),
		"srv-b", ReceiptOutcomeFailed, base.Add(time.Second), base.Add(2*time.Second))

	// Rolled-back link leaves receipt completed and no link row.
	tx, err := db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, linkReceiptToReply(ctx, tx, "rcp_a", reply1, base.Add(3*time.Second)))
	require.NoError(t, tx.Rollback())
	stillCompleted, err := receipts.Get(ctx, "rcp_a")
	require.NoError(t, err)
	require.Equal(t, ReceiptCompleted, stillCompleted.State)
	require.Zero(t, stillCompleted.ClosedAt)
	forReply, err := receipts.ReceiptForReply(ctx, reply1)
	require.NoError(t, err)
	require.Nil(t, forReply)
	require.Equal(t, 0, rowCount(t, db, "background_report_links"))

	// Link rcp_a to reply1 and commit.
	tx, err = db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, linkReceiptToReply(ctx, tx, "rcp_a", reply1, base.Add(3*time.Second)))
	require.NoError(t, tx.Commit())

	// A second receipt cannot share the same reply id.
	tx, err = db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	err = linkReceiptToReply(ctx, tx, "rcp_b", reply1, base.Add(4*time.Second))
	require.ErrorIs(t, err, ErrReceiptConflict)
	require.NoError(t, tx.Rollback())
	stillB, err := receipts.Get(ctx, "rcp_b")
	require.NoError(t, err)
	require.Equal(t, ReceiptCompleted, stillB.State)

	// FIFO advances to the next completed receipt after the first is linked.
	reply := turn1.Reply
	require.NoError(t, reply.StartStreaming(base.Add(3*time.Second)))
	require.NoError(t, reply.AppendDelta("done", base.Add(3500*time.Millisecond)))
	require.NoError(t, reply.Complete(base.Add(4*time.Second), nil))
	require.NoError(t, dialogue.FinalizeReply(ctx, reply))
	turn2 := mustTurn(t, []convdomain.MessageID{msgID(3)}, msgID(4), []string{"q2"}, base.Add(4*time.Second))
	require.NoError(t, dialogue.BeginTurn(ctx, turn2))
	reply2 := string(msgID(4))
	tx, err = db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, linkReceiptToReply(ctx, tx, "rcp_b", reply2, base.Add(5*time.Second)))
	require.NoError(t, tx.Commit())

	next, err := receipts.NextCompleted(ctx)
	require.NoError(t, err)
	require.Nil(t, next)
	linkedB, err := receipts.ReceiptForReply(ctx, reply2)
	require.NoError(t, err)
	require.NotNil(t, linkedB)
	require.Equal(t, ReceiptOutcomeFailed, linkedB.Outcome)
}

func TestReceiptLinkHelperUnknownReceiptNotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	dialogue := NewDialogueRepository(db)
	base := testBaseTime

	turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"q"}, base)
	require.NoError(t, dialogue.BeginTurn(ctx, turn))
	tx, err := db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	err = linkReceiptToReply(ctx, tx, "rcp_missing", string(msgID(2)), base.Add(time.Second))
	require.ErrorIs(t, err, ErrReceiptNotFound)
	require.NoError(t, tx.Rollback())
}
