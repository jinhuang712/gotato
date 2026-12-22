package sandbox

import (
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// The bounds of a command's progress reports.
const (
	// progressInterval is the shortest time between two progress flushes.
	progressInterval = 100 * time.Millisecond
	// progressPieceBytes is the most text one progress report carries.
	progressPieceBytes = 4 * 1024
	// progressMaxPieces and progressMaxBytes are what the runtime keeps of a
	// call's progress.
	progressMaxPieces = 1000
	progressMaxBytes  = 1 << 20
)

// startProgress reports pending output every progressInterval until the
// returned function is called, which then reports what is left.
func (o *output) startProgress() (stop func()) { return o.progress.start() }

// progressTracker batches command output bytes and flushes UTF-8-aligned
// progress reports within runtime piece and byte limits.
type progressTracker struct {
	report  models.ToolProgressFunc
	mu      sync.Mutex
	pending []byte
	pieces  int
	sent    int
	muted   bool
}

func (p *progressTracker) append(chunk []byte) {
	if p.report == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.muted {
		return
	}
	room := progressMaxBytes - p.sent - len(p.pending)
	p.pending = append(p.pending, chunk[:max(0, min(room, len(chunk)))]...)
}

func (p *progressTracker) start() (stop func()) {
	if p.report == nil {
		return func() {}
	}
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(progressInterval)
		defer ticker.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
				p.flush()
			}
		}
	}()
	return func() {
		close(quit)
		<-finished
		p.flush()
		if rest := p.takeRest(); rest != "" {
			p.report(rest)
		}
	}
}

func (p *progressTracker) flush() {
	for _, piece := range p.takePieces() {
		p.report(piece)
	}
}

func (p *progressTracker) takePieces() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var pieces []string
	for len(p.pending) > 0 && p.pieces < progressMaxPieces {
		n := runeEnd(p.pending[:min(len(p.pending), progressPieceBytes)])
		if n == 0 {
			break
		}
		pieces = append(pieces, string(p.pending[:n]))
		p.pending = p.pending[n:]
		p.pieces++
		p.sent += n
	}
	// [LIVENESS] past the runtime's bounds progress stops quietly and nothing more is held for it.
	if p.pieces >= progressMaxPieces {
		p.pending, p.muted = nil, true
	}
	return pieces
}

func (p *progressTracker) takeRest() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	rest := string(p.pending)
	p.pending = nil
	if rest == "" || p.pieces >= progressMaxPieces {
		return ""
	}
	p.pieces++
	p.sent += len(rest)
	return rest
}
