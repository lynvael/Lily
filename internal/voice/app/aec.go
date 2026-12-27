package app

import (
	"time"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// playbackReference maps the current playback stream format to the session's
// reference ring. Playback stream opens publish a new generation so the
// capture reader rebuilds its ReferenceReader from stream.Info().
type playbackReference struct {
	ring       *audio.ReferenceRing
	info       ports.PlaybackInfo
	generation uint64
}

// publishReferenceFormat records the negotiated format of a playback stream
// opened against ring. It is called from the playback worker goroutine.
func (s *Service) publishReferenceFormat(ring *audio.ReferenceRing, info ports.PlaybackInfo) {
	if ring == nil || s.referenceRing.Load() != ring {
		return
	}
	generation := s.referenceGen.Add(1)
	entry := &playbackReference{ring: ring, info: info, generation: generation}
	s.referenceFormat.Store(entry)
	if s.referenceRing.Load() != ring {
		// releaseReferenceRing raced with this publish; drop the stale entry.
		s.referenceFormat.CompareAndSwap(entry, nil)
	}
}

// releaseReferenceRing detaches ring from future playback taps and clears the
// format mapping if it belongs to ring.
func (s *Service) releaseReferenceRing(ring *audio.ReferenceRing) {
	if ring == nil {
		return
	}
	s.referenceRing.CompareAndSwap(ring, nil)
	for {
		current := s.referenceFormat.Load()
		if current == nil || current.ring != ring {
			return
		}
		if s.referenceFormat.CompareAndSwap(current, nil) {
			return
		}
	}
}

// captureFramer converts mono samples at its resampler's input rate to 16 kHz
// frames and pushes them to the bounded capture frame channel. Reuses its
// scratch buffers between calls; only the reader goroutine uses it.
type captureFramer struct {
	s         *Service
	p         *capturePipeline
	resampler *audio.Resampler
	framer    *audio.Framer
	resampled []float32
	frames    []audio.Frame
}

func newCaptureFramer(s *Service, p *capturePipeline, resampler *audio.Resampler) *captureFramer {
	return &captureFramer{s: s, p: p, resampler: resampler, framer: audio.NewFramer()}
}

func (c *captureFramer) setResampler(resampler *audio.Resampler) {
	c.resampler = resampler
}

func (c *captureFramer) write(mono []float32) {
	c.resampled = c.resampler.Process(c.resampled[:0], mono)
	c.frames = c.framer.Write(c.frames[:0], c.resampled)
	for i := range c.frames {
		select {
		case c.p.frames <- c.frames[i]:
		default:
			dropped := c.p.dropped.Add(1)
			if dropped == 1 || dropped%100 == 0 {
				c.s.logger.Warn("voice: capture buffer full, frame dropped", "dropped", dropped)
			}
		}
	}
}

// suppressionPollFrames polls the suppression preference every 10 echo frames
// (~100 ms at 10 ms frames) on the capture reader goroutine.
const (
	suppressionPollFrames  = 10
	aecStatsIntervalFrames = 100
)

// captureEchoStage runs on the capture-reader goroutine and owns the echo
// canceller: it feeds the raw reference from the session ring, cancels echo on
// 480-sample 48 kHz frames and forwards the cleaned stream to the shared
// captureFramer. No other goroutine calls the canceller.
type captureEchoStage struct {
	s               *Service
	p               *capturePipeline
	sink            *captureFramer
	bypassResampler *audio.Resampler

	canceller ports.EchoCanceller
	ring      *audio.ReferenceRing
	up        *audio.Resampler // capture rate -> 48 kHz; nil when already 48 kHz
	upBuf     []float32
	upTail    []float32
	frameBuf  [ports.EchoFrameSize]float32
	orig      [ports.EchoFrameSize]float32
	ref       [ports.EchoFrameSize]float32
	frameFill int

	reader          *audio.ReferenceReader
	readerRing      *audio.ReferenceRing
	readerGen       uint64
	readerErrLogged bool

	// resetTried records whether the current failing frame already consumed
	// its single Reset; cleared after a successfully processed frame so each
	// new failure gets one reset before bypassing.
	resetTried bool
	bypassed   bool
	closed     bool

	statsFrames      int
	lastCalibrated   bool
	lastRealignments int

	suppression          ports.NoiseSuppression
	suppressionFrames    int
	suppressionErrLogged bool

	gate echoGate
}

func (s *Service) newEchoStage(p *capturePipeline, sink *captureFramer, bypassResampler *audio.Resampler) *captureEchoStage {
	suppression := ports.NoiseSuppression{
		Enabled: ports.DefaultNoiseSuppressionEnabled,
		Db:      ports.DefaultNoiseSuppressionDb,
	}
	suppressionErrLogged := false
	pref, err := s.deps.Preferences.NoiseSuppression(p.ctx)
	if err != nil {
		suppressionErrLogged = true
		if p.ctx.Err() == nil {
			s.logger.Warn("voice: read noise suppression preference", "error", err)
		}
	} else {
		suppression = pref
	}
	canceller, err := s.deps.Echo.New(p.ctx, ports.EchoOptions{
		Suppression: &suppression,
		Evidence:    s.cfg.echoGate.active(),
	})
	if err != nil {
		if p.ctx.Err() == nil {
			s.logger.Warn("voice: echo canceller unavailable, continuing without aec", "error", err)
		}
		s.releaseReferenceRing(p.ring)
		return nil
	}
	fail := func(reason string, err error) *captureEchoStage {
		if p.ctx.Err() == nil {
			s.logger.Warn(reason, "error", err)
		}
		canceller.Close()
		s.releaseReferenceRing(p.ring)
		return nil
	}
	resampler48, err := audio.NewResampler(ports.EchoSampleRate, audio.FrameRate)
	if err != nil {
		return fail("voice: aec output resampler, continuing without aec", err)
	}
	stage := &captureEchoStage{
		s:                    s,
		p:                    p,
		sink:                 sink,
		bypassResampler:      bypassResampler,
		canceller:            canceller,
		ring:                 p.ring,
		suppression:          suppression,
		suppressionErrLogged: suppressionErrLogged,
		gate:                 newEchoGate(s.cfg.echoGate),
	}
	if p.info.SampleRate != ports.EchoSampleRate {
		stage.up, err = audio.NewResampler(p.info.SampleRate, ports.EchoSampleRate)
		if err != nil {
			return fail("voice: aec capture resampler, continuing without aec", err)
		}
	}
	sink.setResampler(resampler48)
	s.logger.Debug("voice: aec enabled",
		"capture_rate", p.info.SampleRate,
		"capture_channels", p.info.Channels,
		"suppression_enabled", suppression.Enabled,
		"suppression_db", suppression.Db,
	)
	if stage.gate.active() {
		s.logger.Debug("voice: aec gate configured",
			"mode", stage.gate.cfg.Mode.String(),
			"shadow_only", true,
			"threshold", stage.gate.cfg.CoherenceThreshold,
			"release_threshold", stage.gate.cfg.CoherenceReleaseThreshold,
			"silence_floor", stage.gate.cfg.SilenceFloorRMS,
			"onset_frames", stage.gate.cfg.OnsetFrames,
			"hold_frames", stage.gate.cfg.HoldFrames,
		)
	}
	return stage
}

// processDeviceFrame feeds one downmixed device frame at the capture rate
// through the echo stage. It returns true when the stage bypassed itself
// (runtime processing failure); the caller then uses the bypass path for the
// following device frames. The current frame's remaining samples are passed
// through raw so no audio is lost.
func (st *captureEchoStage) processDeviceFrame(mono []float32) bool {
	input := mono
	if st.up != nil {
		st.upBuf = st.up.Process(st.upBuf[:0], mono)
		input = st.upBuf
	}
	for _, sample := range input {
		st.frameBuf[st.frameFill] = sample
		st.frameFill++
		if st.frameFill < ports.EchoFrameSize {
			continue
		}
		st.frameFill = 0
		if !st.bypassed {
			st.processEchoFrame()
		}
		st.sink.write(st.frameBuf[:])
	}
	if st.bypassed {
		st.flushBypassRemainder()
		st.sink.setResampler(st.bypassResampler)
		return true
	}
	return false
}

// flushBypassRemainder flushes the partial 48 kHz frame and the capture-rate
// resampler tail as raw audio through the current 48 kHz sink before switching
// to bypass, so a mid-device-frame bypass does not drop those samples.
func (st *captureEchoStage) flushBypassRemainder() {
	if st.frameFill > 0 {
		st.sink.write(st.frameBuf[:st.frameFill])
		st.frameFill = 0
	}
	if st.up != nil {
		st.upTail = st.up.Flush(st.upTail[:0])
		if len(st.upTail) > 0 {
			st.sink.write(st.upTail)
		}
	}
}

func (st *captureEchoStage) processEchoFrame() {
	st.refreshReader()
	var refContinuous bool
	if st.reader != nil {
		status := st.reader.ReadWithStatus(st.ref[:])
		refContinuous = !status.Discontinuous
	} else {
		clear(st.ref[:])
	}
	st.orig = st.frameBuf
	resetAttempted := false
	ev, err := st.canceller.Process(st.frameBuf[:], st.ref[:])
	if err != nil && !st.resetTried {
		st.resetTried = true
		resetAttempted = true
		st.s.logger.Warn("voice: aec process failed, resetting", "error", err)
		st.canceller.Reset()
		st.frameBuf = st.orig
		ev, err = st.canceller.Process(st.frameBuf[:], st.ref[:])
	}
	if err != nil {
		st.frameBuf = st.orig
		st.gate.resetState()
		st.disable(err)
		return
	}
	st.resetTried = false
	if resetAttempted {
		// The reset invalidates previous echo evidence: this frame passes.
		ev = ports.EchoEvidence{}
		st.gate.resetState()
	}
	if !refContinuous {
		// Reference gaps, overruns and generation changes invalidate both the
		// gate and the adapter's evidence window without resetting AEC.
		ev = ports.EchoEvidence{}
		st.gate.resetState()
		st.canceller.InvalidateEvidence()
	}
	gateActive := st.gate.active()
	boundary := st.statsFrames+1 >= aecStatsIntervalFrames
	var rawRMS, cleanRMS, refRMS float64
	if boundary {
		rawRMS, _ = segmentLevel(st.orig[:])
		cleanRMS, _ = segmentLevel(st.frameBuf[:])
		refRMS, _ = segmentLevel(st.ref[:])
	} else if gateActive {
		rawRMS, _ = segmentLevel(st.orig[:])
		cleanRMS, _ = segmentLevel(st.frameBuf[:])
		refRMS, _ = segmentLevel(st.ref[:])
	}
	if gateActive && ev.Provisional.Fresh {
		p := ev.Provisional
		st.s.logger.Debug("voice: aec provisional",
			"coherence", p.Coherence,
			"lag_ms", float64(p.LagSamples)*1000/ports.EchoSampleRate,
			"lag_stable", p.LagStable,
			"second_peak_coherence", p.SecondPeakCoherence,
			"second_peak_lag_ms", float64(p.SecondPeakLagSamples)*1000/ports.EchoSampleRate,
			"max_lag_ms", float64(p.MaxLagSamples)*1000/ports.EchoSampleRate,
			"window_ms", p.WindowSamples*1000/ports.EchoSampleRate,
			"interval_ms", p.IntervalFrames*ports.EchoFrameSize*1000/ports.EchoSampleRate,
			"clean_rms", cleanRMS,
		)
	}
	var gated bool
	if gateActive {
		// Shadow-only: gated is always false and the frame is never mutated.
		_, gated = st.gate.evaluate(ev, refRMS, rawRMS, cleanRMS, refContinuous)
	}
	st.suppressionFrames++
	if st.suppressionFrames >= suppressionPollFrames {
		st.suppressionFrames = 0
		st.refreshSuppression()
	}
	st.statsFrames++
	if !boundary {
		return
	}
	st.statsFrames = 0
	stats := st.canceller.Stats()
	st.s.logger.Debug("voice: aec levels",
		"raw_rms", rawRMS,
		"clean_rms", cleanRMS,
		"ref_rms", refRMS,
		"calibrated", stats.Calibrated,
		"lag_ms", stats.Lag.Milliseconds(),
		"correlation", stats.Correlation,
		"realignments", stats.Realignments,
		"suppression_enabled", st.suppression.Enabled,
		"suppression_db", st.suppression.Db,
		"echo_coherence", ev.Coherence,
		"echo_supported", ev.Supported,
		"echo_fresh", ev.Fresh,
		"echo_lag_confirmed", ev.LagConfirmed,
		"echo_ref_active", ev.RefActive,
		"echo_provisional_fresh", ev.Provisional.Fresh,
		"echo_provisional_coherence", ev.Provisional.Coherence,
		"echo_provisional_lag_ms", float64(ev.Provisional.LagSamples)*1000/ports.EchoSampleRate,
		"echo_provisional_lag_stable", ev.Provisional.LagStable,
		"echo_provisional_second_peak_coherence", ev.Provisional.SecondPeakCoherence,
		"echo_provisional_second_peak_lag_ms", float64(ev.Provisional.SecondPeakLagSamples)*1000/ports.EchoSampleRate,
		"gated", gated,
		"gate_engaged", st.gate.engaged,
	)
	st.gate.report(st.s.logger, false)
	if stats.Calibrated == st.lastCalibrated && stats.Realignments == st.lastRealignments {
		return
	}
	st.lastCalibrated = stats.Calibrated
	st.lastRealignments = stats.Realignments
	st.logStats("voice: aec alignment", stats)
}

// refreshSuppression polls the current preference and applies it live only
// when the enabled flag or dB ceiling changed; read errors keep the previous
// configuration and are logged once until a read succeeds.
func (st *captureEchoStage) refreshSuppression() {
	if st.canceller == nil || st.p.ctx.Err() != nil {
		return
	}
	pref, err := st.s.deps.Preferences.NoiseSuppression(st.p.ctx)
	if err != nil {
		if st.p.ctx.Err() != nil {
			return
		}
		if !st.suppressionErrLogged {
			st.suppressionErrLogged = true
			st.s.logger.Warn("voice: read noise suppression preference", "error", err)
		}
		return
	}
	st.suppressionErrLogged = false
	if pref == st.suppression {
		return
	}
	st.suppression = pref
	st.canceller.SetNoiseSuppression(pref)
}

// refreshReader rebuilds the reference reader whenever a playback stream has
// published a new negotiated format generation.
func (st *captureEchoStage) refreshReader() {
	format := st.s.referenceFormat.Load()
	if format == nil || format.ring != st.ring {
		return
	}
	if st.reader != nil && st.readerRing == format.ring && st.readerGen == format.generation {
		return
	}
	reader, err := audio.NewReferenceReader(st.ring, format.info.SampleRate, format.info.Channels, ports.EchoSampleRate)
	if err != nil {
		if !st.readerErrLogged {
			st.readerErrLogged = true
			st.s.logger.Warn("voice: invalid playback reference format, using silence", "error", err)
		}
		st.reader = nil
		return
	}
	st.reader = reader
	st.readerRing = format.ring
	st.readerGen = format.generation
	st.readerErrLogged = false
	st.gate.resetState()
	if st.canceller != nil {
		st.canceller.InvalidateEvidence()
	}
}

func (st *captureEchoStage) logStats(msg string, stats ports.EchoStats) {
	ringStats := st.ring.Stats()
	st.s.logger.Info(msg,
		"lag", stats.Lag,
		"shift", stats.Shift,
		"correlation", stats.Correlation,
		"calibrated", stats.Calibrated,
		"realignments", stats.Realignments,
		"ring_dropped", ringStats.Dropped,
		"ring_underrun", ringStats.Underrun,
	)
}

// disable closes the canceller after a runtime failure and detaches the ring
// so later playback streams stop tapping. The shared framer keeps running on
// the bypass path.
func (st *captureEchoStage) disable(err error) {
	if st.bypassed {
		return
	}
	st.gate.report(st.s.logger, true)
	st.bypassed = true
	st.closed = true
	st.gate.resetState()
	if st.canceller != nil {
		stats := st.canceller.Stats()
		ringStats := st.ring.Stats()
		st.s.logger.Warn("voice: aec disabled after process failure",
			"error", err,
			"lag", stats.Lag,
			"shift", stats.Shift,
			"correlation", stats.Correlation,
			"calibrated", stats.Calibrated,
			"realignments", stats.Realignments,
			"ring_dropped", ringStats.Dropped,
			"ring_underrun", ringStats.Underrun,
		)
		st.canceller.Close()
		st.canceller = nil
	}
	st.reader = nil
	st.s.releaseReferenceRing(st.ring)
}

// close logs final alignment stats and closes the canceller when the capture
// reader exits normally. It is a no-op after disable or a previous close.
func (st *captureEchoStage) close() {
	if st.closed {
		return
	}
	st.gate.report(st.s.logger, true)
	st.closed = true
	if st.canceller != nil {
		st.logStats("voice: aec stopped", st.canceller.Stats())
		st.canceller.Close()
		st.canceller = nil
	}
	st.reader = nil
	st.s.releaseReferenceRing(st.ring)
}

func (p *capturePipeline) closeReader() {
	if p.readerDone != nil {
		close(p.readerDone)
	}
}

func (p *capturePipeline) waitReader(timeout time.Duration) bool {
	if p.readerDone == nil {
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.readerDone:
		return true
	case <-timer.C:
		return false
	}
}
