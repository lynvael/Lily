package omnivoice

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/lynvael/Lily/internal/platform/httpx"
	"github.com/lynvael/Lily/internal/voice/ports"
)

type pcmStream struct {
	ctx        context.Context
	cancel     context.CancelFunc
	body       io.ReadCloser
	closed     atomic.Bool
	closeOnce  sync.Once
	buf        []byte
	pending    byte
	hasPending bool
	eof        bool
}

var _ ports.AudioClipStream = (*pcmStream)(nil)

func newPCMStream(ctx context.Context, cancel context.CancelFunc, body io.ReadCloser) *pcmStream {
	return &pcmStream{
		ctx:    ctx,
		cancel: cancel,
		body:   body,
		buf:    make([]byte, streamReadBuffer),
	}
}

// Recv returns the next decoded mono chunk. After Close or at stream end it
// returns io.EOF; context cancellation returns the context error; an idle
// timeout returns ErrProviderUnavailable wrapping httpx.ErrIdleTimeout.
func (s *pcmStream) Recv() (ports.AudioChunk, error) {
	for {
		if s.closed.Load() || s.eof {
			return ports.AudioChunk{}, io.EOF
		}
		start := 0
		if s.hasPending {
			s.buf[0] = s.pending
			s.hasPending = false
			start = 1
		}
		n, readErr := s.body.Read(s.buf[start:])
		total := start + n
		if s.closed.Load() {
			return ports.AudioChunk{}, io.EOF
		}
		atEOF := errors.Is(readErr, io.EOF)
		if readErr != nil && !atEOF {
			if ctxErr := s.ctx.Err(); ctxErr != nil {
				return ports.AudioChunk{}, ctxErr
			}
			if errors.Is(readErr, httpx.ErrIdleTimeout) {
				return ports.AudioChunk{}, fmt.Errorf(
					"%w: omnivoice: pcm stream idle timeout: %w",
					ports.ErrProviderUnavailable,
					readErr,
				)
			}
			return ports.AudioChunk{}, fmt.Errorf(
				"%w: omnivoice: read pcm stream: %w",
				ports.ErrProviderUnavailable,
				readErr,
			)
		}
		raw := s.buf[:total]
		if total%2 == 1 {
			if atEOF {
				return ports.AudioChunk{}, fmt.Errorf(
					"%w: omnivoice: odd pcm payload length",
					ports.ErrProviderUnavailable,
				)
			}
			s.pending = raw[total-1]
			s.hasPending = true
			raw = raw[:total-1]
		}
		if atEOF {
			s.eof = true
		}
		if len(raw) == 0 {
			if atEOF {
				return ports.AudioChunk{}, io.EOF
			}
			continue
		}
		return ports.AudioChunk{Samples: pcmBytesToSamples(raw), SampleRate: pcmSampleRate}, nil
	}
}

// Close is idempotent: it cancels the request context, closes the response
// body and unblocks Recv (which then returns io.EOF).
func (s *pcmStream) Close() error {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		s.cancel()
		if s.body != nil {
			_ = s.body.Close()
		}
	})
	return nil
}

func decodePCM16Mono(data []byte) ([]float32, error) {
	if len(data)%2 != 0 {
		return nil, fmt.Errorf(
			"%w: omnivoice: odd pcm payload length %d",
			ports.ErrProviderUnavailable,
			len(data),
		)
	}
	return pcmBytesToSamples(data), nil
}

func pcmBytesToSamples(data []byte) []float32 {
	samples := make([]float32, len(data)/2)
	for i := range samples {
		value := int16(binary.LittleEndian.Uint16(data[2*i : 2*i+2]))
		samples[i] = float32(value) / 32768
	}
	return samples
}
