package http_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// What the cluster tests (cluster_test.go, instances_test.go) share: several
// instances of a Runner over one store, behind a proxy, each serving the HTTP
// API of this package.

// memberRunner runs a task on one instance, with the Liveness of a cluster's
// members.
func memberRunner(t *testing.T, st store.Store, task reftasks.Task, instance string) *host.Runner {
	t.Helper()
	runner, err := host.New(workload.WithAgents(host.Config{Store: st, Instance: instance, Heartbeat: clusterLiveness}, []profile.AgentProfile{{
		Name: task.Name, Model: task.Model, Instruction: task.Instruction, Tools: task.Tools, ToolSets: task.ToolSets, Limits: task.Limits,
	}}...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

var errCrashed = errors.New("the instance died")
