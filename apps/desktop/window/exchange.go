package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// gapOver is the room over the row at, within its exchange: none over its first
// row, so that every message stands at the same place at the top of the view,
// and none under a row whose bar parts the two.
func (v *streamView) gapOver(at int) float32 {
	ix := v.index.Get()
	if at <= 0 || at >= len(ix.rows) || ix.exchanges[ix.in[at]].from == at || ix.rows[at-1].hasBar() {
		return 0
	}
	return streamGap
}

// gapUnder is the room under the exchange of a key, which parts it from the next.
func (v *streamView) gapUnder(key string) float32 {
	ix := v.index.Get()
	i, ok := ix.exchangeOf(key)
	if !ok || i == len(ix.exchanges)-1 || ix.rows[ix.exchanges[i].to-1].hasBar() {
		return 0
	}
	return streamGap
}

// madeExchange is what an exchange that is made is drawn in: the whole of it, and
// its rows, as high as they are whatever room the exchange has.
type madeExchange struct{ whole, rows ui.Element }

// exchange builds one message of the person with all that answers it. The
// one that has the room is at least as tall as the view.
func (a *App) exchange(v *streamView, key string) {
	var made madeExchange
	made.whole = ui.Column().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Of(s.MinHeight(v.room(key)), s.Padding(0, 0, v.gapUnder(key), 0)) }))
	made.whole.Children(func() {
		made.rows = ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.For(func() []string { return v.index.Get().rowsOf(key) }, func(row string) string { return row }, func(row string) { a.streamRow(v, row) })
		})
	})
	v.made[key] = made
	ui.OnCleanup(func() {
		if v.made[key] == made {
			delete(v.made, key)
		}
	})
}

// streamRow builds one row of the stream in the reading column: an item, or
// a run of work, under the room that parts it from the row over it. The
// row of the current match of the find field is marked and brought into view,
// and the rows the next message leaves behind are faint. A row stays made
// while its key stays: what it shows changes in its bindings.
func (a *App) streamRow(v *streamView, key string) {
	kept := &keptRow{index: v.index, key: key}
	first := ui.Untrack(kept.row)
	over := ui.NewMemo(func() float32 { return v.gapOver(kept.at()) })
	outer := ui.Row().Style(s.Justify(s.Center), s.Dynamic(func() s.Attr { return s.Padding(over.Get(), dockPad, 0, dockPad) }))
	if key != workingKey {
		outer.Style(foldsAway)
	}
	outer.Children(func() {
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(columnWidth),
			s.When(func() bool { return v.mark.Get() == key }, findMarkStyle),
			s.When(func() bool { return kept.at() >= v.left.Get() }, s.Opacity(alphaLeft)))
		v.bringFound(col, key)
		col.Children(func() {
			if first.kind == rowItem {
				a.item(v, first.item)
				return
			}
			a.work(v, key, kept.row)
		})
	})
}

// bringFound brings the row of a key into view as the find field goes to it.
func (v *streamView) bringFound(row ui.Element, key string) {
	ui.Watch(func() int {
		if found := v.found.Get(); found.key == key && (found.item == "" || found.item == key) {
			return found.move
		}
		return 0
	}, func(move, _ int) {
		if move > 0 {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
		}
	})
}

// bringFoundItem brings a specific item (such as a tool line inside a folded
// work block) into view as Find jumps to it.
func (v *streamView) bringFoundItem(el ui.Element, itemID string) {
	ui.Watch(func() int {
		if found := v.found.Get(); found.item == itemID && found.key != itemID {
			return found.move
		}
		return 0
	}, func(move, _ int) {
		if move > 0 {
			el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
		}
	})
}

// keptRow reads a row that is made, and where it is.
//
// [IMPORTANT] a row that folds away is no longer among the rows: it shows what it last showed until it is gone.
type keptRow struct {
	index  *ui.Memo[streamIndex]
	key    string
	last   streamRow
	lastAt int
}

// now is the row as it is, or as it last was, and its place among the rows. A
// binding that calls it follows the rows.
func (k *keptRow) now() (streamRow, int) {
	ix := k.index.Get()
	if i, ok := ix.at[k.key]; ok {
		k.last, k.lastAt = ix.rows[i], i
	}
	return k.last, k.lastAt
}

// row is the row of now.
func (k *keptRow) row() streamRow {
	row, _ := k.now()
	return row
}

// at is the place of now.
func (k *keptRow) at() int {
	_, at := k.now()
	return at
}

// foldsAway is how a row leaves when the work over it takes it in: its room
// closes, as a fold closes.
var foldsAway = s.Of(s.Exit(s.Collapse(true), s.Opacity(0)), ui.Animate(&ui.Transition{Animation: foldMotion}))

// streamIndex is the rows of the stream, their keys, and where each key is
// among them.
type streamIndex struct {
	rows []streamRow
	keys []string
	at   map[string]int
	// exchanges are the rows by the message of the person they answer,
	// messages the key of the first row of each, and in the exchange of each
	// row.
	exchanges []exchange
	messages  []string
	in        []int
}

// exchange is a message of the person and the rows that answer it, or the
// rows before the first message: those at from and after it, up to to.
type exchange struct{ from, to int }

// indexRows indexes rows.
func indexRows(rows []streamRow) streamIndex {
	ix := streamIndex{rows: rows, keys: make([]string, len(rows)), at: make(map[string]int, len(rows)), in: make([]int, len(rows))}
	for i, r := range rows {
		key := r.key()
		if i == 0 || r.asks() {
			ix.exchanges = append(ix.exchanges, exchange{from: i})
			ix.messages = append(ix.messages, key)
		}
		n := len(ix.exchanges) - 1
		ix.exchanges[n].to = i + 1
		ix.keys[i], ix.at[key], ix.in[i] = key, i, n
	}
	return ix
}

// exchangeOf is the place of the exchange a row is in, and whether the row is
// among them.
func (ix streamIndex) exchangeOf(key string) (int, bool) {
	i, ok := ix.at[key]
	if !ok {
		return 0, false
	}
	return ix.in[i], true
}

// newest is the key of the last message of the person, or "" for none.
func (ix streamIndex) newest() string {
	n := len(ix.exchanges)
	if n == 0 || !ix.rows[ix.exchanges[n-1].from].asks() {
		return ""
	}
	return ix.messages[n-1]
}

// rowsOf is the keys of the rows of the exchange of a key.
func (ix streamIndex) rowsOf(key string) []string {
	i, ok := ix.exchangeOf(key)
	if !ok {
		return nil
	}
	return ix.keys[ix.exchanges[i].from:ix.exchanges[i].to]
}

// findMarkStyle gives the row of the current match the ground of a selected
// row, reaching past its edges so that its text does not move.
var findMarkStyle = s.Of(s.Background(colors.fill2), s.Radius(radiusControl), s.Margin(-gapTight, -gapLoose), s.Padding(gapTight, gapLoose))
