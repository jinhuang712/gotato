package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// changedFiles is what the branch committed since base and what the working
// tree holds beside it, as scripts/check-changed.sh reads them, and the base
// it read them against.
func changedFiles(ctx context.Context, root repo, base string) ([]string, string, error) {
	if base == "" {
		branch, err := git(ctx, root, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return nil, "", err
		}
		// Git exits 1 for a key that is not set, so its error says no more than the empty value.
		if base, _ = git(ctx, root, "config", "branch."+branch+".wtBase"); base == "" {
			return nil, "", errors.New("changed: no base is recorded for this branch; name one with --base")
		}
	}
	var files []string
	for _, args := range [][]string{
		{"diff", "--name-only", "-z", base + "...HEAD"},
		{"diff", "--name-only", "-z", "HEAD"},
		{"ls-files", "-z", "--others", "--exclude-standard"},
	} {
		text, err := git(ctx, root, args...)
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

// git runs a git command at root and returns its output, trimmed.
func git(ctx context.Context, root repo, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = string(root)
	cmd.Stderr = os.Stderr
	text, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(text)), nil
}
