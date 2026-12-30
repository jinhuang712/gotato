package window

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolCase is one tool call of a conversation a test builds: the call, and
// how it stands, "done", "failed" or "running".
type toolCase struct {
	toolID string
	args   map[string]string
	state  string
}

// toolsConversation opens a conversation in an App, in which one reply
// called each tool of cases in order, with each call at the state its case
// names. The Run goes on, as one whose calls run does.
func toolsConversation(t *testing.T, cases []toolCase) (*App, *conversation) {
	t.Helper()
	a := sampleApp()
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	var number uint64
	head := func() core.Header {
		number++
		h := core.NewHeader("s1", "run-1", 1)
		h.Number = number
		h.Time = fixedNow.Add(time.Duration(number) * time.Second)
		return h
	}
	var calls []models.ToolCall
	for i, c := range cases {
		calls = append(calls, call(t, "c"+string(rune('a'+i)), c.toolID, c.args))
	}
	events := []core.Event{
		core.RunStarted{Header: head()},
		core.MessageCommitted{Header: head(), Message: models.UserMessage("Go on."), Source: "prompt"},
		core.ReplyEnded{Header: head(), Message: models.Message{ID: "m1", Role: models.RoleAssistant, ToolCalls: calls}},
	}
	for i, c := range cases {
		id := calls[i].ID
		events = append(events, core.ToolStarted{Header: head(), MessageID: "m1", CallID: id, ToolID: c.toolID})
		if c.state == "running" {
			continue
		}
		status := models.ToolResultStatusOK
		if c.state == "failed" {
			status = models.ToolResultStatusFailed
		}
		events = append(events,
			core.ToolEnded{Header: head(), CallID: id, ToolID: c.toolID, Status: status, Executed: true, ElapsedMS: 400},
			core.ToolResultCommitted{Header: head(), CallID: id, Status: status})
	}
	for _, e := range events {
		state.Apply(e)
	}
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	now := fixedNow.Add(time.Duration(number+4) * time.Second)
	a.cfg.Now = func() time.Time { return now }
	return a, cv
}

// everyToolCase has one line of every tool, each done, then lines of bash and
// of a tool with no icon at each state.
func everyToolCase() []toolCase {
	path := map[string]string{"path": "apps/desktop/window/toolline.go"}
	return []toolCase{
		{contract.ToolBash, map[string]string{"command": "go test ./window/..."}, "done"},
		{contract.ToolRead, path, "done"},
		{contract.ToolWrite, map[string]string{"path": "apps/desktop/window/icons_tools.go"}, "done"},
		{contract.ToolEdit, path, "done"},
		{contract.ToolView, map[string]string{"path": "notes/tool-icons.png"}, "done"},
		{contract.ToolWebSearch, map[string]string{"query": "go svg stroke icons"}, "done"},
		{contract.ToolWebFetch, map[string]string{"url": "https://go.dev/doc/"}, "done"},
		{contract.SkillTool("review"), nil, "done"},
		{contract.ToolBash, map[string]string{"command": "sleep 60 && echo waited"}, "running"},
		{contract.ToolBash, map[string]string{"command": "false"}, "failed"},
		{"weather_lookup", nil, "done"},
		{"weather_lookup", nil, "running"},
		{"weather_lookup", nil, "failed"},
	}
}

// Every tool that has a verb has an icon and a motion, and no two tools share
// one: a read of a file and a read of a page are two actions.
func TestEveryToolHasItsOwnIcon(t *testing.T) {
	for id, kind := range toolKinds {
		if kind.mark == nil || kind.word == "" || kind.did == "" || kind.does == "" {
			t.Errorf("the tool %q is known by %+v, want an icon, its word and its two verbs", id, kind)
		}
		if kind.mark == iconToolOther {
			t.Errorf("the tool %q has the plug of a tool with no icon", id)
		}
		if kind.motion == nil || kind.motion == motionWorking {
			t.Errorf("the tool %q has no motion of its own", id)
		}
		for other, kindOther := range toolKinds {
			if other != id && (kindOther.mark == kind.mark || kindOther.motion == kind.motion) {
				t.Errorf("the tools %q and %q share an icon or a motion", id, other)
			}
		}
	}
}

// A line that ended is text alone, from the edge of Working on: a recap, or a word
// for the tool that stays as the call goes on, and the name of a tool the window
// does not know, never its ID. What the tool did stays its name to a screen reader.
func TestAToolLineIsTextAlone(t *testing.T) {
	recapped := map[string]string{"path": "notes.md", "tool_call_recap": "Update the notes"}
	cases := append(everyToolCase(), toolCase{contract.ToolEdit, recapped, "done"}, toolCase{"weather_lookup", map[string]string{"tool_call_recap": "Check Paris"}, "done"})
	a, _ := toolsConversation(t, cases)
	s := sceneOf(t, a, a.convs.byID["s1"], detailDefault)
	s.tt.SetReduceMotion(true)
	s.tt.Resize(liveWidth, 2*liveHeight)
	settle(s.tt)
	for _, want := range []string{"Run", "Read", "Write", "Edit", "View", "Search", "Read page", "Load skill", "Weather lookup",
		"go test ./window/...", "https://go.dev/doc/", "review", "failed", "Update the notes", "Check Paris"} {
		if !s.tt.HasExactText(want) {
			t.Errorf("the window does not show %q: %q", want, s.tt.Texts())
		}
	}
	if s.tt.HasText("weather_lookup") {
		t.Errorf("the window shows a tool's ID: %q", s.tt.Texts())
	}
	edge := boxOf(t, s.tt, wordWorking).X
	for _, first := range []string{"Ran", "Running", "Wrote", "Searched the web for", "Loaded skill", "Weather lookup", "Update the notes"} {
		if at := boxOf(t, s.tt, first); at.X != edge || s.ink(s.beside(first)) != 0 {
			t.Errorf("the line of %q starts at %v with ink %d beside it, want it alone at %v", first, at.X, s.ink(s.beside(first)), edge)
		}
	}
	for _, name := range []string{"Edited Update the notes notes.md", "Weather lookup Check Paris"} {
		if _, ok := s.tt.AccessByRole(ui.RoleButton, name); !ok {
			t.Errorf("no line is read as %q", name)
		}
	}
}

// The find field counts what a line draws at each detail level, and each match is
// marked once, in the part of the line that holds it.
func TestFindSeesWhatAToolLineDraws(t *testing.T) {
	_, cv := toolsConversation(t, []toolCase{
		{contract.ToolEdit, map[string]string{"path": "docs/readme.md", "tool_call_recap": "Update the read me"}, "done"},
		{contract.ToolRead, map[string]string{"path": "docs/readme.md", "tool_call_recap": "  "}, "done"},
		{contract.ToolBash, map[string]string{"command": "echo ran"}, "done"},
		{"weather_lookup", map[string]string{"tool_call_recap": "Check Paris"}, "done"},
	})
	rows := streamRows(cv.live.Peek().Items(), cv.live.Peek().Run())
	calls := map[string]*timeline.ToolCall{}
	for _, it := range cv.live.Peek().Items() {
		calls[it.ID] = it.Tool
	}
	for _, c := range []struct {
		query, detail string
		want          int
	}{
		{"read", detailDefault, 4}, // the recap and the target of the edit, the word and the target of the read
		{"read", detailBrief, 3},   // no target beside a recap
		{"read", detailVerbose, 3},
		{"run", detailDefault, 1},       // the word, and not "Ran", which is not drawn
		{"ran", detailDefault, 1},       // the target alone
		{"edit", detailDefault, 0},      // a recap leaves the word out
		{"weather", detailBrief, 1},     // the name of a tool the window does not know
		{"paris", detailBrief, 1},       // and its recap
		{"read docs", detailDefault, 0}, // two parts of a line, which no mark spans
	} {
		spot := findSpot{query: c.query}
		hits := newFindTexts().hits(rows, spot, c.detail)
		if len(hits) != c.want {
			t.Errorf("%s: %q found %d matches, want %d", c.detail, c.query, len(hits), c.want)
		}
		for at, h := range hits {
			text, now := toolTextOf(calls[h.item], toolRecap(calls[h.item]), c.detail), 0
			for _, part := range [][2]string{{"", text.word}, {text.beforeRecap(), text.recap}, {text.beforeTarget(), text.target}} {
				for _, run := range foundRuns(findSpotOf(hits, at, spot), h.item, part[0], part[1]) {
					if run.now {
						now++
					}
				}
			}
			if now != 1 {
				t.Errorf("%s: match %d of %q is marked %d times", c.detail, at, c.query, now)
			}
		}
	}
}

// The window draws one line of every tool, each state of bash and of a tool
// with no icon, in both appearances.
func TestSnapshotToolIcons(t *testing.T) {
	a, _ := toolsConversation(t, everyToolCase())
	snap(t, "tool-icons", snapWidth, snapHeight, a.View)
}
