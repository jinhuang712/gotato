package mcppool

import (
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A read that finds another configuration is reported once, whichever read found
// it. The first read is no change, and neither is one that finds the same.
func TestAChangeOfTheFileIsReportedOnce(t *testing.T) {
	dir := t.TempDir()
	p := newPool(t, dir)
	servers := func(server map[string]any) func() {
		return func() { writeServers(t, dir, map[string]any{"fix": server}) }
	}
	one := servers(map[string]any{"command": "one"})
	for _, step := range []struct {
		what string
		edit func()
		want bool
	}{
		{"the first read", one, false},
		{"the same servers written again", one, false},
		{"another definition", servers(map[string]any{"command": "two"}), true},
		{"a tool turned off", servers(map[string]any{"command": "two", "disabledTools": []string{"echo"}}), true},
		{"a file that does not parse", func() { writeText(t, dir, "{") }, true},
		{"the same broken file", func() {}, false},
		{"no servers", func() { writeServers(t, dir, map[string]any{}) }, true},
		{"a server added over a route", func() {
			if _, err := p.Put(contract.MCPServer{Name: "fix", Command: "one"}); err != nil {
				t.Errorf("Put: %v", err)
			}
		}, true},
	} {
		step.edit()
		p.List()
		_, release := p.Pin()
		release()
		if got := p.TakeChanged(); got != step.want {
			t.Errorf("%s: reported as a change = %v, want %v", step.what, got, step.want)
		}
		if p.TakeChanged() {
			t.Errorf("%s: reported twice", step.what)
		}
	}
}

// A Store that cannot be read is a change of what the list shows, and so is its
// return; in between nothing is reported.
func TestAnOutageOfTheStoreIsReportedOnce(t *testing.T) {
	st := &memoryMCPStore{servers: map[string]contract.MCPServer{"fix": {Name: "fix", Command: "x"}}}
	p := New(Config{Store: st})
	t.Cleanup(func() { _ = p.Close() })
	for i, step := range []struct {
		err  error
		want bool
	}{{nil, false}, {errors.New("refused"), true}, {errors.New("refused"), false}, {nil, true}, {nil, false}} {
		st.mu.Lock()
		st.loadErr = step.err
		st.mu.Unlock()
		p.List()
		if got := p.TakeChanged(); got != step.want {
			t.Errorf("read %d: reported as a change = %v, want %v", i+1, got, step.want)
		}
	}
}

// A closed Pool reports no edit: neither one it found before it closed, nor one
// that a check finds afterwards.
func TestAClosedPoolReportsNoChange(t *testing.T) {
	dir := t.TempDir()
	p := newPool(t, dir)
	edit := func(command string) {
		writeServers(t, dir, map[string]any{"fix": map[string]any{"command": command}})
		p.List()
	}
	edit("one")
	edit("two")
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if p.TakeChanged() {
		t.Error("an edit found before the Pool closed is reported after it")
	}
	writeServers(t, dir, map[string]any{"fix": map[string]any{"command": "three"}})
	if _, err := p.Check(t.Context(), "fix"); err != nil {
		t.Fatal(err)
	}
	if p.TakeChanged() {
		t.Error("an edit found after the Pool closed is reported")
	}
}
