package harness

import (
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/models"
)

// pinsWith is a Registry whose Pin is pin, and that has nothing for a Run. A
// nil release does nothing.
func pinsWith(pin func(session models.SessionID, workspace string) (release func(), err error)) Registry {
	return pinRegistry{pin: pin}
}

type pinRegistry struct {
	noRegistry

	pin func(models.SessionID, string) (func(), error)
}

func (r pinRegistry) Pin(session models.SessionID, workspace string) (*registry.Snapshot, func(), error) {
	release, err := r.pin(session, workspace)
	if release == nil {
		release = func() {}
	}
	return nil, release, err
}

// holding is a Registry in which the Run of a Session holds what held returns.
func holding(held func(models.SessionID) *registry.Snapshot) Registry {
	return heldRegistry{held: held}
}

type heldRegistry struct {
	noRegistry

	held func(models.SessionID) *registry.Snapshot
}

func (r heldRegistry) Held(session models.SessionID) *registry.Snapshot { return r.held(session) }
