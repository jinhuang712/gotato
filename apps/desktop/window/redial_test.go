package window

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// startless is a Daemon that is gone, with no other started in its place.
type startless struct{ *fakeDaemon }

// errGone is the error every call of a startless Daemon fails with.
var errGone = fmt.Errorf("client: GET /status: %w: exited before it answered", client.ErrStart)

func (startless) Status(context.Context) (contract.Status, error) { return contract.Status{}, errGone }

func (startless) Sessions(context.Context) ([]contract.SessionInfo, error) { return nil, errGone }

func (startless) Notices(context.Context, func(), func(contract.Notice)) error { return errGone }

// When no Daemon has ever answered and a new one does not start, the line over
// the composer says so in place of "Reconnecting".
func TestAFailedStartSaysSo(t *testing.T) {
	r := &rig{t: t, daemon: &fakeDaemon{keySet: true, events: make(chan core.Event, 1)}, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: startless{r.daemon}, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTester(r.app.View, rigWidth, rigHeight)
	r.app.Start()
	r.pump("the line of a failed start", func() bool { return r.shows(lineFirstStartFailed) })
	if r.shows("Reconnecting") {
		t.Fatalf("the window shows both lines: %q", r.tt.Texts())
	}
}
