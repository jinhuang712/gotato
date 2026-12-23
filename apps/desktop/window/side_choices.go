package window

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
	groupings = []choice{{value: groupFolder, label: "Folder"}, {value: groupDate, label: "Date"}, {value: groupNone, label: "None"}}
	sortings  = []choice{{value: sortRecent, label: "Recent"}, {value: sortCreated, label: "Created"}, {value: sortName, label: "Name"}}
	showings  = []choice{{value: showAll, label: "All"}, {value: showRunning, label: "Running"}, {value: showWeek, label: "7 days"}, {value: showMonth, label: "30 days"}}
)
