package window

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// eventsOf makes the Events of one Session, numbered, a second apart from when it
// began.
type eventsOf struct {
	t       *testing.T
	session string
	from    time.Time
	number  uint64
	events  []core.Event
}

func (l *eventsOf) head() core.Header {
	l.number++
	h := core.NewHeader(models.SessionID(l.session), "run-1", 1)
	h.Number, h.Time = l.number, l.from.Add(time.Duration(l.number-1)*time.Second)
	return h
}

func (l *eventsOf) begins() *eventsOf {
	l.events = append(l.events, core.RunStarted{Header: l.head()})
	return l
}

// told adds a message to the Session, of the person when from is nil.
func (l *eventsOf) told(words string, from *contract.Sender) *eventsOf {
	m := messageOf(wording.Said{Words: words, From: from})
	m.ID = models.MessageID(fmt.Sprintf("%s-u%d", l.session, l.number))
	l.events = append(l.events, core.MessageCommitted{Header: l.head(), Message: m, Source: core.MessageSourceSteer})
	return l
}

// calls adds a reply that makes calls, which start.
func (l *eventsOf) calls(calls ...models.ToolCall) {
	id := models.MessageID(fmt.Sprintf("%s-r%d", l.session, l.number))
	l.events = append(l.events, core.ReplyEnded{Header: l.head(), Message: models.Message{ID: id, Role: models.RoleAssistant, ToolCalls: calls}})
	for _, c := range calls {
		l.events = append(l.events, core.ToolStarted{Header: l.head(), MessageID: id, CallID: c.ID, ToolID: c.ToolID})
	}
}

// returns adds the result of a call.
func (l *eventsOf) returns(id models.ToolCallID, status models.ToolResultStatus, text string, facts map[string]string) {
	m := models.Message{ID: models.MessageID("result-" + string(id)), Role: models.RoleToolResult, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}, ToolResult: &models.ToolResult{CallID: id, Status: status, Executed: true, Metadata: facts}}
	if status != models.ToolResultStatusOK {
		m.ToolResult.SafeError = text
	}
	l.events = append(l.events,
		core.ToolEnded{Header: l.head(), CallID: id, ToolID: contract.ToolSpawn, Status: status, Executed: true, ElapsedMS: 4000},
		core.ToolResultCommitted{Header: l.head(), CallID: id, Status: status, Message: m})
}

// open has the App hold the Session with these Events, as if it follows them.
func (l *eventsOf) open(a *App) *conversation {
	cv := newConversation(l.session, func() {})
	cv.foldEvents(cv.live.Peek(), l.events)
	cv.read.Set(true)
	a.convs.byID[l.session] = cv
	return cv
}

// spawnCall is a call that starts a sub-agent named name.
func spawnCall(t *testing.T, id, name, mode string) models.ToolCall {
	t.Helper()
	return call(t, id, contract.ToolSpawn, map[string]string{"title": name, "prompt": "Do it.", "mode": mode})
}

// anAgent is one sub-agent of a sheet: what the list says of it, its own Events, and
// what its card is to say.
type anAgent struct {
	name, mode string
	listed     contract.Helper
	events     func(l *eventsOf)
	returned   models.ToolResultStatus // empty while the call goes
	want       string
}

// allAgents are sub-agents in every state, and with every kind of message.
func allAgents(t *testing.T) []anAgent {
	t.Helper()
	caller := &contract.Sender{Kind: contract.SenderCaller, ID: "s1"}
	begins := func(l *eventsOf) *eventsOf { return l.begins().told("Do it.", caller) }
	send := func(id, message, mode string) models.ToolCall {
		return call(t, id, contract.ToolSend, contract.SendArgs{To: "s1", Message: message, Mode: mode})
	}
	last := func(status core.RunStatus, reply, code string) *contract.LastRun {
		return &contract.LastRun{Status: string(status), StartedAt: fixedNow, EndedAt: fixedNow.Add(12 * time.Second), Reply: reply, Error: code}
	}
	run := func(status contract.SessionInfo) contract.Helper {
		status.Running = true
		return contract.Helper{SessionInfo: status}
	}
	over := func(l *contract.LastRun) contract.Helper {
		return contract.Helper{Last: l, WorkedMS: 12_000}
	}
	const ok = models.ToolResultStatusOK
	return []anAgent{
		{"Run the tests", "", run(contract.SessionInfo{}), func(l *eventsOf) {
			begins(l).calls(call(t, "b1", contract.ToolBash, map[string]string{"tool_call_recap": "Run every package", "command": "go test ./..."}))
		}, "", "Working Run every package 1m 20s"},
		{"Look for the leak of the goroutines that a subscription starts", "", run(contract.SessionInfo{}), func(l *eventsOf) {
			begins(l).told("Look at the subscriptions first.", &contract.Sender{Kind: contract.SenderAgent, ID: "s1"})
		}, "", "Working Told: Look at the subscriptions first. 1m 20s"},
		{"Write the notes", contract.SpawnModeNotify, run(contract.SessionInfo{}), func(l *eventsOf) {
			begins(l).told("Keep them short.", nil)
		}, ok, "Working You: Keep them short. 1m 20s"},
		{"Check the links", contract.SpawnModeNotify, run(contract.SessionInfo{}), func(l *eventsOf) {
			begins(l).calls(send("q1", "Half of the links are checked.", contract.SendModeAsync))
		}, ok, "Working Says: Half of the links are checked. 1m 20s"},
		{"Move the store", "", run(contract.SessionInfo{}), func(l *eventsOf) {
			begins(l).calls(send("q1", "May I delete the old table?", contract.SendModeWait))
		}, "", "Waiting Asks: May I delete the old table? 1m 20s"},
		{"Compare the prices", "", run(contract.SessionInfo{}), func(l *eventsOf) {
			begins(l)
			l.events = append(l.events, core.ModelRetried{Header: l.head(), Attempt: 1, WaitMS: 43_000})
		}, "", "Waiting for the provider 1m 20s"},
		{"Rewrite the guide of the store and its prices", contract.SpawnModeNotify, run(contract.SessionInfo{Pause: contract.PausePaused}), func(l *eventsOf) { begins(l) }, ok, "Paused"},
		{"Read the changelog", "", over(last(core.RunStatusCompleted, "The changelog names **every** change.\n\nIt has nine.", "")), nil, ok, "Done The changelog names every change. It has nine. 12s"},
		{"Build the image", "", over(last(core.RunStatusFailed, "", string(models.CodeModelFailure))), nil, models.ToolResultStatusFailed, "Failed The model could not answer. 12s"},
		{"Try the other branch", "", over(last(core.RunStatusCanceled, "", "")), nil, models.ToolResultStatusCanceled, "Stopped 12s"},
	}
}

// agentsOf are the Events of a question whose answer has the sub-agents given, all at
// once, those of each sub-agent, and the list of them.
func agentsOf(t *testing.T, agents []anAgent) (parent *eventsOf, own []*eventsOf, listed []contract.Helper) {
	t.Helper()
	parent = &eventsOf{t: t, session: "s1", from: fixedNow}
	parent.begins().told("Get the release ready.", nil)
	calls := []models.ToolCall{call(t, "r1", contract.ToolRead, map[string]string{"path": "CONTRIBUTING.md"})}
	for i, one := range agents {
		calls = append(calls, spawnCall(t, fmt.Sprintf("c%d", i), one.name, one.mode))
	}
	parent.calls(calls...)
	parent.returns("r1", models.ToolResultStatusOK, "The guide.", nil)
	for i, one := range agents {
		id := fmt.Sprintf("h%d", i)
		if one.returned != "" {
			parent.returns(calls[i+1].ID, one.returned, "The result.", map[string]string{contract.MetaSessionID: id, contract.MetaSpawnMode: one.mode})
		}
		one.listed.Parent = parent.session
		one.listed.ID, one.listed.SpawnCall, one.listed.SpawnMode, one.listed.CreatedAt = id, string(calls[i+1].ID), one.mode, fixedNow.Add(time.Hour)
		listed = append(listed, one.listed)
		if one.events != nil {
			child := &eventsOf{t: t, session: id, from: fixedNow}
			one.events(child)
			own = append(own, child)
		}
	}
	return parent, own, listed
}

// agentsApp shows the question of agentsOf.
func agentsApp(t *testing.T, agents []anAgent) *App {
	t.Helper()
	a := sampleApp()
	now := fixedNow.Add(80 * time.Second)
	a.cfg.Now = func() time.Time { return now }
	parent, own, listed := agentsOf(t, agents)
	for _, child := range own {
		child.open(a)
	}
	cv := parent.open(a)
	a.convs.selected.Set("s1")
	a.convs.adopt(cv)
	cv.helpers.hear(listed)
	return a
}

// agentCardOf is what the card of the sub-agent named name says beside its name, with its
// time, and "" without one.
func agentCardOf(tt *ui.Tester, name string) string {
	texts := tt.Texts()
	at := slices.IndexFunc(texts, func(text string) bool { return strings.HasPrefix(text, name+", ") })
	if at < 0 {
		return ""
	}
	// The label, the word of the state and the name, then what it says and the time.
	said := []string{texts[at+1]}
	for _, text := range texts[at+3 : min(at+5, len(texts))] {
		if text != "" {
			said = append(said, text)
		}
	}
	return strings.Join(said, " ")
}

// Each sub-agent has a card of its own among the tool lines, in the order of the
// calls. It says its state, its name, one sentence and its time.
func TestACardSaysWhatItsSubAgentDoes(t *testing.T) {
	agents := allAgents(t)
	a := agentsApp(t, agents)
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	settle(tt)
	under := float32(0)
	for _, one := range agents {
		if got := agentCardOf(tt, one.name); !strings.HasPrefix(got, one.want) {
			t.Errorf("the card of %q says %q, want %q", one.name, got, one.want)
		}
		at := boxOf(t, tt, one.name)
		if at.Y <= under {
			t.Errorf("the card of %q is at %v, want it under the last one at %v", one.name, at.Y, under)
		}
		under = at.Y
	}
}

// The name of a sub-agent comes before all else on its card: the names stand in one
// line behind the states, and each is whole while the column has the room. A narrower
// column holds the whole card.
func TestTheNameComesFirstOnACard(t *testing.T) {
	agents := allAgents(t)
	a := agentsApp(t, agents)
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	settle(tt)
	line := boxOf(t, tt, agents[0].name).X
	for _, one := range agents {
		alone := ui.NewTester(func() {
			ui.Row().Children(func() {
				ui.Text(one.name).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true))
			})
		}, snapWidth, snapHeight)
		if at, whole := boxOf(t, tt, one.name), boxOf(t, alone, one.name).W; at.X != line || at.W < whole {
			t.Errorf("the name %q is at %v and %v wide, want it at %v and %v wide", one.name, at.X, at.W, line, whole)
		}
	}

	a.room.overviewShown.Set(true)
	tt.Resize(minWidth, snapHeight)
	settle(tt)
	cards := 0
	for _, in := range tt.AccessAll() {
		if !slices.ContainsFunc(agents, func(one anAgent) bool { return strings.HasPrefix(in.Name, one.name+", ") }) {
			continue
		}
		cards++
		if in.Bounds.W < in.UnclippedBounds.W || in.Bounds.X+in.Bounds.W > minWidth-overviewWidth {
			t.Errorf("a narrow column cuts the card %q: %v of %v", in.Name, in.Bounds, in.UnclippedBounds)
		}
	}
	if cards != len(agents) {
		t.Errorf("a narrow column has %d cards, want %d", cards, len(agents))
	}
}

// openAgents opens the question of agentsOf as the Daemon has it.
func (r *rig) openAgents(agents []anAgent) {
	r.t.Helper()
	parent, own, listed := agentsOf(r.t, agents)
	r.daemon.mu.Lock()
	r.daemon.helpers, r.daemon.records = listed, map[string][]core.Event{parent.session: parent.events}
	for _, child := range own {
		r.daemon.records[child.session] = child.events
	}
	r.daemon.mu.Unlock()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: parent.session, Title: "A task", Running: true}})
	r.app.open(parent.session)
	r.until("the cards say what the Daemon has of them", func() bool {
		return !slices.ContainsFunc(agents, func(one anAgent) bool {
			// How long one works is of the real clock here.
			return !strings.HasPrefix(agentCardOf(r.tt, one.name), strings.TrimSuffix(one.want, " 1m 20s"))
		})
	})
}

// A sub-agent that works is paused, resumed and stopped from the menu of its card. One
// that is over is only opened, and copied.
func TestTheMenuOfACard(t *testing.T) {
	r := newRig(t)
	r.openAgents(allAgents(t))
	r.choose("Run the tests", "Pause")
	r.choose("Rewrite the guide of the store and its prices", "Resume")
	r.choose("Move the store", "Stop")
	r.until("the Daemon hears of each", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.holds) + r.daemon.aborts }) == 3
	})
	if want := []string{"pause h0", "resume h6"}; !slices.Equal(r.daemon.holds, want) {
		t.Errorf("the Daemon was asked for %q, want %q", r.daemon.holds, want)
	}
	if err := r.tt.RightClick("Read the changelog"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.tt.HasExactText("Pause") || r.tt.HasExactText("Resume") || !r.tt.HasExactText("Copy output") {
		t.Errorf("the menu of one that is over shows %q", r.tt.Texts())
	}
}

func TestSnapshotSubAgents(t *testing.T) {
	a := agentsApp(t, allAgents(t))
	snap(t, "sub-agents", snapWidth, snapHeight, a.View)
}

// lastWords end the answer of doneApp in a paragraph of their own, since the sidebar
// shows how the answer begins.
const lastWords = "Nothing is left to do."

// doneApp shows a question whose answer came after two sub-agents, with a file read
// before each when reads says so.
func doneApp(t *testing.T, reads bool) *App {
	t.Helper()
	a := sampleApp()
	a.cfg.Now = func() time.Time { return fixedNow.Add(80 * time.Second) }
	parent := &eventsOf{t: t, session: "s1", from: fixedNow}
	parent.begins().told("Get the release ready.", nil)
	var listed []contract.Helper
	for i, name := range []string{"Run the tests", "Read the changelog"} {
		read, spawn := fmt.Sprintf("r%d", i), fmt.Sprintf("c%d", i)
		calls := []models.ToolCall{spawnCall(t, spawn, name, "")}
		if reads {
			calls = append([]models.ToolCall{call(t, read, contract.ToolRead, map[string]string{"path": fmt.Sprintf("part%d.md", i)})}, calls...)
		}
		parent.calls(calls...)
		if reads {
			parent.returns(models.ToolCallID(read), models.ToolResultStatusOK, "The guide.", nil)
		}
		id := fmt.Sprintf("h%d", i)
		parent.returns(models.ToolCallID(spawn), models.ToolResultStatusOK, "It is fine.", map[string]string{contract.MetaSessionID: id, contract.MetaSpawnMode: contract.SpawnModeWait})
		listed = append(listed, contract.Helper{
			ID: id, Parent: parent.session, SpawnCall: spawn, WorkedMS: 12_000,
			Last: &contract.LastRun{Status: string(core.RunStatusCompleted), StartedAt: fixedNow, EndedAt: fixedNow.Add(12 * time.Second), Reply: "It is fine."},
		})
	}
	answer := models.Message{ID: "answer", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "The release is ready.\n\n" + lastWords}}}
	parent.events = append(parent.events, core.ReplyEnded{Header: parent.head(), Message: answer}, core.RunEnded{Header: parent.head(), Status: core.RunStatusCompleted})
	cv := parent.open(a)
	a.convs.selected.Set("s1")
	a.convs.adopt(cv)
	cv.helpers.hear(listed)
	return a
}

// Work that is over folds its lines away and leaves the cards of its sub-agents where
// they stand, at every detail level. Unfolded, each line is back in its order.
func TestTheCardsStayAsTheWorkFolds(t *testing.T) {
	const tests, notes = "Run the tests", "Read the changelog"
	for _, detail := range []string{detailBrief, detailDefault, detailVerbose} {
		a := doneApp(t, true)
		setDetail(a, detail)
		tt := ui.NewTester(a.View, snapWidth, snapHeight)
		settle(tt)
		worked := slices.IndexFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "Worked for ") })
		if worked < 0 || agentCardOf(tt, tests) == "" || agentCardOf(tt, notes) == "" {
			t.Fatalf("level %s: the work that is over shows %q, want its cards", detail, tt.Texts())
		}
		if _, shown := tt.Find("part0.md"); shown {
			t.Errorf("level %s: a line of the work did not fold away: %q", detail, tt.Texts())
		}
		if err := tt.Click(tt.Texts()[worked]); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		under := float32(0)
		for _, name := range []string{"part0.md", tests, "part1.md", notes, lastWords} {
			at := boxOf(t, tt, name)
			if at.Y <= under {
				t.Errorf("level %s: %q is at %v, want it under %v", detail, name, at.Y, under)
			}
			under = at.Y
		}
	}
}

// Work that is nothing but sub-agents has no line to unfold.
func TestWorkOfSubAgentsAloneHasNothingToUnfold(t *testing.T) {
	a := doneApp(t, false)
	tt := ui.NewTester(a.View, snapWidth, snapHeight)
	settle(tt)
	before := boxOf(t, tt, lastWords)
	worked := slices.IndexFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "Worked for ") })
	if worked < 0 {
		t.Fatalf("no line of the work in %q", tt.Texts())
	}
	_ = tt.Click(tt.Texts()[worked])
	settle(tt)
	if after := boxOf(t, tt, lastWords); after != before {
		t.Errorf("a click moved the answer from %v to %v", before, after)
	}
}

func TestSnapshotSubAgentsDone(t *testing.T) {
	size := image.Pt(snapWidth, snapHeight)
	snapEach(t, "sub-agents-done", size, doneApp(t, true).View, func(*ui.Tester) {})
	for _, detail := range []string{detailBrief, detailVerbose} {
		a := doneApp(t, true)
		setDetail(a, detail)
		snapEach(t, "sub-agents-done-"+detail, size, a.View, func(*ui.Tester) {})
	}
	snapEach(t, "sub-agents-done-unfolded", size, doneApp(t, true).View, func(tt *ui.Tester) {
		settle(tt)
		at := slices.IndexFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "Worked for ") })
		if at < 0 {
			t.Fatalf("no line of the work in %q", tt.Texts())
		}
		if err := tt.Click(tt.Texts()[at]); err != nil {
			t.Fatal(err)
		}
	})
}
