package harness

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// errStoreDown is what the stores of these tests fail with.
var errStoreDown = errors.New("the store is down")

// brokenRecords are Records whose list, or whose Session unread, cannot be read.
type brokenRecords struct {
	splitRecords

	listDown atomic.Bool
	unread   atomic.Pointer[string]
}

func (b *brokenRecords) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	if b.listDown.Load() {
		return store.ListPage{}, errStoreDown
	}
	return b.splitRecords.List(ctx, q)
}

func (b *brokenRecords) Load(ctx context.Context, id string) (record.Loaded, error) {
	if unread := b.unread.Load(); unread != nil && *unread == id {
		return record.Loaded{}, errStoreDown
	}
	return b.splitRecords.Load(ctx, id)
}

func (b *brokenRecords) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if unread := b.unread.Load(); unread != nil && *unread == id {
		return nil, errStoreDown
	}
	return b.splitRecords.Log(ctx, id, after, limit)
}

// newBrokenNode is an Instance on a store that a test breaks.
func newBrokenNode(t *testing.T) (*clusterNode, *brokenRecords, *downLiveness) {
	t.Helper()
	mem := store.NewMemoryStore()
	records := &brokenRecords{records: mem, lister: mem}
	liveness := &downLiveness{liveness: mem}
	node := newClusterNode(t, store.Store{Records: records, Liveness: liveness}, streamModel{says: make(chan models.ModelEvent)}, nil)
	return node, records, liveness
}

// wantUnknown fails the test unless status and body refuse a request that could
// not find out what it needs, and changed nothing.
func wantUnknown(t *testing.T, what string, got deleted) {
	t.Helper()
	if got.status != http.StatusServiceUnavailable || got.body.Code != string(models.CodeStoreFailure) || !got.body.NotRun {
		t.Errorf("%s = %d %+v, want 503 store_failure and not run", what, got.status, got.body)
	}
}

// A Session is not deleted when its helpers cannot be listed, which would stay
// behind with references to what is gone.
func TestADeleteThatCannotListTheHelpersIsRefused(t *testing.T) {
	t.Parallel()
	node, records, _ := newBrokenNode(t)
	parent := node.stores(t, nil)
	d := dependOn(t, node, parent)
	records.listDown.Store(true)
	c := &deleteCluster{other: node, parent: parent}
	wantUnknown(t, "the delete", <-c.deletes(t))
	d.untouched(t)
	if d.seq(t, parent) == 0 {
		t.Error("the Session was deleted")
	}
}

// The Workspace of a Session stays when it is not known whether the Instance that
// had it between two Runs still lives.
func TestAWorkspaceStaysWhileItsWriterIsUnknown(t *testing.T) {
	t.Parallel()
	node, _, liveness := newBrokenNode(t)
	id := node.stores(t, map[string]string{contract.SessionWorkspace: "before", scopeLeaseKey: "another"})
	down := errStoreDown
	liveness.down.Store(&down)
	defer liveness.down.Store(nil)
	_, err := node.h.applySessionWorkspace(t.Context(), id, "after")
	if !models.IsCode(err, models.CodeStoreFailure) || !models.NotRun(err) {
		t.Errorf("the change = %v, want a store_failure that was not run", err)
	}
	doc, err := node.h.runner.Record(t.Context(), id)
	if err != nil || doc.Metadata[contract.SessionWorkspace] != "before" {
		t.Errorf("the Workspace is %q, %v, want the one from before", doc.Metadata[contract.SessionWorkspace], err)
	}
}

// What a Session may do is not decided on facts that cannot be read: its tools
// are not offered, and none of them acts on it.
func TestASessionThatCannotBeReadIsNotTakenForAnother(t *testing.T) {
	t.Parallel()
	node, records, _ := newBrokenNode(t)
	h, group := node.h, map[string]string{contract.SessionCollabGroup: "group"}
	caller, target := node.stores(t, group), node.stores(t, map[string]string{contract.SessionCollabGroup: "group", contract.SessionHumanStopped: "true"})
	records.unread.Store(&target)
	if stopped, err := h.isHumanStopped(t.Context(), target); err == nil {
		t.Errorf("isHumanStopped = %t with no error", stopped)
	}
	if off, err := h.SubagentsDisabled(models.SessionID(target)); err == nil {
		t.Errorf("SubagentsDisabled = %t with no error", off)
	}
	if tools, err := h.internalTools(models.SessionID(target)); err == nil {
		t.Errorf("the Session is offered %d tools with no error", len(tools))
	}
	result, started := h.dispatchSend(t.Context(), caller, validatedSend{to: target, message: "go", kind: host.MessageKindSteer})
	if result.Status != models.ToolResultStatusFailed || started != nil {
		t.Errorf("a send to it = %+v, want a failure", result)
	}
}
