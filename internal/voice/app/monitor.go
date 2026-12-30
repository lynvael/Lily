package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const (
	monitorCaptureSampleRate = 16000
	monitorCaptureChannels   = 1
	micLevelFloorDb          = -60.0
	micLevelRmsFloor         = 1e-7
	micLevelAttack           = 0.6
	micLevelRelease          = 0.15
	inputDbfsFloor           = -80.0
)

// micLevelFeed is shared between a capture or monitor reader and its level
// publisher. level is the latest pre-cancellation normalized level; input
// state accumulates the highest final-input frame RMS and its signal source
// since the previous tick.
type micLevelFeed struct {
	level atomic.Uint64

	mu         sync.Mutex
	maxRms     float64
	hasSamples bool
	processed  bool
}

func newMicLevelFeed() *micLevelFeed {
	return &micLevelFeed{}
}

func (f *micLevelFeed) setLevelFromSamples(samples []float32) {
	f.level.Store(math.Float64bits(micLevelFromSamples(samples)))
}

func (f *micLevelFeed) observeInputSamples(samples []float32, processed bool) {
	rms, _ := segmentLevel(samples)
	f.mu.Lock()
	if !f.hasSamples || rms > f.maxRms {
		f.maxRms = rms
		f.processed = processed
		f.hasSamples = true
	}
	f.mu.Unlock()
}

func (f *micLevelFeed) tick() (level float64, inputDbfs *float64, processed bool) {
	level = math.Float64frombits(f.level.Load())
	f.mu.Lock()
	if f.hasSamples {
		db := inputDbfsFromRMS(f.maxRms)
		inputDbfs = &db
		processed = f.processed
		f.maxRms = 0
		f.hasSamples = false
		f.processed = false
	}
	f.mu.Unlock()
	return level, inputDbfs, processed
}

func inputDbfsFromRMS(rms float64) float64 {
	if rms <= 0 || math.IsNaN(rms) {
		return inputDbfsFloor
	}
	db := 20 * math.Log10(rms)
	if db < inputDbfsFloor {
		return inputDbfsFloor
	}
	if db > 0 {
		return 0
	}
	return db
}

type micMonitorMode int

const (
	micMonitorOwn micMonitorMode = iota + 1
	micMonitorTap
)

type micLevelPublisher struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (p *micLevelPublisher) stop() {
	if p == nil {
		return
	}
	p.cancel()
	<-p.done
}

func (s *Service) startMicLevelPublisher(feed *micLevelFeed) *micLevelPublisher {
	ctx, cancel := context.WithCancel(s.ctx)
	pub := &micLevelPublisher{cancel: cancel, done: make(chan struct{})}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(pub.done)
		s.runMicLevelTicker(ctx, feed)
	}()
	return pub
}

// micMonitorRun is one active monitor instance. In own mode it owns a capture
// stream, a level publisher and the stream reader; in tap mode it only records
// the selected device while the capture pipeline publishes levels.
type micMonitorRun struct {
	deviceID string
	mode     micMonitorMode
	ctx      context.Context
	cancel   context.CancelFunc
	stream   ports.CaptureStream
	level    *micLevelFeed
	pub      *micLevelPublisher
	wg       sync.WaitGroup
}

func (r *micMonitorRun) stop() {
	if r.pub != nil {
		r.pub.stop()
		r.pub = nil
	}
	if r.cancel != nil {
		r.cancel()
	}
	if r.stream != nil {
		_ = r.stream.Close()
	}
	r.wg.Wait()
}

// micMonitorState is loop-owned monitor bookkeeping. token invalidates an
// in-flight own-stream open superseded by a later Start, Stop or service stop.
type micMonitorState struct {
	deviceID   string
	token      uint64
	run        *micMonitorRun
	pending    bool
	openCancel context.CancelFunc
}

// StartMicMonitor starts or replaces the microphone level monitor on deviceID
// (empty = system default). It returns once the monitor is ready; superseded
// starts return ErrMonitorSuperseded.
func (s *Service) StartMicMonitor(ctx context.Context, deviceID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.available {
		return ErrUnavailable
	}
	result := make(chan error, 1)
	if !s.post(ctx, func() { s.handleStartMicMonitor(ctx, deviceID, result) }) {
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

// StopMicMonitor stops the microphone level monitor and emits a final zero
// level. It is idempotent.
func (s *Service) StopMicMonitor(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.runSync(ctx, s.handleStopMicMonitor) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return nil
	}
	return nil
}

func (s *Service) handleStartMicMonitor(ctx context.Context, deviceID string, result chan<- error) {
	if s.stopping {
		result <- ErrStopped
		return
	}
	if err := s.requireMicrophoneEnabled(); err != nil {
		s.reconcileMicrophoneDisabled()
		result <- err
		return
	}
	s.stopMonitor(false)
	state := &micMonitorState{deviceID: deviceID}
	s.monitor = state
	if s.micTapsCapture() {
		s.startMonitorTap(state)
		result <- nil
		return
	}
	s.beginMonitorOpen(ctx, state, func(err error) { result <- err })
}

func (s *Service) handleStopMicMonitor() {
	s.stopMonitor(true)
}

// micTapsCapture reports whether an active capture pipeline can supply the
// monitor level instead of a second capture stream.
func (s *Service) micTapsCapture() bool {
	return s.capture != nil && s.session.MicEnabled()
}

// hasLevelSource reports whether a capture publisher, a standalone monitor
// publisher/stream or a pending monitor open remains as a level source. A tap
// marker (no publisher or stream) is not a source by itself.
func (s *Service) hasLevelSource() bool {
	if s.capture != nil && s.capture.levelPub != nil {
		return true
	}
	state := s.monitor
	if state == nil {
		return false
	}
	if state.pending {
		return true
	}
	run := state.run
	if run == nil {
		return false
	}
	if run.mode == micMonitorOwn {
		return run.pub != nil || run.stream != nil
	}
	return false
}

// beginMonitorOpen opens the monitor's own capture stream off the loop and
// completes back on the loop. onComplete is invoked exactly once with the open
// result; a nil error leaves the own run active.
func (s *Service) beginMonitorOpen(
	parent context.Context,
	state *micMonitorState,
	onComplete func(error),
) {
	if state.pending && state.openCancel != nil {
		state.openCancel()
	}
	state.token++
	token := state.token
	state.pending = true
	openCtx, cancel := context.WithCancel(parent)
	stopService := context.AfterFunc(s.ctx, cancel)
	state.openCancel = cancel
	deviceID := state.deviceID

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer stopService()
		defer cancel()
		stream, err := s.openMonitorCapture(openCtx, deviceID)
		if !s.post(s.ctx, func() {
			s.completeMonitorOpen(parent, state, token, stream, err, onComplete)
		}) {
			if stream != nil {
				_ = stream.Close()
			}
			// The service gate is closed: always report ErrStopped so
			// callbacks drop it instead of touching the sink during teardown.
			onComplete(ErrStopped)
		}
	}()
}

func (s *Service) completeMonitorOpen(
	parent context.Context,
	state *micMonitorState,
	token uint64,
	stream ports.CaptureStream,
	openErr error,
	onComplete func(error),
) {
	current := s.monitor == state && state.token == token
	if current {
		state.pending = false
		state.openCancel = nil
	}
	if !current {
		if stream != nil {
			_ = stream.Close()
		}
		onComplete(ErrMonitorSuperseded)
		return
	}
	if s.stopping {
		if stream != nil {
			_ = stream.Close()
		}
		onComplete(ErrStopped)
		return
	}
	if err := parent.Err(); err != nil {
		// The caller gave up while the open was in flight: do not start a
		// monitor the caller already reported as failed.
		if stream != nil {
			_ = stream.Close()
		}
		if state.run == nil {
			s.monitor = nil
		}
		onComplete(err)
		return
	}
	if openErr != nil {
		if state.run == nil {
			s.monitor = nil
		}
		onComplete(openErr)
		return
	}
	if s.micTapsCapture() {
		// The mic was enabled while the monitor stream was opening.
		_ = stream.Close()
		s.startMonitorTap(state)
		onComplete(nil)
		return
	}
	s.startMonitorOwn(state, stream)
	onComplete(nil)
}

// openMonitorCapture opens an independent capture stream for the monitor when
// the mic pipeline is not running; AEC is not involved.
func (s *Service) openMonitorCapture(ctx context.Context, deviceID string) (ports.CaptureStream, error) {
	stream, err := s.deps.AudioInput.OpenCapture(ctx, ports.CaptureRequest{
		SampleRate: monitorCaptureSampleRate,
		Channels:   monitorCaptureChannels,
		DeviceID:   deviceID,
	})
	if err != nil {
		return nil, fmt.Errorf("voice: open monitor capture device %q: %w", deviceID, err)
	}
	return stream, nil
}

func (s *Service) startMonitorOwn(state *micMonitorState, stream ports.CaptureStream) {
	if s.captureLevelPublisher() != nil {
		// A capture publisher must stop before an own-stream publisher starts.
		s.stopCaptureLevelPublisher()
	}
	runCtx, cancel := context.WithCancel(s.ctx)
	run := &micMonitorRun{
		deviceID: state.deviceID,
		mode:     micMonitorOwn,
		ctx:      runCtx,
		cancel:   cancel,
		stream:   stream,
		level:    newMicLevelFeed(),
	}
	run.pub = s.startMicLevelPublisher(run.level)
	state.run = run

	run.wg.Add(1)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer run.wg.Done()
		s.runMonitorReader(run, stream, state)
	}()
}

func (s *Service) startMonitorTap(state *micMonitorState) {
	runCtx, cancel := context.WithCancel(s.ctx)
	run := &micMonitorRun{
		deviceID: state.deviceID,
		mode:     micMonitorTap,
		ctx:      runCtx,
		cancel:   cancel,
	}
	state.run = run
}

func (s *Service) runMonitorReader(
	run *micMonitorRun,
	stream ports.CaptureStream,
	state *micMonitorState,
) {
	for {
		frame, err := stream.Read(run.ctx)
		if err != nil {
			if run.ctx.Err() == nil {
				s.logger.Warn("voice: monitor capture read failed", "error", err)
				_ = s.post(s.ctx, func() { s.handleMonitorReadError(state, run, err) })
			}
			return
		}
		if len(frame.Samples) == 0 {
			continue
		}
		run.level.setLevelFromSamples(frame.Samples)
		run.level.observeInputSamples(frame.Samples, false)
	}
}

// handleMonitorReadError ends the monitor after a read failure. The run
// identity check keeps a late error from a stream that was already replaced
// (own→tap on EnableMic, or a new Start) from stopping the current run.
func (s *Service) handleMonitorReadError(state *micMonitorState, run *micMonitorRun, err error) {
	if s.stopping || s.monitor != state || state.run != run {
		return
	}
	state.run = nil
	s.monitor = nil
	if run != nil {
		run.stop()
	}
	s.emitMicLevel(VoiceMicLevelEvent{Error: microphoneUnavailable(err)})
}

func (s *Service) runMicLevelTicker(ctx context.Context, feed *micLevelFeed) {
	ticker := time.NewTicker(s.cfg.micLevelInterval)
	defer ticker.Stop()
	smoothed := 0.0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			raw, inputDbfs, processed := feed.tick()
			smoothed = micLevelSmooth(smoothed, raw)
			s.emitMicLevel(VoiceMicLevelEvent{
				Level:     smoothed,
				InputDbfs: inputDbfs,
				Processed: processed,
			})
		}
	}
}

// onMicEnabled hands an active monitor over to tapping the capture pipeline:
// its own stream is closed so only one capture stream stays open.
func (s *Service) onMicEnabled() {
	state := s.monitor
	if state == nil {
		return
	}
	if state.pending {
		state.token++
		state.pending = false
		if state.openCancel != nil {
			state.openCancel()
			state.openCancel = nil
		}
	}
	if state.run != nil {
		if state.run.mode == micMonitorTap {
			return
		}
		run := state.run
		state.run = nil
		run.stop()
	}
	if s.micTapsCapture() {
		s.startMonitorTap(state)
	}
}

// onMicDisabled reopens the monitor's own stream on its stored device after
// the capture pipeline it was tapping is closed. A disabled microphone
// preference prevents the reopen.
func (s *Service) onMicDisabled() {
	state := s.monitor
	if state == nil || state.run == nil || state.run.mode != micMonitorTap {
		return
	}
	if enabled, err := s.readMicrophoneEnabled(); err != nil || !enabled {
		if err != nil {
			s.logger.Warn("voice: read microphone preference, not reopening monitor", "error", err)
		}
		s.stopMonitor(false)
		return
	}
	run := state.run
	state.run = nil
	run.stop()
	s.beginMonitorOpen(context.Background(), state, func(err error) {
		if err == nil || errors.Is(err, ErrMonitorSuperseded) || errors.Is(err, ErrStopped) {
			return
		}
		s.emitMicLevel(VoiceMicLevelEvent{Error: microphoneUnavailable(err)})
	})
}

// stopMonitor stops the active monitor and waits for its goroutines. emitFinal
// sends a final zero level when no capture feed remains active.
func (s *Service) stopMonitor(emitFinal bool) {
	state := s.monitor
	if state == nil {
		return
	}
	s.monitor = nil
	state.token++
	if state.pending && state.openCancel != nil {
		state.openCancel()
	}
	state.pending = false
	state.openCancel = nil
	if run := state.run; run != nil {
		state.run = nil
		run.stop()
	}
	if emitFinal && !s.micTapsCapture() {
		s.emitMicLevel(VoiceMicLevelEvent{Level: 0})
	}
}

// emitMicLevel delivers an ephemeral level sample directly to the sink,
// bypassing the event buffer, spool and replay queue.
func (s *Service) emitMicLevel(event VoiceMicLevelEvent) {
	if s.micSink == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("voice: mic level sink panic", "panic", recovered)
		}
	}()
	s.micSink.VoiceMicLevel(event)
}

// micLevelFromSamples converts frame samples into a normalized RMS level in
// [0,1]: RMS → dBFS (floor 1e-7) → clamp [-60, 0] dB → (db + 60) / 60.
func micLevelFromSamples(samples []float32) float64 {
	rms, _ := segmentLevel(samples)
	if rms < micLevelRmsFloor {
		rms = micLevelRmsFloor
	}
	db := 20 * math.Log10(rms)
	if db < micLevelFloorDb {
		db = micLevelFloorDb
	}
	if db > 0 {
		db = 0
	}
	return (db - micLevelFloorDb) / -micLevelFloorDb
}

// micLevelSmooth applies a simple attack/release envelope: fast rise, slower
// fall, so the meter reacts quickly to speech without flicker.
func micLevelSmooth(prev, raw float64) float64 {
	factor := micLevelRelease
	if raw > prev {
		factor = micLevelAttack
	}
	next := prev + (raw-prev)*factor
	return math.Max(0, math.Min(1, next))
}
