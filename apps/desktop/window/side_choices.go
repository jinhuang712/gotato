package window

// The values of the sidebar's view, in the order its menus offer them.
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
	groupings = []choice{{value: groupFolder, label: "Folder"}, {value: groupDate, label: "Date"}, {value: groupNone, label: "No grouping"}}
	sortings  = []choice{{value: sortRecent, label: "Last updated"}, {value: sortCreated, label: "Date created"}, {value: sortName, label: "Name"}}
	showings  = []choice{{value: showAll, label: "All conversations"}, {value: showRunning, label: "Running"}, {value: showWeek, label: "Last 7 days"}, {value: showMonth, label: "Last 30 days"}}
)
