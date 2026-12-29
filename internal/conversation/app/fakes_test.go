package app_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/tools"
)

type testToolResult = tools.Result[app.ReplyEvent]

type testToolExecutor struct {
	registry tools.Registry[app.ReplyEvent]
}

var _ ports.ToolExecutor[app.ReplyEvent] = (*testToolExecutor)(nil)

func newTestToolExecutor(custom tools.Registry[app.ReplyEvent]) *testToolExecutor {
	return &testToolExecutor{
		registry: tools.NewDefaultRegistry[app.ReplyEvent](custom),
	}
}

func newTestToolRegistry(elems ...tools.Tool[app.ReplyEvent]) tools.Registry[app.ReplyEvent] {
	return tools.NewRegistry[app.ReplyEvent](elems...)
}

func (e *testToolExecutor) Definitions() []ports.ToolDefinition {
	definitions := e.registry.Definitions()
	out := make([]ports.ToolDefinition, 0, len(definitions))
	for _, definition := range definitions {
		var metadata *domain.ActivityMetadata
		if definition.Metadata != nil {
			metadata = &domain.ActivityMetadata{
				Kind:  definition.Metadata.Kind,
				Label: definition.Metadata.Label,
				Icon:  definition.Metadata.Icon,
				Group: definition.Metadata.Group,
			}
		}
		out = append(out, ports.ToolDefinition{
			Name:        definition.Name,
			Description: definition.Description,
			Parameters:  definition.Parameters,
			Metadata:    metadata,
		})
	}
	return out
}

func (e *testToolExecutor) Execute(
	ctx context.Context,
	call ports.ToolCall,
	create ports.ToolCreateConversationFunc,
) ports.ToolResult[app.ReplyEvent] {
	var createFn tools.CreateConversationFunc
	if create != nil {
		createFn = func(ctx context.Context, title string) (string, error) {
			return create(ctx, title)
		}
	}
	result := tools.Execute(
		ctx,
		e.registry,
		tools.Call{ID: call.ID, Name: call.Name, Arguments: call.Arguments},
		createFn,
	)
	return ports.ToolResult[app.ReplyEvent]{
		Content: result.Content,
		IsError: result.IsError,
		Events:  result.Events,
	}
}

type fakeStore struct {
	mu               sync.Mutex
	convs            map[domain.ConversationID]*domain.Conversation
	saveErr          error
	saveHook         func(*domain.Conversation) error
	listErr          error
	getErr           map[domain.ConversationID]error
	getAnyErr        error
	moveHook         func(domain.ExchangeMove) error
	moveApplyThenErr error
	saves            int
	moves            int
}

func newFakeStore() *fakeStore {
	return &fakeStore{convs: map[domain.ConversationID]*domain.Conversation{}}
}

func (f *fakeStore) Get(_ context.Context, id domain.ConversationID) (*domain.Conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getAnyErr != nil {
		return nil, f.getAnyErr
	}
	if err := f.getErr[id]; err != nil {
		return nil, err
	}
	conv, ok := f.convs[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return copyConversation(conv)
}

func (f *fakeStore) MoveExchange(_ context.Context, move domain.ExchangeMove) error {
	origin := move.Origin()
	destination := move.Destination()
	if origin == nil || destination == nil {
		return errors.New("fake store: invalid exchange move")
	}
	f.mu.Lock()
	hook := f.moveHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(move); err != nil {
			return err
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	stored, ok := f.convs[origin.ID()]
	if !ok {
		return ports.ErrNotFound
	}
	retained := origin.Messages()
	moved := destination.Messages()
	actual := stored.Messages()
	if len(actual) != len(retained)+len(moved) {
		return ports.ErrExchangeConflict
	}
	for i := range retained {
		if actual[i].ID() != retained[i].ID() || actual[i].Role() != retained[i].Role() {
			return ports.ErrExchangeConflict
		}
	}
	for i := range moved {
		got := actual[len(retained)+i]
		if got.ID() != moved[i].ID() || got.Role() != moved[i].Role() {
			return ports.ErrExchangeConflict
		}
	}
	if _, exists := f.convs[destination.ID()]; exists {
		return ports.ErrExchangeConflict
	}
	if move.DeleteOrigin() {
		delete(f.convs, origin.ID())
	} else {
		cp, err := copyConversation(origin)
		if err != nil {
			return err
		}
		f.convs[origin.ID()] = cp
	}
	cp, err := copyConversation(destination)
	if err != nil {
		return err
	}
	f.convs[destination.ID()] = cp
	f.moves++
	if f.moveApplyThenErr != nil {
		err := f.moveApplyThenErr
		f.moveApplyThenErr = nil
		return err
	}
	return nil
}

func (f *fakeStore) setMoveHook(hook func(domain.ExchangeMove) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moveHook = hook
}

func (f *fakeStore) setMoveApplyThenErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moveApplyThenErr = err
}

func (f *fakeStore) setGetAnyErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getAnyErr = err
}

func (f *fakeStore) moveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.moves
}

func (f *fakeStore) Save(_ context.Context, c *domain.Conversation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves++
	if f.saveHook != nil {
		if err := f.saveHook(c); err != nil {
			return err
		}
	}
	if f.saveErr != nil {
		return f.saveErr
	}
	stored, err := copyConversation(c)
	if err != nil {
		return err
	}
	f.convs[c.ID()] = stored
	return nil
}

func (f *fakeStore) setSaveErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveErr = err
}

func (f *fakeStore) setSaveHook(hook func(*domain.Conversation) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveHook = hook
}

func (f *fakeStore) setListErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
}

func (f *fakeStore) setGetErr(id domain.ConversationID, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr == nil {
		f.getErr = map[domain.ConversationID]error{}
	}
	f.getErr[id] = err
}

func (f *fakeStore) saveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saves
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

var _ ports.ConversationRepository = (*fakeStore)(nil)

func (f *fakeStore) List(_ context.Context) ([]ports.ConversationSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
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

type contextAwareStream interface {
	setContext(ctx context.Context)
}

func (f *fakeChatModel) Stream(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var (
		stream ports.ChatStream
		err    error
	)
	if f.streamFn != nil {
		stream, err = f.streamFn(ctx, req)
	} else {
		stream, err = newScriptedStream(), nil
	}
	if err == nil {
		if aware, ok := stream.(contextAwareStream); ok {
			aware.setContext(ctx)
		}
	}
	return stream, err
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
	mu     sync.Mutex
	ctx    context.Context
	chunks []ports.ChatChunk
	err    error
	idx    int
	closed bool
}

func newScriptedStream() *scriptedStream {
	return &scriptedStream{}
}

var _ contextAwareStream = (*scriptedStream)(nil)

func (s *scriptedStream) setContext(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
}

func (s *scriptedStream) Recv() (ports.ChatChunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil && s.ctx.Err() != nil {
		return ports.ChatChunk{}, s.ctx.Err()
	}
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
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *scriptedStream) wasClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func testComposeSystemPrompt(directive string) func(basePrompt string) string {
	return func(basePrompt string) string {
		directive = strings.TrimSpace(directive)
		if directive == "" {
			return basePrompt
		}
		basePrompt = strings.TrimSpace(basePrompt)
		if basePrompt == "" {
			return directive
		}
		return basePrompt + "\n\n" + directive
	}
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

type fakeTool struct {
	mu         sync.Mutex
	definition ports.ToolDefinition
	metadata   *tools.SemanticMetadata
	calls      []ports.ToolCall
	execute    func(ctx context.Context, call ports.ToolCall) (testToolResult, error)
}

var _ tools.Tool[app.ReplyEvent] = (*fakeTool)(nil)

func (t *fakeTool) Definition() tools.Definition {
	return tools.Definition{
		Name:        t.definition.Name,
		Description: t.definition.Description,
		Parameters:  t.definition.Parameters,
		Metadata:    t.metadata,
	}
}

func (t *fakeTool) Execute(ctx context.Context, call tools.Call) (tools.Result[app.ReplyEvent], error) {
	portCall := ports.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments}
	t.mu.Lock()
	t.calls = append(t.calls, portCall)
	fn := t.execute
	t.mu.Unlock()
	if fn != nil {
		return fn(ctx, portCall)
	}
	return testToolResult{Content: `{"ok":true}`}, nil
}

func (t *fakeTool) recordedCalls() []ports.ToolCall {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]ports.ToolCall, len(t.calls))
	copy(out, t.calls)
	return out
}

// cancelThenEOFStream emits one chunk, then waits for the trigger and ends
// the stream; the test cancels the turn before releasing the trigger.
type cancelThenEOFStream struct {
	mu      sync.Mutex
	ctx     context.Context
	chunk   ports.ChatChunk
	sent    bool
	trigger <-chan struct{}
	closed  bool
}

var _ contextAwareStream = (*cancelThenEOFStream)(nil)

func (s *cancelThenEOFStream) setContext(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
}

func (s *cancelThenEOFStream) Recv() (ports.ChatChunk, error) {
	s.mu.Lock()
	if s.ctx != nil && s.ctx.Err() != nil {
		ctxErr := s.ctx.Err()
		s.mu.Unlock()
		return ports.ChatChunk{}, ctxErr
	}
	if !s.sent {
		s.sent = true
		chunk := s.chunk
		s.mu.Unlock()
		return chunk, nil
	}
	s.mu.Unlock()
	<-s.trigger
	return ports.ChatChunk{}, io.EOF
}

func (s *cancelThenEOFStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *cancelThenEOFStream) wasClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func scriptedToolCallChunk(id, name, arguments string, finish ports.FinishReason) ports.ChatChunk {
	return ports.ChatChunk{
		ToolCalls: []ports.ToolCallDelta{{
			Index:          0,
			ID:             id,
			Name:           name,
			ArgumentsDelta: arguments,
		}},
		FinishReason: finish,
	}
}

func newRequestsRecorder(rounds ...[]ports.ChatChunk) (*fakeChatModel, *[]ports.ChatRequest) {
	requests := &[]ports.ChatRequest{}
	next := 0
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		*requests = append(*requests, req)
		if next >= len(rounds) {
			return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}}}, nil
		}
		chunks := rounds[next]
		next++
		return &scriptedStream{chunks: chunks}, nil
	}}
	return model, requests
}
