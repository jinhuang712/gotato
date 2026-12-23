package cli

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
	"github.com/jinhuang712/gotato/harness/client"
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

// A sign-in writes the URL to open, waits for the browser, prints a second line
// of JSON that says the provider connected, and keeps the sign-in in the
// configuration directory.
func TestASignInPrintsItsOutcome(t *testing.T) {
	fake := chatgpttest.New(t)
	dir := t.TempDir()
	cfg := local.Config{GlobalDir: dir, ChatGPT: accounts.ChatGPTConfig{Issuer: fake.Issuer(), API: fake.API(), Timeout: 10 * time.Second}}
	c, closeServer, err := serve(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := closeServer(); err != nil {
			t.Error(err)
		}
	}()
	var out lockedBuffer
	done := make(chan error, 1)
	in := &input{args: []string{contract.ProviderChatGPT}, out: &out, daemon: func(context.Context) (*client.Client, error) { return c, nil }}
	go func() { done <- signIn(t.Context(), in) }()
	var authorize string
	deadline := time.Now().Add(10 * time.Second)
	for authorize == "" {
		if time.Now().After(deadline) {
			t.Fatal("no URL was written")
		}
		first, _, ok := strings.Cut(out.String(), "\n")
		if ok {
			var state contract.SignIn
			if err := json.Unmarshal([]byte(first), &state); err != nil {
				t.Fatal(err)
			}
			authorize = state.URL
		}
		time.Sleep(10 * time.Millisecond)
	}
	if status := fake.Approve(authorize, nil); status != http.StatusOK {
		t.Fatalf("callback = %d", status)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, last, _ := strings.Cut(out.String(), "\n")
	var outcome contract.SignIn
	if err := json.Unmarshal([]byte(last), &outcome); err != nil || outcome.State != contract.SignInConnected {
		t.Fatalf("printed %q (%v)", out.String(), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chatgpt.json")); err != nil {
		t.Errorf("the sign-in was not kept: %v", err)
	}
	if strings.Contains(out.String(), "access-") {
		t.Error("a token was printed")
	}
}
