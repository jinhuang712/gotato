package store

import "time"

// timedRow is a Liveness row and when it expires. It is what both stores keep,
// and its JSON is the file of a row.
type timedRow struct {
	Row     InstanceRow `json:"row"`
	Expires time.Time   `json:"expires"`
}

func (t timedRow) expired(now time.Time) bool { return !now.Before(t.Expires) }

// state is what the row says of the Instance id. The zero row is of an Instance
// nobody knows, which is not alive.
func (t timedRow) state(id string, now time.Time) InstanceState {
	return InstanceState{ID: id, Alive: !t.expired(now), Draining: t.Row.Draining, Address: t.Row.Address}
}
