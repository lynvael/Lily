// Package ports declares the settings context's outbound contract.
package ports

import (
	"context"
	"errors"

	"github.com/lynvael/Lily/internal/settings/domain"
)

// SettingsStore persists the settings aggregate.
type SettingsStore interface {
	Load(ctx context.Context) (domain.Settings, error)
	Save(ctx context.Context, s domain.Settings) error
}

// ErrSettingsNotFound marks a missing settings file; callers fall back to defaults.
var ErrSettingsNotFound = errors.New("settings not found")
