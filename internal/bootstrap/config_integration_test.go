//go:build integration

package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
			t.Skipf("integration config not found: %s", integrationConfigInstructions)
		}
		t.Fatal("integration config: read failed")
	}
	var cfg integrationConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal("integration config: parse JSON failed")
	}
	cfg.path = path
	if cfg.Secrets == nil {
		cfg.Secrets = map[string]string{}
	}
	if err := cfg.validateVersion(); err != nil {
		t.Fatal(integrationConfigFailure(&cfg, err))
	}
	if err := cfg.validateProfiles(context.Background(), t.TempDir()); err != nil {
		t.Fatal(integrationConfigFailure(&cfg, err))
	}
	if err := cfg.validateSecrets(); err != nil {
		t.Fatal(integrationConfigFailure(&cfg, err))
	}
	if err := cfg.loadSpeechWav(); err != nil {
		t.Fatal(integrationConfigFailure(&cfg, err))
	}
	return &cfg
}

func (c *integrationConfig) validateVersion() error {
	if c.Version != integrationConfigVersion {
		return fmt.Errorf("version must be %d, got %d", integrationConfigVersion, c.Version)
	}
	return nil
}

func integrationConfigFailure(cfg *integrationConfig, err error) string {
	path := ""
	if cfg != nil {
		path = cfg.path
	}
	message := fmt.Sprintf("integration config %s: %s", path, err.Error())
	return integrationRedactSecrets(cfg, message)
}

func findIntegrationConfigPath(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal("integration config: resolve working directory failed")
	}
	if env := strings.TrimSpace(os.Getenv(integrationConfigEnv)); env != "" {
		if filepath.IsAbs(env) {
			return env
		}
		return filepath.Join(wd, env)
	}
	dir := wd
	for range integrationConfigMaxWalk {
		candidate := filepath.Join(dir, "local", "integration.json")
		info, statErr := os.Stat(candidate)
		switch {
		case statErr == nil:
			if info.IsDir() {
				t.Fatal("integration config path is a directory, want a JSON config file")
			}
			return candidate
		case !errors.Is(statErr, fs.ErrNotExist):
			t.Fatal("integration config discovery: stat local/integration.json failed")
		}
		if _, goModErr := os.Stat(filepath.Join(dir, "go.mod")); goModErr == nil {
			break
		} else if !errors.Is(goModErr, fs.ErrNotExist) {
			t.Fatal("integration config discovery: stat go.mod failed")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func (c *integrationConfig) validateProfiles(ctx context.Context, tmpDir string) error {
	profilesDTO := struct {
		Version  int               `json:"version"`
		Profiles []engines.Profile `json:"profiles"`
	}{
		Version:  1,
		Profiles: c.Profiles,
	}
	raw, err := json.MarshalIndent(profilesDTO, "", "  ")
	if err != nil {
		return fmt.Errorf("encode profiles.json: %w", err)
	}
	profilesPath := filepath.Join(tmpDir, "profiles.json")
	if err := os.WriteFile(profilesPath, raw, 0o600); err != nil {
		return fmt.Errorf("write temp profiles.json: %w", err)
	}
	catalog, err := settingsfile.NewProfileStore(profilesPath).Load(ctx)
	if err != nil {
		return fmt.Errorf("invalid profiles: %w", err)
	}
	registries, err := buildIntegrationRegistries()
	if err != nil {
		return fmt.Errorf("build engine registries: %w", err)
	}
	profiles := catalog.Profiles()
	for _, profile := range profiles {
		if err := registries.catalog.ValidateProfile(ctx, profile); err != nil {
			return fmt.Errorf(
				"profile %q (%s/%s) invalid: %w",
				profile.ID,
				profile.Type,
				profile.Engine,
				err,
			)
		}
	}
	c.catalogProfiles = profiles
	return nil
}

func (c *integrationConfig) validateSecrets() error {
	known := make(map[string]struct{}, len(c.catalogProfiles))
	for _, profile := range c.catalogProfiles {
		known[profile.SecretRef()] = struct{}{}
	}
	for ref := range c.Secrets {
		if _, ok := known[ref]; !ok {
			return fmt.Errorf(
				"secrets key %q does not match any profile's derived secret reference (LILY_<TYPE>_<ID>)",
				ref,
			)
		}
	}
	return nil
}

func (c *integrationConfig) loadSpeechWav() error {
	configured := strings.TrimSpace(c.SpeechWav)
	if configured == "" {
		return nil
	}
	path := configured
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(c.path), path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("speechWav %s: read: %w", path, err)
	}
	clip, err := audio.DecodeWAV(data)
	if err != nil {
		return fmt.Errorf("speechWav %s: decode WAV: %w", path, err)
	}
	if len(clip.Samples) == 0 {
		return fmt.Errorf("speechWav %s: WAV has no samples", path)
	}
	c.speechSamples = clip.Samples
	c.speechSampleRate = clip.SampleRate
	return nil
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
		message := fmt.Sprintf(
			"integration config %s has no %s profile: add a configured %s profile "+
				"(see integration.example.json)",
			c.path,
			kind,
			kind,
		)
		t.Skip(integrationRedactSecrets(c, message))
		return engines.Profile{}
	}
	return profile
}

func (c *integrationConfig) requireSpeechSamples(t *testing.T, targetRate int) []float32 {
	t.Helper()
	if len(c.speechSamples) == 0 {
		message := fmt.Sprintf(
			"integration config %s has no speechWav fixture: set \"speechWav\" to a spoken-audio WAV "+
				"file relative to the config file's directory (see integration.example.json)",
			c.path,
		)
		t.Skip(integrationRedactSecrets(c, message))
		return nil
	}
	samples, err := audio.Resample(c.speechSamples, c.speechSampleRate, targetRate)
	if err != nil {
		message := fmt.Sprintf(
			"integration config %s: speechWav resample %d -> %d: %v",
			c.path,
			c.speechSampleRate,
			targetRate,
			err,
		)
		t.Fatal(integrationRedactSecrets(c, message))
	}
	if len(samples) == 0 {
		message := fmt.Sprintf("integration config %s: speechWav produced no samples at %d Hz", c.path, targetRate)
		t.Fatal(integrationRedactSecrets(c, message))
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
