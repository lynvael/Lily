package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// enableState tracks one in-flight microphone open. It is command-loop owned;
// token invalidates completion of a superseded open and pending reports that an
// open is still expected.
type enableState struct {
	token   uint64
	pending bool
	cancel  context.CancelFunc
}

type micIntentClaim struct {
	accepted bool
	err      error
}

// SetMicIntent applies a sequenced microphone intent. A positive sequence
// orders concurrent callers: the highest sequence accepted on the command loop
// wins, and older pending opens or in-flight validations are invalidated even
// when the newer intent later fails validation. An empty conversationID turns
// the microphone off. The boolean reports whether this intent was applied;
// stale or superseded intents return (false, nil). Validation and capture
// errors are returned as errors.
func (s *Service) SetMicIntent(ctx context.Context, sequence int64, conversationID string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sequence <= 0 {
		return false, ErrInvalidMicSequence
	}
	claim := make(chan micIntentClaim, 1)
	if !s.post(ctx, func() {
		accepted, err := s.claimMicIntent(sequence, conversationID)
		claim <- micIntentClaim{accepted: accepted, err: err}
	}) {
		return false, ErrStopped
	}
	var claimed micIntentClaim
	select {
	case claimed = <-claim:
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.stopped:
		return false, ErrStopped
	}
	if claimed.err != nil {
		return false, claimed.err
	}
	if !claimed.accepted {
		return false, nil
	}
	if conversationID == "" {
		return true, nil
	}
	if err := s.validateMicConversation(ctx, conversationID); err != nil {
		return false, err
	}
	result := make(chan error, 1)
	if !s.post(ctx, func() {
		if s.stopping {
			result <- ErrStopped
			return
		}
		if s.intentSeq != sequence {
			result <- ErrEnableSuperseded
			return
		}
		s.handleEnableMic(ctx, conversationID, result)
	}) {
		return false, ErrStopped
	}
	select {
	case err := <-result:
		if err == nil {
			return true, nil
		}
		if errors.Is(err, ErrEnableSuperseded) {
			return false, nil
		}
		return false, err
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.stopped:
		return false, ErrStopped
	}
}

// claimMicIntent runs on the command loop. Accepting a newer sequence fences
// every earlier validation and cancels any pending capture open before any
// slow validation or device work starts.
func (s *Service) claimMicIntent(sequence int64, conversationID string) (bool, error) {
	if s.stopping {
		return false, ErrStopped
	}
	if sequence <= s.intentSeq {
		return false, nil
	}
	s.intentSeq = sequence
	if conversationID == "" {
		s.disableMic("")
		return true, nil
	}
	s.supersedePendingOpen()
	if err := s.requireMicrophoneEnabled(); err != nil {
		s.reconcileMicrophoneDisabled()
		return false, err
	}
	return true, nil
}

func (s *Service) validateMicConversation(ctx context.Context, conversationID string) error {
	if strings.TrimSpace(conversationID) == "" {
		return ErrInvalidConversationID
	}
	if !s.available {
		return ErrUnavailable
	}
	if _, err := s.deps.Conversations.Messages(ctx, conversationID, 0); err != nil {
		return fmt.Errorf("voice: enable mic: conversation %s: %w", conversationID, err)
	}
	return nil
}

func (s *Service) supersedePendingOpen() {
	if !s.enable.pending {
		return
	}
	if s.enable.cancel != nil {
		s.enable.cancel()
	}
	s.enable.token++
	s.enable.pending = false
	s.enable.cancel = nil
}

func (s *Service) handleEnableMic(ctx context.Context, conversationID string, result chan<- error) {
	if s.stopping {
		result <- ErrStopped
		return
	}
	if err := s.requireMicrophoneEnabled(); err != nil {
		s.reconcileMicrophoneDisabled()
		result <- err
		return
	}
	if s.session.MicEnabled() {
		if s.conversationID == conversationID {
			result <- nil
			return
		}
		s.conversationID = conversationID
		s.flushPendingUsages(s.pending)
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
	if s.enable.pending {
		s.supersedePendingOpen()
	}
	s.enable.token++
	token := s.enable.token
	s.enable.pending = true
	openCtx, cancel := context.WithCancel(ctx)
	stopService := context.AfterFunc(s.ctx, cancel)
	s.enable.cancel = cancel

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
	deviceID, err := s.deps.Preferences.AudioInputDevice(ctx)
	if err != nil {
		s.logger.Warn("voice: read audio input device preference, using default", "error", err)
		deviceID = ""
	}
	// AEC captures at 48 kHz mono; without it zero values request the
	// adapter's default (16 kHz mono). The actual rate and channels are always
	// read from CaptureStream.Info(). No fallback: an open error propagates so
	// the app never silently records from another microphone.
	request := ports.CaptureRequest{DeviceID: deviceID}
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
	current := token == s.enable.token
	if current {
		s.enable.pending = false
		s.enable.cancel = nil
	}
	if !current || s.stopping {
		opened.close()
		if s.stopping {
			result <- ErrStopped
		} else {
			result <- ErrEnableSuperseded
		}
		return
	}
	if err := s.requireMicrophoneEnabled(); err != nil {
		opened.close()
		s.reconcileMicrophoneDisabled()
		result <- err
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
	// Reset the tapped level so a new session's monitor does not show the
	// previous session's last value for one tick.
	s.captureLevelBits.Store(0)
	s.captureBargeIn = false
	s.interruptionPreparation = nil
	pipeline.readerDone = make(chan struct{})
	s.wg.Add(2)
	go s.runCaptureReader(pipeline, opened.resampler)
	go s.runCaptureProcessor(pipeline)
	s.onMicEnabled()
	pipeline.levelPub = s.startMicLevelPublisher(&s.captureLevelBits)
	s.discardDomainEvents()
	s.emitState("")
	result <- nil
}

func (s *Service) handleDisableMic() {
	s.disableMic("")
}

// disableMic closes microphone capture, optionally reporting errMsg through
// the final voice.state event, and hands the monitor back to its own stream.
func (s *Service) disableMic(errMsg string) {
	if s.enable.pending {
		s.supersedePendingOpen()
	}
	if !s.session.MicEnabled() {
		return
	}
	hadCapture := s.capture != nil
	if s.capture != nil {
		s.stopCaptureLevelPublisher()
		pipeline := s.capture
		s.capture = nil
		pipeline.close()
		s.captureLevelBits.Store(0)
		if !pipeline.waitReader(2 * time.Second) {
			s.logger.Warn("voice: capture reader did not stop in time")
		}
	}
	s.flushPendingUsages(s.pending)
	s.pending = nil
	if s.attempt != nil {
		s.attempt.cancel()
		s.attempt.sttUsage.release(s, "")
		s.attempt = nil
	}
	if err := s.session.DisableMic(s.clock()); err != nil {
		s.logger.Warn("voice: disable mic", "error", err)
	}
	s.captureBargeIn = false
	s.interruptionPreparation = nil
	s.discardDomainEvents()
	if !s.normalizeSuppressedSpeaking(errMsg) {
		s.emitState(errMsg)
		s.settleSpeakingAfterBargeIn()
	}
	if s.monitor != nil {
		s.onMicDisabled()
	}
	if hadCapture && !s.hasLevelSource() {
		s.emitMicLevel(VoiceMicLevelEvent{Level: 0})
	}
}

func (s *Service) captureLevelPublisher() *micLevelPublisher {
	if s.capture == nil {
		return nil
	}
	return s.capture.levelPub
}

func (s *Service) stopCaptureLevelPublisher() {
	if s.capture == nil || s.capture.levelPub == nil {
		return
	}
	s.capture.levelPub.stop()
	s.capture.levelPub = nil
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
	levelPub   *micLevelPublisher

	mu     sync.Mutex
	closed bool
}

func (p *capturePipeline) processFrame(ctx context.Context, frame *audio.Frame) (ProcessResult, float64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ProcessResult{}, 0, context.Canceled
	}
	prob, err := p.detector.ProcessFrame(ctx, frame[:])
	if err != nil {
		return ProcessResult{}, 0, err
	}
	return p.segmenter.Process(frame[:], prob), prob, nil
}

func segmentLevel(samples []float32) (rms, peak float64) {
	if len(samples) == 0 {
		return 0, 0
	}
	var sum float64
	for _, v := range samples {
		f := float64(v)
		if f < 0 {
			f = -f
		}
		if f > peak {
			peak = f
		}
		sum += f * f
	}
	return math.Sqrt(sum / float64(len(samples))), peak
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
				_ = s.post(s.ctx, func() { s.handleCaptureReadError(p, err) })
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
		// Measured after downmix and before AEC so the level monitor shows the
		// raw device signal even while echo cancellation suppresses it.
		s.captureLevelBits.Store(math.Float64bits(micLevelFromSamples(mono)))
		if stage != nil {
			if stage.processDeviceFrame(mono) {
				stage = nil
			}
			continue
		}
		sink.write(mono)
	}
}

// handleCaptureReadError turns off the microphone after a capture read failure
// (for example a device unplugged) so the UI does not stay in a dead listening
// state, and reports the failure in the voice.state error.
func (s *Service) handleCaptureReadError(p *capturePipeline, err error) {
	if s.stopping || s.capture != p {
		return
	}
	s.disableMic(microphoneUnavailable(err))
}

func microphoneUnavailable(err error) string {
	return "microphone is unavailable: " + err.Error()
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
		res, prob, err := p.processFrame(p.ctx, &frame)
		if err != nil {
			if p.ctx.Err() != nil {
				return
			}
			s.logger.Warn("voice: process vad frame", "error", err)
			continue
		}
		if res.SpeechStarted {
			s.logger.Debug("voice: vad speech started",
				"vad_prob", prob,
				"state", string(state),
				"barge_in", bargeIn,
			)
			allowedBargeIn := bargeIn
			if !s.postWait(p.ctx, func() { s.handleSpeechStarted(p, allowedBargeIn) }) && p.ctx.Err() != nil {
				return
			}
		}
		if res.Discarded {
			s.logger.Debug("voice: vad speech discarded",
				"vad_prob", prob,
				"state", string(state),
			)
			if !s.postWait(p.ctx, func() { s.handleSpeechDiscarded(p) }) && p.ctx.Err() != nil {
				return
			}
		}
		for _, seg := range res.Segments {
			seg := seg
			rms, peak := segmentLevel(seg.Samples)
			s.logger.Debug("voice: vad segment",
				"vad_prob", prob,
				"duration_ms", samplesDuration(int64(len(seg.Samples))).Milliseconds(),
				"rms", rms,
				"peak", peak,
				"started_at_ms", seg.StartedAt.Milliseconds(),
				"state", string(state),
				"barge_in", bargeIn,
			)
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
		s.interruptionPreparation = nil
	case domain.VoiceSpeaking:
		if !allowBargeIn {
			s.logger.Debug("voice: barge-in speech ignored", "reason", "barge-in disabled")
			return
		}
		if s.turn == nil || s.turn.playback == nil {
			// No active turn/playback (for example the gap between a retort
			// decision and its playback): do not enter a barge-in capture.
			s.logger.Debug("voice: barge-in speech ignored", "reason", "no active playback")
			return
		}
		if err := s.session.Interrupted(s.clock()); err != nil {
			s.logger.Warn("voice: barge-in interrupted", "error", err)
			return
		}
		preparation, err := s.deps.Interruptions.Prepare(s.ctx)
		if err != nil {
			s.logger.Warn("voice: read arbiter config", "error", err)
			preparation = nil
		}
		s.captureBargeIn = true
		s.interruptionPreparation = preparation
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
	s.interruptionPreparation = nil
	s.discardDomainEvents()
	if !s.normalizeSuppressedSpeaking("") {
		s.emitState("")
		s.resetVADIfListening()
		s.settleSpeakingAfterBargeIn()
	}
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
	preparation := s.interruptionPreparation
	s.captureBargeIn = false
	s.interruptionPreparation = nil
	s.discardDomainEvents()
	s.emitState("")
	s.startSTT(domainSeg, interrupting, preparation)
}

func (s *Service) resetVADIfListening() {
	if s.session.State() != domain.VoiceListening || s.capture == nil {
		return
	}
	if err := s.capture.resetVAD(); err != nil {
		s.logger.Warn("voice: reset vad on listening", "error", err)
	}
}
