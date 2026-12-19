package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"zerno/internal/paths"
)

// ErrInvalidJSON marks failures decoding parameters.json as JSON.
var ErrInvalidJSON = errors.New("invalid JSON")

func getConfigDir() string {
	return paths.ConfDir(false)
}

// paramsFileOverride redirects getParametersFile() to a custom location;
// used by tests. Empty means the default ~/.zerno/parameters.json.
var paramsFileOverride string

func getParametersFile() string {
	if paramsFileOverride != "" {
		return paramsFileOverride
	}
	path := filepath.Join(getConfigDir(), "parameters.json")
	// root under sudo with no config in the invoking user's home yet: fall
	// back to the canonical /root copy that bootstrap laid down on the
	// installed disk, so a fresh install's first `sudo zerno sync` loads it
	// instead of requiring a new config. The user copy appears after
	// migrateUserConfig runs.
	if os.Geteuid() == 0 && os.Getenv("SUDO_USER") != "" {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if _, err := os.Stat("/root/.zerno/parameters.json"); err == nil {
				return "/root/.zerno/parameters.json"
			}
		}
	}
	return path
}

// ParametersPath returns the configuration file path that zerno resolves for
// the current environment.
func ParametersPath() string {
	return getParametersFile()
}

// LoadForEdit reads and decodes the resolved configuration without validating
// fields, so the editor can open valid JSON containing invalid values for
// correction. A missing file is not an error: exists is false and path is the
// location a new draft should be saved to. Malformed JSON returns an error
// wrapping ErrInvalidJSON; the file is left untouched.
func LoadForEdit() (cfg *Config, path string, exists bool, err error) {
	path = getParametersFile()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, path, false, nil
		}
		return nil, path, false, fmt.Errorf("read config %s: %w", path, err)
	}

	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		return nil, path, true, fmt.Errorf("parse config %s: %w: %w", path, ErrInvalidJSON, err)
	}
	return &loaded, path, true, nil
}

// Load reads, decodes and validates the saved configuration for installation
// commands.
func Load() (*Config, error) {
	cfg, path, exists, err := LoadForEdit()
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("configuration not found at %s: %w", path, os.ErrNotExist)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration at %s: %w", path, err)
	}
	return cfg, nil
}
