package gotato

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/layercheck"
)

// Layers of the files of this package. A file may use a declaration of its
// own layer or of a lower one, never of a higher one, so a reader can follow
// the package from the bottom up. See "Where things are" in doc.go.
const (
	layerValues     = 1 // values: what a Session, its Events and its Tools are made of
	layerExtensions = 2 // the Extensions: the interfaces a team implements, and the values they are given
	layerMechanism  = 3 // mechanism that needs no Session: Transcript, Tool sets, the Feed, Context, Extensions
	layerSession    = 4 // the Session, its Loop, and everything that runs on it
)

// fileLayer gives the layer of every non-test file. A new file fails
// TestFileLayers until it is listed here.
var fileLayer = map[string]int{
	// values and contracts
	"doc.go":         layerValues,
	"clone.go":       layerValues,
	"errors.go":      layerValues,
	"eventcodec.go":  layerValues,
	"eventheader.go": layerValues,
	"eventkinds.go":  layerValues,
	"events.go":      layerValues,
	"limits.go":      layerValues,
	"model.go":       layerValues,
	"window.go":      layerValues,
	"retry.go":       layerValues,
	"segment.go":     layerValues,
	"tags.go":        layerValues,
	"tool.go":        layerValues,
	"toolschema.go":  layerValues,
	"types.go":       layerValues,
	"validate.go":    layerValues,
	// the Extensions
	"extensions.go": layerExtensions,
	// mechanism
	"bm25.go":         layerMechanism,
	"coalesce.go":     layerMechanism,
	"controlqueue.go": layerMechanism,
	"context.go":      layerMechanism,
	"cutoff.go":       layerMechanism,
	"extensionset.go": layerMechanism,
	"feed.go":         layerMechanism,
	"forwarder.go":    layerMechanism,
	"journal.go":      layerMechanism,
	"subscription.go": layerMechanism,
	"toolintake.go":   layerMechanism,
	"toolfunc.go":     layerMechanism,
	"toolset.go":      layerMechanism,
	"transcript.go":   layerMechanism,
	// Session and Loop
	"eventwrite.go":       layerSession,
	"hostlink.go":         layerSession,
	"history.go":          layerSession,
	"inspect.go":          layerSession,
	"loop.go":             layerSession,
	"notice.go":           layerSession,
	"queue.go":            layerSession,
	"reply.go":            layerSession,
	"request.go":          layerSession,
	"session.go":          layerSession,
	"sessionrun.go":       layerSession,
	"sessionlifecycle.go": layerSession,
	"sessionoptions.go":   layerSession,
	"spill.go":            layerSession,
	"toolcatalog.go":      layerSession,
	"toolbatch.go":        layerSession,
	"toolrefresh.go":      layerSession,
	"toolregistry.go":     layerSession,
	"toolsearch.go":       layerSession,
	"toolsource.go":       layerSession,
	"toolworker.go":       layerSession,
	"turn.go":             layerSession,
}

// knownBackEdges lists the uses that point up, as "user -> used" with the
// reason. The list may only shrink: a new upward use fails TestFileLayers, and
// so does an entry that no longer exists.
var knownBackEdges = map[string]string{}

// TestFileLayers enforces the layers of fileLayer: for every identifier of a
// non-test file that names a declaration of this package, the declaring file
// is in the same layer or a lower one.
func TestFileLayers(t *testing.T) {
	layercheck.Run(t, layercheck.Check{Package: "gotato", Layers: fileLayer, BackEdges: knownBackEdges})
}
