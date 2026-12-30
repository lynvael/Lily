package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	chatui "github.com/lynvael/Lily/internal/bootstrap/internal/chatui"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type lilyTestEvent struct {
	name string
	data any
}

type lilyTestEmitter struct {
	mu     sync.Mutex
	events []lilyTestEvent
}

func (e *lilyTestEmitter) Emit(name string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, lilyTestEvent{name: name, data: data})
}

func (e *lilyTestEmitter) count(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	count := 0
	for _, ev := range e.events {
		if ev.name == name {
			count++
		}
	}
	return count
}

func (e *lilyTestEmitter) waitFor(t *testing.T, name string, count int) {
	t.Helper()
	require.Eventually(t, func() bool {
		return e.count(name) >= count
	}, 2*time.Second, 5*time.Millisecond, "event %s count %d", name, count)
}

type lilyPromptModel struct {
	mu      sync.Mutex
	prompts []string
}

func (m *lilyPromptModel) Stream(_ context.Context, req convports.ChatRequest) (convports.ChatStream, error) {
	m.mu.Lock()
	m.prompts = append(m.prompts, req.SystemPrompt)
	m.mu.Unlock()
	return &dialogueChatStream{chunks: []convports.ChatChunk{{
		TextDelta:    "ok",
		FinishReason: convports.FinishStop,
	}}}, nil
}

func (m *lilyPromptModel) Close() error { return nil }

func (m *lilyPromptModel) recordedPrompts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.prompts))
	copy(out, m.prompts)
	return out
}

func (m *lilyPromptModel) waitPrompts(t *testing.T, count int) []string {
	t.Helper()
	require.Eventually(t, func() bool {
		return len(m.recordedPrompts()) >= count
	}, 2*time.Second, 5*time.Millisecond, "recorded %d prompts", count)
	return m.recordedPrompts()
}

func newLilySettings(t *testing.T) *settingsapp.Service {
	t.Helper()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	stored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile:   "openai-main",
			SystemPrompt: "You are Lily.",
			Params:       convdomain.DefaultGenerationParams(),
		},
		PlaybackVolume:      1,
		BargeIn:             false,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	svc := newTestSettingsService(t, &fakeSettingsStore{settings: stored})
	require.NoError(t, svc.Load(context.Background()))
	return svc
}

type testDecisionModel struct {
	mu       sync.Mutex
	decideFn func(ctx context.Context, req lilyports.DecisionRequest) (lilyports.DecisionResult, error)
	reqs     []lilyports.DecisionRequest
	closes   int
}

func (m *testDecisionModel) Decide(
	ctx context.Context,
	req lilyports.DecisionRequest,
) (lilyports.DecisionResult, error) {
	m.mu.Lock()
	m.reqs = append(m.reqs, req)
	fn := m.decideFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return lilyports.DecisionResult{
		Key:        req.Question.Key,
		Choice:     lilyports.DecisionKeyYield,
		Confidence: 0.9,
		Threshold:  0.5,
	}, nil
}

func (m *testDecisionModel) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closes++
	return nil
}

func (m *testDecisionModel) snapshot() ([]lilyports.DecisionRequest, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]lilyports.DecisionRequest(nil), m.reqs...), m.closes
}

type testDecisionFactory struct {
	mu    sync.Mutex
	model lilyports.DecisionModel
	ids   []engines.ProfileID
}

func newTestDecisionFactory() *testDecisionFactory {
	return &testDecisionFactory{model: &testDecisionModel{}}
}

func (f *testDecisionFactory) Build(
	_ context.Context,
	id engines.ProfileID,
) (lilyports.DecisionModel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, id)
	return f.model, nil
}

func (f *testDecisionFactory) buildIDs() []engines.ProfileID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]engines.ProfileID(nil), f.ids...)
}

func newLilyTestService(
	t *testing.T,
	conversations *conversationapp.Service,
	settings *settingsapp.Service,
	decisions lilyports.DecisionModelFactory,
) *lilyapp.Service[conversationapp.ReplyStream] {
	t.Helper()
	svc, err := newLilyService(conversations, settings, decisions, discardLogger())
	require.NoError(t, err)
	return svc
}

type unconfiguredInterruption struct{}

type unconfiguredPreparation struct{}

func (unconfiguredPreparation) Configured() bool { return false }

func (unconfiguredInterruption) Prepare(context.Context) (voiceports.InterruptionPreparation, error) {
	return unconfiguredPreparation{}, nil
}

func (unconfiguredInterruption) Resolve(
	_ context.Context,
	_ voiceports.InterruptionPreparation,
	_ voiceports.InterruptionInput,
) voiceports.InterruptionResult {
	return voiceports.InterruptionResult{Decision: voiceports.ArbiterYield}
}

func TestLilyInterruptionBridgePrepareResolve(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	require.NoError(t, settingsSvc.SelectArbiterProfile(ctx, "decision-1"))
	require.NoError(t, settingsSvc.UpdateArbiterSystemPrompt(ctx, "  Judge this.  "))
	require.NoError(t, settingsSvc.UpdateArbiterRetortPrompt(ctx, "  Snap back.  "))

	confidence := 0.75
	threshold := 0.6
	answer := &lilyports.DecisionAnswerSnapshot{
		QuestionKey:   lilyports.DecisionKey,
		Choice:        lilyports.DecisionKeyRetort,
		Confidence:    &confidence,
		Threshold:     &threshold,
		Probabilities: map[string]float64{"yield": 0.1, "continue": 0.15, "retort": 0.75},
		ResponseID:    "resp_1",
		Model:         "jev-1",
		Provider:      "TypeSafe",
		RawResponse:   json.RawMessage(`{"id":"resp_1","answers":{}}`),
	}
	usage := &lilyports.DecisionTokenUsage{PromptTokens: 20, CompletionTokens: 4, TotalTokens: 24}
	model := &testDecisionModel{}
	model.decideFn = func(_ context.Context, req lilyports.DecisionRequest) (lilyports.DecisionResult, error) {
		return lilyports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     lilyports.DecisionKeyRetort,
			Confidence: confidence,
			Threshold:  threshold,
			Usage:      usage,
			Answer:     answer,
		}, nil
	}
	factory := &testDecisionFactory{model: model}
	svc := newLilyTestService(t, nil, settingsSvc, factory)
	adapter := lilyadapter.NewInterruption(svc)

	preparation, err := adapter.Prepare(ctx)
	require.NoError(t, err)
	require.True(t, preparation.Configured())

	require.NoError(t, settingsSvc.UpdateArbiterSystemPrompt(ctx, "New instructions."))
	require.NoError(t, settingsSvc.UpdateArbiterRetortPrompt(ctx, "New retort."))
	got := adapter.Resolve(ctx, preparation, voiceports.InterruptionInput{
		CurrentReply: "partial reply",
		UserPhrase:   "wait",
	})
	require.NoError(t, got.Err)
	require.True(t, got.Attempted)
	require.False(t, got.Failed)
	require.Equal(t, voiceports.ArbiterRetort, got.Decision)
	require.Equal(t, "Snap back.", got.Directive)
	require.Empty(t, got.Fallback)
	require.Equal(t, engines.ProfileID("decision-1"), got.ProfileID)
	require.GreaterOrEqual(t, got.Duration, time.Duration(0))
	require.NotNil(t, got.Tokens)
	require.Equal(t, voiceports.DecisionTokenUsage{
		PromptTokens: 20, CompletionTokens: 4, TotalTokens: 24,
	}, *got.Tokens)
	require.NotNil(t, got.Detail)
	require.Equal(t, "retort", got.Detail.Effective)
	require.Empty(t, got.Detail.Fallback)
	require.Equal(t, lilyports.DecisionKey, got.Detail.QuestionKey)
	require.Equal(t, lilyports.DecisionKeyRetort, got.Detail.ModelChoice)
	require.NotNil(t, got.Detail.Confidence)
	require.Equal(t, confidence, *got.Detail.Confidence)
	require.NotNil(t, got.Detail.Threshold)
	require.Equal(t, threshold, *got.Detail.Threshold)
	require.Equal(t, map[string]float64{"yield": 0.1, "continue": 0.15, "retort": 0.75}, got.Detail.Probabilities)
	require.JSONEq(t, `{"id":"resp_1","answers":{}}`, string(got.Detail.Response))

	reqs, closes := model.snapshot()
	require.Len(t, reqs, 1)
	require.Equal(t, 1, closes)
	require.Equal(t, []engines.ProfileID{"decision-1"}, factory.buildIDs())
	require.Equal(t, "Judge this.", reqs[0].Question.Prompt)
	var state struct {
		SystemPrompt string `json:"systemPrompt"`
		CurrentReply string `json:"currentReply"`
		UserPhrase   string `json:"userPhrase"`
	}
	require.NoError(t, json.Unmarshal(reqs[0].State, &state))
	require.Equal(t, "You are Lily.", state.SystemPrompt)
	require.Equal(t, "partial reply", state.CurrentReply)
	require.Equal(t, "wait", state.UserPhrase)

	nextPreparation, err := adapter.Prepare(ctx)
	require.NoError(t, err)
	require.True(t, nextPreparation.Configured())
	gotNext := adapter.Resolve(ctx, nextPreparation, voiceports.InterruptionInput{
		UserPhrase: "again",
	})
	require.NoError(t, gotNext.Err)
	require.Equal(t, "New retort.", gotNext.Directive)
	reqs, _ = model.snapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, "New instructions.", reqs[1].Question.Prompt)
}

func TestLilyInterruptionBridgeSilence(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	require.NoError(t, settingsSvc.SelectArbiterProfile(ctx, "decision-1"))
	confidence := 0.9
	threshold := 0.5
	answer := &lilyports.DecisionAnswerSnapshot{
		QuestionKey: lilyports.DecisionKey,
		Choice:      lilyports.DecisionKeySilence,
		Confidence:  &confidence,
		Threshold:   &threshold,
	}
	model := &testDecisionModel{}
	model.decideFn = func(_ context.Context, req lilyports.DecisionRequest) (lilyports.DecisionResult, error) {
		return lilyports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     lilyports.DecisionKeySilence,
			Confidence: confidence,
			Threshold:  threshold,
			Answer:     answer,
		}, nil
	}
	svc := newLilyTestService(t, nil, settingsSvc, &testDecisionFactory{model: model})
	adapter := lilyadapter.NewInterruption(svc)
	prep, err := adapter.Prepare(ctx)
	require.NoError(t, err)
	got := adapter.Resolve(ctx, prep, voiceports.InterruptionInput{
		UserPhrase: "be quiet",
	})
	require.NoError(t, got.Err)
	require.True(t, got.Attempted)
	require.False(t, got.Failed)
	require.Equal(t, voiceports.ArbiterDecision(lilydomain.InterruptionSilence), got.Decision)
	require.Empty(t, got.Directive)
	require.Empty(t, got.Fallback)
	require.NotNil(t, got.Detail)
	require.Equal(t, string(lilydomain.InterruptionSilence), got.Detail.Effective)
	require.Equal(t, lilyports.DecisionKeySilence, got.Detail.ModelChoice)

	reqs, _ := model.snapshot()
	require.Len(t, reqs, 1)
	require.Equal(
		t,
		[]string{
			lilyports.DecisionKeyYield,
			lilyports.DecisionKeyContinue,
			lilyports.DecisionKeyRetort,
			lilyports.DecisionKeySilence,
		},
		reqs[0].Question.Options,
	)
}

func TestLilyInterruptionBridgeFallbackDetail(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	require.NoError(t, settingsSvc.SelectArbiterProfile(ctx, "decision-1"))
	confidence := 0.2
	threshold := 0.5
	answer := &lilyports.DecisionAnswerSnapshot{
		QuestionKey: lilyports.DecisionKey,
		Choice:      lilyports.DecisionKeyContinue,
		Confidence:  &confidence,
		Threshold:   &threshold,
	}
	model := &testDecisionModel{}
	model.decideFn = func(_ context.Context, req lilyports.DecisionRequest) (lilyports.DecisionResult, error) {
		return lilyports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     lilyports.DecisionKeyContinue,
			Confidence: confidence,
			Threshold:  threshold,
			Answer:     answer,
		}, nil
	}
	svc := newLilyTestService(t, nil, settingsSvc, &testDecisionFactory{model: model})
	adapter := lilyadapter.NewInterruption(svc)
	prep, err := adapter.Prepare(ctx)
	require.NoError(t, err)
	got := adapter.Resolve(ctx, prep, voiceports.InterruptionInput{
		UserPhrase: "wait",
	})
	require.ErrorIs(t, got.Err, lilyports.ErrDecisionLowConfidence)
	require.True(t, got.Attempted)
	require.True(t, got.Failed)
	require.Equal(t, voiceports.ArbiterYield, got.Decision)
	require.Equal(t, "low_confidence", got.Fallback)
	require.Empty(t, got.Directive)
	require.NotNil(t, got.Detail)
	require.Equal(t, "yield", got.Detail.Effective)
	require.Equal(t, "low_confidence", got.Detail.Fallback)
	require.NotNil(t, got.Detail.Threshold)
	require.Equal(t, threshold, *got.Detail.Threshold)
}

func TestLilyInterruptionBridgePrepareUnconfiguredAndError(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	svc := newLilyTestService(t, nil, settingsSvc, newTestDecisionFactory())
	adapter := lilyadapter.NewInterruption(svc)
	prep, err := adapter.Prepare(ctx)
	require.NoError(t, err)
	require.False(t, prep.Configured())

	settingsErrSvc := newTestSettingsService(t, &fakeSettingsStore{err: errors.New("disk")})
	errSvc := newLilyTestService(t, nil, settingsErrSvc, newTestDecisionFactory())
	_, err = lilyadapter.NewInterruption(errSvc).Prepare(ctx)
	require.ErrorContains(t, err, "bootstrap: arbiter config")
}

func TestLilyDefaultRetortPromptSharedWithUIAndExecution(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	require.NoError(t, settingsSvc.SelectArbiterProfile(ctx, "decision-1"))
	settingsService := ui.NewSettingsService(
		settingsSvc,
		ui.WithArbiterDefaultPrompt(lilydomain.DefaultDecisionSystemPrompt),
		ui.WithArbiterRetortDefaultPrompt(lilydomain.DefaultRetortPrompt),
	)
	dto, err := settingsService.GetSettings()
	require.NoError(t, err)
	require.Equal(t, lilydomain.DefaultDecisionSystemPrompt, dto.ArbiterDefaultPrompt)
	require.Equal(t, lilydomain.DefaultRetortPrompt, dto.ArbiterRetortDefaultPrompt)

	model := &testDecisionModel{}
	model.decideFn = func(_ context.Context, req lilyports.DecisionRequest) (lilyports.DecisionResult, error) {
		return lilyports.DecisionResult{
			Key:        req.Question.Key,
			Choice:     lilyports.DecisionKeyRetort,
			Confidence: 0.9,
			Threshold:  0.5,
		}, nil
	}
	svc := newLilyTestService(t, nil, settingsSvc, &testDecisionFactory{model: model})
	adapter := lilyadapter.NewInterruption(svc)
	prep, err := adapter.Prepare(ctx)
	require.NoError(t, err)
	got := adapter.Resolve(ctx, prep, voiceports.InterruptionInput{
		UserPhrase: "wait",
	})
	require.NoError(t, got.Err)
	require.Equal(t, dto.ArbiterRetortDefaultPrompt, got.Directive)
}

func TestLilyHistoryAdapterReturnsLastTwelveRawMessages(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	model := &lilyPromptModel{}
	env := newTestCoordinatorEnv(t, newDialogueMemStore(), model, settingsSvc)
	for i := range 7 {
		_, err := env.coord.SendText(ctx, fmt.Sprintf("m%d", i))
		require.NoError(t, err)
		env.emitter.waitFor(t, ui.EventReplyDone, i+1)
	}

	history := lilyadapter.NewHistory(env.svc)
	messages, err := history.Messages(ctx, 12)
	require.NoError(t, err)
	require.Len(t, messages, 12)
	require.Equal(t, "m1", messages[0].Text)
	require.Equal(t, "ok", messages[len(messages)-1].Text)

	empty, err := history.Messages(ctx, 0)
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestLilySharedServiceRoutesTextAndVoiceWithPromptIsolation(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	model := &lilyPromptModel{}
	env := newTestCoordinatorEnv(t, newDialogueMemStore(), model, settingsSvc)
	chatService := ui.NewChatService(chatui.NewBackend(env.coord, env.svc), env.emitter)
	adapter := dialogueadapter.New(env.coord)

	replyID, err := chatService.SendMessage("hello")
	require.NoError(t, err)
	env.emitter.waitFor(t, ui.EventReplyDone, 1)
	prompts := model.waitPrompts(t, 1)
	require.Equal(t, []string{"You are Lily."}, prompts)
	page, err := env.svc.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	require.Equal(t, convdomain.RoleUser, page.Messages[0].Message.Role())
	require.Equal(t, "hello", page.Messages[0].Message.Text())
	require.Equal(t, replyID, string(page.Messages[1].Message.ID()))

	voiceReplyID, err := adapter.SendMessages(ctx, []string{"first", "second"}, "  Be brief.  ")
	require.NoError(t, err)
	require.NotEmpty(t, voiceReplyID)
	env.emitter.waitFor(t, ui.EventReplyDone, 2)
	prompts = model.waitPrompts(t, 2)
	require.Equal(t, "You are Lily.\n\nBe brief.", prompts[1])
	page, err = env.svc.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 5)
	require.Equal(t, "first", page.Messages[2].Message.Text())
	require.Equal(t, "second", page.Messages[3].Message.Text())

	_, err = chatService.SendMessage("again")
	require.NoError(t, err)
	env.emitter.waitFor(t, ui.EventReplyDone, 3)
	prompts = model.waitPrompts(t, 3)
	require.Equal(t, "You are Lily.", prompts[2])

	require.NoError(t, settingsSvc.UpdateDefaultModelPatch(ctx, settingsapp.DefaultModelPatch{
		LLMProfile:   "openai-main",
		SystemPrompt: "You are Nova.",
	}))
	_, err = adapter.SendMessages(ctx, []string{"third"}, "")
	require.NoError(t, err)
	env.emitter.waitFor(t, ui.EventReplyDone, 4)
	prompts = model.waitPrompts(t, 4)
	require.Equal(t, "You are Nova.", prompts[3])

	_, err = chatService.SendMessage("fourth")
	require.NoError(t, err)
	env.emitter.waitFor(t, ui.EventReplyDone, 5)
	prompts = model.waitPrompts(t, 5)
	require.Equal(t, "You are Nova.", prompts[4])
}

type blockingReplyModel struct {
	started chan struct{}
	once    sync.Once
}

func newBlockingReplyModel() *blockingReplyModel {
	return &blockingReplyModel{started: make(chan struct{})}
}

func (m *blockingReplyModel) Stream(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
	m.once.Do(func() { close(m.started) })
	return &blockingReplyStream{ctx: ctx}, nil
}

func (m *blockingReplyModel) Close() error { return nil }

type blockingReplyStream struct {
	ctx context.Context
}

func (s *blockingReplyStream) Recv() (convports.ChatChunk, error) {
	<-s.ctx.Done()
	return convports.ChatChunk{}, s.ctx.Err()
}

func (s *blockingReplyStream) Close() error { return nil }

func TestUIChatBridgeCancellation(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	model := newBlockingReplyModel()
	env := newTestCoordinatorEnv(t, newDialogueMemStore(), model, settingsSvc)
	chatService := ui.NewChatService(chatui.NewBackend(env.coord, env.svc), env.emitter)

	replyID, err := chatService.SendMessage("hello")
	require.NoError(t, err)
	select {
	case <-model.started:
	case <-time.After(2 * time.Second):
		t.Fatal("model stream did not start")
	}
	require.NoError(t, chatService.CancelReply(replyID))
	env.emitter.waitFor(t, ui.EventReplyCancelled, 1)

	page, err := env.svc.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	require.Equal(t, convdomain.MessageCancelled, page.Messages[1].Message.Status())
}

func TestDialogueAdapterCancellation(t *testing.T) {
	ctx := context.Background()
	settingsSvc := newLilySettings(t)
	model := newBlockingReplyModel()
	env := newTestCoordinatorEnv(t, newDialogueMemStore(), model, settingsSvc)
	adapter := dialogueadapter.New(env.coord)

	replyID, err := adapter.SendMessages(ctx, []string{"hello"}, "")
	require.NoError(t, err)
	select {
	case <-model.started:
	case <-time.After(2 * time.Second):
		t.Fatal("model stream did not start")
	}
	require.NoError(t, adapter.CancelReply(ctx, replyID))
	env.emitter.waitFor(t, ui.EventReplyCancelled, 1)
	require.Eventually(t, func() bool {
		events := env.voice.snapshot()
		return len(events) > 0 && events[len(events)-1].Kind == voiceports.DialogueCancelled
	}, 2*time.Second, 5*time.Millisecond, "voice cancellation event")
}
