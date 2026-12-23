package compaction_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// spillPreviewBytes is the preview a spilled result keeps by default.
var spillPreviewBytes = int(core.DefaultLimits().SpillPreviewBytes)

// countingStore counts the reads of the log, to tell a body read from the
// store from one served by the live Record.
type countingStore struct {
	store.Records

	logs atomic.Int64
}

func (s *countingStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	s.logs.Add(1)
	return s.Records.Log(ctx, id, after, limit)
}

// spillFixture is a stored Session whose Runs call a tool that returns body.
type spillFixture struct {
	t      *testing.T
	store  *countingStore
	writer *store.Writer
}

func newSpillFixture(t *testing.T, id string) *spillFixture {
	t.Helper()
	st := &countingStore{Records: store.NewMemoryStore()}
	writer, err := store.CreateWriter(context.Background(), st, record.New(record.WithID(id)), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	return &spillFixture{t: t, store: st, writer: writer}
}

// call is callPaged with the default page.
func (f *spillFixture) call(id, body string) []models.ModelRequest {
	f.t.Helper()
	return f.callPaged(id, body, 0)
}

// callPaged runs one prompt in which the model calls demo.read once (call ID id)
// and then answers, with a ReadBack whose page is page bytes. The tool returns
// body.
func (f *spillFixture) callPaged(id, body string, page int) []models.ModelRequest {
	f.t.Helper()
	model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		if len(testkit.ToolResults(request)) > 0 && request.Messages[len(request.Messages)-1].Role == models.RoleToolResult {
			return testkit.Text("done"), nil
		}
		return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID(id), ToolID: "demo.read", Arguments: []byte(`{}`)}), nil
	})
	session, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(f.writer),
		core.WithTools(testkit.NewFakeTool("demo.read", body)),
		core.WithReadBack(readBackOf(f.writer.Record(), f.store, page)))
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(context.Background(), models.UserMessage("go "+id))
	if err != nil || result.Status != core.RunStatusCompleted {
		f.t.Fatalf("Run = %+v, err = %v", result, err)
	}
	return model.Requests()
}

func resultOf(t *testing.T, rec *record.Record, call string) models.Message {
	t.Helper()
	for _, message := range rec.Messages() {
		if message.ToolResult != nil && string(message.ToolResult.CallID) == call {
			return message
		}
	}
	t.Fatalf("no Tool Result of call %s", call)
	return models.Message{}
}

func textOf(result models.ToolResult) string {
	var b strings.Builder
	for _, part := range result.Content {
		b.WriteString(part.Text)
	}
	return b.String()
}

func bigBody(size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "row-%07d,paid,41.20,some more text to make the line longer\n", i)
	}
	return b.String()[:size-1] + "\n"
}

func readResult(t *testing.T, tool models.Tool, arguments string) (string, error) {
	t.Helper()
	result, err := tool.Execute(context.Background(), models.ToolUse{Arguments: []byte(arguments)}, nil)
	if err != nil {
		return "", err
	}
	return textOf(result), nil
}

func TestReadResultReadsCurrentAndLegacyContent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		parts  string
		legacy string
		want   string
	}{
		{name: "current", parts: "current output", want: "current output"},
		{name: "legacy", legacy: "legacy output", want: "legacy output"},
		{name: "both", parts: "current output", legacy: "stale output", want: "current output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.user("r1", "read a result", 1)
			f.commit(models.Message{Role: models.RoleAssistant, RunID: "r1", StopReason: models.StopReasonToolCalls,
				ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "files.read", Arguments: []byte(`{}`)}},
			}, 2)
			m := models.Message{Role: models.RoleToolResult, RunID: "r1", ToolResult: &models.ToolResult{
				CallID: "c1", Status: models.ToolResultStatusFailed, SafeError: "public error",
			}}
			if tc.parts != "" {
				m.Parts = []models.ContentPart{{Kind: models.ContentKindText, Text: tc.parts}}
			}
			if tc.legacy != "" {
				m.ToolResult.Content = []models.ContentPart{{Kind: models.ContentKindText, Text: tc.legacy}}
			}
			f.commit(m, 3)
			f.reply("r1", "done", 4)
			mustCompact(t, f.rec, compaction.Compactor{Cut: compaction.TailBudget{TailTokens: 1}}, compaction.CompactConfig{})
			got, err := readResult(t, resultToolOf(f.rec, f.store, 0), `{"ref":"result:c1"}`)
			if err != nil || !strings.Contains(got, tc.want+"\npublic error") || strings.Count(got, tc.want) != 1 || strings.Contains(got, "stale output") {
				t.Fatalf("read_result = %q, %v, want one %q followed by the public error", got, err, tc.want)
			}
		})
	}
}

// A Tool Result of 1 MB is spilled: the Context holds a preview and a ref, a
// load reads no body, read_result pages through all of it, and two instances
// build the same request from the same Record.
func TestALargeToolResultIsSpilledAndReadInPages(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "big")
	body := bigBody(1 << 20)
	requests := f.call("c1", body)

	// The model's second request carries the preview and the ref, not the body.
	last := requests[len(requests)-1]
	results := testkit.ToolResults(last)
	if len(results) != 1 || len(results[0]) > spillPreviewBytes+300 {
		t.Fatalf("%d results, the first %d bytes: the Context should hold a preview", len(results), len(results[0]))
	}
	preview := results[0]
	if !strings.HasPrefix(preview, body[:200]) || !strings.Contains(preview, `read_result(ref="result:c1", page=1)`) || !strings.Contains(preview, "1.0 MiB") {
		t.Fatalf("preview = %q...", preview[:min(len(preview), 400)])
	}
	pages, _ := strconv.Atoi(regexp.MustCompile(`(\d+) pages`).FindStringSubmatch(preview)[1])

	rec := f.writer.Record()
	spilled := resultOf(t, rec, "c1").ToolResult
	if spilled.Spilled == nil || spilled.Spilled.Bytes != len(body) || spilled.Spilled.Seq == 0 {
		t.Fatalf("Spilled = %+v", spilled.Spilled)
	}
	// The live Record serves the body from memory: the store's log is not read.
	reads := f.store.logs.Load()
	tool := resultToolOf(rec, f.store, 0)
	first, err := readResult(t, tool, `{"ref":"result:c1"}`)
	if err != nil || f.store.logs.Load() != reads || !strings.HasPrefix(first, fmt.Sprintf("Result result:c1, %d bytes. Page 1 of %d.\n", len(body), pages)) {
		t.Fatalf("first page (err %v, %d log reads after %d): %.120q", err, f.store.logs.Load(), reads, first)
	}

	requireLoadReadsNoBody(t, f.store, "big")
	reread := requireSameRequestOnTwoInstances(t, f.store, rec)

	// The reloaded instance reads the body from the store, page by page, and
	// gets all of it back.
	reloaded := resultToolOf(reread, f.store, 0)
	if joined := readEveryPage(t, reloaded, "result:c1", pages); joined != body {
		t.Fatalf("the pages give %d bytes, want the %d of the body", len(joined), len(body))
	}
	if _, err := readResult(t, reloaded, fmt.Sprintf(`{"ref":"result:c1","page":%d}`, pages+1)); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("has %d pages", pages)) {
		t.Errorf("a page past the end: %v", err)
	}
}

// requireLoadReadsNoBody checks that a load reads facts only: no spilled body,
// and the Message is small.
func requireLoadReadsNoBody(t *testing.T, st store.Records, id string) {
	t.Helper()
	loaded, err := st.Load(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range loaded.Entries {
		if entry.Kind == core.EventKindToolResultSpilled || len(entry.Data) > 64<<10 {
			t.Fatalf("a load read entry %d (%s, %d bytes)", entry.Seq, entry.Kind, len(entry.Data))
		}
	}
}

// requireSameRequestOnTwoInstances opens the Record twice and checks that both
// build the request the live Record builds. It returns the first of the two.
func requireSameRequestOnTwoInstances(t *testing.T, st store.Records, live *record.Record) *record.Record {
	t.Helper()
	a, err := store.Open(context.Background(), st, live.ID())
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.Open(context.Background(), st, live.ID())
	if err != nil {
		t.Fatal(err)
	}
	encode := func(r *record.Record) string {
		out, err := json.Marshal(core.ForModel(r.Messages()))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if encode(a) != encode(b) || encode(a) != encode(live) || len(encode(a)) > 40<<10 {
		t.Fatalf("two instances disagree, or the request is large (%d bytes)", len(encode(a)))
	}
	return a
}

// readEveryPage reads all pages of ref in turn, checking what each says of the
// next, and returns the text they hold.
func readEveryPage(t *testing.T, tool models.Tool, ref string, pages int) string {
	t.Helper()
	var got []string
	for page := 1; ; page++ {
		text, err := readResult(t, tool, fmt.Sprintf(`{"ref":%q,"page":%d}`, ref, page))
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		head, rest, _ := strings.Cut(text, "\n")
		if want := fmt.Sprintf("Page %d of %d.", page, pages); !strings.HasSuffix(head, want) {
			t.Fatalf("page %d starts %q, want it to end with %q", page, head, want)
		}
		more := fmt.Sprintf("\nMore: read_result(ref=%q, page=%d).", ref, page+1)
		if page < pages {
			if !strings.HasSuffix(rest, more) {
				t.Fatalf("page %d does not say how to read the next: %.80q", page, rest[max(0, len(rest)-120):])
			}
			got = append(got, strings.TrimSuffix(rest, more))
			continue
		}
		end := "\nEnd of " + ref + "."
		if !strings.HasSuffix(rest, end) {
			t.Fatal("last page does not end the result")
		}
		got = append(got, strings.TrimSuffix(rest, end))
		break
	}
	return strings.Join(got, "\n") + "\n"
}

// The line is one page of text: a result of one page is committed whole, one
// byte more is spilled.
func TestAResultJustUnderThePageIsNotSpilled(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "edge")
	f.call("c1", strings.Repeat("a", compaction.DefaultPageBytes))
	f.call("c2", strings.Repeat("b", compaction.DefaultPageBytes+1))
	rec := f.writer.Record()
	if m := resultOf(t, rec, "c1"); m.ToolResult.Spilled != nil || len(models.TextOf(m)) != compaction.DefaultPageBytes {
		t.Errorf("a result of one page was spilled or shortened: %+v", m.ToolResult.Spilled)
	}
	if r := resultOf(t, rec, "c2").ToolResult; r.Spilled == nil {
		t.Error("a result of one page and a byte was not spilled")
	}
}

// A preview is cut on a rune boundary.
func TestAPreviewIsCutOnARune(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "runes")
	f.call("c1", strings.Repeat("é", compaction.DefaultPageBytes))
	preview := models.TextOf(resultOf(t, f.writer.Record(), "c1"))
	head, _, _ := strings.Cut(preview, "\n[Result cut")
	if !strings.HasPrefix(preview, head) || len(head) > spillPreviewBytes || len(head)%2 != 0 {
		t.Errorf("the preview is %d bytes: cut in the middle of a rune?", len(head))
	}
}

// A result of several MiB, past what one Message may hold, no longer fails the
// Run: it is spilled.
func TestAMultiMegabyteResultNoLongerFailsTheRun(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "huge")
	f.call("c1", bigBody(6<<20))
	if r := resultOf(t, f.writer.Record(), "c1").ToolResult; r.Spilled == nil || r.Spilled.Bytes != 6<<20 {
		t.Fatalf("Spilled = %+v", r.Spilled)
	}
}

// imageTool returns a long text and an image.
type imageTool struct{}

func (imageTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "demo.read", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`), Effect: models.ToolEffectRead}
}

func (imageTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Content: []models.ContentPart{
		{Kind: models.ContentKindText, Text: strings.Repeat("a", compaction.DefaultPageBytes+10)},
		{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte("png")},
	}}, nil
}

// Only the text is spilled; an image stays in the Message where it was.
func TestSpillKeepsThePartsThatAreNotText(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "image")
	model := testkit.NewFakeModel(testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "demo.read", Arguments: []byte(`{}`)}), testkit.Text("done"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(f.writer), core.WithTools(imageTool{}),
		core.WithReadBack(readBackOf(f.writer.Record(), f.store, 0)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	if result, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("Run = %+v, %v", result, err)
	}
	m := resultOf(t, f.writer.Record(), "c1")
	if m.ToolResult.Spilled == nil || len(m.Parts) != 2 || m.Parts[1].Kind != models.ContentKindImage || string(m.Parts[1].Data) != "png" {
		t.Fatalf("result = %+v", m)
	}
}

// A ref that names no spilled result of the Session, also one of another
// Session, fails as a Tool Result: the Run goes on.
func TestARefOfNoResultOfThisSessionFailsAsAToolResult(t *testing.T) {
	t.Parallel()
	other := newSpillFixture(t, "other")
	other.call("x1", bigBody(100<<10))
	f := newSpillFixture(t, "mine")
	f.call("c1", bigBody(100<<10))

	for i, ref := range []string{"result:x1", "result:nope", "garbage"} {
		id := fmt.Sprintf("r%d", i)
		model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
			if len(testkit.ToolResults(request)) > 0 && request.Messages[len(request.Messages)-1].Role == models.RoleToolResult {
				return testkit.Text("done"), nil
			}
			return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID(id), ToolID: "read_result", Arguments: fmt.Appendf(nil, `{"ref":%q}`, ref)}), nil
		})
		agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(f.writer),
			core.WithTools(resultToolOf(f.writer.Record(), f.store, 0)))
		if err != nil {
			t.Fatal(err)
		}
		result, err := agent.Prompt(context.Background(), models.UserMessage("read "+ref))
		_ = agent.Close(context.Background())
		if err != nil || result.Status != core.RunStatusCompleted {
			t.Fatalf("%s: Run = %+v, err = %v", ref, result, err)
		}
		failed := resultOf(t, f.writer.Record(), id).ToolResult
		if failed.Status != models.ToolResultStatusFailed || !strings.Contains(failed.SafeError, "result:c1") {
			t.Errorf("%s: status %s, error %q: want a failure that lists result:c1", ref, failed.Status, failed.SafeError)
		}
	}
}

// read_result is a sibling of read_segment: it declares read, and offers both
// the ref and the page.
func TestReadResultDeclaresReadAndItsInput(t *testing.T) {
	t.Parallel()
	tool := resultToolOf(record.New(), store.NewMemoryStore(), 0)
	spec := tool.Spec()
	if spec.ID != "read_result" || spec.Effect != models.ToolEffectRead || !strings.Contains(string(spec.InputSchema), `"ref"`) || !strings.Contains(string(spec.InputSchema), `"page"`) {
		t.Fatalf("spec = %+v", spec)
	}
}

// The instruction at the end of a preview, and the "More:" line at the end of
// each page, lead through the whole body: a fact between the preview and the
// end of the first page is read on the way.
func TestFollowingThePreviewReadsEveryByte(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "chain")
	body := strings.Repeat("x", 10000) + "\nFIRST-PAGE-FACT\n" + strings.Repeat("y", 70000)
	requests := f.call("c1", body)
	preview := testkit.ToolResults(requests[len(requests)-1])[0]

	tool := resultToolOf(f.writer.Record(), f.store, 0)
	next := regexp.MustCompile(`read_result\(ref="(result:[^"]+)", page=(\d+)\)`)
	seen := preview
	for range 10 {
		m := next.FindStringSubmatch(seen[max(0, len(seen)-300):])
		if m == nil {
			break
		}
		out, err := readResult(t, tool, fmt.Sprintf(`{"ref":%q,"page":%s}`, m[1], m[2]))
		if err != nil {
			t.Fatal(err)
		}
		seen += "\n" + out
		if strings.Contains(out, "End of ") {
			break
		}
	}
	if !strings.Contains(seen, "FIRST-PAGE-FACT") {
		t.Fatal("following the preview and the More lines never showed the fact between the preview and the end of page 1")
	}
}

// A model may use the same call ID in two Turns (the demo model does). The
// Session tells the two calls apart, so the ref of each leads to its own body.
func TestARepeatedCallIDKeepsBothSpilledResults(t *testing.T) {
	t.Parallel()
	f := newSpillFixture(t, "repeat")
	bodies := []string{
		strings.Repeat("first body\n", compaction.DefaultPageBytes/8),
		strings.Repeat("second body\n", compaction.DefaultPageBytes/8),
	}
	for _, body := range bodies {
		f.call("c1", body)
	}
	rec := f.writer.Record()

	calls, byCall := rec.SpilledResults()
	if len(calls) != len(bodies) {
		t.Fatalf("SpilledResults lists %v, want a result of each call", calls)
	}
	for i, call := range calls {
		spilled, found, err := compaction.FindSpilledIn(t.Context(), f.store, "repeat", call)
		if err != nil || !found || spilled != byCall[call] {
			t.Fatalf("FindSpilled of %s = %+v, %v, %v, want %+v", call, spilled, found, err, byCall[call])
		}
		body, pruned, err := compaction.SpilledBody(t.Context(), rec, f.store, spilled)
		if err != nil || pruned || body != bodies[i] {
			t.Fatalf("body of %s = %.20q, pruned %v, err %v; want %.20q", call, body, pruned, err, bodies[i])
		}
	}
}
