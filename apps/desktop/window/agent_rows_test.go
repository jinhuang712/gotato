package window

import (
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// delegatedItems is itemsOf with sub-agents: spawnA starts the sub-agent A, and
// reportA is its report, which starts a Run, or midA, which one in flight takes in.
func delegatedItems(words string) []*timeline.Item {
	fields := strings.Fields(words)
	plain := make([]string, len(fields))
	for i, word := range fields {
		switch kind := strings.TrimRight(word, "ABC"); kind {
		case "spawn":
			plain[i] = "tool"
		case "report":
			plain[i] = "user"
		case "mid":
			plain[i] = "steer"
		default:
			plain[i] = kind
		}
	}
	items := itemsOf(strings.Join(plain, " "))
	for i, word := range fields {
		id := word[len(word)-1:]
		items[i].ID = word
		switch {
		case strings.HasPrefix(word, "spawn"):
			items[i].Tool = &timeline.ToolCall{ToolID: contract.ToolSpawn, State: timeline.ToolOK, Metadata: map[string]string{contract.MetaSessionID: id}}
		case strings.HasPrefix(word, "report"), strings.HasPrefix(word, "mid"):
			items[i].From = &contract.Sender{Kind: contract.SenderHelper, ID: id}
		}
	}
	return items
}

// working gives the sub-agents of delegatedItems, those named in runs at work and
// those in owes with a report to come.
func working(runs, owes string) delegations {
	return func(t *timeline.ToolCall) (delegation, bool) {
		id := t.Metadata[contract.MetaSessionID]
		return delegation{id: id, runs: strings.Contains(runs, id), owes: strings.Contains(owes, id)}, t.ToolID == contract.ToolSpawn
	}
}

// The work of a question goes on for as long as a sub-agent of it does. It is one
// run of work over all the Runs that reports start, and folds once.
func TestTheWorkGoesOnWithItsSubAgents(t *testing.T) {
	for _, c := range []struct {
		name, items, runs, owes, want string
		running                       bool
	}{
		{"called and waited for", "user tool spawnA spawnB", "AB", "", "user [tool spawnA spawnB live]", true},
		{"with a word before them", "user way tool spawnA", "A", "", "user [way tool spawnA live]", true},
		{"which ended", "user way tool spawnA", "", "", "user [way tool spawnA live]", true},
		{"and the Run works on", "user way spawnA tool", "", "", "user [way spawnA tool live]", true},
		{"until it speaks", "user way spawnA tool text", "", "", "user [way spawnA tool] | text", true},
		{"and answered", "user tool spawnA spawnB answer", "", "", "user [tool spawnA spawnB] | answer", false},
		{"in the background, and the Run says so", "user spawnA answer", "A", "A", "user [spawnA live] | answer", false},
		{"while that is written", "user spawnA text", "A", "A", "user [spawnA live] | text", true},
		{"the Run ends with no word", "user spawnA", "A", "A", "user [spawnA live]", false},
		{"the Run is stopped", "user spawnA stop", "A", "A", "user [spawnA live] stop", false},
		{"it ended and its report is on its way", "user spawnA answer", "", "A", "user [spawnA live] | answer", false},
		{"its report starts a Run", "user spawnA answer reportA", "", "", "user [spawnA answer live]", true},
		{"which works", "user spawnA answer reportA tool", "", "A", "user [spawnA answer tool live]", true},
		{"and speaks", "user spawnA answer reportA tool text", "", "", "user [spawnA answer tool] | text", true},
		{"and works on", "user spawnA answer reportA tool way tool", "", "", "user [spawnA answer tool] | way [tool live]", true},
		{"and answers", "user spawnA way reportA tool answer", "", "", "user [spawnA way tool] | answer", false},
		{"one of two reports", "user spawnA spawnB way reportA answer", "B", "B", "user [spawnA spawnB way live] | answer", false},
		{"and the other", "user spawnA spawnB way reportA way reportB answer", "", "", "user [spawnA spawnB way way] | answer", false},
		{"a report the Run took in", "user spawnA tool midA tool", "", "", "user [spawnA tool tool live]", true},
		{"called again", "user spawnA tool", "A", "", "user [spawnA tool live]", true},
		{"a question while it works", "user spawnA answer user", "A", "A", "user [spawnA live] | answer user [live]", true},
		{"that is answered first", "user spawnA answer user tool answer", "A", "A", "user [spawnA live] | answer user [tool] | answer", false},
		{"the report comes after that", "user spawnA answer user tool answer reportA tool answer", "", "", "user [spawnA] | answer user [tool] | answer reportA [tool] | answer", false},
		{"or in the middle of it", "user spawnA answer user tool midA tool", "", "", "user [spawnA] | answer user [tool midA tool live]", true},
		{"one of an earlier question works again", "user spawnA answer user tool", "A", "", "user [spawnA] | answer user [tool live]", true},
		{"a report nobody asked for here", "user answer reportC tool answer", "", "", "user answer reportC [tool] | answer", false},
	} {
		if got := rowsAs(streamRows(delegatedItems(c.items), timeline.Run{Running: c.running}, working(c.runs, c.owes))); got != c.want {
			t.Errorf("%s: %s\n gives %s\n  want %s", c.name, c.items, got, c.want)
		}
	}
}

// Work with sub-agents counts from the question, over every Run.
func TestWorkWithSubAgentsCountsFromTheQuestion(t *testing.T) {
	rows := streamRows(delegatedItems("user tool spawnA spawnB way reportA tool reportB answer"), timeline.Run{}, working("", ""))
	if got, want := workedLabel(rows[1]), "Worked for 8m 00s"; got != want {
		t.Errorf("the line says %q, want %q", got, want)
	}
	if live := streamRows(delegatedItems("user spawnA way"), timeline.Run{}, working("A", "A")); !live[1].began().Equal(time.Unix(0, 0)) {
		t.Errorf("the work began at %v, want when the question came", live[1].began())
	}
}
