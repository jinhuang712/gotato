//go:build unix

package client

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestConnectSerializesConcurrentColdStarts(t *testing.T) {
	bin := buildHelper(t)
	dir := shortDir(t)
	runDir := filepath.Join(dir, "run")
	logFile := filepath.Join(dir, "daemon.log")
	cfg := ConnectConfig{
		RunDir:     runDir,
		Version:    func() string { return helperVersion },
		Executable: bin,
		LogFile:    logFile,
	}

	const n = 5
	sockets := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			c, err := Connect(context.Background(), cfg)
			if err != nil {
				errs[i] = err
				return
			}
			sockets[i] = c.daemon.current().socket
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("Connect[%d]: %v", i, err)
		}
	}
	live := contract.Sockets(runDir)
	for _, s := range live {
		stopHelper(t, s)
	}
	if len(live) != 1 {
		t.Fatalf("concurrent cold starts spawned %d daemons (%v), want 1", len(live), live)
	}
	for i, s := range sockets {
		if s != live[0] {
			t.Fatalf("Connect[%d] got socket %q, want %q", i, s, live[0])
		}
	}
}
