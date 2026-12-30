package bootstrap

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sqliteadapter "github.com/lynvael/Lily/adapters/persistence/sqlite"
	"github.com/lynvael/Lily/internal/audio"
	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	toolsexecutor "github.com/lynvael/Lily/internal/bootstrap/internal/toolsexecutor"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type speechFlowChatStream struct {
	chunks []convports.ChatChunk
	idx    int
}

func (s *speechFlowChatStream) Recv() (convports.ChatChunk, error) {
	if s.idx >= len(s.chunks) {
		return convports.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[s.idx]
	s.idx++
	return chunk, nil
}

func (s *speechFlowChatStream) Close() error { return nil }

type speechFlowChatModel struct {
	mu    sync.Mutex
	calls int
}

func (m *speechFlowChatModel) Stream(context.Context, convports.ChatRequest) (convports.ChatStream, error) {
	m.mu.Lock()
	call := m.calls
	m.calls++
	m.mu.Unlock()
	if call == 0 {
		return &speechFlowChatStream{chunks: []convports.ChatChunk{
			{TextDelta: "Let me check. "},
			{
				ToolCalls: []convports.ToolCallDelta{{
					Index:          0,
					ID:             "call_1",
					Name:           "custom",
					ArgumentsDelta: `{"title":"Moved topic"}`,
				}},
				FinishReason: convports.FinishToolCalls,
			},
		}}, nil
	}
	return &speechFlowChatStream{chunks: []convports.ChatChunk{
		{TextDelta: "Final answer."},
		{FinishReason: convports.FinishStop},
	}}, nil
}

func (m *speechFlowChatModel) Close() error { return nil }

type speechFlowChatFactory struct {
	model *speechFlowChatModel
}

func (f *speechFlowChatFactory) Build(context.Context, engines.ProfileID) (convports.ChatModel, error) {
	return f.model, nil
}

type speechFlowInput struct {
	info   voiceports.CaptureInfo
	stream *speechFlowCaptureStream
}

func newSpeechFlowInput(speechFrames, silenceFrames int) *speechFlowInput {
	info := voiceports.CaptureInfo{SampleRate: 16000, Channels: 1}
	frames := make([][]float32, 0, speechFrames+silenceFrames)
	for range speechFrames + silenceFrames {
		samples := make([]float32, audio.FrameSize)
		for i := range samples {
			samples[i] = 0.05
		}
		frames = append(frames, samples)
	}
	return &speechFlowInput{
		info: info,
		stream: &speechFlowCaptureStream{
			info:   info,
			frames: frames,
			closed: make(chan struct{}),
		},
	}
}

func (i *speechFlowInput) OpenCapture(context.Context, voiceports.CaptureRequest) (voiceports.CaptureStream, error) {
	return i.stream, nil
}

type speechFlowCaptureStream struct {
	mu     sync.Mutex
	info   voiceports.CaptureInfo
	frames [][]float32
	idx    int
	closed chan struct{}
	once   sync.Once
}

func (s *speechFlowCaptureStream) Info() voiceports.CaptureInfo { return s.info }

func (s *speechFlowCaptureStream) Read(ctx context.Context) (voiceports.AudioFrame, error) {
	for {
		s.mu.Lock()
		if s.idx < len(s.frames) {
			samples := s.frames[s.idx]
			s.idx++
			info := s.info
			s.mu.Unlock()
			return voiceports.AudioFrame{
				Samples:    samples,
				SampleRate: info.SampleRate,
				Channels:   info.Channels,
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return voiceports.AudioFrame{}, ctx.Err()
		case <-s.closed:
			return voiceports.AudioFrame{}, errors.New("capture closed")
		}
	}
}

func (s *speechFlowCaptureStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

type speechFlowVADFactory struct {
	mu           sync.Mutex
	speechFrames int
	processed    int
}

func (f *speechFlowVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &speechFlowVAD{factory: f}, nil
}

type speechFlowVAD struct {
	factory *speechFlowVADFactory
}

func (v *speechFlowVAD) FrameSize() int { return audio.FrameSize }

func (v *speechFlowVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	v.factory.mu.Lock()
	v.factory.processed++
	index := v.factory.processed
	speechFrames := v.factory.speechFrames
	v.factory.mu.Unlock()
	if len(frame) != audio.FrameSize {
		return 0, errors.New("unexpected frame size")
	}
	if index <= speechFrames {
		return 0.9, nil
	}
	return 0, nil
}

func (v *speechFlowVAD) Reset() error { return nil }
func (v *speechFlowVAD) Close() error { return nil }

type speechFlowSTTFactory struct{}

func (speechFlowSTTFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return speechFlowTranscriber{}, nil
}

type speechFlowTranscriber struct{}

func (speechFlowTranscriber) Transcribe(context.Context, voiceports.TranscribeRequest) (voiceports.Transcript, error) {
	return voiceports.Transcript{Text: "hello"}, nil
}

func (speechFlowTranscriber) Close() error { return nil }

type speechFlowTTSFactory struct {
	mu       sync.Mutex
	requests []string
	synthFn  func(ctx context.Context, req voiceports.SynthesizeRequest) (voiceports.AudioClip, error)
}

func (f *speechFlowTTSFactory) setSynthFn(
	fn func(ctx context.Context, req voiceports.SynthesizeRequest) (voiceports.AudioClip, error),
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.synthFn = fn
}

func (f *speechFlowTTSFactory) Build(context.Context, engines.ProfileID) (voiceports.Synthesizer, error) {
	return &speechFlowSynthesizer{factory: f}, nil
}

func (f *speechFlowTTSFactory) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

type speechFlowSynthesizer struct {
	factory *speechFlowTTSFactory
}

func (s *speechFlowSynthesizer) Synthesize(
	ctx context.Context,
	req voiceports.SynthesizeRequest,
) (voiceports.AudioClip, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.AudioClip{}, err
	}
	s.factory.mu.Lock()
	s.factory.requests = append(s.factory.requests, req.Text)
	fn := s.factory.synthFn
	s.factory.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return voiceports.AudioClip{
		Samples:    []float32{0.1, -0.1},
		SampleRate: 24000,
		Channels:   1,
	}, nil
}

func (s *speechFlowSynthesizer) Close() error { return nil }

type speechFlowAudioOutput struct{}

func (speechFlowAudioOutput) OpenPlayback(
	_ context.Context,
	req voiceports.PlaybackRequest,
) (voiceports.PlaybackStream, error) {
	return &speechFlowPlaybackStream{info: voiceports.PlaybackInfo{
		SampleRate: req.SampleRate,
		Channels:   req.Channels,
	}}, nil
}

type speechFlowPlaybackStream struct {
	info voiceports.PlaybackInfo
}

func (s *speechFlowPlaybackStream) Info() voiceports.PlaybackInfo { return s.info }
func (s *speechFlowPlaybackStream) Write(context.Context, []float32) error {
	return nil
}
func (s *speechFlowPlaybackStream) SetVolume(float64) error { return nil }
func (s *speechFlowPlaybackStream) Drain(context.Context) error {
	return nil
}
func (s *speechFlowPlaybackStream) Close() error { return nil }

type speechFlowPreferences struct {
	phraseLimit int
}

func (p *speechFlowPreferences) CapturePreferences(context.Context) (voiceports.CapturePreferences, error) {
	return voiceports.CapturePreferences{
		FragmentSilenceMs: 100,
		SendSilenceMs:     100,
		BargeIn:           false,
		MicSensitivityDb:  voiceports.DefaultMicSensitivityDb,
	}, nil
}
func (p *speechFlowPreferences) MicrophoneEnabled(context.Context) (bool, error) {
	return true, nil
}
func (p *speechFlowPreferences) LilyVoiceEnabled(context.Context) (bool, error) {
	return true, nil
}
func (p *speechFlowPreferences) PlaybackVolume(context.Context) (float64, error) { return 1, nil }
func (p *speechFlowPreferences) TTSVoice(context.Context) (string, error)        { return "", nil }
func (p *speechFlowPreferences) TTSPhraseLimitRunes(context.Context) (int, error) {
	if p.phraseLimit == 0 {
		return 120, nil
	}
	return p.phraseLimit, nil
}
func (p *speechFlowPreferences) NoiseSuppression(context.Context) (voiceports.NoiseSuppression, error) {
	return voiceports.NoiseSuppression{Enabled: true, Db: 15}, nil
}
func (p *speechFlowPreferences) AudioInputDevice(context.Context) (string, error)  { return "", nil }
func (p *speechFlowPreferences) AudioOutputDevice(context.Context) (string, error) { return "", nil }

type speechFlowProfiles struct{}

func (speechFlowProfiles) ActiveSTTProfile(context.Context) (engines.ProfileID, error) {
	return "stt-1", nil
}
func (speechFlowProfiles) ActiveTTSProfile(context.Context) (engines.ProfileID, error) {
	return "tts-1", nil
}

type speechFlowEmitter struct {
	mu     sync.Mutex
	events []speechFlowEvent
}

type speechFlowEvent struct {
	name string
	data any
}

func (e *speechFlowEmitter) Emit(name string, data any) {
	e.mu.Lock()
	e.events = append(e.events, speechFlowEvent{name: name, data: data})
	e.mu.Unlock()
}

func (e *speechFlowEmitter) snapshot() []speechFlowEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]speechFlowEvent(nil), e.events...)
}

func (e *speechFlowEmitter) has(name string, pred func(any) bool) bool {
	for _, ev := range e.snapshot() {
		if ev.name == name && pred(ev.data) {
			return true
		}
	}
	return false
}

func TestVoiceSpeechPolicyEndToEndConversationBridgeWails(t *testing.T) {
	ctx := context.Background()
	db := openTempDialogueDB(t)
	store := sqliteadapter.NewDialogueRepository(db)
	model := &speechFlowChatModel{}
	var steps atomic.Int64
	clock := func() time.Time {
		return time.Unix(0, 0).Add(time.Duration(steps.Add(int64(time.Millisecond))))
	}
	convSvc := conversationapp.NewService(
		store,
		&speechFlowChatFactory{model: model},
		dialogueProfiles{},
		toolsexecutor.NewExecutor(nil),
		conversationapp.WithClock(clock),
	)
	t.Cleanup(func() {
		require.NoError(t, convSvc.Shutdown(context.Background()))
	})
	settingsSvc := newTestSettingsService(t, &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())})
	lilySvc := newLilyTestService(t, convSvc, settingsSvc, newTestDecisionFactory())

	emitter := &speechFlowEmitter{}
	replySink := ui.NewReplyEventSink(emitter, nil)
	coordinator := newTurnCoordinator(convSvc, lilySvc, replySink, discardLogger())
	dialogue := dialogueadapter.New(coordinator)
	input := newSpeechFlowInput(10, 6)
	vad := &speechFlowVADFactory{speechFrames: 10}
	tts := &speechFlowTTSFactory{}
	voiceSvc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: dialogue,
		Profiles:      speechFlowProfiles{},
		Preferences:   &speechFlowPreferences{},
		Interruptions: &unconfiguredInterruption{},
		Transcribers:  speechFlowSTTFactory{},
		Synthesizers:  tts,
		VAD:           vad,
		AudioInput:    input,
		AudioOutput:   speechFlowAudioOutput{},
	}, voiceapp.WithEventSink(ui.NewVoiceEventSink(emitter)), voiceapp.WithLogger(discardLogger()), voiceapp.WithCaptureBufferCapacity(64))
	require.NoError(t, err)
	coordinator.setVoice(voiceSvc)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, voiceSvc.Stop(stopCtx))
	})

	require.NoError(t, voiceSvc.EnableMic(ctx))

	require.Eventually(t, func() bool {
		return emitter.has(ui.EventReplyDone, func(data any) bool {
			payload, ok := data.(ui.ReplyDonePayload)
			return ok && payload.Text == "Let me check. Final answer."
		})
	}, 5*time.Second, 5*time.Millisecond, "Wails reply.done event")

	require.Eventually(t, func() bool {
		status := voiceSvc.GetVoiceStatus()
		return status.State == domain.VoiceListening &&
			status.PlaybackMessageID == ""
	}, 5*time.Second, 5*time.Millisecond, "voice returns to listening")

	require.Equal(t, []string{"Let me check.", "Final answer."}, tts.texts())
	require.Equal(t, []string{"Let me check. ", "Final answer."}, speechFlowReplyDeltas(emitter))
	require.False(t, emitter.has(ui.EventReplyFailed, func(any) bool { return true }))
	require.False(t, emitter.has(ui.EventReplyCancelled, func(any) bool { return true }))
	for _, name := range []string{ui.EventReplyStarted, ui.EventReplyDelta, ui.EventReplyTool, ui.EventReplyActivity, ui.EventReplyDone} {
		require.True(t, emitter.has(name, func(any) bool { return true }), "missing Wails event %s", name)
	}

	page, err := convSvc.GetHistory(ctx, convports.HistoryPageQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	assistant := page.Messages[1].Message
	require.Equal(t, convdomain.MessageCompleted, assistant.Status())
	require.Equal(t, "Let me check. Final answer.", assistant.Text())
	require.Equal(t, "Final answer.", assistant.FinalText())
	require.Equal(t, "Let me check. ", assistant.CommentaryText())
	require.Equal(t, convdomain.RoleUser, page.Messages[0].Message.Role())
	require.Equal(t, "hello", page.Messages[0].Message.Text())
}

func speechFlowReplyDeltas(emitter *speechFlowEmitter) []string {
	var out []string
	for _, ev := range emitter.snapshot() {
		if ev.name != ui.EventReplyDelta {
			continue
		}
		if payload, ok := ev.data.(ui.ReplyDeltaPayload); ok {
			out = append(out, payload.Delta)
		}
	}
	return out
}

var (
	_ convports.ChatModel           = (*speechFlowChatModel)(nil)
	_ voiceports.AudioInput         = (*speechFlowInput)(nil)
	_ voiceports.AudioOutput        = speechFlowAudioOutput{}
	_ voiceports.SynthesizerFactory = (*speechFlowTTSFactory)(nil)
)
