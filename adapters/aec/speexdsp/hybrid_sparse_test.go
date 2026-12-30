package speexdsp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

type sparseEchoTap struct {
	lagMs int
	gain  float64
}

func sparseEchoSignal(ref []float32, taps []sparseEchoTap, noise []float32) []float32 {
	mic := make([]float32, len(ref))
	for i := range mic {
		var echo float64
		for _, tap := range taps {
			lag := tap.lagMs * sampleRate / 1000
			if i >= lag {
				echo += tap.gain * float64(ref[i-lag])
			}
		}
		if noise != nil {
			echo += float64(noise[i])
		}
		mic[i] = float32(echo)
	}
	return mic
}

func processSparseFrames(ref, mic []float32) ([]float32, *sparsePredictor) {
	predictor := newSparsePredictor()
	out := make([]float32, len(mic))
	micFrame := make([]float32, frameSize)
	refFrame := make([]float32, frameSize)
	outFrame := make([]float32, frameSize)
	for f := 0; f < len(mic)/frameSize; f++ {
		off := f * frameSize
		copy(micFrame, mic[off:off+frameSize])
		copy(refFrame, ref[off:off+frameSize])
		predictor.process(micFrame, refFrame, outFrame)
		copy(out[off:off+frameSize], outFrame)
	}
	return out, predictor
}

func sparseSignalRMSDB(samples []float32) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v) * float64(v)
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	if rms <= 0 {
		return -120
	}
	return 20 * math.Log10(rms)
}

func TestSparseSignedEchoPathCancellation(t *testing.T) {
	const durationMs = 1200
	n := durationMs * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.001, 11)
	from := 300 * sampleRate / 1000
	to := 1100 * sampleRate / 1000
	tests := []struct {
		name string
		taps []sparseEchoTap
	}{
		{
			name: "positive polarity",
			taps: []sparseEchoTap{{48, 0.25}},
		},
		{
			name: "inverted polarity",
			taps: []sparseEchoTap{{48, -0.25}},
		},
		{
			name: "mixed polarity reflections",
			taps: []sparseEchoTap{{48, 0.25}, {55, -0.12}, {79, 0.06}},
		},
		{
			name: "inverted reflections",
			taps: []sparseEchoTap{{48, -0.25}, {55, -0.12}, {79, -0.06}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mic := sparseEchoSignal(ref, tc.taps, noise)
			out, predictor := processSparseFrames(ref, mic)
			erle := sparseSignalRMSDB(mic[from:to]) - sparseSignalRMSDB(out[from:to])
			t.Logf("%s ERLE %.1f dB searches=%d taps=%d", tc.name, erle, predictor.searchCalls, predictor.searchTaps)
			require.Positive(t, predictor.searchCalls)
			require.GreaterOrEqual(t, erle, 20.0, "sparse must cancel signed echo paths")
		})
	}
}

func TestSparseSignedEchoPathPreservesNearSpeech(t *testing.T) {
	const durationMs = 1600
	n := durationMs * sampleRate / 1000
	ref := loopClip(speechLike(2*sampleRate, 7), n, 0.4)
	noise := whiteNoise(n, 0.001, 11)
	echoFrom := 300 * sampleRate / 1000
	echoTo := 700 * sampleRate / 1000
	nearFrom := 800 * sampleRate / 1000
	nearTo := 1000 * sampleRate / 1000
	near := loopClip(speechLike(2*sampleRate, 99), nearTo-nearFrom, 0.2)
	tests := []struct {
		name string
		taps []sparseEchoTap
	}{
		{
			name: "positive echo",
			taps: []sparseEchoTap{{48, 0.25}},
		},
		{
			name: "inverted echo",
			taps: []sparseEchoTap{{48, -0.25}},
		},
		{
			name: "mixed reflections",
			taps: []sparseEchoTap{{48, 0.25}, {55, -0.12}, {79, 0.06}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mic := sparseEchoSignal(ref, tc.taps, noise)
			for i := nearFrom; i < nearTo; i++ {
				mic[i] += near[i-nearFrom]
			}
			out, _ := processSparseFrames(ref, mic)
			echoERLE := sparseSignalRMSDB(mic[echoFrom:echoTo]) - sparseSignalRMSDB(out[echoFrom:echoTo])
			nearDelta := sparseSignalRMSDB(out[nearFrom:nearTo]) - sparseSignalRMSDB(near)
			t.Logf("%s echoERLE=%.1f dB nearDelta=%.2f dB", tc.name, echoERLE, nearDelta)
			require.GreaterOrEqual(t, echoERLE, 20.0, "sparse must cancel the echo path")
			require.GreaterOrEqual(t, nearDelta, -1.5, "near speech must not be suppressed")
			require.LessOrEqual(t, nearDelta, 1.5, "near speech must not be amplified")
		})
	}
}
