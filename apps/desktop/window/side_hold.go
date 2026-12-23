package window

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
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

// keep is called as the pointer moves over the list: it keeps the order on
// screen, of the lines shown and the Sessions they come from, and lets it go
// once the pointer has rested for holdRest.
func (h *orderHold) keep(c *ui.Context, shown []sideItem, sessions []contract.SessionInfo) {
	if h.held.Peek() == nil {
		order := &heldOrder{clock: map[string]time.Time{}}
		for _, it := range shown {
			if it.kind == itemRow && it.pinned {
				order.pinned = append(order.pinned, it.session)
			}
		}
		for _, s := range sessions {
			order.clock[s.ID] = s.UpdatedAt
		}
		h.held.Set(order)
	}
	h.cancel()
	h.cancel = c.After(holdRest, h.release)
}

// release lets the list take the order its conversations now have.
func (h *orderHold) release() {
	h.cancel()
	h.cancel = func() {}
	h.held.Set(nil)
}
