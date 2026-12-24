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
	defaultEchoSuppressDB    = 40
	defaultEchoSuppressActDB = 15
	minFilterMs              = 10
	maxFilterMs              = 500
	maxEchoSuppressDB        = 100
)

// Config is the engine configuration shared by Factory and its cancellers.
type Config struct {
	FilterMs             int     // adaptive filter span after alignment; default 60
	GuardMs              int     // reference alignment guard; default 10
	Preprocess           bool    // attach the Speex preprocessor; default true
	Denoise              bool    // preprocessor noise suppression; default true
	EchoSuppressDB       float64 // inactive-state residual echo suppression; default 40
	EchoSuppressActiveDB float64 // double-talk residual echo suppression; default 15
}

// Option customizes a Factory. Options with out-of-range values make New fail
// with ports.ErrInvalidRequest.
type Option func(*Config)

// WithFilterMs sets the adaptive filter span in milliseconds (10..500).
func WithFilterMs(ms int) Option { return func(c *Config) { c.FilterMs = ms } }

// WithGuardMs sets how far the echo is placed inside the adaptive filter
// (0..FilterMs). The guard absorbs echo arriving earlier than the estimate.
func WithGuardMs(ms int) Option { return func(c *Config) { c.GuardMs = ms } }

// WithPreprocess attaches (or detaches) the Speex preprocessor.
func WithPreprocess(on bool) Option { return func(c *Config) { c.Preprocess = on } }

// WithDenoise toggles the preprocessor's noise suppression.
func WithDenoise(on bool) Option { return func(c *Config) { c.Denoise = on } }

// WithEchoSuppress sets the preprocessor residual echo suppression in dB for
// the inactive state and for double-talk (both 0..100; 0 selects the default).
func WithEchoSuppress(inactiveDB, activeDB float64) Option {
	return func(c *Config) {
		c.EchoSuppressDB = inactiveDB
		c.EchoSuppressActiveDB = activeDB
	}
}

func defaultConfig() Config {
	return Config{
		FilterMs:             defaultFilterMs,
		GuardMs:              defaultGuardMs,
		Preprocess:           true,
		Denoise:              true,
		EchoSuppressDB:       defaultEchoSuppressDB,
		EchoSuppressActiveDB: defaultEchoSuppressActDB,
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
	for _, db := range []float64{c.EchoSuppressDB, c.EchoSuppressActiveDB} {
		if db < 0 || db > maxEchoSuppressDB {
			return fmt.Errorf("%w: speexdsp: echo suppression %v dB out of [0,%d]", ports.ErrInvalidRequest, db, maxEchoSuppressDB)
		}
	}
	return nil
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
