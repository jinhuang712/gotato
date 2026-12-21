package window

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestContextMessagesAreLoadedOnlyOnDisclosure(t *testing.T) {
	r, _ := openMessageInspection(t)
	body := strings.Repeat("字", messagePreviewRunes) + "\nDetails below the preview."
	r.inspectionReply(models.ModelRequest{
		SystemInstructions: "Instructions for an offscreen test.",
		Messages: []models.Message{
			models.UserMessage(body),
			models.AssistantMessage("Here is the result."),
			{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "read-1", Status: models.ToolResultStatusOK}},
		},
	}, nil)
	r.tt.Advance(time.Minute)
	if n := r.inspections(); n != 0 || r.shows("System instructions") {
		t.Fatalf("collapsed disclosure made %d requests and shows %q", n, r.tt.Texts())
	}
	r.clickMessageControl("Next request preview")
	if !r.shows("Loading") {
		t.Fatalf("the pending disclosure shows %q", r.tt.Texts())
	}
	r.until("the messages to load", func() bool { return r.shows("System instructions") })
	for _, label := range []string{"System", "User #1", "Assistant #2", "Tool #3", "~127 tok"} {
		if !r.shows(label) {
			t.Errorf("%q is missing from %q", label, r.tt.Texts())
		}
	}
	if r.shows("Details below the preview.") {
		t.Fatal("a collapsed row displayed the full body")
	}
	r.clickMessageControl("User #1")
	if !r.shows("Details below the preview.") {
		t.Fatalf("the expanded row did not show the full body: %q", r.tt.Texts())
	}
	r.clickMessageControl("Copy User #1")
	if got := r.tt.Clipboard(); got != body {
		t.Errorf("clipboard = %q, want the full body", got)
	}
}

func TestContextPreviewToolDefinitions(t *testing.T) {
	r, _ := openMessageInspection(t)
	r.inspectionReport(record.Report{
		CompactionPending: true,
		Parts: []core.ContextPart{
			{Kind: core.ContextPartKindTools, Name: "read", Tokens: 104},
			{Kind: core.ContextPartKindTools, Name: "notes", Tokens: 72},
			{Kind: core.ContextPartKindToolResult, Name: "read", Tokens: 500},
		},
		Request: models.ModelRequest{
			SystemInstructions: "Keep changes local.",
			Tools: []models.ToolSpec{
				{ID: "read", Description: "Read a file.", InputSchema: []byte(`{"type":"object"}`)},
				{ID: "notes.find", Description: "Search notes."},
			},
			UnloadedTools: []models.ToolSpec{{ID: "notes.archive"}},
			Messages:      []models.Message{models.UserMessage("Summarize my notes.")},
		},
	}, nil)
	r.clickMessageControl(messagesTitle)
	r.until("the request preview", func() bool { return r.shows("User #1") })
	if !r.shows("read, notes.find") || !r.shows("~176 tok") || !r.shows("before compaction") || r.shows("Read a file.") {
		t.Fatalf("collapsed preview: %q", r.tt.Texts())
	}
	r.clickMessageControl("Tools 2 definitions")
	if !r.shows("Read a file.") || !r.shows(`{"type":"object"}`) || !r.shows("Search notes.") || r.shows("notes.archive") {
		t.Fatalf("expanded preview: %q", r.tt.Texts())
	}
	r.clickMessageControl("Copy Tools 2 definitions")
	if got := r.tt.Clipboard(); !strings.Contains(got, `{"type":"object"}`) || !strings.Contains(got, "notes.find") || strings.Contains(got, "notes.archive") {
		t.Fatalf("copied tool definitions: %q", got)
	}
}

func TestContextPreviewWaitsForTheRunToFinish(t *testing.T) {
	for _, mode := range []string{"live", "replay"} {
		t.Run(mode, func(t *testing.T) {
			r, cv := openMessageInspection(t)
			r.inspectionReply(models.ModelRequest{SystemInstructions: "Earlier instructions"}, nil)
			r.clickMessageControl(messagesTitle)
			r.until("the first preview", func() bool { return r.shows("Earlier instructions") })
			header := func() core.Header {
				return core.Header{SessionID: "s1", RunID: "run-1", Number: cv.live.Peek().Head() + 1}
			}
			start := core.RunStarted{Header: header()}
			if mode == "replay" {
				cv.drain(&feed{anew: true, inbox: []core.Event{start}})
			} else {
				r.feed(start)
			}
			r.feed(core.TurnStarted{Header: header()})
			if r.shows("Earlier instructions") || !r.shows("when the task finishes") {
				t.Fatalf("active preview: %q", r.tt.Texts())
			}
			r.inspectionReply(models.ModelRequest{SystemInstructions: "Updated instructions"}, nil)
			r.feed(core.RunEnded{Header: header(), Status: core.RunStatusCompleted})
			r.until("the updated preview", func() bool { return r.shows("Updated instructions") })
			if n := r.inspections(); n != 2 {
				t.Fatalf("got %d inspections, want one before and one after the Run", n)
			}
		})
	}
}

func TestContextPreviewReleasesConversation(t *testing.T) {
	r, cv := openMessageInspection(t)
	r.inspectionReply(models.ModelRequest{SystemInstructions: "Inspect this conversation"}, nil)
	r.clickMessageControl(messagesTitle)
	r.until("the cached preview", func() bool { return cv.contextMessages != nil })
	r.app.NewConversation()
	settle(r.tt)
	if cv.feed != nil || cv.contextMessages != nil {
		t.Fatal("leaving the idle conversation retained its feed or request preview")
	}
}

func TestContextMessagesCacheByHeadAndRetry(t *testing.T) {
	r, cv := openMessageInspection(t)
	r.inspectionReply(models.ModelRequest{}, errors.New("Please try again"))
	r.clickMessageControl(messagesTitle)
	r.until("the loading error", func() bool { return r.shows("Please try again") })
	r.inspectionReply(models.ModelRequest{SystemInstructions: "First inspection"}, nil)
	r.clickMessageControl("Retry")
	r.until("the retried inspection", func() bool { return r.shows("First inspection") })
	r.clickMessageControl(messagesTitle)
	r.clickMessageControl(messagesTitle)
	if n := r.inspections(); n != 2 || !r.shows("First inspection") || r.shows("Loading") {
		t.Fatalf("reopening at the same head made %d calls and shows %q", n, r.tt.Texts())
	}
	head := func() core.Header { return core.Header{SessionID: "s1", Number: cv.live.Peek().Head() + 1} }
	r.inspectionReply(models.ModelRequest{SystemInstructions: "After compaction"}, nil)
	r.feed(core.CompactionEnded{Header: head()})
	r.until("messages after compaction", func() bool { return r.shows("After compaction") })
	r.clickMessageControl(messagesTitle)
	r.feed(core.CompactionEnded{Header: head()})
	if n := r.inspections(); n != 3 || r.shows("After compaction") {
		t.Errorf("a collapsed disclosure after compaction made %d calls and shows %q", n, r.tt.Texts())
	}
}

func openMessageInspection(t *testing.T) (*rig, *conversation) {
	t.Helper()
	r := newRig(t)
	r.app.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	cv := r.app.convs["s1"]
	r.until("the conversation to load", cv.read.Peek)
	r.app.ToggleContext()
	settle(r.tt)
	return r, cv
}

func (r *rig) inspectionReply(request models.ModelRequest, err error) {
	r.inspectionReport(record.Report{Request: request}, err)
}

func (r *rig) inspectionReport(report record.Report, err error) {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	r.daemon.contextReport = report
	r.daemon.contextErr = err
}

func (r *rig) inspections() int {
	return r.daemon.count(func() int { return len(r.daemon.inspected) })
}

func (r *rig) clickMessageControl(label string) {
	r.t.Helper()
	if err := r.tt.Click(label); err != nil {
		r.t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	settle(r.tt)
}

func TestContextMessageBodiesDescribeStructuredParts(t *testing.T) {
	rows := contextMessageRows(record.Report{Request: models.ModelRequest{SystemInstructions: "  ", Messages: []models.Message{
		models.UserMessage("<segment n=\"2\">Earlier work</segment>"),
		{Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindReasoning, Text: "Think"}},
			ToolCalls: []models.ToolCall{{ID: "read-1", ToolID: "read", Arguments: []byte(`{"path":"work.go"}`)}}},
		{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "read-1", Status: models.ToolResultStatusOK, Content: []models.ContentPart{
			{Kind: models.ContentKindJSON, Text: `{"lines":4}`},
			{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte("binary")},
			{Kind: "file", Metadata: map[string]string{"name": "report.pdf"}},
		}}},
		{Role: models.RoleToolResult,
			Parts:      []models.ContentPart{{Kind: models.ContentKindText, Text: "file unavailable"}},
			ToolResult: &models.ToolResult{CallID: "read-2", Status: models.ToolResultStatusFailed, SafeError: "file unavailable"}},
	}}})
	wantBodies := []string{
		"<segment n=\"2\">Earlier work</segment>",
		"Reasoning\nThink\nCall read({\"path\":\"work.go\"})",
		"Result read-1 · ok\n{\"lines\":4}\n[Image: image/png]\n[File: report.pdf]",
		"Result read-2 · failed\nfile unavailable",
	}
	if len(rows) != len(wantBodies) || rows[0].role != "Summary" || rows[0].index != "#1" {
		t.Fatalf("the request's messages are %+v", rows)
	}
	for i, want := range wantBodies {
		if rows[i].body != want {
			t.Errorf("message %d body = %q, want %q", i+1, rows[i].body, want)
		}
	}
	preview := messagePreview(strings.Repeat("早", messagePreviewRunes+1))
	if !utf8.ValidString(preview) || utf8.RuneCountInString(preview) != messagePreviewRunes+1 || !strings.HasSuffix(preview, "…") {
		t.Errorf("preview = %q, want %d runes and an ellipsis", preview, messagePreviewRunes)
	}
}

func TestContextUsageCountsCanceledAndFailedCompactions(t *testing.T) {
	a, cv := compactionUsageApp()
	r := rigOf(t, a)
	a.openInspection(inspectionTarget{card: usageTarget})
	settle(r.tt)
	requests := cv.live.Peek().Requests()
	want := totalWithCompactions()
	rows := a.usageRows(requests)
	assertUsageColumns(t, r, rows)
	if n := len(rows); n != 6 {
		t.Fatalf("got %d usage rows, want 6: %+v", n, rows)
	}
	assertCompactionUsage(t, a, rows[3], "Compaction (canceled)", requests[1].Usage)
	assertCompactionUsage(t, a, rows[2], "Compaction (failed)", requests[2].Usage)
	wantedCost := money(timeline.Cost(want, sonnetRates))
	total := []string{"Total", thousands(int(want.InputTokens)), "0", "0", thousands(int(want.OutputTokens)), "", "66 t/s", wantedCost}
	if !slices.Equal(rows[5].cells, total) || !r.shows(wantedCost) {
		t.Errorf("total usage = %+v, want %v", rows[5].cells, total)
	}
	var report contextReport
	if err := json.Unmarshal([]byte(a.contextJSON(cv)), &report); err != nil {
		t.Fatal(err)
	}
	if report.AverageSpeedTPS == nil || *report.AverageSpeedTPS != 1456.0/22 || report.Totals != want {
		t.Errorf("context JSON did not include the weighted speed and total usage: %+v", report)
	}
}

func assertUsageColumns(t *testing.T, r *cardRig, rows []usageRow) {
	t.Helper()
	want := []string{"Request", "Input", "Cache read", "Cache write", "Output", "First token", "Speed", "Cost"}
	if !slices.Equal(rows[0].cells, want) || regularUsage.width(len(want)) > columnWidth-2*contextPad {
		t.Fatalf("usage heading or total width: %v, %vpt", rows[0].cells, regularUsage.width(len(want)))
	}
	for i, heading := range want[1:] {
		if wide := textWidth(heading, sizeUI); wide > regularUsage.widths[i] {
			t.Errorf("%q is %vpt wide in a %vpt column", heading, wide, regularUsage.widths[i])
		}
	}
	first, last := r.mustFind("Request"), r.mustFind("Cost")
	if last.X+last.W-first.X > contextMaxWidth-2*contextPad || first.Y != last.Y {
		t.Errorf("usage headings stand at %v and %v", first, last)
	}
	for _, label := range []string{"Speed", "Compaction (canceled)", "Compaction (failed)", "64 t/s", "68 t/s", "66 t/s"} {
		if !r.shows(label) {
			t.Errorf("%q is missing from %q", label, r.tt.Texts())
		}
	}
}

func assertCompactionUsage(t *testing.T, a *App, row usageRow, label string, used models.Usage) {
	t.Helper()
	want := append(rowCells(label, used, "", ""), money(timeline.Cost(used, sonnetRates)))
	if !slices.Equal(row.cells, want) || row.color != a.look.warn || textWidth(label, sizeUI) > usageRequestWidth {
		t.Errorf("compaction row = %+v, want %v in the warning color", row, want)
	}
}

func totalWithCompactions() models.Usage {
	return models.Usage{InputTokens: 40_800, OutputTokens: 1_926}
}

func compactionUsageApp() (*App, *conversation) {
	a := sampleApp()
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		return append(models, contract.ModelInfo{ID: pricedModel, Rates: &sonnetRates})
	})
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	inspectionTurn(state, 1, 12_400, 640, 10*time.Second)
	state.Apply(core.CompactionFailed{Cause: models.CodeCanceled, RecapUsage: &models.Usage{InputTokens: 9_800, OutputTokens: 310}})
	state.Apply(core.CompactionFailed{Cause: models.CodeStoreFailure, RecapUsage: &models.Usage{InputTokens: 4_400, OutputTokens: 160}})
	inspectionTurn(state, 2, 14_200, 816, 12*time.Second)
	a.convs["s1"] = cv
	a.selected.Set("s1")
	return a, cv
}

func inspectionTurn(state *timeline.State, turn models.TurnNumber, input, output uint64, decode time.Duration) {
	header := core.Header{SessionID: "s1", RunID: "run", Turn: turn, Time: time.Unix(100, 0)}
	state.Apply(core.TurnStarted{Header: header})
	state.Apply(core.ReplyStarted{Header: header})
	header.Time = header.Time.Add(time.Second)
	state.Apply(core.TextDelta{Header: header, Text: "a"})
	header.Time = header.Time.Add(decode)
	state.Apply(core.ReplyEnded{Header: header, Model: pricedModel})
	state.Apply(core.TurnEnded{Header: header, Usage: models.Usage{InputTokens: input, OutputTokens: output}})
}
