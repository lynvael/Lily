package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/lynvael/Lily/adapters/secrets/keyring"
	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/secrets"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
)

func newSecretStore() (*secrets.Store, error) {
	store, err := secrets.NewStore(config.EnvFilePath(), keyring.New(), os.LookupEnv)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: secrets: %w", err)
	}
	return store, nil
}

// engineSecretResolver adapts platform/secrets.Store to engines.SecretResolver:
// a missing secret means no auth (engines.ErrSecretNotFound), other errors are
// wrapped with their cause preserved.
type engineSecretResolver struct {
	store *secrets.Store
}

var _ engines.SecretResolver = (*engineSecretResolver)(nil)

func (r *engineSecretResolver) Resolve(ctx context.Context, ref string) (string, error) {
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

// secretStoreAdapter adapts platform/secrets.Store to settings/ports.SecretStore.
type secretStoreAdapter struct {
	store *secrets.Store
}

var _ settingsports.SecretStore = (*secretStoreAdapter)(nil)

func (a *secretStoreAdapter) Status(
	ctx context.Context,
	ref string,
) (settingsports.SecretStatus, error) {
	if a == nil || a.store == nil {
		return settingsports.SecretStatus{}, fmt.Errorf(
			"%w: status %q",
			settingsports.ErrSecretStoreUnavailable,
			ref,
		)
	}
	status, err := a.store.Status(ctx, ref)
	if err != nil {
		return settingsports.SecretStatus{}, mapSecretStoreError("status", ref, err)
	}
	return settingsports.SecretStatus{
		Ref:              status.Ref,
		HasSecret:        status.HasSecret,
		Source:           settingsports.SecretSource(status.Source),
		KeyringStored:    status.KeyringStored,
		KeyringAvailable: status.KeyringAvailable,
	}, nil
}

func (a *secretStoreAdapter) KeyringAvailable(ctx context.Context) bool {
	if a == nil || a.store == nil {
		return false
	}
	return a.store.KeyringAvailable(ctx)
}

func (a *secretStoreAdapter) Set(ctx context.Context, ref, value string) error {
	if a == nil || a.store == nil {
		return fmt.Errorf("%w: set %q", settingsports.ErrSecretStoreUnavailable, ref)
	}
	if err := a.store.Set(ctx, ref, value); err != nil {
		return mapSecretStoreError("set", ref, err)
	}
	return nil
}

func (a *secretStoreAdapter) Delete(ctx context.Context, ref string) error {
	if a == nil || a.store == nil {
		return fmt.Errorf("%w: delete %q", settingsports.ErrSecretStoreUnavailable, ref)
	}
	if err := a.store.Delete(ctx, ref); err != nil {
		return mapSecretStoreError("delete", ref, err)
	}
	return nil
}

func mapSecretStoreError(op, ref string, err error) error {
	switch {
	case errors.Is(err, secrets.ErrUnavailable):
		return fmt.Errorf(
			"%w: %s secret %q: %w",
			settingsports.ErrSecretStoreUnavailable,
			op,
			ref,
			err,
		)
	case errors.Is(err, secrets.ErrEmptySecret):
		return fmt.Errorf("%w: %s secret %q: %w", settingsports.ErrEmptySecret, op, ref, err)
	case errors.Is(err, secrets.ErrSecretTooLarge):
		return fmt.Errorf("%w: %s secret %q: %w", settingsports.ErrSecretTooLarge, op, ref, err)
	default:
		return fmt.Errorf("bootstrap: %s secret %q: %w", op, ref, err)
	}
}
