package window

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// sampleRecaps are the tool call recaps the sample's model writes, by call.
var sampleRecaps = map[string]string{
	"c2": "Read the chat view",
	"c4": "Move the session state out of the view",
	"c6": "Run the window tests and the linter",
}

// longRead is the start of chat.go as the sample's read returns it: 20
// lines, more than an unfolded call shows.
const longRead = `package window

import (
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// Chat is the conversation view: it reads the Session's Events and draws
// them, and holds the state of the list while a reply streams.
type Chat struct {
	session *timeline.State
	rows    []row
	pinned  bool
}

// View draws the conversation.
func (c *Chat) View(x *ui.Context) {
	ui.Column(x).Fill().Children(c.rows)
}`

// longReadTools are the sample's tools with a read that returns longRead.
func longReadTools() []models.Tool {
	tools := sampleTools()
	tools[1] = fact(contract.ToolRead, longRead, map[string]string{
		contract.MetaPath: "/Users/sam/dev/gotato/apps/desktop/window/chat.go", contract.MetaLines: "1-20"})
	return tools
}

// recapScripts are the sample's turns with the tool call recaps of
// sampleRecaps in its calls.
func recapScripts(t *testing.T) []testkit.Script {
	t.Helper()
	scripts := sampleScripts(t)
	for _, script := range scripts {
		for _, e := range script {
			recap, ok := "", e.ToolCall != nil
			if ok {
				recap, ok = sampleRecaps[string(e.ToolCall.ID)]
			}
			if !ok {
				continue
			}
			var args map[string]any
			if err := json.Unmarshal(e.ToolCall.Arguments, &args); err != nil {
				t.Fatal(err)
			}
			args["tool_call_recap"] = recap
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			e.ToolCall.Arguments = raw
		}
	}
	return scripts
}

// The brief level shows a call's tool call recap in the place of its target,
// the default level shows both, and the verbose level shows the recap with
// the call unfolded under its whole command and counts the lines it leaves
// out.
func TestADetailLevelSaysHowMuchOfACallShows(t *testing.T) {
	for _, level := range []struct {
		name           string
		detail         detailLevel
		target, editor bool
	}{{"brief", detailBrief, false, false}, {"default", detailDefault, true, false}, {"verbose", detailVerbose, false, true}} {
		a, _ := conversationOf(sampleEventsOf(t, recapScripts(t), longReadTools()), nil)
		setDetail(a, level.detail)
		tt := detailTester(t, a, ui.TesterOptions{})
		if _, ok := tt.Find(sampleRecaps["c6"]); !ok {
			t.Errorf("%s: the recap %q does not show: %q", level.name, sampleRecaps["c6"], tt.Texts())
		}
		if _, ok := tt.Find(sampleCommand); ok != level.target {
			t.Errorf("%s: the command shows %v, want %v", level.name, ok, level.target)
		}
		if _, ok := tt.Find("$ " + sampleCommand); ok != level.editor {
			t.Errorf("%s: the whole command heads the unfolded call: %v", level.name, ok)
		}
		if _, ok := tt.Find("12 more lines"); ok != level.editor {
			t.Errorf("%s: the file read counts the lines it does not show: %v", level.name, ok)
		}
		sheetShot(t, tt, "detail-"+level.name)
	}
}

// setDetail chooses the detail level, as the Appearance page does.
func setDetail(a *App, level detailLevel) {
	p := a.prefs.Peek()
	p.Detail = details[level]
	a.prefs.Set(p)
}

// sheetHeight is the height in DIPs of the windows the detail levels are
// drawn in: tall enough for the reply to show under unfolded calls.
const sheetHeight = 1100

// detailTester draws a's conversation with its work unfolded, in a window as
// tall as sheetHeight.
func detailTester(t *testing.T, a *App, opts ui.TesterOptions) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(a.View, snapWidth, sheetHeight, opts)
	tt.SetScale(snapScale)
	settle(tt)
	if err := tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Frame()
	return tt
}

// sheetShot writes, when snapshotDir is set, the window with the tool calls
// ringed as name.png, and the ringed part alone as name-crop.png.
func sheetShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv(snapshotDir)
	if dir == "" {
		return
	}
	first, ok := tt.Find(sampleRecaps["c2"])
	reply, ok2 := tt.Find("The window now only draws. Session state moved to session.go, and chat.go went from 310 lines to 192.")
	if !ok || !ok2 {
		t.Fatalf("no tool line or reply to ring: %q", tt.Texts())
	}
	ring := image.Rect(int(reply.X-14)*snapScale, int(first.Y-10)*snapScale, int(reply.X+reply.W+14)*snapScale, int(reply.Y-6)*snapScale)
	ringShot(t, tt, filepath.Join(dir, name), ring)
}

// ringShot writes the window with ring, in pixels, drawn red as path.png, and
// the ringed part alone as path-crop.png.
func ringShot(t *testing.T, tt *ui.Tester, path string, ring image.Rectangle) {
	t.Helper()
	img := image.NewRGBA(tt.Image().Bounds())
	draw.Draw(img, img.Bounds(), tt.Image(), image.Point{}, draw.Src)
	writePNG(t, path+"-crop.png", img.SubImage(ring.Inset(-8*snapScale)))
	red := image.NewUniform(color.RGBA{0xE5, 0x48, 0x4D, 0xFF})
	for _, edge := range []image.Rectangle{
		{ring.Min, image.Pt(ring.Max.X, ring.Min.Y+6)}, {image.Pt(ring.Min.X, ring.Max.Y-6), ring.Max},
		{ring.Min, image.Pt(ring.Min.X+6, ring.Max.Y)}, {image.Pt(ring.Max.X-6, ring.Min.Y), ring.Max},
	} {
		draw.Draw(img, edge, red, image.Point{}, draw.Src)
	}
	writePNG(t, path+".png", img)
}

// writePNG writes img to path.
func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
