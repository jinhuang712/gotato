package window

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
)

// contentKind is a kind of content of the requests.
type contentKind int

const (
	contentResults contentKind = iota
	contentOutput
	contentHistory
	contentInstructions
	contentCompaction
	contentUser
	contentKinds
)

var iconInstructions = icon(`<rect x="3" y="2.3" width="10" height="11.4" rx="1.6"/><path d="M5.8 5.4h4.4M5.8 8h4.4M5.8 10.6h2.4"/>`)

// contentSigns are the signs of the kinds of content. The card's Conversation is
// not History: it has the output and some tools in it.
var contentSigns = [contentKinds]sign{
	contentResults:      {"Tool results", iconToolBash, colors.contents[contentResults]},
	contentOutput:       {"Output", iconOutput, colors.contents[contentOutput]},
	contentHistory:      {"History", iconChat, colors.contents[contentHistory]},
	contentInstructions: {"Instructions", iconInstructions, colors.contents[contentInstructions]},
	contentCompaction:   {compactionRow, iconCompaction, colors.contents[contentCompaction]},
	contentUser:         {"User input", iconYou, colors.contents[contentUser]},
}

// costContent is one kind of content of the requests and what it comes to. tools
// are the tools that make up the results, each of them of that kind and in its
// color, with a name and an icon of its own.
type costContent struct {
	sign

	kind   contentKind
	amount float64
	tools  []costContent
}

// toolsShown is how many tools the results unfold to. The rest are one row.
const toolsShown = 8

// costSplit shares the requests out by what they carried.
type costSplit struct {
	contents [contentKinds]float64
	tools    map[string]float64
}

// add shares out one request. That of a compaction is the compaction's whole.
// The input of any other goes by the estimated size of its parts. The rest
// is the history: the replies, their reasoning and tool calls, the segments and
// the notices. A request recorded without the size of the person's messages has
// zero there, which cannot be told from none, so all of them count as history;
// and so does all the input of a request with no recorded sizes.
func (c *costSplit) add(r *costRequest) {
	if r.turn.IsCompaction() {
		c.contents[contentCompaction] += r.amount
		return
	}
	input := r.amounts[tokenHit] + r.amounts[tokenFresh] + r.amounts[tokenWrite]
	rest := input
	take := func(tokens int) float64 {
		// [CONTRACT] the contents add up to the total, so none takes more than is left.
		part := min(input*float64(tokens)/float64(r.turn.Request.Total), rest)
		rest -= part
		return part
	}
	if sizes := r.turn.Request; sizes != nil && sizes.Total > 0 {
		c.contents[contentInstructions] += take(sizes.Setup)
		for _, result := range sizes.Results {
			if c.tools == nil {
				c.tools = make(map[string]float64)
			}
			part := take(result.Tokens)
			c.tools[result.Tool] += part
			c.contents[contentResults] += part
		}
		c.contents[contentUser] += take(sizes.User)
	}
	c.contents[contentOutput] += r.amounts[tokenOutput]
	c.contents[contentHistory] += rest
}

// rows are the contents of the split, the highest first. A compaction has one
// when there was one, the person's messages when their size is known, and the
// tools when there were results.
func (c *costSplit) rows() []costContent {
	var rows []costContent
	for i, amount := range c.contents {
		kind := contentKind(i)
		row := costContent{sign: contentSigns[kind], kind: kind, amount: amount}
		switch {
		case (kind == contentCompaction || kind == contentUser) && amount == 0, kind == contentResults && len(c.tools) == 0:
			continue
		case kind == contentResults:
			row.tools = c.toolRows()
		}
		rows = append(rows, row)
	}
	sortByAmount(rows)
	return rows
}

func (c *costSplit) toolRows() []costContent {
	var rows []costContent
	for id, amount := range c.tools {
		mark := toolIcons[id]
		if mark == nil {
			mark = iconToolOther
		}
		rows = append(rows, resultRow(toolName(id), mark, amount))
	}
	sortByAmount(rows)
	if past := len(rows) - toolsShown; past > 1 {
		rows = append(rows[:toolsShown:toolsShown], resultRow(plural(past, "other tool"), iconToolOther, contentSum(rows[toolsShown:])))
	}
	return rows
}

// resultRow is what some of the tool results come to.
func resultRow(name string, mark *ui.SVG, amount float64) costContent {
	return costContent{sign: sign{name, mark, contentSigns[contentResults].ink}, kind: contentResults, amount: amount}
}

// sortByAmount sorts contents by amount, and by name where that is the same.
func sortByAmount(rows []costContent) {
	slices.SortFunc(rows, func(x, y costContent) int {
		return cmp.Or(cmp.Compare(y.amount, x.amount), cmp.Compare(x.name, y.name))
	})
}

func contentSum(rows []costContent) float64 {
	sum := 0.0
	for _, row := range rows {
		sum += row.amount
	}
	return sum
}
