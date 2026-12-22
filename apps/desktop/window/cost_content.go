package window

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
)

// costContent is one kind of content of the requests and what it comes to. tools
// are the tools that make up the results.
type costContent struct {
	name   string
	mark   *ui.SVG
	amount float64
	tools  []costContent
}

// toolsShown is how many tools the results unfold to. The rest are one row.
const toolsShown = 8

// The names of the contents.
const (
	contentResults      = "Tool results"
	contentOutput       = "Output"
	contentMessages     = "Messages"
	contentInstructions = "Instructions"
	contentCompaction   = compactionRow
)

var iconInstructions = icon(`<rect x="3" y="2.3" width="10" height="11.4" rx="1.6"/><path d="M5.8 5.4h4.4M5.8 8h4.4M5.8 10.6h2.4"/>`)

// costSplit shares the requests out by what they carried.
type costSplit struct {
	output, messages, instructions, compaction float64
	tools                                      map[string]float64
}

// add shares out one request. That of a compaction is the compaction's whole.
// The input of any other goes by the estimated size of its parts. What no size
// tells apart, the history and the person's messages, is the messages, and so is
// all the input of a request with no recorded sizes. The card's Conversation is
// another amount, with the output and some tools in it, so the names differ.
func (c *costSplit) add(r costRequest) {
	if r.turn.Number == 0 {
		c.compaction += r.amount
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
		c.instructions += take(sizes.Setup)
		for _, result := range sizes.Results {
			if c.tools == nil {
				c.tools = make(map[string]float64)
			}
			c.tools[result.Tool] += take(result.Tokens)
		}
	}
	c.output += r.amounts[tokenOutput]
	c.messages += rest
}

// contents are the rows of the split, the highest first. A compaction has one
// when there was one, and the tools when there were results.
func (c *costSplit) contents() []costContent {
	rows := []costContent{
		{name: contentOutput, mark: iconOutput, amount: c.output},
		{name: contentMessages, mark: iconChat, amount: c.messages},
		{name: contentInstructions, mark: iconInstructions, amount: c.instructions},
	}
	if tools := c.toolRows(); len(tools) > 0 {
		rows = append(rows, costContent{name: contentResults, mark: iconToolOther, amount: contentSum(tools), tools: tools})
	}
	if c.compaction > 0 {
		rows = append(rows, costContent{name: contentCompaction, mark: iconCompaction, amount: c.compaction})
	}
	highestFirst(rows)
	return rows
}

func (c *costSplit) toolRows() []costContent {
	var rows []costContent
	for id, amount := range c.tools {
		mark := toolIcons[id]
		if mark == nil {
			mark = iconToolOther
		}
		rows = append(rows, costContent{name: toolName(id), mark: mark, amount: amount})
	}
	highestFirst(rows)
	if past := len(rows) - toolsShown; past > 1 {
		rows = append(rows[:toolsShown:toolsShown], costContent{name: plural(past, "other tool"), mark: iconToolOther, amount: contentSum(rows[toolsShown:])})
	}
	return rows
}

// highestFirst sorts contents by amount, and by name where that is the same.
func highestFirst(rows []costContent) {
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
