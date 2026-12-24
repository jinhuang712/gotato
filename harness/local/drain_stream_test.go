package local_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A Daemon of a desk that drains lets a Client read the Run in flight to its
// end, and tells it then why the stream is over.
func TestADrainEndsAStreamAfterItsRun(t *testing.T) {
	t.Parallel()
	speaking := spokenModel{make(chan models.ModelEvent)}
	first, _, workspace := sideBySide(t, speaking, testkit.NewFakeModel())
	session, err := first.client.NewSession(t.Context(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.client.Prompt(t.Context(), session.ID, contract.Prompt{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	speaking.say("before the drain")
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://daemon"+strings.Replace(contract.RuntimeRouteStream, "{id}", session.ID, 1), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	socket := first.server.Listener.Addr()
	raw := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, socket.Network(), socket.String())
	}}
	defer raw.CloseIdleConnections()
	answer, err := raw.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()

	drained := make(chan error, 1)
	go func() { drained <- first.local.Drain(t.Context()) }()
	testkit.Eventually(t, "the drain to begin", func() bool {
		status, err := first.client.Status(t.Context())
		return err == nil && status.Draining
	})
	speaking.say("during the drain")
	close(speaking.says)
	if err := <-drained; err != nil {
		t.Fatal(err)
	}
	stream, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	rest := string(stream)
	for _, want := range []string{"during the drain", "event: run_ended\n", "event: " + contract.RuntimeFrameReconnect + "\n", `"why":"draining"`} {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("the stream has no %q after what came before: %s", want, stream)
		}
		rest = after
	}
}
