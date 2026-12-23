package window

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeVersion(t *testing.T, root, name, text string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func testGit(t *testing.T, root string) func(...string) {
	t.Helper()
	return func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestGitVersions(t *testing.T) {
	root := t.TempDir()
	git := testGit(t, root)
	check := func(dir, path, before, after string, want error) {
		t.Helper()
		gotBefore, gotAfter, err := gitVersions(t.Context(), dir, path)
		if !errors.Is(err, want) || gotBefore != before || gotAfter != after {
			t.Errorf("%s: got (%.40q, %.40q, %v), want (%.40q, %.40q, %v)", path, gotBefore, gotAfter, err, before, after, want)
		}
	}

	sub := filepath.Join(root, "workspace")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	const name = "-file [1] with spaces"
	path := writeVersion(t, sub, name, "原文\n")
	check(root, path, "", "", errNoRevision)
	git("init", "-q")
	check(root, path, "", "", errNoRevision)
	deleted := writeVersion(t, root, "deleted", "gone")
	binary := writeVersion(t, root, "binary", "a\x00b")
	large := writeVersion(t, root, "large", strings.Repeat("x", diffMaxBytes+1))
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base")

	writeVersion(t, sub, name, "staged\n")
	git("add", ".")
	writeVersion(t, sub, name, "current")
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	check(sub, path, "原文\n", "current", nil)
	check(root, deleted, "gone", "", nil)
	check(root, filepath.Join(root, ".git", "config"), "", "", errNoRevision)
	if err := os.Symlink("workspace", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	check(root, filepath.Join(root, "alias", name), "", "", errNoRevision)
	nested := filepath.Join(root, "nested")
	git("init", "-q", "nested")
	check(root, writeVersion(t, nested, "file", "from another repository"), "", "", errNoRevision)
	check(root, filepath.Join(root, "missing"), "", "", errNoRevision)
	check(sub, writeVersion(t, sub, "-file 1 with spaces", "new"), "", "new", nil)
	check(root, writeVersion(t, root, ":(glob)*", "literal"), "", "literal", nil)
	check(root, binary, "", "", errDiffBinary)
	check(root, large, "", "", errDiffLarge)
	check(root, writeVersion(t, root, "invalid", "\xff"), "", "", errDiffBinary)
	check(root, writeVersion(t, root, "over", strings.Repeat("x", diffMaxBytes+1)), "", "", errDiffLarge)
	atLimit := strings.Repeat("x", diffMaxBytes)
	check(root, writeVersion(t, root, "limit", atLimit), "", atLimit, nil)

	check(root, sub, "", "", errNoRevision)
	check(root, name, "", "", errNoRevision)
	check(sub, deleted, "", "", errNoRevision)
	outside := t.TempDir()
	writeVersion(t, outside, "secret", "private")
	link := filepath.Join(sub, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	check(sub, link, "", "", errNoRevision)
	check(sub, filepath.Join(link, "secret"), "", "", errNoRevision)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := gitVersions(ctx, root, path); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	check(root, path, "", "", errNoRevision)
}
