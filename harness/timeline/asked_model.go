package timeline

import (
	"cmp"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// askedModel follows which model the requests of a Session go to, as the
// profile it runs with names it.
type askedModel struct {
	// session is the Session's model now, and run that of the Run in flight,
	// which keeps the one it started with.
	session, run string
}

func (a *askedModel) follow(e core.Event) {
	switch e := e.(type) {
	case core.SessionCreated:
		a.session, _ = contract.ParseProfile(e.Metadata[contract.SessionAgent])
	case core.MetadataChanged:
		if e.Key == contract.SessionAgent {
			a.session, _ = contract.ParseProfile(e.Value)
		}
	case core.RunStarted:
		a.run = a.session
	case core.RunEnded:
		a.run = ""
	}
}

// model is the model a request sent now goes to, or "" when the Session does not
// say.
func (a *askedModel) model() string { return cmp.Or(a.run, a.session) }
