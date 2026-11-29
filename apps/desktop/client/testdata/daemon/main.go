// Command daemon is a stand-in Daemon for the tests of package client. Run
// with the argument "daemon", it serves /healthz and the Daemon's status on
// $GOTATO_RUN_DIR/daemon-<pid>.sock until it is sent SIGTERM.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
)

// version is the version the stand-in reports.
const version = "test-version"

func main() {
	if len(os.Args) != 2 || os.Args[1] != "daemon" {
		fmt.Fprintln(os.Stderr, "usage: daemon daemon")
		os.Exit(2)
	}
	socket := filepath.Join(os.Getenv("GOTATO_RUN_DIR"), "daemon-"+strconv.Itoa(os.Getpid())+".sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = os.Remove(socket) }()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "contract": "2"})
	})
	mux.HandleFunc("GET /daemon/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"pid": os.Getpid(), "version": version, "socket": socket})
	})
	go func() { _ = http.Serve(ln, mux) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	fmt.Println("serving on", socket)
	<-stop
}
