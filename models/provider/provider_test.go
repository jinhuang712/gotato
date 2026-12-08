package provider

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models/catalog"
)

// A model's price tier is the smallest prompt size the catalog prices higher,
// and none when it prices every size alike.
func TestThePriceTierIsTheFirstHigherRate(t *testing.T) {
	for _, c := range []struct {
		rates *catalog.Rates
		want  int
	}{
		{nil, 0},
		{&catalog.Rates{Input: 1}, 0},
		{&catalog.Rates{Input: 1, Tiers: []catalog.RateTier{{AboveTokens: 272_000}, {AboveTokens: 100_000}}}, 100_000},
	} {
		var f Found
		f.Rates = c.rates
		if got := f.Describe("").Facts.PriceTierTokens; got != c.want {
			t.Errorf("%+v: price tier = %d, want %d", c.rates, got, c.want)
		}
	}
}

// A model keeps the prompt cache as long as the catalog, or the person over
// it, states, and 5 minutes when neither does.
func TestAModelSaysHowLongItsCacheIsKept(t *testing.T) {
	for minutes, want := range map[int]time.Duration{60: time.Hour, 30: 30 * time.Minute, 0: 5 * time.Minute, -1: 5 * time.Minute} {
		var f Found
		f.CacheMinutes = minutes
		if got := f.Describe("").Facts.CacheRetention; got != want {
			t.Errorf("%d minutes stated: the model says %v, want %v", minutes, got, want)
		}
	}
	stated := catalog.Model{CacheMinutes: 60}
	if got := stated.Over(catalog.Model{CacheMinutes: 5}).CacheMinutes; got != 5 {
		t.Errorf("5 minutes over 60 = %d", got)
	}
	if got := stated.Over(catalog.Model{}).CacheMinutes; got != 60 {
		t.Errorf("nothing over 60 minutes = %d", got)
	}
}

// A model says it takes images, and how large, as the catalog states it; a
// model the catalog states no inputs for takes none.
func TestAModelSaysWhichImagesItTakes(t *testing.T) {
	var seeing Found
	seeing.Inputs = []string{"text", catalog.InputImage}
	seeing.ImageEdgePixels, seeing.ImagePixels = 2576, 3_750_000
	got := seeing.Describe("").Facts
	if !got.Images || got.ImageEdgePixels != 2576 || got.ImagePixels != 3_750_000 {
		t.Errorf("a model that takes images = %+v", got)
	}
	var unknown Found
	if got := unknown.Describe("").Facts; got.Images || got.ImageEdgePixels != 0 || got.ImagePixels != 0 {
		t.Errorf("a model with no inputs stated = %+v, want no images", got)
	}
}

// A model says that its provider binds thinking when the catalog states it,
// so the wire asks the provider to drop reasoning it would refuse.
func TestAModelSaysThatItsProviderBindsThinking(t *testing.T) {
	var binding Found
	binding.ThinkingBinding = true
	if !binding.Describe("").Facts.ThinkingBinding {
		t.Error("a model whose catalog entry states the binding does not state it")
	}
	var unknown Found
	if unknown.Describe("").Facts.ThinkingBinding {
		t.Error("a model with no binding stated states one")
	}
}

// A model says that it takes a system message in mid-conversation when the
// catalog states it, so the wire sends a notice as one.
func TestAModelSaysThatItTakesASystemMessage(t *testing.T) {
	var takes Found
	takes.MidSystem = true
	if !takes.Describe("").Facts.MidSystem {
		t.Error("a model whose catalog entry states the system message does not state it")
	}
	var unknown Found
	if unknown.Describe("").Facts.MidSystem {
		t.Error("a model with no system message stated states one")
	}
}

// A model says that it writes notes between its tool calls when the catalog
// states it, so the wire asks for them.
func TestAModelSaysThatItWritesProgressNotes(t *testing.T) {
	var writes Found
	writes.ProgressNotes = true
	if !writes.Describe("").Facts.ProgressNotes {
		t.Error("a model whose catalog entry states the notes does not state them")
	}
	var unknown Found
	if unknown.Describe("").Facts.ProgressNotes {
		t.Error("a model with no notes stated states them")
	}
}

// A model's effort is one it takes, else high, else its least, else none.
func TestEffortsAreTheModelsOwn(t *testing.T) {
	for _, c := range []struct {
		efforts []string
		asked   string
		want    string
	}{
		{[]string{"low", "high"}, "low", "low"},
		{[]string{"low", "high"}, "xhigh", "high"},
		{[]string{"low", "medium"}, "", "low"},
		{nil, "high", ""},
	} {
		var f Found
		f.Efforts = c.efforts
		if got := f.EffortOr(c.asked); got != c.want {
			t.Errorf("%v asked %q = %q, want %q", c.efforts, c.asked, got, c.want)
		}
	}
}
