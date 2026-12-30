package window

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"slices"
	"strings"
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
	run    models.RunID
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
	s := &liveScene{t: t, a: a, cv: cv, number: 1000, run: "run-1"}
	s.tt = ui.NewTesterWith(a.View, liveWidth, liveHeight, ui.TesterOptions{Now: time.Unix(0, 0)})
	s.tt.SetScale(liveScale)
	s.tt.SetFocused(false)
	settle(s.tt)
	return s
}

// head is the header of the next Event of the Run.
func (s *liveScene) head() core.Header {
	s.number++
	h := core.NewHeader("s1", s.run, 1)
	h.Number, h.Time = s.number, fixedNow.Add(time.Minute)
	return h
}

// hears applies Events to the conversation and draws one frame of them.
func (s *liveScene) hears(events ...core.Event) {
	s.cv.goOn(events)
	s.tt.Frame()
}

// replied is the Event of a reply that says text, if any, and calls the tool under
// id, if any.
func (s *liveScene) replied(message models.MessageID, text, id, tool string) core.Event {
	m := models.Message{ID: message, Role: models.RoleAssistant}
	if text != "" {
		m.Parts = []models.ContentPart{{Kind: models.ContentKindText, Text: text}}
	}
	if id != "" {
		m.ToolCalls = []models.ToolCall{call(s.t, id, tool, runningCase(tool).args)}
	}
	return core.ReplyEnded{Header: s.head(), Message: m}
}

// started is the Event that starts the call id of a reply.
func (s *liveScene) started(message models.MessageID, id, tool string) core.Event {
	return core.ToolStarted{Header: s.head(), MessageID: message, CallID: models.ToolCallID(id), ToolID: tool}
}

// ended is the Event that ends the call id.
func (s *liveScene) ended(id string) core.Event {
	return core.ToolEnded{Header: s.head(), CallID: models.ToolCallID(id), Status: models.ToolResultStatusOK, Executed: true, ElapsedMS: 400}
}

// ends ends the call id, and waits until its mark is gone.
func (s *liveScene) ends(id string) {
	s.hears(s.ended(id))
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

// onlyMoves checks that something moves in a slot of a mark's size, and nothing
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
	// Sample the fold and the handoff, including the next mark fading in.
	seen := false
	for frame := 0; frame < 6 || !seen && frame < 24; frame++ {
		if frame < 6 && !s.tt.Animating() {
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

// headerRests checks that the header is its words and its time alone, over work of
// which nothing moves.
func (s *liveScene) headerRests(when string) {
	s.t.Helper()
	settle(s.tt)
	if ink := s.ink(s.header()); ink != 0 {
		s.t.Errorf("%s: the header has a mark of ink %d", when, ink)
	}
	s.rests(when)
}

// liveRow is the key of the row of the live work, wherever the mark is.
func (s *liveScene) liveRow() string {
	s.t.Helper()
	rows := s.cv.view.index.Peek().rows
	at := slices.IndexFunc(rows, func(r streamRow) bool { return r.live })
	if at < 0 {
		s.t.Fatalf("no work is live: %q", s.tt.Texts())
	}
	return rows[at].key()
}

// beside is the slot of the mark that hangs beside a line that starts with text.
func (s *liveScene) beside(text string) ui.Rect {
	s.t.Helper()
	return s.besideAt(text, 1)
}

// besideAt is beside in a window at a zoom.
func (s *liveScene) besideAt(text string, zoom float32) ui.Rect {
	s.t.Helper()
	const gap, side = 7, 14 // as the prototype has them
	at := boxOf(s.t, s.tt, text)
	return ui.Rect{X: at.X - zoom*(gap+side), Y: at.Y + (at.H-zoom*side)/2, W: zoom * side, H: zoom * side}
}

// ink is how much of what a slot shows is not its ground.
func (s *liveScene) ink(slot ui.Rect) int {
	ink, look := 0, s.look(slot)
	for i, c := range look.Pix {
		ink += max(int(c)-int(look.Pix[i%4]), int(look.Pix[i%4])-int(c))
	}
	return ink
}

// header is the slot that the opening mark has in the header of live work, whether
// it shows there or not.
func (s *liveScene) header() ui.Rect {
	s.t.Helper()
	at := slices.IndexFunc(s.tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "for ") || strings.HasPrefix(text, "· ") })
	if at < 0 {
		s.t.Fatalf("the header shows no time: %q", s.tt.Texts())
	}
	over := float32(gapLoose)
	if s.a.detail() == detailBrief {
		over = 2*gapTight + foldChevronSize
	}
	text := boxOf(s.t, s.tt, s.tt.Texts()[at])
	return ui.Rect{X: text.X + text.W + over, Y: text.Y + (text.H-toolIconSize)/2, W: toolIconSize, H: toolIconSize}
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
	if id == contract.ToolSpawn {
		// One that starts a sub-agent now has a card.
		args["after"] = "10m"
	}
	return toolCase{id, args, "running"}
}

// A running call of every tool draws its motion beside its line.
func TestEveryToolMovesBesideItsLine(t *testing.T) {
	for id, kind := range toolKinds {
		s := newLiveScene(t, detailDefault, runningCase(id))
		s.onlyMoves(id, s.beside(kind.does))
	}
}

// The mark of a call hangs beside the text, in the colors and at the zoom of the
// window. A tool the window knows and one it does not stand for them all.
func TestAMarkHangsBesideTheText(t *testing.T) {
	for _, id := range []string{contract.ToolRead, "weather_lookup"} {
		s := newLiveScene(t, detailDefault, runningCase(id))
		kind, _ := toolKindOf(id)
		slot := s.beside(kind.does)
		if working := boxOf(t, s.tt, wordWorking); boxOf(t, s.tt, kind.does).X != working.X || slot.X < 0 {
			t.Errorf("%s: the mark is at %v and the line does not start under Working at %v", id, slot, working)
		}
		for _, dark := range []bool{false, true} {
			s.tt.SetDark(dark)
			settle(s.tt)
			ground := int(s.look(slot).Pix[0])
			blue, ink := false, false
			for range liveSteps {
				s.tt.Advance(liveStep)
				now := s.look(slot)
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
		s.onlyMovesIn(id+" zoomed in", s.besideAt(kind.does, zoom), zoom*toolIconSize)
	}
}

// The words arrive at once. A quick call should never light the margin,
// even in the frames after it ends.
func TestQuickCallsStayTextOnly(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault, detailVerbose} {
		s := newLiveScene(t, detail)
		s.hears(s.replied("m2", "", "1", contract.ToolRead), s.started("m2", "1", contract.ToolRead))
		slot := s.beside(toolKinds[contract.ToolRead].does)
		for frame := range 20 {
			if frame == 5 {
				s.hears(s.ended("1"))
			}
			if ink := s.ink(slot); ink != 0 {
				t.Fatalf("%s, frame %d: a quick read flashed with ink %d", detail, frame, ink)
			}
			s.tt.Frame()
		}
		s.headerRests(detail + " after the quick read")
	}
}

// Ending a call during its fade-in must not briefly light the mark at full strength.
func TestEndingDuringFadeInKeepsTheMarkDim(t *testing.T) {
	s := newLiveScene(t, detailDefault)
	s.hears(s.replied("m2", "", "1", contract.ToolBash), s.started("m2", "1", contract.ToolBash))
	slot := s.beside(toolKinds[contract.ToolBash].does)
	for range 11 {
		s.tt.Frame()
	}
	ink := s.ink(slot)
	if ink == 0 {
		t.Fatal("the long call has not begun to fade in")
	}
	s.hears(s.ended("1"))
	for range 14 {
		now := s.ink(slot)
		if now > ink {
			t.Fatalf("an ended mark grew brighter, from %d to %d", ink, now)
		}
		ink = now
		s.tt.Frame()
	}
	if ink != 0 {
		t.Fatal("the mark stayed after the call")
	}
}

// The mark of the last line that moves goes out where it is, frame by frame, over
// text that holds still. No mark comes to the header for it, then or after.
func TestTheLastMarkGoesOutInPlace(t *testing.T) {
	const frame = 16 * time.Millisecond
	whole := map[string]int{}
	for _, detail := range []string{detailDefault, detailBrief} {
		for _, id := range []string{contract.ToolRead, contract.ToolBash, "weather_lookup"} {
			s := newLiveScene(t, detail, runningCase(id))
			kind, _ := toolKindOf(id)
			s.litBy(kind.motion)
			slot, words, header := s.beside(kind.does), boxOf(t, s.tt, kind.does), s.header()
			text, left := s.look(words), s.ink(slot)
			if detail == detailDefault {
				whole[id] = left
			} else if left != whole[id] {
				t.Errorf("%s: the line that rolls shows ink %d of a mark of %d", id, left, whole[id])
			}
			s.hears(s.ended("ca"))
			for past := frame; past < markFade-frame; past += frame {
				if now := s.ink(slot); now == 0 || now >= left {
					t.Errorf("%s, %s: %v after the end the mark has ink %d, after %d", detail, id, past, now, left)
				} else {
					left = now
				}
				if s.ink(header) != 0 {
					t.Errorf("%s, %s: %v after the end the header has a mark too", detail, id, past)
				}
				if !same(text, s.look(words)) {
					t.Errorf("%s, %s: %v after the end the text moved", detail, id, past)
				}
				s.tt.Frame()
			}
			settle(s.tt)
			if s.ink(slot) != 0 || boxOf(t, s.tt, kind.did) != words || !same(text, s.look(words)) {
				t.Errorf("%s, %s: the ended line is not its text alone, where it was: %q", detail, id, s.tt.Texts())
			}
			s.headerRests(detail + " " + id + " ended")
		}
	}
}

// The Run that ends with a call takes the header away and leaves no mark, once
// that of the call went out.
func TestTheEndOfTheRunLeavesNoMark(t *testing.T) {
	for _, detail := range []string{detailDefault, detailBrief} {
		s := newLiveScene(t, detail, runningCase(contract.ToolRead))
		s.litBy(motionRead)
		s.hears(s.ended("ca"), core.RunEnded{Header: s.head(), Status: core.RunStatusCompleted})
		s.oneMark(detail + " the Run ends")
		if blue := s.blue(); !blue.Empty() {
			t.Errorf("%s: blue stays in %v", detail, blue)
		}
		s.rests(detail + " the Run ended")
	}
}

// The last running call moves. When it ends, its mark fades out before a
// remaining call lights up. A call that still waits to run never moves.
func TestOneMarkMovesAmongParallelCalls(t *testing.T) {
	const tall = 760 // all of the unfolded calls
	for _, detail := range []string{detailDefault, detailVerbose} {
		s := newLiveScene(t, detail, runningCase(contract.ToolRead), runningCase(contract.ToolBash), runningCase("weather_lookup"))
		s.hears(core.ToolCallOpened{Header: s.head(), MessageID: "m2", CallID: "later", ToolID: contract.ToolEdit})
		s.tt.Resize(liveWidth, tall)
		settle(s.tt)
		for _, step := range []struct{ word, id, next string }{{"Weather lookup", "cc", "Running"}, {"Running", "cb", "Reading"}, {"Reading", "ca", ""}} {
			slot := s.beside(step.word)
			s.onlyMoves(detail+" "+step.word, slot)
			s.hears(s.ended(step.id))
			if step.next != "" {
				next := s.beside(step.next)
				if s.ink(slot) == 0 {
					t.Errorf("%s: the mark of %s cut out before the handoff", detail, step.word)
				}
				for range 20 {
					if s.ink(slot) > 0 && s.ink(next) > 0 {
						t.Fatalf("%s: %s and %s both lit", detail, step.word, step.next)
					}
					s.tt.Frame()
				}
			}
			settle(s.tt)
			if step.next != "" && s.ink(s.beside(step.next)) == 0 {
				t.Errorf("%s: %s did not take over", detail, step.next)
			}
		}
		s.headerRests(detail + " with none running")
	}
}

// A short call in the middle of a fade must neither clip it nor light up.
func TestQuickCallDoesNotCutOffAFade(t *testing.T) {
	s := newLiveScene(t, detailDefault, runningCase(contract.ToolRead))
	slot := s.beside(toolKinds[contract.ToolRead].does)
	s.hears(s.ended("ca"))
	s.tt.Frame()
	s.hears(s.replied("m2", "", "b", contract.ToolBash), s.started("m2", "b", contract.ToolBash))
	if s.ink(slot) == 0 {
		t.Fatal("a new call cut off the previous fade")
	}
	s.hears(s.ended("b"))
	if s.ink(slot) == 0 {
		t.Fatal("the short call ending cut off the previous fade")
	}
	s.headerRests("after the short call")
}

// The line of brief work moves only while its own call runs, and nothing does
// otherwise. The line that a roll leaves does not move with the next.
func TestBriefWorkMovesOneMark(t *testing.T) {
	r := newBriefRun(t, startedCall("c2"), ui.TesterOptions{Now: time.Unix(0, 0)})
	r.tt.SetFocused(false)
	r.tt.Resize(liveWidth, liveHeight)
	settle(r.tt)
	s := &liveScene{t: t, a: r.a, cv: r.cv, tt: r.tt}
	s.onlyMoves("the call of the line runs", s.beside(sampleRecaps["c2"]))
	r.playUntil(c2Done)
	s.headerRests("the call of the line ended")
	s.litBy(motionEdit)
	r.playUntil(startedCall("c4"))
	s.oneMark("the roll")
	s.onlyMoves("the next call runs", s.beside(sampleRecaps["c4"]))
}

// The chevron of brief work unfolds the lines, of which the last running one then
// moves, and folds them to the line that has a recap, which moves alone while its
// copy in the fold goes away. Calls that run out of sight in the fold bring no mark
// to the header.
func TestFoldingBriefWorkMovesOneMark(t *testing.T) {
	first := toolCase{contract.ToolBash, map[string]string{"command": "sleep 9", "tool_call_recap": "Wait a little"}, "running"}
	s := newLiveScene(t, detailBrief, first, runningCase(contract.ToolRead), runningCase(contract.ToolWebSearch))
	s.onlyMoves("folded", s.beside("Wait a little"))
	at := boxOf(t, s.tt, "for 9s")
	chevron := ui.Point{X: at.X + at.W + gapTight + foldChevronSize/2, Y: at.Y + at.H/2}
	s.litBy(motionSearch)
	s.tt.ClickAt(chevron)
	s.oneMark("unfolding")
	s.onlyMoves("unfolded", s.beside(toolKinds[contract.ToolWebSearch].does))
	s.litBy(motionBash)
	s.tt.ClickAt(chevron)
	s.oneMark("folding")
	s.onlyMoves("folded again", s.beside("Wait a little"))
	s.ends("ca")
	s.headerRests("the call of the line ended")
	if now := boxOf(t, s.tt, "for 9s"); now != at {
		t.Errorf("the time went from %v to %v as the mark of the line went out", at, now)
	}
	s.tt.ClickAt(chevron)
	settle(s.tt)
	s.onlyMoves("unfolded by the same chevron", s.beside(toolKinds[contract.ToolWebSearch].does))
}

// A text the model goes on after takes in the work over it, which folds away with
// its header still in view while the next work starts. Neither header has a mark,
// and only the next call moves.
func TestARowThatLeavesDoesNotMove(t *testing.T) {
	const bash = contract.ToolBash
	s := newLiveScene(t, detailDefault, toolCase{contract.ToolRead, map[string]string{"path": "a.md"}, "done"})
	s.hears(s.replied("m2", "I run it.", "1", bash), s.started("m2", "1", bash))
	s.ends("1")
	s.headerRests("the first work")
	leaves := s.liveRow()
	s.hears(s.replied("m3", "I run another.", "2", bash))
	if _, stays := s.cv.view.index.Peek().at[leaves]; stays || s.liveRow() == leaves {
		t.Fatalf("the row %q does not leave", leaves)
	}
	for range 6 {
		if blue := s.blue(); !s.tt.Animating() || !blue.Empty() {
			t.Errorf("the row leaves for a call that waits: blue in %v, on its way %v", blue, s.tt.Animating())
		}
		s.tt.Frame()
	}
	s.headerRests("the row left")
	s.hears(s.started("m3", "2", bash))
	settle(s.tt)
	s.onlyMoves("the next call", s.beside(toolKinds[bash].does))
}

// Dots move beside a thought that shows until it is over, and go out with nothing
// shifted. Folded away, the thought still ends the opening mark of the header.
func TestAThoughtMovesWhileItIsWritten(t *testing.T) {
	for _, detail := range []string{detailDefault, detailBrief} {
		s := newLiveScene(t, detail)
		s.onlyMoves(detail+" before the thought", s.header())
		s.hears(core.ReasoningDelta{Header: s.head(), MessageID: "m2", Text: "Which file?"})
		if s.ink(s.header()) != 0 {
			t.Errorf("%s: the opening mark stays as the thought starts", detail)
		}
		settle(s.tt)
		if detail == detailBrief {
			s.headerRests("a folded thought")
			if err := s.tt.Click(wordWorking); err != nil {
				t.Fatal(err)
			}
			settle(s.tt)
		}
		thinking, slot := boxOf(t, s.tt, "Thinking"), s.beside("Thinking")
		s.onlyMoves(detail+" thinking", slot)
		s.hears(core.ToolCallOpened{Header: s.head(), MessageID: "m2", CallID: "c", ToolID: contract.ToolRead})
		if s.ink(slot) == 0 || s.ink(s.header()) != 0 {
			t.Errorf("%s: the dots do not go out alone, under a header at rest", detail)
		}
		settle(s.tt)
		if s.ink(slot) != 0 {
			t.Errorf("%s: the dots stay beside a thought that is over", detail)
		}
		if thought := boxOf(t, s.tt, "Thought"); thought.X != thinking.X || thought.Y != thinking.Y {
			t.Errorf("%s: the line went from %v to %v", detail, thinking, thought)
		}
		s.headerRests(detail + " thought")
	}
	// A reply right after it leaves the thought on its own, with no header.
	s := newLiveScene(t, detailDefault)
	s.hears(core.ReasoningDelta{Header: s.head(), MessageID: "m2", Text: "Which file?"})
	settle(s.tt)
	s.hears(core.TextDelta{Header: s.head(), MessageID: "m2", Text: "This one."})
	slot := s.beside("Thought")
	if s.ink(slot) == 0 {
		t.Error("the dots vanish as the reply starts")
	}
	settle(s.tt)
	if s.ink(slot) != 0 {
		t.Error("the dots stay beside the thought over a reply")
	}
}

// At the opening of a Run the header moves only while it says no more than Working.
func TestTheHeaderRestsUnlessItSaysWorking(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		s.onlyMoves(detail+" working", s.header())
		s.hears(core.CompactionStarted{Header: s.head()})
		s.tt.Advance(pressTime)
		s.headerRests(detail + " compacting")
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

// The first call ends the opening mark for the rest of the Run: the gaps between
// calls, a wait for the provider, a new row of work and a message of the person on
// the way leave the header its words and its time, while a later call moves beside
// its own line. The next Run of the Session opens with the mark again.
func TestTheOpeningMarkComesOncePerRun(t *testing.T) {
	const bash, read = contract.ToolBash, contract.ToolRead
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		opening := s.header()
		s.onlyMoves(detail+" opening", opening)
		s.hears(s.replied("m2", "", "1", bash))
		s.headerRests(detail + " a call waits to run")
		s.hears(s.started("m2", "1", bash))
		settle(s.tt)
		s.onlyMoves(detail+" the first call", s.beside(toolKinds[bash].does))
		s.ends("1")
		s.headerRests(detail + " between two calls")
		if now := s.header(); now != opening {
			t.Errorf("%s: the time went with the mark, which was at %v and would be at %v", detail, opening, now)
		}
		s.hears(core.CompactionStarted{Header: s.head()})
		s.tt.Advance(pressTime)
		s.headerRests(detail + " compacting")
		s.hears(core.CompactionFailed{Header: s.head()}, core.ModelRetried{Header: s.head(), Attempt: 1, WaitMS: 43_000})
		s.headerRests(detail + " waiting for the provider")
		s.hears(core.TurnStarted{Header: s.head()})
		s.headerRests(detail + " working again")
		s.hears(s.replied("m3", "It ran.", "", ""))
		if key := s.liveRow(); key != workingKey {
			t.Fatalf("%s: the live work after a text is the row %q, want one with nothing in it", detail, key)
		}
		s.headerRests(detail + " a new row of work")
		s.hears(core.MessageCommitted{Header: s.head(), Message: models.UserMessage("Read the notes too."), Source: contract.MessageSteer})
		s.headerRests(detail + " a message on the way")
		s.hears(s.replied("m4", "", "2", read), s.started("m4", "2", read))
		settle(s.tt)
		s.onlyMoves(detail+" a later call", s.beside(toolKinds[read].does))
		s.ends("2")
		s.headerRests(detail + " after the later call")
		s.hears(s.replied("m5", "All done.", "", ""), core.RunEnded{Header: s.head(), Status: core.RunStatusCompleted})
		s.rests(detail + " the Run ended")
		s.run = "run-2"
		s.hears(core.RunStarted{Header: s.head()}, core.MessageCommitted{Header: s.head(), Message: models.UserMessage("Once more."), Source: "prompt"})
		settle(s.tt)
		s.onlyMoves(detail+" the next Run", s.header())
	}
}

// A continuation can start without a new prompt. Its first message from the
// person may arrive after a call. Neither that message nor a clock change
// starts another Run.
func TestTheOpeningMarkFollowsTheRun(t *testing.T) {
	s := newLiveScene(t, detailDefault, runningCase(contract.ToolRead))
	s.ends("ca")
	s.hears(core.RunEnded{Header: s.head(), Status: core.RunStatusCompleted})
	// The list knows another Run is in flight before its history arrives.
	s.cv.listed = func() bool { return true }
	s.cv.unread.Set("lost the stream")
	s.rests("only the list knows about the Run")
	s.cv.unread.Set("")
	s.run = "run-2"
	start := s.head()
	start.Time = start.Time.Add(time.Minute)
	s.hears(core.RunStarted{Header: start})
	settle(s.tt)
	s.onlyMoves("continuation", s.header())
	s.hears(s.replied("m2", "", "cb", contract.ToolRead), s.started("m2", "cb", contract.ToolRead))
	s.ends("cb")
	s.headerRests("after a call with an earlier timestamp")
	s.hears(core.MessageCommitted{Header: s.head(), Message: models.UserMessage("More."), Source: contract.MessageSteer})
	s.headerRests("after the first message of the continuation")
}

// A provider can omit streamed words from its final reply. The line goes,
// but the Run has already shown activity.
func TestWithdrawnTextDoesNotRestartTheMark(t *testing.T) {
	s := newLiveScene(t, detailDefault)
	history := []core.Event{
		core.RunStarted{Header: s.head()},
		s.replied("m2", "Done.", "", ""),
		core.RunEnded{Header: s.head(), Status: core.RunStatusCompleted},
	}
	s.run = "run-2"
	history = append(history, core.RunStarted{Header: s.head()})
	s.cv.startOver(history)
	settle(s.tt)
	s.onlyMoves("before the text", s.header())
	s.hears(core.TextDelta{Header: s.head(), MessageID: "m3", Text: "Checking."})
	end := s.replied("m3", "", "", "")
	s.hears(end)
	s.headerRests("after the text was withdrawn")
	// The stored history has the final reply but no transient delta.
	s.cv.startOver(append(history, end))
	s.headerRests("after reconnecting")
}

// Less motion leaves the words alone, with no mark to go out, and asks for no
// frame. A change of the setting takes hold at once.
func TestReduceMotionLeavesLiveWorkStill(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		s.tt.SetReduceMotion(true)
		s.rests(detail + " working")
		s.hears(core.ReasoningDelta{Header: s.head(), MessageID: "m1", Text: "Which file?"})
		s.rests(detail + " thinking")
		s = newLiveScene(t, detail, runningCase(contract.ToolBash))
		slot := s.beside("Running")
		s.tt.SetReduceMotion(true)
		s.rests(detail + " running a call")
		if s.ink(slot) != 0 {
			t.Errorf("%s: with less motion a running call has a mark", detail)
		}
		s.tt.SetReduceMotion(false)
		settle(s.tt)
		s.onlyMoves(detail+" with motion again", slot)
		s.tt.SetReduceMotion(true)
		s.hears(s.ended("ca"))
		if s.ink(slot) != 0 || s.ink(s.header()) != 0 {
			t.Errorf("%s: with less motion an ended call has a mark to go out", detail)
		}
		s.rests(detail + " after a call")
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
// that of the last call at the end of long work, and that of the header under a long
// message at the opening of a Run. Long work with no call running draws nothing at
// either end.
func TestAMarkOutOfViewDrawsNothing(t *testing.T) {
	long := func(state string) *liveScene {
		calls := make([]toolCase, 26)
		for i := range calls {
			calls[i] = runningCase(contract.ToolWebSearch)
			calls[i].state = state
		}
		return newLiveScene(t, detailDefault, calls...)
	}
	opening := newLiveScene(t, detailDefault)
	opening.hears(core.MessageCommitted{Header: opening.head(), Message: models.UserMessage(strings.Repeat("One more line.\n", 60)), Source: contract.MessageSteer})
	for _, c := range []struct {
		when  string
		s     *liveScene
		atEnd bool
	}{{"calls that run", long("running"), true}, {"calls that are done", long("done"), false}, {"the opening of a Run", opening, true}} {
		view := c.s.cv.view
		last := len(view.index.Peek().messages) - 1
		for _, edge := range []style.Alignment{style.End, style.Start, style.End, style.Start} {
			view.list.ScrollTo(last, edge)
			settle(c.s.tt)
			before := c.s.tt.Stats()
			c.s.tt.Advance(time.Second)
			if n := c.s.tt.Stats().Frames - before.Frames; (n > 0) != (c.atEnd && edge == style.End) {
				t.Errorf("%s, scrolled to %v: %d frames in a second, a mark at the end is %v", c.when, edge, n, c.atEnd)
			}
		}
	}
}

// A mark that goes out where the person scrolled away from it draws nothing.
func TestAMarkGoesOutOfViewUnseen(t *testing.T) {
	calls := make([]toolCase, 26)
	for i := range calls {
		calls[i] = runningCase(contract.ToolWebSearch)
	}
	s := newLiveScene(t, detailDefault, calls...)
	s.tt.Scroll(ui.Point{X: liveWidth / 2, Y: liveHeight / 2}, 0, -liveHeight/3)
	settle(s.tt)
	ends := make([]core.Event, len(calls))
	for i := range ends {
		ends[i] = s.ended("c" + string(rune('a'+i)))
	}
	s.hears(ends...)
	before := s.tt.Stats()
	s.tt.Advance(markFade / 2)
	if n := s.tt.Stats().Frames - before.Frames; n != 0 || s.cv.view.fading.Peek() == (fadingMark{}) {
		t.Errorf("a mark that goes out of view drew %d frames", n)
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
