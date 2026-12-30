package window

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

const compactingWords = "Compacting context"

// compactionEnds are the Events of a compaction that ends, with the Recap of what
// it closed, if any.
func (s *liveScene) compactionEnds(recap string) []core.Event {
	closed := core.SegmentClosed{Header: s.head(), Segment: core.Segment{Number: 1, Recap: recap}}
	return []core.Event{closed, core.CompactionEnded{Header: s.head(), Compaction: &core.Compaction{Segment: 1, TokensBefore: 86_420, TokensAfter: 12_560}}}
}

// edge is what the window shows in a strip at the start of the reading column,
// which holds the hairline of a compaction and the words of the lines around it.
func (s *liveScene) edge() []byte {
	s.t.Helper()
	const wide = 60
	return bytes.Clone(s.look(ui.Rect{X: dockPad, W: wide, H: liveHeight}).Pix)
}

// compactionMark is the slot of the mark of the compaction in flight.
func (s *liveScene) compactionMark() ui.Rect {
	s.t.Helper()
	at := boxOf(s.t, s.tt, compactingWords)
	return ui.Rect{X: at.X - pressGap - pressSlot, Y: at.Y + (at.H-pressSlot)/2, W: pressSlot, H: pressSlot}
}

// A compaction in flight stands where the one it ends as will: at every level, at
// the opening of a Run, after a call and between two Runs, with a Recap and
// without one. Nothing around it moves as it ends.
func TestACompactionEndsWhereItBegan(t *testing.T) {
	stages := map[string]func(*liveScene){
		"opening": func(*liveScene) {},
		"after a call": func(s *liveScene) {
			s.hears(s.replied("m2", "", "1", contract.ToolRead), s.started("m2", "1", contract.ToolRead))
			s.ends("1")
		},
		"after a text": func(s *liveScene) { s.hears(s.replied("m2", "I looked.", "", "")) },
		"between Runs": func(s *liveScene) {
			s.hears(s.replied("m2", "All done.", "", ""), core.RunEnded{Header: s.head(), Status: core.RunStatusCompleted})
		},
	}
	for _, detail := range []string{detailBrief, detailDefault, detailVerbose} {
		for stage, reach := range stages {
			for _, recap := range []string{"", "What was said."} {
				when := strings.Join([]string{detail, stage, recap}, ", ")
				s := newLiveScene(t, detail)
				reach(s)
				settle(s.tt)
				s.hears(core.CompactionStarted{Header: s.head()})
				s.tt.Advance(pressTime)
				settle(s.tt)
				if !s.tt.HasExactText(compactingWords) || s.tt.HasText(wordCompacting+" ·") {
					t.Fatalf("%s: the window says %q", when, s.tt.Texts())
				}
				line, before := boxOf(t, s.tt, compactingWords), s.edge()
				s.hears(s.compactionEnds(recap)...)
				const done = "Context compacted, 86k to 13k tokens"
				if !s.tt.HasExactText(done) || s.tt.HasExactText(compactingWords) {
					t.Fatalf("%s: the window says %q", when, s.tt.Texts())
				}
				// The first frame and the last one, so that nothing slides either.
				for range 2 {
					now := boxOf(t, s.tt, done)
					if far := math.Abs(float64(line.Y + line.H/2 - now.Y - now.H/2)); far > 0.5 {
						t.Errorf("%s: the words went %v points up or down", when, far)
					}
					if !bytes.Equal(before, s.edge()) {
						t.Errorf("%s: what stands beside the words moved", when)
					}
					settle(s.tt)
				}
			}
		}
	}
}

// Right under the header of live work the rule of a compaction is the only one, in
// flight and after.
func TestACompactionUnderTheHeaderIsTheOnlyRule(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		// The end of the column, where no word reaches: every inked row is a rule.
		rules := func() (n int) {
			strip := s.look(ui.Rect{X: liveWidth - dockPad - 4, Y: boxOf(t, s.tt, wordWorking).Y, W: 1, H: 2 * toolRow})
			for y := range strip.Rect.Dy() {
				if y > 0 && strip.Pix[y*strip.Stride] != strip.Pix[0] && strip.Pix[(y-1)*strip.Stride] == strip.Pix[0] {
					n++
				}
			}
			return n
		}
		s.hears(core.CompactionStarted{Header: s.head()})
		settle(s.tt)
		if n := rules(); n != 1 {
			t.Errorf("%s: %d rules in flight, want 1", detail, n)
		}
		s.hears(s.compactionEnds("")...)
		settle(s.tt)
		if n := rules(); n != 1 {
			t.Errorf("%s: %d rules after, want 1", detail, n)
		}
	}
}

// A compaction that fails, or whose Run is stopped, leaves the window as it was.
func TestACompactionThatFailsLeavesNothing(t *testing.T) {
	for _, detail := range []string{detailBrief, detailDefault} {
		s := newLiveScene(t, detail)
		s.hears(s.replied("m2", "", "1", contract.ToolRead), s.started("m2", "1", contract.ToolRead))
		s.ends("1")
		texts, before := s.tt.Texts(), s.edge()
		s.hears(core.CompactionStarted{Header: s.head()})
		s.tt.Advance(time.Second)
		s.hears(core.CompactionFailed{Header: s.head()})
		s.rests(detail + " failed")
		if now := s.tt.Texts(); !slices.Equal(texts, now) || !bytes.Equal(before, s.edge()) {
			t.Errorf("%s: a compaction that failed left %q, want %q", detail, now, texts)
		}
		s.hears(core.CompactionStarted{Header: s.head()}, core.RunEnded{Header: s.head(), Status: core.RunStatusCanceled})
		s.rests(detail + " stopped")
		if s.tt.HasText(compactingWords) || s.tt.HasText("Context compacted") {
			t.Errorf("%s: a compaction that was stopped left %q", detail, s.tt.Texts())
		}
	}
}

// The mark moves once, alone, and then holds without a frame for as long as the
// compaction takes. Shown again, it does not move again.
func TestTheCompactionMarkMovesOnce(t *testing.T) {
	s := newLiveScene(t, detailDefault)
	s.hears(core.CompactionStarted{Header: s.head()})
	s.onlyMovesIn("compacting", s.compactionMark(), pressSlot)
	s.tt.Advance(pressTime)
	s.rests("pressed together")
	held := s.look(s.compactionMark())
	for _, id := range []string{"", "s1"} {
		s.a.convs.selected.Set(id)
		settle(s.tt)
	}
	if again := s.look(s.compactionMark()); !bytes.Equal(held.Pix, again.Pix) {
		t.Error("the mark starts over as the conversation shows again")
	}
	s.rests("shown again")
}

// With less motion the mark is still from the first frame on.
func TestTheCompactionMarkWithLessMotion(t *testing.T) {
	s := newLiveScene(t, detailDefault)
	s.tt.SetReduceMotion(true)
	settle(s.tt)
	s.hears(core.CompactionStarted{Header: s.head()})
	first := s.look(s.compactionMark())
	s.rests("less motion")
	if !bytes.Equal(first.Pix, s.look(s.compactionMark()).Pix) || s.ink(s.compactionMark()) == 0 {
		t.Error("the mark does not stand still at once")
	}
}

// The pairs end as four squares of which the last is blue, and as they meet no
// square grows stronger than one alone.
func TestPressSquares(t *testing.T) {
	first, last := pressSquares(0), pressSquares(pressDone)
	for i := 0; i < len(last); i += 2 {
		a, b := last[i], last[i+1]
		if a != b || first[i].x >= first[i+1].x || first[i].y != a.y {
			t.Errorf("pair %d goes from %v and %v to %v and %v", i/2, first[i], first[i+1], a, b)
		}
		if ink := 1 - (1-a.ink)*(1-b.ink); math.Abs(ink-pressInk) > 1e-9 {
			t.Errorf("pair %d ends with an ink of %v, want %v", i/2, ink, pressInk)
		}
		if blue := a.blue > 0; blue != (i == len(last)-2) {
			t.Errorf("pair %d has %v of the blue, want it on the last alone", i/2, a.blue)
		}
	}
}

// The history of a conversation whose follow was lost tells of no compaction
// between two Runs, since nothing would end it.
func TestALostFollowShowsNoCompactionBetweenRuns(t *testing.T) {
	cv := newConversation("s1", func() {})
	cv.state().Apply(core.CompactionStarted{})
	if n := len(cv.withCompacting(nil, timeline.Run{})); n != 1 {
		t.Errorf("a followed conversation shows %d compactions, want 1", n)
	}
	cv.unread.Set("lost the stream")
	if n := len(cv.withCompacting(nil, timeline.Run{})); n != 0 {
		t.Errorf("a lost one shows %d compactions, want none", n)
	}
}
