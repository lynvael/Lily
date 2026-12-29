package app

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	defaultArbiterTimeout     = 3 * time.Second
	defaultPlaybackSampleRate = 48000
	defaultPlaybackChannels   = 2
	defaultPhraseQueue        = 4
	defaultCaptureBuffer      = 8
	defaultMicLevelInterval   = 100 * time.Millisecond
	maxPendingUtterances      = 4
)

// Dependencies are the ports consumed by the voice pipeline.
type Dependencies struct {
	Conversations ports.Dialogue
	Profiles      ports.ActiveAudioProfiles
	Preferences   ports.AudioPreferences
	// Interruptions prepares and resolves barge-in decisions through Lily.
	Interruptions ports.Interruption
	Transcribers  ports.TranscriberFactory
	Synthesizers  ports.SynthesizerFactory
	VAD           ports.VoiceActivityDetectorFactory
	AudioInput    ports.AudioInput
	AudioOutput   ports.AudioOutput
	// AudioDevices enumerates local audio endpoints; nil makes
	// ListAudioDevices fail with ports.ErrDeviceUnavailable.
	AudioDevices ports.AudioDeviceLister
	// Echo is the optional echo canceller factory; nil bypasses AEC and keeps
	// the default capture format and frame path.
	Echo ports.EchoCancellerFactory
	// Spool is the optional persistence backend for events beyond the
	// in-memory queue (memory holds up to 256 events, total up to 1024). A
	// nil Spool keeps the memory-only fallback: on overflow non-priority
	// events are evicted first, while a non-priority event is dropped rather
	// than evicting priority events.
	Spool ports.EventSpool
	// Usage records metered STT, TTS and decision calls; nil disables
	// recording.
	Usage ports.UsageRecorder
}

// VoiceStatus is the UI-visible snapshot of the voice service.
type VoiceStatus struct {
	State             domain.VoiceState
	Available         bool
	MicEnabled        bool
	Volume            float64
	ConversationID    string
	PlaybackMessageID string
}

type serviceOptions struct {
	clock                 func() time.Time
	logger                *slog.Logger
	sink                  EventSink
	liveSink              LiveReplySink
	arbiterTimeout        time.Duration
	segCfg                SegmenterConfig
	splitCfg              SentenceSplitterConfig
	haveSplitCfg          bool
	playbackSampleRate    int
	playbackChannels      int
	phraseQueueCapacity   int
	captureBufferCapacity int
	micLevelInterval      time.Duration
	initialVolume         float64
	haveInitialVolume     bool
	usage                 ports.UsageRecorder
	echoGate              EchoGateConfig
}

// Option configures Service at construction.
type Option func(*serviceOptions)

func WithClock(clock func() time.Time) Option {
	return func(o *serviceOptions) {
		if clock != nil {
			o.clock = clock
		}
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(o *serviceOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

func WithEventSink(sink EventSink) Option {
	return func(o *serviceOptions) { o.sink = sink }
}

// WithLiveReplySink overrides the out-of-band sink for live reasoning, tool
// snapshots and activity changes; by default a sink that implements
// LiveReplySink is used automatically.
func WithLiveReplySink(sink LiveReplySink) Option {
	return func(o *serviceOptions) { o.liveSink = sink }
}

// WithArbiterTimeout sets the outer barge-in deadline, including history.
func WithArbiterTimeout(timeout time.Duration) Option {
	return func(o *serviceOptions) { o.arbiterTimeout = timeout }
}

func WithSegmenterConfig(cfg SegmenterConfig) Option {
	return func(o *serviceOptions) { o.segCfg = cfg }
}

// WithSentenceSplitterConfig sets a static sentence splitter config and skips
// reading the TTS phrase limit preference.
func WithSentenceSplitterConfig(cfg SentenceSplitterConfig) Option {
	return func(o *serviceOptions) {
		o.splitCfg = cfg
		o.haveSplitCfg = true
	}
}

// WithPlaybackFormat sets the desired playback format requested from
// AudioOutput (48 kHz stereo by default); the actual negotiated format is read
// from PlaybackStream.Info and clips are converted to it.
func WithPlaybackFormat(sampleRate, channels int) Option {
	return func(o *serviceOptions) {
		o.playbackSampleRate = sampleRate
		o.playbackChannels = channels
	}
}

func WithPhraseQueueCapacity(capacity int) Option {
	return func(o *serviceOptions) { o.phraseQueueCapacity = capacity }
}

func WithCaptureBufferCapacity(capacity int) Option {
	return func(o *serviceOptions) { o.captureBufferCapacity = capacity }
}

func WithInitialVolume(volume float64) Option {
	return func(o *serviceOptions) {
		o.initialVolume = volume
		o.haveInitialVolume = true
	}
}

// WithMicLevelInterval sets the microphone monitor emit interval (100 ms by
// default, i.e. at most 10 level events per second).
func WithMicLevelInterval(interval time.Duration) Option {
	return func(o *serviceOptions) { o.micLevelInterval = interval }
}

// WithUsageRecorder overrides the dependency usage recorder for metered STT,
// TTS and decision calls.
func WithUsageRecorder(recorder ports.UsageRecorder) Option {
	return func(o *serviceOptions) { o.usage = recorder }
}

// WithEchoGate configures the experimental pre-VAD echo-dominance gate
// (ADR-0019). The zero config (EchoGateOff) keeps it inactive; Shadow and
// Enforce require explicit developer thresholds.
func WithEchoGate(cfg EchoGateConfig) Option {
	return func(o *serviceOptions) { o.echoGate = cfg }
}

// Concurrency and ownership:
//   - Immutable after construction: deps, available, cfg, logger, clock.
//   - Command loop (runLoop) owns session mutations and loop-local fields:
//     conversationID, capture, enable, intentSeq, pending, attempt, turn
//     (its turnOwner is synchronized for concurrent playback reads),
//     captureBargeIn, interruptionPreparation, stopping, loopStopping. Every accepted
//     post runs on this goroutine.
//   - Capture reader owns its stream, resampler and AEC stage. VAD/segmenter
//     calls are serialized by capturePipeline.mu; the capture processor posts
//     speech outcomes to the command loop, which also invokes resetVAD/close
//     (handleEnableMic, resetVADIfListening, stopLoop).
//   - Event loop (runEvents) is the only sink caller; eventBuffer.mu guards its
//     queue/spill accounting and wake/stop channels coordinate enqueue.
//   - STT, arbiter, dialogue send/reply streams and playback workers own their
//     local state and post outcomes back to the command loop.
//   - The microphone monitor is loop-owned (monitor state and transitions);
//     its own-stream reader and level ticker goroutines only read their stream
//     and publish levels through atomics.
//   - statusMu guards status; cmdMu guards the command queue/gate; volumeBits,
//     captureLevelBits and reference ring/format/generation are atomics;
//     capture dropped is atomic. domain.VoiceSession is the state source of
//     truth; other fields are loop-local control flow or cross-goroutine caches.
//
// Service owns the voice pipeline and delegates capture and event buffering.
type Service struct {
	deps      Dependencies
	available bool
	cfg       serviceOptions
	logger    *slog.Logger
	clock     func() time.Time
	// micSink receives ephemeral mic level samples; nil drops them.
	micSink MicLevelSink
	// liveSink receives payload-bearing live reply events out of band (never
	// spooled); nil drops them.
	liveSink LiveReplySink

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	cmdMu     sync.Mutex
	cmdQueue  []func()
	cmdWake   chan struct{}
	cmdClosed bool

	stopped      chan struct{}
	loopDone     chan struct{}
	stopStarted  atomic.Bool
	loopStopping bool

	statusMu sync.RWMutex
	status   VoiceStatus

	volumeBits atomic.Uint64
	// captureLevelBits is the raw normalized level of the latest downmixed
	// capture frame, read by the monitor ticker while it taps the mic pipeline.
	captureLevelBits atomic.Uint64

	referenceRing   atomic.Pointer[audio.ReferenceRing]
	referenceFormat atomic.Pointer[playbackReference]
	referenceGen    atomic.Uint64

	events *eventBuffer

	// Loop-owned state.
	session        *domain.VoiceSession
	conversationID string
	// capture is the active mic pipeline; captureBargeIn marks that it opened
	// during playback and interruptionPreparation holds the speech-onset snapshot.
	capture      *capturePipeline
	pending      []pendingUtterance
	pendingSends []*deferredSend
	enable       enableState
	// intentSeq is the highest microphone intent sequence accepted on the loop.
	intentSeq               int64
	captureBargeIn          bool
	interruptionPreparation ports.InterruptionPreparation
	attempt                 *captureAttempt
	turn                    *turnState
	monitor                 *micMonitorState
	playbackMessageID       string
	stopping                bool
}

// NewService builds the voice service and starts its event loop.
func NewService(ctx context.Context, deps Dependencies, opts ...Option) (*Service, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Conversations == nil || deps.Profiles == nil || deps.Preferences == nil ||
		deps.Interruptions == nil {
		return nil, fmt.Errorf(
			"%w: conversations, profiles, preferences and interruption policy are required",
			ErrInvalidOption,
		)
	}
	o := serviceOptions{
		clock:                 time.Now,
		logger:                slog.Default(),
		arbiterTimeout:        defaultArbiterTimeout,
		segCfg:                DefaultSegmenterConfig(),
		splitCfg:              DefaultSentenceSplitterConfig(),
		playbackSampleRate:    defaultPlaybackSampleRate,
		playbackChannels:      defaultPlaybackChannels,
		phraseQueueCapacity:   defaultPhraseQueue,
		captureBufferCapacity: defaultCaptureBuffer,
		micLevelInterval:      defaultMicLevelInterval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.arbiterTimeout <= 0 {
		return nil, fmt.Errorf("%w: arbiter timeout must be positive", ErrInvalidOption)
	}
	if err := o.segCfg.Validate(); err != nil {
		return nil, err
	}
	if err := o.splitCfg.Validate(); err != nil {
		return nil, err
	}
	if err := o.echoGate.Validate(); err != nil {
		return nil, err
	}
	if o.playbackSampleRate < audio.MinSampleRate || o.playbackSampleRate > audio.MaxSampleRate {
		return nil, fmt.Errorf("%w: playback sample rate %d", ErrInvalidOption, o.playbackSampleRate)
	}
	if o.playbackChannels < 1 {
		return nil, fmt.Errorf("%w: playback channels %d", ErrInvalidOption, o.playbackChannels)
	}
	if o.phraseQueueCapacity <= 0 {
		return nil, fmt.Errorf("%w: phrase queue capacity must be positive", ErrInvalidOption)
	}
	if o.captureBufferCapacity <= 0 {
		return nil, fmt.Errorf("%w: capture buffer capacity must be positive", ErrInvalidOption)
	}
	if o.micLevelInterval <= 0 {
		return nil, fmt.Errorf("%w: mic level interval must be positive", ErrInvalidOption)
	}
	if o.usage != nil {
		deps.Usage = o.usage
	}

	initialVolume := 1.0
	if o.haveInitialVolume {
		if !finite(o.initialVolume) || o.initialVolume < 0 || o.initialVolume > 1 {
			return nil, fmt.Errorf("%w: initial volume must be in [0,1]", ErrInvalidOption)
		}
		initialVolume = o.initialVolume
	} else {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		volume, err := deps.Preferences.PlaybackVolume(readCtx)
		cancel()
		switch {
		case err != nil:
			o.logger.Warn("voice: read playback volume, using default", "error", err)
		case !finite(volume) || volume < 0 || volume > 1:
			o.logger.Warn("voice: playback volume out of range, using default", "volume", volume)
		default:
			initialVolume = volume
		}
	}

	sessionID, err := domain.NewVoiceSessionID()
	if err != nil {
		return nil, fmt.Errorf("voice: new session id: %w", err)
	}
	session, err := domain.NewVoiceSession(sessionID, o.clock())
	if err != nil {
		return nil, fmt.Errorf("voice: new session: %w", err)
	}

	available := deps.AudioInput != nil && deps.AudioOutput != nil && deps.VAD != nil &&
		deps.Transcribers != nil && deps.Synthesizers != nil
	s := &Service{
		deps:      deps,
		available: available,
		cfg:       o,
		logger:    o.logger,
		clock:     o.clock,
		cmdWake:   make(chan struct{}, 1),
		stopped:   make(chan struct{}),
		loopDone:  make(chan struct{}),
		events:    newEventBuffer(deps.Spool, o.logger, o.sink),
		session:   session,
	}
	if sink, ok := o.sink.(MicLevelSink); ok {
		s.micSink = sink
	}
	if o.liveSink != nil {
		s.liveSink = o.liveSink
	} else if sink, ok := o.sink.(LiveReplySink); ok {
		s.liveSink = sink
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.volumeBits.Store(math.Float64bits(initialVolume))
	s.status = VoiceStatus{
		State:      session.State(),
		Available:  available,
		MicEnabled: session.MicEnabled(),
		Volume:     initialVolume,
	}
	s.discardDomainEvents()
	s.wg.Add(2)
	go s.runLoop()
	go s.runEvents()
	return s, nil
}

// EnableMic opens microphone capture for conversationID.
func (s *Service) EnableMic(ctx context.Context, conversationID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.validateMicConversation(ctx, conversationID); err != nil {
		return err
	}
	result := make(chan error, 1)
	if !s.post(ctx, func() { s.handleEnableMic(ctx, conversationID, result) }) {
		return ErrStopped
	}
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stopped:
		return ErrStopped
	}
}

// DisableMic closes microphone capture. It never cancels an active reply, TTS
// or playback.
func (s *Service) DisableMic(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.runSync(ctx, s.handleDisableMic) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return nil
	}
	return nil
}

// ListAudioDevices enumerates the local input and output devices. It runs off
// the command loop and does not require an active session.
func (s *Service) ListAudioDevices(ctx context.Context) (ports.AudioDevices, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ports.AudioDevices{}, err
	}
	if s.stopStarted.Load() {
		return ports.AudioDevices{}, ErrStopped
	}
	if !s.available {
		return ports.AudioDevices{}, ErrUnavailable
	}
	if s.deps.AudioDevices == nil {
		return ports.AudioDevices{}, fmt.Errorf(
			"voice: list audio devices: %w: no device lister",
			ports.ErrDeviceUnavailable,
		)
	}
	devices, err := s.deps.AudioDevices.ListAudioDevices(ctx)
	if err != nil {
		return ports.AudioDevices{}, fmt.Errorf("voice: list audio devices: %w", err)
	}
	return devices, nil
}

// GetVoiceStatus returns a snapshot of the voice state, availability, mic flag
// and live volume.
func (s *Service) GetVoiceStatus() VoiceStatus {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	return s.status
}

// SetVolume updates the live playback volume, clamped to [0,1]. Non-finite
// values are ignored.
func (s *Service) SetVolume(volume float64) {
	if !finite(volume) {
		return
	}
	volume = math.Max(0, math.Min(1, volume))
	s.volumeBits.Store(math.Float64bits(volume))
	s.statusMu.Lock()
	s.status.Volume = volume
	s.statusMu.Unlock()
	done := make(chan struct{})
	if !s.post(context.Background(), func() {
		defer close(done)
		if s.turn != nil && s.turn.playback != nil && s.turn.playback.stream != nil {
			if err := s.turn.playback.stream.SetVolume(volume); err != nil {
				s.logger.Warn("voice: apply playback volume", "error", err)
			}
		}
	}) {
		return
	}
	select {
	case <-done:
	case <-s.stopped:
	}
}

// Stop is the hard teardown for application shutdown. It is idempotent.
func (s *Service) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.stopStarted.CompareAndSwap(false, true) {
		s.closeGateAndRequestStop()
	}
	select {
	case <-s.loopDone:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stopped:
	}
	wgDone := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(wgDone)
	}()
	select {
	case <-wgDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) runLoop() {
	defer close(s.loopDone)
	defer s.wg.Done()
	for {
		fn := s.nextCommand()
		if fn == nil {
			return
		}
		fn()
		if s.loopStopping {
			return
		}
	}
}

func (s *Service) nextCommand() func() {
	for {
		s.cmdMu.Lock()
		if len(s.cmdQueue) > 0 {
			fn := s.cmdQueue[0]
			s.cmdQueue[0] = nil
			s.cmdQueue = s.cmdQueue[1:]
			if len(s.cmdQueue) == 0 {
				s.cmdQueue = nil
			}
			s.cmdMu.Unlock()
			return fn
		}
		closed := s.cmdClosed
		s.cmdMu.Unlock()
		if closed {
			return nil
		}
		<-s.cmdWake
	}
}

// closeGateAndRequestStop atomically rejects new commands and queues the stop
// closure behind every already accepted command, so accepted closures drain
// in order before the loop exits.
func (s *Service) closeGateAndRequestStop() {
	s.cmdMu.Lock()
	if s.cmdClosed {
		s.cmdMu.Unlock()
		return
	}
	s.cmdClosed = true
	s.cmdQueue = append(s.cmdQueue, func() { s.stopLoop() })
	s.cmdMu.Unlock()
	select {
	case s.cmdWake <- struct{}{}:
	default:
	}
}

// post enqueues fn for the service loop. Once Stop closes the gate, post
// always returns false; accepted closures are drained before stopLoop runs.
func (s *Service) post(ctx context.Context, fn func()) bool {
	if ctx != nil {
		select {
		case <-ctx.Done():
			return false
		default:
		}
	}
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	if s.cmdClosed {
		return false
	}
	s.cmdQueue = append(s.cmdQueue, fn)
	select {
	case s.cmdWake <- struct{}{}:
	default:
	}
	return true
}

func (s *Service) runSync(ctx context.Context, fn func()) bool {
	done := make(chan struct{})
	if !s.post(ctx, func() {
		defer close(done)
		fn()
	}) {
		return false
	}
	select {
	case <-done:
		return true
	case <-s.stopped:
		return false
	case <-ctx.Done():
		return false
	}
}

func (s *Service) postWait(ctx context.Context, fn func()) bool {
	done := make(chan struct{})
	if !s.post(ctx, func() {
		defer close(done)
		fn()
	}) {
		return false
	}
	select {
	case <-done:
		return true
	case <-s.stopped:
		return false
	}
}

func (s *Service) statusState() domain.VoiceState {
	s.statusMu.RLock()
	defer s.statusMu.RUnlock()
	return s.status.State
}

func (s *Service) syncStatus() {
	if s.session == nil {
		return
	}
	volume := math.Float64frombits(s.volumeBits.Load())
	s.statusMu.Lock()
	s.status = VoiceStatus{
		State:             s.session.State(),
		Available:         s.available,
		MicEnabled:        s.session.MicEnabled(),
		Volume:            volume,
		ConversationID:    s.conversationID,
		PlaybackMessageID: s.playbackMessageID,
	}
	s.statusMu.Unlock()
}

func (s *Service) emitState(errMsg string) {
	s.syncStatus()
	event := VoiceStateEvent{
		State:             s.session.State(),
		SessionID:         string(s.session.ID()),
		ConversationID:    s.conversationID,
		MicEnabled:        s.session.MicEnabled(),
		PlaybackMessageID: s.playbackMessageID,
		Error:             errMsg,
	}
	s.enqueueEvent(event)
}

func (s *Service) emitTranscript(conversationID, text string) {
	s.enqueueEvent(VoiceTranscriptEvent{ConversationID: conversationID, Text: text})
}

func (s *Service) emitInterruption(decision domain.InterruptionDecision, transcript string) {
	s.enqueueEvent(VoiceInterruptionEvent{
		SessionID:      string(s.session.ID()),
		ConversationID: s.conversationID,
		Decision:       decision,
		Transcript:     transcript,
	})
}

func (s *Service) discardDomainEvents() {
	for _, ev := range s.session.PullEvents() {
		s.logger.Debug("voice: domain event", "event", fmt.Sprintf("%T", ev), "session", string(s.session.ID()))
	}
}

func (s *Service) stopLoop() {
	if s.stopping {
		return
	}
	s.stopping = true
	s.loopStopping = true
	if s.enable.pending && s.enable.cancel != nil {
		s.enable.cancel()
	}
	s.enable.token++
	s.enable.pending = false
	if s.capture != nil {
		s.stopCaptureLevelPublisher()
		s.capture.close()
		s.capture = nil
	}
	if s.monitor != nil {
		s.stopMonitor(false)
	}
	if s.attempt != nil {
		s.attempt.cancel()
		s.attempt.sttUsage.release(s, "")
		s.attempt = nil
	}
	s.cancelTurn()
	s.abortPendingSends()
	s.flushPendingUsages(s.pending)
	s.pending = nil
	wasActive := s.session.State() != domain.VoiceIdle || s.session.MicEnabled()
	if err := s.session.Stop(s.clock()); err != nil {
		s.logger.Warn("voice: stop session", "error", err)
	}
	s.discardDomainEvents()
	if wasActive {
		s.emitState("")
	}
	s.cancel()
	s.events.shutdown()
	close(s.stopped)
}
