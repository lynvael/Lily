package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	app "github.com/lynvael/Lily/internal/conversation/app"
	"github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/tools"
)

type windowedChatModel struct {
	*fakeChatModel
	window int
}

func (m *windowedChatModel) ContextWindowTokens() int { return m.window }

var _ ports.ContextWindowReporter = (*windowedChatModel)(nil)

type requestLog struct {
	mu       sync.Mutex
	requests []ports.ChatRequest
}

func (l *requestLog) add(req ports.ChatRequest) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.requests = append(l.requests, req)
}

func (l *requestLog) all() []ports.ChatRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]ports.ChatRequest, len(l.requests))
	copy(out, l.requests)
	return out
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func setupWindowed(
	t *testing.T,
	window int,
	profile domain.ModelProfile,
	streamFn func(context.Context, ports.ChatRequest) (ports.ChatStream, error),
	opts ...app.Option,
) (*app.Service, *fakeStore, *fakeChatModel) {
	t.Helper()
	return setupWindowedWithTools(t, window, profile, streamFn, nil, opts...)
}

func setupWindowedWithTools(
	t *testing.T,
	window int,
	profile domain.ModelProfile,
	streamFn func(context.Context, ports.ChatRequest) (ports.ChatStream, error),
	custom tools.Registry[app.ReplyEvent],
	opts ...app.Option,
) (*app.Service, *fakeStore, *fakeChatModel) {
	t.Helper()
	model := &fakeChatModel{streamFn: streamFn}
	windowed := &windowedChatModel{fakeChatModel: model, window: window}
	store := newFakeStore()
	factory := &fakeChatFactory{model: windowed}
	all := append([]app.Option{app.WithClock(fixedTestTime)}, opts...)
	svc := app.NewService(
		store,
		factory,
		staticProfileProvider{profile: profile},
		newTestToolExecutor(custom),
		all...,
	)
	return svc, store, model
}

func populateOldUnit(t *testing.T, store *fakeStore, id domain.ConversationID) {
	t.Helper()
	conv, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	userID, err := domain.NewMessageID()
	require.NoError(t, err)
	_, err = conv.AppendUserMessage(userID, strings.Repeat("o", 1400), fixedTestTime())
	require.NoError(t, err)
	assistantID, err := domain.NewMessageID()
	require.NoError(t, err)
	_, err = conv.AppendAssistantMessage(assistantID, "old reply", fixedTestTime())
	require.NoError(t, err)
	require.NoError(t, store.Save(context.Background(), conv))
}

func compactProfile() domain.ModelProfile {
	profile := testProfile()
	profile.SystemPrompt = ""
	return profile
}

func TestSendMessageContextBudgetFailsBeforeStream(t *testing.T) {
	var calls atomic.Int32
	profile := compactProfile()
	svc, _, model := setupWindowed(
		t,
		1024,
		profile,
		func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			calls.Add(1)
			return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
		},
	)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           strings.Repeat("u", 2000),
	})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[1].Err, domain.ErrContextBudgetExhausted)
	require.ErrorContains(t, events[1].Err, "context window 1024 tokens")
	require.Zero(t, calls.Load())
	require.Equal(t, 1, model.closeCount())
}

func TestSendMessageContextBudgetClampsMaxTokens(t *testing.T) {
	tests := []struct {
		name          string
		window        int
		profileMax    int
		wantMaxTokens int
	}{
		{
			name:          "window quarter limits max tokens",
			window:        4096,
			profileMax:    2048,
			wantMaxTokens: 1024,
		},
		{
			name:          "large window keeps max tokens",
			window:        16384,
			profileMax:    2048,
			wantMaxTokens: 2048,
		},
		{
			name:          "minimum window clamps max tokens",
			window:        1024,
			profileMax:    2048,
			wantMaxTokens: 256,
		},
		{
			name:          "small max tokens kept",
			window:        4096,
			profileMax:    300,
			wantMaxTokens: 300,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var reqs requestLog
			profile := testProfile()
			profile.Params.MaxTokens = tc.profileMax
			svc, _, _ := setupWindowed(
				t,
				tc.window,
				profile,
				func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
					reqs.add(req)
					return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
				},
			)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			collect(t, stream)

			all := reqs.all()
			require.Len(t, all, 1)
			require.Equal(t, tc.wantMaxTokens, all[0].Params.MaxTokens)
			require.Equal(t, profile.Params.Temperature, all[0].Params.Temperature)
			require.Equal(t, profile.Params.TopP, all[0].Params.TopP)
		})
	}
}

func TestSendMessageContextBudgetDropsOldUnits(t *testing.T) {
	var reqs requestLog
	svc, store, _ := setupWindowed(
		t,
		1024,
		compactProfile(),
		func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
			reqs.add(req)
			return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
		},
	)
	id := createConversation(t, svc)
	populateOldUnit(t, store, id)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	collect(t, stream)

	all := reqs.all()
	require.Len(t, all, 1)
	require.Equal(t, []ports.ChatMessage{
		{Role: domain.RoleUser, Content: "hi"},
	}, all[0].Messages)
}

func TestSendUserMessagesBatchKeptAsNewestUnit(t *testing.T) {
	var reqs requestLog
	svc, store, _ := setupWindowed(
		t,
		1024,
		compactProfile(),
		func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
			reqs.add(req)
			return &scriptedStream{chunks: []ports.ChatChunk{{TextDelta: "ok", FinishReason: ports.FinishStop}}}, nil
		},
	)
	id := createConversation(t, svc)
	populateOldUnit(t, store, id)

	stream, err := svc.SendUserMessages(context.Background(), app.SendUserMessagesCommand{
		ConversationID: id,
		Texts:          []string{"batch one", "batch two"},
	})
	require.NoError(t, err)
	collect(t, stream)

	all := reqs.all()
	require.Len(t, all, 1)
	require.Equal(t, []ports.ChatMessage{
		{Role: domain.RoleUser, Content: "batch one"},
		{Role: domain.RoleUser, Content: "batch two"},
	}, all[0].Messages)
}

func TestSendMessageContextBudgetDropsTools(t *testing.T) {
	var (
		reqs requestLog
		logs lockedBuffer
	)
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	hugeTool := &fakeTool{definition: ports.ToolDefinition{
		Name:        "huge",
		Description: strings.Repeat("d", 1300),
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}}
	var streamCalls atomic.Int32
	svc, _, model := setupWindowedWithTools(
		t,
		1024,
		compactProfile(),
		func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
			reqs.add(req)
			if streamCalls.Add(1) == 1 {
				return &scriptedStream{chunks: []ports.ChatChunk{
					scriptedToolCallChunk("call_1", "huge", "{}", ports.FinishToolCalls),
				}}, nil
			}
			return &scriptedStream{chunks: []ports.ChatChunk{
				{TextDelta: "done", FinishReason: ports.FinishStop},
			}}, nil
		},
		newTestToolRegistry(hugeTool),
		app.WithLogger(logger),
	)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{
		app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
	}, kinds(events))
	require.Len(t, hugeTool.recordedCalls(), 1)
	require.Equal(t, 1, model.closeCount())

	all := reqs.all()
	require.Len(t, all, 2)
	for _, req := range all {
		require.Empty(t, req.Tools)
		require.Equal(t, 256, req.Params.MaxTokens)
	}
	require.Equal(t, []ports.ChatMessage{
		{Role: domain.RoleUser, Content: "hi"},
	}, all[0].Messages)
	require.Len(t, all[1].Messages, 3)
	require.Contains(t, logs.String(), "dropping tools")
	require.Contains(t, logs.String(), "window=1024")
}

func TestSendMessageContextBudgetToolLoopTransientTail(t *testing.T) {
	tests := []struct {
		name         string
		toolContent  string
		wantErr      bool
		wantStreams  int32
		wantMessages int
	}{
		{
			name:         "transient tail fits",
			toolContent:  `{"ok":true}`,
			wantStreams:  2,
			wantMessages: 3,
		},
		{
			name:        "transient tail overflows on later round",
			toolContent: strings.Repeat("x", 1200),
			wantErr:     true,
			wantStreams: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var (
				reqs       requestLog
				streamCall atomic.Int32
			)
			tool := &fakeTool{
				definition: ports.ToolDefinition{
					Name:        "echo",
					Description: "echo",
					Parameters:  json.RawMessage(`{"type":"object"}`),
				},
				execute: func(context.Context, ports.ToolCall) (testToolResult, error) {
					return testToolResult{Content: tc.toolContent}, nil
				},
			}
			svc, _, _ := setupWindowedWithTools(
				t,
				1024,
				compactProfile(),
				func(_ context.Context, req ports.ChatRequest) (ports.ChatStream, error) {
					reqs.add(req)
					if streamCall.Add(1) == 1 {
						return &scriptedStream{chunks: []ports.ChatChunk{
							scriptedToolCallChunk("call_1", "echo", "{}", ports.FinishToolCalls),
						}}, nil
					}
					return &scriptedStream{chunks: []ports.ChatChunk{
						{TextDelta: "done", FinishReason: ports.FinishStop},
					}}, nil
				},
				newTestToolRegistry(tool),
			)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID: id,
				Text:           "hi",
			})
			require.NoError(t, err)
			events := collect(t, stream)

			require.Equal(t, tc.wantStreams, streamCall.Load())
			if tc.wantErr {
				require.Equal(t, []app.ReplyEventKind{
					app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyFailed,
				}, kinds(events))
				last := events[len(events)-1]
				require.ErrorIs(t, last.Err, domain.ErrContextBudgetExhausted)
				require.ErrorContains(t, last.Err, "context window 1024 tokens")
				return
			}
			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyToolCall, app.ReplyToolCall, app.ReplyDelta, app.ReplyDone,
			}, kinds(events))

			all := reqs.all()
			require.Len(t, all, 2)
			require.Len(t, all[0].Messages, 1)
			require.NotEmpty(t, all[0].Tools)
			require.NotEmpty(t, all[1].Tools)
			require.Len(t, all[1].Messages, tc.wantMessages)
			require.Equal(t, domain.RoleAssistant, all[1].Messages[1].Role)
			require.Equal(t, domain.RoleTool, all[1].Messages[2].Role)
			require.Equal(t, tc.toolContent, all[1].Messages[2].Content)
			require.Equal(t, 256, all[1].Params.MaxTokens)
		})
	}
}

func TestSendMessageContextBudgetSystemPromptTooLarge(t *testing.T) {
	var calls atomic.Int32
	profile := compactProfile()
	profile.SystemPrompt = strings.Repeat("s", 1400)
	svc, _, model := setupWindowed(
		t,
		1024,
		profile,
		func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
			calls.Add(1)
			return &scriptedStream{}, nil
		},
	)
	id := createConversation(t, svc)

	stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
		ConversationID: id,
		Text:           "hi",
	})
	require.NoError(t, err)
	events := collect(t, stream)
	require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
	require.ErrorIs(t, events[1].Err, domain.ErrContextBudgetExhausted)
	require.ErrorContains(t, events[1].Err, "context window 1024 tokens")
	require.Zero(t, calls.Load())
	require.Equal(t, 1, model.closeCount())
}

func TestSendMessageContextBudgetDirectiveEstimated(t *testing.T) {
	tests := []struct {
		name      string
		directive string
		wantFail  bool
	}{
		{name: "no directive fits"},
		{
			name:      "long retort directive pushes the message out",
			directive: strings.Repeat("d", 1000),
			wantFail:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := setupWindowed(
				t,
				1024,
				testProfile(),
				func(context.Context, ports.ChatRequest) (ports.ChatStream, error) {
					return &scriptedStream{chunks: []ports.ChatChunk{
						{TextDelta: "ok", FinishReason: ports.FinishStop},
					}}, nil
				},
			)
			id := createConversation(t, svc)

			stream, err := svc.SendMessage(context.Background(), app.SendMessageCommand{
				ConversationID:      id,
				Text:                strings.Repeat("u", 400),
				ComposeSystemPrompt: testComposeSystemPrompt(tc.directive),
			})
			require.NoError(t, err)
			events := collect(t, stream)
			if tc.wantFail {
				require.Equal(t, []app.ReplyEventKind{app.ReplyStarted, app.ReplyFailed}, kinds(events))
				require.ErrorIs(t, events[1].Err, domain.ErrContextBudgetExhausted)
				return
			}
			require.Equal(t, []app.ReplyEventKind{
				app.ReplyStarted, app.ReplyDelta, app.ReplyDone,
			}, kinds(events))
		})
	}
}
