package window

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// rowKind is what a row of the stream is.
type rowKind int

const (
	// rowItem is an item that stands alone, as something the person or the
	// model said, rowWork a run of work, and rowRules the rules of an answer
	// that took no work.
	rowItem rowKind = iota
	rowWork
	rowRules
)

// streamRow is one row of the stream.
type streamRow struct {
	kind rowKind
	// item is the item of a rowItem.
	item *timeline.Item
	// work is the lines of a run of work, in order: tool calls, reasoning,
	// and what the model said on the way. It is empty while a Run has
	// started and done nothing yet.
	work []*timeline.Item
	// until is when the work ended, and zero for work that goes on.
	until time.Time
	// live says the work is going on.
	live bool
	// parted says a line parts the row from the reply under it.
	parted bool
	// rules are what the model was given to keep to for the answer the work
	// led to, or, in a rowRules, for the answer over names.
	rules []timeline.Rule
	over  string
}

// workingKey names the row of a Run that has started and done nothing yet, or
// nothing but compact.
const workingKey = "working"

// key names a row for the list.
func (r streamRow) key() string {
	switch {
	case r.kind == rowItem:
		return r.item.ID
	case r.kind == rowRules:
		return "rules-" + r.over
	case len(r.work) > 0 && r.work[0].ID != compactingID:
		return "work-" + r.work[0].ID
	}
	return workingKey
}

// asks reports whether a row is a message of the person.
func (r streamRow) asks() bool { return r.kind == rowItem && r.item.Kind == timeline.ItemUser }

// answers reports whether a row is something the model said.
func (r streamRow) answers() bool { return r.kind == rowItem && isText(r.item) }

// folds reports whether a run of work folds to the line that says how long
// it took. A thought alone is such a line already, and so are rules alone.
func (r streamRow) folds() bool {
	return r.kind == rowWork && (r.live || len(r.work) != 1 || r.work[0].Kind != timeline.ItemThinking)
}

// streamRows groups a conversation's items into rows, so that what a Run
// leaves is one run of work and the final reply under it. Between two
// messages, every tool call, every thought and all the model said on the way
// is that work.
func streamRows(items []*timeline.Item, run timeline.Run) []streamRow {
	items = visibleStreamItems(items)
	var rows []streamRow
	for len(items) > 0 {
		n := slices.IndexFunc(items, stands)
		if n < 0 {
			rows = append(rows, lastRows(items, run)...)
			break
		}
		rows = append(rows, rowsBefore(items[:n], items[n])...)
		rows = append(rows, streamRow{item: items[n]})
		items = items[n+1:]
	}
	for i := range rows[:max(0, len(rows)-1)] {
		rows[i].parted = rows[i].kind == rowWork && rows[i+1].answers()
	}
	if run.Running && waits(rows) {
		rows = append(rows, streamRow{kind: rowWork, live: true})
	}
	return withRules(rows)
}

// visibleStreamItems omits model-facing reply_cut_off notices from the
// conversation stream; cut-off replies and Run end rows already show a single
// human-facing status cue, while Context inspection retains the raw notice.
func visibleStreamItems(items []*timeline.Item) []*timeline.Item {
	if !slices.ContainsFunc(items, isCutOffNotice) {
		return items
	}
	out := make([]*timeline.Item, 0, len(items))
	for _, it := range items {
		if !isCutOffNotice(it) {
			out = append(out, it)
		}
	}
	return out
}

func isCutOffNotice(it *timeline.Item) bool {
	return it.Kind == timeline.ItemNotice && it.NoticeKind == core.NoticeReplyCutOff
}

// stands reports whether an item is always a row of its own: a message of the
// person, an answer, and the end of a Run that did not complete.
func stands(it *timeline.Item) bool {
	return it.Kind == timeline.ItemUser || it.Kind == timeline.ItemRunEnd || (it.Kind == timeline.ItemReply && it.Phase == models.TextPhaseAnswer)
}

// lastRows are the rows of the items after the last one that stands. While
// the Run goes, what the model said last stands under the work before it,
// and the work since goes on under that: whether the model goes on working
// after a text is known only later, and work folded once never opens again
// by itself.
func lastRows(items []*timeline.Item, run timeline.Run) []streamRow {
	if !run.Running {
		return endedRows(items, lastAt(items))
	}
	said := lastFunc(items, func(it *timeline.Item) bool { return it.Kind == timeline.ItemReply && !it.Labeled })
	var rows []streamRow
	if said >= 0 {
		rows = append(settled(items[:said], items[said].At), streamRow{item: items[said]})
	}
	if rest := items[said+1:]; len(rest) > 0 {
		rows = append(rows, streamRow{kind: rowWork, work: rest, live: true})
	}
	return rows
}

// rowsBefore are the rows of the items before next, which stands.
func rowsBefore(items []*timeline.Item, next *timeline.Item) []streamRow {
	switch {
	case next.Kind == timeline.ItemReply:
		return settled(items, next.At)
	case next.Kind == timeline.ItemRunEnd:
		return endedRows(items, next.At)
	case next.StartsRun:
		return endedRows(items, lastAt(items))
	}
	// A message taken in the middle of a Run: the model goes on working, and
	// of what it said only a reply that the message cut off stands.
	if said := lastFunc(items, isText); said >= 0 && items[said].Phase != "" {
		work, after := trailing(items)
		return append(settled(work, lastAt(work)), each(after)...)
	}
	return endedRows(items, lastAt(items))
}

// endedRows are the rows of a Run that ended with no answer: what the model
// said last stands as its reply, under all of the work.
func endedRows(items []*timeline.Item, until time.Time) []streamRow {
	work, after := trailing(items)
	said := lastFunc(work, isText)
	if said < 0 {
		return append(settled(work, until), each(after)...)
	}
	rest := slices.Concat(work[:said], work[said+1:])
	return slices.Concat(settled(rest, until), each(work[said:said+1]), each(after))
}

// settled is work that is over, as one row. Notices and compactions with no
// work among them are rows of their own.
func settled(items []*timeline.Item, until time.Time) []streamRow {
	if !slices.ContainsFunc(items, (*timeline.Item).OfModel) {
		return each(items)
	}
	return []streamRow{{kind: rowWork, work: items, until: until}}
}

// trailing parts the notices and the compactions at the end of items, which
// tell of what came before them, from the rest.
func trailing(items []*timeline.Item) (work, after []*timeline.Item) {
	n := lastFunc(items, (*timeline.Item).OfModel) + 1
	return items[:n], items[n:]
}

// each makes every item a row of its own.
func each(items []*timeline.Item) []streamRow {
	rows := make([]streamRow, len(items))
	for i, it := range items {
		rows[i].item = it
	}
	return rows
}

// isText reports whether an item is something the model said.
func isText(it *timeline.Item) bool { return it.Kind == timeline.ItemReply }

// lastFunc is the index of the last item for which is holds, or -1.
func lastFunc(items []*timeline.Item, is func(*timeline.Item) bool) int {
	for i, it := range slices.Backward(items) {
		if is(it) {
			return i
		}
	}
	return -1
}

// lastAt is the time of the last item, or zero for none.
func lastAt(items []*timeline.Item) time.Time {
	if len(items) == 0 {
		return time.Time{}
	}
	return items[len(items)-1].At
}

// waits reports whether a Run that goes shows nothing of it at the end of
// the rows: no live work, and no reply being written.
func waits(rows []streamRow) bool {
	if len(rows) == 0 {
		return true
	}
	last := rows[len(rows)-1]
	return !last.live && (last.kind != rowItem || !last.item.Streaming)
}
