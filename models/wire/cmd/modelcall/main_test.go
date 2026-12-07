package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models/wiretest"
)

// The program calls a model over each wire API and prints the reply's text,
// with the key it read from the environment.
func TestTheProgramPrintsTheReplyOfEachWire(t *testing.T) {
	fake := wiretest.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	env := func(name string) string {
		if name == "LLM_API_KEY" {
			return "the-key"
		}
		return ""
	}
	for api, path := range map[string]string{
		wiretest.APIAnthropic: "/v1/messages",
		wiretest.APIResponses: "/v1/responses",
		wiretest.APIChat:      "/v1/chat/completions",
	} {
		var out bytes.Buffer
		err := run(context.Background(), []string{"-wire", api, "-endpoint", server.URL + path, "-model", "a-model", "-key-env", "LLM_API_KEY", "hello"}, &out, env)
		if err != nil || out.String() != "fake: hello\n" {
			t.Errorf("%s: printed %q, %v", api, out.String(), err)
		}
	}
	requests := fake.Requests()
	if len(requests) != 3 {
		t.Fatalf("%d requests, want 3", len(requests))
	}
	for _, request := range requests {
		if sent := request.Header.Get("X-Api-Key") + request.Header.Get("Authorization"); !strings.Contains(sent, "the-key") {
			t.Errorf("%s: the request carries no key: %v", request.API, request.Header)
		}
	}
}

// A mistake in the arguments is said before any request is made.
func TestTheProgramRefusesArgumentsThatCannotWork(t *testing.T) {
	none := func(string) string { return "" }
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"an unknown wire", []string{"-wire", "telegraph", "-endpoint", "https://llm.example.com/v1", "-model", "m", "hello"}, "telegraph"},
		{"no prompt", []string{"-endpoint", "https://llm.example.com/v1", "-model", "m"}, "prompt"},
		{"no endpoint", []string{"-model", "m", "hello"}, "endpoint"},
		{"no model", []string{"-endpoint", "https://llm.example.com/v1", "hello"}, "Name"},
		{"an empty key", []string{"-endpoint", "https://llm.example.com/v1", "-model", "m", "-key-env", "LLM_API_KEY", "hello"}, "LLM_API_KEY"},
	} {
		var out bytes.Buffer
		err := run(context.Background(), c.args, &out, none)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error that names %q", c.name, err, c.want)
		}
		if out.Len() != 0 {
			t.Errorf("%s: printed %q", c.name, out.String())
		}
	}
}
