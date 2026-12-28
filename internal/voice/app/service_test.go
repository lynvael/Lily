package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestNewServiceValidation(t *testing.T) {
	env := newTestEnv(t)
	tests := []struct {
		name    string
		opts    []Option
		wantErr error
	}{
		{name: "bad segmenter config", opts: []Option{WithSegmenterConfig(SegmenterConfig{})}, wantErr: ErrInvalidSegmenterConfig},
		{name: "bad splitter config", opts: []Option{WithSentenceSplitterConfig(SentenceSplitterConfig{})}, wantErr: ErrInvalidSentenceSplitConfig},
		{name: "bad playback rate", opts: []Option{WithPlaybackFormat(100, 2)}, wantErr: ErrInvalidOption},
		{name: "bad playback channels", opts: []Option{WithPlaybackFormat(48000, 0)}, wantErr: ErrInvalidOption},
		{name: "bad arbiter timeout", opts: []Option{WithArbiterTimeout(0)}, wantErr: ErrInvalidOption},
		{name: "bad phrase queue", opts: []Option{WithPhraseQueueCapacity(0)}, wantErr: ErrInvalidOption},
		{name: "bad capture buffer", opts: []Option{WithCaptureBufferCapacity(0)}, wantErr: ErrInvalidOption},
		{name: "bad initial volume", opts: []Option{WithInitialVolume(2)}, wantErr: ErrInvalidOption},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deps := Dependencies{
				Conversations: env.dialogue,
				Profiles:      env.profiles,
				Preferences:   env.prefs,
				Interruptions: env.arbiter,
			}
			svc, err := NewService(context.Background(), deps, tc.opts...)
			require.ErrorIs(t, err, tc.wantErr)
			require.Nil(t, svc)
		})
	}
	t.Run("missing required deps", func(t *testing.T) {
		svc, err := NewService(context.Background(), Dependencies{})
		require.ErrorIs(t, err, ErrInvalidOption)
		require.Nil(t, svc)
	})
	t.Run("missing interruption policy", func(t *testing.T) {
		svc, err := NewService(context.Background(), Dependencies{
			Conversations: env.dialogue,
			Profiles:      env.profiles,
			Preferences:   env.prefs,
		})
		require.ErrorIs(t, err, ErrInvalidOption)
		require.Nil(t, svc)
	})
}

func TestUnavailableService(t *testing.T) {
	env := newTestEnv(t)
	env.input = nil
	env.output = nil
	env.vadFactory = nil
	env.sttFactory = nil
	env.ttsFactory = nil
	env.start()
	device := env.svc.GetVoiceStatus()
	require.False(t, device.Available)
	require.Equal(t, domain.VoiceIdle, device.State)
	require.ErrorIs(t, env.svc.EnableMic(context.Background(), string(env.convID)), ErrUnavailable)
	require.NoError(t, env.svc.DisableMic(context.Background()))
	env.svc.SetVolume(0.5)
	require.Equal(t, 0.5, env.svc.GetVoiceStatus().Volume)
}

func TestEnableMicValidation(t *testing.T) {
	env := newTestEnv(t).start()
	require.ErrorIs(t, env.svc.EnableMic(context.Background(), ""), ErrInvalidConversationID)
	require.ErrorIs(t, env.svc.EnableMic(context.Background(), "   "), ErrInvalidConversationID)

	unknown := "conv_missing"
	err := env.svc.EnableMic(context.Background(), unknown)
	require.ErrorIs(t, err, ports.ErrDialogueNotFound)
	require.Equal(t, 0, env.input.openCount())
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)

	env.input.openErr = errors.New("no device")
	err = env.svc.EnableMic(context.Background(), string(env.convID))
	require.ErrorContains(t, err, "no device")
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	env.input.openErr = nil
}

func TestEnableDisableMicLifecycle(t *testing.T) {
	env := newTestEnv(t).start()
	env.enableMic()
	status := env.svc.GetVoiceStatus()
	require.True(t, status.Available)
	require.True(t, status.MicEnabled)
	require.Equal(t, domain.VoiceListening, status.State)
	require.Equal(t, 1, env.input.openCount())
	require.Equal(t, 1, env.vadFactory.detectorCount())
	require.Equal(t, []ports.CaptureRequest{{}}, env.input.requestSnapshot())

	last, ok := env.sink.lastState()
	require.True(t, ok)
	require.Equal(t, domain.VoiceListening, last.State)
	require.True(t, last.MicEnabled)
	require.Equal(t, string(env.convID), last.ConversationID)
	require.NotEmpty(t, last.SessionID)

	// Idempotent EnableMic with the same conversation is a no-op.
	mark := env.stateMark()
	require.NoError(t, env.svc.EnableMic(context.Background(), string(env.convID)))
	time.Sleep(10 * time.Millisecond)
	require.Equal(t, mark, env.stateMark())
	require.Equal(t, 1, env.input.openCount())

	env.disableMic()
	status = env.svc.GetVoiceStatus()
	require.False(t, status.MicEnabled)
	require.Equal(t, domain.VoiceIdle, status.State)
	require.Equal(t, 1, env.vadFactory.detectorCount())
	env.waitFor("capture closed", func() bool { return env.input.currentStream().closed.Load() })
	require.Equal(t, 1, env.vadFactory.closeCount())

	// DisableMic while already off is a no-op.
	env.waitState(domain.VoiceIdle)
	mark = env.stateMark()
	env.disableMic()
	time.Sleep(10 * time.Millisecond)
	require.Equal(t, mark, env.stateMark())
}

func TestEnableMicSwitchConversation(t *testing.T) {
	env := newTestEnv(t).start()
	second := env.dialogue.createConversation("Second")
	env.enableMic()
	resetsBefore := env.vadFactory.resetCount()
	mark := env.stateMark()
	require.NoError(t, env.svc.EnableMic(context.Background(), second))
	ev := env.waitStateAfter(mark, domain.VoiceListening, "")
	require.Equal(t, second, ev.ConversationID)
	require.True(t, ev.MicEnabled)
	require.Equal(t, 1, env.input.openCount())
	require.Greater(t, env.vadFactory.resetCount(), resetsBefore)
	require.Equal(t, domain.VoiceListening, env.svc.GetVoiceStatus().State)
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
}

func TestEnableMicSupersededBySecondEnable(t *testing.T) {
	env := newTestEnv(t)
	second := env.dialogue.createConversation("Second")
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	env.input.setOpenHook(func(_ context.Context, call int) error {
		if call == 1 {
			started <- struct{}{}
			<-release
		}
		return nil
	})
	env.start()

	first := make(chan error, 1)
	go func() {
		first <- env.svc.EnableMic(context.Background(), string(env.convID))
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first enable did not reach OpenCapture")
	}

	require.NoError(t, env.svc.EnableMic(context.Background(), second))
	close(release)

	select {
	case err := <-first:
		require.ErrorIs(t, err, ErrEnableSuperseded)
	case <-time.After(3 * time.Second):
		t.Fatal("superseded enable did not return")
	}
	require.Equal(t, 2, env.input.openCount())
	require.True(t, env.svc.GetVoiceStatus().MicEnabled)
	env.disableMic()
}

func TestHappyPathVoiceTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setTTSVoice("alloy-x")
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Text: "  hello there  "}, nil
	})
	env.dialogue.addReply("Hi.", " How are you?")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	last := env.waitLastStateAfter(mark, domain.VoiceListening, "")
	require.Equal(t, string(env.convID), last.ConversationID)
	require.True(t, last.MicEnabled)
	require.Empty(t, last.Error)

	transcripts := env.waitTranscripts(1)
	require.Equal(t, []VoiceTranscriptEvent{{ConversationID: string(env.convID), Text: "hello there"}}, transcripts)

	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.True(t, containsState(states, domain.VoiceTranscribing), states)
	require.True(t, containsState(states, domain.VoiceThinking), states)
	require.True(t, containsState(states, domain.VoiceSpeaking), states)
	require.True(t, containsState(states, domain.VoiceListening), states)

	messages := env.messages(env.convID)
	require.Equal(t, []string{"user:hello there", "assistant:Hi. How are you?"}, messageRolesTexts(messages))
	require.Equal(t, statusCompleted, messages[1].Status)

	require.Equal(t, []string{"stt-profile"}, engineIDs(env.sttFactory.buildSnapshot()))
	require.Equal(t, []string{"tts-profile"}, engineIDs(env.ttsFactory.buildSnapshot()))
	require.Equal(t, 1, env.sttFactory.closeCount())
	require.Equal(t, 1, env.ttsFactory.closeCount())

	sttReqs := env.sttFactory.requestsSnapshot()
	require.Len(t, sttReqs, 1)
	require.Equal(t, 16000, sttReqs[0].Audio.SampleRate)
	require.NotEmpty(t, sttReqs[0].Audio.Samples)
	require.Empty(t, sttReqs[0].Language)

	ttsReqs := env.ttsFactory.requestsSnapshot()
	require.Len(t, ttsReqs, 2)
	require.Equal(t, []string{"Hi.", "How are you?"}, []string{ttsReqs[0].Text, ttsReqs[1].Text})
	for _, req := range ttsReqs {
		require.Equal(t, "alloy-x", req.Voice)
		require.Empty(t, req.Language)
		require.Equal(t, 0.0, req.Speed)
	}

	_, playReqs := env.output.snapshot()
	require.Equal(t, []ports.PlaybackRequest{{SampleRate: 48000, Channels: 2}}, playReqs)
	stream := env.output.lastStream()
	require.NotNil(t, stream)
	samples, volumes, drains, closes := stream.snapshot()
	require.Len(t, samples, 2)
	require.NotEmpty(t, samples[0])
	require.NotEmpty(t, samples[1])
	assert.Contains(t, samples[0], float32(0.25))
	assert.Contains(t, samples[0], float32(-0.25))
	require.GreaterOrEqual(t, drains, 1)
	require.GreaterOrEqual(t, closes, 1)
	require.Contains(t, volumes, 1.0)

	status := env.svc.GetVoiceStatus()
	require.Equal(t, domain.VoiceListening, status.State)
	require.True(t, status.MicEnabled)
	require.Equal(t, 1.0, status.Volume)

	reqs := env.dialogue.requestSnapshot()
	require.Len(t, reqs, 1)
	require.Equal(t, env.convID, reqs[0].ConversationID)
	require.Equal(t, "hello there", reqs[0].Text)
	require.Empty(t, reqs[0].Directive)
}

func TestEmptyTranscriptIsNoSpeech(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Text: "   "}, nil
	})
	env.start()
	env.enableMic()
	mark := env.stateMark()
	resetsBefore := env.vadFactory.resetCount()
	env.feedSegment(8)

	final := env.waitLastStateAfter(mark, domain.VoiceListening, "")
	require.Empty(t, final.Error)
	require.True(t, final.MicEnabled)
	env.waitFor("stt closed", func() bool { return env.sttFactory.closeCount() == 1 })
	env.waitFor("vad reset", func() bool { return env.vadFactory.resetCount() > resetsBefore })

	states := env.statesAfter(mark)
	require.True(t, containsState(env.stateNamesAfter(mark), domain.VoiceTranscribing), states)
	for _, ev := range states {
		require.Empty(t, ev.Error)
	}
	require.Empty(t, env.sink.transcriptsSnapshot())
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.interruptionsSnapshot())
	require.Equal(t, []string{"stt-profile"}, engineIDs(env.sttFactory.buildSnapshot()))
	require.Len(t, env.sttFactory.requestsSnapshot(), 1)
	require.Equal(t, 1, env.sttFactory.closeCount())
	require.Greater(t, env.vadFactory.resetCount(), resetsBefore)
}

func engineIDs(ids []engines.ProfileID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func TestFirstPhraseStartsBeforeReplyDone(t *testing.T) {
	env := newTestEnv(t)
	release := make(chan struct{})
	env.dialogue.addBlockingReply(release, "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceSpeaking, "")
	env.waitFor("first phrase synthesized", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 1
	})
	reqs := env.ttsFactory.requestsSnapshot()
	require.Equal(t, "First phrase.", reqs[0].Text)
	require.True(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))

	close(release)
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	messages := env.messages(env.convID)
	require.Equal(t, []string{"user:hello", "assistant:First phrase."}, messageRolesTexts(messages))
}

func TestDiscardShortSpeech(t *testing.T) {
	env := newTestEnv(t).start()
	env.enableMic()
	mark := env.stateMark()
	resetsBefore := env.vadFactory.resetCount()
	for range 7 {
		env.feedFrame(0.9, nil)
	}
	for range 4 {
		env.feedFrame(0.0, nil)
	}
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	states := env.stateNamesAfter(mark)
	require.True(t, containsState(states, domain.VoiceCapturing), states)
	require.False(t, containsState(states, domain.VoiceTranscribing), states)
	require.Empty(t, env.sttFactory.requestsSnapshot())
	require.Empty(t, env.dialogue.requestSnapshot())
	require.Empty(t, env.sink.transcriptsSnapshot())
	env.waitFor("vad reset after discarded speech", func() bool {
		return env.vadFactory.resetCount() > resetsBefore
	})
}

func TestTranscriptionFailures(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(env *testEnv)
		wantBuild  bool
		wantClosed int
	}{
		{
			name: "no active stt profile",
			setup: func(env *testEnv) {
				env.profiles.setSTT("", ports.ErrNoActiveProfile)
			},
		},
		{
			name: "empty stt profile id",
			setup: func(env *testEnv) {
				env.profiles.setSTT("", nil)
			},
		},
		{
			name: "transcribe error",
			setup: func(env *testEnv) {
				env.sttFactory.setTranscribeFn(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
					return ports.Transcript{}, errors.New("stt down")
				})
			},
			wantBuild:  true,
			wantClosed: 1,
		},
		{
			name: "build error",
			setup: func(env *testEnv) {
				env.sttFactory.setBuildErr(errors.New("bad profile"))
			},
			wantBuild: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			tc.setup(env)
			env.start()
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)
			ev := env.waitLastStateError(domain.VoiceListening)
			require.Equal(t, "transcription failed", ev.Error)
			require.True(t, ev.MicEnabled)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceTranscribing), states)
			require.Empty(t, env.dialogue.requestSnapshot())
			require.Empty(t, env.sink.transcriptsSnapshot())
			if tc.wantBuild {
				require.Equal(t, []string{"stt-profile"}, engineIDs(env.sttFactory.buildSnapshot()))
			} else {
				require.Empty(t, env.sttFactory.buildSnapshot())
			}
			require.Equal(t, tc.wantClosed, env.sttFactory.closeCount())
		})
	}
}
