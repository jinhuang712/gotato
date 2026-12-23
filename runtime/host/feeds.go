package host

import (
	"context"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// feedSet is the Runner's Feeds: the Instance's own stream, and the Feeds of
// the Records in use, one per Session ID and epoch, each mirrored to it.
type feedSet struct {
	instance *core.Feed
	records  store.Records

	mu    sync.Mutex
	byKey map[feedKey]*sharedFeed
}

func newFeedSet(records store.Records) *feedSet {
	return &feedSet{instance: newInstanceFeed(), records: records, byKey: map[feedKey]*sharedFeed{}}
}

// sharedFeed is the Feed of one Record on this Instance, with the number of its
// users: whoever may write the Record, and every stream of it.
type sharedFeed struct {
	feed  *core.Feed
	users int
}

// feedKey names the Feed of one Record: its Session's ID, and its epoch. A
// Session deleted and created again under the same ID is a Record with
// another epoch, so it never shares a Feed with the old one: a stream of the
// old Record is never given the new Record's Events, and the new Record's
// streams catch up to its own last number, not to the old one's.
type feedKey struct {
	id    string
	epoch string
}

// keyOf is the key of the Feed of rec.
func keyOf(rec *record.Record) feedKey { return feedKey{rec.ID(), rec.RecordEpoch()} }

// feedUse is one user's hold on a Feed: the one that a Record's writers and
// streams share, or the own one of a Run that is not saved. The Feed is open
// until done.
type feedUse struct {
	*core.Feed

	// done gives the Feed back, once: the last user closes it.
	done func()
}

// ownFeed is the Feed of one Run whose Events are in no Record.
func ownFeed() *feedUse {
	feed := newFeed(nil)
	return &feedUse{Feed: feed, done: feed.Close}
}

// use returns the Record's Feed, made for its first user. Its Events carry
// agent's name to the Instance's stream; a user that does not know the Agent
// leaves the name as it is. A Feed catches a slow subscriber up from the store.
func (s *feedSet) use(key feedKey, agent string) *feedUse {
	s.mu.Lock()
	defer s.mu.Unlock()
	shared := s.byKey[key]
	if shared == nil {
		shared = &sharedFeed{feed: newFeed(storeSource{store: s.records, id: key.id})}
		mirrorTo(shared.feed, s.instance)
		s.byKey[key] = shared
	}
	if agent != "" {
		setLabel(shared.feed, agent)
	}
	shared.users++
	return &feedUse{Feed: shared.feed, done: sync.OnceFunc(func() { s.release(key, shared) })}
}

// release drops one user of a Record's Feed, and closes the Feed when nobody is
// left.
func (s *feedSet) release(key feedKey, shared *sharedFeed) {
	s.mu.Lock()
	shared.users--
	last := shared.users == 0
	if last {
		delete(s.byKey, key)
	}
	s.mu.Unlock()
	if last {
		shared.feed.Close()
	}
}

// publisher returns the function that hands Events a Writer wrote outside a
// live Session, such as a claim or a release, to the Record's Feed.
func (r *Runner) publisher(key feedKey, agent string) func(core.Event) {
	return func(event core.Event) {
		feed := r.feeds.use(key, agent)
		defer feed.done()
		publish(feed.Feed, event)
	}
}

// publishOpened makes the Feed of the Record writer opened the one place its
// Events go: it hands that Feed the Events the open wrote, which waited until
// the load told the Record's epoch, and sets it as the Writer's publisher, so
// the Writer sends every later write there itself, a live Session's among
// them.
func (r *Runner) publishOpened(writer *store.Writer, early []core.Event, agent string) {
	publish := r.publisher(keyOf(writer.Record()), agent)
	setPublisher(writer, publish)
	for _, event := range early {
		publish(event)
	}
}

// notice publishes an Instance Event: one that happens where no Record can take
// it. It goes to the Instance's subscribers only.
func (r *Runner) notice(event core.Event, agent string) {
	publishLabeled(r.feeds.instance, event, agent)
}

// storeSource reads a Session's stored Events again from the store, for a
// subscriber that fell behind or that starts after a number.
type storeSource struct {
	store store.Records
	id    string
}

func (s storeSource) EventsAfter(ctx context.Context, after uint64, limit int) ([]core.Event, error) {
	return store.StoredEvents(ctx, s.store, s.id, after, limit)
}

// SubscribeInstance starts a Subscription to the Instance's stream: every
// Event of every Session this Instance serves, and its own Instance Events,
// such as session_loaded and liveness_lapsed. Options keep only some of them:
// ForAgents, or core.SubscribeFilter. The stream has no single number: a
// subscriber that reads too slowly skips Events and is told how many, with an
// events_skipped Event; each stored Event names its Session and number, so what
// it missed can be read from the Record. A Run that is not saved, because it
// sets SkipSave, has no Events here.
func (r *Runner) SubscribeInstance(ctx context.Context, options ...core.SubscribeOption) (core.Subscription, error) {
	return r.feeds.instance.Subscribe(ctx, options...)
}

// ForAgents keeps only the Events of Sessions of the named Agents. The Instance
// Events that concern no Session, such as liveness_lapsed, are left out too.
func ForAgents(agents ...string) core.SubscribeOption {
	keep := map[string]bool{}
	for _, agent := range agents {
		keep[agent] = true
	}
	return subscribeLabelFilter(func(_ core.Event, label string) bool {
		return label != "" && keep[label]
	})
}

// feedSubscription gives a Session's Feed back when its Subscription ends.
type feedSubscription struct {
	core.Subscription

	once    sync.Once
	release func()
}

func (s *feedSubscription) Next(ctx context.Context) (core.Event, error) {
	event, err := s.Subscription.Next(ctx)
	if err != nil && ctx.Err() == nil {
		s.done()
	}
	return event, err
}

func (s *feedSubscription) Close() error {
	err := s.Subscription.Close()
	s.done()
	return err
}

func (s *feedSubscription) done() { s.once.Do(s.release) }
