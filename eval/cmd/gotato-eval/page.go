package main

import (
	"fmt"
	"html"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/eval/metrics"
)

// The page's colors as tokens, for a light scheme and for a dark one. The series
// colors, s1 to s8, are a categorical order, one per trial or per side.
const (
	lightColors = `--page:#f9f9f9;--surface:#ffffff;--ink:#191919;--ink-2:#666666;--grid:#e7e7e7;--axis:#c2c2c2;
--s1:#257de0;--s2:#f47230;--s3:#00b894;--s4:#f2a600;--s5:#ee7fac;--s6:#008a17;--s7:#6a4ce2;--s8:#ec4647`
	darkColors = `--page:#0b0b0b;--surface:#191919;--ink:#efefef;--ink-2:#9c9c9c;--grid:#303030;--axis:#474747;
--s1:#338ced;--s2:#e76624;--s3:#00a888;--s4:#d28e05;--s5:#e24d8b;--s6:#0aac23;--s7:#9887ef;--s8:#eb6263`
)

// pageStyle is the page's style, but for the dash of each kind of mark.
const pageStyle = `:root{` + lightColors + `}
@media (prefers-color-scheme: dark){:root:not([data-theme="light"]){` + darkColors + `}}
:root[data-theme="dark"]{` + darkColors + `}
body{margin:0;background:var(--page);color:var(--ink);font:14px/1.45 system-ui,-apple-system,sans-serif}
main{max-width:720px;margin:0 auto;padding:16px}
h1{font-size:20px;margin:8px 0 4px}h2{font-size:16px;margin:28px 0 4px}h3{font-size:13px;font-weight:600;margin:14px 0 2px;color:var(--ink-2)}
p{margin:4px 0;color:var(--ink-2)}
figure{margin:0 0 8px;background:var(--surface);border-radius:8px;padding:8px}
svg{display:block;width:100%;height:auto}
.grid{stroke:var(--grid);stroke-width:1}.axis{stroke:var(--axis);stroke-width:1}
.tick{fill:var(--ink-2);font-size:11px}
.line{fill:none;stroke-width:2;stroke-linejoin:round;stroke-linecap:round}
.mark{stroke:var(--ink-2);stroke-width:1}
.legend{display:flex;flex-wrap:wrap;gap:4px 16px;font-size:12px;color:var(--ink-2);margin:6px 0}
.legend span{display:inline-flex;align-items:center;gap:6px}
.legend svg{display:inline-block;width:auto;flex:none}
table{border-collapse:collapse;font-size:12px;margin:6px 0;width:100%}
th,td{text-align:right;padding:3px 6px;border-bottom:1px solid var(--grid)}th:first-child,td:first-child{text-align:left}
th{color:var(--ink-2);font-weight:600}`

// seriesColors is how many series get a color of their own; later ones
// repeat the order.
const seriesColors = 8

// drawnTrial is a trial as the page draws it, with the side and color the
// caller gives it.
type drawnTrial struct {
	trial trial
	side  string
	color string
}

// runTrials is a run's trials as its own page draws them: each task's
// trials in the order of the series colors.
func runTrials(trials []trial) []drawnTrial {
	seen := map[string]int{}
	out := make([]drawnTrial, len(trials))
	for i, t := range trials {
		out[i] = drawnTrial{trial: t, color: colorOf(seen[t.Task])}
		seen[t.Task]++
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
	fmt.Fprintf(&b, "<title>Curves %s</title><style>%s</style></head><body><main>", html.EscapeString(head.title), pageStyle+markStyle())
	fmt.Fprintf(&b, "<h1>%s</h1><p>%s</p>", html.EscapeString(head.heading), html.EscapeString(head.title))
	order, groups := groupBy(trials, func(d drawnTrial) string { return d.trial.Task })
	for _, id := range order {
		writeTask(&b, id, groups[id])
	}
	b.WriteString("</main></body></html>\n")
	return os.WriteFile(path, []byte(b.String()), fileMode)
}

// writeTask writes one task's section: its legend, its charts and a table of
// its trials.
func writeTask(b *strings.Builder, id string, trials []drawnTrial) {
	fmt.Fprintf(b, `<section><h2>%s</h2>`, html.EscapeString(id))
	views := make([]trialView, len(trials))
	for i, d := range trials {
		tr := d.trial.Trace
		views[i] = trialView{trial: d.trial.Trial, side: d.side, color: d.color, requests: len(tr.Requests), marks: tr.Marks, prompts: promptStarts(tr.Requests)}
	}
	writeLegend(b, views)
	for _, c := range curves {
		values := make([][]*float64, len(trials))
		for i, d := range trials {
			values[i] = c.of(d.trial.Trace)
		}
		if c.optional && !hasValue(values) {
			continue
		}
		fmt.Fprintf(b, `<h3>%s</h3><figure>`, html.EscapeString(c.title))
		writeChart(b, c, values, views)
		b.WriteString(`</figure>`)
	}
	writeTrialTable(b, views, trials)
	b.WriteString(`</section>`)
}

// hasValue reports whether a trial has a value of a curve.
func hasValue(values [][]*float64) bool {
	return slices.ContainsFunc(values, func(trial []*float64) bool {
		return slices.ContainsFunc(trial, func(v *float64) bool { return v != nil })
	})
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
	for _, look := range markLooks {
		fmt.Fprintf(b, `<span><svg width="10" height="14" aria-hidden="true"><line x1="5" y1="0" x2="5" y2="14" class="mark %s"/></svg>%s</span>`, look.kind, look.name)
	}
	b.WriteString(`<span>ticks under the axis: a new prompt</span></div>`)
}

// trialColumns are the columns of the table of trials after its first, which
// names the trial: each a title and a cell in text.
var trialColumns = []struct {
	title string
	cell  func(trial) string
}{
	{"pass", func(t trial) string { return strconv.FormatBool(t.Metrics.Pass) }},
	{"requests", func(t trial) string { return strconv.Itoa(t.Metrics.Requests) }},
	{"cost", func(t trial) string { return optional(t.Metrics.CostUSD, cost) }},
	{"growth/req", func(t trial) string { return optional(t.Metrics.ContextGrowth, rounded) }},
	{"cache breaks", func(t trial) string { return optional(optionalNumber(t.Metrics.CacheBreaks), plain) }},
	{"tool share", func(t trial) string { return optional(t.Metrics.ToolResultShare, percent) }},
	{"cache hit", func(t trial) string { return optional(t.Metrics.CacheHitRate, percent) }},
	{"steady hit", func(t trial) string { return optional(t.Metrics.SteadyCacheHitRate, percent) }},
	{"largest closable part, last request", func(t trial) string {
		largest, share := metrics.LargestPart(t.Trace.Requests)
		return strings.TrimSpace(largest + " " + optional(share, percent))
	}},
}

// writeTrialTable writes the readings of each trial as a table, the
// charts' numbers in text, each trial named with its side.
func writeTrialTable(b *strings.Builder, views []trialView, trials []drawnTrial) {
	b.WriteString(`<table><thead><tr><th>trial</th>`)
	for _, c := range trialColumns {
		fmt.Fprintf(b, `<th>%s</th>`, c.title)
	}
	b.WriteString(`</tr></thead><tbody>`)
	for i, d := range trials {
		fmt.Fprintf(b, `<tr><td>%s</td>`, html.EscapeString(views[i].name()))
		for _, c := range trialColumns {
			fmt.Fprintf(b, `<td>%s</td>`, html.EscapeString(c.cell(d.trial)))
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</tbody></table>`)
}

// colorOf is the i-th of the series colors.
func colorOf(i int) string { return fmt.Sprintf("var(--s%d)", i%seriesColors+1) }
