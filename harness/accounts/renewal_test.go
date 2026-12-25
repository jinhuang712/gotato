package accounts

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/provider"
)

// A token near its expiry is renewed when a model is built for a Run, and the
// file holds the new tokens; one far from it is not.
func TestATokenNearItsExpiryIsRenewed(t *testing.T) {
	r := newPlanRig(t)
	r.fake.Set(chatgpttest.Settings{ExpiresIn: 60})
	r.signIn()
	r.fake.Set(chatgpttest.Settings{})
	m := r.a.Model("chatgpt/"+chatgpttest.Model, "")
	if _, err := say(t, m); err != nil {
		t.Fatal(err)
	}
	rec := r.record()
	if r.fake.Refreshes() != 1 || rec.AccessToken != "access-2" || rec.RefreshToken != "refresh-2" || time.Until(rec.ExpiresAt) < 50*time.Minute {
		t.Fatalf("refreshes %d, record %q %q %v", r.fake.Refreshes(), rec.AccessToken, rec.RefreshToken, rec.ExpiresAt)
	}
	if _, err := say(t, m); err != nil || r.fake.Refreshes() != 1 {
		t.Errorf("a fresh token was renewed again (%d), %v", r.fake.Refreshes(), err)
	}
	if seen := r.fake.Seen(); seen[len(seen)-1] != "Bearer access-2" {
		t.Errorf("Authorization = %v", seen)
	}
}

// A refresh refused as spent refuses the Run as one with no key, says to sign
// in again, and clears the tokens so the provider shows signed out.
func TestARefusedRefreshSignsOut(t *testing.T) {
	r := newPlanRig(t)
	r.fake.Set(chatgpttest.Settings{ExpiresIn: 60})
	r.signIn()
	r.fake.Set(chatgpttest.Settings{RefreshError: "invalid_grant"})
	_, err := say(t, r.a.Model("chatgpt/"+chatgpttest.Model, ""))
	re, ok := errors.AsType[*models.RuntimeError](err)
	if !ok || string(re.Code) != contract.CodeNoKey || !strings.Contains(err.Error(), "sign in with ChatGPT again") {
		t.Fatalf("err = %v, want the no-key error", err)
	}
	if strings.Contains(err.Error(), "refresh-1") || strings.Contains(err.Error(), "access-1") {
		t.Errorf("the error names a token: %v", err)
	}
	rec := r.record()
	if rec.signedIn() || rec.AccessToken != "" || rec.ClientID != chatgpttest.ClientID || rec.HostID == "" {
		t.Errorf("record after a spent refresh = %+v", rec)
	}
	if p, _ := r.a.Provider(provider.ChatGPT); p.Provider.Connected {
		t.Error("the provider still shows connected")
	}
	if len(r.fake.Seen()) != 0 {
		t.Error("the Run reached the plan's API")
	}
}

// A renewal that fails for now leaves the sign-in as it is: the token held
// serves while it lasts, and after that the Run fails as one that may be tried
// again.
func TestARenewalThatFailsForNowKeepsTheSignIn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		left  int
		wants bool
	}{
		{"the token lasts", 60, true},
		{"the token is over", -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlanRig(t)
			r.signIn()
			held := r.record()
			held.ExpiresAt = time.Now().Add(time.Duration(tc.left) * time.Second)
			keep(t, r.dir, held)
			r.fake.Set(chatgpttest.Settings{RefreshError: "temporarily_unavailable"})
			_, err := say(t, r.a.Model("chatgpt/"+chatgpttest.Model, ""))
			if reached := len(r.fake.Seen()) == 1; reached != tc.wants || (err == nil) != tc.wants {
				t.Fatalf("the request reached the model: %v, err = %v; want %v", reached, err, tc.wants)
			}
			passing, ok := errors.AsType[interface {
				error
				Retryable() bool
			}](err)
			if !tc.wants && (!ok || !passing.Retryable() || models.IsCode(err, contract.CodeNoKey)) {
				t.Errorf("err = %v, want one that may be tried again and says nothing of a key", err)
			}
			if rec := r.record(); !rec.signedIn() || rec.RefreshToken != held.RefreshToken {
				t.Errorf("record = %+v, want the sign-in kept", rec)
			}
		})
	}
}

// A refresh reads the file again first, so a token another process renewed is
// used as it is; and a refresh refused as spent reads it again and keeps a
// newer token another process wrote meanwhile.
func TestARefreshUsesATokenAnotherProcessRenewed(t *testing.T) {
	dir := t.TempDir()
	stale := signInRecord{ClientID: "c", HostID: "h", AccessToken: "a-1", RefreshToken: "r-1", ExpiresAt: time.Now().Add(time.Minute)}
	renewed := stale
	renewed.AccessToken, renewed.RefreshToken, renewed.ExpiresAt = "a-2", "r-2", time.Now().Add(time.Hour)
	var asked int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		// The other process renews between this refresh's read and its refusal.
		keep(t, dir, renewed)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"refresh_token_reused"}`)
	}))
	defer server.Close()
	s := newSignIn(ChatGPTConfig{Issuer: server.URL, API: "https://api.test/v1"}, signInFileIn(dir))

	keep(t, dir, renewed)
	if err := s.renew(context.Background()); err != nil || asked != 0 {
		t.Fatalf("a renewed file: %v, %d refreshes", err, asked)
	}
	keep(t, dir, stale)
	if err := s.renew(context.Background()); err != nil || asked != 1 {
		t.Fatalf("a spent token renewed meanwhile: %v, %d refreshes", err, asked)
	}
	if rec, _ := signInFileIn(dir).read(); rec.RefreshToken != "r-2" || rec.AccessToken != "a-2" {
		t.Errorf("record = %q %q, want the other process's tokens", rec.AccessToken, rec.RefreshToken)
	}
}

// A renewal answered after another process changed the file keeps what that
// process wrote, but for the tokens it cleared for the one spent here.
func TestARenewalMeetsAChangeOfAnotherProcess(t *testing.T) {
	due := signInRecord{ClientID: "c", HostID: "h", AccessToken: "a-1", RefreshToken: "r-1", ExpiresAt: time.Now().Add(time.Minute)}
	cleared := signInRecord{ClientID: "c", HostID: "h"}
	other := signInRecord{ClientID: "c-2", HostID: "h", AccessToken: "a-9", RefreshToken: "r-9", ExpiresAt: time.Now().Add(time.Hour)}
	for _, tc := range []struct {
		name      string
		meanwhile signInRecord
		want      string
	}{
		{"nothing", due, "a-2"},
		{"cleared", cleared, "a-2"},
		{"signed in", other, "a-9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				keep(t, dir, tc.meanwhile)
				_, _ = io.WriteString(w, `{"access_token":"a-2"}`)
			}))
			defer server.Close()
			keep(t, dir, due)
			if err := newSignIn(ChatGPTConfig{Issuer: server.URL}, signInFileIn(dir)).renew(t.Context()); err != nil {
				t.Fatal(err)
			}
			rec, err := signInFileIn(dir).read()
			if err != nil || rec.AccessToken != tc.want || !rec.signedIn() || rec.ClientID != tc.meanwhile.ClientID {
				t.Errorf("record = client %q, access %q, refresh %q, %v; want access %q", rec.ClientID, rec.AccessToken, rec.RefreshToken, err, tc.want)
			}
		})
	}
}

// heldRenewal is a sign-in whose token is due, at a server that holds the
// answer of a renewal until answer is called. asked receives once for each
// renewal the server is asked for.
func heldRenewal(t *testing.T) (s *signIn, asked <-chan struct{}, answer func()) {
	t.Helper()
	asks, held := make(chan struct{}, 8), make(chan struct{})
	answer = sync.OnceFunc(func() { close(held) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asks <- struct{}{}
		<-held
		_, _ = io.WriteString(w, `{"access_token":"a-2","refresh_token":"r-2"}`)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(answer)
	dir := t.TempDir()
	keep(t, dir, signInRecord{ClientID: "c", HostID: "h", AccessToken: "a-1", RefreshToken: "r-1", ExpiresAt: time.Now().Add(time.Minute)})
	return newSignIn(ChatGPTConfig{Issuer: server.URL}, signInFileIn(dir)), asks, answer
}

// A Run that is stopped while it waits for a renewal leaves at once, and the
// renewal goes on: the server has spent the old refresh token by then, so the
// new one that it answers is kept.
func TestAStoppedRunLosesNoRenewal(t *testing.T) {
	s, asked, answer := heldRenewal(t)
	ctx, stop := context.WithCancel(t.Context())
	outcome := make(chan error, 1)
	go func() { outcome <- s.renew(ctx) }()
	<-asked
	stop()
	if err := <-outcome; !errors.Is(err, context.Canceled) {
		t.Errorf("the stopped Run = %v, want its cancellation", err)
	}
	answer()
	testkit.Eventually(t, "the new refresh token to be kept", func() bool {
		held, err := s.file.read()
		return err == nil && held.RefreshToken == "r-2"
	})
}

// Runs that need a renewal at once share one, and the end of the Daemon waits
// for it.
func TestARenewalIsSharedAndWaitedFor(t *testing.T) {
	s, asked, answer := heldRenewal(t)
	outcomes := make(chan error, 2)
	for range cap(outcomes) {
		go func() { outcomes <- s.renew(t.Context()) }()
	}
	<-asked
	ended, end := context.WithCancel(t.Context())
	end()
	if err := s.settle(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("settle past its time = %v, want its cancellation", err)
	}
	answer()
	if err := s.settle(t.Context()); err != nil {
		t.Error(err)
	}
	if held, err := s.file.read(); err != nil || held.RefreshToken != "r-2" {
		t.Errorf("once settled the file holds %q, %v", held.RefreshToken, err)
	}
	for range cap(outcomes) {
		if err := <-outcomes; err != nil {
			t.Error(err)
		}
	}
	if len(asked) != 0 {
		t.Error("two Runs renewed the sign-in twice")
	}
}

// Two processes that need a renewal at once send the refresh token once: the
// second waits for the first and uses what it wrote. A server refuses a refresh
// token it has seen before, and may end the sign-in for it.
func TestTwoProcessesRenewOnce(t *testing.T) {
	first, asked, answer := heldRenewal(t)
	second := newSignIn(ChatGPTConfig{Issuer: first.openAI.issuer}, signInFileIn(filepath.Dir(first.file.file.Path())))
	outcomes := make(chan error, 2)
	go func() { outcomes <- first.renew(t.Context()) }()
	<-asked
	go func() { outcomes <- second.renew(t.Context()) }()
	select {
	case <-asked:
		t.Error("the refresh token was sent a second time")
	case <-time.After(sentTwice):
	}
	answer()
	for range cap(outcomes) {
		if err := testkit.Receive(t, "a renewal to end", outcomes); err != nil {
			t.Error(err)
		}
	}
	if held, err := second.file.read(); err != nil || held.RefreshToken != "r-2" || len(asked) != 0 {
		t.Errorf("the file holds %q, %v, after %d more renewals", held.RefreshToken, err, len(asked))
	}
}

// sentTwice is how long a second process gets to send the refresh token too.
const sentTwice = 200 * time.Millisecond

// A token that the plan's API refuses before its time is renewed, and the
// request goes once more; when the renewal is refused too, the person is told
// to sign in again.
func TestATokenRefusedBeforeItsTimeIsRenewed(t *testing.T) {
	r := newPlanRig(t)
	r.signIn()
	m := r.a.Model("chatgpt/"+chatgpttest.Model, "")
	r.fake.Revoke()
	if text, err := say(t, m); err != nil || text != "pong" || r.fake.Refreshes() != 1 {
		t.Fatalf("after the token ended early: %q, %v, %d refreshes; want the reply after one", text, err, r.fake.Refreshes())
	}
	if seen := r.fake.Seen(); !slices.Equal(seen, []string{"Bearer access-1", "Bearer access-2"}) {
		t.Errorf("Authorization = %v, want the old token once and then the new one", seen)
	}
	r.fake.Revoke()
	r.fake.Set(chatgpttest.Settings{RefreshError: "invalid_grant"})
	if _, err := say(t, m); !errors.Is(err, errSignInAgain) {
		t.Errorf("err = %v, want one that asks for another sign-in", err)
	}
}
