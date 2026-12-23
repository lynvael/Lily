package app_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

func setup(t *testing.T, model ports.ChatModel) (*app.Service, *fakeStore, *fakeChatFactory) {
	t.Helper()
	store := newFakeStore()
	factory := &fakeChatFactory{model: model}
	profiles := staticProfileProvider{profile: testProfile()}
	svc := app.NewService(store, factory, profiles, app.WithClock(func() time.Time {
		return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	}))
	return svc, store, factory
}

func createConversation(t *testing.T, svc *app.Service) domain.ConversationID {
	t.Helper()
	conv, err := svc.CreateConversation(context.Background(), "Chat")
	require.NoError(t, err)
	return conv.ID()
}

func collect(t *testing.T, stream app.ReplyStream) []app.ReplyEvent {
	t.Helper()
	var events []app.ReplyEvent
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return events
		}
		require.NoError(t, err)
		events = append(events, ev)
	}
}

func TestSendMessageHappyPath(t *testing.T) {
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "Hello"},
			{TextDelta: " world"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, store, factory := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyDelta, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Equal(t, "Hello world", events[3].Text)
	require.Equal(t, engines.ProfileID("openai-main"), factory.lastID)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	require.Equal(t, "Hello world", messages[1].Text())
	require.Equal(t, 1, model.closeCount())

	// Store received the same aggregate state.
	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Len(t, stored.Messages(), 2)
}

func TestSendMessageRequestHistory(t *testing.T) {
	var gotRequest ports.ChatRequest
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		gotRequest = req
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok"}}}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "first"})
	require.NoError(t, err)
	collect(t, stream)

	stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "second"})
	require.NoError(t, err)
	collect(t, stream)

	require.Equal(t, "You are Lily.", gotRequest.SystemPrompt)
	require.Equal(t, []ports.ChatMessage{
		{Role: domain.RoleUser, Content: "first"},
		{Role: domain.RoleAssistant, Content: "ok"},
		{Role: domain.RoleUser, Content: "second"},
	}, gotRequest.Messages)
}

func TestSendMessageErrors(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		profile  domain.ModelProfile
		buildErr error
		wantErr  error
	}{
		{name: "empty text", text: "   ", profile: testProfile(), wantErr: domain.ErrEmptyMessage},
		{name: "no profile configured", text: "hi", profile: domain.ModelProfile{}, wantErr: nil},
		{
			name:     "build failure",
			text:     "hi",
			profile:  testProfile(),
			buildErr: errors.New("bad config"),
			wantErr:  nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			factory := &fakeChatFactory{buildErr: tc.buildErr}
			svc := app.NewService(
				newFakeStore(),
				factory,
				staticProfileProvider{profile: tc.profile},
			)
			id := createConversation(t, svc)
			_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: tc.text})
			if tc.name == "no profile configured" {
				require.Error(t, err)
				require.Contains(t, err.Error(), "no model profile configured")
				return
			}
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}

func TestSendMessageStreamFailure(t *testing.T) {
	boom := errors.New("provider exploded")
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{err: boom}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[1].Err, boom)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageFailed, conv.Messages()[1].Status())
	require.Equal(t, 1, model.closeCount())
}

func TestSendMessageStreamOpenFailure(t *testing.T) {
	boom := errors.New("dial failed")
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return nil, boom
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[1].Err, boom)
}

func TestCancelGenerationViaClose(t *testing.T) {
	release := make(chan struct{})
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx, release: release}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)

	// Wait for the started event, then cancel through the stream.
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	require.NoError(t, stream.Close())

	ev, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyCancelled, ev.Kind)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageCancelled, conv.Messages()[1].Status())
	require.Equal(t, 1, model.closeCount())
	close(release)
}

func TestCancelGenerationViaService(t *testing.T) {
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	require.NoError(t, svc.CancelGeneration(context.Background(), id))

	ev, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyCancelled, ev.Kind)

	err = svc.CancelGeneration(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)
}

func TestCancelGenerationUnknownConversation(t *testing.T) {
	svc, _, _ := setup(t, &fakeChatModel{})
	id := createConversation(t, svc)
	err := svc.CancelGeneration(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)
}

func TestConcurrentSendsAreSerialized(t *testing.T) {
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok"}}}, nil
	}}
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	var wg sync.WaitGroup
	for i := range 5 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "msg",
			})
			require.NoError(t, err)
			collect(t, stream)
			_ = i
		}(i)
	}
	wg.Wait()

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	// 5 user messages + 5 completed replies.
	require.Len(t, conv.Messages(), 10)
}

func TestDeleteConversation(t *testing.T) {
	svc, store, _ := setup(t, &fakeChatModel{})
	id := createConversation(t, svc)

	require.NoError(t, svc.DeleteConversation(context.Background(), id))

	_, err := svc.GetConversation(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)
	_, err = store.Get(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)

	err = svc.DeleteConversation(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)
}

func TestListConversations(t *testing.T) {
	svc, _, _ := setup(t, &fakeChatModel{})
	createConversation(t, svc)
	createConversation(t, svc)

	summaries, err := svc.ListConversations(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 2)
}

func TestExternalTurn(t *testing.T) {
	t.Run("delta and complete", func(t *testing.T) {
		svc, _, _ := setup(t, &fakeChatModel{})
		id := createConversation(t, svc)

		turn, err := svc.BeginExternalTurn(context.Background(), app.BeginExternalTurnCommand{
			ConversationID: id,
			UserText:       "external question",
		})
		require.NoError(t, err)

		require.NoError(t, turn.AppendDelta("part1"))
		require.NoError(t, turn.AppendDelta("part2"))
		require.NoError(t, turn.Complete(""))

		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		messages := conv.Messages()
		require.Len(t, messages, 2)
		require.Equal(t, domain.MessageCompleted, messages[1].Status())
		require.Equal(t, "part1part2", messages[1].Text())

		require.Error(t, turn.AppendDelta("late"))
	})

	t.Run("complete with text only", func(t *testing.T) {
		svc, _, _ := setup(t, &fakeChatModel{})
		id := createConversation(t, svc)

		turn, err := svc.BeginExternalTurn(context.Background(), app.BeginExternalTurnCommand{
			ConversationID: id,
			UserText:       "q",
		})
		require.NoError(t, err)
		require.NoError(t, turn.Complete("final text"))

		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		require.Equal(t, "final text", conv.Messages()[1].Text())
	})

	t.Run("fail and cancel", func(t *testing.T) {
		svc, _, _ := setup(t, &fakeChatModel{})
		id := createConversation(t, svc)

		turn, err := svc.BeginExternalTurn(context.Background(), app.BeginExternalTurnCommand{
			ConversationID: id,
			UserText:       "q",
		})
		require.NoError(t, err)
		require.NoError(t, turn.Fail("upstream died"))

		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		require.Equal(t, domain.MessageFailed, conv.Messages()[1].Status())

		turn2, err := svc.BeginExternalTurn(context.Background(), app.BeginExternalTurnCommand{
			ConversationID: id,
			UserText:       "q2",
		})
		require.NoError(t, err)
		require.NoError(t, turn2.Cancel())

		conv, err = svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		require.Equal(t, domain.MessageCancelled, conv.Messages()[3].Status())
	})

	t.Run("generation in progress blocks second turn", func(t *testing.T) {
		svc, _, _ := setup(t, &fakeChatModel{})
		id := createConversation(t, svc)

		_, err := svc.BeginExternalTurn(context.Background(), app.BeginExternalTurnCommand{
			ConversationID: id,
			UserText:       "q",
		})
		require.NoError(t, err)

		_, err = svc.BeginExternalTurn(context.Background(), app.BeginExternalTurnCommand{
			ConversationID: id,
			UserText:       "q2",
		})
		require.Error(t, err)
	})
}

func kinds(events []app.ReplyEvent) []app.ReplyEventKind {
	out := make([]app.ReplyEventKind, 0, len(events))
	for _, ev := range events {
		out = append(out, ev.Kind)
	}
	return out
}

// blockingStream blocks until its context is cancelled, mimicking a live
// provider stream that honours cancellation.
type blockingStream struct {
	ctx     context.Context
	release chan struct{}
}

func (s *blockingStream) Recv() (ports.ChatChunk, error) {
	if s.release != nil {
		select {
		case <-s.release:
			return ports.ChatChunk{TextDelta: "released"}, nil
		case <-s.ctx.Done():
			return ports.ChatChunk{}, s.ctx.Err()
		}
	}
	<-s.ctx.Done()
	return ports.ChatChunk{}, s.ctx.Err()
}

func (s *blockingStream) Close() error {
	return nil
}
