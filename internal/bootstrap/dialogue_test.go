package bootstrap

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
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
	svc := conversationapp.NewService(store, &dialogueChatFactory{model: model}, dialogueProfiles{})
	return &dialogueAdapter{service: svc}, svc, store, model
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
	require.Equal(t, voiceports.DialogueConversationCreated, events[1].Kind)
	require.Equal(t, "Fresh topic", events[1].Title)
	require.NotEmpty(t, events[1].ConversationID)
	require.NotEqual(t, convID, events[1].ConversationID)
	require.Equal(t, voiceports.DialogueDelta, events[2].Kind)
	require.Equal(t, "Hello.", events[2].Delta)
	require.Equal(t, voiceports.DialogueDone, events[3].Kind)
	require.Equal(t, "Hello.", events[3].Text)
	require.NotEmpty(t, events[3].MessageID)
	require.Equal(t, events[0].MessageID, events[3].MessageID)

	model.mu.Lock()
	require.Contains(t, model.systemPrompt, "Be brief.")
	model.mu.Unlock()

	messages, err := adapter.Messages(ctx, convID, 2)
	require.NoError(t, err)
	require.Equal(t, []voiceports.DialogueMessage{
		{Role: string(convdomain.RoleUser), Text: "second"},
		{Role: string(convdomain.RoleAssistant), Text: "Hello."},
	}, messages)

	messages, err = adapter.Messages(ctx, convID, 3)
	require.NoError(t, err)
	require.Equal(t, []voiceports.DialogueMessage{
		{Role: string(convdomain.RoleUser), Text: "first"},
		{Role: string(convdomain.RoleUser), Text: "second"},
		{Role: string(convdomain.RoleAssistant), Text: "Hello."},
	}, messages)

	messages, err = adapter.Messages(ctx, convID, 0)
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
