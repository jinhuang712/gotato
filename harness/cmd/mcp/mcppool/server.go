package mcppool

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/sameorigin"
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
	// retired is set once the definition left or changed: a new Run
	// never gets it, and it closes once nothing holds it.
	retired bool
	idle    *time.Timer
	// idleSeq tells a timer that fired from the one in force.
	idleSeq uint64

	// set is the adapter's ToolSet; nil while stopped. last is the close that
	// was in flight under the server's name as set was made; nil when none was.
	set  *mcp.ToolSet
	last <-chan struct{}
	// description is the server's first nonempty instructions, kept across
	// stops because it is part of the prompt.
	description string
	state       contract.MCPState
	// errText is why the server failed, without its name, which stands beside it
	// in the list. retryAfter suppresses repeated failing dials briefly.
	errText    string
	retryAfter time.Time
	known      []contract.MCPTool
	stderr     *stderrTail
}

// stderrTail keeps trailing raw bytes written to a stdio server's stderr so
// connect failures report the child's diagnostic without leaking secrets.
type stderrTail struct {
	mu        sync.Mutex
	buf       []byte
	limit     int
	truncated bool
}

func (t *stderrTail) reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.buf = t.buf[:0]
	t.truncated = false
	t.mu.Unlock()
}

func (t *stderrTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(p) >= t.limit {
		t.buf = append(t.buf[:0], p[len(p)-t.limit:]...)
		t.truncated = true
		return len(p), nil
	}
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - t.limit; extra > 0 {
		t.buf = append(t.buf[:0], t.buf[extra:]...)
		t.truncated = true
	}
	return len(p), nil
}

// summary scrubs raw stderr BEFORE normalizing whitespace or slicing the tail.
// [SECURITY] scrubbing raw text before cutting catches multi-line and long secrets without leaking fragments.
func (t *stderrTail) summary(scrub func(string) string) string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	raw, truncated := string(t.buf), t.truncated
	t.mu.Unlock()
	if raw == "" {
		return ""
	}
	cleaned := scrub(raw)
	if truncated {
		_, after, hasNL := strings.Cut(cleaned, "\n")
		if !hasNL {
			return ""
		}
		cleaned = after
	}
	flat := strings.Join(strings.Fields(cleaned), " ")
	if len(flat) > stderrSummaryBytes {
		flat = flat[len(flat)-stderrSummaryBytes:]
	}
	return flat
}

// Bounds for stderr capture, stdio shutdown, and inherited env scrubbing.
const (
	minInheritedSecretLen = 4
	stderrCaptureBytes    = 16 << 10
	stderrSummaryBytes    = 512
	stdioWaitDelay        = 100 * time.Millisecond
)

// newServer is the server of a definition, not started.
func (p *Pool) newServer(def contract.MCPServer) *server {
	return &server{
		pool:    p,
		def:     def,
		secrets: collectServerSecrets(def),
		state:   contract.MCPStateIdle,
		stderr:  &stderrTail{limit: stderrCaptureBytes},
	}
}

// collectServerSecrets builds the longest-first deduplicated list of secret
// strings to redact from a server's error and stderr output.
// [SECURITY] every configured env value, header value, and credential arg is always scrubbed regardless of length.
func collectServerSecrets(def contract.MCPServer) []string {
	var secrets []string
	for _, value := range def.Headers {
		secrets = appendSecretVariants(secrets, value)
	}
	for _, value := range def.Env {
		secrets = appendSecretVariants(secrets, value)
	}
	for _, value := range argCredentialValues(def.Args) {
		secrets = appendSecretVariants(secrets, value)
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return slices.Compact(secrets)
}

// appendSecretVariants adds raw, its trimmed form, and trimmed non-trivial
// lines of multi-line values (such as PEM keys) so partial echoes are redacted.
func appendSecretVariants(dst []string, raw string) []string {
	if raw == "" {
		return dst
	}
	dst = append(dst, raw)
	if trimmed := strings.TrimSpace(raw); trimmed != "" && trimmed != raw {
		dst = append(dst, trimmed)
	}
	if !strings.Contains(raw, "\n") {
		return dst
	}
	for line := range strings.SplitSeq(raw, "\n") {
		if piece := strings.TrimSpace(line); len(piece) >= minInheritedSecretLen {
			dst = append(dst, piece)
		}
	}
	return dst
}

// inheritedSecrets collects credential-like values from the Daemon's process
// environment so a stdio child printing inherited secrets never leaks them.
func inheritedSecrets() []string {
	var secrets []string
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !shouldScrubInheritedEnv(key, value) {
			continue
		}
		secrets = appendSecretVariants(secrets, value)
	}
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	return slices.Compact(secrets)
}

func shouldScrubInheritedEnv(key, value string) bool {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < minInheritedSecretLen {
		return false
	}
	if hasCredentialPrefix(trimmed) {
		return true
	}
	low := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	for _, suffix := range []string{"_sock", "_path", "_dir", "_file", "_home"} {
		if strings.HasSuffix(low, suffix) {
			return false
		}
	}
	return scrubEnvKey(key)
}

// scrubEnvKey uses a broader secret-name heuristic than CLI argument warnings
// so password/cookie/token env vars are scrubbed without false warnings on flags like --max-tokens.
func scrubEnvKey(name string) bool {
	if credentialName(name) {
		return true
	}
	low := strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	for _, part := range []string{"pass", "pwd", "secret", "token", "auth", "cookie", "private", "cert", "key", "cred", "jwt"} {
		if strings.Contains(low, part) {
			return true
		}
	}
	return false
}

// knownSecretPattern redacts common bearer/provider token formats even if
// printed from args or inherited parent environment variables, requiring a
// non-identifier boundary so normal words like task-scheduler stay intact.
var knownSecretPattern = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])(?:(?:bearer|basic)\s+\S+|(?:sk|pk|ghp|gho|ghu|ghs|glpat|xox[baprs]|npm|pypi)[-_][A-Za-z0-9._-]{8,}|github_pat_[A-Za-z0-9_]{8,}|AIza[0-9A-Za-z_-]{20,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)

// update lets edit change how the server stands, under the Pool's mu, and
// tells the Clients when the list then shows it otherwise than before.
func (s *server) update(edit func()) {
	// [CONCURRENCY] the Clients are told once mu is free: whoever is told may read the list at once.
	if tell := s.updateQuietly(edit); tell != nil {
		tell()
	}
}

// updateQuietly is update without telling the Clients: it returns what does, or
// nil when there is nothing to tell. A retired server is in no list.
func (s *server) updateQuietly(edit func()) (tell func()) {
	p := s.pool
	p.mu.Lock()
	defer p.mu.Unlock()
	state, errText, known := s.state, s.errText, s.known
	edit()
	unchanged := s.state == state && s.errText == errText && slices.Equal(s.known, known)
	if unchanged || s.retired || p.closed || p.changed == nil {
		return nil
	}
	// The Clients read the whole list again, so this tells them of an edit found before it too.
	p.untold = false
	return p.changed
}

// scrub replaces every value of the entry's env, headers, credential args,
// inherited credential env values, and common token formats in text.
func (s *server) scrub(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, hidden)
	}
	for _, secret := range inheritedSecrets() {
		text = strings.ReplaceAll(text, secret, hidden)
	}
	return knownSecretPattern.ReplaceAllString(text, "${1}"+hidden)
}

// named is an error of the server that says why, for one who reads it with no name
// beside it.
func (s *server) named(why string) error { return fmt.Errorf("mcp %s: %s", s.def.Name, why) }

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
	if p.closed {
		return nil, s.named("the servers are closed")
	}
	if s.retired && s.holders == 0 {
		return nil, s.named("the server was changed or removed; its tools come back at the next Run")
	}
	if s.set == nil {
		set, err := newToolSet(s.def, s.description, p.connect, s.stderr)
		if err != nil {
			text := s.scrub(err.Error())
			s.state, s.errText = contract.MCPStateFailed, text
			return nil, s.named(text)
		}
		s.set, s.last = set, p.ending[s.def.Name]
	}
	s.busy++
	s.stopIdle()
	return s.set, nil
}

// end counts the call that begin counted as done.
func (s *server) end() {
	s.pool.mu.Lock()
	defer s.pool.mu.Unlock()
	s.busy--
	s.settle()
}

// settle decides what follows a change of what holds the server: nothing
// while anything does, else a retired server closes and a live one stops
// after the grace period. The caller holds the Pool's mu.
func (s *server) settle() {
	switch {
	case s.holders > 0 || s.busy > 0:
		s.stopIdle()
	case s.retired:
		s.stopIdle()
		s.stop()
		delete(s.pool.open, s)
	case s.set != nil:
		s.armIdle()
	}
}

// stop closes the ToolSet, when there is one, and does not wait for it. The
// caller holds the Pool's mu.
//
// [LIVENESS] a server that ignores the end of its input takes seconds to go, which no Run and no request waits for.
func (s *server) stop() {
	if s.set == nil {
		return
	}
	p, set, before, gone := s.pool, s.set, s.pool.ending[s.def.Name], make(chan struct{})
	s.set, p.ending[s.def.Name] = nil, gone
	p.closing.Go(func() {
		defer close(gone)
		err := set.Close()
		if before != nil {
			<-before
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.closed && !errors.Is(err, exec.ErrWaitDelay) {
			p.closeErr = errors.Join(p.closeErr, err)
		}
	})
}

// waitForLast waits until the server that had this name is gone, as long as ctx
// and one connect allow: both may want the same port or the same lock.
func (s *server) waitForLast(ctx context.Context) {
	s.pool.mu.Lock()
	last := s.last
	s.pool.mu.Unlock()
	if last == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, s.pool.connect)
	defer cancel()
	select {
	case <-last:
	case <-ctx.Done():
	}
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
	s.update(func() {
		// [CONCURRENCY] a timer that fired while a Run took the server again must not stop it.
		if seq != s.idleSeq || s.holders > 0 || s.busy > 0 || s.set == nil {
			return
		}
		s.stop()
		s.idle = nil
		if s.state == contract.MCPStateConnected {
			s.state = contract.MCPStateIdle
		}
	})
}

// newToolSet builds the adapter's ToolSet of a definition. It connects to
// nothing: the first listing does.
func newToolSet(def contract.MCPServer, description string, connectTimeout time.Duration, stderr *stderrTail) (*mcp.ToolSet, error) {
	var transport mcp.Transport
	switch kindOf(def) {
	case contract.MCPKindHTTP:
		client := &http.Client{
			Transport: headers{values: def.Headers},
			CheckRedirect: sameorigin.Redirects(def.URL, func(to *url.URL) error {
				return fmt.Errorf("mcp: refused cross-origin redirect to %s", to.Host)
			}),
		}
		transport = mcp.StreamableHTTP(def.URL, mcp.WithHTTPClient(client))
	default:
		// A server works in the home folder whichever program holds the pool:
		// every Session shares it, and the folder of a command, or of the
		// Client that started the Daemon, says nothing about it. Without a home
		// folder nothing but that of the program is left.
		home, _ := os.UserHomeDir()
		env := make([]string, 0, len(def.Env))
		for _, name := range slices.Sorted(maps.Keys(def.Env)) {
			env = append(env, name+"="+def.Env[name])
		}
		transport = mcp.StdioCommand(func() *exec.Cmd {
			stderr.reset()
			cmd := exec.Command(def.Command, def.Args...)
			cmd.Dir = home
			// Environ names the folder too, as PWD.
			cmd.Env = append(cmd.Environ(), env...)
			cmd.Stderr = stderr
			// [LIVENESS] a grandchild holding stderr open must not stall Close past stdioWaitDelay.
			cmd.WaitDelay = stdioWaitDelay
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

// headers sends the headers of a definition on every request, also one that
// follows a redirect, which the client's CheckRedirect keeps on the server.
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
