package window

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// However long its name, recap and target are, a tool line stays in the reading
// column: each part keeps room, the fact at the end shows whole, a click on the
// path opens the file, and what is cut is still there to read.
func TestALongToolLineStaysInTheReadingColumn(t *testing.T) {
	const path = "/work/app/apps/desktop/window/toolline.go"
	chinese := strings.Repeat("修复工具行在窄窗口和放大时溢出阅读列的问题", 6)
	english := strings.Repeat("Unbreakable", 24)
	unknown := "calendar_search_every_shared_team_calendar_for_the_next_free_meeting_room"
	lines := []struct {
		name, detail string
		call         toolCase
		parts        []string
		fact         string
	}{
		{"edit", detailDefault, toolCase{contract.ToolEdit, map[string]string{"path": path, "tool_call_recap": chinese}, "done"}, []string{chinese, path}, "+128 −46"},
		{"failed read", detailDefault, toolCase{contract.ToolRead, map[string]string{"path": path, "tool_call_recap": english}, "failed"}, []string{english, path}, "failed"},
		{"command", detailDefault, toolCase{contract.ToolBash, map[string]string{"command": "sh scripts/check.sh", "tool_call_recap": chinese}, "running"}, []string{chinese, "sh scripts/check.sh"}, "4s"},
		{"brief command", detailBrief, toolCase{contract.ToolBash, map[string]string{"command": "go test ./...", "tool_call_recap": chinese}, "running"}, []string{chinese}, "4s"},
		{"unknown tool", detailDefault, toolCase{unknown, map[string]string{"tool_call_recap": english}, "failed"}, []string{toolName(unknown), english}, "failed"},
	}
	for _, room := range []struct {
		roomCase
		overview bool
	}{
		{roomCase{"narrow", minWidth, minHeight, 1, false}, false},
		{roomCase{"narrow at 110%", 704, 528, 1.1, false}, false},
		{roomCase{"wide at 110%", snapWidth, snapHeight, 1.1, false}, false},
		{roomCase{"beside Overview", 810, 780, 1.5, false}, true},
	} {
		for _, line := range lines {
			t.Run(room.name+"/"+line.name, func(t *testing.T) {
				a, cv := toolsConversation(t, []toolCase{line.call})
				items := cv.live.Peek().Items()
				items[len(items)-1].Tool.Metadata = map[string]string{contract.MetaAdded: "128", contract.MetaRemoved: "46"}
				var opened []string
				a.opener.reveal = func(p string) { opened = append(opened, p) }
				s := sceneOf(t, a, cv, line.detail)
				a.room.zoomTo(room.zoom)
				s.tt.Resize(room.width, room.height)
				if room.overview {
					a.room.openOverview()
				}
				settle(s.tt)

				left, right := room.pane(dockPad)
				if room.overview {
					right -= overviewWidth * room.zoom
				}
				spare := max(0, right-left-columnWidth*room.zoom) / 2
				left, right = left+spare, right-spare
				end := left
				for _, part := range append(slices.Clone(line.parts), line.fact) {
					least := 40 * room.zoom
					if part == line.fact {
						least = (textWidth(part, sizeCaption) - 1) * room.zoom
					}
					box := boxOf(t, s.tt, part)
					if box.X < end-1 || box.X+box.W > right+1 || box.W < least {
						t.Errorf("%.20q stands at %v, want at least %v of it from %v to %v", part, box, least, end, right)
					}
					if !slices.ContainsFunc(s.tt.AccessAll(), func(e ui.AccessInfo) bool { return strings.Contains(e.Name, part) }) {
						t.Errorf("%.20q is not read in full", part)
					}
					end = box.X + box.W
				}
				fact := boxOf(t, s.tt, line.fact)
				if s.ink(fact) == 0 || s.ink(ui.Rect{X: right + 1, Y: fact.Y, W: dockPad / 2, H: fact.H}) != 0 {
					t.Errorf("%q is not drawn, or the line is drawn past the column", line.fact)
				}
				if slices.Contains(line.parts, path) {
					s.tt.ClickAt(boxOf(t, s.tt, path).Center())
					if !slices.Equal(opened, []string{path}) {
						t.Errorf("a click on the path opened %q", opened)
					}
				}
				recap := line.call.args["tool_call_recap"]
				shown := func() int { return strings.Count(strings.Join(s.tt.Texts(), "\n"), recap) }
				before := shown()
				s.tt.MoveTo(boxOf(t, s.tt, recap).Center())
				if s.tt.Advance(time.Second); shown() <= before {
					t.Error("the pointer on a cut recap does not show all of it")
				}
			})
		}
	}
}

// A short target beside a long recap, and a long tool name beside a short one, are
// drawn whole in the smallest window: a line cuts only what does not fit.
func TestAToolLineCutsNothingThatFits(t *testing.T) {
	long, short := strings.Repeat("修复工具行在窄窗口和放大时溢出阅读列的问题", 6), "Check API calls"
	target, lead := style.Of(style.Font("monospace"), style.FontSize(sizeCode)), style.FontSize(sizeUI)
	const network = "chrome_devtools_list_network_requests"
	for _, c := range []struct {
		toolID, arg, target, recap string
		zoom                       float32
		whole                      []string
		font                       style.Attr
	}{
		{contract.ToolBash, "command", "ls", long, 1, []string{"ls"}, target},
		{contract.ToolRead, "path", "go.mod", long, 1, []string{"go.mod"}, target},
		{contract.ToolEdit, "path", "toolline.go", long, 1, []string{"toolline.go"}, target},
		{network, "", "", short, 1, []string{toolName(network), short}, lead},
		{network, "", "", short, 1.25, []string{toolName(network), short}, lead},
	} {
		a, cv := toolsConversation(t, []toolCase{{c.toolID, map[string]string{c.arg: c.target, "tool_call_recap": c.recap}, "done"}})
		s := sceneOf(t, a, cv, detailDefault)
		a.room.zoomTo(c.zoom)
		settle(s.tt)
		_, right := roomCase{width: liveWidth, zoom: c.zoom}.pane(dockPad)
		for _, word := range c.whole {
			full := ui.ShapeText(word, c.font, 0).Width * c.zoom
			if box := boxOf(t, s.tt, word); box.W < full-0.01 || box.X+box.W > right+1 {
				t.Errorf("%q at zoom %v stands at %v, want all %v of it, up to %v", word, c.zoom, box, full, right)
			}
		}
	}
}

// A newly arriving call can use the width of the existing conversation
// before its own row has been laid out. Its path stays put from frame one.
func TestToolPathStaysPutFromTheFirstFrame(t *testing.T) {
	for _, overview := range []bool{false, true} {
		s := newLiveScene(t, detailDefault)
		if overview {
			s.a.room.openOverview()
			settle(s.tt)
		}
		const path = "notes.md"
		c := call(t, "new", contract.ToolRead, map[string]string{
			"path": path, "tool_call_recap": strings.Repeat("Check each link in the guide. ", 8),
		})
		s.hears(
			core.ReplyEnded{Header: s.head(), Message: models.Message{ID: "m2", Role: models.RoleAssistant, ToolCalls: []models.ToolCall{c}}},
			core.ToolStarted{Header: s.head(), MessageID: "m2", ToolID: c.ToolID, CallID: c.ID},
		)
		first := boxOf(t, s.tt, path)
		settle(s.tt)
		if last := boxOf(t, s.tt, path); first.X != last.X || first.W != last.W {
			t.Errorf("Overview %v: the path went from %v to %v", overview, first, last)
		}
	}
}

// The file or command and the outcome are small text in both appearances.
func TestToolLineContrast(t *testing.T) {
	for _, theme := range []*ui.Theme{lightTheme, darkTheme} {
		ground := theme.Resolve(colors.canvas)
		lead, rest := toolInks(&timeline.ToolCall{State: timeline.ToolOK}, false)
		action := contrast(theme.Resolve(lead).Over(ground), ground)
		target := contrast(theme.Resolve(rest).Over(ground), ground)
		if target < readable || action <= target {
			t.Errorf("tool line contrast on %v: action %.2f, target %.2f", ground, action, target)
		}
	}
}
