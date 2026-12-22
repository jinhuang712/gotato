// Command gotato runs and inspects conversations and configures the local harness.
package main

import (
	"os"

	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/cmd/mcp"
)

func main() {
	os.Exit(command().Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// command is the shared CLI with the extensions of the standalone build.
func command() cli.Command {
	return cli.Command{NewToolProvider: mcp.NewToolProvider}
}
