package compaction_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// loadCount is a store that counts the Records it loads.
type loadCount struct {
	store.Records

	loads atomic.Int32
}

func (l *loadCount) Load(ctx context.Context, id string) (record.Loaded, error) {
	l.loads.Add(1)
	return l.Records.Load(ctx, id)
}

// A fork reads the Segments and the spilled results of its parent without a
// load of the parent: the first Entry says which Record it is. Where that Entry
// was pruned the Header says it, which only a load brings.
func TestAForkReadsItsParentWithoutLoadingIt(t *testing.T) {
	t.Parallel()
	f := closedSpill(t)
	fork := record.Fork(f.writer.Record(), record.WithID("fork"))
	for name, tc := range map[string]struct {
		log   func(*loadCount) compaction.EntryLog
		loads bool
	}{
		"the whole log": {func(l *loadCount) compaction.EntryLog { return l }, false},
		"a pruned log":  {func(l *loadCount) compaction.EntryLog { return prunedLog{l, 1} }, true},
	} {
		counted := &loadCount{Records: f.store}
		result, err := segmentToolOf(fork, tc.log(counted), 0).Execute(t.Context(), models.ToolUse{Arguments: []byte(`{"find":"needle-77"}`)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		expectAll(t, name, textOf(result), spilledNeedle)
		if loads := counted.loads.Load(); (loads > 0) != tc.loads {
			t.Errorf("%s: the parent was loaded %d times", name, loads)
		}
	}
}
