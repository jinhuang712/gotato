package window

import "testing"

// A click on the context ring opens its panel, and Open Context there opens
// the Context view.
func TestRingOpensItsPanel(t *testing.T) {
	r := newRig(t)
	r.openPriced()
	if err := r.tt.Click("Context"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !r.shows("Open Context") || !r.shows("of the input read from the cache") {
		t.Fatalf("the ring's panel does not show: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Open Context"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !r.app.showsContext() || r.app.ringOpen.Peek() {
		t.Errorf("Open Context left contextShown %v, ringOpen %v", r.app.contextShown.Peek(), r.app.ringOpen.Peek())
	}
}

func TestSnapshotRingPanel(t *testing.T) {
	a, _ := pricedApp(t)
	a.ringOpen.Set(true)
	snap(t, "ring", snapWidth, snapHeight, a.View)
}
