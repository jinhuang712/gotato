package main

import (
	"fmt"
	"html"
	"os"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// pageStyle is the page's style: its colors are tokens, chosen again for a
// dark scheme. The series colors are a categorical order, one per trial or per side.
const pageStyle = `:root{--page:#f9f9f9;--surface:#ffffff;--ink:#191919;--ink-2:#666666;--grid:#e7e7e7;--axis:#c2c2c2;
--s1:#257de0;--s2:#f47230;--s3:#00b894;--s4:#f2a600;--s5:#ee7fac;--s6:#008a17;--s7:#6a4ce2;--s8:#ec4647}
@media (prefers-color-scheme: dark){:root:not([data-theme="light"]){--page:#0b0b0b;--surface:#191919;--ink:#efefef;--ink-2:#9c9c9c;--grid:#303030;--axis:#474747;
--s1:#338ced;--s2:#e76624;--s3:#00a888;--s4:#d28e05;--s5:#e24d8b;--s6:#0aac23;--s7:#9887ef;--s8:#eb6263}}
:root[data-theme="dark"]{--page:#0b0b0b;--surface:#191919;--ink:#efefef;--ink-2:#9c9c9c;--grid:#303030;--axis:#474747;
--s1:#338ced;--s2:#e76624;--s3:#00a888;--s4:#d28e05;--s5:#e24d8b;--s6:#0aac23;--s7:#9887ef;--s8:#eb6263}
body{margin:0;background:var(--page);color:var(--ink);font:14px/1.45 system-ui,-apple-system,sans-serif}
main{max-width:720px;margin:0 auto;padding:16px}
h1{font-size:20px;margin:8px 0 4px}h2{font-size:16px;margin:28px 0 4px}h3{font-size:13px;font-weight:600;margin:14px 0 2px;color:var(--ink-2)}
p{margin:4px 0;color:var(--ink-2)}
figure{margin:0 0 8px;background:var(--surface);border-radius:8px;padding:8px}
svg{display:block;width:100%;height:auto}
.grid{stroke:var(--grid);stroke-width:1}.axis{stroke:var(--axis);stroke-width:1}
.tick{fill:var(--ink-2);font-size:11px}
.line{fill:none;stroke-width:2;stroke-linejoin:round;stroke-linecap:round}
.mark{stroke:var(--ink-2);stroke-width:1}.mark.compaction{stroke-dasharray:6 3}.mark.large_result{stroke-dasharray:2 3}
.legend{display:flex;flex-wrap:wrap;gap:4px 16px;font-size:12px;color:var(--ink-2);margin:6px 0}
.legend span{display:inline-flex;align-items:center;gap:6px}
.legend svg{display:inline-block;width:auto;flex:none}
table{border-collapse:collapse;font-size:12px;margin:6px 0;width:100%}
th,td{text-align:right;padding:3px 6px;border-bottom:1px solid var(--grid)}th:first-child,td:first-child{text-align:left}
th{color:var(--ink-2);font-weight:600}`

// seriesColors is how many series get a color of their own; later ones
// repeat the order.
const seriesColors = 8

// The geometry of a chart, in the units of its viewBox.
const (
	chartWidth   = 680.0
	chartHeight  = 190.0
	marginLeft   = 60.0
	marginRight  = 12.0
	marginTop    = 10.0
	marginBottom = 26.0
	gridLines    = 4
	// maxDots is the most requests a series shows a dot per request for.
	maxDots = 80
)

// curve is one chart's values: per trial, a value per request, nil where
// the trace has none.
type curve struct {
	title  string
	format func(float64) string
	// fixedMax is the top of the y axis, or 0 to take it from the values.
	fixedMax float64
	series   [][]*float64
}

// hasValues reports whether any trial has a value of the curve.
func (c curve) hasValues() bool {
	for _, series := range c.series {
		for _, v := range series {
			if v != nil {
				return true
			}
		}
	}
	return false
}

// trialView is what a chart shows of one trial besides its values: who it
// is, its color, its marks and where its prompts start.
type trialView struct {
	trial int
	// side is the run the trial belongs to on a page of two, else empty.
	side    string
	color   string
	marks   []trace.Mark
	prompts []promptStart
}

// name is how a mark or a dot names the trial: "trial 2", or "A trial 2"
// on a page of two runs.
func (v trialView) name() string {
	return strings.TrimSpace(v.side + " trial " + strconv.Itoa(v.trial))
}

// legendLabel is the trial's entry in the legend: its side on a page of two
// runs, else its name.
func (v trialView) legendLabel() string { return orDefault(v.side, v.name()) }

// drawnTrial is a trial as the page draws it: its line, and the side and
// color the caller gives it.
type drawnTrial struct {
	line  line
	side  string
	color string
}

// runTrials is a run's trials as its own page draws them: each task's
// trials in the order of the series colors.
func runTrials(lines []line) []drawnTrial {
	seen := map[string]int{}
	out := make([]drawnTrial, len(lines))
	for i, l := range lines {
		out[i] = drawnTrial{line: l, color: colorOf(seen[l.Task])}
		seen[l.Task]++
	}
	return out
}

// pageHead is what a page says it shows: its heading, and the title under
// it and in the tab.
type pageHead struct {
	heading, title string
}

// writePage writes the curves of trials as one HTML page to path: per task,
// a chart of each curve over the request number, a line per trial in the
// color the caller gave it.
func writePage(path string, head pageHead, trials []drawnTrial) error {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"/>")
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1"/>`)
	fmt.Fprintf(&b, "<title>Curves %s</title><style>%s</style></head><body><main>", html.EscapeString(head.title), pageStyle)
	fmt.Fprintf(&b, "<h1>%s</h1><p>%s</p>", html.EscapeString(head.heading), html.EscapeString(head.title))
	order, groups := groupBy(trials, func(d drawnTrial) string { return d.line.Task })
	for _, id := range order {
		writeTask(&b, id, groups[id])
	}
	b.WriteString("</main></body></html>\n")
	return os.WriteFile(path, []byte(b.String()), fileMode)
}

// groupByTask is the lines of each task, and the tasks in the order they
// first appear.
func groupByTask(lines []line) ([]string, map[string][]line) {
	return groupBy(lines, func(l line) string { return l.Task })
}

// groupBy is the items of each key, and the keys in the order they first
// appear.
func groupBy[T any](items []T, key func(T) string) ([]string, map[string][]T) {
	groups := map[string][]T{}
	var order []string
	for _, item := range items {
		k := key(item)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], item)
	}
	return order, groups
}

// writeTask writes one task's section: its legend, its charts and a table of
// its trials.
func writeTask(b *strings.Builder, id string, trials []drawnTrial) {
	fmt.Fprintf(b, `<section><h2>%s</h2>`, html.EscapeString(id))
	views := make([]trialView, len(trials))
	tokens := curve{title: "Prompt tokens", format: thousands}
	cache := curve{title: "Share of the prompt read from the cache", format: percentOf, fixedMax: 1}
	spend := curve{title: "Dollars so far", format: dollars}
	fixed := curve{title: "Prompt tokens no compaction shortens: the instruction and the tools", format: thousands}
	segments := curve{title: "Prompt tokens in Segments, which a merge shortens", format: thousands}
	closable := curve{title: "Prompt tokens a compaction closes: what came since the last one", format: thousands}
	for i, d := range trials {
		tr := d.line.Trace
		views[i] = trialView{trial: d.line.Trial, side: d.side, color: d.color, marks: tr.Marks, prompts: promptStarts(tr.Requests)}
		tokens.series = append(tokens.series, inputsOf(tr.Requests))
		cache.series = append(cache.series, metrics.CacheShare(tr.Requests))
		spend.series = append(spend.series, pointers(metrics.Spend(tr), len(tr.Requests)))
		fixed.series = append(fixed.series, metrics.GroupTokens(tr.Requests, trace.GroupFixed))
		segments.series = append(segments.series, metrics.GroupTokens(tr.Requests, trace.GroupMergeable))
		closable.series = append(closable.series, metrics.GroupTokens(tr.Requests, trace.GroupClosable))
	}
	writeLegend(b, views)
	charts := []curve{tokens, cache, spend}
	// The curves by part are drawn for an agent that tells its parts.
	for _, c := range []curve{fixed, segments, closable} {
		if c.hasValues() {
			charts = append(charts, c)
		}
	}
	for _, c := range charts {
		fmt.Fprintf(b, `<h3>%s</h3><figure>`, html.EscapeString(c.title))
		writeChart(b, c, views)
		b.WriteString(`</figure>`)
	}
	writeTrialTable(b, views, trials)
	b.WriteString(`</section>`)
}

// writeLegend writes the color of each entry, a trial or a side, once, and
// the kinds of marks.
func writeLegend(b *strings.Builder, views []trialView) {
	b.WriteString(`<div class="legend">`)
	seen := map[string]bool{}
	for _, v := range views {
		label := v.legendLabel()
		if seen[label] {
			continue
		}
		seen[label] = true
		fmt.Fprintf(b, `<span><svg width="18" height="8" aria-hidden="true"><line x1="1" y1="4" x2="17" y2="4" class="line" style="stroke:%s"/></svg>%s</span>`, v.color, html.EscapeString(label))
	}
	b.WriteString(`<span><svg width="10" height="14" aria-hidden="true"><line x1="5" y1="0" x2="5" y2="14" class="mark compaction"/></svg>compaction</span>`)
	b.WriteString(`<span><svg width="10" height="14" aria-hidden="true"><line x1="5" y1="0" x2="5" y2="14" class="mark large_result"/></svg>Tool Result over one page</span>`)
	b.WriteString(`<span>ticks under the axis: a new prompt</span></div>`)
}

// writeTrialTable writes the readings of each trial as a table, the
// charts' numbers in text, each trial named with its side.
func writeTrialTable(b *strings.Builder, views []trialView, trials []drawnTrial) {
	b.WriteString(`<table><thead><tr><th>trial</th><th>pass</th><th>requests</th><th>cost</th><th>growth/req</th><th>cache breaks</th><th>tool share</th><th>cache hit</th><th>steady hit</th><th>largest closable part, last request</th></tr></thead><tbody>`)
	for i, d := range trials {
		m := d.line.Metrics
		largest, share := metrics.LargestPart(d.line.Trace.Requests)
		fmt.Fprintf(b, `<tr><td>%s</td><td>%t</td><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
			html.EscapeString(views[i].name()), m.Pass, m.Requests, decimal(m.CostUSD, "$%.4f"), decimal(m.ContextGrowth, "%.0f"),
			count(m.CacheBreaks), percent(m.ToolResultShare), percent(m.CacheHitRate), percent(m.SteadyCacheHitRate), html.EscapeString(strings.TrimSpace(largest+" "+percent(share))))
	}
	b.WriteString(`</tbody></table>`)
}

// promptStart is the first request of a prompt.
type promptStart struct {
	// request is the request's index, and prompt the prompt's number.
	request, prompt int
}

// promptStarts is the first request of each prompt past the first.
func promptStarts(requests []trace.Request) []promptStart {
	var starts []promptStart
	for i := 1; i < len(requests); i++ {
		if requests[i].Prompt != requests[i-1].Prompt {
			starts = append(starts, promptStart{request: i, prompt: requests[i].Prompt})
		}
	}
	return starts
}

// inputsOf is each request's prompt tokens.
func inputsOf(requests []trace.Request) []*float64 {
	out := make([]*float64, len(requests))
	for i, r := range requests {
		if r.InputTokens != nil {
			v := float64(*r.InputTokens)
			out[i] = &v
		}
	}
	return out
}

// pointers is values as pointers, or n absent values when values is nil.
func pointers(values []float64, n int) []*float64 {
	out := make([]*float64, n)
	for i := range values {
		out[i] = &values[i]
	}
	return out
}

// colorOf is the i-th of the series colors.
func colorOf(i int) string { return fmt.Sprintf("var(--s%d)", i%seriesColors+1) }

// digitGroup is how many digits a thousands separator parts.
const digitGroup = 3

// thousands writes v, rounded, with a thousands separator.
func thousands(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	for i := len(s) - digitGroup; i > 0 && s[i-1] != '-'; i -= digitGroup {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// percentOf writes a share as a percentage.
func percentOf(v float64) string { return percent(&v) }

// dollars writes an amount of US dollars.
func dollars(v float64) string { return fmt.Sprintf("$%.3f", v) }
