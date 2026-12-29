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

func twoFinalActivity(firstLabel, secondLabel string) *convdomain.ActivityIndex {
	return &convdomain.ActivityIndex{
		Version: convdomain.ActivityIndexVersion,
		Rounds: []convdomain.ActivityRound{{
			Number:   1,
			Boundary: convdomain.ActivityBoundaryCompleted,
		}},
		Entries: []convdomain.ActivityEntry{
			{
				ID:        "seg_1",
				Kind:      convdomain.ActivityKindFinal,
				Round:     1,
				Placement: convdomain.ActivityPlacementRound,
				Range:     &convdomain.ActivityRange{Source: convdomain.ActivitySourceText, Start: 0, End: 2},
				Metadata:  &convdomain.ActivityMetadata{Label: firstLabel},
			},
			{
				ID:        "seg_2",
				Kind:      convdomain.ActivityKindFinal,
				Round:     1,
				Placement: convdomain.ActivityPlacementRound,
				Range:     &convdomain.ActivityRange{Source: convdomain.ActivitySourceText, Start: 2, End: 5},
				Metadata:  &convdomain.ActivityMetadata{Label: secondLabel},
			},
		},
	}
}

func TestConversationRepositoryChildWritesAreChangedOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	base := testBaseTime

	callsBefore := fixtureToolCalls()
	convOne := artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{ToolCalls: callsBefore})
	require.NoError(t, repo.Save(ctx, convOne))

	callsAfter := fixtureToolCalls()
	callsAfter[1].Result = `{"error":"changed"}`
	convOneAfter := artifactsConversation(t, convID(1), convdomain.RestoredArtifacts{ToolCalls: callsAfter})
	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_unchanged_tool_call BEFORE UPDATE ON message_tool_calls
		 WHEN OLD.message_id = '%s' AND OLD.id <> 'call_2'
		 BEGIN SELECT RAISE(ABORT, 'unexpected tool call update'); END`,
		string(msgID(2)),
	))
	require.NoError(t, repo.Save(ctx, convOneAfter))
	execSQL(t, db, `DROP TRIGGER reject_unchanged_tool_call`)
	callsRows := storedToolCallRows(t, db, msgID(2))
	require.Len(t, callsRows, 3)
	require.Equal(t, fixtureToolCalls()[0].Result, callsRows[0].Result)
	require.Equal(t, `{"error":"changed"}`, callsRows[1].Result)
	require.Equal(t, fixtureToolCalls()[2].Result, callsRows[2].Result)

	assistantBefore := mustMessageWithArtifacts(t, msgID(21), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second),
		convdomain.RestoredArtifacts{Activity: twoFinalActivity("one", "two")})
	convTwo := mustConversation(t, convID(2), "Entries", base, base.Add(time.Second),
		mustMessage(t, msgID(20), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base),
		assistantBefore)
	require.NoError(t, repo.Save(ctx, convTwo))

	assistantAfter := mustMessageWithArtifacts(t, msgID(21), convdomain.RoleAssistant, "hello",
		convdomain.MessageCompleted, base.Add(time.Second), base.Add(time.Second),
		convdomain.RestoredArtifacts{Activity: twoFinalActivity("one", "two-changed")})
	convTwoAfter := mustConversation(t, convID(2), "Entries", base, base.Add(time.Second),
		mustMessage(t, msgID(20), convdomain.RoleUser, "hi", convdomain.MessageCompleted, base, base),
		assistantAfter)
	execSQL(t, db, fmt.Sprintf(
		`CREATE TRIGGER reject_unchanged_entry BEFORE UPDATE ON message_activity_entries
		 WHEN OLD.message_id = '%s' AND OLD.entry_id <> 'seg_2'
		 BEGIN SELECT RAISE(ABORT, 'unexpected entry update'); END`,
		string(msgID(21)),
	))
	require.NoError(t, repo.Save(ctx, convTwoAfter))
	execSQL(t, db, `DROP TRIGGER reject_unchanged_entry`)
	entries := storedActivityEntryRows(t, db, msgID(21))
	require.Len(t, entries, 2)
	require.Equal(t, "one", entries[0].MetadataLabel.String)
	require.Equal(t, "two-changed", entries[1].MetadataLabel.String)

	for _, table := range []string{
		"messages", "message_tool_calls", "message_activity_rounds", "message_activity_entries",
	} {
		execSQL(t, db, fmt.Sprintf(
			`CREATE TRIGGER reject_unchanged_%s BEFORE UPDATE ON %s
			 BEGIN SELECT RAISE(ABORT, 'unexpected update on %s'); END`,
			table, table, table,
		))
	}
	require.NoError(t, repo.Save(ctx, convOneAfter))
	require.NoError(t, repo.Save(ctx, convTwoAfter))
}

func TestConversationRepositorySaveChildFailureRollsBackAll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	repo := NewConversationRepository(db)
	conv := activityConversation(t, convID(1))
	execSQL(t, db, `CREATE TRIGGER reject_child_insert
	 BEFORE INSERT ON message_activity_entries
	 WHEN NEW.entry_id = 'seg_3'
	 BEGIN SELECT RAISE(ABORT, 'injected child insert failure'); END`)

	err := repo.Save(ctx, conv)
	require.ErrorContains(t, err, "injected child insert failure")
	_, err = repo.Get(ctx, convID(1))
	require.ErrorIs(t, err, convports.ErrNotFound)
	for _, table := range []string{
		"conversations", "messages", "message_tool_calls",
		"message_activity_rounds", "message_activity_entries",
	} {
		require.Equal(t, 0, rowCount(t, db, table), "table %s", table)
	}
}
