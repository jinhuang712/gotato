package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The Daemon on a machine of one CPU still runs other Sessions while one waits
// for the disk, and one on a larger machine keeps what Go chose. What a person
// chose holds on either.
//
//nolint:paralleltest // GOMAXPROCS belongs to the whole process.
func TestTheDaemonRunsSeveralGoroutinesUnlessAPersonChose(t *testing.T) {
	// A home that is a file has the Daemon end before it serves.
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	was := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(was)
	for name, c := range map[string]struct {
		chosen    string
		now, want int
	}{
		"one CPU":                         {now: 1, want: leastProcs},
		"as many as it needs":             {now: leastProcs, want: leastProcs},
		"a larger machine":                {now: 2 * leastProcs, want: 2 * leastProcs},
		"a person chose one":              {chosen: "1", now: 1, want: 1},
		"a person chose two":              {chosen: "2", now: 2, want: 2},
		"a choice that Go passes over":    {chosen: "0", now: 1, want: leastProcs},
		"a choice that is no number":      {chosen: "many", now: 1, want: leastProcs},
		"a person chose more than it has": {chosen: "16", now: 16, want: 16},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(envProcs, c.chosen)
			runtime.GOMAXPROCS(c.now)
			if err := (Command{}).runDaemon(); err == nil {
				t.Fatal("the Daemon served a home that is a file")
			}
			if got := runtime.GOMAXPROCS(0); got != c.want {
				t.Errorf("the Daemon runs %d at once, want %d", got, c.want)
			}
		})
	}
}
