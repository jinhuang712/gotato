package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/testkit"
)

// The catalog reads pricing.json each time it is asked: a model with rates
// carries them, one without carries none, and a file that does not parse is
// a problem.
func TestCatalogReadsRates(t *testing.T) {
	dir := t.TempDir()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *Config) { cfg.GlobalDir = dir })
	catalog := func() contract.Catalog {
		var c contract.Catalog
		if code := r.do(http.MethodGet, contract.RouteCatalog, nil, &c); code != http.StatusOK {
			t.Fatalf("catalog = %d", code)
		}
		return c
	}
	for _, m := range catalog().Models {
		if m.Rates != nil {
			t.Fatalf("with no pricing file, %s has rates %+v", m.ID, m.Rates)
		}
	}
	file := filepath.Join(dir, contract.PricingFile)
	raw := `{"claude-opus-5-5": {"input": 3, "cache_read": 0.3, "cache_write": 3.75, "output": 15}}`
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	got := catalog()
	for _, m := range got.Models {
		switch {
		case m.ID == "claude-opus-5-5" && (m.Rates == nil || *m.Rates != contract.Rates{Input: 3, CacheRead: 0.3, CacheWrite: 3.75, Output: 15}):
			t.Errorf("opus rates = %+v", m.Rates)
		case m.ID != "claude-opus-5-5" && m.Rates != nil:
			t.Errorf("%s has rates %+v", m.ID, m.Rates)
		}
	}
	if DefaultModels[1].Rates != nil {
		t.Error("reading the rates changed DefaultModels")
	}
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := catalog(); len(got.Problems) != 1 {
		t.Errorf("a broken pricing file gives problems %q", got.Problems)
	}
}
