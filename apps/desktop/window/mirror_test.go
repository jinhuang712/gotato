package window

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// mirrorRig is a mirror of a list of words. The Daemon answers a read with what
// reads gives, and a change with what the channel of its word gives.
type mirrorRig struct {
	t      *testing.T
	posts  chan func()
	reads  chan []string
	taken  map[string]chan error
	mirror *mirror[[]string]
	failed []error
}

func newMirrorRig(t *testing.T, said ...string) *mirrorRig {
	t.Helper()
	r := &mirrorRig{t: t, posts: make(chan func(), 16), reads: make(chan []string), taken: map[string]chan error{}}
	d := &daemon{backend: &fakeDaemon{}, ctx: t.Context(), post: func(fn func()) { r.posts <- fn }}
	r.mirror = newMirror(d, always(func(_ Backend, ctx context.Context) ([]string, error) {
		if ctx.Err() != nil {
			return []string{"late"}, nil
		}
		select {
		case said := <-r.reads:
			return said, nil
		case <-ctx.Done():
			return []string{"late"}, nil
		}
	}), func(error) {})
	r.mirror.hear(said)
	return r
}

// add adds a word, as a change that waits for the Daemon.
func (r *mirrorRig) add(word string) {
	answer := make(chan error)
	r.taken[word] = answer
	r.mirror.change(change[[]string]{key: word, show: func(words []string) []string {
		return append(slices.Clip(words), word)
	}, send: func(Backend, context.Context) error { return <-answer }}, func(err error) { r.failed = append(r.failed, err) })
}

// answer has the Daemon take the change of a word, or refuse it with err.
func (r *mirrorRig) answer(word string, err error) {
	r.taken[word] <- err
	r.run()
}

// read has the Daemon answer the read under way.
func (r *mirrorRig) read(said ...string) {
	r.reads <- said
	r.run()
}

// run takes posts until something was taken that is not the answer of a read
// that was dropped.
func (r *mirrorRig) run() {
	before := r.mirror.words.Peek() + len(r.failed)
	for r.mirror.words.Peek()+len(r.failed) == before {
		(<-r.posts)()
	}
}

func (r *mirrorRig) wants(when string, want ...string) {
	r.t.Helper()
	if got := r.mirror.Peek(); !slices.Equal(got, want) {
		r.t.Errorf("%s: the mirror shows %q, want %q", when, got, want)
	}
}

// A change shows at once and stays once the Daemon took it.
func TestAMirrorShowsAChangeAtOnce(t *testing.T) {
	r := newMirrorRig(t, "a")
	r.add("b")
	r.wants("on its way", "a", "b")
	if !r.mirror.waits("b") || r.mirror.waits("a") {
		t.Error("the mirror does not tell which change waits")
	}
	r.answer("b", nil)
	r.wants("taken", "a", "b")
	if r.mirror.waits("b") {
		t.Error("the change still waits after its answer")
	}
	r.read("a", "b", "c")
	r.wants("read again", "a", "b", "c")
}

// A refused change goes, and no other goes with it.
func TestAMirrorDropsARefusedChangeAlone(t *testing.T) {
	r := newMirrorRig(t, "a")
	r.add("b")
	r.add("c")
	refused := errors.New("refused")
	r.answer("b", refused)
	r.wants("the first was refused", "a", "c")
	if len(r.failed) != 1 || !errors.Is(r.failed[0], refused) {
		t.Errorf("who asked was told %v", r.failed)
	}
	r.answer("c", nil)
	r.wants("the second was taken", "a", "c")
	if !slices.Equal(r.mirror.said, []string{"a", "c"}) {
		t.Errorf("the Daemon's word is held as %q", r.mirror.said)
	}
}

// What the Daemon answers meanwhile lies under a change that waits, and what it
// was asked before a change was taken is dropped.
func TestAMirrorTakesNoOldAnswer(t *testing.T) {
	r := newMirrorRig(t, "a")
	r.mirror.reload()
	r.add("b")
	r.read("a", "x")
	r.wants("read while the change waits", "a", "x", "b")
	r.mirror.reload()
	r.answer("b", nil)
	r.wants("taken while a read is under way", "a", "x", "b")
	r.read("a", "x", "b")
	r.wants("read after", "a", "x", "b")
}

// What another answer told is not lost to a read that was under way.
func TestAMirrorAsksAgainForWhatItLearned(t *testing.T) {
	r := newMirrorRig(t, "a")
	r.mirror.reload()
	r.mirror.learn(func(words []string) []string { return append(slices.Clip(words), "b") })
	r.wants("learned", "a", "b")
	r.read("a", "b")
	r.wants("read again", "a", "b")
}
