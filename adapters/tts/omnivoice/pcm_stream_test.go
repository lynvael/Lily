package omnivoice

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type readStep struct {
	data []byte
	err  error
}

type stepReader struct {
	steps      []readStep
	readHook   func()
	closeCount atomic.Int32
}

func (r *stepReader) Read(p []byte) (int, error) {
	if r.readHook != nil {
		r.readHook()
	}
	if len(r.steps) == 0 {
		return 0, io.EOF
	}
	step := r.steps[0]
	r.steps = r.steps[1:]
	n := copy(p, step.data)
	return n, step.err
}

func (r *stepReader) Close() error {
	r.closeCount.Add(1)
	return nil
}

func pcmLE(samples ...float32) []byte {
	data := make([]byte, len(samples)*2)
	for i, sample := range samples {
		value := int16(math.Round(float64(sample) * 32768))
		binary.LittleEndian.PutUint16(data[2*i:], uint16(value))
	}
	return data
}

func newTestPCMStream(
	t *testing.T,
	ctx context.Context,
	body io.ReadCloser,
) (*pcmStream, *atomic.Bool) {
	t.Helper()
	streamCtx, cancel := context.WithCancel(ctx)
	var canceled atomic.Bool
	stream := newPCMStream(streamCtx, func() {
		canceled.Store(true)
		cancel()
	}, body)
	t.Cleanup(cancel)
	return stream, &canceled
}

func TestPCMStreamRecv(t *testing.T) {
	t.Parallel()

	errRead := errors.New("boom")
	tests := []struct {
		name            string
		steps           []readStep
		wantChunks      [][]float32
		wantEndIs       []error
		wantMsgContains string
	}{
		{
			name:       "decodes complete samples then eof",
			steps:      []readStep{{data: pcmLE(0.5, -0.5)}},
			wantChunks: [][]float32{{0.5, -0.5}},
			wantEndIs:  []error{io.EOF},
		},
		{
			name:       "samples followed by eof in one read",
			steps:      []readStep{{data: pcmLE(0.25), err: io.EOF}},
			wantChunks: [][]float32{{0.25}},
			wantEndIs:  []error{io.EOF},
		},
		{
			name: "carries odd byte across reads",
			steps: []readStep{
				{data: pcmLE(0.5, 0.25)[:3]},
				{data: pcmLE(0.5, 0.25)[3:]},
			},
			wantChunks: [][]float32{{0.5}, {0.25}},
			wantEndIs:  []error{io.EOF},
		},
		{
			name:      "empty stream",
			steps:     []readStep{{err: io.EOF}},
			wantEndIs: []error{io.EOF},
		},
		{
			name:            "trailing odd byte at eof",
			steps:           []readStep{{data: append(pcmLE(0.5), 0x7f)}},
			wantChunks:      [][]float32{{0.5}},
			wantEndIs:       []error{ports.ErrProviderUnavailable},
			wantMsgContains: "odd pcm",
		},
		{
			name:            "single odd byte then eof",
			steps:           []readStep{{data: []byte{0x7f}}},
			wantEndIs:       []error{ports.ErrProviderUnavailable},
			wantMsgContains: "odd pcm",
		},
		{
			name:            "idle timeout",
			steps:           []readStep{{err: httpx.ErrIdleTimeout}},
			wantEndIs:       []error{ports.ErrProviderUnavailable, httpx.ErrIdleTimeout},
			wantMsgContains: "idle timeout",
		},
		{
			name:            "read error",
			steps:           []readStep{{err: errRead}},
			wantEndIs:       []error{ports.ErrProviderUnavailable, errRead},
			wantMsgContains: "read pcm stream",
		},
		{
			name: "multiple chunks",
			steps: []readStep{
				{data: pcmLE(0.5)},
				{data: pcmLE(-0.5)},
			},
			wantChunks: [][]float32{{0.5}, {-0.5}},
			wantEndIs:  []error{io.EOF},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stream, _ := newTestPCMStream(
				t,
				context.Background(),
				&stepReader{steps: tc.steps},
			)
			t.Cleanup(func() { _ = stream.Close() })

			var chunks [][]float32
			for {
				chunk, err := stream.Recv()
				if err != nil {
					for _, target := range tc.wantEndIs {
						require.ErrorIs(t, err, target)
					}
					if tc.wantMsgContains != "" {
						require.Contains(t, err.Error(), tc.wantMsgContains)
					}
					break
				}
				require.Equal(t, pcmSampleRate, chunk.SampleRate)
				chunks = append(chunks, chunk.Samples)
			}
			require.Equal(t, tc.wantChunks, chunks)
		})
	}
}

func TestPCMStreamRecvContextCancelWins(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	stream, _ := newTestPCMStream(
		t,
		ctx,
		&stepReader{steps: []readStep{{err: errors.New("boom")}}},
	)
	_, err := stream.Recv()
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ports.ErrProviderUnavailable)
}

func TestPCMStreamClose(t *testing.T) {
	t.Parallel()

	t.Run("idempotent and closes body", func(t *testing.T) {
		t.Parallel()
		body := &stepReader{steps: []readStep{{data: pcmLE(0.5)}}}
		stream, canceled := newTestPCMStream(t, context.Background(), body)

		chunk, err := stream.Recv()
		require.NoError(t, err)
		require.Equal(t, []float32{0.5}, chunk.Samples)

		require.NoError(t, stream.Close())
		require.NoError(t, stream.Close())
		require.True(t, canceled.Load())
		require.Equal(t, int32(1), body.closeCount.Load())

		_, err = stream.Recv()
		require.ErrorIs(t, err, io.EOF)
	})

	t.Run("close before recv", func(t *testing.T) {
		t.Parallel()
		body := &stepReader{steps: []readStep{{data: pcmLE(0.5)}}}
		stream, canceled := newTestPCMStream(t, context.Background(), body)
		require.NoError(t, stream.Close())
		require.True(t, canceled.Load())

		_, err := stream.Recv()
		require.ErrorIs(t, err, io.EOF)
		require.Equal(t, int32(1), body.closeCount.Load())
	})

	t.Run("close during read returns eof", func(t *testing.T) {
		t.Parallel()
		body := &stepReader{steps: []readStep{{data: pcmLE(0.5)}}}
		stream, _ := newTestPCMStream(t, context.Background(), body)
		body.readHook = func() { _ = stream.Close() }

		_, err := stream.Recv()
		require.ErrorIs(t, err, io.EOF)
	})

	t.Run("nil body is safe", func(t *testing.T) {
		t.Parallel()
		stream, canceled := newTestPCMStream(t, context.Background(), nil)
		require.NoError(t, stream.Close())
		require.True(t, canceled.Load())
	})
}

func TestDecodePCM16Mono(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		data            []byte
		want            []float32
		wantMsgContains string
	}{
		{
			name: "empty payload",
			data: []byte{},
			want: []float32{},
		},
		{
			name: "valid samples",
			data: pcmLE(0.5, -0.5, 0.25),
			want: []float32{0.5, -0.5, 0.25},
		},
		{
			name:            "odd payload length",
			data:            []byte{0x01, 0x02, 0x03},
			wantMsgContains: "odd pcm",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := decodePCM16Mono(tc.data)
			if tc.wantMsgContains != "" {
				require.ErrorIs(t, err, ports.ErrProviderUnavailable)
				require.Contains(t, err.Error(), tc.wantMsgContains)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestPCMBytesToSamples(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		data  []byte
		want  []float32
		delta float64
	}{
		{name: "empty", data: []byte{}, want: []float32{}, delta: 0},
		{name: "zero", data: []byte{0x00, 0x00}, want: []float32{0}, delta: 0},
		{name: "half", data: []byte{0x00, 0x40}, want: []float32{0.5}, delta: 0},
		{name: "negative half", data: []byte{0x00, 0xc0}, want: []float32{-0.5}, delta: 0},
		{name: "minimum", data: []byte{0x00, 0x80}, want: []float32{-1}, delta: 0},
		{
			name:  "maximum",
			data:  []byte{0xff, 0x7f},
			want:  []float32{32767.0 / 32768.0},
			delta: 1e-9,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := pcmBytesToSamples(tc.data)
			require.Len(t, got, len(tc.want))
			for i := range tc.want {
				require.InDelta(t, tc.want[i], got[i], tc.delta)
			}
		})
	}
}
