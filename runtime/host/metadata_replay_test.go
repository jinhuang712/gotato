package host_test

import (
	"context"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestSetMetadataDuringARunSurvivesCompactionAndCrash(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	requests := make(chan chan error)
	model := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		result := make(chan error, 1)
		select {
		case requests <- result:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case err := <-result:
			return testkit.Text("done"), err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	runner, st := newRunnerWith(t, func(cfg *host.Config) {
		cfg.Warm.NoIdleCompaction = true
	}, profile.AgentProfile{Name: "echo", Model: model, Compact: compaction.Compactor{CeilingTokens: -1}})
	id := createMetadataSession(t, runner)
	nextCall := func() chan error {
		t.Helper()
		select {
		case call := <-requests:
			return call
		case <-time.After(5 * time.Second):
			t.Fatal("the model was not called")
			return nil
		}
	}
	for _, word := range []string{"alpha", "bravo"} {
		done := startRun(t, runner, id, prompt(word))
		nextCall() <- nil
		settled(t, done)
	}

	done := startRun(t, runner, id, "compact now")
	first := nextCall()
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := runner.SetMetadata(writeCtx, id, map[string]string{"title": "Plans", "scratch": "temporary"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"title": "Plans", "scratch": "temporary"}
	checkMetadataReplay(t, st, id, want)

	first <- &wire.Error{Overflow: true}
	retry := nextCall()
	rebuilt := checkMetadataReplay(t, st, id, want)
	var checkpoint *core.CompactionEnded
	for _, event := range rebuilt.Events() {
		if e, ok := event.(core.CompactionEnded); ok && e.Why == core.CompactionWhyOverflow {
			checkpoint = &e
		}
	}
	if checkpoint == nil || checkpoint.Running == "" || checkpoint.Metadata["title"] != "Plans" || checkpoint.Metadata["scratch"] != "temporary" {
		t.Fatalf("mid-Run Checkpoint = %+v, want both metadata keys and a running Run", checkpoint)
	}

	if err := runner.SetMetadata(writeCtx, id, map[string]string{"scratch": ""}); err != nil {
		t.Fatal(err)
	}
	delete(want, "scratch")
	checkMetadataReplay(t, st, id, want)
	retry <- nil
	settled(t, done)
	checkMetadataReplay(t, st, id, want)
}

// checkMetadataReplay reads the durable prefix as it would stand after a crash,
// both from the latest Checkpoint and by replaying the whole log.
func checkMetadataReplay(t *testing.T, st store.Store, id string, want map[string]string) *record.Record {
	t.Helper()
	opened, err := store.Open(t.Context(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := store.View(t.Context(), st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	full, tail := replayed.Metadata(), opened.Metadata()
	if !maps.Equal(full, tail) {
		t.Fatalf("full replay metadata = %v, Checkpoint replay = %v", full, tail)
	}
	for _, key := range []string{"title", "scratch"} {
		got, ok := full[key]
		value, present := want[key]
		if got != value || ok != present {
			t.Fatalf("replayed %s = %q (present %v), want %q (present %v)", key, got, ok, value, present)
		}
	}
	if !reflect.DeepEqual(opened.Messages(), replayed.Messages()) {
		t.Fatal("Checkpoint replay and full replay rebuilt different Messages")
	}
	return replayed
}
