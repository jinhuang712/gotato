package accounts

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"uuid"
)

// The defaults of a ChatGPTConfig: OpenAI's own.
const (
	defaultIssuer        = "https://auth.openai.com"
	defaultAPI           = "https://api.openai.com/v1"
	defaultSignInTimeout = 10 * time.Minute
)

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

// signIn is the person's sign-in with ChatGPT: it begins one, and renews the
// one its file holds.
type signIn struct {
	openAI  openAI
	file    signInFile
	timeout time.Duration

	// renewing is held by the one renewal under way.
	//
	// [CONCURRENCY] a refresh token rotates: two refreshes at once would spend it twice and lose the sign-in.
	renewing sync.Mutex

	mu sync.Mutex
	// stop stops the last sign-in begun, which does nothing to one that ended;
	// nil before the first, and guarded by mu.
	stop context.CancelFunc
}

// newSignIn is the sign-in of cfg, kept in the configuration directory dir.
func newSignIn(cfg ChatGPTConfig, dir string) *signIn {
	return &signIn{
		openAI: openAI{
			issuer: strings.TrimRight(cmp.Or(cfg.Issuer, defaultIssuer), "/"),
			api:    strings.TrimRight(cmp.Or(cfg.API, defaultAPI), "/"),
		},
		file:    signInFileIn(dir),
		timeout: cmp.Or(cfg.Timeout, defaultSignInTimeout),
	}
}

// begin starts a sign-in and returns the URL the person opens. The sign-in goes
// on in the background until the browser returns, ctx ends or the timeout
// passes, and then finished is called with its outcome. A sign-in already under
// way is stopped.
func (s *signIn) begin(ctx context.Context, finished func(error)) (string, error) {
	known, err := s.file.change(func(r *signInRecord) {
		// The host ID is made once for this machine, and names it from then on.
		r.HostID = cmp.Or(r.HostID, "urn:uuid:"+uuid.NewV4().String())
	})
	if err != nil {
		return "", err
	}
	a, err := s.newAttempt(known)
	if err != nil {
		return "", err
	}
	// [LIVENESS] a sign-in the person never finishes ends at the timeout, and with the Daemon.
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	s.replace(cancel)
	go func() {
		defer cancel()
		finished(a.run(ctx))
	}()
	return s.openAI.authorizeURL(a), nil
}

// replace makes stop the one that stops the sign-in under way, and stops the
// one before it.
func (s *signIn) replace(stop context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.stop()
	}
	s.stop = stop
}

// renew sees to an access token that serves a request: it renews the one the
// file holds when it is due, and writes the file. A token that another process
// renewed is used as it is, and so is one that lasts though it could not be
// renewed. The error is errSignInAgain when the person must sign in again, and
// a renewalFailure when another try may succeed.
//
// [LIMITATION] two processes that renew at once can both send the same refresh token: the file's lock is not held over the network.
func (s *signIn) renew(ctx context.Context) error {
	s.renewing.Lock()
	defer s.renewing.Unlock()
	sent, err := s.file.read()
	switch {
	case err != nil:
		return err
	case !sent.signedIn():
		return errSignInAgain
	case !sent.due():
		return nil
	}
	got, refused := s.openAI.refresh(ctx, sent)
	if refused != nil && !unusable(refused) {
		return sent.served(refused)
	}
	_, err = s.file.change(func(r *signInRecord) {
		switch {
		case r.signedIn() && r.RefreshToken != sent.RefreshToken:
			// [DATA-LOSS] another process renewed the sign-in or signed in meanwhile; its tokens are kept.
			refused = nil
		case refused != nil:
			r.signOut()
		default:
			r.take(got, time.Now())
		}
	})
	if refused != nil {
		return errors.Join(errSignInAgain, refused, err)
	}
	return sent.served(err)
}
