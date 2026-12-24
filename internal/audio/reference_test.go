package audio

import (
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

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
