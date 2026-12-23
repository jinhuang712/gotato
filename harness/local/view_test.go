package local_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// factModel is a fake model that states facts.
type factModel struct {
	*testkit.FakeModel

	facts models.ModelFacts
}

// Config states the model's facts.
func (m factModel) Config() models.ModelConfig { return models.ModelConfig{Facts: m.facts} }

// toolIDs are the IDs of the tools of a request.
func toolIDs(r models.ModelRequest) []string {
	ids := make([]string, len(r.Tools))
	for i, spec := range r.Tools {
		ids[i] = spec.ID
	}
	return ids
}

// A model that takes no images is offered view, which tells it what the file
// is and that it cannot see it, and sends no image.
func TestAModelWithoutImagesIsToldItCannotSee(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolView, contract.ViewArgs{Path: "wide.png"})),
		testkit.Text("I cannot see it"),
	)
	cfg, workspace := desk(t, factModel{FakeModel: model})
	writePNG(t, filepath.Join(workspace, "wide.png"), 200, 100)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "look at wide.png", model, 2)
	if ids := toolIDs(model.Requests()[0]); !slices.Contains(ids, contract.ToolView) || !slices.Contains(ids, contract.ToolRead) {
		t.Fatalf("tools = %v, want read and view", ids)
	}
	result := viewResult(t, model.Requests()[1])
	want := "wide.png: PNG, 200×100 pixels.\nNot shown: this model takes no images. Tell the person that you cannot see it."
	if len(result) != 1 || result[0].Text != want {
		t.Fatalf("view answered %+v, want the one text %q", result, want)
	}
}

// A model that takes images is offered view, held to its own limits: an
// image past its longest edge reaches it shrunk to that edge.
func TestAModelWithImagesViewsWithinItsLimits(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolView, contract.ViewArgs{Path: "wide.png"})),
		testkit.Text("seen"),
	)
	facts := models.ModelFacts{Images: true, ImageEdgePixels: 40, ImagePixels: 10_000}
	cfg, workspace := desk(t, factModel{FakeModel: model, facts: facts})
	writePNG(t, filepath.Join(workspace, "wide.png"), 200, 100)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "look at wide.png", model, 2)
	requests := model.Requests()
	if ids := toolIDs(requests[0]); !slices.Contains(ids, contract.ToolView) {
		t.Fatalf("tools = %v, want view", ids)
	}
	part := lastImage(t, requests[1])
	config, err := png.DecodeConfig(bytes.NewReader(part.Data))
	if err != nil || config.Width != 40 || config.Height != 20 {
		t.Fatalf("the image reached the model as %d×%d (%v), want 40×20", config.Width, config.Height, err)
	}
}

// TestAViewedImageOfManyBytesReachesTheModel checks that view encodes a PNG
// over its byte limit as a JPEG and the runtime keeps the result.
func TestAViewedImageOfManyBytesReachesTheModel(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolView, contract.ViewArgs{Path: "photo.png"})),
		testkit.Text("seen"),
	)
	facts := models.ModelFacts{Images: true, ImageEdgePixels: 2576, ImagePixels: 3_750_000}
	cfg, workspace := desk(t, factModel{FakeModel: model, facts: facts})
	// Opaque random pixels take about 3 bytes each in a PNG: 3.6 MB here.
	const width, height = 1200, 1000
	noise := image.NewNRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range noise.Pix {
		noise.Pix[i] = uint8(rng.Uint32())
	}
	for i := 3; i < len(noise.Pix); i += 4 {
		noise.Pix[i] = 255 // opaque
	}
	var stored bytes.Buffer
	if err := png.Encode(&stored, noise); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "photo.png"), stored.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "look at photo.png", model, 2)
	part := lastImage(t, model.Requests()[1])
	config, err := jpeg.DecodeConfig(bytes.NewReader(part.Data))
	if err != nil || config.Width != width || config.Height != height || len(part.Data) >= stored.Len() {
		t.Fatalf("a PNG of %d bytes reached the model as %d bytes, %d×%d (%v); want a smaller JPEG of %d×%d",
			stored.Len(), len(part.Data), config.Width, config.Height, err, width, height)
	}
}

// statedModel is a fake model whose facts are read each time they are asked
// for, as those of a model of the person's files are.
type statedModel struct {
	*testkit.FakeModel

	facts func() models.ModelFacts
}

// Config states the model's facts as they stand.
func (m statedModel) Config() models.ModelConfig { return models.ModelConfig{Facts: m.facts()} }

// A fact stated for a model while the Daemon runs counts at the Session's
// next Run: once the model is said to take images, view shows it the image,
// where it told the model before that it cannot see.
func TestAFactStatedBetweenRunsChangesTheToolsOfTheNextRun(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolView, contract.ViewArgs{Path: "wide.png"})),
		testkit.Text("I cannot see it"),
		testkit.ToolCalls(call(t, "call-2", contract.ToolView, contract.ViewArgs{Path: "wide.png"})),
		testkit.Text("a wide image"),
	)
	var takesImages atomic.Bool
	cfg, workspace := desk(t, statedModel{FakeModel: model, facts: func() models.ModelFacts {
		return models.ModelFacts{Images: takesImages.Load()}
	}})
	writePNG(t, filepath.Join(workspace, "wide.png"), 20, 10)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "look at wide.png", model, 2)
	takesImages.Store(true)
	s.run(session.ID, "look again", model, 4)
	if part := lastImage(t, model.Requests()[3]); len(part.Data) == 0 {
		t.Fatal("the model that now takes images got the image back empty")
	}
}

// After a change to a model that takes no images, an image a view left in the
// Context reaches that model as one line with the image's path, the same in
// every request, and a model that takes images sees the image again.
func TestAChangeOfModelTurnsImagesIntoLines(t *testing.T) {
	t.Parallel()
	const seeing, blind = "anthropic/claude-haiku-5-5", "anthropic/claude-sonnet-5-5"
	sees := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolView, contract.ViewArgs{Path: "wide.png"})),
		testkit.Text("seen"),
		testkit.Text("seen again"),
	)
	reads := testkit.NewFakeModel(testkit.Text("first"), testkit.Text("second"), testkit.Text("hello"))
	cfg, workspace := desk(t, nil)
	cfg.NewModel = func(model, _ string) (models.Model, error) {
		if model == blind {
			return factModel{FakeModel: reads}, nil
		}
		return factModel{FakeModel: sees, facts: models.ModelFacts{Images: true}}, nil
	}
	writePNG(t, filepath.Join(workspace, "wide.png"), 20, 10)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	prompt := func(text, model string, on *testkit.FakeModel, calls int) {
		t.Helper()
		if err := s.client.Prompt(context.Background(), session.ID, contract.Prompt{Text: text, Model: model}); err != nil {
			t.Fatalf("Prompt %q: %v", text, err)
		}
		testkit.Eventually(t, text, func() bool { return on.Calls() >= calls && s.local.Leases().Runs == 0 })
	}
	prompt("look at wide.png", seeing, sees, 2)
	prompt("what was it?", blind, reads, 1)
	prompt("and its size?", blind, reads, 2)
	prompt("look again", seeing, sees, 3)

	line := "[image: " + filepath.Join(workspace, "wide.png") + ", not shown: this model takes no images]"
	first, second := reads.Requests()[0], reads.Requests()[1]
	for i, r := range []models.ModelRequest{first, second} {
		result := viewResult(t, r)
		if len(result) != 2 || result[1].Kind != models.ContentKindText || result[1].Text != line {
			t.Fatalf("request %d to the model without images carries %+v, want the view's text and the line %q", i+1, result, line)
		}
	}
	if !slices.Contains(toolIDs(first), contract.ToolView) {
		t.Fatalf("the model without images is not offered view: %v", toolIDs(first))
	}
	if part := lastImage(t, sees.Requests()[2]); len(part.Data) == 0 {
		t.Fatal("the model that takes images got the image back empty")
	}
	// Each change of model is told once, in a notice the Record keeps, and a
	// Session that never ran on another model is told nothing.
	for i, want := range map[*models.ModelRequest]int{&sees.Requests()[0]: 0, &first: 1, &second: 1, &sees.Requests()[2]: 2} {
		if got := modelChanges(*i); got != want {
			t.Errorf("a request holds %d notices of a change of model, want %d", got, want)
		}
	}
	other, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := s.client.Prompt(context.Background(), other.ID, contract.Prompt{Text: "hello", Model: blind}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	testkit.Eventually(t, "the first prompt of a new Session", func() bool { return reads.Calls() >= 3 && s.local.Leases().Runs == 0 })
	if got := modelChanges(reads.Requests()[2]); got != 0 {
		t.Errorf("a Session whose first prompt names a model holds %d notices of a change of model, want 0", got)
	}
}

// modelChanges counts the notices of a change of model in a request.
func modelChanges(r models.ModelRequest) int {
	n := 0
	for _, m := range r.Messages {
		if m.Role == models.RoleNotice && strings.HasPrefix(models.TextOf(m), "<system:model_changed>") {
			n++
		}
	}
	return n
}

// viewResult returns the content of the first Tool Result of a request.
func viewResult(t *testing.T, r models.ModelRequest) []models.ContentPart {
	t.Helper()
	for _, m := range r.Messages {
		if m.ToolResult != nil {
			return m.Parts
		}
	}
	t.Fatal("the request carries no Tool Result")
	return nil
}

// lastImage returns the last image part of a request's Messages.
func lastImage(t *testing.T, r models.ModelRequest) models.ContentPart {
	t.Helper()
	for _, m := range slices.Backward(r.Messages) {
		if m.ToolResult == nil {
			continue
		}
		for _, part := range m.Parts {
			if part.Kind == models.ContentKindImage {
				return part
			}
		}
	}
	t.Fatal("the request carries no image")
	return models.ContentPart{}
}

// writePNG writes a width×height PNG to path.
func writePNG(t *testing.T, path string, width, height int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
