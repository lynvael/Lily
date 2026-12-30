package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func newAECContinuityEnv(t *testing.T, factory *fakeEchoFactory) *testEnv {
	t.Helper()
	env := newTestEnv(t)
	env.input = newFakeAudioInput(48000, 1)
	env.echo = factory
	env.start(WithCaptureBufferCapacity(64))
	env.enableMic()
	env.waitFor("canceller created", func() bool { return factory.cancellerCount() == 1 })
	ring := env.svc.referenceRing.Load()
	require.NotNil(t, ring)
	env.svc.publishReferenceFormat(ring, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
	return env
}

func (e *testEnv) pushEchoFrames(frames int, withReference bool) {
	e.t.Helper()
	interleaved := make([]float32, 2*ports.EchoFrameSize)
	for i := range interleaved {
		interleaved[i] = 0.6
	}
	chunk := constantSamples(ports.EchoFrameSize, 0.5)
	ring := e.svc.referenceRing.Load()
	for range frames {
		if withReference {
			require.NotNil(e.t, ring)
			e.waitFor("reference ring drained", func() bool { return ring.Stats().Buffered <= 20000 })
			ring.PushRender(interleaved)
		}
		e.pushCaptureSamples(chunk)
	}
}

func (e *testEnv) pushEchoFrameWithReference(refFrames int) {
	e.t.Helper()
	ring := e.svc.referenceRing.Load()
	require.NotNil(e.t, ring)
	interleaved := make([]float32, 2*refFrames)
	for i := range interleaved {
		interleaved[i] = 0.6
	}
	e.waitFor("reference ring drained", func() bool { return ring.Stats().Buffered <= 20000 })
	if len(interleaved) > 0 {
		ring.PushRender(interleaved)
	}
	e.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.5))
}

func TestAECReferenceContinuity(t *testing.T) {
	setup := func(t *testing.T) (*testEnv, *fakeEchoCanceller) {
		t.Helper()
		factory := newFakeEchoFactory()
		factory.setTransform(func(mic, _ []float32) {
			for i := range mic {
				mic[i] = 0.25
			}
		})
		env := newAECContinuityEnv(t, factory)
		c := factory.firstCanceller()
		env.pushEchoFrames(2, true)
		env.waitFor("warmup processed", func() bool { return c.snapshot().attempts >= 2 })
		env.waitFor("ring drained", func() bool { return env.svc.referenceRing.Load().Stats().Buffered == 0 })
		return env, c
	}
	finish := func(t *testing.T, env *testEnv, c *fakeEchoCanceller, before int, addReference bool) {
		t.Helper()
		if addReference {
			env.pushEchoFrameWithReference(ports.EchoFrameSize)
		} else {
			env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.5))
		}
		env.waitFor("resumed frame processed", func() bool { return c.snapshot().attempts >= 4 })
		require.Greater(t, c.snapshot().discontinuities, before)
		require.Zero(t, c.snapshot().resets, "continuity handling must not reset the adaptive filter")
	}

	t.Run("partial underrun invalidates after processing", func(t *testing.T) {
		env, c := setup(t)
		before := c.snapshot().discontinuities
		eventsBefore := len(c.snapshot().events)
		env.pushEchoFrameWithReference(ports.EchoFrameSize / 2)
		env.waitFor("partial frame processed", func() bool { return c.snapshot().attempts >= 3 })
		snap := c.snapshot()
		require.Greater(t, snap.discontinuities, before)
		require.Equal(t, []string{"process", "discontinuity"}, snap.events[eventsBefore:])
		finish(t, env, c, before, true)
	})

	t.Run("producer overwrite invalidates after processing", func(t *testing.T) {
		env, c := setup(t)
		before := c.snapshot().discontinuities
		eventsBefore := len(c.snapshot().events)
		ring := env.svc.referenceRing.Load()
		require.NotNil(t, ring)
		overwrite := make([]float32, ring.Capacity()+4000)
		for i := range overwrite {
			overwrite[i] = 0.6
		}
		ring.PushRender(overwrite)
		env.pushCaptureSamples(constantSamples(ports.EchoFrameSize, 0.5))
		env.waitFor("overwrite frame processed", func() bool { return c.snapshot().attempts >= 3 })
		snap := c.snapshot()
		require.Greater(t, snap.discontinuities, before)
		require.Equal(t, []string{"process", "discontinuity"}, snap.events[eventsBefore:])
		finish(t, env, c, before, false)
	})

	t.Run("generation change invalidates before processing", func(t *testing.T) {
		env, c := setup(t)
		before := c.snapshot().discontinuities
		eventsBefore := len(c.snapshot().events)
		ring := env.svc.referenceRing.Load()
		require.NotNil(t, ring)
		env.svc.publishReferenceFormat(ring, ports.PlaybackInfo{SampleRate: 48000, Channels: 2})
		env.pushEchoFrameWithReference(ports.EchoFrameSize)
		env.waitFor("generation frame processed", func() bool { return c.snapshot().attempts >= 3 })
		snap := c.snapshot()
		require.Greater(t, snap.discontinuities, before)
		delta := snap.events[eventsBefore:]
		require.GreaterOrEqual(t, len(delta), 2)
		require.Equal(t, "discontinuity", delta[0], "generation change must notify before processing")
		require.Equal(t, "process", delta[1])
		finish(t, env, c, before, true)
	})
}
