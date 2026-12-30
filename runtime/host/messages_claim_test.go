package host_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A message that a Run left waits in this Instance's memory until the Run that
// follows takes it. A claim meanwhile, of that Run or of a compaction before it,
// does not say that its writer is gone, also when the Session is loaded again.
func TestAClaimDropsNoMessageThatStillWaitsHere(t *testing.T) {
	t.Parallel()
	for name, warm := range map[string]func(*host.Config){"warm": func(*host.Config) {}, "not warm": noWarm} {
		for _, compacts := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", compacted"}[compacts], func(t *testing.T) {
				t.Parallel()
				rig := startHeldAgent(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}, warm, func(cfg *host.Config) { cfg.Bounds.Queue = host.QueuePolicyWait })
				first, second := rig.send(t, host.MessageKindFollowUp, "late"), rig.send(t, host.MessageKindSteer, "later")
				compacted := make(chan error, 1)
				if compacts {
					go func() {
						_, err := rig.runner.Compact(context.Background(), rig.id, compaction.CompactConfig{KeepMessages: 1})
						compacted <- err
					}()
					// It waits for the Session before the Run that follows does.
					rig.ended.Wait(testkit.HangLimit, func(event core.Event) bool { return event.Kind() == host.EventKindRunWaiting })
				}
				rig.release(t)
				rig.waitFollowingRun(t)
				if compacts {
					if err := testkit.Receive(t, "the compaction", compacted); err != nil {
						t.Fatal(err)
					}
				}
				got := rig.events(t)
				if len(got.dropped) != 0 || len(got.committed) != 3 || got.committed[1] != first || got.committed[2] != second {
					t.Errorf("committed %v and dropped %v, want %s and %s committed after the prompt and nothing dropped", got.committed, got.dropped, first, second)
				}
			})
		}
	}
}

// gatedRead holds the first read of a Session once it is armed, which is a Load,
// or a look for later Entries when a copy is warm: before it reads, or, when
// stale, with what it has read.
type gatedRead struct {
	testkit.StoreParts

	stale            bool
	armed            atomic.Bool
	reached, proceed chan struct{}
}

func (s *gatedRead) hold(read func()) {
	held := s.armed.CompareAndSwap(true, false)
	if held && s.stale {
		read()
	}
	if held {
		close(s.reached)
		<-s.proceed
	}
	if !held || !s.stale {
		read()
	}
}

func (s *gatedRead) Load(ctx context.Context, id string) (loaded record.Loaded, err error) {
	s.hold(func() { loaded, err = s.StoreParts.Load(ctx, id) })
	return loaded, err
}

func (s *gatedRead) Log(ctx context.Context, id string, after uint64, limit int) (entries []record.Entry, err error) {
	s.hold(func() { entries, err = s.StoreParts.Log(ctx, id, after, limit) })
	return entries, err
}

// A message is run once the Record says, under this Instance's claim, that it
// waits, and not because it is in memory here. One that another Instance dropped
// first, or whose Session was created again, is not delivered later; and one that
// left the memory of this Instance is dropped like that of any other writer.
func TestAMessageThatWaitsNoMoreIsNotDelivered(t *testing.T) {
	t.Parallel()
	takenOver := func(t *testing.T, rig *handoffRig, st store.Store) string {
		t.Helper()
		other := runnerOf(t, host.Config{Store: st, Instance: "instance-b", Heartbeat: steadyLiveness, DefaultAgent: "echo", Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})})
		runOn(t, other, rig.id, "elsewhere")
		return string(core.DropWhyWriterGone)
	}
	createdAgain := func(t *testing.T, rig *handoffRig, st store.Store) string {
		t.Helper()
		if err := st.Records.Delete(t.Context(), rig.id); err != nil {
			t.Fatal(err)
		}
		again := record.New(record.WithID(rig.id), record.WithMetadata(map[string]string{metaAgentKey: "echo"}))
		if _, err := store.CreateWriter(t.Context(), st.Records, again, "instance-b", store.WithIdle()); err != nil {
			t.Fatal(err)
		}
		return ""
	}
	stopped := func(t *testing.T, rig *handoffRig, _ store.Store) string {
		t.Helper()
		if err := rig.runner.AbortSession(t.Context(), rig.id); err != nil {
			t.Fatal(err)
		}
		return string(core.DropWhyWriterGone)
	}
	warm := func(*host.Config) {}
	for name, tc := range map[string]struct {
		keep  func(*host.Config)
		stale bool
		// meanwhile happens while the Run that follows opens the Session. It
		// returns why the Record says the message was dropped in the end.
		meanwhile func(*testing.T, *handoffRig, store.Store) string
	}{
		"taken over before the load":       {noWarm, false, takenOver},
		"taken over after the load":        {noWarm, true, takenOver},
		"created again":                    {noWarm, false, createdAgain},
		"stopped here":                     {noWarm, true, stopped},
		"warm, taken over before the look": {warm, false, takenOver},
		"warm, taken over after the look":  {warm, true, takenOver},
		"warm, created again":              {warm, false, createdAgain},
		"warm, stopped here":               {warm, true, stopped},
	} {
		for _, kind := range storeKinds {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				open := sharedStores(t, kind)
				gate := &gatedRead{StoreParts: testkit.PartsOf(open()), stale: tc.stale, reached: make(chan struct{}), proceed: make(chan struct{})}
				rig := startHeldAgent(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}}, tc.keep, func(cfg *host.Config) {
					cfg.Store, cfg.Instance, cfg.Heartbeat = testkit.AsStore(gate), "instance-a", steadyLiveness
				})
				id := rig.send(t, host.MessageKindFollowUp, "late")
				gate.armed.Store(true)
				rig.release(t)
				testkit.Receive(t, "the Run that follows to open the Session", gate.reached)
				why := tc.meanwhile(t, rig, open())
				close(gate.proceed)
				testkit.Eventually(t, "the Run that follows to end", func() bool { return rig.runner.ActiveRuns() == 0 })
				runOn(t, rig.runner, rig.id, "next")

				got := rig.events(t)
				if slices.Contains(got.committed, id) || got.dropped[id] != why {
					t.Errorf("committed %v and dropped %v, want %s dropped as %q and not committed", got.committed, got.dropped, id, why)
				}
				if drops := count(storedKinds(t, open(), rig.id), core.EventKindMessageDropped); drops != len(got.dropped) {
					t.Errorf("%d message_dropped for %d messages", drops, len(got.dropped))
				}
				// Whoever follows this Instance alone learns that no Run took it here.
				if !rig.ended.Wait(testkit.HangLimit, func(e core.Event) bool {
					return e.Kind() == core.EventKindMessageDropped
				}) {
					t.Fatal("the Instance's stream does not say that the message was dropped")
				}
				told := rig.ended.OfKind(core.EventKindMessageDropped)
				if first, ok := told[0].(core.MessageDropped); !ok || first.MessageID != id || first.Why != core.DropWhyRunFailed {
					t.Errorf("the Instance's stream says %+v, want %s dropped as run_failed", told[0], id)
				}
				if texts := transcriptOf(t, rig.runner, rig.id); slices.Contains(texts, "user:late") {
					t.Errorf("the Session holds %v", texts)
				}
			})
		}
	}
}
