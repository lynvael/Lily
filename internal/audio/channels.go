package audio

import "fmt"

// Downmix averages interleaved samples across channels into mono and writes
// len(interleaved)/channels samples to dst, which must be exactly that long.
func Downmix(dst, interleaved []float32, channels int) error {
	if channels < 1 {
		return fmt.Errorf("%w: %d", ErrInvalidChannels, channels)
	}
	if len(interleaved)%channels != 0 {
		return fmt.Errorf("%w: %d samples, %d channels", ErrUnalignedSamples, len(interleaved), channels)
	}
	frames := len(interleaved) / channels
	if len(dst) != frames {
		return fmt.Errorf("%w: got %d, want %d", ErrInvalidBuffer, len(dst), frames)
	}
	downmix(dst, interleaved, channels)
	return nil
}

// Upmix duplicates each mono sample into every channel of interleaved dst,
// which must be len(mono)*channels long.
func Upmix(dst, mono []float32, channels int) error {
	if channels < 1 {
		return fmt.Errorf("%w: %d", ErrInvalidChannels, channels)
	}
	if len(dst) != len(mono)*channels {
		return fmt.Errorf("%w: got %d, want %d", ErrInvalidBuffer, len(dst), len(mono)*channels)
	}
	upmix(dst, mono, channels)
	return nil
}

func downmix(dst, interleaved []float32, channels int) {
	if channels == 1 {
		copy(dst, interleaved)
		return
	}
	for i := range dst {
		base := i * channels
		var sum float64
		for _, s := range interleaved[base : base+channels] {
			sum += float64(s)
		}
		dst[i] = float32(sum / float64(channels))
	}
}

func upmix(dst, mono []float32, channels int) {
	if channels == 1 {
		copy(dst, mono)
		return
	}
	for i, s := range mono {
		base := i * channels
		for c := range channels {
			dst[base+c] = s
		}
	}
}
