package bootstrap

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type dialogueMemStore struct {
	mu    sync.Mutex
	convs map[convdomain.ConversationID]*convdomain.Conversation
}

func newDialogueMemStore() *dialogueMemStore {
	return &dialogueMemStore{convs: map[convdomain.ConversationID]*convdomain.Conversation{}}
}

func cloneDialogueConversation(c *convdomain.Conversation) (*convdomain.Conversation, error) {
	return convdomain.RestoreConversation(c.ID(), c.Title(), c.CreatedAt(), c.UpdatedAt(), c.Messages())
}

func (s *dialogueMemStore) Get(_ context.Context, id convdomain.ConversationID) (*convdomain.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv, ok := s.convs[id]
	if !ok {
		return nil, convports.ErrNotFound
	}
	return cloneDialogueConversation(conv)
}

func (s *dialogueMemStore) Save(_ context.Context, c *convdomain.Conversation) error {
	cp, err := cloneDialogueConversation(c)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convs[c.ID()] = cp
	return nil
}

func (s *dialogueMemStore) Delete(_ context.Context, id convdomain.ConversationID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.convs[id]; !ok {
		return convports.ErrNotFound
	}
	delete(s.convs, id)
	return nil
}

func (s *dialogueMemStore) MoveExchange(_ context.Context, move convdomain.ExchangeMove) error {
	origin := move.Origin()
	destination := move.Destination()
	if origin == nil || destination == nil {
		return convports.ErrExchangeConflict
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.convs[origin.ID()]; !ok {
		return convports.ErrNotFound
	}
	if _, exists := s.convs[destination.ID()]; exists {
		return convports.ErrExchangeConflict
	}
	if move.DeleteOrigin() {
		delete(s.convs, origin.ID())
	} else {
		cp, err := cloneDialogueConversation(origin)
		if err != nil {
			return err
		}
		s.convs[origin.ID()] = cp
	}
	cp, err := cloneDialogueConversation(destination)
	if err != nil {
		return err
	}
	s.convs[destination.ID()] = cp
	return nil
}

func (s *dialogueMemStore) List(context.Context) ([]convports.ConversationSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]convports.ConversationSummary, 0, len(s.convs))
	for _, conv := range s.convs {
		out = append(out, convports.ConversationSummary{ID: conv.ID(), Title: conv.Title(), UpdatedAt: conv.UpdatedAt()})
	}
	return out, nil
}

type dialogueChatStream struct {
	chunks []convports.ChatChunk
	idx    int
}

func (s *dialogueChatStream) Recv() (convports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return convports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}

func (s *dialogueChatStream) Close() error { return nil }

type dialogueChatModel struct {
	mu           sync.Mutex
	systemPrompt string
}

func (m *dialogueChatModel) Stream(_ context.Context, req convports.ChatRequest) (convports.ChatStream, error) {
	m.mu.Lock()
	m.systemPrompt = req.SystemPrompt
	m.mu.Unlock()
	if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == convdomain.RoleTool {
		return &dialogueChatStream{chunks: []convports.ChatChunk{{TextDelta: "Hello.", FinishReason: convports.FinishStop}}}, nil
	}
	return &dialogueChatStream{chunks: []convports.ChatChunk{{
		ToolCalls: []convports.ToolCallDelta{{
			Index:          0,
			ID:             "call_1",
			Name:           "create_conversation",
			ArgumentsDelta: `{"title":"Fresh topic"}`,
		}},
		FinishReason: convports.FinishToolCalls,
	}}}, nil
}

func (m *dialogueChatModel) Close() error { return nil }

type dialogueChatFactory struct {
	model *dialogueChatModel
}

func (f *dialogueChatFactory) Build(context.Context, engines.ProfileID) (convports.ChatModel, error) {
	return f.model, nil
}

type dialogueProfiles struct{}

func (dialogueProfiles) ActiveModelProfile(context.Context) (convdomain.ModelProfile, error) {
	return convdomain.ModelProfile{
		LLMProfile:   "main",
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}, nil
}

func newTestDialogueAdapter(t *testing.T) (*dialogueAdapter, *conversationapp.Service, *dialogueMemStore, *dialogueChatModel) {
	t.Helper()
	store := newDialogueMemStore()
	model := &dialogueChatModel{}
	svc := conversationapp.NewService(
		store,
		&dialogueChatFactory{model: model},
		dialogueProfiles{},
		newToolExecutor(nil),
	)
	settingsSvc := newTestSettingsService(t, &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())})
	lilySvc := newLilyTestService(t, svc, settingsSvc, newTestDecisionFactory())
	return newDialogueAdapter(svc, lilySvc), svc, store, model
}

func TestMapDialogueEventKind(t *testing.T) {
	tests := []struct {
		in   conversationapp.ReplyEventKind
		want voiceports.DialogueEventKind
	}{
		{in: conversationapp.ReplyStarted, want: voiceports.DialogueStarted},
		{in: conversationapp.ReplyDelta, want: voiceports.DialogueDelta},
		{in: conversationapp.ReplyDone, want: voiceports.DialogueDone},
		{in: conversationapp.ReplyFailed, want: voiceports.DialogueFailed},
		{in: conversationapp.ReplyCancelled, want: voiceports.DialogueCancelled},
		{in: conversationapp.ReplyConversationCreated, want: voiceports.DialogueConversationCreated},
	}
	for _, tc := range tests {
		require.Equal(t, tc.want, mapDialogueEventKind(tc.in))
	}
}

type dialogueReplyStream struct {
	events []conversationapp.ReplyEvent
	idx    int
}

func (s *dialogueReplyStream) Recv() (conversationapp.ReplyEvent, error) {
	if s.idx >= len(s.events) {
		return conversationapp.ReplyEvent{}, io.EOF
	}
	ev := s.events[s.idx]
	s.idx++
	return ev, nil
}

func (s *dialogueReplyStream) Close() error { return nil }

func TestDialogueStreamSkipsReasoningAndToolEvents(t *testing.T) {
	msgID, err := convdomain.NewMessageID()
	require.NoError(t, err)
	source := &dialogueReplyStream{events: []conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: msgID},
		{Kind: conversationapp.ReplyReasoning, MessageID: msgID, Reasoning: "think"},
		{
			Kind:      conversationapp.ReplyToolCall,
			MessageID: msgID,
			ToolCall: &convdomain.ToolCallRecord{
				ID:     "call_1",
				Name:   "custom",
				Status: convdomain.ToolCallRunning,
			},
		},
		{
			Kind:                 conversationapp.ReplyConversationCreated,
			ConversationID:       "conv_dest",
			MessageID:            msgID,
			UserMessageIDs:       []convdomain.MessageID{"msg_user"},
			Title:                "Topic",
			OriginConversationID: "conv_origin",
			OriginDeleted:        true,
		},
		{Kind: conversationapp.ReplyDelta, MessageID: msgID, Delta: "Hi"},
		{Kind: conversationapp.ReplyDone, MessageID: msgID, Text: "Hi"},
	}}
	stream := &dialogueStream{stream: source}

	var events []voiceports.DialogueEvent
	for {
		ev, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		require.NoError(t, recvErr)
		events = append(events, ev)
	}
	require.Equal(t, []voiceports.DialogueEvent{
		{Kind: voiceports.DialogueStarted, MessageID: string(msgID)},
		{
			Kind:                 voiceports.DialogueConversationCreated,
			MessageID:            string(msgID),
			UserMessageIDs:       []string{"msg_user"},
			ConversationID:       "conv_dest",
			Title:                "Topic",
			OriginConversationID: "conv_origin",
			OriginDeleted:        true,
		},
		{Kind: voiceports.DialogueDelta, MessageID: string(msgID), Delta: "Hi"},
		{Kind: voiceports.DialogueDone, MessageID: string(msgID), Text: "Hi"},
	}, events)
}

func TestSettingsProfileProviderPreserveThinking(t *testing.T) {
	tests := []struct {
		name      string
		preserve  bool
		storeErr  error
		want      bool
		wantError string
	}{
		{name: "enabled", preserve: true, want: true},
		{name: "disabled", preserve: false, want: false},
		{
			name:      "read error wrapped",
			storeErr:  errors.New("load failed"),
			wantError: "bootstrap: preserve thinking preference: settings: load: load failed",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			restored, err := settingsdomain.RestoreSettings(
				convdomain.ModelProfile{},
				"stt-1", "tts-1", "decision-1", "", "",
				1, "", false, true, true, true, 15, 120, tc.preserve, "", "", time.Now(),
			)
			require.NoError(t, err)
			svc := newTestSettingsService(t, &fakeSettingsStore{settings: restored, err: tc.storeErr})
			provider := &settingsProfileProvider{settings: svc}

			got, err := provider.PreserveThinking(context.Background())
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

type blockingSettingsStore struct {
	mu       sync.Mutex
	settings settingsdomain.Settings
	started  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (s *blockingSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, nil
}

func (s *blockingSettingsStore) Save(ctx context.Context, settings settingsdomain.Settings) error {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = settings
	return nil
}

func TestSettingsProfileProviderPreserveThinkingDoesNotStallBehindSave(t *testing.T) {
	store := &blockingSettingsStore{
		settings: settingsdomain.NewSettings(time.Now()),
		started:  make(chan struct{}),
		release:  make(chan struct{}),
	}
	svc := settingsapp.New(
		store,
		&fakeProfileStore{catalog: baseBootstrapCatalog(t)},
		&fakeEngineCatalog{},
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	require.NoError(t, svc.Load(context.Background()))
	provider := &settingsProfileProvider{settings: svc}

	updateErr := make(chan error, 1)
	go func() {
		updateErr <- svc.UpdatePreserveThinking(context.Background(), false)
	}()
	select {
	case <-store.started:
	case <-time.After(time.Second):
		t.Fatal("update did not reach the store save")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	got, err := provider.PreserveThinking(ctx)
	require.NoError(t, err)
	require.True(t, got)

	close(store.release)
	require.NoError(t, <-updateErr)
	got, err = provider.PreserveThinking(context.Background())
	require.NoError(t, err)
	require.False(t, got)
}

func TestDialogueAdapter(t *testing.T) {
	ctx := context.Background()
	adapter, svc, _, model := newTestDialogueAdapter(t)
	conv, err := svc.CreateConversation(ctx, "Chat")
	require.NoError(t, err)
	convID := string(conv.ID())

	stream, err := adapter.SendMessages(ctx, convID, []string{"first", "second"}, "Be brief.")
	require.NoError(t, err)
	var events []voiceports.DialogueEvent
	for {
		ev, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		require.NoError(t, recvErr)
		events = append(events, ev)
	}
	require.Len(t, events, 4)
	require.Equal(t, voiceports.DialogueStarted, events[0].Kind)
	require.Equal(t, convID, events[0].ConversationID)
	require.NotEmpty(t, events[0].UserMessageIDs)
	require.Equal(t, voiceports.DialogueConversationCreated, events[1].Kind)
	move := events[1]
	require.NotEmpty(t, move.ConversationID)
	require.NotEqual(t, convID, move.ConversationID)
	require.Equal(t, "Fresh topic", move.Title)
	require.Equal(t, convID, move.OriginConversationID)
	require.True(t, move.OriginDeleted)
	require.Equal(t, events[0].MessageID, move.MessageID)
	require.Equal(t, events[0].UserMessageIDs, move.UserMessageIDs)
	require.Len(t, move.UserMessageIDs, 2)
	require.Equal(t, voiceports.DialogueDelta, events[2].Kind)
	require.Equal(t, "Hello.", events[2].Delta)
	require.Equal(t, move.ConversationID, events[2].ConversationID)
	require.Equal(t, voiceports.DialogueDone, events[3].Kind)
	require.Equal(t, "Hello.", events[3].Text)
	require.NotEmpty(t, events[3].MessageID)
	require.Equal(t, move.ConversationID, events[3].ConversationID)
	require.Equal(t, events[0].MessageID, events[3].MessageID)

	model.mu.Lock()
	require.Equal(t, "You are Lily.\n\nBe brief.", model.systemPrompt)
	model.mu.Unlock()

	// The single exchange moved out of the origin and deleted it.
	_, err = adapter.Messages(ctx, convID, 2)
	require.ErrorIs(t, err, voiceports.ErrDialogueNotFound)
	require.ErrorIs(t, err, convports.ErrNotFound)
	_, err = adapter.Messages(ctx, convID, 0)
	require.ErrorIs(t, err, voiceports.ErrDialogueNotFound)

	messages, err := adapter.Messages(ctx, move.ConversationID, 2)
	require.NoError(t, err)
	require.Equal(t, []voiceports.DialogueMessage{
		{Role: string(convdomain.RoleUser), Text: "second"},
		{Role: string(convdomain.RoleAssistant), Text: "Hello."},
	}, messages)

	messages, err = adapter.Messages(ctx, move.ConversationID, 3)
	require.NoError(t, err)
	require.Equal(t, []voiceports.DialogueMessage{
		{Role: string(convdomain.RoleUser), Text: "first"},
		{Role: string(convdomain.RoleUser), Text: "second"},
		{Role: string(convdomain.RoleAssistant), Text: "Hello."},
	}, messages)

	messages, err = adapter.Messages(ctx, move.ConversationID, 0)
	require.NoError(t, err)
	require.Empty(t, messages)

	unknown, err := convdomain.NewConversationID()
	require.NoError(t, err)
	_, err = adapter.Messages(ctx, string(unknown), 1)
	require.ErrorIs(t, err, voiceports.ErrDialogueNotFound)
	require.ErrorIs(t, err, convports.ErrNotFound)
	_, err = adapter.Messages(ctx, "not-an-id", 1)
	require.ErrorIs(t, err, voiceports.ErrDialogueNotFound)
	_, err = adapter.SendMessages(ctx, string(unknown), []string{"hi"}, "")
	require.ErrorIs(t, err, voiceports.ErrDialogueNotFound)
	_, err = adapter.SendMessages(ctx, "not-an-id", []string{"hi"}, "")
	require.ErrorIs(t, err, voiceports.ErrDialogueNotFound)
}
