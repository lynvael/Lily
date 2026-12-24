package audio

import (
	"fmt"
	"math"
	"slices"
	"sync/atomic"
	"time"
)

// DefaultReferenceRingWindow is how much playback reference audio the ring
// keeps: ~500 ms absorbs device scheduling jitter and lag calibration history
// while bounding memory (48 kHz stereo: 192 KB).
const DefaultReferenceRingWindow = 500 * time.Millisecond

// ReferenceRingCapacity returns the interleaved sample capacity for a
// reference ring holding window of the given format, at least one sample.
func ReferenceRingCapacity(sampleRate, channels int, window time.Duration) int {
	if sampleRate < 1 || channels < 1 || window <= 0 {
		return 1
	}
	total := int64(sampleRate) * int64(channels) * int64(window) / int64(time.Second)
	if total < 1 {
		return 1
	}
	if total > math.MaxInt {
		return math.MaxInt
	}
	return int(total)
}

// ReferenceRingStats are the consumer-observed counters of a ReferenceRing.
type ReferenceRingStats struct {
	Dropped  uint64 // unread samples overwritten by the producer
	Underrun uint64 // requested samples not available at Read
	Buffered uint64 // samples currently held for the consumer
}

// ReferenceRing is a bounded single-producer/single-consumer ring of
// interleaved playback reference samples. The playback device callback calls
// PushRender (non-blocking and allocation-free); the echo canceller worker
// pulls samples with Read. On overflow the producer overwrites the oldest
// unread samples and Read skips them on a frame boundary, counting them as
// dropped. Read returns short counts when the producer is behind (the caller
// supplies silence) and counts missing samples as underrun.
//
// Samples are stored in atomic words so a single producer and a single
// consumer (SPSC) can run concurrently without a lock and stay race-free;
// indices wrap with modulo capacity, so capacity need not be a power of two.
type ReferenceRing struct {
	data    []atomic.Uint32
	written atomic.Uint64 // total samples pushed (producer-owned)
	read    atomic.Uint64 // total samples consumed (consumer-owned)
	dropped atomic.Uint64
	missing atomic.Uint64
}

// NewReferenceRing creates a ring holding capacity interleaved samples.
func NewReferenceRing(capacity int) *ReferenceRing {
	if capacity < 1 {
		capacity = 1
	}
	return &ReferenceRing{data: make([]atomic.Uint32, capacity)}
}

// Capacity returns the ring capacity in interleaved samples.
func (r *ReferenceRing) Capacity() int { return len(r.data) }

// PushRender appends samples (post-volume, interleaved in the playback
// format). It never blocks or allocates; when samples exceed the capacity the
// oldest tail of the ring is overwritten.
func (r *ReferenceRing) PushRender(samples []float32) {
	capN := uint64(len(r.data))
	if capN == 0 || len(samples) == 0 {
		return
	}
	w := r.written.Load()
	if n := uint64(len(samples)); n > capN {
		samples = samples[len(samples)-int(capN):]
		w += n - capN
	}
	for i, s := range samples {
		r.data[(w+uint64(i))%capN].Store(math.Float32bits(s))
	}
	r.written.Store(w + uint64(len(samples)))
}

// Read copies up to len(dst) oldest samples into dst and returns the count.
// align is the interleaved frame size (channel count): when the producer
// overwrote unread samples the consumer skips ahead on an align boundary.
// Samples requested but not available are not written and count as underrun.
func (r *ReferenceRing) Read(dst []float32, align int) int {
	if align < 1 {
		align = 1
	}
	capN := uint64(len(r.data))
	if capN == 0 || len(dst) == 0 {
		return 0
	}
	w := r.written.Load()
	rd := r.read.Load()
	if w-rd > capN {
		skipped := w - rd - capN
		if rem := skipped % uint64(align); rem != 0 {
			skipped += uint64(align) - rem
		}
		if skipped > w-rd {
			skipped = w - rd
		}
		rd += skipped
		r.dropped.Add(skipped)
	}
	n := min(uint64(len(dst)), w-rd)
	n -= n % uint64(align)
	for i := uint64(0); i < n; i++ {
		dst[i] = math.Float32frombits(r.data[(rd+i)%capN].Load())
	}
	r.read.Store(rd + n)
	if missing := uint64(len(dst)) - n; missing > 0 {
		r.missing.Add(missing)
	}
	return int(n)
}

// Stats returns the dropped/underrun counters and current occupancy.
func (r *ReferenceRing) Stats() ReferenceRingStats {
	w := r.written.Load()
	rd := r.read.Load()
	var buffered uint64
	if w > rd {
		buffered = min(w-rd, uint64(len(r.data)))
	}
	return ReferenceRingStats{
		Dropped:  r.dropped.Load(),
		Underrun: r.missing.Load(),
		Buffered: buffered,
	}
}

// ReferenceReader converts the interleaved playback reference stream in a
// ReferenceRing into mono samples at the echo canceller rate, downmixing
// channels and resampling when the negotiated playback format differs.
// Read always fills dst completely, writing silence when the ring underruns.
// It is single-consumer and not safe for concurrent use.
type ReferenceReader struct {
	ring      *ReferenceRing
	channels  int
	inRate    int
	outRate   int
	resampler *Resampler // nil when inRate == outRate
	raw       []float32
	mono      []float32
	pending   []float32
}

// NewReferenceReader builds a reader for the given negotiated playback format
// and target mono rate.
func NewReferenceReader(ring *ReferenceRing, inRate, channels, outRate int) (*ReferenceReader, error) {
	if !validSampleRate(inRate) || !validSampleRate(outRate) {
		return nil, fmt.Errorf("%w: %d -> %d", ErrInvalidSampleRate, inRate, outRate)
	}
	if channels < 1 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidChannels, channels)
	}
	if ring == nil {
		return nil, fmt.Errorf("%w: nil reference ring", ErrInvalidBuffer)
	}
	var resampler *Resampler
	if inRate != outRate {
		var err error
		if resampler, err = NewResampler(inRate, outRate); err != nil {
			return nil, err
		}
	}
	return &ReferenceReader{
		ring:      ring,
		channels:  channels,
		inRate:    inRate,
		outRate:   outRate,
		resampler: resampler,
	}, nil
}

// Read fills dst with mono samples at the output rate, oldest first. Underrun
// and startup samples are silence, never a short write.
func (r *ReferenceReader) Read(dst []float32) {
	if len(dst) == 0 {
		return
	}
	if r.resampler == nil && r.channels == 1 {
		n := r.ring.Read(dst, 1)
		clear(dst[n:])
		return
	}
	if r.resampler == nil {
		frames := len(dst)
		r.raw = slices.Grow(r.raw[:0], frames*r.channels)
		r.raw = r.raw[:frames*r.channels]
		n := r.ring.Read(r.raw, r.channels)
		clear(r.raw[n:])
		downmix(dst, r.raw, r.channels)
		return
	}
	r.pending = slices.Grow(r.pending, len(dst)+16)
	for len(r.pending) < len(dst) {
		inFrames := int(math.Ceil(float64(len(dst))*float64(r.inRate)/float64(r.outRate))) + 1
		rawLen := inFrames * r.channels
		r.raw = slices.Grow(r.raw[:0], rawLen)
		r.raw = r.raw[:rawLen]
		n := r.ring.Read(r.raw, r.channels)
		clear(r.raw[n:])
		r.mono = slices.Grow(r.mono[:0], inFrames)
		r.mono = r.mono[:inFrames]
		downmix(r.mono, r.raw, r.channels)
		r.pending = r.resampler.Process(r.pending, r.mono)
	}
	copy(dst, r.pending[:len(dst)])
	r.pending = r.pending[:copy(r.pending, r.pending[len(dst):])]
}
