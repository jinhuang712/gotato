package harness

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// A stop asked of another Daemon waits as long as the processes of a task may
// take to end, which is longer than a look may take.
func TestAStopWaitsForTheTaskOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	a, b := newDetachDesk(t)
	b.tasks.stopsWith(func() error {
		<-time.After(askTimeout + askTimeout/4)
		return nil
	})
	var body errorBody
	if status := a.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, &body); status != http.StatusOK {
		t.Errorf("the stop = %d %+v, want 200", status, body)
	}
}

// The person reads why a task was not stopped, from whichever Daemon has it.
func TestATaskThatDoesNotEndIsExplained(t *testing.T) {
	t.Parallel()
	a, b := newDetachDesk(t)
	const why = "a process of t1 does not end"
	b.tasks.stopsWith(func() error { return models.ErrorOf(models.CodeInvalidState, why) })
	for where, d := range map[string]*detachRig{"here": b, "elsewhere": a} {
		var body errorBody
		status := d.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, &body)
		if status != http.StatusConflict || body.Code != string(models.CodeInvalidState) || !strings.Contains(body.Message, why) {
			t.Errorf("%s: the stop = %d %+v, want 409 and why", where, status, body)
		}
	}
}
