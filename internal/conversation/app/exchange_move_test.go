package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

// blockingAfterChunkStream emits one text delta and then waits for cancellation
// or release, keeping a moved generation alive while a test drives the
// ownership boundary.
type blockingAfterChunkStream struct {
	mu      sync.Mutex
	ctx     context.Context
	chunk   ports.ChatChunk
	sent    bool
	release chan struct{}
}

var _ contextAwareStream = (*blockingAfterChunkStream)(nil)

func (s *blockingAfterChunkStream) setContext(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
}

func (s *blockingAfterChunkStream) Recv() (ports.ChatChunk, error) {
	s.mu.Lock()
	ctx := s.ctx
	if !s.sent {
		s.sent = true
		chunk := s.chunk
		s.mu.Unlock()
		return chunk, nil
	}
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return ports.ChatChunk{}, ctx.Err()
	case <-s.release:
		return ports.ChatChunk{}, io.EOF
	}
}

func (s *blockingAfterChunkStream) Close() error { return nil }

func seedHistory(t *testing.T, store *fakeStore, id domain.ConversationID) {
	t.Helper()
	conv, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	oldUser, err := domain.NewMessageID()
	require.NoError(t, err)
	_, err = conv.AppendUserMessage(oldUser, "old question", fixedTestTime())
	require.NoError(t, err)
	oldReply, err := domain.NewMessageID()
	require.NoError(t, err)
	_, err = conv.AppendAssistantMessage(oldReply, "old answer", fixedTestTime())
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), conv))
}

func findEvent(t *testing.T, events []app.ReplyEvent, kind app.ReplyEventKind) app.ReplyEvent {
	t.Helper()
	for _, ev := range events {
		if ev.Kind == kind {
			return ev
		}
	}
	t.Fatalf("event %s not found in %v", kind, kinds(events))
	return app.ReplyEvent{}
}

func TestCreateConversationMovesExchange(t *testing.T) {
	tests := []struct {
		name        string
		withHistory bool
	}{
		{name: "empty origin is deleted"},
		{name: "origin survives with retained history", withHistory: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk("call_1", "create_conversation", `{"title":"New topic"}`, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{
					{TextDelta: "after "},
					{TextDelta: "move"},
					{FinishReason: ports.FinishStop},
				},
			)
			svc, store, _ := setup(t, model)
			originID := createConversation(t, svc)
			if tc.withHistory {
				seedHistory(t, store, originID)
			}

			stream, err := svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{
				ConversationID: originID,
				Texts:          []string{"first", "second"},
			})
			require.NoError(t, err)
			events := collect(t, stream)

			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyToolCall,
				app.ReplyConversationCreated,
				app.ReplyToolCall,
				app.ReplyDelta,
				app.ReplyDelta,
				app.ReplyDone,
			}, kinds(events))
			require.Equal(t, 1, store.moveCount())

			started := events[0]
			require.Equal(t, originID, started.ConversationID)
			require.Len(t, started.UserMessageIDs, 2)
			replyID := started.MessageID

			require.Equal(t, originID, events[1].ConversationID)
			require.Equal(t, replyID, events[1].MessageID)
			require.Equal(t, domain.ToolCallRunning, events[1].ToolCall.Status)

			move := events[2]
			destID := move.ConversationID
			require.NoError(t, destID.Validate())
			require.NotEqual(t, originID, destID)
			require.Equal(t, replyID, move.MessageID)
			require.Equal(t, originID, move.OriginConversationID)
			require.Equal(t, !tc.withHistory, move.OriginDeleted)
			require.Equal(t, "New topic", move.Title)
			require.Equal(t, started.UserMessageIDs, move.UserMessageIDs)

			require.Len(t, move.Exchange, 3)
			require.Equal(t, domain.RoleUser, move.Exchange[0].Role())
			require.Equal(t, "first", move.Exchange[0].Text())
			require.Equal(t, started.UserMessageIDs[0], move.Exchange[0].ID())
			require.Equal(t, domain.RoleUser, move.Exchange[1].Role())
			require.Equal(t, "second", move.Exchange[1].Text())
			require.Equal(t, started.UserMessageIDs[1], move.Exchange[1].ID())
			require.Equal(t, domain.RoleAssistant, move.Exchange[2].Role())
			require.Equal(t, replyID, move.Exchange[2].ID())
			require.Empty(t, move.Exchange[2].Text())
			snapshotCalls := move.Exchange[2].ToolCalls()
			require.Len(t, snapshotCalls, 1)
			require.Equal(t, "create_conversation", snapshotCalls[0].Name)
			require.Equal(t, domain.ToolCallCompleted, snapshotCalls[0].Status)
			var toolPayload struct {
				ConversationID string `json:"conversationId"`
				Title          string `json:"title"`
			}
			require.NoError(t, json.Unmarshal([]byte(snapshotCalls[0].Result), &toolPayload))
			require.Equal(t, string(destID), toolPayload.ConversationID)
			require.Equal(t, "New topic", toolPayload.Title)

			require.Equal(t, destID, events[3].ConversationID)
			require.Equal(t, domain.ToolCallCompleted, events[3].ToolCall.Status)
			require.Equal(t, destID, events[4].ConversationID)
			require.Equal(t, destID, events[5].ConversationID)
			done := events[6]
			require.Equal(t, destID, done.ConversationID)
			require.Equal(t, replyID, done.MessageID)
			require.Equal(t, "after move", done.Text)

			dest, err := store.Get(context.Background(), destID)
			require.NoError(t, err)
			require.Equal(t, "New topic", dest.Title())
			destMessages := dest.Messages()
			require.Len(t, destMessages, 3)
			require.Equal(t, move.Exchange[0].ID(), destMessages[0].ID())
			require.Equal(t, "first", destMessages[0].Text())
			require.Equal(t, move.Exchange[1].ID(), destMessages[1].ID())
			require.Equal(t, "second", destMessages[1].Text())
			require.Equal(t, replyID, destMessages[2].ID())
			require.Equal(t, "after move", destMessages[2].Text())
			require.Equal(t, domain.MessageCompleted, destMessages[2].Status())
			destCalls := destMessages[2].ToolCalls()
			require.Len(t, destCalls, 1)
			require.Equal(t, domain.ToolCallCompleted, destCalls[0].Status)
			require.Equal(t, snapshotCalls[0].Result, destCalls[0].Result)

			origin, err := store.Get(context.Background(), originID)
			if tc.withHistory {
				require.NoError(t, err)
				retained := origin.Messages()
				require.Len(t, retained, 2)
				require.Equal(t, "old question", retained[0].Text())
				require.Equal(t, "old answer", retained[1].Text())
			} else {
				require.ErrorIs(t, err, ports.ErrNotFound)
			}

			// The second model request reuses the original request history and
			// tool definitions instead of rebuilding them.
			require.Len(t, *requests, 2)
			first := (*requests)[0]
			second := (*requests)[1]
			require.Equal(t, first.Tools, second.Tools)
			require.Len(t, second.Messages, len(first.Messages)+2)
			require.Equal(t, first.Messages, second.Messages[:len(first.Messages)])
			toolMsg := second.Messages[len(second.Messages)-1]
			require.Equal(t, domain.RoleTool, toolMsg.Role)
			require.Equal(t, "call_1", toolMsg.ToolCallID)
			require.Equal(t, string(snapshotCalls[0].Result), toolMsg.Content)

			// The finished generation is cleaned up under both ownership ids.
			require.ErrorIs(t, svc.CancelGeneration(context.Background(), destID), ports.ErrNotFound)
			require.ErrorIs(t, svc.CancelGeneration(context.Background(), originID), ports.ErrNotFound)
			require.ErrorIs(t, svc.CancelReply(context.Background(), destID, replyID), ports.ErrNotFound)
		})
	}
}

func TestCreateConversationRepeatedCallsReturnFirstDestination(t *testing.T) {
	tests := []struct {
		name   string
		rounds [][]ports.ChatChunk
	}{
		{
			name: "same round",
			rounds: [][]ports.ChatChunk{
				{{
					ToolCalls: []ports.ToolCallDelta{
						{Index: 0, ID: "call_1", Name: "create_conversation", ArgumentsDelta: `{"title":"First"}`},
						{Index: 1, ID: "call_2", Name: "create_conversation", ArgumentsDelta: `{"title":"Second"}`},
					},
					FinishReason: ports.FinishToolCalls,
				}},
				{{TextDelta: "done", FinishReason: ports.FinishStop}},
			},
		},
		{
			name: "later round",
			rounds: [][]ports.ChatChunk{
				{scriptedToolCallChunk("call_1", "create_conversation", `{"title":"First"}`, ports.FinishToolCalls)},
				{scriptedToolCallChunk("call_2", "create_conversation", `{"title":"Second"}`, ports.FinishToolCalls)},
				{{TextDelta: "done", FinishReason: ports.FinishStop}},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, requests := newRequestsRecorder(tc.rounds...)
			svc, store, _ := setupWithOptions(t, model, app.WithClock(steppingClock(time.Millisecond)))
			originID := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: originID,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)

			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted,
				app.ReplyToolCall,
				app.ReplyConversationCreated,
				app.ReplyToolCall,
				app.ReplyToolCall,
				app.ReplyToolCall,
				app.ReplyDelta,
				app.ReplyDone,
			}, kinds(events))
			require.Equal(t, 1, store.moveCount())

			move := events[2]
			destID := move.ConversationID
			require.Equal(t, "First", move.Title)
			require.Equal(t, originID, move.OriginConversationID)
			require.Equal(t, 1, countKinds(events, app.ReplyConversationCreated))

			dest, err := store.Get(context.Background(), destID)
			require.NoError(t, err)
			messages := dest.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, "done", messages[1].Text())
			calls := messages[1].ToolCalls()
			require.Len(t, calls, 2)
			for i, call := range calls {
				require.Equal(t, domain.ToolCallCompleted, call.Status, "call %d", i)
				var payload struct {
					ConversationID string `json:"conversationId"`
					Title          string `json:"title"`
				}
				require.NoError(t, json.Unmarshal([]byte(call.Result), &payload))
				require.Equal(t, string(destID), payload.ConversationID, "call %d", i)
				require.Equal(t, "First", payload.Title, "call %d", i)
			}

			lastRequest := (*requests)[len(*requests)-1]
			toolMsg := lastRequest.Messages[len(lastRequest.Messages)-1]
			require.Equal(t, domain.RoleTool, toolMsg.Role)
			var payload struct {
				ConversationID string `json:"conversationId"`
				Title          string `json:"title"`
			}
			require.NoError(t, json.Unmarshal([]byte(toolMsg.Content), &payload))
			require.Equal(t, string(destID), payload.ConversationID)
			require.Equal(t, "First", payload.Title)

			done := events[len(events)-1]
			require.NotNil(t, done.Stats)
			toolSteps := 0
			for _, step := range done.Stats.Steps {
				if step.Kind == domain.StepTool && step.Tool == "create_conversation" {
					toolSteps++
				}
			}
			require.Equal(t, 2, toolSteps)
		})
	}
}

func countKinds(events []app.ReplyEvent, kind app.ReplyEventKind) int {
	count := 0
	for _, ev := range events {
		if ev.Kind == kind {
			count++
		}
	}
	return count
}

func TestCreateConversationRepeatedCallValidatesBeforeReturningFirstDestination(t *testing.T) {
	overlong := strings.Repeat("a", 201)
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"First"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_2", "create_conversation", fmt.Sprintf(`{"title":%q}`, overlong), ports.FinishToolCalls),
		},
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_3", "create_conversation", `{"title":"Third"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	require.Equal(t, 1, store.moveCount())

	move := events[2]
	destID := move.ConversationID
	require.Equal(t, "First", move.Title)

	failed := events[5]
	require.Equal(t, destID, failed.ConversationID)
	require.Equal(t, domain.ToolCallFailed, failed.ToolCall.Status)
	require.True(t, failed.ToolCall.IsError)
	require.Contains(t, failed.ToolCall.Result, "title longer")

	completed := events[7]
	require.Equal(t, destID, completed.ConversationID)
	require.Equal(t, domain.ToolCallCompleted, completed.ToolCall.Status)
	require.False(t, completed.ToolCall.IsError)

	dest, err := store.Get(context.Background(), destID)
	require.NoError(t, err)
	messages := dest.Messages()
	require.Len(t, messages, 2)
	calls := messages[1].ToolCalls()
	require.Len(t, calls, 3)
	require.Equal(t, domain.ToolCallCompleted, calls[0].Status)
	require.Equal(t, domain.ToolCallFailed, calls[1].Status)
	require.Equal(t, domain.ToolCallCompleted, calls[2].Status)
	require.Equal(t, calls[0].Result, calls[2].Result)

	lastRequest := (*requests)[len(*requests)-1]
	toolMsg := lastRequest.Messages[len(lastRequest.Messages)-1]
	require.Equal(t, domain.RoleTool, toolMsg.Role)
	require.Equal(t, calls[0].Result, toolMsg.Content)
}

func TestCreateConversationRetriesAfterFailedValidation(t *testing.T) {
	overlong := strings.Repeat("a", 201)
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", fmt.Sprintf(`{"title":%q}`, overlong), ports.FinishToolCalls),
		},
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_2", "create_conversation", `{"title":"Recovered"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "moved", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	require.Equal(t, 1, store.moveCount())

	failed := events[2]
	require.Equal(t, originID, failed.ConversationID)
	require.Equal(t, domain.ToolCallFailed, failed.ToolCall.Status)
	require.True(t, failed.ToolCall.IsError)
	require.Contains(t, failed.ToolCall.Result, "title longer")

	move := events[4]
	destID := move.ConversationID
	require.Equal(t, originID, move.OriginConversationID)
	require.Equal(t, "Recovered", move.Title)
	require.True(t, move.OriginDeleted)
	require.Len(t, move.Exchange, 2)
	snapshotCalls := move.Exchange[1].ToolCalls()
	require.Len(t, snapshotCalls, 2)
	require.Equal(t, domain.ToolCallFailed, snapshotCalls[0].Status)
	require.Equal(t, domain.ToolCallCompleted, snapshotCalls[1].Status)

	dest, err := store.Get(context.Background(), destID)
	require.NoError(t, err)
	messages := dest.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, "moved", messages[1].Text())
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	calls := messages[1].ToolCalls()
	require.Len(t, calls, 2)
	require.Equal(t, domain.ToolCallFailed, calls[0].Status)
	require.Equal(t, domain.ToolCallCompleted, calls[1].Status)

	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)

	require.Len(t, *requests, 3)
	secondRound := (*requests)[1].Messages
	require.Contains(t, secondRound[len(secondRound)-1].Content, "title longer")
	thirdRound := (*requests)[2].Messages
	require.Contains(t, thirdRound[len(thirdRound)-1].Content, string(destID))
}

func TestCreateConversationCancellationBeforeCommitRollsBack(t *testing.T) {
	moveStarted := make(chan struct{})
	release := make(chan struct{})
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "unused", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveHook(func(domain.ExchangeMove) error {
		close(moveStarted)
		<-release
		return context.Canceled
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	running, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyToolCall, running.Kind)

	select {
	case <-moveStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("move did not start")
	}
	require.NoError(t, stream.Close())
	close(release)
	rest := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyCancelled}, kinds(rest))
	require.Equal(t, domain.ToolCallCancelled, rest[0].ToolCall.Status)
	require.False(t, rest[0].ToolCall.IsError)
	require.Equal(t, originID, rest[0].ConversationID)
	require.Equal(t, originID, rest[1].ConversationID)
	require.Len(t, *requests, 1)
	require.Equal(t, 0, store.moveCount())

	origin, err := store.Get(context.Background(), originID)
	require.NoError(t, err)
	messages := origin.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
	calls := messages[1].ToolCalls()
	require.Len(t, calls, 1)
	require.Equal(t, domain.ToolCallCancelled, calls[0].Status)
	summaries, err := svc.ListConversations(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
}

func TestCreateConversationConfirmedRollbackReturnsToolError(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "recovered", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveHook(func(domain.ExchangeMove) error {
		return errors.New("conflict")
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Equal(t, 0, store.moveCount())
	for _, ev := range events {
		require.Equal(t, originID, ev.ConversationID)
	}
	failed := events[2]
	require.Equal(t, domain.ToolCallFailed, failed.ToolCall.Status)
	require.Contains(t, failed.ToolCall.Result, "conflict")
	require.Equal(t, "recovered", events[len(events)-1].Text)

	origin, err := store.Get(context.Background(), originID)
	require.NoError(t, err)
	messages := origin.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, "recovered", messages[1].Text())
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	require.Equal(t, domain.ToolCallFailed, messages[1].ToolCalls()[0].Status)

	require.Len(t, *requests, 2)
	secondRound := (*requests)[1].Messages
	require.Contains(t, secondRound[len(secondRound)-1].Content, "conflict")
}

func TestCreateConversationCommitErrorReconcilesCommitted(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "after", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveApplyThenErr(errors.New("commit acknowledgement lost"))

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	require.Equal(t, 1, store.moveCount())
	move := events[2]
	destID := move.ConversationID
	require.Equal(t, originID, move.OriginConversationID)
	require.True(t, move.OriginDeleted)
	require.Equal(t, "after", events[len(events)-1].Text)
	require.Equal(t, destID, events[len(events)-1].ConversationID)

	dest, err := store.Get(context.Background(), destID)
	require.NoError(t, err)
	require.Equal(t, "after", dest.Messages()[1].Text())
	require.Equal(t, domain.MessageCompleted, dest.Messages()[1].Status())
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)
	require.Len(t, *requests, 2)
}

func TestCreateConversationUnreconciledCommitDoesNotSaveOrigin(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "never", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveHook(func(domain.ExchangeMove) error {
		store.setGetAnyErr(errors.New("database unavailable"))
		return errors.New("commit failed")
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyFailed,
	}, kinds(events))
	require.Equal(t, originID, events[3].ConversationID)
	require.Equal(t, events[0].MessageID, events[3].MessageID)
	require.ErrorContains(t, events[3].Err, "exchange move outcome unknown")
	require.Equal(t, domain.ToolCallFailed, events[2].ToolCall.Status)
	require.Len(t, *requests, 1)
	require.Equal(t, 0, store.moveCount())

	store.setGetAnyErr(nil)
	stored, err := store.Get(context.Background(), originID)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageStreaming, messages[1].Status())
	require.Equal(t, domain.ToolCallRunning, messages[1].ToolCalls()[0].Status)
	// create + send + running tool card only; the failed terminal was not saved.
	require.Equal(t, 3, store.saveCount())
	summaries, err := store.List(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
}

func TestCreateConversationUnreconciledCommitCancellationWins(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, originID domain.ConversationID, replyID domain.MessageID) error
	}{
		{
			name: "cancel reply by origin id",
			cancel: func(svc *app.Service, originID domain.ConversationID, replyID domain.MessageID) error {
				return svc.CancelReply(context.Background(), originID, replyID)
			},
		},
		{
			name: "cancel generation by origin id",
			cancel: func(svc *app.Service, originID domain.ConversationID, _ domain.MessageID) error {
				return svc.CancelGeneration(context.Background(), originID)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "never", FinishReason: ports.FinishStop}},
			)
			svc, store, _ := setup(t, model)
			originID := createConversation(t, svc)
			store.setMoveHook(func(domain.ExchangeMove) error {
				store.setGetAnyErr(errors.New("database unavailable"))
				return errors.New("commit failed")
			})

			claimReached := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() {
				releaseOnce.Do(func() { close(release) })
			}
			t.Cleanup(unblock)
			var (
				replyID   domain.MessageID
				cancelErr error
			)
			app.SetBeforeTerminalClaimHookForTest(svc, func() {
				close(claimReached)
				<-release
				cancelErr = tc.cancel(svc, originID, replyID)
			})

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: originID,
				Text:           "hi",
			})
			require.NoError(t, err)
			started, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyStarted, started.Kind)
			running, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyToolCall, running.Kind)
			replyID = started.MessageID
			select {
			case <-claimReached:
			case <-time.After(2 * time.Second):
				t.Fatal("generation did not reach the terminal claim")
			}
			unblock()

			events := collect(t, stream)
			require.NoError(t, cancelErr)
			require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyCancelled}, kinds(events))
			final := events[0]
			require.Equal(t, originID, final.ConversationID)
			require.Equal(t, domain.ToolCallCancelled, final.ToolCall.Status)
			require.False(t, final.ToolCall.IsError)
			terminal := events[1]
			require.Equal(t, originID, terminal.ConversationID)
			require.Equal(t, started.MessageID, terminal.MessageID)
			require.NoError(t, terminal.Err)
			require.Len(t, *requests, 1)
			require.Equal(t, 0, store.moveCount())

			store.setGetAnyErr(nil)
			stored, err := store.Get(context.Background(), originID)
			require.NoError(t, err)
			messages := stored.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, domain.MessageStreaming, messages[1].Status())
			require.Equal(t, domain.ToolCallRunning, messages[1].ToolCalls()[0].Status)
			require.Equal(t, 3, store.saveCount())
			summaries, err := store.List(context.Background())
			require.NoError(t, err)
			require.Len(t, summaries, 1)
		})
	}
}

func TestCreateConversationCancellationAfterCommitSettlesInDestination(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(
			t *testing.T,
			svc *app.Service,
			originID, destID domain.ConversationID,
			replyID domain.MessageID,
			stream app.ReplyStream,
		)
	}{
		{
			name: "stream close",
			cancel: func(
				t *testing.T,
				_ *app.Service,
				_, _ domain.ConversationID,
				_ domain.MessageID,
				stream app.ReplyStream,
			) {
				require.NoError(t, stream.Close())
			},
		},
		{
			name: "cancel reply by origin id",
			cancel: func(
				t *testing.T,
				svc *app.Service,
				originID, _ domain.ConversationID,
				replyID domain.MessageID,
				_ app.ReplyStream,
			) {
				require.NoError(t, svc.CancelReply(context.Background(), originID, replyID))
			},
		},
		{
			name: "cancel reply by destination id",
			cancel: func(
				t *testing.T,
				svc *app.Service,
				_, destID domain.ConversationID,
				replyID domain.MessageID,
				_ app.ReplyStream,
			) {
				require.NoError(t, svc.CancelReply(context.Background(), destID, replyID))
			},
		},
		{
			name: "cancel generation by destination id",
			cancel: func(
				t *testing.T,
				svc *app.Service,
				_, destID domain.ConversationID,
				_ domain.MessageID,
				_ app.ReplyStream,
			) {
				require.NoError(t, svc.CancelGeneration(context.Background(), destID))
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			models := 0
			model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				models++
				if models == 1 {
					return &scriptedStream{chunks: []ports.ChatChunk{
						scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
					}}, nil
				}
				return &blockingAfterChunkStream{
					chunk:   ports.ChatChunk{TextDelta: "partial"},
					release: make(chan struct{}),
				}, nil
			}}
			svc, store, _ := setup(t, model)
			originID := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: originID,
				Text:           "hi",
			})
			require.NoError(t, err)
			started, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyStarted, started.Kind)
			running, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyToolCall, running.Kind)
			move, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyConversationCreated, move.Kind)
			completed, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyToolCall, completed.Kind)
			require.Equal(t, domain.ToolCallCompleted, completed.ToolCall.Status)

			replyID := started.MessageID
			destID := move.ConversationID
			require.Equal(t, originID, started.ConversationID)
			require.Equal(t, originID, running.ConversationID)
			require.Equal(t, destID, move.ConversationID)
			require.Equal(t, originID, move.OriginConversationID)
			require.Equal(t, replyID, move.MessageID)
			require.True(t, move.OriginDeleted)
			require.Equal(t, destID, completed.ConversationID)

			// The origin no longer owns the moved generation.
			require.ErrorIs(t, svc.CancelGeneration(context.Background(), originID), ports.ErrNotFound)

			tc.cancel(t, svc, originID, destID, replyID, stream)
			rest := collect(t, stream)
			require.NotEmpty(t, rest)
			terminal := rest[len(rest)-1]
			require.Equal(t, app.ReplyCancelled, terminal.Kind)
			require.Equal(t, destID, terminal.ConversationID)
			require.Equal(t, replyID, terminal.MessageID)
			for _, ev := range rest {
				require.Equal(t, destID, ev.ConversationID, "event %s", ev.Kind)
			}

			dest, err := store.Get(context.Background(), destID)
			require.NoError(t, err)
			messages := dest.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, domain.MessageCancelled, messages[1].Status())
			require.Equal(t, replyID, messages[1].ID())
			calls := messages[1].ToolCalls()
			require.Len(t, calls, 1)
			require.Equal(t, domain.ToolCallCompleted, calls[0].Status)
			_, err = store.Get(context.Background(), originID)
			require.ErrorIs(t, err, ports.ErrNotFound)

			require.ErrorIs(t, svc.CancelGeneration(context.Background(), destID), ports.ErrNotFound)
			require.ErrorIs(t, svc.CancelReply(context.Background(), destID, replyID), ports.ErrNotFound)
			require.ErrorIs(t, svc.CancelReply(context.Background(), originID, replyID), ports.ErrNotFound)
		})
	}
}

func TestDeleteOriginBeforeCommitRollsBackAndDeletes(t *testing.T) {
	moveStarted := make(chan struct{})
	release := make(chan struct{})
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "unused", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveHook(func(domain.ExchangeMove) error {
		close(moveStarted)
		<-release
		return errors.New("rollback")
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	_, err = stream.Recv()
	require.NoError(t, err)
	_, err = stream.Recv()
	require.NoError(t, err)
	select {
	case <-moveStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("move did not start")
	}

	deleteDone := make(chan error, 1)
	go func() {
		deleteDone <- svc.DeleteConversation(context.Background(), originID)
	}()
	select {
	case err := <-deleteDone:
		t.Fatalf("delete returned before the transfer boundary resolved: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(release)
	rest := collect(t, stream)
	select {
	case deleteErr := <-deleteDone:
		require.NoError(t, deleteErr)
	case <-time.After(2 * time.Second):
		t.Fatal("delete did not complete")
	}

	require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyCancelled}, kinds(rest))
	require.Equal(t, originID, rest[1].ConversationID)
	require.Equal(t, 0, store.moveCount())
	require.Len(t, *requests, 1)
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)
	summaries, err := svc.ListConversations(context.Background())
	require.NoError(t, err)
	require.Empty(t, summaries)
}

func TestDeleteOriginObservingCommittedMoveDoesNotCancelDestination(t *testing.T) {
	moveStarted := make(chan struct{})
	release := make(chan struct{})
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveHook(func(domain.ExchangeMove) error {
		close(moveStarted)
		<-release
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	_, err = stream.Recv()
	require.NoError(t, err)
	select {
	case <-moveStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("move did not start")
	}

	deleteDone := make(chan error, 1)
	go func() {
		deleteDone <- svc.DeleteConversation(context.Background(), originID)
	}()
	select {
	case err := <-deleteDone:
		t.Fatalf("delete returned while the transfer was blocked: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	rest := collect(t, stream)

	select {
	case deleteErr := <-deleteDone:
		require.NoError(t, deleteErr)
	case <-time.After(2 * time.Second):
		t.Fatal("delete did not complete")
	}

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(rest))
	move := rest[0]
	destID := move.ConversationID
	require.Equal(t, originID, move.OriginConversationID)
	require.True(t, move.OriginDeleted)
	done := rest[3]
	require.Equal(t, destID, done.ConversationID)
	require.Equal(t, "done", done.Text)

	dest, err := store.Get(context.Background(), destID)
	require.NoError(t, err)
	messages := dest.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	require.Equal(t, "done", messages[1].Text())
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)
}

func TestCancelOriginBeforeCommitRollsBackSettlesCancelled(t *testing.T) {
	tests := []struct {
		name              string
		blocksOnMoveBound bool
		cancel            func(
			t *testing.T,
			svc *app.Service,
			originID domain.ConversationID,
			replyID domain.MessageID,
			stream app.ReplyStream,
		) <-chan error
	}{
		{
			name: "cancel reply by origin id",
			cancel: func(
				t *testing.T,
				svc *app.Service,
				originID domain.ConversationID,
				replyID domain.MessageID,
				_ app.ReplyStream,
			) <-chan error {
				done := make(chan error, 1)
				done <- svc.CancelReply(context.Background(), originID, replyID)
				return done
			},
		},
		{
			name:              "cancel generation by origin id",
			blocksOnMoveBound: true,
			cancel: func(
				t *testing.T,
				svc *app.Service,
				originID domain.ConversationID,
				_ domain.MessageID,
				_ app.ReplyStream,
			) <-chan error {
				done := make(chan error, 1)
				go func() {
					done <- svc.CancelGeneration(context.Background(), originID)
				}()
				return done
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			moveStarted := make(chan struct{})
			release := make(chan struct{})
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "unused", FinishReason: ports.FinishStop}},
			)
			svc, store, _ := setup(t, model)
			originID := createConversation(t, svc)
			store.setMoveHook(func(domain.ExchangeMove) error {
				close(moveStarted)
				<-release
				return errors.New("rollback")
			})
			saveReached := make(chan struct{})
			continueSave := make(chan struct{})
			var reached sync.Once
			store.setSaveHook(func(c *domain.Conversation) error {
				if hasAssistantStatus(c, domain.MessageCancelled) {
					reached.Do(func() { close(saveReached) })
					<-continueSave
				}
				return nil
			})

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: originID,
				Text:           "hi",
			})
			require.NoError(t, err)
			started, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyStarted, started.Kind)
			running, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyToolCall, running.Kind)
			select {
			case <-moveStarted:
			case <-time.After(2 * time.Second):
				t.Fatal("move did not start")
			}

			cancelDone := tc.cancel(t, svc, originID, started.MessageID, stream)
			if tc.blocksOnMoveBound {
				select {
				case err := <-cancelDone:
					t.Fatalf("cancel returned before the transfer boundary resolved: %v", err)
				case <-time.After(20 * time.Millisecond):
				}
			}
			close(release)
			select {
			case <-saveReached:
			case <-time.After(2 * time.Second):
				t.Fatal("cancelled reply was not saved")
			}
			require.NoError(t, <-cancelDone)
			close(continueSave)
			rest := collect(t, stream)

			require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyCancelled}, kinds(rest))
			require.Equal(t, originID, rest[1].ConversationID)
			require.Equal(t, 0, store.moveCount())
			require.Len(t, *requests, 1)
			origin, err := store.Get(context.Background(), originID)
			require.NoError(t, err)
			messages := origin.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, domain.MessageCancelled, messages[1].Status())
		})
	}
}

func TestCancelOriginDuringInFlightCommit(t *testing.T) {
	t.Run("cancel reply by origin id settles cancelled in destination", func(t *testing.T) {
		moveStarted := make(chan struct{})
		release := make(chan struct{})
		model, _ := newRequestsRecorder(
			[]ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			},
			[]ports.ChatChunk{{TextDelta: "unused", FinishReason: ports.FinishStop}},
		)
		svc, store, _ := setup(t, model)
		originID := createConversation(t, svc)
		store.setMoveHook(func(domain.ExchangeMove) error {
			close(moveStarted)
			<-release
			return nil
		})

		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: originID,
			Text:           "hi",
		})
		require.NoError(t, err)
		started, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyStarted, started.Kind)
		running, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyToolCall, running.Kind)
		select {
		case <-moveStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("move did not start")
		}

		require.NoError(t, svc.CancelReply(context.Background(), originID, started.MessageID))
		close(release)
		rest := collect(t, stream)

		require.Equal(t, []app.ReplyEventKind{
			app.ReplyConversationCreated,
			app.ReplyToolCall,
			app.ReplyCancelled,
		}, kinds(rest))
		move := rest[0]
		destID := move.ConversationID
		require.Equal(t, originID, move.OriginConversationID)
		require.Equal(t, destID, rest[1].ConversationID)
		require.Equal(t, destID, rest[2].ConversationID)
		dest, err := store.Get(context.Background(), destID)
		require.NoError(t, err)
		messages := dest.Messages()
		require.Len(t, messages, 2)
		require.Equal(t, domain.MessageCancelled, messages[1].Status())
		require.Equal(t, domain.ToolCallCompleted, messages[1].ToolCalls()[0].Status)
		_, err = store.Get(context.Background(), originID)
		require.ErrorIs(t, err, ports.ErrNotFound)
	})

	t.Run("cancel generation by origin id does not cancel destination", func(t *testing.T) {
		moveStarted := make(chan struct{})
		release := make(chan struct{})
		model, _ := newRequestsRecorder(
			[]ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			},
			[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
		)
		svc, store, _ := setup(t, model)
		originID := createConversation(t, svc)
		store.setMoveHook(func(domain.ExchangeMove) error {
			close(moveStarted)
			<-release
			return nil
		})

		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: originID,
			Text:           "hi",
		})
		require.NoError(t, err)
		started, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyStarted, started.Kind)
		running, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyToolCall, running.Kind)
		select {
		case <-moveStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("move did not start")
		}

		cancelDone := make(chan error, 1)
		go func() {
			cancelDone <- svc.CancelGeneration(context.Background(), originID)
		}()
		select {
		case err := <-cancelDone:
			t.Fatalf("cancel returned before the transfer boundary resolved: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
		close(release)
		rest := collect(t, stream)

		require.ErrorIs(t, <-cancelDone, ports.ErrNotFound)
		require.Equal(t, []app.ReplyEventKind{
			app.ReplyConversationCreated,
			app.ReplyToolCall,
			app.ReplyDelta,
			app.ReplyDone,
		}, kinds(rest))
		move := rest[0]
		destID := move.ConversationID
		done := rest[3]
		require.Equal(t, destID, done.ConversationID)
		require.Equal(t, "done", done.Text)
		dest, err := store.Get(context.Background(), destID)
		require.NoError(t, err)
		messages := dest.Messages()
		require.Len(t, messages, 2)
		require.Equal(t, domain.MessageCompleted, messages[1].Status())
		_, err = store.Get(context.Background(), originID)
		require.ErrorIs(t, err, ports.ErrNotFound)
	})
}

func TestDeleteDestinationCancelsMovedGeneration(t *testing.T) {
	models := 0
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		models++
		if models == 1 {
			return &scriptedStream{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			}}, nil
		}
		return &blockingAfterChunkStream{
			chunk:   ports.ChatChunk{TextDelta: "partial"},
			release: make(chan struct{}),
		}, nil
	}}
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	_, err = stream.Recv()
	require.NoError(t, err)
	move, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyConversationCreated, move.Kind)
	_, err = stream.Recv()
	require.NoError(t, err)
	destID := move.ConversationID

	require.NoError(t, svc.DeleteConversation(context.Background(), destID))
	rest := collect(t, stream)
	require.NotEmpty(t, rest)
	terminal := rest[len(rest)-1]
	require.Equal(t, app.ReplyCancelled, terminal.Kind)
	require.Equal(t, destID, terminal.ConversationID)

	_, err = store.Get(context.Background(), destID)
	require.ErrorIs(t, err, ports.ErrNotFound)
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)
}

func TestDeleteSurvivingOriginAfterMoveKeepsDestination(t *testing.T) {
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	seedHistory(t, store, originID)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)
	move := findEvent(t, events, app.ReplyConversationCreated)
	require.False(t, move.OriginDeleted)

	require.NoError(t, svc.DeleteConversation(context.Background(), originID))
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)
	dest, err := store.Get(context.Background(), move.ConversationID)
	require.NoError(t, err)
	require.Len(t, dest.Messages(), 2)
	require.Equal(t, "done", dest.Messages()[1].Text())
}

func TestShutdownAfterMoveSettlesInDestination(t *testing.T) {
	models := 0
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		models++
		if models == 1 {
			return &scriptedStream{chunks: []ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			}}, nil
		}
		return &blockingAfterChunkStream{
			chunk:   ports.ChatChunk{TextDelta: "partial"},
			release: make(chan struct{}),
		}, nil
	}}
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	replyID := started.MessageID
	_, err = stream.Recv()
	require.NoError(t, err)
	move, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyConversationCreated, move.Kind)
	_, err = stream.Recv()
	require.NoError(t, err)
	destID := move.ConversationID

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, svc.Shutdown(ctx))

	rest := collect(t, stream)
	terminal := rest[len(rest)-1]
	require.Equal(t, app.ReplyCancelled, terminal.Kind)
	require.Equal(t, destID, terminal.ConversationID)

	dest, err := store.Get(context.Background(), destID)
	require.NoError(t, err)
	messages := dest.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
	require.Equal(t, replyID, messages[1].ID())
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)
	require.ErrorIs(t, svc.CancelReply(context.Background(), destID, replyID), app.ErrStopped)
}

func TestMovedGenerationTerminalSaveFailureReconcilesDestination(t *testing.T) {
	t.Run("completed reply save failure", func(t *testing.T) {
		saveErr := errors.New("transient terminal save failure")
		recorder := &recordingUsageRecorder{}
		model, _ := newRequestsRecorder(
			[]ports.ChatChunk{
				scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
			},
			[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
		)
		svc, store, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
		originID := createConversation(t, svc)
		var failed sync.Once
		store.setSaveHook(func(c *domain.Conversation) error {
			if !hasAssistantStatus(c, domain.MessageCompleted) {
				return nil
			}
			var hookErr error
			failed.Do(func() { hookErr = saveErr })
			return hookErr
		})

		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: originID,
			Text:           "hi",
		})
		require.NoError(t, err)
		events := collect(t, stream)

		require.Equal(t, []app.ReplyEventKind{
			app.ReplyStarted,
			app.ReplyToolCall,
			app.ReplyConversationCreated,
			app.ReplyToolCall,
			app.ReplyDelta,
			app.ReplyFailed,
		}, kinds(events))
		move := events[2]
		destID := move.ConversationID
		terminal := events[len(events)-1]
		require.Equal(t, destID, terminal.ConversationID)
		require.ErrorIs(t, terminal.Err, saveErr)

		dest, err := store.Get(context.Background(), destID)
		require.NoError(t, err)
		messages := dest.Messages()
		require.Len(t, messages, 2)
		require.Equal(t, domain.MessageFailed, messages[1].Status())
		require.Equal(t, "done", messages[1].Text())
		require.Equal(t, domain.ToolCallCompleted, messages[1].ToolCalls()[0].Status)
		_, err = store.Get(context.Background(), originID)
		require.ErrorIs(t, err, ports.ErrNotFound)
		calls := recorder.snapshot()
		require.Len(t, calls, 1)
		require.Equal(t, destID, calls[0].conversationID)
	})

	t.Run("cancelled reply save failure", func(t *testing.T) {
		saveErr := errors.New("transient terminal save failure")
		recorder := &recordingUsageRecorder{}
		models := 0
		model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
			models++
			if models == 1 {
				return &scriptedStream{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls),
				}}, nil
			}
			return &blockingAfterChunkStream{
				chunk:   ports.ChatChunk{TextDelta: "partial"},
				release: make(chan struct{}),
			}, nil
		}}
		svc, store, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
		originID := createConversation(t, svc)
		var failed sync.Once
		store.setSaveHook(func(c *domain.Conversation) error {
			if !hasAssistantStatus(c, domain.MessageCancelled) {
				return nil
			}
			var hookErr error
			failed.Do(func() { hookErr = saveErr })
			return hookErr
		})

		stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
			ConversationID: originID,
			Text:           "hi",
		})
		require.NoError(t, err)
		started, err := stream.Recv()
		require.NoError(t, err)
		_, err = stream.Recv()
		require.NoError(t, err)
		move, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, app.ReplyConversationCreated, move.Kind)
		_, err = stream.Recv()
		require.NoError(t, err)
		destID := move.ConversationID
		require.NoError(t, svc.CancelReply(context.Background(), destID, started.MessageID))

		rest := collect(t, stream)
		terminal := rest[len(rest)-1]
		require.Equal(t, app.ReplyCancelled, terminal.Kind)
		require.Equal(t, destID, terminal.ConversationID)

		dest, err := store.Get(context.Background(), destID)
		require.NoError(t, err)
		messages := dest.Messages()
		require.Len(t, messages, 2)
		require.Equal(t, domain.MessageCancelled, messages[1].Status())
		_, err = store.Get(context.Background(), originID)
		require.ErrorIs(t, err, ports.ErrNotFound)
		calls := recorder.snapshot()
		require.Len(t, calls, 1)
		require.Equal(t, destID, calls[0].conversationID)
	})
}

func TestMovedGenerationStatsAndUsageAttributedToDestination(t *testing.T) {
	recorder := &recordingUsageRecorder{}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Stats"}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setupWithOptions(
		t,
		model,
		app.WithUsageRecorder(recorder),
		app.WithClock(steppingClock(time.Millisecond)),
	)
	originID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	move := findEvent(t, events, app.ReplyConversationCreated)
	destID := move.ConversationID
	done := events[len(events)-1]
	require.Equal(t, app.ReplyDone, done.Kind)
	require.Equal(t, destID, done.ConversationID)
	require.NotNil(t, done.Stats)

	var stepKinds []domain.ReplyStepKind
	var toolNames []string
	for _, step := range done.Stats.Steps {
		stepKinds = append(stepKinds, step.Kind)
		if step.Kind == domain.StepTool {
			toolNames = append(toolNames, step.Tool)
		}
	}
	require.Equal(t, []domain.ReplyStepKind{
		domain.StepModel,
		domain.StepTool,
		domain.StepModel,
	}, stepKinds)
	require.Equal(t, []string{"create_conversation"}, toolNames)

	dest, err := store.Get(context.Background(), destID)
	require.NoError(t, err)
	messages := dest.Messages()
	require.Len(t, messages, 2)
	require.NotNil(t, messages[1].Stats())
	require.Equal(t, done.Stats, messages[1].Stats())
	_, err = store.Get(context.Background(), originID)
	require.ErrorIs(t, err, ports.ErrNotFound)

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Equal(t, destID, calls[0].conversationID)
	require.Equal(t, done.MessageID, calls[0].messageID)
	require.Len(t, calls[0].entries, 3)
	require.Equal(t, []domain.UsageKind{
		domain.UsageKindLLM,
		domain.UsageKindTool,
		domain.UsageKindLLM,
	}, []domain.UsageKind{
		calls[0].entries[0].Kind,
		calls[0].entries[1].Kind,
		calls[0].entries[2].Kind,
	})
}

func TestCustomToolConversationCreatedEventDoesNotMoveExchange(t *testing.T) {
	forgedReplyID, err := domain.NewMessageID()
	require.NoError(t, err)
	forgedUserID, err := domain.NewMessageID()
	require.NoError(t, err)
	forgedSnapshot, err := domain.RestoreMessage(
		forgedReplyID,
		domain.RoleAssistant,
		"forged",
		domain.MessageStreaming,
		fixedTestTime(),
		fixedTestTime(),
		domain.RestoredArtifacts{},
		nil,
	)
	require.NoError(t, err)
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(context.Context, ports.ToolCall) (testToolResult, error) {
			return testToolResult{
				Content: `{"ok":true}`,
				Events: []app.ReplyEvent{{
					Kind:                 app.ReplyConversationCreated,
					ConversationID:       "conv_fake",
					Title:                "Fake",
					MessageID:            forgedReplyID,
					UserMessageIDs:       []domain.MessageID{forgedUserID},
					OriginConversationID: "conv_origin_fake",
					OriginDeleted:        true,
					Exchange:             []domain.Message{forgedSnapshot},
				}},
			}, nil
		},
	}
	model, _ := newRequestsRecorder(
		[]ports.ChatChunk{
			scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
		},
		[]ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	originID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	require.Equal(t, 0, store.moveCount())
	forged := events[2]
	require.Equal(t, app.ReplyConversationCreated, forged.Kind)
	require.Equal(t, domain.ConversationID("conv_fake"), forged.ConversationID)
	require.Equal(t, "Fake", forged.Title)
	require.Empty(t, forged.OriginConversationID)
	require.Empty(t, forged.MessageID)
	require.Empty(t, forged.UserMessageIDs)
	require.False(t, forged.OriginDeleted)
	require.Nil(t, forged.Exchange)

	done := events[len(events)-1]
	require.Equal(t, originID, done.ConversationID)
	require.Equal(t, "done", done.Text)
	origin, err := store.Get(context.Background(), originID)
	require.NoError(t, err)
	messages := origin.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	summaries, err := svc.ListConversations(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
}

func TestMoveEventIsCriticalUnderCancellationBackpressure(t *testing.T) {
	moveStarted := make(chan struct{})
	release := make(chan struct{})
	reasoning := make([]ports.ChatChunk, 0, 6)
	for range 6 {
		reasoning = append(reasoning, ports.ChatChunk{ReasoningDelta: "r"})
	}
	reasoning = append(reasoning, scriptedToolCallChunk("call_1", "create_conversation", `{"title":"Topic"}`, ports.FinishToolCalls))
	model, _ := newRequestsRecorder(
		reasoning,
		[]ports.ChatChunk{{TextDelta: "never", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setup(t, model)
	originID := createConversation(t, svc)
	store.setMoveHook(func(domain.ExchangeMove) error {
		close(moveStarted)
		<-release
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: originID,
		Text:           "hi",
	})
	require.NoError(t, err)
	select {
	case <-moveStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("move did not start")
	}
	// The stream queue holds started, six reasoning events and the running tool
	// card; cancellation now makes the move event survive only if critical.
	require.NoError(t, stream.Close())
	close(release)
	events := collect(t, stream)

	require.Len(t, events, 11)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyConversationCreated,
		app.ReplyToolCall,
		app.ReplyCancelled,
	}, kinds(events[8:]))
	move := events[8]
	require.Equal(t, originID, move.OriginConversationID)
	require.Equal(t, move.ConversationID, events[10].ConversationID)
	require.Equal(t, move.ConversationID, events[9].ConversationID)
	for _, ev := range events[:8] {
		require.Equal(t, originID, ev.ConversationID)
	}

	dest, err := store.Get(context.Background(), move.ConversationID)
	require.NoError(t, err)
	messages := dest.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
}
