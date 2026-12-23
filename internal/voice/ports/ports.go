package ports

import (
	"context"
	"time"

	"github.com/lynvael/Lily/internal/engines"
)

// AudioSegment is the STT input DTO: a PCM buffer not tied to a session.
type AudioSegment struct {
	Samples    []float32 // PCM float32 mono [-1,1], 16 kHz
	SampleRate int       // 16000
}

func (s AudioSegment) Duration() time.Duration {
	if s.SampleRate <= 0 {
		return 0
	}
	return time.Duration(int64(len(s.Samples)) * int64(time.Second) / int64(s.SampleRate))
}

type TranscribeRequest struct {
	Audio    AudioSegment
	Language string // BCP-47 hint; "" = auto
	Prompt   string // optional vocabulary hint; "" = none
}

type Transcript struct {
	Text     string
	Language string // BCP-47 or ""
}

type Transcriber interface {
	Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error)
	Close() error
}

type TranscriberFactory interface {
	Build(ctx context.Context, profileID engines.ProfileID) (Transcriber, error)
}

type SynthesizeRequest struct {
	Text     string
	Voice    string  // "" = default voice from the profile
	Language string  // BCP-47; "" = auto/not set
	Speed    float64 // 0 = default; >0 — multiplier (1.0 = normal)
}

type AudioClip struct {
	Samples    []float32 // PCM float32 mono [-1,1]
	SampleRate int       // actual engine sample rate
	Channels   int       // always 1 in MVP
}

type Synthesizer interface {
	Synthesize(ctx context.Context, req SynthesizeRequest) (AudioClip, error)
	Close() error
}

type SynthesizerFactory interface {
	Build(ctx context.Context, profileID engines.ProfileID) (Synthesizer, error)
}

// ActiveAudioProfiles supplies the currently selected STT/TTS engine profiles.
// An empty ProfileID is reported as ErrNoActiveProfile.
type ActiveAudioProfiles interface {
	ActiveSTTProfile(ctx context.Context) (engines.ProfileID, error)
	ActiveTTSProfile(ctx context.Context) (engines.ProfileID, error)
}

// AudioPreferences exposes the voice-related settings without importing
// settings: barge-in toggle, startup playback volume and TTS voice.
type AudioPreferences interface {
	BargeInEnabled(ctx context.Context) (bool, error)
	PlaybackVolume(ctx context.Context) (float64, error)
	TTSVoice(ctx context.Context) (string, error)
}

type VoiceActivityDetector interface {
	// FrameSize is the number of samples in one frame at 16 kHz (Silero: 512).
	FrameSize() int
	// ProcessFrame returns the speech probability [0,1] for the next frame.
	// Frames are fed sequentially; internal state is kept by the adapter.
	ProcessFrame(ctx context.Context, frame []float32) (speechProb float64, err error)
	Reset() error
	Close() error
}

// VoiceActivityDetectorFactory creates an independent detector with its own
// state for one VoiceSession.
type VoiceActivityDetectorFactory interface {
	New(ctx context.Context) (VoiceActivityDetector, error)
}

type ArbiterDecision string

const (
	ArbiterYield    ArbiterDecision = "yield"
	ArbiterContinue ArbiterDecision = "continue"
	ArbiterRetort   ArbiterDecision = "retort"
)

type ArbiterInput struct {
	Context      string // recent dialogue context (formatted)
	CurrentReply string // what Lily is generating/saying (partial or full text)
	UserPhrase   string // recognized user speech during speaking
}

type ArbiterResult struct {
	Decision ArbiterDecision
	Emotion  string // free-form tone hint for the colored response
	Style    string // free-form style directive for the colored response
	Retort   string // required when Decision == ArbiterRetort
}

// InterruptionArbiter decides whether a barge-in phrase yields, continues or
// retorts. A nil arbiter means no arbiter configured → immediate yield.
type InterruptionArbiter interface {
	Decide(ctx context.Context, in ArbiterInput) (ArbiterResult, error)
}

type CaptureRequest struct {
	SampleRate int // desired rate (e.g. the device's native one); 0 = 16000
	Channels   int // desired channel count; 1 = mono
}

type CaptureInfo struct {
	SampleRate int
	Channels   int
}

type AudioFrame struct {
	Samples    []float32 // interleaved when Channels > 1
	SampleRate int
	Channels   int
}

type CaptureStream interface {
	Info() CaptureInfo // actual device configuration
	// Read blocks until the next frame; Close unblocks Read.
	Read(ctx context.Context) (AudioFrame, error)
	Close() error
}

type AudioInput interface {
	OpenCapture(ctx context.Context, req CaptureRequest) (CaptureStream, error)
}

// PlaybackRequest is the desired playback format. An adapter may negotiate a
// different actual format, reported by PlaybackStream.Info.
type PlaybackRequest struct {
	SampleRate int
	Channels   int
}

// PlaybackInfo is the actual format of a PlaybackStream: Write accepts
// interleaved float32 samples at this sample rate and channel count.
type PlaybackInfo struct {
	SampleRate int
	Channels   int
}

type PlaybackStream interface {
	// Info returns the negotiated format in which Write accepts samples.
	// Write must always receive interleaved float32 samples in this format.
	Info() PlaybackInfo
	// Write blocks when the buffer overflows (backpressure) while the queue is playing.
	Write(ctx context.Context, samples []float32) error
	// SetVolume sets the volume [0,1] and applies it to subsequent and already
	// buffered samples at the adapter's discretion.
	SetVolume(volume float64) error
	// Drain waits until the written buffer has finished playing.
	Drain(ctx context.Context) error
	Close() error
}

type AudioOutput interface {
	OpenPlayback(ctx context.Context, req PlaybackRequest) (PlaybackStream, error)
}
