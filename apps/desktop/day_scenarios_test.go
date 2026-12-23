package desktop_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The tasks of a working day, each from the words a person types to what is on
// the disk and in the window. The test plays the model; everything else is the
// real one.

// calls replies with tool calls.
func (c modelCall) calls(calls ...models.ToolCall) { c.reply <- testkit.ToolCalls(calls...) }

// result is what the last tool call before this request gave the model.
func (c modelCall) result(t *testing.T) string {
	t.Helper()
	results := testkit.ToolResults(c.ModelRequest)
	if len(results) == 0 {
		t.Fatal("the model is sent no tool result")
	}
	return results[len(results)-1]
}

// ends gives the Run its last reply, of the paragraphs, and waits until the
// conversation shows each of them whole and the Run is over. The sidebar shows
// the reply too, which does not count.
func (d *day) ends(call modelCall, paragraphs ...string) {
	d.t.Helper()
	call.reply <- testkit.Text(strings.Join(paragraphs, "\n\n"))
	d.wait(func() string {
		for _, want := range paragraphs {
			if !slices.ContainsFunc(d.tt.AccessAll(), func(i ui.AccessInfo) bool { return i.Name == want && i.Bounds.X > sideWidth }) {
				return "showed in the conversation " + want
			}
		}
		return ""
	})
	d.over()
}

// unfolds opens the newest work of the conversation, which folded to one line
// as its Run ended, and waits until its lines show wants.
func (d *day) unfolds(wants ...string) {
	d.t.Helper()
	for _, info := range slices.Backward(d.tt.AccessAll()) {
		if strings.HasPrefix(info.Name, "Worked") {
			d.tt.ClickAt(info.Bounds.Center())
			d.tt.Frame()
			d.until(wants...)
			return
		}
	}
	d.t.Fatalf("the window shows no work that is over: %q", d.tt.Texts())
}

// ran checks which tools the conversation ran, however often each. Calls of one
// reply may start in any order, so the order does not count.
func (d *day) ran(want ...string) {
	d.t.Helper()
	var got []string
	for _, e := range d.stored(d.t.Context()) {
		if started, ok := e.(core.ToolStarted); ok {
			got = append(got, started.ToolID)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		d.t.Errorf("the conversation ran %q, want %q", got, want)
	}
}

// files are the files of the workspace by their path in it, without those Git
// keeps for itself.
func (d *day) files() map[string]string {
	d.t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(d.workspace, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(d.workspace, path)
		files[rel] = string(text)
		return err
	})
	if err != nil {
		d.t.Fatal(err)
	}
	return files
}

// changed checks that the workspace is as it was before, but for the files of
// want, which hold what want says.
func (d *day) changed(before, want map[string]string) {
	d.t.Helper()
	after := maps.Clone(before)
	maps.Copy(after, want)
	if got := d.files(); !maps.Equal(got, after) {
		d.t.Errorf("the workspace holds %q, want %q", got, after)
	}
}

// A person asks for a plan and nothing else. The files stay as they are until
// they approve it, and then the plan is carried out.
func TestDayScenarioPlanThenApprove(t *testing.T) {
	d, _ := newDay(t)
	d.write("retry.sh", "tries=1\n")
	d.write("usage.txt", "It tries once.\n")
	before := d.files()
	steps := func(state contract.StepState) models.ToolCall {
		return toolCall(t, "steps-"+string(state), contract.ToolUpdateSession, contract.SessionUpdate{Steps: []contract.Step{
			{Label: "Raise the tries", State: state}, {Label: "Say so in the usage", State: state},
		}})
	}

	d.say("Plan how to try three times. Change nothing yet.", 0, ui.KeyEnter)
	d.asked().calls(
		toolCall(t, "r1", contract.ToolRead, contract.ReadArgs{Path: "retry.sh"}),
		toolCall(t, "r2", contract.ToolRead, contract.ReadArgs{Path: "usage.txt"}))
	read := d.asked()
	read.wantHolds(t, "Change nothing yet.", "tries=1", "It tries once.")
	read.calls(steps(contract.StepPending))
	d.ends(d.asked(), "The plan:", "1. Set tries to 3.", "2. Correct the usage.", "Shall I go ahead?")
	d.until("0 / 2")
	d.ran(contract.ToolRead, contract.ToolRead, contract.ToolUpdateSession)
	d.changed(before, nil)

	d.say("Yes, go ahead.", 0, ui.KeyEnter)
	approved := d.asked()
	approved.wantHolds(t, "Set tries to 3.", "Yes, go ahead.")
	approved.calls(
		toolCall(t, "e1", contract.ToolEdit, contract.EditArgs{Path: "retry.sh", OldText: "tries=1", NewText: "tries=3"}),
		toolCall(t, "w1", contract.ToolWrite, contract.WriteArgs{Path: "usage.txt", Content: "It tries three times.\n"}))
	d.asked().calls(steps(contract.StepDone))
	d.ends(d.asked(), "Both steps are done.")
	d.until("2 / 2")
	d.changed(before, map[string]string{"retry.sh": "tries=3\n", "usage.txt": "It tries three times.\n"})
	d.unfolds("retry.sh", "usage.txt", "+1 −1")
}

// A test fails. The Agent runs it, mends the code and not the test, and runs
// the same test again, which passes.
func TestDayScenarioFixAFailingTest(t *testing.T) {
	d, _ := newDay(t)
	d.write("total.sh", "echo $(($1 - $2))\n")
	d.write("total_test.sh", "got=$(sh total.sh 5 2)\n[ \"$got\" = 7 ] || { echo \"FAIL: got $got, want 7\"; exit 1; }\necho PASS\n")
	before := d.files()
	const test = "sh total_test.sh"

	d.say("The test of the total fails. Find out why and fix it.", 0, ui.KeyEnter)
	d.asked().runs(t, "red", test)
	red := d.asked()
	if got := red.result(t); got != "FAIL: got 3, want 7\n[exit code 1]" {
		t.Fatalf("the failing test gave the model %q", got)
	}
	d.changed(before, nil)
	red.calls(toolCall(t, "read", contract.ToolRead, contract.ReadArgs{Path: "total.sh"}))
	source := d.asked()
	if got := source.result(t); got != before["total.sh"] {
		t.Fatalf("the model read %q", got)
	}
	source.calls(toolCall(t, "fix", contract.ToolEdit, contract.EditArgs{Path: "total.sh", OldText: "$1 - $2", NewText: "$1 + $2"}))
	d.asked().runs(t, "green", test)
	green := d.asked()
	if got := green.result(t); got != "PASS\n" {
		t.Fatalf("the test gave the model %q after the fix", got)
	}
	d.ends(green, "It subtracted the shipping. The test passes now.")

	d.changed(before, map[string]string{"total.sh": "echo $(($1 + $2))\n"})
	d.ran(contract.ToolBash, contract.ToolRead, contract.ToolEdit, contract.ToolBash)
	d.unfolds(test, "exit 1", "total.sh", "+1 −1")
}

// ticketServer serves an MCP server over streamable HTTP with one tool, ticket,
// that knows the ticket id alone, until the test ends, and returns its URL.
func ticketServer(t *testing.T, id, ticket string) string {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "tracker", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{
		Name: "ticket", Description: "Return a ticket of the tracker by its id.",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: map[string]any{
			"type": "object", "required": []string{"id"},
			"properties": map[string]any{"id": map[string]any{"type": "string"}},
		},
	}, func(_ context.Context, request *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		var args struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if args.ID != id {
			return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "No ticket " + args.ID + "."}}}, nil
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: ticket}}}, nil
	})
	served := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(served.Close)
	return served.URL
}

// The Agent looks a ticket up with a tool of an MCP server and makes the change
// it asks for in the one file it is about.
func TestDayScenarioFixATicketReadOverMCP(t *testing.T) {
	const ticket = "T-42: totals are a cent short. Set mode=half-up in rounding.conf."
	// The server starts first, so that it closes last: its end waits for the
	// Daemon to let go of the connection.
	url := ticketServer(t, "T-42", ticket)
	d, _ := newDay(t)
	d.write("rounding.conf", "mode=down\n")
	d.write("labels.conf", "mode=down\n")
	before := d.files()
	servers := `{"mcpServers": {"tracker": {"url": "` + url + `"}}}`
	if err := os.WriteFile(filepath.Join(d.data, "config", contract.MCPFile), []byte(servers), 0o600); err != nil {
		t.Fatal(err)
	}

	d.say("Read ticket T-42 and apply its fix.", 0, ui.KeyEnter)
	d.asked().calls(toolCall(t, "find", models.PickToolName, map[string]any{"query": "ticket"}))
	found := d.asked()
	if got := found.result(t); !strings.Contains(got, `"name":"tracker.ticket"`) || !strings.Contains(got, `"required":["id"]`) {
		t.Fatalf("pick found %q, want the definition of tracker.ticket", got)
	}
	if found.holds(ticket) {
		t.Fatal("the model knows the ticket before it read it")
	}
	found.calls(toolCall(t, "look", models.CallToolName, map[string]any{"name": "tracker.ticket", "parameters": map[string]any{"id": "T-42"}}))
	told := d.asked()
	if got := told.result(t); !strings.Contains(got, ticket) {
		t.Fatalf("the ticket reached the model as %q", got)
	}
	told.calls(toolCall(t, "fix", contract.ToolEdit, contract.EditArgs{Path: "rounding.conf", OldText: "mode=down", NewText: "mode=half-up"}))
	d.ends(d.asked(), "T-42 is fixed: totals round half up.")

	d.changed(before, map[string]string{"rounding.conf": "mode=half-up\n"})
	d.ran(models.PickToolName, "tracker.ticket", contract.ToolEdit)
	d.unfolds("Tracker ticket", "rounding.conf", "+1 −1")
}

// cutOutput is the line that stands for the middle of a long output: which
// lines to read for it, and where all of the output is.
var cutOutput = regexp.MustCompile(`\[Output cut here: .* offset=(\d+) and limit=(\d+)\. All of it: (.+)\]`)

// A long command fails, and what went wrong stands in the middle of its output,
// which the model is not sent. The person follows the command as it runs; the
// Agent finds the cause in the saved output.
func TestDayScenarioFollowALongCommandToItsFailure(t *testing.T) {
	const cause = "unit 312: FATAL cache-7 has no space left"
	d, _ := newDay(t)
	d.write("build.sh", `echo "$`+contract.ScratchpadEnv+`" > scratchpad
i=0
while [ $i -lt 600 ]; do
    i=$((i + 1))
    echo "unit $i: compiled without a warning"
    [ $i -ne 312 ] || echo "`+cause+`"
done
until [ -e go ]; do sleep 0.02; done
echo "build: FAILED, see the FATAL line"
exit 7
`)
	d.say("Run the build and tell me why it fails.", 0, ui.KeyEnter)
	d.asked().runs(t, "build", "sh build.sh")
	d.until("sh build.sh", "Stop")
	d.click("sh build.sh")
	d.until("unit 600: compiled without a warning")
	d.write("go", "")

	ended := d.asked()
	result := ended.result(t)
	if !strings.HasSuffix(result, "build: FAILED, see the FATAL line\n[exit code 7]") || strings.Contains(result, cause) {
		t.Fatalf("the build gave the model %q, want its end without the cause", result)
	}
	cut := cutOutput.FindStringSubmatch(result)
	if cut == nil {
		t.Fatalf("the model is not told where the output is: %q", result)
	}
	saved := cut[3]
	whole, err := os.ReadFile(saved)
	if err != nil || len(whole) <= 16<<10 || !strings.Contains(string(whole), cause) {
		t.Fatalf("%s holds %d bytes (%v), want all of the output", saved, len(whole), err)
	}
	if pad := strings.TrimSpace(d.files()["scratchpad"]); filepath.Dir(saved) != pad {
		t.Errorf("the output was saved at %s, want it in the Scratchpad %s", saved, pad)
	}

	offset, _ := strconv.Atoi(cut[1])
	limit, _ := strconv.Atoi(cut[2])
	ended.calls(toolCall(t, "log", contract.ToolRead, contract.ReadArgs{Path: saved, Offset: offset, Limit: limit}))
	middle := d.asked()
	if got := middle.result(t); !strings.Contains(got, cause+"\n") {
		t.Fatalf("the model read %q, without the cause", got)
	}
	d.ends(middle, "The build stops at "+cause+".")
	d.ran(contract.ToolBash, contract.ToolRead)
	d.unfolds("sh build.sh", "exit 7", filepath.Base(saved))
}

// A person hands over a paragraph and gets it back shorter, with every fact in
// it. The reply needs no tool and one request.
func TestDayScenarioRewriteAParagraph(t *testing.T) {
	const paragraph = "We are writing to let you know that, owing to works on the line, the 08:15 train to Aarhus " +
		"will unfortunately not be running from 3 May until 9 May, and that a bus will leave from platform 4 instead."
	const rewrite = "Sorry! No 08:15 train to Aarhus from 3 May until 9 May: the line is being repaired. Take the bus from platform 4."
	d, _ := newDay(t)
	before := d.files()
	d.say("Make this short and friendly, and keep every fact: "+paragraph, 0, ui.KeyEnter)
	asked := d.asked()
	asked.wantHolds(t, paragraph)
	d.ends(asked, rewrite)
	atRest(t, d.client)
	for _, fact := range []string{"08:15", "Aarhus", "3 May", "9 May", "platform 4"} {
		if !strings.Contains(paragraph, fact) || !strings.Contains(rewrite, fact) {
			t.Errorf("the fact %q is not in both texts", fact)
		}
	}
	if d.shows("Worked") {
		t.Errorf("the window shows work for a reply that took none: %q", d.tt.Texts())
	}
	d.ran()
	d.changed(before, nil)
	select {
	case <-d.model:
		t.Error("the model was asked again after its reply")
	default:
	}
}
