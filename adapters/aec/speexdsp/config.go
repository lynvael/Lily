package speexdsp

import (
	"context"
	"fmt"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// Tuned defaults (spike: filter 60 ms, guard 10 ms, preprocessor on).
const (
	sampleRate               = ports.EchoSampleRate
	frameSize                = ports.EchoFrameSize
	defaultFilterMs          = 60
	defaultGuardMs           = 10
	defaultNoiseSuppressDB   = 15
	defaultEchoSuppressDB    = 40
	defaultEchoSuppressActDB = 15
	minFilterMs              = 10
	maxFilterMs              = 500
	minNoiseSuppressDB       = 0
	maxNoiseSuppressDB       = 40
	maxEchoSuppressDB        = 100
	// Inactive-state residual echo suppression sits 25 dB above the noise
	// ceiling so db=15 maps to the tuned 15/40/15 defaults.
	echoSuppressInactiveOffsetDB = 25
	// defaultEvidenceWindowMs and defaultEvidenceIntervalMs size the short
	// coherence evidence window and its update cadence. They are algorithmic
	// defaults, not gate thresholds.
	defaultEvidenceWindowMs   = 250
	defaultEvidenceIntervalMs = 10
	minEvidenceWindowMs       = 10
	maxEvidenceWindowMs       = 1000
	minEvidenceIntervalMs     = 10
	maxEvidenceIntervalMs     = 1000
)

// Config is the engine configuration shared by Factory and its cancellers.
type Config struct {
	FilterMs             int     // adaptive filter span after alignment; default 60
	GuardMs              int     // reference alignment guard; default 10
	Preprocess           bool    // attach the Speex preprocessor; default true
	Denoise              bool    // preprocessor noise suppression; default true
	NoiseSuppressDB      float64 // noise suppression ceiling in dB (0..40); default 15
	EchoSuppressDB       float64 // inactive-state residual echo suppression; default 40
	EchoSuppressActiveDB float64 // double-talk residual echo suppression; default 15
	EvidenceWindowMs     int     // coherence evidence window; default 250
	EvidenceIntervalMs   int     // coherence evidence update cadence; default 10
}

// Option customizes a Factory. Options with out-of-range values make New fail
// with ports.ErrInvalidRequest.
type Option func(*Config)

// WithFilterMs sets the adaptive filter span in milliseconds (10..500).
func WithFilterMs(ms int) Option { return func(c *Config) { c.FilterMs = ms } }

// WithGuardMs sets how far the echo is centered inside the adaptive filter at
// first calibration (0..FilterMs). It is the minimum echo offset covered by
// later re-checks (the covered window is [guard, 2*guard] inside the filter,
// leaving the rest of the span for the echo-path tail) and absorbs echo
// arriving earlier than the estimate.
func WithGuardMs(ms int) Option { return func(c *Config) { c.GuardMs = ms } }

// WithPreprocess attaches (or detaches) the Speex preprocessor.
func WithPreprocess(on bool) Option { return func(c *Config) { c.Preprocess = on } }

// WithDenoise toggles the preprocessor's noise suppression.
func WithDenoise(on bool) Option { return func(c *Config) { c.Denoise = on } }

// WithNoiseSuppress sets the preprocessor's noise suppression ceiling in dB
// (0..40). The user-facing dB setting drives the full mapping.
func WithNoiseSuppress(db float64) Option { return func(c *Config) { c.NoiseSuppressDB = db } }

// WithEchoSuppress sets the preprocessor residual echo suppression in dB for
// the inactive state and for double-talk (both 0..100; 0 selects the default).
func WithEchoSuppress(inactiveDB, activeDB float64) Option {
	return func(c *Config) {
		c.EchoSuppressDB = inactiveDB
		c.EchoSuppressActiveDB = activeDB
	}
}

// WithEvidenceWindow sets the coherence evidence window in milliseconds
// (10..1000, bounded by the alignment history). It is a developer/measurement
// knob, not a user DSP control.
func WithEvidenceWindow(ms int) Option { return func(c *Config) { c.EvidenceWindowMs = ms } }

// WithEvidenceInterval sets the coherence evidence update cadence in
// milliseconds (10..1000). It is a developer/measurement knob, not a user DSP
// control.
func WithEvidenceInterval(ms int) Option { return func(c *Config) { c.EvidenceIntervalMs = ms } }

func defaultConfig() Config {
	return Config{
		FilterMs:             defaultFilterMs,
		GuardMs:              defaultGuardMs,
		Preprocess:           true,
		Denoise:              true,
		NoiseSuppressDB:      defaultNoiseSuppressDB,
		EchoSuppressDB:       defaultEchoSuppressDB,
		EchoSuppressActiveDB: defaultEchoSuppressActDB,
		EvidenceWindowMs:     defaultEvidenceWindowMs,
		EvidenceIntervalMs:   defaultEvidenceIntervalMs,
	}
}

func (c Config) normalized() Config {
	if c.EchoSuppressDB == 0 {
		c.EchoSuppressDB = defaultEchoSuppressDB
	}
	if c.EchoSuppressActiveDB == 0 {
		c.EchoSuppressActiveDB = defaultEchoSuppressActDB
	}
	return c
}

func (c Config) validate() error {
	if c.FilterMs < minFilterMs || c.FilterMs > maxFilterMs {
		return fmt.Errorf("%w: speexdsp: filter %d ms out of [%d,%d]", ports.ErrInvalidRequest, c.FilterMs, minFilterMs, maxFilterMs)
	}
	if c.GuardMs < 0 || c.GuardMs > c.FilterMs {
		return fmt.Errorf("%w: speexdsp: guard %d ms out of [0,%d]", ports.ErrInvalidRequest, c.GuardMs, c.FilterMs)
	}
	if c.NoiseSuppressDB < minNoiseSuppressDB || c.NoiseSuppressDB > maxNoiseSuppressDB {
		return fmt.Errorf("%w: speexdsp: noise suppression %v dB out of [%d,%d]", ports.ErrInvalidRequest, c.NoiseSuppressDB, minNoiseSuppressDB, maxNoiseSuppressDB)
	}
	for _, db := range []float64{c.EchoSuppressDB, c.EchoSuppressActiveDB} {
		if db < 0 || db > maxEchoSuppressDB {
			return fmt.Errorf("%w: speexdsp: echo suppression %v dB out of [0,%d]", ports.ErrInvalidRequest, db, maxEchoSuppressDB)
		}
	}
	if c.EvidenceWindowMs < minEvidenceWindowMs || c.EvidenceWindowMs > maxEvidenceWindowMs {
		return fmt.Errorf("%w: speexdsp: evidence window %d ms out of [%d,%d]", ports.ErrInvalidRequest, c.EvidenceWindowMs, minEvidenceWindowMs, maxEvidenceWindowMs)
	}
	if c.EvidenceIntervalMs < minEvidenceIntervalMs || c.EvidenceIntervalMs > maxEvidenceIntervalMs {
		return fmt.Errorf("%w: speexdsp: evidence interval %d ms out of [%d,%d]", ports.ErrInvalidRequest, c.EvidenceIntervalMs, minEvidenceIntervalMs, maxEvidenceIntervalMs)
	}
	return nil
}

// suppressionSettings is the preprocessor configuration mapped from one
// user-facing NoiseSuppression preference.
type suppressionSettings struct {
	denoise      bool
	noiseDB      float64
	echoDB       float64
	echoActiveDB float64
}

// suppressionFor maps the user-facing preference to the Speex ceilings:
// noise_suppress = db, echo_suppress(inactive) = db + 25 and
// echo_suppress_active = db. db is clamped to 0..40; db=15 yields the tuned
// 15/40/15 defaults. When disabled the ceilings are still carried so
// re-enabling restores them; denoise=false bypasses preprocessor gain.
func suppressionFor(pref ports.NoiseSuppression) suppressionSettings {
	db := pref.Db
	if db < minNoiseSuppressDB {
		db = minNoiseSuppressDB
	}
	if db > maxNoiseSuppressDB {
		db = maxNoiseSuppressDB
	}
	return suppressionSettings{
		denoise:      pref.Enabled,
		noiseDB:      float64(db),
		echoDB:       float64(db) + echoSuppressInactiveOffsetDB,
		echoActiveDB: float64(db),
	}
}

// Factory creates cancellers with a shared configuration. It implements
// ports.EchoCancellerFactory.
type Factory struct {
	cfg Config
	err error
}

var _ ports.EchoCancellerFactory = (*Factory)(nil)

// NewFactory returns a factory with the tuned defaults and applies opts.
func NewFactory(opts ...Option) *Factory {
	cfg := defaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	cfg = cfg.normalized()
	return &Factory{cfg: cfg, err: cfg.validate()}
}

func (f *Factory) validateRequest(ctx context.Context, opts ports.EchoOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.err != nil {
		return f.err
	}
	if opts.LatencyHint < 0 {
		return fmt.Errorf("%w: speexdsp: negative latency hint %v", ports.ErrInvalidRequest, opts.LatencyHint)
	}
	return nil
}
