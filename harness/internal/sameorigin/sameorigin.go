// Package sameorigin keeps the requests of an HTTP client that carry a
// person's keys on the server they were meant for.
package sameorigin

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// maxRedirects is the cap net/http has for a client with no CheckRedirect.
const maxRedirects = 10

// schemePorts are the ports of a URL that names none.
var schemePorts = map[string]string{"http": "80", "https": "443"}

// Redirects is an http.Client's CheckRedirect that follows a redirect only to
// the scheme, the host and the port of base. refuse is the client's answer to
// any other. A base that does not parse is the origin of nothing, so every
// redirect from it is refused.
//
// [SECURITY] the headers and the body of a request can hold keys, and net/http sends most of them again to whatever host a redirect names.
func Redirects(base string, refuse func(to *url.URL) error) func(*http.Request, []*http.Request) error {
	from, err := url.Parse(base)
	return func(r *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		if err != nil || originOf(from) != originOf(r.URL) {
			return refuse(r.URL)
		}
		return nil
	}
}

// origin is what two URLs of one server share.
type origin struct{ scheme, host, port string }

func originOf(u *url.URL) origin {
	scheme := strings.ToLower(u.Scheme)
	return origin{scheme: scheme, host: strings.ToLower(u.Hostname()), port: cmp.Or(u.Port(), schemePorts[scheme])}
}
