//go:build cgo

package bootstrap

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	dialogueadapter "github.com/lynvael/Lily/internal/bootstrap/internal/dialogue"
	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/ui"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func voiceFallbackSettings(t *testing.T, lilyVoice bool) *settingsapp.Service {
	t.Helper()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	stored, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile:   "openai-main",
			SystemPrompt: "You are Lily.",
			Params:       convdomain.DefaultGenerationParams(),
		},
		STTProfile:          "stt-1",
		TTSProfile:          "tts-1",
		PlaybackVolume:      0.4,
		TTSVoice:            "custom-voice",
		BargeIn:             true,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    lilyVoice,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		AudioInputDevice:    "in-mic",
		AudioOutputDevice:   "out-dev",
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	svc := newTestSettingsService(t, &fakeSettingsStore{settings: stored})
	require.NoError(t, svc.Load(context.Background()))
	return svc
}

type fallbackTranscriberFactory struct{}

func (fallbackTranscriberFactory) Build(context.Context, engines.ProfileID) (voiceports.Transcriber, error) {
	return fallbackTranscriber{}, nil
}

type fallbackTranscriber struct{}

func (fallbackTranscriber) Transcribe(context.Context, voiceports.TranscribeRequest) (voiceports.Transcript, error) {
	return voiceports.Transcript{}, errors.New("unused transcriber")
}
func (fallbackTranscriber) Close() error { return nil }

type fallbackSynthFactory struct {
	mu       sync.Mutex
	profiles []engines.ProfileID
	requests []voiceports.SynthesizeRequest
}

func (f *fallbackSynthFactory) Build(
	_ context.Context,
	profileID engines.ProfileID,
) (voiceports.Synthesizer, error) {
	f.mu.Lock()
	f.profiles = append(f.profiles, profileID)
	f.mu.Unlock()
	return &fallbackSynthesizer{factory: f}, nil
}

func (f *fallbackSynthFactory) snapshot() ([]engines.ProfileID, []voiceports.SynthesizeRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]engines.ProfileID(nil), f.profiles...),
		append([]voiceports.SynthesizeRequest(nil), f.requests...)
}

func (f *fallbackSynthFactory) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

type fallbackSynthesizer struct{ factory *fallbackSynthFactory }

func (s *fallbackSynthesizer) Synthesize(
	ctx context.Context,
	req voiceports.SynthesizeRequest,
) (voiceports.AudioClip, error) {
	if err := ctx.Err(); err != nil {
		return voiceports.AudioClip{}, err
	}
	s.factory.mu.Lock()
	s.factory.requests = append(s.factory.requests, req)
	s.factory.mu.Unlock()
	return voiceports.AudioClip{
		Samples:    make([]float32, 480),
		SampleRate: 24000,
		Channels:   1,
	}, nil
}
func (s *fallbackSynthesizer) Close() error { return nil }

type fallbackAudioInput struct{ opens atomic.Int64 }

func (i *fallbackAudioInput) OpenCapture(
	context.Context,
	voiceports.CaptureRequest,
) (voiceports.CaptureStream, error) {
	i.opens.Add(1)
	return nil, errors.New("capture must stay unavailable")
}

type fallbackAudioDevices struct{}

func (fallbackAudioDevices) ListAudioDevices(context.Context) (voiceports.AudioDevices, error) {
	return voiceports.AudioDevices{}, nil
}

type fallbackAudioOutput struct {
	mu         sync.Mutex
	requests   []voiceports.PlaybackRequest
	streams    []*fallbackPlaybackStream
	blockDrain bool
}

func (o *fallbackAudioOutput) OpenPlayback(
	_ context.Context,
	req voiceports.PlaybackRequest,
) (voiceports.PlaybackStream, error) {
	stream := &fallbackPlaybackStream{
		info:       voiceports.PlaybackInfo{SampleRate: req.SampleRate, Channels: req.Channels},
		blockDrain: o.blockDrain,
		closed:     make(chan struct{}),
	}
	o.mu.Lock()
	o.requests = append(o.requests, req)
	o.streams = append(o.streams, stream)
	o.mu.Unlock()
	return stream, nil
}

func (o *fallbackAudioOutput) snapshot() ([]voiceports.PlaybackRequest, []*fallbackPlaybackStream) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]voiceports.PlaybackRequest(nil), o.requests...),
		append([]*fallbackPlaybackStream(nil), o.streams...)
}

type fallbackPlaybackStream struct {
	mu         sync.Mutex
	info       voiceports.PlaybackInfo
	blockDrain bool
	writes     int
	volume     float64
	closed     chan struct{}
	closeOnce  sync.Once
}

func (s *fallbackPlaybackStream) Info() voiceports.PlaybackInfo { return s.info }

func (s *fallbackPlaybackStream) Write(ctx context.Context, samples []float32) error {
	select {
	case <-s.closed:
		return errors.New("playback closed")
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	s.writes += len(samples)
	s.mu.Unlock()
	return nil
}

func (s *fallbackPlaybackStream) SetVolume(volume float64) error {
	s.mu.Lock()
	s.volume = volume
	s.mu.Unlock()
	return nil
}

func (s *fallbackPlaybackStream) Drain(ctx context.Context) error {
	if !s.blockDrain {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.closed:
		return nil
	}
}

func (s *fallbackPlaybackStream) Close() error {
	s.closeOnce.Do(func() { close(s.closed) })
	return nil
}

func (s *fallbackPlaybackStream) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

func (s *fallbackPlaybackStream) writeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes
}

func (s *fallbackPlaybackStream) appliedVolume() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.volume
}

type fallbackVADFactory struct{}

func (fallbackVADFactory) New(context.Context) (voiceports.VoiceActivityDetector, error) {
	return nil, errors.New("vad detector must not be created")
}

type voiceFallbackFixture struct {
	env      *testCoordinatorEnv
	backend  ui.VoiceBackend
	close    voiceCloser
	synth    *fallbackSynthFactory
	output   *fallbackAudioOutput
	input    *fallbackAudioInput
	settings *settingsapp.Service
}

func newVoiceFallbackFixture(
	t *testing.T,
	lilyVoice bool,
	blockDrain bool,
	withAudio bool,
	vadSetup func() (voiceports.VoiceActivityDetectorFactory, func() error, error),
) *voiceFallbackFixture {
	t.Helper()
	ctx := context.Background()
	settingsSvc := voiceFallbackSettings(t, lilyVoice)
	env := newTestCoordinatorEnv(t, nil, &dialogueChatModel{}, settingsSvc)
	env.coord.setVoice(nil)
	synth := &fallbackSynthFactory{}
	output := &fallbackAudioOutput{blockDrain: blockDrain}
	input := &fallbackAudioInput{}
	platform := &voicePlatform{
		setupVAD: vadSetup,
		newAudio: func() (voiceports.AudioInput, voiceports.AudioOutput, voiceports.AudioDeviceLister) {
			if !withAudio {
				return nil, nil, nil
			}
			return input, output, fallbackAudioDevices{}
		},
		newEcho: func() voiceports.EchoCancellerFactory { return nil },
	}
	backend, closeVoice := newVoiceBackend(ctx, voiceDependencies{
		logger:        discardLogger(),
		transcribers:  fallbackTranscriberFactory{},
		synthesizers:  synth,
		settings:      settingsSvc,
		conversations: dialogueadapter.New(env.coord),
		interruptions: lilyadapter.NewInterruption(env.lily),
		emitter:       env.emitter,
		platform:      platform,
	})
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, closeVoice(stopCtx))
	})
	return &voiceFallbackFixture{
		env:      env,
		backend:  backend,
		close:    closeVoice,
		synth:    synth,
		output:   output,
		input:    input,
		settings: settingsSvc,
	}
}

func vadFailure() (voiceports.VoiceActivityDetectorFactory, func() error, error) {
	return nil, nil, errors.New("onnxruntime init: missing library")
}

func TestVoiceBackendVADFailureKeepsTextPlayback(t *testing.T) {
	ctx := context.Background()
	fixture := newVoiceFallbackFixture(t, true, false, true, vadFailure)

	require.False(t, fixture.backend.GetVoiceStatus().Available)
	applied, err := fixture.backend.SetMicIntent(ctx, 1, true)
	require.ErrorIs(t, err, voiceapp.ErrUnavailable)
	require.False(t, applied)
	require.Zero(t, fixture.input.opens.Load(), "capture must not open without VAD")
	require.True(t, attachCoordinatorVoice(fixture.env.coord, fixture.backend))

	_, err = fixture.env.coord.SendText(ctx, "hello")
	require.NoError(t, err)
	fixture.env.emitter.waitFor(t, ui.EventReplyDone, 1)

	require.Eventually(t, func() bool {
		return fixture.synth.count() > 0
	}, 2*time.Second, 5*time.Millisecond, "TTS synthesis through fallback backend")
	profiles, requests := fixture.synth.snapshot()
	require.Equal(t, []engines.ProfileID{"tts-1"}, profiles)
	require.Equal(t, "Hello.", requests[0].Text)
	require.Equal(t, "custom-voice", requests[0].Voice)

	var stream *fallbackPlaybackStream
	require.Eventually(t, func() bool {
		reqs, streams := fixture.output.snapshot()
		if len(reqs) == 0 || len(streams) == 0 {
			return false
		}
		require.Equal(t, "out-dev", reqs[0].DeviceID)
		stream = streams[0]
		return stream.writeCount() > 0
	}, 2*time.Second, 5*time.Millisecond, "playback writes through fallback backend")
	require.Equal(t, 0.4, stream.appliedVolume())

	require.NoError(t, ui.NewVoiceService(fixture.backend).StopPlayback(""))
}

func TestVoiceBackendVADFailureStopPlaybackClearsActivePlayback(t *testing.T) {
	ctx := context.Background()
	fixture := newVoiceFallbackFixture(t, true, true, true, vadFailure)
	require.True(t, attachCoordinatorVoice(fixture.env.coord, fixture.backend))

	replyID, err := fixture.env.coord.SendText(ctx, "hello")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return fixture.backend.GetVoiceStatus().PlaybackMessageID == string(replyID)
	}, 2*time.Second, 5*time.Millisecond, "active playback is visible")
	_, streams := fixture.output.snapshot()
	require.Len(t, streams, 1)
	require.False(t, streams[0].isClosed())

	require.NoError(t, ui.NewVoiceService(fixture.backend).StopPlayback(string(replyID)))
	require.Eventually(t, streams[0].isClosed, 2*time.Second, 5*time.Millisecond, "stop playback closes stream")
	require.Eventually(t, func() bool {
		return fixture.backend.GetVoiceStatus().PlaybackMessageID == ""
	}, 2*time.Second, 5*time.Millisecond, "playback id cleared")

	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, fixture.close(stopCtx))
	require.NoError(t, fixture.close(stopCtx), "voice closer is idempotent")
}

func TestVoiceBackendVADFailureHonorsLilyVoiceDisabled(t *testing.T) {
	ctx := context.Background()
	fixture := newVoiceFallbackFixture(t, false, false, true, vadFailure)
	require.True(t, attachCoordinatorVoice(fixture.env.coord, fixture.backend))

	_, err := fixture.env.coord.SendText(ctx, "hello")
	require.NoError(t, err)
	fixture.env.emitter.waitFor(t, ui.EventReplyDone, 1)

	require.Never(t, func() bool {
		return fixture.synth.count() > 0
	}, 100*time.Millisecond, 5*time.Millisecond, "lilyVoiceEnabled=false suppresses TTS")
	reqs, streams := fixture.output.snapshot()
	require.Empty(t, reqs)
	require.Empty(t, streams)
}

func TestVoiceBackendWithoutAudioFallsBackAndTextStillWorks(t *testing.T) {
	tests := []struct {
		name             string
		setup            func(closeCalls *atomic.Int64) (voiceports.VoiceActivityDetectorFactory, func() error, error)
		wantVADCloseCall int64
	}{
		{
			name: "vad failed",
			setup: func(*atomic.Int64) (voiceports.VoiceActivityDetectorFactory, func() error, error) {
				return vadFailure()
			},
		},
		{
			name: "vad succeeded but audio missing",
			setup: func(closeCalls *atomic.Int64) (voiceports.VoiceActivityDetectorFactory, func() error, error) {
				return fallbackVADFactory{}, func() error {
					closeCalls.Add(1)
					return nil
				}, nil
			},
			wantVADCloseCall: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var closeCalls atomic.Int64
			fixture := newVoiceFallbackFixture(t, true, false, false, func() (
				voiceports.VoiceActivityDetectorFactory,
				func() error,
				error,
			) {
				return tc.setup(&closeCalls)
			})
			require.Equal(t, tc.wantVADCloseCall, closeCalls.Load())
			require.False(t, fixture.backend.GetVoiceStatus().Available)
			require.False(t, attachCoordinatorVoice(fixture.env.coord, fixture.backend))
			require.Zero(t, fixture.input.opens.Load())

			_, err := fixture.env.coord.SendText(ctx, "hello")
			require.NoError(t, err)
			fixture.env.emitter.waitFor(t, ui.EventReplyDone, 1)
			require.Zero(t, fixture.synth.count())
			reqs, streams := fixture.output.snapshot()
			require.Empty(t, reqs)
			require.Empty(t, streams)
			require.NoError(t, fixture.backend.StopPlayback(ctx, "msg_missing"))
		})
	}
}
