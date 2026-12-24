package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// loginPathWait bounds how long the person's shell has to say its PATH, and
// loginPathDelay how long its output is waited for once the shell is gone.
const (
	loginPathWait  = 5 * time.Second
	loginPathDelay = time.Second
)

// pathMark stands on both sides of the PATH in what the shell prints, since a
// profile may print a greeting before it and a farewell after.
const pathMark = "<gotato-login-path>"

// adoptLoginPath gives the Daemon the PATH of the person's login shell. An
// app started from the Finder gets a short PATH with none of the person's
// tools on it, and the commands an Agent runs need those tools. It changes
// nothing when the shell does not answer.
//
// [LIMITATION] the Daemon does not wait for it: a command run before the shell answered has the short PATH.
func adoptLoginPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return
	}
	// [LIVENESS] a profile may never end.
	ctx, cancel := context.WithTimeout(context.Background(), loginPathWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-lc", `printf '`+pathMark+`%s`+pathMark+`' "$PATH"`)
	// [LIVENESS] a program that the profile left running holds the output open.
	cmd.WaitDelay = loginPathDelay
	// Both marks say that the shell answered, however it ended.
	out, _ := cmd.Output()
	_, after, _ := strings.Cut(string(out), pathMark)
	if path, _, whole := strings.Cut(after, pathMark); whole && path != "" {
		_ = os.Setenv("PATH", path)
	}
}
