package harness

import (
	"net/http"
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
