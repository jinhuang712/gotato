package window

import (
	"crypto/rand"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// submissions follows the messages sent from here until it is known whether they
// arrived. The Daemon's answer says so, and when none came the stream may: a Run
// names the request that started it, and a message out of its queue is told by its
// text.
type submissions struct {
	// asked are those the Daemon has not answered, in the order they were sent.
	asked []*submission
	// queued are the messages whose place in a queue the Daemon named, until a Run
	// takes them, so that no other message with the same text is taken for them.
	queued map[models.MessageID]bool
	// unsent is App.unsent, which holds those with no answer.
	unsent *ui.Signal[[]unsent]
}

// submission is a message the Daemon was asked to take, and whether the stream
// showed that it did.
type submission struct {
	unsent

	arrived bool
}

func newSubmissions(list *ui.Signal[[]unsent]) *submissions {
	return &submissions{queued: map[models.MessageID]bool{}, unsent: list}
}

// begin follows p from now on, a message for a conversation that is "" while it is
// still to be made, and gives it the request by which its Run is found.
func (l *submissions) begin(session string, p *contract.Prompt) {
	p.RequestID = rand.Text()
	l.asked = append(l.asked, &submission{session: session, text: p.Text, files: p.Attachments, request: p.RequestID})
}

// answered ends the wait for the Daemon's answer about a request, and reports
// whether the stream showed the message meanwhile.
func (l *submissions) answered(request string) (arrived bool) {
	at := slices.IndexFunc(l.asked, func(m *submission) bool { return m.request == request })
	if at < 0 {
		return false
	}
	arrived = l.asked[at].arrived
	l.asked = slices.Delete(l.asked, at, at+1)
	return arrived
}

// runsStarted takes note of the messages whose requests started Runs in events.
func (l *submissions) runsStarted(events []core.Event) {
	for _, e := range events {
		if start, ok := e.(core.RunStarted); ok && start.RequestID != "" {
			l.arrived(func(m *unsent) bool { return m.request == start.RequestID })
		}
	}
}

// committed takes note of a message that a Run of the conversation took out of its
// queue: one that the Daemon did not name to the window may be one whose answer is
// missing.
func (l *submissions) committed(session string, e core.MessageCommitted) {
	if l.queued[e.Message.ID] {
		delete(l.queued, e.Message.ID)
		return
	}
	if e.Source == core.MessageSourcePrompt {
		return
	}
	text, _ := contract.SplitAttachments(models.TextOf(e.Message))
	key := sentKey(text)
	l.arrived(func(m *unsent) bool { return (m.session == session || m.session == "") && sentKey(m.text) == key })
}

// arrived notes that the first message that is one arrived, and takes it out of
// those that wait for the person to say what becomes of them.
func (l *submissions) arrived(is func(m *unsent) bool) {
	all := l.unsent.Peek()
	if at := slices.IndexFunc(all, func(m unsent) bool { return m.unsure() && is(&m) }); at >= 0 {
		l.unsent.Set(slices.Delete(slices.Clone(all), at, at+1))
		return
	}
	for _, m := range l.asked {
		if !m.arrived && is(&m.unsent) {
			m.arrived = true
			return
		}
	}
}
