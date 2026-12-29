package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

type exchangeFixture struct {
	originID       convdomain.ConversationID
	destID         convdomain.ConversationID
	origin         *convdomain.Conversation
	move           convdomain.ExchangeMove
	moveAt         time.Time
	systemID       convdomain.MessageID
	oldUserID      convdomain.MessageID
	oldAssistantID convdomain.MessageID
	user1ID        convdomain.MessageID
	user2ID        convdomain.MessageID
	replyID        convdomain.MessageID
	movedIDs       []string
	retainedIDs    []string
}

func fixtureTiming(start, end time.Time, duration time.Duration) convdomain.ActivityTiming {
	s, e, d := start, end, duration
	return convdomain.ActivityTiming{Start: &s, End: &e, Duration: &d}
}

func fixtureOpenTiming(start time.Time) convdomain.ActivityTiming {
	s := start
	return convdomain.ActivityTiming{Start: &s}
}

func fixtureCompletedActivity() *convdomain.ActivityIndex {
	base := testBaseTime
	return &convdomain.ActivityIndex{
		Version: convdomain.ActivityIndexVersion,
		Rounds: []convdomain.ActivityRound{{
			Number:   1,
			Boundary: convdomain.ActivityBoundaryCompleted,
			Timing:   fixtureTiming(base.Add(2*time.Second), base.Add(3*time.Second), time.Second),
		}},
		Entries: []convdomain.ActivityEntry{
			{
				ID:        "seg_1",
				Kind:      convdomain.ActivityKindReasoning,
				Round:     1,
				Placement: convdomain.ActivityPlacementRound,
				Range: &convdomain.ActivityRange{
					Source: convdomain.ActivitySourceReasoning,
					Start:  0,
					End:    len("old reasoning"),
				},
				Timing: fixtureTiming(base.Add(2*time.Second), base.Add(3*time.Second), time.Second),
			},
			{
				ID:        "seg_2",
				Kind:      convdomain.ActivityKindFinal,
				Round:     1,
				Placement: convdomain.ActivityPlacementRound,
				Range: &convdomain.ActivityRange{
					Source: convdomain.ActivitySourceText,
					Start:  0,
					End:    len("old answer"),
				},
				Timing: fixtureTiming(base.Add(2*time.Second), base.Add(3*time.Second), time.Second),
			},
			{
				ID:        "old_tc",
				Kind:      convdomain.ActivityKindAction,
				Round:     1,
				Placement: convdomain.ActivityPlacementToolBoundary,
				Timing:    fixtureTiming(base.Add(2*time.Second), base.Add(3*time.Second), 10*time.Millisecond),
			},
		},
	}
}

func fixtureStreamingActivity() *convdomain.ActivityIndex {
	base := testBaseTime
	return &convdomain.ActivityIndex{
		Version: convdomain.ActivityIndexVersion,
		Rounds: []convdomain.ActivityRound{
			{
				Number:   1,
				Boundary: convdomain.ActivityBoundaryToolCalls,
				Timing:   fixtureTiming(base.Add(6*time.Second), base.Add(7*time.Second), time.Second),
			},
			{
				Number:   2,
				Boundary: convdomain.ActivityBoundaryOpen,
				Timing:   fixtureOpenTiming(base.Add(7 * time.Second)),
			},
		},
		Entries: []convdomain.ActivityEntry{
			{
				ID:        "seg_1",
				Kind:      convdomain.ActivityKindReasoning,
				Round:     1,
				Placement: convdomain.ActivityPlacementRound,
				Range: &convdomain.ActivityRange{
					Source: convdomain.ActivitySourceReasoning,
					Start:  0,
					End:    len("thinking"),
				},
				Timing: fixtureTiming(base.Add(6*time.Second), base.Add(7*time.Second), time.Second),
			},
			{
				ID:        "seg_2",
				Kind:      convdomain.ActivityKindCommentary,
				Round:     1,
				Placement: convdomain.ActivityPlacementRound,
				Range: &convdomain.ActivityRange{
					Source: convdomain.ActivitySourceText,
					Start:  0,
					End:    len("partial reply"),
				},
				Timing: fixtureTiming(base.Add(6*time.Second), base.Add(7*time.Second), time.Second),
			},
			{
				ID:        "tc_1",
				Kind:      convdomain.ActivityKindAction,
				Round:     1,
				Placement: convdomain.ActivityPlacementToolBoundary,
				Timing:    fixtureTiming(base.Add(6*time.Second), base.Add(7*time.Second), 250*time.Millisecond),
			},
			{
				ID:        "tc_2",
				Kind:      convdomain.ActivityKindAction,
				Round:     1,
				Placement: convdomain.ActivityPlacementToolBoundary,
				Timing:    fixtureOpenTiming(base.Add(7 * time.Second)),
			},
		},
	}
}

func newExchangeFixture(t *testing.T, withHistory bool) *exchangeFixture {
	t.Helper()
	base := testBaseTime
	f := &exchangeFixture{
		originID:       convID(1),
		destID:         convID(2),
		moveAt:         base.Add(20 * time.Second),
		systemID:       msgID(1),
		oldUserID:      msgID(2),
		oldAssistantID: msgID(3),
		user1ID:        msgID(4),
		user2ID:        msgID(5),
		replyID:        msgID(6),
	}
	var msgs []convdomain.Message
	if withHistory {
		msgs = append(msgs,
			mustMessage(t, f.systemID, convdomain.RoleSystem, "system prompt",
				convdomain.MessageCompleted, base, base),
			mustMessage(t, f.oldUserID, convdomain.RoleUser, "old question",
				convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second)),
			mustAssistantWithArtifacts(t, f.oldAssistantID, "old answer", convdomain.MessageCompleted,
				base.Add(2*time.Second), base.Add(3*time.Second),
				convdomain.RestoredArtifacts{
					Reasoning: "old reasoning",
					ToolCalls: []convdomain.ToolCallRecord{{
						ID: "old_tc", Name: "old_tool", Arguments: `{"a":1}`,
						Result: `{"ok":true}`, Status: convdomain.ToolCallCompleted,
						Duration: 10 * time.Millisecond,
					}},
					Activity: fixtureCompletedActivity(),
				},
				fixtureReplyStats(t)),
		)
		f.retainedIDs = []string{string(f.systemID), string(f.oldUserID), string(f.oldAssistantID)}
	}
	msgs = append(msgs,
		mustMessage(t, f.user1ID, convdomain.RoleUser, "first topic",
			convdomain.MessageCompleted, base.Add(4*time.Second), base.Add(4*time.Second)),
		mustMessage(t, f.user2ID, convdomain.RoleUser, "second topic",
			convdomain.MessageCompleted, base.Add(5*time.Second), base.Add(5*time.Second)),
		mustAssistantWithArtifacts(t, f.replyID, "partial reply", convdomain.MessageStreaming,
			base.Add(6*time.Second), base.Add(8*time.Second),
			convdomain.RestoredArtifacts{
				Reasoning: "thinking",
				ToolCalls: []convdomain.ToolCallRecord{
					{
						ID: "tc_1", Name: "create_conversation", Arguments: `{"title":"New topic"}`,
						Result: `{"conversationId":"conv_new"}`, Status: convdomain.ToolCallCompleted,
						Duration: 250 * time.Millisecond,
					},
					{ID: "tc_2", Name: "lookup", Arguments: `{}`, Status: convdomain.ToolCallRunning},
				},
				Activity: fixtureStreamingActivity(),
			},
			nil,
		),
	)
	f.origin = mustConversation(t, f.originID, "Origin title", base, base.Add(8*time.Second), msgs...)
	f.movedIDs = []string{string(f.user1ID), string(f.user2ID), string(f.replyID)}

	destination, err := convdomain.NewConversation(f.destID, "New topic", f.moveAt)
	require.NoError(t, err)
	f.move, err = f.origin.PlanExchangeMove(
		destination,
		[]convdomain.MessageID{f.user1ID, f.user2ID},
		f.replyID,
		f.moveAt,
	)
	require.NoError(t, err)
	return f
}

func mustAssistantWithArtifacts(
	t *testing.T,
	id convdomain.MessageID,
	text string,
	status convdomain.MessageStatus,
	createdAt, updatedAt time.Time,
	artifacts convdomain.RestoredArtifacts,
	stats *convdomain.ReplyStats,
) convdomain.Message {
	t.Helper()
	msg, err := convdomain.RestoreMessage(
		id, convdomain.RoleAssistant, text, status, createdAt, updatedAt, artifacts, stats,
	)
	require.NoError(t, err)
	return msg
}

func messageRowIDs(t *testing.T, db *DB, conversationID convdomain.ConversationID) map[string]int64 {
	t.Helper()
	rows, err := db.sql.QueryContext(context.Background(),
		`SELECT id, rowid FROM messages WHERE conversation_id = ?`, string(conversationID))
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var rowid int64
		require.NoError(t, rows.Scan(&id, &rowid))
		out[id] = rowid
	}
	require.NoError(t, rows.Err())
	return out
}

func messagePositions(t *testing.T, db *DB, conversationID convdomain.ConversationID) []string {
	t.Helper()
	var rows []struct {
		ID       string `db:"id"`
		Position int64  `db:"position"`
	}
	require.NoError(t, db.sql.SelectContext(context.Background(), &rows,
		`SELECT id, position FROM messages WHERE conversation_id = ? ORDER BY position`,
		string(conversationID)))
	out := make([]string, 0, len(rows))
	for i, row := range rows {
		require.Equal(t, int64(i), row.Position, "position of %s", row.ID)
		out = append(out, row.ID+":"+fmt.Sprintf("%d", row.Position))
	}
	return out
}

func seedExchangeBinding(t *testing.T, db *DB, f *exchangeFixture) {
	t.Helper()
	execSQL(t, db,
		`INSERT INTO channel_bindings (id, channel, external_ref, conversation_id, created_at)
		 VALUES ('bind_1', 'discord', 'chan-1', ?, 1)`,
		string(f.originID),
	)
}

func movedUsageRecords(t *testing.T, f *exchangeFixture) []usagedomain.Record {
	t.Helper()
	confidence := 0.82
	threshold := 0.5
	return []usagedomain.Record{
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_1", ConversationID: string(f.originID), MessageID: string(f.replyID),
			Kind: usagedomain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(30 * time.Second),
			DurationMs: 1200, TTFTMs: int64Ptr(250), TokensKnown: true,
			Tokens: usagedomain.TokenUsage{
				PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200,
				CachedPromptTokens: 100, CacheWriteTokens: 50, ReasoningTokens: 30,
			},
			Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(3), OutputPerMTok: floatPtr(15)},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_2", ConversationID: string(f.originID), MessageID: string(f.user1ID),
			SessionID: "vs_1", Kind: usagedomain.KindSTT, ProfileID: "stt-1", Model: "whisper",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(31 * time.Second),
			DurationMs: 300, AudioInMs: 60_000,
			Pricing: &usagedomain.Pricing{PerMinute: floatPtr(0.006)},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_3", ConversationID: string(f.originID), MessageID: string(f.replyID),
			SessionID: "vs_1", Kind: usagedomain.KindDecision, ProfileID: "dec-1", Model: "jev",
			Outcome: usagedomain.OutcomeFailed, OccurredAt: testBaseTime.Add(32 * time.Second),
			DurationMs: 700, TokensKnown: true,
			Tokens:  usagedomain.TokenUsage{PromptTokens: 633, CompletionTokens: 73, TotalTokens: 706},
			Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(1), OutputPerMTok: floatPtr(5)},
			Detail: &usagedomain.DecisionDetail{
				QuestionKey: "interruption_decision", ModelChoice: "yield",
				Confidence: &confidence, Threshold: &threshold,
				Probabilities: map[string]float64{"yield": 0.82, "retort": 0.18},
				ResponseID:    "rai-1", Model: "jev", Provider: "TypeSafe",
				Effective: "yield", Fallback: "timeout",
				Response: json.RawMessage(`{"id":"dec-1"}`),
			},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_4", ConversationID: string(f.originID), MessageID: string(f.replyID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(33 * time.Second),
			TTFTMs: int64Ptr(120), CharsIn: 10, AudioOutMs: 500,
			Pricing: &usagedomain.Pricing{PerMChar: floatPtr(0.01)},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_5", ConversationID: string(f.originID), MessageID: string(f.replyID),
			Kind: usagedomain.KindTool, Tool: "create_conversation",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(34 * time.Second),
			DurationMs: 40,
		}),
	}
}

func retainedUsageRecords(t *testing.T, f *exchangeFixture) []usagedomain.Record {
	t.Helper()
	return []usagedomain.Record{
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_6", ConversationID: string(f.originID), MessageID: string(f.oldAssistantID),
			Kind: usagedomain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(35 * time.Second),
			DurationMs: 800, TokensKnown: true,
			Tokens: usagedomain.TokenUsage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120},
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_7", ConversationID: string(f.originID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(36 * time.Second),
			CharsIn: 4,
		}),
	}
}

func requireSameMessageArtifacts(t *testing.T, want, got *convdomain.Conversation) {
	t.Helper()
	require.Equal(t, want.ID(), got.ID())
	require.Equal(t, want.Title(), got.Title())
	assertTimeMillis(t, want.CreatedAt(), got.CreatedAt())
	assertTimeMillis(t, want.UpdatedAt(), got.UpdatedAt())
	require.Len(t, got.Messages(), len(want.Messages()))
	for i, wm := range want.Messages() {
		gm := got.Messages()[i]
		require.Equal(t, wm.ID(), gm.ID(), "message %d id", i)
		require.Equal(t, wm.Role(), gm.Role(), "message %d role", i)
		require.Equal(t, wm.Text(), gm.Text(), "message %d text", i)
		require.Equal(t, wm.Status(), gm.Status(), "message %d status", i)
		require.Equal(t, wm.Reasoning(), gm.Reasoning(), "message %d reasoning", i)
		require.Equal(t, wm.ToolCalls(), gm.ToolCalls(), "message %d tool calls", i)
		require.Equal(t, wm.Activity(), gm.Activity(), "message %d activity", i)
		require.Equal(t, wm.Stats(), gm.Stats(), "message %d stats", i)
		assertTimeMillis(t, wm.CreatedAt(), gm.CreatedAt())
		assertTimeMillis(t, wm.UpdatedAt(), gm.UpdatedAt())
	}
}

func TestConversationRepositoryMoveExchangeRetainsHistoryAndMetadata(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	usage := NewUsageRepository(db)
	f := newExchangeFixture(t, true)

	require.NoError(t, repo.Save(ctx, f.origin))
	seedExchangeBinding(t, db, f)
	rowIDs := messageRowIDs(t, db, f.originID)
	statsCount := rowCount(t, db, "message_stats")
	require.Equal(t, 1, statsCount)

	records := append(movedUsageRecords(t, f), retainedUsageRecords(t, f)...)
	require.NoError(t, usage.Append(ctx, records))
	require.Equal(t, len(records), rowCount(t, db, "usage_records"))

	require.NoError(t, repo.MoveExchange(ctx, f.move))

	gotDest, err := repo.Get(ctx, f.destID)
	require.NoError(t, err)
	requireSameMessageArtifacts(t, f.move.Destination(), gotDest)
	require.Equal(t, []string{
		string(f.user1ID) + ":0", string(f.user2ID) + ":1", string(f.replyID) + ":2",
	}, messagePositions(t, db, f.destID))
	gotReply, ok := gotDest.Message(f.replyID)
	require.True(t, ok)
	require.Equal(t, convdomain.MessageStreaming, gotReply.Status())
	require.Equal(t, "thinking", gotReply.Reasoning())
	require.Len(t, gotReply.ToolCalls(), 2)
	require.Equal(t, convdomain.ToolCallRunning, gotReply.ToolCalls()[1].Status)

	gotOrigin, err := repo.Get(ctx, f.originID)
	require.NoError(t, err)
	requireSameMessageArtifacts(t, f.move.Origin(), gotOrigin)
	require.Equal(t, []string{
		string(f.systemID) + ":0", string(f.oldUserID) + ":1", string(f.oldAssistantID) + ":2",
	}, messagePositions(t, db, f.originID))
	gotOld, ok := gotOrigin.Message(f.oldAssistantID)
	require.True(t, ok)
	require.Equal(t, fixtureReplyStats(t), gotOld.Stats())
	require.Equal(t, convdomain.RoleSystem, gotOrigin.Messages()[0].Role())

	// Rows were reparented in place: same rowids, same message_stats rows.
	for _, id := range append(append([]string{}, f.retainedIDs...), f.movedIDs...) {
		var rowid int64
		require.NoError(t, db.sql.GetContext(ctx, &rowid, `SELECT rowid FROM messages WHERE id = ?`, id))
		require.Equal(t, rowIDs[id], rowid, "rowid of %s", id)
	}
	require.Equal(t, statsCount, rowCount(t, db, "message_stats"))
	require.Equal(t, 1, rowCount(t, db, "channel_bindings"))

	wantMoved := make([]usagedomain.Record, 0)
	for _, rec := range movedUsageRecords(t, f) {
		rec.ConversationID = string(f.destID)
		wantMoved = append(wantMoved, rec)
	}
	gotDestUsage, err := usage.ListByConversation(ctx, string(f.destID))
	require.NoError(t, err)
	require.Equal(t, wantMoved, gotDestUsage)

	gotOriginUsage, err := usage.ListByConversation(ctx, string(f.originID))
	require.NoError(t, err)
	require.Equal(t, retainedUsageRecords(t, f), gotOriginUsage)
	require.Equal(t, len(records), rowCount(t, db, "usage_records"))
}

func TestConversationRepositoryMoveExchangePersistsCandidateActivityAfterFinishToolCall(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	f := newExchangeFixture(t, true)

	require.NoError(t, repo.Save(ctx, f.origin))
	before, err := repo.Get(ctx, f.originID)
	require.NoError(t, err)
	beforeReply, ok := before.Message(f.replyID)
	require.True(t, ok)
	require.Equal(t, convdomain.ToolCallRunning, beforeReply.ToolCalls()[1].Status)
	require.Len(t, beforeReply.Activity().Entries, 4)
	beforeAction := beforeReply.Activity().Entries[3]
	require.Equal(t, "tc_2", beforeAction.ID)
	require.Nil(t, beforeAction.Timing.End)
	require.Nil(t, beforeAction.Timing.Duration)
	beforeCalls := storedToolCallRows(t, db, f.replyID)
	beforeEntries := storedActivityEntryRows(t, db, f.replyID)
	require.Len(t, beforeCalls, 2)
	require.Equal(t, "running", beforeCalls[1].Status)
	require.False(t, beforeEntries[3].EndedAtNs.Valid)

	move := f.move
	require.NoError(t, move.FinishToolCall(
		f.replyID,
		1,
		`{"found":true}`,
		convdomain.ToolCallCompleted,
		false,
		125*time.Millisecond,
		false,
		f.moveAt,
	))
	wantDest := move.Destination()
	wantReply, ok := wantDest.Message(f.replyID)
	require.True(t, ok)
	require.Equal(t, convdomain.ToolCallCompleted, wantReply.ToolCalls()[1].Status)
	require.Equal(t, f.moveAt.UnixMilli(), wantReply.UpdatedAt().UnixMilli())
	wantAction := wantReply.Activity().Entries[3]
	require.Equal(t, "tc_2", wantAction.ID)
	require.NotNil(t, wantAction.Timing.End)
	require.Equal(t, f.moveAt.UTC(), wantAction.Timing.End.UTC())
	require.NotNil(t, wantAction.Timing.Duration)
	require.Equal(t, 125*time.Millisecond, *wantAction.Timing.Duration)

	require.NoError(t, repo.MoveExchange(ctx, move))

	gotDest, err := repo.Get(ctx, f.destID)
	require.NoError(t, err)
	requireSameMessageArtifacts(t, wantDest, gotDest)
	gotReply, ok := gotDest.Message(f.replyID)
	require.True(t, ok)
	require.Equal(t, `{"found":true}`, gotReply.ToolCalls()[1].Result)
	require.Equal(t, convdomain.ToolCallCompleted, gotReply.ToolCalls()[1].Status)
	require.Equal(t, 125*time.Millisecond, gotReply.ToolCalls()[1].Duration)
	require.Equal(t, wantReply.Activity(), gotReply.Activity())

	afterCalls := storedToolCallRows(t, db, f.replyID)
	afterEntries := storedActivityEntryRows(t, db, f.replyID)
	require.Equal(t, "completed", afterCalls[1].Status)
	require.Equal(t, `{"found":true}`, afterCalls[1].Result)
	require.Equal(t, int64(125), afterCalls[1].DurationMs)
	require.Equal(t, "tc_2", afterEntries[3].EntryID)
	require.Equal(t, f.moveAt.UnixNano(), afterEntries[3].EndedAtNs.Int64)
	require.Equal(t, int64(125*time.Millisecond), afterEntries[3].DurationNs.Int64)

	gotOrigin, err := repo.Get(ctx, f.originID)
	require.NoError(t, err)
	requireSameMessageArtifacts(t, move.Origin(), gotOrigin)
	gotOld, ok := gotOrigin.Message(f.oldAssistantID)
	require.True(t, ok)
	require.Equal(t, fixtureCompletedActivity(), gotOld.Activity())
}

func TestConversationRepositoryMoveExchangeActivityRollsBackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	f := newExchangeFixture(t, true)
	require.NoError(t, repo.Save(ctx, f.origin))

	before, err := repo.Get(ctx, f.originID)
	require.NoError(t, err)
	beforeReply, ok := before.Message(f.replyID)
	require.True(t, ok)
	beforeCalls := storedToolCallRows(t, db, f.replyID)
	beforeEntries := storedActivityEntryRows(t, db, f.replyID)

	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_reparent_activity BEFORE UPDATE ON messages
		 WHEN OLD.id = '%s' AND NEW.conversation_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected activity reparent failure'); END`,
		string(f.replyID), string(f.destID)))

	move := f.move
	require.NoError(t, move.FinishToolCall(
		f.replyID,
		1,
		`{"found":true}`,
		convdomain.ToolCallCompleted,
		false,
		125*time.Millisecond,
		false,
		f.moveAt,
	))
	err = repo.MoveExchange(ctx, move)
	require.ErrorContains(t, err, "injected activity reparent failure")

	gotDest, err := repo.Get(ctx, f.destID)
	require.ErrorIs(t, err, convports.ErrNotFound)
	require.Nil(t, gotDest)

	gotOrigin, err := repo.Get(ctx, f.originID)
	require.NoError(t, err)
	gotReply, ok := gotOrigin.Message(f.replyID)
	require.True(t, ok)
	require.Equal(t, convdomain.ToolCallRunning, gotReply.ToolCalls()[1].Status)
	require.Empty(t, gotReply.ToolCalls()[1].Result)
	require.Equal(t, beforeReply.Activity(), gotReply.Activity())
	require.Equal(t, beforeCalls, storedToolCallRows(t, db, f.replyID))
	require.Equal(t, beforeEntries, storedActivityEntryRows(t, db, f.replyID))
}

func TestConversationRepositoryMoveExchangeChildSyncRollsBackOnFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	f := newExchangeFixture(t, true)
	require.NoError(t, repo.Save(ctx, f.origin))
	beforeCalls := storedToolCallRows(t, db, f.replyID)
	beforeEntries := storedActivityEntryRows(t, db, f.replyID)

	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_moved_tool_call BEFORE UPDATE ON message_tool_calls
		 WHEN NEW.message_id = '%s'
		 BEGIN SELECT RAISE(ABORT, 'injected child sync failure'); END`,
		string(f.replyID),
	))

	move := f.move
	require.NoError(t, move.FinishToolCall(
		f.replyID,
		1,
		`{"found":true}`,
		convdomain.ToolCallCompleted,
		false,
		125*time.Millisecond,
		false,
		f.moveAt,
	))
	err := repo.MoveExchange(ctx, move)
	require.ErrorContains(t, err, "injected child sync failure")

	gotDest, err := repo.Get(ctx, f.destID)
	require.ErrorIs(t, err, convports.ErrNotFound)
	require.Nil(t, gotDest)
	gotOrigin, err := repo.Get(ctx, f.originID)
	require.NoError(t, err)
	gotReply, ok := gotOrigin.Message(f.replyID)
	require.True(t, ok)
	require.Equal(t, convdomain.ToolCallRunning, gotReply.ToolCalls()[1].Status)
	require.Equal(t, beforeCalls, storedToolCallRows(t, db, f.replyID))
	require.Equal(t, beforeEntries, storedActivityEntryRows(t, db, f.replyID))
}

func TestConversationRepositoryMoveExchangeDeletesEmptyOrigin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	usage := NewUsageRepository(db)
	f := newExchangeFixture(t, false)
	require.True(t, f.move.DeleteOrigin())

	require.NoError(t, repo.Save(ctx, f.origin))
	seedExchangeBinding(t, db, f)
	rowIDs := messageRowIDs(t, db, f.originID)

	moved := movedUsageRecords(t, f)
	unattributed := mustUsageRecord(t, usagedomain.Record{
		ID: "use_unattributed", ConversationID: string(f.originID),
		Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(40 * time.Second),
		CharsIn: 4,
	})
	require.NoError(t, usage.Append(ctx, append(append([]usagedomain.Record{}, moved...), unattributed)))

	require.NoError(t, repo.MoveExchange(ctx, f.move))

	got, err := repo.Get(ctx, f.originID)
	require.ErrorIs(t, err, convports.ErrNotFound)
	require.Nil(t, got)

	gotDest, err := repo.Get(ctx, f.destID)
	require.NoError(t, err)
	requireSameMessageArtifacts(t, f.move.Destination(), gotDest)
	require.Equal(t, []string{
		string(f.user1ID) + ":0", string(f.user2ID) + ":1", string(f.replyID) + ":2",
	}, messagePositions(t, db, f.destID))
	for _, id := range f.movedIDs {
		var rowid int64
		require.NoError(t, db.sql.GetContext(ctx, &rowid, `SELECT rowid FROM messages WHERE id = ?`, id))
		require.Equal(t, rowIDs[id], rowid, "rowid of %s", id)
	}
	require.Equal(t, 1, rowCount(t, db, "conversations"))
	require.Equal(t, 0, rowCount(t, db, "channel_bindings"))

	wantMoved := make([]usagedomain.Record, 0)
	for _, rec := range moved {
		rec.ConversationID = string(f.destID)
		wantMoved = append(wantMoved, rec)
	}
	gotDestUsage, err := usage.ListByConversation(ctx, string(f.destID))
	require.NoError(t, err)
	require.Equal(t, wantMoved, gotDestUsage)
	require.Equal(t, len(moved), rowCount(t, db, "usage_records"))

	gotOriginUsage, err := usage.ListByConversation(ctx, string(f.originID))
	require.NoError(t, err)
	require.Empty(t, gotOriginUsage)
}

func TestConversationRepositoryMoveExchangeRollsBackOnFailure(t *testing.T) {
	type failureCase struct {
		name      string
		withHist  bool
		arrange   func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture)
		wantErr   error
		wantCause string
	}
	cases := []failureCase{
		{
			name:     "origin missing",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				// Do not persist the origin aggregate.
			},
			wantErr: convports.ErrNotFound,
		},
		{
			name:     "destination already exists",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				u := mustMessage(t, msgID(100), convdomain.RoleUser, "existing message",
					convdomain.MessageCompleted, testBaseTime, testBaseTime)
				existing, err := convdomain.RestoreConversation(
					f.destID, "Existing", testBaseTime, testBaseTime.Add(time.Second), []convdomain.Message{u},
				)
				require.NoError(t, err)
				require.NoError(t, repo.Save(context.Background(), existing))
			},
			wantErr: convports.ErrExchangeConflict,
		},
		{
			name:     "persisted origin has extra message",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db,
					`INSERT INTO messages (id, conversation_id, position, role, content, status, created_at, updated_at)
					 VALUES (?, ?, 6, 'system', 'extra', 'completed', ?, ?)`,
					string(msgID(90)), string(f.originID),
					testBaseTime.UnixMilli(), testBaseTime.UnixMilli(),
				)
			},
			wantErr: convports.ErrExchangeConflict,
		},
		{
			name:     "persisted origin role mismatch",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db, `UPDATE messages SET role = 'system' WHERE id = ?`, string(f.user1ID))
			},
			wantErr: convports.ErrExchangeConflict,
		},
		{
			name:     "destination insert fails",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db, fmt.Sprintf(
					`CREATE TRIGGER reject_dest_insert BEFORE INSERT ON conversations
					 WHEN NEW.id = '%s'
					 BEGIN SELECT RAISE(ABORT, 'injected destination insert failure'); END`,
					string(f.destID)))
			},
			wantCause: "injected destination insert failure",
		},
		{
			name:     "reparenting a later message fails",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db, fmt.Sprintf(
					`CREATE TRIGGER reject_reparent BEFORE UPDATE ON messages
					 WHEN OLD.id = '%s' AND NEW.conversation_id = '%s'
					 BEGIN SELECT RAISE(ABORT, 'injected reparent failure'); END`,
					string(f.replyID), string(f.destID)))
			},
			wantCause: "injected reparent failure",
		},
		{
			name:     "usage reattribution fails",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db, fmt.Sprintf(
					`CREATE TRIGGER reject_usage_move BEFORE UPDATE ON usage_records
					 WHEN NEW.conversation_id = '%s'
					 BEGIN SELECT RAISE(ABORT, 'injected usage reattribution failure'); END`,
					string(f.destID)))
			},
			wantCause: "injected usage reattribution failure",
		},
		{
			name:     "origin header update fails",
			withHist: true,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db, fmt.Sprintf(
					`CREATE TRIGGER reject_origin_update BEFORE UPDATE ON conversations
					 WHEN NEW.id = '%s'
					 BEGIN SELECT RAISE(ABORT, 'injected origin update failure'); END`,
					string(f.originID)))
			},
			wantCause: "injected origin update failure",
		},
		{
			name:     "origin delete fails",
			withHist: false,
			arrange: func(t *testing.T, db *DB, repo *ConversationRepository, f *exchangeFixture) {
				execSQL(t, db, fmt.Sprintf(
					`CREATE TRIGGER reject_origin_delete BEFORE DELETE ON conversations
					 WHEN OLD.id = '%s'
					 BEGIN SELECT RAISE(ABORT, 'injected origin delete failure'); END`,
					string(f.originID)))
			},
			wantCause: "injected origin delete failure",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db := newTestDB(t)
			repo := NewConversationRepository(db)
			usage := NewUsageRepository(db)
			f := newExchangeFixture(t, tc.withHist)

			persistOrigin := !errors.Is(tc.wantErr, convports.ErrNotFound)
			if persistOrigin {
				require.NoError(t, repo.Save(ctx, f.origin))
				seedExchangeBinding(t, db, f)
				require.NoError(t, usage.Append(ctx, append(movedUsageRecords(t, f), retainedUsageRecords(t, f)...)))
			}
			tc.arrange(t, db, repo, f)

			rowIDsBefore := map[string]int64{}
			originCountBefore := 0
			if persistOrigin {
				rowIDsBefore = messageRowIDs(t, db, f.originID)
				originCountBefore = len(rowIDsBefore)
			}
			usageBefore := rowCount(t, db, "usage_records")
			statsBefore := rowCount(t, db, "message_stats")
			convBefore := rowCount(t, db, "conversations")
			msgBefore := rowCount(t, db, "messages")

			err := repo.MoveExchange(ctx, f.move)
			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			if tc.wantCause != "" {
				require.ErrorContains(t, err, tc.wantCause)
			}

			require.Equal(t, usageBefore, rowCount(t, db, "usage_records"))
			require.Equal(t, statsBefore, rowCount(t, db, "message_stats"))
			require.Equal(t, convBefore, rowCount(t, db, "conversations"))
			require.Equal(t, msgBefore, rowCount(t, db, "messages"))
			if !persistOrigin {
				return
			}
			if tc.name == "destination already exists" {
				existing, err := repo.Get(ctx, f.destID)
				require.NoError(t, err)
				require.Equal(t, "Existing", existing.Title())
				require.Len(t, existing.Messages(), 1)
				require.Equal(t, msgID(100), existing.Messages()[0].ID())
			} else {
				_, err := repo.Get(ctx, f.destID)
				require.ErrorIs(t, err, convports.ErrNotFound)
			}
			gotOrigin, err := repo.Get(ctx, f.originID)
			require.NoError(t, err)
			require.Len(t, gotOrigin.Messages(), originCountBefore)
			require.Len(t, messageRowIDs(t, db, f.originID), originCountBefore)
			for id, rowid := range rowIDsBefore {
				var got int64
				require.NoError(t, db.sql.GetContext(ctx, &got, `SELECT rowid FROM messages WHERE id = ?`, id))
				require.Equal(t, rowid, got, "rowid of %s", id)
			}
			originUsage, err := usage.ListByConversation(ctx, string(f.originID))
			require.NoError(t, err)
			require.Len(t, originUsage, usageBefore)
			destUsage, err := usage.ListByConversation(ctx, string(f.destID))
			require.NoError(t, err)
			require.Empty(t, destUsage)
		})
	}
}

func TestConversationRepositoryMoveExchangeContextCancellation(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	f := newExchangeFixture(t, true)
	require.NoError(t, repo.Save(context.Background(), f.origin))
	rowIDs := messageRowIDs(t, db, f.originID)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, repo.MoveExchange(canceled, f.move), context.Canceled)

	_, err := repo.Get(context.Background(), f.destID)
	require.ErrorIs(t, err, convports.ErrNotFound)
	got, err := repo.Get(context.Background(), f.originID)
	require.NoError(t, err)
	require.Len(t, got.Messages(), 6)
	require.Equal(t, rowIDs, messageRowIDs(t, db, f.originID))
	require.Equal(t, 0, rowCount(t, db, "usage_records"))
}

func TestUsageRepositoryAppendResolvesMessageOwnerAfterMove(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	usage := NewUsageRepository(db)
	f := newExchangeFixture(t, true)
	require.NoError(t, repo.Save(ctx, f.origin))
	require.NoError(t, repo.MoveExchange(ctx, f.move))

	suppliedMissing := "conv_missing"
	records := []usagedomain.Record{
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_1", ConversationID: string(f.originID), MessageID: string(f.replyID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(time.Second), CharsIn: 1,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_2", ConversationID: string(f.originID), MessageID: string(f.user1ID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(2 * time.Second), CharsIn: 2,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_3", ConversationID: string(f.originID), MessageID: string(f.oldAssistantID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(3 * time.Second), CharsIn: 3,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_4", ConversationID: string(f.originID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(4 * time.Second), CharsIn: 4,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_5", ConversationID: string(f.originID), MessageID: string(msgID(999)),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(5 * time.Second), CharsIn: 5,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_6", ConversationID: string(f.destID), MessageID: string(f.oldAssistantID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(6 * time.Second), CharsIn: 6,
		}),
		mustUsageRecord(t, usagedomain.Record{
			ID: "use_7", ConversationID: suppliedMissing, MessageID: string(f.replyID),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(7 * time.Second), CharsIn: 7,
		}),
	}
	require.NoError(t, usage.Append(ctx, records))
	require.Equal(t, len(records), rowCount(t, db, "usage_records"))

	gotDest, err := usage.ListByConversation(ctx, string(f.destID))
	require.NoError(t, err)
	require.Len(t, gotDest, 3)
	require.Equal(t, []string{"use_1", "use_2", "use_7"}, recordIDs(gotDest))
	for _, rec := range gotDest {
		require.Equal(t, string(f.destID), rec.ConversationID)
	}

	gotOrigin, err := usage.ListByConversation(ctx, string(f.originID))
	require.NoError(t, err)
	require.Len(t, gotOrigin, 4)
	require.Equal(t, []string{"use_3", "use_4", "use_5", "use_6"}, recordIDs(gotOrigin))
	for _, rec := range gotOrigin {
		require.Equal(t, string(f.originID), rec.ConversationID)
	}
	require.Empty(t, gotDest[0].Detail)
}

func TestUsageRepositoryAppendResolvesMessageOwnerInBatches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	convRepo := NewConversationRepository(db)
	usage := NewUsageRepository(db)

	const total = usageOwnerLookupBatchSize + 5
	msgs := make([]convdomain.Message, 0, total)
	for i := 1; i <= total; i++ {
		msgs = append(msgs, mustMessage(t, msgID(i), convdomain.RoleUser, fmt.Sprintf("m %d", i),
			convdomain.MessageCompleted, testBaseTime, testBaseTime))
	}
	owner := mustConversation(t, convID(1), "Owner", testBaseTime, testBaseTime, msgs...)
	other := mustConversation(t, convID(2), "Other", testBaseTime, testBaseTime)
	require.NoError(t, convRepo.Save(ctx, owner))
	require.NoError(t, convRepo.Save(ctx, other))

	records := make([]usagedomain.Record, 0, total)
	for i := 1; i <= total; i++ {
		records = append(records, mustUsageRecord(t, usagedomain.Record{
			ID: fmt.Sprintf("use_%d", i), ConversationID: string(convID(2)), MessageID: string(msgID(i)),
			Kind: usagedomain.KindTTS, ProfileID: "tts-1", Model: "voice",
			Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(time.Duration(i) * time.Second),
			CharsIn: i,
		}))
	}
	require.NoError(t, usage.Append(ctx, records))

	gotOwner, err := usage.ListByConversation(ctx, string(convID(1)))
	require.NoError(t, err)
	require.Len(t, gotOwner, total)
	for _, rec := range gotOwner {
		require.Equal(t, string(convID(1)), rec.ConversationID)
	}
	gotOther, err := usage.ListByConversation(ctx, string(convID(2)))
	require.NoError(t, err)
	require.Empty(t, gotOther)
}

func TestUsageRepositoryAppendAndMoveExchangeBothOrders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	usage := NewUsageRepository(db)
	f := newExchangeFixture(t, true)
	require.NoError(t, repo.Save(ctx, f.origin))

	early := mustUsageRecord(t, usagedomain.Record{
		ID: "use_early", ConversationID: string(f.originID), MessageID: string(f.replyID),
		Kind: usagedomain.KindLLM, ProfileID: "llm-main", Model: "gpt-a",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(30 * time.Second),
		DurationMs: 1000, TTFTMs: int64Ptr(200), TokensKnown: true,
		Tokens:  usagedomain.TokenUsage{PromptTokens: 500, CompletionTokens: 100, TotalTokens: 600},
		Pricing: &usagedomain.Pricing{InputPerMTok: floatPtr(3), OutputPerMTok: floatPtr(15)},
	})
	require.NoError(t, usage.Append(ctx, []usagedomain.Record{early}))
	gotEarly, err := usage.ListByConversation(ctx, string(f.originID))
	require.NoError(t, err)
	require.Len(t, gotEarly, 1)
	require.Equal(t, "use_early", gotEarly[0].ID)

	require.NoError(t, repo.MoveExchange(ctx, f.move))

	late := mustUsageRecord(t, usagedomain.Record{
		ID: "use_late", ConversationID: string(f.originID), MessageID: string(f.replyID),
		Kind: usagedomain.KindTool, Tool: "create_conversation",
		Outcome: usagedomain.OutcomeOK, OccurredAt: testBaseTime.Add(31 * time.Second),
		DurationMs: 40,
	})
	require.NoError(t, usage.Append(ctx, []usagedomain.Record{late}))
	require.Equal(t, 2, rowCount(t, db, "usage_records"))

	gotDest, err := usage.ListByConversation(ctx, string(f.destID))
	require.NoError(t, err)
	require.Equal(t, []string{"use_early", "use_late"}, recordIDs(gotDest))
	expectedEarly := early
	expectedEarly.ConversationID = string(f.destID)
	require.Equal(t, expectedEarly, gotDest[0])
	gotOrigin, err := usage.ListByConversation(ctx, string(f.originID))
	require.NoError(t, err)
	require.Empty(t, gotOrigin)
}

func recordIDs(records []usagedomain.Record) []string {
	ids := make([]string, 0, len(records))
	for _, rec := range records {
		ids = append(ids, rec.ID)
	}
	return ids
}
