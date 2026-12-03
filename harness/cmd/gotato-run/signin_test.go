package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// lockedBuffer is a buffer one goroutine writes while another reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A sign-in writes the URL to open, waits for the browser, prints one line
// of JSON that says the provider connected, and keeps the sign-in in the
// configuration directory.
func TestASignInPrintsItsOutcome(t *testing.T) {
	fake := chatgpttest.New(t)
	dir := t.TempDir()
	cfg := local.Config{GlobalDir: dir, ChatGPT: accounts.ChatGPTConfig{Issuer: fake.Issuer(), API: fake.API(), Timeout: 10 * time.Second}}
	var tell lockedBuffer
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- signIn(context.Background(), cfg, contract.ProviderChatGPT, &tell, &out) }()
	var authorize string
	deadline := time.Now().Add(10 * time.Second)
	for authorize == "" {
		if time.Now().After(deadline) {
			t.Fatal("no URL was written")
		}
		for line := range strings.SplitSeq(tell.String(), "\n") {
			if strings.HasPrefix(line, fake.Issuer()) {
				authorize = line
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(tell.String(), refusedHint) {
		t.Errorf("the address came without the word on a refusal: %q", tell.String())
	}
	if status := fake.Approve(authorize, nil); status != http.StatusOK {
		t.Fatalf("callback = %d", status)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var outcome signInOutcome
	if err := json.Unmarshal(out.Bytes(), &outcome); err != nil || outcome.State != contract.SignInConnected || outcome.Provider != contract.ProviderChatGPT {
		t.Fatalf("printed %q (%v)", out.String(), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chatgpt.json")); err != nil {
		t.Errorf("the sign-in was not kept: %v", err)
	}
	if strings.Contains(out.String()+tell.String(), "access-") {
		t.Error("a token was printed")
	}
}
