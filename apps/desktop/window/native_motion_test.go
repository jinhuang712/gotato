package window

import (
	"maps"
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// nativeSteps is how many poses of a motion a test looks at.
const nativeSteps = 500

// posed is where a motion has the squares at a step of its period.
func posed(m *markMotion, step int) squares {
	q := restingSquares
	m.pose(float64(step)/nativeSteps, &q)
	return q
}

// Each of these built-in tools uses its name when no recap is available.
// Only the inspection cards still use the shared plug.
func TestEveryNativeToolHasItsMotion(t *testing.T) {
	ids := []string{contract.ToolSpawn, contract.ToolSend, contract.ToolPeek, contract.ToolControl, models.PickToolName, ref.ReadResult, ref.ReadSegment}
	if len(nativeMotions) != len(ids) {
		t.Errorf("%d native motions, want one for each of %q", len(nativeMotions), ids)
	}
	for _, id := range ids {
		kind, known := toolKindOf(id)
		s := newLiveScene(t, detailDefault, runningCase(id))
		s.onlyMoves(id, s.beside(kind.does))
		s.ends("ca")
		if s.ink(s.beside(kind.did)) != 0 {
			t.Errorf("%s left a mark in history", id)
		}
		if kind.motion == nil || kind.motion == motionWorking || kind.motion != nativeMotions[id] {
			t.Errorf("the tool %q does not have its own motion", id)
		}
		if name := toolName(id); !known || kind.word != name || kind.mark != iconToolOther || kind.did != name || kind.does != name {
			t.Errorf("the tool %q is %+v, known %v, want the plug and the name %q", id, kind, known, name)
		}
	}
}

// A tool that is not a built-in one moves as a Run that works does, even when a
// part of its ID is that of a built-in one.
func TestOtherToolsMoveAsWorkDoes(t *testing.T) {
	for _, id := range []string{"", "weather_lookup", "github__getPR", "github.send", "Spawn", models.CallToolName} {
		if kind, known := toolKindOf(id); known || kind.motion != motionWorking {
			t.Errorf("the tool %q is known (%v) or does not move as work does", id, known)
		}
	}
}

// The squares of a native motion stay in the slot and apart from each other, one
// of them lights up, and the motion starts and ends exactly at rest.
func TestNativeMotionsKeepTheirSquaresApart(t *testing.T) {
	const leastGap = 0.5
	for id, m := range nativeMotions {
		if m.period < 1800*time.Millisecond || m.period > 2200*time.Millisecond {
			t.Errorf("%s takes %v, want 1.8s to 2.2s", id, m.period)
		}
		if first, last := posed(m, 0), posed(m, nativeSteps); first != restingSquares || last != restingSquares {
			t.Errorf("%s goes from %+v to %+v, want both at rest", id, first, last)
		}
		blue := 0.0
		for step := range nativeSteps {
			q := posed(m, step)
			for i, sq := range q {
				blue = max(blue, sq.blue)
				if half := sq.side / 2; sq.side <= 0 || min(sq.x, sq.y) < half || max(sq.x, sq.y)+half > toolIconSize {
					t.Fatalf("%s at %d/%d has the square %+v outside of its slot", id, step, nativeSteps, sq)
				}
				for _, other := range q[i+1:] {
					if gap := max(math.Abs(sq.x-other.x), math.Abs(sq.y-other.y)) - (sq.side+other.side)/2; gap < leastGap {
						t.Fatalf("%s at %d/%d has %+v and %+v %.2f apart, want %v", id, step, nativeSteps, sq, other, gap, leastGap)
					}
				}
			}
		}
		if blue < 0.99 {
			t.Errorf("%s lights up to %.2f, want all of the blue", id, blue)
		}
	}
}

// No native motion looks like another one or like that of a tool with words, at
// whatever pace: one of the two has a pose that the other never comes near. The
// squares of motionWorking rest, so each native motion also moves far enough to see.
func TestNativeMotionsAreDistinct(t *testing.T) {
	const farEnough = 1.0
	all := map[string]*markMotion{"working": motionWorking}
	for id, kind := range toolKinds {
		all[id] = kind.motion
	}
	maps.Copy(all, nativeMotions)
	for id, m := range nativeMotions {
		for other, o := range all {
			if other == id {
				continue
			}
			if far := max(strays(m, o), strays(o, m)); far < farEnough {
				t.Errorf("%s and %s come within %.2f points of each other, want %v", id, other, far, farEnough)
			}
		}
	}
}

// strays is how far the pose of m that is the least like any of o is from the
// closest one of o, in points.
func strays(m, o *markMotion) float64 {
	const stride = 10
	far := 0.0
	for step := 0; step < nativeSteps; step += stride {
		q, near := posed(m, step), math.Inf(1)
		for at := 0; at < nativeSteps; at += stride {
			p, off := posed(o, at), 0.0
			for i := range q {
				off = max(off, math.Abs(q[i].x-p[i].x), math.Abs(q[i].y-p[i].y), math.Abs(q[i].side-p[i].side))
			}
			near = min(near, off)
		}
		far = max(far, near)
	}
	return far
}
