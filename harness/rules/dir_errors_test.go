package rules

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/promptfile"
	"github.com/jinhuang712/gotato/models"
)

// A problem begins with the path it is about, names it once, and leaves out the
// code, which is for a Client.
func TestAProblemNamesItsFileOnce(t *testing.T) {
	t.Parallel()
	root, path := ruleOnDisk(t, "---\nnope: 1\n---\nText.\n", 0o644)
	large := filepath.Join(filepath.Dir(path), "large.md")
	if err := os.WriteFile(large, make([]byte, promptfile.MaxBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	found, problems := rulesOf(t, LayerGlobal, root).Scan()
	if len(found) != 0 || len(problems) != 2 {
		t.Fatalf("Scan = %+v, %q", found, problems)
	}
	for _, problem := range problems {
		file, _, _ := strings.Cut(problem, ": ")
		if file != path && file != large || strings.Count(problem, file) != 1 || strings.Contains(problem, string(models.CodeInvalidArgument)) {
			t.Errorf("problem %q", problem)
		}
	}

	linked := t.TempDir()
	settings := filepath.Join(linked, contract.FolderSettingsDir)
	if err := os.Symlink(root, settings); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, problems := rulesOf(t, LayerWorkspace, linked).Files(); len(problems) != 1 || problems[0] != settings+": rules: invalid: must not be a symlink" {
		t.Errorf("a settings directory that is a link: %q", problems)
	}
}

// Every change tells of a rule that is not as the caller believes in the same
// words, with a code a Client can tell it by.
func TestAStaleRevisionIsToldInOneWay(t *testing.T) {
	t.Parallel()
	root, _ := ruleOnDisk(t, "Text.\n", 0o644)
	dir := rulesOf(t, LayerGlobal, root)
	for want, text := range map[Revision]string{
		NoRevision:             "rules: conflict: rule already exists",
		ExactRevision("stale"): "rules: conflict: rule changed concurrently",
	} {
		_, saved := dir.Save("own", want, Rule{Body: "New."})
		_, enabled := dir.SetEnabled("own", want, false)
		for _, err := range []error{saved, enabled, dir.Delete("own", want)} {
			if !errors.Is(err, ErrConflict) || err.Error() != string(models.CodeInvalidState)+": "+text {
				t.Errorf("err = %v, want the text %q", err, text)
			}
		}
	}
	if err := dir.Delete("gone", AnyRevision); !models.IsCode(err, models.CodeNotFound) {
		t.Errorf("Delete of a rule that is not there = %v", err)
	}
}

// A file that is too large to be a rule can be deleted, but not by one who
// believes to know what it holds.
func TestAFileTooLargeIsDeletedOnlyAsItIs(t *testing.T) {
	t.Parallel()
	root, path := ruleOnDisk(t, strings.Repeat("a", promptfile.MaxBytes+1), 0o644)
	dir := rulesOf(t, LayerGlobal, root)
	if err := dir.Delete("own", ExactRevision("known")); !errors.Is(err, ErrConflict) {
		t.Errorf("Delete with a revision = %v, want ErrConflict", err)
	}
	if err := dir.Delete("own", AnyRevision); err != nil {
		t.Errorf("Delete = %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
}

// Bare Markdown that is on already stays bare when it is turned on.
func TestTurningOnWhatIsOnKeepsBareMarkdown(t *testing.T) {
	t.Parallel()
	const written = "\n\nText.\r\n"
	root, path := ruleOnDisk(t, written, 0o644)
	if _, err := rulesOf(t, LayerGlobal, root).SetEnabled("own", AnyRevision, true); err != nil || contentOf(t, path) != written {
		t.Errorf("the file became %q, %v", contentOf(t, path), err)
	}
}
