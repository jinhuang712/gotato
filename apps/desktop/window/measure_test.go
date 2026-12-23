package window

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The measures run only when measureEnv is set, and write what they took
// to the directory measureOutEnv names, when it is set.
const (
	measureEnv    = "GOTATO_MEASURE"
	measureOutEnv = "GOTATO_MEASURE_OUT"
)

// The shape of the measured conversation and of what is done to it.
const (
	// measureRuns is how many Runs the long conversation holds: each is one
	// message of the person and one reply, so twice as many messages.
	measureRuns = 500
	// measureDeltas is how many pieces the streaming reply arrives in.
	measureDeltas = 200
	// measureScrollStep is how far one scroll step moves, in DIPs, and
	// measureScrollMax the most steps taken before the start is reached.
	measureScrollStep = 300
	measureScrollMax  = 5000
	// measureIdle is how long the idle window is watched.
	measureIdle = 10 * time.Second
	// measureRunStart is how long a started Run is left to animate before
	// its frames are counted.
	measureRunStart = 2 * time.Second
	// p95 is the percentile reported beside the median.
	p95 = 0.95
)

// measure is one number the measuring tests take.
type measure struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	How   string  `json:"how"`
}

// skipUnlessMeasuring skips a measuring test in an ordinary run.
func skipUnlessMeasuring(t *testing.T) {
	t.Helper()
	if os.Getenv(measureEnv) == "" {
		t.Skip("set " + measureEnv + "=1 to measure")
	}
}

// writeMeasures logs the measures and writes them as name.json to the
// directory measureOutEnv names.
func writeMeasures(t *testing.T, name string, ms []measure) {
	t.Helper()
	for _, m := range ms {
		t.Logf("%s: %.3f %s (%s)", m.Name, m.Value, m.Unit, m.How)
	}
	dir := os.Getenv(measureOutEnv)
	if dir == "" {
		return
	}
	data, err := json.MarshalIndent(ms, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// quantile is the q-quantile of the samples, by the nearest rank.
func quantile(samples []float64, q float64) float64 {
	s := slices.Clone(samples)
	slices.Sort(s)
	i := int(q*float64(len(s))+0.5) - 1
	return s[min(max(i, 0), len(s)-1)]
}

// ms is a duration in milliseconds.
func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// longEvents runs a real Session with a fake model through measureRuns
// prompts and one more whose reply streams in measureDeltas pieces, and
// returns the Events of the long conversation and those of the last Run.
func longEvents(t *testing.T) (history, last []core.Event) {
	t.Helper()
	ctx := context.Background()
	scripts := make([]testkit.Script, 0, measureRuns+1)
	for i := range measureRuns {
		scripts = append(scripts, testkit.Text(fmt.Sprintf("Reply %d.\n\n%s", i, sampleReply)))
	}
	stream := testkit.Script{}
	for i := range measureDeltas {
		stream = append(stream, models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: fmt.Sprintf("word %d of the reply, ", i)})
	}
	scripts = append(scripts, append(stream, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}))
	session, err := core.NewSession(ctx, core.WithModel(testkit.NewFakeModel(scripts...)))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	for i := range measureRuns + 1 {
		if i == measureRuns {
			history = recorder.Events()
		}
		if _, err := session.Prompt(ctx, models.UserMessage(fmt.Sprintf("Question %d: what changed in the window?", i))); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return history, recorder.Events()[len(history):]
}

// longWindow is an App showing the long conversation offscreen, at the
// size and scale of the real window.
type longWindow struct {
	app *App
	cv  *conversation
	tt  *ui.Tester
}

// newLongWindow opens the long conversation in an App drawn offscreen, on
// the tester's clock, which moves only as the measure moves it, as a
// window's moves with the time.
func newLongWindow(history []core.Event) *longWindow {
	w := &longWindow{app: sampleApp(), cv: newConversation("s1", func() {})}
	for _, e := range history {
		w.cv.live.Peek().Apply(e)
	}
	w.app.convs.byID["s1"] = w.cv
	w.app.convs.selected.Set("s1")
	w.setRunning(false)
	w.tt = ui.NewTesterWith(onTesterClock(w.app), snapWidth, snapHeight, ui.TesterOptions{Dark: true})
	w.tt.SetScale(snapScale)
	w.tt.Advance(snapSettle)
	return w
}

// setRunning marks whether a Run of the long conversation goes in the
// sidebar's list.
func (w *longWindow) setRunning(running bool) {
	sessions := slices.Clone(w.app.convs.sessions.Peek())
	sessions[0].Running = running
	w.app.convs.sessions.hear(sessions)
}

// apply folds one Event into the long conversation, as the window does.
func (w *longWindow) apply(e core.Event) {
	w.cv.live.Peek().Apply(e)
	w.cv.live.Notify()
}

// frameNote says what an offscreen frame's time is and is not.
const frameNote = "offscreen CPU cost (ui.Tester, CPU rasterizer, 1180x780 DIPs at scale 2) of the bindings, layout and painting of a frame; " +
	"not the interval between frames on a screen"

// samples are the times of the calls a measure timed, each of which ends
// in one frame of the tester, and the toolkit's counts of the work of
// their frames.
type samples struct {
	calls []float64
	work  ui.Stats
}

// timed runs fn, which ends in a frame of the window, on the real clock,
// and adds the work of its frames.
func (w *longWindow) timed(s *samples, fn func()) {
	before := w.tt.Stats()
	start := time.Now()
	fn()
	s.calls = append(s.calls, ms(time.Since(start)))
	after := w.tt.Stats()
	s.work.Frames += after.Frames - before.Frames
	s.work.Made += after.Made - before.Made
	s.work.Bindings += after.Bindings - before.Bindings
}

// report gives the median and the 95th percentile of the calls, as the
// frame and as the whole call, under the ID and the name given.
func (s *samples) report(id, name, call, how string) []measure {
	n := float64(len(s.calls))
	how = fmt.Sprintf("%s; each %s runs one frame of the tester, so the frame is the whole call; "+
		"per %s on average, %.1f frames did work, %.1f elements were made and %.1f bindings ran (ui.Tester.Stats); %s",
		how, call, call, float64(s.work.Frames)/n, float64(s.work.Made)/n, float64(s.work.Bindings)/n, frameNote)
	return []measure{
		{ID: id + "_frame_p50", Name: name + ", frame, median", Value: quantile(s.calls, 0.5), Unit: "ms", How: how},
		{ID: id + "_frame_p95", Name: name + ", frame, p95", Value: quantile(s.calls, p95), Unit: "ms", How: how},
		{ID: id + "_call_p50", Name: name + ", whole " + call + ", median", Value: quantile(s.calls, 0.5), Unit: "ms", How: how},
		{ID: id + "_call_p95", Name: name + ", whole " + call + ", p95", Value: quantile(s.calls, p95), Unit: "ms", How: how},
	}
}

// M5: the time of each frame while a reply streams into a conversation of
// a thousand messages.
func TestMeasureFramesWhileAReplyStreams(t *testing.T) {
	skipUnlessMeasuring(t)
	history, last := longEvents(t)
	w := newLongWindow(history)
	w.setRunning(true)
	var s samples
	for _, e := range last {
		w.apply(e)
		if d, ok := e.(core.TextDelta); ok && d.Text != "" {
			w.timed(&s, w.tt.Frame)
		}
	}
	if len(s.calls) != measureDeltas || !strings.Contains(strings.Join(w.tt.Texts(), " "), "word 199") {
		t.Fatalf("%d pieces streamed and the window shows %q", len(s.calls), w.tt.Texts())
	}
	how := fmt.Sprintf("%d messages (%d Runs of a real Session with a fake model); %d text deltas applied, each followed by one timed tt.Frame()",
		2*measureRuns, measureRuns, measureDeltas)
	writeMeasures(t, "stream", s.report("m5_stream", "Frame while a reply streams (M5)", "tt.Frame()", how))
}

// M6: the time of each frame while the long conversation scrolls from its
// end to its start.
func TestMeasureFramesWhileAConversationScrolls(t *testing.T) {
	skipUnlessMeasuring(t)
	history, _ := longEvents(t)
	w := newLongWindow(history)
	if w.cv.view == nil || !w.cv.view.list.AtEnd() {
		t.Fatal("the conversation does not open at its end")
	}
	x, y := float32(sidebarWidth+(snapWidth-sidebarWidth)/2), float32(snapHeight/2)
	var s samples
	for range measureScrollMax {
		if first, _ := w.cv.view.list.Visible(); first == 0 {
			break
		}
		w.timed(&s, func() { w.tt.Scroll(ui.Point{X: x, Y: y}, 0, -measureScrollStep) })
	}
	if first, _ := w.cv.view.list.Visible(); first != 0 {
		t.Fatalf("after %d steps the first row in view is %d", len(s.calls), first)
	}
	how := fmt.Sprintf("%d messages; tt.Scroll by %d DIPs (a touchpad scroll, at once) from the end to the start, %d steps",
		2*measureRuns, measureScrollStep, len(s.calls))
	writeMeasures(t, "scroll", s.report("m6_scroll", "Frame while a conversation scrolls (M6)", "scroll step", how))
}

// idleFrames advances the window's clock by measureIdle, running the
// frames due on the way at their times as a window draws them, and returns
// the toolkit's counts of their work: the frames that laid out or painted
// something, a pulse painted at a timer's time among them, and the
// bindings they ran.
func (w *longWindow) idleFrames() (frames, bindings int) {
	before := w.tt.Stats()
	w.tt.Advance(measureIdle)
	after := w.tt.Stats()
	return after.Frames - before.Frames, after.Bindings - before.Bindings
}

// Frames an idle window draws: none with nothing going on, and the live
// line's while a Run goes with nothing arriving.
func TestMeasureFramesOfAnIdleWindow(t *testing.T) {
	skipUnlessMeasuring(t)
	history, last := longEvents(t)
	w := newLongWindow(history)
	idleFrames, idleBindings := w.idleFrames()
	w.tt.SetFocused(false)
	awayFrames, awayBindings := w.idleFrames()
	w.tt.SetFocused(true)
	w.setRunning(true)
	w.apply(last[0])
	if _, ok := last[0].(core.RunStarted); !ok || !w.cv.live.Peek().Run().Running {
		t.Fatalf("the last Run starts with %T", last[0])
	}
	w.tt.Frame()
	// The window animates for a moment as the Run starts; what is counted
	// is the Run going on after it.
	w.tt.Advance(measureRunStart)
	runFrames, runBindings := w.idleFrames()
	how := fmt.Sprintf("the %d-message conversation, no input; the tester's clock advanced %v, running the frames due on the way, "+
		"counting the frames that laid out or painted something and the bindings they ran (ui.Tester.Stats)", 2*measureRuns, measureIdle)
	away := how + "; the window without the keyboard (SetFocused(false)), so the composer's caret does not blink"
	running := how + "; a RunStarted applied and nothing after it, counted from 2 s after it, once the start's animation ended; " +
		"the pulse's frames, painted at a timer's time, are counted"
	writeMeasures(t, "idle", []measure{
		{ID: "idle_frames", Name: "Frames of an idle window in 10 s", Value: float64(idleFrames), Unit: "frames", How: how},
		{ID: "idle_bindings", Name: "Bindings run in an idle window in 10 s", Value: float64(idleBindings), Unit: "bindings", How: how},
		{ID: "idle_unfocused_frames", Name: "Frames of an idle window without the keyboard in 10 s", Value: float64(awayFrames), Unit: "frames", How: away},
		{ID: "idle_unfocused_bindings", Name: "Bindings run in an idle window without the keyboard in 10 s", Value: float64(awayBindings), Unit: "bindings", How: away},
		{ID: "running_frames", Name: "Frames in 10 s while a Run goes with nothing arriving", Value: float64(runFrames), Unit: "frames", How: running},
		{ID: "running_bindings", Name: "Bindings run in 10 s while a Run goes with nothing arriving", Value: float64(runBindings), Unit: "bindings", How: running},
	})
}
