//go:build !unix

package mcp

import "os/exec"

// ownGroup and endGroup do nothing here.
//
// [LIMITATION] Windows ends a tree of processes only while its root runs, and the server has ended by then, so what it started may stay.
func ownGroup(*exec.Cmd) bool { return false }

func endGroup(int) {}
