package http_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The proxy keeps a Session on one member: requests for it with the header
// reach its writer, so none of them waits for a takeover, and a Session's
// writer is where the hash says.
func TestProxyKeepsASessionOnItsWriter(t *testing.T) {
	task := reftasks.ConversationTask()
	c := newCluster(t, 3, []reftasks.Task{task}, 3)
	id := c.create(task)
	for _, prompt := range task.Prompts[:4] {
		if r := clusterSend(t, c.front.URL, clusterCall{http.MethodPost, "/v1/sessions/" + id + "/runs", map[string]any{"prompt": prompt}, id}); r.status != http.StatusOK {
			t.Fatalf("prompt = %d %s", r.status, r.body)
		}
	}
	rec, err := store.View(context.Background(), c.backing.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	events, _ := store.StoredEvents(context.Background(), c.backing.Records, id, 0, 0)
	writers := map[string]bool{}
	for _, event := range events {
		if claimed, ok := event.(core.SessionClaimed); ok && claimed.Why != core.ClaimWhyNewSession {
			writers[claimed.Instance] = true
		}
	}
	// The first Run is the Session's creation by a random member; every
	// later Run was sent to the one member that the id hashes to.
	if len(writers) != 1 || !writers[c.proxy.owner(id)] {
		t.Fatalf("Runs after the first were claimed by %v; the hash says %s", writers, c.proxy.owner(id))
	}
	if len(rec.Messages()) < 8 {
		t.Fatalf("Transcript has %d Messages", len(rec.Messages()))
	}
}

// Concurrent messages to one Session, sent through the proxy and straight to
// random instances, are never interleaved: the Transcript alternates a prompt
// and its reply, each prompt that was answered with 200 landed once, and a
// message that was refused is a busy 409, never a half-written Run.
func TestConcurrentMessagesToOneSessionAreNeverInterleaved(t *testing.T) {
	task := reftasks.Task{Name: "echo", Model: testkit.EchoModel{}, Prompts: []string{"x"}}
	c := newCluster(t, 3, []reftasks.Task{task}, 5)
	id := c.create(task)

	var wg sync.WaitGroup
	var mu sync.Mutex
	answered := map[string]bool{}
	statuses := map[int]int{}
	for worker := range 8 {
		wg.Go(func() {
			for k := range 4 {
				text := fmt.Sprintf("w%d-%d", worker, k)
				r := c.prompt(id, text)
				mu.Lock()
				statuses[r.status]++
				if r.status == http.StatusOK {
					answered[text] = true
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	t.Logf("statuses: %v", statuses)
	for status := range statuses {
		if status != http.StatusOK && status != http.StatusConflict {
			t.Fatalf("a message got %d: only 200 and 409 are allowed", status)
		}
	}
	if len(answered) == 0 {
		t.Fatal("no message was answered")
	}
	rec, err := store.View(context.Background(), c.backing.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	messages := rec.Messages()
	landed := map[string]int{}
	for i := 0; i+1 < len(messages); i += 2 {
		prompt, replyText := models.TextOf(messages[i]), models.TextOf(messages[i+1])
		if messages[i].Role != models.RoleUser || messages[i+1].Role != models.RoleAssistant || replyText != "echo: "+prompt {
			t.Fatalf("Messages %d and %d are %q and %q: a Run was interleaved or cut", i, i+1, prompt, replyText)
		}
		landed[prompt]++
	}
	if len(messages)%2 != 0 {
		t.Fatalf("%d Messages: a prompt has no reply", len(messages))
	}
	for text, n := range landed {
		if n != 1 {
			t.Fatalf("prompt %q landed %d times", text, n)
		}
	}
	for text := range answered {
		if landed[text] != 1 {
			t.Fatalf("prompt %q was answered 200 and landed %d times", text, landed[text])
		}
	}
}

// A member killed in the middle of the traffic, while it holds a Claim: the
// Run it was running is lost and its client gets no 200; every Run that did
// answer 200 landed once, followed by its reply; the Session the dead member
// held is taken over by another member; and the proxy drops the dead one from
// its ring. The kill waits for the held Run to start, so it does not depend on
// timing.
func TestKilledInstanceMidTrafficLosesOnlyTheStepInFlight(t *testing.T) {
	model := &holdModel{gate: make(chan struct{}), started: make(chan struct{}, 1)}
	task := reftasks.Task{Name: "echo", Model: model, Prompts: []string{"x"}}
	c := newCluster(t, 3, []reftasks.Task{task}, 11)
	openAtEnd(t, model.gate)
	victim := c.instances[2]
	// A Session that hashes to the victim: the proxy will clusterSend it there first.
	target, ids := sessionsWithOneOn(t, c, task, victim)
	// Traffic on every other Session, from the start.
	var wg sync.WaitGroup
	var mu sync.Mutex
	answered := map[string]map[string]bool{}
	for _, id := range ids {
		answered[id] = map[string]bool{}
	}
	for worker := range 6 {
		wg.Go(func() {
			random := rand.New(rand.NewPCG(uint64(worker), 1))
			for k := range 8 {
				id := ids[random.IntN(len(ids))]
				if id == target {
					continue
				}
				text := fmt.Sprintf("w%d-%d", worker, k)
				if r := c.prompt(id, text); r.status == http.StatusOK {
					mu.Lock()
					answered[id][text] = true
					mu.Unlock()
				}
			}
		})
	}
	// The victim runs a prompt on the target Session and holds its Claim; the
	// kill comes when that Run has started, and not before.
	lost := make(chan reply, 1)
	go func() {
		lost <- clusterSend(t, victim.server.URL, clusterCall{http.MethodPost, "/v1/sessions/" + target + "/runs", map[string]any{"prompt": "hold"}, target})
	}()
	testkit.Receive(t, "the held Run to start", model.started)
	c.kill(victim)
	if r := <-lost; r.status == http.StatusOK {
		t.Fatalf("the Run the victim was holding answered 200: %s", r.body)
	}
	// The Session is used again, through the proxy: it hashes to the dead
	// member, whose connection is refused, so the proxy retries on another.
	// That member waits for the dead holder's row to expire and takes the
	// Session over.
	for k := range 3 {
		text := fmt.Sprintf("after-%d", k)
		r := clusterSend(t, c.front.URL, clusterCall{http.MethodPost, "/v1/sessions/" + target + "/runs", map[string]any{"prompt": text}, target})
		if r.status != http.StatusOK {
			t.Fatalf("a prompt for the Session the dead instance held = %d %s", r.status, r.body)
		}
		answered[target][text] = true
	}
	wg.Wait()
	assertTakenOver(t, c.backing, target, victim.name)
	if !c.proxy.backends[2].down.Load() {
		t.Fatal("the proxy still sends requests to the dead instance")
	}
	if c.proxy.owner(target) == victim.name {
		t.Fatal("the dead instance still owns the Session in the ring")
	}
	total := checkAnsweredLanded(t, c, answered)
	if total < 3 {
		t.Fatal("too few Runs completed")
	}
	t.Logf("%d Runs answered 200, one instance killed holding a Claim, %d retried by the proxy", total, c.proxy.retries.Load())
}

// sessionsWithOneOn creates Sessions until one hashes to victim, and at least
// 60 exist. It returns that Session and every Session it created.
func sessionsWithOneOn(t *testing.T, c *cluster, task reftasks.Task, victim *member) (target string, ids []string) {
	t.Helper()
	// Which member an id hashes to is not up to the test (the ring is keyed
	// by member names with a random suffix), so create until the victim owns
	// one, and at least 60 exist.
	for i := 0; i < 400 && (target == "" || len(ids) < 60); i++ {
		id := c.create(task)
		ids = append(ids, id)
		if target == "" && c.proxy.owner(id) == victim.name {
			target = id
		}
	}
	if target == "" {
		t.Fatal("no Session hashes to the instance that is killed")
	}
	return target, ids
}

// checkAnsweredLanded checks that each prompt answered 200 landed once and is
// followed by its reply, and that none landed twice. It returns how many
// prompts were answered 200.
func checkAnsweredLanded(t *testing.T, c *cluster, answered map[string]map[string]bool) int {
	t.Helper()
	total := 0
	for id, prompts := range answered {
		view, err := store.View(context.Background(), c.backing.Records, id)
		if err != nil {
			t.Fatal(err)
		}
		messages := view.Messages()
		landed := map[string]int{}
		for i, m := range messages {
			if m.Role != models.RoleUser {
				continue
			}
			text := models.TextOf(m)
			landed[text]++
			if prompts[text] && (i+1 >= len(messages) || models.TextOf(messages[i+1]) != "echo: "+text) {
				t.Fatalf("the reply to %q does not follow it", text)
			}
		}
		for text, n := range landed {
			if n > 1 {
				t.Fatalf("prompt %q landed %d times", text, n)
			}
		}
		for text := range prompts {
			if landed[text] != 1 {
				t.Fatalf("prompt %q answered 200 and landed %d times", text, landed[text])
			}
			total++
		}
	}
	return total
}

// holdModel answers at once, except for the prompt "hold", which waits for its
// gate and says when it has started.
type holdModel struct {
	gate    chan struct{}
	started chan struct{}
}

func (m *holdModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	text := models.TextOf(request.Messages[len(request.Messages)-1])
	if text == "hold" {
		m.started <- struct{}{}
		select {
		case <-m.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return testkit.EchoModel{}.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m *holdModel) Config() models.ModelConfig { return models.ModelConfig{} }

// A full member refuses a Run on a Session it does not hold with a 503
// marked not run, and the proxy sends that request once to another member,
// where it runs: the load
// balancer's part of the activation limit, end to end. The full member
// activates nothing for the refused requests.
func TestProxyRetriesAFullInstancesRefusalElsewhere(t *testing.T) {
	model := &holdModel{gate: make(chan struct{}), started: make(chan struct{}, 1)}
	task := reftasks.Task{Name: "echo", Model: model, Prompts: []string{"x"}}
	c := newCluster(t, 2, []reftasks.Task{task}, 23, func(i int, cfg *host.Config) {
		if i == 0 {
			cfg.Bounds.MaxActiveSessions = 1
		}
	})
	openGate := openAtEnd(t, model.gate)
	held := make(chan error, 1)
	go func() {
		_, err := c.instances[0].runner.Run(context.Background(), host.RunRequest{Agent: "echo", Prompt: "hold"})
		held <- err
	}()
	<-model.started

	const onFull, onOther = 4, 8
	ids := sessionsHashingTo(t, c, task, onFull, onOther)
	before := c.proxy.retries.Load()
	for i, id := range ids {
		r := clusterSend(t, c.front.URL, clusterCall{http.MethodPost, "/v1/sessions/" + id + "/runs", map[string]any{"prompt": fmt.Sprintf("p%d", i)}, id})
		if r.status != http.StatusOK {
			t.Fatalf("request %d = %d %s", i, r.status, r.body)
		}
	}
	if got := c.proxy.retries.Load() - before; got != int64(onFull) {
		t.Fatalf("%d requests retried, want %d: one for each that hashed to the full instance", got, onFull)
	}
	assertNoRefusedSessionActivated(t, c, ids)
	openGate()
	if err := <-held; err != nil {
		t.Fatal(err)
	}
}

// sessionsHashingTo creates Sessions until onFull of them hash to the first
// instance and onOther to the other, and returns them.
func sessionsHashingTo(t *testing.T, c *cluster, task reftasks.Task, onFull, onOther int) []string {
	t.Helper()
	// Session ids are random, so which member an id hashes to is not up to
	// the test: create Sessions until onFull hash to the full member (its
	// refusal is certain for each) and onOther to the other.
	full := c.instances[0].name
	var ids []string
	toFull, toOther := 0, 0
	for range 400 {
		if toFull == onFull && toOther == onOther {
			break
		}
		id := c.create(task)
		if c.proxy.owner(id) == full {
			if toFull == onFull {
				continue
			}
			toFull++
		} else {
			if toOther == onOther {
				continue
			}
			toOther++
		}
		ids = append(ids, id)
	}
	if toFull != onFull || toOther != onOther {
		t.Fatalf("created Sessions hashing %d to the full instance and %d to the other, want %d and %d", toFull, toOther, onFull, onOther)
	}
	return ids
}

// assertNoRefusedSessionActivated checks that of the Sessions that ran, ids,
// and the one still held, each is claimed by the instance that ran it: the
// full instance activated none of the Sessions it refused.
func assertNoRefusedSessionActivated(t *testing.T, c *cluster, ids []string) {
	t.Helper()
	page, err := c.backing.Records.(store.Lister).List(context.Background(), store.ListQuery{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	sessions := page.Infos
	isBusy := func(id string) bool {
		loaded, err := c.backing.Records.Load(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return testkit.Held(loaded)
	}
	ran := map[string]bool{}
	for _, id := range ids {
		ran[id] = true
	}
	checked := 0
	for _, summary := range sessions {
		busy := isBusy(summary.ID)
		if !ran[summary.ID] && !busy {
			continue // created while looking for ids, never run
		}
		checked++
		rec, err := store.Open(context.Background(), c.backing.Records, summary.ID)
		if err != nil {
			t.Fatal(err)
		}
		holder := rec.Claim().Instance
		if busy && holder != c.instances[0].name || !busy && holder != c.instances[1].name {
			t.Fatalf("Session %s is held by %s (busy %v): the full instance activated a Session it refused", summary.ID, holder, busy)
		}
	}
	if checked != 13 {
		t.Fatalf("%d Sessions checked, want the held one and 12 more", checked)
	}
}
