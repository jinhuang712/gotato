package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// A Session idle for an hour leaves memory with every goroutine it had, and
// the next message finds its whole Transcript on disk. The clock is the
// bubble's, so the hour takes no time.
func TestAnIdleSessionLeavesMemoryAndComesBackWhole(t *testing.T) {
	dir, workspace := t.TempDir(), t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		model := testkit.NewFakeModel(testkit.Text("first reply"), testkit.Text("second reply"))
		h, err := New(Config{
			DataDir: dir, Version: "test",
			Heartbeat: host.Heartbeat{TTL: 24 * time.Hour},
			Models:    accounts.New(accounts.Config{Getenv: testEnv{"ANTHROPIC_API_KEY": "test-key"}.get, CatalogDir: dir}),
			NewModel:  func(string, string) (models.Model, error) { return model, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		atRest := runtime.NumGoroutine()

		post := func(route, body string) string {
			t.Helper()
			w := httptest.NewRecorder()
			h.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, route, strings.NewReader(body)))
			if w.Code >= http.StatusBadRequest {
				t.Fatalf("POST %s = %d %s", route, w.Code, w.Body)
			}
			synctest.Wait()
			return w.Body.String()
		}
		var created contract.SessionInfo
		if err := json.Unmarshal([]byte(post(contract.RouteSessions, `{"workspace":"`+workspace+`"}`)), &created); err != nil {
			t.Fatal(err)
		}
		id := created.ID
		post(path(contract.RoutePrompt, id), `{"text":"first message"}`)

		time.Sleep(59 * time.Minute)
		synctest.Wait()
		if n := h.runner.WarmSessions(); n != 1 {
			t.Errorf("%d Sessions are in memory a minute before the hour, want 1", n)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n := h.runner.WarmSessions(); n != 0 {
			t.Errorf("%d Sessions are in memory after the hour, want none", n)
		}
		if n := runtime.NumGoroutine(); n > atRest {
			t.Errorf("%d goroutines are left, where the Harness had %d before the Session", n, atRest)
		}

		post(path(contract.RoutePrompt, id), `{"text":"second message"}`)
		requests := model.Requests()
		if len(requests) != 2 {
			t.Fatalf("the model was asked %d times, want 2", len(requests))
		}
		var sent []string
		for _, m := range requests[1].Messages {
			sent = append(sent, models.TextOf(m))
		}
		if all := strings.Join(sent, "\n"); !strings.Contains(all, "first message") || !strings.Contains(all, "first reply") || !strings.Contains(all, "second message") {
			t.Errorf("the model is sent %q after the Session came back", sent)
		}
		if err := h.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})
}
