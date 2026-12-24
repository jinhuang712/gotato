//go:build !windows

package rules

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A pipe in the place of a rule file is a problem, and does not hold up the rest.
func TestAPipeIsNoRule(t *testing.T) {
	t.Parallel()
	root, path := ruleOnDisk(t, "Text.\n", 0o644)
	if err := syscall.Mkfifo(filepath.Join(filepath.Dir(path), "pipe.md"), 0o644); err != nil {
		t.Skipf("no pipes here: %v", err)
	}
	found, problems := rulesOf(t, LayerGlobal, root).Scan()
	if len(found) != 1 || len(problems) != 1 || !strings.Contains(problems[0], "pipe.md: rules: invalid: is not a regular file") {
		t.Errorf("Scan = %+v, %q", found, problems)
	}
}
