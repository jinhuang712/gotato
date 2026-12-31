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
// its state, and the least width of the button that turns it on.
const (
	mcpRowHeight  = 58
	mcpDot        = 6
	mcpPowerWidth = 72
)

// turnOnLook is the green of the button that turns a server on, a step stronger
// under the pointer. The one that turns it off stays gray.
var turnOnLook = s.Of(s.TextColor(colors.ok), s.Background(colors.okSoft), s.Hover(s.Background(colors.okWord)), s.Pressed(s.Background(colors.okWord)))

// turn is the only write from Settings.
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

// changeConnection turns a server on or off in the file, and connects one that
// is to be on. The server it returns is as the last of the two that went left it.
func changeConnection(ctx context.Context, daemon Backend, server contract.MCPServerInfo, target contract.MCPState) (contract.MCPServerInfo, error) {
	off := target == contract.MCPStateOff
	saved, err := daemon.ChangeMCPServer(ctx, server.Name, contract.ChangeMCPServer{Disabled: &off})
	if err != nil {
		return contract.MCPServerInfo{}, err
	}
	if saved.Disabled {
		return saved, nil
	}
	info, err := daemon.CheckMCPServer(ctx, server.Name)
	// [FAILURE-CLASS] enabling the server may already have succeeded.
	if err != nil {
		return saved, unconnectedError{server.Name, err}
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
func (v *mcpView) row(server contract.MCPServerInfo, f *form) {
	st, name := standingOf(server), colors.text
	if server.Disabled {
		name = colors.text2
	}
	ui.Row().Key(server.Name).Style(s.Height(mcpRowHeight), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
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
		v.connection(server, f)
	})
}

// connection keeps power in the same place in every state. Connected is just a
// status. An idle server needs no button, since the next Run starts it, and one
// that failed is tried again then too, so the button beside it asks the Agent.
func (v *mcpView) connection(server contract.MCPServerInfo, f *form) {
	busy := func() bool { return v.pending(server) != "" }
	switch server.State {
	case contract.MCPStateConnected:
		dotted(colors.ok, standingOf(server).word).Style(s.Margin(0, gapTight, 0, 0))
	case contract.MCPStateFailed:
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
