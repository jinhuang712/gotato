package mcppool

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const maxMCPRedirects = 10

var defaultSchemePort = map[string]string{"http": "80", "https": "443"}

func sameOriginRedirect(base *url.URL) func(*http.Request, []*http.Request) error {
	baseOrigin := originKey(base)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxMCPRedirects {
			return errors.New("mcp: stopped after 10 redirects")
		}
		if baseOrigin == "" || originKey(req.URL) != baseOrigin {
			return fmt.Errorf("mcp: refused cross-origin redirect to %s", req.URL.Host)
		}
		return nil
	}
}

func originKey(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme + "://" + strings.ToLower(u.Hostname()) + ":" + cmp.Or(u.Port(), defaultSchemePort[scheme])
}
