package app

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/lynvael/Lily/internal/voice/ports"
)

var (
	// ErrInvalidEchoGateConfig reports an invalid developer echo-gate option.
	ErrInvalidEchoGateConfig = errors.New("voice: invalid echo gate config")
	// ErrEchoGateEnforceDisabled reports that Enforce is intentionally not
	// available until P6 hardware measurement shows a safe separation.
	ErrEchoGateEnforceDisabled = errors.New("voice: echo gate enforce mode is disabled until P6 separation is measured")
)

// EchoGateMode selects how the pre-VAD echo-dominance gate treats frames.
type EchoGateMode int

const (
	// EchoGateOff disables the gate; the production default.
	EchoGateOff EchoGateMode = iota
	// EchoGateShadow evaluates the gate and records counters but never zeroes
	// frames (developer measurement mode).
	EchoGateShadow
	// EchoGateEnforce is rejected by EchoGateConfig.Validate until P6
	// measurement establishes a safe separation; the gate ships Shadow-only.
	EchoGateEnforce
)

func (m EchoGateMode) String() string {
	switch m {
	case EchoGateOff:
		return "off"
	case EchoGateShadow:
		return "shadow"
	case EchoGateEnforce:
		return "enforce"
	default:
		return "invalid"
	}
}

// EchoGateConfig configures the experimental pre-VAD echo-dominance
// instrumentation (ADR-0019). The zero value disables it. Only Shadow is
// accepted: Enforce is rejected until P6 owner-hardware measurement confirms
// that the gate separates echo from protected speech, so no experimental gate
// ever alters user-facing audio. There are no active production defaults:
// thresholds and timings are developer-supplied and not user settings. The
// counters (would_gate_frames vs gated_frames, supported/fresh/lag-confirmed
// counts) are explicit P6 evidence before any future mutation mode.
//
// The rolling coherence window is an aggregate, not per-frame proof, and can
// stay high for up to one evidence window after a near-end onset; speech below
// SilenceFloorRMS is treated as near-empty by design. OnsetFrames counts
// consecutive fresh observations (held/non-fresh frames are neutral and never
// authorize); P3 must verify cadence, floor and onset settings on hardware.
type EchoGateConfig struct {
	// Mode is Off or Shadow; Enforce is rejected.
	Mode EchoGateMode
	// CoherenceThreshold is the onset threshold for fresh
	// EchoEvidence.Coherence: with supported, lag-confirmed, active and
	// continuous evidence at or above it the gate is allowed to engage.
	CoherenceThreshold float64
	// CoherenceReleaseThreshold is the positive release threshold (hysteresis):
	// an engaged gate releases once fresh coherence falls below it. It must be
	// positive so a zero-coherence contradiction can always fail open.
	CoherenceReleaseThreshold float64
	// SilenceFloorRMS enables the near-empty limb when positive: a fresh,
	// supported, lag-confirmed and active frame with CleanRMS below it is
	// treated as safe near-empty material.
	SilenceFloorRMS float64
	// OnsetFrames is the number of consecutive qualifying fresh observations
	// required before engaging; 0 and 1 both engage on the first qualifying
	// fresh observation. Held/non-fresh frames are neutral and do not reset or
	// increment the count, so cadence does not change its meaning.
	OnsetFrames int
	// HoldFrames retains the internal engaged state this many contradictory
	// fresh observations; hold state never authorizes a frame on its own.
	HoldFrames int
}

// Validate checks the gate configuration. Off is always valid; Shadow requires
// explicit in-range thresholds; Enforce is rejected until P6.
func (c EchoGateConfig) Validate() error {
	switch c.Mode {
	case EchoGateOff:
		return nil
	case EchoGateShadow:
	case EchoGateEnforce:
		return fmt.Errorf("%w: %w", ErrInvalidEchoGateConfig, ErrEchoGateEnforceDisabled)
	default:
		return fmt.Errorf("%w: unknown mode %d", ErrInvalidEchoGateConfig, c.Mode)
	}
	if !finite(c.CoherenceThreshold) || c.CoherenceThreshold <= 0 || c.CoherenceThreshold > 1 {
		return fmt.Errorf("%w: coherence threshold must be in (0,1]", ErrInvalidEchoGateConfig)
	}
	if !finite(c.CoherenceReleaseThreshold) || c.CoherenceReleaseThreshold <= 0 || c.CoherenceReleaseThreshold >= c.CoherenceThreshold {
		return fmt.Errorf("%w: coherence release threshold must be in (0, threshold)", ErrInvalidEchoGateConfig)
	}
	if !finite(c.SilenceFloorRMS) || c.SilenceFloorRMS < 0 || c.SilenceFloorRMS > 1 {
		return fmt.Errorf("%w: silence floor must be in [0,1]", ErrInvalidEchoGateConfig)
	}
	if c.OnsetFrames < 0 {
		return fmt.Errorf("%w: onset frames must not be negative", ErrInvalidEchoGateConfig)
	}
	if c.HoldFrames < 0 {
		return fmt.Errorf("%w: hold frames must not be negative", ErrInvalidEchoGateConfig)
	}
	return nil
}

// echoGate holds the frame-level gate state and measurement counters. It is
// Shadow-only and never mutates frames. Only the capture-reader goroutine
// touches it.
type echoGate struct {
	cfg     EchoGateConfig
	engaged bool
	onset   int
	hold    int

	frames               int
	supportedFrames      int
	freshFrames          int
	refActiveFrames      int
	refGapFrames         int
	lagUnconfirmedFrames int
	wouldGateFrames      int
	gatedFrames          int

	haveRMS                                  bool
	rawMin, rawMax                           float64
	cleanMin, cleanMax                       float64
	refMin, refMax                           float64
	lastRefRMS, lastRawRMS, lastCleanRMS     float64
	haveFresh                                bool
	coherenceMin, coherenceMax, coherenceSum float64
	evidenceWindowSamples                    int
	evidenceIntervalFrames                   int

	provFreshFrames                    int
	provStableFrames                   int
	haveProvCoherence                  bool
	provCoherenceMin, provCoherenceMax float64
	provCoherenceSum                   float64
	provSecondPeakMax                  float64
	haveProvLag                        bool
	provLagMin, provLagMax             int
}

func (c EchoGateConfig) active() bool { return c.Mode != EchoGateOff }

func newEchoGate(cfg EchoGateConfig) echoGate {
	return echoGate{cfg: cfg}
}

func (g *echoGate) active() bool { return g.cfg.Mode != EchoGateOff }

// resetState clears the decision state (and hold) without touching counters.
func (g *echoGate) resetState() {
	g.engaged = false
	g.onset = 0
	g.hold = 0
}

// evaluate advances the observation state by one processed frame and reports
// whether the frame would be gated. gated is always false: the gate ships
// Shadow-only and never mutates samples. Held (non-fresh) observations are
// neutral: they cannot authorize and do not reset onset, so OnsetFrames counts
// fresh observations independently of the evidence cadence. Unsupported,
// unconfirmed-lag, discontinuous or contradictory fresh evidence resets state.
func (g *echoGate) evaluate(ev ports.EchoEvidence, refLevel, rawRMS, cleanRMS float64, refContinuous bool) (wouldGate, gated bool) {
	if !g.active() {
		return false, false
	}
	g.frames++
	g.lastRefRMS, g.lastRawRMS, g.lastCleanRMS = refLevel, rawRMS, cleanRMS
	if !g.haveRMS {
		g.haveRMS = true
		g.rawMin, g.rawMax = rawRMS, rawRMS
		g.cleanMin, g.cleanMax = cleanRMS, cleanRMS
		g.refMin, g.refMax = refLevel, refLevel
	} else {
		g.rawMin, g.rawMax = min(g.rawMin, rawRMS), max(g.rawMax, rawRMS)
		g.cleanMin, g.cleanMax = min(g.cleanMin, cleanRMS), max(g.cleanMax, cleanRMS)
		g.refMin, g.refMax = min(g.refMin, refLevel), max(g.refMax, refLevel)
	}
	if ev.WindowSamples > 0 {
		g.evidenceWindowSamples = ev.WindowSamples
		g.evidenceIntervalFrames = ev.IntervalFrames
	}
	if !refContinuous {
		g.refGapFrames++
		g.resetState()
		return false, false
	}
	g.observeProvisional(ev.Provisional)
	refActive := refLevel >= ports.EchoRefActiveRMS
	if refActive {
		g.refActiveFrames++
	}
	if ev.Supported && refActive {
		g.supportedFrames++
	}
	if ev.Fresh && ev.RefActive && refActive && !ev.LagConfirmed {
		g.lagUnconfirmedFrames++
	}
	if !ev.Supported || !ev.RefActive || !refActive || !ev.LagConfirmed {
		g.resetState()
		return false, false
	}
	if !ev.Fresh {
		// Held observation: no affirmative current measurement, but not a
		// contradiction; keep onset/engaged each side of the cadence gap.
		return false, false
	}
	g.freshFrames++
	if !g.haveFresh {
		g.haveFresh = true
		g.coherenceMin, g.coherenceMax = ev.Coherence, ev.Coherence
	} else {
		g.coherenceMin = min(g.coherenceMin, ev.Coherence)
		g.coherenceMax = max(g.coherenceMax, ev.Coherence)
	}
	g.coherenceSum += ev.Coherence

	nearEmpty := g.cfg.SilenceFloorRMS > 0 && ev.CleanRMS < g.cfg.SilenceFloorRMS
	onsetCondition := nearEmpty || ev.Coherence >= g.cfg.CoherenceThreshold
	releaseCondition := nearEmpty || ev.Coherence >= g.cfg.CoherenceReleaseThreshold

	affirmative := false
	switch {
	case g.engaged:
		switch {
		case releaseCondition:
			g.hold = g.cfg.HoldFrames
			affirmative = true
		case g.hold > 0:
			g.hold--
		default:
			g.engaged = false
			g.onset = 0
		}
	case onsetCondition:
		g.onset++
		required := g.cfg.OnsetFrames
		if required < 1 {
			required = 1
		}
		if g.onset >= required {
			g.engaged = true
			g.onset = 0
			g.hold = g.cfg.HoldFrames
			affirmative = true
		}
	default:
		g.onset = 0
	}
	if !affirmative {
		return false, false
	}
	g.wouldGateFrames++
	return true, false
}

// observeProvisional aggregates observation-only provisional startup evidence
// for diagnostics. It never feeds the gate decision state.
func (g *echoGate) observeProvisional(p ports.ProvisionalEchoEvidence) {
	if !p.Fresh || !p.RefActive {
		return
	}
	g.provFreshFrames++
	if p.LagStable {
		g.provStableFrames++
	}
	if !g.haveProvCoherence {
		g.haveProvCoherence = true
		g.provCoherenceMin, g.provCoherenceMax = p.Coherence, p.Coherence
	} else {
		g.provCoherenceMin = min(g.provCoherenceMin, p.Coherence)
		g.provCoherenceMax = max(g.provCoherenceMax, p.Coherence)
	}
	g.provCoherenceSum += p.Coherence
	g.provSecondPeakMax = max(g.provSecondPeakMax, p.SecondPeakCoherence)
	if !g.haveProvLag {
		g.haveProvLag = true
		g.provLagMin, g.provLagMax = p.LagSamples, p.LagSamples
	} else {
		g.provLagMin = min(g.provLagMin, p.LagSamples)
		g.provLagMax = max(g.provLagMax, p.LagSamples)
	}
}

// report emits the per-window counters and extrema (Debug; numeric, boolean
// and enum values only) and resets the window. RMS extrema cover all processed
// frames, separately from coherence extrema over fresh supported observations.
// final is true for the flush of a partial window at stage close/disable.
func (g *echoGate) report(logger *slog.Logger, final bool) {
	if !g.active() || g.frames == 0 {
		return
	}
	mean := 0.0
	if g.freshFrames > 0 {
		mean = g.coherenceSum / float64(g.freshFrames)
	}
	var coherenceMin, coherenceMax float64
	if g.haveFresh {
		coherenceMin, coherenceMax = g.coherenceMin, g.coherenceMax
	}
	windowMs := 0
	if g.evidenceWindowSamples > 0 {
		windowMs = g.evidenceWindowSamples * 1000 / ports.EchoSampleRate
	}
	intervalMs := g.evidenceIntervalFrames * ports.EchoFrameSize * 1000 / ports.EchoSampleRate
	rawMin, rawMax, cleanMin, cleanMax, refMin, refMax := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
	if g.haveRMS {
		rawMin, rawMax = g.rawMin, g.rawMax
		cleanMin, cleanMax = g.cleanMin, g.cleanMax
		refMin, refMax = g.refMin, g.refMax
	}
	provMean := 0.0
	if g.provFreshFrames > 0 {
		provMean = g.provCoherenceSum / float64(g.provFreshFrames)
	}
	provMin, provMax := 0.0, 0.0
	if g.haveProvCoherence {
		provMin, provMax = g.provCoherenceMin, g.provCoherenceMax
	}
	provLagMinMs, provLagMaxMs := 0.0, 0.0
	if g.haveProvLag {
		provLagMinMs = float64(g.provLagMin) * 1000 / ports.EchoSampleRate
		provLagMaxMs = float64(g.provLagMax) * 1000 / ports.EchoSampleRate
	}
	logger.Debug("voice: aec gate",
		"mode", g.cfg.Mode.String(),
		"final", final,
		"processed_frames", g.frames,
		"supported_frames", g.supportedFrames,
		"fresh_frames", g.freshFrames,
		"ref_active_frames", g.refActiveFrames,
		"ref_gap_frames", g.refGapFrames,
		"lag_unconfirmed_frames", g.lagUnconfirmedFrames,
		"would_gate_frames", g.wouldGateFrames,
		"gated_frames", g.gatedFrames,
		"echo_coherence_min", coherenceMin,
		"echo_coherence_max", coherenceMax,
		"echo_coherence_mean", mean,
		"raw_rms_min", rawMin,
		"raw_rms_max", rawMax,
		"clean_rms_min", cleanMin,
		"clean_rms_max", cleanMax,
		"ref_rms_min", refMin,
		"ref_rms_max", refMax,
		"ref_rms", g.lastRefRMS,
		"raw_rms", g.lastRawRMS,
		"clean_rms", g.lastCleanRMS,
		"evidence_window_ms", windowMs,
		"evidence_interval_ms", intervalMs,
		"threshold", g.cfg.CoherenceThreshold,
		"release_threshold", g.cfg.CoherenceReleaseThreshold,
		"silence_floor", g.cfg.SilenceFloorRMS,
		"onset_frames", g.cfg.OnsetFrames,
		"hold_frames", g.cfg.HoldFrames,
		"engaged", g.engaged,
		"provisional_fresh_frames", g.provFreshFrames,
		"provisional_stable_frames", g.provStableFrames,
		"provisional_coherence_min", provMin,
		"provisional_coherence_max", provMax,
		"provisional_coherence_mean", provMean,
		"provisional_second_peak_max", g.provSecondPeakMax,
		"provisional_lag_ms_min", provLagMinMs,
		"provisional_lag_ms_max", provLagMaxMs,
	)
	g.frames = 0
	g.supportedFrames = 0
	g.freshFrames = 0
	g.refActiveFrames = 0
	g.refGapFrames = 0
	g.lagUnconfirmedFrames = 0
	g.wouldGateFrames = 0
	g.gatedFrames = 0
	g.haveRMS = false
	g.rawMin, g.rawMax = 0, 0
	g.cleanMin, g.cleanMax = 0, 0
	g.refMin, g.refMax = 0, 0
	g.lastRefRMS, g.lastRawRMS, g.lastCleanRMS = 0, 0, 0
	g.haveFresh = false
	g.coherenceMin, g.coherenceMax = 0, 0
	g.coherenceSum = 0
	g.evidenceWindowSamples = 0
	g.evidenceIntervalFrames = 0
	g.provFreshFrames = 0
	g.provStableFrames = 0
	g.haveProvCoherence = false
	g.provCoherenceMin, g.provCoherenceMax = 0, 0
	g.provCoherenceSum = 0
	g.provSecondPeakMax = 0
	g.haveProvLag = false
	g.provLagMin, g.provLagMax = 0, 0
}
