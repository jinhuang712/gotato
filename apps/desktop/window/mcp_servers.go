package window

import (
	"cmp"
	"context"
	"errors"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of a server's row in Settings, in points: its height, the dot of
// its state, and the least width of the button that turns it on.
const (
	mcpRowHeight  = 58
	mcpDot        = 6
	mcpPowerWidth = 72
)

// mcpKeyActions are the words of the button that opens the key field of a server
// that waits for a key, and mcpKeyVerbs those of the button that saves it.
var (
	mcpKeyActions = map[contract.MCPKey]string{contract.MCPKeyMissing: "Add key", contract.MCPKeyRefused: "Change key"}
	mcpKeyVerbs   = map[contract.MCPKey]string{contract.MCPKeyMissing: "Add", contract.MCPKeyRefused: "Save"}
)

// turnOnLook is the green of the button that turns a server on, a step stronger
// under the pointer. The one that turns it off stays gray.
var turnOnLook = s.Of(s.TextColor(colors.ok), s.Background(colors.okSoft), s.Hover(s.Background(colors.okWord)), s.Pressed(s.Background(colors.okWord)))

// turn turns a server on or off.
func (v *mcpView) turn(f *form, server contract.MCPServerInfo, target contract.MCPState) {
	off := target == contract.MCPStateOff
	v.write(f, server, serverWrite{
		key: mcpKey(server, target), change: contract.ChangeMCPServer{Disabled: &off}, failed: "The server could not be changed", done: func(error) {},
	})
}

// openKey opens the key field of a server, empty.
func (v *mcpView) openKey(f *form, server string) {
	f.asks()
	v.showKey(server)
}

// saveKey gives a server the key that was typed, and connects it. The field closes
// once the key is in the file: whether it opens the server is then told by the
// row.
func (v *mcpView) saveKey(f *form, server contract.MCPServerInfo) {
	key, saved, ok := v.takeKey()
	if !ok {
		return
	}
	v.write(f, server, serverWrite{
		key: server.Name + " key", change: contract.ChangeMCPServer{Key: &key}, failed: "The key could not be saved", done: saved,
	})
}

// serverWrite is a change of a server from Settings.
type serverWrite struct {
	// key names the change among those on their way.
	key    string
	change contract.ChangeMCPServer
	// failed says that the file could not be changed, and done is told whether it
	// was.
	failed string
	done   func(err error)
}

// write is the only write from Settings.
func (v *mcpView) write(f *form, server contract.MCPServerInfo, w serverWrite) {
	f.asks()
	var info contract.MCPServerInfo
	v.list.change(change[contract.MCPServerList]{key: w.key, send: func(daemon Backend, ctx context.Context) (err error) {
		info, err = changeConnection(ctx, daemon, server.Name, w.change)
		return err
	}}, func(err error) {
		unconnected, saved := errors.AsType[unconnectedError](err)
		switch {
		case saved:
			f.refused("Could not connect to "+unconnected.server, unconnected.why)
			w.done(nil)
		case err != nil:
			f.refused(w.failed, err)
			w.done(err)
		default:
			w.done(nil)
		}
		if info.Name == "" {
			return
		}
		if info.Disabled != server.Disabled || w.change.Key != nil {
			v.a.convs.settingsChanged(everyConversation)
		}
		// The reply can be the last good word when the next read fails.
		v.list.learn(func(list contract.MCPServerList) contract.MCPServerList { return withServer(list, info) })
	})
}

// mcpKey names a change of a server among those on their way: the server, and
// how it is to stand.
func mcpKey(server contract.MCPServerInfo, target contract.MCPState) string {
	return server.Name + " " + string(target)
}

// pending is how a server is to stand once the Daemon answered, and "" when
// nothing is on its way. A binding that calls it follows the list.
func (v *mcpView) pending(server contract.MCPServerInfo) contract.MCPState {
	for _, target := range []contract.MCPState{contract.MCPStateOff, contract.MCPStateConnected} {
		if v.list.waits(mcpKey(server, target)) {
			return target
		}
	}
	return ""
}

// withServer is list with info in the place of the server of its name.
func withServer(list contract.MCPServerList, info contract.MCPServerInfo) contract.MCPServerList {
	list.Servers = slices.Clone(list.Servers)
	if i := slices.IndexFunc(list.Servers, func(s contract.MCPServerInfo) bool { return s.Name == info.Name }); i >= 0 {
		list.Servers[i] = info
	}
	return list
}

// unconnectedError is why a server could not be connected, which leaves the
// change of its file made.
type unconnectedError struct {
	server string
	why    error
}

func (e unconnectedError) Error() string { return "connect " + e.server + ": " + e.why.Error() }
func (e unconnectedError) Unwrap() error { return e.why }

// changeConnection changes a server in the file, and connects one that is then
// on. The server it returns is as the last of the two that went left it.
func changeConnection(ctx context.Context, daemon Backend, server string, change contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	saved, err := daemon.ChangeMCPServer(ctx, server, change)
	if err != nil {
		return contract.MCPServerInfo{}, err
	}
	if saved.Disabled {
		return saved, nil
	}
	info, err := daemon.CheckMCPServer(ctx, server)
	// [FAILURE-CLASS] the change of the file already succeeded.
	if err != nil {
		return saved, unconnectedError{server, err}
	}
	return info, nil
}

// dotted builds a state as a dot and its word.
func dotted(ink s.Color, word string) ui.Element {
	return ui.Row().Style(s.NoShrink(true), s.Gap(gapTight), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(mcpDot), s.Height(mcpDot), s.Radius(mcpDot/2), s.Background(ink))
		figures(word, colors.text2)
	})
}

// row keeps the second line for the enabled count or the reason there
// is no live count. The connection control stays in the same place. The dot of a
// server that is on is green, and that of one that is off gray, as is its name.
// The key field opens under it, and takes the place of the buttons.
func (v *mcpView) row(server contract.MCPServerInfo, f *form) {
	open := func() bool { return v.keyOpen.Get() == server.Name }
	ui.Column().Key(server.Name).Children(func() {
		v.serverRow(server, func() {
			ui.Show(func() bool { return !open() }, func() { v.connection(server, f) })
		})
		ui.Show(open, func() {
			verb := cmp.Or(mcpKeyVerbs[server.Key], mcpKeyVerbs[contract.MCPKeyMissing])
			v.keyField(server.Name, verb, func() { v.saveKey(f, server) }).Style(s.Padding(0, 0, gapLoose, 0))
		})
	})
}

// serverRow builds the lines of a server, and what end builds at the other end.
func (v *mcpView) serverRow(server contract.MCPServerInfo, end func()) {
	st, name := standingOf(server), colors.text
	if server.Disabled {
		name = colors.text2
	}
	ui.Row().Style(s.Height(mcpRowHeight), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(noteGap)).Children(func() {
			ui.Text(server.Name).TooltipTruncated().Style(s.FontSize(sizeUI), s.TextColor(name), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
			switch st.state {
			case contract.MCPStateConnected:
				figures(st.toolWords(), colors.text2)
			case contract.MCPStateFailed:
				ui.Row().Tooltip(st.why).Style(s.Gap(noteGap), s.Align(s.Center)).Children(func() {
					iconIn(iconAlert, colors.bad, noteIcon)
					figures(st.word, colors.bad)
				})
			case contract.MCPStateIdle:
				dotted(colors.ok, st.word).Tooltip("Starts with the next task")
			default:
				dotted(colors.muted, st.word)
			}
		})
		end()
	})
}

// connection keeps power in the same place in every state. Connected is just a
// status. An idle server needs no button, since the next Run starts it, and one
// that failed is tried again then too, so the button beside it asks the Agent. A
// key is the person's alone to give, so one that waits for it has a button for that
// in the place of either.
func (v *mcpView) connection(server contract.MCPServerInfo, f *form) {
	busy := func() bool { return v.pending(server) != "" }
	switch action := mcpKeyActions[server.Key]; {
	case action != "":
		connectButton("key-"+server.Name, func() string { return action }).Label(action + " of " + server.Name).
			Style(s.TextColor(colors.text)).OnClick(func() { v.openKey(f, server.Name) })
	case server.State == contract.MCPStateConnected:
		dotted(colors.ok, standingOf(server).word).Style(s.Margin(0, gapTight, 0, 0))
	case server.State == contract.MCPStateFailed:
		textButton("fix-"+server.Name, mcpFix, nil, nil).Label("Fix " + server.Name + " with the agent").
			Style(s.NoShrink(true)).OnClick(func() { v.a.askAgent(mcpFixDraft(server.Name)) })
	}

	action, target, look := "Turn off", contract.MCPStateOff, s.TextColor(colors.text)
	if server.Disabled {
		action, target, look = "Turn on", contract.MCPStateConnected, turnOnLook
	}
	connectButton("power-"+server.Name, func() string {
		switch v.pending(server) {
		case contract.MCPStateOff:
			return "Turning off…"
		case contract.MCPStateConnected:
			return "Turning on…"
		}
		return action
	}).Label(action+" "+server.Name).Disabled(busy).
		Style(s.MinWidth(mcpPowerWidth), s.Align(s.Center), s.Justify(s.Center), look).
		OnClick(func() { v.turn(f, server, target) })
}
