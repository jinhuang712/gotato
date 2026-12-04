package local_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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

// A model that takes no images is offered no view.
func TestAModelWithoutImagesHasNoView(t *testing.T) {
	model := testkit.NewFakeModel(testkit.Text("ok"))
	cfg, workspace := desk(t, factModel{FakeModel: model})
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "look", model, 1)
	if ids := toolIDs(model.Requests()[0]); slices.Contains(ids, contract.ToolView) || !slices.Contains(ids, contract.ToolRead) {
		t.Fatalf("tools = %v, want read and no view", ids)
	}
}

// A model that takes images is offered view, held to its own limits: an
// image past its longest edge reaches it shrunk to that edge.
func TestAModelWithImagesViewsWithinItsLimits(t *testing.T) {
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

// After a change to a model that takes no images, an image a view left in the
// Context reaches that model as one line with the image's path, the same in
// every request, and a model that takes images sees the image again.
func TestAChangeOfModelTurnsImagesIntoLines(t *testing.T) {
	const seeing, blind = "anthropic/claude-haiku-5-5", "anthropic/claude-sonnet-5-5"
	sees := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolView, contract.ViewArgs{Path: "wide.png"})),
		testkit.Text("seen"),
		testkit.Text("seen again"),
	)
	reads := testkit.NewFakeModel(testkit.Text("first"), testkit.Text("second"))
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
		eventually(t, text, func() bool { return on.Calls() >= calls && s.local.Leases().Runs == 0 })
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
	if slices.Contains(toolIDs(first), contract.ToolView) {
		t.Fatalf("the model without images is offered view: %v", toolIDs(first))
	}
	if part := lastImage(t, sees.Requests()[2]); len(part.Data) == 0 {
		t.Fatal("the model that takes images got the image back empty")
	}
}

// viewResult returns the content of the first Tool Result of a request.
func viewResult(t *testing.T, r models.ModelRequest) []models.ContentPart {
	t.Helper()
	for _, m := range r.Messages {
		if m.ToolResult != nil {
			return m.ToolResult.Content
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
		for _, part := range m.ToolResult.Content {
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
