package window

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// triggerUnknown names a request when nothing says what triggered it.
const triggerUnknown = "Trigger not known"

// requestName is what triggered a request, in one line and in full, and its
// icon.
type requestName struct {
	title, full string
	mark        *ui.SVG
}

// costNameOf names a request by the person's message, or by the tool call before
// it, of the given items of the conversation.
func costNameOf(items []*timeline.Item, r costRequest) requestName {
	t := r.turn
	name := requestName{mark: usageGlyph(t)}
	switch origin := t.Origin; {
	case t.IsCompaction() && t.Failed:
		name.mark = iconAlert
		name.title, name.full = usageIdentity(t, failedCompactionName(t.Cause))
	case t.IsCompaction():
		name.title, name.full = usageIdentity(t, compactionRow)
	case messagePreview(origin.Prompt) != "" || origin.Recap != "":
		name.title, name.full = usageIdentity(t, "")
	case origin.ToolID != "":
		name.title, name.full = toolTrigger(items, r)
	case origin.ToolResults > 0:
		name.title = plural(origin.ToolResults, "tool result")
	default:
		name.title, name.mark = triggerUnknown, iconUnknown
	}
	name.full = cmp.Or(name.full, name.title)
	return name
}

// toolTrigger names the tool call before a request, looking in the conversation
// for what it was done to when the request does not say.
func toolTrigger(items []*timeline.Item, r costRequest) (title, full string) {
	return triggerOf(r.turn.Origin, cmp.Or(r.turn.Origin.Subject, calledWith(items, r)))
}

// triggerOf names the tool call before a request with its subject, what it was
// done to, and counts the calls that ran beside it. A command stands for itself.
func triggerOf(origin timeline.RequestOrigin, subject string) (title, full string) {
	title, full = toolName(origin.ToolID), toolName(origin.ToolID)
	switch {
	case subject == "":
	case origin.ToolID == contract.ToolBash:
		title, full = subject, subject
	case slices.Contains(fileTools, origin.ToolID):
		title, full = title+" · "+shortPath(subject), full+" · "+subject
	default:
		title += " · " + subject
		full = title
	}
	if origin.ToolResults > 1 {
		beside := fmt.Sprintf(" +%d", origin.ToolResults-1)
		title, full = title+beside, full+beside
	}
	return title, full
}

// calledWith is what the tool before a request was called with. It is "" when
// the conversation holds no such call between the reply before and the request,
// or several that differ.
func calledWith(items []*timeline.Item, r costRequest) string {
	if r.after.IsZero() || r.turn.StartedAt.IsZero() {
		return ""
	}
	found := ""
	for _, it := range slices.Backward(items) {
		if it.At.Before(r.after) {
			break
		}
		if it.Tool == nil || it.Tool.ToolID != r.turn.Origin.ToolID || it.At.After(r.turn.StartedAt) {
			continue
		}
		if found != "" && it.Tool.Summary != found {
			return ""
		}
		found = it.Tool.Summary
	}
	return found
}

// shortPath is a file with the folder it is in.
func shortPath(path string) string {
	folder := filepath.Base(filepath.Dir(path))
	if folder == "." || folder == string(filepath.Separator) {
		return filepath.Base(path)
	}
	return filepath.Join(folder, filepath.Base(path))
}
