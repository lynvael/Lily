//go:build !windows

package keyring

import (
	"context"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

type unavailableKeyring struct{}

func newBackend() secrets.Keyring {
	return unavailableKeyring{}
}

func (unavailableKeyring) Get(_ context.Context, _ string) (string, error) {
	return "", secrets.ErrUnavailable
}

func (unavailableKeyring) Set(_ context.Context, _, _ string) error {
	return secrets.ErrUnavailable
}

func (unavailableKeyring) Delete(_ context.Context, _ string) error {
	return secrets.ErrUnavailable
}
