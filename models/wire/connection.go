package wire

import (
	"net"
	"net/http"
	"time"
)

// Connection is the second layer of a Client: how to reach the model and as
// whom, whatever wire is spoken over it. Only the Endpoint is required.
type Connection struct {
	// Endpoint is the complete URL requests are posted to, with its path.
	// Gotato keeps no table of providers' addresses or paths.
	Endpoint string
	// APIKey is the credential, handed to the wire in Call.APIKey to put where
	// its protocol wants one. Empty sends none, which keyless local servers
	// rely on. A credential that is not a static key (a signed request, a
	// token that expires) goes in the RoundTripper of HTTPClient, as for MCP.
	APIKey string
	// CacheKeyHeader, when set, sends each request's cache key in this HTTP
	// header, for a provider that routes its prompt cache by a session header
	// such as "session-id". A wire may also put the key in the body.
	CacheKeyHeader string
	// Headers are sent with every request. They are applied under the wire's
	// own headers, so they cannot replace the credential, the content type or
	// the stream negotiation. User-Agent defaults to gotato.
	Headers map[string]string
	// HTTPClient sends the requests. Nil is one made by NewHTTPClient, with
	// 10 seconds to connect and 60 seconds until the response headers. A client
	// you pass keeps its own timeouts, proxy and transport. A redirect is not
	// followed unless its CheckRedirect says so.
	HTTPClient *http.Client
}

// senderOf is the client that sends the requests: a copy of the one given, or
// one with the defaults, that follows no redirect of its own accord.
func senderOf(given *http.Client) *http.Client {
	if given == nil {
		given = NewHTTPClient(defaultConnectTimeout, defaultResponseHeaderTimeout)
	}
	own := *given
	if own.CheckRedirect == nil {
		// [SECURITY] net/http sends the body and every key it does not know, such as x-api-key, on to whatever host a redirect names.
		own.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return &own
}

// The timeouts of the HTTP client this package makes when Connection.HTTPClient
// is nil.
const (
	defaultConnectTimeout        = 10 * time.Second
	defaultResponseHeaderTimeout = 60 * time.Second
	// dialKeepAlive is the keep-alive period of the client's connections.
	dialKeepAlive = 30 * time.Second
	// idleConnTimeout is how long an idle connection stays in the pool.
	idleConnTimeout = 90 * time.Second
)

// NewHTTPClient returns an HTTP client with timeouts on it, so a stalled
// upstream cannot hold a Run open forever: connect bounds opening a
// connection (the dial and the TLS handshake, each), and header bounds the
// wait for the response headers after the request is sent. A model behind a
// proxy that sends headers only with its first token may need more. A zero
// duration sets no bound. After headers arrive, the stream is bounded by the
// caller's context and the client's stream idle timeout (default 5 minutes;
// see WithStreamIdleTimeout).
//
// [LIMITATION] the client speaks HTTP/1.1, because a Transport with a dialer of its own does not try HTTP/2 unless told to.
func NewHTTPClient(connect, header time.Duration) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: connect, KeepAlive: dialKeepAlive}).DialContext,
			TLSHandshakeTimeout:   connect,
			ResponseHeaderTimeout: header,
			ExpectContinueTimeout: time.Second,
			IdleConnTimeout:       idleConnTimeout,
		},
	}
}
