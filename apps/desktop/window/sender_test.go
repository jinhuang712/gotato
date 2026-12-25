package window

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

func TestWhoSentAMessageInWords(t *testing.T) {
	a := sampleApp()
	a.convs.sessions.hear([]contract.SessionInfo{{ID: "s2", Title: "Fix login"}, {ID: "s3"}})
	for want, from := range map[string]contract.Sender{
		"From “Fix login”":                          {Kind: contract.SenderAgent, ID: "s2"},
		"From “New conversation”":                   {Kind: contract.SenderAgent, ID: "s3"},
		"From another conversation":                 {Kind: contract.SenderAgent, ID: "gone"},
		"Task from “Fix login”":                     {Kind: contract.SenderCaller, ID: "s2"},
		"Report of a sub-agent":                     {Kind: contract.SenderHelper, ID: "h", Status: "completed"},
		"Report of a sub-agent that did not finish": {Kind: contract.SenderHelper, ID: "h", Status: "failed"},
		"Started by a schedule":                     {Kind: contract.SenderSchedule, ID: "sched-1", Expr: "30m"},
	} {
		if got := a.senderWords(from); got != want {
			t.Errorf("%+v = %q, want %q", from, got, want)
		}
	}
}

// A message that no person wrote says who did over the words of its sender, and
// a line that a person pasted from one stays theirs.
func TestAMessageOfAnAgentSaysSo(t *testing.T) {
	const pasted = "[spawn_callback session=x status=completed]"
	r := newRig(t)
	r.running()
	for i, said := range []wording.Said{
		{Words: pasted + "\nwhat is this line?"},
		{Words: "3 tests fail", From: &contract.Sender{Kind: contract.SenderHelper, ID: "helper-7", Status: "completed"}},
	} {
		head := core.NewHeader("s1", "run-1", 0)
		head.Number = uint64(i + 2)
		m := messageOf(said)
		m.ID = models.MessageID([]string{"m1", "m2"}[i])
		r.feed(core.MessageCommitted{Header: head, Message: m, Source: core.MessageSourceSteer})
	}
	settle(r.tt)
	shown := strings.Join(r.tt.Texts(), "\n")
	if strings.Count(shown, "Report of a sub-agent") != 1 || !strings.Contains(shown, "Report of a sub-agent\n3 tests fail") {
		t.Errorf("the window shows %q, want the report under a line that says so", shown)
	}
	if !strings.Contains(shown, pasted) || strings.Contains(shown, "helper-7") {
		t.Errorf("the window shows %q, want what the person pasted and no line of the harness", shown)
	}
}

func TestSnapshotSender(t *testing.T) {
	head := func(number uint64) core.Header {
		h := core.NewHeader("s1", "run-1", 0)
		h.Number, h.Time = number, fixedNow
		return h
	}
	events := []core.Event{core.RunStarted{Header: head(1)}}
	for i, said := range []wording.Said{
		{Words: "Check the login page, and have a sub-agent run the tests."},
		{Words: "TestLogin fails on line 42, and the other 128 tests pass.", From: &contract.Sender{Kind: contract.SenderHelper, ID: "h1", Status: "completed"}},
		{Words: "Is port 8080 free?", From: &contract.Sender{Kind: contract.SenderAgent, ID: "s2", Expect: contract.SendExpectMustRespond}},
		{Words: "Count the open issues.", From: &contract.Sender{Kind: contract.SenderSchedule, ID: "sched-1", Expr: "0 9 * * 1-5"}},
	} {
		message := messageOf(said)
		message.ID = models.MessageID(rune('a' + i))
		events = append(events, core.MessageCommitted{Header: head(uint64(i + 2)), Message: message, Source: core.MessageSourceSteer})
	}
	events = append(events, core.RunEnded{Header: head(uint64(len(events) + 1)), Status: core.RunStatusCompleted})
	a, _ := conversationOf(events, nil)
	snap(t, "sender", snapWidth, snapHeight, a.View)
}
