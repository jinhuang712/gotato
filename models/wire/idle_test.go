package wire

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func TestStalledStreamRetriesAfterIdleTimeout(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		if n == 1 {
			// Silent after headers: idle timeout must cut and retry.
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer func() {
		close(stop)
		srv.CloseClientConnections()
		srv.Close()
	}()

	c := newClientFor(t, ChatCompletions{}, srv.URL, modelOf(models.ModelFacts{}), WithRetry(quickRetry(2)), WithStreamIdleTimeout(120*time.Millisecond))

	events, err := collectEvents(t, open(t, context.Background(), c, hello()))
	if err != nil || textOf(events) != "ok" || hits.Load() != 2 {
		t.Fatalf("text=%q err=%v hits=%d, want ok after 2 hits", textOf(events), err, hits.Load())
	}
}

func TestMidStreamStallRespectsPartialRetryContract(t *testing.T) {
	t.Parallel()
	for _, listens := range []bool{false, true} {
		name := "no-listener"
		if listens {
			name = "with-listener"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stop := make(chan struct{})
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				if n == 1 {
					_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
					w.(http.Flusher).Flush()
					select {
					case <-r.Context().Done():
					case <-stop:
					}
					return
				}
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"full\"}}]}\n\n")
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			defer func() {
				close(stop)
				srv.CloseClientConnections()
				srv.Close()
			}()

			c := newClientFor(t, ChatCompletions{}, srv.URL, modelOf(models.ModelFacts{}), WithRetry(quickRetry(2)))
			c.streamIdle = 120 * time.Millisecond
			ctx := context.Background()
			var retried int
			if listens {
				ctx = models.WithModelRetryReporter(ctx, func(models.ModelRetry) { retried++ })
			}
			events, err := collectEvents(t, open(t, ctx, c, hello()))
			if listens {
				if err != nil || textOf(events) != "partialfull" || hits.Load() != 2 || retried != 1 {
					t.Fatalf("with listener: text=%q err=%v hits=%d retried=%d", textOf(events), err, hits.Load(), retried)
				}
				return
			}
			if err == nil || hits.Load() != 1 || !asModelError(t, err).Retryable() {
				t.Fatalf("without listener: err=%v hits=%d, want retryable error after 1 hit", err, hits.Load())
			}
		})
	}
}

func TestHeartbeatCommentsResetIdleTimeout(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		out := http.NewResponseController(w)
		_ = out.Flush()
		// Send keepalive comments every 40ms across 240ms (> 120ms idle limit).
		for range 6 {
			time.Sleep(40 * time.Millisecond)
			_, _ = io.WriteString(w, ": ping\n\n")
			_ = out.Flush()
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"alive\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := newClientFor(t, ChatCompletions{}, srv.URL, modelOf(models.ModelFacts{}), WithRetry(quickRetry(0)))
	c.streamIdle = 120 * time.Millisecond
	events, err := collectEvents(t, open(t, context.Background(), c, hello()))
	if err != nil || textOf(events) != "alive" {
		t.Fatalf("text=%q err=%v, want alive without idle timeout", textOf(events), err)
	}
}

func TestCallerCancelBeatsIdleTimeout(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer func() {
		close(stop)
		srv.CloseClientConnections()
		srv.Close()
	}()

	c := newClientFor(t, ChatCompletions{}, srv.URL, modelOf(models.ModelFacts{}), WithRetry(quickRetry(3)))
	c.streamIdle = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	st := open(t, ctx, c, hello())
	_, err := st.Recv(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

type ctxOnlyBody struct {
	ctx    context.Context
	closes *atomic.Int32
}

func (b ctxOnlyBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}
func (b ctxOnlyBody) Close() error {
	b.closes.Add(1)
	return nil
}

type ctxOnlyTransport struct {
	hits        atomic.Int32
	firstCloses atomic.Int32
}

func (tr *ctxOnlyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if tr.hits.Add(1) == 1 {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       ctxOnlyBody{ctx: req.Context(), closes: &tr.firstCloses},
		}, nil
	}
	body := "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: [DONE]\n\n"
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestIdleTimeoutCancelsRequestContextForCustomTransport(t *testing.T) {
	t.Parallel()
	tr := &ctxOnlyTransport{}
	c := newClientFor(t, ChatCompletions{}, "http://example.invalid", modelOf(models.ModelFacts{}),
		WithRetry(quickRetry(2)),
		WithStreamIdleTimeout(100*time.Millisecond),
	)
	c.httpClient = &http.Client{Transport: tr}
	events, err := collectEvents(t, open(t, context.Background(), c, hello()))
	if err != nil || textOf(events) != "ok" || tr.hits.Load() != 2 {
		t.Fatalf("text=%q err=%v hits=%d, want ok after 2 hits", textOf(events), err, tr.hits.Load())
	}
	if got := tr.firstCloses.Load(); got != 1 {
		t.Fatalf("first attempt body Close called %d times, want 1", got)
	}
}
