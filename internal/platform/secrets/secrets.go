// Package secrets resolves engine secret references from environment
// variables and a .env file. Environment variables take precedence.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"

	dotp "github.com/knadh/koanf/parsers/dotenv"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

// Resolver satisfies engines.SecretResolver and the platform secret port.
type Resolver struct {
	file map[string]string
}

var _ interface {
	Resolve(ctx context.Context, ref string) (string, error)
} = (*Resolver)(nil)

// New builds a resolver from a .env file. A missing or empty envFile path
// yields an environment-only resolver.
func New(envFile string) (*Resolver, error) {
	r := &Resolver{file: map[string]string{}}
	if envFile == "" {
		return r, nil
	}
	values, err := LoadDotEnv(envFile)
	if err != nil {
		return nil, fmt.Errorf("secrets: load %s: %w", envFile, err)
	}
	r.file = values
	return r, nil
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
	out := make(map[string]string)
	for key, value := range k.All() {
		if str, ok := value.(string); ok {
			out[key] = str
		}
	}
	return out, nil
}

// Resolve returns the secret value for ref. Process environment wins over
// the .env file; an unknown or empty ref is an error.
func (r *Resolver) Resolve(_ context.Context, ref string) (string, error) {
	if ref == "" {
		return "", errors.New("secrets: empty secret ref")
	}
	if value, ok := os.LookupEnv(ref); ok && value != "" {
		return value, nil
	}
	if value, ok := r.file[ref]; ok && value != "" {
		return value, nil
	}
	return "", fmt.Errorf("secrets: %q not found", ref)
}
