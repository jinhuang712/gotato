package rules

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/promptfile"
)

// rulesOf is the rules directory of layer in root.
func rulesOf(t *testing.T, layer Layer, root string) Dir {
	t.Helper()
	dir, err := DirOf(layer, root)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDirCRUDRevisionAndSymlinkProtection(t *testing.T) {
	root := t.TempDir()

	saved, err := rulesOf(t, LayerGlobal, root).Save("ask-before-push", NoRevision, Rule{
		Description: "Ask before push", Required: true, Priority: PriorityHigh, Enabled: true, Body: "Always ask first.",
	})
	if err != nil {
		t.Fatalf("Save create: %v", err)
	}
	if saved.Key != contract.RuleKey(string(LayerGlobal), root, "ask-before-push") {
		t.Fatalf("key = %q", saved.Key)
	}
	// Non-clobbering create rejects duplicate.
	_, err = rulesOf(t, LayerGlobal, root).Save("ask-before-push", NoRevision, Rule{Required: true, Priority: PriorityHigh, Enabled: true, Body: "Dup"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}

	// Toggle enabled with matching revision.
	rev := saved.Revision
	toggled, err := rulesOf(t, LayerGlobal, root).SetEnabled("ask-before-push", ExactRevision(rev), false)
	if err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if toggled.Enabled {
		t.Fatal("expected rule to be disabled")
	}
	// Stale revision returns conflict.
	if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("ask-before-push", ExactRevision(rev), true); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale SetEnabled err = %v, want ErrConflict", err)
	}

	// Delete with current revision.
	curRev := toggled.Revision
	if err := rulesOf(t, LayerGlobal, root).Delete("ask-before-push", ExactRevision(curRev)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := rulesOf(t, LayerGlobal, root).Get("ask-before-push"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete err = %v, want ErrNotFound", err)
	}
}

func TestDirRejectsSymlinkEscapes(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("secret rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rulesDir := filepath.Join(ws, ".gotato", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(rulesDir, "escape.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	found, problems := rulesOf(t, LayerWorkspace, ws).Scan()
	if len(found) != 0 {
		t.Fatalf("found symlinked rule: %+v", found)
	}
	if len(problems) == 0 || !strings.Contains(problems[0].Why, "symlink") {
		t.Fatalf("expected symlink problem, got %v", problems)
	}
	_, err := rulesOf(t, LayerWorkspace, ws).Save("escape", AnyRevision, Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "overwrite"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save over symlink err = %v, want ErrInvalid", err)
	}

	// Symlinked .gotato/rules directory must also be rejected.
	ws2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws2, ".gotato"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws2, ".gotato", "rules")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err = rulesOf(t, LayerWorkspace, ws2).Save("ok", AnyRevision, Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "x"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save into symlinked dir err = %v, want ErrInvalid", err)
	}

	// Symlinked .rules.lock must also be rejected without following the symlink.
	ws3 := t.TempDir()
	ws3Rules := filepath.Join(ws3, ".gotato", "rules")
	if err := os.MkdirAll(ws3Rules, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideLock := filepath.Join(outside, "pwned.lock")
	if err := os.Symlink(outsideLock, filepath.Join(ws3Rules, lockFileName)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err = rulesOf(t, LayerWorkspace, ws3).Save("ok", AnyRevision, Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "x"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save with symlinked lock err = %v, want ErrInvalid", err)
	}
	if _, err := os.Stat(outsideLock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlinked lock created outside target: err=%v", err)
	}
}

func TestDirSetEnabledChecksSizeLimitAndDeletedConflict(t *testing.T) {
	root := t.TempDir()
	rulesDir := filepath.Join(root, contract.RulesDir)
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nearMax := strings.Repeat("a", promptfile.MaxBytes-5)
	if err := os.WriteFile(filepath.Join(rulesDir, "huge.md"), []byte(nearMax), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("huge", AnyRevision, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("SetEnabled over size limit err = %v, want ErrInvalid", err)
	}

	// Checked SetEnabled or Delete against a missing rule returns ErrConflict, not ErrNotFound.
	stale := "deadbeef"
	if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("gone", ExactRevision(stale), false); !errors.Is(err, ErrConflict) {
		t.Fatalf("checked SetEnabled missing err = %v, want ErrConflict", err)
	}
	if err := rulesOf(t, LayerGlobal, root).Delete("gone", ExactRevision(stale)); !errors.Is(err, ErrConflict) {
		t.Fatalf("checked Delete missing err = %v, want ErrConflict", err)
	}
}

func TestDirConcurrentCreatesSerializeWithSingleWinner(t *testing.T) {
	root := t.TempDir()
	dir := rulesOf(t, LayerGlobal, root)
	const workers = 8
	var wg sync.WaitGroup
	wins := make(chan int, workers)
	conflicts := make(chan int, workers)
	for range workers {
		wg.Go(func() {
			_, err := dir.Save("race-rule", NoRevision, Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "once"})
			switch {
			case err == nil:
				wins <- 1
			case errors.Is(err, ErrConflict):
				conflicts <- 1
			default:
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
	wg.Wait()
	if len(wins) != 1 || len(conflicts) != workers-1 {
		t.Fatalf("wins=%d conflicts=%d, want 1 and %d", len(wins), len(conflicts), workers-1)
	}
}

// ruleOnDisk writes a global rule file with content and mode, and returns the
// root it is under and its path.
func ruleOnDisk(t *testing.T, content string, mode os.FileMode) (root, path string) {
	t.Helper()
	root = t.TempDir()
	path = filepath.Join(root, contract.RulesDir, "own.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return root, path
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func permOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// Turning a rule off or on changes the value of enabled and no other byte of
// what the person wrote.
func TestDirSetEnabledKeepsTheFileAsWritten(t *testing.T) {
	const written = "# why this rule is here\n\npriority: high\n  enabled : TRUE # keep, enabled: TRUE\npaths:\n  # sources\n  - \"**/*.go\"\n"
	for name, tc := range map[string]struct{ before, after string }{
		"every part at once": {
			utf8BOM + strings.ReplaceAll("\n---\n"+written+"---\n\n\nBody  \n\n", "\n", "\r\n"),
			utf8BOM + strings.ReplaceAll("\n---\n"+strings.Replace(written, "TRUE", "false", 1)+"---\n\n\nBody  \n\n", "\n", "\r\n"),
		},
		"no space and no last newline": {"---\nenabled:true\n---\nBody", "---\nenabled:false\n---\nBody"},
		"no enabled key":               {"---\n# note\nrequired: false\n---\nBody\n", "---\n# note\nrequired: false\nenabled: false\n---\nBody\n"},
		"no enabled key, CRLF":         {"---\r\npaths:\r\n  - a.go\r\n---\r\nBody", "---\r\npaths:\r\n  - a.go\r\nenabled: false\r\n---\r\nBody"},
		"empty frontmatter":            {"---\n---\nBody\n", "---\nenabled: false\n---\nBody\n"},
		"enabled in the body alone":    {"---\nrequired: true\n---\nenabled: true\n", "---\nrequired: true\nenabled: false\n---\nenabled: true\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root, path := ruleOnDisk(t, tc.before, 0o644)
			off, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", AnyRevision, false)
			if err != nil {
				t.Fatalf("SetEnabled(false): %v", err)
			}
			if got := contentOf(t, path); got != tc.after {
				t.Fatalf("the file is\n%q\nwant\n%q", got, tc.after)
			}
			if off.Enabled || off.Revision != rawRevision([]byte(tc.after)) || off.Slug != "own" || off.Path != path {
				t.Errorf("rule = %+v, want the one on disk, off", off)
			}
			if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", ExactRevision(off.Revision), true); err != nil {
				t.Fatalf("SetEnabled(true): %v", err)
			}
			if got, want := contentOf(t, path), strings.Replace(tc.after, "false # keep", "true # keep", 1); strings.Contains(tc.after, "# keep") && got != want {
				t.Errorf("turned on again the file is\n%q\nwant\n%q", got, want)
			}
		})
	}
}

// A rule with no frontmatter gets the least that turns it off, before all of
// what it holds. The rule reads the same off and on again, which the recovery
// of an approved proposal compares.
func TestDirSetEnabledOfBareMarkdownKeepsItsBody(t *testing.T) {
	for name, tc := range map[string]struct{ before, mark, end string }{
		"plain":               {"Never use emoji.\n\nNot one.\n", "", "\n"},
		"CRLF and a mark":     {"Never use emoji.\r\nNot one.\r\n", utf8BOM, "\r\n"},
		"leading newlines":    {"\n\nNever use emoji.\n", "", "\n"},
		"no newline":          {"Never use emoji.", "", "\n"},
		"a rule in the text":  {"Title\n---\nenabled: false\n", "", "\n"},
		"a blank first line":  {"  \n\n    indented\n", "", "\n"},
		"nothing in the file": {"", "", "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root, path := ruleOnDisk(t, tc.mark+tc.before, 0o644)
			first, err := rulesOf(t, LayerGlobal, root).Get("own")
			if err != nil {
				t.Fatal(err)
			}
			off, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", ExactRevision(first.Revision), false)
			if err != nil || off.Enabled || off.Body != first.Body {
				t.Fatalf("SetEnabled(false) = %+v, %v, want it off with the body %q", off, err, first.Body)
			}
			head := strings.ReplaceAll("---\nenabled: false\n---\n\n", "\n", tc.end)
			if got, want := contentOf(t, path), tc.mark+head+tc.before; got != want {
				t.Errorf("the file is\n%q\nwant\n%q", got, want)
			}
			on, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", ExactRevision(off.Revision), true)
			if err != nil || !on.Enabled || on.Body != first.Body || on.Hash != first.Hash {
				t.Errorf("SetEnabled(true) = %+v, %v, want the rule as it was, %+v", on, err, first)
			}
			if got := contentOf(t, path); !strings.HasSuffix(got, tc.before) {
				t.Errorf("the file is %q, which does not end with what it held, %q", got, tc.before)
			}
		})
	}
}

// A rule file keeps its permissions whenever it is written, and a new one is
// readable by all.
func TestDirKeepsTheModeOfARuleFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file has no such permissions on Windows")
	}
	root, path := ruleOnDisk(t, "Private.\n", 0o600)
	if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", AnyRevision, false); err != nil {
		t.Fatal(err)
	}
	if got := permOf(t, path); got != 0o600 {
		t.Errorf("after SetEnabled the mode is %o, want 600", got)
	}
	save := func(slug string) string {
		t.Helper()
		saved, err := rulesOf(t, LayerGlobal, root).Save(slug, AnyRevision, Rule{Required: true, Enabled: true, Body: "Text."})
		if err != nil {
			t.Fatal(err)
		}
		return saved.Path
	}
	if got := permOf(t, save("own")); got != 0o600 {
		t.Errorf("after Save the mode is %o, want 600", got)
	}
	if got := permOf(t, save("fresh")); got != 0o644 {
		t.Errorf("the mode of a new rule is %o, want 644", got)
	}
}

// A rule that is in the state asked for is not written, and a stale revision is
// refused all the same.
func TestDirSetEnabledToTheSameStateWritesNothing(t *testing.T) {
	const written = "---\nenabled: False # off for now\n---\nText.\n"
	root, path := ruleOnDisk(t, written, 0o644)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	rev, stale := rawRevision([]byte(written)), "deadbeef"
	same, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", ExactRevision(rev), false)
	if err != nil || same.Enabled || same.Revision != rev || same.Key != contract.RuleKey(string(LayerGlobal), root, "own") {
		t.Fatalf("SetEnabled to the same state = %+v, %v, want the rule as it is", same, err)
	}
	if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", ExactRevision(stale), false); !errors.Is(err, ErrConflict) {
		t.Errorf("a stale revision err = %v, want ErrConflict", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !after.ModTime().Equal(old) || contentOf(t, path) != written {
		t.Errorf("the file was written: %v, then %v", before.ModTime(), after.ModTime())
	}
}

// A peer Daemon that holds .rules.lock keeps a Save waiting until it lets go.
func TestDirSaveWaitsForThePeerThatHoldsTheLock(t *testing.T) {
	root, path := ruleOnDisk(t, "Old.\n", 0o644)
	release, err := filelock.Acquire(filepath.Join(filepath.Dir(path), ".rules.lock"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	dir := rulesOf(t, LayerGlobal, root)
	done := make(chan error, 1)
	go func() {
		_, err := dir.Save("own", AnyRevision, Rule{Required: true, Priority: PriorityNormal, Enabled: true, Body: "New."})
		done <- err
	}()
	select {
	case err := <-done:
		release()
		t.Fatalf("Save returned %v while a peer held the lock", err)
	case <-time.After(100 * time.Millisecond):
	}
	if got := contentOf(t, path); got != "Old.\n" {
		t.Errorf("the rule became %q while a peer held the lock", got)
	}
	release()
	if err := <-done; err != nil || !strings.Contains(contentOf(t, path), "New.") {
		t.Errorf("Save after the release: %v, the rule is %q", err, contentOf(t, path))
	}
}
