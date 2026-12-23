// Package config loads Lily configuration: engine profiles from a JSON file
// plus environment overrides via koanf.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	jsonparser "github.com/knadh/koanf/parsers/json"
	env "github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/platform/secrets"
)

const (
	envPrefix      = "LILY_"
	configFileName = "config.json"
	appDirName     = "Lily"
)

// Config is the loaded application configuration.
type Config struct {
	LLM              []engines.Profile
	STT              []engines.Profile
	TTS              []engines.Profile
	DBPath           string
	LogLevel         string
	ArbiterProfileID engines.ProfileID
}

type scalarConfig struct {
	DBPath           string            `mapstructure:"dbPath"`
	LogLevel         string            `mapstructure:"logLevel"`
	ArbiterProfileID engines.ProfileID `mapstructure:"arbiterProfileId"`
}

// DefaultConfigDir returns the per-user Lily config directory
// (%APPDATA%\Lily on Windows, os.UserConfigDir()/Lily elsewhere).
func DefaultConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: user config dir: %w", err)
	}
	return filepath.Join(base, appDirName), nil
}

// ConfigFilePath returns the config file path: LILY_CONFIG override or
// <configDir>/config.json.
func ConfigFilePath() (string, error) {
	if override := os.Getenv("LILY_CONFIG"); override != "" {
		return override, nil
	}
	dir, err := DefaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// EnvFilePath returns the .env file path: LILY_ENV_FILE override, then
// <configDir>/.env, then ./.env. An empty result means "no .env file".
func EnvFilePath() string {
	if override := os.Getenv("LILY_ENV_FILE"); override != "" {
		return override
	}
	if dir, err := DefaultConfigDir(); err == nil {
		candidate := filepath.Join(dir, ".env")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if _, err := os.Stat(".env"); err == nil {
		return ".env"
	}
	return ""
}

// Load reads the configuration. A missing config file is not an error:
// the result contains empty profiles and default paths. Precedence:
// config JSON < .env file < process environment.
func Load() (*Config, error) {
	path, err := ConfigFilePath()
	if err != nil {
		return nil, err
	}
	return load(path, EnvFilePath(), os.Environ())
}

func load(cfgPath, envFile string, environ []string) (*Config, error) {
	k := koanf.New(".")

	if _, err := os.Stat(cfgPath); err == nil {
		if err := k.Load(file.Provider(cfgPath), jsonparser.Parser()); err != nil {
			return nil, fmt.Errorf("config: load %s: %w", cfgPath, err)
		}
	}

	envValues, err := secrets.LoadDotEnv(envFile)
	if err != nil {
		return nil, fmt.Errorf("config: load env file %s: %w", envFile, err)
	}
	overrides := map[string]any{}
	for key, value := range envValues {
		if mapped, mappedValue := transformEnvKey(key, value); mapped != "" {
			overrides[mapped] = mappedValue
		}
	}
	if len(overrides) > 0 {
		if err := k.Load(staticProvider(overrides), nil); err != nil {
			return nil, fmt.Errorf("config: load env file overrides: %w", err)
		}
	}

	if err := k.Load(env.Provider(".", env.Opt{
		Prefix:        envPrefix,
		EnvironFunc:   func() []string { return environ },
		TransformFunc: transformEnvKey,
	}), nil); err != nil {
		return nil, fmt.Errorf("config: load env: %w", err)
	}

	var scalars scalarConfig
	if err := k.Unmarshal("", &scalars); err != nil {
		return nil, fmt.Errorf("config: unmarshal: %w", err)
	}

	cfg := &Config{
		LLM:              []engines.Profile{},
		STT:              []engines.Profile{},
		TTS:              []engines.Profile{},
		DBPath:           scalars.DBPath,
		LogLevel:         scalars.LogLevel,
		ArbiterProfileID: scalars.ArbiterProfileID,
	}
	for _, section := range []struct {
		key    string
		kind   engines.EngineType
		target *[]engines.Profile
	}{
		{key: "engines.llm", kind: engines.EngineLLM, target: &cfg.LLM},
		{key: "engines.stt", kind: engines.EngineSTT, target: &cfg.STT},
		{key: "engines.tts", kind: engines.EngineTTS, target: &cfg.TTS},
	} {
		profiles, err := loadProfiles(k, section.key, section.kind)
		if err != nil {
			return nil, err
		}
		*section.target = profiles
	}

	if cfg.ArbiterProfileID != "" && !hasLLMProfile(cfg.LLM, cfg.ArbiterProfileID) {
		return nil, fmt.Errorf("config: arbiterProfileId %q: unknown llm profile", cfg.ArbiterProfileID)
	}

	if cfg.DBPath == "" {
		dir, err := DefaultConfigDir()
		if err != nil {
			return nil, err
		}
		cfg.DBPath = filepath.Join(dir, "lily.db")
	}
	return cfg, nil
}

func hasLLMProfile(profiles []engines.Profile, id engines.ProfileID) bool {
	for _, p := range profiles {
		if p.ID == id {
			return true
		}
	}
	return false
}

// loadProfiles extracts an engine section through a JSON round-trip so that
// Params stays json.RawMessage.
func loadProfiles(k *koanf.Koanf, key string, kind engines.EngineType) ([]engines.Profile, error) {
	raw := k.Get(key)
	if raw == nil {
		return []engines.Profile{}, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("config: encode %s: %w", key, err)
	}
	var profiles []engines.Profile
	if err := json.Unmarshal(data, &profiles); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", key, err)
	}

	seen := map[engines.ProfileID]struct{}{}
	for _, p := range profiles {
		if p.ID == "" {
			return nil, fmt.Errorf("config: %s: profile with empty id", key)
		}
		if p.Engine == "" {
			return nil, fmt.Errorf("config: %s: profile %q: empty engine", key, p.ID)
		}
		if p.Type != kind {
			return nil, fmt.Errorf("config: %s: profile %q: type %q does not match section", key, p.ID, p.Type)
		}
		if _, dup := seen[p.ID]; dup {
			return nil, fmt.Errorf("config: %s: duplicate profile id %q", key, p.ID)
		}
		seen[p.ID] = struct{}{}
	}
	return profiles, nil
}

// transformEnvKey maps supported LILY_* variables to koanf keys; unknown
// variables are ignored.
func transformEnvKey(key, value string) (string, any) {
	switch key {
	case "LILY_DB_PATH":
		return "dbPath", value
	case "LILY_LOG_LEVEL":
		return "logLevel", value
	default:
		return "", nil
	}
}

// staticProvider serves a fixed map as koanf configuration.
type staticProvider map[string]any

func (s staticProvider) Read() (map[string]any, error) {
	return s, nil
}

func (s staticProvider) ReadBytes() ([]byte, error) {
	return nil, nil
}
