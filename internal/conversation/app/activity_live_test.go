package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/tools"
)

func TestActivityEventsMergeToSnapshotAndSpeechSignals(t *testing.T) {
	tests := []struct {
		name               string
		rounds             []scriptedRound
		wantFinalText      string
		wantAlreadyStream  bool
		wantFirstHadText   bool
		wantToolBoundary   bool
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
			wantFinalText:    "done",
			wantToolBoundary: true,
			wantFirstHadText: false,
			wantBoundaries:   []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:        []domain.ActivityKind{domain.ActivityKindAction, domain.ActivityKindFinal},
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
			wantFinalText:    "answer",
			wantToolBoundary: true,
			wantFirstHadText: true,
			wantBoundaries:   []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds: []domain.ActivityKind{
				domain.ActivityKindCommentary,
				domain.ActivityKindAction,
				domain.ActivityKindFinal,
			},
			wantCommentary: "checking ",
		},
		{
			name: "action-only success final empty",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{{FinishReason: ports.FinishStop}}},
			},
			wantFinalText:    "",
			wantToolBoundary: true,
			wantFirstHadText: false,
			wantBoundaries:   []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:        []domain.ActivityKind{domain.ActivityKindAction},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, _ := newRoundsModel(tc.rounds...)
			svc, repo, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(customTool("ok")),
				app.WithClock(steppingClock(time.Millisecond)),
			)
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			events := collect(stream)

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
			require.NotNil(t, done.Speech)
			require.Equal(t, app.SpeechFinal, done.Speech.Signal)
			require.Equal(t, tc.wantFinalText, done.Speech.FinalText)
			require.Equal(t, tc.wantAlreadyStream, done.Speech.AlreadyStreamed)
			require.GreaterOrEqual(t, done.Speech.Round, 1)

			snapshot := repo.snapshotMessages()[1].message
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

			for _, ev := range events {
				if ev.Kind != app.ReplyStarted {
					require.Equal(t, started.MessageID, ev.MessageID, "event %s message id", ev.Kind)
				}
			}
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
			svc, repo, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(customTool("ok")),
				app.WithClock(steppingClock(time.Millisecond)),
			)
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
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			if tc.cancelAtClaim {
				<-claim
				require.NoError(t, stream.Close())
				close(release)
			}
			events := collect(stream)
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

			snapshot := repo.snapshotMessages()[1].message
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
				scriptedToolCallChunk("call_1", "custom", `{"kind":"provider_kind","label":"provider label"}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(tool), app.WithClock(steppingClock(time.Millisecond)))
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		_ = collect(stream)
		action := findActionEntry(t, repo.snapshotMessages()[1].message.Activity(), "call_1")
		require.Equal(t, &domain.ActivityMetadata{
			Kind:  "future_kind",
			Label: "Future action",
			Icon:  "future_icon",
			Group: "future_group",
		}, action.Metadata)
	})

	t.Run("tool without metadata ignores provider json", func(t *testing.T) {
		model, _ := newRoundsModel(
			scriptedRound{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "custom", `{"kind":"provider_kind","label":"provider label"}`, ports.FinishToolCalls),
			}},
			scriptedRound{chunks: []ports.ChatChunk{
				{TextDelta: "done"},
				{FinishReason: ports.FinishStop},
			}},
		)
		svc, repo, _ := setupWithTools(t, model, newTestToolRegistry(customTool("ok")), app.WithClock(steppingClock(time.Millisecond)))
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		_ = collect(stream)
		action := findActionEntry(t, repo.snapshotMessages()[1].message.Activity(), "call_1")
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
		svc, repo, _ := setupWithTools(
			t,
			model,
			newTestToolRegistry(customTool("ok")),
			app.WithClock(steppingClock(time.Millisecond)),
		)
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		_ = collect(stream)
		msg := repo.snapshotMessages()[1].message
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
		svc, repo, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
		require.NoError(t, err)
		_ = collect(stream)
		action := findActionEntry(t, repo.snapshotMessages()[1].message.Activity(), "call_1")
		require.Nil(t, action.Metadata)
	})
}
