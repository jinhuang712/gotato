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
	// fileName is the name of the file that holds what the environment lacks.
	fileName = "env"
)

// The variables FromEnv reads, in the environment and in the file.
const (
	keyVariable      = "ANTHROPIC_API_KEY"
	endpointVariable = "GOTATO_ENDPOINT"
	modelVariable    = "GOTATO_MODEL"
	effortVariable   = "GOTATO_EFFORT"
)

// FromEnv reads a Config from ANTHROPIC_API_KEY, GOTATO_ENDPOINT, GOTATO_MODEL
// and GOTATO_EFFORT. Each is taken from the environment, and one the
// environment does not hold from the file ~/.config/gotato/env, which holds
// lines of NAME=value: an app opened from the Finder has no shell environment.
// With no key anywhere it returns the rest of the Config and an error that
// says where it looked.
func FromEnv() (Config, error) {
	dir, err := fileDir()
	if err != nil {
		return fromValues(os.Getenv), err
	}
	file, err := readFile(dir)
	if err != nil {
		return fromValues(os.Getenv), err
	}
	cfg := fromValues(func(name string) string {
		if value := os.Getenv(name); value != "" {
			return value
		}
		return file[name]
	})
	if cfg.APIKey == "" {
		return cfg, fmt.Errorf("provider: no %s in the environment or in %s", keyVariable, filepath.Join(dir, fileName))
	}
	return cfg, nil
}

// fromValues is the Config of the variables value answers for, with the
// defaults for a model and an effort it does not name.
func fromValues(value func(name string) string) Config {
	cfg := Config{
		Endpoint: value(endpointVariable),
		APIKey:   value(keyVariable),
		Model:    value(modelVariable),
		Effort:   value(effortVariable),
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.Effort == "" {
		cfg.Effort = DefaultEffort
	}
	return cfg
}

// fileDir is the directory of the file.
func fileDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("provider: find the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "gotato"), nil
}

// readFile returns the values the file of dir names, by name, and none when
// the file is missing. It reads through dir alone, so no name can reach a
// file outside it.
func readFile(dir string) (map[string]string, error) {
	content, err := fs.ReadFile(os.DirFS(dir), fileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("provider: read the file %s: %w", fileName, err)
	}
	values := map[string]string{}
	for line := range strings.SplitSeq(string(content), "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if found {
			values[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return values, nil
}
