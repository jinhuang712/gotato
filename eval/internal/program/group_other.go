//go:build !unix

package program

import "os/exec"

// leadGroup does nothing where there are no process groups.
func leadGroup(*exec.Cmd) {}

// killGroup does nothing where there are no process groups, so what a program
// started may go on after it.
func killGroup(int) {}
