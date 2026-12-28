package app

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type testSignal struct {
	ch   chan struct{}
	once sync.Once
}

func newTestSignal() *testSignal {
	return &testSignal{ch: make(chan struct{})}
}

func (s *testSignal) C() <-chan struct{} { return s.ch }

func (s *testSignal) Release() {
	s.once.Do(func() { close(s.ch) })
}

func originalMessageID(env *testEnv) string {
	env.t.Helper()
	env.waitFor("reply delta with message id", func() bool {
		deltas := env.sink.replyDeltasSnapshot()
		return len(deltas) > 0 && deltas[0].MessageID != ""
	})
	return env.sink.replyDeltasSnapshot()[0].MessageID
}

func (e *testEnv) waitPlaybackID(want string) {
	e.t.Helper()
	e.waitFor("playback message id "+want, func() bool {
		return e.svc.GetVoiceStatus().PlaybackMessageID == want
	})
}

func TestMicrophonePermissionEnforcement(t *testing.T) {
	readErr := errors.New("preferences unavailable")
	tests := []struct {
		name string
		set  func(*fakePreferences)
		want string
	}{
		{
			name: "disabled",
			set:  func(p *fakePreferences) { p.setMicrophoneEnabled(false, nil) },
			want: "voice: microphone disabled",
		},
		{
			name: "read error fails closed",
			set:  func(p *fakePreferences) { p.setMicrophoneEnabled(true, readErr) },
			want: "preferences unavailable",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			tc.set(env.prefs)
			env.start()
			ctx := context.Background()

			applied, err := env.svc.SetMicIntent(ctx, 1, string(env.convID))
			require.False(t, applied)
			require.ErrorIs(t, err, ErrMicrophoneDisabled)
			require.ErrorContains(t, err, tc.want)
			require.Zero(t, env.input.openCount())
			require.False(t, env.svc.GetVoiceStatus().MicEnabled)

			err = env.svc.StartMicMonitor(ctx, "mic-1")
			require.ErrorIs(t, err, ErrMicrophoneDisabled)
			require.ErrorContains(t, err, tc.want)
			require.Zero(t, env.input.openCount())

			applied, err = env.svc.SetMicIntent(ctx, 100, "")
			require.True(t, applied)
			require.NoError(t, err)
			require.False(t, env.svc.GetVoiceStatus().MicEnabled)
		})
	}
}

type blockingMessagesDialogue struct {
	ports.Dialogue
	started chan struct{}
	release <-chan struct{}
}

func (d *blockingMessagesDialogue) Messages(
	ctx context.Context,
	conversationID string,
	limit int,
) ([]ports.DialogueMessage, error) {
	select {
	case d.started <- struct{}{}:
	default:
	}
	select {
	case <-d.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return d.Dialogue.Messages(ctx, conversationID, limit)
}

func TestMicrophonePermissionFencesPendingValidation(t *testing.T) {
	env := newTestEnv(t)
	started := make(chan struct{}, 1)
	release := newTestSignal()
	defer release.Release()
	env.conversations = &blockingMessagesDialogue{
		Dialogue: env.dialogue,
		started:  started,
		release:  release.C(),
	}
	env.start()
	result := make(chan micIntentClaim, 1)
	go func() {
		applied, err := env.svc.SetMicIntent(context.Background(), 1, string(env.convID))
		result <- micIntentClaim{accepted: applied, err: err}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("mic intent validation did not start")
	}
	env.prefs.setMicrophoneEnabled(false, nil)
	require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))
	release.Release()

	select {
	case got := <-result:
		require.False(t, got.accepted)
		require.NoError(t, got.err)
	case <-time.After(3 * time.Second):
		t.Fatal("fenced mic intent did not return")
	}
	require.Zero(t, env.input.openCount())
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
}

func TestEnableMicrophonePreferenceDoesNotStartCapture(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setMicrophoneEnabled(false, nil)
	env.start()
	env.prefs.setMicrophoneEnabled(true, nil)
	require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))
	time.Sleep(20 * time.Millisecond)
	require.Zero(t, env.input.openCount())
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	require.Equal(t, domain.VoiceIdle, env.svc.GetVoiceStatus().State)
}

func TestMicrophonePermissionDeniedOnActiveCaptureLeavesNoCapture(t *testing.T) {
	env := newTestEnv(t).start()
	env.enableMic()
	second := env.dialogue.createConversation("Second")
	stream := env.input.currentStream()

	env.prefs.setMicrophoneEnabled(false, nil)
	applied, err := env.svc.SetMicIntent(context.Background(), 1, second)
	require.False(t, applied)
	require.ErrorIs(t, err, ErrMicrophoneDisabled)

	status := env.svc.GetVoiceStatus()
	require.False(t, status.MicEnabled)
	require.Equal(t, domain.VoiceIdle, status.State)
	env.waitFor("capture closed after denial", func() bool { return stream.closed.Load() })
	require.Equal(t, 1, env.input.openCount())
}

func TestMicrophonePermissionRevokedDuringPendingOpen(t *testing.T) {
	t.Run("complete enable rejects and closes opened capture", func(t *testing.T) {
		env := newTestEnv(t)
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
		result := make(chan error, 1)
		go func() { result <- env.svc.EnableMic(context.Background(), string(env.convID)) }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("enable did not reach OpenCapture")
		}
		env.prefs.setMicrophoneEnabled(false, nil)
		close(release)

		select {
		case err := <-result:
			require.ErrorIs(t, err, ErrMicrophoneDisabled)
		case <-time.After(3 * time.Second):
			t.Fatal("enable did not return")
		}
		env.waitFor("opened capture closed", func() bool {
			return env.input.openCount() == 1 && env.input.currentStream().closed.Load()
		})
		require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	})

	t.Run("apply fences pending open", func(t *testing.T) {
		env := newTestEnv(t)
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
		result := make(chan error, 1)
		go func() { result <- env.svc.EnableMic(context.Background(), string(env.convID)) }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("enable did not reach OpenCapture")
		}
		env.prefs.setMicrophoneEnabled(false, nil)
		require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))
		close(release)

		select {
		case err := <-result:
			require.ErrorIs(t, err, ErrEnableSuperseded)
		case <-time.After(3 * time.Second):
			t.Fatal("enable did not return")
		}
		env.waitFor("superseded capture closed", func() bool {
			return env.input.openCount() == 1 && env.input.currentStream().closed.Load()
		})
		require.False(t, env.svc.GetVoiceStatus().MicEnabled)
	})
}

func TestApplyVoicePreferencesRevokesCaptureAndStopsMonitor(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 1, env.input.openCount())
	stream := env.input.currentStream()

	env.prefs.setMicrophoneEnabled(false, nil)
	require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))

	status := env.svc.GetVoiceStatus()
	require.False(t, status.MicEnabled)
	require.Equal(t, domain.VoiceIdle, status.State)
	env.waitFor("capture stream closed", func() bool { return stream.closed.Load() })
	env.waitFor("final zero after capture ends", func() bool {
		levels := env.sink.micLevelsSnapshot()
		return len(levels) > 0 && levels[len(levels)-1] == (VoiceMicLevelEvent{Level: 0})
	})
	require.Equal(t, 1, env.input.openCount(), "disabled microphone must not reopen the monitor")
	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() { monitoring = env.svc.monitor != nil }))
	require.False(t, monitoring)

	env.prefs.setMicrophoneEnabled(true, nil)
	require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))
	time.Sleep(20 * time.Millisecond)
	require.Equal(t, 1, env.input.openCount())
	require.False(t, env.svc.GetVoiceStatus().MicEnabled)
}

func TestApplyVoicePreferencesReadsBothPreferences(t *testing.T) {
	env := newTestEnv(t).start()
	env.prefs.setMicrophoneEnabled(false, errors.New("mic read failed"))
	env.prefs.setLilyVoiceEnabled(false, errors.New("lily read failed"))

	err := env.svc.ApplyVoicePreferences(context.Background())
	require.ErrorContains(t, err, "voice: reconcile microphone preference")
	require.ErrorContains(t, err, "mic read failed")
	require.ErrorContains(t, err, "voice: reconcile lily voice preference")
	require.ErrorContains(t, err, "lily read failed")
}

func TestSilentTurnWhenLilyVoiceDisabled(t *testing.T) {
	readErr := errors.New("preferences unavailable")
	tests := []struct {
		name string
		set  func(*fakePreferences)
	}{
		{
			name: "disabled",
			set:  func(p *fakePreferences) { p.setLilyVoiceEnabled(false, nil) },
		},
		{
			name: "read error fails closed",
			set:  func(p *fakePreferences) { p.setLilyVoiceEnabled(true, readErr) },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			tc.set(env.prefs)
			rec := &recordingVoiceUsage{}
			env.dialogue.addReply("Hello there.", " How are you?")
			env.start(
				WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
				WithUsageRecorder(rec),
			)
			env.enableMic()
			mark := env.stateMark()
			env.feedSegment(8)

			env.waitListeningClean(1)
			env.waitReplyState(1, 0, 0)
			states := env.stateNamesAfter(mark)
			require.True(t, containsState(states, domain.VoiceThinking), states)
			require.True(t, containsState(states, domain.VoiceListening), states)
			require.False(t, containsState(states, domain.VoiceSpeaking), states)
			for _, ev := range env.statesAfter(mark) {
				require.Empty(t, ev.PlaybackMessageID)
			}

			require.Empty(t, env.ttsFactory.buildSnapshot())
			require.Empty(t, env.ttsFactory.requestsSnapshot())
			require.Zero(t, env.output.openCount())
			require.Empty(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS))

			dones := env.sink.replyDonesSnapshot()
			require.Len(t, dones, 1)
			require.Equal(t, "Hello there. How are you?", dones[0].Text)
			require.Len(t, env.sink.replyDeltasSnapshot(), 2)
			require.Len(t, env.sink.transcriptsSnapshot(), 1)
			require.Empty(t, env.sink.replyCancelsSnapshot())
			require.Empty(t, env.sink.replyFailuresSnapshot())
			messages := env.messages(env.convID)
			require.Equal(t, []string{"user:hello", "assistant:Hello there. How are you?"}, messageRolesTexts(messages))
			require.Equal(t, statusCompleted, messages[1].Status)
		})
	}
}

func TestSilentTurnEmptyReplyUsesActualText(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setLilyVoiceEnabled(false, nil)
	env.dialogue.addReply("   ")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	mark := env.stateMark()
	env.feedSegment(8)

	env.waitListeningClean(1)
	env.waitReplyState(0, 1, 0)
	failures := env.sink.replyFailuresSnapshot()
	require.Len(t, failures, 1)
	require.Equal(t, "empty reply", failures[0].Error)
	require.False(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))
	require.Empty(t, env.ttsFactory.buildSnapshot())
}

func TestEnablingLilyVoiceDoesNotResurrectSilentTurn(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setLilyVoiceEnabled(false, nil)
	stream := newControlledReplyStream()
	msgID := "msg_silent"
	stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "Hello."})
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return stream, nil
		},
	}
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	originalMessageID(env)
	require.Empty(t, env.ttsFactory.buildSnapshot())

	env.prefs.setLilyVoiceEnabled(true, nil)
	require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: " More."})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDone, MessageID: msgID, Text: "Hello. More."})
	env.waitReplyState(1, 0, 0)
	require.NoError(t, stream.Close())
	env.waitListeningClean(1)

	require.Empty(t, env.ttsFactory.buildSnapshot())
	require.Empty(t, env.ttsFactory.requestsSnapshot())
	require.False(t, containsState(env.stateNamesAfter(0), domain.VoiceSpeaking))
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
}

func TestApplyVoicePreferencesDisablesCurrentTurn(t *testing.T) {
	env := newTestEnv(t)
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	env.waitFor("tts usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 1
	})
	usageBefore := len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS))

	env.prefs.setLilyVoiceEnabled(false, nil)
	require.NoError(t, env.svc.ApplyVoicePreferences(context.Background()))
	env.waitFor("thinking after silence", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	require.Empty(t, env.svc.GetVoiceStatus().PlaybackMessageID)
	require.Empty(t, env.sink.replyCancelsSnapshot())

	release.Release()
	env.waitReplyState(1, 0, 0)
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	env.waitFor("listening after silent finish", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening
	})
	require.Len(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS), usageBefore)
}

func TestStopPlaybackSilencesWhileGenerationContinues(t *testing.T) {
	env := newTestEnv(t)
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	rec := &recordingVoiceUsage{}
	env.start(
		WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}),
		WithUsageRecorder(rec),
	)
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	var published bool
	for _, ev := range env.sink.statesSnapshot() {
		if ev.State == domain.VoiceSpeaking && ev.PlaybackMessageID == msgID {
			published = true
		}
	}
	require.True(t, published, "speaking state must publish playbackMessageId")
	env.waitFor("tts usage recorded", func() bool {
		return len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS)) >= 1
	})
	usageBefore := len(speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS))
	stateMark := env.stateMark()

	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking state after stop", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	status := env.svc.GetVoiceStatus()
	require.Equal(t, domain.VoiceThinking, status.State)
	require.Empty(t, status.PlaybackMessageID)
	require.True(t, status.MicEnabled)
	require.False(t, containsState(env.stateNamesAfter(stateMark), domain.VoiceSpeaking))
	require.Empty(t, env.sink.replyCancelsSnapshot())
	require.Empty(t, env.sink.replyFailuresSnapshot())

	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	require.Equal(t, "First phrase.", env.sink.replyDonesSnapshot()[0].Text)
	require.Len(t, speechEntriesOfKind(rec.speechSnapshot(), ports.UsageKindTTS), usageBefore)
	messages := env.messages(env.convID)
	require.Equal(t, statusCompleted, messages[1].Status)
}

func TestStopPlaybackNoOpCases(t *testing.T) {
	t.Run("no turn", func(t *testing.T) {
		env := newTestEnv(t).start()
		mark := env.stateMark()
		require.NoError(t, env.svc.StopPlayback(context.Background(), "msg_missing"))
		require.NoError(t, env.svc.StopPlayback(context.Background(), ""))
		require.Equal(t, mark, env.stateMark())
	})

	t.Run("empty wrong id duplicate", func(t *testing.T) {
		env := newTestEnv(t)
		release := newTestSignal()
		defer release.Release()
		env.dialogue.addBlockingReply(release.C(), "First phrase.")
		env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
		env.enableMic()
		env.feedSegment(8)
		msgID := originalMessageID(env)
		env.waitFor("speaking state with playback id", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceSpeaking && ev.PlaybackMessageID == msgID
		})
		env.waitPlaybackID(msgID)

		mark := env.stateMark()
		require.NoError(t, env.svc.StopPlayback(context.Background(), ""))
		require.NoError(t, env.svc.StopPlayback(context.Background(), "msg_other"))
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, mark, env.stateMark())
		require.Equal(t, msgID, env.svc.GetVoiceStatus().PlaybackMessageID)

		require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
		env.waitFor("thinking state delivered", func() bool {
			ev, ok := env.sink.lastState()
			return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
		})
		env.waitFor("thinking status after stop", func() bool {
			return env.svc.GetVoiceStatus().State == domain.VoiceThinking
		})
		afterStop := env.stateMark()
		require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
		time.Sleep(20 * time.Millisecond)
		require.Equal(t, afterStop, env.stateMark())

		release.Release()
		env.waitReplyState(1, 0, 0)
		env.waitListeningClean(1)
	})
}

func TestStopPlaybackBeforePlaybackStarts(t *testing.T) {
	env := newTestEnv(t)
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "Long text without a boundary")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 100}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceThinking)
	require.Empty(t, env.svc.GetVoiceStatus().PlaybackMessageID)

	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	mark := env.stateMark()
	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)

	require.False(t, containsState(env.stateNamesAfter(mark), domain.VoiceSpeaking))
	require.Empty(t, env.ttsFactory.buildSnapshot())
	require.Empty(t, env.ttsFactory.requestsSnapshot())
	require.Zero(t, env.output.openCount())
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	require.Equal(t, "Long text without a boundary", env.sink.replyDonesSnapshot()[0].Text)
}

func TestStopPlaybackAfterTerminalAndSettledFinishesImmediately(t *testing.T) {
	env := newTestEnv(t)
	release := newTestSignal()
	drainRelease := newTestSignal()
	defer release.Release()
	defer drainRelease.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	stream := env.output.lastStream()
	require.NotNil(t, stream)
	stream.setDrainFn(func(context.Context) error {
		<-drainRelease.C()
		return nil
	})

	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitFor("stream settled", func() bool {
		var settled bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			settled = env.svc.turn != nil && env.svc.turn.streamSettled
		}))
		return settled
	})

	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("listening after immediate finish", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && ev.PlaybackMessageID == ""
	})
	var turnActive bool
	require.True(t, env.svc.postWait(context.Background(), func() { turnActive = env.svc.turn != nil }))
	require.False(t, turnActive)
	require.Empty(t, env.sink.replyCancelsSnapshot())

	drainRelease.Release()
	time.Sleep(20 * time.Millisecond)
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackBeforeStreamSettledWaitsForSettlement(t *testing.T) {
	env := newTestEnv(t)
	stream := newControlledReplyStream()
	msgID := "msg_late"
	stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "First phrase."})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDone, MessageID: msgID, Text: "First phrase."})
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return stream, nil
		},
	}
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	env.waitState(domain.VoiceSpeaking)
	env.waitReplyState(1, 0, 0)
	env.waitPlaybackID(msgID)

	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking while stream unsettled", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	require.True(t, func() bool {
		var active bool
		require.True(t, env.svc.postWait(context.Background(), func() { active = env.svc.turn != nil }))
		return active
	}())

	require.NoError(t, stream.Close())
	env.waitFor("listening after settlement", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening
	})
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackThenGenerationFailureOrCancel(t *testing.T) {
	tests := []struct {
		name       string
		cancel     bool
		wantCancel int
	}{
		{name: "stream error", wantCancel: 0},
		{name: "unexpected cancel", cancel: true, wantCancel: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			stream := newControlledReplyStream()
			msgID := "msg_terminal"
			stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
			stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "First phrase."})
			env.conversations = &hookDialogue{
				base: env.dialogue,
				sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
					return stream, nil
				},
			}
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
			env.enableMic()
			env.feedSegment(8)
			env.waitState(domain.VoiceSpeaking)
			env.waitPlaybackID(msgID)

			require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
			if tc.cancel {
				stream.send(ports.DialogueEvent{Kind: ports.DialogueCancelled, MessageID: msgID})
			} else {
				stream.fail(errors.New("provider died"))
			}
			env.waitFor("terminal after stop", func() bool {
				return len(env.sink.replyFailuresSnapshot()) == 1 ||
					len(env.sink.replyCancelsSnapshot()) == 1
			})
			env.waitFor("listening after failure", func() bool {
				ev, ok := env.sink.lastState()
				return ok && ev.State == domain.VoiceListening
			})
			require.Len(t, env.sink.replyFailuresSnapshot(), 1-tc.wantCancel)
			require.Len(t, env.sink.replyCancelsSnapshot(), tc.wantCancel)
			require.Empty(t, env.sink.replyDonesSnapshot())
		})
	}
}

func TestStopPlaybackDuringBargeInDiscardNormalizesToThinking(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)

	mark := env.stateMark()
	env.feedFrame(0.9, nil)
	env.waitStateAfter(mark, domain.VoiceCapturing, "")
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("playback id cleared while capturing", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceCapturing && ev.PlaybackMessageID == ""
	})
	stopMark := env.stateMark()

	for range 6 {
		env.feedFrame(0.9, nil)
	}
	for range 4 {
		env.feedFrame(0.0, nil)
	}
	env.waitFor("thinking after discarded barge-in", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	require.False(t, containsState(env.stateNamesAfter(stopMark), domain.VoiceSpeaking))
	require.Empty(t, env.sink.replyCancelsSnapshot())

	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackDuringBargeInArbitrationContinue(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	decisionRelease := newTestSignal()
	defer decisionRelease.Release()
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		select {
		case <-decisionRelease.C():
		case <-ctx.Done():
			return testArbiterResult{}, ctx.Err()
		}
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.dialogue.addReply("Second reply.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceArbitrating, "")
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("playback id cleared while arbitrating", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceArbitrating && ev.PlaybackMessageID == ""
	})
	stopMark := env.stateMark()
	decisionRelease.Release()
	env.waitFor("thinking after continue", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	require.False(t, containsState(env.stateNamesAfter(stopMark), domain.VoiceSpeaking))
	require.Empty(t, env.sink.replyCancelsSnapshot())

	release.Release()
	env.waitReplyState(2, 0, 0)
	env.waitListeningClean(2)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackDuringBargeInTranscriptionFailure(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	var calls atomic.Int32
	env.sttFactory.setTranscribeFn(func(_ context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		if calls.Add(1) == 1 {
			return ports.Transcript{Text: "hello"}, nil
		}
		return ports.Transcript{}, errors.New("stt failed")
	})
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceTranscribing, "")
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking after transcription failure", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	stopMark := env.stateMark()
	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	require.False(t, containsState(env.stateNamesAfter(stopMark), domain.VoiceSpeaking))
}

func TestStopPlaybackDuringBargeInDisableMic(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	release := newTestSignal()
	defer release.Release()
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
	arbiterStarted := make(chan struct{}, 1)
	arbiterRelease := newTestSignal()
	defer arbiterRelease.Release()
	env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
		select {
		case arbiterStarted <- struct{}{}:
		default:
		}
		select {
		case <-arbiterRelease.C():
		case <-ctx.Done():
			return testArbiterResult{}, ctx.Err()
		}
		return testArbiterResult{Decision: ports.ArbiterContinue}, nil
	})
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceArbitrating, "")
	select {
	case <-arbiterStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("arbiter did not start")
	}
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	require.NoError(t, env.svc.DisableMic(context.Background()))
	env.waitFor("thinking after mic disable during barge-in", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && !ev.MicEnabled
	})
	arbiterRelease.Release()
	release.Release()
	env.waitFor("idle after reply finish", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceIdle && !ev.MicEnabled
	})
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackDuringBargeInNoSpeech(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setBargeIn(true)
	var calls atomic.Int32
	env.sttFactory.setTranscribeFn(func(_ context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		if calls.Add(1) == 1 {
			return ports.Transcript{Text: "hello"}, nil
		}
		return ports.Transcript{Text: "   "}, nil
	})
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	mark := env.stateMark()
	env.feedSegment(8)
	env.waitStateAfter(mark, domain.VoiceTranscribing, "")
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking after no speech", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	stopMark := env.stateMark()
	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	require.False(t, containsState(env.stateNamesAfter(stopMark), domain.VoiceSpeaking))
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackDuringBargeInYieldRetortKeepsCancellation(t *testing.T) {
	tests := []struct {
		name     string
		decision ports.ArbiterDecision
	}{
		{name: "yield", decision: ports.ArbiterYield},
		{name: "retort", decision: ports.ArbiterRetort},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setBargeIn(true)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "wait").fn)
			decisionRelease := newTestSignal()
			defer decisionRelease.Release()
			env.arbiter.setDecideFn(func(ctx context.Context, _ testArbiterConfig, _ testArbiterInput) (testArbiterResult, error) {
				select {
				case <-decisionRelease.C():
				case <-ctx.Done():
					return testArbiterResult{}, ctx.Err()
				}
				return testArbiterResult{Decision: tc.decision}, nil
			})
			release := newTestSignal()
			defer release.Release()
			env.dialogue.addBlockingReply(release.C(), "First phrase.")
			env.dialogue.addReply("Second reply.")
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
			env.enableMic()
			env.feedSegment(8)
			msgID := originalMessageID(env)
			env.waitState(domain.VoiceSpeaking)
			env.waitPlaybackID(msgID)
			mark := env.stateMark()
			env.feedSegment(8)
			env.waitStateAfter(mark, domain.VoiceArbitrating, "")

			require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
			decisionRelease.Release()
			env.waitInterruptions(1)
			env.waitReplyState(1, 0, 1)
			env.waitListeningClean(2)
			require.Empty(t, env.sink.replyFailuresSnapshot())
			cancels := env.sink.replyCancelsSnapshot()
			require.Len(t, cancels, 1)
			require.Equal(t, msgID, cancels[0].MessageID)
			dones := env.sink.replyDonesSnapshot()
			require.Len(t, dones, 1)
			require.Equal(t, "Second reply.", dones[0].Text)
		})
	}
}

func TestStopPlaybackIdSurvivesConversationMove(t *testing.T) {
	env := newTestEnv(t)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	moveGate := make(chan struct{})
	secondGate := make(chan struct{})
	env.dialogue.addScript(func(ctx context.Context, _ *fakeDialogue, run *replyRun) {
		run.start()
		run.delta("First phrase.")
		select {
		case <-moveGate:
		case <-ctx.Done():
			run.cancelled()
			return
		}
		run.emitConversationCreated("Fresh topic")
		select {
		case <-secondGate:
		case <-ctx.Done():
			run.cancelled()
			return
		}
		run.delta("Second phrase.")
		run.complete()
	})
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)

	close(moveGate)
	var destID string
	env.waitFor("conversation move with playback id", func() bool {
		created := env.sink.createdConvsSnapshot()
		if len(created) == 0 {
			return false
		}
		destID = created[0].ConversationID
		for _, ev := range env.sink.statesSnapshot() {
			if ev.ConversationID == destID && ev.PlaybackMessageID == msgID {
				return true
			}
		}
		return false
	})
	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking after move stop", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.ConversationID == destID && ev.PlaybackMessageID == ""
	})
	close(secondGate)
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
}

func TestPlaybackMessageIDClearedOnFailureAndCancel(t *testing.T) {
	tests := []struct {
		name   string
		cancel bool
	}{
		{name: "stream failure", cancel: false},
		{name: "generation cancelled", cancel: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			stream := newControlledReplyStream()
			msgID := "msg_clear"
			stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
			stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "First phrase."})
			env.conversations = &hookDialogue{
				base: env.dialogue,
				sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
					return stream, nil
				},
			}
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
			env.enableMic()
			env.feedSegment(8)
			env.waitState(domain.VoiceSpeaking)
			env.waitPlaybackID(msgID)

			if tc.cancel {
				stream.send(ports.DialogueEvent{Kind: ports.DialogueCancelled, MessageID: msgID})
			} else {
				stream.fail(errors.New("provider died"))
			}
			env.waitFor("terminal failure", func() bool {
				return len(env.sink.replyFailuresSnapshot())+len(env.sink.replyCancelsSnapshot()) == 1
			})
			env.waitFor("cleared playback id", func() bool {
				ev, ok := env.sink.lastState()
				return ok && ev.State == domain.VoiceListening && ev.PlaybackMessageID == ""
			})
			require.Empty(t, env.svc.GetVoiceStatus().PlaybackMessageID)
		})
	}
}

func TestStopPlaybackDuringStreamingSynthesis(t *testing.T) {
	env := newTestEnv(t)
	clipRelease := newTestSignal()
	defer clipRelease.Release()
	var once atomic.Bool
	env.ttsFactory.enableStreaming(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClipStream, error) {
		return &fakeClipStream{recvFn: func() (ports.AudioChunk, error) {
			select {
			case <-clipRelease.C():
			case <-ctx.Done():
				return ports.AudioChunk{}, ctx.Err()
			}
			if once.CompareAndSwap(false, true) {
				return ports.AudioChunk{Samples: []float32{0.2, -0.2}, SampleRate: 24000}, nil
			}
			return ports.AudioChunk{}, io.EOF
		}}, nil
	})
	release := newTestSignal()
	defer release.Release()
	env.dialogue.addBlockingReply(release.C(), "First phrase.")
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}))
	env.enableMic()
	env.feedSegment(8)
	msgID := originalMessageID(env)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)

	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking after streaming stop", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	clipRelease.Release()
	release.Release()
	env.waitReplyState(1, 0, 0)
	env.waitListeningClean(1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestStopPlaybackClearsDeferredAckAndBlockedPhraseQueue(t *testing.T) {
	env := newTestEnv(t)
	synthRelease := newTestSignal()
	defer synthRelease.Release()
	env.ttsFactory.setSynthFn(func(ctx context.Context, _ ports.SynthesizeRequest) (ports.AudioClip, error) {
		select {
		case <-synthRelease.C():
		case <-ctx.Done():
			return ports.AudioClip{}, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			return ports.AudioClip{}, err
		}
		return ports.AudioClip{Samples: []float32{0.25, -0.25}, SampleRate: 24000, Channels: 1}, nil
	})
	stream := newControlledReplyStream()
	msgID := "msg_queue"
	stream.send(ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: msgID})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: msgID, Delta: "One. Two. Three."})
	stream.send(ports.DialogueEvent{Kind: ports.DialogueDone, MessageID: msgID, Text: "One. Two. Three."})
	env.conversations = &hookDialogue{
		base: env.dialogue,
		sendFn: func(context.Context, string, []string, string) (ports.DialogueStream, error) {
			return stream, nil
		},
	}
	env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: 1}), WithPhraseQueueCapacity(1))
	env.enableMic()
	env.feedSegment(8)
	env.waitState(domain.VoiceSpeaking)
	env.waitPlaybackID(msgID)
	env.waitFor("deferred phrase ack", func() bool {
		var deferred bool
		require.True(t, env.svc.postWait(context.Background(), func() {
			deferred = env.svc.turn != nil && env.svc.turn.deferredAck != nil
		}))
		return deferred
	})

	require.NoError(t, env.svc.StopPlayback(context.Background(), msgID))
	env.waitFor("thinking after queued stop", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceThinking && ev.PlaybackMessageID == ""
	})
	synthRelease.Release()
	require.NoError(t, stream.Close())
	env.waitFor("done and listening after stop", func() bool {
		ev, ok := env.sink.lastState()
		return ok && ev.State == domain.VoiceListening && len(env.sink.replyDonesSnapshot()) == 1
	})
	require.Len(t, env.sink.replyDonesSnapshot(), 1)
	require.Empty(t, env.sink.replyCancelsSnapshot())
}

func TestMicLevelAutomaticDuringCapture(t *testing.T) {
	env := newTestEnv(t)
	env.spool = &fakeEventSpool{}
	env.start(WithMicLevelInterval(testMonitorInterval))
	env.enableMic()
	env.pushFrames(env.input.currentStream(), 24, 0.1)
	ev := env.waitMicLevel(0, "automatic capture level", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.GreaterOrEqual(t, ev.Level, 0.5)
	require.Zero(t, env.input.openCount()-1)
	var monitoring bool
	require.True(t, env.svc.postWait(context.Background(), func() { monitoring = env.svc.monitor != nil }))
	require.False(t, monitoring)

	// Stopping an absent monitor must not disturb or zero the active feed.
	before := len(env.sink.micLevelsSnapshot())
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	env.waitMicLevel(before, "capture feed continues after stop", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0
	})

	env.spool.mu.Lock()
	pushCalls := env.spool.pushCalls
	records := len(env.spool.records)
	env.spool.mu.Unlock()
	require.Zero(t, pushCalls)
	require.Zero(t, records)

	env.disableMic()
	levels := env.sink.micLevelsSnapshot()
	require.Equal(t, VoiceMicLevelEvent{Level: 0}, levels[len(levels)-1])
}

func TestMicMonitorStopDuringCaptureDoesNotDisturbFeed(t *testing.T) {
	env := startMonitorEnv(t)
	env.enableMic()
	require.NoError(t, env.svc.StartMicMonitor(context.Background(), "mic-2"))
	require.Equal(t, 1, env.input.openCount())
	before := len(env.sink.micLevelsSnapshot())
	env.feedFrame(0.0, nil)
	env.waitMicLevel(before, "capture level before monitor stop", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})

	mark := len(env.sink.micLevelsSnapshot())
	require.NoError(t, env.svc.StopMicMonitor(context.Background()))
	for _, ev := range env.sink.micLevelsSnapshot()[mark:] {
		require.NotEqual(t, VoiceMicLevelEvent{Level: 0}, ev)
	}
	after := len(env.sink.micLevelsSnapshot())
	env.feedFrame(0.0, nil)
	env.waitMicLevel(after, "capture feed after monitor stop", func(ev VoiceMicLevelEvent) bool {
		return ev.Error == "" && ev.Level > 0.5
	})
	require.Equal(t, 1, env.input.openCount())
}
