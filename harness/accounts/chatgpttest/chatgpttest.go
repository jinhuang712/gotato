// Package chatgpttest is a fake of OpenAI for tests of Sign in with
// ChatGPT: the authorization server (authorize, token, keys) and the plan's
// API (models, responses), over HTTP, with a browser that approves a
// sign-in. It holds no real credential and reaches no network.
package chatgpttest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// The values the fake issues.
const (
	// ClientID is the client a first registration is issued.
	ClientID = "oaiapp_test"
	// Subject is the account the ID tokens name.
	Subject = "user-test"
	// Email is the email the ID tokens name.
	Email = "person@example.test"
	// FullScope is every scope a sign-in asks for, all granted.
	FullScope = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
	// Model is the model the plan lists.
	Model = "gpt-test-sol"
	// keyID is the kid of the signing key.
	keyID = "k1"
	// keyBits is the size of the signing key.
	keyBits = 2048
)

// Settings set how the fake answers.
type Settings struct {
	// Scope is the scope the token endpoint grants. Empty is FullScope.
	Scope string
	// ExpiresIn is the life of an access token, in seconds. Zero is 3600.
	ExpiresIn int
	// RefreshError, when set, refuses every refresh with this OAuth code.
	RefreshError string
	// Nonce, when set, replaces the nonce in the ID tokens issued.
	Nonce string
}

// Server is the fake.
type Server struct {
	*httptest.Server

	t   testing.TB
	key *rsa.PrivateKey

	mu        sync.Mutex
	settings  Settings
	codes     map[string]grant
	access    map[string]bool
	refresh   string
	issued    int
	refreshes int
	seen      []string
}

// Set changes how the fake answers the requests to come.
func (s *Server) Set(c Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = c
}

// grant is what an authorization code was issued for.
type grant struct {
	challenge, redirect, nonce, client string
}

// New starts a fake, closed when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{t: t, key: key, codes: map[string]grant{}, access: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", s.keys)
	mux.HandleFunc("POST /api/accounts/oauth/token", s.token)
	mux.HandleFunc("GET /v1/models", s.models)
	mux.HandleFunc("POST /v1/responses", s.responses)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// Issuer is the fake's authorization server.
func (s *Server) Issuer() string { return s.URL }

// API is the base of the fake's plan API.
func (s *Server) API() string { return s.URL + "/v1" }

// Approve plays the person's browser on an authorize URL: it checks the
// request, issues a code and follows the callback, with edit changing the
// callback's query first when it is not nil. It returns the callback's
// status.
func (s *Server) Approve(authorize string, edit func(url.Values)) int {
	s.t.Helper()
	u, err := url.Parse(authorize)
	if err != nil {
		s.t.Fatal(err)
	}
	q := u.Query()
	for _, name := range []string{"client_id", "ext_agent_host_id", "redirect_uri", "state", "nonce", "code_challenge"} {
		if q.Get(name) == "" {
			s.t.Errorf("the authorize URL has no %s", name)
		}
	}
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != FullScope || q.Get("resource") != s.API() {
		s.t.Errorf("the authorize URL asks %v", q)
	}
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
		s.t.Errorf("redirect_uri = %s, want the loopback address", q.Get("redirect_uri"))
	}
	client := q.Get("client_id")
	if client == "dynamic_agent_client" {
		client = ClientID
	}
	code := fmt.Sprintf("code-%d", time.Now().UnixNano())
	s.mu.Lock()
	s.codes[code] = grant{challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri"), nonce: q.Get("nonce"), client: client}
	s.mu.Unlock()
	back := url.Values{"code": {code}, "state": {q.Get("state")}, "scope": {FullScope}}
	if q.Get("client_id") == "dynamic_agent_client" {
		back.Set("client_id", ClientID)
	}
	if edit != nil {
		edit(back)
	}
	resp, err := http.Get(q.Get("redirect_uri") + "?" + back.Encode())
	if err != nil {
		s.t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

// Seen are the Authorization headers of the requests to responses.
func (s *Server) Seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

// Refreshes counts the refreshes the token endpoint answered.
func (s *Server) Refreshes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshes
}

// keys answers the JWKS.
func (s *Server) keys(w http.ResponseWriter, _ *http.Request) {
	pub := s.key.PublicKey
	writeJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
		"kid": keyID, "kty": "RSA", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

// token answers the token endpoint: a code exchange or a refresh.
func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.Form.Get("resource") != s.API() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.Form.Get("grant_type") {
	case "authorization_code":
		s.exchange(w, r.Form)
	case "refresh_token":
		if s.settings.RefreshError != "" || r.Form.Get("refresh_token") != s.refresh || r.Form.Get("client_id") != ClientID {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": orDefault(s.settings.RefreshError, "invalid_grant")})
			return
		}
		s.refreshes++
		s.issue(w, ClientID, "")
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
	}
}

// exchange answers a code once, for the client, the redirect and the verifier
// it was given to; the caller holds mu.
func (s *Server) exchange(w http.ResponseWriter, form url.Values) {
	g, ok := s.codes[form.Get("code")]
	delete(s.codes, form.Get("code"))
	sum := sha256.Sum256([]byte(form.Get("code_verifier")))
	if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge || form.Get("redirect_uri") != g.redirect || form.Get("client_id") != g.client {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	s.issue(w, g.client, g.nonce)
}

// issue answers a new access and refresh token, and an ID token when nonce
// is set; the caller holds mu.
func (s *Server) issue(w http.ResponseWriter, client, nonce string) {
	s.issued++
	access, refresh := fmt.Sprintf("access-%d", s.issued), fmt.Sprintf("refresh-%d", s.issued)
	s.access[access], s.refresh = true, refresh
	answer := map[string]any{
		"access_token": access, "refresh_token": refresh, "token_type": "Bearer",
		"expires_in": orZero(s.settings.ExpiresIn, 3600), "scope": orDefault(s.settings.Scope, FullScope),
	}
	if nonce != "" {
		answer["id_token"] = s.idToken(client, orDefault(s.settings.Nonce, nonce))
	}
	writeJSON(w, http.StatusOK, answer)
}

// SetRefreshToken makes the endpoint's current refresh token one a test
// wrote itself, as if issued by an earlier refresh.
func (s *Server) SetRefreshToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh = token
}

// idToken is an ID token for client, signed with the fake's key.
func (s *Server) idToken(client, nonce string) string {
	now := time.Now().Unix()
	header := segment(map[string]string{"alg": "RS256", "kid": keyID, "typ": "JWT"})
	claims := segment(map[string]any{
		"iss": s.Issuer(), "aud": client, "sub": Subject, "email": Email,
		"iat": now, "exp": now + 3600, "nonce": nonce,
	})
	digest := sha256.Sum256([]byte(header + "." + claims))
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		s.t.Error(err)
	}
	return header + "." + claims + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// models answers the plan's model list to a current access token.
func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": []map[string]any{
		{"slug": Model, "display_name": "GPT Test Sol", "visibility": "list", "context_window": 272000,
			"supported_reasoning_levels": []map[string]string{{"effort": "low"}, {"effort": "high"}}},
		{"slug": "gpt-hidden", "display_name": "Hidden", "visibility": "hide"},
	}})
}

// responses answers a stream that says "pong", and records the
// Authorization header.
func (s *Server) responses(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.seen = append(s.seen, r.Header.Get("Authorization"))
	s.mu.Unlock()
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "unauthorized"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range []string{
		`{"type":"response.created","response":{"model":"` + Model + `"}}`,
		`{"type":"response.output_text.delta","output_index":0,"delta":"pong"}`,
		`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":3,"output_tokens":1}}}`,
	} {
		_, _ = io.WriteString(w, "data: "+event+"\n\n")
	}
}

// authorized reports whether r carries a current access token.
func (s *Server) authorized(r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
}

// segment is a value as a base64url JWT segment.
func segment(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// writeJSON answers with v as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// orDefault is value, or fallback when value is empty.
func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// orZero is value, or fallback when value is zero.
func orZero(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}
