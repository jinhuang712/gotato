package accounts

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"time"
)

const (
	// callbackPath is the path of the loopback callback.
	callbackPath = "/auth/callback"
	// callbackHeaderTimeout bounds how long the callback listener waits for a
	// request's headers.
	callbackHeaderTimeout = 10 * time.Second
	// callbackCloseTimeout bounds how long the end of an attempt waits for the
	// page the browser still reads.
	callbackCloseTimeout = 10 * time.Second
	// randomBytes is the size of each random value of an attempt: the state,
	// the nonce and the PKCE verifier.
	randomBytes = 32
)

// attempt is one sign-in under way, from the listener it opens to the file it
// writes.
type attempt struct {
	openAI openAI
	file   *signInFile
	// known is the record the attempt began with: a returning sign-in uses its
	// client and must be of its account.
	known signInRecord

	state, nonce, verifier string
	// redirect is the URL the browser comes back to, which listener serves.
	redirect string
	listener net.Listener
	// callbacks takes what the browser brought back.
	callbacks chan callback
}

// callback is what the browser brought back.
type callback struct {
	code, clientID, oauthError string
	// reply takes the outcome, which the callback's page shows.
	reply chan error
}

// newAttempt opens a free port of 127.0.0.1 for the callback of a sign-in that
// begins with the record known; run closes it.
func (s *signIn) newAttempt(known signInRecord) (*attempt, error) {
	// [SECURITY] the callback listens on the loopback address alone, never "localhost", which may resolve elsewhere.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("accounts: listen for the ChatGPT callback: %w", err)
	}
	return &attempt{
		openAI: s.openAI, file: s.file, known: known,
		state: randomValue(), nonce: randomValue(), verifier: randomValue(),
		redirect: "http://" + listener.Addr().String() + callbackPath, listener: listener,
		callbacks: make(chan callback),
	}, nil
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

// run serves the callback until the browser returns or ctx ends, and returns
// the outcome of the sign-in.
func (a *attempt) run(ctx context.Context) error {
	ctx, end := context.WithCancel(ctx)
	defer end()
	server := &http.Server{Handler: a.handler(ctx), ReadHeaderTimeout: callbackHeaderTimeout}
	go func() { _ = server.Serve(a.listener) }()
	err := a.finish(ctx)
	// A second callback, which nothing takes any more, learns that the sign-in has ended.
	end()
	// [LIVENESS] the callback's page is written before the listener goes, within a bound.
	closing, stop := context.WithTimeout(context.WithoutCancel(ctx), callbackCloseTimeout)
	defer stop()
	if server.Shutdown(closing) != nil {
		_ = server.Close()
	}
	return err
}

// finish waits for the browser and completes the sign-in.
func (a *attempt) finish(ctx context.Context) error {
	select {
	case cb := <-a.callbacks:
		err := a.complete(ctx, cb)
		if err != nil && ctx.Err() != nil {
			err = endOf(ctx)
		}
		cb.reply <- err
		return err
	case <-ctx.Done():
		return endOf(ctx)
	}
}

// endOf says why the ended ctx of a sign-in ended it.
func endOf(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errSignInTimedOut
	}
	return errSignInStopped
}

// handler serves the callback: it refuses a state that is not the
// attempt's, hands the rest to the sign-in and shows its outcome.
func (a *attempt) handler(ctx context.Context) http.Handler {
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
		case a.callbacks <- cb:
		case <-ctx.Done():
			page(w, http.StatusConflict, "This sign-in has ended. Start it again from Gotato.")
			return
		}
		if err := <-cb.reply; err != nil {
			page(w, http.StatusBadRequest, "ChatGPT was not connected: "+err.Error())
			return
		}
		page(w, http.StatusOK, "ChatGPT is connected. You can close this window.")
	})
	return mux
}

// page answers the browser with one line of text.
func page(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "<!doctype html><title>Gotato</title><p>"+html.EscapeString(text)+"</p>\n")
}

// complete exchanges the code of a callback for tokens, checks them, lists
// the plan's models and writes the file.
func (a *attempt) complete(ctx context.Context, cb callback) error {
	clientID, err := a.client(cb)
	if err != nil {
		return err
	}
	got, err := a.openAI.exchange(ctx, a, clientID, cb.code)
	if err != nil {
		return err
	}
	if err := got.check(); err != nil {
		return err
	}
	who, err := a.openAI.verify(ctx, got.ID, idWants{client: clientID, nonce: a.nonce})
	if err != nil {
		return err
	}
	if a.known.ClientID != "" && a.known.Subject != "" && who.subject != a.known.Subject {
		return errOtherAccount
	}
	offered, err := a.openAI.models(ctx, got.Access)
	if err != nil {
		return err
	}
	_, err = a.file.change(func(r *signInRecord) {
		r.ClientID, r.Subject, r.Models = clientID, who.subject, offered
		r.Email = cmp.Or(who.email, r.Email)
		r.take(got, time.Now())
	})
	return err
}

// client is the client ID the code is exchanged with: the issued one the
// callback names on a first registration, else the one the attempt began
// with, which the callback may leave out but must not change.
func (a *attempt) client(cb callback) (string, error) {
	issued := a.known.ClientID
	switch {
	case cb.oauthError == "access_denied":
		return "", errSignInDeclined
	case cb.oauthError != "":
		return "", fmt.Errorf("accounts: ChatGPT refused the sign-in: %s", oauthCode(cb.oauthError))
	case cb.code == "":
		return "", errors.New("accounts: the ChatGPT callback holds no code")
	case issued != "" && cb.clientID != "" && cb.clientID != issued:
		return "", errors.New("accounts: ChatGPT returned a client other than this sign-in's")
	case issued == "" && (cb.clientID == "" || cb.clientID == registrationClient):
		return "", errors.New("accounts: the ChatGPT registration returned no client; sign in again")
	}
	return cmp.Or(issued, cb.clientID), nil
}
