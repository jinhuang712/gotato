package window

import (
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// senderLine builds the quiet line over a message that the person did not write,
// which says who did.
func (a *App) senderLine(it *timeline.Item) {
	if it.From == nil {
		return
	}
	svg := iconHelpers
	if it.From.Kind == contract.SenderSchedule {
		svg = iconClock
	}
	ui.DynamicOn(func() string { return a.senderWords(*it.From) }, func(words string) { noteOver("sender", mono(svg), words) })
}

// senderWords says who sent a message. A binding that calls it follows the title
// of the conversation it came from.
func (a *App) senderWords(from contract.Sender) string {
	switch from.Kind {
	case contract.SenderHelper:
		if from.Status == contract.SpawnStatus(core.RunStatusCompleted) {
			return "Report of a sub-agent"
		}
		return "Report of a sub-agent that did not finish"
	case contract.SenderSchedule:
		return "Started by a schedule"
	}
	where := "another conversation"
	if session, listed := a.convs.session(from.ID); listed {
		where = "“" + titleOf(session) + "”"
	}
	if from.Kind == contract.SenderCaller {
		return "Task from " + where
	}
	return "From " + where
}
