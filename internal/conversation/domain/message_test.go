package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func TestNewTurnUserMessagesStoredCompleted(t *testing.T) {
	id := mustMessageID(t)
	replyID := mustMessageID(t)
	later := testNow.Add(time.Hour)
	turn, err := domain.NewTurn([]domain.MessageID{id}, replyID, []string{"  hi  "}, later)
	require.NoError(t, err)
	msg := turn.UserMessages[0]
	require.Equal(t, id, msg.ID())
	require.Equal(t, domain.RoleUser, msg.Role())
	require.Equal(t, domain.MessageCompleted, msg.Status())
	require.Equal(t, "hi", msg.Text())
	require.True(t, msg.CreatedAt().Equal(later))
	require.True(t, msg.UpdatedAt().Equal(later))
	require.Nil(t, msg.Stats())
	require.Nil(t, msg.ToolCalls())
	require.Nil(t, msg.Activity())

	_, err = domain.NewTurn([]domain.MessageID{domain.MessageID("bad")}, replyID, []string{"hi"}, later)
	require.Error(t, err)
	_, err = domain.NewTurn([]domain.MessageID{id}, domain.MessageID("bad"), []string{"hi"}, later)
	require.Error(t, err)
}

func TestTurnCloneIsDeepCopy(t *testing.T) {
	userID, replyID := mustMessageID(t), mustMessageID(t)
	turn, err := domain.NewTurn([]domain.MessageID{userID}, replyID, []string{"hi"}, testNow)
	require.NoError(t, err)
	require.NoError(t, turn.StartReplyStreaming(testNow))
	require.NoError(t, turn.Reply.StartRound(testNow))
	require.NoError(t, turn.Reply.AppendDelta("text", testNow))
	clone := turn.Clone()
	require.NoError(t, turn.Reply.AppendDelta(" more", testNow))
	require.Equal(t, "text", clone.Reply.Text())
	require.Equal(t, "text more", turn.Reply.Text())
	clone.UserMessages[0] = domain.Message{}
	require.Equal(t, "hi", turn.UserMessages[0].Text())
}

func TestReplyLifecycleStateRules(t *testing.T) {
	id := mustMessageID(t)

	t.Run("delta requires streaming", func(t *testing.T) {
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		err = reply.AppendDelta("x", testNow)
		require.ErrorIs(t, err, domain.ErrInvalidMessageState)
		require.NoError(t, reply.AppendDelta("", testNow))
		require.Empty(t, reply.Text())
	})

	t.Run("complete and fail from completed forbidden", func(t *testing.T) {
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.StartStreaming(testNow))
		require.NoError(t, reply.AppendDelta("ok", testNow))
		require.NoError(t, reply.Complete(testNow, nil))
		require.ErrorIs(t, reply.Fail("boom", testNow, nil), domain.ErrInvalidMessageState)
		require.ErrorIs(t, reply.Cancel(testNow, nil), domain.ErrInvalidMessageState)
		require.ErrorIs(t, reply.StartStreaming(testNow), domain.ErrInvalidMessageState)
	})

	t.Run("fail from pending", func(t *testing.T) {
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.Fail("interrupted by restart", testNow, nil))
		require.Equal(t, domain.MessageFailed, reply.Status())
		require.ErrorIs(t, reply.Fail("again", testNow, nil), domain.ErrInvalidMessageState)
		require.ErrorIs(t, reply.Cancel(testNow, nil), domain.ErrInvalidMessageState)
		require.True(t, reply.UpdatedAt().Equal(testNow))
	})

	t.Run("cancel from pending", func(t *testing.T) {
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		require.NoError(t, reply.Cancel(testNow, nil))
		require.Equal(t, domain.MessageCancelled, reply.Status())
	})

	t.Run("round requires streaming and open round", func(t *testing.T) {
		reply, err := domain.NewPendingReply(id, testNow)
		require.NoError(t, err)
		require.ErrorIs(t, reply.StartRound(testNow), domain.ErrInvalidMessageState)
		require.NoError(t, reply.StartStreaming(testNow))
		require.ErrorIs(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow), domain.ErrInvalidMessageState)
		require.NoError(t, reply.StartRound(testNow))
		require.ErrorIs(t, reply.StartRound(testNow), domain.ErrInvalidMessageState)
		require.ErrorIs(t, reply.EndRound(domain.ActivityBoundaryOpen, testNow), domain.ErrInvalidReplyActivity)
		require.NoError(t, reply.EndRound(domain.ActivityBoundaryToolCalls, testNow))
		require.ErrorIs(t, reply.EndRound(domain.ActivityBoundaryCompleted, testNow), domain.ErrInvalidMessageState)
	})
}

func TestRestoreMessageValidatesRoleAndStatus(t *testing.T) {
	tests := []struct {
		name    string
		role    domain.Role
		status  domain.MessageStatus
		wantErr bool
	}{
		{name: "valid assistant streaming", role: domain.RoleAssistant, status: domain.MessageStreaming},
		{name: "valid user completed", role: domain.RoleUser, status: domain.MessageCompleted},
		{name: "tool role rejected", role: domain.RoleTool, status: domain.MessageCompleted, wantErr: true},
		{name: "unknown role", role: domain.Role("weird"), status: domain.MessageCompleted, wantErr: true},
		{name: "unknown status", role: domain.RoleUser, status: domain.MessageStatus("weird"), wantErr: true},
		{name: "active user message", role: domain.RoleUser, status: domain.MessagePending, wantErr: true},
		{name: "streaming user message", role: domain.RoleUser, status: domain.MessageStreaming, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.RestoreMessage(
				mustMessageID(t), tc.role, "", tc.status, testNow, testNow,
				domain.RestoredArtifacts{}, nil,
			)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("invalid message id rejected", func(t *testing.T) {
		_, err := domain.RestoreMessage(
			domain.MessageID("bad-id"), domain.RoleUser, "hi", domain.MessageCompleted,
			testNow, testNow, domain.RestoredArtifacts{}, nil,
		)
		require.Error(t, err)
	})
}
