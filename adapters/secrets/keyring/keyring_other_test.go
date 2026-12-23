//go:build !windows

package keyring_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/secrets/keyring"
	"github.com/lynvael/Lily/internal/platform/secrets"
)

func TestNonWindowsBackendUnavailable(t *testing.T) {
	backend := keyring.New()
	_, err := backend.Get(context.Background(), "KEY")
	require.ErrorIs(t, err, secrets.ErrUnavailable)
	require.ErrorIs(t, backend.Set(context.Background(), "KEY", "value"), secrets.ErrUnavailable)
	require.ErrorIs(t, backend.Delete(context.Background(), "KEY"), secrets.ErrUnavailable)
}
