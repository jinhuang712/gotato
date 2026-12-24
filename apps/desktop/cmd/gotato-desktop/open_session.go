package main

import (
	"os"
	"os/exec"

	"github.com/egoist/mygo"

	"github.com/jinhuang712/gotato/harness/client"
)

const openSessionFlag = "--open-session"

// requestedSession reads the same private launch arguments at startup and
// when MyGo hands the launch to an existing window.
func requestedSession(args []string) string {
	if len(args) == 2 && args[0] == openSessionFlag {
		return args[1]
	}
	return ""
}

// openDesktop hands only the Session ID to the window. The child has its
// own process group and no terminal streams, so the CLI can exit at will.
func openDesktop(id string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(executable, openSessionFlag, id)
	cmd.SysProcAttr = desktopProcess()
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// firstWindow scopes MyGo's lock to the same home and build as the Daemon.
// MyGo takes the name at lock time, before it draws any menus.
func firstWindow(cfg client.ConnectConfig) bool {
	name := mygo.App.Name()
	mygo.App.SetName("Gotato\n" + cfg.RunDir + "\n" + cfg.Version())
	defer mygo.App.SetName(name)
	return mygo.App.RequestSingleInstanceLock()
}
