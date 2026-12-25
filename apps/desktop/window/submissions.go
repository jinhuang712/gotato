package window

import (
	"crypto/rand"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// submissions follows the messages sent from here until it is known whether they
// arrived. The Daemon's answer says so, and when none came the stream may: a Run
// names the request that started it, and a message that waits the one that sent it.
type submissions struct {
	// asked are those the Daemon has not answered, in the order they were sent.
	asked []*submission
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
	return &submissions{unsent: list}
}

// begin follows p from now on, a message for a conversation that is "" while it is
// still to be made, and gives it the request by which the stream names it.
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

// heard takes note of the messages whose requests the Events name.
func (l *submissions) heard(events []core.Event) {
	for _, e := range events {
		switch e := e.(type) {
		case core.RunStarted:
			l.arrived(e.RequestID)
		case core.MessageQueued:
			l.arrived(e.RequestID)
		}
	}
}

// arrived notes that the message of a request arrived, and takes it out of those
// that wait for the person to say what becomes of them.
func (l *submissions) arrived(request string) {
	if request == "" {
		return
	}
	for _, m := range l.asked {
		if m.request == request {
			m.arrived = true
			return
		}
	}
	all := l.unsent.Peek()
	if at := slices.IndexFunc(all, func(m unsent) bool { return m.request == request }); at >= 0 {
		l.unsent.Set(slices.Delete(slices.Clone(all), at, at+1))
	}
}
