package window

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpEvery is how often an open page reads what the servers' processes take.
const mcpEvery = 2 * time.Second

// mcpTabServers and mcpTabTools are the two lists of the page.
const (
	mcpTabServers = iota
	mcpTabTools
)

// mcpSession is the MCP page of one conversation: what each server takes of
// it, and a switch that counts for it alone.
type mcpSession struct {
	kit

	daemon *daemon
	// changed counts the notices of a change of the servers.
	changed *ui.Signal[uint64]
	picker  *modelPicker
	// manage opens what holds for every conversation.
	manage func()
	cv     *conversation

	list  *ownServers
	uses  *ui.Memo[mcpUses]
	tab   *ui.Signal[int]
	width func() float32
}

// ownServers is the MCP servers as one conversation has them, which it keeps
// while its page is closed. problem is why the last read failed, and refusal why
// a change did, which stays until the person makes the next.
type ownServers struct {
	*mirror[[]contract.SessionMCPServer]

	problem, refusal *ui.Signal[string]
}

// ownServersOf returns those of cv, made the first time its page opens.
func ownServersOf(d *daemon, cv *conversation) *ownServers {
	if cv.servers == nil {
		problem := ui.NewSignal("")
		cv.servers = &ownServers{newMirror(d, always(func(daemon Backend, ctx context.Context) ([]contract.SessionMCPServer, error) {
			return daemon.SessionMCPServers(ctx, cv.id)
		}), saidIn(problem, "Could not load the MCP servers")), problem, ui.NewSignal("")}
	}
	return cv.servers
}

// follow reads the servers now, at every notice of a change, and every
// mcpEvery while the page is open.
func (v *mcpSession) follow() {
	ctx, stop := context.WithCancel(v.daemon.ctx)
	ui.OnCleanup(stop)
	ui.OnCleanup(v.list.leave)
	ui.Watch(v.changed.Get, func(uint64, uint64) { v.list.reload() })
	v.daemon.within(ctx).every(mcpEvery, func() {
		// [LIVENESS] a read makes the one before stale, so with a Daemon slower than mcpEvery no answer would ever count.
		if !v.list.reading.waits() {
			v.list.reload()
		}
	})
}

// turn turns a server on or off for this conversation.
func (v *mcpSession) turn(name string, on bool) {
	v.list.refusal.Set("")
	v.list.change(change[[]contract.SessionMCPServer]{key: name, show: func(servers []contract.SessionMCPServer) []contract.SessionMCPServer {
		servers = slices.Clone(servers)
		for i := range servers {
			if servers[i].Name == name {
				servers[i].Off = !on
			}
		}
		return servers
	}, send: func(daemon Backend, ctx context.Context) error {
		_, err := daemon.SetSessionMCPServer(ctx, v.cv.id, contract.SetSessionMCPServer{Name: name, Off: !on})
		return err
	}}, saidIn(v.list.refusal, "The server could not be changed"))
}

func (v *mcpSession) showsCalls() bool   { return v.width() >= mcpWithCalls }
func (v *mcpSession) showsProcess() bool { return v.width() >= mcpWithProcess }

// tabs switch the list, and name its columns.
func (v *mcpSession) tabs() {
	name := func(text string) ui.Element {
		return v.cell(text, mcpUseColumn, v.look.muted).Style(s.FontSize(sizeCaption))
	}
	ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, 2*gapLoose, 0), s.NoShrink(true)).Children(func() {
		seg := v.segmentFrame(v.tab)
		seg.Group.Style(s.Width(mcpSegmentWidth)).Label("Show").Children(func() {
			for i, title := range []string{"Servers", "Tools"} {
				v.segment(seg.Segment(), "mcp-tab", title, func() bool { return v.tab.Get() == i })
			}
		})
		ui.Spacer()
		name("Share").Tooltip("Of the context that all MCP servers take")
		ui.Show(v.showsCalls, func() { name("Calls") })
		ui.Show(func() bool { return v.tab.Get() == mcpTabServers }, func() {
			ui.Show(v.showsProcess, func() { name("Process") })
			ui.Box().Style(s.Width(mcpUseSwitch), s.NoShrink(true))
		})
	})
}
