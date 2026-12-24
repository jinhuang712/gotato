package compaction

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/layercheck"
)

// Layers of the files of this package. A file may use a declaration of its
// own layer or of a lower one, never of a higher one. The rule that matters:
// rendering and reading a Record back know nothing about compaction.
// The Extensions are a layer of their own right above the values (decision
// 058): any file above may name one, and the rules keep apart the code behind
// them.
const (
	layerValues     = 1 // the errors, and the calls the core and the Record hand this package
	layerExtensions = 2 // the Extensions: the interfaces a team implements, and the values they are given
	layerLog        = 3 // what reads a Record's log back: its epoch, its committed Messages, its spilled results
	layerFoundation = 4 // the Context: tokens, and how a Segment's text is written
	layerSegments   = 5 // what builds or reads back one Segment or Recap
	layerDecisions  = 6 // what compaction decides: the policy, the Compactor and its default parts
	layerCompact    = 7 // Compact and merge, which run the decisions
	layerAuto       = 8 // AutoCompact, the TurnPreparer on top of Compact
)

// fileLayer gives the layer of every non-test file. A new file fails
// TestFileLayers until it is listed here.
var fileLayer = map[string]int{
	// values
	"doc.go":        layerValues,
	"errors.go":     layerValues,
	"hostlink.go":   layerValues,
	"recordlink.go": layerValues,
	// the Extensions
	"extensions.go": layerExtensions,
	"unmerged.go":   layerExtensions,
	"words.go":      layerExtensions,
	// reading a Record's log back
	"committed.go":   layerLog,
	"recordepoch.go": layerLog,
	"spilled.go":     layerLog,
	// the Context: foundation and rendering
	"context.go":         layerFoundation,
	"readerror.go":       layerFoundation,
	"segment_render.go":  layerFoundation,
	"reading.go":         layerFoundation,
	"tokens.go":          layerFoundation,
	"tool_call_recap.go": layerFoundation,
	// build and read-back
	"find_text.go":       layerSegments,
	"merge_digest.go":    layerSegments,
	"merge_index.go":     layerSegments,
	"merge_refs.go":      layerSegments,
	"originals.go":       layerSegments,
	"read_result.go":     layerSegments,
	"read_segment.go":    layerSegments,
	"readback.go":        layerSegments,
	"recap_ask.go":       layerSegments,
	"recap_budget.go":    layerSegments,
	"recap_call.go":      layerSegments,
	"recap_truncate.go":  layerSegments,
	"recap.go":           layerSegments,
	"segment_build.go":   layerSegments,
	"segment_collect.go": layerSegments,
	"segment_words.go":   layerSegments,
	// compaction decisions
	"compact_bytes.go":  layerDecisions,
	"compact_cut.go":    layerDecisions,
	"compact_parts.go":  layerDecisions,
	"compact_policy.go": layerDecisions,
	"compactor.go":      layerDecisions,
	"guard.go":          layerDecisions,
	"segment_check.go":  layerDecisions,
	// orchestration
	"attempt.go":      layerCompact,
	"compact.go":      layerCompact,
	"compacting.go":   layerCompact,
	"merge.go":        layerCompact,
	"overflow.go":     layerCompact,
	"auto_compact.go": layerAuto,
	"handover.go":     layerAuto,
}

// knownBackEdges lists the uses that point up, as "user -> used" with the
// reason. The list may only shrink: a new upward use fails TestFileLayers, and
// so does an entry that no longer exists.
var knownBackEdges = map[string]string{}

// TestFileLayers enforces the layers of fileLayer: for every identifier of a
// non-test file that names a declaration of this package, the declaring file
// is in the same layer or a lower one.
func TestFileLayers(t *testing.T) {
	t.Parallel()
	layercheck.Run(t, layercheck.Check{Package: "compaction", Layers: fileLayer, BackEdges: knownBackEdges})
}
