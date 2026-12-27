package app

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
)

type memStore struct {
	mu    sync.Mutex
	convs map[domain.ConversationID]*domain.Conversation
}

func newMemStore() *memStore {
	return &memStore{convs: map[domain.ConversationID]*domain.Conversation{}}
}

func cloneConversation(c *domain.Conversation) (*domain.Conversation, error) {
	return domain.RestoreConversation(c.ID(), c.Title(), c.CreatedAt(), c.UpdatedAt(), c.Messages())
}

func (s *memStore) Get(_ context.Context, id domain.ConversationID) (*domain.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv, ok := s.convs[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return cloneConversation(conv)
}

func (s *memStore) Save(_ context.Context, c *domain.Conversation) error {
	cp, err := cloneConversation(c)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.convs[c.ID()] = cp
	return nil
}

func (s *memStore) Delete(_ context.Context, id domain.ConversationID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.convs, id)
	return nil
}

func (s *memStore) MoveExchange(_ context.Context, move domain.ExchangeMove) error {
	origin := move.Origin()
	destination := move.Destination()
	if origin == nil || destination == nil {
		return ports.ErrExchangeConflict
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.convs[origin.ID()]; !ok {
		return ports.ErrNotFound
	}
	if _, exists := s.convs[destination.ID()]; exists {
		return ports.ErrExchangeConflict
	}
	if move.DeleteOrigin() {
		delete(s.convs, origin.ID())
	} else {
		cp, err := cloneConversation(origin)
		if err != nil {
			return err
		}
		s.convs[origin.ID()] = cp
	}
	cp, err := cloneConversation(destination)
	if err != nil {
		return err
	}
	s.convs[destination.ID()] = cp
	return nil
}

func (s *memStore) List(context.Context) ([]ports.ConversationSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ports.ConversationSummary, 0, len(s.convs))
	for _, conv := range s.convs {
		out = append(out, ports.ConversationSummary{ID: conv.ID(), Title: conv.Title(), UpdatedAt: conv.UpdatedAt()})
	}
	return out, nil
}

type memProfile struct{}

func (memProfile) ActiveModelProfile(context.Context) (domain.ModelProfile, error) {
	return domain.ModelProfile{
		LLMProfile:   "main",
		SystemPrompt: "You are Lily.",
		Params:       domain.DefaultGenerationParams(),
	}, nil
}

type memStream struct {
	chunks []ports.ChatChunk
	idx    int
}

func (s *memStream) Recv() (ports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return ports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}

func (s *memStream) Close() error { return nil }

type memModel struct{}

func (memModel) Stream(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
	if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == domain.RoleTool {
		return &memStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
	}
	return &memStream{chunks: []ports.ChatChunk{{
		ToolCalls: []ports.ToolCallDelta{{
			Index:          0,
			ID:             "call_1",
			Name:           createConversationToolName,
			ArgumentsDelta: `{"title":"Created"}`,
		}},
		FinishReason: ports.FinishToolCalls,
	}}}, nil
}

func (memModel) Close() error { return nil }

type memFactory struct{}

func (memFactory) Build(context.Context, engines.ProfileID) (ports.ChatModel, error) {
	return memModel{}, nil
}

type memTool struct {
	name string
}

func (t memTool) Definition() ports.ToolDefinition {
	return ports.ToolDefinition{Name: t.name}
}

func (t memTool) Execute(context.Context, ports.ToolCall) (ToolResult, error) {
	return ToolResult{Content: `{"ok":true}`}, nil
}

func TestToolRegistryCreatedOnce(t *testing.T) {
	tests := []struct {
		name      string
		withTools bool
	}{
		{name: "builtin registry"},
		{name: "with tools overlay", withTools: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemStore()
			opts := []Option{WithClock(time.Now)}
			if tc.withTools {
				opts = append(opts, WithTools(NewToolRegistry(memTool{name: "custom"})))
			}
			svc := NewService(store, memFactory{}, memProfile{}, opts...)
			registry := svc.tools
			tool, ok := registry.Lookup(createConversationToolName)
			require.True(t, ok)
			if tc.withTools {
				customTool, ok := registry.Lookup("custom")
				require.True(t, ok)
				require.Equal(t, "custom", customTool.Definition().Name)
			}

			const conversations = 4
			ids := make([]domain.ConversationID, 0, conversations)
			for range conversations {
				id, err := domain.NewConversationID()
				require.NoError(t, err)
				conv, err := domain.NewConversation(id, "Chat", time.Now())
				require.NoError(t, err)
				require.NoError(t, store.Save(context.Background(), conv))
				ids = append(ids, id)
			}

			var wg sync.WaitGroup
			errs := make(chan error, conversations)
			for _, id := range ids {
				wg.Add(1)
				go func(id domain.ConversationID) {
					defer wg.Done()
					stream, err := svc.SendMessage(context.Background(), SendMessageCommand{ConversationID: id, Text: "hi"})
					if err != nil {
						errs <- err
						return
					}
					var created bool
					for {
						ev, recvErr := stream.Recv()
						if recvErr == io.EOF {
							break
						}
						if recvErr != nil {
							errs <- recvErr
							return
						}
						if ev.Kind == ReplyConversationCreated {
							created = true
						}
					}
					if !created {
						errs <- io.ErrUnexpectedEOF
					}
				}(id)
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}

			require.True(t, svc.tools == registry, "tool registry must not be recreated per turn")
			again, ok := svc.tools.Lookup(createConversationToolName)
			require.True(t, ok)
			require.Same(t, tool, again)
			if tc.withTools {
				customAgain, ok := svc.tools.Lookup("custom")
				require.True(t, ok)
				require.Equal(t, memTool{name: "custom"}, customAgain)
			}
			summaries, err := store.List(context.Background())
			require.NoError(t, err)
			// Every origin held only the moved exchange and was auto-deleted.
			require.Len(t, summaries, conversations)
		})
	}
}
