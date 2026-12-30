package sqlite

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
)

func insertContextMessage(
	t *testing.T,
	db *DB,
	n int,
	role convdomain.Role,
	status convdomain.MessageStatus,
	content, reasoning string,
) {
	t.Helper()
	var reasoningValue any
	if reasoning != "" {
		reasoningValue = reasoning
	}
	base := testBaseTime.UnixMilli() + int64(n)
	execSQL(t, db,
		`INSERT INTO messages (id, role, content, status, created_at, updated_at, reasoning)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		string(msgID(n)), string(role), content, string(status), base, base, reasoningValue)
}

func TestContextGroupsGroupingAndPaging(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)

	insertContextMessage(t, db, 1, convdomain.RoleAssistant, convdomain.MessageCompleted, "lead1", "r1")
	insertContextMessage(t, db, 2, convdomain.RoleAssistant, convdomain.MessageCompleted, "lead2", "r2")
	insertContextMessage(t, db, 3, convdomain.RoleUser, convdomain.MessageCompleted, "q1", "")
	insertContextMessage(t, db, 4, convdomain.RoleUser, convdomain.MessageCompleted, "q2", "")
	insertContextMessage(t, db, 5, convdomain.RoleAssistant, convdomain.MessageCompleted, "a1", "ra1")
	insertContextMessage(t, db, 6, convdomain.RoleAssistant, convdomain.MessageCompleted, "a2", "ra2")
	insertContextMessage(t, db, 7, convdomain.RoleSystem, convdomain.MessageCompleted, "sys", "")
	insertContextMessage(t, db, 8, convdomain.RoleUser, convdomain.MessageCompleted, "q3", "")
	insertContextMessage(t, db, 9, convdomain.RoleAssistant, convdomain.MessageFailed, "failed", "rf")
	insertContextMessage(t, db, 10, convdomain.RoleAssistant, convdomain.MessageCompleted, "a3", "ra3")
	insertContextMessage(t, db, 11, convdomain.RoleUser, convdomain.MessageCompleted, "q4", "")
	insertContextMessage(t, db, 12, convdomain.RoleAssistant, convdomain.MessageCancelled, "cancelled", "rc")
	insertContextMessage(t, db, 13, convdomain.RoleAssistant, convdomain.MessageCompleted, "a4", "ra4")

	page, err := repo.ContextGroups(ctx, convports.ContextQuery{PreserveThinking: true, Limit: 2})
	require.NoError(t, err)
	require.True(t, page.HasMore)
	require.Len(t, page.Groups, 2)
	require.Equal(t, int64(11), page.Groups[0].Seq)
	require.Equal(t, []string{"q4", "a4"}, contextTexts(page.Groups[0]))
	require.Equal(t, []string{"", "ra4"}, contextReasonings(page.Groups[0]))
	require.Equal(t, int64(8), page.Groups[1].Seq)
	require.Equal(t, []string{"q3", "a3"}, contextTexts(page.Groups[1]))
	require.Equal(t, []string{"", "ra3"}, contextReasonings(page.Groups[1]))

	older, err := repo.ContextGroups(ctx, convports.ContextQuery{
		PreserveThinking: true, BeforeSeq: page.Groups[1].Seq, Limit: 2,
	})
	require.NoError(t, err)
	require.False(t, older.HasMore)
	require.Len(t, older.Groups, 2)
	require.Equal(t, int64(3), older.Groups[0].Seq)
	require.Equal(t, []string{"q1", "q2", "a1", "a2"}, contextTexts(older.Groups[0]))
	require.Equal(t, []string{"", "", "ra1", "ra2"}, contextReasonings(older.Groups[0]))
	require.Equal(t, int64(1), older.Groups[1].Seq)
	require.Equal(t, []string{"lead1", "lead2"}, contextTexts(older.Groups[1]))
	require.Equal(t, []string{"r1", "r2"}, contextReasonings(older.Groups[1]))

	// preserveThinking=false drops assistant reasoning but keeps text.
	noThinking, err := repo.ContextGroups(ctx, convports.ContextQuery{
		PreserveThinking: false, Limit: 10,
	})
	require.NoError(t, err)
	require.False(t, noThinking.HasMore)
	require.Len(t, noThinking.Groups, 4)
	for _, group := range noThinking.Groups {
		for _, msg := range group.Messages {
			require.Empty(t, msg.Reasoning)
		}
	}
	require.Equal(t, []string{"lead1", "lead2"}, contextTexts(noThinking.Groups[3]))

	// Limit 1 walks all groups newest first with correct HasMore and BeforeSeq.
	var walked []convports.ContextGroup
	before := int64(0)
	for {
		p, err := repo.ContextGroups(ctx, convports.ContextQuery{BeforeSeq: before, Limit: 1})
		require.NoError(t, err)
		require.LessOrEqual(t, len(p.Groups), 1)
		if len(p.Groups) == 0 {
			require.False(t, p.HasMore)
			break
		}
		walked = append(walked, p.Groups[0])
		if !p.HasMore {
			break
		}
		before = p.Groups[0].Seq
	}
	require.Len(t, walked, 4)
	require.Equal(t, []int64{11, 8, 3, 1}, []int64{walked[0].Seq, walked[1].Seq, walked[2].Seq, walked[3].Seq})

	// BeforeSeq strictly excludes the group starting at that seq.
	strict, err := repo.ContextGroups(ctx, convports.ContextQuery{BeforeSeq: 11, Limit: 10})
	require.NoError(t, err)
	require.Len(t, strict.Groups, 3)
	require.Equal(t, int64(8), strict.Groups[0].Seq)
	require.False(t, strict.HasMore)
}

func TestContextGroupsEmptyEdgesAndFiltering(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)

	empty, err := repo.ContextGroups(ctx, convports.ContextQuery{})
	require.NoError(t, err)
	require.NotNil(t, empty.Groups)
	require.Empty(t, empty.Groups)
	require.False(t, empty.HasMore)

	// Only filtered-out rows: no groups and no HasMore.
	insertContextMessage(t, db, 1, convdomain.RoleSystem, convdomain.MessageCompleted, "sys", "")
	insertContextMessage(t, db, 2, convdomain.RoleAssistant, convdomain.MessageFailed, "boom", "")
	insertContextMessage(t, db, 3, convdomain.RoleAssistant, convdomain.MessageCompleted, "ok", "r")
	filtered, err := repo.ContextGroups(ctx, convports.ContextQuery{})
	require.NoError(t, err)
	require.Len(t, filtered.Groups, 1)
	require.Equal(t, int64(3), filtered.Groups[0].Seq)
	require.False(t, filtered.HasMore)

	// Exactly limit groups with older ignored rows has no HasMore.
	db2 := newTestDB(t)
	repo2 := NewDialogueRepository(db2)
	insertContextMessage(t, db2, 1, convdomain.RoleAssistant, convdomain.MessageFailed, "old failed", "")
	insertContextMessage(t, db2, 2, convdomain.RoleUser, convdomain.MessageCompleted, "q1", "")
	insertContextMessage(t, db2, 3, convdomain.RoleAssistant, convdomain.MessageCompleted, "a1", "")
	insertContextMessage(t, db2, 4, convdomain.RoleUser, convdomain.MessageCompleted, "q2", "")
	insertContextMessage(t, db2, 5, convdomain.RoleAssistant, convdomain.MessageCompleted, "a2", "")
	page, err := repo2.ContextGroups(ctx, convports.ContextQuery{Limit: 1})
	require.NoError(t, err)
	require.Len(t, page.Groups, 1)
	require.Equal(t, int64(4), page.Groups[0].Seq)
	require.True(t, page.HasMore)
	older, err := repo2.ContextGroups(ctx, convports.ContextQuery{Limit: 1, BeforeSeq: page.Groups[0].Seq})
	require.NoError(t, err)
	require.Len(t, older.Groups, 1)
	require.Equal(t, int64(2), older.Groups[0].Seq)
	require.False(t, older.HasMore)
}

func TestContextGroupsLargeHistoryAndPlan(t *testing.T) {
	t.Parallel()
	const turns = 250
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewDialogueRepository(db)
	tx, err := db.sql.BeginTxx(ctx, nil)
	require.NoError(t, err)
	base := testBaseTime.UnixMilli()
	for i := 0; i < turns; i++ {
		userSeq := i*2 + 1
		assistantSeq := userSeq + 1
		for _, item := range []struct {
			seq  int
			role string
			text string
		}{
			{userSeq, "user", "u"},
			{assistantSeq, "assistant", "a"},
		} {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO messages (id, role, content, status, created_at, updated_at)
				 VALUES (?, ?, ?, 'completed', ?, ?)`,
				string(msgID(item.seq)), item.role, item.text,
				base+int64(item.seq), base+int64(item.seq),
			)
			require.NoError(t, err)
		}
	}
	require.NoError(t, tx.Commit())

	var groups []convports.ContextGroup
	before := int64(0)
	pages := 0
	for {
		page, err := repo.ContextGroups(ctx, convports.ContextQuery{BeforeSeq: before, Limit: 16})
		require.NoError(t, err)
		pages++
		for _, group := range page.Groups {
			require.Len(t, group.Messages, 2)
			require.Equal(t, convdomain.RoleUser, group.Messages[0].Role)
			require.Equal(t, convdomain.RoleAssistant, group.Messages[1].Role)
			groups = append(groups, group)
		}
		if !page.HasMore {
			break
		}
		require.NotEmpty(t, page.Groups)
		before = page.Groups[len(page.Groups)-1].Seq
	}
	require.Len(t, groups, turns)
	require.Equal(t, int64(turns*2-1), groups[0].Seq)
	require.Equal(t, int64(1), groups[len(groups)-1].Seq)
	require.GreaterOrEqual(t, pages, 15)

	for _, tc := range []struct {
		query string
		args  []any
	}{
		{query: contextNewestSQL},
		{query: contextBeforeSQL, args: []any{300}},
	} {
		details := explainQueryPlan(t, db, tc.query, tc.args...)
		joined := strings.Join(details, "\n")
		require.NotContains(t, joined, "TEMP B-TREE", "context query must not sort: %s", joined)
		require.Contains(t, joined, "idx_messages_context", "context query must use partial index: %s", joined)
	}

	plan := explainQueryPlan(t, db, latestAssistantStatsSQL)
	joined := strings.Join(plan, "\n")
	require.NotContains(t, joined, "TEMP B-TREE", "latest stats query must not sort: %s", joined)
	require.Contains(t, joined, "idx_messages_assistant_seq", "latest stats query plan: %s", joined)
}

func contextTexts(group convports.ContextGroup) []string {
	out := make([]string, len(group.Messages))
	for i, msg := range group.Messages {
		out[i] = msg.Text
	}
	return out
}

func contextReasonings(group convports.ContextGroup) []string {
	out := make([]string, len(group.Messages))
	for i, msg := range group.Messages {
		out[i] = msg.Reasoning
	}
	return out
}
