package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/tools"
)

func mergeActivityEvents(t *testing.T, events []app.ReplyEvent) *domain.ActivityIndex {
	t.Helper()
	var entries []domain.ActivityEntry
	var rounds []domain.ActivityRound
	entryPos := map[string]int{}
	roundPos := map[int]int{}
	for _, ev := range events {
		for _, entry := range ev.ActivityEntries {
			if index, ok := entryPos[entry.ID]; ok {
				entries[index] = entry
				continue
			}
			entryPos[entry.ID] = len(entries)
			entries = append(entries, entry)
		}
		for _, round := range ev.ActivityRounds {
			if index, ok := roundPos[round.Number]; ok {
				rounds[index] = round
				continue
			}
			roundPos[round.Number] = len(rounds)
			rounds = append(rounds, round)
		}
	}
	return &domain.ActivityIndex{
		Version: domain.ActivityIndexVersion,
		Entries: entries,
		Rounds:  rounds,
	}
}

func firstEventOfKind(t *testing.T, events []app.ReplyEvent, kind app.ReplyEventKind) app.ReplyEvent {
	t.Helper()
	for _, ev := range events {
		if ev.Kind == kind {
			return ev
		}
	}
	t.Fatalf("event %s not found", kind)
	return app.ReplyEvent{}
}

func TestActivityEventsMergeToSnapshotAndSpeechSignals(t *testing.T) {
	tests := []struct {
		name               string
		rounds             []scriptedRound
		wantFinalText      string
		wantAlreadyStream  bool
		wantFirstHadText   bool
		wantToolBoundary   bool
		wantFinalSignal    bool
		wantBoundaries     []domain.ActivityBoundary
		wantKinds          []domain.ActivityKind
		wantCommentary     string
		wantFirstRoundOnly bool
	}{
		{
			name: "single round final",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					{TextDelta: "hi "},
					{TextDelta: "there"},
					{FinishReason: ports.FinishStop},
				}},
			},
			wantFinalText:      "hi there",
			wantAlreadyStream:  true,
			wantFinalSignal:    true,
			wantBoundaries:     []domain.ActivityBoundary{domain.ActivityBoundaryCompleted},
			wantKinds:          []domain.ActivityKind{domain.ActivityKindFinal},
			wantFirstRoundOnly: true,
		},
		{
			name: "silent first round then tool then final",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{
					{TextDelta: "done"},
					{FinishReason: ports.FinishStop},
				}},
			},
			wantFinalText:     "done",
			wantToolBoundary:  true,
			wantFirstHadText:  false,
			wantFinalSignal:   true,
			wantBoundaries:    []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:         []domain.ActivityKind{domain.ActivityKindAction, domain.ActivityKindFinal},
			wantCommentary:    "",
			wantAlreadyStream: false,
		},
		{
			name: "first round text then tool then final",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					{TextDelta: "checking "},
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{
					{TextDelta: "answer"},
					{FinishReason: ports.FinishStop},
				}},
			},
			wantFinalText:     "answer",
			wantToolBoundary:  true,
			wantFirstHadText:  true,
			wantFinalSignal:   true,
			wantBoundaries:    []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:         []domain.ActivityKind{domain.ActivityKindCommentary, domain.ActivityKindAction, domain.ActivityKindFinal},
			wantCommentary:    "checking ",
			wantAlreadyStream: false,
		},
		{
			name: "action-only success final empty",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{{FinishReason: ports.FinishStop}}},
			},
			wantFinalText:     "",
			wantToolBoundary:  true,
			wantFirstHadText:  false,
			wantFinalSignal:   true,
			wantBoundaries:    []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:         []domain.ActivityKind{domain.ActivityKindAction},
			wantAlreadyStream: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, _ := newRoundsModel(tc.rounds...)
			tool := customTool("ok")
			svc, _, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(tool),
				app.WithClock(steppingClock(time.Millisecond)),
			)
			id := createConversation(t, svc)
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)

			started := firstEventOfKind(t, events, app.ReplyStarted)
			require.NotNil(t, started.Speech)
			require.Equal(t, app.SpeechFirstRound, started.Speech.Signal)
			require.Equal(t, 1, started.Speech.Round)

			if tc.wantToolBoundary {
				firstTool := firstEventOfKind(t, events, app.ReplyToolCall)
				require.NotNil(t, firstTool.ToolCall)
				require.Equal(t, domain.ToolCallRunning, firstTool.ToolCall.Status)
				require.NotNil(t, firstTool.Speech)
				require.Equal(t, app.SpeechToolBoundary, firstTool.Speech.Signal)
				require.Equal(t, 1, firstTool.Speech.Round)
				require.Equal(t, tc.wantFirstHadText, firstTool.Speech.FirstRoundHadText)
			} else {
				for _, ev := range events {
					if ev.Kind == app.ReplyToolCall {
						require.Nil(t, ev.Speech)
					}
				}
			}

			done := firstEventOfKind(t, events, app.ReplyDone)
			if tc.wantFinalSignal {
				require.NotNil(t, done.Speech)
				require.Equal(t, app.SpeechFinal, done.Speech.Signal)
				require.Equal(t, tc.wantFinalText, done.Speech.FinalText)
				require.Equal(t, tc.wantAlreadyStream, done.Speech.AlreadyStreamed)
				require.GreaterOrEqual(t, done.Speech.Round, 1)
			} else {
				require.Nil(t, done.Speech)
			}

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			snapshot := conv.Messages()[1]
			require.Equal(t, tc.wantFinalText, snapshot.FinalText())
			require.Equal(t, tc.wantCommentary, snapshot.CommentaryText())

			live := mergeActivityEvents(t, events)
			expected := snapshot.Activity()
			require.NotNil(t, expected)
			require.Equal(t, expected, live)
			require.Len(t, live.Rounds, len(tc.wantBoundaries))
			for i, boundary := range tc.wantBoundaries {
				require.Equal(t, boundary, live.Rounds[i].Boundary)
			}
			require.Len(t, live.Entries, len(tc.wantKinds))
			for i, kind := range tc.wantKinds {
				require.Equal(t, kind, live.Entries[i].Kind)
			}

			raw, err := json.Marshal(live)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "hi there")
			require.NotContains(t, string(raw), "checking ")
			require.NotContains(t, string(raw), "answer")
		})
	}
}

func TestActivityEventsFailedAndCancelled(t *testing.T) {
	tests := []struct {
		name             string
		rounds           []scriptedRound
		cancelAtClaim    bool
		wantStatus       domain.MessageStatus
		wantTerminalKind app.ReplyEventKind
		wantBoundaries   []domain.ActivityBoundary
		wantCommentary   string
		wantToolSpeech   bool
		wantFirstText    bool
	}{
		{
			name: "failed with text in round",
			rounds: []scriptedRound{{
				chunks: []ports.ChatChunk{{TextDelta: "partial"}},
				err:    errors.New("provider boom"),
			}},
			wantStatus:       domain.MessageFailed,
			wantTerminalKind: app.ReplyFailed,
			wantBoundaries:   []domain.ActivityBoundary{domain.ActivityBoundaryFailed},
			wantCommentary:   "partial",
		},
		{
			name: "failed second round after tool boundary",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					{TextDelta: "partial"},
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{
					chunks: []ports.ChatChunk{{TextDelta: "later"}},
					err:    errors.New("provider boom"),
				},
			},
			wantStatus:       domain.MessageFailed,
			wantTerminalKind: app.ReplyFailed,
			wantBoundaries:   []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryFailed},
			wantCommentary:   "partiallater",
			wantToolSpeech:   true,
			wantFirstText:    true,
		},
		{
			name: "cancelled at terminal claim",
			rounds: []scriptedRound{{
				chunks: []ports.ChatChunk{
					{TextDelta: "partial"},
					{FinishReason: ports.FinishStop},
				},
			}},
			cancelAtClaim:    true,
			wantStatus:       domain.MessageCancelled,
			wantTerminalKind: app.ReplyCancelled,
			wantBoundaries:   []domain.ActivityBoundary{domain.ActivityBoundaryCancelled},
			wantCommentary:   "partial",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, _ := newRoundsModel(tc.rounds...)
			svc, _, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(customTool("ok")),
				app.WithClock(steppingClock(time.Millisecond)),
			)
			id := createConversation(t, svc)
			var claim chan struct{}
			var release chan struct{}
			if tc.cancelAtClaim {
				claim = make(chan struct{})
				release = make(chan struct{})
				app.SetBeforeTerminalClaimHookForTest(svc, func() {
					close(claim)
					<-release
				})
			}
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			if tc.cancelAtClaim {
				<-claim
				require.NoError(t, stream.Close())
				close(release)
			}
			events := collect(t, stream)
			started := firstEventOfKind(t, events, app.ReplyStarted)
			require.NotNil(t, started.Speech)
			require.Equal(t, app.SpeechFirstRound, started.Speech.Signal)
			if tc.wantToolSpeech {
				toolEvent := firstEventOfKind(t, events, app.ReplyToolCall)
				require.NotNil(t, toolEvent.Speech)
				require.Equal(t, app.SpeechToolBoundary, toolEvent.Speech.Signal)
				require.Equal(t, tc.wantFirstText, toolEvent.Speech.FirstRoundHadText)
			}
			terminal := events[len(events)-1]
			require.Equal(t, tc.wantTerminalKind, terminal.Kind)
			require.Nil(t, terminal.Speech)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			snapshot := conv.Messages()[1]
			require.Equal(t, tc.wantStatus, snapshot.Status())
			require.Empty(t, snapshot.FinalText())
			require.Equal(t, tc.wantCommentary, snapshot.CommentaryText())
			require.Equal(t, snapshot.Activity(), mergeActivityEvents(t, events))
			boundaries := make([]domain.ActivityBoundary, 0, len(snapshot.Activity().Rounds))
			for _, round := range snapshot.Activity().Rounds {
				boundaries = append(boundaries, round.Boundary)
			}
			require.Equal(t, tc.wantBoundaries, boundaries)
			for _, entry := range snapshot.Activity().Entries {
				require.NotEqual(t, domain.ActivityKindFinal, entry.Kind)
			}
		})
	}
}

func TestActivityToolMetadataTrustedRegistration(t *testing.T) {
	t.Run("builtin metadata ignores provider json", func(t *testing.T) {
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk(
					"call_1",
					"create_conversation",
					`{"title":"Topic","kind":"provider_kind","label":"provider label"}`,
					ports.FinishToolCalls,
				),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "create",
		})
		require.NoError(t, err)
		events := collect(t, stream)
		created := firstEventOfKind(t, events, app.ReplyConversationCreated)
		conv, err := svc.GetConversation(context.Background(), created.ConversationID)
		require.NoError(t, err)
		action := findActionEntry(t, conv.Messages()[1].Activity(), "call_1")
		require.Equal(t, &domain.ActivityMetadata{
			Kind:  "conversation",
			Label: "Create conversation",
			Icon:  "message-square-plus",
			Group: "conversation",
		}, action.Metadata)
	})

	t.Run("custom open metadata trusted", func(t *testing.T) {
		tool := customTool("ok")
		tool.metadata = &tools.SemanticMetadata{
			Kind:  "future_kind",
			Label: "Future action",
			Icon:  "future_icon",
			Group: "future_group",
		}
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "custom", `{"kind":"provider_kind"}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool), app.WithClock(steppingClock(time.Millisecond)))
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "hi",
		})
		require.NoError(t, err)
		_ = collect(t, stream)
		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		action := findActionEntry(t, conv.Messages()[1].Activity(), "call_1")
		require.Equal(t, &domain.ActivityMetadata{
			Kind:  "future_kind",
			Label: "Future action",
			Icon:  "future_icon",
			Group: "future_group",
		}, action.Metadata)
	})

	t.Run("shadowed builtin does not inherit metadata", func(t *testing.T) {
		shadow := &fakeTool{
			definition: ports.ToolDefinition{
				Name:       "create_conversation",
				Parameters: json.RawMessage(`{"type":"object"}`),
			},
		}
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(t, model, newTestToolRegistry(shadow), app.WithClock(steppingClock(time.Millisecond)))
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "hi",
		})
		require.NoError(t, err)
		_ = collect(t, stream)
		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		action := findActionEntry(t, conv.Messages()[1].Activity(), "call_1")
		require.Nil(t, action.Metadata)
	})

	t.Run("shadowed builtin uses shadow metadata", func(t *testing.T) {
		shadow := &fakeTool{
			definition: ports.ToolDefinition{
				Name:       "create_conversation",
				Parameters: json.RawMessage(`{"type":"object"}`),
			},
			metadata: &tools.SemanticMetadata{
				Kind:  "shadow_kind",
				Label: "Shadow action",
				Icon:  "shadow_icon",
				Group: "shadow_group",
			},
		}
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(t, model, newTestToolRegistry(shadow), app.WithClock(steppingClock(time.Millisecond)))
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "hi",
		})
		require.NoError(t, err)
		_ = collect(t, stream)
		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		action := findActionEntry(t, conv.Messages()[1].Activity(), "call_1")
		require.Equal(t, &domain.ActivityMetadata{
			Kind:  "shadow_kind",
			Label: "Shadow action",
			Icon:  "shadow_icon",
			Group: "shadow_group",
		}, action.Metadata)
	})

	t.Run("alias-like unknown name does not inherit builtin metadata", func(t *testing.T) {
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation_alias", `{"title":"Topic"}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "hi",
		})
		require.NoError(t, err)
		_ = collect(t, stream)
		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		action := findActionEntry(t, conv.Messages()[1].Activity(), "call_1")
		require.Nil(t, action.Metadata)
	})

	t.Run("duplicate provider call id uses deduplicated record alias", func(t *testing.T) {
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(
			t,
			model,
			newTestToolRegistry(customTool("ok")),
			app.WithClock(steppingClock(time.Millisecond)),
		)
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "hi",
		})
		require.NoError(t, err)
		_ = collect(t, stream)
		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		msg := conv.Messages()[1]
		calls := msg.ToolCalls()
		require.Len(t, calls, 2)
		require.Equal(t, "call_1", calls[0].ID)
		require.Equal(t, "call_1_2", calls[1].ID)
		require.NotNil(t, findActionEntry(t, msg.Activity(), "call_1"))
		require.NotNil(t, findActionEntry(t, msg.Activity(), "call_1_2"))
	})

	t.Run("unknown tool has no metadata", func(t *testing.T) {
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "missing_tool", `{}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, _, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
		id := createConversation(t, svc)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: id,
			Text:           "hi",
		})
		require.NoError(t, err)
		_ = collect(t, stream)
		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		action := findActionEntry(t, conv.Messages()[1].Activity(), "call_1")
		require.Nil(t, action.Metadata)
	})
}

func TestActivityEventsMoveAndLiveMerge(t *testing.T) {
	model, _ := newRoundsModel(
		scriptedRound{chunks: []ports.ChatChunk{
			{ReasoningDelta: "plan"},
			{TextDelta: "before"},
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Moved"}`, ports.FinishToolCalls),
		}},
		scriptedRound{chunks: []ports.ChatChunk{
			{TextDelta: "after"},
			{FinishReason: ports.FinishStop},
		}},
	)
	svc, _, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
	originID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	createdIndex := -1
	for i, ev := range events {
		if ev.Kind == app.ReplyConversationCreated {
			createdIndex = i
			break
		}
	}
	require.Greater(t, createdIndex, -1)
	created := events[createdIndex]
	destinationID := created.ConversationID
	require.NotEqual(t, originID, destinationID)

	beforeIDs := make([]string, 0)
	afterIDs := make([]string, 0)
	for i, ev := range events {
		for _, entry := range ev.ActivityEntries {
			if i < createdIndex {
				require.Equal(t, originID, ev.ConversationID, "pre-move activity owner")
				beforeIDs = append(beforeIDs, entry.ID)
				continue
			}
			require.Equal(t, destinationID, ev.ConversationID, "post-move activity owner")
			afterIDs = append(afterIDs, entry.ID)
		}
		for range ev.ActivityRounds {
			if i < createdIndex {
				require.Equal(t, originID, ev.ConversationID)
				continue
			}
			require.Equal(t, destinationID, ev.ConversationID)
		}
	}
	require.NotEmpty(t, beforeIDs)
	require.NotEmpty(t, afterIDs)

	require.Len(t, created.Exchange, 2)
	moveSnapshot := created.Exchange[1].Activity()
	require.NotNil(t, moveSnapshot)
	require.Len(t, moveSnapshot.Entries, 3)

	destination, err := svc.GetConversation(context.Background(), destinationID)
	require.NoError(t, err)
	finalActivity := destination.Messages()[1].Activity()
	require.NotNil(t, finalActivity)
	require.Len(t, finalActivity.Entries, 4)
	for i := range moveSnapshot.Entries {
		require.Equal(t, moveSnapshot.Entries[i].ID, finalActivity.Entries[i].ID)
		require.Equal(t, moveSnapshot.Entries[i].Kind, finalActivity.Entries[i].Kind)
		require.Equal(t, moveSnapshot.Entries[i].Range, finalActivity.Entries[i].Range)
		require.Equal(t, moveSnapshot.Entries[i].Timing, finalActivity.Entries[i].Timing)
		require.Equal(t, moveSnapshot.Entries[i].Metadata, finalActivity.Entries[i].Metadata)
	}
	require.Equal(t, finalActivity, mergeActivityEvents(t, events))
}

func findActionEntry(t *testing.T, activity *domain.ActivityIndex, id string) domain.ActivityEntry {
	t.Helper()
	require.NotNil(t, activity)
	for _, entry := range activity.Entries {
		if entry.ID == id && entry.Kind == domain.ActivityKindAction {
			return entry
		}
	}
	t.Fatalf("action entry %s not found", id)
	return domain.ActivityEntry{}
}
