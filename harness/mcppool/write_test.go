package mcppool

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// writtenFile is the file as a test reads it back: each entry's keys as
// written.
type writtenFile struct {
	Servers map[string]map[string]json.RawMessage `json:"mcpServers"`
	Other   json.RawMessage                       `json:"other"`
}

// readWritten reads the file at path back.
func readWritten(t *testing.T, path string) writtenFile {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc writtenFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The writers keep every other entry and key as they were.
func TestWritesKeepTheRestOfTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, contract.MCPFile)
	writeRaw(t, dir, map[string]any{"mcpServers": map[string]any{"keep": map[string]any{"command": "x", "cwd": "/"}}, "other": map[string]any{"a": 1}})
	p := newPool(t, dir)
	added, err := p.Put(contract.MCPServer{Name: "new", URL: "http://127.0.0.1:1/mcp", Headers: map[string]string{"A": "b"}})
	if err != nil || added.Kind != contract.MCPKindHTTP || added.State != contract.MCPStateIdle {
		t.Fatalf("Put = %+v, %v", added, err)
	}
	doc := readWritten(t, path)
	if keep := doc.Servers["keep"]; string(keep["cwd"]) != `"/"` || string(keep["command"]) != `"x"` {
		t.Errorf("keep = %s", keep)
	}
	var other map[string]int
	var headers map[string]string
	if errors.Join(json.Unmarshal(doc.Other, &other), json.Unmarshal(doc.Servers["new"]["headers"], &headers)) != nil || other["a"] != 1 || headers["A"] != "b" {
		t.Errorf("file = %+v", doc)
	}
	if stat, err := os.Stat(path); err != nil || stat.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode = %v, %v; want 0600", stat.Mode().Perm(), err)
	}

	off := true
	if changed, err := p.Change("new", contract.ChangeMCPServer{Disabled: &off}); err != nil || changed.State != contract.MCPStateOff {
		t.Errorf("Change(off) = %+v, %v", changed, err)
	}
	if got := string(readWritten(t, path).Servers["new"]["disabled"]); got != "true" {
		t.Errorf("disabled = %q, want true", got)
	}
	off = false
	if _, err := p.Change("new", contract.ChangeMCPServer{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	if _, ok := readWritten(t, path).Servers["new"]["disabled"]; ok {
		t.Error("turning the server on left the key disabled")
	}
	if err := p.Remove("new"); err != nil {
		t.Fatal(err)
	}
	if _, ok := readWritten(t, path).Servers["new"]; ok {
		t.Error("the removed entry is still in the file")
	}
	if err := p.Remove("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Remove(nope) = %v, want ErrNotFound", err)
	}
	if _, err := p.Change("nope", contract.ChangeMCPServer{Disabled: &off}); !errors.Is(err, ErrNotFound) {
		t.Errorf("Change(nope) = %v, want ErrNotFound", err)
	}
	for name, s := range map[string]contract.MCPServer{
		"both":     {Name: "x", Command: "c", URL: "http://h"},
		"neither":  {Name: "x"},
		"bad name": {Name: "a.b", Command: "c"},
		"blank":    {Name: "", Command: "c"},
	} {
		if _, err := p.Put(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("Put %s = %v, want ErrInvalid", name, err)
		}
	}

	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Put(contract.MCPServer{Name: "y", Command: "c"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Put over a file that does not parse = %v, want ErrInvalid", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{oops" {
		t.Errorf("the file that does not parse was written over: %q", raw)
	}
}

// A Pool with no directory names no server and refuses every change.
func TestNoDirectory(t *testing.T) {
	p := newPool(t, "")
	if sets, _ := p.Current(); len(sets) != 0 {
		t.Errorf("%d ToolSets", len(sets))
	}
	if _, err := p.Put(contract.MCPServer{Name: "x", Command: "c"}); !errors.Is(err, ErrNoDir) {
		t.Errorf("Put = %v, want ErrNoDir", err)
	}
}
