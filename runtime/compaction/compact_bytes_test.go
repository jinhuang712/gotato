package compaction_test

import (
	"fmt"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// The bound of a transcript ends a Session, so no part has a say in it: a
// Trigger that never fires, or fails, and a Cutter that keeps everything still
// leave a tail of a quarter of the bytes, before a Turn and after a refusal.
func TestTheBytesOfAContextAreTheFramesToHold(t *testing.T) {
	t.Parallel()
	never := triggerFunc(func(compaction.TurnState) (core.CompactionWhy, bool) { return "", false })
	broken := triggerFunc(func(compaction.TurnState) (core.CompactionWhy, bool) { panic("no trigger") })
	keepAll := cutFunc(func([]models.Message, compaction.CutInfo) int { return 0 })
	for name, tc := range map[string]struct {
		images   int
		trigger  compaction.Trigger
		cut      compaction.Cutter
		overflow bool
		closes   bool
	}{
		"under half":                 {4, never, keepAll, false, false},
		"a Trigger that never fires": {8, never, keepAll, false, true},
		"a Trigger that fails":       {8, broken, keepAll, false, true},
		"a count of Messages":        {8, nil, compaction.TailBudget{KeepMessages: 7}, false, true},
		"a refusal under half":       {4, nil, keepAll, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			for i := range tc.images {
				f.commit(models.Message{RunID: models.RunID(fmt.Sprintf("r%d", i)), Role: models.RoleUser,
					Parts: []models.ContentPart{{Kind: models.ContentKindImage, MIMEType: "image/png", Data: make([]byte, 90_000)}}}, i)
			}
			f.user("next", "go on", 60)
			auto := compaction.AutoCompact(f.rec, compaction.BoundedBy(compaction.Compactor{Trigger: tc.trigger, Cut: tc.cut}, 1<<20))
			prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "next", Turn: 1, Overflow: tc.overflow})
			if err != nil || prepared.Changed != tc.closes {
				t.Fatalf("prepare = %+v, %v, want a compaction: %v", prepared, err, tc.closes)
			}
			if tail := len(f.rec.Tail()); tc.closes && tail != 3 {
				t.Errorf("the tail holds %d Messages, want two images and the prompt", tail)
			}
		})
	}
}

// The bytes bound the tail only of a compaction that they made due. Any other
// keeps what the Cutter and the caller say, pictures too.
func TestACompactionUnderTheBytesKeepsThePicturesOfItsTail(t *testing.T) {
	t.Parallel()
	for name, cfg := range map[string]compaction.CompactConfig{"the default tail": {}, "two Messages": {KeepMessages: 2}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.user("r1", "an old question", 1)
			f.reply("r1", "an old answer", 2)
			picture := models.ContentPart{Kind: models.ContentKindImage, MIMEType: "image/png", Data: make([]byte, 90_000)}
			asked := models.UserMessage("compare these three")
			asked.RunID, asked.Parts = "r2", append(asked.Parts, picture, picture, picture)
			f.commit(asked, 3)
			f.reply("r2", "the second is sharper", 4)
			mustCompact(t, f.rec, compaction.BoundedBy(compaction.Compactor{}, 1<<20), cfg)
			if tail := f.rec.Tail(); len(tail) != 2 || len(tail[0].Parts) != 4 {
				t.Errorf("the tail holds %d Messages, want the question with its pictures and the reply", len(tail))
			}
		})
	}
}
