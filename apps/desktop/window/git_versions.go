package window

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const diffMaxBytes = 512 * 1024

var (
	errNoRevision = errors.New("window: no local revision to compare")
	errDiffBinary = errors.New("window: comparison needs UTF-8 text")
	errDiffLarge  = errors.New("window: file too large to compare")
)

// gitVersions reads one recorded path at HEAD and on disk. Only a successful
// lookup in a known tree can establish that the file is new.
func gitVersions(ctx context.Context, root, path string) (before, after string, err error) {
	rel := reviewPath(root, path)
	if rel == "" {
		return "", "", errNoRevision
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", "", errNoRevision
	}
	defer func() { _ = dir.Close() }()
	if !sameRepository(dir, rel) {
		return "", "", errNoRevision
	}
	blob, err := headBlob(ctx, root, rel)
	if err != nil {
		return "", "", err
	}
	if blob != "" {
		before, err = gitText(ctx, root, "cat-file", "blob", blob)
		if err != nil {
			return "", "", err
		}
	}
	after, err = workingText(dir, rel)
	if errors.Is(err, os.ErrNotExist) {
		if blob == "" {
			return "", "", errNoRevision
		}
		return before, "", nil
	}
	if err != nil {
		return "", "", err
	}
	return before, after, nil
}

func reviewPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	// [SECURITY] a recorded path cannot name a file outside the local workspace.
	if err != nil || !filepath.IsAbs(root) || !filepath.IsLocal(rel) || rel == "." {
		return ""
	}
	for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		// [SECURITY] never expose Git metadata as an untracked file.
		if strings.EqualFold(part, ".git") {
			return ""
		}
	}
	return rel
}

// [DATA-LOSS] HEAD cannot identify files reached through links or another repository.
func sameRepository(dir *os.Root, rel string) bool {
	for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
		info, err := dir.Lstat(parent)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() {
			return false
		}
		if _, err := dir.Lstat(filepath.Join(parent, ".git")); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

func workingText(dir *os.Root, rel string) (string, error) {
	info, err := dir.Lstat(rel)
	if errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err != nil {
		return "", errNoRevision
	}
	// [LIVENESS] opening a pipe can block indefinitely. Only read ordinary files.
	if !info.Mode().IsRegular() {
		return "", errNoRevision
	}
	file, err := dir.Open(rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	return readDiffText(file)
}

// headBlob returns the object ID of an ordinary file, or "" if absent at HEAD.
func headBlob(ctx context.Context, root, rel string) (string, error) {
	inside, err := gitText(ctx, root, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(inside) != "true" {
		return "", errNoRevision
	}
	entry, err := gitText(ctx, root, "ls-tree", "HEAD", "--", filepath.ToSlash(rel))
	if err != nil || entry == "" {
		return "", err
	}
	header, _, _ := strings.Cut(entry, "\t")
	fields := strings.Fields(header)
	// [CONTRACT] a link, tree or submodule has no regular file to compare.
	if len(fields) != 3 || (fields[0] != "100644" && fields[0] != "100755") {
		return "", errNoRevision
	}
	return fields[2], nil
}

// gitText reads raw Git data without invoking a diff driver or checkout filter.
func gitText(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--literal-pathspecs"}, args...)...)
	cmd.Dir = root
	// [SECURITY] disable network access and prompts, and discard inherited Git overrides.
	cmd.Env = []string{"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1"}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", cmp.Or(ctx.Err(), errNoRevision)
	}
	text, err := readDiffText(out)
	// [LIVENESS] release a writer still producing a blob over the limit.
	_ = out.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	if waitErr != nil {
		return "", errNoRevision
	}
	return text, nil
}

func readDiffText(r io.Reader) (string, error) {
	// [LIVENESS] cap both reads even if the file is growing.
	data, err := io.ReadAll(io.LimitReader(r, diffMaxBytes+1))
	if err != nil {
		return "", err
	}
	text := string(data)
	return text, validateDiffText(text)
}

func validateDiffText(text string) error {
	if len(text) > diffMaxBytes {
		return errDiffLarge
	}
	if strings.IndexByte(text, 0) >= 0 || !utf8.ValidString(text) {
		return errDiffBinary
	}
	return nil
}
