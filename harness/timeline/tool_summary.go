package timeline

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Recap is the tool call recap the model wrote in the call, or "".
func (t *ToolCall) Recap() string {
	var args contract.ToolCallRecapArgs
	if json.Unmarshal(t.Args, &args) != nil {
		return ""
	}
	return args.ToolCallRecap
}

// summary returns the one line a tool Item shows of its arguments.
func summary(toolID string, args []byte) string {
	var a struct {
		Path    string   `json:"path"`
		Command string   `json:"command"`
		Name    string   `json:"name"`
		Query   string   `json:"query"`
		URL     string   `json:"url"`
		Server  string   `json:"server"`
		Names   []string `json:"names"`
		Tool    string   `json:"tool"`
		Prompt  string   `json:"prompt"`
		To      string   `json:"to"`
		Message string   `json:"message"`
		Body    string   `json:"body"`
		ID      string   `json:"id"`
		Session string   `json:"session_id"`
		Action  string   `json:"action"`
	}
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	switch toolID {
	case contract.ToolRead, contract.ToolView, contract.ToolWrite, contract.ToolEdit:
		return a.Path
	case contract.ToolBash:
		return firstLine(a.Command)
	case contract.ToolWebSearch, models.PickToolName:
		return firstLine(a.Query)
	case contract.ToolWebFetch:
		return firstLine(a.URL)
	case contract.ToolLoadSkill:
		return a.Name
	case contract.ToolMCPSearch:
		return firstLine(cmp.Or(a.Server, a.Query, strings.Join(a.Names, ", ")))
	case contract.ToolCallTool:
		return a.Tool
	case contract.ToolSpawn:
		return firstLine(a.Prompt)
	case contract.ToolSend:
		if a.To != "" {
			return firstLine(a.To + ": " + a.Message)
		}
		return firstLine(a.Message)
	case contract.ToolPeek, contract.ToolControl:
		return firstLine(strings.TrimSpace(a.Action + " " + a.Session))
	case contract.ToolRemember:
		return firstLine(cmp.Or(strings.TrimSpace(a.Body), a.ID))
	}
	return ""
}

// firstLine is the first line of text, at most MaxSummaryRunes of it.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	if utf8.RuneCountInString(line) > MaxSummaryRunes {
		line = string([]rune(line)[:MaxSummaryRunes])
	}
	return line
}

// handedAs is the name of the file the person handed over in items at path, or
// path itself when they handed over none there: a pasted image is kept under a path
// that says nothing to them.
func handedAs(items []*Item, path string) string {
	for _, it := range slices.Backward(items) {
		for _, f := range it.Files {
			if f.Path == path {
				return f.Plain()
			}
		}
	}
	return path
}
