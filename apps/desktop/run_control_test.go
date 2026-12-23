package desktop_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// unendedModel goes silent after a reply that has no end, as a slow provider
// does, until the call is cut.
type unendedModel struct{ models.Model }

// Stream implements models.Model.
func (m unendedModel) Stream(ctx context.Context, r models.ModelRequest) (models.ModelStream, error) {
	stream, err := m.Model.Stream(ctx, r)
	if err != nil {
		return nil, err
	}
	return &unendedStream{ModelStream: stream}, nil
}

// unendedStream is one reply of a unendedModel.
type unendedStream struct {
	models.ModelStream

	ended bool
}

// Recv implements models.ModelStream.
func (s *unendedStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	e, err := s.ModelStream.Recv(ctx)
	if errors.Is(err, io.EOF) && !s.ended {
		<-ctx.Done()
		return models.ModelEvent{}, ctx.Err()
	}
	s.ended = s.ended || e.Kind == models.ModelEventKindDone
	return e, err
}

// says is the beginning of a reply that does not end.
func says(text string) testkit.Script {
	return testkit.Script{{Kind: models.ModelEventKindTextDelta, Text: text}}
}

// stored are the Events of the one conversation, as the Daemon keeps them.
func (d *day) stored(ctx context.Context) []core.Event {
	d.t.Helper()
	sessions, err := d.client.Sessions(ctx)
	if err != nil || len(sessions) != 1 {
		d.t.Fatalf("the Daemon lists %+v (%v)", sessions, err)
	}
	stream, err := d.client.Stream(ctx, sessions[0].ID, client.Position{})
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	var events []core.Event
	for number := uint64(0); number < stream.Head(); {
		e, err := stream.Next(ctx)
		if err != nil {
			d.t.Fatal(err)
		}
		events, number = append(events, e), max(number, e.Head().Number)
	}
	return events
}

// onLine clicks the button label of the line of the queue that shows text.
func (d *day) onLine(text, label string) {
	d.t.Helper()
	line, ok := d.tt.Find(text)
	if !ok {
		d.t.Fatalf("the queue has no %q: %q", text, d.tt.Texts())
	}
	for _, info := range d.tt.AccessAll() {
		if info.Name == label && info.Bounds.Y < line.Y+line.H && line.Y < info.Bounds.Y+info.Bounds.H {
			d.tt.MoveTo(line.Center())
			d.tt.ClickAt(info.Bounds.Center())
			d.tt.Frame()
			return
		}
	}
	d.t.Fatalf("the line of %q has no %q", text, label)
}

// told are the texts of the person in a request, in their order, without those
// of before.
func (c modelCall) told(before ...string) []string {
	var out []string
	for _, m := range c.Messages {
		if text := models.TextOf(m); m.Role == models.RoleUser && !slices.Contains(before, text) {
			out = append(out, text)
		}
	}
	return out
}

// A person queues several messages, takes one back for good and one to reword
// it, and stops the Run by pressing Escape again and again. What is left
// reaches the model in the order the queue shows, and what the stop dropped
// comes back into the composer. The Daemon's Events say the same.
func TestAPersonKeepsTheQueueInOrder(t *testing.T) {
	d, _ := newDay(t)
	d.say("Run the checks", 0, ui.KeyEnter)
	d.asked().runs(t, "c1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")
	for _, text := range []string{"first fact", "wrong fact", "second fact"} {
		d.say(text, 0, ui.KeyEnter)
		d.until(text)
	}
	for _, text := range []string{"later one", "later two"} {
		d.say(text, ui.Cmd, ui.KeyEnter)
		d.until(text)
	}
	d.onLine("wrong fact", "Remove")
	d.untilGone("wrong fact")
	d.onLine("later one", "Edit")
	d.wait(func() string {
		if d.composer() != "later one" {
			return "put the message back in the composer"
		}
		return ""
	})
	d.say(", reworded", ui.Cmd, ui.KeyEnter)
	d.until("later one, reworded")
	d.write("go", "")

	steered := d.asked()
	if got := steered.told("Run the checks"); !slices.Equal(got, []string{"first fact", "second fact"}) {
		t.Errorf("the next step is sent %q", got)
	}
	steered.reply <- testkit.Text("Both facts are in.")
	after := d.asked()
	if got := after.told("Run the checks", "first fact", "second fact"); !slices.Equal(got, []string{"later two", "later one, reworded"}) {
		t.Errorf("after the task the model is sent %q", got)
	}
	after.runs(t, "c2", "touch second; sleep 60")
	d.file("second")
	d.say("too late", ui.Cmd, ui.KeyEnter)
	d.say("too late as well", ui.Cmd, ui.KeyEnter)
	d.until("too late as well")
	for range 3 {
		d.tt.Key(0, ui.KeyEscape)
	}
	d.until("Stopped")
	d.over()
	d.checkQueueEvents()

	d.press("Restore draft")
	if got := d.composer(); got != "too late\n\ntoo late as well" {
		t.Errorf("after the stop the composer holds %q", got)
	}
}

// What a stop dropped comes back also once the person looked at another
// conversation, and stays out of a message that they edit meanwhile.
func TestADroppedMessageWaitsForThePerson(t *testing.T) {
	d, _ := newDay(t)
	d.say("Run the checks", 0, ui.KeyEnter)
	d.asked().runs(t, "c1", "touch started; sleep 60")
	d.file("started")
	d.say("then the changelog", ui.Cmd, ui.KeyEnter)
	d.until("Queued")
	d.tt.Key(0, ui.KeyEscape)
	d.until("Stopped", "Restore draft")
	d.over()
	// The window lets a conversation go once the list too says that it rests.
	d.settle()

	d.app.NewConversation()
	d.untilGone("Restore draft")
	d.click("Run the checks")
	d.until("Stopped", "Restore draft")
	d.press("Edit")
	d.until("Editing an earlier message")
	d.press("Restore draft")
	if got := d.composer(); got != "Run the checks" {
		t.Errorf("Restore draft makes %q of the edit", got)
	}
	d.press("Cancel")
	d.press("Restore draft")
	if got := d.composer(); got != "then the changelog" {
		t.Errorf("the composer holds %q", got)
	}
}

// checkQueueEvents compares what became of the messages with the Events.
func (d *day) checkQueueEvents() {
	d.t.Helper()
	aborts, dropped := 0, map[string]int{}
	var end core.RunStatus
	for _, event := range d.stored(d.t.Context()) {
		switch e := event.(type) {
		case core.AbortRequested:
			aborts++
		case core.MessageDropped:
			dropped[string(e.Why)]++
		case core.RunEnded:
			end = e.Status
		}
	}
	if aborts != 1 || end != core.RunStatusCanceled {
		d.t.Errorf("three presses asked for %d stops, and the Run ended as %s", aborts, end)
	}
	if want := map[string]int{"withdrawn": 2, "run_ended": 2}; !maps.Equal(dropped, want) {
		d.t.Errorf("the messages were dropped for %v, want %v", dropped, want)
	}
}

// settle lets the window take the Events that are on their way.
func (d *day) settle() {
	for quiet := time.After(20 * e2eIdle); ; {
		select {
		case fn := <-d.posts:
			fn()
			d.tt.Frame()
		case <-quiet:
			return
		}
	}
}

// composer is the text in the composer, the one field of a conversation that
// has a placeholder.
func (d *day) composer() string {
	for _, info := range d.tt.AccessAll() {
		if info.Placeholder != "" {
			return info.Value
		}
	}
	return ""
}

// An interrupt cuts a reply short at once: what it wrote stays, the window says
// that it was cut, and the model reads both. One sent during a command waits
// for the command, so no write is cut in half.
func TestAnInterruptKeepsWhatWasDone(t *testing.T) {
	d, _ := newDay(t)
	d.say("Write the summary", 0, ui.KeyEnter)
	d.asked().reply <- says("The summary starts with")
	d.until("The summary starts with")
	d.say("in Danish", ui.Alt, ui.KeyPeriod)
	danish := d.asked()
	danish.wantHolds(t, "The summary starts with", "in Danish")
	d.until("The summary starts with", "Interrupted", "in Danish")

	danish.runs(t, "c1", "touch started; until [ -e go ]; do sleep 0.02; done; echo whole > written; echo written")
	d.file("started")
	d.say("and shorter", ui.Alt, ui.KeyPeriod)
	d.until("and shorter")
	select {
	case <-d.model:
		t.Fatal("the model was asked while the command still ran")
	case <-time.After(20 * e2eIdle):
	}
	d.write("go", "")
	d.file("written")
	shorter := d.asked()
	shorter.wantHolds(t, "written", "and shorter")
	shorter.reply <- testkit.Text("Kort.")
	d.until("Kort.")
	d.over()

	var cut, ends int
	for _, event := range d.stored(t.Context()) {
		switch event.(type) {
		case core.ReplyCutOff:
			cut++
		case core.RunEnded:
			ends++
		}
	}
	if cut != 1 || ends != 1 {
		t.Errorf("the Daemon kept %d cut replies and %d ends, want 1 of each", cut, ends)
	}
}

// The message over the limit of the queue comes back into the composer, with
// the reason in plain words, and those before it still wait.
func TestAFullQueueGivesTheMessageBack(t *testing.T) {
	d, _ := newDay(t)
	d.say("Run the checks", 0, ui.KeyEnter)
	d.asked().runs(t, "c1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")
	var facts []string
	for i := range 8 {
		facts = append(facts, fmt.Sprintf("fact %d", i+1))
		d.say(facts[i], 0, ui.KeyEnter)
		d.until(facts[i])
	}
	d.say("one too many", 0, ui.KeyEnter)
	d.wait(func() string {
		if d.composer() != "one too many" {
			return "give the message back"
		}
		return ""
	})
	d.until("fact 8", "The message was not sent: too many messages are waiting")
	d.settle()
	if slices.ContainsFunc(d.tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "A queued message") }) {
		t.Errorf("the window tells the refusal twice: %q", d.tt.Texts())
	}
	d.write("go", "")
	next := d.asked()
	if got := next.told("Run the checks"); !slices.Equal(got, facts) {
		t.Errorf("the next step is sent %q", got)
	}
	next.reply <- testkit.Text("All eight are in.")
	d.until("All eight are in.")
}
