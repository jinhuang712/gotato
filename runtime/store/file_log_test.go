package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/runtime/store"
)

// A file that holds no Entries is no write of ours. Every reader refuses it by
// name, as it refuses a file that does not parse.
func TestFileStoreRefusesAWriteWithoutEntries(t *testing.T) {
	t.Parallel()
	dir, _, _ := lookStores(t)
	epochs, err := os.ReadDir(filepath.Join(dir, "r"))
	if err != nil || len(epochs) != 1 {
		t.Fatalf("epoch directories = %v, %v", epochs, err)
	}
	const damaged = "00000000000000000005.json"
	if err := os.WriteFile(filepath.Join(dir, "r", epochs[0].Name(), damaged), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for call, do := range map[string]func() error{
		"Load":   func() error { _, err := st.Load(ctx, "r"); return err },
		"Log":    func() error { _, err := st.Log(ctx, "r", 0, 0); return err },
		"List":   func() error { _, err := st.List(ctx, store.ListQuery{}); return err },
		"Append": func() error { return st.Append(ctx, "r", 4, lookEntries(5, 6), lookHeader("e1")) },
	} {
		if err := do(); err == nil || !strings.Contains(err.Error(), damaged) {
			t.Errorf("%s = %v, want an error that names %s", call, err, damaged)
		}
	}
}
