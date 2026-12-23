package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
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

type fakeChatBackend struct {
	conversations map[domain.ConversationID]domain.Conversation
	stream        conversationapp.ReplyStream
	sendErr       error
	cancelled     []domain.ConversationID
}

func (f *fakeChatBackend) CreateConversation(_ context.Context, title string) (domain.Conversation, error) {
	id, err := domain.NewConversationID()
	if err != nil {
		return domain.Conversation{}, err
	}
	conv, err := domain.NewConversation(id, title, time.Now())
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

func TestChatServiceSendMessageInvalidID(t *testing.T) {
	backend := &fakeChatBackend{conversations: map[domain.ConversationID]domain.Conversation{}}
	svc := ui.NewChatService(backend, &fakeEmitter{})

	_, err := svc.SendMessage("not-a-valid-id", "hello")
	require.Error(t, err)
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

type fakeSettingsBackend struct {
	settings settingsdomain.Settings
	updated  []domain.ModelProfile
	stt      []engines.ProfileID
	tts      []engines.ProfileID
	err      error
}

func (f *fakeSettingsBackend) Get(_ context.Context) (settingsdomain.Settings, error) {
	if f.err != nil {
		return settingsdomain.Settings{}, f.err
	}
	return f.settings, nil
}

func (f *fakeSettingsBackend) UpdateDefaultModel(_ context.Context, p domain.ModelProfile) error {
	if f.err != nil {
		return f.err
	}
	f.updated = append(f.updated, p)
	return nil
}

func (f *fakeSettingsBackend) SelectSTTProfile(_ context.Context, id engines.ProfileID) error {
	f.stt = append(f.stt, id)
	return nil
}

func (f *fakeSettingsBackend) SelectTTSProfile(_ context.Context, id engines.ProfileID) error {
	f.tts = append(f.tts, id)
	return nil
}

func convdomainDefaultParams() domain.GenerationParams {
	return domain.DefaultGenerationParams()
}

func TestSettingsServiceGetSettings(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	stored, err := settingsdomain.RestoreSettings(
		domain.ModelProfile{
			LLMProfile:   engines.ProfileID("openai-main"),
			SystemPrompt: "You are Lily.",
			Params:       convdomainDefaultParams(),
		},
		"stt-1",
		"tts-1",
		1,
		"",
		false,
		now,
	)
	require.NoError(t, err)

	backend := &fakeSettingsBackend{settings: stored}
	source := func(_ context.Context) ([]engines.Profile, error) {
		return []engines.Profile{
			{ID: "openai-main", Engine: "openai", Type: engines.EngineLLM, Endpoint: "https://api.example.com", Model: "gpt-x"},
			{ID: "stt-1", Engine: "openai", Type: engines.EngineSTT},
		}, nil
	}
	svc := ui.NewSettingsService(backend, source)

	settings, err := svc.GetSettings()
	require.NoError(t, err)
	require.Equal(t, "openai-main", settings.DefaultModel.LLMProfileID)
	require.Equal(t, "You are Lily.", settings.DefaultModel.SystemPrompt)
	require.Equal(t, "stt-1", settings.STTProfile)
	require.Equal(t, "tts-1", settings.TTSProfile)
	require.Len(t, settings.LLMProfiles, 1)
	require.Equal(t, "openai-main", settings.LLMProfiles[0].ID)
	require.Equal(t, "gpt-x", settings.LLMProfiles[0].Model)
}

func TestSettingsServiceUpdateDefaultModel(t *testing.T) {
	backend := &fakeSettingsBackend{}
	svc := ui.NewSettingsService(backend, nil)

	err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{
		LLMProfileID: "openai-main",
		SystemPrompt: "prompt",
	})
	require.NoError(t, err)
	require.Len(t, backend.updated, 1)
	require.Equal(t, engines.ProfileID("openai-main"), backend.updated[0].LLMProfile)
	require.Equal(t, convdomainDefaultParams().MaxTokens, backend.updated[0].Params.MaxTokens)
}

func ptr[T any](v T) *T { return &v }

func TestSettingsServiceUpdateDefaultModelParams(t *testing.T) {
	base := convdomainDefaultParams()

	tests := []struct {
		name   string
		params ui.UpdateParams
		want   domain.GenerationParams
	}{
		{
			name:   "empty params fall back to defaults",
			params: ui.UpdateParams{},
			want:   base,
		},
		{
			name:   "partial temperature keeps other defaults",
			params: ui.UpdateParams{Temperature: ptr(0.5)},
			want:   withTemperature(base, 0.5),
		},
		{
			name:   "explicit zero temperature is preserved",
			params: ui.UpdateParams{Temperature: ptr[float64](0)},
			want:   withTemperature(base, 0),
		},
		{
			name:   "partial topP and maxTokens",
			params: ui.UpdateParams{TopP: ptr(0.8), MaxTokens: ptr(128)},
			want:   withTopP(withMaxTokens(base, 128), 0.8),
		},
		{
			name:   "penalties seed stop topK only",
			params: ui.UpdateParams{TopK: ptr(40), PresencePenalty: ptr(0.5), FrequencyPenalty: ptr[float64](-1), Stop: []string{"END"}, Seed: ptr(int64(9))},
			want: domain.GenerationParams{
				Temperature:      base.Temperature,
				TopP:             base.TopP,
				MaxTokens:        base.MaxTokens,
				TopK:             40,
				PresencePenalty:  0.5,
				FrequencyPenalty: -1,
				Stop:             []string{"END"},
				Seed:             ptr(int64(9)),
			},
		},
		{
			name:   "explicit empty stop clears defaults",
			params: ui.UpdateParams{Stop: []string{}},
			want:   withStop(base, []string{}),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeSettingsBackend{}
			svc := ui.NewSettingsService(backend, nil)

			err := svc.UpdateDefaultModel(ui.UpdateDefaultModelArgs{
				LLMProfileID: "openai-main",
				Params:       tc.params,
			})
			require.NoError(t, err)
			require.Len(t, backend.updated, 1)
			require.Equal(t, tc.want, backend.updated[0].Params)
			require.NoError(t, backend.updated[0].Params.Validate())
		})
	}
}

func withTemperature(p domain.GenerationParams, v float64) domain.GenerationParams {
	p.Temperature = v
	return p
}

func withTopP(p domain.GenerationParams, v float64) domain.GenerationParams {
	p.TopP = v
	return p
}

func withMaxTokens(p domain.GenerationParams, v int) domain.GenerationParams {
	p.MaxTokens = v
	return p
}

func withStop(p domain.GenerationParams, v []string) domain.GenerationParams {
	p.Stop = v
	return p
}

func TestSettingsServiceSelectAudioProfiles(t *testing.T) {
	backend := &fakeSettingsBackend{}
	svc := ui.NewSettingsService(backend, nil)

	require.NoError(t, svc.SelectSTTProfile("stt-1"))
	require.NoError(t, svc.SelectTTSProfile(""))
	require.Equal(t, []engines.ProfileID{"stt-1"}, backend.stt)
	require.Equal(t, []engines.ProfileID{""}, backend.tts)
}
