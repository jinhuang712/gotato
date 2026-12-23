package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// TestInstancesAsProcesses runs several Instances of the service as separate
// processes of its real binary, over one store directory, and checks them as a
// client does, over HTTP.
//
// [LIMITATION] the processes share one machine, one clock and one disk, so a network between Instances, clocks that differ and a remote store are not tested.
func TestInstancesAsProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and starts the binary")
	}
	bin := buildBinary(t)
	for name, scenario := range map[string]func(*cluster){
		"SessionMoves":   sessionMoves,
		"RollingRelease": rollingRelease,
		"KilledMidRun":   killedMidRun,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenario(newCluster(t, bin))
		})
	}
}

// sessionMoves: a Session whose prompts go to Instance A, then B, then A again
// has one history: each Run is built from all the Messages before it, and the
// Record holds every Message once and in order.
func sessionMoves(c *cluster) {
	const session = "moving"
	a, b := c.start(), c.start()
	c.create(a.url, session)
	prompts := []string{"one", "two", "three"}
	for i, in := range []*instance{a, b, a} {
		if err := ask(in.url, session, prompts[i]); err != nil {
			c.t.Fatal(err)
		}
	}

	doc := c.read(b.url, session)
	if got, want := doc.history(), answered(prompts...); !slices.Equal(got, want) {
		c.t.Errorf("the history is %q, want %q", got, want)
	}
	writers := doc.writers()
	var sources []int
	for _, event := range doc.Events {
		if event.Kind == "context_built" {
			sources = append(sources, event.SourceMessages)
		}
	}
	// The first Claim is the one of the create, on A.
	if len(writers) != 4 || writers[1] == writers[2] || writers[1] != writers[3] {
		c.t.Errorf("the Session was claimed by %q, want A, A, B, A", writers)
	}
	if want := []int{1, 3, 5}; !slices.Equal(sources, want) {
		c.t.Errorf("the Runs were built from %v Messages, want %v", sources, want)
	}
}

// rollingRelease: while three Instances are stopped with SIGTERM and replaced,
// one after the other, under steady prompts on several Sessions, every prompt
// is answered and has exactly one reply in the Record, and so has the prompt in
// flight on each Instance when it is told to stop.
func rollingRelease(c *cluster) {
	const instances = 3
	var running []*instance
	for range instances {
		running = append(running, c.start())
	}
	lb, url := c.balance(running...)
	finish := c.trickle(url)
	for i, old := range running {
		c.roll(lb, i, old)
	}
	accepted := finish()

	for session, prompts := range accepted {
		if got, want := c.read(url, session).history(), answered(prompts...); !slices.Equal(got, want) {
			c.t.Errorf("the history of %s is %q, want %q", session, got, want)
		}
	}
	c.t.Logf("the balancer sent again what was refused as %q", lb.refused())
}

// roll stops one Instance with a Run in flight, the way a release does, and
// puts a new one in its place. The Run is released only once the balancer has
// nothing in flight on the Instance, so that the server does not close on a
// request that is on its way.
func (c *cluster) roll(lb *balancer, i int, old *instance) {
	c.t.Helper()
	session, prompt := fmt.Sprintf("in-flight-%d", i), holdWord
	c.create(old.url, session)
	run := c.startHeld(old, session, prompt)
	if err := old.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		c.t.Fatal(err)
	}
	testkit.Eventually(c.t, "the Instance stops being ready", func() bool { return old.readiness() != http.StatusOK })
	if status := old.readiness(); status != http.StatusServiceUnavailable {
		c.t.Fatalf("the readiness of an Instance that drains a Run is %d, want 503", status)
	}
	// The history read at the end shows that this prompt did not run.
	if err := ask(old.url, session, "too late"); err == nil || !strings.Contains(err.Error(), `"not_run":true,"retryable":true`) {
		c.t.Errorf("a prompt to a draining Instance got %v, want a refusal marked not run and retryable", err)
	}
	testkit.Eventually(c.t, "the balancer has left the Instance", func() bool {
		inFlight, _ := lb.counts(i)
		return inFlight == 0
	})
	close(run.release)
	if err := <-run.answer; err != nil {
		c.t.Fatalf("the Run in flight at SIGTERM: %v", err)
	}
	testkit.Eventually(c.t, "the Instance exits", func() bool {
		select {
		case <-old.gone:
			return true
		default:
			return false
		}
	})
	if old.exit != nil {
		c.t.Errorf("the Instance exited with %v", old.exit)
	}
	replacement := c.start()
	lb.replace(i, replacement)
	testkit.Eventually(c.t, "the new Instance serves", func() bool {
		_, served := lb.counts(i)
		return served > 0
	})
	if got, want := c.read(replacement.url, session).history(), answered(prompt); !slices.Equal(got, want) {
		c.t.Errorf("the history of the Run in flight at SIGTERM is %q, want %q", got, want)
	}
}

// trickle sends prompts to several Sessions, one at a time in each, until the
// returned function is called. That function waits for the last answers and
// returns the prompts of each Session, in order.
func (c *cluster) trickle(url string) (finish func() map[string][]string) {
	c.t.Helper()
	const sessions = 4
	stop := make(chan struct{})
	accepted := map[string][]string{}
	var mu sync.Mutex
	var senders sync.WaitGroup
	for i := range sessions {
		session := fmt.Sprintf("steady-%d", i)
		c.create(url, session)
		senders.Go(func() {
			prompts := c.sendUntil(stop, url, session)
			mu.Lock()
			defer mu.Unlock()
			accepted[session] = prompts
		})
	}
	finish = sync.OnceValue(func() map[string][]string {
		close(stop)
		senders.Wait()
		return accepted
	})
	// A scenario that fails midway still ends its senders.
	c.t.Cleanup(func() { finish() })
	return finish
}

// sendUntil sends numbered prompts to a Session until stop is closed or one
// fails, and returns those it sent.
func (c *cluster) sendUntil(stop <-chan struct{}, url, session string) []string {
	var prompts []string
	for {
		select {
		case <-stop:
			return prompts
		case <-time.After(pollEvery):
		}
		prompt := fmt.Sprintf("%s prompt %d", session, len(prompts)+1)
		prompts = append(prompts, prompt)
		if err := ask(url, session, prompt); err != nil {
			c.t.Errorf("a prompt was lost: %v", err)
			return prompts
		}
	}
}

// killedMidRun: when an Instance is killed with SIGKILL in the middle of a Run,
// its Session is refused as busy while the dead Instance's Liveness row lives.
// Another Instance then takes it over, the Record says the first Run was
// interrupted, and the Session answers a new prompt with its history whole.
func killedMidRun(c *cluster) {
	const session = "orphan"
	a, b := c.start(), c.start()
	lb, url := c.balance(a, b)
	c.create(a.url, session)
	if err := ask(a.url, session, "before"); err != nil {
		c.t.Fatal(err)
	}
	run := c.startHeld(a, session, holdWord)
	if err := a.cmd.Process.Kill(); err != nil {
		c.t.Fatal(err)
	}
	<-a.gone
	if err := <-run.answer; err == nil {
		c.t.Fatal("the Run of the killed Instance was answered")
	}
	if err := ask(url, session, "after"); err != nil {
		c.t.Fatal(err)
	}
	if refused := lb.refused(); !slices.Contains(refused, "busy") {
		c.t.Errorf("the Session was refused as %q before the takeover, want busy", refused)
	}

	doc := c.read(url, session)
	want := append(answered("before"), "user: "+holdWord)
	want = append(want, answered("after")...)
	if got := doc.history(); !slices.Equal(got, want) {
		c.t.Errorf("the history is %q, want %q", got, want)
	}
	if len(doc.Runs) != 3 || doc.Runs[1].Error != "interrupted" || doc.Runs[2].Status != "completed" {
		c.t.Errorf("the Runs are %+v, want the second interrupted and the third completed", doc.Runs)
	}
	writers := doc.writers()
	// The Claims of A are those of the create and of its two Runs.
	if len(writers) != 4 || writers[2] != writers[0] || writers[3] == writers[0] {
		c.t.Errorf("the Session was claimed by %q, want A, A, A, B", writers)
	}
}
