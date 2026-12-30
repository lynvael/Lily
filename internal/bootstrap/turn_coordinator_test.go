package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	chatui "github.com/lynvael/Lily/internal/bootstrap/internal/chatui"
	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	"github.com/lynvael/Lily/internal/ui"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type coordRepo struct {
	mu         sync.Mutex
	beginCalls int
	finalCalls int
	active     convdomain.MessageID
	messages   []convdomain.Message
}

func (r *coordRepo) BeginTurn(_ context.Context, turn convdomain.Turn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.beginCalls++
	if r.active != "" {
		return convdomain.ErrGenerationInProgress
	}
	r.active = turn.Reply.ID()
	r.messages = append(r.messages, turn.Reply.Message())
	return nil
}
func (r *coordRepo) AppendUserMessages(_ context.Context, messages []convdomain.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != "" {
		return convdomain.ErrGenerationInProgress
	}
	for _, message := range messages {
		if message.Role() != convdomain.RoleUser || message.Status() != convdomain.MessageCompleted {
			return convdomain.ErrInvalidMessageState
		}
		r.messages = append(r.messages, message)
	}
	return nil
}

func (r *coordRepo) CheckpointReply(_ context.Context, reply convdomain.Reply) error {
	return nil
}
func (r *coordRepo) FinalizeReply(_ context.Context, reply convdomain.Reply) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finalCalls++
	for i := range r.messages {
		if r.messages[i].ID() == reply.ID() {
			r.messages[i] = reply.Message()
		}
	}
	if r.active == reply.ID() {
		r.active = ""
	}
	return nil
}
func (r *coordRepo) RecoverInterrupted(context.Context, time.Time) error { return nil }
func (r *coordRepo) ReadHistory(context.Context, convports.HistoryPageQuery) (convports.HistoryPage, error) {
	return convports.HistoryPage{Messages: []convports.HistoryMessage{}}, nil
}
func (r *coordRepo) ContextGroups(context.Context, convports.ContextQuery) (convports.ContextPage, error) {
	return convports.ContextPage{Groups: []convports.ContextGroup{}}, nil
}
func (r *coordRepo) ReadTail(context.Context, int) ([]convports.RecentMessage, error) {
	return nil, nil
}
func (r *coordRepo) LatestAssistantStats(context.Context) (*convdomain.ReplyStats, error) {
	return nil, nil
}
func (r *coordRepo) beginCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.beginCalls
}

type coordModel struct {
	blocks  chan struct{}
	started chan struct{}
	err     error
}

func (m *coordModel) Stream(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
	if m.err != nil {
		return nil, m.err
	}
	select {
	case m.started <- struct{}{}:
	default:
	}
	return &coordStream{ctx: ctx, model: m}, nil
}
func (m *coordModel) Close() error { return nil }

type coordStream struct {
	ctx   context.Context
	model *coordModel
	sent  bool
}

func (s *coordStream) Recv() (convports.ChatChunk, error) {
	if s.sent {
		return convports.ChatChunk{}, io.EOF
	}
	select {
	case <-s.ctx.Done():
		return convports.ChatChunk{}, s.ctx.Err()
	case <-s.model.blocks:
		s.sent = true
		return convports.ChatChunk{TextDelta: "hello", FinishReason: convports.FinishStop}, nil
	}
}
func (s *coordStream) Close() error { return nil }

type coordFactory struct {
	model *coordModel
	err   error
}

func (f *coordFactory) Build(context.Context, engines.ProfileID) (convports.ChatModel, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.model, nil
}

type coordProfiles struct{}

func (coordProfiles) ActiveModelProfile(context.Context) (convdomain.ModelProfile, error) {
	return convdomain.ModelProfile{
		LLMProfile: "llm", SystemPrompt: "sys", Params: convdomain.DefaultGenerationParams(),
	}, nil
}
func (coordProfiles) PreserveThinking(context.Context) (bool, error) { return true, nil }

type coordTools struct{}

func (coordTools) Definitions() []convports.ToolDefinition { return nil }
func (coordTools) Execute(context.Context, convports.ToolCall) convports.ToolResult[conversationapp.ReplyEvent] {
	return convports.ToolResult[conversationapp.ReplyEvent]{}
}

type coordHistory struct{}

func (coordHistory) Messages(context.Context, int) ([]lilyports.DialogueMessage, error) {
	return nil, nil
}

type coordSettings struct{}

func (coordSettings) InterruptionSettings(context.Context) (lilyports.InterruptionSettings, error) {
	return lilyports.InterruptionSettings{}, nil
}

type coordDecisionFactory struct{}

func (coordDecisionFactory) Build(context.Context, engines.ProfileID) (lilyports.DecisionModel, error) {
	return nil, errors.New("unused")
}

type coordEmitter struct {
	mu     sync.Mutex
	events []string
	raw    []any
	onEmit func(name string)
}

func (e *coordEmitter) Emit(name string, data any) {
	e.mu.Lock()
	e.events = append(e.events, name)
	e.raw = append(e.raw, data)
	hook := e.onEmit
	e.mu.Unlock()
	if hook != nil {
		hook(name)
	}
}

type coordVoice struct {
	mu         sync.Mutex
	events     []voiceports.DialogueEvent
	settledID  string
	settledErr error
	onEvent    func(voiceports.DialogueEvent)
}

func (v *coordVoice) HandleReplyEvent(ev voiceports.DialogueEvent) {
	v.mu.Lock()
	v.events = append(v.events, ev)
	hook := v.onEvent
	v.mu.Unlock()
	if hook != nil {
		hook(ev)
	}
}
func (v *coordVoice) HandleReplySettled(replyID string, err error) {
	v.mu.Lock()
	v.settledID = replyID
	v.settledErr = err
	v.mu.Unlock()
}

func (v *coordVoice) settledSnapshot() (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.settledID, v.settledErr
}

func newCoordinatorFixture(t *testing.T, model *coordModel) (*turnCoordinator, *coordRepo, *coordEmitter, *coordVoice) {
	t.Helper()
	repo := &coordRepo{}
	conv := conversationapp.NewService(repo, &coordFactory{model: model}, coordProfiles{}, coordTools{},
		conversationapp.WithLogger(slog.New(slog.DiscardHandler)))
	lily, err := lilyapp.New(
		lilydomain.NewLily(),
		lilyadapter.NewGeneration(conv),
		lilyapp.WithInterruptionSettings(coordSettings{}),
		lilyapp.WithHistory(coordHistory{}),
		lilyapp.WithDecisionModels(coordDecisionFactory{}),
		lilyapp.WithLogger(slog.New(slog.DiscardHandler)),
	)
	require.NoError(t, err)
	em := &coordEmitter{}
	sink := ui.NewReplyEventSink(em, nil)
	coordinator := newTurnCoordinator(conv, lily, sink, slog.New(slog.DiscardHandler))
	voice := &coordVoice{}
	coordinator.setVoice(voice)
	return coordinator, repo, em, voice
}

type coordFakeGeneration struct {
	stream conversationapp.ReplyStream
	err    error
}

func (g *coordFakeGeneration) SendUserMessages(
	context.Context,
	lilyports.SendUserMessagesCommand,
) (conversationapp.ReplyStream, error) {
	return g.stream, g.err
}
func (g *coordFakeGeneration) CancelReply(context.Context, string) error { return nil }

type coordFakeStream struct {
	mu        sync.Mutex
	events    []conversationapp.ReplyEvent
	err       error
	panicAt   int
	recvCalls int
	closed    chan struct{}
	closeOnce sync.Once
}

func newCoordFakeStream(events []conversationapp.ReplyEvent, err error) *coordFakeStream {
	return &coordFakeStream{events: events, err: err, closed: make(chan struct{})}
}
func (s *coordFakeStream) Recv() (conversationapp.ReplyEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recvCalls++
	if s.panicAt > 0 && s.recvCalls == s.panicAt {
		panic("recv boom")
	}
	if len(s.events) > 0 {
		ev := s.events[0]
		s.events = s.events[1:]
		return ev, nil
	}
	if s.err != nil {
		err := s.err
		s.err = nil
		return conversationapp.ReplyEvent{}, err
	}
	return conversationapp.ReplyEvent{}, io.EOF
}
func (s *coordFakeStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}
func (s *coordFakeStream) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

func newCoordinatorForStream(
	t *testing.T,
	stream conversationapp.ReplyStream,
) (*turnCoordinator, *coordEmitter, *coordVoice, *coordFakeStream) {
	t.Helper()
	fake, ok := stream.(*coordFakeStream)
	require.True(t, ok)
	lily, err := lilyapp.New(
		lilydomain.NewLily(),
		&coordFakeGeneration{stream: stream},
		lilyapp.WithInterruptionSettings(coordSettings{}),
		lilyapp.WithHistory(coordHistory{}),
		lilyapp.WithDecisionModels(coordDecisionFactory{}),
		lilyapp.WithLogger(slog.New(slog.DiscardHandler)),
	)
	require.NoError(t, err)
	em := &coordEmitter{}
	coordinator := newTurnCoordinator(nil, lily, ui.NewReplyEventSink(em, nil), slog.New(slog.DiscardHandler))
	voice := &coordVoice{}
	coordinator.setVoice(voice)
	return coordinator, em, voice, fake
}

func waitForVoiceSettled(t *testing.T, voice *coordVoice) (string, error) {
	t.Helper()
	var id string
	var err error
	require.Eventually(t, func() bool {
		id, err = voice.settledSnapshot()
		return id != ""
	}, 2*time.Second, 5*time.Millisecond, "voice reply settlement")
	return id, err
}

func TestCoordinatorPumpTransportErrorEmitsFailedClosesAndSettles(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	transportErr := errors.New("transport broke")
	stream := newCoordFakeStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDelta, MessageID: id, Delta: "hi"},
	}, transportErr)
	coord, em, voice, stream := newCoordinatorForStream(t, stream)

	gotID, err := coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	require.Equal(t, id, gotID)

	settledID, settledErr := waitForVoiceSettled(t, voice)
	require.Equal(t, string(id), settledID)
	require.ErrorIs(t, settledErr, transportErr)
	require.True(t, stream.isClosed(), "pump must close the stream on transport error")

	em.mu.Lock()
	defer em.mu.Unlock()
	require.Equal(t, []string{ui.EventReplyStarted, ui.EventReplyDelta, ui.EventReplyFailed}, em.events)
	failed, ok := em.raw[2].(ui.ReplyFailedPayload)
	require.True(t, ok)
	require.Equal(t, string(id), failed.MessageID)
	require.Equal(t, "transport broke", failed.Error)

	voice.mu.Lock()
	defer voice.mu.Unlock()
	require.Contains(t, kindsOfVoice(voice.events), voiceports.DialogueFailed)
}

func TestCoordinatorPumpRecvPanicClosesStreamAndSettles(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newCoordFakeStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDelta, MessageID: id, Delta: "hi"},
	}, nil)
	stream.panicAt = 2
	coord, em, voice, stream := newCoordinatorForStream(t, stream)

	gotID, err := coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	require.Equal(t, id, gotID)

	settledID, settledErr := waitForVoiceSettled(t, voice)
	require.Equal(t, string(id), settledID)
	require.ErrorContains(t, settledErr, "panic")
	require.True(t, stream.isClosed(), "pump must close the stream after a Recv panic")

	em.mu.Lock()
	defer em.mu.Unlock()
	require.Contains(t, em.events, ui.EventReplyFailed)
	failed, ok := em.raw[len(em.raw)-1].(ui.ReplyFailedPayload)
	require.True(t, ok)
	require.Equal(t, string(id), failed.MessageID)
	require.Contains(t, failed.Error, "panic")
}

func TestCoordinatorPumpEOFWithoutTerminalEmitsFailure(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newCoordFakeStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
	}, nil)
	coord, em, voice, stream := newCoordinatorForStream(t, stream)

	_, err = coord.SendText(context.Background(), "hello")
	require.NoError(t, err)

	settledID, settledErr := waitForVoiceSettled(t, voice)
	require.Equal(t, string(id), settledID)
	require.ErrorIs(t, settledErr, io.EOF)
	require.True(t, stream.isClosed())

	em.mu.Lock()
	defer em.mu.Unlock()
	require.Equal(t, []string{ui.EventReplyStarted, ui.EventReplyFailed}, em.events)
	failed, ok := em.raw[1].(ui.ReplyFailedPayload)
	require.True(t, ok)
	require.Equal(t, "unexpected EOF", failed.Error)
}

func TestCoordinatorImmediateReplyFailedWithoutError(t *testing.T) {
	stream := newCoordFakeStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyFailed}}, nil)
	coord, em, voice, stream := newCoordinatorForStream(t, stream)
	chatSvc := ui.NewChatService(chatui.NewBackend(coord, nil), em)

	_, err := chatSvc.SendMessage("hello")
	require.EqualError(t, err, "ui: send message: reply failed")
	require.NotContains(t, err.Error(), "%!w")
	require.True(t, stream.isClosed(), "send must close the stream on immediate failure")

	em.mu.Lock()
	require.Empty(t, em.events)
	em.mu.Unlock()
	voice.mu.Lock()
	require.Empty(t, voice.events)
	require.Empty(t, voice.settledID)
	voice.mu.Unlock()
}

func TestCoordinatorStartRecvPanicClosesStream(t *testing.T) {
	stream := newCoordFakeStream(nil, nil)
	stream.panicAt = 1
	coord, _, _, stream := newCoordinatorForStream(t, stream)

	_, err := coord.SendText(context.Background(), "hello")
	require.ErrorContains(t, err, "panic")
	require.True(t, stream.isClosed(), "send must close the stream after a start Recv panic")
}

func TestCoordinatorSharedReaderEmitsStartedAfterBeginAndDispatchesOnce(t *testing.T) {
	model := &coordModel{
		blocks:  make(chan struct{}),
		started: make(chan struct{}, 1),
	}
	coord, repo, em, voice := newCoordinatorFixture(t, model)
	startedAfterBegin := false
	var (
		orderMu sync.Mutex
		order   []string
	)
	em.onEmit = func(name string) {
		if name == ui.EventReplyStarted {
			startedAfterBegin = repo.beginCount() == 1
			orderMu.Lock()
			order = append(order, "ui")
			orderMu.Unlock()
		}
	}
	voice.onEvent = func(ev voiceports.DialogueEvent) {
		if ev.Kind == voiceports.DialogueStarted {
			startedAfterBegin = startedAfterBegin && repo.beginCount() == 1
			orderMu.Lock()
			order = append(order, "voice")
			orderMu.Unlock()
		}
	}

	id, err := coord.SendText(context.Background(), "hi")
	require.NoError(t, err)
	require.NotEmpty(t, id)
	require.True(t, startedAfterBegin)
	orderMu.Lock()
	require.Equal(t, []string{"ui", "voice"}, order, "UI subscriber must dispatch before voice")
	orderMu.Unlock()
	em.mu.Lock()
	require.Equal(t, []string{ui.EventReplyStarted}, em.events)
	em.mu.Unlock()
	voice.mu.Lock()
	require.Len(t, voice.events, 1)
	require.Equal(t, voiceports.DialogueStarted, voice.events[0].Kind)
	require.Equal(t, string(id), voice.events[0].MessageID)
	require.Len(t, voice.events[0].UserMessageIDs, 1)
	require.False(t, voice.events[0].FromVoice)
	require.Equal(t, uint64(1), voice.events[0].AdmissionSeq)
	voice.mu.Unlock()

	// A second send while active is rejected and must not emit or interrupt.
	_, err = coord.SendText(context.Background(), "again")
	require.ErrorIs(t, err, convdomain.ErrGenerationInProgress)
	em.mu.Lock()
	require.Len(t, em.events, 1)
	em.mu.Unlock()
	voice.mu.Lock()
	require.Len(t, voice.events, 1)
	voice.mu.Unlock()

	close(model.blocks)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		voice.mu.Lock()
		done := voice.settledID == string(id)
		voice.mu.Unlock()
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	voice.mu.Lock()
	require.Equal(t, string(id), voice.settledID)
	require.Contains(t, kindsOfVoice(voice.events), voiceports.DialogueDone)
	voice.mu.Unlock()
	em.mu.Lock()
	require.Contains(t, em.events, ui.EventReplyDelta)
	require.Contains(t, em.events, ui.EventReplyDone)
	for _, raw := range em.raw {
		data, marshalErr := json.Marshal(raw)
		require.NoError(t, marshalErr)
		require.NotContains(t, string(data), "conversationId")
	}
	em.mu.Unlock()
	require.NoError(t, coord.CancelReply(context.Background(), id))
}

func TestCoordinatorModelBuildFailureEmitsNothing(t *testing.T) {
	repo := &coordRepo{}
	conv := conversationapp.NewService(repo, &coordFactory{err: errors.New("build failed")}, coordProfiles{}, coordTools{},
		conversationapp.WithLogger(slog.New(slog.DiscardHandler)))
	lily, err := lilyapp.New(
		lilydomain.NewLily(), lilyadapter.NewGeneration(conv),
		lilyapp.WithInterruptionSettings(coordSettings{}),
		lilyapp.WithHistory(coordHistory{}),
		lilyapp.WithDecisionModels(coordDecisionFactory{}),
		lilyapp.WithLogger(slog.New(slog.DiscardHandler)),
	)
	require.NoError(t, err)
	em := &coordEmitter{}
	coord := newTurnCoordinator(conv, lily, ui.NewReplyEventSink(em, nil), slog.New(slog.DiscardHandler))
	voice := &coordVoice{}
	coord.setVoice(voice)
	_, err = coord.SendText(context.Background(), "hi")
	require.Error(t, err)
	require.Zero(t, repo.beginCount())
	em.mu.Lock()
	require.Empty(t, em.events)
	em.mu.Unlock()
	voice.mu.Lock()
	require.Empty(t, voice.events)
	voice.mu.Unlock()
}

func TestCoordinatorMarksVoiceOriginAndSequence(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newCoordFakeStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDone, MessageID: id, Text: "ok"},
	}, nil)
	coord, _, voice, _ := newCoordinatorForStream(t, stream)
	_, err = coord.SendVoice(context.Background(), []string{"voice"}, "")
	require.NoError(t, err)
	_, _ = waitForVoiceSettled(t, voice)
	voice.mu.Lock()
	defer voice.mu.Unlock()
	require.NotEmpty(t, voice.events)
	for _, ev := range voice.events {
		require.True(t, ev.FromVoice)
		require.Equal(t, uint64(1), ev.AdmissionSeq)
	}
}

func TestCoordinatorDeliversPreviousTerminalBeforeNextStarted(t *testing.T) {
	model := &coordModel{
		blocks:  make(chan struct{}),
		started: make(chan struct{}, 4),
	}
	coord, repo, em, voice := newCoordinatorFixture(t, model)
	deltaEntered := make(chan struct{})
	releaseDelta := make(chan struct{})
	var hookMu sync.Mutex
	var firstID string
	var firstStarted, firstDelta, firstDone int64
	voice.onEvent = func(ev voiceports.DialogueEvent) {
		hookMu.Lock()
		id := firstID
		if id == "" && ev.Kind == voiceports.DialogueStarted {
			firstID = ev.MessageID
			id = firstID
		}
		hookMu.Unlock()
		switch ev.Kind {
		case voiceports.DialogueStarted:
			if ev.MessageID == id {
				atomic.AddInt64(&firstStarted, 1)
			}
		case voiceports.DialogueDelta:
			if ev.MessageID == id {
				atomic.AddInt64(&firstDelta, 1)
				select {
				case <-deltaEntered:
				default:
					close(deltaEntered)
					<-releaseDelta
				}
			}
		case voiceports.DialogueDone:
			if ev.MessageID == id {
				atomic.AddInt64(&firstDone, 1)
			}
		case voiceports.DialogueReasoning, voiceports.DialogueToolCallEvent,
			voiceports.DialogueFailed, voiceports.DialogueCancelled:
		}
	}
	replyID1, err := coord.SendText(context.Background(), "first")
	require.NoError(t, err)
	hookMu.Lock()
	require.Equal(t, string(replyID1), firstID)
	hookMu.Unlock()
	close(model.blocks)
	select {
	case <-deltaEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("first delta dispatch did not start")
	}
	require.Eventually(t, func() bool {
		repo.mu.Lock()
		defer repo.mu.Unlock()
		return repo.finalCalls == 1
	}, 3*time.Second, 2*time.Millisecond, "first reply finalized")

	secondDone := make(chan struct {
		id  convdomain.MessageID
		err error
	}, 1)
	go func() {
		for attempt := 0; ; attempt++ {
			id, sendErr := coord.SendText(context.Background(), "second")
			if errors.Is(sendErr, convdomain.ErrGenerationInProgress) && attempt < 1000 {
				time.Sleep(2 * time.Millisecond)
				continue
			}
			secondDone <- struct {
				id  convdomain.MessageID
				err error
			}{id: id, err: sendErr}
			return
		}
	}()
	require.Eventually(t, func() bool {
		repo.mu.Lock()
		defer repo.mu.Unlock()
		return repo.beginCalls == 2
	}, 3*time.Second, 2*time.Millisecond, "second turn accepted after first finalized")
	hookMu.Lock()
	require.Zero(t, atomic.LoadInt64(&firstDone), "second Started must wait for previous terminal dispatch")
	require.NotEmpty(t, firstID)
	require.Equal(t, string(replyID1), firstID)
	hookMu.Unlock()

	close(releaseDelta)
	var second struct {
		id  convdomain.MessageID
		err error
	}
	select {
	case second = <-secondDone:
	case <-time.After(3 * time.Second):
		t.Fatal("second SendText deadlocked")
	}
	require.NoError(t, second.err)
	require.NotEqual(t, replyID1, second.id)
	require.Eventually(t, func() bool {
		em.mu.Lock()
		defer em.mu.Unlock()
		done := 0
		for _, name := range em.events {
			if name == ui.EventReplyDone {
				done++
			}
		}
		return atomic.LoadInt64(&firstDone) == 1 && done >= 1
	}, 3*time.Second, 2*time.Millisecond, "old terminal then new reply")
	require.Equal(t, int64(1), atomic.LoadInt64(&firstStarted))
	require.Equal(t, int64(1), atomic.LoadInt64(&firstDelta))
	require.Eventually(t, func() bool {
		voice.mu.Lock()
		defer voice.mu.Unlock()
		return voice.settledID == string(second.id)
	}, 3*time.Second, 2*time.Millisecond, "second reply settled")

	voice.mu.Lock()
	defer voice.mu.Unlock()
	var secondStartedIndex, firstDoneIndex = -1, -1
	for i, ev := range voice.events {
		if ev.MessageID == string(replyID1) && ev.Kind == voiceports.DialogueDone {
			firstDoneIndex = i
		}
		if ev.MessageID == string(second.id) && ev.Kind == voiceports.DialogueStarted {
			secondStartedIndex = i
			require.Equal(t, uint64(2), ev.AdmissionSeq)
		}
	}
	require.GreaterOrEqual(t, firstDoneIndex, 0)
	require.GreaterOrEqual(t, secondStartedIndex, 0)
	require.Less(t, firstDoneIndex, secondStartedIndex, "old terminal must dispatch before new Started")
}

func kindsOfVoice(events []voiceports.DialogueEvent) []voiceports.DialogueEventKind {
	out := make([]voiceports.DialogueEventKind, len(events))
	for i, ev := range events {
		out[i] = ev.Kind
	}
	return out
}
