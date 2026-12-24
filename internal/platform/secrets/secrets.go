// Package secrets resolves secret references from the process environment,
// the OS keyring and a .env file, in that order of precedence. Secret values
// are never written to .env or the environment by this package.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	dotp "github.com/knadh/koanf/parsers/dotenv"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

const (
	maxSecretBytes = 2048
	// keyringProbeRef is a valid ref name unlikely to be stored; reading it
	// tells whether the backend answers without depending on a real secret.
	keyringProbeRef = "LILY_KEYRING_PROBE"

	sourceNone    = "none"
	sourceEnv     = "env"
	sourceKeyring = "keyring"
	sourceDotEnv  = "dotenv"
)

var (
	ErrNotFound        = errors.New("secrets: not found")
	ErrUnavailable     = errors.New("secrets: keyring unavailable")
	ErrEmptySecret     = errors.New("secrets: empty secret value")
	ErrSecretTooLarge  = errors.New("secrets: secret too large")
	ErrInvalidSecretID = errors.New("secrets: invalid secret ref")
)

var secretRefPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// Keyring is the OS credential store port. Missing entries are reported with
// ErrNotFound; an unavailable backend is reported with ErrUnavailable.
type Keyring interface {
	Get(ctx context.Context, ref string) (string, error)
	Set(ctx context.Context, ref, value string) error
	Delete(ctx context.Context, ref string) error
}

// SecretStatus describes a secret reference without exposing its value.
type SecretStatus struct {
	Ref              string
	HasSecret        bool
	Source           string
	KeyringStored    bool
	KeyringAvailable bool
}

// Store resolves secrets and reports their status. Precedence: process
// environment > keyring > .env file. Empty values are treated as absent.
type Store struct {
	file      map[string]string
	keyring   Keyring
	lookupEnv func(string) (string, bool)
}

// NewStore builds a store from an optional .env file, an optional keyring and
// an environment lookup function (os.LookupEnv when nil).
func NewStore(envFile string, keyring Keyring, lookupEnv func(string) (string, bool)) (*Store, error) {
	values, err := LoadDotEnv(envFile)
	if err != nil {
		if envFile == "" {
			return nil, fmt.Errorf("secrets: load env file: %w", err)
		}
		return nil, fmt.Errorf("secrets: load %s: %w", envFile, err)
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	return &Store{file: values, keyring: keyring, lookupEnv: lookupEnv}, nil
}

// LoadDotEnv reads KEY=VALUE pairs from a .env file. An empty path or a
// missing file yields an empty map without an error.
func LoadDotEnv(path string) (map[string]string, error) {
	if path == "" {
		return map[string]string{}, nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	k := koanf.New(".")
	if err := k.Load(file.Provider(path), dotp.Parser()); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for key, value := range k.All() {
		if str, ok := value.(string); ok {
			out[key] = str
		}
	}
	return out, nil
}

// Resolve returns the effective value for ref. Environment wins over the
// keyring and .env; missing references return an error wrapping ErrNotFound.
func (s *Store) Resolve(ctx context.Context, ref string) (string, error) {
	if err := validateRef(ref); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if value, ok := s.lookupEnv(ref); ok && value != "" {
		return value, nil
	}
	if s.keyring != nil {
		value, err := s.keyring.Get(ctx, ref)
		switch {
		case err == nil:
			if value != "" {
				return value, nil
			}
		case errors.Is(err, ErrNotFound), errors.Is(err, ErrUnavailable):
		default:
			return "", fmt.Errorf("secrets: resolve %q: %w", ref, err)
		}
	}
	if value, ok := s.file[ref]; ok && value != "" {
		return value, nil
	}
	return "", fmt.Errorf("%w: %q", ErrNotFound, ref)
}

// Status reports the effective source, whether a keyring value exists and
// whether the keyring backend is available. An unavailable keyring is not an
// error.
func (s *Store) Status(ctx context.Context, ref string) (SecretStatus, error) {
	if ref == "" {
		return SecretStatus{Ref: ref, Source: sourceNone}, nil
	}
	if err := validateRef(ref); err != nil {
		return SecretStatus{}, err
	}
	if err := ctx.Err(); err != nil {
		return SecretStatus{}, err
	}

	envValue, envFound := s.lookupEnv(ref)
	hasEnv := envFound && envValue != ""

	keyringStored := false
	keyringAvailable := false
	if s.keyring != nil {
		value, err := s.keyring.Get(ctx, ref)
		switch {
		case err == nil:
			keyringAvailable = true
			keyringStored = value != ""
		case errors.Is(err, ErrNotFound):
			keyringAvailable = true
		case errors.Is(err, ErrUnavailable):
			keyringAvailable = false
		default:
			return SecretStatus{}, fmt.Errorf("secrets: status %q: %w", ref, err)
		}
	}

	dotEnvValue, dotEnvFound := s.file[ref]
	hasDotEnv := dotEnvFound && dotEnvValue != ""

	source := sourceNone
	switch {
	case hasEnv:
		source = sourceEnv
	case keyringStored:
		source = sourceKeyring
	case hasDotEnv:
		source = sourceDotEnv
	}
	return SecretStatus{
		Ref:              ref,
		HasSecret:        source != sourceNone,
		Source:           source,
		KeyringStored:    keyringStored,
		KeyringAvailable: keyringAvailable,
	}, nil
}

// KeyringAvailable reports whether the keyring backend answers, independently
// of any stored secret reference. A missing probe entry means the backend is
// reachable; a nil backend, an unavailable stub or an unexpected backend error
// reports false.
func (s *Store) KeyringAvailable(ctx context.Context) bool {
	if s == nil || s.keyring == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := s.keyring.Get(ctx, keyringProbeRef)
	return err == nil || errors.Is(err, ErrNotFound)
}

// Set stores a secret value in the keyring only. Whitespace-only values and
// values larger than 2048 bytes are rejected; values are never echoed in errors.
func (s *Store) Set(ctx context.Context, ref, value string) error {
	if err := validateRef(ref); err != nil {
		return err
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%w: %q", ErrEmptySecret, ref)
	}
	if len(value) > maxSecretBytes {
		return fmt.Errorf("%w: %q", ErrSecretTooLarge, ref)
	}
	if s.keyring == nil {
		return fmt.Errorf("%w: set %q", ErrUnavailable, ref)
	}
	if err := s.keyring.Set(ctx, ref, value); err != nil {
		if errors.Is(err, ErrUnavailable) {
			return fmt.Errorf("%w: set %q", ErrUnavailable, ref)
		}
		return fmt.Errorf("secrets: set %q: %w", ref, err)
	}
	return nil
}

// Delete removes a secret from the keyring only; a missing key is not an error.
func (s *Store) Delete(ctx context.Context, ref string) error {
	if err := validateRef(ref); err != nil {
		return err
	}
	if s.keyring == nil {
		return fmt.Errorf("%w: delete %q", ErrUnavailable, ref)
	}
	if err := s.keyring.Delete(ctx, ref); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if errors.Is(err, ErrUnavailable) {
			return fmt.Errorf("%w: delete %q", ErrUnavailable, ref)
		}
		return fmt.Errorf("secrets: delete %q: %w", ref, err)
	}
	return nil
}

func validateRef(ref string) error {
	if !secretRefPattern.MatchString(ref) {
		return fmt.Errorf("%w: %q", ErrInvalidSecretID, ref)
	}
	return nil
}
