package wire

import (
	"errors"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
)

// Retry is the third layer of a Client: how often to send a request again,
// for a request that was refused or never sent, and for a stream cut off.
// What is worth sending again is the Classifier's to say (Verdict.Retryable);
// Retry says how often and how long to wait. Every wait carries up to 25% of
// jitter, so that callers a provider refused together do not come back together
// and use up what it takes at once: also a wait the provider named, which is the
// same for all of them.
type Retry struct {
	// Max is how many times a request is sent again after the first attempt.
	// Zero turns retries off, and so does the zero Retry.
	Max int
	// Backoff is the first wait, which grows linearly with the attempt. A
	// provider's Retry-After or retry-after-ms wins over it. With Max above 0,
	// zero means DefaultRetry.Backoff.
	Backoff time.Duration
	// MaxWait is the longest wait before its jitter. A provider that asks for a
	// longer one, such as one whose allowance is spent for the day, ends the
	// call at once: it would refuse the request that comes sooner too. With Max
	// above 0, zero means DefaultRetry.MaxWait.
	MaxWait time.Duration
}

// DefaultRetry is the Retry a Client uses unless WithRetry says otherwise:
// 2 retries, from 200 milliseconds up to a minute. Treat it as a constant.
var DefaultRetry = Retry{Max: 2, Backoff: 200 * time.Millisecond, MaxWait: time.Minute}

// WithRetry sets the Client's Retry. WithRetry(Retry{}) turns retries off.
func WithRetry(retry Retry) Option {
	return func(o *options) { o.retry = retry }
}

// checked returns r with its zero fields filled, when it retries at all, and
// refuses one that cannot work.
func (r Retry) checked() (Retry, error) {
	if r.Max < 0 || r.Backoff < 0 || r.MaxWait < 0 {
		return Retry{}, errors.New("model: Retry.Max, Backoff and MaxWait cannot be negative")
	}
	if r.Max == 0 {
		return Retry{}, nil
	}
	if r.Backoff == 0 {
		r.Backoff = DefaultRetry.Backoff
	}
	if r.MaxWait == 0 {
		r.MaxWait = DefaultRetry.MaxWait
	}
	return r, nil
}

// wait is how long to wait before the request is sent again for the nth time,
// from 1: what the provider asked for in header, or the Backoff, which grows
// with n up to MaxWait, and the jitter on top. It is not ok when the provider
// asked for longer than MaxWait.
func (r Retry) wait(n int, header http.Header) (delay time.Duration, ok bool) {
	delay, asked := retryAfter(header)
	switch {
	case asked && delay > r.MaxWait:
		return 0, false
	case !asked && r.Backoff < r.MaxWait/time.Duration(n):
		delay = r.Backoff * time.Duration(n)
	case !asked:
		delay = r.MaxWait
	}
	return withJitter(delay), true
}

// jitterDivisor sets the most jitter a wait takes: a quarter of it.
const jitterDivisor = 4

// withJitter is delay with its jitter, which only adds to it: a caller that came
// back before the time the provider named would be refused again.
func withJitter(delay time.Duration) time.Duration {
	return delay + rand.N(delay/jitterDivisor+1)
}

// retryAfter is the wait a provider asked for with retry-after-ms or
// Retry-After, a number of seconds or a date, and whether it asked for one.
func retryAfter(header http.Header) (time.Duration, bool) {
	if delay, err := time.ParseDuration(strings.TrimSpace(header.Get("retry-after-ms")) + "ms"); err == nil && delay >= 0 {
		return delay, true
	}
	value := strings.TrimSpace(header.Get("retry-after"))
	if delay, err := time.ParseDuration(value + "s"); err == nil && delay >= 0 {
		return delay, true
	}
	if when, err := http.ParseTime(value); err == nil {
		return max(time.Until(when), 0), true
	}
	return 0, false
}
