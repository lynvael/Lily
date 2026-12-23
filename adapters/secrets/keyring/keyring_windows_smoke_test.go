//go:build windows

package keyring_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/secrets/keyring"
	"github.com/lynvael/Lily/internal/platform/secrets"
)

func TestWindowsKeyringSmoke(t *testing.T) {
	if os.Getenv("LILY_KEYRING_SMOKE") != "1" {
		t.Skip("set LILY_KEYRING_SMOKE=1 to run the Windows Credential Manager smoke test")
	}

	ctx := context.Background()
	backend := keyring.New()
	ref := fmt.Sprintf("LILY_TEST_%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = backend.Delete(ctx, ref) })

	require.NoError(t, backend.Set(ctx, ref, "smoke-secret"))
	value, err := backend.Get(ctx, ref)
	require.NoError(t, err)
	require.Equal(t, "smoke-secret", value)

	require.NoError(t, backend.Delete(ctx, ref))
	_, err = backend.Get(ctx, ref)
	require.ErrorIs(t, err, secrets.ErrNotFound)
	require.NoError(t, backend.Delete(ctx, ref))
}
