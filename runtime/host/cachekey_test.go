package host_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestRunnerKeysEachSessionsPromptCache(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("a"), testkit.Text("b"), testkit.Text("c"))
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: model})
	ctx := context.Background()
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "two"}); err != nil {
		t.Fatal(err)
	}
	other, err := runner.Run(ctx, host.RunRequest{Prompt: "three"})
	if err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	if len(requests) != 3 {
		t.Fatalf("model calls = %d, want 3", len(requests))
	}
	// One stable key per Session, and never the raw Session ID.
	want := host.CacheKey(first.SessionID)
	if requests[0].CacheKey != want || requests[1].CacheKey != want ||
		requests[2].CacheKey != host.CacheKey(other.SessionID) || requests[2].CacheKey == want ||
		strings.Contains(want, first.SessionID) {
		t.Fatalf("cache keys = %q, %q, %q; want %q twice, then another", requests[0].CacheKey, requests[1].CacheKey, requests[2].CacheKey, want)
	}
}

func TestForkKeepsTheParentsCacheKey(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("a"), testkit.Text("b"), testkit.Text("c"))
	runner, st := newRunner(t, profile.AgentProfile{Name: "echo", Model: model})
	ctx := context.Background()
	parent, err := runner.Run(ctx, host.RunRequest{Prompt: "one"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := runner.Fork(ctx, host.ForkRequest{SessionID: child.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{child.ID, grandchild.ID} {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "branch"}); err != nil {
			t.Fatal(err)
		}
	}
	// A fork starts with its parent's history, so it reads the parent's cached
	// prefix: every generation carries the first parent's key.
	want := host.CacheKey(parent.SessionID)
	for i, request := range model.Requests() {
		if request.CacheKey != want {
			t.Fatalf("request %d cache key = %q, want the parent's %q", i, request.CacheKey, want)
		}
	}
	stored, err := store.View(ctx, st.Records, grandchild.ID)
	if err != nil {
		t.Fatal(err)
	}
	if key, _ := stored.Get(metaCacheKeyKey); key != want {
		t.Fatalf("stored %s = %q, want %q", metaCacheKeyKey, key, want)
	}
}

func TestCreateSessionWithExplicitCacheKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three"))
	runner := instanceRunner(t, testkit.MemStore(), "instance-a", model, steadyLiveness)

	if _, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", CacheKey: "   "}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("blank CacheKey err = %v, want invalid_argument", err)
	}
	sharedKey := host.CacheKey("parent-conv")
	child, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo", CacheKey: sharedKey})
	if err != nil {
		t.Fatalf("CreateSession(CacheKey): %v", err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: child.ID, Prompt: "hi"}); err != nil {
		t.Fatalf("Run child: %v", err)
	}
	forked, err := runner.Fork(ctx, host.ForkRequest{SessionID: child.ID})
	if err != nil {
		t.Fatalf("Fork child: %v", err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: forked.ID, Prompt: "again"}); err != nil {
		t.Fatalf("Run forked: %v", err)
	}
	plain, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatalf("CreateSession plain: %v", err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: plain.ID, Prompt: "plain"}); err != nil {
		t.Fatalf("Run plain: %v", err)
	}
	reqs := model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("model requests = %d, want 3", len(reqs))
	}
	if reqs[0].CacheKey != sharedKey || reqs[1].CacheKey != sharedKey {
		t.Fatalf("shared cache keys = (%q, %q), want %q", reqs[0].CacheKey, reqs[1].CacheKey, sharedKey)
	}
	if reqs[2].CacheKey != host.CacheKey(plain.ID) {
		t.Fatalf("plain cache key = %q, want %q", reqs[2].CacheKey, host.CacheKey(plain.ID))
	}
}
