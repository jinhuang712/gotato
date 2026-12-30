package window

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
)

// readingsQuiet is how long a test waits for a stream that must not open.
const readingsQuiet = 30 * time.Millisecond

// openStream is one Watch of a streamDaemon, which the test plays.
type openStream struct {
	Watcher

	id   string
	over <-chan struct{}
	fail chan error
}

// streamDaemon is a fakeDaemon that hands each Watch to the test.
type streamDaemon struct {
	*fakeDaemon

	streams chan *openStream
}

func (d *streamDaemon) Watch(ctx context.Context, id string, w Watcher) error {
	s := &openStream{Watcher: w, id: id, over: ctx.Done(), fail: make(chan error, 1)}
	d.streams <- s
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-s.fail:
		return err
	}
}

// readingsRig is a window with a row for each of rows, whose readings on turns
// on and off.
type readingsRig struct {
	*rig

	streams chan *openStream
	rows    *ui.Signal[[]string]
	on      *ui.Signal[bool]
}

// newReadingsRig lists idle conversations, with a row for each and the readings
// on. Nothing was read yet.
func newReadingsRig(t *testing.T, ids ...string) *readingsRig {
	t.Helper()
	k := &readingsRig{streams: make(chan *openStream, 16), rows: ui.NewSignalFunc[[]string](nil, slices.Equal), on: ui.NewSignal(true)}
	k.rig = newRigView(t, nil, nil, func(a *App) {
		a.View()
		ui.For(k.rows.Get, func(id string) string { return id }, func(id string) {
			a.side.followReadings(id, k.on.Get)
			ui.Box().Key(id)
		})
	})
	k.app.daemon.backend = &streamDaemon{k.daemon, k.streams}
	var list []contract.SessionInfo
	for _, id := range ids {
		list = append(list, contract.SessionInfo{ID: id, UpdatedAt: fixedNow})
	}
	k.lists(list...)
	k.rows.Set(ids)
	k.tt.Frame()
	return k
}

// lists has the Daemon list these conversations.
func (k *readingsRig) lists(list ...contract.SessionInfo) {
	k.app.convs.sessions.hear(list)
	k.tt.Frame()
}

// opens waits for the next stream.
func (k *readingsRig) opens() *openStream {
	k.t.Helper()
	return testkit.Receive(k.t, "a stream to open", k.streams)
}

// opensNone fails when a stream opens.
func (k *readingsRig) opensNone(why string) {
	k.t.Helper()
	select {
	case s := <-k.streams:
		k.t.Fatalf("a stream of %s opened %s", s.id, why)
	case <-time.After(readingsQuiet):
	}
}

// ended waits until the window left a stream.
func (k *readingsRig) ended(s *openStream) {
	k.t.Helper()
	testkit.Receive(k.t, "the stream of "+s.id+" to end", s.over)
}

// says is what the card of a conversation can say of it, with ? for what the
// window does not know.
func (k *readingsRig) says(id string) string {
	s, _ := k.app.convs.session(id)
	exchanges, tokens, known := k.app.side.readingsOf(s)
	if !known {
		return "?"
	}
	return fmt.Sprint(exchanges, " ", tokens)
}

// wants waits until the card of a conversation can say want.
func (k *readingsRig) wants(id, want string) {
	k.t.Helper()
	k.until(id+" to say "+want+", not "+k.says(id), func() bool { return k.says(id) == want })
}

// plays sends a history to its end.
func (s *openStream) plays(events []core.Event) {
	for _, e := range events {
		s.Apply(e)
	}
	s.CaughtUp()
}

// told is a history of these messages, whose last request held tokens.
func told(tokens int, messages ...wording.Said) []core.Event {
	var number uint64
	head := func() core.Header {
		number++
		h := core.NewHeader("s1", "run-1", 0)
		h.Number, h.Time = number, fixedNow
		return h
	}
	events := []core.Event{core.RunStarted{Header: head()}}
	for i, said := range messages {
		m := messageOf(said)
		m.ID = models.MessageID(fmt.Sprint("m", i))
		events = append(events, core.MessageCommitted{Header: head(), Message: m, Source: core.MessageSourcePrompt})
	}
	return append(events,
		core.ContextBuilt{Header: head(), Parts: []core.ContextPart{{Kind: core.ContextPartKindUser, Tokens: tokens}}},
		core.RunEnded{Header: head(), Status: core.RunStatusCompleted})
}

// asks is a history of n messages of the person.
func askedFor(n, tokens int) []core.Event {
	return told(tokens, slices.Repeat([]wording.Said{{Words: "Go on"}}, n)...)
}

// The history of an idle conversation is read once for each change, and only
// while its row is there and the readings are on. The window keeps no
// conversation of it.
func TestAnIdleConversationIsReadOnceForEachChange(t *testing.T) {
	k := newReadingsRig(t)
	k.on.Set(false)
	k.lists(contract.SessionInfo{ID: "s1", UpdatedAt: fixedNow}, contract.SessionInfo{ID: "folded", UpdatedAt: fixedNow})
	k.rows.Set([]string{"s1"})
	k.tt.Frame()
	k.opensNone("while the readings are off")
	if got := k.says("s1"); got != "?" {
		t.Errorf("a conversation nobody read says %s", got)
	}

	k.on.Set(true)
	s := k.opens()
	if s.id != "s1" {
		t.Errorf("the history of %s is read, want s1", s.id)
	}
	for _, e := range askedFor(2, 700) {
		s.Apply(e)
	}
	k.app.convs.sessions.hear(slices.Clone(k.app.convs.sessions.Peek()))
	k.opensNone("for a list that says the same")
	if got := k.says("s1"); got != "?" {
		t.Errorf("half a history says %s", got)
	}
	s.CaughtUp()
	k.wants("s1", "2 700")
	k.ended(s)
	if len(k.app.convs.byID) != 0 {
		t.Error("the window keeps the conversation it read")
	}

	k.rows.Set(nil)
	k.tt.Frame()
	k.rows.Set([]string{"s1"})
	k.tt.Frame()
	k.opensNone("for a row that came back")
	if got := k.says("s1"); got != "2 700" {
		t.Errorf("a row that came back says %s", got)
	}

	k.lists(contract.SessionInfo{ID: "s1", UpdatedAt: fixedNow.Add(time.Minute)})
	if got := k.says("s1"); got != "?" {
		t.Errorf("a conversation that changed says %s, which is old", got)
	}
	k.opens().plays(askedFor(3, 900))
	k.wants("s1", "3 900")
}

// An exchange is a message of the person: what another Session or a schedule
// said is none, nor is what a conversation that went back left behind.
func TestAnExchangeIsAMessageOfThePerson(t *testing.T) {
	k := newReadingsRig(t, "s1")
	events := told(700,
		wording.Said{Words: "Run the tests"},
		wording.Said{Words: "3 tests fail", From: &contract.Sender{Kind: contract.SenderHelper, ID: "h1", Status: "completed"}},
		wording.Said{Words: "Count the issues", From: &contract.Sender{Kind: contract.SenderSchedule, ID: "c1", Expr: "0 9 * * *"}},
		wording.Said{Words: "Fix them"},
		wording.Said{Words: "And commit"})
	back := core.NewHeader("s1", "", 0)
	back.Number = uint64(len(events) + 1)
	// The Event that commits the second message of the person is the fifth.
	k.opens().plays(append(events, core.SessionRewound{Header: back, Kept: 5}))
	k.until("the history is read", func() bool { return k.says("s1") != "?" })
	if exchanges, _, _ := k.app.side.readingsOf(k.app.convs.sessions.Peek()[0]); exchanges != 2 {
		t.Errorf("%d exchanges, want the 2 the conversation stands on", exchanges)
	}
}

// A Record that is replaced while it is read is counted from its new start.
func TestAReplacedHistoryIsCountedAnew(t *testing.T) {
	k := newReadingsRig(t, "s1")
	s := k.opens()
	for _, e := range askedFor(5, 900) {
		s.Apply(e)
	}
	s.Reset()
	s.plays(askedFor(1, 100))
	k.wants("s1", "1 100")
}

// Two histories are read at a time. One that breaks off or fails is not known,
// which an empty one is, and leaves its place to the next.
func TestAHistoryThatFailsHoldsUpNoOther(t *testing.T) {
	k := newReadingsRig(t, "s1", "s2", "s3", "s4")
	first, second := k.opens(), k.opens()
	k.opensNone("beside the two that are read")

	first.Apply(askedFor(1, 100)[0])
	first.Link(false)
	k.ended(first)
	third := k.opens()
	second.fail <- errors.New("no such Session")
	fourth := k.opens()
	third.CaughtUp()
	k.wants(third.id, "0 0")
	fourth.plays(askedFor(4, 400))
	k.wants(fourth.id, "4 400")
	for _, s := range []*openStream{first, second} {
		if got := k.says(s.id); got != "?" {
			t.Errorf("%s, which could not be read, says %s", s.id, got)
		}
	}
	k.opensNone("again for one that failed")

	k.app.lost(errors.New("gone"))
	k.tt.Frame()
	k.opensNone("while the Daemon is away")
	k.app.link.Set(linkUp)
	for range 2 {
		s := k.opens()
		s.plays(askedFor(2, 200))
		k.wants(s.id, "2 200")
	}
	k.opensNone("for one that was read")
}

// A row that goes, and readings turned off, end what is read and what waits, and
// an answer on its way is dropped.
func TestAReadingEndsWithItsRow(t *testing.T) {
	k := newReadingsRig(t, "s1", "s2", "s3")
	first, second := k.opens(), k.opens()
	waits := slices.DeleteFunc([]string{"s1", "s2", "s3"}, func(id string) bool { return id == first.id || id == second.id })[0]
	k.rows.Set([]string{first.id, second.id})
	k.tt.Frame()
	k.rows.Set([]string{second.id})
	k.tt.Frame()
	k.ended(first)
	k.opensNone("for " + waits + ", whose row went while it waited")

	for len(k.posts) > 0 {
		(<-k.posts)()
	}
	second.plays(askedFor(1, 100))
	testkit.Eventually(t, "the answer to be on its way", func() bool { return len(k.posts) > 0 })
	k.on.Set(false)
	for len(k.posts) > 0 {
		(<-k.posts)()
	}
	if got := k.says(second.id); got != "?" {
		t.Errorf("an answer nobody waits for says %s", got)
	}

	k.on.Set(true)
	k.opens()
	k.app.Close()
	k.opensNone("in a window that closed")
}

// A conversation that changes while it is read is read anew, and says nothing of
// the read before.
func TestAReadingOfAnOlderChangeIsDropped(t *testing.T) {
	k := newReadingsRig(t, "s1")
	old := k.opens()
	k.lists(contract.SessionInfo{ID: "s1", UpdatedAt: fixedNow.Add(time.Minute)})
	k.ended(old)
	k.opens().plays(askedFor(2, 200))
	k.wants("s1", "2 200")
}

// A conversation that is open or runs says what its own Events do, with no
// second stream, once its history was read and while the connection holds. A
// read under way ends as the window follows it.
func TestAFollowedConversationIsNotReadTwice(t *testing.T) {
	k := newReadingsRig(t, "s1")
	once := k.opens()
	k.app.open("s1")
	k.ended(once)
	s := k.opens()
	events := askedFor(2, 700)
	for _, e := range events[:2] {
		s.Apply(e)
	}
	k.applied(k.app.convs.byID["s1"])
	if got := k.says("s1"); got != "?" {
		t.Errorf("a history that is still read says %s", got)
	}
	s.plays(events[2:])
	k.wants("s1", "2 700")
	s.Link(false)
	k.wants("s1", "?")
	s.Link(true)
	k.wants("s1", "2 700")
	k.opensNone("beside the one that follows it")

	k.app.startNew()
	k.until("the conversation is let go", func() bool { return k.app.convs.byID["s1"].feed == nil })
	k.opens().plays(events)
	k.wants("s1", "2 700")

	// The list can report the new Run before the first new timestamp.
	k.lists(contract.SessionInfo{ID: "s1", UpdatedAt: fixedNow, Running: true})
	run := k.opens()
	if got := k.says("s1"); got != "?" {
		t.Errorf("a new Run inherited its idle readings: %s", got)
	}
	run.plays(events[:3])
	k.wants("s1", "2 0")
	k.opensNone("beside the one of its Run")
}

// A conversation that is open or runs is not read apart when its own stream
// fails: the window follows it again as soon as it can.
func TestAFailedFollowIsNoReasonToRead(t *testing.T) {
	k := newReadingsRig(t)
	k.lists(contract.SessionInfo{ID: "s1", UpdatedAt: fixedNow}, contract.SessionInfo{ID: "s2", UpdatedAt: fixedNow, Running: true})
	k.opens().fail <- errors.New("cut")
	k.until("the follow of the Run ends", func() bool { return k.app.convs.byID["s2"].feed == nil })
	k.app.open("s1")
	k.opens().fail <- errors.New("cut")
	k.until("the follow of the open one ends", func() bool { return k.app.convs.byID["s1"].feed == nil })
	k.rows.Set([]string{"s1", "s2"})
	k.tt.Frame()
	k.opensNone("for a conversation the window follows again")
	if one, two := k.says("s1"), k.says("s2"); one != "?" || two != "?" {
		t.Errorf("the conversations that could not be read say %s and %s", one, two)
	}
}

// The readings of conversations that are gone go with them.
func TestReadingsAreBoundedByTheList(t *testing.T) {
	k := newReadingsRig(t, "s1", "s2")
	for range 2 {
		s := k.opens()
		s.plays(askedFor(1, 100))
		k.wants(s.id, "1 100")
	}
	k.rows.Set([]string{"s3"})
	k.lists(contract.SessionInfo{ID: "s3", UpdatedAt: fixedNow}, contract.SessionInfo{ID: "s2", UpdatedAt: fixedNow})
	k.opens().plays(askedFor(3, 300))
	k.wants("s3", "3 300")
	if kept := k.app.side.readings.kept.Peek(); len(kept) != 2 || k.says("s2") != "1 100" {
		t.Errorf("the window keeps the readings %v, want those of s2 and s3", kept)
	}
}
