package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The targets of the lines that name their action alone start at one edge, and
// every result and timer ends at the edge of the reading column. A line with a
// recap reads as one phrase, so its target follows the recap.
func TestToolLinesShareTheirEdges(t *testing.T) {
	const recap, recapped, slack = "Give the targets one column", "window/toolline.go", 0.5
	path := func(p string) map[string]string { return map[string]string{"path": p} }
	calls := []toolCase{
		{contract.ToolEdit, map[string]string{"path": recapped, "tool_call_recap": recap}, "done"},
		{contract.ToolRead, path("work.go"), "done"},
		{contract.ToolView, path("shot.png"), "done"},
		{contract.ToolEdit, path("roll.go"), "done"},
		{contract.ToolWrite, path("notes.md"), "done"},
		{contract.ToolWebSearch, map[string]string{"query": "tabular figures"}, "done"},
		{contract.ToolBash, map[string]string{"command": "make lint"}, "failed"},
		{contract.ToolBash, map[string]string{"command": "make test"}, "running"},
	}
	changed := map[int][2]string{0: {"38", "12"}, 3: {"6", "0"}, 4: {"124", "7"}}
	aligned := []string{"work.go", "shot.png", "roll.go", "notes.md", "tabular figures", "make lint", "make test"}
	facts := []string{"+38 −12", "+6 −0", "+124 −7", "failed", "4s"}
	for _, room := range []roomCase{
		{"wide", snapWidth, snapHeight, 1, false},
		{"smallest at 150%", minWidth, snapHeight, 1.5, false},
	} {
		for _, detail := range []string{detailDefault, detailVerbose} {
			t.Run(room.name+"/"+detail, func(t *testing.T) {
				a, cv := toolsConversation(t, calls)
				at := 0
				for _, it := range cv.live.Peek().Items() {
					if it.Tool == nil {
						continue
					}
					if lines, ok := changed[at]; ok {
						it.Tool.Metadata = map[string]string{contract.MetaAdded: lines[0], contract.MetaRemoved: lines[1]}
					}
					at++
				}
				s := sceneOf(t, a, cv, detail)
				a.room.zoomTo(room.zoom)
				s.tt.Resize(room.width, 3*room.height)
				settle(s.tt)

				left, right := room.pane(dockPad)
				spare := max(0, right-left-columnWidth*room.zoom) / 2
				left, right = left+spare, right-spare
				lineUp := func(what string, got, want float32) {
					t.Helper()
					if got < want-slack || got > want+slack {
						t.Errorf("%q stands at %v, want %v", what, got, want)
					}
				}
				edge := left + (textWidth("Search", sizeUI)+gapLoose)*room.zoom
				for _, target := range aligned {
					lineUp(target, boxOf(t, s.tt, target).X, edge)
				}
				for _, fact := range facts {
					box := boxOf(t, s.tt, fact)
					lineUp(fact, box.X+box.W, right)
				}
				phrase := boxOf(t, s.tt, recap)
				lineUp(recap, phrase.X, left)
				if detail == detailDefault {
					lineUp(recapped, boxOf(t, s.tt, recapped).X, phrase.X+phrase.W+gapLoose*room.zoom)
				}
			})
		}
	}
}
