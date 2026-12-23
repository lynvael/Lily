//go:build windows

package keyring_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/adapters/secrets/keyring"
)

func TestWindowsBackendValidatesBeforeWinAPI(t *testing.T) {
	backend := keyring.New()

	_, err := backend.Get(context.Background(), "1BAD")
	require.Error(t, err)

	err = backend.Set(context.Background(), "VALID_KEY", "")
	require.Error(t, err)

	err = backend.Set(context.Background(), "VALID_KEY", strings.Repeat("a", 2049))
	require.Error(t, err)

	err = backend.Delete(context.Background(), "")
	require.Error(t, err)
}
