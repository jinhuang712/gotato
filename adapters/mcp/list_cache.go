package mcp

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// listCache is the last tool list a ToolSet read, and what makes it stale. Its
// zero value holds no list. It is safe for concurrent use.
type listCache struct {
	// gen counts what makes a kept list stale: the server's list_changed, and
	// every new connection, since a change while none was open sent nothing.
	gen atomic.Uint64

	// mu guards the fields below.
	mu     sync.Mutex
	tools  []models.Tool
	readAt time.Time
	// readGen is the gen the kept list was read at.
	readGen uint64
	have    bool
	skipped []SkippedTool
}

// fresh returns the current list when it is younger than ttl. A ttl of zero or
// less keeps none.
func (c *listCache) fresh(ttl time.Duration) ([]models.Tool, bool) {
	tools, ok := c.current()
	c.mu.Lock()
	defer c.mu.Unlock()
	return tools, ok && time.Since(c.readAt) < ttl
}

// current returns the last list, however old, unless something made it stale
// since it was read.
func (c *listCache) current() ([]models.Tool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.have || c.readGen != c.gen.Load() {
		return nil, false
	}
	return slices.Clone(c.tools), true
}

// keep takes in a list read at gen, and what that listing left out.
func (c *listCache) keep(gen uint64, tools []models.Tool, skipped []SkippedTool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// [CONCURRENCY] a slow listing that began before a change must not replace a list read after it.
	if gen >= c.readGen {
		c.tools, c.readAt, c.readGen, c.have, c.skipped = tools, time.Now(), gen, true, skipped
	}
}

// leftOut returns what the kept listing left out.
func (c *listCache) leftOut() []SkippedTool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.skipped)
}
