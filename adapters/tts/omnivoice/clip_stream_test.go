package omnivoice

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/ports"
)

func TestClipStreamRecv(t *testing.T) {
	t.Parallel()

	clip := ports.AudioClip{
		Samples:    []float32{0.5, -0.5},
		SampleRate: pcmSampleRate,
		Channels:   1,
	}
	stream := newClipStream(clip)

	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, []float32{0.5, -0.5}, chunk.Samples)
	require.Equal(t, pcmSampleRate, chunk.SampleRate)

	chunk.Samples[0] = 0.25
	require.Equal(t, float32(0.5), stream.clip.Samples[0])

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, stream.Close())
	require.NoError(t, stream.Close())
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}

func TestClipStreamCloseBeforeRecv(t *testing.T) {
	t.Parallel()

	stream := newClipStream(ports.AudioClip{
		Samples:    []float32{0.5},
		SampleRate: pcmSampleRate,
		Channels:   1,
	})
	require.NoError(t, stream.Close())

	_, err := stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}

func TestClipStreamEmptyClip(t *testing.T) {
	t.Parallel()

	stream := newClipStream(ports.AudioClip{SampleRate: pcmSampleRate})
	chunk, err := stream.Recv()
	require.NoError(t, err)
	require.Empty(t, chunk.Samples)
	require.Equal(t, pcmSampleRate, chunk.SampleRate)

	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)
}
