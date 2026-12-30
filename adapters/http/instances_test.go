package http_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// ---- what is compared -------------------------------------------------------

// view is what a Session's Record holds that must not depend on the number of
// instances: its Transcript, and its Events in order, by number and kind. The
// Claims differ by nature (which member, and why), so they are compared by
// number and kind only.
type view struct {
	transcript string
	events     []string
	runs       int
}

func viewOf(t *testing.T, st store.Store, id string) view {
	t.Helper()
	ctx := context.Background()
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.StoredEvents(ctx, st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := view{transcript: reftasks.Shape(rec.Messages()), runs: len(rec.Snapshot().Runs)}
	for _, event := range events {
		line := fmt.Sprintf("%d %s", event.Head().Number, event.Kind())
		switch e := event.(type) {
		case core.MessageCommitted:
			line += " " + models.TextOf(e.Message)
		case core.ReplyEnded:
			line += " " + models.TextOf(e.Message)
		case core.RunEnded:
			line += " " + string(e.Status)
		case core.ToolEnded:
			line += " " + string(e.Status)
		}
		out.events = append(out.events, line)
	}
	return out
}

// reference plays a task on one member, directly, and returns its view.
func reference(t *testing.T, task reftasks.Task) view {
	t.Helper()
	store := testkit.MemStore()
	runner := memberRunner(t, store, task, "single")
	ctx := context.Background()
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name, Messages: task.History})
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range task.Prompts {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt}); err != nil {
			t.Fatal(err)
		}
	}
	return viewOf(t, store, s.ID)
}

// watcher follows a Session's stream on one member, as a client does, and
// keeps the numbers and kinds of the stored Events it read.
type watcher struct {
	mu     sync.Mutex
	events []string
	cancel context.CancelFunc
	done   chan struct{}
}

func watch(t *testing.T, client *http.Client, base, sessionID string) *watcher {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := &watcher{cancel: cancel, done: make(chan struct{})}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/sessions/"+sessionID+"/stream", http.NoBody)
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("stream = %d", resp.StatusCode)
	}
	go func() {
		defer close(w.done)
		defer func() { _ = resp.Body.Close() }()
		stream := newFrames(resp.Body)
		for {
			next, err := stream.next()
			if err != nil {
				return
			}
			if next.id != "" {
				w.mu.Lock()
				w.events = append(w.events, next.id+" "+next.event)
				w.mu.Unlock()
			}
		}
	}()
	t.Cleanup(cancel)
	return w
}

func (w *watcher) read() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.events)
}

// kindsOnly keeps "number kind" of an event line.
func kindsOnly(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		fields := strings.Fields(line)
		out[i] = fields[0] + " " + fields[1]
	}
	return out
}

// ---- the tests --------------------------------------------------------------

// sessionPlan is one Session of the harness: a task and its ID.
type sessionPlan struct {
	task reftasks.Task
	id   string
}

// TestRandomInstancesGiveWhatOneInstanceGives is the Phase 5 exit test: the
// reference tasks are played on Sessions that are created through the proxy,
// and whose prompts are sent through the proxy, with the session-id header, or
// straight to a random member, with Sessions running concurrently and an
// member killed between two prompts. Each Session ends with the Transcript
// and the Events, in the same order and under the same numbers, that one
// member gives for the same task. A client that follows each Session's stream
// on a member that is not the writer reads the same Events.
//
// The cluster and the one member both go by the clock of a bubble: a reply that
// takes a second to stream is stored in parts too, and by the machine's clock a
// loaded one adds these Events to one side alone.
func TestRandomInstancesGiveWhatOneInstanceGives(t *testing.T) {
	tasks := reftasks.ReferenceTasks()
	for _, kill := range []bool{false, true} {
		t.Run(fmt.Sprintf("killed=%v", kill), inBubble(func(t *testing.T) {
			c := newBubbleCluster(t, 3, tasks, 17)
			const perTask = 2
			var plans []sessionPlan
			for _, task := range tasks {
				for range perTask {
					plans = append(plans, sessionPlan{task: task, id: c.create(task)})
				}
			}
			// Streams on the member that is never killed, which is the
			// writer of some of these Sessions and not of others.
			watchers := map[string]*watcher{}
			for _, p := range plans {
				watchers[p.id] = watch(t, c.client, c.instances[0].server.URL, p.id)
			}

			play := func(from, to func(task reftasks.Task) int) {
				var wg sync.WaitGroup
				for _, p := range plans {
					wg.Go(func() {
						for i := from(p.task); i < to(p.task) && i < len(p.task.Prompts); i++ {
							r := c.prompt(p.id, p.task.Prompts[i])
							if r.status != http.StatusOK {
								t.Errorf("%s %s prompt %d = %d %s", p.task.Name, p.id, i, r.status, r.body)
								return
							}
						}
					})
				}
				wg.Wait()
			}
			// The first prompt of every Session, all Sessions at once.
			play(func(reftasks.Task) int { return 0 }, func(reftasks.Task) int { return 1 })
			victim := c.instances[len(c.instances)-1]
			held := map[string]bool{}
			if kill {
				// The victim holds the Claim of every Session that has more
				// prompts to come: it has opened each as a Writer, as a Run
				// does, and never releases it. Then it dies, and the rest of
				// the prompts take each Session over from a dead holder.
				for _, p := range plans {
					if len(p.task.Prompts) < 2 {
						continue
					}
					if _, err := store.OpenWriter(context.Background(), victim.store, p.id, victim.name); err != nil {
						t.Fatal(err)
					}
					held[p.id] = true
				}
				if len(held) == 0 {
					t.Fatal("no Session has a second prompt to take over")
				}
				c.kill(victim)
			}
			// The rest, with the member gone.
			play(func(reftasks.Task) int { return 1 }, func(reftasks.Task) int { return 1 << 20 })

			references := map[string]view{}
			for _, task := range tasks {
				references[task.Name] = reference(t, task)
			}
			for _, p := range plans {
				got := viewOf(t, c.backing, p.id)
				want := references[p.task.Name]
				if held[p.id] {
					got.events = withoutHeldClaim(t, got.events)
					assertTakenOver(t, c.backing, p.id, victim.name)
				}
				if got.transcript != want.transcript {
					t.Fatalf("%s %s: the Transcript differs from one instance's\n%s\nwant\n%s", p.task.Name, p.id, got.transcript, want.transcript)
				}
				if !slices.Equal(got.events, want.events) {
					t.Fatalf("%s %s: the Events differ from one instance's\n%s", p.task.Name, p.id, firstDifferenceOf(got.events, want.events))
				}
			}
			// The watchers, which read the Session streams on member 0 only,
			// saw every stored Event once, in order.
			for _, p := range plans {
				want := kindsOnly(viewOf(t, c.backing, p.id).events)
				var got []string
				testkit.Within(testkit.HangLimit, func() bool {
					got = watchers[p.id].read()
					return len(got) >= len(want)
				})
				if !slices.Equal(got, want) {
					t.Fatalf("%s %s: a stream on one instance read\n%s", p.task.Name, p.id, firstDifferenceOf(got, want))
				}
			}
			t.Logf("%d Sessions, %d requests hashed on session-id, %d retried by the proxy", len(plans), c.proxy.hashed.Load(), c.proxy.retries.Load())
			if c.proxy.hashed.Load() == 0 {
				t.Fatal("no request went through the hash")
			}
		}))
	}
}

// inBubble is a test that runs in a synctest bubble.
func inBubble(test func(t *testing.T)) func(t *testing.T) {
	return func(t *testing.T) { synctest.Test(t, test) }
}

// withoutHeldClaim removes the Claim that a dead member held, which has no
// release after it, and numbers the Events after it as they would be without it.
func withoutHeldClaim(t *testing.T, events []string) []string {
	t.Helper()
	at := -1
	for i := 0; i+1 < len(events); i++ {
		if strings.Contains(events[i], " session_claimed") && strings.Contains(events[i+1], " session_claimed") {
			at = i
			break
		}
	}
	if at < 0 {
		t.Fatalf("no Claim without a release in %v", events)
	}
	out := slices.Clone(events[:at])
	for _, line := range events[at+1:] {
		number, rest, _ := strings.Cut(line, " ")
		var n int
		_, _ = fmt.Sscanf(number, "%d", &n)
		out = append(out, fmt.Sprintf("%d %s", n-1, rest))
	}
	return out
}

// assertTakenOver fails unless another member claimed the Session from the
// dead holder.
func assertTakenOver(t *testing.T, st store.Store, id, dead string) {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if claimed, ok := event.(core.SessionClaimed); ok && claimed.From == dead && claimed.Instance != dead {
			return
		}
	}
	t.Fatalf("Session %s: no instance claimed it from the dead %s", id, dead)
}

func firstDifferenceOf(got, want []string) string {
	for i := range min(len(got), len(want)) {
		if got[i] != want[i] {
			return fmt.Sprintf("at place %d:\n got  %s\n want %s", i+1, got[i], want[i])
		}
	}
	return fmt.Sprintf("one is a prefix of the other (%d and %d)", len(got), len(want))
}
