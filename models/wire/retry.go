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
// Retry says how often and how long to wait.
type Retry struct {
	// Max is how many times a request is sent again after the first attempt.
	// Zero turns retries off, and so does the zero Retry.
	Max int
	// Backoff is the first wait, which grows linearly with the attempt and
	// carries up to 25% of jitter, so a fleet recovering from one outage does
	// not retry in lockstep. A provider's Retry-After or retry-after-ms wins
	// over it. With Max above 0, zero means DefaultRetry.Backoff.
	Backoff time.Duration
	// MaxWait caps every wait, a provider's Retry-After included: a provider
	// that asks for an hour does not hold a Run for one. With Max above 0, zero
	// means DefaultRetry.MaxWait.
	MaxWait time.Duration
}

// DefaultRetry is the Retry a Client uses unless WithRetry says otherwise:
// 2 retries, from 200 milliseconds, never waiting more than 60 seconds. Treat
// it as a constant.
var DefaultRetry = Retry{Max: defaultRetryMax, Backoff: defaultRetryBackoff, MaxWait: defaultRetryMaxWait}

// The settings of DefaultRetry.
const (
	defaultRetryMax     = 2
	defaultRetryBackoff = 200 * time.Millisecond
	defaultRetryMaxWait = 60 * time.Second
)

// WithRetry sets the Client's Retry. WithRetry(Retry{}) turns retries off.
func WithRetry(retry Retry) Option {
	return func(o *options) { o.retry = retry }
}

// checked refuses a Retry that cannot work and fills the zero fields of one that
// retries.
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
// from 1: the Backoff, which grows with n, or what the provider asked for in
// header, never more than MaxWait.
func (r Retry) wait(n int, header http.Header) time.Duration {
	if delay, asked := retryAfter(header); asked {
		return min(delay, r.MaxWait)
	}
	if r.Backoff > r.MaxWait/time.Duration(n) {
		return r.MaxWait
	}
	return min(withJitter(r.Backoff*time.Duration(n)), r.MaxWait)
}

// jitterDivisor sets the most jitter a backoff takes: a quarter of it.
const jitterDivisor = 4

// withJitter adds up to 25% to a backoff so a fleet recovering from the same
// outage does not retry in lockstep. The delay never shrinks below the base.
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
