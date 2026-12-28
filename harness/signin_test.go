package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// signInRig is a rig whose person signs in with ChatGPT against a fake of
// OpenAI.
func signInRig(t *testing.T) (*rig, *chatgpttest.Server) {
	t.Helper()
	fake := chatgpttest.New(t)
	r := newRig(t, nil, func(c *testConfig) {
		c.NewModel, c.GlobalDir = nil, t.TempDir()
		c.Getenv = testEnv{}.get
		c.ChatGPT = accounts.ChatGPTConfig{Issuer: fake.Issuer(), API: fake.API(), Timeout: testkit.HangLimit}
	})
	return r, fake
}

// signInState reads the last sign-in with ChatGPT.
func (r *rig) signInState() (int, contract.SignIn) {
	r.t.Helper()
	var s contract.SignIn
	status := r.do(http.MethodGet, path(contract.RouteProviderSignIn, contract.ProviderChatGPT), nil, &s)
	return status, s
}

// The sign-in route answers the URL at once; the Daemon finishes the
// sign-in once the browser comes back, tells the Clients, and lists the
// provider as connected.
func TestASignInThroughTheDaemon(t *testing.T) {
	t.Parallel()
	r, fake := signInRig(t)
	notices := r.notices()
	if status, _ := r.signInState(); status != http.StatusNotFound {
		t.Errorf("the state before any sign-in = %d, want 404", status)
	}
	var started contract.SignIn
	if status := r.do(http.MethodPost, path(contract.RouteProviderSignIn, contract.ProviderChatGPT), nil, &started); status != http.StatusOK ||
		started.State != contract.SignInPending || started.URL == "" {
		t.Fatalf("sign-in = %d %+v", status, started)
	}
	if _, s := r.signInState(); s.State != contract.SignInPending || s.URL != started.URL {
		t.Errorf("state while pending = %+v", s)
	}
	if r.providerOf(contract.ProviderChatGPT).Provider.Connected {
		t.Fatal("connected before the browser came back")
	}
	if status := fake.Approve(started.URL, nil); status != http.StatusOK {
		t.Fatalf("callback = %d", status)
	}
	testkit.Eventually(t, "the sign-in to connect", func() bool {
		_, s := r.signInState()
		return s.State == contract.SignInConnected
	})
	testkit.Eventually(t, "the catalog notice", func() bool {
		for {
			select {
			case kind := <-notices:
				if kind == contract.NoticeCatalog {
					return true
				}
			default:
				return false
			}
		}
	})
	p := r.providerOf(contract.ProviderChatGPT)
	if !p.Provider.Connected || len(p.Models) != 1 || p.Models[0].ID != "chatgpt/"+chatgpttest.Model {
		t.Errorf("provider = %+v", p)
	}
}

// A sign-in that fails says why; a provider other than ChatGPT is refused.
func TestASignInThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	r, fake := signInRig(t)
	fake.Set(chatgpttest.Settings{Scope: "openid email"})
	var started contract.SignIn
	r.do(http.MethodPost, path(contract.RouteProviderSignIn, contract.ProviderChatGPT), nil, &started)
	fake.Approve(started.URL, nil)
	testkit.Eventually(t, "the sign-in to fail", func() bool {
		_, s := r.signInState()
		return s.State == contract.SignInFailed && s.Message != ""
	})
	if r.providerOf(contract.ProviderChatGPT).Provider.Connected {
		t.Error("a failed sign-in connected the provider")
	}
	if status, _ := r.raw(http.MethodPost, path(contract.RouteProviderSignIn, "anthropic"), nil); status != http.StatusBadRequest {
		t.Errorf("a sign-in to anthropic = %d, want 400", status)
	}
}

// A sign-in that its provider ended is told to the Clients once the Run that
// found it has failed, though another provider stays connected.
func TestAnEndedSignInIsTold(t *testing.T) {
	t.Parallel()
	r, fake := signInRig(t)
	writeFile(t, r.h.cfg.GlobalDir, contract.KeyFile, "DEEPSEEK_API_KEY=k\n")
	fake.Set(chatgpttest.Settings{ExpiresIn: 1})
	var started contract.SignIn
	r.do(http.MethodPost, path(contract.RouteProviderSignIn, contract.ProviderChatGPT), nil, &started)
	fake.Approve(started.URL, nil)
	testkit.Eventually(t, "the sign-in to connect", func() bool { return r.providerOf(contract.ProviderChatGPT).Provider.Connected })
	s := r.create(t.TempDir())
	r.catalogOf()
	kinds := r.notices()
	fake.Set(chatgpttest.Settings{RefreshError: "invalid_grant"})
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "chatgpt/" + chatgpttest.Model}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s, want 202", status, code)
	}
	expect(t, kinds, contract.NoticeCatalog, "once the Run failed")
	if c := r.catalogOf(); !c.KeySet || r.providerOf(contract.ProviderChatGPT).Provider.Connected {
		t.Errorf("after the sign-in ended: a key %v, and ChatGPT still connected", c.KeySet)
	}
}

// stubSignIns are Models that start a sign-in as a test says, and do no more.
type stubSignIns struct {
	factoryModels

	start func(finished func(error)) (string, error)
}

func (s *stubSignIns) SignIn(_ context.Context, _ string, finished func(error)) (string, error) {
	return s.start(finished)
}

// A sign-in that fails to start says so, and the one before it still ends as it
// does, during that start or after it.
func TestAFailedStartLeavesTheSignInBeforeIt(t *testing.T) {
	t.Parallel()
	const url = "https://sign.in"
	pending := contract.SignIn{State: contract.SignInPending, URL: url}
	connected := contract.SignIn{State: contract.SignInConnected, URL: url}
	failed := contract.SignIn{State: contract.SignInFailed, URL: url, Message: "declined"}
	for _, tc := range []struct {
		name string
		// during says that the first sign-in ends while the second starts.
		during  bool
		outcome error
		want    contract.SignIn
	}{
		{"declined during the start", true, errors.New("declined"), failed},
		{"connected during the start", true, nil, connected},
		{"declined after the start", false, errors.New("declined"), failed},
		{"connected after the start", false, nil, connected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var finish func(error)
			stub := &stubSignIns{start: func(finished func(error)) (string, error) {
				finish = finished
				return url, nil
			}}
			r := newRig(t, nil, func(c *testConfig) { c.Models = stub })
			route := path(contract.RouteProviderSignIn, contract.ProviderChatGPT)
			var first contract.SignIn
			if status := r.do(http.MethodPost, route, nil, &first); status != http.StatusOK || first != pending {
				t.Fatalf("the first sign-in = %d %+v, want 200 and %+v", status, first, pending)
			}
			stub.start = func(func(error)) (string, error) {
				if tc.during {
					finish(tc.outcome)
				}
				return "", errors.New("no port is free")
			}
			if status, body := r.raw(http.MethodPost, route, nil); status != http.StatusInternalServerError {
				t.Errorf("the second sign-in = %d %s, want 500", status, body)
			}
			if !tc.during {
				if status, s := r.signInState(); status != http.StatusOK || s != pending {
					t.Errorf("state after the failed start = %d %+v, want 200 and %+v", status, s, pending)
				}
				finish(tc.outcome)
			}
			if status, s := r.signInState(); status != http.StatusOK || s != tc.want {
				t.Errorf("state = %d %+v, want 200 and %+v", status, s, tc.want)
			}
		})
	}
}

// serveSignIn starts a sign-in with a provider in the handler itself, and sends
// the answer once the handler returned.
func (r *rig) serveSignIn(id string) <-chan contract.SignIn {
	answer := make(chan contract.SignIn, 1)
	request := httptest.NewRequest(http.MethodPost, path(contract.RouteProviderSignIn, id), http.NoBody)
	go func() {
		recorder := httptest.NewRecorder()
		r.h.Handler().ServeHTTP(recorder, request)
		var s contract.SignIn
		_ = json.Unmarshal(recorder.Body.Bytes(), &s)
		answer <- s
	}()
	return answer
}

// Of two sign-ins of a provider that start at once, the one numbered last opens
// last, so the one that stays open is the one that counts. Another provider's
// does not wait for them.
func TestSignInsThatStartAtOnceOpenInTheirOrder(t *testing.T) {
	t.Parallel()
	const older, newer, apart = "https://sign.in/older", "https://sign.in/newer", "https://sign.in/apart"
	entered, release := make(chan struct{}), make(chan struct{})
	finish := func(error) {}
	// opens stops the sign-in under way, as Accounts does, and leaves its own open.
	opens := func(url string, finished func(error)) string {
		finish(errors.New("stopped by another sign-in"))
		finish = finished
		return url
	}
	stub := &stubSignIns{start: func(finished func(error)) (string, error) {
		close(entered)
		<-release
		return opens(older, finished), nil
	}}
	r := newRig(t, nil, func(c *testConfig) { c.Models = stub })
	open := sync.OnceFunc(func() { close(release) })
	t.Cleanup(open)

	first := r.serveSignIn(contract.ProviderChatGPT)
	testkit.Receive(t, "the first sign-in to start", entered)
	stub.start = func(func(error)) (string, error) { return apart, nil }
	if s := testkit.Receive(t, "the sign-in of another provider", r.serveSignIn("another")); s.URL != apart {
		t.Fatalf("the sign-in of another provider = %+v, want %s", s, apart)
	}
	stub.start = func(finished func(error)) (string, error) { return opens(newer, finished), nil }
	second := r.serveSignIn(contract.ProviderChatGPT)
	testkit.Eventually(t, "the second sign-in to wait its turn or to open", func() bool {
		_, opened := r.h.signIns.state(contract.ProviderChatGPT)
		return opened || r.h.signIns.opening.Users(contract.ProviderChatGPT) == 2
	})
	open()
	if s := testkit.Receive(t, "the first sign-in", first); s != (contract.SignIn{State: contract.SignInPending, URL: older}) {
		t.Errorf("the first sign-in = %+v, want %s, pending", s, older)
	}
	if s := testkit.Receive(t, "the second sign-in", second); s != (contract.SignIn{State: contract.SignInPending, URL: newer}) {
		t.Errorf("the second sign-in = %+v, want %s, pending", s, newer)
	}
	kinds := r.notices()
	finish(nil)
	if _, s := r.signInState(); s != (contract.SignIn{State: contract.SignInConnected, URL: newer}) {
		t.Fatalf("state once the open sign-in connected = %+v, want %s, connected", s, newer)
	}
	expect(t, kinds, contract.NoticeCatalog, "once the open sign-in connected")
}
