package sandbox

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// One Sandbox serves two Sessions, each in its own workspace.
func TestTwoSessionsTwoWorkspaces(t *testing.T) {
	t.Parallel()
	spaces := map[models.SessionID]string{"a": t.TempDir(), "b": t.TempDir()}
	s, err := New(Config{
		Workspace: func(id models.SessionID) (string, error) {
			if ws, ok := spaces[id]; ok {
				return ws, nil
			}
			return "", fmt.Errorf("no workspace for %s", id)
		},
		ScratchDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for id := range spaces {
		r, err := callWith(t, s, toolCall{session: id, id: contract.ToolWrite, args: contract.WriteArgs{Path: "who.txt", Content: string(id)}})
		if err != nil || r.Status != models.ToolResultStatusOK {
			t.Fatalf("write as %s: %v %v", id, r, err)
		}
	}
	for id, ws := range spaces {
		if got := readFile(t, filepath.Join(ws, "who.txt")); got != string(id) {
			t.Fatalf("%s wrote %q", id, got)
		}
		r, err := callWith(t, s, toolCall{session: id, id: contract.ToolBash, args: contract.BashArgs{Command: "cat who.txt"}})
		if err != nil || textOf(r) != string(id) {
			t.Fatalf("bash as %s: %q %v", id, textOf(r), err)
		}
	}
	r, err := callWith(t, s, toolCall{session: "c", id: contract.ToolRead, args: contract.ReadArgs{Path: "who.txt"}})
	if err != nil || r.Status != models.ToolResultStatusFailed {
		t.Fatalf("unknown session: %v %v", r, err)
	}
}

// The tools come in order, with their effects and schemas from the contract.
func TestToolSpecs(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	want := []struct {
		id         string
		effect     models.ToolEffect
		sequential bool
		field      string
	}{
		{contract.ToolRead, models.ToolEffectRead, false, `"offset"`},
		{contract.ToolWrite, models.ToolEffectWriteLocal, true, `"content"`},
		{contract.ToolEdit, models.ToolEffectWriteLocal, true, `"old_text"`},
		{contract.ToolBash, models.ToolEffectDestructive, true, `"background"`},
	}
	tools := s.Tools()
	if len(tools) != len(want) {
		t.Fatalf("%d tools", len(tools))
	}
	for i, w := range want {
		spec := tools[i].Spec()
		if spec.ID != w.id || spec.Effect != w.effect || spec.Sequential != w.sequential || spec.Description == "" {
			t.Errorf("tool %d = %+v", i, spec)
		}
		if !strings.Contains(string(spec.InputSchema), w.field) {
			t.Errorf("%s schema lacks %s: %s", w.id, w.field, spec.InputSchema)
		}
	}
}

// New refuses a Config without a workspace or a scratch directory.
func TestNewRefusesIncompleteConfig(t *testing.T) {
	t.Parallel()
	if _, err := New(Config{ScratchDir: t.TempDir()}); err == nil {
		t.Error("New without Workspace succeeded")
	}
	if _, err := New(Config{Workspace: func(models.SessionID) (string, error) { return "", nil }}); err == nil {
		t.Error("New without ScratchDir succeeded")
	}
}
