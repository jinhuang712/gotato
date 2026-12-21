package local_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
)

// A compaction of a real conversation, with the work of a real model after it,
// counts towards a suggested soft ceiling.
func TestLiveACompactionCountsTowardsASuggestion(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	// Each file names the next, so the model reads one a request.
	const files = 22
	global, workspace := t.TempDir(), t.TempDir()
	for i := range files {
		next := fmt.Sprintf("Go on with step%d.txt.\n", i+1)
		if i == files-1 {
			next = "This is the last one. The word is walnut.\n"
		}
		write(t, filepath.Join(workspace, fmt.Sprintf("step%d.txt", i)), next)
	}
	write(t, filepath.Join(global, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	s := start(t, local.Config{DataDir: t.TempDir(), GlobalDir: global, Version: "live"})
	defer s.close()
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	for i, text := range []string{
		"Here is filler to ignore. Say ok, and nothing else.\n" + strings.Repeat("All work and no play makes a dull log line. ", 2500),
		"Say ok again, and nothing else.",
		"Read step0.txt with your read tool and follow the files one after another to the last. Then say the word it holds.",
	} {
		if err := s.client.Prompt(t.Context(), session.ID, contract.Prompt{Model: liveSeeing, Text: text}); err != nil {
			t.Fatalf("Prompt: %v", err)
		}
		last := s.runs(session.ID, i+1)[i]
		t.Logf("%.50q: %s, input %d: %.80q", text, last.status, last.last.Usage.InputTokens, models.TextOf(last.last))
		if last.status != core.RunStatusCompleted {
			t.Fatalf("the Run ended %s", last.status)
		}
		if i == 1 {
			if err := s.client.Compact(t.Context(), session.ID); err != nil {
				t.Fatalf("Compact: %v", err)
			}
		}
	}
	sizes, err := s.client.SuggestSoftCeilings(t.Context())
	if err != nil || sizes.Compactions != 1 {
		t.Errorf("counted %d compactions (%v), want 1", sizes.Compactions, err)
	}
	for _, size := range sizes.Models {
		t.Logf("%+v", size)
	}
}
