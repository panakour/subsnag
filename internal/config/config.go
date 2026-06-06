// Package config loads and persists the subsnag CLI configuration, including the
// OpenSubtitles API key, user agent, saved auth token, and preferred languages.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Config holds the persisted settings for the subsnag CLI.
type Config struct {
	APIKey    string   `json:"api_key"`
	UserAgent string   `json:"user_agent"`
	Username  string   `json:"username"`
	Token     string   `json:"token"`
	BaseURL   string   `json:"base_url"`
	Languages []string `json:"languages"`
}

// Path returns the absolute path to the configuration file.
//
// If the SUBSNAG_CONFIG environment variable is set, its value is returned
// verbatim. Otherwise the base directory is XDG_CONFIG_HOME, falling back to
// ~/.config on every platform (including macOS) for a single, predictable
// location; the file lives at <base>/subsnag/config.json.
func Path() (string, error) {
	if p := os.Getenv("SUBSNAG_CONFIG"); p != "" {
		return p, nil
	}

	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("config: determine home dir: %w", err)
		}
		base = filepath.Join(home, ".config")
	}

	return filepath.Join(base, "subsnag", "config.json"), nil
}

// Load reads the configuration from Path.
//
// It returns exactly what is stored on disk: environment variables such as
// SUBSNAG_API_KEY and SUBSNAG_USER_AGENT are deliberately NOT folded in here, so that
// ephemeral env overrides can never be persisted back to the file by a
// later Save. The CLI resolves env precedence at the point of use. If the
// configuration file does not exist, an empty Config is returned with a nil
// error.
func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}

	cfg := &Config{}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}

	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}

	return cfg, nil
}

// Save writes the configuration to Path as indented JSON.
//
// The parent directory is created with mode 0700 and the file is written with
// mode 0600 because it may contain an authentication token and API key. The
// file mode is enforced with an explicit Chmod so a pre-existing, more
// permissive config file is tightened rather than left world-readable.
func (c *Config) Save() error {
	path, err := Path()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: create dir: %w", err)
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("config: marshal: %w", err)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("config: chmod %s: %w", path, err)
	}

	return nil
}
