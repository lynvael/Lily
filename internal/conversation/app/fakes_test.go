package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/tools"
)

type memMessage struct {
	seq     int64
	message domain.Message
}

type memRepo struct {
	mu sync.Mutex

	messages    []memMessage
	nextSeq     int64
	activeID    domain.MessageID
	beginCalls  int
	appendCalls int
	cpCalls     int
	finCalls    int
	recCalls    int

	beginErr          error
	appendErr         error
	checkpointHook    func(domain.Reply) error
	finalizeHook      func(domain.Reply) error
	failFinalizeTimes int
	failCheckpoint    error
	recoverErr        error
	latestStats       *domain.ReplyStats
	lastReplyStats    *domain.ReplyStats

	contextPages   map[int64]ports.ContextPage
	contextCalls   int
	contextQueries []ports.ContextQuery
	readHistoryFn  func(ports.HistoryPageQuery) (ports.HistoryPage, error)
	historyQueries []ports.HistoryPageQuery
	lastTailLimit  int
}

func newMemRepo() *memRepo { return &memRepo{contextPages: map[int64]ports.ContextPage{}} }

func (r *memRepo) active() domain.MessageID {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.activeID
}

func (r *memRepo) snapshotMessages() []memMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]memMessage(nil), r.messages...)
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

func (r *memRepo) setCheckpointHook(hook func(domain.Reply) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkpointHook = hook
}

func (r *memRepo) setFinalizeHook(hook func(domain.Reply) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finalizeHook = hook
}

func (r *memRepo) setRecoverErr(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recoverErr = err
}

func (r *memRepo) setReadHistoryFn(fn func(ports.HistoryPageQuery) (ports.HistoryPage, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.readHistoryFn = fn
}

func (r *memRepo) BeginTurn(_ context.Context, turn domain.Turn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.beginCalls++
	if r.beginErr != nil {
		return r.beginErr
	}
	if r.activeID != "" {
		return domain.ErrGenerationInProgress
	}
	for _, m := range turn.UserMessages {
		r.nextSeq++
		r.messages = append(r.messages, memMessage{seq: r.nextSeq, message: m})
	}
	r.nextSeq++
	r.messages = append(r.messages, memMessage{seq: r.nextSeq, message: turn.Reply.Message()})
	r.activeID = turn.Reply.ID()
	return nil
}

func (r *memRepo) AppendUserMessages(_ context.Context, messages []domain.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendCalls++
	if r.appendErr != nil {
		return r.appendErr
	}
	if r.activeID != "" {
		return domain.ErrGenerationInProgress
	}
	for _, m := range messages {
		r.nextSeq++
		r.messages = append(r.messages, memMessage{seq: r.nextSeq, message: m})
	}
	return nil
}

func (r *memRepo) CheckpointReply(_ context.Context, reply domain.Reply) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cpCalls++
	if r.failCheckpoint != nil {
		return r.failCheckpoint
	}
	if r.checkpointHook != nil {
		if err := r.checkpointHook(reply); err != nil {
			return err
		}
	}
	if r.activeID != reply.ID() {
		return ports.ErrStaleReply
	}
	if !r.updateReplyLocked(reply.Message()) {
		return ports.ErrStaleReply
	}
	return nil
}

func (r *memRepo) FinalizeReply(_ context.Context, reply domain.Reply) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finCalls++
	if r.failFinalizeTimes > 0 {
		r.failFinalizeTimes--
		return errors.New("finalize failed")
	}
	if r.finalizeHook != nil {
		if err := r.finalizeHook(reply); err != nil {
			return err
		}
	}
	if r.activeID != "" && r.activeID != reply.ID() {
		return ports.ErrStaleReply
	}
	if !r.updateReplyLocked(reply.Message()) {
		return ports.ErrStaleReply
	}
	r.lastReplyStats = reply.Stats()
	if reply.Stats() != nil {
		r.latestStats = reply.Stats()
	}
	if r.activeID == reply.ID() {
		r.activeID = ""
	}
	return nil
}

func (r *memRepo) updateReplyLocked(msg domain.Message) bool {
	for i := range r.messages {
		if r.messages[i].message.ID() == msg.ID() {
			r.messages[i].message = msg
			return true
		}
	}
	return false
}

func (r *memRepo) RecoverInterrupted(_ context.Context, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recCalls++
	if r.recoverErr != nil {
		return r.recoverErr
	}
	r.activeID = ""
	for i := range r.messages {
		m := r.messages[i].message
		if m.Status() != domain.MessagePending && m.Status() != domain.MessageStreaming {
			continue
		}
		calls := m.ToolCalls()
		for j := range calls {
			if calls[j].Status == domain.ToolCallRunning {
				calls[j].Status = domain.ToolCallFailed
				calls[j].IsError = true
				calls[j].Duration = 0
			}
		}
		activity := m.Activity()
		if activity != nil {
			for j := range activity.Rounds {
				if activity.Rounds[j].Boundary == domain.ActivityBoundaryOpen {
					activity.Rounds[j].Boundary = domain.ActivityBoundaryFailed
				}
			}
		}
		fixed, err := domain.RestoreMessage(
			m.ID(),
			m.Role(),
			m.Text(),
			domain.MessageFailed,
			m.CreatedAt(),
			now,
			domain.RestoredArtifacts{
				Reasoning: m.Reasoning(),
				ToolCalls: calls,
				Activity:  activity,
			},
			nil,
		)
		if err != nil {
			return err
		}
		r.messages[i].message = fixed
	}
	return nil
}

func (r *memRepo) ReadHistory(_ context.Context, query ports.HistoryPageQuery) (ports.HistoryPage, error) {
	r.mu.Lock()
	fn := r.readHistoryFn
	r.historyQueries = append(r.historyQueries, query)
	r.mu.Unlock()
	if fn != nil {
		return fn(query)
	}
	var cursor int64
	if query.Cursor != "" {
		parsed, err := strconv.ParseInt(query.Cursor, 10, 64)
		if err != nil || parsed <= 0 {
			return ports.HistoryPage{}, ports.ErrInvalidCursor
		}
		cursor = parsed
	}
	msgs := r.snapshotMessages()
	out := ports.HistoryPage{Messages: []ports.HistoryMessage{}}
	if len(msgs) == 0 {
		return out, nil
	}
	limit := query.Limit
	if limit <= 0 {
		limit = ports.DefaultHistoryLimit
	}
	var start, end int
	switch {
	case query.Cursor == "":
		start = len(msgs) - limit
		if start < 0 {
			start = 0
		}
		end = len(msgs)
	case query.Direction == ports.PageNewer:
		start = len(msgs)
		for i, m := range msgs {
			if m.seq > cursor {
				start = i
				break
			}
		}
		end = start + limit
		if end > len(msgs) {
			end = len(msgs)
		}
	default:
		end = 0
		for i, m := range msgs {
			if m.seq >= cursor {
				end = i
				break
			}
		}
		start = end - limit
		if start < 0 {
			start = 0
		}
	}
	for _, m := range msgs[start:end] {
		out.Messages = append(out.Messages, ports.HistoryMessage{Seq: m.seq, Message: m.message})
	}
	if len(out.Messages) > 0 {
		if start > 0 {
			out.OlderCursor = strconv.FormatInt(out.Messages[0].Seq, 10)
		}
		if end < len(msgs) {
			out.NewerCursor = strconv.FormatInt(out.Messages[len(out.Messages)-1].Seq, 10)
		}
	}
	return out, nil
}

type contextRow struct {
	seq       int64
	role      domain.Role
	text      string
	reasoning string
}

func (r *memRepo) ContextGroups(_ context.Context, query ports.ContextQuery) (ports.ContextPage, error) {
	r.mu.Lock()
	r.contextCalls++
	r.contextQueries = append(r.contextQueries, query)
	if page, ok := r.contextPages[query.BeforeSeq]; ok {
		r.mu.Unlock()
		return page, nil
	}
	raw := make([]memMessage, 0, len(r.messages))
	for _, m := range r.messages {
		if query.BeforeSeq != 0 && m.seq >= query.BeforeSeq {
			continue
		}
		msg := m.message
		if msg.Role() != domain.RoleUser && msg.Role() != domain.RoleAssistant {
			continue
		}
		if msg.Status() != domain.MessageCompleted {
			continue
		}
		raw = append(raw, m)
	}
	r.mu.Unlock()
	sort.Slice(raw, func(i, j int) bool { return raw[i].seq > raw[j].seq })

	limit := query.Limit
	if limit <= 0 {
		limit = ports.DefaultContextGroupLimit
	}
	groupsRev := make([]ports.ContextGroup, 0, limit)
	current := make([]contextRow, 0)
	youngerRole := domain.Role("")
	hasMore := false
	build := func(rows []contextRow) ports.ContextGroup {
		group := ports.ContextGroup{
			Seq:      rows[len(rows)-1].seq,
			Messages: make([]ports.ContextMessage, 0, len(rows)),
		}
		for i := len(rows) - 1; i >= 0; i-- {
			row := rows[i]
			msg := ports.ContextMessage{Role: row.role, Text: row.text}
			if query.PreserveThinking && row.role == domain.RoleAssistant {
				msg.Reasoning = row.reasoning
			}
			group.Messages = append(group.Messages, msg)
		}
		return group
	}
	for _, item := range raw {
		msg := item.message
		role := msg.Role()
		if len(current) > 0 && role == domain.RoleAssistant && youngerRole == domain.RoleUser {
			groupsRev = append(groupsRev, build(current))
			if len(groupsRev) == limit {
				hasMore = true
				break
			}
			current = current[:0]
		}
		current = append(current, contextRow{
			seq:       item.seq,
			role:      role,
			text:      msg.Text(),
			reasoning: msg.Reasoning(),
		})
		youngerRole = role
	}
	if !hasMore && len(current) > 0 {
		if len(groupsRev) >= limit {
			hasMore = true
		} else {
			groupsRev = append(groupsRev, build(current))
		}
	}
	return ports.ContextPage{Groups: groupsRev, HasMore: hasMore}, nil
}

func (r *memRepo) ReadTail(_ context.Context, limit int) ([]ports.RecentMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastTailLimit = limit
	msgs := r.messages
	if limit > len(msgs) {
		limit = len(msgs)
	}
	if limit <= 0 {
		return []ports.RecentMessage{}, nil
	}
	start := len(msgs) - limit
	out := make([]ports.RecentMessage, 0, limit)
	for _, m := range msgs[start:] {
		out = append(out, ports.RecentMessage{Role: m.message.Role(), Text: m.message.Text()})
	}
	return out, nil
}

func (r *memRepo) LatestAssistantStats(context.Context) (*domain.ReplyStats, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.latestStats, nil
}

type fakeChatModel struct {
	mu        sync.Mutex
	rounds    [][]ports.ChatChunk
	requests  []ports.ChatRequest
	closed    bool
	closeCnt  int
	window    int
	modelName string
	streamErr error
	streamFn  func(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error)
}

func (m *fakeChatModel) ContextWindowTokens() int { return m.window }
func (m *fakeChatModel) ModelName() string {
	if m.modelName == "" {
		return "fake-model"
	}
	return m.modelName
}
func (m *fakeChatModel) Close() error {
	m.mu.Lock()
	m.closed = true
	m.closeCnt++
	m.mu.Unlock()
	return nil
}
func (m *fakeChatModel) Stream(ctx context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
	m.mu.Lock()
	m.requests = append(m.requests, req)
	fn := m.streamFn
	err := m.streamErr
	var round []ports.ChatChunk
	if fn == nil && err == nil {
		if len(m.rounds) > 0 {
			round = m.rounds[0]
			m.rounds = m.rounds[1:]
		} else {
			round = []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}
		}
	}
	m.mu.Unlock()
	if fn != nil {
		stream, callErr := fn(ctx, req)
		setStreamContext(stream, ctx)
		return stream, callErr
	}
	if err != nil {
		return nil, err
	}
	stream := &scriptedStream{chunks: append([]ports.ChatChunk(nil), round...)}
	stream.setContext(ctx)
	return stream, nil
}
func (m *fakeChatModel) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}
func (m *fakeChatModel) closeCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeCnt
}
func (m *fakeChatModel) requestLog() []ports.ChatRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ports.ChatRequest, len(m.requests))
	copy(out, m.requests)
	return out
}

type contextAwareStream interface {
	setContext(ctx context.Context)
}

func setStreamContext(stream ports.ChatStream, ctx context.Context) {
	if aware, ok := stream.(contextAwareStream); ok {
		aware.setContext(ctx)
	}
}

type scriptedStream struct {
	mu     sync.Mutex
	ctx    context.Context
	chunks []ports.ChatChunk
	err    error
	idx    int
	closed bool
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

type fakeModelFactory struct {
	mu      sync.Mutex
	model   ports.ChatModel
	err     error
	build   int
	lastID  engines.ProfileID
	lastErr error
}

func (f *fakeModelFactory) Build(_ context.Context, profileID engines.ProfileID) (ports.ChatModel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.build++
	f.lastID = profileID
	if f.err != nil {
		f.lastErr = f.err
		return nil, f.err
	}
	if f.model == nil {
		f.model = &fakeChatModel{}
	}
	return f.model, nil
}

type profileProvider struct {
	profile domain.ModelProfile
	err     error
}

func (p *profileProvider) ActiveModelProfile(context.Context) (domain.ModelProfile, error) {
	return p.profile, p.err
}

type fakeReplyPreferences struct {
	mu       sync.Mutex
	preserve bool
	err      error
	calls    atomic.Int32
}

func (f *fakeReplyPreferences) PreserveThinking(context.Context) (bool, error) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	return f.preserve, nil
}
func (f *fakeReplyPreferences) setPreserve(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preserve = v
}

type fakeToolExecutor struct {
	defs   []ports.ToolDefinition
	calls  []ports.ToolCall
	result map[string]ports.ToolResult[app.ReplyEvent]
}

func (t *fakeToolExecutor) Definitions() []ports.ToolDefinition { return t.defs }
func (t *fakeToolExecutor) Execute(_ context.Context, call ports.ToolCall) ports.ToolResult[app.ReplyEvent] {
	t.calls = append(t.calls, call)
	if res, ok := t.result[call.Name]; ok {
		return res
	}
	return ports.ToolResult[app.ReplyEvent]{Content: `{"ok":true}`}
}

type testToolResult = tools.Result[app.ReplyEvent]

type testToolExecutor struct {
	registry tools.Registry[app.ReplyEvent]
}

var _ ports.ToolExecutor[app.ReplyEvent] = (*testToolExecutor)(nil)

func newTestToolExecutor(custom tools.Registry[app.ReplyEvent]) *testToolExecutor {
	if custom == nil {
		custom = tools.NewRegistry[app.ReplyEvent]()
	}
	return &testToolExecutor{registry: custom}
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
func (e *testToolExecutor) Execute(ctx context.Context, call ports.ToolCall) ports.ToolResult[app.ReplyEvent] {
	result := tools.Execute(ctx, e.registry, tools.Call{
		ID:        call.ID,
		Name:      call.Name,
		Arguments: call.Arguments,
	})
	return ports.ToolResult[app.ReplyEvent]{
		Content: result.Content,
		IsError: result.IsError,
		Events:  result.Events,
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

func collect(stream app.ReplyStream) []app.ReplyEvent {
	var out []app.ReplyEvent
	for {
		ev, err := stream.Recv()
		if err != nil {
			return out
		}
		out = append(out, ev)
	}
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

type recordedUsageCall struct {
	messageID domain.MessageID
	entries   []ports.UsageEntry
}

type recordingUsage struct {
	mu          sync.Mutex
	entries     []ports.UsageEntry
	ids         []domain.MessageID
	calls       []recordedUsageCall
	err         error
	hasDeadline bool
}

func (u *recordingUsage) RecordUsage(ctx context.Context, id domain.MessageID, entries []ports.UsageEntry) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, u.hasDeadline = ctx.Deadline()
	u.ids = append(u.ids, id)
	u.entries = append(u.entries, entries...)
	copied := make([]ports.UsageEntry, len(entries))
	copy(copied, entries)
	u.calls = append(u.calls, recordedUsageCall{messageID: id, entries: copied})
	return u.err
}

func (u *recordingUsage) snapshot() []recordedUsageCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make([]recordedUsageCall, len(u.calls))
	copy(out, u.calls)
	return out
}

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func testProfile() domain.ModelProfile {
	return domain.ModelProfile{
		LLMProfile:   "llm-1",
		SystemPrompt: "You are Lily.",
		Params:       domain.DefaultGenerationParams(),
	}
}

func testService(repo *memRepo, model *fakeChatModel, pp *profileProvider, tools ports.ToolExecutor[app.ReplyEvent], opts ...app.Option) *app.Service {
	factory := &fakeModelFactory{model: model}
	all := []app.Option{app.WithLogger(slog.New(slog.DiscardHandler))}
	all = append(all, opts...)
	return app.NewService(repo, factory, pp, tools, all...)
}

var errFake = errors.New("fake failure")
var _ = time.Now

func fixedTestTime() time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
}

func steppingClock(step time.Duration) func() time.Time {
	now := fixedTestTime()
	return func() time.Time {
		now = now.Add(step)
		return now
	}
}

func setup(t *testing.T, model ports.ChatModel) (*app.Service, *memRepo, *fakeModelFactory) {
	t.Helper()
	return setupWithOptions(t, model)
}

func setupWithOptions(t *testing.T, model ports.ChatModel, opts ...app.Option) (*app.Service, *memRepo, *fakeModelFactory) {
	t.Helper()
	return setupWithTools(t, model, nil, opts...)
}

func setupWithTools(
	t *testing.T,
	model ports.ChatModel,
	custom tools.Registry[app.ReplyEvent],
	opts ...app.Option,
) (*app.Service, *memRepo, *fakeModelFactory) {
	t.Helper()
	repo := newMemRepo()
	factory := &fakeModelFactory{model: model}
	profiles := &profileProvider{profile: testProfile()}
	all := []app.Option{app.WithClock(fixedTestTime)}
	all = append(all, opts...)
	var executor ports.ToolExecutor[app.ReplyEvent] = newTestToolExecutor(custom)
	svc := app.NewService(repo, factory, profiles, executor, all...)
	return svc, repo, factory
}

type scriptedRound struct {
	chunks []ports.ChatChunk
	err    error
}

func newRoundsModel(rounds ...scriptedRound) (*fakeChatModel, *[]ports.ChatRequest) {
	requests := &[]ports.ChatRequest{}
	model := &fakeChatModel{streamFn: func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
		*requests = append(*requests, req)
		index := len(*requests) - 1
		if index >= len(rounds) {
			return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "done", FinishReason: ports.FinishStop}}}, nil
		}
		round := rounds[index]
		return &scriptedStream{chunks: round.chunks, err: round.err}, nil
	}}
	return model, requests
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

func customTool(result string) *fakeTool {
	return &fakeTool{
		definition: ports.ToolDefinition{
			Name:       "custom",
			Parameters: []byte(`{"type":"object"}`),
		},
		execute: func(context.Context, ports.ToolCall) (testToolResult, error) {
			return testToolResult{Content: result}, nil
		},
	}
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

type blockingStream struct {
	ctx     context.Context
	started chan struct{}
	release chan struct{}
	once    sync.Once
	done    bool
}

func newBlockingStream(ctx context.Context) *blockingStream {
	return &blockingStream{ctx: ctx}
}

func (s *blockingStream) Recv() (ports.ChatChunk, error) {
	if s.started != nil {
		s.once.Do(func() {
			select {
			case s.started <- struct{}{}:
			default:
			}
		})
	}
	if s.release != nil {
		select {
		case <-s.ctx.Done():
			return ports.ChatChunk{}, s.ctx.Err()
		case <-s.release:
			if !s.done {
				s.done = true
				return ports.ChatChunk{TextDelta: "done", FinishReason: ports.FinishStop}, nil
			}
			return ports.ChatChunk{}, io.EOF
		}
	}
	<-s.ctx.Done()
	return ports.ChatChunk{}, s.ctx.Err()
}
func (s *blockingStream) Close() error { return nil }

type releaseStream struct {
	release <-chan struct{}
	started chan<- struct{}
	once    sync.Once
}

func (s *releaseStream) Recv() (ports.ChatChunk, error) {
	if s.started != nil {
		s.once.Do(func() { close(s.started) })
	}
	<-s.release
	return ports.ChatChunk{}, errors.New("stream released")
}
func (s *releaseStream) Close() error { return nil }

type ignoreCancelStream struct {
	chunks []ports.ChatChunk
	idx    int
}

func (s *ignoreCancelStream) Recv() (ports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return ports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}
func (s *ignoreCancelStream) Close() error { return nil }

type eofAfterCancelStream struct {
	chunk   ports.ChatChunk
	sent    bool
	waiting chan struct{}
	release chan struct{}
}

func (s *eofAfterCancelStream) Recv() (ports.ChatChunk, error) {
	if !s.sent {
		s.sent = true
		return s.chunk, nil
	}
	close(s.waiting)
	<-s.release
	return ports.ChatChunk{}, io.EOF
}
func (s *eofAfterCancelStream) Close() error { return nil }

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

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock { return &testClock{now: fixedTestTime()} }
func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}
func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type timedStep struct {
	advance time.Duration
	chunk   ports.ChatChunk
	err     error
	waitCtx bool
}

type timedStream struct {
	mu     sync.Mutex
	clock  *testClock
	steps  []timedStep
	idx    int
	ctx    context.Context
	closed bool
}

var _ contextAwareStream = (*timedStream)(nil)

func (s *timedStream) setContext(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
}
func (s *timedStream) Recv() (ports.ChatChunk, error) {
	s.mu.Lock()
	ctx := s.ctx
	if s.idx >= len(s.steps) {
		s.mu.Unlock()
		if ctx != nil && ctx.Err() != nil {
			return ports.ChatChunk{}, ctx.Err()
		}
		return ports.ChatChunk{}, io.EOF
	}
	step := s.steps[s.idx]
	s.idx++
	s.mu.Unlock()
	if step.advance > 0 {
		s.clock.Advance(step.advance)
	}
	if step.waitCtx {
		if ctx == nil {
			return ports.ChatChunk{}, errors.New("no context")
		}
		<-ctx.Done()
		return ports.ChatChunk{}, ctx.Err()
	}
	if ctx != nil && ctx.Err() != nil {
		return ports.ChatChunk{}, ctx.Err()
	}
	if step.err != nil {
		return ports.ChatChunk{}, step.err
	}
	return step.chunk, nil
}
func (s *timedStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

type reportingModel struct {
	*fakeChatModel
	name   string
	window int
}

func (m *reportingModel) ModelName() string        { return m.name }
func (m *reportingModel) ContextWindowTokens() int { return m.window }

type windowedChatModel struct {
	*fakeChatModel
	window int
}

func (m *windowedChatModel) ContextWindowTokens() int { return m.window }

var _ ports.ContextWindowReporter = (*windowedChatModel)(nil)

// blockingChatStream is used by batch serialization tests.
type blockingChatStream struct {
	ctx       context.Context
	started   chan struct{}
	release   chan struct{}
	once      sync.Once
	done      atomic.Bool
	replyText string
}

func (s *blockingChatStream) Recv() (ports.ChatChunk, error) {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
	case <-s.ctx.Done():
		return ports.ChatChunk{}, s.ctx.Err()
	}
	if s.done.CompareAndSwap(false, true) {
		text := s.replyText
		if text == "" {
			text = "First batch reply"
		}
		return ports.ChatChunk{TextDelta: text, FinishReason: ports.FinishStop}, nil
	}
	return ports.ChatChunk{}, io.EOF
}
func (s *blockingChatStream) Close() error { return nil }

func kinds(events []app.ReplyEvent) []app.ReplyEventKind {
	out := make([]app.ReplyEventKind, len(events))
	for i, ev := range events {
		out[i] = ev.Kind
	}
	return out
}

func firstEventOfKind(t *testing.T, events []app.ReplyEvent, kind app.ReplyEventKind) app.ReplyEvent {
	t.Helper()
	for _, ev := range events {
		if ev.Kind == kind {
			return ev
		}
	}
	t.Fatalf("event %s not found", kind)
	return app.ReplyEvent{}
}

func eventsOfKind(events []app.ReplyEvent, kind app.ReplyEventKind) []app.ReplyEvent {
	var out []app.ReplyEvent
	for _, ev := range events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

func mergeActivityEvents(t *testing.T, events []app.ReplyEvent) *domain.ActivityIndex {
	t.Helper()
	var entries []domain.ActivityEntry
	var rounds []domain.ActivityRound
	entryPos := map[string]int{}
	roundPos := map[int]int{}
	for _, ev := range events {
		for _, entry := range ev.ActivityEntries {
			if index, ok := entryPos[entry.ID]; ok {
				entries[index] = entry
				continue
			}
			entryPos[entry.ID] = len(entries)
			entries = append(entries, entry)
		}
		for _, round := range ev.ActivityRounds {
			if index, ok := roundPos[round.Number]; ok {
				rounds[index] = round
				continue
			}
			roundPos[round.Number] = len(rounds)
			rounds = append(rounds, round)
		}
	}
	return &domain.ActivityIndex{
		Version: domain.ActivityIndexVersion,
		Entries: entries,
		Rounds:  rounds,
	}
}

func findActionEntry(t *testing.T, activity *domain.ActivityIndex, id string) domain.ActivityEntry {
	t.Helper()
	if activity == nil {
		t.Fatal("activity is nil")
	}
	for _, entry := range activity.Entries {
		if entry.ID == id && entry.Kind == domain.ActivityKindAction {
			return entry
		}
	}
	t.Fatalf("action entry %s not found", id)
	return domain.ActivityEntry{}
}

func seedCompletedTurn(
	t *testing.T,
	repo *memRepo,
	texts []string,
	replyText string,
	artifacts domain.RestoredArtifacts,
	stats *domain.ReplyStats,
) domain.MessageID {
	t.Helper()
	userIDs := make([]domain.MessageID, len(texts))
	for i := range texts {
		id, err := domain.NewMessageID()
		if err != nil {
			t.Fatal(err)
		}
		userIDs[i] = id
	}
	replyID, err := domain.NewMessageID()
	if err != nil {
		t.Fatal(err)
	}
	turn, err := domain.NewTurn(userIDs, replyID, texts, fixedTestTime())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.BeginTurn(context.Background(), *turn); err != nil {
		t.Fatal(err)
	}
	completed, err := domain.RestoreReply(
		replyID,
		domain.MessageCompleted,
		replyText,
		fixedTestTime(),
		fixedTestTime(),
		artifacts,
		stats,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.FinalizeReply(context.Background(), *completed); err != nil {
		t.Fatal(err)
	}
	return replyID
}

func waitRepoActiveEmpty(t *testing.T, repo *memRepo) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if repo.active() == "" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("active reply did not settle")
}
