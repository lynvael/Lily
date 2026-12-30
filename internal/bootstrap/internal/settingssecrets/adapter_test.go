package settingssecrets

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/secrets"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
)

func newEnvStore(t *testing.T) *secrets.Store {
	t.Helper()
	store, err := secrets.NewStore("", nil, func(key string) (string, bool) {
		if key == "KEY" {
			return "s3cret", true
		}
		return "", false
	})
	require.NoError(t, err)
	return store
}

type reachableKeyring struct{}

func (reachableKeyring) Get(context.Context, string) (string, error) {
	return "", secrets.ErrNotFound
}
func (reachableKeyring) Set(context.Context, string, string) error { return nil }
func (reachableKeyring) Delete(context.Context, string) error      { return nil }

type failingSetKeyring struct{ err error }

func (k failingSetKeyring) Get(context.Context, string) (string, error) {
	return "", secrets.ErrNotFound
}
func (k failingSetKeyring) Set(context.Context, string, string) error { return k.err }
func (k failingSetKeyring) Delete(context.Context, string) error      { return k.err }

func TestAdapterMapsSecretStatusAndErrors(t *testing.T) {
	ctx := context.Background()
	store := newEnvStore(t)
	adapter := New(store)

	status, err := adapter.Status(ctx, "")
	require.NoError(t, err)
	require.Equal(t, settingsports.SecretSourceNone, status.Source)
	require.False(t, status.HasSecret)

	status, err = adapter.Status(ctx, "KEY")
	require.NoError(t, err)
	require.True(t, status.HasSecret)
	require.Equal(t, settingsports.SecretSourceEnv, status.Source)

	_, err = adapter.Status(ctx, "1BAD")
	require.ErrorIs(t, err, secrets.ErrInvalidSecretID)

	err = adapter.Set(ctx, "KEY", "value")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, err, secrets.ErrUnavailable)

	err = adapter.Set(ctx, "KEY", "  ")
	require.ErrorIs(t, err, settingsports.ErrEmptySecret)
	require.NotContains(t, err.Error(), "  ")

	err = adapter.Set(ctx, "KEY", strings.Repeat("a", 4096))
	require.ErrorIs(t, err, settingsports.ErrSecretTooLarge)

	err = adapter.Delete(ctx, "KEY")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)

	require.False(t, adapter.KeyringAvailable(ctx))
}

func TestAdapterNilSafe(t *testing.T) {
	ctx := context.Background()
	nilAdapter := (*Adapter)(nil)
	_, err := nilAdapter.Status(ctx, "KEY")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, nilAdapter.Set(ctx, "KEY", "value"), settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, nilAdapter.Delete(ctx, "KEY"), settingsports.ErrSecretStoreUnavailable)
	require.False(t, nilAdapter.KeyringAvailable(ctx))

	empty := New(nil)
	_, err = empty.Status(ctx, "KEY")
	require.ErrorIs(t, err, settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, empty.Set(ctx, "KEY", "value"), settingsports.ErrSecretStoreUnavailable)
	require.ErrorIs(t, empty.Delete(ctx, "KEY"), settingsports.ErrSecretStoreUnavailable)
	require.False(t, empty.KeyringAvailable(ctx))
}

func TestAdapterKeyringAvailable(t *testing.T) {
	store, err := secrets.NewStore("", reachableKeyring{}, nil)
	require.NoError(t, err)
	require.True(t, New(store).KeyringAvailable(context.Background()))
}

func TestAdapterWrapsUnknownBackendError(t *testing.T) {
	boom := errors.New("disk full")
	store, err := secrets.NewStore("", failingSetKeyring{err: boom}, nil)
	require.NoError(t, err)
	adapter := New(store)
	err = adapter.Set(context.Background(), "KEY", "secret-value")
	require.ErrorIs(t, err, boom)
	require.NotContains(t, err.Error(), "secret-value")
	require.ErrorContains(t, err, "bootstrap: set secret")
}
