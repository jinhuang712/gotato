package window

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
)

// The kinds of content of the requests, in the order of look.contents.
const (
	contentResults = iota
	contentOutput
	contentHistory
	contentInstructions
	contentCompaction
	contentUser
	contentKinds
)

// contentNames name the kinds of content as the person reads them. The card's
// Conversation is not History: it has the output and some tools in it.
var contentNames = [contentKinds]string{"Tool results", "Output", "History", "Instructions", compactionRow, "User input"}

var iconInstructions = icon(`<rect x="3" y="2.3" width="10" height="11.4" rx="1.6"/><path d="M5.8 5.4h4.4M5.8 8h4.4M5.8 10.6h2.4"/>`)

// contentMarks are the icons of the kinds of content.
var contentMarks = [contentKinds]*ui.SVG{iconToolBash, iconOutput, iconChat, iconInstructions, iconCompaction, iconYou}

// costContent is one kind of content of the requests and what it comes to. tools
// are the tools that make up the results, each of them of that kind.
type costContent struct {
	kind   int
	name   string
	mark   *ui.SVG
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
	for kind, amount := range c.contents {
		row := costContent{kind: kind, name: contentNames[kind], mark: contentMarks[kind], amount: amount}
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
		rows = append(rows, costContent{kind: contentResults, name: toolName(id), mark: mark, amount: amount})
	}
	sortByAmount(rows)
	if past := len(rows) - toolsShown; past > 1 {
		rows = append(rows[:toolsShown:toolsShown], costContent{kind: contentResults, name: plural(past, "other tool"), mark: iconToolOther, amount: contentSum(rows[toolsShown:])})
	}
	return rows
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
