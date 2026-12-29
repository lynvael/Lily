package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

type scriptedRound struct {
	chunks []ports.ChatChunk
	err    error
}

func newRoundsModel(rounds ...scriptedRound) (*fakeChatModel, *[]ports.ChatRequest) {
	requests := &[]ports.ChatRequest{}
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		*requests = append(*requests, req)
		index := len(*requests) - 1
		if index >= len(rounds) {
			return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}}}, nil
		}
		round := rounds[index]
		return &scriptedStream{chunks: round.chunks, err: round.err}, nil
	}}
	return model, requests
}

func customTool(result string) *fakeTool {
	return &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, ports.ToolCall) (testToolResult, error) {
			return testToolResult{Content: result}, nil
		},
	}
}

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
			svc, store, _ := setupWithTools(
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
			require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			messages := conv.Messages()
			require.Len(t, messages, 2)
			msg := messages[1]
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

			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Equal(t, activity, stored.Messages()[1].Activity())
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
			svc, store, _ := setupWithTools(
				t,
				model,
				newTestToolRegistry(tool),
				app.WithClock(steppingClock(time.Millisecond)),
			)
			id := createConversation(t, svc)

			var claimReached chan struct{}
			var release chan struct{}
			var releaseOnce sync.Once
			if tc.cancelAtClaim {
				claimReached = make(chan struct{})
				release = make(chan struct{})
				unblock := func() {
					releaseOnce.Do(func() { close(release) })
				}
				t.Cleanup(unblock)
				app.SetBeforeTerminalClaimHookForTest(svc, func() {
					close(claimReached)
					<-release
				})
			}

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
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
			events := collect(t, stream)
			terminalKind := app.ReplyFailed
			if tc.wantStatus == domain.MessageCancelled {
				terminalKind = app.ReplyCancelled
			}
			require.Equal(t, terminalKind, events[len(events)-1].Kind)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			msg := conv.Messages()[1]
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

			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Equal(t, activity, stored.Messages()[1].Activity())
		})
	}
}

func TestSendMessageActivityMovePreservesIndex(t *testing.T) {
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
	svc, store, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
	id := createConversation(t, svc)

	var movedMu sync.Mutex
	var movedAssistant domain.Message
	var movedConversationID domain.ConversationID
	store.setMoveHook(func(move domain.ExchangeMove) error {
		destination := move.Destination()
		if destination == nil {
			return errors.New("missing destination")
		}
		messages := destination.Messages()
		movedMu.Lock()
		movedAssistant = messages[len(messages)-1]
		movedConversationID = destination.ID()
		movedMu.Unlock()
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)

	var createdEvent *app.ReplyEvent
	for i := range events {
		if events[i].Kind == app.ReplyConversationCreated {
			createdEvent = &events[i]
			break
		}
	}
	require.NotNil(t, createdEvent)
	require.Equal(t, movedConversationID, createdEvent.ConversationID)

	movedMu.Lock()
	atMove := movedAssistant
	movedMu.Unlock()
	require.NotEmpty(t, atMove.ID())
	moveActivity := atMove.Activity()
	require.NotNil(t, moveActivity)
	require.Len(t, moveActivity.Rounds, 1)
	require.Equal(t, domain.ActivityBoundaryToolCalls, moveActivity.Rounds[0].Boundary)
	require.Len(t, moveActivity.Entries, 3)
	require.Equal(t, []domain.ActivityKind{
		domain.ActivityKindReasoning,
		domain.ActivityKindCommentary,
		domain.ActivityKindAction,
	}, []domain.ActivityKind{
		moveActivity.Entries[0].Kind,
		moveActivity.Entries[1].Kind,
		moveActivity.Entries[2].Kind,
	})
	require.Equal(t, "call_1", moveActivity.Entries[2].ID)
	require.NotNil(t, moveActivity.Entries[2].Timing.End)
	require.NotNil(t, moveActivity.Entries[2].Timing.Duration)

	require.Len(t, createdEvent.Exchange, 2)
	exchangeAssistant := createdEvent.Exchange[1]
	require.Equal(t, atMove.ID(), exchangeAssistant.ID())
	require.Equal(t, moveActivity, exchangeAssistant.Activity())

	destination, err := svc.GetConversation(context.Background(), createdEvent.ConversationID)
	require.NoError(t, err)
	messages := destination.Messages()
	require.Len(t, messages, 2)
	finalMsg := messages[1]
	require.Equal(t, atMove.ID(), finalMsg.ID())
	require.Equal(t, domain.MessageCompleted, finalMsg.Status())
	require.Equal(t, "beforeafter", finalMsg.Text())
	require.Equal(t, "after", finalMsg.FinalText())
	require.Equal(t, "before", finalMsg.CommentaryText())

	finalActivity := finalMsg.Activity()
	require.NotNil(t, finalActivity)
	require.Len(t, finalActivity.Rounds, 2)
	require.Equal(t, domain.ActivityBoundaryCompleted, finalActivity.Rounds[1].Boundary)
	require.Len(t, finalActivity.Entries, 4)
	for i := range moveActivity.Entries {
		require.Equal(t, moveActivity.Entries[i], finalActivity.Entries[i])
	}
	require.Equal(t, domain.ActivityKindFinal, finalActivity.Entries[3].Kind)
	require.Equal(t, 2, finalActivity.Entries[3].Round)

	_, err = domain.RestoreMessage(
		finalMsg.ID(),
		finalMsg.Role(),
		finalMsg.Text(),
		finalMsg.Status(),
		finalMsg.CreatedAt(),
		finalMsg.UpdatedAt(),
		domain.RestoredArtifacts{
			Reasoning: finalMsg.Reasoning(),
			ToolCalls: finalMsg.ToolCalls(),
			Activity:  finalActivity,
		},
		finalMsg.Stats(),
	)
	require.NoError(t, err)
}

func TestSendMessageActivityCancelAfterMove(t *testing.T) {
	model, _ := newRoundsModel(
		scriptedRound{chunks: []ports.ChatChunk{
			{TextDelta: "before "},
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Moved"}`, ports.FinishToolCalls),
		}},
		scriptedRound{chunks: []ports.ChatChunk{
			{TextDelta: "final-looking"},
			{FinishReason: ports.FinishStop},
		}},
	)
	svc, store, _ := setupWithTools(t, model, nil, app.WithClock(steppingClock(time.Millisecond)))
	id := createConversation(t, svc)

	var movedMu sync.Mutex
	var movedConversationID domain.ConversationID
	store.setMoveHook(func(move domain.ExchangeMove) error {
		destination := move.Destination()
		if destination == nil {
			return errors.New("missing destination")
		}
		movedMu.Lock()
		movedConversationID = destination.ID()
		movedMu.Unlock()
		return nil
	})

	claimReached := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() {
		releaseOnce.Do(func() { close(release) })
	}
	t.Cleanup(unblock)
	app.SetBeforeTerminalClaimHookForTest(svc, func() {
		close(claimReached)
		<-release
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	select {
	case <-claimReached:
	case <-time.After(5 * time.Second):
		t.Fatal("generation did not reach the terminal claim")
	}
	require.NoError(t, stream.Close())
	releaseOnce.Do(func() { close(release) })
	events := collect(t, stream)
	require.Equal(t, app.ReplyCancelled, events[len(events)-1].Kind)

	movedMu.Lock()
	destinationID := movedConversationID
	movedMu.Unlock()
	require.NotEmpty(t, destinationID)

	destination, err := svc.GetConversation(context.Background(), destinationID)
	require.NoError(t, err)
	msg := destination.Messages()[1]
	require.Equal(t, domain.MessageCancelled, msg.Status())
	require.Empty(t, msg.FinalText())
	require.Equal(t, "before final-looking", msg.CommentaryText())

	activity := msg.Activity()
	require.NotNil(t, activity)
	require.Len(t, activity.Rounds, 2)
	require.Equal(t, domain.ActivityBoundaryToolCalls, activity.Rounds[0].Boundary)
	require.Equal(t, domain.ActivityBoundaryCancelled, activity.Rounds[1].Boundary)
	require.Len(t, activity.Entries, 3)
	require.Equal(t, domain.ActivityKindCommentary, activity.Entries[0].Kind)
	require.Equal(t, domain.ActivityKindAction, activity.Entries[1].Kind)
	require.Equal(t, "call_1", activity.Entries[1].ID)
	require.Equal(t, domain.ActivityKindCommentary, activity.Entries[2].Kind)
	require.Equal(t, 2, activity.Entries[2].Round)
	require.NotNil(t, activity.Entries[1].Timing.End)
	require.NotNil(t, activity.Entries[1].Timing.Duration)
}

func TestSendMessageReplayUnchangedByActivity(t *testing.T) {
	for _, preserve := range []bool{true, false} {
		name := "preserve thinking off"
		if preserve {
			name = "preserve thinking on"
		}
		t.Run(name, func(t *testing.T) {
			buildRequest := func(t *testing.T, withActivity bool) ports.ChatRequest {
				t.Helper()
				model, requests := newRequestsRecorder([]ports.ChatChunk{
					{TextDelta: "next answer", FinishReason: ports.FinishStop},
				})
				prefs := &fakeReplyPreferences{preserve: preserve}
				svc, store, _ := setupWithOptions(
					t,
					model,
					app.WithReplyPreferences(prefs),
					app.WithClock(steppingClock(time.Millisecond)),
				)
				convID := createConversation(t, svc)
				conv, err := store.Get(context.Background(), convID)
				require.NoError(t, err)
				userID, err := domain.NewMessageID()
				require.NoError(t, err)
				userMsg, err := conv.AppendUserMessage(userID, "old question", fixedTestTime())
				require.NoError(t, err)
				assistantID, err := domain.NewMessageID()
				require.NoError(t, err)
				artifacts := domain.RestoredArtifacts{
					Reasoning: "old reasoning",
					ToolCalls: []domain.ToolCallRecord{{
						ID:        "call_1",
						Name:      "custom",
						Arguments: `{"x":1}`,
						Result:    `{"ok":true}`,
						Status:    domain.ToolCallCompleted,
						Duration:  time.Second,
					}},
				}
				if withActivity {
					artifacts.Activity = &domain.ActivityIndex{
						Version: domain.ActivityIndexVersion,
						Entries: []domain.ActivityEntry{
							{
								ID:        "seg_1",
								Kind:      domain.ActivityKindReasoning,
								Round:     1,
								Placement: domain.ActivityPlacementRound,
								Range: &domain.ActivityRange{
									Source: domain.ActivitySourceReasoning,
									Start:  0,
									End:    len("old reasoning"),
								},
							},
							{
								ID:        "seg_2",
								Kind:      domain.ActivityKindFinal,
								Round:     1,
								Placement: domain.ActivityPlacementRound,
								Range: &domain.ActivityRange{
									Source: domain.ActivitySourceText,
									Start:  0,
									End:    len("old answer"),
								},
							},
							{
								ID:        "call_1",
								Kind:      domain.ActivityKindAction,
								Round:     1,
								Placement: domain.ActivityPlacementToolBoundary,
							},
						},
						Rounds: []domain.ActivityRound{{
							Number:   1,
							Boundary: domain.ActivityBoundaryCompleted,
						}},
					}
				}
				assistantMsg, err := domain.RestoreMessage(
					assistantID,
					domain.RoleAssistant,
					"old answer",
					domain.MessageCompleted,
					fixedTestTime(),
					fixedTestTime(),
					artifacts,
					nil,
				)
				require.NoError(t, err)
				restored, err := domain.RestoreConversation(
					convID,
					conv.Title(),
					conv.CreatedAt(),
					conv.UpdatedAt(),
					[]domain.Message{userMsg, assistantMsg},
				)
				require.NoError(t, err)
				require.NoError(t, store.Save(context.Background(), restored))

				stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
					ConversationID: convID,
					Text:           "next",
				})
				require.NoError(t, err)
				_ = collect(t, stream)
				require.Len(t, *requests, 1)
				return (*requests)[0]
			}

			withActivity := buildRequest(t, true)
			legacy := buildRequest(t, false)
			require.Equal(t, withActivity, legacy)
			require.Len(t, legacy.Messages, 3)
			require.Equal(t, "old answer", legacy.Messages[1].Content)
			if preserve {
				require.Equal(t, "old reasoning", legacy.Messages[1].ReasoningContent)
			} else {
				require.Empty(t, legacy.Messages[1].ReasoningContent)
			}
		})
	}
}
