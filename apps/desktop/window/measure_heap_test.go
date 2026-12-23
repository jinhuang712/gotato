package window

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/catalog"
)

// mib is the bytes of a mebibyte.
const mib = 1 << 20

// heapNow collects the garbage and returns the bytes of the live heap,
// writing a heap profile named name.pprof to the directory measureOutEnv
// names, when it is set.
func heapNow(t *testing.T, name string) float64 {
	t.Helper()
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if dir := os.Getenv(measureOutEnv); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".pprof"))
		if err != nil {
			t.Fatal(err)
		}
		if err := pprof.WriteHeapProfile(f); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return float64(m.HeapAlloc) / mib
}

// ratesOf is the catalog's rates as the Daemon lists them.
func ratesOf(r *catalog.Rates) *contract.Rates {
	if r == nil {
		return nil
	}
	out := &contract.Rates{Prices: contract.Prices(r.Prices)}
	for _, t := range r.Tiers {
		out.Tiers = append(out.Tiers, contract.RateTier{AboveTokens: t.AboveTokens, Prices: contract.Prices(t.Prices)})
	}
	return out
}

// embeddedDaemon is a fake Daemon that lists every provider of the
// catalog the app ships, and answers each with all its models.
func embeddedDaemon() (*modelsDaemon, string, int) {
	cat := catalog.Embedded()
	d := &modelsDaemon{
		fakeDaemon: &fakeDaemon{keySet: true, events: make(chan core.Event, 1)},
		models:     map[string][]contract.ShownModel{},
	}
	biggest, total := "", 0
	for id, p := range cat.Providers {
		info := contract.ProviderInfo{ID: id, Name: p.Name}
		var models []contract.ShownModel
		for mid, m := range p.Models {
			models = append(models, contract.ShownModel{ID: id + "/" + mid, Name: m.Name,
				Provider: p.Name, WindowTokens: m.Window, Efforts: m.Efforts, Rates: ratesOf(m.Rates)})
		}
		d.models[id], total = models, total+len(models)
		if len(models) > len(d.models[biggest]) {
			biggest = id
		}
		d.catalog.Providers = append(d.catalog.Providers, info)
	}
	slices.SortFunc(d.catalog.Providers, func(a, b contract.ProviderInfo) int { return strings.Compare(a.ID, b.ID) })
	for i := range d.catalog.Providers {
		if d.catalog.Providers[i].ID == biggest {
			d.catalog.Providers[i].Connected, d.catalog.Providers[i].Added = true, true
		}
	}
	d.catalog.KeySet = true
	return d, biggest, total
}

// conversationHeap is the live heap while a window shows the conversation of the
// Events, scrolled from its end to its start at the point. The window is let go
// with the return, so that what is measured next does not count it.
func conversationHeap(t *testing.T, history []core.Event, at ui.Point) float64 {
	t.Helper()
	w := newLongWindow(history)
	if w.cv.view == nil {
		t.Fatal("the conversation shows no stream")
	}
	for range measureScrollMax {
		if first, _ := w.cv.view.list.Visible(); first == 0 {
			break
		}
		w.tt.Scroll(at, 0, -measureScrollStep)
	}
	heap := heapNow(t, "heap-conversation")
	runtime.KeepAlive(w)
	return heap
}

// Where the window's memory goes: the live heap after the long conversation
// opened and scrolled through once, after Settings > Models showed all the
// models of the biggest provider of the shipped catalog and then a search of
// the catalog, and after Settings closed.
func TestMeasureHeap(t *testing.T) {
	skipUnlessMeasuring(t)
	base := heapNow(t, "heap-start")
	history, _ := longEvents(t)
	at := ui.Point{X: float32(sidebarWidth + (snapWidth-sidebarWidth)/2), Y: float32(snapHeight / 2)}
	conversation := conversationHeap(t, history, at)

	d, biggest, total := embeddedDaemon()
	r := &rig{t: t, daemon: d.fakeDaemon, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: d, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(r.app.View, snapWidth, snapHeight, ui.TesterOptions{Dark: true})
	r.app.Start()
	r.until("the catalog loads", r.app.catalog.heard)
	r.app.panes.settingsShown.Set(true)
	r.app.panes.settingsPage.Set(pageModels)
	r.tt.Frame()
	r.until("the provider loads", func() bool { return r.app.models.read() > 0 })
	r.app.models.unfolded.Set(map[string]bool{biggest: true})
	r.tt.Frame()
	for range measureScrollMax {
		r.tt.Scroll(at, 0, measureScrollStep)
	}
	r.app.models.providerSearch.open.Set(true)
	r.app.models.providerSearch.text.Set("a")
	r.tt.Frame()
	models := heapNow(t, "heap-models")
	r.app.ToggleSettings()
	r.tt.Frame()
	closed := heapNow(t, "heap-settings-closed")
	how := fmt.Sprintf("runtime.MemStats.HeapAlloc after two runtime.GC, in MiB, of the test process; the catalog shipped: %d providers, %d models, %q open with %d",
		len(d.catalog.Providers), total, biggest, len(d.models[biggest]))
	writeMeasures(t, "heap", []measure{
		{ID: "heap_start", Name: "Heap before any window", Value: base, Unit: "MiB", How: how},
		{ID: "heap_conversation", Name: "Heap with the 1000-message conversation scrolled through", Value: conversation, Unit: "MiB", How: how},
		{ID: "heap_models", Name: "Heap with Settings > Models open", Value: models, Unit: "MiB", How: how},
		{ID: "heap_settings_closed", Name: "Heap after Settings closed", Value: closed, Unit: "MiB", How: how},
	})
}
