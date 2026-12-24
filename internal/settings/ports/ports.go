// Package ports declares the settings context's outbound contract.
package ports

import (
	"context"
	"errors"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/settings/domain"
)

// SettingsStore persists the settings aggregate.
type SettingsStore interface {
	Load(ctx context.Context) (domain.Settings, error)
	Save(ctx context.Context, s domain.Settings) error
}

// ProfileStore persists the engine profile catalog.
type ProfileStore interface {
	Load(ctx context.Context) (domain.ProfileCatalog, error)
	Save(ctx context.Context, c domain.ProfileCatalog) error
}

// EngineCatalog exposes registered engine descriptors and profile validation.
type EngineCatalog interface {
	List(ctx context.Context, kind engines.EngineType) ([]engines.Descriptor, error)
	ValidateProfile(ctx context.Context, p engines.Profile) error
}

// SecretSource is the effective origin of a secret value.
type SecretSource string

const (
	SecretSourceNone    SecretSource = "none"
	SecretSourceEnv     SecretSource = "env"
	SecretSourceKeyring SecretSource = "keyring"
	SecretSourceDotEnv  SecretSource = "dotenv"
)

// SecretStatus describes a secret reference without exposing its value.
type SecretStatus struct {
	Ref              string
	HasSecret        bool
	Source           SecretSource
	KeyringStored    bool
	KeyringAvailable bool
}

// SecretStore manages secret status and keyring-backed secret values.
type SecretStore interface {
	Status(ctx context.Context, ref string) (SecretStatus, error)
	KeyringAvailable(ctx context.Context) bool
	Set(ctx context.Context, ref, value string) error
	Delete(ctx context.Context, ref string) error
}

var (
	ErrSecretStoreUnavailable = errors.New("settings: secret store unavailable")
	ErrEmptySecret            = errors.New("settings: empty secret value")
	ErrSecretTooLarge         = errors.New("settings: secret too large")
)
