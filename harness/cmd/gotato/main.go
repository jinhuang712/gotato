// Command gotato runs and inspects conversations and configures the local harness.
package main

import (
	"os"

	"github.com/jinhuang712/gotato/harness/cli"
)

func main() {
	os.Exit(cli.Command{}.Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
