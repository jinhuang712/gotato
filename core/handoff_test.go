package core

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A Run a host starts with a message that waited commits it with the source it
// was queued under, an Interrupt as a Steer, and a Prompt stays a prompt.
func TestRunNextCommitsTheQueuedSource(t *testing.T) {
	t.Parallel()
	waits := &inbox{}
	s, err := NewSession(context.Background(), WithModel(&recordingModel{scripts: [][]models.ModelEvent{finalScript("a"), finalScript("b"), finalScript("c"), finalScript("d")}}), withInbox(waits))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	seen := recordAll(t, s)
	if _, err := s.Prompt(context.Background(), models.UserMessage("p")); err != nil {
		t.Fatal(err)
	}
	for _, source := range []MessageSource{MessageSourceSteer, MessageSourceFollowUp, MessageSourceInterrupt} {
		waits.items = []control{newControl(models.UserMessage(string(source)), source)}
		s.fillInbox(nil)
		if _, err := s.runNext(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]MessageSource{}
	for _, event := range seen.events() {
		if e, ok := event.(MessageCommitted); ok && e.Message.Role == models.RoleUser {
			got[models.TextOf(e.Message)] = e.Source
		}
	}
	want := map[string]MessageSource{"p": MessageSourcePrompt, "steer": MessageSourceSteer, "follow_up": MessageSourceFollowUp, "interrupt": MessageSourceSteer}
	for text, source := range want {
		if got[text] != source {
			t.Errorf("%q was committed as %q, want %q", text, got[text], source)
		}
	}
}
