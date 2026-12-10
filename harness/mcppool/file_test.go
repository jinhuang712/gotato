package mcppool

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A file with problems names them, and the entries that are right still
// count.
func TestProblemsOfTheFile(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, map[string]any{
		"mcpServers": map[string]any{
			"good":     map[string]any{"url": "http://127.0.0.1:1/mcp"},
			"typed":    map[string]any{"type": "http", "url": "http://127.0.0.1:1/mcp"},
			"extra":    map[string]any{"command": "x", "cwd": "/"},
			"both":     map[string]any{"command": "x", "url": "http://127.0.0.1:1/mcp"},
			"neither":  map[string]any{"args": []string{"a"}},
			"bad.name": map[string]any{"command": "x"},
			"wrong":    map[string]any{"command": 1},
			"sse":      map[string]any{"type": "sse", "url": "http://127.0.0.1:1/sse"},
		},
		"other": 1,
	})
	p := newPool(t, dir)
	list := p.List()
	var names []string
	for _, s := range list.Servers {
		names = append(names, s.Name)
	}
	if want := []string{"extra", "good", "typed"}; !slices.Equal(names, want) {
		t.Errorf("servers = %v, want %v", names, want)
	}
	for _, word := range []string{`"other"`, `"cwd"`, "both", "neither", "bad.name", "wrong", "sse"} {
		if !slices.ContainsFunc(list.Problems, func(p string) bool { return strings.Contains(p, word) }) {
			t.Errorf("no problem names %s: %q", word, list.Problems)
		}
	}
	if len(list.Problems) != 7 {
		t.Errorf("%d problems, want 7: %q", len(list.Problems), list.Problems)
	}
	if list.Path != filepath.Join(dir, contract.MCPFile) {
		t.Errorf("path = %q", list.Path)
	}
	if sets, _ := p.Current(); len(sets) != 3 {
		t.Errorf("%d ToolSets, want 3", len(sets))
	}

	if err := os.WriteFile(filepath.Join(dir, contract.MCPFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if list := p.List(); len(list.Servers) != 0 || len(list.Problems) != 1 {
		t.Errorf("a file that does not parse = %+v, want no server and one problem", list)
	}
	if err := os.Remove(filepath.Join(dir, contract.MCPFile)); err != nil {
		t.Fatal(err)
	}
	if list := p.List(); len(list.Servers) != 0 || len(list.Problems) != 0 {
		t.Errorf("no file = %+v, want nothing", list)
	}
}
