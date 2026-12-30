// Package enginesecrets adapts platform/secrets.Store to engines.SecretResolver.
package enginesecrets

import (
	"context"
	"errors"
	"fmt"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/secrets"
)

// Resolver adapts platform/secrets.Store to engines.SecretResolver: a missing
// secret means no auth (engines.ErrSecretNotFound), other errors are wrapped
// with their cause preserved.
type Resolver struct {
	store *secrets.Store
}

var _ engines.SecretResolver = (*Resolver)(nil)

// New creates the engine secret resolver over the platform secret store.
func New(store *secrets.Store) *Resolver {
	return &Resolver{store: store}
}

func (r *Resolver) Resolve(ctx context.Context, ref string) (string, error) {
	if r == nil || r.store == nil {
		return "", fmt.Errorf("%w: %q", engines.ErrSecretNotFound, ref)
	}
	value, err := r.store.Resolve(ctx, ref)
	if err == nil {
		return value, nil
	}
	if errors.Is(err, secrets.ErrNotFound) {
		return "", fmt.Errorf("%w: %q", engines.ErrSecretNotFound, ref)
	}
	return "", fmt.Errorf("bootstrap: resolve engine secret %q: %w", ref, err)
}
