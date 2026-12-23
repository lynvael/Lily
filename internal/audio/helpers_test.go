package audio

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func requireSamples(t *testing.T, want, got []float32, delta float64) {
	t.Helper()
	require.Len(t, got, len(want))
	for i := range want {
		require.InDeltaf(t, want[i], got[i], delta, "sample %d", i)
	}
}

func testSignal(n int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = float32((i*37)%97) / 100
	}
	return out
}

func sine(freq, rate float64, n int, amplitude float64) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(amplitude * math.Sin(2*math.Pi*freq*float64(i)/rate))
	}
	return out
}

// toneAmplitude estimates the amplitude of a sinusoid at freq using a
// Hann-windowed single-bin DFT.
func toneAmplitude(samples []float32, rate int, freq float64) float64 {
	n := len(samples)
	if n < 2 {
		return 0
	}
	var re, im, winSum float64
	for i, s := range samples {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
		phase := 2 * math.Pi * freq * float64(i) / float64(rate)
		re += float64(s) * w * math.Cos(phase)
		im -= float64(s) * w * math.Sin(phase)
		winSum += w
	}
	return 2 * math.Hypot(re, im) / winSum
}

// estimateFrequency measures the tone frequency from interpolated rising
// zero crossings.
func estimateFrequency(samples []float32, rate int) float64 {
	crossings := make([]float64, 0, len(samples)/8)
	for i := 1; i < len(samples); i++ {
		prev, curr := samples[i-1], samples[i]
		if prev < 0 && curr >= 0 {
			pos := float64(i-1) + float64(-prev)/(float64(curr)-float64(prev))
			crossings = append(crossings, pos)
		}
	}
	if len(crossings) < 2 {
		return 0
	}
	cycles := float64(len(crossings) - 1)
	span := crossings[len(crossings)-1] - crossings[0]
	return cycles * float64(rate) / span
}
