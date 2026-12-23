package local

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestLocalWorkspaceResolution(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := localWorkspace(dir + "/./")
	if err != nil || got != filepath.Clean(dir) {
		t.Fatalf("localWorkspace(%q) = %q, %v, want %q", dir+"/./", got, err, filepath.Clean(dir))
	}
	gotEmpty, err := localWorkspace("")
	if err != nil || gotEmpty != "" {
		t.Fatalf("localWorkspace(\"\") = %q, %v, want empty unbound workspace", gotEmpty, err)
	}
	missing := filepath.Join(dir, "missing")
	if _, err := localWorkspace(missing); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("localWorkspace(missing) err = %v, want CodeInvalidArgument", err)
	}
}

// A workspace that cannot be used is refused with what the system says of it,
// and one that is a file with that.
func TestAWorkspaceThatCannotBeUsedSaysWhy(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	_, statErr := os.Stat(missing)
	var said *fs.PathError
	if !errors.As(statErr, &said) {
		t.Fatalf("Stat of a missing folder: %v", statErr)
	}
	for asked, want := range map[string]string{file: "is not a directory", missing: said.Err.Error()} {
		_, err := localWorkspace(asked)
		if err == nil || !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), want) {
			t.Errorf("localWorkspace(%s) = %v, want %q", asked, err, want)
		}
	}
}
