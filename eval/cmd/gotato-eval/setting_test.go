package main

import (
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/jinhuang712/gotato/models/catalog"
)

// The commit of a build is its vcs.revision, marked dirty when it held
// changes, and empty when the build has no stamp.
func TestCommitOfSettings(t *testing.T) {
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "abc"}
	cases := []struct {
		settings []debug.BuildSetting
		want     string
	}{
		{nil, ""},
		{[]debug.BuildSetting{rev}, "abc"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "false"}}, "abc"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "true"}}, "abc+dirty"},
		{[]debug.BuildSetting{{Key: "vcs.modified", Value: "true"}}, ""},
	}
	for _, c := range cases {
		if got := commitOfSettings(c.settings); got != c.want {
			t.Errorf("commitOfSettings(%v) = %q, want %q", c.settings, got, c.want)
		}
	}
}

// A file that is not a Go binary has no commit.
func TestBinaryCommitOfAFileWithNoStamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none")
	if got := binaryCommit(path); got != "" {
		t.Errorf("binaryCommit of a missing file = %q", got)
	}
}

// Every trial of a run records the run's variant and rates.
func TestBaseEnvRecordsTheVariant(t *testing.T) {
	env := baseEnv("", "short-prompt", "p/m", catalog.Rates{Input: 1})
	if env.Variant != "short-prompt" || env.Rates == nil || env.Commit != "" {
		t.Errorf("env = %+v", env)
	}
}
