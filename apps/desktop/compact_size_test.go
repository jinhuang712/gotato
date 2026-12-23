package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// How much work the test makes: in each of sizeSessions conversations,
// sizeTasks tasks that each read sizeReads files and end past a size of
// smallSize, so the conversation is compacted after each.
const (
	sizeModel    = "anthropic/claude-opus-5-5"
	sizeSessions = 2
	sizeTasks    = 12
	sizeReads    = 22
	smallSize    = 40_000
	sizeTask     = "Read the files"
)

// readerModel reads a file a request, sizeReads of them for each task: first
// one it has read before, and then new ones. It counts what it is sent.
type readerModel struct{ *testkit.FuncModel }

func newReaderModel(t *testing.T) readerModel {
	t.Helper()
	return readerModel{testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		bytes, read, task := 0, 0, ""
		for _, m := range request.Messages {
			text := models.TextOf(m)
			switch m.Role {
			case models.RoleUser:
				read, task = 0, text
			case models.RoleToolResult:
				read++
			}
			bytes += len(text)
		}
		reply := testkit.Text("Done.")
		if _, number, ok := strings.Cut(task, sizeTask+" "); ok && read < sizeReads {
			name := fmt.Sprintf("part%s-%d.txt", strings.Fields(number)[0], read)
			if read == 0 {
				name = "notes.txt"
			}
			reply = testkit.ToolCalls(toolCall(t, fmt.Sprintf("c%d", time.Now().UnixNano()), contract.ToolRead, contract.ReadArgs{Path: name}))
		}
		const bytesPerToken = 4
		usage := models.Usage{InputTokens: uint64(bytes / bytesPerToken), OutputTokens: 100}
		return append(testkit.Script{{Kind: models.ModelEventKindUsage, Usage: usage}}, reply...), nil
	})}
}

// Config states the window and the cache of a large model.
func (readerModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(1_000_000), CacheRetention: time.Hour}}
}

// work has the model do the tasks of one conversation.
func work(t *testing.T, c *client.Client, d desk) {
	t.Helper()
	session, err := c.NewSession(t.Context(), contract.NewSession{Workspace: d.workspace})
	if err != nil {
		t.Fatal(err)
	}
	for i := range sizeTasks {
		if err := c.Prompt(t.Context(), session.ID, contract.Prompt{Text: fmt.Sprintf("%s %d", sizeTask, i)}); err != nil {
			t.Fatal(err)
		}
		atRest(t, c)
	}
}

// atRest waits until no conversation runs.
func atRest(t *testing.T, c *client.Client) {
	t.Helper()
	for deadline := time.Now().Add(e2eWait); ; time.Sleep(time.Millisecond) {
		sessions, err := c.Sessions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(sessions, func(s contract.SessionInfo) bool { return s.Running }) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a conversation still runs")
		}
	}
}

// writeParts writes the files the conversations read, sizeReads for each task.
func writeParts(t *testing.T, d desk) {
	t.Helper()
	for i := range sizeTasks {
		for n := range sizeReads {
			text := strings.Repeat(strings.Repeat("word ", 16)+"\n", 100)
			if err := os.WriteFile(filepath.Join(d.workspace, fmt.Sprintf("part%d-%d.txt", i, n)), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// statedSizes are the sizes the models file of the configuration states.
func statedSizes(t *testing.T, global string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(global, contract.ModelsFile))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Sizes map[string]int `json:"soft_ceiling_tokens"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(file.Sizes)
}

// Once a person's conversations have been compacted often enough, the window
// suggests the size that would have served them better, worked out from the Events
// of real Runs. Taking it writes it to the models file, and Settings gives the
// default back.
func TestTheWindowSuggestsASizeFromRealWork(t *testing.T) {
	d := newDesk(t)
	writeParts(t, d)
	model, global := newReaderModel(t), configure(t, d, "ANTHROPIC_API_KEY=test-key\n")
	// The Sessions stay in memory, where this many requests take a second.
	c, stop := serveDaemon(t, d, local.Config{GlobalDir: global, Version: "test", NewModel: func(string, string) (models.Model, error) { return model, nil }})
	defer stop()
	if err := c.SetDefault(t.Context(), sizeModel); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSoftCeiling(t.Context(), contract.SetSoftCeiling{Model: sizeModel, Tokens: smallSize}); err != nil {
		t.Fatal(err)
	}
	for range sizeSessions {
		work(t, c, d)
	}
	if err := c.SetSoftCeiling(t.Context(), contract.SetSoftCeiling{Model: sizeModel}); err != nil {
		t.Fatal(err)
	}

	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Opus 5.5")
	v.tt.Type("Hello")
	v.tt.Key(0, ui.KeyEnter)
	v.until("Done.", "Compact Claude Opus 5.5 at 200k instead of 400k?")

	if err := v.tt.Click("Use 200k"); err != nil {
		t.Fatal(err)
	}
	v.app.ToggleSettings()
	v.tt.Frame()
	// Once taken, the size is stated in Opus's row and no longer suggested.
	v.until("Claude Opus 5.5", "200k")
	v.untilGone("Use 200k: cost")
	if got := statedSizes(t, global); got != "map["+sizeModel+":200000]" {
		t.Errorf("the models file states %s", got)
	}
	// An empty box gives the model its default back.
	if err := v.tt.Hover("Claude Opus 5.5"); err != nil {
		t.Fatal(err)
	}
	v.tt.Frame()
	v.click("Compacted past, for Claude Opus 5.5")
	v.tt.Key(ui.Cmd, ui.KeyA)
	v.tt.Key(0, ui.KeyBackspace)
	v.tt.Key(0, ui.KeyEnter)
	v.tt.Frame()
	v.until("Use 200k: cost")
	if got := statedSizes(t, global); got != "map[]" {
		t.Errorf("the models file still states %s", got)
	}
}
