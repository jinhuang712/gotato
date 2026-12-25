// Package offertest reads, for tests, which tools a request tells its model of.
// A request holds the words of a notice and none of its Facts, so these are
// read as a model reads them.
package offertest

import (
	"encoding/json"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	noticeOpen  = "<system:" + contract.LetterToolsOffered + ">"
	noticeClose = "</system:" + contract.LetterToolsOffered + ">"
	goneLead    = "Tools you can run with call no longer: "
)

// Told are the lines of the tools that request tells its model of, by name, the
// later over the earlier. A group of tools has the name "group.*".
func Told(request models.ModelRequest) map[string]string {
	told := map[string]string{}
	for text := range noticeTexts(request) {
		for line := range strings.Lines(strings.TrimSuffix(strings.TrimPrefix(text, noticeOpen), noticeClose)) {
			read(told, strings.TrimSuffix(line, "\n"))
		}
	}
	return told
}

// read applies one line of a notice to told.
func read(told map[string]string, line string) {
	if gone, ok := strings.CutPrefix(line, goneLead); ok {
		for name := range strings.SplitSeq(gone, ", ") {
			delete(told, name)
		}
		return
	}
	if group, ok := strings.CutPrefix(line, "- "); ok {
		name, _, _ := strings.Cut(group, " ")
		told[name+".*"] = line
		return
	}
	var tool struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(line), &tool) == nil && tool.Name != "" {
		told[tool.Name] = line
	}
}

// OfServers names the tools of MCP servers that request tells its model of, in
// order.
func OfServers(request models.ModelRequest) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(Told(request))) {
		if _, _, ok := contract.MCPToolOf(name); ok {
			names = append(names, name)
		}
	}
	return names
}

// Notices counts the notices of request that tell of tools and hold part.
func Notices(request models.ModelRequest, part string) int {
	count := 0
	for text := range noticeTexts(request) {
		if strings.Contains(text, part) {
			count++
		}
	}
	return count
}

// noticeTexts are the notices of request that tell of tools.
func noticeTexts(request models.ModelRequest) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, m := range request.Messages {
			if text := models.TextOf(m); m.Role == models.RoleNotice && strings.HasPrefix(text, noticeOpen) && !yield(text) {
				return
			}
		}
	}
}
