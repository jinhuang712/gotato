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

	// list is the servers as the Daemon last gave them for the conversation,
	// nil before it did.
	list *ui.Signal[[]contract.SessionMCPServer]
	uses *ui.Memo[mcpUses]
	tab  *ui.Signal[int]
	// problem is why the last read failed, and refusal why a change did. The
	// refusal stays until the person makes the next change.
	problem *ui.Signal[string]
	refusal *ui.Signal[string]
	// reading numbers the reads and the changes, so that the answer of an
	// older one does not replace a newer. changing counts the changes that have
	// no answer yet: no read starts meanwhile, since each answers with the list.
	// waiting counts the reads that have no answer yet.
	reading  uint64
	changing int
	waiting  int
	width    func() float32
}

// follow reads the servers now, at every notice of a change, and every
// mcpEvery while the page is open.
func (v *mcpSession) follow() {
	ctx, stop := context.WithCancel(v.daemon.ctx)
	ui.OnCleanup(stop)
	ui.Watch(v.changed.Get, func(uint64, uint64) { v.read(ctx) })
	v.daemon.within(ctx).every(mcpEvery, func() {
		// [LIVENESS] a read makes the one before stale, so with a Daemon slower than mcpEvery no answer would ever count.
		if v.waiting == 0 {
			v.read(ctx)
		}
	})
}

func (v *mcpSession) read(ctx context.Context) {
	if _, ok := v.daemon.reach(); !ok || v.changing > 0 {
		return
	}
	v.waiting++
	v.ask(ctx, func(daemon Backend, ctx context.Context) ([]contract.SessionMCPServer, error) {
		return daemon.SessionMCPServers(ctx, v.cv.id)
	}, func(err error) {
		v.waiting--
		v.problem.Set("")
		if err != nil {
			v.problem.Set(problemOf("Could not load the MCP servers", err))
		}
	})
}

// turn turns a server on or off for this conversation. The switch moves at
// once and goes back when the Daemon refuses.
func (v *mcpSession) turn(name string, on bool) {
	servers := slices.Clone(v.list.Peek())
	for i := range servers {
		if servers[i].Name == name {
			servers[i].Off = !on
		}
	}
	before := v.list.Peek()
	v.list.Set(servers)
	v.refusal.Set("")
	ctx := v.daemon.ctx
	v.changing++
	v.ask(ctx, func(daemon Backend, ctx context.Context) ([]contract.SessionMCPServer, error) {
		answer, err := daemon.SetSessionMCPServer(ctx, v.cv.id, contract.SetSessionMCPServer{Name: name, Off: !on})
		if err != nil {
			return before, err
		}
		return answer, nil
	}, func(err error) {
		v.changing--
		if err != nil {
			v.refusal.Set(problemOf("The server could not be changed", err))
		}
	})
}

// ask runs one call off the UI thread, shows its list and has done tell how it
// went.
func (v *mcpSession) ask(ctx context.Context, call daemonCall[[]contract.SessionMCPServer], done func(error)) {
	v.reading++
	reading := v.reading
	ask(v.daemon.within(ctx), call, func(list []contract.SessionMCPServer, err error) {
		// [CONCURRENCY] a read begun before a change can answer after it.
		if list != nil && reading == v.reading {
			v.cv.servers = list
			v.list.Set(list)
		}
		done(err)
	})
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
