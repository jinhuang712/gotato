package mcppool

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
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
	if sets := current(p); len(sets) != 0 {
		t.Errorf("%d ToolSets", len(sets))
	}
	if _, err := p.Put(contract.MCPServer{Name: "x", Command: "c"}); !errors.Is(err, ErrNoDir) {
		t.Errorf("Put = %v, want ErrNoDir", err)
	}
}

// A tool turned off is given to no Run from the next one on, without the
// server starting again; the list still names it, as off, with its size, and
// the file holds it under disabledTools. Turned on, it is given again and the
// key leaves the file.
func TestAToolToggleOnlyAffectsNewRuns(t *testing.T) {
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	writeServers(t, dir, map[string]any{"a": stdio("a", log)})
	p := newPool(t, dir)
	first, releaseFirst := p.Pin()
	defer releaseFirst()
	mustEcho(t, named(t, first, "a"), "one")

	changed, err := p.Change("a", contract.ChangeMCPServer{Tools: map[string]bool{"echo": false, "gone": false}})
	if err != nil || len(changed.Tools) != 1 || !changed.Tools[0].Disabled || changed.Tools[0].Tokens <= 0 || changed.Tokens != 0 {
		t.Fatalf("Change = %+v, %v; want echo listed as off with its size, and a server that takes nothing", changed, err)
	}
	var off []string
	if err := json.Unmarshal(readWritten(t, filepath.Join(dir, contract.MCPFile)).Servers["a"]["disabledTools"], &off); err != nil || !slices.Equal(off, []string{"echo", "gone"}) {
		t.Errorf("the file holds disabledTools %q (%v)", off, err)
	}
	offRun, releaseOff := p.Pin()
	defer releaseOff()
	mustEcho(t, named(t, first, "a"), "still on")
	tools, err := named(t, offRun, "a").Tools(t.Context())
	if err != nil || len(tools) != 0 {
		t.Errorf("the next Run was given %d tools (%v), want none", len(tools), err)
	}

	changed, err = p.Change("a", contract.ChangeMCPServer{Tools: map[string]bool{"echo": true, "gone": true}})
	if err != nil || len(changed.Tools) != 1 || changed.Tools[0].Disabled || changed.Tokens <= 0 {
		t.Fatalf("Change = %+v, %v; want echo on and the server's line counted", changed, err)
	}
	if _, kept := readWritten(t, filepath.Join(dir, contract.MCPFile)).Servers["a"]["disabledTools"]; kept {
		t.Errorf("the file keeps an empty disabledTools")
	}
	last, releaseLast := p.Pin()
	defer releaseLast()
	mustEcho(t, named(t, last, "a"), "two")
	if tools, err := named(t, offRun, "a").Tools(t.Context()); err != nil || len(tools) != 0 {
		t.Errorf("the Run that started with echo off now sees %d tools (%v)", len(tools), err)
	}
	if got := lines(t, log, "start"); got != 1 {
		t.Errorf("the server started %d times, want once", got)
	}
}

// Null top-level JSON or null server entries fail cleanly with ErrInvalid
// instead of panicking on nil map writes.
func TestNullJSONFilesFailWithErrInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, contract.MCPFile)
	if err := os.WriteFile(path, []byte("null\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := newPool(t, dir)
	if _, err := p.Put(contract.MCPServer{Name: "a", Command: "echo"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Put on null file = %v, want ErrInvalid", err)
	}

	if err := os.WriteFile(path, []byte(`{"mcpServers":{"a":null}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Change("a", contract.ChangeMCPServer{Tools: map[string]bool{"x": false}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Change on null server entry = %v, want ErrInvalid", err)
	}
}

// Two Daemons that change the file at once lose no server.
func TestTwoPoolsLoseNoServer(t *testing.T) {
	const each = 10
	dir := t.TempDir()
	var wg sync.WaitGroup
	for _, of := range []string{"a", "b"} {
		p := newPool(t, dir)
		wg.Go(func() {
			for i := range each {
				if _, err := p.Put(contract.MCPServer{Name: fmt.Sprint(of, i), URL: "http://127.0.0.1:1/mcp"}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if got := len(readWritten(t, filepath.Join(dir, contract.MCPFile)).Servers); got != 2*each {
		t.Errorf("the file holds %d of %d servers", got, 2*each)
	}
}

// A change leaves the text of every other server as the person wrote it, and
// the link by which they keep the file elsewhere.
func TestAChangeLeavesTheOtherServersAsWritten(t *testing.T) {
	dir, kept := t.TempDir(), filepath.Join(t.TempDir(), "mcp.json")
	const theirs = `    "z": {"url": "http://127.0.0.1:1/mcp?a=1&b=2", "note": 1.0},` + "\n" + `    "a": { "command": "x" }`
	if err := os.WriteFile(kept, []byte("{\n  \"mcpServers\": {\n"+theirs+"\n  }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, contract.MCPFile)
	if err := os.Symlink(kept, path); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	p := newPool(t, dir)
	if _, err := p.Put(contract.MCPServer{Name: "m", Command: "y"}); err != nil {
		t.Fatal(err)
	}
	off := true
	if _, err := p.Change("m", contract.ChangeMCPServer{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"mcpServers\": {\n" + theirs + ",\n    \"m\": {\n      \"command\": \"y\",\n      \"disabled\": true\n    }\n  }\n}\n"
	if raw, err := os.ReadFile(kept); err != nil || string(raw) != want {
		t.Errorf("the linked file holds:\n%s\n%v; want:\n%s", raw, err, want)
	}
	if to, err := os.Readlink(path); err != nil || to != kept {
		t.Errorf("mcp.json leads to %q, %v", to, err)
	}
}
