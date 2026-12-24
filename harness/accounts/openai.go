package accounts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The words of a request to OpenAI that a sign-in and a refresh share.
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
	// listedVisibility is the visibility of a model the plan offers in a
	// picker.
	listedVisibility = "list"
)

const (
	// answerBytes is the most of an answer of OpenAI that is read.
	answerBytes = 1 << 20
	// oauthCodeBytes is the most of an OAuth error code that is kept.
	oauthCodeBytes = 64
	// openAIRequestTimeout bounds one request of a sign-in or a refresh.
	//
	// [LIVENESS] a request that hangs never holds a renewal, or the Runs and the end of the Daemon that wait for it, for longer than this.
	openAIRequestTimeout = 30 * time.Second
)

// openAIHTTP sends the requests of a sign-in and of a refresh, and follows no
// redirect.
//
// [SECURITY] net/http would send the form, with its refresh token or its code, again to whatever host a redirect names.
var openAIHTTP = &http.Client{
	Timeout:       openAIRequestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// openAI is OpenAI as a sign-in with ChatGPT asks it: its authorization server
// at issuer and the plan's API at api.
type openAI struct{ issuer, api string }

// refusal is an answer of OpenAI with another status than 200.
type refusal struct {
	// what names what was asked.
	what   string
	status int
	// code is the OAuth code of the answer, "" when it holds none.
	code string
}

func (e *refusal) Error() string {
	return strings.TrimSpace(fmt.Sprintf("accounts: %s answered %d %s", e.what, e.status, e.code))
}

// unusableCodes are the codes by which the token endpoint says a refresh
// token can no longer be used, and the person must sign in again.
var unusableCodes = []string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused"}

// unusable reports whether err says the refresh token is spent.
func unusable(err error) bool {
	refused, ok := errors.AsType[*refusal](err)
	return ok && slices.Contains(unusableCodes, refused.code)
}

// ask sends a request for what and reads its answer, of JSON, into answer. A
// redirect is a refusal, as any other status than 200.
func ask(req *http.Request, what string, answer any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := openAIHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("accounts: reach %s: %w", what, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, answerBytes))
	if err != nil {
		return fmt.Errorf("accounts: read the answer of %s: %w", what, err)
	}
	if resp.StatusCode != http.StatusOK {
		var oauth struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &oauth)
		// [SECURITY] only the OAuth code of a refusal is kept, never its body.
		return &refusal{what: what, status: resp.StatusCode, code: oauthCode(oauth.Error)}
	}
	if json.Unmarshal(raw, answer) != nil {
		// [SECURITY] the answer may hold tokens, so the parse error is not quoted.
		return fmt.Errorf("accounts: the answer of %s does not parse", what)
	}
	return nil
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

// authorizeURL is the URL the person opens to sign in: a first registration
// with the agent's name, or a returning sign-in with the issued client.
func (o openAI) authorizeURL(a *attempt) string {
	q := url.Values{
		"client_id":             {cmp.Or(a.known.ClientID, registrationClient)},
		"ext_agent_host_id":     {a.known.HostID},
		"response_type":         {"code"},
		"redirect_uri":          {a.redirect},
		"scope":                 {signInScopes},
		"resource":              {o.api},
		"state":                 {a.state},
		"nonce":                 {a.nonce},
		"code_challenge_method": {"S256"},
		"code_challenge":        {challengeOf(a.verifier)},
	}
	if a.known.ClientID == "" {
		q.Set("agent_name_hint", agentName)
	} else if a.known.Email != "" {
		q.Set("login_hint", a.known.Email)
	}
	return o.issuer + "/api/accounts/authorize?" + q.Encode()
}

// tokens is an answer of the token endpoint.
type tokens struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ID        string `json:"id_token"`
	ExpiresIn int    `json:"expires_in"`
	Scope     string `json:"scope"`
}

// check is an error when the answer lacks what a sign-in needs: the right to
// use the plan, and the tokens that renew it and say whose it is.
func (t tokens) check() error {
	if !slices.Contains(strings.Fields(t.Scope), planScope) {
		return errNoPlanScope
	}
	if t.Refresh == "" || t.ID == "" {
		return errors.New("accounts: the ChatGPT sign-in returned no refresh token or no ID token")
	}
	return nil
}

// exchange is the tokens for the code the browser brought back to a, issued to
// clientID.
func (o openAI) exchange(ctx context.Context, a *attempt, clientID, code string) (tokens, error) {
	return o.token(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code},
		"code_verifier": {a.verifier}, "redirect_uri": {a.redirect},
	})
}

// refresh is new tokens for the refresh token of r. An answer that names no
// new refresh token leaves the old one in use.
func (o openAI) refresh(ctx context.Context, r signInRecord) (tokens, error) {
	t, err := o.token(ctx, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {r.ClientID}, "refresh_token": {r.RefreshToken},
	})
	t.Refresh = cmp.Or(t.Refresh, r.RefreshToken)
	return t, err
}

// token posts form to the token endpoint, for tokens of the plan's API.
func (o openAI) token(ctx context.Context, form url.Values) (tokens, error) {
	form.Set("resource", o.api)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.issuer+"/api/accounts/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var t tokens
	if err := ask(req, "the ChatGPT token endpoint", &t); err != nil {
		return tokens{}, err
	}
	if t.Access == "" {
		return tokens{}, errors.New("accounts: the ChatGPT token answer holds no access token")
	}
	return t, nil
}

// signingKeys are the keys the issuer signs its ID tokens with. They come from
// the configured issuer alone, never from a URL a token names.
func (o openAI) signingKeys(ctx context.Context) ([]jwk, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.issuer+"/.well-known/jwks.json", http.NoBody)
	if err != nil {
		return nil, err
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	err = ask(req, "the ChatGPT signing keys", &set)
	return set.Keys, err
}

// models are the models the plan offers the account of an access token, in the
// order of its list.
func (o openAI) models(ctx context.Context, access string) ([]planModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.api+"/models", http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	var list modelList
	if err := ask(req, "the ChatGPT plan's list of models", &list); err != nil {
		return nil, err
	}
	offered := list.offered()
	if len(offered) == 0 {
		return nil, errors.New("accounts: the ChatGPT plan offers no model to this account")
	}
	return offered, nil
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

// offered is the models of the answer that a picker offers, in its order.
func (l modelList) offered() []planModel {
	var out []planModel
	for _, m := range l.Models {
		if m.Slug == "" || (m.Visibility != "" && m.Visibility != listedVisibility) {
			continue
		}
		offered := planModel{ID: m.Slug, Name: m.DisplayName, Window: m.Window}
		for _, e := range m.Efforts {
			offered.Efforts = append(offered.Efforts, e.Effort)
		}
		out = append(out, offered)
	}
	return out
}
