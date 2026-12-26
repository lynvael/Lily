package app

import (
	"context"
	"sync"

	"github.com/lynvael/Lily/internal/voice/ports"
)

type fakeEchoFactory struct {
	mu         sync.Mutex
	newErr     error
	fail       func(call int, mic, ref []float32) error
	transform  func(mic, ref []float32)
	evidence   func(call int, mic, ref []float32) ports.EchoEvidence
	stats      ports.EchoStats
	opts       []ports.EchoOptions
	cancellers []*fakeEchoCanceller
}

func newFakeEchoFactory() *fakeEchoFactory {
	return &fakeEchoFactory{}
}

func (f *fakeEchoFactory) setNewErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newErr = err
}

func (f *fakeEchoFactory) setFail(fn func(call int, mic, ref []float32) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = fn
}

func (f *fakeEchoFactory) setTransform(fn func(mic, ref []float32)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transform = fn
}

func (f *fakeEchoFactory) setStats(stats ports.EchoStats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stats = stats
}

func (f *fakeEchoFactory) setEvidence(fn func(call int, mic, ref []float32) ports.EchoEvidence) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evidence = fn
}

func (f *fakeEchoFactory) New(ctx context.Context, opts ports.EchoOptions) (ports.EchoCanceller, error) {
	f.mu.Lock()
	f.opts = append(f.opts, opts)
	newErr := f.newErr
	stats := f.stats
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if newErr != nil {
		return nil, newErr
	}
	c := &fakeEchoCanceller{factory: f, stats: stats}
	f.mu.Lock()
	f.cancellers = append(f.cancellers, c)
	f.mu.Unlock()
	return c, nil
}

func (f *fakeEchoFactory) optionsSnapshot() []ports.EchoOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ports.EchoOptions(nil), f.opts...)
}

func (f *fakeEchoFactory) cancellerCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cancellers)
}

func (f *fakeEchoFactory) firstCanceller() *fakeEchoCanceller {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.cancellers) == 0 {
		return nil
	}
	return f.cancellers[0]
}

type fakeEchoCanceller struct {
	factory *fakeEchoFactory

	mu                    sync.Mutex
	attempts              int
	successes             int
	micFrames             [][]float32
	refFrames             [][]float32
	resets                int
	evidenceInvalidations int
	closes                int
	closed                bool
	stats                 ports.EchoStats
	suppression           []ports.NoiseSuppression
}

func (c *fakeEchoCanceller) SetNoiseSuppression(config ports.NoiseSuppression) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.suppression = append(c.suppression, config)
}

func (c *fakeEchoCanceller) Process(mic, ref []float32) (ports.EchoEvidence, error) {
	c.factory.mu.Lock()
	fail := c.factory.fail
	transform := c.factory.transform
	evidence := c.factory.evidence
	c.factory.mu.Unlock()

	c.mu.Lock()
	c.attempts++
	call := c.attempts
	c.micFrames = append(c.micFrames, append([]float32(nil), mic...))
	c.refFrames = append(c.refFrames, append([]float32(nil), ref...))
	c.mu.Unlock()
	if fail != nil {
		if err := fail(call, mic, ref); err != nil {
			return ports.EchoEvidence{}, err
		}
	}
	if transform != nil {
		transform(mic, ref)
	}
	var ev ports.EchoEvidence
	if evidence != nil {
		ev = evidence(call, mic, ref)
	}
	c.mu.Lock()
	c.successes++
	c.mu.Unlock()
	return ev, nil
}

func (c *fakeEchoCanceller) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resets++
}

func (c *fakeEchoCanceller) InvalidateEvidence() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.evidenceInvalidations++
}

func (c *fakeEchoCanceller) Stats() ports.EchoStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

func (c *fakeEchoCanceller) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
	}
	c.closes++
}

type echoCancellerSnapshot struct {
	attempts              int
	successes             int
	resets                int
	evidenceInvalidations int
	closes                int
	closed                bool
	micFrames             [][]float32
	refFrames             [][]float32
	suppression           []ports.NoiseSuppression
}

func (c *fakeEchoCanceller) snapshot() echoCancellerSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := echoCancellerSnapshot{
		attempts:              c.attempts,
		successes:             c.successes,
		resets:                c.resets,
		evidenceInvalidations: c.evidenceInvalidations,
		closes:                c.closes,
		closed:                c.closed,
		micFrames:             make([][]float32, len(c.micFrames)),
		refFrames:             make([][]float32, len(c.refFrames)),
		suppression:           append([]ports.NoiseSuppression(nil), c.suppression...),
	}
	for i := range c.micFrames {
		out.micFrames[i] = append([]float32(nil), c.micFrames[i]...)
		out.refFrames[i] = append([]float32(nil), c.refFrames[i]...)
	}
	return out
}
