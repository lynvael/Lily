package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/tools"
)

func fixedTestTime() time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
}

func setup(t *testing.T, model ports.ChatModel) (*app.Service, *fakeStore, *fakeChatFactory) {
	t.Helper()
	return setupWithOptions(t, model)
}

func setupWithOptions(t *testing.T, model ports.ChatModel, opts ...app.Option) (*app.Service, *fakeStore, *fakeChatFactory) {
	t.Helper()
	return setupWithTools(t, model, nil, opts...)
}

func setupWithTools(
	t *testing.T,
	model ports.ChatModel,
	custom tools.Registry[app.ReplyEvent],
	opts ...app.Option,
) (*app.Service, *fakeStore, *fakeChatFactory) {
	t.Helper()
	store := newFakeStore()
	factory := &fakeChatFactory{model: model}
	profiles := staticProfileProvider{profile: testProfile()}
	all := append([]app.Option{app.WithClock(fixedTestTime)}, opts...)
	svc := app.NewService(store, factory, profiles, newTestToolExecutor(custom), all...)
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
	events, err := collectEvents(stream)
	require.NoError(t, err)
	return events
}

func collectEvents(stream app.ReplyStream) ([]app.ReplyEvent, error) {
	var events []app.ReplyEvent
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return events, nil
		}
		if err != nil {
			return events, err
		}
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

func TestReplyStartedCarriesUserMessageIDs(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
	}{
		{name: "single message", texts: []string{"hi"}},
		{name: "batch keeps order", texts: []string{"first", "second", "third"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				return &scriptedStream{chunks: []ports.ChatChunk{
					{TextDelta: "ok"},
					{FinishReason: ports.FinishStop},
				}}, nil
			}}
			svc, _, _ := setup(t, model)
			id := createConversation(t, svc)

			var (
				stream app.ReplyStream
				err    error
			)
			if len(tc.texts) == 1 {
				stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{
					ConversationID: id,
					Text:           tc.texts[0],
				})
			} else {
				stream, err = svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{
					ConversationID: id,
					Texts:          tc.texts,
				})
			}
			require.NoError(t, err)
			events := collect(t, stream)
			require.NotEmpty(t, events)
			require.Equal(t, app.ReplyStarted, events[0].Kind)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			messages := conv.Messages()
			require.Len(t, messages, len(tc.texts)+1)

			wantIDs := make([]domain.MessageID, 0, len(tc.texts))
			for i := range tc.texts {
				wantIDs = append(wantIDs, messages[i].ID())
			}
			require.Equal(t, wantIDs, events[0].UserMessageIDs)
			require.Equal(t, messages[len(tc.texts)].ID(), events[0].MessageID)
			for _, ev := range events[1:] {
				require.Empty(t, ev.UserMessageIDs, "only ReplyStarted carries user message ids")
			}
		})
	}
}

func TestRecordAssistantMessage(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		prepare func(t *testing.T, svc *app.Service, store *fakeStore) domain.ConversationID
		wantErr error
	}{
		{
			name: "records trimmed assistant message",
			text: "  short retort  ",
		},
		{name: "empty text rejected", text: "", wantErr: domain.ErrEmptyMessage},
		{name: "whitespace text rejected", text: "  \n ", wantErr: domain.ErrEmptyMessage},
		{
			name: "unknown conversation",
			prepare: func(_ *testing.T, _ *app.Service, _ *fakeStore) domain.ConversationID {
				return domain.ConversationID("conv_unknown")
			},
			wantErr: ports.ErrNotFound,
		},
		{
			name: "active generation rejected",
			text: "retort",
			prepare: func(t *testing.T, svc *app.Service, store *fakeStore) domain.ConversationID {
				id := createConversation(t, svc)
				conv, err := store.Get(context.Background(), id)
				require.NoError(t, err)
				userID, err := domain.NewMessageID()
				require.NoError(t, err)
				_, err = conv.AppendUserMessage(userID, "q", fixedTestTime())
				require.NoError(t, err)
				replyID, err := domain.NewMessageID()
				require.NoError(t, err)
				_, err = conv.BeginAssistantReply(replyID, fixedTestTime())
				require.NoError(t, err)
				require.NoError(t, store.Save(context.Background(), conv))
				return id
			},
			wantErr: domain.ErrGenerationInProgress,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, _ := setup(t, &fakeChatModel{})
			id := createConversation(t, svc)
			if tc.prepare != nil {
				id = tc.prepare(t, svc, store)
			}
			var before []domain.Message
			if conv, err := store.Get(context.Background(), id); err == nil {
				before = conv.Messages()
			}

			msgID, err := svc.RecordAssistantMessage(context.Background(), id, tc.text)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, msgID)
				if before != nil {
					conv, gerr := store.Get(context.Background(), id)
					require.NoError(t, gerr)
					require.Equal(t, before, conv.Messages())
				}
				return
			}
			require.NoError(t, err)
			require.NoError(t, msgID.Validate())

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			messages := conv.Messages()
			require.Len(t, messages, len(before)+1)
			last := messages[len(messages)-1]
			require.Equal(t, msgID, last.ID())
			require.Equal(t, domain.RoleAssistant, last.Role())
			require.Equal(t, strings.TrimSpace(tc.text), last.Text())
			require.Equal(t, domain.MessageCompleted, last.Status())
			for i, m := range before {
				require.Equal(t, m.ID(), messages[i].ID())
				require.Equal(t, m.Role(), messages[i].Role())
			}

			persisted, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Len(t, persisted.Messages(), len(before)+1)
			require.Equal(t, msgID, persisted.Messages()[len(before)].ID())
		})
	}

	t.Run("no user message added", func(t *testing.T) {
		svc, _, _ := setup(t, &fakeChatModel{})
		id := createConversation(t, svc)
		_, err := svc.RecordAssistantMessage(context.Background(), id, "retort")
		require.NoError(t, err)

		conv, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		messages := conv.Messages()
		require.Len(t, messages, 1)
		require.Equal(t, domain.RoleAssistant, messages[0].Role())
	})
}

func TestRecordAssistantMessageConcurrent(t *testing.T) {
	svc, _, _ := setup(t, &fakeChatModel{})
	id := createConversation(t, svc)

	const count = 5
	ids := make(chan domain.MessageID, count)
	errs := make(chan error, count)
	var wg sync.WaitGroup
	for i := range count {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			msgID, err := svc.RecordAssistantMessage(context.Background(), id, "retort")
			if err != nil {
				errs <- err
				return
			}
			_ = i
			ids <- msgID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	require.Len(t, conv.Messages(), count)
	seen := map[domain.MessageID]bool{}
	for _, m := range conv.Messages() {
		require.Equal(t, domain.RoleAssistant, m.Role())
		require.Equal(t, domain.MessageCompleted, m.Status())
		seen[m.ID()] = true
	}
	for msgID := range ids {
		require.True(t, seen[msgID])
	}
}

func TestRecordAssistantMessageWaitsForActiveStream(t *testing.T) {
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

	type result struct {
		id  domain.MessageID
		err error
	}
	done := make(chan result, 1)
	go func() {
		msgID, rerr := svc.RecordAssistantMessage(context.Background(), id, "retort")
		done <- result{id: msgID, err: rerr}
	}()

	select {
	case r := <-done:
		t.Fatalf("record finished while generation active: id=%q err=%v", r.id, r.err)
	case <-time.After(50 * time.Millisecond):
	}

	require.NoError(t, stream.Close())
	for {
		_, rerr := stream.Recv()
		if errors.Is(rerr, io.EOF) {
			break
		}
		require.NoError(t, rerr)
	}

	var r result
	select {
	case r = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("record did not return after active stream drained")
	}
	require.NoError(t, r.err)
	require.NoError(t, r.id.Validate())

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 3) // user, cancelled reply, retort
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
	require.Equal(t, domain.MessageCompleted, messages[2].Status())
	require.Equal(t, "retort", messages[2].Text())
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
		name         string
		text         string
		profile      domain.ModelProfile
		buildErr     error
		saveErr      error
		wantErr      error
		wantContains string
		wantSave     bool
	}{
		{name: "empty text", text: "   ", profile: testProfile(), wantErr: domain.ErrEmptyMessage},
		{name: "no profile configured", text: "hi", profile: domain.ModelProfile{}, wantContains: "no model profile configured"},
		{
			name:         "build failure",
			text:         "hi",
			profile:      testProfile(),
			buildErr:     errors.New("bad config"),
			wantContains: "bad config",
		},
		{
			name:         "save failure",
			text:         "hi",
			profile:      testProfile(),
			saveErr:      errors.New("disk full"),
			wantContains: "disk full",
			wantSave:     true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			model := &fakeChatModel{}
			factory := &fakeChatFactory{model: model, buildErr: tc.buildErr}
			svc := app.NewService(
				store,
				factory,
				staticProfileProvider{profile: tc.profile},
				newTestToolExecutor(nil),
				app.WithClock(fixedTestTime),
			)
			id := createConversation(t, svc)
			savesBefore := store.saveCount()
			store.setSaveErr(tc.saveErr)

			_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: tc.text})
			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			if tc.wantContains != "" {
				require.ErrorContains(t, err, tc.wantContains)
			}
			if tc.wantSave {
				require.Equal(t, savesBefore+1, store.saveCount())
				require.Equal(t, 1, model.closeCount())
			} else {
				require.Equal(t, savesBefore, store.saveCount())
			}

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			require.Empty(t, conv.Messages())
			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Empty(t, stored.Messages())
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

func TestSendMessageCompleteSaveFailureAllowsNextSend(t *testing.T) {
	saveErr := errors.New("transient terminal save failure")
	recorder := &recordingUsageRecorder{}
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "ok"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, store, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	id := createConversation(t, svc)

	var failed atomic.Bool
	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantStatus(c, domain.MessageCompleted) && failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[len(events)-1].Err, saveErr)
	require.Len(t, recorder.snapshot(), 1)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
	require.Equal(t, "ok", messages[1].Text())

	// The reconciled failed reply frees the generation slot without a restart.
	stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "again"})
	require.NoError(t, err)
	events = collect(t, stream)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)

	stored, err = store.Get(context.Background(), id)
	require.NoError(t, err)
	messages = stored.Messages()
	require.Len(t, messages, 4)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
	require.Equal(t, domain.MessageCompleted, messages[3].Status())
}

func TestSendMessageFailureSaveFailureReconcilesPersistedFailure(t *testing.T) {
	boom := errors.New("provider exploded")
	saveErr := errors.New("transient terminal save failure")
	recorder := &recordingUsageRecorder{}
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &scriptedStream{
			chunks: []ports.ChatChunk{{TextDelta: "partial"}},
			err:    boom,
		}, nil
	}}
	svc, store, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	id := createConversation(t, svc)

	var failed atomic.Bool
	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantStatus(c, domain.MessageFailed) && failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[len(events)-1].Err, boom)
	require.Len(t, recorder.snapshot(), 1)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
	require.Equal(t, "partial", messages[1].Text())
}

func TestSendMessageCancelSaveFailureReconcilesCancellation(t *testing.T) {
	saveErr := errors.New("transient terminal save failure")
	recorder := &recordingUsageRecorder{}
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx}, nil
	}}
	svc, store, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	id := createConversation(t, svc)

	var failed atomic.Bool
	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantStatus(c, domain.MessageCancelled) && failed.CompareAndSwap(false, true) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	require.NoError(t, stream.Close())

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyCancelled}, kinds(events))
	require.Len(t, recorder.snapshot(), 1)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
}

func TestSendMessageCancelSaveFailureReportsFailure(t *testing.T) {
	saveErr := errors.New("persistent terminal save failure")
	recorder := &recordingUsageRecorder{}
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		return &blockingStream{ctx: ctx}, nil
	}}
	svc, store, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	id := createConversation(t, svc)

	store.setSaveHook(func(c *domain.Conversation) error {
		if hasAssistantStatus(c, domain.MessageCancelled) {
			return saveErr
		}
		return nil
	})

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)
	require.NoError(t, stream.Close())

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[0].Err, saveErr)
	require.Len(t, recorder.snapshot(), 1)

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageStreaming, stored.Messages()[1].Status())
}

func TestSendMessageCancelAfterRoundBeforeCompletionClaim(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, id domain.ConversationID, stream app.ReplyStream) error
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ domain.ConversationID, stream app.ReplyStream) error {
				return stream.Close()
			},
		},
		{
			name: "cancel generation",
			cancel: func(svc *app.Service, id domain.ConversationID, _ app.ReplyStream) error {
				return svc.CancelGeneration(context.Background(), id)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
				return &scriptedStream{chunks: []ports.ChatChunk{
					{TextDelta: "done"},
					{FinishReason: ports.FinishStop},
				}}, nil
			}}
			svc, store, _ := setup(t, model)
			id := createConversation(t, svc)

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

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)

			// The round succeeded and the generation is parked before claiming
			// its terminal outcome.
			select {
			case <-claimReached:
			case <-time.After(5 * time.Second):
				t.Fatal("generation did not reach the terminal claim")
			}
			require.NoError(t, tc.cancel(svc, id, stream))
			unblock()

			events := collect(t, stream)
			require.Equal(
				t,
				[]app.ReplyEventKind{app.ReplyStarted, app.ReplyDelta, app.ReplyCancelled},
				kinds(events),
			)

			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			messages := stored.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, domain.MessageCancelled, messages[1].Status())
			require.Equal(t, "done", messages[1].Text())
		})
	}
}

func hasAssistantStatus(conv *domain.Conversation, status domain.MessageStatus) bool {
	for _, m := range conv.Messages() {
		if m.Role() == domain.RoleAssistant && m.Status() == status {
			return true
		}
	}
	return false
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
	errs := make(chan error, 5)
	for i := range 5 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "msg",
			})
			if err != nil {
				errs <- err
				return
			}
			if _, err := collectEvents(stream); err != nil {
				errs <- err
			}
			_ = i
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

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

func TestRenameConversation(t *testing.T) {
	t.Run("trims title and advances updatedAt", func(t *testing.T) {
		now := fixedTestTime()
		svc, store, _ := setupWithOptions(t, &fakeChatModel{}, app.WithClock(func() time.Time { return now }))
		id := createConversation(t, svc)
		later := fixedTestTime().Add(time.Hour)
		now = later

		require.NoError(t, svc.RenameConversation(context.Background(), id, "  Renamed  "))

		stored, err := store.Get(context.Background(), id)
		require.NoError(t, err)
		require.Equal(t, "Renamed", stored.Title())
		require.Equal(t, later, stored.UpdatedAt())
		got, err := svc.GetConversation(context.Background(), id)
		require.NoError(t, err)
		require.Equal(t, "Renamed", got.Title())
		require.Equal(t, later, got.UpdatedAt())
	})

	invalidTitles := []struct {
		name  string
		title string
	}{
		{name: "empty title", title: "   "},
		{name: "overlong title", title: strings.Repeat("я", 201)},
	}
	for _, tc := range invalidTitles {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, _ := setup(t, &fakeChatModel{})
			id := createConversation(t, svc)
			before := store.saveCount()

			err := svc.RenameConversation(context.Background(), id, tc.title)
			require.ErrorIs(t, err, domain.ErrInvalidTitle)
			require.ErrorContains(t, err, "conversation: rename "+string(id))
			require.Equal(t, before, store.saveCount())
			stored, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Equal(t, "Chat", stored.Title())
		})
	}

	t.Run("missing conversation", func(t *testing.T) {
		svc, _, _ := setup(t, &fakeChatModel{})
		missing, err := domain.NewConversationID()
		require.NoError(t, err)

		err = svc.RenameConversation(context.Background(), missing, "Renamed")
		require.ErrorIs(t, err, ports.ErrNotFound)
		require.ErrorContains(t, err, "conversation: rename "+string(missing))
	})

	t.Run("save failure propagated", func(t *testing.T) {
		svc, store, _ := setup(t, &fakeChatModel{})
		id := createConversation(t, svc)
		boom := errors.New("disk full")
		store.setSaveErr(boom)

		err := svc.RenameConversation(context.Background(), id, "Renamed")
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "conversation: rename "+string(id))
	})
}

func TestSendMessageToolDefinitions(t *testing.T) {
	custom := &fakeTool{definition: ports.ToolDefinition{
		Name:        "custom_tool",
		Description: "Custom tool",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}}
	tests := []struct {
		name      string
		custom    tools.Registry[app.ReplyEvent]
		wantNames []string
	}{
		{name: "builtin registered by default", wantNames: []string{"create_conversation"}},
		{
			name:      "custom registry adds tools",
			custom:    newTestToolRegistry(custom),
			wantNames: []string{"custom_tool", "create_conversation"},
		},
		{
			name: "custom tool shadows builtin",
			custom: newTestToolRegistry(&fakeTool{
				definition: ports.ToolDefinition{Name: "create_conversation"},
			}),
			wantNames: []string{"create_conversation"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotRequest ports.ChatRequest
			model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
				gotRequest = req
				return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
			}}
			svc, _, _ := setupWithTools(t, model, tc.custom)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)
			collect(t, stream)

			names := make([]string, 0, len(gotRequest.Tools))
			for _, def := range gotRequest.Tools {
				names = append(names, def.Name)
			}
			require.Equal(t, tc.wantNames, names)
		})
	}
}

func TestSendMessageToolLoopCreatesConversation(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			{ToolCalls: []ports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "create_conversation", ArgumentsDelta: `{"title":`}}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `"New topic"}`}}},
			{FinishReason: ports.FinishToolCalls},
		},
		[]ports.ChatChunk{
			{TextDelta: "Started "},
			{TextDelta: "a new chat."},
			{FinishReason: ports.FinishStop},
		},
	)
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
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
	require.Equal(t, "Started a new chat.", events[len(events)-1].Text)

	created := events[2]
	require.NoError(t, created.ConversationID.Validate())
	require.NotEqual(t, id, created.ConversationID)
	require.Equal(t, "New topic", created.Title)
	require.Equal(t, id, created.OriginConversationID)
	require.True(t, created.OriginDeleted)
	require.Equal(t, events[0].MessageID, created.MessageID)
	require.Equal(t, events[0].UserMessageIDs, created.UserMessageIDs)
	require.Len(t, created.Exchange, 2)
	require.Equal(t, "hi", created.Exchange[0].Text())
	require.Empty(t, created.Exchange[1].Text())
	snapshotCall := created.Exchange[1].ToolCalls()[0]
	require.Equal(t, domain.ToolCallCompleted, snapshotCall.Status)
	var snapshotResult struct {
		ConversationID string `json:"conversationId"`
		Title          string `json:"title"`
	}
	require.NoError(t, json.Unmarshal([]byte(snapshotCall.Result), &snapshotResult))
	require.Equal(t, string(created.ConversationID), snapshotResult.ConversationID)
	require.Equal(t, "New topic", snapshotResult.Title)

	newConv, err := svc.GetConversation(context.Background(), created.ConversationID)
	require.NoError(t, err)
	require.Equal(t, "New topic", newConv.Title())
	messages := newConv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.RoleUser, messages[0].Role())
	require.Equal(t, "hi", messages[0].Text())
	require.Equal(t, domain.RoleAssistant, messages[1].Role())
	require.Equal(t, "Started a new chat.", messages[1].Text())
	require.Equal(t, domain.MessageCompleted, messages[1].Status())

	_, err = svc.GetConversation(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)
	_, err = store.Get(context.Background(), id)
	require.ErrorIs(t, err, ports.ErrNotFound)

	require.Len(t, *requests, 2)
	first := (*requests)[0]
	require.Equal(t, []ports.ChatMessage{{Role: domain.RoleUser, Content: "hi"}}, first.Messages)
	require.Len(t, first.Tools, 1)
	second := (*requests)[1]
	require.Equal(t, first.Tools, second.Tools)
	require.Len(t, second.Messages, 3)
	require.Equal(t, ports.ChatMessage{Role: domain.RoleUser, Content: "hi"}, second.Messages[0])
	toolCallMsg := second.Messages[1]
	require.Equal(t, domain.RoleAssistant, toolCallMsg.Role)
	require.Empty(t, toolCallMsg.Content)
	require.Equal(t, []ports.ToolCall{{
		ID:        "call_1",
		Name:      "create_conversation",
		Arguments: `{"title":"New topic"}`,
	}}, toolCallMsg.ToolCalls)
	toolMsg := second.Messages[2]
	require.Equal(t, domain.RoleTool, toolMsg.Role)
	require.Equal(t, "call_1", toolMsg.ToolCallID)
	require.Equal(t, "create_conversation", toolMsg.Name)
	var payload struct {
		ConversationID string `json:"conversationId"`
		Title          string `json:"title"`
	}
	require.NoError(t, json.Unmarshal([]byte(toolMsg.Content), &payload))
	require.Equal(t, string(created.ConversationID), payload.ConversationID)
	require.Equal(t, "New topic", payload.Title)

	// The next turn goes into the new conversation.
	stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: created.ConversationID,
		Text:           "follow up",
	})
	require.NoError(t, err)
	events = collect(t, stream)
	require.Equal(t, app.ReplyDone, events[len(events)-1].Kind)

	newConv, err = svc.GetConversation(context.Background(), created.ConversationID)
	require.NoError(t, err)
	require.Len(t, newConv.Messages(), 4)
	require.Equal(t, "follow up", newConv.Messages()[2].Text())
	require.Equal(t, "done", newConv.Messages()[3].Text())
}

func TestSendMessageToolLoopReturnsToolErrorsToModel(t *testing.T) {
	tests := []struct {
		name           string
		call           ports.ToolCall
		toolResult     testToolResult
		toolErr        error
		wantExecuted   bool
		wantContentHas string
	}{
		{
			name:           "unknown tool",
			call:           ports.ToolCall{ID: "call_1", Name: "missing_tool", Arguments: `{}`},
			wantContentHas: "unknown tool",
		},
		{
			name:           "invalid json arguments",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{"x":`},
			wantContentHas: "invalid arguments",
		},
		{
			name:           "non-object arguments",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `"text"`},
			wantContentHas: "invalid arguments",
		},
		{
			name:           "empty arguments",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: ""},
			wantContentHas: "invalid arguments",
		},
		{
			name:           "tool returns error",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			toolErr:        errors.New("boom"),
			wantExecuted:   true,
			wantContentHas: "boom",
		},
		{
			name:           "tool returns error result",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			toolResult:     testToolResult{Content: `{"error":"handle failed"}`, IsError: true},
			wantExecuted:   true,
			wantContentHas: `{"error":"handle failed"}`,
		},
		{
			name:           "tool returns empty error result",
			call:           ports.ToolCall{ID: "call_1", Name: "custom", Arguments: `{}`},
			toolResult:     testToolResult{IsError: true},
			wantExecuted:   true,
			wantContentHas: "failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{
				definition: ports.ToolDefinition{
					Name:       "custom",
					Parameters: json.RawMessage(`{"type":"object"}`),
				},
				execute: func(_ context.Context, _ ports.ToolCall) (testToolResult, error) {
					if tc.toolErr != nil {
						return testToolResult{}, tc.toolErr
					}
					if tc.toolResult.Content != "" || tc.toolResult.IsError {
						return tc.toolResult, nil
					}
					return testToolResult{Content: `{"ok":true}`}, nil
				},
			}
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{
					scriptedToolCallChunk(tc.call.ID, tc.call.Name, tc.call.Arguments, ports.FinishToolCalls),
				},
				[]ports.ChatChunk{{TextDelta: "Recovered", FinishReason: ports.FinishStop}},
			)
			svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)
			events := collect(t, stream)

			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
			}, kinds(events))
			require.Equal(t, "Recovered", events[len(events)-1].Text)
			require.Len(t, *requests, 2)

			messages := (*requests)[1].Messages
			require.Len(t, messages, 3)
			toolMsg := messages[2]
			require.Equal(t, domain.RoleTool, toolMsg.Role)
			require.Equal(t, tc.call.ID, toolMsg.ToolCallID)
			require.Equal(t, tc.call.Name, toolMsg.Name)
			require.Contains(t, toolMsg.Content, tc.wantContentHas)

			calls := tool.recordedCalls()
			if tc.wantExecuted {
				require.Equal(t, []ports.ToolCall{tc.call}, calls)
			} else {
				require.Empty(t, calls)
			}
		})
	}
}

func TestSendMessageToolLoopAccumulatesMultipleCalls(t *testing.T) {
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "echo",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(_ context.Context, call ports.ToolCall) (testToolResult, error) {
			return testToolResult{Content: call.Arguments}, nil
		},
	}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			{ToolCalls: []ports.ToolCallDelta{
				{Index: 0, ID: "call_a", Name: "echo", ArgumentsDelta: `{"v":`},
				{Index: 1, ID: "call_b", Name: "echo", ArgumentsDelta: `{"v":`},
			}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 1, ArgumentsDelta: `"two"}`}}},
			{ToolCalls: []ports.ToolCallDelta{{Index: 0, ArgumentsDelta: `"one"}`}}},
			{FinishReason: ports.FinishToolCalls},
		},
		[]ports.ChatChunk{{TextDelta: "Both done.", FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))

	wantCalls := []ports.ToolCall{
		{ID: "call_a", Name: "echo", Arguments: `{"v":"one"}`},
		{ID: "call_b", Name: "echo", Arguments: `{"v":"two"}`},
	}
	require.Equal(t, wantCalls, tool.recordedCalls())

	messages := (*requests)[1].Messages
	require.Len(t, messages, 4)
	require.Equal(t, domain.RoleAssistant, messages[1].Role)
	require.Equal(t, wantCalls, messages[1].ToolCalls)
	require.Equal(t, domain.RoleTool, messages[2].Role)
	require.Equal(t, "call_a", messages[2].ToolCallID)
	require.Equal(t, `{"v":"one"}`, messages[2].Content)
	require.Equal(t, domain.RoleTool, messages[3].Role)
	require.Equal(t, "call_b", messages[3].ToolCallID)
	require.Equal(t, `{"v":"two"}`, messages[3].Content)
}

func TestSendMessageToolLoopRoundLimit(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "tick",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return &scriptedStream{chunks: []ports.ChatChunk{
			scriptedToolCallChunk("call_1", "tick", `{}`, ports.FinishToolCalls),
		}}, nil
	}}
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyToolCall, app.ReplyToolCall,
		app.ReplyFailed,
	}, kinds(events))
	require.ErrorContains(t, events[len(events)-1].Err, "exceeded 4 rounds")
	require.Equal(t, 5, streamCalls)
	require.Len(t, tool.recordedCalls(), 4)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
}

func TestSendMessageToolLoopFinishWithoutCalls(t *testing.T) {
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{{FinishReason: ports.FinishToolCalls}},
	)
	svc, _, _ := setup(t, model)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorContains(t, events[1].Err, "without returning any")
	require.Len(t, *requests, 1)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, domain.MessageFailed, conv.Messages()[1].Status())
}

func TestSendMessageToolLoopEmptyFinalText(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls)},
		[]ports.ChatChunk{{FinishReason: ports.FinishStop}},
	)
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDone,
	}, kinds(events))
	require.Empty(t, events[len(events)-1].Text)
	require.Len(t, *requests, 2)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	require.Empty(t, messages[1].Text())
}

func TestSendMessageToolLoopMixedContent(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{
			{TextDelta: "Let me "},
			{
				TextDelta: "check. ",
				ToolCalls: []ports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`}},
			},
			{FinishReason: ports.FinishToolCalls},
		},
		[]ports.ChatChunk{{TextDelta: "Done.", FinishReason: ports.FinishStop}},
	)
	svc, store, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted,
		app.ReplyDelta,
		app.ReplyDelta,
		app.ReplyToolCall,
		app.ReplyToolCall,
		app.ReplyDelta,
		app.ReplyDone,
	}, kinds(events))
	deltas := make([]string, 0, 3)
	for _, ev := range events {
		if ev.Kind == app.ReplyDelta {
			deltas = append(deltas, ev.Delta)
		}
	}
	require.Equal(t, []string{"Let me ", "check. ", "Done."}, deltas)
	require.Equal(t, "Let me check. Done.", events[len(events)-1].Text)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.RoleUser, messages[0].Role())
	require.Equal(t, domain.RoleAssistant, messages[1].Role())
	require.Equal(t, domain.MessageCompleted, messages[1].Status())
	require.Equal(t, "Let me check. Done.", messages[1].Text())

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Len(t, stored.Messages(), 2)
	for _, m := range stored.Messages() {
		require.NotEqual(t, domain.RoleTool, m.Role())
	}

	require.Len(t, *requests, 2)
	history := (*requests)[1].Messages
	require.Len(t, history, 3)
	assistantMsg := history[1]
	require.Equal(t, domain.RoleAssistant, assistantMsg.Role)
	require.Equal(t, "Let me check. ", assistantMsg.Content)
	require.Equal(t, []ports.ToolCall{{ID: "call_1", Name: "custom", Arguments: "{}"}}, assistantMsg.ToolCalls)
	require.Equal(t, domain.RoleTool, history[2].Role)
	require.Equal(t, "call_1", history[2].ToolCallID)
}

func TestSendMessageToolLoopRoundStreamsClosed(t *testing.T) {
	first := &scriptedStream{chunks: []ports.ChatChunk{
		scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
	}}
	second := &scriptedStream{chunks: []ports.ChatChunk{
		{TextDelta: "done", FinishReason: ports.FinishStop},
	}}
	rounds := []*scriptedStream{first, second}
	var contexts []context.Context
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		roundStream := rounds[len(contexts)]
		contexts = append(contexts, ctx)
		return roundStream, nil
	}}
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	collect(t, stream)

	require.True(t, first.wasClosed())
	require.True(t, second.wasClosed())
	require.Len(t, contexts, 2)
	require.Same(t, contexts[0], contexts[1])
	require.ErrorIs(t, contexts[0].Err(), context.Canceled)
}

func TestSendMessageToolLoopCancelBetweenRounds(t *testing.T) {
	tests := []struct {
		name   string
		cancel func(svc *app.Service, id domain.ConversationID, stream app.ReplyStream)
	}{
		{
			name: "stream close",
			cancel: func(_ *app.Service, _ domain.ConversationID, stream app.ReplyStream) {
				_ = stream.Close()
			},
		},
		{
			name: "cancel generation",
			cancel: func(svc *app.Service, id domain.ConversationID, _ app.ReplyStream) {
				_ = svc.CancelGeneration(context.Background(), id)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{definition: ports.ToolDefinition{
				Name:       "custom",
				Parameters: json.RawMessage(`{"type":"object"}`),
			}}
			trigger := make(chan struct{})
			modelStream := &cancelThenEOFStream{
				chunk:   scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
				trigger: trigger,
			}
			streamCalls := 0
			model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
				streamCalls++
				return modelStream, nil
			}}
			svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
			require.NoError(t, err)

			started, err := stream.Recv()
			require.NoError(t, err)
			require.Equal(t, app.ReplyStarted, started.Kind)

			// The round stream is parked between the finish chunk and EOF;
			// cancel now, while still inside the tool-call round.
			tc.cancel(svc, id, stream)
			close(trigger)

			events := collect(t, stream)
			require.Equal(t, []app.ReplyEventKind{app.ReplyCancelled}, kinds(events))
			require.Equal(t, 1, streamCalls)
			require.Empty(t, tool.recordedCalls())
			require.True(t, modelStream.wasClosed())

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			messages := conv.Messages()
			require.Len(t, messages, 2)
			require.Equal(t, domain.MessageCancelled, messages[1].Status())
		})
	}
}

func TestSendMessageToolLoopCancelDuringToolExecute(t *testing.T) {
	toolStarted := make(chan struct{})
	tool := &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
		execute: func(ctx context.Context, _ ports.ToolCall) (testToolResult, error) {
			close(toolStarted)
			<-ctx.Done()
			return testToolResult{}, ctx.Err()
		},
	}
	roundStream := &scriptedStream{chunks: []ports.ChatChunk{
		scriptedToolCallChunk("call_1", "custom", `{}`, ports.FinishToolCalls),
	}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return roundStream, nil
	}}
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	select {
	case <-toolStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("tool did not start")
	}
	require.NoError(t, stream.Close())

	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyToolCall, app.ReplyToolCall, app.ReplyCancelled}, kinds(events))
	require.Equal(t, domain.ToolCallRunning, events[0].ToolCall.Status)
	require.Equal(t, domain.ToolCallCancelled, events[1].ToolCall.Status)
	require.False(t, events[1].ToolCall.IsError)
	require.Equal(t, 1, streamCalls)
	require.True(t, roundStream.wasClosed())
	require.Len(t, tool.recordedCalls(), 1)

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())
	require.Len(t, messages[1].ToolCalls(), 1)
	require.Equal(t, domain.ToolCallCancelled, messages[1].ToolCalls()[0].Status)
}

func TestSendMessageToolLoopUnfinishedToolCalls(t *testing.T) {
	tool := &fakeTool{definition: ports.ToolDefinition{
		Name:       "custom",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	roundStream := &scriptedStream{chunks: []ports.ChatChunk{
		{ToolCalls: []ports.ToolCallDelta{{Index: 0, ID: "call_1", Name: "custom", ArgumentsDelta: `{}`}}},
	}}
	streamCalls := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		streamCalls++
		return roundStream, nil
	}}
	svc, _, _ := setupWithTools(t, model, newTestToolRegistry(tool))
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)

	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorContains(t, events[1].Err, "tool call")
	require.Equal(t, 1, streamCalls)
	require.Empty(t, tool.recordedCalls())
	require.True(t, roundStream.wasClosed())

	conv, err := svc.GetConversation(context.Background(), id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageFailed, messages[1].Status())
}

func TestSendMessageDirective(t *testing.T) {
	tests := []struct {
		name         string
		systemPrompt string
		directive    string
		wantPrompt   string
	}{
		{
			name:         "no directive",
			systemPrompt: "You are Lily.",
			wantPrompt:   "You are Lily.",
		},
		{
			name:         "directive appended to system prompt",
			systemPrompt: "You are Lily.",
			directive:    "Be brief.",
			wantPrompt:   "You are Lily.\n\nBe brief.",
		},
		{
			name:         "empty base prompt uses directive",
			systemPrompt: "   ",
			directive:    "Be brief.",
			wantPrompt:   "Be brief.",
		},
		{
			name:         "whitespace directive ignored",
			systemPrompt: "You are Lily.",
			directive:    "   ",
			wantPrompt:   "You are Lily.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, requests := newRequestsRecorder(
				[]ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}},
				[]ports.ChatChunk{{TextDelta: "again", FinishReason: ports.FinishStop}},
			)
			profile := testProfile()
			profile.SystemPrompt = tc.systemPrompt
			svc := app.NewService(
				newFakeStore(),
				&fakeChatFactory{model: model},
				staticProfileProvider{profile: profile},
				newTestToolExecutor(nil),
				app.WithClock(fixedTestTime),
			)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID:      id,
				Text:                "hi",
				ComposeSystemPrompt: testComposeSystemPrompt(tc.directive),
			})
			require.NoError(t, err)
			collect(t, stream)

			conv, err := svc.GetConversation(context.Background(), id)
			require.NoError(t, err)
			for _, m := range conv.Messages() {
				require.NotContains(t, m.Text(), "Be brief.")
			}

			stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "again",
			})
			require.NoError(t, err)
			collect(t, stream)

			require.Len(t, *requests, 2)
			require.Equal(t, tc.wantPrompt, (*requests)[0].SystemPrompt)
			require.Equal(t, tc.systemPrompt, (*requests)[1].SystemPrompt)
		})
	}
}

func TestSendMessageComposePromptValidationOrder(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		profile  domain.ModelProfile
		buildErr error
		saveErr  error
		wantErr  bool
	}{
		{name: "empty text", text: "   ", profile: testProfile(), wantErr: true},
		{name: "no model profile", text: "hi", profile: domain.ModelProfile{}, wantErr: true},
		{
			name:     "build failure",
			text:     "hi",
			profile:  testProfile(),
			buildErr: errors.New("bad config"),
			wantErr:  true,
		},
		{
			name:    "save failure",
			text:    "hi",
			profile: testProfile(),
			saveErr: errors.New("disk full"),
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			model := &fakeChatModel{}
			factory := &fakeChatFactory{model: model, buildErr: tc.buildErr}
			svc := app.NewService(
				store,
				factory,
				staticProfileProvider{profile: tc.profile},
				newTestToolExecutor(nil),
				app.WithClock(fixedTestTime),
			)
			id := createConversation(t, svc)
			store.setSaveErr(tc.saveErr)
			composed := false
			_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           tc.text,
				ComposeSystemPrompt: func(basePrompt string) string {
					composed = true
					return basePrompt
				},
			})
			require.Error(t, err)
			require.False(t, composed)
		})
	}
}

func TestSendMessageUsesPerTurnPromptComposer(t *testing.T) {
	var bases []string
	model, requests := newRequestsRecorder(
		[]ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}},
		[]ports.ChatChunk{{TextDelta: "again", FinishReason: ports.FinishStop}},
	)
	profile := testProfile()
	profile.SystemPrompt = "Base."
	svc := app.NewService(
		newFakeStore(),
		&fakeChatFactory{model: model},
		staticProfileProvider{profile: profile},
		newTestToolExecutor(nil),
		app.WithClock(fixedTestTime),
	)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
		ComposeSystemPrompt: func(basePrompt string) string {
			bases = append(bases, basePrompt)
			return "policy:" + basePrompt + "|Be brief."
		},
	})
	require.NoError(t, err)
	collect(t, stream)

	stream, err = svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "again",
	})
	require.NoError(t, err)
	collect(t, stream)

	require.Equal(t, []string{"Base."}, bases)
	require.Len(t, *requests, 2)
	require.Equal(t, "policy:Base.|Be brief.", (*requests)[0].SystemPrompt)
	require.Equal(t, "Base.", (*requests)[1].SystemPrompt)
}

func TestShutdownWaitsForActiveGeneration(t *testing.T) {
	release := make(chan struct{})
	stream := &releaseStream{release: release}
	model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
		return stream, nil
	}}
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)

	replyStream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := replyStream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	savesBefore := store.saveCount()
	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- svc.Shutdown(context.Background()) }()

	select {
	case err := <-shutdownDone:
		t.Fatalf("Shutdown returned while generation was active: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	_, err = svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "late"})
	require.ErrorIs(t, err, app.ErrStopped)
	require.Equal(t, savesBefore, store.saveCount())

	close(release)
	select {
	case err := <-shutdownDone:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return after generation settled")
	}

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 2)
	require.Equal(t, domain.MessageCancelled, messages[1].Status())

	saves := store.saveCount()
	store.setSaveErr(errors.New("database is closed"))
	_, err = svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "late"})
	require.ErrorIs(t, err, app.ErrStopped)
	_, err = svc.CreateConversation(context.Background(), "late")
	require.ErrorIs(t, err, app.ErrStopped)
	_, err = svc.RecordAssistantMessage(context.Background(), id, "late")
	require.ErrorIs(t, err, app.ErrStopped)
	err = svc.RecoverInterruptedGenerations(context.Background())
	require.ErrorIs(t, err, app.ErrStopped)
	err = svc.DeleteConversation(context.Background(), id)
	require.ErrorIs(t, err, app.ErrStopped)
	require.Equal(t, saves, store.saveCount())
}

func TestShutdownRespectsContext(t *testing.T) {
	release := make(chan struct{})
	stream := &releaseStream{release: release}
	model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
		return stream, nil
	}}
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)

	replyStream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "hi"})
	require.NoError(t, err)
	started, err := replyStream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, started.Kind)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err = svc.Shutdown(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	close(release)
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer waitCancel()
	require.NoError(t, svc.Shutdown(waitCtx))

	stored, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	require.Len(t, stored.Messages(), 2)
	require.Equal(t, domain.MessageCancelled, stored.Messages()[1].Status())
}

func TestShutdownIdempotent(t *testing.T) {
	svc, store, _ := setup(t, &fakeChatModel{})
	id := createConversation(t, svc)

	const callers = 8
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- svc.Shutdown(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.NoError(t, svc.Shutdown(context.Background()))

	saves := store.saveCount()
	_, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: id, Text: "late"})
	require.ErrorIs(t, err, app.ErrStopped)
	require.Equal(t, saves, store.saveCount())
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

// releaseStream blocks Recv until release, ignoring context cancellation.
type releaseStream struct {
	release <-chan struct{}
}

func (s *releaseStream) Recv() (ports.ChatChunk, error) {
	<-s.release
	return ports.ChatChunk{}, errors.New("stream released")
}

func (s *releaseStream) Close() error {
	return nil
}

func TestSendUserMessagesBatch(t *testing.T) {
	var (
		mu         sync.Mutex
		requests   []ports.ChatRequest
		streamCall int
	)
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		mu.Lock()
		requests = append(requests, req)
		streamCall++
		call := streamCall
		mu.Unlock()
		if call == 1 {
			return &scriptedStream{chunks: []ports.ChatChunk{
				{TextDelta: "Batch "},
				{TextDelta: "reply"},
				{FinishReason: ports.FinishStop},
			}}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "Next reply"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, store, factory := setup(t, model)
	id := createConversation(t, svc)
	ctx := context.Background()

	stream, err := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{
		ConversationID:      id,
		Texts:               []string{"first", "second", " third "},
		ComposeSystemPrompt: testComposeSystemPrompt("Be brief."),
	})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyDelta, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Equal(t, "Batch reply", events[3].Text)
	require.Equal(t, engines.ProfileID("openai-main"), factory.lastID)

	conv, err := svc.GetConversation(ctx, id)
	require.NoError(t, err)
	messages := conv.Messages()
	require.Len(t, messages, 4)
	require.Equal(t, domain.RoleUser, messages[0].Role())
	require.Equal(t, "first", messages[0].Text())
	require.Equal(t, domain.RoleUser, messages[1].Role())
	require.Equal(t, "second", messages[1].Text())
	require.Equal(t, domain.RoleUser, messages[2].Role())
	require.Equal(t, "third", messages[2].Text())
	require.Equal(t, domain.RoleAssistant, messages[3].Role())
	require.Equal(t, "Batch reply", messages[3].Text())
	require.Equal(t, domain.MessageCompleted, messages[3].Status())

	stored, err := store.Get(ctx, id)
	require.NoError(t, err)
	require.Len(t, stored.Messages(), 4)
	require.Equal(t, "first", stored.Messages()[0].Text())
	require.Equal(t, "second", stored.Messages()[1].Text())
	require.Equal(t, "third", stored.Messages()[2].Text())

	mu.Lock()
	require.Len(t, requests, 1)
	firstReq := requests[0]
	mu.Unlock()
	require.Equal(t, "You are Lily.\n\nBe brief.", firstReq.SystemPrompt)
	require.Len(t, firstReq.Messages, 3)
	require.Equal(t, "first", firstReq.Messages[0].Content)
	require.Equal(t, "second", firstReq.Messages[1].Content)
	require.Equal(t, "third", firstReq.Messages[2].Content)

	stream, err = svc.SendUserMessages(ctx, app.SendUserMessagesCommand{
		ConversationID: id,
		Texts:          []string{"next"},
	})
	require.NoError(t, err)
	events = collect(t, stream)
	require.Equal(t, "Next reply", events[len(events)-1].Text)

	mu.Lock()
	require.Len(t, requests, 2)
	secondReq := requests[1]
	mu.Unlock()
	require.Equal(t, "You are Lily.", secondReq.SystemPrompt)
	history := make([]string, 0, len(secondReq.Messages))
	for _, message := range secondReq.Messages {
		history = append(history, string(message.Role)+":"+message.Content)
	}
	require.Equal(t, []string{
		"user:first",
		"user:second",
		"user:third",
		"assistant:Batch reply",
		"user:next",
	}, history)
	require.NotContains(t, secondReq.SystemPrompt, "Be brief.")
}

func TestSendUserMessagesValidationIsAtomic(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
	}{
		{name: "no texts", texts: nil},
		{name: "empty texts", texts: []string{}},
		{name: "single empty", texts: []string{""}},
		{name: "blank in middle", texts: []string{"ok", "   ", "later"}},
		{name: "blank at end", texts: []string{"ok", "\t\n"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			streamCalls := 0
			model := &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
				streamCalls++
				return &scriptedStream{}, nil
			}}
			svc, store, factory := setup(t, model)
			id := createConversation(t, svc)
			before, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			beforeMessages := before.Messages()
			savesBefore := store.saveCount()

			_, err = svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{
				ConversationID:      id,
				Texts:               tc.texts,
				ComposeSystemPrompt: testComposeSystemPrompt("directive"),
			})
			require.ErrorIs(t, err, domain.ErrEmptyMessage)
			require.Zero(t, streamCalls)
			require.Empty(t, factory.lastID)
			require.Equal(t, savesBefore, store.saveCount())

			after, err := store.Get(context.Background(), id)
			require.NoError(t, err)
			require.Equal(t, beforeMessages, after.Messages())
		})
	}

	t.Run("unknown conversation", func(t *testing.T) {
		model := &fakeChatModel{}
		svc, _, _ := setup(t, model)
		_, err := svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{
			ConversationID: "conv_unknown",
			Texts:          []string{"hello"},
		})
		require.ErrorIs(t, err, ports.ErrNotFound)
		require.Zero(t, model.closeCount())
	})
}

func TestSendUserMessagesSerializesPerConversation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	model := &fakeChatModel{streamFn: func(ctx context.Context, _ ports.ChatRequest) (ports.ChatStream, error) {
		if calls.Add(1) == 1 {
			return &blockingChatStream{started: started, release: release, ctx: ctx}, nil
		}
		return &scriptedStream{chunks: []ports.ChatChunk{
			{TextDelta: "Second reply"},
			{FinishReason: ports.FinishStop},
		}}, nil
	}}
	svc, store, _ := setup(t, model)
	id := createConversation(t, svc)
	ctx := context.Background()

	first, err := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{
		ConversationID: id,
		Texts:          []string{"first", "second"},
	})
	require.NoError(t, err)
	<-started
	firstDone := make(chan app.ReplyStream, 1)
	firstErr := make(chan error, 1)
	go func() {
		stream, sendErr := svc.SendUserMessages(ctx, app.SendUserMessagesCommand{
			ConversationID: id,
			Texts:          []string{"next"},
		})
		firstDone <- stream
		firstErr <- sendErr
	}()
	time.Sleep(30 * time.Millisecond)

	before, err := store.Get(ctx, id)
	require.NoError(t, err)
	require.Len(t, before.Messages(), 3)
	require.Equal(t, "first", before.Messages()[0].Text())
	require.Equal(t, "second", before.Messages()[1].Text())

	close(release)
	events := collect(t, first)
	require.Equal(t, "First batch reply", events[len(events)-1].Text)

	select {
	case second := <-firstDone:
		require.NoError(t, <-firstErr)
		require.NotNil(t, second)
		secondEvents := collect(t, second)
		require.Equal(t, "Second reply", secondEvents[len(secondEvents)-1].Text)
	case <-time.After(3 * time.Second):
		t.Fatal("second send did not proceed after the first generation settled")
	}

	stored, err := store.Get(ctx, id)
	require.NoError(t, err)
	messages := stored.Messages()
	require.Len(t, messages, 5)
	require.Equal(t, []string{"first", "second", "First batch reply", "next", "Second reply"}, []string{
		messages[0].Text(),
		messages[1].Text(),
		messages[2].Text(),
		messages[3].Text(),
		messages[4].Text(),
	})
}

type blockingChatStream struct {
	ctx     context.Context
	started chan struct{}
	release chan struct{}
	once    sync.Once
	done    atomic.Bool
}

func (s *blockingChatStream) Recv() (ports.ChatChunk, error) {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
	case <-s.ctx.Done():
		return ports.ChatChunk{}, s.ctx.Err()
	}
	if s.done.CompareAndSwap(false, true) {
		return ports.ChatChunk{TextDelta: "First batch reply", FinishReason: ports.FinishStop}, nil
	}
	return ports.ChatChunk{}, io.EOF
}

func (s *blockingChatStream) Close() error { return nil }
