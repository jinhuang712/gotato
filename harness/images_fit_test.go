package harness

import (
	"context"
	"image"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// sees is a FakeModel that takes images up to the default limits.
type sees struct{ *testkit.FakeModel }

func (m sees) Config() models.ModelConfig {
	cfg := m.FakeModel.Config()
	cfg.Facts.Images = true
	return cfg
}

// screenshotTool answers with parts, as a browser of an MCP server does.
type screenshotTool struct {
	echoTool

	parts []models.ContentPart
}

func (t screenshotTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: t.parts}, nil
}

func imagePartOf(data []byte, mime string) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindImage, Data: data, MIMEType: mime}
}

// A picture that a server brings reaches the model within the limits of the
// model, as the picture of a file does, and one that no model reads is a line
// that says why.
func TestAPictureOfAServerIsFittedToTheModel(t *testing.T) {
	t.Parallel()
	page := picturetest.PNG(t, picturetest.Gradient(100, 9000))
	const call = "shot"
	model := testkit.NewFakeModel(testkit.ToolCalls(through(t, call, "web.echo", map[string]string{})), testkit.Text("done"))
	tool := screenshotTool{parts: []models.ContentPart{
		{Kind: models.ContentKindText, Text: "The page."},
		imagePartOf(page, picture.MIMEPNG),
		imagePartOf([]byte("<svg/>"), "image/svg+xml"),
	}}
	r, _ := mcpRig(t, map[string]*fakeServer{"web": newFakeServer(tool)}, withModel(sees{model}))
	r.completes(r.create(t.TempDir()).ID, contract.Prompt{Text: "look at the page"}, 1)
	last, _ := model.LastRequest()
	at := slices.IndexFunc(last.Messages, func(m models.Message) bool { return m.ToolResult != nil && m.ToolResult.CallID == call })
	if at < 0 {
		t.Fatalf("no result of the call: %+v", last.Messages)
	}
	parts := last.Messages[at].Parts
	if len(parts) != 3 || parts[0].Text != "The page." {
		t.Fatalf("the model is given %d parts", len(parts))
	}
	pic, err := picture.Of(parts[1].Data, picture.Sniff(parts[1].Data))
	if err != nil || image.Pt(pic.Width, pic.Height) != image.Pt(17, 1568) {
		t.Errorf("the picture is %d×%d, %v, want it within 1568 pixels", pic.Width, pic.Height, err)
	}
	const want = "[image not shown: it is not a PNG, JPEG, GIF or WebP]"
	if parts[2].Kind != models.ContentKindText || parts[2].Text != want {
		t.Errorf("the other picture is %s %q, want %q", parts[2].Kind, parts[2].Text, want)
	}
}

// Pictures that pass the room of one Message together by a little all reach the
// model: the small ones as they are, and a large one in what they leave.
func TestALargePictureLosesNoRoomToSmallOnes(t *testing.T) {
	t.Parallel()
	const room = 750_000
	large, icon := picturetest.PNG(t, picturetest.Noise(490, 500)), picturetest.PNG(t, picturetest.Noise(80, 60))
	parts := []models.ContentPart{imagePartOf(large, picture.MIMEPNG)}
	for range 10 {
		parts = append(parts, imagePartOf(icon, picture.MIMEPNG))
	}
	got, err := fittedPictures{limits: picture.Limits{Edge: 1568, Pixels: 1_150_000, Bytes: room}}.After(t.Context(), models.ToolResult{Content: parts})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range got.Content[1:] {
		if !slices.Equal(p.Data, icon) {
			t.Errorf("icon %d became %d bytes of %s %q", i, len(p.Data), p.Kind, p.Text)
		}
	}
	first := got.Content[0]
	pic, err := picture.Of(first.Data, picture.Sniff(first.Data))
	if err != nil || image.Pt(pic.Width, pic.Height) != image.Pt(490, 500) {
		t.Errorf("the large picture is %d×%d, %v %q, want it whole", pic.Width, pic.Height, err, first.Text)
	}
}

// Many pictures in one result reach the model smaller, and none is dropped.
func TestManyPicturesOfAResultAreAllSeen(t *testing.T) {
	t.Parallel()
	const room = 330_000
	photo := picturetest.PNG(t, picturetest.Noise(300, 400))
	var parts []models.ContentPart
	for range 12 {
		parts = append(parts, imagePartOf(photo, picture.MIMEPNG))
	}
	got, err := fittedPictures{limits: picture.Limits{Edge: 1568, Pixels: 1_150_000, Bytes: room}}.After(t.Context(), models.ToolResult{Content: parts})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, p := range got.Content {
		total += len(p.Data)
		if p.Kind != models.ContentKindImage {
			t.Errorf("picture %d became %q", i, p.Text)
		}
	}
	if total > room {
		t.Errorf("the pictures take %d bytes together, more than %d", total, room)
	}
}

// The pictures of one result fit one Message together, and those of view, which
// do already, stay byte for byte.
func TestThePicturesOfAResultFitOneMessage(t *testing.T) {
	t.Parallel()
	fit := fittedPictures{limits: picture.LimitsOf(0, 0)}
	loud := picturetest.PNG(t, picturetest.Noise(900, 700))
	var parts []models.ContentPart
	for range 4 {
		parts = append(parts, imagePartOf(loud, picture.MIMEPNG))
	}
	got, err := fit.After(t.Context(), models.ToolResult{Content: parts})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, p := range got.Content {
		total += len(p.Data)
		if p.Kind != models.ContentKindImage {
			t.Errorf("a picture became %q", p.Text)
		}
	}
	if total > picture.MaxResultBytes {
		t.Errorf("the pictures take %d bytes together, more than %d", total, picture.MaxResultBytes)
	}
	small := picturetest.PNG(t, picturetest.Gradient(300, 200))
	both := []models.ContentPart{imagePartOf(loud, picture.MIMEPNG), imagePartOf(small, picture.MIMEPNG)}
	got, err = fit.After(t.Context(), models.ToolResult{Content: slices.Clone(both)})
	if err != nil || !slices.Equal(got.Content[0].Data, loud) || !slices.Equal(got.Content[1].Data, small) {
		t.Errorf("pictures that fit were changed (%v)", err)
	}
}
