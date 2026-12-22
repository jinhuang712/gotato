package models

import (
	"testing"

	"github.com/jinhuang712/gotato/models/internal/layercheck"
)

// Layers of the files of this package, as in package core: a file may use
// a declaration of its own layer or of a lower one, never of a higher one.
const (
	layerValues     = 1 // values: what a Message, a model call and a Tool are made of
	layerExtensions = 2 // the Extensions: the interfaces a team implements, and the values they are given
	layerMechanism  = 3 // mechanism built on the Extensions: a Tool from a Go function
)

// fileLayer gives the layer of every non-test file. A new file fails
// TestFileLayers until it is listed here.
var fileLayer = map[string]int{
	"doc.go":         layerValues,
	"callthrough.go": layerValues,
	"clone.go":       layerValues,
	"errors.go":      layerValues,
	"model.go":       layerValues,
	"retry.go":       layerValues,
	"tool.go":        layerValues,
	"types.go":       layerValues,
	"window.go":      layerValues,
	"reply.go":       layerMechanism,
	"extensions.go":  layerExtensions,
	"toolfunc.go":    layerMechanism,
	"toolschema.go":  layerMechanism,
}

// knownBackEdges lists the uses that point up, as "user -> used" with the
// reason. The list may only shrink.
var knownBackEdges = map[string]string{}

// TestFileLayers enforces the layers of fileLayer.
func TestFileLayers(t *testing.T) {
	layercheck.Run(t, layercheck.Check{Package: "models", Layers: fileLayer, BackEdges: knownBackEdges})
}
