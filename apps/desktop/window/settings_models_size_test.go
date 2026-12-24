package window

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A size is read as a person types it.
func TestParseSize(t *testing.T) {
	for text, want := range map[string]int{"250k": 250_000, "1M": 1_000_000, "1.5m": 1_500_000, "250,000": 250_000, " 64 K ": 64_000, "": 0, "Nearly full": 0} {
		if got, ok := parseSize(text); !ok || got != want {
			t.Errorf("parseSize(%q) = %d, %v, want %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"big", "-5k", "0", "k"} {
		if _, ok := parseSize(text); ok {
			t.Errorf("parseSize(%q) is a size", text)
		}
	}
}

// sizeRow is the Models page with the pointer on the row of Haiku 5.5, whose
// size is a default with another suggested.
func sizeRow(t *testing.T) *rig {
	t.Helper()
	r, _ := newModelsRig(t)
	r.until("the sizes show", func() bool { return r.shows("250k") && r.shows("100k") })
	if err := r.tt.Hover("Haiku 5.5"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	return r
}

// stated is what the Daemon was asked to state so far, in tokens.
func (r *rig) stated() []int {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	var tokens []int
	for _, size := range r.daemon.stated {
		tokens = append(tokens, size.Tokens)
	}
	return tokens
}

// typeSize types a size in the box of Haiku 5.5 in place of what it holds.
func (r *rig) typeSize(text string) {
	r.t.Helper()
	r.press("Compacted past, for Haiku 5.5")
	r.tt.Command("selectAll")
	r.tt.Type(text)
}

// The box holds the size in force, also one that was stated beside it while it
// shows, and an empty box gives the default back.
func TestTheBoxHoldsTheSizeInForce(t *testing.T) {
	r := sizeRow(t)
	const id = "anthropic/claude-haiku-5-5"
	r.daemon.mu.Lock()
	r.daemon.sizes = contract.SoftCeilings{Models: []contract.SoftCeiling{{Model: id, Tokens: 300_000, Stated: true}}}
	r.daemon.mu.Unlock()
	r.app.sizes.ceilings.learn(func(contract.SoftCeilings) contract.SoftCeilings { return r.daemon.sizes })
	settle(r.tt)
	if box, _ := r.tt.AccessNamed("Compacted past, for Haiku 5.5"); box.Value != "300k" {
		t.Errorf("the box holds %q", box.Value)
	}
	r.press("Compacted past, for Haiku 5.5")
	r.tt.Command("selectAll")
	r.tt.Key(0, ui.KeyBackspace)
	r.tt.Key(0, ui.KeyEnter)
	r.until("the default is asked for", func() bool { return slices.Equal(r.stated(), []int{0}) })
}

// A size that the Daemon refused can be stated again.
func TestARefusedSizeIsStatedAgain(t *testing.T) {
	r := sizeRow(t)
	r.daemon.mu.Lock()
	r.daemon.refuse = errRefused
	r.daemon.mu.Unlock()
	r.typeSize("300k")
	r.tt.Key(0, ui.KeyEnter)
	r.until("the refusal shows", func() bool { return r.shows("The size could not be changed") })
	if n := len(r.stated()); n != 1 {
		t.Fatalf("one size was sent %d times", n)
	}
	r.typeSize("300k")
	r.tt.Key(0, ui.KeyEnter)
	r.until("the size is asked for again", func() bool { return slices.Equal(r.stated(), []int{300_000, 300_000}) })
}

// A word for the default says the size in force while the person states none, so
// the Daemon is asked for nothing, and one for a model whose size is stated asks
// for the default once.
func TestTheDefaultIsAskedForOnce(t *testing.T) {
	r := sizeRow(t)
	enter := func() {
		r.tt.Key(0, ui.KeyEnter)
		settle(r.tt)
		r.tt.Key(0, ui.KeyEnter)
		settle(r.tt)
	}
	r.typeSize("default")
	enter()
	r.typeSize("300k")
	enter()
	r.until("the size is stated", func() bool { return len(r.stated()) > 0 })
	r.daemon.mu.Lock()
	r.daemon.sizes = contract.SoftCeilings{Models: []contract.SoftCeiling{{Model: "anthropic/claude-haiku-5-5", Tokens: 300_000, Stated: true}}}
	r.daemon.mu.Unlock()
	r.app.sizes.ceilings.learn(func(contract.SoftCeilings) contract.SoftCeilings { return r.daemon.sizes })
	settle(r.tt)
	r.typeSize("Default")
	enter()
	r.until("the default is asked for", func() bool { return slices.Contains(r.stated(), 0) })
	if got := r.stated(); !slices.Equal(got, []int{300_000, 0}) {
		t.Errorf("the Daemon was asked to state %v", got)
	}
}

// What the page says of a text that is no size goes once the person takes the
// text back.
func TestAMistypedSizeIsTakenBack(t *testing.T) {
	r := sizeRow(t)
	r.typeSize("abc")
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if !r.shows("Type a size such as") {
		t.Fatalf("the page says nothing of a text that is no size: %q", r.tt.Texts())
	}
	r.tt.Command("selectAll")
	r.tt.Key(0, ui.KeyBackspace)
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if r.shows("Type a size such as") {
		t.Error("the page still says so")
	}
}

// A size that the person's file turns off is given its default back by an empty
// box, and left alone by the words the box holds.
func TestASizeTurnedOff(t *testing.T) {
	off := contract.SoftCeiling{Stated: true}
	for text, says := range map[string]bool{"Nearly full": true, "": false, "default": false, "250k": false} {
		if got := saysSize(text, off); got != says {
			t.Errorf("%q says a size turned off: %v, want %v", text, got, says)
		}
	}
}
