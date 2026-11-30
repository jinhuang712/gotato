package window

import (
	"bufio"
	"bytes"
	"log"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// The toolkit counts frames only with MYGO_FRAME_STATS set as its package
// starts, which logs every frame of every tester after it. So a test that
// counts frames runs itself again in a child process with it set, and
// counts the lines the child logs between two marks.
const (
	framesChildEnv = "GOTATO_FRAMES_CHILD"
	framesStatsEnv = "MYGO_FRAME_STATS"
	framesFrom     = "gotato-frames: from"
	framesTo       = "gotato-frames: to"
	framesLine     = "mygo: frame "
)

// framesInChild runs the calling test again in a child process that logs
// every frame, and returns how many frames the child drew between its two
// marks (markFrames), with true. In the child it returns false at once, and
// the test goes on to draw and mark.
func framesInChild(t *testing.T) (int, bool) {
	t.Helper()
	if os.Getenv(framesChildEnv) == t.Name() {
		return 0, false
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), framesChildEnv+"="+t.Name(), framesStatsEnv+"=all")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the child that counts frames failed: %v\n%s", err, out)
	}
	frames, counting, marked := 0, false, false
	for sc := bufio.NewScanner(bytes.NewReader(out)); sc.Scan(); {
		switch line := sc.Text(); {
		case strings.Contains(line, framesFrom):
			counting = true
		case strings.Contains(line, framesTo):
			counting, marked = false, true
		case counting && strings.Contains(line, framesLine):
			frames++
		}
	}
	if !marked {
		t.Fatalf("the child marked no frames:\n%s", out)
	}
	return frames, true
}

// markFrames marks the frames fn draws, for the parent to count.
func markFrames(fn func()) {
	log.Print(framesFrom)
	fn()
	log.Print(framesTo)
}

// waitingRun is the sample conversation with a Run that started and has
// done nothing since, drawn offscreen with the App's clock moving with the
// tester's, and the animation of the start over. builds counts the builds
// of the view.
func waitingRun(t *testing.T, builds *int) *ui.Tester {
	t.Helper()
	a, cv := sampleConversation(t, func(e gotato.Event) bool {
		_, ok := e.(gotato.RunStarted)
		return ok
	})
	if !cv.state.Run().Running {
		t.Fatal("the sample's Run does not go")
	}
	base := a.cfg.Now()
	tt := ui.NewTesterWith(func(c *ui.Context) {
		*builds++
		a.View(c)
	}, snapWidth, snapHeight, ui.TesterOptions{})
	start := tt.Now()
	a.cfg.Now = func() time.Time { return base.Add(tt.Now().Sub(start)) }
	tt.Advance(measureRunStart)
	if _, ok := tt.Find("Working"); !ok {
		t.Fatalf("the window does not show the live line: %q", tt.Texts())
	}
	return tt
}

// waitingFrames is the most frames 10 seconds of a waiting Run may draw:
// the pulse's, the seconds', and the composer's caret's.
const waitingFrames = 150

// A Run that goes with nothing arriving draws few frames: its pulse is slow
// and needs no more than a few a second.
func TestAWaitingRunDrawsFewFrames(t *testing.T) {
	if frames, parent := framesInChild(t); parent {
		t.Logf("10 s of a waiting Run drew %d frames", frames)
		if frames > waitingFrames {
			t.Errorf("10 s of a waiting Run drew %d frames, more than %d", frames, waitingFrames)
		}
		return
	}
	builds := 0
	tt := waitingRun(t, &builds)
	markFrames(func() { tt.Advance(measureIdle) })
}

// waitingBuilds is the most builds 10 seconds of a waiting Run may take
// with the window away from the keyboard: one for each second the live line
// writes, and one for a second that rounds.
const waitingBuilds = 11

// A waiting Run builds the view only for the seconds it shows.
func TestAWaitingRunBuildsOnlyForItsSeconds(t *testing.T) {
	builds := 0
	tt := waitingRun(t, &builds)
	tt.SetFocused(false)
	before := builds
	tt.Advance(measureIdle)
	if n := builds - before; n > waitingBuilds {
		t.Errorf("10 s of a waiting Run built the view %d times, more than %d", n, waitingBuilds)
	}
}

// caretBlink is how long the toolkit's caret shows and hides in a blink.
// Each blink builds the whole view: the toolkit's text area asks for its
// next blink with the Context's After, not the Painter's.
const caretBlink = 530 * time.Millisecond

// An idle window builds the view for nothing but its caret's blink: not at
// all without the keyboard, and once a blink with it.
func TestAnIdleWindowBuildsOnlyForTheCaret(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	builds := 0
	tt := ui.NewTesterWith(func(c *ui.Context) {
		builds++
		a.View(c)
	}, snapWidth, snapHeight, ui.TesterOptions{})
	tt.Advance(snapSettle)
	before := builds
	tt.Advance(measureIdle)
	if n, most := builds-before, int(measureIdle/caretBlink)+1; n > most {
		t.Errorf("10 idle seconds with the keyboard built the view %d times, more than the caret's %d blinks", n, most)
	}
	tt.SetFocused(false)
	before = builds
	tt.Advance(measureIdle)
	if n := builds - before; n != 0 {
		t.Errorf("10 idle seconds without the keyboard built the view %d times", n)
	}
}

// idleSidebar is the sample conversation drawn offscreen without the
// keyboard, with the App's clock moving with the tester's and the sidebar
// holding sessions, their times taken as against fixedNow. builds counts
// the builds of the view.
func idleSidebar(t *testing.T, sessions []contract.SessionInfo, builds *int) *ui.Tester {
	t.Helper()
	a, _ := sampleConversation(t, nil)
	base := a.cfg.Now()
	a.sessions = sessions
	for i := range a.sessions {
		a.sessions[i].UpdatedAt = base.Add(a.sessions[i].UpdatedAt.Sub(fixedNow))
	}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		*builds++
		a.View(c)
	}, snapWidth, snapHeight, ui.TesterOptions{})
	start := tt.Now()
	a.cfg.Now = func() time.Time { return base.Add(tt.Now().Sub(start)) }
	tt.SetFocused(false)
	tt.Advance(snapSettle)
	return tt
}

// The ages in the sidebar follow the clock while the window is idle: a
// minute builds the view once, for the age that changed, and a sidebar with
// no age under an hour builds nothing.
func TestTheSidebarAgesFollowTheClock(t *testing.T) {
	now := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	builds := 0
	tt := idleSidebar(t, []contract.SessionInfo{
		{ID: "s2", Title: "Fix Enter", UpdatedAt: now(0)},
		{ID: "s3", Title: "Measure", UpdatedAt: now(2 * time.Hour)},
	}, &builds)
	if _, ok := tt.Find("now"); !ok {
		t.Fatalf("the new row does not say now: %q", tt.Texts())
	}
	before := builds
	tt.Advance(time.Minute)
	if n := builds - before; n > 1 {
		t.Errorf("an idle minute built the view %d times, more than once", n)
	}
	if _, ok := tt.Find("1m"); !ok {
		t.Errorf("the row's age stood still after a minute: %q", tt.Texts())
	}
	old := 0
	tt = idleSidebar(t, []contract.SessionInfo{{ID: "s3", Title: "Measure", UpdatedAt: now(2 * time.Hour)}}, &old)
	before = old
	tt.Advance(time.Minute)
	if n := old - before; n != 0 {
		t.Errorf("an idle minute with no age under an hour built the view %d times", n)
	}
}
