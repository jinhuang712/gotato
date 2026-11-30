package window

import (
	"os"
	"path/filepath"
	"testing"
)

// Long code lines wrap unless the person turned wrapping off: a file that
// does not name it wraps, and a stored false is kept.
func TestWrapCodeIsOnUntilTurnedOff(t *testing.T) {
	if !defaultPrefs().WrapCode {
		t.Error("the defaults do not wrap code")
	}
	dir := t.TempDir()
	for body, want := range map[string]bool{
		`{"theme":"dark"}`:                   true,
		`{"theme":"dark","wrap_code":false}`: false,
		`{"theme":"light","wrap_code":true}`: true,
	} {
		path := filepath.Join(dir, "window.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := loadPrefs(path).WrapCode; got != want {
			t.Errorf("%s wraps %v, want %v", body, got, want)
		}
	}
}
