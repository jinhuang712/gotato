package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// askModel sends one prompt to the model server at url and returns its reply.
func askModel(ctx context.Context, url, prompt string) cliResult {
	body := `{"model":"echo","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"` + prompt + `"}]}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/v1/messages", strings.NewReader(body))
	if err != nil {
		return cliResult{Exit: 1, Stderr: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "isolated-eval")
	req.Header.Set("anthropic-version", "2023-06-01")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return cliResult{Exit: 1, Stderr: err.Error()}
	}
	defer func() { _ = res.Body.Close() }()
	reply, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		return cliResult{Exit: 1, Stderr: res.Status + " " + string(reply)}
	}
	return cliResult{Stdout: string(reply)}
}

func startedHeldRun(t *testing.T, scenario string) *heldRun {
	t.Helper()
	h := newHeldRun(scenario)
	h.serve()
	t.Cleanup(func() { h.stop(); h.closeServer() })
	return h
}

func TestHeldRunWaitsForItsRelease(t *testing.T) {
	h := startedHeldRun(t, "steer")
	hold := func(ctx context.Context) cliResult { return askModel(ctx, h.server.URL, cliHoldPrompt) }
	if err := h.start(t.Context(), hold); err != nil {
		t.Fatal(err)
	}
	// Another request is answered while the run is held.
	if res := askModel(t.Context(), h.server.URL, "another prompt"); res.Exit != 0 {
		t.Fatalf("a second request failed: %s", res.Stderr)
	}
	select {
	case res := <-h.result:
		t.Fatalf("the run ended before its release: %+v", res)
	case <-time.After(20 * time.Millisecond):
	}
	h.release()
	if res := <-h.result; res.Exit != 0 || !strings.Contains(res.Stdout, "message_stop") {
		t.Fatalf("the released run gave %+v", res)
	}
	if n := h.attempts.Load(); n != 2 {
		t.Errorf("counted %d requests, want 2", n)
	}
}

func TestHeldRunStopsWithoutARelease(t *testing.T) {
	h := startedHeldRun(t, "steer")
	ended := make(chan struct{})
	err := h.start(t.Context(), func(ctx context.Context) cliResult {
		defer close(ended)
		res := askModel(ctx, h.server.URL, cliHoldPrompt)
		<-ctx.Done()
		return res
	})
	if err != nil {
		t.Fatal(err)
	}
	h.stop()
	select {
	case <-ended:
	default:
		t.Fatal("stop returned while the run was still going")
	}
}

// Only the steer scenario holds a request, so a run elsewhere ends unheld.
func TestHeldRunReportsARunThatWasNotHeld(t *testing.T) {
	h := startedHeldRun(t, "history")
	err := h.start(t.Context(), func(ctx context.Context) cliResult { return askModel(ctx, h.server.URL, cliHoldPrompt) })
	if err == nil || !strings.Contains(err.Error(), "stopped before") {
		t.Fatalf("got %v", err)
	}
}
