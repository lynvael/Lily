// Package settingssecrets adapts platform/secrets.Store to
// settings/ports.SecretStore.
package settingssecrets

import (
	"context"
	"errors"
	"fmt"

	"github.com/lynvael/Lily/internal/platform/secrets"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
)

// Adapter adapts platform/secrets.Store to settings/ports.SecretStore.
type Adapter struct {
	store *secrets.Store
}

var _ settingsports.SecretStore = (*Adapter)(nil)

// New creates the settings secret adapter over the platform secret store.
func New(store *secrets.Store) *Adapter {
	return &Adapter{store: store}
}

func (a *Adapter) Status(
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

func (a *Adapter) KeyringAvailable(ctx context.Context) bool {
	if a == nil || a.store == nil {
		return false
	}
	return a.store.KeyringAvailable(ctx)
}

func (a *Adapter) Set(ctx context.Context, ref, value string) error {
	if a == nil || a.store == nil {
		return fmt.Errorf("%w: set %q", settingsports.ErrSecretStoreUnavailable, ref)
	}
	if err := a.store.Set(ctx, ref, value); err != nil {
		return mapSecretStoreError("set", ref, err)
	}
	return nil
}

func (a *Adapter) Delete(ctx context.Context, ref string) error {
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
