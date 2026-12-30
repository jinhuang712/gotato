package core

import (
	"path/filepath"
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
	"contextpart.go": layerValues,
	"duration.go":    layerValues,
	"errors.go":      layerValues,
	"eventcodec.go":  layerValues,
	"eventheader.go": layerValues,
	"eventkinds.go":  layerValues,
	"events.go":      layerValues,
	"id.go":          layerValues,
	"limits.go":      layerValues,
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
	"callids.go":      layerMechanism,
	"controlqueue.go": layerMechanism,
	"context.go":      layerMechanism,
	"extensionset.go": layerMechanism,
	"feed.go":         layerMechanism,
	"forwarder.go":    layerMechanism,
	"journal.go":      layerMechanism,
	"subscription.go": layerMechanism,
	"toolintake.go":   layerMechanism,
	"toolset.go":      layerMechanism,
	"transcript.go":   layerMechanism,
	// Session and Loop
	"callthrough.go":      layerSession,
	"commit.go":           layerSession,
	"estimate.go":         layerSession,
	"eventwrite.go":       layerSession,
	"handoff.go":          layerSession,
	"hostlink.go":         layerSession,
	"history.go":          layerSession,
	"inbox.go":            layerSession,
	"inspect.go":          layerSession,
	"loop.go":             layerSession,
	"modelcall.go":        layerSession,
	"notice.go":           layerSession,
	"pause.go":            layerSession,
	"pick.go":             layerSession,
	"prefixhash.go":       layerSession,
	"queue.go":            layerSession,
	"reply.go":            layerSession,
	"request.go":          layerSession,
	"session.go":          layerSession,
	"run.go":              layerSession,
	"runend.go":           layerSession,
	"sessionconfig.go":    layerSession,
	"sessionlifecycle.go": layerSession,
	"sessionoptions.go":   layerSession,
	"spill.go":            layerSession,
	"toolcatalog.go":      layerSession,
	"toolbatch.go":        layerSession,
	"toolgroup.go":        layerSession,
	"toolplan.go":         layerSession,
	"toolrefresh.go":      layerSession,
	"toolregistry.go":     layerSession,
	"toolsource.go":       layerSession,
	"toolview.go":         layerSession,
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
	t.Parallel()
	layercheck.Run(t, layercheck.Check{Package: "core", Layers: fileLayer, BackEdges: knownBackEdges})
}

// modelsFileLayer gives the layer of every non-test file of the package models,
// by the same rule and the same words. It stands here because the module models
// imports nothing of this repository, and the check is part of it.
var modelsFileLayer = map[string]int{
	// values
	"doc.go":         layerValues,
	"callthrough.go": layerValues,
	"clone.go":       layerValues,
	"errors.go":      layerValues,
	"model.go":       layerValues,
	"retry.go":       layerValues,
	"tool.go":        layerValues,
	"types.go":       layerValues,
	"window.go":      layerValues,
	// the Extensions
	"extensions.go": layerExtensions,
	// mechanism: a Tool from a Go function, and the reading of a reply
	"reply.go":      layerMechanism,
	"toolfunc.go":   layerMechanism,
	"toolschema.go": layerMechanism,
}

// TestFileLayersOfModels enforces the layers of modelsFileLayer.
func TestFileLayersOfModels(t *testing.T) {
	t.Parallel()
	layercheck.Run(t, layercheck.Check{Dir: filepath.Join(moduleRoot(t), "models"), Package: "models", Layers: modelsFileLayer})
}
