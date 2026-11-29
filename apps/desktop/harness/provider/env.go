package provider

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultModel is the model FromEnv names when GOTATO_MODEL is unset.
	DefaultModel = "claude-haiku-5-5"
	// DefaultEffort is the effort FromEnv names when GOTATO_EFFORT is unset.
	DefaultEffort = "xhigh"
	// keyVariable is the variable that holds the API key, in the environment
	// and in the file.
	keyVariable = "ANTHROPIC_API_KEY"
	// keyFileName is the name of the file that may hold the key.
	keyFileName = "env"
)

// FromEnv reads a Config from the environment: ANTHROPIC_API_KEY, GOTATO_MODEL,
// GOTATO_EFFORT and GOTATO_ENDPOINT. A key the environment does not hold is read
// from the file ~/.config/gotato/env, which holds lines of NAME=value. With
// no key anywhere it returns the rest of the Config and an error that says
// where it looked.
func FromEnv() (Config, error) {
	cfg := Config{
		Endpoint: os.Getenv("GOTATO_ENDPOINT"),
		APIKey:   os.Getenv(keyVariable),
		Model:    os.Getenv("GOTATO_MODEL"),
		Effort:   os.Getenv("GOTATO_EFFORT"),
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.Effort == "" {
		cfg.Effort = DefaultEffort
	}
	if cfg.APIKey != "" {
		return cfg, nil
	}
	dir, err := keyDir()
	if err != nil {
		return cfg, err
	}
	key, err := readKey(dir)
	if err != nil {
		return cfg, err
	}
	if key == "" {
		return cfg, fmt.Errorf("provider: no %s in the environment or in %s", keyVariable, filepath.Join(dir, keyFileName))
	}
	cfg.APIKey = key
	return cfg, nil
}

// keyDir is the directory of the file that may hold the key.
func keyDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("provider: find the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "gotato"), nil
}

// readKey returns the key that the key file of dir names, or "" when the
// file is missing or names none. It reads through dir alone, so no name can
// reach a file outside it.
func readKey(dir string) (string, error) {
	content, err := fs.ReadFile(os.DirFS(dir), keyFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("provider: read the key file: %w", err)
	}
	for line := range strings.SplitSeq(string(content), "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if found && strings.TrimSpace(name) == keyVariable {
			return strings.TrimSpace(value), nil
		}
	}
	return "", nil
}
