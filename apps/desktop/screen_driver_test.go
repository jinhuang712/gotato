package desktop_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
)

// How the screen test drives the window, and how long it waits for it.
const (
	// screenPace is the wait after each event of the reply that streams.
	screenPace = 10 * time.Millisecond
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
)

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

// labeled matches an element whose label holds text.
func labeled(text string) func(screenNode) bool {
	return func(n screenNode) bool { return strings.Contains(n.Label, text) }
}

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
	waitForScreenReply(w.t, c, session, screenPrompts, screenPoll)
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
