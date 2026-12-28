package window

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The effort reads apart from the model's name: it is muted, so its letters
// stand out less from the composer's ground than the name's do.
func TestTheEffortReadsApartFromTheName(t *testing.T) {
	r := newRig(t)
	contrast := func(text string) int {
		at, ok := r.tt.Find(text)
		if !ok {
			t.Fatalf("the footer shows no %q: %q", text, r.tt.Texts())
		}
		img := r.tt.Image()
		s := float32(img.Bounds().Dx()) / rigWidth
		least, most := 255, 0
		for y := int(at.Y * s); y < int((at.Y+at.H)*s); y++ {
			for x := int(at.X * s); x < int((at.X+at.W)*s); x++ {
				g := int(img.RGBAAt(x, y).G)
				least, most = min(least, g), max(most, g)
			}
		}
		return most - least
	}
	if name, effort := contrast("model-a"), contrast("High"); effort >= name {
		t.Errorf("the effort stands %d from the ground, not less than the name's %d", effort, name)
	}
}

// The effort has a button of its own, whose menu lists only the efforts of
// the chosen model, and picking one closes it. The model's panel holds no
// effort. A model that takes none has no effort button, and the Prompt then
// names no effort.
func TestTheEffortMenuListsTheModelsOwnEfforts(t *testing.T) {
	r := newRig(t)
	r.openModels()
	if r.shows("Low") {
		t.Errorf("the model's panel shows %q, want no effort", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Advance(ended)
	r.openEfforts()
	if !r.shows("Low") || r.shows("Medium") {
		t.Fatalf("model-a's efforts show %q, want Low and High alone", r.tt.Texts())
	}
	if err := r.tt.Click("Low"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	if r.app.picker.effortOpen.Peek() || r.app.picker.effort() != "low" {
		t.Errorf("picking Low left the menu open %v with %q", r.app.picker.effortOpen.Peek(), r.app.picker.effort())
	}
	r.openModels()
	if err := r.tt.Click("model-b"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	if r.shows("Low") || r.shows("High") {
		t.Errorf("model-b, which takes no effort, shows %q", r.tt.Texts())
	}
	r.say("hello", 0)
	r.until("the prompt reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1
	})
	if got := r.daemon.prompts[0]; got.Model != "model-b" || got.Effort != "" {
		t.Errorf("prompt = %+v, want model-b with no effort", got)
	}
}

// An effort the chosen model does not take gives way to one it takes.
func TestAnEffortIsAmongTheModels(t *testing.T) {
	for _, c := range []struct {
		efforts   []string
		want, got string
	}{
		{[]string{"low", "high"}, "low", "low"},
		{[]string{"low", "high", "max"}, "xhigh", "high"},
		{[]string{"minimal", "low"}, "xhigh", "minimal"},
		{nil, "high", ""},
	} {
		if got := effortAmong(c.efforts, c.want); got != c.got {
			t.Errorf("%v wanting %q = %q, want %q", c.efforts, c.want, got, c.got)
		}
	}
}

// With models of more than one provider, the panel names each provider over
// its models; a model of a conversation kept before IDs named providers is
// found by its name.
func TestThePanelGroupsByProvider(t *testing.T) {
	r := newRig(t)
	c := r.app.catalog.Peek()
	c.Models = []contract.ModelInfo{
		{ID: "a/one", Name: "One", Provider: "Alpha"}, {ID: "b/two", Name: "Two", Provider: "Beta"},
	}
	c.DefaultModel = "a/one"
	r.app.catalog.hear(c)
	r.tt.Frame()
	r.openModels()
	if !r.shows("Alpha") || !r.shows("Beta") {
		t.Errorf("the panel shows %q, want the providers' names", r.tt.Texts())
	}
	if got := r.app.catalog.name("two"); got != "Two" {
		t.Errorf("catalog.name(two) = %q, want Two", got)
	}
}

// The model's button names the provider before the model, also when one
// provider alone is connected, and the model alone when the catalog knows
// no provider of it.
func TestTheButtonNamesTheProvider(t *testing.T) {
	r := newRig(t)
	if got := r.app.picker.modelLabel(); got != (modelLabel{name: "model-a"}) {
		t.Errorf("label = %q %q, want model-a with no provider", got.provider, got.name)
	}
	if r.shows("/") {
		t.Errorf("the footer shows %q, want no slash without a provider", r.tt.Texts())
	}
	c := r.app.catalog.Peek()
	c.Models = []contract.ModelInfo{{ID: "a/one", Name: "One", Provider: "Alpha", Efforts: []string{"high"}}}
	c.DefaultModel = "a/one"
	r.app.catalog.hear(c)
	r.tt.Frame()
	if !r.shows("Alpha") || !r.shows("/") || !r.shows("One") {
		t.Errorf("the footer shows %q, want Alpha / One", r.tt.Texts())
	}
}

// A model that takes one effort names it in the footer as words alone, on
// the line of the model's name: there is nothing to choose, so a click opens
// no menu.
func TestOneEffortIsWordsWithNoMenu(t *testing.T) {
	r := newRig(t)
	c := r.app.catalog.Peek()
	c.Models = []contract.ModelInfo{{ID: "solo", Name: "Solo", Efforts: []string{"high"}}}
	c.DefaultModel = "solo"
	r.app.catalog.hear(c)
	r.tt.Frame()
	effort, ok := r.tt.Find("High")
	if !ok {
		t.Fatalf("the footer shows %q, want the one effort", r.tt.Texts())
	}
	if name, _ := r.tt.Find("Solo"); effort.Y != name.Y {
		t.Errorf("the effort stands at %v, off the name's line at %v", effort.Y, name.Y)
	}
	if err := r.tt.Click("High"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(ended)
	if r.app.picker.effortOpen.Peek() {
		t.Error("a click on the one effort opened a menu")
	}
}

// A provider name wider than providerWidth fits its box to its cut line so
// the slash after it sits one gapTight away, matching an uncut provider name.
func TestCutProviderNameKeepsGapBeforeSlash(t *testing.T) {
	r := newRig(t)
	longProvider := "Tencent Token Plan (International)"
	setProvider := func(provider string) (box ui.Rect, drawn float32, gap float32) {
		t.Helper()
		c := r.app.catalog.Peek()
		c.Models = []contract.ModelInfo{{ID: "p/one", Name: "One", Provider: provider}}
		c.DefaultModel = "p/one"
		r.app.catalog.hear(c)
		r.tt.Frame()
		var ok bool
		box, ok = r.tt.Find(provider)
		if !ok {
			t.Fatalf("the footer shows no provider %q: %q", provider, r.tt.Texts())
		}
		slash, ok := r.tt.Find("/")
		if !ok {
			t.Fatalf("the footer shows no slash: %q", r.tt.Texts())
		}
		// Measure drawn width via ShapeText under the same cap; box.W must match.
		l := ui.ShapeText(provider, style.Of(style.FontSize(sizeUI), style.SingleLine(true)), providerWidth)
		return box, l.Width, slash.X - (box.X + l.Width)
	}

	_, _, shortGap := setProvider("Alpha")
	cutBox, drawn, cutGap := setProvider(longProvider)
	if cutBox.W >= providerWidth-0.5 {
		t.Errorf("cut provider box width = %.2f, want less than cap %v", cutBox.W, providerWidth)
	}
	if cutBox.W-drawn > 0.5 || cutBox.W < drawn {
		t.Errorf("cut provider box width = %.2f, drawn line = %.2f (slack = %.2f)", cutBox.W, drawn, cutBox.W-drawn)
	}
	if diff := cutGap - shortGap; diff < -0.5 || diff > 0.5 {
		t.Errorf("gap before slash: cut %.2f, uncut %.2f (diff %.2f, want within 0.5pt)", cutGap, shortGap, diff)
	}
}

// On a narrow composer, the plan hint must leave the model name readable
// alongside Next step and Stop.
func TestNextStepLeavesRoomForThePlanModel(t *testing.T) {
	r := newRig(t)
	r.running()
	c := r.app.catalog.Peek()
	c.DefaultModel = contract.ProviderChatGPT + "/default"
	c.Providers = []contract.ProviderInfo{{ID: contract.ProviderChatGPT, Connected: true}}
	c.Models = []contract.ModelInfo{{ID: c.DefaultModel, Provider: "ChatGPT", Name: "GPT-6", Efforts: sampleEfforts}}
	r.app.catalog.hear(c)
	r.app.picker.pickedEffort.Set("xhigh")
	r.tt.Resize(390, rigHeight)
	r.tt.Type("one more thing")
	settle(r.tt)
	if box := findIn(t, r.tt, "GPT-6"); box.W < textWidth("GPT-6", sizeUI)-1 {
		t.Errorf("the plan squeezed the model into %v points", box.W)
	}
	r.tt.Resize(rigWidth, rigHeight)
	settle(r.tt)
	findIn(t, r.tt, lineOnPlan)
}

// offerMany gives the window more models than fit in it, 12 of each of three
// providers, with the last in use.
func (r *rig) offerMany() {
	c := r.app.catalog.Peek()
	c.Models = nil
	for _, provider := range []string{"Alpha", "Beta", "Gamma"} {
		for i := range 12 {
			name := fmt.Sprintf("%s model %02d", provider, i+1)
			c.Models = append(c.Models, contract.ModelInfo{ID: provider + "/" + name, Name: name, Provider: provider})
		}
	}
	c.DefaultModel = c.Models[len(c.Models)-1].ID
	r.app.catalog.hear(c)
	r.tt.Frame()
}

// More models than the window has room for scroll inside the panel, which
// stays in the window: over the composer of a conversation and under that of a
// new one. It opens on the model in use, however far down that is, and
// the arrows reach the first.
func TestTheModelPanelScrollsInsideTheWindow(t *testing.T) {
	for _, height := range []float32{rigHeight, shortHeight} {
		for _, running := range []bool{false, true} {
			t.Run(fmt.Sprintf("%v high, running %v", height, running), func(t *testing.T) {
				r := newRig(t)
				if running {
					r.running()
				}
				r.tt.Resize(rigWidth, height)
				r.offerMany()
				settle(r.tt)
				inView := func(name string) {
					t.Helper()
					settle(r.tt)
					if at := findIn(t, r.tt, name); at.Y < 0 || at.Y+at.H > height {
						t.Errorf("%s stands at %v, outside a window %v high", name, at, height)
					}
				}
				r.openModels()
				inView("Gamma model 11")
				for range r.app.catalog.Peek().Models {
					r.tt.Key(0, ui.KeyUp)
				}
				inView("Alpha model 01")
				if err := r.tt.Click("Alpha model 01"); err != nil {
					t.Fatal(err)
				}
				settle(r.tt)
				if got := r.app.picker.modelLabel().name; got != "Alpha model 01" {
					t.Errorf("the click picked %q", got)
				}
			})
		}
	}
}

// The field at the top of the panel has the focus as it opens. What is typed
// leaves the models whose name and provider hold every word of it, and Enter
// picks the first. The panel forgets the search as it closes.
func TestTheModelPanelFindsAModel(t *testing.T) {
	r := newRig(t)
	r.offerMany()
	r.openModels()
	r.tt.Type("03 bet")
	settle(r.tt)
	if !r.shows("Beta model 03") || r.shows("Beta model 04") || r.shows("Alpha") {
		t.Fatalf("the search shows %q, want Beta model 03 alone", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEnter)
	r.typingAfter("a model found was picked")
	if got := r.app.picker.modelLabel().name; got != "Beta model 03" || r.app.picker.modelOpen.Peek() {
		t.Errorf("Enter picked %q and left the panel open %v", got, r.app.picker.modelOpen.Peek())
	}
	r.openModels()
	if !r.shows("Alpha model 01") {
		t.Errorf("the panel opened again on the last search: %q", r.tt.Texts())
	}
}

// Enter in a panel just opened keeps the model in use, also after a space, which
// looks for nothing.
func TestEnterKeepsTheModelInUse(t *testing.T) {
	r := newRig(t)
	r.offerMany()
	r.openModels()
	r.tt.Type(" ")
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if got := r.app.picker.modelLabel().name; got != "Gamma model 12" || r.app.picker.modelOpen.Peek() {
		t.Errorf("Enter picked %q and left the panel open %v", got, r.app.picker.modelOpen.Peek())
	}
}

// A search that finds nothing says so, and Enter then picks nothing. Escape
// empties the field first, and closes the panel next, and stops no Run.
func TestAModelSearchThatFindsNothing(t *testing.T) {
	r := newRig(t)
	r.running()
	r.offerMany()
	r.openModels()
	r.tt.Type("delta")
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	if !r.shows("No model matches “delta”.") || !r.app.picker.modelOpen.Peek() {
		t.Fatalf("the panel shows %q, open %v", r.tt.Texts(), r.app.picker.modelOpen.Peek())
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if !r.shows("Gamma model 11") || !r.app.picker.modelOpen.Peek() {
		t.Fatalf("Escape left %q, open %v, want every model again", r.tt.Texts(), r.app.picker.modelOpen.Peek())
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if r.app.picker.modelOpen.Peek() || r.daemon.count(func() int { return r.daemon.aborts }) != 0 {
		t.Error("the second Escape left the panel open or stopped the Run")
	}
}

// Over the composer of a conversation the panel stands on its button, so it
// keeps its height as the search leaves fewer models: the field the person
// types in stays where it is.
func TestTheModelSearchStaysInPlace(t *testing.T) {
	r := newRig(t)
	r.running()
	r.offerMany()
	r.openModels()
	field := func() ui.Rect {
		t.Helper()
		settle(r.tt)
		at, ok := r.tt.AccessNamed("Search the models")
		if !ok {
			t.Fatalf("the panel has no field: %q", r.tt.Texts())
		}
		return at.Bounds
	}
	before := field()
	r.tt.Type("beta 03")
	if after := field(); after != before {
		t.Errorf("the field went from %v to %v", before, after)
	}
}
