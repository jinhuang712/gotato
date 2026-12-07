package desktop_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// stayEnv runs the long stay, and says how long a person is away after each
// stretch of work, such as 35m: longer than the 30 minutes after which the
// Daemon lets an idle Session go.
const stayEnv = "GOTATO_MEASURE_STAY"

// The course of the long stay (M3).
const (
	// stayStretches is how many times the person works and goes away.
	stayStretches = 4
	// stayConversations is how many conversations a stretch opens, and
	// stayPrompts how many prompts each is sent.
	stayConversations = 10
	stayPrompts       = 5
	// stayText is how often a prompt repeats its sentence, and stayEcho how
	// the fake provider begins its reply to a prompt.
	stayText = 100
	// stayWindow is the context window and the output limit of the fake
	// provider, past what the catalog gives any model the stay plays.
	stayWindow = 1_000_000
	stayEcho   = "fake: "
	// stayExit is the longest the Daemon may take to end once the window
	// closed: its grace period and some.
	stayExit = 3 * time.Minute
)

// residentMB is the resident memory of a process in megabytes, as ps reports it.
func residentMB(t *testing.T, pid int) float64 {
	t.Helper()
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("read the memory of process %d: %v", pid, err)
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		t.Fatalf("read the memory from %q: %v", out, err)
	}
	return kb / kilobytesPerMegabyte
}

// stayHome writes the configuration of a home whose Anthropic requests go to
// provider.
func stayHome(t *testing.T, home, provider string) {
	t.Helper()
	dir := filepath.Join(home, ".config", "gotato")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		contract.ModelsFile: `{"default": {"model": "anthropic/claude-haiku-5-5"}, "providers": {"anthropic": {"endpoint": "` + provider + `/v1/messages"}}}`,
		contract.KeyFile:    "ANTHROPIC_API_KEY=test-key\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// stay is one window, drawn offscreen in this process, on the real Daemon.
type stay struct {
	*view
	daemon *measuredDaemon
	// fake is the provider, which shares the window's process.
	fake *wiretest.Server
	log  []string
}

// read waits a moment with the window idle and returns the resident memory of
// the window's process and of the Daemon.
func (s *stay) read(at string) float64 {
	s.t.Helper()
	s.idle(measureSettle)
	w, d := residentMB(s.t, os.Getpid()), s.daemon.rss(s.t)
	s.log = append(s.log, fmt.Sprintf("%s: window %.1f MB, Daemon %.1f MB", at, w, d))
	s.t.Log(s.log[len(s.log)-1])
	return w + d
}

// idle runs what the window posts for a while, as a window nobody touches does.
func (s *stay) idle(length time.Duration) {
	done := time.After(length)
	for {
		select {
		case fn := <-s.posts:
			fn()
			s.tt.Frame()
		case <-done:
			return
		}
	}
}

// work opens a new conversation and sends it its prompts, each once the reply
// to the one before it shows.
func (s *stay) work(name string) {
	s.t.Helper()
	s.app.NewConversation()
	s.tt.Advance(e2eSettle)
	for n := range stayPrompts {
		mark := fmt.Sprintf("%s, prompt %d.", name, n+1)
		s.tt.Type(mark + " " + strings.Repeat("The text of a working day. ", stayText))
		s.tt.Key(0, ui.KeyEnter)
		s.until(stayEcho + mark)
	}
	// The provider keeps every request, which is not the window's memory.
	s.fake.Reset()
}

// M3: the memory of the window and the Daemon after a long stay: stretches of
// work in new conversations, each followed by an absence in which the Daemon
// lets its Sessions go. Once the window closes, the Daemon ends by itself.
func TestMeasureLongStay(t *testing.T) {
	away, err := time.ParseDuration(os.Getenv(stayEnv))
	if err != nil {
		t.Skip("set " + stayEnv + " to how long the person is away, such as 35m")
	}
	fake := wiretest.New(wiretest.WithWindow(stayWindow), wiretest.WithMaxOutput(stayWindow))
	provider := httptest.NewServer(fake)
	t.Cleanup(provider.Close)
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("", "gs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	stayHome(t, home, provider.URL)
	d, _ := startDaemonIn(t, measuredBinary(t), home, filepath.Join(home, "run"))
	s := &stay{view: openWindow(t, d.client, desk{data: home, workspace: home}), daemon: d, fake: fake}
	s.until("Haiku 5.5")
	s.work("First")
	first := s.read("after the first conversation")
	last := first
	for n := range stayStretches {
		for c := range stayConversations {
			s.work(fmt.Sprintf("Stretch %d, conversation %d", n+1, c+1))
		}
		s.read(fmt.Sprintf("after stretch %d", n+1))
		s.idle(away)
		last = s.read(fmt.Sprintf("after absence %d", n+1))
	}
	s.app.Close()
	closed := time.Now()
	select {
	case <-d.exited:
		s.log = append(s.log, fmt.Sprintf("the Daemon ended %s after the window closed", time.Since(closed).Round(time.Second)))
	case <-time.After(stayExit):
		t.Errorf("the Daemon still runs %s after the window closed", stayExit)
	}
	writeMeasures(t, "stay", []measure{{ID: "m3_stay", Name: "Memory after a long stay (M3)", Value: last / first, Unit: "of the first conversation's",
		How: fmt.Sprintf("%d stretches of %d conversations of %d prompts on the real Daemon and a fake provider, each followed by %s away; the window drawn offscreen in the test's process; %s",
			stayStretches, stayConversations, stayPrompts, away, strings.Join(s.log, "; "))}})
}
