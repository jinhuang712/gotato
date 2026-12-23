package accounts

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The words of Sign in with ChatGPT.
const (
	// registrationClient is the client ID of a first registration. It is
	// never saved.
	registrationClient = "dynamic_agent_client"
	// agentName is the name the person sees the agent under on a first
	// registration.
	agentName = "Gotato"
	// planScope is the scope that lets a token use the person's plan.
	planScope = "chatgpt.tokens.use.direct"
	// signInScopes are every scope a sign-in asks for.
	signInScopes = "openid profile email offline_access resource.invoke " + planScope
	// callbackPath is the path of the loopback callback.
	callbackPath = "/auth/callback"
	// listedVisibility is the visibility of a model the plan offers in a
	// picker.
	listedVisibility = "list"
)

// randomBytes is the size of each random value of an attempt: the state,
// the nonce and the PKCE verifier.
const randomBytes = 32

// callbackHeaderTimeout bounds how long the callback listener waits for a
// request's headers.
const callbackHeaderTimeout = 10 * time.Second

// attempt is one sign-in under way: its random values and its callback.
type attempt struct {
	state, nonce, verifier string
	redirect               string
	// clientID is the issued client of a returning sign-in, empty on a
	// first registration.
	clientID string
	// subject is the account a returning sign-in must be.
	subject string
}

// callback is what the browser brought back.
type callback struct {
	code, clientID, oauthError string
	// reply takes the outcome, which the callback's page shows.
	reply chan error
}

// randomValue is a fresh random value, base64url without padding.
func randomValue() string {
	b := make([]byte, randomBytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// challengeOf is the S256 PKCE challenge of a verifier.
func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// begin starts a sign-in: it keeps the host ID, listens on a free port of
// 127.0.0.1, and returns the URL the person opens. The sign-in goes on in
// the background until the browser returns, ctx ends or the Timeout passes,
// and then finished is called with its outcome. A sign-in already under way
// is stopped.
func (p *plan) begin(ctx context.Context, finished func(error)) (string, error) {
	r, err := p.prepare()
	if err != nil {
		return "", err
	}
	a := attempt{state: randomValue(), nonce: randomValue(), verifier: randomValue(), clientID: r.ClientID, subject: r.Subject}
	// [SECURITY] the callback listens on the loopback address alone, never "localhost", which may resolve elsewhere.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("accounts: listen for the ChatGPT callback: %w", err)
	}
	a.redirect = fmt.Sprintf("http://127.0.0.1:%d%s", listener.Addr().(*net.TCPAddr).Port, callbackPath)
	// [LIVENESS] a sign-in the person never finishes ends at the Timeout, and with the Daemon.
	ctx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	p.mu.Lock()
	if p.signing != nil {
		p.signing()
	}
	p.signing = cancel
	p.mu.Unlock()
	callbacks := make(chan callback)
	server := &http.Server{Handler: a.handler(ctx, callbacks), ReadHeaderTimeout: callbackHeaderTimeout}
	go func() { _ = server.Serve(listener) }()
	go func() {
		err := p.finish(ctx, a, callbacks)
		// [LIVENESS] the callback's page is written before the listener goes, within a bound.
		closing, stop := context.WithTimeout(context.Background(), callbackHeaderTimeout)
		_ = server.Shutdown(closing)
		stop()
		cancel()
		finished(err)
	}()
	return p.authorizeURL(r, a), nil
}

// prepare reads the file and keeps a host ID in it, made once for this
// machine.
func (p *plan) prepare() (planRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := readPlan(p.dir)
	if err != nil {
		return planRecord{}, err
	}
	if r.HostID == "" {
		r.HostID = newHostID()
		if err := writePlan(p.dir, r); err != nil {
			return planRecord{}, err
		}
	}
	return r, nil
}

// authorizeURL is the URL the person opens to sign in: a first registration
// with the agent's name, or a returning sign-in with the issued client.
func (p *plan) authorizeURL(r planRecord, a attempt) string {
	q := url.Values{
		"client_id":             {cmp.Or(a.clientID, registrationClient)},
		"ext_agent_host_id":     {r.HostID},
		"response_type":         {"code"},
		"redirect_uri":          {a.redirect},
		"scope":                 {signInScopes},
		"resource":              {p.cfg.API},
		"state":                 {a.state},
		"nonce":                 {a.nonce},
		"code_challenge_method": {"S256"},
		"code_challenge":        {challengeOf(a.verifier)},
	}
	if a.clientID == "" {
		q.Set("agent_name_hint", agentName)
	} else if r.Email != "" {
		q.Set("login_hint", r.Email)
	}
	return p.cfg.Issuer + "/api/accounts/authorize?" + q.Encode()
}

// handler serves the callback: it refuses a state that is not the
// attempt's, hands the rest to the sign-in and shows its outcome.
func (a attempt) handler(ctx context.Context, callbacks chan<- callback) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+callbackPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		// [SECURITY] a callback whose state is not this attempt's is someone else's, and changes nothing.
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(a.state)) != 1 {
			page(w, http.StatusBadRequest, "This is not the sign-in Gotato started. Start it again from Gotato.")
			return
		}
		cb := callback{code: q.Get("code"), clientID: q.Get("client_id"), oauthError: q.Get("error"), reply: make(chan error, 1)}
		select {
		case callbacks <- cb:
		case <-ctx.Done():
			page(w, http.StatusConflict, "This sign-in has ended. Start it again from Gotato.")
			return
		}
		select {
		case err := <-cb.reply:
			if err != nil {
				page(w, http.StatusBadRequest, "ChatGPT was not connected: "+err.Error())
				return
			}
			page(w, http.StatusOK, "ChatGPT is connected. You can close this window.")
		case <-ctx.Done():
			page(w, http.StatusConflict, "This sign-in has ended. Start it again from Gotato.")
		}
	})
	return mux
}

// page answers the browser with one line of text.
func page(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "<!doctype html><title>Gotato</title><p>"+html.EscapeString(text)+"</p>\n")
}

// finish waits for the browser and completes the sign-in.
func (p *plan) finish(ctx context.Context, a attempt, callbacks <-chan callback) error {
	select {
	case cb := <-callbacks:
		err := p.complete(ctx, a, cb)
		cb.reply <- err
		return err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errSignInTimedOut
		}
		return errSignInStopped
	}
}

// complete exchanges the code of a callback for tokens, checks them, lists
// the plan's models and writes the file.
func (p *plan) complete(ctx context.Context, a attempt, cb callback) error {
	clientID, err := a.client(cb)
	if err != nil {
		return err
	}
	t, err := p.token(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {cb.code},
		"code_verifier": {a.verifier}, "redirect_uri": {a.redirect}, "resource": {p.cfg.API},
	})
	if err != nil {
		return err
	}
	if err := t.complete(); err != nil {
		return err
	}
	who, err := p.verifyIDToken(ctx, t.IDToken, clientID, a.nonce)
	if err != nil {
		return err
	}
	if a.clientID != "" && a.subject != "" && who.Subject != a.subject {
		return errOtherAccount
	}
	listed, err := p.listModels(ctx, t.AccessToken)
	if err != nil {
		return err
	}
	return p.save(clientID, who, t, listed)
}

// complete is an error when the answer lacks what a sign-in needs: the right to
// use the plan, and the tokens that renew it and say whose it is.
func (t tokenAnswer) complete() error {
	if !slices.Contains(strings.Fields(t.Scope), planScope) {
		return errNoPlanScope
	}
	if t.RefreshToken == "" || t.IDToken == "" {
		return errors.New("accounts: the ChatGPT sign-in returned no refresh token or no ID token")
	}
	return nil
}

// client is the client ID the code is exchanged with: the issued one the
// callback names on a first registration, else the one the attempt began
// with, which the callback may leave out but must not change.
func (a attempt) client(cb callback) (string, error) {
	if cb.oauthError != "" {
		if cb.oauthError == "access_denied" {
			return "", errSignInDeclined
		}
		return "", fmt.Errorf("accounts: ChatGPT refused the sign-in: %s", oauthCode(cb.oauthError))
	}
	if cb.code == "" {
		return "", errors.New("accounts: the ChatGPT callback holds no code")
	}
	if a.clientID == "" {
		if cb.clientID == "" || cb.clientID == registrationClient {
			return "", errors.New("accounts: the ChatGPT registration returned no client; sign in again")
		}
		return cb.clientID, nil
	}
	if cb.clientID != "" && cb.clientID != a.clientID {
		return "", errors.New("accounts: ChatGPT returned a client other than this sign-in's")
	}
	return a.clientID, nil
}

// save writes the sign-in to the file, keeping its host ID.
func (p *plan) save(clientID string, who identity, t tokenAnswer, listed []planModel) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := readPlan(p.dir)
	if err != nil {
		return err
	}
	r.ClientID, r.Subject, r.Models = clientID, who.Subject, listed
	r.Email = cmp.Or(who.Email, r.Email)
	r.take(t, time.Now())
	return writePlan(p.dir, r)
}

// modelList is the answer of the plan's models route.
type modelList struct {
	Models []struct {
		Slug        string `json:"slug"`
		DisplayName string `json:"display_name"`
		Visibility  string `json:"visibility"`
		Window      int    `json:"context_window"`
		Efforts     []struct {
			Effort string `json:"effort"`
		} `json:"supported_reasoning_levels"`
	} `json:"models"`
}

// listModels is the models the plan offers the account, in its order.
func (p *plan) listModels(ctx context.Context, access string) ([]planModel, error) {
	list, err := p.fetchModelList(ctx, access)
	if err != nil {
		return nil, err
	}
	out := list.offered()
	if len(out) == 0 {
		return nil, errors.New("accounts: the ChatGPT plan offers no model to this account")
	}
	return out, nil
}

// fetchModelList asks the plan's models route for its answer.
func (p *plan) fetchModelList(ctx context.Context, access string) (modelList, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.API+"/models", nil)
	if err != nil {
		return modelList{}, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := chatGPTHTTP.Do(req)
	if err != nil {
		return modelList{}, fmt.Errorf("accounts: list the ChatGPT plan's models: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, answerBytes))
	var list modelList
	if err != nil || resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &list) != nil {
		return modelList{}, fmt.Errorf("accounts: the ChatGPT plan's models could not be listed (%d)", resp.StatusCode)
	}
	return list, nil
}

// offered is the models of the answer that a picker offers, in its order.
func (l modelList) offered() []planModel {
	var out []planModel
	for _, m := range l.Models {
		if m.Slug == "" || (m.Visibility != "" && m.Visibility != listedVisibility) {
			continue
		}
		pm := planModel{ID: m.Slug, Name: m.DisplayName, Window: m.Window}
		for _, e := range m.Efforts {
			pm.Efforts = append(pm.Efforts, e.Effort)
		}
		out = append(out, pm)
	}
	return out
}
