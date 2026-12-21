package local_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
)

// A person hands over two images and a text file in one sentence, the images
// with no path of their own: the model opens each, tells them apart by their
// marks, and still finds the first by its number two messages later.
func TestLiveAttachments(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	global, workspace, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	s := start(t, local.Config{DataDir: t.TempDir(), GlobalDir: global, Version: "live"})
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	writeHalves(t, filepath.Join(elsewhere, "halves.png"))
	halves, err := os.ReadFile(filepath.Join(elsewhere, "halves.png"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(elsewhere, "note.txt"), "The word is walnut.\n")
	steps := []struct {
		prompt contract.Prompt
		want   []string
	}{
		{contract.Prompt{Text: "Which half of [Image #1] is red, left or right? What color is [Image #2]? Which word does [File #3] give? One line.", Attachments: []contract.Attachment{
			{Label: "Image #1", Data: halves}, {Label: "Image #2", Data: greenPNG(t)}, {Label: "File #3", Path: filepath.Join(elsewhere, "note.txt")},
		}}, []string{"left", "green", "walnut"}},
		{contract.Prompt{Text: "Say the word done."}, []string{"done"}},
		{contract.Prompt{Text: "What was the file path of image 1? Answer with the path alone."}, []string{"attachments/" + session.ID}},
	}
	for i, step := range steps {
		step.prompt.Model = liveSeeing
		if err := s.client.Prompt(context.Background(), session.ID, step.prompt); err != nil {
			t.Fatalf("Prompt %d: %v", i+1, err)
		}
		request := s.settled(session.ID, i+1)
		if got := countImages(request); got < 2 {
			t.Errorf("after prompt %d the Context holds %d images, want both", i+1, got)
		}
		run := s.runs(session.ID, i+1)[i]
		reply := strings.Join(strings.Fields(models.TextOf(run.last)), " ")
		t.Logf("prompt %d: %s, input %d: %s", i+1, run.status, run.last.Usage.InputTokens, reply)
		for _, want := range step.want {
			if run.status != core.RunStatusCompleted || !strings.Contains(strings.ToLower(reply), strings.ToLower(want)) {
				t.Errorf("prompt %d was answered %q, want it to say %q", i+1, reply, want)
			}
		}
	}
}

// greenPNG is a PNG of one green.
func greenPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{G: 180, A: 255}), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
