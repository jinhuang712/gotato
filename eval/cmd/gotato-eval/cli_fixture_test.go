package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIFixtureRejectsProxyAndToolDirectives(t *testing.T) {
	h := &heldRun{}
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodConnect, "external.invalid:443", http.NoBody),
		httptest.NewRequest(http.MethodPost, "http://external.invalid/v1/messages", http.NoBody),
		httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"messages":[{"role":"user","content":"[quirk:load=foo]"}]}`)),
		httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"messages":[{"role":"user","content":"\u0075se-tool"}]}`)),
	} {
		req.Header.Set("x-api-key", "isolated-eval")
		out := httptest.NewRecorder()
		h.serveModel(out, req)
		if out.Code < 400 {
			t.Errorf("accepted %s %s", req.Method, req.URL)
		}
	}
}
