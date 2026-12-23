package host_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// holdingOwner is an ownerModel whose calls all wait for a gate, so a Run on
// it stays in flight while messages arrive. A call that an Interrupt cancels
// ends with the context's error, and the next call waits for the gate again.
type holdingOwner struct {
	ownerModel

	gate    chan struct{}
	started chan struct{}
	once    sync.Once
}

func (m *holdingOwner) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.once.Do(func() { close(m.started) })
	select {
	case <-m.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return m.ownerModel.Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m *holdingOwner) Config() models.ModelConfig { return models.ModelConfig{} }

func addressedRunner(t *testing.T, st store.Store, instance string, model models.Model) *host.Runner {
	t.Helper()
	runner, err := host.New(host.Config{
		Store: st, Instance: instance, Address: "http://" + instance + ".example:8080", Heartbeat: steadyLiveness,
		Bounds:   host.Bounds{Queue: host.QueuePolicyWait},
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

// messageEvents returns, per source, the message IDs in the order they were
// queued, and the order they were committed, and the IDs that were dropped.
func messageEvents(t *testing.T, st store.Store, id string) (queued, committed map[core.MessageSource][]models.MessageID, dropped map[models.MessageID]bool) {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	queued = map[core.MessageSource][]models.MessageID{}
	committed = map[core.MessageSource][]models.MessageID{}
	dropped = map[models.MessageID]bool{}
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageQueued:
			queued[e.Source] = append(queued[e.Source], e.MessageID)
		case core.MessageCommitted:
			committed[e.Source] = append(committed[e.Source], e.Message.ID)
		case core.MessageDropped:
			dropped[e.MessageID] = true
		}
	}
	return queued, committed, dropped
}

// A Run in flight on one instance takes the messages sent to it from three
// instances at once: those sent to the writer land once each in order, those
// sent to the others are refused with the writer's address and land nowhere,
// and no instance but the writer calls the model (the goal "One owner across instances").
func TestMessagesMidRunLandOnceOnTheWriter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	var violations, calls atomic.Int64
	var dead atomic.Bool
	hold := &holdingOwner{
		instance: "instance-0", store: st, dead: &dead, violations: &violations, calls: &calls,
		gate: make(chan struct{}), started: make(chan struct{}),
	}
	runners := []*host.Runner{
		addressedRunner(t, st, "instance-0", hold),
		addressedRunner(t, st, "instance-1", ownerModel{instance: "instance-1", store: st, dead: &dead, violations: &violations, calls: &calls}),
		addressedRunner(t, st, "instance-2", ownerModel{instance: "instance-2", store: st, dead: &dead, violations: &violations, calls: &calls}),
	}
	s, err := runners[0].CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	id := s.ID
	runDone := make(chan error, 1)
	go func() {
		_, err := runners[0].Run(ctx, host.RunRequest{SessionID: id, Prompt: id + "/run"})
		runDone <- err
	}()
	<-hold.started

	kinds := []host.MessageKind{host.MessageKindSteer, host.MessageKindFollowUp, host.MessageKindInterrupt}
	const senders = 18
	type sent struct {
		text   string
		result host.MessageResult
		err    error
		runner int
	}
	results := make([]sent, senders)
	var wg sync.WaitGroup
	for k := range senders {
		wg.Go(func() {
			text := fmt.Sprintf("%s/m-%d", id, k)
			result, err := runners[k%3].Send(ctx, host.MessageRequest{SessionID: id, Kind: kinds[k/3%3], Text: text})
			results[k] = sent{text: text, result: result, err: err, runner: k % 3}
		})
	}
	wg.Wait()
	close(hold.gate)
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}

	accepted, refused := map[models.MessageID]string{}, map[string]bool{}
	for _, r := range results {
		switch r.runner {
		case 0:
			if r.err != nil || !r.result.Queued {
				t.Fatalf("a message to the writer: %+v, %v; want queued", r.result, r.err)
			}
			accepted[models.MessageID(r.result.MessageID)] = r.text
		default:
			address, ok := host.WriterOf(r.err)
			if !models.IsCode(r.err, host.CodeNotWriter) || !models.NotRun(r.err) || !models.Retryable(r.err) || !ok || address != "http://instance-0.example:8080" {
				t.Fatalf("a message to instance-%d: %v; want not_writer with instance-0's address", r.runner, r.err)
			}
			refused[r.text] = true
		}
	}

	checkCommittedOnceInOrder(t, st, id, accepted)
	view, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range view.Messages() {
		if message.Role == models.RoleUser && refused[models.TextOf(message)] {
			t.Fatalf("a refused message landed in the Record: %q", models.TextOf(message))
		}
	}
	if n := violations.Load(); n != 0 {
		t.Fatalf("%d of %d model calls came from an instance that did not hold the Session", n, calls.Load())
	}
}

// checkCommittedOnceInOrder checks that the accepted messages of the Session
// id were committed in the order each source queued them, each once and none
// dropped.
func checkCommittedOnceInOrder(t *testing.T, st store.Store, id string, accepted map[models.MessageID]string) {
	t.Helper()
	queued, committed, dropped := messageEvents(t, st, id)
	for source, order := range queued {
		var got []models.MessageID
		for _, messageID := range committed[source] {
			if _, ok := accepted[messageID]; ok {
				got = append(got, messageID)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(order) {
			t.Fatalf("%s messages were queued in the order %v and committed in the order %v", source, order, got)
		}
	}
	committedOnce := map[models.MessageID]int{}
	for _, ids := range committed {
		for _, messageID := range ids {
			committedOnce[messageID]++
		}
	}
	for messageID := range accepted {
		if committedOnce[messageID] != 1 || dropped[messageID] {
			t.Fatalf("message %s: committed %d times, dropped %v; want committed once", messageID, committedOnce[messageID], dropped[messageID])
		}
	}
}

// TestManyInstancesOneWriterWithMessages is O6 with prompts and messages
// together: several instances take, concurrently and at random, prompts and
// Steers, FollowUps and Interrupts for the same Sessions, and one instance is
// killed partway. A message lands at most once; one a live instance accepted
// is committed or dropped, never lost without a word; one that was refused
// lands nowhere; and no instance calls the model for a Session it does not hold.
func TestManyInstancesOneWriterWithMessages(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"memory", "file"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			open := sharedStores(t, kind)
			var violations, calls atomic.Int64
			const instances = 3
			runners := make([]*host.Runner, instances)
			stores := make([]*killableStore, instances)
			for i := range instances {
				stores[i] = &killableStore{StoreParts: testkit.PartsOf(open())}
				model := ownerModel{instance: fmt.Sprintf("instance-%d", i), store: open(), dead: &stores[i].dead, violations: &violations, calls: &calls}
				runners[i] = addressedRunner(t, testkit.AsStore(stores[i]), model.instance, model)
			}
			ids := createSessions(t, ctx, runners[0], 2)

			type outcome struct {
				text, session string
				runner        int
				result        host.MessageResult
				err           error
			}
			outcomes := make(chan outcome, 128)
			var done atomic.Int64
			var wg sync.WaitGroup
			kinds := []host.MessageKind{host.MessageKindSteer, host.MessageKindFollowUp, host.MessageKindInterrupt}
			for worker := range 6 {
				wg.Go(func() {
					random := rand.New(rand.NewPCG(uint64(worker), 11))
					for k := range 8 {
						id := ids[random.IntN(len(ids))]
						text := fmt.Sprintf("%s/p-%d-%d", id, worker, k)
						index := random.IntN(instances)
						result, err := runners[index].Send(ctx, host.MessageRequest{SessionID: id, Kind: kinds[random.IntN(len(kinds))], Text: text})
						outcomes <- outcome{text: text, session: id, runner: index, result: result, err: err}
						// One instance is killed once a fifth of the work is done.
						if done.Add(1) == 10 {
							stores[instances-1].dead.Store(true)
						}
					}
				})
			}
			wg.Wait()
			close(outcomes)
			// A message queued as its Run settled is committed by a follow-on
			// Run that the Runner starts on its own, so every Send having
			// returned does not mean the work is done. The killed instance
			// stopped writing, and its Runs end by being cut off.
			testkit.Eventually(t, "every follow-on Run to end", func() bool {
				for _, runner := range runners[:instances-1] {
					if runner.ActiveRuns() != 0 {
						return false
					}
				}
				return true
			})

			var all []outcome
			for o := range outcomes {
				all = append(all, o)
			}
			if n := violations.Load(); n != 0 {
				t.Fatalf("%d of %d model calls came from an instance that did not hold the Session", n, calls.Load())
			}
			seen, ended, replies := messageLedger(t, ctx, open, ids)
			var queuedCount, ranCount, refusedCount int
			for _, o := range all {
				killed := o.runner == instances-1
				switch {
				case o.err != nil:
					refusedCount++
					if models.NotRun(o.err) && !killed && seen[o.text] != 0 {
						t.Fatalf("a refused message landed in the Record: %q (%v)", o.text, o.err)
					}
				case o.result.Queued:
					queuedCount++
					if !killed && !ended[o.session][models.MessageID(o.result.MessageID)] {
						t.Fatalf("message %s was accepted and neither committed nor dropped", o.result.MessageID)
					}
				case o.result.Run != nil && o.result.Run.Result.Status == core.RunStatusCompleted:
					ranCount++
					if seen[o.text] != 1 || !strings.Contains(replies[o.text], ": "+o.session) {
						t.Fatalf("the Run that message %q started landed %d times, answered by %q", o.text, seen[o.text], replies[o.text])
					}
				}
			}
			for text, n := range seen {
				if n > 1 {
					t.Fatalf("message %q landed %d times", text, n)
				}
			}
			t.Logf("%d queued, %d started a Run, %d refused or failed; %d model calls", queuedCount, ranCount, refusedCount, calls.Load())
		})
	}
}

// messageLedger reads the Sessions ids of the store open opens: how many times
// each user text landed, the messages each Session committed or dropped, and
// the reply each user text got.
func messageLedger(t *testing.T, ctx context.Context, open func() store.Store, ids []string) (seen map[string]int, ended map[string]map[models.MessageID]bool, replies map[string]string) {
	t.Helper()
	seen = map[string]int{}
	ended = map[string]map[models.MessageID]bool{}
	replies = map[string]string{}
	for _, id := range ids {
		queued, committed, dropped := messageEvents(t, open(), id)
		_ = queued
		ended[id] = map[models.MessageID]bool{}
		for _, list := range committed {
			for _, messageID := range list {
				ended[id][messageID] = true
			}
		}
		for messageID := range dropped {
			ended[id][messageID] = true
		}
		view, err := store.View(ctx, open().Records, id)
		if err != nil {
			t.Fatal(err)
		}
		messages := view.Messages()
		for i, message := range messages {
			if message.Role != models.RoleUser {
				continue
			}
			text := models.TextOf(message)
			seen[text]++
			// An Interrupt can follow a prompt before its reply, so the
			// reply is the next assistant Message, not the next Message.
			for _, later := range messages[i+1:] {
				if later.Role == models.RoleAssistant {
					replies[text] = models.TextOf(later)
					break
				}
			}
		}
	}
	return seen, ended, replies
}
