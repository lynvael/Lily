package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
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
	maxPendingUtterances      = 4
	maxEventQueue             = 256
	maxEventSpill             = 768
	maxEventQueueTotal        = maxEventQueue + maxEventSpill
	eventSpoolTimeout         = 2 * time.Second
)

// Dependencies are the ports consumed by the voice pipeline.
type Dependencies struct {
	Conversations ports.Dialogue
	Profiles      ports.ActiveAudioProfiles
	Preferences   ports.AudioPreferences
	Transcribers  ports.TranscriberFactory
	Synthesizers  ports.SynthesizerFactory
	VAD           ports.VoiceActivityDetectorFactory
	AudioInput    ports.AudioInput
	AudioOutput   ports.AudioOutput
	// Echo is the optional echo canceller factory; nil bypasses AEC and keeps
	// the default capture format and frame path.
	Echo ports.EchoCancellerFactory
	// Spool is the optional persistence backend for events beyond the
	// in-memory queue (memory holds up to 256 events, total up to 1024). A
	// nil Spool keeps the memory-only fallback: on overflow a VoiceStateEvent
	// is evicted first, otherwise the oldest event is dropped.
	Spool ports.EventSpool
}

// VoiceStatus is the UI-visible snapshot of the voice service.
type VoiceStatus struct {
	State      domain.VoiceState
	Available  bool
	MicEnabled bool
	Volume     float64
}

type serviceOptions struct {
	clock                 func() time.Time
	logger                *slog.Logger
	sink                  EventSink
	arbiter               ports.InterruptionArbiter
	arbiterTimeout        time.Duration
	segCfg                SegmenterConfig
	splitCfg              SentenceSplitterConfig
	playbackSampleRate    int
	playbackChannels      int
	phraseQueueCapacity   int
	captureBufferCapacity int
	initialVolume         float64
	haveInitialVolume     bool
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

func WithArbiter(arbiter ports.InterruptionArbiter) Option {
	return func(o *serviceOptions) { o.arbiter = arbiter }
}

func WithArbiterTimeout(timeout time.Duration) Option {
	return func(o *serviceOptions) { o.arbiterTimeout = timeout }
}

func WithSegmenterConfig(cfg SegmenterConfig) Option {
	return func(o *serviceOptions) { o.segCfg = cfg }
}

func WithSentenceSplitterConfig(cfg SentenceSplitterConfig) Option {
	return func(o *serviceOptions) { o.splitCfg = cfg }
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

// Service owns the voice pipeline and the voice session state machine. All
// mutable state is confined to a single event loop goroutine; blocking port
// calls run in helper goroutines and post results back to the loop.
type Service struct {
	deps      Dependencies
	available bool
	cfg       serviceOptions
	logger    *slog.Logger
	clock     func() time.Time
	sink      EventSink
	arbiter   ports.InterruptionArbiter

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

	referenceRing   atomic.Pointer[audio.ReferenceRing]
	referenceFormat atomic.Pointer[playbackReference]
	referenceGen    atomic.Uint64

	eventMu          sync.Mutex
	eventQueue       []any
	eventSpillCount  int
	eventWake        chan struct{}
	eventStop        chan struct{}
	eventDropped     atomic.Uint64
	eventSpoolErrors atomic.Uint64

	// Loop-owned state.
	session          *domain.VoiceSession
	conversationID   string
	capture          *capturePipeline
	pending          []string
	enableToken      uint64
	pendingEnable    context.CancelFunc
	pendingEnableNew bool
	captureBargeIn   bool
	bargeInConfig    ports.ArbiterConfig
	attempt          *captureAttempt
	turn             *turnState
	stopping         bool
}

// NewService builds the voice service and starts its event loop.
func NewService(ctx context.Context, deps Dependencies, opts ...Option) (*Service, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Conversations == nil || deps.Profiles == nil || deps.Preferences == nil {
		return nil, fmt.Errorf("%w: conversations, profiles and preferences are required", ErrInvalidOption)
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
		sink:      o.sink,
		arbiter:   o.arbiter,
		cmdWake:   make(chan struct{}, 1),
		stopped:   make(chan struct{}),
		loopDone:  make(chan struct{}),
		eventWake: make(chan struct{}, 1),
		eventStop: make(chan struct{}),
		session:   session,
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
	if strings.TrimSpace(conversationID) == "" {
		return ErrInvalidConversationID
	}
	if !s.available {
		return ErrUnavailable
	}
	if _, err := s.deps.Conversations.Messages(ctx, conversationID, 0); err != nil {
		return fmt.Errorf("voice: enable mic: conversation %s: %w", conversationID, err)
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

func (s *Service) handleEnableMic(ctx context.Context, conversationID string, result chan<- error) {
	if s.stopping {
		result <- ErrStopped
		return
	}
	if s.session.MicEnabled() {
		if s.conversationID == conversationID {
			result <- nil
			return
		}
		s.conversationID = conversationID
		s.pending = nil
		if s.capture != nil {
			if err := s.capture.resetVAD(); err != nil {
				s.logger.Warn("voice: reset vad on conversation switch", "error", err)
			}
		}
		s.emitState("")
		s.discardDomainEvents()
		result <- nil
		return
	}
	if s.pendingEnableNew {
		if s.pendingEnable != nil {
			s.pendingEnable()
		}
		s.enableToken++
	}
	s.enableToken++
	token := s.enableToken
	s.pendingEnableNew = true
	openCtx, cancel := context.WithCancel(ctx)
	stopService := context.AfterFunc(s.ctx, cancel)
	s.pendingEnable = cancel

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer stopService()
		defer cancel()
		opened, err := s.openCapture(openCtx)
		if !s.post(s.ctx, func() {
			s.completeEnable(token, conversationID, opened, err, result)
		}) {
			opened.close()
			result <- ErrStopped
		}
	}()
}

type openedCapture struct {
	stream    ports.CaptureStream
	detector  ports.VoiceActivityDetector
	resampler *audio.Resampler
	info      ports.CaptureInfo
}

func (o *openedCapture) close() {
	if o == nil {
		return
	}
	if o.stream != nil {
		_ = o.stream.Close()
	}
	if o.detector != nil {
		_ = o.detector.Close()
	}
}

func (s *Service) openCapture(ctx context.Context) (*openedCapture, error) {
	// AEC captures at 48 kHz mono; without it zero values request the
	// adapter's default (16 kHz mono). The actual rate and channels are always
	// read from CaptureStream.Info().
	request := ports.CaptureRequest{}
	if s.deps.Echo != nil {
		request.SampleRate = ports.EchoSampleRate
		request.Channels = 1
	}
	stream, err := s.deps.AudioInput.OpenCapture(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("voice: open capture: %w", err)
	}
	o := &openedCapture{stream: stream, info: stream.Info()}
	if o.info.SampleRate < audio.MinSampleRate || o.info.SampleRate > audio.MaxSampleRate {
		o.close()
		return nil, fmt.Errorf("voice: capture sample rate %d: %w", o.info.SampleRate, audio.ErrInvalidSampleRate)
	}
	if o.info.Channels < 1 {
		o.close()
		return nil, fmt.Errorf("voice: capture channels %d: %w", o.info.Channels, audio.ErrInvalidChannels)
	}
	o.resampler, err = audio.NewResampler(o.info.SampleRate, audio.FrameRate)
	if err != nil {
		o.close()
		return nil, fmt.Errorf("voice: capture resampler: %w", err)
	}
	o.detector, err = s.deps.VAD.New(ctx)
	if err != nil {
		o.close()
		return nil, fmt.Errorf("voice: new vad: %w", err)
	}
	if o.detector.FrameSize() != audio.FrameSize {
		o.close()
		return nil, fmt.Errorf("voice: vad frame size %d, want %d", o.detector.FrameSize(), audio.FrameSize)
	}
	return o, nil
}

func (s *Service) completeEnable(token uint64, conversationID string, opened *openedCapture, openErr error, result chan<- error) {
	current := token == s.enableToken
	if current {
		s.pendingEnableNew = false
		s.pendingEnable = nil
	}
	if !current || s.stopping {
		opened.close()
		if s.stopping {
			result <- ErrStopped
		} else {
			result <- errors.New("voice: microphone enable superseded")
		}
		return
	}
	if openErr != nil {
		result <- openErr
		return
	}
	segmenter, err := NewSegmenter(s.cfg.segCfg)
	if err != nil {
		opened.close()
		result <- err
		return
	}
	var ring *audio.ReferenceRing
	if s.deps.Echo != nil {
		// Sized from the requested playback format; if the device negotiates a
		// larger rate/channel count the effective window shrinks proportionally
		// while staying bounded and correct (ReferenceReader converts from Info).
		ring = audio.NewReferenceRing(audio.ReferenceRingCapacity(
			s.cfg.playbackSampleRate, s.cfg.playbackChannels, audio.DefaultReferenceRingWindow))
	}
	pipeCtx, pipeCancel := context.WithCancel(s.ctx)
	pipeline := &capturePipeline{
		ctx:       pipeCtx,
		cancel:    pipeCancel,
		stream:    opened.stream,
		detector:  opened.detector,
		segmenter: segmenter,
		frames:    make(chan audio.Frame, s.cfg.captureBufferCapacity),
		info:      opened.info,
		ring:      ring,
	}
	oldConversation := s.conversationID
	s.conversationID = conversationID
	if err := s.session.EnableMic(s.clock()); err != nil {
		s.conversationID = oldConversation
		pipeline.close()
		s.releaseReferenceRing(ring)
		result <- fmt.Errorf("voice: enable mic: %w", err)
		return
	}
	if ring != nil {
		s.referenceFormat.Store(nil)
		s.referenceRing.Store(ring)
	}
	s.capture = pipeline
	s.captureBargeIn = false
	s.bargeInConfig = ports.ArbiterConfig{}
	pipeline.readerDone = make(chan struct{})
	s.wg.Add(2)
	go s.runCaptureReader(pipeline, opened.resampler)
	go s.runCaptureProcessor(pipeline)
	s.discardDomainEvents()
	s.emitState("")
	result <- nil
}

func (s *Service) handleDisableMic() {
	if s.pendingEnableNew {
		s.enableToken++
		if s.pendingEnable != nil {
			s.pendingEnable()
		}
		s.pendingEnableNew = false
		s.pendingEnable = nil
	}
	if !s.session.MicEnabled() {
		return
	}
	if s.capture != nil {
		pipeline := s.capture
		s.capture = nil
		pipeline.close()
		if !pipeline.waitReader(2 * time.Second) {
			s.logger.Warn("voice: capture reader did not stop in time")
		}
	}
	s.pending = nil
	if s.attempt != nil {
		s.attempt.cancel()
		s.attempt = nil
	}
	if err := s.session.DisableMic(s.clock()); err != nil {
		s.logger.Warn("voice: disable mic", "error", err)
	}
	s.captureBargeIn = false
	s.bargeInConfig = ports.ArbiterConfig{}
	s.discardDomainEvents()
	s.emitState("")
	s.settleSpeakingAfterBargeIn()
}

type capturePipeline struct {
	ctx        context.Context
	cancel     context.CancelFunc
	stream     ports.CaptureStream
	detector   ports.VoiceActivityDetector
	segmenter  *Segmenter
	frames     chan audio.Frame
	info       ports.CaptureInfo
	ring       *audio.ReferenceRing
	readerDone chan struct{}
	dropped    atomic.Int64

	mu     sync.Mutex
	closed bool
}

func (p *capturePipeline) processFrame(ctx context.Context, frame *audio.Frame) (ProcessResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ProcessResult{}, context.Canceled
	}
	prob, err := p.detector.ProcessFrame(ctx, frame[:])
	if err != nil {
		return ProcessResult{}, err
	}
	return p.segmenter.Process(frame[:], prob), nil
}

func (p *capturePipeline) resetVAD() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	if err := p.detector.Reset(); err != nil {
		return err
	}
	p.segmenter.Reset()
	return nil
}

func (p *capturePipeline) close() {
	p.cancel()
	if p.stream != nil {
		// Close unblocks Read; errors are not actionable here.
		_ = p.stream.Close()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	if p.detector != nil {
		_ = p.detector.Close()
	}
}

func (s *Service) runCaptureReader(p *capturePipeline, bypassResampler *audio.Resampler) {
	defer s.wg.Done()
	defer p.closeReader()
	sink := newCaptureFramer(s, p, bypassResampler)
	var stage *captureEchoStage
	if s.deps.Echo != nil && p.ring != nil {
		stage = s.newEchoStage(p, sink, bypassResampler)
		if stage != nil {
			defer stage.close()
		}
	}
	var monoBuf []float32
	for {
		frame, err := p.stream.Read(p.ctx)
		if err != nil {
			if p.ctx.Err() == nil {
				s.logger.Warn("voice: capture read failed", "error", err)
			}
			return
		}
		if len(frame.Samples) == 0 {
			continue
		}
		channels := frame.Channels
		if channels <= 0 {
			channels = p.info.Channels
		}
		if channels <= 0 || len(frame.Samples)%channels != 0 {
			s.logger.Warn("voice: malformed capture frame", "samples", len(frame.Samples), "channels", channels)
			continue
		}
		frames := len(frame.Samples) / channels
		if cap(monoBuf) < frames {
			monoBuf = make([]float32, frames)
		}
		mono := monoBuf[:frames]
		if err := audio.Downmix(mono, frame.Samples, channels); err != nil {
			s.logger.Warn("voice: downmix capture frame", "error", err)
			continue
		}
		if stage != nil {
			if stage.processDeviceFrame(mono) {
				stage = nil
			}
			continue
		}
		sink.write(mono)
	}
}

func (s *Service) runCaptureProcessor(p *capturePipeline) {
	defer s.wg.Done()
	bargeIn := false
	known := false
	for {
		var frame audio.Frame
		select {
		case <-p.ctx.Done():
			return
		case frame = <-p.frames:
		}
		enabled, err := s.deps.Preferences.BargeInEnabled(p.ctx)
		if err != nil {
			if p.ctx.Err() != nil {
				return
			}
			s.logger.Warn("voice: read barge-in preference", "error", err)
			if !known {
				enabled = false
			} else {
				enabled = bargeIn
			}
		}
		if known && enabled != bargeIn {
			if err := p.resetVAD(); err != nil && p.ctx.Err() == nil {
				s.logger.Warn("voice: reset vad on barge-in toggle", "error", err)
			}
		}
		bargeIn = enabled
		known = true
		state := s.statusState()
		process := state == domain.VoiceListening || state == domain.VoiceCapturing ||
			(state == domain.VoiceSpeaking && bargeIn)
		if !process {
			continue
		}
		res, err := p.processFrame(p.ctx, &frame)
		if err != nil {
			if p.ctx.Err() != nil {
				return
			}
			s.logger.Warn("voice: process vad frame", "error", err)
			continue
		}
		if res.SpeechStarted {
			allowedBargeIn := bargeIn
			if !s.postWait(p.ctx, func() { s.handleSpeechStarted(p, allowedBargeIn) }) && p.ctx.Err() != nil {
				return
			}
		}
		if res.Discarded {
			if !s.postWait(p.ctx, func() { s.handleSpeechDiscarded(p) }) && p.ctx.Err() != nil {
				return
			}
		}
		for _, seg := range res.Segments {
			seg := seg
			if !s.postWait(p.ctx, func() { s.handleSpeechSegment(p, seg) }) && p.ctx.Err() != nil {
				return
			}
		}
	}
}

func (s *Service) handleSpeechStarted(p *capturePipeline, allowBargeIn bool) {
	if s.stopping || s.capture != p {
		return
	}
	switch s.session.State() {
	case domain.VoiceListening:
		if err := s.session.SpeechStarted(s.clock()); err != nil {
			s.logger.Warn("voice: speech started", "error", err)
			return
		}
		s.captureBargeIn = false
		s.bargeInConfig = ports.ArbiterConfig{}
	case domain.VoiceSpeaking:
		if !allowBargeIn {
			return
		}
		if s.turn == nil || s.turn.playback == nil {
			// No active turn/playback (for example the gap between a retort
			// decision and its playback): do not enter a barge-in capture.
			return
		}
		if err := s.session.Interrupted(s.clock()); err != nil {
			s.logger.Warn("voice: barge-in interrupted", "error", err)
			return
		}
		arbiterCfg, err := s.deps.Preferences.ArbiterConfig(s.ctx)
		if err != nil {
			s.logger.Warn("voice: read arbiter config", "error", err)
			arbiterCfg = ports.ArbiterConfig{}
		}
		s.captureBargeIn = true
		s.bargeInConfig = arbiterCfg
	default:
		return
	}
	s.discardDomainEvents()
	s.emitState("")
}

func (s *Service) handleSpeechDiscarded(p *capturePipeline) {
	if s.stopping || s.capture != p {
		return
	}
	if s.session.State() != domain.VoiceCapturing {
		return
	}
	if err := s.session.SpeechDiscarded(s.clock()); err != nil {
		s.logger.Warn("voice: speech discarded", "error", err)
		return
	}
	s.captureBargeIn = false
	s.bargeInConfig = ports.ArbiterConfig{}
	s.discardDomainEvents()
	s.emitState("")
	s.resetVADIfListening()
	s.settleSpeakingAfterBargeIn()
}

func (s *Service) handleSpeechSegment(p *capturePipeline, seg Segment) {
	if s.stopping || s.capture != p {
		return
	}
	if s.session.State() != domain.VoiceCapturing {
		return
	}
	domainSeg, err := domain.NewSpeechSegment(seg.Samples, segmentSampleRate, seg.StartedAt)
	if err != nil {
		s.logger.Warn("voice: invalid speech segment", "error", err)
		return
	}
	if err := s.session.SpeechEnded(domainSeg, s.clock()); err != nil {
		s.logger.Warn("voice: speech ended", "error", err)
		return
	}
	interrupting := s.captureBargeIn
	arbiterCfg := s.bargeInConfig
	s.captureBargeIn = false
	s.bargeInConfig = ports.ArbiterConfig{}
	s.discardDomainEvents()
	s.emitState("")
	s.startSTT(domainSeg, interrupting, arbiterCfg)
}

func (s *Service) resetVADIfListening() {
	if s.session.State() != domain.VoiceListening || s.capture == nil {
		return
	}
	if err := s.capture.resetVAD(); err != nil {
		s.logger.Warn("voice: reset vad on listening", "error", err)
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
		State:      s.session.State(),
		Available:  s.available,
		MicEnabled: s.session.MicEnabled(),
		Volume:     volume,
	}
	s.statusMu.Unlock()
}

func (s *Service) emitState(errMsg string) {
	s.syncStatus()
	event := VoiceStateEvent{
		State:          s.session.State(),
		SessionID:      string(s.session.ID()),
		ConversationID: s.conversationID,
		MicEnabled:     s.session.MicEnabled(),
		Error:          errMsg,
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

// enqueueEvent appends a presentation event. Memory holds the oldest prefix
// (up to 256 events); the spool holds the tail, and the total is capped at
// 1024. On overflow non-priority events are dropped first; priority events
// (voice state and terminal reply events) evict the oldest non-priority record
// or, if every record is priority, the oldest record overall.
func (s *Service) enqueueEvent(event any) {
	if s.sink == nil {
		return
	}
	s.eventMu.Lock()
	s.enqueueEventLocked(event)
	s.eventMu.Unlock()
	select {
	case s.eventWake <- struct{}{}:
	default:
	}
}

func (s *Service) enqueueEventLocked(event any) {
	if s.deps.Spool == nil {
		s.enqueueMemoryOnlyLocked(event)
		return
	}
	priority := isPriorityEvent(event)
	if len(s.eventQueue)+s.eventSpillCount >= maxEventQueueTotal {
		if !priority {
			s.dropEventLocked("queue full")
			return
		}
		if !s.makeRoomForPriorityLocked() {
			s.dropEventLocked("event spool unavailable")
			return
		}
	}
	s.appendEventLocked(event, priority)
}

// enqueueMemoryOnlyLocked preserves the memory-only behavior used when no
// spool is configured: a state event is evicted first, otherwise the oldest.
func (s *Service) enqueueMemoryOnlyLocked(event any) {
	if len(s.eventQueue) >= maxEventQueue {
		dropped := false
		for i, queued := range s.eventQueue {
			if _, ok := queued.(VoiceStateEvent); ok {
				s.removeMemoryAtLocked(i)
				dropped = true
				break
			}
		}
		if !dropped {
			s.eventQueue = s.eventQueue[1:]
		}
		s.dropEventLocked("queue full")
	}
	s.eventQueue = append(s.eventQueue, event)
}

func (s *Service) appendEventLocked(event any, priority bool) {
	if s.eventSpillCount > 0 && len(s.eventQueue) < maxEventQueue {
		s.topUpMemoryLocked()
	}
	if s.eventSpillCount == 0 && len(s.eventQueue) < maxEventQueue {
		s.eventQueue = append(s.eventQueue, event)
		return
	}
	payload, err := encodeVoiceEvent(event)
	if err != nil {
		s.logger.Warn("voice: encode spooled event", "error", err)
		s.dropEventLocked("event encode failed")
		return
	}
	if err := s.pushSpoolLocked(ports.EventRecord{Priority: priority, Payload: payload}); err != nil {
		s.warnSpool("voice: push event spool", err)
		s.dropEventLocked("event spool push failed")
		return
	}
	s.eventSpillCount++
}

// makeRoomForPriorityLocked frees one slot for a priority event. It reports
// false when the spool cannot be accessed to make room.
func (s *Service) makeRoomForPriorityLocked() bool {
	for i, event := range s.eventQueue {
		if isPriorityEvent(event) {
			continue
		}
		s.removeMemoryAtLocked(i)
		s.topUpMemoryLocked()
		s.dropEventLocked("evicted non-priority event")
		return true
	}
	if s.eventSpillCount > 0 {
		ctx, cancel := s.spoolContext()
		evicted, err := s.deps.Spool.EvictOldestNonPriority(ctx)
		cancel()
		if err != nil {
			s.warnSpool("voice: evict non-priority event spool", err)
			return false
		}
		if evicted {
			s.eventSpillCount--
			s.dropEventLocked("evicted non-priority spooled event")
			return true
		}
	}
	return s.dropOldestLocked()
}

// dropOldestLocked removes the oldest queued or spilled event and pulls the
// next spilled event into memory so ordering and capacity stay consistent.
func (s *Service) dropOldestLocked() bool {
	if len(s.eventQueue) > 0 {
		s.removeMemoryAtLocked(0)
		s.topUpMemoryLocked()
		s.dropEventLocked("evicted oldest event")
		return true
	}
	if s.eventSpillCount > 0 {
		ctx, cancel := s.spoolContext()
		_, ok, err := s.deps.Spool.Pop(ctx)
		cancel()
		if err != nil {
			s.warnSpool("voice: pop event spool", err)
			return false
		}
		if !ok {
			s.eventSpillCount = 0
			return false
		}
		s.eventSpillCount--
		s.dropEventLocked("evicted oldest spooled event")
		return true
	}
	return true
}

func (s *Service) removeMemoryAtLocked(index int) {
	copy(s.eventQueue[index:], s.eventQueue[index+1:])
	s.eventQueue[len(s.eventQueue)-1] = nil
	s.eventQueue = s.eventQueue[:len(s.eventQueue)-1]
}

// topUpMemoryLocked moves oldest spilled records into memory until memory is
// full or the spill is empty, preserving FIFO order.
func (s *Service) topUpMemoryLocked() {
	for len(s.eventQueue) < maxEventQueue && s.eventSpillCount > 0 {
		if !s.moveOneFromSpillLocked() {
			return
		}
	}
}

// moveOneFromSpillLocked moves the oldest spill record into memory. It
// reports false when the spool cannot be read; corrupt records are skipped.
func (s *Service) moveOneFromSpillLocked() bool {
	ctx, cancel := s.spoolContext()
	record, ok, err := s.deps.Spool.Pop(ctx)
	cancel()
	if err != nil {
		s.warnSpool("voice: pop event spool", err)
		return false
	}
	if !ok {
		s.eventSpillCount = 0
		return false
	}
	s.eventSpillCount--
	event, err := decodeVoiceEvent(record.Payload)
	if err != nil {
		s.logger.Warn("voice: decode spooled event", "error", err)
		s.dropEventLocked("invalid spooled event")
		return true
	}
	s.eventQueue = append(s.eventQueue, event)
	return true
}

func (s *Service) pushSpoolLocked(record ports.EventRecord) error {
	ctx, cancel := s.spoolContext()
	defer cancel()
	return s.deps.Spool.Push(ctx, record)
}

// spoolContext is rooted at Background so the final drain during shutdown can
// still read the spool after the service context is cancelled.
func (s *Service) spoolContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), eventSpoolTimeout)
}

func (s *Service) dropEventLocked(reason string) {
	dropped := s.eventDropped.Add(1)
	if dropped == 1 || dropped%100 == 0 {
		s.logger.Warn("voice: event dropped", "dropped", dropped, "reason", reason)
	}
}

func (s *Service) warnSpool(message string, err error) {
	errors := s.eventSpoolErrors.Add(1)
	if errors == 1 || errors%100 == 0 {
		s.logger.Warn(message, "error", err, "errors", errors)
	}
}

func (s *Service) runEvents() {
	defer s.wg.Done()
	for {
		s.drainEvents()
		select {
		case <-s.eventWake:
		case <-s.eventStop:
			s.drainEvents()
			return
		}
	}
}

// drainEvents delivers queued events in FIFO order, pulling spilled records
// into memory as slots free up. A spool read failure ends this pass instead of
// spinning; the next wake or the final shutdown drain retries.
func (s *Service) drainEvents() {
	for {
		s.eventMu.Lock()
		if len(s.eventQueue) == 0 && s.eventSpillCount > 0 {
			s.topUpMemoryLocked()
		}
		if len(s.eventQueue) == 0 {
			s.eventQueue = nil
			s.eventMu.Unlock()
			return
		}
		event := s.eventQueue[0]
		s.eventQueue[0] = nil
		s.eventQueue = s.eventQueue[1:]
		if len(s.eventQueue) < maxEventQueue && s.eventSpillCount > 0 {
			s.topUpMemoryLocked()
		}
		s.eventMu.Unlock()
		s.deliverEvent(event)
	}
}

func (s *Service) deliverEvent(event any) {
	if s.sink == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("voice: event sink panic", "panic", recovered)
		}
	}()
	switch ev := event.(type) {
	case VoiceStateEvent:
		s.sink.VoiceState(ev)
	case VoiceTranscriptEvent:
		s.sink.VoiceTranscript(ev)
	case VoiceConversationCreatedEvent:
		s.sink.VoiceConversationCreated(ev)
	case VoiceInterruptionEvent:
		s.sink.VoiceInterruption(ev)
	case VoiceReplyDeltaEvent:
		s.sink.VoiceReplyDelta(ev)
	case VoiceReplyDoneEvent:
		s.sink.VoiceReplyDone(ev)
	case VoiceReplyFailedEvent:
		s.sink.VoiceReplyFailed(ev)
	case VoiceReplyCancelledEvent:
		s.sink.VoiceReplyCancelled(ev)
	}
}

func (s *Service) stopLoop() {
	if s.stopping {
		return
	}
	s.stopping = true
	s.loopStopping = true
	if s.pendingEnableNew && s.pendingEnable != nil {
		s.pendingEnable()
	}
	s.enableToken++
	s.pendingEnableNew = false
	if s.capture != nil {
		s.capture.close()
		s.capture = nil
	}
	if s.attempt != nil {
		s.attempt.cancel()
		s.attempt = nil
	}
	s.cancelTurn()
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
	close(s.eventStop)
	close(s.stopped)
}
