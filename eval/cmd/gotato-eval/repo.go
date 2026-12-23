package main

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// repo is the root of the repository the command runs in, or empty outside
// it.
type repo string

// headlessCommand is the folder of the harness's headless command; the folder
// that holds it is the repository's root.
const headlessCommand = "harness/cmd/gotato"

// The folders of the repository the evaluation reads and writes, from its
// root.
const (
	harnessDir   = "harness"
	tasksDir     = "eval/tasks"
	baselinesDir = "eval/baselines"
	// resultsDir holds each run's raw output, and Git ignores it.
	resultsDir = "eval/results"
	// runsDir records every run's trials, stripped, so a reading stays with the
	// change it was taken for.
	runsDir = "eval/runs"
)

// runExt is the extension of a file that holds a run.
const runExt = ".jsonl"

// errOutside is a command that needs the repository and runs outside it.
var errOutside = errors.New("not inside the repository, so name the folder or the executable with a flag")

// currentRepo is the nearest folder, from the current one up, that holds the
// headless command.
func currentRepo() repo {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, headlessCommand)); err == nil {
			return repo(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// path is the path of a file or a folder under the root.
func (r repo) path(elements ...string) string {
	return filepath.Join(append([]string{string(r)}, elements...)...)
}

// folder is the folder a flag named, or else dir of the repository.
func (r repo) folder(named, dir string) (string, error) {
	switch {
	case named != "":
		return named, nil
	case r == "":
		return "", errOutside
	}
	return r.path(dir), nil
}

// runStamp names a run by the time it starts.
func runStamp() string { return time.Now().Format("20060102-150405") }
