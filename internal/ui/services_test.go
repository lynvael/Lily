package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
)

type recordedEvent struct {
	Name string
	Data any
}

type fakeEmitter struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (f *fakeEmitter) Emit(name string, data any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, recordedEvent{Name: name, Data: data})
}

func (f *fakeEmitter) snapshot() []recordedEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedEvent, len(f.events))
	copy(out, f.events)
	return out
}

type cancelledReplyCall struct {
	conversationID domain.ConversationID
	messageID      domain.MessageID
}

type fakeChatBackend struct {
	conversations    map[domain.ConversationID]domain.Conversation
	stream           conversationapp.ReplyStream
	sendErr          error
	renameErr        error
	cancelReplyErr   error
	clock            func() time.Time
	renamed          []renamedCall
	cancelled        []domain.ConversationID
	cancelledReplies []cancelledReplyCall
}

type renamedCall struct {
	id    domain.ConversationID
	title string
}

func (f *fakeChatBackend) now() time.Time {
	if f.clock != nil {
		return f.clock()
	}
	return time.Now()
}

func (f *fakeChatBackend) CreateConversation(_ context.Context, title string) (domain.Conversation, error) {
	id, err := domain.NewConversationID()
	if err != nil {
		return domain.Conversation{}, err
	}
	conv, err := domain.NewConversation(id, title, f.now())
	if err != nil {
		return domain.Conversation{}, err
	}
	f.conversations[id] = *conv
	return *conv, nil
}

func (f *fakeChatBackend) SendMessage(_ context.Context, cmd conversationapp.SendMessageCommand) (conversationapp.ReplyStream, error) {
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return f.stream, nil
}

func (f *fakeChatBackend) GetConversation(_ context.Context, id domain.ConversationID) (domain.Conversation, error) {
	conv, ok := f.conversations[id]
	if !ok {
		return domain.Conversation{}, ports.ErrNotFound
	}
	return conv, nil
}

func (f *fakeChatBackend) ListConversations(_ context.Context) ([]ports.ConversationSummary, error) {
	out := make([]ports.ConversationSummary, 0, len(f.conversations))
	for _, conv := range f.conversations {
		out = append(out, ports.ConversationSummary{ID: conv.ID(), Title: conv.Title(), UpdatedAt: conv.UpdatedAt()})
	}
	return out, nil
}

func (f *fakeChatBackend) RenameConversation(_ context.Context, id domain.ConversationID, title string) error {
	if f.renameErr != nil {
		return f.renameErr
	}
	conv, ok := f.conversations[id]
	if !ok {
		return ports.ErrNotFound
	}
	if err := conv.Rename(title, f.now()); err != nil {
		return err
	}
	f.conversations[id] = conv
	f.renamed = append(f.renamed, renamedCall{id: id, title: title})
	return nil
}

func (f *fakeChatBackend) DeleteConversation(_ context.Context, id domain.ConversationID) error {
	if _, ok := f.conversations[id]; !ok {
		return ports.ErrNotFound
	}
	delete(f.conversations, id)
	return nil
}

func (f *fakeChatBackend) CancelGeneration(_ context.Context, id domain.ConversationID) error {
	f.cancelled = append(f.cancelled, id)
	return nil
}

func (f *fakeChatBackend) CancelReply(
	_ context.Context,
	conversationID domain.ConversationID,
	messageID domain.MessageID,
) error {
	if f.cancelReplyErr != nil {
		return f.cancelReplyErr
	}
	f.cancelledReplies = append(f.cancelledReplies, cancelledReplyCall{
		conversationID: conversationID,
		messageID:      messageID,
	})
	return nil
}

type scriptedReplyStream struct {
	events []conversationapp.ReplyEvent
	idx    int
	closed bool
}

func (s *scriptedReplyStream) Recv() (conversationapp.ReplyEvent, error) {
	if s.idx >= len(s.events) {
		return conversationapp.ReplyEvent{}, io.EOF
	}
	ev := s.events[s.idx]
	s.idx++
	return ev, nil
}

func (s *scriptedReplyStream) Close() error {
	s.closed = true
	return nil
}

type signalingReplyStream struct {
	events    []conversationapp.ReplyEvent
	idx       int
	calls     int
	panicAt   int
	closed    chan struct{}
	closeOnce sync.Once
}

func (s *signalingReplyStream) Recv() (conversationapp.ReplyEvent, error) {
	s.calls++
	if s.panicAt > 0 && s.calls == s.panicAt {
		panic("recv failed")
	}
	if s.idx >= len(s.events) {
		return conversationapp.ReplyEvent{}, io.EOF
	}
	ev := s.events[s.idx]
	s.idx++
	return ev, nil
}

func (s *signalingReplyStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

type panicOnceEmitter struct {
	mu     sync.Mutex
	events []recordedEvent
	panics int
}

func (f *panicOnceEmitter) Emit(name string, data any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, recordedEvent{Name: name, Data: data})
	if f.panics == 0 {
		f.panics++
		panic("emitter failed")
	}
}

func (f *panicOnceEmitter) snapshot() []recordedEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedEvent, len(f.events))
	copy(out, f.events)
	return out
}

func TestChatServiceSendMessageStreamsEvents(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: msgID},
		{Kind: conversationapp.ReplyDelta, MessageID: msgID, Delta: "Hi"},
		{Kind: conversationapp.ReplyDone, MessageID: msgID, Text: "Hi"},
	}}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	emitter := &fakeEmitter{}
	svc := ui.NewChatService(backend, emitter)

	convID, err := domain.NewConversationID()
	require.NoError(t, err)

	gotID, err := svc.SendMessage(string(convID), "hello")
	require.NoError(t, err)
	require.Equal(t, string(msgID), gotID)

	// Wait for the pump goroutine to finish.
	require.Eventually(t, func() bool { return len(emitter.snapshot()) == 2 }, time.Second, 10*time.Millisecond)

	events := emitter.snapshot()
	require.Equal(t, ui.EventReplyDelta, events[0].Name)
	delta, ok := events[0].Data.(ui.ReplyDeltaPayload)
	require.True(t, ok)
	require.Equal(t, string(convID), delta.ConversationID)
	require.Equal(t, "Hi", delta.Delta)

	require.Equal(t, ui.EventReplyDone, events[1].Name)
	done, ok := events[1].Data.(ui.ReplyDonePayload)
	require.True(t, ok)
	require.Equal(t, "Hi", done.Text)
}

func TestChatServiceSendMessageNilEmitter(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)

	stream := &signalingReplyStream{
		events: []conversationapp.ReplyEvent{
			{Kind: conversationapp.ReplyStarted, MessageID: msgID},
			{Kind: conversationapp.ReplyDelta, MessageID: msgID, Delta: "Hi"},
			{Kind: conversationapp.ReplyDone, MessageID: msgID, Text: "Hi"},
		},
		closed: make(chan struct{}),
	}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	svc := ui.NewChatService(backend, nil)

	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	gotID, err := svc.SendMessage(string(convID), "hello")
	require.NoError(t, err)
	require.Equal(t, string(msgID), gotID)

	select {
	case <-stream.closed:
	case <-time.After(time.Second):
		t.Fatal("pump did not close the stream")
	}
}

func TestChatServiceSendMessageEmitterPanicDoesNotStopPump(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)

	stream := &signalingReplyStream{
		events: []conversationapp.ReplyEvent{
			{Kind: conversationapp.ReplyStarted, MessageID: msgID},
			{Kind: conversationapp.ReplyDelta, MessageID: msgID, Delta: "Hi"},
			{Kind: conversationapp.ReplyDone, MessageID: msgID, Text: "Hi"},
		},
		closed: make(chan struct{}),
	}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	emitter := &panicOnceEmitter{}
	svc := ui.NewChatService(backend, emitter)

	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	_, err = svc.SendMessage(string(convID), "hello")
	require.NoError(t, err)

	select {
	case <-stream.closed:
	case <-time.After(time.Second):
		t.Fatal("pump did not finish after emitter panic")
	}
	events := emitter.snapshot()
	require.Len(t, events, 2)
	require.Equal(t, ui.EventReplyDelta, events[0].Name)
	require.Equal(t, ui.EventReplyDone, events[1].Name)
}

func TestChatServiceSendMessageRecvPanicClosesStream(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)

	stream := &signalingReplyStream{
		events: []conversationapp.ReplyEvent{
			{Kind: conversationapp.ReplyStarted, MessageID: msgID},
			{Kind: conversationapp.ReplyDelta, MessageID: msgID, Delta: "Hi"},
		},
		panicAt: 2,
		closed:  make(chan struct{}),
	}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	_, err = svc.SendMessage(string(convID), "hello")
	require.NoError(t, err)

	select {
	case <-stream.closed:
	case <-time.After(time.Second):
		t.Fatal("pump did not close the stream after recv panic")
	}
}

func TestChatServiceSendMessageConversationCreated(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)
	newID, err := domain.NewConversationID()
	require.NoError(t, err)

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: msgID},
		{Kind: conversationapp.ReplyConversationCreated, ConversationID: newID, Title: "New topic"},
		{Kind: conversationapp.ReplyDone, MessageID: msgID, Text: "Done."},
	}}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	emitter := &fakeEmitter{}
	svc := ui.NewChatService(backend, emitter)

	convID, err := domain.NewConversationID()
	require.NoError(t, err)

	_, err = svc.SendMessage(string(convID), "start a new topic")
	require.NoError(t, err)

	require.Eventually(t, func() bool { return len(emitter.snapshot()) == 2 }, time.Second, 10*time.Millisecond)
	events := emitter.snapshot()

	require.Equal(t, ui.EventConversationCreated, events[0].Name)
	created, ok := events[0].Data.(ui.ConversationCreatedPayload)
	require.True(t, ok)
	require.Equal(t, string(newID), created.ConversationID)
	require.Equal(t, "New topic", created.Title)

	payload, err := json.Marshal(created)
	require.NoError(t, err)
	require.JSONEq(t, `{"conversationId":"`+string(newID)+`","title":"New topic"}`, string(payload))

	require.Equal(t, ui.EventReplyDone, events[1].Name)
}

func TestChatServiceSendMessageFailed(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)
	boom := errors.New("provider down")

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: msgID},
		{Kind: conversationapp.ReplyFailed, MessageID: msgID, Err: boom},
	}}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	emitter := &fakeEmitter{}
	svc := ui.NewChatService(backend, emitter)

	convID, err := domain.NewConversationID()
	require.NoError(t, err)

	gotID, err := svc.SendMessage(string(convID), "hello")
	require.NoError(t, err)
	require.Equal(t, string(msgID), gotID)

	require.Eventually(t, func() bool { return len(emitter.snapshot()) == 1 }, time.Second, 10*time.Millisecond)
	events := emitter.snapshot()
	require.Equal(t, ui.EventReplyFailed, events[0].Name)
	failed, ok := events[0].Data.(ui.ReplyFailedPayload)
	require.True(t, ok)
	require.Equal(t, "provider down", failed.Error)
}

func TestChatServiceSendMessageReasoningAndToolEvents(t *testing.T) {
	msgID, err := domain.NewMessageID()
	require.NoError(t, err)

	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: msgID},
		{Kind: conversationapp.ReplyReasoning, MessageID: msgID, Reasoning: "think"},
		{
			Kind:      conversationapp.ReplyToolCall,
			MessageID: msgID,
			ToolCall: &domain.ToolCallRecord{
				ID:        "call_1",
				Name:      "custom",
				Arguments: `{"v":1}`,
				Result:    `{"ok":true}`,
				Status:    domain.ToolCallCompleted,
				Duration:  1500 * time.Millisecond,
			},
		},
		{Kind: conversationapp.ReplyDone, MessageID: msgID, Text: "Hi"},
	}}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	emitter := &fakeEmitter{}
	svc := ui.NewChatService(backend, emitter)

	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	_, err = svc.SendMessage(string(convID), "hello")
	require.NoError(t, err)

	require.Eventually(t, func() bool { return len(emitter.snapshot()) == 3 }, time.Second, 10*time.Millisecond)
	events := emitter.snapshot()

	require.Equal(t, ui.EventReplyReasoning, events[0].Name)
	reasoning, ok := events[0].Data.(ui.ReplyReasoningPayload)
	require.True(t, ok)
	require.Equal(t, string(convID), reasoning.ConversationID)
	require.Equal(t, string(msgID), reasoning.MessageID)
	require.Equal(t, "think", reasoning.Delta)

	require.Equal(t, ui.EventReplyTool, events[1].Name)
	toolCall, ok := events[1].Data.(ui.ReplyToolCallPayload)
	require.True(t, ok)
	require.Equal(t, string(convID), toolCall.ConversationID)
	require.Equal(t, string(msgID), toolCall.MessageID)
	require.Equal(t, ui.MessageToolCall{
		ID:         "call_1",
		Name:       "custom",
		Arguments:  `{"v":1}`,
		Result:     `{"ok":true}`,
		Status:     "completed",
		DurationMs: 1500,
	}, toolCall.Call)

	payload, err := json.Marshal(toolCall)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"conversationId":"`+string(convID)+`",
		"messageId":"`+string(msgID)+`",
		"call":{
			"id":"call_1",
			"name":"custom",
			"arguments":"{\"v\":1}",
			"result":"{\"ok\":true}",
			"status":"completed",
			"durationMs":1500
		}
	}`, string(payload))

	require.Equal(t, ui.EventReplyDone, events[2].Name)
}

func TestChatServiceGetConversationArtifacts(t *testing.T) {
	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	assistantID, err := domain.NewMessageID()
	require.NoError(t, err)

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	user, err := domain.RestoreMessage(
		userID, domain.RoleUser, "hi", domain.MessageCompleted,
		now, now, domain.RestoredArtifacts{}, nil,
	)
	require.NoError(t, err)
	assistant, err := domain.RestoreMessage(
		assistantID, domain.RoleAssistant, "hello", domain.MessageCompleted,
		now, now, domain.RestoredArtifacts{
			Reasoning: "plan",
			ToolCalls: []domain.ToolCallRecord{{
				ID:        "call_1",
				Name:      "custom",
				Arguments: `{"v":1}`,
				Result:    `{"ok":true}`,
				Status:    domain.ToolCallCompleted,
				Duration:  1200 * time.Millisecond,
				Truncated: true,
			}},
		}, nil,
	)
	require.NoError(t, err)
	conv, err := domain.RestoreConversation(convID, "Chat", now, now, []domain.Message{user, assistant})
	require.NoError(t, err)

	backend := &fakeChatBackend{
		conversations: map[domain.ConversationID]domain.Conversation{convID: *conv},
	}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	got, err := svc.GetConversation(string(convID))
	require.NoError(t, err)
	require.Len(t, got.Messages, 2)

	userDTO := got.Messages[0]
	require.Empty(t, userDTO.Reasoning)
	require.NotNil(t, userDTO.ToolCalls)
	require.Empty(t, userDTO.ToolCalls)

	assistantDTO := got.Messages[1]
	require.Equal(t, "plan", assistantDTO.Reasoning)
	require.Equal(t, []ui.MessageToolCall{{
		ID:         "call_1",
		Name:       "custom",
		Arguments:  `{"v":1}`,
		Result:     `{"ok":true}`,
		Status:     "completed",
		DurationMs: 1200,
		Truncated:  true,
	}}, assistantDTO.ToolCalls)

	userPayload, err := json.Marshal(userDTO)
	require.NoError(t, err)
	require.NotContains(t, string(userPayload), `"reasoning"`)
	require.Contains(t, string(userPayload), `"toolCalls":[]`)

	assistantPayload, err := json.Marshal(assistantDTO)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"id":"`+string(assistantID)+`",
		"role":"assistant",
		"content":"hello",
		"reasoning":"plan",
		"toolCalls":[{
			"id":"call_1",
			"name":"custom",
			"arguments":"{\"v\":1}",
			"result":"{\"ok\":true}",
			"status":"completed",
			"durationMs":1200,
			"truncated":true
		}],
		"status":"completed",
		"createdAt":"`+now.Format(time.RFC3339)+`",
		"updatedAt":"`+now.Format(time.RFC3339)+`",
		"stats":null
	}`, string(assistantPayload))
}

func TestChatServiceSendMessageInvalidID(t *testing.T) {
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	_, err := svc.SendMessage("not-a-valid-id", "hello")
	require.Error(t, err)
}

func TestChatServiceSendMessageImmediateFailureWithoutError(t *testing.T) {
	stream := &scriptedReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyFailed},
	}}
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}, stream: stream}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	convID, err := domain.NewConversationID()
	require.NoError(t, err)

	_, err = svc.SendMessage(string(convID), "hello")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "%!w")
	require.Equal(t, "ui: send message: reply failed", err.Error())
	require.True(t, stream.closed)
}

func TestChatServiceCancelGeneration(t *testing.T) {
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	convID, err := domain.NewConversationID()
	require.NoError(t, err)
	require.NoError(t, svc.CancelGeneration(string(convID)))
	require.Equal(t, []domain.ConversationID{convID}, backend.cancelled)

	require.Error(t, svc.CancelGeneration("bogus"))
}

func TestChatServiceConversationCRUD(t *testing.T) {
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	conv, err := svc.CreateConversation("My chat")
	require.NoError(t, err)
	require.Equal(t, "My chat", conv.Title)
	require.Empty(t, conv.Messages)

	list, err := svc.ListConversations()
	require.NoError(t, err)
	require.Len(t, list, 1)

	got, err := svc.GetConversation(conv.ID)
	require.NoError(t, err)
	require.Equal(t, conv.ID, got.ID)

	require.NoError(t, svc.DeleteConversation(conv.ID))
	_, err = svc.GetConversation(conv.ID)
	require.Error(t, err)

	require.Error(t, svc.DeleteConversation("bogus"))
}

func TestChatServiceRenameConversation(t *testing.T) {
	t.Run("success trims title and advances updatedAt", func(t *testing.T) {
		now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
		backend := &fakeChatBackend{
			conversations: map[domain.ConversationID]domain.Conversation{},
			clock:         func() time.Time { return now },
		}
		svc := ui.NewChatService(backend, &fakeEmitter{})
		conv, err := svc.CreateConversation("Chat")
		require.NoError(t, err)
		later := now.Add(time.Hour)
		now = later

		require.NoError(t, svc.RenameConversation(conv.ID, "  Renamed  "))

		id := domain.ConversationID(conv.ID)
		stored := backend.conversations[id]
		require.Equal(t, "Renamed", stored.Title())
		require.Equal(t, later, stored.UpdatedAt())
		require.Equal(t, []renamedCall{{id: id, title: "  Renamed  "}}, backend.renamed)
	})

	t.Run("invalid id", func(t *testing.T) {
		backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
		svc := ui.NewChatService(backend, &fakeEmitter{})

		err := svc.RenameConversation("not-an-id", "Renamed")
		require.ErrorContains(t, err, "ui: rename conversation")
		require.Empty(t, backend.renamed)
	})

	t.Run("missing conversation", func(t *testing.T) {
		backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
		svc := ui.NewChatService(backend, &fakeEmitter{})
		id, err := domain.NewConversationID()
		require.NoError(t, err)

		err = svc.RenameConversation(string(id), "Renamed")
		require.ErrorIs(t, err, ports.ErrNotFound)
		require.ErrorContains(t, err, "ui: rename conversation "+string(id))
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
			backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
			svc := ui.NewChatService(backend, &fakeEmitter{})
			conv, err := svc.CreateConversation("Chat")
			require.NoError(t, err)

			err = svc.RenameConversation(conv.ID, tc.title)
			require.ErrorIs(t, err, domain.ErrInvalidTitle)
			require.ErrorContains(t, err, "ui: rename conversation "+conv.ID)
			stored := backend.conversations[domain.ConversationID(conv.ID)]
			require.Equal(t, "Chat", stored.Title())
			require.Empty(t, backend.renamed)
		})
	}

	t.Run("backend error propagated", func(t *testing.T) {
		boom := errors.New("boom")
		backend := &fakeChatBackend{
			conversations: map[domain.ConversationID]domain.Conversation{},
			renameErr:     boom,
		}
		svc := ui.NewChatService(backend, &fakeEmitter{})
		id, err := domain.NewConversationID()
		require.NoError(t, err)

		err = svc.RenameConversation(string(id), "Renamed")
		require.ErrorIs(t, err, boom)
		require.ErrorContains(t, err, "ui: rename conversation "+string(id))
	})
}

type fakeSettingsBackend struct {
	settings            settingsdomain.Settings
	patches             []settingsapp.DefaultModelPatch
	stt                 []engines.ProfileID
	tts                 []engines.ProfileID
	arbiter             []engines.ProfileID
	prompts             []string
	retorts             []string
	volumes             []float64
	voices              []string
	bargeIns            []bool
	microphones         []bool
	lilyVoices          []bool
	noiseSuppressions   []bool
	noiseSuppressionDbs []int
	ttsPhraseLimits     []int
	preserveThinkings   []bool
	audioInputs         []string
	audioOutputs        []string
	err                 error
	updateErr           error
}

func (f *fakeSettingsBackend) Get(_ context.Context) (settingsdomain.Settings, error) {
	if f.err != nil {
		return settingsdomain.Settings{}, f.err
	}
	return f.settings, nil
}

func (f *fakeSettingsBackend) UpdateDefaultModelPatch(_ context.Context, patch settingsapp.DefaultModelPatch) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.patches = append(f.patches, patch)
	return nil
}

func (f *fakeSettingsBackend) SelectSTTProfile(_ context.Context, id engines.ProfileID) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.stt = append(f.stt, id)
	return nil
}

func (f *fakeSettingsBackend) SelectTTSProfile(_ context.Context, id engines.ProfileID) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.tts = append(f.tts, id)
	return nil
}

func (f *fakeSettingsBackend) SelectArbiterProfile(_ context.Context, id engines.ProfileID) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.arbiter = append(f.arbiter, id)
	return nil
}

func (f *fakeSettingsBackend) UpdateArbiterSystemPrompt(_ context.Context, prompt string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.prompts = append(f.prompts, prompt)
	return nil
}

func (f *fakeSettingsBackend) UpdateArbiterRetortPrompt(_ context.Context, prompt string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.retorts = append(f.retorts, prompt)
	return nil
}

func (f *fakeSettingsBackend) UpdatePlaybackVolume(_ context.Context, volume float64) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.volumes = append(f.volumes, volume)
	return nil
}

func (f *fakeSettingsBackend) UpdateTTSVoice(_ context.Context, voice string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.voices = append(f.voices, voice)
	return nil
}

func (f *fakeSettingsBackend) UpdateBargeIn(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.bargeIns = append(f.bargeIns, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateMicrophoneEnabled(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.microphones = append(f.microphones, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateLilyVoiceEnabled(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.lilyVoices = append(f.lilyVoices, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateNoiseSuppression(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.noiseSuppressions = append(f.noiseSuppressions, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateNoiseSuppressionDb(_ context.Context, db int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.noiseSuppressionDbs = append(f.noiseSuppressionDbs, db)
	return nil
}

func (f *fakeSettingsBackend) UpdateTTSPhraseLimitRunes(_ context.Context, runes int) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.ttsPhraseLimits = append(f.ttsPhraseLimits, runes)
	return nil
}

func (f *fakeSettingsBackend) UpdatePreserveThinking(_ context.Context, enabled bool) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.preserveThinkings = append(f.preserveThinkings, enabled)
	return nil
}

func (f *fakeSettingsBackend) UpdateAudioInputDevice(_ context.Context, id string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.audioInputs = append(f.audioInputs, id)
	return nil
}

func (f *fakeSettingsBackend) UpdateAudioOutputDevice(_ context.Context, id string) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.audioOutputs = append(f.audioOutputs, id)
	return nil
}

func TestSettingsServiceGetSettings(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	stored, err := settingsdomain.RestoreSettings(
		domain.ModelProfile{
			LLMProfile:   engines.ProfileID("openai-main"),
			SystemPrompt: "You are Lily.",
			Params:       domain.DefaultGenerationParams(),
		},
		"stt-1",
		"tts-1",
		"decision-1",
		"Judge the interruption.",
		"Snap back.",
		0.6,
		"alloy",
		true,
		false,
		true,
		false,
		25,
		300,
		false,
		"mic-1",
		"spk-2",
		now,
	)
	require.NoError(t, err)

	backend := &fakeSettingsBackend{settings: stored}
	svc := ui.NewSettingsService(
		backend,
		ui.WithArbiterDefaultPrompt("Built-in arbiter prompt."),
		ui.WithArbiterRetortDefaultPrompt("Built-in retort prompt."),
	)

	settings, err := svc.GetSettings()
	require.NoError(t, err)
	require.Equal(t, "openai-main", settings.DefaultModel.LLMProfileID)
	require.Equal(t, "You are Lily.", settings.DefaultModel.SystemPrompt)
	require.Equal(t, "stt-1", settings.STTProfile)
	require.Equal(t, "tts-1", settings.TTSProfile)
	require.Equal(t, "decision-1", settings.ArbiterProfileID)
	require.Equal(t, "Judge the interruption.", settings.ArbiterSystemPrompt)
	require.Equal(t, "Built-in arbiter prompt.", settings.ArbiterDefaultPrompt)
	require.Equal(t, "Snap back.", settings.ArbiterRetortPrompt)
	require.Equal(t, "Built-in retort prompt.", settings.ArbiterRetortDefaultPrompt)
	require.Equal(t, 0.6, settings.PlaybackVolume)
	require.Equal(t, "alloy", settings.TTSVoice)
	require.True(t, settings.BargeIn)
	require.False(t, settings.MicrophoneEnabled)
	require.True(t, settings.LilyVoiceEnabled)
	require.False(t, settings.NoiseSuppression)
	require.Equal(t, 25, settings.NoiseSuppressionDb)
	require.Equal(t, 300, settings.TTSPhraseLimitRunes)
	require.False(t, settings.PreserveThinking)
	require.Equal(t, "mic-1", settings.AudioInputDevice)
	require.Equal(t, "spk-2", settings.AudioOutputDevice)

	payload, err := json.Marshal(settings)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"defaultModel":{"llmProfileId":"openai-main","systemPrompt":"You are Lily.","params":{"temperature":0.7,"topP":1,"topK":0,"maxTokens":2048,"presencePenalty":0,"frequencyPenalty":0,"stop":null,"seed":null}},
		"sttProfile":"stt-1",
		"ttsProfile":"tts-1",
		"arbiterProfileId":"decision-1",
		"arbiterSystemPrompt":"Judge the interruption.",
		"arbiterDefaultPrompt":"Built-in arbiter prompt.",
		"arbiterRetortPrompt":"Snap back.",
		"arbiterRetortDefaultPrompt":"Built-in retort prompt.",
		"playbackVolume":0.6,
		"ttsVoice":"alloy",
		"bargeIn":true,
		"microphoneEnabled":false,
		"lilyVoiceEnabled":true,
		"noiseSuppression":false,
		"noiseSuppressionDb":25,
		"ttsPhraseLimitRunes":300,
		"preserveThinking":false,
		"audioInputDevice":"mic-1",
		"audioOutputDevice":"spk-2"
	}`, string(payload))
	require.NotContains(t, string(payload), "secret")
}

func TestSettingsServiceGetSettingsDefaults(t *testing.T) {
	backend := &fakeSettingsBackend{settings: settingsdomain.NewSettings(time.Now())}
	svc := ui.NewSettingsService(backend)

	settings, err := svc.GetSettings()
	require.NoError(t, err)
	require.Equal(t, 1.0, settings.PlaybackVolume)
	require.Empty(t, settings.TTSVoice)
	require.False(t, settings.BargeIn)
	require.True(t, settings.MicrophoneEnabled)
	require.True(t, settings.LilyVoiceEnabled)
	require.True(t, settings.NoiseSuppression)
	require.Equal(t, 15, settings.NoiseSuppressionDb)
	require.Equal(t, 120, settings.TTSPhraseLimitRunes)
	require.True(t, settings.PreserveThinking)
	require.Empty(t, settings.AudioInputDevice)
	require.Empty(t, settings.AudioOutputDevice)
	require.Empty(t, settings.ArbiterProfileID)
	require.Empty(t, settings.ArbiterSystemPrompt)
	require.Empty(t, settings.ArbiterDefaultPrompt)
	require.Empty(t, settings.ArbiterRetortPrompt)
	require.Empty(t, settings.ArbiterRetortDefaultPrompt)
	require.Equal(t, 0.7, settings.DefaultModel.Params.Temperature)
	require.Equal(t, 1.0, settings.DefaultModel.Params.TopP)
	require.Equal(t, 2048, settings.DefaultModel.Params.MaxTokens)

	payload, err := json.Marshal(settings)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"defaultModel":{"llmProfileId":"","systemPrompt":"","params":{"temperature":0.7,"topP":1,"topK":0,"maxTokens":2048,"presencePenalty":0,"frequencyPenalty":0,"stop":null,"seed":null}},
		"sttProfile":"",
		"ttsProfile":"",
		"arbiterProfileId":"",
		"arbiterSystemPrompt":"",
		"arbiterDefaultPrompt":"",
		"arbiterRetortPrompt":"",
		"arbiterRetortDefaultPrompt":"",
		"playbackVolume":1,
		"ttsVoice":"",
		"bargeIn":false,
		"microphoneEnabled":true,
		"lilyVoiceEnabled":true,
		"noiseSuppression":true,
		"noiseSuppressionDb":15,
		"ttsPhraseLimitRunes":120,
		"preserveThinking":true,
		"audioInputDevice":"",
		"audioOutputDevice":""
	}`, string(payload))
}

func TestSettingsServiceGetSettingsError(t *testing.T) {
	boom := errors.New("boom")
	svc := ui.NewSettingsService(&fakeSettingsBackend{err: boom})
	_, err := svc.GetSettings()
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: get settings: boom")
}

func TestSettingsServiceUpdateVoiceSettings(t *testing.T) {
	boom := errors.New("save failed")

	tests := []struct {
		name      string
		updateErr error
		call      func(svc *ui.SettingsService) error
		check     func(t *testing.T, backend *fakeSettingsBackend)
		wantErr   string
	}{
		{
			name: "playback volume",
			call: func(svc *ui.SettingsService) error { return svc.UpdatePlaybackVolume(0.35) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []float64{0.35}, backend.volumes)
			},
		},
		{
			name: "tts voice",
			call: func(svc *ui.SettingsService) error { return svc.UpdateTTSVoice("mita") },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []string{"mita"}, backend.voices)
			},
		},
		{
			name: "barge in",
			call: func(svc *ui.SettingsService) error { return svc.UpdateBargeIn(true) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{true}, backend.bargeIns)
			},
		},
		{
			name: "microphone enabled",
			call: func(svc *ui.SettingsService) error { return svc.UpdateMicrophoneEnabled(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.microphones)
			},
		},
		{
			name: "lily voice enabled",
			call: func(svc *ui.SettingsService) error { return svc.UpdateLilyVoiceEnabled(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.lilyVoices)
			},
		},
		{
			name: "noise suppression",
			call: func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppression(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.noiseSuppressions)
			},
		},
		{
			name: "noise suppression db",
			call: func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppressionDb(30) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []int{30}, backend.noiseSuppressionDbs)
			},
		},
		{
			name: "tts phrase limit runes",
			call: func(svc *ui.SettingsService) error { return svc.UpdateTTSPhraseLimitRunes(40) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []int{40}, backend.ttsPhraseLimits)
			},
		},
		{
			name: "preserve thinking",
			call: func(svc *ui.SettingsService) error { return svc.UpdatePreserveThinking(false) },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []bool{false}, backend.preserveThinkings)
			},
		},
		{
			name: "audio input device",
			call: func(svc *ui.SettingsService) error { return svc.SelectAudioInputDevice("mic-1") },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []string{"mic-1"}, backend.audioInputs)
			},
		},
		{
			name: "audio output device",
			call: func(svc *ui.SettingsService) error { return svc.SelectAudioOutputDevice("") },
			check: func(t *testing.T, backend *fakeSettingsBackend) {
				require.Equal(t, []string{""}, backend.audioOutputs)
			},
		},
		{
			name:      "playback volume error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdatePlaybackVolume(0.5) },
			wantErr:   "ui: update playback volume: save failed",
		},
		{
			name:      "tts voice error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateTTSVoice("mita") },
			wantErr:   "ui: update tts voice: save failed",
		},
		{
			name:      "barge in error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateBargeIn(true) },
			wantErr:   "ui: update barge in: save failed",
		},
		{
			name:      "microphone enabled error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateMicrophoneEnabled(false) },
			wantErr:   "ui: update microphone enabled: save failed",
		},
		{
			name:      "lily voice enabled error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateLilyVoiceEnabled(false) },
			wantErr:   "ui: update lily voice enabled: save failed",
		},
		{
			name:      "noise suppression error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppression(false) },
			wantErr:   "ui: update noise suppression: save failed",
		},
		{
			name:      "noise suppression db error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateNoiseSuppressionDb(30) },
			wantErr:   "ui: update noise suppression db: save failed",
		},
		{
			name:      "tts phrase limit runes error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdateTTSPhraseLimitRunes(40) },
			wantErr:   "ui: update tts phrase limit runes: save failed",
		},
		{
			name:      "preserve thinking error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.UpdatePreserveThinking(false) },
			wantErr:   "ui: update preserve thinking: save failed",
		},
		{
			name:      "audio input device error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.SelectAudioInputDevice("mic-1") },
			wantErr:   "ui: select audio input device: save failed",
		},
		{
			name:      "audio output device error",
			updateErr: boom,
			call:      func(svc *ui.SettingsService) error { return svc.SelectAudioOutputDevice("spk-2") },
			wantErr:   "ui: select audio output device: save failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeSettingsBackend{updateErr: tc.updateErr}
			svc := ui.NewSettingsService(backend)

			err := tc.call(svc)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			tc.check(t, backend)
		})
	}
}

func TestSettingsServiceUpdateDefaultModel(t *testing.T) {
	backend := &fakeSettingsBackend{}
	svc := ui.NewSettingsService(backend)

	err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{
		LLMProfileID: "openai-main",
		SystemPrompt: "prompt",
	})
	require.NoError(t, err)
	require.Len(t, backend.patches, 1)
	require.Equal(t, settingsapp.DefaultModelPatch{
		LLMProfile:   engines.ProfileID("openai-main"),
		SystemPrompt: "prompt",
	}, backend.patches[0])
}

func ptr[T any](v T) *T { return &v }

func TestSettingsServiceUpdateDefaultModelMapsParamsToPatch(t *testing.T) {
	tests := []struct {
		name   string
		params ui.UpdateParams
		want   settingsapp.GenerationParamsPatch
	}{
		{
			name:   "empty params map to empty patch",
			params: ui.UpdateParams{},
			want:   settingsapp.GenerationParamsPatch{},
		},
		{
			name:   "temperature only",
			params: ui.UpdateParams{Temperature: ptr(0.5)},
			want:   settingsapp.GenerationParamsPatch{Temperature: ptr(0.5)},
		},
		{
			name:   "explicit zero temperature",
			params: ui.UpdateParams{Temperature: ptr[float64](0)},
			want:   settingsapp.GenerationParamsPatch{Temperature: ptr[float64](0)},
		},
		{
			name:   "topP and maxTokens",
			params: ui.UpdateParams{TopP: ptr(0.8), MaxTokens: ptr(128)},
			want:   settingsapp.GenerationParamsPatch{TopP: ptr(0.8), MaxTokens: ptr(128)},
		},
		{
			name: "all params",
			params: ui.UpdateParams{
				Temperature:      ptr(0.4),
				TopP:             ptr(0.9),
				TopK:             ptr(40),
				MaxTokens:        ptr(512),
				PresencePenalty:  ptr(0.5),
				FrequencyPenalty: ptr[float64](-1),
				Stop:             []string{"END"},
				Seed:             ptr(int64(9)),
			},
			want: settingsapp.GenerationParamsPatch{
				Temperature:      ptr(0.4),
				TopP:             ptr(0.9),
				TopK:             ptr(40),
				MaxTokens:        ptr(512),
				PresencePenalty:  ptr(0.5),
				FrequencyPenalty: ptr[float64](-1),
				Stop:             []string{"END"},
				Seed:             ptr(int64(9)),
			},
		},
		{
			name:   "explicit empty stop is passed through",
			params: ui.UpdateParams{Stop: []string{}},
			want:   settingsapp.GenerationParamsPatch{Stop: []string{}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeSettingsBackend{}
			svc := ui.NewSettingsService(backend)

			err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{
				LLMProfileID: "openai-main",
				Params:       tc.params,
			})
			require.NoError(t, err)
			require.Len(t, backend.patches, 1)
			require.Equal(t, settingsapp.DefaultModelPatch{
				LLMProfile: "openai-main",
				Params:     tc.want,
			}, backend.patches[0])
		})
	}
}

func TestSettingsServiceUpdateDefaultModelError(t *testing.T) {
	backend := &fakeSettingsBackend{updateErr: errors.New("save failed")}
	svc := ui.NewSettingsService(backend)

	err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{LLMProfileID: "openai-main"})
	require.ErrorContains(t, err, "ui: update default model: save failed")
	require.Empty(t, backend.patches)
}

func TestUpdateDefaultModelArgsJSONContract(t *testing.T) {
	args := ui.UpdateDefaultModelArgs{
		LLMProfileID: "openai-main",
		SystemPrompt: "prompt",
		Params:       ui.UpdateParams{Temperature: ptr(0.5), Stop: []string{"END"}},
	}

	payload, err := json.Marshal(args)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"llmProfileId":"openai-main",
		"systemPrompt":"prompt",
		"params":{
			"temperature":0.5,
			"topP":null,
			"topK":null,
			"maxTokens":null,
			"presencePenalty":null,
			"frequencyPenalty":null,
			"stop":["END"],
			"seed":null
		}
	}`, string(payload))
}

func TestSettingsServiceSelectProfiles(t *testing.T) {
	backend := &fakeSettingsBackend{}
	svc := ui.NewSettingsService(backend)

	require.NoError(t, svc.SelectSTTProfile("stt-1"))
	require.NoError(t, svc.SelectTTSProfile(""))
	require.NoError(t, svc.SelectArbiterProfile("decision-1"))
	require.NoError(t, svc.SelectArbiterProfile(""))
	require.NoError(t, svc.UpdateArbiterSystemPrompt("  Be brief.  "))
	require.NoError(t, svc.UpdateArbiterRetortPrompt("  Snap back.  "))
	require.Equal(t, []engines.ProfileID{"stt-1"}, backend.stt)
	require.Equal(t, []engines.ProfileID{""}, backend.tts)
	require.Equal(t, []engines.ProfileID{"decision-1", ""}, backend.arbiter)
	require.Equal(t, []string{"  Be brief.  "}, backend.prompts)
	require.Equal(t, []string{"  Snap back.  "}, backend.retorts)

	boom := errors.New("boom")
	backend = &fakeSettingsBackend{updateErr: boom}
	svc = ui.NewSettingsService(backend)
	require.ErrorContains(t, svc.SelectSTTProfile("stt-1"), "ui: select stt profile: boom")
	require.ErrorContains(t, svc.SelectTTSProfile("tts-1"), "ui: select tts profile: boom")
	require.ErrorContains(t, svc.SelectArbiterProfile("decision-1"), "ui: select arbiter profile: boom")
	require.ErrorContains(
		t,
		svc.UpdateArbiterSystemPrompt("prompt"),
		"ui: update arbiter system prompt: boom",
	)
	require.ErrorContains(
		t,
		svc.UpdateArbiterRetortPrompt("prompt"),
		"ui: update arbiter retort prompt: boom",
	)
}
