package window

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// liveScene is a conversation whose Run goes on, offscreen, with the sidebar
// hidden and a clock that stands still, so that only a mark can move in it.
type liveScene struct {
	t      *testing.T
	a      *App
	cv     *conversation
	tt     *ui.Tester
	number uint64
}

const (
	// liveScale is how many pixels a point of the scene has, and liveWidth and
	// liveHeight are its size, small enough to compare many frames of it.
	liveScale  = 2
	liveWidth  = 640
	liveHeight = 480
	// liveSteps steps of liveStep take a mark through a cycle of any motion.
	liveSteps = 8
	liveStep  = 350 * time.Millisecond
)

func newLiveScene(t *testing.T, detail string, cases ...toolCase) *liveScene {
	t.Helper()
	a, cv := toolsConversation(t, cases)
	return sceneOf(t, a, cv, detail)
}

func sceneOf(t *testing.T, a *App, cv *conversation, detail string) *liveScene {
	t.Helper()
	setDetail(a, detail)
	a.room.sidebarHidden.Set(true)
	s := &liveScene{t: t, a: a, cv: cv, number: 1000}
	s.tt = ui.NewTesterWith(a.View, liveWidth, liveHeight, ui.TesterOptions{Now: time.Unix(0, 0)})
	s.tt.SetScale(liveScale)
	s.tt.SetFocused(false)
	settle(s.tt)
	return s
}

// head is the header of the next Event of the Run.
func (s *liveScene) head() core.Header {
	s.number++
	h := core.NewHeader("s1", "run-1", 1)
	h.Number, h.Time = s.number, fixedNow.Add(time.Minute)
	return h
}

// hears applies Events to the conversation and draws one frame of them.
func (s *liveScene) hears(events ...core.Event) {
	for _, e := range events {
		s.cv.live.Peek().Apply(e)
	}
	s.cv.live.Notify()
	s.tt.Frame()
}

// ends ends the call id.
func (s *liveScene) ends(id string) {
	s.hears(core.ToolEnded{Header: s.head(), CallID: models.ToolCallID(id), Status: models.ToolResultStatusOK, Executed: true, ElapsedMS: 400})
	settle(s.tt)
}

// moved is the part of the window that changes within a whole cycle of any
// motion, in points, and empty while everything holds still.
func (s *liveScene) moved() image.Rectangle {
	var changed image.Rectangle
	before := s.tt.Image()
	for range liveSteps {
		s.tt.Advance(liveStep)
		after := s.tt.Image()
		for y := range after.Rect.Dy() {
			from, to := before.Pix[y*before.Stride:][:before.Stride], after.Pix[y*after.Stride:][:after.Stride]
			if bytes.Equal(from, to) {
				continue
			}
			for i := range from {
				if from[i] != to[i] {
					at := image.Pt(i/4/liveScale, y/liveScale)
					changed = changed.Union(image.Rectangle{Min: at, Max: at.Add(image.Pt(1, 1))})
				}
			}
		}
		before = after
	}
	return changed
}

// onlyMoves checks that something moves in a slot of an icon's size, and nothing
// outside of it.
func (s *liveScene) onlyMoves(when string, slot ui.Rect) {
	s.t.Helper()
	s.onlyMovesIn(when, slot, toolIconSize)
}

// onlyMovesIn is onlyMoves for a slot of a side.
func (s *liveScene) onlyMovesIn(when string, slot ui.Rect, side float64) {
	s.t.Helper()
	in := image.Rect(int(slot.X), int(slot.Y), int(math.Ceil(float64(slot.X+slot.W))), int(math.Ceil(float64(slot.Y+slot.H))))
	if got := s.moved(); got.Empty() || !got.In(in) || math.Abs(float64(slot.W)-side) > 0.01 || slot.W != slot.H {
		s.t.Errorf("%s: %v moves, want a part of the slot %v: %q", when, got, slot, s.tt.Texts())
	}
}

// litBy moves the clock on to where a motion shows its blue for a while.
func (s *liveScene) litBy(m *markMotion) {
	now := s.tt.Now()
	s.tt.Advance((m.period/4 + m.period - now.Sub(now.Truncate(m.period))) % m.period)
}

// blue is where the window shows the blue that only a moving mark has, in pixels.
func (s *liveScene) blue() image.Rectangle {
	img := s.tt.Image()
	var blue image.Rectangle
	for i := 0; i < len(img.Pix); i += 4 {
		if int(img.Pix[i+2])-int(img.Pix[i]) > 60 {
			at := image.Pt(i%img.Stride/4, i/img.Stride)
			blue = blue.Union(image.Rectangle{Min: at, Max: at.Add(image.Pt(1, 1))})
		}
	}
	return blue
}

// oneMark checks the frames of a transition that just began: what is blue in each
// has to fit in the slot of one mark.
func (s *liveScene) oneMark(when string) {
	s.t.Helper()
	seen := false
	for range 6 {
		if !s.tt.Animating() {
			s.t.Errorf("%s: nothing is on its way", when)
		}
		blue := s.blue()
		seen = seen || !blue.Empty()
		if max(blue.Dx(), blue.Dy()) > toolIconSize*liveScale {
			s.t.Errorf("%s: blue in %v, want no more than one mark", when, blue)
		}
		s.tt.Frame()
	}
	if !seen {
		s.t.Errorf("%s: no mark shows", when)
	}
	settle(s.tt)
}

// rests checks that no frame is drawn as time goes.
func (s *liveScene) rests(when string) {
	s.t.Helper()
	settle(s.tt)
	before := s.tt.Stats()
	s.tt.Advance(measureIdle)
	if n := s.tt.Stats().Frames - before.Frames; n != 0 {
		s.t.Errorf("%s: drew %d frames, want a window at rest", when, n)
	}
}

// slotBeside is the slot of a mark that follows a text, over between points.
func (s *liveScene) slotBeside(text string, over float32) ui.Rect {
	s.t.Helper()
	at := boxOf(s.t, s.tt, text)
	return ui.Rect{X: at.X + at.W + over, Y: at.Y + (at.H-toolIconSize)/2, W: toolIconSize, H: toolIconSize}
}

// header is the slot of the mark of the line that says Working.
func (s *liveScene) header() ui.Rect {
	s.t.Helper()
	at := slices.IndexFunc(s.tt.Texts(), func(text string) bool { return len(text) > 4 && text[:4] == "for " })
	if at < 0 {
		s.t.Fatalf("the header shows no time: %q", s.tt.Texts())
	}
	over := float32(gapLoose)
	if s.a.detail() == detailBrief {
		over = 2*gapTight + foldChevronSize
	}
	return s.slotBeside(s.tt.Texts()[at], over)
}

// look is what the window draws in a slot.
func (s *liveScene) look(slot ui.Rect) *image.RGBA {
	cut := image.NewRGBA(image.Rect(0, 0, int(slot.W*liveScale), int(slot.H*liveScale)))
	draw.Draw(cut, cut.Rect, s.tt.Image(), image.Pt(int(slot.X*liveScale), int(slot.Y*liveScale)), draw.Src)
	return cut
}

// runningCase is a running call of the tool of an ID, as a model calls it.
func runningCase(id string) toolCase {
	args := map[string]string{"path": "notes/a.md", "command": "sleep 9", "query": "go", "url": "https://go.dev", "text": "Use temporary folders."}
	if id == contract.ToolLoadSkill {
		return toolCase{contract.SkillTool("review"), nil, "running"}
	}
	return toolCase{id, args, "running"}
}

// A running call of every tool draws its motion in the slot of its icon.
func TestEveryToolMovesInItsSlot(t *testing.T) {
	for id, kind := range toolKinds {
		s := newLiveScene(t, detailDefault, runningCase(id))
		s.onlyMoves(id, boxOf(t, s.tt, kind.does))
	}
}

// The motion of a call has the look of the window at any zoom, with the label the
// icon had. Once the call ends the slot holds the icon it would hold had nothing
// moved. A tool with an icon of its own and one with none stand for them all.
func TestARunningCallMovesInItsSlotAndRestsAgain(t *testing.T) {
	for _, id := range []string{contract.ToolRead, "weather_lookup"} {
		s := newLiveScene(t, detailDefault, runningCase(id))
		kind, _ := toolKindOf(id)
		slot := boxOf(t, s.tt, kind.does)
		s.onlyMoves(id, slot)
		for _, dark := range []bool{false, true} {
			s.tt.SetDark(dark)
			settle(s.tt)
			still := func() *image.RGBA {
				s.tt.SetReduceMotion(true)
				settle(s.tt)
				defer func() {
					s.tt.SetReduceMotion(false)
					settle(s.tt)
				}()
				return s.look(slot)
			}()
			ground := int(still.Pix[0])
			blue, ink := false, false
			for range liveSteps {
				s.tt.Advance(liveStep)
				now := s.look(slot)
				if same(now, still) {
					t.Errorf("%s, dark %v: a running call shows its still icon", id, dark)
				}
				for i := 0; i < len(now.Pix); i += 4 {
					r, b := int(now.Pix[i]), int(now.Pix[i+2])
					blue = blue || b-r > 100
					ink = ink || max(b-r, r-b) < 20 && (dark && r-ground > 30 || !dark && ground-r > 30)
				}
			}
			if !blue || !ink {
				t.Errorf("%s, dark %v: the motion shows blue %v and the ink of the text %v", id, dark, blue, ink)
			}
		}
		const zoom = 1.1
		s.tt.SetZoom(zoom)
		settle(s.tt)
		s.onlyMovesIn(id+" zoomed in", boxOf(t, s.tt, kind.does), zoom*toolIconSize)
		s.tt.SetZoom(1)
		s.ends("ca")
		if after := boxOf(t, s.tt, kind.did); after != slot {
			t.Errorf("%s: the icon went from %v to %v as the call ended", id, slot, after)
		}
		rested := s.look(slot)
		s.onlyMoves(id+" ended", s.header())
		if !same(rested, s.look(slot)) {
			t.Errorf("%s: the icon of an ended call changes", id)
		}
		s.tt.SetReduceMotion(true)
		settle(s.tt)
		if !same(rested, s.look(slot)) {
			t.Errorf("%s: the icon of an ended call is not the one that never moved", id)
		}
	}
}

// Of the calls that run at once the last one moves, then the ones that remain,
// and the header once none does. A call that still waits to run never moves.
func TestOneMarkMovesAmongParallelCalls(t *testing.T) {
	const tall = 760 // all of the unfolded calls
	for _, detail := range []string{detailDefault, detailVerbose} {
		s := newLiveScene(t, detail, runningCase(contract.ToolRead), runningCase(contract.ToolBash), runningCase("weather_lookup"))
		s.hears(core.ToolCallOpened{Header: s.head(), MessageID: "m2", CallID: "later", ToolID: contract.ToolEdit})
		s.tt.Resize(liveWidth, tall)
		settle(s.tt)
		for _, step := range []struct{ word, id string }{{"Weather lookup", "cc"}, {"Running", "cb"}, {"Reading", "ca"}} {
			s.onlyMoves(detail+" "+step.word, boxOf(t, s.tt, step.word))
			s.ends(step.id)
		}
		s.onlyMoves(detail+" with none running", s.header())
	}
}

// The line of brief work moves only while its own call runs, and the header
// over it otherwise. The line that a roll leaves does not move with the next.
func TestBriefWorkMovesOneMark(t *testing.T) {
	r := newBriefRun(t, startedCall("c2"), ui.TesterOptions{Now: time.Unix(0, 0)})
	r.tt.SetFocused(false)
	r.tt.Resize(liveWidth, liveHeight)
	settle(r.tt)
	s := &liveScene{t: t, a: r.a, cv: r.cv, tt: r.tt}
	s.onlyMoves("the call of the line runs", boxOf(t, s.tt, "Reading"))
	r.playUntil(c2Done)
	settle(s.tt)
	s.onlyMoves("the call of the line ended", s.header())
	s.litBy(motionEdit)
	r.playUntil(startedCall("c4"))
	s.oneMark("the roll")
	s.onlyMoves("the next call runs", boxOf(t, s.tt, "Editing"))
}

// The chevron of brief work unfolds the lines, of which the last running one then
// moves, and folds them to the line that has a recap, which moves alone while its
// copy in the fold goes away.
func TestFoldingBriefWorkMovesOneMark(t *testing.T) {
	first := toolCase{contract.ToolBash, map[string]string{"command": "sleep 9", "tool_call_recap": "Wait a little"}, "running"}
	s := newLiveScene(t, detailBrief, first, runningCase(contract.ToolRead), runningCase(contract.ToolWebSearch))
	s.onlyMoves("folded", boxOf(t, s.tt, "Running"))
	at := boxOf(t, s.tt, "for 9s")
	chevron := ui.Point{X: at.X + at.W + gapTight + foldChevronSize/2, Y: at.Y + at.H/2}
	s.litBy(motionSearch)
	s.tt.ClickAt(chevron)
	s.oneMark("unfolding")
	s.onlyMoves("unfolded", boxOf(t, s.tt, toolKinds[contract.ToolWebSearch].does))
	s.litBy(motionBash)
	s.tt.ClickAt(chevron)
	s.oneMark("folding")
	s.onlyMoves("folded again", boxOf(t, s.tt, "Running"))
	s.ends("ca")
	s.onlyMoves("the call of the line ended", s.header())
	if now := boxOf(t, s.tt, "for 9s"); now != at {
		t.Errorf("the time went from %v to %v as the mark came to the header", at, now)
	}
	s.tt.ClickAt(chevron)
	settle(s.tt)
	s.onlyMoves("unfolded by the same chevron", boxOf(t, s.tt, toolKinds[contract.ToolWebSearch].does))
}

// A text the model goes on after takes in the work over it, which folds away with
// its header still in view while the next work starts: only the next one moves.
func TestARowThatLeavesDoesNotMove(t *testing.T) {
	s := newLiveScene(t, detailDefault, toolCase{contract.ToolRead, map[string]string{"path": "a.md"}, "done"})
	says := func(message, text, id string) core.Event {
		return core.ReplyEnded{Header: s.head(), Message: models.Message{ID: models.MessageID(message), Role: models.RoleAssistant,
			Parts:     []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
			ToolCalls: []models.ToolCall{call(t, id, contract.ToolBash, contract.BashArgs{Command: "sleep " + id})}}}
	}
	s.hears(says("m2", "I run it.", "1"), core.ToolStarted{Header: s.head(), MessageID: "m2", CallID: "1", ToolID: contract.ToolBash})
	s.ends("1")
	s.onlyMoves("the first work", s.header())
	leaves := s.cv.view.moving.Peek().row
	s.hears(says("m3", "I run another.", "2"))
	if _, stays := s.cv.view.index.Peek().at[leaves]; stays {
		t.Fatalf("the row %q does not leave", leaves)
	}
	s.oneMark("the row leaves")
	s.onlyMoves("the row left", s.header())
}

// Dots move after a thought that shows until it is over, and nothing shifts as
// they go. Folded away, the thought leaves the mark to the header.
func TestAThoughtMovesWhileItIsWritten(t *testing.T) {
	for _, detail := range []string{detailDefault, detailBrief} {
		s := newLiveScene(t, detail)
		s.hears(core.ReasoningDelta{Header: s.head(), MessageID: "m2", Text: "Which file?"})
		settle(s.tt)
		if detail == detailBrief {
			s.onlyMoves("a folded thought", s.header())
			if err := s.tt.Click(wordWorking); err != nil {
				t.Fatal(err)
			}
			settle(s.tt)
		}
		thinking := boxOf(t, s.tt, "Thinking")
		s.onlyMoves(detail+" thinking", s.slotBeside("Thinking", gapTight))
		s.hears(core.ToolCallOpened{Header: s.head(), MessageID: "m2", CallID: "c", ToolID: contract.ToolRead})
		settle(s.tt)
		if thought := boxOf(t, s.tt, "Thought"); thought.X != thinking.X || thought.Y != thinking.Y {
			t.Errorf("%s: the line went from %v to %v", detail, thinking, thought)
		}
		s.onlyMoves(detail+" thought", s.header())
	}
}

// The header moves only while it says no more than Working.
func TestTheHeaderRestsUnlessItSaysWorking(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		s.onlyMoves(detail+" working", s.header())
		s.hears(core.CompactionStarted{Header: s.head()})
		s.rests(detail + " compacting")
		s.hears(core.CompactionFailed{Header: s.head()}, core.ModelRetried{Header: s.head(), Attempt: 1, WaitMS: 43_000})
		s.rests(detail + " waiting for the provider")
		s.hears(core.TurnStarted{Header: s.head()})
		settle(s.tt)
		s.onlyMoves(detail+" working again", s.header())
		s.cv.stopAsked.Set("run-1")
		s.rests(detail + " stopping")
		s.hears(core.RunEnded{Header: s.head(), Status: core.RunStatusCanceled})
		s.rests(detail + " stopped")
	}
}

// Less motion leaves the still icons and the words, and asks for no frame. A
// change of the setting takes hold at once.
func TestReduceMotionLeavesLiveWorkStill(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		s.tt.SetReduceMotion(true)
		s.rests(detail + " working")
		s.hears(core.ReasoningDelta{Header: s.head(), MessageID: "m1", Text: "Which file?"})
		s.rests(detail + " thinking")
		s = newLiveScene(t, detail, runningCase(contract.ToolBash))
		slot := boxOf(t, s.tt, "Running")
		s.tt.SetReduceMotion(true)
		s.rests(detail + " running a call")
		s.ends("ca")
		ended := s.look(slot)
		s = newLiveScene(t, detail, runningCase(contract.ToolBash))
		s.tt.SetReduceMotion(true)
		settle(s.tt)
		if !same(s.look(slot), ended) {
			t.Errorf("%s: with less motion a running call has another icon than an ended one", detail)
		}
		s.tt.SetReduceMotion(false)
		settle(s.tt)
		s.onlyMoves(detail+" with motion again", slot)
	}
}

// A mark paints on its own, however long the work is: no binding runs and nothing
// is laid out. The frames of a motion are bounded, and the header takes no more
// than the logo.
func TestAMovingMarkOnlyPaints(t *testing.T) {
	const second = int(time.Second / markFrame)
	for _, c := range []struct {
		name  string
		calls int
		most  int
	}{{"the header", 0, second + 1}, {"one call", 1, 2*second + 2}, {"the last of many calls", 26, 2*second + 2}} {
		cases := make([]toolCase, c.calls)
		for i := range cases {
			cases[i] = runningCase(contract.ToolWebSearch)
		}
		s := newLiveScene(t, detailDefault, cases...)
		before := s.tt.Stats()
		s.tt.Advance(time.Second)
		after := s.tt.Stats()
		if n := after.Frames - before.Frames; n < second-1 || n > c.most {
			t.Errorf("%s drew %d frames in a second, want %d to %d", c.name, n, second-1, c.most)
		}
		if after.Made != before.Made || after.Measured != before.Measured || after.Arranged != before.Arranged || after.Bindings != before.Bindings {
			t.Errorf("%s ran layout or bindings: %+v -> %+v", c.name, before, after)
		}
	}
}

// A mark scrolled out of view asks for no frame, and moves again once it is back:
// that of the last call at the end of long work, and that of the header at its
// start.
func TestAMarkOutOfViewDrawsNothing(t *testing.T) {
	for _, c := range []struct {
		state string
		shown style.Alignment
	}{{"running", style.End}, {"done", style.Start}} {
		calls := make([]toolCase, 26)
		for i := range calls {
			calls[i] = runningCase(contract.ToolWebSearch)
			calls[i].state = c.state
		}
		s := newLiveScene(t, detailDefault, calls...)
		for _, edge := range []style.Alignment{style.End, style.Start, style.End, style.Start} {
			s.cv.view.list.ScrollTo(0, edge)
			settle(s.tt)
			before := s.tt.Stats()
			s.tt.Advance(time.Second)
			if n := s.tt.Stats().Frames - before.Frames; (n > 0) != (edge == c.shown) {
				t.Errorf("calls %s, scrolled to %v: %d frames in a second, the mark shows at %v", c.state, edge, n, c.shown)
			}
		}
	}
}

// Every motion stays in its slot, and that of a tool starts and ends with the four
// squares at rest, so that it goes round without a jump.
func TestEveryMotionStaysInItsSlot(t *testing.T) {
	motions := []*markMotion{motionWorking, motionThinking}
	for _, kind := range toolKinds {
		motions = append(motions, kind.motion)
	}
	const steps = 500
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }
	for i, m := range motions {
		for step := range steps {
			q := restingSquares
			m.pose(float64(step)/steps, &q)
			for _, sq := range q {
				half := sq.side / 2
				if min(sq.x, sq.y)-half < 0 || max(sq.x, sq.y)+half > toolIconSize || sq.ink < 0 || sq.ink > 1 || sq.blue < 0 || sq.blue > 1 {
					t.Fatalf("motion %d at %d/%d has a square %+v outside of its slot", i, step, steps, sq)
				}
			}
		}
		if i < 2 {
			continue
		}
		for _, at := range []float64{0, 1} {
			q := restingSquares
			m.pose(at, &q)
			for _, rest := range restingSquares {
				if !slices.ContainsFunc(q[:], func(sq square) bool {
					return near(sq.x, rest.x) && near(sq.y, rest.y) && near(sq.side, rest.side) && near(sq.ink, rest.ink) && near(sq.blue, 0)
				}) {
					t.Errorf("motion %d at %v leaves no square at %+v: %+v", i, at, rest, q)
				}
			}
		}
	}
}
