package desktop_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// usageChecks compare the views of what an inspected conversation used, the
// ledger, Speed, Cache and Cost, with what the model said of its requests.
type usageChecks struct{ *inspected }

// checkLedger opens the usage of the conversation from a reply. Its rows
// name every request, the newest first, with the output tokens the model said,
// and a line says that the last one reused nothing.
func (v usageChecks) checkLedger(reply string) {
	v.t.Helper()
	if err := v.tt.RightClick(reply); err != nil {
		v.t.Fatal(err)
	}
	v.tt.Frame()
	v.click("Open usage")
	v.until("The last request could not reuse the cache", "Compaction · Segment #1")
	var outputs []string
	for _, text := range v.tt.Texts() {
		for _, u := range v.model.used {
			if text == strconv.FormatUint(u.OutputTokens, 10) {
				outputs = append(outputs, text)
			}
		}
	}
	var want []string
	for _, u := range slices.Backward(v.model.used) {
		want = append(want, strconv.FormatUint(u.OutputTokens, 10))
	}
	if !slices.Equal(outputs, want) {
		v.t.Errorf("the ledger shows the outputs %q, the model used %q", outputs, want)
	}
}

// checkSpeed opens the Speed view from its card. It counts each reply once and
// no compaction, adds up what the replies wrote, and has a gap where the
// compaction took place.
func (v usageChecks) checkSpeed(used []models.Usage) {
	v.t.Helper()
	v.app.ToggleOverview()
	v.press("Speed")
	v.until("Output speed", "Total output")
	var output uint64
	for _, u := range used {
		output += u.OutputTokens
	}
	texts := strings.Join(v.tt.Texts(), "\n")
	for _, want := range []string{fmt.Sprintf("Replies\n%d\n", len(used)), "Total output\n" + withCommas(output) + "\n", "Compaction gaps\n1\n"} {
		if !strings.Contains(texts, want) {
			v.t.Errorf("the Speed view does not say %q: %q", want, v.tt.Texts())
		}
	}
}

// checkCache opens the Cache view from its card. Its totals are those of every
// request, the ones for a Recap included, and it lists the miss of the request
// that reused nothing.
func (v usageChecks) checkCache() {
	v.t.Helper()
	v.app.ToggleOverview()
	v.press("Cache")
	v.until("Hit rate", "Total input")
	total := v.model.total()
	fresh := total.InputTokens - total.CacheReadTokens - total.CacheWriteTokens
	texts := strings.Join(v.tt.Texts(), "\n")
	for name, tokens := range map[string]uint64{"Total input": total.InputTokens, "Cache hit": total.CacheReadTokens, "Cache write": total.CacheWriteTokens, "Not cached": fresh} {
		if want := name + "\n" + withCommas(tokens) + "\n"; !strings.Contains(texts, want) {
			v.t.Errorf("the Cache view does not say %q: %q", want, v.tt.Texts())
		}
	}
	v.press("Cache misses")
	v.until("Cause unknown", "0.0%")
}

// rates are the prices of the model, as the Daemon gives them.
func (v usageChecks) rates() contract.Rates {
	v.t.Helper()
	provider, err := v.c.Provider(v.t.Context(), "anthropic")
	if err != nil {
		v.t.Fatal(err)
	}
	for _, m := range provider.Models {
		if strings.HasSuffix(m.ID, pricedModel) && m.Rates != nil {
			return *m.Rates
		}
	}
	v.t.Fatalf("the Daemon has no rates for %s", pricedModel)
	return contract.Rates{}
}

// checkCost opens the Cost view from its card. It counts the tokens and the
// price of every request, the ones for a Recap included, names each request by
// what triggered it, and has the person's messages apart from the history.
func (v usageChecks) checkCost() {
	v.t.Helper()
	v.app.ToggleOverview()
	v.press("Cost")
	v.until("By pricing", "Per request")
	total, rates := v.model.total(), v.rates()
	fresh := total.InputTokens - total.CacheReadTokens - total.CacheWriteTokens
	const perMillion = 1e6
	whole := 0.0
	texts := strings.Join(v.tt.Texts(), "\n")
	for _, kind := range []struct {
		name   string
		tokens uint64
		rate   float64
	}{
		{"Cache hit", total.CacheReadTokens, rates.CacheRead}, {"Not cached", fresh, rates.Input},
		{"Cache write", total.CacheWriteTokens, rates.CacheWrite}, {"Output", total.OutputTokens, rates.Output},
	} {
		cost := float64(kind.tokens) * kind.rate / perMillion
		whole += cost
		if want := kind.name + "\n" + withCommas(kind.tokens) + " tokens\n"; !strings.Contains(texts, want) {
			v.t.Errorf("the Cost view does not say %q: %q", want, v.tt.Texts())
		}
	}
	for _, want := range []string{
		fmt.Sprintf("$%.3f\nTotal cost\n", whole), fmt.Sprintf("Requests\n%d\n", v.model.Calls()),
		"And now?", "Read · ", "Compaction · Segment #1", "User input", "History",
	} {
		if !strings.Contains(texts, want) {
			v.t.Errorf("the Cost view does not say %q: %q", want, v.tt.Texts())
		}
	}
}

// withCommas writes a count as the window does: 52,927.
func withCommas(n uint64) string {
	if n < 1000 {
		return strconv.FormatUint(n, 10)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}
