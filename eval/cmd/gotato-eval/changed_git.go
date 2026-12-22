package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// changedFiles is what the branch committed since base and what the working
// tree holds beside it, as scripts/check-changed.sh reads them, and the base
// it read them against.
func changedFiles(root, base string) ([]string, string, error) {
	if base == "" {
		branch, err := git(root, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return nil, "", err
		}
		if base, _ = git(root, "config", "branch."+branch+".wtBase"); base == "" {
			return nil, "", errors.New("changed: no base is recorded for this branch; name one with --base")
		}
	}
	var files []string
	for _, args := range [][]string{
		{"diff", "--name-only", "-z", base + "...HEAD"},
		{"diff", "--name-only", "-z", "HEAD"},
		{"ls-files", "-z", "--others", "--exclude-standard"},
	} {
		text, err := git(root, args...)
		if err != nil {
			return nil, "", err
		}
		files = addOnce(files, splitNames(text)...)
	}
	return files, base, nil
}

// splitNames is the paths of git's output under -z, which ends each with a
// NUL and quotes none, so a name may hold a space.
func splitNames(text string) []string {
	var names []string
	for name := range strings.SplitSeq(text, "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// git runs a git command in dir and returns its output, trimmed.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	text, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(text)), nil
}
