package main

import "errors"

var (
	// errUsage marks a wrong use of the command: an unknown flag, a
	// combination of flags that makes no sense, or no prompt. The command
	// says how to use it and exits 2.
	errUsage = errors.New("wrong use")
	// errHelp says the person asked how to use the command, with --help. The
	// command says so on standard output and exits 0.
	errHelp = errors.New("help asked for")
	// errInterrupted says Control+C stopped the command. The Run in flight was
	// stopped first, and the command exits 130.
	errInterrupted = errors.New("interrupted")
	// errNoConversation says --continue found no conversation of the current
	// directory to go on with.
	errNoConversation = errors.New("no conversation of this directory to continue")
)
