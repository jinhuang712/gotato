package window

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"
)

// mirror is what the Daemon last said of one thing, shown with the changes that
// it has not answered yet laid over it. A refused change is taken off and what
// is left shows, so nobody has to undo one. Like all of the window's state it is
// used on the UI thread alone.
type mirror[T any] struct {
	daemon *daemon
	// question gives what to ask the Daemon now.
	question func() daemonCall[T]
	// answered follows each answer to the question, and says why there was none.
	answered func(err error)

	// said is the Daemon's last word, waiting the changes over it, oldest
	// first, and shown both together.
	said    T
	waiting []*change[T]
	shown   *ui.Signal[T]
	// words counts how often the Daemon gave its word.
	words *ui.Signal[int]
	// reading is the question under way.
	reading asking
}

// change is a change of what a mirror holds, on its way to the Daemon.
type change[T any] struct {
	// key names what the change is about, for a control that waits for it. The
	// changes of one key are sent in turn, and one with no key goes at once.
	key string
	// show gives what the change makes of a value, which it leaves as it was:
	// it is laid over each word of the Daemon anew. Nil shows nothing before
	// the Daemon took the change.
	show func(T) T
	send func(daemon Backend, ctx context.Context) error
	// answered takes why the change was refused, or nil, to whoever asked for it.
	answered func(err error)
}

// newMirror returns a mirror of what the Daemon has not said yet.
func newMirror[T any](d *daemon, question func() daemonCall[T], answered func(err error)) *mirror[T] {
	var none T
	return &mirror[T]{daemon: d, question: question, answered: answered, shown: ui.NewSignalFunc(none, nil), words: ui.NewSignal(0)}
}

// always is the question of a mirror that asks the same each time.
func always[T any](q daemonCall[T]) func() daemonCall[T] { return func() daemonCall[T] { return q } }

// Get is what to show. A binding that calls it follows the mirror.
func (m *mirror[T]) Get() T { return m.shown.Get() }

// Peek is Get for a handler, which follows nothing.
func (m *mirror[T]) Peek() T { return m.shown.Peek() }

// heard reports whether the Daemon gave its word yet. A binding that calls it
// follows the mirror.
func (m *mirror[T]) heard() bool { return m.words.Get() > 0 }

// reload asks the Daemon again. The question before it, if one is under way,
// is dropped: its answer may be older than a change.
func (m *mirror[T]) reload() {
	fetch(m.reading.next(m.daemon), m.question(), func(said T, err error) {
		m.reading.drop()
		if err == nil {
			m.hear(said)
		}
		m.answered(err)
	})
}

// leave drops the question under way, for a view that closes. A change on its way
// still reaches the Daemon.
func (m *mirror[T]) leave() { m.reading.drop() }

// hear takes the Daemon's word.
func (m *mirror[T]) hear(said T) { m.learn(func(T) T { return said }) }

// learn takes what another answer of the Daemon told, as a Session it made.
// Like show, edit leaves the value it is given as it was.
func (m *mirror[T]) learn(edit func(T) T) {
	m.said = edit(m.said)
	m.lay()
	// What follows the count reads what is shown.
	bump(m.words)
	// [DATA-LOSS] an answer under way may not know yet what was learned.
	if m.reading.waits() {
		m.reload()
	}
}

// change shows c at once and sends it, after the changes of the same thing that
// wait, so that the last one the person made is the last the Daemon takes. then
// runs once the Daemon answered, and takes why the change was refused to
// whoever asked for it. What the Daemon says after it is read again either way.
func (m *mirror[T]) change(c change[T], then func(err error)) {
	c.answered = then
	first := m.next(c.key) == nil
	m.waiting = append(m.waiting, &c)
	m.lay()
	if first {
		m.send(&c)
	}
}

// next is the first change of what key names that waits, or nil. The changes
// with no key are of nothing in common, and none of them is next.
func (m *mirror[T]) next(key string) *change[T] {
	i := slices.IndexFunc(m.waiting, func(c *change[T]) bool { return c.key == key })
	if key == "" || i < 0 {
		return nil
	}
	return m.waiting[i]
}

// send has the Daemon make a change, and then the next one of the same thing.
func (m *mirror[T]) send(c *change[T]) {
	tell(m.daemon, c.send, func(err error) {
		m.waiting = slices.DeleteFunc(m.waiting, func(w *change[T]) bool { return w == c })
		if err == nil && c.show != nil {
			m.said = c.show(m.said)
		}
		m.lay()
		if next := m.next(c.key); next != nil {
			m.send(next)
		}
		c.answered(err)
		m.reload()
	})
}

// waits reports whether a change of what key names is on its way. A binding that
// calls it follows the mirror.
func (m *mirror[T]) waits(key string) bool {
	m.shown.Get()
	return m.next(key) != nil
}

// lay shows the Daemon's word with the changes that wait over it.
func (m *mirror[T]) lay() {
	shown := m.said
	for _, c := range m.waiting {
		if c.show != nil {
			shown = c.show(shown)
		}
	}
	m.shown.Set(shown)
}

// bump counts a signal up, whose readers follow that something changed and not
// how often.
func bump[N int | uint64](count *ui.Signal[N]) { count.Set(count.Peek() + 1) }
