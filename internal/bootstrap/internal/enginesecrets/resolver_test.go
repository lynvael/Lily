package enginesecrets

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/secrets"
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

func TestResolverMapsSecretsToEngineContract(t *testing.T) {
	ctx := context.Background()
	store := newEnvStore(t)
	var resolver engines.SecretResolver = New(store)

	value, err := resolver.Resolve(ctx, "KEY")
	require.NoError(t, err)
	require.Equal(t, "s3cret", value)

	_, err = resolver.Resolve(ctx, "LILY_LLM_MISSING")
	require.ErrorIs(t, err, engines.ErrSecretNotFound)
	require.NotContains(t, err.Error(), "s3cret")

	_, err = resolver.Resolve(ctx, "1BAD")
	require.ErrorIs(t, err, secrets.ErrInvalidSecretID)
	require.NotErrorIs(t, err, engines.ErrSecretNotFound)
	require.ErrorContains(t, err, "bootstrap: resolve engine secret")
}

func TestResolverNilSafe(t *testing.T) {
	ctx := context.Background()
	var nilResolver engines.SecretResolver = (*Resolver)(nil)
	_, err := nilResolver.Resolve(ctx, "KEY")
	require.ErrorIs(t, err, engines.ErrSecretNotFound)

	_, err = New(nil).Resolve(ctx, "KEY")
	require.ErrorIs(t, err, engines.ErrSecretNotFound)
}

type failingKeyring struct{ err error }

func (k failingKeyring) Get(context.Context, string) (string, error) { return "", k.err }
func (k failingKeyring) Set(context.Context, string, string) error   { return k.err }
func (k failingKeyring) Delete(context.Context, string) error        { return k.err }

func TestResolverWrapsBackendErrorsWithCause(t *testing.T) {
	boom := errors.New("keyring broken")
	store, err := secrets.NewStore("", failingKeyring{err: boom}, func(string) (string, bool) {
		return "", false
	})
	require.NoError(t, err)
	_, err = New(store).Resolve(context.Background(), "KEY")
	require.ErrorIs(t, err, boom)
	require.NotErrorIs(t, err, engines.ErrSecretNotFound)
}
