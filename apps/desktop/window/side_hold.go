package window

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// heldOrder is the order the list keeps while the pointer moves over it: the
// pinned conversations as they stand, when every conversation last changed, and
// the days that are open. A card that a change sends elsewhere then never slides
// out from under a click.
type heldOrder struct {
	pinned []string
	clock  map[string]time.Time
	open   [dayGroups]bool
}

// orderOnScreen captures the groups, pins and activity times at the start of a hold.
func orderOnScreen(shown []sideItem, sessions []contract.SessionInfo) *heldOrder {
	order := &heldOrder{clock: make(map[string]time.Time, len(sessions))}
	for _, it := range shown {
		switch {
		case it.kind == itemRow && it.pinned:
			order.pinned = append(order.pinned, it.session)
		case it.kind == itemDay:
			order.open[it.day] = !it.folded
		}
	}
	for _, s := range sessions {
		order.clock[s.ID] = s.UpdatedAt
	}
	return order
}

// holdRest is how long a pointer at rest still holds the list. A pointer
// parked on the sidebar while the person types holds nothing.
const holdRest = 1500 * time.Millisecond

// orderHold keeps the list's order still while the pointer moves over it,
// until the pointer leaves or rests.
type orderHold struct {
	held *ui.Signal[*heldOrder]
	rest pause
}

// newOrderHold returns a hold that holds nothing.
func newOrderHold() orderHold {
	return orderHold{held: ui.NewSignal[*heldOrder](nil)}
}

// keep is called as the pointer moves over the list: it keeps the order on
// screen, of the lines shown and the Sessions they come from, and lets it go
// once the pointer has rested for holdRest.
func (h *orderHold) keep(c *ui.Context, shown []sideItem, sessions []contract.SessionInfo) {
	if h.held.Peek() == nil {
		h.held.Set(orderOnScreen(shown, sessions))
	}
	h.rest.after(c, holdRest, h.release)
}

// release lets the list take the order its conversations now have.
func (h *orderHold) release() {
	h.rest.end()
	h.held.Set(nil)
}
