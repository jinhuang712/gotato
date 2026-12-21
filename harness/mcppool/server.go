package mcppool

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// hidden stands in an error text for the value of an env or a header.
const hidden = "[hidden]"

// toolSet pins the tools visible to a Run while sharing the server connection.
type toolSet struct {
	*server
	disabled []string
}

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

var _ models.ToolSet = (*toolSet)(nil)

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

// Spec implements models.ToolSet.
func (s *server) Spec() models.ToolSetSpec {
	s.pool.mu.Lock()
	defer s.pool.mu.Unlock()
	// [CONTRACT] a reconnect cannot change instructions already used in the prompt.
	if s.description == "" && s.set != nil {
		s.description = s.set.Spec().Description
	}
	return models.ToolSetSpec{Name: s.def.Name, Description: s.description}
}

// Tools implements models.ToolSet: it starts the server when it is stopped,
// and lists its tools, bounded by the connect timeout. A failure leaves the
// server's tools out of that Run and is kept for the list.
func (v *toolSet) Tools(ctx context.Context) ([]models.Tool, error) {
	s := v.server
	set, err := s.begin()
	if err != nil {
		return nil, err
	}
	defer s.end()
	tools, err := s.list(ctx, set)
	if err != nil {
		return nil, err
	}
	out := make([]models.Tool, 0, len(tools))
	for _, t := range tools {
		if spec := t.Spec(); !slices.Contains(v.disabled, spec.ID) {
			out = append(out, &tool{server: s, spec: spec, set: set, inner: t})
		}
	}
	return out, nil
}

// listedTokens is about how much of a model's context a server takes before
// a tool of it is loaded: its entry in the catalog of tools, which holds its
// name, its description and the IDs of the tools that are on. A server with
// no tool on has no entry.
func listedTokens(name, description string, ids []string) int {
	if len(ids) == 0 {
		return 0
	}
	entry := "\n" + name
	if description = strings.TrimSpace(description); description != "" {
		entry += " — " + description
	}
	entry += "\n  " + strings.Join(ids, ", ") + "\n"
	return (len(entry) + bytesPerToken - 1) / bytesPerToken
}

// bytesPerToken is the bytes the runtime counts as one token of a request.
const bytesPerToken = 4

// tokensOf is about how much of a model's context a tool of the server takes
// once it is loaded: its ID with the server's name, its description and its
// input schema, as the runtime counts the tools of a request.
func (s *server) tokensOf(spec models.ToolSpec) int {
	size := len(s.def.Name) + len(".") + len(spec.ID) + len(spec.Description) + len(spec.InputSchema)
	return (size + bytesPerToken - 1) / bytesPerToken
}

// list lists set's tools and keeps what it found.
func (s *server) list(ctx context.Context, set *mcp.ToolSet) ([]models.Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, s.pool.connectTimeout())
	defer cancel()
	tools, err := set.Tools(ctx)
	s.pool.mu.Lock()
	defer s.pool.mu.Unlock()
	if err != nil {
		// [SECURITY] an error text can quote the command or a header; the values of env and headers never leave.
		text := s.scrub(err.Error())
		if s.set == set {
			s.state, s.errText = contract.MCPStateFailed, text
		}
		return nil, errors.New(text)
	}
	if s.set == set {
		// [CONTRACT] discovery fills the catalog description before any caller reads Spec.
		if s.description == "" {
			s.description = set.Spec().Description
		}
		s.state, s.errText, s.listedFrom = contract.MCPStateConnected, "", set
		s.tools = make(map[string]models.Tool, len(tools))
		s.known = make([]contract.MCPTool, 0, len(tools))
		for _, t := range tools {
			spec := t.Spec()
			s.tools[spec.ID] = t
			s.known = append(s.known, contract.MCPTool{Name: spec.ID, Description: firstLine(spec.Description), Tokens: s.tokensOf(spec)})
		}
	}
	return tools, nil
}

// scrub replaces every value of the entry's env and headers in text.
func (s *server) scrub(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, hidden)
	}
	return text
}

// firstLine is the first line of text, trimmed.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// begin counts one call in flight and returns the ToolSet, started when it
// was stopped. A retired server still serves the Runs that hold it; once none
// does it answers with an error, and a Run goes on without it.
func (s *server) begin() (*mcp.ToolSet, error) {
	p := s.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || (s.retired && s.holders == 0) {
		return nil, fmt.Errorf("mcp %s: the server was changed or removed; its tools come back at the next Run", s.def.Name)
	}
	if s.set == nil {
		set, err := p.newToolSet(s.def, s.description)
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
	p := s.pool
	p.mu.Lock()
	// [CONCURRENCY] a timer that fired while a Run took the server again must not stop it.
	if seq != s.idleSeq || s.holders > 0 || s.busy > 0 || s.set == nil {
		p.mu.Unlock()
		return
	}
	set := s.set
	s.set, s.tools, s.idle = nil, nil, nil
	if s.state == contract.MCPStateConnected {
		s.state = contract.MCPStateIdle
	}
	p.mu.Unlock()
	closeSet(set)
}

// closeSet closes a ToolSet, when there is one.
func closeSet(set *mcp.ToolSet) {
	if set != nil {
		_ = set.Close()
	}
}

// tool is one tool of a server. A call executes the exact listed handle while
// the connection stays alive, or re-resolves on reconnect while refusing any
// effect or input-schema drift from the spec checked at listing time.
type tool struct {
	server *server
	spec   models.ToolSpec
	set    *mcp.ToolSet
	inner  models.Tool
}

// Spec implements models.Tool.
func (t *tool) Spec() models.ToolSpec { return t.spec }

// Execute implements models.Tool.
func (t *tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	s := t.server
	set, err := s.begin()
	if err != nil {
		return models.ToolResult{}, err
	}
	defer s.end()
	inner, err := s.resolveTool(ctx, set, t)
	if err != nil {
		return models.ToolResult{}, err
	}
	return inner.Execute(ctx, use, progress)
}

func (s *server) resolveTool(ctx context.Context, set *mcp.ToolSet, t *tool) (models.Tool, error) {
	if set == t.set && t.inner != nil {
		s.pool.mu.Lock()
		var listed models.Tool
		if s.listedFrom == set {
			listed = s.tools[t.spec.ID]
		}
		s.pool.mu.Unlock()
		if listed != nil {
			if err := checkToolDrift(s.def.Name, t.spec, listed.Spec()); err != nil {
				return nil, err
			}
		}
		return t.inner, nil
	}
	inner, err := s.toolOf(ctx, set, t.spec.ID)
	if err != nil {
		return nil, err
	}
	if err := checkToolDrift(s.def.Name, t.spec, inner.Spec()); err != nil {
		return nil, err
	}
	return inner, nil
}

func checkToolDrift(serverName string, listed, live models.ToolSpec) error {
	want, got := effectiveToolEffect(listed.Effect), effectiveToolEffect(live.Effect)
	if want != got {
		return fmt.Errorf("mcp %s: tool %s changed its effect from %s to %s since listing", serverName, listed.ID, want, got)
	}
	if !equalJSONSchema(listed.InputSchema, live.InputSchema) {
		return fmt.Errorf("mcp %s: tool %s changed its input schema since listing", serverName, listed.ID)
	}
	return nil
}

func effectiveToolEffect(e models.ToolEffect) models.ToolEffect {
	switch e {
	case models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal:
		return e
	default:
		return models.ToolEffectDestructive
	}
}

func equalJSONSchema(a, b []byte) bool {
	a, b = bytes.TrimSpace(a), bytes.TrimSpace(b)
	if bytes.Equal(a, b) {
		return true
	}
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// toolOf is the adapter's tool of an ID on set, listed again when the server
// stopped and started since the Run listed it.
func (s *server) toolOf(ctx context.Context, set *mcp.ToolSet, id string) (models.Tool, error) {
	s.pool.mu.Lock()
	inner := s.tools[id]
	if s.listedFrom != set {
		inner = nil
	}
	s.pool.mu.Unlock()
	if inner != nil {
		return inner, nil
	}
	tools, err := s.list(ctx, set)
	if err != nil {
		return nil, err
	}
	for _, candidate := range tools {
		if candidate.Spec().ID == id {
			return candidate, nil
		}
	}
	return nil, fmt.Errorf("mcp %s: the server no longer lists the tool %s", s.def.Name, id)
}

// newToolSet builds the adapter's ToolSet of a definition. It connects to
// nothing: the first listing does.
func (p *Pool) newToolSet(def contract.MCPServer, description string) (*mcp.ToolSet, error) {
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
		mcp.WithConnectTimeout(p.connectTimeout()),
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

const maxMCPRedirects = 10

var defaultSchemePort = map[string]string{"http": "80", "https": "443"}

func sameOriginRedirect(base *url.URL) func(*http.Request, []*http.Request) error {
	baseOrigin := originKey(base)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxMCPRedirects {
			return errors.New("mcp: stopped after 10 redirects")
		}
		if baseOrigin == "" || originKey(req.URL) != baseOrigin {
			return fmt.Errorf("mcp: refused cross-origin redirect to %s", req.URL.Host)
		}
		return nil
	}
}

func originKey(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme + "://" + strings.ToLower(u.Hostname()) + ":" + cmp.Or(u.Port(), defaultSchemePort[scheme])
}
