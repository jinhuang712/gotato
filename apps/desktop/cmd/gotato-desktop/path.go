package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// loginPathWait bounds how long the Daemon waits for the person's shell to
// say its PATH.
const loginPathWait = 5 * time.Second

// adoptLoginPath gives the Daemon the PATH of the person's login shell. An
// app started from the Finder gets a short PATH with none of the person's
// tools on it, and the commands an Agent runs need those tools. It changes
// nothing when the shell does not answer.
func adoptLoginPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), loginPathWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-lc", `printf %s "$PATH"`).Output()
	if err != nil {
		return
	}
	if path := strings.TrimSpace(string(out)); path != "" {
		_ = os.Setenv("PATH", path)
	}
}
