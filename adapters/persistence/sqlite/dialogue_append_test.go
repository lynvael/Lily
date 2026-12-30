package sqlite

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func mustUserMessages(
	t *testing.T,
	ids []convdomain.MessageID,
	texts []string,
	now time.Time,
) []convdomain.Message {
	t.Helper()
	messages, err := convdomain.NewUserMessages(ids, texts, now)
	require.NoError(t, err)
	return messages
}

func TestDialogueRepositoryAppendUserMessagesAtomicOrderAndContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime

	seed := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"old question"}, base)
	require.NoError(t, repo.BeginTurn(ctx, seed))
	oldReply := seed.Reply
	require.NoError(t, oldReply.StartStreaming(base.Add(time.Second)))
	require.NoError(t, oldReply.AppendDelta("old answer", base.Add(1500*time.Millisecond)))
	require.NoError(t, oldReply.Complete(base.Add(2*time.Second), nil))
	require.NoError(t, repo.FinalizeReply(ctx, oldReply))

	appendAt := base.Add(3 * time.Second)
	messages := mustUserMessages(t,
		[]convdomain.MessageID{msgID(3), msgID(4)},
		[]string{" pending ", "current"},
		appendAt,
	)
	require.NoError(t, repo.AppendUserMessages(ctx, messages))
	require.Equal(t, 4, rowCount(t, db, "messages"))

	history := readAllHistory(t, repo)
	require.Len(t, history, 4)
	require.Less(t, history[2].Seq, history[3].Seq)
	for i, want := range []struct {
		id   convdomain.MessageID
		text string
	}{{msgID(3), "pending"}, {msgID(4), "current"}} {
		msg := history[i+2].Message
		require.Equal(t, want.id, msg.ID())
		require.Equal(t, convdomain.RoleUser, msg.Role())
		require.Equal(t, convdomain.MessageCompleted, msg.Status())
		require.Equal(t, want.text, msg.Text())
		assertTimeMillis(t, appendAt, msg.CreatedAt())
		assertTimeMillis(t, appendAt, msg.UpdatedAt())
		require.Nil(t, msg.Stats())
		require.Empty(t, msg.Reasoning())
		require.Empty(t, msg.ToolCalls())
		require.Nil(t, msg.Activity())
	}

	page, err := repo.ContextGroups(ctx, convports.ContextQuery{PreserveThinking: true, Limit: 10})
	require.NoError(t, err)
	require.False(t, page.HasMore)
	require.Len(t, page.Groups, 2)
	require.Equal(t, int64(3), page.Groups[0].Seq)
	require.Equal(t, []string{"pending", "current"}, contextTexts(page.Groups[0]))
	require.Equal(t, int64(1), page.Groups[1].Seq)
	require.Equal(t, []string{"old question", "old answer"}, contextTexts(page.Groups[1]))

	next := mustTurn(t, []convdomain.MessageID{msgID(5)}, msgID(6), []string{"next"}, base.Add(4*time.Second))
	require.NoError(t, repo.BeginTurn(ctx, next))
	page, err = repo.ContextGroups(ctx, convports.ContextQuery{PreserveThinking: true, Limit: 10})
	require.NoError(t, err)
	require.False(t, page.HasMore)
	require.Len(t, page.Groups, 2)
	require.Equal(t, int64(3), page.Groups[0].Seq)
	require.Equal(t, []string{"pending", "current", "next"}, contextTexts(page.Groups[0]))
	require.Equal(t, []string{"old question", "old answer"}, contextTexts(page.Groups[1]))
}

func TestDialogueRepositoryAppendUserMessagesRejectsActiveReply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := testBaseTime
	tests := []struct {
		name      string
		streaming bool
	}{
		{name: "pending reply"},
		{name: "streaming reply", streaming: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			repo := NewDialogueRepository(db)
			turn := mustTurn(t, []convdomain.MessageID{msgID(1)}, msgID(2), []string{"active"}, base)
			if tc.streaming {
				require.NoError(t, turn.StartReplyStreaming(base.Add(time.Second)))
				require.NoError(t, repo.BeginTurn(ctx, turn))
			} else {
				require.NoError(t, repo.BeginTurn(ctx, turn))
			}
			messages := mustUserMessages(t,
				[]convdomain.MessageID{msgID(3), msgID(4)},
				[]string{"pending", "current"},
				base.Add(2*time.Second),
			)
			err := repo.AppendUserMessages(ctx, messages)
			require.ErrorIs(t, err, convdomain.ErrGenerationInProgress)
			require.Equal(t, 2, rowCount(t, db, "messages"))

			reply := turn.Reply
			require.NoError(t, reply.Fail("done", base.Add(3*time.Second), nil))
			require.NoError(t, repo.FinalizeReply(ctx, reply))
			require.NoError(t, repo.AppendUserMessages(ctx, messages))
			require.Equal(t, 4, rowCount(t, db, "messages"))
		})
	}
}

func TestDialogueRepositoryAppendUserMessagesValidationWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := testBaseTime
	tests := []struct {
		name     string
		messages func(t *testing.T) []convdomain.Message
		wantErr  error
		wantText string
	}{
		{
			name:     "empty batch",
			messages: func(*testing.T) []convdomain.Message { return nil },
			wantErr:  convdomain.ErrEmptyMessage,
		},
		{
			name: "non-user role",
			messages: func(t *testing.T) []convdomain.Message {
				return []convdomain.Message{
					mustMessage(t, msgID(1), convdomain.RoleAssistant, "x", convdomain.MessageCompleted, base, base),
				}
			},
			wantErr: convdomain.ErrInvalidMessageState,
		},
		{
			name: "non-completed status",
			messages: func(t *testing.T) []convdomain.Message {
				return []convdomain.Message{
					mustMessage(t, msgID(1), convdomain.RoleUser, "x", convdomain.MessageFailed, base, base),
				}
			},
			wantErr: convdomain.ErrInvalidMessageState,
		},
		{
			name: "blank text",
			messages: func(t *testing.T) []convdomain.Message {
				return []convdomain.Message{
					mustMessage(t, msgID(1), convdomain.RoleUser, "   ", convdomain.MessageCompleted, base, base),
				}
			},
			wantErr: convdomain.ErrEmptyMessage,
		},
		{
			name: "duplicate id",
			messages: func(t *testing.T) []convdomain.Message {
				return []convdomain.Message{
					mustMessage(t, msgID(1), convdomain.RoleUser, "a", convdomain.MessageCompleted, base, base),
					mustMessage(t, msgID(1), convdomain.RoleUser, "b", convdomain.MessageCompleted, base, base),
				}
			},
			wantText: "duplicate message id",
		},
		{
			name: "updated before created",
			messages: func(t *testing.T) []convdomain.Message {
				return []convdomain.Message{
					mustMessage(t, msgID(1), convdomain.RoleUser, "x", convdomain.MessageCompleted,
						base.Add(time.Second), base),
				}
			},
			wantText: "updated_at before created_at",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			repo := NewDialogueRepository(db)
			err := repo.AppendUserMessages(ctx, tc.messages(t))
			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			if tc.wantText != "" {
				require.ErrorContains(t, err, tc.wantText)
			}
			require.Equal(t, 0, rowCount(t, db, "messages"))
		})
	}
}

func TestDialogueRepositoryAppendUserMessagesRollsBackOnInsertFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	base := testBaseTime
	messages := mustUserMessages(t,
		[]convdomain.MessageID{msgID(1), msgID(2)},
		[]string{"first", "second"},
		base,
	)
	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_append BEFORE INSERT ON messages
		 WHEN NEW.id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected append failure'); END`,
		string(msgID(2)),
	))
	err := repo.AppendUserMessages(ctx, messages)
	require.ErrorContains(t, err, "injected append failure")
	require.Equal(t, 0, rowCount(t, db, "messages"))

	execSQL(t, db, `DROP TRIGGER reject_append`)
	require.NoError(t, repo.AppendUserMessages(ctx, messages))
	require.Equal(t, 2, rowCount(t, db, "messages"))
	history := readAllHistory(t, repo)
	require.Len(t, history, 2)
	require.Equal(t, "first", history[0].Message.Text())
	require.Equal(t, "second", history[1].Message.Text())
}
