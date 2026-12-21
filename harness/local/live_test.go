package local_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
)

// The live test runs against the real provider only when liveEnv is set, with
// the key the person's key file holds under liveKeyVariable.
const (
	liveEnv         = "GOTATO_LIVE"
	liveKeyVariable = "ANTHROPIC_API_KEY"
	liveWait        = 3 * time.Minute
	// liveSeeing takes images by the catalog; liveModels states that
	// liveBlind takes text alone, as a team's configuration can.
	liveSeeing = "anthropic/claude-haiku-5-5"
	liveBlind  = "anthropic/claude-sonnet-5-5"
	liveModels = `{"default": {"model": "` + liveSeeing + `"},
		"providers": {"anthropic": {"models": {"claude-sonnet-5-5": {"inputs": ["text"]}}}}}`
)

// One conversation views an image on a model that takes images, goes on with
// a model that takes text alone, and comes back: the provider accepts each
// request, the second request to the model without images reads the first
// from the cache, and the first model sees the image again.
func TestLiveChangeOfModel(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	global, workspace := t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	write(t, filepath.Join(global, contract.ModelsFile), liveModels)
	writeHalves(t, filepath.Join(workspace, "flag.png"))
	s := start(t, local.Config{DataDir: t.TempDir(), GlobalDir: global, Version: "live"})
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	steps := []struct {
		model, text string
		images      bool
	}{
		{liveSeeing, "View flag.png and name the color of its left half and of its right half.", true},
		{liveBlind, "Which two colors were named? Then say whether an image is shown to you, in one line.", false},
		{liveBlind, "Say the word done.", false},
		{liveSeeing, "Look at the image above again, without a tool: which half is red?", true},
	}
	for i, step := range steps {
		if err := s.client.Prompt(context.Background(), session.ID, contract.Prompt{Text: step.text, Model: step.model}); err != nil {
			t.Fatalf("Prompt %d: %v", i+1, err)
		}
		request := s.settled(session.ID, i+1)
		if got := countImages(request) > 0; got != step.images {
			t.Errorf("prompt %d on %s: images in its Context = %v, want %v", i+1, step.model, got, step.images)
		}
	}
	runs := s.runs(session.ID, len(steps))
	for i, run := range runs {
		t.Logf("prompt %d on %s: %s, input %d, cache read %d: %s", i+1, steps[i].model, run.status,
			run.last.Usage.InputTokens, run.last.Usage.CacheReadTokens, strings.Join(strings.Fields(models.TextOf(run.last)), " "))
		if run.status != core.RunStatusCompleted {
			t.Errorf("prompt %d on %s ended %s", i+1, steps[i].model, run.status)
		}
	}
	if runs[2].last.Usage.CacheReadTokens == 0 {
		t.Errorf("the second request to the model without images read nothing from the cache: %+v", runs[2].last.Usage)
	}
}

// liveRun is how one Run of the live test ended, and its last reply.
type liveRun struct {
	status core.RunStatus
	last   models.Message
}

// runs reads the Session's stored Events until n Runs have ended.
func (s *served) runs(session string, n int) []liveRun {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveWait)
	defer cancel()
	stream, err := s.client.Stream(ctx, session, client.Position{})
	if err != nil {
		s.t.Fatalf("Stream: %v", err)
	}
	defer func() { _ = stream.Close() }()
	var out []liveRun
	var last models.Message
	for len(out) < n {
		event, err := stream.Next(ctx)
		if err != nil {
			s.t.Fatalf("after %d Runs: %v", len(out), err)
		}
		switch e := event.(type) {
		case core.ReplyEnded:
			last = e.Message
		case core.RunEnded:
			out = append(out, liveRun{status: e.Status, last: last})
		}
	}
	return out
}

// settled waits until the Session holds answers final replies and no Run is
// left, and returns the request its next Turn would send.
func (s *served) settled(session string, answers int) models.ModelRequest {
	s.t.Helper()
	deadline := time.Now().Add(liveWait)
	for {
		report, err := s.client.Context(context.Background(), session)
		if err != nil {
			s.t.Fatalf("Context: %v", err)
		}
		final := 0
		for _, m := range report.Request.Messages {
			if m.Role == models.RoleAssistant && len(m.ToolCalls) == 0 {
				final++
			}
		}
		if final >= answers && s.local.Leases().Runs == 0 {
			return report.Request
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("after %s: %d final replies, want %d", liveWait, final, answers)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// countImages counts the image parts of a request's Tool Results.
func countImages(r models.ModelRequest) int {
	n := 0
	for _, m := range r.Messages {
		if m.ToolResult == nil {
			continue
		}
		for _, part := range m.Parts {
			if part.Kind == models.ContentKindImage {
				n++
			}
		}
	}
	return n
}

// liveKey is the key of the person's key file, or of the environment.
func liveKey(t *testing.T) string {
	t.Helper()
	if key := os.Getenv(liveKeyVariable); key != "" {
		return key
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(local.DirsOf(home).Global, contract.KeyFile))
	if err != nil {
		t.Fatalf("no key for the live test: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		name, value, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "export "), "=")
		if ok && strings.TrimSpace(name) == liveKeyVariable {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	t.Fatalf("no %s for the live test", liveKeyVariable)
	return ""
}

// writeHalves writes a PNG whose left half is red and right half blue.
func writeHalves(t *testing.T, path string) {
	t.Helper()
	const width, height = 600, 300
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			c := color.RGBA{R: 220, G: 30, B: 30, A: 255}
			if x >= width/2 {
				c = color.RGBA{R: 30, G: 60, B: 220, A: 255}
			}
			img.SetRGBA(x, y, c)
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
