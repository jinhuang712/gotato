package local_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/models"
)

// A person goes back, past a compaction, to a message sent before it, and
// sends another in its place: the provider accepts the request, and the model
// knows what came before the message, knows nothing of what came after it, and
// finds the file as the part left behind changed it.
func TestLiveGoBackPastACompaction(t *testing.T) {
	t.Parallel()
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	global, workspace := t.TempDir(), t.TempDir()
	write(t, filepath.Join(global, contract.KeyFile), liveKeyVariable+"="+liveKey(t)+"\n")
	s := start(t, local.Config{DataDir: t.TempDir(), GlobalDir: global, Version: "live"})
	defer s.close()
	ctx := context.Background()
	session, err := s.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	ended := 0
	say := func(p contract.Prompt) string {
		t.Helper()
		p.Model = liveSeeing
		if err := s.client.Prompt(ctx, session.ID, p); err != nil {
			t.Fatalf("Prompt %q: %v", p.Text, err)
		}
		ended++
		runs := s.runs(session.ID, ended)
		last := runs[ended-1]
		if last.status != core.RunStatusCompleted {
			t.Fatalf("the Run of %q ended %s", p.Text, last.status)
		}
		reply := strings.Join(strings.Fields(models.TextOf(last.last)), " ")
		t.Logf("%.60q (input %d, cache read %d): %s", p.Text, last.last.Usage.InputTokens, last.last.Usage.CacheReadTokens, reply)
		return reply
	}
	say(contract.Prompt{Text: "Write the one word apple into fruit.txt, then say done."})
	const codeWord = "The code word is walnut. Say ok, and nothing else."
	say(contract.Prompt{Text: codeWord})
	say(contract.Prompt{Text: "Here is filler to ignore. Say ok, and nothing else.\n" + strings.Repeat("All work and no play makes a dull log line. ", 2500)})
	if err := s.client.Compact(ctx, session.ID); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	say(contract.Prompt{Text: "Replace the word in fruit.txt with pear, then say done."})
	before, compacted := s.sentAs(session.ID, codeWord, ended)
	if !compacted {
		t.Fatal("the conversation was not compacted, so the test proves nothing about it")
	}

	reply := strings.ToLower(say(contract.Prompt{Before: before, Text: "Answer in one line, as `wrote: W, holds: H, code: C`. " +
		"W is the word you wrote into fruit.txt earlier in this conversation. H is the word fruit.txt holds now: read it with a tool. " +
		"C is the code word I told you, or none when I told you none."}))
	for _, want := range []string{"wrote: apple", "holds: pear", "code: none"} {
		if !strings.Contains(strings.ReplaceAll(reply, "`", ""), want) {
			t.Errorf("the model answered %q, want it to say %q", reply, want)
		}
	}
	report, err := s.client.Context(ctx, session.ID)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	for _, m := range report.Request.Messages {
		if m.Role == models.RoleNotice {
			t.Logf("told: %s", models.TextOf(m))
		}
	}
}

// sentAs returns the ID of the person's message with a text, read from the
// Events of the Session's first runs Runs, and whether a compaction ended
// among them.
func (s *served) sentAs(session, text string, runs int) (id string, compacted bool) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveWait)
	defer cancel()
	stream, err := s.client.Stream(ctx, session, client.Position{})
	if err != nil {
		s.t.Fatalf("Stream: %v", err)
	}
	defer func() { _ = stream.Close() }()
	for runs > 0 {
		event, err := stream.Next(ctx)
		if err != nil {
			s.t.Fatalf("read the Events: %v", err)
		}
		switch e := event.(type) {
		case core.MessageCommitted:
			if models.TextOf(e.Message) == text {
				id = string(e.Message.ID)
			}
		case core.CompactionEnded:
			compacted = true
		case core.RunEnded:
			runs--
		}
	}
	return id, compacted
}
