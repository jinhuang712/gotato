package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/catalog"
)

// Settings is what the person states in contract.ModelsFile.
type Settings struct {
	// Default is the model and effort a new conversation uses.
	Default Choice `json:"default"`
	// Show are the models the selector offers, as "<provider>/<model>".
	// None offers the newest models of each connected provider.
	Show []string `json:"show,omitempty"`
	// Providers add a provider the catalog lacks, or put facts over one it
	// has, by provider ID.
	Providers map[string]Entry `json:"providers,omitempty"`
}

// Choice is a model and an effort.
type Choice struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// Entry is a provider as the person states it: the catalog's
// facts, and Key, the variable that holds its key.
type Entry struct {
	catalog.Provider
	Key string `json:"key,omitempty"`
}

// readKeys returns the values the key file of dir names, by name, and none
// when the file is missing. It reads through dir alone, so no name can reach
// a file outside it.
func readKeys(dir string) (map[string]string, error) {
	if dir == "" {
		return nil, nil
	}
	content, err := fs.ReadFile(os.DirFS(dir), contract.KeyFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Join(dir, contract.KeyFile), err)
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

// readSettings reads the models file of dir; a missing file states nothing.
func readSettings(dir string) (Settings, error) {
	if dir == "" {
		return Settings{}, nil
	}
	path := filepath.Join(dir, contract.ModelsFile)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read %s: %w", path, err)
	}
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		return Settings{}, fmt.Errorf("read %s: %w", path, err)
	}
	return s, nil
}
