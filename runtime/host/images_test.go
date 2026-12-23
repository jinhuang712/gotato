package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// imageMark is how an image stands in a request on Anthropic's wire.
const imageMark = `"type":"image"`

// pictureTool returns one image a call.
type pictureTool struct{}

func (pictureTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "demo.picture", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`), Effect: models.ToolEffectRead}
}

func (pictureTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Content: []models.ContentPart{
		{Kind: models.ContentKindText, Text: "one picture"},
		{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte("png")},
	}}, nil
}

// imageLimit stands before a fake provider and refuses a request of more than
// most images as Anthropic's API does: its wording is the one the API answered
// a Session of 603 images in Tool Results with on 2026-12-07.
type imageLimit struct {
	next http.Handler
	most int

	mu     sync.Mutex
	counts []int
}

func (l *imageLimit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	n := bytes.Count(body, []byte(imageMark))
	l.mu.Lock()
	l.counts = append(l.counts, n)
	l.mu.Unlock()
	if n > l.most {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Too much media: 0 document pages + %d images > %d"}}`, n, l.most)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	l.next.ServeHTTP(w, r)
}

// images returns how many images each request held.
func (l *imageLimit) images() []int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]int(nil), l.counts...)
}

// A Context keeps every image until a compaction, which comes by tokens, so a
// Session can hold more images than a provider takes in one request. The
// provider's refusal is then a request too large for the model, and the Run
// compacts once and sends again, as it does for a request that is too long.
func TestARequestOfTooManyImagesIsCompactedAndSentAgain(t *testing.T) {
	t.Parallel()
	limit := &imageLimit{next: wiretest.New(), most: 3}
	server := httptest.NewServer(limit)
	t.Cleanup(server.Close)
	facts := models.ModelFacts{Window: models.WindowUnknown(), Images: true}
	client, err := wire.New(wire.AnthropicMessages{}, wire.Connection{Endpoint: server.URL + "/v1/messages", APIKey: "k"},
		models.ModelConfig{Name: "claude-sonnet-5-5", Facts: facts}, wire.WithRetry(wire.Retry{Max: wire.DefaultRetry.Max, Backoff: time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	agent := profile.AgentProfile{Name: "fake", Model: client, Tools: []models.Tool{pictureTool{}}, Compact: compaction.Compactor{CeilingTokens: -1}}
	runner, err := host.New(host.Config{Store: testkit.MemStore(), Profiles: registry(t, agent), DefaultAgent: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := ""
	// Each Run views one picture, so the fourth sends a request of 4 images.
	for run := 1; run <= 5; run++ {
		result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "use-tool"})
		if err != nil || result.Result.Status != core.RunStatusCompleted {
			t.Fatalf("Run %d: %+v, %v; images of each request: %v", run, result.Result, err, limit.images())
		}
		id = result.SessionID
	}
	counts := limit.images()
	refused := 0
	for _, n := range counts {
		if n > limit.most {
			refused++
		}
	}
	if refused == 0 {
		t.Fatalf("no request held more than %d images, so the test proves nothing: %v", limit.most, counts)
	}
	got := compactions(t, runner, id)
	if len(got) != refused {
		t.Errorf("%d requests were refused for their images and %d compactions ran (%v): each refusal is compacted once", refused, len(got), got)
	}
	for _, why := range got {
		if why != core.CompactionWhyOverflow {
			t.Errorf("compactions = %v, want only overflow", got)
		}
	}
}
