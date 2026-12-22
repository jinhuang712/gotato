package window

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// heldOrder is the order the list keeps while the pointer moves over it: the
// pinned conversations as they stand, and when every conversation last
// changed. A card that a change sends elsewhere then never slides out from
// under a click.
type heldOrder struct {
	pinned []string
	clock  map[string]time.Time
}

// holdRest is how long a pointer at rest still holds the list. A pointer
// parked on the sidebar while the person types holds nothing.
const holdRest = 1500 * time.Millisecond

// orderHold keeps the list's order still while the pointer moves over it,
// until the pointer leaves or rests.
type orderHold struct {
	held   *ui.Signal[*heldOrder]
	cancel func()
}

// newOrderHold returns a hold that holds nothing.
func newOrderHold() orderHold {
	return orderHold{held: ui.NewSignal[*heldOrder](nil), cancel: func() {}}
}

// holdOrder is called as the pointer moves over the list: it keeps the order
// on screen, and lets it go once the pointer has rested for holdRest.
func (a *App) holdOrder(c *ui.Context, shown []sideItem) {
	if a.hold.held.Peek() == nil {
		h := &heldOrder{clock: map[string]time.Time{}}
		for _, it := range shown {
			if it.kind == itemRow && it.pinned {
				h.pinned = append(h.pinned, it.row.ID)
			}
		}
		for _, s := range a.sessions.Peek() {
			h.clock[s.ID] = s.UpdatedAt
		}
		a.hold.held.Set(h)
	}
	a.hold.cancel()
	a.hold.cancel = c.After(holdRest, a.releaseOrder)
}

// releaseOrder lets the list take the order its conversations now have.
func (a *App) releaseOrder() {
	a.hold.cancel()
	a.hold.cancel = func() {}
	a.hold.held.Set(nil)
}
