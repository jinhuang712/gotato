package timeline_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

func TestTimelineSpawnActivityAndSummaries(t *testing.T) {
	q := newSeq()
	spawnCall := call(t, "c-spawn", contract.ToolSpawn, contract.SpawnArgs{Prompt: "find auth handler\nsecond line"})
	sendCall := call(t, "c-send", contract.ToolSend, contract.SendArgs{To: "sess-2", Message: "please check logs"})

	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("m1", "", "", spawnCall, sendCall)},
		core.ToolStarted{Header: q.stored(), CallID: "c-spawn", ToolID: contract.ToolSpawn},
	})
	if got := s.Run().Activity; got != timeline.ActivityWaitingSubagents {
		t.Fatalf("activity while spawn running = %q, want %q", got, timeline.ActivityWaitingSubagents)
	}

	s.Apply(core.ToolEnded{Header: q.stored(), CallID: "c-spawn", ToolID: contract.ToolSpawn, Status: models.ToolResultStatusOK, Executed: true})
	if got := s.Run().Activity; got != timeline.ActivityWaitingModel {
		t.Fatalf("activity after spawn ended = %q, want %q", got, timeline.ActivityWaitingModel)
	}

	var spawnSummary, sendSummary string
	for _, it := range s.Items() {
		if it.Kind != timeline.ItemTool || it.Tool == nil {
			continue
		}
		if it.Tool.CallID == "c-spawn" {
			spawnSummary = it.Tool.Summary
		}
		if it.Tool.CallID == "c-send" {
			sendSummary = it.Tool.Summary
		}
	}
	if spawnSummary != "find auth handler" {
		t.Errorf("spawn summary = %q, want %q", spawnSummary, "find auth handler")
	}
	if sendSummary != "sess-2: please check logs" {
		t.Errorf("send summary = %q, want %q", sendSummary, "sess-2: please check logs")
	}
}

func TestTimelinePeekSummaryNamesTheSession(t *testing.T) {
	q := newSeq()
	peek := call(t, "c-peek", contract.ToolPeek, contract.PeekArgs{SessionID: "sess-2", Follow: true})
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("m1", "", "", peek)},
	})
	items := s.Items()
	if len(items) != 1 || items[0].Tool == nil || items[0].Tool.Summary != "sess-2" {
		t.Errorf("items = %+v, want one peek at sess-2", items)
	}
}

func TestTimelineControlSummaryNamesTheActionAndTheSession(t *testing.T) {
	q := newSeq()
	control := call(t, "c-control", contract.ToolControl, contract.ControlArgs{SessionID: "sess-2", Action: contract.ControlPause})
	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.ReplyEnded{Header: q.stored(), Message: replyMsg("m1", "", "", control)},
	})
	items := s.Items()
	if len(items) != 1 || items[0].Tool == nil || items[0].Tool.Summary != "pause sess-2" {
		t.Errorf("items = %+v, want one pause of sess-2", items)
	}
}

func TestTimelineParsesAgentEnvelopes(t *testing.T) {
	q := newSeq()
	msgText := contract.FormatAgentMessage("peer-1", contract.SendExpectMustRespond, "ping")
	cbText := contract.FormatSpawnCallback("child-1", "completed", "all green")
	schedText := contract.FormatScheduledPrompt("sched-1234", "0 9 * * *", "daily digest")

	s := fold([]core.Event{
		core.RunStarted{Header: q.stored()},
		core.MessageCommitted{Header: q.stored(), Source: core.MessageSourcePrompt, Message: userMsg("u0", "plain human prompt")},
		core.MessageCommitted{Header: q.stored(), Source: core.MessageSourceSteer, Message: userMsg("u1", msgText)},
		core.MessageCommitted{Header: q.stored(), Source: core.MessageSourceSteer, Message: userMsg("u2", cbText)},
		core.MessageCommitted{Header: q.stored(), Source: core.MessageSourcePrompt, Message: userMsg("u3", schedText)},
	})
	items := s.Items()
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4", len(items))
	}
	if items[0].Agent != nil {
		t.Errorf("plain user message had Agent = %+v, want nil", items[0].Agent)
	}
	if items[1].Agent == nil || items[1].Agent.Kind != contract.AgentEnvelopeMessage ||
		items[1].Agent.From != "peer-1" || items[1].Agent.Expect != contract.SendExpectMustRespond || items[1].Agent.Body != "ping" {
		t.Errorf("agent message = %+v", items[1].Agent)
	}
	if items[2].Agent == nil || items[2].Agent.Kind != contract.AgentEnvelopeCallback ||
		items[2].Agent.From != "child-1" || items[2].Agent.Status != "completed" || items[2].Agent.Body != "all green" {
		t.Errorf("spawn callback = %+v", items[2].Agent)
	}
	if items[3].Agent == nil || items[3].Agent.Kind != contract.AgentEnvelopeSchedule ||
		items[3].Agent.From != "sched-1234" || items[3].Agent.Status != "0 9 * * *" || items[3].Agent.Body != "daily digest" {
		t.Errorf("scheduled run = %+v", items[3].Agent)
	}
}
