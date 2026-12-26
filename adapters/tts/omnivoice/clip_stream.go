package omnivoice

import (
	"io"
	"sync"

	"github.com/lynvael/Lily/internal/voice/ports"
)

// clipStream delivers one pre-decoded clip as a single-chunk stream.
type clipStream struct {
	mu     sync.Mutex
	clip   ports.AudioClip
	sent   bool
	closed bool
}

var _ ports.AudioClipStream = (*clipStream)(nil)

func newClipStream(clip ports.AudioClip) *clipStream {
	return &clipStream{clip: clip}
}

func (s *clipStream) Recv() (ports.AudioChunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.sent {
		return ports.AudioChunk{}, io.EOF
	}
	s.sent = true
	return ports.AudioChunk{
		Samples:    append([]float32(nil), s.clip.Samples...),
		SampleRate: s.clip.SampleRate,
	}, nil
}

func (s *clipStream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}
