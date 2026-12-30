package audio

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewResamplerValidation(t *testing.T) {
	tests := []struct {
		name    string
		inRate  int
		outRate int
		wantErr error
	}{
		{name: "48k to 16k", inRate: 48000, outRate: 16000},
		{name: "same rate", inRate: 16000, outRate: 16000},
		{name: "min rate", inRate: 8000, outRate: 16000},
		{name: "max rate", inRate: 384000, outRate: 16000},
		{name: "min to max", inRate: 8000, outRate: 384000},
		{name: "max to min", inRate: 384000, outRate: 8000},
		{name: "zero input rate", inRate: 0, outRate: 16000, wantErr: ErrInvalidSampleRate},
		{name: "zero output rate", inRate: 48000, outRate: 0, wantErr: ErrInvalidSampleRate},
		{name: "negative input rate", inRate: -48000, outRate: 16000, wantErr: ErrInvalidSampleRate},
		{name: "negative output rate", inRate: 48000, outRate: -16000, wantErr: ErrInvalidSampleRate},
		{name: "one hz input", inRate: 1, outRate: 16000, wantErr: ErrInvalidSampleRate},
		{name: "one hz output", inRate: 16000, outRate: 1, wantErr: ErrInvalidSampleRate},
		{name: "input below min", inRate: 7999, outRate: 16000, wantErr: ErrInvalidSampleRate},
		{name: "output below min", inRate: 16000, outRate: 7999, wantErr: ErrInvalidSampleRate},
		{name: "input above max", inRate: 384001, outRate: 16000, wantErr: ErrInvalidSampleRate},
		{name: "output above max", inRate: 16000, outRate: 384001, wantErr: ErrInvalidSampleRate},
		{name: "uint32 max rate", inRate: 4294967295, outRate: 16000, wantErr: ErrInvalidSampleRate},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewResampler(tc.inRate, tc.outRate)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Nil(t, r)
				_, err = Resample([]float32{0.1}, tc.inRate, tc.outRate)
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, r)
		})
	}
}

func TestNewResamplerHugeRates(t *testing.T) {
	tests := []struct {
		name    string
		inRate  int
		outRate int
	}{
		{name: "max int input", inRate: math.MaxInt, outRate: 2},
		{name: "max int output", inRate: 2, outRate: math.MaxInt},
		{name: "both max int", inRate: math.MaxInt, outRate: math.MaxInt},
		{name: "near max int downsampling", inRate: math.MaxInt - 1, outRate: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewResampler(tc.inRate, tc.outRate)
			require.ErrorIs(t, err, ErrInvalidSampleRate)
			assert.Nil(t, r)
			_, err = Resample([]float32{0.1}, tc.inRate, tc.outRate)
			require.ErrorIs(t, err, ErrInvalidSampleRate)
		})
	}
}

func TestResampleRateBounds(t *testing.T) {
	tests := []struct {
		name    string
		inRate  int
		outRate int
		inLen   int
		wantLen int
	}{
		{name: "min to 16k", inRate: 8000, outRate: 16000, inLen: 8000, wantLen: 16000},
		{name: "max to min", inRate: 384000, outRate: 8000, inLen: 384, wantLen: 8},
		{name: "min to max", inRate: 8000, outRate: 384000, inLen: 8, wantLen: 384},
		{name: "max to 16k", inRate: 384000, outRate: 16000, inLen: 3840, wantLen: 160},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Resample(testSignal(tc.inLen), tc.inRate, tc.outRate)
			require.NoError(t, err)
			require.Len(t, out, tc.wantLen)
		})
	}
}

func TestResampleTones(t *testing.T) {
	tests := []struct {
		name     string
		inRate   int
		outRate  int
		freq     float64
		wantLen  int
		wantTail int
		minAmp   float64
		maxAmp   float64
		freqTol  float64
	}{
		{
			name:     "48k to 16k preserves 1 khz",
			inRate:   48000,
			outRate:  16000,
			freq:     1000,
			wantLen:  4000,
			wantTail: 0,
			minAmp:   0.97,
			maxAmp:   1.0,
			freqTol:  0.5,
		},
		{
			name:     "44.1k to 16k preserves 1 khz",
			inRate:   44100,
			outRate:  16000,
			freq:     1000,
			wantLen:  4000,
			wantTail: 1,
			minAmp:   0.95,
			maxAmp:   1.0,
			freqTol:  1.0,
		},
		{
			name:     "16k to 48k preserves 1 khz",
			inRate:   16000,
			outRate:  48000,
			freq:     1000,
			wantLen:  12000,
			wantTail: 2,
			minAmp:   0.95,
			maxAmp:   1.0,
			freqTol:  0.5,
		},
		{
			name:     "24k to 48k preserves 1 khz",
			inRate:   24000,
			outRate:  48000,
			freq:     1000,
			wantLen:  12000,
			wantTail: 1,
			minAmp:   0.97,
			maxAmp:   1.0,
			freqTol:  0.5,
		},
		{
			name:     "identity 16k keeps 1 khz",
			inRate:   16000,
			outRate:  16000,
			freq:     1000,
			wantLen:  4000,
			wantTail: 0,
			minAmp:   0.99,
			maxAmp:   1.0,
			freqTol:  0.5,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const duration = 250 * time.Millisecond
			inLen := int(float64(tc.inRate) * duration.Seconds())
			in := sine(tc.freq, float64(tc.inRate), inLen, 1)

			r, err := NewResampler(tc.inRate, tc.outRate)
			require.NoError(t, err)
			streamed := r.Process(nil, in)
			tail := r.Flush(nil)
			all := append(slices.Clone(streamed), tail...)

			require.Len(t, tail, tc.wantTail)
			require.Len(t, all, tc.wantLen)

			freq := estimateFrequency(all, tc.outRate)
			amp := toneAmplitude(all, tc.outRate, tc.freq)
			t.Logf("%s: len=%d tail=%d freq=%.3f Hz amp=%.4f", tc.name, len(all), len(tail), freq, amp)

			assert.InDelta(t, tc.freq, freq, tc.freqTol)
			assert.GreaterOrEqual(t, amp, tc.minAmp)
			assert.LessOrEqual(t, amp, tc.maxAmp)
		})
	}
}

func TestResampleAliasSuppression48kTo16k(t *testing.T) {
	const (
		inRate    = 48000
		outRate   = 16000
		duration  = 250 * time.Millisecond
		inputFreq = 10000 // folds to 6000 Hz at 16 kHz
		aliasFreq = 6000
	)
	n := int(inRate * duration.Seconds())

	passband, err := Resample(sine(1000, inRate, n, 1), inRate, outRate)
	require.NoError(t, err)
	aliased, err := Resample(sine(inputFreq, inRate, n, 1), inRate, outRate)
	require.NoError(t, err)

	passAmp := toneAmplitude(passband, outRate, 1000)
	aliasAmp := toneAmplitude(aliased, outRate, aliasFreq)
	harmAmp := toneAmplitude(passband, outRate, 2000)
	aliasGain := aliasAmp / passAmp
	harmGain := harmAmp / passAmp
	suppressionDB := -20 * math.Log10(aliasGain)
	t.Logf(
		"48k->16k: passband amp=%.4f, 10 kHz alias (6 kHz) amp=%.4f, gain=%.4f (%.2f dB suppression), 2 kHz harmonic gain=%.6f",
		passAmp,
		aliasAmp,
		aliasGain,
		suppressionDB,
		harmGain,
	)

	assert.Greater(t, passAmp, 0.98)
	assert.Less(t, aliasGain, 0.52)
	assert.Greater(t, suppressionDB, 5.0)
	assert.Less(t, harmGain, 1e-3)
}

func TestResampleAliasSuppression32kTo16k(t *testing.T) {
	// The 2-sample box low-pass is the deliberate trade-off for speech described
	// in docs/ai/architecture/audio-pipeline.md; this fixes its measured
	// suppression (theoretical cos(pi*10k/32k) ~= 0.556, ~5.1 dB).
	const (
		inRate    = 32000
		outRate   = 16000
		duration  = 250 * time.Millisecond
		inputFreq = 10000 // folds to 6000 Hz at 16 kHz
		aliasFreq = 6000
	)
	n := int(inRate * duration.Seconds())

	passband, err := Resample(sine(1000, inRate, n, 1), inRate, outRate)
	require.NoError(t, err)
	aliased, err := Resample(sine(inputFreq, inRate, n, 1), inRate, outRate)
	require.NoError(t, err)

	passAmp := toneAmplitude(passband, outRate, 1000)
	aliasAmp := toneAmplitude(aliased, outRate, aliasFreq)
	aliasGain := aliasAmp / passAmp
	suppressionDB := -20 * math.Log10(aliasGain)
	t.Logf(
		"32k->16k: passband amp=%.4f, 10 kHz alias (6 kHz) amp=%.4f, gain=%.4f (%.2f dB suppression)",
		passAmp,
		aliasAmp,
		aliasGain,
		suppressionDB,
	)

	assert.Greater(t, passAmp, 0.98)
	assert.Less(t, aliasGain, 0.58)
	assert.Greater(t, suppressionDB, 4.8)
}

func TestResampleQuality44k1To16k(t *testing.T) {
	const (
		inRate   = 44100
		outRate  = 16000
		duration = 250 * time.Millisecond
	)
	n := int(inRate * duration.Seconds())

	out, err := Resample(sine(1000, inRate, n, 1), inRate, outRate)
	require.NoError(t, err)
	amp := toneAmplitude(out, outRate, 1000)
	second := toneAmplitude(out, outRate, 2000) / amp
	third := toneAmplitude(out, outRate, 3000) / amp
	freq := estimateFrequency(out, outRate)

	aliased, err := Resample(sine(10000, inRate, n, 1), inRate, outRate)
	require.NoError(t, err)
	// Decimation by 3 (intermediate rate 14.7 kHz) folds 10 kHz to 4.7 kHz;
	// resampling preserves the absolute frequency.
	const foldedFreq = 4700.0
	aliasAmp := toneAmplitude(aliased, outRate, foldedFreq)
	aliasGain := aliasAmp / amp
	t.Logf(
		"44.1k->16k: len=%d freq=%.3f Hz amp=%.4f, 2 kHz harmonics=%.6f, 3 kHz harmonics=%.6f, 10 kHz input folded to %.0f Hz amp=%.4f, gain=%.4f (%.2f dB suppression)",
		len(out),
		freq,
		amp,
		second,
		third,
		foldedFreq,
		aliasAmp,
		aliasGain,
		-20*math.Log10(aliasGain),
	)

	assert.InDelta(t, 1000, freq, 1.0)
	assert.Greater(t, amp, 0.95)
	assert.Less(t, second, 1e-3)
	assert.Less(t, third, 1e-3)
	assert.Less(t, aliasGain, 0.33)
	assert.Greater(t, -20*math.Log10(aliasGain), 9.0)
}

func TestResamplerStreamingMatchesSingle(t *testing.T) {
	tests := []struct {
		name    string
		inRate  int
		outRate int
	}{
		{name: "48k to 16k", inRate: 48000, outRate: 16000},
		{name: "44.1k to 16k", inRate: 44100, outRate: 16000},
		{name: "16k to 48k", inRate: 16000, outRate: 48000},
		{name: "24k to 48k", inRate: 24000, outRate: 48000},
		{name: "48k to 44.1k", inRate: 48000, outRate: 44100},
	}
	patterns := []struct {
		name string
		size int
	}{
		{name: "one sample", size: 1},
		{name: "five samples", size: 5},
		{name: "odd chunk", size: 137},
		{name: "1024 samples", size: 1024},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := make([]float32, tc.inRate/4)
			for i := range in {
				phi := 2 * math.Pi * 440 * float64(i) / float64(tc.inRate)
				in[i] = float32(0.6*math.Sin(phi) + 0.3*math.Sin(3*phi))
			}
			want, err := Resample(in, tc.inRate, tc.outRate)
			require.NoError(t, err)
			require.NotEmpty(t, want)

			for _, p := range patterns {
				t.Run(p.name, func(t *testing.T) {
					r, err := NewResampler(tc.inRate, tc.outRate)
					require.NoError(t, err)
					var got []float32
					for off := 0; off < len(in); off += p.size {
						got = r.Process(got, in[off:min(off+p.size, len(in))])
					}
					got = r.Flush(got)
					require.Equal(t, want, got)
				})
			}

			t.Run("process then flush", func(t *testing.T) {
				r, err := NewResampler(tc.inRate, tc.outRate)
				require.NoError(t, err)
				streamed := r.Process(nil, in)
				require.LessOrEqual(t, len(streamed), len(want))
				require.Equal(t, want[:len(streamed)], streamed)
				tail := r.Flush(slices.Clone(streamed))
				require.Equal(t, want, tail)
				t.Logf("tail pending before flush: %d samples", len(want)-len(streamed))
			})

			t.Run("reusable after flush", func(t *testing.T) {
				r, err := NewResampler(tc.inRate, tc.outRate)
				require.NoError(t, err)
				first := r.Flush(r.Process(nil, in))
				second := r.Flush(r.Process(nil, in))
				require.Equal(t, want, first)
				require.Equal(t, want, second)
			})
		})
	}
}

func TestScaleEstimate(t *testing.T) {
	tests := []struct {
		name    string
		n       int
		mul     int
		div     int
		want    int
		wantErr error
	}{
		{name: "empty", n: 0, mul: MaxSampleRate, div: MinSampleRate, want: 0},
		{name: "upsample", n: 480, mul: 16000, div: 48000, want: 162},
		{name: "downsample", n: 48000, mul: 16000, div: 48000, want: 16002},
		{name: "multiplication overflow", n: math.MaxInt, mul: math.MaxInt, div: MinSampleRate, wantErr: ErrTooLarge},
		{name: "huge result overflow", n: math.MaxInt / 2, mul: MaxSampleRate, div: 1, wantErr: ErrTooLarge},
		{name: "zero multiplier", n: 10, mul: 0, div: 16000, wantErr: ErrTooLarge},
		{name: "zero divisor", n: 10, mul: 16000, div: 0, wantErr: ErrTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := scaleEstimate(tc.n, tc.mul, tc.div)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestResamplerEmptyAndReset(t *testing.T) {
	r, err := NewResampler(48000, 16000)
	require.NoError(t, err)

	assert.Empty(t, r.Process(nil, nil))
	assert.Empty(t, r.Process([]float32{}, []float32{}))
	assert.Empty(t, r.Flush(nil))

	in := sine(1000, 48000, 4800, 1)
	out := r.Flush(r.Process(nil, in))
	require.NotEmpty(t, out)
	assert.Empty(t, r.Flush(nil))

	r.Process(nil, in[:1234])
	r.Reset()
	got := r.Flush(r.Process(nil, in))
	require.Equal(t, out, got)
}

func TestResamplerFlushPartialGroup(t *testing.T) {
	in := []float32{0.2, 0.4, 0.6, 0.8}
	got, err := Resample(in, 48000, 16000)
	require.NoError(t, err)
	// 3 samples form the first group; the last sample is averaged on its own.
	requireSamples(t, []float32{0.4, 0.8}, got, 1e-6)
}

func TestToPlayback(t *testing.T) {
	mono := sine(1000, 22050, 2205, 0.5)
	resampled, err := Resample(mono, 22050, 48000)
	require.NoError(t, err)
	require.NotEmpty(t, resampled)

	tests := []struct {
		name     string
		channels int
		inRate   int
		outRate  int
		wantLen  int
		wantErr  error
	}{
		{name: "mono", channels: 1, inRate: 22050, outRate: 48000, wantLen: len(resampled)},
		{name: "stereo", channels: 2, inRate: 22050, outRate: 48000, wantLen: len(resampled) * 2},
		{name: "three channels", channels: 3, inRate: 22050, outRate: 48000, wantLen: len(resampled) * 3},
		{name: "invalid channels", channels: 0, inRate: 22050, outRate: 48000, wantErr: ErrInvalidChannels},
		{name: "invalid input rate", channels: 2, inRate: 0, outRate: 48000, wantErr: ErrInvalidSampleRate},
		{name: "invalid output rate", channels: 2, inRate: 22050, outRate: 0, wantErr: ErrInvalidSampleRate},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ToPlayback(mono, tc.inRate, tc.outRate, tc.channels)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Len(t, got, tc.wantLen)
			for i, s := range resampled {
				for c := range tc.channels {
					require.Equal(t, s, got[i*tc.channels+c])
				}
			}
		})
	}
}

func TestToPlaybackDownmixRoundTrip(t *testing.T) {
	mono := sine(440, 24000, 2400, 0.5)
	interleaved, err := ToPlayback(mono, 24000, 48000, 2)
	require.NoError(t, err)
	got := make([]float32, len(interleaved)/2)
	require.NoError(t, Downmix(got, interleaved, 2))
	want, err := Resample(mono, 24000, 48000)
	require.NoError(t, err)
	requireSamples(t, want, got, 1e-6)
}

func ExampleResample() {
	in := sine(1000, 48000, 480, 1) // 10 ms at 48 kHz
	out, err := Resample(in, 48000, 16000)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(out))
	// Output: 160
}
