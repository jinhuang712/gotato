package record

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
)

// A Checkpoint keeps the time of the last Run without its RunInfo. A
// rewind can do the reverse, retaining Runs that no longer count as last.
func TestDocumentKeepsLastRunEnd(t *testing.T) {
	t.Parallel()
	s := queuedSource(t)
	ended := core.NewHeader("", "run-1", 0)
	ended.Time = time.Date(2026, 12, 28, 9, 0, 0, 123456789, time.UTC)
	put(t, s, core.RunEnded{Header: ended, Status: core.RunStatusCompleted})
	log := taken(t, s)
	whole := s.Snapshot()
	s.Checkpoint(core.CompactionWhyOnDemand, nil, nil)
	after := loadedFrom(t, append(log, taken(t, s)...))
	if !after.LastRunEnd().Equal(ended.Time) || len(after.Runs()) != 0 {
		t.Fatal("expected a Checkpoint with the end time alone")
	}
	before := loadedFrom(t, log)
	if _, err := rewind(before, log, hostlink.RewindPoint{MessageID: "prompt"}, nil); err != nil {
		t.Fatal(err)
	}
	legacy := whole
	legacy.LastRunEnd = nil
	unknown := after.Snapshot()
	unknown.LastRunEnd = nil
	for name, tc := range map[string]struct {
		doc  Document
		want time.Time
	}{
		"whole":             {whole, ended.Time},
		"checkpoint":        {after.Snapshot(), ended.Time},
		"rewind":            {before.Snapshot(), time.Time{}},
		"legacy runs":       {legacy, ended.Time},
		"legacy checkpoint": {unknown, time.Time{}},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(tc.doc)
			if err != nil {
				t.Fatal(err)
			}
			var doc Document
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			back, err := FromDocument(doc)
			if err != nil {
				t.Fatal(err)
			}
			if got := back.LastRunEnd(); !got.Equal(tc.want) || len(back.Runs()) != len(tc.doc.Runs) {
				t.Errorf("import reports %v and %d Runs, want %v and %d", got, len(back.Runs()), tc.want, len(tc.doc.Runs))
			}
			startWriting(back, "instance-b", nil)
			if got := loadedFrom(t, taken(t, back)).LastRunEnd(); !got.Equal(tc.want) {
				t.Errorf("stored end = %v, want %v", got, tc.want)
			}
		})
	}
}
