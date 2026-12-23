package app_test

import (
	"context"
	"io"
	"sync"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

type fakeStore struct {
	mu    sync.Mutex
	convs map[domain.ConversationID]*domain.Conversation
}

func newFakeStore() *fakeStore {
	return &fakeStore{convs: map[domain.ConversationID]*domain.Conversation{}}
}

func (f *fakeStore) Get(_ context.Context, id domain.ConversationID) (*domain.Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	conv, ok := f.convs[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return copyConversation(conv)
}

func (f *fakeStore) Save(_ context.Context, c *domain.Conversation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.convs[c.ID()] = c
	return nil
}

func (f *fakeStore) Delete(_ context.Context, id domain.ConversationID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.convs[id]; !ok {
		return ports.ErrNotFound
	}
	delete(f.convs, id)
	return nil
}

func (f *fakeStore) List(_ context.Context) ([]ports.ConversationSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ports.ConversationSummary, 0, len(f.convs))
	for _, conv := range f.convs {
		out = append(out, ports.ConversationSummary{
			ID:        conv.ID(),
			Title:     conv.Title(),
			UpdatedAt: conv.UpdatedAt(),
		})
	}
	return out, nil
}

func copyConversation(conv *domain.Conversation) (*domain.Conversation, error) {
	return domain.RestoreConversation(conv.ID(), conv.Title(), conv.CreatedAt(), conv.UpdatedAt(), conv.Messages())
}

type fakeChatModel struct {
	mu       sync.Mutex
	closed   int
	streamFn func(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error)
}

func (f *fakeChatModel) Stream(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.streamFn != nil {
		return f.streamFn(ctx, req)
	}
	return newScriptedStream(), nil
}

func (f *fakeChatModel) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}

func (f *fakeChatModel) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

type fakeChatFactory struct {
	model    ports.ChatModel
	buildErr error
	lastID   engines.ProfileID
}

func (f *fakeChatFactory) Build(_ context.Context, profileID engines.ProfileID) (ports.ChatModel, error) {
	if f.buildErr != nil {
		return nil, f.buildErr
	}
	f.lastID = profileID
	if f.model == nil {
		f.model = &fakeChatModel{}
	}
	return f.model, nil
}

type scriptedStream struct {
	chunks []ports.ChatChunk
	err    error
	idx    int
	closed bool
}

func newScriptedStream() *scriptedStream {
	return &scriptedStream{}
}

func (s *scriptedStream) Recv() (ports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		if s.err != nil {
			return ports.ChatChunk{}, s.err
		}
		return ports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}

func (s *scriptedStream) Close() error {
	s.closed = true
	return nil
}

type staticProfileProvider struct {
	profile domain.ModelProfile
	err     error
}

func (p staticProfileProvider) ActiveModelProfile(_ context.Context) (domain.ModelProfile, error) {
	if p.err != nil {
		return domain.ModelProfile{}, p.err
	}
	return p.profile, nil
}

func testProfile() domain.ModelProfile {
	return domain.ModelProfile{
		LLMProfile:   engines.ProfileID("openai-main"),
		SystemPrompt: "You are Lily.",
		Params:       domain.DefaultGenerationParams(),
	}
}
