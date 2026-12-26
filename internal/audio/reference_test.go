package audio

import (
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// legacyReferenceRead is the pre-continuity ReferenceReader.Read sample path,
// used by tests to prove ReadWithStatus keeps it bit-exact.
func legacyReferenceRead(r *ReferenceReader, dst []float32) {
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

func TestReferenceRingCapacity(t *testing.T) {
	tests := []struct {
		name     string
		rate     int
		channels int
		window   time.Duration
		want     int
	}{
		{name: "48k stereo default window", rate: 48000, channels: 2, window: DefaultReferenceRingWindow, want: 48000},
		{name: "44.1k mono 100 ms", rate: 44100, channels: 1, window: 100 * time.Millisecond, want: 4410},
		{name: "8k mono 1 ms", rate: 8000, channels: 1, window: time.Millisecond, want: 8},
		{name: "zero rate clamps to one", rate: 0, channels: 2, window: time.Second, want: 1},
		{name: "zero channels clamps to one", rate: 48000, channels: 0, window: time.Second, want: 1},
		{name: "zero window clamps to one", rate: 48000, channels: 2, window: 0, want: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ReferenceRingCapacity(tc.rate, tc.channels, tc.window))
		})
	}
}

func TestReferenceRingReadWriteAndUnderrun(t *testing.T) {
	ring := NewReferenceRing(8)
	require.Equal(t, 8, ring.Capacity())

	dst := make([]float32, 4)
	require.Zero(t, ring.Read(dst, 1))
	require.Equal(t, uint64(4), ring.Stats().Underrun)

	ring.PushRender([]float32{1, 2, 3, 4})
	n := ring.Read(dst, 1)
	require.Equal(t, 4, n)
	require.Equal(t, []float32{1, 2, 3, 4}, dst)
	require.Equal(t, uint64(4), ring.Stats().Underrun)
	require.Zero(t, ring.Stats().Buffered)

	// Read requests more than available: the ring returns a short count and
	// counts the missing samples as underrun.
	ring.PushRender([]float32{5, 6})
	n = ring.Read(dst, 1)
	require.Equal(t, 2, n)
	require.Equal(t, []float32{5, 6}, dst[:n])
	require.Equal(t, uint64(6), ring.Stats().Underrun)
}

func TestReferenceRingFrameAlignment(t *testing.T) {
	t.Run("partial frame waits", func(t *testing.T) {
		ring := NewReferenceRing(8)
		ring.PushRender([]float32{1, 2, 3, 4}) // two stereo frames
		dst := make([]float32, 2)
		require.Equal(t, 2, ring.Read(dst, 2))
		require.Equal(t, []float32{1, 2}, dst)
		require.Equal(t, 2, ring.Read(dst, 2))
		require.Equal(t, []float32{3, 4}, dst)
		require.Zero(t, ring.Read(dst, 2))
		require.Equal(t, uint64(2), ring.Stats().Underrun)
	})

	t.Run("unaligned read length floors to frames", func(t *testing.T) {
		ring := NewReferenceRing(8)
		ring.PushRender([]float32{1, 2, 3, 4, 5, 6})
		dst := make([]float32, 3)
		require.Equal(t, 2, ring.Read(dst, 2))
		require.Equal(t, []float32{1, 2, 0}, dst)
		require.Equal(t, uint64(1), ring.Stats().Underrun)
	})
}

func TestReferenceRingDropOldest(t *testing.T) {
	t.Run("mono overflow drops oldest samples", func(t *testing.T) {
		ring := NewReferenceRing(8)
		ring.PushRender([]float32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
		dst := make([]float32, 8)
		require.Equal(t, 8, ring.Read(dst, 1))
		require.Equal(t, []float32{5, 6, 7, 8, 9, 10, 11, 12}, dst)
		require.Equal(t, uint64(4), ring.Stats().Dropped)
	})

	t.Run("stereo overflow drops whole frames", func(t *testing.T) {
		ring := NewReferenceRing(6) // three stereo frames
		pushFrames := func(start, count int) {
			samples := make([]float32, 0, count*2)
			for f := start; f < start+count; f++ {
				samples = append(samples, float32(2*f), float32(2*f+1))
			}
			ring.PushRender(samples)
		}
		pushFrames(0, 3)
		pushFrames(3, 2) // 10 samples written, capacity 6 -> 4 samples (2 frames) dropped
		dst := make([]float32, 6)
		require.Equal(t, 6, ring.Read(dst, 2))
		require.Equal(t, []float32{4, 5, 6, 7, 8, 9}, dst)
		require.Equal(t, uint64(4), ring.Stats().Dropped)
	})

	t.Run("overflow with odd capacity skips to a frame boundary", func(t *testing.T) {
		ring := NewReferenceRing(5)                  // not a multiple of the stereo frame size
		ring.PushRender([]float32{0, 1, 2, 3, 4, 5}) // three stereo frames
		dst := make([]float32, 4)
		require.Equal(t, 4, ring.Read(dst, 2))
		require.Equal(t, []float32{2, 3, 4, 5}, dst)
		require.Equal(t, uint64(2), ring.Stats().Dropped)
	})

	t.Run("single push larger than capacity keeps the tail", func(t *testing.T) {
		ring := NewReferenceRing(4)
		ring.PushRender([]float32{1, 2, 3, 4, 5, 6})
		dst := make([]float32, 4)
		require.Equal(t, 4, ring.Read(dst, 1))
		require.Equal(t, []float32{3, 4, 5, 6}, dst)
		require.Equal(t, uint64(2), ring.Stats().Dropped)
	})
}

func TestReferenceRingPushRenderAllocs(t *testing.T) {
	ring := NewReferenceRing(4096)
	samples := make([]float32, 480)
	for i := range samples {
		samples[i] = float32(i) * 0.001
	}
	allocs := testing.AllocsPerRun(100, func() {
		ring.PushRender(samples)
	})
	require.Zero(t, allocs)
}

func TestReferenceRingConcurrentProducerConsumer(t *testing.T) {
	ring := NewReferenceRing(64)
	const totalFrames = 4000
	done := make(chan struct{})
	go func() {
		defer close(done)
		frame := []float32{1, 1}
		for f := 0; f < totalFrames; f++ {
			ring.PushRender(frame)
			if f%32 == 0 {
				runtime.Gosched()
			}
		}
	}()

	dst := make([]float32, 8)
	readSamples := 0
	for {
		n := ring.Read(dst, 2)
		if n == 0 {
			select {
			case <-done:
				n = ring.Read(dst, 2)
				if n == 0 {
					goto drained
				}
			default:
				runtime.Gosched()
				continue
			}
		}
		require.Zero(t, n%2, "read must return whole stereo frames")
		for _, v := range dst[:n] {
			require.Contains(t, []float32{0, 1}, v)
		}
		readSamples += n
	}
drained:
	stats := ring.Stats()
	require.Equal(t, totalFrames*2, readSamples+int(stats.Dropped))
	require.Zero(t, stats.Buffered)
}

func TestReferenceReaderSameRate(t *testing.T) {
	ring := NewReferenceRing(64)
	ring.PushRender([]float32{1, 3, 2, 4}) // two stereo frames
	reader, err := NewReferenceReader(ring, 48000, 2, 48000)
	require.NoError(t, err)

	dst := make([]float32, 4)
	reader.Read(dst)
	require.InDeltaSlice(t, []float32{2, 3, 0, 0}, dst, 1e-6)
	require.Equal(t, uint64(4), ring.Stats().Underrun)
}

func TestReferenceReaderResamplesAndDownmixes(t *testing.T) {
	const (
		inRate   = 24000
		outRate  = 48000
		inFrames = 2400 // 100 ms
	)
	mono := testSignal(inFrames)
	interleaved := make([]float32, inFrames*2)
	for i, v := range mono {
		interleaved[i*2] = v
		interleaved[i*2+1] = v
	}
	ring := NewReferenceRing(len(interleaved))
	ring.PushRender(interleaved)
	reader, err := NewReferenceReader(ring, inRate, 2, outRate)
	require.NoError(t, err)

	want, err := Resample(mono, inRate, outRate)
	require.NoError(t, err)
	// Process (without Flush) emits 2N-1 samples; the flushed tail is the last
	// sample held. The live reference stream never flushes.
	wantLen := inFrames*2 - 1
	require.GreaterOrEqual(t, len(want), wantLen)

	got := make([]float32, 0, wantLen)
	chunk := make([]float32, 480)
	for len(got) < wantLen {
		reader.Read(chunk)
		got = append(got, chunk...)
	}
	require.InDeltaSlice(t, want[:wantLen], got[:wantLen], 1e-5)

	// Streaming in smaller chunks gives the same output.
	ring2 := NewReferenceRing(len(interleaved))
	ring2.PushRender(interleaved)
	reader2, err := NewReferenceReader(ring2, inRate, 2, outRate)
	require.NoError(t, err)
	got = got[:0]
	small := make([]float32, 17)
	for len(got) < wantLen {
		reader2.Read(small)
		got = append(got, small...)
	}
	require.InDeltaSlice(t, want[:wantLen], got[:wantLen], 1e-5)
}

func TestReferenceReaderUnderrunIsSilence(t *testing.T) {
	tests := []struct {
		name     string
		inRate   int
		channels int
	}{
		{name: "mono same rate", inRate: 48000, channels: 1},
		{name: "stereo same rate", inRate: 48000, channels: 2},
		{name: "stereo resampled", inRate: 44100, channels: 2},
		{name: "mono upsampled", inRate: 24000, channels: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ring := NewReferenceRing(8)
			reader, err := NewReferenceReader(ring, tc.inRate, tc.channels, 48000)
			require.NoError(t, err)
			dst := make([]float32, 480)
			for i := range dst {
				dst[i] = 1
			}
			reader.Read(dst)
			for i, v := range dst {
				require.Zero(t, v, "sample %d", i)
			}
			require.Positive(t, ring.Stats().Underrun)
		})
	}
}

func TestReferenceReaderReadStatus(t *testing.T) {
	t.Run("first read discontinuous then continuous", func(t *testing.T) {
		ring := NewReferenceRing(64)
		ring.PushRender([]float32{1, 3, 2, 4, 5, 7, 6, 8}) // four stereo frames
		reader, err := NewReferenceReader(ring, 48000, 2, 48000)
		require.NoError(t, err)
		dst := make([]float32, 2)
		status := reader.ReadWithStatus(dst)
		require.True(t, status.Discontinuous)
		require.Zero(t, status.UnderrunSamples)
		require.Zero(t, status.DroppedSamples)
		require.InDeltaSlice(t, []float32{2, 3}, dst, 1e-6)

		status = reader.ReadWithStatus(dst)
		require.False(t, status.Discontinuous, "continuous full reads are not a discontinuity")
		require.Zero(t, status.UnderrunSamples)
		require.Zero(t, status.DroppedSamples)
		require.InDeltaSlice(t, []float32{6, 7}, dst, 1e-6)
	})

	t.Run("partial underrun is discontinuous", func(t *testing.T) {
		ring := NewReferenceRing(64)
		ring.PushRender([]float32{4, 4, 6, 6}) // two stereo frames, request four mono samples
		reader, err := NewReferenceReader(ring, 48000, 2, 48000)
		require.NoError(t, err)
		dst := make([]float32, 4)
		status := reader.ReadWithStatus(dst)
		require.True(t, status.Discontinuous)
		require.Positive(t, status.UnderrunSamples)
		require.Zero(t, status.DroppedSamples)
		require.InDeltaSlice(t, []float32{4, 6, 0, 0}, dst, 1e-6)
	})

	t.Run("resampled partial underrun is discontinuous", func(t *testing.T) {
		ring := NewReferenceRing(1024)
		interleaved := make([]float32, 200) // 100 stereo frames at 24 kHz
		for i := range interleaved {
			interleaved[i] = 0.5
		}
		ring.PushRender(interleaved)
		reader, err := NewReferenceReader(ring, 24000, 2, 48000)
		require.NoError(t, err)
		dst := make([]float32, 480)
		status := reader.ReadWithStatus(dst)
		require.True(t, status.Discontinuous)
		require.Positive(t, status.UnderrunSamples)
		require.Positive(t, dst[0], "available reference samples are still returned")

		// A continuous read after the gap must not contain pending samples
		// from before the underrun and is reported as continuous.
		ring.PushRender(interleaved)
		ring.PushRender(interleaved)
		ring.PushRender(interleaved)
		status = reader.ReadWithStatus(dst)
		require.False(t, status.Discontinuous)
		require.Zero(t, status.UnderrunSamples)
		require.InDelta(t, 0.5, dst[len(dst)-1], 1e-6)
	})

	t.Run("producer overwrite is discontinuous even with a full read", func(t *testing.T) {
		ring := NewReferenceRing(8) // 4 stereo frames
		ring.PushRender([]float32{0, 0, 1, 1, 2, 2, 3, 3})
		reader, err := NewReferenceReader(ring, 48000, 2, 48000)
		require.NoError(t, err)
		// Overwrite three older frames before reading: 7 frames pushed total, 4 kept.
		ring.PushRender([]float32{4, 4, 5, 5, 6, 6})
		dst := make([]float32, 4)
		status := reader.ReadWithStatus(dst)
		require.True(t, status.Discontinuous)
		require.Positive(t, status.DroppedSamples)
		require.Zero(t, status.UnderrunSamples, "the read itself is full but the timeline jumped")
		require.InDeltaSlice(t, []float32{3, 4, 5, 6}, dst, 1e-6)
	})
}

func TestReferenceReaderLegacySamplePathAndLookahead(t *testing.T) {
	t.Run("consecutive 441-sample 44.1k blocks treat missing lookahead as benign", func(t *testing.T) {
		const blockFrames = 441
		ringA := NewReferenceRing(4096)
		ringB := NewReferenceRing(4096)
		readerA, err := NewReferenceReader(ringA, 44100, 2, 48000)
		require.NoError(t, err)
		readerB, err := NewReferenceReader(ringB, 44100, 2, 48000)
		require.NoError(t, err)
		block := make([]float32, blockFrames*2)
		for i := range block {
			block[i] = float32((i%200)-100) / 100
		}
		dstA := make([]float32, 480)
		dstB := make([]float32, 480)
		lookaheadSeen := false
		for i := range 20 {
			ringA.PushRender(block)
			ringB.PushRender(block)
			status := readerA.ReadWithStatus(dstA)
			legacyReferenceRead(readerB, dstB)
			require.Equal(t, dstB, dstA, "block %d sample path", i)
			if i == 0 {
				require.True(t, status.Discontinuous, "first read")
				continue
			}
			require.False(t, status.Discontinuous, "block %d must not be a discontinuity: %+v", i, status)
			require.Zero(t, status.UnderrunSamples, "block %d missing output: %+v", i, status)
			if status.LookaheadSamples > 0 {
				lookaheadSeen = true
			}
		}
		require.True(t, lookaheadSeen, "consecutive 441 blocks exercise benign lookahead shortage")
	})

	t.Run("missing output is discontinuous and matches legacy", func(t *testing.T) {
		ringA := NewReferenceRing(4096)
		ringB := NewReferenceRing(4096)
		short := make([]float32, 200*2) // 200 frames at 44.1k < needed
		for i := range short {
			short[i] = 0.25
		}
		ringA.PushRender(short)
		ringB.PushRender(short)
		dstA := make([]float32, 480)
		dstB := make([]float32, 480)
		status := readerForTest(t, ringA).ReadWithStatus(dstA)
		legacyReferenceRead(readerForTest(t, ringB), dstB)
		require.Equal(t, dstB, dstA)
		require.True(t, status.Discontinuous)
		require.Positive(t, status.UnderrunSamples)
	})

	t.Run("downsample missing output matches legacy and stays discontinuous", func(t *testing.T) {
		ringA := NewReferenceRing(4096)
		ringB := NewReferenceRing(4096)
		short := make([]float32, 500*2) // 500 stereo frames at 96k; output needs ~961
		for i := range short {
			short[i] = float32(i%13) / 13
		}
		ringA.PushRender(short)
		ringB.PushRender(short)
		readerA, err := NewReferenceReader(ringA, 96000, 2, 48000)
		require.NoError(t, err)
		readerB, err := NewReferenceReader(ringB, 96000, 2, 48000)
		require.NoError(t, err)
		dstA := make([]float32, 480)
		dstB := make([]float32, 480)
		status := readerA.ReadWithStatus(dstA)
		legacyReferenceRead(readerB, dstB)
		require.Equal(t, dstB, dstA)
		require.True(t, status.Discontinuous)
		require.Positive(t, status.UnderrunSamples)
	})

	t.Run("overwrite is discontinuous and matches legacy", func(t *testing.T) {
		const capacity = 16
		ringA := NewReferenceRing(capacity)
		ringB := NewReferenceRing(capacity)
		first := make([]float32, 10)
		second := make([]float32, 12)
		for i := range first {
			first[i] = float32(i)
		}
		for i := range second {
			second[i] = float32(i + 100)
		}
		ringA.PushRender(first)
		ringB.PushRender(first)
		ringA.PushRender(second)
		ringB.PushRender(second)
		dstA := make([]float32, 6)
		dstB := make([]float32, 6)
		status := readerForTest(t, ringA).ReadWithStatus(dstA)
		legacyReferenceRead(readerForTest(t, ringB), dstB)
		require.Equal(t, dstB, dstA)
		require.True(t, status.Discontinuous)
		require.Positive(t, status.DroppedSamples)
	})
}

func readerForTest(t *testing.T, ring *ReferenceRing) *ReferenceReader {
	t.Helper()
	reader, err := NewReferenceReader(ring, 48000, 2, 48000)
	require.NoError(t, err)
	return reader
}

func TestReferenceReaderValidation(t *testing.T) {
	ring := NewReferenceRing(16)
	tests := []struct {
		name     string
		ring     *ReferenceRing
		inRate   int
		channels int
		outRate  int
		wantErr  error
	}{
		{name: "nil ring", ring: nil, inRate: 48000, channels: 1, outRate: 48000, wantErr: ErrInvalidBuffer},
		{name: "zero channels", ring: ring, inRate: 48000, channels: 0, outRate: 48000, wantErr: ErrInvalidChannels},
		{name: "low input rate", ring: ring, inRate: 100, channels: 1, outRate: 48000, wantErr: ErrInvalidSampleRate},
		{name: "high output rate", ring: ring, inRate: 48000, channels: 1, outRate: 500000, wantErr: ErrInvalidSampleRate},
		{name: "valid", ring: ring, inRate: 44100, channels: 2, outRate: 48000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reader, err := NewReferenceReader(tc.ring, tc.inRate, tc.channels, tc.outRate)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, reader)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, reader)
		})
	}
}
