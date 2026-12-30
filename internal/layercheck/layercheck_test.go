package layercheck

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// usesHigh is a line that makes low.go use a declaration of high.go.
const usesHigh = "\nvar _ = High{}\n"

// twoFiles writes a package of two files into a new directory: low.go declares
// Low, with more as the rest of its text, and high.go declares High and uses
// Low.
func twoFiles(t *testing.T, more string) string {
	t.Helper()
	dir := t.TempDir()
	low := "package p\n\ntype Low struct{}\n" + more
	for name, text := range map[string]string{"low.go": low, "high.go": "package p\n\ntype High struct{ L Low }\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A file that uses a declaration of a higher layer is a problem, and a file
// that uses a lower one is not.
func TestAUseOfAHigherLayerIsAProblem(t *testing.T) {
	layers := map[string]int{"low.go": 1, "high.go": 2}
	got, err := Problems(Check{Dir: twoFiles(t, ""), Package: "p", Layers: layers})
	if err != nil || len(got) != 0 {
		t.Fatalf("problems = %v, err = %v; want none", got, err)
	}
	got, err = Problems(Check{Dir: twoFiles(t, usesHigh), Package: "p", Layers: layers})
	want := []string{"low.go -> high.go points up (a file may use only its own layer or a lower one); move the declaration down or its user up"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("problems = %v, err = %v; want %v", got, err, want)
	}
}

// The lists are held to the files: a file with no layer, a listed file that
// does not exist, a known upward use that is gone, and the package's own word
// for a layer in the messages. A file with no layer stands below every layer,
// so what it uses points up until it is listed.
func TestTheListsAreHeldToTheFiles(t *testing.T) {
	got, err := Problems(Check{
		Dir:       twoFiles(t, ""),
		Package:   "p",
		Layers:    map[string]int{"low.go": 1, "gone.go": 1},
		BackEdges: map[string]string{"low.go -> high.go": "was needed once"},
		Unit:      "group",
	})
	want := []string{
		"high.go has no group; add it to fileLayer",
		"fileLayer lists gone.go, which does not exist; remove it",
		"high.go -> low.go points up (a file may use only its own group or a lower one); move the declaration down or its user up",
		`knownBackEdges lists "low.go -> high.go", which no longer exists; remove it`,
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("problems = %v, err = %v; want %v", got, err, want)
	}
}

// A known upward use is no problem while it exists.
func TestAKnownUpwardUseIsNoProblem(t *testing.T) {
	got, err := Problems(Check{
		Dir:       twoFiles(t, usesHigh),
		Package:   "p",
		Layers:    map[string]int{"low.go": 1, "high.go": 2},
		BackEdges: map[string]string{"low.go -> high.go": "a reason"},
	})
	if err != nil || len(got) != 0 {
		t.Fatalf("problems = %v, err = %v; want none", got, err)
	}
}

// A declaration that each system has its own file for is no second one, and the
// files of the other systems need a layer too.
func TestAFileOfAnotherSystemIsListedAndNotChecked(t *testing.T) {
	dir := twoFiles(t, "")
	for name, text := range map[string]string{
		"here.go":  "//go:build !plan9\n\npackage p\n\nfunc each() {}\n",
		"there.go": "//go:build plan9\n\npackage p\n\nfunc each() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	layers := map[string]int{"low.go": 1, "high.go": 2, "here.go": 1}
	got, err := Problems(Check{Dir: dir, Package: "p", Layers: layers})
	want := []string{"there.go has no layer; add it to fileLayer"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("problems = %v, err = %v; want %v", got, err, want)
	}
}
