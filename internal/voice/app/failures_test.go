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

func TestReplyFailures(t *testing.T) {
	t.Run("send message failure", func(t *testing.T) {
		env := newTestEnv(t)
		env.dialogue.sendErr = errors.New("model build failed")
		env.start()
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		ev := env.waitLastStateError()
		require.Equal(t, "failed to send message", ev.Error)
		require.Empty(t, env.sink.transcriptsSnapshot())
		require.Empty(t, env.dialogue.requestSnapshot())
		states := env.stateNamesAfter(mark)
		require.True(t, containsState(states, domain.VoiceThinking), states)
		require.False(t, containsState(states, domain.VoiceSpeaking), states)
	})

	t.Run("reply failed stream event", func(t *testing.T) {
		env := newTestEnv(t)
		env.dialogue.addRecvError(errors.New("provider failed"))
		env.start()
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		ev := env.waitListeningClean(1)
		require.Empty(t, ev.Error)
		failures := env.sink.replyFailuresSnapshot()
		require.Len(t, failures, 1)
		require.Contains(t, failures[0].Error, "provider failed")
		require.Len(t, env.sink.transcriptsSnapshot(), 1)
		states := env.stateNamesAfter(mark)
		require.True(t, containsState(states, domain.VoiceThinking), states)
		require.False(t, containsState(states, domain.VoiceSpeaking), states)
		messages := env.messages(env.convID)
		require.Len(t, messages, 2)
		require.Equal(t, statusFailed, messages[1].Status)
	})

	for _, tc := range []struct {
		name  string
		parts []string
	}{
		{name: "empty reply", parts: nil},
		{name: "whitespace reply", parts: []string{"   "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.dialogue.addReply(tc.parts...)
			env.start()
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			ev := env.waitListeningClean(1)
			require.Empty(t, ev.Error)
			failures := env.sink.replyFailuresSnapshot()
			require.Len(t, failures, 1)
			require.Equal(t, "empty reply", failures[0].Error)
			require.Len(t, env.sink.transcriptsSnapshot(), 1)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceThinking), states)
			require.False(t, containsState(states, domain.VoiceSpeaking), states)
			require.Empty(t, env.ttsFactory.requestsSnapshot())
			require.Equal(t, 0, env.output.openCount())
		})
	}

	t.Run("reply failed after speaking started", func(t *testing.T) {
		env := newTestEnv(t)
		env.dialogue.addDeltaThenError("Hello there.", errors.New("stream broke"))
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		ev := env.waitListeningClean(1)
		require.Empty(t, ev.Error)
		failures := env.sink.replyFailuresSnapshot()
		require.Len(t, failures, 1)
		require.Contains(t, failures[0].Error, "stream broke")
		states := env.stateNamesAfter(mark)
		require.True(t, containsState(states, domain.VoiceSpeaking), states)
		require.Len(t, env.sink.transcriptsSnapshot(), 1)
	})

	t.Run("unexpected reply cancelled", func(t *testing.T) {
		env := newTestEnv(t)
		release := make(chan struct{})
		defer close(release)
		env.dialogue.addBlockingReply(release, "Hello there.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceSpeaking)
		require.NoError(t, env.dialogue.cancelGeneration(env.convID))
		ev := env.waitLastStateAfter(mark, domain.VoiceListening, "")
		require.Empty(t, ev.Error)
		states := env.stateNamesAfter(mark)
		require.True(t, containsState(states, domain.VoiceSpeaking), states)
		require.Len(t, env.sink.replyCancelsSnapshot(), 1)
	})
}

func TestTTSAndPlaybackFailures(t *testing.T) {
	tests := []struct {
		name            string
		setup           func(env *testEnv)
		wantSynthBuilds bool
		wantSynthClosed int
		wantPlayOpened  int
	}{
		{
			name: "no active tts profile",
			setup: func(env *testEnv) {
				env.profiles.setTTS("", ports.ErrNoActiveProfile)
			},
		},
		{
			name: "empty tts profile id",
			setup: func(env *testEnv) {
				env.profiles.setTTS("", nil)
			},
		},
		{
			name: "synthesizer build error",
			setup: func(env *testEnv) {
				env.ttsFactory.setBuildErr(errors.New("bad tts profile"))
			},
			wantSynthBuilds: true,
		},
		{
			name: "synthesize error",
			setup: func(env *testEnv) {
				env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
					return ports.AudioClip{}, errors.New("tts failed")
				})
			},
			wantSynthBuilds: true,
			wantSynthClosed: 1,
		},
		{
			name: "open playback error",
			setup: func(env *testEnv) {
				env.output.openErr = errors.New("no output device")
			},
			wantSynthBuilds: true,
			wantSynthClosed: 1,
		},
		{
			name: "invalid clip sample rate",
			setup: func(env *testEnv) {
				env.ttsFactory.setSynthFn(func(context.Context, ports.SynthesizeRequest) (ports.AudioClip, error) {
					return ports.AudioClip{Samples: []float32{0.1}, SampleRate: 100, Channels: 1}, nil
				})
			},
			wantSynthBuilds: true,
			wantSynthClosed: 1,
		},
		{
			name: "playback write error",
			setup: func(env *testEnv) {
				env.output.setWriteErr(errors.New("write failed"))
			},
			wantSynthBuilds: true,
			wantSynthClosed: 1,
			wantPlayOpened:  1,
		},
		{
			name: "playback drain error",
			setup: func(env *testEnv) {
				env.output.setDrainErr(errors.New("drain failed"))
			},
			wantSynthBuilds: true,
			wantSynthClosed: 1,
			wantPlayOpened:  1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.dialogue.addReply("Hello.")
			tc.setup(env)
			env.start()
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			ev := env.waitLastStateError()
			require.Equal(t, "speech synthesis failed", ev.Error)
			require.Empty(t, env.sink.replyFailuresSnapshot(), "playback errors stay local to voice")
			require.Len(t, env.sink.replyDonesSnapshot(), 1)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceSpeaking), states)
			require.Len(t, env.sink.transcriptsSnapshot(), 1)
			if tc.wantSynthBuilds {
				require.NotEmpty(t, env.ttsFactory.buildSnapshot())
			} else {
				require.Empty(t, env.ttsFactory.buildSnapshot())
			}
			require.Equal(t, tc.wantSynthClosed, env.ttsFactory.closeCount())
			require.Equal(t, tc.wantPlayOpened, env.output.openCount())
			if tc.wantPlayOpened > 0 {
				stream := env.output.lastStream()
				require.NotNil(t, stream)
				_, _, _, closes := stream.snapshot()
				require.GreaterOrEqual(t, closes, 1)
			}
		})
	}
}

func TestDisableMicPreservesReplyInThinking(t *testing.T) {
	env := newTestEnv(t)
	release := make(chan struct{})
	env.dialogue.addWaitThenReply(release, "Hello.")
	env.start()
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceThinking)
	env.waitFor("chat stream opened", func() bool { return len(env.dialogue.requestSnapshot()) == 1 })

	env.disableMic()
	env.waitFor("thinking with mic off", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && !ev.MicEnabled
	})
	require.Equal(t, domain.VoiceThinking, env.svc.GetVoiceStatus().State)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)

	close(release)
	final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
	require.False(t, final.MicEnabled)
	require.Empty(t, final.Error)
	require.Equal(t, 1, env.output.openCount())
	require.Len(t, env.sink.transcriptsSnapshot(), 1)
	messages := env.messages(env.convID)
	require.Equal(t, []string{"user:hello", "assistant:Hello."}, messageRolesTexts(messages))
	require.Equal(t, statusCompleted, messages[1].Status)
}

func TestDisableMicPreservesReplyInSpeaking(t *testing.T) {
	env := newTestEnv(t)
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "Hello.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking)

	env.disableMic()
	env.waitFor("speaking with mic off", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceSpeaking && !ev.MicEnabled
	})
	require.Equal(t, domain.VoiceSpeaking, env.svc.GetVoiceStatus().State)

	close(release)
	final := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
	require.False(t, final.MicEnabled)
	require.Empty(t, final.Error)
	messages := env.messages(env.convID)
	require.Equal(t, []string{"user:hello", "assistant:Hello."}, messageRolesTexts(messages))
	require.Equal(t, statusCompleted, messages[1].Status)
}

func TestDisableMicStates(t *testing.T) {
	t.Run("capturing discards phrase", func(t *testing.T) {
		env := newTestEnv(t).start()
		env.enableMic()
		mark := env.stateMark()
		env.feedFrame(0.9, nil)
		env.waitStateAfter(mark, domain.VoiceCapturing)
		env.disableMic()
		ev := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
		require.False(t, ev.MicEnabled)
		require.True(t, env.input.currentStream().closed.Load())
		require.Empty(t, env.sttFactory.requestsSnapshot())
		require.Empty(t, env.sink.transcriptsSnapshot())
	})

	t.Run("transcribing drains accepted fragment into recoverable draft", func(t *testing.T) {
		env := newTestEnv(t)
		started := make(chan struct{})
		release := make(chan struct{})
		env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
			close(started)
			<-release
			return ports.Transcript{Text: "recovered"}, nil
		})
		env.start()
		env.enableMic()
		mark := env.stateMark()
		env.feedSegment(8)
		env.waitStateAfter(mark, domain.VoiceTranscribing)
		<-started
		env.disableMic()
		ev := env.waitLastStateAfter(mark, domain.VoiceIdle, "")
		require.False(t, ev.MicEnabled)
		close(release)
		env.waitFor("transcriber closed", func() bool { return env.sttFactory.closeCount() == 1 })
		env.waitFor("recoverable draft", func() bool {
			draft := env.svc.GetVoiceDraft()
			return draft.Status == domain.DraftRecoverable && draft.Text == "recovered" && draft.PendingFragments == 0
		})
		require.Empty(t, env.dialogue.requestSnapshot())
		require.Empty(t, env.sink.transcriptsSnapshot())
		require.Equal(t, 1, env.input.openCount())
	})
}

func TestDisableMicWhileOffIsNoop(t *testing.T) {
	env := newTestEnv(t).start()
	mark := env.stateMark()
	env.disableMic()
	time.Sleep(10 * time.Millisecond)
	require.Equal(t, mark, env.stateMark())
	require.Equal(t, 0, env.input.openCount())
}
