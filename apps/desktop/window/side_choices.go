package window

import "slices"

// choice is one value of a setting of the sidebar's view, and the word the
// panel writes for it.
type choice struct{ value, label string }

// The values of the sidebar's view, in the order the panel offers them.
const (
	groupFolder = "folder"
	groupDate   = "date"
	groupNone   = "none"
	sortRecent  = "recent"
	sortCreated = "created"
	sortName    = "name"
	showAll     = "all"
	showRunning = "running"
	showWeek    = "7days"
	showMonth   = "30days"
)

var (
	groupings = []choice{{groupFolder, "Folder"}, {groupDate, "Date"}, {groupNone, "None"}}
	sortings  = []choice{{sortRecent, "Recent"}, {sortCreated, "Created"}, {sortName, "Name"}}
	showings  = []choice{{showAll, "All"}, {showRunning, "Running"}, {showWeek, "7 days"}, {showMonth, "30 days"}}
)

// known is value when choices offers it, else fallback.
func known(choices []choice, value, fallback string) string {
	if slices.ContainsFunc(choices, func(c choice) bool { return c.value == value }) {
		return value
	}
	return fallback
}

// labelOf is the word the panel writes for value.
func labelOf(choices []choice, value string) string {
	for _, c := range choices {
		if c.value == value {
			return c.label
		}
	}
	return value
}
