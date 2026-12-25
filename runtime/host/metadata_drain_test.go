package host_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A Run that goes on while its Instance drains may still name its Session, and
// so may what follows its end, until the Runner closes. A Session that another
// Instance held last is not taken over for that.
func TestADrainingRunnerStillWritesTheMetadataOfItsOwnSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open := sharedStores(t, "memory")
	model := &gatedEcho{gate: make(chan struct{}), started: make(chan string, 1)}
	openGate := sync.OnceFunc(func() { close(model.gate) })
	t.Cleanup(openGate)
	a := instanceRunner(t, open(), "instance-a", model, steadyLiveness)
	b := instanceRunner(t, open(), "instance-b", testkit.EchoModel{}, steadyLiveness)
	other, err := b.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	ids, results := startGatedRuns(t, ctx, a, model, 1)
	drained := make(chan error, 1)
	go func() { drained <- a.Drain(ctx) }()
	testkit.Eventually(t, "the drain to begin", a.Draining)

	name := func(when, title string) {
		t.Helper()
		if err := a.SetMetadata(ctx, ids[0], map[string]string{"title": title}); err != nil {
			t.Fatalf("SetMetadata %s = %v", when, err)
		}
		rec, err := store.Open(ctx, open().Records, ids[0])
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := rec.Get("title"); got != title {
			t.Errorf("the title stored %s is %q, want %q", when, got, title)
		}
	}
	name("in a Run of the drain", "Plans")
	if err := a.SetMetadata(ctx, other.ID, map[string]string{"title": "Plans"}); !errors.Is(err, host.ErrDraining) {
		t.Errorf("SetMetadata of a Session another Instance held = %v, want ErrDraining", err)
	}
	openGate()
	if err := errors.Join(testkit.Receive(t, "the end of the Run", results[0]), testkit.Receive(t, "the end of the drain", drained)); err != nil {
		t.Fatal(err)
	}
	name("after the drain", "Plans, settled")
}
