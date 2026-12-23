package harness

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// One owner has the scope of a Session. A change of the workspace is refused
// while there is one, and a Run waits its turn.
func TestSessionBookGivesTheScopeToOneOwner(t *testing.T) {
	t.Parallel()
	l := newSessionBook()
	mustReserve(t, &l)
	defer l.done()
	refused := func(when string) {
		t.Helper()
		if _, ok := l.tryClaimScope("s"); ok {
			t.Fatalf("a change of the workspace got the scope %s", when)
		}
	}
	refused("of an admitted Run")
	first, err := l.waitClaimScope(t.Context(), "s")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.waitClaimScope(ctx, "s"); !errors.Is(err, context.Canceled) || err.Error() != "harness: wait for scope mutation: context canceled" {
		t.Errorf("the canceled claim = %v", err)
	}
	next := make(chan func(), 1)
	go func() {
		unlock, err := l.waitClaimScope(t.Context(), "s")
		if err != nil {
			t.Error(err)
		}
		next <- unlock
	}()
	l.endAdmission("s")
	refused("while a Run still has it")
	first()
	second := <-next
	first()
	refused("that the next owner has, once the first let go twice")
	second()
	third, ok := l.tryClaimScope("s")
	if !ok {
		t.Fatal("the scope is not free after its last owner")
	}
	third()
	if len(l.entries) != 0 {
		t.Errorf("of a Session with nothing left the book keeps %v", l.entries)
	}
}

// What a Run leaves for the next stays until that takes it, or until the Session
// is forgotten. A Run that ends late takes nothing from the one in flight.
func TestSessionBookKeepsWhatAPastRunLeft(t *testing.T) {
	t.Parallel()
	l := newSessionBook()
	l.keepClosed("s", core.Segment{Number: 1})
	mustReserve(t, &l)
	defer l.done()
	l.runStarted("s", "r1")
	l.keepClosed("s", core.Segment{Number: 2})
	if kept := l.takeClosed("s"); len(kept) != 1 || kept[0].Number != 1 || len(l.takeClosed("s")) != 0 {
		t.Errorf("the Segments kept are %+v, want the one that closed with no Run, once", kept)
	}
	l.runEnded("s", "r1")
	l.runStarted("s", "r2")
	l.runEnded("s", "r1")
	if got := l.runOf("s"); got != "r2" || l.lastEndedOf("s") != "r1" {
		t.Errorf("in flight %q after %q ended, want r2 after r1", got, l.lastEndedOf("s"))
	}
	l.runEnded("s", "r2")
	l.endAdmission("s")

	done, claimed := l.claimStop("s", "r2")
	if again, twice := l.claimStop("s", "r2"); !claimed || twice || again != done {
		t.Errorf("the letter of one stop was claimed %t, then %t", claimed, twice)
	}
	if ids := l.unfinishedIDs(); !slices.Equal(ids, []string{"s"}) {
		t.Errorf("while the letter is written the Sessions at work are %q", ids)
	}
	close(done)
	if ids := l.unfinishedIDs(); len(ids) != 0 {
		t.Errorf("once it is written the Sessions at work are %q", ids)
	}

	l.keepClosed("s", core.Segment{Number: 3})
	l.keepClosed("other", core.Segment{Number: 4})
	l.forget("s")
	if _, claimed := l.claimStop("s", "r2"); !claimed || l.lastEndedOf("s") != models.RunID("") || len(l.takeClosed("s")) != 0 {
		t.Error("the forgotten Session has marks of its past Runs")
	}
	if len(l.takeClosed("other")) != 1 {
		t.Error("forget took what is kept of another Session")
	}
}

// A Run carries what it was started with from the reservation to its end.
func TestSessionBookPinsGoWithTheirRun(t *testing.T) {
	t.Parallel()
	l := newSessionBook()
	if l.withRun("s", func(*inFlight) { t.Error("visited no Run") }) {
		t.Error("an idle Session has a Run in flight")
	}
	mustReserve(t, &l)
	defer l.done()
	if l.mcpPin("s") != nil || l.mcpServers("s", nil) != nil {
		t.Error("a Run holds servers before it pinned any")
	}
	l.withRun("s", func(run *inFlight) { run.mcp = &mcpRunPin{held: onePin{}, servers: map[string]ToolServer{}} })
	server := ToolServer{Name: "fix", Tools: []models.Tool{echoTool{}}}
	if got := l.noteListed(l.mcpPin("s"), []string{"fix"}, []ToolServer{server}, nil); len(got) != 1 {
		t.Errorf("listed %+v, want the server", got)
	}
	if on, off := l.mcpServers("s", nil), l.mcpServers("s", []string{"fix"}); len(on) != 1 || len(off) != 0 {
		t.Errorf("%d servers on and %d with it off, want 1 and none", len(on), len(off))
	}
	l.endAdmission("s")
	if l.mcpPin("s") != nil || l.mcpServers("s", nil) != nil {
		t.Error("the servers outlive the Run")
	}
}
