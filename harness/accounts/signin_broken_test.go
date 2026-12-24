package accounts

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/accounts/chatgpttest"
	"github.com/jinhuang712/gotato/models/provider"
)

// breaks leaves text that does not parse in the file of the sign-in.
func (r *planRig) breaks() {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, chatGPTFile), []byte("{"), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// A Run goes by the same reading of a broken file as the catalog: the sign-in
// that shows as connected serves it, and a token that is due is renewed, which
// writes the file whole again.
func TestABrokenFileServesARunAsItServesTheCatalog(t *testing.T) {
	r := newPlanRig(t)
	r.signIn()
	m := r.a.Model("chatgpt/"+chatgpttest.Model, "")
	if p, _ := r.a.Provider(provider.ChatGPT); !p.Provider.Connected {
		t.Fatal("the provider is not connected")
	}
	r.breaks()
	if p, _ := r.a.Provider(provider.ChatGPT); !p.Provider.Connected || len(r.a.Catalog().Problems) != 1 {
		t.Errorf("connected %v with the problems %q, want it connected with one", p.Provider.Connected, r.a.Catalog().Problems)
	}
	if text, err := say(t, m); err != nil || text != "pong" {
		t.Errorf("a token that lasts = %q, %v", text, err)
	}
	held := r.a.files.signIn.known().Value
	held.HostID, held.ExpiresAt = "h", time.Now().Add(time.Minute)
	keep(t, r.dir, held)
	r.a.Catalog()
	r.breaks()
	if text, err := say(t, m); err != nil || text != "pong" || r.fake.Refreshes() != 1 {
		t.Errorf("a token that is due = %q, %v, after %d renewals", text, err, r.fake.Refreshes())
	}
	if rec := r.record(); rec.AccessToken != "access-2" || rec.HostID != "h" {
		t.Errorf("the file holds %q of host %q", rec.AccessToken, rec.HostID)
	}
}

// A sign-in replaces a file that does not parse, also one that this program
// never read well.
func TestASignInReplacesABrokenFile(t *testing.T) {
	r := newPlanRig(t)
	r.breaks()
	authorize, done := r.start()
	if status := r.fake.Approve(authorize, nil); status != http.StatusOK {
		t.Fatalf("callback = %d", status)
	}
	if err := r.outcome(done); err != nil {
		t.Fatal(err)
	}
	if rec := r.record(); !rec.signedIn() || rec.HostID == "" {
		t.Errorf("record = %+v, want it signed in", rec)
	}
	if problems := r.a.Catalog().Problems; len(problems) != 0 {
		t.Errorf("problems = %q", problems)
	}
	host := r.record().HostID
	r.breaks()
	if again := r.signIn(); again.Get("ext_agent_host_id") != host {
		t.Errorf("the next sign-in names the host %q, want %q", again.Get("ext_agent_host_id"), host)
	}
}
