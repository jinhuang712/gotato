package gotato

import "github.com/jinhuang712/gotato/core"

// Window is a model's context window as a team states it: a number of tokens,
// or "unknown" written out. The zero Window states nothing.
type Window = core.Window

// WindowTokens states a window of n tokens. n must be above 0; model.New
// refuses any other value when it builds a Client.
func WindowTokens(n int) core.Window { return core.WindowTokens(n) }

// WindowUnknown states that the window is not known. Compaction then has no
// ceiling and runs only after the provider refuses a request as too long.
func WindowUnknown() core.Window { return core.WindowUnknown() }
