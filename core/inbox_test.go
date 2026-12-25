package core

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A message accepted as the Run ends stays in the host's inbox, in the order it
// was accepted, and runs in the next Run, of another Session; one that does not
// fit is dropped there.
func TestTheInboxKeepsAcceptanceOrderAcrossQueues(t *testing.T) {
	t.Parallel()
	waits := &inbox{}
	first, err := NewSession(context.Background(), WithModel(&recordingModel{scripts: [][]models.ModelEvent{finalScript("a")}}), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close(context.Background()) }()
	// Accepted after the Run's last point of taking messages.
	first.run.endingHook = func() {
		for _, send := range []func(context.Context, models.Message) error{first.FollowUp, first.Steer, first.FollowUp, first.Steer} {
			if err := send(context.Background(), models.UserMessage("m")); err != nil {
				t.Error(err)
			}
		}
	}
	seen := recordAll(t, first)
	if _, err := first.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	for _, event := range seen.events() {
		if dropped, ok := event.(MessageDropped); ok {
			t.Fatalf("a message was dropped at the end of a completed Run: %+v", dropped)
		}
	}

	left := slices.Clone(waits.items)
	if len(left) != 4 || left[0].source != MessageSourceFollowUp || left[1].source != MessageSourceSteer || left[2].source != MessageSourceFollowUp || left[3].source != MessageSourceSteer {
		t.Fatalf("the inbox holds %+v, want the four in the order they were accepted", left)
	}
	if !first.settleInbox("") {
		t.Fatal("no Run follows, with messages in the inbox")
	}

	limits := DefaultLimits()
	limits.MaxSteerMessages, limits.MaxFollowUpMessages = 1, 1
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("b"), finalScript("c"), finalScript("d")}}
	second, err := NewSession(context.Background(), WithModel(model), WithLimits(limits), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close(context.Background()) }()
	seen = recordAll(t, second)
	second.fillInbox(nil)
	if _, err := second.runNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	var committed, dropped []models.MessageID
	for _, event := range seen.events() {
		switch e := event.(type) {
		case MessageCommitted:
			if e.Message.Role == models.RoleUser {
				committed = append(committed, e.Message.ID)
			}
		case MessageDropped:
			if e.Why != DropWhyQueueFull {
				t.Fatalf("%s was dropped with %q, want queue_full", e.MessageID, e.Why)
			}
			dropped = append(dropped, e.MessageID)
		}
	}
	if !slices.Equal(committed, []models.MessageID{left[0].message.ID, left[1].message.ID, left[2].message.ID}) || !slices.Equal(dropped, []models.MessageID{left[3].message.ID}) {
		t.Fatalf("committed %v and dropped %v, want the first three and only the last of %+v", committed, dropped, left)
	}
}

// The notices that waited in the Record come before the messages the last Run
// left, which keep their order: the first starts the Run, an Interrupt waits as a
// Steer, and those that find the Steers full wait among the FollowUps.
func TestTheInboxIsReadiedForTheRunThatFollows(t *testing.T) {
	t.Parallel()
	waits := &inbox{}
	limits := Limits{MaxSteerMessages: 4, MaxFollowUpMessages: 4, MaxNotices: 4}
	waits.limitTo(limits)
	for _, source := range []MessageSource{MessageSourceFollowUp, MessageSourceInterrupt, MessageSourceFollowUp, MessageSourceSteer} {
		c := newControl(models.UserMessage("m"), source)
		if !waits.reserve(c.kind) {
			t.Fatal("no room")
		}
		waits.fill(c)
	}
	limits.MaxSteerMessages, limits.MaxNotices = 1, 1
	waits.limitTo(limits)
	notice := newControl(newNotice(models.NoticeSourceService, "k", textContent("n")), MessageSourceNotice)
	if rest := waits.refill([]control{notice, notice}); len(rest) != 1 || rest[0].kind != kindNotice {
		t.Fatalf("refill left out %+v, want the second notice", rest)
	}
	if next := waits.takeNext(); next.source != MessageSourceFollowUp {
		t.Fatalf("the Run starts with a %s, want the first message", next.source)
	}
	var got []string
	for _, c := range waits.items {
		got = append(got, fmt.Sprintf("%s in %d", c.source, c.kind))
	}
	want := []string{
		fmt.Sprintf("%s in %d", MessageSourceNotice, kindNotice), fmt.Sprintf("%s in %d", MessageSourceSteer, kindSteer),
		fmt.Sprintf("%s in %d", MessageSourceFollowUp, kindFollowUp), fmt.Sprintf("%s in %d", MessageSourceSteer, kindFollowUp),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the inbox holds %v, want %v", got, want)
	}
}

// A Session that gave its inbox back takes no message: one would wait where no
// Run of the Session takes it. The Record says that it was dropped.
func TestASessionTakesNoMessageAfterItsInbox(t *testing.T) {
	t.Parallel()
	waits := &inbox{}
	s, err := NewSession(context.Background(), WithModel(&recordingModel{}), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	seen := recordAll(t, s)
	if s.settleInbox("") {
		t.Fatal("a Run follows, with nothing in the inbox")
	}
	for name, send := range map[string]func() error{
		"Steer":    func() error { return s.Steer(context.Background(), models.UserMessage("late")) },
		"FollowUp": func() error { return s.FollowUp(context.Background(), models.UserMessage("late")) },
		"Notice":   func() error { _, err := s.Notice(context.Background(), "k", "late"); return err },
	} {
		if err := send(); !models.IsCode(err, models.CodeSessionClosed) {
			t.Errorf("%s = %v, want session_closed", name, err)
		}
	}
	if len(waits.items) != 0 {
		t.Errorf("the inbox holds %+v, want nothing", waits.items)
	}
	if open := checkLedger(t, seen.events()); len(open) != 0 {
		t.Errorf("messages left open: %v", open)
	}
}
