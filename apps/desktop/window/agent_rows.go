package window

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// This file says what the sub-agents of a conversation change about its rows. A
// sub-agent is a tool call with a life of its own: one in the background works on
// after the Run that started it, and its report starts another Run. To the person
// both Runs are one piece of work, from the question to the answer.

// delegation is a sub-agent as the rows of its conversation depend on it.
type delegation struct {
	// id is its Session, and "" until the Daemon says it.
	id string
	// runs says that it works, and owes that its conversation is still to hear how
	// that ends.
	runs, owes bool
}

// delegations gives the sub-agent that a tool call started, and false for a call
// that started none.
type delegations func(t *timeline.ToolCall) (delegation, bool)

// count is how many sub-agents the calls among items started.
func (d delegations) count(items []*timeline.Item) int {
	n := 0
	for _, it := range items {
		if it.Kind == timeline.ItemTool {
			if _, ok := d(it.Tool); ok {
				n++
			}
		}
	}
	return n
}

// reports reports whether an item is the report of a sub-agent in the background.
func reports(it *timeline.Item) bool {
	return it.Kind == timeline.ItemUser && it.From != nil && it.From.Kind == contract.SenderHelper
}

// asks reports whether an item begins an exchange: a message, and no report.
func asks(it *timeline.Item) bool { return it.Kind == timeline.ItemUser && !reports(it) }

// part is the items that answer one message, or a report that the work over it
// does not account for.
type part struct {
	// head is the message or the report, and nil for what comes before the first.
	head  *timeline.Item
	items []*timeline.Item
	// calls are the sub-agents started in it, and told says that a report of one
	// came in it.
	calls []delegation
	told  bool
	// heard are the sub-agents whose report came, wherever that was.
	heard map[string]bool
	// after is how many items came before the last of those reports.
	after int
	// runs says that the Run which goes is one of the part.
	runs bool
}

// partsOf parts the items of a conversation. The report of a sub-agent goes on
// with the part that started it, whose card says how it ended, so the report is
// none of the items. One that comes later stands for itself: the answers over it
// were given without it. One that a Run took in on its way is part of its work.
func partsOf(items []*timeline.Item, spawned delegations) []part {
	heard := map[string]bool{}
	parts := []part{{heard: heard}}
	from := 0
	for i, it := range items {
		p := &parts[len(parts)-1]
		if reports(it) {
			heard[it.From.ID] = true
		}
		switch {
		case reports(it) && p.started(it.From.ID):
			p.items = append(slices.Clip(p.items), items[from:i]...)
			from, p.after, p.told = i+1, len(p.items), true
		case asks(it), reports(it) && it.StartsRun:
			p.end(items[from:i])
			parts, from = append(parts, part{head: it, heard: heard}), i+1
		case it.Kind == timeline.ItemTool && spawned != nil:
			if d, ok := spawned(it.Tool); ok {
				p.calls = append(p.calls, d)
			}
		}
	}
	parts[len(parts)-1].end(items[from:])
	return parts
}

// end adds the last items of a part. Most parts have no report, and share the items
// of the conversation.
func (p *part) end(items []*timeline.Item) {
	if p.items == nil {
		p.items = items
		return
	}
	p.items = append(p.items, items...)
}

// started reports whether the sub-agent id was started in the part.
func (p *part) started(id string) bool {
	return id != "" && slices.ContainsFunc(p.calls, func(d delegation) bool { return d.id == id })
}

// goesOn reports whether a sub-agent holds the work of the part open. In the last
// part that is each one that works. Work with a later message under it was done with
// those that ended, and is open for the reports it has yet to get.
func (p *part) goesOn(last bool) bool {
	return slices.ContainsFunc(p.calls, func(d delegation) bool {
		return d.owes && !p.heard[d.id] || last && d.runs
	})
}

// rows are the rows of a part, up to next.
func (p *part) rows(next *timeline.Item, run timeline.Run, spawned delegations) []streamRow {
	if len(p.calls) == 0 {
		return runRows(p.items, next, run)
	}
	var rows []streamRow
	p.runs = next == nil && run.Running
	switch {
	case p.goesOn(next == nil):
		rows = p.openRows()
	case !p.told:
		rows = runRows(p.items, next, run)
	case p.runs:
		rows = p.goingRows()
	default:
		rows = p.endedRows()
	}
	for i := range rows {
		if rows[i].kind == rowWork && p.head != nil {
			rows[i].since = p.head.At
		}
		rows[i].agents = spawned.count(rows[i].work)
	}
	return rows
}

// said is the index of the last thing the model said to the person since the last
// report, or -1.
func (p *part) said() int {
	at := lastFunc(p.items, func(it *timeline.Item) bool {
		return isText(it) && (!it.Labeled || it.Phase == models.TextPhaseAnswer)
	})
	if at < p.after {
		return -1
	}
	return at
}

// openRows are the rows of work that a sub-agent holds open. It stays unfolded, and
// what the model said stands under it until the work goes on past that.
func (p *part) openRows() []streamRow {
	work, after := p.items, []*timeline.Item(nil)
	if !p.runs {
		work, after = trailing(p.items)
	}
	if n := lastFunc(work, (*timeline.Item).OfModel); n >= 0 && isText(work[n]) && (!p.runs || n == p.said()) {
		work, after = p.items[:n], p.items[n:]
	}
	return append([]streamRow{{kind: rowWork, work: work, live: true}}, each(after)...)
}

// goingRows are the rows of work that goes on after a report, as lastRows has them:
// one run of work until the model speaks.
func (p *part) goingRows() []streamRow {
	said := p.said()
	if said < 0 {
		return []streamRow{{kind: rowWork, work: p.items, live: true}}
	}
	rows := append(settled(p.items[:said], saidAt(p.items[said])), streamRow{item: p.items[said]})
	if rest := p.items[said+1:]; len(rest) > 0 {
		rows = append(rows, streamRow{kind: rowWork, work: rest, live: true})
	}
	return rows
}

// endedRows are the rows of work that is over: one run of it, with the last thing
// the model said under it.
func (p *part) endedRows() []streamRow {
	until := lastAt(p.items)
	if at := lastFunc(p.items, (*timeline.Item).OfModel); at >= 0 {
		until = saidAt(p.items[at])
	}
	return endedRows(p.items, until)
}

// began is when the work of a row began, for one that says how long it took.
func (r streamRow) began() time.Time {
	if !r.since.IsZero() || len(r.work) == 0 {
		return r.since
	}
	return r.work[0].At
}
