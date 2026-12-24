//go:build unix

package http_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A client that asks for a stream and reads nothing of it is cut once a frame
// took its time, and the handler returns: a write that waits for the client
// does not see the request end.
func TestAClientThatStopsReadingIsCut(t *testing.T) {
	// A frame larger than the buffers of a socket waits for its reader.
	model := testkit.NewFakeModel(testkit.Text(strings.Repeat("long ", 200_000)))
	runner, err := host.New(workload.WithAgents(host.Config{Store: testkit.MemStore()}, []profile.AgentProfile{{Name: "echo", Model: model}}...))
	if err != nil {
		t.Fatal(err)
	}
	session := runOnce(t, runner).SessionID
	handler := httpapi.New(runner, httpapi.WithFrameTimeout(50*time.Millisecond))
	returned := make(chan struct{})
	socket := serveUnix(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		handler.ServeHTTP(w, r)
	}))
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := fmt.Fprintf(conn, "GET /v1/sessions/%s/stream HTTP/1.1\r\nHost: test\r\n\r\n", session); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the handler to return", func() bool {
		select {
		case <-returned:
			return true
		default:
			return false
		}
	})
}

// serveUnix serves handler on a Unix socket, whose buffers are small, and
// returns its path.
func serveUnix(t *testing.T, handler http.Handler) string {
	t.Helper()
	// A socket's path has a limit that t.TempDir passes.
	dir, err := os.MkdirTemp("", "ga")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	_ = server.Listener.Close()
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	return socket
}
