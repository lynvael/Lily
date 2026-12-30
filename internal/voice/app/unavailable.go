package app

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"

	"github.com/lynvael/Lily/internal/voice/domain"
	"github.com/lynvael/Lily/internal/voice/ports"
)

// UnavailableBackend is the no-cgo/unavailable voice stub: the UI hides voice
// controls from Available=false and SetMicIntent returns an error.
type UnavailableBackend struct {
	volumeBits atomic.Uint64
}

// NewUnavailableBackend creates the unavailable voice backend with an initial
// clamped volume.
func NewUnavailableBackend(volume float64) *UnavailableBackend {
	backend := &UnavailableBackend{}
	backend.volumeBits.Store(math.Float64bits(clampUnavailableVolume(volume, 1)))
	return backend
}

func clampUnavailableVolume(volume, fallback float64) float64 {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return fallback
	}
	return math.Max(0, math.Min(1, volume))
}

func (b *UnavailableBackend) SetMicIntent(_ context.Context, sequence int64, enabled bool) (bool, error) {
	if sequence <= 0 {
		return false, fmt.Errorf("bootstrap: set mic intent: %w", ErrInvalidMicSequence)
	}
	if !enabled {
		return true, nil
	}
	return false, fmt.Errorf("bootstrap: enable mic: %w", ErrUnavailable)
}

func (b *UnavailableBackend) ListAudioDevices(context.Context) (ports.AudioDevices, error) {
	return ports.AudioDevices{
		Inputs:  []ports.AudioDevice{},
		Outputs: []ports.AudioDevice{},
	}, nil
}

func (b *UnavailableBackend) StartMicMonitor(context.Context, string) error {
	return fmt.Errorf("bootstrap: start mic monitor: %w", ErrUnavailable)
}

func (b *UnavailableBackend) StopMicMonitor(context.Context) error { return nil }

func (b *UnavailableBackend) StopPlayback(context.Context, string) error { return nil }

func (b *UnavailableBackend) GetVoiceDraft() VoiceDraftEvent {
	return VoiceDraftEvent{Status: domain.DraftIdle}
}

func (b *UnavailableBackend) DismissVoiceDraft(context.Context) error { return nil }

func (b *UnavailableBackend) GetVoiceStatus() VoiceStatus {
	return VoiceStatus{
		State:      domain.VoiceIdle,
		Available:  false,
		MicEnabled: false,
		Volume:     math.Float64frombits(b.volumeBits.Load()),
		Draft:      VoiceDraftEvent{Status: domain.DraftIdle},
	}
}

func (b *UnavailableBackend) SetVolume(volume float64) {
	if math.IsNaN(volume) || math.IsInf(volume, 0) {
		return
	}
	b.volumeBits.Store(math.Float64bits(math.Max(0, math.Min(1, volume))))
}
