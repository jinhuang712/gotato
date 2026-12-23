package main

import (
	_ "embed"
	"io"
)

// usageText is the help of the command: stdout for an explicit help request,
// stderr for a usage mistake.
//
//go:embed usage.txt
var usageText string

func (c *cli) usage() { _, _ = io.WriteString(c.stdout, usageText) }
