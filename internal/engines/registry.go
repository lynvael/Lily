package engines

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

type entry[T any] struct {
	desc    Descriptor
	factory Factory[T]
}

// Registry is a concurrency-safe registry of factories for one engine kind.
type Registry[T any] struct {
	mu    sync.RWMutex
	kind  EngineType
	items map[EngineID]entry[T]
}

func NewRegistry[T any](kind EngineType) *Registry[T] {
	return &Registry[T]{kind: kind, items: map[EngineID]entry[T]{}}
}

// Register adds a factory under desc.EngineID. The descriptor kind must match
// the registry kind; duplicate EngineIDs are rejected.
func (r *Registry[T]) Register(desc Descriptor, factory Factory[T]) error {
	if desc.EngineID == "" {
		return fmt.Errorf("%w: empty engine id", ErrInvalidDescriptor)
	}
	if desc.Type != r.kind {
		return fmt.Errorf("%w: descriptor type %q, registry kind %q", ErrKindMismatch, desc.Type, r.kind)
	}
	if factory == nil {
		return fmt.Errorf("%w: nil factory for engine %q", ErrInvalidDescriptor, desc.EngineID)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[desc.EngineID]; exists {
		return fmt.Errorf("%w: engine %q", ErrDuplicateEngine, desc.EngineID)
	}
	r.items[desc.EngineID] = entry[T]{desc: desc, factory: factory}
	return nil
}

// Lookup returns the descriptor registered under id.
func (r *Registry[T]) Lookup(id EngineID) (Descriptor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.items[id]
	return e.desc, ok
}

// List returns copies of all descriptors sorted by EngineID.
func (r *Registry[T]) List() []Descriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Descriptor, 0, len(r.items))
	for _, e := range r.items {
		out = append(out, e.desc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EngineID < out[j].EngineID })
	return out
}

// Build resolves the profile secret and calls the registered factory outside
// the lock. Each Build returns a fresh instance; the registry never caches or
// closes engines.
func (r *Registry[T]) Build(ctx context.Context, profile Profile, deps BuildDeps) (T, error) {
	var zero T

	if profile.Type != r.kind {
		return zero, fmt.Errorf("%w: profile %q type %q, registry kind %q", ErrKindMismatch, profile.ID, profile.Type, r.kind)
	}

	r.mu.RLock()
	e, ok := r.items[profile.Engine]
	r.mu.RUnlock()
	if !ok {
		return zero, fmt.Errorf("%w: engine %q for profile %q", ErrUnknownEngine, profile.Engine, profile.ID)
	}

	secret := ""
	if profile.SecretRef != "" {
		if deps.Secrets == nil {
			return zero, fmt.Errorf("%w: profile %q references secret %q but no resolver is configured", ErrSecretResolve, profile.ID, profile.SecretRef)
		}
		value, err := deps.Secrets.Resolve(ctx, profile.SecretRef)
		if err != nil {
			return zero, fmt.Errorf("%w: profile %q secret %q: %w", ErrSecretResolve, profile.ID, profile.SecretRef, err)
		}
		secret = value
	}
	cfg := BuildConfig{
		Profile:    profile,
		Secret:     secret,
		HTTPClient: deps.HTTPClient,
		Logger:     deps.Logger,
	}
	built, err := e.factory(ctx, cfg)
	if err != nil {
		return zero, fmt.Errorf("%w: engine %q profile %q: %w", ErrEngineBuild, profile.Engine, profile.ID, err)
	}
	return built, nil
}
