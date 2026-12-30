package window

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"

	"github.com/jinhuang712/gotato/apps/desktop/window/scenes"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The size of the offscreen window of a test, and how long a test waits for
// what the App does off the UI thread.
const (
	rigWidth  = 1000
	rigHeight = 720
	// rigLook is how often a wait looks again at what it waits for.
	rigLook = time.Millisecond
)

// fakeDaemon is a Backend that records what the window asked for and sends
// the Events a test feeds it.
type fakeDaemon struct {
	// catalogGate, when a test sets it, holds back the catalog of a folder.
	catalogGate func(dir string)
	mu          sync.Mutex
	created     []contract.NewSession
	prompts     []contract.Prompt
	messages    []contract.Message
	withdrawn   []string
	back        contract.Withdrawn // what a message taken back holds, when set
	aborts      int
	holds       []string // the calls of Pause and Resume, each with its Session
	abortErr    error
	deleted     int
	// deleteGate, when a test sets it, holds each delete until it is closed.
	deleteGate chan struct{}
	renamed    []string
	forks      []contract.Fork
	// forkGate, when a test sets it, holds each fork until it is closed.
	forkGate chan struct{}
	listed   []contract.SessionInfo
	// found answers every search, and searched holds what each looked for.
	found    []contract.SessionFound
	searched []contract.SearchQuery
	compacts int
	// compactErr, when a test sets it, is how the Daemon refuses a compaction.
	compactErr    error
	inspected     []string
	contextReport record.Report
	contextErr    error
	// helpers are the sub-agents of every conversation.
	helpers    []contract.Helper
	helpersErr error
	stopped    []string
	tasks      []contract.TaskInfo
	// sizes answers SoftCeilings, sizeAsks holds whether each call asked for a
	// suggestion, and stated what SetSoftCeiling was given.
	sizes    contract.SoftCeilings
	sizeAsks []bool
	stated   []contract.SetSoftCeiling
	refuse   error
	// busy, when a test sets it, is how the Daemon refuses a Prompt while a Run
	// goes. A message is queued for that Run.
	busy   error
	keySet bool
	// slow, when a test sets it, holds back how the Daemon answers a new
	// conversation or a message, until the test gives the answer.
	slow   chan error
	events chan core.Event
	// records are the Events each conversation was sent, which it is sent
	// again when it is opened again.
	records map[string][]core.Event
	// held, when a test sets it, is given the Watcher of each conversation,
	// and the test calls it in the Daemon's place.
	held chan Watcher
	// gone, when a test sets it, is the error every follow ends with at once.
	gone error
	// cut ends a follow that goes with the error a test sends.
	cut chan error
	// handed counts the Events the window's Watcher has taken.
	handed atomic.Int64
	// spaces is the named Workspaces the fake keeps.
	spaces fakeSpaces
	// mcp are the MCP servers the fake keeps.
	mcp fakeMCP
	// logs are the outputs of the background tasks the fake keeps.
	logs fakeLogs
	// rules are the changes of rules an Agent suggested to the fake.
	rules fakeRules
	// moves are the changes of folder the fake was asked for.
	moves fakeMoves
}

func (d *fakeDaemon) Status(context.Context) (contract.Status, error) {
	d.mcp.mu.Lock()
	defer d.mcp.mu.Unlock()
	status := contract.Status{PID: 4127}
	if !d.mcp.unmounted {
		status.Extensions = []string{contract.ExtensionMCP}
	}
	return status, nil
}

func (d *fakeDaemon) Catalog(_ context.Context, dir string) (contract.Catalog, error) {
	if d.catalogGate != nil {
		d.catalogGate(dir)
	}
	d.spaces.mu.Lock()
	skills := slices.Clone(d.spaces.skills[dir])
	d.spaces.mu.Unlock()
	return contract.Catalog{
		Workspace: dir, KeySet: d.keySet, DefaultModel: "model-a", DefaultEffort: "high", Skills: skills,
		Models: []contract.ModelInfo{{ID: "model-a", WindowTokens: 1000, Efforts: []string{"low", "high"}}, {ID: "model-b"}},
	}, nil
}

func (d *fakeDaemon) Sessions(context.Context) ([]contract.SessionInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]contract.SessionInfo{}, d.listed...), nil
}

func (d *fakeDaemon) Search(_ context.Context, q contract.SearchQuery) (contract.SearchResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.searched = append(d.searched, q)
	return contract.SearchResult{Sessions: slices.Clone(d.found)}, d.refuse
}

func (d *fakeDaemon) NewSession(_ context.Context, s contract.NewSession) (contract.SessionInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.created = append(d.created, s)
	return contract.SessionInfo{ID: "s1", Workspace: s.Workspace}, d.answer()
}

// answer waits for the answer that a test holds back. The caller holds mu.
func (d *fakeDaemon) answer() error {
	slow := d.slow
	if slow == nil {
		return nil
	}
	d.mu.Unlock()
	defer d.mu.Lock()
	return <-slow
}

func (d *fakeDaemon) Rename(_ context.Context, session, title string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.renamed = append(d.renamed, session+": "+title)
	return d.refuse
}

func (d *fakeDaemon) Fork(_ context.Context, session string, f contract.Fork) (contract.SessionInfo, error) {
	if d.forkGate != nil {
		<-d.forkGate
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.forks = append(d.forks, f)
	return contract.SessionInfo{ID: session + "-fork", Title: "A task (fork)"}, d.refuse
}

func (d *fakeDaemon) Delete(context.Context, string) error {
	if d.deleteGate != nil {
		<-d.deleteGate
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deleted++
	return nil
}

func (d *fakeDaemon) Prompt(_ context.Context, _ string, p contract.Prompt) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prompts = append(d.prompts, p)
	return cmp.Or(d.answer(), d.busy, d.refuse)
}

func (d *fakeDaemon) Send(_ context.Context, _ string, m contract.Message) (contract.Sent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages = append(d.messages, m)
	return contract.Sent{MessageID: "q1", Queued: true}, cmp.Or(d.answer(), d.refuse)
}

func (d *fakeDaemon) Withdraw(_ context.Context, _, message string) (contract.Withdrawn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.withdrawn = append(d.withdrawn, message)
	return contract.Withdrawn{Text: cmp.Or(d.back.Text, "text of "+message), Attachments: d.back.Attachments}, d.refuse
}

func (d *fakeDaemon) Abort(context.Context, string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.aborts++
	return d.abortErr
}

func (d *fakeDaemon) Pause(_ context.Context, session string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.holds = append(d.holds, "pause "+session)
	return d.refuse
}

func (d *fakeDaemon) Resume(_ context.Context, session string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.holds = append(d.holds, "resume "+session)
	return d.refuse
}

func (d *fakeDaemon) Compact(context.Context, string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.compacts++
	return d.compactErr
}

func (d *fakeDaemon) Context(_ context.Context, session string) (record.Report, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.inspected = append(d.inspected, session)
	return d.contextReport, d.contextErr
}

func (d *fakeDaemon) Helpers(context.Context, string) ([]contract.Helper, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.helpers, d.helpersErr
}

func (d *fakeDaemon) Tasks(context.Context) ([]contract.TaskInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]contract.TaskInfo{}, d.tasks...), nil
}

func (d *fakeDaemon) StopTask(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped = append(d.stopped, id)
	return nil
}

func (d *fakeDaemon) Watch(ctx context.Context, id string, w Watcher) error {
	d.mu.Lock()
	gone := d.gone
	d.mu.Unlock()
	if gone != nil {
		w.Link(false)
		return gone
	}
	if d.held != nil {
		d.held <- w
		<-ctx.Done()
		return nil
	}
	d.mu.Lock()
	record := slices.Clone(d.records[id])
	d.mu.Unlock()
	for _, e := range record {
		w.Apply(e)
	}
	w.CaughtUp()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-d.cut:
			w.Link(false)
			return err
		case e := <-d.events:
			d.mu.Lock()
			if d.records == nil {
				d.records = map[string][]core.Event{}
			}
			d.records[id] = append(d.records[id], e)
			d.mu.Unlock()
			w.Apply(e)
			d.handed.Add(1)
		}
	}
}

func (d *fakeDaemon) Notices(ctx context.Context, open func(), fn func(contract.Notice)) error {
	d.rules.told.Store(&fn)
	open()
	<-ctx.Done()
	return nil
}

// count reads one of the fake's counters under its lock.
func (d *fakeDaemon) count(of func() int) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return of()
}

// rig is an App on a fake Daemon, drawn offscreen, with the queue its
// goroutines post to in place of a window.
type rig struct {
	t      *testing.T
	app    *App
	tt     *ui.Tester
	daemon *fakeDaemon
	posts  chan func()
}

// typing reports whether the composer has the focus.
func (r *rig) typing() bool {
	return r.app.draft.field != nil && r.app.draft.field.Focused()
}

// newRig starts an App on a fake Daemon that has a key set.
func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigListing(t, nil)
}

// newRigListing starts an App on a fake Daemon that has a key set and
// lists the Sessions given, and waits for the list.
func newRigListing(t *testing.T, listed []contract.SessionInfo) *rig {
	t.Helper()
	return newRigSpaces(t, listed, nil)
}

// newRigSpaces starts an App on a fake Daemon that has a key set, lists the
// Sessions and the named Workspaces given, and waits for both lists.
func newRigSpaces(t *testing.T, listed []contract.SessionInfo, spaces []contract.WorkspaceInfo) *rig {
	t.Helper()
	return newRigView(t, listed, spaces, (*App).View)
}

func newRigView(t *testing.T, listed []contract.SessionInfo, spaces []contract.WorkspaceInfo, view func(*App)) *rig {
	t.Helper()
	r := &rig{t: t, daemon: &fakeDaemon{keySet: true, events: make(chan core.Event, 64), cut: make(chan error), listed: listed}, posts: make(chan func(), 256)}
	r.daemon.spaces.list = spaces
	r.app = New(Config{Backend: r.daemon, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	dealInOrder(r.app)
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(func() { view(r.app) }, rigWidth, rigHeight, ui.TesterOptions{Dark: true})
	r.app.Start()
	// A list is nil until it arrives: one that came later, also an empty
	// one, would replace what a test set.
	r.until("the catalog and the lists load", func() bool {
		return r.app.status.heard() && !r.app.mcp.list.comes() && r.app.catalog.heard() && r.app.convs.sessions.Peek() != nil && r.app.tasks.Peek() != nil && (len(spaces) == 0 || r.app.spaces.list.heard())
	})
	return r
}

// dealInOrder gives the App the greetings and the scenes in the order they are
// listed, where the person's window shuffles them, so that a snapshot draws the
// same pixels on every run.
func dealInOrder(a *App) {
	a.greetings.left, a.scenes.left = listOrder(len(greetings)), listOrder(len(scenes.All))
}

// listOrder are the numbers below n, from 0 on.
func listOrder(n int) []int {
	left := make([]int, n)
	for i := range left {
		left[i] = i
	}
	return left
}

// until runs what the App posted, as the window would on its own thread,
// until done reports true, and lets every animation end.
func (r *rig) until(what string, done func() bool) {
	r.t.Helper()
	r.pump(what, done)
	settle(r.tt)
}

// pump runs what the App posted until done reports true, without moving
// the clock, so that a film strip sees what follows from the first frame.
// It looks again between posts, because what a test waits for may happen
// off the UI thread and post nothing, as a stop the Daemon accepts does.
func (r *rig) pump(what string, done func() bool) {
	r.t.Helper()
	timeout := time.After(testkit.HangLimit)
	for !done() {
		select {
		case fn := <-r.posts:
			fn()
			r.tt.Frame()
		case <-time.After(rigLook):
		case <-timeout:
			r.t.Fatalf("waited for %s; the window shows %q", what, r.tt.Texts())
		}
	}
}

// feed sends one Event as the Daemon would and runs what the App posts for
// it, without moving the clock.
func (r *rig) feed(e core.Event) {
	r.t.Helper()
	want := r.daemon.handed.Load() + 1
	r.daemon.events <- e
	timeout := time.After(testkit.HangLimit)
	// The App posts for other reasons too, such as a list it loaded, so one
	// post is not the sign that the Event arrived: the fake Daemon's count
	// and an empty inbox are.
	framed := false
	for r.daemon.handed.Load() < want || r.unread() {
		select {
		case fn := <-r.posts:
			fn()
			r.tt.Frame()
			framed = true
		case <-time.After(rigPoll):
		case <-timeout:
			r.t.Fatalf("waited for %T to reach the window", e)
		}
	}
	// A frame after what was posted already shows the Event.
	if !framed {
		r.tt.Frame()
	}
}

// hand sends Events as the Daemon sends what a conversation holds, and returns
// once the window has them all and before it has run what it posted for them.
// Where a list comes to rest hangs on which Events share a frame, which would
// else be up to the scheduler.
func (r *rig) hand(events []core.Event) {
	r.t.Helper()
	want := r.daemon.handed.Load() + int64(len(events))
	timeout := time.After(testkit.HangLimit)
	for _, e := range events {
		r.daemon.events <- e
	}
	for r.daemon.handed.Load() < want {
		select {
		case <-time.After(rigPoll):
		case <-timeout:
			r.t.Fatalf("waited for %d Events to reach the window", len(events))
		}
	}
}

// unread reports whether a conversation holds Events it has not applied.
func (r *rig) unread() bool {
	for _, cv := range r.app.convs.byID {
		if cv.feed == nil {
			continue
		}
		cv.feed.mu.Lock()
		n := len(cv.feed.inbox)
		cv.feed.mu.Unlock()
		if n > 0 {
			return true
		}
	}
	return false
}

// rigPoll is how often feed looks again for the Event it waits for.
const rigPoll = time.Millisecond

// shows reports whether any text on screen holds want.
func (r *rig) shows(want string) bool {
	return strings.Contains(strings.Join(r.tt.Texts(), "\n"), want)
}

// say types a message and presses Enter with the given modifiers.
func (r *rig) say(text string, mods ui.Modifiers) {
	r.tt.Type(text)
	r.tt.Key(mods, ui.KeyEnter)
	r.tt.Frame()
}

// running opens the conversation "s1" with a Run in flight.
func (r *rig) running() *conversation {
	r.t.Helper()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	head := core.NewHeader("s1", "run-1", 0)
	head.Number = 1
	r.daemon.events <- core.RunStarted{Header: head}
	cv := r.app.convs.byID["s1"]
	r.until("the Run shows", func() bool { return cv.live.Peek().Run().Running })
	return cv
}

// alone shuts the sidebar, so that the window draws the conversation alone.
// The card of a conversation says of its Run what the conversation shows, so
// a test that compares what is drawn, or finds a text of the conversation by
// its place, shuts the sidebar first.
func (r *rig) alone() {
	r.tt.Frame()
	r.app.ToggleSidebar()
	settle(r.tt)
}

// past reports whether the window shows a text past its sidebar: in the
// conversation, or in what stands in its place. The card of a conversation
// says of its Run what the conversation shows, so a test of what the
// conversation says reads past the sidebar.
func (r *rig) past(want string) bool {
	texts := r.tt.Texts()
	return strings.Contains(strings.Join(texts[slices.Index(texts, "Toggle sidebar")+1:], "\n"), want)
}

// errRefused is what the fake Daemon refuses a message with.
var errRefused = &client.Error{Message: "the Session is busy", NotRun: true}
