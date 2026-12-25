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
	file    *signInFile
	timeout time.Duration

	// mu guards what follows.
	mu sync.Mutex
	// stop stops the last sign-in begun, which does nothing to one that ended;
	// nil before the first.
	stop context.CancelFunc
	// renewing is the renewal under way, nil when there is none.
	//
	// [CONCURRENCY] a refresh token rotates: two refreshes at once would spend it twice and lose the sign-in.
	renewing *renewal
}

// renewal is one renewal of the sign-in, which every Run that needs it waits
// for.
type renewal struct {
	// done is closed once it is over, and err is then its outcome.
	done chan struct{}
	err  error
}

// newSignIn is the sign-in of cfg, kept in file.
func newSignIn(cfg ChatGPTConfig, file *signInFile) *signIn {
	return &signIn{
		openAI: openAI{
			issuer: strings.TrimRight(cmp.Or(cfg.Issuer, defaultIssuer), "/"),
			api:    strings.TrimRight(cmp.Or(cfg.API, defaultAPI), "/"),
		},
		file:    file,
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

// renew sees to an access token that serves a request: one that is due is
// renewed, by the renewal under way when there is one. A caller waits for it no
// longer than ctx. The error is errSignInAgain when the person must sign in
// again, and a renewalError when another try may succeed.
func (s *signIn) renew(ctx context.Context) error {
	if held := s.file.known().Value; held.signedIn() && !held.due() {
		return nil
	}
	shared := s.renewal(ctx)
	select {
	case <-shared.done:
		return shared.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// renewal is the renewal under way, or one that it starts with the values of
// ctx.
func (s *signIn) renewal(ctx context.Context) *renewal {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.renewing != nil {
		return s.renewing
	}
	started := &renewal{done: make(chan struct{})}
	s.renewing = started
	// [DATA-LOSS] a server that answers has spent the old refresh token, so the end of the Run that asked first does not end the renewal; openAIRequestTimeout does.
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer close(started.done)
		started.err = s.renewFile(ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.renewing = nil
	}()
	return started
}

// settle returns once no renewal is under way, or with the end of ctx.
func (s *signIn) settle(ctx context.Context) error {
	s.mu.Lock()
	under := s.renewing
	s.mu.Unlock()
	if under == nil {
		return nil
	}
	select {
	case <-under.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// spend marks the access token as due, though its time is not over: the plan's
// API refused it. A token that another one replaced meanwhile changes nothing.
func (s *signIn) spend(access string) error {
	_, err := s.file.change(func(r *signInRecord) {
		if r.AccessToken == access {
			r.ExpiresAt = time.Time{}
		}
	})
	return err
}

// renewFile renews the access token the file holds when it is due, and writes
// the file. One process renews at a time: the next one waits, and uses what the
// one before it wrote. A token that lasts is used though it could not be renewed.
func (s *signIn) renewFile(ctx context.Context) error {
	held, due, err := s.toRenew()
	if !due {
		return err
	}
	release, err := s.file.holdRenewal()
	if err != nil {
		return held.served(err)
	}
	defer release()
	sent, due, err := s.toRenew()
	if !due {
		return err
	}
	got, refused := s.openAI.refresh(ctx, sent)
	if refused != nil && !unusable(refused) {
		return sent.served(refused)
	}
	return s.keepAnswer(sent, got, refused)
}

// toRenew is the record as the file holds it, and whether its access token is due
// and can be renewed. When it is not, err says why nothing serves a request, and
// is nil while the token does.
func (s *signIn) toRenew() (held signInRecord, due bool, err error) {
	held, err = s.file.held()
	switch {
	case err != nil && held.lasts():
		return held, false, nil
	case err != nil:
		// [DATA-LOSS] a refresh token is not spent for one that may find no file to stand in.
		return held, false, err
	case !held.signedIn():
		return held, false, errSignInAgain
	}
	due = held.due()
	return held, due, nil
}

// keepAnswer writes what the refresh token of sent was answered with: the
// tokens got, or refused, which signs the person out.
func (s *signIn) keepAnswer(sent signInRecord, got tokens, refused error) error {
	_, err := s.file.change(func(r *signInRecord) {
		switch {
		case r.signedIn() && r.RefreshToken != sent.RefreshToken:
			// [DATA-LOSS] another process signed in meanwhile; its tokens are kept.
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
