package mcppool

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// hidden stands in an error text for the value of an env or a header.
const hidden = "[hidden]"

// server holds the connection shared by Runs. The fields after secrets are
// guarded by the Pool's mu.
type server struct {
	pool *Pool
	def  contract.MCPServer
	// secrets are the values of the entry's env and headers, longest first.
	secrets []string

	// holders counts the Runs that hold the server, busy the calls of its
	// ToolSet or its tools in flight.
	holders int
	busy    int
	// retired is set once the definition left the file or changed: a new Run
	// never gets it, and it closes once nothing holds it.
	retired bool
	idle    *time.Timer
	// idleSeq tells a timer that fired from the one in force.
	idleSeq uint64

	// set is the adapter's ToolSet; nil while stopped. tools are its tools by
	// name as of its last listing, which listedFrom made.
	set        *mcp.ToolSet
	listedFrom *mcp.ToolSet
	tools      map[string]models.Tool
	// description is the server's first nonempty instructions, kept across
	// stops because it is part of the prompt.
	description string
	state       contract.MCPState
	errText     string
	known       []contract.MCPTool
}

// newServer is the server of a definition, not started.
func (p *Pool) newServer(def contract.MCPServer) *server {
	var secrets []string
	for _, values := range []map[string]string{def.Env, def.Headers} {
		for _, value := range values {
			if value != "" {
				secrets = append(secrets, value)
			}
		}
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return &server{pool: p, def: def, secrets: secrets, state: contract.MCPStateIdle}
}

// update lets change change how the server stands, under the Pool's mu, and
// tells the Clients when the list then shows it otherwise than before.
func (s *server) update(change func()) {
	// [CONCURRENCY] the Clients are told once mu is free: whoever is told may read the list at once.
	if tell := s.updateLocked(change); tell != nil {
		tell()
	}
}

// updateLocked is update without telling the Clients: it returns what does, or
// nil when there is nothing to tell. A retired server is in no list.
func (s *server) updateLocked(change func()) (tell func()) {
	p := s.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	state, errText, known := s.state, s.errText, s.known
	change()
	unchanged := s.state == state && s.errText == errText && slices.Equal(s.known, known)
	if unchanged || s.retired || p.closed || p.changed == nil {
		return nil
	}
	// The Clients read the whole list again, so this tells them of an edit found before it too.
	p.untold = false
	return p.changed
}

// scrub replaces every value of the entry's env and headers in text.
func (s *server) scrub(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, hidden)
	}
	return text
}

// begin counts one call in flight and returns the ToolSet, started when it
// was stopped. A retired server still serves the Runs that hold it; once none
// does it answers with an error, and a Run goes on without it.
func (s *server) begin() (set *mcp.ToolSet, err error) {
	s.update(func() { set, err = s.beginLocked() })
	return set, err
}

// beginLocked is begin for a caller that holds the Pool's mu.
func (s *server) beginLocked() (*mcp.ToolSet, error) {
	p := s.pool
	if p.closed || (s.retired && s.holders == 0) {
		return nil, fmt.Errorf("mcp %s: the server was changed or removed; its tools come back at the next Run", s.def.Name)
	}
	if s.set == nil {
		set, err := newToolSet(s.def, s.description, p.connectTimeout())
		if err != nil {
			text := s.scrub(err.Error())
			s.state, s.errText = contract.MCPStateFailed, text
			return nil, errors.New(text)
		}
		s.set = set
	}
	s.busy++
	s.stopIdle()
	return s.set, nil
}

// end counts the call that begin counted as done.
func (s *server) end() {
	s.pool.mu.Lock()
	s.busy--
	closing := s.settle()
	s.pool.mu.Unlock()
	closeSet(closing)
}

// settle decides what follows a change of what holds the server: nothing
// while anything does, else a retired server closes and a live one stops
// after the grace period. It returns the ToolSet to close, outside the lock.
// The caller holds the Pool's mu.
func (s *server) settle() *mcp.ToolSet {
	if s.holders > 0 || s.busy > 0 {
		s.stopIdle()
		return nil
	}
	if s.retired {
		s.stopIdle()
		set := s.set
		s.set, s.tools = nil, nil
		delete(s.pool.open, s)
		return set
	}
	if s.set != nil {
		s.armIdle()
	}
	return nil
}

// armIdle stops the server after the grace period. The caller holds mu.
func (s *server) armIdle() {
	s.stopIdle()
	seq := s.idleSeq
	s.idle = time.AfterFunc(s.pool.grace, func() { s.idleStop(seq) })
}

// stopIdle drops the timer in force. The caller holds mu.
func (s *server) stopIdle() {
	s.idleSeq++
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
}

// idleStop stops the server, if the timer seq is still in force and nothing
// held it since. The tools it listed stay known for the list.
func (s *server) idleStop(seq uint64) {
	var set *mcp.ToolSet
	s.update(func() {
		// [CONCURRENCY] a timer that fired while a Run took the server again must not stop it.
		if seq != s.idleSeq || s.holders > 0 || s.busy > 0 || s.set == nil {
			return
		}
		set = s.set
		s.set, s.tools, s.idle = nil, nil, nil
		if s.state == contract.MCPStateConnected {
			s.state = contract.MCPStateIdle
		}
	})
	closeSet(set)
}

// closeSet closes a ToolSet, when there is one.
func closeSet(set *mcp.ToolSet) {
	if set != nil {
		_ = set.Close()
	}
}

// newToolSet builds the adapter's ToolSet of a definition. It connects to
// nothing: the first listing does.
func newToolSet(def contract.MCPServer, description string, connectTimeout time.Duration) (*mcp.ToolSet, error) {
	var transport mcp.Transport
	switch kindOf(def) {
	case contract.MCPKindHTTP:
		baseURL, _ := url.Parse(def.URL)
		client := &http.Client{
			Transport:     headers{values: def.Headers},
			CheckRedirect: sameOriginRedirect(baseURL),
		}
		transport = mcp.StreamableHTTP(def.URL, mcp.WithHTTPClient(client))
	default:
		env := make([]string, 0, len(def.Env))
		for _, name := range slices.Sorted(maps.Keys(def.Env)) {
			env = append(env, name+"="+def.Env[name])
		}
		transport = mcp.StdioCommand(func() *exec.Cmd {
			cmd := exec.Command(def.Command, def.Args...)
			cmd.Env = append(os.Environ(), env...)
			return cmd
		})
	}
	options := []mcp.ToolSetOption{
		mcp.WithConnectTimeout(connectTimeout),
		mcp.WithSequentialWrites(),
	}
	if description != "" {
		options = append(options, mcp.WithDescription(description))
	}
	return mcp.NewToolSet(def.Name, transport, options...)
}

// headers sends the headers of an entry on every request to its server.
type headers struct {
	values map[string]string
}

// RoundTrip implements http.RoundTripper.
func (h headers) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for name, value := range h.values {
		r.Header.Set(name, value)
	}
	return http.DefaultTransport.RoundTrip(r)
}
