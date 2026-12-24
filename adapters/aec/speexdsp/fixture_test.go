package speexdsp

import (
	"math"
	"math/rand/v2"
)

// Deterministic synthetic audio fixtures: speech-like broadband noise with a
// syllable-rate envelope, generated in-test (no recordings committed). These
// helpers are shared by the pure-Go align tests and the cgo-only adapter
// tests, so they stay in the untagged test file.

func speechLike(n int, seed uint64) []float32 {
	rng := rand.New(rand.NewPCG(seed, 0x5EED))
	out := make([]float32, n)
	var lp, peak float64
	syllableRate := 2.7 + rng.Float64()*1.3
	phase := rng.Float64() * 2 * math.Pi
	for i := range out {
		t := float64(i) / sampleRate
		white := rng.Float64()*2 - 1
		lp += 0.35 * (white - lp)
		env := 0.15 + 0.85*math.Pow(0.5-0.5*math.Cos(2*math.Pi*syllableRate*t+phase), 2)
		v := lp * env
		out[i] = float32(v)
		peak = math.Max(peak, math.Abs(v))
	}
	if peak > 0 {
		scale := 0.4 / peak
		for i := range out {
			out[i] = float32(float64(out[i]) * scale)
		}
	}
	return out
}

func loopClip(clip []float32, n int, peak float64) []float32 {
	out := make([]float32, n)
	if len(clip) == 0 {
		return out
	}
	var maxAbs float64
	for _, v := range clip {
		maxAbs = math.Max(maxAbs, math.Abs(float64(v)))
	}
	scale := 1.0
	if maxAbs > 0 {
		scale = peak / maxAbs
	}
	for i := range out {
		out[i] = float32(float64(clip[i%len(clip)]) * scale)
	}
	return out
}

func whiteNoise(n int, amplitude float64, seed uint64) []float32 {
	rng := rand.New(rand.NewPCG(seed, 0xA1C0))
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(amplitude * (rng.Float64()*2 - 1))
	}
	return out
}

func msToSamples(ms int) int { return ms * sampleRate / 1000 }

// echoGain returns a constant echo gain function.
func echoGain(g float64) func(int) float64 {
	return func(int) float64 { return g }
}

// echoMic synthesizes the microphone signal for a far-end reference: a
// delayed, gain-scaled echo through a mild tanh nonlinearity (driver/speaker
// distortion that linear cancellation cannot remove) plus background noise.
// Echo-only ERLE benchmarks use this shape so the preprocessor's residual
// echo suppression is exercised, like on real hardware.
func echoMic(ref []float32, lagSamples int, gainAt func(sample int) float64, noise []float32) []float32 {
	const drive = 4.0
	norm := math.Tanh(drive * 0.4)
	mic := make([]float32, len(ref))
	for i := range mic {
		var echo float64
		if i >= lagSamples {
			x := float64(ref[i-lagSamples])
			echo = gainAt(i) * math.Tanh(drive*x) / norm * 0.4
		}
		if noise != nil {
			echo += float64(noise[i])
		}
		mic[i] = float32(echo)
	}
	return mic
}
