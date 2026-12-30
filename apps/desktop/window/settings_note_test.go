package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// runningIn adds a conversation of the ID id to a, in the folder dir and on
// model, whose Run goes.
func runningIn(a *App, id, dir, model string) *conversation {
	cv := newConversation(id, func() {})
	head := core.NewHeader(models.SessionID(id), models.RunID("run-"+id), 1)
	head.Number = 1
	cv.live.Peek().Apply(core.RunStarted{Header: head})
	a.convs.byID[id] = cv
	a.convs.sessions.hear(append(a.convs.sessions.Peek(), contract.SessionInfo{ID: id, Workspace: dir, Model: model}))
	return cv
}

// noted reports whether a conversation ends with the note of changed settings.
func noted(cv *conversation) bool {
	run := cv.live.Peek().Run()
	rows := cv.withSettingsNote(streamRows(cv.live.Peek().Items(), run, nil), run)
	return len(rows) > 0 && rows[len(rows)-1].item == settingsNote
}

// A change of the settings shows in the conversations whose task runs with
// them, and in no other, until the task ends.
func TestAChangeOfSettingsIsNotedWhereItCounts(t *testing.T) {
	a := New(Config{Home: "/home/sam"})
	t.Cleanup(a.Close)
	a.convs.sessions.hear(nil)
	bound := []contract.WorkspaceFolder{{Path: "~/shop", Dir: "/home/sam/shop"}, {Path: "/links/shop", Dir: "/work/shop"}}
	a.spaces.list.hear(contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{{ID: "w", Dir: "/spaces/w", Folders: bound}}})
	for name, c := range map[string]struct {
		dir   string
		holds bool
	}{
		"folder": {"/work/shop", true}, "inner": {"/work/shop/api", false}, "space": {"/spaces/w", true},
		"beside": {"/work/shopping", false}, "over": {"/work", false}, "none": {"", false},
	} {
		if got := a.spaces.givenRulesOf(runningIn(a, name, c.dir, "m"), "/work/shop"); got != c.holds {
			t.Errorf("a conversation in %q works in the folder: %v", c.dir, got)
		}
	}
	for folder, holds := range map[string]bool{"/home/sam/shop": true, "/spaces/w": true, "/home/sam": false, "/home/sam/shop/api": false, "/work": false, "/spaces": false} {
		if got := a.spaces.givenRulesOf(a.convs.byID["space"], folder); got != holds {
			t.Errorf("a conversation in the Workspace works in %q: %v", folder, got)
		}
	}

	shop := func(cv *conversation) bool { return a.spaces.givenRulesOf(cv, "/work/shop") }
	atRest := newConversation("rest", func() {})
	a.convs.byID["rest"] = atRest
	a.convs.settingsChanged(shop)
	for name, cv := range a.convs.byID {
		if want := name == "folder" || name == "space"; noted(cv) != want {
			t.Errorf("a rule of the folder is noted in %q: %v", name, noted(cv))
		}
	}

	folder := a.convs.byID["folder"]
	end := core.NewHeader("folder", "run-folder", 1)
	end.Number = 2
	folder.live.Peek().Apply(core.RunEnded{Header: end, Status: core.RunStatusCompleted})
	if noted(folder) {
		t.Error("the note stays after the task")
	}
	next := core.NewHeader("folder", "run-next", 1)
	next.Number = 3
	folder.live.Peek().Apply(core.RunStarted{Header: next})
	if noted(folder) {
		t.Error("the note stands in the next task, which has the new settings")
	}

	a.convs.settingsChanged(everyConversation)
	for name, cv := range a.convs.byID {
		if want := name != "rest"; noted(cv) != want {
			t.Errorf("a change that concerns every task is noted in %q: %v", name, noted(cv))
		}
	}
}

// Each page of Settings that changes what a task runs with leaves the note.
func TestThePagesThatLeaveTheNote(t *testing.T) {
	t.Run("a rule", func(t *testing.T) {
		r := rulesRig(t, keptSample())
		all, alpha, inner := runningIn(r.app, "all", "/elsewhere", "m"), runningIn(r.app, "alpha", workAlpha, "m"), runningIn(r.app, "inner", workAlpha+"/api", "m")
		r.turn("Write SQL in lower case.")
		r.until("the rule's folder is told", func() bool { return noted(alpha) })
		if noted(all) || noted(inner) {
			t.Error("a rule of one folder is noted in another, or in one under it")
		}
		r.turn("Ask before every git push.")
		r.until("every task is told", func() bool { return noted(all) && noted(inner) })
	})
	t.Run("an MCP server", func(t *testing.T) {
		r := mcpRig(t, mcpSample())
		cv := runningIn(r.app, "s9", "", "m")
		if err := r.tt.Click("Turn off"); err != nil {
			t.Fatal(err)
		}
		r.until("the task is told", func() bool { return noted(cv) })
	})
	t.Run("a size to compact at", func(t *testing.T) {
		r := newRig(t)
		same, other := runningIn(r.app, "s8", "", "anthropic/claude-haiku-5-5"), runningIn(r.app, "s9", "", "other/model")
		r.app.sizes.set("anthropic/claude-haiku-5-5", 300_000, func(error) {})
		r.until("the task on the model is told", func() bool { return noted(same) })
		if noted(other) {
			t.Error("the size of one model is noted for another")
		}
	})
	t.Run("a refused change", func(t *testing.T) {
		r := mcpRig(t, mcpSample())
		cv := runningIn(r.app, "s9", "", "m")
		r.daemon.mcp.mu.Lock()
		r.daemon.mcp.refuse = "the file does not parse"
		r.daemon.mcp.mu.Unlock()
		if err := r.tt.Click("Turn off"); err != nil {
			t.Fatal(err)
		}
		r.until("the refusal shows", func() bool { return r.shows("the file does not parse") })
		if noted(cv) {
			t.Error("a refused change is noted")
		}
	})
}

// The note is one of the conversation's own notices, at its end.
func TestSnapshotSettingsNote(t *testing.T) {
	a, cv := sampleConversation(t, func(e core.Event) bool {
		s, ok := e.(core.ToolStarted)
		return ok && string(s.CallID) == "c2"
	})
	a.convs.settingsChanged(everyConversation)
	if cv.live.Peek().Run() == (timeline.Run{}) || !noted(cv) {
		t.Fatal("the sample's task is not told")
	}
	snap(t, "settings-note", snapWidth, snapHeight, a.View)
}
