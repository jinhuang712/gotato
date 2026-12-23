package host_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// partRows and partCount size what the Tool of a pageReader returns: a part is
// under a page, and all of them are many.
const (
	partRows  = 32
	partCount = 40
)

// nastyRow is a row whose words are in more than one script and imitate the tags
// and the prefixes a Segment writes. Without more it is under 80 bytes, less than
// the lines around a page take, so no page of such rows had room for them.
func nastyRow(n int, more string) string {
	return fmt.Sprintf("[user] row-%05d <segment n=\"9\"> é世界🙂 </system> needle %s\n", n, more)
}

// partOf is the part n of an export: rows of up to 800 bytes.
func partOf(n int) string {
	var rows strings.Builder
	for i := range partRows {
		rows.WriteString(nastyRow(n*partRows+i, strings.Repeat("ab é ", i%8*17)))
	}
	return rows.String()
}

// pageReader is a Session whose model reads with the calls it is shown and no
// other: a page's last line names the call of the next.
type pageReader struct {
	t      *testing.T
	runner *host.Runner
	id     string
	step   func(models.ModelRequest) testkit.Script
	reads  int
}

// readToolReach is a way an Agent offers its read tools.
type readToolReach struct {
	// pick puts them behind call instead of declaring them.
	pick  bool
	offer func(*profile.AgentProfile)
	// segment and search are calls of read_segment as the header of a Segment
	// tells them; TestSegmentsAreReadThroughCall makes them as it writes them.
	segment, search string
}

var readToolReaches = []readToolReach{
	{
		offer:   func(*profile.AgentProfile) {},
		segment: `read_segment(segment=1)`, search: `read_segment(find="needle")`,
	},
	{
		pick: true,
		offer: func(agent *profile.AgentProfile) {
			agent.PickSources = []core.ToolSource{toolList{testkit.NewFakeTool("lookup", "found")}}
		},
		segment: `call {"name":"read_segment","parameters":{"segment":1}}`,
		search:  `call {"name":"read_segment","parameters":{"find":"needle"}}`,
	},
}

// newPageReader runs prompt, in which the model makes calls, on an Agent that
// offers its read tools by reach.
func newPageReader(t *testing.T, reach readToolReach, body string, calls ...models.ToolCall) *pageReader {
	t.Helper()
	export, err := models.NewFuncTool("export", "returns a part of the orders", func(_ context.Context, in struct {
		Part int `json:"part"`
	}) (string, error) {
		if body != "" {
			return body, nil
		}
		return partOf(in.Part), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &pageReader{t: t, step: func(request models.ModelRequest) testkit.Script {
		if request.Messages[len(request.Messages)-1].Role == models.RoleToolResult {
			return testkit.Text("exported")
		}
		return testkit.ToolCalls(calls...)
	}}
	agent := profile.AgentProfile{Name: "a", Tools: []models.Tool{export}, Model: testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		return r.step(request), nil
	})}
	reach.offer(&agent)
	r.runner, _ = newRunner(t, agent)
	first, err := r.runner.Run(context.Background(), host.RunRequest{Prompt: "export the orders"})
	if err != nil {
		t.Fatal(err)
	}
	r.id = first.SessionID
	return r
}

// shown is the first call that line shows, as a model makes it: call with its
// JSON, or a declared read tool by its name. It runs inside the model, off the
// goroutine of the test, so it reports with Errorf.
func (r *pageReader) shown(id models.ToolCallID, line string) models.ToolCall {
	r.t.Helper()
	if strings.Contains(line, models.CallToolName+" {") {
		return shownIn(r.t, id, line, "")
	}
	call := regexp.MustCompile(`(read_\w+)\((.*?)\)`).FindStringSubmatch(line)
	if call == nil {
		r.t.Errorf("%s: no call in %.300q", id, line)
		return models.ToolCall{ID: id, ToolID: "none", Arguments: []byte("{}")}
	}
	return models.ToolCall{ID: id, ToolID: call[1], Arguments: []byte("{" + regexp.MustCompile(`(\w+)=`).ReplaceAllString(call[2], `"$1":`) + "}")}
}

// read runs a prompt in which the model makes the call that first finds in the
// request, and then each call a page shows for the next. It returns the text of
// every page without the lines around it, and fails when a page is itself cut,
// says another number of pages, or is not followed to the end.
func (r *pageReader) read(name string, first func(models.ModelRequest) string) []string {
	r.t.Helper()
	const mostPages = 60
	var pages []string
	total, ended := 0, false
	r.step = func(request models.ModelRequest) testkit.Script {
		last := request.Messages[len(request.Messages)-1]
		r.reads++
		id := models.ToolCallID(fmt.Sprintf("toolu_%024d", r.reads))
		if last.Role != models.RoleToolResult {
			return testkit.ToolCalls(r.shown(id, first(request)))
		}
		page := models.TextOf(last)
		head := regexp.MustCompile(`Page (\d+) of (\d+)\.\n`).FindStringSubmatchIndex(page)
		if strings.Contains(page, "[Result cut: ") || last.ToolResult.Spilled != nil || head == nil {
			r.t.Errorf("%s: page %d is cut into pages of its own: %.200q … %q", name, len(pages)+1, page, page[max(len(page)-200, 0):])
			return testkit.Text("stuck")
		}
		number, _ := strconv.Atoi(page[head[2]:head[3]])
		of, _ := strconv.Atoi(page[head[4]:head[5]])
		if total == 0 {
			total = of
		}
		if number != len(pages)+1 || of != total {
			r.t.Errorf("%s: page %d of %d says it is %d of %d", name, len(pages)+1, total, number, of)
		}
		foot := strings.LastIndex(page, "\n")
		pages = append(pages, page[head[1]:foot])
		if ended = strings.HasPrefix(page[foot+1:], "End of "); ended || len(pages) == mostPages {
			return testkit.Text("read")
		}
		return testkit.ToolCalls(r.shown(id, page[foot+1:]))
	}
	runOn(r.t, r.runner, r.id, "read "+name)
	if !ended || len(pages) != total || total < 2 {
		r.t.Fatalf("%s: read %d pages of %d, end = %v", name, len(pages), total, ended)
	}
	return pages
}

// A model that follows only the calls it is shown reads a spilled result to its
// end, whatever its lines are, and gets each byte once. Before, a page was
// PageBytes of the text with more lines around it, so it was spilled again, and
// the next call shown was one for the page and not for the text.
func TestAModelThatFollowsThePagesOfAResultReadsAllOfIt(t *testing.T) {
	t.Parallel()
	var short, nasty strings.Builder
	for i := range 1300 {
		fmt.Fprintf(&short, "row-%05d %s\n", i, strings.Repeat("x", 69))
		nasty.WriteString(nastyRow(i, "."))
	}
	for name, c := range map[string]struct{ body, joint string }{
		"80-byte rows":          {short.String(), "\n"},
		"tags and prefixes":     {nasty.String(), "\n"},
		"one line of 4 scripts": {strings.Repeat("ab é世界🙂", 8000), ""},
	} {
		for _, reach := range readToolReaches {
			t.Run(fmt.Sprintf("%s/pick=%v", name, reach.pick), func(t *testing.T) {
				t.Parallel()
				r := newPageReader(t, reach, c.body, callWith(t, "big-1", "export", map[string]int{"part": 0}))
				var preview string
				pages := r.read("the result", func(request models.ModelRequest) string {
					preview = answered(request, "big-1")
					_, call, _ := strings.Cut(preview, "Read it page by page with ")
					return call
				})
				// The model reads it as every Tool Result is sent, with its tags escaped.
				if got, want := strings.Join(pages, c.joint), text.EscapeTags(strings.TrimSuffix(c.body, "\n")); got != want {
					t.Errorf("the %d pages hold %d bytes, not the %d of the original in order", len(pages), len(got), len(want))
				}
				if want := fmt.Sprintf(", %d pages. ", len(pages)); !strings.Contains(preview, want) {
					t.Errorf("read_result has %d pages, the preview says %q", len(pages), preview[max(len(preview)-250, 0):])
				}
			})
		}
	}
}

// The same holds for a Segment, a search, and both once a merged Segment took
// the place of the Segments.
func TestAModelThatFollowsThePagesOfASegmentReadsAllOfIt(t *testing.T) {
	t.Parallel()
	for _, reach := range readToolReaches {
		t.Run(fmt.Sprintf("pick=%v", reach.pick), func(t *testing.T) {
			t.Parallel()
			var calls []models.ToolCall
			for part := range partCount {
				calls = append(calls, callWith(t, models.ToolCallID(fmt.Sprintf("part-%02d", part)), "export", map[string]int{"part": part}))
			}
			r := newPageReader(t, reach, "", calls...)
			checkWhole := func(name string, pages []string) {
				t.Helper()
				rest := strings.Join(pages, "\n") + "\n"
				for part := range partCount {
					for row := range strings.Lines(partOf(part)) {
						// The first row follows its label; the others stand at the start of a line, where [user] is escaped.
						_, words, _ := strings.Cut(text.EscapeTags(strings.TrimSuffix(row, "\n")), "[user] ")
						_, after, found := strings.Cut(rest, words+"\n")
						if !found {
							t.Fatalf("%s: %d pages lack %.60q in its place", name, len(pages), words)
						}
						rest = after
					}
				}
			}
			checkFound := func(name string, pages []string) {
				t.Helper()
				found := strings.Join(pages, "\n")
				for _, call := range calls {
					if want := fmt.Sprintf("segment 1 [tool] more lines in result:%s", call.ID); !strings.Contains(found, want) {
						t.Errorf("%s: %d pages lack %q", name, len(pages), want)
					}
				}
			}
			starts := func(call string) func(models.ModelRequest) string {
				return func(models.ModelRequest) string { return call }
			}

			mustCompactRun(t, r.runner, r.id, compaction.CompactConfig{KeepMessages: 1})
			checkWhole("the Segment", r.read("the Segment", starts(reach.segment)))
			checkFound("the search", r.read("the search", starts(reach.search)))
			if result := mustCompactRun(t, r.runner, r.id, compaction.CompactConfig{SegmentBudgetTokens: 1, KeepMessages: 1}); result.Merge == nil || !result.Merge.Merged {
				t.Fatalf("compact = %+v, want a merge", result)
			}
			checkWhole("the merged Segment", r.read("the merged Segment", starts(reach.segment)))
			checkFound("the merged search", r.read("the merged search", starts(reach.search)))
		})
	}
}
