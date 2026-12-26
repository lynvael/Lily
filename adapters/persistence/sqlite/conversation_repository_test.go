package sqlite

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

var testBaseTime = time.Date(2026, 1, 2, 3, 4, 5, 123_000_000, time.UTC)

func convID(n int) convdomain.ConversationID {
	return convdomain.ConversationID(fmt.Sprintf("conv_018f0000-0000-7000-8000-%012d", n))
}

func msgID(n int) convdomain.MessageID {
	return convdomain.MessageID(fmt.Sprintf("msg_018f0000-0000-7000-8000-%012d", n))
}

func mustMessage(
	t *testing.T,
	id convdomain.MessageID,
	role convdomain.Role,
	content string,
	status convdomain.MessageStatus,
	createdAt, updatedAt time.Time,
) convdomain.Message {
	t.Helper()
	m, err := convdomain.RestoreMessage(id, role, content, status, createdAt, updatedAt, convdomain.RestoredArtifacts{}, nil)
	require.NoError(t, err)
	return m
}

func mustConversation(
	t *testing.T,
	id convdomain.ConversationID,
	title string,
	createdAt, updatedAt time.Time,
	messages ...convdomain.Message,
) *convdomain.Conversation {
	t.Helper()
	c, err := convdomain.RestoreConversation(id, title, createdAt, updatedAt, messages)
	require.NoError(t, err)
	return c
}

func streamingFixture(t *testing.T, id convdomain.ConversationID) *convdomain.Conversation {
	t.Helper()
	base := testBaseTime
	user := mustMessage(t, msgID(1), convdomain.RoleUser, "hello",
		convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second))
	assistant := mustMessage(t, msgID(2), convdomain.RoleAssistant, "Hel",
		convdomain.MessageStreaming, base.Add(2*time.Second), base.Add(2*time.Second))
	return mustConversation(t, id, "Chat", base, base.Add(2*time.Second), user, assistant)
}

func assertConversationStored(t *testing.T, want, got *convdomain.Conversation) {
	t.Helper()
	require.Equal(t, want.ID(), got.ID())
	require.Equal(t, want.Title(), got.Title())
	assertTimeMillis(t, want.CreatedAt(), got.CreatedAt())
	assertTimeMillis(t, want.UpdatedAt(), got.UpdatedAt())

	wantMsgs := want.Messages()
	gotMsgs := got.Messages()
	require.Len(t, gotMsgs, len(wantMsgs))
	for i := range wantMsgs {
		w, g := wantMsgs[i], gotMsgs[i]
		require.Equal(t, w.ID(), g.ID(), "message %d id", i)
		require.Equal(t, w.Role(), g.Role(), "message %d role", i)
		require.Equal(t, w.Text(), g.Text(), "message %d text", i)
		require.Equal(t, w.Status(), g.Status(), "message %d status", i)
		require.Equal(t, w.Reasoning(), g.Reasoning(), "message %d reasoning", i)
		require.Equal(t, w.ToolCalls(), g.ToolCalls(), "message %d tool calls", i)
		assertTimeMillis(t, w.CreatedAt(), g.CreatedAt())
		assertTimeMillis(t, w.UpdatedAt(), g.UpdatedAt())
	}
	require.Empty(t, got.PullEvents())
}

func assertTimeMillis(t *testing.T, want, got time.Time) {
	t.Helper()
	require.Equal(t, time.UTC, got.Location())
	require.True(t, want.UTC().Truncate(time.Millisecond).Equal(got),
		"want %s, got %s", want.UTC().Truncate(time.Millisecond), got)
}

func TestConversationRepositoryRoundTrip(t *testing.T) {
	base := testBaseTime
	tests := []struct {
		name     string
		messages []convdomain.Message
	}{
		{
			name:     "empty conversation",
			messages: nil,
		},
		{
			name: "user and completed assistant",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base),
				mustMessage(t, msgID(2), convdomain.RoleAssistant, "hello", convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second)),
			},
		},
		{
			name: "pending assistant",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleAssistant, "partial", convdomain.MessagePending, base, base),
			},
		},
		{
			name: "streaming assistant",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleAssistant, "part", convdomain.MessageStreaming, base, base),
			},
		},
		{
			name: "failed assistant",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleAssistant, "part", convdomain.MessageFailed, base, base.Add(time.Second)),
			},
		},
		{
			name: "cancelled assistant",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleAssistant, "part", convdomain.MessageCancelled, base, base.Add(time.Second)),
			},
		},
		{
			name: "system and user messages",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleSystem, "be nice", convdomain.MessageCompleted, base, base),
				mustMessage(t, msgID(2), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second)),
			},
		},
		{
			name: "sub-millisecond times truncated",
			messages: []convdomain.Message{
				mustMessage(t, msgID(1), convdomain.RoleUser, "hi", convdomain.MessageCompleted,
					base.Add(1500*time.Nanosecond), base.Add(2*time.Second+987_654_321*time.Nanosecond)),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)

			conv := mustConversation(t, convID(1), "Chat title", base, base.Add(3*time.Second), tc.messages...)

			require.NoError(t, repo.Save(ctx, conv))
			got, err := repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, got)

			require.NoError(t, repo.Save(ctx, conv))
			gotAgain, err := repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, gotAgain)
		})
	}
}

func TestConversationRepositoryPreservesMessageOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	// created_at deliberately does not match the aggregate order.
	msgs := []convdomain.Message{
		mustMessage(t, msgID(1), convdomain.RoleUser, "first", convdomain.MessageCompleted, base.Add(2*time.Second), base.Add(2*time.Second)),
		mustMessage(t, msgID(2), convdomain.RoleAssistant, "second", convdomain.MessageCompleted, base, base),
		mustMessage(t, msgID(3), convdomain.RoleUser, "third", convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second)),
	}
	conv := mustConversation(t, convID(1), "Chat", base, base.Add(2*time.Second), msgs...)

	require.NoError(t, repo.Save(ctx, conv))
	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, got)

	rows, err := db.sql.QueryContext(ctx,
		`SELECT id, position FROM messages WHERE conversation_id = ? ORDER BY position`,
		string(conv.ID()),
	)
	require.NoError(t, err)
	defer rows.Close()
	wantIDs := []string{string(msgID(1)), string(msgID(2)), string(msgID(3))}
	var gotIDs []string
	var pos int
	for rows.Next() {
		var id string
		var gotPos int
		require.NoError(t, rows.Scan(&id, &gotPos))
		require.Equal(t, pos, gotPos)
		gotIDs = append(gotIDs, id)
		pos++
	}
	require.NoError(t, rows.Err())
	require.Equal(t, wantIDs, gotIDs)
}

func TestConversationRepositorySaveUpdatesDeltaAndStatus(t *testing.T) {
	base := testBaseTime
	tests := []struct {
		name          string
		startStatus   convdomain.MessageStatus
		startText     string
		delta         string
		transition    func(t *testing.T, c *convdomain.Conversation, id convdomain.MessageID, now time.Time)
		wantStatus    convdomain.MessageStatus
		wantText      string
		wantUpdatedAt time.Time
	}{
		{
			name:        "streaming delta then complete",
			startStatus: convdomain.MessageStreaming,
			startText:   "Hel",
			delta:       "lo",
			transition: func(t *testing.T, c *convdomain.Conversation, id convdomain.MessageID, now time.Time) {
				require.NoError(t, c.CompleteAssistantReply(id, now, nil))
			},
			wantStatus:    convdomain.MessageCompleted,
			wantText:      "Hello",
			wantUpdatedAt: base.Add(4 * time.Second),
		},
		{
			name:        "streaming delta then fail",
			startStatus: convdomain.MessageStreaming,
			startText:   "Hel",
			delta:       "lo",
			transition: func(t *testing.T, c *convdomain.Conversation, id convdomain.MessageID, now time.Time) {
				require.NoError(t, c.FailAssistantReply(id, "provider error", now, nil))
			},
			wantStatus:    convdomain.MessageFailed,
			wantText:      "Hello",
			wantUpdatedAt: base.Add(4 * time.Second),
		},
		{
			name:        "streaming delta then cancel",
			startStatus: convdomain.MessageStreaming,
			startText:   "Hel",
			delta:       "lo",
			transition: func(t *testing.T, c *convdomain.Conversation, id convdomain.MessageID, now time.Time) {
				require.NoError(t, c.CancelAssistantReply(id, now, nil))
			},
			wantStatus:    convdomain.MessageCancelled,
			wantText:      "Hello",
			wantUpdatedAt: base.Add(4 * time.Second),
		},
		{
			name:        "pending then cancel",
			startStatus: convdomain.MessagePending,
			startText:   "partial",
			delta:       "",
			transition: func(t *testing.T, c *convdomain.Conversation, id convdomain.MessageID, now time.Time) {
				require.NoError(t, c.CancelAssistantReply(id, now, nil))
			},
			wantStatus:    convdomain.MessageCancelled,
			wantText:      "partial",
			wantUpdatedAt: base.Add(4 * time.Second),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)

			user := mustMessage(t, msgID(1), convdomain.RoleUser, "hi",
				convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second))
			assistant := mustMessage(t, msgID(2), convdomain.RoleAssistant, tc.startText,
				tc.startStatus, base.Add(2*time.Second), base.Add(2*time.Second))
			conv := mustConversation(t, convID(1), "Chat", base, base.Add(2*time.Second), user, assistant)

			require.NoError(t, repo.Save(ctx, conv))
			got, err := repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, got)

			current := base.Add(2 * time.Second)
			if tc.delta != "" {
				deltaAt := base.Add(3 * time.Second)
				require.NoError(t, conv.AppendAssistantDelta(assistant.ID(), tc.delta, deltaAt))
				require.NoError(t, repo.Save(ctx, conv))

				got, err = repo.Get(ctx, conv.ID())
				require.NoError(t, err)
				assertConversationStored(t, conv, got)
				gotAssistant := got.Messages()[1]
				require.Equal(t, tc.startText+tc.delta, gotAssistant.Text())
				require.Equal(t, tc.startStatus, gotAssistant.Status())
				assertTimeMillis(t, deltaAt, gotAssistant.UpdatedAt())
				current = deltaAt
			}

			tc.transition(t, conv, assistant.ID(), tc.wantUpdatedAt)
			require.NoError(t, repo.Save(ctx, conv))
			got, err = repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, got)

			gotAssistant := got.Messages()[1]
			require.Equal(t, tc.wantText, gotAssistant.Text())
			require.Equal(t, tc.wantStatus, gotAssistant.Status())
			assertTimeMillis(t, tc.wantUpdatedAt, gotAssistant.UpdatedAt())
			require.False(t, tc.wantUpdatedAt.Before(current))

			// Saving the unchanged aggregate is a no-op and must succeed.
			require.NoError(t, repo.Save(ctx, conv))
			gotAgain, err := repo.Get(ctx, conv.ID())
			require.NoError(t, err)
			assertConversationStored(t, conv, gotAgain)
		})
	}
}

func TestConversationRepositoryNotFound(t *testing.T) {
	tests := []struct {
		name string
		op   func(repo *ConversationRepository, ctx context.Context, id convdomain.ConversationID) error
	}{
		{
			name: "get",
			op: func(repo *ConversationRepository, ctx context.Context, id convdomain.ConversationID) error {
				conv, err := repo.Get(ctx, id)
				if conv != nil {
					t.Errorf("expected nil conversation")
				}
				return err
			},
		},
		{
			name: "delete",
			op: func(repo *ConversationRepository, ctx context.Context, id convdomain.ConversationID) error {
				return repo.Delete(ctx, id)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			repo := NewConversationRepository(newTestDB(t))
			err := tc.op(repo, ctx, convID(404))
			require.ErrorIs(t, err, convports.ErrNotFound)
		})
	}
}

func TestConversationRepositoryList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	empty, err := repo.List(ctx)
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)

	c1 := mustConversation(t, convID(1), "first", base, base.Add(10*time.Second))
	c2 := mustConversation(t, convID(2), "second", base, base.Add(20*time.Second))
	c3 := mustConversation(t, convID(3), "third", base, base.Add(20*time.Second))
	for _, c := range []*convdomain.Conversation{c1, c2, c3} {
		require.NoError(t, repo.Save(ctx, c))
	}

	got, err := repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []convports.ConversationSummary{
		{ID: c3.ID(), Title: c3.Title(), UpdatedAt: c3.UpdatedAt()},
		{ID: c2.ID(), Title: c2.Title(), UpdatedAt: c2.UpdatedAt()},
		{ID: c1.ID(), Title: c1.Title(), UpdatedAt: c1.UpdatedAt()},
	}, got)

	require.NoError(t, repo.Delete(ctx, c2.ID()))
	got, err = repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []convports.ConversationSummary{
		{ID: c3.ID(), Title: c3.Title(), UpdatedAt: c3.UpdatedAt()},
		{ID: c1.ID(), Title: c1.Title(), UpdatedAt: c1.UpdatedAt()},
	}, got)
}

func TestConversationRepositoryDeleteCascades(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)

	conv := streamingFixture(t, convID(1))
	require.NoError(t, repo.Save(ctx, conv))

	_, err := db.sql.ExecContext(ctx,
		`INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at)
		 VALUES ('bind_1', 'discord', 'chan-1', ?, 1)`,
		string(conv.ID()),
	)
	require.NoError(t, err)

	require.NoError(t, repo.Delete(ctx, conv.ID()))

	_, err = repo.Get(ctx, conv.ID())
	require.ErrorIs(t, err, convports.ErrNotFound)
	require.ErrorIs(t, repo.Delete(ctx, conv.ID()), convports.ErrNotFound)

	for _, table := range []string{"conversations", "messages", "channel_bindings"} {
		require.Equal(t, 0, rowCount(t, db, table), "table %s", table)
	}
}

func TestConversationRepositoryCorruptData(t *testing.T) {
	base := testBaseTime
	corruptTests := []struct {
		name    string
		corrupt func(t *testing.T, db *DB, id convdomain.ConversationID)
	}{
		{
			name: "unknown role",
			corrupt: func(t *testing.T, db *DB, id convdomain.ConversationID) {
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE messages SET role = 'tool' WHERE id = ?`, string(msgID(1)))
			},
		},
		{
			name: "unknown status",
			corrupt: func(t *testing.T, db *DB, id convdomain.ConversationID) {
				execSQL(t, db, `PRAGMA ignore_check_constraints = ON`)
				execSQL(t, db, `UPDATE messages SET status = 'done' WHERE id = ?`, string(msgID(2)))
			},
		},
		{
			name: "two active generations",
			corrupt: func(t *testing.T, db *DB, id convdomain.ConversationID) {
				execSQL(t, db,
					`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
					 VALUES (?, ?, 2, 'assistant', 'other', 'pending', ?, ?)`,
					string(msgID(3)), string(id),
					base.Add(3*time.Second).UnixMilli(), base.Add(3*time.Second).UnixMilli(),
				)
			},
		},
		{
			name: "conversation updated_at before created_at",
			corrupt: func(t *testing.T, db *DB, id convdomain.ConversationID) {
				execSQL(t, db,
					`UPDATE conversations SET updated_at = created_at - 1 WHERE id = ?`,
					string(id),
				)
			},
		},
		{
			name: "message updated_at before created_at",
			corrupt: func(t *testing.T, db *DB, id convdomain.ConversationID) {
				execSQL(t, db,
					`UPDATE messages SET updated_at = created_at - 1 WHERE id = ?`,
					string(msgID(1)),
				)
			},
		},
		{
			name: "blank title",
			corrupt: func(t *testing.T, db *DB, id convdomain.ConversationID) {
				execSQL(t, db, `UPDATE conversations SET title = '   ' WHERE id = ?`, string(id))
			},
		},
	}

	for _, tc := range corruptTests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)

			id := convID(1)
			conv := streamingFixture(t, id)
			require.NoError(t, repo.Save(ctx, conv))

			tc.corrupt(t, db, id)

			got, err := repo.Get(ctx, id)
			require.ErrorIs(t, err, ErrCorruptData)
			require.Nil(t, got)
		})
	}
}

func execSQL(t *testing.T, db *DB, query string, args ...any) {
	t.Helper()
	_, err := db.sql.ExecContext(context.Background(), query, args...)
	require.NoError(t, err)
}

func TestConversationRepositoryContextCancellation(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()

	ctxKinds := []struct {
		name    string
		ctx     context.Context
		wantErr error
	}{
		{name: "canceled", ctx: canceled, wantErr: context.Canceled},
		{name: "deadline exceeded", ctx: expired, wantErr: context.DeadlineExceeded},
	}

	ops := []struct {
		name string
		op   func(repo *ConversationRepository, ctx context.Context, conv *convdomain.Conversation) error
	}{
		{
			name: "get",
			op: func(repo *ConversationRepository, ctx context.Context, conv *convdomain.Conversation) error {
				_, err := repo.Get(ctx, conv.ID())
				return err
			},
		},
		{
			name: "save",
			op: func(repo *ConversationRepository, ctx context.Context, conv *convdomain.Conversation) error {
				return repo.Save(ctx, conv)
			},
		},
		{
			name: "delete",
			op: func(repo *ConversationRepository, ctx context.Context, conv *convdomain.Conversation) error {
				return repo.Delete(ctx, conv.ID())
			},
		},
		{
			name: "list",
			op: func(repo *ConversationRepository, ctx context.Context, conv *convdomain.Conversation) error {
				_, err := repo.List(ctx)
				return err
			},
		},
	}

	for _, ck := range ctxKinds {
		for _, op := range ops {
			t.Run(ck.name+"/"+op.name, func(t *testing.T) {
				t.Parallel()
				db := newTestDB(t)
				repo := NewConversationRepository(db)
				conv := streamingFixture(t, convID(1))
				require.NoError(t, repo.Save(context.Background(), conv))

				err := op.op(repo, ck.ctx, conv)
				require.ErrorIs(t, err, ck.wantErr)

				stored, getErr := repo.Get(context.Background(), conv.ID())
				require.NoError(t, getErr)
				assertConversationStored(t, conv, stored)
			})
		}
	}
}

func TestConversationRepositorySaveRollsBackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	m1 := mustMessage(t, msgID(1), convdomain.RoleUser, "a1", convdomain.MessageCompleted, base, base)
	m2 := mustMessage(t, msgID(2), convdomain.RoleAssistant, "a2", convdomain.MessageCompleted, base, base)
	convA := mustConversation(t, convID(10), "A", base, base, m1, m2)
	require.NoError(t, repo.Save(ctx, convA))

	m3 := mustMessage(t, msgID(3), convdomain.RoleUser, "b1", convdomain.MessageCompleted, base, base)
	convB := mustConversation(t, convID(11), "B", base, base, m3)
	require.NoError(t, repo.Save(ctx, convB))

	// Reusing m1 in conversation B clashes on UNIQUE(conversation_id, position) with m3.
	conflicting := mustConversation(t, convID(11), "B changed", base, base, m1, m3)
	require.Error(t, repo.Save(ctx, conflicting))

	storedA, err := repo.Get(ctx, convA.ID())
	require.NoError(t, err)
	assertConversationStored(t, convA, storedA)

	storedB, err := repo.Get(ctx, convB.ID())
	require.NoError(t, err)
	assertConversationStored(t, convB, storedB)
}

func TestConversationRepositoryConcurrentAccess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	const workers = 8
	convs := make([]*convdomain.Conversation, 0, workers)
	for i := 1; i <= workers; i++ {
		user := mustMessage(t, msgID(100+i), convdomain.RoleUser, fmt.Sprintf("hi %d", i),
			convdomain.MessageCompleted, base, base)
		convs = append(convs, mustConversation(t, convID(i), fmt.Sprintf("Chat %d", i), base, base, user))
	}

	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i, conv := range convs {
		wg.Add(1)
		go func(n int, c *convdomain.Conversation) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if err := repo.Save(ctx, c); err != nil {
					errCh <- fmt.Errorf("save %d: %w", n, err)
					return
				}
				got, err := repo.Get(ctx, c.ID())
				if err != nil {
					errCh <- fmt.Errorf("get %d: %w", n, err)
					return
				}
				if got.Title() != c.Title() || len(got.Messages()) != 1 {
					errCh <- fmt.Errorf("unexpected round trip for %d", n)
					return
				}
				if _, err := repo.List(ctx); err != nil {
					errCh <- fmt.Errorf("list: %w", err)
					return
				}
			}
		}(i, conv)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}

	got, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, got, workers)
}
