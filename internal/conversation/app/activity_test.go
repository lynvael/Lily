package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

func TestSendMessageActivityMultiRound(t *testing.T) {
	tests := []struct {
		name           string
		rounds         []scriptedRound
		wantText       string
		wantStatus     domain.MessageStatus
		wantBoundaries []domain.ActivityBoundary
		wantKinds      []domain.ActivityKind
		wantRounds     []int
		wantFinal      string
		wantCommentary string
		wantReasoning  string
		wantActionIDs  []string
	}{
		{
			name: "two tool rounds and final",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					{ReasoningDelta: "plan"},
					{TextDelta: "Let me check. "},
					scriptedToolCallChunk("call_1", "custom", `{"v":1}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{
					{TextDelta: "Working. "},
					scriptedToolCallChunk("call_2", "custom", `{"v":2}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{
					{TextDelta: "All "},
					{TextDelta: "done."},
					{FinishReason: ports.FinishStop},
				}},
			},
			wantText:       "Let me check. Working. All done.",
			wantStatus:     domain.MessageCompleted,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds: []domain.ActivityKind{
				domain.ActivityKindReasoning,
				domain.ActivityKindCommentary,
				domain.ActivityKindAction,
				domain.ActivityKindCommentary,
				domain.ActivityKindAction,
				domain.ActivityKindFinal,
			},
			wantRounds:     []int{1, 1, 1, 2, 2, 3},
			wantFinal:      "All done.",
			wantCommentary: "Let me check. Working. ",
			wantReasoning:  "plan",
			wantActionIDs:  []string{"call_1", "call_2"},
		},
		{
			name: "silent first round boundary",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{
					{TextDelta: "done"},
					{FinishReason: ports.FinishStop},
				}},
			},
			wantText:       "done",
			wantStatus:     domain.MessageCompleted,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:      []domain.ActivityKind{domain.ActivityKindAction, domain.ActivityKindFinal},
			wantRounds:     []int{1, 2},
			wantFinal:      "done",
			wantActionIDs:  []string{"call_1"},
		},
		{
			name: "single round final",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					{TextDelta: "hi "},
					{TextDelta: "there"},
					{FinishReason: ports.FinishStop},
				}},
			},
			wantText:       "hi there",
			wantStatus:     domain.MessageCompleted,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryCompleted},
			wantKinds:      []domain.ActivityKind{domain.ActivityKindFinal},
			wantRounds:     []int{1},
			wantFinal:      "hi there",
		},
		{
			name: "action-only success",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{chunks: []ports.ChatChunk{{FinishReason: ports.FinishStop}}},
			},
			wantText:       "",
			wantStatus:     domain.MessageCompleted,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryToolCalls, domain.ActivityBoundaryCompleted},
			wantKinds:      []domain.ActivityKind{domain.ActivityKindAction},
			wantRounds:     []int{1},
			wantActionIDs:  []string{"call_1"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, _ := newRoundsModel(tc.rounds...)
			tool := customTool("UNIQUE_RESULT")
			svc, repo, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(tool),
				app.WithClock(steppingClock(time.Millisecond)),
			)
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			events := collect(stream)
			require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)

			msgs := repo.snapshotMessages()
			require.Len(t, msgs, 2)
			msg := msgs[1].message
			require.Equal(t, tc.wantStatus, msg.Status())
			require.Equal(t, tc.wantText, msg.Text())
			require.Equal(t, tc.wantFinal, msg.FinalText())
			require.Equal(t, tc.wantCommentary, msg.CommentaryText())
			require.Equal(t, tc.wantReasoning, msg.ActivityText(domain.ActivityKindReasoning))

			activity := msg.Activity()
			require.NotNil(t, activity)
			require.Equal(t, domain.ActivityIndexVersion, activity.Version)
			boundaries := make([]domain.ActivityBoundary, 0, len(activity.Rounds))
			for _, round := range activity.Rounds {
				boundaries = append(boundaries, round.Boundary)
				require.NotNil(t, round.Timing.Start)
				require.NotNil(t, round.Timing.End)
				require.NotNil(t, round.Timing.Duration)
				require.GreaterOrEqual(t, *round.Timing.Duration, time.Duration(0))
			}
			require.Equal(t, tc.wantBoundaries, boundaries)

			kinds := make([]domain.ActivityKind, 0, len(activity.Entries))
			rounds := make([]int, 0, len(activity.Entries))
			var actionIDs []string
			for _, entry := range activity.Entries {
				kinds = append(kinds, entry.Kind)
				rounds = append(rounds, entry.Round)
				if entry.Kind == domain.ActivityKindAction {
					actionIDs = append(actionIDs, entry.ID)
					require.NotNil(t, entry.Timing.Start)
					require.NotNil(t, entry.Timing.End)
					require.NotNil(t, entry.Timing.Duration)
					require.GreaterOrEqual(t, *entry.Timing.Duration, time.Duration(0))
				} else {
					require.NotNil(t, entry.Range)
					require.Less(t, entry.Range.Start, entry.Range.End)
				}
			}
			require.Equal(t, tc.wantKinds, kinds)
			require.Equal(t, tc.wantRounds, rounds)
			require.Equal(t, tc.wantActionIDs, actionIDs)

			toolCalls := msg.ToolCalls()
			require.Len(t, toolCalls, len(tc.wantActionIDs))
			for i, call := range toolCalls {
				require.Equal(t, call.ID, actionIDs[i])
				require.Equal(t, domain.ToolCallCompleted, call.Status)
			}

			_, err = domain.RestoreMessage(
				msg.ID(),
				msg.Role(),
				msg.Text(),
				msg.Status(),
				msg.CreatedAt(),
				msg.UpdatedAt(),
				domain.RestoredArtifacts{
					Reasoning: msg.Reasoning(),
					ToolCalls: msg.ToolCalls(),
					Activity:  activity,
				},
				msg.Stats(),
			)
			require.NoError(t, err)
			require.Equal(t, activity, msg.Activity())
		})
	}
}

func TestSendMessageActivityFailedAndCancelled(t *testing.T) {
	tests := []struct {
		name           string
		rounds         []scriptedRound
		cancelAtClaim  bool
		wantStatus     domain.MessageStatus
		wantBoundaries []domain.ActivityBoundary
		wantKinds      []domain.ActivityKind
		wantRounds     []int
		wantText       string
		wantCommentary string
	}{
		{
			name: "stream error in first round",
			rounds: []scriptedRound{{
				chunks: []ports.ChatChunk{{TextDelta: "partial"}},
				err:    errors.New("provider boom"),
			}},
			wantStatus:     domain.MessageFailed,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryFailed},
			wantKinds:      []domain.ActivityKind{domain.ActivityKindCommentary},
			wantRounds:     []int{1},
			wantText:       "partial",
			wantCommentary: "partial",
		},
		{
			name: "stream error in second round after tool",
			rounds: []scriptedRound{
				{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				}},
				{
					chunks: []ports.ChatChunk{{TextDelta: "later"}},
					err:    errors.New("provider boom"),
				},
			},
			wantStatus: domain.MessageFailed,
			wantBoundaries: []domain.ActivityBoundary{
				domain.ActivityBoundaryToolCalls,
				domain.ActivityBoundaryFailed,
			},
			wantKinds:      []domain.ActivityKind{domain.ActivityKindAction, domain.ActivityKindCommentary},
			wantRounds:     []int{1, 2},
			wantText:       "later",
			wantCommentary: "later",
		},
		{
			name: "tool call fragments without finish reason",
			rounds: []scriptedRound{{
				chunks: []ports.ChatChunk{{
					ToolCalls: []ports.ToolCallDelta{{
						Index:          0,
						ID:             "call_1",
						Name:           "custom",
						ArgumentsDelta: `{}`,
					}},
				}},
			}},
			wantStatus:     domain.MessageFailed,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryFailed},
			wantKinds:      []domain.ActivityKind{},
			wantRounds:     []int{},
		},
		{
			name: "cancelled at terminal claim",
			rounds: []scriptedRound{{
				chunks: []ports.ChatChunk{
					{TextDelta: "partial"},
					{FinishReason: ports.FinishStop},
				},
			}},
			cancelAtClaim:  true,
			wantStatus:     domain.MessageCancelled,
			wantBoundaries: []domain.ActivityBoundary{domain.ActivityBoundaryCancelled},
			wantKinds:      []domain.ActivityKind{domain.ActivityKindCommentary},
			wantRounds:     []int{1},
			wantText:       "partial",
			wantCommentary: "partial",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, _ := newRoundsModel(tc.rounds...)
			tool := customTool("ok")
			svc, repo, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(tool),
				app.WithClock(steppingClock(time.Millisecond)),
			)
			var claimReached chan struct{}
			var release chan struct{}
			var releaseOnce sync.Once
			if tc.cancelAtClaim {
				claimReached = make(chan struct{})
				release = make(chan struct{})
				unblock := func() { releaseOnce.Do(func() { close(release) }) }
				t.Cleanup(unblock)
				app.SetBeforeTerminalClaimHookForTest(svc, func() {
					close(claimReached)
					<-release
				})
			}
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{Text: "hi"})
			require.NoError(t, err)
			if tc.cancelAtClaim {
				select {
				case <-claimReached:
				case <-time.After(5 * time.Second):
					t.Fatal("generation did not reach the terminal claim")
				}
				require.NoError(t, stream.Close())
				releaseOnce.Do(func() { close(release) })
			}
			events := collect(stream)
			terminalKind := app.ReplyFailed
			if tc.wantStatus == domain.MessageCancelled {
				terminalKind = app.ReplyCancelled
			}
			require.Equal(t, terminalKind, events[len(events)-1].Kind)

			msg := repo.snapshotMessages()[1].message
			require.Equal(t, tc.wantStatus, msg.Status())
			require.Equal(t, tc.wantText, msg.Text())
			require.Empty(t, msg.FinalText())
			require.Equal(t, tc.wantCommentary, msg.CommentaryText())

			activity := msg.Activity()
			require.NotNil(t, activity)
			boundaries := make([]domain.ActivityBoundary, 0, len(activity.Rounds))
			for _, round := range activity.Rounds {
				boundaries = append(boundaries, round.Boundary)
				require.NotNil(t, round.Timing.Start)
				require.NotNil(t, round.Timing.End)
				require.NotNil(t, round.Timing.Duration)
			}
			require.Equal(t, tc.wantBoundaries, boundaries)
			kinds := make([]domain.ActivityKind, 0, len(activity.Entries))
			rounds := make([]int, 0, len(activity.Entries))
			for _, entry := range activity.Entries {
				kinds = append(kinds, entry.Kind)
				rounds = append(rounds, entry.Round)
				require.NotEqual(t, domain.ActivityKindFinal, entry.Kind)
			}
			require.Equal(t, tc.wantKinds, kinds)
			require.Equal(t, tc.wantRounds, rounds)

			_, err = domain.RestoreMessage(
				msg.ID(),
				msg.Role(),
				msg.Text(),
				msg.Status(),
				msg.CreatedAt(),
				msg.UpdatedAt(),
				domain.RestoredArtifacts{
					Reasoning: msg.Reasoning(),
					ToolCalls: msg.ToolCalls(),
					Activity:  activity,
				},
				msg.Stats(),
			)
			require.NoError(t, err)
			require.Equal(t, activity, msg.Activity())
		})
	}
}
