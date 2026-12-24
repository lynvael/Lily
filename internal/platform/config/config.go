// Package config loads Lily's scalar configuration (database path and log
// level) from a JSON file with environment overrides via koanf. Engine
// profiles live in the profile catalog, not in config.json.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	jsonparser "github.com/knadh/koanf/parsers/json"
	env "github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

const (
	envPrefix      = "LILY_"
	configFileName = "config.json"
	logFileName    = "lily.log"
	appDirName     = "Lily"
)

// Config is the loaded application configuration.
type Config struct {
	DBPath   string
	LogLevel string
}

type scalarConfig struct {
	DBPath   string `mapstructure:"dbPath"`
	LogLevel string `mapstructure:"logLevel"`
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

// LogFilePath returns the application log file path: <configDir>/lily.log.
func LogFilePath() (string, error) {
	dir, err := DefaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, logFileName), nil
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

// Load reads the configuration. A missing config file is not an error; unknown
// keys (including legacy engine profiles) are ignored. Precedence:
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
		DBPath:   scalars.DBPath,
		LogLevel: scalars.LogLevel,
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
