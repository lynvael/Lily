package arbiter_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	arbiter "github.com/lynvael/Lily/internal/lily/arbiter"
	domain "github.com/lynvael/Lily/internal/lily/domain"
	"github.com/lynvael/Lily/internal/lily/ports"
)

type fakeSettings struct {
	mu       sync.Mutex
	settings ports.InterruptionSettings
	err      error
	calls    int
}

func (f *fakeSettings) InterruptionSettings(
	context.Context,
) (ports.InterruptionSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return ports.InterruptionSettings{}, f.err
	}
	return f.settings, nil
}

func (f *fakeSettings) set(settings ports.InterruptionSettings) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings = settings
}

func (f *fakeSettings) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type historyCall struct {
	conversationID string
	limit          int
}

type fakeHistory struct {
	mu       sync.Mutex
	messages []ports.DialogueMessage
	err      error
	calls    []historyCall
	fn       func(ctx context.Context, conversationID string, limit int) ([]ports.DialogueMessage, error)
}

func (f *fakeHistory) Messages(
	ctx context.Context,
	conversationID string,
	limit int,
) ([]ports.DialogueMessage, error) {
	f.mu.Lock()
	f.calls = append(f.calls, historyCall{conversationID: conversationID, limit: limit})
	fn := f.fn
	err := f.err
	messages := append([]ports.DialogueMessage(nil), f.messages...)
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, conversationID, limit)
	}
	if err != nil {
		return nil, err
	}
	return messages, nil
}

func (f *fakeHistory) setMessages(messages ...ports.DialogueMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages = append([]ports.DialogueMessage(nil), messages...)
}

func (f *fakeHistory) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeHistory) snapshot() []historyCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]historyCall(nil), f.calls...)
}

type fakeDecisionModel struct {
	mu       sync.Mutex
	decideFn func(ctx context.Context, req ports.DecisionRequest) (ports.DecisionResult, error)
	reqs     []ports.DecisionRequest
	closes   int
	closeErr error
}

func (m *fakeDecisionModel) Decide(
	ctx context.Context,
	req ports.DecisionRequest,
) (ports.DecisionResult, error) {
	m.mu.Lock()
	m.reqs = append(m.reqs, req)
	fn := m.decideFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return ports.DecisionResult{
		Key:        req.Question.Key,
		Choice:     ports.DecisionKeyYield,
		Confidence: 0.9,
		Threshold:  0.5,
	}, nil
}

func (m *fakeDecisionModel) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closes++
	return m.closeErr
}

func (m *fakeDecisionModel) snapshot() ([]ports.DecisionRequest, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ports.DecisionRequest(nil), m.reqs...), m.closes
}

type windowDecisionModel struct {
	*fakeDecisionModel
	window int
}

func (m *windowDecisionModel) ContextWindowTokens() int { return m.window }

type fakeDecisionFactory struct {
	mu      sync.Mutex
	builds  []engines.ProfileID
	model   *fakeDecisionModel
	buildFn func(ctx context.Context, id engines.ProfileID) (ports.DecisionModel, error)
}

func (f *fakeDecisionFactory) Build(
	ctx context.Context,
	id engines.ProfileID,
) (ports.DecisionModel, error) {
	f.mu.Lock()
	f.builds = append(f.builds, id)
	fn := f.buildFn
	model := f.model
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, id)
	}
	return model, nil
}

func (f *fakeDecisionFactory) buildIDs() []engines.ProfileID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]engines.ProfileID(nil), f.builds...)
}

type fixture struct {
	svc      *arbiter.Arbiter
	settings *fakeSettings
	history  *fakeHistory
	factory  *fakeDecisionFactory
	model    *fakeDecisionModel
	logs     *bytes.Buffer
}

func newFixture(t *testing.T, opts ...arbiter.Option) *fixture {
	t.Helper()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	model := &fakeDecisionModel{}
	factory := &fakeDecisionFactory{model: model}
	settings := &fakeSettings{settings: ports.InterruptionSettings{
		DecisionProfileID: "decision-main",
		MainSystemPrompt:  "Main system prompt.",
	}}
	history := &fakeHistory{messages: []ports.DialogueMessage{{Role: "user", Text: " hello "}}}
	base := []arbiter.Option{
		arbiter.WithLogger(logger),
		arbiter.WithInterruptionSettings(settings),
		arbiter.WithHistory(history),
		arbiter.WithDecisionModels(factory),
	}
	base = append(base, opts...)
	svc, err := arbiter.New(domain.NewLily(), base...)
	require.NoError(t, err)
	return &fixture{
		svc:      svc,
		settings: settings,
		history:  history,
		factory:  factory,
		model:    model,
		logs:     logs,
	}
}

func baseConfig() ports.InterruptionSettings {
	return ports.InterruptionSettings{
		DecisionProfileID: "decision-main",
		MainSystemPrompt:  "Main system prompt.",
	}
}

func baseInput() arbiter.InterruptionInput {
	return arbiter.InterruptionInput{
		ConversationID: "conv_1",
		CurrentReply:   " Lily: hi there ",
		UserPhrase:     "  wait a second  ",
	}
}

func decideChoice(model *fakeDecisionModel, choice string) {
	model.mu.Lock()
	defer model.mu.Unlock()
	model.decideFn = func(_ context.Context, req ports.DecisionRequest) (ports.DecisionResult, error) {
		return ports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     choice,
			Confidence: 0.9,
			Threshold:  0.5,
		}, nil
	}
}
