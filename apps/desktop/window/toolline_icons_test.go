package window

import (
	"image"
	"image/draw"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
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
		{contract.ToolLoadSkill, map[string]string{"name": "review"}, "done"},
		{contract.ToolBash, map[string]string{"command": "sleep 60 && echo waited"}, "running"},
		{contract.ToolBash, map[string]string{"command": "false"}, "failed"},
		{"weather_lookup", nil, "done"},
		{"weather_lookup", nil, "running"},
		{"weather_lookup", nil, "failed"},
	}
}

// Every tool that has a verb has an icon, and no two tools share one: a read
// of a file and a read of a page are two actions.
func TestEveryToolHasItsOwnIcon(t *testing.T) {
	for id := range toolVerbs {
		glyph, ok := toolIcons[id]
		if !ok || glyph == nil {
			t.Errorf("the tool %q has a verb and no icon", id)
			continue
		}
		if glyph == iconToolOther {
			t.Errorf("the tool %q has the plug of a tool with no icon", id)
		}
		for other, glyphOther := range toolIcons {
			if other != id && glyphOther == glyph {
				t.Errorf("the tools %q and %q share an icon", id, other)
			}
		}
	}
	for id := range toolIcons {
		if _, ok := toolVerbs[id]; !ok {
			t.Errorf("the tool %q has an icon and no verb for its text", id)
		}
	}
}

// A line of a tool with an icon draws the icon in place of the verb and
// keeps the verb as its label; one with no icon draws a plug and its name in
// words, and never its ID.
func TestAToolLineDrawsItsIconAndAnUnknownToolItsName(t *testing.T) {
	a, _ := toolsConversation(t, everyToolCase())
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	settle(tt)
	for _, want := range []string{"Ran", "Read", "Wrote", "Edited", "Viewed", "Searched the web for", "Loaded skill", "Running", "Weather lookup",
		"go test ./window/...", "https://go.dev/doc/", "review", "failed"} {
		if !strings.Contains(strings.Join(tt.Texts(), "\n"), want) {
			t.Errorf("the window does not show %q: %q", want, tt.Texts())
		}
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "weather_lookup") {
		t.Errorf("the window shows a tool's ID: %q", tt.Texts())
	}
}

// The find field counts what a line draws: the target of a tool with an icon,
// not its verb, and the name of a tool with none, which is drawn.
func TestFindSeesWhatAToolLineDraws(t *testing.T) {
	_, cv := toolsConversation(t, []toolCase{
		{contract.ToolRead, map[string]string{"path": "docs/readme.md"}, "done"},
		{contract.ToolBash, map[string]string{"command": "echo ran"}, "done"},
		{"weather_lookup", nil, "done"},
	})
	rows := streamRows(cv.live.Peek().Items(), cv.live.Peek().Run())
	for _, c := range []struct {
		query string
		want  int
	}{
		{"read", 1},    // the target readme.md, and not the hidden verb "Read"
		{"ran", 1},     // the target echo ran, and not the hidden verb "Ran"
		{"weather", 1}, // the name of a tool with no icon, which is drawn
	} {
		if got := len(findHits(rows, c.query)); got != c.want {
			t.Errorf("%q found %d matches, want %d", c.query, got, c.want)
		}
	}
}

// The window draws one line of every tool, each state of bash and of a tool
// with no icon, in both appearances.
func TestSnapshotToolIcons(t *testing.T) {
	a, _ := toolsConversation(t, everyToolCase())
	snap(t, "tool-icons", snapWidth, snapHeight, a.View)
}

// A tool call that runs keeps still, since only the live line of the Run
// pulses: a second of it changes nothing of its icon, or of the plug and the
// name of a tool with no icon.
func TestARunningToolLineKeepsStill(t *testing.T) {
	a, _ := toolsConversation(t, []toolCase{
		{contract.ToolBash, map[string]string{"command": "sleep 9"}, "running"},
		{"weather_lookup", nil, "running"},
	})
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	settle(tt)
	for _, text := range []string{"sleep 9", "Weather lookup"} {
		at, ok := tt.Find(text)
		if !ok {
			t.Fatalf("the window does not show %q: %q", text, tt.Texts())
		}
		// The cut starts at the line's icon: the sidebar beside it pulses on
		// its own, for the conversation that runs.
		left := at.X - toolIconSize - 2*gapLoose
		look := func() *image.RGBA { return cropOf(tt, left, at.Y, at.X+at.W, at.Y+at.H) }
		first := look()
		for range pulseSteps {
			tt.Advance(time.Second / pulseSteps)
			if !same(look(), first) {
				t.Errorf("the running line of %q changes as time goes", text)
				break
			}
		}
	}
}

// cropOf is the part of what the tester draws between left and right and
// between top and bottom, in points.
func cropOf(tt *ui.Tester, left, top, right, bottom float32) *image.RGBA {
	img := tt.Image()
	k := float32(img.Bounds().Dx()) / snapWidth
	cut := image.NewRGBA(image.Rect(0, 0, int(right*k)-int(left*k), int(bottom*k)-int(top*k)))
	draw.Draw(cut, cut.Bounds(), img, image.Pt(int(left*k), int(top*k)), draw.Src)
	return cut
}
