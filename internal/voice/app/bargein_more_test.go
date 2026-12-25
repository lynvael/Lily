package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func startSpeakingTurn(t *testing.T, env *testEnv, release chan struct{}, text string) int {
	t.Helper()
	env.dialogue.addBlockingReply(release, text)
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first chat stream", func() bool { return len(env.dialogue.requestSnapshot()) >= 1 })
	return mark
}

func TestDisableMicDuringBargeInStates(t *testing.T) {
	t.Run("capturing", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
		release := make(chan struct{})
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		startSpeakingTurn(t, env, release, "First.")
		mark := env.stateMark()
		env.feedFrame(0.9, nil)
		env.waitStateAfter(mark, domain.VoiceCapturing, "")

		env.disableMic()
		env.waitFor("speaking with mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
		})
		close(release)
		final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
		require.False(t, final.MicEnabled)
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Len(t, env.dialogue.requestSnapshot(), 1)
		require.Len(t, env.sink.transcriptsSnapshot(), 1)
		messages := env.messages(env.convID)
		require.Len(t, messages, 2)
		require.Equal(t, statusCompleted, messages[1].Status)
	})

	t.Run("transcribing", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		secondStarted := make(chan struct{})
		script := newTranscriptScript("hello")
		env.sttFactory.setTranscribeFn(func(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error) {
			script.mu.Lock()
			first := len(script.items) > 0
			script.mu.Unlock()
			if !first {
				close(secondStarted)
				<-ctx.Done()
				return ports.Transcript{}, ctx.Err()
			}
			return script.fn(ctx, req)
		})
		release := make(chan struct{})
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		startSpeakingTurn(t, env, release, "First.")
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceTranscribing, "")
		<-secondStarted

		env.disableMic()
		env.waitFor("speaking with mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
		})
		close(release)
		final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
		require.False(t, final.MicEnabled)
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Len(t, env.dialogue.requestSnapshot(), 1)
		require.Len(t, env.sink.transcriptsSnapshot(), 1)
		messages := env.messages(env.convID)
		require.Len(t, messages, 2)
		require.Equal(t, statusCompleted, messages[1].Status)
	})

	t.Run("arbitrating", func(t *testing.T) {
		env := newTestEnv(t)
		env.prefs.setBargeIn(true)
		env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "phrase").fn)
		arbiterStarted := make(chan struct{})
		env.arbiter.setDecideFn(func(ctx context.Context, _ ports.ArbiterConfig, _ ports.ArbiterInput) (ports.ArbiterResult, error) {
			close(arbiterStarted)
			<-ctx.Done()
			return ports.ArbiterResult{}, ctx.Err()
		})
		release := make(chan struct{})
		env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		startSpeakingTurn(t, env, release, "First.")
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceArbitrating, "")
		<-arbiterStarted

		env.disableMic()
		env.waitFor("speaking with mic off", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
		})
		close(release)
		final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
		require.False(t, final.MicEnabled)
		require.Empty(t, env.sink.interruptionsSnapshot())
		require.Len(t, env.dialogue.requestSnapshot(), 1)
		require.Len(t, env.sink.transcriptsSnapshot(), 1)
		messages := env.messages(env.convID)
		require.Len(t, messages, 2)
		require.Equal(t, statusCompleted, messages[1].Status)
	})
}

func TestDisableMicClearsPendingQueue(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "queued").fn)
	env.arbiter.setDecideFn(func(context.Context, ports.ArbiterConfig, ports.ArbiterInput) (ports.ArbiterResult, error) {
		return ports.ArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	release := make(chan struct{})
	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	mark := startSpeakingTurn(t, env, release, "First.")
	env.dialogue.addReply("Should not be sent.")

	env.feedSegment(8)
	env.waitInterruptions(1)
	require.Len(t, env.dialogue.requestSnapshot(), 1)

	env.disableMic()
	env.waitFor("speaking with mic off", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
	})
	close(release)
	final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
	require.False(t, final.MicEnabled)
	time.Sleep(20 * time.Millisecond)
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Len(t, env.sink.transcriptsSnapshot(), 1)
	messages := env.messages(env.convID)
	require.Len(t, messages, 2)
	require.Equal(t, statusCompleted, messages[1].Status)
}

func TestBargeInTranscriptionFailedKeepsReply(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", errors.New("stt failed")).fn)
	release := make(chan struct{})
	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	startSpeakingTurn(t, env, release, "First.")
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateError(domain.VoiceSpeaking, "transcription failed")
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.dialogue.requestSnapshot(), 1)

	close(release)
	env.waitFor("reply finished", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && len(env.sink.transcriptsSnapshot()) == 1
	})
	messages := env.messages(env.convID)
	require.Len(t, messages, 2)
	require.Equal(t, statusCompleted, messages[1].Status)
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceTranscribing), states)
	require.True(t, containsState(states, domain.VoiceSpeaking), states)
}

func TestBargeInNoSpeechKeepsReply(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "   ").fn)
	release := make(chan struct{})
	env.start(WithArbiter(env.arbiter), WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	startSpeakingTurn(t, env, release, "First.")
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceTranscribing, "")
	env.waitFor("speaking after no speech", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && ev.Error == ""
	})
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Equal(t, 2, env.sttFactory.closeCount())
	for _, ev := range env.statesAfter(mark) {
		require.Equal(t, "", ev.Error)
	}

	close(release)
	env.waitFor("reply finished", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.Error == "" && len(env.sink.transcriptsSnapshot()) == 1
	})
	messages := env.messages(env.convID)
	require.Len(t, messages, 2)
	require.Equal(t, statusCompleted, messages[1].Status)
	require.Len(t, env.dialogue.requestSnapshot(), 1)
	require.Empty(t, env.sink.interruptionsSnapshot())
	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceTranscribing), states)
	require.True(t, containsState(states, domain.VoiceSpeaking), states)
}

func TestBargeInFalseDropsFramesDuringSpeaking(t *testing.T) {
	env := newTestEnv(t)
	release := make(chan struct{})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	startSpeakingTurn(t, env, release, "First.")
	before := env.vadFactory.processedCount()
	requestsBefore := len(env.sttFactory.requestsSnapshot())
	for range 12 {
		require.True(t, env.pushRawFrame())
	}
	time.Sleep(40 * time.Millisecond)
	require.Equal(t, before, env.vadFactory.processedCount())
	require.Len(t, env.sttFactory.requestsSnapshot(), requestsBefore)
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)
	require.Empty(t, env.sink.interruptionsSnapshot())

	close(release)
	env.waitTurnDone(0, 2, 1)
	require.Len(t, env.sink.transcriptsSnapshot(), 1)
}

func TestBargeInToggleResetsVADAndSegmenter(t *testing.T) {
	env := newTestEnv(t).start()
	env.enableMic()
	env.feedFrame(0.0, nil) // establishes the initial bargeIn=false value
	resets := env.vadFactory.resetCount()
	env.prefs.setBargeIn(true)
	env.feedFrame(0.0, nil)
	env.waitFor("reset after enabling barge-in", func() bool { return env.vadFactory.resetCount() > resets })
	resets = env.vadFactory.resetCount()
	env.prefs.setBargeIn(false)
	env.feedFrame(0.0, nil)
	env.waitFor("reset after disabling barge-in", func() bool { return env.vadFactory.resetCount() > resets })
}

func TestBargeInPreferredErrorKeepsLastValue(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.start()
	env.enableMic()
	env.feedFrame(0.0, nil)
	env.prefs.mu.Lock()
	env.prefs.bargeInErr = errors.New("settings failed")
	env.prefs.mu.Unlock()
	before := env.vadFactory.resetCount()
	env.feedFrame(0.0, nil)
	require.Equal(t, before, env.vadFactory.resetCount())
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)
}
