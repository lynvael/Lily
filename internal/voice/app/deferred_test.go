package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type trackedDialogueStream struct {
	stream dialogueStream
	mu     sync.Mutex
	ended  bool
}

func (s *trackedDialogueStream) markEnded() {
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
}

func (s *trackedDialogueStream) isEnded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

func (s *trackedDialogueStream) Recv() (ports.DialogueEvent, error) {
	ev, err := s.stream.Recv()
	if err != nil {
		s.markEnded()
	} else if ev.Kind == ports.DialogueDone || ev.Kind == ports.DialogueFailed || ev.Kind == ports.DialogueCancelled {
		s.markEnded()
	}
	return ev, err
}

func (s *trackedDialogueStream) Close() error { return s.stream.Close() }

// hookDialogue wraps a Dialogue with optional hooks.
type hookDialogue struct {
	base     ports.Dialogue
	sendFn   func(ctx context.Context, conversationID string, texts []string, directive string) (dialogueStream, error)
	appendFn func(ctx context.Context, texts []string) ([]string, error)

	mu      sync.Mutex
	svc     *Service
	sink    *recordingSink
	streams map[string]*trackedDialogueStream
	nextID  int
}

func (h *hookDialogue) bind(svc *Service, sink *recordingSink) {
	h.mu.Lock()
	h.svc = svc
	h.sink = sink
	h.mu.Unlock()
	if binder, ok := h.base.(interface {
		bind(*Service, *recordingSink)
	}); ok {
		binder.bind(svc, sink)
	}
}

func (h *hookDialogue) allocID() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	return fmt.Sprintf("msg_hook_%d", h.nextID)
}

func (h *hookDialogue) SendMessages(ctx context.Context, texts []string, directive string) (string, error) {
	if h.sendFn == nil {
		return h.base.SendMessages(ctx, texts, directive)
	}
	raw, err := h.sendFn(ctx, "", texts, directive)
	if err != nil {
		return "", err
	}
	if raw == nil {
		if h.base == nil {
			return "", errors.New("test: nil reply stream")
		}
		return h.base.SendMessages(ctx, texts, directive)
	}
	tracked := &trackedDialogueStream{stream: raw}
	firstEv, recvErr := tracked.Recv()
	var first *ports.DialogueEvent
	replyID := ""
	if recvErr == nil {
		first = &firstEv
		replyID = firstEv.MessageID
	}
	if replyID == "" {
		replyID = h.allocID()
	}
	h.mu.Lock()
	if h.streams == nil {
		h.streams = map[string]*trackedDialogueStream{}
	}
	h.streams[replyID] = tracked
	svc := h.svc
	sink := h.sink
	h.mu.Unlock()
	if svc != nil {
		go func() {
			pumpReplyStream(&replyDriver{svc: svc, sink: sink}, replyID, tracked, first, recvErr)
			h.mu.Lock()
			delete(h.streams, replyID)
			h.mu.Unlock()
		}()
	}
	return replyID, nil
}

func (h *hookDialogue) AppendUserMessages(ctx context.Context, texts []string) ([]string, error) {
	if h.appendFn != nil {
		return h.appendFn(ctx, texts)
	}
	if h.base != nil {
		return h.base.AppendUserMessages(ctx, texts)
	}
	return nil, errors.New("test: nil append base")
}

func (h *hookDialogue) CancelReply(ctx context.Context, replyID string) error {
	h.mu.Lock()
	tracked := h.streams[replyID]
	sink := h.sink
	h.mu.Unlock()
	if tracked != nil {
		if !tracked.isEnded() && sink != nil {
			sink.recordReplyCancel(replyID)
		}
		return tracked.Close()
	}
	if h.base != nil {
		return h.base.CancelReply(ctx, replyID)
	}
	return nil
}

// controlledReplyStream is a DialogueStream driven manually by a test.
type replyOrErr struct {
	event ports.DialogueEvent
	err   error
}

type controlledReplyStream struct {
	events    chan replyOrErr
	closed    chan struct{}
	closeOnce sync.Once
}

func newControlledReplyStream() *controlledReplyStream {
	return &controlledReplyStream{
		events: make(chan replyOrErr, 16),
		closed: make(chan struct{}),
	}
}

func (s *controlledReplyStream) send(event ports.DialogueEvent) {
	s.events <- replyOrErr{event: event}
}

func (s *controlledReplyStream) fail(err error) {
	s.events <- replyOrErr{err: err}
}

func (s *controlledReplyStream) Recv() (ports.DialogueEvent, error) {
	select {
	case item := <-s.events:
		return item.event, item.err
	case <-s.closed:
		return ports.DialogueEvent{}, io.EOF
	}
}

func (s *controlledReplyStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func hasCompletedAssistantText(messages []fakeMessage, text string) bool {
	for _, message := range messages {
		if message.Role == roleAssistant &&
			message.Status == statusCompleted &&
			message.Text == text {
			return true
		}
	}
	return false
}

func hasMessageText(messages []fakeMessage, role, text string) bool {
	for _, message := range messages {
		if message.Role == role && message.Text == text {
			return true
		}
	}
	return false
}

func TestDeferredFailureDuringBargeIn(t *testing.T) {
	states := []string{"capturing", "transcribing", "arbitrating"}
	failures := []struct {
		name     string
		kind     turnFailureKind
		wantErr  string
		playback bool
		stream   bool
	}{
		{name: "reply failed", kind: turnFailureReply, wantErr: ""},
		{name: "stream error", kind: turnFailureReply, wantErr: "", stream: true},
		{name: "playback failed", kind: turnFailurePlayback, wantErr: "speech synthesis failed", playback: true},
	}
	decisions := []struct {
		name     string
		decision ports.ArbiterDecision
		want     domain.InterruptionDecision
	}{
		{name: "yield", decision: ports.ArbiterYield, want: domain.InterruptionYield},
		{name: "continue", decision: ports.ArbiterContinue, want: domain.InterruptionContinue},
		{name: "retort", decision: ports.ArbiterRetort, want: domain.InterruptionRetort},
	}
	for _, stateName := range states {
		for _, failure := range failures {
			for _, decision := range decisions {
				t.Run(stateName+"/"+failure.name+"/"+decision.name, func(t *testing.T) {
					runDeferredFailureCase(t, stateName, failure.kind, failure.wantErr, failure.playback, failure.stream, decision.decision, decision.want)
				})
			}
		}
	}
}

func runDeferredFailureCase(
	t *testing.T,
	stateName string,
	failureKind turnFailureKind,
	wantErrMsg string,
	playbackFailure bool,
	streamError bool,
	decision ports.ArbiterDecision,
	wantDecision domain.InterruptionDecision,
) {
	t.Helper()
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)

	var sttMu sync.Mutex
	sttCalls := 0
	sttEntered := make(chan struct{})
	sttRelease := make(chan struct{})
	env.sttFactory.setTranscribeFn(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		sttMu.Lock()
		sttCalls++
		call := sttCalls
		sttMu.Unlock()
		if call == 1 {
			return ports.Transcript{Text: "hello"}, nil
		}
		if stateName == "transcribing" {
			close(sttEntered)
			select {
			case <-sttRelease:
			case <-ctx.Done():
				return ports.Transcript{}, ctx.Err()
			}
		}
		return ports.Transcript{Text: "phrase"}, nil
	})

	arbiterEntered := make(chan struct{})
	decideRelease := make(chan struct{})
	var arbiterOnce sync.Once
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		arbiterOnce.Do(func() { close(arbiterEntered) })
		select {
		case <-decideRelease:
		case <-ctx.Done():
			return testArbiterResult{}, ctx.Err()
		}
		return testArbiterResult{Decision: decision}, nil
	})

	if playbackFailure {
		var synthMu sync.Mutex
		synthCalls := 0
		env.ttsFactory.setSynthFn(func(_ context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
			synthMu.Lock()
			synthCalls++
			call := synthCalls
			synthMu.Unlock()
			if call == 2 {
				return ports.AudioClip{}, errors.New("synthesis failed by test")
			}
			return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
		})
	}

	var (
		controlled *controlledDialogueReply
		replyErr   *controlledReplyStream
	)
	if streamError {
		replyErr = newControlledReplyStream()
		var sent atomic.Int32
		env.conversations = &hookDialogue{
			base: env.dialogue,
			sendFn: func(ctx context.Context, conversationID string, texts []string, directive string) (dialogueStream, error) {
				if sent.Add(1) == 1 {
					return replyErr, nil
				}
				return nil, nil
			},
		}
	} else {
		controlled = env.dialogue.addControlledReply()
	}
	env.dialogue.addReply("After.")

	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	if streamError {
		replyErr.send(ports.DialogueEvent{Kind: ports.DialogueStarted})
		replyErr.send(ports.DialogueEvent{Kind: ports.DialogueDelta, Delta: "Long answer."})
	} else {
		controlled.sendDelta("Long answer.")
	}
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first playback opened", func() bool { return env.output.openCount() == 1 })

	markBarge := env.stateMark()
	switch stateName {
	case "capturing":
		env.feedFrame(0.9, nil)
		env.waitStateAfter(markBarge, domain.VoiceCapturing, "")
	case "transcribing":
		env.feedSegment(8)
		env.waitStateAfter(markBarge, domain.VoiceTranscribing, "")
		<-sttEntered
	case "arbitrating":
		env.feedSegment(8)
		env.waitStateAfter(markBarge, domain.VoiceArbitrating, "")
		<-arbiterEntered
	}

	switch {
	case streamError:
		replyErr.fail(errors.New("reply stream broke"))
	case playbackFailure:
		controlled.sendDelta("Boom.")
	default:
		controlled.fail(errors.New("provider failed"))
	}
	env.waitTurnFailure(failureKind)
	require.Equal(t, stateName, string(env.svc.GetVoiceStatus().State), "state must not change before the decision")

	markDecision := env.stateMark()
	switch stateName {
	case "capturing":
		env.feedSegment(7)
		env.waitStateAfter(markDecision, domain.VoiceArbitrating, "")
		<-arbiterEntered
	case "transcribing":
		close(sttRelease)
		env.waitStateAfter(markDecision, domain.VoiceArbitrating, "")
		<-arbiterEntered
	case "arbitrating":
	}

	close(decideRelease)
	interruptions := env.waitInterruptions(1)
	require.Equal(t, wantDecision, interruptions[0].Decision)
	require.Equal(t, "phrase", interruptions[0].Transcript)

	switch wantDecision {
	case domain.InterruptionYield, domain.InterruptionSilence:
		env.waitListeningClean(2)
	case domain.InterruptionContinue:
		env.waitFor("deferred failure applied on continue", func() bool {
			for _, ev := range env.statesAfter(markBarge) {
				if ev.State == domain.VoiceListening && ev.Error == wantErrMsg {
					return true
				}
			}
			return false
		})
		env.waitListeningClean(2)
	case domain.InterruptionRetort:
		env.waitListeningClean(2)
	}

	transcripts := env.sink.transcriptsSnapshot()
	require.Len(t, transcripts, 2)
	require.Equal(t, "hello", transcripts[0].Text)
	require.Equal(t, "phrase", transcripts[1].Text)

	messages := env.messages(env.convID)
	require.True(t, hasMessageText(messages, roleUser, "phrase"), messageRolesTexts(messages))
	require.True(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))

	ttsTexts := make([]string, 0)
	for _, req := range env.ttsFactory.requestsSnapshot() {
		ttsTexts = append(ttsTexts, req.Text)
	}
	require.Contains(t, ttsTexts, "Long answer.")
	require.Contains(t, ttsTexts, "After.")
	reqs := env.dialogue.requestSnapshot()
	require.NotEmpty(t, reqs)
	last := reqs[len(reqs)-1]
	require.Equal(t, []string{"phrase"}, last.Texts)
	if wantDecision == domain.InterruptionRetort {
		require.Equal(t, testRetortPrompt, last.Directive)
	} else {
		require.Empty(t, last.Directive)
	}
	require.LessOrEqual(t, env.output.maxOpen(), 1, "playback streams must not overlap")
}

func TestBargeInInRetortGapIsIgnored(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterRetort}, nil
	})
	releaseOld := make(chan struct{})
	env.dialogue.addBlockingReply(releaseOld, "Long answer.")
	env.dialogue.addReply("After.")

	retortSendEntered := make(chan struct{})
	retortSendRelease := make(chan struct{})
	var sendOnce sync.Once
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(ctx context.Context, conversationID string, texts []string, directive string) (dialogueStream, error) {
			if directive == testRetortPrompt {
				sendOnce.Do(func() { close(retortSendEntered) })
				select {
				case <-retortSendRelease:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return nil, nil
		},
	}

	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	<-retortSendEntered
	require.Equal(t, domain.VoiceThinking, env.svc.GetVoiceStatus().State)
	require.Len(t, env.sttFactory.requestsSnapshot(), 2)

	// Speech in the gap between the retort decision and the new reply must
	// not start a barge-in capture.
	markGap := env.stateMark()
	for range 12 {
		require.True(t, env.pushRawFrame())
	}
	time.Sleep(20 * time.Millisecond)
	states := env.stateNamesAfter(markGap)
	require.False(t, containsState(states, domain.VoiceCapturing), states)
	require.False(t, containsState(states, domain.VoiceTranscribing), states)
	require.False(t, containsState(states, domain.VoiceArbitrating), states)
	require.Len(t, env.sttFactory.requestsSnapshot(), 2)
	require.Len(t, env.sink.interruptionsSnapshot(), 1)

	close(retortSendRelease)
	env.waitListeningClean(2)
	messages := env.messages(env.convID)
	require.True(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))
	require.True(t, hasMessageText(messages, roleUser, "wait"), messageRolesTexts(messages))
	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"wait"}, reqs[1].Texts)
	require.Equal(t, testRetortPrompt, reqs[1].Directive)
}

// sequenceReplyStream emits a fixed list of events/errors then io.EOF.
type sequenceReplyStream struct {
	items []replyOrErr
	idx   int
}

func (s *sequenceReplyStream) Recv() (ports.DialogueEvent, error) {
	if s.idx >= len(s.items) {
		return ports.DialogueEvent{}, io.EOF
	}
	item := s.items[s.idx]
	s.idx++
	return item.event, item.err
}

func (s *sequenceReplyStream) Close() error { return nil }

func TestEventsAfterReplyTerminalAreIgnored(t *testing.T) {
	env := newTestEnv(t)
	stream := &sequenceReplyStream{items: []replyOrErr{
		{event: ports.DialogueEvent{Kind: ports.DialogueStarted}},
		{event: ports.DialogueEvent{Kind: ports.DialogueDelta, Delta: "Hi."}},
		{event: ports.DialogueEvent{Kind: ports.DialogueDone, Text: "Hi."}},
		{event: ports.DialogueEvent{Kind: ports.DialogueDelta, Delta: " Extra."}},
		{event: ports.DialogueEvent{Kind: ports.DialogueDone, Text: "Hi. Extra."}},
	}}
	var sent atomic.Int32
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (dialogueStream, error) {
			sent.Add(1)
			return stream, nil
		},
	}
	env.start()
	env.enableMic()
	env.feedSegment(8)
	env.waitListeningClean(1)
	require.Equal(t, int32(1), sent.Load())
	tts := env.ttsFactory.requestsSnapshot()
	require.Len(t, tts, 1)
	require.Equal(t, "Hi.", tts[0].Text)
}

func TestEnableMicDuringThinkingAndSpeaking(t *testing.T) {
	t.Run("thinking", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		release := make(chan struct{})
		env.dialogue.addWaitThenReply(release, "Reply.")
		env.start()
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceThinking, "")
		env.waitFor("chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

		env.disableMic()
		env.waitFor("thinking mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceThinking && !ev.MicEnabled
		})
		require.NoError(t, env.svc.EnableMic(context.Background()))
		env.waitFor("thinking mic on", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceThinking && ev.MicEnabled
		})
		require.Equal(t, 2, env.input.openCount())
		close(release)
		env.waitFor("final listening", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceListening && ev.Error == ""
		})
	})

	t.Run("speaking", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "interrupt").fn)
		release := make(chan struct{})
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		startSpeakingTurn(t, env, release, "First.")
		env.dialogue.addReply("Second.")

		env.disableMic()
		env.waitFor("speaking mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
		})
		require.NoError(t, env.svc.EnableMic(context.Background()))
		env.waitFor("speaking mic on", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && ev.MicEnabled
		})
		require.Equal(t, 2, env.input.openCount())

		mark := env.stateMark()
		env.feedSegment(8)
		env.waitFor("interruption after re-enable", func() bool {
			return len(env.sink.interruptionsSnapshot()) == 1 &&
				env.sink.interruptionsSnapshot()[0].Decision == domain.InterruptionYield
		})
		env.waitListeningClean(2)
		states := env.stateNamesAfter(mark)
		require.True(t, containsState(states, domain.VoiceCapturing), states)
		messages := env.messages(env.convID)
		require.True(t, hasCompletedAssistantText(messages, "Second."), messageRolesTexts(messages))
	})
}

func TestDisableMicDuringRetortPlayback(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterRetort}, nil
	})
	replyStarted := make(chan struct{})
	replyRelease := make(chan struct{})
	var replyOnce sync.Once
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		if req.Text == "Retort reply." {
			replyOnce.Do(func() { close(replyStarted) })
			select {
			case <-replyRelease:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
	})
	releaseOld := make(chan struct{})
	env.dialogue.addBlockingReply(releaseOld, "Long answer.")
	env.dialogue.addReply("Retort reply.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	<-replyStarted
	env.waitFor("speaking retort reply", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking
	})
	env.disableMic()
	env.waitFor("speaking mic off during retort", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
	})
	close(replyRelease)
	env.waitFor("retort reply finishes to idle", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceIdle && !ev.MicEnabled && ev.Error == ""
	})
	time.Sleep(20 * time.Millisecond)
	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 2)
	require.Equal(t, []string{"queued"}, reqs[1].Texts)
	require.Equal(t, testRetortPrompt, reqs[1].Directive)
	require.Len(t, env.sink.transcriptsSnapshot(), 2)
	messages := env.messages(env.convID)
	require.True(t, hasCompletedAssistantText(messages, "Retort reply."), messageRolesTexts(messages))
	require.True(t, hasMessageText(messages, roleUser, "queued"), messageRolesTexts(messages))
}

func TestRetortBatchSendFailure(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterRetort}, nil
	})
	env.dialogue.addBlockingReply(make(chan struct{}), "Long answer.")
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(ctx context.Context, conversationID string, texts []string, directive string) (dialogueStream, error) {
			if directive == testRetortPrompt {
				return nil, errors.New("send failed")
			}
			return nil, nil
		},
	}
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitStateError(domain.VoiceListening, "failed to send message")
	messages := env.messages(env.convID)
	require.False(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))
	require.False(t, hasMessageText(messages, roleUser, "queued"), messageRolesTexts(messages))
	require.Len(t, env.sink.transcriptsSnapshot(), 1)
}

type panicOnceSink struct {
	inner   EventSink
	calls   atomic.Int32
	panics  atomic.Int32
	healthy atomic.Int32
}

func (s *panicOnceSink) VoiceState(event VoiceStateEvent) {
	if s.calls.Add(1) == 1 {
		s.panics.Add(1)
		panic("sink boom")
	}
	s.healthy.Add(1)
	s.inner.VoiceState(event)
}

func (s *panicOnceSink) VoiceTranscript(event VoiceTranscriptEvent) {
	s.inner.VoiceTranscript(event)
}

func (s *panicOnceSink) VoiceInterruption(event VoiceInterruptionEvent) {
	s.inner.VoiceInterruption(event)
}

func TestSinkPanicIsRecovered(t *testing.T) {
	env := newTestEnv(t)
	sink := &panicOnceSink{inner: env.sink}
	env.start(WithEventSink(sink))
	require.NoError(t, env.svc.EnableMic(context.Background()))
	env.waitFor("sink panic recovered only once", func() bool { return sink.panics.Load() == 1 })
	require.NoError(t, env.svc.DisableMic(context.Background()))
	env.waitState(domain.VoiceIdle)
	require.GreaterOrEqual(t, sink.healthy.Load(), int32(1))
}

func TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "phrase").fn)
	env.arbiter.setDecideFn(func(context.Context, testArbiterConfig, testArbiterInput) (testArbiterResult, error) {
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	var synthMu sync.Mutex
	synthCalls := 0
	env.ttsFactory.setSynthFn(func(_ context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		synthMu.Lock()
		synthCalls++
		call := synthCalls
		synthMu.Unlock()
		if call == 2 {
			return ports.AudioClip{}, errors.New("synthesis failed")
		}
		return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
	})
	controlled := env.addControlledReply()
	env.dialogue.addReply("After.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	controlled.sendDelta("Long answer.")
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first playback opened", func() bool { return env.output.openCount() == 1 })

	env.feedFrame(0.9, nil)
	env.waitStateAfter(mark, domain.VoiceCapturing, "")
	controlled.sendDelta("Boom.")
	env.waitTurnFailure(turnFailurePlayback)
	controlled.sendDelta("Extra.")
	time.Sleep(30 * time.Millisecond)
	require.Len(t, env.ttsFactory.requestsSnapshot(), 2, "extra phrase must not start synthesis after playbackFailed")
	require.Equal(t, 1, env.output.openCount(), "playback must not reopen after playbackFailed")

	env.feedSegment(7)
	env.waitListeningClean(2)
	env.waitFor("deferred failure applied", func() bool {
		for _, ev := range env.statesAfter(mark) {
			if ev.State == domain.VoiceListening && ev.Error == "speech synthesis failed" {
				return true
			}
		}
		return false
	})
	texts := make([]string, 0)
	for _, req := range env.ttsFactory.requestsSnapshot() {
		texts = append(texts, req.Text)
	}
	require.NotContains(t, texts, "Extra.")
	require.Contains(t, texts, "After.")
	require.LessOrEqual(t, env.output.maxOpen(), 1)
}

type blockingSink struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	states  int
}

func (s *blockingSink) block() {
	s.once.Do(func() { close(s.started) })
	<-s.release
	s.mu.Lock()
	s.states++
	s.mu.Unlock()
}

func (s *blockingSink) VoiceState(VoiceStateEvent)               { s.block() }
func (s *blockingSink) VoiceTranscript(VoiceTranscriptEvent)     {}
func (s *blockingSink) VoiceInterruption(VoiceInterruptionEvent) {}

func TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(t *testing.T) {
	env := newTestEnv(t)
	sink := &blockingSink{started: make(chan struct{}), release: make(chan struct{})}
	env.start(WithEventSink(sink))
	require.NoError(t, env.svc.EnableMic(context.Background()))
	<-sink.started

	done := make(chan struct{})
	require.True(t, env.svc.post(context.Background(), func() {
		defer close(done)
		for range maxEventQueue + 50 {
			env.svc.enqueueEvent(VoiceStateEvent{Error: "flood"})
		}
	}))
	<-done

	env.svc.events.mu.Lock()
	queued := len(env.svc.events.queue)
	env.svc.events.mu.Unlock()
	require.LessOrEqual(t, queued, maxEventQueue)
	require.Positive(t, env.svc.events.dropped.Load())

	close(sink.release)
	env.waitFor("event queue drained", func() bool {
		env.svc.events.mu.Lock()
		defer env.svc.events.mu.Unlock()
		return len(env.svc.events.queue) == 0
	})
}
