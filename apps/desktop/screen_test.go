package desktop_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// The screen test opens the real window on the screen of the machine, so it
// runs only when screenEnv is set, with the maintainer's leave, and never in
// the ordinary checks. It costs nothing: its model is the fake provider.
const (
	screenEnv = "GOTATO_SCREEN"
	// screenHomeEnv names a directory for TestScreenSeedsAHome to make a
	// home of.
	screenHomeEnv = "GOTATO_SCREEN_HOME"
	// The provider, the model and the key variable the test's models file
	// names, and the title of its conversation.
	screenProvider    = "screen"
	screenModel       = "paced"
	screenKeyVariable = "SCREEN_KEY"
	screenTitle       = "Frame probe"
	// screenPrompts is how many prompts the conversation holds before the
	// window opens: two Messages each.
	screenPrompts = 500
	// screenWindowTokens is the context window the fake provider and the models
	// file state, in tokens: past what the conversation grows to, so that it
	// is never compacted.
	screenWindowTokens = 2_000_000
	// screenPace is the wait after each event of the reply that streams, and
	// screenReplyBodies how many times the reply repeats its bodies.
	screenPace        = 10 * time.Millisecond
	screenReplyBodies = 8
	// A wheel event of screenWheelStep DIPs is sent every screenWheelEvery,
	// and the pass ends once no frame came for screenWheelQuiet.
	screenWheelEvery = 8 * time.Millisecond
	screenWheelStep  = 80
	// screenWheelAcross is how far across the window's content the wheel
	// turns: over the conversation, right of the sidebar.
	screenWheelAcross = 0.6
	screenWheelQuiet  = 400 * time.Millisecond
	// screenWait is the longest one step may take, screenIdle the longest the
	// window is given to settle, and screenPoll how often a step looks again.
	screenWait = 90 * time.Second
	screenIdle = 5 * time.Second
	screenPoll = 50 * time.Millisecond
	// screenDrain is how long the reader of the window's log is given to
	// read the last frames of a pass.
	screenDrain = 200 * time.Millisecond
	// screenStamp is how a build with the e2e tag stamps a line of its log.
	screenStamp = "2006/01/02 15:04:05.000000"
	// screenNotShown is what a frame's line says when no screen showed it.
	screenNotShown = "not shown"
	// The two percentiles the test reports.
	screenMedian = 0.5
	screenP95    = 0.95
)

// screenBodies are the bodies the Messages of the conversation cycle
// through: a line, a paragraph, a list and a code block.
var screenBodies = []string{
	"Where does the window keep its preferences?",
	"The window draws a frame only when something changed. A reply that streams changes the last Message many times a second, " +
		"and a long conversation above it must not be laid out again for each of them, **whatever its length**.",
	"Three things to check:\n\n- the text appears evenly\n- the view follows the end\n- a scroll up stops the following",
	"```go\nfunc percentile(samples []float64, p float64) float64 {\n\ts := slices.Clone(samples)\n\tslices.Sort(s)\n\treturn s[int(math.Ceil(p*float64(len(s))))-1]\n}\n```",
}

// screenMark is the first line of the i-th prompt, by which the test finds
// it in the window.
func screenMark(i int) string { return fmt.Sprintf("Message %d of the frame probe.", i) }

// screenText is the i-th prompt of the conversation.
func screenText(i int) string {
	return screenMark(i) + "\n\n" + screenBodies[i%len(screenBodies)]
}

// screenReply is the prompt whose echo streams in the window: the bodies,
// several times over.
func screenReply() string {
	return screenMark(screenPrompts) + "\n\n" + strings.Repeat(strings.Join(screenBodies, "\n\n")+"\n\n", screenReplyBodies)
}

// pacedModel is the fake provider with a wait after each event it streams,
// so that a reply arrives piece by piece as a model's does.
type pacedModel struct {
	fake http.Handler
	// pace is the wait, in nanoseconds.
	pace atomic.Int64
}

func (p *pacedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.fake.ServeHTTP(&pacedWriter{ResponseWriter: w, pace: &p.pace}, r)
}

// pacedWriter waits after each flush, which the fake does once an event.
type pacedWriter struct {
	http.ResponseWriter
	pace *atomic.Int64
}

func (w *pacedWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
	time.Sleep(time.Duration(w.pace.Load()))
}

// screenHome makes a short home directory whose configuration names the
// provider at endpoint as the default, and returns it.
func screenHome(t *testing.T, endpoint string) string {
	t.Helper()
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("/tmp", "gs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	configureScreen(t, home, endpoint)
	return home
}

// configureScreen writes the configuration of a home directory: the
// provider at endpoint, as the default, and its key.
func configureScreen(t *testing.T, home, endpoint string) {
	t.Helper()
	global := local.DirsOf(home).Global
	if err := os.MkdirAll(global, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		contract.KeyFile: screenKeyVariable + "=test-key\n",
		contract.ModelsFile: fmt.Sprintf(`{"default": {"model": "%s/%s"}, "providers": {"%s": {"name": "Screen", `+
			`"wire": "anthropic-messages", "key": "%s", "endpoint": "%s/v1/messages", "models": {"%s": {"window": %d}}}}}`,
			screenProvider, screenModel, screenProvider, screenKeyVariable, endpoint, screenModel, screenWindowTokens),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(global, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// sessionOf is what the Daemon lists of a Session.
func sessionOf(t *testing.T, c *client.Client, session string) contract.SessionInfo {
	t.Helper()
	listed, err := c.Sessions(t.Context())
	if err != nil {
		t.Fatalf("list the Sessions: %v", err)
	}
	for _, s := range listed {
		if s.ID == session {
			return s
		}
	}
	t.Fatalf("the Daemon lists no Session %s", session)
	return contract.SessionInfo{}
}

// settled waits until the Session runs nothing and holds messages Messages
// or more, looking every poll.
func settled(t *testing.T, c *client.Client, session string, messages int, poll time.Duration) {
	t.Helper()
	deadline := time.Now().Add(screenWait)
	for {
		s := sessionOf(t, c, session)
		if !s.Running && s.Messages >= messages {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the Session holds %d Messages (running %v), want %d and no Run", s.Messages, s.Running, messages)
		}
		time.Sleep(poll)
	}
}

// seedConversation works screenPrompts prompts through the Daemon, one Run
// each, and returns the Session.
func seedConversation(t *testing.T, c *client.Client, workspace string) string {
	t.Helper()
	ctx := t.Context()
	s, err := c.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("create the Session: %v", err)
	}
	for i := range screenPrompts {
		if err := c.Prompt(ctx, s.ID, contract.Prompt{Text: screenText(i)}); err != nil {
			t.Fatalf("prompt %d: %v", i, err)
		}
		settled(t, c, s.ID, 2*(i+1), measurePoll)
	}
	if err := c.Rename(ctx, s.ID, screenTitle); err != nil {
		t.Fatalf("name the Session: %v", err)
	}
	return s.ID
}

// screenFrame is one frame of the window, as its log tells it.
type screenFrame struct {
	// at is when the frame ended.
	at time.Time
	// took is the whole frame in milliseconds, and present the part of it
	// that handed it to the screen, which may wait for the next refresh.
	took, present float64
	// shown is false when no screen showed the frame.
	shown bool
}

// screenFrameLine reads a line of MYGO_FRAME_STATS in a build with the e2e
// tag: its stamp, what the frame took, its present and how it was drawn.
var screenFrameLine = regexp.MustCompile(`^(\S+ \S+) mygo: frame \d+ took ([0-9.]+) ms: .* present ([0-9.]+) \((.*)\), other `)

// frameOf reads a frame from a line of the window's log.
func frameOf(line string) (screenFrame, bool) {
	m := screenFrameLine.FindStringSubmatch(line)
	if m == nil {
		return screenFrame{}, false
	}
	at, err := time.ParseInLocation(screenStamp, m[1], time.Local)
	if err != nil {
		return screenFrame{}, false
	}
	took, _ := strconv.ParseFloat(m[2], 64)
	present, _ := strconv.ParseFloat(m[3], 64)
	return screenFrame{at: at, took: took, present: present, shown: !strings.HasPrefix(m[4], screenNotShown)}, true
}

// screenNode is an element of the window, as the automation plugin lists it.
type screenNode struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	Label  string `json:"label"`
	Value  string `json:"value"`
	Bounds struct {
		X, Y, Width, Height float64
	} `json:"bounds"`
	Actions []string `json:"actions"`
}

// can reports whether the element takes the action.
func (n screenNode) can(action string) bool { return slices.Contains(n.Actions, action) }

// screenWindow is the real program's window on the screen, driven through
// its automation socket, with the frames its log told of.
type screenWindow struct {
	t    *testing.T
	cmd  *exec.Cmd
	conn net.Conn
	r    *bufio.Reader

	// mu guards frames and other, the lines of the log that tell no frame.
	mu     sync.Mutex
	frames []screenFrame
	other  []string
}

// openScreenWindow starts bin as the window of the home directory, with its
// automation socket and a line of log for each frame.
func openScreenWindow(t *testing.T, bin, home string) *screenWindow {
	t.Helper()
	sock := filepath.Join(home, "a.sock")
	w := &screenWindow{t: t, cmd: exec.Command(bin)}
	w.cmd.Env = []string{
		"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir(),
		"MYGO_AUTOMATION=" + sock, "MYGO_FRAME_STATS=all",
	}
	log, err := w.cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.cmd.Start(); err != nil {
		t.Fatalf("start the window: %v", err)
	}
	read := make(chan struct{})
	go func() { w.read(log); close(read) }()
	t.Cleanup(func() {
		if w.conn != nil {
			_ = w.conn.Close()
		}
		// [LIVENESS] the window is ended with the test, and its log read to the end.
		_ = w.cmd.Process.Kill()
		<-read
		_ = w.cmd.Wait()
	})
	deadline := time.Now().Add(measureWait)
	for {
		if w.conn, err = net.Dial("unix", sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the window does not listen on its automation socket: %v\n%s", err, w.said())
		}
		time.Sleep(screenPoll)
	}
	w.r = bufio.NewReader(w.conn)
	// The socket listens before the window is open.
	for {
		if _, refusal := w.try("tree", nil); refusal == "" {
			return w
		}
		if time.Now().After(deadline) {
			t.Fatalf("the app opened no window\n%s", w.said())
		}
		time.Sleep(screenPoll)
	}
}

// read keeps the frames of the window's log, and its other lines.
func (w *screenWindow) read(log io.Reader) {
	lines := bufio.NewScanner(log)
	lines.Buffer(nil, bufio.MaxScanTokenSize*16)
	for lines.Scan() {
		f, ok := frameOf(lines.Text())
		w.mu.Lock()
		if ok {
			w.frames = append(w.frames, f)
		} else {
			w.other = append(w.other, lines.Text())
		}
		w.mu.Unlock()
	}
	if err := lines.Err(); err != nil {
		w.mu.Lock()
		w.other = append(w.other, "the log was not read to its end: "+err.Error())
		w.mu.Unlock()
	}
}

// said is what the window logged beside its frames.
func (w *screenWindow) said() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.other, "\n")
}

// lastFrame is when the window's last frame ended.
func (w *screenWindow) lastFrame() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.frames) == 0 {
		return time.Time{}
	}
	return w.frames[len(w.frames)-1].at
}

// between returns the frames that ended from one moment to another, once
// the reader of the log had time to read them.
func (w *screenWindow) between(from, to time.Time) []screenFrame {
	time.Sleep(screenDrain)
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []screenFrame
	for _, f := range w.frames {
		if !f.at.Before(from) && !f.at.After(to) {
			out = append(out, f)
		}
	}
	return out
}

// try asks the window for a method and returns its result, or the code of
// its refusal.
func (w *screenWindow) try(method string, params any) (json.RawMessage, string) {
	w.t.Helper()
	line, err := json.Marshal(map[string]any{"id": 1, "method": method, "params": params})
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.conn.Write(append(line, '\n')); err != nil {
		w.t.Fatalf("ask the window for %s: %v\n%s", method, err, w.said())
	}
	answer, err := w.r.ReadBytes('\n')
	if err != nil {
		w.t.Fatalf("read the window's answer to %s: %v\n%s", method, err, w.said())
	}
	var res struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(answer, &res); err != nil {
		w.t.Fatalf("the window's answer to %s is no JSON: %v", method, err)
	}
	if res.Error != nil {
		return nil, res.Error.Code + ": " + res.Error.Message
	}
	return res.Result, ""
}

// call asks the window for a method that must not be refused.
func (w *screenWindow) call(method string, params any) json.RawMessage {
	w.t.Helper()
	result, refusal := w.try(method, params)
	if refusal != "" {
		w.t.Fatalf("the window refused %s: %s", method, refusal)
	}
	return result
}

// idle waits until the window settled, or for screenIdle when it does not,
// as while an indicator moves.
func (w *screenWindow) idle() {
	w.t.Helper()
	_, _ = w.try("idle", map[string]any{"timeout": screenIdle.Milliseconds()})
}

// nodes are the elements of the window's last frame.
func (w *screenWindow) nodes() []screenNode {
	w.t.Helper()
	var tree struct {
		Nodes []screenNode `json:"nodes"`
	}
	if err := json.Unmarshal(w.call("tree", nil), &tree); err != nil {
		w.t.Fatalf("the window's elements are no JSON: %v", err)
	}
	return tree.Nodes
}

// find is the first element the window shows that matches.
func (w *screenWindow) find(match func(screenNode) bool) (screenNode, bool) {
	w.t.Helper()
	for _, n := range w.nodes() {
		if match(n) {
			return n, true
		}
	}
	return screenNode{}, false
}

// wait is the first element that matches, once the window shows one.
func (w *screenWindow) wait(what string, match func(screenNode) bool) screenNode {
	w.t.Helper()
	deadline := time.Now().Add(screenWait)
	for {
		if n, ok := w.find(match); ok {
			return n
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("the window never showed %s; it shows:\n%s", what, w.shown())
		}
		time.Sleep(screenPoll)
	}
}

// shown lists the elements of the window, a line each, for a failure.
func (w *screenWindow) shown() string {
	var b strings.Builder
	for _, n := range w.nodes() {
		label := n.Label
		if len(label) > 60 {
			label = label[:60] + "…"
		}
		fmt.Fprintf(&b, "%s %q %q %v\n", n.Role, label, n.Value, n.Actions)
	}
	return b.String()
}

// labeled matches an element whose label holds text.
func labeled(text string) func(screenNode) bool {
	return func(n screenNode) bool { return strings.Contains(n.Label, text) }
}

// input sends events to the window's content.
func (w *screenWindow) input(events ...map[string]any) {
	w.t.Helper()
	w.call("input", map[string]any{"events": events})
}

// conversationPoint is a point of the window's content over the
// conversation: right of the sidebar, at half the height.
func (w *screenWindow) conversationPoint() (x, y float64) {
	w.t.Helper()
	var listed struct {
		Windows []struct {
			ContentBounds struct{ Width, Height float64 } `json:"contentBounds"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(w.call("windows", nil), &listed); err != nil || len(listed.Windows) == 0 {
		w.t.Fatalf("the app lists no window: %v", err)
	}
	content := listed.Windows[0].ContentBounds
	return content.Width * screenWheelAcross, content.Height / 2
}

// stream types a prompt, sends it, and returns the frames the window drew
// from the send to the end of the Run, while its reply streamed with a wait
// of screenPace after each event.
func (w *screenWindow) stream(c *client.Client, model *pacedModel, session string) []screenFrame {
	w.t.Helper()
	composer := w.wait("the composer", func(n screenNode) bool { return n.Role == "textField" && n.can("setValue") })
	w.call("act", map[string]any{"id": composer.ID, "action": "focus"})
	w.call("act", map[string]any{"id": composer.ID, "action": "setValue", "text": screenReply()})
	w.idle()
	model.pace.Store(int64(screenPace))
	from := time.Now()
	w.input(map[string]any{"type": "key", "key": "Enter"})
	settled(w.t, c, session, 2*(screenPrompts+1), screenPoll)
	to := time.Now()
	model.pace.Store(0)
	w.idle()
	return w.between(from, to)
}

// scroll turns the wheel over the conversation toward its start until the
// window draws no more, and returns the frames it drew meanwhile.
func (w *screenWindow) scroll() []screenFrame {
	w.t.Helper()
	x, y := w.conversationPoint()
	from := time.Now()
	deadline := from.Add(screenWait)
	tick := time.NewTicker(screenWheelEvery)
	defer tick.Stop()
	for {
		w.input(map[string]any{"type": "wheel", "x": x, "y": y, "dx": 0, "dy": -screenWheelStep, "precise": true})
		last := w.lastFrame()
		if last.Before(from) {
			last = from
		}
		if time.Since(last) > screenWheelQuiet {
			return w.between(from, last)
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("the window still draws after %s of the wheel", screenWait)
		}
		<-tick.C
	}
}

// percentile is the sample at the share p of them, by the nearest rank.
func percentile(samples []float64, p float64) float64 {
	s := slices.Clone(samples)
	slices.Sort(s)
	return s[max(int(math.Ceil(p*float64(len(s))))-1, 0)]
}

// screenPass is what the frames of one pass tell.
type screenPass struct {
	frames int
	// The time from the end of a frame to the end of the next, and the work
	// of a frame before its present, each at the median and at the 95th
	// percentile, in milliseconds.
	interval50, interval95, work50, work95 float64
}

// passOf reads a pass from its frames, and fails the test when a screen did
// not show them.
func passOf(t *testing.T, name string, frames []screenFrame) screenPass {
	t.Helper()
	if len(frames) < 2 {
		t.Fatalf("the %s pass drew %d frames", name, len(frames))
	}
	var intervals, work []float64
	hidden := 0
	for i, f := range frames {
		if !f.shown {
			hidden++
		}
		work = append(work, f.took-f.present)
		if i > 0 {
			intervals = append(intervals, float64(f.at.Sub(frames[i-1].at))/float64(time.Millisecond))
		}
	}
	if hidden > 0 {
		t.Fatalf("no screen showed %d of the %d frames of the %s pass: unlock the screen and leave the window uncovered", hidden, len(frames), name)
	}
	return screenPass{
		frames:     len(frames),
		interval50: percentile(intervals, screenMedian), interval95: percentile(intervals, screenP95),
		work50: percentile(work, screenMedian), work95: percentile(work, screenP95),
	}
}

// measures are the measures of a pass, under the ID and the name of its
// goal.
func (p screenPass) measures(id, name, how string) []measure {
	how = fmt.Sprintf("the real window on a lit screen, a build with the e2e tag, MYGO_FRAME_STATS=all; %s; %d frames", how, p.frames)
	return []measure{
		{ID: id + "_interval_p95", Name: name + ": frame interval, 95th percentile", Value: p.interval95, Unit: "ms",
			How: how + "; the time from the end of a frame to the end of the next"},
		{ID: id + "_interval_p50", Name: name + ": frame interval, median", Value: p.interval50, Unit: "ms", How: how},
		{ID: id + "_work_p95", Name: name + ": work of a frame, 95th percentile", Value: p.work95, Unit: "ms",
			How: how + "; what a frame took less its present, which may wait for the screen's refresh"},
		{ID: id + "_work_p50", Name: name + ": work of a frame, median", Value: p.work50, Unit: "ms", How: how},
	}
}

// A person who wants to look at a long conversation in the window names a
// directory in screenHomeEnv: the test makes it a home that holds the
// conversation of 1,000 Messages, and leaves it without a configuration,
// so that the person's own takes its place. The path is short, as a
// socket's is. It opens no window.
func TestScreenSeedsAHome(t *testing.T) {
	home := os.Getenv(screenHomeEnv)
	if home == "" {
		t.Skip("set " + screenHomeEnv + " to a short path to seed a home there")
	}
	server := httptest.NewServer(wiretest.New(wiretest.WithWindow(screenWindowTokens)))
	defer server.Close()
	configureScreen(t, home, server.URL)
	d, _ := startDaemonIn(t, buildProgram(t), home, local.DirsOf(home).Run)
	session := seedConversation(t, d.client, home)
	report, err := d.client.Context(t.Context(), session)
	d.stop()
	if err != nil {
		t.Fatal(err)
	}
	var prompts, replies int
	for _, m := range report.Context.Messages {
		switch m.Role {
		case models.RoleUser:
			prompts++
		case models.RoleAssistant:
			replies++
		}
	}
	if prompts != screenPrompts || replies != screenPrompts {
		t.Errorf("seeded %d prompts and %d replies, want %d of each", prompts, replies, screenPrompts)
	}
	if err := os.RemoveAll(local.DirsOf(home).Global); err != nil {
		t.Fatal(err)
	}
}

// M5 and M6: the time between two frames of the real window on a lit
// screen, while a reply streams into a conversation of 1,000 Messages and
// while that conversation scrolls from its end to its start.
func TestScreenFrameIntervals(t *testing.T) {
	if os.Getenv(screenEnv) == "" {
		t.Skip("set " + screenEnv + "=1 to open the real window on the screen")
	}
	model := &pacedModel{fake: wiretest.New(wiretest.WithWindow(screenWindowTokens))}
	server := httptest.NewServer(model)
	defer server.Close()
	bin := buildProgram(t, "-tags", "e2e")
	home := screenHome(t, server.URL)
	d, _ := startDaemonIn(t, bin, home, local.DirsOf(home).Run)
	session := seedConversation(t, d.client, home)

	w := openScreenWindow(t, bin, home)
	row := w.wait("the conversation in the list", func(n screenNode) bool { return n.can("press") && labeled(screenTitle)(n) })
	w.call("act", map[string]any{"id": row.ID, "action": "press"})
	w.wait("the last Message", labeled(screenMark(screenPrompts-1)))
	w.idle()

	streamed := passOf(t, "stream", w.stream(d.client, model, session))
	w.wait("the reply", labeled(screenMark(screenPrompts)))
	scrolled := passOf(t, "scroll", w.scroll())
	if _, ok := w.find(labeled(screenMark(0))); !ok {
		t.Errorf("the scroll did not reach the first Message; the window shows:\n%s", w.shown())
	}

	messages := 2 * (screenPrompts + 1)
	writeMeasures(t, "screen", slices.Concat(
		streamed.measures("m5_stream", "Frames while a reply streams (M5)", fmt.Sprintf(
			"a reply of %d bytes streams into a conversation of %d Messages from the fake provider, with %s after each event",
			len(screenReply()), 2*screenPrompts, screenPace)),
		scrolled.measures("m6_scroll", "Frames while a long conversation scrolls (M6)", fmt.Sprintf(
			"a conversation of %d Messages scrolls from its end to its start, a wheel event of %d DIPs every %s",
			messages, screenWheelStep, screenWheelEvery)),
	))
}
