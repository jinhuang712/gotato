package harness

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// taskPollEvery is how often the tasks are counted while a Client listens.
const taskPollEvery = time.Second

// noticeClient coalesces pending notice kinds per SSE subscriber so bursty
// updates to one notice kind never drop another distinct notice kind.
type noticeClient struct {
	mu      sync.Mutex
	pending map[string]struct{}
	wake    chan struct{}
	closed  bool
}

func newNoticeClient() *noticeClient {
	return &noticeClient{pending: map[string]struct{}{}, wake: make(chan struct{}, 1)}
}

// note has the Client told that kind changed.
func (c *noticeClient) note(kind string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.pending[kind] = struct{}{}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// drain takes what the Client was not told of yet, and reports false once it is
// closed and nothing is left.
func (c *noticeClient) drain() ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) == 0 {
		return nil, !c.closed
	}
	kinds := slices.Sorted(maps.Keys(c.pending))
	clear(c.pending)
	return kinds, true
}

func (c *noticeClient) close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.wake)
	c.mu.Unlock()
}

// hub sends notices to the Clients on RouteEvents.
type hub struct {
	tasks    TaskSource
	mu       sync.Mutex
	clients  map[*noticeClient]struct{}
	stopPoll chan struct{}
	closed   bool
}

func newHub(tasks TaskSource) *hub {
	return &hub{tasks: tasks, clients: map[*noticeClient]struct{}{}}
}

// join adds a Client, or reports false once the hub is closed.
func (b *hub) join() (*noticeClient, bool) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, false
	}
	client := newNoticeClient()
	b.clients[client] = struct{}{}
	var stop chan struct{}
	if len(b.clients) == 1 && b.tasks != nil {
		stop = make(chan struct{})
		b.stopPoll = stop
	}
	b.mu.Unlock()
	if stop != nil {
		// [CONCURRENCY] the tasks are counted before the poll starts and with no lock held, so that a change after the Client joined is seen and the task source never waits on the hub.
		go b.poll(stop, b.look())
	}
	return client, true
}

// leave removes a Client.
func (b *hub) leave(client *noticeClient) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.clients[client]; !ok {
		return
	}
	delete(b.clients, client)
	client.close()
	if len(b.clients) == 0 {
		b.stopPolling()
	}
}

// stopPolling ends the poll of the tasks; the caller holds mu.
func (b *hub) stopPolling() {
	if b.stopPoll != nil {
		close(b.stopPoll)
		b.stopPoll = nil
	}
}

// count is the number of Clients.
func (b *hub) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.clients)
}

// send tells every Client that kind changed.
func (b *hub) send(kind string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for client := range b.clients {
		client.note(kind)
	}
}

// close ends every Client's stream and admits no new one.
func (b *hub) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for client := range b.clients {
		client.close()
	}
	clear(b.clients)
	b.stopPolling()
}

// taskCount is how many background tasks there are and how many of them run.
type taskCount struct{ all, running int }

// look counts the tasks.
func (b *hub) look() taskCount {
	return taskCount{len(b.tasks.Tasks()), b.tasks.Running()}
}

// poll sends tasks whenever the count of tasks or of running tasks changes,
// from last on, until stop. A task that starts as another ends leaves the
// running count as it was, and only the count of all changes.
func (b *hub) poll(stop <-chan struct{}, last taskCount) {
	tick := time.NewTicker(taskPollEvery)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			if now := b.look(); now != last {
				last = now
				b.send(contract.NoticeTasks)
			}
		}
	}
}
