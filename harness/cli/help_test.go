package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCommandDiscovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, bundled := range []bool{false, true} {
		cmd := Command{}
		count := 50
		if bundled {
			cmd.Preferences = func(string, []string) (any, error) { t.Fatal("read preferences"); return nil, nil }
			cmd.OpenDesktop = func(string) error { t.Fatal("opened Desktop"); return nil }
			count += 5
		}
		exec := func(args ...string) string {
			t.Helper()
			var out, errs bytes.Buffer
			if code := cmd.Execute(args, failingReader{}, &out, &errs); code != 0 || errs.Len() > 0 {
				t.Fatalf("%q: %d %s", args, code, errs.String())
			}
			return out.String()
		}
		var root struct {
			Version  int `json:"help_version"`
			Build    string
			Commands []operation
			Options  []struct{ Name string }
		}
		raw := exec("--help", "--json")
		if err := json.Unmarshal([]byte(raw), &root); err != nil || root.Version != 1 || len(root.Commands) != count || (root.Build == "bundled") != bundled {
			t.Fatalf("catalog: %v %d %s %d", err, root.Version, root.Build, len(root.Commands))
		}
		var optionNames []string
		for _, opt := range root.Options {
			optionNames = append(optionNames, opt.Name)
		}
		if !slices.Contains(optionNames, "--resume") || slices.Contains(optionNames, "--session") || slices.Contains(optionNames, "--desktop") != bundled {
			t.Fatalf("flags: %q", optionNames)
		}
		for _, op := range root.Commands {
			args := strings.Fields(op.Path)
			text := exec(append(args, "--help", "--json")...)
			var doc struct {
				Topic string
				IO    struct {
					Stdout struct {
						Default   string
						Selectors []any
					}
					Effect any
				}
				Examples []string
			}
			err := json.Unmarshal([]byte(text), &doc)
			unsaid := doc.IO.Effect == nil || doc.IO.Stdout.Selectors == nil || doc.IO.Stdout.Default == ""
			unshown := len(doc.Examples) == 0 || !strings.HasPrefix(doc.Examples[0], "gotato "+op.Path)
			if err != nil || op.Path == "run" || doc.Topic != op.Path || unsaid || unshown {
				t.Fatalf("%s: %v %s", op.Path, err, text)
			}
		}
	}
	if entries, _ := os.ReadDir(home); len(entries) > 0 {
		t.Fatalf("help touched HOME: %v", entries)
	}
}
