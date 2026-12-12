package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A result longer than editorLines shows its first lines, numbered from the
// first line read, and counts the rest; any other call numbers from 1.
func TestAnEditorViewShowsTheFirstLinesAndCountsTheRest(t *testing.T) {
	read := &timeline.ToolCall{ToolID: contract.ToolRead, Summary: "chat.go", Metadata: map[string]string{contract.MetaLines: "41-60"}}
	view := editorViewOf(read, strings.Repeat("x\n", 19)+"x")
	if len(view.lines) != editorLines || view.more != 20-editorLines || !strings.HasPrefix(view.numbers, "41\n") || view.lang == nil {
		t.Errorf("read: %d lines, %d more, numbers %q, lang %v", len(view.lines), view.more, view.numbers, view.lang)
	}
	bash := &timeline.ToolCall{ToolID: contract.ToolBash, Args: []byte(`{"command":"make test"}`)}
	view = editorViewOf(bash, "ok")
	if view.header != "$ make test" || view.numbers != "1" || view.more != 0 || view.lang != nil {
		t.Errorf("bash: %+v", view)
	}
}

// An unfolded call colors the code of the file it read in either
// appearance, and shows its first lines.
func TestAnUnfoldedCallColorsTheCodeOfAFile(t *testing.T) {
	for _, look := range []struct {
		name string
		opts ui.TesterOptions
	}{{"light", ui.TesterOptions{}}, {"dark", ui.TesterOptions{Dark: true}}} {
		a, _ := conversationOf(sampleEventsOf(t, recapScripts(t), longReadTools()), nil)
		setDetail(a, detailVerbose)
		tt := detailTester(t, a, look.opts)
		if _, ok := tt.Find("12 more lines"); !ok {
			t.Errorf("%s: the read does not count the lines it leaves out", look.name)
		}
		sheetShot(t, tt, "code-"+look.name)
	}
}
