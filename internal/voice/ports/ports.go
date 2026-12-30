package ports

import (
	"context"
	"encoding/json"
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

// AudioChunk is one streamed synthesis chunk: mono float32 PCM in [-1,1].
// SampleRate is the chunk's sample rate; it may be set on each chunk and must
// stay constant for the whole stream.
type AudioChunk struct {
	Samples    []float32
	SampleRate int
}

// AudioClipStream delivers synthesized audio chunks in arrival order. Recv
// returns io.EOF after the last chunk. Recv must return promptly when the
// context passed to SynthesizeStream is canceled or Close is called: callers
// rely on this to stop playback for barge-in and Service.Stop. Close is
// idempotent, cancels the underlying request and unblocks Recv; after Close
// Recv returns io.EOF, while a stream canceled through its context returns the
// context error.
type AudioClipStream interface {
	Recv() (AudioChunk, error)
	Close() error
}

// StreamingSynthesizer is an optional Synthesizer extension that streams audio
// while it is generated.
type StreamingSynthesizer interface {
	Synthesizer
	SynthesizeStream(ctx context.Context, req SynthesizeRequest) (AudioClipStream, error)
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

// AudioDevice is one local audio endpoint reported by AudioDeviceLister. ID is
// an opaque adapter-defined identifier; empty means the system default.
type AudioDevice struct {
	ID        string
	Name      string
	IsDefault bool
}

// AudioDevices lists the available input (capture) and output (playback)
// devices.
type AudioDevices struct {
	Inputs  []AudioDevice
	Outputs []AudioDevice
}

// AudioDeviceLister enumerates local audio devices.
type AudioDeviceLister interface {
	ListAudioDevices(ctx context.Context) (AudioDevices, error)
}

// DefaultMicSensitivityDb is the consumer-side fallback speech-start
// sensitivity in dBFS; it mirrors the settings domain default.
const DefaultMicSensitivityDb = -50

// CapturePreferences are the per-frame capture gate preferences: hands-free
// barge-in and the speech-start sensitivity threshold in dBFS.
type CapturePreferences struct {
	BargeIn           bool
	MicSensitivityDb  int
	FragmentSilenceMs int
	SendSilenceMs     int
}

// AudioPreferences exposes the voice-related settings without importing
// settings: capture gate preferences, voice capabilities, startup playback
// volume, TTS voice, the TTS phrase split limit read per reply and the selected
// input/output devices.
type AudioPreferences interface {
	CapturePreferences(ctx context.Context) (CapturePreferences, error)
	MicrophoneEnabled(ctx context.Context) (bool, error)
	LilyVoiceEnabled(ctx context.Context) (bool, error)
	PlaybackVolume(ctx context.Context) (float64, error)
	TTSVoice(ctx context.Context) (string, error)
	TTSPhraseLimitRunes(ctx context.Context) (int, error)
	NoiseSuppression(ctx context.Context) (NoiseSuppression, error)
	AudioInputDevice(ctx context.Context) (string, error)
	AudioOutputDevice(ctx context.Context) (string, error)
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

// DecisionTokenUsage reports token accounting of one decision model call.
type DecisionTokenUsage struct {
	PromptTokens       int
	CompletionTokens   int
	TotalTokens        int
	CachedPromptTokens int // subset of prompt; 0 = not reported
	CacheWriteTokens   int // 0 = not reported
	ReasoningTokens    int // subset of completion; 0 = not reported
}

type ArbiterDecision string

const (
	ArbiterYield    ArbiterDecision = "yield"
	ArbiterContinue ArbiterDecision = "continue"
	ArbiterRetort   ArbiterDecision = "retort"
	ArbiterSilence  ArbiterDecision = "silence"
)

// InterruptionPreparation is one settings snapshot taken at speech onset.
type InterruptionPreparation interface {
	Configured() bool
}

// InterruptionInput carries voice observations for one interruption decision.
type InterruptionInput struct {
	CurrentReply string
	UserPhrase   string
}

// InterruptionResult is the effective outcome and usage payload returned by
// Lily for one interruption attempt.
type InterruptionResult struct {
	Decision  ArbiterDecision
	Directive string
	Fallback  string
	Attempted bool
	Failed    bool
	Duration  time.Duration
	ProfileID engines.ProfileID
	Tokens    *DecisionTokenUsage
	Detail    *DecisionDetail
	Err       error
}

// Interruption prepares a settings snapshot at speech onset and resolves the
// effective interruption outcome after STT. Bootstrap bridges it to Lily.
type Interruption interface {
	Prepare(ctx context.Context) (InterruptionPreparation, error)
	Resolve(
		ctx context.Context,
		preparation InterruptionPreparation,
		input InterruptionInput,
	) InterruptionResult
}

// UsageKind classifies a metered voice-path call.
type UsageKind string

const (
	UsageKindSTT      UsageKind = "stt"
	UsageKindTTS      UsageKind = "tts"
	UsageKindDecision UsageKind = "decision"
)

// UsageOutcome is the result of a metered call.
type UsageOutcome string

const (
	UsageOutcomeOK        UsageOutcome = "ok"
	UsageOutcomeFailed    UsageOutcome = "failed"
	UsageOutcomeCancelled UsageOutcome = "cancelled"
)

// SpeechUsageEntry is one metered STT or TTS call. MessageID is the user
// message for STT and the assistant reply for TTS; "" = unattributed.
type SpeechUsageEntry struct {
	Kind      UsageKind
	MessageID string
	SessionID string
	ProfileID engines.ProfileID
	Outcome   UsageOutcome
	Duration  time.Duration // one-shot TTS / STT wall time
	TTFT      time.Duration // streaming TTS first audio / one-shot TTS duration
	TTFTKnown bool
	AudioIn   time.Duration // STT input audio duration
	CharsIn   int           // TTS input runes
	AudioOut  time.Duration // TTS produced audio duration
}

// DecisionDetail is the applied interruption decision with the provider answer
// snapshot for one arbiter call. Fallback is "" only when the model decision
// was applied; otherwise it names the fallback reason.
type DecisionDetail struct {
	QuestionKey   string
	ModelChoice   string
	Confidence    *float64
	Threshold     *float64
	Probabilities map[string]float64
	Refusal       string
	ResponseID    string
	Model         string
	Provider      string
	Effective     string // applied decision: yield|continue|retort|silence
	Fallback      string
	Response      json.RawMessage
}

// DecisionUsageEntry is one metered decision-model (arbiter) call. MessageID
// is the interrupted assistant reply; "" = unattributed.
type DecisionUsageEntry struct {
	Kind        UsageKind
	MessageID   string
	SessionID   string
	ProfileID   engines.ProfileID
	Outcome     UsageOutcome
	Duration    time.Duration
	Tokens      DecisionTokenUsage
	TokensKnown bool
	Detail      *DecisionDetail
}

// UsageRecorder appends voice-path engine usage to the metering ledger.
// A nil recorder is a no-op.
type UsageRecorder interface {
	RecordSpeechUsage(ctx context.Context, entry SpeechUsageEntry) error
	RecordDecisionUsage(ctx context.Context, entry DecisionUsageEntry) error
}

type CaptureRequest struct {
	SampleRate int    // desired rate (e.g. the device's native one); 0 = 16000
	Channels   int    // desired channel count; 1 = mono
	DeviceID   string // adapter device ID; "" = system default
}

type CaptureInfo struct {
	SampleRate int
	Channels   int
}

// AudioFrame is one captured device buffer. Samples is interleaved when
// Channels > 1.
//
// Ownership: Samples of a frame returned by CaptureStream.Read belongs to the
// caller only until the next Read or Close on that stream. Adapters may recycle
// the backing array on the next Read, so callers must finish consuming or copy
// the samples before calling Read again.
type AudioFrame struct {
	Samples    []float32
	SampleRate int
	Channels   int
}

type CaptureStream interface {
	Info() CaptureInfo // actual device configuration
	// Read blocks until the next frame; Close unblocks Read. The returned
	// frame's Samples is valid only until the next Read or Close (see
	// AudioFrame). Read is for a single consumer; concurrent Read calls on the
	// same stream are not supported.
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
	// DeviceID is the adapter device ID; "" = system default.
	DeviceID string
	// Reference, when non-nil, receives the post-volume interleaved samples
	// actually sent to the device (echo reference tap).
	Reference RenderReference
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
	// Write blocks when the buffer overflows (backpressure) while the queue is
	// playing. Write must not retain samples past its return; callers may
	// reuse the slice for the next call.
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
