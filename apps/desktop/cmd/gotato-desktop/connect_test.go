package main

import (
	"context"

	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/client"
)

// connect finds the Daemon of this build under a home directory, or starts
// executable as one.
func connect(home, executable string) (*client.Client, error) {
	return client.Connect(context.Background(), cli.ConnectConfig(home, executable))
}

// connectWindow connects as the window does.
func connectWindow(home, executable string) (*client.Client, error) {
	return windowClient(cli.ConnectConfig(home, executable))
}
