package sameorigin

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestRedirectsStayOnTheServer(t *testing.T) {
	t.Parallel()
	errRefused := errors.New("refused")
	for _, c := range []struct {
		base, to string
		want     error
	}{
		{"https://h.example/a", "https://h.example/b", nil},
		{"https://h.example", "HTTPS://H.Example:443/b", nil},
		{"http://h.example:80", "http://h.example/b", nil},
		{"https://h.example", "http://h.example/b", errRefused},
		{"https://h.example", "https://h.example:8443/b", errRefused},
		{"https://h.example", "https://evil.example/b", errRefused},
		{"https://h.example%zz", "https://h.example/b", errRefused},
	} {
		to, err := url.Parse(c.to)
		if err != nil {
			t.Fatal(err)
		}
		check := Redirects(c.base, func(*url.URL) error { return errRefused })
		if got := check(&http.Request{URL: to}, nil); !errors.Is(got, c.want) {
			t.Errorf("from %s to %s = %v, want %v", c.base, c.to, got, c.want)
		}
	}
}

func TestRedirectsEnd(t *testing.T) {
	t.Parallel()
	const base = "https://h.example"
	to, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	check := Redirects(base, func(*url.URL) error { return nil })
	if err := check(&http.Request{URL: to}, make([]*http.Request, maxRedirects-1)); err != nil {
		t.Errorf("the last redirect = %v", err)
	}
	if err := check(&http.Request{URL: to}, make([]*http.Request, maxRedirects)); err == nil {
		t.Error("a redirect after the last was followed")
	}
}
