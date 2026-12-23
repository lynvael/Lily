package audio

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFramerConstants(t *testing.T) {
	assert.Equal(t, 512, FrameSize)
	assert.Equal(t, 16000, FrameRate)
	assert.Equal(t, 32*time.Millisecond, FrameDuration)
}

func TestFramerWrite(t *testing.T) {
	tests := []struct {
		name       string
		chunks     []int
		wantFrames int
	}{
		{name: "empty", chunks: []int{0}, wantFrames: 0},
		{name: "one sample", chunks: []int{1}, wantFrames: 0},
		{name: "short of one frame", chunks: []int{511}, wantFrames: 0},
		{name: "exactly one frame", chunks: []int{512}, wantFrames: 1},
		{name: "one frame and one sample", chunks: []int{513}, wantFrames: 1},
		{name: "exactly two frames", chunks: []int{1024}, wantFrames: 2},
		{name: "two frames and remainder", chunks: []int{1500}, wantFrames: 2},
		{name: "split across two writes", chunks: []int{100, 412}, wantFrames: 1},
		{name: "many small writes", chunks: []int{1, 3, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53, 59, 61, 67}, wantFrames: 1},
		{name: "mixed chunk sizes", chunks: []int{256, 256, 100, 412, 700, 300}, wantFrames: 3},
		{name: "empty write between frames", chunks: []int{512, 0, 512}, wantFrames: 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			total := 0
			for _, n := range tc.chunks {
				total += n
			}
			in := testSignal(total)
			f := NewFramer()
			var frames []Frame
			off := 0
			for _, n := range tc.chunks {
				frames = f.Write(frames, in[off:off+n])
				off += n
			}
			require.Len(t, frames, tc.wantFrames)
			for i := range frames {
				require.Equal(t, in[i*FrameSize:(i+1)*FrameSize], frames[i][:])
			}

			rem := total % FrameSize
			flushed := f.Flush(nil)
			if rem == 0 {
				assert.Empty(t, flushed)
				return
			}
			require.Len(t, flushed, 1)
			assert.Equal(t, in[total-rem:], flushed[0][:rem])
			for _, s := range flushed[0][rem:] {
				assert.Zero(t, s)
			}
		})
	}
}

func TestFramerReset(t *testing.T) {
	f := NewFramer()
	assert.Empty(t, f.Write(nil, testSignal(300)))
	f.Reset()

	in := testSignal(FrameSize)
	frames := f.Write(nil, in)
	require.Len(t, frames, 1)
	require.Equal(t, in, frames[0][:])
}

func TestFramerFlush(t *testing.T) {
	f := NewFramer()
	in := testSignal(600)
	frames := f.Write(nil, in)
	require.Len(t, frames, 1)
	require.Equal(t, in[:FrameSize], frames[0][:])

	flushed := f.Flush(nil)
	require.Len(t, flushed, 1)
	assert.Equal(t, in[FrameSize:], flushed[0][:88])
	for _, s := range flushed[0][88:] {
		assert.Zero(t, s)
	}

	assert.Empty(t, f.Flush(nil))
	assert.Empty(t, NewFramer().Flush(nil))

	next := testSignal(FrameSize)
	frames = f.Write(nil, next)
	require.Len(t, frames, 1)
	require.Equal(t, next, frames[0][:])
}

func TestFramerAppendsToDestination(t *testing.T) {
	f := NewFramer()
	dst := make([]Frame, 0, 2)
	in := testSignal(2 * FrameSize)
	dst = f.Write(dst, in[:FrameSize])
	dst = f.Write(dst, in[FrameSize:])
	require.Len(t, dst, 2)
	require.Equal(t, in[:FrameSize], dst[0][:])
	require.Equal(t, in[FrameSize:], dst[1][:])
}
