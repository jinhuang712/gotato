package mcp

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// link is one connection to the server and what was learned over it. A link
// that is gone never comes back: the next connection is another link, which
// knows nothing yet, since a change of the server while no connection was open
// is told to nobody.
type link struct {
	session *sdk.ClientSession
	// pid is the process the connection started, 0 when it started none.
	pid int
	// changed counts the server's list_changed notifications.
	changed atomic.Uint64
	// listing is the last one read over this link, nil until there is one.
	listing atomic.Pointer[listing]
}

// listing is one reading of the server's tools. It is never changed.
type listing struct {
	readAt time.Time
	// changed is the link's count when the reading began.
	changed uint64
	// offered are the tools the Model may see, in the server's order.
	offered []*tool
	skipped []SkippedTool
}

// current returns the last listing of the link, however old, or nil when there
// is none or the server said since that its tools changed.
func (l *link) current() *listing {
	last := l.listing.Load()
	if last == nil || last.changed != l.changed.Load() {
		return nil
	}
	return last
}

// keep makes read the link's last listing.
func (l *link) keep(read *listing) {
	for {
		last := l.listing.Load()
		// [CONCURRENCY] a slow listing that began before a change must not replace one that began after it.
		if last != nil && last.changed > read.changed {
			return
		}
		if l.listing.CompareAndSwap(last, read) {
			return
		}
	}
}

// find returns the offered tool with the server's own name for it, or nil.
func (l *listing) find(name string) *tool {
	i := slices.IndexFunc(l.offered, func(t *tool) bool { return t.name == name })
	if i < 0 {
		return nil
	}
	return l.offered[i]
}

// tools returns the offered tools as the core takes them.
func (l *listing) tools() []models.Tool {
	out := make([]models.Tool, len(l.offered))
	for i, t := range l.offered {
		out[i] = t
	}
	return out
}

// read lists the server's tools over l, every page of them, and keeps what it
// read.
func (s *ToolSet) read(ctx context.Context, l *link) (*listing, error) {
	// The count is read first, so a change during the reading makes it old.
	changed := l.changed.Load()
	var listed []*sdk.Tool
	for t, err := range l.session.Tools(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("mcp %s: list tools: %w", s.name, err)
		}
		listed = append(listed, t)
	}
	offered, skipped := s.vet(listed)
	got := &listing{readAt: time.Now(), changed: changed, offered: offered, skipped: skipped}
	l.keep(got)
	return got, nil
}
