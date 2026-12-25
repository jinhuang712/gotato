package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models/catalog"
)

// chatGPTFile is the file of the configuration directory that holds the
// sign-in with ChatGPT: its client, its tokens and the plan's models.
const chatGPTFile = "chatgpt.json"

// The process that holds the lock on renewalLock renews the sign-in. The lock of
// the settings files is not held for it, since it lasts over a request.
const (
	renewalLock     = ".chatgpt-renewal.lock"
	renewalLockMode = 0o600
)

const (
	// chatGPTName is the name of the ChatGPT provider as the person reads it.
	chatGPTName = "ChatGPT plan"
	// openAIProvider is the catalog's provider whose facts the plan's models
	// take where it has them.
	openAIProvider = "openai"
)

const (
	// refreshBefore is how long before its expiry an access token is renewed.
	refreshBefore = 5 * time.Minute
	// defaultTokenLife is the life of an access token whose answer names none.
	defaultTokenLife = time.Hour
)

// signInRecord is what chatGPTFile holds: the client the sign-in registered,
// the host it runs on, the account, its tokens and the plan's models.
type signInRecord struct {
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
func (r *signInRecord) signedIn() bool { return r.RefreshToken != "" }

// key is the provider's key: the access token while signed in.
func (r *signInRecord) key() string {
	if !r.signedIn() {
		return ""
	}
	return r.AccessToken
}

// due reports whether the access token is within refreshBefore of its
// expiry.
func (r *signInRecord) due() bool { return time.Until(r.ExpiresAt) <= refreshBefore }

// served is what a request with the access token of the record meets after its
// renewal failed with err, nil when it did not fail: nothing while the token
// lasts, else a failure that may pass.
func (r *signInRecord) served(err error) error {
	if err == nil || r.lasts() {
		return nil
	}
	return &renewalError{cause: err}
}

// lasts reports whether the access token is one that serves still.
func (r *signInRecord) lasts() bool { return time.Now().Before(r.ExpiresAt) }

// take puts a token answer into the record: the tokens, their expiry and the
// scopes granted.
func (r *signInRecord) take(t tokens, now time.Time) {
	r.AccessToken, r.RefreshToken = t.Access, t.Refresh
	life := defaultTokenLife
	if t.ExpiresIn > 0 {
		life = time.Duration(t.ExpiresIn) * time.Second
	}
	r.ExpiresAt = now.Add(life).UTC()
	if t.Scope != "" {
		r.Scopes = strings.Fields(t.Scope)
	}
}

// signOut drops the tokens, and keeps the client and the account for the next
// sign-in.
func (r *signInRecord) signOut() {
	r.AccessToken, r.RefreshToken, r.ExpiresAt = "", "", time.Time{}
}

// provider is the ChatGPT provider of the record, on the plan's API at api:
// its models are the ones the plan listed, each with the facts of the
// catalog's OpenAI model of that name put over the list's. The facts keep the
// API's rates, so a Run's cost reads as the API would charge it, though the
// plan pays.
func (r *signInRecord) provider(api string, openai map[string]catalog.Model) catalog.Provider {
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

// errUnparsed is why a text of the file is no record.
//
// [SECURITY] the parse error could quote the file, which holds tokens.
var errUnparsed = errors.New("it does not parse")

// signInFile is chatGPTFile of a configuration directory, with what it said
// last. The program alone writes it, and whole, so a text that does not parse
// is nobody's edit and holds nothing to keep: what the file said last stands
// for it, and the next change writes that in its place.
type signInFile struct {
	file settingsfile.File
	last settingsfile.Kept[signInRecord]
}

// signInFileIn is the file of the sign-in in the configuration directory dir.
func signInFileIn(dir string) *signInFile {
	return &signInFile{file: settingsfile.In(dir, chatGPTFile)}
}

// read is the record as the file stands, an empty one when it is not there.
func (f *signInFile) read() (signInRecord, error) {
	text, err := f.file.Text()
	if err != nil {
		return signInRecord{}, err
	}
	return f.parse(text)
}

// known is what is known of the record now.
func (f *signInFile) known() settingsfile.Reading[signInRecord] { return f.last.Read(f.read) }

// held is the record that a change would meet, which is what the file said last
// when it does not parse. With an error, which says what is wrong with the
// file, no change can be made, or nothing is known of the record.
func (f *signInFile) held() (signInRecord, error) {
	now := f.known()
	if now.Unknown == nil && errors.Is(now.Problem, errUnparsed) {
		return now.Value, nil
	}
	return now.Value, now.Problem
}

// change lets edit change the record, one change at a time among the processes
// that share the directory, and returns the record written.
func (f *signInFile) change(edit func(*signInRecord)) (signInRecord, error) {
	var r signInRecord
	err := f.file.Edit(func(text []byte) ([]byte, error) {
		var err error
		if r, err = f.parse(text); err != nil {
			r = f.known().Value
		}
		edit(&r)
		raw, err := json.MarshalIndent(r, "", "  ")
		return append(raw, '\n'), err
	})
	return r, err
}

// holdRenewal waits until no other process renews the sign-in, and keeps the
// others waiting until release.
//
// [DATA-LOSS] a refresh token rotates: a server that sees one twice may end the sign-in.
func (f *signInFile) holdRenewal() (release func(), err error) {
	return filelock.Acquire(filepath.Join(filepath.Dir(f.file.Path()), renewalLock), renewalLockMode)
}

// parse is the record that text holds.
func (f *signInFile) parse(text []byte) (signInRecord, error) {
	var r signInRecord
	if len(text) > 0 && json.Unmarshal(text, &r) != nil {
		return signInRecord{}, fmt.Errorf("read %s: %w", f.file.Path(), problem.FileError{Path: f.file.Path(), Err: errUnparsed})
	}
	return r, nil
}
