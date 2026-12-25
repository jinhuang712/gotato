package compaction_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// readPages reads every page of what arguments name, by number, and returns the
// text of the pages without the lines around it. It fails when a page is longer
// than the page size, so that a Session would spill it, or when the pages do not
// agree on how many they are.
func readPages(t *testing.T, tool models.Tool, page int, arguments map[string]any) []string {
	t.Helper()
	var pages []string
	for total := 1; len(pages) < total; {
		arguments["page"] = len(pages) + 1
		raw, _ := json.Marshal(arguments)
		out, err := readResult(t, tool, string(raw))
		if err != nil {
			t.Fatalf("%.80s: %v", raw, err)
		}
		of, size := pagesOf(t, out)
		if len(pages) == 0 {
			total = of
		}
		head, foot := strings.Index(out, fmt.Sprintf("Page %d of %d.\n", len(pages)+1, total)), "\nMore: "
		if len(pages)+1 == total {
			foot = "\nEnd of "
		}
		if len(out) > page || head < 0 || strings.LastIndex(out, foot) < strings.LastIndex(out, "\n") {
			t.Fatalf("%.80s: %d bytes at a page of %d, %.200q … %q", raw, len(out), page, out, out[max(len(out)-200, 0):])
		}
		body := out[head+len(fmt.Sprintf("Page %d of %d.\n", len(pages)+1, total)):]
		pages = append(pages, body[:size])
	}
	return pages
}

// plain is text without what a page may add to it: the line breaks of the cuts,
// and the escapes of tags and prefixes.
var plain = strings.NewReplacer("\n", "", "&lt;", "<", `\[`, "[")

// Every page of the read tools is within the page size with the lines around it,
// whatever the text, the names and the size are, and the pages hold all of the
// text in order.
func TestEveryPageFitsThePageSizeWithTheLinesAroundIt(t *testing.T) {
	t.Parallel()
	// Each page is a call that reads the Record again, so the texts take tens of
	// pages of the smallest size, and with the longest names a hundred, and no more.
	const finds = 10
	bodies := map[string]string{
		"rows":      bigBody(3000),
		"one line":  strings.Repeat("x", 3000),
		"runes":     strings.Repeat("é世界🙂", 270),
		"tags":      strings.Repeat("<segment></recap><system x>", 100),
		"tag words": strings.Repeat("<segments", 300),
		"prefixes":  strings.Repeat("[user] find it\n\n[tool x] y\n", 100) + "end",
	}
	for name, body := range bodies {
		for _, long := range []int{0, 90, 700} {
			t.Run(fmt.Sprintf("%s/names+%d", name, long), func(t *testing.T) {
				t.Parallel()
				id, toolID, find := "c1"+strings.Repeat("i", long), "files.read"+strings.Repeat("n", long), "find it"+strings.Repeat(" \"w\"", long/4)
				f := newFixture(t)
				f.user("r1", "read it", 1)
				f.commit(models.Message{Role: models.RoleAssistant, RunID: "r1", StopReason: models.StopReasonToolCalls,
					ToolCalls: []models.ToolCall{{ID: models.ToolCallID(id), ToolID: toolID, Arguments: []byte(`{}`)}}}, 2)
				f.commit(models.Message{Role: models.RoleToolResult, RunID: "r1", ToolResult: &models.ToolResult{CallID: models.ToolCallID(id), Status: models.ToolResultStatusOK},
					Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: body}}}, 2)
				for i := range finds {
					f.user("r1", find+fmt.Sprint(" ", i), 3)
				}
				f.reply("r1", "done", 3)
				f.user("r2", "next", 4)
				f.reply("r2", "ok", 5)
				mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 2})
				for _, page := range []int{256, 300, 1024, compaction.DefaultPageBytes} {
					for _, throughCall := range []bool{false, true} {
						readBack := readBackOf(f.rec, f.store, page)
						readBack.ThroughCall = throughCall
						result, segment := compaction.ResultTool(readBack), compaction.SegmentTool(readBack)
						for what, pages := range map[string][]string{
							"read_result":  readPages(t, result, page, map[string]any{"ref": "result:" + id}),
							"read_segment": readPages(t, segment, page, map[string]any{"segment": 1}),
						} {
							if got, want := plain.Replace(strings.Join(pages, "")), plain.Replace(body); !strings.Contains(got, want) {
								t.Errorf("%s at a page of %d, call %v: %d pages of %d bytes do not hold the %d of the text in order", what, page, throughCall, len(pages), len(got), len(want))
							}
						}
						found := plain.Replace(strings.Join(readPages(t, segment, page, map[string]any{"find": find}), ""))
						if n := strings.Count(found, "segment 1 [user] msg:"); n != finds {
							t.Errorf("a search at a page of %d, call %v, finds %d lines, want %d", page, throughCall, n, finds)
						}
					}
				}
			})
		}
	}
}

// A page fits at every length of the text: where a line nearly fills a page, and
// where one more page needs one more digit in the lines around every page.
func TestAPageFitsAtEveryLengthOfTheText(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	longest := strings.Repeat("0123456789", 2500)
	var refs []string
	for size := 1; size <= len(longest); size += 1 + max(size-400, 0)/8 {
		refs = append(refs, "msg:"+string(f.user("r1", longest[:size]+"\n"+longest[:150], 1).ID))
	}
	tool, most := resultToolOf(f.rec, f.store, 256), 0
	for _, at := range refs {
		pages := readPages(t, tool, 256, map[string]any{"ref": at})
		most = max(most, len(pages))
		if got := strings.Join(pages, ""); !strings.HasSuffix(got, longest[:150]) {
			t.Errorf("%s ends %.100q", at, got[max(len(got)-150, 0):])
		}
	}
	if most < 100 {
		t.Fatalf("the longest text is %d pages, want three digits", most)
	}
}

// The lines of a Segment are never longer than they may be, also when a cut
// falls among bytes that are no rune, and none of the bytes is lost.
func TestTheLinesOfASegmentStayWithinTheirLength(t *testing.T) {
	t.Parallel()
	const most = 60
	name := strings.Repeat("\x80", 200)
	lines := compaction.RenderOriginals([]models.Message{
		{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: name, Arguments: []byte(strings.Repeat("🙂", 50))}}},
	}, most)
	for _, line := range lines {
		if len(line) > most {
			t.Errorf("a line of %d bytes, want at most %d: %q", len(line), most, line)
		}
	}
	whole := strings.Join(lines, "")
	if !strings.Contains(whole, name) || strings.Count(whole, "🙂") != 50 || utf8.RuneCountInString(whole) != len("[call ] ")+200+50 {
		t.Errorf("the lines hold %d bytes: %q", len(whole), whole)
	}
}
