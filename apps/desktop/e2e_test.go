package desktop_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/daemon"
	"github.com/jinhuang712/gotato/harness/local"
)

// The size of the offscreen window, and how long the test waits for the
// Daemon and for the window.
const (
	e2eWidth  = 1180
	e2eHeight = 780
	e2eSettle = 5 * time.Second
	e2eIdle   = 20 * time.Millisecond
)

// desk is one person's files: a data directory the Daemon keeps, a
// directory for its sockets, and a workspace with one file.
type desk struct {
	data, run, workspace string
}

// newDesk makes the directories. The socket's directory is short, because a
// socket's path has a small limit.
func newDesk(t *testing.T) desk {
	t.Helper()
	run, err := os.MkdirTemp("", "ge")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	// A Session holds the real path of its folder, and on macOS a temporary one is under a link.
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := desk{data: t.TempDir(), run: run, workspace: workspace}
	if err := os.WriteFile(filepath.Join(d.workspace, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

// toolCall builds one tool call of the scripted model.
func toolCall(t *testing.T, id, tool string, args any) models.ToolCall {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolCall{ID: models.ToolCallID(id), ToolID: tool, Arguments: raw}
}

// scriptedModel plays an Agent that reports its steps, reads a file, edits
// it, checks it with a command, and answers. Its tool calls run the real
// tools.
func scriptedModel(t *testing.T) models.Model {
	t.Helper()
	steps := []contract.Step{{Label: "Read the note", State: contract.StepDone}, {Label: "Greet the world", State: contract.StepInProgress}}
	return testkit.NewFakeModel(
		testkit.ToolCalls(
			toolCall(t, "c1", contract.ToolUpdateSession, contract.SessionUpdate{Title: "Fix the note", Steps: steps}),
			toolCall(t, "c2", contract.ToolRead, contract.ReadArgs{Path: "notes.txt"})),
		testkit.ToolCalls(toolCall(t, "c3", contract.ToolEdit, contract.EditArgs{
			Path: "notes.txt", OldText: "hello", NewText: "hello, world"})),
		testkit.ToolCalls(toolCall(t, "c4", contract.ToolBash, contract.BashArgs{Command: "cat notes.txt"})),
		testkit.Text("Done. The note greets the world."),
	)
}

// configure writes the configuration folder of d: the key file, and a
// models file whose default is Haiku 5.5. It returns the folder.
func configure(t *testing.T, d desk, keys string) string {
	t.Helper()
	global := filepath.Join(d.data, "config")
	if err := os.MkdirAll(global, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		contract.KeyFile:    keys,
		contract.ModelsFile: `{"default": {"model": "anthropic/claude-haiku-5-5", "effort": "xhigh"}}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(global, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return global
}

// startDaemon serves a local harness with the scripted model on a socket of
// the desk, as `gotato-desktop daemon` does, and returns a Client of it and
// a function that stops it.
func startDaemon(t *testing.T, d desk, model models.Model) (*client.Client, func()) {
	t.Helper()
	global := configure(t, d, "ANTHROPIC_API_KEY=test-key\n")
	return serveDaemon(t, d, local.Config{
		DataDir: d.data, GlobalDir: global, Version: "test",
		NewModel: func(string, string) (models.Model, error) { return model, nil },
	})
}

// serveDaemon serves the local harness of cfg on a socket of the desk, with the
// MCP servers of its configuration folder as the app has them, and returns a
// Client of it and a function that stops it.
func serveDaemon(t *testing.T, d desk, cfg local.Config) (*client.Client, func()) {
	t.Helper()
	cfg.ToolProvider = mcp.NewToolProvider(cfg.GlobalDir)
	harness, err := local.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- daemon.Serve(ctx, daemon.Config{Harness: harness.Harness, RunDir: d.run, Grace: time.Hour})
	}()
	stop := func() {
		cancel()
		if err := <-served; err != nil {
			t.Errorf("the Daemon ended with %v", err)
		}
		if err := harness.Close(context.Background()); err != nil {
			t.Errorf("closing the harness: %v", err)
		}
	}
	c := client.New(client.Config{Socket: contract.SocketPath(d.run, os.Getpid())})
	if !testkit.Within(testkit.HangLimit, func() bool { return c.Healthy(context.Background()) }) {
		stop()
		t.Fatal("the Daemon did not answer")
	}
	return c, stop
}

// view is a window drawn offscreen on a Client, with the queue its
// goroutines post to in place of a window.
type view struct {
	t     *testing.T
	app   *window.App
	tt    *ui.Tester
	posts chan func()
	// picks is the folder the person chooses in the system's dialog.
	picks string
}

// openWindow opens a window on the Daemon, as the person would.
func openWindow(t *testing.T, c *client.Client, d desk) *view {
	t.Helper()
	v := &view{t: t, posts: make(chan func(), 1024)}
	v.app = window.New(window.Config{
		Backend: window.NewRemote(c), Post: func(fn func()) { v.posts <- fn }, Home: d.data, Workspace: d.workspace, PrefsPath: filepath.Join(d.data, "window.json"),
		PickFolder: func(string) (string, bool) { return v.picks, v.picks != "" },
	})
	v.tt = ui.NewTester(v.app.View, e2eWidth, e2eHeight)
	v.app.Start()
	return v
}

// The text of a line includes its icon and word joiner. Its accessible
// name already omits the icon, leaving just the joiner. The line of a file
// follows a small grid after its name, where the message has a colon.
func sentence(text string) string {
	return strings.NewReplacer("\ufffc\u2060", "", "\u2060", "", "\u00a0\U000F0001", ":", "\u00a0\U000F0002", ":").Replace(text)
}

// shows reports whether any text on screen holds want.
func (v *view) shows(want string) bool {
	return strings.Contains(sentence(strings.Join(v.tt.Texts(), "\n")), want)
}

// until runs what the window posted, on this goroutine as the window would
// on its own thread, until every text shows.
func (v *view) until(wants ...string) {
	v.t.Helper()
	missing := func() string {
		for _, want := range wants {
			if !v.shows(want) {
				return want
			}
		}
		return ""
	}
	v.wait(func() string {
		if m := missing(); m != "" {
			return "showed " + m
		}
		return ""
	})
}

// unfolds opens the newest work of the conversation, which folded to one line
// as its Run ended, and waits until its lines show wants.
func (v *view) unfolds(wants ...string) {
	v.t.Helper()
	for _, info := range slices.Backward(v.tt.AccessAll()) {
		if strings.HasPrefix(info.Name, "Worked") {
			v.tt.ClickAt(info.Bounds.Center())
			v.tt.Frame()
			v.until(wants...)
			return
		}
	}
	v.t.Fatalf("the window shows no work that is over: %q", v.tt.Texts())
}

// untilGone runs what the window posted, as until does, until text no
// longer shows.
func (v *view) untilGone(text string) {
	v.t.Helper()
	v.wait(func() string {
		if v.shows(text) {
			return "stopped showing " + text
		}
		return ""
	})
}

// pump runs what the window posted until ok holds. The window's clock stands
// still meanwhile, which it does not in wait.
func (v *view) pump(what string, ok func() bool) {
	v.t.Helper()
	timeout := time.After(testkit.HangLimit)
	for !ok() {
		select {
		case fn := <-v.posts:
			fn()
			v.tt.Frame()
		case <-time.After(e2eIdle):
		case <-timeout:
			v.t.Fatalf("waited %s in vain for %s; the window shows %q", testkit.HangLimit, what, v.tt.Texts())
		}
	}
}

// wait runs what the window posted, as until says, until missing says
// nothing is missing; what it says names what is.
func (v *view) wait(missing func() string) {
	v.t.Helper()
	timeout := time.After(testkit.HangLimit)
	for missing() != "" {
		select {
		case fn := <-v.posts:
			fn()
			v.tt.Frame()
		case <-time.After(e2eIdle):
			// A reply is revealed over time, so the window's clock moves on
			// while nothing arrives.
			v.tt.Advance(e2eSettle)
		case <-timeout:
			v.t.Fatalf("the window never %s; it shows %q", missing(), v.tt.Texts())
		}
	}
	v.tt.Advance(e2eSettle)
}

// A person opens the window, types a task and presses Enter. The Daemon
// runs it with the real tools, and the window shows every step. The window
// closes and a new one shows the same conversation, and so does a new
// Daemon on the same files.
func TestATaskFromTheWindowToTheFilesAndBack(t *testing.T) {
	d := newDesk(t)
	c, stop := startDaemon(t, d, scriptedModel(t))
	v := openWindow(t, c, d)
	v.until("Haiku 5.5")
	v.tt.Type("Greet the world in notes.txt")
	v.tt.Key(0, ui.KeyEnter)
	v.until("Greet the world in notes.txt", "Done. The note greets the world.", "Fix the note", "Worked", "1 / 2")
	v.unfolds("notes.txt", "+1 \u22121", "cat notes.txt")

	content, err := os.ReadFile(filepath.Join(d.workspace, "notes.txt"))
	if err != nil || string(content) != "hello, world\n" {
		t.Fatalf("notes.txt holds %q (%v), want the edit the Agent made", content, err)
	}

	v.app.Close()
	again := openWindow(t, c, d)
	again.until("Fix the note")
	if err := again.tt.Click("Fix the note"); err != nil {
		t.Fatal(err)
	}
	again.until("Done. The note greets the world.", "Worked")
	again.app.Close()
	stop()

	c2, stop2 := startDaemon(t, d, scriptedModel(t))
	defer stop2()
	sessions, err := c2.Sessions(context.Background())
	if err != nil || len(sessions) != 1 || sessions[0].Title != "Fix the note" || sessions[0].Workspace != d.workspace {
		t.Fatalf("after a restart the Daemon lists %+v (%v)", sessions, err)
	}
	// Before the person opens it, the four requests and the tool results
	// still count as one exchange. Reading the figures must not touch the Session.
	if err := window.Configure(filepath.Join(d.data, "window.json"), map[string]string{"side_details": "exchanges,context"}); err != nil {
		t.Fatal(err)
	}
	idle := openWindow(t, c2, d)
	defer idle.app.Close()
	idle.until("Fix the note", "%")
	if !idle.tt.HasExactText("1") {
		t.Errorf("expected one exchange after restart, got %q", idle.tt.Texts())
	}
	after, err := c2.Sessions(t.Context())
	if err != nil || len(after) != 1 || !after[0].UpdatedAt.Equal(sessions[0].UpdatedAt) {
		t.Errorf("reading an idle card changed its listing from %+v to %+v (%v)", sessions, after, err)
	}
}
