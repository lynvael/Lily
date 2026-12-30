package app_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type fakeProfiles struct{}

func (fakeProfiles) ActiveSTTProfile(context.Context) (engines.ProfileID, error) { return "stt", nil }
func (fakeProfiles) ActiveTTSProfile(context.Context) (engines.ProfileID, error) { return "tts", nil }

type fakePrefs struct {
	mu          sync.Mutex
	lilyVoice   bool
	microphone  bool
	bargeIn     bool
	phraseLimit int
}

func (p *fakePrefs) CapturePreferences(context.Context) (ports.CapturePreferences, error) {
	return ports.CapturePreferences{
		BargeIn:          p.bargeIn,
		MicSensitivityDb: ports.DefaultMicSensitivityDb,
	}, nil
}
func (p *fakePrefs) MicrophoneEnabled(context.Context) (bool, error) { return p.microphone, nil }
func (p *fakePrefs) LilyVoiceEnabled(context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lilyVoice, nil
}
func (p *fakePrefs) PlaybackVolume(context.Context) (float64, error) { return 1, nil }
func (p *fakePrefs) TTSVoice(context.Context) (string, error)        { return "", nil }
func (p *fakePrefs) TTSPhraseLimitRunes(context.Context) (int, error) {
	if p.phraseLimit > 0 {
		return p.phraseLimit, nil
	}
	return 120, nil
}
func (p *fakePrefs) NoiseSuppression(context.Context) (ports.NoiseSuppression, error) {
	return ports.NoiseSuppression{}, nil
}
func (p *fakePrefs) AudioInputDevice(context.Context) (string, error)  { return "", nil }
func (p *fakePrefs) AudioOutputDevice(context.Context) (string, error) { return "", nil }

type fakeConversations struct {
	mu        sync.Mutex
	sends     []string
	replyID   string
	sendErr   error
	cancelled []string
}

func (f *fakeConversations) SendMessages(_ context.Context, texts []string, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, texts...)
	if f.sendErr != nil {
		return "", f.sendErr
	}
	if f.replyID == "" {
		f.replyID = "msg_reply"
	}
	return f.replyID, nil
}
func (f *fakeConversations) AppendUserMessages(_ context.Context, texts []string) ([]string, error) {
	ids := make([]string, len(texts))
	for i := range ids {
		ids[i] = fmt.Sprintf("msg_append_%d", i+1)
	}
	return ids, nil
}

func (f *fakeConversations) CancelReply(_ context.Context, replyID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, replyID)
	return nil
}

type fakeInterruption struct{}
type fakePrep struct{}

func (fakePrep) Configured() bool { return false }
func (fakeInterruption) Prepare(context.Context) (ports.InterruptionPreparation, error) {
	return fakePrep{}, nil
}
func (fakeInterruption) Resolve(context.Context, ports.InterruptionPreparation, ports.InterruptionInput) ports.InterruptionResult {
	return ports.InterruptionResult{Decision: ports.ArbiterYield}
}

type fakeSynth struct {
	mu      sync.Mutex
	phrases []string
	closed  bool
}

func (s *fakeSynth) Synthesize(_ context.Context, req ports.SynthesizeRequest) (ports.AudioClip, error) {
	s.mu.Lock()
	s.phrases = append(s.phrases, req.Text)
	s.mu.Unlock()
	return ports.AudioClip{Samples: []float32{0.1, 0.2, 0.3}, SampleRate: 24000, Channels: 1}, nil
}
func (s *fakeSynth) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

type fakeSynthFactory struct {
	synth *fakeSynth
	err   error
}

func (f *fakeSynthFactory) Build(context.Context, engines.ProfileID) (ports.Synthesizer, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.synth == nil {
		f.synth = &fakeSynth{}
	}
	return f.synth, nil
}

type fakePlayback struct {
	mu      sync.Mutex
	written []float32
	drained bool
	closed  bool
	volume  float64
}

func (p *fakePlayback) Info() ports.PlaybackInfo {
	return ports.PlaybackInfo{SampleRate: 48000, Channels: 2}
}
func (p *fakePlayback) Write(_ context.Context, samples []float32) error {
	p.mu.Lock()
	p.written = append(p.written, samples...)
	p.mu.Unlock()
	return nil
}
func (p *fakePlayback) SetVolume(v float64) error {
	p.mu.Lock()
	p.volume = v
	p.mu.Unlock()
	return nil
}
func (p *fakePlayback) Drain(context.Context) error {
	p.mu.Lock()
	p.drained = true
	p.mu.Unlock()
	return nil
}
func (p *fakePlayback) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	return nil
}

type fakeAudioOutput struct {
	mu        sync.Mutex
	playbacks []*fakePlayback
	openErr   error
}

func (o *fakeAudioOutput) OpenPlayback(context.Context, ports.PlaybackRequest) (ports.PlaybackStream, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.openErr != nil {
		return nil, o.openErr
	}
	p := &fakePlayback{}
	o.playbacks = append(o.playbacks, p)
	return p, nil
}
func (o *fakeAudioOutput) last() *fakePlayback {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.playbacks) == 0 {
		return nil
	}
	return o.playbacks[len(o.playbacks)-1]
}

type fakeUsage struct {
	mu        sync.Mutex
	speech    []ports.SpeechUsageEntry
	decisions []ports.DecisionUsageEntry
}

func (u *fakeUsage) RecordSpeechUsage(_ context.Context, e ports.SpeechUsageEntry) error {
	u.mu.Lock()
	u.speech = append(u.speech, e)
	u.mu.Unlock()
	return nil
}
func (u *fakeUsage) RecordDecisionUsage(_ context.Context, e ports.DecisionUsageEntry) error {
	u.mu.Lock()
	u.decisions = append(u.decisions, e)
	u.mu.Unlock()
	return nil
}

type fakeSink struct {
	mu            sync.Mutex
	states        []voiceapp.VoiceStateEvent
	transcripts   []voiceapp.VoiceTranscriptEvent
	interruptions []voiceapp.VoiceInterruptionEvent
}

func (s *fakeSink) VoiceState(e voiceapp.VoiceStateEvent) {
	s.mu.Lock()
	s.states = append(s.states, e)
	s.mu.Unlock()
}
func (s *fakeSink) VoiceTranscript(e voiceapp.VoiceTranscriptEvent) {
	s.mu.Lock()
	s.transcripts = append(s.transcripts, e)
	s.mu.Unlock()
}
func (s *fakeSink) VoiceInterruption(e voiceapp.VoiceInterruptionEvent) {
	s.mu.Lock()
	s.interruptions = append(s.interruptions, e)
	s.mu.Unlock()
}

type env struct {
	svc   *voiceapp.Service
	conv  *fakeConversations
	prefs *fakePrefs
	synth *fakeSynth
	out   *fakeAudioOutput
	usage *fakeUsage
	sink  *fakeSink
}

func newEnv(t *testing.T, opts ...voiceapp.Option) *env {
	t.Helper()
	e := &env{
		conv:  &fakeConversations{},
		prefs: &fakePrefs{lilyVoice: true, microphone: true, bargeIn: true},
		synth: &fakeSynth{},
		out:   &fakeAudioOutput{},
		usage: &fakeUsage{},
		sink:  &fakeSink{},
	}
	base := []voiceapp.Option{
		voiceapp.WithEventSink(e.sink),
		voiceapp.WithInitialVolume(0.5),
		voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 5}),
		voiceapp.WithLogger(slog.New(slog.DiscardHandler)),
		voiceapp.WithUsageRecorder(e.usage),
	}
	base = append(base, opts...)
	svc, err := voiceapp.NewService(context.Background(), voiceapp.Dependencies{
		Conversations: e.conv,
		Profiles:      fakeProfiles{},
		Preferences:   e.prefs,
		Interruptions: fakeInterruption{},
		Synthesizers:  &fakeSynthFactory{synth: e.synth},
		AudioOutput:   e.out,
	}, base...)
	require.NoError(t, err)
	e.svc = svc
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Stop(ctx)
	})
	return e
}

func started(id string, users ...string) ports.DialogueEvent {
	return ports.DialogueEvent{Kind: ports.DialogueStarted, MessageID: id, UserMessageIDs: users,
		Speech: &ports.DialogueSpeech{Signal: ports.SpeechSignalFirstRound, Round: 1}}
}

func done(id, text string) ports.DialogueEvent {
	return ports.DialogueEvent{Kind: ports.DialogueDone, MessageID: id, Text: text,
		Speech: &ports.DialogueSpeech{Signal: ports.SpeechSignalFinal, FinalText: text, AlreadyStreamed: true}}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	require.Fail(t, "condition not met")
}

func TestTextTurnSpeaksWithMicOffAndNoVAD(t *testing.T) {
	e := newEnv(t)
	e.svc.HandleReplyEvent(started("msg_1", "u1"))
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_1", Delta: "hello world"})
	e.svc.HandleReplyEvent(done("msg_1", "hello world"))
	e.svc.HandleReplySettled("msg_1", nil)

	waitFor(t, func() bool {
		pb := e.out.last()
		if pb == nil {
			return false
		}
		pb.mu.Lock()
		defer pb.mu.Unlock()
		return pb.drained && pb.closed
	})
	e.synth.mu.Lock()
	require.NotEmpty(t, e.synth.phrases)
	e.synth.mu.Unlock()
	pb := e.out.last()
	pb.mu.Lock()
	require.NotEmpty(t, pb.written)
	require.True(t, pb.drained)
	pb.mu.Unlock()
	waitFor(t, func() bool {
		return e.svc.GetVoiceStatus().State == domain.VoiceIdle
	})
	e.usage.mu.Lock()
	require.NotEmpty(t, e.usage.speech)
	for _, entry := range e.usage.speech {
		require.Equal(t, ports.UsageKindTTS, entry.Kind)
		require.Equal(t, "msg_1", entry.MessageID)
	}
	e.usage.mu.Unlock()
}

func TestLilyVoiceDisabledSuppressesTTSUsageAndPlayback(t *testing.T) {
	e := newEnv(t)
	e.prefs.mu.Lock()
	e.prefs.lilyVoice = false
	e.prefs.mu.Unlock()
	e.svc.HandleReplyEvent(started("msg_1", "u1"))
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_1", Delta: "hello world"})
	e.svc.HandleReplyEvent(done("msg_1", "hello world"))
	e.svc.HandleReplySettled("msg_1", nil)
	time.Sleep(50 * time.Millisecond)
	e.usage.mu.Lock()
	require.Empty(t, e.usage.speech)
	e.usage.mu.Unlock()
	require.Nil(t, e.out.last())
	require.Equal(t, domain.VoiceIdle, e.svc.GetVoiceStatus().State)
}

func TestSetMicIntentTargetFreeAndStale(t *testing.T) {
	e := newEnv(t)
	applied, err := e.svc.SetMicIntent(context.Background(), 1, false)
	require.NoError(t, err)
	require.True(t, applied)
	_, err = e.svc.SetMicIntent(context.Background(), 2, true)
	require.ErrorIs(t, err, voiceapp.ErrUnavailable)
	applied, err = e.svc.SetMicIntent(context.Background(), 1, false)
	require.NoError(t, err)
	require.False(t, applied)
	_, err = e.svc.SetMicIntent(context.Background(), 0, true)
	require.ErrorIs(t, err, voiceapp.ErrInvalidMicSequence)
}

func TestStopPlaybackOnlySilencesOutputAndKeepsMic(t *testing.T) {
	e := newEnv(t)
	e.svc.HandleReplyEvent(started("msg_1"))
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_1", Delta: "phrase one"})
	e.svc.HandleReplyEvent(done("msg_1", "phrase one"))
	waitFor(t, func() bool { return e.svc.GetVoiceStatus().PlaybackMessageID == "msg_1" })
	require.NoError(t, e.svc.StopPlayback(context.Background(), "msg_1"))
	waitFor(t, func() bool { return e.svc.GetVoiceStatus().PlaybackMessageID == "" })
	require.False(t, e.svc.GetVoiceStatus().MicEnabled)
}

func TestNewReplyStartedRetiresResidualSpeechBeforeNewTurn(t *testing.T) {
	e := newEnv(t)
	e.svc.HandleReplyEvent(started("msg_1"))
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_1", Delta: "old speech"})
	e.svc.HandleReplyEvent(done("msg_1", "old speech"))
	waitFor(t, func() bool { return e.svc.GetVoiceStatus().PlaybackMessageID == "msg_1" })

	e.svc.HandleReplyEvent(started("msg_2"))
	waitFor(t, func() bool {
		status := e.svc.GetVoiceStatus()
		return status.PlaybackMessageID == "" || status.PlaybackMessageID == "msg_2"
	})
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_2", Delta: "new speech"})
	e.svc.HandleReplyEvent(done("msg_2", "new speech"))
	e.svc.HandleReplySettled("msg_2", nil)
	waitFor(t, func() bool {
		pb := e.out.last()
		if pb == nil {
			return false
		}
		pb.mu.Lock()
		defer pb.mu.Unlock()
		return pb.drained && pb.closed
	})
	e.synth.mu.Lock()
	require.Contains(t, e.synth.phrases, "new speech")
	e.synth.mu.Unlock()
	require.Empty(t, e.svc.GetVoiceStatus().PlaybackMessageID)
}

func TestHandleReplySettledUnknownIDDoesNotSettleNewTurn(t *testing.T) {
	e := newEnv(t)
	e.svc.HandleReplyEvent(started("msg_new"))
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_new", Delta: "still active"})
	e.svc.HandleReplySettled("msg_old", nil)
	time.Sleep(30 * time.Millisecond)
	e.svc.HandleReplyEvent(done("msg_new", "still active"))
	e.svc.HandleReplySettled("msg_new", nil)
	waitFor(t, func() bool {
		pb := e.out.last()
		if pb == nil {
			return false
		}
		pb.mu.Lock()
		defer pb.mu.Unlock()
		return pb.drained && pb.closed
	})
}

func TestPlaybackFailureReportsVoiceError(t *testing.T) {
	e := newEnv(t)
	e.out.mu.Lock()
	e.out.openErr = errors.New("no output device")
	e.out.mu.Unlock()
	e.svc.HandleReplyEvent(started("msg_1"))
	e.svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_1", Delta: "hello world"})
	e.svc.HandleReplyEvent(done("msg_1", "hello world"))
	e.svc.HandleReplySettled("msg_1", nil)
	waitFor(t, func() bool {
		e.sink.mu.Lock()
		defer e.sink.mu.Unlock()
		for _, ev := range e.sink.states {
			if ev.Error == "speech synthesis failed" {
				return true
			}
		}
		return false
	})
	e.conv.mu.Lock()
	require.Contains(t, e.conv.cancelled, "msg_1")
	e.conv.mu.Unlock()
}

func TestUnavailableServiceSuppressesTextSpeech(t *testing.T) {
	conv := &fakeConversations{}
	prefs := &fakePrefs{lilyVoice: true}
	sink := &fakeSink{}
	svc, err := voiceapp.NewService(context.Background(), voiceapp.Dependencies{
		Conversations: conv,
		Profiles:      fakeProfiles{},
		Preferences:   prefs,
		Interruptions: fakeInterruption{},
	}, voiceapp.WithInitialVolume(0.5), voiceapp.WithEventSink(sink), voiceapp.WithLogger(slog.New(slog.DiscardHandler)))
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Stop(ctx)
	})

	svc.HandleReplyEvent(started("msg_unavailable", "u1"))
	svc.HandleReplyEvent(ports.DialogueEvent{Kind: ports.DialogueDelta, MessageID: "msg_unavailable", Delta: "hello world"})
	svc.HandleReplyEvent(done("msg_unavailable", "hello world"))
	svc.HandleReplySettled("msg_unavailable", nil)
	waitFor(t, func() bool {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return len(sink.states) > 0 && sink.states[len(sink.states)-1].State == domain.VoiceIdle
	})
	require.False(t, svc.GetVoiceStatus().Available)
	require.False(t, svc.GetVoiceStatus().MicEnabled)
}
