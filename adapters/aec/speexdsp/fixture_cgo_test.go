//go:build cgo

package speexdsp

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

const testSeconds = 8

func rms(samples []float32) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(samples)))
}

const dbFloor = -120.0

func rmsDB(samples []float32) float64 {
	v := rms(samples)
	if v <= 0 {
		return dbFloor
	}
	db := 20 * math.Log10(v)
	if db < dbFloor {
		return dbFloor
	}
	return db
}

func erleDB(in, out []float32) float64 {
	return rmsDB(in) - rmsDB(out)
}

// runCanceller streams mic through a canceller built from opts in 480-sample
// frames with ref from the same timeline, returning the cleaned signal and
// the alignment stats at the end.
func runCanceller(t *testing.T, factoryOpts []Option, echoOpts ports.EchoOptions, ref, mic []float32) ([]float32, ports.EchoStats) {
	t.Helper()
	c, err := NewFactory(factoryOpts...).New(context.Background(), echoOpts)
	require.NoError(t, err)
	defer c.Close()

	out := append([]float32(nil), mic...)
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	for i := 0; i < len(out); i += frameSize {
		n := min(frameSize, len(out)-i)
		clear(micFrame)
		clear(refFrame)
		copy(micFrame[:n], out[i:i+n])
		if i < len(ref) {
			copy(refFrame[:min(frameSize, len(ref)-i)], ref[i:])
		}
		require.NoError(t, c.Process(micFrame, refFrame))
		copy(out[i:i+n], micFrame[:n])
	}
	return out, c.Stats()
}

// benchmarkSignal builds the standard 8 s reference and echo-only mic stream.
func benchmarkSignal(lagSamples int, gain float64) (ref, mic []float32) {
	n := testSeconds * sampleRate
	ref = loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	mic = echoMic(ref, lagSamples, echoGain(gain), whiteNoise(n, 0.004, 11))
	return ref, mic
}
