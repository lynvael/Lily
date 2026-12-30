// Package enginefactory resolves a profile on every build and delegates to the
// matching engine registry.
package enginefactory

import (
	"context"
	"fmt"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/settings/domain"
)

// ProfileLookup resolves engine profiles by kind and id.
type ProfileLookup interface {
	GetProfile(
		ctx context.Context,
		kind engines.EngineType,
		id engines.ProfileID,
	) (engines.Profile, error)
}

// Factory resolves the profile from the catalog on each Build and delegates to
// the engine registry for that kind.
type Factory[T any] struct {
	registry *engines.Registry[T]
	lookup   ProfileLookup
	kind     engines.EngineType
	deps     engines.BuildDeps
}

// New creates a profile-resolving engine factory.
func New[T any](
	registry *engines.Registry[T],
	lookup ProfileLookup,
	kind engines.EngineType,
	deps engines.BuildDeps,
) *Factory[T] {
	return &Factory[T]{
		registry: registry,
		lookup:   lookup,
		kind:     kind,
		deps:     deps,
	}
}

func (f *Factory[T]) Build(ctx context.Context, profileID engines.ProfileID) (T, error) {
	var zero T
	if f.lookup == nil {
		return zero, fmt.Errorf(
			"bootstrap: resolve %s profile %q: %w",
			f.kind,
			profileID,
			domain.ErrProfileNotFound,
		)
	}
	profile, err := f.lookup.GetProfile(ctx, f.kind, profileID)
	if err != nil {
		return zero, fmt.Errorf("bootstrap: resolve %s profile %q: %w", f.kind, profileID, err)
	}
	built, err := f.registry.Build(ctx, profile, f.deps)
	if err != nil {
		return zero, err
	}
	return built, nil
}
