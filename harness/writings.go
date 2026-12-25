package harness

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
)

// writing is what a Message was written with: the AgentProfile and the encoded
// versions of its Run.
type writing struct{ agent, versions string }

// writtenAbove returns the model that wrote the last reply among messages, the
// Context of a Session that goes on from an earlier point, and the encoded
// versions its last Message was written with. Either is empty when the Context
// holds no such Message. The metadata cannot say: it names the last Run, which
// may be one the Session left out.
func writtenAbove(messages []models.Message, events []core.Event) (model, versions string) {
	with, last := writings(events), true
	for _, message := range slices.Backward(messages) {
		w, ok := with[message.ID]
		if !ok {
			continue
		}
		if last {
			versions, last = w.versions, false
		}
		if message.Role == models.RoleAssistant {
			model, _ = contract.ParseProfile(w.agent)
			return model, versions
		}
	}
	return "", versions
}

// writings returns what each message of the person, notice, and reply was
// written with.
func writings(events []core.Event) map[models.MessageID]writing {
	replay := newWritingReplay()
	for _, event := range events {
		replay.apply(event)
	}
	return replay.with
}

// writingReplay follows the Events of a Session for what each Message was written
// with. The versions of a Run count only once every notice that tells of them
// has entered the Transcript, so a fork cut before one is told of the change
// again.
type writingReplay struct {
	// with is what each Message so far was written with, by its ID.
	with map[models.MessageID]writing
	// now is what a Message that comes now is written with.
	now writing
	// staged are the versions of the last Run, told of or not.
	staged string
	// untold are the notices of the versions that wait, by the number of the
	// Event that queued them.
	untold map[uint64]models.MessageID
}

func newWritingReplay() *writingReplay {
	return &writingReplay{with: map[models.MessageID]writing{}, untold: map[uint64]models.MessageID{}}
}

func (r *writingReplay) apply(event core.Event) {
	switch e := event.(type) {
	case core.SessionCreated:
		r.created(e)
	case core.NoticeQueued:
		r.queued(e.Message, e.Number)
	case core.MetadataChanged:
		r.changed(e)
	case core.NoticeCommitted:
		r.told(e)
	case core.MessageDropped:
		r.dropped(e)
	case core.SessionRewound:
		r.rewound(e)
	case core.MessageCommitted:
		r.with[e.Message.ID] = r.now
	case core.ReplyEnded:
		r.with[e.Message.ID] = r.now
	case core.ReplyCutOff:
		r.with[e.Message.ID] = r.now
	}
}

func (r *writingReplay) created(e core.SessionCreated) {
	r.now = writing{agent: e.Metadata[contract.SessionAgent], versions: e.Metadata[contract.SessionVersions]}
	r.staged = r.now.versions
	clear(r.untold)
	for _, m := range e.Messages {
		if m.ID != "" {
			r.with[m.ID] = r.now
		}
	}
}

func (r *writingReplay) queued(notice models.Message, number uint64) {
	if notice.Notice != nil && slices.Contains(postoffice.OfOneRun(), notice.Notice.Kind) {
		r.untold[number] = notice.ID
	}
}

func (r *writingReplay) changed(e core.MetadataChanged) {
	switch e.Key {
	case contract.SessionAgent:
		r.now.agent = e.Value
	case contract.SessionVersions:
		r.staged = e.Value
		if len(r.untold) == 0 {
			r.now.versions = e.Value
		}
	}
}

func (r *writingReplay) told(e core.NoticeCommitted) {
	if _, waited := r.untold[e.Queued]; waited {
		delete(r.untold, e.Queued)
		if len(r.untold) == 0 && r.staged != "" {
			r.now.versions = r.staged
		}
	}
	r.with[e.Message.ID] = r.now
}

func (r *writingReplay) dropped(e core.MessageDropped) {
	if e.Source == core.MessageSourceNotice {
		maps.DeleteFunc(r.untold, func(_ uint64, id models.MessageID) bool { return id == e.MessageID })
	}
}

func (r *writingReplay) rewound(e core.SessionRewound) {
	clear(r.untold)
	for _, n := range e.Notices {
		r.queued(n.Message, n.Number)
	}
	r.now.versions, r.staged = "", ""
	for _, m := range slices.Backward(e.Messages) {
		if prev, ok := r.with[m.ID]; ok {
			r.now.versions = prev.versions
			return
		}
	}
}
