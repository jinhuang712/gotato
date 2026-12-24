package accounts

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// signInWait is how long a test waits for a sign-in to finish.
const signInWait = 5 * time.Second

// planRig is Accounts on a configuration directory of its own, signed in
// against a fake of OpenAI.
type planRig struct {
	t    *testing.T
	dir  string
	fake *chatgpttest.Server
	a    *Accounts
}

// newPlanRig builds Accounts whose catalog has OpenAI's facts of the fake's
// model, and whose sign-in reaches the fake.
func newPlanRig(t *testing.T) *planRig {
	t.Helper()
	fake := chatgpttest.New(t)
	dir := t.TempDir()
	a := New(Config{Dir: dir, Getenv: env{}.get, CatalogDir: t.TempDir(), ChatGPT: ChatGPTConfig{Issuer: fake.Issuer(), API: fake.API(), Timeout: signInWait}})
	return &planRig{t: t, dir: dir, fake: fake, a: a}
}

// start starts a sign-in and returns its URL and the channel of its outcome.
func (r *planRig) start() (string, <-chan error) {
	r.t.Helper()
	done := make(chan error, 1)
	authorize, err := r.a.SignIn(context.Background(), provider.ChatGPT, func(err error) { done <- err })
	if err != nil {
		r.t.Fatal(err)
	}
	return authorize, done
}

// outcome waits for a sign-in's outcome.
func (r *planRig) outcome(done <-chan error) error {
	r.t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(signInWait):
		r.t.Fatal("the sign-in did not finish")
		return nil
	}
}

// signIn signs in and approves, and fails the test unless it succeeds.
func (r *planRig) signIn() url.Values {
	r.t.Helper()
	authorize, done := r.start()
	if status := r.fake.Approve(authorize, nil); status != http.StatusOK {
		r.t.Fatalf("callback = %d", status)
	}
	if err := r.outcome(done); err != nil {
		r.t.Fatalf("sign-in: %v", err)
	}
	u, _ := url.Parse(authorize)
	return u.Query()
}

// record reads the file.
func (r *planRig) record() signInRecord {
	r.t.Helper()
	rec, err := signInFileIn(r.dir).read()
	if err != nil {
		r.t.Fatal(err)
	}
	return rec
}

// keep writes a record as the sign-in of dir.
func keep(tb testing.TB, dir string, r signInRecord) {
	tb.Helper()
	if _, err := signInFileIn(dir).change(func(now *signInRecord) { *now = r }); err != nil {
		tb.Error(err)
	}
}

// say streams one prompt on the model of id and returns its text.
func say(t *testing.T, m models.Model) (string, error) {
	t.Helper()
	stream, err := m.Stream(context.Background(), models.ModelRequest{Messages: []models.Message{models.UserMessage("ping")}, Sampling: m.Config().Sampling})
	if err != nil {
		return "", err
	}
	defer func() { _ = stream.Close() }()
	var text strings.Builder
	for {
		event, err := stream.Recv(context.Background())
		if errors.Is(err, io.EOF) {
			return text.String(), nil
		}
		if err != nil {
			return "", err
		}
		text.WriteString(event.Text)
	}
}

// A first sign-in registers the client with the agent's name, keeps the
// issued client, the host, the account, the tokens and the plan's models in
// a file only the person reads, and connects the provider, whose model
// sends the access token to the plan's API.
func TestAFirstSignInRegistersAndConnects(t *testing.T) {
	r := newPlanRig(t)
	if p, ok := r.a.Provider(provider.ChatGPT); !ok || p.Provider.Connected || p.Provider.Name != chatGPTName {
		t.Fatalf("before the sign-in the provider = %+v %v", p.Provider, ok)
	}
	q := r.signIn()
	if q.Get("client_id") != registrationClient || q.Get("agent_name_hint") != agentName || !strings.HasPrefix(q.Get("ext_agent_host_id"), "urn:uuid:") {
		t.Errorf("authorize = %v", q)
	}
	rec := r.record()
	if rec.ClientID != chatgpttest.ClientID || rec.Subject != chatgpttest.Subject || rec.Email != chatgpttest.Email || rec.HostID != q.Get("ext_agent_host_id") {
		t.Errorf("record = client %q subject %q email %q host %q", rec.ClientID, rec.Subject, rec.Email, rec.HostID)
	}
	if !rec.signedIn() || len(rec.Models) != 1 || rec.Models[0].ID != chatgpttest.Model || time.Until(rec.ExpiresAt) < 50*time.Minute {
		t.Errorf("record = models %+v, expiry %v", rec.Models, rec.ExpiresAt)
	}
	info, err := os.Stat(filepath.Join(r.dir, chatGPTFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v %v", info.Mode().Perm(), err)
	}
	if entries, _ := os.ReadDir(r.dir); len(entries) != 2 {
		t.Errorf("the directory holds %d files, want the sign-in's and the lock of the settings alone", len(entries))
	}
	c := r.a.Catalog()
	if !c.KeySet || c.DefaultModel != "chatgpt/"+chatgpttest.Model || len(c.Models) != 1 || c.Models[0].Rates != nil || c.Models[0].WindowTokens != 272000 {
		t.Fatalf("catalog = %+v", c)
	}
	text, err := say(t, r.a.Model(c.DefaultModel, ""))
	if err != nil || text != "pong" {
		t.Fatalf("the model said %q, %v", text, err)
	}
	if seen := r.fake.Seen(); len(seen) != 1 || seen[0] != "Bearer "+rec.AccessToken {
		t.Errorf("Authorization = %v, want the access token", seen)
	}
}

// The catalog's facts of an OpenAI model are put over the plan's list, its
// rates included.
func TestThePlansModelsTakeTheCatalogsFacts(t *testing.T) {
	rec := signInRecord{RefreshToken: "r", AccessToken: "a", Models: []planModel{{ID: "gpt-x", Name: "Listed", Window: 100, Efforts: []string{"low"}}, {ID: "gpt-y", Window: 7}}}
	openai := map[string]catalog.Model{"gpt-x": {Name: "GPT X", Window: 400, Output: 128, Efforts: []string{"low", "high"}, Rates: &catalog.Rates{Input: 1}}}
	p := rec.provider("https://api.test/v1", openai)
	if x := p.Models["gpt-x"]; x.Name != "GPT X" || x.Window != 400 || len(x.Efforts) != 2 || x.Rates == nil || x.Rates.Input != 1 || x.Output != 128 {
		t.Errorf("gpt-x = %+v", x)
	}
	if y := p.Models["gpt-y"]; y.Window != 7 || p.Endpoint != "https://api.test/v1/responses" || p.Wire != catalog.WireResponses {
		t.Errorf("gpt-y = %+v on %s %s", y, p.Wire, p.Endpoint)
	}
}

// A returning sign-in uses the issued client and the same host, names the
// account, and leaves out the agent's name; its callback may omit the
// client.
func TestAReturningSignInUsesTheIssuedClient(t *testing.T) {
	r := newPlanRig(t)
	first := r.signIn()
	again := r.signIn()
	if again.Get("client_id") != chatgpttest.ClientID || again.Has("agent_name_hint") || again.Get("login_hint") != chatgpttest.Email ||
		again.Get("ext_agent_host_id") != first.Get("ext_agent_host_id") {
		t.Errorf("returning authorize = %v", again)
	}
	authorize, done := r.start()
	r.fake.Approve(authorize, func(q url.Values) { q.Set("client_id", "oaiapp_other") })
	if err := r.outcome(done); err == nil {
		t.Error("a callback with another client was taken")
	}
}

// A callback with another state is refused and changes nothing; the
// sign-in goes on and takes the right one.
func TestAWrongStateIsRefused(t *testing.T) {
	r := newPlanRig(t)
	authorize, done := r.start()
	if status := r.fake.Approve(authorize, func(q url.Values) { q.Set("state", "forged") }); status != http.StatusBadRequest {
		t.Errorf("a forged state answered %d, want 400", status)
	}
	if rec := r.record(); rec.signedIn() {
		t.Fatal("a forged state signed in")
	}
	if status := r.fake.Approve(authorize, nil); status != http.StatusOK {
		t.Errorf("the right state answered %d", status)
	}
	if err := r.outcome(done); err != nil {
		t.Fatal(err)
	}
}

// A sign-in that is declined, that does not grant the plan's use, or whose
// ID token carries another nonce, fails and keeps no token.
func TestASignInWithoutThePlanFails(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings chatgpttest.Settings
		edit     func(url.Values)
		want     error
	}{
		{"declined", chatgpttest.Settings{}, func(q url.Values) { q.Del("code"); q.Set("error", "access_denied") }, errSignInDeclined},
		{"no plan scope", chatgpttest.Settings{Scope: "openid profile email offline_access"}, nil, errNoPlanScope},
		{"wrong nonce", chatgpttest.Settings{Nonce: "other"}, nil, errBadIDToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlanRig(t)
			r.fake.Set(tc.settings)
			authorize, done := r.start()
			r.fake.Approve(authorize, tc.edit)
			if err := r.outcome(done); !errors.Is(err, tc.want) {
				t.Errorf("outcome = %v, want %v", err, tc.want)
			}
			if rec := r.record(); rec.signedIn() || rec.AccessToken != "" {
				t.Error("a failed sign-in kept a token")
			}
		})
	}
}

// A token near its expiry is renewed when a model is built for a Run, and
// the file holds the new tokens; one far from it is not.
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

// A refresh refused as spent refuses the Run as one with no key, says to
// sign in again, and clears the tokens so the provider shows signed out.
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

// A redirect of the authorization server is not followed: the form that would
// be sent again holds the refresh token.
func TestATokenIsNotSentToAnotherServer(t *testing.T) {
	var sent string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { sent = r.FormValue("refresh_token") }))
	defer other.Close()
	issuer := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer issuer.Close()
	s := newSignIn(ChatGPTConfig{Issuer: issuer.URL}, t.TempDir())
	_, err := s.openAI.refresh(t.Context(), signInRecord{ClientID: "c", RefreshToken: "r-1"})
	if refused, ok := errors.AsType[*refusal](err); !ok || refused.status != http.StatusTemporaryRedirect || sent != "" {
		t.Errorf("err = %v, the other server received %q; want the redirect refused", err, sent)
	}
}

// A refresh reads the file again first, so a token another process renewed
// is used as it is; and a refresh refused as spent reads it again and keeps
// a newer token another process wrote meanwhile.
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
	s := newSignIn(ChatGPTConfig{Issuer: server.URL, API: "https://api.test/v1"}, dir)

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
			if err := newSignIn(ChatGPTConfig{Issuer: server.URL}, dir).renew(t.Context()); err != nil {
				t.Fatal(err)
			}
			rec, err := signInFileIn(dir).read()
			if err != nil || rec.AccessToken != tc.want || !rec.signedIn() || rec.ClientID != tc.meanwhile.ClientID {
				t.Errorf("record = client %q, access %q, refresh %q, %v; want access %q", rec.ClientID, rec.AccessToken, rec.RefreshToken, err, tc.want)
			}
		})
	}
}

// heldRenewal is a sign-in whose token is due, at a server that holds the answer
// of a renewal until answer is called. asked receives once for each renewal the
// server is asked for.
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
	return newSignIn(ChatGPTConfig{Issuer: server.URL}, dir), asks, answer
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

// A token that the plan's API refuses before its time is renewed, and the
// request goes once more; when the renewal is refused too, the person is told to
// sign in again.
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

// Only the ChatGPT provider signs in, and only with a directory to keep it;
// its ID is the one the Daemon's contract names.
func TestOnlyChatGPTSignsIn(t *testing.T) {
	if provider.ChatGPT != contract.ProviderChatGPT {
		t.Errorf("the provider's ID %q differs from the contract's %q", provider.ChatGPT, contract.ProviderChatGPT)
	}
	if _, err := New(Config{Dir: t.TempDir()}).SignIn(context.Background(), "openai", func(error) {}); !errors.Is(err, errNoSignIn) {
		t.Errorf("openai: %v", err)
	}
	if _, err := New(Config{}).SignIn(context.Background(), provider.ChatGPT, func(error) {}); !errors.Is(err, settingsfile.ErrNoDir) {
		t.Errorf("no directory: %v", err)
	}
}

// A sign-in the person never finishes ends at its timeout.
func TestASignInEndsAtItsTimeout(t *testing.T) {
	r := newPlanRig(t)
	r.a.signIn.timeout = 50 * time.Millisecond
	_, done := r.start()
	if err := r.outcome(done); !errors.Is(err, errSignInTimedOut) {
		t.Errorf("outcome = %v", err)
	}
}
