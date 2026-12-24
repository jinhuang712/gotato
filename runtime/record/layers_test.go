package record

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/layercheck"
)

// Layers of the files of this package. A file may use a declaration of its
// own layer or of a lower one, never of a higher one. The rule that matters:
// the Record knows nothing of the inspection built from it.
const (
	layerValues     = 1 // what a Record is made of: Entry, Header and the errors
	layerRecord     = 2 // the Record: its state, its log, its Claim, its Segments, and how it is rebuilt and handed to a writer
	layerFoundation = 3 // the Context: tokens and inspection
	layerHandover   = 4 // the calls handed to the packages above, of every layer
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
	// the Record
	"clone.go":       layerRecord,
	"committed.go":   layerRecord,
	"document.go":    layerRecord,
	"events.go":      layerRecord,
	"fork.go":        layerRecord,
	"holder.go":      layerRecord,
	"record.go":      layerRecord,
	"record_info.go": layerRecord,
	"record_log.go":  layerRecord,
	"reader.go":      layerRecord,
	"repair.go":      layerRecord,
	"rewind.go":      layerRecord,
	"run.go":         layerRecord,
	"segments.go":    layerRecord,
	"settle.go":      layerRecord,
	"spilled.go":     layerRecord,
	"state.go":       layerRecord,
	"step.go":        layerRecord,
	"writing.go":     layerRecord,
	// the Context
	"inspect.go": layerFoundation,
	"tokens.go":  layerFoundation,
	// what the packages above are handed
	"handover.go": layerHandover,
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
	layercheck.Run(t, layercheck.Check{Package: "record", Layers: fileLayer, BackEdges: knownBackEdges})
}
