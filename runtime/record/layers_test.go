package record

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/layercheck"
)

// Layers of the files of this package. A file may use a declaration of its
// own layer or of a lower one, never of a higher one. The rules that matter:
// the Record knows nothing of the Context built from it, and rendering and
// inspection know nothing about compaction.
// The Extensions are a layer of their own right above the values (decision
// 058): any file above may name one, and the rules keep apart the code behind
// them.
const (
	layerValues     = 1 // what a Record is made of: Entry, Header and the errors
	layerExtensions = 2 // the Extensions: the interfaces a team implements, and the values they are given
	layerRecord     = 3 // the Record: its state, its log, its Claim, its Segments, and how it is rebuilt and handed to a writer
	layerFoundation = 4 // the Context: capabilities, tokens, inspection, and how a Segment's text is written
	layerSegments   = 5 // what builds or reads back one Segment or Recap
	layerDecisions  = 6 // what compaction decides: the policy, the Compactor and its default parts, the merge
	layerCompact    = 7 // Compact, which runs the decisions
	layerAuto       = 8 // AutoCompact, the TurnPreparer on top of Compact
)

// fileLayer gives the layer of every non-test file. A new file fails
// TestFileLayers until it is listed here.
var fileLayer = map[string]int{
	// values
	"doc.go":      layerValues,
	"entry.go":    layerValues,
	"errors.go":   layerValues,
	"header.go":   layerValues,
	"hostlink.go": layerValues,
	// the Extensions
	"extensions.go": layerExtensions,
	// the Record
	"clone.go":       layerRecord,
	"committed.go":   layerRecord,
	"recordepoch.go": layerRecord,
	"document.go":    layerRecord,
	"events.go":      layerRecord,
	"holder.go":      layerRecord,
	"record.go":      layerRecord,
	"record_info.go": layerRecord,
	"record_log.go":  layerRecord,
	"recordlink.go":  layerRecord,
	"rewind.go":      layerRecord,
	"run.go":         layerRecord,
	"segments.go":    layerRecord,
	"spilled.go":     layerRecord,
	"writing.go":     layerRecord,
	// the Context: foundation and rendering
	"context.go":        layerFoundation,
	"inspect.go":        layerFoundation,
	"readerror.go":      layerFoundation,
	"segment_render.go": layerFoundation,
	"tokens.go":         layerFoundation,
	// build and read-back
	"find_text.go":     layerSegments,
	"merge_digest.go":  layerSegments,
	"originals.go":     layerSegments,
	"read_result.go":   layerSegments,
	"read_segment.go":  layerSegments,
	"readback.go":      layerSegments,
	"recap.go":         layerSegments,
	"segment_build.go": layerSegments,
	"segment_words.go": layerSegments,
	// compaction decisions
	"compact_cut.go":    layerDecisions,
	"compact_parts.go":  layerDecisions,
	"compact_policy.go": layerDecisions,
	"compactor.go":      layerDecisions,
	"merge.go":          layerDecisions,
	// orchestration
	"compact.go":      layerCompact,
	"auto_compact.go": layerAuto,
}

// knownBackEdges lists the uses that point up, as "user -> used" with the
// reason. The list may only shrink: a new upward use fails TestFileLayers, and
// so does an entry that no longer exists.
var knownBackEdges = map[string]string{}

// TestFileLayers enforces the layers of fileLayer: for every identifier of a
// non-test file that names a declaration of this package, the declaring file
// is in the same layer or a lower one.
func TestFileLayers(t *testing.T) {
	layercheck.Run(t, layercheck.Check{Package: "record", Layers: fileLayer, BackEdges: knownBackEdges})
}
