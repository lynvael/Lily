package bootstrap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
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

func openTempDialogueDB(t *testing.T) *sqliteadapter.DB {
	t.Helper()
	ctx := context.Background()
	db, err := sqliteadapter.Open(ctx, filepath.Join(t.TempDir(), "lily-dialogue.db"))
	require.NoError(t, err)
	require.NoError(t, db.Migrate(ctx))
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	return db
}

type sqliteTestModel struct {
	mu     sync.Mutex
	calls  int
	script []func(ctx context.Context) (convports.ChatStream, error)
}

func (m *sqliteTestModel) Stream(ctx context.Context, _ convports.ChatRequest) (convports.ChatStream, error) {
	m.mu.Lock()
	call := m.calls
	m.calls++
	script := append([]func(context.Context) (convports.ChatStream, error)(nil), m.script...)
	m.mu.Unlock()
	if call < len(script) {
		return script[call](ctx)
	}
	return &sqliteTestStream{chunks: []convports.ChatChunk{{TextDelta: "ok", FinishReason: convports.FinishStop}}}, nil
}
func (m *sqliteTestModel) Close() error { return nil }

type sqliteTestStream struct {
	chunks []convports.ChatChunk
	idx    int
}

func (s *sqliteTestStream) Recv() (convports.ChatChunk, error) {
	if s.idx < len(s.chunks) {
		c := s.chunks[s.idx]
		s.idx++
		return c, nil
	}
	return convports.ChatChunk{}, io.EOF
}
func (s *sqliteTestStream) Close() error { return nil }

type sqliteCancelStream struct {
	ctx    context.Context
	chunks []convports.ChatChunk
	idx    int
	block  chan struct{}
}

func (s *sqliteCancelStream) Recv() (convports.ChatChunk, error) {
	if s.idx < len(s.chunks) {
		c := s.chunks[s.idx]
		s.idx++
		return c, nil
	}
	select {
	case <-s.ctx.Done():
		return convports.ChatChunk{}, s.ctx.Err()
	case <-s.block:
		return convports.ChatChunk{}, io.EOF
	}
}
func (s *sqliteCancelStream) Close() error { return nil }

type sqliteTestFactory struct {
	model convports.ChatModel
}

func (f sqliteTestFactory) Build(context.Context, engines.ProfileID) (convports.ChatModel, error) {
	return f.model, nil
}

type sqliteBlockingOutput struct {
	mu      sync.Mutex
	streams []*sqliteBlockingPlayback
	closed  []bool
}

func (o *sqliteBlockingOutput) OpenPlayback(context.Context, voiceports.PlaybackRequest) (voiceports.PlaybackStream, error) {
	p := &sqliteBlockingPlayback{
		drainRelease: make(chan struct{}),
		closed:       make(chan struct{}),
	}
	o.mu.Lock()
	o.streams = append(o.streams, p)
	o.closed = append(o.closed, false)
	o.mu.Unlock()
	return p, nil
}
func (o *sqliteBlockingOutput) snapshot() ([]*sqliteBlockingPlayback, []bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]*sqliteBlockingPlayback(nil), o.streams...),
		append([]bool(nil), o.closed...)
}

type sqliteBlockingPlayback struct {
	drainRelease chan struct{}
	closed       chan struct{}
	closeOnce    sync.Once
	closedFlag   atomic.Bool
	writes       atomic.Int64
}

func (p *sqliteBlockingPlayback) Info() voiceports.PlaybackInfo {
	return voiceports.PlaybackInfo{SampleRate: 48000, Channels: 2}
}
func (p *sqliteBlockingPlayback) Write(_ context.Context, samples []float32) error {
	if p.closedFlag.Load() {
		return errors.New("closed")
	}
	p.writes.Add(int64(len(samples)))
	return nil
}
func (p *sqliteBlockingPlayback) SetVolume(float64) error { return nil }
func (p *sqliteBlockingPlayback) Drain(ctx context.Context) error {
	select {
	case <-p.drainRelease:
		return nil
	case <-p.closed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *sqliteBlockingPlayback) Close() error {
	p.closeOnce.Do(func() {
		p.closedFlag.Store(true)
		close(p.closed)
	})
	return nil
}

type sqliteE2EPrefs struct {
	lilyVoice bool
}

func (p *sqliteE2EPrefs) CapturePreferences(context.Context) (voiceports.CapturePreferences, error) {
	return voiceports.CapturePreferences{
		BargeIn:          true,
		MicSensitivityDb: voiceports.DefaultMicSensitivityDb,
	}, nil
}
func (p *sqliteE2EPrefs) MicrophoneEnabled(context.Context) (bool, error) {
	return true, nil
}
func (p *sqliteE2EPrefs) LilyVoiceEnabled(context.Context) (bool, error) {
	return p.lilyVoice, nil
}
func (p *sqliteE2EPrefs) PlaybackVolume(context.Context) (float64, error) { return 1, nil }
func (p *sqliteE2EPrefs) TTSVoice(context.Context) (string, error)        { return "", nil }
func (p *sqliteE2EPrefs) TTSPhraseLimitRunes(context.Context) (int, error) {
	return 120, nil
}
func (p *sqliteE2EPrefs) NoiseSuppression(context.Context) (voiceports.NoiseSuppression, error) {
	return voiceports.NoiseSuppression{Enabled: true, Db: 15}, nil
}
func (p *sqliteE2EPrefs) AudioInputDevice(context.Context) (string, error)  { return "", nil }
func (p *sqliteE2EPrefs) AudioOutputDevice(context.Context) (string, error) { return "", nil }

type sqliteE2EProfiles struct{}

func (sqliteE2EProfiles) ActiveSTTProfile(context.Context) (engines.ProfileID, error) {
	return "stt-1", nil
}
func (sqliteE2EProfiles) ActiveTTSProfile(context.Context) (engines.ProfileID, error) {
	return "tts-1", nil
}
func (sqliteE2EProfiles) ActiveModelProfile(context.Context) (convdomain.ModelProfile, error) {
	return convdomain.ModelProfile{
		LLMProfile:   "llm-1",
		SystemPrompt: "You are Lily.",
		Params:       convdomain.DefaultGenerationParams(),
	}, nil
}
func (sqliteE2EProfiles) PreserveThinking(context.Context) (bool, error) { return true, nil }

type sqliteE2ESink struct {
	mu            sync.Mutex
	states        []voiceapp.VoiceStateEvent
	transcripts   []voiceapp.VoiceTranscriptEvent
	interruptions []voiceapp.VoiceInterruptionEvent
}

func (s *sqliteE2ESink) VoiceState(e voiceapp.VoiceStateEvent) {
	s.mu.Lock()
	s.states = append(s.states, e)
	s.mu.Unlock()
}
func (s *sqliteE2ESink) VoiceTranscript(e voiceapp.VoiceTranscriptEvent) {
	s.mu.Lock()
	s.transcripts = append(s.transcripts, e)
	s.mu.Unlock()
}
func (s *sqliteE2ESink) VoiceInterruption(e voiceapp.VoiceInterruptionEvent) {
	s.mu.Lock()
	s.interruptions = append(s.interruptions, e)
	s.mu.Unlock()
}
func (s *sqliteE2ESink) interruptionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.interruptions)
}

type sqliteE2EInput struct {
	mu     sync.Mutex
	info   voiceports.CaptureInfo
	stream *sqliteE2ECapture
	opened bool
}

func newSQLiteE2EInput() *sqliteE2EInput {
	info := voiceports.CaptureInfo{SampleRate: 16000, Channels: 1}
	return &sqliteE2EInput{info: info, stream: &sqliteE2ECapture{
		info: info, frames: make(chan voiceports.AudioFrame, 4096), closed: make(chan struct{}),
	}}
}

func (i *sqliteE2EInput) OpenCapture(context.Context, voiceports.CaptureRequest) (voiceports.CaptureStream, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.opened = true
	return i.stream, nil
}
func (i *sqliteE2EInput) current() *sqliteE2ECapture {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.stream
}

type sqliteE2ECapture struct {
	info      voiceports.CaptureInfo
	frames    chan voiceports.AudioFrame
	closed    chan struct{}
	closeOnce sync.Once
}

func (s *sqliteE2ECapture) Info() voiceports.CaptureInfo { return s.info }
func (s *sqliteE2ECapture) Read(ctx context.Context) (voiceports.AudioFrame, error) {
	select {
	case <-ctx.Done():
		return voiceports.AudioFrame{}, ctx.Err()
	case <-s.closed:
		return voiceports.AudioFrame{}, errors.New("capture closed")
	case frame := <-s.frames:
		return frame, nil
	}
}
func (s *sqliteE2ECapture) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}
func (s *sqliteE2ECapture) push(ctx context.Context, frame voiceports.AudioFrame) bool {
	select {
	case s.frames <- frame:
		return true
	case <-s.closed:
		return false
	case <-ctx.Done():
		return false
	}
}

type sqliteE2EVADFactory struct {
	rms float64
}

func newSQLiteE2EVADFactory(rms float64) *sqliteE2EVADFactory {
	return &sqliteE2EVADFactory{rms: rms}
}
func (f *sqliteE2EVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &sqliteE2EVAD{rms: f.rms}, nil
}

type sqliteE2EVAD struct {
	rms float64
}

func (v *sqliteE2EVAD) FrameSize() int { return audio.FrameSize }
func (v *sqliteE2EVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(frame) == 0 {
		return 0, nil
	}
	var sum float64
	for _, s := range frame {
		sum += float64(s) * float64(s)
	}
	if sum/float64(len(frame)) >= v.rms*v.rms {
		return 1, nil
	}
	return 0, nil
}
func (v *sqliteE2EVAD) Reset() error { return nil }
func (v *sqliteE2EVAD) Close() error { return nil }

type sqliteE2ESTTFactory struct {
	mu    sync.Mutex
	texts []string
	index int
}

func newSQLiteE2ESTTFactory(texts ...string) *sqliteE2ESTTFactory {
	return &sqliteE2ESTTFactory{texts: append([]string(nil), texts...)}
}
func (f *sqliteE2ESTTFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return &sqliteE2ETranscriber{factory: f}, nil
}

type sqliteE2ETranscriber struct{ factory *sqliteE2ESTTFactory }

func (t *sqliteE2ETranscriber) Transcribe(context.Context, voiceports.TranscribeRequest) (voiceports.Transcript, error) {
	t.factory.mu.Lock()
	defer t.factory.mu.Unlock()
	if t.factory.index >= len(t.factory.texts) {
		return voiceports.Transcript{}, errors.New("unexpected stt call")
	}
	text := t.factory.texts[t.factory.index]
	t.factory.index++
	return voiceports.Transcript{Text: text}, nil
}
func (t *sqliteE2ETranscriber) Close() error { return nil }

type sqliteE2ETTSFactory struct {
	mu       sync.Mutex
	requests []string
}

func (f *sqliteE2ETTSFactory) Build(context.Context, engines.ProfileID) (voiceports.Synthesizer, error) {
	return &sqliteE2ESynthesizer{factory: f}, nil
}
func (f *sqliteE2ETTSFactory) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

type sqliteE2ESynthesizer struct{ factory *sqliteE2ETTSFactory }

func (s *sqliteE2ESynthesizer) Synthesize(ctx context.Context, req voiceports.SynthesizeRequest) (voiceports.AudioClip, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.AudioClip{}, err
	}
	s.factory.mu.Lock()
	s.factory.requests = append(s.factory.requests, req.Text)
	s.factory.mu.Unlock()
	return voiceports.AudioClip{Samples: []float32{0.1, 0.2}, SampleRate: 24000, Channels: 1}, nil
}
func (s *sqliteE2ESynthesizer) Close() error { return nil }

type sqliteE2EEnv struct {
	db      *sqliteadapter.DB
	convSvc *conversationapp.Service
	coord   *turnCoordinator
	emitter *speechFlowEmitter
	voice   *voiceapp.Service
	output  *sqliteBlockingOutput
	tts     *sqliteE2ETTSFactory
	input   *sqliteE2EInput
	sink    *sqliteE2ESink
}

func newSQLiteE2EEnv(t *testing.T, model convports.ChatModel, sttTexts ...string) *sqliteE2EEnv {
	t.Helper()
	ctx := context.Background()
	db := openTempDialogueDB(t)
	repo := sqliteadapter.NewDialogueRepository(db)
	convSvc := conversationapp.NewService(
		repo,
		sqliteTestFactory{model: model},
		sqliteE2EProfiles{},
		toolsexecutor.NewExecutor(nil),
		conversationapp.WithLogger(discardLogger()),
	)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, convSvc.Shutdown(stopCtx))
	})
	settingsSvc := newTestSettingsService(t, &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())})
	require.NoError(t, settingsSvc.Load(ctx))
	lilySvc := newLilyTestService(t, convSvc, settingsSvc, newTestDecisionFactory())
	emitter := &speechFlowEmitter{}
	coordinator := newTurnCoordinator(convSvc, lilySvc, ui.NewReplyEventSink(emitter, nil), discardLogger())
	dialogue := dialogueadapter.New(coordinator)
	output := &sqliteBlockingOutput{}
	tts := &sqliteE2ETTSFactory{}
	input := newSQLiteE2EInput()
	sink := &sqliteE2ESink{}
	voiceSvc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: dialogue,
		Profiles:      sqliteE2EProfiles{},
		Preferences:   &sqliteE2EPrefs{lilyVoice: true},
		Interruptions: unconfiguredInterruption{},
		Transcribers:  newSQLiteE2ESTTFactory(sttTexts...),
		Synthesizers:  tts,
		VAD:           newSQLiteE2EVADFactory(0.01),
		AudioInput:    input,
		AudioOutput:   output,
	}, voiceapp.WithLogger(discardLogger()), voiceapp.WithEventSink(sink), voiceapp.WithSentenceSplitterConfig(voiceapp.SentenceSplitterConfig{SoftLimitRunes: 5}), voiceapp.WithCaptureBufferCapacity(64))
	require.NoError(t, err)
	coordinator.setVoice(voiceSvc)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, voiceSvc.Stop(stopCtx))
	})
	return &sqliteE2EEnv{db: db, convSvc: convSvc, coord: coordinator, emitter: emitter, voice: voiceSvc, output: output, tts: tts, input: input, sink: sink}
}

func waitSQLiteFor(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	require.Eventually(t, cond, 5*time.Second, 5*time.Millisecond, desc)
}

func sqliteHistoryMessages(t *testing.T, env *sqliteE2EEnv) []convdomain.Message {
	t.Helper()
	page, err := env.convSvc.GetHistory(context.Background(), convports.HistoryPageQuery{Limit: convports.MaxHistoryLimit})
	require.NoError(t, err)
	// read older pages to get all messages
	all := []convdomain.Message{}
	msgs := page.Messages
	for {
		chunk := make([]convdomain.Message, 0, len(msgs))
		for _, m := range msgs {
			chunk = append(chunk, m.Message)
		}
		all = append(chunk, all...)
		if page.OlderCursor == "" {
			return all
		}
		page, err = env.convSvc.GetHistory(context.Background(), convports.HistoryPageQuery{
			Cursor: page.OlderCursor, Direction: convports.PageOlder, Limit: convports.MaxHistoryLimit,
		})
		require.NoError(t, err)
		msgs = page.Messages
	}
}

func countEvents(emitter *speechFlowEmitter, name string) int {
	n := 0
	for _, ev := range emitter.snapshot() {
		if ev.name == name {
			n++
		}
	}
	return n
}

func TestSQLiteTextTurnResidualSpeechAndRejection(t *testing.T) {
	ctx := context.Background()
	block := make(chan struct{})
	model := &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(ctx context.Context) (convports.ChatStream, error) {
			return &sqliteCancelStream{ctx: ctx, block: block, chunks: []convports.ChatChunk{{TextDelta: "First answer."}}}, nil
		},
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{{TextDelta: "Second answer.", FinishReason: convports.FinishStop}}}, nil
		},
	}}
	env := newSQLiteE2EEnv(t, model)

	replyID1, err := env.coord.SendText(ctx, "first")
	require.NoError(t, err)
	// First phrase starts playback while generation is still active.
	waitSQLiteFor(t, "first playback opened", func() bool {
		streams, _ := env.output.snapshot()
		return len(streams) == 1
	})
	streams, _ := env.output.snapshot()
	firstPlayback := streams[0]

	// Rejected send while active must not interrupt active playback.
	_, err = env.coord.SendText(ctx, "rejected")
	require.ErrorIs(t, err, convdomain.ErrGenerationInProgress)
	streams, _ = env.output.snapshot()
	require.False(t, streams[0].closedFlag.Load())

	close(block)
	waitSQLiteFor(t, "first reply done", func() bool {
		return countEvents(env.emitter, ui.EventReplyDone) == 1
	})
	// First playback remains blocked in Drain (residual speech). An accepted
	// new text turn retires it before the new reply speaks.
	require.False(t, firstPlayback.closedFlag.Load())
	var replyID2 convdomain.MessageID
	require.Eventually(t, func() bool {
		id, sendErr := env.coord.SendText(ctx, "second")
		if sendErr != nil {
			return false
		}
		replyID2 = id
		return true
	}, 2*time.Second, 5*time.Millisecond, "second send accepted after terminal")
	require.NotEqual(t, replyID1, replyID2)
	waitSQLiteFor(t, "residual playback interrupted", func() bool {
		return firstPlayback.closedFlag.Load()
	})
	waitSQLiteFor(t, "second reply done", func() bool {
		return countEvents(env.emitter, ui.EventReplyDone) == 2
	})
	waitSQLiteFor(t, "second playback opened", func() bool {
		streams, _ := env.output.snapshot()
		return len(streams) >= 2
	})
	msg := sqliteHistoryMessages(t, env)
	require.Len(t, msg, 4)
	require.Equal(t, "first", msg[0].Text())
	require.Equal(t, "First answer.", msg[1].Text())
	require.Equal(t, "second", msg[2].Text())
	require.Equal(t, "Second answer.", msg[3].Text())
	require.NotEmpty(t, env.tts.texts())
}

func TestSQLiteSTTTurnAndBargeInThroughCoordinator(t *testing.T) {
	ctx := context.Background()
	block := make(chan struct{})
	model := &sqliteTestModel{script: []func(context.Context) (convports.ChatStream, error){
		func(ctx context.Context) (convports.ChatStream, error) {
			return &sqliteCancelStream{ctx: ctx, block: block, chunks: []convports.ChatChunk{{TextDelta: "Long answer."}}}, nil
		},
		func(context.Context) (convports.ChatStream, error) {
			return &sqliteTestStream{chunks: []convports.ChatChunk{{TextDelta: "Done.", FinishReason: convports.FinishStop}}}, nil
		},
	}}
	env := newSQLiteE2EEnv(t, model, "hello", "stop")
	require.NoError(t, env.voice.EnableMic(ctx))
	waitSQLiteFor(t, "voice listening", func() bool {
		return env.voice.GetVoiceStatus().State == domain.VoiceListening
	})
	capture := env.input.current()
	require.NotNil(t, capture)
	pushSpeech := func() {
		for i := 0; i < 10; i++ {
			samples := make([]float32, audio.FrameSize)
			for j := range samples {
				samples[j] = 0.3
			}
			require.True(t, capture.push(ctx, voiceports.AudioFrame{Samples: samples, SampleRate: 16000, Channels: 1}))
		}
		for i := 0; i < 8; i++ {
			require.True(t, capture.push(ctx, voiceports.AudioFrame{Samples: make([]float32, audio.FrameSize), SampleRate: 16000, Channels: 1}))
		}
	}
	pushSpeech()
	waitSQLiteFor(t, "first STT playback", func() bool {
		streams, _ := env.output.snapshot()
		return len(streams) >= 1 && countEvents(env.emitter, ui.EventReplyStarted) >= 1
	})
	streams, _ := env.output.snapshot()
	require.NotEmpty(t, streams)
	// Barge in with second phrase; unconfigured arbiter yields and sends batch.
	pushSpeech()
	waitSQLiteFor(t, "barge-in interruption", func() bool {
		return env.sink.interruptionCount() >= 1
	})
	waitSQLiteFor(t, "second reply done", func() bool {
		streams, _ := env.output.snapshot()
		return len(streams) >= 2 && countEvents(env.emitter, ui.EventReplyDone) >= 1
	})
	waitSQLiteFor(t, "two turns persisted", func() bool {
		msgs := sqliteHistoryMessages(t, env)
		return len(msgs) >= 4
	})
	msgs := sqliteHistoryMessages(t, env)
	require.Len(t, msgs, 4)
	require.Equal(t, convdomain.RoleUser, msgs[0].Role())
	require.Equal(t, "hello", msgs[0].Text())
	require.Equal(t, convdomain.RoleAssistant, msgs[1].Role())
	require.Equal(t, convdomain.MessageCancelled, msgs[1].Status())
	require.Equal(t, convdomain.RoleUser, msgs[2].Role())
	require.Equal(t, "stop", msgs[2].Text())
	require.Equal(t, convdomain.RoleAssistant, msgs[3].Role())
	require.Equal(t, convdomain.MessageCompleted, msgs[3].Status())
	require.Equal(t, "Done.", msgs[3].Text())
	streams, _ = env.output.snapshot()
	require.True(t, streams[0].closedFlag.Load(), "interrupted playback stream closed")
}

var _ = sync.Mutex{}
var _ = slog.New
var _ = convdomain.RoleUser
var _ = time.Now
