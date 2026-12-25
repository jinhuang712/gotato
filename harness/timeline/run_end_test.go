package timeline_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// A model may end its Run after its reasoning alone. The timeline says so when
// the person who wrote last has read no word since, and not of a Run that
// another Session asked for.
func TestARunThatSaysNothingSaysSo(t *testing.T) {
	person := userMsg("m1", "count the files")
	session := messageOf("m1", wording.Said{From: &contract.Sender{ID: "s2"}, Words: "I am done."})
	silent, looks := replyMsg("a1", "", "nothing to add"), replyMsg("a1", "I look.", "")
	spaces := replyMsg("a1", "\n\n", "")
	for name, tc := range map[string]struct {
		prompt  models.Message
		replies []models.Message
		steer   bool
		want    int
	}{
		"reasoning alone":         {prompt: person, replies: []models.Message{silent}, want: 1},
		"spaces alone":            {prompt: person, replies: []models.Message{spaces}, want: 1},
		"a word before the end":   {prompt: person, replies: []models.Message{looks, silent}, want: 0},
		"a message after a word":  {prompt: person, replies: []models.Message{looks, silent}, steer: true, want: 1},
		"another Session's words": {prompt: session, replies: []models.Message{silent}, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			q := newSeq()
			s := timeline.New()
			s.Apply(core.RunStarted{Header: q.stored()})
			s.Apply(core.MessageCommitted{Header: q.stored(), Message: tc.prompt})
			for i, reply := range tc.replies {
				if i > 0 && tc.steer {
					s.Apply(core.MessageCommitted{Header: q.stored(), Message: userMsg("m2", "and the folders"), Source: core.MessageSourceSteer})
				}
				reply.ID += models.MessageID(rune('0' + i))
				s.Apply(core.ReplyEnded{Header: q.stored(), Message: reply})
			}
			s.Apply(core.RunEnded{Header: q.stored(), Status: core.RunStatusCompleted})
			got := 0
			for _, item := range s.Items() {
				if item.Kind == timeline.ItemRunEnd {
					got++
				}
			}
			if got != tc.want {
				t.Errorf("%d run_end Items, want %d", got, tc.want)
			}
		})
	}
}
