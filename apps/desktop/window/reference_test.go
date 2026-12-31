package window

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// referenceFolder is a folder with the files given, each with its path as its
// text and an image where the ending says so.
func referenceFolder(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		data := []byte(name)
		if contract.IsImage(name) {
			data = pngOf(t, 80, 40, teal)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Nothing a message names runs a program or reaches another machine, and a path
// is not looked for in a folder that is not known.
func TestReferencesStayOnThisMachine(t *testing.T) {
	dir := referenceFolder(t, "a.go")
	for _, text := range []string{
		"[x](javascript:alert(1))", "[x](vscode://file/a.go)", "[x](mailto:a@b.co)", "[x](file://host/a.go)", "[x](//host/a.go)", "[x](data:text/html,hi)",
		"[x](x-apple.systempreferences:a)", "/net/host/a.go", "[x](/net/host/a.go)", "[x](/a/../net/host/a.go)", "[x](file:///net/host/a.go)", "//host/a.go", "[x](#part)",
	} {
		if got := referred(known{folder: dir}, dir, text); got != nil {
			t.Errorf("%q refers to %q", text, got)
		}
	}
	up := strings.Repeat("../", strings.Count(dir, "/"))
	if got := referred(known{folder: dir}, dir, "[x]("+up+"net/host/a.go)"); got != nil {
		t.Errorf("a path out of the folder refers to %q", got)
	}
	for _, text := range []string{"a.go", "`a.go`", "[x](a.go)", "![x](a.png)"} {
		if got := referred(known{}, dir, text); got != nil {
			t.Errorf("with no folder %q refers to %q", text, got)
		}
	}
	if got := referred(known{}, dir, filepath.Join(dir, "a.go")); len(got) != 1 {
		t.Errorf("a whole path refers to %q", got)
	}
}

// A home folder is written as "~".
func TestAReferenceInTheHomeFolder(t *testing.T) {
	dir := referenceFolder(t, "notes/a.md")
	t.Setenv("HOME", dir)
	if got := referred(known{}, dir, "in ~/notes/a.md:4"); !slices.Equal(got, []string{"a.md" + chipGlue + gridLine + "4 > notes/a.md, line 4"}) {
		t.Errorf("it refers to %q", got)
	}
}

func TestMissingRelativeLinkKeepsItsTarget(t *testing.T) {
	dir := referenceFolder(t, "other/plan.md")
	k := known{folder: dir, paths: []string{filepath.Join(dir, "other/plan.md")}}
	ref, ok := k.linked("plan.md")
	if !ok || ref.file.Path != filepath.Join(dir, "plan.md") {
		t.Fatalf("opened %q instead of the missing file", ref.file.Path)
	}
}
