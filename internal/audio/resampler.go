package audio

import (
	"fmt"
	"math"
)

// Resampler converts a mono float32 PCM stream between arbitrary sample rates
// in [MinSampleRate, MaxSampleRate].
//
// Downsampling first averages input samples in groups of
// ceil(inRate/outRate) (a box low-pass) and then linearly interpolates the
// averaged stream; 48 kHz -> 16 kHz is an exact 3-sample group average.
// Upsampling is linear interpolation only. The box low-pass is a deliberate
// trade-off for speech (cheap, no windowed sinc); measured alias suppression
// is ~5-10 dB, see docs/ai/architecture/audio-pipeline.md ("Capture, resampling and framing").
// Output lags the input by at most one intermediate sample
// (ceil(inRate/outRate) input samples); Flush emits the pending tail by
// holding the last sample and resets the stream. The output length may differ
// from n*outRate/inRate by 1-2 samples due to floating-point phase rounding
// and the flushed partial group.
//
// The zero value is not usable. A Resampler is not safe for concurrent use.
type Resampler struct {
	step      float64
	groupSize int
	sum       float64
	group     int
	prev      float32
	next      float64
	started   bool
}

const phaseEpsilon = 1e-12

// NewResampler builds a resampler from inRate to outRate.
func NewResampler(inRate, outRate int) (*Resampler, error) {
	if !validSampleRate(inRate) || !validSampleRate(outRate) {
		return nil, fmt.Errorf("%w: %d -> %d", ErrInvalidSampleRate, inRate, outRate)
	}
	groupSize := 1
	if inRate > outRate {
		groupSize = (inRate-1)/outRate + 1
	}
	step := float64(inRate) / (float64(groupSize) * float64(outRate))
	if groupSize < 1 || step <= 0 || step > 1 {
		return nil, fmt.Errorf("%w: %d -> %d", ErrInvalidSampleRate, inRate, outRate)
	}
	return &Resampler{
		step:      step,
		groupSize: groupSize,
	}, nil
}

func validSampleRate(rate int) bool {
	return rate >= MinSampleRate && rate <= MaxSampleRate
}

// Process converts src and appends the result to dst.
func (r *Resampler) Process(dst, src []float32) []float32 {
	if r.groupSize == 1 {
		for _, s := range src {
			dst = r.push(dst, s)
		}
		return dst
	}
	for _, s := range src {
		r.sum += float64(s)
		r.group++
		if r.group < r.groupSize {
			continue
		}
		avg := float32(r.sum / float64(r.groupSize))
		r.sum, r.group = 0, 0
		dst = r.push(dst, avg)
	}
	return dst
}

// Flush averages a partial input group (if any), emits the pending output tail
// by holding the last sample, and resets the resampler for a new stream.
func (r *Resampler) Flush(dst []float32) []float32 {
	if r.groupSize > 1 && r.group > 0 {
		avg := float32(r.sum / float64(r.group))
		r.sum, r.group = 0, 0
		dst = r.push(dst, avg)
	}
	if r.started {
		for r.next < 1-phaseEpsilon {
			dst = append(dst, r.prev)
			r.next += r.step
		}
	}
	r.Reset()
	return dst
}

// Reset discards buffered input and pending output.
func (r *Resampler) Reset() {
	r.sum = 0
	r.group = 0
	r.prev = 0
	r.next = 0
	r.started = false
}

// push feeds one intermediate-rate sample; step <= 1 guarantees at most one
// sample is consumed per call.
func (r *Resampler) push(dst []float32, s float32) []float32 {
	if !r.started {
		r.started = true
		r.prev = s
		r.next = r.step
		return append(dst, s)
	}
	prev := r.prev
	delta := s - prev
	for r.next < 1-phaseEpsilon {
		dst = append(dst, prev+delta*float32(r.next))
		r.next += r.step
	}
	if r.next <= 1+phaseEpsilon {
		dst = append(dst, s)
		r.next += r.step
	}
	r.prev = s
	r.next--
	return dst
}

// Resample converts samples from inRate to outRate in one call, including the
// flushed tail.
func Resample(samples []float32, inRate, outRate int) ([]float32, error) {
	r, err := NewResampler(inRate, outRate)
	if err != nil {
		return nil, err
	}
	capacity, err := scaleEstimate(len(samples), outRate, inRate)
	if err != nil {
		return nil, err
	}
	out := make([]float32, 0, capacity)
	out = r.Process(out, samples)
	return r.Flush(out), nil
}

// scaleEstimate returns n*mul/div+2 and guards against int64/int overflow.
func scaleEstimate(n, mul, div int) (int, error) {
	if n == 0 {
		return 0, nil
	}
	if mul <= 0 || div <= 0 || int64(n) > math.MaxInt64/int64(mul) {
		return 0, ErrTooLarge
	}
	est := int64(n)*int64(mul)/int64(div) + 2
	if est > int64(math.MaxInt) {
		return 0, ErrTooLarge
	}
	return int(est), nil
}

// ToPlayback resamples a mono clip from inRate to outRate and duplicates each
// sample across channels into an interleaved buffer.
func ToPlayback(mono []float32, inRate, outRate, channels int) ([]float32, error) {
	if channels < 1 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidChannels, channels)
	}
	resampled, err := Resample(mono, inRate, outRate)
	if err != nil {
		return nil, err
	}
	if channels == 1 {
		return resampled, nil
	}
	if len(resampled) > math.MaxInt/channels {
		return nil, ErrTooLarge
	}
	out := make([]float32, len(resampled)*channels)
	upmix(out, resampled, channels)
	return out, nil
}
