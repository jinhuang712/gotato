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
	// lines holds the line of each key.
	lines map[string]*line
	// words counts how often the Daemon gave its word.
	words *ui.Signal[int]
	// reading is the question under way, asked over the connection numbered link,
	// and again says that something changed since.
	reading asking
	link    int
	again   bool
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
}

// newMirror returns a mirror of what the Daemon has not said yet.
func newMirror[T any](d *daemon, question func() daemonCall[T], answered func(err error)) *mirror[T] {
	var none T
	return &mirror[T]{daemon: d, question: question, answered: answered, shown: ui.NewSignalFunc(none, nil), lines: map[string]*line{}, words: ui.NewSignal(0)}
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

// reload asks the Daemon again, since something may have changed there. A
// question under way goes on, and the next follows its answer: that answer may
// be older than the change, and is newer than what shows.
func (m *mirror[T]) reload() {
	// [LIVENESS] a question dropped at every word of a change is never answered while the words come faster than the answers.
	if m.comes() {
		m.again = true
		return
	}
	m.ask()
}

// comes reports whether an answer is on its way.
func (m *mirror[T]) comes() bool {
	// [LIVENESS] a question put before the connection dropped may never be answered, and is not waited for.
	return m.reading.waits() && m.link == *m.daemon.links
}

// ask asks the Daemon now. A question under way is dropped, for one who may not
// take its answer: it was another question, or a change came after it.
func (m *mirror[T]) ask() {
	m.again, m.link = false, *m.daemon.links
	fetch(m.reading.next(m.daemon), m.question(), func(said T, err error) {
		m.reading.drop()
		if err == nil {
			m.hear(said)
		}
		m.answered(err)
		if m.again {
			m.ask()
		}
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
		m.ask()
	}
}

// change shows c at once and sends it, after the changes of the same thing that
// wait, so that the last one the person made is the last the Daemon takes. then
// runs once the Daemon answered, and takes why the change was refused to
// whoever asked for it. What the Daemon says after it is read again either way.
func (m *mirror[T]) change(c change[T], then func(err error)) {
	waits := &c
	m.waiting = append(m.waiting, waits)
	m.lay()
	tellInOrder(m.daemon, m.lineOf(c.key), c.send, func(err error) {
		m.waiting = slices.DeleteFunc(m.waiting, func(w *change[T]) bool { return w == waits })
		if err == nil && c.show != nil {
			m.said = c.show(m.said)
		}
		m.lay()
		then(err)
		// [DATA-LOSS] an answer under way may not know the change yet.
		m.ask()
	})
}

// lineOf is the line of the changes of what key names. The changes with no key
// are of nothing in common, and each has a line to itself.
func (m *mirror[T]) lineOf(key string) *line {
	if key == "" {
		return new(line)
	}
	l := m.lines[key]
	if l == nil {
		l = new(line)
		m.lines[key] = l
	}
	return l
}

// waits reports whether a change of what key names is on its way. A binding that
// calls it follows the mirror.
func (m *mirror[T]) waits(key string) bool {
	m.shown.Get()
	return slices.ContainsFunc(m.waiting, func(c *change[T]) bool { return key != "" && c.key == key })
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
