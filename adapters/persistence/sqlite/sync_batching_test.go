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

func batchTestStats(t *testing.T, n int) *convdomain.ReplyStats {
	t.Helper()
	stats, err := convdomain.NewReplyStats(
		fmt.Sprintf("model-%d", n),
		"openai-main",
		128000,
		[]convdomain.ReplyStep{{
			Kind:         convdomain.StepModel,
			Duration:     time.Duration(n+1) * time.Millisecond,
			FirstOutput:  time.Duration(n+1) * 100 * time.Microsecond,
			Usage:        convdomain.Usage{PromptTokens: n + 1, CompletionTokens: n + 2, TotalTokens: 2*n + 3},
			UsageKnown:   true,
			FinishReason: "stop",
		}},
	)
	require.NoError(t, err)
	return stats
}

func messageWithStats(t *testing.T, id convdomain.MessageID, stats *convdomain.ReplyStats) convdomain.Message {
	t.Helper()
	m, err := convdomain.RestoreMessage(
		id,
		convdomain.RoleAssistant,
		"reply "+string(id),
		convdomain.MessageCompleted,
		testBaseTime,
		testBaseTime,
		convdomain.RestoredArtifacts{},
		stats,
	)
	require.NoError(t, err)
	return m
}

func TestConversationRepositorySaveBatchesLongMessageHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageUpsertBatchSize*2 + 7
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		role := convdomain.RoleUser
		if i%2 == 0 {
			role = convdomain.RoleAssistant
		}
		msgs = append(msgs, mustMessage(t, msgID(i), role, fmt.Sprintf("message %d", i),
			convdomain.MessageCompleted, base, base))
	}
	conv := mustConversation(t, convID(1), "Long chat", base, base.Add(time.Second), msgs...)

	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, total, rowCount(t, db, "messages"))

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, got)

	// Updating a message in a later upsert batch compares and writes only that row.
	updated := make([]convdomain.Message, len(msgs))
	copy(updated, msgs)
	changed := msgs[messageUpsertBatchSize+3]
	updated[messageUpsertBatchSize+3] = mustMessage(t, changed.ID(), changed.Role(), "changed later batch",
		convdomain.MessageCompleted, base, base.Add(time.Second))
	updatedConv := mustConversation(t, conv.ID(), "Long chat", base, base.Add(2*time.Second), updated...)
	require.NoError(t, repo.Save(ctx, updatedConv))
	require.Equal(t, total, rowCount(t, db, "messages"))

	got, err = repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, updatedConv, got)

	// Idempotent resave across multiple batches.
	require.NoError(t, repo.Save(ctx, updatedConv))
	require.Equal(t, total, rowCount(t, db, "messages"))
}

func TestConversationRepositorySavePrunesMessagesInBoundedBatches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageDeleteBatchSize*3 + 7
	original := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		original = append(original, mustMessage(t, msgID(i), convdomain.RoleUser,
			fmt.Sprintf("m %d", i), convdomain.MessageCompleted, base, base))
	}
	conv := mustConversation(t, convID(1), "Prune", base, base, original...)
	require.NoError(t, repo.Save(ctx, conv))

	other := mustConversation(t, convID(2), "Other", base, base,
		mustMessage(t, msgID(10001), convdomain.RoleUser, "keep me", convdomain.MessageCompleted, base, base))
	require.NoError(t, repo.Save(ctx, other))
	require.Equal(t, total+1, rowCount(t, db, "messages"))

	keepCount := messageDeleteBatchSize + 17
	// Keep a prefix (positions stay stable) whose id list alone spans batches;
	// chunking a NOT IN over retained ids would drop ids in later chunks.
	kept := append([]convdomain.Message(nil), original[:keepCount]...)
	wantIDs := make([]string, 0, len(kept))
	for _, m := range kept {
		wantIDs = append(wantIDs, string(m.ID()))
	}
	require.Greater(t, len(kept), messageDeleteBatchSize)
	require.Greater(t, total-len(kept), messageDeleteBatchSize)

	pruned := mustConversation(t, conv.ID(), "Prune", base, base, kept...)
	require.NoError(t, repo.Save(ctx, pruned))
	require.Equal(t, len(kept)+1, rowCount(t, db, "messages"))

	var storedIDs []string
	require.NoError(t, db.sql.SelectContext(ctx, &storedIDs,
		`SELECT id FROM messages WHERE conversation_id = ?`, string(conv.ID())))
	require.ElementsMatch(t, wantIDs, storedIDs)

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, pruned, got)

	gotOther, err := repo.Get(ctx, other.ID())
	require.NoError(t, err)
	assertConversationStored(t, other, gotOther)
}

func TestConversationRepositoryMessageStatsBatchesUpserts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageStatsUpsertBatchSize*2 + 7
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, messageWithStats(t, msgID(i), batchTestStats(t, i)))
	}
	conv := mustConversation(t, convID(1), "Stats batches", base, base, msgs...)

	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, total, rowCount(t, db, "message_stats"))

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, got)
	gotMsgs := got.Messages()
	require.Len(t, gotMsgs, total)
	for i := range msgs {
		require.Equal(t, msgs[i].Stats(), gotMsgs[i].Stats(), "message %d stats", i)
	}

	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, total, rowCount(t, db, "message_stats"))
}

func TestConversationRepositoryMessageStatsPrunesInBoundedBatches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageStatsDeleteBatchSize*3 + 7
	original := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		original = append(original, messageWithStats(t, msgID(i), batchTestStats(t, i)))
	}
	conv := mustConversation(t, convID(1), "Stats prune", base, base, original...)
	require.NoError(t, repo.Save(ctx, conv))

	otherID := convID(2)
	otherStatsID := msgID(10001)
	other := mustConversation(t, otherID, "Other", base, base,
		messageWithStats(t, otherStatsID, batchTestStats(t, 999)))
	require.NoError(t, repo.Save(ctx, other))
	require.Equal(t, total+1, rowCount(t, db, "message_stats"))

	keepCount := messageStatsDeleteBatchSize + 17
	kept := make([]convdomain.Message, 0, keepCount)
	wantStatsIDs := make([]string, 0, keepCount)
	for i, m := range original[:keepCount] {
		if i == 5 || i == 55 || i == 105 {
			// Retained message with dropped stats: its old stats row must go too.
			kept = append(kept, mustMessage(t, m.ID(), m.Role(), m.Text(), m.Status(), m.CreatedAt(), m.UpdatedAt()))
			continue
		}
		kept = append(kept, m)
		wantStatsIDs = append(wantStatsIDs, string(m.ID()))
	}
	require.Greater(t, len(wantStatsIDs), messageStatsDeleteBatchSize)
	require.Greater(t, total-len(wantStatsIDs), messageStatsDeleteBatchSize)

	pruned := mustConversation(t, conv.ID(), "Stats prune", base, base, kept...)
	require.NoError(t, repo.Save(ctx, pruned))
	require.Equal(t, len(kept)+1, rowCount(t, db, "messages"))
	require.Equal(t, len(wantStatsIDs)+1, rowCount(t, db, "message_stats"))

	var storedStatsIDs []string
	require.NoError(t, db.sql.SelectContext(ctx, &storedStatsIDs, `SELECT message_id FROM message_stats`))
	require.ElementsMatch(t, append(wantStatsIDs, string(otherStatsID)), storedStatsIDs)

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, pruned, got)
	gotMsgs := got.Messages()
	require.Len(t, gotMsgs, len(kept))
	for i := range kept {
		require.Equal(t, kept[i].Stats(), gotMsgs[i].Stats(), "message %d stats", i)
	}

	gotOther, err := repo.Get(ctx, otherID)
	require.NoError(t, err)
	assertConversationStored(t, other, gotOther)
}

func TestConversationRepositorySaveClearsLongConversationInBoundedBatches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageStatsDeleteBatchSize*2 + 5
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, messageWithStats(t, msgID(i), batchTestStats(t, i)))
	}
	conv := mustConversation(t, convID(1), "Clear", base, base, msgs...)
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, total, rowCount(t, db, "messages"))
	require.Equal(t, total, rowCount(t, db, "message_stats"))

	emptied := mustConversation(t, conv.ID(), "Clear", base, base)
	require.NoError(t, repo.Save(ctx, emptied))
	require.Equal(t, 0, rowCount(t, db, "messages"))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, emptied, got)
}

func TestConversationRepositorySaveRollsBackOnLaterMessageBatchFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime
	id := convID(1)
	seedID := msgID(9001)
	conflictPos := messageUpsertBatchSize + 5

	execSQL(t, db,
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		string(id), "Seed title", base.UnixMilli(), base.UnixMilli(),
	)
	execSQL(t, db,
		`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
		 VALUES (?, ?, ?, 'user', 'seed stale', 'completed', ?, ?)`,
		string(seedID), string(id), conflictPos, base.UnixMilli(), base.UnixMilli(),
	)

	total := messageUpsertBatchSize + 10
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, mustMessage(t, msgID(i), convdomain.RoleUser,
			fmt.Sprintf("new %d", i), convdomain.MessageCompleted, base, base))
	}
	conv := mustConversation(t, id, "Batch save", base, base.Add(time.Second), msgs...)

	// The seed row occupies a position in the second upsert batch, so the
	// first batch succeeds before the UNIQUE(conversation_id, position) clash.
	require.Error(t, repo.Save(ctx, conv))

	require.Equal(t, 1, rowCount(t, db, "messages"))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))
	stored, err := repo.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "Seed title", stored.Title())
	assertTimeMillis(t, base, stored.UpdatedAt())
	require.Len(t, stored.Messages(), 1)
	require.Equal(t, seedID, stored.Messages()[0].ID())
	require.Equal(t, "seed stale", stored.Messages()[0].Text())
}

func TestConversationRepositoryChildRowsBatchAcrossBatchesAndPruneStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	entries := make([]convdomain.ActivityEntry, activityEntryUpsertBatchSize*10+5)
	for i := range entries {
		entries[i] = convdomain.ActivityEntry{
			ID:        fmt.Sprintf("seg_%d", i+1),
			Kind:      convdomain.ActivityKindGeneric,
			Placement: convdomain.ActivityPlacementUnknown,
		}
	}
	msgOne := mustMessageWithArtifacts(t, msgID(1), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base, base,
		convdomain.RestoredArtifacts{Activity: &convdomain.ActivityIndex{
			Version: convdomain.ActivityIndexVersion,
			Entries: entries,
			Rounds:  []convdomain.ActivityRound{},
		}})

	calls := make([]convdomain.ToolCallRecord, toolCallUpsertBatchSize*2+20)
	for i := range calls {
		calls[i] = convdomain.ToolCallRecord{
			ID:        fmt.Sprintf("call_%d", i+1),
			Name:      "tool",
			Arguments: "{}",
			Status:    convdomain.ToolCallCompleted,
		}
	}
	msgTwo := mustMessageWithArtifacts(t, msgID(2), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base, base,
		convdomain.RestoredArtifacts{ToolCalls: calls})

	rounds := make([]convdomain.ActivityRound, activityRoundUpsertBatchSize+10)
	for i := range rounds {
		rounds[i] = convdomain.ActivityRound{
			Number:   i + 1,
			Boundary: convdomain.ActivityBoundaryCompleted,
		}
	}
	msgThree := mustMessageWithArtifacts(t, msgID(3), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base, base,
		convdomain.RestoredArtifacts{Activity: &convdomain.ActivityIndex{
			Version: convdomain.ActivityIndexVersion,
			Entries: []convdomain.ActivityEntry{},
			Rounds:  rounds,
		}})

	conv := mustConversation(t, convID(1), "Child batches", base, base, msgOne, msgTwo, msgThree)
	require.NoError(t, repo.Save(ctx, conv))
	require.Equal(t, len(entries), rowCount(t, db, "message_activity_entries"))
	require.Equal(t, len(calls), rowCount(t, db, "message_tool_calls"))
	require.Equal(t, len(rounds), rowCount(t, db, "message_activity_rounds"))

	got, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	assertConversationStored(t, conv, got)
	for _, m := range got.Messages() {
		wantMessage, ok := conv.Message(m.ID())
		require.True(t, ok)
		require.Equal(t, wantMessage.Activity(), m.Activity())
		require.Equal(t, wantMessage.ToolCalls(), m.ToolCalls())
	}

	cleared := mustConversation(t, conv.ID(), "Child batches", base, base,
		mustMessage(t, msgID(1), convdomain.RoleAssistant, "hello", convdomain.MessageCompleted, base, base),
		mustMessage(t, msgID(2), convdomain.RoleAssistant, "hello", convdomain.MessageCompleted, base, base),
		mustMessage(t, msgID(3), convdomain.RoleAssistant, "hello", convdomain.MessageCompleted, base, base),
	)
	require.NoError(t, repo.Save(ctx, cleared))
	require.Equal(t, 0, rowCount(t, db, "message_activity_entries"))
	require.Equal(t, 0, rowCount(t, db, "message_tool_calls"))
	require.Equal(t, 0, rowCount(t, db, "message_activity_rounds"))
	clearedGot, err := repo.Get(ctx, conv.ID())
	require.NoError(t, err)
	for _, m := range clearedGot.Messages() {
		require.Nil(t, m.Activity())
		require.Nil(t, m.ToolCalls())
	}
}

func TestConversationRepositorySaveRollsBackOnLaterStatsBatchFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	total := messageStatsUpsertBatchSize + 5
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, messageWithStats(t, msgID(i), batchTestStats(t, i)))
	}
	conv := mustConversation(t, convID(1), "Stats rollback", base, base, msgs...)

	targetID := msgID(messageStatsUpsertBatchSize + 2)
	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_stats_batch BEFORE INSERT ON message_stats
		 WHEN NEW.message_id = '%s'
		 BEGIN
		     SELECT RAISE(ABORT, 'injected stats batch failure');
		 END`,
		string(targetID),
	))

	// The trigger aborts the second stats upsert batch; the whole Save,
	// including the first stats batch, messages and conversation, rolls back.
	err := repo.Save(ctx, conv)
	require.ErrorContains(t, err, "injected stats batch failure")

	_, err = repo.Get(ctx, conv.ID())
	require.ErrorIs(t, err, convports.ErrNotFound)
	require.Equal(t, 0, rowCount(t, db, "conversations"))
	require.Equal(t, 0, rowCount(t, db, "messages"))
	require.Equal(t, 0, rowCount(t, db, "message_stats"))
}
