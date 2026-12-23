package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/runtime/store"
)

// A Beat that cannot read the Instance's row does not know that the row has not
// expired, so it fails and writes nothing.
func TestFileStoreBeatDoesNotRenewARowItCannotRead(t *testing.T) {
	t.Parallel()
	dir, now := t.TempDir(), time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	st, err := store.NewFileStore(dir, store.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	row := store.InstanceRow{ID: "a"}
	if err := st.Beat(t.Context(), row, time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	path := filepath.Join(dir, ".instances", "a.json")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("this user reads a file of mode 0")
	}
	if err := st.Beat(t.Context(), row, time.Second); err == nil {
		t.Fatal("a Beat on a row that cannot be read succeeded")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Beat(t.Context(), row, time.Second); !errors.Is(err, store.ErrExpired) {
		t.Fatalf("a Beat on the expired row = %v, want ErrExpired", err)
	}
}
