package accounts

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/models/catalog"
)

// chatGPTFile is the file of the configuration directory that holds the
// sign-in with ChatGPT: its client, its tokens and the plan's models.
const chatGPTFile = "chatgpt.json"

// chatGPTFileMode is the mode of chatGPTFile: the person's only.
const chatGPTFileMode = 0o600

// chatGPTName is the name of the ChatGPT provider as the person reads it.
const chatGPTName = "ChatGPT plan"

// The defaults of a ChatGPTConfig: OpenAI's own.
const (
	defaultIssuer        = "https://auth.openai.com"
	defaultAPI           = "https://api.openai.com/v1"
	defaultSignInTimeout = 10 * time.Minute
)

// refreshBefore is how long before its expiry an access token is renewed.
const refreshBefore = 5 * time.Minute

// defaultTokenLife is the life of an access token whose answer names none.
const defaultTokenLife = time.Hour

// openAIProvider is the catalog's provider whose facts the plan's models
// take where it has them.
const openAIProvider = "openai"

// answerBytes is the most of an answer of OpenAI that is read.
const answerBytes = 1 << 20

// oauthCodeBytes is the most of an OAuth error code that is kept.
const oauthCodeBytes = 64

// chatGPTHTTP sends the requests of a sign-in and of a refresh.
//
// [LIVENESS] a request that hangs never holds the refresh lock, or a Run, for longer than this.
var chatGPTHTTP = &http.Client{Timeout: chatGPTRequestTimeout}

// chatGPTRequestTimeout bounds one request of a sign-in or a refresh.
const chatGPTRequestTimeout = 30 * time.Second

// ChatGPTConfig is where Sign in with ChatGPT and the plan's API are
// reached. The zero value is OpenAI's.
type ChatGPTConfig struct {
	// Issuer is the authorization server: its authorize, token and key
	// URLs are under it, and an ID token must name it as its issuer.
	// Empty is https://auth.openai.com.
	Issuer string
	// API is the base of the plan's API, where its models are listed and
	// its responses streamed, and the resource its tokens are issued for.
	// Empty is https://api.openai.com/v1.
	API string
	// Timeout bounds a sign-in from its start to its end. Zero is 10
	// minutes.
	Timeout time.Duration
}

// withDefaults is c with OpenAI's values where it states none.
func (c ChatGPTConfig) withDefaults() ChatGPTConfig {
	c.Issuer = strings.TrimRight(cmp.Or(c.Issuer, defaultIssuer), "/")
	c.API = strings.TrimRight(cmp.Or(c.API, defaultAPI), "/")
	c.Timeout = cmp.Or(c.Timeout, defaultSignInTimeout)
	return c
}

// planRecord is chatGPTFile: the client the sign-in registered, the host it
// runs on, the account, its tokens and the plan's models.
type planRecord struct {
	ClientID     string      `json:"client_id,omitempty"`
	HostID       string      `json:"ext_agent_host_id,omitempty"`
	Subject      string      `json:"subject,omitempty"`
	Email        string      `json:"email,omitempty"`
	Scopes       []string    `json:"scopes,omitempty"`
	AccessToken  string      `json:"access_token,omitempty"`
	RefreshToken string      `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time   `json:"expires_at,omitzero"`
	Models       []planModel `json:"models,omitempty"`
}

// planModel is a model the plan listed at the sign-in, with the facts the
// list gave.
type planModel struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Window  int      `json:"window,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
}

// signedIn reports whether the record holds a sign-in that can be renewed.
func (r planRecord) signedIn() bool { return r.RefreshToken != "" }

// key is the provider's key: the access token while signed in.
func (r planRecord) key() string {
	if !r.signedIn() {
		return ""
	}
	return r.AccessToken
}

// due reports whether the access token is within refreshBefore of its
// expiry.
func (r planRecord) due() bool { return time.Until(r.ExpiresAt) <= refreshBefore }

// provider is the ChatGPT provider of the record, on the plan's API at api:
// its models are the ones the plan listed, each with the facts of the
// catalog's OpenAI model of that name put over the list's. The facts keep the
// API's rates, so a Run's cost reads as the API would charge it, though the
// plan pays.
func (r planRecord) provider(api string, openai map[string]catalog.Model) catalog.Provider {
	p := catalog.Provider{Name: chatGPTName, Wire: catalog.WireResponses, Endpoint: api + "/responses", Models: map[string]catalog.Model{}}
	for _, m := range r.Models {
		facts := catalog.Model{Name: m.Name, Window: m.Window, Efforts: m.Efforts}
		if known, ok := openai[m.ID]; ok {
			known.Wire, known.Endpoint = "", ""
			facts = facts.Over(known)
		}
		p.Models[m.ID] = facts
	}
	return p
}

// readPlan reads chatGPTFile of dir; a missing file is an empty record.
func readPlan(dir string) (planRecord, error) {
	if dir == "" {
		return planRecord{}, nil
	}
	path := filepath.Join(dir, chatGPTFile)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return planRecord{}, nil
	}
	if err != nil {
		return planRecord{}, fmt.Errorf("read %s: %w", path, err)
	}
	var r planRecord
	if json.Unmarshal(raw, &r) != nil {
		// [SECURITY] the parse error could quote the file, which holds tokens.
		return planRecord{}, fmt.Errorf("read %s: it does not parse", path)
	}
	return r, nil
}

// writePlan writes chatGPTFile of dir whole, the person's only.
func writePlan(dir string, r planRecord) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("provider: encode %s: %w", chatGPTFile, err)
	}
	return writeWhole(filepath.Join(dir, chatGPTFile), append(raw, '\n'), chatGPTFileMode)
}

// newHostID is a host ID of this machine: a random UUID, version 4, as a
// URN.
func newHostID() string {
	b := make([]byte, uuidBytes)
	_, _ = rand.Read(b)
	b[uuidVersionAt] = b[uuidVersionAt]&uuidVersionMask | uuidVersion4
	b[uuidVariantAt] = b[uuidVariantAt]&uuidVariantMask | uuidVariantRFC
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// The bytes of a random UUID, version 4 (RFC 9562), and the bits that say
// its version and variant.
const (
	uuidBytes       = 16
	uuidVersionAt   = 6
	uuidVersionMask = 0x0f
	uuidVersion4    = 0x40
	uuidVariantAt   = 8
	uuidVariantMask = 0x3f
	uuidVariantRFC  = 0x80
)

// plan is the person's sign-in with ChatGPT: its file, and the one sign-in
// or refresh that changes it at a time.
type plan struct {
	cfg ChatGPTConfig
	dir string

	// mu keeps one change of the file at a time in this process.
	//
	// [CONCURRENCY] a refresh token rotates: two refreshes at once would spend it twice and lose the sign-in.
	mu sync.Mutex
	// signing stops the sign-in under way, nil when there is none; guarded
	// by mu.
	signing context.CancelFunc
}

// tokenAnswer is an answer of the token endpoint.
type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

// tokenError is a refusal of the token endpoint, with its OAuth code. It
// names no token.
type tokenError struct {
	Status int
	Code   string
}

func (e *tokenError) Error() string {
	return fmt.Sprintf("accounts: the ChatGPT token endpoint answered %d %s", e.Status, e.Code)
}

// unusableCodes are the codes by which the token endpoint says a refresh
// token can no longer be used, and the person must sign in again.
var unusableCodes = []string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused"}

// unusable reports whether err says the refresh token is spent.
func unusable(err error) bool {
	var te *tokenError
	return errors.As(err, &te) && slices.Contains(unusableCodes, te.Code)
}

// token posts form to the token endpoint and reads its answer.
func (p *plan) token(ctx context.Context, form url.Values) (tokenAnswer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.Issuer+"/api/accounts/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokenAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := chatGPTHTTP.Do(req)
	if err != nil {
		return tokenAnswer{}, fmt.Errorf("accounts: reach the ChatGPT token endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, answerBytes))
	if err != nil {
		return tokenAnswer{}, fmt.Errorf("accounts: read the ChatGPT token answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var refusal struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &refusal)
		// [SECURITY] only the OAuth code of the refusal is kept, never its body.
		return tokenAnswer{}, &tokenError{Status: resp.StatusCode, Code: oauthCode(refusal.Error)}
	}
	var t tokenAnswer
	// [SECURITY] the answer holds tokens, so a parse error is not quoted.
	if json.Unmarshal(raw, &t) != nil || t.AccessToken == "" {
		return tokenAnswer{}, errors.New("accounts: the ChatGPT token answer holds no access token")
	}
	return t, nil
}

// oauthCode is an OAuth error code as it may be shown: its letters, digits
// and underscores, at most oauthCodeBytes of them.
func oauthCode(code string) string {
	code = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			return r
		}
		return -1
	}, code)
	return code[:min(len(code), oauthCodeBytes)]
}

// take puts a token answer into the record: the tokens, their expiry and
// the scopes granted. A refresh that names no new refresh token keeps the
// old one.
func (r *planRecord) take(t tokenAnswer, now time.Time) {
	r.AccessToken = t.AccessToken
	r.RefreshToken = cmp.Or(t.RefreshToken, r.RefreshToken)
	life := defaultTokenLife
	if t.ExpiresIn > 0 {
		life = time.Duration(t.ExpiresIn) * time.Second
	}
	r.ExpiresAt = now.Add(life).UTC()
	if t.Scope != "" {
		r.Scopes = strings.Fields(t.Scope)
	}
}

// fresh renews the access token when it is within refreshBefore of its
// expiry, and writes the file. It reads the file under the lock first, so a
// token another process renewed is used as it is. A refresh refused as spent
// reads the file again and uses a newer token found there; only when there
// is none does it clear the tokens, so the provider shows as signed out.
//
// [LIMITATION] two processes (the Daemon and gotato) that refresh at the same instant can both send the same refresh token; the file holds no lock across processes, and the re-read covers every case but that one.
func (p *plan) fresh(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := readPlan(p.dir)
	if err != nil {
		return err
	}
	if !r.signedIn() {
		return errSignInAgain
	}
	if !r.due() {
		return nil
	}
	sent := r.RefreshToken
	t, err := p.token(ctx, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {r.ClientID}, "refresh_token": {sent}, "resource": {p.cfg.API},
	})
	if err == nil {
		r.take(t, time.Now())
		return writePlan(p.dir, r)
	}
	if !unusable(err) {
		return err
	}
	again, readErr := readPlan(p.dir)
	if readErr == nil && again.signedIn() && again.RefreshToken != sent {
		// [DATA-LOSS] another process renewed the sign-in meanwhile; its token is kept, not cleared.
		return nil
	}
	r.AccessToken, r.RefreshToken, r.ExpiresAt = "", "", time.Time{}
	return errors.Join(err, writePlan(p.dir, r))
}

// writeWhole writes data to a temporary file beside path and renames it
// over path, so the file is whole or as it was.
func writeWhole(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("provider: make %s: %w", dir, err)
	}
	// [DATA-LOSS] a half-written file never stays beside the person's own.
	if err := atomicfile.Write(path, data, mode); err != nil {
		return fmt.Errorf("provider: write %s: %w", path, err)
	}
	return nil
}
