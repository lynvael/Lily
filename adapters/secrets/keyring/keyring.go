// Package keyring stores secret values in the OS credential store.
package keyring

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

const (
	targetPrefix   = "Lily/"
	maxSecretBytes = 2048
)

var refPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

var (
	errInvalidRef = errors.New("keyring: invalid secret ref")
	errEmptyValue = errors.New("keyring: empty secret value")
	errTooLarge   = errors.New("keyring: secret too large")
)

// New returns the platform credential-store backend. On non-Windows platforms
// every operation reports secrets.ErrUnavailable.
func New() secrets.Keyring {
	return newBackend()
}

func validateRef(ref string) error {
	if !refPattern.MatchString(ref) {
		return fmt.Errorf("%w: %q", errInvalidRef, ref)
	}
	return nil
}

func validateValue(value string) error {
	if strings.TrimSpace(value) == "" {
		return errEmptyValue
	}
	if len(value) > maxSecretBytes {
		return errTooLarge
	}
	return nil
}

func targetName(ref string) string {
	return targetPrefix + ref
}

func mapReadError(err error, notFound bool) error {
	if notFound {
		return fmt.Errorf("%w: %v", secrets.ErrNotFound, err)
	}
	return fmt.Errorf("%w: %v", secrets.ErrUnavailable, err)
}
