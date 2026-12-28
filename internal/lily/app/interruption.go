package app

import (
	"context"

	lilyarbiter "github.com/lynvael/Lily/internal/lily/arbiter"
)

type (
	InterruptionPreparation = lilyarbiter.InterruptionPreparation
	InterruptionInput       = lilyarbiter.InterruptionInput
	InterruptionResult      = lilyarbiter.InterruptionResult
)

// PrepareInterruption snapshots interruption settings once at speech onset.
func (s *Service[Stream]) PrepareInterruption(ctx context.Context) (InterruptionPreparation, error) {
	return s.arbiter.PrepareInterruption(ctx)
}

// ResolveInterruption runs one interruption decision attempt against the
// prepared settings snapshot and returns the effective outcome for execution
// and usage recording.
func (s *Service[Stream]) ResolveInterruption(
	outer context.Context,
	prep InterruptionPreparation,
	in InterruptionInput,
) InterruptionResult {
	return s.arbiter.ResolveInterruption(outer, prep, in)
}
