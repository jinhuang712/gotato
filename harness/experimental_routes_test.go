package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/experimental"
)

// A change of the flags that the disk refuses is the Daemon's failure, and one
// that the person's own text refuses is a wrong request.
func TestAFailedChangeOfTheFlagsSaysWhoseItIs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		make func(path string) error
		want int
	}{
		{"a file that cannot be read", func(path string) error { return os.MkdirAll(filepath.Join(path, "child"), 0o700) }, http.StatusInternalServerError},
		{"a text that does not parse", func(path string) error { return os.WriteFile(path, []byte("{bad"), 0o600) }, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			global := t.TempDir()
			if err := tc.make(filepath.Join(global, contract.ExperimentalFile)); err != nil {
				t.Fatal(err)
			}
			r := newRig(t, nil, func(cfg *testConfig) { cfg.Experimental = experimental.New(global) })
			on := true
			if status, answer := r.raw(http.MethodPost, contract.RouteExperimental, contract.SetExperimental{Remember: &on}); status != tc.want {
				t.Errorf("answer = %d %s, want %d", status, answer, tc.want)
			}
		})
	}
}
