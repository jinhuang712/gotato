package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A page with a removed name, a field a type does not have, an import its
// code does not use and no word on how it is run gets one problem for each.
func TestAProbePageGetsOneProblemForEachMistake(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	wiki := t.TempDir()
	page := strings.Join([]string{
		"# Probe", "",
		"```go", "import (", "\t\"fmt\"", "", "\t\"github.com/jinhuang712/gotato/host\"", ")", "```", "",
		"```go", "err := runner.WaitForIdle(ctx)", "cfg := host.Config{Bogus: 1}", "host.WaitForIdle(ctx)", "```", "",
	}, "\n")
	if err := os.WriteFile(filepath.Join(wiki, "probe.md"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	problems := run(root, wiki, &out)
	for _, want := range []string{
		`probe.md: names no test that runs its blocks`,
		`probe.md:5: "fmt" imported and not used`,
		`probe.md:13: unknown field Bogus in struct literal of type host.Config`,
		`probe.md:14: undefined: host.WaitForIdle`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the output has no %q:\n%s", want, out.String())
		}
	}
	if problems != 4 {
		t.Errorf("problems = %d, want 4:\n%s", problems, out.String())
	}
}

// A build that stops before it compiles, as on a module that asks for a newer
// Go than the one running, is an error and not a check with no problems.
func TestABuildThatStopsBeforeCompilingIsAnError(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module probe\n\ngo 1.999\n"), filePerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "probe.go"), []byte("package probe\n"), filePerm); err != nil {
		t.Fatal(err)
	}
	if problems, err := compile(work, nil); err == nil {
		t.Errorf("compile returned no error, and problems %q", problems)
	}
}
