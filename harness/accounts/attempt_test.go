package accounts

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models/provider"
)

// A sign-in that ends while OpenAI is asked for its tokens says why it ended,
// as one that ends while the person is still in the browser does.
func TestASignInThatEndsInItsExchangeSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		stop    bool
		want    error
	}{
		{"stopped", signInWait, true, errSignInStopped},
		{"timed out", 200 * time.Millisecond, false, errSignInTimedOut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				close(asked)
				<-r.Context().Done()
			}))
			defer server.Close()
			a := New(Config{Dir: t.TempDir(), Getenv: env{}.get, CatalogDir: t.TempDir(), ChatGPT: ChatGPTConfig{Issuer: server.URL, Timeout: tc.timeout}})
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			done := make(chan error, 1)
			authorize, err := a.SignIn(ctx, provider.ChatGPT, func(err error) { done <- err })
			if err != nil {
				t.Fatal(err)
			}
			go returnFromBrowser(t, authorize)
			<-asked
			if tc.stop {
				stop()
			}
			if err := <-done; !errors.Is(err, tc.want) {
				t.Errorf("outcome = %v, want %v", err, tc.want)
			}
		})
	}
}

// returnFromBrowser follows the callback of an authorize URL with a code and
// an issued client.
func returnFromBrowser(tb testing.TB, authorize string) {
	tb.Helper()
	u, err := url.Parse(authorize)
	if err != nil {
		tb.Error(err)
		return
	}
	q := u.Query()
	back := url.Values{"code": {"c"}, "state": {q.Get("state")}, "client_id": {"issued"}}
	resp, err := http.Get(q.Get("redirect_uri") + "?" + back.Encode())
	if err != nil {
		tb.Error(err)
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}
