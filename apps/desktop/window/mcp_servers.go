package window

import (
	"context"
	"errors"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of a server's row in Settings, in points: its height, the dot of
// one that is connected, and the least width of the button that turns it on.
const (
	mcpRowHeight  = 58
	mcpDot        = 6
	mcpPowerWidth = 72
)

// turn is the only write from Settings. Retry and starting an idle
// server just check the connection, leaving the file untouched.
func (v *mcpView) turn(f *form, server contract.MCPServerInfo, target contract.MCPState) {
	f.asks()
	var info contract.MCPServerInfo
	v.list.change(change[contract.MCPServerList]{key: mcpKey(server, target), send: func(daemon Backend, ctx context.Context) (err error) {
		info, err = changeConnection(ctx, daemon, server, target)
		return err
	}}, func(err error) {
		if err != nil {
			f.refused(unchanged(err))
		}
		if info.Name == "" {
			return
		}
		if info.Disabled != server.Disabled {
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

// unchanged is which of the two could not be done, the change of the file or
// the connection after it, and why.
func unchanged(err error) (failed string, why error) {
	if unconnected, ok := errors.AsType[unconnectedError](err); ok {
		return "Could not connect to " + unconnected.server, unconnected.why
	}
	return "The server could not be changed", err
}

// changeConnection turns a server on or off in the file where target asks for
// it, and connects one that is to be on. The server it returns is as the last
// of the two that went left it.
func changeConnection(ctx context.Context, daemon Backend, server contract.MCPServerInfo, target contract.MCPState) (contract.MCPServerInfo, error) {
	var saved contract.MCPServerInfo
	off := target == contract.MCPStateOff
	if off || server.Disabled {
		info, err := daemon.ChangeMCPServer(ctx, server.Name, contract.ChangeMCPServer{Disabled: &off})
		if err != nil {
			return saved, err
		}
		if off || info.Disabled {
			return info, nil
		}
		saved = info
	}
	info, err := daemon.CheckMCPServer(ctx, server.Name)
	// [FAILURE-CLASS] enabling the server may already have succeeded.
	if err != nil {
		return saved, unconnectedError{server.Name, err}
	}
	return info, nil
}

// row keeps the second line for the enabled count or the reason there
// is no live count. The connection control stays in the same place.
func (v *mcpView) row(server contract.MCPServerInfo, f *form) {
	a, st := v.a, standingOf(server)
	ui.Row().Key(server.Name).Style(s.Height(mcpRowHeight), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(noteGap)).Children(func() {
			ui.Text(server.Name).Tooltip(server.Name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
			switch st.state {
			case contract.MCPStateConnected:
				a.figures(st.toolWords(), a.look.text2)
			case contract.MCPStateFailed:
				ui.Row().Tooltip(st.why).Style(s.Gap(noteGap), s.Align(s.Center)).Children(func() {
					a.mark(iconAlert, a.look.bad, noteIcon)
					a.figures(st.word, a.look.bad)
				})
			default:
				a.figures(st.word, a.look.text2)
			}
		})
		v.connection(server, f)
	})
}

// connection keeps power in the same place in every state. Connected
// is just a status. Starting or retrying an enabled server leaves the file alone.
func (v *mcpView) connection(server contract.MCPServerInfo, f *form) {
	a := v.a
	busy := func() bool { return v.pending(server) != "" }
	switch server.State {
	case contract.MCPStateConnected:
		ui.Row().Style(s.NoShrink(true), s.Gap(gapTight), s.Align(s.Center), s.Margin(0, gapTight, 0, 0)).Children(func() {
			ui.Box().Style(s.Width(mcpDot), s.Height(mcpDot), s.Radius(mcpDot/2), s.Background(a.look.ok))
			a.figures(standingOf(server).word, a.look.text2)
		})
	case contract.MCPStateFailed, contract.MCPStateIdle:
		v.checkButton(server, busy, f)
	}

	action, target := "Turn off", contract.MCPStateOff
	if server.Disabled {
		action, target = "Turn on", contract.MCPStateConnected
	}
	a.connectButton("power-"+server.Name, func() string {
		if v.pending(server) == contract.MCPStateOff {
			return "Turning off…"
		}
		if server.Disabled && busy() {
			return "Turning on…"
		}
		return action
	}).Label(action+" "+server.Name).Disabled(busy).
		Style(s.MinWidth(mcpPowerWidth), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.look.text)).
		OnClick(func() { v.turn(f, server, target) })
}

// checkButton builds the button that connects a server, or tries again after a
// failure and tells of it to a pointer that rests on it.
func (v *mcpView) checkButton(server contract.MCPServerInfo, busy func() bool, f *form) {
	st := standingOf(server)
	action, hint := "Connect", st.word
	if st.state == contract.MCPStateFailed {
		action, hint = "Retry", st.why
	}
	v.a.textButtonOf("check-"+server.Name, func() string {
		if v.pending(server) == contract.MCPStateConnected {
			return "Connecting…"
		}
		return action
	}, nil, nil).Label(action + " " + server.Name).Tooltip(hint).Disabled(busy).
		OnClick(func() { v.turn(f, server, contract.MCPStateConnected) })
}
