//go:build integration

package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	settingsfile "github.com/lynvael/Lily/adapters/settings/file"
	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
)

const (
	integrationConfigEnv     = "LILY_INTEGRATION_CONFIG"
	integrationConfigVersion = 1
	integrationConfigMaxWalk = 8
)

const integrationConfigInstructions = "copy integration.example.json to local/integration.json (repository root, " +
	"git-excluded) and fill in real endpoints and keys, or point LILY_INTEGRATION_CONFIG at an untracked " +
	"JSON config file (absolute or relative to the test working directory); see integration.example.json"

type integrationConfig struct {
	Version   int               `json:"version"`
	Profiles  []engines.Profile `json:"profiles"`
	Secrets   map[string]string `json:"secrets"`
	SpeechWav string            `json:"speechWav"`

	path             string
	catalogProfiles  []engines.Profile
	speechSamples    []float32
	speechSampleRate int
}

func loadIntegrationConfig(t *testing.T) *integrationConfig {
	t.Helper()
	path := findIntegrationConfigPath(t)
	if path == "" {
		t.Skipf("integration config not found: %s", integrationConfigInstructions)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			t.Skipf("integration config %s not found: %s", path, integrationConfigInstructions)
		}
		t.Fatalf("integration config %s: read: %v", path, err)
	}
	var cfg integrationConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("integration config %s: parse JSON: %v", path, err)
	}
	cfg.path = path
	if cfg.Version != integrationConfigVersion {
		t.Fatalf(
			"integration config %s: version must be %d, got %d",
			path,
			integrationConfigVersion,
			cfg.Version,
		)
	}
	if cfg.Secrets == nil {
		cfg.Secrets = map[string]string{}
	}
	cfg.validateProfiles(t)
	cfg.validateSecrets(t)
	cfg.loadSpeechWav(t)
	return &cfg
}

func findIntegrationConfigPath(t *testing.T) string {
	t.Helper()
	if env := strings.TrimSpace(os.Getenv(integrationConfigEnv)); env != "" {
		if filepath.IsAbs(env) {
			return env
		}
		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("integration config: working directory: %v", err)
		}
		return filepath.Join(wd, env)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("integration config: working directory: %v", err)
	}
	dir := wd
	for range integrationConfigMaxWalk {
		candidate := filepath.Join(dir, "local", "integration.json")
		info, statErr := os.Stat(candidate)
		switch {
		case statErr == nil:
			if info.IsDir() {
				t.Fatalf("integration config %s is a directory, want a JSON config file", candidate)
			}
			return candidate
		case !errors.Is(statErr, fs.ErrNotExist):
			t.Fatalf("integration config %s: stat: %v", candidate, statErr)
		}
		if _, goModErr := os.Stat(filepath.Join(dir, "go.mod")); goModErr == nil {
			break
		} else if !errors.Is(goModErr, fs.ErrNotExist) {
			t.Fatalf("integration module root check in %s: stat go.mod: %v", dir, goModErr)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func (c *integrationConfig) validateProfiles(t *testing.T) {
	t.Helper()
	profilesDTO := struct {
		Version  int               `json:"version"`
		Profiles []engines.Profile `json:"profiles"`
	}{
		Version:  1,
		Profiles: c.Profiles,
	}
	raw, err := json.MarshalIndent(profilesDTO, "", "  ")
	if err != nil {
		t.Fatalf("integration config %s: encode profiles.json: %v", c.path, err)
	}
	profilesPath := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(profilesPath, raw, 0o600); err != nil {
		t.Fatalf("integration config %s: write temp profiles.json: %v", c.path, err)
	}
	ctx := context.Background()
	catalog, err := settingsfile.NewProfileStore(profilesPath).Load(ctx)
	if err != nil {
		t.Fatalf("integration config %s: invalid profiles: %v", c.path, err)
	}
	registries := newIntegrationRegistries(t)
	profiles := catalog.Profiles()
	for _, profile := range profiles {
		if err := registries.catalog.ValidateProfile(ctx, profile); err != nil {
			t.Fatalf(
				"integration config %s: profile %q (%s/%s) invalid: %v",
				c.path,
				profile.ID,
				profile.Type,
				profile.Engine,
				err,
			)
		}
	}
	c.catalogProfiles = profiles
}

func (c *integrationConfig) validateSecrets(t *testing.T) {
	t.Helper()
	known := make(map[string]struct{}, len(c.catalogProfiles))
	for _, profile := range c.catalogProfiles {
		known[profile.SecretRef()] = struct{}{}
	}
	for ref := range c.Secrets {
		if _, ok := known[ref]; !ok {
			t.Fatalf(
				"integration config %s: secrets key %q does not match any profile's derived "+
					"secret reference (LILY_<TYPE>_<ID>)",
				c.path,
				ref,
			)
		}
	}
}

func (c *integrationConfig) loadSpeechWav(t *testing.T) {
	t.Helper()
	configured := strings.TrimSpace(c.SpeechWav)
	if configured == "" {
		return
	}
	path := configured
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(c.path), path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("integration config %s: speechWav %s: read: %v", c.path, path, err)
	}
	clip, err := audio.DecodeWAV(data)
	if err != nil {
		t.Fatalf("integration config %s: speechWav %s: decode WAV: %v", c.path, path, err)
	}
	if len(clip.Samples) == 0 {
		t.Fatalf("integration config %s: speechWav %s: WAV has no samples", c.path, path)
	}
	c.speechSamples = clip.Samples
	c.speechSampleRate = clip.SampleRate
}

func (c *integrationConfig) profilesOf(kind engines.EngineType) []engines.Profile {
	out := make([]engines.Profile, 0, len(c.catalogProfiles))
	for _, profile := range c.catalogProfiles {
		if profile.Type == kind {
			out = append(out, profile)
		}
	}
	return out
}

func (c *integrationConfig) firstProfile(kind engines.EngineType) (engines.Profile, bool) {
	for _, profile := range c.catalogProfiles {
		if profile.Type == kind {
			return profile, true
		}
	}
	return engines.Profile{}, false
}

func (c *integrationConfig) requireProfile(t *testing.T, kind engines.EngineType) engines.Profile {
	t.Helper()
	profile, ok := c.firstProfile(kind)
	if !ok {
		t.Skipf(
			"integration config %s has no %s profile: add a configured %s profile "+
				"(see integration.example.json)",
			c.path,
			kind,
			kind,
		)
		return engines.Profile{}
	}
	return profile
}

func (c *integrationConfig) requireSpeechSamples(t *testing.T, targetRate int) []float32 {
	t.Helper()
	if len(c.speechSamples) == 0 {
		t.Skipf(
			"integration config %s has no speechWav fixture: set \"speechWav\" to a spoken-audio WAV "+
				"file relative to the config file's directory (see integration.example.json)",
			c.path,
		)
		return nil
	}
	samples, err := audio.Resample(c.speechSamples, c.speechSampleRate, targetRate)
	if err != nil {
		t.Fatalf(
			"integration config %s: speechWav resample %d -> %d: %v",
			c.path,
			c.speechSampleRate,
			targetRate,
			err,
		)
	}
	if len(samples) == 0 {
		t.Fatalf("integration config %s: speechWav produced no samples at %d Hz", c.path, targetRate)
	}
	return samples
}

func integrationSecretValues(cfg *integrationConfig) []string {
	if cfg == nil || len(cfg.Secrets) == 0 {
		return nil
	}
	values := make([]string, 0, len(cfg.Secrets))
	seen := make(map[string]struct{}, len(cfg.Secrets))
	for _, value := range cfg.Secrets {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool {
		if len(values[i]) != len(values[j]) {
			return len(values[i]) > len(values[j])
		}
		return values[i] < values[j]
	})
	return values
}

func redactIntegrationSecrets(text string, secrets []string) string {
	if text == "" {
		return text
	}
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, "[redacted]")
		quoted := strconv.Quote(secret)
		inner := strings.TrimSuffix(strings.TrimPrefix(quoted, `"`), `"`)
		if inner != "" && inner != secret {
			text = strings.ReplaceAll(text, inner, "[redacted]")
		}
	}
	return text
}

func integrationRedactSecrets(cfg *integrationConfig, text string) string {
	return redactIntegrationSecrets(text, integrationSecretValues(cfg))
}

func redactIntegrationJSON(raw json.RawMessage, secrets []string) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		// Unparseable provider payloads cannot be inspected safely.
		return nil
	}
	sanitized := redactIntegrationJSONValue(value, secrets)
	out, err := json.Marshal(sanitized)
	if err != nil {
		return nil
	}
	return out
}

func redactIntegrationJSONValue(value any, secrets []string) any {
	switch typed := value.(type) {
	case string:
		return redactIntegrationSecrets(typed, secrets)
	case []any:
		for i := range typed {
			typed[i] = redactIntegrationJSONValue(typed[i], secrets)
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[redactIntegrationSecrets(key, secrets)] = redactIntegrationJSONValue(item, secrets)
		}
		return out
	default:
		return value
	}
}

// integrationSecretResolver serves only the config file's secrets map and
// never logs or persists values.
type integrationSecretResolver struct {
	values map[string]string
}

var _ engines.SecretResolver = (*integrationSecretResolver)(nil)

func (r *integrationSecretResolver) Resolve(_ context.Context, ref string) (string, error) {
	if r != nil {
		if value, ok := r.values[ref]; ok {
			return value, nil
		}
	}
	return "", engines.ErrSecretNotFound
}
