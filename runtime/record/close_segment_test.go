package record_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
)

func TestMetadataEventsRebuildAcrossCloseSegment(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("metadata"))
	record.StartLog(rec)
	rec.Set("title", "Draft")
	entries := record.TakePending(rec)
	write := func(key, value string) []core.Event {
		t.Helper()
		written, err := rec.Write(t.Context(), []core.Event{core.MetadataChanged{Key: key, Value: value}})
		if err != nil {
			t.Fatal(err)
		}
		return written
	}
	check := func(want map[string]string) {
		t.Helper()
		entries = append(entries, record.TakePending(rec)...)
		rebuilt, err := record.FromEntries(entries)
		if err != nil {
			t.Fatal(err)
		}
		if got := rec.Metadata(); !maps.Equal(got, want) {
			t.Fatalf("metadata = %v, want %v", got, want)
		}
		sameState(t, rebuilt, rec)
	}

	if got := write("title", "Draft"); len(got) != 0 || len(record.TakePending(rec)) != 0 {
		t.Fatalf("unchanged title wrote %v", got)
	}
	if got := write("title", "Ready"); len(got) != 1 || got[0].Head().Number != entries[len(entries)-1].Seq+1 {
		t.Fatalf("changed title did not write the next Event: %v", got)
	}
	check(map[string]string{"title": "Ready"})
	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, "one", "r1"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := checkpointOf(t, rec).Metadata; !maps.Equal(got, map[string]string{"title": "Ready"}) {
		t.Fatalf("Checkpoint metadata = %v, want Ready", got)
	}
	check(map[string]string{"title": "Ready"})

	written, err := rec.Write(t.Context(), []core.Event{
		core.MetadataChanged{Key: "title"}, core.MetadataChanged{Key: "title"},
	})
	if err != nil || len(written) != 1 {
		t.Fatalf("repeated deletion wrote %v, %v; want one Event", written, err)
	}
	check(nil)
}

func checkpointOf(t *testing.T, rec *record.Record) core.CompactionEnded {
	t.Helper()
	for _, event := range slices.Backward(rec.Events()) {
		if ended, ok := event.(core.CompactionEnded); ok {
			return ended
		}
	}
	t.Fatal("no Checkpoint")
	return core.CompactionEnded{}
}

// CloseSegment lists the Segments of the Context itself: the caller cannot
// drop or move one, since it never names them.
func TestCloseSegmentListsTheContextsSegmentsItself(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("lists"))
	record.StartLog(rec)
	for i, texts := range [][]string{{"one", "r1"}, {"two", "r2"}, {"three", "r3"}} {
		closed, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, texts...), nil, nil)
		if err != nil || closed.Number != i+1 {
			t.Fatalf("CloseSegment %d = %+v, %v", i+1, closed, err)
		}
		var numbers []int
		for _, segment := range rec.Segments() {
			numbers = append(numbers, segment.Number)
		}
		want := []int{1, 2, 3}[:i+1]
		if !reflect.DeepEqual(numbers, want) || !reflect.DeepEqual(checkpointOf(t, rec).Segments, want) {
			t.Fatalf("after Segment %d the Context lists %v and the Checkpoint %v, want %v", i+1, numbers, checkpointOf(t, rec).Segments, want)
		}
	}
}

// The loaded Tools a compaction keeps are set by the same step that writes the
// Checkpoint, so the Checkpoint holds them; a compaction with none recorded
// leaves them as they are, and a refused call changes nothing.
func TestCloseSegmentSetsTheLoadedToolsFromTheCompaction(t *testing.T) {
	t.Parallel()
	rec := record.New(record.WithID("loaded"))
	record.StartLog(rec)
	rec.SetLoadedTools([]string{"files.read", "files.write", "crm.find"})

	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, "one", "r1"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := rec.LoadedTools(); !reflect.DeepEqual(got, []string{"files.read", "files.write", "crm.find"}) {
		t.Fatalf("a close with no compaction changed the loaded Tools: %v", got)
	}

	kept := []string{"crm.find"}
	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, "two", "r2"), nil, &core.Compaction{LoadedTools: kept}); err != nil {
		t.Fatal(err)
	}
	if got := rec.LoadedTools(); !reflect.DeepEqual(got, kept) {
		t.Fatalf("loaded Tools = %v, want %v", got, kept)
	}
	if got := checkpointOf(t, rec).LoadedTools; !reflect.DeepEqual(got, kept) {
		t.Fatalf("the Checkpoint holds %v, want %v", got, kept)
	}

	// A refused call leaves the loaded Tools alone.
	rec.SetLoadedTools([]string{"a", "b"})
	taken := rendered(1, "again", "r")
	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, taken, nil, &core.Compaction{LoadedTools: nil}); err == nil {
		t.Fatal("a Segment number already closed was accepted")
	}
	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, mergedOf(1, 2), nil, &core.Compaction{LoadedTools: nil}); err == nil {
		t.Fatal("a merged Segment was accepted")
	}
	if got := rec.LoadedTools(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("a refused close changed the loaded Tools: %v", got)
	}

	// A compaction that keeps none unloads them all.
	if _, err := rec.CloseSegment(core.CompactionWhyOnDemand, rendered(0, "three", "r3"), nil, &core.Compaction{}); err != nil {
		t.Fatal(err)
	}
	if got := rec.LoadedTools(); len(got) != 0 {
		t.Fatalf("loaded Tools = %v, want none", got)
	}
}
