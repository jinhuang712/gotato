package record

import (
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// defaultSpillCacheBytes is how much of the bodies of spilled results a live
// Record keeps in memory once they are stored: the rest is read from the
// store when the model asks. A body that is not stored yet, or whose Record
// has no store, is never dropped, since it is the only copy.
const defaultSpillCacheBytes = 16 << 20

// spillCache holds the bodies a live Record has seen, by the position of the
// Entry that holds each.
type spillCache struct {
	mu     sync.Mutex
	bodies map[uint64]string
	order  []uint64
	bytes  int
}

// keepSpilled caches the body of a ToolResultSpilled Event the Record numbered.
func (s *Record) keepSpilled(event core.Event) {
	if spilled, ok := event.(core.ToolResultSpilled); ok {
		s.spilled.put(event.Head().Number, spilled.Body)
	}
}

// cachedSpill returns the body of the spilled result at seq from the cache of
// this live Record.
func (s *Record) cachedSpill(seq uint64) (string, bool) {
	return s.spilled.get(seq)
}

// cacheSpill caches a body read from the store, within defaultSpillCacheBytes
// of the bodies the store holds.
func (s *Record) cacheSpill(seq uint64, body string) {
	s.spilled.put(seq, body)
	s.spilled.trim(s.Head(), defaultSpillCacheBytes)
}

func (c *spillCache) put(seq uint64, body string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.bodies[seq]; ok {
		return
	}
	if c.bodies == nil {
		c.bodies = map[uint64]string{}
	}
	c.bodies[seq] = body
	c.order = append(c.order, seq)
	c.bytes += len(body)
}

func (c *spillCache) get(seq uint64) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	body, ok := c.bodies[seq]
	return body, ok
}

// trim drops the oldest bodies that the store holds, until the cache fits.
func (c *spillCache) trim(stored uint64, limit int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.order[:0]
	for _, seq := range c.order {
		if c.bytes > limit && seq <= stored {
			c.bytes -= len(c.bodies[seq])
			delete(c.bodies, seq)
			continue
		}
		kept = append(kept, seq)
	}
	c.order = kept
}

// SpilledResults lists the spilled results the Context holds, by Tool call, in
// the order they were committed.
func (s *Record) SpilledResults() (calls []models.ToolCallID, byCall map[models.ToolCallID]models.SpilledResult) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	byCall = map[models.ToolCallID]models.SpilledResult{}
	for _, message := range s.messages {
		if result := message.ToolResult; result != nil && result.Spilled != nil {
			if _, seen := byCall[result.CallID]; !seen {
				calls = append(calls, result.CallID)
			}
			byCall[result.CallID] = *result.Spilled
		}
	}
	return calls, byCall
}
