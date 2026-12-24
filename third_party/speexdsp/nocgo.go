//go:build !cgo

package speexdsp

// Engine is an unusable placeholder in builds without cgo; NewEngine fails
// with ErrUnavailable.
type Engine struct{}

// NewEngine validates the configuration and fails with ErrUnavailable
// without cgo.
func NewEngine(cfg Config) (*Engine, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return nil, ErrUnavailable
}

func (e *Engine) Process(mic, ref []float32) {}

func (e *Engine) Reset() {}

func (e *Engine) Close() {}
