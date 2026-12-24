package app_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
)

var clockBase = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: clockBase}
}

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

type recordedUsageCall struct {
	conversationID domain.ConversationID
	messageID      domain.MessageID
	entries        []ports.UsageEntry
}

type recordingUsageRecorder struct {
	mu          sync.Mutex
	calls       []recordedUsageCall
	err         error
	hasDeadline bool
}

func (r *recordingUsageRecorder) RecordUsage(
	ctx context.Context,
	conversationID domain.ConversationID,
	messageID domain.MessageID,
	entries []ports.UsageEntry,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := ctx.Deadline()
	r.hasDeadline = ok
	copied := make([]ports.UsageEntry, len(entries))
	copy(copied, entries)
	r.calls = append(r.calls, recordedUsageCall{
		conversationID: conversationID,
		messageID:      messageID,
		entries:        copied,
	})
	return r.err
}

func (r *recordingUsageRecorder) snapshot() []recordedUsageCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedUsageCall, len(r.calls))
	copy(out, r.calls)
	return out
}

func terminalEvent(t *testing.T, events []app.ReplyEvent) app.ReplyEvent {
	t.Helper()
	require.NotEmpty(t, events)
	last := events[len(events)-1]
	require.Contains(t, []app.ReplyEventKind{
		app.ReplyDone, app.ReplyFailed, app.ReplyCancelled,
	}, last.Kind)
	return last
}

func TestSendMessageReplyStatsTimingAndUsage(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{}
	model := &reportingModel{
		name:   "gpt-test-model",
		window: 4096,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			return &timedStream{clock: clock, steps: []timedStep{
				{advance: 100 * time.Millisecond, chunk: ports.ChatChunk{TextDelta: "He"}},
				{advance: 200 * time.Millisecond, chunk: ports.ChatChunk{
					TextDelta:    "llo",
					FinishReason: ports.FinishStop,
					Usage: &ports.TokenUsage{
						PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CachedPromptTokens: 2,
					},
				}},
				{advance: 50 * time.Millisecond},
			}}, nil
		}},
	}
	svc, store, _ := setupWithOptions(t, model, app.WithClock(clock.Now), app.WithUsageRecorder(recorder))
	convID := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	events := collect(t, stream)
	done := terminalEvent(t, events)
	require.Equal(t, app.ReplyDone, done.Kind)
	require.NotNil(t, done.Stats)

	stats := done.Stats
	require.Equal(t, "gpt-test-model", stats.Model)
	require.Equal(t, "openai-main", stats.Profile)
	require.Equal(t, 4096, stats.Window)
	require.Len(t, stats.Steps, 1)
	step := stats.Steps[0]
	require.Equal(t, domain.StepModel, step.Kind)
	require.False(t, step.Failed)
	require.Equal(t, 350*time.Millisecond, step.Duration)
	require.Equal(t, 100*time.Millisecond, step.FirstOutput)
	require.True(t, step.UsageKnown)
	require.Equal(t, domain.Usage{
		PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CachedPromptTokens: 2,
	}, step.Usage)
	require.Equal(t, "stop", step.FinishReason)

	totals, ok := stats.Totals()
	require.True(t, ok)
	require.Equal(t, 15, totals.TotalTokens)
	require.Equal(t, 350*time.Millisecond, stats.ModelTime())
	require.Equal(t, 250*time.Millisecond, stats.DecodeTime())
	rate, ok := stats.DecodeTokensPerSec()
	require.True(t, ok)
	require.InDelta(t, 20.0, rate, 1e-9)
	ttft, ok := stats.TTFT()
	require.True(t, ok)
	require.Equal(t, 100*time.Millisecond, ttft)
	prompt, completion, ok := stats.LastStepTokens()
	require.True(t, ok)
	require.Equal(t, 10, prompt)
	require.Equal(t, 5, completion)

	conv, err := store.Get(context.Background(), convID)
	require.NoError(t, err)
	saved := conv.Messages()[1].Stats()
	require.NotNil(t, saved)
	require.Equal(t, stats, saved)

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Equal(t, convID, calls[0].conversationID)
	require.Equal(t, done.MessageID, calls[0].messageID)
	require.True(t, recorder.hasDeadline)
	require.Equal(t, []ports.UsageEntry{{
		Kind:        domain.UsageKindLLM,
		Outcome:     domain.UsageOutcomeOK,
		Duration:    350 * time.Millisecond,
		TTFT:        100 * time.Millisecond,
		Tokens:      ports.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, CachedPromptTokens: 2},
		TokensKnown: true,
	}}, calls[0].entries)
}

func TestSendMessageToolLoopStepsAndEntries(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{}
	round := 0
	model := &reportingModel{
		name:   "tool-model",
		window: 8192,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			round++
			if round == 1 {
				return &timedStream{clock: clock, steps: []timedStep{
					{advance: 100 * time.Millisecond, chunk: ports.ChatChunk{
						ToolCalls: []ports.ToolCallDelta{{
							Index: 0, ID: "call_1", Name: "create_conversation", ArgumentsDelta: `{}`,
						}},
						FinishReason: ports.FinishToolCalls,
						Usage:        &ports.TokenUsage{PromptTokens: 20, CompletionTokens: 2, TotalTokens: 22},
					}},
					{advance: 20 * time.Millisecond},
				}}, nil
			}
			return &timedStream{clock: clock, steps: []timedStep{
				{advance: 80 * time.Millisecond, chunk: ports.ChatChunk{
					TextDelta:    "done",
					FinishReason: ports.FinishStop,
					Usage:        &ports.TokenUsage{PromptTokens: 30, CompletionTokens: 3, TotalTokens: 33},
				}},
				{advance: 30 * time.Millisecond},
			}}, nil
		}},
	}
	tool := &fakeTool{
		definition: ports.ToolDefinition{Name: "create_conversation"},
		execute: func(context.Context, ports.ToolCall) (app.ToolResult, error) {
			clock.Advance(40 * time.Millisecond)
			return app.ToolResult{Content: `{"ok":true}`}, nil
		},
	}
	svc, _, _ := setupWithOptions(
		t,
		model,
		app.WithClock(clock.Now),
		app.WithUsageRecorder(recorder),
		app.WithTools(app.NewToolRegistry(tool)),
	)
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	done := terminalEvent(t, collect(t, stream))
	require.Equal(t, app.ReplyDone, done.Kind)
	require.NotNil(t, done.Stats)

	stats := done.Stats
	require.Len(t, stats.Steps, 3)
	require.Equal(t, domain.StepModel, stats.Steps[0].Kind)
	require.Equal(t, 120*time.Millisecond, stats.Steps[0].Duration)
	require.Equal(t, 100*time.Millisecond, stats.Steps[0].FirstOutput)
	require.Equal(t, domain.StepTool, stats.Steps[1].Kind)
	require.Equal(t, "create_conversation", stats.Steps[1].Tool)
	require.False(t, stats.Steps[1].Failed)
	require.Equal(t, 40*time.Millisecond, stats.Steps[1].Duration)
	require.Equal(t, domain.StepModel, stats.Steps[2].Kind)
	require.Equal(t, 110*time.Millisecond, stats.Steps[2].Duration)
	require.Equal(t, 80*time.Millisecond, stats.Steps[2].FirstOutput)

	require.Equal(t, 230*time.Millisecond, stats.ModelTime())
	require.Equal(t, 40*time.Millisecond, stats.ToolTime())
	require.Equal(t, 50*time.Millisecond, stats.DecodeTime())
	rate, ok := stats.DecodeTokensPerSec()
	require.True(t, ok)
	require.InDelta(t, 100.0, rate, 1e-9)
	totals, ok := stats.Totals()
	require.True(t, ok)
	require.Equal(t, domain.Usage{PromptTokens: 50, CompletionTokens: 5, TotalTokens: 55}, totals)
	require.Equal(t, []domain.ToolCallSummary{{
		Name: "create_conversation", Count: 1, Failed: 0, Total: 40 * time.Millisecond,
	}}, stats.ToolCalls())

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Len(t, calls[0].entries, 3)
	require.Equal(t, domain.UsageKindLLM, calls[0].entries[0].Kind)
	require.Equal(t, domain.UsageOutcomeOK, calls[0].entries[0].Outcome)
	require.Equal(t, domain.UsageKindTool, calls[0].entries[1].Kind)
	require.Equal(t, "create_conversation", calls[0].entries[1].Tool)
	require.Equal(t, domain.UsageOutcomeOK, calls[0].entries[1].Outcome)
	require.Equal(t, 40*time.Millisecond, calls[0].entries[1].Duration)
	require.False(t, calls[0].entries[1].TokensKnown)
	require.Equal(t, domain.UsageKindLLM, calls[0].entries[2].Kind)
	require.True(t, calls[0].entries[2].TokensKnown)
}

func TestSendMessageFailedStreamKeepsPartialStats(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{}
	model := &reportingModel{
		name:   "failing-model",
		window: 4096,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			return &timedStream{clock: clock, steps: []timedStep{
				{advance: 100 * time.Millisecond, chunk: ports.ChatChunk{TextDelta: "partial"}},
				{advance: 50 * time.Millisecond, err: errors.New("provider boom")},
			}}, nil
		}},
	}
	svc, store, _ := setupWithOptions(t, model, app.WithClock(clock.Now), app.WithUsageRecorder(recorder))
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	failed := terminalEvent(t, collect(t, stream))
	require.Equal(t, app.ReplyFailed, failed.Kind)
	require.ErrorContains(t, failed.Err, "provider boom")
	require.NotNil(t, failed.Stats)
	require.Len(t, failed.Stats.Steps, 1)
	step := failed.Stats.Steps[0]
	require.True(t, step.Failed)
	require.Equal(t, 150*time.Millisecond, step.Duration)
	require.Equal(t, 100*time.Millisecond, step.FirstOutput)
	require.False(t, step.UsageKnown)
	_, ok := failed.Stats.Totals()
	require.False(t, ok)

	conv, err := store.Get(context.Background(), convID)
	require.NoError(t, err)
	require.Equal(t, domain.MessageFailed, conv.Messages()[1].Status())
	require.Equal(t, failed.Stats, conv.Messages()[1].Stats())

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Len(t, calls[0].entries, 1)
	require.Equal(t, domain.UsageOutcomeFailed, calls[0].entries[0].Outcome)
	require.Equal(t, 150*time.Millisecond, calls[0].entries[0].Duration)
	require.False(t, calls[0].entries[0].TokensKnown)
}

func TestSendMessageModelStreamErrorRecordsStep(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{}
	boom := errors.New("build stream failed")
	model := &reportingModel{
		name:   "error-model",
		window: 4096,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			clock.Advance(30 * time.Millisecond)
			return nil, boom
		}},
	}
	svc, _, _ := setupWithOptions(t, model, app.WithClock(clock.Now), app.WithUsageRecorder(recorder))
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	failed := terminalEvent(t, collect(t, stream))
	require.Equal(t, app.ReplyFailed, failed.Kind)
	require.ErrorIs(t, failed.Err, boom)
	require.NotNil(t, failed.Stats)
	require.Len(t, failed.Stats.Steps, 1)
	require.Equal(t, 30*time.Millisecond, failed.Stats.Steps[0].Duration)
	require.Zero(t, failed.Stats.Steps[0].FirstOutput)
	require.True(t, failed.Stats.Steps[0].Failed)

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Equal(t, domain.UsageOutcomeFailed, calls[0].entries[0].Outcome)
}

func TestSendMessageCancelledMidStreamRecordsStats(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{}
	waiting := make(chan struct{})
	model := &reportingModel{
		name:   "cancel-model",
		window: 4096,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			close(waiting)
			return &timedStream{clock: clock, steps: []timedStep{
				{advance: 100 * time.Millisecond, chunk: ports.ChatChunk{TextDelta: "hi"}},
				{waitCtx: true},
			}}, nil
		}},
	}
	svc, store, _ := setupWithOptions(t, model, app.WithClock(clock.Now), app.WithUsageRecorder(recorder))
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	ev, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyStarted, ev.Kind)
	<-waiting
	ev, err = stream.Recv()
	require.NoError(t, err)
	require.Equal(t, app.ReplyDelta, ev.Kind)
	require.NoError(t, svc.CancelGeneration(context.Background(), convID))

	var events []app.ReplyEvent
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		events = append(events, ev)
	}
	cancelled := terminalEvent(t, events)
	require.Equal(t, app.ReplyCancelled, cancelled.Kind)
	require.NotNil(t, cancelled.Stats)
	require.Len(t, cancelled.Stats.Steps, 1)
	step := cancelled.Stats.Steps[0]
	require.True(t, step.Failed)
	require.Equal(t, 100*time.Millisecond, step.Duration)
	require.Equal(t, 100*time.Millisecond, step.FirstOutput)
	require.False(t, step.UsageKnown)

	conv, err := store.Get(context.Background(), convID)
	require.NoError(t, err)
	require.Equal(t, domain.MessageCancelled, conv.Messages()[1].Status())
	require.Equal(t, cancelled.Stats, conv.Messages()[1].Stats())

	calls := recorder.snapshot()
	require.Len(t, calls, 1)
	require.Equal(t, domain.UsageOutcomeCancelled, calls[0].entries[0].Outcome)
}

func TestSendMessageBudgetFailureHasNoStatsOrEntries(t *testing.T) {
	recorder := &recordingUsageRecorder{}
	model := &reportingModel{
		name:   "tiny-window",
		window: 64,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			t.Fatal("model must not be called when the budget fails")
			return nil, nil
		}},
	}
	svc, _, _ := setupWithOptions(t, model, app.WithUsageRecorder(recorder))
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	failed := terminalEvent(t, collect(t, stream))
	require.Equal(t, app.ReplyFailed, failed.Kind)
	require.ErrorIs(t, failed.Err, domain.ErrContextBudgetExhausted)
	require.Nil(t, failed.Stats)
	require.Empty(t, recorder.snapshot())
}

func TestSendMessageUsageRecorderErrorStillCompletes(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{err: errors.New("ledger down")}
	model := &reportingModel{
		name:   "recorder-error-model",
		window: 4096,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			return &timedStream{clock: clock, steps: []timedStep{
				{advance: 50 * time.Millisecond, chunk: ports.ChatChunk{TextDelta: "ok", FinishReason: ports.FinishStop}},
				{advance: 10 * time.Millisecond},
			}}, nil
		}},
	}
	svc, store, _ := setupWithOptions(t, model, app.WithClock(clock.Now), app.WithUsageRecorder(recorder))
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	done := terminalEvent(t, collect(t, stream))
	require.Equal(t, app.ReplyDone, done.Kind)
	require.NotNil(t, done.Stats)
	conv, err := store.Get(context.Background(), convID)
	require.NoError(t, err)
	require.Equal(t, domain.MessageCompleted, conv.Messages()[1].Status())
	require.Equal(t, done.Stats, conv.Messages()[1].Stats())
	require.Len(t, recorder.snapshot(), 1)
}

func TestSendMessageToolLoopLimitKeepsSteps(t *testing.T) {
	clock := newTestClock()
	recorder := &recordingUsageRecorder{}
	model := &reportingModel{
		name:   "loop-model",
		window: 8192,
		fakeChatModel: &fakeChatModel{streamFn: func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			return &timedStream{clock: clock, steps: []timedStep{
				{advance: 10 * time.Millisecond, chunk: ports.ChatChunk{
					ToolCalls: []ports.ToolCallDelta{{
						Index: 0, ID: "call", Name: "loop_tool", ArgumentsDelta: `{}`,
					}},
					FinishReason: ports.FinishToolCalls,
				}},
			}}, nil
		}},
	}
	tool := &fakeTool{
		definition: ports.ToolDefinition{Name: "loop_tool"},
		execute: func(context.Context, ports.ToolCall) (app.ToolResult, error) {
			clock.Advance(time.Millisecond)
			return app.ToolResult{Content: `{"ok":true}`}, nil
		},
	}
	svc, _, _ := setupWithOptions(
		t,
		model,
		app.WithClock(clock.Now),
		app.WithUsageRecorder(recorder),
		app.WithTools(app.NewToolRegistry(tool)),
	)
	convID := createConversation(t, svc)
	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{ConversationID: convID, Text: "hi"})
	require.NoError(t, err)
	failed := terminalEvent(t, collect(t, stream))
	require.Equal(t, app.ReplyFailed, failed.Kind)
	require.ErrorContains(t, failed.Err, "tool loop exceeded 4 rounds")
	require.NotNil(t, failed.Stats)
	require.Len(t, failed.Stats.Steps, 9)
	require.Len(t, failed.Stats.ToolCalls(), 1)
	require.Equal(t, 4, failed.Stats.ToolCalls()[0].Count)
	require.Len(t, recorder.snapshot(), 1)
	require.Len(t, recorder.snapshot()[0].entries, 9)
	require.True(t, strings.Contains(failed.Err.Error(), "4 rounds"))
}
