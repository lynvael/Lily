package bootstrap

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	audioprefs "github.com/lynvael/Lily/internal/bootstrap/internal/audioprefs"
	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	"github.com/lynvael/Lily/internal/voice/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type sensitivityInput struct {
	mu     sync.Mutex
	info   voiceports.CaptureInfo
	stream *sensitivityStream
	opens  int
}

func newSensitivityInput() *sensitivityInput {
	info := voiceports.CaptureInfo{SampleRate: 16000, Channels: 1}
	return &sensitivityInput{
		info: info,
		stream: &sensitivityStream{
			info:   info,
			frames: make(chan voiceports.AudioFrame, 32),
			closed: make(chan struct{}),
		},
	}
}

func (i *sensitivityInput) OpenCapture(context.Context, voiceports.CaptureRequest) (voiceports.CaptureStream, error) {
	i.mu.Lock()
	i.opens++
	i.mu.Unlock()
	return i.stream, nil
}

func (i *sensitivityInput) openCount() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.opens
}

type sensitivityStream struct {
	info   voiceports.CaptureInfo
	frames chan voiceports.AudioFrame
	closed chan struct{}
	once   sync.Once
}

func (s *sensitivityStream) Info() voiceports.CaptureInfo { return s.info }

func (s *sensitivityStream) Read(ctx context.Context) (voiceports.AudioFrame, error) {
	select {
	case frame := <-s.frames:
		return frame, nil
	case <-ctx.Done():
		return voiceports.AudioFrame{}, ctx.Err()
	case <-s.closed:
		return voiceports.AudioFrame{}, errors.New("capture closed")
	}
}

func (s *sensitivityStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (s *sensitivityStream) push(frame voiceports.AudioFrame) bool {
	select {
	case s.frames <- frame:
		return true
	case <-s.closed:
		return false
	}
}

type sensitivityVADFactory struct {
	mu        sync.Mutex
	probs     []float64
	processed int
}

func (f *sensitivityVADFactory) pushProb(prob float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probs = append(f.probs, prob)
}

func (f *sensitivityVADFactory) processedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.processed
}

func (f *sensitivityVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return &sensitivityVAD{factory: f}, nil
}

type sensitivityVAD struct {
	factory *sensitivityVADFactory
}

func (v *sensitivityVAD) FrameSize() int { return audio.FrameSize }

func (v *sensitivityVAD) ProcessFrame(ctx context.Context, frame []float32) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if len(frame) != audio.FrameSize {
		return 0, errors.New("unexpected frame size")
	}
	v.factory.mu.Lock()
	defer v.factory.mu.Unlock()
	v.factory.processed++
	if len(v.factory.probs) == 0 {
		return 0, nil
	}
	prob := v.factory.probs[0]
	v.factory.probs = v.factory.probs[1:]
	return prob, nil
}

func (v *sensitivityVAD) Reset() error { return nil }
func (v *sensitivityVAD) Close() error { return nil }

type sensitivitySTTFactory struct {
	mu       sync.Mutex
	requests []voiceports.TranscribeRequest
}

func (f *sensitivitySTTFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return &sensitivityTranscriber{factory: f}, nil
}

func (f *sensitivitySTTFactory) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *sensitivitySTTFactory) snapshot() []voiceports.TranscribeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]voiceports.TranscribeRequest(nil), f.requests...)
}

type sensitivityTranscriber struct {
	factory *sensitivitySTTFactory
}

func (t *sensitivityTranscriber) Transcribe(
	ctx context.Context,
	req voiceports.TranscribeRequest,
) (voiceports.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.Transcript{}, err
	}
	t.factory.mu.Lock()
	t.factory.requests = append(t.factory.requests, req)
	t.factory.mu.Unlock()
	return voiceports.Transcript{Text: "hello"}, nil
}

func (t *sensitivityTranscriber) Close() error { return nil }

type sensitivityDialogue struct{}

func (sensitivityDialogue) SendMessages(context.Context, []string, string) (string, error) {
	return "reply-1", nil
}

func (sensitivityDialogue) AppendUserMessages(context.Context, []string) ([]string, error) {
	return []string{"msg-1"}, nil
}

func (sensitivityDialogue) CancelReply(context.Context, string) error { return nil }

type sensitivitySink struct{}

func (sensitivitySink) VoiceState(voiceapp.VoiceStateEvent)           {}
func (sensitivitySink) VoiceTranscript(voiceapp.VoiceTranscriptEvent) {}
func (sensitivitySink) VoiceInterruption(voiceapp.VoiceInterruptionEvent) {
}

func TestVoiceSensitivitySettingsToCaptureToSTT(t *testing.T) {
	ctx := context.Background()
	store := &fakeSettingsStore{settings: settingsdomain.NewSettings(time.Now())}
	settingsSvc := newTestSettingsService(t, store)
	require.NoError(t, settingsSvc.Load(ctx))
	require.NoError(t, settingsSvc.SelectSTTProfile(ctx, "stt-1"))

	profiles := audioprefs.New(settingsSvc)
	input := newSensitivityInput()
	vad := &sensitivityVADFactory{}
	stt := &sensitivitySTTFactory{}
	svc, err := voiceapp.NewService(ctx, voiceapp.Dependencies{
		Conversations: sensitivityDialogue{},
		Profiles:      profiles,
		Preferences:   profiles,
		Interruptions: unconfiguredInterruption{},
		Transcribers:  stt,
		Synthesizers:  &speechFlowTTSFactory{},
		VAD:           vad,
		AudioInput:    input,
		AudioOutput:   speechFlowAudioOutput{},
	}, voiceapp.WithLogger(discardLogger()), voiceapp.WithEventSink(sensitivitySink{}))
	require.NoError(t, err)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, svc.Stop(stopCtx))
	})

	require.NoError(t, svc.EnableMic(ctx))
	require.Eventually(t, func() bool {
		return svc.GetVoiceStatus().State == domain.VoiceListening
	}, 3*time.Second, time.Millisecond)

	feed := func(prob float64, amp float32) {
		t.Helper()
		vad.pushProb(prob)
		before := vad.processedCount()
		samples := make([]float32, audio.FrameSize)
		for i := range samples {
			samples[i] = amp
		}
		require.True(t, input.stream.push(voiceports.AudioFrame{
			Samples:    samples,
			SampleRate: input.info.SampleRate,
			Channels:   input.info.Channels,
		}))
		require.Eventually(t, func() bool {
			return vad.processedCount() >= before+1
		}, 3*time.Second, time.Millisecond, "vad processed frame")
	}

	// -60 dBFS is below the default -50 dBFS threshold, so speech does not start.
	feed(0.9, 0.001)
	time.Sleep(20 * time.Millisecond)
	require.Equal(t, domain.VoiceListening, svc.GetVoiceStatus().State)
	require.Zero(t, stt.count())

	// A committed settings change applies live to the next start decision.
	require.NoError(t, settingsSvc.UpdateMicSensitivityDb(ctx, -60))
	feed(0.9, 0.001)
	require.Eventually(t, func() bool {
		return svc.GetVoiceStatus().State == domain.VoiceCapturing
	}, 3*time.Second, time.Millisecond, "speech start at lowered threshold")

	for range 7 {
		feed(0.9, 0.001)
	}
	for range 7 {
		feed(0, 0)
	}
	require.Eventually(t, func() bool {
		return stt.count() == 1
	}, 3*time.Second, time.Millisecond, "fake STT request after sensitivity start")
	requests := stt.snapshot()
	require.Len(t, requests, 1)
	require.Greater(t, requests[0].Audio.Duration(), time.Duration(0))
	require.Equal(t, 1, input.openCount(), "capture must not restart on a live sensitivity change")
}
