package main

import (
	"io"
	"os"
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

func TestRepoRootFindsTheCurrentHarnessCommand(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "harness", "cmd", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.EvalSymlinks(string(currentRepo())); got != want {
		t.Errorf("currentRepo = %q, want %q", got, want)
	}
}

func TestRunAcceptsGotatoBinary(t *testing.T) {
	args := []string{"--task", "example", "--model", "p/m", "--max-cost", "1"}
	if flags, err := parseRunFlags(append(args, "--gotato", "/path/to/binary"), io.Discard); err != nil || flags.gotato != "/path/to/binary" {
		t.Errorf("--gotato selected %q, %v", flags.gotato, err)
	}
	if _, err := parseRunFlags(append(args, "--gotato-run", "/path/to/binary"), io.Discard); err == nil {
		t.Error("obsolete flag was accepted")
	}
}
