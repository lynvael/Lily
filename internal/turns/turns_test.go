package turns

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
)

type streamReply struct {
	stream conversationapp.ReplyStream
	err    error
}

type fakeStarter struct {
	mu       sync.Mutex
	replies  []streamReply
	requests []startRequest
	started  chan startRequest
	block    chan struct{}
}

type startRequest struct {
	texts     []string
	directive string
}

func (s *fakeStarter) StartTurn(
	_ context.Context,
	texts []string,
	directive string,
) (conversationapp.ReplyStream, error) {
	request := startRequest{texts: append([]string(nil), texts...), directive: directive}
	s.mu.Lock()
	s.requests = append(s.requests, request)
	if s.started != nil {
		s.started <- request
	}
	block := s.block
	var reply streamReply
	if len(s.replies) > 0 {
		reply = s.replies[0]
		s.replies = s.replies[1:]
	} else {
		reply.err = errors.New("unexpected start")
	}
	s.mu.Unlock()
	if block != nil {
		<-block
	}
	return reply.stream, reply.err
}

func (s *fakeStarter) requestSnapshot() []startRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]startRequest(nil), s.requests...)
}

type fakeCanceller struct {
	mu     sync.Mutex
	id     convdomain.MessageID
	err    error
	called int
}

func (c *fakeCanceller) CancelReply(_ context.Context, replyID convdomain.MessageID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id = replyID
	c.called++
	return c.err
}

func (c *fakeCanceller) snapshot() (convdomain.MessageID, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.id, c.called
}

type gatedStream struct {
	mu        sync.Mutex
	events    []conversationapp.ReplyEvent
	err       error
	panicAt   int
	recvCalls int
	gateAt    int
	gate      chan struct{}
	entered   chan struct{}
	enterOnce sync.Once
	closed    chan struct{}
	closeOnce sync.Once
}

func newStream(events []conversationapp.ReplyEvent, err error) *gatedStream {
	return &gatedStream{events: events, err: err, closed: make(chan struct{})}
}

func (s *gatedStream) Recv() (conversationapp.ReplyEvent, error) {
	s.mu.Lock()
	s.recvCalls++
	call := s.recvCalls
	if s.panicAt > 0 && call == s.panicAt {
		s.mu.Unlock()
		panic("recv boom")
	}
	var (
		event conversationapp.ReplyEvent
		has   bool
	)
	if len(s.events) > 0 {
		event = s.events[0]
		s.events = s.events[1:]
		has = true
	} else {
		event = conversationapp.ReplyEvent{}
	}
	err := s.err
	s.mu.Unlock()

	if s.gate != nil && call == s.gateAt {
		s.enterOnce.Do(func() {
			if s.entered != nil {
				close(s.entered)
			}
		})
		<-s.gate
	}
	if has {
		return event, nil
	}
	if err != nil {
		s.mu.Lock()
		s.err = nil
		s.mu.Unlock()
		return conversationapp.ReplyEvent{}, err
	}
	return conversationapp.ReplyEvent{}, io.EOF
}

func (s *gatedStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func (s *gatedStream) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

type recordedEvent struct {
	ev        conversationapp.ReplyEvent
	fromVoice bool
	sequence  uint64
}

type recordedSettlement struct {
	replyID string
	err     error
}

type recordingSubscriber struct {
	mu          sync.Mutex
	events      []recordedEvent
	settlements []recordedSettlement
	onEvent     func(convdomain.MessageID, conversationapp.ReplyEventKind)
}

func (s *recordingSubscriber) HandleReplyEvent(
	ev conversationapp.ReplyEvent,
	fromVoice bool,
	sequence uint64,
) {
	s.mu.Lock()
	s.events = append(s.events, recordedEvent{ev: ev, fromVoice: fromVoice, sequence: sequence})
	hook := s.onEvent
	s.mu.Unlock()
	if hook != nil {
		hook(ev.MessageID, ev.Kind)
	}
}

func (s *recordingSubscriber) HandleReplySettled(replyID string, err error) {
	s.mu.Lock()
	s.settlements = append(s.settlements, recordedSettlement{replyID: replyID, err: err})
	s.mu.Unlock()
}

func (s *recordingSubscriber) snapshot() ([]recordedEvent, []recordedSettlement) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedEvent(nil), s.events...),
		append([]recordedSettlement(nil), s.settlements...)
}

func (s *recordingSubscriber) kinds() []conversationapp.ReplyEventKind {
	events, _ := s.snapshot()
	out := make([]conversationapp.ReplyEventKind, len(events))
	for i, event := range events {
		out[i] = event.ev.Kind
	}
	return out
}

type retiringSubscriber struct {
	*recordingSubscriber
	mu         sync.Mutex
	retired    []string
	retireHook func(string)
}

func newRetiringSubscriber() *retiringSubscriber {
	return &retiringSubscriber{recordingSubscriber: &recordingSubscriber{}}
}

func (s *retiringSubscriber) RetireReplySpeech(_ context.Context, replyID string) {
	s.mu.Lock()
	s.retired = append(s.retired, replyID)
	hook := s.retireHook
	s.mu.Unlock()
	if hook != nil {
		hook(replyID)
	}
}

func (s *retiringSubscriber) retiredSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.retired...)
}

func waitSettled(t *testing.T, subscriber *recordingSubscriber, count int) []recordedSettlement {
	t.Helper()
	var settlements []recordedSettlement
	require.Eventually(t, func() bool {
		_, settlements = subscriber.snapshot()
		return len(settlements) >= count
	}, 2*time.Second, 2*time.Millisecond, "subscriber settlements")
	return settlements
}

func TestSendTextAndVoiceDispatchWithOriginAndSequence(t *testing.T) {
	id1, err := convdomain.NewMessageID()
	require.NoError(t, err)
	id2, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream1 := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id1},
		{Kind: conversationapp.ReplyDone, MessageID: id1, Text: "one"},
	}, nil)
	stream2 := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id2},
		{Kind: conversationapp.ReplyDone, MessageID: id2, Text: "two"},
	}, nil)
	starter := &fakeStarter{replies: []streamReply{{stream: stream1}, {stream: stream2}}}
	ui := &recordingSubscriber{}
	voice := &recordingSubscriber{}
	coord := New(starter, &fakeCanceller{}, nil, ui, voice)

	got1, err := coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	require.Equal(t, id1, got1)
	waitSettled(t, ui, 1)

	got2, err := coord.SendVoice(context.Background(), []string{"a", "b"}, "brief")
	require.NoError(t, err)
	require.Equal(t, string(id2), got2)
	waitSettled(t, ui, 2)
	waitSettled(t, voice, 2)

	requests := starter.requestSnapshot()
	require.Len(t, requests, 2)
	require.Equal(t, []string{"hello"}, requests[0].texts)
	require.Empty(t, requests[0].directive)
	require.Equal(t, []string{"a", "b"}, requests[1].texts)
	require.Equal(t, "brief", requests[1].directive)

	uiEvents, _ := ui.snapshot()
	require.Len(t, uiEvents, 4)
	require.False(t, uiEvents[0].fromVoice)
	require.Equal(t, uint64(1), uiEvents[0].sequence)
	require.False(t, uiEvents[1].fromVoice)
	require.Equal(t, uint64(1), uiEvents[1].sequence)
	require.True(t, uiEvents[2].fromVoice)
	require.Equal(t, uint64(2), uiEvents[2].sequence)
	require.True(t, uiEvents[3].fromVoice)
	require.Equal(t, uint64(2), uiEvents[3].sequence)

	voiceEvents, _ := voice.snapshot()
	require.Len(t, voiceEvents, 4)
	require.Equal(t, []conversationapp.ReplyEventKind{
		conversationapp.ReplyStarted, conversationapp.ReplyDone,
		conversationapp.ReplyStarted, conversationapp.ReplyDone,
	}, voice.kinds())
}

func TestSendFailuresCloseStreamsAndDoNotDispatch(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	startErr := errors.New("start failed")
	recvErr := errors.New("recv failed")
	cases := []struct {
		name      string
		stream    *gatedStream
		starterEr error
		wantErr   string
	}{
		{
			name:      "starter error",
			starterEr: startErr,
			wantErr:   startErr.Error(),
		},
		{
			name:    "initial recv error",
			stream:  newStream(nil, recvErr),
			wantErr: recvErr.Error(),
		},
		{
			name: "initial recv panic",
			stream: func() *gatedStream {
				s := newStream(nil, nil)
				s.panicAt = 1
				return s
			}(),
			wantErr: "reply stream panic",
		},
		{
			name:    "immediate failed with error",
			stream:  newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyFailed, Err: recvErr}}, nil),
			wantErr: recvErr.Error(),
		},
		{
			name:    "immediate failed without error",
			stream:  newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyFailed}}, nil),
			wantErr: "reply failed",
		},
		{
			name:    "immediate cancelled",
			stream:  newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyCancelled}}, nil),
			wantErr: "reply cancelled",
		},
		{
			name:    "missing reply id",
			stream:  newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyStarted}}, nil),
			wantErr: "bootstrap: reply started without message id",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			starter := &fakeStarter{replies: []streamReply{{stream: tc.stream, err: tc.starterEr}}}
			subscriber := &recordingSubscriber{}
			coord := New(starter, &fakeCanceller{}, nil, subscriber)
			_, err := coord.SendText(context.Background(), "hello")
			require.ErrorContains(t, err, tc.wantErr)
			if tc.stream != nil {
				require.True(t, tc.stream.isClosed(), "stream must close on rejected start")
			}
			events, settlements := subscriber.snapshot()
			require.Empty(t, events)
			require.Empty(t, settlements)
		})
	}

	t.Run("ctx canceled before starter", func(t *testing.T) {
		starter := &fakeStarter{}
		coord := New(starter, &fakeCanceller{}, nil, &recordingSubscriber{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := coord.SendText(ctx, "hello")
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, starter.requestSnapshot())
	})

	t.Run("valid message id dispatches started", func(t *testing.T) {
		stream := newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyStarted, MessageID: id}}, nil)
		starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
		subscriber := &recordingSubscriber{}
		coord := New(starter, &fakeCanceller{}, nil, subscriber)
		_, err := coord.SendText(context.Background(), "hello")
		require.NoError(t, err)
		require.NotEmpty(t, subscriber.kinds())
	})

	t.Run("invalid reply id wraps parse error", func(t *testing.T) {
		stream := newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyStarted, MessageID: "bogus"}}, nil)
		starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
		coord := New(starter, &fakeCanceller{}, nil, &recordingSubscriber{})
		_, err := coord.SendText(context.Background(), "hello")
		require.ErrorContains(t, err, "bootstrap: send text")
	})
}

func TestPumpTransportErrorEmitsFailureClosesAndSettles(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	transportErr := errors.New("transport broke")
	stream := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDelta, MessageID: id, Delta: "hi"},
	}, transportErr)
	starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
	ui := &recordingSubscriber{}
	voice := newRetiringSubscriber()
	coord := New(starter, &fakeCanceller{}, nil, ui, voice)

	_, err = coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	settlements := waitSettled(t, ui, 1)
	require.Equal(t, string(id), settlements[0].replyID)
	require.ErrorIs(t, settlements[0].err, transportErr)
	require.True(t, stream.isClosed())

	require.Equal(t, []conversationapp.ReplyEventKind{
		conversationapp.ReplyStarted,
		conversationapp.ReplyDelta,
		conversationapp.ReplyFailed,
	}, ui.kinds())
	uiEvents, _ := ui.snapshot()
	require.ErrorIs(t, uiEvents[2].ev.Err, transportErr)
	require.Equal(t, ui.kinds(), voice.kinds())
}

func TestPumpEOFWithoutTerminalBecomesUnexpectedEOF(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
	}, nil)
	starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
	subscriber := &recordingSubscriber{}
	coord := New(starter, &fakeCanceller{}, nil, subscriber)

	_, err = coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	settlements := waitSettled(t, subscriber, 1)
	require.ErrorIs(t, settlements[0].err, io.EOF)
	events, _ := subscriber.snapshot()
	require.Len(t, events, 2)
	require.Equal(t, conversationapp.ReplyFailed, events[1].ev.Kind)
	require.ErrorIs(t, events[1].ev.Err, io.ErrUnexpectedEOF)
}

func TestPumpPanicRecoversEmitsFailureAndSettles(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	stream := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDelta, MessageID: id, Delta: "hi"},
	}, nil)
	stream.panicAt = 3
	starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
	subscriber := &recordingSubscriber{}
	coord := New(starter, &fakeCanceller{}, nil, subscriber)

	_, err = coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	settlements := waitSettled(t, subscriber, 1)
	require.ErrorContains(t, settlements[0].err, "panic")
	require.True(t, stream.isClosed())
	require.Equal(t, []conversationapp.ReplyEventKind{
		conversationapp.ReplyStarted,
		conversationapp.ReplyDelta,
		conversationapp.ReplyFailed,
	}, subscriber.kinds())
}

func TestTerminalEventSuppressesSyntheticFailure(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	afterTerminal := errors.New("late transport error")
	stream := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id},
		{Kind: conversationapp.ReplyDone, MessageID: id, Text: "ok"},
	}, afterTerminal)
	starter := &fakeStarter{replies: []streamReply{{stream: stream}}}
	subscriber := &recordingSubscriber{}
	coord := New(starter, &fakeCanceller{}, nil, subscriber)

	_, err = coord.SendText(context.Background(), "hello")
	require.NoError(t, err)
	settlements := waitSettled(t, subscriber, 1)
	require.ErrorIs(t, settlements[0].err, afterTerminal)
	require.Equal(t, []conversationapp.ReplyEventKind{
		conversationapp.ReplyStarted,
		conversationapp.ReplyDone,
	}, subscriber.kinds())
}

func TestAdmissionRetiresPreviousAndWaitsForPumpBeforeNextDispatch(t *testing.T) {
	id1, err := convdomain.NewMessageID()
	require.NoError(t, err)
	id2, err := convdomain.NewMessageID()
	require.NoError(t, err)
	gate := make(chan struct{})
	reachedGate := make(chan struct{})
	stream1 := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id1},
		{Kind: conversationapp.ReplyDelta, MessageID: id1, Delta: "one"},
		{Kind: conversationapp.ReplyDone, MessageID: id1, Text: "one"},
	}, nil)
	stream1.gateAt = 3
	stream1.gate = gate
	stream1.entered = reachedGate
	stream2 := newStream([]conversationapp.ReplyEvent{
		{Kind: conversationapp.ReplyStarted, MessageID: id2},
		{Kind: conversationapp.ReplyDone, MessageID: id2, Text: "two"},
	}, nil)
	starter := &fakeStarter{replies: []streamReply{{stream: stream1}, {stream: stream2}}}

	var orderMu sync.Mutex
	var order []string
	record := func(value string) {
		orderMu.Lock()
		order = append(order, value)
		orderMu.Unlock()
	}
	ui := &recordingSubscriber{onEvent: func(_ convdomain.MessageID, kind conversationapp.ReplyEventKind) {
		if kind == conversationapp.ReplyDone {
			record("done")
		}
	}}
	voice := newRetiringSubscriber()
	voice.onEvent = func(id convdomain.MessageID, kind conversationapp.ReplyEventKind) {
		if id == id2 && kind == conversationapp.ReplyStarted {
			record("second-started")
		}
	}
	voice.retireHook = func(id string) { record("retire:" + id) }
	coord := New(starter, &fakeCanceller{}, nil, ui, voice)

	_, err = coord.SendText(context.Background(), "first")
	require.NoError(t, err)
	select {
	case <-reachedGate:
	case <-time.After(2 * time.Second):
		t.Fatal("first pump did not reach gate")
	}

	secondDone := make(chan error, 1)
	go func() {
		_, sendErr := coord.SendText(context.Background(), "second")
		secondDone <- sendErr
	}()
	require.Eventually(t, func() bool {
		orderMu.Lock()
		defer orderMu.Unlock()
		return len(order) > 0 && order[0] == "retire:"+string(id1)
	}, 2*time.Second, 2*time.Millisecond, "retire previous before wait")
	select {
	case err := <-secondDone:
		t.Fatalf("second turn admitted before previous pump finished: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(gate)
	select {
	case err := <-secondDone:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("second send did not finish")
	}
	waitSettled(t, ui, 2)
	require.Eventually(t, func() bool {
		orderMu.Lock()
		defer orderMu.Unlock()
		return len(order) >= 3 && order[2] == "second-started"
	}, 2*time.Second, 2*time.Millisecond, "second started dispatched")

	orderMu.Lock()
	gotOrder := append([]string(nil), order...)
	orderMu.Unlock()
	require.GreaterOrEqual(t, len(gotOrder), 3)
	require.Equal(t, []string{
		"retire:" + string(id1),
		"done",
		"second-started",
	}, gotOrder[:3])

	require.Equal(t, []string{string(id1)}, voice.retiredSnapshot())
	voiceEvents, _ := voice.snapshot()
	require.NotEmpty(t, voiceEvents)
	for _, event := range voiceEvents {
		switch event.ev.MessageID {
		case id1:
			require.Equal(t, uint64(1), event.sequence)
		case id2:
			require.Equal(t, uint64(2), event.sequence)
		}
	}
}

func TestConcurrentSendsSerializeAdmission(t *testing.T) {
	id1, err := convdomain.NewMessageID()
	require.NoError(t, err)
	id2, err := convdomain.NewMessageID()
	require.NoError(t, err)
	starter := &fakeStarter{
		replies: []streamReply{
			{stream: newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyStarted, MessageID: id1}}, nil)},
			{stream: newStream([]conversationapp.ReplyEvent{{Kind: conversationapp.ReplyStarted, MessageID: id2}}, nil)},
		},
		started: make(chan startRequest, 2),
		block:   make(chan struct{}),
	}
	coord := New(starter, &fakeCanceller{}, nil)
	firstDone := make(chan error, 1)
	go func() {
		_, sendErr := coord.SendText(context.Background(), "first")
		firstDone <- sendErr
	}()
	select {
	case <-starter.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first starter not called")
	}
	secondStarted := make(chan struct{})
	go func() {
		_, _ = coord.SendText(context.Background(), "second")
		close(secondStarted)
	}()
	select {
	case <-secondStarted:
		t.Fatal("second send entered while first admission held")
	case <-time.After(30 * time.Millisecond):
	}
	close(starter.block)
	select {
	case err := <-firstDone:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("first send did not finish")
	}
	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("second send did not finish")
	}
	<-starter.started // second StartTurn reached after first released
	require.Len(t, starter.requestSnapshot(), 2)
}

func TestCancelReplyDelegatesToCanceller(t *testing.T) {
	id, err := convdomain.NewMessageID()
	require.NoError(t, err)
	cancelErr := errors.New("cancel failed")
	canceller := &fakeCanceller{err: cancelErr}
	coord := New(&fakeStarter{}, canceller, nil)
	require.ErrorIs(t, coord.CancelReply(context.Background(), id), cancelErr)
	got, calls := canceller.snapshot()
	require.Equal(t, id, got)
	require.Equal(t, 1, calls)
}
