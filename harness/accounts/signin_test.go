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
	"strings"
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

// signInWait is the time limit of a sign-in that is to finish, so that only a
// hang reaches it.
const signInWait = testkit.HangLimit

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
	return testkit.Receive(r.t, "the sign-in to finish", done)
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

// A redirect of the authorization server is not followed: the form that would
// be sent again holds the refresh token.
func TestATokenIsNotSentToAnotherServer(t *testing.T) {
	var sent string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { sent = r.FormValue("refresh_token") }))
	defer other.Close()
	issuer := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer issuer.Close()
	s := newSignIn(ChatGPTConfig{Issuer: issuer.URL}, signInFileIn(t.TempDir()))
	_, err := s.openAI.refresh(t.Context(), signInRecord{ClientID: "c", RefreshToken: "r-1"})
	if refused, ok := errors.AsType[*refusal](err); !ok || refused.status != http.StatusTemporaryRedirect || sent != "" {
		t.Errorf("err = %v, the other server received %q; want the redirect refused", err, sent)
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
