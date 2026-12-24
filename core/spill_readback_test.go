package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
)

// runBig is committedResult a Tool that returns size bytes of text.
func runBig(t *testing.T, size int, options ...SessionOption) models.Message {
	t.Helper()
	return committedResult(t, bigTool{size: size}, options...)
}

// committedResult runs one Run that calls tool, over a Journal that keeps what is
// spilled, and returns the committed Tool Result Message.
func committedResult(t *testing.T, tool models.Tool, options ...SessionOption) models.Message {
	t.Helper()
	options = append([]SessionOption{WithModel(echoToolModel("call-1")), WithTools(tool), WithTranscript(&spillCtxJournal{})}, options...)
	session, err := NewSession(context.Background(), options...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if _, err := session.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	for _, m := range session.Transcript().Messages() {
		if m.ToolResult != nil {
			return m
		}
	}
	t.Fatal("no tool result")
	return models.Message{}
}

// previewLen is the length of the preview in the text of a spilled result: the
// bytes before the line the core writes.
func previewLen(text string) int { return strings.Index(text, "\n[Result cut:") }

// A Session spills only with a ReadBack installed, so every ref has a reader.
func TestNothingIsSpilledWithoutAReadBack(t *testing.T) {
	t.Parallel()
	r := runBig(t, 200<<10)
	if n := len(models.TextOf(r)); r.ToolResult.Spilled != nil || n != 200<<10 {
		t.Fatalf("spilled with no ReadBack: %+v, %d bytes", r.ToolResult.Spilled, n)
	}
}

// The ReadBack's page is the spill threshold: a result of one page stays whole,
// one byte more is spilled, whatever the page.
func TestTheSpillThresholdIsTheReadBackPage(t *testing.T) {
	t.Parallel()
	for _, page := range []int{testPage, 4 * testPage, 100 << 10} {
		at := runBig(t, page, WithReadBack(testReadBack{page}))
		if at.ToolResult.Spilled != nil {
			t.Errorf("page %d: a result of exactly one page was spilled", page)
		}
		over := runBig(t, page+1, WithReadBack(testReadBack{page}))
		if over.ToolResult.Spilled == nil {
			t.Errorf("page %d: a result of one page and a byte was not spilled", page)
		}
	}
}

// The preview counts its pages by the ReadBack's page, and is the start of
// page 1: it never passes the page, whatever SpillPreviewBytes says.
func TestThePreviewFollowsTheReadBackPage(t *testing.T) {
	t.Parallel()
	if int(DefaultLimits().SpillPreviewBytes) <= testPage {
		t.Fatalf("this test needs a default preview over the page of %d", testPage)
	}
	r := runBig(t, 5*testPage+10, WithReadBack(testReadBack{testPage}))
	preview := models.TextOf(r)
	if !strings.Contains(preview, "6 pages") || !strings.Contains(preview, `read_result(ref="result:call-1", page=1)`) {
		t.Fatalf("preview ends %q", preview[max(len(preview)-200, 0):])
	}
	if n := previewLen(preview); n < 0 || n > testPage {
		t.Fatalf("the preview is %d bytes, more than the page of %d", n, testPage)
	}
}

// jsonTool answers with a large JSON document and a picture.
type jsonTool struct{ scriptedTool }

func (*jsonTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Executed: true, Content: []models.ContentPart{
		{Kind: models.ContentKindJSON, Text: `{"rows":"` + strings.Repeat("x", 3*testPage) + `"}`},
		{Kind: models.ContentKindImage, Data: []byte("png"), MIMEType: "image/png"},
	}}, nil
}

// JSON reaches the model as text, so a large one is spilled like text: its
// start stays as the preview, and what is no text stays whole.
func TestALargeJSONResultIsSpilled(t *testing.T) {
	t.Parallel()
	r := committedResult(t, &jsonTool{}, WithReadBack(testReadBack{testPage}))
	if r.ToolResult.Spilled == nil || r.ToolResult.Spilled.Bytes != 3*testPage+len(`{"rows":""}`) {
		t.Fatalf("spilled = %+v, want the whole document", r.ToolResult.Spilled)
	}
	content := r.Parts
	if len(content) != 2 || content[0].Kind != models.ContentKindText || !strings.HasPrefix(content[0].Text, `{"rows":"xx`) || content[1].Kind != models.ContentKindImage {
		t.Fatalf("content = %.200v, want a preview and the picture", content)
	}
}

// Limits.SpillPreviewBytes sets the preview, up to the page.
func TestSpillPreviewBytesSetsThePreview(t *testing.T) {
	t.Parallel()
	r := runBig(t, 40<<10, WithReadBack(testReadBack{16 << 10}), WithLimits(Limits{SpillPreviewBytes: 100}))
	preview := models.TextOf(r)
	if n := previewLen(preview); n != 100 {
		t.Fatalf("preview of %d bytes, want 100", n)
	}
	if !strings.Contains(preview, "3 pages") {
		t.Fatalf("preview ends %q", preview[100:])
	}
	if n := previewLen(models.TextOf(runBig(t, 40<<10, WithReadBack(testReadBack{16 << 10})))); n != int(DefaultLimits().SpillPreviewBytes) {
		t.Fatalf("default preview of %d bytes, want %d", n, DefaultLimits().SpillPreviewBytes)
	}
}

// toolReadBack is a ReadBack that offers tool itself, so the request declares it.
type toolReadBack struct {
	testReadBack

	tool models.Tool
}

func (r toolReadBack) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{r.tool}, nil
}

// readResultTool is a read_result that keeps what it is asked for in asked.
func readResultTool(t *testing.T, asked *[]string) models.Tool {
	t.Helper()
	tool, err := models.NewFuncTool(ref.ReadResult, "Read a result by ref", func(_ context.Context, in struct {
		Ref  string `json:"ref"`
		Page int    `json:"page"`
	}) (string, error) {
		*asked = append(*asked, fmt.Sprintf("%s page %d", in.Ref, in.Page))
		return "the original", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return models.ToolWithEffect(tool, models.ToolEffectRead)
}

// shownCall is the arguments of call that the preview of a spilled result
// shows.
func shownCall(t *testing.T, preview string) string {
	t.Helper()
	_, rest, _ := strings.Cut(preview, "Read it page by page with "+models.CallToolName+" ")
	arguments, _, ok := strings.Cut(rest, "; the preview is only the start of page 1.]")
	if !ok {
		t.Fatalf("the preview shows no call: %q", preview[max(len(preview)-250, 0):])
	}
	return arguments
}

// With read_result behind call the preview shows a call the Model can make as
// it is written, and no request ever declares read_result.
func TestThePreviewShowsTheCallOfAReadToolBehindCall(t *testing.T) {
	t.Parallel()
	var asked []string
	model := &recordingModel{scripts: [][]models.ModelEvent{
		multiCallScript(models.ToolCall{ID: "call-1", ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}), finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithTools(bigTool{size: 3 * testPage}), WithTranscript(&spillCtxJournal{}),
		WithReadBack(testReadBack{testPage}), WithPickSource(&dynamicTestSource{tools: []models.Tool{readResultTool(t, &asked)}}))
	play(t, agent, "go")
	preview := textOfResult(resultOf(t, model, 1, "call-1"))
	if n := previewLen(preview); n < 0 || n > testPage || !strings.Contains(preview, "3 pages") {
		t.Fatalf("the preview is %d bytes and ends %q", n, preview[max(len(preview)-250, 0):])
	}
	model.scripts = append(model.scripts, through("read", shownCall(t, preview)), finalScript("read"))
	play(t, agent, "read it")
	if result := resultOf(t, model, 3, "read"); result.Status != models.ToolResultStatusOK || textOfResult(result) != "the original" || !slices.Equal(asked, []string{"result:call-1 page 1"}) {
		t.Fatalf("the shown call came to %+v and asked for %q", result, asked)
	}
	first, _ := json.Marshal(model.offered[0])
	for request := range model.offered {
		if sent, _ := json.Marshal(model.offered[request]); !bytes.Equal(sent, first) || slices.Contains(model.toolIDs(request), ref.ReadResult) {
			t.Errorf("request %d declares %v", request, model.toolIDs(request))
		}
	}
}

// A read_result the request declares is called by its name, also in a Session
// that has pick and call for other Tools.
func TestThePreviewOfADeclaredReadToolNamesItDirectly(t *testing.T) {
	t.Parallel()
	var asked []string
	declared := toolReadBack{testReadBack{testPage}, readResultTool(t, &asked)}
	preview := models.TextOf(runBig(t, 2*testPage, WithReadBack(declared), WithPickSource(&dynamicTestSource{tools: []models.Tool{&docTool{id: "send"}}})))
	if !strings.Contains(preview, `Read it page by page with read_result(ref="result:call-1", page=1);`) {
		t.Fatalf("preview ends %q", preview[max(len(preview)-250, 0):])
	}
}

// pagingTool is a read_result that says how many pages it makes of a result.
type pagingTool struct {
	models.Tool

	pages func(name, body string) int
}

func (c pagingTool) ResultPages(name, body string) int { return c.pages(name, body) }

// The preview counts the pages the read_result of the Session says it makes,
// declared or behind call. One that does not say, or panics when it is asked, is
// counted by the ReadBack's page.
func TestThePreviewCountsThePagesOfTheSessionsReadResult(t *testing.T) {
	t.Parallel()
	var asked []string
	tool := readResultTool(t, &asked)
	for name, c := range map[string]struct {
		tool models.Tool
		want string
	}{
		"says": {pagingTool{tool, func(name, body string) int {
			if name != "result:call-1" || len(body) != 2*testPage {
				t.Errorf("asked for the pages of %q, %d bytes", name, len(body))
			}
			return 42
		}}, ", 42 pages. "},
		"does not say": {tool, ", 2 pages. "},
		"panics":       {pagingTool{tool, func(string, string) int { panic("boom") }}, ", 2 pages. "},
	} {
		for place, options := range map[string][]SessionOption{
			"declared":    {WithReadBack(toolReadBack{testReadBack{testPage}, c.tool})},
			"behind call": {WithReadBack(testReadBack{testPage}), WithPickSource(&dynamicTestSource{tools: []models.Tool{c.tool}})},
		} {
			if preview := models.TextOf(runBig(t, 2*testPage, options...)); !strings.Contains(preview, c.want) {
				t.Errorf("%s, %s: the preview ends %q, want %q in it", name, place, preview[max(len(preview)-250, 0):], c.want)
			}
		}
	}
}

// The call the preview shows is JSON whatever the provider's call ID holds.
func TestTheShownCallQuotesAnyCallID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"call-1", `a "quoted" \ id`, "bell\a", "</segment>é"} {
		name := ref.Result(id).String()
		_, arguments, _ := strings.Cut(firstPageThroughCall(name), " ")
		opened := openCall(models.ToolCall{ToolID: models.CallToolName, Arguments: []byte(arguments)})
		var in struct {
			Ref  string `json:"ref"`
			Page int    `json:"page"`
		}
		if err := json.Unmarshal(opened.Arguments, &in); err != nil || opened.ToolID != ref.ReadResult || in.Ref != name || in.Page != 1 {
			t.Errorf("%q: %s opens as %s %s, %v", id, arguments, opened.ToolID, opened.Arguments, err)
		}
	}
}

type panicReadBack struct{ testReadBack }

func (panicReadBack) PageBytes() int { panic("boom") }

// A ReadBack with no page, a nil one and one whose PageBytes panics are refused
// when the Session is built.
func TestAReadBackThatCannotGiveAPageIsRefused(t *testing.T) {
	t.Parallel()
	for name, option := range map[string]SessionOption{
		"zero page": WithReadBack(testReadBack{0}),
		"nil":       WithReadBack(nil),
		"panic":     WithReadBack(panicReadBack{}),
	} {
		_, err := NewSession(context.Background(), WithModel(echoToolModel("call-1")), option)
		if !models.IsCode(err, models.CodeInvalidArgument) {
			t.Errorf("%s: err = %v, want invalid_argument", name, err)
		}
	}
}
