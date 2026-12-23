package http_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// What the cluster tests (cluster_test.go, instances_test.go) share: several
// instances of a Runner over one store, behind a proxy, each serving the HTTP
// API of this package.

// memberRunner runs a task with a Liveness TTL that a loaded machine does not
// outrun: a Runner refuses a write once its last renewal is older than 4/5 of
// the TTL. A test that kills an instance does it through killStore, which
// removes the dead instance's row, so no short TTL is needed to wait it out.
func memberRunner(t *testing.T, st store.Store, task reftasks.Task, instance string) *host.Runner {
	t.Helper()
	runner, err := host.New(workload.WithAgents(host.Config{Store: st, Instance: instance, Heartbeat: host.Heartbeat{TTL: 5 * time.Second, Wait: 2 * time.Second}}, []profile.AgentProfile{{
		Name: task.Name, Model: task.Model, Instruction: task.Instruction, Tools: task.Tools, ToolSets: task.ToolSets, Limits: task.Limits,
	}}...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

var errCrashed = errors.New("the instance died")
