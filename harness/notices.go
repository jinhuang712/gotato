package harness

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

const (
	// keepAliveEvery is how often an idle events stream sends a comment.
	keepAliveEvery = 15 * time.Second
	// taskPollEvery is how often the tasks are counted while a Client listens.
	taskPollEvery = time.Second
	// watchBuffer is how many Events the watch of the Sessions may fall behind by.
	watchBuffer = 1024
)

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

func (c *noticeClient) send(kind string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.pending[kind] = struct{}{}
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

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
		client.send(kind)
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

// events answers GET RouteEvents with a stream of notices.
func (h *Harness) events(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, models.ErrorOf(models.CodeNotSupported, "harness: the connection cannot stream"))
		return
	}
	client, ok := h.hub.join()
	if !ok {
		writeError(w, host.ErrDraining)
		return
	}
	defer h.hub.leave(client)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if !flushSSE(rc) {
		return
	}
	h.streamNotices(w, rc, r, client)
}

func (h *Harness) streamNotices(w http.ResponseWriter, rc *http.ResponseController, r *http.Request, client *noticeClient) {
	keepAlive := time.NewTicker(keepAliveEvery)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-client.wake:
			kinds, alive := client.drain()
			if !writeNoticeFrames(w, rc, kinds) || (!open && !alive) {
				return
			}
		case <-keepAlive.C:
			if !writeAndFlushSSE(w, rc, []byte(": keepalive\n\n")) {
				return
			}
		}
	}
}

func writeNoticeFrames(w http.ResponseWriter, rc *http.ResponseController, kinds []string) bool {
	for _, kind := range kinds {
		data, err := json.Marshal(contract.Notice{Kind: kind})
		if err != nil {
			return false
		}
		frame := fmt.Appendf(nil, "event: %s\ndata: %s\n\n", kind, data)
		if !writeAndFlushSSE(w, rc, frame) {
			return false
		}
	}
	return true
}

// watchEvent selects only the Instance events observe consumes so high-volume
// streaming deltas never fill or overflow the watch buffer.
func watchEvent(event core.Event) bool {
	switch event.(type) {
	case core.ReplyEnded, core.ToolResultCommitted, core.RunStarted, core.RunEnded,
		core.SegmentClosed, core.SessionCreated, core.MetadataChanged, host.SessionDeleted:
		return true
	default:
		return false
	}
}

// watch follows every Session's Events: a Run started or ended, a title the
// tool accepted, a Segment closed, a Session created or deleted, and a title
// stored.
func (h *Harness) watch() error {
	sub, err := h.runner.SubscribeInstance(h.ctx, core.SubscribeBuffer(watchBuffer), core.SubscribeFilter(watchEvent))
	if err != nil {
		close(h.watched)
		return fmt.Errorf("harness: watch the sessions: %w", err)
	}
	go func() {
		defer close(h.watched)
		defer func() { _ = sub.Close() }()
		for {
			event, err := sub.Next(h.ctx)
			if err != nil {
				return
			}
			h.observe(event)
		}
	}()
	return nil
}

// observe acts on one Event of the watch.
func (h *Harness) observe(event core.Event) {
	id := string(event.Head().SessionID)
	switch e := event.(type) {
	case core.ReplyEnded:
		h.seeTitle(id, e.Message)
	case core.ToolResultCommitted:
		h.seeTitle(id, e.Message)
	case core.RunStarted:
		h.runStarted(id, e.RunID)
	case core.RunEnded:
		// [LIVENESS] a call whose result never came holds no title past its Run.
		delete(h.titles, id)
		h.noteStop(e)
		h.runEnded(id, e.RunID)
	case core.SegmentClosed:
		h.noteClosed(id, e.Segment)
	case core.SessionCreated:
		h.hub.send(contract.NoticeSessions)
	case core.MetadataChanged:
		if e.Key == contract.SessionTitle {
			h.hub.send(contract.NoticeSessions)
		}
	case host.SessionDeleted:
		h.onSessionDeleted(id, e.Time)
	case core.EventsSkipped:
		h.reconcileSkipped()
	}
}

// reconcileSkipped drops ephemeral watcher state and clears any running marker
// whose Run admission already finished, so a skipped run_ended can never leave
// a Session permanently wedged as running.
func (h *Harness) reconcileSkipped() {
	clear(h.titles)
	h.mu.Lock()
	clear(h.deletedLocal)
	for id := range h.running {
		if _, admitted := h.admissions[id]; !admitted {
			h.clearRun(id)
		}
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
}

func (h *Harness) beginLocalDelete(id string) {
	h.mu.Lock()
	h.deletedLocal[id]++
	h.mu.Unlock()
}

func (h *Harness) cancelLocalDelete(id string) {
	h.mu.Lock()
	if n := h.deletedLocal[id]; n <= 1 {
		delete(h.deletedLocal, id)
	} else {
		h.deletedLocal[id] = n - 1
	}
	h.mu.Unlock()
}

func (h *Harness) cleanupDeletedLocal(id string) {
	h.forget(id)
	if h.cfg.Forget != nil {
		h.cfg.Forget(models.SessionID(id))
	}
	h.letters.Go(func() { h.stopTasksOf(h.ctx, id) })
}

func (h *Harness) onSessionDeleted(id string, deletedAt time.Time) {
	delete(h.titles, id)
	if h.deletionAlreadyHandledOrSuperseded(id, deletedAt) {
		h.hub.send(contract.NoticeSessions)
		return
	}
	h.forget(id)
	// [LIVENESS] run cleanup off the watch goroutine so slow subprocesses or stores never stall event delivery.
	h.letters.Go(func() { h.stopTasksOf(h.ctx, id) })
	if h.cfg.Forget != nil {
		h.letters.Go(func() { h.cfg.Forget(models.SessionID(id)) })
	}
	h.scheduleSweeps()
	h.hub.send(contract.NoticeSessions)
}

func (h *Harness) deletionAlreadyHandledOrSuperseded(id string, deletedAt time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := h.deletedLocal[id]; n > 0 {
		if n == 1 {
			delete(h.deletedLocal, id)
		} else {
			h.deletedLocal[id] = n - 1
		}
		return true
	}
	if f := h.sessions[id]; f != nil && !f.createdAt.IsZero() && !deletedAt.IsZero() && !f.createdAt.Before(deletedAt) {
		return true
	}
	return false
}

func (h *Harness) scheduleSweeps() {
	h.fileSweeper.trigger(&h.letters, func() { h.sweepFiles(h.ctx) })
	if h.cfg.SweepScratch != nil {
		h.scratchSweeper.trigger(&h.letters, func() { h.sweepScratch(h.ctx) })
	}
}

// noteStop hands the post office the letter of a Run that was stopped, for
// the model of the Session's next Run, unless the Session went back past that
// Run. The watch calls it once for a Run's end, so a Run has one letter.
func (h *Harness) noteStop(ended core.RunEnded) {
	letter, stopped := postoffice.RunStopped(ended)
	if !stopped {
		return
	}
	done, claimed := h.claimStop(string(ended.SessionID), ended.RunID)
	if !claimed {
		return
	}
	// [LIVENESS] the letter is sent beside the watch: the runtime may hold it until the Session's next Run lets go, and the watch reads every Session.
	h.letters.Go(func() {
		defer close(done)
		// [LIMITATION] a letter the runtime refuses is lost while this Daemon lives; one its end cut off is written by the next Daemon (noteLostStop).
		_ = h.office.Send(h.ctx, letter)
	})
}

// seeTitle reads a reply or a Tool Result of the watch for a title the Agent
// reported, and reports it.
func (h *Harness) seeTitle(id string, message models.Message) {
	if h.titles == nil {
		h.titles = map[string]titleCalls{}
	}
	if h.titles[id] == nil {
		h.titles[id] = titleCalls{}
	}
	if title, ok := h.titles[id].see(message); ok {
		h.report(id, title)
	}
}

// titleCalls holds, by call, the titles the update_session calls of one
// Session name, until each call's result says whether the tool accepted it.
type titleCalls map[models.ToolCallID]string

// see reads one Message of the Session, a reply or a Tool Result, in order,
// and returns the title of an update_session call once its result says the
// tool accepted it.
func (c titleCalls) see(message models.Message) (string, bool) {
	for _, call := range message.ToolCalls {
		if call.ToolID != contract.ToolUpdateSession {
			continue
		}
		var update contract.SessionUpdate
		if json.Unmarshal(call.Arguments, &update) == nil && update.Title != "" {
			c[call.ID] = update.Title
		}
	}
	result := message.ToolResult
	if result == nil {
		return "", false
	}
	title, ok := c[result.CallID]
	delete(c, result.CallID)
	// [CONTRACT] a title is taken only once update_session accepted the report.
	return title, ok && result.Status == models.ToolResultStatusOK
}

// titleBehind returns the last title the Agent reported in the Messages of a
// Record, when the Record stores another and the person gave none.
func titleBehind(rec *record.Record) (string, bool) {
	if by, _ := rec.Get(contract.SessionTitleBy); by == contract.TitleByPerson {
		return "", false
	}
	calls, last := titleCalls{}, ""
	for _, message := range rec.Messages() {
		if title, ok := calls.see(message); ok {
			last = title
		}
	}
	stored, _ := rec.Get(contract.SessionTitle)
	return last, last != "" && last != stored
}

// report shows and schedules a write of the Agent's title, unless the person
// gave the title.
func (h *Harness) report(id, title string) {
	h.mu.Lock()
	f, ok := h.sessions[id]
	ok = ok && !f.byPerson
	if ok {
		f.reported = title
	}
	h.mu.Unlock()
	if ok {
		h.hub.send(contract.NoticeSessions)
		// [LIVENESS] the watch keeps reading while the title waits for the Writer.
		h.letters.Go(func() { h.storeTitle(id) })
	}
}
