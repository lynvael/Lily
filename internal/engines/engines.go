// Package engines provides the generic engine registry: descriptors,
// capabilities, profiles and typed factories for LLM, STT, TTS and decision
// engines. It holds value types only and must not import contexts or adapters.
package engines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
)

// EngineType classifies an engine kind.
type EngineType string

const (
	EngineLLM      EngineType = "llm"
	EngineSTT      EngineType = "stt"
	EngineTTS      EngineType = "tts"
	EngineDecision EngineType = "decision"
)

// Validate reports whether the engine type is one of the known kinds.
func (t EngineType) Validate() error {
	switch t {
	case EngineLLM, EngineSTT, EngineTTS, EngineDecision:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidEngineType, t)
	}
}

// EngineID identifies an engine implementation, e.g. "openai".
type EngineID string

// ProfileID identifies a configured engine instance, e.g. "openai-main".
type ProfileID string

// Capabilities declares static engine capabilities at registration time.
type Capabilities struct {
	Streaming        bool
	Languages        []string
	Voices           []string
	SampleRates      []int
	Formats          []string
	SoundTags        []string
	MaxContextTokens int
}

// Descriptor describes a registered engine.
type Descriptor struct {
	EngineID     EngineID
	Type         EngineType
	DisplayName  string
	Description  string
	Capabilities Capabilities
	Params       []ParamSpec
}

// Profile is a configured engine instance. Secret references are derived
// from the profile type and id; the secret value never lives in a profile.
type Profile struct {
	ID       ProfileID       `json:"id"`
	Engine   EngineID        `json:"engine"`
	Type     EngineType      `json:"type"`
	Endpoint string          `json:"endpoint"`
	Model    string          `json:"model"`
	Params   json.RawMessage `json:"params,omitempty"`
}

// SecretRef returns the derived secret reference for the profile.
func (p Profile) SecretRef() string {
	return SecretRefFor(p.Type, p.ID)
}

// SecretRefFor derives a secret reference from the profile kind and id:
// LILY_<TYPE>_<ID>, uppercased with '-' replaced by '_'.
func SecretRefFor(kind EngineType, id ProfileID) string {
	kindPart := strings.ToUpper(string(kind))
	idPart := strings.ToUpper(strings.ReplaceAll(string(id), "-", "_"))
	return "LILY_" + kindPart + "_" + idPart
}

// SecretResolver resolves a secret reference to its value.
type SecretResolver interface {
	Resolve(ctx context.Context, ref string) (string, error)
}

// BuildConfig carries everything a factory receives from the registry.
type BuildConfig struct {
	Profile    Profile
	Secret     string
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// Factory builds one engine instance for a profile.
type Factory[T any] func(ctx context.Context, cfg BuildConfig) (T, error)

// BuildDeps are the dependencies the registry resolves before calling a factory.
type BuildDeps struct {
	HTTPClient *http.Client
	Logger     *slog.Logger
	Secrets    SecretResolver
}

var (
	ErrInvalidEngineType = errors.New("engines: invalid engine type")
	ErrInvalidDescriptor = errors.New("engines: invalid descriptor")
	ErrKindMismatch      = errors.New("engines: kind mismatch")
	ErrDuplicateEngine   = errors.New("engines: duplicate engine")
	ErrUnknownEngine     = errors.New("engines: unknown engine")
	ErrSecretNotFound    = errors.New("engines: secret not found")
	ErrSecretResolve     = errors.New("engines: secret resolve")
	ErrEngineBuild       = errors.New("engines: engine build")
)
