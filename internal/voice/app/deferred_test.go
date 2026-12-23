package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	convapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// hookConversations wraps the real conversation service with optional hooks.
type hookConversations struct {
	base     Conversations
	sendFn   func(ctx context.Context, cmd convapp.SendMessageCommand) (convapp.ReplyStream, error)
	recordFn func(ctx context.Context, id convdomain.ConversationID, text string) (convdomain.MessageID, error)
}

func (h *hookConversations) SendMessage(ctx context.Context, cmd convapp.SendMessageCommand) (convapp.ReplyStream, error) {
	if h.sendFn != nil {
		return h.sendFn(ctx, cmd)
	}
	return h.base.SendMessage(ctx, cmd)
}

func (h *hookConversations) RecordAssistantMessage(ctx context.Context, id convdomain.ConversationID, text string) (convdomain.MessageID, error) {
	if h.recordFn != nil {
		return h.recordFn(ctx, id, text)
	}
	return h.base.RecordAssistantMessage(ctx, id, text)
}

func (h *hookConversations) GetConversation(ctx context.Context, id convdomain.ConversationID) (convdomain.Conversation, error) {
	return h.base.GetConversation(ctx, id)
}

// controlledReplyStream is a ReplyStream driven manually by a test.
type replyOrErr struct {
	event convapp.ReplyEvent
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

func (s *controlledReplyStream) send(event convapp.ReplyEvent) {
	s.events <- replyOrErr{event: event}
}

func (s *controlledReplyStream) fail(err error) {
	s.events <- replyOrErr{err: err}
}

func (s *controlledReplyStream) Recv() (convapp.ReplyEvent, error) {
	select {
	case item := <-s.events:
		return item.event, item.err
	case <-s.closed:
		return convapp.ReplyEvent{}, io.EOF
	}
}

func (s *controlledReplyStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func hasCompletedAssistantText(messages []convdomain.Message, text string) bool {
	for _, message := range messages {
		if message.Role() == convdomain.RoleAssistant &&
			message.Status() == convdomain.MessageCompleted &&
			message.Text() == text {
			return true
		}
	}
	return false
}

func hasMessageText(messages []convdomain.Message, role convdomain.Role, text string) bool {
	for _, message := range messages {
		if message.Role() == role && message.Text() == text {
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
		{name: "reply failed", kind: turnFailureReply, wantErr: "reply failed"},
		{name: "stream error", kind: turnFailureReply, wantErr: "reply failed", stream: true},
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
	env.arbiter.setDecideFn(func(ctx context.Context, _ ports.ArbiterInput) (ports.ArbiterResult, error) {
		arbiterOnce.Do(func() { close(arbiterEntered) })
		select {
		case <-decideRelease:
		case <-ctx.Done():
			return ports.ArbiterResult{}, ctx.Err()
		}
		return ports.ArbiterResult{
			Decision: decision,
			Emotion:  "calm",
			Style:    "short",
			Retort:   "Retort.",
		}, nil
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
		controlled *controlledChatStream
		replyErr   *controlledReplyStream
	)
	if streamError {
		replyErr = newControlledReplyStream()
		var sent atomic.Int32
		env.conversations = &hookConversations{
			base: env.convSvc,
			sendFn: func(ctx context.Context, cmd convapp.SendMessageCommand) (convapp.ReplyStream, error) {
				if sent.Add(1) == 1 {
					return replyErr, nil
				}
				return env.convSvc.SendMessage(ctx, cmd)
			},
		}
	} else {
		controlled = env.addControlledReply()
	}
	env.chat.addReply("After.")

	env.start(WithArbiter(env.arbiter))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	if streamError {
		replyErr.send(convapp.ReplyEvent{Kind: convapp.ReplyStarted})
		replyErr.send(convapp.ReplyEvent{Kind: convapp.ReplyDelta, Delta: "Long answer."})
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
	case domain.InterruptionYield:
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
		messages := env.messages(env.convID)
		require.True(t, hasCompletedAssistantText(messages, "Retort."), messageRolesTexts(messages))
	}

	transcripts := env.sink.transcriptsSnapshot()
	require.Len(t, transcripts, 2)
	require.Equal(t, "hello", transcripts[0].Text)
	require.Equal(t, "phrase", transcripts[1].Text)

	messages := env.messages(env.convID)
	require.True(t, hasMessageText(messages, convdomain.RoleUser, "phrase"), messageRolesTexts(messages))
	require.True(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))

	ttsTexts := make([]string, 0)
	for _, req := range env.ttsFactory.requestsSnapshot() {
		ttsTexts = append(ttsTexts, req.Text)
	}
	require.Contains(t, ttsTexts, "Long answer.")
	if wantDecision == domain.InterruptionRetort {
		require.Contains(t, ttsTexts, "Retort.")
	}
	require.Contains(t, ttsTexts, "After.")
	require.LessOrEqual(t, env.output.maxOpen(), 1, "playback streams must not overlap")
}

func TestBargeInInRetortGapIsIgnored(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterRetort, Retort: "Retort!"}, nil
	})
	releaseOld := make(chan struct{})
	env.chat.addBlockingReply(releaseOld, "Long answer.")
	env.chat.addReply("After.")

	recordEntered := make(chan struct{})
	recordRelease := make(chan struct{})
	var recordOnce sync.Once
	env.conversations = &hookConversations{
		base: env.convSvc,
		recordFn: func(ctx context.Context, id convdomain.ConversationID, text string) (convdomain.MessageID, error) {
			recordOnce.Do(func() { close(recordEntered) })
			select {
			case <-recordRelease:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			return env.convSvc.RecordAssistantMessage(ctx, id, text)
		},
	}

	env.start(WithArbiter(env.arbiter))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	<-recordEntered
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Equal(t, 2, len(env.sttFactory.requestsSnapshot()))

	// Speech in the gap between the retort decision and retort playback must
	// not start a barge-in capture.
	markGap := env.stateMark()
	env.feedSegment(8)
	time.Sleep(20 * time.Millisecond)
	states := env.stateNamesAfter(markGap)
	require.False(t, containsState(states, domain.VoiceCapturing), states)
	require.False(t, containsState(states, domain.VoiceTranscribing), states)
	require.False(t, containsState(states, domain.VoiceArbitrating), states)
	require.Equal(t, 2, len(env.sttFactory.requestsSnapshot()))
	require.Equal(t, 1, len(env.sink.interruptionsSnapshot()))

	close(recordRelease)
	env.waitListeningClean(2)
	messages := env.messages(env.convID)
	require.True(t, hasCompletedAssistantText(messages, "Retort!"), messageRolesTexts(messages))
	require.True(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))
	require.True(t, hasMessageText(messages, convdomain.RoleUser, "wait"), messageRolesTexts(messages))
}

func TestStopGateDrainsReturnedStream(t *testing.T) {
	env := newTestEnv(t)
	stream := &trackingReplyStream{}
	lockHeld := &atomic.Bool{}
	var sendOnce sync.Once
	sendEntered := make(chan struct{})
	sendRelease := make(chan struct{})
	env.conversations = &hookConversations{
		base: env.convSvc,
		sendFn: func(context.Context, convapp.SendMessageCommand) (convapp.ReplyStream, error) {
			sendOnce.Do(func() { close(sendEntered) })
			<-sendRelease
			lockHeld.Store(true)
			stream.onDrain = func() { lockHeld.Store(false) }
			return stream, nil
		},
	}
	env.start()
	env.enableMic()
	env.feedSegment(8)
	<-sendEntered

	stopDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		stopDone <- env.svc.Stop(ctx)
	}()
	env.waitFor("stop gate closed", func() bool {
		env.svc.cmdMu.Lock()
		defer env.svc.cmdMu.Unlock()
		return env.svc.cmdClosed
	})
	close(sendRelease)
	require.NoError(t, <-stopDone)
	require.True(t, stream.isClosed(), "stream must be closed when post fails after the stop gate")
	require.True(t, stream.isDrained(), "stream must be drained to EOF to release the conversation lock")
	require.False(t, lockHeld.Load(), "conversation lock must be released")
}

type trackingReplyStream struct {
	mu        sync.Mutex
	closed    bool
	recvCalls int
	onDrain   func()
}

func (s *trackingReplyStream) Recv() (convapp.ReplyEvent, error) {
	s.mu.Lock()
	s.recvCalls++
	closed := s.closed
	onDrain := s.onDrain
	s.mu.Unlock()
	if closed {
		if onDrain != nil {
			onDrain()
		}
		return convapp.ReplyEvent{}, io.EOF
	}
	return convapp.ReplyEvent{}, io.EOF
}

func (s *trackingReplyStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *trackingReplyStream) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *trackingReplyStream) isDrained() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recvCalls > 0
}

// sequenceReplyStream emits a fixed list of events/errors then io.EOF.
type sequenceReplyStream struct {
	items []replyOrErr
	idx   int
}

func (s *sequenceReplyStream) Recv() (convapp.ReplyEvent, error) {
	if s.idx >= len(s.items) {
		return convapp.ReplyEvent{}, io.EOF
	}
	item := s.items[s.idx]
	s.idx++
	return item.event, item.err
}

func (s *sequenceReplyStream) Close() error { return nil }

func TestEventsAfterReplyTerminalAreIgnored(t *testing.T) {
	env := newTestEnv(t)
	stream := &sequenceReplyStream{items: []replyOrErr{
		{event: convapp.ReplyEvent{Kind: convapp.ReplyStarted}},
		{event: convapp.ReplyEvent{Kind: convapp.ReplyDelta, Delta: "Hi."}},
		{event: convapp.ReplyEvent{Kind: convapp.ReplyDone, Text: "Hi."}},
		{event: convapp.ReplyEvent{Kind: convapp.ReplyDelta, Delta: " Extra."}},
		{event: convapp.ReplyEvent{Kind: convapp.ReplyDone, Text: "Hi. Extra."}},
	}}
	var sent atomic.Int32
	env.conversations = &hookConversations{
		base: env.convSvc,
		sendFn: func(context.Context, convapp.SendMessageCommand) (convapp.ReplyStream, error) {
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
		env.chat.addWaitThenReply(release, "Reply.")
		env.start()
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceThinking, "")
		env.waitFor("chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

		env.disableMic()
		env.waitFor("thinking mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceThinking && !ev.MicEnabled
		})
		require.NoError(t, env.svc.EnableMic(context.Background(), string(env.convID)))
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
		env.start()
		startSpeakingTurn(t, env, release, "First.")
		env.chat.addReply("Second.")

		env.disableMic()
		env.waitFor("speaking mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
		})
		require.NoError(t, env.svc.EnableMic(context.Background(), string(env.convID)))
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

func TestConversationSwitchDuringBargeInArbitrating(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	second, err := env.convSvc.CreateConversation(context.Background(), "Second")
	require.NoError(t, err)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	arbiterEntered := make(chan struct{})
	decideRelease := make(chan struct{})
	var arbiterOnce sync.Once
	env.arbiter.setDecideFn(func(ctx context.Context, _ ports.ArbiterInput) (ports.ArbiterResult, error) {
		arbiterOnce.Do(func() { close(arbiterEntered) })
		select {
		case <-decideRelease:
		case <-ctx.Done():
			return ports.ArbiterResult{}, ctx.Err()
		}
		return ports.ArbiterResult{Decision: ports.ArbiterContinue, Emotion: "calm", Style: "short"}, nil
	})
	release := make(chan struct{})
	env.start(WithArbiter(env.arbiter))
	startSpeakingTurn(t, env, release, "First.")
	env.chat.addReply("Second.")

	markBarge := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(markBarge, domain.VoiceArbitrating, "")
	<-arbiterEntered
	resets := env.vadFactory.resetCount()

	markSwitch := env.stateMark()
	require.NoError(t, env.svc.EnableMic(context.Background(), string(second.ID())))
	switched := env.waitStateAfter(markSwitch, domain.VoiceArbitrating, "")
	require.Equal(t, string(second.ID()), switched.ConversationID)
	require.True(t, switched.MicEnabled)
	require.Greater(t, env.vadFactory.resetCount(), resets)
	require.Equal(t, 1, env.input.openCount())

	close(decideRelease)
	env.waitInterruptions(1)
	close(release)
	env.waitFor("pending turn uses switched conversation", func() bool {
		messages := env.messages(second.ID())
		if len(messages) != 2 {
			return false
		}
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && ev.ConversationID == string(second.ID())
	})
	secondMessages := env.messages(second.ID())
	require.True(t, hasMessageText(secondMessages, convdomain.RoleUser, "queued"), messageRolesTexts(secondMessages))
	require.True(t, hasCompletedAssistantText(secondMessages, "Second."), messageRolesTexts(secondMessages))
	transcripts := env.sink.transcriptsSnapshot()
	require.Len(t, transcripts, 2)
	require.Equal(t, string(env.convID), transcripts[0].ConversationID)
	require.Equal(t, string(second.ID()), transcripts[1].ConversationID)
}

func TestDisableMicDuringRetortPlayback(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterRetort, Retort: "Retort!"}, nil
	})
	retortStarted := make(chan struct{})
	retortRelease := make(chan struct{})
	var synthMu sync.Mutex
	synthCalls := 0
	env.ttsFactory.setSynthFn(func(ctx context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
		synthMu.Lock()
		synthCalls++
		call := synthCalls
		synthMu.Unlock()
		if req.Text == "Retort!" {
			close(retortStarted)
			select {
			case <-retortRelease:
			case <-ctx.Done():
				return ports.AudioClip{}, ctx.Err()
			}
		}
		_ = call
		return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
	})
	releaseOld := make(chan struct{})
	env.chat.addBlockingReply(releaseOld, "Long answer.")
	env.chat.addReply("Should not be sent.")
	env.start(WithArbiter(env.arbiter))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	<-retortStarted
	env.disableMic()
	env.waitFor("speaking mic off during retort", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
	})
	close(retortRelease)
	env.waitFor("retort finishes to idle", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceIdle && !ev.MicEnabled && ev.Error == ""
	})
	time.Sleep(20 * time.Millisecond)
	require.Len(t, env.chat.requestSnapshot(), 1, "queued phrase must be cleared by DisableMic")
	require.Len(t, env.sink.transcriptsSnapshot(), 1)
	messages := env.messages(env.convID)
	require.True(t, hasCompletedAssistantText(messages, "Retort!"), messageRolesTexts(messages))
}

func TestRecordRetortError(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterRetort, Retort: "Retort!"}, nil
	})
	env.chat.addBlockingReply(make(chan struct{}), "Long answer.")
	env.chat.addReply("After.")
	env.conversations = &hookConversations{
		base: env.convSvc,
		recordFn: func(context.Context, convdomain.ConversationID, string) (convdomain.MessageID, error) {
			return "", errors.New("record failed")
		},
	}
	env.start(WithArbiter(env.arbiter))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.chat.requestSnapshot()) == 1 })

	env.feedSegment(8)
	env.waitInterruptions(1)
	env.waitFor("record retort error reported", func() bool {
		for _, ev := range env.statesAfter(mark) {
			if ev.Error == "failed to record retort" {
				return true
			}
		}
		return false
	})
	env.waitListeningClean(2)
	messages := env.messages(env.convID)
	require.False(t, hasCompletedAssistantText(messages, "Retort!"), messageRolesTexts(messages))
	require.True(t, hasMessageText(messages, convdomain.RoleUser, "queued"), messageRolesTexts(messages))
	require.True(t, hasCompletedAssistantText(messages, "After."), messageRolesTexts(messages))
	require.True(t, strings.Contains(messages[0].Text(), "hello"))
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

func (s *panicOnceSink) VoiceConversationCreated(event VoiceConversationCreatedEvent) {
	s.inner.VoiceConversationCreated(event)
}

func (s *panicOnceSink) VoiceInterruption(event VoiceInterruptionEvent) {
	s.inner.VoiceInterruption(event)
}

func (s *panicOnceSink) VoiceReplyDelta(event VoiceReplyDeltaEvent) {
	s.inner.VoiceReplyDelta(event)
}

func (s *panicOnceSink) VoiceReplyDone(event VoiceReplyDoneEvent) {
	s.inner.VoiceReplyDone(event)
}

func (s *panicOnceSink) VoiceReplyFailed(event VoiceReplyFailedEvent) {
	s.inner.VoiceReplyFailed(event)
}

func (s *panicOnceSink) VoiceReplyCancelled(event VoiceReplyCancelledEvent) {
	s.inner.VoiceReplyCancelled(event)
}

func TestSinkPanicIsRecovered(t *testing.T) {
	env := newTestEnv(t)
	sink := &panicOnceSink{inner: env.sink}
	env.start(WithEventSink(sink))
	require.NoError(t, env.svc.EnableMic(context.Background(), string(env.convID)))
	env.waitFor("sink panic recovered only once", func() bool { return sink.panics.Load() == 1 })
	require.NoError(t, env.svc.DisableMic(context.Background()))
	env.waitState(domain.VoiceIdle)
	require.GreaterOrEqual(t, sink.healthy.Load(), int32(1))
}

func TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "phrase").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterContinue}, nil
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
	env.chat.addReply("After.")
	env.start(WithArbiter(env.arbiter))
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
	require.Equal(t, 2, len(env.ttsFactory.requestsSnapshot()), "extra phrase must not start synthesis after playbackFailed")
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

func (s *blockingSink) VoiceState(VoiceStateEvent)                             { s.block() }
func (s *blockingSink) VoiceTranscript(VoiceTranscriptEvent)                   {}
func (s *blockingSink) VoiceConversationCreated(VoiceConversationCreatedEvent) {}
func (s *blockingSink) VoiceInterruption(VoiceInterruptionEvent)               {}
func (s *blockingSink) VoiceReplyDelta(VoiceReplyDeltaEvent)                   {}
func (s *blockingSink) VoiceReplyDone(VoiceReplyDoneEvent)                     {}
func (s *blockingSink) VoiceReplyFailed(VoiceReplyFailedEvent)                 {}
func (s *blockingSink) VoiceReplyCancelled(VoiceReplyCancelledEvent)           {}

func TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(t *testing.T) {
	env := newTestEnv(t)
	sink := &blockingSink{started: make(chan struct{}), release: make(chan struct{})}
	env.start(WithEventSink(sink))
	require.NoError(t, env.svc.EnableMic(context.Background(), string(env.convID)))
	<-sink.started

	done := make(chan struct{})
	require.True(t, env.svc.post(context.Background(), func() {
		defer close(done)
		for range maxEventQueue + 50 {
			env.svc.enqueueEvent(VoiceStateEvent{Error: "flood"})
		}
	}))
	<-done

	env.svc.eventMu.Lock()
	queued := len(env.svc.eventQueue)
	env.svc.eventMu.Unlock()
	require.LessOrEqual(t, queued, maxEventQueue)
	require.Greater(t, env.svc.eventDropped.Load(), uint64(0))

	close(sink.release)
	env.waitFor("event queue drained", func() bool {
		env.svc.eventMu.Lock()
		defer env.svc.eventMu.Unlock()
		return len(env.svc.eventQueue) == 0
	})
}
