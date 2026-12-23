package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// defaultWorkspaceDir returns the durable Gotato-owned default workspace
// directory used by unbound Sessions (created lazily on first use). Unlike a
// Scratchpad, it persists across idle Set Aside and Daemon restarts.
func (s *Sandbox) defaultWorkspaceDir() (string, error) {
	raw := strings.TrimSpace(s.cfg.DefaultWorkspace)
	if raw == "" {
		return "", errors.New("no default workspace configured")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("resolve default workspace %q: %w", raw, err)
	}
	if err := os.MkdirAll(abs, dirMode); err != nil {
		return "", fmt.Errorf("create default workspace %s: %w", abs, err)
	}
	return abs, nil
}
