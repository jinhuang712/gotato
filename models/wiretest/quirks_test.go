package wiretest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models/wiretest"
)

func TestUnknownDirectiveAndBadValuesAreA400(t *testing.T) {
	for _, api := range apis {
		for _, text := range []string{"hi [quirk:overflw]", "hi [quirk:delay=soon]", "hi [quirk:cached]", "hi [quirk:cut-after-text=x]"} {
			srv := httptest.NewServer(wiretest.New())
			r := post(t, srv, api.path, nil, api.body(text, nil))
			srv.Close()
			if r.status != 400 || !strings.Contains(r.body, "fakemodel:") {
				t.Errorf("%s %q: %d %s", api.name, text, r.status, r.body)
			}
		}
	}
}

func TestOverflowIsRefusedInEachProvidersWords(t *testing.T) {
	want := map[string][]string{
		wiretest.APIAnthropic: {`"type":"invalid_request_error"`, "prompt is too long: 210001 tokens > 200000 maximum"},
		wiretest.APIResponses: {`"code":"context_length_exceeded"`, "Your input exceeds the context window of this model."},
		wiretest.APIChat:      {`"code":"context_length_exceeded"`, "This model's maximum context length is 200000 tokens. However, your messages resulted in 210001 tokens."},
		wiretest.APIGemini:    {`"status":"INVALID_ARGUMENT"`, "The input token count (210001) exceeds the maximum number of tokens allowed (200000)."},
	}
	for _, api := range apis {
		t.Run(api.name, func(t *testing.T) {
			g := wiretest.New()
			srv := httptest.NewServer(g)
			defer srv.Close()
			r := post(t, srv, api.path, nil, api.body("hi [quirk:overflow]", nil))
			if r.status != 400 {
				t.Fatalf("%d %s", r.status, r.body)
			}
			for _, w := range want[api.name] {
				if !strings.Contains(r.body, w) {
					t.Errorf("refusal lacks %q: %s", w, r.body)
				}
			}
			if got := g.Requests(); got[0].Outcome != "refused" || got[0].UserText != "hi" || got[0].Quirks["overflow"] != "" {
				t.Errorf("recorded %+v", got[0])
			}
		})
	}
}

func TestOverflowOnceThenAnswers(t *testing.T) {
	for _, api := range apis {
		srv := httptest.NewServer(wiretest.New())
		first := post(t, srv, api.path, nil, api.body("hi [quirk:overflow=once]", nil))
		second := post(t, srv, api.path, nil, api.body("hi [quirk:overflow=once]", nil))
		srv.Close()
		if first.status != 400 || second.status != 200 {
			t.Errorf("%s: %d then %d", api.name, first.status, second.status)
		}
	}
}

func TestARequestPastTheWindowIsRefusedAndAMaxTokensPastTheLimitIsNotAnOverflow(t *testing.T) {
	for _, api := range apis {
		srv := httptest.NewServer(wiretest.New(wiretest.WithWindow(300), wiretest.WithMaxOutput(500)))
		long := post(t, srv, api.path, nil, api.body(strings.Repeat("word ", 400), map[string]any{"max_tokens": 100}))
		if long.status != 400 || !strings.Contains(long.body, "too long") && !strings.Contains(long.body, "context") && !strings.Contains(long.body, "maximum number of tokens") {
			t.Errorf("%s long: %d %s", api.name, long.status, long.body)
		}
		extra := map[string]any{"max_tokens": 99999, "max_output_tokens": 99999}
		if api.name == wiretest.APIAnthropic {
			delete(extra, "max_output_tokens")
		}
		big := post(t, srv, api.path, nil, api.body("hi", extra))
		srv.Close()
		lower := strings.ToLower(big.body)
		if big.status != 400 || !strings.Contains(lower, "99999") || strings.Contains(lower, "context") || strings.Contains(lower, "too long") || strings.Contains(lower, "maximum number of tokens") {
			t.Errorf("%s max_tokens: %d %s", api.name, big.status, big.body)
		}
	}
}

func TestMidstreamOverflow(t *testing.T) {
	want := map[string]string{
		wiretest.APIAnthropic: `"stop_reason":"model_context_window_exceeded"`,
		wiretest.APIResponses: `"type":"error"`,
		wiretest.APIChat:      `"code":"context_length_exceeded"`,
		wiretest.APIGemini:    `"status":"INVALID_ARGUMENT"`,
	}
	for _, api := range apis {
		srv := httptest.NewServer(wiretest.New())
		r := post(t, srv, api.path, nil, api.body("hi [quirk:overflow-midstream]", nil))
		failed := post(t, srv, "/v1/responses", nil, apis[1].body("hi [quirk:overflow-midstream=failed]", nil))
		srv.Close()
		if r.status != 200 || !strings.Contains(r.body, want[api.name]) || strings.Contains(r.body, "response.completed") {
			t.Errorf("%s: %d %s", api.name, r.status, r.body)
		}
		if !strings.Contains(r.body, "fake") && !strings.Contains(r.body, "f") {
			t.Error("no text before the overflow")
		}
		if !strings.Contains(failed.body, "response.failed") || !strings.Contains(failed.body, "context_length_exceeded") {
			t.Errorf("failed variant: %s", failed.body)
		}
	}
}

func TestCutAfterTextAndInArgumentsThenAnswers(t *testing.T) {
	for _, api := range apis {
		srv := httptest.NewServer(wiretest.New())
		for _, text := range []string{"a long enough question [quirk:cut-after-text]", "use-tool [quirk:cut-in-args]"} {
			body := api.body(text, map[string]any{"tools": echoTools(api.name)})
			cut := post(t, srv, api.path, nil, body)
			if cut.err == nil {
				t.Errorf("%s %q: the stream was not cut: %s", api.name, text, cut.body)
			}
			if !strings.Contains(cut.body, "data:") {
				t.Errorf("%s %q: nothing before the cut", api.name, text)
			}
			again := post(t, srv, api.path, nil, body)
			if again.err != nil || again.status != 200 || !strings.Contains(again.body, "echo") && !strings.Contains(again.body, "fake") {
				t.Errorf("%s %q: second try %v %d", api.name, text, again.err, again.status)
			}
		}
		srv.Close()
	}
}

func TestDelayHonorsCancellation(t *testing.T) {
	srv := httptest.NewServer(wiretest.New())
	defer srv.Close()
	for _, api := range apis {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		b, _ := json.Marshal(api.body("hi [quirk:delay=30s]", nil))
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+api.path, bytes.NewReader(b))
		authorize(req)
		start := time.Now()
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_, err = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
		}
		cancel()
		if err == nil || time.Since(start) > 5*time.Second {
			t.Errorf("%s: err %v after %v", api.name, err, time.Since(start))
		}
	}
	// A short delay is waited for.
	start := time.Now()
	if r := post(t, srv, apis[0].path, nil, apis[0].body("hi [quirk:delay=200ms]", nil)); r.status != 200 || time.Since(start) < 200*time.Millisecond {
		t.Errorf("short delay: %d after %v", r.status, time.Since(start))
	}
}
