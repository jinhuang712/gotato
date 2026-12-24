package main

import (
	"context"

	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/client"
)

// connect finds the Daemon of this build under a home directory, or starts
// executable as one. Its Client is of that Daemon alone, so a test sees it end.
func connect(home, executable string) (*client.Client, error) {
	c, err := connectWindow(home, executable)
	if err != nil {
		return nil, err
	}
	status, err := c.Status(context.Background())
	if err != nil {
		return nil, err
	}
	return client.New(client.Config{Socket: status.Socket}), nil
}

// connectWindow connects as the window does, with a Client that brings a Daemon
// back.
func connectWindow(home, executable string) (*client.Client, error) {
	return client.Connect(context.Background(), cli.ConnectConfig(home, executable))
}
