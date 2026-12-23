package softceiling

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// The replay merges where the runtime does: at a size whose share for what is
// read again is capped, in the middle, and at one whose budget is.
func TestTheReplayMergesWhereTheRuntimeDoes(t *testing.T) {
	for _, size := range []int{LeastTokens, 90_000, 200_000, 600_000} {
		policy := compaction.CompactPolicy{CeilingTokens: size}
		runtime := compaction.AutoCompact(nil, compaction.Compactor{CompactPolicy: policy}).SegmentBudgetTokens()
		if replay := mergePast(float64(size)); int(replay) != runtime {
			t.Errorf("at %d tokens the replay merges past %.0f and the runtime past %d", size, replay, runtime)
		}
	}
}

// The replay keeps the tail the runtime keeps in a window of any size a
// suggestion is made for.
func TestTheReplayKeepsTheTailTheRuntimeKeeps(t *testing.T) {
	const messages, bytesOfOne = 1000, 400
	stretch := make([]models.Message, messages)
	for i := range stretch {
		stretch[i] = models.UserMessage(strings.Repeat("x", bytesOfOne))
		stretch[i].Role, stretch[i].RunID = models.RoleAssistant, "run-1"
	}
	for _, window := range []int{80_000, 200_000, 900_000} {
		from := compaction.TailBudget{}.Cut(stretch, compaction.CutInfo{WindowTokens: window, TokenRate: 1})
		kept := messages * bytesOfOne / 4 * (messages - from) / messages
		if kept > tailTokens || kept < tailTokens*9/10 {
			t.Errorf("in a window of %d tokens the runtime keeps %d and the replay %d", window, kept, tailTokens)
		}
	}
}
