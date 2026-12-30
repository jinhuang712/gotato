package store

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/layercheck"
)

// Layers of the files of this package, in three groups. A file may use a
// declaration of its own group or of a lower one, never of a higher one: a
// Store keeps Entries and knows nothing of a Record's state; only the Writer
// joins the two. Inside a group files may use each other freely: FileStore is
// one type spread over several files, so the rule is between groups.
const (
	layerContract = 1 // the contract: the Store interfaces, what they return, and the errors
	layerStores   = 2 // the Stores that persist entries: MemoryStore and FileStore
	layerWriter   = 3 // the Writer, which binds a Record to a Store
)

// fileLayer gives the group of every non-test file. A new file fails
// TestFileLayers until it is listed here.
var fileLayer = map[string]int{
	// the contract
	"doc.go":         layerContract,
	"errors.go":      layerContract,
	"extensions.go":  layerContract,
	"store.go":       layerContract,
	"store_check.go": layerContract,
	// the Stores
	"definitions_file.go":    layerStores,
	"definitions_memory.go":  layerStores,
	"file.go":                layerStores,
	"file_atomic.go":         layerStores,
	"file_dirs.go":           layerStores,
	"file_ends.go":           layerStores,
	"file_instance.go":       layerStores,
	"file_loads.go":          layerStores,
	"file_log.go":            layerStores,
	"file_ordered_darwin.go": layerStores,
	"file_ordered_other.go":  layerStores,
	"layout.go":              layerStores,
	"list.go":                layerStores,
	"liveness.go":            layerStores,
	"loaded.go":              layerStores,
	"memory.go":              layerStores,
	"options.go":             layerStores,
	// the Writer
	"hostlink.go":       layerWriter,
	"reader.go":         layerWriter,
	"recordlink.go":     layerWriter,
	"writer.go":         layerWriter,
	"writer_options.go": layerWriter,
}

// knownBackEdges lists the uses that point up, as "user -> used" with the
// reason. The list may only shrink: a new upward use fails TestFileLayers, and
// so does an entry that no longer exists.
var knownBackEdges = map[string]string{}

// TestFileLayers enforces the layers of fileLayer: for every identifier of a
// non-test file that names a declaration of this package, the declaring file
// is in the same group or a lower one.
func TestFileLayers(t *testing.T) {
	t.Parallel()
	layercheck.Run(t, layercheck.Check{Package: "store", Layers: fileLayer, BackEdges: knownBackEdges, Unit: "group"})
}
